package main

import (
	"context"
	"log"
	"net/http"

	_ "github.com/ishubhamsingh2e/bourbon/adapters/fasthttp"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

type userPayload struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Active   bool   `json:"active"`
}

var staticUser = userPayload{
	ID:       1001,
	Username: "alice_dev",
	Email:    "alice@example.com",
	Role:     "member",
	Active:   true,
}

func main() {
	app := core.New(core.WithAddr(":8080"))
	app.Router().Handle("/api/user", func(c *core.Context) error {
		return c.JSON(http.StatusOK, staticUser)
	})

	if err := app.Run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
