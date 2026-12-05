package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/google/uuid"
)

func (s *Server) registerSubtitleStyleRoutes() {
	type CreateStyleIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Name     string                  `json:"name" minLength:"1"`
			Activate bool                    `json:"activate,omitempty"`
			Style    subtitles.SubtitleStyle `json:"style"`
		}
	}
	type StyleOut struct {
		Body SubtitleStyleRecordDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "create-subtitle-style",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/subtitle-styles",
		Summary:     "Save a custom subtitle style preset",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *CreateStyleIn) (*StyleOut, error) {
		raw, err := json.Marshal(in.Body.Style)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		styleID := "style-" + uuid.NewString()[:8]
		var created sqlc.SubtitleStyle
		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			isAct := int64(0)
			if in.Body.Activate {
				if err := q.DeactivateProjectSubtitleStyles(ctx, in.ProjectID); err != nil {
					return err
				}
				isAct = 1
			}
			var cerr error
			created, cerr = q.CreateSubtitleStyle(ctx, sqlc.CreateSubtitleStyleParams{
				ID:        styleID,
				ProjectID: in.ProjectID,
				Name:      in.Body.Name,
				IsActive:  isAct,
				IsBuiltin: 0,
				StyleJson: string(raw),
			})
			return cerr
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &StyleOut{Body: SubtitleStyleRecordDTO{
			ID:        created.ID,
			ProjectID: created.ProjectID,
			Name:      created.Name,
			IsActive:  created.IsActive == 1,
			IsBuiltin: false,
			Style:     in.Body.Style,
		}}, nil
	})

	type ActivateStyleIn struct {
		ProjectID string `path:"id"`
		StyleID   string `path:"styleId"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "activate-subtitle-style",
		Method:      http.MethodPut,
		Path:        "/api/projects/{id}/subtitle-styles/{styleId}/activate",
		Summary:     "Set active subtitle style for preview and render",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *ActivateStyleIn) (*struct{}, error) {
		err := s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			if err := q.DeactivateProjectSubtitleStyles(ctx, in.ProjectID); err != nil {
				return err
			}
			return q.ActivateSubtitleStyle(ctx, sqlc.ActivateSubtitleStyleParams{
				ID:        in.StyleID,
				ProjectID: in.ProjectID,
			})
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})

	type UpdateStyleIn struct {
		StyleID string `path:"styleId"`
		Body    struct {
			Name  string                  `json:"name"`
			Style subtitles.SubtitleStyle `json:"style"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "update-subtitle-style",
		Method:      http.MethodPatch,
		Path:        "/api/subtitle-styles/{styleId}",
		Summary:     "Update subtitle style settings",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *UpdateStyleIn) (*StyleOut, error) {
		raw, err := json.Marshal(in.Body.Style)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		updated, err := s.deps.DB.WriteQ.UpdateSubtitleStyleJSON(ctx, sqlc.UpdateSubtitleStyleJSONParams{
			Name:      in.Body.Name,
			StyleJson: string(raw),
			ID:        in.StyleID,
		})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("style not found")
			}
			return nil, humaInternal(err)
		}
		return &StyleOut{Body: SubtitleStyleRecordDTO{
			ID:        updated.ID,
			ProjectID: updated.ProjectID,
			Name:      updated.Name,
			IsActive:  updated.IsActive == 1,
			IsBuiltin: updated.IsBuiltin == 1,
			Style:     in.Body.Style,
		}}, nil
	})

	type DeleteStyleIn struct {
		StyleID string `path:"styleId"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-subtitle-style",
		Method:      http.MethodDelete,
		Path:        "/api/subtitle-styles/{styleId}",
		Summary:     "Delete a custom subtitle style preset",
		Tags:        []string{"Subtitles"},
	}, func(ctx context.Context, in *DeleteStyleIn) (*struct{}, error) {
		st, err := s.deps.DB.ReadQ.GetSubtitleStyle(ctx, in.StyleID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("style not found")
			}
			return nil, humaInternal(err)
		}
		if st.IsBuiltin == 1 {
			return nil, humaBadRequest(errors.New("cannot delete builtin subtitle style"))
		}
		if err := s.deps.DB.WriteQ.DeleteSubtitleStyle(ctx, in.StyleID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})
}
