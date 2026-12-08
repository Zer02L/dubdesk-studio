# ai-worker

## Purpose

Optional standalone Python FastAPI worker offloading GPU/CPU audio AI tasks (Demucs M&E separation, WhisperX alignment/transcription, DeepFilterNet denoising) so the core Go binary remains dependency-free.

## Ownership

- Owns `app.py` (ASGI `app`, `__main__`), `pyproject.toml` (`dubdesk-ai-worker`, Python `>=3.10,<3.13`, `uv` extras `demucs`, `whisperx`, `denoise`, `all`, dev group `pytest`/`httpx`, plus `ruff`/`ty`/`pytest` config), `tests/test_app.py`, and `README.md`.
- Paired with Go client `backend/internal/ai/client.go`.

## Local Contracts

- Default bind `127.0.0.1:8787` (matches Go `--ai-worker-url` default). Launch via `uv sync --extra all && uv run uvicorn app:app --host 127.0.0.1 --port 8787`.
- Endpoints (`app.py`):
  - `GET /health` -> `{"status":"ok","device":"cuda|mps|cpu","models":[...]}` (checks `shutil.which` for `demucs`, `whisperx`, `deepFilter`).
  - `GET /jobs/{job_id}` -> `JobState` (`job_id` `"ai-<10hex>"`, `kind`, `status`: `queued|running|completed|failed`, `progress`: `0.0 -> 0.1 -> 1.0`, `output_path`, `error`, `result`); returns `404` if unknown.
  - `POST /jobs/demucs` (`DemucsRequest`: `input_path`, `output_dir`, `segment=7`) -> runs `demucs -n htdemucs --two-stems=vocals --segment max(4,segment) -d <cuda|cpu> -o <out_dir> <input_path>`, writes `<out_dir>/htdemucs/<stem>/no_vocals.wav`.
  - `POST /jobs/whisperx` (`WhisperXRequest`: `input_path`, `language="ja"`) -> runs `whisperx ... --compute_type <type> --device <cuda|cpu> --output_dir <parent>/whisperx_out --output_format srt`.
  - `POST /jobs/denoise` (`DenoiseRequest`: `input_path`, `output_path`) -> runs `deepFilter <input_path> -o <output_path.parent>` (`deepFilter -o <dir>` writes `<dir>/<input_basename>`, does not rename to `output_path` or `mkdir` parent).
- Concurrency & VRAM: global `gpu_semaphore = asyncio.Semaphore(1)` serializes all jobs; `finally: free_vram()` runs `gc.collect()` + `torch.cuda.empty_cache()`.
- Device & env: `detect_device()` lazy-imports `torch` (`cuda -> mps -> cpu`), while Demucs/WhisperX CLI invocations pass `"cuda"` only on CUDA and `"cpu"` otherwise (including MPS). `WHISPERX_COMPUTE` overrides CUDA compute type (default `"int8"`, empty string falls back to `"float16"`; non-CUDA is always `"int8"`).
- State & errors: `jobs` is an unbounded in-memory dict; `POST /jobs/*` schedules `asyncio.create_task` without pre-validating binaries/files and records subprocess/OS failures in `job.status = "failed"` and `job.error`.

## Work Guidance

- Keep this package strictly optional; base DubDesk Studio must operate without `ai-worker` running.

## Verification

- `mise run check:ai` (`uv sync --group dev`, `ruff check .`, `ruff format --check .`, `ty check --python .venv .`, `uv run --group dev pytest -q`) without requiring GPU/PyTorch.

## Child DOX Index

None.
