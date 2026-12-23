package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/ai"
	"github.com/dubdesk/dubdesk-studio/backend/internal/api"
	"github.com/dubdesk/dubdesk-studio/backend/internal/audio"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
	"github.com/dubdesk/dubdesk-studio/backend/internal/media"
	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
	"github.com/dubdesk/dubdesk-studio/backend/internal/room"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
	"github.com/google/uuid"
)

var version = "dev"

func main() {
	defaultData := os.Getenv("DUBDESK_DATA_DIR")
	if defaultData == "" {
		defaultData = ".dubdesk-data"
	}

	var (
		addr            = flag.String("addr", "127.0.0.1:8080", "HTTP/HTTPS listen address")
		dataDir         = flag.String("data-dir", defaultData, "Directory for SQLite database and portable project folders")
		devProxy        = flag.String("dev-proxy", "", "Optional Vite dev server URL (e.g. http://localhost:5173)")
		tlsCert         = flag.String("tls-cert", "", "Path to TLS certificate PEM")
		tlsKey          = flag.String("tls-key", "", "Path to TLS private key PEM")
		selfSignedHTTPS = flag.Bool("self-signed-https", false, "Generate and use a local SAN self-signed HTTPS certificate for LAN mics")
		aiWorkerURL     = flag.String("ai-worker-url", "http://127.0.0.1:8787", "Optional local Python ai-worker base URL")
		ffmpegPath      = flag.String("ffmpeg-path", "", "Explicit path to ffmpeg binary or bin directory")
		ffprobePath     = flag.String("ffprobe-path", "", "Explicit path to ffprobe binary or bin directory")
		mpvPath         = flag.String("mpv-path", "", "Explicit path to mpv binary")
		openUI          = flag.Bool("open", false, "Open DubDesk Studio UI automatically in the default browser")
		lanMode         = flag.Bool("lan", false, "Bind on 0.0.0.0 so devices in the local network can connect")
		dumpOpenAPI     = flag.String("dump-openapi", "", "Write OpenAPI 3.1 JSON schema to the given path and exit")
		printVersion    = flag.Bool("version", false, "Print DubDesk Studio version and exit")
	)
	flag.Parse()

	if *printVersion {
		fmt.Println(version)
		return
	}

	addrExplicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "addr" {
			addrExplicit = true
		}
	})

	// Fast path for dumping OpenAPI 3.1 schema without initializing persistent user data if requested.
	if *dumpOpenAPI != "" {
		if err := dumpSchema(*dumpOpenAPI); err != nil {
			log.Fatalf("dump openapi: %v", err)
		}
		return
	}

	listenAddr := *addr
	if *lanMode && !addrExplicit {
		listenAddr = "0.0.0.0:8080"
	}

	absDataDir, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatalf("resolve data-dir: %v", err)
	}

	if err := runMain(mainConfig{
		listenAddr:      listenAddr,
		addrExplicit:    addrExplicit,
		absDataDir:      absDataDir,
		devProxy:        *devProxy,
		tlsCert:         *tlsCert,
		tlsKey:          *tlsKey,
		selfSignedHTTPS: *selfSignedHTTPS,
		aiWorkerURL:     *aiWorkerURL,
		ffmpegPath:      *ffmpegPath,
		ffprobePath:     *ffprobePath,
		mpvPath:         *mpvPath,
		openUI:          *openUI,
	}); err != nil {
		log.Fatal(err)
	}
}

type mainConfig struct {
	listenAddr      string
	addrExplicit    bool
	absDataDir      string
	devProxy        string
	tlsCert         string
	tlsKey          string
	selfSignedHTTPS bool
	aiWorkerURL     string
	ffmpegPath      string
	ffprobePath     string
	mpvPath         string
	openUI          bool
}

