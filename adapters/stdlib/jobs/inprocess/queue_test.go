package inprocess

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
)

func TestInProcessQueueAndWorker(t *testing.T) {
	q := New()
	ctx := context.Background()

	var executedCount int64

	job1 := jobs.NewJob("send_welcome", []byte("user_1"), func(ctx context.Context, payload []byte) error {
		atomic.AddInt64(&executedCount, 1)
		return nil
	})
	job2 := jobs.NewJob("send_welcome", []byte("user_2"), func(ctx context.Context, payload []byte) error {
		atomic.AddInt64(&executedCount, 1)
		return nil
	})

	_ = q.Enqueue(ctx, job1)
	_ = q.Enqueue(ctx, job2)

	size, _ := q.Size(ctx)
	if size != 2 {
		t.Fatalf("queue size = %d, want 2", size)
	}

	worker := jobs.NewWorkerWithOptions(q, 2, nil)
	wCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- worker.Start(wCtx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && atomic.LoadInt64(&executedCount) < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("worker.Start returned error: %v", err)
	}

	if atomic.LoadInt64(&executedCount) != 2 {
		t.Errorf("executedCount = %d, want 2", executedCount)
	}

	finalSize, _ := q.Size(ctx)
	if finalSize != 0 {
		t.Errorf("final queue size = %d, want 0", finalSize)
	}
}

func TestInProcessQueueDelayAndUniqueKey(t *testing.T) {
	q := New()
	ctx := context.Background()

	j := jobs.NewJob("delayed_task", []byte("payload"), nil)
	if err := q.Enqueue(ctx, j, jobs.WithDelay(40*time.Millisecond), jobs.WithUniqueKey("dedup-1")); err != nil {
		t.Fatalf("Enqueue failed: %v", err)
	}

	if err := q.Enqueue(ctx, j, jobs.WithUniqueKey("dedup-1")); !errors.Is(err, jobs.ErrDuplicateJob) {
		t.Fatalf("expected ErrDuplicateJob, got %v", err)
	}

	if _, err := q.Claim(ctx, "w1"); !errors.Is(err, jobs.ErrQueueEmpty) {
		t.Fatalf("expected ErrQueueEmpty before delay elapses, got %v", err)
	}

	time.Sleep(55 * time.Millisecond)
	d, err := q.Claim(ctx, "w1")
	if err != nil || d == nil {
		t.Fatalf("expected claimed delivery after delay, got d=%v err=%v", d, err)
	}
	if err := q.Ack(ctx, d.ID, "w1"); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}

	// After Ack without UniqueTTL, key is released and can be re-enqueued
	if err := q.Enqueue(ctx, j, jobs.WithUniqueKey("dedup-1")); err != nil {
		t.Fatalf("re-enqueue after Ack failed: %v", err)
	}
}

func TestInProcessExpiredLeaseReclaimAndDLQReplay(t *testing.T) {
	q := New()
	ctx := context.Background()

	j := jobs.NewJob("lease_job", []byte("x"), nil)
	if err := q.Enqueue(ctx, j, jobs.WithLease(25*time.Millisecond), jobs.WithRetries(2, 10*time.Millisecond)); err != nil {
		t.Fatalf("Enqueue failed: %v", err)
	}

	d1, err := q.Claim(ctx, "dead-worker")
	if err != nil {
		t.Fatalf("Claim 1 failed: %v", err)
	}

	time.Sleep(40 * time.Millisecond)

	// Reclaimed by healthy worker after lease expired
	d2, err := q.Claim(ctx, "healthy-worker")
	if err != nil || d2.ID != d1.ID || d2.Attempt != 2 {
		t.Fatalf("expected reclaimed job attempt 2, got d2=%+v err=%v", d2, err)
	}

	if err := q.Dead(ctx, d2.ID, "healthy-worker", "fatal boom"); err != nil {
		t.Fatalf("Dead failed: %v", err)
	}

	deadList, err := q.ListDead(ctx, 10)
	if err != nil || len(deadList) != 1 || deadList[0].LastError != "fatal boom" {
		t.Fatalf("unexpected deadList: %+v err=%v", deadList, err)
	}

	if err := q.ReplayDead(ctx, deadList[0].ID); err != nil {
		t.Fatalf("ReplayDead failed: %v", err)
	}

	d3, err := q.Claim(ctx, "healthy-worker")
	if err != nil || d3.Attempt != 1 {
		t.Fatalf("expected replayed job with Attempt=1, got d3=%+v err=%v", d3, err)
	}
}
