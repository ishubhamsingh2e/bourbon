package task_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/task"
)

func TestRunBothGroupAndPanicRecovery(t *testing.T) {
	ctx := context.Background()

	a, b, err := task.Both(ctx,
		func(context.Context) (int, error) { return 10, nil },
		func(context.Context) (string, error) { return "ok", nil },
	)
	if err != nil || a != 10 || b != "ok" {
		t.Fatalf("Both mismatch: a=%d b=%q err=%v", a, b, err)
	}

	// Sibling cancellation on error
	sentinel := errors.New("boom")
	var siblingCanceled atomic.Bool
	err = task.Run(ctx,
		func(context.Context) error { return sentinel },
		func(c context.Context) error {
			<-c.Done()
			siblingCanceled.Store(true)
			return c.Err()
		},
	)
	if !errors.Is(err, sentinel) || !siblingCanceled.Load() {
		t.Fatalf("expected sentinel error and sibling cancellation, got err=%v canceled=%v", err, siblingCanceled.Load())
	}

	// Panic recovery in Group
	g := task.NewGroup(ctx)
	g.Go(func(context.Context) error {
		panic("kaboom")
	})
	err = g.Wait()
	var pe *task.PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("expected *task.PanicError, got %v", err)
	}
}

func TestFirstMapEachTimeoutSleepAndGo(t *testing.T) {
	ctx := context.Background()

	// First returns fastest result and cancels loser
	var loserCanceled atomic.Bool
	val, err := task.First(ctx,
		func(c context.Context) (string, error) {
			<-c.Done()
			loserCanceled.Store(true)
			return "slow", c.Err()
		},
		func(context.Context) (string, error) {
			return "fast", nil
		},
	)
	if err != nil || val != "fast" {
		t.Fatalf("First mismatch: val=%q err=%v", val, err)
	}
	time.Sleep(15 * time.Millisecond)
	if !loserCanceled.Load() {
		t.Fatalf("expected loser context to be canceled")
	}

	// Map preserves order and respects concurrency limit
	var active, maxActive atomic.Int32
	items := []int{1, 2, 3, 4, 5, 6}
	out, err := task.Map(ctx, items, 2, func(_ context.Context, n int) (int, error) {
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		active.Add(-1)
		return n * 10, nil
	})
	if err != nil || len(out) != 6 || out[0] != 10 || out[5] != 60 {
		t.Fatalf("Map mismatch: out=%v err=%v", out, err)
	}
	if maxActive.Load() > 2 {
		t.Fatalf("expected concurrency <= 2, got %d", maxActive.Load())
	}

	// Each
	var sum atomic.Int32
	if err := task.Each(ctx, items, 3, func(_ context.Context, n int) error {
		sum.Add(int32(n))
		return nil
	}); err != nil || sum.Load() != 21 {
		t.Fatalf("Each mismatch: sum=%d err=%v", sum.Load(), err)
	}

	// Timeout returns *TimeoutError with HTTP 504 StatusCode
	_, err = task.Timeout(ctx, 10*time.Millisecond, func(c context.Context) (int, error) {
		return 0, task.Sleep(c, time.Second)
	})
	var te *task.TimeoutError
	if !errors.As(err, &te) || te.StatusCode() != http.StatusGatewayTimeout {
		t.Fatalf("expected *TimeoutError with 504, got %v", err)
	}

	// Go + Wait
	fut := task.Go(ctx, func(context.Context) (string, error) {
		return "future-ready", nil
	})
	if got, err := fut.Wait(); err != nil || got != "future-ready" {
		t.Fatalf("Go/Wait mismatch: %q %v", got, err)
	}
}
