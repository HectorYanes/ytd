package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
	"ytd/internal/ytdlp"
)

type s6Proc struct{}

func (p *s6Proc) Read([]byte) (int, error) { return 0, io.EOF }
func (p *s6Proc) Wait() error              { return nil }
func (p *s6Proc) Kill() error              { return nil }

func s6SpawnCount(counter *int, mu *sync.Mutex) ytdlp.SpawnFunc {
	return func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		mu.Lock()
		*counter++
		mu.Unlock()
		return &s6Proc{}, nil
	}
}

// s6State captures everything cancel must leave untouched.
type s6State struct {
	jobs     []format.Job
	focus    int
	cursor   int
	area     area
	page     page
	dirty    bool
	quitting bool
	notice   string
	log      []logEntry
	view     []int
}

func s6Capture(m *Model) s6State {
	jobs := append([]format.Job(nil), m.jobs...)
	return s6State{
		jobs: jobs, focus: m.focus, cursor: m.fmtCursor, area: m.area,
		page: m.page, dirty: m.dirty, quitting: m.quitting,
		notice: m.notice, log: append([]logEntry(nil), m.logLines...),
		view: append([]int(nil), m.queueView...),
	}
}

func s6Same(t *testing.T, what string, want, got s6State) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Errorf("%s changed state\nwant %+v\ngot  %+v", what, want, got)
	}
}

func TestS6DeleteConfirmCancelTrapsKeysAndApplies(t *testing.T) {
	state := filepath.Join(t.TempDir(), "queue.json")
	model := newModel(t, Options{StatePath: state})
	analyzedRow(t, model, "https://example.test/a")
	analyzedRow(t, model, "https://example.test/b")
	model.focus = 1
	model.fmtCursor = 2
	model.refreshDerived()
	model.dirty = true
	model.flushQueue()
	stateBefore, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	before := s6Capture(model)

	press(model, "delete")
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatalf("delete should open delete confirmation: %+v", model.confirm)
	}
	if model.confirm.jobUID != model.jobs[1].UID {
		t.Errorf("confirm UID = %d, want %d", model.confirm.jobUID, model.jobs[1].UID)
	}
	s6Same(t, "opening confirm", before, s6Capture(model))
	for _, key := range []string{"q", "e", "x", "d", "s", "r", "tab", "f1", "f2", "down", "up", "left", "right", "c", "l", "o", "h", "p", "?", "delete", "backspace"} {
		press(model, key)
		if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
			t.Fatalf("key %q closed or replaced confirm", key)
		}
		s6Same(t, "trapped key "+key, before, s6Capture(model))
	}
	if model.editor != nil || model.page != pageDownloads {
		t.Errorf("trapped key leaked into editor=%v page=%v", model.editor, model.page)
	}

	press(model, "esc")
	if model.confirm != nil {
		t.Fatal("esc should close confirmation")
	}
	s6Same(t, "esc cancel", before, s6Capture(model))
	if bytes, err := os.ReadFile(state); err != nil || !reflect.DeepEqual(bytes, stateBefore) {
		t.Errorf("esc cancel rewrote queue state: err=%v bytes=%q", err, bytes)
	}
	if _, tracked := model.manager.Snapshot(model.jobs[1].UID); tracked {
		t.Error("cancel touched the manager")
	}

	press(model, "delete")
	press(model, "n")
	if model.confirm != nil {
		t.Fatal("n should close confirmation")
	}
	s6Same(t, "n cancel", before, s6Capture(model))

	press(model, "delete")
	press(model, "enter")
	if model.confirm != nil {
		t.Fatal("enter should close confirmation")
	}
	if len(model.jobs) != 1 || model.jobs[0].URL != "https://example.test/a" {
		t.Fatalf("jobs after enter confirm = %+v", model.jobs)
	}
	if model.focus != 0 || model.fmtCursor != 0 || !model.dirty {
		t.Errorf("post-delete focus/cursor/dirty = %d/%d/%v", model.focus, model.fmtCursor, model.dirty)
	}

	press(model, "delete")
	press(model, "y")
	if len(model.jobs) != 0 {
		t.Fatalf("jobs after y confirm = %d, want 0", len(model.jobs))
	}
	press(model, "delete")
	if model.confirm != nil {
		t.Error("delete on empty queue opened a confirmation")
	}
	analyzedRow(t, model, "https://example.test/c")
	model.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatal("backspace should open delete confirmation")
	}
	press(model, "esc")
	if len(model.jobs) != 1 {
		t.Error("backspace cancel removed the row")
	}
}

