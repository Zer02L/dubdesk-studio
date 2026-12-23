package catalog

import (
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const BrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type KnownTitleMapping struct {
	IMDbID  string
	TitleRu string
	TitleEn string
}

var KnownMALToIMDb = map[int64]KnownTitleMapping{
	1:     {IMDbID: "tt0213338", TitleRu: "Ковбой Бибоп", TitleEn: "Cowboy Bebop"},
	16498: {IMDbID: "tt2560140", TitleRu: "Атака титанов", TitleEn: "Attack on Titan"},
	1535:  {IMDbID: "tt0877057", TitleRu: "Тетрадь смерти", TitleEn: "Death Note"},
	52991: {IMDbID: "tt22248376", TitleRu: "Провожающая в последний путь Фрирен", TitleEn: "Frieren: Beyond Journey's End"},
	40748: {IMDbID: "tt12343534", TitleRu: "Магическая битва", TitleEn: "Jujutsu Kaisen"},
	38000: {IMDbID: "tt9335498", TitleRu: "Клинок, рассекающий демонов", TitleEn: "Demon Slayer: Kimetsu no Yaiba"},
	44511: {IMDbID: "tt13616990", TitleRu: "Человек-бензопила", TitleEn: "Chainsaw Man"},
	42310: {IMDbID: "tt12590266", TitleRu: "Киберпанк: Бегущие по краю", TitleEn: "Cyberpunk: Edgerunners"},
	5114:  {IMDbID: "tt1355642", TitleRu: "Стальной алхимик: Братство", TitleEn: "Fullmetal Alchemist: Brotherhood"},
	9253:  {IMDbID: "tt1910272", TitleRu: "Врата Штейна", TitleEn: "Steins;Gate"},
	30:    {IMDbID: "tt0112159", TitleRu: "Евангелион", TitleEn: "Neon Genesis Evangelion"},
	199:   {IMDbID: "tt0245429", TitleRu: "Унесённые призраками", TitleEn: "Spirited Away"},
	20:    {IMDbID: "tt0409591", TitleRu: "Наруто", TitleEn: "Naruto"},
	21:    {IMDbID: "tt0388629", TitleRu: "Ван-Пис", TitleEn: "One Piece"},
	30276: {IMDbID: "tt4508902", TitleRu: "Ванпанчмен", TitleEn: "One Punch Man"},
	51009: {IMDbID: "tt12343534", TitleRu: "Магическая битва 2", TitleEn: "Jujutsu Kaisen Season 2"},
	55701: {IMDbID: "tt9335498", TitleRu: "Клинок, рассекающий демонов: Тренировка столпов", TitleEn: "Demon Slayer: Hashira Training Arc"},
	52299: {IMDbID: "tt21209876", TitleRu: "Поднятие уровня в одиночку", TitleEn: "Solo Leveling"},
	57334: {IMDbID: "tt30217403", TitleRu: "Дандадан", TitleEn: "Dandadan"},
	54492: {IMDbID: "tt26743760", TitleRu: "Монолог фармацевта", TitleEn: "The Apothecary Diaries"},
}

var titleStopwords = map[string]struct{}{
	"the": {}, "a": {}, "an": {}, "of": {}, "in": {}, "to": {}, "no": {},
	"wa": {}, "ga": {}, "wo": {}, "and": {}, "season": {}, "tv": {},
	"в": {}, "и": {}, "на": {}, "по": {}, "с": {}, "к": {}, "сезон": {},
}

// NormalizeTitle lowercases, folds ё->е, strips combining marks, punctuation, and collapses spaces.
func NormalizeTitle(raw string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
		} else if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// TokenizeTitle returns normalized tokens >= 2 runes excluding common stopwords.
func TokenizeTitle(raw string) []string {
	norm := NormalizeTitle(raw)
	if norm == "" {
		return nil
	}
	parts := strings.Fields(norm)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len([]rune(p)) < 2 {
			continue
		}
		if _, stop := titleStopwords[p]; stop {
			continue
		}
		out = append(out, p)
	}
	return out
}

