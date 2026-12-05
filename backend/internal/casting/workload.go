package casting

import (
	"fmt"
	"math"
	"sort"
)

// ConflictMinGapMs defines the 0.8s minimum turn-around between two different characters voiced by one actor.
const ConflictMinGapMs int64 = 800

// Actor describes a voice actor participating in casting.
type Actor struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	VoiceType string `json:"voice_type"`
	Gender    string `json:"gender,omitempty"`
	ColorHex  string `json:"color_hex"`
}

// Character describes a character assigned (or unassigned) to an actor.
type Character struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Gender    string   `json:"gender,omitempty"`
	ActorID   string   `json:"actor_id,omitempty"`
	ColorHex  string   `json:"color_hex"`
	Muted     bool     `json:"muted"`
	Solo      bool     `json:"solo"`
	Note      string   `json:"note,omitempty"`
	AvatarURL string   `json:"avatar_url,omitempty"`
	Aliases   []string `json:"aliases,omitempty"`
}

// Cue describes a dialogue cue in integer milliseconds.
type Cue struct {
	ID          string `json:"id"`
	CharacterID string `json:"character_id"`
	StartMs     int64  `json:"start_ms"`
	EndMs       int64  `json:"end_ms"`
	Text        string `json:"text"`
	Status      string `json:"status"`
	HasTakes    bool   `json:"has_takes"`
}

// ActorConflict identifies back-to-back or overlapping cues across different characters for the same actor.
type ActorConflict struct {
	ID        string `json:"id"`
	ActorID   string `json:"actor_id"`
	ActorName string `json:"actor_name"`
	CueAID    string `json:"cue_a_id"`
	CueBID    string `json:"cue_b_id"`
	CharAName string `json:"char_a_name"`
	CharBName string `json:"char_b_name"`
	GapMs     int64  `json:"gap_ms"`
	TimeMs    int64  `json:"time_ms"`
}

// ActorWorkload summarizes speech load, completion, and conflicts for one actor.
type ActorWorkload struct {
	Actor           Actor           `json:"actor"`
	CharacterCount  int             `json:"character_count"`
	Characters      []Character     `json:"characters"`
	CueCount        int             `json:"cue_count"`
	RecordedCount   int             `json:"recorded_count"`
	TotalDurationMs int64           `json:"total_duration_ms"`
	SharePercent    float64         `json:"share_percent"`
	Conflicts       []ActorConflict `json:"conflicts"`
	LoadStatus      string          `json:"load_status"` // "free" | "balanced" | "heavy"
}

// WorkloadReport bundles per-actor loads, all conflicts, and unassigned cue count.
type WorkloadReport struct {
	Workloads          []ActorWorkload `json:"workloads"`
	AllConflicts       []ActorConflict `json:"all_conflicts"`
	UnassignedCueCount int             `json:"unassigned_cue_count"`
}

// DetectConflicts finds pairs of cues voiced by the same actor for different characters
// with gap < minGapMs (defaulting to ConflictMinGapMs when <= 0).
func DetectConflicts(cues []Cue, characters []Character, actors []Actor, minGapMs int64) []ActorConflict {
	if minGapMs <= 0 {
		minGapMs = ConflictMinGapMs
	}
	charMap := make(map[string]Character, len(characters))
	for _, c := range characters {
		charMap[c.ID] = c
	}
	actorMap := make(map[string]Actor, len(actors))
	for _, a := range actors {
		actorMap[a.ID] = a
	}

	cuesByActor := make(map[string][]Cue)
	for _, cue := range cues {
		ch, ok := charMap[cue.CharacterID]
		if !ok || ch.ActorID == "" {
			continue
		}
		cuesByActor[ch.ActorID] = append(cuesByActor[ch.ActorID], cue)
	}

	conflicts := make([]ActorConflict, 0)
	for actorID, actorCues := range cuesByActor {
		actor, ok := actorMap[actorID]
		if !ok {
			continue
		}
		sort.SliceStable(actorCues, func(i, j int) bool {
			return actorCues[i].StartMs < actorCues[j].StartMs
		})
		for i := 0; i < len(actorCues)-1; i++ {
			a := actorCues[i]
			b := actorCues[i+1]
			if a.CharacterID == b.CharacterID {
				continue
			}
			gap := b.StartMs - a.EndMs
			if gap < minGapMs {
				charA := charMap[a.CharacterID]
				charB := charMap[b.CharacterID]
				timeMs := max(a.StartMs, b.StartMs-500)
				conflicts = append(conflicts, ActorConflict{
					ID:        fmt.Sprintf("conflict-%s-%s-%s", actorID, a.ID, b.ID),
					ActorID:   actorID,
					ActorName: actor.Name,
					CueAID:    a.ID,
					CueBID:    b.ID,
					CharAName: charA.Name,
					CharBName: charB.Name,
					GapMs:     gap,
					TimeMs:    timeMs,
				})
			}
		}
	}

	sort.SliceStable(conflicts, func(i, j int) bool {
		return conflicts[i].TimeMs < conflicts[j].TimeMs
	})
	return conflicts
}

