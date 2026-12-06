package ytdlp

import (
	"archive/tar"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/ulikunitz/xz"
)

// FFmpegName and FFprobeName are the file names of the managed binaries.
func FFmpegName() string  { return "ffmpeg" + ExeSuffix() }
func FFprobeName() string { return "ffprobe" + ExeSuffix() }

const (
	// gyan's rolling "release" build: a Windows essentials archive plus a
	// checksum file that holds the bare hash.
	gyanBaseURL = "https://www.gyan.dev/ffmpeg/builds/"
	// BtbN's rolling "latest" release: static Linux builds and a shared
	// `<hash>  <name>` checksum list. It has no macOS builds.
	btbnBaseURL = "https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/"
)

// ffmpegSource is one portable build ytd can download on this platform.
type ffmpegSource struct {
	archiveURL string
	sumURL     string
	// sumName is the asset name to look up in a `<hash>  <name>` checksum
	// list. Empty means the checksum file holds the bare hash (gyan's shape).
	sumName   string
	sizeLabel string
	extract   func(archive, dir string) error
}

// FFmpegResolution says which ffmpeg ytd will use and where it came from.
type FFmpegResolution struct {
	Path   string
	Origin string
}

// ResolveFFmpeg picks ffmpeg in priority order: an explicit YTD_FFMPEG, the
// user's own copy on PATH, the --ffmpeg-location from the yt-dlp config, the
// copy ytd manages in its cache directory, then a copy shipped beside the
// executable (a portable bundle).
func ResolveFFmpeg() FFmpegResolution {
	managedDir, err := ManagedBinDir()
	if err != nil {
		managedDir = ""
	}
	return resolveFFmpegFrom(
		strings.TrimSpace(os.Getenv("YTD_FFMPEG")),
		exec.LookPath,
		DetectUserFFmpegLocation(),
		managedDir,
		ExeDir(),
	)
}

func resolveFFmpegFrom(override string, lookPath func(string) (string, error),
	configLocation, managedDir, exeDir string) FFmpegResolution {
	if override != "" {
		return FFmpegResolution{Path: override, Origin: "YTD_FFMPEG=" + override}
	}
	if found, err := lookPath("ffmpeg"); err == nil {
		return FFmpegResolution{Path: found, Origin: "PATH (" + found + ")"}
	}
	if configLocation != "" {
		resolved := resolveFFmpegLocation(configLocation)
		if isFile(resolved) {
			return FFmpegResolution{Path: resolved, Origin: "yt-dlp config (" + resolved + ")"}
		}
	}
	if managedDir != "" {
		managed := filepath.Join(managedDir, FFmpegName())
		if isFile(managed) {
			return FFmpegResolution{Path: managed, Origin: "managed (" + managed + ")"}
		}
	}
	if exeDir != "" {
		bundled := filepath.Join(exeDir, FFmpegName())
		if isFile(bundled) {
			return FFmpegResolution{Path: bundled, Origin: "bundle (" + bundled + ")"}
		}
	}
	return FFmpegResolution{}
}

// resolveFFmpegLocation accepts either a directory or the binary itself, which
// are the two shapes --ffmpeg-location takes.
func resolveFFmpegLocation(location string) string {
	if info, err := os.Stat(location); err == nil && info.IsDir() {
		return filepath.Join(location, FFmpegName())
	}
	return location
}

// HasManagedFFmpeg reports whether ytd has its own ffmpeg in the managed bin
// directory.
func HasManagedFFmpeg() bool {
	dir, err := ManagedBinDir()
	if err != nil {
		return false
	}
	return isFile(filepath.Join(dir, FFmpegName()))
}

// FFmpegInstallAvailable reports whether ytd can download a portable ffmpeg for
// this platform.
func FFmpegInstallAvailable() bool {
	_, err := ffmpegAsset()
	return err == nil
}

// FFmpegInstallSize is the human label of this platform's download, for the
// Ajustes row.
func FFmpegInstallSize() string {
	src, err := ffmpegAsset()
	if err != nil {
		return ""
	}
	return src.sizeLabel
}

// InstallFFmpeg downloads a portable ffmpeg for this platform, verifies the
// checksum the build publishes and extracts ffmpeg and ffprobe into the managed
// bin directory. Nothing is installed system-wide: the copy belongs to ytd.
func InstallFFmpeg(ctx context.Context, client *http.Client, logf func(string)) error {
	src, err := ffmpegAsset()
	if err != nil {
		return err
	}
	dir, err := ManagedBinDir()
	if err != nil {
		return err
	}
	return installFFmpegFrom(ctx, client, dir, src, logf)
}

// ffmpegAsset picks the portable build for the current platform.
func ffmpegAsset() (ffmpegSource, error) {
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH != "amd64" {
			return ffmpegSource{}, fmt.Errorf("ffmpeg: no portable build for windows/%s", runtime.GOARCH)
		}
		return ffmpegSource{
			archiveURL: gyanBaseURL + "ffmpeg-release-essentials.7z",
			sumURL:     gyanBaseURL + "ffmpeg-release-essentials.7z.sha256",
			sizeLabel:  "37 MB",
			extract:    extractSevenZipBuild,
		}, nil
	case "linux":
		var arch, size string
		switch runtime.GOARCH {
		case "amd64":
			arch, size = "linux64", "65 MB"
		case "arm64":
			arch, size = "linuxarm64", "55 MB"
		default:
			return ffmpegSource{}, fmt.Errorf("ffmpeg: no portable build for linux/%s", runtime.GOARCH)
		}
		name := "ffmpeg-master-latest-" + arch + "-gpl.tar.xz"
		return ffmpegSource{
			archiveURL: btbnBaseURL + name,
			sumURL:     btbnBaseURL + "checksums.sha256",
			sumName:    name,
			sizeLabel:  size,
			extract:    extractTarXzBuild,
		}, nil
	default:
		return ffmpegSource{}, fmt.Errorf(
			"ffmpeg: no portable build for %s/%s; install it with your package manager",
			runtime.GOOS, runtime.GOARCH)
	}
}

