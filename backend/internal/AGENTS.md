# backend/internal

## Purpose

Houses all internal Go backend packages and enforces unidirectional layering between pure domain packages, infrastructure adapters, and the HTTP/WebSocket edge.

## Ownership

- Owns cross-package dependency boundaries across `backend/internal/*`.
- Directly owns `ai/` (`client.go`, `ai_test.go` — 2-file HTTP client to optional `ai-worker`).
- Delegates all other subsystems to their child `AGENTS.md`.

## Local Contracts

- **Layering invariants**:
  - Pure domain packages (`subtitles`, `casting`, `export`) must keep zero dependencies on HTTP, SQLite/DB, or OS process/filesystem internals.
  - `store` is the sole owner of `projects/` layout, path validation (`ValidateRelPath`, `ProjectFS.Resolve`), slug sanitization (`SanitizeSlug`), and atomic writes (`AtomicWriteFile`).
  - `proc` is the sole owner of cross-platform child process-tree supervision; `media` and `mpv` must spawn external binaries through `proc.Supervisor`.
- **Directly owned `internal/ai/` (`client.go`, `ai_test.go`)**:
  - Stdlib-only HTTP client (`NewClient`, default `http://127.0.0.1:8787`, `10s` client timeout).
  - `Health(ctx)` enforces a `1500ms` timeout, reads up to `1 MiB`, and degrades cleanly (`Available: false`, offline message) without returning an error.
  - `StartDemucs` (`segment: 7`), `StartWhisperX`, `StartDenoise`, and `GetJob` (`4 MiB` cap) return `ErrWorkerUnavailable` on dial/network errors and formatted HTTP status errors on non-2xx.

## Work Guidance

- Do not introduce reverse dependencies from pure domain packages (`subtitles`, `casting`, `export`) into `store`, `api`, `media`, or `room`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/...`
- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/ai`
- `cd backend && go-arch-lint check` (`mise run lint:arch`)
- `ast-grep scan --error` (`mise run lint:ast`)

## Child DOX Index

- [api/AGENTS.md](api/AGENTS.md) — Chi + Huma v2 OpenAPI 3.1 REST edge, streaming, SSRF-guarded proxies, and WS mount.
- [store/AGENTS.md](store/AGENTS.md) — SQLite WAL dual pools, goose migrations, `sqlc` queries/models, `ProjectFS`, sanitization, and `ReaperWatcher`.
- [room/AGENTS.md](room/AGENTS.md) — WebSocket collaboration hub, NTP clock sync, `AnchorState`, Ready-Barrier, and Syncplay.
- [mpv/AGENTS.md](mpv/AGENTS.md) — External `mpv` IPC bridge (Unix socket / Windows named pipe) and echo suppression.
- [proc/AGENTS.md](proc/AGENTS.md) — Cross-platform child process-tree supervisor (Unix `Setpgid` / Windows Job Objects).
- [catalog/AGENTS.md](catalog/AGENTS.md) — Fault-isolated catalog aggregation service, SQLite TTL cache, rate limiter, and title matching (with nested `providers/`).
- [media/AGENTS.md](media/AGENTS.md) — FFmpeg/ffprobe/HW-encoder detection, probing, MKV extraction, fMP4 HLS proxy, and 2-stage render queue.
- [audio/AGENTS.md](audio/AGENTS.md) — Double-Ender chunk ingestion/finalization, streaming `"DDPK"` `.peaks` mipmaps, and RIFF/WAVE PCM16 I/O.
- [subtitles/AGENTS.md](subtitles/AGENTS.md) — Pure-Go charset decoding, multi-format subtitle parser, builtin presets, and ASS/SRT/VTT/CSV export.
- [export/AGENTS.md](export/AGENTS.md) — Pure-Go portable REAPER `.RPP`, OpenTimelineIO `.otio`, and `_stems.zip` exporter.
- [casting/AGENTS.md](casting/AGENTS.md) — Pure-Go voice gender inference, `<800ms` conflict detection, workload analysis, and cast auto-balancing.
