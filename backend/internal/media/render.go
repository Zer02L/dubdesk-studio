package media

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
)

const MaxBatchInputs = 25

// RenderClip represents one audio clip/take belonging to an actor track.
type RenderClip struct {
	ActorID    string
	FilePath   string
	PositionMs int64
	LengthMs   int64
	OffsetMs   int64
	Volume     float64
}

// StageABatch describes one FFmpeg batch invocation (<=25 inputs) writing via -filter_complex_script.
type StageABatch struct {
	ActorID      string
	BatchIndex   int
	Inputs       []string
	FilterScript string
	OutputPath   string
}

// ActorStemInput describes a mixed per-actor intermediate WAV fed into Stage B.
type ActorStemInput struct {
	ActorID  string
	FilePath string
	Volume   float64
}

// StageBPlan describes the final FFmpeg command combining actor stems + M&E sidechain ducking + video + ASS hardsub.
type StageBPlan struct {
	Inputs       []string
	FilterScript string
	HasVideo     bool
	HasME        bool
	HWEncoder    string
	OutputPath   string
}

// BuildStageAPlans groups clips per actor and splits them into batches of <= 25 inputs
// to stay well below Windows CreateProcess command-line and file descriptor limits.
func BuildStageAPlans(clips []RenderClip, workDir string) []StageABatch {
	byActor := make(map[string][]RenderClip)
	var actorOrder []string
	for _, c := range clips {
		if c.FilePath == "" {
			continue
		}
		if _, ok := byActor[c.ActorID]; !ok {
			actorOrder = append(actorOrder, c.ActorID)
		}
		byActor[c.ActorID] = append(byActor[c.ActorID], c)
	}

	var batches []StageABatch
	for _, actorID := range actorOrder {
		actorClips := byActor[actorID]
		for start := 0; start < len(actorClips); start += MaxBatchInputs {
			end := min(len(actorClips), start+MaxBatchInputs)
			slice := actorClips[start:end]
			batchIdx := start / MaxBatchInputs

			inputs := make([]string, len(slice))
			var filter strings.Builder
			var mixLabels []string

			for i, cl := range slice {
				inputs[i] = cl.FilePath
				durSec := float64(max(100, cl.LengthMs)) / 1000.0
				offSec := float64(max(0, cl.OffsetMs)) / 1000.0
				delayMs := max(0, cl.PositionMs)
				vol := cl.Volume
				if vol <= 0 {
					vol = 1.0
				}
				fadeOutStart := math.Max(0, durSec-0.015)

				fmt.Fprintf(
					&filter,
					"[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,atrim=start=%.3f:duration=%.3f,asetpts=PTS-STARTPTS,volume=%.3f,afade=t=in:st=0:d=0.015,afade=t=out:st=%.3f:d=0.015,adelay=%d|%d[c%d];\n",
					i, offSec, durSec, vol, fadeOutStart, delayMs, delayMs, i,
				)
				mixLabels = append(mixLabels, fmt.Sprintf("[c%d]", i))
			}

			if len(mixLabels) == 1 {
				fmt.Fprintf(&filter, "%sanull[out]\n", mixLabels[0])
			} else {
				fmt.Fprintf(&filter, "%samix=inputs=%d:normalize=0:dropout_transition=0[out]\n", strings.Join(mixLabels, ""), len(mixLabels))
			}

			outPath := filepath.Join(workDir, fmt.Sprintf("stage_a_%s_%03d.wav", sanitizeFileToken(actorID), batchIdx))
			batches = append(batches, StageABatch{
				ActorID:      actorID,
				BatchIndex:   batchIdx,
				Inputs:       inputs,
				FilterScript: filter.String(),
				OutputPath:   outPath,
			})
		}
	}
	return batches
}

