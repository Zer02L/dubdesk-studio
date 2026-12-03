package catalog

import "context"

// SearchQuery describes a multi-provider title search request.
type SearchQuery struct {
	Query string `json:"query"`
	Type  string `json:"type,omitempty"` // "all" | "anime" | "series" | "movie"
	Limit int    `json:"limit,omitempty"`
}

// SubtitleQuery requests RU/EN subtitle tracks for a title/episode.
type SubtitleQuery struct {
	Title       string `json:"title,omitempty"`
	IMDbID      string `json:"imdb_id,omitempty"`
	MALID       int64  `json:"mal_id,omitempty"`
	Season      int    `json:"season,omitempty"`
	Episode     int    `json:"episode,omitempty"`
}

// CatalogItem represents a normalized anime/series/movie search result.
type CatalogItem struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	MALID         int64  `json:"mal_id,omitempty"`
	AniLibriaID   int64  `json:"anilibria_id,omitempty"`
	IMDbID        string `json:"imdb_id,omitempty"`
	TitleEn       string `json:"title_en"`
	TitleRomaji   string `json:"title_romaji,omitempty"`
	TitleRu       string `json:"title_ru,omitempty"`
	TitleJa       string `json:"title_ja,omitempty"`
	Type          string `json:"type"` // "anime" | "series" | "movie"
	Year          int    `json:"year,omitempty"`
	EpisodesCount int    `json:"episodes_count,omitempty"`
	Poster        string `json:"poster,omitempty"`
	Score         string `json:"score,omitempty"`
	Synopsis      string `json:"synopsis,omitempty"`
}

// CatalogCharacter describes a voice-castable character returned by a provider.
type CatalogCharacter struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"` // "Main" | "Supporting"
	Avatar string `json:"avatar,omitempty"`
}

// CatalogEpisode describes an episode plus optional direct HLS/MP4 stream info.
type CatalogEpisode struct {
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

// CatalogProvider is the isolated contract every external catalog adapter implements.
type CatalogProvider interface {
	Name() string
	Search(ctx context.Context, q SearchQuery) ([]CatalogItem, error)
	Details(ctx context.Context, externalID string) (*CatalogDetails, error)
	Subtitles(ctx context.Context, q SubtitleQuery) ([]SubtitleTrack, error)
}