func TestS6DeleteConfirmUsesStoredUIDNotCurrentFocus(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	analyzedRow(t, model, "https://example.test/b")
	model.focus = 0
	model.refreshDerived()
	target := model.jobs[0].UID
	press(model, "delete")
	if model.confirm == nil {
		t.Fatal("delete did not open confirmation")
	}
	model.focus = 1
	model.refreshDerived()
	press(model, "y")
	if len(model.jobs) != 1 || model.jobs[0].UID == target {
		t.Fatalf("confirmation deleted the wrong row: %+v", model.jobs)
	}
}

func TestS6DeleteCancelLeavesRunningManagerUntouched(t *testing.T) {
	started := make(chan struct{})
	model := newModel(t, Options{OutDir: t.TempDir(), Spawn: blockingSpawn(started)})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	job := model.jobs[0]
	job.Status = format.Downloading
	if added := model.manager.Submit(job); added != 1 {
		t.Fatalf("submitted = %d, want 1", added)
	}
	<-started
	staging := model.manager.StagingDir(job.UID)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(staging, "a.mp4.part")
	if err := os.WriteFile(partial, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, ok := model.manager.Snapshot(job.UID)
	if !ok {
		t.Fatal("manager is not tracking the job")
	}
	for _, key := range []string{"esc", "n"} {
		press(model, "delete")
		if model.confirm == nil {
			t.Fatal("delete did not open confirmation")
		}
		press(model, key)
		if model.confirm != nil || len(model.jobs) != 1 || model.jobs[0].UID != job.UID {
			t.Fatalf("%s changed queue: confirm=%v jobs=%+v", key, model.confirm, model.jobs)
		}
		if _, err := os.Stat(partial); err != nil {
			t.Fatalf("%s touched staging: %v", key, err)
		}
		after, tracked := model.manager.Snapshot(job.UID)
		if !tracked || after.Status != before.Status {
			t.Fatalf("%s touched manager: tracked=%v status=%q want %q", key, tracked, after.Status, before.Status)
		}
	}
	model.manager.KillAll()
	waitManager(t, model)
}

func TestS6EditorConfirmMatrix(t *testing.T) {
	statuses := []format.Status{format.Loaded, format.Downloading, format.Paused, format.Done, format.Error, format.Cancelled}
	for _, status := range statuses {
		for _, changed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/changed=%v", status, changed), func(t *testing.T) {
				outDir := t.TempDir()
				var mu sync.Mutex
				spawns := 0
				model := newModel(t, Options{OutDir: outDir, Spawn: s6SpawnCount(&spawns, &mu)})
				model.manager.Prefix = []string{"yt-dlp"}
				analyzedRow(t, model, "https://example.test/a")
				oldPath := filepath.Join(outDir, "old.mp4")
				if err := os.WriteFile(oldPath, []byte("old"), 0o644); err != nil {
					t.Fatal(err)
				}
				model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
				model.jobs[0].Status = status
				model.jobs[0].Path = oldPath
				model.dirty = false
				before := s6Capture(model)

				press(model, "e")
				ed := model.editor
				if ed == nil {
					t.Fatal("editor did not open")
				}
				if changed {
					ed.videoSel = indexOfFormat(ed.video, "399")
					if ed.selectedVideo() == nil || ed.selectedVideo().ID != "399" {
						t.Fatalf("could not select 399")
					}
				}
				press(model, "enter")
				wantConfirm := changed && status != format.Loaded
				if wantConfirm {
					if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
						t.Fatalf("expected confirmApplyEditor, got %+v", model.confirm)
					}
					if model.editor != ed {
						t.Error("editor should remain open behind confirmation")
					}
					s6Same(t, "open editor confirm", before, s6Capture(model))
					mu.Lock()
					got := spawns
					mu.Unlock()
					if got != 0 {
						t.Fatalf("opening confirm spawned %d downloads", got)
					}
					press(model, "esc")
					if model.confirm != nil || model.editor != ed {
						t.Fatal("esc should return to editor")
					}
					s6Same(t, "esc editor confirm", before, s6Capture(model))
					press(model, "esc")
					if model.editor != nil {
						t.Fatal("esc should close editor")
					}
					s6Same(t, "close editor", before, s6Capture(model))
					return
				}
				if model.confirm != nil || model.editor != nil {
					t.Fatalf("immediate apply left confirm=%v editor=%v", model.confirm, model.editor)
				}
				if changed {
					if status != format.Loaded {
						t.Fatalf("changed %s applied without confirmation", status)
					}
					if model.jobs[0].VideoID != "399" || model.jobs[0].AudioID != "140" || model.jobs[0].Status != format.Loaded || !model.dirty {
						t.Errorf("immediate apply = %+v dirty=%v", model.jobs[0], model.dirty)
					}
				} else if model.jobs[0].VideoID != "137" || model.jobs[0].AudioID != "140" ||
					model.jobs[0].Status != status || model.jobs[0].Path != oldPath || model.dirty {
					t.Errorf("unchanged apply altered state: %+v dirty=%v", model.jobs[0], model.dirty)
				}
				mu.Lock()
				got := spawns
				mu.Unlock()
				if got != 0 {
					t.Fatalf("non-restart apply spawned %d downloads", got)
				}
			})
		}
	}
}

