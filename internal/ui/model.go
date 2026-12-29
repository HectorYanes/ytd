// Package ui is the bubbletea interface: a URL bar, a queue, a format explorer
// and a log pane, mirroring the layout the Textual version had.
package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
	"ytd/internal/store"
	"ytd/internal/ytdlp"
)

// AnalyzeFunc fetches the JSON for one URL; swapped out in tests.
type AnalyzeFunc func(ctx context.Context, url string, flat bool) (ytdlp.AnalyzeResult, error)

// Options configures the application.
type Options struct {
	OutDir        string
	StartURLs     []string
	MaxConcurrent int
	MergeFormat   string // "" means: read the user's yt-dlp config
	Spawn         ytdlp.SpawnFunc
	Analyze       AnalyzeFunc
	Seed          []format.Job // pre-analyzed rows, used by tests
	StatePath     string       // queue file; empty means the per-user default
	SettingsPath  string       // settings file; empty means the per-user default
	HistoryPath   string       // history file; empty means the per-user default
	// DetectBrowsers is swapped out in tests so no test depends on the host's
	// installed browsers. Nil probes the real filesystem, lazily.
	DetectBrowsers func() []ytdlp.Browser
	// DisableMouse omits terminal mouse capture (tea.WithMouseCellMotion).
	DisableMouse bool
	// DisableAltScreen omits the alternate screen buffer (tea.WithAltScreen).
	DisableAltScreen bool
	// DisableBell suppresses the terminal bell/OSC 9 alert on batch completion.
	DisableBell bool
}

var (
	containerOptions = []string{"all", "mp4", "webm", "m4a"}

	// Styles use the adaptive palette (see colors.go). NO_COLOR is honored by
	// lipgloss/termenv (Ascii profile strips SGR); we never force a color profile.
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(paletteSky)
	dimStyle      = lipgloss.NewStyle().Faint(true).Foreground(paletteMuted)
	errorStyle    = lipgloss.NewStyle().Foreground(paletteRose)
	warnStyle     = lipgloss.NewStyle().Foreground(paletteGold)
	okStyle       = lipgloss.NewStyle().Foreground(paletteSilver)
	accentStyle   = lipgloss.NewStyle().Foreground(paletteMauve)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(paletteSky)
	progressStyle = lipgloss.NewStyle().Foreground(paletteSky)
)

// area is which widget owns printable keys.
type area int

const (
	areaURL area = iota
	areaQueue
	areaFormats
	areaMuxed
	areaFilter
	areaQueueFilter
)

// stage is what the top explorer table lists: the video streams, or the audio
// streams that can be merged with the video the user already picked.
type stage int

const (
	stageVideo stage = iota
	stageAudio
	stageSubtitle
)

type logEntry struct {
	text  string
	level string
}

// panelHit is one scrollable table's on-screen window: the first terminal line
// that draws data, how many lines it draws, and which logical row sits on top.
type panelHit struct {
	top   int
	rows  int
	start int
}

func (p panelHit) rowAt(y int) (int, bool) {
	if !p.inside(y) {
		return 0, false
	}
	return p.start + (y - p.top), true
}

func (p panelHit) inside(y int) bool {
	return p.rows > 0 && y >= p.top && y < p.top+p.rows
}

// insideLoose also accepts the panel header line, so a wheel over it scrolls.
func (p panelHit) insideLoose(y int) bool {
	return p.rows > 0 && y >= p.top-1 && y < p.top+p.rows
}

// hitRegions is where the widgets ended up on the last render.
type hitRegions struct {
	queue       panelHit
	formats     panelHit
	muxed       panelHit
	url         int
	filter      int
	queueFilter int
	// tabs holds the clickable x range of each top-level tab on the header
	// line: [page][0] is the first column, [page][1] the one past the end.
	tabs [3][2]int
}

// Model is the whole application state.
type Model struct {
	outdir        string
	mergeFormat   string
	maxConcurrent int
	ffmpeg        string
	ffmpegOrigin  string
	nativeMerge   bool
	ytdlpOrigin   string
	jsRuntime     string

	width  int
	height int
	// bodyWidth is the main column's width, excluding the vertical log panel.
	// It is recomputed on every render.
	bodyWidth int

	jobs  []format.Job
	focus int

	urlInput         textinput.Model
	filterInput      textinput.Model
	queueFilterInput textinput.Model
	// queueView maps displayed queue rows to job indexes after the queue
	// filter: it is every index when the filter is empty.
	queueView  []int
	area       area
	contIdx    int
	onlySize   bool
	hideHLS    bool
	compatOnly bool
	showLog    bool

	// visible is the top explorer table: the video streams, or the audio streams
	// compatible with the video already chosen. muxed is the second table, shown
	// only when the row carries progressive (video+audio) formats.
	visible        []format.Fmt
	fmtCursor      int
	muxed          []format.Fmt
	muxedCursor    int
	visibleSubs    []format.SubtitleTrack
	subtitleCursor int
	stage          stage
	// stageUID is the job the stage belongs to, so changing rows resets the
	// explorer back to the video list.
	stageUID int

	editor  *editor
	confirm *confirmDialog

	// showHelp toggles the help modal. While open it traps every key except
	// Esc and ?, which close it.
	showHelp bool

	// hit remembers the on-screen regions of the queue and format tables so mouse
	// events land on the right row. It is recomputed on every render.
	hit hitRegions

	logLines   []logEntry
	notice     string
	noticeKind noticeKind
	noticeAt   time.Time

	manager        *ytdlp.Manager
	store          *store.Store
	dirty          bool
	flushScheduled bool
	// batch tracks the downloads currently in progress so the last completion
	// can report how the batch went.
	batchActive bool
	batchDone   int
	batchFailed int
	disableBell bool
	updates     chan format.Job
	logs        chan managerLog
	// installLogs carries the ffmpeg install progress out of its goroutine, so
	// the log updates while the archive downloads and extracts.
	installLogs      chan string
	ffmpegInstalling bool
	installCancel    context.CancelFunc
	pending          map[int]bool
	analyzeFn        AnalyzeFunc
	initCmds         []tea.Cmd
	quitting         bool

	// The settings page is its own top-level tab; its state lives here so the
	// queue keeps running while it is open.
	page             page
	settingsPath     string
	historyPath      string
	cookiesBrowser   string
	subtitlesEnabled bool
	subtitleLangs    string
	subtitleMode     string
	// cookiesMu guards cookiesBrowser against the analysis goroutine reading it
	// while the settings page changes it.
	cookiesMu           sync.RWMutex
	detectBrowsers      func() []ytdlp.Browser
	settings            settingsState
	history             []store.HistoryEntry
	historyCursor       int
	confirmClearHistory bool
}

