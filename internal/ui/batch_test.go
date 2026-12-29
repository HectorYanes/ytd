package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
)

func stubTerminalAlert(t *testing.T) *int {
	t.Helper()
	count := 0
	previous := emitTerminalAlert
	emitTerminalAlert = func() { count++ }
	t.Cleanup(func() { emitTerminalAlert = previous })
	return &count
}

func progressModel(t *testing.T, jobs ...format.Job) *Model {
	t.Helper()
	model := newModel(t, Options{OutDir: "/home/someone/Downloads"})
	model.jobs = append(model.jobs, jobs...)
	model.refreshDerived()
	return model
}

func downloadJob(percent float64, eta string) format.Job {
	return format.Job{Status: format.Downloading, Percent: percent, ETA: eta}
}

func headerLine(model *Model) string {
	return strings.Split(model.View(), "\n")[0]
}

func TestAggregateProgressLineInHeader(t *testing.T) {
	cases := []struct {
		name    string
		jobs    []format.Job
		want    string
		notWant string
	}{
		{
			name: "two downloading",
			jobs: []format.Job{
				downloadJob(30, "00:42"),
				downloadJob(50, "01:10"),
			},
			want: "2 descargando · 40% · ETA 1:10",
		},
		{
			name: "downloading and paused",
			jobs: []format.Job{
				downloadJob(20, "00:30"),
				{Status: format.Paused, Percent: 60},
			},
			want: "1 descargando · 1 pausada · 40% · ETA 0:30",
		},
		{
			name: "only paused",
			jobs: []format.Job{
				{Status: format.Paused, Percent: 30},
				{Status: format.Paused, Percent: 70, ETA: "00:10"},
			},
			want:    "2 pausadas · 50%",
			notWant: "ETA",
		},
		{
			name: "unparseable eta",
			jobs: []format.Job{
				downloadJob(10, "unknown"),
			},
			want:    "1 descargando · 10%",
			notWant: "ETA",
		},
		{
			name: "no active downloads",
			jobs: []format.Job{
				{Status: format.Done, Percent: 100},
				{Status: format.Error, Percent: 20},
				{Status: format.Loaded},
			},
			want:    "",
			notWant: "descargando",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := progressModel(t, tc.jobs...)
			header := headerLine(model)
			if tc.want != "" && !strings.Contains(header, tc.want) {
				t.Errorf("header = %q, want summary %q", header, tc.want)
			}
			if tc.want == "" && strings.Contains(header, "pausad") {
				t.Errorf("header shows an idle summary: %q", header)
			}
			if tc.notWant != "" && strings.Contains(header, tc.notWant) {
				t.Errorf("header = %q, did not want %q", header, tc.notWant)
			}
		})
	}
}

func TestAggregateProgressOmittedWhenItDoesNotFit(t *testing.T) {
	model := progressModel(t, downloadJob(30, "00:42"), downloadJob(50, "01:10"))

	model.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	header := headerLine(model)
	if !strings.Contains(header, "2 descargando · 40% · ETA 1:10") {
		t.Errorf("summary should fit at width 100: %q", header)
	}

	// 76x24 is the minimum valid TUI size (S8); below it the whole screen
	// shows the too-small state instead of the normal layout.
	model.Update(tea.WindowSizeMsg{Width: 76, Height: 24})
	header = headerLine(model)
	if strings.Contains(header, "descargando") {
		t.Errorf("summary should be omitted at width 76: %q", header)
	}
	if !strings.Contains(header, "/home/someone/Downloads") {
		t.Errorf("output dir should still fit at width 76: %q", header)
	}
	if got := ansi.StringWidth(header); got > 76 {
		t.Errorf("header width = %d, want <= 76: %q", got, header)
	}
}

func TestParseAndFormatETA(t *testing.T) {
	cases := []struct {
		input string
		ok    bool
		want  time.Duration
	}{
		{"00:42", true, 42 * time.Second},
		{"1:10", true, 70 * time.Second},
		{"01:02:03", true, time.Hour + 2*time.Minute + 3*time.Second},
		{"", false, 0},
		{"unknown", false, 0},
		{"1:2:3:4", false, 0},
		{"a:10", false, 0},
	}
	for _, tc := range cases {
		got, ok := parseETA(tc.input)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseETA(%q) = %v, %v; want %v, %v", tc.input, got, ok, tc.want, tc.ok)
		}
	}

	formats := []struct {
		duration time.Duration
		want     string
	}{
		{42 * time.Second, "0:42"},
		{70 * time.Second, "1:10"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1:02:03"},
	}
	for _, tc := range formats {
		if got := formatETA(tc.duration); got != tc.want {
			t.Errorf("formatETA(%v) = %q, want %q", tc.duration, got, tc.want)
		}
	}
}

