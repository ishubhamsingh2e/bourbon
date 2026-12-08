// Package inprocess provides a fault-tolerant in-memory job queue with leases, retries, deduplication, and DLQ support.
package inprocess

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
)

type queueRecord struct {
	id             string
	job            jobs.Job
	opts           jobs.JobOptions
	attempt        int
	enqueuedAt     time.Time
	availableAt    time.Time
	leaseExpiresAt time.Time
	workerID       string
	lastError      string
	failedAt       time.Time
}

// Queue implements jobs.Queue in-memory with lease ownership, expired-lease reclaim, UniqueKey deduplication, and DLQ.
type Queue struct {
	mu         sync.Mutex
	pending    map[string][]*queueRecord
	running    map[string]*queueRecord
	dead       map[string]*queueRecord
	uniqueKeys map[string]time.Time // uniqueKey -> expiry (zero time means active until terminal completion)
}

// New constructs a fault-tolerant in-memory Queue.
func New() *Queue {
	return &Queue{
		pending:    make(map[string][]*queueRecord),
		running:    make(map[string]*queueRecord),
		dead:       make(map[string]*queueRecord),
		uniqueKeys: make(map[string]time.Time),
	}
}

func newJobID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}

// Enqueue adds a job to the target queue with optional deduplication and scheduling options.
func (q *Queue) Enqueue(ctx context.Context, j jobs.Job, opts ...jobs.JobOption) error {
	if j == nil {
		return jobs.Permanent(jobs.ErrJobNotFound)
	}
	options := jobs.DefaultJobOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()

	if options.UniqueKey != "" {
		if exp, exists := q.uniqueKeys[options.UniqueKey]; exists {
			if exp.IsZero() || now.Before(exp) {
				return jobs.ErrDuplicateJob
			}
			delete(q.uniqueKeys, options.UniqueKey)
		}
		var exp time.Time
		if options.UniqueTTL > 0 {
			exp = now.Add(options.UniqueTTL)
		}
		q.uniqueKeys[options.UniqueKey] = exp
	}

	rec := &queueRecord{
		id:          newJobID(),
		job:         j,
		opts:        options,
		attempt:     0,
		enqueuedAt:  now,
		availableAt: now.Add(options.Delay),
	}

	q.pending[options.Queue] = append(q.pending[options.Queue], rec)
	return nil
}

// Claim reclaims expired leases, then atomically leases the highest-priority ready job to workerID.
func (q *Queue) Claim(ctx context.Context, workerID string, queueNames ...string) (*jobs.Delivery, error) {
	if len(queueNames) == 0 {
		queueNames = []string{"default"}
	}
	now := time.Now()

	q.mu.Lock()
	defer q.mu.Unlock()

	q.reclaimExpiredLocked(now)

	for _, queueName := range queueNames {
		items := q.pending[queueName]
		bestIdx := -1
		for i, item := range items {
			if now.Before(item.availableAt) {
				continue
			}
			if bestIdx == -1 ||
				item.opts.Priority > items[bestIdx].opts.Priority ||
				(item.opts.Priority == items[bestIdx].opts.Priority && item.availableAt.Before(items[bestIdx].availableAt)) {
				bestIdx = i
			}
		}

		if bestIdx != -1 {
			rec := items[bestIdx]
			q.pending[queueName] = append(items[:bestIdx], items[bestIdx+1:]...)

			lease := rec.opts.LeaseDuration
			if lease <= 0 {
				lease = 60 * time.Second
			}
			rec.attempt++
			rec.workerID = workerID
			rec.leaseExpiresAt = now.Add(lease)
			q.running[rec.id] = rec

			return &jobs.Delivery{
				ID:             rec.id,
				Queue:          queueName,
				Job:            rec.job,
				Options:        rec.opts,
				Attempt:        rec.attempt,
				EnqueuedAt:     rec.enqueuedAt,
				LeaseExpiresAt: rec.leaseExpiresAt,
			}, nil
		}
	}

	return nil, jobs.ErrQueueEmpty
}

func (q *Queue) reclaimExpiredLocked(now time.Time) {
	for id, rec := range q.running {
		if now.Before(rec.leaseExpiresAt) {
			continue
		}
		delete(q.running, id)
		rec.workerID = ""
		rec.lastError = "lease expired before completion"
		if rec.attempt >= rec.opts.MaxRetries {
			rec.failedAt = now
			q.dead[id] = rec
			q.releaseUniqueOnTerminalLocked(rec, now)
			continue
		}
		rec.availableAt = now
		q.pending[rec.opts.Queue] = append(q.pending[rec.opts.Queue], rec)
	}
}

