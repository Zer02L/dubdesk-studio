# DOX framework

- DOX is highly performant AGENTS.md hierarchy installed here
- Agent must follow DOX instructions across any edits

## Core Contract

- AGENTS.md files are binding work contracts for their subtrees
- Work products, source materials, instructions, records, assets, and durable docs must stay understandable from the nearest applicable AGENTS.md plus every parent AGENTS.md above it

## Read Before Editing

1. Read the root AGENTS.md
2. Identify every file or folder you expect to touch
3. Walk from the repository root to each target path
4. Read every AGENTS.md found along each route
5. If a parent AGENTS.md lists a child AGENTS.md whose scope contains the path, read that child and continue from there
6. Use the nearest AGENTS.md as the local contract and parent docs for repo-wide rules
7. If docs conflict, the closer doc controls local work details, but no child doc may weaken DOX

Do not rely on memory. Re-read the applicable DOX chain in the current session before editing.

## Update After Editing

Every meaningful change requires a DOX pass before the task is done.

Update the closest owning AGENTS.md when a change affects:

- purpose, scope, ownership, or responsibilities
- durable structure, contracts, workflows, or operating rules
- required inputs, outputs, permissions, constraints, side effects, or artifacts
- user preferences about behavior, communication, process, organization, or quality
- AGENTS.md creation, deletion, move, rename, or index contents

Update parent docs when parent-level structure, ownership, workflow, or child index changes. Update child docs when parent changes alter local rules. Remove stale or contradictory text immediately. Small edits that do not change behavior or contracts may leave docs unchanged, but the DOX pass still must happen.

## Hierarchy

- Root AGENTS.md is the DOX rail: project-wide instructions, global preferences, durable workflow rules, and the top-level Child DOX Index
- Child AGENTS.md files own domain-specific instructions and their own Child DOX Index
- Each parent explains what its direct children cover and what stays owned by the parent
- The closer a doc is to the work, the more specific and practical it must be

## Child Doc Shape

- Create a child AGENTS.md when a folder becomes a durable boundary with its own purpose, rules, responsibilities, workflow, materials, or quality standards
- Work Guidance must reflect the current standards of the project or user instructions; if there are no specific standards or instructions yet, leave it empty
- Verification must reflect an existing check; if no verification framework exists yet, leave it empty and update it when one exists

Default section order:

- Purpose
- Ownership
- Local Contracts
- Work Guidance
- Verification
- Child DOX Index

## Style

- Keep docs concise, current, and operational
- Document stable contracts, not diary entries
- Put broad rules in parent docs and concrete details in child docs
- Prefer direct bullets with explicit names
- Do not duplicate rules across many files unless each scope needs a local version
- Delete stale notes instead of explaining history
- Trim obvious statements, repeated rules, misplaced detail, and warnings for risks that no longer exist

## Closeout

1. Re-check changed paths against the DOX chain
2. Update nearest owning docs and any affected parents or children
3. Refresh every affected Child DOX Index
4. Remove stale or contradictory text
5. Run existing verification when relevant
6. Report any docs intentionally left unchanged and why

## User Preferences

When the user requests a durable behavior change, record it here or in the relevant child AGENTS.md

## Project Contracts

