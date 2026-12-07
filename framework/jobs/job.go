// Package jobs provides fault-tolerant background job queues, worker pools, and execution contracts.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// HandlerFunc defines the functional execution signature for named jobs.
type HandlerFunc func(ctx context.Context, payload []byte) error

// Job defines the contract for background executable tasks.
type Job interface {
	Name() string
	Payload() []byte
	Execute(ctx context.Context) error
}

// JobOptions configures queue routing, retry policies, lease timeouts, and deduplication.
type JobOptions struct {
	Queue         string
	MaxRetries    int
	Backoff       time.Duration
	MaxBackoff    time.Duration
	Delay         time.Duration
	Timeout       time.Duration
	LeaseDuration time.Duration
	Priority      int
	UniqueKey     string
	UniqueTTL     time.Duration
}

// DefaultJobOptions returns sensible fault-tolerant background execution defaults.
func DefaultJobOptions() JobOptions {
	return JobOptions{
		Queue:         "default",
		MaxRetries:    3,
		Backoff:       time.Second,
		MaxBackoff:    5 * time.Minute,
		Delay:         0,
		Timeout:       30 * time.Second,
		LeaseDuration: 60 * time.Second,
	}
}

// JobOption applies a configuration modification to JobOptions.
type JobOption func(*JobOptions)

// WithQueue specifies the target queue partition.
func WithQueue(name string) JobOption {
	return func(o *JobOptions) {
		if name != "" {
			o.Queue = name
		}
	}
}

// WithRetries configures the maximum retry attempts and initial backoff duration on failure.
func WithRetries(count int, backoff time.Duration) JobOption {
	return func(o *JobOptions) {
		if count >= 0 {
			o.MaxRetries = count
		}
		if backoff > 0 {
			o.Backoff = backoff
		}
	}
}

// WithMaxBackoff sets the upper bound for exponential retry backoff.
func WithMaxBackoff(d time.Duration) JobOption {
	return func(o *JobOptions) {
		if d > 0 {
			o.MaxBackoff = d
		}
	}
}

// WithDelay postpones job execution until duration has elapsed.
func WithDelay(d time.Duration) JobOption {
	return func(o *JobOptions) {
		o.Delay = d
	}
}

// WithTimeout sets a maximum execution duration before canceling the job context.
func WithTimeout(d time.Duration) JobOption {
	return func(o *JobOptions) {
		if d > 0 {
			o.Timeout = d
		}
	}
}

// WithLease sets the visibility lease duration before an unacknowledged job is reclaimed.
func WithLease(d time.Duration) JobOption {
	return func(o *JobOptions) {
		if d > 0 {
			o.LeaseDuration = d
		}
	}
}

// WithPriority assigns a scheduling priority (higher values execute first).
func WithPriority(priority int) JobOption {
	return func(o *JobOptions) {
		o.Priority = priority
	}
}

// WithUniqueKey enforces idempotent enqueue deduplication for the given key and optional TTL.
func WithUniqueKey(key string, ttl ...time.Duration) JobOption {
	return func(o *JobOptions) {
		o.UniqueKey = key
		if len(ttl) > 0 && ttl[0] > 0 {
			o.UniqueTTL = ttl[0]
		}
	}
}

type permanentError struct {
	err error
}

func (p *permanentError) Error() string {
	return p.err.Error()
}

func (p *permanentError) Unwrap() error {
	return p.err
}

// Permanent marks err as non-retryable so workers route the job straight to the Dead Letter Queue.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

// IsPermanent reports whether err (or any wrapped error in its chain) was marked non-retryable.
func IsPermanent(err error) bool {
	var pe *permanentError
	return errors.As(err, &pe)
}

// BaseJob is a helper implementation of the Job interface.
type BaseJob struct {
	JobName    string
	JobPayload []byte
	Handler    HandlerFunc
}

// NewJob creates a BaseJob with a functional execution handler.
func NewJob(name string, payload []byte, handler HandlerFunc) BaseJob {
	return BaseJob{
		JobName:    name,
		JobPayload: payload,
		Handler:    handler,
	}
}

// Name returns the job identifier.
func (b BaseJob) Name() string {
	return b.JobName
}

// Payload returns the serialized job data.
func (b BaseJob) Payload() []byte {
	return b.JobPayload
}

// Execute invokes the underlying job handler function.
func (b BaseJob) Execute(ctx context.Context) error {
	if b.Handler != nil {
		return b.Handler(ctx, b.JobPayload)
	}
	return nil
}

// Registry maps job names to execution handlers so durable queues can reconstruct jobs after restarts.
type Registry struct {
	mu       sync.RWMutex
	handlers map[string]HandlerFunc
}

// NewRegistry creates an empty job handler Registry.
func NewRegistry() *Registry {
	return &Registry{
		handlers: make(map[string]HandlerFunc),
	}
}

// Register binds a named job handler in the registry.
func (r *Registry) Register(name string, fn HandlerFunc) {
	if name == "" || fn == nil {
		return
	}
	r.mu.Lock()
	r.handlers[name] = fn
	r.mu.Unlock()
}

// Build constructs an executable Job for name and payload, returning ErrHandlerNotRegistered if missing.
func (r *Registry) Build(name string, payload []byte) (Job, error) {
	r.mu.RLock()
	fn, ok := r.handlers[name]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrHandlerNotRegistered, name)
	}
	return NewJob(name, payload, fn), nil
}
