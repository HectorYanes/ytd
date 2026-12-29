package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// keyBinding is one keyboard action. It is the single source used by the
// footer, the help modal and the README key table.
type keyBinding struct {
	Keys  string
	Label string
}

func (k keyBinding) footer() string { return k.Keys + " " + k.Label }

type keySection struct {
	Title    string
	Bindings []keyBinding
}

var (
	kbTab         = keyBinding{"tab", "panel"}
	kbMove        = keyBinding{"↑↓/jk", "mover"}
	kbReorder     = keyBinding{"shift+↑↓", "reordenar"}
	kbPick        = keyBinding{"enter", "elegir"}
	kbBack        = keyBinding{"←/esc", "volver"}
	kbDownload    = keyBinding{"d", "descargar"}
	kbEdit        = keyBinding{"e", "editar"}
	kbStart       = keyBinding{"s", "iniciar"}
	kbPause       = keyBinding{"espacio", "pausa"}
	kbCancel      = keyBinding{"x", "cancelar"}
	kbDelete      = keyBinding{"supr/retroceso", "quitar fila"}
	kbFilter      = keyBinding{"f", "filtrar"}
	kbQueueFilter = keyBinding{"/", "cola"}
	kbLog         = keyBinding{"l", "registro"}
	kbTheme       = keyBinding{"t", "tema"}
	kbSettings    = keyBinding{"F2", "ajustes"}
	kbDownloads   = keyBinding{"F1", "descargas"}
	kbHistory     = keyBinding{"F3", "historial"}
	kbHelp        = keyBinding{"?", "ayuda"}
	kbQuit        = keyBinding{"q", "salir"}

	// Extra keys shown in help/README but not in the compact footer.
	kbPage     = keyBinding{"pgup/pgdn", "página"}
	kbHomeEnd  = keyBinding{"home/end/g/G", "inicio/fin"}
	kbCopyPath = keyBinding{"y", "copiar ruta"}
	kbCompat   = keyBinding{"c", "solo compatibles"}
	kbReset    = keyBinding{"r", "restablecer selección"}
	kbKind     = keyBinding{"o", "cambiar contenedor"}
	kbHideHLS  = keyBinding{"h", "ocultar/mostrar HLS"}
	kbOnlySize = keyBinding{"p", "solo con tamaño"}
	kbCtrlC    = keyBinding{"ctrl+c", "salir"}
	kbPaste    = keyBinding{"ctrl+v", "pegar"}

	// Settings browse.
	kbSetMove   = keyBinding{"↑↓/jk", "mover"}
	kbSetEdit   = keyBinding{"enter", "editar/elegir"}
	kbSetRemove = keyBinding{"d", "quitar complemento"}

	// Modal sub-modes.
	kbApply  = keyBinding{"enter", "aplicar"}
	kbChoose = keyBinding{"enter", "elegir"}
	kbEsc    = keyBinding{"esc", "cancelar/volver"}
)

// downloadsFooterBindings are the segments shown in the downloads footer.
// The help modal must cover every binding listed here.
func downloadsFooterBindings() []keyBinding {
	return []keyBinding{
		kbTab, kbMove, kbReorder, kbPick, kbBack, kbDownload, kbEdit,
		kbStart, kbPause, kbCancel, kbFilter, kbQueueFilter, kbLog, kbTheme, kbSettings, kbHistory,
	}
}

func downloadsFooterTail() []keyBinding { return []keyBinding{kbHelp, kbQuit} }

// settingsFooterBindings returns the footer segments and tail for the settings
// page, derived from the same keymap source as the help modal.
func settingsFooterBindings(mode settingsMode, installing bool) ([]keyBinding, []keyBinding) {
	if installing {
		return []keyBinding{kbEsc}, nil
	}
	switch mode {
	case settingsEditOutDir, settingsEditSubtitleLangs:
		return []keyBinding{kbApply, kbEsc}, nil
	case settingsPickBrowser:
		return []keyBinding{kbSetMove, kbChoose, kbEsc}, nil
	default:
		return []keyBinding{kbDownloads, kbHistory, kbSetMove, kbSetEdit, kbSetRemove}, []keyBinding{kbHelp, kbQuit}
	}
}

func helpSections() []keySection {
	return []keySection{
		{
			Title: "General",
			Bindings: []keyBinding{
				kbTab, kbHelp, kbQuit, kbCtrlC, kbSettings, kbDownloads, kbHistory, kbLog, kbTheme, kbPaste,
			},
		},
		{
			Title: "Cola",
			Bindings: []keyBinding{
				kbMove, kbPage, kbHomeEnd, kbReorder, kbPick, kbEdit, kbDownload, kbStart,
				kbPause, kbCancel, kbDelete, kbCopyPath, kbQueueFilter,
			},
		},
		{
			Title: "Formatos",
			Bindings: []keyBinding{
				kbMove, kbPage, kbHomeEnd, kbPick, kbBack, kbFilter, kbCompat, kbReset,
				kbKind, kbHideHLS, kbOnlySize,
			},
		},
		{
			Title: "Ajustes",
			Bindings: []keyBinding{
				kbSetMove, kbSetEdit, kbSetRemove, kbApply, kbChoose, kbEsc,
			},
		},
	}
}