func TestS6EditorConfirmTrapsKeysAndAppliesOnErrorAndCancelled(t *testing.T) {
	for _, status := range []format.Status{format.Error, format.Cancelled} {
		t.Run(string(status), func(t *testing.T) {
			var mu sync.Mutex
			spawns := 0
			model := newModel(t, Options{OutDir: t.TempDir(), Spawn: s6SpawnCount(&spawns, &mu)})
			model.manager.Prefix = []string{"yt-dlp"}
			analyzedRow(t, model, "https://example.test/a")
			model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
			model.jobs[0].Status = status
			model.jobs[0].Error = "old failure"
			model.dirty = false
			press(model, "e")
			ed := model.editor
			if ed == nil {
				t.Fatal("editor did not open")
			}
			ed.videoSel = indexOfFormat(ed.video, "399")
			press(model, "enter")
			if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
				t.Fatalf("expected confirm, got %+v", model.confirm)
			}
			before := s6Capture(model)
			for _, key := range []string{"q", "e", "d", "x", "tab", "down", "up", " ", "f2", "f1", "delete"} {
				press(model, key)
				if model.confirm == nil || model.editor != ed {
					t.Fatalf("key %q escaped confirm", key)
				}
				s6Same(t, "trapped "+key, before, s6Capture(model))
			}
			press(model, "y")
			if model.confirm != nil || model.editor != nil {
				t.Fatalf("y should confirm and close editor")
			}
			if model.jobs[0].VideoID != "399" || model.jobs[0].AudioID != "140" ||
				model.jobs[0].Status != format.Loaded || model.jobs[0].Error != "" || !model.dirty {
				t.Errorf("apply = %+v dirty=%v", model.jobs[0], model.dirty)
			}
			waitManager(t, model)
			mu.Lock()
			got := spawns
			mu.Unlock()
			if got != 1 {
				t.Errorf("spawned %d downloads, want 1", got)
			}
		})
	}
}