func runMain(cfg mainConfig) error {
	rootCtx, cancelRoot := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelRoot()
	db, err := store.Open(rootCtx, filepath.Join(cfg.absDataDir, "dubdesk.sqlite"))
	if err != nil {
		return fmt.Errorf("open sqlite: %w", err)
	}
	defer func() { _ = db.Close() }()

	pfs, err := store.NewProjectFS(cfg.absDataDir)
	if err != nil {
		return fmt.Errorf("init project fs: %w", err)
	}

	sup := proc.NewSupervisor()
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = sup.Shutdown(sctx)
	}()

	mediaDetector := media.NewDetector(cfg.ffmpegPath, cfg.ffprobePath)
	mediaDetector.SetDataDir(cfg.absDataDir)
	resolvedFFmpeg, resolvedFFprobe := mediaDetector.ResolvePaths()
	mediaEnv := media.EnvStatus{
		FFmpegPath:  resolvedFFmpeg,
		FFprobePath: resolvedFFprobe,
		Available:   resolvedFFmpeg != "" && resolvedFFprobe != "",
		HWEncoder:   "libx264",
	}
	go func() { _ = mediaDetector.Detect(rootCtx) }()

	hub := room.NewHub(rootCtx)

	reaperWatcher, err := store.NewReaperWatcher(400*time.Millisecond, func(ev store.ReaperEvent) {
		handleReaperMasterDetected(rootCtx, db, pfs, mediaDetector.Detect(rootCtx).FFmpegPath, hub, ev)
	})
	if err == nil {
		if existingProjects, perr := db.ReadQ.ListProjects(rootCtx); perr == nil {
			for _, p := range existingProjects {
				if dir, derr := pfs.EnsureLayout(p.FolderName); derr == nil {
					_ = reaperWatcher.WatchProject(p.ID, p.FolderName, filepath.Join(dir, "reaper_watch"))
				}
			}
		}
		go func() {
			if rerr := reaperWatcher.Run(rootCtx); rerr != nil {
				log.Printf("reaper watcher stopped: %v", rerr)
			}
		}()
	}

	httpClient := newCatalogHTTPClient()
	shikiProv := providers.NewShikimori("", httpClient)
	jikanProv := providers.NewJikan("", httpClient)
	catSvc := catalog.NewService(
		catalog.NewCache(db),
		catalog.NewHostLimiter(),
		shikiProv,
		providers.NewAniLibria("", "", httpClient),
		providers.NewYummyAnimeCatalog("", httpClient),
		jikanProv,
		providers.NewCinemeta("", httpClient),
		providers.NewOpenSubtitles("", "", httpClient),
	)
	torrServeURL := providers.ResolveTorrServeURL(os.Getenv("DUBDESK_TORRSERVE_URL"))
	consumetURL := providers.ResolveConsumetURL(os.Getenv("DUBDESK_CONSUMET_URL"))
	metaCache := providers.NewMetadataCache()
	videoDisc := providers.NewVideoDiscoveryService(httpClient, "", mediaEnv.FFprobePath)
	videoDisc.TorrServeURL = torrServeURL
	videoDisc.ConsumetURL = consumetURL
	audioDisc := providers.NewAudioDiscoveryService(httpClient, videoDisc)
	charSearch := providers.NewCharacterSearchService(httpClient)
	charSearch.SetMetadataCache(metaCache)
	detEnrich := providers.NewDetailsEnrichmentService(httpClient, "", "", "")
	detEnrich.SetMetadataCache(metaCache)
	subDisc := providers.NewSubtitleDiscoveryService(httpClient)
	catSvc.SetVideoDiscoverer(videoDisc)
	catSvc.SetAudioDiscoverer(audioDisc)
	catSvc.SetCharacterSearcher(charSearch)
	catSvc.SetDetailsEnricher(detEnrich)
	catSvc.SetBestSubtitlesFetcher(subDisc)
	catSvc.SetSubtitleExtraSearcher(subDisc)
	catSvc.SetSeasonalRecommender(providers.NewSeasonalRecommender(shikiProv, jikanProv))

	if extProvs, perr := providers.LoadManifestProviders(filepath.Join(cfg.absDataDir, "providers"), httpClient); perr == nil {
		for _, p := range extProvs {
			catSvc.RegisterProvider(p)
		}
	}

	frontendHandler, err := buildFrontendHandler(cfg.devProxy)
	if err != nil {
		return fmt.Errorf("init frontend handler: %w", err)
	}

	certFile, keyFile := cfg.tlsCert, cfg.tlsKey
	if cfg.selfSignedHTTPS && (certFile == "" || keyFile == "") {
		certFile, keyFile, err = ensureSelfSignedCert(filepath.Join(cfg.absDataDir, "certs"))
		if err != nil {
			return fmt.Errorf("generate self-signed cert: %w", err)
		}
	}
	tlsEnabled := certFile != "" && keyFile != ""
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}

	ln, actualAddr, err := listenWithFallback(rootCtx, cfg.listenAddr, !cfg.addrExplicit)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.listenAddr, err)
	}
	defer func() { _ = ln.Close() }()

	localURL := formatLocalURL(scheme, actualAddr)
	lanURLs := collectLANURLs(scheme, actualAddr)

	hlsMgr := media.NewHLSManager(sup, mediaEnv.FFmpegPath)
	hlsMgr.SetFFmpegPathResolver(mediaDetector.FFmpegPath)

	renderQ := media.NewRenderQueue(sup, mediaEnv.FFmpegPath)
	renderQ.SetFFmpegPathResolver(mediaDetector.FFmpegPath)

	chunkStore := audio.NewDiskChunkStore(pfs, mediaEnv.FFmpegPath)
	chunkStore.FFmpegPathFn = mediaDetector.FFmpegPath

	srv := api.NewServer(api.Dependencies{
		Version:       version,
		DataDir:       cfg.absDataDir,
		ListenAddr:    actualAddr,
		LANURLs:       lanURLs,
		TLSEnabled:    tlsEnabled,
		MPVPath:       cfg.mpvPath,
		TorrServeURL:  torrServeURL,
		DB:            db,
		ProjectFS:     pfs,
		ReaperWatcher: reaperWatcher,
		Supervisor:    sup,
		MediaEnv:      mediaDetector,
		HLS:           hlsMgr,
		RenderQueue:   renderQ,
		Chunks:        chunkStore,
		Catalog:       catSvc,
		AI:            ai.NewClient(cfg.aiWorkerURL),
		RoomHub:       hub,
		Frontend:      frontendHandler,
	})
	defer srv.CloseMPVAll(context.Background())

	httpServer := &http.Server{
		Addr:              actualAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	printStartupBanner(localURL, lanURLs, actualAddr, cfg.absDataDir, mediaEnv)

	errCh := make(chan error, 1)
	go func() {
		if tlsEnabled {
			errCh <- httpServer.ServeTLS(ln, certFile, keyFile)
		} else {
			errCh <- httpServer.Serve(ln)
		}
	}()

	if cfg.openUI {
		go func() {
			time.Sleep(150 * time.Millisecond)
			if berr := openBrowser(rootCtx, localURL); berr != nil {
				log.Printf("open browser skipped: %v", berr)
			}
		}()
	}

	select {
	case <-rootCtx.Done():
		log.Printf("shutting down DubDesk Studio...")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
	case serveErr := <-errCh:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return fmt.Errorf("server error: %w", serveErr)
		}
	}
	return nil
}

