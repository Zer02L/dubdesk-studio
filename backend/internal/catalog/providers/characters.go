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
	"unicode"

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
	reAniDBDescLinks  = regexp.MustCompile(`(?i)https?://anidb\.net/[^\s\]]+`)
	reLatinAliasCheck = regexp.MustCompile(`(?i)^[a-z0-9 .,'’-]{2,}$`)
)

var anidbRateMu sync.Mutex
var lastAnidbFetch time.Time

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

// FetchAniDBAnimeCharacters calls AniDB HTTP XML API (2.2s spacing) when ANIDB_CLIENT env is set.
func FetchAniDBAnimeCharacters(ctx context.Context, client *http.Client, anidbID int64) ([]catalog.CharacterSearchResult, string) {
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
	return ParseAniDBCharactersXML(raw, anidbID), ""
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
		num := ep.EpisodeNumber
		if num <= 0 {
			num, _ = strconv.Atoi(k)
		}
		if num <= 0 {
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

// FetchAniListAnimeCharacters queries AniList GraphQL API by MAL ID for cast roles, genders & aliases.
func FetchAniListAnimeCharacters(ctx context.Context, client *http.Client, malID int64) (string, []AniListCharacterMeta) {
	if malID <= 0 {
		return "", nil
	}
	const gql = `query($idMal: Int) {
      Media(idMal: $idMal, type: ANIME) {
        title { english romaji }
        characters(sort: [ROLE, RELEVANCE], perPage: 25) {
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
	var resp struct {
		Data struct {
			Media struct {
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
	reqBody := map[string]any{
		"query":     gql,
		"variables": map[string]any{"idMal": malID},
	}
	if err := doPostJSON(ctx, client, "https://graphql.anilist.co", reqBody, nil, &resp); err != nil {
		return "", nil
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
	return animeTitle, chars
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
          media(perPage: 1, sort: POPULARITY_DESC, type: ANIME) {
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
		if len(node.Media.Nodes) > 0 {
			m := node.Media.Nodes[0]
			malID = m.IDMal
			animeTitle = m.Title.English
			if animeTitle == "" {
				animeTitle = m.Title.Romaji
			}
		}
		all := append([]string{full, node.Name.Native}, node.Name.Alternative...)
		out = append(out, catalog.CharacterSearchResult{
			ID:         fmt.Sprintf("char-al-%d", node.ID),
			Name:       full,
			NativeName: node.Name.Native,
			Role:       "Supporting",
			Gender:     parseAniListGender(node.Gender),
			Aliases:    buildCharacterAliases(all...),
			Avatar:     catalog.SanitizeHTTPSURL(node.Image.Medium),
			AnimeTitle: animeTitle,
			Source:     "AniList",
			MALID:      malID,
		})
	}
	return out
}

func MatchAniListMeta(engName string, anilistChars []AniListCharacterMeta) *AniListCharacterMeta {
	if engName == "" || len(anilistChars) == 0 {
		return nil
	}
	targetKey := catalog.NormalizeCharNameKey(engName)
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
			if catalog.NormalizeCharNameKey(alias) == targetKey {
				return cand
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
			score := float64(hits) / float64(max(len(targetTokens), len(aliasTokens)))
			if score > bestScore && (hits >= 2 || (hits == 1 && len(targetTokens) == 1 && len(aliasTokens) == 1)) {
				bestScore = score
				best = cand
			}
		}
	}
	if bestScore >= 0.6 {
		return best
	}
	return nil
}

// CharacterSearchService combines AniDB XML, Ani.zip mappings, AniList GraphQL, and Shikimori character search.
type CharacterSearchService struct {
	Client *http.Client
}

func NewCharacterSearchService(client *http.Client) *CharacterSearchService {
	return &CharacterSearchService{Client: client}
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

	var warning string
	fetchAnimeCast := func() []catalog.CharacterSearchResult {
		var anidbChars []catalog.CharacterSearchResult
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
				_ = doGetJSON(ctx, cs.Client, fmt.Sprintf("https://shikimori.io/api/animes/%d/roles", resolvedMAL), map[string]string{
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
				for _, n := range names {
					if strings.TrimSpace(n) == "" {
						continue
					}
					kn := catalog.NormalizeCharNameKey(n)
					for _, e := range exNames {
						if catalog.NormalizeCharNameKey(e) == kn || catalog.ComputeTitleSimilarity(e, n) >= 0.85 {
							return ex
						}
					}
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

		for _, r := range shikiRoles {
			if r.Character == nil || r.Character.ID == 0 {
				continue
			}
			ruName := strings.TrimSpace(r.Character.Russian)
			enName := strings.TrimSpace(r.Character.Name)
			avatar := ""
			img := r.Character.Image.Preview
			if img == "" {
				img = r.Character.Image.Original
			}
			if img != "" && !strings.Contains(img, "missing_") {
				avatar = catalog.SanitizeHTTPSURL("https://shikimori.io" + img)
			}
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
			merged = append(merged, catalog.CharacterSearchResult{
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
			if len(merged) >= 25 {
				break
			}
		}

		sort.SliceStable(merged, func(i, j int) bool {
			return merged[i].Role == "Main" && merged[j].Role != "Main"
		})
		if len(merged) > 25 {
			merged = merged[:25]
		}
		return merged
	}

	if cleanQuery == "" && (resolvedAniDB > 0 || resolvedMAL > 0) {
		cast := fetchAnimeCast()
		return &catalog.CharacterSearchResponse{
			Characters: cast,
			Source:     "anime-cast",
			AniDBID:    resolvedAniDB,
			Warning:    warning,
		}, nil
	}

	if len([]rune(cleanQuery)) < 2 {
		return &catalog.CharacterSearchResponse{
			Characters: []catalog.CharacterSearchResult{},
			Source:     "empty",
			AniDBID:    resolvedAniDB,
			Warning:    warning,
		}, nil
	}

	var shikiChars, anilistChars, animeCast []catalog.CharacterSearchResult
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		var rows []struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Russian string `json:"russian"`
			Image   struct {
				Preview  string `json:"preview"`
				Original string `json:"original"`
			} `json:"image"`
		}
		if err := doGetJSON(ctx, cs.Client, "https://shikimori.io/api/characters/search?search="+url.QueryEscape(cleanQuery), map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &rows); err == nil {
			for i, row := range rows {
				if i >= 12 {
					break
				}
				img := row.Image.Preview
				if img == "" {
					img = row.Image.Original
				}
				avatar := ""
				if img != "" && !strings.Contains(img, "missing_") {
					avatar = catalog.SanitizeHTTPSURL("https://shikimori.io" + img)
				}
				name := strings.TrimSpace(row.Russian)
				if name == "" {
					name = strings.TrimSpace(row.Name)
				}
				shikiChars = append(shikiChars, catalog.CharacterSearchResult{
					ID:      fmt.Sprintf("char-shiki-%d", row.ID),
					Name:    name,
					Role:    "Supporting",
					Aliases: buildCharacterAliases(row.Name, row.Russian),
					Avatar:  avatar,
					Source:  "Shikimori",
				})
			}
		}
	}()
	go func() {
		defer wg.Done()
		anilistChars = SearchAniListCharactersByName(ctx, cs.Client, cleanQuery)
	}()
	if resolvedAniDB > 0 || resolvedMAL > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			animeCast = fetchAnimeCast()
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

	hasCyr := func(s string) bool {
		for _, r := range s {
			if unicode.Is(unicode.Cyrillic, r) {
				return true
			}
		}
		return false
	}

	mergeCand := func(cand catalog.CharacterSearchResult, preferRu bool) {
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
				if preferRu && hasCyr(cand.Name) && !hasCyr(dup.Name) {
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
				return
			}
		}
		combined = append(combined, cand)
	}

	for _, c := range anilistChars {
		mergeCand(c, false)
	}
	for _, c := range shikiChars {
		mergeCand(c, true)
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
