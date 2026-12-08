package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chat/config"
	"chat/internal/chat"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/realtime/inprocess"
)

func execChatReq(app *core.App, method, target string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestChatRoomCreationPasswordJoinAndRealtimeSSE(t *testing.T) {
	hub := inprocess.New()
	app := buildApp(&config.Settings{
		Host:       "127.0.0.1",
		Port:       0,
		ChatSecret: "test-chat-secret-123",
	}, hub, slog.Default())

	createBody := `{"password":"secret123","display_name":"Alice"}`
	createRes := execChatReq(app, http.MethodPost, "/api/rooms", []byte(createBody), map[string]string{"Content-Type": "application/json"})
	if createRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create room, got %d: %s", createRes.Code, createRes.Body.String())
	}

	var created struct {
		Code  string `json:"code"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(createRes.Body.Bytes(), &created); err != nil || len(created.Code) != 6 || created.Token == "" {
		t.Fatalf("unexpected create response: %s (%v)", createRes.Body.String(), err)
	}

	badRes := execChatReq(app, http.MethodPost, "/api/rooms/"+created.Code+"/join", []byte(`{"password":"wrong","display_name":"Mallory"}`), map[string]string{"Content-Type": "application/json"})
	if badRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong room password, got %d", badRes.Code)
	}

	goodRes := execChatReq(app, http.MethodPost, "/api/rooms/"+created.Code+"/join", []byte(`{"password":"secret123","display_name":"Bob"}`), map[string]string{"Content-Type": "application/json"})
	if goodRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid join, got %d: %s", goodRes.Code, goodRes.Body.String())
	}

	var joined struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(goodRes.Body.Bytes(), &joined)
	if joined.Token == "" {
		t.Fatalf("expected non-empty token on join")
	}

	streamCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pr, pw := io.Pipe()
	streamRec := &pipeResponseWriter{header: make(http.Header), pipeWriter: pw}
	streamReq := httptest.NewRequest(http.MethodGet, "/api/rooms/"+created.Code+"/stream?token="+joined.Token, nil).WithContext(streamCtx)
	streamH := chat.NewHandler(chat.NewStore(), hub, []byte("test-chat-secret-123")).StreamHTTP()
	go func() {
		streamH(streamRec, streamReq)
		_ = pw.Close()
	}()

	time.Sleep(40 * time.Millisecond)

	msgRes := execChatReq(app, http.MethodPost, "/api/rooms/"+created.Code+"/messages", []byte(`{"body":"Hello live room"}`), map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + created.Token,
	})
	if msgRes.Code != http.StatusCreated {
		t.Fatalf("post message failed: %d %s", msgRes.Code, msgRes.Body.String())
	}

	reader := bufio.NewReader(pr)
	var sseBuf strings.Builder
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		sseBuf.WriteString(line)
		if strings.Contains(sseBuf.String(), "Hello live room") || err != nil {
			break
		}
	}
	cancel()

	if !strings.Contains(sseBuf.String(), "Hello live room") || !strings.Contains(sseBuf.String(), "event: message") {
		t.Fatalf("expected SSE message payload in stream, got:\n%s", sseBuf.String())
	}

	frontendDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(frontendDir, "index.html"), []byte(`<!doctype html><html><body><div id="root"></div><script src="/main.js"></script></body></html>`), 0644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(frontendDir, "main.js"), []byte(`console.log("chat");`), 0644); err != nil {
		t.Fatalf("write main.js: %v", err)
	}

	staticApp := buildApp(&config.Settings{
		Host:        "127.0.0.1",
		Port:        0,
		ChatSecret:  "test-chat-secret-123",
		FrontendDir: frontendDir,
	}, hub, slog.Default())

	idxRes := execChatReq(staticApp, http.MethodGet, "/", nil, nil)
	if idxRes.Code != http.StatusOK || !strings.Contains(idxRes.Body.String(), `<div id="root"></div>`) {
		t.Fatalf("expected built index.html at /, got %d", idxRes.Code)
	}
	jsRes := execChatReq(staticApp, http.MethodGet, "/main.js", nil, nil)
	if jsRes.Code != http.StatusOK || jsRes.Body.Len() == 0 {
		t.Fatalf("expected built /main.js asset, got %d", jsRes.Code)
	}
}

type pipeResponseWriter struct {
	header     http.Header
	pipeWriter *io.PipeWriter
}

func (p *pipeResponseWriter) Header() http.Header         { return p.header }
func (p *pipeResponseWriter) WriteHeader(_ int)           {}
func (p *pipeResponseWriter) Write(b []byte) (int, error) { return p.pipeWriter.Write(b) }
func (p *pipeResponseWriter) Flush()                      {}