// ComputeWorkloads calculates full workload and conflict metrics across the cast.
func ComputeWorkloads(cues []Cue, characters []Character, actors []Actor) WorkloadReport {
	allConflicts := DetectConflicts(cues, characters, actors, ConflictMinGapMs)
	charMap := make(map[string]Character, len(characters))
	for _, c := range characters {
		charMap[c.ID] = c
	}

	var totalSpeechMs int64
	unassignedCueCount := 0
	for _, cue := range cues {
		totalSpeechMs += max(100, cue.EndMs-cue.StartMs)
		ch, ok := charMap[cue.CharacterID]
		if !ok || ch.ActorID == "" {
			unassignedCueCount++
		}
	}
	if totalSpeechMs == 0 {
		totalSpeechMs = 1000
	}

	avgFairShare := 100.0
	if len(actors) > 0 {
		avgFairShare = 100.0 / float64(len(actors))
	}

	workloads := make([]ActorWorkload, 0, len(actors))
	for _, actor := range actors {
		actorChars := make([]Character, 0)
		charIDSet := make(map[string]struct{})
		for _, ch := range characters {
			if ch.ActorID == actor.ID {
				actorChars = append(actorChars, ch)
				charIDSet[ch.ID] = struct{}{}
			}
		}

		cueCount := 0
		recordedCount := 0
		var totalDurMs int64
		for _, cue := range cues {
			if _, ok := charIDSet[cue.CharacterID]; !ok {
				continue
			}
			cueCount++
			if cue.Status != "pending" || cue.HasTakes {
				recordedCount++
			}
			totalDurMs += max(100, cue.EndMs-cue.StartMs)
		}

		sharePercent := math.Round((float64(totalDurMs)/float64(totalSpeechMs))*1000) / 10
		actorConflicts := make([]ActorConflict, 0)
		for _, cf := range allConflicts {
			if cf.ActorID == actor.ID {
				actorConflicts = append(actorConflicts, cf)
			}
		}

		loadStatus := "balanced"
		if cueCount == 0 {
			loadStatus = "free"
		} else if sharePercent > math.Min(60.0, avgFairShare*1.45) || len(actorConflicts) > 0 {
			loadStatus = "heavy"
		}

		workloads = append(workloads, ActorWorkload{
			Actor:           actor,
			CharacterCount:  len(actorChars),
			Characters:      actorChars,
			CueCount:        cueCount,
			RecordedCount:   recordedCount,
			TotalDurationMs: totalDurMs,
			SharePercent:    sharePercent,
			Conflicts:       actorConflicts,
			LoadStatus:      loadStatus,
		})
	}

	return WorkloadReport{
		Workloads:          workloads,
		AllConflicts:       allConflicts,
		UnassignedCueCount: unassignedCueCount,
	}
}

