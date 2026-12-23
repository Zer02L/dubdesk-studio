package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var reNumericOnly = regexp.MustCompile(`^\d+$`)

// DetailsEnrichmentService cross-enriches Shikimori / Jikan / AniLibria / YummyAnime details
// with AniList genders & aliases, Ani.zip AniDB/IMDb mappings, AniLibria HLS streams, and Cinemeta IDs.
type DetailsEnrichmentService struct {
	Client           *http.Client
	AniLibriaBaseURL string
	AniLibriaHostURL string
	CinemetaBaseURL  string
	ShikimoriBaseURL string
	MetaCache        *MetadataCache
}

// SetMetadataCache attaches a shared metadata cache for Ani.zip, AniList, and Shikimori lookups.
func (d *DetailsEnrichmentService) SetMetadataCache(mc *MetadataCache) {
	d.MetaCache = mc
}

func NewDetailsEnrichmentService(client *http.Client, anilibriaBase, anilibriaHost, cinemetaBase string) *DetailsEnrichmentService {
	if anilibriaBase == "" {
		anilibriaBase = "https://anilibria.top/api/v1"
	}
	if anilibriaHost == "" {
		anilibriaHost = "https://anilibria.top"
	}
	if cinemetaBase == "" {
		cinemetaBase = "https://v3-cinemeta.strem.io"
	}
	return &DetailsEnrichmentService{
		Client:           client,
		AniLibriaBaseURL: strings.TrimRight(anilibriaBase, "/"),
		AniLibriaHostURL: strings.TrimRight(anilibriaHost, "/"),
		CinemetaBaseURL:  strings.TrimRight(cinemetaBase, "/"),
		ShikimoriBaseURL: "https://shikimori.io",
	}
}

func (d *DetailsEnrichmentService) shikiBase() string {
	if d.ShikimoriBaseURL != "" {
		return strings.TrimRight(d.ShikimoriBaseURL, "/")
	}
	return "https://shikimori.io"
}

func (d *DetailsEnrichmentService) EnrichDetails(ctx context.Context, providerName, _ string, base *catalog.CatalogDetails) (*catalog.CatalogDetails, error) {
	if base == nil {
		return nil, nil
	}
	out := *base
	out.Characters = append([]catalog.CatalogCharacter{}, base.Characters...)
	out.Episodes = append([]catalog.CatalogEpisode{}, base.Episodes...)

	switch strings.ToLower(providerName) {
	case "cinemeta":
		d.enrichCinemeta(ctx, &out)
		return &out, nil
	case "anilibria":
		d.enrichAniLibria(ctx, &out)
		return &out, nil
	default:
		if out.Item.MALID == 0 && (out.Item.Type == "anime" || out.Item.Type == "") {
			out.Item.MALID = d.MetaCache.SearchShikimoriAnimeMALID(ctx, d.Client, d.shikiBase(), out.Item.TitleEn, out.Item.TitleRu)
			if out.Item.MALID == 0 {
				query := out.Item.TitleEn
				if query == "" {
					query = out.Item.TitleRu
				}
				if alMAL, _, alChars := FetchAniListAnimeCharactersBySearch(ctx, d.Client, query); alMAL > 0 {
					out.Item.MALID = alMAL
				} else if len(alChars) > 0 && len(out.Characters) == 0 {
					out.Characters = MergeAnimeCast(alChars, nil, out.Characters, nil, 30)
				}
			}
		}
		if out.Item.MALID > 0 {
			d.enrichMALAnime(ctx, &out, providerName)
		}
		return &out, nil
	}
}