// New builds the model; Init returns the commands it queues.
func New(options Options) *Model {
	if options.MaxConcurrent < 1 {
		options.MaxConcurrent = 1
	}
	mergeFormat := options.MergeFormat
	if mergeFormat == "" {
		mergeFormat = ytdlp.DetectUserMergeFormat()
	}

	settingsPath := options.SettingsPath
	if settingsPath == "" {
		if path, err := store.SettingsPath(); err == nil {
			settingsPath = path
		}
	}
	saved, settingsWarning := store.LoadSettings(settingsPath)
	ApplyTheme(saved.Theme)

	historyPath := options.HistoryPath
	if historyPath == "" {
		if path, err := store.HistoryPath(); err == nil {
			historyPath = path
		}
	}
	historyEntries, historyWarning := store.LoadHistory(historyPath)

	outdir := options.OutDir
	if outdir == "" {
		outdir = saved.OutDir
	}
	if outdir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		outdir = filepath.Join(home, "Downloads")
	}
	detectBrowsers := options.DetectBrowsers
	if detectBrowsers == nil {
		detectBrowsers = ytdlp.DetectBrowsers
	}

	urlInput := textinput.New()
	urlInput.Placeholder = "Pegá una URL (o varias, separadas por espacio) y presioná Enter"
	urlInput.Prompt = "› "
	urlInput.CharLimit = 0
	filterInput := textinput.New()
	filterInput.Placeholder = "filtrar: 1080, av1, opus, muxed…"
	filterInput.Prompt = "/ "
	queueFilterInput := textinput.New()
	queueFilterInput.Placeholder = "filtrar cola: título, canal, url…"
	queueFilterInput.Prompt = "/ "
	queueFilterInput.CharLimit = 0

	ffmpegRes := ytdlp.ResolveFFmpeg()

	m := &Model{
		outdir:           outdir,
		mergeFormat:      mergeFormat,
		maxConcurrent:    options.MaxConcurrent,
		ffmpeg:           ffmpegRes.Path,
		ffmpegOrigin:     ffmpegRes.Origin,
		nativeMerge:      ytdlp.NativeMergeEnabled(),
		ytdlpOrigin:      "",
		jsRuntime:        ytdlp.DenoRuntime(ytdlp.RuntimeDirs()),
		width:            100,
		height:           32,
		urlInput:         urlInput,
		filterInput:      filterInput,
		queueFilterInput: queueFilterInput,
		showLog:          true,
		hideHLS:          false,
		updates:          make(chan format.Job, 256),
		logs:             make(chan managerLog, 256),
		installLogs:      make(chan string, 64),
		pending:          map[int]bool{},
		settingsPath:     settingsPath,
		historyPath:      historyPath,
		cookiesBrowser:   saved.CookiesBrowser,
		subtitlesEnabled: saved.SubtitlesEnabled,
		subtitleLangs:    saved.SubtitleLangs,
		subtitleMode:     saved.SubtitleMode,
		detectBrowsers:   detectBrowsers,
		settings:         newSettingsState(outdir),
		disableBell:      options.DisableBell,
		history:          historyEntries,
	}
	if m.subtitleMode == "" {
		m.subtitleMode = store.SubtitleModeSidecar
	}
	if m.subtitleMode == store.SubtitleModeEmbed && m.ffmpeg == "" {
		m.subtitleMode = store.SubtitleModeSidecar
	}
	if options.Analyze == nil {
		// Read the browser on every call: the settings page can change it while
		// the app is running, and the next analysis must honor the new value.
		m.analyzeFn = func(ctx context.Context, url string, flat bool) (ytdlp.AnalyzeResult, error) {
			return ytdlp.AnalyzeWith(ctx, url, flat, 180*time.Second, m.cookiesSnapshot())
		}
	} else {
		m.analyzeFn = options.Analyze
	}

	statePath := options.StatePath
	if statePath == "" {
		if path, err := store.QueuePath(); err == nil {
			statePath = path
		}
	}
	var restored store.Restored
	if statePath != "" {
		m.store = store.New(statePath)
		restored = m.store.Load()
	}
	for _, job := range restored.Jobs {
		m.jobs = append(m.jobs, job)
	}

	if resolution, err := ytdlp.Resolve(); err == nil {
		m.ytdlpOrigin = resolution.Origin
	} else {
		m.ytdlpOrigin = "falta — corré ytd --update"
	}

	m.manager = ytdlp.NewManager(m.outdir, m.maxConcurrent, func(job format.Job) {
		// Progress snapshots are cheap: dropping one under load is fine, the
		// next update carries the same or newer state.
		select {
		case m.updates <- job:
		default:
		}
	})
	m.manager.OnLine = func(uid int, line string) {
		select {
		case m.logs <- managerLog{uid: uid, line: line}:
		default:
		}
	}
	if resolution, err := ytdlp.Resolve(); err == nil {
		m.manager.Prefix = resolution.Prefix
	}
	if statePath != "" {
		m.manager.StagingRoot = filepath.Join(filepath.Dir(statePath), "staging")
	}
	m.manager.MergeFormat = m.mergeFormat
	m.manager.FFmpegPath = m.ffmpeg
	m.manager.SetCookiesBrowser(m.cookiesBrowser)
	m.syncSubtitleConfig()
	if options.Spawn != nil {
		m.manager.Spawn = options.Spawn
	}

	for _, job := range options.Seed {
		job := job
		m.jobs = append(m.jobs, job)
	}
	m.nextUID()
	for _, url := range options.StartURLs {
		m.initCmds = append(m.initCmds, m.addURL(url)...)
	}
	if m.notice != "" {
		m.initCmds = append(m.initCmds, m.NoticeCmd())
	}

	m.writeLog("dim", fmt.Sprintf("yt-dlp: %s", m.ytdlpOrigin))
	if m.ffmpeg != "" {
		m.writeLog("dim", fmt.Sprintf("ffmpeg: %s", m.ffmpeg))
	} else {
		m.writeLog("warn", "ffmpeg no encontrado: ytd mezcla video+audio MP4 por su cuenta. Los streams WebM/MKV y los metadatos/miniatura todavía necesitan ffmpeg.")
	}
	if m.nativeMerge {
		m.writeLog("warn", "YTD_NATIVE_MERGE está activado: ytd mezcla video+audio MP4 en Go y omite metadatos/miniatura.")
	}
	if m.jsRuntime == "" {
		m.writeLog("warn", "No se encontró deno: YouTube no va a listar formatos. Corré ytd --update para instalarlo.")
	}
	if settingsWarning != "" {
		m.writeLog("warn", settingsWarning)
	}
	if historyWarning != "" {
		m.writeLog("warn", historyWarning)
	}
	if m.store != nil {
		if restored.Warning != "" {
			m.writeLog("warn", restored.Warning)
		}
		if len(restored.Jobs) > 0 {
			m.writeLog("dim", fmt.Sprintf("cola: %d fila(s) restauradas", len(restored.Jobs)))
		}
		if len(restored.Resume) > 0 {
			resumable := make([]format.Job, 0, len(restored.Resume))
			blocked := 0
			for _, uid := range restored.Resume {
				job := m.jobByUID(uid)
				if job == nil {
					continue
				}
				if m.needsFFmpeg(job) {
					blocked++
					continue
				}
				resumable = append(resumable, *job)
			}
			if queued := m.manager.Submit(resumable...); queued > 0 {
				m.writeLog("dim", fmt.Sprintf("reanudando %d descarga(s)", queued))
			}
			if blocked > 0 {
				m.writeLog("warn", fmt.Sprintf("%d reanudación(es) necesitan ffmpeg (Ajustes → Complementos); no se iniciaron.", blocked))
			}
		}
	}
	m.refreshDerived()
	return m
}

func (m *Model) nextUID() int {
	max := 0
	for _, job := range m.jobs {
		if job.UID > max {
			max = job.UID
		}
	}
	return max + 1
}

// Init focuses the URL bar and starts the manager pump.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.urlInput.Focus(), m.waitUpdate(), m.waitLog(), m.waitInstallLog()}
	if m.store != nil {
		cmds = append(cmds, m.flushCmd())
	}
	cmds = append(cmds, m.initCmds...)
	return tea.Batch(cmds...)
}

// ---------------------------------------------------------------------------
// messages
// ---------------------------------------------------------------------------

type managerMsg struct{ job format.Job }

// managerLog is one yt-dlp output line that is not progress, forwarded so the
// log can explain why a download has not started moving yet.
type managerLog struct {
	uid  int
	line string
}

type analyzeMsg struct {
	uid    int
	result ytdlp.AnalyzeResult
	err    error
}

// installLog is one progress line from the ffmpeg install goroutine.
type installLog struct{ line string }

// ffmpegInstallMsg is the final result of an ffmpeg install.
type ffmpegInstallMsg struct{ err error }

type noticeExpired struct{ at time.Time }

// flushMsg is the periodic tick that writes a dirty queue to disk.
type flushMsg struct{}