// AutoBalance assigns unassigned characters (or all characters when reassignAll is true)
// to actors by matching character gender to actor voice gender, minimizing <800ms conflicts,
// and balancing total speech load.
func AutoBalance(cues []Cue, characters []Character, actors []Actor, minGapMs int64, reassignAll bool) []Character {
	if minGapMs <= 0 {
		minGapMs = ConflictMinGapMs
	}
	out := make([]Character, len(characters))
	copy(out, characters)
	if len(actors) == 0 || len(out) == 0 {
		return out
	}

	cuesByChar := make(map[string][]Cue)
	durByChar := make(map[string]int64)
	for _, cue := range cues {
		cuesByChar[cue.CharacterID] = append(cuesByChar[cue.CharacterID], cue)
		durByChar[cue.CharacterID] += max(100, cue.EndMs-cue.StartMs)
	}

	actorGenders := make(map[string]string, len(actors))
	for _, a := range actors {
		actorGenders[a.ID] = InferActorGender(a)
	}
	charGenders := make(map[string]string, len(out))
	for _, c := range out {
		charGenders[c.ID] = InferCharacterGender(c, cuesByChar[c.ID])
	}

	actorLoad := make(map[string]int64, len(actors))
	actorCues := make(map[string][]Cue, len(actors))

	var targetIndices []int
	for i := range out {
		if reassignAll {
			out[i].ActorID = ""
		}
		if out[i].ActorID == "" {
			targetIndices = append(targetIndices, i)
		} else {
			actorLoad[out[i].ActorID] += durByChar[out[i].ID]
			actorCues[out[i].ActorID] = append(actorCues[out[i].ActorID], cuesByChar[out[i].ID]...)
		}
	}

	// Place gendered roles with higher speech duration first so they claim compatible actors cleanly.
	sort.SliceStable(targetIndices, func(i, j int) bool {
		ci, cj := out[targetIndices[i]], out[targetIndices[j]]
		si, sj := 0, 0
		if charGenders[ci.ID] != "neutral" {
			si = 1
		}
		if charGenders[cj.ID] != "neutral" {
			sj = 1
		}
		if si != sj {
			return si > sj
		}
		di, dj := durByChar[ci.ID], durByChar[cj.ID]
		if di == dj {
			return ci.Name < cj.Name
		}
		return di > dj
	})

	for _, idx := range targetIndices {
		ch := &out[idx]
		chCues := cuesByChar[ch.ID]
		cGender := charGenders[ch.ID]

		bestActorID := actors[0].ID
		bestScore := math.Inf(1)

		for _, actor := range actors {
			aGender := actorGenders[actor.ID]
			genderPenalty := 0.0
			if cGender != "neutral" {
				if aGender == cGender {
					genderPenalty = 0
				} else if aGender == "neutral" {
					genderPenalty = 40
				} else {
					genderPenalty = 100000
				}
			}
			newConflicts := countCrossCharConflicts(actorCues[actor.ID], chCues, minGapMs)
			curLoadSec := float64(actorLoad[actor.ID]) / 1000.0
			score := genderPenalty + float64(newConflicts)*500.0 + curLoadSec
			if score < bestScore {
				bestScore = score
				bestActorID = actor.ID
			}
		}

		ch.ActorID = bestActorID
		actorLoad[bestActorID] += durByChar[ch.ID]
		actorCues[bestActorID] = append(actorCues[bestActorID], chCues...)
	}

	return out
}

func countCrossCharConflicts(existing []Cue, candidate []Cue, minGapMs int64) int {
	if len(existing) == 0 || len(candidate) == 0 {
		return 0
	}
	conflicts := 0
	for _, a := range existing {
		for _, b := range candidate {
			if a.CharacterID == b.CharacterID {
				continue
			}
			// Overlap or gap < minGapMs in either order.
			if a.StartMs <= b.StartMs {
				if b.StartMs-a.EndMs < minGapMs {
					conflicts++
				}
			} else {
				if a.StartMs-b.EndMs < minGapMs {
					conflicts++
				}
			}
		}
	}
	return conflicts
}
