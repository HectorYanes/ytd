// Command bundle assembles the composite release archives: the ytd binary plus
// the yt-dlp and deno it would otherwise download on its first run.
//
// It reuses internal/ytdlp's download and checksum code, so the assets in the
// bundle are the same ones `ytd --update` would fetch, verified the same way.
package main

import (
	"archive/zip"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ytd/internal/ytdlp"
)

const (
	ytdlpRelease = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"
	denoRelease  = "https://github.com/denoland/deno/releases/latest/download/"
)

// target is one platform's bundle: the release assets to fetch and the names
// they must carry beside ytd, which is what Resolve and RuntimeDirs look for.
type target struct {
	goos, goarch string
	ytdlpAsset   string // asset name in the yt-dlp release
	ytdlpName    string // name inside the bundle
	denoArchive  string // asset name in the deno release
	denoEntry    string // entry inside that archive
	denoName     string // name inside the bundle
}

func releaseTargets() []target {
	return []target{
		// The plain zipapp is pure Python, so one asset serves both arches.
		{
			goos: "linux", goarch: "amd64",
			ytdlpAsset: "yt-dlp", ytdlpName: "yt-dlp",
			denoArchive: "deno-x86_64-unknown-linux-gnu.zip", denoEntry: "deno", denoName: "deno",
		},
		{
			goos: "linux", goarch: "arm64",
			ytdlpAsset: "yt-dlp", ytdlpName: "yt-dlp",
			denoArchive: "deno-aarch64-unknown-linux-gnu.zip", denoEntry: "deno", denoName: "deno",
		},
		{
			goos: "windows", goarch: "amd64",
			ytdlpAsset: "yt-dlp.exe", ytdlpName: "yt-dlp.exe",
			denoArchive: "deno-x86_64-pc-windows-msvc.zip", denoEntry: "deno.exe", denoName: "deno.exe",
		},
		{
			// The arm64 build ships under a suffixed asset name, but ytd looks
			// for `yt-dlp.exe` on every Windows arch.
			goos: "windows", goarch: "arm64",
			ytdlpAsset: "yt-dlp_arm64.exe", ytdlpName: "yt-dlp.exe",
			denoArchive: "deno-aarch64-pc-windows-msvc.zip", denoEntry: "deno.exe", denoName: "deno.exe",
		},
	}
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(argv []string) int {
	flags := flag.NewFlagSet("bundle", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	buildDir := flags.String("build", "build", "directory holding the ytd binaries")
	cacheDir := flags.String("cache", filepath.Join("build", ".assets"), "download cache")
	platforms := flags.String("platforms", "", "space-separated os/arch list (default: every release target)")
	refresh := flags.Bool("refresh", false, "download the assets again instead of reusing the cache")
	if err := flags.Parse(argv); err != nil {
		return 2
	}

	wanted := make(map[string]bool)
	for _, platform := range strings.Fields(*platforms) {
		wanted[platform] = true
	}

	selected := 0
	for _, t := range releaseTargets() {
		key := t.goos + "/" + t.goarch
		if len(wanted) > 0 && !wanted[key] {
			continue
		}
		selected++
		if err := bundle(context.Background(), nil, *buildDir, *cacheDir, t, *refresh); err != nil {
			fmt.Fprintf(os.Stderr, "bundle: %s: %v\n", key, err)
			return 1
		}
	}
	if selected == 0 {
		fmt.Fprintln(os.Stderr, "bundle: no release target matched "+*platforms)
		return 2
	}
	return 0
}

// bundle assembles one platform's archive: ytd, yt-dlp and deno at its root.
func bundle(ctx context.Context, client *http.Client, buildDir, cacheDir string, t target, refresh bool) error {
	suffix := exeSuffix(t.goos)
	ytdPath := filepath.Join(buildDir, "ytd-"+t.goos+"-"+t.goarch+suffix)
	if !exists(ytdPath) {
		return fmt.Errorf("%s is missing: run `make build` first", ytdPath)
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return err
	}

	// The zipapp is the same bytes for both Linux arches, so the cache is keyed
	// by asset name: one download serves linux/amd64 and linux/arm64.
	ytdlpPath := filepath.Join(cacheDir, "ytdlp-"+t.ytdlpAsset)
	if refresh || !exists(ytdlpPath) {
		fmt.Printf("fetching %s\n", t.ytdlpAsset)
		if err := withRetry(func() error {
			return ytdlp.DownloadVerified(ctx, client,
				ytdlpRelease+t.ytdlpAsset, ytdlpRelease+"SHA2-256SUMS", ytdlpPath)
		}); err != nil {
			return fmt.Errorf("yt-dlp: %w", err)
		}
	}

	denoPath := filepath.Join(cacheDir, "deno-"+t.goos+"-"+t.goarch+suffix)
	if refresh || !exists(denoPath) {
		fmt.Printf("fetching %s\n", t.denoArchive)
		if err := withRetry(func() error {
			return ytdlp.DownloadZipEntryVerified(ctx, client,
				denoRelease+t.denoArchive, denoRelease+t.denoArchive+".sha256sum",
				t.denoEntry, denoPath)
		}); err != nil {
			return fmt.Errorf("deno: %w", err)
		}
	}

	out := filepath.Join(buildDir, "ytd-"+t.goos+"-"+t.goarch+"-bundle.zip")
	files := []bundleFile{
		{name: "ytd" + suffix, path: ytdPath},
		{name: t.ytdlpName, path: ytdlpPath},
		{name: t.denoName, path: denoPath},
	}
	if err := writeBundle(out, files); err != nil {
		return err
	}
	if info, err := os.Stat(out); err == nil {
		fmt.Printf("bundled %s (%s)\n", out, sizeLabel(info.Size()))
	}
	return nil
}

// bundleFile is one entry inside the archive.
type bundleFile struct {
	name string
	path string
}

// withRetry re-runs a download a few times: the release hosts drop connections
// often enough that one reset should not fail a release build. A checksum
// mismatch is never retried.
func withRetry(fn func() error) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		if errors.Is(err, ytdlp.ErrChecksum) {
			return err
		}
		if attempt < 3 {
			fmt.Printf("  %v (retrying)\n", err)
			time.Sleep(time.Second)
		}
	}
	return err
}

// writeBundle writes the entries into dest through a .part file, so a failed
// run never leaves a half-written archive behind.
func writeBundle(dest string, files []bundleFile) error {
	part := dest + ".part"
	handle, err := os.Create(part)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(handle)
	for _, file := range files {
		if err := addFile(writer, file); err != nil {
			handle.Close()
			os.Remove(part)
			return err
		}
	}
	if err := writer.Close(); err != nil {
		handle.Close()
		os.Remove(part)
		return err
	}
	if err := handle.Close(); err != nil {
		os.Remove(part)
		return err
	}
	return os.Rename(part, dest)
}

func addFile(writer *zip.Writer, file bundleFile) error {
	source, err := os.Open(file.path)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = file.name
	header.Method = zip.Deflate
	// The Unix entries stay executable after unzip; on Windows the bit is inert.
	header.SetMode(0o755)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, source)
	return err
}

func exeSuffix(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func sizeLabel(bytes int64) string {
	if bytes < 1_000_000 {
		return fmt.Sprintf("%.0f KB", float64(bytes)/1_000)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/1_000_000)
}
