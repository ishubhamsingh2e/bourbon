// Package cron implements schedule.Scheduler using standard library time.Ticker.
package cron

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/schedule"
)

// LeaderLock coordinates scheduled task execution across multiple instances.
type LeaderLock interface {
	Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// Option configures Scheduler behavior.
type Option func(*Scheduler)

// WithLeaderLock enables distributed leader-lock coordination before executing tasks.
func WithLeaderLock(lock LeaderLock, ttl time.Duration) Option {
	return func(s *Scheduler) {
		s.leaderLock = lock
		if ttl > 0 {
			s.lockTTL = ttl
		}
	}
}

type taskEntry struct {
	id       string
	interval time.Duration
	cronExpr string
	fn       schedule.TaskFunc
	running  atomic.Bool
}

// Scheduler manages recurring tasks and interval runners.
type Scheduler struct {
	mu         sync.RWMutex
	tasks      map[string]*taskEntry
	leaderLock LeaderLock
	lockTTL    time.Duration
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
}

// New constructs an empty recurring task Scheduler.
func New(opts ...Option) *Scheduler {
	s := &Scheduler{
		tasks:   make(map[string]*taskEntry),
		lockTTL: 55 * time.Second,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

func generateID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Every registers a task to run periodically at the specified duration interval.
func (s *Scheduler) Every(interval time.Duration, task schedule.TaskFunc) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := generateID()
	s.tasks[id] = &taskEntry{
		id:       id,
		interval: interval,
		fn:       task,
	}
	return id
}

// Cron registers a task using standard 5-field cron syntax (min, hour, dom, month, dow).
func (s *Scheduler) Cron(expression string, task schedule.TaskFunc) (string, error) {
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return "", fmt.Errorf("cron: invalid expression '%s', expected 5 fields", expression)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id := generateID()
	s.tasks[id] = &taskEntry{
		id:       id,
		cronExpr: expression,
		fn:       task,
	}
	return id, nil
}

// Cancel removes a task by ID.
func (s *Scheduler) Cancel(taskID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tasks, taskID)
}

// Start initiates the scheduling background loop.
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	s.ctx, s.cancel = context.WithCancel(ctx)
	tasks := make([]*taskEntry, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, t)
	}
	s.mu.Unlock()

	for _, t := range tasks {
		s.wg.Add(1)
		go s.runTask(t)
	}
}

func (s *Scheduler) dispatchTask(t *taskEntry) {
	if !t.running.CompareAndSwap(false, true) {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer t.running.Store(false)
		if s.leaderLock != nil {
			ok, err := s.leaderLock.Acquire(s.ctx, "bourbon:cron:"+t.id, s.lockTTL)
			if err != nil || !ok {
				return
			}
		}
		_ = t.fn(s.ctx)
	}()
}

func (s *Scheduler) runTask(t *taskEntry) {
	defer s.wg.Done()

	if t.interval > 0 {
		ticker := time.NewTicker(t.interval)
		defer ticker.Stop()

		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.dispatchTask(t)
			}
		}
	}

	// Align cron checks to exact minute boundaries without 1s polling.
	for {
		now := time.Now()
		next := now.Truncate(time.Minute).Add(time.Minute)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case firedAt := <-timer.C:
			if matchCron(t.cronExpr, firedAt) {
				s.dispatchTask(t)
			}
		}
	}
}

func matchCron(expr string, t time.Time) bool {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return false
	}

	minMatch := matchField(fields[0], t.Minute())
	hourMatch := matchField(fields[1], t.Hour())
	domMatch := matchField(fields[2], t.Day())
	monthMatch := matchField(fields[3], int(t.Month()))
	dowMatch := matchField(fields[4], int(t.Weekday()))

	return minMatch && hourMatch && domMatch && monthMatch && dowMatch
}

func matchField(field string, currentVal int) bool {
	if field == "*" {
		return true
	}
	if strings.HasPrefix(field, "*/") {
		step, err := strconv.Atoi(field[2:])
		if err == nil && step > 0 {
			return currentVal%step == 0
		}
	}
	val, err := strconv.Atoi(field)
	if err == nil {
		return val == currentVal
	}
	return false
}

// Stop terminates all scheduled task goroutines.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}
