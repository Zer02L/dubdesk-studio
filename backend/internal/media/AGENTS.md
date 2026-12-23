# backend/internal/media

## Purpose

FFmpeg/ffprobe discovery and hardware-encoder probing, container/codec tier analysis, MKV attachment extraction, local fMP4 HLS proxy orchestration, and two-stage FFmpeg render queue.

## Ownership

- Owns `env.go`, `fonts.go`, `probe.go`, `hls.go`, `render.go`, `voice_sample.go`, `media_test.go`.

## Local Contracts

- **Discovery (`env.go`)**: `Detector` caches FFmpeg/ffprobe resolution (explicit flag -> `DUBDESK_FFMPEG_PATH`/`DUBDESK_FFPROBE_PATH` -> `<dataDir>/settings.json` -> `PATH` -> local `bin/` -> Linux `/nix/store/*-ffmpeg*-bin/bin`, sibling ffprobe resolution) and probes HW encoders (`h264_nvenc`, `h264_vaapi`, `h264_videotoolbox`, `h264_qsv` -> fallback `libx264`). `Configure(..., rescanOnly=false)` atomically persists `<dataDir>/settings.json`.
- **Fonts & probing (`fonts.go`, `probe.go`)**: allowlisted font extensions `.ttf/.otf/.ttc/.woff/.woff2`; `ExtractMKVFonts` runs `-dump_attachment:t ""`. `Probe` defaults FPS to `24000/1001`, skips `mjpeg`/`png`, classifies 8-bit `h264/vp9/av1` -> `Tier1Remux` and 10/12-bit or `hevc/mpeg4/vc1` -> `Tier2Transcode`.
- **HLS proxy (`hls.go`)**: `HLSManager` keeps at most one supervised FFmpeg per `ProjectID`, stops any prior session (`GracefulStop(400ms)`), recreates `ProxyDir`, places `-ss` before `-i` when `StartSec > 0.5`, supports optional `TargetHeight` (`1080`/`720`/`480` via `scale=-2:min(ih\,<h>)` transcoding, defaulting to `720` when `LowBitrate720p` is set), and emits 4s fMP4 HLS (`init.mp4`, `seg_%05d.m4s`, `playlist.m3u8`) + AAC `192k` stereo.
- **Two-stage render (`render.go`)**: `RenderQueue` serializes renders with semaphore `cap = 1` and always deletes `workDir` (`defer os.RemoveAll`). Filter graphs always use external script files (`-/filter_complex` on FFmpeg >= 7, `-filter_complex_script` on FFmpeg < 7, cached per `ffmpegPath`) to avoid Windows command-line and FD limits. Stage A batches `<= MaxBatchInputs (25)` clips per actor (`48kHz stereo pcm_s16le`, `15ms` `afade`, `amix=normalize=0`). Stage B mixes actor stems + `sidechaincompress` ducking (`AAC 256k`), optional ASS burn-in with `fontsdir`, and `-progress pipe:1` throttled to `<= 4 Hz`.
- **Voice samples (`voice_sample.go`)**: `SelectOriginalAudioStreamIndex` picks the original audio stream ordinal in multi-track containers (`jpn`/`eng`/original over Russian dubs and commentary). `BuildVoiceSampleArgs` + `ExtractVoiceSample` slice mono AAC `.m4a` (`24kHz`, `64k`, `+faststart`) via `proc.Supervisor` with `-ss` before `-i`, `asetpts=PTS-STARTPTS` before `afade`, `-f hls -extension_picky 0` (auto-detected & cached per `ffmpegPath`) for proxied HLS/DASH inputs, CDN `User-Agent`/`Referer` headers for direct non-loopback HTTPS streams, and atomic temp-file rename.

## Work Guidance

- Spawn all FFmpeg/ffprobe long-running processes through `proc.Supervisor`; never pass large filter graphs inline on the command line.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/media`
- `cd backend && DUBDESK_REQUIRE_FFMPEG=1 CGO_ENABLED=0 go test -count=1 ./internal/media` (enforces synthetic `ffmpeg` pipeline tests without skipping)

## Child DOX Index

None.
