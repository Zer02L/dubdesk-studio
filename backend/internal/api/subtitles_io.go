package api

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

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
		r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
		// #nosec G120 -- request body size bounded by http.MaxBytesReader above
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
		return s.importSecondarySubtitles(ctx, proj.ID, parsed)
	}
	return s.importPrimarySubtitles(ctx, proj, parsed)
}

func (s *Server) importSecondarySubtitles(ctx context.Context, projectID string, parsed subtitles.ParseResult) error {
	existingCues, err := s.deps.DB.ReadQ.ListCuesByProject(ctx, projectID)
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

type charNameMatcher struct {
	byKey                map[string]*sqlc.Character
	firstNameCand        map[string]*sqlc.Character
	firstNameAmbiguous   map[string]bool
	uniqueTokenCand      map[string]*sqlc.Character
	uniqueTokenAmbiguous map[string]bool
}

func newCharNameMatcher(capacity int) *charNameMatcher {
	return &charNameMatcher{
		byKey:                make(map[string]*sqlc.Character, capacity*6),
		firstNameCand:        make(map[string]*sqlc.Character),
		firstNameAmbiguous:   make(map[string]bool),
		uniqueTokenCand:      make(map[string]*sqlc.Character),
		uniqueTokenAmbiguous: make(map[string]bool),
	}
}

func sortedCharTokenKey(raw string) string {
	fields := strings.Fields(catalog.NormalizeTitle(raw))
	if len(fields) < 2 {
		return ""
	}
	sort.Strings(fields)
	return strings.Join(fields, "|")
}

func (m *charNameMatcher) register(ch *sqlc.Character, aliases []string) {
	names := append([]string{ch.Name}, aliases...)
	for _, raw := range names {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		m.byKey[lower] = ch
		if norm := catalog.NormalizeCharNameKey(raw); norm != "" {
			m.byKey[norm] = ch
		}
		if tokKey := sortedCharTokenKey(raw); tokKey != "" {
			m.byKey[tokKey] = ch
		}
		fields := strings.Fields(lower)
		if len(fields) > 0 && len([]rune(fields[0])) >= 3 {
			tok := fields[0]
			if prev, ok := m.firstNameCand[tok]; ok && prev.ID != ch.ID {
				m.firstNameAmbiguous[tok] = true
			} else if !m.firstNameAmbiguous[tok] {
				m.firstNameCand[tok] = ch
			}
		}
		for _, tok := range strings.Fields(catalog.NormalizeTitle(raw)) {
			if len([]rune(tok)) < 3 {
				continue
			}
			if prev, ok := m.uniqueTokenCand[tok]; ok && prev.ID != ch.ID {
				m.uniqueTokenAmbiguous[tok] = true
			} else if !m.uniqueTokenAmbiguous[tok] {
				m.uniqueTokenCand[tok] = ch
			}
		}
	}
}

func (m *charNameMatcher) find(name string, aliases ...string) *sqlc.Character {
	candidates := append([]string{name}, aliases...)
	for _, raw := range candidates {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		if ch, ok := m.byKey[lower]; ok {
			return ch
		}
		if norm := catalog.NormalizeCharNameKey(raw); norm != "" {
			if ch, ok := m.byKey[norm]; ok {
				return ch
			}
		}
		if tokKey := sortedCharTokenKey(raw); tokKey != "" {
			if ch, ok := m.byKey[tokKey]; ok {
				return ch
			}
		}
	}
	for _, raw := range candidates {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		if !m.firstNameAmbiguous[lower] {
			if ch, ok := m.firstNameCand[lower]; ok {
				return ch
			}
		}
	}
	for _, raw := range candidates {
		var matched *sqlc.Character
		conflict := false
		for _, tok := range strings.Fields(catalog.NormalizeTitle(raw)) {
			if len([]rune(tok)) < 3 || m.uniqueTokenAmbiguous[tok] {
				continue
			}
			if cand, exists := m.uniqueTokenCand[tok]; exists {
				if matched == nil {
					matched = cand
				} else if matched.ID != cand.ID {
					conflict = true
					break
				}
			}
		}
		if matched != nil && !conflict {
			return matched
		}
	}
	return nil
}

func (s *Server) importPrimarySubtitles(ctx context.Context, proj sqlc.Project, parsed subtitles.ParseResult) error {
	existingChars, err := s.deps.DB.ReadQ.ListCharactersByProject(ctx, proj.ID)
	if err != nil {
		return err
	}

	return s.deps.DB.ExecTx(ctx, func(q *sqlc.Queries) error {
		if err := q.DeleteCuesByProject(ctx, proj.ID); err != nil {
			return err
		}
		matcher := newCharNameMatcher(len(existingChars))

		var mainPool []sqlc.Character
		for i := range existingChars {
			ch := existingChars[i]
			matcher.register(&existingChars[i], decodeAliasesJSON(ch.AliasesJson))
			mainPool = append(mainPool, ch)
		}

		if len(mainPool) == 0 {
			for idx, defName := range []string{"Главный герой", "Собеседник 1", "Собеседник 2"} {
				role := "Main"
				if idx == 2 {
					role = "Supporting"
				}
				ch, err := q.CreateCharacter(ctx, sqlc.CreateCharacterParams{
					ID:          "char-" + uuid.NewString()[:8],
					ProjectID:   proj.ID,
					Name:        defName,
					Role:        role,
					Gender:      casting.InferCharacterGender(casting.Character{Name: defName}, nil),
					ColorHex:    studioPalette[idx%len(studioPalette)],
					AliasesJson: "[]",
				})
				if err != nil {
					return err
				}
				matcher.register(&ch, nil)
				mainPool = append(mainPool, ch)
			}
		}

		uniqueCharCount := len(mainPool)
		autoIdx := 0
		maxEndMs := proj.DurationMs
		for i, c := range parsed.Cues {
			var charID string
			if c.Speaker != "" {
				hit := matcher.find(c.Speaker)
				if hit == nil {
					role := "Supporting"
					if uniqueCharCount < 4 {
						role = "Main"
					}
					ch, err := q.CreateCharacter(ctx, sqlc.CreateCharacterParams{
						ID:          "char-" + uuid.NewString()[:8],
						ProjectID:   proj.ID,
						Name:        c.Speaker,
						Role:        role,
						Gender:      casting.InferCharacterGender(casting.Character{Name: c.Speaker}, nil),
						ColorHex:    studioPalette[uniqueCharCount%len(studioPalette)],
						AliasesJson: "[]",
					})
					if err != nil {
						return err
					}
					uniqueCharCount++
					matcher.register(&ch, nil)
					hit = &ch
				}
				charID = hit.ID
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
