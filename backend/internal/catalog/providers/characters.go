package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var reLatinAliasCheck = regexp.MustCompile(`(?i)^[a-z0-9 .,'’-]{2,}$`)

// sortCharacterResultsForDisplay puts illustrated characters first, then main
// roles, while keeping the provider's relevance order for equal candidates.
func sortCharacterResultsForDisplay(chars []catalog.CharacterSearchResult) {
	sort.SliceStable(chars, func(i, j int) bool {
		ai, aj := strings.TrimSpace(chars[i].Avatar) != "", strings.TrimSpace(chars[j].Avatar) != ""
		if ai != aj {
			return ai
		}
		mi, mj := strings.EqualFold(chars[i].Role, "Main"), strings.EqualFold(chars[j].Role, "Main")
		if mi != mj {
			return mi
		}
		return false
	})
}

type cachedAnimeCast struct {
	chars      []catalog.CharacterSearchResult
	episodeMap map[string]map[int]bool
	warning    string
	expiresAt  time.Time
}

// CharacterSearchService combines AniDB XML, Ani.zip mappings, AniList GraphQL, Shikimori, Jikan (MAL), Kitsu, TVmaze, Wikidata, Wikipedia, and Danbooru/Safebooru fan art character search.
type CharacterSearchService struct {
	Client           *http.Client
	ShikimoriBaseURL string
	JikanBaseURL     string
	KitsuBaseURL     string
	WikiRuBaseURL    string
	WikiEnBaseURL    string
	DanbooruBaseURL  string
	SafebooruBaseURL string

	castMu    sync.Mutex
	castCache map[string]cachedAnimeCast
}

func NewCharacterSearchService(client *http.Client) *CharacterSearchService {
	return &CharacterSearchService{Client: client, ShikimoriBaseURL: "https://shikimori.io"}
}

func (cs *CharacterSearchService) shikiBase() string {
	if cs.ShikimoriBaseURL != "" {
		return strings.TrimRight(cs.ShikimoriBaseURL, "/")
	}
	return "https://shikimori.io"
}

func (cs *CharacterSearchService) jikanBase() string {
	if cs.JikanBaseURL != "" {
		return strings.TrimRight(cs.JikanBaseURL, "/")
	}
	return defaultJikanBaseURL
}

func (cs *CharacterSearchService) kitsuBase() string {
	if cs.KitsuBaseURL != "" {
		return strings.TrimRight(cs.KitsuBaseURL, "/")
	}
	return defaultKitsuBaseURL
}

func (cs *CharacterSearchService) danbooruBase() string {
	if cs.DanbooruBaseURL != "" {
		return strings.TrimRight(cs.DanbooruBaseURL, "/")
	}
	return defaultDanbooruBaseURL
}

func (cs *CharacterSearchService) safebooruBase() string {
	if cs.SafebooruBaseURL != "" {
		return strings.TrimRight(cs.SafebooruBaseURL, "/")
	}
	return defaultSafebooruBaseURL
}

