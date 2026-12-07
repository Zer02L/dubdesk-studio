package api

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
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
		return &VideoSearchOut{Body: resp}, nil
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
		Query   string `query:"q"`
		MALID   int64  `query:"mal_id"`
		AniDBID int64  `query:"anidb_id"`
		IMDbID  string `query:"imdb_id"`
		Season  int    `query:"season"`
		Episode int    `query:"episode"`
		Type    string `query:"type"`
		Title   string `query:"title"`
		Source  string `query:"source"`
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
			Query:   in.Query,
			MALID:   in.MALID,
			AniDBID: in.AniDBID,
			IMDbID:  in.IMDbID,
			Season:  in.Season,
			Episode: in.Episode,
			Type:    in.Type,
			Title:   in.Title,
			Source:  in.Source,
		})
		return &CharSearchOut{Body: resp}, nil
	})

	type ImportRemoteSubIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			URL         string `json:"url" minLength:"1"`
			AsSecondary bool   `json:"as_secondary,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "import-catalog-subtitles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/catalog/import-subtitles",
		Summary:     "Download an online subtitle file from an allowlisted HTTPS source and import cues",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *ImportRemoteSubIn) (*struct{ Body ProjectSnapshotDTO }, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		client := &http.Client{Timeout: 12 * time.Second}
		raw, err := providers.DownloadOnlineSubtitle(ctx, client, in.Body.URL)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		parsed, err := subtitles.Parse(raw, "auto")
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if err := s.importParsedSubtitles(ctx, proj, parsed, raw, in.Body.AsSecondary); err != nil {
			return nil, humaInternal(err)
		}
		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &struct{ Body ProjectSnapshotDTO }{Body: *snap}, nil
	})

	type ImportBestSubsIn struct {
		ProjectID string `path:"id"`
		Body      catalog.SubtitleQuery
	}
	type ImportBestSubsOut struct {
		Body struct {
			PrimaryLang       string             `json:"primary_lang,omitempty"`
			PrimaryFilename   string             `json:"primary_filename,omitempty"`
			SecondaryLang     string             `json:"secondary_lang,omitempty"`
			SecondaryFilename string             `json:"secondary_filename,omitempty"`
			Count             int                `json:"count"`
			Snapshot          ProjectSnapshotDTO `json:"snapshot"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "import-best-catalog-subtitles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/catalog/import-best-subtitles",
		Summary:     "Auto-select and import best RU primary + EN secondary online subtitles",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *ImportBestSubsIn) (*ImportBestSubsOut, error) {
		if s.deps.Catalog == nil {
			return nil, humaBadRequest(errorsNew("catalog disabled"))
		}
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}

		mkvRes := s.probeAndExtractMKVSubtitles(ctx, proj, &in.Body)
		if mkvRes.ruRaw != nil {
			parsedRU, perr := subtitles.Parse(mkvRes.ruRaw, "auto")
			if perr == nil && len(parsedRU.Cues) > 0 {
				if ierr := s.importParsedSubtitles(ctx, proj, parsedRU, mkvRes.ruRaw, false); ierr != nil {
					return nil, humaInternal(ierr)
				}
				secLang, secFile := "", ""
				if mkvRes.enRaw != nil {
					if parsedEN, serr := subtitles.Parse(mkvRes.enRaw, "auto"); serr == nil && len(parsedEN.Cues) > 0 {
						if ierr := s.importParsedSubtitles(ctx, proj, parsedEN, mkvRes.enRaw, true); ierr == nil {
							secLang = "en"
							secFile = "MKV встроенная (EN)"
						}
					}
				}
				snap, err := s.loadProjectSnapshot(ctx, proj.ID)
				if err != nil {
					return nil, humaInternal(err)
				}
				var out ImportBestSubsOut
				out.Body.PrimaryLang = "ru"
				out.Body.PrimaryFilename = "MKV встроенная (RU)"
				out.Body.SecondaryLang = secLang
				out.Body.SecondaryFilename = secFile
				out.Body.Count = len(parsedRU.Cues)
				out.Body.Snapshot = *snap
				return &out, nil
			}
		}

		best, err := s.deps.Catalog.FetchBestSubtitles(ctx, in.Body)
		if err != nil {
			if mkvRes.enRaw != nil {
				if parsedEN, perr := subtitles.Parse(mkvRes.enRaw, "auto"); perr == nil && len(parsedEN.Cues) > 0 {
					if ierr := s.importParsedSubtitles(ctx, proj, parsedEN, mkvRes.enRaw, false); ierr != nil {
						return nil, humaInternal(ierr)
					}
					snap, serr := s.loadProjectSnapshot(ctx, proj.ID)
					if serr != nil {
						return nil, humaInternal(serr)
					}
					var out ImportBestSubsOut
					out.Body.PrimaryLang = "en"
					out.Body.PrimaryFilename = "MKV встроенная (EN)"
					out.Body.Count = len(parsedEN.Cues)
					out.Body.Snapshot = *snap
					return &out, nil
				}
			}
			return nil, humaBadRequest(err)
		}

		parsedPrimary, err := subtitles.Parse(best.PrimaryRaw, "auto")
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if err := s.importParsedSubtitles(ctx, proj, parsedPrimary, best.PrimaryRaw, false); err != nil {
			return nil, humaInternal(err)
		}
		secLang, secFile := "", ""
		if mkvRes.enRaw != nil && best.PrimaryLang == "ru" {
			if parsedEN, serr := subtitles.Parse(mkvRes.enRaw, "auto"); serr == nil && len(parsedEN.Cues) > 0 {
				if ierr := s.importParsedSubtitles(ctx, proj, parsedEN, mkvRes.enRaw, true); ierr == nil {
					secLang = "en"
					secFile = "MKV встроенная (EN)"
				}
			}
		} else if len(best.SecondaryRaw) > 0 {
			if parsedSec, serr := subtitles.Parse(best.SecondaryRaw, "auto"); serr == nil && len(parsedSec.Cues) > 0 {
				if ierr := s.importParsedSubtitles(ctx, proj, parsedSec, best.SecondaryRaw, true); ierr == nil {
					secLang = best.SecondaryLang
					if best.Secondary != nil {
						secFile = best.Secondary.Filename
					}
				}
			}
		}
		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out ImportBestSubsOut
		out.Body.PrimaryLang = best.PrimaryLang
		if best.Primary != nil {
			out.Body.PrimaryFilename = best.Primary.Filename
		}
		out.Body.SecondaryLang = secLang
		out.Body.SecondaryFilename = secFile
		out.Body.Count = len(parsedPrimary.Cues)
		out.Body.Snapshot = *snap
		return &out, nil
	})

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
			return nil, humaBadRequest(errorsNew("TorrServe не настроен (DUBDESK_TORRSERVE_URL)"))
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

