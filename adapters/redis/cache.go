package redis

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	goredis "github.com/redis/go-redis/v9"
)

// Cache implements cache.Cache and cache.Driver backed by Redis.
type Cache struct {
	client *Client
}

// NewCache returns a Redis-backed cache.Cache.
func NewCache(client *Client) *Cache {
	return &Cache{client: client}
}

// Open implements cache.Driver.
func (c *Cache) Open() (cache.Cache, error) {
	if c == nil || c.client == nil {
		return nil, errors.New("redis: nil client")
	}
	return c, nil
}

func (c *Cache) cacheKey(key string) string {
	return c.client.key("cache", key)
}

// Get retrieves and JSON-decodes a cached value into dst.
func (c *Cache) Get(ctx context.Context, key string, dst any) error {
	data, err := c.client.raw.Get(ctx, c.cacheKey(key)).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return cache.ErrCacheMiss
		}
		return err
	}
	return json.Unmarshal(data, dst)
}

// Set JSON-encodes and stores val under key with an optional TTL.
func (c *Cache) Set(ctx context.Context, key string, val any, ttl time.Duration) error {
	data, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return c.client.raw.Set(ctx, c.cacheKey(key), data, ttl).Err()
}

// Delete removes key from the cache.
func (c *Cache) Delete(ctx context.Context, key string) error {
	return c.client.raw.Del(ctx, c.cacheKey(key)).Err()
}

// Has reports whether key exists in the cache.
func (c *Cache) Has(ctx context.Context, key string) (bool, error) {
	n, err := c.client.raw.Exists(ctx, c.cacheKey(key)).Result()
	return n > 0, err
}

// Flush removes all keys managed by this cache prefix.
func (c *Cache) Flush(ctx context.Context) error {
	pattern := c.cacheKey("*")
	var cursor uint64
	for {
		keys, next, err := c.client.raw.Scan(ctx, cursor, pattern, 200).Result()
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if err := c.client.raw.Del(ctx, keys...).Err(); err != nil {
				return err
			}
		}
		cursor = next
		if cursor == 0 {
			return nil
		}
	}
}

// Remember returns the cached value for key or computes, stores, and returns it via fn.
func (c *Cache) Remember(ctx context.Context, key string, ttl time.Duration, dst any, fn func() (any, error)) error {
	if err := c.Get(ctx, key, dst); err == nil {
		return nil
	} else if !errors.Is(err, cache.ErrCacheMiss) {
		return err
	}

	val, err := fn()
	if err != nil {
		return err
	}
	if err := c.Set(ctx, key, val, ttl); err != nil {
		return err
	}
	data, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// Increment atomically adds value to the integer key.
func (c *Cache) Increment(ctx context.Context, key string, value int64) (int64, error) {
	return c.client.raw.IncrBy(ctx, c.cacheKey(key), value).Result()
}

// Decrement atomically subtracts value from the integer key.
func (c *Cache) Decrement(ctx context.Context, key string, value int64) (int64, error) {
	return c.client.raw.DecrBy(ctx, c.cacheKey(key), value).Result()
}
