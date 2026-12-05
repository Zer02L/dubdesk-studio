package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var reNumericOnly = regexp.MustCompile(`^\d+$`)

// DetailsEnrichmentService cross-enriches Shikimori / Jikan / AniLibria / YummyAnime details
// with AniList genders & aliases, Ani.zip AniDB/IMDb mappings, AniLibria HLS streams, and Cinemeta IDs.
type DetailsEnrichmentService struct {
	Client           *http.Client
	AniLibriaBaseURL string
	AniLibriaHostURL string
	CinemetaBaseURL  string
}

func NewDetailsEnrichmentService(client *http.Client, anilibriaBase, anilibriaHost, cinemetaBase string) *DetailsEnrichmentService {
	if anilibriaBase == "" {
		anilibriaBase = "https://anilibria.top/api/v1"
	}
	if anilibriaHost == "" {
		anilibriaHost = "https://anilibria.top"
	}
	if cinemetaBase == "" {
		cinemetaBase = "https://v3-cinemeta.strem.io"
	}
	return &DetailsEnrichmentService{
		Client:           client,
		AniLibriaBaseURL: strings.TrimRight(anilibriaBase, "/"),
		AniLibriaHostURL: strings.TrimRight(anilibriaHost, "/"),
		CinemetaBaseURL:  strings.TrimRight(cinemetaBase, "/"),
	}
}

func (d *DetailsEnrichmentService) EnrichDetails(ctx context.Context, providerName, _ string, base *catalog.CatalogDetails) (*catalog.CatalogDetails, error) {
	if base == nil {
		return nil, nil
	}
	out := *base
	out.Characters = append([]catalog.CatalogCharacter{}, base.Characters...)
	out.Episodes = append([]catalog.CatalogEpisode{}, base.Episodes...)

	switch strings.ToLower(providerName) {
	case "cinemeta":
		d.enrichCinemeta(ctx, &out)
		return &out, nil
	case "anilibria":
		d.enrichAniLibria(ctx, &out)
		return &out, nil
	default:
		if out.Item.MALID > 0 {
			d.enrichMALAnime(ctx, &out)
		}
		return &out, nil
	}
}

