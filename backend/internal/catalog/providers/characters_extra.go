package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const (
	defaultJikanBaseURL  = "https://api.jikan.moe/v4"
	defaultKitsuBaseURL  = "https://kitsu.io/api/edge"
	defaultWikiRuBaseURL = "https://ru.wikipedia.org/w/api.php"
	defaultWikiEnBaseURL = "https://en.wikipedia.org/w/api.php"
)

// SearchJikanCharacters searches MyAnimeList characters via Jikan v4 by name.
func SearchJikanCharacters(ctx context.Context, client *http.Client, baseURL, cleanQuery string) []catalog.CharacterSearchResult {
	if client == nil || strings.TrimSpace(cleanQuery) == "" {
		return nil
	}
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = defaultJikanBaseURL
	}
	var resp struct {
		Data []struct {
			MalID     int64    `json:"mal_id"`
			Name      string   `json:"name"`
			NameKanji string   `json:"name_kanji"`
			Nicknames []string `json:"nicknames"`
			Images    struct {
				JPG struct {
					ImageURL string `json:"image_url"`
				} `json:"jpg"`
				WebP struct {
					ImageURL string `json:"image_url"`
				} `json:"webp"`
			} `json:"images"`
		} `json:"data"`
	}
	endpoint := fmt.Sprintf("%s/characters?q=%s&limit=12", base, url.QueryEscape(cleanQuery))
	if err := doGetJSON(ctx, client, endpoint, nil, &resp); err != nil {
		return nil
	}
	out := make([]catalog.CharacterSearchResult, 0, len(resp.Data))
	for _, row := range resp.Data {
		name, aliases := NormalizeJikanCharName(row.Name)
		if name == "" {
			continue
		}
		avatar := catalog.SanitizeHTTPSURL(row.Images.JPG.ImageURL)
		if avatar == "" {
			avatar = catalog.SanitizeHTTPSURL(row.Images.WebP.ImageURL)
		}
		allAliases := append(append([]string(nil), aliases...), row.Nicknames...)
		if row.NameKanji != "" {
			allAliases = append(allAliases, row.NameKanji)
		}
		out = append(out, catalog.CharacterSearchResult{
			ID:         fmt.Sprintf("char-mal-%d", row.MalID),
			Name:       name,
			NativeName: strings.TrimSpace(row.NameKanji),
			Role:       "Supporting",
			Aliases:    buildCharacterAliases(allAliases...),
			Avatar:     avatar,
			Source:     "MyAnimeList",
			MALID:      row.MalID,
		})
	}
	return out
}

// FetchJikanCharacterPictures fetches official character gallery images from Jikan (/characters/{id}/pictures).
func FetchJikanCharacterPictures(ctx context.Context, client *http.Client, baseURL string, charMalID int64) []string {
	if client == nil || charMalID <= 0 {
		return nil
	}
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = defaultJikanBaseURL
	}
	var resp struct {
		Data []struct {
			JPG struct {
				ImageURL string `json:"image_url"`
			} `json:"jpg"`
		} `json:"data"`
	}
	endpoint := fmt.Sprintf("%s/characters/%d/pictures", base, charMalID)
	if err := doGetJSON(ctx, client, endpoint, nil, &resp); err != nil {
		return nil
	}
	out := make([]string, 0, len(resp.Data))
	seen := make(map[string]struct{}, len(resp.Data))
	for _, row := range resp.Data {
		u := catalog.SanitizeHTTPSURL(row.JPG.ImageURL)
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

// FetchJikanAnimeCharacters fetches character portraits and roles for a MAL anime ID.
func FetchJikanAnimeCharacters(ctx context.Context, client *http.Client, baseURL string, malID int64) []catalog.CharacterSearchResult {
	if client == nil || malID <= 0 {
		return nil
	}
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = defaultJikanBaseURL
	}
	var resp struct {
		Data []struct {
			Role      string `json:"role"`
			Character struct {
				MalID  int64  `json:"mal_id"`
				Name   string `json:"name"`
				Images struct {
					JPG struct {
						ImageURL string `json:"image_url"`
					} `json:"jpg"`
					WebP struct {
						ImageURL string `json:"image_url"`
					} `json:"webp"`
				} `json:"images"`
			} `json:"character"`
		} `json:"data"`
	}
	endpoint := fmt.Sprintf("%s/anime/%d/characters", base, malID)
	if err := doGetJSON(ctx, client, endpoint, nil, &resp); err != nil {
		return nil
	}
	out := make([]catalog.CharacterSearchResult, 0, len(resp.Data))
	for _, row := range resp.Data {
		name, aliases := NormalizeJikanCharName(row.Character.Name)
		if name == "" {
			continue
		}
		avatar := catalog.SanitizeHTTPSURL(row.Character.Images.JPG.ImageURL)
		if avatar == "" {
			avatar = catalog.SanitizeHTTPSURL(row.Character.Images.WebP.ImageURL)
		}
		role := "Supporting"
		if strings.EqualFold(row.Role, "Main") {
			role = "Main"
		}
		out = append(out, catalog.CharacterSearchResult{
			ID:      fmt.Sprintf("char-mal-%d", row.Character.MalID),
			Name:    name,
			Role:    role,
			Aliases: aliases,
			Avatar:  avatar,
			Source:  "MyAnimeList",
			MALID:   malID,
		})
		if len(out) >= 40 {
			break
		}
	}
	return out
}

