package migrator

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

// GoMigration defines a compiled Go migration with Up and optional Down handlers.
type GoMigration struct {
	Version int64
	Name    string
	Up      func(ctx context.Context) error
	Down    func(ctx context.Context) error
}

// GoRegistry collects Go migrations, typically via package init() calls.
type GoRegistry struct {
	mu         sync.RWMutex
	migrations map[int64]GoMigration
}

// NewGoRegistry constructs an isolated GoMigration registry.
func NewGoRegistry() *GoRegistry {
	return &GoRegistry{migrations: make(map[int64]GoMigration)}
}

// DefaultGoRegistry is the global registry populated by db/migrations package init() hooks.
var DefaultGoRegistry = NewGoRegistry()

// RegisterGo registers one or more Go migrations on DefaultGoRegistry.
func RegisterGo(ms ...GoMigration) {
	DefaultGoRegistry.Register(ms...)
}

// Register adds migrations to r, sorting deterministically on All().
func (r *GoRegistry) Register(ms ...GoMigration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range ms {
		r.migrations[m.Version] = m
	}
}

// All returns all registered GoMigrations sorted ascending by Version.
func (r *GoRegistry) All() []GoMigration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]GoMigration, 0, len(r.migrations))
	for _, m := range r.migrations {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out
}

// GoRunner executes, tracks, rolls back, and dry-runs compiled Go migrations.
type GoRunner struct {
	db         database.DB
	dialect    dialect.Dialect
	migrations []GoMigration
	table      string
}

// NewGoRunner constructs a GoRunner for db and optional explicit migrations (defaults to DefaultGoRegistry.All()).
func NewGoRunner(db database.DB, d dialect.Dialect, migrations ...GoMigration) *GoRunner {
	if len(migrations) == 0 {
		migrations = DefaultGoRegistry.All()
	}
	if d == nil {
		if p, ok := db.(interface{ DriverName() string }); ok {
			if resolved, err := dialect.Get(p.DriverName()); err == nil {
				d = resolved
			}
		}
		if d == nil {
			d = &dialect.SQLiteDialect{}
		}
	}
	sorted := make([]GoMigration, len(migrations))
	copy(sorted, migrations)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Version < sorted[j].Version })

	return &GoRunner{
		db:         db,
		dialect:    d,
		migrations: sorted,
		table:      "_bourbon_migrations",
	}
}

