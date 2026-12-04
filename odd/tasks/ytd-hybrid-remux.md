# ytd — hybrid remux (ffmpeg-free merge)

Objective: implement option (b): keep yt-dlp as the extraction process, remove
ffmpeg from the common merge path with a pure-Go MP4 remux, and ship a
self-contained bundle (yt-dlp + JS runtime) so a release needs no separate
install.
Branch: `feat/hybrid-remux`. Delivery: `single-pr`. Runner: `go test ./...`

## Specs

- **S1**. The user's request, verbatim: "Saca una rama a partir de main e
  implementemos el b". Scope is the hybrid option described in the same
  conversation: yt-dlp stays, ffmpeg leaves the common path.
- **S2**. yt-dlp stays a subprocess. There is no Go library port; it remains
  the only extraction engine (cookies, extractors, JS challenge).
- **S3**. When the chosen pair is a video-only MP4 stream plus an audio-only
  stream, the merge is done in Go and produces a progressive MP4 that decodes
  cleanly with both tracks. No ffmpeg process is started.
- **S4**. ffmpeg is optional: it is only used when the pair is incompatible
  with the target container, for metadata/thumbnail embedding, or for a
  container the pure-Go muxer does not cover (MKV). When it is needed and
  missing, the row fails with a clear message instead of a silent partial file.
  Because a machine without ffmpeg on PATH may still have `--ffmpeg-location`
  in its yt-dlp config, that location also counts as "ffmpeg available".
- **S5**. On the hybrid path yt-dlp must not run any ffmpeg postprocessor:
  the invocation carries `--fixup never`, `--no-embed-metadata`,
  `--no-embed-thumbnail`, `--no-embed-subs` and `--no-exec`,
  which override the matching options from the user's config. Every one of
  those flags must exist in the yt-dlp the app actually runs: an unknown flag
  makes it print its usage and exit 2. The user's config
  still supplies cookies, output template and paths. The classic path is kept
  whenever ffmpeg exists, so embedding behavior is unchanged for those users.
- **S6**. Progress covers both downloads; cancel kills the active run; a
  failed or cancelled hybrid job removes its temporary files.
- **S7**. A portable copy works from one directory: yt-dlp (and optionally deno
  and ffmpeg) beside the ytd executable. Resolution order is `YTD_YTDLP` →
  `PATH` → managed cache → bundle, so `ytd --update` can upgrade a bundle. The
  release artifact is that directory/archive, not a binary with the tools
  embedded. Measured on Linux: about 104 MB on disk (deno alone is 92 MB) and
  about 47 MB as a `.tar.gz`.
- **S8**. No regression: single-stream (muxed) downloads still let yt-dlp do
  the work, playlists keep expanding, queue persistence keeps working, and the
  existing suite stays green. When ffmpeg is absent, or the pure-Go muxer is
  forced with `YTD_NATIVE_MERGE`, the UI's default pair
  prefers a muxable MP4/AAC combination so the common download still works.

## Tasks

- T1 done — `internal/remux`: merge two fragmented MP4s into a progressive MP4;
  unit tests with synthetic fragments plus a real 1080p h264+AAC probe.
- T2 done — `NeutralDownloadCommand` / `StreamCommand` with the postprocessor
  guards; `ParseFFmpegLocation` and `DetectFFmpeg`.
- T3 done — manager `hybridDownload`: two runs, size-weighted progress, merge in
  Go, intermediate cleanup on success, failure and cancel.
- T4 done — `Job.NativeMP4Merge`, `DefaultMP4Selection`, classic-path fallback,
  explicit error, UI/log messages.
- T5 done — bundle resolution beside the executable, `RuntimeDirs`, JS runtime
  detection in `--check` and the UI, `--update` path.
- T6 done — README and troubleshooting updated.

## Log

- **L1** (original request, verbatim): "Saca una rama a partir de main e
  implementemos el b".
- **L2** decision: hybrid gating. Take the Go muxer only when ffmpeg is absent
  (or `YTD_NATIVE_MERGE` is set) and the pair is MP4 h264/h265/av1 + AAC;
  every other case keeps yt-dlp's classic merge. This keeps existing ffmpeg
  users on exactly their old behavior (metadata and thumbnail embedding
  included).
- **L3** evidence: `MergeMP4` on real yt-dlp DASH output (137 video + 140 audio)
  produced an 84,348,607-byte progressive MP4: ffprobe reads h264 1920x1080 plus
  aac 44100 Hz stereo, duration 213.09 s, and `ffmpeg -f null -` decodes with
  exit 0.
- **L4** decision: no bundle embedding. The chosen option (b) is the portable
  bundle, so ytd searches its own directory for yt-dlp/deno instead of growing
  the Go binary; no new release pipeline was invented. The first estimate was
  62–70 MB; the real Linux set is about 104 MB on disk and 47 MB compressed,
  because the current deno build is 92 MB.
- **L5** decision: without ffmpeg the UI default is `DefaultMP4Selection`, so a
  YouTube 4K row defaults to AV1 MP4 + AAC instead of AV1 + Opus, which the Go
  muxer cannot join. An explicit incompatible choice still fails loudly.
- **L6** bugfix: the neutral flag list included `--no-remux-video`, which the
  resolved yt-dlp does not define. It printed its usage and exited 2, so every
  hybrid download failed before the first byte. Removed it and added an opt-in
  guard, `TestNeutralFlagsExistInTheResolvedYtDlp`, which checks each neutral
  flag against the `--help` of the binary on this machine.
- **L7** bugfix: with `YTD_NATIVE_MERGE` set on a machine that has ffmpeg, the
  default pair stayed AV1+Opus and the forced Go path was silently skipped.
  `defaultSelection` now uses `DefaultMP4Selection` when the muxer is forced,
  and the UI logs that metadata/thumbnail embedding is skipped.
- **L8** evidence: `TestHybridDownloadRealURL` (`YTD_E2E=1`) ran the whole path
  against a tiny public video — 28.4 s, muxable pair 133+140, ffprobe reads
  video and audio from the merged file, and the temp dir holds only the final
  MP4. This is the live run that the earlier unit-only evidence was missing.
