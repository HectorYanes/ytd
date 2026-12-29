package ui

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"ytd/internal/format"
	"ytd/internal/store"
	"ytd/internal/ytdlp"
)

func sizeOf(value int64) *int64 { return &value }

func fixtureFormats() []format.Fmt {
	return []format.Fmt{
		{ID: "137", Ext: "mp4", Kind: format.Video, VCodec: "avc1.640028", Height: 1080, Width: 1920, FPS: 30, TBR: 4400, Size: sizeOf(120), Available: true},
		{ID: "399", Ext: "mp4", Kind: format.Video, VCodec: "av01.0.08M.08", Height: 1080, Width: 1920, FPS: 60, TBR: 3000, Available: true},
		{ID: "247", Ext: "webm", Kind: format.Video, VCodec: "vp9", Height: 720, Width: 1280, FPS: 30, TBR: 1800, Available: true},
		{ID: "140", Ext: "m4a", Kind: format.Audio, ACodec: "mp4a.40.2", ABR: 128, TBR: 128, Size: sizeOf(4), Available: true},
		{ID: "251", Ext: "webm", Kind: format.Audio, ACodec: "opus", ABR: 160, TBR: 160, Available: true},
		{ID: "18", Ext: "mp4", Kind: format.Muxed, VCodec: "avc1.42001E", ACodec: "mp4a.40.2", Height: 360, Width: 640, TBR: 700, Available: true},
		{ID: "sb0", Ext: "mhtml", Kind: format.Image, Note: "storyboard", Available: false},
	}
}

func fixtureResult(title string) ytdlp.AnalyzeResult {
	return ytdlp.AnalyzeResult{
		Info:    format.Info{Type: "video", ID: "abc", Title: title, Uploader: "someone", Duration: 60},
		Formats: fixtureFormats(),
	}
}

func stubAnalyze(result ytdlp.AnalyzeResult, err error) AnalyzeFunc {
	return func(ctx context.Context, url string, flat bool) (ytdlp.AnalyzeResult, error) {
		return result, err
	}
}

func newModel(t *testing.T, options Options) *Model {
	t.Helper()
	if options.MergeFormat == "" {
		options.MergeFormat = "mp4"
	}
	if options.Analyze == nil {
		options.Analyze = stubAnalyze(fixtureResult("A video"), nil)
	}
	if options.StatePath == "" {
		options.StatePath = filepath.Join(t.TempDir(), "queue.json")
	}
	if options.SettingsPath == "" {
		options.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	}
	model := New(options)
	model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return model
}

