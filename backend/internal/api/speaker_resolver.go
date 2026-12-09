package api

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/casting"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/subtitles"
)

type charNameMatcher struct {
	chars                   []*sqlc.Character
	byKey                   map[string]*sqlc.Character
	byPhonetic              map[string]*sqlc.Character
	byPhoneticAmbiguous     map[string]bool
	firstNameCand           map[string]*sqlc.Character
	firstNameAmbiguous      map[string]bool
	uniqueTokenCand         map[string]*sqlc.Character
	uniqueTokenAmbiguous    map[string]bool
	uniquePhoneticCand      map[string]*sqlc.Character
	uniquePhoneticAmbiguous map[string]bool
}

func newCharNameMatcher(capacity int) *charNameMatcher {
	return &charNameMatcher{
		chars:                   make([]*sqlc.Character, 0, capacity),
		byKey:                   make(map[string]*sqlc.Character, capacity*6),
		byPhonetic:              make(map[string]*sqlc.Character, capacity*4),
		byPhoneticAmbiguous:     make(map[string]bool),
		firstNameCand:           make(map[string]*sqlc.Character),
		firstNameAmbiguous:      make(map[string]bool),
		uniqueTokenCand:         make(map[string]*sqlc.Character),
		uniqueTokenAmbiguous:    make(map[string]bool),
		uniquePhoneticCand:      make(map[string]*sqlc.Character),
		uniquePhoneticAmbiguous: make(map[string]bool),
	}
}

func sortedCharTokenKey(raw string) string {
	fields := strings.Fields(catalog.NormalizeTitle(raw))
	if len(fields) < 2 {
		return ""
	}
	sort.Strings(fields)
	return strings.Join(fields, "|")
}

func sortedPhoneticTokenKey(raw string) string {
	fields := strings.Fields(catalog.NormalizeTitle(raw))
	if len(fields) < 2 {
		return ""
	}
	pTokens := make([]string, 0, len(fields))
	for _, f := range fields {
		if len([]rune(f)) >= 3 {
			if pk := catalog.PhoneticCharKey(f); pk != "" {
				pTokens = append(pTokens, pk)
				continue
			}
		}
		pTokens = append(pTokens, f)
	}
	if len(pTokens) < 2 {
		return ""
	}
	sort.Strings(pTokens)
	return strings.Join(pTokens, "|")
}

func recordUniqueCandidate(candMap map[string]*sqlc.Character, ambigMap map[string]bool, key string, ch *sqlc.Character) {
	if key == "" {
		return
	}
	if prev, ok := candMap[key]; ok && prev.ID != ch.ID {
		ambigMap[key] = true
		return
	}
	if !ambigMap[key] {
		candMap[key] = ch
	}
}

func (m *charNameMatcher) register(ch *sqlc.Character, aliases []string) {
	m.chars = append(m.chars, ch)
	names := append([]string{ch.Name}, aliases...)
	for _, raw := range names {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		m.byKey[lower] = ch
		if norm := catalog.NormalizeCharNameKey(raw); norm != "" {
			m.byKey[norm] = ch
		}
		if tokKey := sortedCharTokenKey(raw); tokKey != "" {
			m.byKey[tokKey] = ch
		}
		fields := strings.Fields(catalog.NormalizeTitle(raw))
		if len(fields) == 1 {
			if phonFull := catalog.PhoneticCharKey(raw); len(phonFull) >= 4 {
				recordUniqueCandidate(m.byPhonetic, m.byPhoneticAmbiguous, phonFull, ch)
			}
		}
		if phonTok := sortedPhoneticTokenKey(raw); phonTok != "" {
			recordUniqueCandidate(m.byPhonetic, m.byPhoneticAmbiguous, phonTok, ch)
		}

		if len(fields) > 0 && len([]rune(fields[0])) >= 3 {
			recordUniqueCandidate(m.firstNameCand, m.firstNameAmbiguous, fields[0], ch)
		}
		for _, tok := range fields {
			if len([]rune(tok)) < 3 {
				continue
			}
			recordUniqueCandidate(m.uniqueTokenCand, m.uniqueTokenAmbiguous, tok, ch)
			if pk := catalog.PhoneticCharKey(tok); len(pk) >= 4 {
				recordUniqueCandidate(m.uniquePhoneticCand, m.uniquePhoneticAmbiguous, pk, ch)
			}
		}
	}
}

