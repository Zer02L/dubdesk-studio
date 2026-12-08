package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/audio"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) registerAudioImportRoutes() {
	type ImportAudioURLIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			URL     string `json:"url" minLength:"1"`
			Name    string `json:"name,omitempty"`
			Source  string `json:"source,omitempty"`
			Kind    string `json:"kind,omitempty"`
			ActorID string `json:"actor_id,omitempty"`
			StartMs int64  `json:"start_ms,omitempty"`
		}
	}
	type TrackOut struct {
		Body AudioTrackDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "import-audio-url",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/audio/import-url",
		Summary:     "Import an allowlisted online audio/video stream into a project audio track",
		Tags:        []string{"Audio"},
	}, func(ctx context.Context, in *ImportAudioURLIn) (*TrackOut, error) {
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		parsed, err := validateAllowedMediaURL(in.Body.URL)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		finalURL, err := resolveValidatedMediaURL(ctx, parsed)
		if err != nil {
			return nil, humaBadRequest(err)
		}

		trackID := "trk-" + uuid.NewString()[:8]
		source := strings.TrimSpace(in.Body.Source)
		if source == "" {
			source = strings.TrimSpace(in.Body.Kind)
		}
		if source == "" {
			source = "online"
		}
		name := strings.TrimSpace(in.Body.Name)
		if name == "" {
			base := path.Base(parsed.Path)
			if base != "" && base != "/" && base != "." {
				name = strings.TrimSuffix(base, path.Ext(base))
			}
			if name == "" {
				name = "Online Audio"
			}
		}

		env := s.deps.MediaEnv.Detect(ctx)
		if env.Available {
			wavRel := path.Join("stems", trackID+".wav")
			wavFull, err := s.deps.ProjectFS.Resolve(proj.FolderName, wavRel)
			if err != nil {
				return nil, humaBadRequest(err)
			}
			if err := os.MkdirAll(filepath.Dir(wavFull), 0o755); err != nil {
				return nil, humaInternal(err)
			}
			if err := exec.CommandContext(
				ctx,
				env.FFmpegPath,
				"-y",
				"-user_agent", proxyBrowserUserAgent,
				"-i", finalURL,
				"-vn",
				"-ar", "48000",
				"-ac", "1",
				"-c:a", "pcm_s16le",
				wavFull,
			).Run(); err != nil {
				return nil, humaBadRequest(errors.New("failed to extract audio from remote stream"))
			}
			tr, err := s.finalizeImportedAudioTrack(ctx, proj, trackID, in.Body.ActorID, source, name, in.Body.StartMs, wavRel, wavFull, env)
			if err != nil {
				return nil, humaInternal(err)
			}
			return &TrackOut{Body: toAudioTrackDTO(tr)}, nil
		}

		// No FFmpeg available: allow direct non-HLS audio file download.
		if strings.Contains(strings.ToLower(parsed.Path), ".m3u8") {
			return nil, humaBadRequest(errors.New("ffmpeg is required to import HLS streams"))
		}
		client := newValidatedRedirectClient(30*time.Second, validateAllowedMediaURL)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, finalURL, nil)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		req.Header.Set("User-Agent", proxyBrowserUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, humaBadRequest(errors.New("upstream audio fetch failed"))
		}

		ext := strings.ToLower(path.Ext(parsed.Path))
		if ext == "" || len(ext) > 6 {
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			switch {
			case strings.Contains(ct, "wav"):
				ext = ".wav"
			case strings.Contains(ct, "ogg"):
				ext = ".ogg"
			case strings.Contains(ct, "mp4") || strings.Contains(ct, "aac"):
				ext = ".m4a"
			default:
				ext = ".mp3"
			}
		}
		rawRel := path.Join("stems", trackID+ext)
		rawFull, err := s.deps.ProjectFS.Resolve(proj.FolderName, rawRel)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		if err := os.MkdirAll(filepath.Dir(rawFull), 0o755); err != nil {
			return nil, humaInternal(err)
		}
		dst, err := os.Create(rawFull)
		if err != nil {
			return nil, humaInternal(err)
		}
		if _, err := io.Copy(dst, io.LimitReader(resp.Body, 64<<20)); err != nil {
			_ = dst.Close()
			return nil, humaInternal(err)
		}
		_ = dst.Close()

		tr, err := s.finalizeImportedAudioTrack(ctx, proj, trackID, in.Body.ActorID, source, name, in.Body.StartMs, rawRel, rawFull, env)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &TrackOut{Body: toAudioTrackDTO(tr)}, nil
	})
}

func (s *Server) handlePutChunk(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessionID := chi.URLParam(r, "sessionId")
	actorID := chi.URLParam(r, "actorId")
	seqNo, err := strconv.ParseInt(chi.URLParam(r, "seqNo"), 10, 64)
	if err != nil || seqNo < 0 {
		http.Error(w, "invalid seqNo", http.StatusBadRequest)
		return
	}

	sess, err := s.deps.DB.ReadQ.GetRecordingSession(ctx, sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	proj, err := s.deps.DB.ReadQ.GetProject(ctx, sess.ProjectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}

	var meta audio.ChunkMeta
	if hdrMeta := r.Header.Get("X-Chunk-Meta"); hdrMeta != "" {
		_ = json.Unmarshal([]byte(hdrMeta), &meta)
	} else {
		q := r.URL.Query()
		meta.SampleRate, _ = strconv.Atoi(q.Get("sampleRate"))
		meta.Channels, _ = strconv.Atoi(q.Get("channels"))
		meta.ExactSampleOffset = parseInt64OrZero(q.Get("exactSampleOffset"))
		meta.MediaPositionAtChunkMs = parseInt64OrZero(q.Get("mediaPositionAtChunkMs"))
		meta.ServerUtcEstimatedMs = parseInt64OrZero(q.Get("serverUtcEstimatedMs"))
		meta.DeviceLatencyMs = parseInt64OrZero(q.Get("deviceLatencyMs"))
		meta.SampleCount = parseInt64OrZero(q.Get("sampleCount"))
	}

	key := audio.ChunkKey{
		ProjectFolder: proj.FolderName,
		SessionID:     sess.ID,
		ActorID:       actorID,
		SeqNo:         seqNo,
	}
	if err := s.deps.Chunks.PutChunk(ctx, key, meta, r.Body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"session_id": sess.ID,
		"actor_id":   actorID,
		"seq_no":     seqNo,
	})
}