// flushCmd schedules the next queue write, mirroring the two-second interval the
// Textual version used. It only arms a tick while dirty work is pending.
func (m *Model) flushCmd() tea.Cmd {
	if m.store == nil || !m.dirty || m.flushScheduled {
		return nil
	}
	m.flushScheduled = true
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return flushMsg{} })
}

// markDirty says the queue changed and must reach disk on the next tick.
func (m *Model) markDirty() { m.dirty = true }

// flushQueue writes the queue when it changed. A failure keeps the row dirty so
// the next tick retries, and reports the problem in the log.
func (m *Model) flushQueue() {
	if m.store == nil || !m.dirty {
		return
	}
	m.dirty = false
	if err := m.store.Save(m.jobs); err != nil {
		m.dirty = true
		m.writeLog("warn", "cola: no se pudo guardar ("+err.Error()+")")
	}
}

// quit flushes the queue before leaving, so an immediate q never loses a row.
func (m *Model) quit() tea.Cmd {
	m.quitting = true
	m.flushQueue()
	return tea.Quit
}

func (m *Model) waitUpdate() tea.Cmd {
	return func() tea.Msg {
		job, ok := <-m.updates
		if !ok {
			return nil
		}
		return managerMsg{job: job}
	}
}

// waitLog is the second pump: yt-dlp's own lines arrive on their own channel so
// a burst of them can never delay a progress update.
func (m *Model) waitLog() tea.Cmd {
	return func() tea.Msg {
		entry, ok := <-m.logs
		if !ok {
			return nil
		}
		return entry
	}
}

// waitInstallLog pumps the ffmpeg install progress.
func (m *Model) waitInstallLog() tea.Cmd {
	return func() tea.Msg {
		line, ok := <-m.installLogs
		if !ok {
			return nil
		}
		return installLog{line: line}
	}
}

func (m *Model) analyzeCmd(uid int, url string) tea.Cmd {
	analyze := m.analyzeFn
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		result, err := analyze(ctx, url, true)
		return analyzeMsg{uid: uid, result: result, err: err}
	}
}

// ---------------------------------------------------------------------------
// update
// ---------------------------------------------------------------------------

// Update handles one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	before := m.noticeAt
	model, cmd := m.update(msg)
	out := model.(*Model)
	// notify() stamps the notice with a fresh timestamp; only then does the
	// footer need its expiry timer. Comparing the stamp here covers every key
	// handler and the settings page, and keeps unrelated updates (progress
	// snapshots, resizes) from arming extra ticks.
	if out.notice != "" && !out.noticeAt.Equal(before) {
		cmd = tea.Batch(cmd, out.NoticeCmd())
	}
	if flush := out.flushCmd(); flush != nil {
		cmd = tea.Batch(cmd, flush)
	}
	return out, cmd
}

// update dispatches one message; Update wraps it to arm the notice timer and
// flush scheduling.
func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch typed := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = typed.Width, typed.Height
		m.urlInput.Width = max(20, typed.Width-6)
		m.filterInput.Width = max(20, typed.Width-30)
		m.settings.outdirInput.Width = max(20, typed.Width-8)
		return m, nil

	case managerMsg:
		m.applySnapshot(typed.job)
		return m, m.waitUpdate()

	case managerLog:
		m.writeLog("dim", fmt.Sprintf("#%d %s", typed.uid, typed.line))
		return m, m.waitLog()

	case installLog:
		m.writeLog("dim", typed.line)
		return m, m.waitInstallLog()

	case ffmpegInstallMsg:
		return m, m.handleFFmpegInstalled(typed.err)

	case analyzeMsg:
		delete(m.pending, typed.uid)
		return m, m.applyAnalysis(typed)

	case noticeExpired:
		if typed.at.Equal(m.noticeAt) {
			m.notice = ""
		}
		return m, nil

	case flushMsg:
		m.flushScheduled = false
		m.flushQueue()
		return m, nil

	case tea.KeyMsg:
		if typed.String() == "ctrl+c" {
			return m, m.quit()
		}
		return m, m.handleKey(typed)
	case tea.MouseMsg:
		if m.showHelp {
			return m, nil
		}
		return m, m.handleMouse(typed)
	}
	return m, nil
}

func (m *Model) applySnapshot(job format.Job) {
	for index := range m.jobs {
		if m.jobs[index].UID != job.UID {
			continue
		}
		previous := m.jobs[index].Status
		job.Formats = m.jobs[index].Formats // formats live in the UI, not the manager
		m.jobs[index] = job
		m.markDirty()
		if previous != job.Status {
			m.onStatusChange(job)
			m.trackBatch(previous, job.Status)
		}
		break
	}
	m.refreshDerived()
}

func (m *Model) onStatusChange(job format.Job) {
	switch job.Status {
	case format.Downloading:
		m.showLog = true
		m.writeLog("dim", fmt.Sprintf("descargando %s", job.Label(60)))
	case format.Done:
		m.writeLog("ok", fmt.Sprintf("listo %s → %s", job.Label(60), job.Path))
		m.recordHistory(job)
	case format.Error:
		m.writeLog("error", fmt.Sprintf("falló %s: %s", job.Label(40), job.Error))
		m.recordHistory(job)
	case format.Cancelled:
		m.writeLog("warn", fmt.Sprintf("cancelado %s", job.Label(60)))
		m.recordHistory(job)
	case format.Paused:
		m.writeLog("dim", fmt.Sprintf("pausado %s", job.Label(60)))
		m.recordHistory(job)
	}
}

func (m *Model) recordHistory(job format.Job) {
	if job.URL == "" {
		return
	}
	entry := store.HistoryEntry{
		URL:        job.URL,
		Title:      job.Title,
		Status:     string(job.Status),
		FinishedAt: time.Now().Format(time.RFC3339),
		Path:       job.Path,
		Size:       job.Size,
		Error:      job.Error,
	}
	m.history = append([]store.HistoryEntry{entry}, m.history...)
	if m.historyPath == "" {
		return
	}
	if err := store.SaveHistory(m.historyPath, m.history); err != nil {
		m.writeLog("warn", "history: no se pudo guardar: "+err.Error())
	}
}

func (m *Model) applyAnalysis(msg analyzeMsg) tea.Cmd {
	job := m.jobByUID(msg.uid)
	if job == nil {
		return nil
	}
	if msg.err != nil {
		job.Status = format.Error
		// The log wraps this in full; only the status cell is short.
		job.Error = truncate(msg.err.Error(), 2000)
		m.writeLog("error", fmt.Sprintf("no se pudo analizar %s: %s", job.URL, job.Error))
		m.notifyError("No se pudo analizar: " + job.Error)
		m.refreshDerived()
		return nil
	}
	if warning := lastLine(msg.result.Warnings); warning != "" {
		m.writeLog("warn", "yt-dlp avisó: "+truncate(warning, 150))
	}
	expanded := m.absorb(job, msg.result)
	m.refreshDerived()
	if expanded != nil {
		return tea.Batch(expanded...)
	}
	if job.Status == format.Error {
		m.writeLog("error", job.Error)
		m.notifyError(job.Error)
	}
	return nil
}

// absorb fills a row from an analysis result; a playlist is expanded into one
// row per entry and the analyses for those rows are returned.
func (m *Model) absorb(job *format.Job, result ytdlp.AnalyzeResult) []tea.Cmd {
	if result.Info.Type == "playlist" {
		return m.expandPlaylist(job, result.Info)
	}
	if result.Info.Title != "" {
		job.Title = result.Info.Title
	} else if result.Info.ID != "" {
		job.Title = result.Info.ID
	} else {
		job.Title = job.URL
	}
	job.Uploader = result.Info.Uploader
	job.Duration = result.Info.Duration
	job.Formats = result.Formats
	job.Subtitles = format.SubtitleTracks(result.Info)
	if job.VideoID == "" && job.AudioID == "" {
		job.VideoID, job.AudioID = m.defaultSelection(job.Formats)
	}
	m.markDirty()
	return nil
}

