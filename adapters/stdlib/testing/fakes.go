// Package stdtesting provides deterministic in-memory test fakes for Bourbon subsystems
// (jobs.Queue, mail.Mailer, events.Bus, storage.Storage, cache.Cache, and Clock).
package stdtesting

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/cache/memcache"
	jobsinproc "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/jobs/inprocess"
	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/events"
	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
	"github.com/ishubhamsingh2e/bourbon/framework/mail"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
)

// FakeClock provides a controllable deterministic clock for time-dependent tests.
type FakeClock struct {
	mu  sync.RWMutex
	now time.Time
}

// NewFakeClock initializes a FakeClock at t (or time.Unix(1700000000, 0).UTC() if zero).
func NewFakeClock(t ...time.Time) *FakeClock {
	start := time.Unix(1700000000, 0).UTC()
	if len(t) > 0 && !t[0].IsZero() {
		start = t[0]
	}
	return &FakeClock{now: start}
}

// Now returns the current simulated time.
func (c *FakeClock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.now
}

// Advance moves the simulated clock forward by d.
func (c *FakeClock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

// MailFake records sent emails in memory without contacting an SMTP server.
type MailFake struct {
	mu   sync.RWMutex
	Sent []mail.Message
}

var _ mail.Mailer = (*MailFake)(nil)

// NewMailFake constructs an empty MailFake.
func NewMailFake() *MailFake { return &MailFake{} }

// Send records msg in Sent.
func (m *MailFake) Send(_ context.Context, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Sent = append(m.Sent, msg)
	return nil
}

// Messages returns a snapshot of sent messages.
func (m *MailFake) Messages() []mail.Message {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.Sent)
}

// Reset clears recorded messages.
func (m *MailFake) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Sent = nil
}

// EventFake records published and dispatched events while optionally forwarding to subscribers.
type EventFake struct {
	mu        sync.RWMutex
	Recorded  []events.Event
	listeners map[string][]events.ListenerFunc
}

var _ events.Bus = (*EventFake)(nil)

// NewEventFake constructs an empty EventFake.
func NewEventFake() *EventFake {
	return &EventFake{listeners: make(map[string][]events.ListenerFunc)}
}

// Publish records e without invoking background goroutines.
func (b *EventFake) Publish(_ context.Context, e events.Event) error {
	b.mu.Lock()
	b.Recorded = append(b.Recorded, e)
	b.mu.Unlock()
	return nil
}

// Dispatch records e and synchronously invokes subscribed listeners.
func (b *EventFake) Dispatch(ctx context.Context, e events.Event) error {
	b.mu.Lock()
	b.Recorded = append(b.Recorded, e)
	ls := append(slices.Clone(b.listeners[e.Name()]), b.listeners["*"]...)
	b.mu.Unlock()

	var errs []error
	for _, fn := range ls {
		if err := fn(ctx, e); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Subscribe registers listener for eventName.
func (b *EventFake) Subscribe(eventName string, listener events.ListenerFunc) func() {
	b.mu.Lock()
	b.listeners[eventName] = append(b.listeners[eventName], listener)
	idx := len(b.listeners[eventName]) - 1
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if idx < len(b.listeners[eventName]) {
			b.listeners[eventName][idx] = nil
		}
	}
}

// SubscribeAsync registers an asynchronous listener for eventName.
func (b *EventFake) SubscribeAsync(eventName string, listener events.ListenerFunc) func() {
	return b.Subscribe(eventName, func(ctx context.Context, e events.Event) error {
		go func() { _ = listener(ctx, e) }()
		return nil
	})
}

// QueueFake records enqueued jobs while delegating full lease/DLQ semantics to an in-memory Queue.
type QueueFake struct {
	jobs.Queue
	mu       sync.Mutex
	Enqueued []jobs.Job
}

var _ jobs.Queue = (*QueueFake)(nil)

// NewQueueFake constructs an empty QueueFake.
func NewQueueFake() *QueueFake {
	return &QueueFake{Queue: jobsinproc.New()}
}

// Enqueue records j and delegates to the underlying in-memory queue.
func (q *QueueFake) Enqueue(ctx context.Context, j jobs.Job, opts ...jobs.JobOption) error {
	q.mu.Lock()
	q.Enqueued = append(q.Enqueued, j)
	q.mu.Unlock()
	return q.Queue.Enqueue(ctx, j, opts...)
}

// StorageFake provides an in-memory storage.Storage implementation.
type StorageFake struct {
	mu    sync.RWMutex
	files map[string][]byte
}

var _ storage.Storage = (*StorageFake)(nil)

// NewStorageFake constructs an empty StorageFake.
func NewStorageFake() *StorageFake {
	return &StorageFake{files: make(map[string][]byte)}
}

func (s *StorageFake) Put(_ context.Context, path string, content io.Reader) error {
	data, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.files[path] = data
	s.mu.Unlock()
	return nil
}

func (s *StorageFake) Get(_ context.Context, path string) (io.ReadCloser, error) {
	s.mu.RLock()
	data, ok := s.files[path]
	s.mu.RUnlock()
	if !ok {
		return nil, errors.New("storagetest: file not found")
	}
	return io.NopCloser(bytes.NewReader(slices.Clone(data))), nil
}

func (s *StorageFake) Delete(_ context.Context, path string) error {
	s.mu.Lock()
	delete(s.files, path)
	s.mu.Unlock()
	return nil
}

func (s *StorageFake) Exists(_ context.Context, path string) (bool, error) {
	s.mu.RLock()
	_, ok := s.files[path]
	s.mu.RUnlock()
	return ok, nil
}

func (s *StorageFake) Size(_ context.Context, path string) (int64, error) {
	s.mu.RLock()
	data, ok := s.files[path]
	s.mu.RUnlock()
	if !ok {
		return 0, errors.New("storagetest: file not found")
	}
	return int64(len(data)), nil
}

func (s *StorageFake) URL(_ context.Context, path string, _ ...time.Duration) (string, error) {
	return "memory://" + path, nil
}

// NewCacheFake constructs an isolated in-memory cache.Cache for tests.
func NewCacheFake() cache.Cache {
	return memcache.New()
}
