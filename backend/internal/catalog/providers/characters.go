package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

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
	MetaCache        *MetadataCache

	castMu       sync.Mutex
	castCache    map[string]cachedAnimeCast
	castInFlight map[string]*animeCastCall
}

type animeCastCall struct {
	done       chan struct{}
	chars      []catalog.CharacterSearchResult
	episodeMap map[string]map[int]bool
	warning    string
}

// SetMetadataCache attaches a shared metadata cache for Ani.zip, AniList, and Shikimori lookups.
func (cs *CharacterSearchService) SetMetadataCache(mc *MetadataCache) {
	cs.MetaCache = mc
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

func applyAniZipMapping(mp *AniZipMapping, resolvedMAL, resolvedAniDB *int64, mappedTitle *string) {
	if mp == nil {
		return
	}
	if *resolvedMAL == 0 && mp.MALID > 0 {
		*resolvedMAL = mp.MALID
	}
	if *resolvedAniDB == 0 && mp.AniDBID > 0 {
		*resolvedAniDB = mp.AniDBID
	}
	if mp.TitleRu != "" {
		*mappedTitle = mp.TitleRu
	} else if *mappedTitle == "" {
		*mappedTitle = mp.TitleEn
	}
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
		applyAniZipMapping(cs.MetaCache.ResolveAniZipMapping(ctx, cs.Client, 0, resolvedAniDB), &resolvedMAL, &resolvedAniDB, &mappedTitle)
	} else if resolvedMAL > 0 && resolvedAniDB == 0 {
		applyAniZipMapping(cs.MetaCache.ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0), &resolvedMAL, &resolvedAniDB, &mappedTitle)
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

		if malID := cs.MetaCache.SearchShikimoriAnimeMALID(ctx, cs.Client, cs.shikiBase(), mappedTitle, mappedTitle); malID > 0 {
			resolvedMAL = malID
			if mp := cs.MetaCache.ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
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
				if mp := cs.MetaCache.ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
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
		if malID := cs.MetaCache.SearchShikimoriAnimeMALID(ctx, cs.Client, cs.shikiBase(), mappedTitle, mappedTitle); malID > 0 {
			resolvedMAL = malID
			if mp := cs.MetaCache.ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
				resolvedAniDB = mp.AniDBID
			}
		} else if alMAL, alTitle, _ := FetchAniListAnimeCharactersBySearch(ctx, cs.Client, mappedTitle); alMAL > 0 {
			resolvedMAL = alMAL
			resolvedALTitle = alTitle
			if mp := cs.MetaCache.ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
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

		if len(combined) > 0 && !q.SkipFanArt {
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
