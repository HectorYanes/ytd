# Download history (issue #17)

Objetivo: agregar una página de historial de descargas con persistencia local.
Rama: feat/download-history. Entrega: ask-on-risk.
Test runner: `go test ./...` (foco por paquete), `go vet ./...`, `gofmt -l .`.

## Specs

- S1 (issue #17): "Add a third `Historial` page in addition to the two existing pages."
- S2 (issue #17): "Show one entry per finished/closed download with its final status: `completado`, `fallido`, `cancelado`, or `pausado`." "Show useful metadata per entry (at least title, URL, status, date/time; path/size/error when available)."
- S3 (issue #17): "Allow copying an old video URL/link to download it again." "Allow re-queueing an entry directly." "Add a \"clear history\" action (with confirmation)."
- S4 (issue #17): "Store history in a dedicated `history.json` file next to `queue.json` in the app state directory (`StateDir`), not in the program installation directory." "Load on startup and save on changes with the same defensive behavior as the queue store (corrupt file must not block startup)."
- S5 (issue #17): "History remains available across runs." "Clearing history removes persisted entries." "Active queue behavior remains unchanged."

Criterios de aceptación: existe pestaña Historial; registra descargas cerradas con estado/metadata; permite copiar URL, re-encolar y limpiar con confirmación; persiste en `history.json` en StateDir con carga defensiva.

## Tasks

| ID | Spec | Route | Estado | Commit/Evidencia |
|---|---|---|---|---|
| T1 | S4,S5 | inline | done | store history.json load/save + tests |
| T2 | S1,S2 | inline | done | 3ra pestaña Historial + panel/listado |
| T3 | S2,S3,S5 | inline | done | copiar URL, re-encolar, limpiar con confirmación; guarda en cambios |

## Log

- L1 (2026-12-28, user): "Ya, vamos entonces a hacer un flujo odd para #17"
- L2 (2026-12-28, user): "carga el agents.md de gentle ai para q sepas como se trabaja"

- Evidencia: `go vet ./...` ok; `go test ./... -count=1` ok (store/ui/ytdlp/format/remux/cmd/bundle). T1 RED->GREEN: `go test ./internal/store -run TestHistory -count=1` falló por símbolos faltantes, luego pasó con `internal/store/history.go`.