func (cs *CharacterSearchService) SearchCharacters(ctx context.Context, q catalog.CharacterSearchQuery) (*catalog.CharacterSearchResponse, error) {
	rawQuery := strings.TrimSpace(q.Query)
	if runes := []rune(rawQuery); len(runes) > 120 {
		rawQuery = string(runes[:120])
	}
	parsedAid, _, cleanQuery := ParseAniDBURLOrID(rawQuery)
	resolvedAniDB := q.AniDBID
	if resolvedAniDB == 0 {
		resolvedAniDB = parsedAid
	}
	resolvedMAL := q.MALID
	mappedTitle := strings.TrimSpace(q.Title)

	if resolvedAniDB > 0 && resolvedMAL == 0 {
		if mp := ResolveAniZipMapping(ctx, cs.Client, 0, resolvedAniDB); mp != nil {
			resolvedMAL = mp.MALID
			if mp.TitleRu != "" {
				mappedTitle = mp.TitleRu
			} else if mappedTitle == "" {
				mappedTitle = mp.TitleEn
			}
		}
	} else if resolvedMAL > 0 && resolvedAniDB == 0 {
		if mp := ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil {
			resolvedAniDB = mp.AniDBID
			if mp.TitleRu != "" {
				mappedTitle = mp.TitleRu
			} else if mappedTitle == "" {
				mappedTitle = mp.TitleEn
			}
		}
	}

	if cleanQuery == "" && (resolvedAniDB > 0 || resolvedMAL > 0) {
		cast, episodeMap, warning := cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
		return animeCastResponse(cast, episodeMap, warning, q.Episode, resolvedAniDB), nil
	}

	if cleanQuery == "" && reValidIMDbID.MatchString(q.IMDbID) {
		cast, source := cs.fetchIMDbCast(ctx, q.IMDbID, q.Season, q.Episode, q.Type, mappedTitle)
		return &catalog.CharacterSearchResponse{
			Characters: cast,
			Source:     source,
		}, nil
	}

	if cleanQuery == "" && mappedTitle != "" {
		if q.Type == "series" || q.Type == "movie" {
			if imdbID := ResolveIMDbIDByTitle(ctx, cs.Client, "", mappedTitle, q.Type); imdbID != "" {
				cast, source := cs.fetchIMDbCast(ctx, imdbID, q.Season, q.Episode, q.Type, mappedTitle)
				return &catalog.CharacterSearchResponse{
					Characters: cast,
					Source:     source,
				}, nil
			}
			return &catalog.CharacterSearchResponse{
				Characters: []catalog.CharacterSearchResult{},
				Source:     "imdb-cast",
			}, nil
		}

		if malID := SearchShikimoriAnimeMALID(ctx, cs.Client, cs.shikiBase(), mappedTitle, mappedTitle); malID > 0 {
			resolvedMAL = malID
			if mp := ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
				resolvedAniDB = mp.AniDBID
			}
			cast, episodeMap, warning := cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
			if len(cast) > 0 {
				return animeCastResponse(cast, episodeMap, warning, q.Episode, resolvedAniDB), nil
			}
		}
		if alMAL, alTitle, alChars := FetchAniListAnimeCharactersBySearch(ctx, cs.Client, mappedTitle); alMAL > 0 || len(alChars) > 0 {
			if alMAL > 0 {
				resolvedMAL = alMAL
				if mp := ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
					resolvedAniDB = mp.AniDBID
				}
				cast, episodeMap, warning := cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
				if len(cast) > 0 {
					return animeCastResponse(cast, episodeMap, warning, q.Episode, resolvedAniDB), nil
				}
			}
			if mappedTitle == "" {
				mappedTitle = alTitle
			}
			cast := make([]catalog.CharacterSearchResult, 0, len(alChars))
			for _, al := range alChars {
				cast = append(cast, catalog.CharacterSearchResult{
					ID:         fmt.Sprintf("char-al-%d", al.ID),
					Name:       al.FullName,
					NativeName: al.NativeName,
					Role:       al.Role,
					Gender:     al.Gender,
					Aliases:    al.Aliases,
					Avatar:     al.Avatar,
					AnimeTitle: mappedTitle,
					Source:     "AniList",
				})
			}
			sortCharacterResultsForDisplay(cast)
			if len(cast) > 30 {
				cast = cast[:30]
			}
			if len(cast) > 0 {
				return &catalog.CharacterSearchResponse{
					Characters: cast,
					Source:     "anime-cast",
				}, nil
			}
		}
		if q.Type == "" {
			if imdbID := ResolveIMDbIDByTitle(ctx, cs.Client, "", mappedTitle, "series"); imdbID != "" {
				cast, source := cs.fetchIMDbCast(ctx, imdbID, q.Season, q.Episode, "series", mappedTitle)
				if len(cast) > 0 {
					return &catalog.CharacterSearchResponse{
						Characters: cast,
						Source:     source,
					}, nil
				}
			}
			if imdbID := ResolveIMDbIDByTitle(ctx, cs.Client, "", mappedTitle, "movie"); imdbID != "" {
				cast, source := cs.fetchIMDbCast(ctx, imdbID, 0, 0, "movie", mappedTitle)
				if len(cast) > 0 {
					return &catalog.CharacterSearchResponse{
						Characters: cast,
						Source:     source,
					}, nil
				}
			}
		}
	}

	if len([]rune(cleanQuery)) < 2 {
		return &catalog.CharacterSearchResponse{
			Characters: []catalog.CharacterSearchResult{},
			Source:     "empty",
			AniDBID:    resolvedAniDB,
		}, nil
	}

	var resolvedALTitle string
	hasTitleContext := resolvedMAL > 0 || resolvedAniDB > 0 || reValidIMDbID.MatchString(q.IMDbID) || mappedTitle != ""
	if hasTitleContext && resolvedMAL == 0 && resolvedAniDB == 0 && !reValidIMDbID.MatchString(q.IMDbID) && mappedTitle != "" && q.Type != "series" && q.Type != "movie" {
		if malID := SearchShikimoriAnimeMALID(ctx, cs.Client, cs.shikiBase(), mappedTitle, mappedTitle); malID > 0 {
			resolvedMAL = malID
			if mp := ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
				resolvedAniDB = mp.AniDBID
			}
		} else if alMAL, alTitle, _ := FetchAniListAnimeCharactersBySearch(ctx, cs.Client, mappedTitle); alMAL > 0 {
			resolvedMAL = alMAL
			resolvedALTitle = alTitle
			if mp := ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
				resolvedAniDB = mp.AniDBID
			}
		}
	}

	sctx, cancel := context.WithTimeout(ctx, 2800*time.Millisecond)
	defer cancel()

	latinQuery := cleanQuery
	if catalog.HasCyrillic(cleanQuery) {
		if tr := catalog.TransliterateCyrillicToLatin(cleanQuery); len([]rune(tr)) >= 2 {
			latinQuery = tr
		}
	}

	var shikiChars, anilistChars, jikanChars, kitsuChars, wikiChars, animeCast, imdbCast []catalog.CharacterSearchResult
	var warning string
	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		shikiChars = searchShikimoriCharacters(sctx, cs.Client, cs.shikiBase(), cleanQuery)
		if len(shikiChars) == 0 && latinQuery != cleanQuery {
			shikiChars = searchShikimoriCharacters(sctx, cs.Client, cs.shikiBase(), latinQuery)
		}
	}()
	go func() {
		defer wg.Done()
		anilistChars = SearchAniListCharactersByName(sctx, cs.Client, latinQuery)
	}()
	go func() {
		defer wg.Done()
		jikanChars = SearchJikanCharacters(sctx, cs.Client, cs.jikanBase(), latinQuery)
	}()
	go func() {
		defer wg.Done()
		kitsuChars = SearchKitsuCharacters(sctx, cs.Client, cs.kitsuBase(), latinQuery)
	}()
	if !hasTitleContext {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wikiChars = SearchWikipediaCharacters(sctx, cs.Client, cs.WikiRuBaseURL, cs.WikiEnBaseURL, cleanQuery)
		}()
	}
	if resolvedAniDB > 0 || resolvedMAL > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			animeCast, _, warning = cs.fetchAnimeCast(sctx, resolvedAniDB, resolvedMAL, mappedTitle)
		}()
	} else if reValidIMDbID.MatchString(q.IMDbID) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			imdbCast, _ = cs.fetchIMDbCast(sctx, q.IMDbID, q.Season, q.Episode, q.Type, mappedTitle)
		}()
	}
	wg.Wait()

	if len(anilistChars) == 0 {
		var resolvedEnglish string
		for _, ch := range animeCast {
			if characterExactMatches(cleanQuery, ch) {
				for _, cand := range append([]string{ch.Name}, ch.Aliases...) {
					if reLatinAliasCheck.MatchString(cand) {
						resolvedEnglish = cand
						break
					}
				}
				if resolvedEnglish != "" {
					break
				}
			}
		}
		if resolvedEnglish == "" && len(shikiChars) > 0 {
			for _, a := range append([]string{shikiChars[0].Name}, shikiChars[0].Aliases...) {
				if reLatinAliasCheck.MatchString(a) {
					resolvedEnglish = a
					break
				}
			}
		}
		if resolvedEnglish != "" && !strings.EqualFold(resolvedEnglish, latinQuery) {
			var rw sync.WaitGroup
			rw.Add(2)
			go func() {
				defer rw.Done()
				anilistChars = SearchAniListCharactersByName(sctx, cs.Client, resolvedEnglish)
			}()
			go func() {
				defer rw.Done()
				if len(jikanChars) == 0 {
					jikanChars = SearchJikanCharacters(sctx, cs.Client, cs.jikanBase(), resolvedEnglish)
				}
			}()
			rw.Wait()
		}
	}

	var combined []catalog.CharacterSearchResult
	var fanArtResults []catalog.CharacterSearchResult

	if hasTitleContext {
		// Prefer exact name/alias matches so "Gabimaru" never pulls in "Gabimaru no Haha".
		for _, ch := range animeCast {
			if characterExactMatches(cleanQuery, ch) {
				combined = append(combined, ch)
			}
		}
		for _, ch := range imdbCast {
			if characterExactMatches(cleanQuery, ch) {
				combined = append(combined, ch)
			}
		}
		for _, c := range anilistChars {
			if !characterExactMatches(cleanQuery, c) {
				continue
			}
			if !characterMatchesTitleContext(c, resolvedMAL, mappedTitle) {
				continue
			}
			combined = mergeCharacterCandidate(combined, c, false)
		}
		// Fall back to whole-token matching (e.g. "Spike" -> "Spike Spiegel") only when no exact match exists.
		if len(combined) == 0 {
			for _, ch := range animeCast {
				if characterTokenMatches(cleanQuery, ch) {
					combined = append(combined, ch)
				}
			}
			for _, ch := range imdbCast {
				if characterTokenMatches(cleanQuery, ch) {
					combined = append(combined, ch)
				}
			}
			for _, c := range anilistChars {
				if !characterTokenMatches(cleanQuery, c) {
					continue
				}
				if !characterMatchesTitleContext(c, resolvedMAL, mappedTitle) {
					continue
				}
				combined = mergeCharacterCandidate(combined, c, false)
			}
		}

		// Only enrich already title-verified characters with matching Shikimori/Jikan/Kitsu portraits.
		var charPicIDs []int64
		for _, c := range shikiChars {
			combined = mergeCharacterCandidateIfMatched(combined, c, true)
		}
		for _, c := range jikanChars {
			beforeLen := len(combined)
			combined = mergeCharacterCandidateIfMatched(combined, c, false)
			if len(combined) == beforeLen && strings.HasPrefix(c.ID, "char-mal-") {
				if idStr := strings.TrimPrefix(c.ID, "char-mal-"); idStr != "" {
					var cid int64
					if _, err := fmt.Sscanf(idStr, "%d", &cid); err == nil && cid > 0 && len(charPicIDs) < 2 {
						// Verify this Jikan candidate actually matched a character in combined.
						for i := range combined {
							if characterNamesMatch(append([]string{c.Name}, c.Aliases...), append([]string{combined[i].Name}, combined[i].Aliases...)) {
								charPicIDs = append(charPicIDs, cid)
								break
							}
						}
					}
				}
			}
		}
		for _, c := range kitsuChars {
			combined = mergeCharacterCandidateIfMatched(combined, c, false)
		}
		// Also collect Jikan char IDs directly from combined (e.g. from FetchJikanAnimeCharacters).
		for i := range combined {
			if strings.HasPrefix(combined[i].ID, "char-mal-") && len(charPicIDs) < 2 {
				var cid int64
				if _, err := fmt.Sscanf(strings.TrimPrefix(combined[i].ID, "char-mal-"), "%d", &cid); err == nil && cid > 0 {
					charPicIDs = append(charPicIDs, cid)
				}
			}
		}

		if len(combined) > 0 {
			extraCtx, extraCancel := context.WithTimeout(ctx, 1800*time.Millisecond)
			defer extraCancel()
			var extraWG sync.WaitGroup
			var jikanPicsMu sync.Mutex
			var jikanPics []string
			for _, cid := range charPicIDs {
				extraWG.Add(1)
				go func(charID int64) {
					defer extraWG.Done()
					pics := FetchJikanCharacterPictures(extraCtx, cs.Client, cs.jikanBase(), charID)
					if len(pics) > 0 {
						jikanPicsMu.Lock()
						jikanPics = append(jikanPics, pics...)
						jikanPicsMu.Unlock()
					}
				}(cid)
			}
			if q.Type != "series" && q.Type != "movie" {
				charNames := append([]string{combined[0].Name, cleanQuery}, combined[0].Aliases...)
				animeTitles := collectAnimeTitles(mappedTitle, q.Title, resolvedALTitle, combined[0].AnimeTitle, combined[0].MediaTitles)
				if len(animeTitles) > 0 {
					extraWG.Add(1)
					go func() {
						defer extraWG.Done()
						fanArtResults = FetchCharacterFanArt(
							extraCtx,
							cs.Client,
							cs.danbooruBase(),
							cs.safebooruBase(),
							combined[0].Name,
							combined[0].AnimeTitle,
							charNames,
							animeTitles,
						)
					}()
				}
			}
			extraWG.Wait()
			for _, pic := range jikanPics {
				combined[0].Avatars = appendUniqueAvatar(combined[0].Avatars, pic)
				if combined[0].Avatar == "" {
					combined[0].Avatar = pic
				}
			}
		}
	} else {
		for _, c := range anilistChars {
			combined = mergeCharacterCandidate(combined, c, false)
		}
		for _, c := range shikiChars {
			combined = mergeCharacterCandidate(combined, c, true)
		}
		for _, c := range jikanChars {
			combined = mergeCharacterCandidate(combined, c, false)
		}
		for _, c := range kitsuChars {
			combined = mergeCharacterCandidate(combined, c, false)
		}
		for _, c := range wikiChars {
			combined = mergeCharacterCandidate(combined, c, false)
		}
	}

	sortCharacterResultsForDisplay(combined)
	if len(fanArtResults) > 0 {
		combined = append(combined, fanArtResults...)
	}
	if len(combined) > 30 {
		combined = combined[:30]
	}

	return &catalog.CharacterSearchResponse{
		Characters: combined,
		Source:     "search",
		AniDBID:    resolvedAniDB,
		Warning:    warning,
	}, nil
}

