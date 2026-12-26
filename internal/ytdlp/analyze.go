package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"ytd/internal/format"
)

// CookieArgs returns the yt-dlp flags that make it read cookies from browser,
// or nil when no browser was chosen. The command-line flag overrides a matching
// --cookies-from-browser in the user's config, which is what makes the setting
// effective without editing that file.
func CookieArgs(browser string) []string {
	arg := CookieBrowserArg(browser)
	if arg == "" {
		return nil
	}
	return []string{"--cookies-from-browser", arg}
}

// withCookies appends the cookie flags without mutating the caller's slice.
func withCookies(args []string, browser string) []string {
	extra := CookieArgs(browser)
	if len(extra) == 0 {
		return args
	}
	out := make([]string, 0, len(args)+len(extra))
	out = append(out, args...)
	return append(out, extra...)
}

func cookieDBLocked(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "could not copy") && strings.Contains(lower, "cookie database")
}

// explainDownloadError adds actionable guidance for the known Windows
// Chromium cookie-database lock (yt-dlp/yt-dlp#7271). Other errors pass through.
func explainDownloadError(message, browser string) string {
	if browser == "" || !cookieDBLocked(message) {
		return message
	}
	name := BrowserLabel(browser)
	return message + " — " + name + " tiene la base de cookies bloqueada. Cerrá el navegador por completo (incluido el segundo plano) y reintentá, o exportá las cookies a un archivo y usá --cookies en la config de yt-dlp."
}

// AnalyzeCommand is the `-J` invocation for one URL.
func AnalyzeCommand(prefix []string, url string, flat bool) []string {
	cmd := append(append([]string{}, prefix...), "-J", "--no-warnings")
	if flat {
		cmd = append(cmd, "--flat-playlist")
	}
	return append(cmd, "--no-playlist", url)
}

// DownloadCommand builds the download invocation. `-f` is only added when the
// row has an explicit choice, so the user's yt-dlp config still decides
// otherwise.
func DownloadCommand(prefix []string, job format.Job, outDir string, subs SubtitleConfig) []string {
	cmd := append([]string{}, prefix...)
	if selector := job.Selector(); selector != "" {
		cmd = append(cmd, "-f", selector)
	}
	cmd = append(cmd, SubtitleArgs(job, subs)...)
	return append(cmd, "-P", "home:"+outDir, "--newline", job.URL)
}

// neutralPostprocessors stops yt-dlp from running its ffmpeg postprocessors.
// A command-line flag overrides the matching option in the user's config, so a
// machine without ffmpeg can still download a single stream cleanly.
var neutralPostprocessors = []string{
	"--fixup", "never",
	"--no-embed-metadata",
	"--no-embed-thumbnail",
	"--no-embed-subs",
	"--no-exec",
}

// NeutralDownloadCommand is DownloadCommand for a machine without ffmpeg. The
// selector is honored, but merge, remux and embed are disabled; callers use it
// only when a single stream does not need ffmpeg anyway.
func NeutralDownloadCommand(prefix []string, job format.Job, outDir string, subs SubtitleConfig) []string {
	cmd := append([]string{}, prefix...)
	if selector := job.Selector(); selector != "" {
		cmd = append(cmd, "-f", selector)
	}
	cmd = append(cmd, neutralPostprocessors...)
	// neutralPostprocessors includes --no-embed-subs; for sidecar downloads we
	// still want the subtitle file, but never embedding.
	if subs.Enabled && strings.TrimSpace(job.SubtitleLang) != "" && subs.Mode != "embed" {
		cmd = append(cmd, SubtitleArgs(job, subs)...)
	}
	return append(cmd, "-P", "home:"+outDir, "--newline", job.URL)
}

// SubtitleConfig controls subtitle download behavior.
type SubtitleConfig struct {
	Enabled bool
	Mode    string // "sidecar" or "embed"
}

