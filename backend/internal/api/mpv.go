package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/mpv"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

func (s *Server) registerMpvRoutes() {
	type StartMpvIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			MediaPath string `json:"media_path,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "start-mpv",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/mpv/start",
		Summary:     "Launch an external mpv monitor synchronized via JSON IPC",
		Tags:        []string{"MPV"},
	}, func(ctx context.Context, in *StartMpvIn) (*struct{ Body map[string]any }, error) {
		snap, err := s.loadProjectSnapshot(ctx, in.ProjectID)
		if err != nil {
			return nil, humaNotFound("project not found")
		}

		mediaTarget := in.Body.MediaPath
		if mediaTarget == "" {
			for _, m := range snap.MediaAssets {
				if m.Kind == "online_stream" {
					if target, ok, err := s.resolveTorrServeProxyPath(m.RelPath); ok && err == nil {
						mediaTarget = target
						break
					} else if strings.HasPrefix(m.RelPath, "http") {
						mediaTarget = m.RelPath
						break
					}
				}
				if m.Kind == "original_video" {
					if strings.HasPrefix(m.RelPath, "http") {
						mediaTarget = m.RelPath
					} else if full, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, m.RelPath); err == nil {
						mediaTarget = full
					}
					break
				}
			}
		}

		subFull := ""
		if len(snap.Cues) > 0 {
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
			assText := subtitles.ExportASS(snap.Project.TitleRu, subCues, style)
			if p, err := s.deps.ProjectFS.Resolve(snap.Project.FolderName, "subtitles/mpv_live.ass"); err == nil {
				if store.AtomicWriteFile(p, []byte(assText), 0o644) == nil {
					subFull = p
				}
			}
		}

		s.mpvMu.Lock()
		if old, exists := s.mpvMap[snap.Project.ID]; exists {
			_ = old.Close()
			delete(s.mpvMap, snap.Project.ID)
		}
		bridge := mpv.NewClient(s.deps.Supervisor, s.deps.MPVPath, snap.Project.ID)
		s.mpvMap[snap.Project.ID] = bridge
		s.mpvMu.Unlock()

		if err := bridge.Start(ctx, mediaTarget, subFull); err != nil {
			s.mpvMu.Lock()
			delete(s.mpvMap, snap.Project.ID)
			s.mpvMu.Unlock()
			return nil, humaBadRequest(err)
		}

		// Forward user-initiated mpv seek/pause/rate events to the room WS participants.
		go func(pid string, br mpv.MpvBridge) {
			for ev := range br.Events() {
				if ev.Type == "closed" {
					s.mpvMu.Lock()
					if cur, ok := s.mpvMap[pid]; ok && cur == br {
						delete(s.mpvMap, pid)
					}
					s.mpvMu.Unlock()
					return
				}
				if s.deps.RoomHub != nil {
					s.deps.RoomHub.BroadcastEvent(pid, "mpv_event", ev)
				}
			}
		}(snap.Project.ID, bridge)

		return &struct{ Body map[string]any }{Body: map[string]any{"started": true}}, nil
	})

	type MpvCmdIn struct {
		ProjectID string `path:"id"`
		Body      struct {
			Action string   `json:"action"` // "seek" | "pause" | "rate" | "reload_subs" | "stop"
			PosSec *float64 `json:"pos_sec,omitempty"`
			Paused *bool    `json:"paused,omitempty"`
			Rate   *float64 `json:"rate,omitempty"`
		}
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "command-mpv",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/mpv/command",
		Summary:     "Send seek/pause/rate/stop command to external mpv monitor",
		Tags:        []string{"MPV"},
	}, func(ctx context.Context, in *MpvCmdIn) (*struct{ Body map[string]bool }, error) {
		s.mpvMu.Lock()
		br, ok := s.mpvMap[in.ProjectID]
		s.mpvMu.Unlock()
		if !ok {
			return nil, humaNotFound("mpv session is not running")
		}

		switch in.Body.Action {
		case "seek":
			if in.Body.PosSec != nil {
				if err := br.Seek(ctx, *in.Body.PosSec); err != nil {
					return nil, humaInternal(err)
				}
			}
		case "pause":
			if in.Body.Paused != nil {
				if err := br.SetPaused(ctx, *in.Body.Paused); err != nil {
					return nil, humaInternal(err)
				}
			}
		case "rate":
			if in.Body.Rate != nil {
				if err := br.SetRate(ctx, *in.Body.Rate); err != nil {
					return nil, humaInternal(err)
				}
			}
		case "stop":
			_ = br.Close()
			s.mpvMu.Lock()
			delete(s.mpvMap, in.ProjectID)
			s.mpvMu.Unlock()
		}
		return &struct{ Body map[string]bool }{Body: map[string]bool{"ok": true}}, nil
	})
}
