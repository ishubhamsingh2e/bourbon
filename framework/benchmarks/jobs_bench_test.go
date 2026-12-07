package benchmarks

import (
	"context"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
	"github.com/ishubhamsingh2e/bourbon/framework/jobs/inprocess"
)

func BenchmarkJobQueueEnqueueDequeue(b *testing.B) {
	q := inprocess.New()
	ctx := context.Background()
	payload := []byte("test_payload")
	job := jobs.NewJob("bench_job", payload, nil)

	b.ReportAllocs()

	for b.Loop() {
		_ = q.Enqueue(ctx, job)
		if d, err := q.Claim(ctx, "bench-w"); err == nil && d != nil {
			_ = q.Ack(ctx, d.ID, "bench-w")
		}
	}
}
