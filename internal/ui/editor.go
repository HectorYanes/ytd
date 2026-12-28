package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"ytd/internal/format"
)

// editor is the modal that picks the video and audio streams for one row.
type editor struct {
	job           format.Job
	merge         string
	video         []format.Fmt
	audio         []format.Fmt           // index 0 is "— none —"
	subs          []format.SubtitleTrack // index 0 is "— none —"
	videoSel      int
	audioSel      int
	subtitleSel   int
	showBad       bool
	side          int // 0 video, 1 audio, 2 subtitles
	subtitlesOn   bool
	subtitleLangs string
}

const (
	editorSideVideo = iota
	editorSideAudio
	editorSideSubtitle
)

func newEditor(job format.Job, merge string, subtitlesOn bool, subtitleLangs string) *editor {
	ed := &editor{job: job, merge: merge, subtitlesOn: subtitlesOn, subtitleLangs: subtitleLangs}
	ed.rebuild()

	ed.videoSel = 0
	for index, candidate := range ed.video {
		if candidate.ID == job.VideoID {
			ed.videoSel = index
			break
		}
	}
	ed.audioSel = 0
	for index := 1; index < len(ed.audio); index++ {
		if ed.audio[index].ID == job.AudioID {
			ed.audioSel = index
			break
		}
	}
	ed.subtitleSel = 0
	for index := 1; index < len(ed.subs); index++ {
		if ed.subs[index].Lang == job.SubtitleLang {
			ed.subtitleSel = index
			break
		}
	}
	return ed
}

func (ed *editor) rebuild() {
	ed.video = ed.video[:0]
	ed.audio = []format.Fmt{{ID: ""}}
	ed.subs = []format.SubtitleTrack{{Lang: "", Name: "— ninguno —"}}
	for _, candidate := range ed.job.Formats {
		if !candidate.Available {
			continue
		}
		compatible := ed.showBad || format.IsCompatible(candidate, ed.merge)
		switch candidate.Kind {
		case format.Video, format.Muxed:
			if compatible {
				ed.video = append(ed.video, candidate)
			}
		case format.Audio:
			if compatible {
				ed.audio = append(ed.audio, candidate)
			}
		}
	}
	if ed.subtitlesOn {
		for _, track := range format.FilterSubtitleTracks(ed.job.Subtitles, ed.subtitleLangs) {
			ed.subs = append(ed.subs, track)
		}
	}
	if ed.videoSel >= len(ed.video) {
		ed.videoSel = max(0, len(ed.video)-1)
	}
	if ed.audioSel >= len(ed.audio) {
		ed.audioSel = max(0, len(ed.audio)-1)
	}
	if ed.subtitleSel >= len(ed.subs) {
		ed.subtitleSel = max(0, len(ed.subs)-1)
	}
	if !ed.subtitlesOn && ed.side == editorSideSubtitle {
		ed.side = editorSideAudio
	}
}

func (ed *editor) selectedVideo() *format.Fmt {
	if ed.videoSel >= 0 && ed.videoSel < len(ed.video) {
		return &ed.video[ed.videoSel]
	}
	return nil
}

func (ed *editor) selectedAudio() *format.Fmt {
	if ed.audioSel > 0 && ed.audioSel < len(ed.audio) {
		return &ed.audio[ed.audioSel]
	}
	return nil
}

func (ed *editor) selectedSubtitle() string {
	if ed.subtitleSel > 0 && ed.subtitleSel < len(ed.subs) {
		return ed.subs[ed.subtitleSel].Lang
	}
	return ""
}

func (ed *editor) label(candidate format.Fmt) string {
	codec := firstNonEmpty(candidate.VCodecName(), candidate.ACodecName(), "?")
	label := fmt.Sprintf("%s · %s · %s · %s",
		candidate.Resolution(), codec, format.HumanBitrate(candidate.TBR), format.HumanSize(candidate.Size))
	if note := format.CompatibilityNote(candidate, ed.merge); note != "" {
		label += "  ⚠ " + note
	}
	return label
}

