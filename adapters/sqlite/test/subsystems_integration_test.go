package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
	"github.com/ishubhamsingh2e/bourbon/framework/jobs"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/jobs/sqlqueue"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
)

func setupSQLQueue(t *testing.T, reg *jobs.Registry) *sqlqueue.Queue {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{DSN: "file::memory:?cache=shared"})
	if err != nil {
		t.Fatalf("failed opening sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	q := sqlqueue.New(db, &dialect.SQLiteDialect{}, reg)
	if err := q.EnsureSchema(context.Background()); err != nil {
		t.Fatalf("EnsureSchema failed: %v", err)
	}
	return q
}

func TestSQLQueueContractCompliance(t *testing.T) {
	reg := jobs.NewRegistry()
	reg.Register("contract_job", func(ctx context.Context, payload []byte) error {
		return nil
	})
	q := setupSQLQueue(t, reg)
	contracts.VerifyJobQueueContract(t, q)
}

func TestSQLQueueWorkerPersistenceRetryAndDLQ(t *testing.T) {
	reg := jobs.NewRegistry()
	var attempts atomic.Int32
	reg.Register("flaky_email", func(ctx context.Context, payload []byte) error {
		if attempts.Add(1) < 2 {
			return errors.New("temporary smtp outage")
		}
		return nil
	})
	reg.Register("broken_payload", func(ctx context.Context, payload []byte) error {
		return jobs.Permanent(errors.New("invalid json"))
	})

	q := setupSQLQueue(t, reg)
	ctx := context.Background()

	if err := q.Enqueue(ctx, jobs.NewJob("flaky_email", []byte("a@b.com"), nil), jobs.WithRetries(3, 15*time.Millisecond)); err != nil {
		t.Fatalf("Enqueue flaky failed: %v", err)
	}
	if err := q.Enqueue(ctx, jobs.NewJob("broken_payload", []byte("bad"), nil), jobs.WithRetries(5, 15*time.Millisecond)); err != nil {
		t.Fatalf("Enqueue broken failed: %v", err)
	}

	w := jobs.NewWorkerWithOptions(q, 2, []string{"default"}, jobs.WithPollInterval(10*time.Millisecond))
	wCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- w.Start(wCtx) }()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		deadCount, _ := q.DeadSize(ctx)
		if attempts.Load() >= 2 && deadCount == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("worker.Start failed: %v", err)
	}

	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts for flaky_email, got %d", attempts.Load())
	}
	deadList, err := q.ListDead(ctx, 10)
	if err != nil || len(deadList) != 1 || deadList[0].Name != "broken_payload" {
		t.Fatalf("unexpected deadList: %+v err=%v", deadList, err)
	}
}

