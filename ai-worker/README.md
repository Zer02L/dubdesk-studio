# DubDesk Optional AI Worker (`uv`)

Необязательный локальный Python-сервис для:

- **Demucs (`htdemucs`)** — выделение чистой инструментальной M&E-дорожки (`no_vocals`)
- **WhisperX** — выравнивание и транскрибация таймингов
- **DeepFilterNet** — студийная очистка голоса актёра от шума комнаты

Базовый DubDesk Studio полностью работает без этого пакета.

## Запуск через `uv`

```bash
cd ai-worker
uv sync --extra all
uv run uvicorn app:app --host 127.0.0.1 --port 8787
```