// installFFmpegFrom is the part of InstallFFmpeg that does not depend on the
// platform, so the tests can point it at a local archive and a scratch dir.
func installFFmpegFrom(ctx context.Context, client *http.Client, dir string,
	src ffmpegSource, logf func(string)) error {
	if logf == nil {
		logf = func(string) {}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	client = orDefaultClient(client)
	expected, err := src.checksum(ctx, client)
	if err != nil {
		return fmt.Errorf("ffmpeg checksum: %w", err)
	}

	archive := filepath.Join(dir, "ffmpeg-download.part")
	defer os.Remove(archive)
	logf("downloading ffmpeg (about " + src.sizeLabel + ")")
	if err := downloadTo(ctx, client, src.archiveURL, archive); err != nil {
		return fmt.Errorf("ffmpeg download: %w", err)
	}
	if err := verifyFile(archive, expected); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}

	logf("extracting ffmpeg (this takes a few seconds)")
	return src.extract(archive, dir)
}

func (s ffmpegSource) checksum(ctx context.Context, client *http.Client) (string, error) {
	if s.sumName == "" {
		return fetchPlainHash(ctx, client, s.sumURL)
	}
	return fetchChecksum(ctx, client, s.sumURL, s.sumName)
}

// extractSevenZipBuild pulls ffmpeg.exe and ffprobe.exe out of gyan's archive.
func extractSevenZipBuild(archive, dir string) error {
	for _, item := range []struct{ entry, name string }{
		{"/bin/ffmpeg.exe", FFmpegName()},
		{"/bin/ffprobe.exe", FFprobeName()},
	} {
		dest := filepath.Join(dir, item.name)
		if err := extractSevenZipEntry(archive, item.entry, dest); err != nil {
			return err
		}
		if err := os.Chmod(dest, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// extractTarXzBuild pulls ffmpeg and ffprobe out of BtbN's static Linux
// tarball. The archive holds a versioned top directory, so entries are matched
// by their trailing path.
func extractTarXzBuild(archive, dir string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	decompressed, err := xz.NewReader(file)
	if err != nil {
		return err
	}
	reader := tar.NewReader(decompressed)
	installed := map[string]bool{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		var name string
		switch {
		case strings.HasSuffix(header.Name, "/bin/ffmpeg"):
			name = FFmpegName()
		case strings.HasSuffix(header.Name, "/bin/ffprobe"):
			name = FFprobeName()
		default:
			continue
		}
		if installed[name] {
			continue
		}
		if err := writeExecutable(reader, filepath.Join(dir, name)); err != nil {
			return err
		}
		installed[name] = true
		if len(installed) == 2 {
			return nil
		}
	}
	return fmt.Errorf("ffmpeg: ffmpeg and ffprobe not found in %s", archive)
}

// writeExecutable streams reader into dest through a `.part` file.
func writeExecutable(reader io.Reader, dest string) error {
	part := dest + ".part"
	target, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(target, reader)
	closeErr := target.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		os.Remove(part)
		return copyErr
	}
	return os.Rename(part, dest)
}

// RemoveManagedFFmpeg deletes only the managed ffmpeg and ffprobe copies.
// Copies from PATH, the yt-dlp config or beside the executable are untouched.
func RemoveManagedFFmpeg() error {
	dir, err := ManagedBinDir()
	if err != nil {
		return err
	}
	var firstErr error
	for _, name := range []string{FFmpegName(), FFprobeName()} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil &&
			!os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// fetchPlainHash reads a checksum file that holds just the hex hash, the shape
// gyan publishes (unlike GitHub's `<hash>  <name>` lists).
func fetchPlainHash(ctx context.Context, client *http.Client, url string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum %s: %s", url, response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<16))
	if err != nil {
		return "", err
	}
	hash := strings.ToLower(strings.TrimSpace(string(body)))
	if len(hash) != 64 {
		return "", fmt.Errorf("checksum %s is not a SHA-256 hash", url)
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return "", fmt.Errorf("checksum %s is not a SHA-256 hash", url)
	}
	return hash, nil
}

// extractSevenZipEntry extracts the one entry whose name ends in suffix to
// dest, through a `.part` file so a failure never leaves a half-written binary.
func extractSevenZipEntry(archive, suffix, dest string) error {
	reader, err := sevenzip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, file := range reader.File {
		if !strings.HasSuffix(file.Name, suffix) {
			continue
		}
		source, err := file.Open()
		if err != nil {
			return err
		}
		part := dest + ".part"
		target, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			source.Close()
			return err
		}
		_, copyErr := io.Copy(target, source)
		source.Close()
		if closeErr := target.Close(); copyErr == nil {
			copyErr = closeErr
		}
		if copyErr != nil {
			os.Remove(part)
			return copyErr
		}
		return os.Rename(part, dest)
	}
	return fmt.Errorf("entry ending in %q not found in %s", suffix, archive)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
