# ytd

A queue TUI for [yt-dlp](https://github.com/yt-dlp/yt-dlp): paste URLs, pick the
exact video and audio streams, and watch several downloads at once.

It is a single Go binary. It downloads its own `yt-dlp` and `deno` into a cache
directory, and it merges the usual MP4 video+audio pair itself, so it needs no
`ffmpeg` for the common case. A downloaded `ytd.exe` needs no Go; building from
source requires Go 1.26.5+.

```
┌ ytd — yt-dlp queue                                    out ~/Downloads
│ › paste a URL (or several, space separated) and press Enter
│ #  título               calidad             audio     estado        vel.   eta    tamaño
│ 1  Big Buck Bunny 60fps 1920 x 1080 · av1 opus 160k ███░░░ 42%   3.2MiB 00:42  4.1M
│
│ videos · 3
│ sel res         vcodec fps  br    size
│ V   399         1920 x 1080 av1  60   3.0M  —
│     137         1920 x 1080 h264 30   4.4M  —
│
│ muxed · 1
│ sel res         vcodec acodec fps  br    size
│     18          640 x 360   h264   aac  30   700k  —
```

## Install

### Bundle (ytd + yt-dlp + deno)

Each release ships `ytd-<os>-<arch>-bundle.zip` with `ytd`, `yt-dlp` and `deno`
side by side. Unzip it, run `ytd`, and nothing is downloaded on first use: ytd
finds both binaries beside itself.

Windows: unzip `ytd-windows-amd64-bundle.zip` anywhere and double-click `ytd.exe`.
SmartScreen may warn because the binary is unsigned: `More info` → `Run anyway`.

Linux: unzip `ytd-linux-amd64-bundle.zip` (about 52 MB, or the arm64 one), then:

```sh
unzip ytd-linux-amd64-bundle.zip -d ytd
./ytd/ytd
```

The bundled `yt-dlp` is the 3 MB Python zipapp, so Linux needs `python3`; on
Windows it is the self-contained `yt-dlp.exe`. ffmpeg is not bundled: it stays
an optional complement in `Ajustes → Complementos` (see below).

### Single binary

If you would rather keep one file, download `ytd-windows-amd64.exe` (or
`ytd-linux-amd64` / `ytd-linux-arm64`) from the same
[releases page](https://github.com/HectorYanes/ytd/releases) instead. On the
first run it downloads `yt-dlp` and `deno` (if they are not already on `PATH`)
into the cache — `%LOCALAPPDATA%\ytd\bin` on Windows, `~/.cache/ytd/bin` on
Linux — about 65 MB on Windows and 43 MB on Linux, checksums verified, and then
opens the queue. Later runs start immediately.

### Installer

Linux and Windows install ytd into its own application directory, next to the
`yt-dlp` and `deno` it needs — ytd looks for both beside its own executable:

| | application directory |
|---|---|
| Linux | `~/.local/opt/ytd` (`PREFIX=/usr/local` gives `/usr/local/opt/ytd`) |
| Windows | `%LOCALAPPDATA%\Programs\ytd` |

Both download the prebuilt bundle for your architecture, so Go is not needed
and nothing is downloaded on the first run. macOS has no bundle yet: its
installer builds from source and needs Go 1.26.5+.

Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/HectorYanes/ytd/main/install.sh | bash
```

Windows (PowerShell):

```powershell
$installer = curl.exe -fsSL https://raw.githubusercontent.com/HectorYanes/ytd/main/install.ps1
if ($LASTEXITCODE -ne 0) { throw "Could not download the ytd installer." }
Invoke-Expression ($installer -join "`n")
```

The Linux installer symlinks `ytd` into `~/.local/bin` and adds that directory
to your shell profile (`~/.bashrc`, `~/.zshrc` or `~/.config/fish/config.fish`)
only when it is not already on `PATH`, so `ytd` is reachable from any terminal
while `yt-dlp` and `deno` stay out of the way. The Windows installer puts the
application directory itself on the user `PATH`, so `ytd` works from any
terminal there too. Run either installer from a source checkout
(`./install.sh` or `.\install.ps1`) to build that checkout instead of
downloading, and set `YTD_HOME` to install into a different directory.

## First run

```sh
ytd                          # empty queue
ytd URL [URL ...]            # queue these on start
ytd -o ~/Videos -j 2 URL     # other output dir, two parallel downloads
ytd --check                  # environment report, no TUI
ytd --update                 # install the managed yt-dlp and deno when missing
ytd --no-mouse --no-bell     # disable mouse capture and terminal alerts
```

`--check` prints the version, the resolved yt-dlp (with its version), ffmpeg and
where it came from, the JavaScript runtime, the yt-dlp config it found, the merge
container and the output directory. It exits non-zero when yt-dlp is missing;
ffmpeg is optional.

Terminal modes are opt-outable: `--no-mouse` disables mouse capture,
`--no-alt-screen` keeps output in the normal screen buffer, and `--no-bell`
suppresses the bell/desktop notification when a batch finishes. The same
defaults can be set with `YTD_NO_MOUSE`, `YTD_NO_ALT_SCREEN`, and `YTD_NO_BELL`
(`1`, `true`, `yes`, or `on`).

## Keys

| key | action |
| --- | --- |
| `Enter` (URL bar) | queue every URL in the bar |
| `Enter` (queue row) | open the format explorer; on a `completado` row, open its output folder |
| `Enter` (explorer) | pick the selected video/audio format |
| `y` | copy the path of a `completado` row |
| `Ctrl+V` | paste the clipboard into the focused field (URL bar, filter or output folder) |
| `Tab` / `Shift+Tab` | move focus between panels |
| `↑` `↓` `k` `j` | move through the queue or a list |
| `PgUp` `PgDn` | move by page |
| `Home` `End` `g` `G` | jump to start/end |
| `←` / `Esc` | go back |
| `Shift+↑` / `Shift+↓` | reorder the queue row to change download priority |
| `e` | analyze the row; on an analyzed row, edit its streams |
| `d` | download the focused row |
| `s` | download every loaded, failed, cancelled or paused row |
| `Space` | pause/resume the focused row |
| `x` | cancel the focused download |
| `Delete` / `Backspace` | remove the row (cancelling it if needed) |
| `c` | show only streams compatible with the merge container |
| `r` | reset the choice to the recommended streams |
| `f` | filter the explorer (`1080`, `av1`, `opus`, `muxed`…) |
| `/` | filter the queue (title, channel, URL, status) |
| `o` / `h` / `p` | cycle container ext, toggle HLS, only sized |
| `l` | show or hide the log |
| `?` | open help |
| `F2` / click `Ajustes` | open the settings page |
| `F3` / click `Historial` | open the download history page |
| `F1` / click `Descargas` | back to the queue |
| `q` | quit (`Ctrl+C` works everywhere) |

In the editor: `Tab` switches video/audio/subtitles, `↑↓` move, `i` or `space`
reveals incompatible streams, `Enter` applies, `Esc` cancels.

In `Ajustes`: `↑↓` choose a setting, `Enter` edits/chooses, `d` removes the managed
`ffmpeg` copy, `Esc` cancels (or stops a running install), `?` opens help, `F1` returns to the queue.

## Settings

`Ajustes` holds two values, saved in `settings.json` next to `queue.json`
(`%LOCALAPPDATA%\ytd\settings.json` on Windows,
`~/.local/state/ytd/settings.json` on Linux):

- **Carpeta de salida** — where downloads go. `~` expands to your home folder and
  a relative path resolves against it. `ytd -o DIR` still wins for that run.
- **Cookies desde** — the browser yt-dlp reads cookies from. The page scans for
  installed browsers only when you open that option, never at startup. Choosing
  one passes `--cookies-from-browser <name>` to every yt-dlp call, so age-gated
  and bot-checked videos work without editing your own yt-dlp config. Choosing
  `(ninguno)` passes no flag and leaves your config in charge.

The selection is the browser name only (`firefox`, `chrome`, `edge`, …); profiles
and keyring suffixes stay in your hand, in the yt-dlp config.

## Complementos

`Ajustes` also has a **Complementos** row for `ffmpeg`, the one piece ytd does not
download on its own. Without it ytd still merges the usual MP4 video+audio pair
in Go; with it you can pick any WebM/MKV pair and keep metadata/thumbnail
postprocessing.

- **Windows**: `Enter` downloads the official gyan essentials archive
  (`ffmpeg-release-essentials.7z`, about 37 MB), verifies the SHA-256 gyan
  publishes, and extracts `ffmpeg.exe` and `ffprobe.exe` into
  `%LOCALAPPDATA%\ytd\bin`.
- **Linux**: `Enter` downloads BtbN's static build
  (`ffmpeg-master-latest-linux64-gpl.tar.xz`, about 65 MB, or the arm64 build),
  verifies the `checksums.sha256` BtbN publishes, and extracts `ffmpeg` and
  `ffprobe` into `~/.cache/ytd/bin`.
- **macOS**: install ffmpeg with your package manager; there is no portable
  build ytd can fetch.

`Esc` cancels a download; `d` removes the managed copy only, never one from
`PATH`, your yt-dlp config, or beside the executable. The row reports whichever
copy ytd finds, in this order: `YTD_FFMPEG`, `PATH`, the `--ffmpeg-location` in
your yt-dlp config, the managed copy, then a copy beside the executable.
`ytd --check` prints the same origin.

ffmpeg is GPLv3 and is downloaded from `gyan.dev` (Windows) or BtbN's GitHub
builds (Linux), never bundled with ytd.

## How it works

- **Analysis is lazy and flat.** A URL is analyzed with `yt-dlp -J
  --flat-playlist`; a playlist becomes one row per entry and each row is
  analyzed only when you ask for it.
- **Queue UX for long lists.** `/` filters the queue by title, uploader, URL,
  status or error text while `f` stays the format explorer's filter.
  `Shift+↑` / `Shift+↓` reorder the focused row and persist the new order in
  `queue.json`. On a `completado` row, `Enter` opens its output folder and `y`
  copies its path. While downloads run, the header summarizes the active rows
  (`2 descargando · 40% · ETA 1:10`); when the last one finishes, the terminal
  bell and OSC 9 fire and the result is reported in the notice and log.
- **Your yt-dlp config wins.** `ytd` passes no `-f` unless you chose streams, so
  `~/.config/yt-dlp/config` decides. `-P home:<dir>` still overrides `--paths`,
  but ytd points it at a per-job staging directory under its own state
  directory (`$XDG_STATE_HOME/ytd/staging/<uid>/` on Linux,
  `~/Library/Application Support/ytd/staging/<uid>/` on macOS,
  `%LOCALAPPDATA%\ytd\staging\<uid>\` on Windows). Partial files (`.part`,
  fragments, separate streams, temp merge output) stay there; only the
  completed file is copied atomically into the configured output directory, and
  the staging dir is removed after the copy or when the row is cancelled,
  fails, deleted, or its format is changed. Output files already copied are
  never deleted by ytd. The merge container (`--merge-output-format`) is read
  from that config and drives the compatibility matrix: `mp4` accepts h264/h265/av1 with
  aac/mp3/ac3/eac3/alac, `webm` takes vp8/vp9/av1 with opus/vorbis, and `mkv`
  takes anything. The one exception is the browser chosen in `Ajustes`: while it
  is set, `--cookies-from-browser` is passed on the command line and therefore
  overrides a `--cookies-from-browser` in your config.
- **The merge is Go first, ffmpeg as the safety net.** When the chosen pair is an
  MP4 video-only stream (h264, h265 or av1) plus an AAC audio-only stream, ytd
  downloads each with `-f <id>` and remuxes them into a progressive MP4 itself,
  with or without ffmpeg. If the muxer cannot handle the files and ffmpeg is
  installed, ytd retries the pair through yt-dlp's classic ffmpeg merge instead
  of failing. When your yt-dlp config asks for postprocessing the muxer cannot
  do (metadata, thumbnail or subtitle embedding, fixup, remux/recode,
  `--extract-audio`…), ytd keeps that classic merge so nothing requested is
  silently dropped. Any other pair, an MKV/WebM container, or a config that asks
  for those postprocessors still goes through yt-dlp's own ffmpeg merge. With no
  ffmpeg installed, ytd picks a muxable pair by default and reports a clear
  error when the muxer cannot join one. `YTD_NATIVE_MERGE=1` forces the muxer
  even when ffmpeg exists; a failed merge still falls back to ffmpeg when it is
  available.
- **Binaries are managed.** The first run downloads yt-dlp and deno into
  `<cache>/ytd/bin` (`~/.cache/ytd/bin` on Linux, `~/Library/Caches/...` on
  macOS, `%LOCALAPPDATA%` on Windows) and verifies the published checksums.
  `YTD_YTDLP=/path/to/yt-dlp` and a `yt-dlp` already on `PATH` take precedence.
  A release bundle keeps both beside the `ytd` executable instead, and ytd
  searches its own directory after the managed cache; you can build the same
  layout by hand with `yt-dlp`, `deno` and, if you want one, `ffmpeg` next to
  the binary.

## Troubleshooting

- **No formats listed for a YouTube URL** — YouTube needs a JavaScript runtime
  to expose formats at all, and yt-dlp only enables `deno` by default; a plain
  `node` needs `--js-runtimes node` in your own config. The app warns at startup
  when deno is missing, and `ytd --update` installs it. Without a runtime, even
  `-f 18` fails with `Requested format is not available`.
- **`ERROR: failed to read from keyring`** — the keyring suffix in
  `--cookies-from-browser` does not match the desktop's secret store, so the
  session cookies are never decrypted and age-gated or bot-checked videos fail
  as if you were logged out. On KDE, Brave encrypts with KWallet, so
  `brave+gnomekeyring` fails and `brave+kwallet` (or just `brave`, which
  auto-detects) works. Pick the browser in `Ajustes` to use it without touching
  your config; do not drop cookies entirely: without them those videos cannot be
  analyzed at all.
- **A merge falls back to re-encoding** — one of the two streams is not
  compatible with `--merge-output-format`. The explorer marks those rows and the
  editor flags them; `c` shows only compatible ones.
- **`--check` says yt-dlp is missing** — run `ytd --update`, or install yt-dlp
  yourself and set `YTD_YTDLP`.
- **`ffmpeg is not installed` on a WebM or MKV row** — the Go muxer only joins
  MP4 h264/h265/av1 with AAC. Pick an MP4/AAC pair (the `c` filter shows
  compatible streams), or install ffmpeg. With ffmpeg present, a config that
  asks for embedding or fixup keeps the classic merge on purpose, because the
  Go muxer cannot do that work.

## Development

```sh
make dev                 # run the working tree with the system yt-dlp and deno
make dev ARGS=<url>      # same, with a URL already in the queue
make build               # build/ytd-linux-{amd64,arm64} and the Windows .exe
make bundle              # adds ytd-<os>-<arch>-bundle.zip with yt-dlp and deno
make test                # unit and program tests, no network
YTD_E2E=1 go test ./...  # adds the real YouTube probes
go vet ./... && gofmt -l .
```

`make dev` puts the system install's directory (default
`~/.local/opt/ytd`, override with `YTD_HOME=...`) first on `PATH`, so the
working tree uses the yt-dlp and deno that the installed `ytd` already ships
instead of downloading the managed copies.

`make build` cross-compiles with `CGO_ENABLED=0` and stamps the version from
`git describe`; `build/` is gitignored. `make clean` removes it. `make bundle`
runs `cmd/bundle`, which downloads the yt-dlp and deno release assets for each
platform, verifies them against the published checksums, caches them in
`build/.assets`, and writes the archives. `PLATFORMS=linux/amd64 make bundle`
narrows both steps to one target.

Pushing a `v*` tag publishes those four binaries plus the four bundles as a
GitHub release:

```sh
git tag v0.3.0 && git push origin v0.3.0
```

Layout: `internal/format` (the domain model: formats, filters, compatibility,
selection, job), `internal/ytdlp` (the yt-dlp boundary: resolution, config,
progress, verified downloads, analysis, download pool), `internal/remux` (the
pure-Go MP4 muxer), `internal/ui` (bubbletea model, view and editor), `cmd/ytd`
(flags), `cmd/bundle` (the release archives).

## License

MIT — see `LICENSE`.
