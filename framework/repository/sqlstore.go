package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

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
		if provider, ok := db.(interface{ DriverName() string }); ok {
			if resolved, err := dialect.Get(provider.DriverName()); err == nil {
				d = resolved
			}
		}
		if d == nil {
			d = &dialect.SQLiteDialect{}
		}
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

// Patch updates only the specified columns on the record matching id.
func (s *SQLStore[T, ID]) Patch(ctx context.Context, id ID, values map[string]any) error {
	updated, err := s.Query().WhereEq(s.meta.PrimaryCol, id).Update(ctx, values)
	if err != nil {
		return err
	}
	if updated == 0 {
		return database.ErrNotFound
	}
	return nil
}

func (s *SQLStore[T, ID]) quotedSelectColumns() string {
	q := make([]string, len(s.columns))
	for i, c := range s.columns {
		q[i] = s.dialect.QuoteIdentifier(c)
	}
	return strings.Join(q, ", ")
}

func (s *SQLStore[T, ID]) FindByID(ctx context.Context, id ID) (*T, error) {
	query := s.dialect.Rebind(fmt.Sprintf(
		"SELECT %s FROM %s WHERE %s = ?",
		s.quotedSelectColumns(),
		s.dialect.QuoteIdentifier(s.meta.TableName),
		s.dialect.QuoteIdentifier(s.meta.PrimaryCol),
	))
	return database.QueryOne[T](ctx, s.Queryer(ctx), query, id)
}

func (s *SQLStore[T, ID]) FindAll(ctx context.Context) ([]T, error) {
	query := fmt.Sprintf(
		"SELECT %s FROM %s",
		s.quotedSelectColumns(),
		s.dialect.QuoteIdentifier(s.meta.TableName),
	)
	return database.QueryAll[T](ctx, s.Queryer(ctx), query)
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
	baseQuery := fmt.Sprintf(
		"SELECT %s FROM %s ORDER BY %s ASC",
		s.quotedSelectColumns(),
		s.dialect.QuoteIdentifier(s.meta.TableName),
		s.dialect.QuoteIdentifier(orderCol),
	)
	return database.QueryPage[T](ctx, s.Queryer(ctx), baseQuery, req)
}

func (s *SQLStore[T, ID]) Create(ctx context.Context, entity *T) error {
	if entity == nil {
		return errors.New("repository: entity cannot be nil")
	}

	rv := reflect.ValueOf(entity).Elem()
	cols := make([]string, len(s.meta.Fields))
	placeholders := make([]string, len(s.meta.Fields))
	args := make([]any, len(s.meta.Fields))

	for i, f := range s.meta.Fields {
		cols[i] = s.dialect.QuoteIdentifier(f.Column)
		placeholders[i] = "?"
		args[i] = rv.FieldByName(f.Name).Interface()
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
