package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/go-chi/chi/v5"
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
		return &CueOut{Body: toCueDTO(updated, []CueTakeDTO{})}, nil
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

	// Raw multipart/body upload for subtitle import (ASS/SRT/VTT/MicroDVD/CSV + encoding detection)
	s.router.Post("/api/projects/{id}/subtitles/import", s.handleSubtitleImport)
	// Raw downloadable export (ass/srt/vtt/csv)
	s.router.Get("/api/projects/{id}/subtitles/export", s.handleSubtitleExport)
}

func (s *Server) handleSubtitleImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID := chi.URLParam(r, "id")
	proj, err := s.deps.DB.ReadQ.GetProject(ctx, projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}

	encodingHint := r.URL.Query().Get("encoding")
	if encodingHint == "" {
		encodingHint = "auto"
	}
	mode := r.URL.Query().Get("mode") // "replace" (default) | "secondary"

	var raw []byte
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if eh := r.FormValue("encoding"); eh != "" {
			encodingHint = eh
		}
		if m := r.FormValue("mode"); m != "" {
			mode = m
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "missing multipart 'file'", http.StatusBadRequest)
			return
		}
		defer func() { _ = file.Close() }()
		raw, err = io.ReadAll(io.LimitReader(file, 16<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		raw, err = io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	parsed, err := subtitles.Parse(raw, encodingHint)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := s.importParsedSubtitles(ctx, proj, parsed, raw, mode == "secondary"); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	snap, err := s.loadProjectSnapshot(ctx, projectID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"format":   parsed.Format,
		"encoding": parsed.Encoding,
		"count":    len(parsed.Cues),
		"snapshot": snap,
	})
}

func (s *Server) importParsedSubtitles(ctx context.Context, proj sqlc.Project, parsed subtitles.ParseResult, rawBytes []byte, asSecondary bool) error {
	// Save raw working subtitle copy into subtitles/working.ass or source_ru.ass on disk.
	subRel := "subtitles/working." + parsed.Format
	if parsed.Format == "unknown" {
		subRel = "subtitles/working.txt"
	}
	if fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, subRel); err == nil {
		_ = store.AtomicWriteFile(fullPath, rawBytes, 0o644)
	}

	if asSecondary {
		existingCues, err := s.deps.DB.ReadQ.ListCuesByProject(ctx, proj.ID)
		if err != nil {
			return err
		}
		return s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
			for _, existing := range existingCues {
				mid := (existing.StartMs + existing.EndMs) / 2
				bestText := ""
				bestDiff := int64(2200)
				for _, sec := range parsed.Cues {
					sMid := (sec.StartMs + sec.EndMs) / 2
					diff := sMid - mid
					if diff < 0 {
						diff = -diff
					}
					if diff < bestDiff {
						bestDiff = diff
						bestText = sec.Text
					}
				}
				if bestText != "" {
					if _, err := q.UpdateCue(ctx, sqlc.UpdateCueParams{
						CharacterID:   existing.CharacterID,
						StartMs:       existing.StartMs,
						EndMs:         existing.EndMs,
						Text:          existing.Text,
						SecondaryText: bestText,
						Status:        existing.Status,
						ActiveTakeID:  existing.ActiveTakeID,
						ReviewNote:    existing.ReviewNote,
						SortOrder:     existing.SortOrder,
						ID:            existing.ID,
					}); err != nil {
						return err
					}
				}
			}
			return nil
		})
	}

	existingChars, err := s.deps.DB.ReadQ.ListCharactersByProject(ctx, proj.ID)
	if err != nil {
		return err
	}

	return s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
		if err := q.DeleteCuesByProject(ctx, proj.ID); err != nil {
			return err
		}
		charByLowerName := make(map[string]sqlc.Character, len(existingChars))
		var mainPool []sqlc.Character
		for _, ch := range existingChars {
			charByLowerName[strings.ToLower(strings.TrimSpace(ch.Name))] = ch
			mainPool = append(mainPool, ch)
		}

		if len(mainPool) == 0 {
			for idx, defName := range []string{"Главный герой", "Собеседник 1", "Собеседник 2"} {
				role := "Main"
				if idx == 2 {
					role = "Supporting"
				}
				ch, err := q.CreateCharacter(ctx, sqlc.CreateCharacterParams{
					ID:        "char-" + uuid.NewString()[:8],
					ProjectID: proj.ID,
					Name:      defName,
					Role:      role,
					ColorHex:  studioPalette[idx%len(studioPalette)],
				})
				if err != nil {
					return err
				}
				charByLowerName[strings.ToLower(ch.Name)] = ch
				mainPool = append(mainPool, ch)
			}
		}

		autoIdx := 0
		maxEndMs := proj.DurationMs
		for i, c := range parsed.Cues {
			var charID string
			if c.Speaker != "" {
				key := strings.ToLower(strings.TrimSpace(c.Speaker))
				ch, ok := charByLowerName[key]
				if !ok {
					role := "Supporting"
					if len(charByLowerName) < 4 {
						role = "Main"
					}
					ch, err = q.CreateCharacter(ctx, sqlc.CreateCharacterParams{
						ID:        "char-" + uuid.NewString()[:8],
						ProjectID: proj.ID,
						Name:      c.Speaker,
						Role:      role,
						ColorHex:  studioPalette[len(charByLowerName)%len(studioPalette)],
					})
					if err != nil {
						return err
					}
					charByLowerName[key] = ch
				}
				charID = ch.ID
			} else {
				if i > 0 {
					prev := parsed.Cues[i-1]
					gap := c.StartMs - prev.EndMs
					if strings.HasPrefix(c.Text, "-") || strings.HasPrefix(c.Text, "—") || gap > 1200 || (i%2 == 0 && gap > 350) {
						autoIdx = (autoIdx + 1) % min(len(mainPool), 6)
					}
				}
				charID = mainPool[autoIdx].ID
			}

			endMs := max(c.StartMs+400, c.EndMs)
			if endMs > maxEndMs {
				maxEndMs = endMs
			}
			if _, err := q.CreateCue(ctx, sqlc.CreateCueParams{
				ID:            "cue-" + uuid.NewString()[:8],
				ProjectID:     proj.ID,
				CharacterID:   sql.NullString{String: charID, Valid: charID != ""},
				StartMs:       c.StartMs,
				EndMs:         endMs,
				Text:          c.Text,
				SecondaryText: c.SecondaryText,
				Status:        "pending",
				SortOrder:     int64(i),
			}); err != nil {
				return err
			}
		}

		if maxEndMs > proj.DurationMs {
			_, _ = q.UpdateProject(ctx, sqlc.UpdateProjectParams{
				TitleRu:    proj.TitleRu,
				TitleEn:    proj.TitleEn,
				FpsNum:     proj.FpsNum,
				FpsDen:     proj.FpsDen,
				DurationMs: maxEndMs + 5000,
				UpdatedAt:  proj.UpdatedAt,
				ID:         proj.ID,
			})
		}
		return nil
	})
}

