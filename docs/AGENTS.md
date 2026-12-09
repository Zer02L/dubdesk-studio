# docs

## Purpose

Architecture design plans, shared pitfall catalogs, and performance optimization benchmarks for DubDesk Studio.

## Ownership

- Owns `docs/` and `docs/plans/` directly (sole subdirectory; no separate `docs/plans/AGENTS.md`).

## Local Contracts

- `docs/anime-sources.md` — Curated list of external anime search directories and resource hubs, including the Kinopoisk-mirror test function (rotating domains via `DUBDESK_KINOPOISK_MIRRORS`, shared Kinobox API via `DUBDESK_KINOPOISK_MIRROR_API`, clean original-audio streams and standalone subtitle files).
- `docs/plans/00-shared-architecture-and-pitfalls.md` — Active reference: portable folder layout, SQLite WAL schema, Vue 3 + JASSUB + Canvas 2D + OPFS Double-Ender architecture, Room Sync & Ready-Barrier protocol, 2-stage FFmpeg render, `.RPP`/`.otio` rules, and 15 cross-stack pitfalls.
- `docs/plans/01-backend-go.md` — Active reference for the chosen Go backend architecture and package layering (`subtitles`/`casting`/`export` pure; `store` owns paths; `proc` owns process trees). Note: the actual repo uses `mise.toml` + `pnpm` + Go 1.27 rather than early draft `npm ci`/Go 1.24 examples.
- `docs/plans/02-backend-dotnet.md` — Historical unchosen Plan B (.NET 9/10); retain as archive only and do not treat as active contract.
- `docs/plans/03-performance-optimization-plan.md` — Executed 4-phase performance optimization plan (Canvas shallow watch, `markRaw` peaks, `CueScriptPanel` virtualization, single-canvas `VideoScrubber`, streaming `PeakBuilder`, `JASSUB` reuse, HTTP compression/cache, `ChunkStorageDriver` split, SQLite `00003` indexes, streaming upload, RenderQueue semaphore); Section 4 serves as the active regression verification checklist.
- `docs/plans/04-tooling-and-quality-gates-plan.md` — Executed tooling and quality-gates roadmap (`oxlint`/`oxfmt`, expanded `golangci-lint` v2, `go-arch-lint`, `ast-grep`, `test:race`, `check:codegen`, `ruff`/`ty`/`pytest` for `ai-worker`, `lefthook`/`shellcheck`/`shfmt`/`actionlint`/`betterleaks`/`lychee`/`rumdl`/`typos`, Go fuzz targets, synthetic `ffmpeg` media/audio tests, and Playwright E2E).
- `docs/plans/README.md` — Historical Go-vs-.NET comparison matrix (pre-dates `03-performance-optimization-plan.md`).

## Work Guidance

- Keep active architecture docs aligned with actual invariants when structural contracts change; do not edit historical `02-backend-dotnet.md`.

## Verification

- `mise run lint:docs` (`lychee --config .lychee.toml` + `rumdl check --config .rumdl.toml`)

## Child DOX Index

None.
