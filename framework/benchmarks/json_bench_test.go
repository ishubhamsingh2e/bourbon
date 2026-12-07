package benchmarks

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/validation"
)

type BenchmarkPayload struct {
	ID       string   `json:"id"`
	Email    string   `json:"email"`
	Name     string   `json:"name"`
	Age      int      `json:"age"`
	Roles    []string `json:"roles"`
	IsActive bool     `json:"is_active"`
}

func BenchmarkJSONBindingAndResponse(b *testing.B) {
	payload := []byte(`{"id":"usr_100","email":"benchmark@example.com","name":"Gopher Benchmark","age":30,"roles":["admin","developer"],"is_active":true}`)

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/api/bench", bytes.NewReader(payload))
		rec := httptest.NewRecorder()
		c := core.NewContext(rec, req)

		var p BenchmarkPayload
		if err := c.BindJSON(&p); err != nil {
			b.Fatal(err)
		}

		_ = c.JSON(http.StatusOK, p)
	}
}

func BenchmarkValidationExecution(b *testing.B) {
	validator := validation.New().
		Field("email", validation.Required(), validation.Email()).
		Field("name", validation.Required(), validation.Min(2)).
		Field("age", validation.Required(), validation.Min(18))

	data := map[string]any{
		"email": "test@example.com",
		"name":  "Alice",
		"age":   25,
	}

	ctx := context.Background()

	b.ReportAllocs()

	for b.Loop() {
		if err := validator.ValidateMap(ctx, data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProblemDetailsSerialization(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		prob := &core.ProblemDetail{
			Type:     "https://bourbon.dev/errors/validation-failed",
			Title:    "Validation Failed",
			Status:   http.StatusUnprocessableEntity,
			Detail:   "Request body contains invalid arguments",
			Instance: "/api/v1/users",
		}
		prob.InvalidParams = []core.InvalidParam{
			{Field: "email", Tag: "email", Message: "Invalid email format"},
			{Field: "age", Tag: "min", Message: "Must be at least 18"},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users", nil)
		rec := httptest.NewRecorder()
		c := core.NewContext(rec, req)
		_ = c.JSON(http.StatusUnprocessableEntity, prob)
	}
}
