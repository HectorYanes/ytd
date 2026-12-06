# ytd — Complementos: ffmpeg opcional

Objective: add a `Complementos` section to `Ajustes` where ffmpeg can be
downloaded on demand as a portable build ytd owns, keeping the `.exe` slim and
the mandatory download minimal.
Branch: `feat/hybrid-remux` (continues PR #2). Delivery: `single-pr`.
Test runner: `go test ./...`

## Specs

- **S1**. The user's request, verbatim: "Habia pensado en una opcion de plugins
  en el apartado de ajustes donde metamos ffmpeg como algo opcional a
  descargar".
- **S2**. Ajustes shows a `Complementos` section with an `ffmpeg` row and its
  state: not installed, downloading, or installed with its origin (managed,
  PATH, yt-dlp config, or beside the executable).
- **S3**. `Enter` on a missing ffmpeg downloads a portable build for this
  platform, verifies the checksum the build publishes, and extracts `ffmpeg` and
  `ffprobe` into the managed bin directory using `.part` files and atomic
  renames. Windows uses gyan's essentials archive
  (`ffmpeg-release-essentials.7z`, about 37 MB) with its plain SHA-256; Linux
  uses BtbN's static tarball (`ffmpeg-master-latest-linux64-gpl.tar.xz`, about
  65 MB, or the arm64 build) with its `checksums.sha256`. Progress is reported in
  the log. `Esc` cancels; a failed install leaves no partial files and shows a
  notice.
- **S4**. ffmpeg resolution order: `YTD_FFMPEG`, PATH, the user's
  `--ffmpeg-location`, the managed copy, then a copy beside the executable.
  `ytd --check` reports the origin.
- **S5**. After installing, ytd uses ffmpeg without a restart: the manager's
  path is updated, new analyses may pick the best stream pair, and yt-dlp finds
  the managed binaries because the child PATH already starts with the managed
  directory.
- **S6**. `d` on the row removes only the managed copy; copies from PATH, the
  yt-dlp config or beside the executable are never touched.
- **S7**. `ytd --update` keeps managing yt-dlp and deno only. ffmpeg is never
  downloaded unless the user asks in Ajustes, and startup downloads nothing.
- **S8**. Windows (amd64) and Linux (amd64/arm64) download a portable build.
  macOS, Windows arm64 and unsupported architectures offer no download and say
  to install ffmpeg with the package manager.
- **S9**. No regression: existing keys and tests stay green, and the queue and
  settings file formats do not change.
- **S10**. ffmpeg stays a manual complement. If it is missing and the user tries
  to download a pair that needs it (separate WebM/MKV streams, or any pair the
  pure-Go MP4 muxer cannot join), ytd does not start the download. It shows, in
  the editor and in the notice/log, that ffmpeg must be downloaded in
  `Ajustes → Complementos`, and that an MP4 format is an alternative when the
  container allows it. The message names the container when it is webm/mkv. A
  muxed or single stream, or an MP4+AAC pair, still downloads without ffmpeg.

## Assumptions

- The archive checksum is fetched at install time, like yt-dlp's and deno's,
  instead of pinning a hash in the source. gyan publishes a bare hash; BtbN
  publishes a `<hash>  <name>` list, so the installer picks the matching line.
- BtbN's `latest` tag is a rolling release: the archive name is stable and the
  checksum is fetched fresh on every install, so a changed upstream archive
  fails closed.
- `ffprobe` is extracted too: it comes in the same archive and yt-dlp expects it
  next to ffmpeg.
- Progress is a log line plus the row state, not a byte-level progress bar.
- ffmpeg is never downloaded automatically. When a download would need it, ytd
  points the user at the Complementos row and the MP4 alternative; it does not
  start the download and does not fetch anything on its own.

## Tasks

| id | specs | route | status | commit |
| --- | --- | --- | --- | --- |
| T1 | S3, S4 | inline | done | 109348e |
| T2 | S2, S5, S6, S8 | inline | done | 463c4b6 |
| T3 | S7, S9 | inline | done | 463c4b6 |
| T4 | S3, S8 (revised) | inline | done | 656b2d3 |
| T5 | S10 | inline | done | pending |

## Log

- **L1** (2026-12-06). User request, verbatim: "Habia pensado en una opcion de
  plugins en el apartado de ajustes donde metamos ffmpeg como algo opcional a
  descargar".
- **L2** (2026-12-06). Approved plan. Measured sources: gyan `.7z` 36.7 MB with
  published SHA-256; gyan `.zip` 119 MB; `eugeneware/ffmpeg-static` `.gz`
  29.6 MB without checksums. User chose the official gyan `.7z`. Verified that
  `bodgit/sevenzip` v1.6.5 extracts gyan's `ffmpeg.exe` byte-identically to the
  native 7z in ~6 s. Local caveat: this machine's default Go proxy CDN returns
  403, so new modules need `GOPROXY=https://goproxy.cn,direct`.
