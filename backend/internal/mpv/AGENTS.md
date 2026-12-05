# backend/internal/mpv

## Purpose

Cross-platform JSON IPC bridge driving an optional local `mpv` external video monitor with bidirectional transport sync and live subtitle reload.

## Ownership

- Owns `mpv.go`, `client.go`, `ipc_unix.go` (`//go:build !windows`), `ipc_windows.go` (`//go:build windows`), `mpv_test.go`.

## Local Contracts

- `MpvBridge` interface: `Start`, `Seek`, `SetPaused`, `SetRate`, `ReloadSubtitles`, `Events() <-chan MpvEvent`, `Close`.
- **IPC transport**: Unix domain socket `<TempDir>/dubdesk-mpv-<pid>-<session>.sock` (`ipc_unix.go`) or Windows named pipe `\\.\pipe\dubdesk-mpv-<pid>-<session>` via `go-winio` (`ipc_windows.go`), both with `2s` dial timeout; `Start` retries dial every `75ms` up to `4s`.
- **Process & scanner (`client.go`)**: spawns `mpv` through `proc.Supervisor.Start` (`--idle=yes --keep-open=yes --force-window=yes --input-ipc-server=...`), observes `time-pos`, `pause`, `speed`; uses `bufio.Scanner` with `maxIPCScannerBuffer = 2 MiB` (prevents `ErrTooLong` on large `track-list` JSON lines); emits `MpvEvent{Type: "closed"}` on EOF.
- **Echo suppression**: suppresses inbound `time-pos` (`|Δ| < 0.08`), `pause`, and `speed` (`|Δ| < 0.01`) for `echoWindow = 150ms` after outbound commands to prevent feedback loops with the web UI.
- **Cleanup**: `Close()` is idempotent — sends `quit` (`300ms` deadline), closes IPC connection, cancels context, calls `GracefulStop(300ms)`, and removes the Unix socket file.

## Work Guidance

- Always spawn `mpv` via `proc.Supervisor`; preserve Unix/Windows build-tag parity when updating IPC helpers.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/mpv`

## Child DOX Index

None.
