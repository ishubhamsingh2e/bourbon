package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/model"
)

// SQLStore is a generic SQL Repository[T, ID] built from model metadata and database.DB.
// Embed *SQLStore[T, ID] in custom repositories to inherit CRUD/pagination/Tx behavior while overriding or adding SQL methods.
type SQLStore[T any, ID any] struct {
	db      database.DB
	tx      database.Tx
	dialect dialect.Dialect
	meta    *model.ModelMeta
	columns []string
}

// NewSQLStore initializes a generic SQLStore inspecting entity type T via model.Inspect.
func NewSQLStore[T any, ID any](db database.DB, d dialect.Dialect) (*SQLStore[T, ID], error) {
	if db == nil {
		return nil, errors.New("repository: db cannot be nil")
	}

	var zero T
	meta := model.Inspect(zero)
	if meta == nil || len(meta.Fields) == 0 || meta.PrimaryCol == "" {
		return nil, fmt.Errorf("repository: invalid entity type %T for SQLStore", zero)
	}

	if d == nil {
		d = resolveDialect(context.Background(), db, nil)
	}

	cols := make([]string, len(meta.Fields))
	for i, f := range meta.Fields {
		cols[i] = f.Column
	}

	return &SQLStore[T, ID]{
		db:      db,
		dialect: d,
		meta:    meta,
		columns: cols,
	}, nil
}

// DB returns the underlying database.DB handle for custom queries.
func (s *SQLStore[T, ID]) DB() database.DB {
	return s.db
}

// Dialect returns the active SQL dialect.
func (s *SQLStore[T, ID]) Dialect() dialect.Dialect {
	return s.dialect
}

// Table returns the mapped SQL table name for T.
func (s *SQLStore[T, ID]) Table() string {
	return s.meta.TableName
}

// Columns returns a copy of the mapped SQL column names.
func (s *SQLStore[T, ID]) Columns() []string {
	out := make([]string, len(s.columns))
	copy(out, s.columns)
	return out
}

// Queryer resolves the bound transaction, context-propagated InTx transaction, or primary database.
func (s *SQLStore[T, ID]) Queryer(ctx context.Context) database.Queryer {
	if s.tx != nil {
		return s.tx
	}
	if tx := database.TxFromContext(ctx); tx != nil {
		return tx
	}
	return s.db
}

// Execer resolves the bound transaction, context-propagated InTx transaction, or primary database.
func (s *SQLStore[T, ID]) Execer(ctx context.Context) database.Execer {
	if s.tx != nil {
		return s.tx
	}
	if tx := database.TxFromContext(ctx); tx != nil {
		return tx
	}
	return s.db
}

// WithTx returns a transaction-scoped Repository[T, ID] sharing metadata and dialect.
func (s *SQLStore[T, ID]) WithTx(tx database.Tx) Repository[T, ID] {
	return &SQLStore[T, ID]{
		db:      s.db,
		tx:      tx,
		dialect: s.dialect,
		meta:    s.meta,
		columns: s.columns,
	}
}

// Query starts a fluent Builder[T] bound to this store's DB/Tx and Dialect.
func (s *SQLStore[T, ID]) Query() *Builder[T] {
	return &Builder[T]{
		db:      s.db,
		tx:      s.tx,
		dialect: s.dialect,
		meta:    s.meta,
		columns: s.columns,
	}
}

func (s *SQLStore[T, ID]) quotedSelectColumns() string {
	q := make([]string, len(s.columns))
	for i, c := range s.columns {
		q[i] = s.dialect.QuoteIdentifier(c)
	}
	return strings.Join(q, ", ")
}

func (s *SQLStore[T, ID]) FindByID(ctx context.Context, id ID) (*T, error) {
	return s.Query().WhereEq(s.meta.PrimaryCol, id).First(ctx)
}

func (s *SQLStore[T, ID]) FindAll(ctx context.Context) ([]T, error) {
	return s.Query().Get(ctx)
}

