package ytdlp

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ConfigCandidates lists the config files yt-dlp itself checks, most specific
// first, for the given GOOS name ("windows", "darwin", "linux", ...).
func ConfigCandidates(goos, home string, environ map[string]string) []string {
	env := func(key string) string { return environ[key] }
	var out []string
	switch goos {
	case "windows":
		if appdata := env("APPDATA"); appdata != "" {
			out = append(out, filepath.Join(appdata, "yt-dlp", "config"))
			out = append(out, filepath.Join(appdata, "yt-dlp", "config.txt"))
		}
		out = append(out, filepath.Join(home, "yt-dlp.conf"))
	case "darwin":
		base := filepath.Join(home, "Library", "Application Support", "yt-dlp")
		out = append(out, filepath.Join(base, "config"))
		out = append(out, filepath.Join(base, "config.txt"))
		out = append(out, filepath.Join(home, "yt-dlp.conf"))
	default:
		xdg := env("XDG_CONFIG_HOME")
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		out = append(out, filepath.Join(xdg, "yt-dlp", "config"))
		out = append(out, filepath.Join(xdg, "yt-dlp", "config.txt"))
		out = append(out, filepath.Join(home, "yt-dlp.conf"))
		out = append(out, "/etc/yt-dlp.conf")
		out = append(out, "/etc/yt-dlp/config")
	}
	return out
}

// ConfigPath returns the first config file that exists.
func ConfigPath(goos, home string, environ map[string]string) (string, bool) {
	for _, path := range ConfigCandidates(goos, home, environ) {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path, true
		}
	}
	return "", false
}

var mergeFormatFlags = []string{"merge-output-format", "remux-video"}

// ParseMergeFormat reads --merge-output-format (or --remux-video) from a config.
func ParseMergeFormat(text string) string {
	for _, flag := range mergeFormatFlags {
		pattern := regexp.MustCompile(`(?m)^\s*--` + flag + `[=\s]+(\w+)`)
		if match := pattern.FindStringSubmatch(text); match != nil {
			return strings.ToLower(match[1])
		}
	}
	return ""
}

// DetectMergeFormat is a best-effort read of the merge container from the
// user's own yt-dlp config.
func DetectMergeFormat(goos, home string, environ map[string]string) string {
	path, ok := ConfigPath(goos, home, environ)
	if !ok {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return ParseMergeFormat(string(data))
}

// ParseFFmpegLocation reads --ffmpeg-location from a config. It may point at a
// directory or at the binary itself, and it lets a machine without ffmpeg on
// PATH still have one that yt-dlp knows about.
func ParseFFmpegLocation(text string) string {
	match := ffmpegLocationPattern.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	if match[1] != "" {
		return match[1]
	}
	return match[2]
}

var ffmpegLocationPattern = regexp.MustCompile(
	`(?m)^\s*--ffmpeg-location[=\s]+(?:"([^"]+)"|(\S+))`)

// DetectFFmpegLocation is a best-effort read of --ffmpeg-location from the
// user's own yt-dlp config.
func DetectFFmpegLocation(goos, home string, environ map[string]string) string {
	path, ok := ConfigPath(goos, home, environ)
	if !ok {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return ParseFFmpegLocation(string(data))
}

// EnvironMap turns os.Environ into a map, for the functions above.
func EnvironMap() map[string]string {
	out := map[string]string{}
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if found {
			out[key] = value
		}
	}
	return out
}

// HomeDir is os.UserHomeDir with a fallback, kept in one place for tests.
func HomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

// DetectUserMergeFormat reads the merge container from this machine's config.
func DetectUserMergeFormat() string {
	return DetectMergeFormat(runtime.GOOS, HomeDir(), EnvironMap())
}

// postProcessingFlags are the options whose effect the pure-Go merge cannot
// reproduce. When one is in the config, ytd keeps yt-dlp's classic ffmpeg
// merge for MP4/AAC pairs instead of silently dropping what the config asks.
var postProcessingFlags = map[string]bool{
	"--embed-metadata":      true,
	"--add-metadata":        true,
	"--embed-thumbnail":     true,
	"--embed-subs":          true,
	"--embed-chapters":      true,
	"--remux-video":         true,
	"--recode-video":        true,
	"--extract-audio":       true,
	"-x":                    true,
	"--postprocessor-args":  true,
	"--exec":                true,
	"--sponsorblock-remove": true,
	"--convert-thumbnails":  true,
	"--parse-metadata":      true,
	"--replace-in-metadata": true,
	"--modify-chapters":     true,
	"--split-chapters":      true,
	"--use-postprocessor":   true,
}

// ParsePostProcessing reports whether a config asks for any postprocessing the
// pure-Go merge cannot do. Lines are read the way yt-dlp reads them: one or
// more options per line, `--flag=value` or `--flag value`, `#` starts a
// comment, and `--no-*` turns an option off. `--fixup` is only postprocessing
// when its policy is not the do-nothing one.
func ParsePostProcessing(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		for index := 0; index < len(fields); index++ {
			field := strings.Trim(fields[index], `"'`)
			if strings.HasPrefix(field, "#") {
				break
			}
			if strings.HasPrefix(field, "--no-") {
				continue
			}
			name, value, hasValue := strings.Cut(field, "=")
			if name == "--fixup" {
				if !hasValue && index+1 < len(fields) {
					value = strings.Trim(fields[index+1], `"'`)
				}
				if value == "" || value == "never" || value == "ignore" {
					continue
				}
				return true
			}
			if postProcessingFlags[name] {
				return true
			}
		}
	}
	return false
}

// DetectPostProcessing is a best-effort read of the postprocessing requested
// by the user's own yt-dlp config.
func DetectPostProcessing(goos, home string, environ map[string]string) bool {
	path, ok := ConfigPath(goos, home, environ)
	if !ok {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return ParsePostProcessing(string(data))
}

// DetectUserPostProcessing reads this machine's yt-dlp config.
func DetectUserPostProcessing() bool {
	return DetectPostProcessing(runtime.GOOS, HomeDir(), EnvironMap())
}

// DetectUserFFmpegLocation reads --ffmpeg-location from this machine's config.
func DetectUserFFmpegLocation() string {
	return DetectFFmpegLocation(runtime.GOOS, HomeDir(), EnvironMap())
}
