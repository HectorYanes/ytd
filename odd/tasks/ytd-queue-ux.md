# ytd — queue UX: filter, reorder, completed-row actions, batch progress

Objective: make large queues usable: filter the queue by text, reorder rows to
prioritize downloads, open or copy the result of a completed row, and show
aggregate progress plus a terminal alert when the batch finishes.
Branch: `feat/queue-ux`. Delivery: `single-pr` (one PR-sized branch, one commit
per work unit). Test runner: `go test ./...` (focused: `go test ./internal/ui`).

## Specs

- **S1**. `/` focuses a queue filter, separate from the explorer's `f` filter.
  User's wording: "Filtro de cola (`/`) — hoy `f` filtra solo el explorador de
  formatos; una playlist de 200 filas no tiene forma de buscar. Mismo patrón que
  ya usás en el explorador." Matching is a case-insensitive substring over
  title, uploader, URL, status label and error text. Up/down/pgup/pgdown/home/end
  and mouse selection navigate only matching rows; the queue title shows
  `N/M` while a filter hides rows; zero matches renders a clear empty state and
  queue actions do nothing until a match exists. `Esc`/`Enter` leave the filter
  keeping its value (same as the explorer filter); editing it updates the view
  live. Adding URLs clears the queue filter so the new row is visible.
- **S2**. `Shift+↑` / `Shift+↓` reorder the focused queue row by one matching
  position, moving focus with it. User's wording: "Reordenar la cola —
  `Shift+↑/↓` para prioridad de descarga. Hoy el orden es solo el de inserción."
  Reordering marks the queue dirty so `queue.json` persists the new order; it
  works with an active queue filter by swapping the focused row with the
  previous/next matching row. `Shift+↑` at the first matching row and
  `Shift+↓` at the last are no-ops.
- **S3**. On a `completado` row with a recorded path: `Enter` opens its output
  folder in the OS file manager and `y` copies the full path to the clipboard.
  User's wording: "Abrir archivo / copiar ruta de una fila `completado` —
  `Job.Path` ya existe; solo falta la acción (`Enter` abre la carpeta, `y` copia
  la ruta)." `Enter` on any other row keeps opening the format explorer.
  Actions on rows without a recorded path notify and change nothing. Platform
  openers: Windows `explorer /select,`, macOS `open -R`, others `xdg-open <dir>`
  (path passed as an argument, never through a shell). Both system boundaries
  are injectable for tests.
- **S4**. The header shows aggregate progress while downloads are active:
  active count (`descargando` / `pausadas`), averaged percent and, when an ETA
  is parseable, the maximum remaining ETA, e.g.
  `2 descargando · 40% · ETA 1:10`. User's wording: "Progreso agregado + aviso
  al terminar — una línea en el header tipo `2 descargando · 40% · ETA 1:10` y
  campana/OSC 9 cuando el lote entero termina." The summary is omitted when it
  does not fit beside the tabs and output dir. When the last active download
  finishes (`Done` or `Error`, with no other `Downloading`/`Paused` rows and the
  manager no longer busy), emit the terminal alert (bell + OSC 9) and report the
  batch result in the notice and log. Cancelling or pausing the last download
  does not fire the batch-finished alert.
- **S5**. Existing behavior preserved: `f` still filters the format explorer,
  `Enter`/arrow navigation there is unchanged, `e`, `d`, `s`, `space`, `x`,
  `delete`, `c`, `r`, `l`, `o`, `h`, `p`, tabs, mouse clicks/wheel, status
  vocabulary, layout limits at 70x22..160x46, queue persistence, and all
  existing tests keep passing.

Assumption (flagged): queue filter text is ASCII/English like the existing
explorer placeholder (`filter queue: title, channel, url…`); no persistence of
the filter query across restarts.

## Tasks

| id | specs | route | status | commit |
| --- | --- | --- | --- | --- |
| T1 | S1, S5 | inline | done | e4e9937 |
| T2 | S2, S5 | inline | done | 4d96265 |
| T3 | S3, S5 | inline | done | b288831 |
| T4 | S4, S5 | inline | done | 4122c9e |

## Log

- **L1** (original request, verbatim): "Dame una propuesta de nuevas features q
  podria implementar nuestra tui"
- **L2** (proposal items accepted, verbatim): "1. **Filtro de cola (`/`)** —
  hoy `f` filtra solo el explorador de formatos; una playlist de 200 filas no
  tiene forma de buscar. Mismo patrón que ya usás en el explorador.
  2. **Reordenar la cola** — `Shift+↑/↓` para prioridad de descarga. Hoy el
  orden es solo el de inserción.
  3. **Abrir archivo / copiar ruta de una fila `completado`** — `Job.Path` ya
  existe; solo falta la acción (`Enter` abre la carpeta, `y` copia la ruta).
  4. **Progreso agregado + aviso al terminar** — una línea en el header tipo
  `2 descargando · 40% · ETA 1:10` y campana/OSC 9 cuando el lote entero
  termina."
