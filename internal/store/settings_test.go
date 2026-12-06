package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "ytd", "settings.json")
	want := Settings{OutDir: "/home/u/Videos", CookiesBrowser: "firefox"}
	if err := SaveSettings(path, want); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, warning := LoadSettings(path)
	if warning != "" {
		t.Fatalf("warning = %q", warning)
	}
	if got != want {
		t.Errorf("settings = %+v, want %+v", got, want)
	}
}

func TestLoadSettingsMissingFileIsEmpty(t *testing.T) {
	got, warning := LoadSettings(filepath.Join(t.TempDir(), "nope", "settings.json"))
	if warning != "" || got != (Settings{}) {
		t.Errorf("settings = %+v warning = %q", got, warning)
	}
}

func TestLoadSettingsIgnoresCorruptFileWithAWarning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, warning := LoadSettings(path)
	if got != (Settings{}) {
		t.Errorf("settings = %+v", got)
	}
	if !strings.Contains(warning, "unreadable") {
		t.Errorf("warning = %q, want an unreadable-file message", warning)
	}
}

func TestSaveSettingsCreatesTheDirectoryAndLeavesNoTemporaryFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "ytd")
	path := filepath.Join(dir, "settings.json")
	for index := 0; index < 2; index++ {
		if err := SaveSettings(path, Settings{OutDir: "/videos", CookiesBrowser: "chrome"}); err != nil {
			t.Fatalf("save %d: %v", index, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".settings-") {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}
}
