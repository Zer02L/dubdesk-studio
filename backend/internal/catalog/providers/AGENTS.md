# backend/internal/catalog/providers

## Purpose

Concrete external catalog adapters, stream scrapers/decoders, media/subtitle classifiers, runtime JSON manifest provider loader, and multi-provider discovery/enrichment services.

## Ownership

- Owns all 25 files under `backend/internal/catalog/providers/`: shared HTTP/manifest/classifier utilities (`http.go`, `manifest_provider.go`, `media_classifier.go`), 6 core providers (`shikimori.go`, `anilibria.go`, `yummyanime_catalog.go`, `jikan.go`, `cinemeta.go`, `opensubtitles.go`), 6 stream scrapers (`kodik.go`, `anisubtv.go`, `internet_archive.go`, `joysites.go`, `rutube.go`, `yummyanime_video.go`), 5 cross-provider services split by concern (`video_discovery.go`, `audio_discovery.go`, `subtitle_providers.go` + `subtitle_download.go` + `subtitle_sources.go`, `characters.go` + `characters_anidb.go` + `characters_anilist.go`, `details_enrichment.go`), and `providers_test.go`.

## Local Contracts

- **Shared HTTP & manifests (`http.go`, `manifest_provider.go`)**: HTTP helpers enforce `8 MiB` response caps using caller-injected `*http.Client` and context deadlines. `LoadManifestProviders` loads `<dataDir>/providers/*.json` (`{{query}}`, `{{limit}}`) without recompiling (`Details` returns `catalog.ErrNotSupported`).
- **Core `CatalogProvider`s**: `Shikimori`, `AniLibria` (handles both array and `{"data":[...]}` responses), `YummyAnimeCatalog` (`api.yani.tv`, name `"yummyanime"`), `Jikan` (v4), `Cinemeta` (series/movie only), `OpenSubtitles` (Stremio v3 + REST fallback).
- **Scrapers & decoders**: `kodik.go` (HTTPS iframe allowlist + ROT 0..25/base64 `DecodeKodikLink` + `/ftor` HLS), `anisubtv.go` (PlayerJS + VTT + host allowlist), `internet_archive.go` (min 3 MB, `.ia.mp4` derivative detection, optional `ffprobe` on top 8), `joysites.go` (`otakujoy.fun`/`animejoy.ru`, PlayerJS -> `fsst.online` -> Kodik), `rutube.go` (`1000..2600s`, rejects RU dubs), `yummyanime_video.go` (`api.yani.tv` & `yummyanime.tv` -> Kodik HLS).
- **Media classification (`media_classifier.go`)**: strictly Go RE2 (no lookarounds); strips `Erai-raws` before RAW checks; enforces original JP audio for anime; ranks subtitle tiers (`10` RAW -> `11` clean MP4 -> `12` softsub MKV -> `18` unlabeled -> `100` RU -> `200` EN -> `999` rejected); drops YouTube URLs.
- **Cross-provider services**:
  - `VideoDiscoveryService` (up to 8 sources concurrently, `7s` per-provider timeout).
  - `AudioDiscoveryService` (Archive.org audio `200 KB..130 MB` + up to 6 video-derived tracks, top 12).
  - `SubtitleDiscoveryService` (Anime365 + AniSub.tv + OpenSubtitles + SubtitleCat fallback; `DownloadOnlineSubtitle` enforces 16-host HTTPS SSRF allowlist, max 5 validated redirects, `5 MiB` cap, gzip, `subtitles.DecodeBytes`; `FetchBestSubtitles` requires `>= 40` Cyrillic chars for RU and returns RU primary + EN secondary).
  - `CharacterSearchService` (AniDB XML gated on `ANIDB_CLIENT` env with global `2.2s` mutex spacing + Ani.zip + AniList GraphQL + Shikimori; `ParseAniDBURLOrID` never fetches arbitrary user URLs).
  - `DetailsEnrichmentService` (merges Ani.zip, AniList, AniLibria HLS, Cinemeta IMDb, optional AniDB; caps episodes at 200).

## Work Guidance

- Keep zero dependencies on `store` or `api`.
- When adding a new upstream media/image/subtitle host, update the corresponding HTTPS SSRF allowlist here and in `backend/internal/api/proxy.go`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/catalog/providers`

## Child DOX Index

None.