func TestS6EditorSubtitleAndMuxedSelectionConfirm(t *testing.T) {
	newDone := func(t *testing.T) *Model {
		var mu sync.Mutex
		spawns := 0
		model := newModel(t, Options{OutDir: t.TempDir(), Spawn: s6SpawnCount(&spawns, &mu)})
		model.manager.Prefix = []string{"yt-dlp"}
		analyzedRow(t, model, "https://example.test/a")
		model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
		model.jobs[0].Status = format.Done
		model.dirty = false
		return model
	}
	t.Run("subtitle change confirms and cancel keeps state", func(t *testing.T) {
		model := newDone(t)
		model.jobs[0].SubtitleLang = ""
		model.jobs[0].Subtitles = []format.SubtitleTrack{{Lang: "es", Name: "Spanish"}, {Lang: "en", Name: "English"}}
		model.subtitlesEnabled = true
		press(model, "e")
		ed := model.editor
		if ed == nil || !ed.subtitlesOn || len(ed.subs) < 3 {
			t.Fatalf("subtitle setup failed: %+v", ed)
		}
		ed.subtitleSel = 1
		before := s6Capture(model)
		press(model, "enter")
		if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
			t.Fatalf("subtitle change on Done row should confirm")
		}
		press(model, "esc")
		if model.confirm != nil || model.editor != ed {
			t.Fatal("esc should return to editor")
		}
		s6Same(t, "subtitle cancel", before, s6Capture(model))
	})
	t.Run("unchanged subtitle applies immediately", func(t *testing.T) {
		model := newDone(t)
		model.jobs[0].SubtitleLang = "es"
		model.jobs[0].Subtitles = []format.SubtitleTrack{{Lang: "es", Name: "Spanish"}, {Lang: "en", Name: "English"}}
		model.subtitlesEnabled = true
		press(model, "e")
		if model.editor == nil || model.editor.selectedSubtitle() != "es" {
			t.Fatal("editor did not restore subtitle selection")
		}
		press(model, "enter")
		if model.confirm != nil || model.editor != nil {
			t.Errorf("unchanged subtitle should close without confirm")
		}
		if model.jobs[0].Status != format.Done || model.dirty {
			t.Errorf("unchanged apply altered state: %+v dirty=%v", model.jobs[0], model.dirty)
		}
	})
	t.Run("muxed choice clears audio and confirms", func(t *testing.T) {
		model := newDone(t)
		press(model, "e")
		ed := model.editor
		if ed == nil {
			t.Fatal("editor did not open")
		}
		ed.videoSel = indexOfFormat(ed.video, "18")
		press(model, "enter")
		if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
			t.Fatalf("muxed choice should confirm")
		}
		press(model, "y")
		if model.jobs[0].VideoID != "18" || model.jobs[0].AudioID != "" || model.jobs[0].Status != format.Loaded {
			t.Errorf("muxed apply = %+v", model.jobs[0])
		}
		waitManager(t, model)
	})
}

func s6InstallManagedFFmpeg(t *testing.T) string {
	t.Helper()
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
	return path
}

func s6OpenPlugins(t *testing.T, model *Model) {
	t.Helper()
	press(model, "f2")
	press(model, "down")
	press(model, "down")
	if model.page != pageSettings || model.settings.row != settingsRowPlugins {
		t.Fatalf("not on plugins row: page=%v row=%d", model.page, model.settings.row)
	}
}

func TestS6SettingsRemoveFFmpegConfirmCancelAndApply(t *testing.T) {
	path := s6InstallManagedFFmpeg(t)
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	settingsBefore := []byte(`{"outDir":"/keep"}`)
	if err := os.WriteFile(settingsPath, settingsBefore, 0o644); err != nil {
		t.Fatal(err)
	}
	model := newModel(t, Options{SettingsPath: settingsPath})
	s6OpenPlugins(t, model)
	before := s6Capture(model)

	press(model, "d")
	if model.confirm == nil || model.confirm.kind != confirmRemoveFFmpeg {
		t.Fatalf("d on plugins row should confirm: %+v", model.confirm)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("opening confirm removed ffmpeg: %v", err)
	}
	s6Same(t, "open ffmpeg confirm", before, s6Capture(model))
	for _, key := range []string{"f1", "f2", "up", "down", " ", "q", "d", "tab"} {
		press(model, key)
		if model.confirm == nil || model.confirm.kind != confirmRemoveFFmpeg {
			t.Fatalf("key %q escaped confirm", key)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("key %q removed ffmpeg: %v", key, err)
		}
		s6Same(t, "trapped "+key, before, s6Capture(model))
	}
	press(model, "esc")
	if model.confirm != nil {
		t.Fatal("esc should close confirm")
	}
	s6Same(t, "esc ffmpeg cancel", before, s6Capture(model))
	if bytes, err := os.ReadFile(settingsPath); err != nil || !reflect.DeepEqual(bytes, settingsBefore) {
		t.Errorf("cancel rewrote settings: err=%v bytes=%q", err, bytes)
	}

	press(model, "d")
	press(model, "n")
	if model.confirm != nil {
		t.Fatal("n should close confirm")
	}
	s6Same(t, "n ffmpeg cancel", before, s6Capture(model))
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("n cancel removed ffmpeg: %v", err)
	}

	press(model, "d")
	press(model, "enter")
	if model.confirm != nil {
		t.Fatal("enter should close confirm")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("confirmed removal kept managed ffmpeg: %v", err)
	}
	if len(model.logLines) == len(before.log) {
		t.Error("confirmed removal did not write the existing log entry")
	}

	if err := os.WriteFile(path, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	press(model, "d")
	if model.confirm == nil || model.confirm.kind != confirmRemoveFFmpeg {
		t.Fatalf("d did not ask again: %+v", model.confirm)
	}
	press(model, "y")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("y confirm kept managed ffmpeg: %v", err)
	}
}

