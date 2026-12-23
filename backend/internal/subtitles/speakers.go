package subtitles

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reNonSpeechStyle = regexp.MustCompile(`(?i)^(?:oform\w*|оформа?|надпис[ьи]|signs?|titles?|karaoke|караоке|credits?|титры|box|japan\d+|op\d*|ed\d*|opening|ending|приемы|приёмы|каст(?:\s+.*)?|typeset|fx[_\s-]?sign|logo)$`)
	reTrailingDigits = regexp.MustCompile(`^([A-Za-zА-Яа-яЁё]+)(\d+)$`)
	reShortGenderNum = regexp.MustCompile(`^([жм])(\d*)$`)
)

var nonSpeechSpeakers = map[string]struct{}{
	"надпись":    {},
	"надписи":    {},
	"оформа":     {},
	"оформление": {},
	"оформл":     {},
	"sign":       {},
	"signs":      {},
	"title":      {},
	"titles":     {},
	"caption":    {},
	"note":       {},
	"notes":      {},
	"примечание": {},
	"op":         {},
	"ed":         {},
	"opening":    {},
	"ending":     {},
	"karaoke":    {},
	"караоке":    {},
	"credits":    {},
	"титры":      {},
	"logo":       {},
	"sfx":        {},
	"song":       {},
	"песня":      {},
	"typeset":    {},
	"ts":         {},
	"fx":         {},
	"fx_sign":    {},
	"текст":      {},
}

var knownDubberNicknames = map[string]struct{}{
	"dejz":       {},
	"дейз":       {},
	"malevich":   {},
	"малевич":    {},
	"nuts":       {},
	"натс":       {},
	"стакан":     {},
	"stakan":     {},
	"гусь":       {},
	"gus":        {},
	"эйб":        {},
	"abe":        {},
	"рени":       {},
	"reni":       {},
	"седрикс":    {},
	"sedrix":     {},
	"хеко":       {},
	"heko":       {},
	"hekomi":     {},
	"ада":        {},
	"ada":        {},
	"lupin":      {},
	"люпин":      {},
	"sharon":     {},
	"шарон":      {},
	"silv":       {},
	"сильв":      {},
	"itashi":     {},
	"иташи":      {},
	"amikiri":    {},
	"амикири":    {},
	"slivcis":    {},
	"сливкис":    {},
	"myaska":     {},
	"мяска":      {},
	"cleo":       {},
	"клео":       {},
	"ados":       {},
	"адос":       {},
	"anzen":      {},
	"анзен":      {},
	"kari":       {},
	"кари":       {},
	"zozya":      {},
	"зозя":       {},
	"okanatsoy":  {},
	"gecep":      {},
	"ket":        {},
	"kirisiya":   {},
	"lelik":      {},
	"lelik_time": {},
	"libertina":  {},
	"royz":       {},
	"steycher":   {},
	"mefisto":    {},
	"eladiel":    {},
	"ashdark":    {},
	"derzko":     {},
	"homer":      {},
	"arato":      {},
	"bvia":       {},
	"droed":      {},
	"greatnier":  {},
	"megera":     {},
	"pandora":    {},
	"absentia":   {},
}

var genericRoleWords = map[string]struct{}{
	"врач":            {},
	"доктор":          {},
	"медсестра":       {},
	"следователь":     {},
	"следовательница": {},
	"учитель":         {},
	"учительница":     {},
	"начальник":       {},
	"коллега":         {},
	"охранник":        {},
	"стражник":        {},
	"полицейский":     {},
	"надзиратель":     {},
	"солдат":          {},
	"мужчина":         {},
	"женщина":         {},
	"парень":          {},
	"девушка":         {},
	"мальчик":         {},
	"девочка":         {},
	"ребенок":         {},
	"старик":          {},
	"старуха":         {},
	"диктор":          {},
	"ведущий":         {},
	"голос":           {},
	"телефон":         {},
	"радио":           {},
	"растение":        {},
	"монстр":          {},
	"толпа":           {},
	"все":             {},
	"хор":             {},
	"прохожий":        {},
	"прохожая":        {},
	"бармен":          {},
	"лавочник":        {},
	"продавец":        {},
	"официант":        {},
	"студент":         {},
	"ученик":          {},
	"ученица":         {},
	"массовка":        {},
	"ж":               {},
	"м":               {},
	"man":             {},
	"woman":           {},
	"guard":           {},
	"doctor":          {},
	"nurse":           {},
	"voice":           {},
	"crowd":           {},
	"all":             {},
	"narrator":        {},
	"phone":           {},
	"teacher":         {},
	"boss":            {},
	"student":         {},
}

