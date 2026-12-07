package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
)

func (s *Server) registerCastingAnalysisRoutes() {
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
			rows, err := q.ListCharactersByProject(ctx, in.ProjectID)
			if err != nil {
				return err
			}
			curByID := make(map[string]sqlc.Character, len(rows))
			for _, r := range rows {
				curByID[r.ID] = r
			}
			for _, ch := range balanced {
				cur, ok := curByID[ch.ID]
				if !ok {
					return sql.ErrNoRows
				}
				if _, err := q.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
					Name:        cur.Name,
					Role:        cur.Role,
					Gender:      cur.Gender,
					ActorID:     sql.NullString{String: ch.ActorID, Valid: ch.ActorID != ""},
					ColorHex:    cur.ColorHex,
					Muted:       cur.Muted,
					Solo:        cur.Solo,
					Note:        cur.Note,
					AvatarUrl:   cur.AvatarUrl,
					AliasesJson: cur.AliasesJson,
					ID:          cur.ID,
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

	type ClassifyGendersIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			ForceRedetect bool `json:"force_redetect,omitempty"`
		}
	}
	type ClassifyGendersOut struct {
		Body struct {
			Characters   []CharacterDTO `json:"characters"`
			MaleCount    int            `json:"male_count"`
			FemaleCount  int            `json:"female_count"`
			NeutralCount int            `json:"neutral_count"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "classify-casting-genders",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/casting/classify-genders",
		Summary:     "Auto-classify character voice genders from names, aliases, notes, and dialogue cues",
		Tags:        []string{"Casting"},
	}, func(ctx context.Context, in *ClassifyGendersIn) (*ClassifyGendersOut, error) {
		_, chars, cues, err := s.loadCastingInputs(ctx, in.ProjectID)
		if err != nil {
			return nil, humaInternal(err)
		}
		res := casting.AutoClassifyCharactersGender(chars, cues, in.Body.ForceRedetect)

		err = s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			rows, err := q.ListCharactersByProject(ctx, in.ProjectID)
			if err != nil {
				return err
			}
			curByID := make(map[string]sqlc.Character, len(rows))
			for _, r := range rows {
				curByID[r.ID] = r
			}
			for _, ch := range res.Characters {
				cur, ok := curByID[ch.ID]
				if !ok {
					return sql.ErrNoRows
				}
				if cur.Gender == ch.Gender {
					continue
				}
				if _, err := q.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
					Name:        cur.Name,
					Role:        cur.Role,
					Gender:      ch.Gender,
					ActorID:     cur.ActorID,
					ColorHex:    cur.ColorHex,
					Muted:       cur.Muted,
					Solo:        cur.Solo,
					Note:        cur.Note,
					AvatarUrl:   cur.AvatarUrl,
					AliasesJson: cur.AliasesJson,
					ID:          cur.ID,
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
		var out ClassifyGendersOut
		out.Body.Characters = make([]CharacterDTO, 0, len(updatedRows))
		for _, r := range updatedRows {
			out.Body.Characters = append(out.Body.Characters, toCharacterDTO(r))
		}
		out.Body.MaleCount = res.MaleCount
		out.Body.FemaleCount = res.FemaleCount
		out.Body.NeutralCount = res.NeutralCount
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
		actors[i] = casting.Actor{
			ID:        a.ID,
			Name:      a.Name,
			VoiceType: a.VoiceType,
			Gender:    a.Gender,
			ColorHex:  a.ColorHex,
		}
	}
	chars := make([]casting.Character, len(charRows))
	for i, c := range charRows {
		chars[i] = casting.Character{
			ID:       c.ID,
			Name:     c.Name,
			Role:     c.Role,
			Gender:   c.Gender,
			ActorID:  c.ActorID.String,
			ColorHex: c.ColorHex,
			Muted:    c.Muted == 1,
			Solo:     c.Solo == 1,
			Note:     c.Note,
			Aliases:  decodeAliasesJSON(c.AliasesJson),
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