// SearchKitsuCharacters searches Kitsu's anime character catalog by name.
func SearchKitsuCharacters(ctx context.Context, client *http.Client, baseURL, cleanQuery string) []catalog.CharacterSearchResult {
	if client == nil || strings.TrimSpace(cleanQuery) == "" {
		return nil
	}
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		base = defaultKitsuBaseURL
	}
	var resp struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				CanonicalName string            `json:"canonicalName"`
				Names         map[string]string `json:"names"`
				OtherNames    []string          `json:"otherNames"`
				Image         struct {
					Original string `json:"original"`
					Large    string `json:"large"`
					Medium   string `json:"medium"`
					Small    string `json:"small"`
				} `json:"image"`
			} `json:"attributes"`
		} `json:"data"`
	}
	endpoint := fmt.Sprintf("%s/characters?filter[name]=%s&page[limit]=12", base, url.QueryEscape(cleanQuery))
	headers := map[string]string{
		"Accept":     "application/vnd.api+json",
		"User-Agent": "DubDeskStudio/2.0",
	}
	if err := doGetJSON(ctx, client, endpoint, headers, &resp); err != nil {
		return nil
	}
	out := make([]catalog.CharacterSearchResult, 0, len(resp.Data))
	for _, row := range resp.Data {
		name := strings.TrimSpace(row.Attributes.CanonicalName)
		if name == "" {
			name = strings.TrimSpace(row.Attributes.Names["en"])
		}
		if name == "" {
			continue
		}
		avatar := catalog.SanitizeHTTPSURL(row.Attributes.Image.Medium)
		if avatar == "" {
			avatar = catalog.SanitizeHTTPSURL(row.Attributes.Image.Original)
		}
		if avatar == "" {
			avatar = catalog.SanitizeHTTPSURL(row.Attributes.Image.Small)
		}
		var aliases []string
		for _, v := range row.Attributes.Names {
			aliases = append(aliases, v)
		}
		aliases = append(aliases, row.Attributes.OtherNames...)
		out = append(out, catalog.CharacterSearchResult{
			ID:         "char-kitsu-" + row.ID,
			Name:       name,
			NativeName: strings.TrimSpace(row.Attributes.Names["ja_jp"]),
			Role:       "Supporting",
			Aliases:    buildCharacterAliases(aliases...),
			Avatar:     avatar,
			Source:     "Kitsu",
		})
	}
	return out
}

// SearchWikipediaCharacters searches Wikipedia (RU for Cyrillic queries, EN otherwise)
// for characters/people with thumbnail portraits. Entries without images are skipped.
func SearchWikipediaCharacters(ctx context.Context, client *http.Client, ruBaseURL, enBaseURL, cleanQuery string) []catalog.CharacterSearchResult {
	if client == nil || strings.TrimSpace(cleanQuery) == "" {
		return nil
	}
	endpoint := strings.TrimSpace(enBaseURL)
	if endpoint == "" {
		endpoint = defaultWikiEnBaseURL
	}
	if hasCyrillic(cleanQuery) {
		if ru := strings.TrimSpace(ruBaseURL); ru != "" {
			endpoint = ru
		} else {
			endpoint = defaultWikiRuBaseURL
		}
	}

	var resp struct {
		Query struct {
			Pages map[string]struct {
				PageID    int64  `json:"pageid"`
				Title     string `json:"title"`
				Index     int    `json:"index"`
				Thumbnail struct {
					Source string `json:"source"`
				} `json:"thumbnail"`
				Terms struct {
					Description []string `json:"description"`
				} `json:"terms"`
			} `json:"pages"`
		} `json:"query"`
	}
	reqURL := fmt.Sprintf(
		"%s?action=query&generator=search&gsrsearch=%s&gsrlimit=8&prop=pageimages|pageterms&piprop=thumbnail&pithumbsize=320&format=json",
		strings.TrimRight(endpoint, "/"),
		url.QueryEscape(cleanQuery),
	)
	if err := doGetJSON(ctx, client, reqURL, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &resp); err != nil {
		return nil
	}
	type wikiPage struct {
		id     int64
		index  int
		title  string
		avatar string
		note   string
	}
	pages := make([]wikiPage, 0, len(resp.Query.Pages))
	for _, p := range resp.Query.Pages {
		avatar := catalog.SanitizeHTTPSURL(p.Thumbnail.Source)
		if avatar == "" {
			continue
		}
		title := strings.TrimSpace(p.Title)
		if title == "" {
			continue
		}
		var note string
		if len(p.Terms.Description) > 0 {
			note = strings.TrimSpace(p.Terms.Description[0])
		}
		if strings.Contains(strings.ToLower(note), "disambiguation") || strings.Contains(strings.ToLower(note), "значения") {
			continue
		}
		pages = append(pages, wikiPage{
			id:     p.PageID,
			index:  p.Index,
			title:  title,
			avatar: avatar,
			note:   note,
		})
	}
	sort.SliceStable(pages, func(i, j int) bool {
		return pages[i].index < pages[j].index
	})
	out := make([]catalog.CharacterSearchResult, 0, len(pages))
	for _, p := range pages {
		out = append(out, catalog.CharacterSearchResult{
			ID:      fmt.Sprintf("char-wiki-%d", p.id),
			Name:    p.title,
			Role:    "Supporting",
			Aliases: buildCharacterAliases(p.title),
			Avatar:  p.avatar,
			Note:    p.note,
			Source:  "Wikipedia",
		})
	}
	return out
}
