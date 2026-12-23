package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/audio"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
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
	}, func(ctx context.Context, in *struct {
		TrackID string `path:"trackId"`
	}) (*struct{}, error) {
		if err := s.deps.DB.WriteQ.DeleteAudioTrack(ctx, in.TrackID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})

	s.registerAudioImportRoutes()

	// Binary chunk PUT, audio import, Range streaming, and binary .peaks
	s.router.Put("/api/sessions/{sessionId}/participants/{actorId}/chunks/{seqNo}", s.handlePutChunk)
	s.router.Post("/api/projects/{id}/audio/import", s.handleImportAudioTrack)
	s.router.Get("/api/projects/{id}/audio/stream", s.handleStreamAudioFile)
	s.router.Get("/api/projects/{id}/peaks", s.handleServePeaks)
}