- **L3** (2026-12-06). Implemented. `internal/ytdlp/ffmpeg.go`: `ResolveFFmpeg`
  (YTD_FFMPEG → PATH → yt-dlp config → managed → beside exe), `InstallFFmpeg`
  (downloads gyan's `ffmpeg-release-essentials.7z`, verifies the plain SHA-256,
  extracts `ffmpeg.exe`/`ffprobe.exe` with `bodgit/sevenzip` through `.part`
  files), `RemoveManagedFFmpeg`, `HasManagedFFmpeg`. `DetectFFmpeg` now delegates
  to the resolver; `--check` reports the origin. The manager reads `FFmpegPath`
  under its lock and has `SetFFmpegPath`. Ajustes gets a `complementos` row with
  install (`Enter`), cancel (`Esc`), remove (`d`), and the Windows-only gate.
  `go.mod` adds `github.com/bodgit/sevenzip` v1.6.5 (~12 modules, pure Go).
- **L4** (2026-12-06). Verified: `gofmt` clean, `go vet ./...` clean,
  `go test ./...` green (new `ffmpeg_test.go` and `plugins_test.go`), `make
  build` for linux/windows amd64+arm64. `ytd --check` prints
  `ffmpeg PATH (/usr/bin/ffmpeg)`. Windows `.exe` grew from ~10 MB to 11.1 MB.
  The 7z fixture is 230 bytes and native `7z` regenerates it.
- **L5** (2026-12-06). User correction, verbatim: "Aver, estas confundiendo las
  cosas, lo q quiero es q ytd maneje la descarga de ffmpeg si no lo tiene
  instalado, hagamos un curl al 7z y no lo instalamos global, sino la version
  portable para q ytd la use". The Windows-only gate was the mistake: ytd should
  fetch its own portable copy on every platform it supports.
- **L6** (2026-12-06). Reworked. `ffmpegAsset` now returns a per-platform
  `ffmpegSource`: Windows amd64 → gyan `.7z` + plain SHA-256; Linux amd64/arm64
  → BtbN `ffmpeg-master-latest-<arch>-gpl.tar.xz` + `checksums.sha256`. Added
  `extractTarXzBuild` (stdlib `archive/tar` + `ulikunitz/xz`, already an
  indirect dependency) and `extractSevenZipBuild`. `FFmpegInstallAvailable` and
  `FFmpegInstallSize` drive the Ajustes row and the install gate; macOS and
  Windows arm64 now say "install with your package manager" instead of a
  misleading "not available". Tests cover both extractors and both checksum
  shapes with synthetic archives. Verified BtbN's published asset names/sizes
  and its `bin/ffmpeg`, `bin/ffprobe` layout from its build script. The real
  65 MB Linux download was not run yet.
- **L7** (2026-12-06). Real end-to-end install on Linux (amd64) from the TUI
  under `unshare -rm` with `/usr/bin/ffmpeg` and `/usr/bin/ffprobe` hidden and a
  scratch `XDG_CACHE_HOME`. `Enter` on Complementos downloaded the real
  `ffmpeg-master-latest-linux64-gpl.tar.xz` (64.9 MB), the fetched
  `checksums.sha256` line matched, and `ulikunitz/xz` + `archive/tar` extracted
  `ffmpeg` (180 MB) and `ffprobe` (180 MB) into the managed bin dir. Both run:
  `ffmpeg -version` reports `N-129609-g8538c65284`. `ytd --check` then prints
  `ffmpeg managed (<cache>/ytd/bin/ffmpeg)`. `d` removed only the managed pair
  and left the `yt-dlp`/`deno` symlinks intact; the row returned to "no
  instalado — descarga opcional (~65 MB)". The download took ~10 min at the
  ~30-200 KB/s this host gets from GitHub; the code path is unaffected. Scratch
  was removed afterwards.
- **L8** (2026-12-06). User decision, verbatim: "No, en el apartado de ajustes
  ffmpeg debe ser un complemento, si el usuario lo tiene instalado perfecto,
  sino ytd debe informarle en caso de encontrarse con WebM/MKV q valla al
  apartado de ajustes y descargue el complemento ffmpeg o elija otro formato
  (MP4)". So the complement stays manual and nothing is auto-downloaded. Added
  `format.SelectionNeedsFFmpeg`, `Model.needsFFmpeg`/`missingFFmpegHint`, and a
  guard in `download`, `startAll` and the queue resume. The editor shows the
  same hint live. Verified in the real TUI (ffmpeg hidden, `--merge-output-format
  webm`): pressing `d` on a loaded row logged and showed "tu contenedor es webm:
  hace falta ffmpeg para mergear. Andá a Ajustes → Complementos y descargalo."
  and did not start the download; the editor showed the same warning after
  selecting an Opus audio. Unit tests cover the WebM pair, the MP4 pair, the
  muxed stream and the editor warning.