// ComputeTitleSimilarity mirrors DubStudio's token containment + Jaccard score in [0, 1].
func ComputeTitleSimilarity(a, b string) float64 {
	normA := NormalizeTitle(a)
	normB := NormalizeTitle(b)
	if normA == "" || normB == "" {
		return 0
	}
	if normA == normB {
		return 1
	}
	tokensA := TokenizeTitle(a)
	tokensB := TokenizeTitle(b)
	if len(tokensA) == 0 || len(tokensB) == 0 {
		return 0
	}
	setB := make(map[string]struct{}, len(tokensB))
	for _, t := range tokensB {
		setB[t] = struct{}{}
	}
	var overlap float64
	for _, t := range tokensA {
		if _, ok := setB[t]; ok {
			overlap += 1
			continue
		}
		if len([]rune(t)) >= 4 {
			for _, tb := range tokensB {
				if strings.HasPrefix(tb, t) || strings.HasPrefix(t, tb) {
					overlap += 0.75
					break
				}
			}
		}
	}
	if overlap == 0 {
		return 0
	}
	containment := overlap / float64(min(len(tokensA), len(tokensB)))
	denom := float64(len(tokensA)+len(tokensB)) - overlap
	jaccard := 0.0
	if denom > 0 {
		jaccard = overlap / denom
	}
	score := containment*0.65 + jaccard*0.35
	return math.Round(score*1000) / 1000
}

// NormalizeCharNameKey produces a canonical key for deduplicating characters across providers.
func NormalizeCharNameKey(raw string) string {
	return strings.ReplaceAll(NormalizeTitle(raw), " ", "")
}

// HasCyrillic reports whether s contains at least one Cyrillic rune.
func HasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

var cyrillicToLatinMap = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d",
	'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i",
	'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n",
	'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'х': "h", 'ц': "ts", 'ч': "ch",
	'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "",
	'э': "e", 'ю': "yu", 'я': "ya",
	'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g",
}

// TransliterateCyrillicToLatin converts Cyrillic characters into clean Latin for cross-script search.
func TransliterateCyrillicToLatin(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if rep, ok := cyrillicToLatinMap[r]; ok {
			b.WriteString(rep)
		} else {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var phoneticReplacer = strings.NewReplacer(
	"shch", "sh",
	"sch", "sh",
	"sht", "st",
	"shp", "sp",
	"dzh", "j",
	"dzi", "ji",
	"dzu", "zu",
	"dz", "j",
	"zh", "j",
	"shi", "si",
	"sha", "sa",
	"shu", "su",
	"sho", "so",
	"chi", "ti",
	"cha", "ta",
	"chu", "tu",
	"cho", "to",
	"qu", "kv",
	"ph", "f",
	"ck", "k",
	"kh", "h",
	"tz", "s",
	"ts", "s",
	"ce", "se",
	"ci", "si",
	"cy", "sy",
	"c", "k",
	"w", "v",
	"z", "s",
	"ey", "ai",
	"ei", "ai",
	"ay", "ai",
	"ie", "i",
	"ee", "i",
	"oo", "o",
	"ou", "o",
	"uu", "u",
	"yu", "u",
	"yo", "o",
)

// PhoneticCharKey produces a script-agnostic phonetic key so Cyrillic names
// (e.g. "Кваль", "Штарк", "Химмель") match Latin/Romaji ("Qual", "Stark", "Himmel").
func PhoneticCharKey(raw string) string {
	lat := NormalizeTitle(TransliterateCyrillicToLatin(raw))
	lat = strings.ReplaceAll(lat, " ", "")
	if lat == "" {
		return ""
	}
	folded := phoneticReplacer.Replace(lat)
	var b strings.Builder
	var prev rune
	for _, r := range folded {
		if r != prev {
			b.WriteRune(r)
			prev = r
		}
	}
	return b.String()
}

// SanitizeHTTPSURL converts protocol-relative or http links to clean https URLs when safe.
func SanitizeHTTPSURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	} else if strings.HasPrefix(s, "http://") {
		s = "https://" + strings.TrimPrefix(s, "http://")
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return ""
	}
	return u.String()
}

