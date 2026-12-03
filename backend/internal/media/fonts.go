package media

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

var allowedFontExts = map[string]struct{}{
	".ttf":   {},
	".otf":   {},
	".ttc":   {},
	".woff":  {},
	".woff2": {},
}

// ExtractMKVFonts dumps embedded font attachments from mkvPath into fontsDir
// and returns the sorted filenames present in fontsDir.
func ExtractMKVFonts(ctx context.Context, ffmpegPath, mkvPath, fontsDir string) ([]string, error) {
	if err := os.MkdirAll(fontsDir, 0o755); err != nil {
		return nil, err
	}
	if ffmpegPath == "" {
		return nil, errors.New("media: ffmpeg binary not found")
	}
	absMKV, err := filepath.Abs(mkvPath)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, ffmpegPath, "-y", "-dump_attachment:t", "", "-i", absMKV)
	cmd.Dir = fontsDir
	// ffmpeg exits non-zero if a container has no attachments or skips streams; inspect extracted files anyway.
	_ = cmd.Run()

	return ListFonts(fontsDir)
}

// ExtractSubtitleTrack extracts a subtitle stream (e.g. ASS/SRT) from a video container.
func ExtractSubtitleTrack(ctx context.Context, ffmpegPath, videoPath string, streamIndex int, dstPath string) error {
	if ffmpegPath == "" {
		return errors.New("media: ffmpeg binary not found")
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	mapSpec := "0:s:0"
	if streamIndex >= 0 {
		mapSpec = "0:" + strconvItoa(streamIndex)
	}
	cmd := exec.CommandContext(ctx, ffmpegPath, "-y", "-i", videoPath, "-map", mapSpec, dstPath)
	return cmd.Run()
}

// ListFonts returns sorted font filenames in fontsDir.
func ListFonts(fontsDir string) ([]string, error) {
	entries, err := os.ReadDir(fontsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if _, ok := allowedFontExts[ext]; ok {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