func TestTerminalAlertIncludesBellAndOSC9(t *testing.T) {
	if !strings.HasPrefix(terminalAlertText, "\a") {
		t.Errorf("terminal alert lacks the bell: %q", terminalAlertText)
	}
	if !strings.Contains(terminalAlertText, "\x1b]9;") {
		t.Errorf("terminal alert lacks OSC 9: %q", terminalAlertText)
	}
	if !strings.HasSuffix(terminalAlertText, "\a") {
		t.Errorf("terminal alert should end with the OSC terminator: %q", terminalAlertText)
	}
}

func TestBatchAlertFiresWhenLastDownloadFinishes(t *testing.T) {
	alerts := stubTerminalAlert(t)
	model := newModel(t, Options{})
	queueTitles(t, model, "First", "Second")

	first, second := model.jobs[0], model.jobs[1]
	first.Status = format.Downloading
	model.Update(managerMsg{job: first})
	second.Status = format.Downloading
	model.Update(managerMsg{job: second})

	first.Status = format.Done
	first.Percent = 100
	first.Path = "/out/first.mp4"
	model.Update(managerMsg{job: first})
	if *alerts != 0 {
		t.Fatalf("batch alert fired while another download was active: %d", *alerts)
	}
	if strings.Contains(model.notice, "Batch finished") {
		t.Fatalf("notice reported a finished batch too early: %q", model.notice)
	}

	second.Status = format.Done
	second.Percent = 100
	second.Path = "/out/second.mp4"
	model.Update(managerMsg{job: second})
	if *alerts != 1 {
		t.Fatalf("batch alert count = %d, want 1", *alerts)
	}
	if !strings.Contains(model.notice, "Lote terminado: 2 listo(s).") {
		t.Errorf("notice = %q, want the batch result", model.notice)
	}
	entryOK := false
	for _, entry := range model.logLines {
		if entry.level == "ok" && strings.Contains(entry.text, "Lote terminado: 2 listo(s).") {
			entryOK = true
		}
	}
	if !entryOK {
		t.Errorf("log lacks the batch result at ok level: %+v", model.logLines)
	}

	model.Update(managerMsg{job: second})
	if *alerts != 1 {
		t.Errorf("a duplicate snapshot fired the alert again: %d", *alerts)
	}
}

func TestBatchAlertDisabledSkipsEmitButKeepsLogAndNotice(t *testing.T) {
	alerts := stubTerminalAlert(t)
	model := newModel(t, Options{DisableBell: true})
	queueTitles(t, model, "First")

	job := model.jobs[0]
	job.Status = format.Downloading
	model.Update(managerMsg{job: job})
	job.Status = format.Done
	job.Percent = 100
	job.Path = "/out/first.mp4"
	model.Update(managerMsg{job: job})

	if *alerts != 0 {
		t.Fatalf("batch alert count = %d, want 0 when bell is disabled", *alerts)
	}
	if !strings.Contains(model.notice, "Lote terminado: 1 listo(s).") {
		t.Errorf("notice = %q, want the batch result", model.notice)
	}
	entryOK := false
	for _, entry := range model.logLines {
		if entry.level == "ok" && strings.Contains(entry.text, "Lote terminado: 1 listo(s).") {
			entryOK = true
		}
	}
	if !entryOK {
		t.Errorf("log lacks the batch result at ok level: %+v", model.logLines)
	}
}

func TestBatchAlertReportsFailures(t *testing.T) {
	alerts := stubTerminalAlert(t)
	model := newModel(t, Options{})
	queueTitles(t, model, "First", "Second")

	first, second := model.jobs[0], model.jobs[1]
	first.Status = format.Downloading
	model.Update(managerMsg{job: first})
	second.Status = format.Downloading
	model.Update(managerMsg{job: second})

	first.Status = format.Done
	first.Percent = 100
	first.Path = "/out/first.mp4"
	model.Update(managerMsg{job: first})

	second.Status = format.Error
	second.Error = "network down"
	model.Update(managerMsg{job: second})

	if *alerts != 1 {
		t.Fatalf("batch alert count = %d, want 1", *alerts)
	}
	if !strings.Contains(model.notice, "Lote terminado: 1 listo(s), 1 fallido(s).") {
		t.Errorf("notice = %q", model.notice)
	}
	warned := false
	for _, entry := range model.logLines {
		if entry.level == "warn" && strings.Contains(entry.text, "Lote terminado: 1 listo(s), 1 fallido(s).") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("log lacks the failed batch at warn level: %+v", model.logLines)
	}
}