func parseCatalogScore(raw string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}

func defaultScoreSourceForProvider(provider, score string) []CatalogScoreSource {
	if strings.TrimSpace(score) == "" {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "shikimori":
		return []CatalogScoreSource{{Source: "shikimori", Label: "Shikimori", Score: score}}
	case "jikan":
		return []CatalogScoreSource{{Source: "mal", Label: "MAL", Score: score}}
	case "yummyanime":
		return []CatalogScoreSource{{Source: "yummyanime", Label: "YummyAnime", Score: score}}
	default:
		if provider == "" {
			return nil
		}
		return []CatalogScoreSource{{Source: strings.ToLower(provider), Label: provider, Score: score}}
	}
}

// MergeScoreSources combines rating sources without duplicates, keeping Shikimori first when present.
func MergeScoreSources(dst []CatalogScoreSource, extra ...CatalogScoreSource) []CatalogScoreSource {
	out := make([]CatalogScoreSource, 0, len(dst)+len(extra))
	seen := make(map[string]int, len(dst)+len(extra))
	add := func(s CatalogScoreSource) {
		key := strings.ToLower(strings.TrimSpace(s.Source))
		score := strings.TrimSpace(s.Score)
		if key == "" || score == "" {
			return
		}
		s.Source = key
		s.Score = score
		if s.Label == "" {
			s.Label = key
		}
		if idx, ok := seen[key]; ok {
			if out[idx].Score == "" {
				out[idx] = s
			}
			return
		}
		seen[key] = len(out)
		out = append(out, s)
	}
	for _, s := range dst {
		add(s)
	}
	for _, s := range extra {
		add(s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(src string) int {
			switch src {
			case "shikimori":
				return 0
			case "mal":
				return 1
			case "yummyanime":
				return 2
			default:
				return 3
			}
		}
		return rank(out[i].Source) < rank(out[j].Source)
	})
	return out
}