func TestWithDBMiddleware(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{DSN: "file::memory:?cache=shared"})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	app := router.NewApp()
	app.Use(router.WithDB(db))
	app.Router().Handle("/check", func(c *core.Context) error {
		if database.DBFromContext(c.Context()) != db {
			return core.InternalError("missing db in context")
		}
		return c.NoContent(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/check", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
}

type sqlItem struct {
	ID    string `db:"id,primary"`
	Title string `db:"title"`
}

func (sqlItem) TableName() string { return "items" }

type customItemRepo struct {
	*repository.SQLStore[sqlItem, string]
}

func (r *customItemRepo) Create(ctx context.Context, item *sqlItem) error {
	item.Title = "prefixed:" + item.Title
	return r.SQLStore.Create(ctx, item)
}

func TestSQLStoreCRUDTxOverrideAndRawEscapeHatch(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{DSN: "file::memory:?cache=shared"})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id TEXT PRIMARY KEY, title TEXT NOT NULL)`); err != nil {
		t.Fatalf("create table failed: %v", err)
	}

	store, err := repository.NewSQLStore[sqlItem, string](db, &dialect.SQLiteDialect{})
	if err != nil {
		t.Fatalf("NewSQLStore failed: %v", err)
	}
	repo := &customItemRepo{SQLStore: store}

	err = database.InTx(ctx, db, func(txCtx context.Context) error {
		return repo.Create(txCtx, &sqlItem{ID: "i1", Title: "alpha"})
	})
	if err != nil {
		t.Fatalf("Create inside InTx failed: %v", err)
	}

	got, err := repo.FindByID(ctx, "i1")
	if err != nil || got.Title != "prefixed:alpha" {
		t.Fatalf("FindByID got (%+v, %v)", got, err)
	}

	got.Title = "updated"
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	page, err := repo.Page(ctx, "title", database.PageRequest{Page: 1, PageSize: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "updated" {
		t.Fatalf("Page got (%+v, %v)", page, err)
	}

	var count int
	if err := repo.DB().QueryRow(ctx, "SELECT COUNT(*) FROM items").Scan(&count); err != nil || count != 1 {
		t.Fatalf("raw DB query got (%d, %v)", count, err)
	}

	if err := repo.Delete(ctx, "i1"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := repo.FindByID(ctx, "i1"); !errors.Is(err, database.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

type ormAuthor struct {
	ID   string `db:"id,primary"`
	Name string `db:"name"`
}

func (ormAuthor) TableName() string { return "authors" }

type ormComment struct {
	ID     string `db:"id,primary"`
	PostID string `db:"post_id"`
	Body   string `db:"body"`
}

func (ormComment) TableName() string { return "comments" }

type ormTag struct {
	ID   string `db:"id,primary"`
	Name string `db:"name"`
}

func (ormTag) TableName() string { return "tags" }

type ormPost struct {
	ID        string       `db:"id,primary"`
	AuthorID  string       `db:"author_id"`
	Title     string       `db:"title"`
	Published bool         `db:"published"`
	Votes     int          `db:"votes"`
	Author    *ormAuthor   `db:"-" model:"belongs_to,fk=author_id,ref=id"`
	Comments  []ormComment `db:"-" model:"has_many,fk=post_id,ref=id"`
	Tags      []ormTag     `db:"-" model:"many_to_many,pivot=post_tags,fk=post_id,rk=tag_id,ref=id"`
}

func (ormPost) TableName() string { return "posts" }

type countingDB struct {
	database.DB
	queries atomic.Int64
}

func (c *countingDB) DriverName() string { return "sqlite" }
func (c *countingDB) Query(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.queries.Add(1)
	return c.DB.Query(ctx, q, args...)
}

func TestORMQueryBuilderBatchRelationsAndPatch(t *testing.T) {
	rawDB, err := sqlite.Open(sqlite.Config{DSN: "file::memory:?cache=shared"})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	defer func() { _ = rawDB.Close() }()

	db := &countingDB{DB: rawDB}
	ctx := database.WithDB(context.Background(), db)

	_ = schema.Create(ctx, "authors", func(tbl *schema.Blueprint) {
		tbl.ID()
		tbl.String("name").NotNull()
	})
	_ = schema.Create(ctx, "posts", func(tbl *schema.Blueprint) {
		tbl.ID()
		tbl.ForeignID("author_id").NotNull()
		tbl.String("title").NotNull()
		tbl.Bool("published").Default(false)
		tbl.Int("votes").Default(0)
	})
	_ = schema.Create(ctx, "comments", func(tbl *schema.Blueprint) {
		tbl.ID()
		tbl.ForeignID("post_id").NotNull()
		tbl.Text("body").NotNull()
	})
	_ = schema.Create(ctx, "tags", func(tbl *schema.Blueprint) {
		tbl.ID()
		tbl.String("name").NotNull()
	})
	_ = schema.Create(ctx, "post_tags", func(tbl *schema.Blueprint) {
		tbl.ForeignID("post_id").NotNull()
		tbl.ForeignID("tag_id").NotNull()
	})

	_ = repository.Create(ctx, &ormAuthor{ID: "u1", Name: "Alice"})
	_ = repository.Create(ctx, &ormAuthor{ID: "u2", Name: "Bob"})

	for _, p := range []ormPost{
		{ID: "p1", AuthorID: "u1", Title: "Go Generics", Published: true, Votes: 15},
		{ID: "p2", AuthorID: "u1", Title: "SQLite WAL", Published: true, Votes: 25},
		{ID: "p3", AuthorID: "u2", Title: "Draft Notes", Published: false, Votes: 5},
	} {
		post := p
		if err := repository.Create(ctx, &post); err != nil {
			t.Fatalf("Create post failed: %v", err)
		}
	}
	_ = repository.Create(ctx, &ormComment{ID: "c1", PostID: "p1", Body: "Great post"})
	_ = repository.Create(ctx, &ormComment{ID: "c2", PostID: "p1", Body: "+1"})
	_ = repository.Create(ctx, &ormComment{ID: "c3", PostID: "p2", Body: "Helpful"})
	_ = repository.Create(ctx, &ormTag{ID: "t1", Name: "go"})
	_ = repository.Create(ctx, &ormTag{ID: "t2", Name: "orm"})
	_, _ = db.Exec(ctx, `INSERT INTO post_tags (post_id, tag_id) VALUES ('p1', 't1'), ('p1', 't2'), ('p2', 't1')`)

	if err := repository.Patch[ormPost](ctx, "p1", map[string]any{"title": "Go Generics v2"}); err != nil {
		t.Fatalf("Patch failed: %v", err)
	}

	db.queries.Store(0)
	posts, err := repository.Query[ormPost]().
		WhereEq("published", true).
		WhereGte("votes", 10).
		OrderBy("votes", "DESC").
		With("Author", "Comments", "Tags").
		Get(ctx)
	if err != nil {
		t.Fatalf("Query.Get failed: %v", err)
	}

	if qCount := db.queries.Load(); qCount != 5 {
		t.Fatalf("expected 5 batched queries, ran %d", qCount)
	}
	if len(posts) != 2 || posts[0].ID != "p2" || posts[1].Title != "Go Generics v2" || posts[1].Votes != 15 {
		t.Fatalf("unexpected query results: %+v", posts)
	}
	if posts[1].Author == nil || posts[1].Author.Name != "Alice" || len(posts[1].Comments) != 2 || len(posts[1].Tags) != 2 {
		t.Fatalf("expected eager-loaded Author, 2 Comments, and 2 Tags on p1, got author=%+v comments=%d tags=%d", posts[1].Author, len(posts[1].Comments), len(posts[1].Tags))
	}

	p1, err := repository.Find[ormPost](ctx, "p1")
	if err != nil || p1.Title != "Go Generics v2" {
		t.Fatalf("Find failed: %+v (%v)", p1, err)
	}
	cnt, err := repository.Query[ormPost]().WhereEq("published", true).Count(ctx)
	if err != nil || cnt != 2 {
		t.Fatalf("Count got (%d, %v)", cnt, err)
	}

	if _, err := repository.Query[ormPost]().WhereEq("1=1; DROP TABLE posts", "x").Get(ctx); err == nil {
		t.Fatalf("expected column allowlist error on suspicious identifier")
	}
}
