package inprocess_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/jobs/inprocess"
	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
)

func TestWorkerRetriesAndPermanentFastFail(t *testing.T) {
	q := inprocess.New()
	ctx := context.Background()

	var transientRuns atomic.Int32
	var permanentRuns atomic.Int32
	var deadHookCalls atomic.Int32

	_ = q.Enqueue(ctx, jobs.NewJob("transient", nil, func(ctx context.Context, _ []byte) error {
		if transientRuns.Add(1) < 3 {
			return errors.New("temporary blip")
		}
		return nil
	}), jobs.WithRetries(3, 5*time.Millisecond), jobs.WithMaxBackoff(15*time.Millisecond))

	_ = q.Enqueue(ctx, jobs.NewJob("permanent", nil, func(ctx context.Context, _ []byte) error {
		permanentRuns.Add(1)
		return jobs.Permanent(errors.New("bad schema"))
	}), jobs.WithRetries(5, 5*time.Millisecond))

	w := jobs.NewWorkerWithOptions(q, 2, []string{"default"},
		jobs.WithPollInterval(5*time.Millisecond),
		jobs.WithDeadLetterHook(func(ctx context.Context, d *jobs.Delivery, err error) {
			deadHookCalls.Add(1)
		}),
	)

	wCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- w.Start(wCtx) }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		ds, _ := q.DeadSize(ctx)
		if transientRuns.Load() == 3 && permanentRuns.Load() == 1 && ds == 1 && deadHookCalls.Load() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if transientRuns.Load() != 3 {
		t.Fatalf("expected 3 runs for transient job, got %d", transientRuns.Load())
	}
	if permanentRuns.Load() != 1 {
		t.Fatalf("expected 1 run for permanent job, got %d", permanentRuns.Load())
	}
	if ds, _ := q.DeadSize(ctx); ds != 1 {
		t.Fatalf("expected 1 dead job, got %d", ds)
	}
}

func TestWorkerPanicRecoveryAndTimeout(t *testing.T) {
	q := inprocess.New()
	ctx := context.Background()

	var panicRuns atomic.Int32
	var timeoutRuns atomic.Int32

	_ = q.Enqueue(ctx, jobs.NewJob("panicker", nil, func(ctx context.Context, _ []byte) error {
		panicRuns.Add(1)
		panic("nil pointer surprise")
	}), jobs.WithRetries(2, 5*time.Millisecond), jobs.WithMaxBackoff(10*time.Millisecond))

	_ = q.Enqueue(ctx, jobs.NewJob("slow_timeout", nil, func(ctx context.Context, _ []byte) error {
		timeoutRuns.Add(1)
		<-ctx.Done()
		return ctx.Err()
	}), jobs.WithRetries(1, 5*time.Millisecond), jobs.WithTimeout(20*time.Millisecond))

	w := jobs.NewWorkerWithOptions(q, 2, []string{"default"}, jobs.WithPollInterval(5*time.Millisecond))
	wCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- w.Start(wCtx) }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ds, _ := q.DeadSize(ctx); ds == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	_ = <-done

	if panicRuns.Load() != 2 {
		t.Fatalf("expected 2 panic attempts before DLQ, got %d", panicRuns.Load())
	}
	if timeoutRuns.Load() != 1 {
		t.Fatalf("expected 1 timeout attempt before DLQ, got %d", timeoutRuns.Load())
	}
}

func TestWorkerLeaseHeartbeatAndGracefulDrain(t *testing.T) {
	q := inprocess.New()
	ctx := context.Background()

	started := make(chan struct{})
	var finished atomic.Bool

	// Job runs 90ms while lease is only 40ms -> heartbeat must keep lease alive!
	// Also test Shutdown drains active job cleanly without canceling its execCtx.
	_ = q.Enqueue(ctx, jobs.NewJob("long_job", nil, func(jobCtx context.Context, _ []byte) error {
		close(started)
		select {
		case <-time.After(90 * time.Millisecond):
			finished.Store(true)
			return nil
		case <-jobCtx.Done():
			return jobCtx.Err()
		}
	}), jobs.WithLease(40*time.Millisecond), jobs.WithRetries(1, 10*time.Millisecond))

	w := jobs.NewWorkerWithOptions(q, 1, []string{"default"},
		jobs.WithPollInterval(5*time.Millisecond),
		jobs.WithLeaseDuration(40*time.Millisecond),
		jobs.WithHeartbeatInterval(12*time.Millisecond),
		jobs.WithDrainTimeout(time.Second),
	)

	startDone := make(chan error, 1)
	go func() { startDone <- w.Start(context.Background()) }()

	<-started
	if err := w.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := <-startDone; err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if !finished.Load() {
		t.Fatalf("expected active job to finish cleanly during graceful drain")
	}
	if ds, _ := q.DeadSize(ctx); ds != 0 {
		t.Fatalf("expected 0 dead jobs (heartbeat + drain should succeed), got %d", ds)
	}
}