// fetchIMDbCast returns per-episode guest cast when TVmaze resolves the S/E,
// and marks it with Source "imdb-cast-episode" so clients can trust it without
// applying the cue-based fallback used for whole-title casts.
func (cs *CharacterSearchService) fetchIMDbCast(ctx context.Context, imdbID string, season, episode int, mediaType, mappedTitle string) ([]catalog.CharacterSearchResult, string) {
	var cast []catalog.CharacterSearchResult
	var wdChars []catalog.CatalogCharacter
	source := "imdb-cast"

	var wg sync.WaitGroup
	if mediaType == "series" || (mediaType != "movie" && episode > 0) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cast, _ = FetchTVmazeEpisodeCast(ctx, cs.Client, imdbID, max(1, season), max(1, episode))
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		wdChars, _ = FetchWikidataCastByIMDb(ctx, cs.Client, imdbID)
	}()
	wg.Wait()

	if len(cast) > 0 {
		source = "imdb-cast-episode"
		for _, ch := range wdChars {
			wdRes := catalog.CharacterSearchResult{
				ID:         ch.ID,
				Name:       ch.Name,
				Role:       ch.Role,
				Gender:     ch.Gender,
				Avatar:     ch.Avatar,
				Source:     "Wikidata",
				AnimeTitle: mappedTitle,
				Aliases:    ch.Aliases,
			}
			// Enrich existing TVmaze cast entries with missing avatars/genders/RU names without diluting episode guest cast.
			candNames := append([]string{wdRes.Name}, wdRes.Aliases...)
			for i := range cast {
				ex := &cast[i]
				if characterNamesMatch(candNames, append([]string{ex.Name}, ex.Aliases...)) {
					if ex.Avatar == "" && wdRes.Avatar != "" {
						ex.Avatar = wdRes.Avatar
					}
					ex.Avatars = appendUniqueAvatar(ex.Avatars, ex.Avatar)
					ex.Avatars = appendUniqueAvatar(ex.Avatars, wdRes.Avatar)
					if ex.Gender == "" && wdRes.Gender != "" {
						ex.Gender = wdRes.Gender
					}
					ex.Aliases = buildCharacterAliases(append(ex.Aliases, candNames...)...)
					break
				}
			}
		}
	} else if len(wdChars) > 0 {
		for _, ch := range wdChars {
			cast = append(cast, catalog.CharacterSearchResult{
				ID:         ch.ID,
				Name:       ch.Name,
				Role:       ch.Role,
				Gender:     ch.Gender,
				Avatar:     ch.Avatar,
				Source:     "Wikidata",
				AnimeTitle: mappedTitle,
				Aliases:    ch.Aliases,
			})
		}
	}
	sortCharacterResultsForDisplay(cast)
	return cast, source
}

