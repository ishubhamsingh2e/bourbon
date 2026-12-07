package contracts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
)

// VerifyJobQueueContract executes a fault-tolerant compliance test suite against any jobs.Queue implementation.
func VerifyJobQueueContract(t *testing.T, queue jobs.Queue) {
	ctx := context.Background()

	t.Run("Enqueue_Claim_Ack", func(t *testing.T) {
		job := jobs.NewJob("contract_job", []byte("payload_123"), nil)
		if err := queue.Enqueue(ctx, job); err != nil {
			t.Fatalf("Enqueue failed: %v", err)
		}

		size, err := queue.Size(ctx)
		if err != nil || size < 1 {
			t.Fatalf("expected queue size >= 1, got %d, err: %v", size, err)
		}

		d, err := queue.Claim(ctx, "contract-w1")
		if err != nil {
			t.Fatalf("Claim failed: %v", err)
		}
		if d.Job.Name() != "contract_job" || d.Attempt != 1 {
			t.Fatalf("unexpected delivery: %+v", d)
		}

		if err := queue.Ack(ctx, d.ID, "contract-w1"); err != nil {
			t.Fatalf("Ack failed: %v", err)
		}
	})

	t.Run("Nack_Retry_And_DLQ_Replay", func(t *testing.T) {
		job := jobs.NewJob("contract_job", []byte("retry_payload"), nil)
		if err := queue.Enqueue(ctx, job, jobs.WithRetries(3, 10*time.Millisecond)); err != nil {
			t.Fatalf("Enqueue failed: %v", err)
		}

		d1, err := queue.Claim(ctx, "contract-w1")
		if err != nil {
			t.Fatalf("Claim 1 failed: %v", err)
		}
		if err := queue.Nack(ctx, d1.ID, "contract-w1", time.Now().Add(20*time.Millisecond), "transient error"); err != nil {
			t.Fatalf("Nack failed: %v", err)
		}

		if _, err := queue.Claim(ctx, "contract-w1"); !errors.Is(err, jobs.ErrQueueEmpty) {
			t.Fatalf("expected ErrQueueEmpty before retryAt, got %v", err)
		}

		time.Sleep(35 * time.Millisecond)
		d2, err := queue.Claim(ctx, "contract-w1")
		if err != nil || d2.Attempt != 2 {
			t.Fatalf("expected reclaimed retry attempt 2, got d2=%+v err=%v", d2, err)
		}

		if err := queue.Dead(ctx, d2.ID, "contract-w1", "fatal error"); err != nil {
			t.Fatalf("Dead failed: %v", err)
		}

		deadSize, err := queue.DeadSize(ctx)
		if err != nil || deadSize < 1 {
			t.Fatalf("expected DeadSize >= 1, got %d err=%v", deadSize, err)
		}

		if err := queue.ReplayDead(ctx, d2.ID); err != nil {
			t.Fatalf("ReplayDead failed: %v", err)
		}
		d3, err := queue.Claim(ctx, "contract-w1")
		if err != nil || d3.ID != d2.ID || d3.Attempt != 1 {
			t.Fatalf("expected replayed delivery attempt 1, got d3=%+v err=%v", d3, err)
		}
		_ = queue.Ack(ctx, d3.ID, "contract-w1")
	})

	t.Run("ExpiredLeaseReclaim_And_UniqueKey", func(t *testing.T) {
		job := jobs.NewJob("contract_job", []byte("unique_payload"), nil)
		if err := queue.Enqueue(ctx, job, jobs.WithLease(25*time.Millisecond), jobs.WithUniqueKey("contract-uniq-1")); err != nil {
			t.Fatalf("Enqueue failed: %v", err)
		}

		if err := queue.Enqueue(ctx, job, jobs.WithUniqueKey("contract-uniq-1")); !errors.Is(err, jobs.ErrDuplicateJob) {
			t.Fatalf("expected ErrDuplicateJob, got %v", err)
		}

		d1, err := queue.Claim(ctx, "dead-worker")
		if err != nil {
			t.Fatalf("Claim failed: %v", err)
		}

		time.Sleep(40 * time.Millisecond)
		d2, err := queue.Claim(ctx, "live-worker")
		if err != nil || d2.ID != d1.ID || d2.Attempt != 2 {
			t.Fatalf("expected expired lease reclaim attempt 2, got d2=%+v err=%v", d2, err)
		}
		if err := queue.Ack(ctx, d2.ID, "live-worker"); err != nil {
			t.Fatalf("Ack failed: %v", err)
		}
	})
}
