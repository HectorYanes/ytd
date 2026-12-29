package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"ytd/internal/store"
	"ytd/internal/ytdlp"
)

// page is the top-level tab: the download queue or the settings page.
type page int

const (
	pageDownloads page = iota
	pageSettings
	pageHistory
)

// settingsMode is what the settings page is doing with the keyboard.
type settingsMode int

const (
	settingsBrowse settingsMode = iota
	settingsEditOutDir
	settingsPickBrowser
	settingsEditSubtitleLangs
)

const (
	settingsRowOutDir        = 0
	settingsRowCookies       = 1
	settingsRowPlugins       = 2
	settingsRowSubtitles     = 3
	settingsRowSubtitleLangs = 4
	settingsRowSubtitleMode  = 5
	settingsRowTheme         = 6
	settingsRowCount         = 7
)

// settingsState is the settings page's own cursor and widgets. It lives beside
// the download state so switching tabs never loses the queue.
type settingsState struct {
	row                int
	mode               settingsMode
	outdirInput        textinput.Model
	subtitleLangsInput textinput.Model
	browsers           []ytdlp.Browser
	browserCursor      int
}

func newSettingsState(outdir string) settingsState {
	input := textinput.New()
	input.Placeholder = "/ruta/a/descargas"
	input.Prompt = "› "
	input.CharLimit = 0
	input.SetValue(outdir)
	langs := textinput.New()
	langs.Placeholder = "es,en,pt"
	langs.Prompt = "› "
	langs.CharLimit = 0
	return settingsState{outdirInput: input, subtitleLangsInput: langs}
}

// handleSettingsKey owns every key while the settings page is visible.
func (m *Model) handleSettingsKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch m.settings.mode {
	case settingsEditOutDir:
		switch key {
		case "esc":
			m.settings.outdirInput.SetValue(m.outdir)
			m.settings.outdirInput.Blur()
			m.settings.mode = settingsBrowse
			return nil
		case "enter":
			if m.applyOutDir(m.settings.outdirInput.Value()) {
				m.settings.outdirInput.Blur()
				m.settings.mode = settingsBrowse
			}
			return nil
		case "ctrl+v":
			return pasteClipboardCmd()
		}
		var cmd tea.Cmd
		m.settings.outdirInput, cmd = m.settings.outdirInput.Update(msg)
		return cmd

	case settingsEditSubtitleLangs:
		switch key {
		case "esc":
			m.settings.subtitleLangsInput.SetValue(m.subtitleLangs)
			m.settings.subtitleLangsInput.Blur()
			m.settings.mode = settingsBrowse
			return nil
		case "enter":
			m.subtitleLangs = normalizeSubtitleLangs(m.settings.subtitleLangsInput.Value())
			m.settings.subtitleLangsInput.SetValue(m.subtitleLangs)
			m.settings.subtitleLangsInput.Blur()
			m.settings.mode = settingsBrowse
			m.saveSettings()
			m.notify("Idiomas de subtítulos guardados.")
			return nil
		case "ctrl+v":
			return pasteClipboardCmd()
		}
		var cmd tea.Cmd
		m.settings.subtitleLangsInput, cmd = m.settings.subtitleLangsInput.Update(msg)
		return cmd

	case settingsPickBrowser:
		choices := m.browserChoices()
		switch key {
		case "esc", "left":
			m.settings.mode = settingsBrowse
		case "up", "k":
			m.settings.browserCursor = clamp(m.settings.browserCursor-1, 0, len(choices)-1)
		case "down", "j":
			m.settings.browserCursor = clamp(m.settings.browserCursor+1, 0, len(choices)-1)
		case "home", "g":
			m.settings.browserCursor = 0
		case "end", "G":
			m.settings.browserCursor = len(choices) - 1
		case "enter":
			if len(choices) > 0 {
				m.chooseBrowser(choices[m.settings.browserCursor].Name)
			}
			m.settings.mode = settingsBrowse
		}
		return nil
	}

	switch key {
	case "q":
		return m.quit()
	case "?":
		m.showHelp = true
	case "esc":
		if m.ffmpegInstalling {
			m.cancelFFmpegInstall()
		} else {
			m.openPage(pageDownloads)
		}
	case "f1", "alt+1":
		m.openPage(pageDownloads)
	case "f2", "alt+2":
		// Already here.
	case "f3", "alt+3":
		m.openPage(pageHistory)
	case "up", "k", "shift+tab":
		r := m.settings.row - 1
		for r >= 0 && !m.settingsRowVisible(r) {
			r--
		}
		if r >= 0 {
			m.settings.row = r
		}
	case "down", "j", "tab":
		r := m.settings.row + 1
		for r <= settingsRowTheme && !m.settingsRowVisible(r) {
			r++
		}
		if r <= settingsRowTheme {
			m.settings.row = r
		}
	case "home", "g":
		m.settings.row = 0
	case "end", "G":
		m.settings.row = settingsRowTheme
	case "d":
		if m.settings.row == settingsRowPlugins {
			if m.ffmpegInstalling || !ytdlp.HasManagedFFmpeg() {
				m.removeFFmpeg()
			} else {
				m.openConfirmRemoveFFmpeg()
			}
		}
	case "enter", "right", " ":
		switch m.settings.row {
		case settingsRowOutDir:
			m.startOutDirEdit()
		case settingsRowCookies:
			m.openBrowserPicker()
		case settingsRowPlugins:
			return m.startFFmpegInstall()
		case settingsRowSubtitles:
			m.toggleSubtitlesEnabled()
		case settingsRowSubtitleLangs:
			if m.subtitlesEnabled {
				m.startSubtitleLangsEdit()
			}
		case settingsRowSubtitleMode:
			if m.subtitlesEnabled {
				m.toggleSubtitleMode()
			}
		case settingsRowTheme:
			m.cycleTheme(1)
		}
	case "left":
		if m.settings.row == settingsRowTheme {
			m.cycleTheme(-1)
		}
	}
	return nil
}

