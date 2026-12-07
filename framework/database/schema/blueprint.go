// Package schema provides a fluent, dialect-aware DDL builder for Go database migrations.
package schema

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
)

type dialectCtxKey struct{}

// WithDialect attaches d to ctx for schema builders.
func WithDialect(ctx context.Context, d dialect.Dialect) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, dialectCtxKey{}, d)
}

// ResolveDialect inspects ctx for an explicit Dialect or DB DriverName(), falling back to SQLiteDialect.
func ResolveDialect(ctx context.Context) dialect.Dialect {
	if ctx != nil {
		if d, ok := ctx.Value(dialectCtxKey{}).(dialect.Dialect); ok && d != nil {
			return d
		}
		if db := database.DBFromContext(ctx); db != nil {
			if p, ok := db.(interface{ DriverName() string }); ok {
				if d, err := dialect.Get(p.DriverName()); err == nil {
					return d
				}
			}
		}
	}
	return &dialect.SQLiteDialect{}
}

// Column configures an individual SQL column and optional inline constraints.
type Column struct {
	name          string
	colKind       string
	length        int
	primary       bool
	autoIncrement bool
	nullable      bool
	hasNullSet    bool
	unique        bool
	hasDefault    bool
	defaultVal    any
	rawDefault    string
	refTable      string
	refCol        string
	onDelete      string
}

func (c *Column) Primary() *Column         { c.primary = true; return c }
func (c *Column) AutoIncrement() *Column   { c.autoIncrement = true; return c }
func (c *Column) Nullable() *Column        { c.nullable = true; c.hasNullSet = true; return c }
func (c *Column) NotNull() *Column         { c.nullable = false; c.hasNullSet = true; return c }
func (c *Column) Unique() *Column          { c.unique = true; return c }
func (c *Column) Default(v any) *Column    { c.hasDefault = true; c.defaultVal = v; return c }
func (c *Column) OnDelete(a string) *Column { c.onDelete = a; return c }
func (c *Column) References(table, col string) *Column {
	c.refTable = table
	c.refCol = col
	return c
}

type indexDef struct {
	unique bool
	cols   []string
}

// Blueprint defines columns, constraints, indexes, and alterations for a table.
type Blueprint struct {
	columns     []*Column
	dropColumns []string
	indexes     []indexDef
}

func (b *Blueprint) addCol(name, kind string, length int) *Column {
	col := &Column{name: name, colKind: kind, length: length}
	b.columns = append(b.columns, col)
	return col
}

// ID adds a primary key column (defaults to "id", VARCHAR(36)/UUID primary key).
func (b *Blueprint) ID(name ...string) *Column {
	colName := "id"
	if len(name) > 0 && name[0] != "" {
		colName = name[0]
	}
	return b.addCol(colName, "uuid", 0).Primary().NotNull()
}

// BigID adds an auto-incrementing integer primary key column (defaults to "id").
func (b *Blueprint) BigID(name ...string) *Column {
	colName := "id"
	if len(name) > 0 && name[0] != "" {
		colName = name[0]
	}
	return b.addCol(colName, "bigint", 0).Primary().AutoIncrement().NotNull()
}

func (b *Blueprint) String(name string, length ...int) *Column {
	l := 255
	if len(length) > 0 && length[0] > 0 {
		l = length[0]
	}
	return b.addCol(name, "string", l)
}

func (b *Blueprint) Text(name string) *Column      { return b.addCol(name, "text", 0) }
func (b *Blueprint) Int(name string) *Column       { return b.addCol(name, "int", 0) }
func (b *Blueprint) BigInt(name string) *Column    { return b.addCol(name, "bigint", 0) }
func (b *Blueprint) Bool(name string) *Column      { return b.addCol(name, "bool", 0) }
func (b *Blueprint) JSON(name string) *Column      { return b.addCol(name, "json", 0) }
func (b *Blueprint) UUID(name string) *Column      { return b.addCol(name, "uuid", 0) }
func (b *Blueprint) Timestamp(name string) *Column { return b.addCol(name, "timestamp", 0) }
func (b *Blueprint) ForeignID(name string) *Column { return b.addCol(name, "uuid", 0) }

