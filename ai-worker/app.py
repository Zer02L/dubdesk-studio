"""Optional DubDesk Studio AI Worker (Demucs M&E, WhisperX, DeepFilterNet).

Enforces strict GPU concurrency=1, explicit VRAM eviction between task types,
low-VRAM safe defaults (demucs --segment 7, whisperx --compute_type int8),
and automatic CUDA -> MPS -> CPU fallback.
"""

from __future__ import annotations

import asyncio
import gc
import importlib
import logging
import os
import shutil
import uuid
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from fastapi import FastAPI, HTTPException
from pydantic import BaseModel

logger = logging.getLogger("dubdesk.ai_worker")

app = FastAPI(title="DubDesk AI Worker", version="0.1.0")
gpu_semaphore = asyncio.Semaphore(1)
_background_tasks: set[asyncio.Task[None]] = set()


def _load_torch() -> Any | None:
    try:
        return importlib.import_module("torch")
    except ImportError:
        return None


def detect_device() -> tuple[str, str]:
    torch_mod = _load_torch()
    if torch_mod is None:
        return "cpu", "int8"
    try:
        if torch_mod.cuda.is_available():
            return "cuda", "float16"
        mps = getattr(torch_mod.backends, "mps", None)
        if mps and mps.is_available():
            return "mps", "float16"
    except (RuntimeError, AttributeError, OSError) as exc:
        logger.debug("torch device detection failed: %s", exc)
    return "cpu", "int8"


def free_vram() -> None:
    gc.collect()
    torch_mod = _load_torch()
    if torch_mod is None:
        return
    try:
        if torch_mod.cuda.is_available():
            torch_mod.cuda.empty_cache()
    except (RuntimeError, AttributeError, OSError) as exc:
        logger.debug("torch empty_cache failed: %s", exc)


@dataclass
class JobState:
    job_id: str
    kind: str
    status: str = "queued"
    progress: float = 0.0
    output_path: str = ""
    error: str = ""
    result: Any = field(default=None)


jobs: dict[str, JobState] = {}


class DemucsRequest(BaseModel):
    input_path: str
    output_dir: str
    segment: int = 7


class WhisperXRequest(BaseModel):
    input_path: str
    language: str = "ja"


class DenoiseRequest(BaseModel):
    input_path: str
    output_path: str


def _spawn_background_task(coro: Any) -> None:
    task = asyncio.create_task(coro)
    _background_tasks.add(task)
    task.add_done_callback(_background_tasks.discard)


@app.get("/health")
def health() -> dict[str, Any]:
    device, _ = detect_device()
    models = []
    if shutil.which("demucs"):
        models.append("htdemucs")
    if shutil.which("whisperx"):
        models.append("whisperx")
    if shutil.which("deepFilter"):
        models.append("deepfilternet")
    return {"status": "ok", "device": device, "models": models}


@app.get("/jobs/{job_id}")
def get_job(job_id: str) -> dict[str, Any]:
    job = jobs.get(job_id)
    if not job:
        raise HTTPException(status_code=404, detail="job not found")
    return {
        "job_id": job.job_id,
        "kind": job.kind,
        "status": job.status,
        "progress": job.progress,
        "output_path": job.output_path,
        "error": job.error,
        "result": job.result,
    }


async def run_demucs_task(job: JobState, req: DemucsRequest) -> None:
    async with gpu_semaphore:
        job.status = "running"
        job.progress = 0.1
        try:
            device, _ = detect_device()
            out_dir = Path(req.output_dir)
            out_dir.mkdir(parents=True, exist_ok=True)
            cmd = [
                "demucs",
                "-n",
                "htdemucs",
                "--two-stems=vocals",
                "--segment",
                str(max(4, req.segment)),
                "-d",
                "cuda" if device == "cuda" else "cpu",
                "-o",
                str(out_dir),
                req.input_path,
            ]
            proc = await asyncio.create_subprocess_exec(
                *cmd, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE
            )
            _, stderr = await proc.communicate()
            if proc.returncode != 0:
                raise RuntimeError(stderr.decode("utf-8", errors="replace").strip() or "demucs failed")
            stem_name = Path(req.input_path).stem
            me_wav = out_dir / "htdemucs" / stem_name / "no_vocals.wav"
            job.output_path = str(me_wav)
            job.progress = 1.0
            job.status = "completed"
        except Exception as exc:  # noqa: BLE001 -- job boundary converts subprocess/OS errors into job failure
            job.status = "failed"
            job.error = str(exc)
        finally:
            free_vram()


