package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestNoticeIncludesSeverityPrefix(t *testing.T) {
	model := newModel(t, Options{})
	model.notifyWarn("something happened")
	if got := model.noticeText(); got != "aviso: something happened" {
		t.Fatalf("noticeText() = %q, want aviso prefix", got)
	}
	model.notifyError("boom")
	if got := model.noticeText(); got != "error: boom" {
		t.Fatalf("noticeText() = %q, want error prefix", got)
	}
}

func TestCompletedPathMissingSelectionLogsAndNotifies(t *testing.T) {
	model := newModel(t, Options{})
	if _, ok := model.completedPath(); ok {
		t.Fatal("expected no completed path")
	}
	if got := model.noticeText(); got != "aviso: Nada seleccionado." {
		t.Fatalf("notice = %q, want aviso-prefixed missing selection", got)
	}
	found := false
	for _, entry := range model.logLines {
		if entry.text == "Nada seleccionado." {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected missing-selection notice to also be logged, got %#v", model.logLines)
	}
}

func TestFooterKeepsFullFooterWhenNoticeActive(t *testing.T) {
	model := newModel(t, Options{})
	model.width = 220
	model.height = 30
	analyzedRow(t, model, "https://example.test/a")

	model.notifyWarn("test notice")
	view := ansi.Strip(model.View())

	for _, want := range []string{"tab panel", "? ayuda", "q salir"} {
		if !strings.Contains(view, want) {
			t.Fatalf("footer should keep %q visible with active notice, got view:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "aviso: test notice") {
		t.Fatalf("footer should show notice with severity prefix, got view:\n%s", view)
	}
}