// findExactOrPhonetic resolves exact, alias, sorted-token, or full-name phonetic matches
// without single-token fallback (safe for character deduplication so family members never collide).
func (m *charNameMatcher) findExactOrPhonetic(name string, aliases ...string) *sqlc.Character {
	candidates := append([]string{name}, aliases...)
	for _, raw := range candidates {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" {
			continue
		}
		if ch, ok := m.byKey[lower]; ok {
			return ch
		}
		if norm := catalog.NormalizeCharNameKey(raw); norm != "" {
			if ch, ok := m.byKey[norm]; ok {
				return ch
			}
		}
		if tokKey := sortedCharTokenKey(raw); tokKey != "" {
			if ch, ok := m.byKey[tokKey]; ok {
				return ch
			}
		}
		fields := strings.Fields(catalog.NormalizeTitle(raw))
		if len(fields) == 1 {
			if phonFull := catalog.PhoneticCharKey(raw); len(phonFull) >= 4 && !m.byPhoneticAmbiguous[phonFull] {
				if ch, ok := m.byPhonetic[phonFull]; ok {
					return ch
				}
			}
		}
		if phonTok := sortedPhoneticTokenKey(raw); phonTok != "" && !m.byPhoneticAmbiguous[phonTok] {
			if ch, ok := m.byPhonetic[phonTok]; ok {
				return ch
			}
		}
	}
	return nil
}

func (m *charNameMatcher) find(name string, aliases ...string) *sqlc.Character {
	if hit := m.findExactOrPhonetic(name, aliases...); hit != nil {
		return hit
	}
	if subtitles.IsKinshipOrModifiedSpeaker(name) {
		return nil
	}

	candidates := append([]string{name}, aliases...)
	for _, raw := range candidates {
		fields := strings.Fields(catalog.NormalizeTitle(raw))
		if len(fields) != 1 {
			continue
		}
		tok := fields[0]
		if !m.firstNameAmbiguous[tok] {
			if ch, ok := m.firstNameCand[tok]; ok {
				return ch
			}
		}
		if !m.uniqueTokenAmbiguous[tok] {
			if ch, ok := m.uniqueTokenCand[tok]; ok {
				return ch
			}
		}
		if pk := catalog.PhoneticCharKey(tok); len(pk) >= 4 && !m.uniquePhoneticAmbiguous[pk] {
			if ch, ok := m.uniquePhoneticCand[pk]; ok {
				return ch
			}
		}
		// Safe 1-edit typo fallback for single-token names >= 6 runes (e.g. "Храгиши" -> "Хирагиси").
		if len([]rune(tok)) >= 6 {
			if ch := m.findSingleEditMatch(tok); ch != nil {
				return ch
			}
		}
	}

	for _, raw := range candidates {
		fields := strings.Fields(catalog.NormalizeTitle(raw))
		if len(fields) < 2 {
			continue
		}
		var matched *sqlc.Character
		matchedTokens := 0
		conflict := false
		for _, tok := range fields {
			if len([]rune(tok)) < 3 {
				continue
			}
			var cand *sqlc.Character
			if !m.uniqueTokenAmbiguous[tok] {
				cand = m.uniqueTokenCand[tok]
			}
			if cand == nil {
				if pk := catalog.PhoneticCharKey(tok); len(pk) >= 4 && !m.uniquePhoneticAmbiguous[pk] {
					cand = m.uniquePhoneticCand[pk]
				}
			}
			if cand == nil {
				continue
			}
			matchedTokens++
			if matched == nil {
				matched = cand
			} else if matched.ID != cand.ID {
				conflict = true
				break
			}
		}
		if matched != nil && !conflict && matchedTokens >= 2 {
			return matched
		}
	}
	return nil
}

