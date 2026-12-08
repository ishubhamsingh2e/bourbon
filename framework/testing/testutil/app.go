// Package testutil provides lightweight in-memory testing harnesses, clients, and assertion helpers for Bourbon apps.
package testutil

import (
	"context"
	"net"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// TestApp wraps a *core.App instance with an ephemeral TCP listener using the active HTTPDriver.
type TestApp struct {
	App      *core.App
	listener net.Listener
	server   core.Server
	url      string
	t        *testing.T
}

// NewTestApp creates an in-memory test application harness (inbuilt net/http by default).
func NewTestApp(t *testing.T, opts ...core.Option) *TestApp {
	a := router.NewApp(opts...)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		if t != nil {
			t.Fatalf("testutil: listen failed: %v", err)
		}
		panic(err)
	}

	srv, err := a.Server()
	if err != nil {
		_ = ln.Close()
		if t != nil {
			t.Fatalf("testutil: server init failed: %v", err)
		}
		panic(err)
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	ta := &TestApp{
		App:      a,
		listener: ln,
		server:   srv,
		url:      "http://" + ln.Addr().String(),
		t:        t,
	}

	if t != nil {
		t.Cleanup(func() {
			ta.Close()
		})
	}

	return ta
}

// NewInMemoryApp creates an in-memory test application harness with zero TCP sockets,
// routing TestClient requests directly through App.ServeHTTP (WASI/sandbox-safe).
func NewInMemoryApp(t *testing.T, opts ...core.Option) *TestApp {
	a := router.NewApp(opts...)
	ta := &TestApp{
		App: a,
		url: "http://inmemory.test",
		t:   t,
	}
	if t != nil {
		t.Cleanup(func() {
			ta.Close()
		})
	}
	return ta
}

// Client returns a fluent HTTP test client targeted at this test application.
func (ta *TestApp) Client() *TestClient {
	if ta.listener == nil {
		return NewClientWithHandler(ta.t, ta.App)
	}
	return NewClient(ta.t, ta.url)
}

// Tick executes a registered core.Tick by name once for deterministic testing.
func (ta *TestApp) Tick(name string) error {
	return ta.App.RunTick(context.Background(), name)
}

// Close terminates the test server and executes application shutdown.
func (ta *TestApp) Close() {
	if ta.server != nil {
		_ = ta.server.Shutdown(context.Background())
	}
	if ta.listener != nil {
		_ = ta.listener.Close()
	}
	_ = ta.App.Shutdown(context.Background())
}
