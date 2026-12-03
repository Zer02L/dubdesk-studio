package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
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
