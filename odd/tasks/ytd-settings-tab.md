# ytd — Settings tab (cookies browser + output dir)

Objective: add a second top-level TUI page, `Ajustes`, next to `Descargas`, with
a cookie-source browser picker (detected lazily) and an editable output
directory, persisted per user on Windows and Linux.
Branch: `feat/hybrid-remux` (continues PR #2). Delivery: `single-pr`.
Test runner: `go test ./...`

## Specs

- **S1**. The user's request, verbatim: "las cookies me preocupan con respecto a
  yt-dlp, estaba pensando en crear otra pestanna dentro de la tui q se llame
  Ajustes, y q la principal se llame Descargas, ahora en esa pestanna estaran
  ajustes como, el navegador de donde yt-dlp coge las cookies, esto implica q
  ytd debe poder detectar q navegadores tiene instalado el usuario solamente
  cuando el usuario acceda a la opcion de cambiarlo, ademas de eso agrega algo
  para cambiar la ruta de salida de los videos, recuerda q esto es tanto para
  windows como para linux".
- **S2**. The TUI has two top-level pages: `Descargas` (the current queue and
  format explorer, unchanged) and `Ajustes`. Switching is possible by keyboard
  from either page and by clicking the tab labels; `Esc` in Ajustes returns to
  Descargas. Every existing key keeps its current meaning inside Descargas.
- **S3**. Ajustes shows, at minimum, the cookie-source browser and the output
  directory as editable rows.
- **S4**. Browser detection is lazy: startup never scans for browsers. The scan
  runs only when the user opens the browser option, and the result is cached for
  the session. Only installed browsers are listed, plus a `(none)` choice.
  Detection must cover Windows and Linux (and keep macOS working).
- **S5**. Choosing a browser makes every yt-dlp invocation (analysis, classic
  download and hybrid streams) pass `--cookies-from-browser <name>` without
  editing the user's yt-dlp config. Choosing `(none)` passes no flag, so the
  user's own config still wins. The CLI flag overrides a config value while the
  chosen browser is active.
- **S6**. The output directory can be edited in Ajustes: `~` expands to the home
  directory, a relative path resolves against home, empty input is rejected, and
  a successful change applies to subsequent downloads, updates the header and
  persists. `ytd -o DIR` still overrides the saved value for that run.
- **S7**. Settings live in the per-user state directory next to `queue.json`
  (`settings.json`), written atomically. A missing file is an empty setting; a
  corrupt or unreadable file never blocks startup and surfaces a warning in the
  log.
- **S8**. Windows and Linux are both supported: paths, browser probes and state
  directories are platform-correct; the macOS build keeps compiling.
- **S9**. No regression: the existing suite stays green, analysis and both
  download paths keep working with no browser chosen, and the queue file format
  does not change.

## Assumptions

- The browser setting stores only the yt-dlp browser name (`firefox`, `chrome`,
  `edge`, …), not a `browser:profile` suffix. That is the requested scope.
- `(none)` is explicit: it writes an empty value and no flag is passed.
- The output path is stored expanded (absolute) after editing, so it survives a
  change of working directory.

## Tasks

| id | specs | route | status | commit |
| --- | --- | --- | --- | --- |
| T1 | S7 | inline | done — `internal/store/settings.go`, atomic write shared with the queue; roundtrip/corrupt tests | this slice |
| T2 | S5 | inline | done — `CookieArgs`/`AnalyzeWith`, manager setters and cookie flags on both download paths; captured-command tests | this slice |
| T3 | S4, S8 | inline | done — `internal/ytdlp/browsers.go`, injectable probes for Linux/Windows/macOS paths, profile fallback; detection tests | this slice |
| T4 | S2, S3, S6 | inline | done — two pages in `Model`, tab header, settings key/mouse handling, lazily opened picker, editable outdir; UI acceptance tests | this slice |
| T5 | S9, README | inline | done — README covers tabs/cookies/outdir/precedence/laziness; `gofmt`, `go vet`, `go test ./...`, `make build` (linux/windows, amd64/arm64) all green | this slice |

## Log

- **L1** (original request, verbatim): see S1.
- **L2** decision: persist a small `settings.json` in the same state directory
  as `queue.json` instead of touching the user's yt-dlp config. The cookies
  choice is passed on the command line, so the user's config remains theirs.
- **L3** decision: two top-level pages rendered by the existing `Model`; the
  current `area` focus stays inside Descargas. Tabs switch with `F1`/`F2`
  (`Alt+1`/`Alt+2`) and mouse clicks.
- **L4** decision: browser detection is a filesystem probe behind an injectable
  function, so tests never depend on the host's browsers and the scan is
  demonstrably lazy.
- **L5** evidence: `gofmt -l .` clean, `go vet ./...` clean, `go test ./...`
  green, `make build` produced linux/windows amd64+arm64 binaries. The cookies
  browser is read through a mutex so a change made while an analysis is in
  flight is honored by the next call.
