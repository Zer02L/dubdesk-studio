package providers

import (
	"context"
	"encoding/json"
	"fmt"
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

// The Kinopoisk mirror brands (kinokino.win / ggpoisk / kinopoisk.cx / kinopoisk.vip)
// rotate their actual domains, but expose one shared Kinobox-compatible player
// API. Search and stream resolution are therefore isolated behind this adapter:
// a dead mirror or player only produces a failed ProviderStatus, never a failed
// request for the other mirrors.
const (
	kpMirrorDefaultAPI  = "https://fbphdplay.top"
	kpMirrorFallbackAPI = "https://fbcdnplayer.com"
	kpMirrorEnvHosts    = "DUBDESK_KINOPOISK_MIRRORS"
	kpMirrorEnvAPI      = "DUBDESK_KINOPOISK_MIRROR_API"
)

var defaultKPMirrorHosts = []string{"kinokino.win", "ggpoisk.ru", "kinopoisk.cx", "kinopoisk.vip"}

var (
	reKPMirrorID        = regexp.MustCompile(`(?i)(?:www\.)?(?:kinopoisk|kinokino|ggpoisk)\.(?:ru|cx|vip|com|one|film|gg|win|red)/(?:film|series|kino|serials)/(\d+)`)
	reKPMirrorNumeric   = regexp.MustCompile(`^\d{1,9}$`)
	reKPMirrorHLS       = regexp.MustCompile(`https://[^\s"'<>\\]+?\.m3u8(?:\?[^\s"'<>\\]*)?`)
	reKPMirrorStream    = regexp.MustCompile(`https://[^\s"'<>\\]+?\.mp4(?:\?[^\s"'<>\\]*)?`)
	reKPMirrorSubtitle  = regexp.MustCompile(`https://[^\s"'<>\\]+?\.(?:vtt|srt|ass|ssa)(?:\?[^\s"'<>\\]*)?`)
	reKPMirrorDubLabel  = regexp.MustCompile(`(?i)дублирован|многоголос|двухголос|авторск|русский\.|укр\.|украин`)
	reKPMirrorOrigLabel = regexp.MustCompile(`(?i)оригинал|original|raw|субтитр|subtitles?`)
	reKPMirrorHTMLTag   = regexp.MustCompile(`(?s)<[^>]*>`)
)

// kpMirrorPlayerHosts are the only third-party player/embed hosts this adapter
// is allowed to fetch. This is the scraping counterpart of the API proxy
// allowlist: user input never becomes an arbitrary fetch target.
var kpMirrorPlayerHosts = []string{
	"fbphdplay.top",
	"fbcdnplayer.com",
	"stravers.live",
	"kurolesya.link",
	"datavex.ws",
	"obrut.show",
	"interkh.com",
}

// KPMirrorItem is a title found on a Kinopoisk mirror (or a Kinopoisk ID pasted by the user).
type KPMirrorItem struct {
	ID      string `json:"id"` // Kinopoisk ID; empty for a title-only lookup
	Title   string `json:"title"`
	TitleEn string `json:"title_en,omitempty"`
	Year    int    `json:"year,omitempty"`
	Type    string `json:"type"` // "movie" | "series"
	Poster  string `json:"poster,omitempty"`
	Score   string `json:"score,omitempty"`
	Mirror  string `json:"mirror"`
	URL     string `json:"url,omitempty"`
	Source  string `json:"source"` // "popular" | "query" | "id"
}

// KPMirrorSearchResponse groups mirror search results with per-host diagnostics.
type KPMirrorSearchResponse struct {
	Mirrors  []string                 `json:"mirrors"`
	Items    []KPMirrorItem           `json:"items"`
	Statuses []catalog.ProviderStatus `json:"statuses"`
}

// KPMirrorPlayerOption keeps a player iframe as a fallback when direct stream
// extraction fails (players may require a browser-only token exchange).
type KPMirrorPlayerOption struct {
	Type        string `json:"type"`
	Translation string `json:"translation,omitempty"`
	EmbedURL    string `json:"embed_url"`
	SourceSite  string `json:"source_site"`
}

// KPMirrorStreamResponse carries clean original-audio streams, separate
// subtitle files, and browser player fallbacks for one Kinopoisk title.
type KPMirrorStreamResponse struct {
	Sources   []catalog.OnlineVideoSource `json:"sources"`
	Subtitles []catalog.SubtitleTrack     `json:"subtitles"`
	Players   []KPMirrorPlayerOption      `json:"players"`
	Statuses  []catalog.ProviderStatus    `json:"statuses"`
}

type kpMirrorPopularItem struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title struct {
		Russian  string `json:"russian"`
		Original string `json:"original"`
	} `json:"title"`
	Year    int `json:"year"`
	Gallery struct {
		PosterURL string `json:"posterUrl"`
	} `json:"gallery"`
	Rating struct {
		Kinopoisk struct {
			Value float64 `json:"value"`
		} `json:"kinopoisk"`
	} `json:"rating"`
}

