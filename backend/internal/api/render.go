package api

import (
	"context"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) registerRenderRoutes() {
	type StartRenderIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			BurnSubtitles bool   `json:"burn_subtitles,omitempty"`
			Format        string `json:"format,omitempty"` // "mkv" | "mp4"
		}
	}
	type RenderJobOut struct {
		Body RenderJobDTO
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "start-render-job",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/render",
		Summary:     "Enqueue a background two-stage FFmpeg render job with sidechain auto-ducking",
		Tags:        []string{"Render"},
	}, func(ctx context.Context, in *StartRenderIn) (*RenderJobOut, error) {
		snap, err := s.loadProjectSnapshot(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}
		ext := strings.ToLower(in.Body.Format)
		if ext != "mp4" {
			ext = "mkv"
		}
		jobID := "job-" + uuid.NewString()[:8]
		outRel := path.Join("exports", snap.Project.Slug+"_dubbed."+ext)
		outFull, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, outRel)
		if err != nil {
			return nil, humaInternal(err)
		}
		workDir, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, path.Join("exports", ".tmp_"+jobID))
		if err != nil {
			return nil, humaInternal(err)
		}

		now := time.Now().UnixMilli()
		row, err := s.deps.DB.WriteQ.CreateRenderJob(ctx, sqlc.CreateRenderJobParams{
			ID:            jobID,
			ProjectID:     snap.Project.ID,
			Kind:          "render_video",
			Status:        "queued",
			Progress:      0,
			OutputRelPath: outRel,
			CreatedAt:     now,
			UpdatedAt:     now,
		})
		if err != nil {
			return nil, humaInternal(err)
		}

		// Resolve source video, M&E, clips, and optional ASS file
		var videoFull, meFull, assFull, fontsFull string
		for _, m := range snap.MediaAssets {
			if m.Kind == "original_video" && videoFull == "" && !strings.HasPrefix(m.RelPath, "http") {
				videoFull, _ = s.deps.ProjectFS.Resolve(snap.Project.FolderName, m.RelPath)
			}
			if m.Kind == "me_audio" && meFull == "" {
				meFull, _ = s.deps.ProjectFS.Resolve(snap.Project.FolderName, m.RelPath)
			}
		}

		var clips []media.RenderClip
		actorVolumes := make(map[string]float64)
		for _, tr := range snap.AudioTracks {
			if tr.Muted || tr.WAVRelPath == "" {
				continue
			}
			wavFull, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, tr.WAVRelPath)
			if err != nil {
				continue
			}
			actorKey := tr.ActorID
			if actorKey == "" {
				actorKey = tr.ID
			}
			actorVolumes[actorKey] = 1.0
			clips = append(clips, media.RenderClip{
				ActorID:    actorKey,
				FilePath:   wavFull,
				PositionMs: max(0, tr.StartMs+tr.OffsetMs),
				LengthMs:   max(200, tr.DurationMs),
				Volume:     tr.Volume,
			})
		}

		if in.Body.BurnSubtitles && len(snap.Cues) > 0 {
			charNames := make(map[string]string, len(snap.Characters))
			for _, c := range snap.Characters {
				charNames[c.ID] = c.Name
			}
			subCues := make([]subtitles.Cue, len(snap.Cues))
			for i, c := range snap.Cues {
				subCues[i] = subtitles.Cue{StartMs: c.StartMs, EndMs: c.EndMs, Text: c.Text, Speaker: charNames[c.CharacterID]}
			}
			style := subtitles.BuiltinPresets()[0].Style
			for _, st := range snap.SubtitleStyles {
				if st.IsActive {
					style = st.Style
					break
				}
			}
			assContent := subtitles.ExportASS(snap.Project.TitleRu, subCues, style)
			if p, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, "subtitles/render_active.ass"); err == nil {
				if store.AtomicWriteFile(p, []byte(assContent), 0o644) == nil {
					assFull = p
				}
			}
			fontsFull, _ = s.deps.ProjectFS.Resolve(snap.Project.FolderName, "subtitles/fonts")
		}

		hwEnc := "libx264"
		if s.deps.MediaEnv != nil {
			hwEnc = s.deps.MediaEnv.Detect(ctx).HWEncoder
		}

		bgCtx := context.WithoutCancel(ctx)
		go func() {
			s.deps.RenderQueue.ExecuteJob(
				bgCtx,
				jobID,
				snap.Project.ID,
				workDir,
				snap.Project.DurationMs,
				clips,
				actorVolumes,
				videoFull,
				meFull,
				assFull,
				fontsFull,
				hwEnc,
				outFull,
				outRel,
				func(ev media.RenderProgressEvent) {
					_, _ = s.deps.DB.WriteQ.UpdateRenderJob(bgCtx, sqlc.UpdateRenderJobParams{
						Status:        ev.Status,
						Progress:      ev.Progress,
						OutputRelPath: outRel,
						ErrorText:     ev.ErrorText,
						UpdatedAt:     time.Now().UnixMilli(),
						ID:            jobID,
					})
					if s.deps.RoomHub != nil {
						s.deps.RoomHub.BroadcastEvent(snap.Project.ID, "render_progress", ev)
					}
				},
			)
		}()

		return &RenderJobOut{Body: RenderJobDTO{
			ID:            row.ID,
			ProjectID:     row.ProjectID,
			Kind:          row.Kind,
			Status:        row.Status,
			Progress:      row.Progress,
			OutputRelPath: row.OutputRelPath,
			ErrorText:     row.ErrorText,
			CreatedAt:     row.CreatedAt,
			UpdatedAt:     row.UpdatedAt,
		}}, nil
	})

	type ListJobsOut struct {
		Body struct {
			Jobs []RenderJobDTO `json:"jobs"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "list-render-jobs",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/render-jobs",
		Summary:     "List render jobs for a project",
		Tags:        []string{"Render"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*ListJobsOut, error) {
		rows, err := s.deps.DB.ReadQ.ListRenderJobsByProject(ctx, in.ID)
		if err != nil {
			return nil, humaInternal(err)
		}
		var out ListJobsOut
		out.Body.Jobs = make([]RenderJobDTO, 0, len(rows))
		for _, j := range rows {
			out.Body.Jobs = append(out.Body.Jobs, RenderJobDTO{
				ID:            j.ID,
				ProjectID:     j.ProjectID,
				Kind:          j.Kind,
				Status:        j.Status,
				Progress:      j.Progress,
				OutputRelPath: j.OutputRelPath,
				ErrorText:     j.ErrorText,
				CreatedAt:     j.CreatedAt,
				UpdatedAt:     j.UpdatedAt,
			})
		}
		return &out, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "cancel-render-job",
		Method:      http.MethodPost,
		Path:        "/api/render-jobs/{jobId}/cancel",
		Summary:     "Cancel an active render job",
		Tags:        []string{"Render"},
	}, func(ctx context.Context, in *struct {
		JobID string `path:"jobId"`
	}) (*struct{ Body map[string]bool }, error) {
		cancelled := s.deps.RenderQueue.Cancel(in.JobID)
		return &struct{ Body map[string]bool }{Body: map[string]bool{"cancelled": cancelled}}, nil
	})

	s.router.Get("/api/projects/{id}/exports/{filename}", s.handleDownloadExport)
}

func (s *Server) handleDownloadExport(w http.ResponseWriter, r *http.Request) {
	projectID := chi.URLParam(r, "id")
	filename := filepath.Base(chi.URLParam(r, "filename"))
	proj, err := s.deps.DB.ReadQ.GetProject(r.Context(), projectID)
	if err != nil {
		http.Error(w, "project not found", http.StatusNotFound)
		return
	}
	fullPath, err := s.deps.ProjectFS.Resolve(proj.FolderName, path.Join("exports", filename))
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	f, err := os.Open(fullPath)
	if err != nil {
		http.Error(w, "export not found", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	http.ServeContent(w, r, filename, st.ModTime(), f)
}
