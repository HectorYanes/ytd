// Package remux joins the separate video and audio streams yt-dlp downloads
// into one progressive MP4, without invoking ffmpeg.
package remux

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Eyevinn/mp4ff/mp4"
)

// ErrUnsupportedLayout reports an input the merge cannot copy safely, such as a
// fragment that references absolute file offsets. Callers should fall back to
// yt-dlp's classic ffmpeg merge instead of producing a broken file.
var ErrUnsupportedLayout = errors.New("remux: unsupported MP4 layout")

// MergeMP4 merges a video-only and an audio-only fragmented MP4 (or M4A) into
// one progressive MP4 written to outPath.
//
// Both inputs must be single-track, fragmented MP4 files as produced by yt-dlp
// from DASH streams. The video track becomes track 1 and the audio track track
// 2. The result is defragmented so ordinary players can seek it.
func MergeMP4(videoPath, audioPath, outPath string) error {
	video, err := readInit(videoPath)
	if err != nil {
		return fmt.Errorf("video: %w", err)
	}
	defer video.file.Close()

	audio, err := readInit(audioPath)
	if err != nil {
		return fmt.Errorf("audio: %w", err)
	}
	defer audio.file.Close()

	if !video.complete() || !audio.complete() {
		return fmt.Errorf("%w: missing movie, track or track defaults", ErrUnsupportedLayout)
	}

	videoID := video.trak.Tkhd.TrackID
	if videoID == 0 {
		videoID = 1
	}
	audioID := videoID + 1
	movieTimescale := video.moov.Mvhd.Timescale

	audioDuration := rescale(audio.trak.Tkhd.Duration, audio.moov.Mvhd.Timescale, movieTimescale)
	audio.trak.Tkhd.TrackID = audioID
	audio.trak.Tkhd.Duration = audioDuration

	mvhd := video.moov.Mvhd
	if audioDuration > mvhd.Duration {
		mvhd.Duration = audioDuration
	}
	mvhd.NextTrackID = audioID + 1

	mvex := mp4.NewMvexBox()
	videoTrex := video.moov.Mvex.Trex
	videoTrex.TrackID = videoID
	mvex.AddChild(videoTrex)
	audioTrex := audio.moov.Mvex.Trex
	audioTrex.TrackID = audioID
	mvex.AddChild(audioTrex)

	moov := mp4.NewMoovBox()
	moov.AddChild(mvhd)
	moov.AddChild(video.trak)
	moov.AddChild(audio.trak)
	moov.AddChild(mvex)

	combined, err := os.CreateTemp("", "ytd-combined-*.mp4")
	if err != nil {
		return err
	}
	combinedPath := combined.Name()
	defer os.Remove(combinedPath)

	ftyp := mp4.NewFtyp("isom", 512, []string{"isom", "iso2", "mp41"})
	if err := encodeAll(combined, ftyp, moov); err != nil {
		combined.Close()
		return err
	}

	sequence, err := copyFragments(combined, video.file, video.firstFragment, videoID, 0)
	if err != nil {
		combined.Close()
		return fmt.Errorf("video fragments: %w", err)
	}
	if _, err := copyFragments(combined, audio.file, audio.firstFragment, audioID, sequence); err != nil {
		combined.Close()
		return fmt.Errorf("audio fragments: %w", err)
	}
	if err := combined.Close(); err != nil {
		return err
	}

	return defragment(combinedPath, outPath)
}

func encodeAll(w io.Writer, boxes ...mp4.Box) error {
	for _, box := range boxes {
		if err := box.Encode(w); err != nil {
			return err
		}
	}
	return nil
}

// initFile is the parsed prefix of one fragmented MP4: its ftyp, its single
// track, and the offset where the first fragment starts.
type initFile struct {
	file          *os.File
	moov          *mp4.MoovBox
	trak          *mp4.TrakBox
	firstFragment int64
}

// complete reports whether every box the merge reads is present.
func (f *initFile) complete() bool {
	return f.moov != nil && f.moov.Mvhd != nil && f.moov.Mvex != nil &&
		f.moov.Mvex.Trex != nil && f.trak != nil && f.trak.Tkhd != nil
}

