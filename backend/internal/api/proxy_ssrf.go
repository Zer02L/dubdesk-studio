package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog/providers"
)

const proxyBrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"

var allowedImageHosts = []string{
	"shikimori.io",
	"shikimori.one",
	"desu.shikimori.one",
	"dere.shikimori.one",
	"anilibria.top",
	"static.anilibria.top",
	"anilibria.tv",
	"cdn.myanimelist.net",
	"images.metahub.space",
	"s4.anilist.co",
	"cdn.anidb.net",
	"cdn-eu.anidb.net",
	"img.anidb.net",
	"static.tvmaze.com",
	"episodes.metahub.space",
	"yani.tv",
	"yummyanime.tv",
	"ru.yummyani.me",
	"yummyani.me",
	"commons.wikimedia.org",
	"upload.wikimedia.org",
	"media.kitsu.app",
	"media.kitsu.io",
	"kitsu.io",
	"image.tmdb.org",
	"m.media-amazon.com",
	"static.wikia.nocookie.net",
	"cdn.donmai.us",
	"danbooru.donmai.us",
	"safebooru.org",
}

var allowedMediaHosts = []string{
	"commons.wikimedia.org",
	"upload.wikimedia.org",
	"cache.libria.fun",
	"anilibria.top",
	"rutube.ru",
	"firsts3.ru",
	"cdnjoyka.ru",
	"incvideo1.online",
	"animejoya.ru",
	"animejoy.su",
	"ajsub.ru",
	"ajsubs.ru",
	"otakujoy.fun",
	"animejoy.ru",
	"solodcdn.com",
	"kodik-cdn.com",
	"kodik-storage.com",
	"yummyanime.tv",
	"old.yummyani.me",
	"ru.yummyani.me",
	"yummyani.me",
	"aksor.tv",
	"tut-video.net",
	"anisub.watchflix.tech",
	"watchflix.tech",
	"anisub.tv",
	"rtbcdn.ru",
	"jutsu.tv",
	"interkh.com",
	"stravers.live",
	"datavex.ws",
	"obrut.show",
	"kurolesya.link",
	"fbphdplay.top",
	"fbcdnplayer.com",
}

func validatedMediaCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 6 {
		return errors.New("too many redirects")
	}
	_, err := validateAllowedMediaURL(req.URL.String())
	return err
}

func newValidatedRedirectClient(timeout time.Duration, validator func(string) (*url.URL, error)) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			_, err := validator(req.URL.String())
			return err
		},
	}
}

func newTunedHTTPTransport(responseHeaderTimeout time.Duration) *http.Transport {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	if responseHeaderTimeout > 0 {
		tr.ResponseHeaderTimeout = responseHeaderTimeout
	}
	tr.MaxIdleConns = 128
	tr.MaxIdleConnsPerHost = 16
	tr.IdleConnTimeout = 90 * time.Second
	tr.ForceAttemptHTTP2 = true
	return tr
}

func newMediaStreamClient() *http.Client {
	return &http.Client{
		Transport:     newTunedHTTPTransport(15 * time.Second),
		CheckRedirect: validatedMediaCheckRedirect,
	}
}

func newImageProxyClient() *http.Client {
	return &http.Client{
		Timeout:   8 * time.Second,
		Transport: newTunedHTTPTransport(6 * time.Second),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			_, verr := validateProxyURL(req.URL.String())
			return verr
		},
	}
}

func newSubtitleDownloadClient() *http.Client {
	return &http.Client{
		Timeout:   12 * time.Second,
		Transport: newTunedHTTPTransport(8 * time.Second),
	}
}

