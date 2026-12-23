package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
)

var errNoMirrorTarget = errors.New("нужен Kinopoisk ID или название")

// registerKinopoiskMirrorRoutes exposes the isolated "Зеркала Кинопоиска"
// catalog test function: mirror search plus clean original-audio stream and
// standalone subtitle discovery. Failures are reported per host in statuses.
func (s *Server) registerKinopoiskMirrorRoutes() {
	type MirrorSearchIn struct {
		Q     string `query:"q"`
		Limit int    `query:"limit"`
	}
	type MirrorSearchOut struct {
		Body providers.KPMirrorSearchResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "search-kinopoisk-mirrors",
		Method:      http.MethodGet,
		Path:        "/api/catalog/kinopoisk/search",
		Summary:     "Search Kinopoisk mirrors (kinokino.win, ggpoisk, kinopoisk.cx, kinopoisk.vip)",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *MirrorSearchIn) (*MirrorSearchOut, error) {
		client := &http.Client{Timeout: 12 * time.Second}
		out := &MirrorSearchOut{Body: providers.SearchKinopoiskMirrors(ctx, client, in.Q, in.Limit)}
		return out, nil
	})

	type MirrorStreamsIn struct {
		ID      string `query:"id"`
		Title   string `query:"title"`
		Type    string `query:"type"`
		Season  int    `query:"season"`
		Episode int    `query:"episode"`
	}
	type MirrorStreamsOut struct {
		Body providers.KPMirrorStreamResponse
	}
	huma.Register(s.huma, huma.Operation{
		OperationID: "get-kinopoisk-mirror-streams",
		Method:      http.MethodGet,
		Path:        "/api/catalog/kinopoisk/streams",
		Summary:     "Resolve clean original-audio streams and subtitle files from Kinopoisk mirror players",
		Tags:        []string{"Catalog"},
	}, func(ctx context.Context, in *MirrorStreamsIn) (*MirrorStreamsOut, error) {
		if in.ID == "" && in.Title == "" {
			return nil, humaBadRequest(errNoMirrorTarget)
		}
		client := &http.Client{Timeout: 20 * time.Second}
		item := providers.KPMirrorItem{
			ID: in.ID, Title: in.Title, Type: in.Type, Mirror: providers.KPMirrorHosts()[0],
		}
		if item.Title == "" {
			item.Title = "Кинопоиск #" + in.ID
		}
		out := &MirrorStreamsOut{Body: providers.ResolveKinopoiskMirrorStreams(ctx, client, item, in.Season, in.Episode)}
		return out, nil
	})
}