type kpMirrorTranslation struct {
	ID        *int64 `json:"id"`
	Name      string `json:"name"`
	Quality   string `json:"quality"`
	IframeURL string `json:"iframeUrl"`
}

type kpMirrorPlayer struct {
	Type         string                `json:"type"`
	IframeURL    string                `json:"iframeUrl"`
	Translations []kpMirrorTranslation `json:"translations"`
}

// KPMirrorHosts returns validated mirror hostnames configured via the
// DUBDESK_KINOPOISK_MIRRORS env var, falling back to the four known brands.
func KPMirrorHosts() []string {
	raw := strings.TrimSpace(os.Getenv(kpMirrorEnvHosts))
	if raw == "" {
		return append([]string(nil), defaultKPMirrorHosts...)
	}
	var hosts []string
	for _, part := range strings.Split(raw, ",") {
		h := strings.ToLower(strings.TrimSpace(part))
		h = strings.TrimPrefix(h, "https://")
		h = strings.TrimPrefix(h, "http://")
		h = strings.TrimSuffix(h, "/")
		if h == "" || strings.ContainsAny(h, "/?&# ") {
			continue
		}
		if _, ok := kpMirrorFindHost(defaultKPMirrorHosts, h); ok {
			hosts = append(hosts, h)
			continue
		}
		// Allow replacement domains when a mirror brand rotates.
		if strings.Count(h, ".") >= 1 && !strings.HasPrefix(h, ".") && !strings.HasSuffix(h, ".") {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return append([]string(nil), defaultKPMirrorHosts...)
	}
	return hosts
}

// KPMirrorAPIBases returns the Kinobox-compatible API endpoints in priority order.
func KPMirrorAPIBases() []string {
	raw := strings.TrimSpace(os.Getenv(kpMirrorEnvAPI))
	if raw == "" {
		return []string{kpMirrorDefaultAPI, kpMirrorFallbackAPI}
	}
	var bases []string
	for _, part := range strings.Split(raw, ",") {
		b := strings.TrimSuffix(strings.TrimSpace(part), "/")
		if strings.HasPrefix(b, "https://") && strings.Contains(strings.TrimPrefix(b, "https://"), ".") {
			bases = append(bases, b)
		}
	}
	if len(bases) == 0 {
		return []string{kpMirrorDefaultAPI, kpMirrorFallbackAPI}
	}
	return bases
}

func kpMirrorFindHost(hosts []string, host string) (string, bool) {
	for _, h := range hosts {
		if strings.EqualFold(h, host) {
			return h, true
		}
	}
	return "", false
}

func IsAllowedKPMirrorPlayerURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	for _, allowed := range kpMirrorPlayerHosts {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return u.String()
		}
	}
	return ""
}