var kinshipOrModifierWords = map[string]struct{}{
	"мать":      {},
	"мама":      {},
	"отец":      {},
	"папа":      {},
	"брат":      {},
	"сестра":    {},
	"сын":       {},
	"дочь":      {},
	"жена":      {},
	"муж":       {},
	"дед":       {},
	"дедушка":   {},
	"бабушка":   {},
	"дядя":      {},
	"тетя":      {},
	"друг":      {},
	"подруга":   {},
	"мелкий":    {},
	"мелкая":    {},
	"маленький": {},
	"маленькая": {},
	"юный":      {},
	"юная":      {},
	"старый":    {},
	"старая":    {},
	"взрослый":  {},
	"взрослая":  {},
	"mother":    {},
	"father":    {},
	"mom":       {},
	"dad":       {},
	"brother":   {},
	"sister":    {},
	"young":     {},
	"child":     {},
	"kid":       {},
	"old":       {},
}

func normalizeSpeakerFold(raw string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
			prevSpace = false
		} else if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// IsNonSpeechSpeaker reports whether an ASS Name column denotes signs, typesetting, songs, or notes.
func IsNonSpeechSpeaker(name string) bool {
	norm := normalizeSpeakerFold(name)
	if norm == "" {
		return false
	}
	_, ok := nonSpeechSpeakers[norm]
	return ok
}

// IsNonSpeechStyle reports whether an ASS Style column denotes signs, typesetting, OP/ED, or captions.
func IsNonSpeechStyle(style string) bool {
	trimmed := strings.TrimSpace(style)
	if trimmed == "" {
		return false
	}
	return reNonSpeechStyle.MatchString(trimmed)
}

// IsKnownDubberNickname reports whether a speaker label matches a known Russian fandub voicer alias.
func IsKnownDubberNickname(name string) bool {
	norm := normalizeSpeakerFold(name)
	if norm == "" {
		return false
	}
	_, ok := knownDubberNicknames[norm]
	return ok
}

// IsGenericRoleSpeaker reports whether a speaker label describes a background/generic role rather than a named character.
func IsGenericRoleSpeaker(name string) bool {
	norm := normalizeSpeakerFold(name)
	if norm == "" {
		return false
	}
	if _, ok := genericRoleWords[norm]; ok {
		return true
	}
	fields := strings.Fields(norm)
	for _, f := range fields {
		base := f
		if m := reTrailingDigits.FindStringSubmatch(f); len(m) > 1 {
			base = m[1]
		}
		if _, ok := genericRoleWords[base]; ok && base != "м" && base != "ж" {
			return true
		}
		if reShortGenderNum.MatchString(f) && len(fields) == 1 {
			return true
		}
	}
	return false
}

// IsKinshipOrModifiedSpeaker reports whether a speaker label refers to a relative or age variant (e.g. "мать Камии", "Камия мелкий").
func IsKinshipOrModifiedSpeaker(name string) bool {
	norm := normalizeSpeakerFold(name)
	if norm == "" {
		return false
	}
	for _, f := range strings.Fields(norm) {
		if _, ok := kinshipOrModifierWords[f]; ok {
			return true
		}
	}
	return false
}

func capitalizeFirst(s string) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) == 0 {
		return ""
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// CleanSpeakerLabel strips stress marks, extracts trailing gender tags ("врач м", "растение ж", "ж1"),
// spaces numbered generic roles ("охранник1" -> "Охранник 1"), and reports whether the role is generic.
func CleanSpeakerLabel(raw string) (cleanName string, genderHint string, isGeneric bool) {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	collapsed := strings.Join(strings.Fields(b.String()), " ")
	if collapsed == "" {
		return "", "", false
	}

	fields := strings.Fields(collapsed)
	if len(fields) == 1 {
		lower := strings.ToLower(strings.ReplaceAll(fields[0], "ё", "е"))
		if m := reShortGenderNum.FindStringSubmatch(lower); len(m) > 1 {
			base := "Женщина"
			g := "female"
			if m[1] == "м" {
				base = "Мужчина"
				g = "male"
			}
			if m[2] != "" {
				return base + " " + m[2], g, true
			}
			return base, g, true
		}
	}

	if len(fields) >= 2 {
		lastLower := strings.ToLower(strings.ReplaceAll(fields[len(fields)-1], "ё", "е"))
		switch lastLower {
		case "м":
			genderHint = "male"
			fields = fields[:len(fields)-1]
		case "ж":
			genderHint = "female"
			fields = fields[:len(fields)-1]
		}
	}

	joined := strings.Join(fields, " ")
	isGeneric = IsGenericRoleSpeaker(joined)
	if isGeneric {
		for i, f := range fields {
			if m := reTrailingDigits.FindStringSubmatch(f); len(m) > 2 {
				fields[i] = m[1] + " " + m[2]
			}
		}
		joined = capitalizeFirst(strings.Join(fields, " "))
		if genderHint != "" {
			baseFold := normalizeSpeakerFold(joined)
			if baseFold == "растение" || baseFold == "голос" || baseFold == "толпа" || baseFold == "все" {
				switch genderHint {
				case "male":
					joined += " (М)"
				case "female":
					joined += " (Ж)"
				}
			}
		}
		return joined, genderHint, true
	}

	return joined, genderHint, false
}