func keyMsg(name string) tea.KeyMsg {
	switch name {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "shift+up":
		return tea.KeyMsg{Type: tea.KeyShiftUp}
	case "shift+down":
		return tea.KeyMsg{Type: tea.KeyShiftDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "delete":
		return tea.KeyMsg{Type: tea.KeyDelete}
	case "pgdown":
		return tea.KeyMsg{Type: tea.KeyPgDown}
	case "pgup":
		return tea.KeyMsg{Type: tea.KeyPgUp}
	case "f1":
		return tea.KeyMsg{Type: tea.KeyF1}
	case "f2":
		return tea.KeyMsg{Type: tea.KeyF2}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
}

func press(model *Model, name string) {
	model.Update(keyMsg(name))
}

// focusQueue moves the keyboard from the URL bar to the queue, which is what
// the user does with Tab or the down arrow.
func focusQueue(model *Model) {
	if model.area != areaQueue {
		press(model, "tab")
	}
}

// analyzedRow adds one URL and delivers its analysis synchronously.
func analyzedRow(t *testing.T, model *Model, url string) {
	t.Helper()
	analyzedRowWith(t, model, url, fixtureResult("A video"))
}

// analyzedRowWith is analyzedRow with a custom analysis result.
func analyzedRowWith(t *testing.T, model *Model, url string, result ytdlp.AnalyzeResult) {
	t.Helper()
	model.addURL(url)
	uid := model.jobs[len(model.jobs)-1].UID
	model.Update(analyzeMsg{uid: uid, result: result})
	focusQueue(model)
}

func TestInitAnalyzesStartedURLs(t *testing.T) {
	model := newModel(t, Options{StartURLs: []string{"https://example.test/a"}})
	if len(model.jobs) != 1 {
		t.Fatalf("jobs = %d", len(model.jobs))
	}
	if model.jobs[0].Title != "" {
		t.Error("the row should stay unanalyzed until the command runs")
	}
	if model.Init() == nil {
		t.Fatal("Init returned no command")
	}
	// The batch also carries the manager pump, which blocks by design; run the
	// analysis commands the model queued instead of the whole batch.
	if len(model.initCmds) != 1 {
		t.Fatalf("queued analyses = %d, want 1", len(model.initCmds))
	}
	msg, ok := model.initCmds[0]().(analyzeMsg)
	if !ok {
		t.Fatalf("unexpected analysis message %#v", msg)
	}
	model.Update(msg)

	job := model.jobs[0]
	if job.Title != "A video" || len(job.Formats) != 7 {
		t.Errorf("row not filled: %+v", job)
	}
	if job.VideoID == "" || job.AudioID == "" {
		t.Errorf("default selection missing: %q/%q", job.VideoID, job.AudioID)
	}
}

func TestAddURLRejectsDuplicates(t *testing.T) {
	model := newModel(t, Options{})
	model.addURL("https://example.test/a")
	model.addURL("https://example.test/a")
	if len(model.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(model.jobs))
	}
	if !strings.Contains(model.notice, "ya está en la cola") {
		t.Errorf("notice = %q", model.notice)
	}
}

func TestAnalysisErrorMarksTheRow(t *testing.T) {
	model := newModel(t, Options{})
	model.addURL("https://example.test/a")
	model.Update(analyzeMsg{uid: 1, err: context.DeadlineExceeded})
	job := model.jobs[0]
	if job.Status != format.Error || !strings.Contains(job.Error, "deadline") {
		t.Errorf("row = %+v", job)
	}

	// The log renders the whole reason, so the UI must not cut it short.
	long := errors.New("yt-dlp failed: " + strings.Repeat("the reason keeps going ", 8) + "END")
	model.addURL("https://example.test/b")
	uid := model.jobs[len(model.jobs)-1].UID
	model.Update(analyzeMsg{uid: uid, err: long})
	stored := model.jobs[len(model.jobs)-1].Error
	if !strings.Contains(stored, "END") {
		t.Errorf("analysis error was truncated before the log: %q", stored)
	}
}

func TestFilterNarrowsTheExplorer(t *testing.T) {
	// mkv merges anything, so every stream reaches the filter.
	model := newModel(t, Options{MergeFormat: "mkv"})
	analyzedRow(t, model, "https://example.test/a")
	all := len(model.visible)
	model.filterInput.SetValue("1080")
	model.refreshVisible()
	if len(model.visible) >= all || len(model.visible) == 0 {
		t.Fatalf("filter had no effect: %d of %d", len(model.visible), all)
	}
	for _, candidate := range model.visible {
		if candidate.Height != 1080 {
			t.Errorf("row %s does not match the filter", candidate.ID)
		}
	}
	model.filterInput.SetValue("")
	model.refreshVisible()
	if len(model.visible) != all {
		t.Errorf("clearing the filter restored %d of %d rows", len(model.visible), all)
	}
}

func TestCompatToggleHidesIncompatibleStreams(t *testing.T) {
	// The container filter normally drops these rows already; the fallback path
	// (nothing matches the container) is where the toggle still has work to do.
	webmOnly := []format.Fmt{
		{ID: "247", Ext: "webm", Kind: format.Video, VCodec: "vp9", Height: 720, Available: true},
	}
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRowWith(t, model, "https://example.test/a", ytdlp.AnalyzeResult{
		Info:    format.Info{Type: "video", ID: "abc", Title: "A video"},
		Formats: webmOnly,
	})
	if len(model.visible) != 1 {
		t.Fatalf("the fallback should still offer the webm stream, got %v", ids(model.visible))
	}
	press(model, "c")
	if len(model.visible) != 0 {
		t.Errorf("compat mode kept an unmergeable stream: %v", ids(model.visible))
	}
	press(model, "c")
	if len(model.visible) != 1 {
		t.Error("toggling compat back should restore the row")
	}
}

func ids(formats []format.Fmt) []string {
	out := make([]string, len(formats))
	for index, candidate := range formats {
		out[index] = candidate.ID
	}
	return out
}

func sameIDs(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func TestExplorerShowsVideosAboveAndMuxedBelow(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right")

	if got := ids(model.visible); !sameIDs(got, []string{"137", "399"}) {
		t.Fatalf("top rows = %v, want the mp4 video streams", got)
	}
	if got := ids(model.muxed); !sameIDs(got, []string{"18"}) {
		t.Errorf("muxed rows = %v", got)
	}
	model.View()
	if model.hit.formats.rows == 0 || model.hit.muxed.rows == 0 {
		t.Fatalf("both tables must be laid out: videos=%d muxed=%d",
			model.hit.formats.rows, model.hit.muxed.rows)
	}
	if model.hit.muxed.rows > model.hit.formats.rows {
		t.Errorf("the muxed table takes %d rows, the video table only %d",
			model.hit.muxed.rows, model.hit.formats.rows)
	}

	view := model.View()
	if lineContaining(view, "╭─ videos") == "" && lineContaining(view, "╭─ › videos") == "" {
		t.Errorf("no video table:\n%s", view)
	}
	if lineContaining(view, "╭─ muxed") == "" {
		t.Errorf("no muxed table:\n%s", view)
	}
}

func TestMuxedTableIsCappedAtTwoRows(t *testing.T) {
	muxed := []format.Fmt{
		{ID: "18", Ext: "mp4", Kind: format.Muxed, VCodec: "avc1.42001E", ACodec: "mp4a.40.2", Height: 360, Width: 640, Available: true},
		{ID: "22", Ext: "mp4", Kind: format.Muxed, VCodec: "avc1.64001F", ACodec: "mp4a.40.2", Height: 720, Width: 1280, Available: true},
		{ID: "43", Ext: "webm", Kind: format.Muxed, VCodec: "vp8", ACodec: "vorbis", Height: 360, Width: 640, Available: true},
		{ID: "44", Ext: "webm", Kind: format.Muxed, VCodec: "vp8", ACodec: "vorbis", Height: 480, Width: 854, Available: true},
	}
	result := ytdlp.AnalyzeResult{
		Info:    format.Info{Type: "video", ID: "abc", Title: "A video", Duration: 60},
		Formats: append(fixtureFormats(), muxed...),
	}
	model := newModel(t, Options{})
	analyzedRowWith(t, model, "https://example.test/a", result)
	press(model, "right")

	model.View()
	if model.hit.muxed.rows > 2 {
		t.Errorf("muxed table takes %d rows, want at most 2", model.hit.muxed.rows)
	}
	if model.hit.muxed.rows != 2 {
		t.Errorf("muxed table = %d rows, want 2", model.hit.muxed.rows)
	}
	if model.hit.formats.rows < 5 {
		t.Errorf("video table got %d rows, want the remaining height", model.hit.formats.rows)
	}
}

func TestEnterPicksAVideoThenShowsTheCompatibleAudio(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right")

	model.fmtCursor = indexOfFormat(model.visible, "137")
	press(model, "enter")

	job := model.jobs[0]
	if job.VideoID != "137" {
		t.Fatalf("video = %q, want 137", job.VideoID)
	}
	if model.stage != stageAudio {
		t.Fatal("picking a video must move the explorer on to the audio streams")
	}
	// opus cannot be merged into mp4 without a re-encode, so only aac is offered.
	if got := ids(model.visible); !sameIDs(got, []string{"140"}) {
		t.Errorf("audio rows = %v, want the compatible aac stream", got)
	}
	if job.AudioID != "140" {
		t.Errorf("audio = %q, want the compatible default 140", job.AudioID)
	}
	if lineContaining(model.View(), "╭─ audio") == "" && lineContaining(model.View(), "╭─ › audio") == "" {
		t.Error("the top table is not titled audio")
	}
}

func TestEnterOnAnAudioRowReplacesTheAudioStream(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mkv"})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right")

	model.fmtCursor = indexOfFormat(model.visible, "399")
	press(model, "enter")
	if got := ids(model.visible); !sameIDs(got, []string{"140", "251"}) {
		t.Fatalf("audio rows = %v, want both streams for mkv", got)
	}
	model.fmtCursor = indexOfFormat(model.visible, "140")
	press(model, "enter")

	if model.jobs[0].AudioID != "140" || model.jobs[0].VideoID != "399" {
		t.Errorf("choice = %q/%q", model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
}

func TestEnterOnAMuxedRowClearsTheAudioChoice(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right")
	press(model, "tab")
	if model.area != areaMuxed {
		t.Fatalf("tab did not reach the muxed table, area = %v", model.area)
	}

	model.muxedCursor = indexOfFormat(model.muxed, "18")
	press(model, "enter")
	if model.jobs[0].VideoID != "18" || model.jobs[0].AudioID != "" {
		t.Errorf("choice = %q/%q, want the muxed stream alone",
			model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
}

func TestEscapeFromAudioGoesBackToVideos(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mkv"})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right")
	model.fmtCursor = indexOfFormat(model.visible, "399")
	press(model, "enter")

	press(model, "esc")
	if model.stage != stageVideo {
		t.Fatal("esc should return to the video list")
	}
	if model.area != areaFormats {
		t.Errorf("esc left the explorer, area = %v", model.area)
	}
	if model.visible[model.fmtCursor].ID != "399" {
		t.Errorf("cursor = %q, want the chosen video", model.visible[model.fmtCursor].ID)
	}
	press(model, "esc")
	if model.area != areaQueue {
		t.Errorf("a second esc should return to the queue, area = %v", model.area)
	}
}

func TestVAKeysNoLongerPickStreams(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right")
	video, audio := model.jobs[0].VideoID, model.jobs[0].AudioID

	model.fmtCursor = indexOfFormat(model.visible, "399")
	press(model, "v")
	press(model, "a")
	if model.jobs[0].VideoID != video || model.jobs[0].AudioID != audio {
		t.Errorf("v/a changed the selection to %q/%q; picking is Enter-only",
			model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
}

func TestMuxedTableDisappearsWithoutMuxedFormats(t *testing.T) {
	progressive := fixtureFormats()[:5] // video + audio, no muxed row
	model := newModel(t, Options{})
	analyzedRowWith(t, model, "https://example.test/a", ytdlp.AnalyzeResult{
		Info:    format.Info{Type: "video", ID: "abc", Title: "A video"},
		Formats: progressive,
	})
	press(model, "right")

	if len(model.muxed) != 0 {
		t.Fatalf("muxed rows = %d, want none", len(model.muxed))
	}
	if lineContaining(model.View(), "╭─ muxed") != "" {
		t.Error("the muxed table is rendered with nothing to show")
	}
	press(model, "tab")
	if model.area != areaFilter {
		t.Errorf("tab should skip the missing muxed table, area = %v", model.area)
	}
}

func TestAudioTableFallsBackWhenNothingIsCompatible(t *testing.T) {
	streams := []format.Fmt{
		{ID: "137", Ext: "mp4", Kind: format.Video, VCodec: "avc1.640028", Height: 1080, Available: true},
		{ID: "251", Ext: "webm", Kind: format.Audio, ACodec: "opus", ABR: 160, TBR: 160, Available: true},
	}
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRowWith(t, model, "https://example.test/a", ytdlp.AnalyzeResult{
		Info:    format.Info{Type: "video", ID: "abc", Title: "A video"},
		Formats: streams,
	})
	press(model, "right")
	press(model, "enter")

	// Nothing merges into mp4 without a re-encode, but the table must not be a
	// dead end: the stream is still offered, flagged with the compatibility note.
	if got := ids(model.visible); !sameIDs(got, []string{"251"}) {
		t.Errorf("audio rows = %v, want the opus stream offered anyway", got)
	}
}

func TestResetRestoresTheDefaultSelection(t *testing.T) {
	model := newModel(t, Options{})
	// A CI runner without ffmpeg takes the MP4/AAC default path. Pin the ffmpeg
	// state so the test asserts the same selection on every machine.
	model.ffmpeg = "ffmpeg"
	model.nativeMerge = false
	analyzedRow(t, model, "https://example.test/a")
	model.jobs[0].VideoID, model.jobs[0].AudioID = "18", ""
	press(model, "r")
	wantVideo, wantAudio := format.DefaultSelection(model.jobs[0].Formats, "")
	if model.jobs[0].VideoID != wantVideo || model.jobs[0].AudioID != wantAudio {
		t.Errorf("reset = %q/%q, want %q/%q", model.jobs[0].VideoID, model.jobs[0].AudioID, wantVideo, wantAudio)
	}
}

func TestDeleteRemovesTheRow(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	analyzedRow(t, model, "https://example.test/b")
	press(model, "delete")
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatal("delete should open a confirmation")
	}
	press(model, "y")
	if model.confirm != nil {
		t.Fatal("confirm should close after accepting")
	}
	if len(model.jobs) != 1 || model.jobs[0].URL != "https://example.test/a" {
		t.Errorf("jobs after delete = %+v", model.jobs)
	}
	press(model, "delete")
	press(model, "enter")
	if len(model.jobs) != 0 {
		t.Errorf("jobs after deleting everything = %d", len(model.jobs))
	}
	if model.focusedJob() != nil {
		t.Error("an empty queue must have no focused row")
	}
}

func TestDeleteCancelLeavesQueueUntouched(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	analyzedRow(t, model, "https://example.test/b")
	press(model, "delete")
	if model.confirm == nil {
		t.Fatal("delete should open a confirmation")
	}
	press(model, "n")
	if model.confirm != nil {
		t.Fatal("cancel should close the confirmation")
	}
	if len(model.jobs) != 2 {
		t.Fatalf("jobs after cancel = %d, want 2", len(model.jobs))
	}
	if model.jobs[0].URL != "https://example.test/a" || model.jobs[1].URL != "https://example.test/b" {
		t.Errorf("jobs changed after cancel: %+v", model.jobs)
	}
}

func TestEditorAppliesTheChosenStreams(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")

	press(model, "e")
	if model.editor == nil {
		t.Fatal("editor did not open")
	}
	editor := model.editor
	editor.videoSel = indexOfFormat(editor.video, "399")
	editor.audioSel = indexOfFormat(editor.audio, "140")
	press(model, "enter")

	if model.editor != nil {
		t.Error("editor stayed open after Enter")
	}
	if model.jobs[0].VideoID != "399" || model.jobs[0].AudioID != "140" {
		t.Errorf("editor result = %q/%q", model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
}

func TestEditorEscLeavesTheChoiceAlone(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	before := model.jobs[0].VideoID + "/" + model.jobs[0].AudioID
	press(model, "e")
	model.editor.videoSel = indexOfFormat(model.editor.video, "137")
	press(model, "esc")
	if model.editor != nil {
		t.Error("Esc should close the editor")
	}
	if got := model.jobs[0].VideoID + "/" + model.jobs[0].AudioID; got != before {
		t.Errorf("choice changed on cancel: %s", got)
	}
}

func TestEditorHidesIncompatibleFormatsUntilAsked(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "e")
	for _, candidate := range model.editor.video {
		if candidate.ID == "247" {
			t.Fatal("vp9 offered for an mp4 merge")
		}
	}
	press(model, "i")
	found := false
	for _, candidate := range model.editor.video {
		if candidate.ID == "247" {
			found = true
		}
	}
	if !found {
		t.Error("toggling incompatible formats did not reveal vp9")
	}
}

func TestUnanalyzedRowAsksForAnalysisFirst(t *testing.T) {
	model := newModel(t, Options{})
	model.addURL("https://example.test/a")
	model.startEdit()
	if model.editor != nil {
		t.Error("the editor opened on an unanalyzed row")
	}
	if !strings.Contains(model.notice, "Analizando") {
		t.Errorf("notice = %q", model.notice)
	}
}

func TestPlaylistExpandsIntoOneRowPerEntry(t *testing.T) {
	model := newModel(t, Options{})
	model.addURL("https://example.test/list")
	model.Update(analyzeMsg{uid: 1, result: ytdlp.AnalyzeResult{
		Info: format.Info{Type: "playlist", Title: "A list", Entries: []format.Info{
			{ID: "aaa", Title: "first", Duration: 30},
			{ID: "bbb", Title: "second", Availability: "private"},
		}},
	}})
	if len(model.jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(model.jobs))
	}
	if model.jobs[0].Title != "first" || model.jobs[0].URL != "https://www.youtube.com/watch?v=aaa" {
		t.Errorf("first row = %+v", model.jobs[0])
	}
	if model.jobs[1].Status != format.Error || !strings.Contains(model.jobs[1].Error, "private") {
		t.Errorf("private row = %+v", model.jobs[1])
	}
	if !strings.Contains(model.notice, "2 filas") {
		t.Errorf("notice = %q", model.notice)
	}
}

func TestPlaylistKeepsExistingRows(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/keep")
	model.addURL("https://example.test/list")
	model.Update(analyzeMsg{uid: 2, result: ytdlp.AnalyzeResult{
		Info: format.Info{Type: "playlist", Title: "A list", Entries: []format.Info{
			{ID: "keep", Title: "already here", URL: "https://example.test/keep"},
			{ID: "new", Title: "new one"},
		}},
	}})
	if len(model.jobs) != 2 {
		t.Fatalf("jobs = %d, want the existing row plus one new", len(model.jobs))
	}
	if model.jobs[0].URL != "https://example.test/keep" || model.jobs[1].URL != "https://www.youtube.com/watch?v=new" {
		t.Errorf("rows = %+v", model.jobs)
	}
}

func TestManagerSnapshotUpdatesTheRowAndLog(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")

	snapshot := model.jobs[0]
	snapshot.Status = format.Downloading
	snapshot.Percent = 42
	model.Update(managerMsg{job: snapshot})
	if model.jobs[0].Status != format.Downloading || model.jobs[0].Percent != 42 {
		t.Errorf("row = %+v", model.jobs[0])
	}
	if len(model.jobs[0].Formats) == 0 {
		t.Error("a snapshot must not wipe the formats the UI owns")
	}

	snapshot.Status = format.Done
	snapshot.Percent = 100
	snapshot.Path = "/out/a.mp4"
	model.Update(managerMsg{job: snapshot})
	if model.jobs[0].Status != format.Done {
		t.Errorf("status = %q", model.jobs[0].Status)
	}
	found := false
	for _, entry := range model.logLines {
		if entry.level == "ok" && strings.Contains(entry.text, "listo") {
			found = true
		}
	}
	if !found {
		t.Errorf("no done entry in the log: %+v", model.logLines)
	}
}

func TestStartAllQueuesPendingRows(t *testing.T) {
	model := newModel(t, Options{Spawn: func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		return &yieldingProc{}, nil
	}})
	analyzedRow(t, model, "https://example.test/a")
	analyzedRow(t, model, "https://example.test/b")
	model.jobs[1].Status = format.Error

	model.startAll()
	if !model.manager.Busy() {
		t.Error("the manager did not receive the pending rows")
	}
	waitManager(t, model)
}

type yieldingProc struct{}

func (y *yieldingProc) Read(buffer []byte) (int, error) { return 0, io.EOF }
func (y *yieldingProc) Wait() error                     { return nil }
func (y *yieldingProc) Kill() error                     { return nil }

func TestCancelOnlyAppliesToDownloadingRows(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "x")
	if !strings.Contains(model.notice, "Nada para cancelar") {
		t.Errorf("notice = %q", model.notice)
	}
}

func TestViewShowsTheQueueAndTheFooter(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	view := model.View()
	for _, want := range []string{"Descargas", "Ajustes", "título", "calidad", "cargada", "1920 x 1080", "salir"} {
		if !strings.Contains(view, want) {
			t.Errorf("view is missing %q:\n%s", want, view)
		}
	}
}

func TestViewIsEmptyQueueSafe(t *testing.T) {
	model := newModel(t, Options{})
	view := model.View()
	if !strings.Contains(view, "(vacía") || !strings.Contains(view, "salir") {

		t.Errorf("empty queue view:\n%s", view)
	}
}

func TestLogPaneToggles(t *testing.T) {
	model := newModel(t, Options{})
	focusQueue(model)
	if !model.showLog {
		t.Error("the log should start open")
	}
	if !strings.Contains(model.View(), "yt-dlp:") {
		t.Errorf("log content missing from the view:\n%s", model.View())
	}
	press(model, "l")
	if model.showLog {
		t.Error("l did not hide the log")
	}
	press(model, "l")
	if !model.showLog {
		t.Error("l did not show the log again")
	}
}

func TestLogHidesItselfOnASmallTerminal(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	if !strings.Contains(model.View(), "╭─ registro") {
		t.Fatalf("the log should be open at 120x40:\n%s", model.View())
	}

	model.Update(tea.WindowSizeMsg{Width: 70, Height: 22})
	if strings.Contains(model.View(), "╭─ registro") {
		t.Error("the log should hide when the terminal has no room for it")
	}
	press(model, "l")
	press(model, "l")
	if strings.Contains(model.View(), "╭─ registro") {
		t.Error("toggling the log cannot force it into a terminal that is too small")
	}
}

func TestErrorStatusStaysShortAndTheLogKeepsIt(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")

	message := "merging 137 + 140 into mp4 needs ffmpeg, which is not installed; pick a muxed format or install ffmpeg"
	snapshot := model.jobs[0]
	snapshot.Status = format.Error
	snapshot.Error = message
	model.Update(managerMsg{job: snapshot})

	if cell := statusCell(model.jobs[0], 16); cell != "ERROR" {
		t.Errorf("status cell = %q, want just ERROR", cell)
	}
	found := false
	for _, entry := range model.logLines {
		if entry.level == "error" && strings.Contains(entry.text, message) {
			found = true
		}
	}
	if !found {
		t.Errorf("the log lost the error detail: %+v", model.logLines)
	}
}

func TestLogEntriesWrapLongLines(t *testing.T) {
	model := newModel(t, Options{})
	model.logLines = []logEntry{{level: "error", text: strings.Repeat("very-long-error-text ", 4)}}

	lines := model.logEntries(50, 20)
	if len(lines) < 2 {
		t.Fatalf("long log line stayed on one line: %v", lines)
	}
	for _, line := range lines {
		if width := ansi.StringWidth(line); width > 20 {
			t.Errorf("wrapped line is %d cells wide: %q", width, ansi.Strip(line))
		}
	}
}

func TestWrapCellsReconstructsTheText(t *testing.T) {
	text := "/a/very/long/path/without/spaces/that/must/break.mp4"
	lines := wrapCells(text, 17)
	if len(lines) < 2 {
		t.Fatalf("text was not wrapped: %v", lines)
	}
	if joined := strings.Join(lines, ""); joined != text {
		t.Errorf("wrapping changed the text: %q", joined)
	}
}

func TestNativeMergeKeepsTheDefaultPairMuxable(t *testing.T) {
	model := newModel(t, Options{})
	model.ffmpeg = "/usr/bin/ffmpeg"

	model.nativeMerge = true
	videoID, audioID := model.defaultSelection(fixtureFormats())
	if videoID != "399" || audioID != "140" {
		t.Errorf("native merge default = %s+%s, want 399+140 (mp4 video + aac)", videoID, audioID)
	}

	model.nativeMerge = false
	videoID, audioID = model.defaultSelection(fixtureFormats())
	if videoID != "399" || audioID != "251" {
		t.Errorf("classic default = %s+%s, want 399+251 (best audio)", videoID, audioID)
	}
}

func TestFilterAndUrlAreasTakePrintableKeys(t *testing.T) {
	model := newModel(t, Options{})
	focusQueue(model)
	press(model, "f")
	if model.area != areaFilter {
		t.Fatal("f did not focus the filter")
	}
	press(model, "1")
	press(model, "0")
	if model.filterInput.Value() != "10" {
		t.Errorf("filter = %q", model.filterInput.Value())
	}
	press(model, "esc")
	if model.area != areaQueue {
		t.Error("esc should return focus to the queue")
	}
	press(model, "q")
	if !model.quitting {
		t.Error("q should quit from the queue")
	}
}

func TestURLBarAcceptsSeveralURLs(t *testing.T) {
	model := newModel(t, Options{})
	model.urlInput.SetValue("https://example.test/a https://example.test/b")
	press(model, "enter")
	if len(model.jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(model.jobs))
	}
	if model.urlInput.Value() != "" {
		t.Errorf("the bar was not cleared: %q", model.urlInput.Value())
	}
}

func TestMissingDenoRuntimeIsReported(t *testing.T) {
	model := newModel(t, Options{})
	// The machine running these tests may or may not have deno; assert that the
	// log renders the warning when it is missing.
	if model.jsRuntime == "" {
		if !strings.Contains(model.View(), "No se encontró deno") {
			t.Error("the view should warn about the missing deno runtime")
		}
	}
}

func TestSubmittingAURLMovesToTheFormatExplorer(t *testing.T) {
	model := newModel(t, Options{})
	model.urlInput.SetValue("https://example.test/a")
	press(model, "enter")
	if model.area != areaFormats {
		t.Errorf("after submitting a URL the explorer should own the keys, area = %v", model.area)
	}
}

func TestTabCyclesThroughEveryPane(t *testing.T) {
	model := newModel(t, Options{})
	if model.area != areaURL {
		t.Fatalf("initial area = %v, want the URL bar", model.area)
	}
	order := []area{areaQueue, areaFormats, areaFilter, areaURL}
	for _, want := range order {
		press(model, "tab")
		if model.area != want {
			t.Fatalf("tab moved to %v, want %v", model.area, want)
		}
	}
}

func TestFormatExplorerArrowNavigation(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mkv"})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right") // drill from the queue into the explorer
	if model.area != areaFormats {
		t.Fatalf("area = %v, want the format explorer", model.area)
	}
	if model.fmtCursor != 0 {
		t.Fatalf("cursor = %d, want 0", model.fmtCursor)
	}
	press(model, "down")
	if model.fmtCursor != 1 {
		t.Errorf("down did not move the format cursor: %d", model.fmtCursor)
	}
	press(model, "down")
	press(model, "up")
	if model.fmtCursor != 1 {
		t.Errorf("up did not move the format cursor back: %d", model.fmtCursor)
	}
	press(model, "esc")
	if model.area != areaQueue {
		t.Errorf("esc should leave the explorer, area = %v", model.area)
	}
}

func TestMouseWheelScrollsTheFormatExplorer(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.View() // fills the hit-test map
	if model.hit.formats.rows == 0 {
		t.Fatal("the format panel was not laid out")
	}
	y := model.hit.formats.top
	model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown, Y: y})
	if model.fmtCursor != len(model.visible)-1 {
		t.Errorf("wheel down did not reach the last video: cursor = %d", model.fmtCursor)
	}
	model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, Y: y})
	if model.fmtCursor != 0 {
		t.Errorf("wheel up did not scroll back: cursor = %d", model.fmtCursor)
	}
}

