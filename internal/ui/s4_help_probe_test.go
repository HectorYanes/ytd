package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
)

func helpViewHasBinding(view string, b keyBinding) bool {
	for _, line := range strings.Split(ansi.Strip(view), "\n") {
		if normalized := strings.Join(strings.Fields(line), " "); strings.Contains(normalized, b.Keys+" "+b.Label) {
			return true
		}
	}
	return false
}

func assertHelpState(t *testing.T, model *Model, jobs []format.Job, focus int, area area, page page, quitting bool, row int, mode settingsMode) {
	t.Helper()
	if !model.showHelp {
		t.Fatal("help closed")
	}
	if model.quitting != quitting || model.focus != focus || model.area != area || model.page != page {
		t.Fatalf("modal leaked a key: quit=%v focus=%d area=%v page=%v", model.quitting, model.focus, model.area, model.page)
	}
	if model.settings.row != row || model.settings.mode != mode {
		t.Fatalf("modal leaked a settings key: row=%d mode=%v", model.settings.row, model.settings.mode)
	}
	if len(model.jobs) != len(jobs) {
		t.Fatalf("jobs changed: %d -> %d", len(jobs), len(model.jobs))
	}
	for i := range jobs {
		if model.jobs[i].Status != jobs[i].Status || model.jobs[i].VideoID != jobs[i].VideoID || model.jobs[i].AudioID != jobs[i].AudioID || model.jobs[i].Path != jobs[i].Path {
			t.Fatalf("job %d changed: %+v -> %+v", i, jobs[i], model.jobs[i])
		}
	}
}

// S4: ? opens a modal; every key and mouse event is trapped until Esc or ? closes it.
func TestS4HelpTrapsGlobalActionsFromBodyAndSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		area area
	}{{"queue", areaQueue}, {"formats", areaFormats}, {"muxed", areaMuxed}} {
		t.Run(tc.name, func(t *testing.T) {
			model := newModel(t, Options{})
			analyzedRow(t, model, "https://example.test/a")
			model.area = tc.area
			jobs := append([]format.Job(nil), model.jobs...)
			focus, page, row, mode := model.focus, model.page, model.settings.row, model.settings.mode
			press(model, "?")
			if !model.showHelp {
				t.Fatal("? did not open help")
			}
			for _, key := range []string{"q", "delete", "backspace", "d", "s", "x", " ", "e", "f", "/", "l", "c", "r", "o", "h", "p", "shift+up", "shift+down", "tab", "shift+tab", "enter", "f1", "f2", "up", "down", "left", "right"} {
				press(model, key)
				assertHelpState(t, model, jobs, focus, tc.area, page, false, row, mode)
			}
			_ = model.View()
			if region := model.hit.tabs[pageSettings]; region[1] > region[0] {
				model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: region[0] + 1, Y: 0})
			}
			model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 2, Y: 10})
			model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, Y: 10})
			assertHelpState(t, model, jobs, focus, tc.area, page, false, row, mode)
			press(model, "?")
			if model.showHelp {
				t.Fatal("? did not close help")
			}
			press(model, "?")
			press(model, "esc")
			if model.showHelp {
				t.Fatal("esc did not close help")
			}
		})
	}

	t.Run("settings", func(t *testing.T) {
		model := newModel(t, Options{})
		press(model, "f2")
		model.settings.row = settingsRowPlugins
		jobs := append([]format.Job(nil), model.jobs...)
		press(model, "?")
		if !model.showHelp {
			t.Fatal("? did not open help from settings browse")
		}
		for _, key := range []string{"q", "d", "enter", " ", "f1", "f2", "down", "up", "home", "end", "tab", "shift+tab"} {
			press(model, key)
			assertHelpState(t, model, jobs, model.focus, model.area, pageSettings, false, settingsRowPlugins, settingsBrowse)
		}
		press(model, "esc")
		if model.showHelp || model.page != pageSettings {
			t.Fatalf("first esc should only close help: help=%v page=%v", model.showHelp, model.page)
		}
		press(model, "esc")
		if model.page != pageDownloads {
			t.Fatalf("second esc should leave settings: page=%v", model.page)
		}
	})
}