func (m *charNameMatcher) findSingleEditMatch(tok string) *sqlc.Character {
	var best *sqlc.Character
	for k, ch := range m.uniqueTokenCand {
		if m.uniqueTokenAmbiguous[k] || len([]rune(k)) < 6 {
			continue
		}
		if levenshteinRunes(tok, k) <= 1 {
			if best != nil && best.ID != ch.ID {
				return nil
			}
			best = ch
		}
	}
	if best != nil {
		return best
	}
	pk := catalog.PhoneticCharKey(tok)
	if len(pk) < 6 {
		return nil
	}
	for k, ch := range m.uniquePhoneticCand {
		if m.uniquePhoneticAmbiguous[k] || len([]rune(k)) < 6 {
			continue
		}
		if levenshteinRunes(pk, k) <= 1 {
			if best != nil && best.ID != ch.ID {
				return nil
			}
			best = ch
		}
	}
	return best
}

func levenshteinRunes(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la-lb > 1 || lb-la > 1 {
		return 2
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
			if cur[j] < rowMin {
				rowMin = cur[j]
			}
		}
		if rowMin > 1 {
			return 2
		}
		prev, cur = cur, prev
	}
	return prev[lb]
}

var (
	reCompoundDelim   = regexp.MustCompile(`[;/+&]`)
	reSelfIntroRu     = regexp.MustCompile(`(?i)(?:меня зовут|мое имя|моё имя|зовите меня)\s+([А-ЯЁA-Z][А-Яа-яЁёA-Za-z-]*(?:\s+[А-ЯЁA-Z][А-Яа-яЁёA-Za-z-]*){0,2})`)
	reSelfIntroYaDash = regexp.MustCompile(`(?:^|[.!?]\s*)Я\s*[—–-]\s*([А-ЯЁ][А-Яа-яЁё-]*(?:\s+[А-ЯЁ][А-Яа-яЁё-]*){0,1})`)
	reSelfIntroEn     = regexp.MustCompile(`(?i)(?:my name is|call me|i am|i'm)\s+([A-Z][A-Za-z-]*(?:\s+[A-Z][A-Za-z-]*){0,2})`)
	reThirdPersonObj  = regexp.MustCompile(`(?i)\b(?:её|ее|его|их|она|он|спасти|удалять|желудок|убили|убить)\b`)
)

func stripStressMarks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func resolveCompoundSpeaker(raw string, matcher *charNameMatcher) *sqlc.Character {
	if !reCompoundDelim.MatchString(raw) {
		return nil
	}
	for _, seg := range reCompoundDelim.Split(raw, -1) {
		cleaned, _, isGeneric := subtitles.CleanSpeakerLabel(seg)
		if cleaned == "" || isGeneric {
			continue
		}
		if hit := matcher.find(cleaned); hit != nil {
			return hit
		}
	}
	return nil
}

func detectDubberNicknameTrack(cues []subtitles.Cue, matcher *charNameMatcher, existingChars []sqlc.Character) bool {
	if len(existingChars) < 3 {
		return false
	}
	counts := make(map[string]int)
	for _, c := range cues {
		if c.Speaker == "" {
			continue
		}
		cleanSp, _, isGeneric := subtitles.CleanSpeakerLabel(c.Speaker)
		if cleanSp == "" || isGeneric {
			continue
		}
		counts[cleanSp]++
	}
	if len(counts) == 0 {
		return false
	}
	matchedCast := 0
	dubberHits := 0
	freqSpeakers := 0
	for sp, cnt := range counts {
		if matcher.find(sp) != nil {
			matchedCast++
			continue
		}
		if subtitles.IsKnownDubberNickname(sp) {
			dubberHits++
		}
		if cnt >= 3 {
			freqSpeakers++
		}
	}
	return matchedCast == 0 && (dubberHits >= 2 || (dubberHits >= 1 && freqSpeakers >= 3))
}

func findSelfIntroMatch(text string, matcher *charNameMatcher) *sqlc.Character {
	cleanText := stripStressMarks(text)
	for _, re := range []*regexp.Regexp{reSelfIntroRu, reSelfIntroYaDash, reSelfIntroEn} {
		for _, m := range re.FindAllStringSubmatch(cleanText, -1) {
			if len(m) < 2 {
				continue
			}
			cand := strings.TrimSpace(m[1])
			if cand == "" {
				continue
			}
			if hit := matcher.find(cand); hit != nil {
				return hit
			}
			// Fuzzy multi-word intro match (e.g. "Минэ Яцка" -> "Минэ Яцука").
			candFields := strings.Fields(catalog.NormalizeTitle(cand))
			if len(candFields) >= 2 {
				if hit := findFuzzyMultiTokenChar(candFields, matcher.chars); hit != nil {
					return hit
				}
			}
		}
	}
	return nil
}

