package providers

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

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
		existingNames := make([][]string, len(cast))
		for i := range cast {
			existingNames[i] = append([]string{cast[i].Name}, cast[i].Aliases...)
		}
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
				if characterNamesMatch(candNames, existingNames[i]) {
					if ex.Avatar == "" && wdRes.Avatar != "" {
						ex.Avatar = wdRes.Avatar
					}
					ex.Avatars = appendUniqueAvatar(ex.Avatars, ex.Avatar)
					ex.Avatars = appendUniqueAvatar(ex.Avatars, wdRes.Avatar)
					if ex.Gender == "" && wdRes.Gender != "" {
						ex.Gender = wdRes.Gender
					}
					ex.Aliases = buildCharacterAliases(append(ex.Aliases, candNames...)...)
					existingNames[i] = append([]string{ex.Name}, ex.Aliases...)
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
	if cs.castInFlight == nil {
		cs.castInFlight = make(map[string]*animeCastCall)
	}
	if inflight, ok := cs.castInFlight[cacheKey]; ok {
		cs.castMu.Unlock()
		select {
		case <-inflight.done:
			out := make([]catalog.CharacterSearchResult, len(inflight.chars))
			copy(out, inflight.chars)
			return out, inflight.episodeMap, inflight.warning
		case <-ctx.Done():
			return nil, nil, ""
		}
	}
	call := &animeCastCall{done: make(chan struct{})}
	cs.castInFlight[cacheKey] = call
	cs.castMu.Unlock()

	var anidbChars []catalog.CharacterSearchResult
	var anidbEpisodeMap map[string]map[int]bool
	var warning string
	var shikiRoles []catalog.CatalogCharacter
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
			shikiRoles = cs.MetaCache.FetchShikimoriAnimeRoles(ctx, cs.Client, cs.shikiBase(), resolvedMAL)
		}()
		go func() {
			defer wg.Done()
			alTitle, alChars = cs.MetaCache.FetchAniListAnimeCharacters(ctx, cs.Client, resolvedMAL)
		}()
		go func() {
			defer wg.Done()
			jkCtx, jkCancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			defer jkCancel()
			jikanChars = FetchJikanAnimeCharacters(jkCtx, cs.Client, cs.jikanBase(), resolvedMAL)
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
		if ex := findMatch([]string{al.FullName, al.NativeName}); ex != nil {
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
		var enName, ruName string
		for _, al := range r.Aliases {
			if hasCyrillic(al) {
				if ruName == "" {
					ruName = al
				}
			} else if enName == "" {
				enName = al
			}
		}
		if ruName == "" && hasCyrillic(r.Name) {
			ruName = r.Name
		}
		if enName == "" && !hasCyrillic(r.Name) {
			enName = r.Name
		}
		avatar := r.Avatar
		if ex := findMatch([]string{enName, ruName, r.Name}); ex != nil {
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
		role := r.Role
		if role == "" {
			role = "Supporting"
		}
		name := ruName
		if name == "" {
			name = r.Name
		}
		src := "Shikimori"
		if resolvedAniDB > 0 {
			src = fmt.Sprintf("AniDB #%d", resolvedAniDB)
		}
		idStr := r.ID
		if strings.HasPrefix(idStr, "shiki-char-") {
			idStr = "char-shiki-" + strings.TrimPrefix(idStr, "shiki-char-")
		}
		unmatchedShiki = append(unmatchedShiki, catalog.CharacterSearchResult{
			ID:         idStr,
			Name:       name,
			Role:       role,
			Aliases:    r.Aliases,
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
	cs.castMu.Lock()
	if len(merged) > 0 {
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
	}
	call.chars = make([]catalog.CharacterSearchResult, len(merged))
	copy(call.chars, merged)
	call.episodeMap = anidbEpisodeMap
	call.warning = warning
	delete(cs.castInFlight, cacheKey)
	close(call.done)
	cs.castMu.Unlock()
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
	if !applied && len(filtered) > 80 {
		filtered = filtered[:80]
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
