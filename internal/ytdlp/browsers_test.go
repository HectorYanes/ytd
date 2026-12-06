package ytdlp

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func browserNames(browsers []Browser) string {
	names := make([]string, len(browsers))
	for index, browser := range browsers {
		names[index] = browser.Name
	}
	return strings.Join(names, ",")
}

func TestDetectBrowsersFindsBinariesOnPATH(t *testing.T) {
	lookPath := func(name string) (string, error) {
		switch name {
		case "google-chrome":
			return "/usr/bin/google-chrome", nil
		case "firefox":
			return "/usr/bin/firefox", nil
		}
		return "", errors.New("not found")
	}
	got := detectBrowsers("/home/u", map[string]string{}, lookPath, func(string) bool { return false })
	if names := browserNames(got); names != "chrome,firefox" {
		t.Errorf("browsers = %q, want chrome,firefox", names)
	}
	if got[0].Label != "Google Chrome" || got[1].Label != "Firefox" {
		t.Errorf("labels = %q/%q", got[0].Label, got[1].Label)
	}
}

func TestDetectBrowsersFindsLinuxProfilesWithoutABinary(t *testing.T) {
	want := filepath.Join("/home/u", ".config", "BraveSoftware", "Brave-Browser")
	exists := func(path string) bool { return path == want }
	got := detectBrowsers("/home/u", map[string]string{},
		func(string) (string, error) { return "", errors.New("not found") }, exists)
	if names := browserNames(got); names != "brave" {
		t.Errorf("browsers = %q, want brave", names)
	}
}

func TestDetectBrowsersExpandsWindowsLocations(t *testing.T) {
	wantChrome := "C:/Program Files/Google/Chrome/Application/chrome.exe"
	wantBrave := "C:/Users/helen/AppData/Local/BraveSoftware/Brave-Browser/Application/brave.exe"
	exists := func(path string) bool { return path == wantChrome || path == wantBrave }
	env := map[string]string{
		"PROGRAMFILES":      `C:\Program Files`,
		"LOCALAPPDATA":      `C:\Users\helen\AppData\Local`,
		"USERPROFILE":       `C:\Users\helen`,
		"PROGRAMFILES(X86)": `C:\Program Files (x86)`,
	}
	got := detectBrowsers(`C:\Users\helen`, env,
		func(string) (string, error) { return "", errors.New("not found") }, exists)
	if names := browserNames(got); names != "chrome,brave" {
		t.Errorf("browsers = %q, want chrome,brave", names)
	}
}

func TestDetectBrowsersDoesNotRepeatABrowser(t *testing.T) {
	lookPath := func(name string) (string, error) {
		if name == "firefox" {
			return "/usr/bin/firefox", nil
		}
		return "", errors.New("not found")
	}
	profile := filepath.Join("/home/u", ".mozilla", "firefox")
	got := detectBrowsers("/home/u", map[string]string{}, lookPath,
		func(path string) bool { return path == profile })
	if names := browserNames(got); names != "firefox" {
		t.Errorf("browsers = %q, want one firefox", names)
	}
}

func TestDetectBrowsersReturnsNothingWhenNoBrowserIsInstalled(t *testing.T) {
	got := detectBrowsers("/home/u", map[string]string{},
		func(string) (string, error) { return "", errors.New("not found") },
		func(string) bool { return false })
	if len(got) != 0 {
		t.Errorf("browsers = %+v", got)
	}
}

func TestDetectBrowsersUsesYtDlpNames(t *testing.T) {
	valid := map[string]bool{
		"chrome": true, "chromium": true, "firefox": true, "edge": true,
		"brave": true, "opera": true, "safari": true, "vivaldi": true,
	}
	for _, probe := range browserProbes {
		if !valid[probe.Name] {
			t.Errorf("probe %q is not a yt-dlp browser name", probe.Name)
		}
	}
}