// openPage switches the top-level tab and leaves the downloads focus usable.
func (m *Model) openPage(target page) {
	if m.page == target {
		return
	}
	m.page = target
	m.settings.mode = settingsBrowse
	m.settings.outdirInput.Blur()
	m.settings.subtitleLangsInput.Blur()
	m.setArea(areaQueue)
	if target == pageSettings {
		m.settings.outdirInput.SetValue(m.outdir)
		m.settings.subtitleLangsInput.SetValue(m.subtitleLangs)
	}
}

func (m *Model) startOutDirEdit() {
	m.settings.mode = settingsEditOutDir
	m.settings.outdirInput.SetValue(m.outdir)
	m.settings.outdirInput.Focus()
}

// applyOutDir validates, applies and persists a new output directory. It
// returns false when the input was empty, so the editor can stay open.
func (m *Model) applyOutDir(raw string) bool {
	dir := normalizeOutDir(raw, ytdlp.HomeDir())
	if dir == "" {
		m.writeLog("warn", "La carpeta de salida no puede quedar vacía.")
		m.notifyWarn("La carpeta de salida no puede quedar vacía.")
		return false
	}
	m.outdir = dir
	m.manager.SetOutDir(dir)
	m.settings.outdirInput.SetValue(dir)
	m.saveSettings()
	m.writeLog("dim", "carpeta de salida: "+dir)
	m.notify("Las descargas van a " + dir)
	return true
}

// normalizeOutDir expands a leading ~, resolves a relative path against home
// and cleans the result. Empty input stays empty so callers can reject it.
func normalizeOutDir(raw, home string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if raw == "~" {
		raw = home
	} else if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		raw = filepath.Join(home, raw[2:])
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(home, raw)
	}
	return filepath.Clean(raw)
}