// Timestamps adds standard created_at and updated_at columns with CURRENT_TIMESTAMP default.
func (b *Blueprint) Timestamps() {
	b.addCol("created_at", "timestamp_default", 0).NotNull()
	b.addCol("updated_at", "timestamp_default", 0).NotNull()
}

// SoftDeletes adds a nullable deleted_at timestamp column.
func (b *Blueprint) SoftDeletes() {
	b.addCol("deleted_at", "timestamp", 0).Nullable()
}

func (b *Blueprint) Index(cols ...string) {
	if len(cols) > 0 {
		b.indexes = append(b.indexes, indexDef{cols: cols})
	}
}

func (b *Blueprint) Unique(cols ...string) {
	if len(cols) > 0 {
		b.indexes = append(b.indexes, indexDef{unique: true, cols: cols})
	}
}

func (b *Blueprint) DropColumn(name string) {
	if strings.TrimSpace(name) != "" {
		b.dropColumns = append(b.dropColumns, name)
	}
}

// Create builds and executes a CREATE TABLE IF NOT EXISTS migration against ctx's DB/Tx.
func Create(ctx context.Context, table string, fn func(*Blueprint)) error {
	d := ResolveDialect(ctx)
	stmts := CreateSQL(d, table, fn)
	return execStatements(ctx, stmts)
}

// Alter builds and executes ALTER TABLE / index statements against ctx's DB/Tx.
func Alter(ctx context.Context, table string, fn func(*Blueprint)) error {
	d := ResolveDialect(ctx)
	stmts := AlterSQL(d, table, fn)
	return execStatements(ctx, stmts)
}

// Drop executes DROP TABLE against ctx's DB/Tx.
func Drop(ctx context.Context, table string) error {
	d := ResolveDialect(ctx)
	return execStatements(ctx, []string{DropSQL(d, table, false)})
}

// DropIfExists executes DROP TABLE IF EXISTS against ctx's DB/Tx.
func DropIfExists(ctx context.Context, table string) error {
	d := ResolveDialect(ctx)
	return execStatements(ctx, []string{DropSQL(d, table, true)})
}

func execStatements(ctx context.Context, stmts []string) error {
	ex := database.ExecerFrom(ctx)
	if ex == nil {
		return errors.New("schema: no database connection or transaction attached to context")
	}
	for _, stmt := range stmts {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := ex.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("schema: failed executing %q: %w", stmt, err)
		}
	}
	return nil
}

// CreateSQL compiles a CREATE TABLE blueprint into dialect-specific DDL statements.
func CreateSQL(d dialect.Dialect, table string, fn func(*Blueprint)) []string {
	if d == nil {
		d = &dialect.SQLiteDialect{}
	}
	bp := &Blueprint{}
	if fn != nil {
		fn(bp)
	}

	colDefs := make([]string, 0, len(bp.columns))
	for _, c := range bp.columns {
		colDefs = append(colDefs, renderColumnDef(d, c))
	}

	stmts := []string{
		fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (\n    %s\n);", d.QuoteIdentifier(table), strings.Join(colDefs, ",\n    ")),
	}
	return append(stmts, renderIndexes(d, table, bp.indexes)...)
}

// AlterSQL compiles ADD COLUMN, DROP COLUMN, and index DDL statements.
func AlterSQL(d dialect.Dialect, table string, fn func(*Blueprint)) []string {
	if d == nil {
		d = &dialect.SQLiteDialect{}
	}
	bp := &Blueprint{}
	if fn != nil {
		fn(bp)
	}

	qTable := d.QuoteIdentifier(table)
	stmts := make([]string, 0, len(bp.columns)+len(bp.dropColumns)+len(bp.indexes))
	for _, c := range bp.columns {
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;", qTable, renderColumnDef(d, c)))
	}
	for _, col := range bp.dropColumns {
		stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", qTable, d.QuoteIdentifier(col)))
	}
	return append(stmts, renderIndexes(d, table, bp.indexes)...)
}

