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
	"unicode"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var reLatinAliasCheck = regexp.MustCompile(`(?i)^[a-z0-9 .,'’-]{2,}$`)

// CharacterSearchService combines AniDB XML, Ani.zip mappings, AniList GraphQL, and Shikimori character search.
type CharacterSearchService struct {
	Client           *http.Client
	ShikimoriBaseURL string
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
		cast, warning := cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
		return &catalog.CharacterSearchResponse{
			Characters: cast,
			Source:     "anime-cast",
			AniDBID:    resolvedAniDB,
			Warning:    warning,
		}, nil
	}

	if cleanQuery == "" && reValidIMDbID.MatchString(q.IMDbID) {
		cast := cs.fetchIMDbCast(ctx, q.IMDbID, q.Season, q.Episode, q.Type, mappedTitle)
		return &catalog.CharacterSearchResponse{
			Characters: cast,
			Source:     "imdb-cast",
		}, nil
	}

	if cleanQuery == "" && mappedTitle != "" {
		if q.Type == "series" || q.Type == "movie" {
			if imdbID := ResolveIMDbIDByTitle(ctx, cs.Client, "", mappedTitle, q.Type); imdbID != "" {
				cast := cs.fetchIMDbCast(ctx, imdbID, q.Season, q.Episode, q.Type, mappedTitle)
				return &catalog.CharacterSearchResponse{
					Characters: cast,
					Source:     "imdb-cast",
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
			cast, warning := cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
			return &catalog.CharacterSearchResponse{
				Characters: cast,
				Source:     "anime-cast",
				AniDBID:    resolvedAniDB,
				Warning:    warning,
			}, nil
		}
		if alMAL, alTitle, alChars := FetchAniListAnimeCharactersBySearch(ctx, cs.Client, mappedTitle); alMAL > 0 || len(alChars) > 0 {
			if alMAL > 0 {
				resolvedMAL = alMAL
				if mp := ResolveAniZipMapping(ctx, cs.Client, resolvedMAL, 0); mp != nil && mp.AniDBID > 0 {
					resolvedAniDB = mp.AniDBID
				}
				cast, warning := cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
				return &catalog.CharacterSearchResponse{
					Characters: cast,
					Source:     "anime-cast",
					AniDBID:    resolvedAniDB,
					Warning:    warning,
				}, nil
			}
			if mappedTitle == "" {
				mappedTitle = alTitle
			}
			cast := make([]catalog.CharacterSearchResult, 0, min(30, len(alChars)))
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
				if len(cast) >= 30 {
					break
				}
			}
			return &catalog.CharacterSearchResponse{
				Characters: cast,
				Source:     "anime-cast",
			}, nil
		}
	}

	if len([]rune(cleanQuery)) < 2 {
		return &catalog.CharacterSearchResponse{
			Characters: []catalog.CharacterSearchResult{},
			Source:     "empty",
			AniDBID:    resolvedAniDB,
		}, nil
	}

	var shikiChars, anilistChars, animeCast []catalog.CharacterSearchResult
	var warning string
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		shikiChars = searchShikimoriCharacters(ctx, cs.Client, cs.shikiBase(), cleanQuery)
	}()
	go func() {
		defer wg.Done()
		anilistChars = SearchAniListCharactersByName(ctx, cs.Client, cleanQuery)
	}()
	if resolvedAniDB > 0 || resolvedMAL > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			animeCast, warning = cs.fetchAnimeCast(ctx, resolvedAniDB, resolvedMAL, mappedTitle)
		}()
	}
	wg.Wait()

	if len(anilistChars) == 0 && len(shikiChars) > 0 {
		for _, a := range shikiChars[0].Aliases {
			if reLatinAliasCheck.MatchString(a) {
				anilistChars = SearchAniListCharactersByName(ctx, cs.Client, a)
				break
			}
		}
	}

	var combined []catalog.CharacterSearchResult
	qLower := strings.ToLower(cleanQuery)
	for _, ch := range animeCast {
		hay := strings.ToLower(strings.Join(append([]string{ch.Name}, ch.Aliases...), " "))
		if strings.Contains(hay, qLower) || catalog.ComputeTitleSimilarity(cleanQuery, hay) >= 0.4 {
			combined = append(combined, ch)
		}
	}

	for _, c := range anilistChars {
		combined = mergeCharacterCandidate(combined, c, false)
	}
	for _, c := range shikiChars {
		combined = mergeCharacterCandidate(combined, c, true)
	}
	if len(combined) > 24 {
		combined = combined[:24]
	}

	return &catalog.CharacterSearchResponse{
		Characters: combined,
		Source:     "search",
		AniDBID:    resolvedAniDB,
		Warning:    warning,
	}, nil
}

func (cs *CharacterSearchService) fetchIMDbCast(ctx context.Context, imdbID string, season, episode int, mediaType, mappedTitle string) []catalog.CharacterSearchResult {
	var cast []catalog.CharacterSearchResult
	if mediaType == "series" || (mediaType != "movie" && episode > 0) {
		cast, _ = FetchTVmazeEpisodeCast(ctx, cs.Client, imdbID, max(1, season), max(1, episode))
	}
	if len(cast) == 0 {
		if wdChars, err := FetchWikidataCastByIMDb(ctx, cs.Client, imdbID); err == nil && len(wdChars) > 0 {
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
	}
	return cast
}

func (cs *CharacterSearchService) fetchAnimeCast(
	ctx context.Context,
	resolvedAniDB, resolvedMAL int64,
	mappedTitle string,
) ([]catalog.CharacterSearchResult, string) {
	var anidbChars []catalog.CharacterSearchResult
	var warning string
	var shikiRoles []shikiRoleRow
	var alTitle string
	var alChars []AniListCharacterMeta

	var wg sync.WaitGroup
	if resolvedAniDB > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			chars, w := FetchAniDBAnimeCharacters(ctx, cs.Client, resolvedAniDB)
			anidbChars = chars
			warning = w
		}()
	}
	if resolvedMAL > 0 {
		wg.Add(2)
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
		if len(merged) >= 30 {
			break
		}
		merged = append(merged, ch)
	}

	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].Role == "Main" && merged[j].Role != "Main"
	})
	if len(merged) > 30 {
		merged = merged[:30]
	}
	return merged, warning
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

func mergeCharacterCandidate(combined []catalog.CharacterSearchResult, cand catalog.CharacterSearchResult, preferRu bool) []catalog.CharacterSearchResult {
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