func (d *DetailsEnrichmentService) enrichMALAnime(ctx context.Context, det *catalog.CatalogDetails, providerName string) {
	malID := det.Item.MALID
	if known, ok := catalog.KnownMALToIMDb[malID]; ok {
		if det.Item.IMDbID == "" {
			det.Item.IMDbID = known.IMDbID
		}
		if det.Item.TitleRu == "" {
			det.Item.TitleRu = known.TitleRu
		}
		if det.Item.TitleEn == "" {
			det.Item.TitleEn = known.TitleEn
		}
	}

	var aniZip *AniZipMapping
	var alChars []AniListCharacterMeta
	var shikiChars []catalog.CatalogCharacter
	var shikiScore string
	var matchedAL *AniLibriaRelease
	var resolvedIMDb string

	hasShikiScore := false
	for _, s := range det.Item.ScoreSources {
		if strings.EqualFold(s.Source, "shikimori") && s.Score != "" {
			hasShikiScore = true
			break
		}
	}
	needShikiScore := !strings.EqualFold(providerName, "shikimori") && !hasShikiScore && malID > 0

	needShikiRoles := !strings.EqualFold(providerName, "shikimori") || len(det.Characters) == 0
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		aniZip = d.MetaCache.ResolveAniZipMapping(ctx, d.Client, malID, det.Item.AniDBID)
	}()
	go func() {
		defer wg.Done()
		_, alChars = d.MetaCache.FetchAniListAnimeCharacters(ctx, d.Client, malID)
	}()
	go func() {
		defer wg.Done()
		if det.Item.AniLibriaID == 0 {
			alCtx, alCancel := context.WithTimeout(ctx, 3500*time.Millisecond)
			defer alCancel()
			matchedAL = FindMatchingAniLibriaRelease(alCtx, d.Client, d.AniLibriaBaseURL, det.Item.TitleEn, det.Item.TitleRu, det.Item.Year, 1, det.Item.Type == "movie")
		}
	}()
	go func() {
		defer wg.Done()
		if det.Item.IMDbID == "" && det.Item.TitleEn != "" {
			cmCtx, cmCancel := context.WithTimeout(ctx, 3500*time.Millisecond)
			defer cmCancel()
			resolvedIMDb = ResolveIMDbIDByTitle(cmCtx, d.Client, d.CinemetaBaseURL, det.Item.TitleEn, det.Item.Type)
		}
	}()
	if needShikiRoles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			shikiChars = d.MetaCache.FetchShikimoriAnimeRoles(ctx, d.Client, d.shikiBase(), malID)
		}()
	}
	if needShikiScore {
		wg.Add(1)
		go func() {
			defer wg.Done()
			shikiScore = FetchShikimoriAnimeScore(ctx, d.Client, d.shikiBase(), malID)
		}()
	}
	wg.Wait()

	if shikiScore != "" {
		det.Item.ScoreSources = catalog.MergeScoreSources(
			det.Item.ScoreSources,
			catalog.CatalogScoreSource{Source: "shikimori", Label: "Shikimori", Score: shikiScore},
		)
		if det.Item.Score == "" {
			det.Item.Score = shikiScore
		}
	}

	if aniZip != nil {
		if det.Item.AniDBID == 0 && aniZip.AniDBID > 0 {
			det.Item.AniDBID = aniZip.AniDBID
		}
		if det.Item.IMDbID == "" && reValidIMDbID.MatchString(aniZip.IMDbID) {
			det.Item.IMDbID = aniZip.IMDbID
		}
		if det.Item.TitleRu == "" && aniZip.TitleRu != "" {
			det.Item.TitleRu = aniZip.TitleRu
		}
		if det.Item.TitleEn == "" && aniZip.TitleEn != "" {
			det.Item.TitleEn = aniZip.TitleEn
		}
		if det.Item.TitleJa == "" && aniZip.TitleJa != "" {
			det.Item.TitleJa = aniZip.TitleJa
		}
		if det.Item.Poster == "" && aniZip.Poster != "" {
			det.Item.Poster = aniZip.Poster
		}
	}
	if det.Item.IMDbID == "" && resolvedIMDb != "" {
		det.Item.IMDbID = resolvedIMDb
	}

	if matchedAL != nil {
		det.Item.AniLibriaID = matchedAL.ID
		if det.Item.TitleRu == "" && matchedAL.Name.Main != "" {
			det.Item.TitleRu = matchedAL.Name.Main
		}
		if det.Item.Synopsis == "" && matchedAL.Description != "" {
			det.Item.Synopsis = matchedAL.Description
		}
		if det.Item.Poster == "" {
			det.Item.Poster = ResolveAniLibriaPoster(d.AniLibriaHostURL, matchedAL.Poster)
		}
		det.Episodes = mergeEpisodesWithAniLibria(det.Episodes, aniZip, matchedAL.Episodes, det.Item.EpisodesCount)
	} else if aniZip != nil && len(aniZip.Episodes) > 0 {
		det.Episodes = mergeEpisodesWithAniLibria(det.Episodes, aniZip, nil, det.Item.EpisodesCount)
	}

	var anidbChars []catalog.CharacterSearchResult
	if det.Item.AniDBID > 0 {
		anidbChars, _ = FetchAniDBAnimeCharacters(ctx, d.Client, det.Item.AniDBID)
	}
	det.Characters = MergeAnimeCast(alChars, shikiChars, det.Characters, anidbChars, 30)
}

