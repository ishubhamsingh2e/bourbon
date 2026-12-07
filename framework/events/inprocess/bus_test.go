package inprocess

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/events"
)

func TestInProcessBusPubSub(t *testing.T) {
	bus := New(100)
	defer bus.Close()

	var syncCount int64
	var asyncCount int64
	var wildcardCount int64

	bus.Subscribe("user.created", func(ctx context.Context, e events.Event) error {
		atomic.AddInt64(&syncCount, 1)
		return nil
	})

	bus.SubscribeAsync("user.created", func(ctx context.Context, e events.Event) error {
		atomic.AddInt64(&asyncCount, 1)
		return nil
	})

	bus.Subscribe("*", func(ctx context.Context, e events.Event) error {
		atomic.AddInt64(&wildcardCount, 1)
		return nil
	})

	event := events.NewEvent("user.created", map[string]any{"id": "u123"})
	ctx := context.Background()

	// Publish should invoke sync immediately and queue async
	err := bus.Publish(ctx, event)
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}

	if atomic.LoadInt64(&syncCount) != 1 {
		t.Errorf("syncCount = %d, want 1", syncCount)
	}
	if atomic.LoadInt64(&wildcardCount) != 1 {
		t.Errorf("wildcardCount = %d, want 1", wildcardCount)
	}

	// Wait for async worker
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt64(&asyncCount) != 1 {
		t.Errorf("asyncCount = %d, want 1", asyncCount)
	}
}