func kpMirrorAPIGet(ctx context.Context, client *http.Client, base, path string, query url.Values, dst any) error {
	u := strings.TrimSuffix(base, "/") + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	raw, _, err := doGetBytes(ctx, client, u, map[string]string{"Referer": base + "/"}, 8*1024*1024)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

// kpMirrorCleanError keeps per-host diagnostics human-readable: upstreams often
// answer with full HTML error pages, which must never leak into the studio UI.
func kpMirrorCleanError(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "context deadline exceeded") || strings.Contains(lower, "timeout awaiting response"):
		return "таймаут"
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "lookup "):
		return "хост недоступен"
	case strings.Contains(lower, "http 404"):
		return "404 — поток устарел, откройте другую запись"
	case strings.Contains(lower, "http 429"):
		return "429 — лимит запросов зеркала"
	case strings.Contains(lower, "http 403"):
		return "403 — доступ закрыт"
	}
	if strings.ContainsAny(s, "<>") {
		s = reKPMirrorHTMLTag.ReplaceAllString(s, " ")
		s = strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(s)
	}
	s = strings.Join(strings.Fields(s), " ")
	const maxRunes = 120
	if runes := []rune(s); len(runes) > maxRunes {
		s = string(runes[:maxRunes]) + "…"
	}
	return s
}

func kpMirrorStatus(provider string, started time.Time, err error, count int) catalog.ProviderStatus {
	st := catalog.ProviderStatus{Provider: provider, OK: err == nil, LatencyMs: time.Since(started).Milliseconds(), Count: count}
	if err != nil {
		st.Error = kpMirrorCleanError(err.Error())
	}
	return st
}

// kpMirrorDedupeStatuses collapses repeated failures from the same player so
// the UI shows one short line per host instead of a wall of identical errors.
func kpMirrorDedupeStatuses(statuses []catalog.ProviderStatus, cap int) []catalog.ProviderStatus {
	seen := make(map[string]struct{}, len(statuses))
	out := make([]catalog.ProviderStatus, 0, len(statuses))
	for _, st := range statuses {
		key := st.Provider + "|" + st.Error
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, st)
		if len(out) >= cap {
			break
		}
	}
	return out
}

func kpMirrorProbe(ctx context.Context, client *http.Client, hosts []string) []catalog.ProviderStatus {
	statuses := make([]catalog.ProviderStatus, 0, len(hosts))
	type probeResult struct {
		idx int
		st  catalog.ProviderStatus
	}
	results := make(chan probeResult, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Add(1)
		go func(i int, host string) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			defer cancel()
			started := time.Now()
			req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, "https://"+host+"/", nil)
			var resp *http.Response
			var probeErr error
			if err == nil {
				resp, probeErr = client.Do(req)
				if resp != nil {
					_ = resp.Body.Close()
					if probeErr == nil && resp.StatusCode >= 400 {
						probeErr = fmt.Errorf("http %d", resp.StatusCode)
					}
				}
			}
			if probeErr == nil && err != nil {
				probeErr = err
			}
			results <- probeResult{idx: i, st: kpMirrorStatus(host, started, probeErr, 0)}
		}(i, host)
	}
	wg.Wait()
	close(results)
	buffered := make([]probeResult, 0, len(results))
	for r := range results {
		buffered = append(buffered, r)
	}
	sort.Slice(buffered, func(i, j int) bool { return buffered[i].idx < buffered[j].idx })
	for _, r := range buffered {
		statuses = append(statuses, r.st)
	}
	return statuses
}

func ParseKPMirrorID(q string) (string, string) {
	trimmed := strings.TrimSpace(q)
	if m := reKPMirrorID.FindStringSubmatch(trimmed); len(m) == 2 {
		typ := "movie"
		if strings.Contains(strings.ToLower(trimmed), "series") || strings.Contains(strings.ToLower(trimmed), "serials") {
			typ = "series"
		}
		return m[1], typ
	}
	if reKPMirrorNumeric.MatchString(trimmed) {
		return trimmed, "movie"
	}
	return "", ""
}

func kpMirrorTitleMatches(query, ru, en string) bool {
	q := catalog.NormalizeTitle(query)
	if q == "" {
		return false
	}
	for _, candidate := range []string{ru, en} {
		c := catalog.NormalizeTitle(candidate)
		if c == "" {
			continue
		}
		if strings.Contains(c, q) || strings.Contains(q, c) || catalog.ComputeTitleSimilarity(q, c) >= 0.62 {
			return true
		}
	}
	return false
}

