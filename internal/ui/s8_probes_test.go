package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
	"ytd/internal/store"
)

func TestS8ProbeTooSmallBoundariesPrecedenceAndRestore(t *testing.T) {
	assertTooSmall := func(t *testing.T, m *Model, w, h int) {
		t.Helper()
		view := m.View()
		if strings.Contains(view, "╭─ log") || strings.Contains(view, "╭─ queue") {
			t.Errorf("%dx%d: normal layout rendered under minimum:\n%s", w, h, view)
		}
		lines := strings.Split(view, "\n")
		if len(lines) != h {
			t.Errorf("%dx%d: %d lines, want %d", w, h, len(lines), h)
		}
		for i, line := range lines {
			if lw := ansi.StringWidth(line); lw > w {
				t.Errorf("%dx%d: line %d width %d > %d: %q", w, h, i, lw, w, line)
			}
		}
		if w >= 22 && h >= 2 && !strings.Contains(view, "terminal demasiado chico") {
			t.Errorf("%dx%d: missing too-small message:\n%s", w, h, view)
		}
		if w >= 21 && h >= 2 && (!strings.Contains(view, fmt.Sprintf("mínimo %dx%d", minLogWidth, minLogHeight)) || !strings.Contains(view, "q salir")) {
			t.Errorf("%dx%d: missing minimum/quit hint:\n%s", w, h, view)
		}
	}
	for _, size := range [][2]int{{10, 3}, {40, 10}, {75, 24}, {76, 23}, {119, 23}, {75, 25}} {
		m := newModel(t, Options{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		analyzedRow(t, m, "https://example.test/a")
		assertTooSmall(t, m, size[0], size[1])
	}
	for _, size := range [][2]int{{76, 24}, {120, 40}} {
		m := newModel(t, Options{})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		analyzedRow(t, m, "https://example.test/a")
		if strings.Contains(m.View(), "terminal demasiado chico") {
			t.Errorf("%dx%d: too-small state at a valid size", size[0], size[1])
		}
	}

	// Editor and settings precedence plus exact restore after resize.
	editor := newModel(t, Options{})
	analyzedRow(t, editor, "https://example.test/a")
	editor.editor = newEditor(editor.jobs[0], editor.mergeFormat, false, "")
	normalEditor := editor.View()
	editor.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	assertTooSmall(t, editor, 40, 10)
	editor.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if got := editor.View(); got != normalEditor {
		t.Error("editor view did not restore after resize")
	}

	settings := newModel(t, Options{})
	settings.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	analyzedRow(t, settings, "https://example.test/a")
	settings.page = pageSettings
	normalSettings := settings.View()
	settings.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	assertTooSmall(t, settings, 40, 10)
	settings.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if got := settings.View(); got != normalSettings {
		t.Error("settings view did not restore after resize")
	}

	// l cannot force the log while too small.
	toggle := newModel(t, Options{})
	toggle.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	analyzedRow(t, toggle, "https://example.test/a")
	toggle.showLog = false
	for i := 0; i < 3; i++ {
		press(toggle, "l")
		if toggle.showLog {
			t.Fatalf("press %d: l forced showLog on a too-small terminal", i)
		}
		if strings.Contains(toggle.View(), "╭─ log") {
			t.Fatalf("press %d: log rendered on a too-small terminal", i)
		}
	}

	// Resizing back up restores the normal layout exactly.
	restore := newModel(t, Options{})
	normal := restore.View()
	restore.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	assertTooSmall(t, restore, 70, 22)
	restore.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if got := restore.View(); got != normal {
		t.Error("normal layout did not restore exactly after resizing back up")
	}
}

func TestS8ProbeTruncateDisplayCellsAndCallers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  string
		limit int
	}{
		{"cjk", "你好世界", 5},
		{"emoji", "🎬🎬🎬ab", 5},
		{"emoji-limit1", "🎬🎬", 1},
		{"combining", "e\u0301e\u0301e\u0301", 2},
		{"ansi", "\x1b[31mhola mundo\x1b[0m", 6},
		{"ansi-cjk", "\x1b[1m你好世界\x1b[0m", 5},
	} {
		got := truncate(tc.text, tc.limit)
		if w := ansi.StringWidth(got); w > tc.limit {
			t.Errorf("%s: limit %d got width %d: %q", tc.name, tc.limit, w, got)
		}
		if ansi.StringWidth(tc.text) > tc.limit && !strings.HasSuffix(ansi.Strip(got), "…") {
			t.Errorf("%s: limit %d missing ellipsis: %q", tc.name, tc.limit, got)
		}
	}
	for _, input := range []string{"你好世界", "🎬🎬🎬ab", "e\u0301e\u0301e\u0301", "\x1b[31m你好世界\x1b[0m"} {
		for lim := 0; lim <= 10; lim++ {
			got := truncate(input, lim)
			if lim <= 0 {
				if got != "" {
					t.Errorf("truncate(%q,%d) = %q, want empty", input, lim, got)
				}
				continue
			}
			if w := ansi.StringWidth(got); w > lim {
				t.Errorf("truncate(%q,%d) width %d > %d: %q", input, lim, w, lim, got)
			}
		}
	}
	for _, tc := range []struct {
		text  string
		limit int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello", 5, "hello"},
		{"hello world", 6, "hello…"},
		{"abcdef", 2, "a…"},
		{"hello", 1, "…"},
		{"", 0, ""},
	} {
		if got := truncate(tc.text, tc.limit); got != tc.want {
			t.Errorf("truncate(%q,%d) = %q, want %q", tc.text, tc.limit, got, tc.want)
		}
	}
	if joined := joinCells([]int{3, 4}, []string{"你好世界", "🎬🎬ab"}); ansi.StringWidth(joined) > 3+1+4 {
		t.Errorf("joinCells overflowed its columns: %q (width %d)", joined, ansi.StringWidth(joined))
	}
	for _, size := range [][2]int{{76, 24}, {100, 30}, {120, 40}} {
		m := newModel(t, Options{OutDir: "/home/someone/Downloads"})
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		analyzedRowWith(t, m, "https://example.test/a", fixtureResult("你好世界 🎬🎬🎬 一个非常长的视频标题 with ASCII"))
		m.notice = "mínimo 76x24 · 你好世界 · 🎬🎬🎬 · a very long notice that must truncate correctly"
		lines := strings.Split(m.View(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w > size[0] {
				t.Errorf("%dx%d: line %d width %d > %d: %q", size[0], size[1], i, w, size[0], line)
			}
		}
	}
}

func TestS8ProbeFlushTickLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "queue.json")
	seed := *format.NewJob(1, "https://example.test/a")
	m := newModel(t, Options{OutDir: "/home/someone/Downloads", StatePath: path, Seed: []format.Job{seed}})
	if m.dirty || m.flushScheduled || m.flushCmd() != nil {
		t.Fatal("clean model armed a flush tick")
	}
	if _, cmd := m.Update(noticeExpired{}); cmd != nil || m.flushScheduled {
		t.Fatal("clean timer update armed a flush tick")
	}
	if _, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40}); cmd != nil || m.flushScheduled {
		t.Fatal("clean resize armed a flush tick")
	}

	// A manager snapshot without a user key must mark dirty, arm one tick, and persist.
	job := m.jobs[0]
	job.Title = "Persisted"
	job.Status = format.Loaded
	job.Percent = 42
	_, cmd := m.Update(managerMsg{job: job})
	if !m.dirty || !m.flushScheduled || cmd == nil {
		t.Fatalf("manager snapshot dirty transition: dirty=%v scheduled=%v cmd=%v", m.dirty, m.flushScheduled, cmd != nil)
	}
	if again := m.flushCmd(); again != nil {
		t.Fatal("flushCmd armed a duplicate tick while one was pending")
	}
	if _, cmd := m.Update(flushMsg{}); m.dirty || m.flushScheduled || cmd != nil {
		t.Fatalf("clean flush: dirty=%v scheduled=%v cmd=%v", m.dirty, m.flushScheduled, cmd != nil)
	}
	if got := store.New(path).Load(); len(got.Jobs) != 1 || got.Jobs[0].Title != "Persisted" || got.Jobs[0].Percent != 42 {
		t.Fatalf("persisted queue = %+v", got.Jobs)
	}

	// A failed save keeps dirty and re-arms; the next successful tick clears it.
	badParent := filepath.Join(dir, "bad")
	if err := os.WriteFile(badParent, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.store = store.New(filepath.Join(badParent, "queue.json"))
	next := m.jobs[0]
	next.Title = "Second"
	_, _ = m.Update(managerMsg{job: next})
	if _, cmd := m.Update(flushMsg{}); !m.dirty || !m.flushScheduled || cmd == nil {
		t.Fatalf("failed save: dirty=%v scheduled=%v cmd=%v", m.dirty, m.flushScheduled, cmd != nil)
	}
	m.store = store.New(path)
	if _, cmd := m.Update(flushMsg{}); m.dirty || m.flushScheduled || cmd != nil {
		t.Fatalf("recovery save: dirty=%v scheduled=%v cmd=%v", m.dirty, m.flushScheduled, cmd != nil)
	}
	if got := store.New(path).Load(); len(got.Jobs) != 1 || got.Jobs[0].Title != "Second" {
		t.Fatalf("recovered queue = %+v", got.Jobs)
	}

	// Init arms a tick only for dirty state (StartURLs dirty New before Init).
	clean := newModel(t, Options{StatePath: filepath.Join(dir, "clean.json")})
	clean.dirty, clean.flushScheduled = false, false
	_ = clean.Init()
	if clean.flushScheduled {
		t.Fatal("clean Init armed a flush tick")
	}
	started := newModel(t, Options{StatePath: filepath.Join(dir, "started.json"), StartURLs: []string{"https://example.test/b"}})
	if !started.dirty {
		t.Fatal("StartURLs did not mark dirty in New")
	}
	_ = started.Init()
	if !started.flushScheduled {
		t.Fatal("Init did not arm a tick for dirty StartURLs")
	}

	// Quit flushes immediately even when a tick is pending.
	quitPath := filepath.Join(dir, "quit.json")
	q := newModel(t, Options{StatePath: quitPath, Seed: []format.Job{seed}})
	qj := q.jobs[0]
	qj.Title = "Quit"
	_, _ = q.Update(managerMsg{job: qj})
	if !q.flushScheduled {
		t.Fatal("quit setup did not arm a tick")
	}
	_, _ = q.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if got := store.New(quitPath).Load(); len(got.Jobs) != 1 || got.Jobs[0].Title != "Quit" {
		t.Fatalf("quit did not flush queue: %+v", got.Jobs)
	}
}

