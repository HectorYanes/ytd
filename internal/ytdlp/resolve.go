package ytdlp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ExeSuffix is the platform's executable suffix.
func ExeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// YtdlpName and DenoName are the file names inside the managed directory.
func YtdlpName() string { return "yt-dlp" + ExeSuffix() }
func DenoName() string  { return "deno" + ExeSuffix() }

// CacheDir is where ytd keeps the binaries it manages itself.
func CacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "ytd"), nil
}

// ManagedBinDir is the directory holding the managed yt-dlp and deno.
func ManagedBinDir() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "bin"), nil
}

// Resolution says how yt-dlp will be invoked.
type Resolution struct {
	Prefix []string
	Origin string
}

// Resolve picks yt-dlp in priority order: an explicit YTD_YTDLP, the user's
// own copy on PATH, the copy ytd manages in its cache directory, then a copy
// shipped beside the executable (a portable bundle). The managed copy comes
// before the bundled one so `ytd --update` can upgrade a bundle in place.
func Resolve() (Resolution, error) {
	managedDir, err := ManagedBinDir()
	if err != nil {
		managedDir = ""
	}
	return resolveFrom(strings.TrimSpace(os.Getenv("YTD_YTDLP")), ExeDir(), managedDir, exec.LookPath)
}

func resolveFrom(override, exeDir, managedDir string, lookPath func(string) (string, error)) (Resolution, error) {
	if override != "" {
		return Resolution{Prefix: []string{override}, Origin: "YTD_YTDLP=" + override}, nil
	}
	if found, err := lookPath("yt-dlp"); err == nil {
		return Resolution{Prefix: []string{found}, Origin: "PATH (" + found + ")"}, nil
	}
	if managedDir != "" {
		managed := filepath.Join(managedDir, YtdlpName())
		if info, err := os.Stat(managed); err == nil && !info.IsDir() {
			return Resolution{Prefix: []string{managed}, Origin: "managed (" + managed + ")"}, nil
		}
	}
	if exeDir != "" {
		bundled := filepath.Join(exeDir, YtdlpName())
		if info, err := os.Stat(bundled); err == nil && !info.IsDir() {
			return Resolution{Prefix: []string{bundled}, Origin: "bundle (" + bundled + ")"}, nil
		}
	}
	return Resolution{}, fmt.Errorf(
		"yt-dlp not found: install it, set YTD_YTDLP, or run `ytd --update` to fetch a managed copy")
}

// ExeDir is the directory holding the running ytd binary, following symlinks,
// or "" when it cannot be determined. A portable bundle keeps yt-dlp and deno
// beside it there.
func ExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}

// Version reports yt-dlp's version, or "unknown".
func Version(prefix []string) string {
	if len(prefix) == 0 {
		return "unknown"
	}
	args := append(append([]string{}, prefix...), "--version")
	output, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		return "unknown"
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return "unknown"
	}
	return strings.TrimSpace(lines[0])
}

// FFmpegPath is the ffmpeg on PATH, empty when missing.
func FFmpegPath() string {
	found, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ""
	}
	return found
}

// DetectFFmpeg returns the ffmpeg yt-dlp would use: PATH first, then the
// --ffmpeg-location from the user's config. Empty means yt-dlp has none.
func DetectFFmpeg() string {
	if found := FFmpegPath(); found != "" {
		return found
	}
	return DetectUserFFmpegLocation()
}

