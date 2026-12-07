// Package sqladapter provides a shared connection pool, round-robin replica routing, and lifecycle base for SQL drivers.
package sqladapter

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
)

// DB wraps primary, replica, and named *sql.DB pools implementing database.DB.
type DB struct {
	primary    *sql.DB
	driverName string
	replicas   []*sql.DB
	named      map[string]*sql.DB
	mu         sync.RWMutex
	replicaIdx atomic.Uint64
}

// New constructs a shared SQL adapter wrapping primary and optional read replicas.
func New(driverName string, primary *sql.DB, replicas ...*sql.DB) *DB {
	return &DB{
		primary:    primary,
		driverName: driverName,
		replicas:   replicas,
		named:      make(map[string]*sql.DB),
	}
}

// SQLDB returns the underlying primary *sql.DB pool (for external tools like otelsql).
func (d *DB) SQLDB() *sql.DB {
	return d.primary
}

// DriverName returns the SQL driver/dialect name.
func (d *DB) DriverName() string {
	return d.driverName
}

// Stats returns connection pool statistics for readiness and observability probes.
func (d *DB) Stats() sql.DBStats {
	return d.primary.Stats()
}

// Ping verifies primary database connectivity.
func (d *DB) Ping(ctx context.Context) error {
	return d.primary.PingContext(ctx)
}

// PingWithRetry pings the database with linear backoff until connected or ctx expires.
func (d *DB) PingWithRetry(ctx context.Context, attempts int, delay time.Duration) error {
	if attempts < 1 {
		attempts = 1
	}
	var err error
	for i := 0; i < attempts; i++ {
		if err = d.primary.PingContext(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return err
}

// Close closes primary, replica, and named connection pools.
func (d *DB) Close() error {
	var errs []error
	if d.primary != nil {
		if err := d.primary.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	for _, rep := range d.replicas {
		if rep != nil {
			if err := rep.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	d.mu.RLock()
	for _, named := range d.named {
		if named != nil {
			if err := named.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	d.mu.RUnlock()
	return errors.Join(errs...)
}

// Exec executes a write statement on the primary pool.
func (d *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.primary.ExecContext(ctx, query, args...)
}

// Query executes a read query on the primary pool.
func (d *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.primary.QueryContext(ctx, query, args...)
}

// QueryRow executes a single-row read query on the primary pool.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return d.primary.QueryRowContext(ctx, query, args...)
}

// BeginTx starts a transaction on the primary pool.
func (d *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	tx, err := d.primary.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx}, nil
}

// Replica returns a read replica using round-robin selection, or primary if none are configured.
func (d *DB) Replica() database.DB {
	if len(d.replicas) == 0 {
		return d
	}
	idx := d.replicaIdx.Add(1) - 1
	rep := d.replicas[idx%uint64(len(d.replicas))]
	return New(d.driverName, rep)
}

// RegisterConnection binds a named connection pool.
func (d *DB) RegisterConnection(name string, pool *sql.DB) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.named[name] = pool
}

// Connection returns a named connection pool.
func (d *DB) Connection(name string) (database.DB, error) {
	d.mu.RLock()
	pool, ok := d.named[name]
	d.mu.RUnlock()
	if !ok {
		return nil, database.ErrConnectionNotFound
	}
	return New(d.driverName, pool), nil
}

// Tx wraps *sql.Tx implementing database.Tx.
type Tx struct {
	tx *sql.Tx
}

func (t *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, query, args...)
}

func (t *Tx) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, query, args...)
}

func (t *Tx) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, query, args...)
}

func (t *Tx) Commit() error {
	return t.tx.Commit()
}

func (t *Tx) Rollback() error {
	return t.tx.Rollback()
}

var _ database.DB = (*DB)(nil)
var _ database.Tx = (*Tx)(nil)
