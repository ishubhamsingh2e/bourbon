package database

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
)

type dbCtxKey struct{}

// WithDB attaches a primary database handle to ctx for downstream queries and services.
func WithDB(ctx context.Context, db DB) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, dbCtxKey{}, db)
}

// DBFromContext returns the DB attached to ctx via WithDB, or nil if none exists.
func DBFromContext(ctx context.Context) DB {
	if ctx == nil {
		return nil
	}
	if db, ok := ctx.Value(dbCtxKey{}).(DB); ok {
		return db
	}
	return nil
}

// From resolves the active transaction in ctx (from InTx/WithTx) first, or the context DB.
func From(ctx context.Context) Queryer {
	if tx := TxFromContext(ctx); tx != nil {
		return tx
	}
	return DBFromContext(ctx)
}

// ExecerFrom resolves the active transaction in ctx first, or the context DB for writes.
func ExecerFrom(ctx context.Context) Execer {
	if tx := TxFromContext(ctx); tx != nil {
		return tx
	}
	return DBFromContext(ctx)
}

// ReadFrom resolves the active transaction (for read-your-writes consistency) or the DB replica pool.
func ReadFrom(ctx context.Context) Queryer {
	if tx := TxFromContext(ctx); tx != nil {
		return tx
	}
	if db := DBFromContext(ctx); db != nil {
		if rep := db.Replica(); rep != nil {
			return rep
		}
		return db
	}
	return nil
}

// URLOpener opens a database.DB from a connection string or URL.
type URLOpener func(rawURL string) (DB, error)

var (
	openersMu sync.RWMutex
	openers   = make(map[string]URLOpener)
)

// RegisterOpener registers a URL scheme opener (e.g., "sqlite", "postgres", "mysql").
func RegisterOpener(scheme string, fn URLOpener) {
	if fn == nil {
		return
	}
	openersMu.Lock()
	openers[strings.ToLower(strings.TrimSpace(scheme))] = fn
	openersMu.Unlock()
}

// OpenURL opens a DB using a registered driver matching the URL scheme or DSN format.
func OpenURL(rawURL string) (DB, error) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return nil, fmt.Errorf("database: connection URL cannot be empty")
	}

	scheme := detectScheme(raw)
	openersMu.RLock()
	fn, ok := openers[scheme]
	openersMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("database: no driver registered for URL scheme %q (import bourbon/adapters/%s)", scheme, scheme)
	}
	return fn(raw)
}

func detectScheme(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "file:"), lower == ":memory:":
		return "sqlite"
	case strings.Contains(lower, "://"):
		if u, err := url.Parse(raw); err == nil && u.Scheme != "" {
			s := strings.ToLower(u.Scheme)
			switch s {
			case "postgresql", "pgx":
				return "postgres"
			case "sqlite3":
				return "sqlite"
			case "mariadb":
				return "mysql"
			default:
				return s
			}
		}
	case strings.Contains(lower, "@tcp("):
		return "mysql"
	case strings.HasSuffix(lower, ".db"), strings.HasSuffix(lower, ".sqlite"), strings.HasSuffix(lower, ".sqlite3"):
		return "sqlite"
	}
	return "sqlite"
}