func TestS6SettingsRemoveWithoutManagedCopyOrWhileInstalling(t *testing.T) {
	t.Run("no managed copy just notifies", func(t *testing.T) {
		cache := t.TempDir()
		t.Setenv("XDG_CACHE_HOME", cache)
		t.Setenv("LOCALAPPDATA", cache)
		t.Setenv("HOME", cache)
		model := newModel(t, Options{})
		s6OpenPlugins(t, model)
		press(model, "d")
		if model.confirm != nil {
			t.Errorf("d without managed copy opened confirm: %+v", model.confirm)
		}
		if !strings.Contains(model.notice, "administrada") {
			t.Errorf("notice = %q", model.notice)
		}
	})
	t.Run("installing just notifies and keeps file", func(t *testing.T) {
		path := s6InstallManagedFFmpeg(t)
		model := newModel(t, Options{})
		model.ffmpegInstalling = true
		s6OpenPlugins(t, model)
		press(model, "d")
		if model.confirm != nil {
			t.Errorf("d while installing opened confirm: %+v", model.confirm)
		}
		if !strings.Contains(model.notice, "Esperá") {
			t.Errorf("notice = %q", model.notice)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("installing removal touched ffmpeg: %v", err)
		}
	})
}

func TestS6ConfirmLayoutAllKinds(t *testing.T) {
	for _, size := range [][2]int{{76, 24}, {100, 30}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			check := func(label string, model *Model) {
				t.Helper()
				view := model.View()
				lines := strings.Split(view, "\n")
				if len(lines) != size[1] {
					t.Errorf("%s: %d lines, want %d", label, len(lines), size[1])
				}
				for _, line := range lines {
					if width := ansi.StringWidth(line); width > size[0] {
						t.Errorf("%s: width %d > %d: %q", label, width, size[0], line)
					}
				}
				if !strings.Contains(view, "confirmar") || !strings.Contains(view, "cancelar") {
					t.Errorf("%s: confirm hints missing", label)
				}
			}
			model := newModel(t, Options{})
			model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			analyzedRowWith(t, model, "https://example.test/a", ytdlp.AnalyzeResult{
				Info:    format.Info{Type: "video", ID: "abc", Title: "日本語のとても長いタイトル 🎬 emoji " + strings.Repeat("x", 60)},
				Formats: fixtureFormats(),
			})
			press(model, "delete")
			if model.confirm == nil {
				t.Fatal("delete did not open confirm")
			}
			check("delete", model)
			model.confirm = nil

			model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
			model.jobs[0].Status = format.Done
			press(model, "e")
			if model.editor == nil {
				t.Fatal("editor did not open")
			}
			model.editor.videoSel = indexOfFormat(model.editor.video, "399")
			press(model, "enter")
			if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
				t.Fatalf("editor change did not open confirm: %+v", model.confirm)
			}
			check("editor", model)
			press(model, "esc")
			if model.editor == nil {
				t.Fatal("esc from editor confirm lost the editor")
			}
			press(model, "esc")

			path := s6InstallManagedFFmpeg(t)
			s6model := newModel(t, Options{})
			s6model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			s6OpenPlugins(t, s6model)
			press(s6model, "d")
			if s6model.confirm == nil || s6model.confirm.kind != confirmRemoveFFmpeg {
				t.Fatalf("d did not open ffmpeg confirm: %+v", s6model.confirm)
			}
			check("ffmpeg", s6model)
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("layout check removed ffmpeg: %v", err)
			}
		})
	}
}
