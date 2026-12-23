package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/google/uuid"
)

var studioPalette = []string{
	"#3B82F6", "#14B8A6", "#F59E0B", "#EC4899",
	"#8B5CF6", "#10B981", "#F97316", "#06B6D4",
}

func (s *Server) registerSubtitleRoutes() {
	type CreateCueIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			CharacterID   string `json:"character_id,omitempty"`
			StartMs       int64  `json:"start_ms"`
			EndMs         int64  `json:"end_ms"`
			Text          string `json:"text" minLength:"1"`
			SecondaryText string `json:"secondary_text,omitempty"`
			Status        string `json:"status,omitempty"`
			ReviewNote    string `json:"review_note,omitempty"`
		}
	}
	type CueOut struct {
		Body CueDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "create-cue",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/cues",
		Summary:     "Add a cue line to a project",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *CreateCueIn) (*CueOut, error) {
		status := in.Body.Status
		if status == "" {
			status = "pending"
		}
		row, err := s.deps.DB.WriteQ.CreateCue(ctx, sqlc.CreateCueParams{
			ID:            "cue-" + uuid.NewString()[:8],
			ProjectID:     in.ProjectID,
			CharacterID:   sql.NullString{String: in.Body.CharacterID, Valid: in.Body.CharacterID != ""},
			StartMs:       in.Body.StartMs,
			EndMs:         max(in.Body.StartMs+100, in.Body.EndMs),
			Text:          in.Body.Text,
			SecondaryText: in.Body.SecondaryText,
			Status:        status,
			ReviewNote:    in.Body.ReviewNote,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &CueOut{Body: toCueDTO(row, []CueTakeDTO{})}, nil
	})

	type UpdateCueIn struct {
		CueID string `path:"cueId"`
		Body  struct {
			CharacterID   *string `json:"character_id,omitempty"`
			StartMs       *int64  `json:"start_ms,omitempty"`
			EndMs         *int64  `json:"end_ms,omitempty"`
			Text          *string `json:"text,omitempty"`
			SecondaryText *string `json:"secondary_text,omitempty"`
			Status        *string `json:"status,omitempty"`
			ActiveTakeID  *string `json:"active_take_id,omitempty"`
			ReviewNote    *string `json:"review_note,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "update-cue",
		Method:      http.MethodPatch,
		Path:        "/api/cues/{cueId}",
		Summary:     "Edit cue timing, text, character, status, or active take",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *UpdateCueIn) (*CueOut, error) {
		cur, err := s.deps.DB.ReadQ.GetCue(ctx, in.CueID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("cue not found")
			}
			return nil, humaInternal(err)
		}
		if in.Body.CharacterID != nil {
			cur.CharacterID = sql.NullString{String: *in.Body.CharacterID, Valid: *in.Body.CharacterID != ""}
		}
		if in.Body.StartMs != nil {
			cur.StartMs = *in.Body.StartMs
		}
		if in.Body.EndMs != nil {
			cur.EndMs = *in.Body.EndMs
		}
		if in.Body.Text != nil {
			cur.Text = *in.Body.Text
		}
		if in.Body.SecondaryText != nil {
			cur.SecondaryText = *in.Body.SecondaryText
		}
		if in.Body.Status != nil {
			cur.Status = *in.Body.Status
		}
		if in.Body.ActiveTakeID != nil {
			cur.ActiveTakeID = *in.Body.ActiveTakeID
		}
		if in.Body.ReviewNote != nil {
			cur.ReviewNote = *in.Body.ReviewNote
		}
		updated, err := s.deps.DB.WriteQ.UpdateCue(ctx, sqlc.UpdateCueParams{
			CharacterID:   cur.CharacterID,
			StartMs:       cur.StartMs,
			EndMs:         max(cur.StartMs+100, cur.EndMs),
			Text:          cur.Text,
			SecondaryText: cur.SecondaryText,
			Status:        cur.Status,
			ActiveTakeID:  cur.ActiveTakeID,
			ReviewNote:    cur.ReviewNote,
			SortOrder:     cur.SortOrder,
			ID:            cur.ID,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		takeRows, _ := s.deps.DB.ReadQ.ListTakesByCue(ctx, updated.ID)
		takes := make([]CueTakeDTO, 0, len(takeRows))
		for _, tk := range takeRows {
			takes = append(takes, toCueTakeDTO(tk))
		}
		return &CueOut{Body: toCueDTO(updated, takes)}, nil
	})

	type DeleteCueIn struct {
		CueID string `path:"cueId"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-cue",
		Method:      http.MethodDelete,
		Path:        "/api/cues/{cueId}",
		Summary:     "Delete a cue line",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *DeleteCueIn) (*struct{}, error) {
		if err := s.deps.DB.WriteQ.DeleteCue(ctx, in.CueID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})

	s.registerSubtitleStyleRoutes()

	type ShiftCuesIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			DeltaMs int64 `json:"delta_ms"`
		}
	}
	type SnapshotOut struct {
		Body ProjectSnapshotDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "shift-cues",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/cues/shift",
		Summary:     "Shift all project cue timings by delta_ms (clamped >= 0)",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *ShiftCuesIn) (*SnapshotOut, error) {
		if _, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("project not found")
			}
			return nil, humaInternal(err)
		}
		if err := s.deps.DB.WriteQ.ShiftCuesByProject(ctx, sqlc.ShiftCuesByProjectParams{
			DeltaMs:   in.Body.DeltaMs,
			ProjectID: in.ProjectID,
		}); err != nil {
			return nil, humaInternal(err)
		}
		if proj, perr := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID); perr == nil {
			s.clearVoiceSampleCache(proj.FolderName)
		}
		snap, err := s.loadProjectSnapshot(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &SnapshotOut{Body: *snap}, nil
	})

	type SwapLanguagesIn struct {
		ProjectID string `path:"id"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "swap-cue-languages",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/cues/swap-languages",
		Summary:     "Swap primary text and secondary_text across project cues",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *SwapLanguagesIn) (*SnapshotOut, error) {
		if _, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("project not found")
			}
			return nil, humaInternal(err)
		}
		if err := s.deps.DB.WriteQ.SwapCueLanguagesByProject(ctx, in.ProjectID); err != nil {
			return nil, humaInternal(err)
		}
		snap, err := s.loadProjectSnapshot(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &SnapshotOut{Body: *snap}, nil
	})

	s.registerCueTakeRoutes()

	// Raw multipart/body upload for subtitle import (ASS/SRT/VTT/MicroDVD/CSV + encoding detection)
	s.router.Post("/api/projects/{id}/subtitles/import", s.handleSubtitleImport)
	// Raw downloadable export (ass/srt/vtt/csv)
	s.router.Get("/api/projects/{id}/subtitles/export", s.handleSubtitleExport)
	// Raw multipart upload for per-cue voice take
	s.router.Post("/api/cues/{cueId}/takes", s.handleUploadCueTake)
}