// openBrowserPicker is the only place that scans for browsers, so startup and
// normal navigation never touch the filesystem for this.
func (m *Model) openBrowserPicker() {
	detect := m.detectBrowsers
	if detect == nil {
		detect = ytdlp.DetectBrowsers
	}
	m.settings.browsers = detect()
	m.settings.mode = settingsPickBrowser
	m.settings.browserCursor = 0
	for index, choice := range m.browserChoices() {
		if choice.Name == m.cookiesBrowser {
			m.settings.browserCursor = index
			break
		}
	}
}

// browserChoices is "(none)" followed by the detected browsers, keeping the
// saved browser visible even if it was not detected this time.
func (m *Model) browserChoices() []ytdlp.Browser {
	choices := []ytdlp.Browser{{Name: "", Label: "(ninguno — usar el config de yt-dlp)"}}
	choices = append(choices, m.settings.browsers...)
	if m.cookiesBrowser == "" {
		return choices
	}
	for _, choice := range choices {
		if choice.Name == m.cookiesBrowser {
			return choices
		}
	}
	return append(choices, ytdlp.Browser{Name: m.cookiesBrowser, Label: ytdlp.BrowserLabel(m.cookiesBrowser)})
}

func (m *Model) chooseBrowser(name string) {
	m.cookiesMu.Lock()
	m.cookiesBrowser = name
	m.cookiesMu.Unlock()
	m.manager.SetCookiesBrowser(name)
	m.saveSettings()
	if name == "" {
		m.writeLog("dim", "cookies: usando el config de yt-dlp")
		m.notify("Cookies: usa el config de yt-dlp.")
		return
	}
	label := ytdlp.BrowserLabel(name)
	m.writeLog("dim", "cookies: leyendo desde "+label)
	m.notify("Cookies: se leen desde " + label + ".")
}

func (m *Model) browserValue() string {
	name := m.cookiesSnapshot()
	if name == "" {
		return "(ninguno — usar el config de yt-dlp)"
	}
	return ytdlp.BrowserLabel(name)
}

// cookiesSnapshot is the browser the next analysis should use. Settings can
// change it while a command is in flight, hence the lock.
func (m *Model) cookiesSnapshot() string {
	m.cookiesMu.RLock()
	defer m.cookiesMu.RUnlock()
	return m.cookiesBrowser
}

func (m *Model) saveSettings() {
	if m.settingsPath == "" {
		return
	}
	err := store.SaveSettings(m.settingsPath, store.Settings{
		OutDir:           m.outdir,
		CookiesBrowser:   m.cookiesBrowser,
		SubtitlesEnabled: m.subtitlesEnabled,
		SubtitleLangs:    m.subtitleLangs,
		SubtitleMode:     m.subtitleMode,
		Theme:            CurrentTheme(),
	})
	if err != nil {
		m.writeLog("warn", "settings: no se pudo guardar: "+err.Error())
	}
}

func (m *Model) syncSubtitleConfig() {
	m.manager.SetSubtitleConfig(ytdlp.SubtitleConfig{Enabled: m.subtitlesEnabled, Mode: m.subtitleMode})
}

func (m *Model) settingsRowVisible(row int) bool {
	if row == settingsRowSubtitleLangs || row == settingsRowSubtitleMode {
		return m.subtitlesEnabled
	}
	return row >= 0 && row < settingsRowCount
}

func (m *Model) settingsMaxRow() int {
	return settingsRowTheme
}

func (m *Model) clampSettingsRow() {
	if m.settings.row > settingsRowTheme {
		m.settings.row = settingsRowTheme
	}
	if m.settings.row < 0 {
		m.settings.row = 0
	}
	for m.settings.row > 0 && !m.settingsRowVisible(m.settings.row) {
		m.settings.row--
	}
}

func (m *Model) cycleTheme(delta int) {
	names := ThemeNames()
	if len(names) == 0 {
		return
	}
	current := CurrentTheme()
	index := 0
	for i, name := range names {
		if name == current {
			index = i
			break
		}
	}
	next := (index + delta) % len(names)
	if next < 0 {
		next += len(names)
	}
	ApplyTheme(names[next])
	m.saveSettings()
	m.notify("Tema: " + CurrentTheme())
}

