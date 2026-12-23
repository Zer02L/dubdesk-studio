# backend/internal/casting

## Purpose

Pure-Go voice gender inference, rapid character-switch conflict detection, actor workload analysis, and greedy cast auto-balancing.

## Ownership

- Owns `gender.go`, `workload.go`, `voice_samples.go`, `casting_test.go`.

## Local Contracts

- Zero internal package dependencies; normalized gender domain `"male" | "female" | "neutral"` (or `""`).
- **Gender inference (`gender.go`)**: `InferActorGender` (explicit -> voice-type regex -> name/patronymic/surname scoring -> ending heuristics -> `neutral`); `InferCharacterGender` (explicit -> note hit voting -> JP kinship/honorifics with male `-chan`/`-тян` priority -> neutral role prefixes unless gendered title -> strong RU/EN titles -> name/alias token & RU patronymic/surname scoring -> RU/EN 1st-person dialogue cue voting -> Cyrillic/JP/Latin ending heuristics skipping `japaneseSurnames` and `maleAEndings` -> weak profession titles -> `neutral`); `AutoClassifyCharactersGender` re-evaluates `"neutral"` characters when `forceRedetect == false` while preserving explicit `"male" | "female"`.
- **Conflicts & workload (`workload.go`)**: `DetectConflicts` flags adjacent cues for the same actor on **different** characters with gap `< ConflictMinGapMs (800ms)` (same-character back-to-back cues never conflict). `ComputeWorkloads` floors cue durations at `100ms` and classifies `"free" | "balanced" | "heavy"` (`sharePercent > min(60, avgFairShare*1.45) || len(Conflicts) > 0`).
- **Episode scope**: `charactersWithCues` restricts distribution and workload to characters with cues in the current episode; whole-title extras keep their existing `ActorID` and never take actor slots, even with `reassignAll`. When zero characters have cues linked yet (e.g. subtitles without speaker prefixes), `AutoBalance` and `ComputeWorkloads` fall back to all project characters (using a nominal `1000ms` weight per character in `AutoBalance`) so roles can still be distributed and displayed.
- **Auto-balancing**: `AutoBalance` precomputes pairwise `<minGapMs` conflict counts and voice-type affinity, places gendered/high-conflict/high-duration targets greedily, then runs 1-move + 1-swap local search minimizing `genderPenalty (0 / 40 / 100000) + voiceAffinity + conflicts*500 + extraMainRoles*15 + loadVariance`.
- **Voice sample selection (`voice_samples.go`)**: `SelectVoiceSampleCandidates` picks up to `DefaultMaxVoiceSamples (3)` clean, non-overlapping dialogue cues per character (`2.2..6.5s` sweet spot peaking near `3.8s`, neighbor-clamped `-150/+200ms` padding, `800..7000ms` clip bounds, dialogue-text quality scoring, and temporal spread across the episode).

## Work Guidance

- Keep logic deterministic and pure; preserve `ConflictMinGapMs = 800` parity with frontend workload display (`ActorWorkloadPanel.vue`).

## Verification

- `cd backend && CGO_ENABLED=0 go test -count=1 ./internal/casting`

## Child DOX Index

None.
