package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"ytd/internal/store"
	"ytd/internal/ytdlp"
)

func TestNewLoadsSavedSettings(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	wantDir := filepath.Join(t.TempDir(), "videos")
	if err := store.SaveSettings(settingsPath, store.Settings{OutDir: wantDir, CookiesBrowser: "firefox"}); err != nil {
		t.Fatal(err)
	}

	model := newModel(t, Options{SettingsPath: settingsPath})
	if model.outdir != wantDir {
		t.Errorf("outdir = %q, want %q", model.outdir, wantDir)
	}
	if model.cookiesBrowser != "firefox" {
		t.Errorf("cookies browser = %q, want firefox", model.cookiesBrowser)
	}
	if model.manager.OutDir != wantDir {
		t.Errorf("manager outdir = %q, want %q", model.manager.OutDir, wantDir)
	}
	if got := model.manager.CookiesBrowser(); got != "firefox" {
		t.Errorf("manager cookies browser = %q, want firefox", got)
	}
}

func TestTabsSwitchAndRender(t *testing.T) {
	model := newModel(t, Options{})
	view := model.View()
	if !strings.Contains(view, "Descargas") || !strings.Contains(view, "Ajustes") {
		t.Fatalf("the header should name both tabs:\n%s", view)
	}

	press(model, "f2")
	if model.page != pageSettings {
		t.Fatalf("F2 left the page at %v", model.page)
	}
	view = model.View()
	if !strings.Contains(view, "carpeta de salida") || !strings.Contains(view, "cookies desde") {
		t.Errorf("the settings page should list both settings:\n%s", view)
	}

	press(model, "f1")
	if model.page != pageDownloads {
		t.Errorf("F1 left the page at %v", model.page)
	}
	if !strings.Contains(model.View(), "cola") {
		t.Error("the downloads page should be back")
	}
}

func TestBrowserDetectionIsLazy(t *testing.T) {
	scans := 0
	model := newModel(t, Options{DetectBrowsers: func() []ytdlp.Browser {
		scans++
		return []ytdlp.Browser{{Name: "firefox", Label: "Firefox"}}
	}})
	if scans != 0 {
		t.Fatalf("startup scanned browsers %d times", scans)
	}

	press(model, "f2")
	press(model, "down")
	if scans != 0 {
		t.Fatalf("moving the settings cursor scanned browsers %d times", scans)
	}

	press(model, "enter")
	if scans != 1 {
		t.Errorf("opening the browser picker scanned %d times, want 1", scans)
	}
}

func TestChoosingBrowserPersistsAndReachesTheManager(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	model := newModel(t, Options{
		SettingsPath: settingsPath,
		DetectBrowsers: func() []ytdlp.Browser {
			return []ytdlp.Browser{{Name: "firefox", Label: "Firefox"}, {Name: "chrome", Label: "Google Chrome"}}
		},
	})

	press(model, "f2")
	press(model, "down")
	press(model, "enter")
	// The list starts at "(none)", so one step down is Firefox.
	press(model, "down")
	press(model, "enter")

	if model.cookiesBrowser != "firefox" {
		t.Errorf("cookies browser = %q, want firefox", model.cookiesBrowser)
	}
	if got := model.manager.CookiesBrowser(); got != "firefox" {
		t.Errorf("manager cookies browser = %q", got)
	}
	saved, warning := store.LoadSettings(settingsPath)
	if warning != "" {
		t.Fatalf("warning = %q", warning)
	}
	if saved.CookiesBrowser != "firefox" {
		t.Errorf("saved browser = %q", saved.CookiesBrowser)
	}

	// Reopening the picker starts on the current value.
	press(model, "enter")
	if model.settings.mode != settingsPickBrowser {
		t.Fatalf("mode = %v", model.settings.mode)
	}
	choices := model.browserChoices()
	if got := choices[model.settings.browserCursor].Name; got != "firefox" {
		t.Errorf("cursor starts on %q, want firefox", got)
	}
}

func TestEditingOutDirPersistsAndUpdatesTheManager(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	model := newModel(t, Options{SettingsPath: settingsPath})

	press(model, "f2")
	press(model, "enter")
	if model.settings.mode != settingsEditOutDir {
		t.Fatalf("mode = %v, want edit", model.settings.mode)
	}
	want := filepath.Join(t.TempDir(), "videos")
	model.settings.outdirInput.SetValue(want)
	press(model, "enter")

	if model.outdir != want {
		t.Errorf("outdir = %q, want %q", model.outdir, want)
	}
	if model.manager.OutDir != want {
		t.Errorf("manager outdir = %q", model.manager.OutDir)
	}
	if model.settings.mode != settingsBrowse {
		t.Errorf("mode = %v, want browse", model.settings.mode)
	}
	saved, warning := store.LoadSettings(settingsPath)
	if warning != "" {
		t.Fatalf("warning = %q", warning)
	}
	if saved.OutDir != want {
		t.Errorf("saved outdir = %q", saved.OutDir)
	}
}

func TestEmptyOutDirIsRejected(t *testing.T) {
	model := newModel(t, Options{})
	before := model.outdir
	press(model, "f2")
	press(model, "enter")
	model.settings.outdirInput.SetValue("   ")
	press(model, "enter")

	if model.outdir != before {
		t.Errorf("outdir = %q, want the previous %q", model.outdir, before)
	}
	if model.settings.mode != settingsEditOutDir {
		t.Errorf("mode = %v, want to stay editing", model.settings.mode)
	}
}

