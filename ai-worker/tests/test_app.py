from __future__ import annotations

import asyncio
from pathlib import Path
from typing import Any

import pytest
from fastapi.testclient import TestClient

import app as app_mod


class _FakeProc:
    def __init__(self, returncode: int = 0, stderr: bytes = b"") -> None:
        self.returncode = returncode
        self._stderr = stderr

    async def communicate(self) -> tuple[bytes, bytes]:
        await asyncio.sleep(0)
        return b"", self._stderr


@pytest.fixture(autouse=True)
def _clear_jobs() -> Any:
    app_mod.jobs.clear()
    yield
    app_mod.jobs.clear()


def test_health_reports_device_and_available_models(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(app_mod, "detect_device", lambda: ("cpu", "int8"))
    monkeypatch.setattr(
        app_mod.shutil,
        "which",
        lambda name: f"/usr/bin/{name}" if name in {"demucs", "deepFilter"} else None,
    )

    with TestClient(app_mod.app) as client:
        resp = client.get("/health")

    assert resp.status_code == 200
    payload = resp.json()
    assert payload == {"status": "ok", "device": "cpu", "models": ["htdemucs", "deepfilternet"]}


def test_get_job_not_found() -> None:
    with TestClient(app_mod.app) as client:
        resp = client.get("/jobs/ai-doesnotexist")

    assert resp.status_code == 404


def test_demucs_job_clamps_segment_and_matches_go_contract(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    recorded_cmds: list[tuple[str, ...]] = []

    async def fake_exec(*cmd: str, **_kwargs: Any) -> _FakeProc:
        recorded_cmds.append(cmd)
        return _FakeProc(returncode=0)

    monkeypatch.setattr(app_mod, "detect_device", lambda: ("cpu", "int8"))
    monkeypatch.setattr(app_mod.asyncio, "create_subprocess_exec", fake_exec)

    input_wav = tmp_path / "episode01.wav"
    out_dir = tmp_path / "out"

    with TestClient(app_mod.app) as client:
        start_resp = client.post(
            "/jobs/demucs",
            json={"input_path": str(input_wav), "output_dir": str(out_dir), "segment": 2},
        )
        assert start_resp.status_code == 200
        started = start_resp.json()
        job_id = started["job_id"]
        assert job_id.startswith("ai-")
        assert set(started.keys()) == {
            "job_id",
            "kind",
            "status",
            "progress",
            "output_path",
            "error",
            "result",
        }

        poll_resp = client.get(f"/jobs/{job_id}")
        assert poll_resp.status_code == 200
        finished = poll_resp.json()

    assert finished["status"] == "completed"
    assert finished["kind"] == "demucs"
    assert finished["progress"] == pytest.approx(1.0)
    assert finished["error"] == ""
    assert finished["output_path"] == str(out_dir / "htdemucs" / "episode01" / "no_vocals.wav")
    assert len(recorded_cmds) == 1
    cmd = recorded_cmds[0]
    assert cmd[0] == "demucs"
    assert "--segment" in cmd
    assert cmd[cmd.index("--segment") + 1] == "4"
    assert cmd[cmd.index("-d") + 1] == "cpu"


def test_whisperx_and_denoise_jobs(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    recorded_cmds: list[tuple[str, ...]] = []

    async def fake_exec(*cmd: str, **_kwargs: Any) -> _FakeProc:
        recorded_cmds.append(cmd)
        return _FakeProc(returncode=0)

    monkeypatch.setattr(app_mod, "detect_device", lambda: ("cuda", "float16"))
    monkeypatch.setenv("WHISPERX_COMPUTE", "int8")
    monkeypatch.setattr(app_mod.asyncio, "create_subprocess_exec", fake_exec)

    audio_in = tmp_path / "dialogue.wav"
    denoise_out = tmp_path / "clean" / "dialogue_clean.wav"

    with TestClient(app_mod.app) as client:
        wx_resp = client.post("/jobs/whisperx", json={"input_path": str(audio_in), "language": "ja"})
        assert wx_resp.status_code == 200
        wx_job = client.get(f"/jobs/{wx_resp.json()['job_id']}").json()

        dn_resp = client.post(
            "/jobs/denoise",
            json={"input_path": str(audio_in), "output_path": str(denoise_out)},
        )
        assert dn_resp.status_code == 200
        dn_job = client.get(f"/jobs/{dn_resp.json()['job_id']}").json()

    assert wx_job["status"] == "completed"
    assert wx_job["output_path"] == str(tmp_path / "whisperx_out" / "dialogue.srt")
    assert dn_job["status"] == "completed"
    assert dn_job["output_path"] == str(denoise_out)

    wx_cmd, dn_cmd = recorded_cmds
    assert wx_cmd[0] == "whisperx"
    assert wx_cmd[wx_cmd.index("--language") + 1] == "ja"
    assert wx_cmd[wx_cmd.index("--compute_type") + 1] == "int8"
    assert wx_cmd[wx_cmd.index("--device") + 1] == "cuda"
    assert wx_cmd[wx_cmd.index("--output_format") + 1] == "srt"
    assert dn_cmd == ("deepFilter", str(audio_in), "-o", str(denoise_out.parent))


def test_nonzero_exit_code_marks_job_failed(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    async def failing_exec(*_cmd: str, **_kwargs: Any) -> _FakeProc:
        return _FakeProc(returncode=2, stderr=b"CUDA out of memory")

    monkeypatch.setattr(app_mod, "detect_device", lambda: ("cpu", "int8"))
    monkeypatch.setattr(app_mod.asyncio, "create_subprocess_exec", failing_exec)

    with TestClient(app_mod.app) as client:
        resp = client.post(
            "/jobs/demucs",
            json={"input_path": str(tmp_path / "a.wav"), "output_dir": str(tmp_path / "out")},
        )
        assert resp.status_code == 200
        job = client.get(f"/jobs/{resp.json()['job_id']}").json()

    assert job["status"] == "failed"
    assert "CUDA out of memory" in job["error"]


def test_gpu_semaphore_serializes_concurrent_jobs(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> None:
    active = 0
    max_active = 0

    class _SlowFakeProc:
        returncode = 0

        async def communicate(self) -> tuple[bytes, bytes]:
            nonlocal active, max_active
            active += 1
            max_active = max(max_active, active)
            try:
                await asyncio.sleep(0.03)
                return b"", b""
            finally:
                active -= 1

    async def slow_exec(*_cmd: str, **_kwargs: Any) -> _SlowFakeProc:
        return _SlowFakeProc()

    monkeypatch.setattr(app_mod, "detect_device", lambda: ("cpu", "int8"))
    monkeypatch.setattr(app_mod.asyncio, "create_subprocess_exec", slow_exec)

    async def run_two() -> tuple[app_mod.JobState, app_mod.JobState]:
        j1 = app_mod.JobState(job_id="ai-1", kind="demucs")
        j2 = app_mod.JobState(job_id="ai-2", kind="demucs")
        req1 = app_mod.DemucsRequest(input_path=str(tmp_path / "1.wav"), output_dir=str(tmp_path / "o1"))
        req2 = app_mod.DemucsRequest(input_path=str(tmp_path / "2.wav"), output_dir=str(tmp_path / "o2"))
        await asyncio.gather(app_mod.run_demucs_task(j1, req1), app_mod.run_demucs_task(j2, req2))
        return j1, j2

    job1, job2 = asyncio.run(run_two())
    assert max_active == 1
    assert job1.status == "completed"
    assert job2.status == "completed"
