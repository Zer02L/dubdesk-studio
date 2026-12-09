# frontend/src/components/video

## Purpose

Player chrome, stage overlays, single-canvas cue timeline scrubber, fullscreen hover multi-lane timeline overlay, DOM subtitle fallback overlay, transport bar, volume control, shortcut popover, and playback/engine/sync composables mounted by `VideoMonitor.vue`.

## Ownership

- Owns `MonitorHeaderBar.vue`, `EpisodeSwitcher.vue`, `OnlineSourcesModal.vue`, `VideoStageOverlays.vue`, `SubtitleOverlay.vue`, `VideoScrubber.vue`, `FullscreenTimelineOverlay.vue`, `fullscreenTimelineRenderer.ts`, `TransportBar.vue`, `VerticalVolumeControl.vue`, `HotkeysPopover.vue`, and composables `useVideoEngines.ts`, `useRoomPlaybackSync.ts`, `useVideoTransport.ts`, `useFullscreenTimeline.ts`.

## Local Contracts

- `MonitorHeaderBar.vue`: exports `EditorLayoutPreset` (`'montage' | 'balanced' | 'watch'`) shared with `VideoMonitor.vue` and `EditorWorkspace.vue`; renders an episode switcher (`‹ | SxxExx | ›` + quick episode jump dropdown when `catalogStore.episodeList.length > 1`, hidden in `compactRoomMode` and for movies) backed by `catalogStore.stepEpisode` / `switchToEpisode`; displays prominent `Источник: <site>` badge for active stream alongside `sourceBadge`; owns online video source picker (queries `/api/catalog/videos` using real `media_type`/season/episode, displays `Источник: <site>`, `Приоритет`, stream cleanliness badges & `Без вшитых сабов` filter), audio track switcher, explicit `Настроить титры` button emitting `open-subtitle-styler`, `< xl` `Ещё` overflow menu (`useDismissible`), `< md` cinema button, and URL/file/Syncplay/mpv/subtitle/Rythmo toggles. The online-sources picker renders inside `BaseModal.vue` (`max-width="2xl"`), so it never overlaps the monitor or cue script and handles backdrop/`Escape`/`X` closing uniformly.
- `VideoStageOverlays.vue`: renders the 5 stage overlays (storyboard fallback with lazy/async image decoding, autoplay unlock prompt, catalog loading, upload status, drag-drop target) as fragment children of the theater stage.
- `useVideoEngines.ts`, `useRoomPlaybackSync.ts`, `useVideoTransport.ts`, `useFullscreenTimeline.ts`: isolate `hls.js`/JASSUB lifecycle (`attachEpoch`/`jassubEpoch`), export `selectPreferredHlsLevel` and configure `Hls` with `capLevelToPlayerSize: false` + `MANIFEST_PARSED` `minAutoBitrate`/`startLevel` pinning (`>= 720p` highest level when available, `480p` fallback only when no `>= 720p` level exists), fatal HLS auto-proxy retry before catalog fallback, font-gated JASSUB activation (`snap.fonts.length > 0`), NTP anchor/drift-correction/Ready-Barrier hooks, playback/seek/rate/EOF/storyboard clock/mpv control (including applying pending pre-mount `transport.currentTimeSec` on `loadedmetadata` when `!roomStore.connected`), and fullscreen scrubber hover state while preserving `VideoMonitor.vue` DOM nesting required by `playback.test.ts` and `fullscreenTimeline.test.ts`.
- `VideoScrubber.vue`: renders all cue markers onto a single `<canvas>` (zero per-cue DOM `<button>` elements — enforced by `timeline.test.ts`), caches track `DOMRect` via `ResizeObserver`, performs O(log N) hover cue lookup, supports `suppressTooltip` and emits `hover-change` for fullscreen overlay sync, and animates progress/knob/tooltip with GPU-composited `scaleX`/`translate3d` (`will-change-transform`) and touch-friendly `h-7 sm:h-5` hit target.
- `FullscreenTimelineOverlay.vue`: exports `FullscreenTimelineMode` (`'actors' | 'characters'`); mounts above `VideoScrubber` on scrubber hover in fullscreen mode (`Таймлайн актёров (N)` default, toggleable to `Таймлайн персонажей (N)` and exposing `Показать персонажей` when `actors` mode shows only the `'__unassigned__'` lane), renders all lanes onto one `<canvas>` with floating lane pills, GPU-composited playhead/hover lines, centisecond timecode badge (`formatCentisecondsTimecode`), and O(log N) lane cue lookup.
- `SubtitleOverlay.vue`: live DOM subtitle overlay used whenever JASSUB is inactive (`snap.fonts.length === 0`) or in storyboard mode; renders normalized `SubtitleStyle` fields (fonts, percent `bottomOffset`, `none|per-line|box` `bgMode` + `bgColor`/`bgOpacity`/`bgBlur`, `outlineEnabled`, `shadowEnabled`, `speakerColorFromTrack`, `textColorFromActor`, `shadowColorFromActor`, `showSecondaryLang`) and automatically scales all pixel-based typography, outline/shadow, padding, radius, and speaker badge sizes proportionally to the player stage's effective height (`ResizeObserver` + `videoAspect` in `VideoMonitor.vue`, 1080p reference).
- `TransportBar.vue`, `VerticalVolumeControl.vue`, `HotkeysPopover.vue`: playback/seek/rate (`0.5x..2x` buttons on `sm+`, `<select>` on `< sm`)/fullscreen controls, inline horizontal volume slider + wheel adjustment on `sm+` with touch-toggle vertical popover on `< sm` (`useDismissible`), and player shortcut reference (`useDismissible`) matching `App.vue` bindings.
- **Unified cinema toggle**: the `Режим Кино` button in `MonitorHeaderBar.vue` (`toggle-cinema`) and the `Во весь экран` button in `TransportBar.vue` (`toggle-fullscreen`) are both handled by `toggleCinema()` in `VideoMonitor.vue` — either one switches `EditorWorkspace` to the `watch` layout **and** requests/exits browser fullscreen on the stage container, then restores the previous layout on exit (including ESC). Stage double-click uses the same handler; `useFullscreenTimeline.ts` exposes `requestFullscreen`/`exitFullscreen` alongside `toggleFullscreen`.

## Work Guidance

- Never render per-cue DOM nodes inside `VideoScrubber.vue` or `FullscreenTimelineOverlay.vue`; keep `SubtitleOverlay.vue` style rendering aligned with `SubtitleStyle` and `frontend/src/utils/assClient.ts`.

## Verification

- `cd frontend && pnpm exec vitest run src/__tests__/timeline.test.ts src/__tests__/fullscreenTimeline.test.ts`
- `cd frontend && pnpm run typecheck`

## Child DOX Index

None.
