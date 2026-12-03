package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// TranscodeTier decides whether a local video can be remuxed (Tier 1) or requires transcoding (Tier 2).
type TranscodeTier string

const (
	Tier1Remux     TranscodeTier = "tier1_remux"
	Tier2Transcode TranscodeTier = "tier2_transcode"
)

// ProbeStream describes a single stream inside a media container.
type ProbeStream struct {
	Index         int               `json:"index"`
	CodecType     string            `json:"codec_type"`
	CodecName     string            `json:"codec_name"`
	Profile       string            `json:"profile,omitempty"`
	PixFmt        string            `json:"pix_fmt,omitempty"`
	Width         int               `json:"width,omitempty"`
	Height        int               `json:"height,omitempty"`
	SampleRate    int               `json:"sample_rate,omitempty"`
	Channels      int               `json:"channels,omitempty"`
	RFrameRate    string            `json:"r_frame_rate,omitempty"`
	AvgFrameRate  string            `json:"avg_frame_rate,omitempty"`
	Language      string            `json:"language,omitempty"`
	Title         string            `json:"title,omitempty"`
	Filename      string            `json:"filename,omitempty"`
	MimeType      string            `json:"mimetype,omitempty"`
}

// ProbeResult captures normalized ffprobe inspection output and browser compatibility tiering.
type ProbeResult struct {
	FormatName      string        `json:"format_name"`
	DurationMs      int64         `json:"duration_ms"`
	FPSNum          int64         `json:"fps_num"`
	FPSDen          int64         `json:"fps_den"`
	Tier            TranscodeTier `json:"tier"`
	TierReason      string        `json:"tier_reason"`
	NeedsAudioAAC   bool          `json:"needs_audio_aac"`
	VideoStreamIdx  int           `json:"video_stream_idx"`
	AudioStreams    []ProbeStream `json:"audio_streams"`
	SubtitleStreams []ProbeStream `json:"subtitle_streams"`
	FontAttachments []ProbeStream `json:"font_attachments"`
}

type rawFFProbe struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		Index        int               `json:"index"`
		CodecType    string            `json:"codec_type"`
		CodecName    string            `json:"codec_name"`
		Profile      string            `json:"profile"`
		PixFmt       string            `json:"pix_fmt"`
		Width        int               `json:"width"`
		Height       int               `json:"height"`
		SampleRate   string            `json:"sample_rate"`
		Channels     int               `json:"channels"`
		RFrameRate   string            `json:"r_frame_rate"`
		AvgFrameRate string            `json:"avg_frame_rate"`
		Tags         map[string]string `json:"tags"`
	} `json:"streams"`
}

// Probe runs ffprobe on mediaPath and computes browser playback compatibility.
func Probe(ctx context.Context, ffprobePath, mediaPath string) (*ProbeResult, error) {
	if ffprobePath == "" {
		return nil, errors.New("media: ffprobe binary not found")
	}
	args := []string{
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-show_chapters",
		mediaPath,
	}
	out, err := exec.CommandContext(ctx, ffprobePath, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("media: ffprobe %s: %w", filepath.Base(mediaPath), err)
	}
	return ParseFFProbeJSON(out)
}