// DenoRuntime returns the deno binary yt-dlp will use, checking the given extra
// directories before PATH. YouTube exposes no formats without a JS runtime, and
// deno is the only one yt-dlp enables by default: node, quickjs and bun need an
// explicit --js-runtimes, which ytd never passes.
func DenoRuntime(extraDirs []string) string {
	if found, err := exec.LookPath("deno"); err == nil {
		return found
	}
	for _, dir := range extraDirs {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, DenoName())
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// RuntimeDirs are the directories whose binaries ytd uses: the managed cache,
// then the portable bundle beside the executable. Putting the managed one first
// lets `ytd --update` take effect without editing the bundle.
func RuntimeDirs() []string {
	dirs := make([]string, 0, 2)
	if dir, err := ManagedBinDir(); err == nil {
		dirs = append(dirs, dir)
	}
	if dir := ExeDir(); dir != "" {
		dirs = append(dirs, dir)
	}
	return dirs
}

// ChildEnv builds the environment for a yt-dlp child: the parent's, with
// ytd's runtime directories first on PATH so the child finds yt-dlp's helpers.
func ChildEnv(extraDirs []string) []string {
	sep := string(os.PathListSeparator)
	dirs := append(append([]string{}, extraDirs...), RuntimeDirs()...)
	env := os.Environ()
	for index, entry := range env {
		key, value, found := strings.Cut(entry, "=")
		if !found || !strings.EqualFold(key, "PATH") {
			continue
		}
		parts := make([]string, 0, len(dirs)+1)
		for _, dir := range dirs {
			if dir != "" {
				parts = append(parts, dir)
			}
		}
		parts = append(parts, value)
		env[index] = key + "=" + strings.Join(parts, sep)
		return env
	}
	prefix := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir != "" {
			prefix = append(prefix, dir)
		}
	}
	if len(prefix) > 0 {
		env = append(env, "PATH="+strings.Join(prefix, sep))
	}
	return env
}

// MissingTools lists what ytd installs itself and cannot find yet: yt-dlp and
// deno, the JavaScript runtime YouTube needs. A copy on PATH, in the managed
// cache or beside the executable counts, so a normal start returns an empty
// list. Other JS runtimes do not count: yt-dlp only enables deno by default.
func MissingTools() []string {
	missing := make([]string, 0, 2)
	if _, err := Resolve(); err != nil {
		missing = append(missing, "yt-dlp")
	}
	if DenoRuntime(RuntimeDirs()) == "" {
		missing = append(missing, "deno")
	}
	return missing
}

// Bootstrap installs the managed tools that are missing, which is what a fresh
// download of ytd needs before it can analyze a URL. It does nothing when they
// are already available, so the normal start stays offline and instant.
func Bootstrap(ctx context.Context, logf func(string)) error {
	missing := MissingTools()
	if len(missing) == 0 {
		return nil
	}
	if logf != nil {
		logf(fmt.Sprintf("first run: installing %s (this happens once)", strings.Join(missing, " and ")))
	}
	return Update(ctx, nil, logf)
}

