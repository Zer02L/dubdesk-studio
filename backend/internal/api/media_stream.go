package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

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
	s.clearVoiceSampleCache(proj.FolderName)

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