func TestMouseClickSelectsAFormatRow(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.View()
	y := model.hit.formats.top + 1
	model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Y: y})
	if model.area != areaFormats {
		t.Errorf("clicking a format row should focus the explorer, area = %v", model.area)
	}
	if model.fmtCursor != model.hit.formats.start+1 {
		t.Errorf("click landed on cursor %d, want %d", model.fmtCursor, model.hit.formats.start+1)
	}
}

func TestMouseClickSelectsAMuxedRow(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.View()
	y := model.hit.muxed.top
	model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Y: y})
	if model.area != areaMuxed {
		t.Errorf("clicking the muxed table should focus it, area = %v", model.area)
	}
	if model.muxedCursor != model.hit.muxed.start {
		t.Errorf("cursor = %d, want %d", model.muxedCursor, model.hit.muxed.start)
	}
}

func TestMouseClickFocusesAQueueRow(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	analyzedRow(t, model, "https://example.test/b")
	model.focus = 0
	model.refreshDerived()
	model.View()
	y := model.hit.queue.top + 1
	model.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Y: y})
	if model.focus != 1 || model.area != areaQueue {
		t.Errorf("click on row 2 left focus=%d area=%v", model.focus, model.area)
	}
}

// logText joins the log entries, which is what the assertions read.
func (m *Model) logText() string {
	parts := make([]string, len(m.logLines))
	for index, entry := range m.logLines {
		parts[index] = entry.text
	}
	return strings.Join(parts, "\n")
}

