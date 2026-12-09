package providers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

const defaultWikidataSPARQLEndpoint = "https://query.wikidata.org/sparql"

var reWikidataQID = regexp.MustCompile(`^Q\d+$`)

// FetchWikidataCastByIMDb queries Wikidata SPARQL for named cast characters (with RU/EN labels and genders) by IMDb ID.
func FetchWikidataCastByIMDb(ctx context.Context, client *http.Client, imdbID string) ([]catalog.CatalogCharacter, error) {
	return FetchWikidataCastByIMDbWithEndpoint(ctx, client, defaultWikidataSPARQLEndpoint, imdbID)
}

func FetchWikidataCastByIMDbWithEndpoint(ctx context.Context, client *http.Client, sparqlEndpoint, imdbID string) ([]catalog.CatalogCharacter, error) {
	cleanID := strings.TrimSpace(imdbID)
	if !reValidIMDbID.MatchString(cleanID) {
		return nil, fmt.Errorf("invalid IMDb ID %q", imdbID)
	}

	sparql := fmt.Sprintf(`SELECT ?char ?charLabel ?charEnLabel ?charGender ?actorGender ?actorLabel ?charImage ?actorImage WHERE {
  ?work wdt:P345 "%s" .
  ?work p:P161 ?stmt .
  ?stmt ps:P161 ?actor .
  ?stmt pq:P453 ?char .
  OPTIONAL { ?char wdt:P21 ?charGender . }
  OPTIONAL { ?actor wdt:P21 ?actorGender . }
  OPTIONAL { ?char wdt:P18 ?charImage . }
  OPTIONAL { ?actor wdt:P18 ?actorImage . }
  OPTIONAL { ?char rdfs:label ?charEnLabel . FILTER(LANG(?charEnLabel) = "en") }
  SERVICE wikibase:label { bd:serviceParam wikibase:language "ru,en". }
} LIMIT 40`, cleanID)

	qctx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()

	reqURL := strings.TrimRight(sparqlEndpoint, "/") + "?format=json&query=" + url.QueryEscape(sparql)
	var resp struct {
		Results struct {
			Bindings []struct {
				Char struct {
					Value string `json:"value"`
				} `json:"char"`
				CharLabel struct {
					Value string `json:"value"`
				} `json:"charLabel"`
				CharEnLabel struct {
					Value string `json:"value"`
				} `json:"charEnLabel"`
				CharGender struct {
					Value string `json:"value"`
				} `json:"charGender"`
				ActorGender struct {
					Value string `json:"value"`
				} `json:"actorGender"`
				ActorLabel struct {
					Value string `json:"value"`
				} `json:"actorLabel"`
				CharImage struct {
					Value string `json:"value"`
				} `json:"charImage"`
				ActorImage struct {
					Value string `json:"value"`
				} `json:"actorImage"`
			} `json:"bindings"`
		} `json:"results"`
	}
	headers := map[string]string{
		"Accept":     "application/sparql-results+json",
		"User-Agent": "DubDeskStudio/2.0",
	}
	if err := doGetJSON(qctx, client, reqURL, headers, &resp); err != nil {
		return nil, err
	}

	out := make([]catalog.CatalogCharacter, 0, len(resp.Results.Bindings))
	byIRI := make(map[string]int)
	seenNames := make(map[string]struct{})

	for _, b := range resp.Results.Bindings {
		name := strings.TrimSpace(b.CharLabel.Value)
		if name == "" || reWikidataQID.MatchString(name) {
			name = strings.TrimSpace(b.CharEnLabel.Value)
		}
		if name == "" || reWikidataQID.MatchString(name) {
			continue
		}

		gender := parseWikidataGenderIRI(b.CharGender.Value)
		if gender == "" {
			gender = parseWikidataGenderIRI(b.ActorGender.Value)
		}
		avatar := normalizeWikimediaImageURL(b.CharImage.Value)
		if avatar == "" {
			avatar = normalizeWikimediaImageURL(b.ActorImage.Value)
		}

		iri := strings.TrimSpace(b.Char.Value)
		if idx, exists := byIRI[iri]; exists && iri != "" {
			if out[idx].Gender == "" && gender != "" {
				out[idx].Gender = gender
			}
			if out[idx].Avatar == "" && avatar != "" {
				out[idx].Avatar = avatar
			}
			out[idx].Aliases = buildCharacterAliases(append(out[idx].Aliases, b.CharEnLabel.Value, b.ActorLabel.Value)...)
			continue
		}

		nameKey := catalog.NormalizeCharNameKey(name)
		if _, dup := seenNames[nameKey]; dup {
			continue
		}
		seenNames[nameKey] = struct{}{}

		id := "wd-char-" + nameKey
		if iri != "" {
			if pos := strings.LastIndexByte(iri, '/'); pos != -1 && pos+1 < len(iri) {
				id = "wd-" + iri[pos+1:]
			}
			byIRI[iri] = len(out)
		}

		role := "Supporting"
		if len(out) < 6 {
			role = "Main"
		}
		out = append(out, catalog.CatalogCharacter{
			ID:      id,
			Name:    name,
			Role:    role,
			Gender:  gender,
			Avatar:  avatar,
			Aliases: buildCharacterAliases(name, b.CharEnLabel.Value, b.ActorLabel.Value),
		})
		if len(out) >= 24 {
			break
		}
	}
	return out, nil
}

func normalizeWikimediaImageURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://commons.wikimedia.org/") {
		trimmed = "https://" + strings.TrimPrefix(trimmed, "http://")
	}
	if strings.HasPrefix(trimmed, "https://commons.wikimedia.org/wiki/Special:FilePath/") && !strings.Contains(trimmed, "?") {
		trimmed += "?width=320"
	}
	return catalog.SanitizeHTTPSURL(trimmed)
}

func parseWikidataGenderIRI(iri string) string {
	switch {
	case strings.HasSuffix(iri, "/Q6581097"):
		return "male"
	case strings.HasSuffix(iri, "/Q6581072"):
		return "female"
	default:
		return ""
	}
}
