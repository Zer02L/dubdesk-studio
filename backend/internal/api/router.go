package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/dubdesk/dubdesk-studio/backend/internal/ai"
	"github.com/dubdesk/dubdesk-studio/backend/internal/audio"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/mpv"
	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/room"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Dependencies groups all backend services required by the HTTP/WebSocket API.
type Dependencies struct {
	Version       string
	DataDir       string
	ListenAddr    string
	LANURLs       []string
	TLSEnabled    bool
	MPVPath       string
	TorrServeURL  string
	DB            *store.DB
	ProjectFS     *store.ProjectFS
	ReaperWatcher *store.ReaperWatcher
	Supervisor    *proc.Supervisor
	MediaEnv      *media.Detector
	HLS           *media.HLSManager
	RenderQueue   *media.RenderQueue
	Chunks        *audio.DiskChunkStore
	Catalog       *catalog.Service
	AI            *ai.Client
	RoomHub       *room.Hub
	Frontend      http.Handler // embedded SPA or dev proxy
}

// Server exposes the chi router, Huma v2 API, and OpenAPI 3.1 schema.
type Server struct {
	deps   Dependencies
	router chi.Router
	huma   huma.API

	mediaStreamClient      *http.Client
	imageProxyClient       *http.Client
	subtitleDownloadClient *http.Client
	discordWebhookClient   *http.Client

	availMu    sync.Mutex
	availCache map[string]cachedVideoAvailability

	voiceSampleSem      chan struct{}
	voiceSampleFlightMu sync.Mutex
	voiceSampleFlights  map[string]*voiceSampleFlight

	audioProbeMu    sync.Mutex
	audioProbeCache map[string]cachedAudioProbe

	subAttrMu    sync.Mutex
	subAttrCache map[string]cachedSubAttribution

	mpvMu  sync.Mutex
	mpvMap map[string]mpv.MpvBridge
}

// NewServer constructs and wires all REST, streaming, proxy, and WebSocket routes.
func NewServer(deps Dependencies) *Server {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(
		5,
		"application/json",
		"application/javascript",
		"text/javascript",
		"text/css",
		"text/html",
		"application/wasm",
		"image/svg+xml",
	))
	r.Use(coopCoepMiddleware)

	cfg := huma.DefaultConfig("DubDesk Studio API", "2.0.0")
	cfg.DocsPath = "/docs"
	cfg.OpenAPIPath = "/openapi"
	h := humachi.New(r, cfg)

	s := &Server{
		deps:                   deps,
		router:                 r,
		huma:                   h,
		mediaStreamClient:      newMediaStreamClient(),
		imageProxyClient:       newImageProxyClient(),
		subtitleDownloadClient: newSubtitleDownloadClient(),
		discordWebhookClient:   newDiscordWebhookClient(),
		availCache:             make(map[string]cachedVideoAvailability),
		voiceSampleSem:         make(chan struct{}, 2),
		voiceSampleFlights:     make(map[string]*voiceSampleFlight),
		audioProbeCache:        make(map[string]cachedAudioProbe),
		subAttrCache:           make(map[string]cachedSubAttribution),
		mpvMap:                 make(map[string]mpv.MpvBridge),
	}

	s.registerSystemRoutes()
	s.registerProjectRoutes()
	s.registerCastingRoutes()
	s.registerSubtitleRoutes()
	s.registerMediaRoutes()
	s.registerAudioRoutes()
	s.registerExportRoutes()
	s.registerRenderRoutes()
	s.registerCatalogRoutes()
	s.registerProxyRoutes()
	s.registerIntegrationRoutes()
	s.registerMpvRoutes()
	s.registerAIRoutes()

	r.Get("/ws/rooms/{projectId}", func(w http.ResponseWriter, req *http.Request) {
		projectID := chi.URLParam(req, "projectId")
		if s.deps.RoomHub == nil {
			http.Error(w, "room hub unavailable", http.StatusServiceUnavailable)
			return
		}
		s.deps.RoomHub.ServeWS(w, req, projectID)
	})

	if deps.Frontend != nil {
		r.NotFound(func(w http.ResponseWriter, req *http.Request) {
			if strings.HasPrefix(req.URL.Path, "/api/") || strings.HasPrefix(req.URL.Path, "/ws/") {
				http.NotFound(w, req)
				return
			}
			deps.Frontend.ServeHTTP(w, req)
		})
	}

	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

// OpenAPIJSON returns formatted OpenAPI 3.1 JSON bytes for codegen.
func (s *Server) OpenAPIJSON() ([]byte, error) {
	return json.MarshalIndent(s.huma.OpenAPI(), "", "  ")
}

// CloseMPVAll closes any open external mpv monitor sessions on shutdown.
func (s *Server) CloseMPVAll(_ context.Context) {
	s.mpvMu.Lock()
	defer s.mpvMu.Unlock()
	for id, bridge := range s.mpvMap {
		_ = bridge.Close()
		delete(s.mpvMap, id)
	}
}

func coopCoepMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Embedder-Policy", "credentialless")
		next.ServeHTTP(w, r)
	})
}

func isValidProjectSubPath(rel string) bool {
	_, err := store.ValidateRelPath(rel)
	return err == nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func humaNotFound(msg string) error {
	return huma.Error404NotFound(msg)
}

func humaBadRequest(err error) error {
	if err == nil {
		return huma.Error400BadRequest("bad request")
	}
	return huma.Error400BadRequest(err.Error())
}

func humaInternal(err error) error {
	if errors.Is(err, context.Canceled) {
		return huma.Error400BadRequest("request cancelled")
	}
	return huma.Error500InternalServerError(err.Error())
}
