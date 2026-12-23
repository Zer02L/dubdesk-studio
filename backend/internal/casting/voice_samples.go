package casting

import (
	"math"
	"sort"
	"strings"
	"unicode"
)

// DefaultMaxVoiceSamples is the default number of voice sample candidates selected per character.
const DefaultMaxVoiceSamples = 3

// VoiceSampleCandidate describes a dialogue cue and its neighbor-clamped audio clip window.
type VoiceSampleCandidate struct {
	CueID       string `json:"cue_id"`
	StartMs     int64  `json:"start_ms"`
	EndMs       int64  `json:"end_ms"`
	DurationMs  int64  `json:"duration_ms"`
	ClipStartMs int64  `json:"clip_start_ms"`
	ClipDurMs   int64  `json:"clip_dur_ms"`
	OverlapMs   int64  `json:"overlap_ms"`
	Text        string `json:"text"`
}

const (
	voicePadBeforeMs     int64 = 150
	voicePadAfterMs      int64 = 200
	voiceMinClipMs       int64 = 800
	voiceMaxClipMs       int64 = 7000
	voiceMinPreferredMs  int64 = 300
	voiceCleanMarginMs   int64 = 250
	voiceSweetSpotLowMs  int64 = 2200
	voiceSweetSpotPeakMs int64 = 3800
	voiceSweetSpotHighMs int64 = 6500
)

type scoredVoiceCandidate struct {
	cand  VoiceSampleCandidate
	score float64
}

