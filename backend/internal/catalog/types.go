package catalog

import (
	"context"
	"fmt"
	"time"
)

// SearchQuery describes a multi-provider title search request.
type SearchQuery struct {
	Query string `json:"query"`
	Type  string `json:"type,omitempty"` // "all" | "anime" | "series" | "movie"
	Limit int    `json:"limit,omitempty"`
}

// SubtitleQuery requests RU/EN subtitle tracks for a title/episode.
type SubtitleQuery struct {
	Title           string   `json:"title,omitempty"`
	TitleEn         string   `json:"title_en,omitempty"`
	TitleRu         string   `json:"title_ru,omitempty"`
	IMDbID          string   `json:"imdb_id,omitempty"`
	Type            string   `json:"type,omitempty"`
	MALID           int64    `json:"mal_id,omitempty"`
	AniLibriaID     int64    `json:"anilibria_id,omitempty"`
	Season          int      `json:"season,omitempty"`
	Episode         int      `json:"episode,omitempty"`
	PreferredLang   string   `json:"preferred_lang,omitempty"`
	PreferOriginal  bool     `json:"prefer_original,omitempty"`
	VideoDurationMs int64    `json:"video_duration_ms,omitempty"`
	VideoFilename   string   `json:"video_filename,omitempty"`
	CastNames       []string `json:"-"`
}

// CatalogScoreSource identifies a rating provider and its score for a catalog item.
type CatalogScoreSource struct {
	Source string `json:"source"`
	Label  string `json:"label"`
	Score  string `json:"score"`
}

// CatalogItem represents a normalized anime/series/movie search result.
type CatalogItem struct {
	ID            string               `json:"id"`
	Provider      string               `json:"provider"`
	MALID         int64                `json:"mal_id,omitempty"`
	AniDBID       int64                `json:"anidb_id,omitempty"`
	AniLibriaID   int64                `json:"anilibria_id,omitempty"`
	IMDbID        string               `json:"imdb_id,omitempty"`
	TitleEn       string               `json:"title_en"`
	TitleRomaji   string               `json:"title_romaji,omitempty"`
	TitleRu       string               `json:"title_ru,omitempty"`
	TitleJa       string               `json:"title_ja,omitempty"`
	Type          string               `json:"type"` // "anime" | "series" | "movie"
	Year          int                  `json:"year,omitempty"`
	EpisodesCount int                  `json:"episodes_count,omitempty"`
	Poster        string               `json:"poster,omitempty"`
	Score         string               `json:"score,omitempty"`
	ScoreSources  []CatalogScoreSource `json:"score_sources,omitempty"`
	Synopsis      string               `json:"synopsis,omitempty"`
	SeasonKey     string               `json:"season_key,omitempty"`
	SeasonLabel   string               `json:"season_label,omitempty"`
	ReleasedOn    string               `json:"released_on,omitempty"`
}

// SeasonWindow identifies a completed anime broadcast quarter (e.g. summer_2026 / "Лето 2026").
type SeasonWindow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Year  int    `json:"year"`
	Name  string `json:"name"` // "winter" | "spring" | "summer" | "fall"
}

// RecommendationsResponse bundles recently completed seasonal anime recommendations.
type RecommendationsResponse struct {
	Seasons []SeasonWindow `json:"seasons"`
	Items   []CatalogItem  `json:"items"`
	Status  ProviderStatus `json:"status"`
}

// RecentCompletedAnimeSeasons returns the last count fully finished broadcast quarters, newest first.
func RecentCompletedAnimeSeasons(now time.Time, count int) []SeasonWindow {
	if count <= 0 {
		count = 3
	}
	if count > 4 {
		count = 4
	}
	names := [4]string{"winter", "spring", "summer", "fall"}
	labels := [4]string{"Зима", "Весна", "Лето", "Осень"}

	utc := now.UTC()
	year := utc.Year()
	q := (int(utc.Month()) - 1) / 3
	windows := make([]SeasonWindow, 0, count)
	for range count {
		q--
		if q < 0 {
			q = 3
			year--
		}
		windows = append(windows, SeasonWindow{
			Key:   fmt.Sprintf("%s_%d", names[q], year),
			Label: fmt.Sprintf("%s %d", labels[q], year),
			Year:  year,
			Name:  names[q],
		})
	}
	return windows
}

// CatalogCharacter describes a voice-castable character returned by a provider.
type CatalogCharacter struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Role    string   `json:"role"` // "Main" | "Supporting"
	Gender  string   `json:"gender,omitempty"`
	Aliases []string `json:"aliases,omitempty"`
	Avatar  string   `json:"avatar,omitempty"`
}

