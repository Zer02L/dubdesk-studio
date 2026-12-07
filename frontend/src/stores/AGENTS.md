# frontend/src/stores

## Purpose

Centralized Pinia setup stores managing project snapshots, transport playback, collaborative room state, online catalog workflows, system health, and toast notifications.

## Ownership

- Owns `project.ts`, `transport.ts`, `room.ts`, `catalog.ts` + `catalog/` (`characterMatching.ts`, `mediaHelpers.ts`, `useTorrentCatalog.ts`), `system.ts`, `toast.ts`.

## Local Contracts

- **`project.ts` (`useProjectStore`)**: exports `episodeCharacterIds` / `charactersInCurrentEpisode` so casting UI counts and lists only characters with cues in the current episode; owns normalized `snapshot`, `workload`, `peaksCache` (every `PeakFile` MUST be wrapped in `markRaw()` so Vue does not proxy typed arrays), `selectedCueId`, `previewSubtitleStyle` (instant live CSS/ASS preview before debounced save), and active video/fallback state including `activeVideoSourceSite` (persisted via `attach-url` and restored from `codec_info_json`). Provides `refreshProjectSnapshot()` (updates snapshot/workload in place without tearing down active video), `openProject(id, { preserveVideo })`, and centralized cue CRUD (`createCueAt`, `duplicateCue`, `deleteCue` via `refreshProjectSnapshot` so active video is never reset); `updateSubtitleStyleLocal` / `activateSubtitleStyleLocal` mutate style state cleanly. `loadAllPeaks` fetches `.peaks` with bounded concurrency (cap 4), per-track in-flight deduplication, and single-batch `peaksCache` commit. `snapshot` updates must replace the object reference (required by `CanvasTimeline` shallow watch). `trackStreamUrl` prefers `opus_rel_path || wav_rel_path`.
- **`transport.ts` (`useTransportStore`)**: owns playhead/rate/zoom/scroll/volume/loop/overlay toggles and singleton `mixer = new DubPreviewMixer()`. `registerHandlers(handlers)` lets mounted `VideoMonitor` claim `requestTogglePlay`/`requestSeek` and returns an identity-checked disposer.
- **`room.ts` (`useRoomStore`)**: owns `RoomClient`, `ChunkUploadQueue`, lazy `DoubleEnderRecorder`, Ready-Barrier orchestration (`startGroupRecord` -> `POST /sessions` -> `prepare_record` -> `prepareVideoHook` + mic init -> `ready_ack` -> `start_countdown` [starts capture 500ms before roll] -> `stopGroupRecord` -> flush + `POST /finalize`), and in-place `recorderDiag` field mutation (avoids reactive churn at 20.8 Hz). Reloads `projectStore.openProject` on `render_progress` (`completed`), `master_detected`, `take_added`, and finalize; forwards `mpv_event` into `client.sendTransport`.
- **`catalog.ts` (`useCatalogStore`) + `catalog/`**: delegates pure character matching (`characterMatching.ts`), stream/release helpers (`mediaHelpers.ts`), and Nyaa/TorrServe workflow (`useTorrentCatalog.ts`) while re-exporting all public symbols from `catalog.ts`. Defaults `query` to `''` (top anime by rating); persists session-scoped `catalogPane` (`'list' | 'details'`), `selectedSeason`, and `selectedEpisode` across tab switches; guards async search/inspect/open workflows with monotonic `searchSeq`/`loadSeq`/`inspectSeq` counters and a 5-minute in-memory `searchCache`; tracks `charactersLoading` and `episodePrep` live preparation status (`loading|clean|subbed|dub|none`, `videoSourceSite`, subtitle count, character count). Exports `isDetailsMatchingSnapshot`, `buildCatalogItemFromSnapshot`, and `getSortedCatalogEpisodes`, and provides `matchingDetails`, `episodeList`, `getAdjacentEpisode`, `switchToEpisode`, and `stepEpisode` for player episode navigation (across seasons when catalog details are loaded, or via snapshot metadata fallback). `openItemInStudio` immediately clears stale video and pauses transport/room, maps movies to `season: 0, episode: 0`, fetches `/details` (skipping empty-character cached inspections) + `/videos` (with `title_romaji`/`title_ja`) in parallel, upgrades a subtitled initial stream if enrichment unlocks a clean no-subtitles stream, never falls back to AniLibria RU-dub HLS or non-`original_only`, persists URL + `source_site` via `attach-url`, passes `replace: true` to `/characters/batch` when `isDifferentProjectTitle` holds, runs universal `/api/catalog/characters/search` fallback (for series episode guests, empty casts, or `<3` anime characters), exposes `normalizeCharacterKey` / `dedupeAndRankCharacters` (name+alias dedupe across providers, keeps the illustrated variant, sorts avatars first then Main), applies them to all character imports, exposes `EPISODE_CAST_SOURCES` (`anime-cast-episode`, `imdb-cast-episode`), `pullCharactersForCurrentProject()` (treats those backend sources as authoritative for the requested S/E, otherwise filters the cast by character names/aliases found in the current episode's cues and falls back to main title cast capped at 24 when 0 cues match), and `enrichMissingCharacterAvatars()` (auto-backfills real anime/series `avatar_url`s for existing characters missing pictures via cast + per-character name lookup), and imports best subtitles with `type`. Also exposes `searchTorrents`, `inspectTorrent`, `loadTorrentFilesByMagnet`, and `playTorrentFile` (automatically extracts/syncs MKV or validated Crunchyroll/external subtitles via `importBestSubtitles`) for interactive Nyaa + TorrServe browsing.
- **`system.ts` & `toast.ts`**: `useSystemStore` refreshes `/api/system/health` and updates FFmpeg config in place; `useToastStore` retains up to 5 toasts (`3800ms` default, `6000ms` for errors or action toasts).
- **Persistence**: no Pinia store writes to `localStorage` or `sessionStorage`.

## Work Guidance

- Wrap all typed-array peak buffers in `markRaw()`; replace `snapshot` rather than mutating nested arrays in place when `CanvasTimeline` must redraw; preserve `loadSeq`/`inspectSeq` stale-response cancellation in `catalog.ts`.

## Verification

- `cd frontend && pnpm exec vitest run src/__tests__/catalogToStudio.test.ts src/__tests__/timeline.test.ts`

## Child DOX Index

None.