func (d *DetailsEnrichmentService) enrichMALAnime(ctx context.Context, det *catalog.CatalogDetails) {
	malID := det.Item.MALID
	if known, ok := catalog.KnownMALToIMDb[malID]; ok {
		if det.Item.IMDbID == "" {
			det.Item.IMDbID = known.IMDbID
		}
		if det.Item.TitleRu == "" {
			det.Item.TitleRu = known.TitleRu
		}
		if det.Item.TitleEn == "" {
			det.Item.TitleEn = known.TitleEn
		}
	}

	var aniZip *AniZipMapping
	var alChars []AniListCharacterMeta
	var matchedAL *AniLibriaRelease
	var resolvedIMDb string

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		aniZip = ResolveAniZipMapping(ctx, d.Client, malID, det.Item.AniDBID)
	}()
	go func() {
		defer wg.Done()
		_, alChars = FetchAniListAnimeCharacters(ctx, d.Client, malID)
	}()
	go func() {
		defer wg.Done()
		if det.Item.AniLibriaID == 0 {
			matchedAL = FindMatchingAniLibriaRelease(ctx, d.Client, d.AniLibriaBaseURL, det.Item.TitleEn, det.Item.TitleRu, det.Item.Year, 1, det.Item.Type == "movie")
		}
	}()
	go func() {
		defer wg.Done()
		if det.Item.IMDbID == "" && det.Item.TitleEn != "" {
			resolvedIMDb = ResolveIMDbIDByTitle(ctx, d.Client, d.CinemetaBaseURL, det.Item.TitleEn, det.Item.Type)
		}
	}()
	wg.Wait()

	if aniZip != nil {
		if det.Item.AniDBID == 0 && aniZip.AniDBID > 0 {
			det.Item.AniDBID = aniZip.AniDBID
		}
		if det.Item.IMDbID == "" && reValidIMDbID.MatchString(aniZip.IMDbID) {
			det.Item.IMDbID = aniZip.IMDbID
		}
		if det.Item.TitleRu == "" && aniZip.TitleRu != "" {
			det.Item.TitleRu = aniZip.TitleRu
		}
		if det.Item.TitleEn == "" && aniZip.TitleEn != "" {
			det.Item.TitleEn = aniZip.TitleEn
		}
		if det.Item.Poster == "" && aniZip.Poster != "" {
			det.Item.Poster = aniZip.Poster
		}
	}
	if det.Item.IMDbID == "" && resolvedIMDb != "" {
		det.Item.IMDbID = resolvedIMDb
	}

	if matchedAL != nil {
		det.Item.AniLibriaID = matchedAL.ID
		if det.Item.TitleRu == "" && matchedAL.Name.Main != "" {
			det.Item.TitleRu = matchedAL.Name.Main
		}
		if det.Item.Synopsis == "" && matchedAL.Description != "" {
			det.Item.Synopsis = matchedAL.Description
		}
		if det.Item.Poster == "" {
			det.Item.Poster = ResolveAniLibriaPoster(d.AniLibriaHostURL, matchedAL.Poster)
		}
		det.Episodes = mergeEpisodesWithAniLibria(det.Episodes, aniZip, matchedAL.Episodes, det.Item.EpisodesCount)
	} else if aniZip != nil && len(aniZip.Episodes) > 0 {
		det.Episodes = mergeEpisodesWithAniLibria(det.Episodes, aniZip, nil, det.Item.EpisodesCount)
	}

	// Enrich characters with AniList genders, aliases & avatars
	if len(det.Characters) == 0 && len(alChars) > 0 {
		for _, al := range alChars {
			det.Characters = append(det.Characters, catalog.CatalogCharacter{
				ID:      fmt.Sprintf("char-al-%d", al.ID),
				Name:    al.FullName,
				Role:    al.Role,
				Gender:  al.Gender,
				Aliases: al.Aliases,
				Avatar:  al.Avatar,
			})
			if len(det.Characters) >= 20 {
				break
			}
		}
	} else if len(alChars) > 0 {
		for i := range det.Characters {
			ch := &det.Characters[i]
			var meta *AniListCharacterMeta
			for _, candidateName := range append([]string{ch.Name}, ch.Aliases...) {
				if m := MatchAniListMeta(candidateName, alChars); m != nil {
					meta = m
					break
				}
			}
			if meta != nil {
				if ch.Gender == "" {
					ch.Gender = meta.Gender
				}
				if ch.Avatar == "" {
					ch.Avatar = meta.Avatar
				}
				ch.Aliases = buildCharacterAliases(append(append([]string{ch.Name}, ch.Aliases...), meta.Aliases...)...)
			}
		}
	}

	if det.Item.AniDBID > 0 {
		anidbChars, _ := FetchAniDBAnimeCharacters(ctx, d.Client, det.Item.AniDBID)
		if len(anidbChars) > 0 {
			if len(det.Characters) == 0 {
				for _, ac := range anidbChars {
					det.Characters = append(det.Characters, catalog.CatalogCharacter{
						ID:      ac.ID,
						Name:    ac.Name,
						Role:    ac.Role,
						Gender:  ac.Gender,
						Aliases: ac.Aliases,
						Avatar:  ac.Avatar,
					})
					if len(det.Characters) >= 20 {
						break
					}
				}
			} else {
				for i := range det.Characters {
					ch := &det.Characters[i]
					if ch.Gender != "" && ch.Avatar != "" {
						continue
					}
					for _, ac := range anidbChars {
						acKey := catalog.NormalizeCharNameKey(ac.Name)
						matched := false
						for _, n := range append([]string{ch.Name}, ch.Aliases...) {
							if catalog.NormalizeCharNameKey(n) == acKey {
								matched = true
								break
							}
						}
						if matched {
							if ch.Gender == "" {
								ch.Gender = ac.Gender
							}
							if ch.Avatar == "" {
								ch.Avatar = ac.Avatar
							}
							break
						}
					}
				}
			}
		}
	}
}

