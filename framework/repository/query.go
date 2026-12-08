package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/georgysavva/scany/v2/sqlscan"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/model"
)

type whereClause struct {
	sql  string
	args []any
	isOr bool
	err  error
}

type joinClause struct {
	kind  string
	table string
	on    string
	err   error
}

type orderClause struct {
	col string
	dir string
}

// Builder builds type-safe, dialect-rebound SQL queries with explicit batched eager loading for model T.
type Builder[T any] struct {
	db          database.DB
	tx          database.Tx
	dialect     dialect.Dialect
	meta        *model.ModelMeta
	columns     []string
	selectCols  []string
	distinct    bool
	joins       []joinClause
	wheres      []whereClause
	groupBy     []string
	having      []whereClause
	orders      []orderClause
	limit       int
	offset      int
	with        []string
	withCounts  []string
	trashedMode int // 0 = active only, 1 = with trashed, 2 = only trashed
	useReplica  bool
}

// Query starts a fluent query builder for model T using context-bound database sessions (or optional explicit db/dialect).
func Query[T any](db ...database.DB) *Builder[T] {
	var zero T
	meta := model.Inspect(zero)
	var cols []string
	if meta != nil {
		cols = make([]string, len(meta.Fields))
		for i, f := range meta.Fields {
			cols[i] = f.Column
		}
	}
	var bound database.DB
	if len(db) > 0 {
		bound = db[0]
	}
	return &Builder[T]{
		db:      bound,
		meta:    meta,
		columns: cols,
	}
}

// Find retrieves a single entity by primary key using the database session in ctx.
func Find[T any, ID any](ctx context.Context, id ID) (*T, error) {
	b := Query[T]()
	if b.meta == nil || b.meta.PrimaryCol == "" {
		return nil, errors.New("repository: model has no primary column metadata")
	}
	return b.WhereEq(b.meta.PrimaryCol, id).First(ctx)
}

// Create inserts entity using the database/transaction in ctx.
func Create[T any](ctx context.Context, entity *T) error {
	db := database.DBFromContext(ctx)
	if db == nil {
		return errors.New("repository: no database attached to context")
	}
	store, err := NewSQLStore[T, any](db, resolveDialect(ctx, db, nil))
	if err != nil {
		return err
	}
	return store.Create(ctx, entity)
}

// Patch updates only the specified columns on the entity identified by id using the session in ctx.
func Patch[T any, ID any](ctx context.Context, id ID, values map[string]any) error {
	b := Query[T]()
	if b.meta == nil || b.meta.PrimaryCol == "" {
		return errors.New("repository: model has no primary column metadata")
	}
	n, err := b.WhereEq(b.meta.PrimaryCol, id).Update(ctx, values)
	if err != nil {
		return err
	}
	if n == 0 {
		return database.ErrNotFound
	}
	return nil
}

// Delete deletes the entity matching id using the session in ctx.
func Delete[T any, ID any](ctx context.Context, id ID) error {
	b := Query[T]()
	if b.meta == nil || b.meta.PrimaryCol == "" {
		return errors.New("repository: model has no primary column metadata")
	}
	n, err := b.WhereEq(b.meta.PrimaryCol, id).Delete(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return database.ErrNotFound
	}
	return nil
}

// WithDialect explicitly configures the dialect on the query builder.
func (b *Builder[T]) WithDialect(d dialect.Dialect) *Builder[T] {
	b.dialect = d
	return b
}

// ReadReplica hints read operations to route to the replica pool when not inside an active write transaction.
func (b *Builder[T]) ReadReplica() *Builder[T] {
	b.useReplica = true
	return b
}

// With requests explicit batched eager loading for declared model relations (zero N+1 queries).
// Supports nested dot-notation paths such as "Posts.Comments".
func (b *Builder[T]) With(relations ...string) *Builder[T] {
	b.with = append(b.with, relations...)
	return b
}

// WithCount loads relation counts into <Relation>Count fields on T using a single grouped query.
func (b *Builder[T]) WithCount(relations ...string) *Builder[T] {
	b.withCounts = append(b.withCounts, relations...)
	return b
}

// WithTrashed includes soft-deleted rows in query results.
func (b *Builder[T]) WithTrashed() *Builder[T] {
	b.trashedMode = 1
	return b
}

// OnlyTrashed restricts query results to soft-deleted rows.
func (b *Builder[T]) OnlyTrashed() *Builder[T] {
	b.trashedMode = 2
	return b
}

// Select restricts the columns projected in SELECT queries.
func (b *Builder[T]) Select(cols ...string) *Builder[T] {
	for _, col := range cols {
		validCol, err := database.AllowIdentifier(col, b.columns...)
		if err != nil {
			b.wheres = append(b.wheres, whereClause{err: err})
			return b
		}
		b.selectCols = append(b.selectCols, validCol)
	}
	return b
}

