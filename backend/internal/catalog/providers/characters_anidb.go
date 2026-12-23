package providers

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var (
	reAniDBAnimeURL   = regexp.MustCompile(`(?i)^https?://(?:www\.)?anidb\.net/(?:anime/|a)(\d{1,8})(?:[/?#].*)?$`)
	reAniDBAidToken   = regexp.MustCompile(`(?i)^(?:anidb|aid)\s*[:#]\s*(\d{1,8})$`)
	reAniDBCharURL    = regexp.MustCompile(`(?i)^https?://(?:www\.)?anidb\.net/(?:character/|ch)(\d{1,8})(?:[/?#].*)?$`)
	reAniDBCidToken   = regexp.MustCompile(`(?i)^cid\s*[:#]\s*(\d{1,8})$`)
	reAniDBClientSafe = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)
	reAniDBVerSafe    = regexp.MustCompile(`^\d{1,4}$`)
	reAniDBPicSafe    = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	reCharsBlock      = regexp.MustCompile(`(?is)<characters>(.*?)</characters>`)
	reMainTitleXML    = regexp.MustCompile(`(?is)<title[^>]*type="main"[^>]*>(.*?)</title>`)
	reCharNodeXML     = regexp.MustCompile(`(?is)<character\b([^>]*)>(.*?)</character>`)
	reAttrID          = regexp.MustCompile(`(?i)\bid="(\d+)"`)
	reAttrType        = regexp.MustCompile(`(?i)\btype="([^"]*)"`)
	reTagNameXML      = regexp.MustCompile(`(?is)<name>(.*?)</name>`)
	reTagGenderXML    = regexp.MustCompile(`(?is)<gender>(.*?)</gender>`)
	reTagPictureXML   = regexp.MustCompile(`(?is)<picture>(.*?)</picture>`)
	reTagDescXML      = regexp.MustCompile(`(?is)<description>(.*?)</description>`)
	reTagEpisodesXML  = regexp.MustCompile(`(?is)<episodes>(.*?)</episodes>`)
	reEpisodeToken    = regexp.MustCompile(`(^|[^a-z])(\d{1,4})(?:\s*-\s*(\d{1,4}))?`)
	reAniDBDescLinks  = regexp.MustCompile(`(?i)https?://anidb\.net/[^\s\]]+`)
)

var (
	anidbRateMu    sync.Mutex
	lastAnidbFetch time.Time
)

// ParseAniDBURLOrID extracts numeric AniDB anime/character IDs without ever fetching user URLs directly.
func ParseAniDBURLOrID(input string) (anidbID int64, characterID int64, cleanQuery string) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return 0, 0, ""
	}
	for _, re := range []*regexp.Regexp{reAniDBAnimeURL, reAniDBAidToken} {
		if m := re.FindStringSubmatch(trimmed); len(m) > 1 {
			if id, err := strconv.ParseInt(m[1], 10, 64); err == nil && id > 0 {
				return id, 0, ""
			}
		}
	}
	for _, re := range []*regexp.Regexp{reAniDBCharURL, reAniDBCidToken} {
		if m := re.FindStringSubmatch(trimmed); len(m) > 1 {
			if id, err := strconv.ParseInt(m[1], 10, 64); err == nil && id > 0 {
				return 0, id, ""
			}
		}
	}
	return 0, 0, trimmed
}