// CatalogEpisode describes an episode plus optional direct HLS/MP4 stream info.
type CatalogEpisode struct {
	Season      int    `json:"season,omitempty"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Aired       string `json:"aired,omitempty"`
	DurationSec int    `json:"duration_sec,omitempty"`
	HLSURL      string `json:"hls_url,omitempty"`
	HLS1080URL  string `json:"hls_1080_url,omitempty"`
	HLS720URL   string `json:"hls_720_url,omitempty"`
}

// CatalogDetails holds enriched title info, characters, episodes, and online video streams.
type CatalogDetails struct {
	Item       CatalogItem        `json:"item"`
	Characters []CatalogCharacter `json:"characters"`
	Episodes   []CatalogEpisode   `json:"episodes"`
}

// SubtitleTrack represents an external subtitle download candidate.
type SubtitleTrack struct {
	ID        string `json:"id"`
	Lang      string `json:"lang"`
	LangLabel string `json:"lang_label"`
	URL       string `json:"url"`
	Filename  string `json:"filename"`
	Source    string `json:"source"`
	Downloads int    `json:"downloads,omitempty"`
	Format    string `json:"format,omitempty"`
}

// ProviderStatus reports per-provider health/latency during fan-out queries.
type ProviderStatus struct {
	Provider  string `json:"provider"`
	OK        bool   `json:"ok"`
	Cached    bool   `json:"cached"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
	Count     int    `json:"count"`
}

