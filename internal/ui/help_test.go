package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestHelpOpensClosesAndTrapsKeys(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	focusQueue(model)

	press(model, "?")
	if !model.showHelp {
		t.Fatal("? did not open help")
	}
	view := model.View()
	if !strings.Contains(view, "ayuda") {
		t.Fatalf("help view missing title:\n%s", view)
	}
	if !strings.Contains(view, "Esc") || !strings.Contains(view, "?") {
		t.Fatalf("help view missing close hint:\n%s", view)
	}

	// While open, keys that normally mutate state must be ignored.
	jobsBefore := len(model.jobs)
	statusBefore := model.jobs[0].Status
	press(model, "d")
	press(model, "s")
	press(model, "x")
	press(model, "delete")
	press(model, "f")
	press(model, "/")
	press(model, "l")
	press(model, "q")

	if !model.showHelp {
		t.Fatal("help closed on an unrelated key")
	}
	if model.quitting {
		t.Fatal("q quit while help was open")
	}
	if len(model.jobs) != jobsBefore {
		t.Fatalf("jobs changed while help open: got %d want %d", len(model.jobs), jobsBefore)
	}
	if model.jobs[0].Status != statusBefore {
		t.Fatalf("status changed while help open: got %v want %v", model.jobs[0].Status, statusBefore)
	}
	if model.area == areaFilter || model.area == areaQueueFilter {
		t.Fatalf("filter focus changed while help open: area=%v", model.area)
	}

	// ? closes.
	press(model, "?")
	if model.showHelp {
		t.Fatal("? did not close help")
	}
	// No action was triggered by the close key.
	if model.quitting || len(model.jobs) != jobsBefore {
		t.Fatal("closing help triggered an action")
	}

	// Esc also closes.
	press(model, "?")
	if !model.showHelp {
		t.Fatal("? did not reopen help")
	}
	press(model, "esc")
	if model.showHelp {
		t.Fatal("esc did not close help")
	}
}

func TestHelpCoversFooterKeys(t *testing.T) {
	if !helpCoversFooter() {
		t.Fatal("help keymap does not cover every footer key")
	}

	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	focusQueue(model)

	press(model, "?")
	helpView := model.View()
	for _, b := range downloadsFooterBindings() {
		if !strings.Contains(helpView, b.Keys) {
			t.Errorf("help view missing downloads footer key %q", b.Keys)
		}
	}
	for _, b := range downloadsFooterTail() {
		if !strings.Contains(helpView, b.Keys) {
			t.Errorf("help view missing downloads tail key %q", b.Keys)
		}
	}

	// Settings footer keys (browse mode).
	model.showHelp = false
	model.page = pageSettings
	model.settings.mode = settingsBrowse
	press(model, "?")
	helpView = model.View()
	segs, tail := settingsFooterBindings(settingsBrowse, false)
	for _, b := range segs {
		if !strings.Contains(helpView, b.Keys) {
			t.Errorf("help view missing settings footer key %q", b.Keys)
		}
	}
	for _, b := range tail {
		if !strings.Contains(helpView, b.Keys) {
			t.Errorf("help view missing settings tail key %q", b.Keys)
		}
	}

	// Footer is rendered from the same keymap source.
	model.showHelp = false
	model.page = pageDownloads
	footer := model.footerView()
	for _, b := range downloadsFooterTail() {
		if !strings.Contains(footer, b.Keys) {
			t.Errorf("downloads footer missing %q: %s", b.Keys, footer)
		}
	}
}

func TestHelpDoesNotOpenFromTextInputs(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*Model)
		area  area
		check func(*Model) string
	}{
		{
			name:  "url",
			setup: func(m *Model) { m.setArea(areaURL) },
			area:  areaURL,
			check: func(m *Model) string { return m.urlInput.Value() },
		},
		{
			name:  "format filter",
			setup: func(m *Model) { m.setArea(areaFilter) },
			area:  areaFilter,
			check: func(m *Model) string { return m.filterInput.Value() },
		},
		{
			name: "queue filter",
			setup: func(m *Model) {
				m.setArea(areaQueueFilter)
			},
			area:  areaQueueFilter,
			check: func(m *Model) string { return m.queueFilterInput.Value() },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := newModel(t, Options{})
			analyzedRow(t, model, "https://example.test/a")
			tc.setup(model)
			press(model, "?")

			if model.showHelp {
				t.Fatalf("? opened help from %s", tc.name)
			}
			if model.area != tc.area {
				t.Fatalf("area changed from %s: got %v", tc.name, model.area)
			}
			if got := tc.check(model); !strings.Contains(got, "?") {
				t.Fatalf("? was not typed into %s: %q", tc.name, got)
			}
		})
	}
}

func TestHelpViewFitsMinTerminalSize(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.Update(tea.WindowSizeMsg{Width: 76, Height: 24})
	focusQueue(model)
	press(model, "?")

	view := model.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 24 {
		t.Fatalf("help view height = %d, want 24", len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > 76 {
			t.Fatalf("help view line %d width = %d, want <= 76: %q", i, w, line)
		}
	}
	if !strings.Contains(view, "ayuda") {
		t.Fatalf("help view missing title:\n%s", view)
	}
	if !strings.Contains(view, "cerrar") {
		t.Fatalf("help view missing close hint:\n%s", view)
	}
}

func TestHelpDoesNotOpenFromEditor(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	focusQueue(model)
	press(model, "e")
	if model.editor == nil {
		t.Fatal("editor did not open")
	}
	press(model, "?")
	if model.showHelp {
		t.Fatal("? opened help from editor")
	}
	if model.editor == nil {
		t.Fatal("editor was closed by ?")
	}
	// editor is still active (it ignored '?' as unknown key, which is fine)
}

func TestHelpOpensFromSettingsBrowseMode(t *testing.T) {
	model := newModel(t, Options{})
	press(model, "f2")
	if model.page != pageSettings {
		t.Fatal("did not open settings")
	}
	press(model, "?")
	if !model.showHelp {
		t.Fatal("? did not open help from settings browse mode")
	}
	view := model.View()
	if !strings.Contains(view, "ayuda") {
		t.Fatalf("help view missing title:\n%s", view)
	}
	press(model, "esc")
	if model.showHelp {
		t.Fatal("esc did not close help")
	}
	if model.page != pageSettings {
		t.Fatal("closing help left settings page")
	}
}

func TestHelpDoesNotOpenFromSettingsTextInput(t *testing.T) {
	model := newModel(t, Options{})
	press(model, "f2")
	// move to outdir row and enter edit mode
	model.settings.row = settingsRowOutDir
	press(model, "enter")
	if model.settings.mode != settingsEditOutDir {
		t.Fatalf("not in outdir edit mode: %v", model.settings.mode)
	}
	press(model, "?")
	if model.showHelp {
		t.Fatal("? opened help from settings text input")
	}
	if !strings.Contains(model.settings.outdirInput.Value(), "?") {
		t.Fatalf("? not typed into outdir input: %q", model.settings.outdirInput.Value())
	}
}