// BuildStageBPlan builds the Stage B filter script combining actor intermediate stems into dub_bus,
// applying sidechaincompress ducking on M&E/original audio, and optionally burning ASS subtitles.
func BuildStageBPlan(
	videoPath string,
	meAudioPath string,
	actorStems []ActorStemInput,
	assPath string,
	fontsDir string,
	hwEncoder string,
	outputPath string,
) StageBPlan {
	var inputs []string
	var filter strings.Builder

	videoIdx := -1
	if videoPath != "" {
		videoIdx = len(inputs)
		inputs = append(inputs, videoPath)
	}

	meIdx := -1
	if meAudioPath != "" {
		meIdx = len(inputs)
		inputs = append(inputs, meAudioPath)
	}

	var actorLabels []string
	for _, st := range actorStems {
		if st.FilePath == "" {
			continue
		}
		idx := len(inputs)
		inputs = append(inputs, st.FilePath)
		vol := st.Volume
		if vol <= 0 {
			vol = 1.0
		}
		lbl := fmt.Sprintf("[a%d]", idx)
		fmt.Fprintf(&filter, "[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,volume=%.3f%s;\n", idx, vol, lbl)
		actorLabels = append(actorLabels, lbl)
	}

	hasDub := len(actorLabels) > 0
	if hasDub {
		if len(actorLabels) == 1 {
			fmt.Fprintf(&filter, "%sasplit=2[dub_sc][dub_mix];\n", actorLabels[0])
		} else {
			fmt.Fprintf(&filter, "%samix=inputs=%d:normalize=0:dropout_transition=0,asplit=2[dub_sc][dub_mix];\n", strings.Join(actorLabels, ""), len(actorLabels))
		}
	}

	// Select sidechain base: explicit M&E track if provided, otherwise video audio stream.
	baseAudioExpr := ""
	if meIdx >= 0 {
		baseAudioExpr = fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo[base_a];\n", meIdx)
	} else if videoIdx >= 0 {
		baseAudioExpr = fmt.Sprintf("[%d:a]aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo[base_a];\n", videoIdx)
	}

	switch {
	case baseAudioExpr != "" && hasDub:
		filter.WriteString(baseAudioExpr)
		filter.WriteString("[base_a][dub_sc]sidechaincompress=threshold=0.02:ratio=4:attack=25:release=250:makeup=1[ducked_bg];\n")
		filter.WriteString("[ducked_bg][dub_mix]amix=inputs=2:normalize=0:dropout_transition=0[aout];\n")
	case hasDub:
		filter.WriteString("[dub_mix]anull[aout];\n")
	case baseAudioExpr != "":
		filter.WriteString(strings.ReplaceAll(baseAudioExpr, "[base_a]", "[aout]"))
	}

	if videoIdx >= 0 && assPath != "" {
		escAss := escapeFFmpegFilterPath(assPath)
		if fontsDir != "" {
			escFonts := escapeFFmpegFilterPath(fontsDir)
			fmt.Fprintf(&filter, "[%d:v]ass='%s':fontsdir='%s'[vout]\n", videoIdx, escAss, escFonts)
		} else {
			fmt.Fprintf(&filter, "[%d:v]ass='%s'[vout]\n", videoIdx, escAss)
		}
	}

	if hwEncoder == "" {
		hwEncoder = "libx264"
	}

	return StageBPlan{
		Inputs:       inputs,
		FilterScript: filter.String(),
		HasVideo:     videoIdx >= 0,
		HasME:        meIdx >= 0 || videoIdx >= 0,
		HWEncoder:    hwEncoder,
		OutputPath:   outputPath,
	}
}

// BuildFilterScriptArgs builds ffmpeg CLI flags pointing at scriptPath via -filter_complex_script.
func (b StageABatch) CommandArgs(scriptPath string) []string {
	return b.commandArgs(scriptPath, "-filter_complex_script")
}

func (b StageABatch) commandArgs(scriptPath, filterFlag string) []string {
	if filterFlag == "" {
		filterFlag = "-filter_complex_script"
	}
	args := make([]string, 0, 4+2*len(b.Inputs)+11)
	args = append(args, "-y", "-hide_banner", "-loglevel", "warning")
	for _, in := range b.Inputs {
		args = append(args, "-i", in)
	}
	args = append(args,
		filterFlag, scriptPath,
		"-map", "[out]",
		"-ar", "48000", "-ac", "2", "-c:a", "pcm_s16le",
		b.OutputPath,
	)
	return args
}

