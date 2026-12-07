package providers

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

type AniListCharacterMeta struct {
	ID         int64
	FullName   string
	NativeName string
	Aliases    []string
	Role       string
	Gender     string
	Avatar     string
	AnimeTitle string
}

func parseAniListGender(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "male":
		return "male"
	case "female":
		return "female"
	case "":
		return ""
	default:
		return "neutral"
	}
}

func buildCharacterAliases(vals ...string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, v := range vals {
		t := strings.TrimSpace(v)
		if len([]rune(t)) < 2 {
			continue
		}
		k := strings.ToLower(t)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	return out
}

type anilistMediaPayload struct {
	Data struct {
		Media struct {
			IDMal int64 `json:"idMal"`
			Title struct {
				English string `json:"english"`
				Romaji  string `json:"romaji"`
			} `json:"title"`
			Characters struct {
				Edges []struct {
					Role string `json:"role"`
					Node struct {
						ID   int64 `json:"id"`
						Name struct {
							Full        string   `json:"full"`
							Native      string   `json:"native"`
							Alternative []string `json:"alternative"`
						} `json:"name"`
						Gender string `json:"gender"`
						Image  struct {
							Medium string `json:"medium"`
						} `json:"image"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"characters"`
		} `json:"Media"`
	} `json:"data"`
}

func extractAniListMediaCharacters(resp *anilistMediaPayload) (int64, string, []AniListCharacterMeta) {
	if resp == nil {
		return 0, "", nil
	}
	animeTitle := resp.Data.Media.Title.English
	if animeTitle == "" {
		animeTitle = resp.Data.Media.Title.Romaji
	}
	var chars []AniListCharacterMeta
	for _, edge := range resp.Data.Media.Characters.Edges {
		full := strings.TrimSpace(edge.Node.Name.Full)
		if edge.Node.ID == 0 || full == "" {
			continue
		}
		role := "Supporting"
		if strings.EqualFold(edge.Role, "MAIN") {
			role = "Main"
		}
		all := append([]string{full, edge.Node.Name.Native}, edge.Node.Name.Alternative...)
		chars = append(chars, AniListCharacterMeta{
			ID:         edge.Node.ID,
			FullName:   full,
			NativeName: edge.Node.Name.Native,
			Aliases:    buildCharacterAliases(all...),
			Role:       role,
			Gender:     parseAniListGender(edge.Node.Gender),
			Avatar:     catalog.SanitizeHTTPSURL(edge.Node.Image.Medium),
			AnimeTitle: animeTitle,
		})
	}
	return resp.Data.Media.IDMal, animeTitle, chars
}

// FetchAniListAnimeCharacters queries AniList GraphQL API by MAL ID for cast roles, genders & aliases.
func FetchAniListAnimeCharacters(ctx context.Context, client *http.Client, malID int64) (string, []AniListCharacterMeta) {
	if malID <= 0 {
		return "", nil
	}
	const gql = `query($idMal: Int) {
      Media(idMal: $idMal, type: ANIME) {
        idMal
        title { english romaji }
        characters(sort: [ROLE, RELEVANCE], perPage: 40) {
          edges {
            role
            node {
              id
              name { full native alternative }
              gender
              image { medium }
            }
          }
        }
      }
    }`
	var resp anilistMediaPayload
	reqBody := map[string]any{
		"query":     gql,
		"variables": map[string]any{"idMal": malID},
	}
	if err := doPostJSON(ctx, client, "https://graphql.anilist.co", reqBody, nil, &resp); err != nil {
		return "", nil
	}
	_, title, chars := extractAniListMediaCharacters(&resp)
	return title, chars
}

// FetchAniListAnimeCharactersBySearch queries AniList GraphQL API by title for cast roles when MAL ID is unknown.
func FetchAniListAnimeCharactersBySearch(ctx context.Context, client *http.Client, title string) (int64, string, []AniListCharacterMeta) {
	clean := strings.TrimSpace(title)
	if len([]rune(clean)) < 2 {
		return 0, "", nil
	}
	const gql = `query($search: String) {
      Media(search: $search, type: ANIME) {
        idMal
        title { english romaji }
        characters(sort: [ROLE, RELEVANCE], perPage: 40) {
          edges {
            role
            node {
              id
              name { full native alternative }
              gender
              image { medium }
            }
          }
        }
      }
    }`
	var resp anilistMediaPayload
	reqBody := map[string]any{
		"query":     gql,
		"variables": map[string]any{"search": clean},
	}
	if err := doPostJSON(ctx, client, "https://graphql.anilist.co", reqBody, nil, &resp); err != nil {
		return 0, "", nil
	}
	return extractAniListMediaCharacters(&resp)
}

// SearchAniListCharactersByName searches AniList characters globally by name.
func SearchAniListCharactersByName(ctx context.Context, client *http.Client, query string) []catalog.CharacterSearchResult {
	const gql = `query($search: String) {
      Page(perPage: 12) {
        characters(search: $search, sort: FAVOURITES_DESC) {
          id
          name { full native alternative }
          gender
          image { medium }
          media(perPage: 5, sort: POPULARITY_DESC) {
            nodes { idMal title { romaji english } }
          }
        }
      }
    }`
	var resp struct {
		Data struct {
			Page struct {
				Characters []struct {
					ID   int64 `json:"id"`
					Name struct {
						Full        string   `json:"full"`
						Native      string   `json:"native"`
						Alternative []string `json:"alternative"`
					} `json:"name"`
					Gender string `json:"gender"`
					Image  struct {
						Medium string `json:"medium"`
					} `json:"image"`
					Media struct {
						Nodes []struct {
							IDMal int64 `json:"idMal"`
							Title struct {
								Romaji  string `json:"romaji"`
								English string `json:"english"`
							} `json:"title"`
						} `json:"nodes"`
					} `json:"media"`
				} `json:"characters"`
			} `json:"Page"`
		} `json:"data"`
	}
	if err := doPostJSON(ctx, client, "https://graphql.anilist.co", map[string]any{
		"query":     gql,
		"variables": map[string]any{"search": query},
	}, nil, &resp); err != nil {
		return nil
	}
	var out []catalog.CharacterSearchResult
	for _, node := range resp.Data.Page.Characters {
		full := strings.TrimSpace(node.Name.Full)
		if node.ID == 0 || full == "" {
			continue
		}
		var animeTitle string
		var malID int64
		var mediaMALIDs []int64
		var mediaTitles []string
		for idx, m := range node.Media.Nodes {
			if m.IDMal > 0 {
				mediaMALIDs = append(mediaMALIDs, m.IDMal)
			}
			for _, t := range []string{m.Title.English, m.Title.Romaji} {
				if trimmed := strings.TrimSpace(t); trimmed != "" {
					mediaTitles = append(mediaTitles, trimmed)
				}
			}
			if idx == 0 {
				malID = m.IDMal
				animeTitle = m.Title.English
				if animeTitle == "" {
					animeTitle = m.Title.Romaji
				}
			}
		}
		all := append([]string{full, node.Name.Native}, node.Name.Alternative...)
		out = append(out, catalog.CharacterSearchResult{
			ID:          fmt.Sprintf("char-al-%d", node.ID),
			Name:        full,
			NativeName:  node.Name.Native,
			Role:        "Supporting",
			Gender:      parseAniListGender(node.Gender),
			Aliases:     buildCharacterAliases(all...),
			Avatar:      catalog.SanitizeHTTPSURL(node.Image.Medium),
			AnimeTitle:  animeTitle,
			Source:      "AniList",
			MALID:       malID,
			MediaMALIDs: mediaMALIDs,
			MediaTitles: mediaTitles,
		})
	}
	return out
}

func flipCommaName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.Count(trimmed, ",") != 1 {
		return ""
	}
	before, after, ok := strings.Cut(trimmed, ",")
	if !ok {
		return ""
	}
	last := strings.TrimSpace(before)
	first := strings.TrimSpace(after)
	if last == "" || first == "" {
		return ""
	}
	return first + " " + last
}

func MatchAniListMeta(engName string, anilistChars []AniListCharacterMeta) *AniListCharacterMeta {
	if engName == "" || len(anilistChars) == 0 {
		return nil
	}
	flipped := flipCommaName(engName)
	targetKeys := []string{catalog.NormalizeCharNameKey(engName)}
	if flipped != "" {
		targetKeys = append(targetKeys, catalog.NormalizeCharNameKey(flipped))
	}
	targetTokens := catalog.TokenizeTitle(engName)
	if len(targetTokens) == 0 {
		return nil
	}

	var best *AniListCharacterMeta
	bestScore := 0.0
	for i := range anilistChars {
		cand := &anilistChars[i]
		allAliases := append([]string{cand.FullName}, cand.Aliases...)
		for _, alias := range allAliases {
			ak := catalog.NormalizeCharNameKey(alias)
			for _, tk := range targetKeys {
				if ak != "" && ak == tk {
					return cand
				}
			}
			aliasTokens := catalog.TokenizeTitle(alias)
			if len(aliasTokens) == 0 {
				continue
			}
			setA := make(map[string]struct{}, len(aliasTokens))
			for _, t := range aliasTokens {
				setA[t] = struct{}{}
			}
			hits := 0
			for _, t := range targetTokens {
				if _, ok := setA[t]; ok {
					hits++
				}
			}
			if hits == 0 {
				continue
			}
			if hits >= 2 || (hits == 1 && len(targetTokens) == 1 && len(aliasTokens) == 1) {
				containment := float64(hits) / float64(min(len(targetTokens), len(aliasTokens)))
				denom := float64(len(targetTokens)+len(aliasTokens)) - float64(hits)
				jaccard := 0.0
				if denom > 0 {
					jaccard = float64(hits) / denom
				}
				score := containment*0.65 + jaccard*0.35
				if score > bestScore {
					bestScore = score
					best = cand
				}
			}
		}
	}
	if bestScore >= 0.6 {
		return best
	}
	return nil
}