// lineContaining returns the single rendered line that mentions needle.
func lineContaining(view, needle string) string {
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return ""
}

func TestQueueRowCarriesItsOwnProgressBar(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	snapshot := model.jobs[0]
	snapshot.Status = format.Downloading
	snapshot.Percent = 42
	snapshot.Speed = "3.2MiB/s"
	snapshot.ETA = "00:42"
	model.Update(managerMsg{job: snapshot})

	view := model.View()
	row := lineContaining(view, "A video")
	if !strings.Contains(row, "42%") || !strings.Contains(row, "░") {
		t.Errorf("the queue row has no progress bar: %q", row)
	}
	if !strings.Contains(row, "3.2MiB") || !strings.Contains(row, "00:42") {
		t.Errorf("the queue row should carry speed and ETA: %q", row)
	}
	if strings.Contains(view, " download 42%") {
		t.Error("the progress bar is still rendered as a separate line")
	}
}

func TestQueueColumnsShowLiveTransferOnlyWhileDownloading(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	row := func() string { return lineContaining(model.View(), "A video") }

	if strings.Contains(row(), "MiB") {
		t.Errorf("a loaded row should not show a stale speed: %q", row())
	}

	snapshot := model.jobs[0]
	snapshot.Status = format.Downloading
	snapshot.Speed = "3.2MiB/s"
	snapshot.ETA = "00:42"
	model.Update(managerMsg{job: snapshot})
	if !strings.Contains(row(), "3.2MiB") || !strings.Contains(row(), "00:42") {
		t.Errorf("live row = %q", row())
	}

	snapshot.Status = format.Done
	snapshot.Percent = 100
	model.Update(managerMsg{job: snapshot})
	if strings.Contains(row(), "3.2MiB") || strings.Contains(row(), "00:42") {
		t.Errorf("finished row kept stale transfer values: %q", row())
	}
}

