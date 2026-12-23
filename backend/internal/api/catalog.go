package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
)

func (s *Server) registerCatalogRoutes() {
	type SearchIn struct {
		Query string `query:"q"`
		Type  string `query:"type"`
		Limit int    `query:"limit"`
	}
	type SearchOut struct {
		Body catalog.SearchResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog",
		Method:      http.MethodGet,
		Path:        "/api/catalog/search",
		Summary:     "Search online anime/series/movie metadata across isolated providers",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *SearchIn) (*SearchOut, error) {
		if s.deps.Catalog == nil {
			return &SearchOut{Body: catalog.SearchResponse{Items: []catalog.CatalogItem{}, Statuses: []catalog.ProviderStatus{}}}, nil
		}
		resp := s.deps.Catalog.Search(ctx, catalog.SearchQuery{
			Query: in.Query,
			Type:  in.Type,
			Limit: in.Limit,
		})
		return &SearchOut{Body: resp}, nil
	})

	type RecommendationsIn struct {
		Seasons int `query:"seasons"`
		Limit   int `query:"limit"`
	}
	type RecommendationsOut struct {
		Body catalog.RecommendationsResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-catalog-recommendations",
		Method:      http.MethodGet,
		Path:        "/api/catalog/recommendations",
		Summary:     "Get recently completed anime recommendations from previous broadcast seasons",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *RecommendationsIn) (*RecommendationsOut, error) {
		if s.deps.Catalog == nil {
			return &RecommendationsOut{Body: catalog.RecommendationsResponse{
				Seasons: catalog.RecentCompletedAnimeSeasons(time.Now().UTC(), in.Seasons),
				Items:   []catalog.CatalogItem{},
				Status:  catalog.ProviderStatus{Provider: "recommendations", OK: true, Count: 0},
			}}, nil
		}
		resp := s.deps.Catalog.Recommendations(ctx, in.Seasons, in.Limit)
		return &RecommendationsOut{Body: resp}, nil
	})

	type DetailsIn struct {
		Provider string `query:"provider" required:"true"`
		ID       string `query:"id" required:"true"`
	}
	type DetailsOut struct {
		Body catalog.CatalogDetails
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-catalog-details",
		Method:      http.MethodGet,
		Path:        "/api/catalog/details",
		Summary:     "Get cast characters, episodes, and direct streams from a catalog provider",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *DetailsIn) (*DetailsOut, error) {
		if s.deps.Catalog == nil {
			return nil, humaNotFound("catalog disabled")
		}
		det, err := s.deps.Catalog.Details(ctx, in.Provider, in.ID)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		return &DetailsOut{Body: *det}, nil
	})

	type SubSearchIn struct {
		Title          string `query:"title"`
		TitleEn        string `query:"title_en"`
		TitleRu        string `query:"title_ru"`
		IMDbID         string `query:"imdb_id"`
		Type           string `query:"type"`
		MALID          int64  `query:"mal_id"`
		AniLibriaID    int64  `query:"anilibria_id"`
		Season         int    `query:"season"`
		Episode        int    `query:"episode"`
		PreferredLang  string `query:"preferred_lang"`
		PreferOriginal bool   `query:"prefer_original"`
	}
	type SubSearchOut struct {
		Body catalog.SubtitlesResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog-subtitles",
		Method:      http.MethodGet,
		Path:        "/api/catalog/subtitles",
		Summary:     "Search external RU/EN subtitle tracks",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *SubSearchIn) (*SubSearchOut, error) {
		if s.deps.Catalog == nil {
			return &SubSearchOut{Body: catalog.SubtitlesResponse{Tracks: []catalog.SubtitleTrack{}, Statuses: []catalog.ProviderStatus{}}}, nil
		}
		resp := s.deps.Catalog.Subtitles(ctx, catalog.SubtitleQuery{
			Title:          in.Title,
			TitleEn:        in.TitleEn,
			TitleRu:        in.TitleRu,
			IMDbID:         in.IMDbID,
			Type:           in.Type,
			MALID:          in.MALID,
			AniLibriaID:    in.AniLibriaID,
			Season:         in.Season,
			Episode:        in.Episode,
			PreferredLang:  in.PreferredLang,
			PreferOriginal: in.PreferOriginal,
		})
		return &SubSearchOut{Body: resp}, nil
	})

	type VideoSearchIn struct {
		Title        string `query:"title"`
		TitleEn      string `query:"title_en"`
		TitleRu      string `query:"title_ru"`
		TitleRomaji  string `query:"title_romaji"`
		TitleJa      string `query:"title_ja"`
		IMDbID       string `query:"imdb_id"`
		Type         string `query:"type"`
		MALID        int64  `query:"mal_id"`
		AniLibriaID  int64  `query:"anilibria_id"`
		Season       int    `query:"season"`
		Episode      int    `query:"episode"`
		OriginalOnly bool   `query:"original_only"`
		SkipCheck    bool   `query:"skip_check"`
	}
	type VideoSearchOut struct {
		Body catalog.VideosResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog-videos",
		Method:      http.MethodGet,
		Path:        "/api/catalog/videos",
		Summary:     "Discover online HLS/MP4 episode streams across 6 providers",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *VideoSearchIn) (*VideoSearchOut, error) {
		if s.deps.Catalog == nil {
			return &VideoSearchOut{Body: catalog.VideosResponse{Sources: []catalog.OnlineVideoSource{}, Statuses: []catalog.ProviderStatus{}}}, nil
		}
		resp := s.deps.Catalog.SearchVideos(ctx, catalog.VideoQuery{
			Title:        in.Title,
			TitleEn:      in.TitleEn,
			TitleRu:      in.TitleRu,
			TitleRomaji:  in.TitleRomaji,
			TitleJa:      in.TitleJa,
			IMDbID:       in.IMDbID,
			Type:         in.Type,
			MALID:        in.MALID,
			AniLibriaID:  in.AniLibriaID,
			Season:       in.Season,
			Episode:      in.Episode,
			OriginalOnly: in.OriginalOnly,
		})
		if !in.SkipCheck {
			resp.Sources = s.checkVideoSourcesAvailabilityOpts(ctx, resp.Sources, 6, 1800*time.Millisecond, false)
		}
		return &VideoSearchOut{Body: resp}, nil
	})

	type VideoAvailabilityCheckIn struct {
		Body struct {
			Sources []catalog.OnlineVideoSource `json:"sources"`
		}
	}
	type VideoAvailabilityCheckOut struct {
		Body struct {
			Sources []catalog.OnlineVideoSource `json:"sources"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "check-catalog-videos",
		Method:      http.MethodPost,
		Path:        "/api/catalog/videos/check",
		Summary:     "Check availability of candidate online video streams",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *VideoAvailabilityCheckIn) (*VideoAvailabilityCheckOut, error) {
		checked := s.checkVideoSourcesAvailabilityOpts(ctx, in.Body.Sources, len(in.Body.Sources), 2500*time.Millisecond, true)
		var out VideoAvailabilityCheckOut
		out.Body.Sources = checked
		return &out, nil
	})

	type AudioSearchIn struct {
		Title       string `query:"title"`
		TitleEn     string `query:"title_en"`
		TitleRu     string `query:"title_ru"`
		IMDbID      string `query:"imdb_id"`
		MALID       int64  `query:"mal_id"`
		AniLibriaID int64  `query:"anilibria_id"`
		Season      int    `query:"season"`
		Episode     int    `query:"episode"`
	}
	type AudioSearchOut struct {
		Body catalog.AudioTracksResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog-audio",
		Method:      http.MethodGet,
		Path:        "/api/catalog/audio",
		Summary:     "Discover online original/dubbed audio stems and video-derived audio",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *AudioSearchIn) (*AudioSearchOut, error) {
		if s.deps.Catalog == nil {
			return &AudioSearchOut{Body: catalog.AudioTracksResponse{Tracks: []catalog.OnlineAudioTrack{}, Statuses: []catalog.ProviderStatus{}}}, nil
		}
		resp := s.deps.Catalog.SearchAudio(ctx, catalog.AudioQuery{
			Title:       in.Title,
			TitleEn:     in.TitleEn,
			TitleRu:     in.TitleRu,
			IMDbID:      in.IMDbID,
			MALID:       in.MALID,
			AniLibriaID: in.AniLibriaID,
			Season:      in.Season,
			Episode:     in.Episode,
		})
		return &AudioSearchOut{Body: resp}, nil
	})

	type CharSearchIn struct {
		Query      string `query:"q"`
		MALID      int64  `query:"mal_id"`
		AniDBID    int64  `query:"anidb_id"`
		IMDbID     string `query:"imdb_id"`
		Season     int    `query:"season"`
		Episode    int    `query:"episode"`
		Type       string `query:"type"`
		Title      string `query:"title"`
		Source     string `query:"source"`
		SkipFanArt bool   `query:"skip_fanart"`
	}
	type CharSearchOut struct {
		Body catalog.CharacterSearchResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog-characters",
		Method:      http.MethodGet,
		Path:        "/api/catalog/characters/search",
		Summary:     "Search online characters across AniDB, AniList, Shikimori, TVmaze, and Wikidata",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *CharSearchIn) (*CharSearchOut, error) {
		if s.deps.Catalog == nil {
			return &CharSearchOut{Body: catalog.CharacterSearchResponse{Characters: []catalog.CharacterSearchResult{}}}, nil
		}
		resp := s.deps.Catalog.SearchCharacters(ctx, catalog.CharacterSearchQuery{
			Query:      in.Query,
			MALID:      in.MALID,
			AniDBID:    in.AniDBID,
			IMDbID:     in.IMDbID,
			Season:     in.Season,
			Episode:    in.Episode,
			Type:       in.Type,
			Title:      in.Title,
			Source:     in.Source,
			SkipFanArt: in.SkipFanArt,
		})
		return &CharSearchOut{Body: resp}, nil
	})

	s.registerCatalogImportRoutes()
	s.registerKinopoiskMirrorRoutes()

	type TorrentSearchIn struct {
		Query       string `query:"q"`
		Filter      string `query:"filter"` // "raw" | "clean_web" | "all"
		TrustedOnly bool   `query:"trusted_only"`
	}
	type TorrentSearchOut struct {
		Body struct {
			TorrServeAvailable bool                              `json:"torrserve_available"`
			Items              []providers.NyaaTorrentSearchItem `json:"items"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-catalog-torrents",
		Method:      http.MethodGet,
		Path:        "/api/catalog/torrents/search",
		Summary:     "Search clean-video Nyaa.si torrents and report TorrServe availability",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *TorrentSearchIn) (*TorrentSearchOut, error) {
		client := &http.Client{Timeout: 10 * time.Second}
		tsAvailable := providers.CheckTorrServeAlive(ctx, client, s.deps.TorrServeURL)
		items, err := providers.SearchNyaaTorrentsInteractive(ctx, client, in.Query, in.Filter, in.TrustedOnly)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if items == nil {
			items = []providers.NyaaTorrentSearchItem{}
		}
		var out TorrentSearchOut
		out.Body.TorrServeAvailable = tsAvailable
		out.Body.Items = items
		return &out, nil
	})

	type TorrentFilesIn struct {
		Body struct {
			MagnetOrHash string `json:"magnet_or_hash" minLength:"1"`
		}
	}
	type TorrentFilesOut struct {
		Body struct {
			InfoHash string                         `json:"info_hash"`
			Files    []providers.TorrServeVideoFile `json:"files"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "list-torrent-files",
		Method:      http.MethodPost,
		Path:        "/api/catalog/torrents/files",
		Summary:     "Register a magnet/infohash ephemerally in TorrServe and list playable video files",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *TorrentFilesIn) (*TorrentFilesOut, error) {
		if s.deps.TorrServeURL == "" {
			return nil, humaBadRequest(errors.New("TorrServe не настроен (DUBDESK_TORRSERVE_URL)"))
		}
		client := &http.Client{Timeout: 15 * time.Second}
		files, hash, err := providers.ListTorrServeVideoFiles(ctx, client, s.deps.TorrServeURL, in.Body.MagnetOrHash)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if files == nil {
			files = []providers.TorrServeVideoFile{}
		}
		var out TorrentFilesOut
		out.Body.InfoHash = hash
		out.Body.Files = files
		return &out, nil
	})
}
