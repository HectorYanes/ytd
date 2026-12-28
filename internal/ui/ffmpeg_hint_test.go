package ui

import (
	"strings"
	"testing"

	"ytd/internal/format"
)

func TestNeedsFFmpeg(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.ffmpeg = ""

	webm := &format.Job{VideoID: "247", AudioID: "251", Formats: fixtureFormats()}
	if !model.needsFFmpeg(webm) {
		t.Error("a WebM video + Opus audio pair needs ffmpeg")
	}
	mp4 := &format.Job{VideoID: "137", AudioID: "140", Formats: fixtureFormats()}
	if model.needsFFmpeg(mp4) {
		t.Error("an MP4 + AAC pair merges in Go")
	}
	muxed := &format.Job{VideoID: "18", Formats: fixtureFormats()}
	if model.needsFFmpeg(muxed) {
		t.Error("a muxed stream carries its own audio and needs no merge")
	}

	model.ffmpeg = "/usr/bin/ffmpeg"
	if model.needsFFmpeg(webm) {
		t.Error("with ffmpeg available nothing is blocked")
	}
}

func TestDownloadBlocksWebMPairWithoutFFmpeg(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.ffmpeg = ""
	analyzedRow(t, model, "https://example.test/a")

	job := &model.jobs[0]
	job.VideoID = "247"
	job.AudioID = "251"
	model.showLog = false

	model.download()

	if !strings.Contains(model.notice, "ffmpeg") || !strings.Contains(model.notice, "Ajustes") {
		t.Errorf("notice = %q, want it to point at Ajustes and ffmpeg", model.notice)
	}
	if model.showLog {
		t.Error("a blocked download should not open the log")
	}
}

func TestEditorWarnsAboutMissingFFmpeg(t *testing.T) {
	model := newModel(t, Options{MergeFormat: "mp4"})
	model.ffmpeg = ""
	analyzedRow(t, model, "https://example.test/a")

	model.editor = newEditor(model.jobs[0], model.mergeFormat, false, "")
	model.editor.showBad = true
	model.editor.rebuild()
	for index, candidate := range model.editor.video {
		if candidate.ID == "247" {
			model.editor.videoSel = index
		}
	}
	for index, candidate := range model.editor.audio {
		if candidate.ID == "251" {
			model.editor.audioSel = index
		}
	}

	view := model.editorView()
	if !strings.Contains(view, "Ajustes") || !strings.Contains(view, "ffmpeg") {
		t.Errorf("editor should warn that the pair needs ffmpeg:\n%s", view)
	}
}