func findFuzzyMultiTokenChar(candFields []string, chars []*sqlc.Character) *sqlc.Character {
	for _, ch := range chars {
		names := append([]string{ch.Name}, decodeAliasesJSON(ch.AliasesJson)...)
		for _, n := range names {
			nFields := strings.Fields(catalog.NormalizeTitle(n))
			if len(nFields) != len(candFields) {
				continue
			}
			matchedAll := true
			for i, cf := range candFields {
				nf := nFields[i]
				if cf == nf {
					continue
				}
				pcf, pnf := catalog.PhoneticCharKey(cf), catalog.PhoneticCharKey(nf)
				if len(pcf) >= 3 && pcf == pnf {
					continue
				}
				if len([]rune(cf)) >= 4 && len([]rune(nf)) >= 4 && levenshteinRunes(cf, nf) <= 1 {
					continue
				}
				matchedAll = false
				break
			}
			if matchedAll {
				return ch
			}
		}
	}
	return nil
}

func cyrillicNameStem(tok string) string {
	runes := []rune(tok)
	if len(runes) < 5 {
		return ""
	}
	last := runes[len(runes)-1]
	switch last {
	case 'а', 'я', 'у', 'ю', 'е', 'и', 'ы', 'о', 'й', 'ь':
		return string(runes[:len(runes)-1])
	}
	return ""
}

func collectCueWords(cues []subtitles.Cue) (words map[string]struct{}, phonetics map[string]struct{}) {
	words = make(map[string]struct{}, len(cues)*4)
	phonetics = make(map[string]struct{}, len(cues)*4)
	for _, c := range cues {
		for _, w := range strings.Fields(catalog.NormalizeTitle(c.Text + " " + c.SecondaryText)) {
			if len([]rune(w)) < 3 {
				continue
			}
			words[w] = struct{}{}
			if len([]rune(w)) >= 4 {
				if pk := catalog.PhoneticCharKey(w); len(pk) >= 4 {
					phonetics[pk] = struct{}{}
				}
			}
		}
	}
	return words, phonetics
}

func findMentionedCharacterIDs(cues []subtitles.Cue, chars []sqlc.Character) map[string]bool {
	words, phonetics := collectCueWords(cues)
	mentioned := make(map[string]bool)
	for _, ch := range chars {
		names := append([]string{ch.Name}, decodeAliasesJSON(ch.AliasesJson)...)
		for _, n := range names {
			hit := false
			for _, tok := range strings.Fields(catalog.NormalizeTitle(n)) {
				if len([]rune(tok)) < 4 {
					continue
				}
				if _, ok := words[tok]; ok {
					hit = true
					break
				}
				if stem := cyrillicNameStem(tok); len([]rune(stem)) >= 4 {
					for w := range words {
						if strings.HasPrefix(w, stem) && len([]rune(w)) <= len([]rune(tok))+2 {
							hit = true
							break
						}
					}
				}
				if hit {
					break
				}
				if pk := catalog.PhoneticCharKey(tok); len(pk) >= 4 {
					if _, ok := phonetics[pk]; ok {
						hit = true
						break
					}
				}
			}
			if hit {
				mentioned[ch.ID] = true
				break
			}
		}
	}
	return mentioned
}

