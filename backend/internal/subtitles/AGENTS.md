# backend/internal/subtitles

## Purpose

Pure-Go subtitle charset detection/decoding, multi-format parsing (ASS/SSA, SRT, VTT, MicroDVD, CSV), built-in style presets, and ASS/SRT/VTT/CSV generation.

## Ownership

- Owns `types.go`, `encoding.go`, `parse.go`, `speakers.go`, `generate.go`, `subtitles_test.go`.

## Local Contracts

- Zero internal package dependencies; all timestamps are integer milliseconds (`StartMs`, `EndMs`).
- **Encoding (`encoding.go`)**: supports hints `utf-8`, `windows-1251`, `utf-16le`, `utf-16be`; auto-detects UTF-8/UTF-16 BOM -> valid UTF-8 -> `windows-1251` fallback; normalizes line endings to `\n`.
- **Parsing (`parse.go`, `speakers.go`)**: no cue count cap (tested at 2,500+ cues); parses ASS `[Events]` dynamically by `Format:` columns preserving commas in dialogue text; skips ASS vector drawings (`{\p1}...`) and non-speech styles/speakers via `IsNonSpeechStyle`/`IsNonSpeechSpeaker`, and clears `*Default` speakers; `ExtractASSSourceMetrics` reads `[Script Info] PlayResY` and primary bottom-aligned dialogue style from `[V4+ Styles]`/`[V4 Styles]` into 1080p-normalized `SubtitleSourceMetrics` (`PlayResY`, `FontSize`, `MarginV`, `BottomOffset`, `DubDeskSize`, `LineHeight`); `speakers.go` provides `CleanSpeakerLabel` (strips combining stress marks, extracts trailing gender tags `м`/`ж` or short `ж1`/`м1`, formats numbered generic roles like `"Охранник 1"` / `"Растение (М)"`), `IsKnownDubberNickname`, `IsGenericRoleSpeaker`, and `IsKinshipOrModifiedSpeaker`; detects ASS -> VTT/SRT (filtering non-speaker colon prefixes such as chapter/preview labels and reporting verbs via `isPlausibleSRTSpeakerLabel`) -> MicroDVD (`23.976` fps) -> CSV (8+-col DubDesk or 3–4-col generic); strips BiDi/ASS `{...}`/HTML tags, filters ad cues, drops `EndMs <= StartMs`, and stable-sorts by `StartMs`.
- **Styles & export (`types.go`, `generate.go`)**: 5 `BuiltinPresets()` (`preset-default` [active default], `preset-anime`, `preset-cinema` [Montserrat 26px/700, `#deddda`, `box` 95%, `bottomOffset: 7`, `maxWidthPercent: 96`, `lineHeight: 1.22`, `matchOriginalVideo: true`], `preset-streaming`, `preset-teleprompter`), with camelCase `SubtitleStyle` JSON matching frontend (incl. optional `matchOriginalVideo` boolean). `ExportASS` outputs `1920x1080` v4.00+ (`&HAABBGGRR`, `BorderStyle=3` when background active, fontSize `round(FontSize * 1.9)`, `bottomPct` `0..35` with `0.5%` precision). `ExportCSV` emits UTF-8 BOM + 10-column Russian Excel casting sheet that round-trips through `Parse`.

## Work Guidance

- Keep this package pure Go with no filesystem, HTTP, or DB imports; preserve `SubtitleStyle` JSON parity with `frontend/src/utils/assClient.ts` and `SubtitleStylerPanel.vue`.

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/subtitles`

## Child DOX Index

None.
