package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ytd/internal/ytdlp"
)

func TestSettingsShowsThePluginsRow(t *testing.T) {
	model := newModel(t, Options{})
	press(model, "f2")
	view := model.View()
	// The row value names ffmpeg only when it is installed or its origin is
	// printed, so assert on the section and the install action instead: both
	// render on every machine, with or without ffmpeg.
	if !strings.Contains(view, "complementos") || !strings.Contains(view, "instalado") {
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

func TestInstallStartsOnASupportedPlatform(t *testing.T) {
	if !ytdlp.FFmpegInstallAvailable() {
		t.Skip("no portable ffmpeg build on this platform")
	}
	model := newModel(t, Options{})
	model.ffmpeg = ""
	model.ffmpegOrigin = ""

	cmd := model.startFFmpegInstall()

	if cmd == nil {
		t.Fatal("install should start")
	}
	if !model.ffmpegInstalling {
		t.Error("install state should be on")
	}
	model.cancelFFmpegInstall()
	if model.ffmpegInstalling {
		t.Error("cancel should clear the install state")
	}
}

func TestPluginValueNamesTheDownloadSize(t *testing.T) {
	if !ytdlp.FFmpegInstallAvailable() {
		t.Skip("no portable ffmpeg build on this platform")
	}
	model := newModel(t, Options{})
	model.ffmpeg = ""
	model.ffmpegOrigin = ""

	got := model.ffmpegPluginValue()

	if !strings.Contains(got, "no instalado") || !strings.Contains(got, ytdlp.FFmpegInstallSize()) {
		t.Errorf("value = %q, want the download size %q", got, ytdlp.FFmpegInstallSize())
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

func TestRemoveFFmpegKeyAsksForConfirmation(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("HOME", cache)

	dir, err := ytdlp.ManagedBinDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ytdlp.FFmpegName())
	if err := os.WriteFile(path, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	model := newModel(t, Options{})
	press(model, "f2")
	press(model, "down")
	press(model, "down")
	if model.settings.row != settingsRowPlugins {
		t.Fatalf("row = %d, want plugins", model.settings.row)
	}

	press(model, "d")
	if model.confirm == nil || model.confirm.kind != confirmRemoveFFmpeg {
		t.Fatal("d on plugins row should ask for confirmation")
	}
	press(model, "n")
	if model.confirm != nil {
		t.Fatal("cancel should close the confirmation")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cancel removed the managed ffmpeg: %v", err)
	}

	press(model, "d")
	if model.confirm == nil {
		t.Fatal("d should ask for confirmation again")
	}
	press(model, "y")
	if model.confirm != nil {
		t.Fatal("confirm should close after accepting")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("managed ffmpeg should be removed after confirmation")
	}
}
