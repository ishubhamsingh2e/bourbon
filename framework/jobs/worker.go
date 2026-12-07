package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"runtime/debug"
	"sync"
	"time"
)

// WorkerOption configures a Worker instance.
type WorkerOption func(*Worker)

// WithPollInterval configures how frequently idle workers poll for new jobs.
func WithPollInterval(d time.Duration) WorkerOption {
	return func(w *Worker) {
		if d > 0 {
			w.pollInterval = d
		}
	}
}

// WithDrainTimeout configures how long Shutdown/Stop waits for active jobs to finish before canceling them.
func WithDrainTimeout(d time.Duration) WorkerOption {
	return func(w *Worker) {
		if d > 0 {
			w.drainTimeout = d
		}
	}
}

// WithLeaseDuration sets the default lease duration used when extending active job leases.
func WithLeaseDuration(d time.Duration) WorkerOption {
	return func(w *Worker) {
		if d > 0 {
			w.leaseDuration = d
		}
	}
}

// WithHeartbeatInterval sets how often active workers renew a job's lease.
func WithHeartbeatInterval(d time.Duration) WorkerOption {
	return func(w *Worker) {
		if d > 0 {
			w.heartbeatInterval = d
		}
	}
}

// WithWorkerID sets an explicit worker identifier for lease ownership.
func WithWorkerID(id string) WorkerOption {
	return func(w *Worker) {
		if id != "" {
			w.workerID = id
		}
	}
}

// WithErrorHandler attaches a callback invoked whenever a job execution fails or panics.
func WithErrorHandler(fn func(ctx context.Context, d *Delivery, err error)) WorkerOption {
	return func(w *Worker) {
		w.onError = fn
	}
}

// WithDeadLetterHook attaches a callback invoked whenever a job is moved to the Dead Letter Queue.
func WithDeadLetterHook(fn func(ctx context.Context, d *Delivery, err error)) WorkerOption {
	return func(w *Worker) {
		w.onDead = fn
	}
}

// Worker orchestrates fault-tolerant concurrent job consumption with retries, leases, panic recovery, and graceful drain.
type Worker struct {
	queue             Queue
	concurrency       int
	queues            []string
	workerID          string
	pollInterval      time.Duration
	drainTimeout      time.Duration
	leaseDuration     time.Duration
	heartbeatInterval time.Duration
	onError           func(ctx context.Context, d *Delivery, err error)
	onDead            func(ctx context.Context, d *Delivery, err error)

	mu          sync.Mutex
	claimCancel context.CancelFunc
	execCancel  context.CancelFunc
	started     bool
	wg          sync.WaitGroup
}

// NewWorker constructs a fault-tolerant Worker pool for processing queued jobs.
func NewWorker(q Queue, concurrency int, queues ...string) *Worker {
	return NewWorkerWithOptions(q, concurrency, queues)
}

// NewWorkerWithOptions constructs a fault-tolerant Worker pool with functional WorkerOptions.
func NewWorkerWithOptions(q Queue, concurrency int, queues []string, opts ...WorkerOption) *Worker {
	if concurrency <= 0 {
		concurrency = 4
	}
	if len(queues) == 0 {
		queues = []string{"default"}
	}

	w := &Worker{
		queue:         q,
		concurrency:   concurrency,
		queues:        queues,
		workerID:      newWorkerID(),
		pollInterval:  25 * time.Millisecond,
		drainTimeout:  15 * time.Second,
		leaseDuration: 60 * time.Second,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(w)
		}
	}
	if w.heartbeatInterval <= 0 {
		w.heartbeatInterval = w.leaseDuration / 3
		if w.heartbeatInterval < 10*time.Millisecond {
			w.heartbeatInterval = 10 * time.Millisecond
		}
	}
	return w
}

func newWorkerID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "worker-default"
	}
	return "worker-" + hex.EncodeToString(b[:])
}

// Start launches worker goroutines and blocks until ctx is canceled, draining active jobs gracefully.
func (w *Worker) Start(ctx context.Context) error {
	claimCtx, claimCancel := context.WithCancel(ctx)
	execCtx, execCancel := context.WithCancel(context.Background())

	w.mu.Lock()
	w.claimCancel = claimCancel
	w.execCancel = execCancel
	w.started = true
	w.mu.Unlock()

	for i := 0; i < w.concurrency; i++ {
		w.wg.Add(1)
		go w.runWorkerLoop(claimCtx, execCtx)
	}

	<-claimCtx.Done()

	drainCtx, drainCancel := context.WithTimeout(context.Background(), w.drainTimeout)
	defer drainCancel()
	return w.waitDrain(drainCtx)
}