func TestBatchAlertDoesNotFireOnCancelAndResetsTheBatch(t *testing.T) {
	alerts := stubTerminalAlert(t)
	model := newModel(t, Options{})
	queueTitles(t, model, "First", "Second")

	first, second := model.jobs[0], model.jobs[1]
	first.Status = format.Downloading
	model.Update(managerMsg{job: first})
	second.Status = format.Downloading
	model.Update(managerMsg{job: second})
	first.Status = format.Done
	first.Percent = 100
	first.Path = "/out/first.mp4"
	model.Update(managerMsg{job: first})
	if *alerts != 0 {
		t.Fatalf("alert fired before the batch ended: %d", *alerts)
	}

	model.focus = 1
	model.refreshDerived()
	press(model, "x")
	if model.jobs[1].Status != format.Cancelled {
		t.Fatalf("cancel left status = %q", model.jobs[1].Status)
	}
	if *alerts != 0 {
		t.Fatalf("cancelling the last active download fired the alert: %d", *alerts)
	}
	if strings.Contains(model.notice, "Batch finished") {
		t.Errorf("cancel reported a finished batch: %q", model.notice)
	}

	// The next download starts a fresh batch: it must not count the done row
	// from the cancelled batch.
	queueTitles(t, model, "Third")
	third := model.jobs[len(model.jobs)-1]
	third.Status = format.Downloading
	model.Update(managerMsg{job: third})
	third.Status = format.Done
	third.Percent = 100
	third.Path = "/out/third.mp4"
	model.Update(managerMsg{job: third})
	if *alerts != 1 {
		t.Fatalf("alert count after the new batch = %d, want 1", *alerts)
	}
	if !strings.Contains(model.notice, "Lote terminado: 1 listo(s).") {
		t.Errorf("notice = %q, want a fresh one-row batch", model.notice)
	}
}

func TestBatchAlertDoesNotFireWhenTheLastDownloadPauses(t *testing.T) {
	alerts := stubTerminalAlert(t)
	model := newModel(t, Options{})
	queueTitles(t, model, "First")

	job := model.jobs[0]
	job.Status = format.Downloading
	model.Update(managerMsg{job: job})

	paused := job
	paused.Status = format.Paused
	model.Update(managerMsg{job: paused})
	if *alerts != 0 {
		t.Fatalf("pausing the last download fired the alert: %d", *alerts)
	}
	if strings.Contains(model.notice, "Batch finished") {
		t.Errorf("pause reported a finished batch: %q", model.notice)
	}

	resumed := paused
	resumed.Status = format.Downloading
	model.Update(managerMsg{job: resumed})
	done := resumed
	done.Status = format.Done
	done.Percent = 100
	done.Path = "/out/first.mp4"
	model.Update(managerMsg{job: done})
	if *alerts != 1 {
		t.Fatalf("alert count after resuming and finishing = %d, want 1", *alerts)
	}
}

func TestBatchAlertWaitsForTheManagerToBeIdle(t *testing.T) {
	alerts := stubTerminalAlert(t)
	started := make(chan struct{})
	model := newModel(t, Options{Spawn: blockingSpawn(started)})
	model.manager.Prefix = []string{"yt-dlp"}
	queueTitles(t, model, "First", "Second")

	// Keep the real manager busy with the second row while the first one
	// finishes; the batch is not over until the manager has nothing left.
	if added := model.manager.Submit(model.jobs[1]); added != 1 {
		t.Fatalf("submitted = %d, want 1", added)
	}
	<-started

	first, second := model.jobs[0], model.jobs[1]
	first.Status = format.Downloading
	model.Update(managerMsg{job: first})
	first.Status = format.Done
	first.Percent = 100
	first.Path = "/out/first.mp4"
	model.Update(managerMsg{job: first})
	if *alerts != 0 {
		t.Fatalf("alert fired while the manager was still busy: %d", *alerts)
	}

	second.Status = format.Downloading
	model.Update(managerMsg{job: second})
	model.manager.KillAll()
	waitManager(t, model)

	second.Status = format.Done
	second.Percent = 100
	second.Path = "/out/second.mp4"
	model.Update(managerMsg{job: second})
	if *alerts != 1 {
		t.Fatalf("alert count once the manager finished = %d, want 1", *alerts)
	}
	if !strings.Contains(model.notice, "Lote terminado: 2 listo(s).") {
		t.Errorf("notice = %q", model.notice)
	}
}