// Page returns paginated entities sorted by an allowlisted column (defaults to primary key).
func (s *SQLStore[T, ID]) Page(ctx context.Context, sortBy string, req database.PageRequest) (database.Page[T], error) {
	orderCol := s.meta.PrimaryCol
	if sortBy != "" {
		allowed, err := database.AllowIdentifier(sortBy, s.columns...)
		if err != nil {
			return database.Page[T]{}, err
		}
		orderCol = allowed
	}
	return s.Query().OrderBy(orderCol, "ASC").Page(ctx, req)
}

func (s *SQLStore[T, ID]) insertFields(rv reflect.Value) ([]model.FieldMeta, []any) {
	fields := make([]model.FieldMeta, 0, len(s.meta.Fields))
	args := make([]any, 0, len(s.meta.Fields))
	for _, f := range s.meta.Fields {
		fv := rv.FieldByName(f.Name)
		if f.HasDefault && fv.IsZero() {
			continue
		}
		fields = append(fields, f)
		args = append(args, fv.Interface())
	}
	return fields, args
}

func (s *SQLStore[T, ID]) Create(ctx context.Context, entity *T) error {
	if entity == nil {
		return errors.New("repository: entity cannot be nil")
	}

	rv := reflect.ValueOf(entity).Elem()
	fields, args := s.insertFields(rv)
	if len(fields) == 0 {
		return errors.New("repository: no insertable fields")
	}

	cols := make([]string, len(fields))
	placeholders := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = s.dialect.QuoteIdentifier(f.Column)
		placeholders[i] = "?"
	}

	query := s.dialect.Rebind(fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		s.dialect.QuoteIdentifier(s.meta.TableName),
		strings.Join(cols, ", "),
		strings.Join(placeholders, ", "),
	))
	_, err := database.Exec(ctx, s.Execer(ctx), query, args...)
	return err
}

// CreateMany batch-inserts entities in a single multi-row INSERT statement.
func (s *SQLStore[T, ID]) CreateMany(ctx context.Context, entities []T) error {
	if len(entities) == 0 {
		return nil
	}
	firstRV := reflect.ValueOf(&entities[0]).Elem()
	fields, _ := s.insertFields(firstRV)
	if len(fields) == 0 {
		return errors.New("repository: no insertable fields")
	}

	cols := make([]string, len(fields))
	rowPlaceholders := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = s.dialect.QuoteIdentifier(f.Column)
		rowPlaceholders[i] = "?"
	}
	tuple := "(" + strings.Join(rowPlaceholders, ", ") + ")"

	tuples := make([]string, len(entities))
	args := make([]any, 0, len(entities)*len(fields))
	for i := range entities {
		tuples[i] = tuple
		rv := reflect.ValueOf(&entities[i]).Elem()
		for _, f := range fields {
			args = append(args, rv.FieldByName(f.Name).Interface())
		}
	}

	query := s.dialect.Rebind(fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES %s",
		s.dialect.QuoteIdentifier(s.meta.TableName),
		strings.Join(cols, ", "),
		strings.Join(tuples, ", "),
	))
	_, err := database.Exec(ctx, s.Execer(ctx), query, args...)
	return err
}

