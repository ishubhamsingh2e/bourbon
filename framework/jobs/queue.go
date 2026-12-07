package jobs

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrQueueEmpty is returned when Claim is called on an empty queue.
	ErrQueueEmpty = errors.New("jobs: queue is empty")
	// ErrDuplicateJob is returned when Enqueue violates an active UniqueKey constraint.
	ErrDuplicateJob = errors.New("jobs: duplicate unique job")
	// ErrLeaseLost is returned when Ack, Nack, Dead, or ExtendLease is called with a stale or missing lease.
	ErrLeaseLost = errors.New("jobs: lease lost or expired")
	// ErrJobNotFound is returned when a requested job ID does not exist.
	ErrJobNotFound = errors.New("jobs: job not found")
	// ErrHandlerNotRegistered is returned when a durable queue attempts to build an unregistered job name.
	ErrHandlerNotRegistered = errors.New("jobs: handler not registered")
)

// Delivery represents an active leased job claimed by a worker.
type Delivery struct {
	ID             string
	Queue          string
	Job            Job
	Options        JobOptions
	Attempt        int
	EnqueuedAt     time.Time
	LeaseExpiresAt time.Time
}

// DeadJob represents a permanently failed job stored in the Dead Letter Queue.
type DeadJob struct {
	ID         string
	Queue      string
	Name       string
	Payload    []byte
	Options    JobOptions
	Attempts   int
	LastError  string
	FailedAt   time.Time
	EnqueuedAt time.Time
}

// Queue defines the fault-tolerant lease-based contract for job persistence, claiming, and DLQ management.
type Queue interface {
	Enqueue(ctx context.Context, j Job, opts ...JobOption) error
	Claim(ctx context.Context, workerID string, queues ...string) (*Delivery, error)
	ExtendLease(ctx context.Context, id, workerID string, lease time.Duration) error
	Ack(ctx context.Context, id, workerID string) error
	Nack(ctx context.Context, id, workerID string, retryAt time.Time, lastErr string) error
	Dead(ctx context.Context, id, workerID string, lastErr string) error
	Size(ctx context.Context, queues ...string) (int64, error)
	DeadSize(ctx context.Context, queues ...string) (int64, error)
	ListDead(ctx context.Context, limit int, queues ...string) ([]DeadJob, error)
	ReplayDead(ctx context.Context, id string) error
}
