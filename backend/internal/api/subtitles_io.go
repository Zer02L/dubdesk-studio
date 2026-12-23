package api

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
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

var workingSubtitleExts = []string{"ass", "ssa", "srt", "vtt", "csv", "txt"}

func (s *Server) importParsedSubtitles(ctx context.Context, proj sqlc.Project, parsed subtitles.ParseResult, rawBytes []byte, asSecondary bool) error {
	ext := parsed.Format
	if ext == "" || ext == "unknown" {
		ext = "txt"
	}
	if asSecondary {
		if fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/secondary."+ext); err == nil {
			_ = store.AtomicWriteFile(fullPath, rawBytes, 0o644)
		}
		return s.importSecondarySubtitles(ctx, proj.ID, parsed)
	}

	// Remove stale working.* files of other extensions so the primary file is unambiguous.
	for _, oldExt := range workingSubtitleExts {
		if oldExt == ext {
			continue
		}
		if oldPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, "subtitles/working."+oldExt); err == nil {
			_ = os.Remove(oldPath)
		}
	}
	subRel := "subtitles/working." + ext
	if fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, subRel); err == nil {
		_ = store.AtomicWriteFile(fullPath, rawBytes, 0o644)
	}

	if err := s.importPrimarySubtitles(ctx, proj, parsed); err != nil {
		return err
	}
	s.clearVoiceSampleCache(proj.FolderName)
	return nil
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
		for i := range existingChars {
			ch := existingChars[i]
			matcher.register(&existingChars[i], decodeAliasesJSON(ch.AliasesJson))
		}

		isDubberTrack := detectDubberNicknameTrack(parsed.Cues, matcher, existingChars)
		var dubberResolved map[string]sqlc.Character
		if isDubberTrack {
			dubberResolved = resolveDubberClusters(parsed.Cues, existingChars, matcher)
		}

		episodePool := buildEpisodePool(parsed.Cues, existingChars)
		if len(episodePool) == 0 && len(existingChars) > 0 {
			episodePool = existingChars[:min(len(existingChars), 6)]
		}

		// Pre-collect dialogue cues per cleaned speaker name so gender inference
		// and Main/Supporting role classification use the character's full episode lines.
		explicitSpeakerCount := 0
		speakerCues := make(map[string][]casting.Cue)
		for _, c := range parsed.Cues {
			if strings.TrimSpace(c.Speaker) == "" {
				continue
			}
			explicitSpeakerCount++
			cleanSp, _, _ := subtitles.CleanSpeakerLabel(c.Speaker)
			key := strings.ToLower(strings.TrimSpace(cleanSp))
			if key == "" {
				key = strings.ToLower(strings.TrimSpace(c.Speaker))
			}
			if key != "" {
				speakerCues[key] = append(speakerCues[key], casting.Cue{
					StartMs: c.StartMs,
					EndMs:   c.EndMs,
					Text:    c.Text,
				})
			}
		}
		updatedCharGender := make(map[string]bool)

		ensureFallbackPool := func() error {
			if len(episodePool) > 0 {
				return nil
			}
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
				episodePool = append(episodePool, ch)
			}
			return nil
		}

		unattributedTrack := len(parsed.Cues) >= 10 && explicitSpeakerCount*100 < len(parsed.Cues)*15
		uniqueCharCount := len(existingChars)
		autoIdx := 0
		prevCharID := ""
		maxEndMs := proj.DurationMs
		for i, c := range parsed.Cues {
			var charID string
			switch {
			case c.Speaker != "":
				cleanSp, genderHint, isGeneric := subtitles.CleanSpeakerLabel(c.Speaker)
				var hit *sqlc.Character

				if isDubberTrack && !isGeneric && cleanSp != "" {
					if rc, ok := dubberResolved[cleanSp]; ok {
						copyChar := rc
						hit = &copyChar
					}
				}
				if hit == nil {
					hit = matcher.find(c.Speaker)
				}
				if hit == nil && cleanSp != "" && cleanSp != c.Speaker {
					hit = matcher.find(cleanSp)
				}
				if hit == nil {
					hit = resolveCompoundSpeaker(c.Speaker, matcher)
				}
				if hit == nil {
					if isDubberTrack && !isGeneric && subtitles.IsKnownDubberNickname(cleanSp) && len(episodePool) > 0 {
						cueGender := casting.InferCharacterGender(casting.Character{}, []casting.Cue{{StartMs: c.StartMs, EndMs: c.EndMs, Text: c.Text}})
						autoIdx = chooseGenderCompatibleInPool(episodePool, (autoIdx+1)%len(episodePool), cueGender)
						charID = episodePool[autoIdx].ID
					} else {
						displayName := cleanSp
						if displayName == "" {
							displayName = strings.TrimSpace(c.Speaker)
						}
						spKey := strings.ToLower(strings.TrimSpace(displayName))
						cuesForSp := speakerCues[spKey]
						role := "Supporting"
						if !isGeneric && (len(cuesForSp) >= 12 || (len(cuesForSp) >= 5 && len(cuesForSp)*12 >= len(parsed.Cues)) || (len(parsed.Cues) < 20 && uniqueCharCount < 3)) {
							role = "Main"
						}
						gender := casting.InferCharacterGender(casting.Character{Name: displayName}, cuesForSp)
						if (gender == "" || gender == "neutral") && genderHint != "" {
							gender = genderHint
						}
						ch, err := q.CreateCharacter(ctx, sqlc.CreateCharacterParams{
							ID:          "char-" + uuid.NewString()[:8],
							ProjectID:   proj.ID,
							Name:        displayName,
							Role:        role,
							Gender:      gender,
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
				}
				if hit != nil {
					if !updatedCharGender[hit.ID] && (hit.Gender == "" || hit.Gender == "neutral") {
						updatedCharGender[hit.ID] = true
						spKey := strings.ToLower(strings.TrimSpace(cleanSp))
						if spKey == "" {
							spKey = strings.ToLower(strings.TrimSpace(hit.Name))
						}
						inferred := casting.InferCharacterGender(casting.Character{Name: hit.Name}, speakerCues[spKey])
						if (inferred == "" || inferred == "neutral") && genderHint != "" {
							inferred = genderHint
						}
						if inferred == "male" || inferred == "female" {
							if uCh, uErr := q.UpdateCharacter(ctx, sqlc.UpdateCharacterParams{
								Name:        hit.Name,
								Role:        hit.Role,
								Gender:      inferred,
								ActorID:     hit.ActorID,
								ColorHex:    hit.ColorHex,
								Muted:       hit.Muted,
								Solo:        hit.Solo,
								Note:        hit.Note,
								AvatarUrl:   hit.AvatarUrl,
								AliasesJson: hit.AliasesJson,
								ID:          hit.ID,
							}); uErr == nil {
								hit = &uCh
							}
						}
					}
					charID = hit.ID
				}
			case unattributedTrack:
				if hit := findSelfIntroMatch(c.Text, matcher); hit != nil {
					charID = hit.ID
					for pi, pc := range episodePool {
						if pc.ID == hit.ID {
							autoIdx = pi
							break
						}
					}
				}
			default:
				if err := ensureFallbackPool(); err != nil {
					return err
				}
				if hit := findSelfIntroMatch(c.Text, matcher); hit != nil {
					charID = hit.ID
					for pi, pc := range episodePool {
						if pc.ID == hit.ID {
							autoIdx = pi
							break
						}
					}
				} else {
					cueGender := casting.InferCharacterGender(casting.Character{}, []casting.Cue{{StartMs: c.StartMs, EndMs: c.EndMs, Text: c.Text}})
					if i > 0 {
						prev := parsed.Cues[i-1]
						gap := c.StartMs - prev.EndMs
						prevQuestion := strings.HasSuffix(strings.TrimSpace(stripStressMarks(prev.Text)), "?")
						dashStart := strings.HasPrefix(c.Text, "-") || strings.HasPrefix(c.Text, "—")
						shouldSwitch := dashStart || prevQuestion || gap > 900 || (i%2 == 0 && gap > 300)
						vocAssigned := false
						if shouldSwitch && prevCharID != "" && gap <= 4500 && !reThirdPersonObj.MatchString(c.Text) {
							if vocID, strong := findVocativeCharMention(prev.Text, episodePool); vocID != "" && strong && vocID != prevCharID {
								for pi, pc := range episodePool {
									if pc.ID == vocID {
										autoIdx = pi
										vocAssigned = true
										break
									}
								}
							}
						}
						if shouldSwitch && !vocAssigned {
							autoIdx = (autoIdx + 1) % len(episodePool)
							autoIdx = chooseGenderCompatibleInPool(episodePool, autoIdx, cueGender)
						} else if !vocAssigned {
							autoIdx = chooseGenderCompatibleInPool(episodePool, autoIdx, cueGender)
						}
					} else {
						autoIdx = chooseGenderCompatibleInPool(episodePool, autoIdx, cueGender)
					}
					charID = episodePool[autoIdx].ID
				}
			}
			prevCharID = charID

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
