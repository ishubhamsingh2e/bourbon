package migrator

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

type stubResult struct{}

func (stubResult) LastInsertId() (int64, error) { return 0, nil }
func (stubResult) RowsAffected() (int64, error) { return 0, nil }

type dryRunStubDB struct{}

func (d dryRunStubDB) Ping(context.Context) error                              { return nil }
func (d dryRunStubDB) Close() error                                            { return nil }
func (d dryRunStubDB) Exec(context.Context, string, ...any) (sql.Result, error) { return stubResult{}, nil }
func (d dryRunStubDB) Query(context.Context, string, ...any) (*sql.Rows, error) { return nil, nil }
func (d dryRunStubDB) QueryRow(context.Context, string, ...any) *sql.Row       { return nil }
func (d dryRunStubDB) BeginTx(context.Context, *sql.TxOptions) (database.Tx, error) {
	return nil, nil
}
func (d dryRunStubDB) Replica() database.DB                      { return d }
func (d dryRunStubDB) Connection(string) (database.DB, error)    { return d, nil }

func TestGoRunnerDryRunAndCreateGoWithoutDriver(t *testing.T) {
	runner := NewGoRunner(dryRunStubDB{}, &dialect.SQLiteDialect{},
		GoMigration{
			Version: 202612050001,
			Name:    "create_articles",
			Up: func(ctx context.Context) error {
				return schema.Create(ctx, "articles", func(tbl *schema.Blueprint) {
					tbl.ID()
					tbl.String("title").NotNull()
					tbl.Timestamps()
				})
			},
			Down: func(ctx context.Context) error {
				return schema.DropIfExists(ctx, "articles")
			},
		},
		GoMigration{
			Version: 202612050002,
			Name:    "drop_legacy_column",
			Up: func(ctx context.Context) error {
				return schema.Alter(ctx, "articles", func(tbl *schema.Blueprint) {
					tbl.Bool("published").Default(false)
					tbl.DropColumn("legacy_col")
				})
			},
		},
	)

	plans, err := runner.DryRun(context.Background())
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	if len(plans) != 2 || len(plans[1].Destructive) != 1 || !plans[1].MissingDown {
		t.Fatalf("unexpected DryRun plans: %+v", plans)
	}

	migDir := t.TempDir()
	dest, err := CreateGo(migDir, "create_invoices_table")
	if err != nil {
		t.Fatalf("CreateGo failed: %v", err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil || !strings.Contains(string(raw), `schema.Create(ctx, "invoices"`) {
		t.Fatalf("unexpected CreateGo output (%v):\n%s", err, string(raw))
	}
}
