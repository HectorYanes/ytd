package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
)

// Styles use the adaptive palette (see colors.go). NO_COLOR is honored by
// lipgloss/termenv (Ascii profile strips SGR); we never force a color profile.
var statusStyles = map[format.Status]lipgloss.Style{
	format.Loaded:      lipgloss.NewStyle().Foreground(paletteMauve),
	format.Downloading: lipgloss.NewStyle().Foreground(paletteSky),
	format.Paused:      lipgloss.NewStyle().Foreground(paletteGold),
	format.Done:        lipgloss.NewStyle().Foreground(paletteSilver),
	format.Error:       lipgloss.NewStyle().Foreground(paletteRose),
	format.Cancelled:   lipgloss.NewStyle().Foreground(paletteMuted),
}

var (
	headerStyle    = lipgloss.NewStyle().Background(paletteSky).Foreground(palettePaper).Bold(true)
	footerStyle    = lipgloss.NewStyle().Background(paletteCharcoal).Foreground(palettePaper)
	cursorOnStyle  = lipgloss.NewStyle().Background(paletteSky).Foreground(paletteInk).Bold(true)
	cursorOffStyle = lipgloss.NewStyle().Background(paletteCharcoal).Foreground(palettePaper).Bold(true)
	selectionMark  = lipgloss.NewStyle().Foreground(paletteGold).Bold(true)
	borderIdle     = lipgloss.NewStyle().Foreground(paletteSlate)
	borderFocus    = lipgloss.NewStyle().Foreground(paletteSky).Bold(true)
	activeTabStyle = lipgloss.NewStyle().Background(palettePaper).Foreground(paletteSky).Bold(true)
)

const (
	queueMaxRows = 8
	// minLogWidth and minLogHeight are the smallest terminal that still fits
	// the vertical log panel; below either one it hides itself.
	minLogWidth  = 76
	minLogHeight = 24
)

func (m *Model) tooSmallView() string {
	msg := truncateANSI("terminal demasiado chico", m.width)
	hint := truncateANSI(fmt.Sprintf("mínimo %dx%d · q salir", minLogWidth, minLogHeight), m.width)
	lines := make([]string, m.height)
	for i := range lines {
		lines[i] = padRight("", m.width)
	}
	switch {
	case m.height <= 0:
		return ""
	case m.height == 1:
		lines[0] = padRight(msg, m.width)
	default:
		mid := m.height / 2
		msgRow := mid - 1
		hintRow := mid
		if msgRow < 0 {
			msgRow = 0
			hintRow = min(1, m.height-1)
		}
		lines[msgRow] = padRight(msg, m.width)
		if hintRow != msgRow {
			lines[hintRow] = padRight(hint, m.width)
		}
	}
	return strings.Join(lines, "\n")
}

// contentWidth is the main column's width, excluding the vertical log panel.
func (m *Model) contentWidth() int {
	if m.bodyWidth > 0 {
		return m.bodyWidth
	}
	return m.width
}

// panelInner is the usable width inside a bordered panel.
func (m *Model) panelInner() int { return max(8, m.contentWidth()-2) }