// CommandArgs builds ffmpeg CLI flags for Stage B using -filter_complex_script and -progress pipe:1.
func (p StageBPlan) CommandArgs(scriptPath string, hasHardsub bool) []string {
	return p.commandArgs(scriptPath, hasHardsub, "-filter_complex_script")
}

func (p StageBPlan) commandArgs(scriptPath string, hasHardsub bool, filterFlag string) []string {
	if filterFlag == "" {
		filterFlag = "-filter_complex_script"
	}
	var args []string
	args = append(args, "-y", "-hide_banner", "-loglevel", "warning", "-progress", "pipe:1")
	for _, in := range p.Inputs {
		args = append(args, "-i", in)
	}
	if p.FilterScript != "" {
		args = append(args, filterFlag, scriptPath)
	}
	if p.HasVideo {
		if hasHardsub {
			args = append(args, "-map", "[vout]")
			enc := p.HWEncoder
			if enc == "" {
				enc = "libx264"
			}
			args = append(args, "-c:v", enc)
			if enc == "libx264" {
				args = append(args, "-preset", "veryfast", "-crf", "20", "-pix_fmt", "yuv420p")
			} else {
				args = append(args, "-pix_fmt", "yuv420p", "-b:v", "5000k")
			}
		} else {
			args = append(args, "-map", "0:v:0", "-c:v", "copy")
		}
	}
	if strings.Contains(p.FilterScript, "[aout]") {
		args = append(args, "-map", "[aout]", "-c:a", "aac", "-b:a", "256k")
	}
	args = append(args, p.OutputPath)
	return args
}

// ProgressUpdate represents parsed output from FFmpeg `-progress pipe:1`.
type ProgressUpdate struct {
	OutTimeMs int64
	Done      bool
}

// ParseProgressStream reads FFmpeg `-progress pipe:1` lines and emits ProgressUpdates.
func ParseProgressStream(r io.Reader, onUpdate func(ProgressUpdate)) error {
	scanner := bufio.NewScanner(r)
	var cur ProgressUpdate
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "out_time_us":
			if us, err := strconv.ParseInt(val, 10, 64); err == nil && us >= 0 {
				cur.OutTimeMs = us / 1000
			}
		case "out_time_ms":
			// ffmpeg emits microseconds in out_time_ms on some builds too, prefer out_time_us when present.
			if cur.OutTimeMs == 0 {
				if us, err := strconv.ParseInt(val, 10, 64); err == nil && us >= 0 {
					cur.OutTimeMs = us / 1000
				}
			}
		case "progress":
			cur.Done = (val == "end")
			if onUpdate != nil {
				onUpdate(cur)
			}
			cur = ProgressUpdate{}
		}
	}
	return scanner.Err()
}

// RenderProgressEvent is sent to callbacks / WebSocket room throttled <= 4 Hz.
type RenderProgressEvent struct {
	JobID         string  `json:"job_id"`
	ProjectID     string  `json:"project_id"`
	Status        string  `json:"status"`
	Progress      float64 `json:"progress"`
	OutputRelPath string  `json:"output_rel_path,omitempty"`
	ErrorText     string  `json:"error_text,omitempty"`
}

// RenderQueue manages asynchronous two-stage FFmpeg render jobs with bounded concurrency.
type RenderQueue struct {
	sup          *proc.Supervisor
	ffmpegPath   string
	ffmpegPathFn func() string
	sem          chan struct{}

	mu             sync.Mutex
	active         map[string]context.CancelFunc
	cachedFlagPath string
	cachedFlag     string
}

// NewRenderQueue creates a RenderQueue with serialized FFmpeg render concurrency (1 concurrent render).
func NewRenderQueue(sup *proc.Supervisor, ffmpegPath string) *RenderQueue {
	return &RenderQueue{
		sup:        sup,
		ffmpegPath: ffmpegPath,
		sem:        make(chan struct{}, 1),
		active:     make(map[string]context.CancelFunc),
	}
}

// SetFFmpegPathResolver configures a dynamic callback for resolving the current ffmpeg binary path.
func (q *RenderQueue) SetFFmpegPathResolver(fn func() string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ffmpegPathFn = fn
}