func (m *Model) toggleSubtitlesEnabled() {
	m.subtitlesEnabled = !m.subtitlesEnabled
	if !m.subtitlesEnabled {
		if m.settings.mode == settingsEditSubtitleLangs {
			m.settings.subtitleLangsInput.Blur()
			m.settings.mode = settingsBrowse
		}
		m.clampSettingsRow()
	}
	m.saveSettings()
	m.syncSubtitleConfig()
	if m.subtitlesEnabled {
		m.notify("Subtítulos activados.")
	} else {
		m.notify("Subtítulos desactivados.")
	}
}

func (m *Model) startSubtitleLangsEdit() {
	if !m.subtitlesEnabled {
		m.writeLog("warn", "Activá Subtítulos primero para configurar idiomas.")
		m.notifyWarn("Activá Subtítulos primero para configurar idiomas.")
		return
	}
	m.settings.mode = settingsEditSubtitleLangs
	m.settings.subtitleLangsInput.SetValue(m.subtitleLangs)
	m.settings.subtitleLangsInput.Focus()
}

func (m *Model) toggleSubtitleMode() {
	if m.subtitleMode == store.SubtitleModeEmbed {
		m.subtitleMode = store.SubtitleModeSidecar
		m.saveSettings()
		m.syncSubtitleConfig()
		m.notify("Subtítulos: se descargarán aparte en .srt.")
		return
	}
	if m.ffmpeg == "" {
		m.subtitleMode = store.SubtitleModeSidecar
		m.saveSettings()
		m.syncSubtitleConfig()
		m.writeLog("warn", "Para embeber subtítulos con ffmpeg tenés que instalar ffmpeg. La opción volvió a descarga aparte.")
		m.notifyWarn("Para embeber subtítulos con ffmpeg tenés que instalar ffmpeg. La opción volvió a descarga aparte.")
		return
	}
	m.subtitleMode = store.SubtitleModeEmbed
	m.saveSettings()
	m.syncSubtitleConfig()
	m.notify("Subtítulos: se embeberán con ffmpeg.")
}

func normalizeSubtitleLangs(raw string) string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return strings.Join(out, ",")
}

func (m *Model) subtitleModeLabel() string {
	if m.subtitleMode == store.SubtitleModeEmbed {
		return "embeber con ffmpeg"
	}
	return "descargar aparte (.srt)"
}

// ffmpegPluginValue is the Complementos row text: the ffmpeg ytd will use and
// where it came from.
func (m *Model) ffmpegPluginValue() string {
	if m.ffmpegInstalling {
		return "descargando… (Esc cancela)"
	}
	if m.ffmpegOrigin != "" {
		return "instalado · " + m.ffmpegOrigin
	}
	if !ytdlp.FFmpegInstallAvailable() {
		return "no instalado — instalalo con tu gestor de paquetes"
	}
	return "no instalado — descarga opcional (~" + ytdlp.FFmpegInstallSize() + ")"
}

