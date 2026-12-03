package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFFProbeJSONTierDecision(t *testing.T) {
	hevc10Bit := []byte(`{
		"format": {"format_name": "matroska,webm", "duration": "1420.500"},
		"streams": [
			{
				"index": 0, "codec_type": "video", "codec_name": "hevc",
				"profile": "Main 10", "pix_fmt": "yuv420p10le",
				"width": 1920, "height": 1080, "avg_frame_rate": "24000/1001"
			},
			{
				"index": 1, "codec_type": "audio", "codec_name": "flac",
				"sample_rate": "48000", "channels": 2, "tags": {"language": "jpn", "title": "Original"}
			},
			{
				"index": 2, "codec_type": "attachment", "codec_name": "ttf",
				"tags": {"filename": "Montserrat-Bold.ttf", "mimetype": "application/x-truetype-font"}
			}
		]
	}`)

	res, err := ParseFFProbeJSON(hevc10Bit)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tier != Tier2Transcode {
		t.Fatalf("expected Tier2Transcode for 10-bit HEVC, got %s", res.Tier)
	}
	if res.FPSNum != 24000 || res.FPSDen != 1001 {
		t.Fatalf("expected 24000/1001 FPS, got %d/%d", res.FPSNum, res.FPSDen)
	}
	if !res.NeedsAudioAAC || len(res.FontAttachments) != 1 {
		t.Fatalf("expected NeedsAudioAAC=true and 1 font attachment, got %+v", res)
	}

	h2648Bit := []byte(`{
		"format": {"format_name": "matroska,webm", "duration": "60.0"},
		"streams": [
			{
				"index": 0, "codec_type": "video", "codec_name": "h264",
				"profile": "High", "pix_fmt": "yuv420p",
				"width": 1920, "height": 1080, "avg_frame_rate": "24/1"
			},
			{
				"index": 1, "codec_type": "audio", "codec_name": "aac", "sample_rate": "48000", "channels": 2
			}
		]
	}`)
	res2, err := ParseFFProbeJSON(h2648Bit)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Tier != Tier1Remux || res2.NeedsAudioAAC {
		t.Fatalf("expected Tier1Remux for 8-bit H.264 + AAC, got %+v", res2)
	}
}

func TestTwoStageRenderBatchingAndFilterScript(t *testing.T) {
	clips := make([]RenderClip, 100)
	for i := range clips {
		clips[i] = RenderClip{
			ActorID:    "actor-1",
			FilePath:   fmt.Sprintf("stems/take_%03d.wav", i),
			PositionMs: int64(i * 1500),
			LengthMs:   1200,
			Volume:     1.0,
		}
	}

	batches := BuildStageAPlans(clips, t.TempDir())
	if len(batches) != 4 {
		t.Fatalf("expected 4 batches of <=25 clips for 100 clips, got %d", len(batches))
	}
	for _, b := range batches {
		if len(b.Inputs) > MaxBatchInputs {
			t.Fatalf("batch exceeded %d inputs: %d", MaxBatchInputs, len(b.Inputs))
		}
		if !strings.Contains(b.FilterScript, "afade=t=in") || !strings.Contains(b.FilterScript, "adelay=") {
			t.Fatalf("missing afade/adelay in Stage A filter script:\n%s", b.FilterScript)
		}
		args := b.CommandArgs("/tmp/script.txt")
		if !containsPair(args, "-filter_complex_script", "/tmp/script.txt") {
			t.Fatalf("expected -filter_complex_script flag in Stage A args: %v", args)
		}
	}

	plan := BuildStageBPlan(
		"media/source.mkv",
		"media/me_instrumental.flac",
		[]ActorStemInput{{ActorID: "actor-1", FilePath: "/tmp/stage_a_actor-1_000.wav", Volume: 1.1}},
		"subtitles/working.ass",
		"subtitles/fonts",
		"libx264",
		"exports/dubbed.mkv",
	)
	if !strings.Contains(plan.FilterScript, "sidechaincompress") {
		t.Fatalf("expected sidechaincompress in Stage B script:\n%s", plan.FilterScript)
	}
	if !strings.Contains(plan.FilterScript, "ass='subtitles/working.ass':fontsdir='subtitles/fonts'") {
		t.Fatalf("expected libass hardsub with fontsdir in Stage B script:\n%s", plan.FilterScript)
	}
	bArgs := plan.CommandArgs("/tmp/stage_b.txt", true)
	if !containsPair(bArgs, "-filter_complex_script", "/tmp/stage_b.txt") || !containsPair(bArgs, "-progress", "pipe:1") {
		t.Fatalf("unexpected Stage B command args: %v", bArgs)
	}
}

func TestParseProgressStream(t *testing.T) {
	input := "frame=120\nout_time_us=5000000\nprogress=continue\nout_time_us=12500000\nprogress=end\n"
	var updates []ProgressUpdate
	if err := ParseProgressStream(strings.NewReader(input), func(u ProgressUpdate) {
		updates = append(updates, u)
	}); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 2 || updates[0].OutTimeMs != 5000 || updates[0].Done || !updates[1].Done || updates[1].OutTimeMs != 12500 {
		t.Fatalf("unexpected parsed progress updates: %+v", updates)
	}
}

func TestDetectorSiblingAndDirectoryAndConfigure(t *testing.T) {
	binDir := t.TempDir()
	ffExe := filepath.Join(binDir, binName("ffmpeg"))
	fpExe := filepath.Join(binDir, binName("ffprobe"))
	if err := os.WriteFile(ffExe, []byte("#!/bin/sh\necho 'ffmpeg version test'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fpExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Passing only ffmpeg binary path finds sibling ffprobe automatically.
	d1 := NewDetector(ffExe, "")
	st1 := d1.Detect(context.Background())
	if !st1.Available || st1.FFmpegPath != ffExe || st1.FFprobePath != fpExe || st1.Source != "flag" {
		t.Fatalf("expected sibling ffprobe to be auto-detected, got %+v", st1)
	}

	// 2. Passing directory to --ffmpeg-path resolves both binaries inside directory.
	d2 := NewDetector(binDir, "")
	st2 := d2.Detect(context.Background())
	if !st2.Available || st2.FFmpegPath != ffExe || st2.FFprobePath != fpExe {
		t.Fatalf("expected directory candidate to resolve ffmpeg & ffprobe, got %+v", st2)
	}

	// 3. Configure persists settings.json into dataDir and reloads on a fresh Detector.
	dataDir := t.TempDir()
	d3 := NewDetector("", "")
	d3.SetDataDir(dataDir)
	st3 := d3.Configure(context.Background(), binDir, "", false)
	if !st3.Available || st3.FFmpegPath != ffExe || st3.FFprobePath != fpExe || st3.Source != "settings" {
		t.Fatalf("expected Configure to persist and resolve settings, got %+v", st3)
	}

	d4 := NewDetector("", "")
	d4.SetDataDir(dataDir)
	st4 := d4.Detect(context.Background())
	if !st4.Available || st4.FFmpegPath != ffExe || st4.FFprobePath != fpExe || st4.Source != "settings" {
		t.Fatalf("expected fresh detector to reload settings.json, got %+v", st4)
	}
}

func containsPair(args []string, key, val string) bool {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == key && args[i+1] == val {
			return true
		}
	}
	return false
}