// Distinct adds DISTINCT to SELECT queries.
func (b *Builder[T]) Distinct() *Builder[T] {
	b.distinct = true
	return b
}

// Join appends an INNER JOIN clause after validating the target table identifier.
func (b *Builder[T]) Join(table, on string) *Builder[T] {
	return b.addJoin("INNER JOIN", table, on)
}

// LeftJoin appends a LEFT JOIN clause after validating the target table identifier.
func (b *Builder[T]) LeftJoin(table, on string) *Builder[T] {
	return b.addJoin("LEFT JOIN", table, on)
}

func isSafeIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func (b *Builder[T]) addJoin(kind, table, on string) *Builder[T] {
	if !isSafeIdentifier(table) {
		b.joins = append(b.joins, joinClause{err: fmt.Errorf("repository: invalid join table identifier %q", table)})
		return b
	}
	b.joins = append(b.joins, joinClause{kind: kind, table: table, on: on})
	return b
}

// OrWhere appends an OR predicate to the query.
func (b *Builder[T]) OrWhere(col, op string, val any) *Builder[T] {
	validCol, err := database.AllowIdentifier(col, b.columns...)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err, isOr: true})
		return b
	}
	b.wheres = append(b.wheres, whereClause{
		sql:  fmt.Sprintf("%s %s ?", validCol, op),
		args: []any{val},
		isOr: true,
	})
	return b
}

// WhereGroup groups nested conditions inside parentheses.
func (b *Builder[T]) WhereGroup(fn func(g *Builder[T])) *Builder[T] {
	sub := &Builder[T]{columns: b.columns}
	fn(sub)
	if len(sub.wheres) == 0 {
		return b
	}
	sqlExpr, args, err := sub.buildWhereExpr(false)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err})
		return b
	}
	b.wheres = append(b.wheres, whereClause{sql: sqlExpr, args: args})
	return b
}

// GroupBy appends GROUP BY columns after allowlist validation.
func (b *Builder[T]) GroupBy(cols ...string) *Builder[T] {
	for _, col := range cols {
		validCol, err := database.AllowIdentifier(col, b.columns...)
		if err != nil {
			b.wheres = append(b.wheres, whereClause{err: err})
			return b
		}
		b.groupBy = append(b.groupBy, validCol)
	}
	return b
}

// Having appends a HAVING predicate.
func (b *Builder[T]) Having(expr string, args ...any) *Builder[T] {
	b.having = append(b.having, whereClause{sql: expr, args: args})
	return b
}

func (b *Builder[T]) WhereEq(col string, val any) *Builder[T] {
	return b.addOp(col, "=", val)
}
func (b *Builder[T]) WhereNe(col string, val any) *Builder[T] {
	return b.addOp(col, "!=", val)
}
func (b *Builder[T]) WhereGt(col string, val any) *Builder[T] {
	return b.addOp(col, ">", val)
}
func (b *Builder[T]) WhereGte(col string, val any) *Builder[T] {
	return b.addOp(col, ">=", val)
}
func (b *Builder[T]) WhereLt(col string, val any) *Builder[T] {
	return b.addOp(col, "<", val)
}
func (b *Builder[T]) WhereLte(col string, val any) *Builder[T] {
	return b.addOp(col, "<=", val)
}

func (b *Builder[T]) addOp(col, op string, val any) *Builder[T] {
	validCol, err := database.AllowIdentifier(col, b.columns...)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err})
		return b
	}
	b.wheres = append(b.wheres, whereClause{
		sql:  fmt.Sprintf("%s %s ?", validCol, op),
		args: []any{val},
	})
	return b
}

func (b *Builder[T]) WhereNull(col string) *Builder[T] {
	validCol, err := database.AllowIdentifier(col, b.columns...)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err})
		return b
	}
	b.wheres = append(b.wheres, whereClause{sql: validCol + " IS NULL"})
	return b
}

func (b *Builder[T]) WhereNotNull(col string) *Builder[T] {
	validCol, err := database.AllowIdentifier(col, b.columns...)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err})
		return b
	}
	b.wheres = append(b.wheres, whereClause{sql: validCol + " IS NOT NULL"})
	return b
}

// WhereIn filters col against a non-empty list or typed Go slice (empty slice matches zero rows cleanly).
func (b *Builder[T]) WhereIn(col string, values ...any) *Builder[T] {
	validCol, err := database.AllowIdentifier(col, b.columns...)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err})
		return b
	}

	flat := flattenArgs(values)
	if len(flat) == 0 {
		b.wheres = append(b.wheres, whereClause{sql: "1 = 0"})
		return b
	}

	inQuery, inArgs, inErr := database.In(validCol+" IN (?)", flat)
	if inErr != nil {
		b.wheres = append(b.wheres, whereClause{err: inErr})
		return b
	}
	b.wheres = append(b.wheres, whereClause{sql: inQuery, args: inArgs})
	return b
}

