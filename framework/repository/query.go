package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/georgysavva/scany/v2/sqlscan"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/model"
)

type whereClause struct {
	sql  string
	args []any
	err  error
}

type orderClause struct {
	col string
	dir string
}

// Builder builds type-safe, dialect-rebound SQL queries with explicit batched eager loading for model T.
type Builder[T any] struct {
	db         database.DB
	tx         database.Tx
	dialect    dialect.Dialect
	meta       *model.ModelMeta
	columns    []string
	wheres     []whereClause
	orders     []orderClause
	limit      int
	offset     int
	with       []string
	useReplica bool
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
	db := resolveDBFromCtxOrNil(ctx)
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
func (b *Builder[T]) With(relations ...string) *Builder[T] {
	b.with = append(b.with, relations...)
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
func (b *Builder[T]) Delete(ctx context.Context) (int64, error) {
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

func (b *Builder[T]) buildSelect(d dialect.Dialect, includeLimit bool) (string, []any, error) {
	if b.meta == nil || len(b.columns) == 0 {
		return "", nil, errors.New("repository: model has no mapped SQL columns")
	}

	quoted := make([]string, len(b.columns))
	for i, c := range b.columns {
		quoted[i] = d.QuoteIdentifier(c)
	}
	whereSQL, args, err := b.buildWhere(d)
	if err != nil {
		return "", nil, err
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "SELECT %s FROM %s%s", strings.Join(quoted, ", "), d.QuoteIdentifier(b.meta.TableName), whereSQL)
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

func (b *Builder[T]) buildWhere(_ dialect.Dialect) (string, []any, error) {
	if len(b.wheres) == 0 {
		return "", nil, nil
	}
	parts := make([]string, 0, len(b.wheres))
	args := make([]any, 0, len(b.wheres))
	for _, w := range b.wheres {
		if w.err != nil {
			return "", nil, w.err
		}
		parts = append(parts, "("+w.sql+")")
		args = append(args, w.args...)
	}
	return " WHERE " + strings.Join(parts, " AND "), args, nil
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

func resolveDBFromCtxOrNil(ctx context.Context) database.DB {
	if db := database.DBFromContext(ctx); db != nil {
		return db
	}
	return nil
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
	for _, relName := range b.with {
		rel, ok := findRelation(b.meta.Relations, relName)
		if !ok {
			return fmt.Errorf("repository: unknown relation %q on model %s", relName, b.meta.Name)
		}
		targetMeta := model.Inspect(reflect.Zero(rel.ElemType).Interface())
		if targetMeta == nil || len(targetMeta.Fields) == 0 {
			return fmt.Errorf("repository: relation %q target type has no columns", relName)
		}

		if rel.Kind == "many_to_many" {
			if err := b.eagerLoadManyToMany(ctx, q, d, rel, targetMeta, items); err != nil {
				return err
			}
			continue
		}

		// Determine parent lookup column vs remote match column
		parentKeyCol := rel.References
		remoteKeyCol := rel.ForeignKey
		if rel.Kind == "belongs_to" {
			parentKeyCol = rel.ForeignKey
			remoteKeyCol = rel.References
		}

		parentFieldName := fieldNameForCol(b.meta.Fields, parentKeyCol)
		remoteFieldName := fieldNameForCol(targetMeta.Fields, remoteKeyCol)
		if parentFieldName == "" || remoteFieldName == "" {
			return fmt.Errorf("repository: relation %q missing key mapping (parent=%s, remote=%s)", relName, parentKeyCol, remoteKeyCol)
		}

		keys := make([]any, 0, len(items))
		seenKeys := make(map[any]struct{})
		for i := range items {
			keyVal := reflect.ValueOf(items[i]).FieldByName(parentFieldName).Interface()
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
		scanErr := sqlscan.ScanAll(slicePtr.Interface(), rows)
		if scanErr != nil {
			return scanErr
		}

		loadedSlice := slicePtr.Elem()
		grouped := make(map[any][]reflect.Value)
		for i := 0; i < loadedSlice.Len(); i++ {
			elem := loadedSlice.Index(i)
			k := elem.FieldByName(remoteFieldName).Interface()
			grouped[k] = append(grouped[k], elem)
		}

		for i := range items {
			rv := reflect.ValueOf(&items[i]).Elem()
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
					if rel.FieldType.Elem().Kind() == reflect.Ptr {
						ptr := reflect.New(rel.ElemType)
						ptr.Elem().Set(m)
						newSlice = reflect.Append(newSlice, ptr)
					} else {
						newSlice = reflect.Append(newSlice, m)
					}
				}
				destField.Set(newSlice)
			case rel.FieldType.Kind() == reflect.Ptr:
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

func (b *Builder[T]) eagerLoadManyToMany(ctx context.Context, q database.Queryer, d dialect.Dialect, rel model.RelationMeta, targetMeta *model.ModelMeta, items []T) error {
	parentCol := b.meta.PrimaryCol
	if parentCol == "" {
		parentCol = "id"
	}
	targetCol := rel.References
	if targetCol == "" {
		targetCol = targetMeta.PrimaryCol
	}
	parentField := fieldNameForCol(b.meta.Fields, parentCol)
	targetField := fieldNameForCol(targetMeta.Fields, targetCol)
	if parentField == "" || targetField == "" {
		return fmt.Errorf("repository: many_to_many %q missing key mapping", rel.FieldName)
	}

	parentKeys := make([]any, 0, len(items))
	seenParent := make(map[any]struct{})
	for i := range items {
		kv := reflect.ValueOf(items[i]).FieldByName(parentField).Interface()
		if reflect.ValueOf(kv).IsZero() {
			continue
		}
		if _, exists := seenParent[kv]; !exists {
			seenParent[kv] = struct{}{}
			parentKeys = append(parentKeys, kv)
		}
	}
	if len(parentKeys) == 0 {
		return nil
	}

	pivQ := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IN (?)",
		d.QuoteIdentifier(rel.ForeignKey),
		d.QuoteIdentifier(rel.RelatedKey),
		d.QuoteIdentifier(rel.PivotTable),
		d.QuoteIdentifier(rel.ForeignKey),
	)
	inPivQ, pivArgs, err := database.In(pivQ, parentKeys)
	if err != nil {
		return err
	}
	pivRows, err := q.Query(ctx, d.Rebind(inPivQ), pivArgs...)
	if err != nil {
		return err
	}

	parentToTargetIDs := make(map[any][]any)
	targetKeys := make([]any, 0)
	seenTargets := make(map[any]struct{})
	for pivRows.Next() {
		var pID, rID any
		if scanErr := pivRows.Scan(&pID, &rID); scanErr != nil {
			_ = pivRows.Close()
			return scanErr
		}
		parentToTargetIDs[pID] = append(parentToTargetIDs[pID], rID)
		if _, ok := seenTargets[rID]; !ok {
			seenTargets[rID] = struct{}{}
			targetKeys = append(targetKeys, rID)
		}
	}
	_ = pivRows.Close()
	if err := pivRows.Err(); err != nil || len(targetKeys) == 0 {
		return err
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
		return err
	}
	rows, err := q.Query(ctx, d.Rebind(inTQ), tArgs...)
	if err != nil {
		return err
	}

	slicePtr := reflect.New(reflect.SliceOf(rel.ElemType))
	if scanErr := sqlscan.ScanAll(slicePtr.Interface(), rows); scanErr != nil {
		return scanErr
	}

	byID := make(map[any]reflect.Value)
	loaded := slicePtr.Elem()
	for i := 0; i < loaded.Len(); i++ {
		elem := loaded.Index(i)
		byID[elem.FieldByName(targetField).Interface()] = elem
	}

	for i := range items {
		rv := reflect.ValueOf(&items[i]).Elem()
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
			if rel.FieldType.Elem().Kind() == reflect.Ptr {
				ptr := reflect.New(rel.ElemType)
				ptr.Elem().Set(elem)
				destSlice = reflect.Append(destSlice, ptr)
			} else {
				destSlice = reflect.Append(destSlice, elem)
			}
		}
		rv.FieldByName(rel.FieldName).Set(destSlice)
	}
	return nil
}
