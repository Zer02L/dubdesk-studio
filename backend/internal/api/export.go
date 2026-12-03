package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"

	"github.com/dubdesk/dubdesk-studio/backend/internal/export"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/go-chi/chi/v5"
)

func (s *Server) registerExportRoutes() {
	s.router.Get("/api/projects/{id}/export/rpp", s.handleExportRPP)
	s.router.Get("/api/projects/{id}/export/otio", s.handleExportOTIO)
	s.router.Get("/api/projects/{id}/export/stems.zip", s.handleExportStemsZip)
}

func (s *Server) buildProjectExport(ctx context.Context, projectID string) (*ProjectSnapshotDTO, export.ProjectExport, string, error) {
	snap, err := s.loadProjectSnapshot(ctx, projectID)
	if err != nil {
		return nil, export.ProjectExport{}, "", err
	}

	charMap := make(map[string]CharacterDTO, len(snap.Characters))
	for _, c := range snap.Characters {
		charMap[c.ID] = c
	}
	actorMap := make(map[string]ActorDTO, len(snap.Actors))
	for _, a := range snap.Actors {
		actorMap[a.ID] = a
	}

	var videoRel, meRel string
	for _, m := range snap.MediaAssets {
		if m.Kind == "original_video" && videoRel == "" {
			videoRel = m.RelPath
		}
		if m.Kind == "me_audio" && meRel == "" {
			meRel = m.RelPath
		}
	}

	cuesExp := make([]export.CueExport, 0, len(snap.Cues))
	for _, c := range snap.Cues {
		ch := charMap[c.CharacterID]
		actName := ""
		if ch.ActorID != "" {
			actName = actorMap[ch.ActorID].Name
		}
		cuesExp = append(cuesExp, export.CueExport{
			ID:        c.ID,
			StartMs:   c.StartMs,
			EndMs:     c.EndMs,
			Character: ch.Name,
			Actor:     actName,
			Text:      c.Text,
			ColorHex:  ch.ColorHex,
		})
	}

	tracksExp := make([]export.TrackExport, 0, len(snap.AudioTracks))
	for _, tr := range snap.AudioTracks {
		if tr.WAVRelPath == "" {
			continue
		}
		tracksExp = append(tracksExp, export.TrackExport{
			Name:     tr.Name,
			ColorHex: tr.ColorHex,
			Volume:   tr.Volume,
			Muted:    tr.Muted,
			Solo:     tr.Solo,
			Items: []export.ItemExport{
				{
					Name:       tr.Name,
					RelPath:    tr.WAVRelPath,
					PositionMs: max(0, tr.StartMs+tr.OffsetMs),
					LengthMs:   max(500, tr.DurationMs),
					OffsetMs:   0,
					Volume:     tr.Volume,
					ColorHex:   tr.ColorHex,
				},
			},
		})
	}

	title := snap.Project.TitleRu
	if title == "" {
		title = snap.Project.TitleEn
	}

	projExp := export.ProjectExport{
		Title:        title,
		FPSNum:       snap.Project.FPSNum,
		FPSDen:       snap.Project.FPSDen,
		DurationMs:   snap.Project.DurationMs,
		VideoRelPath: videoRel,
		MERelPath:    meRel,
		SampleRate:   48000,
		Cues:         cuesExp,
		Tracks:       tracksExp,
	}

	projRoot, err := s.deps.ProjectFS.ProjectDir(snap.Project.FolderName)
	if err != nil {
		return nil, export.ProjectExport{}, "", err
	}
	return snap, projExp, projRoot, nil
}

func (s *Server) handleExportRPP(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	snap, projExp, _, err := s.buildProjectExport(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	rpp, err := export.GenerateRPP(projExp)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(snap.Project.Slug)+`.rpp"`)
	_, _ = w.Write([]byte(rpp))
}

func (s *Server) handleExportOTIO(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	snap, projExp, _, err := s.buildProjectExport(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	otioRaw, err := export.GenerateOTIO(projExp)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(snap.Project.Slug)+`.otio"`)
	_, _ = w.Write(otioRaw)
}

func (s *Server) handleExportStemsZip(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	snap, projExp, projRoot, err := s.buildProjectExport(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}

	charNames := make(map[string]string, len(snap.Characters))
	for _, c := range snap.Characters {
		charNames[c.ID] = c.Name
	}
	subCues := make([]subtitles.Cue, len(snap.Cues))
	for i, c := range snap.Cues {
		subCues[i] = subtitles.Cue{
			StartMs: c.StartMs,
			EndMs:   c.EndMs,
			Text:    c.Text,
			Speaker: charNames[c.CharacterID],
		}
	}
	style := subtitles.BuiltinPresets()[0].Style
	for _, st := range snap.SubtitleStyles {
		if st.IsActive {
			style = st.Style
			break
		}
	}
	assText := subtitles.ExportASS(projExp.Title, subCues, style)
	manifestBytes, _ := json.MarshalIndent(store.ProjectManifest{
		SchemaVersion: 1,
		ID:            snap.Project.ID,
		Slug:          snap.Project.Slug,
		FolderName:    snap.Project.FolderName,
		TitleRu:       snap.Project.TitleRu,
		TitleEn:       snap.Project.TitleEn,
		FPSNum:        snap.Project.FPSNum,
		FPSDen:        snap.Project.FPSDen,
		DurationMs:    snap.Project.DurationMs,
		CreatedAt:     snap.Project.CreatedAt,
		UpdatedAt:     snap.Project.UpdatedAt,
	}, "", "  ")

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(snap.Project.Slug)+`_stems.zip"`)
	_ = export.WriteStemsZip(w, projRoot, snap.Project.Slug, projExp, map[string][]byte{
		"subtitles/working.ass": []byte(assText),
		"project.json":          manifestBytes,
	})
}