func TestS8ProbeMarkDirtyPathsArmFlush(t *testing.T) {
	assertArmed := func(t *testing.T, name string, m *Model, cmd tea.Cmd) {
		t.Helper()
		if !m.dirty || !m.flushScheduled || cmd == nil {
			t.Errorf("%s: dirty=%v scheduled=%v cmd=%v", name, m.dirty, m.flushScheduled, cmd != nil)
		}
	}
	statePath := func(t *testing.T, name string) string {
		t.Helper()
		return filepath.Join(t.TempDir(), name+".json")
	}

	// Async analyze result -> absorb.
	m := newModel(t, Options{StatePath: statePath(t, "analyze"), Seed: []format.Job{*format.NewJob(1, "https://example.test/a")}})
	m.dirty, m.flushScheduled = false, false
	_, cmd := m.Update(analyzeMsg{uid: 1, result: fixtureResult("X")})
	assertArmed(t, "analyzeMsg", m, cmd)

	// Key r -> default selection.
	rJob := *format.NewJob(1, "https://example.test/a")
	rJob.Title = "T"
	rJob.Formats = fixtureFormats()
	m = newModel(t, Options{StatePath: statePath(t, "r"), Seed: []format.Job{rJob}})
	m.dirty, m.flushScheduled = false, false
	focusQueue(m)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	assertArmed(t, "key r", m, cmd)

	// Key x -> cancel downloading row.
	dl := *format.NewJob(1, "https://example.test/a")
	dl.Status = format.Downloading
	m = newModel(t, Options{StatePath: statePath(t, "x"), Seed: []format.Job{dl}})
	m.dirty, m.flushScheduled = false, false
	focusQueue(m)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	assertArmed(t, "key x", m, cmd)

	// Delete row (S6 requires confirmation).
	m = newModel(t, Options{StatePath: statePath(t, "del"), Seed: []format.Job{*format.NewJob(1, "https://example.test/a")}})
	m.dirty, m.flushScheduled = false, false
	focusQueue(m)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assertArmed(t, "delete", m, cmd)

	// Reorder.
	m = newModel(t, Options{StatePath: statePath(t, "sort"), Seed: []format.Job{*format.NewJob(1, "https://example.test/a"), *format.NewJob(2, "https://example.test/b")}})
	m.dirty, m.flushScheduled = false, false
	focusQueue(m)
	m.focus = 1
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyShiftUp})
	assertArmed(t, "reorder", m, cmd)

	// URL enter -> addURL.
	m = newModel(t, Options{StatePath: statePath(t, "url")})
	m.dirty, m.flushScheduled = false, false
	m.urlInput.SetValue("https://example.test/new")
	m.urlInput.Focus()
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assertArmed(t, "addURL", m, cmd)

	// Editor apply.
	edJob := *format.NewJob(1, "https://example.test/a")
	edJob.Title = "T"
	edJob.Formats = fixtureFormats()
	edJob.VideoID, edJob.AudioID = "137", "140"
	m = newModel(t, Options{StatePath: statePath(t, "edit"), Seed: []format.Job{edJob}})
	m.dirty, m.flushScheduled = false, false
	focusQueue(m)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
	if m.editor == nil {
		t.Fatal("editor did not open")
	}
	if len(m.editor.video) > 1 {
		m.editor.videoSel = 1
	}
	m.dirty, m.flushScheduled = false, false
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	assertArmed(t, "editor apply", m, cmd)
}

func TestS8ProbeBatchHeaderIntentAtMinimum(t *testing.T) {
	model := progressModel(t, downloadJob(30, "00:42"), downloadJob(50, "01:10"))
	model.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if header := headerLine(model); !strings.Contains(header, "2 descargando · 40% · ETA 1:10") {
		t.Fatalf("summary should fit at 100: %q", header)
	}
	model.Update(tea.WindowSizeMsg{Width: 76, Height: 24})
	header := headerLine(model)
	if strings.Contains(header, "descargando") || !strings.Contains(header, "/home/someone/Downloads") {
		t.Errorf("at 76x24 header should omit summary but keep output dir: %q", header)
	}
	if strings.Contains(header, "terminal demasiado chico") || ansi.StringWidth(header) > 76 {
		t.Errorf("at 76x24 header should be normal and fit: %q", header)
	}
	model.Update(tea.WindowSizeMsg{Width: 75, Height: 24})
	if !strings.Contains(model.View(), "terminal demasiado chico") {
		t.Error("75x24 should show the too-small state")
	}
}