// Upsert inserts entity or updates updateCols on conflict with conflictCols.
func (s *SQLStore[T, ID]) Upsert(ctx context.Context, entity *T, conflictCols []string, updateCols ...string) error {
	if entity == nil {
		return errors.New("repository: entity cannot be nil")
	}
	if len(conflictCols) == 0 {
		conflictCols = []string{s.meta.PrimaryCol}
	}

	rv := reflect.ValueOf(entity).Elem()
	fields, args := s.insertFields(rv)
	cols := make([]string, len(fields))
	placeholders := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = s.dialect.QuoteIdentifier(f.Column)
		placeholders[i] = "?"
	}

	if len(updateCols) == 0 {
		conflictSet := make(map[string]struct{}, len(conflictCols))
		for _, cc := range conflictCols {
			conflictSet[cc] = struct{}{}
		}
		for _, f := range fields {
			if _, isConflict := conflictSet[f.Column]; !isConflict {
				updateCols = append(updateCols, f.Column)
			}
		}
	}

	var clause string
	if s.dialect.QuoteIdentifier("x") == "`x`" {
		// MySQL ON DUPLICATE KEY UPDATE
		if len(updateCols) == 0 {
			clause = fmt.Sprintf(" ON DUPLICATE KEY UPDATE %s = %s",
				s.dialect.QuoteIdentifier(s.meta.PrimaryCol),
				s.dialect.QuoteIdentifier(s.meta.PrimaryCol),
			)
		} else {
			sets := make([]string, len(updateCols))
			for i, uc := range updateCols {
				q := s.dialect.QuoteIdentifier(uc)
				sets[i] = fmt.Sprintf("%s = VALUES(%s)", q, q)
			}
			clause = " ON DUPLICATE KEY UPDATE " + strings.Join(sets, ", ")
		}
	} else {
		qConflict := make([]string, len(conflictCols))
		for i, cc := range conflictCols {
			qConflict[i] = s.dialect.QuoteIdentifier(cc)
		}
		if len(updateCols) == 0 {
			clause = fmt.Sprintf(" ON CONFLICT (%s) DO NOTHING", strings.Join(qConflict, ", "))
		} else {
			sets := make([]string, len(updateCols))
			for i, uc := range updateCols {
				q := s.dialect.QuoteIdentifier(uc)
				sets[i] = fmt.Sprintf("%s = EXCLUDED.%s", q, q)
			}
			clause = fmt.Sprintf(" ON CONFLICT (%s) DO UPDATE SET %s", strings.Join(qConflict, ", "), strings.Join(sets, ", "))
		}
	}

	query := s.dialect.Rebind(fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)%s",
		s.dialect.QuoteIdentifier(s.meta.TableName),
		strings.Join(cols, ", "),
		strings.Join(placeholders, ", "),
		clause,
	))
	_, err := database.Exec(ctx, s.Execer(ctx), query, args...)
	return err
}

func (s *SQLStore[T, ID]) Update(ctx context.Context, entity *T) error {
	if entity == nil {
		return errors.New("repository: entity cannot be nil")
	}

	rv := reflect.ValueOf(entity).Elem()
	sets := make([]string, 0, len(s.meta.Fields))
	args := make([]any, 0, len(s.meta.Fields))
	var pkVal any

	for _, f := range s.meta.Fields {
		val := rv.FieldByName(f.Name).Interface()
		if f.Column == s.meta.PrimaryCol {
			pkVal = val
			continue
		}
		sets = append(sets, s.dialect.QuoteIdentifier(f.Column)+" = ?")
		args = append(args, val)
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, pkVal)

	query := s.dialect.Rebind(fmt.Sprintf(
		"UPDATE %s SET %s WHERE %s = ?",
		s.dialect.QuoteIdentifier(s.meta.TableName),
		strings.Join(sets, ", "),
		s.dialect.QuoteIdentifier(s.meta.PrimaryCol),
	))
	res, err := database.Exec(ctx, s.Execer(ctx), query, args...)
	if err != nil {
		return err
	}
	if affected, err := res.RowsAffected(); err == nil && affected == 0 {
		return database.ErrNotFound
	}
	return nil
}

func (s *SQLStore[T, ID]) Delete(ctx context.Context, id ID) error {
	if s.meta.SoftDeleteCol != "" {
		n, err := s.Query().WhereEq(s.meta.PrimaryCol, id).Update(ctx, map[string]any{
			s.meta.SoftDeleteCol: time.Now().UTC(),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return database.ErrNotFound
		}
		return nil
	}
	query := s.dialect.Rebind(fmt.Sprintf(
		"DELETE FROM %s WHERE %s = ?",
		s.dialect.QuoteIdentifier(s.meta.TableName),
		s.dialect.QuoteIdentifier(s.meta.PrimaryCol),
	))
	res, err := database.Exec(ctx, s.Execer(ctx), query, id)
	if err != nil {
		return err
	}
	if affected, err := res.RowsAffected(); err == nil && affected == 0 {
		return database.ErrNotFound
	}
	return nil
}
