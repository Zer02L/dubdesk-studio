package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/google/uuid"
)

func (s *Server) registerCastingCharacterRoutes() {
	type CreateCharIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Name      string   `json:"name" minLength:"1"`
			Role      string   `json:"role,omitempty"`
			Gender    string   `json:"gender,omitempty"`
			ActorID   string   `json:"actor_id,omitempty"`
			ColorHex  string   `json:"color_hex,omitempty"`
			Note      string   `json:"note,omitempty"`
			AvatarURL string   `json:"avatar_url,omitempty"`
			Aliases   []string `json:"aliases,omitempty"`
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
		aliasesJSON := encodeAliasesJSON(in.Body.Aliases)
		row, err := s.deps.DB.WriteQ.CreateCharacter(ctx, sqlc.CreateCharacterParams{
			ID:          "char-" + uuid.NewString()[:8],
			ProjectID:   in.ProjectID,
			Name:        in.Body.Name,
			Role:        role,
			Gender:      casting.NormalizeGender(in.Body.Gender),
			ActorID:     sql.NullString{String: in.Body.ActorID, Valid: in.Body.ActorID != ""},
			ColorHex:    color,
			Note:        in.Body.Note,
			AvatarUrl:   in.Body.AvatarURL,
			AliasesJson: aliasesJSON,
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		return &CharOut{Body: toCharacterDTO(row)}, nil
	})

	type BatchCharItem struct {
		Name      string   `json:"name" minLength:"1"`
		Role      string   `json:"role,omitempty"`
		Gender    string   `json:"gender,omitempty"`
		ActorID   string   `json:"actor_id,omitempty"`
		ColorHex  string   `json:"color_hex,omitempty"`
		Note      string   `json:"note,omitempty"`
		AvatarURL string   `json:"avatar_url,omitempty"`
		Aliases   []string `json:"aliases,omitempty"`
	}
	type BatchCreateCharsIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Characters []BatchCharItem `json:"characters"`
			Replace    bool            `json:"replace,omitempty"`
		}
	}
	type BatchCreateCharsOut struct {
		Body struct {
			Characters []CharacterDTO `json:"characters"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "batch-create-characters",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/characters/batch",
		Summary:     "Import multiple characters while deduplicating existing names/aliases",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *BatchCreateCharsIn) (*BatchCreateCharsOut, error) {
		if _, err := s.deps.DB.ReadQ.GetProject(ctx, in.ProjectID); err != nil {
			return nil, humaNotFound("project not found")
		}
		existing, err := s.deps.DB.ReadQ.ListCharactersByProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		known := newCharNameMatcher(len(existing))
		paletteIdx := len(existing)
		if in.Body.Replace {
			paletteIdx = 0
		} else {
			for i := range existing {
				ch := &existing[i]
				known.register(ch, decodeAliasesJSON(ch.AliasesJson))
			}
		}

		// Collapse duplicates before insert: one character per normalized
		// name/alias, keeping the variant with an avatar and merging aliases.
		ordered := make([]BatchCharItem, 0, len(in.Body.Characters))
		indexByKey := make(map[string]int, len(in.Body.Characters)*6)
		keysOf := func(c BatchCharItem) []string {
			raws := make([]string, 0, 1+len(c.Aliases))
			raws = append(raws, c.Name)
			raws = append(raws, c.Aliases...)
			keys := make([]string, 0, len(raws)*4)
			for _, raw := range raws {
				if nk := catalog.NormalizeCharNameKey(raw); nk != "" {
					keys = append(keys, nk)
				}
				if tk := sortedCharTokenKey(raw); tk != "" {
					keys = append(keys, tk)
				}
				fields := strings.Fields(catalog.NormalizeTitle(raw))
				if len(fields) == 1 {
					if pk := catalog.PhoneticCharKey(raw); len(pk) >= 4 {
						keys = append(keys, "p:"+pk)
					}
				}
				if ptk := sortedPhoneticTokenKey(raw); ptk != "" {
					keys = append(keys, "pt:"+ptk)
				}
			}
			return keys
		}
		for _, item := range in.Body.Characters {
			if strings.TrimSpace(item.Name) == "" {
				continue
			}
			target := -1
			for _, k := range keysOf(item) {
				if k == "" {
					continue
				}
				if idx, ok := indexByKey[k]; ok {
					target = idx
					break
				}
			}
			if target < 0 {
				target = len(ordered)
				ordered = append(ordered, item)
			} else {
				prev := &ordered[target]
				if prev.AvatarURL == "" {
					prev.AvatarURL = item.AvatarURL
				}
				if prev.Role != "Main" && item.Role == "Main" {
					prev.Role = item.Role
				}
				if prev.Gender == "" {
					prev.Gender = item.Gender
				}
				if prev.Note == "" {
					prev.Note = item.Note
				}
				mergedAliases := item.Aliases
				if !strings.EqualFold(strings.TrimSpace(item.Name), strings.TrimSpace(prev.Name)) {
					mergedAliases = append([]string{item.Name}, mergedAliases...)
				}
				prev.Aliases = mergeBatchAliases(prev.Aliases, mergedAliases)
			}
			for _, k := range keysOf(ordered[target]) {
				if k != "" {
					indexByKey[k] = target
				}
			}
		}
		// Characters with avatars lead the import so named, illustrated cast
		// wins the palette slots and the top of the role list.
		sort.SliceStable(ordered, func(i, j int) bool {
			return ordered[i].AvatarURL != "" && ordered[j].AvatarURL == ""
		})

		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			if in.Body.Replace {
				if err := q.DeleteCharactersByProject(ctx, in.ProjectID); err != nil {
					return err
				}
			}
			for _, item := range ordered {
				name := strings.TrimSpace(item.Name)
				if name == "" {
					continue
				}
				hit := known.findExactOrPhonetic(name, item.Aliases...)
				if hit != nil {
					// Re-importing a character with a better candidate upgrades
					// the avatar instead of creating a near-duplicate entry.
					if hit.AvatarUrl == "" && item.AvatarURL != "" {
						aliases := mergeBatchAliases(decodeAliasesJSON(hit.AliasesJson), item.Aliases)
						if _, uerr := q.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
							Name: hit.Name, Role: hit.Role, Gender: hit.Gender, ActorID: hit.ActorID,
							ColorHex: hit.ColorHex, Muted: hit.Muted, Solo: hit.Solo, Note: hit.Note,
							AvatarUrl: item.AvatarURL, AliasesJson: encodeAliasesJSON(aliases), ID: hit.ID,
						}); uerr != nil {
							return uerr
						}
						hit.AvatarUrl = item.AvatarURL
					}
					continue
				}
				role := item.Role
				if role == "" {
					role = "Supporting"
				}
				color := item.ColorHex
				if color == "" {
					color = studioPalette[paletteIdx%len(studioPalette)]
				}
				gender := casting.NormalizeGender(item.Gender)
				if gender == "" {
					gender = casting.InferCharacterGender(casting.Character{
						Name:    name,
						Note:    item.Note,
						Aliases: item.Aliases,
					}, nil)
				}
				paletteIdx++
				created, err := q.CreateCharacter(ctx, sqlc.CreateCharacterParams{
					ID:          "char-" + uuid.NewString()[:8],
					ProjectID:   in.ProjectID,
					Name:        name,
					Role:        role,
					Gender:      gender,
					ActorID:     sql.NullString{String: item.ActorID, Valid: item.ActorID != ""},
					ColorHex:    color,
					Note:        item.Note,
					AvatarUrl:   item.AvatarURL,
					AliasesJson: encodeAliasesJSON(item.Aliases),
				})
				if err != nil {
					return err
				}
				known.register(&created, item.Aliases)
			}
			return nil
		})
		if err != nil {
			return nil, humaInternal(err)
		}
		updated, err := s.deps.DB.ReadQ.ListCharactersByProject(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out BatchCreateCharsOut
		out.Body.Characters = make([]CharacterDTO, 0, len(updated))
		for _, ch := range updated {
			out.Body.Characters = append(out.Body.Characters, toCharacterDTO(ch))
		}
		return &out, nil
	})

	type UpdateCharIn struct {
		CharID string `path:"charId"`
		Body   struct {
			Name      *string   `json:"name,omitempty"`
			Role      *string   `json:"role,omitempty"`
			Gender    *string   `json:"gender,omitempty"`
			ActorID   *string   `json:"actor_id,omitempty"`
			ColorHex  *string   `json:"color_hex,omitempty"`
			Muted     *bool     `json:"muted,omitempty"`
			Solo      *bool     `json:"solo,omitempty"`
			Note      *string   `json:"note,omitempty"`
			AvatarURL *string   `json:"avatar_url,omitempty"`
			Aliases   *[]string `json:"aliases,omitempty"`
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
		if in.Body.Gender != nil {
			if g := casting.NormalizeGender(*in.Body.Gender); g != "" || *in.Body.Gender == "" {
				cur.Gender = g
			}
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
		if in.Body.AvatarURL != nil {
			cur.AvatarUrl = *in.Body.AvatarURL
		}
		if in.Body.Aliases != nil {
			cur.AliasesJson = encodeAliasesJSON(*in.Body.Aliases)
		}
		updated, err := s.deps.DB.WriteQ.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
			Name:        cur.Name,
			Role:        cur.Role,
			Gender:      cur.Gender,
			ActorID:     cur.ActorID,
			ColorHex:    cur.ColorHex,
			Muted:       cur.Muted,
			Solo:        cur.Solo,
			Note:        cur.Note,
			AvatarUrl:   cur.AvatarUrl,
			AliasesJson: cur.AliasesJson,
			ID:          cur.ID,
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
}
