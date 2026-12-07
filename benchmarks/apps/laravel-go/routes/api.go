package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Get("/user", user)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}

func user(*web.Request) *web.Response {
	return web.JSON(map[string]any{
		"id":       1001,
		"username": "alice_dev",
		"email":    "alice@example.com",
		"role":     "member",
		"active":   true,
	})
}