func (d *DetailsEnrichmentService) enrichAniLibria(ctx context.Context, det *catalog.CatalogDetails) {
	query := det.Item.TitleEn
	if query == "" {
		query = det.Item.TitleRu
	}
	if query == "" {
		return
	}
	var shikiHit *struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Russian string `json:"russian"`
	}
	var shikiHits []struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Russian string `json:"russian"`
	}
	_ = doGetJSON(ctx, d.Client, fmt.Sprintf("https://shikimori.io/api/animes?search=%s&limit=5", strings.ReplaceAll(query, " ", "%20")), map[string]string{
		"User-Agent": "DubDeskStudio/2.0",
	}, &shikiHits)
	bestSim := 0.0
	for i := range shikiHits {
		h := &shikiHits[i]
		sim := max(catalog.ComputeTitleSimilarity(query, h.Name), catalog.ComputeTitleSimilarity(det.Item.TitleRu, h.Russian))
		if sim > bestSim && sim >= 0.45 {
			bestSim = sim
			shikiHit = h
		}
	}
	if shikiHit != nil {
		det.Item.MALID = shikiHit.ID
		d.enrichMALAnime(ctx, det)
	} else if det.Item.IMDbID == "" {
		det.Item.IMDbID = ResolveIMDbIDByTitle(ctx, d.Client, d.CinemetaBaseURL, query, det.Item.Type)
	}
}

func (d *DetailsEnrichmentService) enrichCinemeta(ctx context.Context, det *catalog.CatalogDetails) {
	if det == nil || !reValidIMDbID.MatchString(det.Item.IMDbID) {
		return
	}
	var resolved []catalog.CatalogCharacter
	if det.Item.Type == "series" {
		if chars, err := FetchTVmazeShowCast(ctx, d.Client, det.Item.IMDbID); err == nil && len(chars) > 0 {
			resolved = chars
		}
	}
	if len(resolved) == 0 {
		if chars, err := FetchWikidataCastByIMDb(ctx, d.Client, det.Item.IMDbID); err == nil && len(chars) > 0 {
			resolved = chars
		}
	}
	if len(resolved) > 0 {
		det.Characters = resolved
	}
}

func mergeEpisodesWithAniLibria(base []catalog.CatalogEpisode, aniZip *AniZipMapping, alEps []AniLibriaEpisode, expectedCount int) []catalog.CatalogEpisode {
	byNum := make(map[int]catalog.CatalogEpisode)
	maxEp := expectedCount
	for _, ep := range base {
		if ep.Number > 0 {
			byNum[ep.Number] = ep
			if ep.Number > maxEp {
				maxEp = ep.Number
			}
		}
	}
	if aniZip != nil {
		for _, ep := range aniZip.Episodes {
			if ep.Number <= 0 {
				continue
			}
			cur := byNum[ep.Number]
			cur.Number = ep.Number
			if ep.Title != "" && (cur.Title == "" || strings.HasPrefix(cur.Title, "Серия ")) {
				cur.Title = ep.Title
			}
			if cur.Aired == "" {
				cur.Aired = ep.Aired
			}
			byNum[ep.Number] = cur
			if ep.Number > maxEp {
				maxEp = ep.Number
			}
		}
	}
	for _, ep := range alEps {
		num := int(math.Round(ep.Ordinal))
		if num <= 0 || math.Abs(ep.Ordinal-float64(num)) > 0.01 {
			continue
		}
		cur := byNum[num]
		cur.Number = num
		ruName := strings.TrimSpace(ep.Name)
		if ruName != "" && !reNumericOnly.MatchString(ruName) {
			cur.Title = ruName
		} else if cur.Title == "" {
			cur.Title = fmt.Sprintf("Серия %d", num)
		}
		if ep.Duration > 0 {
			cur.DurationSec = int(math.Round(ep.Duration))
		}
		if ep.HLS1080 != "" {
			cur.HLS1080URL = ep.HLS1080
		}
		if ep.HLS720 != "" {
			cur.HLS720URL = ep.HLS720
		}
		hls := ep.HLS1080
		if hls == "" {
			hls = ep.HLS720
		}
		if hls == "" {
			hls = ep.HLS480
		}
		if hls != "" {
			cur.HLSURL = hls
		}
		byNum[num] = cur
		if num > maxEp {
			maxEp = num
		}
	}
	if maxEp > 200 {
		maxEp = 200
	}
	for i := 1; i <= maxEp; i++ {
		if _, ok := byNum[i]; !ok {
			byNum[i] = catalog.CatalogEpisode{Number: i, Title: "Серия " + strconv.Itoa(i)}
		}
	}
	out := make([]catalog.CatalogEpisode, 0, len(byNum))
	for _, ep := range byNum {
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}