func kpMirrorType(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "series") || strings.EqualFold(strings.TrimSpace(raw), "serial") {
		return "series"
	}
	return "movie"
}

// SearchKinopoiskMirrors searches mirror metadata and accepts Kinopoisk IDs and URLs.
func SearchKinopoiskMirrors(ctx context.Context, client *http.Client, query string, limit int) KPMirrorSearchResponse {
	if client == nil {
		client = http.DefaultClient
	}
	if limit <= 0 || limit > 24 {
		limit = 12
	}
	hosts := KPMirrorHosts()
	resp := KPMirrorSearchResponse{Mirrors: hosts, Items: []KPMirrorItem{}, Statuses: []catalog.ProviderStatus{}}
	primaryHost := hosts[0]
	apiBases := KPMirrorAPIBases()

	if id, typ := ParseKPMirrorID(query); id != "" {
		item := KPMirrorItem{
			ID: id, Title: "Кинопоиск #" + id, Type: typ, Mirror: primaryHost,
			URL: fmt.Sprintf("https://%s/film/%s/", primaryHost, id), Source: "id",
		}
		if typ == "series" {
			item.URL = fmt.Sprintf("https://%s/series/%s/", primaryHost, id)
		}
		resp.Items = append(resp.Items, item)
		resp.Statuses = append(resp.Statuses, kpMirrorProbe(ctx, client, hosts)...)
		return resp
	}

	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		resp.Statuses = append(resp.Statuses, catalog.ProviderStatus{Provider: "kinopoisk_mirror", OK: true})
		resp.Statuses = append(resp.Statuses, kpMirrorProbe(ctx, client, hosts)...)
		return resp
	}

	type popularResult struct {
		items []KPMirrorItem
		err   error
	}
	ch := make(chan popularResult, 8)
	var wg sync.WaitGroup
	for _, mediaType := range []string{"movie", "series"} {
		for page := 1; page <= 4; page++ {
			wg.Add(1)
			go func(mediaType string, page int) {
				defer wg.Done()
				fetchCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
				defer cancel()
				var parsed struct {
					Data struct {
						Items []kpMirrorPopularItem `json:"items"`
					} `json:"data"`
				}
				q := url.Values{"type": {mediaType}, "page": {strconv.Itoa(page)}}
				err := kpMirrorAPIGet(fetchCtx, client, apiBases[0], "/api/popular", q, &parsed)
				if err != nil && len(apiBases) > 1 {
					err = kpMirrorAPIGet(fetchCtx, client, apiBases[1], "/api/popular", q, &parsed)
				}
				if err != nil {
					ch <- popularResult{err: err}
					return
				}
				var items []KPMirrorItem
				for _, raw := range parsed.Data.Items {
					if raw.ID <= 0 {
						continue
					}
					titleRu := strings.TrimSpace(raw.Title.Russian)
					titleEn := strings.TrimSpace(raw.Title.Original)
					if !kpMirrorTitleMatches(trimmed, titleRu, titleEn) {
						continue
					}
					title := titleRu
					if title == "" {
						title = titleEn
					}
					typ := kpMirrorType(raw.Type)
					path := "film"
					if typ == "series" {
						path = "series"
					}
					score := ""
					if raw.Rating.Kinopoisk.Value > 0 {
						score = fmt.Sprintf("%.1f", raw.Rating.Kinopoisk.Value)
					}
					items = append(items, KPMirrorItem{
						ID: strconv.FormatInt(raw.ID, 10), Title: title, TitleEn: titleEn, Year: raw.Year,
						Type: typ, Poster: raw.Gallery.PosterURL, Score: score, Mirror: primaryHost,
						URL: fmt.Sprintf("https://%s/%s/%d/", primaryHost, path, raw.ID), Source: "popular",
					})
				}
				ch <- popularResult{items: items}
			}(mediaType, page)
		}
	}
	wg.Wait()
	close(ch)

	seen := make(map[string]struct{})
	var popErr error
	for r := range ch {
		if r.err != nil && popErr == nil {
			popErr = r.err
		}
		for _, item := range r.items {
			if _, ok := seen[item.ID]; ok {
				continue
			}
			seen[item.ID] = struct{}{}
			resp.Items = append(resp.Items, item)
		}
	}
	sort.SliceStable(resp.Items, func(i, j int) bool {
		qi := catalog.NormalizeTitle(trimmed)
		return catalog.ComputeTitleSimilarity(qi, catalog.NormalizeTitle(resp.Items[i].Title)) >
			catalog.ComputeTitleSimilarity(qi, catalog.NormalizeTitle(resp.Items[j].Title))
	})
	resp.Statuses = append(resp.Statuses, kpMirrorStatus(apiBases[0], time.Now(), popErr, len(resp.Items)))
	if len(resp.Items) == 0 {
		// Kinobox resolves arbitrary titles via /api/players?title=..., so keep a
		// title-only item even when it is absent from the rotating popular list.
		checkCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		var players struct {
			Data []kpMirrorPlayer `json:"data"`
		}
		checkErr := kpMirrorAPIGet(checkCtx, client, apiBases[0], "/api/players", url.Values{"title": {trimmed}}, &players)
		cancel()
		if checkErr == nil {
			for _, p := range players.Data {
				if IsAllowedKPMirrorPlayerURL(p.IframeURL) != "" || len(p.Translations) > 0 {
					resp.Items = append(resp.Items, KPMirrorItem{
						Title: trimmed, Type: "movie", Mirror: primaryHost, Source: "query",
					})
					break
				}
			}
		}
		if len(resp.Items) == 0 && checkErr != nil {
			resp.Statuses = append(resp.Statuses, kpMirrorStatus("kinopoisk_mirror:query", time.Now(), checkErr, 0))
		}
	}
	resp.Statuses = append(resp.Statuses, kpMirrorProbe(ctx, client, hosts)...)
	resp.Statuses = kpMirrorDedupeStatuses(resp.Statuses, 8)
	if len(resp.Items) > limit {
		resp.Items = resp.Items[:limit]
	}
	return resp
}