func (m *Model) expandPlaylist(job *format.Job, info format.Info) []tea.Cmd {
	entries := make([]format.Info, 0, len(info.Entries))
	for _, entry := range info.Entries {
		if entry.ID != "" || entry.URL != "" || entry.WebpageURL != "" {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		job.Status = format.Error
		job.Error = "lista vacía"
		return nil
	}
	index := m.indexOf(job.UID)
	m.jobs = append(m.jobs[:index], m.jobs[index+1:]...)
	if strings.TrimSpace(m.queueFilterInput.Value()) != "" {
		m.queueFilterInput.SetValue("")
	}

	var added []format.Job
	var cmds []tea.Cmd
	for _, entry := range entries {
		url := firstNonEmpty(entry.URL, entry.WebpageURL)
		if url == "" && entry.ID != "" {
			url = "https://www.youtube.com/watch?v=" + entry.ID
		}
		if url == "" || m.hasURL(url) {
			continue
		}
		fresh := format.NewJob(m.nextUID(), url)
		fresh.Title = firstNonEmpty(entry.Title, url)
		fresh.Uploader = firstNonEmpty(entry.Uploader, info.Uploader)
		fresh.Duration = entry.Duration
		switch entry.Availability {
		case "private", "premium_only", "subscriber_only":
			fresh.Status = format.Error
			fresh.Error = fmt.Sprintf("no disponible (%s)", entry.Availability)
		}
		added = append(added, *fresh)
	}
	m.jobs = append(m.jobs[:index], append(added, m.jobs[index:]...)...)
	m.markDirty()
	if index < len(m.jobs) && len(added) > 0 {
		m.focus = index
	} else {
		m.focus = clampFocus(m.focus, m.jobs)
	}
	title := firstNonEmpty(info.Title, "lista")
	m.writeLog("dim", fmt.Sprintf("lista '%s': %d fila(s)", title, len(added)))
	if len(added) > 0 {
		m.notify(fmt.Sprintf("%d filas de %s", len(added), title))
	} else {
		m.notify("Nada para agregar.")
	}
	for _, element := range added {
		if element.Status == format.Error {
			continue
		}
		uid := element.UID
		m.pending[uid] = true
		cmds = append(cmds, m.analyzeCmd(uid, element.URL))
	}
	return cmds
}

// ---------------------------------------------------------------------------
// keys
// ---------------------------------------------------------------------------

// readClipboard is the clipboard source behind Ctrl+V; tests replace it.
var readClipboard = clipboard.ReadAll

// pasteClipboardCmd reads the clipboard and replays it as a paste key event, so
// the focused text input inserts it with its own sanitizing and cursor handling.
// The textinput's own Ctrl+V returns a private message this model never sees, so
// the shortcut is routed here instead.
func pasteClipboardCmd() tea.Cmd {
	return func() tea.Msg {
		text, err := readClipboard()
		if err != nil || text == "" {
			return nil
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true}
	}
}

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	if m.confirm != nil {
		return m.handleConfirmKey(msg)
	}
	if m.editor != nil {
		return m.handleEditorKey(msg)
	}
	if m.showHelp {
		return m.handleHelpKey(msg)
	}
	if m.page == pageSettings {
		return m.handleSettingsKey(msg)
	}
	if m.page == pageHistory {
		return m.handleHistoryKey(msg)
	}
	switch msg.String() {
	case "f2", "alt+2":
		m.openPage(pageSettings)
		return nil
	case "f3", "alt+3":
		m.openPage(pageHistory)
		return nil
	case "f1", "alt+1":
		return nil
	}
	switch m.area {
	case areaURL:
		switch msg.String() {
		case "q":
			// With nothing typed, q is a quit rather than a stray character;
			// once there is text the bar keeps it so a URL is never lost.
			if m.urlInput.Value() == "" {
				return m.quit()
			}
		case "ctrl+v":
			return pasteClipboardCmd()
		case "enter":
			raw := strings.TrimSpace(m.urlInput.Value())
			if raw == "" {
				return nil
			}
			m.urlInput.SetValue("")
			var cmds []tea.Cmd
			for _, url := range strings.Fields(raw) {
				cmds = append(cmds, m.addURL(url)...)
			}
			if len(cmds) > 0 {
				m.setArea(areaFormats)
			}
			return tea.Batch(cmds...)
		case "down", "tab":
			m.setArea(areaQueue)
			return nil
		case "esc":
			m.urlInput.Blur()
			return nil
		}
		var cmd tea.Cmd
		m.urlInput, cmd = m.urlInput.Update(msg)
		return cmd
	case areaFilter:
		switch msg.String() {
		case "ctrl+v":
			return pasteClipboardCmd()
		case "esc", "enter":
			m.setArea(areaQueue)
			return nil
		case "tab":
			return m.cycleArea(true)
		case "shift+tab":
			return m.cycleArea(false)
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.refreshVisible()
		return cmd
	case areaQueueFilter:
		switch msg.String() {
		case "ctrl+v":
			return pasteClipboardCmd()
		case "esc", "enter", "up", "down":
			m.setArea(areaQueue)
			return nil
		case "tab":
			m.setArea(areaQueue)
			return m.cycleArea(true)
		case "shift+tab":
			m.setArea(areaQueue)
			return m.cycleArea(false)
		}
		var cmd tea.Cmd
		m.queueFilterInput, cmd = m.queueFilterInput.Update(msg)
		m.refreshDerived()
		return cmd
	}
	return m.handleBodyKey(msg)
}

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if msg.Action == tea.MouseActionPress {
			return m.scrollMouse(msg.Y, -3)
		}
	case tea.MouseButtonWheelDown:
		if msg.Action == tea.MouseActionPress {
			return m.scrollMouse(msg.Y, 3)
		}
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return nil
	}
	if msg.Y == 0 {
		for _, target := range []page{pageDownloads, pageSettings, pageHistory} {
			region := m.hit.tabs[target]
			if region[1] > region[0] && msg.X >= region[0] && msg.X < region[1] {
				m.openPage(target)
				return nil
			}
		}
	}
	if m.page == pageSettings || m.page == pageHistory {
		return nil
	}
	switch {
	case m.hit.url > 0 && msg.Y == m.hit.url:
		m.setArea(areaURL)
	case m.hit.queueFilter >= 0 && msg.Y == m.hit.queueFilter:
		m.setArea(areaQueueFilter)
	case m.hit.filter >= 0 && msg.Y == m.hit.filter:
		m.setArea(areaFilter)
	case m.hit.queue.inside(msg.Y):
		if position, ok := m.hit.queue.rowAt(msg.Y); ok && position >= 0 && position < len(m.queueView) {
			index := m.queueView[position]
			if index < 0 || index >= len(m.jobs) {
				break
			}
			if m.focus != index {
				m.focus = index
				m.fmtCursor = 0
				m.refreshDerived()
			}
			m.setArea(areaQueue)
		}
	case m.hit.formats.inside(msg.Y):
		if index, ok := m.hit.formats.rowAt(msg.Y); ok && index >= 0 && index < len(m.visible) {
			m.fmtCursor = index
			m.setArea(areaFormats)
		}
	case m.hit.muxed.inside(msg.Y):
		if index, ok := m.hit.muxed.rowAt(msg.Y); ok && index >= 0 && index < len(m.muxed) {
			m.muxedCursor = index
			m.setArea(areaMuxed)
		}
	}
	return nil
}

// scrollMouse routes a wheel event to the panel under the pointer.
func (m *Model) scrollMouse(y, delta int) tea.Cmd {
	switch {
	case m.hit.muxed.insideLoose(y):
		m.setArea(areaMuxed)
		m.moveMuxedCursor(delta)
	case m.hit.formats.insideLoose(y):
		m.setArea(areaFormats)
		m.moveFormatCursor(delta)
	case m.hit.queue.insideLoose(y):
		m.setArea(areaQueue)
		if delta > 0 {
			m.moveFocus(1)
		} else {
			m.moveFocus(-1)
		}
	}
	return nil
}

