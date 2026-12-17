package ytdlp

import (
	"os"
	"os/exec"
	"strings"
)

// Browser is one browser yt-dlp can read cookies from. Name is the identifier
// yt-dlp expects in --cookies-from-browser; Label is what the settings page
// shows.
type Browser struct {
	Name  string
	Label string
}

type browserProbe struct {
	Name     string
	Label    string
	Binaries []string
	// Paths are checked when no binary is on PATH. Placeholders are expanded
	// from the environment; a template with a missing variable is skipped.
	Paths []string
}

// browserProbes is ordered by how common the browser is, so the settings page
// lists the likely choice first. Names are the ones yt-dlp accepts.
var browserProbes = []browserProbe{
	{
		Name: "chrome", Label: "Google Chrome",
		Binaries: []string{"google-chrome", "google-chrome-stable"},
		Paths: []string{
			"{localappdata}/Google/Chrome/Application/chrome.exe",
			"{programfiles}/Google/Chrome/Application/chrome.exe",
			"{programfiles86}/Google/Chrome/Application/chrome.exe",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"{home}/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/opt/google/chrome/chrome",
			"{home}/.config/google-chrome",
		},
	},
	{
		Name: "firefox", Label: "Firefox",
		Binaries: []string{"firefox", "firefox-esr"},
		Paths: []string{
			"{programfiles}/Mozilla Firefox/firefox.exe",
			"{programfiles86}/Mozilla Firefox/firefox.exe",
			"/Applications/Firefox.app/Contents/MacOS/firefox",
			"{home}/Applications/Firefox.app/Contents/MacOS/firefox",
			"{home}/.mozilla/firefox",
			"{home}/snap/firefox/common/.mozilla/firefox",
			"{home}/.var/app/org.mozilla.firefox/.mozilla/firefox",
		},
	},
	{
		Name: "edge", Label: "Microsoft Edge",
		Binaries: []string{"microsoft-edge", "microsoft-edge-stable", "msedge"},
		Paths: []string{
			"{programfiles86}/Microsoft/Edge/Application/msedge.exe",
			"{programfiles}/Microsoft/Edge/Application/msedge.exe",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"{home}/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"{home}/.config/microsoft-edge",
		},
	},
	{
		Name: "brave", Label: "Brave",
		Binaries: []string{"brave-browser", "brave"},
		Paths: []string{
			"{localappdata}/BraveSoftware/Brave-Browser/Application/brave.exe",
			"{programfiles}/BraveSoftware/Brave-Browser/Application/brave.exe",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"{home}/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"{home}/.config/BraveSoftware/Brave-Browser",
			"{home}/.var/app/com.brave.Browser/config/BraveSoftware/Brave-Browser",
		},
	},
	{
		Name: "chromium", Label: "Chromium",
		Binaries: []string{"chromium", "chromium-browser"},
		Paths: []string{
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"{home}/.config/chromium",
			"/snap/bin/chromium",
			"{localappdata}/Chromium/Application/chrome.exe",
		},
	},
	{
		Name: "vivaldi", Label: "Vivaldi",
		Binaries: []string{"vivaldi", "vivaldi-stable"},
		Paths: []string{
			"{localappdata}/Vivaldi/Application/vivaldi.exe",
			"/Applications/Vivaldi.app/Contents/MacOS/Vivaldi",
			"{home}/.config/vivaldi",
		},
	},
	{
		Name: "opera", Label: "Opera",
		Binaries: []string{"opera"},
		Paths: []string{
			"{localappdata}/Programs/Opera/opera.exe",
			"/Applications/Opera.app/Contents/MacOS/Opera",
			"{home}/.config/opera",
		},
	},
	{
		Name: "opera_gx", Label: "Opera GX",
		Binaries: []string{"opera-gx"},
		Paths: []string{
			"{localappdata}/Programs/Opera GX/opera.exe",
			"{localappdata}/Programs/Opera GX/launcher.exe",
			"{appdata}/Opera Software/Opera GX Stable",
			"/Applications/Opera GX.app/Contents/MacOS/Opera",
			"{home}/Applications/Opera GX.app/Contents/MacOS/Opera",
			"{home}/.config/opera-gx",
			"{home}/.var/app/com.opera.OperaGX/config/opera-gx",
		},
	},
	{
		Name: "safari", Label: "Safari",
		Paths: []string{
			"/Applications/Safari.app/Contents/MacOS/Safari",
		},
	},
}