func (m *Model) handleEditorKey(msg tea.KeyMsg) tea.Cmd {
	ed := m.editor
	switch msg.String() {
	case "esc":
		m.editor = nil
	case "enter":
		if m.editorWouldResetDownload() {
			m.openConfirmApplyEditor(ed.job.UID, ed.job.Label(60))
			return nil
		}
		m.applyEditor()
		m.editor = nil
	case "tab":
		ed.side = (ed.side + 1) % ed.sideCount()
		m.warnIfSubtitleSideEmpty(ed)
	case "shift+tab":
		ed.side = (ed.side + ed.sideCount() - 1) % ed.sideCount()
		m.warnIfSubtitleSideEmpty(ed)
	case "i", " ":
		ed.showBad = !ed.showBad
		ed.rebuild()
	case "up", "k":
		ed.move(-1)
	case "down", "j":
		ed.move(1)
	}
	return nil
}

func (m *Model) warnIfSubtitleSideEmpty(ed *editor) {
	if ed == nil || ed.side != editorSideSubtitle || !ed.subtitlesOn {
		return
	}
	if len(ed.subs) <= 1 {
		if strings.TrimSpace(m.subtitleLangs) != "" && len(ed.job.Subtitles) > 0 {
			m.writeLog("warn", "No hay subtítulos disponibles en los idiomas configurados.")
			m.notifyWarn("No hay subtítulos disponibles en los idiomas configurados.")
		} else {
			m.writeLog("warn", "Este video no tiene subtítulos disponibles.")
			m.notifyWarn("Este video no tiene subtítulos disponibles.")
		}
	}
}

func (ed *editor) sideCount() int {
	if ed.subtitlesOn {
		return 3
	}
	return 2
}

func (ed *editor) move(delta int) {
	switch ed.side {
	case editorSideAudio:
		ed.audioSel = clamp(ed.audioSel+delta, 0, len(ed.audio)-1)
	case editorSideSubtitle:
		ed.subtitleSel = clamp(ed.subtitleSel+delta, 0, len(ed.subs)-1)
	default:
		ed.videoSel = clamp(ed.videoSel+delta, 0, len(ed.video)-1)
	}
}

func (m *Model) editorWouldResetDownload() bool {
	ed := m.editor
	if ed == nil {
		return false
	}
	job := m.jobByUID(ed.job.UID)
	if job == nil {
		return false
	}
	nextVideoID := ""
	if candidate := ed.selectedVideo(); candidate != nil {
		nextVideoID = candidate.ID
	}
	nextAudioID := ""
	if candidate := ed.selectedAudio(); candidate != nil {
		nextAudioID = candidate.ID
	}
	if video := job.Find(nextVideoID); video != nil && video.Kind == format.Muxed {
		nextAudioID = ""
	}
	nextSubtitle := job.SubtitleLang
	if ed.subtitlesOn {
		nextSubtitle = ed.selectedSubtitle()
	}
	if nextVideoID == job.VideoID && nextAudioID == job.AudioID && nextSubtitle == job.SubtitleLang {
		return false
	}
	switch job.Status {
	case format.Done, format.Downloading, format.Paused, format.Error, format.Cancelled:
		return true
	default:
		return false
	}
}

func (m *Model) applyEditor() {
	ed := m.editor
	job := m.jobByUID(ed.job.UID)
	if job == nil {
		return
	}
	nextVideoID := ""
	if candidate := ed.selectedVideo(); candidate != nil {
		nextVideoID = candidate.ID
	}
	nextAudioID := ""
	if candidate := ed.selectedAudio(); candidate != nil {
		nextAudioID = candidate.ID
	}
	if video := job.Find(nextVideoID); video != nil && video.Kind == format.Muxed {
		nextAudioID = ""
	}
	nextSubtitle := job.SubtitleLang
	if ed.subtitlesOn {
		nextSubtitle = ed.selectedSubtitle()
	}
	if nextVideoID == job.VideoID && nextAudioID == job.AudioID && nextSubtitle == job.SubtitleLang {
		m.refreshDerived()
		return
	}

	hadDownload := job.Status == format.Done || job.Status == format.Downloading || job.Status == format.Paused || job.Status == format.Error || job.Status == format.Cancelled
	wasPaused := job.Status == format.Paused
	job.VideoID = nextVideoID
	job.AudioID = nextAudioID
	job.SubtitleLang = nextSubtitle
	if hadDownload {
		job.Status = format.Loaded
		job.Percent = 0
		job.Speed = ""
		job.ETA = ""
		job.Size = ""
		job.Error = ""
		job.Path = ""
		job.PartCurrent = 0
		job.PartTotal = 0
		m.markDirty()
		m.refreshDerived()
		if m.needsFFmpeg(job) {
			m.manager.Remove(job.UID)
			m.blockOnMissingFFmpeg()
			return
		}
		if wasPaused {
			// The row was paused on purpose: the new selection makes the partial
			// useless, so drop it and wait for an explicit download instead of
			// resuming behind the user's back.
			m.manager.Remove(job.UID)
			m.writeLog("dim", "la selección cambió en una fila pausada; presioná d para descargar "+job.Label(50))
			return
		}
		m.manager.Replace(*job)
		m.showLog = true
		m.writeLog("dim", "encolado "+job.Label(50))
		return
	}
	m.markDirty()
	m.refreshDerived()
}

