package config

import (
	"fmt"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/cache/memcache"
	fwconfig "github.com/ishubhamsingh2e/bourbon/framework/config"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
	"github.com/ishubhamsingh2e/bourbon/framework/storage/localfs"
)

// Settings configures the storefront database, cache, and disk upload storage.
type Settings struct {
	AppName    string `env:"APP_NAME" default:"bourbon-shop"`
	AppEnv     string `env:"APP_ENV" default:"development"`
	Host       string `env:"HTTP_HOST" default:"127.0.0.1"`
	Port       int    `env:"HTTP_PORT" default:"8081"`
	DBDSN      string `env:"DB_DSN" default:"shop.db"`
	UploadDir  string `env:"UPLOAD_DIR" default:"storage/uploads"`
	SeedOnBoot bool   `env:"SEED_ON_BOOT" default:"true"`
}

// Load parses .env and process environment configuration.
func Load() *Settings {
	var s Settings
	if err := fwconfig.LoadEnv(&s, ".env"); err != nil {
		return &Settings{
			AppName:    "bourbon-shop",
			AppEnv:     "development",
			Host:       "127.0.0.1",
			Port:       8081,
			DBDSN:      "shop.db",
			UploadDir:  "storage/uploads",
			SeedOnBoot: true,
		}
	}
	return &s
}

// Addr returns the HTTP listen address.
func (s *Settings) Addr() string {
	return fmt.Sprintf("%s:%d", s.Host, s.Port)
}

// DBDriver returns the SQLite database driver.
func (s *Settings) DBDriver() database.Driver {
	return sqlite.Config{DSN: s.DBDSN}
}

// CacheDriver returns the in-memory cache adapter driver.
func (s *Settings) CacheDriver() cache.Driver {
	return memcache.Config{CleanupInterval: time.Minute}
}

// StorageDriver returns the local disk filesystem storage driver.
func (s *Settings) StorageDriver() storage.Driver {
	return localfs.Config{RootDir: s.UploadDir, BaseURL: "/uploads"}
}
