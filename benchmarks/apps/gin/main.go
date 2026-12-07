package main

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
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
	r := gin.Default()
	r.GET("/api/user", func(c *gin.Context) {
		c.JSON(http.StatusOK, staticUser)
	})
	if err := r.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
