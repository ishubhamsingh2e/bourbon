package redis

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
	goredis "github.com/redis/go-redis/v9"
)

type jobRecord struct {
	ID             string          `json:"id"`
	Queue          string          `json:"queue"`
	Name           string          `json:"name"`
	Payload        []byte          `json:"payload"`
	Options        jobs.JobOptions `json:"options"`
	Attempt        int             `json:"attempt"`
	WorkerID       string          `json:"worker_id,omitempty"`
	LastError      string          `json:"last_error,omitempty"`
	EnqueuedAt     time.Time       `json:"enqueued_at"`
	FailedAt       time.Time       `json:"failed_at,omitempty"`
	LeaseExpiresAt time.Time       `json:"lease_expires_at,omitempty"`
}

// Queue implements jobs.Queue backed by Redis.
type Queue struct {
	client   *Client
	registry *jobs.Registry
}

// NewQueue returns a Redis-backed jobs.Queue. registry may be nil for raw payload delivery.
func NewQueue(client *Client, registry *jobs.Registry) *Queue {
	return &Queue{
		client:   client,
		registry: registry,
	}
}

func (q *Queue) jobKey(id string) string        { return q.client.key("jobs", "job", id) }
func (q *Queue) readyKey(queue string) string   { return q.client.key("jobs", "ready", queue) }
func (q *Queue) inflightKey(queue string) string { return q.client.key("jobs", "inflight", queue) }
func (q *Queue) deadKey(queue string) string    { return q.client.key("jobs", "dead", queue) }
func (q *Queue) queuesKey() string              { return q.client.key("jobs", "queues") }
func (q *Queue) uniqueKey(k string) string      { return q.client.key("jobs", "unique", k) }

func newJobID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Enqueue persists and schedules j on the target queue.
func (q *Queue) Enqueue(ctx context.Context, j jobs.Job, opts ...jobs.JobOption) error {
	if j == nil {
		return errors.New("redis: nil job")
	}
	options := jobs.DefaultJobOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	id := newJobID()
	if options.UniqueKey != "" {
		ttl := options.UniqueTTL
		ok, err := q.client.raw.SetNX(ctx, q.uniqueKey(options.UniqueKey), id, ttl).Result()
		if err != nil {
			return err
		}
		if !ok {
			return jobs.ErrDuplicateJob
		}
	}

	now := time.Now().UTC()
	rec := jobRecord{
		ID:         id,
		Queue:      options.Queue,
		Name:       j.Name(),
		Payload:    j.Payload(),
		Options:    options,
		EnqueuedAt: now,
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}

	readyAt := now.Add(options.Delay)
	score := float64(readyAt.UnixMilli()) - float64(options.Priority)*0.0001

	pipe := q.client.raw.TxPipeline()
	pipe.Set(ctx, q.jobKey(id), data, 0)
	pipe.SAdd(ctx, q.queuesKey(), options.Queue)
	pipe.ZAdd(ctx, q.readyKey(options.Queue), goredis.Z{Score: score, Member: id})
	_, err = pipe.Exec(ctx)
	return err
}

var claimScript = goredis.NewScript(`
local readyKey = KEYS[1]
local inflightKey = KEYS[2]
local nowMs = tonumber(ARGV[1])
local leaseMs = tonumber(ARGV[2])

local expired = redis.call('ZRANGEBYSCORE', inflightKey, '-inf', nowMs, 'LIMIT', 0, 1)
if #expired > 0 then
	local id = expired[1]
	redis.call('ZREM', inflightKey, id)
	redis.call('ZADD', inflightKey, nowMs + leaseMs, id)
	return id
end

local ready = redis.call('ZRANGEBYSCORE', readyKey, '-inf', nowMs, 'LIMIT', 0, 1)
if #ready > 0 then
	local id = ready[1]
	redis.call('ZREM', readyKey, id)
	redis.call('ZADD', inflightKey, nowMs + leaseMs, id)
	return id
end

return nil
`)