func (m *Model) editorView() string {
	ed := m.editor
	width := min(m.width-6, 76)
	lines := []string{
		titleStyle.Render(truncate(ed.job.Label(60), width)),
		dimStyle.Render("contenedor: " + firstNonEmpty(ed.merge, "predeterminado de yt-dlp")),
		"",
	}
	side := func(name string, options []format.Fmt, cursor int, active bool) []string {
		header := name
		if active {
			header = accentStyle.Render(name)
		}
		out := []string{header}
		limit := 8
		start := 0
		if cursor > limit-3 {
			start = cursor - limit + 3
		}
		for index := start; index < len(options) && index < start+limit; index++ {
			line := "  " + truncate(ed.label(options[index]), width-4)
			if index == cursor {
				line = selectedStyle.Render("› " + truncate(ed.label(options[index]), width-4))
			}
			out = append(out, line)
		}
		if len(options) == 0 {
			out = append(out, dimStyle.Render("  (ninguno)"))
		}
		return out
	}
	subSide := func(name string, options []format.SubtitleTrack, cursor int, active bool) []string {
		header := name
		if active {
			header = accentStyle.Render(name)
		}
		out := []string{header}
		limit := 6
		start := 0
		if cursor > limit-3 {
			start = cursor - limit + 3
		}
		for index := start; index < len(options) && index < start+limit; index++ {
			label := options[index].Name
			if options[index].Lang != "" {
				label = options[index].Lang + " · " + options[index].Name
			}
			line := "  " + truncate(label, width-4)
			if index == cursor {
				line = selectedStyle.Render("› " + truncate(label, width-4))
			}
			out = append(out, line)
		}
		if len(options) == 0 {
			out = append(out, dimStyle.Render("  (ninguno)"))
		}
		return out
	}
	lines = append(lines, side("video", ed.video, ed.videoSel, ed.side == editorSideVideo)...)
	lines = append(lines, "")
	lines = append(lines, side("audio", ed.audio, ed.audioSel, ed.side == editorSideAudio)...)
	if ed.subtitlesOn {
		lines = append(lines, "")
		lines = append(lines, subSide("subtítulos", ed.subs, ed.subtitleSel, ed.side == editorSideSubtitle)...)
	}

	note := dimStyle.Render("compatible con el contenedor de mezcla")
	for _, candidate := range []*format.Fmt{ed.selectedVideo(), ed.selectedAudio()} {
		if candidate == nil {
			continue
		}
		if problem := format.CompatibilityNote(*candidate, ed.merge); problem != "" {
			note = warnStyle.Render("⚠ " + problem + " — ffmpeg va a recodificar")
		}
	}
	if m.ffmpeg == "" && format.SelectionNeedsFFmpeg(ed.selectedVideo(), ed.selectedAudio(), ed.merge) {
		note = warnStyle.Render("⚠ " + m.missingFFmpegHint(ed.merge))
	}
	lines = append(lines, "", note)
	if video := ed.selectedVideo(); video != nil && video.Kind == format.Muxed {
		lines = append(lines, dimStyle.Render("stream muxed — el audio viene dentro del archivo de video"))
	}
	if ed.subtitlesOn {
		mode := "descargar aparte (.srt)"
		if m.subtitleMode == "embed" {
			mode = "embeber con ffmpeg"
		}
		lines = append(lines, dimStyle.Render("subtítulo: "+mode))
	}
	showBad := "no"
	if ed.showBad {
		showBad = "sí"
	}
	lines = append(lines, dimStyle.Render(fmt.Sprintf(
		"mostrar incompatibles: %s  (i) · tab cambiar · ↑↓ mover · Enter aplicar · Esc cancelar", showBad)))

	box := lipglossBox(strings.Join(lines, "\n"), width)
	return placeCenter(box, m.width, m.height)
}