func (s *Server) handleSubtitleExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID := chi.URLParam(r, "id")
	snap, err := s.loadProjectSnapshot(ctx, projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}

	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" {
		format = "ass"
	}
	includeSpeaker := r.URL.Query().Get("includeSpeaker") != "false"

	charNames := make(map[string]string, len(snap.Characters))
	charActor := make(map[string]string, len(snap.Characters))
	for _, c := range snap.Characters {
		charNames[c.ID] = c.Name
		charActor[c.ID] = c.ActorID
	}
	actorNames := make(map[string]string, len(snap.Actors))
	for _, a := range snap.Actors {
		actorNames[a.ID] = a.Name
	}

	cues := make([]subtitles.Cue, len(snap.Cues))
	for i, c := range snap.Cues {
		cues[i] = subtitles.Cue{
			StartMs:       c.StartMs,
			EndMs:         c.EndMs,
			Text:          c.Text,
			SecondaryText: c.SecondaryText,
			Speaker:       charNames[c.CharacterID],
			ActorName:     actorNames[charActor[c.CharacterID]],
			Status:        c.Status,
			ReviewNote:    c.ReviewNote,
		}
	}

	style := subtitles.BuiltinPresets()[0].Style
	for _, st := range snap.SubtitleStyles {
		if st.IsActive {
			style = st.Style
			break
		}
	}

	baseSlug := snap.Project.Slug
	if baseSlug == "" {
		baseSlug = "subtitles"
	}

	switch format {
	case "srt":
		w.Header().Set("Content-Type", "application/x-subrip; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(baseSlug)+`.srt"`)
		_, _ = w.Write([]byte(subtitles.ExportSRT(cues, includeSpeaker)))
	case "vtt":
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(baseSlug)+`.vtt"`)
		_, _ = w.Write([]byte(subtitles.ExportVTT(cues, includeSpeaker)))
	case "csv":
		csvBytes, err := subtitles.ExportCSV(cues)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(baseSlug)+`_script.csv"`)
		_, _ = w.Write(csvBytes)
	default:
		title := snap.Project.TitleRu
		if title == "" {
			title = snap.Project.TitleEn
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(baseSlug)+`.ass"`)
		_, _ = w.Write([]byte(subtitles.ExportASS(title, cues, style)))
	}
}