// Update downloads a managed yt-dlp and, when deno is missing, deno. It
// verifies both against the hashes published with their releases.
func Update(ctx context.Context, client *http.Client, logf func(string)) error {
	dir, err := ManagedBinDir()
	if err != nil {
		return err
	}
	if logf == nil {
		logf = func(string) {}
	}

	needYtdlp := false
	if _, err := Resolve(); err != nil {
		needYtdlp = true
	}
	managedYtdlp := filepath.Join(dir, YtdlpName())
	if _, err := os.Stat(managedYtdlp); err == nil {
		needYtdlp = false
	}
	if os.Getenv("YTD_YTDLP") == "" {
		if _, err := exec.LookPath("yt-dlp"); err != nil {
			if _, err := os.Stat(managedYtdlp); err != nil {
				needYtdlp = true
			}
		}
	}

	if needYtdlp {
		logf("downloading yt-dlp into " + dir + " (about 3 MB)")
		release := "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"
		if err := DownloadVerified(ctx, client,
			release+YtdlpName(), release+"SHA2-256SUMS", managedYtdlp); err != nil {
			return fmt.Errorf("yt-dlp: %w", err)
		}
		if err := os.Chmod(managedYtdlp, 0o755); err != nil {
			return err
		}
	}

	if DenoRuntime(RuntimeDirs()) == "" {
		target, entry, err := denoAsset()
		if err != nil {
			return err
		}
		logf("downloading deno into " + dir + " (about 40 MB compressed)")
		release := "https://github.com/denoland/deno/releases/latest/download/"
		archive := "deno-" + target + ".zip"
		dest := filepath.Join(dir, DenoName())
		if err := DownloadZipEntryVerified(ctx, client,
			release+archive, release+archive+".sha256sum", entry, dest); err != nil {
			return fmt.Errorf("deno: %w", err)
		}
		if err := os.Chmod(dest, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func denoAsset() (target, entry string, err error) {
	arch := runtime.GOARCH
	switch runtime.GOOS {
	case "linux":
		if arch != "amd64" && arch != "arm64" {
			return "", "", fmt.Errorf("deno: unsupported architecture %s", arch)
		}
		if arch == "amd64" {
			return "x86_64-unknown-linux-gnu", "deno", nil
		}
		return "aarch64-unknown-linux-gnu", "deno", nil
	case "darwin":
		if arch == "amd64" {
			return "x86_64-apple-darwin", "deno", nil
		}
		return "aarch64-apple-darwin", "deno", nil
	case "windows":
		if arch == "amd64" {
			return "x86_64-pc-windows-msvc", "deno.exe", nil
		}
		return "aarch64-pc-windows-msvc", "deno.exe", nil
	}
	return "", "", fmt.Errorf("deno: unsupported system %s", runtime.GOOS)
}

// Doctor is the data behind `ytd --check`.
type Doctor struct {
	Version   string
	GOOS      string
	GOARCH    string
	Ytdlp     string // origin
	YtdlpVer  string
	FFmpeg    string
	JSRuntime string
	Config    string
	Container string
	OutDir    string
}

// OK reports whether the hard requirement is present. ffmpeg is optional: the
// native muxer merges MP4 video+audio without it.
func (d Doctor) OK() bool {
	return d.Ytdlp != "missing"
}

// Lines renders the report, one line per fact.
func (d Doctor) Lines() []string {
	value := func(v, missing string) string {
		if v == "" {
			return missing
		}
		return v
	}
	ffmpeg := d.FFmpeg
	if ffmpeg == "" {
		ffmpeg = "not installed — optional; MP4 video+audio is merged in Go"
	}
	runtimeLine := "js runtime " + value(d.JSRuntime, "none — YouTube needs deno (run `ytd --update`)")
	if d.JSRuntime != "" {
		runtimeLine = "js runtime " + d.JSRuntime
	}
	return []string{
		fmt.Sprintf("ytd        %s", d.Version),
		fmt.Sprintf("go         %s (%s/%s)", runtime.Version(), d.GOOS, d.GOARCH),
		fmt.Sprintf("yt-dlp     %s", value(d.Ytdlp, "missing")),
		fmt.Sprintf("yt-dlp ver %s", d.YtdlpVer),
		fmt.Sprintf("ffmpeg     %s", ffmpeg),
		runtimeLine,
		fmt.Sprintf("config     %s", value(d.Config, "none found")),
		fmt.Sprintf("container  %s", value(d.Container, "unknown")),
		fmt.Sprintf("outdir     %s", d.OutDir),
	}
}

// Inspect collects the doctor report from the live environment.
func Inspect(version, outDir string) Doctor {
	report := Doctor{Version: version, GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, OutDir: outDir}
	resolution, err := Resolve()
	if err != nil {
		report.Ytdlp = "missing"
	} else {
		report.Ytdlp = resolution.Origin
		report.YtdlpVer = Version(resolution.Prefix)
	}
	report.FFmpeg = DetectFFmpeg()
	report.JSRuntime = DenoRuntime(RuntimeDirs())
	env := EnvironMap()
	home := HomeDir()
	if path, ok := ConfigPath(runtime.GOOS, home, env); ok {
		report.Config = path
	}
	report.Container = DetectMergeFormat(runtime.GOOS, home, env)
	return report
}
