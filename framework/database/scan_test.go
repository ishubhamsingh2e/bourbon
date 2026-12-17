package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

var stubDriverSeq atomic.Int64

type stubResult struct {
	cols []string
	rows [][]driver.Value
}

type stubDriver struct {
	next stubResult
}

func (d *stubDriver) Open(string) (driver.Conn, error) {
	return &stubConn{d: d}, nil
}

type stubConn struct{ d *stubDriver }

func (c *stubConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not implemented") }
func (c *stubConn) Close() error                        { return nil }
func (c *stubConn) Begin() (driver.Tx, error)           { return nil, errors.New("not implemented") }
func (c *stubConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return &stubRows{cols: c.d.next.cols, rows: c.d.next.rows}, nil
}

type stubRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *stubRows) Columns() []string { return r.cols }
func (r *stubRows) Close() error      { return nil }
func (r *stubRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func openStubDB(t *testing.T, res stubResult) *sql.DB {
	t.Helper()
	drv := &stubDriver{next: res}
	name := fmt.Sprintf("stub_%d", stubDriverSeq.Add(1))
	sql.Register(name, drv)
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type scanEmbedded struct {
	CreatedAt time.Time `db:"created_at"`
}

type scanUser struct {
	scanEmbedded
	ID        int64  `db:"id"`
	FirstName string // snake_case: first_name
	Ignored   string `db:"-"`
}

func TestScanAllStructAndEmbedded(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	db := openStubDB(t, stubResult{
		cols: []string{"id", "first_name", "created_at", "extra_unmapped"},
		rows: [][]driver.Value{
			{int64(1), "Alice", now, "skip"},
			{int64(2), "Bob", now, "skip"},
		},
	})

	rows, err := db.QueryContext(context.Background(), "SELECT 1")
	if err != nil {
		t.Fatalf("QueryContext failed: %v", err)
	}

	var users []scanUser
	if err := ScanAll(&users, rows); err != nil {
		t.Fatalf("ScanAll failed: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("expected 2 users, got %d", len(users))
	}
	if users[0].ID != 1 || users[0].FirstName != "Alice" || !users[0].CreatedAt.Equal(now) {
		t.Fatalf("unexpected user[0]: %+v", users[0])
	}
	if users[1].ID != 2 || users[1].FirstName != "Bob" {
		t.Fatalf("unexpected user[1]: %+v", users[1])
	}
}

func TestScanOneScalarMapAndNotFound(t *testing.T) {
	db := openStubDB(t, stubResult{
		cols: []string{"total"},
		rows: [][]driver.Value{{int64(42)}},
	})
	rows, err := db.QueryContext(context.Background(), "SELECT 42")
	if err != nil {
		t.Fatalf("QueryContext failed: %v", err)
	}
	var count int64
	if err := ScanOne(&count, rows); err != nil {
		t.Fatalf("ScanOne scalar failed: %v", err)
	}
	if count != 42 {
		t.Fatalf("expected 42, got %d", count)
	}

	dbMap := openStubDB(t, stubResult{
		cols: []string{"name", "active"},
		rows: [][]driver.Value{{"bourbon", true}},
	})
	rowsMap, err := dbMap.QueryContext(context.Background(), "SELECT 'bourbon', true")
	if err != nil {
		t.Fatalf("QueryContext failed: %v", err)
	}
	var m map[string]any
	if err := ScanOne(&m, rowsMap); err != nil {
		t.Fatalf("ScanOne map failed: %v", err)
	}
	if m["name"] != "bourbon" || m["active"] != true {
		t.Fatalf("unexpected map: %+v", m)
	}

	dbEmpty := openStubDB(t, stubResult{cols: []string{"id"}})
	rowsEmpty, err := dbEmpty.QueryContext(context.Background(), "SELECT 1 WHERE 0")
	if err != nil {
		t.Fatalf("QueryContext failed: %v", err)
	}
	var missing scanUser
	if err := ScanOne(&missing, rowsEmpty); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}