// Claim leases the next ready or expired-lease job from the specified queues.
func (q *Queue) Claim(ctx context.Context, workerID string, queues ...string) (*jobs.Delivery, error) {
	targets, err := q.resolveQueues(ctx, queues...)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	nowMs := now.UnixMilli()
	defaultLeaseMs := jobs.DefaultJobOptions().LeaseDuration.Milliseconds()

	for _, name := range targets {
		id, err := claimScript.Run(ctx, q.client.raw, []string{q.readyKey(name), q.inflightKey(name)}, nowMs, defaultLeaseMs).Text()
		if errors.Is(err, goredis.Nil) || id == "" {
			continue
		}
		if err != nil {
			return nil, err
		}

		rec, err := q.loadRecord(ctx, id)
		if err != nil {
			return nil, err
		}

		lease := rec.Options.LeaseDuration
		if lease <= 0 {
			lease = jobs.DefaultJobOptions().LeaseDuration
		}
		rec.Attempt++
		rec.WorkerID = workerID
		rec.LeaseExpiresAt = now.Add(lease)

		if err := q.saveRecord(ctx, rec); err != nil {
			return nil, err
		}
		if lease != jobs.DefaultJobOptions().LeaseDuration {
			_ = q.client.raw.ZAdd(ctx, q.inflightKey(name), goredis.Z{
				Score:  float64(rec.LeaseExpiresAt.UnixMilli()),
				Member: id,
			}).Err()
		}

		jobInstance := jobs.Job(jobs.NewJob(rec.Name, rec.Payload, nil))
		if q.registry != nil {
			built, buildErr := q.registry.Build(rec.Name, rec.Payload)
			if buildErr != nil {
				return nil, buildErr
			}
			jobInstance = built
		}

		return &jobs.Delivery{
			ID:             rec.ID,
			Queue:          rec.Queue,
			Job:            jobInstance,
			Options:        rec.Options,
			Attempt:        rec.Attempt,
			EnqueuedAt:     rec.EnqueuedAt,
			LeaseExpiresAt: rec.LeaseExpiresAt,
		}, nil
	}

	return nil, jobs.ErrQueueEmpty
}

// ExtendLease renews an active job lease for workerID.
func (q *Queue) ExtendLease(ctx context.Context, id, workerID string, lease time.Duration) error {
	rec, err := q.loadActiveForWorker(ctx, id, workerID)
	if err != nil {
		return err
	}
	rec.LeaseExpiresAt = time.Now().UTC().Add(lease)
	if err := q.saveRecord(ctx, rec); err != nil {
		return err
	}
	return q.client.raw.ZAdd(ctx, q.inflightKey(rec.Queue), goredis.Z{
		Score:  float64(rec.LeaseExpiresAt.UnixMilli()),
		Member: id,
	}).Err()
}

// Ack marks a leased job complete and removes it from Redis.
func (q *Queue) Ack(ctx context.Context, id, workerID string) error {
	rec, err := q.loadActiveForWorker(ctx, id, workerID)
	if err != nil {
		return err
	}
	pipe := q.client.raw.TxPipeline()
	pipe.ZRem(ctx, q.inflightKey(rec.Queue), id)
	pipe.Del(ctx, q.jobKey(id))
	if rec.Options.UniqueKey != "" {
		pipe.Del(ctx, q.uniqueKey(rec.Options.UniqueKey))
	}
	_, err = pipe.Exec(ctx)
	return err
}

// Nack releases a leased job back to the ready queue at retryAt.
func (q *Queue) Nack(ctx context.Context, id, workerID string, retryAt time.Time, lastErr string) error {
	rec, err := q.loadActiveForWorker(ctx, id, workerID)
	if err != nil {
		return err
	}
	rec.WorkerID = ""
	rec.LastError = lastErr
	rec.LeaseExpiresAt = time.Time{}
	if err := q.saveRecord(ctx, rec); err != nil {
		return err
	}

	pipe := q.client.raw.TxPipeline()
	pipe.ZRem(ctx, q.inflightKey(rec.Queue), id)
	pipe.ZAdd(ctx, q.readyKey(rec.Queue), goredis.Z{
		Score:  float64(retryAt.UTC().UnixMilli()),
		Member: id,
	})
	_, err = pipe.Exec(ctx)
	return err
}