func TestMainColumnKeepsOnlyThePanels(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	// Startup warnings depend on the host (deno, ffmpeg) and can legitimately
	// mention "formats" in the log panel. This test is about the main column,
	// so drop the log before rendering instead of matching words across both.
	model.logLines = nil
	view := model.View()
	for _, gone := range []string{"saves to", "formats", "still downloading", "video:"} {
		if strings.Contains(view, gone) {
			t.Errorf("the repeated meta line is still rendered (%q):\n%s", gone, view)
		}
	}
	for _, want := range []string{"cola · 1", "videos", "muxed"} {
		if !strings.Contains(view, want) {
			t.Errorf("view is missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "filter:") {
		t.Errorf("the idle filter line should stay hidden:\n%s", view)
	}
}

func TestEarlyProgressShowsTenthsSoItNeverLooksStuck(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	snapshot := model.jobs[0]
	snapshot.Status = format.Downloading
	snapshot.Percent = 0.4
	model.Update(managerMsg{job: snapshot})

	row := lineContaining(model.View(), "A video")
	if !strings.Contains(row, "0.4%") {
		t.Errorf("a fourth of a percent should be visible: %q", row)
	}

	snapshot.Percent = 12.4
	model.Update(managerMsg{job: snapshot})
	row = lineContaining(model.View(), "A video")
	if !strings.Contains(row, "12%") || strings.Contains(row, "12.4%") {
		t.Errorf("past ten percent the cell is whole again: %q", row)
	}
}

// The cell must not change width when it switches from tenths to whole
// numbers, or every row under it would shift at the ten percent mark.
func TestStatusCellKeepsItsWidthAcrossTheTenthsBoundary(t *testing.T) {
	job := *format.NewJob(1, "https://example.test/a")
	job.Status = format.Downloading
	labels := map[float64]string{
		0:    "0.0%",
		9.94: "9.9%",
		9.95: "10%",
		10:   "10%",
		42:   "42%",
		100:  "100%",
	}
	width := 0
	for percent, want := range labels {
		job.Percent = percent
		cell := statusCell(job, 20)
		if !strings.Contains(cell, want) {
			t.Errorf("at %v%% the cell reads %q, want %q in it", percent, cell, want)
		}
		if width == 0 {
			width = utf8.RuneCountInString(cell)
			continue
		}
		if got := utf8.RuneCountInString(cell); got != width {
			t.Errorf("at %v%% the cell is %d wide, want %d: %q", percent, got, width, cell)
		}
	}
}

func TestPanelsAreBorderedAndTheLogIsVertical(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")

	view := model.View()
	queueBox := lineContaining(view, "cola")
	if queueBox == "" || !strings.Contains(queueBox, "╭─") {
		t.Fatalf("no queue box:\n%s", view)
	}
	if !strings.Contains(queueBox, "╭─ registro") {
		t.Errorf("the log is not a vertical panel beside the queue: %q", queueBox)
	}
	for _, want := range []string{"╭─ videos", "╭─ muxed", "╮", "╯", "│"} {
		if !strings.Contains(view, want) {
			t.Errorf("view is missing %q", want)
		}
	}
	for _, line := range strings.Split(view, "\n") {
		if width := ansi.StringWidth(line); width > 120 {
			t.Errorf("line wider than the terminal (%d): %q", width, line)
		}
	}
	if model.bodyWidth >= model.width {
		t.Errorf("bodyWidth = %d, the log did not take a column", model.bodyWidth)
	}
}

func TestQueueSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "queue.json")
	first := newModel(t, Options{StatePath: path})
	analyzedRow(t, first, "https://example.test/a")
	first.jobs[0].VideoID, first.jobs[0].AudioID = "399", "140"
	first.jobs[0].Title = "A video"
	first.markDirty()
	first.flushQueue()

	second := newModel(t, Options{StatePath: path})
	if len(second.jobs) != 1 {
		t.Fatalf("restored rows = %d, want 1", len(second.jobs))
	}
	job := second.jobs[0]
	if job.URL != "https://example.test/a" || job.Title != "A video" {
		t.Errorf("row = %+v", job)
	}
	if job.VideoID != "399" || job.AudioID != "140" {
		t.Errorf("selection = %q/%q", job.VideoID, job.AudioID)
	}
	if len(job.Formats) != len(fixtureFormats()) {
		t.Errorf("formats = %d, want %d", len(job.Formats), len(fixtureFormats()))
	}
	if !strings.Contains(second.View(), "A video") {
		t.Error("the restored row is not rendered")
	}
}

func TestRestoredDownloadIsQueuedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	interrupted := []format.Job{{
		UID: 5, URL: "https://example.test/a", Status: format.Downloading, Percent: 40,
	}}
	if err := store.New(path).Save(interrupted); err != nil {
		t.Fatalf("seed: %v", err)
	}

	model := newModel(t, Options{
		StatePath: path,
		Spawn: func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
			return &yieldingProc{}, nil
		},
	})
	if len(model.jobs) != 1 {
		t.Fatalf("restored rows = %d, want 1", len(model.jobs))
	}
	if model.jobs[0].Status != format.Loaded {
		t.Errorf("an interrupted download must come back queued, status = %q", model.jobs[0].Status)
	}
	if !strings.Contains(model.logText(), "reanudando 1") {
		t.Errorf("the interrupted download was not re-queued: %v", model.logLines)
	}
	waitManager(t, model)
}

func TestCorruptQueueFileDoesNotBlockStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := newModel(t, Options{StatePath: path})
	if len(model.jobs) != 0 {
		t.Errorf("rows = %d, want none", len(model.jobs))
	}
	if !strings.Contains(model.logText(), "unreadable") {
		t.Errorf("no warning in the log: %v", model.logLines)
	}
}

func TestQuittingFlushesTheQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.json")
	model := newModel(t, Options{StatePath: path})
	model.addURL("https://example.test/a")
	press(model, "q")
	if !model.quitting {
		t.Fatal("q did not quit")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the queue was not flushed on quit: %v", err)
	}
}

func TestExplorerStillHandlesTheGlobalKeys(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	press(model, "right") // the explorer owns the keys now
	press(model, "c")
	if !model.compatOnly {
		t.Error("c no longer toggles compatibility while the explorer has focus")
	}
	wasLog := model.showLog
	press(model, "l")
	if model.showLog == wasLog {
		t.Error("l no longer toggles the log while the explorer has focus")
	}
}

func TestLayoutFitsEveryTerminalSize(t *testing.T) {
	sizes := [][2]int{{70, 22}, {76, 24}, {84, 26}, {100, 30}, {120, 40}, {160, 46}}
	for _, size := range sizes {
		for _, log := range []bool{false, true} {
			model := newModel(t, Options{MergeFormat: "mkv"})
			model.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			analyzedRow(t, model, "https://example.test/a")
			model.showLog = log
			lines := strings.Split(model.View(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%dx%d log=%v: %d lines", size[0], size[1], log, len(lines))
			}
			for _, line := range lines {
				if width := ansi.StringWidth(line); width > size[0] {
					t.Errorf("%dx%d log=%v: line is %d wide: %q", size[0], size[1], log, width, line)
				}
			}

			model.openConfirmDelete(model.jobs[0].UID, model.jobs[0].Label(50))
			confirmLines := strings.Split(model.View(), "\n")
			if len(confirmLines) != size[1] {
				t.Errorf("%dx%d confirm: %d lines", size[0], size[1], len(confirmLines))
			}
			for _, line := range confirmLines {
				if width := ansi.StringWidth(line); width > size[0] {
					t.Errorf("%dx%d confirm: line is %d wide: %q", size[0], size[1], width, line)
				}
			}
			model.confirm = nil
		}
	}
}

// linesContaining returns every rendered line that mentions needle.
func linesContaining(view, needle string) []string {
	var out []string
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, needle) {
			out = append(out, line)
		}
	}
	return out
}

func TestVideoAndMuxedTablesDropTheConstantColumns(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRow(t, model, "https://example.test/a")
	model.View()

	headers := linesContaining(model.View(), "sel ")
	if len(headers) < 2 {
		t.Fatalf("expected two table headers, got %d:\n%s", len(headers), model.View())
	}
	video, muxed := headers[0], headers[1]
	for _, unwanted := range []string{"id", "ext", "acodec", "hdr", "note"} {
		if strings.Contains(video, unwanted) {
			t.Errorf("the video table still shows %q: %q", unwanted, video)
		}
	}
	for _, want := range []string{"res", "vcodec", "fps", "tamaño"} {
		if !strings.Contains(video, want) {
			t.Errorf("the video table lost %q: %q", want, video)
		}
	}
	for _, unwanted := range []string{"id", "ext", "note"} {
		if strings.Contains(muxed, unwanted) {
			t.Errorf("the muxed table still shows %q: %q", unwanted, muxed)
		}
	}
	for _, cols := range [][]colSpec{audioColumns(80), videoColumns(80), muxedColumns(80)} {
		for _, c := range cols {
			if c.key == "note" || c.title == "note" {
				t.Errorf("a table still has a note column: %+v", cols)
			}
		}
	}
	if !strings.Contains(muxed, "acodec") || !strings.Contains(muxed, "vcodec") {
		t.Errorf("the muxed table should keep both codecs: %q", muxed)
	}
}

func TestVideoTableKeepsOnlyTheContainerExtension(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	analyzedRow(t, model, "https://example.test/a")
	if got := ids(model.visible); !sameIDs(got, []string{"137", "399"}) {
		t.Errorf("mp4 container rows = %v, want only the mp4 videos", got)
	}

	// A container that takes anything keeps every stream.
	webm := newModel(t, Options{MergeFormat: "mkv"})
	analyzedRow(t, webm, "https://example.test/a")
	if got := ids(webm.visible); !sameIDs(got, []string{"137", "399", "247"}) {
		t.Errorf("mkv container rows = %v, want every video", got)
	}
}