func (g *GoRunner) ensureTable(ctx context.Context) error {
	ddl := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		version BIGINT PRIMARY KEY,
		name VARCHAR(255) NOT NULL,
		batch INTEGER NOT NULL,
		checksum VARCHAR(64) NOT NULL,
		applied_at TIMESTAMP NOT NULL
	)`, g.table)
	_, err := g.db.Exec(ctx, ddl)
	return err
}

func (g *GoRunner) appliedRecords(ctx context.Context) (map[int64]MigrationStatus, map[int64]int, error) {
	applied := make(map[int64]MigrationStatus)
	batches := make(map[int64]int)
	if g.db == nil {
		return applied, batches, nil
	}

	rows, err := g.db.Query(ctx, fmt.Sprintf("SELECT version, name, batch, applied_at FROM %s ORDER BY version ASC", g.table))
	if err != nil || rows == nil {
		return applied, batches, nil
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var ver int64
		var name string
		var batch int
		var at time.Time
		if scanErr := rows.Scan(&ver, &name, &batch, &at); scanErr != nil {
			return nil, nil, scanErr
		}
		tCopy := at
		applied[ver] = MigrationStatus{
			Version:   ver,
			Name:      name,
			Applied:   true,
			AppliedAt: &tCopy,
		}
		batches[ver] = batch
	}
	return applied, batches, rows.Err()
}

// Status reports applied/pending state for every registered Go migration.
func (g *GoRunner) Status(ctx context.Context) ([]MigrationStatus, error) {
	if g.db == nil {
		return nil, errors.New("migrator: db cannot be nil")
	}
	applied, _, err := g.appliedRecords(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]MigrationStatus, 0, len(g.migrations))
	for _, m := range g.migrations {
		st := MigrationStatus{Version: m.Version, Name: m.Name}
		if prev, ok := applied[m.Version]; ok {
			st.Applied = true
			st.AppliedAt = prev.AppliedAt
		}
		out = append(out, st)
	}
	return out, nil
}

// Migrate applies all pending Go migrations in ascending order inside transactions.
func (g *GoRunner) Migrate(ctx context.Context) error {
	if g.db == nil {
		return errors.New("migrator: db cannot be nil")
	}
	unlock, err := AcquireAdvisoryLock(ctx, g.db, g.dialect, "bourbon_go_migrations_"+g.table)
	if err != nil {
		return err
	}
	defer func() { _ = unlock() }()

	if err := g.ensureTable(ctx); err != nil {
		return err
	}
	applied, batches, err := g.appliedRecords(ctx)
	if err != nil {
		return err
	}

	nextBatch := 1
	for _, b := range batches {
		if b >= nextBatch {
			nextBatch = b + 1
		}
	}

	for _, m := range g.migrations {
		if _, done := applied[m.Version]; done {
			continue
		}
		if m.Up == nil {
			return fmt.Errorf("migrator: migration %d_%s has nil Up function", m.Version, m.Name)
		}

		sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", m.Version, m.Name)))
		ins := g.dialect.Rebind(fmt.Sprintf(
			"INSERT INTO %s (version, name, batch, checksum, applied_at) VALUES (?, ?, ?, ?, ?)",
			g.table,
		))
		if err := g.runOne(ctx, func(txCtx context.Context) error {
			if err := m.Up(txCtx); err != nil {
				return fmt.Errorf("migrator: failed applying %d_%s: %w", m.Version, m.Name, err)
			}
			ex := database.ExecerFrom(txCtx)
			if ex == nil {
				ex = g.db
			}
			if _, err := ex.Exec(txCtx, ins, m.Version, m.Name, nextBatch, hex.EncodeToString(sum[:]), time.Now().UTC()); err != nil {
				return fmt.Errorf("migrator: failed recording migration %d_%s: %w", m.Version, m.Name, err)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// Rollback reverts the latest applied batch of Go migrations (or returns an error if Down is nil).
func (g *GoRunner) Rollback(ctx context.Context) error {
	if g.db == nil {
		return errors.New("migrator: db cannot be nil")
	}
	_, batches, err := g.appliedRecords(ctx)
	if err != nil {
		return err
	}
	maxBatch := 0
	for _, b := range batches {
		if b > maxBatch {
			maxBatch = b
		}
	}
	if maxBatch == 0 {
		return nil
	}

	for i := len(g.migrations) - 1; i >= 0; i-- {
		m := g.migrations[i]
		if batches[m.Version] != maxBatch {
			continue
		}
		if err := g.rollbackOne(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// Reset reverts all applied Go migrations in reverse order.
func (g *GoRunner) Reset(ctx context.Context) error {
	if g.db == nil {
		return errors.New("migrator: db cannot be nil")
	}
	applied, _, err := g.appliedRecords(ctx)
	if err != nil {
		return err
	}
	for i := len(g.migrations) - 1; i >= 0; i-- {
		m := g.migrations[i]
		if _, ok := applied[m.Version]; !ok {
			continue
		}
		if err := g.rollbackOne(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (g *GoRunner) rollbackOne(ctx context.Context, m GoMigration) error {
	if m.Down == nil {
		return fmt.Errorf("migrator: migration %d_%s is forward-only (no Down handler)", m.Version, m.Name)
	}
	del := g.dialect.Rebind(fmt.Sprintf("DELETE FROM %s WHERE version = ?", g.table))
	return g.runOne(ctx, func(txCtx context.Context) error {
		if err := m.Down(txCtx); err != nil {
			return fmt.Errorf("migrator: failed rolling back %d_%s: %w", m.Version, m.Name, err)
		}
		ex := database.ExecerFrom(txCtx)
		if ex == nil {
			ex = g.db
		}
		_, err := ex.Exec(txCtx, del, m.Version)
		return err
	})
}

func (g *GoRunner) runOne(ctx context.Context, fn func(context.Context) error) error {
	baseCtx := schema.WithDialect(database.WithDB(ctx, g.db), g.dialect)
	if g.dialect.Name() == "mysql" {
		// MySQL performs implicit commits on DDL, so execute outside an enveloping transaction.
		return fn(baseCtx)
	}
	return database.InTx(baseCtx, g.db, fn)
}

// DryRun captures compiled SQL statements emitted by pending/all Go migrations without touching the database and checks destructive DDL.
func (g *GoRunner) DryRun(ctx context.Context) ([]MigrationPlan, error) {
	applied := make(map[int64]MigrationStatus)
	if g.db != nil {
		if rec, _, err := g.appliedRecords(ctx); err == nil {
			applied = rec
		}
	}

	plans := make([]MigrationPlan, 0, len(g.migrations))
	for _, m := range g.migrations {
		if _, done := applied[m.Version]; done {
			continue
		}
		recDB := &dryRunRecorder{dialect: g.dialect}
		dryCtx := schema.WithDialect(database.WithDB(ctx, recDB), g.dialect)
		if m.Up != nil {
			_ = m.Up(dryCtx)
		}
		sqlDump := strings.Join(recDB.stmts, "\n")
		findings := InspectSQL(fmt.Sprintf("%d_%s.go", m.Version, m.Name), sqlDump)
		plans = append(plans, MigrationPlan{
			Version:     m.Version,
			Name:        fmt.Sprintf("%d_%s.go", m.Version, m.Name),
			Destructive: findings,
			MissingDown: m.Down == nil,
		})
	}
	return plans, nil
}

type dryRunRecorder struct {
	dialect dialect.Dialect
	stmts   []string
}

func (d *dryRunRecorder) DriverName() string             { return d.dialect.Name() }
func (d *dryRunRecorder) Ping(context.Context) error     { return nil }
func (d *dryRunRecorder) Close() error                   { return nil }
func (d *dryRunRecorder) Replica() database.DB           { return d }
func (d *dryRunRecorder) Connection(string) (database.DB, error) { return d, nil }
func (d *dryRunRecorder) Query(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("dryrun: queries disabled")
}
func (d *dryRunRecorder) QueryRow(context.Context, string, ...any) *sql.Row { return nil }
func (d *dryRunRecorder) BeginTx(context.Context, *sql.TxOptions) (database.Tx, error) {
	return d, nil
}
func (d *dryRunRecorder) Commit() error   { return nil }
func (d *dryRunRecorder) Rollback() error { return nil }
func (d *dryRunRecorder) Exec(_ context.Context, query string, _ ...any) (sql.Result, error) {
	d.stmts = append(d.stmts, query)
	return dryRunResult{}, nil
}

type dryRunResult struct{}

func (dryRunResult) LastInsertId() (int64, error) { return 0, nil }
func (dryRunResult) RowsAffected() (int64, error) { return 0, nil }

// RunGoCLI executes standard Go migration actions ("up", "rollback", "reset", "status", "dryrun") for cmd/migrate entrypoints.
func RunGoCLI(ctx context.Context, db database.DB, d dialect.Dialect, out io.Writer, args ...string) error {
	if out == nil {
		out = os.Stdout
	}
	action := "up"
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		action = strings.ToLower(strings.TrimSpace(args[0]))
	}

	runner := NewGoRunner(db, d)
	switch action {
	case "up", "migrate":
		if err := runner.Migrate(ctx); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
		_, _ = fmt.Fprintln(out, "Migrations applied successfully.")
	case "rollback", "down":
		if err := runner.Rollback(ctx); err != nil {
			return fmt.Errorf("rollback failed: %w", err)
		}
		_, _ = fmt.Fprintln(out, "Rollback completed successfully.")
	case "reset":
		if err := runner.Reset(ctx); err != nil {
			return fmt.Errorf("reset failed: %w", err)
		}
		_, _ = fmt.Fprintln(out, "All migrations rolled back successfully.")
	case "status":
		statuses, err := runner.Status(ctx)
		if err != nil {
			return fmt.Errorf("status check failed: %w", err)
		}
		if len(statuses) == 0 {
			_, _ = fmt.Fprintln(out, "No registered Go migrations found.")
			return nil
		}
		w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
		_, _ = fmt.Fprintln(w, "STATUS\tMIGRATION\tAPPLIED AT")
		for _, s := range statuses {
			statusStr := "Pending"
			appliedAtStr := "-"
			if s.Applied {
				statusStr = "Applied"
				if s.AppliedAt != nil {
					appliedAtStr = s.AppliedAt.Format("2006-01-02 15:04:05")
				}
			}
			_, _ = fmt.Fprintf(w, "%s\t%d_%s\t%s\n", statusStr, s.Version, s.Name, appliedAtStr)
		}
		_ = w.Flush()
	case "dryrun", "plan":
		plans, err := runner.DryRun(ctx)
		if err != nil {
			return fmt.Errorf("dryrun failed: %w", err)
		}
		destructiveCount := 0
		for _, p := range plans {
			if len(p.Destructive) == 0 && !p.MissingDown {
				_, _ = fmt.Fprintf(out, "OK   %s\n", p.Name)
				continue
			}
			if p.MissingDown {
				_, _ = fmt.Fprintf(out, "WARN %s [MISSING DOWN] forward-only migration (no Down handler)\n", p.Name)
			}
			for _, f := range p.Destructive {
				destructiveCount++
				_, _ = fmt.Fprintf(out, "WARN %s:%d [DESTRUCTIVE] %s (%s)\n", f.File, f.Line, f.Reason, f.SQL)
			}
		}
		if destructiveCount > 0 {
			_, _ = fmt.Fprintf(out, "\nDetected %d destructive statement(s). Review before running db migrate.\n", destructiveCount)
		}
	default:
		return fmt.Errorf("unknown migration command: %s (supported: up, rollback, reset, status, dryrun)", action)
	}
	return nil
}

// CreateGo scaffolds a timestamped Go Blueprint migration file inside dir.
func CreateGo(dir, name string) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("migrator: failed creating migrations dir: %w", err)
	}
	if strings.TrimSpace(name) == "" {
		name = "migration"
	}

	ts := nextTimestampVersion(dir, ".go")
	snake := toSnakeCase(name)
	tbl := deriveTableName(snake)
	filename := fmt.Sprintf("%s_%s.go", ts, snake)
	dest := filepath.Join(dir, filename)

	pkg := sanitizePkgName(filepath.Base(dir))
	content := fmt.Sprintf(`package %s

