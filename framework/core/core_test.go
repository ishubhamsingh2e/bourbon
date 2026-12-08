package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

type sampleBody struct {
	Name string `json:"name" form:"name" query:"name"`
	Age  int    `json:"age" form:"age" query:"age"`
}

func (s *sampleBody) Validate() error {
	if s.Name == "" {
		return core.BadRequest("name is required")
	}
	return nil
}

func newStdReq(method, target string, body []byte, headers map[string]string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req, httptest.NewRecorder()
}

func TestContextJSONAndText(t *testing.T) {
	req, rec := newStdReq(http.MethodGet, "/test", nil, nil)
	c := core.NewContext(rec, req)

	if err := c.JSON(http.StatusOK, map[string]string{"msg": "pong"}); err != nil {
		t.Fatalf("JSON returned error: %v", err)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"msg":"pong"`) {
		t.Fatalf("unexpected response: code=%d body=%s", rec.Code, rec.Body.String())
	}

	req2, rec2 := newStdReq(http.MethodGet, "/test", nil, nil)
	c2 := core.NewContext(rec2, req2)
	if err := c2.Text(http.StatusAccepted, "hello"); err != nil {
		t.Fatalf("Text returned error: %v", err)
	}
	if rec2.Code != http.StatusAccepted || rec2.Body.String() != "hello" {
		t.Fatalf("unexpected text response: code=%d body=%s", rec2.Code, rec2.Body.String())
	}
}

func TestContextBindingAndMaxBytes(t *testing.T) {
	payload := `{"name":"Bourbon","age":2}`
	req, rec := newStdReq(http.MethodPost, "/users", []byte(payload), map[string]string{"Content-Type": "application/json"})
	c := core.NewContext(rec, req)

	var body sampleBody
	if err := c.Bind(&body); err != nil {
		t.Fatalf("Bind failed: %v", err)
	}
	if body.Name != "Bourbon" || body.Age != 2 {
		t.Fatalf("unexpected bound data: %+v", body)
	}

	app := core.New(core.WithMaxBodyBytes(10))
	app.Router().Handle("/users", func(c *core.Context) error {
		var b sampleBody
		return c.Bind(&b)
	})

	req2, rec2 := newStdReq(http.MethodPost, "/users", []byte(payload), map[string]string{"Content-Type": "application/json"})
	app.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large, got %d (%s)", rec2.Code, rec2.Body.String())
	}
}

func TestAppRoutingMiddlewareAndErrorBubbling(t *testing.T) {
	var trace []string
	app := core.New(
		core.WithErrorHandler(func(c *core.Context, err error) {
			trace = append(trace, "error_handler")
			core.DefaultErrorHandler(c, err)
		}),
	)

	app.Use(func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			trace = append(trace, "global_before")
			err := next(c)
			if err != nil {
				trace = append(trace, "global_saw_err")
			}
			return err
		}
	})

	app.Router().Prefix("/v1", func(r core.Router[core.HandlerFunc]) {
		r.Use(func(next core.HandlerFunc) core.HandlerFunc {
			return func(c *core.Context) error {
				trace = append(trace, "group")
				return next(c)
			}
		})

		r.With(func(next core.HandlerFunc) core.HandlerFunc {
			return func(c *core.Context) error {
				trace = append(trace, "endpoint")
				return next(c)
			}
		}).Handle("/greet/{name}", func(c *core.Context) error {
			if c.Param("name") == "bad" {
				return core.NotFound("user not found")
			}
			return c.JSON(http.StatusOK, map[string]string{"hello": c.Param("name")})
		})
	})

	req, rec := newStdReq(http.MethodGet, "/v1/greet/alice", nil, nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Join(trace, ",") != "global_before,group,endpoint" {
		t.Fatalf("unexpected happy path: code=%d trace=%v body=%s", rec.Code, trace, rec.Body.String())
	}

	trace = nil
	req2, rec2 := newStdReq(http.MethodGet, "/v1/greet/bad", nil, nil)
	app.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotFound || strings.Join(trace, ",") != "global_before,group,endpoint,global_saw_err,error_handler" {
		t.Fatalf("unexpected error path: code=%d trace=%v body=%s", rec2.Code, trace, rec2.Body.String())
	}
}

func TestTypedEndpoint(t *testing.T) {
	app := core.New()
	app.Router().Handle("/echo", core.Typed(func(ctx context.Context, req sampleBody) (map[string]any, error) {
		return map[string]any{"name": req.Name, "age": req.Age}, nil
	}))

	req, rec := newStdReq(http.MethodPost, "/echo", []byte(`{"name":"Go","age":15}`), map[string]string{"Content-Type": "application/json"})
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if out["name"] != "Go" {
		t.Fatalf("unexpected output: %v", out)
	}
}

func TestWrapHTTPAndProblemDetail(t *testing.T) {
	app := core.New()
	app.Router().Handle("/std", core.WrapHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("std-ok"))
	})))
	app.Router().Handle("/problem", func(c *core.Context) error {
		return core.NewValidationError(c.Path(), []core.InvalidParam{
			{Field: "email", Tag: "required", Message: "email is required"},
		})
	})

	req, rec := newStdReq(http.MethodGet, "/std", nil, nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || rec.Body.String() != "std-ok" {
		t.Fatalf("WrapHTTP failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	req2, rec2 := newStdReq(http.MethodGet, "/problem", nil, nil)
	app.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnprocessableEntity || !strings.Contains(rec2.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("ProblemDetail failed: code=%d ct=%s body=%s", rec2.Code, rec2.Header().Get("Content-Type"), rec2.Body.String())
	}
}

type mockLifecycle struct {
	events *[]string
	name   string
}

func (m *mockLifecycle) Start(ctx context.Context) error {
	*m.events = append(*m.events, "start:"+m.name)
	return nil
}

func (m *mockLifecycle) Shutdown(ctx context.Context) error {
	*m.events = append(*m.events, "stop:"+m.name)
	return nil
}

func TestAppLifecycleRunAndShutdownOrder(t *testing.T) {
	var events []string
	ctx, cancel := context.WithCancel(context.Background())

	app := core.New(
		core.WithAddr("127.0.0.1:0"),
		core.WithLifecycle(
			&mockLifecycle{events: &events, name: "db"},
			&mockLifecycle{events: &events, name: "worker"},
		),
	)

	cancel()
	err := app.Run(ctx)
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Run failed: %v", err)
	}

	if strings.Join(events, ",") != "start:db,start:worker,stop:worker,stop:db" {
		t.Fatalf("unexpected lifecycle order: %v", events)
	}
}

func TestWithStandardErrorsMapping(t *testing.T) {
	sentinel := errors.New("record missing")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	app := core.New(core.WithStandardErrors(log, core.ErrorMapping{Target: sentinel, Status: http.StatusNotFound}))
	app.Router().Handle("/missing", func(c *core.Context) error {
		return sentinel
	})

	req, rec := newStdReq(http.MethodGet, "/missing", nil, nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "record missing") {
		t.Fatalf("expected mapped 404 response, got %d: %s", rec.Code, rec.Body.String())
	}
	_ = bytes.Buffer{}
}

func TestMiddlewareHelperAndNilPassThrough(t *testing.T) {
	requireHeader := func(name string) core.HTTPMiddleware {
		return core.Middleware(func(c *core.Context, next core.HandlerFunc) error {
			if c.Header(name) == "" {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "missing header"})
			}
			c.SetHeader("X-Checked", "1")
			return next(c)
		})
	}

	app := core.New()
	app.Use(core.Middleware(nil), requireHeader("X-Api-Key"))
	app.Router().Handle("/ping", func(c *core.Context) error {
		return c.Text(http.StatusOK, "pong")
	})

	req, rec := newStdReq(http.MethodGet, "/ping", nil, nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when header missing, got %d", rec.Code)
	}

	req2, rec2 := newStdReq(http.MethodGet, "/ping", nil, map[string]string{"X-Api-Key": "secret"})
	app.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || rec2.Body.String() != "pong" || rec2.Header().Get("X-Checked") != "1" {
		t.Fatalf("unexpected authorized response: code=%d body=%q header=%q", rec2.Code, rec2.Body.String(), rec2.Header().Get("X-Checked"))
	}
}
