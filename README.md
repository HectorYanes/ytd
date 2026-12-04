# ytd

A queue TUI for [yt-dlp](https://github.com/yt-dlp/yt-dlp): paste URLs, pick the
exact video and audio streams, and watch several downloads at once.

It is a single Go binary. It downloads its own `yt-dlp` and `deno` into a cache
directory, and it merges the usual MP4 video+audio pair itself, so it needs no
`ffmpeg` for the common case. Installing from source requires Go 1.26.5+.

```
┌ ytd — yt-dlp queue                                    out ~/Downloads
│ › paste a URL (or several, space separated) and press Enter
│ #  título                  calidad       audio        estado        tamaño
│ 1  Big Buck Bunny 60fps    1080p60 · av1 opus 160k    descargando (42%)  4.1M
│
│ 2160p60 · av1 · video-only
│ 1080p60 · av1 · video-only
│ 1080p   · h264 · video-only
│ audio   · opus · audio-only
│
│ / filter…                              kind:all ext:mp4 sized:false hls:true
│ sel id    kind   res      vcodec acodec hdr fps br     size    ext  src note
│ V   399   video  1080p60  av1    —      —   60  3.0M   —       mp4  —   —
│ A   251   audio  audio    —      opus   —   —   160k   —       webm —   —
│
│ Big Buck Bunny · calidad: 1080p60 · av1 · audio: opus 160k · -f 399+251
```

## Install

The installers download the current source, build `ytd`, and install it. They
require Go 1.26.5+ and an internet connection. The app downloads and updates its
own `yt-dlp` and `deno`. `ffmpeg` is optional: ytd remuxes MP4 h264/h265/av1
video with AAC audio on its own. Install it only for WebM/MKV pairs or for
metadata and thumbnail embedding.

### Linux and macOS

Run in Bash:

```sh
curl -fsSL https://raw.githubusercontent.com/HectorYanes/ytd/main/install.sh | bash
```

### Windows

Run in PowerShell:

```powershell
$installer = curl.exe -fsSL https://raw.githubusercontent.com/HectorYanes/ytd/main/install.ps1
if ($LASTEXITCODE -ne 0) { throw "Could not download the ytd installer." }
Invoke-Expression ($installer -join "`n")
```

The Windows installer puts `ytd.exe` in `%LOCALAPPDATA%\ytd\bin` and adds that
directory to the user `PATH`. On Linux and macOS, the installer puts `ytd` in
`~/.local/bin` by default and prints a PATH instruction if needed. Both
installers can also be run from a source checkout with `./install.sh` or
`.\install.ps1`; they build the checkout instead of downloading it.

Prebuilt binaries can also be used when available on the
[releases page](https://github.com/HectorYanes/ytd/releases).

## First run

```sh
ytd                          # empty queue
ytd URL [URL ...]            # queue these on start
ytd -o ~/Videos -j 2 URL     # other output dir, two parallel downloads
ytd --check                  # environment report, no TUI
ytd --update                 # refresh the managed yt-dlp and deno
```

`--check` prints the version, the resolved yt-dlp (with its version), ffmpeg,
the JavaScript runtime, the yt-dlp config it found, the merge container and the
output directory. It exits non-zero when yt-dlp is missing; ffmpeg is optional.

## Keys

| key | action |
| --- | --- |
| `Enter` (URL bar) | queue every URL in the bar |
| `↓` / `Tab` | leave the URL bar, enter the queue |
| `↑` `↓` `k` `j` | move through the queue |
| `e` | analyze the row; on an analyzed row, edit its streams |
| `v` / `a` | take the explorer's current row as video / audio-only |
| `d` | download the focused row |
| `s` | download every loaded, failed or cancelled row |
| `x` | cancel the focused download |
| `delete` | remove the row (cancelling it if needed) |
| `c` | show only streams compatible with the merge container |
| `r` | reset the choice to the recommended streams |
| `f` | filter the explorer (`1080`, `av1`, `opus`, `muxed`…) |
| `i` / `o` / `h` / `p` | cycle kind, cycle ext, toggle HLS, only sized |
| `l` | show or hide the log |
| `q` | quit (`Ctrl+C` works everywhere) |

In the editor: `Tab` switches video/audio, `↑↓` move, `i` reveals incompatible
streams, `Enter` applies, `Esc` cancels.

## How it works

- **Analysis is lazy and flat.** A URL is analyzed with `yt-dlp -J
  --flat-playlist`; a playlist becomes one row per entry and each row is
  analyzed only when you ask for it.
- **Your yt-dlp config wins.** `ytd` passes no `-f` unless you chose streams, so
  `~/.config/yt-dlp/config` decides; `-P home:<outdir>` still overrides
  `--paths`. The merge container (`--merge-output-format`) is read from that
  config and drives the compatibility matrix: `mp4` accepts h264/h265/av1 with
  aac/mp3/ac3/eac3/alac, `webm` takes vp8/vp9/av1 with opus/vorbis, and `mkv`
  takes anything.
- **The merge is usually Go, not ffmpeg.** When the chosen pair is an MP4
  video-only stream (h264, h265 or av1) plus an AAC audio-only stream, ytd
  downloads each with `-f <id>` and remuxes them into a progressive MP4 itself.
  Any other pair, an MKV/WebM container, or metadata/thumbnail embedding still
  goes through yt-dlp's own ffmpeg merge. With no ffmpeg installed, or with
  `YTD_NATIVE_MERGE=1`, ytd picks a muxable pair by default and reports a clear
  error if you force an unsupported one instead of leaving a partial file.
- **Binaries are managed.** The first run downloads yt-dlp and deno into
  `<cache>/ytd/bin` (`~/.cache/ytd/bin` on Linux, `~/Library/Caches/...` on
  macOS, `%LOCALAPPDATA%` on Windows) and verifies the published checksums.
  `YTD_YTDLP=/path/to/yt-dlp` and a `yt-dlp` already on `PATH` take precedence.
  For a portable copy, put `yt-dlp` (and `deno`, and `ffmpeg` if you want one)
  beside the `ytd` executable: ytd also searches its own directory.

## Troubleshooting

- **No formats listed for a YouTube URL** — YouTube needs a JavaScript runtime
  to expose formats at all. The app warns at startup; `ytd --update` installs
  `deno`. Without it, even `-f 18` fails with `Requested format is not available`.
- **`ERROR: failed to read from keyring`** — yt-dlp's cookie backend could not
  reach the secret store. Downloads usually still work; unlock the keyring or
  drop `--cookies-from-browser` from the config if it keeps failing.
- **A merge falls back to re-encoding** — one of the two streams is not
  compatible with `--merge-output-format`. The explorer marks those rows and the
  editor flags them; `c` shows only compatible ones.
- **`--check` says yt-dlp is missing** — run `ytd --update`, or install yt-dlp
  yourself and set `YTD_YTDLP`.
- **`ffmpeg is not installed` on a WebM or MKV row** — the Go muxer only joins
  MP4 h264/h265/av1 with AAC. Pick an MP4/AAC pair (the `c` filter shows
  compatible streams), or install ffmpeg. `YTD_NATIVE_MERGE=1` forces the Go
  muxer even when ffmpeg exists, which skips metadata and thumbnail embedding.

## Development

```sh
go test ./...            # unit and program tests, no network
YTD_E2E=1 go test ./...  # adds the real YouTube probes
go vet ./... && gofmt -l .
```

Layout: `internal/format` (the domain model: formats, filters, compatibility,
selection, job), `internal/ytdlp` (the yt-dlp boundary: resolution, config,
progress, verified downloads, analysis, download pool), `internal/remux` (the
pure-Go MP4 muxer), `internal/ui` (bubbletea model, view and editor), `cmd/ytd`
(flags).

## License

MIT — see `LICENSE`.