// setArea moves keyboard focus to one pane and manages text input focus.
func (m *Model) setArea(target area) {
	m.area = target
	switch target {
	case areaURL:
		m.filterInput.Blur()
		m.queueFilterInput.Blur()
		m.urlInput.Focus()
	case areaFilter:
		m.urlInput.Blur()
		m.queueFilterInput.Blur()
		m.filterInput.Focus()
	case areaQueueFilter:
		m.urlInput.Blur()
		m.filterInput.Blur()
		m.queueFilterInput.Focus()
	default:
		m.urlInput.Blur()
		m.filterInput.Blur()
		m.queueFilterInput.Blur()
	}
}

// cycleArea moves focus through URL → queue → videos → muxed → filter and back,
// skipping the muxed table when the row has no progressive formats.
func (m *Model) cycleArea(forward bool) tea.Cmd {
	order := []area{areaURL, areaQueue}
	if m.showsTop() {
		order = append(order, areaFormats)
	}
	if len(m.muxed) > 0 {
		order = append(order, areaMuxed)
	}
	order = append(order, areaFilter)

	index := 0
	for i, candidate := range order {
		if candidate == m.area {
			index = i
			break
		}
	}
	if forward {
		index = (index + 1) % len(order)
	} else {
		index = (index - 1 + len(order)) % len(order)
	}
	target := order[index]
	m.setArea(target)
	if target == areaFilter {
		return m.filterInput.Focus()
	}
	return nil
}

func (m *Model) handleHelpKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "?":
		m.showHelp = false
	}
	return nil
}
func (m *Model) handleBodyKey(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "q":
		return m.quit()
	case "?":
		m.showHelp = true
		return nil
	case "tab":
		return m.cycleArea(true)
	case "shift+tab":
		return m.cycleArea(false)
	case "f":
		m.setArea(areaFilter)
		return m.filterInput.Focus()
	case "/":
		m.setArea(areaQueueFilter)
		return m.queueFilterInput.Focus()
	}

	switch m.area {
	case areaMuxed:
		switch key {
		case "up", "k":
			if m.muxedCursor > 0 {
				m.muxedCursor--
			} else if m.showsTop() {
				m.setArea(areaFormats)
			}
			return nil
		case "down", "j":
			m.moveMuxedCursor(1)
			return nil
		case "pgup":
			m.moveMuxedCursor(-8)
			return nil
		case "pgdown":
			m.moveMuxedCursor(8)
			return nil
		case "home", "g":
			m.muxedCursor = 0
			return nil
		case "end", "G":
			if len(m.muxed) > 0 {
				m.muxedCursor = len(m.muxed) - 1
			}
			return nil
		case "left", "esc":
			if m.showsTop() {
				m.setArea(areaFormats)
			} else {
				m.setArea(areaQueue)
			}
			return nil
		case "enter":
			m.pickMuxedAtCursor()
			return nil
		}

	case areaFormats:
		switch key {
		case "up", "k":
			if m.stage == stageSubtitle {
				if m.subtitleCursor > 0 {
					m.subtitleCursor--
				}
			} else if m.fmtCursor > 0 {
				m.fmtCursor--
			}
			return nil
		case "down", "j":
			if m.stage == stageSubtitle {
				if m.subtitleCursor < len(m.visibleSubs) {
					m.subtitleCursor++
				}
				return nil
			}
			if m.fmtCursor >= len(m.visible)-1 && len(m.muxed) > 0 {
				m.setArea(areaMuxed)
				m.muxedCursor = 0
				return nil
			}
			m.moveFormatCursor(1)
			return nil
		case "pgup":
			if m.stage == stageSubtitle {
				m.subtitleCursor = max(0, m.subtitleCursor-8)
			} else {
				m.moveFormatCursor(-8)
			}
			return nil
		case "pgdown":
			if m.stage == stageSubtitle {
				m.subtitleCursor = min(len(m.visibleSubs), m.subtitleCursor+8)
			} else {
				m.moveFormatCursor(8)
			}
			return nil
		case "home", "g":
			if m.stage == stageSubtitle {
				m.subtitleCursor = 0
			} else {
				m.fmtCursor = 0
			}
			return nil
		case "end", "G":
			if m.stage == stageSubtitle {
				m.subtitleCursor = len(m.visibleSubs)
			} else if len(m.visible) > 0 {
				m.fmtCursor = len(m.visible) - 1
			}
			return nil
		case "left", "esc":
			switch {
			case m.stage == stageSubtitle:
				m.stage = stageAudio
				m.refreshVisible()
			case m.stage == stageAudio:
				m.backToVideos()
			case len(m.visible) == 0 && len(m.muxed) > 0:
				m.setArea(areaMuxed)
			default:
				m.setArea(areaQueue)
			}
			return nil
		case "enter":
			m.pickAtCursor()
			return nil
		}

	default:
		switch key {
		case "up", "k":
			m.moveFocus(-1)
		case "down", "j":
			m.moveFocus(1)
		case "pgup":
			m.moveFocus(-6)
		case "pgdown":
			m.moveFocus(6)
		case "shift+up":
			m.moveQueueRow(-1)
		case "shift+down":
			m.moveQueueRow(1)
		case "home", "g":
			if len(m.queueView) > 0 {
				m.focus = m.queueView[0]
			}
			m.refreshDerived()
		case "end", "G":
			if len(m.queueView) > 0 {
				m.focus = m.queueView[len(m.queueView)-1]
			}
			m.refreshDerived()
		case "right":
			m.setArea(areaFormats)
		case "enter":
			if job := m.focusedJob(); job != nil && job.Status == format.Done {
				m.openJobFolder()
			} else {
				m.setArea(areaFormats)
			}
		}
	}

	switch key {
	case "e":
		return m.startEdit()
	case "y":
		m.copyJobPath()
	case "d":
		return m.download()
	case "s":
		return m.startAll()
	case " ":
		return m.pauseOrResumeJob()
	case "x":
		return m.cancelJob()
	case "delete", "backspace":
		if job := m.focusedJob(); job != nil {
			m.openConfirmDelete(job.UID, job.Label(50))
		}
	case "c":
		m.compatOnly = !m.compatOnly
		m.refreshVisible()
		if m.compatOnly {
			m.notify(fmt.Sprintf("Mostrando solo formatos compatibles con %s.", m.containerLabel()))
		} else {
			m.notify("Mostrando todos los formatos.")
		}
	case "r":
		if job := m.focusedJob(); job != nil {
			job.VideoID, job.AudioID = m.defaultSelection(job.Formats)
			m.markDirty()
			m.backToVideos()
		}
	case "l":
		m.toggleLog()
	case "o":
		m.cycleContainer()
	case "h":
		m.hideHLS = !m.hideHLS
		m.refreshVisible()
	case "p":
		m.onlySize = !m.onlySize
		m.refreshVisible()
	case "t":
		m.cycleTheme(1)
	}
	return nil
}

func (m *Model) moveFormatCursor(delta int) {
	if len(m.visible) == 0 {
		m.fmtCursor = 0
		return
	}
	m.fmtCursor = clamp(m.fmtCursor+delta, 0, len(m.visible)-1)
}

func (m *Model) moveMuxedCursor(delta int) {
	if len(m.muxed) == 0 {
		m.muxedCursor = 0
		return
	}
	m.muxedCursor = clamp(m.muxedCursor+delta, 0, len(m.muxed)-1)
}

