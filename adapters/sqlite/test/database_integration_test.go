package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

type testUserRow struct {
	ID        string     `db:"id"`
	Name      string     `db:"name"`
	Email     string     `db:"email"`
	Age       int        `db:"age"`
	CreatedAt time.Time  `db:"created_at"`
	DeletedAt *time.Time `db:"deleted_at"`
}

func setupQueryTestDB(t *testing.T) database.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		DSN: "file::memory:?cache=shared",
	})
	if err != nil {
		t.Fatalf("failed to open sqlite test db: %v", err)
	}

	ctx := context.Background()
	_, err = db.Exec(ctx, `CREATE TABLE IF NOT EXISTS users (
		id VARCHAR(36) PRIMARY KEY,
		name VARCHAR(255) NOT NULL,
		email VARCHAR(255) NOT NULL,
		age INTEGER NOT NULL,
		created_at TIMESTAMP NOT NULL,
		deleted_at TIMESTAMP NULL
	);`)
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	return db
}

func TestOpenURLAndContextSession(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "session.db")
	db, err := database.OpenURL("sqlite://" + dbPath)
	if err != nil {
		t.Fatalf("OpenURL failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	ctx := database.WithDB(context.Background(), db)
	if database.DBFromContext(ctx) != db {
		t.Fatalf("expected DBFromContext to return db")
	}
	if database.From(ctx) != db {
		t.Fatalf("expected From(ctx) outside tx to return db")
	}

	if _, err := db.Exec(ctx, `CREATE TABLE notes (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatalf("create table failed: %v", err)
	}

	err = database.InTx(ctx, db, func(txCtx context.Context) error {
		q := database.From(txCtx)
		if q == db {
			t.Fatalf("expected From(txCtx) inside InTx to return active Tx, not primary db")
		}
		_, execErr := database.ExecerFrom(txCtx).Exec(txCtx, `INSERT INTO notes (id) VALUES ('n1')`)
		return execErr
	})
	if err != nil {
		t.Fatalf("InTx failed: %v", err)
	}
}

func TestQueryAllAndQueryOne(t *testing.T) {
	db := setupQueryTestDB(t)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	_, err := database.Exec(ctx, db, "INSERT INTO users (id, name, email, age, created_at) VALUES (?, ?, ?, ?, ?)",
		"u1", "Alice", "alice@example.com", 30, now,
	)
	if err != nil {
		t.Fatalf("failed to insert u1: %v", err)
	}
	_, err = database.Exec(ctx, db, "INSERT INTO users (id, name, email, age, created_at) VALUES (?, ?, ?, ?, ?)",
		"u2", "Bob", "bob@example.com", 25, now,
	)
	if err != nil {
		t.Fatalf("failed to insert u2: %v", err)
	}

	users, err := database.QueryAll[testUserRow](ctx, db, "SELECT * FROM users WHERE age >= ? ORDER BY name ASC", 20)
	if err != nil {
		t.Fatalf("QueryAll failed: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("expected 2 users, got %d", len(users))
	}
	if users[0].Name != "Alice" || users[1].Name != "Bob" {
		t.Errorf("unexpected user names: %+v", users)
	}

	user, err := database.QueryOne[testUserRow](ctx, db, "SELECT * FROM users WHERE id = ?", "u1")
	if err != nil {
		t.Fatalf("QueryOne failed: %v", err)
	}
	if user.Email != "alice@example.com" {
		t.Errorf("expected alice@example.com, got %s", user.Email)
	}

	missingUser, err := database.QueryOne[testUserRow](ctx, db, "SELECT * FROM users WHERE id = ?", "non-existent")
	if !errors.Is(err, database.ErrNotFound) {
		t.Errorf("expected database.ErrNotFound, got: %v (user: %+v)", err, missingUser)
	}
}

func TestRawQueryWithNamedParameters(t *testing.T) {
	db := setupQueryTestDB(t)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	_, err := database.Exec(ctx, db, "INSERT INTO users (id, name, email, age, created_at) VALUES (?, ?, ?, ?, ?)",
		"u3", "Charlie", "charlie@example.com", 35, now,
	)
	if err != nil {
		t.Fatalf("insert failed: %v", err)
	}

	var user testUserRow
	err = database.Raw(db, "SELECT * FROM users WHERE email = :email AND age = :age", database.Params{
		"email": "charlie@example.com",
		"age":   35,
	}).ScanOne(ctx, &user)
	if err != nil {
		t.Fatalf("ScanOne with named params failed: %v", err)
	}
	if user.Name != "Charlie" {
		t.Errorf("expected Charlie, got %s", user.Name)
	}

	var users []testUserRow
	err = database.Raw(db, "SELECT * FROM users WHERE age > :min_age", database.Params{
		"min_age": 30,
	}).ScanAll(ctx, &users)
	if err != nil {
		t.Fatalf("ScanAll failed: %v", err)
	}
	if len(users) != 1 || users[0].Name != "Charlie" {
		t.Errorf("expected Charlie in users, got %+v", users)
	}
}

func TestBlueprintLiveExecutionOnSQLite(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{DSN: "file::memory:?cache=shared"})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	ctx := database.WithDB(context.Background(), db)
	if err := schema.Create(ctx, "posts", func(tbl *schema.Blueprint) {
		tbl.ID()
		tbl.String("title").NotNull()
		tbl.Timestamps()
	}); err != nil {
		t.Fatalf("schema.Create failed: %v", err)
	}

	if err := schema.Alter(ctx, "posts", func(tbl *schema.Blueprint) {
		tbl.Bool("published").Default(false)
	}); err != nil {
		t.Fatalf("schema.Alter failed: %v", err)
	}

	if _, err := db.Exec(ctx, `INSERT INTO posts (id, title) VALUES ('p1', 'Hello Schema')`); err != nil {
		t.Fatalf("insert into blueprint-created table failed: %v", err)
	}

	if err := schema.DropIfExists(ctx, "posts"); err != nil {
		t.Fatalf("schema.DropIfExists failed: %v", err)
	}
}

func TestMigratorLifecycleAndInCodeHelper(t *testing.T) {
	tempDir := t.TempDir()

	db, err := sql.Open("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite db: %v", err)
	}
	defer func() { _ = db.Close() }()

	upSQL := "CREATE TABLE users (id VARCHAR(36) PRIMARY KEY, email VARCHAR(255) NOT NULL);"
	downSQL := "DROP TABLE users;"
	path, err := migrator.Create(tempDir, "create_users_table", upSQL, downSQL)
	if err != nil {
		t.Fatalf("failed to create migration file: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("migration file was not written: %v", err)
	}

	m, err := migrator.New(db, tempDir, "sqlite3")
	if err != nil {
		t.Fatalf("failed to construct migrator: %v", err)
	}

	statuses, err := m.Status()
	if err != nil {
		t.Fatalf("failed getting status: %v", err)
	}
	if len(statuses) != 1 || statuses[0].Applied {
		t.Errorf("expected 1 unapplied migration, got %+v", statuses)
	}

	if err := m.Migrate(); err != nil {
		t.Fatalf("migration failed: %v", err)
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		t.Fatalf("table users query failed: %v", err)
	}

	ver, err := m.Version()
	if err != nil || ver == 0 {
		t.Fatalf("expected version > 0, got %d, err: %v", ver, err)
	}

	if err := m.Rollback(); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}

	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err == nil {
		t.Errorf("expected error querying dropped users table, but got none")
	}
}

type mockProvider struct {
	db     *sql.DB
	driver string
}

func (m *mockProvider) SQLDB() *sql.DB     { return m.db }
func (m *mockProvider) DriverName() string { return m.driver }

func TestInCodeMigrateHelper(t *testing.T) {
	tempDir := t.TempDir()

	db, err := sql.Open("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite db: %v", err)
	}
	defer func() { _ = db.Close() }()

	_, err = migrator.Create(tempDir, "create_items_table",
		"CREATE TABLE items (id VARCHAR(36) PRIMARY KEY, title VARCHAR(255) NOT NULL);",
		"DROP TABLE items;",
	)
	if err != nil {
		t.Fatalf("failed creating migration file: %v", err)
	}

	provider := &mockProvider{db: db, driver: "sqlite3"}

	statuses, err := migrator.Status(provider, tempDir)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if len(statuses) != 1 || statuses[0].Applied {
		t.Errorf("expected 1 unapplied migration, got %+v", statuses)
	}

	if err := migrator.Migrate(provider, tempDir); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	v, err := migrator.Version(provider, tempDir)
	if err != nil || v == 0 {
		t.Fatalf("expected version > 0, got %d, err: %v", v, err)
	}

	if err := migrator.Rollback(provider, tempDir); err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}
}

func TestNamedParamsPreservesPostgresCastsAndQuotes(t *testing.T) {
	db := setupQueryTestDB(t)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	_, err := database.Exec(ctx, db,
		"INSERT INTO users (id, name, email, age, created_at) VALUES (:id, ':not_a_param', :email, :age, CURRENT_TIMESTAMP)",
		database.Params{"id": "u_cast", "email": "cast@example.com", "age": 22},
	)
	if err != nil {
		t.Fatalf("Exec with quoted colon failed: %v", err)
	}

	u, err := database.QueryOne[testUserRow](ctx, db, "SELECT id, name, email, age, created_at, deleted_at FROM users WHERE id = ?", "u_cast")
	if err != nil {
		t.Fatalf("QueryOne failed: %v", err)
	}
	if u.Name != ":not_a_param" {
		t.Fatalf("expected literal ':not_a_param', got %q", u.Name)
	}
}

func TestStreamAndQueryPage(t *testing.T) {
	db := setupQueryTestDB(t)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	for _, id := range []string{"a", "b", "c", "d", "e"} {
		_, err := database.Exec(ctx, db,
			"INSERT INTO users (id, name, email, age, created_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)",
			id, "User "+id, id+"@example.com", 20,
		)
		if err != nil {
			t.Fatalf("insert failed: %v", err)
		}
	}

	var streamed []string
	err := database.Stream[testUserRow](ctx, db, "SELECT id, name, email, age, created_at, deleted_at FROM users ORDER BY id ASC", func(u testUserRow) error {
		streamed = append(streamed, u.ID)
		return nil
	})
	if err != nil || len(streamed) != 5 {
		t.Fatalf("Stream failed: len=%d err=%v", len(streamed), err)
	}

	page, err := database.QueryPage[testUserRow](ctx, db, "SELECT id, name, email, age, created_at, deleted_at FROM users ORDER BY id ASC", database.PageRequest{
		Page:     1,
		PageSize: 2,
	})
	if err != nil {
		t.Fatalf("QueryPage failed: %v", err)
	}
	if len(page.Items) != 2 || !page.HasMore {
		t.Fatalf("unexpected page: %+v", page)
	}
}

func TestContextTxSavepointsAndAfterCommit(t *testing.T) {
	db := setupQueryTestDB(t)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	committed := false
	err := database.InTx(ctx, db, func(txCtx context.Context) error {
		if _, err := database.Exec(txCtx, db, "INSERT INTO users (id, name, email, age, created_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)", "tx1", "Outer", "o@example.com", 30); err != nil {
			return err
		}

		_ = database.InTx(txCtx, db, func(innerCtx context.Context) error {
			_, _ = database.Exec(innerCtx, db, "INSERT INTO users (id, name, email, age, created_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)", "tx2", "Inner", "i@example.com", 30)
			return errors.New("rollback inner")
		})

		database.AfterCommit(txCtx, func(ctx context.Context) error {
			committed = true
			return nil
		})
		if committed {
			t.Fatalf("AfterCommit must not run before commit")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("InTx failed: %v", err)
	}
	if !committed {
		t.Fatalf("AfterCommit did not run after commit")
	}

	if _, err := database.QueryOne[testUserRow](ctx, db, "SELECT id, name, email, age, created_at, deleted_at FROM users WHERE id = ?", "tx1"); err != nil {
		t.Fatalf("outer row should be committed: %v", err)
	}
	if _, err := database.QueryOne[testUserRow](ctx, db, "SELECT id, name, email, age, created_at, deleted_at FROM users WHERE id = ?", "tx2"); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("inner savepoint row should have rolled back, got: %v", err)
	}
}

func TestSQLLogStoreAndRestore(t *testing.T) {
	db, err := sql.Open("sqlite", "file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	store := migrator.NewSQLLogStore(db)
	ctx := context.Background()
	if err := store.EnsureSchema(ctx); err != nil {
		t.Fatalf("EnsureSchema failed: %v", err)
	}

	err = store.Record(ctx, migrator.MigrationLogEntry{
		Version:    202612040001,
		Name:       "202612040001_create_todos.sql",
		Direction:  "up",
		UpSQL:      "CREATE TABLE todos (id TEXT PRIMARY KEY);",
		DownSQL:    "DROP TABLE todos;",
		Status:     "applied",
		Env:        "development",
		DurationMS: 4,
	})
	if err != nil {
		t.Fatalf("Record failed: %v", err)
	}

	history, err := store.History(ctx)
	if err != nil || len(history) != 1 {
		t.Fatalf("History failed: len=%d err=%v", len(history), err)
	}

	restoreDir := t.TempDir()
	restored, err := migrator.RestoreFiles(restoreDir, history)
	if err != nil || len(restored) != 1 {
		t.Fatalf("RestoreFiles failed: restored=%v err=%v", restored, err)
	}
	data, err := os.ReadFile(filepath.Join(restoreDir, "202612040001_create_todos.sql"))
	if err != nil || len(data) == 0 {
		t.Fatalf("restored file missing or empty: %v", err)
	}
}

func TestGoRunnerMigrateDryRunRollbackAndReset(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{DSN: "file::memory:?cache=shared"})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	firstMig := migrator.GoMigration{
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
	}

	secondMig := migrator.GoMigration{
		Version: 202612050002,
		Name:    "drop_legacy_column",
		Up: func(ctx context.Context) error {
			return schema.Alter(ctx, "articles", func(tbl *schema.Blueprint) {
				tbl.Bool("published").Default(false)
				tbl.DropColumn("legacy_col")
			})
		},
	}

	runner := migrator.NewGoRunner(db, &dialect.SQLiteDialect{}, firstMig, secondMig)
	ctx := context.Background()

	plans, err := runner.DryRun(ctx)
	if err != nil {
		t.Fatalf("DryRun failed: %v", err)
	}
	if len(plans) != 2 || len(plans[1].Destructive) != 1 || !plans[1].MissingDown {
		t.Fatalf("unexpected DryRun plans: %+v", plans)
	}

	safeRunner := migrator.NewGoRunner(db, &dialect.SQLiteDialect{}, firstMig)
	if err := safeRunner.Migrate(ctx); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	statuses, err := safeRunner.Status(ctx)
	if err != nil || len(statuses) != 1 || !statuses[0].Applied {
		t.Fatalf("unexpected Status after Migrate: %+v (%v)", statuses, err)
	}

	if _, err := db.Exec(ctx, `INSERT INTO articles (id, title) VALUES ('a1', 'Hi')`); err != nil {
		t.Fatalf("insert into Go-migrated table failed: %v", err)
	}

	if err := safeRunner.Rollback(ctx); err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}
	if _, err := db.Exec(ctx, `SELECT * FROM articles`); err == nil {
		t.Fatalf("expected error querying rolled back table")
	}

	migDir := t.TempDir()
	dest, err := migrator.CreateGo(migDir, "create_invoices_table")
	if err != nil {
		t.Fatalf("CreateGo failed: %v", err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil || !strings.Contains(string(raw), `schema.Create(ctx, "invoices"`) {
		t.Fatalf("unexpected CreateGo output (%v):\n%s", err, string(raw))
	}
}
