package testutil

import (
	"net/http"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

type UserPayload struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (u *UserPayload) Validate() error {
	if u.Name == "" {
		return core.NewValidationError("/api/v1/users", []core.InvalidParam{
			{Field: "name", Tag: "required", Message: "Name cannot be empty"},
		})
	}
	return nil
}

func TestEndToEndIntegration(t *testing.T) {
	testApp := NewTestApp(t)
	a := testApp.App

	a.Use(router.RequestID())
	a.Use(router.CORS())
	a.Use(router.Recovery())

	a.Router().Handle("/ping", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "pong"})
	})

	a.Router().Prefix("/api/v1", func(v core.Router[core.HandlerFunc]) {
		v.Handle("/users", router.Methods(router.MethodHandlers{
			Post: func(c *core.Context) error {
				var payload UserPayload
				if err := c.BindJSON(&payload); err != nil {
					return err
				}
				return c.JSON(http.StatusCreated, map[string]any{
					"id":    101,
					"name":  payload.Name,
					"email": payload.Email,
				})
			},
		}))
	})

	client := testApp.Client()

	client.Get("/ping").
		AssertStatus(http.StatusOK).
		AssertHeaderNotEmpty("X-Request-ID").
		AssertJSONPath("status", "pong")

	client.PostJSON("/api/v1/users", UserPayload{Name: "Alice", Email: "alice@example.com"}).
		AssertStatus(http.StatusCreated).
		AssertJSONPath("id", 101).
		AssertJSONPath("name", "Alice")

	client.PostJSON("/api/v1/users", UserPayload{Name: "", Email: "bad@example.com"}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("title", "Validation Failed")
}