// startFFmpegInstall downloads a portable ffmpeg on demand. It refuses when one
// is already available, when a download is running, and on platforms ytd has no
// build for.
func (m *Model) startFFmpegInstall() tea.Cmd {
	if m.ffmpegInstalling {
		m.writeLog("warn", "ffmpeg ya se está descargando…")
		m.notifyWarn("ffmpeg ya se está descargando…")
		return nil
	}
	if m.ffmpegOrigin != "" {
		m.writeLog("warn", "ffmpeg ya está disponible ("+m.ffmpegOrigin+").")
		m.notifyWarn("ffmpeg ya está disponible (" + m.ffmpegOrigin + ").")
		return nil
	}
	if !ytdlp.FFmpegInstallAvailable() {
		m.writeLog("warn", "Acá no hay una copia portable para descargar; instalá ffmpeg con tu gestor de paquetes.")
		m.notifyWarn("Acá no hay una copia portable para descargar; instalá ffmpeg con tu gestor de paquetes.")
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.installCancel = cancel
	m.ffmpegInstalling = true
	m.writeLog("dim", "descargando ffmpeg (~"+ytdlp.FFmpegInstallSize()+")…")
	return m.installFFmpegCmd(ctx)
}

func (m *Model) installFFmpegCmd(ctx context.Context) tea.Cmd {
	logs := m.installLogs
	return func() tea.Msg {
		err := ytdlp.InstallFFmpeg(ctx, nil, func(line string) {
			select {
			case logs <- line:
			default:
			}
		})
		return ffmpegInstallMsg{err: err}
	}
}

// cancelFFmpegInstall stops the running install and reports it.
func (m *Model) cancelFFmpegInstall() {
	if m.installCancel != nil {
		m.installCancel()
		m.installCancel = nil
	}
	m.ffmpegInstalling = false
	m.writeLog("warn", "descarga de ffmpeg cancelada")
	m.notifyWarn("Descarga de ffmpeg cancelada.")
}

// handleFFmpegInstalled applies the result of an install. A cancellation is
// already reported by cancelFFmpegInstall, so it stays quiet here.
func (m *Model) handleFFmpegInstalled(err error) tea.Cmd {
	m.installCancel = nil
	m.ffmpegInstalling = false
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		m.writeLog("error", "ffmpeg: "+err.Error())
		m.notifyError("No se pudo instalar ffmpeg: " + err.Error())
		return nil
	}
	m.applyFFmpeg()
	return nil
}

// applyFFmpeg re-resolves ffmpeg after an install or removal and updates the
// manager, so the next download uses it without a restart.
func (m *Model) applyFFmpeg() {
	res := ytdlp.ResolveFFmpeg()
	m.ffmpeg = res.Path
	m.ffmpegOrigin = res.Origin
	m.manager.SetFFmpegPath(m.ffmpeg)
	m.refreshDerived()
	if res.Path == "" {
		if m.subtitleMode == store.SubtitleModeEmbed {
			m.subtitleMode = store.SubtitleModeSidecar
			m.saveSettings()
			m.syncSubtitleConfig()
			m.writeLog("warn", "subtítulos: ffmpeg no disponible, se volvió a descarga aparte (.srt)")
		}
		m.writeLog("dim", "ffmpeg: ninguna copia disponible")
		m.notify("ffmpeg quitado. Las descargas vuelven al merge MP4 en Go.")
		return
	}
	m.writeLog("ok", "ffmpeg: "+res.Origin)
	m.notify("ffmpeg listo: ya podés elegir WebM/MKV.")
}

// removeFFmpeg deletes only the managed copy, never one from PATH, the yt-dlp
// config or beside the executable.
func (m *Model) removeFFmpeg() {
	if m.ffmpegInstalling {
		m.writeLog("warn", "Esperá a que termine la descarga.")
		m.notifyWarn("Esperá a que termine la descarga.")
		return
	}
	if !ytdlp.HasManagedFFmpeg() {
		m.writeLog("warn", "No hay una copia administrada de ffmpeg para quitar.")
		m.notifyWarn("No hay una copia administrada de ffmpeg para quitar.")
		return
	}
	if err := ytdlp.RemoveManagedFFmpeg(); err != nil {
		m.writeLog("error", "ffmpeg: "+err.Error())
		m.notifyError("No se pudo quitar ffmpeg.")
		return
	}
	m.writeLog("dim", "copia administrada de ffmpeg eliminada")
	m.applyFFmpeg()
}

// settingsView renders the whole settings page: header, one panel, footer.
func (m *Model) settingsView() string {
	H, W := m.height, m.width
	inner := max(1, H-4)
	body := m.settingsPanel(inner)
	for len(body) < inner {
		body = append(body, "")
	}
	if len(body) > inner {
		body = body[:inner]
	}
	lines := []string{m.headerView()}
	lines = append(lines, boxLines("ajustes", body, W, true)...)
	lines = append(lines, m.footerView())
	if len(lines) > H && H > 0 {
		lines = lines[:H]
	}
	return strings.Join(lines, "\n")
}

