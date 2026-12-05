package audio

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
)

// ChunkKey uniquely identifies an uploaded Double-Ender audio chunk.
type ChunkKey struct {
	ProjectFolder string
	SessionID     string
	ActorID       string
	SeqNo         int64
}

// ChunkMeta carries timing and capture metadata accompanying each 2-second PCM chunk.
type ChunkMeta struct {
	SampleRate             int     `json:"sampleRate"`
	Channels               int     `json:"channels"`
	ExactSampleOffset      int64   `json:"exactSampleOffset"`
	MediaPositionAtChunkMs int64   `json:"mediaPositionAtChunkMs"`
	ServerUtcEstimatedMs   int64   `json:"serverUtcEstimatedMs"`
	DeviceLatencyMs        int64   `json:"deviceLatencyMs"`
	CtxTimeSec             float64 `json:"ctxTimeSec"`
	SampleCount            int64   `json:"sampleCount"`
}

// FinalizedStem describes a stem assembled from a recording session.
type FinalizedStem struct {
	ActorID       string  `json:"actor_id"`
	SessionID     string  `json:"session_id"`
	WAVRelPath    string  `json:"wav_rel_path"`
	OpusRelPath   string  `json:"opus_rel_path,omitempty"`
	PeaksRelPath  string  `json:"peaks_rel_path"`
	StartMs       int64   `json:"start_ms"`
	DurationMs    int64   `json:"duration_ms"`
	SampleRate    int     `json:"sample_rate"`
	DriftMs       int64   `json:"drift_ms"`
	DriftApplied  bool    `json:"drift_applied"`
}

// ChunkStore defines the crash-resilient Double-Ender chunk storage & finalization contract.
type ChunkStore interface {
	PutChunk(ctx context.Context, key ChunkKey, meta ChunkMeta, pcm io.Reader) error
	FinalizeSession(ctx context.Context, projectFolder, sessionID string) ([]FinalizedStem, error)
}

// DiskChunkStore implements ChunkStore backed by project folders on disk and optional FFmpeg Opus/drift tools.
type DiskChunkStore struct {
	Projects     *store.ProjectFS
	FFmpegPath   string
	FFmpegPathFn func() string
}

// NewDiskChunkStore creates a DiskChunkStore. ffmpegPath may be empty if FFmpeg is absent.
func NewDiskChunkStore(pfs *store.ProjectFS, ffmpegPath string) *DiskChunkStore {
	return &DiskChunkStore{
		Projects:   pfs,
		FFmpegPath: ffmpegPath,
	}
}

func (d *DiskChunkStore) currentFFmpegPath() string {
	if d.FFmpegPathFn != nil {
		if p := d.FFmpegPathFn(); p != "" {
			return p
		}
	}
	return d.FFmpegPath
}

type storedChunkMeta struct {
	SeqNo int64     `json:"seqNo"`
	Meta  ChunkMeta `json:"meta"`
}

// PutChunk idempotently stores a raw Float32 PCM chunk + JSON metadata to stems/session_<id>/chunks/<actor>/<seq>.
func (d *DiskChunkStore) PutChunk(ctx context.Context, key ChunkKey, meta ChunkMeta, pcm io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if key.ProjectFolder == "" || key.SessionID == "" || key.ActorID == "" || key.SeqNo < 0 {
		return errors.New("audio: invalid chunk key")
	}
	if meta.SampleRate <= 0 {
		meta.SampleRate = 48000
	}
	if meta.Channels <= 0 {
		meta.Channels = 1
	}

	rawPCM, err := io.ReadAll(io.LimitReader(pcm, 32*1024*1024))
	if err != nil {
		return fmt.Errorf("audio: read chunk pcm: %w", err)
	}
	if len(rawPCM)%4 != 0 {
		return errors.New("audio: pcm byte length must be multiple of 4 (Float32)")
	}
	if meta.SampleCount <= 0 {
		meta.SampleCount = int64(len(rawPCM) / 4 / meta.Channels)
	}

	chunkBaseRel := path.Join("stems", "session_"+sanitizeSegment(key.SessionID), "chunks", sanitizeSegment(key.ActorID))
	pcmRel := path.Join(chunkBaseRel, fmt.Sprintf("%08d.pcm", key.SeqNo))
	metaRel := path.Join(chunkBaseRel, fmt.Sprintf("%08d.json", key.SeqNo))

	pcmFull, err := d.Projects.Resolve(key.ProjectFolder, pcmRel)
	if err != nil {
		return err
	}
	metaFull, err := d.Projects.Resolve(key.ProjectFolder, metaRel)
	if err != nil {
		return err
	}

	if err := store.AtomicWriteFile(pcmFull, rawPCM, 0o644); err != nil {
		return err
	}
	metaBytes, err := json.Marshal(storedChunkMeta{SeqNo: key.SeqNo, Meta: meta})
	if err != nil {
		return err
	}
	return store.AtomicWriteFile(metaFull, metaBytes, 0o644)
}