func (q *Queue) releaseUniqueOnTerminalLocked(rec *queueRecord, now time.Time) {
	if rec.opts.UniqueKey == "" {
		return
	}
	if rec.opts.UniqueTTL <= 0 {
		delete(q.uniqueKeys, rec.opts.UniqueKey)
		return
	}
	if exp, ok := q.uniqueKeys[rec.opts.UniqueKey]; ok && !exp.IsZero() && !now.Before(exp) {
		delete(q.uniqueKeys, rec.opts.UniqueKey)
	}
}

// ExtendLease renews the lease expiration for an active running job owned by workerID.
func (q *Queue) ExtendLease(ctx context.Context, id, workerID string, lease time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.running[id]
	if !ok || rec.workerID != workerID {
		return jobs.ErrLeaseLost
	}
	if lease <= 0 {
		lease = 60 * time.Second
	}
	rec.leaseExpiresAt = time.Now().Add(lease)
	return nil
}

// Ack marks a running job as successfully completed and removes it from the active set.
func (q *Queue) Ack(ctx context.Context, id, workerID string) error {
	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.running[id]
	if !ok || rec.workerID != workerID {
		return jobs.ErrLeaseLost
	}
	delete(q.running, id)
	q.releaseUniqueOnTerminalLocked(rec, now)
	return nil
}

// Nack returns a failed job back to pending for retry at retryAt.
func (q *Queue) Nack(ctx context.Context, id, workerID string, retryAt time.Time, lastErr string) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.running[id]
	if !ok || rec.workerID != workerID {
		return jobs.ErrLeaseLost
	}
	delete(q.running, id)
	rec.workerID = ""
	rec.lastError = lastErr
	rec.availableAt = retryAt
	q.pending[rec.opts.Queue] = append(q.pending[rec.opts.Queue], rec)
	return nil
}

// Dead moves a permanently failed job into the Dead Letter Queue.
func (q *Queue) Dead(ctx context.Context, id, workerID string, lastErr string) error {
	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.running[id]
	if !ok || rec.workerID != workerID {
		return jobs.ErrLeaseLost
	}
	delete(q.running, id)
	rec.workerID = ""
	rec.lastError = lastErr
	rec.failedAt = now
	q.dead[id] = rec
	q.releaseUniqueOnTerminalLocked(rec, now)
	return nil
}

// Size returns the count of ready pending jobs in the specified queues.
func (q *Queue) Size(ctx context.Context, queueNames ...string) (int64, error) {
	if len(queueNames) == 0 {
		queueNames = []string{"default"}
	}

	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()

	q.reclaimExpiredLocked(now)

	var count int64
	for _, queueName := range queueNames {
		for _, item := range q.pending[queueName] {
			if !now.Before(item.availableAt) {
				count++
			}
		}
	}
	return count, nil
}

// DeadSize returns the number of jobs in the Dead Letter Queue matching queueNames (or all if empty).
func (q *Queue) DeadSize(ctx context.Context, queueNames ...string) (int64, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if len(queueNames) == 0 {
		return int64(len(q.dead)), nil
	}
	filter := make(map[string]bool, len(queueNames))
	for _, name := range queueNames {
		filter[name] = true
	}
	var count int64
	for _, rec := range q.dead {
		if filter[rec.opts.Queue] {
			count++
		}
	}
	return count, nil
}

// ListDead returns up to limit dead-letter jobs ordered newest-failed first.
func (q *Queue) ListDead(ctx context.Context, limit int, queueNames ...string) ([]jobs.DeadJob, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	filter := make(map[string]bool, len(queueNames))
	for _, name := range queueNames {
		filter[name] = true
	}

	out := make([]jobs.DeadJob, 0, len(q.dead))
	for _, rec := range q.dead {
		if len(filter) > 0 && !filter[rec.opts.Queue] {
			continue
		}
		out = append(out, jobs.DeadJob{
			ID:         rec.id,
			Queue:      rec.opts.Queue,
			Name:       rec.job.Name(),
			Payload:    rec.job.Payload(),
			Options:    rec.opts,
			Attempts:   rec.attempt,
			LastError:  rec.lastError,
			FailedAt:   rec.failedAt,
			EnqueuedAt: rec.enqueuedAt,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].FailedAt.After(out[j].FailedAt)
	})

	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ReplayDead moves a dead-letter job back into pending with Attempt reset to 0.
func (q *Queue) ReplayDead(ctx context.Context, id string) error {
	now := time.Now()
	q.mu.Lock()
	defer q.mu.Unlock()

	rec, ok := q.dead[id]
	if !ok {
		return jobs.ErrJobNotFound
	}
	delete(q.dead, id)
	rec.attempt = 0
	rec.lastError = ""
	rec.failedAt = time.Time{}
	rec.availableAt = now
	q.pending[rec.opts.Queue] = append(q.pending[rec.opts.Queue], rec)
	return nil
}

var _ jobs.Queue = (*Queue)(nil)