import (
	"context"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

func init() {
	migrator.RegisterGo(migrator.GoMigration{
		Version: %s,
		Name:    %q,
		Up: func(ctx context.Context) error {
			return schema.Create(ctx, %q, func(t *schema.Blueprint) {
				t.ID()
				t.Timestamps()
			})
		},
		Down: func(ctx context.Context) error {
			return schema.DropIfExists(ctx, %q)
		},
	})
}
`, pkg, ts, snake, tbl, tbl)

	if err := os.WriteFile(dest, []byte(content), 0644); err != nil {
		return "", fmt.Errorf("migrator: failed writing Go migration file: %w", err)
	}
	return dest, nil
}

func nextTimestampVersion(dir, ext string) string {
	now := time.Now().UTC()
	tsStr := now.Format("20060102150405")
	curTs, _ := strconv.ParseInt(tsStr, 10, 64)
	var maxTs int64

	if entries, err := os.ReadDir(dir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() && strings.HasSuffix(ent.Name(), ext) {
				if parts := strings.SplitN(ent.Name(), "_", 2); len(parts) > 0 {
					if v, parseErr := strconv.ParseInt(parts[0], 10, 64); parseErr == nil && v > maxTs {
						maxTs = v
					}
				}
			}
		}
	}
	if maxTs >= curTs {
		if parsed, err := time.Parse("20060102150405", fmt.Sprintf("%d", maxTs)); err == nil {
			return parsed.Add(time.Second).Format("20060102150405")
		}
		return fmt.Sprintf("%d", maxTs+1)
	}
	return tsStr
}

func sanitizePkgName(base string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return '_'
	}, base)
	if clean == "" || (clean[0] >= '0' && clean[0] <= '9') {
		return "migrations"
	}
	return clean
}
