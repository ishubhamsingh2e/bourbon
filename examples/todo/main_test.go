package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"todo/config"
	"todo/db/migrations"
	"todo/db/seeds"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func execTodoReq(app *core.App, method, target string, body []byte, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func setupTodoTestApp(t *testing.T) (*core.App, database.DB) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{DSN: ":memory:"})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := database.WithDB(context.Background(), db)
	if err := migrator.NewGoRunner(db, nil, migrations.All()...).Migrate(ctx); err != nil {
		t.Fatalf("migrator failed: %v", err)
	}
	if _, err := seeds.SeedTodos(ctx, false); err != nil {
		t.Fatalf("seeds failed: %v", err)
	}

	app, err := buildApp(&config.Settings{
		AppName: "todo-test",
		AppEnv:  "test",
		Host:    "127.0.0.1",
		Port:    0,
	}, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("buildApp failed: %v", err)
	}
	return app, db
}

func TestTodoSSRCRUDAndSeedWorkflow(t *testing.T) {
	app, db := setupTodoTestApp(t)

	res := execTodoReq(app, http.MethodGet, "/todos", nil, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Explore Bourbon project structure") {
		t.Fatalf("expected seeded todos in index HTML, got %d:\n%s", res.Code, res.Body.String())
	}

	cssRes := execTodoReq(app, http.MethodGet, "/static/layout.css", nil, "")
	if cssRes.Code != http.StatusOK || !strings.Contains(cssRes.Body.String(), ".container") {
		t.Fatalf("expected layout.css, got %d", cssRes.Code)
	}

	badForm := url.Values{"title": {"a"}}
	badRes := execTodoReq(app, http.MethodPost, "/todos", []byte(badForm.Encode()), "application/x-www-form-urlencoded")
	if badRes.Code != http.StatusUnprocessableEntity || !strings.Contains(badRes.Body.String(), "Title must be between") {
		t.Fatalf("expected 422 validation feedback, got %d", badRes.Code)
	}

	form := url.Values{
		"title":       {"Write documentation"},
		"description": {"Add SSR walkthrough"},
		"priority":    {"high"},
	}
	createRes := execTodoReq(app, http.MethodPost, "/todos", []byte(form.Encode()), "application/x-www-form-urlencoded")
	if createRes.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 redirect on create, got %d", createRes.Code)
	}

	var id string
	if err := db.QueryRow(context.Background(), `SELECT id FROM todos WHERE title = ?`, "Write documentation").Scan(&id); err != nil {
		t.Fatalf("created todo not found in sqlite: %v", err)
	}

	for _, path := range []string{"/todos/" + id, "/todos/" + id + "/edit"} {
		w := execTodoReq(app, http.MethodGet, path, nil, "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Write documentation") {
			t.Fatalf("GET %s failed: %d", path, w.Code)
		}
	}

	updForm := url.Values{"title": {"Updated Docs"}, "description": {"Done"}, "priority": {"low"}, "completed": {"true"}}
	updRes := execTodoReq(app, http.MethodPost, "/todos/"+id+"/update", []byte(updForm.Encode()), "application/x-www-form-urlencoded")
	if updRes.Code != http.StatusSeeOther {
		t.Fatalf("update failed: %d", updRes.Code)
	}

	togRes := execTodoReq(app, http.MethodPost, "/todos/"+id+"/toggle", nil, "")
	if togRes.Code != http.StatusSeeOther {
		t.Fatalf("toggle failed: %d", togRes.Code)
	}

	pendingRes := execTodoReq(app, http.MethodGet, "/todos?status=pending", nil, "")
	if pendingRes.Code != http.StatusOK || !strings.Contains(pendingRes.Body.String(), "Updated Docs") {
		t.Fatalf("pending filter missing toggled todo: %d", pendingRes.Code)
	}

	delRes := execTodoReq(app, http.MethodPost, "/todos/"+id+"/delete", nil, "")
	if delRes.Code != http.StatusSeeOther {
		t.Fatalf("delete failed: %d", delRes.Code)
	}
}