func (q *RenderQueue) currentFFmpegPath() string {
	q.mu.Lock()
	fn := q.ffmpegPathFn
	fallback := q.ffmpegPath
	q.mu.Unlock()
	if fn != nil {
		if p := fn(); p != "" {
			return p
		}
	}
	return fallback
}

func parseFFmpegMajorVersion(versionLine string) int {
	const prefix = "ffmpeg version "
	idx := strings.Index(strings.ToLower(versionLine), prefix)
	if idx < 0 {
		return 0
	}
	rest := strings.TrimSpace(versionLine[idx+len(prefix):])
	rest = strings.TrimLeft(rest, "nvNV")
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	major, err := strconv.Atoi(rest[:end])
	if err != nil {
		return 0
	}
	return major
}

func filterScriptFlagForVersion(versionLine string) string {
	if parseFFmpegMajorVersion(versionLine) >= 7 {
		return "-/filter_complex"
	}
	return "-filter_complex_script"
}

func (q *RenderQueue) filterScriptFlag(ctx context.Context, ffmpegPath string) string {
	q.mu.Lock()
	if q.cachedFlagPath == ffmpegPath && q.cachedFlag != "" {
		flag := q.cachedFlag
		q.mu.Unlock()
		return flag
	}
	q.mu.Unlock()

	flag := filterScriptFlagForVersion(probeVersion(ctx, ffmpegPath))
	q.mu.Lock()
	q.cachedFlagPath = ffmpegPath
	q.cachedFlag = flag
	q.mu.Unlock()
	return flag
}

