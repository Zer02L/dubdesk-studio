# backend/internal/catalog

## Purpose

Provider-agnostic catalog aggregation service coordinating fault-isolated search, details enrichment, video/audio/subtitle/character discovery, SQLite TTL caching, per-host rate limiting, and title matching/deduplication.

## Ownership

- Owns `types.go`, `service.go`, `singleflight.go`, `cache.go`, `limiter.go`, `matching.go`, `catalog_test.go`.
- Delegates concrete external site adapters, scrapers, media classification, and cross-provider pipelines to [providers/AGENTS.md](providers/AGENTS.md).

## Local Contracts

- **Interfaces & DTOs (`types.go`)**: core `CatalogProvider` (`Name`, `Search`, `Details`, `Subtitles`) plus optional extension interfaces (`SearchFilter`, `VideoDiscoverer`, `AudioDiscoverer`, `CharacterSearcher`, `DetailsEnricher`, `BestSubtitlesFetcher`, `SubtitleExtraSearcher`, `SeasonalRecommender`). `CatalogItem` carries `ScoreSources` (`[]CatalogScoreSource`), `SeasonKey`, `SeasonLabel`, and `ReleasedOn`; `SeasonWindow` and `RecommendationsResponse` support recently completed seasonal recommendations via pure `RecentCompletedAnimeSeasons(now, count)` (last `1..4` finished quarters, newest first). `CatalogEpisode` carries `Season` (for multi-season series); `SubtitleQuery` carries `Type` (`anime|series|movie`) and internal `CastNames` (`json:"-"`); `VideoQuery` carries `TitleRomaji`/`TitleJa`; `OnlineVideoSource` carries `SourceSite`, `Qualities` (`[]VideoQualityVariant`), `Availability`, `AvailabilityError`; `CharacterSearchQuery` carries `{IMDbID, Season, Episode, Type, SkipFanArt}`.
- **Fault-isolated fan-out (`service.go`, `singleflight.go`)**: slow or failing providers record `ProviderStatus{OK: false, Error}` without canceling siblings, while `SearchFilter.CanSearch` skips inapplicable providers before cache/limiter/goroutine overhead. `Search` uses in-memory TTL + in-flight deduplication (`searchMem`/`searchInFlight`), adds an `1800ms` early-tail grace timer after the first non-empty provider result, normalizes empty-query `all`/`anime` cache keys (`search:v2:...`, `1h` TTL), and caps final results to `q.Limit`. `Recommendations(ctx, seasonsCount, limit)` caches completed seasonal recommendations (`rec:v1:...`, `15m` L1 / `2h` SQLite TTL, `7s` timeout). `Details`, `Subtitles`, `SearchVideos`, and `SearchCharacters` use generic `ttlSingleflight` L1 + in-flight deduplication (gated on `s.cache != nil` for L1 persistence). `Subtitles` caches the full aggregated `SubtitlesResponse` (`subs:v6:...`) and skips duplicate `opensubtitles` provider fan-out when `SubtitleExtraSearcher` is wired. Defaults: `5s` per-provider timeout (`Search`/`Subtitles`), `7s` `Details`, `10s` `DetailsEnricher`, `9s` `SubtitleExtraSearcher`, `10s` `SearchCharacters`, `12s` `SearchVideos`/`SearchAudio`, `15s` `FetchBestSubtitles`; cache TTL `15m` (`10m` for video/audio/subtitles L1; caches non-empty results only, and `Details` caches only when `len(Characters) > 0`; versioned keys `details:v4`, `subs:v6`, `videos:v10`, `audio:v3`, `chars:v9` including `SkipFanArt`, `rec:v1`). Subtitle tracks are stably sorted `ru -> en -> other`, then by shared `SubtitleCandidateScore` (format/source reputation incl. `subf2m`/`yifysubtitles`/downloads) so the best track of each language comes first.
- **Caching & rate limiting (`cache.go`, `limiter.go`)**: `Cache` wraps `*store.DB` (`catalog_cache` table; nil-safe). `HostLimiter` pre-seeds token buckets for `jikan` (`2/2`), `shikimori` (`3/3`), `anilibria` (`5/5`), `cinemeta` (`5/5`), `opensubtitles` (`3/3`) and defaults unknown providers to `3/3`.
- **Matching & deduplication (`matching.go`)**: `NormalizeTitle` (`ё -> е`, strips Unicode combining marks `unicode.Mn`), `TransliterateCyrillicToLatin` (strips `unicode.Mn`), `PhoneticCharKey` (Polivanov/Hepburn + long-vowel normalization across Cyrillic and Latin), `ComputeTitleSimilarity` (`0.65*containment + 0.35*jaccard`), `KnownMALToIMDb` (20 mappings), `SanitizeHTTPSURL` (`https` only), `DedupeAndRankCatalogItems` (merges on `MALID`, `AniLibriaID`, `IMDbID+Type` via O(1) index maps, `TitleRu+Type` similarity `>= 0.88`, or `TitleEn+Type` similarity `>= 0.90`; ranks by numeric `Score` descending when `query == ""`, or max query relevance across `TitleRu`/`TitleEn`/`TitleRomaji`/`TitleJa` + metadata bonuses when searching).

## Work Guidance

- Keep `internal/catalog` free of provider-specific scraping or HTML parsing logic; place concrete adapters in `providers/`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/catalog`

## Child DOX Index

- [providers/AGENTS.md](providers/AGENTS.md) — External catalog providers, stream scrapers/decoders, ffprobe media classifier, manifest loader, and multi-source discovery/enrichment services.
