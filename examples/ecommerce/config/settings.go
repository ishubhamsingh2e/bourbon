package config

import (
	"fmt"

	fwconfig "github.com/ishubhamsingh2e/bourbon/framework/config"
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

// IsDev reports whether the application is running in development mode.
func (s *Settings) IsDev() bool {
	return s.AppEnv == "development"
}
