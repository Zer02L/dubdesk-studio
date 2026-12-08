package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
)

func TestPeaksEncodeDecodeRoundtrip(t *testing.T) {
	samples := make([]float32, 10000)
	for i := range samples {
		samples[i] = float32(math.Sin(float64(i) * 0.05))
	}
	p := ComputePeaksFloat32(samples, 48000)
	if len(p.Levels) != 3 {
		t.Fatalf("expected 3 mipmap levels, got %d", len(p.Levels))
	}
	encoded, err := EncodePeaks(p)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePeaks(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.SampleRate != 48000 || decoded.TotalSamples != 10000 {
		t.Fatalf("header mismatch: %+v", decoded)
	}
	if len(decoded.Levels[0].Max) != len(p.Levels[0].Max) {
		t.Fatalf("bucket count mismatch: %d vs %d", len(decoded.Levels[0].Max), len(p.Levels[0].Max))
	}
}

func TestChunkStoreIdempotentAndGapSilence(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pfs, err := store.NewProjectFS(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("demo_1"); err != nil {
		t.Fatal(err)
	}

	cs := NewDiskChunkStore(pfs, "")

	makePCM := func(val float32, count int) []byte {
		var buf bytes.Buffer
		for range count {
			_ = binary.Write(&buf, binary.LittleEndian, val)
		}
		return buf.Bytes()
	}

	// Chunk 0: 4800 samples (100ms) at offset 0
	pcm0 := makePCM(0.5, 4800)
	key0 := ChunkKey{ProjectFolder: "demo_1", SessionID: "s1", ActorID: "actor-1", SeqNo: 0}
	meta0 := ChunkMeta{SampleRate: 48000, Channels: 1, ExactSampleOffset: 0, MediaPositionAtChunkMs: 1200, DeviceLatencyMs: 50}
	if err := cs.PutChunk(ctx, key0, meta0, bytes.NewReader(pcm0)); err != nil {
		t.Fatal(err)
	}
	// Duplicate idempotent retry of chunk 0
	if err := cs.PutChunk(ctx, key0, meta0, bytes.NewReader(pcm0)); err != nil {
		t.Fatal(err)
	}

	// Chunk 2 (seq 1 missing -> 4800 silent samples inserted): offset 9600
	pcm2 := makePCM(-0.5, 4800)
	key2 := ChunkKey{ProjectFolder: "demo_1", SessionID: "s1", ActorID: "actor-1", SeqNo: 2}
	meta2 := ChunkMeta{SampleRate: 48000, Channels: 1, ExactSampleOffset: 9600, MediaPositionAtChunkMs: 1400, DeviceLatencyMs: 50}
	if err := cs.PutChunk(ctx, key2, meta2, bytes.NewReader(pcm2)); err != nil {
		t.Fatal(err)
	}

	stems, err := cs.FinalizeSession(ctx, "demo_1", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(stems) != 1 {
		t.Fatalf("expected 1 finalized stem, got %d", len(stems))
	}
	st := stems[0]
	if st.StartMs != 1150 {
		t.Fatalf("expected latency-adjusted StartMs=1150, got %d", st.StartMs)
	}
	if st.DurationMs != 300 {
		t.Fatalf("expected 300ms total with silence gap, got %d", st.DurationMs)
	}

	wavFull, err := pfs.Resolve("demo_1", st.WAVRelPath)
	if err != nil {
		t.Fatal(err)
	}
	floats, sr, err := ReadWAVMonoFloat32(wavFull)
	if err != nil {
		t.Fatal(err)
	}
	if sr != 48000 || len(floats) != 14400 {
		t.Fatalf("unexpected assembled WAV: sr=%d len=%d", sr, len(floats))
	}
	// Middle gap [4800..9600) must be silence (0.0)
	if floats[6000] != 0 {
		t.Fatalf("expected silence in gap at sample 6000, got %f", floats[6000])
	}

	peaksFull, err := pfs.Resolve("demo_1", st.PeaksRelPath)
	if err != nil {
		t.Fatal(err)
	}
	peakBytes, err := os.ReadFile(peaksFull)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePeaks(peakBytes)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.TotalSamples != 14400 {
		t.Fatalf("expected 14400 peak samples, got %d", decoded.TotalSamples)
	}
}

func TestPeakBuilderMatchesReferenceAndSilence(t *testing.T) {
	// 1. Streaming Push + PushSilence produces identical bucket counts and levels as reference slice.
	part1 := make([]float32, 300)
	for i := range part1 {
		part1[i] = float32(math.Sin(float64(i) * 0.03))
	}
	silenceLen := 700
	part2 := make([]float32, 4123)
	for i := range part2 {
		part2[i] = float32(math.Cos(float64(i)*0.02)) * 0.8
	}

	full := make([]float32, 0, len(part1)+silenceLen+len(part2))
	full = append(full, part1...)
	full = append(full, make([]float32, silenceLen)...)
	full = append(full, part2...)

	ref := ComputePeaksFloat32(full, 48000)

	pb := NewPeakBuilder(48000)
	pb.Push(part1[:100])
	pb.Push(part1[100:])
	pb.PushSilence(silenceLen)
	pb.Push(part2[:1000])
	pb.Push(part2[1000:])
	got := pb.Finish()

	if got.TotalSamples != ref.TotalSamples || got.SampleRate != ref.SampleRate || len(got.Levels) != 3 {
		t.Fatalf("header mismatch: got=%+v ref=%+v", got, ref)
	}
	for li := range got.Levels {
		if len(got.Levels[li].Min) != len(ref.Levels[li].Min) {
			t.Fatalf("level %d len mismatch: got=%d ref=%d", li, len(got.Levels[li].Min), len(ref.Levels[li].Min))
		}
		for b := range got.Levels[li].Min {
			if got.Levels[li].Min[b] != ref.Levels[li].Min[b] || got.Levels[li].Max[b] != ref.Levels[li].Max[b] {
				t.Fatalf("level %d bucket %d mismatch: got=(%d,%d) ref=(%d,%d)",
					li, b, got.Levels[li].Min[b], got.Levels[li].Max[b], ref.Levels[li].Min[b], ref.Levels[li].Max[b])
			}
		}
	}

	// 2. ComputePeaksFromWAVFile streams a stereo WAV file across >64 KB boundary.
	wavPath := filepath.Join(t.TempDir(), "stereo.wav")
	totalFrames := 48000 // 1 second stereo 16-bit = 192,000 bytes
	_, err := WritePCM16WAV(wavPath, 48000, 2, func(w io.Writer) (int, error) {
		var frame [4]byte
		binary.LittleEndian.PutUint16(frame[0:2], uint16(16384))
		binary.LittleEndian.PutUint16(frame[2:4], uint16(16384))
		for range totalFrames {
			if _, err := w.Write(frame[:]); err != nil {
				return 0, err
			}
		}
		return totalFrames * 2, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	wavPeaks, durMs, err := ComputePeaksFromWAVFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	if wavPeaks.SampleRate != 48000 || wavPeaks.TotalSamples != uint64(totalFrames) || durMs != 1000 {
		t.Fatalf("unexpected wav peaks meta: sr=%d total=%d durMs=%d", wavPeaks.SampleRate, wavPeaks.TotalSamples, durMs)
	}
	if len(wavPeaks.Levels) != 3 || wavPeaks.Levels[0].Max[0] < 16000 {
		t.Fatalf("unexpected wav peak amplitude: %+v", wavPeaks.Levels[0])
	}
}

func TestFinalizeSessionMultipleActorsParallel(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	pfs, err := store.NewProjectFS(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("demo_par"); err != nil {
		t.Fatal(err)
	}
	cs := NewDiskChunkStore(pfs, "")

	makePCM := func(val float32, count int) []byte {
		buf := make([]byte, count*4)
		for i := range count {
			binary.LittleEndian.PutUint32(buf[i*4:i*4+4], math.Float32bits(val))
		}
		return buf
	}

	for _, actorID := range []string{"actor-c", "actor-a", "actor-b"} {
		key := ChunkKey{ProjectFolder: "demo_par", SessionID: "s1", ActorID: actorID, SeqNo: 0}
		meta := ChunkMeta{SampleRate: 48000, Channels: 1, ExactSampleOffset: 0, MediaPositionAtChunkMs: 500}
		if err := cs.PutChunk(ctx, key, meta, bytes.NewReader(makePCM(0.4, 4800))); err != nil {
			t.Fatal(err)
		}
	}

	stems, err := cs.FinalizeSession(ctx, "demo_par", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(stems) != 3 {
		t.Fatalf("expected 3 stems, got %d", len(stems))
	}
	if stems[0].ActorID != "actor-a" || stems[1].ActorID != "actor-b" || stems[2].ActorID != "actor-c" {
		t.Fatalf("expected sorted actor order, got %+v", stems)
	}
	for _, st := range stems {
		peaksFull, err := pfs.Resolve("demo_par", st.PeaksRelPath)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(peaksFull)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodePeaks(raw)
		if err != nil || decoded.TotalSamples != 4800 {
			t.Fatalf("invalid peaks for %s: err=%v decoded=%+v", st.ActorID, err, decoded)
		}
	}
}

func TestChunkStoreStereoDownmix(t *testing.T) {
	ctx := context.Background()
	pfs, err := store.NewProjectFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("demo_stereo"); err != nil {
		t.Fatal(err)
	}
	cs := NewDiskChunkStore(pfs, "")

	const frames = 2400
	pcm := make([]byte, frames*2*4)
	for i := range frames {
		l := float32(0.8)
		r := float32(-0.2)
		if i%2 == 1 {
			l = 1.5 // clamped to 1.0 before downmix -> (1.0 + 0.0)/2 = 0.5
			r = 0.0
		}
		binary.LittleEndian.PutUint32(pcm[i*8:i*8+4], math.Float32bits(l))
		binary.LittleEndian.PutUint32(pcm[i*8+4:i*8+8], math.Float32bits(r))
	}

	key := ChunkKey{ProjectFolder: "demo_stereo", SessionID: "s1", ActorID: "actor-1", SeqNo: 0}
	meta := ChunkMeta{SampleRate: 48000, Channels: 2, ExactSampleOffset: 0, MediaPositionAtChunkMs: 100}
	if err := cs.PutChunk(ctx, key, meta, bytes.NewReader(pcm)); err != nil {
		t.Fatal(err)
	}

	stems, err := cs.FinalizeSession(ctx, "demo_stereo", "s1")
	if err != nil || len(stems) != 1 {
		t.Fatalf("FinalizeSession failed: stems=%d err=%v", len(stems), err)
	}
	wavFull, err := pfs.Resolve("demo_stereo", stems[0].WAVRelPath)
	if err != nil {
		t.Fatal(err)
	}
	floats, sr, err := ReadWAVMonoFloat32(wavFull)
	if err != nil {
		t.Fatal(err)
	}
	if sr != 48000 || len(floats) != frames {
		t.Fatalf("unexpected mono wav: sr=%d len=%d", sr, len(floats))
	}
	if math.Abs(float64(floats[0])-0.3) > 0.001 || math.Abs(float64(floats[1])-0.5) > 0.001 {
		t.Fatalf("unexpected downmix values: got=(%f, %f) want=(0.3, 0.5)", floats[0], floats[1])
	}
}

func BenchmarkComputePeaksStreaming(b *testing.B) {
	// 24 minutes mono @ 48 kHz = 69,120,000 samples streamed in 2-second chunks (96,000 samples).
	const totalSamples = 24 * 60 * 48000
	const chunkSamples = 2 * 48000
	chunk := make([]float32, chunkSamples)
	for i := range chunk {
		chunk[i] = float32(math.Sin(float64(i) * 0.05))
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		pb := NewPeakBuilder(48000)
		for pos := 0; pos < totalSamples; pos += chunkSamples {
			pb.Push(chunk)
		}
		pd := pb.Finish()
		encoded, err := EncodePeaks(pd)
		if err != nil {
			b.Fatal(err)
		}
		if len(encoded) == 0 {
			b.Fatal("empty peaks")
		}
	}
}

func BenchmarkEncodeDecodePeaks(b *testing.B) {
	samples := make([]float32, 48000*60)
	for i := range samples {
		samples[i] = float32(math.Sin(float64(i) * 0.05))
	}
	pd := ComputePeaksFloat32(samples, 48000)
	encoded, err := EncodePeaks(pd)
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		out, err := EncodePeaks(pd)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := DecodePeaks(out); err != nil {
			b.Fatal(err)
		}
		_ = encoded
	}
}

func BenchmarkFinalizeSession(b *testing.B) {
	ctx := context.Background()
	pfs, err := store.NewProjectFS(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("bench_1"); err != nil {
		b.Fatal(err)
	}
	cs := NewDiskChunkStore(pfs, "")

	const chunkSamples = 2 * 48000
	pcm := make([]byte, chunkSamples*4)
	for i := range chunkSamples {
		v := float32(math.Sin(float64(i) * 0.05))
		binary.LittleEndian.PutUint32(pcm[i*4:i*4+4], math.Float32bits(v))
	}

	for seq := range int64(60) {
		key := ChunkKey{ProjectFolder: "bench_1", SessionID: "s1", ActorID: "actor-1", SeqNo: seq}
		meta := ChunkMeta{
			SampleRate:             48000,
			Channels:               1,
			ExactSampleOffset:      seq * chunkSamples,
			MediaPositionAtChunkMs: seq * 2000,
			SampleCount:            chunkSamples,
		}
		if err := cs.PutChunk(ctx, key, meta, bytes.NewReader(pcm)); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		stems, err := cs.FinalizeSession(ctx, "bench_1", "s1")
		if err != nil || len(stems) != 1 {
			b.Fatalf("FinalizeSession failed: stems=%d err=%v", len(stems), err)
		}
	}
}

func requireTestFFmpeg(t *testing.T) string {
	t.Helper()
	if envPath := strings.TrimSpace(os.Getenv("DUBDESK_FFMPEG_PATH")); envPath != "" {
		if info, err := os.Stat(envPath); err == nil {
			if info.IsDir() {
				cand := filepath.Join(envPath, "ffmpeg")
				if _, err := os.Stat(cand); err == nil {
					return cand
				}
			} else {
				return envPath
			}
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	if matches, _ := filepath.Glob("/nix/store/*-ffmpeg*-bin/bin/ffmpeg"); len(matches) > 0 {
		for _, m := range matches {
			if !strings.Contains(m, "-headless-") {
				return m
			}
		}
		return matches[0]
	}
	if os.Getenv("DUBDESK_REQUIRE_FFMPEG") == "1" {
		t.Fatalf("DUBDESK_REQUIRE_FFMPEG=1 but ffmpeg binary not found")
	}
	t.Skip("ffmpeg not found; skipping Opus finalization integration test")
	return ""
}

func TestFinalizeSessionWithFFmpegOpusAndPeaks(t *testing.T) {
	ffmpegPath := requireTestFFmpeg(t)
	ctx := context.Background()

	pfs, err := store.NewProjectFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pfs.EnsureLayout("demo_opus"); err != nil {
		t.Fatal(err)
	}
	cs := NewDiskChunkStore(pfs, ffmpegPath)

	const totalSamples = 48000 // 1s @ 48 kHz mono
	pcm := make([]byte, totalSamples*4)
	for i := range totalSamples {
		v := float32(0.4 * math.Sin(float64(i)*0.05))
		binary.LittleEndian.PutUint32(pcm[i*4:i*4+4], math.Float32bits(v))
	}

	key := ChunkKey{ProjectFolder: "demo_opus", SessionID: "s_opus", ActorID: "actor-1", SeqNo: 0}
	meta := ChunkMeta{SampleRate: 48000, Channels: 1, ExactSampleOffset: 0, MediaPositionAtChunkMs: 250}
	if err := cs.PutChunk(ctx, key, meta, bytes.NewReader(pcm)); err != nil {
		t.Fatal(err)
	}

	stems, err := cs.FinalizeSession(ctx, "demo_opus", "s_opus")
	if err != nil || len(stems) != 1 {
		t.Fatalf("FinalizeSession failed: stems=%d err=%v", len(stems), err)
	}
	st := stems[0]
	if st.WAVRelPath == "" || st.OpusRelPath == "" || st.PeaksRelPath == "" {
		t.Fatalf("expected wav, opus, and peaks paths to be populated, got %+v", st)
	}

	for _, rel := range []string{st.WAVRelPath, st.OpusRelPath, st.PeaksRelPath} {
		full, err := pfs.Resolve("demo_opus", rel)
		if err != nil {
			t.Fatalf("Resolve %s failed: %v", rel, err)
		}
		info, err := os.Stat(full)
		if err != nil || info.Size() == 0 {
			t.Fatalf("expected non-empty output file %s: err=%v info=%v", full, err, info)
		}
	}

	peaksFull, err := pfs.Resolve("demo_opus", st.PeaksRelPath)
	if err != nil {
		t.Fatal(err)
	}
	peaksBytes, err := os.ReadFile(peaksFull)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePeaks(peaksBytes)
	if err != nil || decoded.TotalSamples != totalSamples {
		t.Fatalf("invalid peaks for finalized opus stem: err=%v decoded=%+v", err, decoded)
	}
}
