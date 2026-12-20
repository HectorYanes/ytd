# AGENTS.md

Guidance for agents working on `ytd`, a Go queue TUI for `yt-dlp`.

## Project layout

- `cmd/ytd` — CLI entry point (flags, `--check`, `--update`, `--version`).
- `cmd/bundle` — builds the portable bundles.
- `internal/format` — formats, queue model (`Job`, `Status`), selection helpers.
- `internal/ytdlp` — yt-dlp resolution, analysis, downloads, progress, ffmpeg/deno helpers.
- `internal/remux` — pure-Go MP4 merge.
- `internal/store` — queue persistence (`queue.json` under the state directory).
- `internal/ui` — Bubble Tea model, views, settings, editor.

User-facing UI text and status vocabulary are Spanish (`cargada`, `descargando`,
`Ajustes`); code, comments, docs, and commit messages are English.

## Common commands

```sh
make dev                    # run the working tree using the installed yt-dlp and deno
make dev ARGS=<url>         # same, with a URL prefilled in the queue
make test                   # go test ./...
go test ./internal/ui       # focused package tests
go vet ./... && gofmt -l .  # static checks
```

`make dev` puts `YTD_HOME` (default `~/.local/opt/ytd`) first on `PATH` so a
development build reuses the helpers shipped with the system install instead of
downloading managed copies. Override with `YTD_HOME=/path/to/dir`.

## Workflow: explorer → worker → verify → review

Use this sequence for bug fixes and features unless the user asks for
something lighter.

1. **Explorer** (read-only)
   - Map the relevant code paths and tests before any edit.
   - Return concise findings with `path:line` evidence, the root cause, a
     minimal proposed change, and a test plan.
   - Never edit files.
2. **Worker** (implementation)
   - Stay inside the declared allowed edit surfaces.
   - For behavior changes, write a failing test first (observe RED), then the
     smallest fix that makes it pass (GREEN), then refactor while green.
   - Run the focused package test, the full suite, `go vet ./...`, and
     `gofmt -l .`; report exact commands and outcomes.
   - Close the report with `Risk: item N (reason)` or `Risk: none` using the
     repository's high-risk categories (data, security, contracts, concurrency,
     delivery, untested behavior).
   - Never add `Co-Authored-By` or AI attribution to commits; use conventional
     commits.
3. **Verify** (read-only)
   - Read the issue/request and the diff independently.
   - Re-run the focused and full tests and check the spec is satisfied; return
     a verdict with any blockers.
4. **Review** (only when necessary)
   - Run an independent review when the change is high-risk, when review is
     enabled by the repository's review workflow, or when the user asks.
   - Otherwise verification is enough.

An explorer, worker, or verifier is dispatched with its role, the issue or
task, the exact allowed edit surfaces for a worker, and the relevant skills to
load before starting. Workers report what changed and which checks ran; the
parent owns commits, branches, and reporting to the user.
