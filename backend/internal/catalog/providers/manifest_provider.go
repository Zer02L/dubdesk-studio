package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

// ManifestProviderConfig defines a pluggable JSON catalog provider loaded from providers/*.json
// so mirror domains or JSON field paths can be updated without recompiling the binary.
type ManifestProviderConfig struct {
	Name         string            `json:"name"`
	SearchURL    string            `json:"search_url"` // supports {{query}} and {{limit}}
	Headers      map[string]string `json:"headers,omitempty"`
	ItemsKey     string            `json:"items_key,omitempty"`
	IDField      string            `json:"id_field"`
	TitleField   string            `json:"title_field"`
	TitleRuField string            `json:"title_ru_field,omitempty"`
	PosterField  string            `json:"poster_field,omitempty"`
	YearField    string            `json:"year_field,omitempty"`
	MediaType    string            `json:"media_type,omitempty"`
}

// ManifestProvider executes searches described by a ManifestProviderConfig.
type ManifestProvider struct {
	cfg    ManifestProviderConfig
	client *http.Client
}

// LoadManifestProviders scans dir for *.json provider files and returns configured CatalogProviders.
func LoadManifestProviders(dir string, client *http.Client) ([]catalog.CatalogProvider, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []catalog.CatalogProvider
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var cfg ManifestProviderConfig
		if err := json.Unmarshal(raw, &cfg); err != nil || cfg.Name == "" || cfg.SearchURL == "" {
			continue
		}
		out = append(out, &ManifestProvider{cfg: cfg, client: client})
	}
	return out, nil
}

func (m *ManifestProvider) Name() string { return m.cfg.Name }

func (m *ManifestProvider) CanSearch(q catalog.SearchQuery) bool {
	return strings.TrimSpace(q.Query) != "" || !strings.Contains(m.cfg.SearchURL, "{{query}}")
}

func (m *ManifestProvider) Search(ctx context.Context, q catalog.SearchQuery) ([]catalog.CatalogItem, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 10
	}
	reqURL := strings.ReplaceAll(m.cfg.SearchURL, "{{query}}", url.QueryEscape(q.Query))
	reqURL = strings.ReplaceAll(reqURL, "{{limit}}", strconv.Itoa(limit))

	var raw any
	if err := doGetJSON(ctx, m.client, reqURL, m.cfg.Headers, &raw); err != nil {
		return nil, err
	}

	var rows []any
	switch v := raw.(type) {
	case []any:
		rows = v
	case map[string]any:
		if m.cfg.ItemsKey != "" {
			if list, ok := v[m.cfg.ItemsKey].([]any); ok {
				rows = list
			}
		}
	}

	mediaType := m.cfg.MediaType
	if mediaType == "" {
		mediaType = "anime"
	}
	out := make([]catalog.CatalogItem, 0, len(rows))
	for _, r := range rows {
		obj, ok := r.(map[string]any)
		if !ok {
			continue
		}
		title := stringField(obj, m.cfg.TitleField)
		if title == "" {
			continue
		}
		idVal := stringField(obj, m.cfg.IDField)
		yearVal, _ := strconv.Atoi(stringField(obj, m.cfg.YearField))
		out = append(out, catalog.CatalogItem{
			ID:       m.cfg.Name + ":" + idVal,
			Provider: m.cfg.Name,
			TitleEn:  title,
			TitleRu:  stringField(obj, m.cfg.TitleRuField),
			Poster:   stringField(obj, m.cfg.PosterField),
			Year:     yearVal,
			Type:     mediaType,
		})
	}
	return out, nil
}

func (m *ManifestProvider) Details(_ context.Context, _ string) (*catalog.CatalogDetails, error) {
	return nil, catalog.ErrNotSupported
}

func (m *ManifestProvider) Subtitles(_ context.Context, _ catalog.SubtitleQuery) ([]catalog.SubtitleTrack, error) {
	return nil, nil
}

func stringField(m map[string]any, key string) string {
	if key == "" {
		return ""
	}
	val, ok := m[key]
	if !ok || val == nil {
		return ""
	}
	switch t := val.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatInt(int64(t), 10)
	default:
		return ""
	}
}
