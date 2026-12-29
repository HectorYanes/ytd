package ui

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"ytd/internal/format"
)

func stubOpener(t *testing.T, err error) *[]string {
	t.Helper()
	var calls []string
	previous := runFolderOpener
	runFolderOpener = func(name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return err
	}
	t.Cleanup(func() { runFolderOpener = previous })
	return &calls
}

func stubWriteClipboard(t *testing.T, err error) *[]string {
	t.Helper()
	var writes []string
	previous := writeClipboard
	writeClipboard = func(text string) error {
		writes = append(writes, text)
		return err
	}
	t.Cleanup(func() { writeClipboard = previous })
	return &writes
}

func completedRow(t *testing.T, model *Model, path string) {
	t.Helper()
	analyzedRow(t, model, "https://example.test/done")
	model.jobs[0].Status = format.Done
	model.jobs[0].Percent = 100
	model.jobs[0].Path = path
	model.focus = 0
	model.refreshDerived()
}

func TestFolderOpenerFollowsThePlatform(t *testing.T) {
	const path = "/tmp/opencode/my videos/clip.mp4"
	cases := []struct {
		name     string
		goos     string
		wantName string
		wantArgs []string
	}{
		{"darwin reveals the file", "darwin", "open", []string{"-R", path}},
		{"windows selects the file", "windows", "explorer", []string{"/select," + path}},
		{"linux opens the folder", "linux", "xdg-open", []string{"/tmp/opencode/my videos"}},
		{"other unix opens the folder", "freebsd", "xdg-open", []string{"/tmp/opencode/my videos"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, args := folderOpener(tc.goos, path)
			if name != tc.wantName {
				t.Errorf("opener = %q, want %q", name, tc.wantName)
			}
			if !sameStrings(args, tc.wantArgs) {
				t.Errorf("args = %q, want %q", args, tc.wantArgs)
			}
		})
	}
}

func TestEnterOnCompletedRowOpensItsFolder(t *testing.T) {
	calls := stubOpener(t, nil)
	model := newModel(t, Options{})
	const path = "/tmp/opencode/videos/clip.mp4"
	completedRow(t, model, path)
	focusQueue(model)

	press(model, "enter")
	if model.area == areaFormats {
		t.Error("enter on a completed row opened the format explorer instead of the folder")
	}
	if len(*calls) != 1 {
		t.Fatalf("opener calls = %d, want 1: %v", len(*calls), *calls)
	}
	wantName, wantArgs := folderOpener(runtime.GOOS, path)
	if want := wantName + " " + strings.Join(wantArgs, " "); (*calls)[0] != want {
		t.Errorf("opener call = %q, want %q", (*calls)[0], want)
	}
}

func TestEnterOnNonCompletedRowStillOpensFormats(t *testing.T) {
	calls := stubOpener(t, nil)
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.focus = 0
	model.refreshDerived()
	focusQueue(model)

	press(model, "enter")
	if model.area != areaFormats {
		t.Errorf("enter on a loaded row left area = %v, want formats", model.area)
	}
	if len(*calls) != 0 {
		t.Errorf("opener should not run for a non-completed row: %v", *calls)
	}
}

func TestCompletedRowActionsWithoutPathNotifyOnly(t *testing.T) {
	calls := stubOpener(t, nil)
	writes := stubWriteClipboard(t, nil)
	model := newModel(t, Options{})
	completedRow(t, model, "")
	focusQueue(model)

	press(model, "enter")
	if len(*calls) != 0 {
		t.Errorf("enter opened something without a path: %v", *calls)
	}
	if model.area != areaQueue {
		t.Errorf("enter without a path left queue area = %v", model.area)
	}
	if model.notice == "" {
		t.Error("enter without a path should notify")
	}

	model.notice = ""
	press(model, "y")
	if len(*writes) != 0 {
		t.Errorf("y wrote a missing path to the clipboard: %v", *writes)
	}
	if model.notice == "" {
		t.Error("y without a path should notify")
	}
}

func TestYOnCompletedRowCopiesThePath(t *testing.T) {
	writes := stubWriteClipboard(t, nil)
	model := newModel(t, Options{})
	const path = "/tmp/opencode/videos/a video.mp4"
	completedRow(t, model, path)
	focusQueue(model)

	press(model, "y")
	if got, want := len(*writes), 1; got != want {
		t.Fatalf("clipboard writes = %d, want %d", got, want)
	}
	if (*writes)[0] != path {
		t.Errorf("clipboard = %q, want %q", (*writes)[0], path)
	}
	if !strings.Contains(model.notice, "Ruta copiada") {
		t.Errorf("notice = %q, want confirmation of the copy", model.notice)
	}
}

func TestCompletedRowActionFailuresNotifyAndLog(t *testing.T) {
	stubOpener(t, errors.New("no file manager"))
	writes := stubWriteClipboard(t, errors.New("no clipboard"))
	model := newModel(t, Options{})
	completedRow(t, model, "/tmp/opencode/videos/clip.mp4")
	focusQueue(model)
	model.logLines = nil

	press(model, "enter")
	if !strings.Contains(model.notice, "no file manager") {
		t.Errorf("opener failure notice = %q", model.notice)
	}
	if !strings.Contains(model.logText(), "no file manager") {
		t.Errorf("opener failure missing from log: %q", model.logText())
	}

	model.notice = ""
	press(model, "y")
	if len(*writes) != 1 {
		t.Fatalf("clipboard writes = %d, want 1", len(*writes))
	}
	if !strings.Contains(model.notice, "no clipboard") {
		t.Errorf("clipboard failure notice = %q", model.notice)
	}
	if !strings.Contains(model.logText(), "no clipboard") {
		t.Errorf("clipboard failure missing from log: %q", model.logText())
	}
}

func TestYWithoutCompletedPathDoesNothing(t *testing.T) {
	writes := stubWriteClipboard(t, nil)
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.focus = 0
	model.refreshDerived()
	focusQueue(model)

	press(model, "y")
	if len(*writes) != 0 {
		t.Errorf("clipboard should stay untouched for a loaded row: %v", *writes)
	}
	if model.notice == "" {
		t.Error("y on a loaded row should notify")
	}
}