// WhereRaw appends a raw SQL predicate using '?' placeholders (explicit escape hatch).
func (b *Builder[T]) WhereRaw(sqlExpr string, args ...any) *Builder[T] {
	b.wheres = append(b.wheres, whereClause{sql: sqlExpr, args: args})
	return b
}

func (b *Builder[T]) OrderBy(col, dir string) *Builder[T] {
	validCol, err := database.AllowIdentifier(col, b.columns...)
	if err != nil {
		b.wheres = append(b.wheres, whereClause{err: err})
		return b
	}
	normDir := "ASC"
	if strings.EqualFold(strings.TrimSpace(dir), "desc") {
		normDir = "DESC"
	}
	b.orders = append(b.orders, orderClause{col: validCol, dir: normDir})
	return b
}

func (b *Builder[T]) Latest(cols ...string) *Builder[T] {
	col := "created_at"
	if len(cols) > 0 && cols[0] != "" {
		col = cols[0]
	}
	return b.OrderBy(col, "DESC")
}

func (b *Builder[T]) Limit(n int) *Builder[T] {
	if n > 0 {
		b.limit = n
	}
	return b
}

func (b *Builder[T]) Offset(n int) *Builder[T] {
	if n >= 0 {
		b.offset = n
	}
	return b
}

// Get executes the constructed SELECT query, performs batched eager loading for .With(...), and returns []T.
func (b *Builder[T]) Get(ctx context.Context) ([]T, error) {
	q, d, err := b.resolveRead(ctx)
	if err != nil {
		return nil, err
	}
	query, args, err := b.buildSelect(d, true)
	if err != nil {
		return nil, err
	}

	items, err := database.QueryAll[T](ctx, q, query, args...)
	if err != nil {
		return nil, err
	}
	if len(items) > 0 && len(b.with) > 0 {
		if err := b.eagerLoad(ctx, q, d, items); err != nil {
			return nil, err
		}
	}
	if len(items) > 0 && len(b.withCounts) > 0 {
		if err := b.loadWithCounts(ctx, q, d, items); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// First returns the first matching record or database.ErrNotFound.
func (b *Builder[T]) First(ctx context.Context) (*T, error) {
	b.limit = 1
	items, err := b.Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, database.ErrNotFound
	}
	return &items[0], nil
}

// Count returns the total row count matching the WHERE predicates.
func (b *Builder[T]) Count(ctx context.Context) (int64, error) {
	q, d, err := b.resolveRead(ctx)
	if err != nil {
		return 0, err
	}
	whereSQL, args, err := b.buildWhere(d)
	if err != nil {
		return 0, err
	}
	query := d.Rebind(fmt.Sprintf("SELECT COUNT(*) FROM %s%s", d.QuoteIdentifier(b.meta.TableName), whereSQL))
	var cnt int64
	if err := q.QueryRow(ctx, query, args...).Scan(&cnt); err != nil {
		return 0, err
	}
	return cnt, nil
}

// Page executes a paginated query (preserving WHERE and ORDER BY clauses).
func (b *Builder[T]) Page(ctx context.Context, req database.PageRequest) (database.Page[T], error) {
	q, d, err := b.resolveRead(ctx)
	if err != nil {
		return database.Page[T]{}, err
	}
	baseQuery, args, err := b.buildSelect(d, false)
	if err != nil {
		return database.Page[T]{}, err
	}
	page, err := database.QueryPage[T](ctx, q, d.Rebind(baseQuery), req, args...)
	if err != nil {
		return page, err
	}
	if len(page.Items) > 0 && len(b.with) > 0 {
		if err := b.eagerLoad(ctx, q, d, page.Items); err != nil {
			return page, err
		}
	}
	if len(page.Items) > 0 && len(b.withCounts) > 0 {
		if err := b.loadWithCounts(ctx, q, d, page.Items); err != nil {
			return page, err
		}
	}
	return page, nil
}

// Update executes a partial UPDATE for the given column map matching the builder's WHERE predicates.
func (b *Builder[T]) Update(ctx context.Context, values map[string]any) (int64, error) {
	if len(values) == 0 {
		return 0, nil
	}
	ex, d, err := b.resolveWrite(ctx)
	if err != nil {
		return 0, err
	}

	cols := make([]string, 0, len(values))
	for k := range values {
		cols = append(cols, k)
	}
	sort.Strings(cols)

	sets := make([]string, 0, len(cols))
	setArgs := make([]any, 0, len(cols))
	for _, col := range cols {
		validCol, allowErr := database.AllowIdentifier(col, b.columns...)
		if allowErr != nil {
			return 0, allowErr
		}
		sets = append(sets, d.QuoteIdentifier(validCol)+" = ?")
		setArgs = append(setArgs, values[col])
	}

	whereSQL, whereArgs, err := b.buildWhere(d)
	if err != nil {
		return 0, err
	}
	query := d.Rebind(fmt.Sprintf("UPDATE %s SET %s%s", d.QuoteIdentifier(b.meta.TableName), strings.Join(sets, ", "), whereSQL))
	res, err := database.Exec(ctx, ex, query, append(setArgs, whereArgs...)...)
	if err != nil {
		return 0, err
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

// Delete removes records matching the builder's WHERE predicates.
// Models with a soft-delete column (deleted_at) are soft-deleted via UPDATE unless ForceDelete is used.
func (b *Builder[T]) Delete(ctx context.Context) (int64, error) {
	if b.meta != nil && b.meta.SoftDeleteCol != "" {
		return b.Update(ctx, map[string]any{b.meta.SoftDeleteCol: time.Now().UTC()})
	}
	return b.ForceDelete(ctx)
}

// ForceDelete permanently deletes records matching the builder's WHERE predicates.
func (b *Builder[T]) ForceDelete(ctx context.Context) (int64, error) {
	ex, d, err := b.resolveWrite(ctx)
	if err != nil {
		return 0, err
	}
	whereSQL, whereArgs, err := b.buildWhere(d)
	if err != nil {
		return 0, err
	}
	query := d.Rebind(fmt.Sprintf("DELETE FROM %s%s", d.QuoteIdentifier(b.meta.TableName), whereSQL))
	res, err := database.Exec(ctx, ex, query, whereArgs...)
	if err != nil {
		return 0, err
	}
	affected, _ := res.RowsAffected()
	return affected, nil
}

// Restore clears the soft-delete column on matching records.
func (b *Builder[T]) Restore(ctx context.Context) (int64, error) {
	if b.meta == nil || b.meta.SoftDeleteCol == "" {
		return 0, errors.New("repository: model does not support soft deletes")
	}
	if b.trashedMode == 0 {
		b.trashedMode = 1
	}
	return b.Update(ctx, map[string]any{b.meta.SoftDeleteCol: nil})
}

func (b *Builder[T]) buildSelect(d dialect.Dialect, includeLimit bool) (string, []any, error) {
	if b.meta == nil || len(b.columns) == 0 {
		return "", nil, errors.New("repository: model has no mapped SQL columns")
	}

	cols := b.columns
	if len(b.selectCols) > 0 {
		cols = b.selectCols
	}
	quoted := make([]string, len(cols))
	for i, c := range cols {
		if len(b.joins) > 0 {
			quoted[i] = d.QuoteIdentifier(b.meta.TableName) + "." + d.QuoteIdentifier(c)
		} else {
			quoted[i] = d.QuoteIdentifier(c)
		}
	}
	whereSQL, args, err := b.buildWhere(d)
	if err != nil {
		return "", nil, err
	}

	var sb strings.Builder
	selectKW := "SELECT "
	if b.distinct {
		selectKW = "SELECT DISTINCT "
	}
	fmt.Fprintf(&sb, "%s%s FROM %s", selectKW, strings.Join(quoted, ", "), d.QuoteIdentifier(b.meta.TableName))
	for _, j := range b.joins {
		if j.err != nil {
			return "", nil, j.err
		}
		fmt.Fprintf(&sb, " %s %s ON %s", j.kind, d.QuoteIdentifier(j.table), j.on)
	}
	sb.WriteString(whereSQL)
	if len(b.groupBy) > 0 {
		gCols := make([]string, len(b.groupBy))
		for i, c := range b.groupBy {
			gCols[i] = d.QuoteIdentifier(c)
		}
		sb.WriteString(" GROUP BY ")
		sb.WriteString(strings.Join(gCols, ", "))
	}
	if len(b.having) > 0 {
		hParts := make([]string, len(b.having))
		for i, h := range b.having {
			hParts[i] = "(" + h.sql + ")"
			args = append(args, h.args...)
		}
		sb.WriteString(" HAVING ")
		sb.WriteString(strings.Join(hParts, " AND "))
	}
	if len(b.orders) > 0 {
		parts := make([]string, len(b.orders))
		for i, o := range b.orders {
			parts[i] = d.QuoteIdentifier(o.col) + " " + o.dir
		}
		sb.WriteString(" ORDER BY ")
		sb.WriteString(strings.Join(parts, ", "))
	}
	if includeLimit && b.limit > 0 {
		fmt.Fprintf(&sb, " LIMIT %d", b.limit)
		if b.offset > 0 {
			fmt.Fprintf(&sb, " OFFSET %d", b.offset)
		}
	}
	return d.Rebind(sb.String()), args, nil
}

func (b *Builder[T]) buildWhere(d dialect.Dialect) (string, []any, error) {
	expr, args, err := b.buildWhereExpr(true, d)
	if err != nil || expr == "" {
		return "", args, err
	}
	return " WHERE " + expr, args, nil
}

func (b *Builder[T]) buildWhereExpr(applySoftDelete bool, ds ...dialect.Dialect) (string, []any, error) {
	var parts []string
	var args []any

	if applySoftDelete && b.meta != nil && b.meta.SoftDeleteCol != "" && b.trashedMode != 1 {
		col := b.meta.SoftDeleteCol
		if len(ds) > 0 && ds[0] != nil {
			col = ds[0].QuoteIdentifier(col)
			if len(b.joins) > 0 {
				col = ds[0].QuoteIdentifier(b.meta.TableName) + "." + col
			}
		}
		if b.trashedMode == 2 {
			parts = append(parts, "("+col+" IS NOT NULL)")
		} else {
			parts = append(parts, "("+col+" IS NULL)")
		}
	}

	var userExpr strings.Builder
	for _, w := range b.wheres {
		if w.err != nil {
			return "", nil, w.err
		}
		if userExpr.Len() > 0 {
			if w.isOr {
				userExpr.WriteString(" OR ")
			} else {
				userExpr.WriteString(" AND ")
			}
		}
		userExpr.WriteString("(")
		userExpr.WriteString(w.sql)
		userExpr.WriteString(")")
		args = append(args, w.args...)
	}

	var expr strings.Builder
	for i, p := range parts {
		if i > 0 {
			expr.WriteString(" AND ")
		}
		expr.WriteString(p)
	}
	if userExpr.Len() > 0 {
		if expr.Len() > 0 {
			expr.WriteString(" AND (")
			expr.WriteString(userExpr.String())
			expr.WriteString(")")
		} else {
			expr.WriteString(userExpr.String())
		}
	}
	return expr.String(), args, nil
}

func (b *Builder[T]) resolveRead(ctx context.Context) (database.Queryer, dialect.Dialect, error) {
	if b.tx != nil {
		return b.tx, resolveDialect(ctx, b.db, b.dialect), nil
	}
	if b.db != nil {
		if tx := database.TxFromContext(ctx); tx != nil {
			return tx, resolveDialect(ctx, b.db, b.dialect), nil
		}
		if b.useReplica && b.db.Replica() != nil {
			return b.db.Replica(), resolveDialect(ctx, b.db, b.dialect), nil
		}
		return b.db, resolveDialect(ctx, b.db, b.dialect), nil
	}
	var q database.Queryer
	if b.useReplica {
		q = database.ReadFrom(ctx)
	} else {
		q = database.From(ctx)
	}
	if q == nil {
		return nil, nil, errors.New("repository: no database attached to Builder or context")
	}
	return q, resolveDialect(ctx, database.DBFromContext(ctx), b.dialect), nil
}

func (b *Builder[T]) resolveWrite(ctx context.Context) (database.Execer, dialect.Dialect, error) {
	if b.tx != nil {
		return b.tx, resolveDialect(ctx, b.db, b.dialect), nil
	}
	if b.db != nil {
		if tx := database.TxFromContext(ctx); tx != nil {
			return tx, resolveDialect(ctx, b.db, b.dialect), nil
		}
		return b.db, resolveDialect(ctx, b.db, b.dialect), nil
	}
	ex := database.ExecerFrom(ctx)
	if ex == nil {
		return nil, nil, errors.New("repository: no database attached to Builder or context")
	}
	return ex, resolveDialect(ctx, database.DBFromContext(ctx), b.dialect), nil
}

func resolveDialect(_ context.Context, db database.DB, explicit dialect.Dialect) dialect.Dialect {
	if explicit != nil {
		return explicit
	}
	if db != nil {
		if p, ok := db.(interface{ DriverName() string }); ok {
			if resolved, err := dialect.Get(p.DriverName()); err == nil {
				return resolved
			}
		}
	}
	return &dialect.SQLiteDialect{}
}

func flattenArgs(values []any) []any {
	if len(values) == 1 {
		rv := reflect.ValueOf(values[0])
		if rv.IsValid() && rv.Kind() == reflect.Slice {
			out := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				out[i] = rv.Index(i).Interface()
			}
			return out
		}
	}
	return values
}

func (b *Builder[T]) eagerLoad(ctx context.Context, q database.Queryer, d dialect.Dialect, items []T) error {
	return eagerLoadSlice(ctx, q, d, b.meta, reflect.ValueOf(items), b.with)
}

func eagerLoadSlice(ctx context.Context, q database.Queryer, d dialect.Dialect, parentMeta *model.ModelMeta, itemsVal reflect.Value, relations []string) error {
	if itemsVal.Len() == 0 || len(relations) == 0 {
		return nil
	}

	// Group top-level relation names and any nested dot-paths (e.g. "Posts.Comments").
	order := make([]string, 0, len(relations))
	nested := make(map[string][]string)
	for _, relPath := range relations {
		top, sub, hasSub := strings.Cut(relPath, ".")
		if _, seen := nested[top]; !seen {
			order = append(order, top)
			nested[top] = nil
		}
		if hasSub && sub != "" {
			nested[top] = append(nested[top], sub)
		}
	}

	for _, relName := range order {
		rel, ok := findRelation(parentMeta.Relations, relName)
		if !ok {
			return fmt.Errorf("repository: unknown relation %q on model %s", relName, parentMeta.Name)
		}
		targetMeta := model.Inspect(reflect.Zero(rel.ElemType).Interface())
		if targetMeta == nil || len(targetMeta.Fields) == 0 {
			return fmt.Errorf("repository: relation %q target type has no columns", relName)
		}

		if rel.Kind == "many_to_many" {
			loadedSlice, err := eagerLoadManyToManySlice(ctx, q, d, parentMeta, rel, targetMeta, itemsVal, nested[relName])
			_ = loadedSlice
			if err != nil {
				return err
			}
			continue
		}

		parentKeyCol := rel.References
		remoteKeyCol := rel.ForeignKey
		if rel.Kind == "belongs_to" {
			parentKeyCol = rel.ForeignKey
			remoteKeyCol = rel.References
		}

		parentFieldName := fieldNameForCol(parentMeta.Fields, parentKeyCol)
		remoteFieldName := fieldNameForCol(targetMeta.Fields, remoteKeyCol)
		if parentFieldName == "" || remoteFieldName == "" {
			return fmt.Errorf("repository: relation %q missing key mapping (parent=%s, remote=%s)", relName, parentKeyCol, remoteKeyCol)
		}

		keys := make([]any, 0, itemsVal.Len())
		seenKeys := make(map[any]struct{})
		for i := 0; i < itemsVal.Len(); i++ {
			item := itemsVal.Index(i)
			if item.Kind() == reflect.Pointer {
				if item.IsNil() {
					continue
				}
				item = item.Elem()
			}
			keyVal := item.FieldByName(parentFieldName).Interface()
			if reflect.ValueOf(keyVal).IsZero() {
				continue
			}
			if _, exists := seenKeys[keyVal]; !exists {
				seenKeys[keyVal] = struct{}{}
				keys = append(keys, keyVal)
			}
		}
		if len(keys) == 0 {
			continue
		}

		cols := make([]string, len(targetMeta.Fields))
		for i, f := range targetMeta.Fields {
			cols[i] = d.QuoteIdentifier(f.Column)
		}
		rawQ := fmt.Sprintf("SELECT %s FROM %s WHERE %s IN (?)",
			strings.Join(cols, ", "),
			d.QuoteIdentifier(targetMeta.TableName),
			d.QuoteIdentifier(remoteKeyCol),
		)
		inQ, inArgs, err := database.In(rawQ, keys)
		if err != nil {
			return err
		}

		rows, err := q.Query(ctx, d.Rebind(inQ), inArgs...)
		if err != nil {
			return err
		}

		slicePtr := reflect.New(reflect.SliceOf(rel.ElemType))
		if scanErr := sqlscan.ScanAll(slicePtr.Interface(), rows); scanErr != nil {
			return scanErr
		}

		loadedSlice := slicePtr.Elem()
		if subRels := nested[relName]; len(subRels) > 0 && loadedSlice.Len() > 0 {
			if err := eagerLoadSlice(ctx, q, d, targetMeta, loadedSlice, subRels); err != nil {
				return err
			}
		}

		grouped := make(map[any][]reflect.Value)
		for i := 0; i < loadedSlice.Len(); i++ {
			elem := loadedSlice.Index(i)
			k := elem.FieldByName(remoteFieldName).Interface()
			grouped[k] = append(grouped[k], elem)
		}

		for i := 0; i < itemsVal.Len(); i++ {
			rv := itemsVal.Index(i)
			if rv.Kind() == reflect.Pointer {
				if rv.IsNil() {
					continue
				}
				rv = rv.Elem()
			}
			pKey := rv.FieldByName(parentFieldName).Interface()
			matches := grouped[pKey]
			if len(matches) == 0 {
				continue
			}
			destField := rv.FieldByName(rel.FieldName)
			switch {
			case rel.IsSlice:
				newSlice := reflect.MakeSlice(rel.FieldType, 0, len(matches))
				for _, m := range matches {
					if rel.FieldType.Elem().Kind() == reflect.Pointer {
						ptr := reflect.New(rel.ElemType)
						ptr.Elem().Set(m)
						newSlice = reflect.Append(newSlice, ptr)
					} else {
						newSlice = reflect.Append(newSlice, m)
					}
				}
				destField.Set(newSlice)
			case rel.FieldType.Kind() == reflect.Pointer:
				ptr := reflect.New(rel.ElemType)
				ptr.Elem().Set(matches[0])
				destField.Set(ptr)
			default:
				destField.Set(matches[0])
			}
		}
	}
	return nil
}

func (b *Builder[T]) loadWithCounts(ctx context.Context, q database.Queryer, d dialect.Dialect, items []T) error {
	for _, relName := range b.withCounts {
		rel, ok := findRelation(b.meta.Relations, relName)
		if !ok {
			return fmt.Errorf("repository: unknown relation %q on model %s", relName, b.meta.Name)
		}
		targetMeta := model.Inspect(reflect.Zero(rel.ElemType).Interface())
		if targetMeta == nil {
			return fmt.Errorf("repository: relation %q target type has no metadata", relName)
		}

		parentKeyCol := rel.References
		remoteKeyCol := rel.ForeignKey
		if rel.Kind == "belongs_to" {
			parentKeyCol = rel.ForeignKey
			remoteKeyCol = rel.References
		}
		parentFieldName := fieldNameForCol(b.meta.Fields, parentKeyCol)
		if parentFieldName == "" {
			return fmt.Errorf("repository: relation %q missing parent key mapping %s", relName, parentKeyCol)
		}

		keys := make([]any, 0, len(items))
		seen := make(map[any]struct{})
		for i := range items {
			kv := reflect.ValueOf(items[i]).FieldByName(parentFieldName).Interface()
			if reflect.ValueOf(kv).IsZero() {
				continue
			}
			if _, ok := seen[kv]; !ok {
				seen[kv] = struct{}{}
				keys = append(keys, kv)
			}
		}
		if len(keys) == 0 {
			continue
		}

		rawQ := fmt.Sprintf("SELECT %s, COUNT(*) FROM %s WHERE %s IN (?) GROUP BY %s",
			d.QuoteIdentifier(remoteKeyCol),
			d.QuoteIdentifier(targetMeta.TableName),
			d.QuoteIdentifier(remoteKeyCol),
			d.QuoteIdentifier(remoteKeyCol),
		)
		inQ, inArgs, err := database.In(rawQ, keys)
		if err != nil {
			return err
		}
		rows, err := q.Query(ctx, d.Rebind(inQ), inArgs...)
		if err != nil {
			return err
		}

		counts := make(map[string]int64)
		for rows.Next() {
			var k any
			var cnt int64
			if scanErr := rows.Scan(&k, &cnt); scanErr != nil {
				_ = rows.Close()
				return scanErr
			}
			counts[fmt.Sprint(k)] = cnt
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		countFieldName := rel.FieldName + "Count"
		for i := range items {
			rv := reflect.ValueOf(&items[i]).Elem()
			cf := rv.FieldByName(countFieldName)
			if !cf.IsValid() || !cf.CanSet() {
				continue
			}
			pKey := fmt.Sprint(rv.FieldByName(parentFieldName).Interface())
			cnt := counts[pKey]
			switch cf.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				cf.SetInt(cnt)
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				cf.SetUint(uint64(cnt))
			}
		}
	}
	return nil
}

func findRelation(rels []model.RelationMeta, name string) (model.RelationMeta, bool) {
	for _, r := range rels {
		if strings.EqualFold(r.FieldName, name) {
			return r, true
		}
	}
	return model.RelationMeta{}, false
}

func fieldNameForCol(fields []model.FieldMeta, col string) string {
	for _, f := range fields {
		if strings.EqualFold(f.Column, col) {
			return f.Name
		}
	}
	return ""
}

func eagerLoadManyToManySlice(ctx context.Context, q database.Queryer, d dialect.Dialect, parentMeta *model.ModelMeta, rel model.RelationMeta, targetMeta *model.ModelMeta, itemsVal reflect.Value, subRels []string) (reflect.Value, error) {
	parentCol := parentMeta.PrimaryCol
	if parentCol == "" {
		parentCol = "id"
	}
	targetCol := rel.References
	if targetCol == "" {
		targetCol = targetMeta.PrimaryCol
	}
	parentField := fieldNameForCol(parentMeta.Fields, parentCol)
	targetField := fieldNameForCol(targetMeta.Fields, targetCol)
	if parentField == "" || targetField == "" {
		return reflect.Value{}, fmt.Errorf("repository: many_to_many %q missing key mapping", rel.FieldName)
	}

	parentKeys := make([]any, 0, itemsVal.Len())
	seenParent := make(map[any]struct{})
	for i := 0; i < itemsVal.Len(); i++ {
		item := itemsVal.Index(i)
		if item.Kind() == reflect.Pointer {
			if item.IsNil() {
				continue
			}
			item = item.Elem()
		}
		kv := item.FieldByName(parentField).Interface()
		if reflect.ValueOf(kv).IsZero() {
			continue
		}
		if _, exists := seenParent[kv]; !exists {
			seenParent[kv] = struct{}{}
			parentKeys = append(parentKeys, kv)
		}
	}
	if len(parentKeys) == 0 {
		return reflect.Value{}, nil
	}

	pivQ := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IN (?)",
		d.QuoteIdentifier(rel.ForeignKey),
		d.QuoteIdentifier(rel.RelatedKey),
		d.QuoteIdentifier(rel.PivotTable),
		d.QuoteIdentifier(rel.ForeignKey),
	)
	inPivQ, pivArgs, err := database.In(pivQ, parentKeys)
	if err != nil {
		return reflect.Value{}, err
	}
	pivRows, err := q.Query(ctx, d.Rebind(inPivQ), pivArgs...)
	if err != nil {
		return reflect.Value{}, err
	}

	parentToTargetIDs := make(map[any][]any)
	targetKeys := make([]any, 0)
	seenTargets := make(map[any]struct{})
	for pivRows.Next() {
		var pID, rID any
		if scanErr := pivRows.Scan(&pID, &rID); scanErr != nil {
			_ = pivRows.Close()
			return reflect.Value{}, scanErr
		}
		parentToTargetIDs[pID] = append(parentToTargetIDs[pID], rID)
		if _, ok := seenTargets[rID]; !ok {
			seenTargets[rID] = struct{}{}
			targetKeys = append(targetKeys, rID)
		}
	}
	_ = pivRows.Close()
	if err := pivRows.Err(); err != nil || len(targetKeys) == 0 {
		return reflect.Value{}, err
	}

	cols := make([]string, len(targetMeta.Fields))
	for i, f := range targetMeta.Fields {
		cols[i] = d.QuoteIdentifier(f.Column)
	}
	tQ := fmt.Sprintf("SELECT %s FROM %s WHERE %s IN (?)",
		strings.Join(cols, ", "),
		d.QuoteIdentifier(targetMeta.TableName),
		d.QuoteIdentifier(targetCol),
	)
	inTQ, tArgs, err := database.In(tQ, targetKeys)
	if err != nil {
		return reflect.Value{}, err
	}
	rows, err := q.Query(ctx, d.Rebind(inTQ), tArgs...)
	if err != nil {
		return reflect.Value{}, err
	}

	slicePtr := reflect.New(reflect.SliceOf(rel.ElemType))
	if scanErr := sqlscan.ScanAll(slicePtr.Interface(), rows); scanErr != nil {
		return reflect.Value{}, scanErr
	}

	loaded := slicePtr.Elem()
	if len(subRels) > 0 && loaded.Len() > 0 {
		if err := eagerLoadSlice(ctx, q, d, targetMeta, loaded, subRels); err != nil {
			return reflect.Value{}, err
		}
	}

	byID := make(map[any]reflect.Value)
	for i := 0; i < loaded.Len(); i++ {
		elem := loaded.Index(i)
		byID[elem.FieldByName(targetField).Interface()] = elem
	}

	for i := 0; i < itemsVal.Len(); i++ {
		rv := itemsVal.Index(i)
		if rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				continue
			}
			rv = rv.Elem()
		}
		pKey := rv.FieldByName(parentField).Interface()
		rIDs := parentToTargetIDs[pKey]
		if len(rIDs) == 0 {
			continue
		}
		destSlice := reflect.MakeSlice(rel.FieldType, 0, len(rIDs))
		for _, rid := range rIDs {
			elem, ok := byID[rid]
			if !ok {
				continue
			}
			if rel.FieldType.Elem().Kind() == reflect.Pointer {
				ptr := reflect.New(rel.ElemType)
				ptr.Elem().Set(elem)
				destSlice = reflect.Append(destSlice, ptr)
			} else {
				destSlice = reflect.Append(destSlice, elem)
			}
		}
		rv.FieldByName(rel.FieldName).Set(destSlice)
	}
	return loaded, nil
}