func TestCorruptSettingsWarnButDoNotBlockStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := newModel(t, Options{SettingsPath: path})
	found := false
	for _, entry := range model.logLines {
		if strings.Contains(entry.text, "settings:") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("the log should warn about the corrupt settings file: %+v", model.logLines)
	}
}

func TestClickingTheSettingsTabSwitchesPages(t *testing.T) {
	model := newModel(t, Options{})
	model.View()
	region := model.hit.tabs[pageSettings]
	if region[1] <= region[0] {
		t.Fatalf("no clickable settings tab: %v", region)
	}
	model.Update(tea.MouseMsg{
		X: region[0] + 1, Y: 0,
		Action: tea.MouseActionPress, Button: tea.MouseButtonLeft,
	})
	if model.page != pageSettings {
		t.Errorf("page = %v, want settings", model.page)
	}
}

func TestNormalizeOutDir(t *testing.T) {
	cases := map[string]string{
		"~/Videos":   "/home/u/Videos",
		"Videos":     "/home/u/Videos",
		"  /abs/x  ": "/abs/x",
		"":           "",
		"~":          "/home/u",
	}
	for input, want := range cases {
		if got := normalizeOutDir(input, "/home/u"); got != want {
			t.Errorf("normalizeOutDir(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSubtitleEmbedModeRequiresFFmpeg(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	model := newModel(t, Options{SettingsPath: settingsPath})
	// no ffmpeg available in test model by default
	model.ffmpeg = ""
	model.subtitleMode = store.SubtitleModeSidecar
	model.subtitlesEnabled = true

	press(model, "f2") // settings
	// move to subtitle mode row (outdir,cookies,plugins,subtitles,langs,mode)
	for i := 0; i < settingsRowSubtitleMode; i++ {
		press(model, "down")
	}
	press(model, "enter") // try to enable embed

	if model.subtitleMode != store.SubtitleModeSidecar {
		t.Fatalf("subtitle mode = %q, want sidecar when ffmpeg missing", model.subtitleMode)
	}
	if !strings.Contains(model.notice, "instalar ffmpeg") {
		t.Fatalf("notice = %q, want ffmpeg warning", model.notice)
	}
	saved, _ := store.LoadSettings(settingsPath)
	if saved.SubtitleMode != store.SubtitleModeSidecar {
		t.Fatalf("saved subtitle mode = %q, want sidecar", saved.SubtitleMode)
	}
}

func TestSubtitleEmbedModeCanBeEnabledWhenFFmpegPresent(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	model := newModel(t, Options{SettingsPath: settingsPath})
	model.ffmpeg = "/usr/bin/ffmpeg"
	model.subtitleMode = store.SubtitleModeSidecar
	model.subtitlesEnabled = true

	press(model, "f2")
	for i := 0; i < settingsRowSubtitleMode; i++ {
		press(model, "down")
	}
	press(model, "enter")

	if model.subtitleMode != store.SubtitleModeEmbed {
		t.Fatalf("subtitle mode = %q, want embed", model.subtitleMode)
	}
	saved, _ := store.LoadSettings(settingsPath)
	if saved.SubtitleMode != store.SubtitleModeEmbed {
		t.Fatalf("saved subtitle mode = %q, want embed", saved.SubtitleMode)
	}
}

func TestSubtitleRowsHiddenWhenSubtitlesDisabled(t *testing.T) {
	model := newModel(t, Options{})
	model.subtitlesEnabled = false
	press(model, "f2")

	view := model.View()
	if strings.Contains(view, "idiomas de subtítulos") {
		t.Fatalf("disabled subtitles should hide language row:\n%s", view)
	}
	if strings.Contains(view, "modo de subtítulos") {
		t.Fatalf("disabled subtitles should hide mode row:\n%s", view)
	}
	if !strings.Contains(view, "subtítulos") {
		t.Fatalf("subtitles toggle row should still be visible:\n%s", view)
	}
}

func TestSubtitleRowsShownWhenSubtitlesEnabled(t *testing.T) {
	model := newModel(t, Options{})
	model.subtitlesEnabled = true
	press(model, "f2")

	view := model.View()
	if !strings.Contains(view, "idiomas de subtítulos") {
		t.Fatalf("enabled subtitles should show language row:\n%s", view)
	}
	if !strings.Contains(view, "modo de subtítulos") {
		t.Fatalf("enabled subtitles should show mode row:\n%s", view)
	}
}

func TestSubtitleRowsNotReachableWhenDisabled(t *testing.T) {
	model := newModel(t, Options{})
	model.subtitlesEnabled = false
	press(model, "f2")
	for i := 0; i < 10; i++ {
		press(model, "down")
	}
	if model.settings.row != settingsRowTheme {
		t.Fatalf("cursor row = %d, want theme row %d when disabled (subtitle rows skipped)", model.settings.row, settingsRowTheme)
	}
	press(model, "up")
	if model.settings.row != settingsRowSubtitles {
		t.Fatalf("up from theme should skip hidden subtitle rows to subtitles, got %d", model.settings.row)
	}
	press(model, "end")
	if model.settings.row != settingsRowTheme {
		t.Fatalf("end row = %d, want %d", model.settings.row, settingsRowTheme)
	}
}

func TestDisablingSubtitlesClampsCursorOffHiddenRows(t *testing.T) {
	model := newModel(t, Options{})
	model.subtitlesEnabled = true
	model.settings.row = settingsRowSubtitleMode
	model.toggleSubtitlesEnabled() // disables
	if model.subtitlesEnabled {
		t.Fatal("expected subtitles disabled")
	}
	if model.settings.row != settingsRowSubtitles {
		t.Fatalf("clamped row = %d, want %d", model.settings.row, settingsRowSubtitles)
	}
}
