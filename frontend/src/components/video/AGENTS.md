# frontend/src/components/video

## Purpose

Player chrome, stage overlays, single-canvas cue timeline scrubber, fullscreen hover multi-lane timeline overlay, DOM subtitle fallback overlay, transport bar, volume control, shortcut popover, and playback/engine/sync composables mounted by `VideoMonitor.vue`.

## Ownership

- Owns `MonitorHeaderBar.vue`, `EpisodeSwitcher.vue`, `VideoSourcePopover.vue`, `SubtitleSourcePopover.vue`, `QualityPopover.vue`, `playerQuality.ts`, `VideoStageOverlays.vue`, `SubtitleOverlay.vue`, `VideoScrubber.vue`, `FullscreenTimelineOverlay.vue`, `fullscreenTimelineRenderer.ts`, `TransportBar.vue`, `VerticalVolumeControl.vue`, `HotkeysPopover.vue`, and composables `useVideoEngines.ts`, `useRoomPlaybackSync.ts`, `useVideoTransport.ts`, `useFullscreenTimeline.ts`, `usePlayerAutoHide.ts`.

## Local Contracts

- `MonitorHeaderBar.vue`: exports `EditorLayoutPreset` (`'simple' | 'montage' | 'watch'`, default `'simple'`) shared with `VideoMonitor.vue` and `EditorWorkspace.vue`; coordinates mutually exclusive in-stage popovers (`episode` / `video` / `subtitles` / `more`) dismissed via a shared `useDismissible` header ref and emits `popover-open-change` so `VideoMonitor` pins HUD visible while any popover is open.
- `EpisodeSwitcher.vue`: interactive `‹ | SxxExx ▾ | ›` control backed by `catalogStore.stepEpisode` / `switchToEpisode` and lazy `ensureMatchingDetailsForSnapshot()`; popover renders season tabs with episode counts, grid/list toggle, search filter (>12 episodes), and manual season/episode jump inside `stageContainerEl` (fullscreen-safe).
- `VideoSourcePopover.vue`: fullscreen-safe in-stage video source selector replacing the teleported modal; displays current site/quality badge, stream cleanliness filter, availability check (`POST /api/catalog/videos/check`), unified FHD-to-480p quality selector (`qualityOptions` / `activeQualityId`), site filter pills, cached stream list (matching active variant URLs), and quick footer actions (`URL / HLS`, `Локальный файл`, `Syncplay`). Exports `streamCleanBadge`.
- `QualityPopover.vue` & `playerQuality.ts`: fullscreen-safe upward quality selector in `TransportBar.vue` (always visible in `simple`, `watch`, and `montage` modes, pinning auto-hide while open) backed by pure `buildPlayerQualityState` / `effectiveVideoHeight` / `replaceLabelQuality` covering multi-URL provider variants (`1080p FHD` -> `480p SD`), adaptive HLS/DASH->HLS levels (`Авто` + `>= 480p`), and local project HLS (`1080p`/`720p`/`480p`), preserving playback position and play/pause state across URL/local switches.
- `SubtitleSourcePopover.vue`: fullscreen-safe in-stage subtitle source selector with quick toggles (`Титры`, `2-й язык`, `Стиль титров`), `Авто RU+EN`, local file upload, embedded MKV track extraction, language filter pills (`Все`/`RU`/`EN`), cached team/fansub track list with active checkmark, and 1-click `Основной` / `+2-й` import.
- `usePlayerAutoHide.ts`: hides `[data-testid="player-top-hud"]`, `[data-testid="player-bottom-hud"]`, and cursor (`cursor-none`) after `2500ms` of idle time during active video playback (`playing && hasVideo && !pinned && !chromeHovered`); wakes immediately on pointer move (`>= 2px`), keyboard activity, pause, HUD hover, or open popovers/overlays.
- `VideoStageOverlays.vue`: renders the 5 stage overlays (storyboard fallback with lazy/async image decoding and caption pill offset below top HUD, autoplay unlock prompt, catalog loading, upload status, drag-drop target) as fragment children of the theater stage.
- `useVideoEngines.ts`, `useRoomPlaybackSync.ts`, `useVideoTransport.ts`, `useFullscreenTimeline.ts`: isolate `hls.js`/JASSUB lifecycle (`attachEpoch`/`jassubEpoch`), export `HlsQualityOption` and `selectPreferredHlsLevel`, configure `Hls` with `capLevelToPlayerSize: false`, `startFragPrefetch: true`, tuned buffer/timeout limits, and expose `hlsLevels`/`selectedHlsLevel`/`activeHlsHeight`/`setHlsLevel` (retaining `>= 480p` levels when present) and optional `consumeStartPositionSec` for seamless URL-variant HLS switches; keep `MANIFEST_PARSED` `minAutoBitrate`/`startLevel` pinning (`>= 720p` highest level when available, `480p` fallback only when no `>= 720p` level exists), fatal HLS auto-proxy retry before catalog fallback, font-gated JASSUB activation (`snap.fonts.length > 0`), NTP anchor/drift-correction/Ready-Barrier hooks, playback/seek/rate/EOF/storyboard clock/mpv control, and fullscreen scrubber hover state while preserving `VideoMonitor.vue` DOM nesting required by `playback.test.ts` and `fullscreenTimeline.test.ts`.
- `VideoScrubber.vue`: renders all cue markers onto a single `<canvas>` (zero per-cue DOM `<button>` elements — enforced by `timeline.test.ts`), caches track `DOMRect` via `ResizeObserver`, performs O(log N) hover cue lookup, supports `suppressTooltip` and emits `hover-change` for fullscreen overlay sync, and animates progress/knob/tooltip with GPU-composited `scaleX`/`translate3d` (`will-change-transform`) and touch-friendly `h-7 sm:h-5` hit target on a translucent HUD surface (`bg-scrubber/80 backdrop-blur-md`).
- `FullscreenTimelineOverlay.vue`: exports `FullscreenTimelineMode` (`'actors' | 'characters'`); mounts above `VideoScrubber` on scrubber hover in fullscreen mode (`Таймлайн актёров (N)` default, toggleable to `Таймлайн персонажей (N)` and exposing `Показать персонажей` when `actors` mode shows only the `'__unassigned__'` lane), renders all lanes onto one `<canvas>` with floating lane pills, GPU-composited playhead/hover lines, centisecond timecode badge (`formatCentisecondsTimecode`), and O(log N) lane cue lookup.
- `SubtitleOverlay.vue`: live DOM subtitle overlay used whenever JASSUB is inactive (`snap.fonts.length === 0`) or in storyboard mode; accepts optional `controlsLiftPx` (`0` default; lifted cleanly above visible overlaid controls in `VideoMonitor.vue` and smoothly lowered on auto-hide), renders normalized `SubtitleStyle` fields, and scales proportionally to player stage height (1080p reference).
- `TransportBar.vue`, `VerticalVolumeControl.vue`, `HotkeysPopover.vue`: playback/seek/rate/fullscreen controls on a translucent HUD surface (`bg-panel/88 backdrop-blur-md`); when `simpleMode` is active (default `'simple'` / `'watch'` outside `compactRoomMode`), cue-step/loop/hotkeys buttons are hidden and speed uses a single compact `<select>` across all viewports; inline horizontal volume slider + wheel adjustment on `sm+` with touch-toggle vertical popover on `< sm` (`useDismissible`), and player shortcut reference (`useDismissible`) matching `App.vue` bindings.
- **Unified cinema toggle**: the `Режим Кино` button in `MonitorHeaderBar.vue` (`toggle-cinema`) and the `Во весь экран` button in `TransportBar.vue` (`toggle-fullscreen`) are both handled by `toggleCinema()` in `VideoMonitor.vue` — either one switches `EditorWorkspace` to the `watch` layout **and** requests/exits browser fullscreen on the stage container, then restores the previous layout on exit (including ESC). Stage double-click uses the same handler; `useFullscreenTimeline.ts` exposes `requestFullscreen`/`exitFullscreen` alongside `toggleFullscreen`.

## Work Guidance

- Never render per-cue DOM nodes inside `VideoScrubber.vue` or `FullscreenTimelineOverlay.vue`; keep `SubtitleOverlay.vue` style rendering aligned with `SubtitleStyle` and `frontend/src/utils/assClient.ts`.

## Verification

- `cd frontend && pnpm exec vitest run src/__tests__/timeline.test.ts src/__tests__/fullscreenTimeline.test.ts`
- `cd frontend && pnpm run typecheck`

## Child DOX Index

None.
