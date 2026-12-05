# backend/internal/catalog

## Purpose

Provider-agnostic catalog aggregation service coordinating fault-isolated search, details enrichment, video/audio/subtitle/character discovery, SQLite TTL caching, per-host rate limiting, and title matching/deduplication.

## Ownership

- Owns `types.go`, `service.go`, `cache.go`, `limiter.go`, `matching.go`, `catalog_test.go`.
- Delegates concrete external site adapters, scrapers, media classification, and cross-provider pipelines to [providers/AGENTS.md](providers/AGENTS.md).

## Local Contracts

- **Interfaces & DTOs (`types.go`)**: core `CatalogProvider` (`Name`, `Search`, `Details`, `Subtitles`) plus optional extension interfaces (`VideoDiscoverer`, `AudioDiscoverer`, `CharacterSearcher`, `DetailsEnricher`, `BestSubtitlesFetcher`, `SubtitleExtraSearcher`). `CatalogEpisode` carries `Season` (for multi-season series); `SubtitleQuery` carries `Type` (`anime|series|movie`); `VideoQuery` carries `TitleRomaji`/`TitleJa`; `OnlineVideoSource` carries `SourceSite`; `CharacterSearchQuery` carries `{IMDbID, Season, Episode, Type}`.
- **Fault-isolated fan-out (`service.go`)**: slow or failing providers record `ProviderStatus{OK: false, Error}` without canceling siblings. Defaults: `5s` per-provider timeout (`Search`/`Subtitles`), `7s` `Details`, `10s` `DetailsEnricher`, `9s` `SubtitleExtraSearcher`, `10s` `SearchCharacters`, `12s` `SearchVideos`/`SearchAudio`, `15s` `FetchBestSubtitles`; cache TTL `15m` (`10m` for video/audio; caches non-empty results only, and `Details` caches only when `len(Characters) > 0`; versioned keys `details:v2`, `subs:v2`, `videos:v4`, `chars:v4`). Subtitle tracks are stably sorted `ru -> en -> other`.
- **Caching & rate limiting (`cache.go`, `limiter.go`)**: `Cache` wraps `*store.DB` (`catalog_cache` table; nil-safe). `HostLimiter` pre-seeds token buckets for `jikan` (`2/2`), `shikimori` (`3/3`), `anilibria` (`5/5`), `cinemeta` (`5/5`), `opensubtitles` (`3/3`) and defaults unknown providers to `3/3`.
- **Matching & deduplication (`matching.go`)**: `NormalizeTitle` (`ё -> е`), `ComputeTitleSimilarity` (`0.65*containment + 0.35*jaccard`), `KnownMALToIMDb` (20 mappings), `SanitizeHTTPSURL` (`https` only), `DedupeAndRankCatalogItems` (merges on `MALID`, `AniLibriaID`, `IMDbID+Type`, or `TitleRu+Type` similarity `>= 0.88`).

## Work Guidance

- Keep `internal/catalog` free of provider-specific scraping or HTML parsing logic; place concrete adapters in `providers/`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/catalog`

## Child DOX Index

- [providers/AGENTS.md](providers/AGENTS.md) — External catalog providers, stream scrapers/decoders, ffprobe media classifier, manifest loader, and multi-source discovery/enrichment services.
