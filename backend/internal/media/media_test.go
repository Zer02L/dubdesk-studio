package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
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
	if got := filterScriptFlagForVersion("ffmpeg version 6.1.1-3ubuntu5"); got != "-filter_complex_script" {
		t.Fatalf("expected -filter_complex_script for FFmpeg 6, got %q", got)
	}
	if got := filterScriptFlagForVersion("ffmpeg version n7.1"); got != "-/filter_complex" {
		t.Fatalf("expected -/filter_complex for FFmpeg 7, got %q", got)
	}
	if got := filterScriptFlagForVersion("ffmpeg version 9.0.2 Copyright (c) 2000-2026"); got != "-/filter_complex" {
		t.Fatalf("expected -/filter_complex for FFmpeg 9, got %q", got)
	}
	if got := filterScriptFlagForVersion("ffmpeg version test"); got != "-filter_complex_script" {
		t.Fatalf("expected fallback -filter_complex_script for unparsable version, got %q", got)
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

func TestRenderQueueWorkDirCleanupAndQueuedCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake ffmpeg test uses /bin/sh")
	}

	tmpDir := t.TempDir()
	fakeFFmpeg := filepath.Join(tmpDir, "ffmpeg")
	script := `#!/bin/sh
if [ "$1" = "-version" ]; then
  echo "ffmpeg version test"
  exit 0
fi
# Sleep briefly during Stage B (-progress pipe:1) so job2 sits in queue and can be cancelled
for arg in "$@"; do
  if [ "$arg" = "pipe:1" ]; then
    sleep 0.25
    printf "out_time_us=1000000\nprogress=end\n"
    exit 0
  fi
done
# Last arg is output path; touch it
for last; do :; done
mkdir -p "$(dirname "$last")"
printf "ok" > "$last"
`
	if err := os.WriteFile(fakeFFmpeg, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	sup := proc.NewSupervisor()
	defer func() {
		_ = sup.Shutdown(context.Background())
	}()
	rq := NewRenderQueue(sup, fakeFFmpeg)

	work1 := filepath.Join(tmpDir, "exports", ".tmp_job1")
	work2 := filepath.Join(tmpDir, "exports", ".tmp_job2")
	work3 := filepath.Join(tmpDir, "exports", ".tmp_job3")
	out1 := filepath.Join(tmpDir, "exports", "out1.mkv")
	out2 := filepath.Join(tmpDir, "exports", "out2.mkv")
	out3 := filepath.Join(tmpDir, "exports", "out3.mkv")

	var mu sync.Mutex
	statuses := make(map[string]string)
	done1 := make(chan struct{})
	done2 := make(chan struct{})
	done3 := make(chan struct{})
	started1 := make(chan struct{})

	var once1 sync.Once
	go func() {
		defer close(done1)
		rq.ExecuteJob(
			context.Background(), "job1", "p1", work1, 1000,
			nil, nil, "", "", "", "", "libx264", out1, "exports/out1.mkv",
			func(ev RenderProgressEvent) {
				mu.Lock()
				statuses[ev.JobID] = ev.Status
				mu.Unlock()
				if ev.Status == "running" {
					once1.Do(func() { close(started1) })
				}
			},
		)
	}()

	<-started1

	// Launch job2 while job1 holds the semaphore, then cancel job2 immediately.
	go func() {
		defer close(done2)
		rq.ExecuteJob(
			context.Background(), "job2", "p1", work2, 1000,
			nil, nil, "", "", "", "", "libx264", out2, "exports/out2.mkv",
			func(ev RenderProgressEvent) {
				mu.Lock()
				statuses[ev.JobID] = ev.Status
				mu.Unlock()
			},
		)
	}()

	// Wait briefly until job2 registers in rq.active, then cancel it while queued.
	deadline := time.Now().Add(time.Second)
	cancelled := false
	for time.Now().Before(deadline) {
		if rq.Cancel("job2") {
			cancelled = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !cancelled {
		t.Fatal("expected job2 to be registered and cancellable while queued")
	}
	<-done2

	// Launch job3; it must acquire the semaphore once job1 finishes.
	go func() {
		defer close(done3)
		rq.ExecuteJob(
			context.Background(), "job3", "p1", work3, 1000,
			nil, nil, "", "", "", "", "libx264", out3, "exports/out3.mkv",
			func(ev RenderProgressEvent) {
				mu.Lock()
				statuses[ev.JobID] = ev.Status
				mu.Unlock()
			},
		)
	}()

	<-done1
	<-done3

	mu.Lock()
	s1, s2, s3 := statuses["job1"], statuses["job2"], statuses["job3"]
	mu.Unlock()

	if s1 != "completed" || s2 != "cancelled" || s3 != "completed" {
		t.Fatalf("unexpected render statuses: job1=%q job2=%q job3=%q", s1, s2, s3)
	}
	for _, wd := range []string{work1, work2, work3} {
		if _, err := os.Stat(wd); !os.IsNotExist(err) {
			t.Fatalf("expected temporary workDir %s to be cleaned up, stat err=%v", wd, err)
		}
	}
}

func requireTestFFmpeg(t *testing.T) (string, string) {
	t.Helper()
	ff, fp := NewDetector("", "").ResolvePaths()
	if ff == "" || fp == "" {
		if os.Getenv("DUBDESK_REQUIRE_FFMPEG") == "1" {
			t.Fatalf("DUBDESK_REQUIRE_FFMPEG=1 but ffmpeg/ffprobe not found (ffmpeg=%q ffprobe=%q)", ff, fp)
		}
		t.Skip("ffmpeg/ffprobe not found; skipping synthetic media integration test")
	}
	return ff, fp
}

func TestSyntheticFFmpegPipeline(t *testing.T) {
	ffmpegPath, ffprobePath := requireTestFFmpeg(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	tmp := t.TempDir()
	mp4Path := filepath.Join(tmp, "source.mp4")
	// Generate 2s synthetic 320x180@24fps MP4 (H.264 + AAC); fall back to mpeg4 if libx264 is unavailable.
	genMP4 := exec.CommandContext(ctx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=duration=2:size=320x180:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
		"-c:a", "aac", "-shortest", mp4Path,
	)
	expectedTier := Tier1Remux
	if out, err := genMP4.CombinedOutput(); err != nil {
		genMP4Fallback := exec.CommandContext(ctx, ffmpegPath,
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc2=duration=2:size=320x180:rate=24",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
			"-c:v", "mpeg4", "-c:a", "aac", "-shortest", mp4Path,
		)
		if out2, err2 := genMP4Fallback.CombinedOutput(); err2 != nil {
			t.Fatalf("failed generating synthetic MP4 (libx264 err=%v: %s; mpeg4 err=%v: %s)", err, string(out), err2, string(out2))
		}
		expectedTier = Tier2Transcode
	}

	// 1. Probe synthetic MP4.
	probeRes, err := Probe(ctx, ffprobePath, mp4Path)
	if err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if probeRes.DurationMs < 1500 || probeRes.DurationMs > 2500 {
		t.Fatalf("expected ~2000ms duration, got %d ms", probeRes.DurationMs)
	}
	if probeRes.VideoStreamIdx < 0 || len(probeRes.AudioStreams) == 0 {
		t.Fatalf("expected video and audio streams in probe result: %+v", probeRes)
	}
	if probeRes.Tier != expectedTier {
		t.Fatalf("expected tier %s, got %s (reason=%s)", expectedTier, probeRes.Tier, probeRes.TierReason)
	}

	// 2. Build synthetic MKV with embedded SRT + TTF font attachment and test extraction.
	srtSrc := filepath.Join(tmp, "sub.srt")
	if err := os.WriteFile(srtSrc, []byte("1\n00:00:00,200 --> 00:00:01,500\nSynthetic cue\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ttfSrc := filepath.Join(tmp, "testfont.ttf")
	if err := os.WriteFile(ttfSrc, []byte("\x00\x01\x00\x00SYNTHETICTTF"), 0o644); err != nil {
		t.Fatal(err)
	}
	mkvPath := filepath.Join(tmp, "source.mkv")
	genMKV := exec.CommandContext(ctx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", mp4Path, "-i", srtSrc,
		"-map", "0", "-map", "1", "-c", "copy", "-c:s", "srt",
		"-attach", ttfSrc, "-metadata:s:t", "mimetype=application/x-truetype-font",
		"-metadata:s:t", "filename=testfont.ttf",
		mkvPath,
	)
	if out, err := genMKV.CombinedOutput(); err != nil {
		t.Fatalf("failed generating synthetic MKV: %v\n%s", err, string(out))
	}

	fontsDir := filepath.Join(tmp, "fonts")
	fonts, err := ExtractMKVFonts(ctx, ffmpegPath, mkvPath, fontsDir)
	if err != nil {
		t.Fatalf("ExtractMKVFonts failed: %v", err)
	}
	if len(fonts) == 0 || fonts[0] != "testfont.ttf" {
		t.Fatalf("expected testfont.ttf extracted from MKV, got %v", fonts)
	}

	extractedSub := filepath.Join(tmp, "extracted.srt")
	if err := ExtractSubtitleTrack(ctx, ffmpegPath, mkvPath, -1, extractedSub); err != nil {
		t.Fatalf("ExtractSubtitleTrack failed: %v", err)
	}
	subBytes, err := os.ReadFile(extractedSub)
	if err != nil || !strings.Contains(string(subBytes), "Synthetic cue") {
		t.Fatalf("expected extracted subtitle to contain 'Synthetic cue', err=%v content=%q", err, string(subBytes))
	}

	// 3. HLS fMP4 segmentation via HLSManager + Supervisor.
	sup := proc.NewSupervisor()
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = sup.Shutdown(sctx)
	}()

	proxyDir := filepath.Join(tmp, "proxy_hls")
	hlsMgr := NewHLSManager(sup, ffmpegPath)
	if err := hlsMgr.StartOrSeek(ctx, HLSRequest{
		ProjectID:     "synth-proj",
		SourcePath:    mp4Path,
		ProxyDir:      proxyDir,
		AudioTrackIdx: 0,
		Tier:          expectedTier,
		HWEncoder:     "libx264",
	}); err != nil {
		t.Fatalf("StartOrSeek failed: %v", err)
	}
	playlistPath := filepath.Join(proxyDir, "playlist.m3u8")
	if err := WaitPlaylistReady(ctx, playlistPath, 10*time.Second); err != nil {
		t.Fatalf("WaitPlaylistReady failed: %v", err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(proxyDir, "init.mp4")); err == nil {
			if segs, _ := filepath.Glob(filepath.Join(proxyDir, "seg_*.m4s")); len(segs) > 0 {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = hlsMgr.Stop("synth-proj")
	if _, err := os.Stat(playlistPath); err != nil {
		t.Fatalf("expected HLS playlist.m3u8 on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proxyDir, "init.mp4")); err != nil {
		t.Fatalf("expected HLS init.mp4 on disk: %v", err)
	}

	// 4. Two-stage RenderQueue (Stage A clip + Stage B sidechain mix onto synthetic MP4).
	voiceWav := filepath.Join(tmp, "voice.wav")
	genWav := exec.CommandContext(ctx, ffmpegPath,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "sine=frequency=330:sample_rate=48000:duration=1",
		"-ac", "1", "-c:a", "pcm_s16le", voiceWav,
	)
	if out, err := genWav.CombinedOutput(); err != nil {
		t.Fatalf("failed generating synthetic WAV: %v\n%s", err, string(out))
	}

	rq := NewRenderQueue(sup, ffmpegPath)
	renderWork := filepath.Join(tmp, "render_work")
	renderOut := filepath.Join(tmp, "exports", "dubbed.mkv")
	var lastEv RenderProgressEvent
	rq.ExecuteJob(
		ctx,
		"synth-job",
		"synth-proj",
		renderWork,
		2000,
		[]RenderClip{{ActorID: "actor-1", FilePath: voiceWav, PositionMs: 200, LengthMs: 900, Volume: 1.0}},
		map[string]float64{"actor-1": 1.0},
		mp4Path,
		"",
		"",
		"",
		"libx264",
		renderOut,
		"exports/dubbed.mkv",
		func(ev RenderProgressEvent) {
			lastEv = ev
		},
	)
	if lastEv.Status != "completed" {
		t.Fatalf("expected synthetic render job completed, got status=%q err=%q", lastEv.Status, lastEv.ErrorText)
	}
	renderedProbe, err := Probe(ctx, ffprobePath, renderOut)
	if err != nil {
		t.Fatalf("Probe on rendered output failed: %v", err)
	}
	if renderedProbe.VideoStreamIdx < 0 || len(renderedProbe.AudioStreams) == 0 {
		t.Fatalf("expected valid video and audio streams in rendered output: %+v", renderedProbe)
	}

	// 5. Voice sample extraction (.m4a mono AAC with asetpts + afade).
	sampleOut := filepath.Join(tmp, "voice_samples", "sample_0.m4a")
	if err := ExtractVoiceSample(ctx, sup, ffmpegPath, VoiceSampleRequest{
		SourcePath:    mp4Path,
		OutputPath:    sampleOut,
		StartMs:       200,
		DurationMs:    1200,
		AudioTrackIdx: 0,
	}); err != nil {
		t.Fatalf("ExtractVoiceSample failed: %v", err)
	}
	sampleInfo, err := os.Stat(sampleOut)
	if err != nil || sampleInfo.Size() < 256 {
		t.Fatalf("expected valid .m4a sample >= 256 bytes, err=%v info=%v", err, sampleInfo)
	}
	sampleProbe, err := Probe(ctx, ffprobePath, sampleOut)
	if err != nil {
		t.Fatalf("Probe on voice sample failed: %v", err)
	}
	if len(sampleProbe.AudioStreams) != 1 || sampleProbe.AudioStreams[0].CodecName != "aac" {
		t.Fatalf("expected 1 aac audio stream in voice sample, got %+v", sampleProbe.AudioStreams)
	}
}

func TestBuildHLSArgsTargetHeights(t *testing.T) {
	remux := BuildHLSArgs(HLSRequest{SourcePath: "in.mp4", ProxyDir: "/tmp/hls", Tier: Tier1Remux, TargetHeight: 0})
	if !containsPair(remux, "-c:v", "copy") {
		t.Fatalf("expected remux copy when TargetHeight=0, got %v", remux)
	}

	for _, tc := range []struct {
		height int
		scale  string
		br     string
	}{
		{1080, `scale=-2:min(ih\,1080)`, "3500k"},
		{720, `scale=-2:min(ih\,720)`, "1800k"},
		{480, `scale=-2:min(ih\,480)`, "900k"},
	} {
		args := BuildHLSArgs(HLSRequest{SourcePath: "in.mp4", ProxyDir: "/tmp/hls", Tier: Tier1Remux, TargetHeight: tc.height})
		if containsPair(args, "-c:v", "copy") {
			t.Fatalf("expected transcode for TargetHeight=%d, got %v", tc.height, args)
		}
		if !containsPair(args, "-vf", tc.scale) || !containsPair(args, "-b:v", tc.br) {
			t.Fatalf("expected -vf %s and -b:v %s for TargetHeight=%d, got %v", tc.scale, tc.br, tc.height, args)
		}
	}
}

func TestSelectOriginalAudioStreamIndex(t *testing.T) {
	if got := SelectOriginalAudioStreamIndex(nil, "anime", 2); got != 2 {
		t.Fatalf("expected fallback index 2 for empty streams, got %d", got)
	}
	if got := SelectOriginalAudioStreamIndex([]ProbeStream{{Language: "rus"}}, "anime", 0); got != 0 {
		t.Fatalf("expected index 0 for single stream, got %d", got)
	}
	animeStreams := []ProbeStream{
		{Index: 1, Language: "rus", Title: "AniLibria"},
		{Index: 2, Language: "jpn", Title: "Original"},
		{Index: 3, Language: "jpn", Title: "Director Commentary"},
	}
	if got := SelectOriginalAudioStreamIndex(animeStreams, "anime", 0); got != 1 {
		t.Fatalf("expected jpn original ordinal 1, got %d", got)
	}
	untaggedStreams := []ProbeStream{
		{Index: 1, Title: "AniLibria"},
		{Index: 2, Title: "Original"},
	}
	if got := SelectOriginalAudioStreamIndex(untaggedStreams, "anime", 0); got != 1 {
		t.Fatalf("expected untagged original ordinal 1 over AniLibria, got %d", got)
	}
	seriesStreams := []ProbeStream{
		{Index: 1, Language: "rus", Title: "Дубляж"},
		{Index: 2, Language: "eng", Title: "Audio Description"},
		{Index: 3, Language: "eng", Title: "English 5.1"},
	}
	if got := SelectOriginalAudioStreamIndex(seriesStreams, "series", 0); got != 2 {
		t.Fatalf("expected series eng ordinal 2 over rus dub and AD, got %d", got)
	}
}

func TestBuildVoiceSampleArgs(t *testing.T) {
	loopbackArgs := BuildVoiceSampleArgs(VoiceSampleRequest{
		SourcePath:            "http://127.0.0.1:43210/api/proxy/media?mode=stream&track=audio&url=https%3A%2F%2Fold.tut-video.net%2F1080.mpd",
		OutputPath:            "/tmp/out.m4a",
		StartMs:               12500,
		DurationMs:            3500,
		AudioTrackIdx:         1,
		UserAgent:             "IgnoredUA/1.0",
		Referer:               "https://ignored.test/",
		IsHLS:                 true,
		DisableExtensionPicky: true,
	})
	if !containsPair(loopbackArgs, "-f", "hls") || !containsPair(loopbackArgs, "-extension_picky", "0") {
		t.Fatalf("expected -f hls and -extension_picky 0 for proxied HLS: %v", loopbackArgs)
	}
	if containsPair(loopbackArgs, "-reconnect", "1") || containsPair(loopbackArgs, "-user_agent", "IgnoredUA/1.0") || containsPair(loopbackArgs, "-headers", "Referer: https://ignored.test/\r\n") {
		t.Fatalf("did not expect -reconnect/-user_agent/-headers on loopback proxy URL: %v", loopbackArgs)
	}
	if !containsPair(loopbackArgs, "-map", "0:a:1?") {
		t.Fatalf("expected -map 0:a:1?: %v", loopbackArgs)
	}
	ssIdx, inIdx := -1, -1
	for i, a := range loopbackArgs {
		if a == "-ss" {
			ssIdx = i
		}
		if a == "-i" {
			inIdx = i
		}
	}
	if ssIdx < 0 || inIdx < 0 || ssIdx >= inIdx {
		t.Fatalf("expected -ss before -i: %v", loopbackArgs)
	}
	joined := strings.Join(loopbackArgs, " ")
	if !strings.Contains(joined, "asetpts=PTS-STARTPTS") || !strings.Contains(joined, "afade=t=in") {
		t.Fatalf("expected asetpts and afade in args: %v", loopbackArgs)
	}

	directArgs := BuildVoiceSampleArgs(VoiceSampleRequest{
		SourcePath: "https://cdn.example.test/video.mp4",
		OutputPath: "/tmp/out.m4a",
		StartMs:    2000,
		DurationMs: 3000,
		UserAgent:  "TestUA/1.0",
		Referer:    "https://example.test/",
	})
	if !containsPair(directArgs, "-user_agent", "TestUA/1.0") ||
		!containsPair(directArgs, "-headers", "Referer: https://example.test/\r\n") ||
		!containsPair(directArgs, "-reconnect", "1") {
		t.Fatalf("expected -user_agent/-headers/-reconnect for direct HTTPS MP4: %v", directArgs)
	}
	if containsPair(directArgs, "-extension_picky", "0") {
		t.Fatalf("must not pass -extension_picky for non-HLS MP4: %v", directArgs)
	}
}
