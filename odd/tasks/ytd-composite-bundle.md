# ytd composite bundle

Objective: ship a per-platform archive that brings `ytd`, `yt-dlp` and `deno`
together, so a user unzips once and runs with no first-run download.
Branch: `feat/hybrid-remux`. Delivery: `single-pr` (PR #2). Runner: `go test ./...`.

## Specs

- **S1**. The user's request, verbatim: "Bien, ahora, armemos el build compuesto
  con ytd q trae ytd+yt-dlp+deno".
- **S2**. `make bundle` produces one archive per release platform —
  `build/ytd-<os>-<arch>-bundle.zip` for `linux/amd64`, `linux/arm64`,
  `windows/amd64` and `windows/arm64` — each holding `ytd`, `yt-dlp` and `deno`
  flat at the archive root, with `.exe` on Windows. The Unix entries keep the
  executable bit. `PLATFORMS` narrows both the build and the bundle.
- **S3**. Assets are the same ones ytd already fetches, and every download is
  verified against the checksum the release publishes:
  - Linux: the universal `yt-dlp` zipapp (3.1 MB, needs `python3`, exactly what
    ytd downloads today) and deno's `deno-<target>.zip`.
  - Windows amd64: `yt-dlp.exe` (23.6 MB); Windows arm64: `yt-dlp_arm64.exe`
    (22.8 MB), renamed to `yt-dlp.exe` inside the archive.
  - Downloads are cached in `build/.assets` so repeated runs are offline.
- **S4**. A bundled ytd needs no first-run download: `Resolve` and
  `RuntimeDirs` already search the executable's own directory after the managed
  cache, so `ytd --check` reports the `bundle (...)` origin for yt-dlp and the
  deno beside the binary. ffmpeg stays a manual complement and is not bundled.
- **S5**. The release workflow publishes the bundles alongside the bare
  binaries, and the README documents the bundle as the primary download.
- **S6**. No regression: `make build`, `go vet ./...`, `go test ./...` and
  `gofmt -l` stay green, and the existing bare binaries keep their names.

## Tasks

| Task | Specs | Route | Status | Commit |
| --- | --- | --- | --- | --- |
| T1 | S2, S3 | inline | done | this commit |
| T2 | S4 | inline | done | this commit |
| T3 | S5 | inline | done | this commit |
| T4 | S6 | inline | done | this commit |

## Log

- **L1** (2026-12-06). User request, verbatim: "Bien, ahora, armemos el build
  compuesto con ytd q trae ytd+yt-dlp+deno".
- **L2** (2026-12-06). Decision: an archive, not binaries embedded with
  `go:embed`. Embedding would ship the raw, uncompressed bytes (~150 MB exe) and
  still have to extract them to disk to exec them; a zip is the smaller download
  and matches the portable-bundle resolution already in `resolve.go`.
- **L3** (2026-12-06). User decision on the Linux yt-dlp flavor: the 3 MB
  zipapp, not the 41 MB standalone, because minimal download is the stated
  priority and the zipapp is what ytd downloads today. `denort` (about 5 MB
  smaller than `deno`) was rejected: it is a different binary name and a
  trimmed feature set yt-dlp does not test against.
- **L4** (2026-12-06). Implemented `cmd/bundle` in Go rather than a shell
  script: it reuses the already-tested `ytdlp.DownloadVerified` and
  `ytdlp.DownloadZipEntryVerified`, so checksum parsing and extraction have one
  implementation and the bundler has no `zip`/`unzip`/`sha256sum` dependency.
- **L5** (2026-12-06). The bundler found a real bug in the shipped code: deno
  publishes a PowerShell-style checksum for its Windows builds —
  `Algorithm : SHA256`, `Hash : <hex>`, `Path : C:\...\<archive>.zip`, CRLF —
  not the `<hash>  <name>` list the Linux builds use. `fetchChecksum` only
  understood the list, so the first-run deno install failed on Windows with
  "no checksum for deno-x86_64-pc-windows-msvc.zip". `fetchChecksum` now also
  accepts a lone `Hash :` line when its `Path :` names the requested asset, and
  a test pins both the accept and the mismatch case.
- **L6** (2026-12-06). Verified by building all four archives for real (the
  release path, on this host): linux/amd64 51.9 MB, linux/arm64 49.5 MB,
  windows/amd64 72.3 MB, windows/arm64 69.0 MB. Each holds `ytd`, `yt-dlp`,
  `deno` with the right names and architectures (`file`: x86-64/aarch64 PE and
  ELF, plus the python zipapp). The linux/amd64 archive was unzipped into an
  empty HOME with `PATH=/usr/bin:/bin` and no cache: `ytd --check` reported
  `yt-dlp bundle (...)` and `js runtime .../deno`, created nothing in the cache,
  and the TUI analyzed a real URL into 39 video formats, so the bundled zipapp
  and deno work together. The bundler retries a dropped download twice (release
  hosts reset connections) and never retries a checksum mismatch.
