package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func TestOpenAPIBuilderAndHandlers(t *testing.T) {
	builder := NewBuilder("Bourbon API", "v1.0.0", "Production API Specification")

	builder.AddRoute(http.MethodGet, "/users", "List Users", "Returns paginated list of users", map[int]string{
		200: "User list",
		401: "Unauthenticated",
	})

	builder.AddRoute(http.MethodPost, "/users", "Create User", "Creates a new user", map[int]string{
		201: "User created",
		422: "Validation error",
	})

	// 1. JSON Export
	jsonBytes, err := builder.BuildJSON()
	if err != nil {
		t.Fatalf("BuildJSON failed: %v", err)
	}

	var spec Spec
	if err := json.Unmarshal(jsonBytes, &spec); err != nil {
		t.Fatalf("Unmarshal OpenAPI failed: %v", err)
	}

	if spec.Info.Title != "Bourbon API" {
		t.Errorf("title mismatch: %s", spec.Info.Title)
	}
	if _, exists := spec.Paths["/users"]["get"]; !exists {
		t.Errorf("missing GET /users in spec")
	}
	if _, exists := spec.Paths["/users"]["post"]; !exists {
		t.Errorf("missing POST /users in spec")
	}

	// 2. Swagger UI Handler
	rec := httptest.NewRecorder()
	c := core.NewContext(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))

	_ = builder.SwaggerUIHandler("/openapi.json")(c)
	if rec.Code != http.StatusOK {
		t.Errorf("Swagger UI code = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "SwaggerUIBundle") {
		t.Errorf("Swagger UI HTML mismatch: %s", rec.Body.String())
	}

	// 3. Swagger UI escapes XSS payloads in Title and specURL
	xssBuilder := NewBuilder(`<script>alert("xss")</script>`, "1.0.0", "XSS test")
	xssRec := httptest.NewRecorder()
	xssCtx := core.NewContext(xssRec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	_ = xssBuilder.SwaggerUIHandler("/openapi.json';alert(1);//")(xssCtx)
	body := xssRec.Body.String()
	if strings.Contains(body, `<script>alert("xss")</script>`) {
		t.Fatalf("expected Title script tag to be HTML-escaped, got: %s", body)
	}
	if strings.Contains(body, `url: '/openapi.json';alert(1);//'`) {
		t.Fatalf("expected specURL quote to be JSON-escaped, got: %s", body)
	}
}

func TestOpenAPIRegisterRouterSync(t *testing.T) {
	r := router.NewHTTP()
	r.Get("/healthz", func(w http.ResponseWriter, req *http.Request) {})
	r.Route("/api/v1", func(api router.Router[http.HandlerFunc]) {
		api.Post("/auth/token", func(w http.ResponseWriter, req *http.Request) {})
	})

	b := NewBuilder("API", "1.0.0", "").
		AddRoute("POST", "/api/v1/auth/token", "Issue Token", "Custom description", map[int]string{200: "JWT"}).
		RegisterRouter(r)

	if b.spec.Paths["/healthz"]["get"].Summary != "GET /healthz" {
		t.Fatalf("expected auto-registered /healthz route, got %+v", b.spec.Paths["/healthz"])
	}
	if b.spec.Paths["/api/v1/auth/token"]["post"].Summary != "Issue Token" {
		t.Fatalf("expected custom AddRoute summary preserved, got %+v", b.spec.Paths["/api/v1/auth/token"]["post"])
	}
}