// ParseAniDBCharactersXML parses AniDB HTTP XML API `<characters>` blocks into normalized results.
func ParseAniDBCharactersXML(xmlBytes []byte, anidbAnimeID int64) []catalog.CharacterSearchResult {
	xmlStr := string(xmlBytes)
	if xmlStr == "" || strings.Contains(xmlStr, "<error") {
		return nil
	}
	bm := reCharsBlock.FindStringSubmatch(xmlStr)
	if len(bm) < 2 {
		return nil
	}
	animeTitle := ""
	if tm := reMainTitleXML.FindStringSubmatch(xmlStr); len(tm) > 1 {
		animeTitle = decodeBasicHTML(html.UnescapeString(tm[1]))
	}

	var results []catalog.CharacterSearchResult
	seenIDs := make(map[string]struct{})
	for _, m := range reCharNodeXML.FindAllStringSubmatch(bm[1], -1) {
		attrs, body := m[1], m[2]
		im := reAttrID.FindStringSubmatch(attrs)
		if len(im) < 2 {
			continue
		}
		cid := im[1]
		if _, ok := seenIDs[cid]; ok {
			continue
		}
		seenIDs[cid] = struct{}{}

		name := ""
		if nm := reTagNameXML.FindStringSubmatch(body); len(nm) > 1 {
			name = decodeBasicHTML(html.UnescapeString(nm[1]))
		}
		if name == "" {
			continue
		}

		role := "Supporting"
		if tm := reAttrType.FindStringSubmatch(attrs); len(tm) > 1 && strings.Contains(strings.ToLower(tm[1]), "main") {
			role = "Main"
		}

		gender := ""
		if gm := reTagGenderXML.FindStringSubmatch(body); len(gm) > 1 {
			gRaw := strings.ToLower(strings.TrimSpace(gm[1]))
			switch gRaw {
			case "male":
				gender = "male"
			case "female":
				gender = "female"
			default:
				if gRaw != "" && gRaw != "unknown" {
					gender = "neutral"
				}
			}
		}

		avatar := ""
		if pm := reTagPictureXML.FindStringSubmatch(body); len(pm) > 1 {
			pic := strings.TrimSpace(pm[1])
			if pic != "" && reAniDBPicSafe.MatchString(pic) {
				avatar = "https://cdn-eu.anidb.net/images/main/" + pic
			}
		}

		note := ""
		if dm := reTagDescXML.FindStringSubmatch(body); len(dm) > 1 {
			cleaned := reSquareBrackets.ReplaceAllString(reAniDBDescLinks.ReplaceAllString(dm[1], ""), "")
			cleaned = decodeBasicHTML(html.UnescapeString(cleaned))
			if runes := []rune(cleaned); len(runes) > 120 {
				cleaned = string(runes[:120])
			}
			note = cleaned
		}

		results = append(results, catalog.CharacterSearchResult{
			ID:         "char-anidb-" + cid,
			Name:       name,
			Role:       role,
			Gender:     gender,
			Aliases:    []string{name},
			Avatar:     avatar,
			AnimeTitle: animeTitle,
			Note:       note,
			Source:     "AniDB",
			AniDBID:    anidbAnimeID,
		})
	}

	sort.SliceStable(results, func(i, j int) bool {
		ri := results[i].Role == "Main"
		rj := results[j].Role == "Main"
		return ri && !rj
	})
	return results
}

// ParseAniDBCharacterEpisodes extracts the optional per-character episode lists
// from an AniDB anime XML response, keyed by numeric AniDB character id.
// An empty map means AniDB did not supply episode-level appearance data.
func ParseAniDBCharacterEpisodes(xmlBytes []byte) map[string]map[int]bool {
	out := make(map[string]map[int]bool)
	xmlStr := string(xmlBytes)
	bm := reCharsBlock.FindStringSubmatch(xmlStr)
	if len(bm) < 2 {
		return out
	}
	for _, m := range reCharNodeXML.FindAllStringSubmatch(bm[1], -1) {
		attrs, body := m[1], m[2]
		im := reAttrID.FindStringSubmatch(attrs)
		if len(im) < 2 {
			continue
		}
		em := reTagEpisodesXML.FindStringSubmatch(body)
		if len(em) < 2 {
			continue
		}
		eps := make(map[int]bool)
		for _, t := range reEpisodeToken.FindAllStringSubmatch(strings.ToLower(em[1]), -1) {
			// Tokens prefixed by a letter (S1, O2, ...) are specials, not regular episodes.
			if t[1] != "" && t[1] != " " && len(t[1]) > 0 {
				prefix := t[1][len(t[1])-1]
				if prefix >= 'a' && prefix <= 'z' {
					continue
				}
			}
			start, err := strconv.Atoi(t[2])
			if err != nil || start <= 0 {
				continue
			}
			end := start
			if t[3] != "" {
				if parsed, perr := strconv.Atoi(t[3]); perr == nil && parsed >= start && parsed-start <= 1000 {
					end = parsed
				}
			}
			for n := start; n <= end; n++ {
				eps[n] = true
			}
		}
		if len(eps) > 0 {
			out[im[1]] = eps
		}
	}
	return out
}

func fetchAniDBAnimeXML(ctx context.Context, client *http.Client, anidbID int64) ([]byte, string) {
	if anidbID <= 0 {
		return nil, ""
	}
	cliName := strings.TrimSpace(os.Getenv("ANIDB_CLIENT"))
	cliVer := strings.TrimSpace(os.Getenv("ANIDB_CLIENTVER"))
	if cliVer == "" {
		cliVer = "1"
	}
	if cliName == "" || !reAniDBClientSafe.MatchString(cliName) || !reAniDBVerSafe.MatchString(cliVer) {
		return nil, "ANIDB_CLIENT не задан — использованы AniList / Shikimori / Ani.zip"
	}

	anidbRateMu.Lock()
	elapsed := time.Since(lastAnidbFetch)
	if wait := 2200*time.Millisecond - elapsed; wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			anidbRateMu.Unlock()
			return nil, ""
		}
	}
	lastAnidbFetch = time.Now()
	anidbRateMu.Unlock()

	if client == nil {
		client = http.DefaultClient
	}
	endpoint := fmt.Sprintf(
		"http://api.anidb.net:9001/httpapi?request=anime&client=%s&clientver=%s&protover=1&aid=%d",
		url.QueryEscape(cliName),
		url.QueryEscape(cliVer),
		anidbID,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, ""
	}
	req.Header.Set("User-Agent", fmt.Sprintf("%s/%s", cliName, cliVer))
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := client.Do(req)
	if err != nil {
		return nil, ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, ""
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, ""
	}
	if len(raw) > 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		if gz, gerr := gzip.NewReader(bytes.NewReader(raw)); gerr == nil {
			unzipped, _ := io.ReadAll(io.LimitReader(gz, 4<<20))
			_ = gz.Close()
			if len(unzipped) > 0 {
				raw = unzipped
			}
		}
	}
	return raw, ""
}

