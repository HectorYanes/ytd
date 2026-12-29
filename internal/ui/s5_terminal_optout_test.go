package ui

import (
	"strings"
	"testing"

	"ytd/internal/format"
)

func TestS5AlertTextUnchanged(t *testing.T) {
	if terminalAlertText != "\a\x1b]9;ytd: descargas finalizadas\a" {
		t.Fatalf("terminalAlertText = %q", terminalAlertText)
	}
}

func s5FailureModel(t *testing.T, opts Options) *Model {
	t.Helper()
	model := newModel(t, opts)
	queueTitles(t, model, "First")
	job := model.jobs[0]
	job.Status = format.Downloading
	model.Update(managerMsg{job: job})
	job.Status = format.Error
	job.Error = "network down"
	model.Update(managerMsg{job: job})
	return model
}

func TestS5DisableBellSuppressesFailureAlertButKeepsWarnLogAndNotice(t *testing.T) {
	alerts := stubTerminalAlert(t)
	model := s5FailureModel(t, Options{DisableBell: true})
	if *alerts != 0 {
		t.Fatalf("failure alert count = %d, want 0", *alerts)
	}
	if model.notice != "Lote terminado: 0 listo(s), 1 fallido(s)." {
		t.Errorf("notice = %q", model.notice)
	}
	warned := false
	for _, entry := range model.logLines {
		if entry.level == "warn" && strings.Contains(entry.text, "Lote terminado: 0 listo(s), 1 fallido(s).") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("log lacks failed batch at warn level: %+v", model.logLines)
	}
}

func TestS5DefaultBellStillFiresOnFailure(t *testing.T) {
	alerts := stubTerminalAlert(t)
	s5FailureModel(t, Options{})
	if *alerts != 1 {
		t.Fatalf("default failure alert count = %d, want 1", *alerts)
	}
}