// DropSQL builds a dialect-quoted DROP TABLE statement.
func DropSQL(d dialect.Dialect, table string, ifExists bool) string {
	if d == nil {
		d = &dialect.SQLiteDialect{}
	}
	if ifExists {
		return fmt.Sprintf("DROP TABLE IF EXISTS %s;", d.QuoteIdentifier(table))
	}
	return fmt.Sprintf("DROP TABLE %s;", d.QuoteIdentifier(table))
}

func renderIndexes(d dialect.Dialect, table string, indexes []indexDef) []string {
	out := make([]string, 0, len(indexes))
	for _, idx := range indexes {
		kind := "INDEX"
		prefix := "idx"
		if idx.unique {
			kind = "UNIQUE INDEX"
			prefix = "uidx"
		}
		quoted := make([]string, len(idx.cols))
		for i, c := range idx.cols {
			quoted[i] = d.QuoteIdentifier(c)
		}
		idxName := fmt.Sprintf("%s_%s_%s", prefix, table, strings.Join(idx.cols, "_"))
		out = append(out, fmt.Sprintf("CREATE %s IF NOT EXISTS %s ON %s (%s);",
			kind, d.QuoteIdentifier(idxName), d.QuoteIdentifier(table), strings.Join(quoted, ", ")))
	}
	return out
}

func renderColumnDef(d dialect.Dialect, c *Column) string {
	var b strings.Builder
	b.WriteString(d.QuoteIdentifier(c.name))
	b.WriteByte(' ')

	if c.autoIncrement && d.Name() == "sqlite" {
		b.WriteString("INTEGER PRIMARY KEY AUTOINCREMENT")
	} else {
		b.WriteString(sqlType(d, c))
		if c.primary {
			b.WriteString(" PRIMARY KEY")
		}
		if c.autoIncrement && d.Name() != "postgres" {
			b.WriteByte(' ')
			b.WriteString(d.AutoIncrementKeyword())
		}
	}

	if c.unique && !c.primary {
		b.WriteString(" UNIQUE")
	}
	if c.hasNullSet && !c.primary {
		if c.nullable {
			b.WriteString(" NULL")
		} else {
			b.WriteString(" NOT NULL")
		}
	}
	if c.colKind == "timestamp_default" {
		b.WriteString(" DEFAULT ")
		b.WriteString(d.DefaultTimestamp())
	} else if c.hasDefault {
		b.WriteString(" DEFAULT ")
		b.WriteString(formatDefault(c.defaultVal))
	}
	if c.refTable != "" && c.refCol != "" {
		b.WriteString(fmt.Sprintf(" REFERENCES %s (%s)", d.QuoteIdentifier(c.refTable), d.QuoteIdentifier(c.refCol)))
		if c.onDelete != "" {
			b.WriteString(" ON DELETE ")
			b.WriteString(strings.ToUpper(c.onDelete))
		}
	}
	return b.String()
}

func sqlType(d dialect.Dialect, c *Column) string {
	switch c.colKind {
	case "uuid":
		return d.UUIDType()
	case "string":
		return fmt.Sprintf("VARCHAR(%d)", c.length)
	case "text":
		return "TEXT"
	case "int":
		return "INTEGER"
	case "bigint":
		if c.autoIncrement && d.Name() == "postgres" {
			return "BIGSERIAL"
		}
		return "BIGINT"
	case "bool":
		return d.BooleanType()
	case "json":
		return d.JSONType()
	case "timestamp", "timestamp_default":
		return "TIMESTAMP"
	default:
		return "TEXT"
	}
}

func formatDefault(v any) string {
	switch val := v.(type) {
	case string:
		return "'" + strings.ReplaceAll(val, "'", "''") + "'"
	case bool:
		if val {
			return "TRUE"
		}
		return "FALSE"
	default:
		return fmt.Sprintf("%v", val)
	}
}
