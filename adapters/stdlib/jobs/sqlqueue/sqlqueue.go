// Package sqlqueue provides a crash-resilient, database-backed implementation of jobs.Queue.
package sqlqueue

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
)

const (
	statusPending   = "pending"
	statusRunning   = "running"
	statusDead      = "dead"
	statusCompleted = "completed"
)

// Queue persists and claims background jobs durably in a SQL database via database.DB.
type Queue struct {
	db       database.DB
	dialect  dialect.Dialect
	registry *jobs.Registry
	table    string
	claimMu  sync.Mutex // serializes SQLite local claims cleanly when using single-writer SQLite
}

// New constructs a durable SQL Queue using db, dialect d, and handler registry.
func New(db database.DB, d dialect.Dialect, registry *jobs.Registry) *Queue {
	if d == nil {
		d = &dialect.SQLiteDialect{}
	}
	if registry == nil {
		registry = jobs.NewRegistry()
	}
	return &Queue{
		db:       db,
		dialect:  d,
		registry: registry,
		table:    "_bourbon_jobs",
	}
}

func (q *Queue) rebind(query string) string {
	return q.dialect.Rebind(query)
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UTC().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// EnsureSchema creates the _bourbon_jobs table and indexes if they do not exist.
func (q *Queue) EnsureSchema(ctx context.Context) error {
	ddl := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		id VARCHAR(64) PRIMARY KEY,
		queue VARCHAR(128) NOT NULL,
		name VARCHAR(255) NOT NULL,
		payload BLOB,
		status VARCHAR(32) NOT NULL,
		priority INTEGER NOT NULL DEFAULT 0,
		attempt INTEGER NOT NULL DEFAULT 0,
		max_retries INTEGER NOT NULL DEFAULT 3,
		backoff_ns BIGINT NOT NULL DEFAULT 1000000000,
		max_backoff_ns BIGINT NOT NULL DEFAULT 300000000000,
		timeout_ns BIGINT NOT NULL DEFAULT 30000000000,
		lease_ns BIGINT NOT NULL DEFAULT 60000000000,
		worker_id VARCHAR(128) NOT NULL DEFAULT '',
		unique_key VARCHAR(255) NULL UNIQUE,
		unique_ttl_ns BIGINT NOT NULL DEFAULT 0,
		unique_until_ns BIGINT NOT NULL DEFAULT 0,
		available_at_ns BIGINT NOT NULL,
		lease_expires_at_ns BIGINT NOT NULL DEFAULT 0,
		enqueued_at_ns BIGINT NOT NULL,
		failed_at_ns BIGINT NOT NULL DEFAULT 0,
		last_error TEXT NOT NULL DEFAULT ''
	)`, q.table)

	if q.dialect.Name() == "postgres" {
		ddl = strings.ReplaceAll(ddl, "BLOB", "BYTEA")
	}

	if _, err := q.db.Exec(ctx, ddl); err != nil {
		return fmt.Errorf("sqlqueue: failed creating table: %w", err)
	}

	idxSQL := fmt.Sprintf(`CREATE INDEX IF NOT EXISTS idx_%s_claim ON %s (queue, status, priority, available_at_ns)`, q.table, q.table)
	if _, err := q.db.Exec(ctx, idxSQL); err != nil {
		return fmt.Errorf("sqlqueue: failed creating claim index: %w", err)
	}
	return nil
}

// Enqueue persists a job into the SQL queue, enforcing UniqueKey deduplication if configured.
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

	now := time.Now().UTC()
	nowNs := now.UnixNano()
	availableNs := now.Add(options.Delay).UnixNano()

	var uniqueKey sql.NullString
	var uniqueUntilNs int64
	if options.UniqueKey != "" {
		uniqueKey = sql.NullString{String: options.UniqueKey, Valid: true}
		if options.UniqueTTL > 0 {
			uniqueUntilNs = now.Add(options.UniqueTTL).UnixNano()
		}
	}

	if q.dialect.Name() == "sqlite" {
		q.claimMu.Lock()
		defer q.claimMu.Unlock()
	}

	return database.WithTx(ctx, q.db, func(txCtx context.Context, tx database.Tx) error {
		if uniqueKey.Valid {
			var existingID, existingStatus string
			var existingUntil int64
			sel := q.rebind(fmt.Sprintf(`SELECT id, status, unique_until_ns FROM %s WHERE unique_key = ?`, q.table))
			err := tx.QueryRow(txCtx, sel, uniqueKey.String).Scan(&existingID, &existingStatus, &existingUntil)
			if err == nil {
				active := existingStatus == statusPending || existingStatus == statusRunning ||
					(existingUntil > 0 && existingUntil > nowNs)
				if active {
					return jobs.ErrDuplicateJob
				}
				clr := q.rebind(fmt.Sprintf(`UPDATE %s SET unique_key = NULL WHERE id = ?`, q.table))
				if _, clrErr := tx.Exec(txCtx, clr, existingID); clrErr != nil {
					return clrErr
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}

		ins := q.rebind(fmt.Sprintf(`INSERT INTO %s (
			id, queue, name, payload, status, priority, attempt, max_retries,
			backoff_ns, max_backoff_ns, timeout_ns, lease_ns, worker_id,
			unique_key, unique_ttl_ns, unique_until_ns, available_at_ns, lease_expires_at_ns,
			enqueued_at_ns, failed_at_ns, last_error
		) VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, 0, ?, 0, '')`, q.table))

		_, err := tx.Exec(txCtx, ins,
			newID(), options.Queue, j.Name(), j.Payload(), statusPending, options.Priority, options.MaxRetries,
			int64(options.Backoff), int64(options.MaxBackoff), int64(options.Timeout), int64(options.LeaseDuration),
			uniqueKey, int64(options.UniqueTTL), uniqueUntilNs, availableNs, nowNs,
		)
		if err != nil {
			if isUniqueErr(err) {
				return jobs.ErrDuplicateJob
			}
			return err
		}
		return nil
	})
}

// Claim atomically reclaims expired leases and leases the highest-priority ready job to workerID.
func (q *Queue) Claim(ctx context.Context, workerID string, queueNames ...string) (*jobs.Delivery, error) {
	if len(queueNames) == 0 {
		queueNames = []string{"default"}
	}
	if q.dialect.Name() == "sqlite" {
		q.claimMu.Lock()
		defer q.claimMu.Unlock()
	}

	now := time.Now().UTC()
	nowNs := now.UnixNano()

	var claimed *jobs.Delivery

	err := database.WithTx(ctx, q.db, func(txCtx context.Context, tx database.Tx) error {
		if err := q.reclaimExpiredTx(txCtx, tx, nowNs); err != nil {
			return err
		}

		for _, qName := range queueNames {
			sel := fmt.Sprintf(`SELECT id, queue, name, payload, priority, attempt, max_retries,
				backoff_ns, max_backoff_ns, timeout_ns, lease_ns, unique_key, unique_ttl_ns, enqueued_at_ns
				FROM %s WHERE queue = ? AND status = ? AND available_at_ns <= ?
				ORDER BY priority DESC, available_at_ns ASC LIMIT 1`, q.table)
			if q.dialect.Name() == "postgres" || q.dialect.Name() == "mysql" {
				sel += " FOR UPDATE SKIP LOCKED"
			}
			sel = q.rebind(sel)

			var (
				id, queue, name                    string
				payload                            []byte
				priority, attempt, maxRetries      int
				backoffNs, maxBackoffNs, timeoutNs int64
				leaseNs, uniqueTTLNs, enqueuedAtNs int64
				uniqueKey                          sql.NullString
			)
			err := tx.QueryRow(txCtx, sel, qName, statusPending, nowNs).Scan(
				&id, &queue, &name, &payload, &priority, &attempt, &maxRetries,
				&backoffNs, &maxBackoffNs, &timeoutNs, &leaseNs, &uniqueKey, &uniqueTTLNs, &enqueuedAtNs,
			)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}

			leaseDur := time.Duration(leaseNs)
			if leaseDur <= 0 {
				leaseDur = 60 * time.Second
			}
			leaseExpNs := now.Add(leaseDur).UnixNano()
			newAttempt := attempt + 1

			upd := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, worker_id = ?, attempt = ?, lease_expires_at_ns = ?
				WHERE id = ? AND status = ?`, q.table))
			res, err := tx.Exec(txCtx, upd, statusRunning, workerID, newAttempt, leaseExpNs, id, statusPending)
			if err != nil {
				return err
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				continue
			}

			builtJob, buildErr := q.registry.Build(name, payload)
			if buildErr != nil {
				// Return job with failing Execute so Worker routes it via error/DLQ hooks cleanly
				builtJob = jobs.NewJob(name, payload, func(context.Context, []byte) error {
					return jobs.Permanent(buildErr)
				})
			}

			claimed = &jobs.Delivery{
				ID:    id,
				Queue: queue,
				Job:   builtJob,
				Options: jobs.JobOptions{
					Queue:         queue,
					MaxRetries:    maxRetries,
					Backoff:       time.Duration(backoffNs),
					MaxBackoff:    time.Duration(maxBackoffNs),
					Timeout:       time.Duration(timeoutNs),
					LeaseDuration: leaseDur,
					Priority:      priority,
					UniqueKey:     uniqueKey.String,
					UniqueTTL:     time.Duration(uniqueTTLNs),
				},
				Attempt:        newAttempt,
				EnqueuedAt:     time.Unix(0, enqueuedAtNs),
				LeaseExpiresAt: time.Unix(0, leaseExpNs),
			}
			return nil
		}

		return jobs.ErrQueueEmpty
	})

	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (q *Queue) reclaimExpiredTx(ctx context.Context, tx database.Tx, nowNs int64) error {
	// Move exhausted expired jobs to dead
	deadSQL := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, worker_id = '', failed_at_ns = ?, last_error = 'lease expired before completion',
		unique_key = CASE WHEN unique_ttl_ns <= 0 THEN NULL ELSE unique_key END
		WHERE status = ? AND lease_expires_at_ns <= ? AND attempt >= max_retries`, q.table))
	if _, err := tx.Exec(ctx, deadSQL, statusDead, nowNs, statusRunning, nowNs); err != nil {
		return err
	}

	// Return remaining expired jobs to pending
	requeueSQL := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, worker_id = '', available_at_ns = ?, lease_expires_at_ns = 0, last_error = 'lease expired before completion'
		WHERE status = ? AND lease_expires_at_ns <= ? AND attempt < max_retries`, q.table))
	_, err := tx.Exec(ctx, requeueSQL, statusPending, nowNs, statusRunning, nowNs)
	return err
}

