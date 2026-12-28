package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"ytd/internal/format"
)

func typeText(model *Model, text string) {
	for _, r := range text {
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func queueTitles(t *testing.T, model *Model, titles ...string) {
	t.Helper()
	for _, title := range titles {
		analyzedRowWith(t, model, "https://example.test/"+strings.ToLower(title), fixtureResult(title))
	}
}

func TestQueueFilterNarrowsAndNavigatesMatches(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta two", "Alpha three")
	model.focus = 0
	model.refreshDerived()

	press(model, "/")
	if model.area != areaQueueFilter {
		t.Fatalf("slash should focus the queue filter, area = %v", model.area)
	}
	typeText(model, "alpha")

	if got := model.queueView; !sameInts(got, []int{0, 2}) {
		t.Fatalf("matching rows = %v, want [0 2]", got)
	}
	if model.focus != 0 {
		t.Errorf("focus = %d, want first match 0", model.focus)
	}

	view := model.View()
	if lineContaining(view, "cola · 2/3") == "" {
		t.Errorf("queue title should show the match count:\n%s", view)
	}
	if lineContaining(view, "Beta two") != "" {
		t.Errorf("filtered-out row is still rendered:\n%s", view)
	}
	press(model, "enter")
	if model.area != areaQueue {
		t.Fatalf("enter should return to the queue, area = %v", model.area)
	}

	press(model, "down")
	if model.focus != 2 {
		t.Errorf("down should skip the hidden row to index 2, focus = %d", model.focus)
	}
	press(model, "down")
	if model.focus != 2 {
		t.Errorf("down past the last match moved focus to %d", model.focus)
	}
	press(model, "up")
	if model.focus != 0 {
		t.Errorf("up should return to the first match, focus = %d", model.focus)
	}

	press(model, "esc")
	if model.area != areaQueue {
		t.Errorf("esc should return to the queue, area = %v", model.area)
	}
	if model.queueFilterInput.Value() != "alpha" {
		t.Errorf("esc cleared the filter: %q", model.queueFilterInput.Value())
	}
	if got := model.queueView; !sameInts(got, []int{0, 2}) {
		t.Errorf("matches after leaving the filter = %v", got)
	}
}

func TestQueueFilterMatchesFieldsAndStatus(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "First video", "Second video", "Third video")
	model.jobs[0].Uploader = "CanalX"
	model.jobs[1].Status = format.Error
	model.jobs[1].Error = "ffmpeg is missing"
	model.jobs[2].Status = format.Done
	model.jobs[2].Path = "/tmp/third.mp4"

	cases := []struct {
		name  string
		query string
		want  []int
	}{
		{"uploader", "canalx", []int{0}},
		{"url", "example.test/second", []int{1}},
		{"status label", "error", []int{1}},
		{"error text", "ffmpeg", []int{1}},
		{"done label", "completado", []int{2}},
		{"empty query", "  ", []int{0, 1, 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model.queueFilterInput.SetValue(tc.query)
			model.refreshDerived()
			if got := model.queueView; !sameInts(got, tc.want) {
				t.Errorf("query %q matched %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

func TestQueueFilterZeroMatchesIsSafe(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta two")

	press(model, "/")
	typeText(model, "zzz")
	press(model, "enter")

	if model.area != areaQueue {
		t.Fatalf("enter should return to the queue, area = %v", model.area)
	}
	if len(model.queueView) != 0 {
		t.Fatalf("matching rows = %v, want none", model.queueView)
	}
	if model.focusedJob() != nil {
		t.Error("a filtered-out queue must have no focused row")
	}
	view := model.View()
	if !strings.Contains(view, "ninguna fila coincide") {
		t.Errorf("zero matches should be explained:\n%s", view)
	}

	press(model, "d")
	for _, job := range model.jobs {
		if job.Status == format.Downloading {
			t.Fatalf("download acted on a filtered-out row: %+v", job)
		}
	}
	if model.notice == "" {
		t.Error("download on no match should notify")
	}

	press(model, "delete")
	if len(model.jobs) != 2 {
		t.Errorf("delete removed a hidden row: jobs = %d", len(model.jobs))
	}
}

func TestQueueFilterClearsWhenAURLIsAdded(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta two")
	model.queueFilterInput.SetValue("alpha")
	model.refreshDerived()
	focusQueue(model)
	press(model, "esc")

	model.addURL("https://example.test/new")
	if model.queueFilterInput.Value() != "" {
		t.Errorf("adding a URL kept the queue filter %q", model.queueFilterInput.Value())
	}
	if len(model.queueView) != 3 {
		t.Errorf("queue view = %v, want all three rows", model.queueView)
	}
	if model.focus != 2 {
		t.Errorf("focus = %d, want the new row", model.focus)
	}
}

func TestQueueFilterTakesPrintableKeysWithoutShortcuts(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one")
	focusQueue(model)
	press(model, "/")
	typeText(model, "qd")

	if model.queueFilterInput.Value() != "qd" {
		t.Errorf("filter value = %q, want qd", model.queueFilterInput.Value())
	}
	if model.quitting {
		t.Error("q inside the queue filter quit the app")
	}
	press(model, "x")
	if model.jobs[0].Status == format.Cancelled {
		t.Error("x inside the queue filter cancelled the row")
	}
}

func TestQueueFilterMouseSelectsUnderlyingRow(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta two", "Alpha three")
	model.queueFilterInput.SetValue("alpha")
	model.refreshDerived()
	model.focus = 0
	model.refreshDerived()
	model.View()

	y := model.hit.queue.top + 1
	model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Y: y})
	if model.focus != 2 || model.area != areaQueue {
		t.Errorf("click on second filtered row left focus=%d area=%v, want 2 and queue", model.focus, model.area)
	}
}

func TestSlashAndFUseSeparateFilters(t *testing.T) {
	model := newModel(t, Options{})
	focusQueue(model)

	press(model, "f")
	if model.area != areaFilter {
		t.Fatalf("f should focus the format filter, area = %v", model.area)
	}
	typeText(model, "1080")
	if model.filterInput.Value() != "1080" || model.queueFilterInput.Value() != "" {
		t.Errorf("f wrote to the wrong filter: explorer=%q queue=%q", model.filterInput.Value(), model.queueFilterInput.Value())
	}
	press(model, "esc")

	press(model, "/")
	if model.area != areaQueueFilter {
		t.Fatalf("slash should focus the queue filter, area = %v", model.area)
	}
	typeText(model, "alpha")
	if model.filterInput.Value() != "1080" || model.queueFilterInput.Value() != "alpha" {
		t.Errorf("slash wrote to the wrong filter: explorer=%q queue=%q", model.filterInput.Value(), model.queueFilterInput.Value())
	}
}

func sameInts(got, want []int) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}
