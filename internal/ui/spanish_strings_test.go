package ui

import (
	"strings"
	"testing"

	"ytd/internal/format"
)

func TestFooterUsesSpanishLabels(t *testing.T) {
	model := newModel(t, Options{})
	model.width = 220
	model.height = 40
	analyzedRow(t, model, "https://example.test/a")
	footer := model.footerView()
	for _, want := range []string{"panel", "mover", "reordenar", "elegir", "volver", "descargar", "editar", "iniciar", "pausa", "cancelar", "filtrar", "registro", "salir"} {
		if !strings.Contains(strings.ToLower(footer), want) {
			t.Errorf("footer missing Spanish label %q:\n%s", want, footer)
		}
	}
	for _, bad := range []string{"tab pane ", "↑↓ move ", "q quit", "d download", "e edit ", "l log", "/ queue filter"} {
		if strings.Contains(strings.ToLower(footer), bad) {
			t.Errorf("footer still contains English label %q:\n%s", bad, footer)
		}
	}
}

func TestEmptyQueueAndFilterMessagesAreSpanish(t *testing.T) {
	model := newModel(t, Options{})
	view := model.View()
	if !strings.Contains(view, "vacía") {
		t.Errorf("empty queue should be Spanish:\n%s", view)
	}
	if strings.Contains(strings.ToLower(view), "(empty)") {
		t.Errorf("empty queue still English:\n%s", view)
	}

	model.queueFilterInput.SetValue("nope")
	model.refreshDerived()
	queueBody, _ := model.queuePanel(2)
	joined := strings.Join(queueBody, "\n")
	if !strings.Contains(joined, "ninguna fila coincide") {
		t.Errorf("empty filtered queue should be Spanish:\n%s", joined)
	}
}

func TestQueueFilterHintIsSpanish(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	focusQueue(model)
	// show queue filter line by setting a value
	model.queueFilterInput.SetValue("algo")
	model.refreshDerived()
	line := model.queueFilterView()
	if strings.Contains(line, "filter queue") {
		t.Errorf("queue filter view still English: %q", line)
	}
	if !strings.Contains(strings.ToLower(line), "filtrar") && !strings.Contains(line, "/") {
		t.Errorf("queue filter view missing Spanish hint: %q", line)
	}
}

func TestFormatFilterHintIsSpanish(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.setArea(areaFilter)
	line := model.filterView()
	if strings.Contains(line, "filter:") {
		t.Errorf("format filter still English: %q", line)
	}
}

func TestCancelNoticeIsSpanish(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "x")
	if !strings.Contains(model.notice, "Nada para cancelar") {
		t.Errorf("notice = %q, want Spanish", model.notice)
	}
}

func TestBatchNoticesAreSpanish(t *testing.T) {
	alerts := stubTerminalAlert(t)
	_ = alerts
	model := newModel(t, Options{})
	queueTitles(t, model, "First")

	job := model.jobs[0]
	job.Status = format.Downloading
	model.Update(managerMsg{job: job})
	job.Status = format.Done
	job.Percent = 100
	job.Path = "/out/first.mp4"
	model.Update(managerMsg{job: job})

	if !strings.Contains(model.notice, "Lote terminado") {
		t.Errorf("notice = %q, want Spanish batch notice", model.notice)
	}
	if strings.Contains(model.notice, "Batch finished") {
		t.Errorf("notice still English: %q", model.notice)
	}
}

func TestRowActionNoticesAreSpanish(t *testing.T) {
	model := newModel(t, Options{})
	completedRow(t, model, "/tmp/opencode/videos/a.mp4")
	focusQueue(model)

	// no path case
	model.jobs[0].Path = ""
	press(model, "y")
	if !strings.Contains(model.notice, "Nada seleccionado") && !strings.Contains(model.notice, "no tiene un archivo") {
		t.Errorf("notice = %q, want Spanish", model.notice)
	}
}

func TestStatusLogMessagesAreSpanish(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.logLines = nil
	model.onStatusChange(format.Job{Title: "Video", Status: format.Downloading})
	model.onStatusChange(format.Job{Title: "Video", Status: format.Done, Path: "/out/v.mp4"})
	model.onStatusChange(format.Job{Title: "Video", Status: format.Error, Error: "boom"})
	model.onStatusChange(format.Job{Title: "Video", Status: format.Cancelled})

	text := model.logText()
	for _, want := range []string{"descargando", "listo", "falló", "cancelado"} {
		if !strings.Contains(strings.ToLower(text), want) {
			t.Errorf("log missing Spanish status %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"downloading ", "done ", "failed ", "cancelled "} {
		if strings.Contains(strings.ToLower(text), bad) {
			t.Errorf("log still has English status %q:\n%s", bad, text)
		}
	}
}
