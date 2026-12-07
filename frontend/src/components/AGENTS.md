# frontend/src/components

## Purpose

Vue 3 UI views, studio timeline, video/subtitle/audio workspace panels, casting and catalog screens, recording room, DAW export panel, and dialogs.

## Ownership

- Owns all 19 top-level `.vue` components: `TopBar.vue`, `EditorWorkspace.vue`, `VideoMonitor.vue`, `CanvasTimeline.vue`, `CueScriptPanel.vue`, `CueInspector.vue`, `SubtitleStylerPanel.vue`, `ActorRoomView.vue`, `RythmoBand.vue`, `RmsMeterBar.vue`, `CatalogView.vue`, `CastingPanel.vue`, `ExportDawPanel.vue`, `VideoUrlModal.vue`, `OnlineAudioModal.vue`, `ExportModal.vue`, `SystemModal.vue`, `HotkeysModal.vue`, `ToastHost.vue`.
- Directly owns `casting/` (`RoleAssignmentList.vue`, `ActorWorkloadPanel.vue`, `AnidbCharacterSearchPanel.vue`, `CharacterAvatarGalleryModal.vue`), `catalog/` (`CatalogSearchPane.vue`, `EpisodeDetailsPane.vue`, `TorrentSearchPane.vue`, `TorrentDetailsPane.vue`), and `timeline/` (`TimelineToolbar.vue`, `timelineRenderer.ts`, `useTimelineInteractions.ts`).
- Delegates player chrome, scrubber, overlays, and playback/engine/sync composables to [video/AGENTS.md](video/AGENTS.md).

## Local Contracts

- **Studio shell & timeline**:
  - `TopBar.vue`: exports `StudioTab` (`catalog|casting|studio|room|export`) ordered around the 3-step flow (`1 Каталог`, `2 Роли` with `assigned/total` badge, `3 Плеер`, plus `Комната`, `DAW`), project switcher + two-click delete popover, `Фильм` badge for movies, and LAN invite copy.
  - `EditorWorkspace.vue`: exports `InspectorTab` (`style|roles|cue`, defaulting to `'style'`), 3-column desktop layout + `EditorLayoutPreset` (`montage|balanced|watch`) + right slide-over `SubtitleStylerPanel` drawer in `balanced`/`watch` + narrow-screen slide-over drawer + bottom `CanvasTimeline`.
  - `CanvasTimeline.vue` + `timeline/`: DPR-aware Canvas 2D (`characters|actors|audio`), shallow watches only (no `{ deep: true }`), cached `DOMRect` via `ResizeObserver`, pointer capture for cue move/resize (min `150ms`) and scrub, `filterVisibleCues` virtualization, binary `.peaks` drawing, `Ctrl/Meta+Wheel` zoom (`8..180 px/s`).
  - `CueScriptPanel.vue`: virtualizes DOM when `filteredCues.length > 200` (`OVERSCAN = 8`, `contain: layout style`), O(log N) active cue highlight via `buildPrefixMaxEnd`/`findActiveCue`.
- **Media & recording**:
  - `VideoMonitor.vue` + `video/`: mounts theater stage, `MonitorHeaderBar`, `VideoStageOverlays`, `SubtitleOverlay`, `RythmoBand`, `FullscreenTimelineOverlay`, `VideoScrubber`, and `TransportBar`; delegates `hls.js`/`jassub` lifecycle (`useVideoEngines`), transport/virtual-clock/mpv (`useVideoTransport`), NTP drift/Ready-Barrier sync (`useRoomPlaybackSync`), and fullscreen hover overlay (`useFullscreenTimeline`) to composables under `video/`. Preserves monotonic `attachEpoch`/`jassubEpoch` guards, JASSUB worker reuse via `renderer.setTrack()` (`130ms` debounce), synchronous user-gesture `video.play()`, clean EOF rewind, `NotAllowedError`-only `autoplayBlocked`, `400ms` drift-correction loop, catalog fallback + CORS proxy retry, Syncplay local file fingerprint, drag-drop upload -> HLS, external `mpv`, and `DubPreviewMixer`. The header `Режим Кино` and transport `Во весь экран` buttons share one `toggleCinema()` action: it drives both the `watch` layout owned by `EditorWorkspace` and browser fullscreen on the stage, restoring the previous preset on exit (including ESC).
  - `ActorRoomView.vue`: autoplay unlock gate, Ready-Barrier recording controls, 10s 4-click clap latency calibration wizard (persists `dubdesk_latency_<actorId>` to `localStorage` + `PATCH /api/actors/{id}`), hosts `RythmoBand` (`140 px/s` scroll across `24%` hit line) and isolated `RmsMeterBar` (GPU `scaleX` leaf preventing 20.8 Hz parent re-renders).
  - `CueInspector.vue`: `Ctrl+Enter` saves cue text; single-cue `MediaRecorder` (`audio/webm;codecs=opus`) take recording + upload/audition.
