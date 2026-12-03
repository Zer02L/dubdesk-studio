package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/google/uuid"
)

func (s *Server) registerCastingRoutes() {
	type CreateActorIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Name            string `json:"name" minLength:"1"`
			VoiceType       string `json:"voice_type,omitempty"`
			ColorHex        string `json:"color_hex,omitempty"`
			DeviceLatencyMs int64  `json:"device_latency_ms,omitempty"`
			DiscordUserID   string `json:"discord_user_id,omitempty"`
		}
	}
	type ActorOut struct {
		Body ActorDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "create-actor",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/actors",
		Summary:     "Create a voice actor in a project",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *CreateActorIn) (*ActorOut, error) {
		color := in.Body.ColorHex
		if color == "" {
			color = "#3B82F6"
		}
		row, err := s.deps.DB.WriteQ.CreateActor(ctx, sqlc.CreateActorParams{
			ID:              "actor-" + uuid.NewString()[:8],
			ProjectID:       in.ProjectID,
			Name:            in.Body.Name,
			VoiceType:       in.Body.VoiceType,
			ColorHex:        color,
			DeviceLatencyMs: in.Body.DeviceLatencyMs,
			DiscordUserID:   in.Body.DiscordUserID,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &ActorOut{Body: toActorDTO(row)}, nil
	})

	type UpdateActorIn struct {
		ActorID string `path:"actorId"`
		Body    struct {
			Name            *string `json:"name,omitempty"`
			VoiceType       *string `json:"voice_type,omitempty"`
			ColorHex        *string `json:"color_hex,omitempty"`
			DeviceLatencyMs *int64  `json:"device_latency_ms,omitempty"`
			DiscordUserID   *string `json:"discord_user_id,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "update-actor",
		Method:      http.MethodPatch,
		Path:        "/api/actors/{actorId}",
		Summary:     "Update actor metadata or calibrated device latency",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *UpdateActorIn) (*ActorOut, error) {
		cur, err := s.deps.DB.ReadQ.GetActor(ctx, in.ActorID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("actor not found")
			}
			return nil, humaInternal(err)
		}
		if in.Body.Name != nil {
			cur.Name = *in.Body.Name
		}
		if in.Body.VoiceType != nil {
			cur.VoiceType = *in.Body.VoiceType
		}
		if in.Body.ColorHex != nil {
			cur.ColorHex = *in.Body.ColorHex
		}
		if in.Body.DeviceLatencyMs != nil {
			cur.DeviceLatencyMs = *in.Body.DeviceLatencyMs
		}
		if in.Body.DiscordUserID != nil {
			cur.DiscordUserID = *in.Body.DiscordUserID
		}
		updated, err := s.deps.DB.WriteQ.UpdateActor(ctx, sqlc.UpdateActorParams{
			Name:            cur.Name,
			VoiceType:       cur.VoiceType,
			ColorHex:        cur.ColorHex,
			DeviceLatencyMs: cur.DeviceLatencyMs,
			DiscordUserID:   cur.DiscordUserID,
			ID:              cur.ID,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &ActorOut{Body: toActorDTO(updated)}, nil
	})

	type DeleteActorIn struct {
		ActorID string `path:"actorId"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-actor",
		Method:      http.MethodDelete,
		Path:        "/api/actors/{actorId}",
		Summary:     "Delete a voice actor",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *DeleteActorIn) (*struct{}, error) {
		if err := s.deps.DB.WriteQ.DeleteActor(ctx, in.ActorID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})

	type CreateCharIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Name     string `json:"name" minLength:"1"`
			Role     string `json:"role,omitempty"`
			ActorID  string `json:"actor_id,omitempty"`
			ColorHex string `json:"color_hex,omitempty"`
			Note     string `json:"note,omitempty"`
		}
	}
	type CharOut struct {
		Body CharacterDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "create-character",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/characters",
		Summary:     "Create a character in a project",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *CreateCharIn) (*CharOut, error) {
		role := in.Body.Role
		if role == "" {
			role = "Main"
		}
		color := in.Body.ColorHex
		if color == "" {
			color = "#3B82F6"
		}
		row, err := s.deps.DB.WriteQ.CreateCharacter(ctx, sqlc.CreateCharacterParams{
			ID:        "char-" + uuid.NewString()[:8],
			ProjectID: in.ProjectID,
			Name:      in.Body.Name,
			Role:      role,
			ActorID:   sql.NullString{String: in.Body.ActorID, Valid: in.Body.ActorID != ""},
			ColorHex:  color,
			Note:      in.Body.Note,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &CharOut{Body: toCharacterDTO(row)}, nil
	})

	type UpdateCharIn struct {
		CharID string `path:"charId"`
		Body   struct {
			Name     *string `json:"name,omitempty"`
			Role     *string `json:"role,omitempty"`
			ActorID  *string `json:"actor_id,omitempty"`
			ColorHex *string `json:"color_hex,omitempty"`
			Muted    *bool   `json:"muted,omitempty"`
			Solo     *bool   `json:"solo,omitempty"`
			Note     *string `json:"note,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "update-character",
		Method:      http.MethodPatch,
		Path:        "/api/characters/{charId}",
		Summary:     "Update character assignment, mute/solo, or note",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *UpdateCharIn) (*CharOut, error) {
		cur, err := s.deps.DB.ReadQ.GetCharacter(ctx, in.CharID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, humaNotFound("character not found")
			}
			return nil, humaInternal(err)
		}
		if in.Body.Name != nil {
			cur.Name = *in.Body.Name
		}
		if in.Body.Role != nil {
			cur.Role = *in.Body.Role
		}
		if in.Body.ActorID != nil {
			cur.ActorID = sql.NullString{String: *in.Body.ActorID, Valid: *in.Body.ActorID != ""}
		}
		if in.Body.ColorHex != nil {
			cur.ColorHex = *in.Body.ColorHex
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
		if in.Body.Note != nil {
			cur.Note = *in.Body.Note
		}
		updated, err := s.deps.DB.WriteQ.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
			Name:     cur.Name,
			Role:     cur.Role,
			ActorID:  cur.ActorID,
			ColorHex: cur.ColorHex,
			Muted:    cur.Muted,
			Solo:     cur.Solo,
			Note:     cur.Note,
			ID:       cur.ID,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &CharOut{Body: toCharacterDTO(updated)}, nil
	})

	type DeleteCharIn struct {
		CharID string `path:"charId"`
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "delete-character",
		Method:      http.MethodDelete,
		Path:        "/api/characters/{charId}",
		Summary:     "Delete a character",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *DeleteCharIn) (*struct{}, error) {
		if err := s.deps.DB.WriteQ.DeleteCharacter(ctx, in.CharID); err != nil {
			return nil, humaInternal(err)
		}
		return nil, nil
	})

	type ProjectIn struct {
		ProjectID string `path:"id"`
	}
	type WorkloadOut struct {
		Body casting.WorkloadReport
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-casting-workload",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/casting/workload",
		Summary:     "Compute actor workloads and <0.8s character-switching conflicts",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *ProjectIn) (*WorkloadOut, error) {
		report, err := s.computeProjectWorkload(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		return &WorkloadOut{Body: report}, nil
	})

	type AutoBalanceIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			ReassignAll bool `json:"reassign_all,omitempty"`
		}
	}
	type AutoBalanceOut struct {
		Body struct {
			Characters []CharacterDTO         `json:"characters"`
			Workload   casting.WorkloadReport `json:"workload"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "autobalance-casting",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/casting/autobalance",
		Summary:     "Auto-balance character assignments to minimize conflicts and equalize load",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *AutoBalanceIn) (*AutoBalanceOut, error) {
		actors, chars, cues, err := s.loadCastingInputs(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		balanced := casting.AutoBalance(cues, chars, actors, casting.ConflictMinGapMs, in.Body.ReassignAll)

		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			for _, ch := range balanced {
				cur, err := q.GetCharacter(ctx, ch.ID)
				if err != nil {
					return err
				}
				if _, err := q.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
					Name:     cur.Name,
					Role:     cur.Role,
					ActorID:  sql.NullString{String: ch.ActorID, Valid: ch.ActorID != ""},
					ColorHex: cur.ColorHex,
					Muted:    cur.Muted,
					Solo:     cur.Solo,
					Note:     cur.Note,
					ID:       cur.ID,
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, humaInternal(err)
		}

		updatedRows, err := s.deps.DB.ReadQ.ListCharactersByProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out AutoBalanceOut
		out.Body.Characters = make([]CharacterDTO, 0, len(updatedRows))
		for _, r := range updatedRows {
			out.Body.Characters = append(out.Body.Characters, toCharacterDTO(r))
		}
		out.Body.Workload = casting.ComputeWorkloads(cues, balanced, actors)
		return &out, nil
	})
}

func (s *Server) computeProjectWorkload(ctx context.Context, projectID string) (casting.WorkloadReport, error) {
	actors, chars, cues, err := s.loadCastingInputs(ctx, projectID)
	if err != nil {
		return casting.WorkloadReport{}, err
	}
	return casting.ComputeWorkloads(cues, chars, actors), nil
}

func (s *Server) loadCastingInputs(ctx context.Context, projectID string) ([]casting.Actor, []casting.Character, []casting.Cue, error) {
	actorRows, err := s.deps.DB.ReadQ.ListActorsByProject(ctx, projectID)
	if err != nil {
		return nil, nil, nil, err
	}
	charRows, err := s.deps.DB.ReadQ.ListCharactersByProject(ctx, projectID)
	if err != nil {
		return nil, nil, nil, err
	}
	cueRows, err := s.deps.DB.ReadQ.ListCuesByProject(ctx, projectID)
	if err != nil {
		return nil, nil, nil, err
	}
	takeRows, _ := s.deps.DB.ReadQ.ListTakesByProject(ctx, projectID)
	hasTake := make(map[string]bool, len(takeRows))
	for _, t := range takeRows {
		hasTake[t.CueID] = true
	}

	actors := make([]casting.Actor, len(actorRows))
	for i, a := range actorRows {
		actors[i] = casting.Actor{ID: a.ID, Name: a.Name, VoiceType: a.VoiceType, ColorHex: a.ColorHex}
	}
	chars := make([]casting.Character, len(charRows))
	for i, c := range charRows {
		chars[i] = casting.Character{
			ID:       c.ID,
			Name:     c.Name,
			Role:     c.Role,
			ActorID:  c.ActorID.String,
			ColorHex: c.ColorHex,
			Muted:    c.Muted == 1,
			Solo:     c.Solo == 1,
			Note:     c.Note,
		}
	}
	cues := make([]casting.Cue, len(cueRows))
	for i, q := range cueRows {
		cues[i] = casting.Cue{
			ID:          q.ID,
			CharacterID: q.CharacterID.String,
			StartMs:     q.StartMs,
			EndMs:       q.EndMs,
			Text:        q.Text,
			Status:      q.Status,
			HasTakes:    hasTake[q.ID],
		}
	}
	return actors, chars, cues, nil
}