// SubtitleArgs returns yt-dlp args for the selected subtitle, if any.
func SubtitleArgs(job format.Job, cfg SubtitleConfig) []string {
	if !cfg.Enabled || strings.TrimSpace(job.SubtitleLang) == "" {
		return nil
	}
	lang := strings.TrimSpace(job.SubtitleLang)
	args := []string{"--write-subs", "--write-auto-subs", "--sub-langs", lang, "--sub-format", "srt/best", "--convert-subs", "srt"}
	if cfg.Mode == "embed" {
		args = append(args, "--embed-subs")
	}
	return args
}

// StreamCommand downloads one explicit format id with every ffmpeg
// postprocessor disabled, so the video and audio streams can be merged in Go.
func StreamCommand(prefix []string, job format.Job, outDir, formatID string) []string {
	cmd := append([]string{}, prefix...)
	cmd = append(cmd, "-f", formatID)
	cmd = append(cmd, neutralPostprocessors...)
	return append(cmd, "-P", "home:"+outDir, "--newline", job.URL)
}

// DecodeInfo parses yt-dlp stdout, turning junk into a useful error instead of
// an empty video.
func DecodeInfo(payload, errText string, code int) (format.Info, []format.Fmt, error) {
	tail := lastLines(errText, 3)
	if strings.TrimSpace(payload) == "" {
		if tail != "" {
			return format.Info{}, nil, fmt.Errorf("%s", tail)
		}
		return format.Info{}, nil, fmt.Errorf("yt-dlp exited with %d", code)
	}
	trimmed := strings.TrimSpace(payload)
	if !strings.HasPrefix(trimmed, "{") {
		if tail != "" {
			return format.Info{}, nil, fmt.Errorf("%s", tail)
		}
		return format.Info{}, nil, fmt.Errorf("yt-dlp produced no info (exit %d)", code)
	}
	var info format.Info
	if err := json.Unmarshal([]byte(trimmed), &info); err != nil {
		return format.Info{}, nil, fmt.Errorf("could not parse yt-dlp JSON output: %w", err)
	}
	return info, format.ParseFormats(info), nil
}

func lastLines(text string, count int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.TrimSpace(strings.Join(lines, " "))
}

// AnalyzeResult is one successful analysis.
type AnalyzeResult struct {
	Info     format.Info
	Formats  []format.Fmt
	Warnings string
}

// Analyze runs yt-dlp for one URL and decodes its JSON.
//
// stdout and stderr stay separate: yt-dlp writes warnings such as "failed to
// read from keyring" while still emitting complete JSON, and merging the two
// streams can splice that text into the middle of the payload.
func Analyze(ctx context.Context, url string, flat bool, timeout time.Duration) (AnalyzeResult, error) {
	return AnalyzeWith(ctx, url, flat, timeout, "")
}

// AnalyzeWith is Analyze with the cookies browser chosen in the settings page.
// An empty browser keeps the user's own yt-dlp config in charge.
func AnalyzeWith(ctx context.Context, url string, flat bool, timeout time.Duration, browser string) (AnalyzeResult, error) {
	resolution, err := Resolve()
	if err != nil {
		return AnalyzeResult{}, err
	}
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	childCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := AnalyzeCommand(withCookies(resolution.Prefix, browser), url, flat)
	cmd := exec.CommandContext(childCtx, args[0], args[1:]...)
	cmd.Env = ChildEnv(nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	if childCtx.Err() == context.DeadlineExceeded {
		return AnalyzeResult{}, fmt.Errorf("yt-dlp timed out after %.0fs", timeout.Seconds())
	}

	code := 0
	if runErr != nil {
		code = exitCode(runErr)
		if code < 0 {
			return AnalyzeResult{}, fmt.Errorf("yt-dlp could not start: %w", runErr)
		}
	}

	payload := stdout.String()
	errText := strings.TrimSpace(stderr.String())
	info, formats, decodeErr := DecodeInfo(payload, errText, code)
	if decodeErr != nil {
		return AnalyzeResult{}, fmt.Errorf("%s", explainDownloadError(decodeErr.Error(), browser))
	}
	return AnalyzeResult{Info: info, Formats: formats, Warnings: errText}, nil
}