type mkvExtractedSubs struct {
	ruRaw []byte
	enRaw []byte
}

func (s *Server) probeAndExtractMKVSubtitles(ctx context.Context, proj sqlc.Project, q *catalog.SubtitleQuery) mkvExtractedSubs {
	var res mkvExtractedSubs
	srcFull, origAsset, onlineAsset, useOnline, err := s.resolveActiveVideoSource(ctx, proj)
	if err != nil {
		return res
	}
	if q.VideoDurationMs <= 0 {
		if useOnline && onlineAsset.DurationMs > 0 {
			q.VideoDurationMs = onlineAsset.DurationMs
		} else if !useOnline && origAsset.DurationMs > 0 {
			q.VideoDurationMs = origAsset.DurationMs
		} else if proj.DurationMs > 0 {
			q.VideoDurationMs = proj.DurationMs
		}
	}
	if q.VideoFilename == "" {
		if useOnline {
			q.VideoFilename = onlineAsset.RelPath + " " + onlineAsset.CodecInfoJson
		} else {
			q.VideoFilename = origAsset.RelPath
		}
	}
	if s.deps.MediaEnv == nil {
		return res
	}
	env := s.deps.MediaEnv.Detect(ctx)
	if !env.Available || env.FFprobePath == "" || env.FFmpegPath == "" {
		return res
	}
	// Probe only local files or MKV/TorrServe streams (skip HLS .m3u8 playlists).
	lowerSrc := strings.ToLower(srcFull)
	if strings.Contains(lowerSrc, ".m3u8") {
		return res
	}

	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	probe, perr := media.Probe(probeCtx, env.FFprobePath, srcFull)
	if perr != nil {
		return res
	}
	if probe.DurationMs > 0 {
		q.VideoDurationMs = probe.DurationMs
	}
	if len(probe.SubtitleStreams) == 0 {
		return res
	}

	ruIdx, enIdx, fallbackIdx := -1, -1, -1
	for _, st := range probe.SubtitleStreams {
		codec := strings.ToLower(st.CodecName)
		if codec == "hdmv_pgs_subtitle" || codec == "dvd_subtitle" || codec == "pgssub" {
			continue
		}
		if fallbackIdx < 0 {
			fallbackIdx = st.Index
		}
		lang := strings.ToLower(strings.TrimSpace(st.Language))
		title := strings.ToLower(strings.TrimSpace(st.Title))
		switch {
		case ruIdx < 0 && (lang == "ru" || lang == "rus" || strings.Contains(title, "rus") || strings.Contains(title, "рус")):
			ruIdx = st.Index
		case enIdx < 0 && (lang == "en" || lang == "eng" || strings.Contains(title, "eng") || strings.Contains(title, "crunchyroll") || strings.Contains(title, "dialogue")):
			enIdx = st.Index
		}
	}
	if enIdx < 0 && fallbackIdx >= 0 && fallbackIdx != ruIdx {
		enIdx = fallbackIdx
	}

	extractToBytes := func(streamIdx int, name string) []byte {
		if streamIdx < 0 {
			return nil
		}
		dstFull, derr := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/"+name)
		if derr != nil {
			return nil
		}
		exCtx, exCancel := context.WithTimeout(ctx, 10*time.Second)
		defer exCancel()
		if err := media.ExtractSubtitleTrack(exCtx, env.FFmpegPath, srcFull, streamIdx, dstFull); err != nil {
			return nil
		}
		raw, rerr := os.ReadFile(dstFull)
		if rerr != nil || len(raw) == 0 {
			return nil
		}
		return raw
	}

	res.ruRaw = extractToBytes(ruIdx, "extracted_ru.ass")
	res.enRaw = extractToBytes(enIdx, "extracted_en.ass")
	return res
}