func findVocativeCharMention(text string, chars []sqlc.Character) (charID string, strongSecondPerson bool) {
	norm := catalog.NormalizeTitle(text)
	if norm == "" {
		return "", false
	}
	cleanOrig := stripStressMarks(text)
	lowerOrig := strings.ToLower(cleanOrig)
	isSecondPerson := strings.Contains(norm, " ты ") ||
		strings.Contains(norm, " вы ") ||
		strings.HasPrefix(norm, "ты ") ||
		strings.HasPrefix(norm, "вы ") ||
		strings.Contains(lowerOrig, "привет,") ||
		strings.Contains(lowerOrig, "ну что,") ||
		strings.Contains(lowerOrig, "держись") ||
		strings.Contains(lowerOrig, "не умирай") ||
		strings.HasSuffix(strings.TrimSpace(cleanOrig), "?")

	textWords := strings.Fields(norm)
	for _, ch := range chars {
		names := append([]string{ch.Name}, decodeAliasesJSON(ch.AliasesJson)...)
		for _, n := range names {
			for _, tok := range strings.Fields(catalog.NormalizeTitle(n)) {
				if len([]rune(tok)) < 3 {
					continue
				}
				for _, tw := range textWords {
					if tw == tok || (len([]rune(tok)) >= 4 && catalog.PhoneticCharKey(tw) == catalog.PhoneticCharKey(tok)) {
						// Direct vocative punctuation in original text (", Name" or "Name," or "Name!" or "Name?")
						vocativePunct := strings.Contains(lowerOrig, ", "+tok) ||
							strings.Contains(lowerOrig, tok+",") ||
							strings.Contains(lowerOrig, tok+"!") ||
							strings.Contains(lowerOrig, tok+"?")
						if vocativePunct || isSecondPerson {
							return ch.ID, isSecondPerson
						}
					}
				}
			}
		}
	}
	return "", false
}

// resolveDubberClusters maps non-generic voicer nickname clusters (e.g. AniLibria/AniLiberty
// "Стакан", "Эйб", "Рени", "Dejz", "Malevich") onto real characters from existingChars using
// self-introductions, vocative turn-taking, episode cue mentions, and inferred gender affinity.
func resolveDubberClusters(cues []subtitles.Cue, existingChars []sqlc.Character, matcher *charNameMatcher) map[string]sqlc.Character {
	charByID := make(map[string]sqlc.Character, len(existingChars))
	for _, ch := range existingChars {
		charByID[ch.ID] = ch
	}

	clusterCues := make(map[string][]casting.Cue)
	cueClusters := make([]string, len(cues))
	for i, c := range cues {
		if c.Speaker == "" {
			continue
		}
		cleanSp, _, isGeneric := subtitles.CleanSpeakerLabel(c.Speaker)
		if cleanSp == "" || isGeneric {
			continue
		}
		cueClusters[i] = cleanSp
		clusterCues[cleanSp] = append(clusterCues[cleanSp], casting.Cue{
			StartMs: c.StartMs,
			EndMs:   c.EndMs,
			Text:    c.Text,
		})
	}

	resolved := make(map[string]sqlc.Character, len(clusterCues))
	usedCharIDs := make(map[string]bool, len(clusterCues))

	// Pass 1: Direct self-introductions ("Меня зовут Минэ Яцка", "Меня зовут Ё Кунибэ").
	for i, c := range cues {
		sp := cueClusters[i]
		if sp == "" {
			continue
		}
		if _, ok := resolved[sp]; ok {
			continue
		}
		if hit := findSelfIntroMatch(c.Text, matcher); hit != nil && !usedCharIDs[hit.ID] {
			resolved[sp] = *hit
			usedCharIDs[hit.ID] = true
		}
	}

	// Pass 2: Vocative / turn-response graph + self-exclusion.
	selfExcluded := make(map[string]map[string]bool)
	votes := make(map[string]map[string]int)
	markExcluded := func(sp, cid string) {
		if selfExcluded[sp] == nil {
			selfExcluded[sp] = make(map[string]bool)
		}
		selfExcluded[sp][cid] = true
	}
	addVote := func(sp, cid string, w int) {
		if votes[sp] == nil {
			votes[sp] = make(map[string]int)
		}
		votes[sp][cid] += w
	}

	for i, c := range cues {
		spA := cueClusters[i]
		if spA == "" {
			continue
		}
		cid, strong := findVocativeCharMention(c.Text, existingChars)
		if cid == "" {
			continue
		}
		markExcluded(spA, cid)
		if i+1 < len(cues) {
			spB := cueClusters[i+1]
			gap := cues[i+1].StartMs - c.EndMs
			if spB != "" && spB != spA && gap <= 4500 && !reThirdPersonObj.MatchString(cues[i+1].Text) {
				weight := 1
				if strong {
					weight = 3
				}
				addVote(spB, cid, weight)
			}
		}
	}

	// Order remaining clusters by cue count descending so primary speakers pick first.
	unresolved := make([]string, 0, len(clusterCues))
	for sp := range clusterCues {
		if _, ok := resolved[sp]; !ok {
			unresolved = append(unresolved, sp)
		}
	}
	sort.SliceStable(unresolved, func(i, j int) bool {
		ci, cj := len(clusterCues[unresolved[i]]), len(clusterCues[unresolved[j]])
		if ci != cj {
			return ci > cj
		}
		return unresolved[i] < unresolved[j]
	})

	mentioned := findMentionedCharacterIDs(cues, existingChars)

	// Infer gender for each unresolved cluster and pick highest-scoring unused character.
	for _, sp := range unresolved {
		cGender := casting.InferCharacterGender(casting.Character{}, clusterCues[sp])
		bestIdx := -1
		bestScore := -100000
		for idx, ch := range existingChars {
			if usedCharIDs[ch.ID] {
				continue
			}
			score := 0
			if !selfExcluded[sp][ch.ID] {
				score += 100
			}
			score += votes[sp][ch.ID] * 20
			if mentioned[ch.ID] {
				score += 40
			}
			if strings.EqualFold(ch.Role, "Main") {
				score += 18
			}
			chGender := ch.Gender
			if chGender == "" {
				chGender = casting.InferCharacterGender(casting.Character{Name: ch.Name, Aliases: decodeAliasesJSON(ch.AliasesJson)}, nil)
			}
			if cGender != "" && cGender != "neutral" && chGender != "" && chGender != "neutral" {
				if cGender == chGender {
					score += 30
				} else {
					score -= 1000
				}
			}
			// Prefer earlier cast order slightly as tie-breaker.
			score += max(0, 12-idx)
			if score > bestScore {
				bestScore = score
				bestIdx = idx
			}
		}
		if bestIdx >= 0 {
			chosen := existingChars[bestIdx]
			resolved[sp] = chosen
			usedCharIDs[chosen.ID] = true
		}
	}
	return resolved
}

