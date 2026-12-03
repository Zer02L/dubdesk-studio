package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/ai"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
)

type SystemHealthOutput struct {
	Body struct {
		Status     string          `json:"status"`
		Version    string          `json:"version"`
		DataDir    string          `json:"data_dir"`
		ListenAddr string          `json:"listen_addr,omitempty"`
		LANURLs    []string        `json:"lan_urls"`
		TLSEnabled bool            `json:"tls_enabled"`
		FFmpeg     media.EnvStatus `json:"ffmpeg"`
		AIWorker   ai.HealthStatus `json:"ai_worker"`
	}
}

type ConfigureFFmpegInput struct {
	Body struct {
		FFmpegPath  string `json:"ffmpeg_path,omitempty"`
		FFprobePath string `json:"ffprobe_path,omitempty"`
		Rescan      bool   `json:"rescan,omitempty"`
	}
}

type ConfigureFFmpegOutput struct {
	Body media.EnvStatus
}

func (s *Server) registerSystemRoutes() {
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-system-health",
		Method:      http.MethodGet,
		Path:        "/api/system/health",
		Summary:     "Check hub, FFmpeg, hardware encoder, TLS, and optional ai-worker health",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*SystemHealthOutput, error) {
		var out SystemHealthOutput
		out.Body.Status = "ok"
		out.Body.Version = s.deps.Version
		out.Body.DataDir = s.deps.DataDir
		out.Body.ListenAddr = s.deps.ListenAddr
		if len(s.deps.LANURLs) > 0 {
			out.Body.LANURLs = append([]string(nil), s.deps.LANURLs...)
		} else {
			out.Body.LANURLs = []string{}
		}
		out.Body.TLSEnabled = s.deps.TLSEnabled

		if s.deps.MediaEnv != nil {
			out.Body.FFmpeg = s.deps.MediaEnv.Detect(ctx)
		}
		if s.deps.AI != nil {
			out.Body.AIWorker = s.deps.AI.Health(ctx)
		}
		return &out, nil
	})

	huma.Register(s.huma, huma.Operation{
		OperationID: "configure-ffmpeg",
		Method:      http.MethodPost,
		Path:        "/api/system/ffmpeg/configure",
		Summary:     "Configure or rescan FFmpeg/ffprobe binary paths at runtime",
		Tags:        []string{"System"},
	}, func(ctx context.Context, in *ConfigureFFmpegInput) (*ConfigureFFmpegOutput, error) {
		if s.deps.MediaEnv == nil {
			return nil, huma.Error503ServiceUnavailable("media environment detector unavailable")
		}
		st := s.deps.MediaEnv.Configure(ctx, in.Body.FFmpegPath, in.Body.FFprobePath, in.Body.Rescan)
		return &ConfigureFFmpegOutput{Body: st}, nil
	})
}