- **Architecture**: Local-network dubbing studio packaged as a single pure-Go static binary (`backend/cmd/dubdesk`) with an embedded Vue 3 SPA (`frontend/dist/` -> `backend/cmd/dubdesk/dist/`), SQLite WAL persistence, FFmpeg/ffprobe media pipeline, optional external `mpv` monitor, and optional Python `ai-worker` (`127.0.0.1:8787`).
- **Tooling & Environment**: Toolchain pinned in `mise.toml` (`go 1.27.4`, `node 26.13.1`, `pnpm 12.23.0`, `sqlc`, `golangci-lint`, `govulncheck`, `benchstat`, `air 1.67.5`, `go-arch-lint`, `ast-grep`, `actionlint`, `betterleaks`, `lychee`, `rumdl`, `lefthook`, `typos`, `jq`, `shellcheck`, `shfmt`, `oxlint`, `oxfmt`, `ruff`, `ty`, `uv`) and `flake.nix` (`nix develop` with `ffmpeg`, `sqlite`, `jq`, `shellcheck`, `shfmt`). Unified launcher `./start.sh` (`--dev` [auto-uses Air live-reload for Go + Vite HMR when Air is available, `--no-air` to opt out], `--build`, `--lan`, `--https`, `--no-open`, `--addr`, `--data-dir`, `--ffmpeg-path`). Optional standalone Go hot reload via `mise run dev:air` (Air config in `backend/.air.toml`, backend-only by default). Flags for dubdesk need a double `--` through the task: `mise run dev:air -- -- --dev-proxy http://127.0.0.1:5173`; directly from `backend/`: `mise exec -- air -- --dev-proxy http://127.0.0.1:5173`. Runtime state defaults to `.dubdesk-data/` (`DUBDESK_DATA_DIR`, gitignored).
- **Zero-CGo Invariant**: `CGO_ENABLED=0` is mandatory across all Go builds, tests, and CI (`.github/workflows/ci.yml`); only `mise run test:race` enables `CGO_ENABLED=1` exclusively for the `-race` test runner.
- **Portable Paths**: Portable project folders (`projects/<sanitized_slug>_<short_id>/`) must store only validated relative POSIX paths in SQLite, `project.json`, and DAW exports — never absolute filesystem paths.
- **OpenAPI 3.1 Contract**: The Go Huma v2 backend is the REST source of truth; schema or route changes require `mise run openapi` (`--dump-openapi ../frontend/openapi.json` + `openapi-typescript` -> `frontend/src/api/schema.d.ts`) and are verified by `mise run check:codegen`.
- **Browser Isolation Headers**: `Cross-Origin-Opener-Policy: same-origin` and `Cross-Origin-Embedder-Policy: credentialless` are enforced in both Go middleware (`backend/internal/api/router.go`) and the Vite dev server (`frontend/vite.config.ts`).
- **Kinopoisk Mirrors (test catalog function)**: Third `Каталог` tab `Зеркала КП` searches `kinokino.win`, `ggpoisk`, `kinopoisk.cx`, `kinopoisk.vip` (domains overridable via `DUBDESK_KINOPOISK_MIRRORS`; Kinobox-compatible API via `DUBDESK_KINOPOISK_MIRROR_API`, default `fbphdplay.top` + `fbcdnplayer.com`). Backend resolves clean original-audio HLS/MP4 streams and separate VTT/SRT/ASS files through an isolated, allowlisted provider; streams play via `/api/proxy/media`, subtitle files via `/api/projects/{id}/catalog/import-subtitles`. Rotating or dead mirrors degrade to per-host `ProviderStatus`, never break other catalog tabs.
- **UI Locale**: Russian primary UI copy (`<html lang="ru">`), retaining English for code identifiers and technical/DAW/provider terms (`HLS`, `Syncplay`, `Double-Ender`, `OPFS`, `REAPER .RPP`, `OpenTimelineIO`, `FFmpeg`, `mpv`, `ASS/SRT/VTT/CSV`, `Rythmo-Band`).
- **Root Ownership**: Owns `README.md`, `start.sh`, `mise.toml`, `flake.nix`, `.gitignore`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `lefthook.yml`, `sgconfig.yml`, `rules/`, `.betterleaks.toml`, `.lychee.toml`, `.rumdl.toml`, `_typos.toml`, and the gitignored `.dubdesk-data/` runtime directory.
- **Repo Verification**:
  - `mise run check:fast` (`lint:cgo`, `lint:backend`, `lint:arch`, `lint:ast`, `lint:frontend`, `fmt:frontend`, `test:backend`, `test:frontend`, `check:codegen`, `lint:shell`, `lint:ci`, `lint:docs`, `check:ai`)
  - `mise run check` (`check:fast` + `test:race`, `vuln`, `audit:frontend`, `lint:secrets`, `check:bundle`)
  - `DUBDESK_REQUIRE_FFMPEG=1 mise run test:backend` (fails if `ffmpeg`/`ffprobe` are missing)
  - `mise run fuzz` (`FuzzParseSubtitles`, `FuzzRewriteHLSAndDASH`, `FuzzValidateRelPathAndSlug`)
  - `mise run test:e2e` (Playwright Chromium smoke against `./backend/dist/dubdesk`)
  - `mise run lint:typos` and `mise run release` (cross-compiles `linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/arm64` into `backend/dist/` with `VERSION` stamped into `main.version`, defaulting to `dev`; GitHub Releases are automated via `.github/workflows/release.yml` on `v*` tag pushes or `workflow_dispatch`).

## Child DOX Index

- [backend/AGENTS.md](backend/AGENTS.md) — Pure-Go HTTP/WS server, SQLite WAL store, FFmpeg/mpv/audio/catalog/export/casting/subtitles packages, and embedded binary entrypoint.
- [frontend/AGENTS.md](frontend/AGENTS.md) — Vue 3 + TypeScript + Vite + Tailwind v4 SPA, OpenAPI typed client, real-time AudioWorklet, Pinia stores, and studio UI components.
- [ai-worker/AGENTS.md](ai-worker/AGENTS.md) — Optional Python FastAPI local AI daemon (Demucs M&E, WhisperX alignment, DeepFilterNet denoise).
- [docs/AGENTS.md](docs/AGENTS.md) — Architecture references, performance optimization plan, and historical design docs (`docs/plans/`).
