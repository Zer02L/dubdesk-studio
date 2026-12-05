# backend

## Purpose

Pure-Go (`CGO_ENABLED=0`, Go 1.27) backend module (`github.com/dubdesk/dubdesk-studio/backend`) hosting the DubDesk REST/OpenAPI API, WebSocket room hub, SQLite WAL store, FFmpeg/mpv media pipeline, catalog discovery, DAW export, and embedded Vue SPA binary.

## Ownership

- Owns `go.mod`, `go.sum`, `Makefile`, `sqlc.yaml`, build output `dist/`, and the `cmd/` directory wrapper (`cmd/dubdesk/` is the sole binary).
- Delegates binary entrypoint details to [cmd/dubdesk/AGENTS.md](cmd/dubdesk/AGENTS.md) and domain/infrastructure packages to [internal/AGENTS.md](internal/AGENTS.md).

## Local Contracts

- `CGO_ENABLED=0` is mandatory across all dependencies (`modernc.org/sqlite`, zero CGo files allowed).
- Codegen: `sqlc.yaml` generates `internal/store/sqlc/*.go` from `internal/store/migrations/` and `internal/store/queries/` (`emit_json_tags: true`, `emit_empty_slices: true`, `database/sql`). Never hand-edit `internal/store/sqlc/`.
- Frontend embedding: `make build-frontend` / `mise run build:frontend` copies `../frontend/dist/.` into `cmd/dubdesk/dist/` while preserving `cmd/dubdesk/dist/.keep` so `//go:embed all:dist` always compiles.
- Cross-compilation: `make release` builds `linux/amd64`, `linux/arm64`, `windows/amd64`, and `darwin/arm64` binaries with `-trimpath -ldflags="-s -w -X main.version=$(VERSION)"`.

## Work Guidance

- Keep one consolidated `<pkg>_test.go` per package.
- Run `mise run openapi` whenever Huma REST routes or DTOs change, and `mise run sqlc` whenever SQL queries or migrations change.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./...` (`make test` / `mise run test:backend`)
- `cd backend && make lint-cgo` (`mise run lint:cgo`)
- `cd backend && CGO_ENABLED=0 golangci-lint run ./...` (`mise run lint:backend`)
- `cd backend && CGO_ENABLED=0 govulncheck ./...` (`make vuln` / `mise run vuln`)

## Child DOX Index

- [cmd/dubdesk/AGENTS.md](cmd/dubdesk/AGENTS.md) — CLI entrypoint, service wiring, embedded SPA serving, and local self-signed TLS.
- [internal/AGENTS.md](internal/AGENTS.md) — Internal package layering, thin `ai/` client, and domain/infrastructure package index.