func tokensPhoneticallyEqual(a, b string) bool {
	if a == b {
		return true
	}
	pa := catalog.PhoneticCharKey(a)
	pb := catalog.PhoneticCharKey(b)
	if len(pa) < 3 || len(pb) < 3 {
		return false
	}
	if pa == pb {
		return true
	}
	return false
}

func allTokensMatchUnordered(ta, tb []string) bool {
	if len(ta) == 0 || len(ta) != len(tb) {
		return false
	}
	used := make([]bool, len(tb))
	for _, a := range ta {
		matched := false
		for j, b := range tb {
			if !used[j] && tokensPhoneticallyEqual(a, b) {
				used[j] = true
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func singleCharNameVariantMatch(a, b string) bool {
	ka := catalog.NormalizeCharNameKey(a)
	kb := catalog.NormalizeCharNameKey(b)
	if ka == "" || kb == "" {
		return false
	}
	if ka == kb {
		return true
	}

	ta := strings.Fields(catalog.NormalizeTitle(a))
	tb := strings.Fields(catalog.NormalizeTitle(b))
	if len(ta) <= 1 && len(tb) <= 1 {
		pa := catalog.PhoneticCharKey(a)
		pb := catalog.PhoneticCharKey(b)
		if len(pa) >= 3 && pa == pb {
			if catalog.HasCyrillic(a) != catalog.HasCyrillic(b) || len(pa) >= 4 {
				return true
			}
		}
		return false
	}

	if len(ta) >= 2 && len(ta) == len(tb) {
		return allTokensMatchUnordered(ta, tb)
	}

	// Strict subset containment (e.g. "Edward Wong" inside "Edward Wong Hau Pepelu Tivrusky IV").
	// Never merge two names when each carries differing tokens (e.g. "Sagiri Yamada Asaemon" vs "Shion Yamada Asaemon").
	if len(ta) >= 2 && len(tb) >= 2 {
		shorter, longer := ta, tb
		if len(tb) < len(ta) {
			shorter, longer = tb, ta
		}
		used := make([]bool, len(longer))
		for _, st := range shorter {
			found := false
			for j, lt := range longer {
				if !used[j] && tokensPhoneticallyEqual(st, lt) {
					used[j] = true
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	return false
}

func characterNamesMatch(namesA, namesB []string) bool {
	expand := func(raw string) []string {
		if fb := flipCommaName(raw); fb != "" {
			return []string{raw, fb}
		}
		return []string{raw}
	}
	for _, rawA := range namesA {
		if strings.TrimSpace(rawA) == "" {
			continue
		}
		altsA := expand(rawA)
		for _, rawB := range namesB {
			if strings.TrimSpace(rawB) == "" {
				continue
			}
			for _, a := range altsA {
				for _, b := range expand(rawB) {
					if singleCharNameVariantMatch(a, b) {
						return true
					}
				}
			}
		}
	}
	return false
}

// MergeAnimeCast prioritizes AniList [ROLE, RELEVANCE] cast ordering while preserving Russian Shikimori names, aliases, genders, and avatars.
func MergeAnimeCast(
	alChars []AniListCharacterMeta,
	shikiChars []catalog.CatalogCharacter,
	existingChars []catalog.CatalogCharacter,
	anidbChars []catalog.CharacterSearchResult,
	limit int,
) []catalog.CatalogCharacter {
	if limit <= 0 {
		limit = 30
	}

	// Unified secondary pool: prefer Shikimori (Cyrillic names) before existing provider chars (e.g. Jikan).
	pool := make([]catalog.CatalogCharacter, 0, len(shikiChars)+len(existingChars))
	poolUsed := make([]bool, 0, len(shikiChars)+len(existingChars))
	addToPool := func(ch catalog.CatalogCharacter) {
		names := append([]string{ch.Name}, ch.Aliases...)
		for i := range pool {
			pNames := append([]string{pool[i].Name}, pool[i].Aliases...)
			if characterNamesMatch(names, pNames) {
				if hasCyrillic(ch.Name) && !hasCyrillic(pool[i].Name) {
					pool[i].Name = ch.Name
				}
				if pool[i].Gender == "" {
					pool[i].Gender = ch.Gender
				}
				if pool[i].Avatar == "" {
					pool[i].Avatar = ch.Avatar
				}
				if strings.EqualFold(ch.Role, "Main") {
					pool[i].Role = "Main"
				}
				pool[i].Aliases = buildCharacterAliases(append(pNames, names...)...)
				return
			}
		}
		pool = append(pool, ch)
		poolUsed = append(poolUsed, false)
	}
	for _, ch := range shikiChars {
		addToPool(ch)
	}
	for _, ch := range existingChars {
		addToPool(ch)
	}

	anidbUsed := make([]bool, len(anidbChars))
	findAniDB := func(names []string) *catalog.CharacterSearchResult {
		for i := range anidbChars {
			if anidbUsed[i] {
				continue
			}
			acNames := append([]string{anidbChars[i].Name}, anidbChars[i].Aliases...)
			if characterNamesMatch(names, acNames) {
				anidbUsed[i] = true
				return &anidbChars[i]
			}
		}
		return nil
	}

	out := make([]catalog.CatalogCharacter, 0, min(limit, len(alChars)+len(pool)+len(anidbChars)))

	// 1. Walk AniList characters in [ROLE, RELEVANCE] order first so key cast (e.g. Himmel) is never dropped alphabetically.
	for _, al := range alChars {
		alNames := append([]string{al.FullName, al.NativeName}, al.Aliases...)
		var matchedPool *catalog.CatalogCharacter
		for i := range pool {
			if poolUsed[i] {
				continue
			}
			pNames := append([]string{pool[i].Name}, pool[i].Aliases...)
			if characterNamesMatch(alNames, pNames) {
				poolUsed[i] = true
				matchedPool = &pool[i]
				break
			}
		}

		merged := catalog.CatalogCharacter{
			ID:      fmt.Sprintf("char-al-%d", al.ID),
			Name:    al.FullName,
			Role:    al.Role,
			Gender:  al.Gender,
			Aliases: buildCharacterAliases(alNames...),
			Avatar:  al.Avatar,
		}
		if matchedPool != nil {
			if matchedPool.ID != "" {
				merged.ID = matchedPool.ID
			}
			if hasCyrillic(matchedPool.Name) {
				merged.Name = matchedPool.Name
			}
			if strings.EqualFold(matchedPool.Role, "Main") {
				merged.Role = "Main"
			}
			if merged.Gender == "" {
				merged.Gender = matchedPool.Gender
			}
			if matchedPool.Avatar != "" {
				merged.Avatar = matchedPool.Avatar
			}
			merged.Aliases = buildCharacterAliases(append(append([]string{matchedPool.Name}, matchedPool.Aliases...), merged.Aliases...)...)
		}
		if ac := findAniDB(append([]string{merged.Name}, merged.Aliases...)); ac != nil {
			if merged.Gender == "" {
				merged.Gender = ac.Gender
			}
			if merged.Avatar == "" {
				merged.Avatar = ac.Avatar
			}
			if strings.EqualFold(ac.Role, "Main") {
				merged.Role = "Main"
			}
			merged.Aliases = buildCharacterAliases(append(merged.Aliases, append([]string{ac.Name}, ac.Aliases...)...)...)
		}
		out = append(out, merged)
	}

	// 2. Append remaining pool characters: Main first, then Supporting.
	for _, wantMain := range []bool{true, false} {
		for i, ch := range pool {
			if poolUsed[i] {
				continue
			}
			isMain := strings.EqualFold(ch.Role, "Main")
			if isMain != wantMain {
				continue
			}
			poolUsed[i] = true
			if ac := findAniDB(append([]string{ch.Name}, ch.Aliases...)); ac != nil {
				if ch.Gender == "" {
					ch.Gender = ac.Gender
				}
				if ch.Avatar == "" {
					ch.Avatar = ac.Avatar
				}
				ch.Aliases = buildCharacterAliases(append(ch.Aliases, append([]string{ac.Name}, ac.Aliases...)...)...)
			}
			out = append(out, ch)
		}
	}

	// 3. Append any remaining AniDB characters.
	for i, ac := range anidbChars {
		if anidbUsed[i] {
			continue
		}
		out = append(out, catalog.CatalogCharacter{
			ID:      ac.ID,
			Name:    ac.Name,
			Role:    ac.Role,
			Gender:  ac.Gender,
			Aliases: ac.Aliases,
			Avatar:  ac.Avatar,
		})
	}

	deduped := dedupeCatalogCharacters(out)
	sort.SliceStable(deduped, func(i, j int) bool {
		return deduped[i].Role == "Main" && deduped[j].Role != "Main"
	})
	if limit > 0 && len(deduped) > limit {
		deduped = deduped[:limit]
	}
	return deduped
}

// dedupeCatalogCharacters collapses entries that share a normalized name/alias
// and keeps the illustrated variant. Order is left untouched so AniList
// [ROLE, RELEVANCE] ordering survives enrichment.
func dedupeCatalogCharacters(chars []catalog.CatalogCharacter) []catalog.CatalogCharacter {
	seen := make(map[string]int, len(chars)*2)
	out := make([]catalog.CatalogCharacter, 0, len(chars))
	for _, ch := range chars {
		keys := []string{catalog.NormalizeCharNameKey(ch.Name)}
		for _, al := range ch.Aliases {
			keys = append(keys, catalog.NormalizeCharNameKey(al))
		}
		target := -1
		for _, k := range keys {
			if idx, ok := seen[k]; ok {
				target = idx
				break
			}
		}
		if target < 0 {
			target = len(out)
			out = append(out, ch)
		} else {
			prev := &out[target]
			if prev.Avatar == "" {
				prev.Avatar = ch.Avatar
			}
			if prev.Gender == "" {
				prev.Gender = ch.Gender
			}
			if prev.Role != "Main" && strings.EqualFold(ch.Role, "Main") {
				prev.Role = "Main"
			}
			names := append(append([]string{prev.Name}, prev.Aliases...), ch.Name)
			prev.Aliases = buildCharacterAliases(append(names, ch.Aliases...)...)
		}
		merged := out[target]
		keys = []string{catalog.NormalizeCharNameKey(merged.Name)}
		for _, al := range merged.Aliases {
			keys = append(keys, catalog.NormalizeCharNameKey(al))
		}
		for _, k := range keys {
			if k != "" {
				seen[k] = target
			}
		}
	}
	return out
}

func (d *DetailsEnrichmentService) enrichAniLibria(ctx context.Context, det *catalog.CatalogDetails) {
	query := det.Item.TitleEn
	if query == "" {
		query = det.Item.TitleRu
	}
	if query == "" {
		return
	}
	if malID := d.MetaCache.SearchShikimoriAnimeMALID(ctx, d.Client, d.shikiBase(), det.Item.TitleEn, det.Item.TitleRu); malID > 0 {
		det.Item.MALID = malID
		d.enrichMALAnime(ctx, det, "anilibria")
		return
	}
	var alChars []AniListCharacterMeta
	for _, q := range []string{det.Item.TitleEn, det.Item.TitleRu} {
		if strings.TrimSpace(q) == "" {
			continue
		}
		if malID, _, chars := FetchAniListAnimeCharactersBySearch(ctx, d.Client, q); malID > 0 || len(chars) > 0 {
			if malID > 0 {
				det.Item.MALID = malID
				d.enrichMALAnime(ctx, det, "anilibria")
				return
			}
			alChars = chars
			break
		}
	}
	if len(alChars) > 0 {
		det.Characters = MergeAnimeCast(alChars, nil, det.Characters, nil, 30)
	}
	if det.Item.IMDbID == "" {
		det.Item.IMDbID = ResolveIMDbIDByTitle(ctx, d.Client, d.CinemetaBaseURL, query, det.Item.Type)
	}
}

func (d *DetailsEnrichmentService) enrichCinemeta(ctx context.Context, det *catalog.CatalogDetails) {
	if det == nil || !reValidIMDbID.MatchString(det.Item.IMDbID) {
		return
	}
	var resolved []catalog.CatalogCharacter
	if det.Item.Type == "series" {
		if chars, err := FetchTVmazeShowCast(ctx, d.Client, det.Item.IMDbID); err == nil && len(chars) > 0 {
			resolved = chars
		}
	}
	if len(resolved) == 0 {
		if chars, err := FetchWikidataCastByIMDb(ctx, d.Client, det.Item.IMDbID); err == nil && len(chars) > 0 {
			resolved = chars
		}
	}
	if len(resolved) > 0 {
		det.Characters = resolved
	}
}

func mergeEpisodesWithAniLibria(base []catalog.CatalogEpisode, aniZip *AniZipMapping, alEps []AniLibriaEpisode, expectedCount int) []catalog.CatalogEpisode {
	byNum := make(map[int]catalog.CatalogEpisode)
	maxEp := expectedCount
	for _, ep := range base {
		if ep.Number > 0 {
			byNum[ep.Number] = ep
			if ep.Number > maxEp {
				maxEp = ep.Number
			}
		}
	}
	if aniZip != nil {
		for _, ep := range aniZip.Episodes {
			if ep.Number <= 0 {
				continue
			}
			cur := byNum[ep.Number]
			cur.Number = ep.Number
			if ep.Title != "" && (cur.Title == "" || strings.HasPrefix(cur.Title, "Серия ")) {
				cur.Title = ep.Title
			}
			if cur.Aired == "" {
				cur.Aired = ep.Aired
			}
			byNum[ep.Number] = cur
			if ep.Number > maxEp {
				maxEp = ep.Number
			}
		}
	}
	for _, ep := range alEps {
		num := int(math.Round(ep.Ordinal))
		if num <= 0 || math.Abs(ep.Ordinal-float64(num)) > 0.01 {
			continue
		}
		cur := byNum[num]
		cur.Number = num
		ruName := strings.TrimSpace(ep.Name)
		if ruName != "" && !reNumericOnly.MatchString(ruName) {
			cur.Title = ruName
		} else if cur.Title == "" {
			cur.Title = fmt.Sprintf("Серия %d", num)
		}
		if ep.Duration > 0 {
			cur.DurationSec = int(math.Round(ep.Duration))
		}
		if ep.HLS1080 != "" {
			cur.HLS1080URL = ep.HLS1080
		}
		if ep.HLS720 != "" {
			cur.HLS720URL = ep.HLS720
		}
		hls := ep.HLS1080
		if hls == "" {
			hls = ep.HLS720
		}
		if hls == "" {
			hls = ep.HLS480
		}
		if hls != "" {
			cur.HLSURL = hls
		}
		byNum[num] = cur
		if num > maxEp {
			maxEp = num
		}
	}
	if maxEp > 200 {
		maxEp = 200
	}
	for i := 1; i <= maxEp; i++ {
		if _, ok := byNum[i]; !ok {
			byNum[i] = catalog.CatalogEpisode{Number: i, Title: "Серия " + strconv.Itoa(i)}
		}
	}
	out := make([]catalog.CatalogEpisode, 0, len(byNum))
	for _, ep := range byNum {
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}