func (cs *CharacterSearchService) fetchAnimeCast(
	ctx context.Context,
	resolvedAniDB, resolvedMAL int64,
	mappedTitle string,
) ([]catalog.CharacterSearchResult, map[string]map[int]bool, string) {
	cacheKey := fmt.Sprintf("%s|%s|%d|%d", cs.shikiBase(), cs.jikanBase(), resolvedAniDB, resolvedMAL)
	cs.castMu.Lock()
	if cs.castCache != nil {
		if entry, ok := cs.castCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			cs.castMu.Unlock()
			out := make([]catalog.CharacterSearchResult, len(entry.chars))
			copy(out, entry.chars)
			return out, entry.episodeMap, entry.warning
		}
	}
	cs.castMu.Unlock()

	var anidbChars []catalog.CharacterSearchResult
	var anidbEpisodeMap map[string]map[int]bool
	var warning string
	var shikiRoles []shikiRoleRow
	var alTitle string
	var alChars []AniListCharacterMeta
	var jikanChars []catalog.CharacterSearchResult

	var wg sync.WaitGroup
	if resolvedAniDB > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			chars, eps, w := FetchAniDBAnimeCastWithEpisodes(ctx, cs.Client, resolvedAniDB)
			anidbChars = chars
			anidbEpisodeMap = eps
			warning = w
		}()
	}
	if resolvedMAL > 0 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			_ = doGetJSON(ctx, cs.Client, fmt.Sprintf("%s/api/animes/%d/roles", cs.shikiBase(), resolvedMAL), map[string]string{
				"User-Agent": "DubDeskStudio/2.0",
			}, &shikiRoles)
		}()
		go func() {
			defer wg.Done()
			alTitle, alChars = FetchAniListAnimeCharacters(ctx, cs.Client, resolvedMAL)
		}()
		go func() {
			defer wg.Done()
			jikanChars = FetchJikanAnimeCharacters(ctx, cs.Client, cs.jikanBase(), resolvedMAL)
		}()
	}
	wg.Wait()

	animeTitle := mappedTitle
	if animeTitle == "" {
		animeTitle = alTitle
	}
	merged := append([]catalog.CharacterSearchResult{}, anidbChars...)
	findMatch := func(names []string) *catalog.CharacterSearchResult {
		for i := range merged {
			ex := &merged[i]
			exNames := append([]string{ex.Name}, ex.Aliases...)
			if characterNamesMatch(names, exNames) {
				return ex
			}
		}
		return nil
	}

	for _, al := range alChars {
		if ex := findMatch(al.Aliases); ex != nil {
			if ex.Gender == "" {
				ex.Gender = al.Gender
			}
			ex.Aliases = buildCharacterAliases(append(ex.Aliases, al.Aliases...)...)
			ex.Avatars = appendUniqueAvatar(ex.Avatars, ex.Avatar)
			ex.Avatars = appendUniqueAvatar(ex.Avatars, al.Avatar)
			if ex.Avatar == "" {
				ex.Avatar = al.Avatar
			}
			continue
		}
		src := "AniList"
		if resolvedAniDB > 0 {
			src = fmt.Sprintf("AniDB #%d", resolvedAniDB)
		}
		merged = append(merged, catalog.CharacterSearchResult{
			ID:         fmt.Sprintf("char-al-%d", al.ID),
			Name:       al.FullName,
			NativeName: al.NativeName,
			Role:       al.Role,
			Gender:     al.Gender,
			Aliases:    al.Aliases,
			Avatar:     al.Avatar,
			Avatars:    appendUniqueAvatar(nil, al.Avatar),
			AnimeTitle: animeTitle,
			Source:     src,
			AniDBID:    resolvedAniDB,
			MALID:      resolvedMAL,
		})
	}

	var unmatchedShiki []catalog.CharacterSearchResult
	for _, r := range shikiRoles {
		if r.Character == nil || r.Character.ID == 0 {
			continue
		}
		ruName := strings.TrimSpace(r.Character.Russian)
		enName := strings.TrimSpace(r.Character.Name)
		img := r.Character.Image.Preview
		if img == "" {
			img = r.Character.Image.Original
		}
		avatar := resolveShikimoriAssetURL(cs.shikiBase(), img)
		if ex := findMatch([]string{enName, ruName}); ex != nil {
			if ruName != "" {
				ex.Aliases = buildCharacterAliases(append([]string{ex.Name, enName, ruName}, ex.Aliases...)...)
				ex.Name = ruName
			}
			ex.Avatars = appendUniqueAvatar(ex.Avatars, ex.Avatar)
			ex.Avatars = appendUniqueAvatar(ex.Avatars, avatar)
			if ex.Avatar == "" {
				ex.Avatar = avatar
			}
			continue
		}
		role := "Supporting"
		for _, tag := range r.Roles {
			if strings.EqualFold(tag, "Main") {
				role = "Main"
				break
			}
		}
		name := ruName
		if name == "" {
			name = enName
		}
		src := "Shikimori"
		if resolvedAniDB > 0 {
			src = fmt.Sprintf("AniDB #%d", resolvedAniDB)
		}
		unmatchedShiki = append(unmatchedShiki, catalog.CharacterSearchResult{
			ID:         fmt.Sprintf("char-shiki-%d", r.Character.ID),
			Name:       name,
			Role:       role,
			Aliases:    buildCharacterAliases(enName, ruName),
			Avatar:     avatar,
			AnimeTitle: animeTitle,
			Source:     src,
			AniDBID:    resolvedAniDB,
			MALID:      resolvedMAL,
		})
	}
	sort.SliceStable(unmatchedShiki, func(i, j int) bool {
		return unmatchedShiki[i].Role == "Main" && unmatchedShiki[j].Role != "Main"
	})
	for _, ch := range unmatchedShiki {
		if len(merged) >= 120 {
			break
		}
		merged = append(merged, ch)
	}

	for _, jk := range jikanChars {
		if ex := findMatch(append([]string{jk.Name}, jk.Aliases...)); ex != nil {
			ex.Avatars = appendUniqueAvatar(ex.Avatars, ex.Avatar)
			ex.Avatars = appendUniqueAvatar(ex.Avatars, jk.Avatar)
			if ex.Avatar == "" && jk.Avatar != "" {
				ex.Avatar = jk.Avatar
			}
			ex.Aliases = buildCharacterAliases(append(ex.Aliases, jk.Aliases...)...)
			continue
		}
		if len(merged) < 120 {
			jk.AnimeTitle = animeTitle
			jk.AniDBID = resolvedAniDB
			jk.Avatars = appendUniqueAvatar(jk.Avatars, jk.Avatar)
			merged = append(merged, jk)
		}
	}

	sortCharacterResultsForDisplay(merged)
	if len(merged) > 120 {
		merged = merged[:120]
	}
	if len(merged) > 0 {
		cs.castMu.Lock()
		if cs.castCache == nil {
			cs.castCache = make(map[string]cachedAnimeCast)
		}
		cachedCopy := make([]catalog.CharacterSearchResult, len(merged))
		copy(cachedCopy, merged)
		cs.castCache[cacheKey] = cachedAnimeCast{
			chars:      cachedCopy,
			episodeMap: anidbEpisodeMap,
			warning:    warning,
			expiresAt:  time.Now().Add(5 * time.Minute),
		}
		cs.castMu.Unlock()
	}
	return merged, anidbEpisodeMap, warning
}

