package fasthttp_test

import (
	"net/http"
	"strings"
	"testing"

	fasthttpadapter "github.com/ishubhamsingh2e/bourbon/adapters/fasthttp"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/valyala/fasthttp"
)

func TestFastHTTPDriverRegistrationAndDispatch(t *testing.T) {
	drv, err := core.OpenHTTPDriver("fasthttp", core.ServerConfig{Addr: ":0"})
	if err != nil {
		t.Fatalf("OpenHTTPDriver(fasthttp) failed: %v", err)
	}
	if drv == nil {
		t.Fatal("expected non-nil HTTPDriver")
	}

	app := core.New(core.WithHTTPDriver(drv))
	app.Router().Handle("/users/{id}", func(c *core.Context) error {
		if _, ok := fasthttpadapter.FastCtxFromContext(c); !ok {
			t.Fatal("expected FastCtxFromContext to return true")
		}
		return c.JSON(http.StatusOK, map[string]string{
			"id":     c.Param("id"),
			"cookie": c.Cookie("sid"),
		})
	})

	var fctx fasthttp.RequestCtx
	fctx.Request.Header.SetMethod(http.MethodGet)
	fctx.Request.SetRequestURI("/users/42")
	fctx.Request.Header.SetCookie("sid", "abc")

	fasthttpadapter.AppHandler(app)(&fctx)
	if fctx.Response.StatusCode() != http.StatusOK {
		t.Fatalf("expected 200, got %d", fctx.Response.StatusCode())
	}
	body := string(fctx.Response.Body())
	if !strings.Contains(body, `"id":"42"`) || !strings.Contains(body, `"cookie":"abc"`) {
		t.Fatalf("unexpected body: %s", body)
	}
}

func TestFastHTTPDriverAutoSelectionWithoutManualOption(t *testing.T) {
	app := core.New()
	srv, err := app.Server()
	if err != nil {
		t.Fatalf("app.Server() failed: %v", err)
	}
	if _, ok := srv.(*fasthttpadapter.Server); !ok {
		t.Fatalf("expected auto-selected *fasthttp.Server when adapter is imported, got %T", srv)
	}
}