func resolveValidatedMediaURL(ctx context.Context, parsed *url.URL) (string, error) {
	noRedirectClient := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	current := parsed
	for hop := 0; hop < 6; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, current.String(), nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", proxyBrowserUserAgent)
		resp, err := noRedirectClient.Do(req)
		if err != nil {
			return "", err
		}
		status := resp.StatusCode
		loc := resp.Header.Get("Location")
		_ = resp.Body.Close()

		if status == http.StatusMethodNotAllowed || status == http.StatusForbidden {
			return current.String(), nil
		}
		if status >= 300 && status < 400 && loc != "" {
			nextRef, err := url.Parse(loc)
			if err != nil {
				return "", err
			}
			nextAbs := current.ResolveReference(nextRef)
			validated, verr := validateAllowedMediaURL(nextAbs.String())
			if verr != nil {
				return "", verr
			}
			current = validated
			continue
		}
		return current.String(), nil
	}
	return "", errors.New("too many media redirects")
}

func validateHTTPSHostAllowlist(rawURL string, allowlist []string, label string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("proxy only allows https URLs")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, errors.New("missing host")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, errors.New("private host targets are forbidden")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, errors.New("private IP targets are forbidden")
		}
	}
	for _, allowed := range allowlist {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return u, nil
		}
	}
	return nil, errors.New(label + " host not in allowlist")
}

func validateProxyURL(rawURL string) (*url.URL, error) {
	return validateHTTPSHostAllowlist(rawURL, allowedImageHosts, "image")
}

func validateAllowedMediaURL(rawURL string) (*url.URL, error) {
	if u, err := validateHTTPSHostAllowlist(rawURL, allowedMediaHosts, "media"); err == nil {
		return u, nil
	}
	return validateHTTPSHostAllowlist(rawURL, providers.AnimeJoyMirrorHosts(), "media")
}

func deriveMediaReferer(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	switch {
	case h == "anisub.watchflix.tech" || strings.HasSuffix(h, ".watchflix.tech") || h == "anisub.tv" || strings.HasSuffix(h, ".anisub.tv"):
		return "https://anisub.tv/"
	case h == "solodcdn.com" || strings.HasSuffix(h, ".solodcdn.com") || h == "kodik-cdn.com" || strings.HasSuffix(h, ".kodik-cdn.com") || h == "kodik-storage.com" || strings.HasSuffix(h, ".kodik-storage.com"):
		return "https://kodikplayer.com/"
	case h == "cdnjoyka.ru" || strings.HasSuffix(h, ".cdnjoyka.ru") || h == "incvideo1.online" || strings.HasSuffix(h, ".incvideo1.online"):
		return "https://otakujoy.fun/"
	case isAnimeJoyMirrorHost(h):
		return "https://" + h + "/"
	case h == "rutube.ru" || strings.HasSuffix(h, ".rutube.ru") || h == "rtbcdn.ru" || strings.HasSuffix(h, ".rtbcdn.ru"):
		return "https://rutube.ru/"
	case h == "tut-video.net" || strings.HasSuffix(h, ".tut-video.net") || h == "aksor.tv" || strings.HasSuffix(h, ".aksor.tv"):
		return "https://player.aksor.tv/"
	case h == "ru.yummyani.me" || h == "yummyani.me" || strings.HasSuffix(h, ".yummyani.me"):
		return "https://ru.yummyani.me/"
	case h == "interkh.com" || strings.HasSuffix(h, ".interkh.com"):
		return "https://api.datavex.ws/"
	case h == "stravers.live" || strings.HasSuffix(h, ".stravers.live") || h == "datavex.ws" || strings.HasSuffix(h, ".datavex.ws") ||
		h == "obrut.show" || strings.HasSuffix(h, ".obrut.show") || h == "kurolesya.link" || strings.HasSuffix(h, ".kurolesya.link"):
		return "https://fbphdplay.top/"
	default:
		return ""
	}
}

func isAnimeJoyMirrorHost(host string) bool {
	for _, mirror := range providers.AnimeJoyMirrorHosts() {
		if host == mirror || strings.HasSuffix(host, "."+mirror) {
			return true
		}
	}
	return host == "animejoy.ru" || host == "animejoya.ru" || host == "animejoy.su" || host == "ajsub.ru" || host == "ajsubs.ru"
}
