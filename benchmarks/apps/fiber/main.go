package main

import (
	"log"

	"github.com/gofiber/fiber/v2"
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
	app := fiber.New()
	app.Get("/api/user", func(c *fiber.Ctx) error {
		return c.JSON(staticUser)
	})
	log.Fatal(app.Listen(":8080"))
}
