package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"ytd/internal/store"
)

func (m *Model) handleHistoryKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	if m.confirmClearHistory {
		switch key {
		case "y", "Y", "enter":
			m.history = nil
			m.historyCursor = 0
			m.confirmClearHistory = false
			if m.historyPath != "" {
				if err := store.SaveHistory(m.historyPath, m.history); err != nil {
					m.writeLog("warn", "history: no se pudo guardar: "+err.Error())
				}
			}
			m.notify("Historial limpiado.")
		default:
			m.confirmClearHistory = false
			m.notify("Limpieza cancelada.")
		}
		return nil
	}
	switch key {
	case "q":
		return m.quit()
	case "esc", "f1", "alt+1":
		m.openPage(pageDownloads)
	case "f2", "alt+2":
		m.openPage(pageSettings)
	case "f3", "alt+3":
		// already here
	case "up", "k":
		if m.historyCursor > 0 {
			m.historyCursor--
		}
	case "down", "j":
		if m.historyCursor < len(m.history)-1 {
			m.historyCursor++
		}
	case "home", "g":
		m.historyCursor = 0
	case "end", "G":
		if len(m.history) > 0 {
			m.historyCursor = len(m.history) - 1
		}
	case "y":
		m.copyHistoryURL()
	case "enter", "d":
		return m.requeueHistoryEntry()
	case "c":
		if len(m.history) == 0 {
			m.notify("El historial ya está vacío.")
		} else {
			m.confirmClearHistory = true
			m.notify("¿Limpiar historial? y/Enter confirma, otra tecla cancela.")
		}
	}
	return nil
}

func (m *Model) copyHistoryURL() {
	if len(m.history) == 0 || m.historyCursor < 0 || m.historyCursor >= len(m.history) {
		return
	}
	url := m.history[m.historyCursor].URL
	if err := writeClipboard(url); err != nil {
		m.notify("No se pudo copiar la URL.")
		return
	}
	m.notify("URL copiada.")
}

func (m *Model) requeueHistoryEntry() tea.Cmd {
	if len(m.history) == 0 || m.historyCursor < 0 || m.historyCursor >= len(m.history) {
		return nil
	}
	entry := m.history[m.historyCursor]
	cmds := m.addURL(entry.URL)
	if len(cmds) == 0 {
		m.notify("La URL ya está en la cola.")
		return nil
	}
	m.openPage(pageDownloads)
	m.notify("URL reenviada a la cola.")
	return tea.Batch(cmds...)
}

func (m *Model) historyView() string {
	H, W := m.height, m.width
	inner := max(1, H-4)
	body := m.historyPanel(inner)
	for len(body) < inner {
		body = append(body, "")
	}
	if len(body) > inner {
		body = body[:inner]
	}
	lines := []string{m.headerView()}
	lines = append(lines, boxLines("historial", body, W, true)...)
	lines = append(lines, m.footerView())
	if len(lines) > H && H > 0 {
		lines = lines[:H]
	}
	return strings.Join(lines, "\n")
}

func (m *Model) historyPanel(rows int) []string {
	inner := max(8, m.width-4)
	lines := make([]string, 0, rows)
	add := func(text string) {
		if len(lines) < rows {
			lines = append(lines, truncateANSI(text, inner))
		}
	}
	add(dimStyle.Render(fmt.Sprintf("  %d entradas  ·  Enter/d re-encola  ·  y copia URL  ·  c limpia", len(m.history))))
	add("")

	const (
		colDate   = 19
		colStatus = 12
		colSize   = 10
		gap       = "    "
	)
	header := fmt.Sprintf("  %-*s%s%-*s%s%-*s%s%s", colDate, "FECHA", gap, colStatus, "ESTADO", gap, colSize, "TAMAÑO", gap, "TÍTULO")
	add(dimStyle.Render(header))

	if len(m.history) == 0 {
		add(dimStyle.Render("  (sin historial)"))
		return lines
	}
	if m.historyCursor >= len(m.history) {
		m.historyCursor = len(m.history) - 1
	}
	titleWidth := inner - 2 - colDate - colStatus - colSize - (len(gap) * 3)
	if titleWidth < 10 {
		titleWidth = 10
	}
	for i, e := range m.history {
		if len(lines) >= rows {
			break
		}
		status := e.Status
		displayStatus := status
		style := dimStyle
		switch status {
		case "done", "completado":
			displayStatus = "completado"
			style = okStyle
		case "error", "fallido":
			displayStatus = "fallido"
			style = errorStyle
		case "cancelled", "cancelado":
			displayStatus = "cancelado"
			style = warnStyle
		case "paused", "pausado":
			displayStatus = "pausado"
			style = accentStyle
		}
		title := e.Title
		if strings.TrimSpace(title) == "" {
			title = e.URL
		}
		date := formatHistoryDate(e.FinishedAt)
		size := e.Size
		if size == "" {
			size = "-"
		}
		line := fmt.Sprintf("  %-*s%s%-*s%s%-*s%s%s",
			colDate, truncate(date, colDate), gap,
			colStatus, truncate(displayStatus, colStatus), gap,
			colSize, truncate(size, colSize), gap,
			truncate(title, titleWidth),
		)
		if i == m.historyCursor {
			add(cursorOnStyle.Render(padRight(truncateANSI(line, inner), inner)))
			if e.URL != "" {
				add(dimStyle.Render("    URL:  " + truncate(e.URL, inner-10)))
			}
			if e.Path != "" {
				add(dimStyle.Render("    Ruta: " + truncate(e.Path, inner-10)))
			}
			if e.Error != "" {
				add(dimStyle.Render("    Err:  " + truncate(e.Error, inner-10)))
			}
		} else {
			add(style.Render(truncateANSI(line, inner)))
		}
	}
	return lines
}

func formatHistoryDate(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "-"
	}
	value = strings.Replace(value, "T", " ", 1)
	value = strings.TrimSuffix(value, "Z")
	if idx := strings.Index(value, "+"); idx > 0 {
		value = value[:idx]
	}
	if len(value) > 19 {
		value = value[:19]
	}
	return value
}