// CharacterSearchQuery requests online character cast metadata across AniList/AniDB/Shikimori.
type CharacterSearchQuery struct {
	Query      string `json:"query,omitempty"`
	MALID      int64  `json:"mal_id,omitempty"`
	AniDBID    int64  `json:"anidb_id,omitempty"`
	IMDbID     string `json:"imdb_id,omitempty"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	Type       string `json:"type,omitempty"`
	Title      string `json:"title,omitempty"`
	Source     string `json:"source,omitempty"`
	SkipFanArt bool   `json:"skip_fanart,omitempty"`
}

// CharacterSearchResult describes an online character entry ready for project casting import.
type CharacterSearchResult struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	NativeName  string   `json:"native_name,omitempty"`
	Role        string   `json:"role"`
	Gender      string   `json:"gender,omitempty"`
	Avatar      string   `json:"avatar,omitempty"`
	Avatars     []string `json:"avatars,omitempty"`
	Source      string   `json:"source"`
	AnimeTitle  string   `json:"anime_title,omitempty"`
	Note        string   `json:"note,omitempty"`
	Aliases     []string `json:"aliases,omitempty"`
	AniDBID     int64    `json:"anidb_id,omitempty"`
	MALID       int64    `json:"mal_id,omitempty"`
	MediaMALIDs []int64  `json:"-"`
	MediaTitles []string `json:"-"`
}

// CharacterSearchResponse returns found characters and metadata warnings (e.g. AniDB config).
type CharacterSearchResponse struct {
	Characters []CharacterSearchResult `json:"characters"`
	Source     string                  `json:"source,omitempty"`
	AniDBID    int64                   `json:"anidb_id,omitempty"`
	Warning    string                  `json:"warning,omitempty"`
}

// VideoQuery describes an online episode video stream search request.
type VideoQuery struct {
	Title        string `json:"title,omitempty"`
	TitleEn      string `json:"title_en,omitempty"`
	TitleRu      string `json:"title_ru,omitempty"`
	TitleRomaji  string `json:"title_romaji,omitempty"`
	TitleJa      string `json:"title_ja,omitempty"`
	IMDbID       string `json:"imdb_id,omitempty"`
	Type         string `json:"type,omitempty"`
	MALID        int64  `json:"mal_id,omitempty"`
	AniLibriaID  int64  `json:"anilibria_id,omitempty"`
	Season       int    `json:"season,omitempty"`
	Episode      int    `json:"episode,omitempty"`
	OriginalOnly bool   `json:"original_only,omitempty"`
}

// VideoQualityVariant describes a selectable resolution variant for an online video source.
type VideoQualityVariant struct {
	Quality    string `json:"quality"`
	Height     int    `json:"height"`
	StreamURL  string `json:"stream_url"`
	StreamType string `json:"stream_type,omitempty"`
	Codec      string `json:"codec,omitempty"`
}

// OnlineVideoSource represents a discovered HLS/MP4/embed video candidate.
type OnlineVideoSource struct {
	ID                string                `json:"id"`
	Title             string                `json:"title"`
	Provider          string                `json:"provider"`
	SourceSite        string                `json:"source_site,omitempty"`
	SourceLabel       string                `json:"source_label"`
	StreamURL         string                `json:"stream_url"`
	StreamType        string                `json:"stream_type"` // "hls" | "mp4" | "youtube"
	Quality           string                `json:"quality,omitempty"`
	Qualities         []VideoQualityVariant `json:"qualities,omitempty"`
	AudioType         string                `json:"audio_type,omitempty"` // "original" | "dub" | "dual" | "unknown"
	AudioLabel        string                `json:"audio_label,omitempty"`
	Language          string                `json:"language,omitempty"`      // "jp" | "en" | "ru" | "unknown"
	SubtitleMode      string                `json:"subtitle_mode,omitempty"` // "none" | "ru" | "en"
	SubtitleURL       string                `json:"subtitle_url,omitempty"`
	EmbedURL          string                `json:"embed_url,omitempty"`
	Referer           string                `json:"referer,omitempty"`
	Codec             string                `json:"codec,omitempty"`
	ExactMatch        bool                  `json:"exact_match,omitempty"`
	IsOriginalAudio   bool                  `json:"is_original_audio"`
	HasRussianDub     bool                  `json:"has_russian_dub"`
	HasSubtitles      bool                  `json:"has_subtitles"`
	ProxyRequired     bool                  `json:"proxy_required"`
	Score             int                   `json:"score"`
	DurationSec       int                   `json:"duration_sec,omitempty"`
	Tracks            []string              `json:"tracks,omitempty"`
	Availability      string                `json:"availability,omitempty"`       // "available" | "unavailable" | "unknown"
	AvailabilityError string                `json:"availability_error,omitempty"` // short reason when unavailable/unknown
}

// VideosResponse aggregates discovered video sources with per-provider status.
type VideosResponse struct {
	Sources  []OnlineVideoSource `json:"sources"`
	Statuses []ProviderStatus    `json:"statuses"`
}

// AudioQuery describes an online original/dub audio track search request.
type AudioQuery struct {
	Title       string `json:"title,omitempty"`
	TitleEn     string `json:"title_en,omitempty"`
	TitleRu     string `json:"title_ru,omitempty"`
	IMDbID      string `json:"imdb_id,omitempty"`
	MALID       int64  `json:"mal_id,omitempty"`
	AniLibriaID int64  `json:"anilibria_id,omitempty"`
	Season      int    `json:"season,omitempty"`
	Episode     int    `json:"episode,omitempty"`
}

// OnlineAudioTrack describes an online audio stem or video-derived audio candidate.
type OnlineAudioTrack struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Provider      string `json:"provider"`
	SourceLabel   string `json:"source_label"`
	AudioURL      string `json:"audio_url"`
	Format        string `json:"format"`
	Kind          string `json:"kind"`     // "audio" | "video-audio"
	Language      string `json:"language"` // "jp" | "en" | "ru" | "unknown"
	Quality       string `json:"quality,omitempty"`
	DurationSec   int    `json:"duration_sec,omitempty"`
	ProxyRequired bool   `json:"proxy_required"`
	Score         int    `json:"score"`
}

// AudioTracksResponse aggregates discovered online audio tracks and statuses.
type AudioTracksResponse struct {
	Tracks   []OnlineAudioTrack `json:"tracks"`
	Statuses []ProviderStatus   `json:"statuses"`
}

// BestSubtitlesResult bundles auto-selected RU primary and EN secondary downloaded subtitle files.
type BestSubtitlesResult struct {
	Primary       *SubtitleTrack  `json:"primary,omitempty"`
	PrimaryRaw    []byte          `json:"-"`
	PrimaryLang   string          `json:"primary_lang,omitempty"`
	Secondary     *SubtitleTrack  `json:"secondary,omitempty"`
	SecondaryRaw  []byte          `json:"-"`
	SecondaryLang string          `json:"secondary_lang,omitempty"`
	Candidates    []SubtitleTrack `json:"candidates"`
}

// CatalogProvider is the isolated contract every external catalog adapter implements.
type CatalogProvider interface {
	Name() string
	Search(ctx context.Context, q SearchQuery) ([]CatalogItem, error)
	Details(ctx context.Context, externalID string) (*CatalogDetails, error)
	Subtitles(ctx context.Context, q SubtitleQuery) ([]SubtitleTrack, error)
}

// Optional cross-provider extension interfaces implemented in providers and wired by main.

type VideoDiscoverer interface {
	SearchVideos(ctx context.Context, q VideoQuery) ([]OnlineVideoSource, []ProviderStatus, error)
}

type AudioDiscoverer interface {
	SearchAudio(ctx context.Context, q AudioQuery) ([]OnlineAudioTrack, []ProviderStatus, error)
}

type CharacterSearcher interface {
	SearchCharacters(ctx context.Context, q CharacterSearchQuery) (*CharacterSearchResponse, error)
}

type DetailsEnricher interface {
	EnrichDetails(ctx context.Context, providerName, externalID string, base *CatalogDetails) (*CatalogDetails, error)
}

type BestSubtitlesFetcher interface {
	FetchBestSubtitles(ctx context.Context, q SubtitleQuery) (*BestSubtitlesResult, error)
}

type SeasonalRecommender interface {
	RecentCompletedAnime(ctx context.Context, seasons []SeasonWindow, limit int) ([]CatalogItem, error)
}

// SubtitleExtraSearcher allows additional subtitle aggregators (Anime365, AniSub.tv, SubtitleCat, OpenSubtitles v3)
// to run alongside standard CatalogProvider.Subtitles calls.
type SubtitleExtraSearcher interface {
	SearchExtraSubtitles(ctx context.Context, q SubtitleQuery) ([]SubtitleTrack, []ProviderStatus)
}

// SearchFilter is an optional interface providers can implement to skip
// Search calls (and rate-limiter waits/cache lookups) when a query is not applicable.
type SearchFilter interface {
	CanSearch(q SearchQuery) bool
}