// moveQueueRow swaps the focused row with its neighbor in display order, so
// Shift+↑/↓ raises or lowers its download priority. The queue filter decides
// which rows are neighbors, and focus follows the moved row.
func (m *Model) moveQueueRow(delta int) {
	position := -1
	for index, jobIndex := range m.queueView {
		if jobIndex == m.focus {
			position = index
			break
		}
	}
	if position < 0 {
		return
	}
	target := position + delta
	if target < 0 || target >= len(m.queueView) {
		return
	}
	from, to := m.queueView[position], m.queueView[target]
	if from < 0 || from >= len(m.jobs) || to < 0 || to >= len(m.jobs) {
		return
	}
	m.jobs[from], m.jobs[to] = m.jobs[to], m.jobs[from]
	m.focus = to
	m.fmtCursor = 0
	m.markDirty()
	m.refreshDerived()
}

func (m *Model) moveFocus(delta int) {
	if len(m.jobs) == 0 {
		return
	}
	if len(m.queueView) == 0 {
		return
	}
	position := 0
	for index, jobIndex := range m.queueView {
		if jobIndex == m.focus {
			position = index
			break
		}
	}
	position = clamp(position+delta, 0, len(m.queueView)-1)
	m.focus = m.queueView[position]
	m.fmtCursor = 0
	m.refreshDerived()
}

func (m *Model) cycleContainer() {
	m.contIdx = (m.contIdx + 1) % len(containerOptions)
	m.refreshVisible()
}

// ---------------------------------------------------------------------------
// job operations
// ---------------------------------------------------------------------------

func (m *Model) addURL(url string) []tea.Cmd {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil
	}
	if m.hasURL(url) {
		m.notify("Esa URL ya está en la cola.")
		return nil
	}
	// A new URL is the user's next action: never leave it hidden behind a
	// filter they typed earlier.
	if strings.TrimSpace(m.queueFilterInput.Value()) != "" {
		m.queueFilterInput.SetValue("")
	}
	job := format.NewJob(m.nextUID(), url)
	m.jobs = append(m.jobs, *job)
	m.focus = len(m.jobs) - 1
	m.fmtCursor = 0
	m.pending[job.UID] = true
	m.markDirty()
	m.writeLog("dim", "$ yt-dlp -J --flat-playlist "+url)
	m.refreshDerived()
	return []tea.Cmd{m.analyzeCmd(job.UID, url)}
}

func (m *Model) hasURL(url string) bool {
	for _, job := range m.jobs {
		if job.URL == url {
			return true
		}
	}
	return false
}

func (m *Model) indexOf(uid int) int {
	for index, job := range m.jobs {
		if job.UID == uid {
			return index
		}
	}
	return -1
}

func (m *Model) jobByUID(uid int) *format.Job {
	if index := m.indexOf(uid); index >= 0 {
		return &m.jobs[index]
	}
	return nil
}

func (m *Model) focusedJob() *format.Job {
	if len(m.jobs) == 0 || m.focus < 0 || m.focus >= len(m.jobs) {
		return nil
	}
	if strings.TrimSpace(m.queueFilterInput.Value()) != "" && !containsInt(m.queueView, m.focus) {
		return nil
	}
	return &m.jobs[m.focus]
}

func (m *Model) startEdit() tea.Cmd {
	job := m.focusedJob()
	if job == nil {
		return nil
	}
	if !job.Analyzed() {
		m.notify("Analizando… presioná e de nuevo para editar esta fila.")
		if !m.pending[job.UID] {
			m.pending[job.UID] = true
			return m.analyzeCmd(job.UID, job.URL)
		}
		return nil
	}
	m.editor = newEditor(*job, m.mergeFormat, m.subtitlesEnabled, m.subtitleLangs)
	return nil
}

func (m *Model) availableSubtitleTracks(job *format.Job) []format.SubtitleTrack {
	if job == nil {
		return nil
	}
	return format.FilterSubtitleTracks(job.Subtitles, m.subtitleLangs)
}

func (m *Model) openSubtitlePicker(uid int) {
	job := m.jobByUID(uid)
	if job == nil || !job.Analyzed() || !m.subtitlesEnabled {
		return
	}
	if len(m.availableSubtitleTracks(job)) == 0 {
		if strings.TrimSpace(m.subtitleLangs) != "" && len(job.Subtitles) > 0 {
			m.writeLog("warn", "No hay subtítulos disponibles en los idiomas configurados.")
			m.notifyWarn("No hay subtítulos disponibles en los idiomas configurados.")
		} else {
			m.writeLog("warn", "Este video no tiene subtítulos disponibles.")
			m.notifyWarn("Este video no tiene subtítulos disponibles.")
		}
		return
	}
	m.editor = newEditor(*job, m.mergeFormat, m.subtitlesEnabled, m.subtitleLangs)
	m.editor.side = editorSideSubtitle
}

func (m *Model) download() tea.Cmd {
	job := m.focusedJob()
	if job == nil {
		m.writeLog("warn", "Nada seleccionado.")
		m.notifyWarn("Nada seleccionado.")
		return nil
	}
	if job.Status == format.Downloading {
		m.writeLog("warn", "Ya se está descargando.")
		m.notifyWarn("Ya se está descargando.")

		return nil
	}
	m.ensureSelection(job)
	if m.needsFFmpeg(job) {
		m.blockOnMissingFFmpeg()
		return nil
	}
	if m.manager.Submit(*job) > 0 {
		m.showLog = true
		m.writeLog("dim", "encolado "+job.Label(50))
	}
	return nil
}

func (m *Model) startAll() tea.Cmd {
	var pending []format.Job
	blocked := 0
	for _, job := range m.jobs {
		switch job.Status {
		case format.Loaded, format.Error, format.Cancelled, format.Paused:
			m.ensureSelection(&job)
			if m.needsFFmpeg(&job) {
				blocked++
				continue
			}
			pending = append(pending, job)
		}
	}
	if len(pending) == 0 {
		if blocked > 0 {
			m.blockOnMissingFFmpeg()
			return nil
		}
		m.notify("Nada pendiente.")
		return nil
	}
	if blocked > 0 {
		m.writeLog("warn", fmt.Sprintf("%d fila(s) WebM/MKV se omitieron: necesitan ffmpeg (Ajustes → Complementos).", blocked))
	}
	added := m.manager.Submit(pending...)
	m.showLog = true
	m.writeLog("dim", fmt.Sprintf("encolados %d trabajo(s), concurrencia %d", added, m.maxConcurrent))
	return nil
}

// ensureSelection materializes the default video+audio choice for a row that
// has formats but no explicit pick, so the download path is deterministic.
func (m *Model) ensureSelection(job *format.Job) {
	if job.Analyzed() && job.VideoID == "" && job.AudioID == "" {
		job.VideoID, job.AudioID = m.defaultSelection(job.Formats)
	}
}

// defaultSelection picks the usual best pair, but when ffmpeg is missing or the
// pure-Go muxer is forced it stays inside the MP4/AAC pairs that muxer can join,
// so the row does not default to an AV1+Opus pair it cannot merge.
func (m *Model) defaultSelection(formats []format.Fmt) (string, string) {
	if m.ffmpeg == "" || m.nativeMerge {
		return format.DefaultMP4Selection(formats)
	}
	return format.DefaultSelection(formats, "")
}

// needsFFmpeg reports whether this row needs ffmpeg to merge its separate
// streams into the configured container while no ffmpeg is available. A muxed
// or single stream, or a pair the pure-Go muxer handles, does not need it.
func (m *Model) needsFFmpeg(job *format.Job) bool {
	if m.ffmpeg != "" {
		return false
	}
	return job.HasSeparateStreams() && !job.NativeMP4Merge(m.mergeFormat)
}

// missingFFmpegHint tells the user how to unblock a pair that needs ffmpeg,
// pointing at the Complementos row and, when the container allows it, MP4.
func (m *Model) missingFFmpegHint(container string) string {
	if family := format.ContainerFamily(container); family != "" && family != "mp4" {
		return "tu contenedor es " + family + ": hace falta ffmpeg para mergear. " +
			"Andá a Ajustes → Complementos y descargalo."
	}
	return "este par no se puede mergear sin ffmpeg: andá a Ajustes → Complementos " +
		"y descargalo, o elegí un formato MP4."
}

