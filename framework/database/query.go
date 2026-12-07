package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/georgysavva/scany/v2/sqlscan"
)

// Queryer defines operations for executing SQL read queries.
type Queryer interface {
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) *sql.Row
}

// Execer defines operations for executing SQL write queries.
type Execer interface {
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Params represents key-value named parameters for raw queries.
type Params map[string]any

// PageRequest defines pagination bounds for QueryPage.
type PageRequest struct {
	Page     int
	PageSize int
	MaxSize  int
}

// Page holds a paginated slice of query results.
type Page[T any] struct {
	Items    []T  `json:"items"`
	Page     int  `json:"page"`
	PageSize int  `json:"page_size"`
	HasMore  bool `json:"has_more"`
}

// WithQueryTimeout wraps ctx with a timeout if d > 0.
func WithQueryTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// AllowIdentifier validates input against an explicit allowlist of safe SQL column/table identifiers.
func AllowIdentifier(input string, allowed ...string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || !slices.Contains(allowed, trimmed) {
		return "", fmt.Errorf("database: identifier %q is not in allowlist", input)
	}
	return trimmed, nil
}

// In safely expands slice arguments into (?, ?, ...) placeholders for SQL IN clauses.
func In(query string, args ...any) (string, []any, error) {
	var outQuery strings.Builder
	outArgs := make([]any, 0, len(args))
	argIdx := 0

	for i := 0; i < len(query); i++ {
		if query[i] == '?' && argIdx < len(args) {
			arg := args[argIdx]
			argIdx++

			rv := reflect.ValueOf(arg)
			if rv.IsValid() && rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() != reflect.Uint8 {
				n := rv.Len()
				if n == 0 {
					return "", nil, errors.New("database: empty slice passed to In()")
				}
				for j := 0; j < n; j++ {
					if j > 0 {
						outQuery.WriteString(", ")
					}
					outQuery.WriteByte('?')
					outArgs = append(outArgs, rv.Index(j).Interface())
				}
				continue
			}
			outQuery.WriteByte('?')
			outArgs = append(outArgs, arg)
			continue
		}
		outQuery.WriteByte(query[i])
	}

	for argIdx < len(args) {
		outArgs = append(outArgs, args[argIdx])
		argIdx++
	}

	return outQuery.String(), outArgs, nil
}

type queryAdapter struct {
	q Queryer
}

func (a *queryAdapter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if qc, ok := a.q.(interface {
		QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	}); ok {
		return qc.QueryContext(ctx, query, args...)
	}
	return a.q.Query(ctx, query, args...)
}

func resolveQueryer(ctx context.Context, q Queryer) Queryer {
	if _, isDB := q.(DB); isDB {
		if tx := TxFromContext(ctx); tx != nil {
			return tx
		}
	}
	return q
}

func resolveExecer(ctx context.Context, e Execer) Execer {
	if _, isDB := e.(DB); isDB {
		if tx := TxFromContext(ctx); tx != nil {
			return tx
		}
	}
	return e
}

func toSQLScanQuerier(q Queryer) sqlscan.Querier {
	if qc, ok := q.(sqlscan.Querier); ok {
		return qc
	}
	return &queryAdapter{q: q}
}

// QueryAll executes a raw SQL query with safe parameter bindings and scans the resulting rows into a slice of type T.
func QueryAll[T any](ctx context.Context, q Queryer, query string, args ...any) ([]T, error) {
	if q == nil {
		return nil, errors.New("database: queryer cannot be nil")
	}
	q = resolveQueryer(ctx, q)

	normQuery, normArgs, err := normalizeParams(query, args)
	if err != nil {
		return nil, fmt.Errorf("database: query error: %w", err)
	}

	var results []T
	querier := toSQLScanQuerier(q)
	if err := sqlscan.Select(ctx, querier, &results, normQuery, normArgs...); err != nil {
		return nil, err
	}

	if results == nil {
		results = make([]T, 0)
	}
	return results, nil
}

// QueryOne executes a raw SQL query and scans a single resulting row into type T.
func QueryOne[T any](ctx context.Context, q Queryer, query string, args ...any) (*T, error) {
	if q == nil {
		return nil, errors.New("database: queryer cannot be nil")
	}
	q = resolveQueryer(ctx, q)

	normQuery, normArgs, err := normalizeParams(query, args)
	if err != nil {
		return nil, fmt.Errorf("database: query error: %w", err)
	}

	var result T
	querier := toSQLScanQuerier(q)
	if err := sqlscan.Get(ctx, querier, &result, normQuery, normArgs...); err != nil {
		if sqlscan.NotFound(err) || errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	return &result, nil
}

// Stream executes a raw SQL query and iterates rows one-by-one into fn in constant memory.
func Stream[T any](ctx context.Context, q Queryer, query string, fn func(T) error, args ...any) error {
	if q == nil {
		return errors.New("database: queryer cannot be nil")
	}
	q = resolveQueryer(ctx, q)

	normQuery, normArgs, err := normalizeParams(query, args)
	if err != nil {
		return fmt.Errorf("database: stream error: %w", err)
	}

	rows, err := q.Query(ctx, normQuery, normArgs...)
	if err != nil {
		return err
	}
	defer rows.Close()

	scanner := sqlscan.NewRowScanner(rows)
	for rows.Next() {
		var item T
		if err := scanner.Scan(&item); err != nil {
			return err
		}
		if err := fn(item); err != nil {
			return err
		}
	}
	return rows.Err()
}

// QueryPage executes a raw SELECT query with safe bounded LIMIT/OFFSET pagination.
func QueryPage[T any](ctx context.Context, q Queryer, baseQuery string, req PageRequest, args ...any) (Page[T], error) {
	page := req.Page
	if page < 1 {
		page = 1
	}
	size := req.PageSize
	if size < 1 {
		size = 20
	}
	maxSize := req.MaxSize
	if maxSize <= 0 {
		maxSize = 100
	}
	if size > maxSize {
		size = maxSize
	}

	offset := (page - 1) * size
	pagedSQL := fmt.Sprintf("%s LIMIT %d OFFSET %d", strings.TrimSpace(baseQuery), size+1, offset)
	items, err := QueryAll[T](ctx, q, pagedSQL, args...)
	if err != nil {
		return Page[T]{}, err
	}

	hasMore := len(items) > size
	if hasMore {
		items = items[:size]
	}

	return Page[T]{
		Items:    items,
		Page:     page,
		PageSize: size,
		HasMore:  hasMore,
	}, nil
}

// Exec executes a SQL write statement with safe parameter bindings.
func Exec(ctx context.Context, e Execer, query string, args ...any) (sql.Result, error) {
	if e == nil {
		return nil, errors.New("database: execer cannot be nil")
	}
	e = resolveExecer(ctx, e)

	normQuery, normArgs, err := normalizeParams(query, args)
	if err != nil {
		return nil, fmt.Errorf("database: exec error: %w", err)
	}

	return e.Exec(ctx, normQuery, normArgs...)
}

// RawQuery represents a fluent query builder for raw parameterized SQL statements.
type RawQuery struct {
	q     Queryer
	e     Execer
	query string
	args  []any
	err   error
}

// Raw creates a fluent raw SQL query statement with positional or named parameters.
func Raw(target any, query string, args ...any) *RawQuery {
	rq := &RawQuery{
		query: query,
	}

	if q, ok := target.(Queryer); ok {
		rq.q = q
	}
	if e, ok := target.(Execer); ok {
		rq.e = e
	}

	normQuery, normArgs, err := normalizeParams(query, args)
	if err != nil {
		rq.err = err
		return rq
	}

	rq.query = normQuery
	rq.args = normArgs
	return rq
}

// ScanOne scans a single row into the destination struct or primitive pointer.
func (r *RawQuery) ScanOne(ctx context.Context, dst any) error {
	if r.err != nil {
		return r.err
	}
	if r.q == nil {
		return errors.New("database: queryer not available on raw query")
	}

	querier := toSQLScanQuerier(resolveQueryer(ctx, r.q))
	if err := sqlscan.Get(ctx, querier, dst, r.query, r.args...); err != nil {
		if sqlscan.NotFound(err) || errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// ScanAll scans multiple rows into the destination slice pointer.
func (r *RawQuery) ScanAll(ctx context.Context, dst any) error {
	if r.err != nil {
		return r.err
	}
	if r.q == nil {
		return errors.New("database: queryer not available on raw query")
	}

	querier := toSQLScanQuerier(resolveQueryer(ctx, r.q))
	return sqlscan.Select(ctx, querier, dst, r.query, r.args...)
}

// Exec executes the raw query as a write statement.
func (r *RawQuery) Exec(ctx context.Context) (sql.Result, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.e == nil {
		return nil, errors.New("database: execer not available on raw query")
	}

	return resolveExecer(ctx, r.e).Exec(ctx, r.query, r.args...)
}

func normalizeParams(query string, args []any) (string, []any, error) {
	if len(args) == 0 {
		return query, args, nil
	}

	if len(args) == 1 && args[0] != nil {
		val := reflect.ValueOf(args[0])
		if val.Kind() == reflect.Map {
			paramsMap := make(map[string]any)
			for _, key := range val.MapKeys() {
				if key.Kind() == reflect.String {
					paramsMap[key.String()] = val.MapIndex(key).Interface()
				}
			}
			return bindNamed(query, paramsMap)
		}
	}

	return query, args, nil
}

func bindNamed(query string, params map[string]any) (string, []any, error) {
	var out strings.Builder
	var boundArgs []any
	var missing []string

	inSingleQuote := false
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if ch == '\'' {
			inSingleQuote = !inSingleQuote
			out.WriteByte(ch)
			continue
		}
		if inSingleQuote {
			out.WriteByte(ch)
			continue
		}

		// Skip Postgres ::type casts
		if ch == ':' && i+1 < len(query) && query[i+1] == ':' {
			out.WriteString("::")
			i++
			continue
		}

		if ch == ':' && i+1 < len(query) && isIdentStart(query[i+1]) {
			j := i + 1
			for j < len(query) && isIdentChar(query[j]) {
				j++
			}
			name := query[i+1 : j]
			val, exists := params[name]
			if !exists {
				missing = append(missing, name)
				out.WriteString(query[i:j])
			} else {
				boundArgs = append(boundArgs, val)
				out.WriteByte('?')
			}
			i = j - 1
			continue
		}

		out.WriteByte(ch)
	}

	if len(missing) > 0 {
		return "", nil, fmt.Errorf("missing named parameters: %s", strings.Join(missing, ", "))
	}
	return out.String(), boundArgs, nil
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentChar(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}
