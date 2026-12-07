package config

import (
	"fmt"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	fwconfig "github.com/ishubhamsingh2e/bourbon/framework/config"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
)

// Settings holds application configuration loaded from environment variables and .env.
type Settings struct {
	AppName    string `env:"APP_NAME" default:"todo-ssr"`
	AppEnv     string `env:"APP_ENV" default:"development"`
	Host       string `env:"HTTP_HOST" default:"127.0.0.1"`
	Port       int    `env:"HTTP_PORT" default:"8080"`
	DBDSN      string `env:"DB_DSN" default:"todo.db"`
	SeedOnBoot bool   `env:"SEED_ON_BOOT" default:"true"`
}

// Load parses configuration from .env and process environment variables.
func Load() *Settings {
	var s Settings
	if err := fwconfig.LoadEnv(&s, ".env"); err != nil {
		return &Settings{
			AppName: "todo-ssr",
			AppEnv:  "development",
			Host:    "127.0.0.1",
			Port:    8080,
			DBDSN:   "todo.db",
		}
	}
	return &s
}

// Addr returns the HTTP listen address.
func (s *Settings) Addr() string {
	return fmt.Sprintf("%s:%d", s.Host, s.Port)
}

// DBDriver returns the configured SQLite driver.
func (s *Settings) DBDriver() database.Driver {
	return sqlite.Config{DSN: s.DBDSN}
}
