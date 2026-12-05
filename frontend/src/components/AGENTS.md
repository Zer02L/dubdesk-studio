# frontend/src/components

## Purpose

Vue 3 UI views, studio timeline, video/subtitle/audio workspace panels, casting and catalog screens, recording room, DAW export panel, and dialogs.

## Ownership

- Owns all 19 top-level `.vue` components: `TopBar.vue`, `EditorWorkspace.vue`, `VideoMonitor.vue`, `CanvasTimeline.vue`, `CueScriptPanel.vue`, `CueInspector.vue`, `SubtitleStylerPanel.vue`, `ActorRoomView.vue`, `RythmoBand.vue`, `RmsMeterBar.vue`, `CatalogView.vue`, `CastingPanel.vue`, `ExportDawPanel.vue`, `VideoUrlModal.vue`, `OnlineAudioModal.vue`, `ExportModal.vue`, `SystemModal.vue`, `HotkeysModal.vue`, `ToastHost.vue`.
- Directly owns `casting/` (`RoleAssignmentList.vue`, `ActorWorkloadPanel.vue`, `AnidbCharacterSearchPanel.vue`), `catalog/` (`CatalogSearchPane.vue`, `EpisodeDetailsPane.vue`), and `timeline/` (`TimelineToolbar.vue`, `timelineRenderer.ts`, `useTimelineInteractions.ts`).
- Delegates player chrome, scrubber, overlays, and playback/engine/sync composables to [video/AGENTS.md](video/AGENTS.md).

## Local Contracts

- **Studio shell & timeline**:
  - `TopBar.vue`: exports `StudioTab` (`studio|catalog|casting|room|export`), project switcher + two-click delete popover, tab badges, and LAN invite copy.
  - `EditorWorkspace.vue`: exports `InspectorTab` (`style|roles|cue`), 3-column desktop layout + `EditorLayoutPreset` (`montage|balanced|watch`) + narrow-screen slide-over drawer + bottom `CanvasTimeline`.
  - `CanvasTimeline.vue` + `timeline/`: DPR-aware Canvas 2D (`characters|actors|audio`), shallow watches only (no `{ deep: true }`), cached `DOMRect` via `ResizeObserver`, pointer capture for cue move/resize (min `150ms`) and scrub, `filterVisibleCues` virtualization, binary `.peaks` drawing, `Ctrl/Meta+Wheel` zoom (`8..180 px/s`).
  - `CueScriptPanel.vue`: virtualizes DOM when `filteredCues.length > 200` (`OVERSCAN = 8`, `contain: layout style`), O(log N) active cue highlight via `buildPrefixMaxEnd`/`findActiveCue`.
- **Media & recording**:
  - `VideoMonitor.vue` + `video/`: mounts theater stage, `MonitorHeaderBar`, `VideoStageOverlays`, `SubtitleOverlay`, `RythmoBand`, `FullscreenTimelineOverlay`, `VideoScrubber`, and `TransportBar`; delegates `hls.js`/`jassub` lifecycle (`useVideoEngines`), transport/virtual-clock/mpv (`useVideoTransport`), NTP drift/Ready-Barrier sync (`useRoomPlaybackSync`), and fullscreen hover overlay (`useFullscreenTimeline`) to composables under `video/`. Preserves monotonic `attachEpoch`/`jassubEpoch` guards, JASSUB worker reuse via `renderer.setTrack()` (`130ms` debounce), synchronous user-gesture `video.play()`, clean EOF rewind, `NotAllowedError`-only `autoplayBlocked`, `400ms` drift-correction loop, catalog fallback + CORS proxy retry, Syncplay local file fingerprint, drag-drop upload -> HLS, external `mpv`, and `DubPreviewMixer`.
  - `ActorRoomView.vue`: autoplay unlock gate, Ready-Barrier recording controls, 10s 4-click clap latency calibration wizard (persists `dubdesk_latency_<actorId>` to `localStorage` + `PATCH /api/actors/{id}`), hosts `RythmoBand` (`140 px/s` scroll across `24%` hit line) and isolated `RmsMeterBar` (GPU `scaleX` leaf preventing 20.8 Hz parent re-renders).
  - `CueInspector.vue`: `Ctrl+Enter` saves cue text; single-cue `MediaRecorder` (`audio/webm;codecs=opus`) take recording + upload/audition.
- **Domain sub-panels & modals**:
  - `casting/`: `RoleAssignmentList.vue` (`compact` mode reused in `EditorWorkspace`), `ActorWorkloadPanel.vue` (`<0.8s` conflict jump emits `jump-to-time`), `AnidbCharacterSearchPanel.vue` (deduped batch import).
  - `catalog/`: `CatalogSearchPane.vue` (provider badges, `Enter`/`Space` open), `EpisodeDetailsPane.vue` (4 sub-tabs: `episodes|videos|subtitles|characters`, delegates studio handoff to `catalogStore.openItemInStudio`).
  - `SubtitleStylerPanel.vue`, `ExportDawPanel.vue` (imports multi-track external audio with bounded concurrency cap 2 and partial-failure reporting), `SystemModal.vue`, `HotkeysModal.vue`, `VideoUrlModal.vue`, `OnlineAudioModal.vue`, `ExportModal.vue`, `ToastHost.vue` (`aria-live="polite"`).

## Work Guidance

- Never add `{ deep: true }` watchers on `projectStore.snapshot` or cue lists in `CanvasTimeline.vue`.
- Isolate high-frequency meter/scrubber updates to GPU-composited transforms (`scaleX`/`translate3d`) and keep all visible UI copy in Russian.

## Verification

- `cd frontend && pnpm run typecheck`
- `cd frontend && pnpm exec vitest run src/__tests__/timeline.test.ts`

## Child DOX Index

- [video/AGENTS.md](video/AGENTS.md) — Video monitor chrome, single-canvas cue scrubber, fullscreen hover multi-lane timeline, DOM subtitle fallback overlay, transport/volume controls, and hotkeys popover.