// TestNoticeSchedulesItsOwnExpiry pins the reported bug: a notice that arrives
// through Update must arm the timer that clears it, and that timer's message
// must actually clear the footer.
func TestNoticeSchedulesItsOwnExpiry(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")

	_, cmd := model.Update(keyMsg("x"))
	if model.notice == "" {
		t.Fatal("the key did not set a notice")
	}
	if model.noticeAt.IsZero() {
		t.Fatal("the notice has no timestamp")
	}
	if cmd == nil {
		t.Fatal("Update returned no command, so the notice never expires")
	}

	model.Update(noticeExpired{at: model.noticeAt})
	if model.notice != "" {
		t.Errorf("the matching expiry left the notice: %q", model.notice)
	}
}

// TestStaleNoticeExpiryKeepsTheCurrentNotice covers the guard that lets a newer
// notice restart the timer: an expiry armed for an older notice must be ignored.
func TestStaleNoticeExpiryKeepsTheCurrentNotice(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.Update(keyMsg("x"))

	// Pretend the notice was set a minute ago, so the next notice is strictly
	// newer no matter how coarse the clock is.
	older := model.noticeAt.Add(-time.Minute)
	model.noticeAt = older
	if _, cmd := model.Update(keyMsg("c")); cmd == nil {
		t.Fatal("the newer notice did not arm its own timer")
	}

	model.Update(noticeExpired{at: older})
	if model.notice == "" {
		t.Fatal("a stale expiry cleared the current notice")
	}
	model.Update(noticeExpired{at: model.noticeAt})
	if model.notice != "" {
		t.Errorf("the current expiry did not clear the notice: %q", model.notice)
	}
}

// TestStartupNoticeSchedulesExpiry covers notices raised while New builds the
// model (a duplicate StartURL), which never pass through Update.
func TestStartupNoticeSchedulesExpiry(t *testing.T) {
	model := newModel(t, Options{StartURLs: []string{"https://example.test/a", "https://example.test/a"}})
	if model.notice == "" {
		t.Fatal("the duplicate URL did not set a notice")
	}
	if len(model.initCmds) != 2 {
		t.Fatalf("initCmds = %d, want analyze command plus notice timer", len(model.initCmds))
	}
}

// TestUnrelatedUpdatesDoNotRescheduleTheNotice guards the fix against arming a
// fresh tick on every progress snapshot, resize, or plain key press.
func TestUnrelatedUpdatesDoNotRescheduleTheNotice(t *testing.T) {
	model := newModel(t, Options{})
	analyzedRow(t, model, "https://example.test/a")
	model.Update(keyMsg("x"))

	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: 90, Height: 30},
		keyMsg("down"),
	} {
		if _, cmd := model.Update(msg); cmd != nil {
			t.Errorf("%T scheduled another notice timer", msg)
		}
	}
}

// ---------------------------------------------------------------------------
// staging and the output directory
// ---------------------------------------------------------------------------

// ctxProc only finishes when its context is cancelled, so a test can observe
// a download while it runs.
type ctxProc struct {
	ctx     context.Context
	started chan struct{}
	once    sync.Once
}

func (p *ctxProc) Read(buffer []byte) (int, error) {
	p.once.Do(func() { close(p.started) })
	<-p.ctx.Done()
	return 0, p.ctx.Err()
}
func (p *ctxProc) Wait() error { return p.ctx.Err() }
func (p *ctxProc) Kill() error { return nil }

// lineProc replays canned yt-dlp output and exits cleanly.
type lineProc struct{ reader io.Reader }

func (p *lineProc) Read(buffer []byte) (int, error) { return p.reader.Read(buffer) }
func (p *lineProc) Wait() error                     { return nil }
func (p *lineProc) Kill() error                     { return nil }

func blockingSpawn(started chan struct{}) ytdlp.SpawnFunc {
	return func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		return &ctxProc{ctx: ctx, started: started}, nil
	}
}

// downloadDirFrom reads the staging directory the manager passed to yt-dlp.
func downloadDirFrom(cmd []string) string {
	for index, arg := range cmd {
		if arg == "-P" && index+1 < len(cmd) {
			return strings.TrimPrefix(cmd[index+1], "home:")
		}
	}
	return ""
}

// waitManager waits for the manager, failing the test instead of hanging when
// a download was never cancelled.
func waitManager(t *testing.T, model *Model) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		model.manager.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the manager did not finish: a running download was not cancelled")
	}
}

