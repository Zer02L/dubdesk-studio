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

func (s *Server) registerAudioRoutes() {
	type CreateSessionIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			RoomCode      string `json:"room_code,omitempty"`
			AnchorMediaMs int64  `json:"anchor_media_ms"`
		}
	}
	type SessionOut struct {
		Body struct {
			ID                 string `json:"id"`
			ProjectID          string `json:"project_id"`
			RoomCode           string `json:"room_code"`
			AnchorMediaMs      int64  `json:"anchor_media_ms"`
			StartedServerUtcMs int64  `json:"started_server_utc_ms"`
			State              string `json:"state"`
			CreatedAt          int64  `json:"created_at"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "create-recording-session",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/sessions",
		Summary:     "Create a Double-Ender recording session",
		Tags:        []string{"Audio"},
	}, func(ctx context.Context, in *CreateSessionIn) (*SessionOut, error) {
		if _, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID); err != nil {
			return nil, humaNotFound("project not found")
		}
		roomCode := in.Body.RoomCode
		if roomCode == "" {
			roomCode = in.ProjectID
		}
		now := time.Now().UnixMilli()
		row, err := s.deps.DB.WriteQ.CreateRecordingSession(ctx, sqlc.CreateRecordingSessionParams{
			ID:                 "sess-" + uuid.NewString()[:8],
			ProjectID:          in.ProjectID,
			RoomCode:           roomCode,
			AnchorMediaMs:      in.Body.AnchorMediaMs,
			StartedServerUtcMs: now,
			State:              "recording",
			CreatedAt:          now,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		var out SessionOut
		out.Body.ID = row.ID
		out.Body.ProjectID = row.ProjectID
		out.Body.RoomCode = row.RoomCode
		out.Body.AnchorMediaMs = row.AnchorMediaMs
		out.Body.StartedServerUtcMs = row.StartedServerUtcMs
		out.Body.State = row.State
		out.Body.CreatedAt = row.CreatedAt
		return &out, nil
	})

	type FinalizeSessionIn struct {
		SessionID string `path:"sessionId"`
	}
	type FinalizeSessionOut struct {
		Body struct {
			SessionID string                `json:"session_id"`
			Stems     []audio.FinalizedStem `json:"stems"`
			Tracks    []AudioTrackDTO       `json:"tracks"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "finalize-recording-session",
		Method:      http.MethodPost,
		Path:        "/api/sessions/{sessionId}/finalize",
		Summary:     "Assemble uploaded Double-Ender chunks into 48kHz WAV, Opus preview, and .peaks",
		Tags:        []string{"Audio"},
	}, func(ctx context.Context, in *FinalizeSessionIn) (*FinalizeSessionOut, error) {
		sess, err := s.deps.DB.ReadQ.GetRecordingSession(ctx, in.SessionID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("session not found")
			}
			return nil, humaInternal(err)
		}
		proj, err := s.deps.DB.ReadQ.GetProject(ctx, sess.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}

		stems, err := s.deps.Chunks.FinalizeSession(ctx, proj.FolderName, sess.ID)
		if err != nil {
			return nil, humaInternal(err)
		}

		actorRows, _ := s.deps.DB.ReadQ.ListActorsByProject(ctx, proj.ID)
		actorByID := make(map[string]sqlc.Actor, len(actorRows))
		for _, a := range actorRows {
			actorByID[a.ID] = a
		}

		var createdTracks []AudioTrackDTO
		now := time.Now().UnixMilli()
		for _, st := range stems {
			name := "Запись " + st.ActorID
			color := "#3B82F6"
			var actorNull sql.NullString
			if act, ok := actorByID[st.ActorID]; ok {
				name = act.Name + " (Double-Ender)"
				color = act.ColorHex
				actorNull = sql.NullString{String: act.ID, Valid: true}
			}
			tr, err := s.deps.DB.WriteQ.CreateAudioTrack(ctx, sqlc.CreateAudioTrackParams{
				ID:           "trk-" + uuid.NewString()[:8],
				ProjectID:    proj.ID,
				ActorID:      actorNull,
				Source:       "double_ender",
				Name:         name,
				WavRelPath:   st.WAVRelPath,
				OpusRelPath:  st.OpusRelPath,
				PeaksRelPath: st.PeaksRelPath,
				StartMs:      st.StartMs,
				OffsetMs:     0,
				Volume:       1.0,
				ColorHex:     color,
				DurationMs:   st.DurationMs,
				CreatedAt:    now,
			})
			if err != nil {
				return nil, humaInternal(err)
			}
			createdTracks = append(createdTracks, toAudioTrackDTO(tr))
		}

		_, _ = s.deps.DB.WriteQ.UpdateRecordingSessionState(ctx, sqlc.UpdateRecordingSessionStateParams{
			State:              "finalized",
			AnchorMediaMs:      sess.AnchorMediaMs,
			StartedServerUtcMs: sess.StartedServerUtcMs,
			ID:                 sess.ID,
		})

		if s.deps.RoomHub != nil && len(createdTracks) > 0 {
			s.deps.RoomHub.BroadcastEvent(proj.ID, "take_added", map[string]any{
				"session_id": sess.ID,
				"tracks":     createdTracks,
			})
		}

		var out FinalizeSessionOut
		out.Body.SessionID = sess.ID
		out.Body.Stems = stems
		out.Body.Tracks = createdTracks
		return &out, nil
	})

	type UpdateTrackIn struct {
		TrackID string `path:"trackId"`
		Body    struct {
			Name     *string  `json:"name,omitempty"`
			ActorID  *string  `json:"actor_id,omitempty"`
			StartMs  *int64   `json:"start_ms,omitempty"`
			OffsetMs *int64   `json:"offset_ms,omitempty"`
			Volume   *float64 `json:"volume,omitempty"`
			Muted    *bool    `json:"muted,omitempty"`
			Solo     *bool    `json:"solo,omitempty"`
			ColorHex *string  `json:"color_hex,omitempty"`
		}
	}
	type TrackOut struct {
		Body AudioTrackDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "update-audio-track",
		Method:      http.MethodPatch,
		Path:        "/api/audio-tracks/{trackId}",
		Summary:     "Update audio track gain, offset, mute/solo, or actor link",
		Tags:        []string{"Audio"},
	}, func(ctx context.Context, in *UpdateTrackIn) (*TrackOut, error) {
		cur, err := s.deps.DB.ReadQ.GetAudioTrack(ctx, in.TrackID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("audio track not found")
			}
			return nil, humaInternal(err)
		}
		if in.Body.Name != nil {
			cur.Name = *in.Body.Name
		}
		if in.Body.ActorID != nil {
			cur.ActorID = sql.NullString{String: *in.Body.ActorID, Valid: *in.Body.ActorID != ""}
		}
		if in.Body.StartMs != nil {
			cur.StartMs = *in.Body.StartMs
		}
		if in.Body.OffsetMs != nil {
			cur.OffsetMs = *in.Body.OffsetMs
		}
		if in.Body.Volume != nil {
			cur.Volume = *in.Body.Volume
		}
		if in.Body.Muted != nil {
			if *in.Body.Muted {
				cur.Muted = 1
			} else {
				cur.Muted = 0
			}
		}
		if in.Body.Solo != nil {
			if *in.Body.Solo {
				cur.Solo = 1
			} else {
				cur.Solo = 0
			}
		}
		if in.Body.ColorHex != nil {
			cur.ColorHex = *in.Body.ColorHex
		}
		updated, err := s.deps.DB.WriteQ.UpdateAudioTrack(ctx, sqlc.UpdateAudioTrackParams{
			Name:     cur.Name,
			ActorID:  cur.ActorID,
			StartMs:  cur.StartMs,
			OffsetMs: cur.OffsetMs,
			Volume:   cur.Volume,
			Muted:    cur.Muted,
			Solo:     cur.Solo,
			ColorHex: cur.ColorHex,
			ID:       cur.ID,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &TrackOut{Body: toAudioTrackDTO(updated)}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-audio-track",
		Method:      http.MethodDelete,
		Path:        "/api/audio-tracks/{trackId}",
		Summary:     "Delete an audio track",
		Tags:        []string{"Audio"},
	}, func(ctx context.Context, in *struct{ TrackID string `path:"trackId"` }) (*struct{}, error) {
		if err := s.deps.DB.WriteQ.DeleteAudioTrack(ctx, in.TrackID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})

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

	// Binary chunk PUT, audio import, Range streaming, and binary .peaks
	s.router.Put("/api/sessions/{sessionId}/participants/{actorId}/chunks/{seqNo}", s.handlePutChunk)
	s.router.Post("/api/projects/{id}/audio/import", s.handleImportAudioTrack)
	s.router.Get("/api/projects/{id}/audio/stream", s.handleStreamAudioFile)
	s.router.Get("/api/projects/{id}/peaks", s.handleServePeaks)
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
	if floats, sr, rerr := audio.ReadWAVMonoFloat32(wavFull); rerr == nil && sr > 0 {
		durMs = int64(len(floats)) * 1000 / int64(sr)
		peaksRel = path.Join("peaks", trackID+".peaks")
		if peaksFull, perr := s.deps.ProjectFS.Resolve(proj.FolderName, peaksRel); perr == nil {
			if pb, err := audio.EncodePeaks(audio.ComputePeaksFloat32(floats, sr)); err == nil {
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