// settingsPanel renders the editable rows and, when open, the browser picker.
func (m *Model) settingsPanel(rows int) []string {
	inner := max(8, m.width-4)
	lines := make([]string, 0, rows)
	add := func(text string) {
		if len(lines) < rows {
			lines = append(lines, truncateANSI(text, inner))
		}
	}
	mark := func(row int) string {
		if m.settings.mode == settingsBrowse && m.settings.row == row {
			return selectedStyle.Render("› ")
		}
		return "  "
	}

	add("")
	add(mark(settingsRowOutDir) + titleStyle.Render("carpeta de salida"))
	if m.settings.mode == settingsEditOutDir {
		add("    " + m.settings.outdirInput.View())
	} else {
		add("    " + accentStyle.Render(m.outdir))
	}
	add("")
	add(mark(settingsRowCookies) + titleStyle.Render("cookies desde"))
	add("    " + accentStyle.Render(m.browserValue()))

	if m.settings.mode == settingsPickBrowser {
		add("")
		choices := m.browserChoices()
		add(dimStyle.Render("  ↑↓ mover · Enter aceptar · Esc cancelar"))
		limit := max(1, rows-len(lines))
		start := 0
		if m.settings.browserCursor >= limit {
			start = m.settings.browserCursor - limit + 1
		}
		for index := start; index < len(choices) && len(lines) < rows; index++ {
			label := "    " + choices[index].Label
			if index == m.settings.browserCursor {
				label = selectedStyle.Render("  › " + choices[index].Label)
			}
			add(label)
		}
		if len(m.settings.browsers) == 0 {
			add(dimStyle.Render("    (no se detectó ningún navegador instalado)"))
		}
		return lines
	}

	add("")
	add(mark(settingsRowPlugins) + titleStyle.Render("complementos"))
	add("    " + accentStyle.Render(m.ffmpegPluginValue()))
	if m.ffmpegInstalling {
		add(dimStyle.Render("    Esc cancela"))
	} else {
		add(dimStyle.Render("    Enter instalar · d quitar (solo la copia administrada)"))
	}

	add("")
	add(mark(settingsRowSubtitles) + titleStyle.Render("subtítulos"))
	subValue := "desactivados"
	if m.subtitlesEnabled {
		subValue = "activados"
	}
	add("    " + accentStyle.Render(subValue))
	add(dimStyle.Render("    Enter alterna"))

	if m.subtitlesEnabled {
		add("")
		add(mark(settingsRowSubtitleLangs) + titleStyle.Render("idiomas de subtítulos"))
		if m.settings.mode == settingsEditSubtitleLangs {
			add("    " + m.settings.subtitleLangsInput.View())
		} else {
			langs := m.subtitleLangs
			if langs == "" {
				langs = "(todos los disponibles)"
			}
			add("    " + accentStyle.Render(langs))
		}
		add(dimStyle.Render("    Enter editar (ej: es,en,pt)"))

		add("")
		add(mark(settingsRowSubtitleMode) + titleStyle.Render("modo de subtítulos"))
		add("    " + accentStyle.Render(m.subtitleModeLabel()))
		add(dimStyle.Render("    Enter alterna (embeber requiere ffmpeg)"))
	}

	add("")
	add(mark(settingsRowTheme) + titleStyle.Render("tema"))
	add("    " + accentStyle.Render(CurrentTheme()))
	add(dimStyle.Render("    Enter/←→ cambia"))

	add("")
	add(dimStyle.Render("  yt-dlp   " + m.ytdlpOrigin))
	jsRuntime := m.jsRuntime
	if jsRuntime == "" {
		jsRuntime = "falta — corré ytd --update"
	}
	add(dimStyle.Render("  deno     " + jsRuntime))
	if m.settingsPath != "" {
		add(dimStyle.Render("  settings " + m.settingsPath))
	}
	return lines
}