// ExtendLease renews the lease expiration for an active running job owned by workerID.
func (q *Queue) ExtendLease(ctx context.Context, id, workerID string, lease time.Duration) error {
	if lease <= 0 {
		lease = 60 * time.Second
	}
	expNs := time.Now().UTC().Add(lease).UnixNano()
	upd := q.rebind(fmt.Sprintf(`UPDATE %s SET lease_expires_at_ns = ? WHERE id = ? AND worker_id = ? AND status = ?`, q.table))
	res, err := q.db.Exec(ctx, upd, expNs, id, workerID, statusRunning)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return jobs.ErrLeaseLost
	}
	return nil
}

// Ack marks a job completed (removing it unless a UniqueTTL dedup window remains active).
func (q *Queue) Ack(ctx context.Context, id, workerID string) error {
	nowNs := time.Now().UTC().UnixNano()
	if q.dialect.Name() == "sqlite" {
		q.claimMu.Lock()
		defer q.claimMu.Unlock()
	}

	return database.WithTx(ctx, q.db, func(txCtx context.Context, tx database.Tx) error {
		var uniqueUntilNs int64
		var uniqueKey sql.NullString
		sel := q.rebind(fmt.Sprintf(`SELECT unique_key, unique_until_ns FROM %s WHERE id = ? AND worker_id = ? AND status = ?`, q.table))
		err := tx.QueryRow(txCtx, sel, id, workerID, statusRunning).Scan(&uniqueKey, &uniqueUntilNs)
		if errors.Is(err, sql.ErrNoRows) {
			return jobs.ErrLeaseLost
		}
		if err != nil {
			return err
		}

		if uniqueKey.Valid && uniqueUntilNs > nowNs {
			upd := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, worker_id = '', lease_expires_at_ns = 0 WHERE id = ?`, q.table))
			_, err = tx.Exec(txCtx, upd, statusCompleted, id)
			return err
		}

		del := q.rebind(fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, q.table))
		_, err = tx.Exec(txCtx, del, id)
		return err
	})
}

// Nack releases a running job back to pending for retry at retryAt.
func (q *Queue) Nack(ctx context.Context, id, workerID string, retryAt time.Time, lastErr string) error {
	upd := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, worker_id = '', available_at_ns = ?, lease_expires_at_ns = 0, last_error = ?
		WHERE id = ? AND worker_id = ? AND status = ?`, q.table))
	res, err := q.db.Exec(ctx, upd, statusPending, retryAt.UTC().UnixNano(), lastErr, id, workerID, statusRunning)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return jobs.ErrLeaseLost
	}
	return nil
}

