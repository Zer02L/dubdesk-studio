package api

import (
	"context"
	"errors"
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

func (s *Server) registerCatalogImportRoutes() {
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
			return nil, humaBadRequest(errors.New("catalog disabled"))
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
