package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
)

// HLSRequest specifies parameters for starting or seeking a local HLS stream.
type HLSRequest struct {
	ProjectID      string
	SourcePath     string
	ProxyDir       string
	AudioTrackIdx  int
	StartSec       float64
	Tier           TranscodeTier
	HWEncoder      string
	LowBitrate720p bool // optional 720p ~1.8 Mbps stream for remote room participants
	TargetHeight   int  // optional output height cap: 1080 | 720 | 480
}

type hlsSession struct {
	cancel context.CancelFunc
	cmd    *proc.GroupCmd
}

// HLSManager coordinates active FFmpeg HLS segmentation processes per project.
// Seeking cancels the active FFmpeg group cleanly (stdin 'q' -> 500ms -> group kill)
// and restarts segmentation from the requested keyframe (-ss before -i).
type HLSManager struct {
	sup          *proc.Supervisor
	ffmpegPath   string
	ffmpegPathFn func() string

	mu       sync.Mutex
	sessions map[string]*hlsSession
}

// NewHLSManager creates an HLSManager bound to a process Supervisor.
func NewHLSManager(sup *proc.Supervisor, ffmpegPath string) *HLSManager {
	return &HLSManager{
		sup:        sup,
		ffmpegPath: ffmpegPath,
		sessions:   make(map[string]*hlsSession),
	}
}

// SetFFmpegPathResolver configures a dynamic callback for resolving the current ffmpeg binary path.
func (m *HLSManager) SetFFmpegPathResolver(fn func() string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ffmpegPathFn = fn
}

func (m *HLSManager) currentFFmpegPath() string {
	m.mu.Lock()
	fn := m.ffmpegPathFn
	fallback := m.ffmpegPath
	m.mu.Unlock()
	if fn != nil {
		if p := fn(); p != "" {
			return p
		}
	}
	return fallback
}

// BuildHLSArgs builds FFmpeg arguments for Tier 1 remux or Tier 2 transcode HLS output.
func BuildHLSArgs(req HLSRequest) []string {
	var args []string
	args = append(args, "-y", "-hide_banner", "-loglevel", "warning")

	if req.StartSec > 0.5 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", req.StartSec))
	}
	if strings.HasPrefix(req.SourcePath, "http://") || strings.HasPrefix(req.SourcePath, "https://") {
		args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5")
	}
	args = append(args, "-i", req.SourcePath)

	args = append(args, "-map", "0:v:0")
	if req.AudioTrackIdx >= 0 {
		args = append(args, "-map", "0:a:"+strconv.Itoa(req.AudioTrackIdx)+"?")
	} else {
		args = append(args, "-map", "0:a:0?")
	}

	targetH := req.TargetHeight
	if targetH == 0 && req.LowBitrate720p {
		targetH = 720
	}
	if req.Tier == Tier1Remux && targetH == 0 {
		args = append(args, "-c:v", "copy")
	} else {
		enc := req.HWEncoder
		if enc == "" {
			enc = "libx264"
		}
		args = append(args, "-c:v", enc)
		if enc == "libx264" {
			args = append(args, "-preset", "veryfast", "-crf", "22", "-pix_fmt", "yuv420p")
		} else {
			args = append(args, "-pix_fmt", "yuv420p")
			if targetH == 0 {
				args = append(args, "-b:v", "3500k")
			}
		}
		switch {
		case targetH >= 1080:
			args = append(args, "-vf", `scale=-2:min(ih\,1080)`, "-b:v", "3500k", "-maxrate", "4500k", "-bufsize", "9000k")
		case targetH >= 720:
			args = append(args, "-vf", `scale=-2:min(ih\,720)`, "-b:v", "1800k", "-maxrate", "2200k", "-bufsize", "4400k")
		case targetH >= 480:
			args = append(args, "-vf", `scale=-2:min(ih\,480)`, "-b:v", "900k", "-maxrate", "1200k", "-bufsize", "2400k")
		}
	}

	args = append(args,
		"-c:a", "aac", "-b:a", "192k", "-ac", "2",
		"-f", "hls",
		"-hls_time", "4",
		"-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init.mp4",
		"-hls_segment_filename", filepath.Join(req.ProxyDir, "seg_%05d.m4s"),
		filepath.Join(req.ProxyDir, "playlist.m3u8"),
	)
	return args
}

// StartOrSeek stops any prior HLS generator for req.ProjectID and launches a fresh one.
func (m *HLSManager) StartOrSeek(parentCtx context.Context, req HLSRequest) error {
	ffmpegPath := m.currentFFmpegPath()
	if ffmpegPath == "" {
		return errors.New("media: ffmpeg binary not configured")
	}
	if err := m.Stop(req.ProjectID); err != nil {
		return err
	}

	if err := os.RemoveAll(req.ProxyDir); err != nil {
		return err
	}
	if err := os.MkdirAll(req.ProxyDir, 0o755); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(parentCtx)
	args := BuildHLSArgs(req)
	gc, err := m.sup.Start(ctx, ffmpegPath, args, proc.Options{
		PipeStdin: true,
	})
	if err != nil {
		cancel()
		return err
	}

	m.mu.Lock()
	m.sessions[req.ProjectID] = &hlsSession{
		cancel: cancel,
		cmd:    gc,
	}
	m.mu.Unlock()

	return nil
}

// WaitPlaylistReady waits briefly until playlist.m3u8 appears on disk (so player starts in ~2s).
func WaitPlaylistReady(ctx context.Context, playlistPath string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(playlistPath); err == nil && info.Size() > 20 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil
}

// Stop cleanly cancels an active HLS session for projectID.
func (m *HLSManager) Stop(projectID string) error {
	m.mu.Lock()
	sess, ok := m.sessions[projectID]
	if ok {
		delete(m.sessions, projectID)
	}
	m.mu.Unlock()

	if !ok || sess == nil {
		return nil
	}
	sess.cancel()
	_ = sess.cmd.GracefulStop(400 * time.Millisecond)
	return nil
}