// View renders the whole screen: a header, a URL field, and a body split
// between the queue/format explorer and, when open, a vertical log panel.
func (m *Model) View() string {
	if m.width <= 0 {
		return ""
	}
	if m.width < minLogWidth || m.height < minLogHeight {
		return m.tooSmallView()
	}
	if m.confirm != nil {
		return m.confirmView()
	}
	if m.editor != nil {
		return m.editorView()
	}
	if m.showHelp {
		return m.helpView()
	}
	if m.page == pageSettings {
		return m.settingsView()
	}
	if m.page == pageHistory {
		return m.historyView()
	}
	H, W := m.height, m.width

	sideLog := m.showLog && m.logFits()
	logWidth := 0
	if sideLog {
		logWidth = clamp(W/3, 30, 46)
	}
	m.bodyWidth = max(24, W-logWidth)

	// Header (1) + URL box (3) + footer (1) are fixed chrome.
	bodyH := max(4, H-5)

	filterVisible := m.filterVisible()
	queueFilterVisible := m.queueFilterVisible()
	m.queueView = m.queueMatches()

	// The progressive table stacks under the video table only when both have
	// rows; the extra borders and header come out of the formats area so the
	// body height does not move when a row has muxed streams.
	stacked := len(m.muxed) > 0 && len(m.visible) > 0
	extraBox := 0
	if stacked {
		extraBox = 3
	}

	// Rows spent on chrome inside the main column: both boxes' borders and
	// column headers, plus either filter line when it is visible.
	chrome := func() int {
		count := 6 + extraBox // queue box (3) + formats box (3)
		if filterVisible {
			count++
		}
		if queueFilterVisible {
			count++
		}
		return count
	}
	dataRows := bodyH - chrome()
	if dataRows < 2 && filterVisible {
		filterVisible = false
		dataRows = bodyH - chrome()
	}
	dataRows = max(2, dataRows)

	queueWanted := len(m.jobs)
	if queueWanted == 0 {
		queueWanted = 1 // the empty placeholder still needs one row
	}
	queueRows := min(queueWanted, queueMaxRows)
	queueRows = min(queueRows, max(1, dataRows-1))
	formatRows := max(1, dataRows-queueRows)
	if leftover := bodyH - chrome() - queueRows - formatRows; leftover > 0 {
		formatRows += leftover
	}
	muxedRows := 0
	if len(m.muxed) > 0 {
		muxedRows = formatRows
		if stacked {
			// Muxed rows are rare (usually just the 360p stream), so the
			// muxed panel shows at most two rows and the video/audio panel
			// keeps the rest of the height.
			const maxMuxedRows = 2
			muxedRows = min(len(m.muxed), maxMuxedRows)
			if formatRows-3-muxedRows < 1 {
				muxedRows = max(1, formatRows-4)
			}
			formatRows = max(1, formatRows-3-muxedRows)
		}
	}

	lines := make([]string, 0, H)
	lines = append(lines, m.headerView())
	lines = append(lines, m.urlBox()...)
	m.hit.url = 2
	m.hit.queueFilter = -1
	bodyTop := len(lines)

	main := make([]string, 0, bodyH)
	if queueFilterVisible {
		m.hit.queueFilter = bodyTop + len(main)
		main = append(main, m.queueFilterView())
	}
	queueBody, queueWindow := m.queuePanel(queueRows)
	queueTop := len(main)
	main = append(main, boxLines(m.queuePanelTitle(), queueBody, m.contentWidth(), m.area == areaQueue)...)
	m.hit.queue = panelHit{top: bodyTop + queueTop + 2, rows: queueWindow.rows, start: queueWindow.start}

	if filterVisible {
		m.hit.filter = bodyTop + len(main)
		main = append(main, m.filterView())
	} else {
		m.hit.filter = -1
	}

	if m.showsTop() {
		formatBody, formatWindow := m.formatsPanel(formatRows)
		formatTop := len(main)
		main = append(main, boxLines(m.videoPanelTitle(), formatBody, m.contentWidth(), m.area == areaFormats)...)
		m.hit.formats = panelHit{top: bodyTop + formatTop + 2, rows: formatWindow.rows, start: formatWindow.start}
	} else {
		m.hit.formats = panelHit{}
	}
	if muxedRows > 0 {
		muxedBody, muxedWindow := m.muxedPanel(muxedRows)
		muxedTop := len(main)
		main = append(main, boxLines(m.panelTitle("muxed", len(m.muxed)), muxedBody, m.contentWidth(), m.area == areaMuxed)...)
		m.hit.muxed = panelHit{top: bodyTop + muxedTop + 2, rows: muxedWindow.rows, start: muxedWindow.start}
	} else {
		m.hit.muxed = panelHit{}
	}

	for len(main) < bodyH {
		main = append(main, "")
	}
	if len(main) > bodyH {
		main = main[:bodyH]
	}

	if sideLog {
		entries := m.logEntries(max(0, bodyH-2), max(8, logWidth-2))
		for len(entries) < bodyH-2 {
			entries = append(entries, "")
		}
		box := boxLines("registro", entries, logWidth, false)
		lines = append(lines, joinColumns(main, m.contentWidth(), box, bodyH)...)
	} else {
		lines = append(lines, main...)
	}
	lines = append(lines, m.footerView())

	if len(lines) > H && H > 0 {
		lines = lines[:H]
	}
	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------------------
// frame pieces
// ---------------------------------------------------------------------------

func (m *Model) headerView() string {
	prefix := " ytd  "
	parts := []string{headerStyle.Render(prefix)}
	leftWidth := lipgloss.Width(prefix)
	tabs := []struct {
		page  page
		label string
	}{
		{pageDownloads, "Descargas"},
		{pageSettings, "Ajustes"},
		{pageHistory, "Historial"},
	}
	for index, tab := range tabs {
		if index > 0 {
			parts = append(parts, headerStyle.Render("  "))
			leftWidth += 2
		}
		start := leftWidth
		label := " " + tab.label
		if tab.page == m.page {
			label = "›" + tab.label
		}
		if tab.page == m.page {
			parts = append(parts, activeTabStyle.Render(label))
		} else {
			parts = append(parts, headerStyle.Render(label))
		}
		leftWidth += lipgloss.Width(label)
		m.hit.tabs[tab.page] = [2]int{start, leftWidth}
	}

	right := " out " + m.outdir + " "
	fullRightWidth := lipgloss.Width(right)
	rw := fullRightWidth
	if leftWidth+rw+1 > m.width {
		right = ""
		rw = 0
	}
	if summary := m.aggregateProgress(); summary != "" {
		segment := "  " + summary
		sw := lipgloss.Width(segment)
		if leftWidth+sw+fullRightWidth+1 <= m.width {
			parts = append(parts, headerStyle.Render(segment))
			leftWidth += sw
		}
	}
	gap := max(1, m.width-leftWidth-rw)
	line := strings.Join(parts, "") + headerStyle.Render(strings.Repeat(" ", gap))
	if right != "" {
		line += headerStyle.Render(right)
	}
	return truncateANSI(line, m.width)
}

func (m *Model) urlBox() []string {
	return boxLines("url", []string{m.urlView()}, m.width, m.area == areaURL)
}

func (m *Model) urlView() string {
	var line string
	switch {
	case m.area == areaURL:
		line = m.urlInput.View()
	case m.urlInput.Value() == "":
		line = "› pegá una URL y presioná Enter"
	default:
		line = "› " + m.urlInput.Value()
	}
	line = truncateANSI(line, max(8, m.width-2))
	if m.area == areaURL {
		return padRight(line, max(8, m.width-2))
	}
	return dimStyle.Render(line)
}

// panelTitle is the label drawn in a panel's top border.
func (m *Model) panelTitle(name string, count int) string {
	if count <= 0 {
		return name
	}
	return fmt.Sprintf("%s · %d", name, count)
}

// boxLines draws a rounded border around body with the title in the top edge.
// Every returned line is exactly width columns, which keeps the columns aligned
// and the mouse hit-test math exact.
func boxLines(title string, body []string, width int, focused bool) []string {
	width = max(6, width)
	inner := width - 2
	style := borderIdle
	if focused {
		style = borderFocus
		title = "› " + title
	}
	title = truncate(title, max(1, width-6))
	prefix := "╭─ " + title + " "
	fill := max(0, width-ansi.StringWidth(prefix)-1)
	out := make([]string, 0, len(body)+2)
	out = append(out, style.Render(prefix+strings.Repeat("─", fill)+"╮"))
	for _, line := range body {
		out = append(out, style.Render("│")+padRight(truncateANSI(line, inner), inner)+style.Render("│"))
	}
	out = append(out, style.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return out
}

// joinColumns places the log box to the right of the main column, line by line.
func joinColumns(left []string, leftWidth int, right []string, height int) []string {
	out := make([]string, 0, height)
	for index := 0; index < height; index++ {
		line := ""
		if index < len(left) {
			line = left[index]
		}
		next := ""
		if index < len(right) {
			next = right[index]
		}
		out = append(out, padRight(line, leftWidth)+next)
	}
	return out
}

// ---------------------------------------------------------------------------
// queue
// ---------------------------------------------------------------------------

type queueColumn struct {
	key   string
	title string
	width int
}

// queueColumns picks the columns that fit the main column, giving the leftover
// room to the title. Speed and remaining time stay visible as soon as the panel
// has room because they are the two values that change during a download.
func queueColumns(width int) []queueColumn {
	index := queueColumn{"index", "#", 3}
	title := queueColumn{"title", "título", 0}
	quality := queueColumn{"quality", "calidad", 13}
	audio := queueColumn{"audio", "audio", 11}
	status := queueColumn{"status", "estado", 13}
	speed := queueColumn{"speed", "velocidad", 9}
	eta := queueColumn{"eta", "restante", 8}
	size := queueColumn{"size", "tamaño", 8}

	var cols []queueColumn
	switch {
	case width < 62:
		cols = []queueColumn{index, title, status, size}
	case width < 78:
		quality.width = 9
		status.width = 11
		speed = queueColumn{"speed", "vel.", 8}
		eta = queueColumn{"eta", "eta", 6}
		size.width = 7
		cols = []queueColumn{index, title, quality, status, speed, eta, size}
	case width < 96:
		// Short headers buy the quality cell its full "1080p60 · av1" text.
		audio.width = 9
		speed = queueColumn{"speed", "vel.", 8}
		eta = queueColumn{"eta", "eta", 6}
		size.width = 7
		cols = []queueColumn{index, title, quality, audio, status, speed, eta, size}
	default:
		cols = []queueColumn{index, title, quality, audio, status, speed, eta, size}
	}
	fixed := len(cols) - 1
	for _, column := range cols {
		if column.key != "title" {
			fixed += column.width
		}
	}
	for position := range cols {
		if cols[position].key == "title" {
			cols[position].width = clamp(width-fixed, 10, 90)
		}
	}
	return cols
}

func queueHeader(cols []queueColumn) string {
	widths := make([]int, len(cols))
	cells := make([]string, len(cols))
	for index, column := range cols {
		widths[index] = column.width
		cells[index] = column.title
	}
	return joinCells(widths, cells)
}

// queuePanel renders the column header plus up to rows rows, scrolled so the
// focused job stays visible.
func (m *Model) queuePanel(rows int) ([]string, panelHit) {
	inner := m.panelInner()
	cols := queueColumns(max(1, inner-2))
	body := []string{dimStyle.Render("  " + queueHeader(cols))}
	window := panelHit{}
	if rows <= 0 {
		return body, window
	}
	order := m.queueView
	focusPosition := 0
	for position, index := range order {
		if index == m.focus {
			focusPosition = position
			break
		}
	}
	window.rows = rows
	start := 0
	if focusPosition >= rows {
		start = focusPosition - rows + 1
	}
	window.start = start
	for offset := 0; offset < rows; offset++ {
		position := start + offset
		if position >= len(order) {
			if offset == 0 && len(order) == 0 {
				message := "  (vacía) pegá una URL arriba"
				if strings.TrimSpace(m.queueFilterInput.Value()) != "" {
					message = "  (ninguna fila coincide con el filtro de la cola)"
				}
				body = append(body, dimStyle.Render(message))
			} else {
				body = append(body, "")
			}
			continue
		}
		index := order[position]
		body = append(body, m.queueRow(cols, m.jobs[index], index, index == m.focus))
	}
	return body, window
}

// queuePanelTitle shows cola · N normally and cola · matches/total while the
// queue filter hides rows.
func (m *Model) queuePanelTitle() string {
	if len(m.jobs) == 0 {
		return "cola"
	}
	if strings.TrimSpace(m.queueFilterInput.Value()) != "" {
		return fmt.Sprintf("cola · %d/%d", len(m.queueView), len(m.jobs))
	}
	return m.panelTitle("cola", len(m.jobs))
}

func (m *Model) queueRow(cols []queueColumn, job format.Job, index int, focused bool) string {
	cells := make([]string, len(cols))
	widths := make([]int, len(cols))
	for position, column := range cols {
		widths[position] = column.width
		switch column.key {
		case "index":
			cells[position] = fmt.Sprintf("%d", index+1)
		case "title":
			cells[position] = job.Label(0)
		case "quality":
			cells[position] = job.QualityLabel()
		case "audio":
			cells[position] = job.AudioLabel()
		case "status":
			cells[position] = statusCell(job, column.width)
		case "speed":
			cells[position] = transferCell(job, speedText(job))
		case "eta":
			cells[position] = transferCell(job, job.ETA)
		case "size":
			cells[position] = job.SizeLabel()
		}
	}
	marker := "  "
	if focused {
		marker = "› "
	}
	inner := m.panelInner()
	raw := joinCells(widths, cells)
	if focused {
		style := cursorOffStyle
		if m.area == areaQueue {
			style = cursorOnStyle
		}
		return style.Render(padRight(marker+raw, inner))
	}
	parts := make([]string, len(cols))
	for position, column := range cols {
		text := padRight(truncate(cells[position], widths[position]), widths[position])
		switch column.key {
		case "index":
			text = dimStyle.Render(text)
		case "status":
			text = statusStyles[job.Status].Render(text)
		}
		parts[position] = text
	}
	return truncateANSI(marker+strings.Join(parts, " "), inner)
}

// speedText keeps the number and unit; the column title already says velocidad.
func speedText(job format.Job) string {
	return strings.TrimSuffix(job.Speed, "/s")
}

// transferCell only shows live values while the row downloads. Finished rows
// keep the last speed and ETA in the job, and repeating them would be wrong.
func transferCell(job format.Job, value string) string {
	if job.Status != format.Downloading || value == "" {
		return "—"
	}
	return value
}

// statusCell is the estado column: a progress bar while the row downloads and
// the plain status label otherwise.
func statusCell(job format.Job, width int) string {
	if job.Status != format.Downloading && job.Status != format.Paused {
		return format.StatusLabel(job.Status, job.Percent)
	}
	whole := clamp(int(job.Percent+0.5), 0, 100)
	label := fmt.Sprintf("%4.0f%%", float64(whole))
	if job.Percent < 9.95 {
		label = fmt.Sprintf("%4.1f%%", math.Max(0, job.Percent))
	}
	if job.Status == format.Paused {
		part := ""
		if job.PartTotal > 0 {
			part = fmt.Sprintf(" p%d/%d", job.PartCurrent, job.PartTotal)
		}
		if part != "" {
			if text := "pausada" + part; len([]rune(text)) <= width {
				return text
			}
		}
		compact := fmt.Sprintf("%d%%", whole)
		if job.Percent < 9.95 {
			compact = fmt.Sprintf("%.1f%%", math.Max(0, job.Percent))
		}
		for _, pct := range []string{label, " " + compact, compact} {
			if text := "pausada" + pct; len([]rune(text)) <= width {
				return text
			}
		}
		if len([]rune(compact)) > width {
			return string([]rune(compact)[:max(0, width)])
		}
		return compact
	}
	barWidth := max(4, width-6)
	filled := barWidth * whole / 100
	return strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled) + label
}

// ---------------------------------------------------------------------------
// filter
// ---------------------------------------------------------------------------

// queueFilterVisible keeps the queue filter line on screen while it is being
// edited or while a query is applied.
func (m *Model) queueFilterVisible() bool {
	return m.area == areaQueueFilter || strings.TrimSpace(m.queueFilterInput.Value()) != ""
}

func (m *Model) queueFilterView() string {
	var left string
	if m.area == areaQueueFilter {
		left = m.queueFilterInput.View()
	} else if value := m.queueFilterInput.Value(); value != "" {
		left = "/ " + value
	} else {
		left = dimStyle.Render("/ filtrar cola: título, canal, url…")
	}
	count := fmt.Sprintf("%d/%d", len(m.queueView), len(m.jobs))
	return truncateANSI(" "+left+"    "+dimStyle.Render(count), m.contentWidth())
}

// filterVisible keeps the main column to queue, video+audio and muxed unless
// the user is filtering or has a filter applied; then the query line needs to
// be on screen so typing and the active query stay visible.
func (m *Model) filterVisible() bool {
	return m.area == areaFilter || strings.TrimSpace(m.filterInput.Value()) != ""
}

func (m *Model) filterView() string {
	var left string
	if m.area == areaFilter {
		left = m.filterInput.View()
	} else if value := m.filterInput.Value(); value != "" {
		left = "/ " + value
	} else {
		left = dimStyle.Render("/ filtrar: 1080, av1, opus…")
	}
	tags := fmt.Sprintf("ext:%s  tamaño:%s  hls:%s  compat:%s",
		containerOptions[m.contIdx],
		onOff(m.onlySize), onOff(!m.hideHLS), onOff(m.compatOnly))
	return truncateANSI(" "+left+"    "+dimStyle.Render(tags), m.contentWidth())
}

func onOff(on bool) string {
	if on {
		return accentStyle.Render("sí")
	}
	return dimStyle.Render("no")
}

// ---------------------------------------------------------------------------
// format explorer
// ---------------------------------------------------------------------------

// colSpec is one column of a formats table.
type colSpec struct {
	key   string
	title string
	width int
}

// columnBuilder lays out a table's columns for a given inner width.
type columnBuilder func(width int) []colSpec

func colsWidth(cols []colSpec) int {
	total := 0
	for _, c := range cols {
		total += c.width
	}
	return total + max(0, len(cols)-1)
}

// fitColumns distributes available width equally across columns. The "sel"
// column is kept fixed; the remaining width is shared by the other columns.
// If columns would become too narrow, it drops the least important ones from
// the end.
func fitColumns(width int, cols []colSpec) []colSpec {
	out := append([]colSpec(nil), cols...)
	const minColWidth = 4
	const selWidth = 3
	fixedSel := len(out) > 0 && out[0].key == "sel"
	for len(out) > 1 {
		gaps := max(0, len(out)-1)
		available := width - gaps
		fixed := 0
		flexible := len(out)
		if fixedSel {
			fixed = selWidth
			flexible = len(out) - 1
		}
		if flexible <= 0 || (available-fixed)/max(1, flexible) >= minColWidth {
			break
		}
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return out
	}
	gaps := max(0, len(out)-1)
	available := width - gaps
	if fixedSel {
		flexible := len(out) - 1
		if flexible <= 0 {
			out[0].width = max(selWidth, available)
			return out
		}
		remaining := max(flexible*minColWidth, available-selWidth)
		base := remaining / flexible
		extra := remaining % flexible
		out[0].width = selWidth
		for i := 1; i < len(out); i++ {
			out[i].width = base
			if (i - 1) < extra {
				out[i].width++
			}
		}
		return out
	}
	available = max(len(out)*minColWidth, available)
	base := available / len(out)
	extra := available % len(out)
	for i := range out {
		out[i].width = base
		if i < extra {
			out[i].width++
		}
	}
	return out
}

// videoColumns is the video stream table: no id, ext, acodec or hdr.
func videoColumns(width int) []colSpec {
	return fitColumns(width, []colSpec{
		{"sel", "sel", 3},
		{"res", "res", 11},
		{"vcodec", "vcodec", 9},
		{"fps", "fps", 4},
		{"br", "br", 7},
		{"size", "tamaño", 8},
	})
}

// audioColumns is the audio stream table shown after a video is picked.
func audioColumns(width int) []colSpec {
	return fitColumns(width, []colSpec{
		{"sel", "sel", 3},
		{"acodec", "acodec", 9},
		{"ext", "ext", 5},
		{"lang", "idioma", 7},
		{"br", "br", 7},
		{"quality", "calidad", 10},
		{"size", "tamaño", 8},
	})
}

// muxedColumns is the progressive table: both codecs, still no id or ext.
func muxedColumns(width int) []colSpec {
	return fitColumns(width, []colSpec{
		{"sel", "sel", 3},
		{"res", "res", 11},
		{"vcodec", "vcodec", 9},
		{"acodec", "acodec", 9},
		{"fps", "fps", 4},
		{"br", "br", 7},
		{"size", "tamaño", 8},
	})
}

// videoPanelTitle labels the top table with what it currently lists.
func (m *Model) videoPanelTitle() string {
	name := "videos"
	if m.stage == stageAudio {
		name = "audio"
		if job := m.focusedJob(); job != nil && job.VideoID != "" {
			name += " para " + job.VideoID
		}
	}
	if m.stage == stageSubtitle {
		name = "subtítulos"
		if job := m.focusedJob(); job != nil {
			if job.SubtitleLang != "" {
				name += " · seleccionado: " + job.SubtitleLang
			} else {
				name += " · ninguno"
			}
		}
		if len(m.visibleSubs) == 0 {
			return name
		}
		return fmt.Sprintf("%s · %d", name, len(m.visibleSubs))
	}
	if len(m.visible) == 0 {
		return name
	}
	return fmt.Sprintf("%s · %d", name, len(m.visible))
}

// formatsPanel renders the top table: the video streams, or the audio streams of
// the video already chosen.
func (m *Model) formatsPanel(rows int) ([]string, panelHit) {
	if m.stage == stageSubtitle {
		return m.subtitleTable(rows)
	}
	builder := columnBuilder(videoColumns)
	if m.stage == stageAudio {
		builder = audioColumns
	}
	return m.formatTable(builder, m.visible, m.fmtCursor, rows, m.area == areaFormats,
		"(no hay formatos — ajustá el filtro)")
}

func (m *Model) subtitleTable(rows int) ([]string, panelHit) {
	body := []string{dimStyle.Render("  sel  idioma   nombre")}
	window := panelHit{}
	if rows <= 0 {
		return body, window
	}
	// items: index 0 = none, 1..n = visibleSubs
	total := 1 + len(m.visibleSubs)
	window.rows = rows
	start := 0
	if m.subtitleCursor >= rows {
		start = m.subtitleCursor - rows + 1
	}
	window.start = start
	for offset := 0; offset < rows; offset++ {
		index := start + offset
		if index >= total {
			body = append(body, "")
			continue
		}
		var line string
		selected := false
		if job := m.focusedJob(); job != nil {
			if index == 0 {
				selected = job.SubtitleLang == ""
			} else {
				selected = job.SubtitleLang == m.visibleSubs[index-1].Lang
			}
		}
		focused := index == m.subtitleCursor
		mark := "   "
		switch {
		case focused && selected:
			mark = "›● "
		case focused:
			mark = "›  "
		case selected:
			mark = " ● "
		}
		if index == 0 {
			line = mark + "  -      (ninguno)"
		} else {
			track := m.visibleSubs[index-1]
			name := track.Name
			if name == "" {
				name = track.Lang
			}
			line = fmt.Sprintf("%s  %-6s %s", mark, track.Lang, name)
		}
		plain := padRight(truncate(line, m.panelInner()), m.panelInner())
		if index == m.subtitleCursor {
			style := cursorOffStyle
			if m.area == areaFormats {
				style = cursorOnStyle
			}
			body = append(body, style.Render(plain))
		} else if selected {
			body = append(body, selectedStyle.Render(plain))
		} else {
			body = append(body, plain)
		}
	}
	if len(m.visibleSubs) == 0 {
		msg := "(no hay subtítulos disponibles para este video)"
		if job := m.focusedJob(); job != nil && len(job.Subtitles) > 0 {
			msg = "(no hay subtítulos en los idiomas configurados)"
		}
		// replace last empty line if possible
		if len(body) > 1 {
			body[len(body)-1] = dimStyle.Render("  " + msg)
		} else {
			body = append(body, dimStyle.Render("  "+msg))
		}
	}
	return body, window
}

// muxedPanel renders the progressive (video+audio) formats table.
func (m *Model) muxedPanel(rows int) ([]string, panelHit) {
	return m.formatTable(muxedColumns, m.muxed, m.muxedCursor, rows, m.area == areaMuxed,
		"(no hay formatos muxed)")
}

// formatTable renders a column header plus up to rows rows, scrolled so the
// cursor stays visible.
func (m *Model) formatTable(builder columnBuilder, entries []format.Fmt, cursor, rows int, active bool, empty string) ([]string, panelHit) {
	inner := m.panelInner()
	cols := builder(max(1, inner-2))
	body := []string{dimStyle.Render("  " + formatHeader(cols))}
	window := panelHit{}
	if rows <= 0 {
		return body, window
	}
	window.rows = rows
	start := 0
	if cursor >= rows {
		start = cursor - rows + 1
	}
	window.start = start
	for offset := 0; offset < rows; offset++ {
		index := start + offset
		if index >= len(entries) {
			if offset == 0 && len(entries) == 0 {
				body = append(body, dimStyle.Render("  "+empty))
			} else {
				body = append(body, "")
			}
			continue
		}
		body = append(body, m.formatRow(cols, entries[index], index == cursor, active))
	}
	return body, window
}

func formatHeader(cols []colSpec) string {
	cells := make([]string, len(cols))
	widths := make([]int, len(cols))
	for i, c := range cols {
		cells[i] = c.title
		widths[i] = c.width
	}
	return joinCells(widths, cells)
}

func (m *Model) formatRow(cols []colSpec, candidate format.Fmt, cursor, active bool) string {
	values := m.formatValues(candidate)
	raw := make([]string, len(cols))
	for i, c := range cols {
		raw[i] = padRight(truncate(values[c.key], c.width), c.width)
	}
	plain := strings.Join(raw, " ")
	marker := "  "
	if cursor {
		marker = "› "
	}
	inner := m.panelInner()
	if cursor {
		style := cursorOffStyle
		if active {
			style = cursorOnStyle
		}
		return style.Render(padRight(marker+plain, inner))
	}
	parts := make([]string, len(cols))
	for i, c := range cols {
		text := raw[i]
		if style, ok := formatCellStyle(c.key); ok {
			text = style.Render(text)
		}
		parts[i] = text
	}
	return truncateANSI(marker+strings.Join(parts, " "), inner)
}

func (m *Model) formatValues(candidate format.Fmt) map[string]string {
	mark := ""
	job := m.focusedJob()
	if job != nil {
		if candidate.ID == job.VideoID {
			mark = "V"
		}
		if candidate.ID == job.AudioID {
			if mark == "" {
				mark = "A"
			} else {
				mark = "V+A"
			}
		}
	}
	return map[string]string{
		"sel":     mark,
		"res":     candidate.Resolution(),
		"vcodec":  firstNonEmpty(candidate.VCodecName(), "—"),
		"acodec":  firstNonEmpty(candidate.ACodecName(), "—"),
		"fps":     fpsLabel(candidate),
		"br":      format.HumanBitrate(candidate.TBR),
		"ext":     firstNonEmpty(candidate.Ext, "—"),
		"lang":    firstNonEmpty(candidate.Language, "—"),
		"quality": firstNonEmpty(candidate.Note, "—"),
		"size":    format.HumanSize(candidate.Size),
	}
}

func formatCellStyle(key string) (lipgloss.Style, bool) {
	if key == "sel" {
		return selectionMark, true
	}
	return lipgloss.Style{}, false
}

func fpsLabel(candidate format.Fmt) string {
	if candidate.FPS > 1 {
		return fmt.Sprintf("%d", int(candidate.FPS))
	}
	return "—"
}

// ---------------------------------------------------------------------------
// log and footer
// ---------------------------------------------------------------------------

// logEntries renders the last limit log lines at the given width.
func (m *Model) logEntries(limit, width int) []string {
	if limit <= 0 {
		return nil
	}
	width = max(8, width)
	out := make([]string, 0, limit)
	for _, entry := range m.logLines {
		for _, line := range wrapCells(entry.text, width) {
			out = append(out, styleLogLine(entry.level, line))
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func styleLogLine(level, text string) string {
	switch level {
	case "warn":
		return warnStyle.Render(text)
	case "error":
		return errorStyle.Render(text)
	case "ok":
		return okStyle.Render(text)
	default:
		return dimStyle.Render(text)
	}
}

// wrapCells breaks text into lines of at most width display cells. It breaks
// at the last space when one fits, and hard-breaks long unspaced runs such as
// paths and URLs so no content is lost.
func wrapCells(text string, width int) []string {
	if width < 1 {
		return []string{text}
	}
	var lines []string
	var line []rune
	cells := 0
	flush := func() {
		lines = append(lines, string(line))
		line = nil
		cells = 0
	}
	for _, r := range text {
		runeWidth := ansi.StringWidth(string(r))
		if cells+runeWidth > width && len(line) > 0 {
			if space := lastSpaceIndex(line); space > 0 {
				lines = append(lines, string(line[:space]))
				line = append([]rune{}, line[space+1:]...)
				cells = cellsOf(line)
				if cells+runeWidth > width {
					flush()
				}
			} else {
				flush()
			}
		}
		line = append(line, r)
		cells += runeWidth
	}
	return append(lines, string(line))
}

func lastSpaceIndex(line []rune) int {
	for index := len(line) - 1; index > 0; index-- {
		if line[index] == ' ' {
			return index
		}
	}
	return -1
}

func cellsOf(line []rune) int {
	total := 0
	for _, r := range line {
		total += ansi.StringWidth(string(r))
	}
	return total
}

func (m *Model) footerView() string {
	if m.page == pageSettings {
		segs, tail := settingsFooterBindings(m.settings.mode, m.ffmpegInstalling)
		segments := make([]string, 0, len(segs))
		for _, b := range segs {
			segments = append(segments, b.footer())
		}
		tailStr := ""
		if len(tail) > 0 {
			parts := make([]string, 0, len(tail))
			for _, b := range tail {
				parts = append(parts, b.footer())
			}
			tailStr = strings.Join(parts, " · ")
		}
		return m.footerLine(segments, tailStr)
	}
	if m.page == pageHistory {
		return m.footerLine([]string{
			"F1 descargas", "F2 ajustes", "↑↓ mover", "enter/d re-encolar", "y copiar URL", "c limpiar historial",
		}, "q salir")
	}
	segs := downloadsFooterBindings()
	segments := make([]string, 0, len(segs))
	for _, b := range segs {
		segments = append(segments, b.footer())
	}
	tailParts := make([]string, 0, len(downloadsFooterTail()))
	for _, b := range downloadsFooterTail() {
		tailParts = append(tailParts, b.footer())
	}
	return m.footerLine(segments, strings.Join(tailParts, " · "))
}

// footerLine fits as many segments as the width allows and always keeps tail.
// When a notice is active it is shown alongside the full footer; the footer is
// never hidden (the tail/keys stay visible).
func (m *Model) footerLine(segments []string, tail string) string {
	if m.notice == "" {
		full := m.fullFooterLine(segments, tail, 0)
		return footerStyle.Render(padRight(truncate(full, m.width), m.width))
	}
	notice := m.noticeText()
	// Reserve room for the notice so it can be shown, while keeping the full
	// footer (segments + tail) visible. The footer/keymaps are never truncated.
	reserved := min(lipgloss.Width(notice)+2, max(16, m.width/3))
	full := m.fullFooterLine(segments, tail, reserved)
	fullWidth := lipgloss.Width(full)
	room := m.width - fullWidth - 2
	if room > 0 {
		n := truncate(notice, room)
		style := warnStyle
		if m.noticeKind == noticeError {
			style = errorStyle
		}
		return style.Render(n) + "  " + footerStyle.Render(full)
	}
	// Width is tight: keep the full footer visible and drop the notice.
	return footerStyle.Render(truncate(m.fullFooterLine(segments, tail, 0), m.width))
}

func (m *Model) fullFooterLine(segments []string, tail string, reserved int) string {
	room := m.width - lipgloss.Width(tail) - 3 - reserved
	if room < 0 {
		room = 0
	}
	left := ""
	for _, segment := range segments {
		candidate := segment
		if left != "" {
			candidate = left + " · " + segment
		}
		if lipgloss.Width(candidate) > room {
			break
		}
		left = candidate
	}
	line := tail
	if left != "" {
		if tail == "" {
			line = left
		} else {
			line = left + " · " + tail
		}
	}
	return truncate(line, m.width)
}

// ---------------------------------------------------------------------------
// small rendering helpers
// ---------------------------------------------------------------------------

func truncateANSI(text string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(text, width, "…")
}

func joinCells(widths []int, cells []string) string {
	parts := make([]string, len(cells))
	for index, cell := range cells {
		limit := widths[index]
		parts[index] = padRight(truncate(cell, limit), limit)
	}
	return strings.TrimRight(strings.Join(parts, " "), " ")
}

func padRight(text string, width int) string {
	gap := width - ansi.StringWidth(text)
	if gap <= 0 {
		return text
	}
	return text + strings.Repeat(" ", gap)
}

func lipglossBox(content string, width int) string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(paletteMauve).
		Width(width).
		Padding(1, 2).
		Render(content)
}

func placeCenter(content string, width, height int) string {
	boxWidth := lipgloss.Width(content)
	boxHeight := lipgloss.Height(content)
	left := max(0, (width-boxWidth)/2)
	top := max(0, (height-boxHeight)/2)
	lines := strings.Split(content, "\n")
	prefix := strings.Repeat(" ", left)
	padded := make([]string, 0, len(lines)+top)
	for index := 0; index < top; index++ {
		padded = append(padded, "")
	}
	for _, line := range lines {
		padded = append(padded, prefix+line)
	}
	return strings.Join(padded, "\n")
}

func clampScreen(s string, width, height int) string {
	if width <= 0 || height <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, line := range lines {
		if lipgloss.Width(line) > width {
			lines[i] = truncateANSI(line, width)
		}
	}
	// Pad to exact height so full-screen modals match layout invariants.
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
