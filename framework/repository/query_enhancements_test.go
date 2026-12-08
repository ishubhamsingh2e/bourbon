package repository

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
)

type recordedExec struct {
	query string
	args  []any
}

type stubExecResult struct {
	affected int64
}

func (r stubExecResult) LastInsertId() (int64, error) { return 0, nil }
func (r stubExecResult) RowsAffected() (int64, error) { return r.affected, nil }

type stubDB struct {
	execs []recordedExec
}

func (s *stubDB) Query(_ context.Context, _ string, _ ...any) (*sql.Rows, error) {
	return nil, nil
}
func (s *stubDB) QueryRow(_ context.Context, _ string, _ ...any) *sql.Row {
	return nil
}
func (s *stubDB) Exec(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.execs = append(s.execs, recordedExec{query: query, args: args})
	return stubExecResult{affected: 1}, nil
}
func (s *stubDB) BeginTx(_ context.Context, _ *sql.TxOptions) (database.Tx, error) {
	return nil, nil
}
func (s *stubDB) Replica() database.DB                   { return s }
func (s *stubDB) Connection(string) (database.DB, error) { return s, nil }
func (s *stubDB) Ping(context.Context) error             { return nil }
func (s *stubDB) Close() error                           { return nil }

type softDoc struct {
	ID        int64      `db:"id,pk,default"`
	Title     string     `db:"title"`
	OrgID     int64      `db:"org_id"`
	DeletedAt *time.Time `db:"deleted_at"`
}

func (softDoc) TableName() string { return "docs" }

func TestQueryBuilderClausesAndSoftDeletesSQL(t *testing.T) {
	d := &dialect.PostgresDialect{}
	q := Query[softDoc]().
		Select("id", "title").
		Distinct().
		LeftJoin("orgs", "orgs.id = docs.org_id").
		WhereEq("org_id", 7).
		OrWhere("title", "=", "welcome").
		WhereGroup(func(g *Builder[softDoc]) {
			g.WhereEq("id", 1).OrWhere("id", "=", 2)
		}).
		GroupBy("id", "title").
		Having("COUNT(*) > ?", 1).
		OrderBy("id", "DESC").
		Limit(10).
		Offset(5)

	sqlStr, args, err := q.buildSelect(d, true)
	if err != nil {
		t.Fatalf("buildSelect failed: %v", err)
	}
	for _, want := range []string{
		`SELECT DISTINCT "docs"."id", "docs"."title" FROM "docs"`,
		`LEFT JOIN "orgs" ON orgs.id = docs.org_id`,
		`"docs"."deleted_at" IS NULL`,
		`AND ((org_id = $1) OR (title = $2) AND ((id = $3) OR (id = $4)))`,
		`GROUP BY "id", "title"`,
		`HAVING (COUNT(*) > $5)`,
		`ORDER BY "id" DESC LIMIT 10 OFFSET 5`,
	} {
		if !strings.Contains(sqlStr, want) {
			t.Fatalf("expected SQL to contain %q, got:\n%s", want, sqlStr)
		}
	}
	if len(args) != 5 {
		t.Fatalf("expected 5 args, got %d (%v)", len(args), args)
	}

	// OnlyTrashed & WithTrashed
	onlySQL, _, err := Query[softDoc]().OnlyTrashed().buildSelect(d, false)
	if err != nil || !strings.Contains(onlySQL, `"deleted_at" IS NOT NULL`) {
		t.Fatalf("expected OnlyTrashed IS NOT NULL, got: %s (err=%v)", onlySQL, err)
	}
	withSQL, _, err := Query[softDoc]().WithTrashed().buildSelect(d, false)
	if err != nil || strings.Contains(withSQL, "deleted_at") && strings.Contains(withSQL, "WHERE") {
		t.Fatalf("expected WithTrashed to omit soft-delete filter, got: %s (err=%v)", withSQL, err)
	}
}

func TestSQLStoreDefaultSkipCreateManyUpsertAndSoftDelete(t *testing.T) {
	db := &stubDB{}
	store, err := NewSQLStore[softDoc, int64](db, &dialect.PostgresDialect{})
	if err != nil {
		t.Fatalf("NewSQLStore failed: %v", err)
	}
	ctx := context.Background()

	// 1. Create skips zero-valued db:",default" ID field
	if err := store.Create(ctx, &softDoc{Title: "hello", OrgID: 3}); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if got := db.execs[0].query; strings.Contains(got, `"id"`) || !strings.Contains(got, `INSERT INTO "docs" ("title", "org_id", "deleted_at") VALUES ($1, $2, $3)`) {
		t.Fatalf("unexpected Create SQL: %s", got)
	}

	// 2. CreateMany
	if err := store.CreateMany(ctx, []softDoc{
		{Title: "a", OrgID: 1},
		{Title: "b", OrgID: 2},
	}); err != nil {
		t.Fatalf("CreateMany failed: %v", err)
	}
	if got := db.execs[1].query; !strings.Contains(got, "VALUES ($1, $2, $3), ($4, $5, $6)") {
		t.Fatalf("unexpected CreateMany SQL: %s", got)
	}

	// 3. Upsert (Postgres ON CONFLICT)
	if err := store.Upsert(ctx, &softDoc{ID: 9, Title: "up", OrgID: 4}, []string{"id"}, "title"); err != nil {
		t.Fatalf("Upsert failed: %v", err)
	}
	if got := db.execs[2].query; !strings.Contains(got, `ON CONFLICT ("id") DO UPDATE SET "title" = EXCLUDED."title"`) {
		t.Fatalf("unexpected Upsert SQL: %s", got)
	}

	// 4. Soft Delete -> UPDATE deleted_at, Restore -> UPDATE deleted_at = NULL, ForceDelete -> DELETE
	if err := store.Delete(ctx, 9); err != nil {
		t.Fatalf("Soft Delete failed: %v", err)
	}
	if got := db.execs[3].query; !strings.HasPrefix(got, `UPDATE "docs" SET "deleted_at" = $1`) {
		t.Fatalf("expected soft delete UPDATE, got: %s", got)
	}
	if _, err := store.Query().WhereEq("id", 9).Restore(ctx); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := db.execs[4].query; !strings.HasPrefix(got, `UPDATE "docs" SET "deleted_at" = $1`) || db.execs[4].args[0] != nil {
		t.Fatalf("expected Restore UPDATE deleted_at=nil, got: %s args=%v", got, db.execs[4].args)
	}
	if _, err := store.Query().WhereEq("id", 9).ForceDelete(ctx); err != nil {
		t.Fatalf("ForceDelete failed: %v", err)
	}
	if got := db.execs[5].query; !strings.HasPrefix(got, `DELETE FROM "docs"`) {
		t.Fatalf("expected ForceDelete DELETE, got: %s", got)
	}
}