// blockOnMissingFFmpeg reports why a download did not start, in the log and the
// notice, so the user can act instead of seeing a silent failure.
func (m *Model) blockOnMissingFFmpeg() {
	hint := m.missingFFmpegHint(m.mergeFormat)
	m.writeLog("warn", "ffmpeg: "+hint)
	m.notifyWarn(hint)
}

func (m *Model) cancelJob() tea.Cmd {
	job := m.focusedJob()
	if job == nil || (job.Status != format.Downloading && job.Status != format.Paused) {
		m.writeLog("warn", "Nada para cancelar.")
		m.notifyWarn("Nada para cancelar.")
		return nil
	}
	job.Status = format.Cancelled
	job.Speed = ""
	job.ETA = ""
	m.manager.Cancel(job.UID)
	m.clearBatchIfIdle()
	m.markDirty()
	m.refreshDerived()
	return nil
}

func (m *Model) pauseOrResumeJob() tea.Cmd {
	job := m.focusedJob()
	if job == nil {
		m.notify("Nada seleccionado.")
		return nil
	}
	switch job.Status {
	case format.Downloading:
		if m.manager.Pause(job.UID) {
			job.Status = format.Paused
			job.Speed = ""
			job.ETA = ""
			m.markDirty()
			m.refreshDerived()
		}
		return nil
	case format.Paused:
		m.ensureSelection(job)
		if m.needsFFmpeg(job) {
			m.blockOnMissingFFmpeg()
			return nil
		}
		if m.manager.Submit(*job) > 0 {
			m.showLog = true
			m.writeLog("dim", "reanudado "+job.Label(50))
		}
		return nil
	default:
		m.notify("Nada para pausar.")
		return nil
	}
}