// filterAnimeCastByEpisode keeps only characters that AniDB marks as appearing
// in the requested episode. Returns applied=false when AniDB supplied no usable
// episode data, so callers can fall back to episode-cue based filtering.
func filterAnimeCastByEpisode(cast []catalog.CharacterSearchResult, episodeMap map[string]map[int]bool, episode int) ([]catalog.CharacterSearchResult, bool) {
	if episode <= 0 || len(episodeMap) == 0 || len(cast) == 0 {
		return cast, false
	}
	keepIDs := make(map[string]struct{})
	keepNames := make(map[string]struct{})
	for _, ch := range cast {
		cid := strings.TrimPrefix(ch.ID, "char-anidb-")
		eps, ok := episodeMap[cid]
		if !ok || !eps[episode] {
			continue
		}
		keepIDs[ch.ID] = struct{}{}
		for _, name := range append([]string{ch.Name, ch.NativeName}, ch.Aliases...) {
			normalized := strings.ToLower(strings.TrimSpace(name))
			if len([]rune(normalized)) >= 3 {
				keepNames[normalized] = struct{}{}
			}
		}
	}
	if len(keepIDs) == 0 {
		return cast, false
	}
	var out []catalog.CharacterSearchResult
	for _, ch := range cast {
		if _, ok := keepIDs[ch.ID]; ok {
			out = append(out, ch)
			continue
		}
		matched := false
		for _, name := range append([]string{ch.Name, ch.NativeName}, ch.Aliases...) {
			if _, ok := keepNames[strings.ToLower(strings.TrimSpace(name))]; ok {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, ch)
		}
	}
	if len(out) == 0 {
		return cast, false
	}
	return out, true
}

