# frontend/src/components/video

## Purpose

Player chrome, single-canvas cue timeline scrubber, DOM subtitle fallback overlay, transport bar, volume control, and shortcut popover mounted by `VideoMonitor.vue`.

## Ownership

- Owns `MonitorHeaderBar.vue`, `SubtitleOverlay.vue`, `VideoScrubber.vue`, `TransportBar.vue`, `VerticalVolumeControl.vue`, `HotkeysPopover.vue`.

## Local Contracts

- `MonitorHeaderBar.vue`: exports `EditorLayoutPreset` (`'montage' | 'balanced' | 'watch'`) shared with `VideoMonitor.vue` and `EditorWorkspace.vue`; owns online video source dropdown (`/api/catalog/videos`), audio track switcher, and URL/file/Syncplay/mpv/subtitle/Rythmo toggles.
- `VideoScrubber.vue`: renders all cue markers onto a single `<canvas>` (zero per-cue DOM `<button>` elements — enforced by `timeline.test.ts`), caches track `DOMRect` via `ResizeObserver`, performs O(log N) hover cue lookup, and animates progress/knob/tooltip with GPU-composited `scaleX`/`translate3d` (`will-change-transform`).
- `SubtitleOverlay.vue`: fallback DOM subtitle overlay used when JASSUB is unavailable or in storyboard mode; mirrors `SubtitleStyle` fields including `textColorFromActor` and `shadowColorFromActor`.
- `TransportBar.vue`, `VerticalVolumeControl.vue`, `HotkeysPopover.vue`: playback/seek/rate (`0.5x..2x`)/fullscreen controls, vertical hover volume slider, and player shortcut reference matching `App.vue` bindings.

## Work Guidance

- Never render per-cue DOM nodes inside `VideoScrubber.vue`; keep `SubtitleOverlay.vue` style rendering aligned with `SubtitleStyle` and `frontend/src/utils/assClient.ts`.

## Verification

- `cd frontend && pnpm exec vitest run src/__tests__/timeline.test.ts`
- `cd frontend && pnpm run typecheck`

## Child DOX Index

None.
