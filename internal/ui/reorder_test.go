package ui

import (
	"path/filepath"
	"testing"

	"ytd/internal/store"
)

func jobTitles(model *Model) []string {
	out := make([]string, len(model.jobs))
	for index, job := range model.jobs {
		out[index] = job.Title
	}
	return out
}

func sameStrings(got, want []string) bool {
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

func TestShiftArrowsReorderFocusedRow(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta two", "Gamma three")
	focusQueue(model)
	model.focus = 1
	model.refreshDerived()

	press(model, "shift+up")
	if got, want := jobTitles(model), []string{"Beta two", "Alpha one", "Gamma three"}; !sameStrings(got, want) {
		t.Errorf("after shift+up titles = %v, want %v", got, want)
	}
	if model.focus != 0 {
		t.Errorf("focus after shift+up = %d, want 0 so it follows the row", model.focus)
	}

	press(model, "shift+down")
	if got, want := jobTitles(model), []string{"Alpha one", "Beta two", "Gamma three"}; !sameStrings(got, want) {
		t.Errorf("after shift+down titles = %v, want %v", got, want)
	}
	if model.focus != 1 {
		t.Errorf("focus after shift+down = %d, want 1", model.focus)
	}

	press(model, "shift+down")
	if got, want := jobTitles(model), []string{"Alpha one", "Gamma three", "Beta two"}; !sameStrings(got, want) {
		t.Errorf("second shift+down titles = %v, want %v", got, want)
	}
	if model.focus != 2 {
		t.Errorf("focus after second shift+down = %d, want 2", model.focus)
	}
}

func TestShiftArrowsNoOpAtTheEdges(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta two", "Gamma three")
	focusQueue(model)

	model.focus = 0
	model.refreshDerived()
	model.dirty = false
	press(model, "shift+up")
	if got, want := jobTitles(model), []string{"Alpha one", "Beta two", "Gamma three"}; !sameStrings(got, want) {
		t.Errorf("shift+up on the first row changed the order: %v", got)
	}
	if model.dirty {
		t.Error("a no-op shift+up marked the queue dirty")
	}

	model.focus = 2
	model.refreshDerived()
	model.dirty = false
	press(model, "shift+down")
	if got, want := jobTitles(model), []string{"Alpha one", "Beta two", "Gamma three"}; !sameStrings(got, want) {
		t.Errorf("shift+down on the last row changed the order: %v", got)
	}
	if model.dirty {
		t.Error("a no-op shift+down marked the queue dirty")
	}
}

func TestReorderPersistsToTheQueueFile(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "queue.json")
	model := newModel(t, Options{StatePath: statePath})
	queueTitles(t, model, "Alpha one", "Beta two", "Gamma three")
	focusQueue(model)
	model.focus = 2
	model.refreshDerived()

	press(model, "shift+up")
	if !model.dirty {
		t.Fatal("reordering did not mark the queue dirty")
	}
	model.flushQueue()

	restored := store.New(statePath).Load()
	if got, want := len(restored.Jobs), 3; got != want {
		t.Fatalf("restored %d rows, want %d", got, want)
	}
	for index, want := range []string{"Alpha one", "Gamma three", "Beta two"} {
		if restored.Jobs[index].Title != want {
			t.Errorf("restored row %d = %q, want %q", index, restored.Jobs[index].Title, want)
		}
	}
}

func TestReorderUnderQueueFilterSkipsHiddenRows(t *testing.T) {
	model := newModel(t, Options{})
	queueTitles(t, model, "Alpha one", "Beta hidden", "Alpha two")
	model.focus = 0
	model.refreshDerived()

	press(model, "/")
	typeText(model, "alpha")
	if got, want := model.queueView, []int{0, 2}; !sameInts(got, want) {
		t.Fatalf("visible rows = %v, want %v", got, want)
	}
	press(model, "enter")

	press(model, "shift+down")
	if got, want := jobTitles(model), []string{"Alpha two", "Beta hidden", "Alpha one"}; !sameStrings(got, want) {
		t.Errorf("filtered shift+down titles = %v, want %v", got, want)
	}
	if model.focus != 2 {
		t.Errorf("focus after filtered shift+down = %d, want 2", model.focus)
	}
	if got, want := model.queueView, []int{0, 2}; !sameInts(got, want) {
		t.Errorf("visible rows after reorder = %v, want %v", got, want)
	}

	press(model, "shift+up")
	if got, want := jobTitles(model), []string{"Alpha one", "Beta hidden", "Alpha two"}; !sameStrings(got, want) {
		t.Errorf("filtered shift+up titles = %v, want %v", got, want)
	}
	if model.focus != 0 {
		t.Errorf("focus after filtered shift+up = %d, want 0", model.focus)
	}
}