func animeCastResponse(cast []catalog.CharacterSearchResult, episodeMap map[string]map[int]bool, warning string, episode int, anidbID int64) *catalog.CharacterSearchResponse {
	filtered, applied := filterAnimeCastByEpisode(cast, episodeMap, episode)
	if !applied && len(filtered) > 30 {
		filtered = filtered[:30]
	}
	source := "anime-cast"
	if applied {
		source = "anime-cast-episode"
	} else if episode > 0 && anidbID > 0 && !strings.Contains(warning, "эпизод") {
		warning = strings.TrimSpace(warning + " AniDB не содержит данных по эпизодам — фильтр по репликам серии.")
	}
	return &catalog.CharacterSearchResponse{
		Characters: filtered,
		Source:     source,
		AniDBID:    anidbID,
		Warning:    strings.TrimSpace(warning),
	}
}

func searchShikimoriCharacters(ctx context.Context, client *http.Client, baseURL, cleanQuery string) []catalog.CharacterSearchResult {
	var rows []struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Russian string `json:"russian"`
		Image   struct {
			Preview  string `json:"preview"`
			Original string `json:"original"`
		} `json:"image"`
	}
	if err := doGetJSON(ctx, client, strings.TrimRight(baseURL, "/")+"/api/characters/search?search="+url.QueryEscape(cleanQuery), map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &rows); err != nil {
		return nil
	}
	var out []catalog.CharacterSearchResult
	for i, row := range rows {
		if i >= 12 {
			break
		}
		img := row.Image.Preview
		if img == "" {
			img = row.Image.Original
		}
		avatar := resolveShikimoriAssetURL(baseURL, img)
		name := strings.TrimSpace(row.Russian)
		if name == "" {
			name = strings.TrimSpace(row.Name)
		}
		out = append(out, catalog.CharacterSearchResult{
			ID:      fmt.Sprintf("char-shiki-%d", row.ID),
			Name:    name,
			Role:    "Supporting",
			Aliases: buildCharacterAliases(row.Name, row.Russian),
			Avatar:  avatar,
			Source:  "Shikimori",
		})
	}
	return out
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func appendUniqueAvatar(avatars []string, raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return avatars
	}
	for _, existing := range avatars {
		if existing == trimmed {
			return avatars
		}
	}
	return append(avatars, trimmed)
}

