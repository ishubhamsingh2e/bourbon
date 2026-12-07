package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

// TxFunc defines the callback executed within a managed transaction.
type TxFunc func(ctx context.Context, tx Tx) error

// TxHookFunc defines a callback executed after transaction commit or rollback.
type TxHookFunc func(ctx context.Context) error

type txCtxKey struct{}

type txState struct {
	tx            Tx
	depth         int
	mu            sync.Mutex
	afterCommit   []TxHookFunc
	afterRollback []TxHookFunc
}

// TxFromContext returns the active transaction attached to ctx, or nil if none exists.
func TxFromContext(ctx context.Context) Tx {
	if ctx == nil {
		return nil
	}
	if st, ok := ctx.Value(txCtxKey{}).(*txState); ok && st != nil {
		return st.tx
	}
	return nil
}

// AfterCommit registers fn to run after the active transaction commits (or immediately if not in a transaction).
func AfterCommit(ctx context.Context, fn TxHookFunc) {
	if fn == nil {
		return
	}
	if ctx != nil {
		if st, ok := ctx.Value(txCtxKey{}).(*txState); ok && st != nil {
			st.mu.Lock()
			st.afterCommit = append(st.afterCommit, fn)
			st.mu.Unlock()
			return
		}
	}
	_ = fn(ctx)
}

// AfterRollback registers fn to run if the active transaction rolls back.
func AfterRollback(ctx context.Context, fn TxHookFunc) {
	if fn == nil || ctx == nil {
		return
	}
	if st, ok := ctx.Value(txCtxKey{}).(*txState); ok && st != nil {
		st.mu.Lock()
		st.afterRollback = append(st.afterRollback, fn)
		st.mu.Unlock()
	}
}

// InTx executes fn inside a context-propagated transaction (supporting nested savepoints and AfterCommit hooks).
func InTx(ctx context.Context, db DB, fn func(ctx context.Context) error, opts ...*sql.TxOptions) error {
	return WithTx(ctx, db, func(txCtx context.Context, _ Tx) error {
		return fn(txCtx)
	}, opts...)
}

// WithTx executes fn within a managed transaction, propagating Tx in ctx and supporting nested SAVEPOINTs.
func WithTx(ctx context.Context, db DB, fn TxFunc, opts ...*sql.TxOptions) (err error) {
	if existing, ok := ctx.Value(txCtxKey{}).(*txState); ok && existing != nil {
		return withSavepoint(ctx, existing, fn)
	}

	var txOpts *sql.TxOptions
	if len(opts) > 0 {
		txOpts = opts[0]
	}

	tx, err := db.BeginTx(ctx, txOpts)
	if err != nil {
		return fmt.Errorf("database: failed to begin transaction: %w", err)
	}

	state := &txState{tx: tx, depth: 0}
	if DBFromContext(ctx) == nil {
		ctx = WithDB(ctx, db)
	}
	txCtx := context.WithValue(ctx, txCtxKey{}, state)

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			runHooks(ctx, state.afterRollback)
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
			runHooks(ctx, state.afterRollback)
			return
		}
		if commitErr := tx.Commit(); commitErr != nil {
			err = fmt.Errorf("database: failed to commit transaction: %w", commitErr)
			runHooks(ctx, state.afterRollback)
			return
		}
		err = runHooks(ctx, state.afterCommit)
	}()

	err = fn(txCtx, tx)
	return err
}

func withSavepoint(ctx context.Context, parent *txState, fn TxFunc) (err error) {
	parent.mu.Lock()
	parent.depth++
	spName := fmt.Sprintf("bourbon_sp_%d", parent.depth)
	parent.mu.Unlock()

	if _, spErr := parent.tx.Exec(ctx, "SAVEPOINT "+spName); spErr != nil {
		return fmt.Errorf("database: failed creating savepoint %s: %w", spName, spErr)
	}

	defer func() {
		if p := recover(); p != nil {
			_, _ = parent.tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+spName)
			panic(p)
		}
		if err != nil {
			_, _ = parent.tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+spName)
			return
		}
		_, _ = parent.tx.Exec(ctx, "RELEASE SAVEPOINT "+spName)
	}()

	err = fn(ctx, parent.tx)
	return err
}

func runHooks(ctx context.Context, hooks []TxHookFunc) error {
	var errs []error
	for _, h := range hooks {
		if hErr := h(ctx); hErr != nil {
			errs = append(errs, hErr)
		}
	}
	return errors.Join(errs...)
}

// WithRetryTx retries WithTx on ErrDeadlock up to maxRetries times with short backoff.
func WithRetryTx(ctx context.Context, db DB, maxRetries int, fn TxFunc, opts ...*sql.TxOptions) error {
	if maxRetries < 1 {
		maxRetries = 1
	}
	var err error
	for attempt := 0; attempt < maxRetries; attempt++ {
		err = WithTx(ctx, db, fn, opts...)
		if err == nil || !errors.Is(err, ErrDeadlock) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 15 * time.Millisecond):
		}
	}
	return err
}
