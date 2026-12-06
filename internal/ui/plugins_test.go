package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSettingsShowsThePluginsRow(t *testing.T) {
	model := newModel(t, Options{})
	press(model, "f2")
	view := model.View()
	if !strings.Contains(view, "complementos") || !strings.Contains(view, "ffmpeg") {
		t.Fatalf("settings should show the Complementos section:\n%s", view)
	}

	// Two steps down from the output folder reach the plugins row.
	press(model, "down")
	press(model, "down")
	if model.settings.row != settingsRowPlugins {
		t.Errorf("row = %d, want plugins", model.settings.row)
	}
}

func TestPluginValueNamesTheOrigin(t *testing.T) {
	model := newModel(t, Options{})
	model.ffmpegOrigin = "managed (/cache/ffmpeg)"
	got := model.ffmpegPluginValue()
	if !strings.Contains(got, "instalado") || !strings.Contains(got, "managed") {
		t.Errorf("value = %q", got)
	}
}

func TestApplyFFmpegUpdatesModelAndManager(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(path, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("YTD_FFMPEG", path)
	model := newModel(t, Options{})
	model.ffmpeg = ""
	model.ffmpegOrigin = ""

	model.applyFFmpeg()

	if model.ffmpeg != path {
		t.Errorf("ffmpeg = %q, want %q", model.ffmpeg, path)
	}
	if model.manager.FFmpegPath != path {
		t.Errorf("manager ffmpeg = %q, want %q", model.manager.FFmpegPath, path)
	}
}

func TestInstallRefusesOffWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("this checks the non-Windows path")
	}
	model := newModel(t, Options{})
	model.ffmpeg = ""
	model.ffmpegOrigin = ""

	cmd := model.startFFmpegInstall()

	if cmd != nil {
		t.Error("install should not start off Windows")
	}
	if model.ffmpegInstalling {
		t.Error("install state should stay off")
	}
	if !strings.Contains(model.notice, "Windows") {
		t.Errorf("notice = %q, want it to explain the platform", model.notice)
	}
}

func TestRemoveFFmpegWithoutAManagedCopyJustNotifies(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("HOME", cache)

	model := newModel(t, Options{})
	model.removeFFmpeg()

	if !strings.Contains(model.notice, "administrada") {
		t.Errorf("notice = %q, want it to say there is no managed copy", model.notice)
	}
}
