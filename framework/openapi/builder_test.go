package openapi

import (
	"context"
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
	r.Handle("/healthz", func(w http.ResponseWriter, req *http.Request) {})
	r.Prefix("/api/v1", func(api router.Router[http.HandlerFunc]) {
		api.Handle("/auth/token", func(w http.ResponseWriter, req *http.Request) {})
	})

	b := NewBuilder("API", "1.0.0", "").
		AddRoute("POST", "/api/v1/auth/token", "Issue Token", "Custom description", map[int]string{200: "JWT"}).
		RegisterRouter(r)

	if b.spec.Paths["/healthz"]["*"].Summary != "* /healthz" {
		t.Fatalf("expected auto-registered /healthz route, got %+v", b.spec.Paths["/healthz"])
	}
	if b.spec.Paths["/api/v1/auth/token"]["post"].Summary != "Issue Token" {
		t.Fatalf("expected custom AddRoute summary preserved, got %+v", b.spec.Paths["/api/v1/auth/token"]["post"])
	}
}

type createUserReq struct {
	Email string `json:"email" validate:"required"`
	Age   int    `json:"age"`
}

type createUserRes struct {
	ID string `json:"id"`
}

func TestOpenAPI31TypedSchemasSecurityAndCustomUI(t *testing.T) {
	app := router.NewApp()
	app.Router().Post("/users/{id}", core.Typed(func(_ context.Context, req createUserReq) (createUserRes, error) {
		return createUserRes{ID: req.Email}, nil
	}))

	b := NewBuilder("Typed API", "2.0.0", "").
		AddSecurityScheme("bearerAuth", SecurityScheme{Type: "http", Scheme: "bearer", BearerFormat: "JWT"}).
		RegisterRouter(app.Router())

	raw, err := b.BuildJSON()
	if err != nil {
		t.Fatalf("BuildJSON failed: %v", err)
	}
	var spec Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if spec.OpenAPI != "3.1.0" {
		t.Fatalf("expected OpenAPI 3.1.0, got %q", spec.OpenAPI)
	}
	op, ok := spec.Paths["/users/{id}"]["post"]
	if !ok {
		t.Fatalf("missing POST /users/{id} operation")
	}
	if len(op.Parameters) != 1 || op.Parameters[0].Name != "id" || op.Parameters[0].In != "path" {
		t.Fatalf("unexpected path parameters: %+v", op.Parameters)
	}
	if op.RequestBody == nil || op.RequestBody.Content["application/json"].Schema.Ref != "#/components/schemas/createUserReq" {
		t.Fatalf("missing RequestBody schema ref: %+v", op.RequestBody)
	}
	if op.Responses["200"].Content["application/json"].Schema.Ref != "#/components/schemas/createUserRes" {
		t.Fatalf("missing Response schema ref: %+v", op.Responses["200"])
	}
	if spec.Components == nil || spec.Components.SecuritySchemes["bearerAuth"].Scheme != "bearer" {
		t.Fatalf("missing bearerAuth security scheme: %+v", spec.Components)
	}

	rec := httptest.NewRecorder()
	c := core.NewContext(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	_ = b.SwaggerUIHandler("/openapi.json", SwaggerUIOptions{
		CSSURL: "/static/swagger-ui.css",
		JSURL:  "/static/swagger-ui-bundle.js",
	})(c)
	if !strings.Contains(rec.Body.String(), "/static/swagger-ui.css") {
		t.Fatalf("expected custom CSSURL in Swagger UI HTML: %s", rec.Body.String())
	}
}
