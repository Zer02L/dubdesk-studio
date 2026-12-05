# backend/internal/catalog/providers

## Purpose

Concrete external catalog adapters, stream scrapers/decoders, media/subtitle classifiers, runtime JSON manifest provider loader, and multi-provider discovery/enrichment services.

## Ownership

- Owns all 27 files under `backend/internal/catalog/providers/`: shared HTTP/manifest/classifier utilities (`http.go`, `manifest_provider.go`, `media_classifier.go`), 6 core providers (`shikimori.go`, `anilibria.go`, `yummyanime_catalog.go`, `jikan.go`, `cinemeta.go`, `opensubtitles.go`), 6 stream scrapers (`kodik.go`, `anisubtv.go`, `internet_archive.go`, `joysites.go`, `rutube.go`, `yummyanime_video.go`), cast fetchers (`tvmaze.go`, `wikidata.go`), 5 cross-provider services split by concern (`video_discovery.go`, `audio_discovery.go`, `subtitle_providers.go` + `subtitle_download.go` + `subtitle_sources.go`, `characters.go` + `characters_anidb.go` + `characters_anilist.go`, `details_enrichment.go`), and `providers_test.go`.

## Local Contracts

- **Shared HTTP & manifests (`http.go`, `manifest_provider.go`)**: HTTP helpers enforce `8 MiB` response caps using caller-injected `*http.Client` and context deadlines. `LoadManifestProviders` loads `<dataDir>/providers/*.json` (`{{query}}`, `{{limit}}`) without recompiling (`Details` returns `catalog.ErrNotSupported`).
- **Core `CatalogProvider`s**: `Shikimori` (parallel info + roles fetch, populates EN+RU character aliases, sorts `Main` before `Supporting`, caps at 60 before enrichment; exports `FetchShikimoriAnimeRoles` & `SearchShikimoriAnimeMALID`), `AniLibria` (handles both array and `{"data":[...]}` responses), `YummyAnimeCatalog` (`api.yani.tv`, emits `yummyanime:<id>` item IDs), `Jikan` (v4, parallel chars+episodes, `NormalizeJikanCharName` flips `"Last, First"`), `Cinemeta` (series/movie only; parses season/title/aired, drops specials when regular seasons exist, sorts `(Season, Number)`), `OpenSubtitles` (Stremio v3 `/subtitles/movie/<imdb>.json` or `series/<imdb>:<s?>:<e?>.json` + REST fallback).
- **Cast adapters (`tvmaze.go`, `wikidata.go`)**: `FetchTVmazeShowCast`/`FetchTVmazeEpisodeCast` resolve series main cast + per-episode guest cast by IMDb ID + `S/E`; `FetchWikidataCastByIMDb` runs Wikidata SPARQL (RU/EN labels + genders) for IMDb works/movies.
- **Scrapers & decoders**: `kodik.go` (HTTPS iframe allowlist + ROT 0..25/base64 `DecodeKodikLink` + `/ftor` HLS with `ProxyRequired`; `IsCleanOriginalKodikLabel` recognizes clean/no-sub labels), `anisubtv.go` (PlayerJS + VTT + host allowlist, `HasSubtitles: false`), `internet_archive.go` (min 3 MB, `.ia.mp4` derivative detection, optional `ffprobe` on top 8, movie duration/size threshold `>=2400s`/`>=150MB` when `isMovie`), `joysites.go` (`otakujoy.fun`/`animejoy.ru`, PlayerJS -> `fsst.online` -> Kodik, `ProxyRequired`), `rutube.go` (`1000..2600s`, rejects RU dubs, `ProxyRequired`), `yummyanime_video.go` (`api.yani.tv` & `yummyanime.tv` -> Kodik HLS; `ParseKodikTranslationOptions` filters voice dubs and pins `?translations=false&only_translations=<id>`, plus `index.php?do=search` fallback; `SearchYummyKodikEpisodes` also covers anime movies).
- **Media classification (`media_classifier.go`)**: strictly Go RE2 (no lookarounds); strips `Erai-raws` before RAW checks; enforces original JP audio for anime; `DedupeAndSortVideoSources` prioritizes `original+none` (no subtitles) -> `original+ru` -> `original+en` -> `ru_dub`, ordering `yummyanime_tv` (`yummyanime.tv`) -> `kodik_yummy` (`old.yummyani.me`) -> `anisubtv` (`anisub.tv`) -> others within each tier; drops YouTube URLs.
- **Cross-provider services**:
  - `VideoDiscoveryService` (isolates anime-only scrapers from `series`/`movie`, forwards `TitleRomaji`/`TitleJa`, gives `9s` timeout to priority sources vs `6s` to secondary, populates explicit `SourceSite` & site-prefixed `SourceLabel`).
  - `AudioDiscoveryService` (Archive.org audio `200 KB..130 MB` + up to 6 video-derived tracks, top 12).
  - `SubtitleDiscoveryService` (Anime365 + AniSub.tv + Stremio v3 + OpenSubtitles REST [without `episode-`/`season-` for movies] + SubtitleCat [movie-aware]; `DownloadOnlineSubtitle` enforces HTTPS SSRF allowlist, max 5 validated redirects, `5 MiB` cap, gzip, `subtitles.DecodeBytes`; `FetchBestSubtitles` requires `>= 40` Cyrillic chars for RU and returns RU primary + EN secondary).
  - `CharacterSearchService` (AniDB XML gated on `ANIDB_CLIENT` env with global `2.2s` mutex spacing + Ani.zip + AniList GraphQL `perPage: 40` + Shikimori + TVmaze/Wikidata + title-only resolution via Shikimori/AniList/Cinemeta; enriches all AniList entries with RU names before cap 30; `ParseAniDBURLOrID` never fetches arbitrary user URLs).
  - `DetailsEnrichmentService` (`MergeAnimeCast` preserves AniList `[ROLE, RELEVANCE]` order while merging Shikimori RU names, Jikan, and AniDB up to cap 30; resolves missing anime `MALID` via Shikimori/AniList search; merges AniLibria HLS, Cinemeta IMDb, TVmaze -> Wikidata; caps episodes at 200).

## Work Guidance

- Keep zero dependencies on `store` or `api`.
- When adding a new upstream media/image/subtitle host, update the corresponding HTTPS SSRF allowlist here and in `backend/internal/api/proxy.go`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/catalog/providers`

## Child DOX Index

None.