// buildEpisodePool returns existing characters prioritized for the current episode:
// mentioned Main -> mentioned Supporting -> unmentioned Main -> rest.
func buildEpisodePool(cues []subtitles.Cue, existingChars []sqlc.Character) []sqlc.Character {
	if len(existingChars) == 0 {
		return nil
	}
	mentioned := findMentionedCharacterIDs(cues, existingChars)
	hasMentions := len(mentioned) > 0

	var tier0, tier1, tier2, tier3 []sqlc.Character
	for _, ch := range existingChars {
		isMain := strings.EqualFold(ch.Role, "Main")
		isMentioned := mentioned[ch.ID]
		switch {
		case isMentioned && isMain:
			tier0 = append(tier0, ch)
		case isMentioned:
			tier1 = append(tier1, ch)
		case isMain:
			tier2 = append(tier2, ch)
		default:
			tier3 = append(tier3, ch)
		}
	}
	ordered := make([]sqlc.Character, 0, len(existingChars))
	ordered = append(ordered, tier0...)
	ordered = append(ordered, tier1...)
	ordered = append(ordered, tier2...)
	ordered = append(ordered, tier3...)

	capLen := min(len(ordered), 6)
	if hasMentions {
		capLen = min(len(ordered), max(len(tier0)+len(tier1), 3))
		capLen = min(capLen, 8)
	}
	return ordered[:capLen]
}

func chooseGenderCompatibleInPool(pool []sqlc.Character, curIdx int, wantGender string) int {
	if len(pool) == 0 || wantGender == "" || wantGender == "neutral" {
		return curIdx
	}
	if pool[curIdx].Gender == wantGender || pool[curIdx].Gender == "neutral" || pool[curIdx].Gender == "" {
		return curIdx
	}
	for offset := 1; offset < len(pool); offset++ {
		candIdx := (curIdx + offset) % len(pool)
		if pool[candIdx].Gender == wantGender {
			return candIdx
		}
	}
	for offset := 1; offset < len(pool); offset++ {
		candIdx := (curIdx + offset) % len(pool)
		if pool[candIdx].Gender == "neutral" || pool[candIdx].Gender == "" {
			return candIdx
		}
	}
	return curIdx
}