func newCatalogHTTPClient() *http.Client {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.MaxIdleConns = 128
	tr.MaxIdleConnsPerHost = 16
	tr.MaxConnsPerHost = 24
	tr.IdleConnTimeout = 90 * time.Second
	tr.TLSHandshakeTimeout = 5 * time.Second
	tr.ForceAttemptHTTP2 = true
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: tr,
	}
}

func listenWithFallback(ctx context.Context, addr string, allowFallback bool) (net.Listener, string, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err == nil || !allowFallback {
		if err != nil {
			return nil, "", err
		}
		return ln, ln.Addr().String(), nil
	}

	host, _, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		host = "127.0.0.1"
	}
	for port := 8081; port <= 8090; port++ {
		candidate := net.JoinHostPort(host, strconv.Itoa(port))
		if ln2, err2 := lc.Listen(ctx, "tcp", candidate); err2 == nil {
			log.Printf("port %s busy, switched to %s", addr, ln2.Addr().String())
			return ln2, ln2.Addr().String(), nil
		}
	}
	return nil, "", err
}

func formatLocalURL(scheme, actualAddr string) string {
	host, port, err := net.SplitHostPort(actualAddr)
	if err != nil {
		return scheme + "://" + actualAddr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(host, port))
}

func collectLANURLs(scheme, actualAddr string) []string {
	host, port, err := net.SplitHostPort(actualAddr)
	if err != nil {
		return []string{}
	}
	if host != "" && host != "0.0.0.0" && host != "::" {
		ip := net.ParseIP(host)
		if ip == nil || ip.IsLoopback() {
			return []string{}
		}
		return []string{fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(host, port))}
	}

	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return []string{}
	}
	seen := make(map[string]struct{})
	var urls []string
	for _, a := range ifaces {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() {
			continue
		}
		v4 := ipNet.IP.To4()
		if v4 == nil {
			continue
		}
		u := fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(v4.String(), port))
		if _, exists := seen[u]; !exists {
			seen[u] = struct{}{}
			urls = append(urls, u)
		}
	}
	if urls == nil {
		return []string{}
	}
	return urls
}