- **L3** (implementation authorization, verbatim): "Ok, vamos a hacer un odd
  para ir de 1-4"
- **Decision**: delivery `single-pr` follows the repo's previous feature
  (`ytd-queue.md`): work-unit commits on this branch, no push or PR without the
  user.
- **Decision**: terminal alert writes both `\a` and OSC 9
  (`\x1b]9;ytd: downloads finished\a`) through one injectable function so tests
  never emit escape codes.
- **L4** (T1, S1): `Model` grew `queueFilterInput` and derived `queueView`
  (indexes of matching rows). `/` focuses it; `f` stays on the explorer filter.
  Match haystack is title, uploader, URL, raw status label and error text.
  Navigation, home/end, mouse row clicks and scrolling map through `queueView`;
  the queue title shows `queue · matches/total`; zero matches render
  `(no rows match the queue filter)` and `focusedJob` returns nil so row actions
  do nothing. `addURL` and playlist expansion clear the queue filter before
  inserting rows. Tests: `internal/ui/queue_filter_test.go` (7 scenarios);
  focused `go test ./internal/ui -run 'TestQueueFilter|TestSlashAndF'` and full
  `go test ./...` pass; `go vet ./...`, `gofmt -l .` clean. README key table
  updated. Risk: none.
- **L5** (T2, S2): `Shift+↑/↓` in the queue calls `moveQueueRow`, which swaps
  the focused row with its previous/next neighbor in `queueView` (so a queue
  filter swaps visible matches across hidden rows), moves `focus` with the row,
  marks the queue dirty and refreshes derived state. Edge presses and presses
  without a focused match are no-ops and leave `dirty` untouched. Tests:
  `internal/ui/reorder_test.go` (order/focus, edge no-ops, persisted
  `queue.json` order after `flushQueue`, reorder under filter); README key table
  and footer segment updated. Full checks pass. Risk: none.
- **L6** (T3, S3): `internal/ui/row_actions.go` adds `folderOpener(goos,
  path)` (darwin `open -R path`, windows `explorer /select,<path>`, others
  `xdg-open <dir>`), injectable `runFolderOpener`/`writeClipboard`, and
  `openJobFolder`/`copyJobPath` guarded by a completed row with a non-empty
  `Path` (otherwise notify, no side effect). In the queue, `Enter` on a `Done`
  row opens its folder; otherwise it keeps opening the explorer. `y` copies the
  path. Failures notify and log at warn. Tests:
  `internal/ui/row_actions_test.go` (platform table, Enter open/fallback,
  missing path no-ops, copy success, failure notices/logs, `y` on loaded row);
  README key table updated. Focused + full tests, `go vet ./...`, `gofmt -l .`
  pass. Risk: none.
- **L7** (T4, S4): `internal/ui/batch.go` computes `aggregateProgress()` from
  `Downloading`/`Paused` rows (counts, rounded average percent, maximum parsed
  ETA formatted `M:SS`/`H:MM:SS`) and `headerView` shows it between tabs and the
  output dir only when all three fit. Batch tracking counts `Done`/`Error`
  transitions from `Downloading`; when no active rows remain and
  `manager.Busy()` is false, `finishBatch` emits bell + OSC 9
  (`terminalAlertText`, injectable `emitTerminalAlert`, TTY guard) and reports
  `Batch finished: N done[ , M failed].` in notice and log (warn when failures).
  Cancel/delete clear an unfinished batch when no active rows remain; pause does
  not alert. Found and fixed a pre-existing `Manager.Busy` bug: `queued` kept
  false entries after jobs started, so `Busy()` used `len(m.queued)` and stayed
  true forever; it now ignores false entries. Tests: `internal/ui/batch_test.go`
  (aggregate table, fit/omit at 100/70 cols, ETA parse/format, alert sequence,
  two-download finish once, failure reporting, cancel reset, pause/no-alert,
  manager busy guard); README queue-UX bullet. Focused and full `go test ./...`,
  `go vet ./...`, `gofmt -l .` pass. Risk: none.
- **L8** (T4 closure): work units on `feat/queue-ux`: `e4e9937` (T1),
  `4d96265` (T2), `b288831` (T3), `4122c9e` (T4). Final checks on the feature
  branch: `go test ./...`, `go vet ./...`, `gofmt -l .` all clean. No push or PR
  opened; next step is the user's delivery decision.