// Dead moves a permanently failed job into the dead-letter state.
func (q *Queue) Dead(ctx context.Context, id, workerID string, lastErr string) error {
	nowNs := time.Now().UTC().UnixNano()
	upd := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, worker_id = '', lease_expires_at_ns = 0, failed_at_ns = ?, last_error = ?,
		unique_key = CASE WHEN unique_ttl_ns <= 0 THEN NULL ELSE unique_key END
		WHERE id = ? AND worker_id = ? AND status = ?`, q.table))
	res, err := q.db.Exec(ctx, upd, statusDead, nowNs, lastErr, id, workerID, statusRunning)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return jobs.ErrLeaseLost
	}
	return nil
}

// Size returns the count of ready pending jobs in the specified queues.
func (q *Queue) Size(ctx context.Context, queueNames ...string) (int64, error) {
	if len(queueNames) == 0 {
		queueNames = []string{"default"}
	}
	nowNs := time.Now().UTC().UnixNano()

	if q.dialect.Name() == "sqlite" {
		q.claimMu.Lock()
		defer q.claimMu.Unlock()
	}

	var count int64
	err := database.WithTx(ctx, q.db, func(txCtx context.Context, tx database.Tx) error {
		if err := q.reclaimExpiredTx(txCtx, tx, nowNs); err != nil {
			return err
		}
		placeholders, queueArgs := queueInPlaceholders(queueNames)
		args := make([]any, 0, len(queueArgs)+2)
		args = append(args, statusPending, nowNs)
		args = append(args, queueArgs...)
		sqlStr := q.rebind(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE status = ? AND available_at_ns <= ? AND queue IN (%s)`,
			q.table, placeholders))
		return tx.QueryRow(txCtx, sqlStr, args...).Scan(&count)
	})
	return count, err
}