// DedupeAndRankCatalogItems merges cross-provider duplicates and sorts by query relevance
// (or by rating descending when query is empty) plus rich metadata.
func DedupeAndRankCatalogItems(query string, items []CatalogItem) []CatalogItem {
	if len(items) <= 1 {
		return items
	}
	deduped := make([]CatalogItem, 0, len(items))
	byMAL := make(map[int64]int, len(items))
	byAniLibria := make(map[int64]int, len(items))
	byIMDb := make(map[string]int, len(items))

	for _, item := range items {
		if len(item.ScoreSources) == 0 && item.Score != "" {
			item.ScoreSources = defaultScoreSourceForProvider(item.Provider, item.Score)
		}
		if known, ok := KnownMALToIMDb[item.MALID]; ok {
			if item.IMDbID == "" {
				item.IMDbID = known.IMDbID
			}
			if item.TitleRu == "" {
				item.TitleRu = known.TitleRu
			}
		}
		dupIdx := -1
		if item.MALID > 0 {
			if idx, ok := byMAL[item.MALID]; ok {
				dupIdx = idx
			}
		}
		if dupIdx < 0 && item.AniLibriaID > 0 {
			if idx, ok := byAniLibria[item.AniLibriaID]; ok {
				dupIdx = idx
			}
		}
		if dupIdx < 0 && item.IMDbID != "" {
			if idx, ok := byIMDb[item.Type+":"+item.IMDbID]; ok {
				dupIdx = idx
			}
		}
		if dupIdx < 0 && item.TitleRu != "" {
			for i := range deduped {
				ex := &deduped[i]
				if ex.TitleRu != "" && item.Type == ex.Type && ComputeTitleSimilarity(item.TitleRu, ex.TitleRu) >= 0.88 {
					dupIdx = i
					break
				}
			}
		}
		if dupIdx < 0 && item.TitleEn != "" {
			for i := range deduped {
				ex := &deduped[i]
				if ex.TitleEn != "" && item.Type == ex.Type && ComputeTitleSimilarity(item.TitleEn, ex.TitleEn) >= 0.90 {
					dupIdx = i
					break
				}
			}
		}
		if dupIdx >= 0 {
			ex := &deduped[dupIdx]
			if ex.MALID == 0 && item.MALID > 0 {
				ex.MALID = item.MALID
				byMAL[item.MALID] = dupIdx
			}
			if ex.AniDBID == 0 && item.AniDBID > 0 {
				ex.AniDBID = item.AniDBID
			}
			if ex.AniLibriaID == 0 && item.AniLibriaID > 0 {
				ex.AniLibriaID = item.AniLibriaID
				byAniLibria[item.AniLibriaID] = dupIdx
			}
			if ex.IMDbID == "" && item.IMDbID != "" {
				ex.IMDbID = item.IMDbID
				byIMDb[ex.Type+":"+item.IMDbID] = dupIdx
			}
			if ex.TitleRu == "" && item.TitleRu != "" {
				ex.TitleRu = item.TitleRu
			}
			if ex.TitleRomaji == "" && item.TitleRomaji != "" {
				ex.TitleRomaji = item.TitleRomaji
			}
			if ex.TitleJa == "" && item.TitleJa != "" {
				ex.TitleJa = item.TitleJa
			}
			if ex.Poster == "" && item.Poster != "" {
				ex.Poster = item.Poster
			}
			if parseCatalogScore(item.Score) > parseCatalogScore(ex.Score) {
				ex.Score = item.Score
			}
			if len(item.ScoreSources) > 0 {
				ex.ScoreSources = MergeScoreSources(ex.ScoreSources, item.ScoreSources...)
			}
			if ex.Synopsis == "" && item.Synopsis != "" {
				ex.Synopsis = item.Synopsis
			}
			if item.EpisodesCount > ex.EpisodesCount {
				ex.EpisodesCount = item.EpisodesCount
			}
			if ex.Year == 0 && item.Year > 0 {
				ex.Year = item.Year
			}
			continue
		}
		idx := len(deduped)
		deduped = append(deduped, item)
		if item.MALID > 0 {
			byMAL[item.MALID] = idx
		}
		if item.AniLibriaID > 0 {
			byAniLibria[item.AniLibriaID] = idx
		}
		if item.IMDbID != "" {
			byIMDb[item.Type+":"+item.IMDbID] = idx
		}
	}

	q := strings.TrimSpace(query)
	metaBonus := func(it CatalogItem) float64 {
		var bonus float64
		if it.AniLibriaID > 0 {
			bonus += 3
		}
		if it.IMDbID != "" {
			bonus += 2
		}
		if it.TitleRu != "" {
			bonus += 1.5
		}
		if it.Poster != "" {
			bonus += 0.5
		}
		return bonus
	}

	if q == "" {
		sort.SliceStable(deduped, func(i, j int) bool {
			si := parseCatalogScore(deduped[i].Score)
			sj := parseCatalogScore(deduped[j].Score)
			if si != sj {
				return si > sj
			}
			return metaBonus(deduped[i]) > metaBonus(deduped[j])
		})
		return deduped
	}

	scoreOf := func(it CatalogItem) float64 {
		rel := max(
			ComputeTitleSimilarity(q, it.TitleRu),
			ComputeTitleSimilarity(q, it.TitleEn),
			ComputeTitleSimilarity(q, it.TitleRomaji),
			ComputeTitleSimilarity(q, it.TitleJa),
		) * 20
		return rel + metaBonus(it) + parseCatalogScore(it.Score)*0.15
	}

	sort.SliceStable(deduped, func(i, j int) bool {
		return scoreOf(deduped[i]) > scoreOf(deduped[j])
	})
	return deduped
}