// S4: ? stays a literal character in text inputs, and never opens over the editor or picker.
func TestS4HelpDoesNotStealQuestionMarkFromInputs(t *testing.T) {
	inputCases := []struct {
		name  string
		setup func(*Model)
		area  area
		value func(*Model) string
	}{
		{"url", func(m *Model) { m.setArea(areaURL) }, areaURL, func(m *Model) string { return m.urlInput.Value() }},
		{"filter", func(m *Model) { press(m, "f") }, areaFilter, func(m *Model) string { return m.filterInput.Value() }},
		{"queue filter", func(m *Model) { press(m, "/") }, areaQueueFilter, func(m *Model) string { return m.queueFilterInput.Value() }},
	}
	for _, tc := range inputCases {
		t.Run(tc.name, func(t *testing.T) {
			model := newModel(t, Options{})
			analyzedRow(t, model, "https://example.test/a")
			tc.setup(model)
			press(model, "?")
			if model.showHelp || model.area != tc.area || !strings.Contains(tc.value(model), "?") {
				t.Fatalf("? was stolen: help=%v area=%v value=%q", model.showHelp, model.area, tc.value(model))
			}
		})
	}

	t.Run("editor", func(t *testing.T) {
		model := newModel(t, Options{})
		analyzedRow(t, model, "https://example.test/a")
		press(model, "e")
		press(model, "?")
		if model.showHelp || model.editor == nil {
			t.Fatalf("editor priority lost: help=%v editor=%v", model.showHelp, model.editor != nil)
		}
	})

	t.Run("settings outdir", func(t *testing.T) {
		model := newModel(t, Options{})
		press(model, "f2")
		model.settings.row = settingsRowOutDir
		press(model, "enter")
		press(model, "?")
		if model.showHelp || model.settings.mode != settingsEditOutDir || !strings.Contains(model.settings.outdirInput.Value(), "?") {
			t.Fatalf("outdir input stole ?: help=%v mode=%v value=%q", model.showHelp, model.settings.mode, model.settings.outdirInput.Value())
		}
	})

	t.Run("settings subtitle langs", func(t *testing.T) {
		model := newModel(t, Options{})
		press(model, "f2")
		model.subtitlesEnabled = true
		model.settings.row = settingsRowSubtitleLangs
		press(model, "enter")
		press(model, "?")
		if model.showHelp || model.settings.mode != settingsEditSubtitleLangs || !strings.Contains(model.settings.subtitleLangsInput.Value(), "?") {
			t.Fatalf("subtitle input stole ?: help=%v mode=%v value=%q", model.showHelp, model.settings.mode, model.settings.subtitleLangsInput.Value())
		}
	})

	t.Run("settings picker", func(t *testing.T) {
		model := newModel(t, Options{})
		press(model, "f2")
		model.settings.row = settingsRowCookies
		press(model, "enter")
		press(model, "?")
		if model.showHelp || model.settings.mode != settingsPickBrowser {
			t.Fatalf("picker priority lost: help=%v mode=%v", model.showHelp, model.settings.mode)
		}
	})
}

// S4: the footer and the help modal derive from the same keymap bindings.
func TestS4KeymapDrivesFooterAndHelp(t *testing.T) {
	origDownload, origHelp, origRemove := kbDownload, kbHelp, kbSetRemove
	defer func() { kbDownload, kbHelp, kbSetRemove = origDownload, origHelp, origRemove }()
	kbDownload = keyBinding{Keys: "Z", Label: "descargar prueba"}
	kbHelp = keyBinding{Keys: "H", Label: "ayuda prueba"}
	kbSetRemove = keyBinding{Keys: "R", Label: "quitar prueba"}

	model := newModel(t, Options{})
	model.Update(tea.WindowSizeMsg{Width: 240, Height: 80})
	analyzedRow(t, model, "https://example.test/a")
	downloadsFooter := ansi.Strip(model.footerView())
	for _, want := range []string{"Z descargar prueba", "H ayuda prueba"} {
		if !strings.Contains(downloadsFooter, want) {
			t.Errorf("downloads footer missing %q: %s", want, downloadsFooter)
		}
	}
	press(model, "?")
	for _, b := range []keyBinding{kbDownload, kbHelp, kbSetRemove} {
		if !helpViewHasBinding(model.View(), b) {
			t.Errorf("help missing mutated binding %q", b.footer())
		}
	}
	model.showHelp = false
	model.page = pageSettings
	settingsFooter := ansi.Strip(model.footerView())
	for _, want := range []string{"R quitar prueba", "H ayuda prueba"} {
		if !strings.Contains(settingsFooter, want) {
			t.Errorf("settings footer missing %q: %s", want, settingsFooter)
		}
	}
	press(model, "?")
	model.page = pageSettings
	for _, b := range []keyBinding{kbSetRemove, kbHelp} {
		if !helpViewHasBinding(model.View(), b) {
			t.Errorf("settings help missing mutated binding %q", b.footer())
		}
	}
}