func RankKPMirrorTranslation(name string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return 2
	}
	if reKPMirrorOrigLabel.MatchString(lower) {
		if reKPMirrorDubLabel.MatchString(lower) && !strings.Contains(lower, "субтитр") {
			return 90
		}
		if strings.Contains(lower, "субтитр") {
			return 1
		}
		return 0
	}
	if reKPMirrorDubLabel.MatchString(lower) || HasForeignDubMarker(lower) {
		return 90
	}
	return 2
}

type KPMirrorExtracted struct {
	StreamURL   string
	StreamType  string
	Quality     string
	SubtitleURL []string
}

func ExtractKPMirrorMedia(page string) KPMirrorExtracted {
	normalized := strings.NewReplacer(`\/`, `/`, `\u0026`, `&`, `&amp;`, `&`).Replace(page)
	var out KPMirrorExtracted
	// Prefer the master HLS playlist over a bare .mp4 URL: many CDNs expose
	// `<name>.mp4/master.m3u8`, and matching .mp4 first loses the playlist.
	if m := reKPMirrorHLS.FindString(normalized); m != "" {
		out.StreamURL = strings.TrimRight(m, `,;)`)
		out.StreamType = "hls"
	} else if m := reKPMirrorStream.FindString(normalized); m != "" {
		out.StreamURL = strings.TrimRight(m, `,;)`)
		out.StreamType = "mp4"
	}
	for _, m := range reKPMirrorSubtitle.FindAllString(normalized, 6) {
		u := strings.TrimRight(m, `,;)`)
		if u == "" {
			continue
		}
		out.SubtitleURL = append(out.SubtitleURL, u)
	}
	for _, q := range []string{"1080", "720", "480"} {
		if strings.Contains(strings.ToLower(normalized), q+"p") || strings.Contains(normalized, "/"+q+"/") {
			out.Quality = q + "p"
			break
		}
	}
	return out
}