// FinalizeSession assembles all uploaded actor chunks in session_<id> into continuous 48kHz WAV,
// binary .peaks mipmap, and optional 128kbps Opus proxy.
func (d *DiskChunkStore) FinalizeSession(ctx context.Context, projectFolder, sessionID string) ([]FinalizedStem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sessSan := sanitizeSegment(sessionID)
	chunksRootRel := path.Join("stems", "session_"+sessSan, "chunks")
	chunksRootFull, err := d.Projects.Resolve(projectFolder, chunksRootRel)
	if err != nil {
		return nil, err
	}

	actorDirs, err := os.ReadDir(chunksRootFull)
	if err != nil {
		if os.IsNotExist(err) {
			return []FinalizedStem{}, nil
		}
		return nil, err
	}

	var actorIDs []string
	for _, entry := range actorDirs {
		if entry.IsDir() {
			actorIDs = append(actorIDs, entry.Name())
		}
	}
	if len(actorIDs) == 0 {
		return []FinalizedStem{}, nil
	}

	workers := min(len(actorIDs), min(4, max(1, runtime.NumCPU())))
	gCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan string, len(actorIDs))
	for _, actorID := range actorIDs {
		jobs <- actorID
	}
	close(jobs)

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		results  []FinalizedStem
		errOnce  sync.Once
		firstErr error
	)

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for actorID := range jobs {
				if gCtx.Err() != nil {
					return
				}
				stem, err := d.finalizeActor(gCtx, projectFolder, sessSan, actorID, filepath.Join(chunksRootFull, actorID))
				if err != nil {
					errOnce.Do(func() {
						firstErr = err
						cancel()
					})
					return
				}
				if stem != nil {
					mu.Lock()
					results = append(results, *stem)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].ActorID < results[j].ActorID
	})
	return results, nil
}