func (w *Worker) runWorkerLoop(claimCtx, execCtx context.Context) {
	defer w.wg.Done()

	for {
		if claimCtx.Err() != nil {
			return
		}

		delivery, err := w.queue.Claim(claimCtx, w.workerID, w.queues...)
		if err != nil {
			if errors.Is(err, ErrQueueEmpty) {
				timer := time.NewTimer(w.pollInterval)
				select {
				case <-claimCtx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				continue
			}
			if claimCtx.Err() != nil {
				return
			}
			timer := time.NewTimer(w.pollInterval)
			select {
			case <-claimCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}

		if delivery != nil {
			w.executeDelivery(execCtx, delivery)
		}
	}
}

func (w *Worker) executeDelivery(execCtx context.Context, d *Delivery) {
	lease := d.Options.LeaseDuration
	if lease <= 0 {
		lease = w.leaseDuration
	}
	hbInterval := w.heartbeatInterval
	if hbInterval >= lease {
		hbInterval = lease / 3
		if hbInterval < 5*time.Millisecond {
			hbInterval = 5 * time.Millisecond
		}
	}

	hbCtx, hbCancel := context.WithCancel(execCtx)
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		ticker := time.NewTicker(hbInterval)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				_ = w.queue.ExtendLease(hbCtx, d.ID, w.workerID, lease)
			}
		}
	}()

	jobCtx := execCtx
	var jobCancel context.CancelFunc = func() {}
	if d.Options.Timeout > 0 {
		jobCtx, jobCancel = context.WithTimeout(execCtx, d.Options.Timeout)
	}

	execErr := w.safeExecute(jobCtx, d.Job)
	jobCancel()
	hbCancel()
	<-hbDone

	settleCtx, settleCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer settleCancel()

	if execErr == nil {
		_ = w.queue.Ack(settleCtx, d.ID, w.workerID)
		return
	}

	if w.onError != nil {
		w.onError(settleCtx, d, execErr)
	}

	if IsPermanent(execErr) || d.Attempt >= d.Options.MaxRetries {
		_ = w.queue.Dead(settleCtx, d.ID, w.workerID, execErr.Error())
		if w.onDead != nil {
			w.onDead(settleCtx, d, execErr)
		}
		return
	}

	delay := computeBackoff(d.Options.Backoff, d.Options.MaxBackoff, d.Attempt)
	_ = w.queue.Nack(settleCtx, d.ID, w.workerID, time.Now().Add(delay), execErr.Error())
}

func (w *Worker) safeExecute(ctx context.Context, j Job) (err error) {
	if j == nil {
		return Permanent(errors.New("jobs: nil job"))
	}
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("jobs: panic in %s: %v\n%s", j.Name(), rec, debug.Stack())
		}
	}()
	return j.Execute(ctx)
}

func computeBackoff(base, maxBackoff time.Duration, attempt int) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if maxBackoff <= 0 {
		maxBackoff = 5 * time.Minute
	}
	if attempt < 1 {
		attempt = 1
	}

	delay := base
	for i := 1; i < attempt; i++ {
		if delay > maxBackoff/2 {
			delay = maxBackoff
			break
		}
		delay *= 2
	}
	if delay > maxBackoff {
		delay = maxBackoff
	}

	// Equal jitter in [delay/2, delay] to prevent retry thundering herds
	half := delay / 2
	if half <= 0 {
		return delay
	}
	return half + time.Duration(mathrand.Int64N(int64(half)+1))
}

// Shutdown stops claiming new jobs and waits up to ctx (or DrainTimeout) for active jobs to finish.
func (w *Worker) Shutdown(ctx context.Context) error {
	w.mu.Lock()
	if !w.started {
		w.mu.Unlock()
		return nil
	}
	if w.claimCancel != nil {
		w.claimCancel()
	}
	w.mu.Unlock()

	return w.waitDrain(ctx)
}

// Stop gracefully stops claiming new jobs and waits up to DrainTimeout for active jobs.
func (w *Worker) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), w.drainTimeout)
	defer cancel()
	return w.Shutdown(ctx)
}

func (w *Worker) waitDrain(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		w.mu.Lock()
		if w.execCancel != nil {
			w.execCancel()
		}
		w.mu.Unlock()
		return nil
	case <-ctx.Done():
		w.mu.Lock()
		if w.execCancel != nil {
			w.execCancel()
		}
		w.mu.Unlock()
		<-done
		return ctx.Err()
	}
}
