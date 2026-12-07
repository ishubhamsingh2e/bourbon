package main

import (
	"bytes"
	"context"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"ecommerce/config"
	"ecommerce/db/migrations"
	"ecommerce/db/seeds"
	"ecommerce/internal/platform"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func setupShopApp(t *testing.T) (*core.App, *platform.Container, *config.Settings) {
	t.Helper()
	tmpDir := t.TempDir()
	cfg := &config.Settings{
		AppName:    "test-shop",
		Host:       "127.0.0.1",
		Port:       0,
		DBDSN:      filepath.Join(tmpDir, "shop.db"),
		UploadDir:  filepath.Join(tmpDir, "uploads"),
		SeedOnBoot: true,
	}

	plat, err := platform.NewContainer(cfg)
	if err != nil {
		t.Fatalf("NewContainer failed: %v", err)
	}
	t.Cleanup(func() { _ = plat.Shutdown(context.Background()) })

	ctx := database.WithDB(context.Background(), plat.DB)
	if err := migrator.NewGoRunner(plat.DB, nil, migrations.All()...).Migrate(ctx); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if err := seeds.SeedStore(ctx, plat.Hasher); err != nil {
		t.Fatalf("SeedStore failed: %v", err)
	}

	app, err := buildApp(cfg, plat, slog.Default())
	if err != nil {
		t.Fatalf("buildApp failed: %v", err)
	}
	return app, plat, cfg
}

func execShopReq(app *core.App, method, target string, body []byte, contentType string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, ck := range cookies {
		if ck != nil {
			req.AddCookie(ck)
		}
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func loginAndGetCookies(t *testing.T, app *core.App, email, password string) []*http.Cookie {
	t.Helper()
	form := url.Values{"email": {email}, "password": {password}}
	res := execShopReq(app, http.MethodPost, "/login", []byte(form.Encode()), "application/x-www-form-urlencoded")
	if res.Code != http.StatusSeeOther {
		t.Fatalf("login for %s failed: status=%d body=%s", email, res.Code, res.Body.String())
	}
	cookies := res.Result().Cookies()
	var found bool
	for _, ck := range cookies {
		if ck.Name == "bourbon_auth" && ck.Value != "" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing bourbon_auth cookie for %s", email)
	}
	return cookies
}

func TestEcommerceAuthCacheDiskStorageAndCheckout(t *testing.T) {
	app, _, cfg := setupShopApp(t)

	w1 := execShopReq(app, http.MethodGet, "/", nil, "")
	if w1.Code != http.StatusOK || w1.Header().Get("X-Cache") != "MISS" || !strings.Contains(w1.Body.String(), "Ceramic Mug") {
		t.Fatalf("unexpected first catalog response: code=%d cache=%s", w1.Code, w1.Header().Get("X-Cache"))
	}

	w2 := execShopReq(app, http.MethodGet, "/", nil, "")
	if w2.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("expected X-Cache HIT on second request, got %q", w2.Header().Get("X-Cache"))
	}

	custCookies := loginAndGetCookies(t, app, "buyer@shop.local", "customer1234")
	admDenyRes := execShopReq(app, http.MethodGet, "/admin/products", nil, "", custCookies...)
	if admDenyRes.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for customer accessing admin route, got %d", admDenyRes.Code)
	}

	adminCookies := loginAndGetCookies(t, app, "admin@shop.local", "admin1234")

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("name", "Field Bottle")
	_ = mw.WriteField("description", "Insulated metal bottle")
	_ = mw.WriteField("category", "accessories")
	_ = mw.WriteField("price_cents", "3200")
	_ = mw.WriteField("stock", "8")
	fw, _ := mw.CreateFormFile("image", "bottle.png")
	_, _ = fw.Write([]byte("fake-png-bytes"))
	_ = mw.Close()

	upRes := execShopReq(app, http.MethodPost, "/admin/products", body.Bytes(), mw.FormDataContentType(), adminCookies...)
	if upRes.Code != http.StatusSeeOther {
		t.Fatalf("admin create product failed: %d %s", upRes.Code, upRes.Body.String())
	}

	w3 := execShopReq(app, http.MethodGet, "/", nil, "")
	if w3.Header().Get("X-Cache") != "MISS" || !strings.Contains(w3.Body.String(), "Field Bottle") {
		t.Fatalf("expected invalidated MISS with Field Bottle, got cache=%s", w3.Header().Get("X-Cache"))
	}

	matches, _ := filepath.Glob(filepath.Join(cfg.UploadDir, "products", "*.png"))
	if len(matches) != 1 {
		t.Fatalf("expected 1 uploaded image on disk, got %v", matches)
	}
	imgURL := "/uploads/products/" + filepath.Base(matches[0])
	imgRes := execShopReq(app, http.MethodGet, imgURL, nil, "")
	if imgRes.Code != http.StatusOK || imgRes.Body.String() != "fake-png-bytes" {
		t.Fatalf("expected uploaded disk file at %s, got %d %q", imgURL, imgRes.Code, imgRes.Body.String())
	}

	addForm := url.Values{"product_id": {"p-mug"}, "quantity": {"2"}}
	addRes := execShopReq(app, http.MethodPost, "/cart/add", []byte(addForm.Encode()), "application/x-www-form-urlencoded", custCookies...)
	if addRes.Code != http.StatusSeeOther {
		t.Fatalf("add to cart failed: %d", addRes.Code)
	}
	cartCookies := append([]*http.Cookie{}, custCookies...)
	cartCookies = append(cartCookies, addRes.Result().Cookies()...)

	chkRes := execShopReq(app, http.MethodPost, "/checkout", nil, "", cartCookies...)
	if chkRes.Code != http.StatusSeeOther {
		t.Fatalf("checkout failed: %d %s", chkRes.Code, chkRes.Body.String())
	}

	ordRes := execShopReq(app, http.MethodGet, "/orders", nil, "", cartCookies...)
	if ordRes.Code != http.StatusOK || !strings.Contains(ordRes.Body.String(), "Ceramic Mug x 2") {
		t.Fatalf("orders page missing purchased item: %d\n%s", ordRes.Code, ordRes.Body.String())
	}
}
