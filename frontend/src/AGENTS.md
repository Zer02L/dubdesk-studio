# frontend/src

## Purpose

Root of the Vue 3 TypeScript application: shell bootstrap, global hotkeys, typed OpenAPI client, WebSocket sync engine, theme tokens, subtitle/timeline math helpers, fallback storyboard assets, and Vitest suites.

## Ownership

- Owns `main.ts` and `App.vue`.
- Directly owns `api/` (`client.ts`, generated `schema.d.ts`), `composables/` (`useDismissible.ts`, `useViewport.ts`, `useGlobalHotkeys.ts`), `styles/main.css`, `sync/roomClient.ts`, `utils/` (`studioConstants.ts`, `assClient.ts`, `timelineMath.ts`, `videoSubtitleMatcher.ts`), `assets/images/` (3 WebP storyboard frames), and `__tests__/` (`castShare.test.ts`, `catalogToStudio.test.ts`, `chunkBuffer.test.ts`, `fullscreenTimeline.test.ts`, `kinopoiskMirrors.test.ts`, `peaks.test.ts`, `playback.test.ts`, `responsiveAndUi.test.ts`, `sync.test.ts`, `timeline.test.ts`, `videoSubtitleMatcher.test.ts`, `voiceSamples.test.ts`).
- Delegates `audio/`, `stores/`, and `components/` to child `AGENTS.md`.

## Local Contracts