func printStartupBanner(localURL string, lanURLs []string, actualAddr, dataDir string, mediaEnv media.EnvStatus) {
	log.Printf("DubDesk Studio hub ready")
	log.Printf("  Local URL : %s", localURL)
	if len(lanURLs) > 0 {
		log.Printf("  LAN URL   : %s", strings.Join(lanURLs, " , "))
	} else {
		log.Printf("  LAN URL   : disabled (listening on %s; pass --lan to share in local network)", actualAddr)
	}
	if mediaEnv.Available {
		log.Printf("  FFmpeg    : %s (%s, source=%s)", mediaEnv.FFmpegPath, mediaEnv.HWEncoder, mediaEnv.Source)
	} else {
		log.Printf("  FFmpeg    : not found (%s)", mediaEnv.InstallHint)
	}
	log.Printf("  Data dir  : %s", dataDir)
}

func openBrowser(ctx context.Context, rawURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", rawURL)
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", rawURL)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", rawURL)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func dumpSchema(outPath string) error {
	srv := api.NewServer(api.Dependencies{Version: version})
	raw, err := srv.OpenAPIJSON()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	return store.AtomicWriteFile(outPath, append(raw, '\n'), 0o644)
}

func handleReaperMasterDetected(ctx context.Context, db *store.DB, pfs *store.ProjectFS, ffmpegPath string, hub *room.Hub, ev store.ReaperEvent) {
	var durMs int64
	peaksRel := ""
	if strings.HasSuffix(strings.ToLower(ev.FullPath), ".wav") {
		if pd, dms, err := audio.ComputePeaksFromWAVFile(ev.FullPath); err == nil && pd.SampleRate > 0 {
			durMs = dms
			peaksRel = filepath.ToSlash(filepath.Join("peaks", "daw_"+uuid.NewString()[:6]+".peaks"))
			if peaksFull, perr := pfs.Resolve(ev.FolderName, peaksRel); perr == nil {
				if pb, err := audio.EncodePeaks(pd); err == nil {
					_ = store.AtomicWriteFile(peaksFull, pb, 0o644)
				}
			}
		}
	}
	_ = ffmpegPath

	tr, err := db.WriteQ.CreateAudioTrack(ctx, sqlc.CreateAudioTrackParams{
		ID:           "daw-" + uuid.NewString()[:8],
		ProjectID:    ev.ProjectID,
		ActorID:      sql.NullString{},
		Source:       "daw_master",
		Name:         "DAW Master · " + filepath.Base(ev.RelPath),
		WavRelPath:   ev.RelPath,
		PeaksRelPath: peaksRel,
		StartMs:      0,
		OffsetMs:     0,
		Volume:       1.0,
		ColorHex:     "#10B981",
		DurationMs:   durMs,
		CreatedAt:    time.Now().UnixMilli(),
	})
	if err != nil {
		return
	}
	if hub != nil {
		hub.BroadcastEvent(ev.ProjectID, "master_detected", map[string]any{
			"track_id":   tr.ID,
			"rel_path":   ev.RelPath,
			"name":       tr.Name,
			"size_bytes": ev.SizeBytes,
		})
	}
	fmt.Printf("reaper_watch imported %s for project %s\n", ev.RelPath, ev.ProjectID)
}
