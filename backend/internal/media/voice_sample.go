package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
)

var hlsExtensionPickyCache sync.Map // map[ffmpegPath]bool

func supportsHLSExtensionPicky(ctx context.Context, ffmpegPath string) bool {
	if cached, ok := hlsExtensionPickyCache.Load(ffmpegPath); ok {
		return cached.(bool)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probeCtx, ffmpegPath, "-hide_banner", "-h", "demuxer=hls").Output()
	supported := err == nil && strings.Contains(string(out), "extension_picky")
	if probeCtx.Err() == nil {
		hlsExtensionPickyCache.Store(ffmpegPath, supported)
	}
	return supported
}

// VoiceSampleRequest configures FFmpeg extraction of a single character voice sample clip.
type VoiceSampleRequest struct {
	SourcePath            string
	OutputPath            string
	StartMs               int64
	DurationMs            int64
	AudioTrackIdx         int
	UserAgent             string
	Referer               string
	IsHLS                 bool
	DisableExtensionPicky bool
}

// SelectOriginalAudioStreamIndex returns the 0-based audio-stream ordinal for FFmpeg `-map 0:a:<idx>?`
// preferring the original language track over Russian dubs and commentary tracks.
func SelectOriginalAudioStreamIndex(streams []ProbeStream, mediaType string, fallbackIdx int) int {
	if len(streams) == 0 {
		return max(0, fallbackIdx)
	}
	if len(streams) == 1 {
		return 0
	}

	mt := strings.ToLower(strings.TrimSpace(mediaType))
	isAnime := mt == "" || mt == "anime"

	bestIdx := 0
	bestScore := -1_000_000
	for i, s := range streams {
		lang := strings.ToLower(strings.TrimSpace(s.Language))
		title := strings.ToLower(strings.TrimSpace(s.Title))
		score := 0

		isCommentary := containsAny(title, "commentary", "комментар", "audio description", "visually impaired", "director")
		if isCommentary {
			score -= 100
		}

		isExplicitOrig := containsAny(title, "original", "оригинал", "orig", "raw")
		if isExplicitOrig {
			score += 60
		}

		isRuLang := lang == "ru" || lang == "rus" || lang == "russian"
		isRuTitle := containsAny(title, "rus", "рус", "дубляж", "озвуч", "закадр", "многоголос", "anilibria", "anidub", "shiza", "studioband", "студийн", "dream cast")
		isDubTitle := !isExplicitOrig && strings.Contains(title, "dub")
		isRussian := isRuLang || isRuTitle || isDubTitle
		if isRussian {
			score -= 60
		}

		if isAnime {
			switch {
			case lang == "ja" || lang == "jp" || lang == "jpn" || lang == "japanese" || containsAny(title, "jap", "jpn", "япон"):
				score += 120
			case lang == "zh" || lang == "zho" || lang == "chi" || lang == "chinese" || lang == "ko" || lang == "kor" || lang == "korean":
				score += 50
			case lang == "en" || lang == "eng" || lang == "english":
				score += 40
			case !isRussian && (lang == "" || lang == "und"):
				score += 20
			}
		} else {
			switch {
			case !isRussian && lang != "" && lang != "und":
				score += 80
			case !isRussian && (lang == "" || lang == "und"):
				score += 20
			}
		}

		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	return bestIdx
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

// BuildVoiceSampleArgs constructs FFmpeg CLI arguments for extracting a mono AAC .m4a voice preview clip.
func BuildVoiceSampleArgs(req VoiceSampleRequest) []string {
	startSec := float64(max(0, req.StartMs)) / 1000.0
	durSec := float64(req.DurationMs) / 1000.0
	if durSec < 0.5 {
		durSec = 0.5
	}
	if durSec > 8.0 {
		durSec = 8.0
	}
	audioIdx := max(0, req.AudioTrackIdx)
	isHTTP := strings.HasPrefix(req.SourcePath, "http://") || strings.HasPrefix(req.SourcePath, "https://")
	isLoopback := strings.HasPrefix(req.SourcePath, "http://127.0.0.1:") || strings.HasPrefix(req.SourcePath, "http://[::1]:")

	var args []string
	args = append(args, "-y", "-hide_banner", "-loglevel", "error")

	if isHTTP && !isLoopback {
		if req.UserAgent != "" {
			args = append(args, "-user_agent", req.UserAgent)
		}
		if req.Referer != "" {
			args = append(args, "-headers", "Referer: "+req.Referer+"\r\n")
		}
		if !req.IsHLS && !strings.Contains(strings.ToLower(req.SourcePath), ".m3u8") {
			args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "3")
		}
	}

	if req.IsHLS {
		args = append(args, "-f", "hls")
		if req.DisableExtensionPicky {
			args = append(args, "-extension_picky", "0")
		}
	}

	if startSec > 0.05 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startSec))
	}

	fadeOutStart := max(0.0, durSec-0.06)
	af := fmt.Sprintf("asetpts=PTS-STARTPTS,afade=t=in:st=0:d=0.04,afade=t=out:st=%.3f:d=0.06", fadeOutStart)

	args = append(args,
		"-i", req.SourcePath,
		"-t", fmt.Sprintf("%.3f", durSec),
		"-vn", "-sn", "-dn",
		"-map", "0:a:"+strconv.Itoa(audioIdx)+"?",
		"-af", af,
		"-c:a", "aac",
		"-ac", "1",
		"-ar", "24000",
		"-b:a", "64k",
		"-movflags", "+faststart",
		"-f", "mp4",
		req.OutputPath,
	)
	return args
}