// S4 acceptance: rendered help must show every binding the downloads and
// settings footers can show at that terminal size.
func TestS4HelpRenderedViewCoversEveryVisibleFooterBinding(t *testing.T) {
	sizes := [][2]int{{76, 24}, {80, 24}, {100, 30}, {120, 40}, {120, 50}}
	for _, size := range sizes {
		w, h := size[0], size[1]
		t.Run("downloads", func(t *testing.T) {
			model := newModel(t, Options{})
			model.Update(tea.WindowSizeMsg{Width: w, Height: h})
			analyzedRow(t, model, "https://example.test/a")
			footer := ansi.Strip(model.footerView())
			press(model, "?")
			help := model.View()
			for _, b := range append(downloadsFooterBindings(), downloadsFooterTail()...) {
				if strings.Contains(footer, b.footer()) && !helpViewHasBinding(help, b) {
					t.Errorf("%dx%d: downloads footer shows %q but rendered help does not", w, h, b.footer())
				}
			}
		})
		t.Run("settings", func(t *testing.T) {
			model := newModel(t, Options{})
			model.Update(tea.WindowSizeMsg{Width: w, Height: h})
			press(model, "f2")
			type modeCase struct {
				mode       settingsMode
				installing bool
			}
			var required []keyBinding
			seen := map[string]bool{}
			for _, tc := range []modeCase{
				{settingsBrowse, false}, {settingsEditOutDir, false},
				{settingsEditSubtitleLangs, false}, {settingsPickBrowser, false},
				{settingsBrowse, true},
			} {
				model.settings.mode, model.ffmpegInstalling = tc.mode, tc.installing
				footer := ansi.Strip(model.footerView())
				segs, tail := settingsFooterBindings(tc.mode, tc.installing)
				for _, b := range append(append([]keyBinding{}, segs...), tail...) {
					if strings.Contains(footer, b.footer()) && !seen[b.footer()] {
						seen[b.footer()] = true
						required = append(required, b)
					}
				}
			}
			model.settings.mode, model.ffmpegInstalling = settingsBrowse, false
			press(model, "?")
			help := model.View()
			for _, b := range required {
				if !helpViewHasBinding(help, b) {
					t.Errorf("%dx%d: settings footer can show %q but rendered help does not", w, h, b.footer())
				}
			}
		})
	}
}

// S4: help keeps the 70x22 layout invariant and closing restores the backdrop.
func TestS4HelpFitsMinTerminalSizeFromDownloadsAndSettings(t *testing.T) {
	for _, fromSettings := range []bool{false, true} {
		model := newModel(t, Options{})
		model.Update(tea.WindowSizeMsg{Width: 76, Height: 24})
		analyzedRow(t, model, "https://example.test/a")
		if fromSettings {
			press(model, "f2")
		}
		press(model, "?")
		view := model.View()
		lines := strings.Split(view, "\n")
		if len(lines) != 24 {
			t.Errorf("fromSettings=%v height=%d want 22", fromSettings, len(lines))
		}
		for i, line := range lines {
			if width := ansi.StringWidth(line); width > 76 {
				t.Errorf("fromSettings=%v line %d width=%d > 70", fromSettings, i, width)
			}
		}
		press(model, "esc")
		if model.showHelp || (fromSettings && model.page != pageSettings) {
			t.Errorf("fromSettings=%v close failed: help=%v page=%v", fromSettings, model.showHelp, model.page)
		}
	}
}
