# backend/cmd/dubdesk

## Purpose

Main executable entrypoint wiring all backend services, serving the embedded frontend (or Vite dev proxy), managing local self-signed TLS, and handling graceful shutdown.

## Ownership

- Owns `main.go`, `assets.go`, `assets_test.go`, `tls.go`, and `dist/.keep` (built UI files under `dist/` are gitignored).

## Local Contracts

- **CLI flags (`main.go`)**: `--addr` (`127.0.0.1:8080`), `--data-dir` (`$DUBDESK_DATA_DIR` or `.dubdesk-data`), `--dev-proxy`, `--tls-cert`, `--tls-key`, `--self-signed-https`, `--ai-worker-url` (`http://127.0.0.1:8787`), `--ffmpeg-path`, `--ffprobe-path`, `--mpv-path`, `--open`, `--lan` (binds `0.0.0.0:8080` only when `--addr` was not explicitly passed), `--dump-openapi` (fast-path dumps OpenAPI 3.1 JSON via `api.NewServer(api.Dependencies{Version: version}).OpenAPIJSON()` + `store.AtomicWriteFile` and exits without touching SQLite or disk), `--version` (prints `version` and exits without touching SQLite or disk).
- **Port fallback**: `listenWithFallback` probes ports `8081..8090` on the same host when `--addr` is omitted and `8080` is occupied.
- **Embedded assets (`assets.go`)**: unconditional `//go:embed all:dist` (requires `dist/.keep`); registers `.wasm` -> `application/wasm`; serves `assets/*` with `Cache-Control: public, max-age=31536000, immutable` and `index.html`/SPA fallback with `Cache-Control: no-cache`; `--dev-proxy` switches to `httputil.NewSingleHostReverseProxy`.
- **Self-signed TLS (`tls.go`)**: `ensureSelfSignedCert(<dataDir>/certs)` generates/reuses an ECDSA P-256 certificate (`dubdesk-local.crt` `0644`, `dubdesk-local.key` `0600`, 365d validity) with SANs for `localhost`, `dubdesk.local`, `127.0.0.1`, `::1`, and all non-loopback IPv4 interface addresses.
- **Wiring & shutdown (`main.go`)**: boots `store.Open` -> `ProjectFS` -> `proc.Supervisor` -> `media.Detector` -> `room.Hub` -> `ReaperWatcher` (`400ms` debounce; computes peaks, inserts `daw_master` audio track `#10B981`, broadcasts WS `"master_detected"`) -> `catalog.Service` (6 built-in providers + `<dataDir>/providers/*.json` manifests + discovery/enrichment + `SeasonalRecommendationService` [Shikimori primary / Jikan fallback]) -> `HLSManager`/`RenderQueue`/`DiskChunkStore` -> `http.Server{ReadHeaderTimeout: 10s}`. Shutdown on `SIGINT`/`SIGTERM`: `httpServer.Shutdown(5s)` -> `srv.CloseMPVAll` -> `sup.Shutdown(3s)` -> `db.Close()` -> `ln.Close()`.

## Work Guidance

- Preserve `dist/.keep` in Git so embedded builds succeed before frontend compilation.
- Never initialize SQLite or external processes on the `--dump-openapi` fast-path.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./cmd/dubdesk`

## Child DOX Index

None.