// ExtractVoiceSample extracts a cached AAC .m4a voice preview clip atomically via a temp sibling file.
func ExtractVoiceSample(ctx context.Context, sup *proc.Supervisor, ffmpegPath string, req VoiceSampleRequest) error {
	if ffmpegPath == "" {
		return errors.New("media: ffmpeg binary not configured")
	}
	if req.SourcePath == "" {
		return errors.New("media: voice sample source path is empty")
	}
	if req.OutputPath == "" {
		return errors.New("media: voice sample output path is empty")
	}

	if err := os.MkdirAll(filepath.Dir(req.OutputPath), 0o755); err != nil {
		return err
	}

	tmpPath := req.OutputPath + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	tmpReq := req
	tmpReq.OutputPath = tmpPath
	if tmpReq.IsHLS && !tmpReq.DisableExtensionPicky {
		tmpReq.DisableExtensionPicky = supportsHLSExtensionPicky(ctx, ffmpegPath)
	}
	args := BuildVoiceSampleArgs(tmpReq)

	var stderrBuf bytes.Buffer
	var runErr error
	if sup != nil {
		gc, err := sup.Start(ctx, ffmpegPath, args, proc.Options{
			Stderr:    &stderrBuf,
			PipeStdin: true,
		})
		if err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("media: start ffmpeg voice sample: %w", err)
		}
		runErr = gc.Wait()
	} else {
		cmd := exec.CommandContext(ctx, ffmpegPath, args...)
		cmd.Stderr = &stderrBuf
		runErr = cmd.Run()
	}

	if runErr != nil {
		_ = os.Remove(tmpPath)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderrBuf.String())
		if msg != "" {
			return fmt.Errorf("media: ffmpeg voice sample failed: %s: %w", msg, runErr)
		}
		return fmt.Errorf("media: ffmpeg voice sample failed: %w", runErr)
	}

	info, err := os.Stat(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("media: voice sample output missing: %w", err)
	}
	if info.Size() < 256 {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("media: voice sample output too small (%d bytes)", info.Size())
	}

	if err := os.Rename(tmpPath, req.OutputPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("media: commit voice sample file: %w", err)
	}
	return nil
}