func operaGXProfileDirWith(home string, env map[string]string, isDir func(string) bool) string {
	roaming := firstNonEmptyString(env["APPDATA"], env["AppData"])
	if roaming == "" && home != "" {
		roaming = home + "/AppData/Roaming"
	}
	candidates := []string{}
	if roaming != "" {
		candidates = append(candidates, normalizePath(roaming+"/Opera Software/Opera GX Stable"))
	}
	if home != "" {
		candidates = append(candidates,
			normalizePath(home+"/Library/Application Support/com.operasoftware.OperaGX"),
			normalizePath(home+"/.config/opera-gx"),
		)
	}
	for _, candidate := range candidates {
		if candidate != "" && isDir(candidate) {
			return candidate
		}
	}
	return ""
}

func resolveCookieBrowserArgWith(browser, home string, env map[string]string, isDir func(string) bool) string {
	browser = strings.TrimSpace(browser)
	switch browser {
	case "":
		return ""
	case "opera_gx":
		if path := operaGXProfileDirWith(home, env, isDir); path != "" {
			return "opera:" + path
		}
		return "opera"
	default:
		return browser
	}
}

// CookieBrowserArg maps a ytd browser name to the value yt-dlp expects for
// --cookies-from-browser. Opera GX is detected as its own entry but yt-dlp only
// knows "opera", so we point it at the GX profile directory.
func CookieBrowserArg(browser string) string {
	return resolveCookieBrowserArgWith(browser, HomeDir(), EnvironMap(), func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	})
}

// BrowserLabel is the human name for a yt-dlp browser identifier. An unknown
// name is returned unchanged, which keeps a saved value visible.
func BrowserLabel(name string) string {
	name = strings.TrimSpace(name)
	for _, probe := range browserProbes {
		if probe.Name == name {
			return probe.Label
		}
	}
	return name
}

// DetectBrowsers lists the browsers installed on this machine. It touches the
// filesystem, so the settings page calls it lazily when the user opens the
// browser option, never at startup.
func DetectBrowsers() []Browser {
	return detectBrowsers(HomeDir(), EnvironMap(), exec.LookPath, pathExists)
}

func detectBrowsers(home string, env map[string]string,
	lookPath func(string) (string, error), exists func(string) bool) []Browser {
	vars := map[string]string{
		"home":           home,
		"userprofile":    firstNonEmptyString(env["USERPROFILE"], home),
		"localappdata":   env["LOCALAPPDATA"],
		"appdata":        env["APPDATA"],
		"programfiles":   firstNonEmptyString(env["PROGRAMFILES"], env["ProgramFiles"]),
		"programfiles86": firstNonEmptyString(env["PROGRAMFILES(X86)"], env["ProgramFiles(x86)"], env["PROGRAMFILES(x86)"]),
	}

	detected := make([]Browser, 0, len(browserProbes))
	for _, probe := range browserProbes {
		found := false
		for _, binary := range probe.Binaries {
			if _, err := lookPath(binary); err == nil {
				found = true
				break
			}
		}
		if !found {
			for _, template := range probe.Paths {
				candidate, ok := expandPathTemplate(template, vars)
				if ok && exists(candidate) {
					found = true
					break
				}
			}
		}
		if found {
			detected = append(detected, Browser{Name: probe.Name, Label: probe.Label})
		}
	}
	return detected
}

// expandPathTemplate replaces {name} placeholders with normalized paths. It
// reports false when a placeholder has no value, so a Windows-only template is
// skipped on Linux instead of matching a bogus path.
func expandPathTemplate(template string, vars map[string]string) (string, bool) {
	out := template
	for {
		start := strings.IndexByte(out, '{')
		if start < 0 {
			break
		}
		end := strings.IndexByte(out[start:], '}')
		if end < 0 {
			break
		}
		end += start
		value := vars[out[start+1:end]]
		if value == "" {
			return "", false
		}
		out = out[:start] + normalizePath(value) + out[end+1:]
	}
	return normalizePath(out), true
}

func normalizePath(path string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	return path
}

func pathExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
