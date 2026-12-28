package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
)

func s1PlainLines(view string) []string {
	lines := strings.Split(view, "\n")
	for i := range lines {
		lines[i] = ansi.Strip(lines[i])
	}
	return lines
}

func s1FindLine(lines []string, contains ...string) string {
	for _, line := range lines {
		ok := true
		for _, needle := range contains {
			if !strings.Contains(line, needle) {
				ok = false
				break
			}
		}
		if ok {
			return line
		}
	}
	return ""
}

func TestS1FocusedRowsCarryTextMarkers(t *testing.T) {
	// Queue: focused row has › at the inner start, unfocused rows do not.
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRowWith(t, model, "https://example.test/a", fixtureResult("Alpha"))
	analyzedRowWith(t, model, "https://example.test/b", fixtureResult("Beta"))
	model.focus = 1
	model.showLog = false
	model.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	model.refreshDerived()
	lines := s1PlainLines(model.View())
	if len(lines) != 22 {
		t.Fatalf("lines = %d, want 22", len(lines))
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 70 {
			t.Errorf("line wider than 70: %q", line)
		}
	}
	alpha := s1FindLine(lines, "Alpha", "│")
	beta := s1FindLine(lines, "Beta", "│")
	if alpha == "" || beta == "" {
		t.Fatalf("missing queue rows: %q / %q", alpha, beta)
	}
	if !strings.HasPrefix(beta, "│› ") {
		t.Errorf("focused queue row missing › marker: %q", beta)
	}
	if strings.Contains(alpha, "›") {
		t.Errorf("unfocused queue row has › marker: %q", alpha)
	}

	// Formats: the marker follows the cursor, never unfocused rows.
	model = newModel(t, Options{MergeFormat: "mp4"})
	analyzedRow(t, model, "https://example.test/a")
	model.area = areaFormats
	model.showLog = false
	model.refreshDerived()
	var marked [2]string
	for cursor := 0; cursor < 2; cursor++ {
		model.fmtCursor = cursor
		lines = s1PlainLines(model.View())
		var found []string
		for _, line := range lines {
			if strings.Contains(line, "1920 x 1080") &&
				(strings.Contains(line, "h264") || strings.Contains(line, "av1")) {
				if strings.Contains(line, "›") {
					found = append(found, line)
				}
			}
		}
		if len(found) != 1 || !strings.HasPrefix(found[0], "│› ") {
			t.Errorf("cursor=%d: want exactly one focused format row, got %q", cursor, found)
			continue
		}
		marked[cursor] = found[0]
	}
	if marked[0] != "" && marked[0] == marked[1] {
		t.Error("the format focus marker did not move with the cursor")
	}

	// Subtitles: focus (›) and selection (●) are separate, combinable marks.
	model = newModel(t, Options{MergeFormat: "mp4"})
	analyzedRow(t, model, "https://example.test/a")
	job := model.jobs[0]
	job.Subtitles = []format.SubtitleTrack{{Lang: "es", Name: "Spanish"}, {Lang: "en", Name: "English"}}
	job.SubtitleLang = "es"
	model.jobs[0] = job
	model.subtitlesEnabled = true
	model.refreshDerived()
	model.stage = stageSubtitle
	model.stageUID = job.UID
	model.area = areaFormats
	model.showLog = false
	model.refreshDerived()
	model.subtitleCursor = 0
	lines = s1PlainLines(model.View())
	none := s1FindLine(lines, "(ninguno)")
	spanish := s1FindLine(lines, "Spanish")
	if !strings.HasPrefix(none, "│›  ") || strings.Contains(none, "●") {
		t.Errorf("focused unselected subtitle row marks wrong: %q", none)
	}
	if !strings.HasPrefix(spanish, "│ ● ") || strings.Contains(spanish, "›") {
		t.Errorf("selected unfocused subtitle row marks wrong: %q", spanish)
	}
	model.subtitleCursor = 1
	lines = s1PlainLines(model.View())
	spanish = s1FindLine(lines, "Spanish")
	if !strings.HasPrefix(spanish, "│›● ") {
		t.Errorf("focused+selected subtitle row should show both marks: %q", spanish)
	}
}