// readInit reads boxes until the first moof, returning the file at the start of
// that moof. Callers seek to firstFragment before copying.
func readInit(path string) (*initFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	offset := int64(0)
	var moov *mp4.MoovBox
	for {
		start := offset
		header, err := mp4.DecodeHeader(file)
		if err != nil {
			file.Close()
			if err == io.EOF {
				return nil, fmt.Errorf("%w: no fragments found", ErrUnsupportedLayout)
			}
			return nil, err
		}
		offset += int64(header.Size)
		switch header.Name {
		case "moov":
			box, err := mp4.DecodeBoxBody(uint64(start), header, file)
			if err != nil {
				file.Close()
				return nil, err
			}
			moov, _ = box.(*mp4.MoovBox)
		case "moof":
			if moov == nil || moov.Trak == nil || moov.Mvex == nil || moov.Mvex.Trex == nil {
				file.Close()
				return nil, fmt.Errorf("%w: incomplete init segment", ErrUnsupportedLayout)
			}
			return &initFile{file: file, moov: moov, trak: moov.Trak, firstFragment: start}, nil
		default:
			body := int64(header.Size) - int64(header.Hdrlen)
			if _, err := io.CopyN(io.Discard, file, body); err != nil {
				file.Close()
				return nil, err
			}
		}
	}
}

// copyFragments copies moof/mdat pairs from src to dst, renumbering the movie
// fragment sequence and rewriting the track id. It returns the last sequence
// number used.
func copyFragments(dst io.Writer, src *os.File, start int64, trackID, sequence uint32) (uint32, error) {
	if _, err := src.Seek(start, io.SeekStart); err != nil {
		return sequence, err
	}
	for {
		header, err := mp4.DecodeHeader(src)
		if err == io.EOF {
			return sequence, nil
		}
		if err != nil {
			return sequence, err
		}
		body := int64(header.Size) - int64(header.Hdrlen)
		switch header.Name {
		case "moof":
			box, err := mp4.DecodeBoxBody(0, header, src)
			if err != nil {
				return sequence, err
			}
			moof, ok := box.(*mp4.MoofBox)
			if !ok {
				return sequence, fmt.Errorf("%w: unexpected moof", ErrUnsupportedLayout)
			}
			sequence++
			moof.Mfhd.SequenceNumber = sequence
			for _, traf := range moof.Trafs {
				if traf.Tfhd == nil {
					return sequence, fmt.Errorf("%w: fragment without tfhd", ErrUnsupportedLayout)
				}
				if traf.Tfhd.Flags&0x000001 != 0 {
					return sequence, fmt.Errorf("%w: absolute data offset", ErrUnsupportedLayout)
				}
				traf.Tfhd.TrackID = trackID
			}
			if err := moof.Encode(dst); err != nil {
				return sequence, err
			}
		case "mdat":
			if err := mp4.EncodeHeaderWithSize("mdat", header.Size, header.Hdrlen == 16, dst); err != nil {
				return sequence, err
			}
			if _, err := io.CopyN(dst, src, body); err != nil {
				return sequence, err
			}
		default:
			if _, err := io.CopyN(io.Discard, src, body); err != nil {
				return sequence, err
			}
		}
	}
}

func defragment(combinedPath, outPath string) error {
	source, err := os.Open(combinedPath)
	if err != nil {
		return err
	}
	defer source.Close()

	file, err := mp4.DecodeFile(source, mp4.WithDecodeMode(mp4.DecModeLazyMdat))
	if err != nil {
		return fmt.Errorf("decode combined: %w", err)
	}

	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	if err := mp4.Defragment(file, source, out); err != nil {
		out.Close()
		os.Remove(outPath)
		return fmt.Errorf("defragment: %w", err)
	}
	return out.Close()
}

func rescale(value uint64, from, to uint32) uint64 {
	if from == 0 || from == to {
		return value
	}
	return value * uint64(to) / uint64(from)
}