func KPMirrorSubtitleLang(raw string, fallback string) (string, string) {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "rus") || strings.Contains(lower, "рус") || strings.Contains(lower, "[ru]") || strings.Contains(lower, "/ru."):
		return "ru", "Русский (RU)"
	case strings.Contains(lower, "ukr") || strings.Contains(lower, "укр"):
		return "uk", "Українська (UK)"
	case strings.Contains(lower, "eng") || strings.Contains(lower, "[en]") || strings.Contains(lower, "/en."):
		return "en", "English (EN)"
	default:
		return fallback, strings.ToUpper(fallback)
	}
}

// ResolveKinopoiskMirrorStreams resolves clean original-audio streams and
// standalone subtitle files for one Kinopoisk title across mirror players.
func ResolveKinopoiskMirrorStreams(ctx context.Context, client *http.Client, item KPMirrorItem, season, episode int) KPMirrorStreamResponse {
	if client == nil {
		client = http.DefaultClient
	}
	resp := KPMirrorStreamResponse{
		Sources: []catalog.OnlineVideoSource{}, Subtitles: []catalog.SubtitleTrack{},
		Players: []KPMirrorPlayerOption{}, Statuses: []catalog.ProviderStatus{},
	}
	apiBases := KPMirrorAPIBases()
	query := url.Values{}
	if item.ID != "" {
		query.Set("kinopoisk", item.ID)
	} else if title := strings.TrimSpace(item.Title); title != "" {
		query.Set("title", title)
	} else {
		resp.Statuses = append(resp.Statuses, catalog.ProviderStatus{Provider: "kinopoisk_mirror", Error: "не задан ID или название"})
		return resp
	}
	if season > 1 {
		query.Set("season", strconv.Itoa(season))
	}
	if episode > 0 {
		query.Set("episode", strconv.Itoa(episode))
	}

	started := time.Now()
	var players struct {
		Data []kpMirrorPlayer `json:"data"`
	}
	var pErr error
	for _, base := range apiBases {
		fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		pErr = kpMirrorAPIGet(fetchCtx, client, base, "/api/players", query, &players)
		cancel()
		if pErr == nil && len(players.Data) > 0 {
			break
		}
	}
	resp.Statuses = append(resp.Statuses, kpMirrorStatus("kinopoisk_mirror:players", started, pErr, len(players.Data)))
	if len(players.Data) == 0 {
		return resp
	}

	type extractJob struct {
		player      kpMirrorPlayer
		translation kpMirrorTranslation
	}
	var jobs []extractJob
	for _, p := range players.Data {
		if len(p.Translations) == 0 {
			if IsAllowedKPMirrorPlayerURL(p.IframeURL) != "" {
				jobs = append(jobs, extractJob{player: p})
			}
			continue
		}
		for _, tr := range p.Translations {
			if RankKPMirrorTranslation(tr.Name) >= 90 {
				continue
			}
			embed := tr.IframeURL
			if IsAllowedKPMirrorPlayerURL(embed) == "" {
				embed = p.IframeURL
			}
			if IsAllowedKPMirrorPlayerURL(embed) == "" {
				continue
			}
			jobs = append(jobs, extractJob{player: p, translation: tr})
		}
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		return RankKPMirrorTranslation(jobs[i].translation.Name) < RankKPMirrorTranslation(jobs[j].translation.Name)
	})
	if len(jobs) > 5 {
		jobs = jobs[:5]
	}

	type jobResult struct {
		job  extractJob
		ex   KPMirrorExtracted
		err  error
		host string
	}
	results := make(chan jobResult, len(jobs))
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Add(1)
		go func(job extractJob) {
			defer wg.Done()
			embed := job.translation.IframeURL
			if IsAllowedKPMirrorPlayerURL(embed) == "" {
				embed = job.player.IframeURL
			}
			allowed := IsAllowedKPMirrorPlayerURL(embed)
			if allowed == "" {
				results <- jobResult{job: job, err: fmt.Errorf("iframe host not allowed")}
				return
			}
			fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			refURL, _ := url.Parse(allowed)
			referer := refURL.Scheme + "://" + refURL.Host + "/"
			page, err := doGetText(fetchCtx, client, allowed, map[string]string{"Referer": referer})
			if err != nil {
				results <- jobResult{job: job, err: err, host: refURL.Hostname()}
				return
			}
			results <- jobResult{job: job, ex: ExtractKPMirrorMedia(page), host: refURL.Hostname()}
		}(job)
	}
	wg.Wait()
	close(results)

	site := item.Mirror
	if site == "" {
		site = "kinopoisk.cx"
	}
	subtitleSeq := 0
	for r := range results {
		label := r.job.player.Type
		if name := strings.TrimSpace(r.job.translation.Name); name != "" {
			label += " · " + name
		}
		resp.Players = append(resp.Players, KPMirrorPlayerOption{
			Type: r.job.player.Type, Translation: r.job.translation.Name,
			EmbedURL:   IsAllowedKPMirrorPlayerURL(r.job.translation.IframeURL),
			SourceSite: site,
		})
		if r.job.translation.IframeURL == "" {
			resp.Players[len(resp.Players)-1].EmbedURL = IsAllowedKPMirrorPlayerURL(r.job.player.IframeURL)
		}
		if r.err != nil {
			resp.Statuses = append(resp.Statuses, kpMirrorStatus("kinopoisk_mirror:"+r.job.player.Type, time.Now(), r.err, 0))
			continue
		}
		streamURL := catalog.SanitizeHTTPSURL(r.ex.StreamURL)
		if streamURL != "" {
			lang := "en"
			if item.Type == "movie" && strings.Contains(strings.ToLower(item.Title), "сериал") {
				lang = "ru"
			}
			subtitleMode := "none"
			if len(r.ex.SubtitleURL) > 0 && RankKPMirrorTranslation(r.job.translation.Name) == 1 {
				subtitleMode = "ru"
			}
			quality := r.ex.Quality
			if quality == "" {
				if h := ParseVideoQualityHeight(r.job.translation.Quality); h > 0 {
					quality = NormalizeHeightToQualityLabel(h)
				}
			}
			resp.Sources = append(resp.Sources, catalog.OnlineVideoSource{
				ID:    fmt.Sprintf("kp-%s-%s-%d", item.ID, r.job.player.Type, len(resp.Sources)),
				Title: item.Title, Provider: "kinopoisk_mirror", SourceSite: site,
				SourceLabel: "Зеркала Кинопоиска · " + label, StreamURL: streamURL,
				StreamType: r.ex.StreamType, Quality: quality,
				AudioType: "original", AudioLabel: r.job.translation.Name, Language: lang,
				SubtitleMode: subtitleMode, ExactMatch: true, IsOriginalAudio: true,
				HasRussianDub: false, HasSubtitles: len(r.ex.SubtitleURL) > 0,
				ProxyRequired: true, Score: 280 - len(resp.Sources),
			})
		}
		for _, raw := range r.ex.SubtitleURL {
			subURL := catalog.SanitizeHTTPSURL(raw)
			if subURL == "" {
				continue
			}
			code, labelLang := KPMirrorSubtitleLang(subURL, "ru")
			format := "VTT"
			if strings.Contains(strings.ToLower(subURL), ".srt") {
				format = "SRT"
			} else if strings.Contains(strings.ToLower(subURL), ".ass") {
				format = "ASS"
			}
			subtitleSeq++
			resp.Subtitles = append(resp.Subtitles, catalog.SubtitleTrack{
				ID: fmt.Sprintf("kp-sub-%d", subtitleSeq), Lang: code, LangLabel: labelLang,
				URL: subURL, Filename: fmt.Sprintf("%s · %s%s", item.Title, r.job.player.Type, format),
				Source: "kinopoisk_mirror", Format: format,
			})
		}
	}
	resp.Statuses = kpMirrorDedupeStatuses(resp.Statuses, 6)
	return resp
}
