# backend/internal/store

## Purpose

SQLite WAL persistence layer, embedded goose migrations, `sqlc` typed queries, portable project filesystem layout, path/slug sanitization, atomic file writes, and `reaper_watch/` monitoring.

## Ownership

- Owns `db.go`, `project_fs.go`, `sanitize.go`, `reaper_watch.go`, `store_test.go`.
- Directly owns `migrations/` (`00001_initial_schema.sql`, `00002_dubstudio_fields.sql`, `00003_perf_indexes.sql`, `00004_episode_media_type.sql`), `queries/` (5 `.sql` files), and generated `sqlc/` (`db.go`, `models.go`, `*.sql.go`).

## Local Contracts

- **SQLite pools & PRAGMAs (`db.go`)**: `modernc.org/sqlite` URI with `journal_mode(WAL)`, `busy_timeout(5000)`, `synchronous(NORMAL)`, `foreign_keys(1)`. Dual pools prevent `SQLITE_BUSY`: `Writer` (`MaxOpenConns=1`, `MaxIdleConns=1`), `Reader` (`MaxOpenConns=4`, `MaxIdleConns=4`). Embedded `migrations/*.sql` run automatically via `goose` inside `Open`. `ExecTx` executes transactions on `Writer`.
- **Schema & queries**: 12 tables (`projects`, `episodes`, `media_assets`, `actors`, `characters`, `cues`, `cue_takes`, `audio_tracks`, `recording_sessions`, `subtitle_styles`, `render_jobs`, `catalog_cache`). `00002_dubstudio_fields.sql` adds `episodes.anidb_id`, `actors.gender`, `characters.{gender,avatar_url,aliases_json}`. `00003_perf_indexes.sql` adds 6 covering/sort indexes verified by `TestPerfIndexesExplainQueryPlan` (zero `SCAN` or forbidden `USE TEMP B-TREE`). `00004_episode_media_type.sql` adds `episodes.media_type` (`'anime' | 'series' | 'movie'`, default `'anime'`). Bulk cue/character mutations (`ShiftCuesByProject`, `SwapCueLanguagesByProject`, `DeleteCharactersByProject`) run in single SQL statements.
- **Portable filesystem & sanitization (`project_fs.go`, `sanitize.go`)**: `ProjectFS` (`<dataDir>/projects`) creates `media/proxy_stream`, `subtitles/fonts`, `stems`, `peaks`, `exports`, `reaper_watch` and `project.json` (`schema_version: 1`). `SanitizeSlug` strips illegal/control chars (including unsafe characters inside `shortID`), caps 80 runes, prefixes Windows reserved names (`CON/PRN/AUX/NUL/COM1..9/LPT1..9`) with `proj_`, and appends `_<shortID>`. `ValidateRelPath` + `Resolve` reject empty paths, NUL (`\x00`) bytes, `\`, leading `/`, drive letters, and `..` escapes. `AtomicWriteFile` writes `.tmp-*`, syncs, and renames with 5 backoff retries (`50..150ms`) for Windows sharing locks.
- **Reaper watch (`reaper_watch.go`)**: `fsnotify` watches `Create|Write|Rename` for `.wav/.flac/.ogg/.opus/.mp3` (ignoring dotfiles/dirs/0-byte files) with `400ms` debounce and file-size stabilization before firing `onMaster`.

## Work Guidance

- Never hand-edit `sqlc/*.go`; place schema changes in numbered goose migrations in `migrations/`, update `queries/*.sql`, run `mise run sqlc`, and keep `TestPerfIndexesExplainQueryPlan` green.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/store`
- `cd backend && CGO_ENABLED=0 go test -run='^$' -fuzz='^FuzzValidateRelPathAndSlug$' -fuzztime=10s ./internal/store`
- `mise run sqlc` (after SQL schema or query edits)

## Child DOX Index

None.