- **Domain sub-panels & modals**:
  - `CastingPanel.vue` + `casting/`: Step-2 header with `episodePrep` video cleanliness & `Источник: <site>` chip, assigned role count scoped to the current episode, and primary CTA `Перейти в плеер и к озвучке →` (`go-to-player`) plus `go-to-room`/`back-to-catalog`. `RoleAssignmentList.vue` (`compact` mode reused in `EditorWorkspace`, episode-scoped casting by default with filter pills ordered `В этой серии` → `Без актёра` → `Все` (last shows whole-title characters), cue-count then avatar-first then role/name sort, `charactersLoading` indicator + one-click `Каст серии`, clickable character portrait opening `CharacterAvatarGalleryModal.vue` with title-scoped & character-verified multi-source portrait gallery (`avatars`) plus Danbooru/Safebooru fan art, editable title filter, custom HTTPS URL, and clear, zero-actor hint banner, `refreshProjectSnapshot()`), `ActorWorkloadPanel.vue` (auto-expands add-actor form when empty, inline card editing: dblclick name rename, color swatch/custom picker popover, voice-type dropdown + custom input, `<0.8s` conflict banner with jump-to-time & one-click `Устранить автоподбором`, `refreshProjectSnapshot()`), `AnidbCharacterSearchPanel.vue` (Shikimori/AniList/AniDB/TVmaze/Wikidata results deduped by normalized name/alias with illustrated variants first, batch import with explicit `Каст текущей серии · SxxExx` and title-based `Весь каст тайтла` actions plus a source badge showing whether results are episode-scoped; `RoleAssignmentList` toolbar exposes one-click `Каст серии` pull and labels it as current-episode scope).
  - `CatalogView.vue` + `catalog/`: switches between `Каталог` and `Торренты (Nyaa)` (`TorrentSearchPane.vue` with `raw`/`clean_web`/`all` filters + `TorrServe` status, `TorrentDetailsPane.vue` with magnet input, batch file listing, and 1-click `В плеер` streaming); selecting a catalog item inspects details/episodes; `CatalogSearchPane.vue` (provider badges, score source label/tooltip, clear-search button, `"Топ аниме по оценкам"` default state, `Enter`/`Space` inspect), `EpisodeDetailsPane.vue` (season tabs, `score_sources` rating pills, stream cleanliness filter `Только без вшитых субтитров`, explicit `Источник: <site>` + `Приоритет` badges and site-labeled status pills, `"Подтянуть из баз"` in Characters tab (results deduped by normalized name/alias with illustrated variants kept), direct `Распределить роли →` & `Сразу в плеер` CTAs, delegating handoff to `catalogStore.openItemInStudio`).
  - `SubtitleStylerPanel.vue` (instant `previewSubtitleStyle` updates + 500ms debounced PATCH without video reload; normalized font/bgMode/bottomOffset), `ExportDawPanel.vue` (imports multi-track external audio with bounded concurrency cap 2 and partial-failure reporting), `SystemModal.vue`, `HotkeysModal.vue`, `VideoUrlModal.vue` (extracts hostname via `formatVideoSourceSite`), `OnlineAudioModal.vue`, `ExportModal.vue`, `ToastHost.vue` (`aria-live="polite"`).

## Work Guidance

- Never add `{ deep: true }` watchers on `projectStore.snapshot` or cue lists in `CanvasTimeline.vue`.
- Isolate high-frequency meter/scrubber updates to GPU-composited transforms (`scaleX`/`translate3d`) and keep all visible UI copy in Russian.

## Verification

- `cd frontend && pnpm run typecheck`
- `cd frontend && pnpm exec vitest run src/__tests__/timeline.test.ts`

## Child DOX Index

- [video/AGENTS.md](video/AGENTS.md) — Video monitor chrome, single-canvas cue scrubber, fullscreen hover multi-lane timeline, DOM subtitle fallback overlay, transport/volume controls, and hotkeys popover.