func collectAnimeTitles(a, b, c, d string, extra []string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		t := strings.TrimSpace(s)
		if t == "" {
			return
		}
		k := strings.ToLower(t)
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	add(a)
	add(b)
	add(c)
	add(d)
	for _, s := range extra {
		add(s)
	}
	return out
}

func characterExactMatches(query string, ch catalog.CharacterSearchResult) bool {
	qTrim := strings.TrimSpace(query)
	if qTrim == "" {
		return true
	}
	candidates := append([]string{ch.Name, ch.NativeName}, ch.Aliases...)
	return characterNamesMatch([]string{qTrim}, candidates)
}

func characterTokenMatches(query string, ch catalog.CharacterSearchResult) bool {
	if characterExactMatches(query, ch) {
		return true
	}
	qTokens := catalog.TokenizeTitle(query)
	if len(qTokens) == 0 {
		return false
	}
	candidates := append([]string{ch.Name, ch.NativeName}, ch.Aliases...)
	for _, cand := range candidates {
		cTokens := catalog.TokenizeTitle(cand)
		if len(cTokens) == 0 {
			continue
		}
		matchedAll := true
		for _, qt := range qTokens {
			pqt := catalog.PhoneticCharKey(qt)
			found := false
			for _, ct := range cTokens {
				if qt == ct {
					found = true
					break
				}
				if len(pqt) >= 3 && catalog.HasCyrillic(qt) != catalog.HasCyrillic(ct) {
					if pct := catalog.PhoneticCharKey(ct); len(pct) >= 3 && pqt == pct {
						found = true
						break
					}
				}
			}
			if !found {
				matchedAll = false
				break
			}
		}
		if matchedAll {
			return true
		}
	}
	return false
}

