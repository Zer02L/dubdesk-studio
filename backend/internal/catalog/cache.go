package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/store"
	"github.com/dubdesk/dubdesk-studio/backend/internal/store/sqlc"
)

// Cache provides persistent SQLite TTL caching over the catalog_cache table.
type Cache struct {
	db *store.DB
}

// NewCache creates a SQLite catalog cache (db may be nil in unit tests).
func NewCache(db *store.DB) *Cache {
	return &Cache{db: db}
}

// Get retrieves and unmarshals a non-expired JSON entry from catalog_cache.
func (c *Cache) Get(ctx context.Context, key string, dst any) bool {
	if c == nil || c.db == nil {
		return false
	}
	now := time.Now().UnixMilli()
	row, err := c.db.ReadQ.GetCatalogCache(ctx, sqlc.GetCatalogCacheParams{
		CacheKey:  key,
		ExpiresAt: now,
	})
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return false
		}
		return false
	}
	return json.Unmarshal([]byte(row.PayloadJson), dst) == nil
}

// Set marshals value and stores it in catalog_cache until now + ttl.
func (c *Cache) Set(ctx context.Context, key, provider string, value any, ttl time.Duration) {
	if c == nil || c.db == nil || ttl <= 0 {
		return
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return
	}
	_ = c.db.WriteQ.UpsertCatalogCache(ctx, sqlc.UpsertCatalogCacheParams{
		CacheKey:    key,
		Provider:    provider,
		PayloadJson: string(payload),
		ExpiresAt:   time.Now().Add(ttl).UnixMilli(),
	})
}
