package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// DefaultPeakLevels defines the three mipmap bucket sizes (samples per bucket).
var DefaultPeakLevels = []uint32{256, 1024, 4096}

// PeakLevel holds min/max int16 waveform buckets at a specific resolution.
type PeakLevel struct {
	SamplesPerBucket uint32
	Min              []int16
	Max              []int16
}

// PeakData represents a multi-resolution waveform mipmap cached in a .peaks file.
type PeakData struct {
	Version      uint16
	SampleRate   uint32
	TotalSamples uint64
	Levels       []PeakLevel
}

// PeakBuilder computes 3-level waveform mipmaps in a single streaming pass with minimal allocations.
type PeakBuilder struct {
	sampleRate   uint32
	totalSamples uint64
	bucketSize   int
	lo           float32
	hi           float32
	inBucket     int
	mins0        []int16
	maxs0        []int16
}

// NewPeakBuilder creates a streaming PeakBuilder using DefaultPeakLevels[0] as the base bucket size.
func NewPeakBuilder(sampleRate uint32) *PeakBuilder {
	return &PeakBuilder{
		sampleRate: sampleRate,
		bucketSize: int(DefaultPeakLevels[0]),
		lo:         1.0,
		hi:         -1.0,
	}
}

// Push processes a slice of mono Float32 samples in [-1, 1] without retaining the samples.
func (b *PeakBuilder) Push(samples []float32) {
	if len(samples) == 0 {
		return
	}
	b.totalSamples += uint64(len(samples))
	i := 0
	if b.inBucket > 0 {
		take := min(len(samples), b.bucketSize-b.inBucket)
		for _, s := range samples[:take] {
			if s < b.lo {
				b.lo = s
			}
			if s > b.hi {
				b.hi = s
			}
		}
		b.inBucket += take
		i += take
		if b.inBucket == b.bucketSize {
			b.mins0 = append(b.mins0, floatToInt16(b.lo))
			b.maxs0 = append(b.maxs0, floatToInt16(b.hi))
			b.lo = 1.0
			b.hi = -1.0
			b.inBucket = 0
		}
	}

	for i+b.bucketSize <= len(samples) {
		lo := float32(1.0)
		hi := float32(-1.0)
		for _, s := range samples[i : i+b.bucketSize] {
			if s < lo {
				lo = s
			}
			if s > hi {
				hi = s
			}
		}
		b.mins0 = append(b.mins0, floatToInt16(lo))
		b.maxs0 = append(b.maxs0, floatToInt16(hi))
		i += b.bucketSize
	}

	if i < len(samples) {
		for _, s := range samples[i:] {
			if s < b.lo {
				b.lo = s
			}
			if s > b.hi {
				b.hi = s
			}
		}
		b.inBucket += len(samples) - i
	}
}

// PushSilence advances the peak builder by n zero-amplitude samples without allocating a sample slice.
func (b *PeakBuilder) PushSilence(n int) {
	if n <= 0 {
		return
	}
	b.totalSamples += uint64(n)

	if b.inBucket > 0 {
		take := min(n, b.bucketSize-b.inBucket)
		if 0 < b.lo {
			b.lo = 0
		}
		if 0 > b.hi {
			b.hi = 0
		}
		b.inBucket += take
		n -= take
		if b.inBucket == b.bucketSize {
			b.mins0 = append(b.mins0, floatToInt16(b.lo))
			b.maxs0 = append(b.maxs0, floatToInt16(b.hi))
			b.lo = 1.0
			b.hi = -1.0
			b.inBucket = 0
		}
	}

	full := n / b.bucketSize
	if full > 0 {
		prevMin := len(b.mins0)
		b.mins0 = slices.Grow(b.mins0, full)[:prevMin+full]
		clear(b.mins0[prevMin:])

		prevMax := len(b.maxs0)
		b.maxs0 = slices.Grow(b.maxs0, full)[:prevMax+full]
		clear(b.maxs0[prevMax:])
	}

	rem := n % b.bucketSize
	if rem > 0 {
		b.lo = 0
		b.hi = 0
		b.inBucket = rem
	}
}

// Finish closes any trailing partial bucket and computes hierarchical 1024/4096 mipmap levels.
func (b *PeakBuilder) Finish() PeakData {
	if b.inBucket > 0 {
		b.mins0 = append(b.mins0, floatToInt16(b.lo))
		b.maxs0 = append(b.maxs0, floatToInt16(b.hi))
		b.lo = 1.0
		b.hi = -1.0
		b.inBucket = 0
	}

	levels := make([]PeakLevel, len(DefaultPeakLevels))
	levels[0] = PeakLevel{
		SamplesPerBucket: DefaultPeakLevels[0],
		Min:              b.mins0,
		Max:              b.maxs0,
	}
	for li := 1; li < len(DefaultPeakLevels); li++ {
		factor := max(1, int(DefaultPeakLevels[li]/DefaultPeakLevels[li-1]))
		mins, maxs := downsamplePeakLevel(levels[li-1].Min, levels[li-1].Max, factor)
		levels[li] = PeakLevel{
			SamplesPerBucket: DefaultPeakLevels[li],
			Min:              mins,
			Max:              maxs,
		}
	}

	return PeakData{
		Version:      1,
		SampleRate:   b.sampleRate,
		TotalSamples: b.totalSamples,
		Levels:       levels,
	}
}