func (s *Server) handleImportAudioTrack(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID := chi.URLParam(r, "id")
	proj, err := s.deps.DB.ReadQ.GetProject(ctx, projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	// #nosec G120 -- request body size bounded by http.MaxBytesReader above
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing multipart 'file'", http.StatusBadRequest)
		return
	}
	defer func() { _ = file.Close() }()

	trackID := "trk-" + uuid.NewString()[:8]
	source := r.FormValue("source")
	if source == "" {
		source = "import"
	}
	actorID := r.FormValue("actor_id")
	name := r.FormValue("name")
	if name == "" {
		name = strings.TrimSuffix(header.Filename, filepath.Ext(header.Filename))
	}
	startMs := parseInt64OrZero(r.FormValue("start_ms"))

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" {
		ext = ".wav"
	}
	rawRel := path.Join("stems", trackID+ext)
	rawFull, err := s.deps.ProjectFS.Resolve(proj.FolderName, rawRel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(filepath.Dir(rawFull), 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	dst, err := os.Create(rawFull)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		_ = dst.Close()
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = dst.Close()

	wavRel := rawRel
	wavFull := rawFull

	env := s.deps.MediaEnv.Detect(ctx)
	if ext != ".wav" && env.Available {
		wavRel = path.Join("stems", trackID+".wav")
		wavFull, _ = s.deps.ProjectFS.Resolve(proj.FolderName, wavRel)
		_ = exec.CommandContext(ctx, env.FFmpegPath, "-y", "-i", rawFull, "-ar", "48000", "-ac", "1", "-c:a", "pcm_s16le", wavFull).Run()
	}

	tr, err := s.finalizeImportedAudioTrack(ctx, proj, trackID, actorID, source, name, startMs, wavRel, wavFull, env)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, toAudioTrackDTO(tr))
}

func (s *Server) finalizeImportedAudioTrack(
	ctx context.Context,
	proj sqlc.Project,
	trackID string,
	actorID string,
	source string,
	name string,
	startMs int64,
	wavRel string,
	wavFull string,
	env media.EnvStatus,
) (sqlc.AudioTrack, error) {
	opusRel := ""
	var durMs int64
	peaksRel := ""
	if pd, dms, rerr := audio.ComputePeaksFromWAVFile(wavFull); rerr == nil && pd.SampleRate > 0 {
		durMs = dms
		peaksRel = path.Join("peaks", trackID+".peaks")
		if peaksFull, perr := s.deps.ProjectFS.Resolve(proj.FolderName, peaksRel); perr == nil {
			if pb, err := audio.EncodePeaks(pd); err == nil {
				_ = store.AtomicWriteFile(peaksFull, pb, 0o644)
			}
		}
	}

	if env.Available {
		candOpus := path.Join("stems", trackID+".opus")
		if opusFull, oerr := s.deps.ProjectFS.Resolve(proj.FolderName, candOpus); oerr == nil {
			if exec.CommandContext(ctx, env.FFmpegPath, "-y", "-i", wavFull, "-c:a", "libopus", "-b:a", "128k", opusFull).Run() == nil {
				opusRel = candOpus
			}
		}
	}

	return s.deps.DB.WriteQ.CreateAudioTrack(ctx, sqlc.CreateAudioTrackParams{
		ID:           trackID,
		ProjectID:    proj.ID,
		ActorID:      sql.NullString{String: actorID, Valid: actorID != ""},
		Source:       source,
		Name:         name,
		WavRelPath:   wavRel,
		OpusRelPath:  opusRel,
		PeaksRelPath: peaksRel,
		StartMs:      startMs,
		OffsetMs:     0,
		Volume:       1.0,
		ColorHex:     "#14B8A6",
		DurationMs:   durMs,
		CreatedAt:    time.Now().UnixMilli(),
	})
}

func (s *Server) handleStreamAudioFile(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	rel := r.URL.Query().Get("path")
	if !isValidProjectSubPath(rel) || (!strings.HasPrefix(rel, "stems/") && !strings.HasPrefix(rel, "media/") && !strings.HasPrefix(rel, "reaper_watch/")) {
		http.Error(w, "invalid audio rel path", http.StatusBadRequest)
		return
	}
	proj, err := s.deps.DB.ReadQ.GetProject(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, rel)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		http.Error(w, "audio not found", http.StatusNotFound)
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

func (s *Server) handleServePeaks(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	rel := r.URL.Query().Get("path")
	if !isValidProjectSubPath(rel) || !strings.HasPrefix(rel, "peaks/") {
		http.Error(w, "invalid peaks path", http.StatusBadRequest)
		return
	}
	proj, err := s.deps.DB.ReadQ.GetProject(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, rel)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, fullPath)
}
