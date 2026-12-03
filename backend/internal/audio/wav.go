package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

// WritePCM16WAV writes mono or stereo 16-bit PCM WAV data directly to dstPath via streaming I/O
// so large stems never require duplicating the full file in RAM.
func WritePCM16WAV(dstPath string, sampleRate int, channels int, writeSamples func(w io.Writer) (totalSamples int, err error)) (int, error) {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	if channels <= 0 {
		channels = 1
	}

	tmpPath := dstPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return 0, fmt.Errorf("audio: create wav tmp: %w", err)
	}
	defer func() {
		if f != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	// Reserve 44-byte RIFF/WAVE header.
	var hdr [44]byte
	if _, err := f.Write(hdr[:]); err != nil {
		return 0, err
	}

	totalSamples, err := writeSamples(f)
	if err != nil {
		return 0, err
	}

	dataBytes := uint32(totalSamples * 2)
	riffSize := 36 + dataBytes
	byteRate := uint32(sampleRate * channels * 2)
	blockAlign := uint16(channels * 2)

	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], riffSize)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], blockAlign)
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataBytes)

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	if _, err := f.Write(hdr[:]); err != nil {
		return 0, err
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	f = nil

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return 0, fmt.Errorf("audio: rename wav: %w", err)
	}
	return totalSamples, nil
}

// ReadWAVMonoFloat32 reads a 16-bit/24-bit PCM or 32-bit float WAV file and downmixes to mono Float32 samples
// for .peaks generation without calling FFmpeg.
func ReadWAVMonoFloat32(wavPath string) ([]float32, uint32, error) {
	f, err := os.Open(wavPath)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()

	var riff [12]byte
	if _, err := io.ReadFull(f, riff[:]); err != nil {
		return nil, 0, fmt.Errorf("audio: read riff header: %w", err)
	}
	if string(riff[0:4]) != "RIFF" || string(riff[8:12]) != "WAVE" {
		return nil, 0, errors.New("audio: not a RIFF/WAVE file")
	}

	var audioFormat, channels, bitsPerSample uint16
	var sampleRate uint32
	var samples []float32

	for {
		var chunkHdr [8]byte
		if _, err := io.ReadFull(f, chunkHdr[:]); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, 0, err
		}
		chunkID := string(chunkHdr[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunkHdr[4:8])

		switch chunkID {
		case "fmt ":
			buf := make([]byte, chunkSize)
			if _, err := io.ReadFull(f, buf); err != nil {
				return nil, 0, err
			}
			if len(buf) < 16 {
				return nil, 0, errors.New("audio: invalid fmt chunk")
			}
			audioFormat = binary.LittleEndian.Uint16(buf[0:2])
			channels = binary.LittleEndian.Uint16(buf[2:4])
			sampleRate = binary.LittleEndian.Uint32(buf[4:8])
			bitsPerSample = binary.LittleEndian.Uint16(buf[14:16])
		case "data":
			if channels == 0 || bitsPerSample == 0 {
				return nil, 0, errors.New("audio: data chunk before fmt")
			}
			raw := make([]byte, chunkSize)
			if _, err := io.ReadFull(f, raw); err != nil {
				return nil, 0, err
			}
			samples = decodePCMToMonoFloat32(raw, audioFormat, int(channels), int(bitsPerSample))
		default:
			if _, err := f.Seek(int64(chunkSize), io.SeekCurrent); err != nil {
				return nil, 0, err
			}
		}
		if chunkSize%2 == 1 {
			_, _ = f.Seek(1, io.SeekCurrent)
		}
	}

	if sampleRate == 0 {
		return nil, 0, errors.New("audio: missing fmt chunk")
	}
	return samples, sampleRate, nil
}

func decodePCMToMonoFloat32(raw []byte, audioFormat uint16, channels int, bitsPerSample int) []float32 {
	bytesPerSample := bitsPerSample / 8
	frameSize := bytesPerSample * channels
	if frameSize <= 0 {
		return nil
	}
	frames := len(raw) / frameSize
	out := make([]float32, frames)

	for i := range frames {
		var sum float32
		base := i * frameSize
		for ch := range channels {
			off := base + ch*bytesPerSample
			switch {
			case audioFormat == 3 && bitsPerSample == 32:
				bits := binary.LittleEndian.Uint32(raw[off : off+4])
				sum += math.Float32frombits(bits)
			case bitsPerSample == 16:
				v := int16(binary.LittleEndian.Uint16(raw[off : off+2]))
				sum += float32(v) / 32768.0
			case bitsPerSample == 24:
				v := int32(raw[off]) | int32(raw[off+1])<<8 | int32(int8(raw[off+2]))<<16
				sum += float32(v) / 8388608.0
			case bitsPerSample == 32:
				v := int32(binary.LittleEndian.Uint32(raw[off : off+4]))
				sum += float32(v) / 2147483648.0
			}
		}
		out[i] = sum / float32(channels)
	}
	return out
}

// Float32LEBytesToPCM16 converts packed little-endian Float32 PCM bytes to int16 PCM samples and returns mono float32 values too.
func Float32LEBytesToPCM16(raw []byte, buf16 []byte) ([]float32, []byte) {
	n := len(raw) / 4
	floats := make([]float32, n)
	if cap(buf16) < n*2 {
		buf16 = make([]byte, n*2)
	} else {
		buf16 = buf16[:n*2]
	}
	for i := range n {
		v := math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4 : i*4+4]))
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		floats[i] = v
		s16 := floatToInt16(v)
		binary.LittleEndian.PutUint16(buf16[i*2:i*2+2], uint16(s16))
	}
	return floats, buf16
}