func (d *DiskChunkStore) finalizeActor(ctx context.Context, projectFolder, sessSan, actorID, actorDir string) (*FinalizedStem, error) {
	files, err := os.ReadDir(actorDir)
	if err != nil {
		return nil, err
	}

	var chunks []storedChunkMeta
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(actorDir, f.Name()))
		if err != nil {
			return nil, err
		}
		var cm storedChunkMeta
		if err := json.Unmarshal(raw, &cm); err != nil {
			return nil, err
		}
		chunks = append(chunks, cm)
	}
	if len(chunks) == 0 {
		return nil, nil
	}

	sort.Slice(chunks, func(i, j int) bool {
		if chunks[i].SeqNo != chunks[j].SeqNo {
			return chunks[i].SeqNo < chunks[j].SeqNo
		}
		return chunks[i].Meta.ExactSampleOffset < chunks[j].Meta.ExactSampleOffset
	})

	sampleRate := chunks[0].Meta.SampleRate
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	channels := chunks[0].Meta.Channels
	if channels <= 0 {
		channels = 1
	}

	firstOffset := chunks[0].Meta.ExactSampleOffset
	startMs := max(0, chunks[0].Meta.MediaPositionAtChunkMs-chunks[0].Meta.DeviceLatencyMs)

	wavRel := path.Join("stems", "session_"+sessSan, actorID+"_"+sessSan+".wav")
	wavFull, err := d.Projects.Resolve(projectFolder, wavRel)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(wavFull), 0o755); err != nil {
		return nil, err
	}

	pb := NewPeakBuilder(uint32(sampleRate))
	var rawPCMBuf []byte
	var floatBuf []float32
	var pcm16Buf []byte
	var monoBuf []float32
	var mono16Buf []byte
	silenceChunk := make([]byte, 4096)

	totalWrittenSamples, err := WritePCM16WAV(wavFull, sampleRate, 1, func(w io.Writer) (int, error) {
		cursor := firstOffset
		total := 0

		for _, c := range chunks {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			// Fill any gap caused by lost chunks or dropped packets with exact silence.
			if c.Meta.ExactSampleOffset > cursor {
				gapSamples := int(c.Meta.ExactSampleOffset - cursor)
				pb.PushSilence(gapSamples)
				for gapSamples > 0 {
					n := min(gapSamples, len(silenceChunk)/2)
					if _, err := w.Write(silenceChunk[:n*2]); err != nil {
						return 0, err
					}
					total += n
					gapSamples -= n
				}
				cursor = c.Meta.ExactSampleOffset
			}

			pcmPath := filepath.Join(actorDir, fmt.Sprintf("%08d.pcm", c.SeqNo))
			rawPCMBuf, err = readFileInto(pcmPath, rawPCMBuf)
			if err != nil {
				return 0, err
			}

			if channels > 1 {
				// Downmix interleaved multi-channel Float32 directly to mono without extra PCM16 pass.
				frames := len(rawPCMBuf) / (4 * channels)
				if cap(monoBuf) < frames {
					monoBuf = make([]float32, frames)
				} else {
					monoBuf = monoBuf[:frames]
				}
				if cap(mono16Buf) < frames*2 {
					mono16Buf = make([]byte, frames*2)
				} else {
					mono16Buf = mono16Buf[:frames*2]
				}
				for i := range frames {
					var sum float32
					base := i * channels * 4
					for ch := range channels {
						off := base + ch*4
						v := math.Float32frombits(binary.LittleEndian.Uint32(rawPCMBuf[off : off+4]))
						if v > 1 {
							v = 1
						} else if v < -1 {
							v = -1
						}
						sum += v
					}
					m := sum / float32(channels)
					monoBuf[i] = m
					binary.LittleEndian.PutUint16(mono16Buf[i*2:i*2+2], uint16(floatToInt16(m)))
				}
				if _, err := w.Write(mono16Buf); err != nil {
					return 0, err
				}
				pb.Push(monoBuf)
				total += frames
				cursor += int64(frames)
			} else {
				floats, p16 := Float32LEBytesToPCM16Into(rawPCMBuf, floatBuf, pcm16Buf)
				floatBuf = floats
				pcm16Buf = p16
				if _, err := w.Write(p16); err != nil {
					return 0, err
				}
				pb.Push(floats)
				total += len(floats)
				cursor += int64(len(floats))
			}
		}
		return total, nil
	})
	if err != nil {
		return nil, err
	}

	durationMs := int64(math.Round(float64(totalWrittenSamples) / float64(sampleRate) * 1000.0))

	ffmpegPath := d.currentFFmpegPath()

	// Check clock drift on long recordings (>= 5 minutes).
	var driftMs int64
	driftApplied := false
	wavModified := false
	last := chunks[len(chunks)-1]
	if durationMs >= 5*60*1000 && last.Meta.ServerUtcEstimatedMs > chunks[0].Meta.ServerUtcEstimatedMs {
		expectedServerMs := last.Meta.ServerUtcEstimatedMs - chunks[0].Meta.ServerUtcEstimatedMs + (last.Meta.SampleCount*1000)/int64(sampleRate)
		driftMs = durationMs - expectedServerMs
		if math.Abs(float64(driftMs)) > 20 && ffmpegPath != "" {
			if err := d.correctDriftWithFFmpeg(ctx, ffmpegPath, wavFull, sampleRate, expectedServerMs, durationMs); err == nil {
				driftApplied = true
				wavModified = true
				durationMs = expectedServerMs
			}
		}
	}

	// Resample or ensure 48kHz target if soundcard ran at 44100 Hz and FFmpeg is available.
	if sampleRate != 48000 && ffmpegPath != "" {
		if err := d.resampleTo48k(ctx, ffmpegPath, wavFull); err == nil {
			sampleRate = 48000
			wavModified = true
		}
	}

	// Generate binary .peaks mipmap cache.
	peaksRel := path.Join("peaks", actorID+"_"+sessSan+".peaks")
	peaksFull, err := d.Projects.Resolve(projectFolder, peaksRel)
	if err != nil {
		return nil, err
	}
	var peakData PeakData
	if wavModified {
		if pd, recalcDurMs, perr := ComputePeaksFromWAVFile(wavFull); perr == nil && pd.SampleRate > 0 {
			peakData = pd
			sampleRate = int(pd.SampleRate)
			if !driftApplied && recalcDurMs > 0 {
				durationMs = recalcDurMs
			}
		} else {
			peakData = pb.Finish()
		}
	} else {
		peakData = pb.Finish()
	}
	peakBytes, err := EncodePeaks(peakData)
	if err != nil {
		return nil, err
	}
	if err := store.AtomicWriteFile(peaksFull, peakBytes, 0o644); err != nil {
		return nil, err
	}

	// Generate optional 128 kbps Opus preview proxy via FFmpeg.
	opusRel := ""
	if ffmpegPath != "" {
		candidateOpusRel := path.Join("stems", "session_"+sessSan, actorID+"_"+sessSan+".opus")
		opusFull, err := d.Projects.Resolve(projectFolder, candidateOpusRel)
		if err == nil {
			cmd := exec.CommandContext(ctx, ffmpegPath, "-y", "-i", wavFull, "-c:a", "libopus", "-b:a", "128k", opusFull)
			if err := cmd.Run(); err == nil {
				opusRel = candidateOpusRel
			}
		}
	}

	return &FinalizedStem{
		ActorID:      actorID,
		SessionID:    sessSan,
		WAVRelPath:   wavRel,
		OpusRelPath:  opusRel,
		PeaksRelPath: peaksRel,
		StartMs:      startMs,
		DurationMs:   durationMs,
		SampleRate:   sampleRate,
		DriftMs:      driftMs,
		DriftApplied: driftApplied,
	}, nil
}

