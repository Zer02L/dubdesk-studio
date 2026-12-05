# backend/internal/audio

## Purpose

Crash-resilient Double-Ender PCM chunk ingestion and session finalization, streaming 3-level binary `.peaks` waveform mipmaps, and streaming RIFF/WAVE PCM16 I/O.

## Ownership

- Owns `chunks.go`, `peaks.go`, `wav.go`, `audio_test.go`.

## Local Contracts

- **PCM invariants**: uploaded chunks are little-endian 32-bit float PCM (`len % 4 == 0`, max `32 MiB`, default `48000 Hz`, mono). Finalized stems are mono `pcm_s16le` at `48000 Hz` (resampled via FFmpeg when needed). WAV readers support 16/24/32-bit int and 32-bit float RIFF/WAVE with multi-channel mono downmix; `ComputePeaksFromWAVFile` streams in `64 KB` chunks (constant RAM). `WritePCM16WAV` writes to `.tmp`, patches the 44-byte header, syncs, and atomically renames.
- **Double-Ender finalization (`chunks.go`)**: `PutChunk` writes `stems/session_<id>/chunks/<actor>/<08d seqNo>.{pcm,json}` via `store.AtomicWriteFile` (idempotent). `FinalizeSession` processes actors in parallel (`min(actors, min(4, max(1, NumCPU)))`), sorts by `(SeqNo, ExactSampleOffset)`, calculates `StartMs = max(0, first.MediaPositionAtChunkMs - first.DeviceLatencyMs)`, inserts exact zero-amplitude silence for sample gaps, reuses a single `rawPCMBuf` via `readFileInto` across chunks (no per-chunk `os.ReadFile` heap allocations) and downmixes multi-channel Float32 directly, streams WAV + `PeakBuilder` simultaneously, applies quartz-drift `asetrate/aresample` correction when duration `>= 5 min` and `|drift| > 20ms`, and outputs `.wav`, `.peaks`, and optional `128k` `libopus` preview `.opus`. Benchmarked by `BenchmarkFinalizeSession` in `audio_test.go`.
- **Binary `"DDPK"` v1 `.peaks` (`peaks.go`)**: little-endian 20-byte header (`"DDPK"`, `Version=1`, `NumLevels`, `SampleRate`, `TotalSamples`), `NumLevels × 12-byte` descriptors (`SamplesPerBucket`, `BucketCount`, `0`), packed `(Min int16, Max int16)` pairs for `DefaultPeakLevels = {256, 1024, 4096}`. Must remain byte-compatible with `frontend/src/audio/peaks.ts`.

## Work Guidance

- Keep peak computation streaming (`PeakBuilder` / `ComputePeaksFromWAVFile`) — do not buffer full-episode PCM float slices in RAM.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/audio`
- `cd backend && CGO_ENABLED=0 go test -bench=. -benchmem ./internal/audio`

## Child DOX Index

None.
