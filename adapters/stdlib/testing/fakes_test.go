package stdtesting_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/defaults"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/realtime/inprocess"
	stdtesting "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/testing"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/events"
	"github.com/ishubhamsingh2e/bourbon/framework/mail"
	"github.com/ishubhamsingh2e/bourbon/framework/realtime"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/testutil"
)

type testJob struct{}

func (testJob) Name() string                   { return "test.job" }
func (testJob) Payload() []byte                { return nil }
func (testJob) Execute(_ context.Context) error { return nil }

type testEvent struct{ events.BaseEvent }

func (testEvent) Name() string { return "user.created" }

func TestSubsystemFakesAndInMemoryApp(t *testing.T) {
	ctx := context.Background()

	// FakeClock
	clk := stdtesting.NewFakeClock()
	t0 := clk.Now()
	if !clk.Advance(5 * time.Minute).Equal(t0.Add(5 * time.Minute)) {
		t.Fatalf("FakeClock advance mismatch")
	}

	// MailFake
	mf := stdtesting.NewMailFake()
	_ = mf.Send(ctx, mail.Message{To: []string{"a@b.com"}, Subject: "hi"})
	if len(mf.Messages()) != 1 {
		t.Fatalf("expected 1 sent mail, got %d", len(mf.Messages()))
	}

	// EventFake
	ef := stdtesting.NewEventFake()
	_ = ef.Publish(ctx, testEvent{})
	if len(ef.Recorded) != 1 {
		t.Fatalf("expected 1 recorded event, got %d", len(ef.Recorded))
	}

	// QueueFake
	qf := stdtesting.NewQueueFake()
	_ = qf.Enqueue(ctx, testJob{})
	if len(qf.Enqueued) != 1 {
		t.Fatalf("expected 1 enqueued job, got %d", len(qf.Enqueued))
	}

	// StorageFake & CacheFake
	sf := stdtesting.NewStorageFake()
	_ = sf.Put(ctx, "hello.txt", strings.NewReader("world"))
	if ok, _ := sf.Exists(ctx, "hello.txt"); !ok {
		t.Fatalf("expected hello.txt to exist in StorageFake")
	}
	cf := stdtesting.NewCacheFake()
	_ = cf.Set(ctx, "k", "v", time.Minute)

	// NewInMemoryApp (zero TCP sockets)
	app := testutil.NewInMemoryApp(t)
	app.App.Router().Get("/ping", func(c *core.Context) error {
		return c.Text(http.StatusOK, "pong")
	})
	app.Client().Get("/ping").AssertStatus(http.StatusOK)
}

func TestDefaultsBundleStrictAndSSEReplay(t *testing.T) {
	if _, err := defaults.NewBundleStrict(defaults.WithEnvironment("production")); err == nil {
		t.Fatalf("expected NewBundleStrict to fail closed in production without JWT secret")
	}
	if _, err := defaults.NewBundleStrict(defaults.WithEnvironment("production"), defaults.WithEphemeralDevSecret()); err != nil {
		t.Fatalf("expected WithEphemeralDevSecret to succeed: %v", err)
	}

	hub := inprocess.New(inprocess.WithReplayBuffer(10))
	ctx := context.Background()
	_ = hub.Broadcast(ctx, "updates", realtime.Message{Event: "tick", Data: "one"})
	_ = hub.Broadcast(ctx, "updates", realtime.Message{Event: "tick", Data: "two"})

	reqCtx, cancel := context.WithCancel(ctx)
	req := httptest.NewRequest(http.MethodGet, "/sse", nil).WithContext(reqCtx)
	req.Header.Set("Last-Event-ID", "1")
	rec := httptest.NewRecorder()

	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	realtime.SSEHandler(hub, "updates", 50*time.Millisecond)(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, "id: 2\n") || !strings.Contains(body, `"two"`) || strings.Contains(body, `"one"`) {
		t.Fatalf("expected SSE replay of message 2 only, got:\n%s", body)
	}
}
