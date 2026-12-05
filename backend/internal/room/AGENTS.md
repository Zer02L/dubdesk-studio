# backend/internal/room

## Purpose

Real-time WebSocket collaboration hub synchronizing transport state, NTP clock offsets, Syncplay file fingerprints, buffering barriers, and Ready-Barrier group recording across LAN participants.

## Ownership

- Owns `hub.go`, `room.go`, `client.go`, `protocol.go`, `room_test.go`.

## Local Contracts

- **Connection & isolation (`hub.go`, `client.go`)**: `Hub.ServeWS` upgrades via `coder/websocket` (`InsecureSkipVerify: true`), reading query params `name`, `role` (`host|actor|viewer`, default `actor`), `actorId`. Each room runs one coordinator goroutine; each client has a dedicated writer goroutine (`clientSendCap = 64`, `writeMsgTimeout = 3s`). Full send queues evict slow consumers (`StatusPolicyViolation`) without blocking peer delivery.
- **NTP clock sync**: `ping` frames are answered directly in `Client.runReader` (bypassing `room.inbound`) with `pong` (`Seq, T0, T1, T2` server `UnixMilli`) for minimal jitter.
- **Authoritative `AnchorState` (`protocol.go`, `room.go`)**: tracks `Revision`, `State` (`paused|playing|arming|recording|waiting_for`), `AnchorMediaSec`, `AnchorServerUtcMs`, `Rate` (`1.0`), `BufferingPolicy` (`strict|free_run`), `WaitingFor`, `VideoDeliveryMode` (`hub_hls|direct_cdn|syncplay`), and `HostFileFingerprint`.
- **Protocols**:
  - Client -> server: `ping`, `join`, `transport_cmd` (`play|pause|seek|rate|policy|delivery_mode`), `buffering` (under `strict` freezes `playing` playback in `waiting_for` until all buffering peers clear or disconnect; ignores paused/unchanged buffering states), `syncplay_fingerprint` (host sets canonical hash; mismatched peers receive `syncplay_mismatch`), `prepare_record`, `ready_ack`.
  - Ready-Barrier: `prepare_record` arms the room at `TargetMediaSec`, waits up to `readyBarrierTimeout = 3000ms` for `ready_ack` from armed/active actors, then calls `finishBarrier` setting `playing` with `preRollMs = 2400` and broadcasting `start_countdown` (with `TimedOutActors`) + `anchor_state`.
  - Server -> room broadcasts (`Hub.BroadcastEvent`, cap 64 non-blocking): `render_progress`, `master_detected`, `take_added`, `mpv_event`.

## Work Guidance

- Keep the `room.go` coordinator loop strictly non-blocking.
- Update `frontend/src/sync/roomClient.ts` whenever wire `Envelope` types or payload structs in `protocol.go` change.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/room`

## Child DOX Index

None.
