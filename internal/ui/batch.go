package ui

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"ytd/internal/format"
)

// terminalAlertText rings the terminal bell and asks the terminal for a
// desktop notification through OSC 9.
const terminalAlertText = "\a\x1b]9;ytd: descargas finalizadas\a"

// emitTerminalAlert writes terminalAlertText to the terminal. Tests replace it
// so they can observe the alert without emitting escape codes; redirected
// stdout is skipped because it has no terminal to alert.
var emitTerminalAlert = func() {
	if info, err := os.Stdout.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprint(os.Stdout, terminalAlertText)
	}
}

// aggregateProgress summarizes the active downloads for the header, e.g.
// "2 descargando · 40% · ETA 1:10". It returns "" when nothing is active.
func (m *Model) aggregateProgress() string {
	downloading, paused, active := 0, 0, 0
	percentSum := 0.0
	var maxETA time.Duration
	hasETA := false
	for _, job := range m.jobs {
		switch job.Status {
		case format.Downloading:
			downloading++
			active++
			percentSum += job.Percent
			if eta, ok := parseETA(job.ETA); ok && (!hasETA || eta > maxETA) {
				maxETA, hasETA = eta, true
			}
		case format.Paused:
			paused++
			active++
			percentSum += job.Percent
		}
	}
	if active == 0 {
		return ""
	}
	parts := make([]string, 0, 4)
	if downloading > 0 {
		parts = append(parts, fmt.Sprintf("%d descargando", downloading))
	}
	if paused > 0 {
		if paused == 1 {
			parts = append(parts, "1 pausada")
		} else {
			parts = append(parts, fmt.Sprintf("%d pausadas", paused))
		}
	}
	parts = append(parts, fmt.Sprintf("%d%%", int(math.Round(percentSum/float64(active)))))
	if hasETA {
		parts = append(parts, "ETA "+formatETA(maxETA))
	}
	return strings.Join(parts, " · ")
}

// parseETA reads the colon form yt-dlp prints in progress lines (MM:SS or
// HH:MM:SS, optionally with hours omitted).
func parseETA(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	parts := strings.Split(value, ":")
	if len(parts) > 3 {
		return 0, false
	}
	var total time.Duration
	for _, part := range parts {
		if part == "" {
			return 0, false
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return 0, false
		}
		total = total*60 + time.Duration(number)*time.Second
	}
	return total, true
}

func formatETA(duration time.Duration) string {
	total := int(duration / time.Second)
	if total < 0 {
		total = 0
	}
	hours := total / 3600
	minutes := (total % 3600) / 60
	seconds := total % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%d:%02d", minutes, seconds)
}

func (m *Model) hasActiveDownloads() bool {
	for _, job := range m.jobs {
		if job.Status == format.Downloading || job.Status == format.Paused {
			return true
		}
	}
	return false
}

// trackBatch counts completed downloads for the current batch and alerts when
// the last active download finishes and the manager has no work left.
func (m *Model) trackBatch(previous, next format.Status) {
	if next == format.Downloading && !m.batchActive {
		m.batchActive = true
		m.batchDone = 0
		m.batchFailed = 0
	}
	if !m.batchActive {
		return
	}
	switch {
	case previous == format.Downloading && next == format.Done:
		m.batchDone++
	case previous == format.Downloading && next == format.Error:
		m.batchFailed++
	case previous == format.Downloading && next == format.Cancelled:
		m.clearBatchIfIdle()
		return
	default:
		return
	}
	if m.hasActiveDownloads() {
		return
	}
	if m.manager != nil && m.manager.Busy() {
		return
	}
	m.finishBatch()
}

func (m *Model) finishBatch() {
	done, failed := m.batchDone, m.batchFailed
	m.batchActive = false
	m.batchDone = 0
	m.batchFailed = 0
	if !m.disableBell {
		emitTerminalAlert()
	}
	summary := fmt.Sprintf("Lote terminado: %d listo(s).", done)
	level := "ok"
	if failed > 0 {
		summary = fmt.Sprintf("Lote terminado: %d listo(s), %d fallido(s).", done, failed)
		level = "warn"
	}
	m.writeLog(level, summary)
	m.notify(summary)
}

// clearBatchIfIdle forgets a batch that ended without a completion, such as
// cancelling the last active row, so the next download starts fresh.
func (m *Model) clearBatchIfIdle() {
	if m.batchActive && !m.hasActiveDownloads() {
		m.batchActive = false
		m.batchDone = 0
		m.batchFailed = 0
	}
}