func queueInPlaceholders(queueNames []string) (string, []any) {
	placeholders := make([]string, len(queueNames))
	args := make([]any, len(queueNames))
	for i, name := range queueNames {
		placeholders[i] = "?"
		args[i] = name
	}
	return strings.Join(placeholders, ", "), args
}

// DeadSize returns the count of dead-letter jobs matching queueNames (or all if empty).
func (q *Queue) DeadSize(ctx context.Context, queueNames ...string) (int64, error) {
	var count int64
	if len(queueNames) == 0 {
		sqlStr := q.rebind(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE status = ?`, q.table))
		err := q.db.QueryRow(ctx, sqlStr, statusDead).Scan(&count)
		return count, err
	}

	placeholders, queueArgs := queueInPlaceholders(queueNames)
	args := make([]any, 0, len(queueArgs)+1)
	args = append(args, statusDead)
	args = append(args, queueArgs...)
	sqlStr := q.rebind(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE status = ? AND queue IN (%s)`,
		q.table, placeholders))
	err := q.db.QueryRow(ctx, sqlStr, args...).Scan(&count)
	return count, err
}

// ListDead returns up to limit dead-letter jobs ordered newest-failed first.
func (q *Queue) ListDead(ctx context.Context, limit int, queueNames ...string) ([]jobs.DeadJob, error) {
	if limit <= 0 {
		limit = 50
	}

	var sqlStr string
	args := make([]any, 0, len(queueNames)+2)
	args = append(args, statusDead)

	if len(queueNames) == 0 {
		sqlStr = fmt.Sprintf(`SELECT id, queue, name, payload, priority, attempt, max_retries,
			backoff_ns, max_backoff_ns, timeout_ns, lease_ns, last_error, failed_at_ns, enqueued_at_ns
			FROM %s WHERE status = ? ORDER BY failed_at_ns DESC LIMIT ?`, q.table)
	} else {
		placeholders, queueArgs := queueInPlaceholders(queueNames)
		args = append(args, queueArgs...)
		sqlStr = fmt.Sprintf(`SELECT id, queue, name, payload, priority, attempt, max_retries,
			backoff_ns, max_backoff_ns, timeout_ns, lease_ns, last_error, failed_at_ns, enqueued_at_ns
			FROM %s WHERE status = ? AND queue IN (%s) ORDER BY failed_at_ns DESC LIMIT ?`,
			q.table, placeholders)
	}
	args = append(args, limit)

	rows, err := q.db.Query(ctx, q.rebind(sqlStr), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]jobs.DeadJob, 0)
	for rows.Next() {
		var (
			d                                  jobs.DeadJob
			priority, maxRetries               int
			backoffNs, maxBackoffNs, timeoutNs int64
			leaseNs, failedAtNs, enqueuedAtNs  int64
		)
		if err := rows.Scan(
			&d.ID, &d.Queue, &d.Name, &d.Payload, &priority, &d.Attempts, &maxRetries,
			&backoffNs, &maxBackoffNs, &timeoutNs, &leaseNs, &d.LastError, &failedAtNs, &enqueuedAtNs,
		); err != nil {
			return nil, err
		}
		d.Options = jobs.JobOptions{
			Queue:         d.Queue,
			MaxRetries:    maxRetries,
			Backoff:       time.Duration(backoffNs),
			MaxBackoff:    time.Duration(maxBackoffNs),
			Timeout:       time.Duration(timeoutNs),
			LeaseDuration: time.Duration(leaseNs),
			Priority:      priority,
		}
		d.FailedAt = time.Unix(0, failedAtNs)
		d.EnqueuedAt = time.Unix(0, enqueuedAtNs)
		out = append(out, d)
	}
	return out, rows.Err()
}

// ReplayDead moves a dead-letter job back to pending with attempt reset to 0.
func (q *Queue) ReplayDead(ctx context.Context, id string) error {
	nowNs := time.Now().UTC().UnixNano()
	upd := q.rebind(fmt.Sprintf(`UPDATE %s SET status = ?, attempt = 0, failed_at_ns = 0, last_error = '', available_at_ns = ?
		WHERE id = ? AND status = ?`, q.table))
	res, err := q.db.Exec(ctx, upd, statusPending, nowNs, id, statusDead)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return jobs.ErrJobNotFound
	}
	return nil
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate") || strings.Contains(msg, "23505")
}

var _ jobs.Queue = (*Queue)(nil)