// helpBindings returns every binding listed in the help modal, in order.
func helpBindings() []keyBinding {
	var out []keyBinding
	for _, section := range helpSections() {
		out = append(out, section.Bindings...)
	}
	return out
}

// helpCoversFooter reports whether the help modal lists every key shown in the
// downloads and settings footers.
func helpCoversFooter() bool {
	known := map[string]bool{}
	for _, b := range helpBindings() {
		known[b.Keys] = true
	}
	for _, b := range downloadsFooterBindings() {
		if !known[b.Keys] {
			return false
		}
	}
	for _, b := range downloadsFooterTail() {
		if !known[b.Keys] {
			return false
		}
	}
	modes := []settingsMode{settingsBrowse, settingsEditOutDir, settingsPickBrowser, settingsEditSubtitleLangs}
	for _, mode := range modes {
		segs, tail := settingsFooterBindings(mode, false)
		for _, b := range segs {
			if !known[b.Keys] {
				return false
			}
		}
		for _, b := range tail {
			if !known[b.Keys] {
				return false
			}
		}
	}
	segs, tail := settingsFooterBindings(settingsBrowse, true)
	for _, b := range segs {
		if !known[b.Keys] {
			return false
		}
	}
	for _, b := range tail {
		if !known[b.Keys] {
			return false
		}
	}
	return true
}

func (m *Model) helpView() string {
	H, W := m.height, m.width
	if W <= 0 {
		W = 80
	}
	if H <= 0 {
		H = 24
	}
	inner := max(1, H-4)
	body := m.helpPanel(inner, max(8, W-4))
	for len(body) < inner {
		body = append(body, "")
	}
	if len(body) > inner {
		body = body[:inner]
	}
	lines := []string{m.headerView()}
	lines = append(lines, boxLines("ayuda", body, W, true)...)
	lines = append(lines, m.footerLine([]string{kbEsc.footer(), kbHelp.footer()}, ""))
	if len(lines) > H {
		lines = lines[:H]
	}
	return strings.Join(lines, "\n")
}

func bindingID(b keyBinding) string { return b.Keys + "\x00" + b.Label }

func footerBindingSet() map[string]bool {
	set := map[string]bool{}
	for _, b := range downloadsFooterBindings() {
		set[bindingID(b)] = true
	}
	for _, b := range downloadsFooterTail() {
		set[bindingID(b)] = true
	}
	modes := []settingsMode{settingsBrowse, settingsEditOutDir, settingsPickBrowser, settingsEditSubtitleLangs}
	for _, mode := range modes {
		segs, tail := settingsFooterBindings(mode, false)
		for _, b := range segs {
			set[bindingID(b)] = true
		}
		for _, b := range tail {
			set[bindingID(b)] = true
		}
	}
	segs, tail := settingsFooterBindings(settingsBrowse, true)
	for _, b := range segs {
		set[bindingID(b)] = true
	}
	for _, b := range tail {
		set[bindingID(b)] = true
	}
	return set
}

func packBindings(bindings []keyBinding, inner int) []string {
	prefix := "  "
	sep := " · "
	avail := max(8, inner-lipgloss.Width(prefix))
	var lines []string
	current := ""
	for _, b := range bindings {
		token := b.Keys + " " + b.Label
		switch {
		case current == "":
			current = token
		case lipgloss.Width(current)+lipgloss.Width(sep)+lipgloss.Width(token) <= avail:
			current += sep + token
		default:
			lines = append(lines, prefix+current)
			current = token
		}
	}
	if current != "" {
		lines = append(lines, prefix+current)
	}
	return lines
}

func (m *Model) helpPanel(rows, inner int) []string {
	lines := make([]string, 0, rows)
	add := func(text string) {
		if len(lines) < rows {
			lines = append(lines, truncateANSI(text, inner))
		}
	}
	add(dimStyle.Render("  Teclas disponibles. Esc o ? para cerrar."))
	add("")

	footerSet := footerBindingSet()
	sections := helpSections()
	titled := make([]bool, len(sections))

	// Pass 0: footer-visible bindings first (all sections). Pass 1: extras.
	for pass := 0; pass < 2; pass++ {
		for i, section := range sections {
			if len(lines) >= rows {
				return lines
			}
			var bindings []keyBinding
			for _, b := range section.Bindings {
				isFooter := footerSet[bindingID(b)]
				if (pass == 0 && isFooter) || (pass == 1 && !isFooter) {
					bindings = append(bindings, b)
				}
			}
			if len(bindings) == 0 {
				continue
			}
			if !titled[i] {
				add(titleStyle.Render("  " + section.Title))
				titled[i] = true
			}
			for _, line := range packBindings(bindings, inner) {
				if len(lines) >= rows {
					return lines
				}
				add(line)
			}
		}
	}
	return lines
}

func (m *Model) renderHelpBox() string {
	// helper kept for tests that want the box content width semantics
	_ = lipgloss.NewStyle()
	return m.helpView()
}
