package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/ai"
)

func (s *Server) registerAIRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-ai-health",
		Method:      http.MethodGet,
		Path:        "/api/ai/health",
		Summary:     "Check optional Python ai-worker status",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body ai.HealthStatus }, error) {
		if s.deps.AI == nil {
			return &struct{ Body ai.HealthStatus }{Body: ai.HealthStatus{Available: false}}, nil
		}
		return &struct{ Body ai.HealthStatus }{Body: s.deps.AI.Health(ctx)}, nil
	})

	type AIJobIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Kind     string `json:"kind"` // "demucs" | "whisperx" | "denoise"
			RelPath  string `json:"rel_path,omitempty"`
			Language string `json:"language,omitempty"`
		}
	}
	type AIJobOut struct {
		Body ai.JobStatus
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "start-ai-job",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/ai/jobs",
		Summary:     "Dispatch an optional Demucs M&E, WhisperX alignment, or DeepFilterNet denoise job",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, in *AIJobIn) (*AIJobOut, error) {
		if s.deps.AI == nil {
			return nil, humaBadRequest(ai.ErrWorkerUnavailable)
		}
		snap, err := s.loadProjectSnapshot(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}

		rel := in.Body.RelPath
		if rel == "" {
			for _, m := range snap.MediaAssets {
				if m.Kind == "original_video" && !strings.HasPrefix(m.RelPath, "http") {
					rel = m.RelPath
					break
				}
			}
		}
		if rel == "" {
			return nil, humaBadRequest(errors.New("no local media asset available for AI processing"))
		}
		inputFull, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, rel)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		outDir, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, "media")
		if err != nil {
			return nil, humaInternal(err)
		}

		var st *ai.JobStatus
		switch in.Body.Kind {
		case "demucs":
			st, err = s.deps.AI.StartDemucs(ctx, inputFull, outDir)
		case "whisperx":
			lang := in.Body.Language
			if lang == "" {
				lang = "ja"
			}
			st, err = s.deps.AI.StartWhisperX(ctx, inputFull, lang)
		case "denoise":
			st, err = s.deps.AI.StartDenoise(ctx, inputFull, inputFull+".denoised.wav")
		default:
			return nil, humaBadRequest(errors.New("unknown AI job kind"))
		}
		if err != nil {
			return nil, humaBadRequest(err)
		}
		return &AIJobOut{Body: *st}, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "get-ai-job",
		Method:      http.MethodGet,
		Path:        "/api/ai/jobs/{jobId}",
		Summary:     "Poll optional ai-worker job status",
		Tags:        []string{"AI"},
	}, func(ctx context.Context, in *struct {
		JobID string `path:"jobId"`
	}) (*AIJobOut, error) {
		if s.deps.AI == nil {
			return nil, humaBadRequest(ai.ErrWorkerUnavailable)
		}
		st, err := s.deps.AI.GetJob(ctx, in.JobID)
		if err != nil {
			return nil, humaBadRequest(err)
		}
		return &AIJobOut{Body: *st}, nil
	})
}
