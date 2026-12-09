package casting

import (
	"fmt"
	"math"
	"sort"
	"strings"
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

// charactersWithCues keeps only characters that speak in this episode. Whole-title
// casts often contain characters with no lines here; they must not take actor
// slots or appear in the current episode's workload.
func charactersWithCues(cues []Cue, characters []Character) []Character {
	ids := make(map[string]struct{}, len(cues))
	for _, cue := range cues {
		if cue.CharacterID != "" {
			ids[cue.CharacterID] = struct{}{}
		}
	}
	out := make([]Character, 0, len(characters))
	for _, ch := range characters {
		if _, ok := ids[ch.ID]; ok {
			out = append(out, ch)
		}
	}
	return out
}

// ComputeWorkloads calculates workload and conflict metrics for the current episode's cast.
// When no characters have cues linked yet (e.g. subtitles without speaker prefixes),
// it falls back to all project characters so manual/auto assignments still appear on actor cards.
func ComputeWorkloads(cues []Cue, characters []Character, actors []Actor) WorkloadReport {
	episodeChars := charactersWithCues(cues, characters)
	scopedChars := episodeChars
	if len(scopedChars) == 0 {
		scopedChars = characters
	}
	allConflicts := DetectConflicts(cues, characters, actors, ConflictMinGapMs)
	charMap := make(map[string]Character, len(episodeChars))
	for _, c := range episodeChars {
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
		for _, ch := range scopedChars {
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
// spreading lead roles, respecting voice-type hints, and balancing total speech load.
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
	for id, list := range cuesByChar {
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].StartMs < list[j].StartMs
		})
		cuesByChar[id] = list
	}

	actorIndexByID := make(map[string]int, len(actors))
	actorGenders := make([]string, len(actors))
	for i, a := range actors {
		actorIndexByID[a.ID] = i
		actorGenders[i] = InferActorGender(a)
	}

	// Only characters with lines in this episode are distributed when at least one
	// character has cues. When no characters have cues linked yet (e.g. subtitles
	// without speaker names), fall back to distributing all characters evenly.
	var speakingIndices []int
	for i := range out {
		if len(cuesByChar[out[i].ID]) > 0 {
			speakingIndices = append(speakingIndices, i)
		}
	}
	noEpisodeCues := len(speakingIndices) == 0
	if noEpisodeCues {
		speakingIndices = make([]int, len(out))
		for i := range out {
			speakingIndices[i] = i
		}
	}
	nSpeak := len(speakingIndices)

	charGenders := make([]string, nSpeak)
	charDursMs := make([]int64, nSpeak)
	charIsMain := make([]bool, nSpeak)
	locked := make([]bool, nSpeak)
	assignedActor := make([]int, nSpeak)
	for s, idx := range speakingIndices {
		ch := &out[idx]
		charGenders[s] = InferCharacterGender(*ch, cuesByChar[ch.ID])
		charDursMs[s] = durByChar[ch.ID]
		if noEpisodeCues {
			charDursMs[s] = 1000
		}
		charIsMain[s] = strings.EqualFold(strings.TrimSpace(ch.Role), "MAIN")
		if reassignAll {
			ch.ActorID = ""
		}
		if ch.ActorID != "" {
			if aIdx, ok := actorIndexByID[ch.ActorID]; ok {
				assignedActor[s] = aIdx
				locked[s] = true
				continue
			}
		}
		assignedActor[s] = -1
	}

	// Precompute pairwise <minGapMs conflict counts between speaking characters.
	conflictMatrix := make([][]int, nSpeak)
	conflictDegree := make([]int, nSpeak)
	for i := 0; i < nSpeak; i++ {
		conflictMatrix[i] = make([]int, nSpeak)
	}
	for i := 0; i < nSpeak; i++ {
		cuesI := cuesByChar[out[speakingIndices[i]].ID]
		for j := i + 1; j < nSpeak; j++ {
			cuesJ := cuesByChar[out[speakingIndices[j]].ID]
			cnt := countSortedPairConflicts(cuesI, cuesJ, minGapMs)
			if cnt > 0 {
				conflictMatrix[i][j] = cnt
				conflictMatrix[j][i] = cnt
				conflictDegree[i] += cnt
				conflictDegree[j] += cnt
			}
		}
	}

	// Precompute gender + voice-type affinity cost for (speaking char s, actor a).
	nActors := len(actors)
	pairBaseCost := make([][]float64, nSpeak)
	for s, idx := range speakingIndices {
		pairBaseCost[s] = make([]float64, nActors)
		cGender := charGenders[s]
		ch := out[idx]
		for a, actor := range actors {
			aGender := actorGenders[a]
			gp := 0.0
			if cGender != "neutral" {
				switch aGender {
				case cGender:
					gp = 0
				case "neutral":
					gp = 40
				default:
					gp = 100000
				}
			}
			pairBaseCost[s][a] = gp + voiceAffinityBias(actor, ch)
		}
	}

	// Track per-actor load and main-role count.
	actorLoadMs := make([]int64, nActors)
	actorMainCount := make([]int, nActors)
	var totalEpisodeMs int64
	var targetOrder []int
	for s := 0; s < nSpeak; s++ {
		totalEpisodeMs += charDursMs[s]
		if a := assignedActor[s]; a >= 0 {
			actorLoadMs[a] += charDursMs[s]
			if charIsMain[s] {
				actorMainCount[a]++
			}
		} else {
			targetOrder = append(targetOrder, s)
		}
	}
	if len(targetOrder) == 0 {
		return out
	}

	// Phase 1: Greedy placement prioritizing gendered roles, high conflict degree, then speech duration.
	sort.SliceStable(targetOrder, func(i, j int) bool {
		si, sj := targetOrder[i], targetOrder[j]
		gi, gj := 0, 0
		if charGenders[si] != "neutral" {
			gi = 1
		}
		if charGenders[sj] != "neutral" {
			gj = 1
		}
		if gi != gj {
			return gi > gj
		}
		if conflictDegree[si] != conflictDegree[sj] {
			return conflictDegree[si] > conflictDegree[sj]
		}
		if charDursMs[si] != charDursMs[sj] {
			return charDursMs[si] > charDursMs[sj]
		}
		return out[speakingIndices[si]].Name < out[speakingIndices[sj]].Name
	})

	for _, s := range targetOrder {
		bestA := 0
		bestScore := math.Inf(1)
		for a := 0; a < nActors; a++ {
			newConflicts := 0
			for other := 0; other < nSpeak; other++ {
				if assignedActor[other] == a {
					newConflicts += conflictMatrix[s][other]
				}
			}
			mainPenalty := 0.0
			if charIsMain[s] && actorMainCount[a] > 0 {
				mainPenalty = 15.0 * float64(actorMainCount[a])
			}
			curLoadSec := float64(actorLoadMs[a]) / 1000.0
			score := pairBaseCost[s][a] + float64(newConflicts)*500.0 + mainPenalty + curLoadSec
			if score < bestScore {
				bestScore = score
				bestA = a
			}
		}
		assignedActor[s] = bestA
		actorLoadMs[bestA] += charDursMs[s]
		if charIsMain[s] {
			actorMainCount[bestA]++
		}
	}

	// Phase 2: Local search (1-move and 1-swap) to eliminate avoidable conflicts and balance load.
	idealLoadSec := float64(totalEpisodeMs) / 1000.0 / float64(nActors)
	totalObjective := func() float64 {
		obj := 0.0
		for s := 0; s < nSpeak; s++ {
			a := assignedActor[s]
			obj += pairBaseCost[s][a]
			for t := s + 1; t < nSpeak; t++ {
				if assignedActor[t] == a {
					obj += float64(conflictMatrix[s][t]) * 500.0
				}
			}
		}
		for a := 0; a < nActors; a++ {
			if actorMainCount[a] > 1 {
				obj += 15.0 * float64(actorMainCount[a]-1)
			}
			diff := float64(actorLoadMs[a])/1000.0 - idealLoadSec
			obj += diff * diff * 0.15
		}
		return obj
	}

	setActor := func(s, nextA int) {
		prevA := assignedActor[s]
		if prevA == nextA {
			return
		}
		actorLoadMs[prevA] -= charDursMs[s]
		actorLoadMs[nextA] += charDursMs[s]
		if charIsMain[s] {
			actorMainCount[prevA]--
			actorMainCount[nextA]++
		}
		assignedActor[s] = nextA
	}

	curObj := totalObjective()
	for iter := 0; iter < 200; iter++ {
		bestObj := curObj - 1e-6
		bestType := 0 // 1 = move, 2 = swap
		bestS1, bestS2, bestTargetA := -1, -1, -1

		// Evaluate 1-moves
		for _, s := range targetOrder {
			origA := assignedActor[s]
			for a := 0; a < nActors; a++ {
				if a == origA {
					continue
				}
				setActor(s, a)
				if obj := totalObjective(); obj < bestObj {
					bestObj = obj
					bestType = 1
					bestS1 = s
					bestTargetA = a
				}
			}
			setActor(s, origA)
		}

		// Evaluate 1-swaps between unlocked characters on different actors
		for i := 0; i < len(targetOrder); i++ {
			s1 := targetOrder[i]
			a1 := assignedActor[s1]
			for j := i + 1; j < len(targetOrder); j++ {
				s2 := targetOrder[j]
				a2 := assignedActor[s2]
				if a1 == a2 {
					continue
				}
				setActor(s1, a2)
				setActor(s2, a1)
				if obj := totalObjective(); obj < bestObj {
					bestObj = obj
					bestType = 2
					bestS1 = s1
					bestS2 = s2
				}
				setActor(s1, a1)
				setActor(s2, a2)
			}
		}

		if bestType == 0 {
			break
		}
		switch bestType {
		case 1:
			setActor(bestS1, bestTargetA)
		case 2:
			a1, a2 := assignedActor[bestS1], assignedActor[bestS2]
			setActor(bestS1, a2)
			setActor(bestS2, a1)
		}
		curObj = bestObj
	}

	for s, idx := range speakingIndices {
		if !locked[s] {
			out[idx].ActorID = actors[assignedActor[s]].ID
		}
	}
	return out
}