- **App shell & hotkeys (`App.vue`, `composables/`)**: eagerly mounts `TopBar`, `MobileBottomNav`, and `ToastHost`; lazy-loads `EditorWorkspace` and all other views/modals via `defineAsyncComponent`. Uses `h-dvh w-full` full-viewport layout. Defaults active tab to `catalog` with guided transitions `catalog -> casting -> studio` (`Alt+Digit1..5` maps `catalog|casting|studio|room|export`), supports `?project=<id>&tab=<tab>` bootstrap, and delegates layout-independent `KeyboardEvent.code` shortcuts (suppressed in inputs/modals) to `useGlobalHotkeys` (`Space`, `KeyJ`/`KeyK`/`KeyL`, `ArrowLeft`/`ArrowRight`, `BracketLeft`/`BracketRight`, `Alt+ArrowUp/Down`, `Alt+Digit1..5`, `KeyN`/`KeyD`/`KeyM`/`KeyS`/`KeyR`, `?`, `Escape`). `useDismissible` handles click-outside/`Escape` for popovers and `useViewport` tracks mobile/compact/wide media breakpoints.
- **API client (`api/client.ts`)**: `openapi-fetch` same-origin client (`baseUrl: ''`), 33 exported DTO aliases (incl. `VideoQualityVariant`, `KPMirrorItem` / `KPMirrorSearchResponse` / `KPMirrorStreamResponse`), 12 Go nil-slice normalizers (`NonNullArrays<T>` coercing `null` arrays to `[]`, incl. `qualities` on video sources, `normalizeCatalogItem`, `normalizeKPMirrorSearchResponse`, `normalizeKPMirrorStreamResponse`), 8 URL builders (`proxiedImageUrl`, `proxiedMediaUrl`, `audioStreamUrl`, `peaksUrl`, `fontFileUrl`, `exportDownloadUrl`, `subtitleExportUrl`, `characterVoiceSampleUrl`), and 6 binary/multipart uploaders (`uploadChunkBinary`, `uploadSubtitlesMultipart`, `uploadMediaMultipart`, `uploadAudioTrackMultipart`, `uploadCueTakeMultipart`, `sendDiscordWebhookMultipart`).
- **Sync client (`sync/roomClient.ts`)**: monotonic `performance.timeOrigin + performance.now()` clock; 5-ping NTP burst (45ms spacing) on open and every 30s (`selectBestClockSample` min-RTT); pre-roll hold (`computeExpectedMediaSec`); 3-zone drift controller (`evaluateDriftCorrection`: `<60ms` [hysteresis `<25ms`] noop, `<=350ms` rate nudge `±3..5%`, `>350ms` hard seek + `rttMs/2000`); Syncplay SHA-256 fingerprint (`first 64KB + last 64KB + size`).
- **Styling (`styles/main.css`)**: Tailwind v4 `@theme` dark tokens (`canvas #0D0F13`, `canvas-deep #0A0C10`, `surface #14171D`, `panel #111318`, `scrubber #0F1218`, `amber-tint #18150E`, `overlay-*`, `scrollbar-thumb*`, `amber #F59E0B`, `record #DC2626`, `ready #16A34A`, `teal #14B8A6`) and enlarged readable text scale (`--text-xs: 0.8125rem`, `--text-sm: 0.9375rem`, `--text-base: 1.0625rem`), `.font-mono-tabular`, `.safe-pb`, `.no-scrollbar`, `.studio-slider` (with `@media (pointer: coarse)` touch thumb sizing), and `prefers-reduced-motion: reduce`.
- **Utils**: `studioConstants.ts` (palette, 7 fonts, gender/status meta, timecode formatters including `formatCentisecondsTimecode`, 3 WebP storyboard frames, `parseOriginalVideoCodecInfo`, subtitle normalization `normalizeSubtitleFontFamily`/`normalizeSubtitleBgMode`/`normalizeSubtitleBottomOffset` [`0..35` with `0.5%` precision]/`hexToRgba`, video source helpers `VIDEO_PROVIDER_SITE_MAP`/`PRIORITY_VIDEO_PROVIDERS`/`formatVideoSourceSite`/`isPriorityVideoSource`/`streamAvailabilityBadge` incl. `ru_yummyanime` -> `ru.yummyani.me`), `assClient.ts` (`buildClientASS` 1920×1080 ASS for JASSUB with normalized styles, actor colors, and `SecondaryText`), `videoSubtitleMatcher.ts` (Canvas 2D hardsub stroke detector `analyzeSubtitleFramePixels` / `detectVideoSubtitleFromElement`, priority resolver `resolveOriginalVideoSubtitleMatch` [`video-frame -> ass-header -> preset-fallback`], `formatVideoSubtitleMatchToast`), `timelineMath.ts` (`filterVisibleCues`, `buildPrefixMaxEnd`, `findActiveCue` O(log N)).
- **Tests (`__tests__/`)**: 12 Vitest files verifying chunk persistence and O(K) reads, DDPK peaks decoding, NTP/drift sync math, `VideoMonitor` playback/room sync/EOF handling + `selectPreferredHlsLevel`/`ru.yummyani.me` source priority + auto-hide HUD + episode switcher + video/subtitle source popovers + FHD-to-480p `QualityPopover`/`buildPlayerQualityState` switching with position preservation, fullscreen multi-lane hover timeline, timeline virtualization/`VideoScrubber` canvas/`markRaw` peaks, responsive timeline label width / cue CRUD video preservation / `BaseModal` / `CatalogView` mobile master-detail & session persistence / `EpisodeDetailsPane` season-episode constraints / `RoleAssignmentList` tools popover, Catalog -> Studio transfer / replace / YummyAnime original-audio default ranking & upgrade / character fallback / authoritative per-episode IMDb cast / episode-scoped casting / source site attribution / live subtitle styling / cross-script character matching & role localization / `skip_fanart` & `skip_check` optimizations, Kinopoisk-mirror search / stream resolution / studio handoff / subtitle import (`kinopoiskMirrors.test.ts`), cast-sheet Canvas rendering / Discord Markdown / webhook multipart upload (`castShare.test.ts`), character voice-sample playback / cycling / blob cache invalidation / batch prefetch (`voiceSamples.test.ts`), and hardsub frame detection / ASS fallback / letterbox pinning / styler calibration (`videoSubtitleMatcher.test.ts`).

## Work Guidance

- Never hand-edit `api/schema.d.ts`; keep all `apiClient` array-bearing responses normalized against Go `null` slices.
- Bind global hotkeys on `KeyboardEvent.code` so EN and RU layouts behave identically, and write all user-facing UI text in Russian.

## Verification

- `cd frontend && pnpm run typecheck && pnpm run test`

## Child DOX Index

- [audio/AGENTS.md](audio/AGENTS.md) — Offline OPFS/IDB chunk buffer, DDPK binary peaks decoder, pooled preview mixer, and Double-Ender AudioWorklet recorder.
- [stores/AGENTS.md](stores/AGENTS.md) — Pinia setup stores (`project`, `transport`, `room`, `catalog`, `system`, `toast`) and cross-store reactivity invariants.
- [components/AGENTS.md](components/AGENTS.md) — Studio views, Canvas timeline, video monitor, casting/catalog panels, and modals (with nested `video/`).