// SelectVoiceSampleCandidates picks up to maxCandidates clean, representative, temporally spread
// dialogue cues for charID (defaulting to DefaultMaxVoiceSamples when maxCandidates <= 0).
func SelectVoiceSampleCandidates(cues []Cue, charID string, maxCandidates int) []VoiceSampleCandidate {
	if charID == "" || len(cues) == 0 {
		return nil
	}
	if maxCandidates <= 0 {
		maxCandidates = DefaultMaxVoiceSamples
	}

	sorted := make([]Cue, len(cues))
	copy(sorted, cues)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].StartMs != sorted[j].StartMs {
			return sorted[i].StartMs < sorted[j].StartMs
		}
		if sorted[i].EndMs != sorted[j].EndMs {
			return sorted[i].EndMs < sorted[j].EndMs
		}
		return sorted[i].ID < sorted[j].ID
	})

	var targetValid []Cue
	var targetPreferred []Cue
	for _, c := range sorted {
		if c.CharacterID != charID || c.EndMs <= c.StartMs {
			continue
		}
		targetValid = append(targetValid, c)
		if c.EndMs-c.StartMs >= voiceMinPreferredMs {
			targetPreferred = append(targetPreferred, c)
		}
	}
	if len(targetValid) == 0 {
		return nil
	}
	pool := targetPreferred
	if len(pool) == 0 {
		pool = targetValid
	}

	scored := make([]scoredVoiceCandidate, 0, len(pool))
	for _, c := range pool {
		dur := c.EndMs - c.StartMs
		var overlapMs int64
		var prevOtherEndMs int64 = -1
		var nextOtherStartMs int64 = -1

		for _, other := range sorted {
			if other.CharacterID == charID || other.EndMs <= other.StartMs {
				continue
			}
			ovStart := max(c.StartMs, other.StartMs)
			ovEnd := min(c.EndMs, other.EndMs)
			if ovEnd > ovStart {
				overlapMs += ovEnd - ovStart
			}
			if other.EndMs <= c.StartMs && other.EndMs > prevOtherEndMs {
				prevOtherEndMs = other.EndMs
			}
			if other.StartMs >= c.EndMs && (nextOtherStartMs < 0 || other.StartMs < nextOtherStartMs) {
				nextOtherStartMs = other.StartMs
			}
		}

		clipStart := max(0, c.StartMs-voicePadBeforeMs)
		if prevOtherEndMs >= 0 {
			clipStart = max(clipStart, min(c.StartMs, prevOtherEndMs))
		}
		clipEnd := c.EndMs + voicePadAfterMs
		if nextOtherStartMs >= 0 {
			clipEnd = min(clipEnd, max(c.EndMs, nextOtherStartMs))
		}
		clipDur := clipEnd - clipStart
		if clipDur > voiceMaxClipMs {
			clipDur = voiceMaxClipMs
		} else if clipDur < voiceMinClipMs {
			wantedEnd := clipStart + voiceMinClipMs
			if nextOtherStartMs >= 0 {
				limitEnd := max(c.EndMs, nextOtherStartMs)
				wantedEnd = min(wantedEnd, limitEnd)
			}
			clipDur = max(dur, wantedEnd-clipStart)
			if clipDur < min(int64(500), dur) {
				clipDur = dur
			}
		}

		score := 0.0
		if overlapMs == 0 {
			score += 1000
		} else {
			score -= float64(overlapMs) * 1.5
			if overlapMs > dur/3 {
				score -= 300
			}
		}

		leftClean := prevOtherEndMs < 0 || c.StartMs-prevOtherEndMs >= voiceCleanMarginMs
		rightClean := nextOtherStartMs < 0 || nextOtherStartMs-c.EndMs >= voiceCleanMarginMs
		if leftClean && rightClean {
			score += 120
		}

		switch {
		case dur >= voiceSweetSpotLowMs && dur <= voiceSweetSpotHighMs:
			score += 400 - math.Abs(float64(dur-voiceSweetSpotPeakMs))*0.04
		case dur < voiceSweetSpotLowMs:
			score += 200 * (float64(dur) / float64(voiceSweetSpotLowMs))
			if dur < 1000 {
				score -= 220
			}
		default:
			score += 320 - math.Min(200, float64(dur-voiceSweetSpotHighMs)*0.02)
		}

		trimmed := strings.TrimSpace(c.Text)
		letters := 0
		for _, r := range trimmed {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		switch {
		case letters >= 14:
			score += 90
		case letters >= 6:
			score += 40
		case letters < 4:
			score -= 140
		}
		if strings.ContainsAny(trimmed, "♪♫") ||
			(strings.HasPrefix(trimmed, "(") && strings.HasSuffix(trimmed, ")")) ||
			(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
			score -= 120
		}

		scored = append(scored, scoredVoiceCandidate{
			cand: VoiceSampleCandidate{
				CueID:       c.ID,
				StartMs:     c.StartMs,
				EndMs:       c.EndMs,
				DurationMs:  dur,
				ClipStartMs: clipStart,
				ClipDurMs:   clipDur,
				OverlapMs:   overlapMs,
				Text:        trimmed,
			},
			score: score,
		})
	}

	limit := min(maxCandidates, len(scored))
	picked := make([]VoiceSampleCandidate, 0, limit)
	used := make([]bool, len(scored))

	for len(picked) < limit {
		bestIdx := -1
		bestAdj := math.Inf(-1)
		for i, sc := range scored {
			if used[i] {
				continue
			}
			adj := sc.score
			if len(picked) > 0 {
				var minDist int64 = math.MaxInt64
				for _, p := range picked {
					d := sc.cand.StartMs - p.StartMs
					if d < 0 {
						d = -d
					}
					if d < minDist {
						minDist = d
					}
				}
				switch {
				case minDist >= 15000:
					adj += 140
				case minDist >= 5000:
					adj += 60
				default:
					adj -= 80
				}
			}

			better := bestIdx < 0 || adj > bestAdj
			if !better && adj == bestAdj {
				cur := sc.cand
				best := scored[bestIdx].cand
				if cur.StartMs < best.StartMs || (cur.StartMs == best.StartMs && cur.CueID < best.CueID) {
					better = true
				}
			}
			if better {
				bestIdx = i
				bestAdj = adj
			}
		}
		if bestIdx < 0 {
			break
		}
		used[bestIdx] = true
		picked = append(picked, scored[bestIdx].cand)
	}

	return picked
}