// ExecuteJob runs Stage A batches followed by Stage B render using temporary filter_script.txt files.
func (q *RenderQueue) ExecuteJob(
	parentCtx context.Context,
	jobID string,
	projectID string,
	workDir string,
	totalDurationMs int64,
	clips []RenderClip,
	actorVolumes map[string]float64,
	videoPath string,
	meAudioPath string,
	assPath string,
	fontsDir string,
	hwEncoder string,
	outputPath string,
	outputRelPath string,
	onProgress func(RenderProgressEvent),
) {
	ctx, cancel := context.WithCancel(parentCtx)
	q.mu.Lock()
	q.active[jobID] = cancel
	q.mu.Unlock()

	defer func() {
		cancel()
		q.mu.Lock()
		delete(q.active, jobID)
		q.mu.Unlock()
	}()

	if q.sem != nil {
		select {
		case q.sem <- struct{}{}:
			defer func() { <-q.sem }()
		case <-ctx.Done():
			if onProgress != nil {
				onProgress(RenderProgressEvent{
					JobID:     jobID,
					ProjectID: projectID,
					Status:    "cancelled",
					ErrorText: ctx.Err().Error(),
				})
			}
			return
		}
	}

	ffmpegPath := q.currentFFmpegPath()
	if ffmpegPath == "" {
		if onProgress != nil {
			onProgress(RenderProgressEvent{
				JobID:     jobID,
				ProjectID: projectID,
				Status:    "failed",
				ErrorText: "FFmpeg не найден: установите ffmpeg для запуска рендера",
			})
		}
		return
	}

	if err := os.MkdirAll(workDir, 0o755); err != nil {
		if onProgress != nil {
			onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "failed", ErrorText: err.Error()})
		}
		return
	}
	if workDir != "" {
		defer func() { _ = os.RemoveAll(workDir) }()
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		if onProgress != nil {
			onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "failed", ErrorText: err.Error()})
		}
		return
	}

	if onProgress != nil {
		onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "running", Progress: 0.02})
	}

	filterFlag := q.filterScriptFlag(ctx, ffmpegPath)

	// Stage A: per-actor <=25-clip batches
	batches := BuildStageAPlans(clips, workDir)
	actorBatchFiles := make(map[string][]string)
	for i, batch := range batches {
		scriptPath := filepath.Join(workDir, fmt.Sprintf("stage_a_%s_%03d.txt", sanitizeFileToken(batch.ActorID), batch.BatchIndex))
		if err := os.WriteFile(scriptPath, []byte(batch.FilterScript), 0o644); err != nil {
			if onProgress != nil {
				onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "failed", ErrorText: err.Error()})
			}
			return
		}
		gc, err := q.sup.Start(ctx, ffmpegPath, batch.commandArgs(scriptPath, filterFlag), proc.Options{PipeStdin: true})
		if err != nil {
			if onProgress != nil {
				onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "failed", ErrorText: err.Error()})
			}
			return
		}
		if err := gc.Wait(); err != nil {
			status := "failed"
			if errors.Is(ctx.Err(), context.Canceled) {
				status = "cancelled"
			}
			if onProgress != nil {
				onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: status, ErrorText: err.Error()})
			}
			return
		}
		actorBatchFiles[batch.ActorID] = append(actorBatchFiles[batch.ActorID], batch.OutputPath)
		if onProgress != nil {
			pct := 0.05 + 0.30*float64(i+1)/float64(max(1, len(batches)))
			onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "running", Progress: pct})
		}
	}

	var stageBInputs []ActorStemInput
	for actorID, files := range actorBatchFiles {
		vol := actorVolumes[actorID]
		if vol <= 0 {
			vol = 1.0
		}
		for _, f := range files {
			stageBInputs = append(stageBInputs, ActorStemInput{ActorID: actorID, FilePath: f, Volume: vol})
		}
	}

	// Stage B: final mix + sidechaincompress + optional ASS hardsub
	plan := BuildStageBPlan(videoPath, meAudioPath, stageBInputs, assPath, fontsDir, hwEncoder, outputPath)
	scriptBPath := filepath.Join(workDir, "stage_b_filter_script.txt")
	if plan.FilterScript != "" {
		if err := os.WriteFile(scriptBPath, []byte(plan.FilterScript), 0o644); err != nil {
			if onProgress != nil {
				onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "failed", ErrorText: err.Error()})
			}
			return
		}
	}

	pr, pw := io.Pipe()
	gc, err := q.sup.Start(ctx, ffmpegPath, plan.commandArgs(scriptBPath, assPath != "", filterFlag), proc.Options{
		PipeStdin: true,
		Stdout:    pw,
	})
	if err != nil {
		_ = pw.Close()
		_ = pr.Close()
		if onProgress != nil {
			onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "failed", ErrorText: err.Error()})
		}
		return
	}

	parseDone := make(chan struct{})
	go func() {
		defer close(parseDone)
		lastEmit := time.Time{}
		_ = ParseProgressStream(pr, func(up ProgressUpdate) {
			now := time.Now()
			if !up.Done && now.Sub(lastEmit) < 250*time.Millisecond {
				return
			}
			lastEmit = now
			pct := 0.99
			if totalDurationMs > 0 {
				pct = 0.35 + 0.64*math.Min(1.0, float64(up.OutTimeMs)/float64(totalDurationMs))
			}
			if onProgress != nil {
				onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: "running", Progress: pct})
			}
		})
	}()

	waitErr := gc.Wait()
	_ = pw.Close()
	<-parseDone

	if waitErr != nil {
		status := "failed"
		if errors.Is(ctx.Err(), context.Canceled) {
			status = "cancelled"
		}
		if onProgress != nil {
			onProgress(RenderProgressEvent{JobID: jobID, ProjectID: projectID, Status: status, ErrorText: waitErr.Error()})
		}
		return
	}

	if onProgress != nil {
		onProgress(RenderProgressEvent{
			JobID:         jobID,
			ProjectID:     projectID,
			Status:        "completed",
			Progress:      1.0,
			OutputRelPath: outputRelPath,
		})
	}
}

// Cancel stops an active render job.
func (q *RenderQueue) Cancel(jobID string) bool {
	q.mu.Lock()
	cancel, ok := q.active[jobID]
	q.mu.Unlock()
	if ok && cancel != nil {
		cancel()
		return true
	}
	return false
}

func escapeFFmpegFilterPath(p string) string {
	s := filepath.ToSlash(p)
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `:`, `\:`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

func sanitizeFileToken(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}
