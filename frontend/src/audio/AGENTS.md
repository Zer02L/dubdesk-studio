# frontend/src/audio

## Purpose

Client-side Web Audio capture, crash-resilient offline PCM chunk persistence/upload, binary waveform mipmap decoding, and low-RAM multi-track preview playback.

## Ownership

- Owns `chunkBuffer.ts`, `peaks.ts`, `previewMixer.ts`, `recorder.ts`.

## Local Contracts

- **Offline chunk buffer (`chunkBuffer.ts`)**: `PersistentChunkStorage` writes to OPFS (`dubdesk-chunks/<key>.{json,pcm}`) with transparent IndexedDB v2 fallback (`dubdesk-chunk-buffer`, separate `chunks` and `chunk_meta` object stores). `ChunkUploadQueue` persists locally before uploading, flushes sequentially via `listMeta()` + per-item `readPCM()` (strictly `O(K)` reads, never loads all PCM into RAM), deletes local entries only after upload resolves, and retries with exponential backoff `500ms -> 15,000ms`.
- **Binary peaks (`peaks.ts`)**: `decodePeaksBinary` eagerly validates `"DDPK"` v1 little-endian header + level descriptors and materializes each `(i16 min, i16 max)` mipmap level lazily on first access via a little-endian `Int16Array` fast path (releasing the raw `ArrayBuffer` once all levels decode; inspected via `isPeakLevelMaterialized`); `selectPeakLevel` selects the coarsest level where `sampleRate / samplesPerBucket >= max(4, pxPerSec / 2)`.
- **Preview mixer (`previewMixer.ts`)**: `DubPreviewMixer` streams Opus/WAV via a pooled `HTMLAudioElement` cache (LRU cap `12`, zero `decodeAudioData()` OOM), enforces track mute/solo, and resyncs `currentTime` only when drift exceeds `0.18s`.
- **Recorder (`recorder.ts`)**: `DoubleEnderRecorder` captures mono `48 kHz` (`noiseSuppression: false`, `autoGainControl: false`, `echoCancellation: speakerAecMode`) -> `AudioWorkletNode('double-ender-processor', { chunkDurationSec: 2 })` -> zero-gain `GainNode(0)` -> `destination`. Flags `bluetoothWarning` when `baseLatencyMs + outputLatencyMs > 80`, requests optional Screen `WakeLockSentinel` during capture, and stamps each chunk with `mediaPositionAtChunkMs`, `serverUtcEstimatedMs`, and `deviceLatencyMs`.

## Work Guidance

- Keep `"DDPK"` v1 binary decoding in sync with `backend/internal/audio/peaks.go`.
- Never use `decodeAudioData` for full-episode track previews and never load all pending PCM buffers simultaneously during queue flush.

## Verification

- `cd frontend && pnpm exec vitest run src/__tests__/chunkBuffer.test.ts src/__tests__/peaks.test.ts`

## Child DOX Index

None.
