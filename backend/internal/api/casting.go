package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/google/uuid"
)

func (s *Server) registerCastingRoutes() {
	s.registerCastingActorRoutes()
	s.registerCastingCharacterRoutes()
	s.registerCastingAnalysisRoutes()
	s.router.Get("/api/projects/{id}/characters/{charId}/voice-sample", s.handleCharacterVoiceSample)
}

func (s *Server) registerCastingActorRoutes() {
	type CreateActorIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Name            string `json:"name" minLength:"1"`
			VoiceType       string `json:"voice_type,omitempty"`
			Gender          string `json:"gender,omitempty"`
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
			Gender:          casting.NormalizeGender(in.Body.Gender),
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
			Gender          *string `json:"gender,omitempty"`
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
		if in.Body.Gender != nil {
			if g := casting.NormalizeGender(*in.Body.Gender); g != "" || *in.Body.Gender == "" {
				cur.Gender = g
			}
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
			Gender:          cur.Gender,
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
}

func encodeAliasesJSON(aliases []string) string {
	if len(aliases) == 0 {
		return "[]"
	}
	cleaned := make([]string, 0, len(aliases))
	seen := make(map[string]struct{}, len(aliases))
	for _, a := range aliases {
		trimmed := strings.TrimSpace(a)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, trimmed)
	}
	if len(cleaned) == 0 {
		return "[]"
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeAliasesJSON(raw string) []string {
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// mergeBatchAliases appends aliases that are not already present (case-insensitive).
func mergeBatchAliases(existing, more []string) []string {
	seen := make(map[string]struct{}, len(existing)+len(more))
	out := make([]string, 0, len(existing)+len(more))
	for _, list := range [][]string{existing, more} {
		for _, alias := range list {
			trimmed := strings.TrimSpace(alias)
			if trimmed == "" {
				continue
			}
			key := catalog.NormalizeCharNameKey(trimmed)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}
