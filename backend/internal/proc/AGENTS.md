# backend/internal/proc

## Purpose

Cross-platform child process supervisor ensuring FFmpeg and `mpv` process trees terminate cleanly without orphan processes on cancellation or server shutdown.

## Ownership

- Owns `proc.go`, `proc_unix.go` (`//go:build !windows`), `proc_windows.go` (`//go:build windows`), `proc_test.go`.

## Local Contracts

- `Supervisor` tracks active `*GroupCmd` children (`Start`, `ActiveCount`, `Shutdown`).
- **OS isolation**: Unix (`proc_unix.go`) sets `SysProcAttr{Setpgid: true}` and kills via `syscall.Kill(-pid, SIGKILL)`. Windows (`proc_windows.go`) sets `CREATE_NEW_PROCESS_GROUP` and attaches a Job Object configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.
- **Graceful stop**: `GracefulStop(timeout)` (default `300ms`; context cancel uses `500ms`) writes `"q\n"` to piped `Stdin` (allowing FFmpeg to finalize container headers) before escalating to `Kill()`.
- **Shutdown**: `Supervisor.Shutdown(ctx)` runs `GracefulStop(300ms)` concurrently across all active children and hard-kills any remaining children if `ctx` expires.

## Work Guidance

- Keep Unix and Windows helper signatures identical; always kill and reap immediately if `attachProcessGroup` fails after `cmd.Start()`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/proc`

## Child DOX Index

None.
