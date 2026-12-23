package providers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/catalog"
)

type metaCacheEntry[T any] struct {
	val       T
	expiresAt time.Time
}

type metaSFCall[T any] struct {
	done chan struct{}
	val  T
}

type metaTTLCache[T any] struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]metaCacheEntry[T]
	inflight   map[string]*metaSFCall[T]
}

func newMetaTTLCache[T any](maxEntries int) *metaTTLCache[T] {
	return &metaTTLCache[T]{
		maxEntries: maxEntries,
		entries:    make(map[string]metaCacheEntry[T]),
		inflight:   make(map[string]*metaSFCall[T]),
	}
}

func (c *metaTTLCache[T]) getOrFetch(
	ctx context.Context,
	key string,
	ttl time.Duration,
	shouldCache func(T) bool,
	fn func(context.Context) T,
) T {
	if c == nil {
		return fn(ctx)
	}
	var zero T
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && time.Now().Before(entry.expiresAt) {
		c.mu.Unlock()
		return entry.val
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.val
		case <-ctx.Done():
			return zero
		}
	}
	call := &metaSFCall[T]{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	val := fn(ctx)

	c.mu.Lock()
	if shouldCache == nil || shouldCache(val) {
		if len(c.entries) >= c.maxEntries {
			clear(c.entries)
		}
		c.entries[key] = metaCacheEntry[T]{
			val:       val,
			expiresAt: time.Now().Add(ttl),
		}
	}
	delete(c.inflight, key)
	call.val = val
	close(call.done)
	c.mu.Unlock()
	return val
}

type cachedAniListCast struct {
	title string
	chars []AniListCharacterMeta
}

// MetadataCache shares bounded TTL + singleflight caches across catalog enrichment and character search.
// All methods are nil-safe so callers without a cache fall through directly to upstream fetchers.
type MetadataCache struct {
	aniZip      *metaTTLCache[*AniZipMapping]
	anilistCast *metaTTLCache[cachedAniListCast]
	shikiRoles  *metaTTLCache[[]catalog.CatalogCharacter]
	shikiMALID  *metaTTLCache[int64]
}

// NewMetadataCache allocates a shared metadata cache with bounded entry counts.
func NewMetadataCache() *MetadataCache {
	return &MetadataCache{
		aniZip:      newMetaTTLCache[*AniZipMapping](256),
		anilistCast: newMetaTTLCache[cachedAniListCast](128),
		shikiRoles:  newMetaTTLCache[[]catalog.CatalogCharacter](128),
		shikiMALID:  newMetaTTLCache[int64](256),
	}
}

func (m *MetadataCache) ResolveAniZipMapping(ctx context.Context, client *http.Client, malID, anidbID int64) *AniZipMapping {
	if malID <= 0 && anidbID <= 0 {
		return nil
	}
	if m == nil {
		return ResolveAniZipMapping(ctx, client, malID, anidbID)
	}
	var key string
	if anidbID > 0 {
		key = fmt.Sprintf("anidb:%d", anidbID)
	} else {
		key = fmt.Sprintf("mal:%d", malID)
	}
	return m.aniZip.getOrFetch(
		ctx,
		key,
		30*time.Minute,
		func(v *AniZipMapping) bool { return v != nil },
		func(fctx context.Context) *AniZipMapping {
			return ResolveAniZipMapping(fctx, client, malID, anidbID)
		},
	)
}

func (m *MetadataCache) FetchAniListAnimeCharacters(ctx context.Context, client *http.Client, malID int64) (string, []AniListCharacterMeta) {
	if malID <= 0 {
		return "", nil
	}
	if m == nil {
		return FetchAniListAnimeCharacters(ctx, client, malID)
	}
	key := fmt.Sprintf("mal:%d", malID)
	res := m.anilistCast.getOrFetch(
		ctx,
		key,
		15*time.Minute,
		func(v cachedAniListCast) bool { return len(v.chars) > 0 },
		func(fctx context.Context) cachedAniListCast {
			t, chars := FetchAniListAnimeCharacters(fctx, client, malID)
			return cachedAniListCast{title: t, chars: chars}
		},
	)
	if len(res.chars) == 0 {
		return res.title, nil
	}
	charsCopy := make([]AniListCharacterMeta, len(res.chars))
	copy(charsCopy, res.chars)
	return res.title, charsCopy
}

func (m *MetadataCache) FetchShikimoriAnimeRoles(ctx context.Context, client *http.Client, baseURL string, malID int64) []catalog.CatalogCharacter {
	if malID <= 0 {
		return nil
	}
	if m == nil {
		return FetchShikimoriAnimeRoles(ctx, client, baseURL, malID)
	}
	key := fmt.Sprintf("%s|mal:%d", strings.TrimRight(baseURL, "/"), malID)
	res := m.shikiRoles.getOrFetch(
		ctx,
		key,
		15*time.Minute,
		func(v []catalog.CatalogCharacter) bool { return len(v) > 0 },
		func(fctx context.Context) []catalog.CatalogCharacter {
			return FetchShikimoriAnimeRoles(fctx, client, baseURL, malID)
		},
	)
	if len(res) == 0 {
		return nil
	}
	out := make([]catalog.CatalogCharacter, len(res))
	copy(out, res)
	return out
}

func (m *MetadataCache) SearchShikimoriAnimeMALID(ctx context.Context, client *http.Client, baseURL, titleEn, titleRu string) int64 {
	if strings.TrimSpace(titleEn) == "" && strings.TrimSpace(titleRu) == "" {
		return 0
	}
	if m == nil {
		return SearchShikimoriAnimeMALID(ctx, client, baseURL, titleEn, titleRu)
	}
	key := fmt.Sprintf("%s|%s|%s",
		strings.TrimRight(baseURL, "/"),
		strings.ToLower(strings.TrimSpace(titleEn)),
		strings.ToLower(strings.TrimSpace(titleRu)),
	)
	return m.shikiMALID.getOrFetch(
		ctx,
		key,
		30*time.Minute,
		func(v int64) bool { return v > 0 },
		func(fctx context.Context) int64 {
			return SearchShikimoriAnimeMALID(fctx, client, baseURL, titleEn, titleRu)
		},
	)
}
