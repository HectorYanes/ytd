package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
)

func TestStatusCellPausedRowsSayPausada(t *testing.T) {
	job := *format.NewJob(1, "https://example.test/a")
	job.Status = format.Paused
	job.Percent = 40

	cell := statusCell(job, 20)
	if !strings.Contains(cell, "pausada") {
		t.Errorf("paused row without parts should say pausada: %q", cell)
	}

	job.PartTotal = 3
	job.PartCurrent = 1
	cell = statusCell(job, 20)
	if !strings.Contains(cell, "pausada") {
		t.Errorf("paused row with parts should say pausada: %q", cell)
	}
	if !strings.Contains(cell, "p1/3") {
		t.Errorf("paused row should keep part counter: %q", cell)
	}
}

func TestQueueRowsShowFocusMarker(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRowWith(t, model, "https://example.test/a", fixtureResult("Alpha"))
	analyzedRowWith(t, model, "https://example.test/b", fixtureResult("Beta"))
	focusQueue(model)
	model.focus = 1
	model.refreshDerived()

	view := model.View()
	focused := lineContaining(view, "Beta")
	unfocused := lineContaining(view, "Alpha")
	if focused == "" || unfocused == "" {
		t.Fatalf("queue rows not found:\n%s", view)
	}
	if !strings.Contains(focused, "›") {
		t.Errorf("focused queue row missing › marker: %q", focused)
	}
	if strings.Contains(unfocused, "›") {
		t.Errorf("unfocused queue row should not have › marker: %q", unfocused)
	}
	if w1, w2 := ansi.StringWidth(focused), ansi.StringWidth(unfocused); w1 != w2 {
		t.Errorf("queue rows misaligned: focused=%d unfocused=%d", w1, w2)
	}

	header := lineContaining(view, "título")
	if header == "" {
		t.Fatal("queue header not found")
	}
	if w1, w2 := ansi.StringWidth(header), ansi.StringWidth(focused); w1 != w2 {
		t.Errorf("queue header/row misaligned: header=%d row=%d\nheader: %q\nrow:    %q", w1, w2, header, focused)
	}
}

func TestFormatRowsShowFocusMarker(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.area = areaFormats
	model.refreshDerived()

	view := model.View()
	// focused format row is the cursor row (default 0, first visible video)
	lines := strings.Split(view, "\n")
	var focused, unfocused string
	for _, line := range lines {
		if !strings.Contains(line, "1920 x 1080") && !strings.Contains(line, "1280 x 720") {
			continue
		}
		if strings.Contains(line, "›") {
			if focused == "" {
				focused = line
			}
		} else {
			if unfocused == "" {
				unfocused = line
			}
		}
	}
	if focused == "" {
		t.Fatalf("no focused format row with › marker found:\n%s", view)
	}
	if unfocused == "" {
		t.Fatalf("no unfocused format row found:\n%s", view)
	}
	if w1, w2 := ansi.StringWidth(focused), ansi.StringWidth(unfocused); w1 != w2 {
		t.Errorf("format rows misaligned: focused=%d unfocused=%d", w1, w2)
	}

	header := ""
	for _, line := range lines {
		if strings.Contains(line, "sel") && strings.Contains(line, "vcodec") && strings.Contains(line, "fps") {
			header = line
			break
		}
	}
	if header == "" {
		t.Fatalf("format header not found:\n%s", view)
	}
	if w1, w2 := ansi.StringWidth(header), ansi.StringWidth(focused); w1 != w2 {
		t.Errorf("format header/row misaligned: header=%d row=%d", w1, w2)
	}
}

