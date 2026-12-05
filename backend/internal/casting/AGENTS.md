# backend/internal/casting

## Purpose

Pure-Go voice gender inference, rapid character-switch conflict detection, actor workload analysis, and greedy cast auto-balancing.

## Ownership

- Owns `gender.go`, `workload.go`, `casting_test.go`.

## Local Contracts

- Zero internal package dependencies; normalized gender domain `"male" | "female" | "neutral"` (or `""`).
- **Gender inference (`gender.go`)**: `InferActorGender` (explicit -> voice-type regex -> name dictionaries -> `neutral`); `InferCharacterGender` (explicit -> note regex -> neutral role prefixes -> honorifics/suffixes -> name/alias dictionaries -> RU 1st-person past-tense cue voting -> Cyrillic/JP/Latin ending heuristics with `maleAEndings` exceptions -> `neutral`).
- **Conflicts & workload (`workload.go`)**: `DetectConflicts` flags adjacent cues for the same actor on **different** characters with gap `< ConflictMinGapMs (800ms)` (same-character back-to-back cues never conflict). `ComputeWorkloads` floors cue durations at `100ms` and classifies `"free" | "balanced" | "heavy"` (`sharePercent > min(60, avgFairShare*1.45) || len(Conflicts) > 0`).
- **Auto-balancing**: `AutoBalance` sorts gendered targets first then descending speech duration, greedily minimizing `genderPenalty (0 / 40 / 100000) + newConflicts*500 + curLoadSec`.

## Work Guidance

- Keep logic deterministic and pure; preserve `ConflictMinGapMs = 800` parity with frontend workload display (`ActorWorkloadPanel.vue`).

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/casting`

## Child DOX Index

None.