func downsamplePeakLevel(prevMin, prevMax []int16, factor int) ([]int16, []int16) {
	n := len(prevMin)
	if n == 0 {
		return []int16{}, []int16{}
	}
	count := (n + factor - 1) / factor
	mins := make([]int16, count)
	maxs := make([]int16, count)
	for i := range count {
		start := i * factor
		end := min(n, start+factor)
		lo := prevMin[start]
		hi := prevMax[start]
		for j := start + 1; j < end; j++ {
			if prevMin[j] < lo {
				lo = prevMin[j]
			}
			if prevMax[j] > hi {
				hi = prevMax[j]
			}
		}
		mins[i] = lo
		maxs[i] = hi
	}
	return mins, maxs
}

// ComputePeaksFloat32 computes 3-level mipmap peaks from mono Float32 samples in [-1, 1].
func ComputePeaksFloat32(samples []float32, sampleRate uint32) PeakData {
	pb := NewPeakBuilder(sampleRate)
	pb.Push(samples)
	return pb.Finish()
}

// EncodePeaks serializes PeakData into the binary "DDPK" v1 format using a single preallocated buffer.
func EncodePeaks(p PeakData) ([]byte, error) {
	if len(p.Levels) > math.MaxUint16 {
		return nil, errors.New("audio: too many peak levels")
	}

	totalBuckets := 0
	for _, lvl := range p.Levels {
		totalBuckets += min(len(lvl.Min), len(lvl.Max))
	}
	totalBytes := 20 + len(p.Levels)*12 + totalBuckets*4
	out := make([]byte, totalBytes)

	copy(out[0:4], "DDPK")
	binary.LittleEndian.PutUint16(out[4:6], 1)
	binary.LittleEndian.PutUint16(out[6:8], uint16(len(p.Levels)))
	binary.LittleEndian.PutUint32(out[8:12], p.SampleRate)
	binary.LittleEndian.PutUint64(out[12:20], p.TotalSamples)

	off := 20
	for _, lvl := range p.Levels {
		count := uint32(min(len(lvl.Min), len(lvl.Max)))
		binary.LittleEndian.PutUint32(out[off:off+4], lvl.SamplesPerBucket)
		binary.LittleEndian.PutUint32(out[off+4:off+8], count)
		binary.LittleEndian.PutUint32(out[off+8:off+12], 0)
		off += 12
	}

	for _, lvl := range p.Levels {
		count := min(len(lvl.Min), len(lvl.Max))
		for i := range count {
			binary.LittleEndian.PutUint16(out[off:off+2], uint16(lvl.Min[i]))
			binary.LittleEndian.PutUint16(out[off+2:off+4], uint16(lvl.Max[i]))
			off += 4
		}
	}

	return out, nil
}

// DecodePeaks parses a binary "DDPK" .peaks file without per-sample binary.Read allocations.
func DecodePeaks(raw []byte) (PeakData, error) {
	if len(raw) < 20 {
		return PeakData{}, errors.New("audio: truncated peaks header")
	}
	if string(raw[:4]) != "DDPK" {
		return PeakData{}, fmt.Errorf("audio: invalid peaks magic %q", string(raw[:4]))
	}
	ver := binary.LittleEndian.Uint16(raw[4:6])
	numLevels := binary.LittleEndian.Uint16(raw[6:8])
	sr := binary.LittleEndian.Uint32(raw[8:12])
	total := binary.LittleEndian.Uint64(raw[12:20])
	if ver != 1 {
		return PeakData{}, fmt.Errorf("audio: unsupported peaks version %d", ver)
	}

	off := 20
	descEnd := off + int(numLevels)*12
	if descEnd > len(raw) {
		return PeakData{}, errors.New("audio: truncated peaks header")
	}

	levels := make([]PeakLevel, numLevels)
	counts := make([]uint32, numLevels)
	var neededPayloadBytes uint64
	for i := range int(numLevels) {
		levels[i].SamplesPerBucket = binary.LittleEndian.Uint32(raw[off : off+4])
		cnt := binary.LittleEndian.Uint32(raw[off+4 : off+8])
		counts[i] = cnt
		neededPayloadBytes += uint64(cnt) * 4
		off += 12
	}

	if uint64(len(raw)-off) < neededPayloadBytes {
		return PeakData{}, errors.New("audio: truncated peaks payload")
	}

	for i := range int(numLevels) {
		cnt := int(counts[i])
		mins := make([]int16, cnt)
		maxs := make([]int16, cnt)
		for b := range cnt {
			mins[b] = int16(binary.LittleEndian.Uint16(raw[off : off+2]))
			maxs[b] = int16(binary.LittleEndian.Uint16(raw[off+2 : off+4]))
			off += 4
		}
		levels[i].Min = mins
		levels[i].Max = maxs
	}

	return PeakData{
		Version:      ver,
		SampleRate:   sr,
		TotalSamples: total,
		Levels:       levels,
	}, nil
}

func floatToInt16(v float32) int16 {
	if v >= 1.0 {
		return math.MaxInt16
	}
	if v <= -1.0 {
		return math.MinInt16
	}
	if v >= 0 {
		return int16(math.Round(float64(v) * math.MaxInt16))
	}
	return int16(math.Round(float64(v) * 32768.0))
}