async def run_whisperx_task(job: JobState, req: WhisperXRequest) -> None:
    async with gpu_semaphore:
        job.status = "running"
        job.progress = 0.1
        try:
            device, default_compute = detect_device()
            compute_type = "int8" if device != "cuda" else os.environ.get("WHISPERX_COMPUTE", "int8")
            out_dir = Path(req.input_path).parent / "whisperx_out"
            out_dir.mkdir(parents=True, exist_ok=True)
            cmd = [
                "whisperx",
                req.input_path,
                "--language",
                req.language,
                "--compute_type",
                compute_type if compute_type else default_compute,
                "--device",
                "cuda" if device == "cuda" else "cpu",
                "--output_dir",
                str(out_dir),
                "--output_format",
                "srt",
            ]
            proc = await asyncio.create_subprocess_exec(
                *cmd, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE
            )
            _, stderr = await proc.communicate()
            if proc.returncode != 0:
                raise RuntimeError(stderr.decode("utf-8", errors="replace").strip() or "whisperx failed")
            job.output_path = str(out_dir / (Path(req.input_path).stem + ".srt"))
            job.progress = 1.0
            job.status = "completed"
        except Exception as exc:  # noqa: BLE001 -- job boundary converts subprocess/OS errors into job failure
            job.status = "failed"
            job.error = str(exc)
        finally:
            free_vram()


async def run_denoise_task(job: JobState, req: DenoiseRequest) -> None:
    async with gpu_semaphore:
        job.status = "running"
        job.progress = 0.1
        try:
            cmd = ["deepFilter", req.input_path, "-o", str(Path(req.output_path).parent)]
            proc = await asyncio.create_subprocess_exec(
                *cmd, stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.PIPE
            )
            _, stderr = await proc.communicate()
            if proc.returncode != 0:
                raise RuntimeError(stderr.decode("utf-8", errors="replace").strip() or "deepFilter failed")
            job.output_path = req.output_path
            job.progress = 1.0
            job.status = "completed"
        except Exception as exc:  # noqa: BLE001 -- job boundary converts subprocess/OS errors into job failure
            job.status = "failed"
            job.error = str(exc)
        finally:
            free_vram()


@app.post("/jobs/demucs")
async def start_demucs(req: DemucsRequest) -> dict[str, Any]:
    job_id = "ai-" + uuid.uuid4().hex[:10]
    job = JobState(job_id=job_id, kind="demucs")
    jobs[job_id] = job
    _spawn_background_task(run_demucs_task(job, req))
    return get_job(job_id)


@app.post("/jobs/whisperx")
async def start_whisperx(req: WhisperXRequest) -> dict[str, Any]:
    job_id = "ai-" + uuid.uuid4().hex[:10]
    job = JobState(job_id=job_id, kind="whisperx")
    jobs[job_id] = job
    _spawn_background_task(run_whisperx_task(job, req))
    return get_job(job_id)


@app.post("/jobs/denoise")
async def start_denoise(req: DenoiseRequest) -> dict[str, Any]:
    job_id = "ai-" + uuid.uuid4().hex[:10]
    job = JobState(job_id=job_id, kind="denoise")
    jobs[job_id] = job
    _spawn_background_task(run_denoise_task(job, req))
    return get_job(job_id)


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="127.0.0.1", port=8787)
