package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) registerMediaRoutes() {
	type AttachURLIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			URL           string `json:"url" minLength:"1"`
			Kind          string `json:"kind,omitempty"` // "hls" | "mp4"
			Label         string `json:"label,omitempty"`
			SourceSite    string `json:"source_site,omitempty"`
			ProxyRequired bool   `json:"proxy_required,omitempty"`
			DurationMs    int64  `json:"duration_ms,omitempty"`
		}
	}
	type AssetOut struct {
		Body MediaAssetDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "attach-online-media",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/media/attach-url",
		Summary:     "Attach a direct online HLS/MP4 URL to the project",
		Tags:        []string{"Media"},
	}, func(ctx context.Context, in *AttachURLIn) (*AssetOut, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		metaJSON, _ := json.Marshal(map[string]any{
			"url":            in.Body.URL,
			"kind":           in.Body.Kind,
			"label":          in.Body.Label,
			"source_site":    in.Body.SourceSite,
			"proxy_required": in.Body.ProxyRequired,
		})
		durMs := in.Body.DurationMs
		if durMs <= 0 {
			durMs = proj.DurationMs
		}
		row, err := s.deps.DB.WriteQ.CreateMediaAsset(ctx, sqlc.CreateMediaAssetParams{
			ID:              "media-" + uuid.NewString()[:8],
			ProjectID:       proj.ID,
			Kind:            "online_stream",
			RelPath:         in.Body.URL,
			CodecInfoJson:   string(metaJSON),
			AudioTrackIndex: 0,
			DurationMs:      durMs,
			SampleRate:      48000,
			CreatedAt:       time.Now().UnixMilli(),
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		if durMs > proj.DurationMs {
			_, _ = s.deps.DB.WriteQ.UpdateProject(ctx, sqlc.UpdateProjectParams{
				TitleRu:    proj.TitleRu,
				TitleEn:    proj.TitleEn,
				FpsNum:     proj.FpsNum,
				FpsDen:     proj.FpsDen,
				DurationMs: durMs,
				UpdatedAt:  time.Now().UnixMilli(),
				ID:         proj.ID,
			})
		}
		return &AssetOut{Body: MediaAssetDTO{
			ID:              row.ID,
			ProjectID:       row.ProjectID,
			Kind:            row.Kind,
			RelPath:         row.RelPath,
			CodecInfoJSON:   row.CodecInfoJson,
			AudioTrackIndex: row.AudioTrackIndex,
			DurationMs:      row.DurationMs,
			SampleRate:      row.SampleRate,
			CreatedAt:       row.CreatedAt,
		}}, nil
	})

	type StartHLSIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			AudioTrackIndex int     `json:"audio_track_index,omitempty"`
			StartSec        float64 `json:"start_sec,omitempty"`
			LowBitrate720p  bool    `json:"low_bitrate_720p,omitempty"`
		}
	}
	type StartHLSOut struct {
		Body struct {
			PlaylistURL string `json:"playlist_url"`
			Tier        string `json:"tier"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "start-hls-proxy",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/media/hls/start",
		Summary:     "Start or seek local FFmpeg HLS segmentation for an imported video",
		Tags:        []string{"Media"},
	}, func(ctx context.Context, in *StartHLSIn) (*StartHLSOut, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		var srcFull string
		var tier media.TranscodeTier
		waitTimeout := 4 * time.Second
		srcFull, origAsset, onlineAsset, useOnline, err := s.resolveActiveVideoSource(ctx, proj)
		if err != nil {
			var he huma.StatusError
			if errors.As(err, &he) {
				return nil, he
			}
			return nil, humaBadRequest(err)
		}
		if !useOnline {
			var probe media.ProbeResult
			_ = json.Unmarshal([]byte(origAsset.CodecInfoJson), &probe)
			tier = probe.Tier
		} else {
			waitTimeout = 10 * time.Second
			metaLower := strings.ToLower(onlineAsset.RelPath + " " + onlineAsset.CodecInfoJson)
			if strings.Contains(metaLower, "x265") ||
				strings.Contains(metaLower, "hevc") ||
				strings.Contains(metaLower, "10bit") ||
				strings.Contains(metaLower, "10 bits") ||
				strings.Contains(metaLower, "ma10p") ||
				strings.Contains(metaLower, "hi10") {
				tier = media.Tier2Transcode
			} else if s.deps.MediaEnv != nil {
				if ffprobePath := s.deps.MediaEnv.Detect(ctx).FFprobePath; ffprobePath != "" {
					probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
					if probeRes, perr := media.Probe(probeCtx, ffprobePath, srcFull); perr == nil {
						tier = probeRes.Tier
					}
					cancel()
				}
			}
			if tier == "" {
				tier = media.Tier2Transcode
			}
		}

		proxyDir, err := s.deps.ProjectFS.Resolve(proj.FolderName, "media/proxy_stream")
		if err != nil {
			return nil, humaInternal(err)
		}
		if tier == "" {
			tier = media.Tier2Transcode
		}
		hwEnc := "libx264"
		if s.deps.MediaEnv != nil {
			env := s.deps.MediaEnv.Detect(ctx)
			if env.HWEncoder != "" {
				hwEnc = env.HWEncoder
			}
		}

		if err := s.deps.HLS.StartOrSeek(context.Background(), media.HLSRequest{
			ProjectID:      proj.ID,
			SourcePath:     srcFull,
			ProxyDir:       proxyDir,
			AudioTrackIdx:  in.Body.AudioTrackIndex,
			StartSec:       in.Body.StartSec,
			Tier:           tier,
			HWEncoder:      hwEnc,
			LowBitrate720p: in.Body.LowBitrate720p,
		}); err != nil {
			return nil, humaInternal(err)
		}
		_ = media.WaitPlaylistReady(ctx, filepath.Join(proxyDir, "playlist.m3u8"), waitTimeout)

		var out StartHLSOut
		out.Body.PlaylistURL = "/api/projects/" + proj.ID + "/media/hls/playlist.m3u8"
		out.Body.Tier = string(tier)
		return &out, nil
	})

	type FontsOut struct {
		Body struct {
			Fonts []string `json:"fonts"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "list-project-fonts",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/fonts",
		Summary:     "List extracted MKV fonts available for JASSUB",
		Tags:        []string{"Media"},
	}, func(ctx context.Context, in *struct{ ID string `path:"id"` }) (*FontsOut, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		fontsDir, err := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/fonts")
		if err != nil {
			return nil, humaInternal(err)
		}
		fonts, err := media.ListFonts(fontsDir)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out FontsOut
		out.Body.Fonts = fonts
		return &out, nil
	})

	type ExtractSubIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			StreamIndex int `json:"stream_index"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "extract-mkv-subtitles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/subtitles/extract",
		Summary:     "Extract an embedded subtitle stream from local or online MKV and import cues",
		Tags:        []string{"Media"},
	}, func(ctx context.Context, in *ExtractSubIn) (*struct{ Body ProjectSnapshotDTO }, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		srcFull, _, _, _, err := s.resolveActiveVideoSource(ctx, proj)
		if err != nil {
			var he huma.StatusError
			if errors.As(err, &he) {
				return nil, he
			}
			return nil, humaBadRequest(err)
		}
		dstFull, err := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/extracted.ass")
		if err != nil {
			return nil, humaInternal(err)
		}
		env := s.deps.MediaEnv.Detect(ctx)
		if !env.Available {
			return nil, humaBadRequest(errorsNew("FFmpeg unavailable"))
		}
		if err := media.ExtractSubtitleTrack(ctx, env.FFmpegPath, srcFull, in.Body.StreamIndex, dstFull); err != nil {
			return nil, humaInternal(err)
		}
		raw, err := os.ReadFile(dstFull)
		if err != nil {
			return nil, humaInternal(err)
		}
		parsed, err := subtitles.Parse(raw, "auto")
		if err != nil {
			return nil, humaInternal(err)
		}
		if err := s.importParsedSubtitles(ctx, proj, parsed, raw, false); err != nil {
			return nil, humaInternal(err)
		}
		snap, err := s.loadProjectSnapshot(ctx, proj.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &struct{ Body ProjectSnapshotDTO }{Body: *snap}, nil
	})

	// Binary/streaming chi routes
	s.router.Post("/api/projects/{id}/media/upload", s.handleMediaUpload)
	s.router.Get("/api/projects/{id}/media/hls/{file}", s.handleServeHLSFile)
	s.router.Get("/api/projects/{id}/media/assets/{assetId}/stream", s.handleStreamMediaAsset)
	s.router.Get("/api/projects/{id}/fonts/{filename}", s.handleServeFont)
}

func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID := chi.URLParam(r, "id")
	proj, err := s.deps.DB.ReadQ.GetProject(ctx, projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var filePart *multipart.Part
	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			http.Error(w, perr.Error(), http.StatusBadRequest)
			return
		}
		if part.FormName() == "file" {
			filePart = part
			break
		}
		_ = part.Close()
	}
	if filePart == nil {
		http.Error(w, "missing multipart 'file'", http.StatusBadRequest)
		return
	}
	defer func() { _ = filePart.Close() }()

	ext := strings.ToLower(filepath.Ext(filePart.FileName()))
	if ext == "" {
		ext = ".mkv"
	}
	relPath := path.Join("media", "source_"+uuid.NewString()[:6]+ext)
	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, relPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	dst, err := os.Create(fullPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := io.Copy(dst, filePart); err != nil {
		_ = dst.Close()
		_ = os.Remove(fullPath)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(fullPath)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var probeRes *media.ProbeResult
	codecJSON := "{}"
	durMs := proj.DurationMs
	fpsNum, fpsDen := proj.FpsNum, proj.FpsDen
	var extractedFonts []string

	if s.deps.MediaEnv != nil {
		env := s.deps.MediaEnv.Detect(ctx)
		if env.Available {
			if p, perr := media.Probe(ctx, env.FFprobePath, fullPath); perr == nil {
				probeRes = p
				if raw, merr := json.Marshal(p); merr == nil {
					codecJSON = string(raw)
				}
				if p.DurationMs > 0 {
					durMs = p.DurationMs
				}
				if p.FPSNum > 0 && p.FPSDen > 0 {
					fpsNum, fpsDen = p.FPSNum, p.FPSDen
				}
			}
			if fontsDir, ferr := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/fonts"); ferr == nil {
				extractedFonts, _ = media.ExtractMKVFonts(ctx, env.FFmpegPath, fullPath, fontsDir)
			}
		}
	}

	asset, err := s.deps.DB.WriteQ.CreateMediaAsset(ctx, sqlc.CreateMediaAssetParams{
		ID:              "media-" + uuid.NewString()[:8],
		ProjectID:       proj.ID,
		Kind:            "original_video",
		RelPath:         relPath,
		CodecInfoJson:   codecJSON,
		AudioTrackIndex: 0,
		DurationMs:      durMs,
		SampleRate:      48000,
		CreatedAt:       time.Now().UnixMilli(),
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, _ = s.deps.DB.WriteQ.UpdateProject(ctx, sqlc.UpdateProjectParams{
		TitleRu:    proj.TitleRu,
		TitleEn:    proj.TitleEn,
		FpsNum:     fpsNum,
		FpsDen:     fpsDen,
		DurationMs: durMs,
		UpdatedAt:  time.Now().UnixMilli(),
		ID:         proj.ID,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"asset":           asset,
		"probe":           probeRes,
		"extracted_fonts": extractedFonts,
	})
}

func (s *Server) handleServeHLSFile(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	file := filepath.Base(chi.URLParam(r, "file"))
	if file == "" || strings.Contains(file, "..") {
		http.Error(w, "invalid file", http.StatusBadRequest)
		return
	}
	proj, err := s.deps.DB.ReadQ.GetProject(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, path.Join("media/proxy_stream", file))
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	switch strings.ToLower(filepath.Ext(file)) {
	case ".m3u8":
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
	case ".m4s", ".mp4":
		w.Header().Set("Content-Type", "video/mp4")
	}
	http.ServeFile(w, r, fullPath)
}

func (s *Server) handleStreamMediaAsset(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	assetID := chi.URLParam(r, "assetId")
	proj, err := s.deps.DB.ReadQ.GetProject(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	asset, err := s.deps.DB.ReadQ.GetMediaAsset(r.Context(), assetID)
	if err != nil || asset.ProjectID != proj.ID {
		http.Error(w, "asset not found", http.StatusNotFound)
		return
	}
	if strings.HasPrefix(asset.RelPath, "http://") || strings.HasPrefix(asset.RelPath, "https://") {
		http.Redirect(w, r, asset.RelPath, http.StatusTemporaryRedirect)
		return
	}

	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, asset.RelPath)
	if err != nil {
		http.Error(w, "invalid asset path", http.StatusBadRequest)
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Accept-Ranges", "bytes")
	http.ServeContent(w, r, filepath.Base(fullPath), st.ModTime(), f)
}

func (s *Server) handleServeFont(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	filename := filepath.Base(chi.URLParam(r, "filename"))
	proj, err := s.deps.DB.ReadQ.GetProject(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, path.Join("subtitles/fonts", filename))
	if err != nil {
		http.Error(w, "invalid font path", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, fullPath)
}

func (s *Server) resolveActiveVideoSource(
	ctx context.Context,
	proj sqlc.Project,
) (srcFull string, origAsset sqlc.MediaAsset, onlineAsset sqlc.MediaAsset, useOnline bool, err error) {
	origAsset, origErr := s.deps.DB.ReadQ.GetLatestMediaAssetByKind(ctx, sqlc.GetLatestMediaAssetByKindParams{
		ProjectID: proj.ID,
		Kind:      "original_video",
	})
	onlineAsset, onlineErr := s.deps.DB.ReadQ.GetLatestMediaAssetByKind(ctx, sqlc.GetLatestMediaAssetByKindParams{
		ProjectID: proj.ID,
		Kind:      "online_stream",
	})

	if onlineErr == nil && (origErr != nil || onlineAsset.CreatedAt >= origAsset.CreatedAt) {
		rawSrc := strings.TrimSpace(onlineAsset.RelPath)
		if target, ok, terr := s.resolveTorrServeProxyPath(rawSrc); ok {
			if terr != nil {
				return "", origAsset, onlineAsset, true, terr
			}
			return target, origAsset, onlineAsset, true, nil
		}
		parsed, perr := validateAllowedMediaURL(rawSrc)
		if perr != nil {
			return "", origAsset, onlineAsset, true, perr
		}
		return parsed.String(), origAsset, onlineAsset, true, nil
	}
	if origErr == nil {
		resolved, rerr := s.deps.ProjectFS.Resolve(proj.FolderName, origAsset.RelPath)
		if rerr != nil {
			return "", origAsset, onlineAsset, false, rerr
		}
		return resolved, origAsset, onlineAsset, false, nil
	}
	return "", origAsset, onlineAsset, false, humaNotFound("no original_video or online_stream asset imported")
}

func errorsNew(msg string) error {
	return &strErr{msg: msg}
}

type strErr struct{ msg string }

func (e *strErr) Error() string { return e.msg }

func parseInt64OrZero(s string) int64 {
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}