// FetchAniDBAnimeCastWithEpisodes fetches the AniDB anime XML once and returns both
// the normalized cast and the optional per-character episode appearance map.
func FetchAniDBAnimeCastWithEpisodes(ctx context.Context, client *http.Client, anidbID int64) ([]catalog.CharacterSearchResult, map[string]map[int]bool, string) {
	raw, warning := fetchAniDBAnimeXML(ctx, client, anidbID)
	if len(raw) == 0 {
		return nil, nil, warning
	}
	return ParseAniDBCharactersXML(raw, anidbID), ParseAniDBCharacterEpisodes(raw), warning
}

// FetchAniDBAnimeCharacters calls AniDB HTTP XML API (2.2s spacing) when ANIDB_CLIENT env is set.
func FetchAniDBAnimeCharacters(ctx context.Context, client *http.Client, anidbID int64) ([]catalog.CharacterSearchResult, string) {
	chars, _, warning := FetchAniDBAnimeCastWithEpisodes(ctx, client, anidbID)
	return chars, warning
}

type AniZipMapping struct {
	AniDBID  int64
	MALID    int64
	IMDbID   string
	TitleEn  string
	TitleRu  string
	TitleJa  string
	Poster   string
	Episodes []catalog.CatalogEpisode
}

// ResolveAniZipMapping queries api.ani.zip/mappings by MAL or AniDB ID.
func ResolveAniZipMapping(ctx context.Context, client *http.Client, malID, anidbID int64) *AniZipMapping {
	var qs string
	switch {
	case anidbID > 0:
		qs = fmt.Sprintf("anidb_id=%d", anidbID)
	case malID > 0:
		qs = fmt.Sprintf("mal_id=%d", malID)
	default:
		return nil
	}
	var payload struct {
		Titles   map[string]string `json:"titles"`
		Mappings struct {
			AniDBID int64  `json:"anidb_id"`
			MALID   int64  `json:"mal_id"`
			IMDbID  string `json:"imdb_id"`
		} `json:"mappings"`
		Images []struct {
			CoverType string `json:"coverType"`
			URL       string `json:"url"`
		} `json:"images"`
		Episodes map[string]struct {
			EpisodeNumber int               `json:"episodeNumber"`
			Airdate       string            `json:"airdate"`
			Title         map[string]string `json:"title"`
		} `json:"episodes"`
	}
	if err := doGetJSON(ctx, client, "https://api.ani.zip/mappings?"+qs, nil, &payload); err != nil {
		return nil
	}
	res := &AniZipMapping{
		AniDBID: payload.Mappings.AniDBID,
		MALID:   payload.Mappings.MALID,
		IMDbID:  payload.Mappings.IMDbID,
		TitleEn: payload.Titles["en"],
		TitleRu: payload.Titles["ru"],
		TitleJa: payload.Titles["ja"],
	}
	if res.TitleEn == "" {
		res.TitleEn = payload.Titles["x-jat"]
	}
	if res.AniDBID == 0 {
		res.AniDBID = anidbID
	}
	if res.MALID == 0 {
		res.MALID = malID
	}
	for _, img := range payload.Images {
		if strings.EqualFold(img.CoverType, "Poster") && img.URL != "" {
			res.Poster = catalog.SanitizeHTTPSURL(img.URL)
			break
		}
	}
	for k, ep := range payload.Episodes {
		// Accept only numeric map keys so special entries ("S1", "C1", ...) with high episodeNumber never inflate episode counts.
		num, err := strconv.Atoi(strings.TrimSpace(k))
		if err != nil || num <= 0 {
			continue
		}
		title := ep.Title["ru"]
		if title == "" {
			title = ep.Title["en"]
		}
		if title == "" {
			title = ep.Title["ja"]
		}
		res.Episodes = append(res.Episodes, catalog.CatalogEpisode{
			Number: num,
			Title:  title,
			Aired:  ep.Airdate,
		})
	}
	return res
}
