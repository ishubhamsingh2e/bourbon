package config

import (
	"fmt"

	fwconfig "github.com/ishubhamsingh2e/bourbon/framework/config"
)

// Settings configures the realtime chat HTTP server and signing secret.
type Settings struct {
	AppName     string `env:"APP_NAME" default:"bourbon-chat"`
	AppEnv      string `env:"APP_ENV" default:"development"`
	Host        string `env:"HTTP_HOST" default:"127.0.0.1"`
	Port        int    `env:"HTTP_PORT" default:"8082"`
	ChatSecret  string `env:"CHAT_SECRET" default:"bourbon-chat-dev-secret-change-in-production"`
	FrontendDir string `env:"FRONTEND_DIR" default:"frontend/dist"`
}

// Load parses .env and process environment configuration.
func Load() *Settings {
	var s Settings
	if err := fwconfig.LoadEnv(&s, ".env"); err != nil {
		return &Settings{
			AppName:     "bourbon-chat",
			AppEnv:      "development",
			Host:        "127.0.0.1",
			Port:        8082,
			ChatSecret:  "bourbon-chat-dev-secret-change-in-production",
			FrontendDir: "frontend/dist",
		}
	}
	return &s
}

// Addr returns the HTTP listen address.
func (s *Settings) Addr() string {
	return fmt.Sprintf("%s:%d", s.Host, s.Port)
}
