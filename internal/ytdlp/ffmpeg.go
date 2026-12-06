package ytdlp

import (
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
)

// FFmpegName and FFprobeName are the file names of the managed binaries.
func FFmpegName() string  { return "ffmpeg" + ExeSuffix() }
func FFprobeName() string { return "ffprobe" + ExeSuffix() }

// ffmpegBaseURL is gyan's rolling "release" build directory. The archive name
// carries no version, so the checksum is fetched fresh and verified on every
// install; a changed upstream archive fails closed instead of installing
// something else.
const ffmpegBaseURL = "https://www.gyan.dev/ffmpeg/builds/"

// The archive always holds a Windows build, so the entries end in `.exe` even
// when the extractor runs on another platform (the tests do that).
const (
	ffmpegArchiveEntry  = "/bin/ffmpeg.exe"
	ffprobeArchiveEntry = "/bin/ffprobe.exe"
)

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

// InstallFFmpeg downloads the official gyan essentials archive, verifies its
// published SHA-256 and extracts ffmpeg and ffprobe into the managed bin
// directory. It is a Windows-only convenience: gyan's build is a Windows
// binary, and other platforms install ffmpeg through their package manager.
func InstallFFmpeg(ctx context.Context, client *http.Client, logf func(string)) error {
	archiveURL, sumURL, err := ffmpegAsset()
	if err != nil {
		return err
	}
	dir, err := ManagedBinDir()
	if err != nil {
		return err
	}
	return installFFmpegFrom(ctx, client, dir, archiveURL, sumURL, logf)
}

func ffmpegAsset() (archiveURL, sumURL string, err error) {
	if runtime.GOOS != "windows" {
		return "", "", fmt.Errorf("ffmpeg install is only available on Windows")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return "", "", fmt.Errorf("ffmpeg: unsupported architecture %s", runtime.GOARCH)
	}
	return ffmpegBaseURL + "ffmpeg-release-essentials.7z",
		ffmpegBaseURL + "ffmpeg-release-essentials.7z.sha256", nil
}

// installFFmpegFrom is the part of InstallFFmpeg that does not depend on the
// platform, so the tests can point it at a local archive and a scratch dir.
func installFFmpegFrom(ctx context.Context, client *http.Client, dir string,
	archiveURL, sumURL string, logf func(string)) error {
	if logf == nil {
		logf = func(string) {}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	client = orDefaultClient(client)
	expected, err := fetchPlainHash(ctx, client, sumURL)
	if err != nil {
		return fmt.Errorf("ffmpeg checksum: %w", err)
	}

	archive := filepath.Join(dir, "ffmpeg-essentials.7z.part")
	defer os.Remove(archive)
	logf("downloading ffmpeg (about 37 MB)")
	if err := downloadTo(ctx, client, archiveURL, archive); err != nil {
		return fmt.Errorf("ffmpeg download: %w", err)
	}
	if err := verifyFile(archive, expected); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}

	logf("extracting ffmpeg (this takes a few seconds)")
	for _, item := range []struct{ entry, name string }{
		{ffmpegArchiveEntry, FFmpegName()},
		{ffprobeArchiveEntry, FFprobeName()},
	} {
		dest := filepath.Join(dir, item.name)
		if err := extractSevenZipEntry(archive, item.entry, dest); err != nil {
			return fmt.Errorf("ffmpeg: %w", err)
		}
		if err := os.Chmod(dest, 0o755); err != nil {
			return err
		}
	}
	return nil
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