func countSortedPairConflicts(cuesA, cuesB []Cue, minGapMs int64) int {
	if len(cuesA) == 0 || len(cuesB) == 0 {
		return 0
	}
	conflicts := 0
	startJ := 0
	for _, a := range cuesA {
		for startJ < len(cuesB) && cuesB[startJ].EndMs <= a.StartMs-minGapMs {
			startJ++
		}
		for j := startJ; j < len(cuesB); j++ {
			b := cuesB[j]
			if b.StartMs >= a.EndMs+minGapMs {
				break
			}
			conflicts++
		}
	}
	return conflicts
}

func voiceAffinityBias(actor Actor, ch Character) float64 {
	vt := strings.ToLower(strings.TrimSpace(actor.VoiceType))
	if vt == "" {
		return 0
	}
	ctxText := strings.ToLower(ch.Name + " " + ch.Note + " " + ch.Role)
	isChildHint := containsAnySubstr(ctxText, "ребён", "ребен", "мальчик", "девочк", "малыш", "юный", "юная", "детск", "child", "kid")
	isDeepHint := containsAnySubstr(ctxText, "старик", "дед", "командир", "генерал", "демон", "монстр", "злодей", "великан", "король", "босс", "demon", "king", "boss")

	if isChildHint && containsAnySubstr(vt, "детск", "юный") {
		return -12
	}
	if isDeepHint && containsAnySubstr(vt, "бас", "баритон") {
		return -10
	}
	return 0
}

func containsAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