func (d *DiskChunkStore) correctDriftWithFFmpeg(ctx context.Context, ffmpegPath, wavPath string, sampleRate int, expectedMs, actualMs int64) error {
	if expectedMs <= 0 || actualMs <= 0 {
		return errors.New("invalid duration")
	}
	ratio := float64(actualMs) / float64(expectedMs)
	adjustedRate := int(math.Round(float64(sampleRate) * ratio))
	tmpOut := wavPath + ".drift.wav"
	filter := fmt.Sprintf("asetrate=%d,aresample=%d", adjustedRate, sampleRate)
	cmd := exec.CommandContext(ctx, ffmpegPath, "-y", "-i", wavPath, "-af", filter, tmpOut)
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpOut)
		return err
	}
	return os.Rename(tmpOut, wavPath)
}

func (d *DiskChunkStore) resampleTo48k(ctx context.Context, ffmpegPath, wavPath string) error {
	tmpOut := wavPath + ".48k.wav"
	cmd := exec.CommandContext(ctx, ffmpegPath, "-y", "-i", wavPath, "-ar", "48000", "-ac", "1", tmpOut)
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpOut)
		return err
	}
	return os.Rename(tmpOut, wavPath)
}

func readFileInto(filePath string, buf []byte) ([]byte, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return buf, err
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil {
		return buf, err
	}
	size := int(st.Size())
	if size <= 0 {
		return buf[:0], nil
	}
	if cap(buf) < size {
		buf = make([]byte, size)
	} else {
		buf = buf[:size]
	}
	if _, err := io.ReadFull(f, buf); err != nil {
		return buf, err
	}
	return buf, nil
}

func sanitizeSegment(s string) string {
	cleaned := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, strings.TrimSpace(s))
	if cleaned == "" {
		return strconv.Itoa(0)
	}
	return cleaned
}
