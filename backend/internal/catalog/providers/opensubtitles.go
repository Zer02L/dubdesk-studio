package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

var reNumericSubID = regexp.MustCompile(`^\d+$`)

func rewriteOpenSubtitlesDownloadURL(rawURL, idSubtitleFile string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return rawURL
	}
	host := strings.ToLower(u.Hostname())
	id := strings.TrimSpace(idSubtitleFile)
	if (host == "dl.opensubtitles.org" || strings.HasSuffix(host, ".opensubtitles.org")) && reNumericSubID.MatchString(id) {
		return "https://subs5.strem.io/en/download/subencoding-stremio-utf8/src-api/file/" + id
	}
	return rawURL
}

// OpenSubtitles implements CatalogProvider subtitle search using OpenSubtitles v3 Stremio / REST API.
type OpenSubtitles struct {
	BaseURL   string
	StremBase string
	Client    *http.Client
}

func NewOpenSubtitles(restBase, stremBase string, client *http.Client) *OpenSubtitles {
	if restBase == "" {
		restBase = "https://rest.opensubtitles.org"
	}
	if stremBase == "" {
		stremBase = "https://opensubtitles-v3.strem.io"
	}
	return &OpenSubtitles{
		BaseURL:   strings.TrimRight(restBase, "/"),
		StremBase: strings.TrimRight(stremBase, "/"),
		Client:    client,
	}
}

func (o *OpenSubtitles) Name() string { return "opensubtitles" }

func (o *OpenSubtitles) CanSearch(_ catalog.SearchQuery) bool { return false }

func (o *OpenSubtitles) Search(_ context.Context, _ catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	return nil, nil
}

func (o *OpenSubtitles) Details(_ context.Context, _ string) (*catalog.CatalogDetails, error) {
	return nil, catalog.ErrNotSupported
}

func (o *OpenSubtitles) Subtitles(ctx context.Context, q catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	var tracks []catalog.SubtitleTrack

	if q.IMDbID != "" {
		target := q.IMDbID
		isMovie := q.Type == "movie" || (q.Season <= 0 && q.Episode <= 0)
		mediaType := "movie"
		if !isMovie {
			mediaType = "series"
			season := max(1, q.Season)
			episode := max(1, q.Episode)
			target = fmt.Sprintf("%s:%d:%d", q.IMDbID, season, episode)
		}
		endpoint := fmt.Sprintf("%s/subtitles/%s/%s.json", o.StremBase, mediaType, url.PathEscape(target))
		var resp struct {
			Subtitles []struct {
				ID               string `json:"id"`
				URL              string `json:"url"`
				Lang             string `json:"lang"`
				SubtitleFileName string `json:"subtitleFileName"`
			} `json:"subtitles"`
		}
		if err := doGetJSON(ctx, o.Client, endpoint, nil, &resp); err == nil {
			for _, sub := range resp.Subtitles {
				lang := normalizeLang(sub.Lang)
				if lang != "ru" && lang != "en" {
					continue
				}
				fname := strings.TrimSpace(sub.SubtitleFileName)
				if fname == "" {
					fname = fmt.Sprintf("%s_%s.srt", target, lang)
				}
				tracks = append(tracks, catalog.SubtitleTrack{
					ID:        "os3:" + sub.ID,
					Lang:      lang,
					LangLabel: langLabel(lang),
					URL:       sub.URL,
					Filename:  fname,
					Source:    "OpenSubtitles v3",
					Format:    "srt",
				})
			}
		}
	}

	if q.Title != "" && len(tracks) == 0 {
		isMovie := q.Type == "movie" || (q.Season <= 0 && q.Episode <= 0)
		season := max(1, q.Season)
		episode := max(1, q.Episode)
		endpoint := fmt.Sprintf("%s/search/query-%s/sublanguageid-rus,eng", o.BaseURL, url.PathEscape(q.Title))
		if !isMovie && q.Episode > 0 {
			endpoint = fmt.Sprintf("%s/search/episode-%d/query-%s/season-%d/sublanguageid-rus,eng",
				o.BaseURL, episode, url.PathEscape(q.Title), season)
		}
		var rows []struct {
			IDSubtitleFile  string          `json:"IDSubtitleFile"`
			SubFileName     string          `json:"SubFileName"`
			ISO639          string          `json:"ISO639"`
			SubFormat       string          `json:"SubFormat"`
			SubDownloadLink string          `json:"SubDownloadLink"`
			SubDownloadsCnt json.RawMessage `json:"SubDownloadsCnt"`
			SeriesSeason    json.RawMessage `json:"SeriesSeason"`
			SeriesEpisode   json.RawMessage `json:"SeriesEpisode"`
		}
		headers := map[string]string{
			"User-Agent":   "TemporaryUserAgent",
			"X-User-Agent": "TemporaryUserAgent",
		}
		if err := doGetJSON(ctx, o.Client, endpoint, headers, &rows); err == nil {
			for _, row := range rows {
				if len(tracks) >= 12 {
					break
				}
				rowSeason := parseFlexJSONInt(row.SeriesSeason)
				rowEp := parseFlexJSONInt(row.SeriesEpisode)
				if !isMovie && q.Episode > 0 {
					if rowEp > 0 && rowEp != episode {
						continue
					}
					if rowSeason > 0 && q.Season > 0 && rowSeason != season {
						continue
					}
					if !SubtitleTrackMatchesSeasonEpisode(row.SubFileName, season, episode) {
						continue
					}
				}
				if reSubBatchBlock.MatchString(row.SubFileName) && !isMovie {
					continue
				}
				lang := normalizeLang(row.ISO639)
				tracks = append(tracks, catalog.SubtitleTrack{
					ID:        "os:" + row.IDSubtitleFile,
					Lang:      lang,
					LangLabel: langLabel(lang),
					URL:       rewriteOpenSubtitlesDownloadURL(row.SubDownloadLink, row.IDSubtitleFile),
					Filename:  row.SubFileName,
					Source:    "OpenSubtitles REST",
					Downloads: parseFlexJSONInt(row.SubDownloadsCnt),
					Format:    row.SubFormat,
				})
			}
		}
	}

	return tracks, nil
}

func parseFlexJSONInt(raw json.RawMessage) int {
	s := strings.TrimSpace(string(raw))
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" {
		return 0
	}
	v, _ := strconv.Atoi(s)
	return v
}

func normalizeLang(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(l, "ru"):
		return "ru"
	case strings.HasPrefix(l, "en"):
		return "en"
	default:
		return l
	}
}

func langLabel(lang string) string {
	switch lang {
	case "ru":
		return "Русский"
	case "en":
		return "English"
	default:
		return strings.ToUpper(lang)
	}
}