// stagedRowDir creates the staging directory the model's manager uses for a
// row, with an optional stale partial file inside.
func stagedRowDir(t *testing.T, model *Model, uid int) string {
	t.Helper()
	dir := model.manager.StagingDir(uid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDeleteKeepsTheFinishedOutputFileAndClearsStaging(t *testing.T) {
	outDir := t.TempDir()
	model := newModel(t, Options{OutDir: outDir})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")

	outputPath := filepath.Join(outDir, "a.mp4")
	if err := os.WriteFile(outputPath, []byte("finished"), 0o644); err != nil {
		t.Fatal(err)
	}
	model.jobs[0].Status = format.Done
	model.jobs[0].Path = outputPath
	staging := stagedRowDir(t, model, model.jobs[0].UID)
	if err := os.WriteFile(filepath.Join(staging, "a.mp4.part"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	press(model, "delete")
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatal("delete should ask for confirmation")
	}
	press(model, "y")

	if len(model.jobs) != 0 {
		t.Fatalf("jobs after delete = %d, want 0", len(model.jobs))
	}
	if content, err := os.ReadFile(outputPath); err != nil || string(content) != "finished" {
		t.Errorf("deleting the row touched the finished file: %q err=%v", content, err)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Error("the deleted row kept its staging dir")
	}
}

func TestDeleteCancelLeavesRunningDownloadAndFilesUntouched(t *testing.T) {
	outDir := t.TempDir()
	started := make(chan struct{})
	model := newModel(t, Options{OutDir: outDir, Spawn: blockingSpawn(started)})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	job := model.jobs[0]
	job.Status = format.Downloading
	if added := model.manager.Submit(job); added != 1 {
		t.Fatalf("submitted = %d, want 1", added)
	}
	<-started
	staging := model.manager.StagingDir(job.UID)
	partial := filepath.Join(staging, "a.mp4.part")
	if err := os.WriteFile(partial, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	press(model, "delete")
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatal("delete should ask for confirmation")
	}
	press(model, "esc")
	if model.confirm != nil {
		t.Fatal("esc should close the confirmation")
	}
	if len(model.jobs) != 1 {
		t.Fatalf("jobs after cancel = %d, want 1", len(model.jobs))
	}
	if model.jobs[0].UID != job.UID {
		t.Fatalf("row changed after cancel: %+v", model.jobs[0])
	}
	if _, err := os.Stat(partial); err != nil {
		t.Fatalf("cancel removed the partial: %v", err)
	}
	if _, tracked := model.manager.Snapshot(job.UID); !tracked {
		t.Error("cancel removed the job from the manager")
	}

	model.manager.KillAll()
	waitManager(t, model)
}

func TestDeleteCancelsTheRunningDownloadAndClearsStaging(t *testing.T) {
	outDir := t.TempDir()
	started := make(chan struct{})
	model := newModel(t, Options{OutDir: outDir, Spawn: blockingSpawn(started)})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	job := model.jobs[0]
	job.Status = format.Downloading
	if added := model.manager.Submit(job); added != 1 {
		t.Fatalf("submitted = %d, want 1", added)
	}
	<-started
	staging := model.manager.StagingDir(job.UID)
	if _, err := os.Stat(staging); err != nil {
		t.Fatalf("staging was not created on demand: %v", err)
	}

	press(model, "delete")
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatal("delete should ask for confirmation")
	}
	press(model, "y")
	waitManager(t, model)

	if len(model.jobs) != 0 {
		t.Errorf("jobs after delete = %d, want 0", len(model.jobs))
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Error("the cancelled row kept its staging dir")
	}
	if entries, err := os.ReadDir(outDir); err != nil || len(entries) != 0 {
		t.Errorf("the output dir got files: %v err=%v", entries, err)
	}
}

func TestDeleteOfAQueuedRowNeverStartsIt(t *testing.T) {
	started := make(chan struct{})
	var mu sync.Mutex
	var commands [][]string
	spawn := func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		mu.Lock()
		commands = append(commands, append([]string{}, cmd...))
		index := len(commands)
		mu.Unlock()
		if index == 1 {
			return &ctxProc{ctx: ctx, started: started}, nil
		}
		return &yieldingProc{}, nil
	}
	model := newModel(t, Options{Spawn: spawn})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/first")
	analyzedRow(t, model, "https://example.test/second")
	first, second := model.jobs[0], model.jobs[1]
	first.Status = format.Downloading
	if added := model.manager.Submit(first); added != 1 {
		t.Fatalf("first submitted = %d, want 1", added)
	}
	<-started
	if added := model.manager.Submit(second); added != 1 {
		t.Fatalf("second submitted = %d, want 1", added)
	}

	model.focus = 1
	model.refreshDerived()
	press(model, "delete")
	if model.confirm == nil || model.confirm.kind != confirmDeleteJob {
		t.Fatal("delete should ask for confirmation")
	}
	press(model, "y")

	if len(model.jobs) != 1 || model.jobs[0].UID != first.UID {
		t.Fatalf("jobs after delete = %+v", model.jobs)
	}
	if _, ok := model.manager.Snapshot(second.UID); ok {
		t.Error("the deleted queued row is still tracked by the manager")
	}

	model.manager.Cancel(first.UID)
	waitManager(t, model)

	mu.Lock()
	defer mu.Unlock()
	for _, cmd := range commands {
		if strings.Contains(strings.Join(cmd, " "), "https://example.test/second") {
			t.Errorf("the deleted queued row started: %v", cmd)
		}
	}
}

func TestCancelKeyClearsTheStagingDir(t *testing.T) {
	started := make(chan struct{})
	model := newModel(t, Options{Spawn: blockingSpawn(started)})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	job := model.jobs[0]
	job.Status = format.Downloading
	model.jobs[0] = job
	if added := model.manager.Submit(job); added != 1 {
		t.Fatalf("submitted = %d, want 1", added)
	}
	<-started
	staging := model.manager.StagingDir(job.UID)

	press(model, "x")
	waitManager(t, model)

	if model.jobs[0].Status != format.Cancelled {
		t.Errorf("status = %q, want cancelled", model.jobs[0].Status)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Error("cancelling kept the staging dir")
	}
}

func TestEditorFormatChangeRedownloadsTheNewSelection(t *testing.T) {
	outDir := t.TempDir()
	var mu sync.Mutex
	var commands [][]string
	spawn := func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		mu.Lock()
		commands = append(commands, append([]string{}, cmd...))
		mu.Unlock()
		dir := downloadDirFrom(cmd)
		if dir == "" || dir == outDir {
			return nil, errors.New("download was not pointed at a staging dir")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "a.mp4"), []byte("new"), 0o644); err != nil {
			return nil, err
		}
		lines := []string{
			"[download] Destination: " + filepath.Join(dir, "a.mp4"),
			"[download] 100% of 1MiB in 00:00:01 at 1MiB/s",
		}
		return &lineProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n")}, nil
	}
	model := newModel(t, Options{OutDir: outDir, Spawn: spawn})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	uid := model.jobs[0].UID
	oldOutput := filepath.Join(outDir, "old.mp4")
	if err := os.WriteFile(oldOutput, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	model.jobs[0].Status = format.Done
	model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
	model.jobs[0].Path = oldOutput
	staging := stagedRowDir(t, model, uid)
	stale := filepath.Join(staging, "old.part")
	if err := os.WriteFile(stale, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	press(model, "e")
	editor := model.editor
	if editor == nil {
		t.Fatal("editor did not open")
	}
	editor.videoSel = indexOfFormat(editor.video, "399")
	press(model, "enter")
	if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
		t.Fatal("applying a change to a finished download should ask for confirmation")
	}
	if model.editor == nil {
		t.Fatal("editor should remain open behind the confirmation")
	}
	press(model, "y")
	waitManager(t, model)

	mu.Lock()
	spawned := len(commands)
	var got string
	if spawned > 0 {
		got = strings.Join(commands[0], " ")
	}
	mu.Unlock()
	if spawned != 1 {
		t.Fatalf("spawned %d downloads, want 1", spawned)
	}
	if !strings.Contains(got, "-f 399+140") {
		t.Errorf("the new format was not downloaded: %s", got)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("the previous staging content survived the format change")
	}
	if model.jobs[0].VideoID != "399" || model.jobs[0].AudioID != "140" {
		t.Errorf("selection = %q/%q, want 399/140", model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
	snapshot, _ := model.manager.Snapshot(uid)
	wantPath := filepath.Join(outDir, "a.mp4")
	if snapshot.Status != format.Done || snapshot.Path != wantPath {
		t.Errorf("final = %+v, want done at %q", snapshot, wantPath)
	}
	if content, err := os.ReadFile(oldOutput); err != nil || string(content) != "old" {
		t.Errorf("the previous output file was touched: %q err=%v", content, err)
	}
}

func TestEditorApplyCancelReturnsToEditorWithoutSideEffects(t *testing.T) {
	outDir := t.TempDir()
	var mu sync.Mutex
	downloads := 0
	spawn := func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		mu.Lock()
		downloads++
		mu.Unlock()
		return &yieldingProc{}, nil
	}
	model := newModel(t, Options{OutDir: outDir, Spawn: spawn})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	uid := model.jobs[0].UID
	oldOutput := filepath.Join(outDir, "old.mp4")
	if err := os.WriteFile(oldOutput, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	model.jobs[0].Status = format.Done
	model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
	model.jobs[0].Path = oldOutput
	staging := stagedRowDir(t, model, uid)
	stale := filepath.Join(staging, "old.part")
	if err := os.WriteFile(stale, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	press(model, "e")
	editor := model.editor
	if editor == nil {
		t.Fatal("editor did not open")
	}
	editor.videoSel = indexOfFormat(editor.video, "399")
	press(model, "enter")
	if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
		t.Fatal("apply on a finished download should ask for confirmation")
	}
	press(model, "esc")
	if model.confirm != nil {
		t.Fatal("esc should close the confirmation")
	}
	if model.editor == nil {
		t.Fatal("cancel should return to the editor")
	}
	if model.jobs[0].VideoID != "137" || model.jobs[0].AudioID != "140" {
		t.Errorf("selection changed after cancel: %q/%q", model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
	if model.jobs[0].Status != format.Done {
		t.Errorf("status changed after cancel: %q", model.jobs[0].Status)
	}
	if model.jobs[0].Path != oldOutput {
		t.Errorf("path changed after cancel: %q", model.jobs[0].Path)
	}
	if content, err := os.ReadFile(oldOutput); err != nil || string(content) != "old" {
		t.Errorf("output changed after cancel: %q err=%v", content, err)
	}
	if content, err := os.ReadFile(stale); err != nil || string(content) != "partial" {
		t.Errorf("staging changed after cancel: %q err=%v", content, err)
	}
	mu.Lock()
	gotDownloads := downloads
	mu.Unlock()
	if gotDownloads != 0 {
		t.Errorf("cancel spawned %d downloads", gotDownloads)
	}
	if _, tracked := model.manager.Snapshot(uid); tracked {
		t.Error("cancel should not touch the manager")
	}

	// The editor is still open; Esc closes it without applying.
	press(model, "esc")
	if model.editor != nil {
		t.Fatal("esc should close the editor")
	}
	if model.jobs[0].VideoID != "137" || model.jobs[0].AudioID != "140" {
		t.Errorf("selection changed after closing editor: %q/%q", model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
}

func TestEditorFormatChangeOnANeverDownloadedRowOnlyUpdatesSelection(t *testing.T) {
	var mu sync.Mutex
	downloads := 0
	model := newModel(t, Options{Spawn: func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		mu.Lock()
		downloads++
		mu.Unlock()
		return &yieldingProc{}, nil
	}})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"

	press(model, "e")
	editor := model.editor
	if editor == nil {
		t.Fatal("editor did not open")
	}
	editor.videoSel = indexOfFormat(editor.video, "399")
	press(model, "enter")

	if model.jobs[0].VideoID != "399" || model.jobs[0].AudioID != "140" {
		t.Errorf("selection = %q/%q, want 399/140", model.jobs[0].VideoID, model.jobs[0].AudioID)
	}
	if model.jobs[0].Status != format.Loaded {
		t.Errorf("status = %q, want loaded", model.jobs[0].Status)
	}
	mu.Lock()
	defer mu.Unlock()
	if downloads != 0 {
		t.Errorf("a never downloaded row started %d downloads", downloads)
	}
}

func TestEditorFormatChangeWhileDownloadingRestartsAfterTheOldProcessExits(t *testing.T) {
	outDir := t.TempDir()
	started := make(chan struct{})
	var mu sync.Mutex
	var commands [][]string
	spawn := func(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
		mu.Lock()
		commands = append(commands, append([]string{}, cmd...))
		index := len(commands)
		mu.Unlock()
		if index == 1 {
			return &ctxProc{ctx: ctx, started: started}, nil
		}
		dir := downloadDirFrom(cmd)
		if dir == "" || dir == outDir {
			return nil, errors.New("download was not pointed at a staging dir")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "b.mp4"), []byte("done"), 0o644); err != nil {
			return nil, err
		}
		lines := []string{
			"[download] Destination: " + filepath.Join(dir, "b.mp4"),
			"[download] 100% of 1MiB in 00:00:01 at 1MiB/s",
		}
		return &lineProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n")}, nil
	}
	model := newModel(t, Options{OutDir: outDir, Spawn: spawn})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"
	model.jobs[0].Status = format.Downloading
	job := model.jobs[0]
	if added := model.manager.Submit(job); added != 1 {
		t.Fatalf("submitted = %d, want 1", added)
	}
	<-started

	press(model, "e")
	editor := model.editor
	if editor == nil {
		t.Fatal("editor did not open")
	}
	editor.videoSel = indexOfFormat(editor.video, "399")
	press(model, "enter")
	if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
		t.Fatal("changing format while downloading should ask for confirmation")
	}
	press(model, "y")
	waitManager(t, model)

	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 2 {
		t.Fatalf("spawned %d downloads, want 2", len(commands))
	}
	if first := strings.Join(commands[0], " "); !strings.Contains(first, "-f 137+140") {
		t.Errorf("first download = %v", commands[0])
	}
	if second := strings.Join(commands[1], " "); !strings.Contains(second, "-f 399+140") {
		t.Errorf("the new format never ran: %v", commands[1])
	}
}

// recordingSpawn records each spawned download and keeps it alive until its
// context is cancelled, so a test can observe downloads in flight.
type recordingSpawn struct {
	mu       sync.Mutex
	commands [][]string
	started  chan struct{}
}

func newRecordingSpawn() *recordingSpawn {
	return &recordingSpawn{started: make(chan struct{}, 8)}
}

func (r *recordingSpawn) spawn(ctx context.Context, cmd, env []string) (ytdlp.Proc, error) {
	r.mu.Lock()
	r.commands = append(r.commands, append([]string{}, cmd...))
	r.mu.Unlock()
	r.started <- struct{}{}
	return &ctxProc{ctx: ctx, started: make(chan struct{})}, nil
}

func (r *recordingSpawn) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.commands)
}

func (r *recordingSpawn) command(index int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.commands[index], " ")
}

