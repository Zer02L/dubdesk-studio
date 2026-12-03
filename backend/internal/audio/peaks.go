package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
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

// ComputePeaksFloat32 computes 3-level mipmap peaks from mono Float32 samples in [-1, 1].
func ComputePeaksFloat32(samples []float32, sampleRate uint32) PeakData {
	total := uint64(len(samples))
	levels := make([]PeakLevel, len(DefaultPeakLevels))
	for li, spb := range DefaultPeakLevels {
		bucketSize := int(spb)
		count := 0
		if len(samples) > 0 {
			count = (len(samples) + bucketSize - 1) / bucketSize
		}
		mins := make([]int16, count)
		maxs := make([]int16, count)
		for b := range count {
			start := b * bucketSize
			end := min(len(samples), start+bucketSize)
			lo := float32(1.0)
			hi := float32(-1.0)
			for _, s := range samples[start:end] {
				if s < lo {
					lo = s
				}
				if s > hi {
					hi = s
				}
			}
			mins[b] = floatToInt16(lo)
			maxs[b] = floatToInt16(hi)
		}
		levels[li] = PeakLevel{
			SamplesPerBucket: spb,
			Min:              mins,
			Max:              maxs,
		}
	}
	return PeakData{
		Version:      1,
		SampleRate:   sampleRate,
		TotalSamples: total,
		Levels:       levels,
	}
}

// EncodePeaks serializes PeakData into the binary "DDPK" v1 format.
func EncodePeaks(p PeakData) ([]byte, error) {
	if len(p.Levels) > math.MaxUint16 {
		return nil, errors.New("audio: too many peak levels")
	}
	var buf bytes.Buffer
	buf.WriteString("DDPK")
	if err := binary.Write(&buf, binary.LittleEndian, uint16(1)); err != nil {
		return nil, err
	}
	if err := binary.Write(&buf, binary.LittleEndian, uint16(len(p.Levels))); err != nil {
		return nil, err
	}
	if err := binary.Write(&buf, binary.LittleEndian, p.SampleRate); err != nil {
		return nil, err
	}
	if err := binary.Write(&buf, binary.LittleEndian, p.TotalSamples); err != nil {
		return nil, err
	}

	for _, lvl := range p.Levels {
		count := uint32(min(len(lvl.Min), len(lvl.Max)))
		if err := binary.Write(&buf, binary.LittleEndian, lvl.SamplesPerBucket); err != nil {
			return nil, err
		}
		if err := binary.Write(&buf, binary.LittleEndian, count); err != nil {
			return nil, err
		}
		if err := binary.Write(&buf, binary.LittleEndian, uint32(0)); err != nil {
			return nil, err
		}
	}

	for _, lvl := range p.Levels {
		count := min(len(lvl.Min), len(lvl.Max))
		for i := range count {
			if err := binary.Write(&buf, binary.LittleEndian, lvl.Min[i]); err != nil {
				return nil, err
			}
			if err := binary.Write(&buf, binary.LittleEndian, lvl.Max[i]); err != nil {
				return nil, err
			}
		}
	}

	return buf.Bytes(), nil
}

// DecodePeaks parses a binary "DDPK" .peaks file.
func DecodePeaks(raw []byte) (PeakData, error) {
	if len(raw) < 20 {
		return PeakData{}, errors.New("audio: truncated peaks header")
	}
	if string(raw[:4]) != "DDPK" {
		return PeakData{}, fmt.Errorf("audio: invalid peaks magic %q", string(raw[:4]))
	}
	r := bytes.NewReader(raw[4:])
	var ver, numLevels uint16
	var sr uint32
	var total uint64
	if err := binary.Read(r, binary.LittleEndian, &ver); err != nil {
		return PeakData{}, err
	}
	if err := binary.Read(r, binary.LittleEndian, &numLevels); err != nil {
		return PeakData{}, err
	}
	if err := binary.Read(r, binary.LittleEndian, &sr); err != nil {
		return PeakData{}, err
	}
	if err := binary.Read(r, binary.LittleEndian, &total); err != nil {
		return PeakData{}, err
	}
	if ver != 1 {
		return PeakData{}, fmt.Errorf("audio: unsupported peaks version %d", ver)
	}

	levels := make([]PeakLevel, numLevels)
	counts := make([]uint32, numLevels)
	for i := range int(numLevels) {
		var spb, cnt, reserved uint32
		if err := binary.Read(r, binary.LittleEndian, &spb); err != nil {
			return PeakData{}, err
		}
		if err := binary.Read(r, binary.LittleEndian, &cnt); err != nil {
			return PeakData{}, err
		}
		if err := binary.Read(r, binary.LittleEndian, &reserved); err != nil {
			return PeakData{}, err
		}
		levels[i].SamplesPerBucket = spb
		counts[i] = cnt
	}

	for i := range int(numLevels) {
		cnt := int(counts[i])
		levels[i].Min = make([]int16, cnt)
		levels[i].Max = make([]int16, cnt)
		for b := range cnt {
			if err := binary.Read(r, binary.LittleEndian, &levels[i].Min[b]); err != nil {
				if errors.Is(err, io.EOF) {
					return PeakData{}, errors.New("audio: truncated peaks payload")
				}
				return PeakData{}, err
			}
			if err := binary.Read(r, binary.LittleEndian, &levels[i].Max[b]); err != nil {
				return PeakData{}, err
			}
		}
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