// ParseFFProbeJSON parses raw ffprobe JSON into a structured ProbeResult with Tier1/Tier2 decision.
func ParseFFProbeJSON(raw []byte) (*ProbeResult, error) {
	var parsed rawFFProbe
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("media: decode ffprobe json: %w", err)
	}

	res := &ProbeResult{
		FormatName:     parsed.Format.FormatName,
		FPSNum:         24000,
		FPSDen:         1001,
		Tier:           Tier1Remux,
		VideoStreamIdx: -1,
		AudioStreams:    []ProbeStream{},
		SubtitleStreams: []ProbeStream{},
		FontAttachments: []ProbeStream{},
	}

	if durSec, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && durSec > 0 {
		res.DurationMs = int64(math.Round(durSec * 1000.0))
	}

	var videoStream *ProbeStream
	for _, s := range parsed.Streams {
		lang := tagValue(s.Tags, "language", "LANGUAGE")
		title := tagValue(s.Tags, "title", "TITLE")
		filename := tagValue(s.Tags, "filename", "FILENAME")
		mimetype := tagValue(s.Tags, "mimetype", "MIMETYPE")
		sr, _ := strconv.Atoi(s.SampleRate)

		ps := ProbeStream{
			Index:        s.Index,
			CodecType:    s.CodecType,
			CodecName:    strings.ToLower(s.CodecName),
			Profile:      s.Profile,
			PixFmt:       strings.ToLower(s.PixFmt),
			Width:        s.Width,
			Height:       s.Height,
			SampleRate:   sr,
			Channels:     s.Channels,
			RFrameRate:   s.RFrameRate,
			AvgFrameRate: s.AvgFrameRate,
			Language:     lang,
			Title:        title,
			Filename:     filename,
			MimeType:     mimetype,
		}

		switch ps.CodecType {
		case "video":
			if videoStream == nil && ps.CodecName != "mjpeg" && ps.CodecName != "png" {
				copyPS := ps
				videoStream = &copyPS
				res.VideoStreamIdx = ps.Index
			}
		case "audio":
			res.AudioStreams = append(res.AudioStreams, ps)
		case "subtitle":
			res.SubtitleStreams = append(res.SubtitleStreams, ps)
		case "attachment":
			if isFontAttachment(ps.Filename, ps.MimeType) {
				res.FontAttachments = append(res.FontAttachments, ps)
			}
		}
	}

	if videoStream != nil {
		if num, den, ok := parseRationalFPS(videoStream.AvgFrameRate); ok {
			res.FPSNum, res.FPSDen = num, den
		} else if num, den, ok := parseRationalFPS(videoStream.RFrameRate); ok {
			res.FPSNum, res.FPSDen = num, den
		}

		res.Tier, res.TierReason = classifyVideoTier(*videoStream)
	} else {
		res.TierReason = "audio-only or no primary video stream"
	}

	if len(res.AudioStreams) > 0 {
		firstAudio := res.AudioStreams[0].CodecName
		if firstAudio != "aac" && firstAudio != "mp3" && firstAudio != "opus" {
			res.NeedsAudioAAC = true
		}
	}

	return res, nil
}

func classifyVideoTier(v ProbeStream) (TranscodeTier, string) {
	is10Bit := strings.Contains(v.PixFmt, "10le") ||
		strings.Contains(v.PixFmt, "10be") ||
		strings.Contains(v.PixFmt, "12le") ||
		strings.Contains(strings.ToLower(v.Profile), "high 10") ||
		strings.Contains(strings.ToLower(v.Profile), "main 10")

	if is10Bit {
		return Tier2Transcode, fmt.Sprintf("10-bit pixel format (%s / %s) unsupported in browsers", v.CodecName, v.PixFmt)
	}

	switch v.CodecName {
	case "h264":
		return Tier1Remux, "8-bit H.264 supports zero-transcode remux"
	case "vp9", "av1":
		return Tier1Remux, fmt.Sprintf("%s 8-bit supports browser playback/remux", strings.ToUpper(v.CodecName))
	case "hevc", "h265", "mpeg4", "msmpeg4v3", "vc1":
		return Tier2Transcode, fmt.Sprintf("codec %s requires H.264 proxy transcode", v.CodecName)
	default:
		return Tier2Transcode, fmt.Sprintf("codec %s uses safe H.264 transcode", v.CodecName)
	}
}

func parseRationalFPS(raw string) (int64, int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0/0" {
		return 0, 0, false
	}
	numStr, denStr, found := strings.Cut(raw, "/")
	if !found {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || f <= 0 {
			return 0, 0, false
		}
		return int64(math.Round(f * 1000)), 1000, true
	}
	num, err1 := strconv.ParseInt(numStr, 10, 64)
	den, err2 := strconv.ParseInt(denStr, 10, 64)
	if err1 != nil || err2 != nil || num <= 0 || den <= 0 {
		return 0, 0, false
	}
	return num, den, true
}

func isFontAttachment(filename, mimetype string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".ttf", ".otf", ".ttc", ".woff", ".woff2":
		return true
	}
	lowerMime := strings.ToLower(mimetype)
	return strings.Contains(lowerMime, "font") || strings.Contains(lowerMime, "truetype") || strings.Contains(lowerMime, "opentype")
}

func tagValue(tags map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := tags[k]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
