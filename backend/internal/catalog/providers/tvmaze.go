package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const defaultTVmazeBaseURL = "https://api.tvmaze.com"

type tvmazeImage struct {
	Medium   string `json:"medium"`
	Original string `json:"original"`
}

type tvmazeCastEntry struct {
	Person struct {
		ID     int64       `json:"id"`
		Name   string      `json:"name"`
		Gender string      `json:"gender"`
		Image  tvmazeImage `json:"image"`
	} `json:"person"`
	Character struct {
		ID    int64       `json:"id"`
		Name  string      `json:"name"`
		Image tvmazeImage `json:"image"`
	} `json:"character"`
}

func normalizeTVmazeGender(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "male":
		return "male"
	case "female":
		return "female"
	default:
		return ""
	}
}

func tvmazeEntryToCatalogChar(entry tvmazeCastEntry, role string) (catalog.CatalogCharacter, bool) {
	name := strings.TrimSpace(entry.Character.Name)
	if name == "" {
		return catalog.CatalogCharacter{}, false
	}
	avatar := catalog.SanitizeHTTPSURL(entry.Character.Image.Medium)
	if avatar == "" {
		avatar = catalog.SanitizeHTTPSURL(entry.Person.Image.Medium)
	}
	id := fmt.Sprintf("tvmaze-char-%d", entry.Character.ID)
	if entry.Character.ID == 0 {
		id = fmt.Sprintf("tvmaze-person-%d", entry.Person.ID)
	}
	return catalog.CatalogCharacter{
		ID:      id,
		Name:    name,
		Role:    role,
		Gender:  normalizeTVmazeGender(entry.Person.Gender),
		Aliases: buildCharacterAliases(name, entry.Person.Name),
		Avatar:  avatar,
	}, true
}

// FetchTVmazeShowCast resolves main series cast characters by IMDb ID using TVmaze API.
func FetchTVmazeShowCast(ctx context.Context, client *http.Client, imdbID string) ([]catalog.CatalogCharacter, error) {
	return FetchTVmazeShowCastWithBase(ctx, client, defaultTVmazeBaseURL, imdbID)
}

func FetchTVmazeShowCastWithBase(ctx context.Context, client *http.Client, baseURL, imdbID string) ([]catalog.CatalogCharacter, error) {
	showID, showName, _, err := lookupTVmazeShow(ctx, client, baseURL, imdbID)
	if err != nil {
		return nil, err
	}
	_ = showName

	var showResp struct {
		Embedded struct {
			Cast []tvmazeCastEntry `json:"cast"`
		} `json:"_embedded"`
	}
	endpoint := fmt.Sprintf("%s/shows/%d?embed=cast", strings.TrimRight(baseURL, "/"), showID)
	if err := doGetJSON(ctx, client, endpoint, nil, &showResp); err != nil {
		return nil, err
	}

	out := make([]catalog.CatalogCharacter, 0, len(showResp.Embedded.Cast))
	seen := make(map[string]struct{}, len(showResp.Embedded.Cast))
	for _, entry := range showResp.Embedded.Cast {
		ch, ok := tvmazeEntryToCatalogChar(entry, "Main")
		if !ok {
			continue
		}
		key := catalog.NormalizeCharNameKey(ch.Name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ch)
		if len(out) >= 24 {
			break
		}
	}
	return out, nil
}

// FetchTVmazeEpisodeCast resolves both regular cast and per-episode guest cast for a TV series episode.
func FetchTVmazeEpisodeCast(ctx context.Context, client *http.Client, imdbID string, season, episode int) ([]catalog.CharacterSearchResult, error) {
	return FetchTVmazeEpisodeCastWithBase(ctx, client, defaultTVmazeBaseURL, imdbID, season, episode)
}

func FetchTVmazeEpisodeCastWithBase(ctx context.Context, client *http.Client, baseURL, imdbID string, season, episode int) ([]catalog.CharacterSearchResult, error) {
	base := strings.TrimRight(baseURL, "/")
	showID, showName, _, err := lookupTVmazeShow(ctx, client, base, imdbID)
	if err != nil {
		return nil, err
	}

	mainChars, _ := FetchTVmazeShowCastWithBase(ctx, client, base, imdbID)
	out := make([]catalog.CharacterSearchResult, 0, len(mainChars)+8)
	seen := make(map[string]struct{}, len(mainChars)+8)
	for _, ch := range mainChars {
		key := catalog.NormalizeCharNameKey(ch.Name)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, catalog.CharacterSearchResult{
			ID:         ch.ID,
			Name:       ch.Name,
			Role:       ch.Role,
			Gender:     ch.Gender,
			Avatar:     ch.Avatar,
			Source:     "TVmaze",
			AnimeTitle: showName,
			Aliases:    ch.Aliases,
		})
	}

	if season > 0 && episode > 0 {
		var epInfo struct {
			ID int64 `json:"id"`
		}
		epURL := fmt.Sprintf("%s/shows/%d/episodebynumber?season=%d&number=%d", base, showID, season, episode)
		if err := doGetJSON(ctx, client, epURL, nil, &epInfo); err == nil && epInfo.ID > 0 {
			var guests []tvmazeCastEntry
			guestURL := fmt.Sprintf("%s/episodes/%d/guestcast", base, epInfo.ID)
			if gerr := doGetJSON(ctx, client, guestURL, nil, &guests); gerr == nil {
				epNote := fmt.Sprintf("Эпизод S%02dE%02d", season, episode)
				for _, g := range guests {
					ch, ok := tvmazeEntryToCatalogChar(g, "Supporting")
					if !ok {
						continue
					}
					key := catalog.NormalizeCharNameKey(ch.Name)
					if _, dup := seen[key]; dup {
						continue
					}
					seen[key] = struct{}{}
					out = append(out, catalog.CharacterSearchResult{
						ID:         ch.ID,
						Name:       ch.Name,
						Role:       "Supporting",
						Gender:     ch.Gender,
						Avatar:     ch.Avatar,
						Source:     "TVmaze",
						AnimeTitle: showName,
						Note:       epNote,
						Aliases:    ch.Aliases,
					})
					if len(out) >= 28 {
						break
					}
				}
			}
		}
	}
	return out, nil
}

func lookupTVmazeShow(ctx context.Context, client *http.Client, baseURL, imdbID string) (int64, string, int, error) {
	cleanID := strings.TrimSpace(imdbID)
	if !reValidIMDbID.MatchString(cleanID) {
		return 0, "", 0, fmt.Errorf("invalid IMDb ID %q", imdbID)
	}
	var show struct {
		ID             int64  `json:"id"`
		Name           string `json:"name"`
		AverageRuntime int    `json:"averageRuntime"`
		Runtime        int    `json:"runtime"`
	}
	endpoint := fmt.Sprintf("%s/lookup/shows?imdb=%s", strings.TrimRight(baseURL, "/"), url.QueryEscape(cleanID))
	if err := doGetJSON(ctx, client, endpoint, nil, &show); err != nil {
		return 0, "", 0, err
	}
	if show.ID <= 0 {
		return 0, "", 0, fmt.Errorf("tvmaze show not found for %s", cleanID)
	}
	rt := show.AverageRuntime
	if rt <= 0 {
		rt = show.Runtime
	}
	return show.ID, show.Name, rt, nil
}