func TestSubtitleRowsShowFocusAndSelectionMarkers(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	// give the job subtitles and enter subtitle stage
	job := model.jobs[0]
	job.Subtitles = []format.SubtitleTrack{
		{Lang: "es", Name: "Spanish"},
		{Lang: "en", Name: "English"},
	}
	job.SubtitleLang = "es" // selected
	model.jobs[0] = job
	model.subtitlesEnabled = true
	model.refreshDerived()
	model.stage = stageSubtitle
	model.stageUID = job.UID
	model.area = areaFormats
	model.subtitleCursor = 0 // focus on "(ninguno)" row, not selected

	view := model.View()
	// cursor on index 0 (ninguno), not selected => focused+unselected: ›  (no ●)
	focusedNone := ""
	selectedEs := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "(ninguno)") {
			focusedNone = line
		}
		if strings.Contains(line, "Spanish") {
			selectedEs = line
		}
	}
	if focusedNone == "" {
		t.Fatalf("ninguno row not found:\n%s", view)
	}
	if !strings.Contains(focusedNone, "›") {
		t.Errorf("focused subtitle row missing ›: %q", focusedNone)
	}
	if strings.Contains(focusedNone, "●") {
		t.Errorf("unselected focused subtitle row should not show ●: %q", focusedNone)
	}

	if selectedEs == "" {
		t.Fatalf("Spanish subtitle row not found:\n%s", view)
	}
	if strings.Contains(selectedEs, "›") {
		t.Errorf("unfocused subtitle row should not show ›: %q", selectedEs)
	}
	if !strings.Contains(selectedEs, "●") {
		t.Errorf("selected unfocused subtitle row missing ●: %q", selectedEs)
	}

	// now move cursor to selected row (index 1 = es) => focused+selected: ›●
	model.subtitleCursor = 1
	view = model.View()
	focusedSelected := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "Spanish") {
			focusedSelected = line
			break
		}
	}
	if !strings.Contains(focusedSelected, "›") || !strings.Contains(focusedSelected, "●") {
		t.Errorf("focused+selected subtitle row should show › and ●: %q", focusedSelected)
	}

	// width/alignment preserved across all rows
	noneW := ansi.StringWidth(focusedNone)
	esW := ansi.StringWidth(focusedSelected)
	if noneW != esW {
		t.Errorf("subtitle rows misaligned: none=%d selected=%d", noneW, esW)
	}
}

func TestActiveTabHasTextualMarkerAndHitRangeMatchesRender(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	// downloads is active by default
	view := model.View()
	headerLine := strings.Split(view, "\n")[0]

	// active tab label should carry a › marker
	if !strings.Contains(headerLine, "›Descargas") && !strings.Contains(headerLine, "› Descargas") {
		// also accept "›" immediately before Descargas in rendered text
		// find Descargas position
	}
	// More robust: the header must contain › near Descargas
	descIdx := strings.Index(headerLine, "Descargas")
	if descIdx < 0 {
		t.Fatalf("Descargas tab not found in header: %q", headerLine)
	}
	// there should be a › marker before Descargas on the same line
	before := headerLine[:descIdx]
	if !strings.Contains(before, "›") {
		t.Errorf("active tab missing › marker before Descargas: %q", headerLine)
	}
	// inactive tab should not have › immediately before it
	ajIdx := strings.Index(headerLine, "Ajustes")
	if ajIdx < 0 {
		t.Fatalf("Ajustes tab not found in header: %q", headerLine)
	}
	beforeAj := headerLine[:ajIdx]
	// the char before Ajustes should be a space, not ›
	// (› only appears once, before Descargas)
	runes := []rune(beforeAj)
	if len(runes) > 0 && runes[len(runes)-1] == '›' {
		t.Errorf("inactive tab should not have › marker: %q", headerLine)
	}

	// hit range uses rendered label width: verify by checking the tab is clickable
	// at the position indicated by hit.tabs
	start := model.hit.tabs[pageDownloads][0]
	end := model.hit.tabs[pageDownloads][1]
	if start < 0 || end <= start {
		t.Fatalf("downloads tab hit range not set: %v", model.hit.tabs[pageDownloads])
	}
	// The rendered header between start and end should contain Descargas
	headerRunes := []rune(headerLine)
	if end > len(headerRunes) {
		t.Fatalf("hit range %d-%d outside header len %d", start, end, len(headerRunes))
	}
	hitText := string(headerRunes[start:end])
	if !strings.Contains(hitText, "Descargas") {
		t.Errorf("hit range %d-%d does not cover Descargas: %q (header %q)", start, end, hitText, headerLine)
	}
	if !strings.Contains(hitText, "›") {
		t.Errorf("hit range %d-%d does not include › marker: %q", start, end, hitText)
	}
}

func TestFocusedPanelBorderShowsTitleMarker(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	// queue is not focused by default (URL is focused on start?) - make queue focused
	focusQueue(model)
	model.refreshDerived()

	view := model.View()
	queueBox := lineContaining(view, "queue")
	if queueBox == "" {
		t.Fatalf("queue box not found:\n%s", view)
	}
	if !strings.Contains(queueBox, "›") {
		t.Errorf("focused queue panel border missing › marker: %q", queueBox)
	}

	// unfocused panel should not have › in its title border
	// make formats unfocused (queue is focused now)
	formatBox := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "╭─") && strings.Contains(line, "videos") {
			formatBox = line
			break
		}
	}
	if formatBox == "" {
		t.Fatalf("videos box not found:\n%s", view)
	}
	if strings.Contains(formatBox, "›") {
		t.Errorf("unfocused videos panel border should not have › marker: %q", formatBox)
	}
}
