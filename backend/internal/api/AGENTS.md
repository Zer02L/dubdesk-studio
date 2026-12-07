# backend/internal/api

## Purpose

HTTP REST, OpenAPI 3.1, media/audio streaming, SSRF-hardened proxy, and WebSocket edge layer.

## Ownership

- Owns `router.go` (`Dependencies`, `Server`, `NewServer`, `Handler`, `OpenAPIJSON`, `CloseMPVAll`), route and helper modules (`system.go`, `projects.go`, `project_dtos.go`, `project_snapshot.go`, `casting.go`, `casting_characters.go`, `casting_analysis.go`, `subtitles.go`, `subtitle_styles.go`, `subtitles_io.go`, `cue_takes.go`, `media.go`, `media_stream.go`, `audio.go`, `audio_io.go`, `export.go`, `render.go`, `catalog.go`, `catalog_import.go`, `proxy.go`, `proxy_ssrf.go`, `proxy_torrserve.go`, `proxy_hls.go`, `proxy_dash.go`, `mpv.go`, `ai.go`), and `api_test.go`, `proxy_test.go`.

## Local Contracts

- **Router & middleware (`router.go`)**: `chi.NewRouter()` wrapped by `humachi.New` (`DubDesk Studio API` `2.0.0`, `/docs`, `/openapi.json`, `/openapi.yaml`). Global middleware: `Recoverer` -> `Compress(5, application/json, application/javascript, text/javascript, text/css, text/html, application/wasm, image/svg+xml)` -> `coopCoepMiddleware` (`Cross-Origin-Opener-Policy: same-origin`, `Cross-Origin-Embedder-Policy: credentialless`). `r.NotFound` returns 404 on `/api/*` and `/ws/*`, delegating all other routes to `deps.Frontend`.
- **Route surface**:
  - Huma typed REST: System (`/api/system/health`, `/api/system/ffmpeg/configure`), Projects (`/api/projects`, `/demo`, `/{id}` [`EpisodeDTO.MediaType`]), Casting (actors, characters, batch dedup via shared `charNameMatcher` [exact, `NormalizeCharNameKey`, order-insensitive `sortedCharTokenKey`, unambiguous tokens] with avatar-bearing variant kept and avatar upgrade on re-import, `replace` + inferred gender fallback, workload, autobalance restricted to characters with cues in the current episode, classify-genders), Subtitles (cues CRUD, shift, swap-languages, subtitle-styles CRUD/activate [blocks deleting `IsBuiltin == 1`], cue take delete), Media (`attach-url` [persists `source_site`], `hls/start`, `fonts`, `subtitles/extract` [supports both `original_video` and `online_stream` via `resolveActiveVideoSource`]), Audio (`sessions`, `finalize` [broadcasts `take_added`], `audio-tracks`, `import-url`), Render (`render` [async `RenderQueue`, broadcasts `render_progress`], `render-jobs`, `cancel`), Catalog (`search`, `details`, `subtitles`, `videos` [`title_romaji`/`title_ja`], `audio`, `characters/search`, `torrents/search`, `torrents/files`, `import-subtitles`, `import-best-subtitles` [prefers embedded MKV tracks via `probeAndExtractMKVSubtitles` and validates external subs against active video duration/filename]), MPV (`mpv/start`, `mpv/command` [`seek|pause|rate|stop`]), AI (`/api/ai/health`, `/api/projects/{id}/ai/jobs`, `/api/ai/jobs/{jobId}`).
  - Raw `chi` binary/streaming routes: subtitle import (`16 MiB`, alias-aware, order-insensitive token-set & unambiguous token speaker binding) & export (`ass|srt|vtt|csv`), cue take upload (`32 MiB`), media upload (streaming `r.MultipartReader()`, runs `ffprobe` + `ExtractMKVFonts`), HLS files (`.m3u8` `no-store`), asset stream (Range / 307 redirect), fonts (`max-age=86400`), Double-Ender chunk `PUT` (`X-Chunk-Meta` or query params), audio import (`64 MiB`), audio stream (prefix-locked to `stems/`, `media/`, `reaper_watch/`), peaks stream (prefix-locked to `peaks/`), DAW exports (`rpp`, `otio`, `stems.zip`), render artifact download (`Content-Disposition: attachment`), proxies (`/api/proxy/image`, `/api/proxy/media`, `/api/proxy/torrserve`). `StartHLS` (`/api/projects/{id}/media/hls/start`) and `start-mpv` fall back to `online_stream` assets (including `/api/proxy/torrserve?...`) when `original_video` is absent.
  - WebSocket: `GET /ws/rooms/{projectId}` (no SSE; push events use WebSocket).
- **Error shapes**: Huma routes emit RFC 9457 Problem Details (`humaBadRequest`, `humaNotFound`, `humaInternal` mapping `context.Canceled` -> 400); raw `chi` routes use `http.Error`/`writeJSON`.
- **Proxy SSRF security (`proxy_ssrf.go`, `proxy.go`)**: `validateHTTPSHostAllowlist` enforces `https`, rejects `localhost`/private/loopback/link-local/unspecified IP literals, and requires exact/subdomain match against `allowedImageHosts` (30 hosts incl. `static.tvmaze.com`, `episodes.metahub.space`, `cdn-eu.anidb.net`, `yani.tv`, `yummyanime.tv`, `ru.yummyani.me`, `yummyani.me`, `commons.wikimedia.org`, `upload.wikimedia.org`, `media.kitsu.app`, `image.tmdb.org`, `cdn.donmai.us`, `danbooru.donmai.us`, `safebooru.org`; `8s` timeout, max 3 redirects, `image/*`, `8 MiB`, `max-age=86400`) or `allowedMediaHosts` (26 hosts incl. `ru.yummyani.me`, `yummyani.me`, `aksor.tv`, `tut-video.net`, `rtbcdn.ru`, `jutsu.tv`; `mode=stream` uses shared `mediaStreamClient` with `ResponseHeaderTimeout: 15s`, no global `Client.Timeout`, `deriveMediaReferer` per CDN, skips HEAD hop, validates up to 6 redirects inline, forwards `Range`, rewrites `.m3u8` segment & `URI="..."` attributes through `/api/proxy/media?mode=stream&url=...` under SSRF allowlist checks while filtering master playlists to `>= 720p` when available or `>= 480p` fallback sorted highest-first, and converts static CMAF DASH `.mpd` manifests into HLS v7 master/`track=video`/`track=audio` playlists without transcoding, `128 MiB` cap for non-HLS streams; `mode=audio` resolves HEAD redirects + FFmpeg 48k mono MP3 pipe, `32 MiB` cap). Both proxies emit `Cross-Origin-Resource-Policy: same-origin`.

## Work Guidance

- Regenerate `frontend/openapi.json` and `frontend/src/api/schema.d.ts` via `mise run openapi` after any Huma input/output or route change.
- Never bypass `store.ValidateRelPath`/`ProjectFS.Resolve` on user-supplied paths or `validateHTTPSHostAllowlist` on proxy/URL-import endpoints.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/api`

## Child DOX Index

None.
