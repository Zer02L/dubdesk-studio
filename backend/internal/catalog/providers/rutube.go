package providers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

type RutubeEpisodeResult struct {
	ID           string
	M3U8URL      string
	Title        string
	Quality      string
	DurationSec  int
	SubtitleMode string // "none" | "ru" | "en"
	TierRank     int
	LabelTag     string
}

var (
	reRutubeDubOrNonEp = regexp.MustCompile(`(?i)\b(?:anilibria|anidub|animaunt|sameband|dream\s*cast|dreamcast|jam\s*club|shiza|studioband|anistar|kansai|shibuya|recap|react|coloring|mmv|amv|fight\s*scenes?|demo)\b|дубляж|озвучк|анилибри|анимаунт|студийная\s*банда|анистар|главы|глава|манга|манхва|ранобэ|слушать|аудиокнига|пересказ|реакци|обзор|за\s*\d+\s*минут|трейлер|тизер|опенинг|эндинг|стрим|запись\s*встречи`)
	reRutubeOrigTag    = regexp.MustCompile(`(?i)(?:субтитр|без\s*субтитр|оригинал|японск|\bсуб\b|\brus\s*sub\b|\bru\s*sub\b|\beng\s*sub\b|\bsub\b|\braw\b)`)
	reBezSubMarker     = regexp.MustCompile(`(?i)без\s+субтитр[а-яё]*`)
	reSubWordMarker    = regexp.MustCompile(`(?i)субтитр|rus\s*sub|ru\s*sub`)
	reOriginalWord     = regexp.MustCompile(`(?i)оригинал`)
)

func hasSubWordWithoutBez(title string) bool {
	cleaned := reBezSubMarker.ReplaceAllString(title, " ")
	return reSubWordMarker.MatchString(cleaned)
}

// SearchRutubeOriginalSubbedEpisodes searches Rutube for clean RAW and RU/EN subbed episode HLS streams.
func SearchRutubeOriginalSubbedEpisodes(ctx context.Context, client *http.Client, titleRu, titleEn string, season, episode int, isAnime bool) []RutubeEpisodeResult {
	baseTitle := strings.TrimSpace(titleRu)
	if baseTitle == "" {
		baseTitle = strings.TrimSpace(titleEn)
	}
	if len([]rune(baseTitle)) < 3 {
		return nil
	}

	queries := []string{fmt.Sprintf("%s %d серия субтитры", baseTitle, episode)}
	if isAnime {
		queries = []string{
			fmt.Sprintf("%s %d серия без субтитров", baseTitle, episode),
			fmt.Sprintf("%s %d серия субтитры", baseTitle, episode),
		}
	}

	type rtItem struct {
		id       string
		title    string
		duration float64
	}
	var mu sync.Mutex
	seen := make(map[string]struct{})
	var rawItems []rtItem
	var wg sync.WaitGroup
	for _, q := range queries {
		wg.Add(1)
		go func(query string) {
			defer wg.Done()
			var resp struct {
				Results []struct {
					ID       string  `json:"id"`
					Title    string  `json:"title"`
					Duration float64 `json:"duration"`
				} `json:"results"`
			}
			endpoint := fmt.Sprintf("https://rutube.ru/api/search/video/?query=%s&format=json", url.QueryEscape(query))
			if err := doGetJSON(ctx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &resp); err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, v := range resp.Results {
				if v.ID == "" || v.Title == "" {
					continue
				}
				if _, dup := seen[v.ID]; dup {
					continue
				}
				seen[v.ID] = struct{}{}
				rawItems = append(rawItems, rtItem{id: v.ID, title: v.Title, duration: v.Duration})
			}
		}(q)
	}
	wg.Wait()

	var cands []rtItem
	for _, v := range rawItems {
		if v.duration < 1000 || v.duration > 2600 {
			continue
		}
		if reNSFWBlock.MatchString(v.title) || reRutubeDubOrNonEp.MatchString(v.title) {
			continue
		}
		if HasWrongSeasonMarker(v.title, season) || reOtherLangSub.MatchString(v.title) {
			continue
		}
		if isAnime && !reRutubeOrigTag.MatchString(v.title) {
			continue
		}
		sim := 0.0
		if titleRu != "" {
			sim = max(sim, computeSim(titleRu, v.title))
		}
		if titleEn != "" {
			sim = max(sim, computeSim(titleEn, v.title))
		}
		if sim < 0.42 {
			continue
		}
		if ScoreEpisodeFilename(v.title, episode) < 70 {
			continue
		}
		cands = append(cands, v)
		if len(cands) >= 4 {
			break
		}
	}

	resolved := make([]*RutubeEpisodeResult, len(cands))
	var wgOpt sync.WaitGroup
	for i, c := range cands {
		wgOpt.Add(1)
		go func(idx int, item rtItem) {
			defer wgOpt.Done()
			var opt struct {
				VideoBalancer struct {
					M3U8    string `json:"m3u8"`
					Default string `json:"default"`
				} `json:"video_balancer"`
			}
			endpoint := fmt.Sprintf("https://rutube.ru/api/play/options/%s/?format=json", url.PathEscape(item.id))
			if err := doGetJSON(ctx, client, endpoint, map[string]string{"User-Agent": "DubDeskStudio/2.0"}, &opt); err != nil {
				return
			}
			m3u8 := opt.VideoBalancer.M3U8
			if m3u8 == "" {
				m3u8 = opt.VideoBalancer.Default
			}
			if !strings.HasPrefix(m3u8, "https://") {
				return
			}
			qHeight := ParseVideoQualityHeight(m3u8)
			if qHeight > 0 && qHeight < 460 {
				return
			}
			quality := NormalizeHeightToQualityLabel(qHeight)
			if quality == "" {
				quality = "HD"
			}
			hasSub := hasSubWordWithoutBez(item.title)
			isRaw := (HasRawNoSubMarker(item.title) || reOriginalWord.MatchString(item.title)) && !reRusSub.MatchString(item.title) && !hasSub
			isEn := reEngSub.MatchString(item.title) && !hasSub

			mode := "ru"
			tier := 115
			tag := "RU субтитры"
			if isRaw {
				mode = "none"
				tier = 28
				tag = "Без субтитров (RAW)"
			} else if isEn {
				mode = "en"
				tier = 215
				tag = "EN субтитры"
			}
			resolved[idx] = &RutubeEpisodeResult{
				ID:           item.id,
				M3U8URL:      m3u8,
				Title:        item.title,
				Quality:      quality,
				DurationSec:  int(math.Round(item.duration)),
				SubtitleMode: mode,
				TierRank:     tier,
				LabelTag:     tag,
			}
		}(i, c)
	}
	wgOpt.Wait()

	var out []RutubeEpisodeResult
	for _, r := range resolved {
		if r != nil {
			out = append(out, *r)
		}
	}
	return out
}

// ExtractMaxQualityFromRutubeURL extracts the highest resolution label from a Rutube balancer URL.
func ExtractMaxQualityFromRutubeURL(m3u8URL string) string {
	return NormalizeHeightToQualityLabel(ParseVideoQualityHeight(m3u8URL))
}

func computeSim(a, b string) float64 {
	// Wrapper so rutube.go doesn't duplicate similarity logic.
	return catalogComputeTitleSimilarity(a, b)
}
