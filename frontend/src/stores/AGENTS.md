# frontend/src/stores

## Purpose

Centralized Pinia setup stores managing project snapshots, transport playback, collaborative room state, online catalog workflows, system health, and toast notifications.

## Ownership

- Owns `project.ts`, `transport.ts`, `room.ts`, `catalog.ts`, `system.ts`, `toast.ts`.

## Local Contracts

- **`project.ts` (`useProjectStore`)**: owns normalized `snapshot`, `workload`, `peaksCache` (every `PeakFile` MUST be wrapped in `markRaw()` so Vue does not proxy typed arrays), `selectedCueId`, and active video/fallback state. `loadAllPeaks` fetches `.peaks` with bounded concurrency (cap 4), per-track in-flight deduplication, and single-batch `peaksCache` commit. `snapshot` updates must replace the object reference (required by `CanvasTimeline` shallow watch). `trackStreamUrl` prefers `opus_rel_path || wav_rel_path`.
- **`transport.ts` (`useTransportStore`)**: owns playhead/rate/zoom/scroll/volume/loop/overlay toggles and singleton `mixer = new DubPreviewMixer()`. `registerHandlers(handlers)` lets mounted `VideoMonitor` claim `requestTogglePlay`/`requestSeek` and returns an identity-checked disposer.
- **`room.ts` (`useRoomStore`)**: owns `RoomClient`, `ChunkUploadQueue`, lazy `DoubleEnderRecorder`, Ready-Barrier orchestration (`startGroupRecord` -> `POST /sessions` -> `prepare_record` -> `prepareVideoHook` + mic init -> `ready_ack` -> `start_countdown` [starts capture 500ms before roll] -> `stopGroupRecord` -> flush + `POST /finalize`), and in-place `recorderDiag` field mutation (avoids reactive churn at 20.8 Hz). Reloads `projectStore.openProject` on `render_progress` (`completed`), `master_detected`, `take_added`, and finalize; forwards `mpv_event` into `client.sendTransport`.
- **`catalog.ts` (`useCatalogStore`)**: guards async search/inspect/open workflows with monotonic `loadSeq`/`inspectSeq` counters; `openItemInStudio` immediately clears stale video and pauses transport/room, fetches `/details` + `/videos` in parallel, falls back to AniLibria HLS or non-`original_only`, persists URL via `attach-url`, and batch-creates characters **before** importing best subtitles.
- **`system.ts` & `toast.ts`**: `useSystemStore` refreshes `/api/system/health` and updates FFmpeg config in place; `useToastStore` retains up to 5 toasts (`3800ms` default, `6000ms` for errors or action toasts).
- **Persistence**: no Pinia store writes to `localStorage` or `sessionStorage`.

## Work Guidance

- Wrap all typed-array peak buffers in `markRaw()`; replace `snapshot` rather than mutating nested arrays in place when `CanvasTimeline` must redraw; preserve `loadSeq`/`inspectSeq` stale-response cancellation in `catalog.ts`.

## Verification

- `cd frontend && pnpm exec vitest run src/__tests__/catalogToStudio.test.ts src/__tests__/timeline.test.ts`

## Child DOX Index

None.
