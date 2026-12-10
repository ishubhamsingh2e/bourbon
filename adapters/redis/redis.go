// Package redis provides Redis-backed adapters for Bourbon cache, session, and job queue contracts.
package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Config configures a Redis client connection.
type Config struct {
	URL          string
	Addr         string
	Password     string
	DB           int
	KeyPrefix    string
	DialTimeout  time.Duration
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
}

// Client wraps a go-redis client with an optional key prefix.
type Client struct {
	raw    *goredis.Client
	prefix string
}

// Open connects to Redis using cfg and verifies connectivity with Ping.
func Open(cfg Config) (*Client, error) {
	var opts *goredis.Options
	if cfg.URL != "" {
		parsed, err := goredis.ParseURL(cfg.URL)
		if err != nil {
			return nil, fmt.Errorf("redis: invalid url: %w", err)
		}
		opts = parsed
	} else {
		addr := cfg.Addr
		if addr == "" {
			addr = "127.0.0.1:6379"
		}
		opts = &goredis.Options{
			Addr:     addr,
			Password: cfg.Password,
			DB:       cfg.DB,
		}
	}

	if cfg.DialTimeout > 0 {
		opts.DialTimeout = cfg.DialTimeout
	}
	if cfg.ReadTimeout > 0 {
		opts.ReadTimeout = cfg.ReadTimeout
	}
	if cfg.WriteTimeout > 0 {
		opts.WriteTimeout = cfg.WriteTimeout
	}

	raw := goredis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := raw.Ping(ctx).Err(); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("redis: ping failed: %w", err)
	}

	return &Client{raw: raw, prefix: cfg.KeyPrefix}, nil
}

// New wraps an existing go-redis client.
func New(raw *goredis.Client, keyPrefix string) (*Client, error) {
	if raw == nil {
		return nil, errors.New("redis: nil client")
	}
	return &Client{raw: raw, prefix: keyPrefix}, nil
}

// Raw returns the underlying go-redis client.
func (c *Client) Raw() *goredis.Client {
	return c.raw
}

// Close closes the underlying Redis connection pool.
func (c *Client) Close() error {
	if c == nil || c.raw == nil {
		return nil
	}
	return c.raw.Close()
}

func (c *Client) key(parts ...string) string {
	k := ""
	if c.prefix != "" {
		k = c.prefix + ":"
	}
	for i, p := range parts {
		if i > 0 {
			k += ":"
		}
		k += p
	}
	return k
}
