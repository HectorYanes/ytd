# ytd — Complementos: ffmpeg opcional

Objective: add a `Complementos` section to `Ajustes` where ffmpeg can be
downloaded on demand from the official gyan build, keeping the `.exe` slim and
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
- **S3**. `Enter` on a missing ffmpeg downloads the official gyan essentials
  archive (`ffmpeg-release-essentials.7z`, about 37 MB), verifies gyan's
  published SHA-256, and extracts `ffmpeg.exe` and `ffprobe.exe` into the
  managed bin directory using `.part` files and atomic renames. Progress is
  reported in the log. `Esc` cancels; a failed install leaves no partial files
  and shows a notice.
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
- **S8**. Windows is the install target (gyan's build is a Windows binary). On
  other platforms the row says it is unavailable and offers no download.
- **S9**. No regression: existing keys and tests stay green, and the queue and
  settings file formats do not change.

## Assumptions

- The archive checksum is fetched from gyan at install time, like yt-dlp's and
  deno's, instead of pinning a hash in the source.
- `ffprobe.exe` is extracted too: it comes in the same archive and yt-dlp
  expects it next to ffmpeg.
- Progress is a log line plus the row state, not a byte-level progress bar.

## Tasks

| id | specs | route | status | commit |
| --- | --- | --- | --- | --- |
| T1 | S3, S4 | inline | done | 109348e |
| T2 | S2, S5, S6, S8 | inline | done | 463c4b6 |
| T3 | S7, S9 | inline | done | 463c4b6 |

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
