package remux

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Eyevinn/mp4ff/mp4"
)

// fragmented builds a single-track fragmented MP4 the way a DASH init plus a
// few media fragments looks: ftyp+moov followed by moof/mdat pairs.
func fragmented(t *testing.T, mediaType string, timescale uint32) []byte {
	t.Helper()
	init := mp4.CreateEmptyInit()
	trak := init.AddEmptyTrack(timescale, mediaType, "und")
	if mediaType == "video" {
		trak.Tkhd.Width = 1280 << 16
		trak.Tkhd.Height = 720 << 16
	}

	var buffer bytes.Buffer
	if err := init.Encode(&buffer); err != nil {
		t.Fatalf("encode init: %v", err)
	}
	for sequence := uint32(1); sequence <= 3; sequence++ {
		fragment, err := mp4.CreateFragment(sequence, trak.Tkhd.TrackID)
		if err != nil {
			t.Fatalf("create fragment: %v", err)
		}
		fragment.AddFullSample(mp4.FullSample{
			Sample:     mp4.Sample{Flags: 0, Dur: 1000, Size: 4},
			DecodeTime: uint64(sequence-1) * 1000,
			Data:       []byte{byte(sequence), 2, 3, 4},
		})
		var encoded bytes.Buffer
		if err := fragment.Encode(&encoded); err != nil {
			t.Fatalf("encode fragment: %v", err)
		}
		buffer.Write(encoded.Bytes())
	}
	return buffer.Bytes()
}

func writeFixture(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMergeMP4JoinsVideoAndAudio(t *testing.T) {
	dir := t.TempDir()
	video := writeFixture(t, dir, "video.mp4", fragmented(t, "video", 30000))
	audio := writeFixture(t, dir, "audio.m4a", fragmented(t, "audio", 48000))
	out := filepath.Join(dir, "merged.mp4")

	if err := MergeMP4(video, audio, out); err != nil {
		t.Fatalf("merge: %v", err)
	}

	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoded, err := mp4.DecodeFile(file)
	if err != nil {
		t.Fatalf("decode merged: %v", err)
	}
	if len(decoded.Moov.Traks) != 2 {
		t.Fatalf("tracks = %d, want 2", len(decoded.Moov.Traks))
	}
	handler := func(index int) string { return decoded.Moov.Traks[index].Mdia.Hdlr.HandlerType }
	if handler(0) != "vide" || handler(1) != "soun" {
		t.Errorf("handlers = %q, %q, want vide, soun", handler(0), handler(1))
	}
	if got := decoded.Moov.Traks[0].Tkhd.TrackID; got != 1 {
		t.Errorf("video track id = %d, want 1", got)
	}
	if got := decoded.Moov.Traks[1].Tkhd.TrackID; got != 2 {
		t.Errorf("audio track id = %d, want 2", got)
	}
	if got := decoded.Moov.Mvhd.NextTrackID; got != 3 {
		t.Errorf("next track id = %d, want 3", got)
	}
	if len(decoded.Segments) != 0 {
		t.Errorf("merged file is still fragmented: %d segments", len(decoded.Segments))
	}
}

func TestMergeMP4RejectsInputWithoutFragments(t *testing.T) {
	dir := t.TempDir()
	// An init segment alone has no moof, so it is a progressive file we do not
	// need to merge and must not pretend to handle.
	init := mp4.CreateEmptyInit()
	init.AddEmptyTrack(30000, "video", "und")
	var raw bytes.Buffer
	if err := init.Encode(&raw); err != nil {
		t.Fatal(err)
	}
	video := writeFixture(t, dir, "video.mp4", raw.Bytes())
	audio := writeFixture(t, dir, "audio.m4a", fragmented(t, "audio", 48000))
	out := filepath.Join(dir, "merged.mp4")

	err := MergeMP4(video, audio, out)
	if !errors.Is(err, ErrUnsupportedLayout) {
		t.Fatalf("err = %v, want ErrUnsupportedLayout", err)
	}
	if _, statErr := os.Stat(out); statErr == nil {
		t.Error("a rejected merge must not leave an output file")
	}
}