func characterMatchesTitleContext(ch catalog.CharacterSearchResult, resolvedMAL int64, mappedTitle string) bool {
	if resolvedMAL > 0 {
		if ch.MALID == resolvedMAL {
			return true
		}
		for _, id := range ch.MediaMALIDs {
			if id == resolvedMAL {
				return true
			}
		}
	}
	if mappedTitle != "" {
		titles := append([]string{ch.AnimeTitle}, ch.MediaTitles...)
		for _, t := range titles {
			if t == "" {
				continue
			}
			if catalog.ComputeTitleSimilarity(mappedTitle, t) >= 0.65 {
				return true
			}
		}
	}
	return false
}

func mergeCharacterCandidateIfMatched(combined []catalog.CharacterSearchResult, cand catalog.CharacterSearchResult, preferRu bool) []catalog.CharacterSearchResult {
	candNames := append([]string{cand.Name}, cand.Aliases...)
	for i := range combined {
		dup := &combined[i]
		exNames := append([]string{dup.Name}, dup.Aliases...)
		if characterNamesMatch(candNames, exNames) {
			if preferRu && hasCyrillic(cand.Name) && !hasCyrillic(dup.Name) {
				dup.Aliases = buildCharacterAliases(append([]string{dup.Name}, append(dup.Aliases, candNames...)...)...)
				dup.Name = cand.Name
			} else {
				dup.Aliases = buildCharacterAliases(append(dup.Aliases, candNames...)...)
			}
			dup.Avatars = appendUniqueAvatar(dup.Avatars, dup.Avatar)
			dup.Avatars = appendUniqueAvatar(dup.Avatars, cand.Avatar)
			for _, av := range cand.Avatars {
				dup.Avatars = appendUniqueAvatar(dup.Avatars, av)
			}
			if dup.Avatar == "" {
				dup.Avatar = cand.Avatar
			}
			return combined
		}
	}
	return combined
}

func mergeCharacterCandidate(combined []catalog.CharacterSearchResult, cand catalog.CharacterSearchResult, preferRu bool) []catalog.CharacterSearchResult {
	cand.Avatars = appendUniqueAvatar(cand.Avatars, cand.Avatar)
	candNames := append([]string{cand.Name}, cand.Aliases...)
	for i := range combined {
		dup := &combined[i]
		exNames := append([]string{dup.Name}, dup.Aliases...)
		matched := false
		for _, cn := range candNames {
			for _, en := range exNames {
				if catalog.NormalizeCharNameKey(cn) == catalog.NormalizeCharNameKey(en) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			if preferRu && hasCyrillic(cand.Name) && !hasCyrillic(dup.Name) {
				dup.Aliases = buildCharacterAliases(append([]string{dup.Name}, append(dup.Aliases, candNames...)...)...)
				dup.Name = cand.Name
			} else {
				dup.Aliases = buildCharacterAliases(append(dup.Aliases, candNames...)...)
			}
			if dup.Gender == "" {
				dup.Gender = cand.Gender
			}
			dup.Avatars = appendUniqueAvatar(dup.Avatars, dup.Avatar)
			dup.Avatars = appendUniqueAvatar(dup.Avatars, cand.Avatar)
			for _, av := range cand.Avatars {
				dup.Avatars = appendUniqueAvatar(dup.Avatars, av)
			}
			if dup.Avatar == "" {
				dup.Avatar = cand.Avatar
			}
			if dup.AnimeTitle == "" {
				dup.AnimeTitle = cand.AnimeTitle
			}
			if dup.Note == "" {
				dup.Note = cand.Note
			}
			if dup.AniDBID == 0 {
				dup.AniDBID = cand.AniDBID
			}
			if cand.Source == "AniDB" {
				dup.Source = "AniDB"
			}
			return combined
		}
	}
	return append(combined, cand)
}

type shikiRoleRow struct {
	Roles     []string `json:"roles"`
	Character *struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Russian string `json:"russian"`
		Image   struct {
			Preview  string `json:"preview"`
			Original string `json:"original"`
		} `json:"image"`
	} `json:"character"`
}
