# backend/internal/export

## Purpose

Pure-Go portable DAW/NLE project exporter generating REAPER `.RPP`, OpenTimelineIO `.otio`, and `_stems.zip` archives.

## Ownership

- Owns `rpp.go`, `otio.go`, `zip.go`, `export_test.go`.

## Local Contracts

- Zero internal package dependencies.
- **Strict portable paths (`ValidateExportPaths`)**: every non-empty `VideoRelPath`, `MERelPath`, `Item.RelPath`, and ZIP `extraFiles` key must be a relative POSIX path (rejects `\`, leading `/`, drive letters, `.`/`..` traversal -> `ErrInvalidExportPath`). `WriteStemsZip` additionally confirms disk files resolve strictly inside `projectRoot`.
- **Timebase**: rational `FPSNum/FPSDen` defaulting to `24000/1001`, sample rate `48000`.
- **REAPER `.RPP` (`rpp.go`)**: UTF-8 **without BOM**, REAPER `7.0`, `PROJRATE %.9f`, colors encoded as `0x01BBGGRR` (`RGBHexToReaperColor`), cue regions, muted Video Reference track, M&E track, Dialogue Notes empty-item `<NOTES>` track, and actor stem tracks (`SOFFS`, `15ms` fades, `<SOURCE>` mapped by extension).
- **OTIO (`otio.go`) & ZIP (`zip.go`)**: `Timeline.1` with `RationalTime.1` frames, `ORANGE` cue markers on Video Reference track, DubDesk clip metadata; ZIP packages `exports/<slug>.{rpp,otio}`, `extraFiles`, and deduplicated audio assets at relative POSIX paths.

## Work Guidance

- Never emit absolute filesystem paths or a UTF-8 BOM in `.RPP`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/export`

## Child DOX Index

None.