// Dead moves a leased job to the Dead Letter Queue.
func (q *Queue) Dead(ctx context.Context, id, workerID string, lastErr string) error {
	rec, err := q.loadActiveForWorker(ctx, id, workerID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	rec.WorkerID = ""
	rec.LastError = lastErr
	rec.FailedAt = now
	rec.LeaseExpiresAt = time.Time{}
	if err := q.saveRecord(ctx, rec); err != nil {
		return err
	}

	pipe := q.client.raw.TxPipeline()
	pipe.ZRem(ctx, q.inflightKey(rec.Queue), id)
	pipe.ZAdd(ctx, q.deadKey(rec.Queue), goredis.Z{
		Score:  float64(now.UnixMilli()),
		Member: id,
	})
	if rec.Options.UniqueKey != "" {
		pipe.Del(ctx, q.uniqueKey(rec.Options.UniqueKey))
	}
	_, err = pipe.Exec(ctx)
	return err
}

// Size returns the number of ready and inflight jobs across the given queues.
func (q *Queue) Size(ctx context.Context, queues ...string) (int64, error) {
	targets, err := q.resolveQueues(ctx, queues...)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, name := range targets {
		r, err := q.client.raw.ZCard(ctx, q.readyKey(name)).Result()
		if err != nil {
			return 0, err
		}
		inf, err := q.client.raw.ZCard(ctx, q.inflightKey(name)).Result()
		if err != nil {
			return 0, err
		}
		total += r + inf
	}
	return total, nil
}

// DeadSize returns the number of dead-letter jobs across the given queues.
func (q *Queue) DeadSize(ctx context.Context, queues ...string) (int64, error) {
	targets, err := q.resolveQueues(ctx, queues...)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, name := range targets {
		n, err := q.client.raw.ZCard(ctx, q.deadKey(name)).Result()
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

// ListDead returns up to limit dead-letter jobs ordered newest first.
func (q *Queue) ListDead(ctx context.Context, limit int, queues ...string) ([]jobs.DeadJob, error) {
	targets, err := q.resolveQueues(ctx, queues...)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}

	var out []jobs.DeadJob
	for _, name := range targets {
		ids, err := q.client.raw.ZRevRange(ctx, q.deadKey(name), 0, int64(limit-1)).Result()
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			rec, err := q.loadRecord(ctx, id)
			if err != nil {
				continue
			}
			out = append(out, jobs.DeadJob{
				ID:         rec.ID,
				Queue:      rec.Queue,
				Name:       rec.Name,
				Payload:    rec.Payload,
				Options:    rec.Options,
				Attempts:   rec.Attempt,
				LastError:  rec.LastError,
				FailedAt:   rec.FailedAt,
				EnqueuedAt: rec.EnqueuedAt,
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].FailedAt.After(out[j].FailedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ReplayDead moves a dead-letter job back to the ready queue with Attempt reset to 0.
func (q *Queue) ReplayDead(ctx context.Context, id string) error {
	rec, err := q.loadRecord(ctx, id)
	if err != nil {
		return err
	}
	rec.Attempt = 0
	rec.WorkerID = ""
	rec.LastError = ""
	rec.FailedAt = time.Time{}
	if err := q.saveRecord(ctx, rec); err != nil {
		return err
	}

	pipe := q.client.raw.TxPipeline()
	pipe.ZRem(ctx, q.deadKey(rec.Queue), id)
	pipe.ZAdd(ctx, q.readyKey(rec.Queue), goredis.Z{
		Score:  float64(time.Now().UTC().UnixMilli()),
		Member: id,
	})
	_, err = pipe.Exec(ctx)
	return err
}

func (q *Queue) resolveQueues(ctx context.Context, queues ...string) ([]string, error) {
	if len(queues) > 0 {
		return queues, nil
	}
	members, err := q.client.raw.SMembers(ctx, q.queuesKey()).Result()
	if err != nil {
		return nil, err
	}
	sort.Strings(members)
	return members, nil
}

func (q *Queue) loadRecord(ctx context.Context, id string) (*jobRecord, error) {
	data, err := q.client.raw.Get(ctx, q.jobKey(id)).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, jobs.ErrJobNotFound
		}
		return nil, err
	}
	var rec jobRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("redis: decode job %s: %w", strconv.Quote(id), err)
	}
	return &rec, nil
}

func (q *Queue) saveRecord(ctx context.Context, rec *jobRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return q.client.raw.Set(ctx, q.jobKey(rec.ID), data, 0).Err()
}

func (q *Queue) loadActiveForWorker(ctx context.Context, id, workerID string) (*jobRecord, error) {
	rec, err := q.loadRecord(ctx, id)
	if err != nil {
		return nil, err
	}
	if rec.WorkerID != workerID || rec.LeaseExpiresAt.IsZero() {
		return nil, jobs.ErrLeaseLost
	}
	score, err := q.client.raw.ZScore(ctx, q.inflightKey(rec.Queue), id).Result()
	if errors.Is(err, goredis.Nil) || int64(score) < time.Now().UTC().UnixMilli() && rec.LeaseExpiresAt.Before(time.Now().UTC()) {
		return nil, jobs.ErrLeaseLost
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}
