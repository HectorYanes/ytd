package ui

import (
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// stubClipboard replaces the clipboard source for one test.
func stubClipboard(t *testing.T, text string, err error) {
	t.Helper()
	previous := readClipboard
	readClipboard = func() (string, error) { return text, err }
	t.Cleanup(func() { readClipboard = previous })
}

// pressCtrlV sends Ctrl+V and then dispatches the message its command returns,
// which is the round trip bubbletea performs in the real program.
func pressCtrlV(t *testing.T, model *Model) {
	t.Helper()
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	if cmd == nil {
		t.Fatal("ctrl+v produced no command")
	}
	model.Update(cmd())
}

func TestCtrlVPastesIntoFocusedInput(t *testing.T) {
	const text = "https://example.test/watch?v=abc"
	stubClipboard(t, text, nil)

	model := newModel(t, Options{})
	model.setArea(areaURL)

	pressCtrlV(t, model)
	if got := model.urlInput.Value(); got != text {
		t.Errorf("URL bar after Ctrl+V = %q, want %q", got, text)
	}

	model.setArea(areaFilter)
	pressCtrlV(t, model)
	if got := model.filterInput.Value(); got != text {
		t.Errorf("filter after Ctrl+V = %q, want %q", got, text)
	}
}

func TestCtrlVPastesIntoOutDirEditor(t *testing.T) {
	const text = "/tmp/opencode/videos"
	stubClipboard(t, text, nil)

	model := newModel(t, Options{})
	model.openPage(pageSettings)
	model.startOutDirEdit()
	model.settings.outdirInput.SetValue("")

	pressCtrlV(t, model)
	if got := model.settings.outdirInput.Value(); got != text {
		t.Errorf("output directory after Ctrl+V = %q, want %q", got, text)
	}
}

func TestCtrlVWithBrokenClipboardLeavesInputAlone(t *testing.T) {
	stubClipboard(t, "", errors.New("no clipboard utility"))

	model := newModel(t, Options{})
	model.setArea(areaURL)

	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	if cmd == nil {
		t.Fatal("ctrl+v produced no command")
	}
	model.Update(cmd())
	if got := model.urlInput.Value(); got != "" {
		t.Errorf("URL bar after a broken Ctrl+V = %q, want empty", got)
	}
}

func TestTerminalPasteStillInserts(t *testing.T) {
	const text = "https://example.test/watch?v=abc"
	model := newModel(t, Options{})
	model.setArea(areaURL)

	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	if got := model.urlInput.Value(); got != text {
		t.Errorf("URL bar after terminal paste = %q, want %q", got, text)
	}
}