// applyNextUpdate consumes one manager snapshot and applies it, like the
// bubbletea loop does in the running app.
func applyNextUpdate(t *testing.T, model *Model, want format.Status) {
	t.Helper()
	select {
	case job := <-model.updates:
		model.Update(managerMsg{job: job})
		if job.Status != want {
			t.Fatalf("snapshot status = %q, want %q", job.Status, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no %q snapshot arrived (ui status %q)", want, model.jobs[0].Status)
	}
}

func TestEditorFormatChangeOnAPausedRowWaitsForDownload(t *testing.T) {
	spawn := newRecordingSpawn()
	model := newModel(t, Options{OutDir: t.TempDir(), Spawn: spawn.spawn})
	model.manager.Prefix = []string{"yt-dlp"}
	analyzedRow(t, model, "https://example.test/a")
	model.jobs[0].VideoID, model.jobs[0].AudioID = "137", "140"

	press(model, "d")
	select {
	case <-spawn.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the first download never started")
	}
	applyNextUpdate(t, model, format.Downloading)

	press(model, " ")
	waitManager(t, model)
	applyNextUpdate(t, model, format.Paused)

	staging := model.manager.StagingDir(model.jobs[0].UID)
	partial := filepath.Join(staging, "a.mp4.part")
	if err := os.WriteFile(partial, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	press(model, "e")
	editor := model.editor
	if editor == nil {
		t.Fatal("editor did not open on the paused row")
	}
	editor.videoSel = indexOfFormat(editor.video, "399")
	press(model, "enter")
	if model.confirm == nil || model.confirm.kind != confirmApplyEditor {
		t.Fatal("changing a paused download should ask for confirmation")
	}
	if model.editor == nil {
		t.Fatal("editor should remain open behind the confirmation")
	}
	press(model, "y")

	if model.jobs[0].Status != format.Loaded {
		t.Errorf("status after the format change = %q, want loaded", model.jobs[0].Status)
	}
	if _, tracked := model.manager.Snapshot(model.jobs[0].UID); tracked {
		t.Error("the manager still tracks the paused row: it would start downloading on its own")
	}
	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Error("the invalid partial survived the format change")
	}
	if got := spawn.count(); got != 1 {
		t.Fatalf("spawned %d downloads before pressing d, want 1", got)
	}
	if strings.Contains(model.notice, "Ya se está descargando") {
		t.Errorf("notice = %q", model.notice)
	}

	press(model, "d")
	select {
	case <-spawn.started:
	case <-time.After(2 * time.Second):
		t.Fatal("pressing d did not start the new selection")
	}
	if got := spawn.count(); got != 2 {
		t.Fatalf("spawned %d downloads after pressing d, want 2", got)
	}
	if second := spawn.command(1); !strings.Contains(second, "-f 399") || strings.Contains(second, "-f 137") {
		t.Errorf("the new format never ran: %s", second)
	}
	if strings.Contains(model.notice, "Ya se está descargando") {
		t.Errorf("notice after d = %q", model.notice)
	}

	model.manager.KillAll()
	waitManager(t, model)
}

func TestSubtitleStageOpensAfterAudioSelectionAndFiltersLangs(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.subtitlesEnabled = true
	model.subtitleLangs = "es,en"
	model.subtitleMode = "sidecar"
	result := fixtureResult("A video")
	result.Info.Subtitles = map[string][]format.SubtitleFormat{
		"en": {{Ext: "vtt", Name: "English"}},
		"es": {{Ext: "vtt", Name: "Español"}},
		"fr": {{Ext: "vtt", Name: "Français"}},
	}
	analyzedRowWith(t, model, "https://example.test/a", result)
	press(model, "right")
	model.fmtCursor = indexOfFormat(model.visible, "137")
	press(model, "enter") // pick video -> stage audio
	model.fmtCursor = indexOfFormat(model.visible, "140")
	press(model, "enter") // pick audio -> should open subtitle stage

	if model.stage != stageSubtitle {
		t.Fatalf("stage = %v, want subtitle stage", model.stage)
	}
	if model.editor != nil {
		t.Fatal("subtitle selection should stay in main panel, not open modal editor")
	}
	got := make([]string, 0, len(model.visibleSubs))
	for _, sub := range model.visibleSubs {
		got = append(got, sub.Lang)
	}
	want := []string{"en", "es"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("subtitle langs = %v, want %v", got, want)
	}

	press(model, "down") // move from (none) to first subtitle
	press(model, "enter")
	if model.jobs[0].SubtitleLang != "en" {
		t.Fatalf("subtitle lang = %q, want en", model.jobs[0].SubtitleLang)
	}
}

func TestSubtitlePickerWarnsWhenNoSubtitlesAvailable(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.subtitlesEnabled = true
	result := fixtureResult("A video")
	// no subtitles in result
	analyzedRowWith(t, model, "https://example.test/a", result)
	press(model, "right")
	model.fmtCursor = indexOfFormat(model.visible, "137")
	press(model, "enter") // pick video
	model.fmtCursor = indexOfFormat(model.visible, "140")
	press(model, "enter") // pick audio -> should warn, not open picker

	if model.editor != nil {
		t.Fatalf("expected no subtitle editor when there are no subtitles, got side %d", model.editor.side)
	}
	if !strings.Contains(strings.ToLower(model.notice), "subt") {
		t.Fatalf("notice = %q, want subtitle warning", model.notice)
	}
}

func TestSubtitlePickerWarnsWhenNoSubtitlesMatchFilter(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.subtitlesEnabled = true
	model.subtitleLangs = "es"
	result := fixtureResult("A video")
	result.Info.Subtitles = map[string][]format.SubtitleFormat{
		"en": {{Ext: "vtt", Name: "English"}},
		"fr": {{Ext: "vtt", Name: "Français"}},
	}
	analyzedRowWith(t, model, "https://example.test/a", result)
	press(model, "right")
	model.fmtCursor = indexOfFormat(model.visible, "137")
	press(model, "enter")
	model.fmtCursor = indexOfFormat(model.visible, "140")
	press(model, "enter")

	if model.editor != nil {
		t.Fatalf("expected no subtitle editor when filter matches no subtitles")
	}
	if !strings.Contains(strings.ToLower(model.notice), "subt") {
		t.Fatalf("notice = %q, want subtitle warning", model.notice)
	}
}

func TestSubtitlePickerUnchangedWhenSubtitlesDisabled(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.subtitlesEnabled = false
	result := fixtureResult("A video")
	// no subtitles; but subtitles disabled so no warning
	analyzedRowWith(t, model, "https://example.test/a", result)
	press(model, "right")
	model.fmtCursor = indexOfFormat(model.visible, "137")
	press(model, "enter")
	model.fmtCursor = indexOfFormat(model.visible, "140")
	press(model, "enter")

	if model.editor != nil {
		t.Fatal("expected no editor when subtitles disabled")
	}
	if strings.Contains(strings.ToLower(model.notice), "no hay subt") {
		t.Fatalf("unexpected subtitle warning when disabled: %q", model.notice)
	}
}

func TestEditorWarnsWhenTabbingToEmptySubtitleSide(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.subtitlesEnabled = true
	result := fixtureResult("A video")
	// no subtitles available
	analyzedRowWith(t, model, "https://example.test/a", result)

	model.startEdit()
	if model.editor == nil {
		t.Fatal("expected editor to open")
	}
	press(model, "tab") // audio
	press(model, "tab") // subtitle side

	if model.editor.side != editorSideSubtitle {
		t.Fatalf("editor side = %d, want subtitle side", model.editor.side)
	}
	if !strings.Contains(strings.ToLower(model.notice), "subt") {
		t.Fatalf("notice = %q, want subtitle warning", model.notice)
	}
}