func TestS1ActiveTabMarkerAndMouseTargets(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.showLog = false
	model.View()
	header := s1PlainLines(model.View())[0]
	if !strings.Contains(header, "›Descargas") || strings.Contains(header, "›Ajustes") {
		t.Errorf("downloads page tab marker wrong: %q", header)
	}
	checkTab := func(page page, want string) {
		region := model.hit.tabs[page]
		runes := []rune(header)
		if region[0] < 0 || region[1] > len(runes) || region[1] <= region[0] {
			t.Fatalf("bad hit range %v for page %v", region, page)
		}
		if got := string(runes[region[0]:region[1]]); got != want {
			t.Errorf("hit range for %v renders %q, want %q", page, got, want)
		}
	}
	checkTab(pageDownloads, "›Descargas")
	checkTab(pageSettings, " Ajustes")

	click := func(x, y int) {
		model.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	}
	region := model.hit.tabs[pageSettings]
	click(region[1]-1, 0)
	if model.page != pageSettings {
		t.Fatalf("clicking the settings tab did not switch pages")
	}
	header = s1PlainLines(model.View())[0]
	if !strings.Contains(header, "›Ajustes") || strings.Contains(header, "›Descargas") {
		t.Errorf("settings page tab marker wrong: %q", header)
	}
	checkTab(pageDownloads, " Descargas")
	checkTab(pageSettings, "›Ajustes")
	region = model.hit.tabs[pageDownloads]
	click(region[0], 0)
	if model.page != pageDownloads {
		t.Fatalf("clicking the downloads tab did not switch pages")
	}
}

func TestS1FocusedPanelBorderMarkerKeepsWidth(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.showLog = false
	model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	model.area = areaQueue
	model.refreshDerived()
	borders := func() (queueBox, videosBox string) {
		for _, line := range s1PlainLines(model.View()) {
			if strings.Contains(line, "╭─") && strings.Contains(line, "queue") {
				queueBox = line
			}
			if strings.Contains(line, "╭─") && strings.Contains(line, "videos") {
				videosBox = line
			}
		}
		return
	}
	q, v := borders()
	if !strings.Contains(q, "› queue") || strings.Contains(v, "›") {
		t.Errorf("queue focus borders wrong: queue=%q videos=%q", q, v)
	}
	qw, vw := ansi.StringWidth(q), ansi.StringWidth(v)
	if qw != 120 || vw != 120 {
		t.Errorf("border widths changed: queue=%d videos=%d", qw, vw)
	}
	model.area = areaFormats
	q, v = borders()
	if strings.Contains(q, "›") || !strings.Contains(v, "› videos") {
		t.Errorf("formats focus borders wrong: queue=%q videos=%q", q, v)
	}
	if ansi.StringWidth(q) != qw || ansi.StringWidth(v) != vw {
		t.Errorf("focused border width changed")
	}
}

func TestS1StatusCellPausedPausadaAndWidthBounds(t *testing.T) {
	job := *format.NewJob(1, "https://example.test/a")
	job.Status = format.Paused
	job.Percent = 42
	for _, tc := range []struct {
		width        int
		current, tot int
	}{
		{13, 0, 0},
		{11, 0, 0},
		{13, 1, 3},
		{11, 1, 3},
	} {
		job.PartCurrent, job.PartTotal = tc.current, tc.tot
		cell := statusCell(job, tc.width)
		if !strings.Contains(cell, "pausada") {
			t.Errorf("paused width=%d parts=%d/%d: %q lacks pausada", tc.width, tc.current, tc.tot, cell)
		}
		if got := len([]rune(cell)); got > tc.width {
			t.Errorf("paused width=%d parts=%d/%d: cell width %d exceeds bound: %q", tc.width, tc.current, tc.tot, got, cell)
		}
	}

	// Downloading keeps the existing bar+percent format and constant width.
	for _, width := range []int{13, 11} {
		job := *format.NewJob(1, "https://example.test/a")
		job.Status = format.Downloading
		prev := -1
		for _, pct := range []float64{0, 9.94, 9.95, 42, 100} {
			job.Percent = pct
			cell := statusCell(job, width)
			whole := clamp(int(pct+0.5), 0, 100)
			barWidth := max(4, width-6)
			filled := barWidth * whole / 100
			label := fmt.Sprintf("%4.0f%%", float64(whole))
			if pct < 9.95 {
				label = fmt.Sprintf("%4.1f%%", pct)
			}
			want := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled) + label
			if cell != want {
				t.Errorf("downloading width=%d pct=%v: cell %q, want %q", width, pct, cell, want)
			}
			if prev >= 0 && len([]rune(cell)) != prev {
				t.Errorf("downloading width=%d pct=%v: width changed %d -> %d", width, pct, prev, len([]rune(cell)))
			}
			prev = len([]rune(cell))
		}
	}
}
