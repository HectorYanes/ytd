package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/store"
)

func TestViewShowsTooSmallTerminalState(t *testing.T) {
	sizes := [][2]int{{70, 22}, {40, 10}, {75, 24}, {76, 23}}
	for _, size := range sizes {
		m := newModel(t, Options{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		analyzedRow(t, m, "https://example.test/a")
		view := m.View()
		if !strings.Contains(view, "terminal demasiado chico") {
			t.Fatalf("%dx%d: missing too-small message:\n%s", size[0], size[1], view)
		}
		if !strings.Contains(view, "mínimo 76x24") {
			t.Fatalf("%dx%d: missing minimum size hint:\n%s", size[0], size[1], view)
		}
		if !strings.Contains(view, "q") {
			t.Fatalf("%dx%d: missing quit hint:\n%s", size[0], size[1], view)
		}
		lines := strings.Split(view, "\n")
		if len(lines) != size[1] {
			t.Fatalf("%dx%d: got %d lines", size[0], size[1], len(lines))
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w > size[0] {
				t.Fatalf("%dx%d: line %d width %d > %d: %q", size[0], size[1], i, w, size[0], line)
			}
		}
	}
}

func TestViewTooSmallTakesPrecedenceOverEditor(t *testing.T) {
	m := newModel(t, Options{})
	m.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	m.editor = &editor{}
	view := m.View()
	if !strings.Contains(view, "terminal demasiado chico") {
		t.Fatalf("too-small state should take precedence over editor:\n%s", view)
	}
}

func TestTruncateUsesDisplayCells(t *testing.T) {
	got := truncate("你好世界", 5) // 4 CJK chars = 8 cells
	if w := ansi.StringWidth(got); w > 5 {
		t.Fatalf("width %d > 5: %q", w, got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("expected ellipsis: %q", got)
	}

	got = truncate("🎬🎬🎬ab", 5)
	if w := ansi.StringWidth(got); w > 5 {
		t.Fatalf("emoji width %d > 5: %q", w, got)
	}

	// ASCII still works.
	if got := truncate("hello", 10); got != "hello" {
		t.Fatalf("short ascii changed: %q", got)
	}
	if got := truncate("hello world", 6); got != "hello…" {
		t.Fatalf("ascii truncation: %q", got)
	}
}

func TestFlushTickNotScheduledWhenClean(t *testing.T) {
	m := newModel(t, Options{StatePath: filepath.Join(t.TempDir(), "queue.json")})
	if cmd := m.flushCmd(); cmd != nil {
		t.Fatal("flush tick should not be scheduled when nothing is dirty")
	}
}

func TestFlushTickReschedulesOnlyWhileDirty(t *testing.T) {
	m := newModel(t, Options{StatePath: filepath.Join(t.TempDir(), "queue.json")})
	m.markDirty()
	cmd := m.flushCmd()
	if cmd == nil {
		t.Fatal("dirty queue should schedule a flush tick")
	}
	_, got := m.Update(flushMsg{})
	if got != nil {
		t.Fatal("flush tick should not reschedule after a clean save")
	}
}

func TestFlushTickRetriesAfterSaveFailure(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "not-a-file")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	m := newModel(t, Options{StatePath: filepath.Join(dir, "queue.json")})
	m.store = store.New(bad)
	m.markDirty()
	_ = m.flushCmd() // arm the tick
	_, cmd := m.Update(flushMsg{})
	if !m.dirty {
		t.Fatal("dirty should remain set after a failed save")
	}
	if cmd == nil {
		t.Fatal("flush should reschedule after a failed save")
	}
}