func (m *Model) deleteJobByUID(uid int) {
	index := -1
	for i, job := range m.jobs {
		if job.UID == uid {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	m.manager.Remove(uid)
	m.jobs = append(m.jobs[:index], m.jobs[index+1:]...)
	m.clearBatchIfIdle()
	m.focus = clampFocus(index, m.jobs)
	m.fmtCursor = 0
	m.markDirty()
	m.refreshDerived()
}

// pickAtCursor applies Enter on the top table: it picks the video and moves on
// to the audio streams, or picks the audio stream once a video is chosen.
func (m *Model) pickAtCursor() {
	if m.stage == stageSubtitle {
		m.pickSubtitleAtCursor()
		return
	}
	if m.fmtCursor < 0 || m.fmtCursor >= len(m.visible) {
		return
	}
	id := m.visible[m.fmtCursor].ID
	if m.stage == stageAudio {
		if !m.pickAudio(id) {
			m.notify("Esa fila no es un formato de solo audio.")
		}
		return
	}
	if !m.pickVideo(id) {
		m.notify("Esa fila no es un formato de video.")
	}
}

func (m *Model) pickSubtitleAtCursor() {
	job := m.focusedJob()
	if job == nil {
		return
	}
	// cursor 0 means "none" (no subtitle)
	if m.subtitleCursor <= 0 || m.subtitleCursor-1 >= len(m.visibleSubs) {
		job.SubtitleLang = ""
		m.markDirty()
		m.refreshDerived()
		m.notify("Subtítulo: ninguno.")
		return
	}
	track := m.visibleSubs[m.subtitleCursor-1]
	job.SubtitleLang = track.Lang
	m.markDirty()
	m.refreshDerived()
	m.notify("Subtítulo seleccionado: " + track.Lang)
}

// pickMuxedAtCursor applies Enter on the progressive table.
func (m *Model) pickMuxedAtCursor() {
	if m.muxedCursor < 0 || m.muxedCursor >= len(m.muxed) {
		return
	}
	m.pickMuxed(m.muxed[m.muxedCursor].ID)
}

func (m *Model) pickVideo(formatID string) bool {
	job := m.focusedJob()
	if job == nil || formatID == "" {
		return false
	}
	candidate := job.Find(formatID)
	if candidate == nil || candidate.Kind != format.Video {
		return false
	}
	job.VideoID = candidate.ID
	// Keep the audio choice when it can still be merged, otherwise fall back to
	// the best compatible track so the row is never silently left without audio.
	if audio := job.Audio(); audio == nil || !format.IsCompatible(*audio, m.mergeFormat) {
		job.AudioID = format.BestAudio(job.Formats, m.mergeFormat)
	}
	m.stage = stageAudio
	m.markDirty()
	m.refreshDerived()
	m.fmtCursor = indexOfFormat(m.visible, job.AudioID)
	return true
}

func (m *Model) pickAudio(formatID string) bool {
	job := m.focusedJob()
	if job == nil || formatID == "" {
		return false
	}
	candidate := job.Find(formatID)
	if candidate == nil || candidate.Kind != format.Audio {
		return false
	}
	job.AudioID = candidate.ID
	m.markDirty()
	m.refreshDerived()
	if m.subtitlesEnabled {
		m.stage = stageSubtitle
		m.subtitleCursor = 0
		m.refreshVisible()
		if len(job.Subtitles) == 0 {
			m.notify("Este video no tiene subtítulos disponibles.")
		} else if len(m.visibleSubs) == 0 {
			m.notify("No hay subtítulos disponibles en los idiomas configurados.")
		}
	}
	return true
}

func (m *Model) pickMuxed(formatID string) bool {
	job := m.focusedJob()
	if job == nil || formatID == "" {
		return false
	}
	candidate := job.Find(formatID)
	if candidate == nil || candidate.Kind != format.Muxed {
		return false
	}
	job.VideoID = candidate.ID
	job.AudioID = ""
	m.stage = stageVideo
	m.markDirty()
	m.refreshDerived()
	if m.subtitlesEnabled {
		m.stage = stageSubtitle
		m.subtitleCursor = 0
		m.refreshVisible()
		if len(job.Subtitles) == 0 {
			m.notify("Este video no tiene subtítulos disponibles.")
		} else if len(m.visibleSubs) == 0 {
			m.notify("No hay subtítulos disponibles en los idiomas configurados.")
		}
	}
	return true
}

// backToVideos returns the top table to the video list with the cursor on the
// stream the row already uses.
func (m *Model) backToVideos() {
	m.stage = stageVideo
	m.refreshDerived()
	m.fmtCursor = 0
	if job := m.focusedJob(); job != nil {
		m.fmtCursor = indexOfFormat(m.visible, job.VideoID)
	}
}

// indexOfFormat is the row of id in a format table, 0 when it is absent.
func indexOfFormat(rows []format.Fmt, id string) int {
	for index, candidate := range rows {
		if candidate.ID == id {
			return index
		}
	}
	return 0
}

// ---------------------------------------------------------------------------
// derived state
// ---------------------------------------------------------------------------

func (m *Model) refreshDerived() {
	m.queueView = m.queueMatches()
	m.focus = clampFocus(m.focus, m.jobs)
	if len(m.queueView) > 0 && !containsInt(m.queueView, m.focus) {
		m.focus = nearestQueueIndex(m.queueView, m.focus)
	}
	m.refreshVisible()
}

// queueMatches lists the job indexes the queue filter lets through, in queue
// order. An empty filter keeps every row.
func (m *Model) queueMatches() []int {
	indexes := make([]int, 0, len(m.jobs))
	query := strings.ToLower(strings.TrimSpace(m.queueFilterInput.Value()))
	for index, job := range m.jobs {
		if query == "" || jobMatchesQueueQuery(job, query) {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

func jobMatchesQueueQuery(job format.Job, query string) bool {
	fields := []string{job.Title, job.Uploader, job.URL, string(job.Status), job.Error}
	return strings.Contains(strings.ToLower(strings.Join(fields, "\n")), query)
}

func nearestQueueIndex(order []int, focus int) int {
	best := order[0]
	bestDistance := absInt(best - focus)
	for _, index := range order[1:] {
		distance := absInt(index - focus)
		if distance < bestDistance {
			best, bestDistance = index, distance
		}
	}
	return best
}

func containsInt(list []int, value int) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func (m *Model) currentFilters() format.Filters {
	filters := format.Filters{
		Text:         m.filterInput.Value(),
		OnlyWithSize: m.onlySize,
		HideHLS:      m.hideHLS,
	}
	if m.contIdx > 0 && m.contIdx < len(containerOptions) {
		filters.Container = containerOptions[m.contIdx]
	}
	return filters
}

// showsTop reports whether the video/audio table has anything to draw. The
// progressive table takes the whole area when the top one is empty.
func (m *Model) showsTop() bool {
	if m.stage == stageSubtitle {
		return true
	}
	return len(m.visible) > 0 || len(m.muxed) == 0
}

// refreshVisible rebuilds both explorer tables: the video list (or, once a video
// is chosen, the audio streams that can be merged with it) and the progressive
// formats shown underneath.
func (m *Model) refreshVisible() {
	job := m.focusedJob()
	if job == nil {
		m.visible, m.muxed, m.visibleSubs = nil, nil, nil
		m.fmtCursor, m.muxedCursor, m.subtitleCursor = 0, 0, 0
		m.stage, m.stageUID = stageVideo, 0
		return
	}
	// The explorer belongs to one row: changing rows starts again at the videos.
	if job.UID != m.stageUID {
		m.stage = stageVideo
		m.stageUID = job.UID
	}
	if m.stage == stageSubtitle && !m.subtitlesEnabled {
		m.stage = stageAudio
	}

	kept := format.ApplyFilters(job.Formats, m.currentFilters())
	if m.compatOnly {
		compatible := kept[:0]
		for _, candidate := range kept {
			if format.IsCompatible(candidate, m.mergeFormat) {
				compatible = append(compatible, candidate)
			}
		}
		kept = compatible
	}

	var videos, audios, muxed []format.Fmt
	for _, candidate := range kept {
		switch candidate.Kind {
		case format.Video:
			videos = append(videos, candidate)
		case format.Audio:
			audios = append(audios, candidate)
		case format.Muxed:
			muxed = append(muxed, candidate)
		}
	}
	m.muxed = muxed
	m.visibleSubs = nil
	if m.subtitlesEnabled && job.Analyzed() {
		m.visibleSubs = format.FilterSubtitleTracks(job.Subtitles, m.subtitleLangs)
	}
	if m.stage == stageSubtitle && m.subtitleCursor == 0 {
		for i, t := range m.visibleSubs {
			if t.Lang == job.SubtitleLang {
				m.subtitleCursor = i + 1
				break
			}
		}
	}
	if m.subtitleCursor > len(m.visibleSubs) {
		m.subtitleCursor = len(m.visibleSubs)
	}

	// A source without separate video streams has nothing to pick first, so it
	// drops straight to the audio list.
	if m.stage == stageVideo && len(videos) == 0 && len(audios) > 0 {
		m.stage = stageAudio
	}
	switch m.stage {
	case stageVideo:
		m.visible = containerVideos(videos, m.mergeFormat)
		if len(m.visible) == 0 {
			m.visible = videos // never a dead end: offer everything, flagged
		}
	case stageAudio:
		m.visible = mergeableAudio(audios, m.mergeFormat)
		if len(m.visible) == 0 {
			m.visible = audios // never a dead end: offer everything, flagged
		}
	case stageSubtitle:
		m.visible = nil
	}

	if m.fmtCursor >= len(m.visible) {
		m.fmtCursor = max(0, len(m.visible)-1)
	}
	if m.muxedCursor >= len(m.muxed) {
		m.muxedCursor = max(0, len(m.muxed)-1)
	}
	if m.subtitleCursor >= len(m.visibleSubs) {
		m.subtitleCursor = max(0, len(m.visibleSubs)-1)
	}
	if len(m.muxed) == 0 && m.area == areaMuxed {
		m.setArea(areaFormats)
	}
	if m.stage != stageSubtitle && len(m.visible) == 0 && len(m.muxed) > 0 && m.area == areaFormats {
		m.setArea(areaMuxed)
	}
}

// containerVideos keeps the video streams that already carry the merge
// container's extension, so the table only offers files that need no re-mux.
// Containers that take anything (mkv) or an unknown format skip the filter.
func containerVideos(videos []format.Fmt, mergeFormat string) []format.Fmt {
	want := ""
	switch format.ContainerFamily(mergeFormat) {
	case "":
		want = "" // the user's yt-dlp default: do not guess
	case "mkv":
		want = ""
	case "webm":
		want = "webm"
	default:
		want = "mp4"
	}
	if want == "" {
		return videos
	}
	kept := make([]format.Fmt, 0, len(videos))
	for _, candidate := range videos {
		if candidate.Ext == want {
			kept = append(kept, candidate)
		}
	}
	return kept
}

// mergeableAudio keeps the audio streams the chosen video can be merged with,
// so the second step only offers tracks that will not need a re-encode.
func mergeableAudio(audios []format.Fmt, mergeFormat string) []format.Fmt {
	kept := make([]format.Fmt, 0, len(audios))
	for _, candidate := range audios {
		if format.IsCompatible(candidate, mergeFormat) {
			kept = append(kept, candidate)
		}
	}
	return kept
}

func (m *Model) containerLabel() string {
	if m.mergeFormat == "" {
		return "compatible"
	}
	return m.mergeFormat
}

// logFits reports whether the terminal has room for the vertical log panel.
func (m *Model) logFits() bool {
	return m.width >= minLogWidth && m.height >= minLogHeight
}

// toggleLog opens or closes the log. On a terminal too small for the panel the
// log stays hidden instead of squeezing the tables.
func (m *Model) toggleLog() {
	if m.showLog {
		m.showLog = false
		return
	}
	if !m.logFits() {
		return
	}
	m.showLog = true
}

func (m *Model) writeLog(level, text string) {
	m.logLines = append(m.logLines, logEntry{text: text, level: level})
	if len(m.logLines) > 200 {
		m.logLines = m.logLines[len(m.logLines)-200:]
	}
}

type noticeKind int

const (
	noticeWarn noticeKind = iota
	noticeError
)

func (m *Model) notify(text string) {
	m.setNotice(noticeWarn, text)
}

func (m *Model) notifyWarn(text string) {
	m.setNotice(noticeWarn, text)
}

func (m *Model) notifyError(text string) {
	m.setNotice(noticeError, text)
}

func (m *Model) notifyErrorLog(logLevel, text string) {
	m.writeLog(logLevel, text)
	m.setNotice(noticeError, text)
}

func (m *Model) notifyWarnLog(logLevel, text string) {
	m.writeLog(logLevel, text)
	m.setNotice(noticeWarn, text)
}

func (m *Model) setNotice(kind noticeKind, text string) {
	m.notice = text
	m.noticeKind = kind
	m.noticeAt = time.Now()
}

func (m *Model) noticeText() string {
	if m.notice == "" {
		return ""
	}
	prefix := "aviso:"
	if m.noticeKind == noticeError {
		prefix = "error:"
	}
	return prefix + " " + m.notice
}

// NoticeCmd clears the footer notice after a delay.
func (m *Model) NoticeCmd() tea.Cmd {
	at := m.noticeAt
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return noticeExpired{at: at} })
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func clampFocus(focus int, jobs []format.Job) int {
	if len(jobs) == 0 {
		return 0
	}
	return clamp(focus, 0, len(jobs)-1)
}

func clamp(value, low, high int) int {
	return max(low, min(high, value))
}

func truncate(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if ansi.StringWidth(text) <= limit {
		return text
	}
	return ansi.Truncate(text, limit, "…")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(lines[len(lines)-1])
}

func max(left, right int) int {
	if left > right {
		return left
	}
	return right
}

func min(left, right int) int {
	if left < right {
		return left
	}
	return right
}
