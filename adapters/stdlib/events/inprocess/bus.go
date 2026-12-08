// Package inprocess provides an in-memory channel-based implementation of events.Bus.
package inprocess

import (
	"context"
	"errors"
	"sync"

	"github.com/ishubhamsingh2e/bourbon/framework/events"
)

type asyncTask struct {
	ctx      context.Context
	event    events.Event
	listener events.ListenerFunc
}

// Bus is a thread-safe, in-process event dispatcher.
type Bus struct {
	mu             sync.RWMutex
	listeners      map[string][]events.ListenerFunc
	asyncListeners map[string][]events.ListenerFunc
	queue          chan asyncTask
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
}

// Config configures in-process event bus settings.
type Config struct {
	BufferSize int
}

// Open satisfies the events.Driver interface.
func (c Config) Open() (events.Bus, error) {
	buf := c.BufferSize
	if buf <= 0 {
		buf = 1024
	}
	return New(buf), nil
}

// New constructs an in-process Bus with worker goroutines for background event publishing.
func New(bufferSize ...int) *Bus {
	buf := 1024
	if len(bufferSize) > 0 && bufferSize[0] > 0 {
		buf = bufferSize[0]
	}

	ctx, cancel := context.WithCancel(context.Background())
	b := &Bus{
		listeners:      make(map[string][]events.ListenerFunc),
		asyncListeners: make(map[string][]events.ListenerFunc),
		queue:          make(chan asyncTask, buf),
		ctx:            ctx,
		cancel:         cancel,
	}

	// Spawn worker pool
	for i := 0; i < 4; i++ {
		b.wg.Add(1)
		go b.worker()
	}

	return b
}

func (b *Bus) worker() {
	defer b.wg.Done()
	for {
		select {
		case <-b.ctx.Done():
			// Drain remaining tasks before exit
			for {
				select {
				case task := <-b.queue:
					_ = task.listener(task.ctx, task.event)
				default:
					return
				}
			}
		case task, ok := <-b.queue:
			if !ok {
				return
			}
			_ = task.listener(task.ctx, task.event)
		}
	}
}

// Close gracefully drains pending async event listeners and shuts down the bus.
func (b *Bus) Close() error {
	b.cancel()
	b.wg.Wait()
	return nil
}

func (b *Bus) subscribeMap(target map[string][]events.ListenerFunc, eventName string, listener events.ListenerFunc) func() {
	b.mu.Lock()
	defer b.mu.Unlock()

	target[eventName] = append(target[eventName], listener)

	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		list := target[eventName]
		for i, l := range list {
			if &l == &listener {
				target[eventName] = append(list[:i], list[i+1:]...)
				break
			}
		}
	}
}

// Subscribe registers a synchronous listener for the given event name or "*" wildcard.
func (b *Bus) Subscribe(eventName string, listener events.ListenerFunc) func() {
	return b.subscribeMap(b.listeners, eventName, listener)
}

// SubscribeAsync registers an asynchronous listener executed in the worker pool.
func (b *Bus) SubscribeAsync(eventName string, listener events.ListenerFunc) func() {
	return b.subscribeMap(b.asyncListeners, eventName, listener)
}

func (b *Bus) collectListeners(src map[string][]events.ListenerFunc, eventName string) []events.ListenerFunc {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var targets []events.ListenerFunc
	if list, ok := src[eventName]; ok {
		targets = append(targets, list...)
	}
	if list, ok := src["*"]; ok {
		targets = append(targets, list...)
	}
	return targets
}

// Dispatch executes all registered synchronous listeners in-line and returns any accumulated errors.
func (b *Bus) Dispatch(ctx context.Context, e events.Event) error {
	targets := b.collectListeners(b.listeners, e.Name())

	var errs []error
	for _, fn := range targets {
		if err := fn(ctx, e); err != nil {
			errs = append(errs, err)
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// Publish enqueues async listeners to the background worker pool and executes synchronous listeners in-line.
func (b *Bus) Publish(ctx context.Context, e events.Event) error {
	asyncTargets := b.collectListeners(b.asyncListeners, e.Name())

	// Enqueue async listeners
	for _, fn := range asyncTargets {
		select {
		case b.queue <- asyncTask{ctx: ctx, event: e, listener: fn}:
		default:
			// If buffer is full, execute in a standalone goroutine to guarantee delivery
			go func(l events.ListenerFunc) {
				_ = l(ctx, e)
			}(fn)
		}
	}

	return b.Dispatch(ctx, e)
}
