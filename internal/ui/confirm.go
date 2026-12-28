package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type confirmKind int

const (
	confirmDeleteJob confirmKind = iota
	confirmRemoveFFmpeg
	confirmApplyEditor
)

type confirmDialog struct {
	kind   confirmKind
	title  string
	body   string
	jobUID int
}

func (m *Model) openConfirmDelete(uid int, label string) {
	name := strings.TrimSpace(label)
	if name == "" {
		name = "este elemento"
	}
	m.confirm = &confirmDialog{
		kind:   confirmDeleteJob,
		title:  "Eliminar de la cola",
		body:   fmt.Sprintf("¿Quitar %q de la cola? La descarga se cancela y no se borra el archivo ya descargado.", name),
		jobUID: uid,
	}
}

func (m *Model) openConfirmRemoveFFmpeg() {
	m.confirm = &confirmDialog{
		kind:  confirmRemoveFFmpeg,
		title: "Quitar ffmpeg",
		body:  "¿Quitar la copia administrada de ffmpeg? Las descargas vuelven al merge MP4 en Go.",
	}
}

func (m *Model) openConfirmApplyEditor(jobUID int, label string) {
	name := strings.TrimSpace(label)
	if name == "" {
		name = "esta descarga"
	}
	m.confirm = &confirmDialog{
		kind:   confirmApplyEditor,
		title:  "Aplicar cambios",
		body:   fmt.Sprintf("¿Aplicar el cambio en %q? La descarga actual se reinicia con la nueva selección.", name),
		jobUID: jobUID,
	}
}

func (m *Model) handleConfirmKey(msg tea.KeyMsg) tea.Cmd {
	c := m.confirm
	if c == nil {
		return nil
	}
	switch msg.String() {
	case "y", "enter":
		m.confirm = nil
		return m.applyConfirm(c)
	case "n", "esc":
		m.confirm = nil
		return nil
	}
	return nil
}

func (m *Model) applyConfirm(c *confirmDialog) tea.Cmd {
	switch c.kind {
	case confirmDeleteJob:
		m.deleteJobByUID(c.jobUID)
	case confirmRemoveFFmpeg:
		m.removeFFmpeg()
	case confirmApplyEditor:
		m.applyEditor()
		m.editor = nil
	}
	return nil
}

func (m *Model) confirmView() string {
	c := m.confirm
	if c == nil {
		return ""
	}
	width := min(m.width-6, 72)
	if width < 20 {
		width = max(10, m.width-4)
	}
	if width < 1 {
		width = 1
	}
	lines := []string{
		titleStyle.Render(truncate(c.title, width)),
		"",
	}
	for _, line := range wrapConfirmText(c.body, width) {
		lines = append(lines, truncate(line, width))
	}
	lines = append(lines, "", dimStyle.Render(truncate("y/Enter confirmar · n/Esc cancelar", width)))
	box := lipglossBox(strings.Join(lines, "\n"), width)
	out := placeCenter(box, max(1, m.width), max(1, m.height))
	return clampScreen(out, max(1, m.width), max(1, m.height))
}

func wrapConfirmText(text string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}
	lines := make([]string, 0, 4)
	line := words[0]
	for _, word := range words[1:] {
		if len([]rune(line))+1+len([]rune(word)) <= width {
			line += " " + word
			continue
		}
		lines = append(lines, line)
		line = word
	}
	lines = append(lines, line)
	return lines
}
