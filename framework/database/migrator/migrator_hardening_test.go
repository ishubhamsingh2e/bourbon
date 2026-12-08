package migrator

import (
	"context"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
)

func TestSplitSQLStatementsQuoteAndDollarAware(t *testing.T) {
	sqlText := `
-- comment with ; semicolon
CREATE TABLE items (id INT, note TEXT DEFAULT 'a;b''c');
/* block ; comment */
CREATE FUNCTION fn_test() RETURNS void AS $$
BEGIN
  INSERT INTO items VALUES (1, 'x;y');
END;
$$ LANGUAGE plpgsql;
INSERT INTO items VALUES (2, 'ok');
`
	stmts := splitSQLStatements(sqlText)
	if len(stmts) != 3 {
		t.Fatalf("expected 3 statements, got %d: %#v", len(stmts), stmts)
	}
	if !strings.HasSuffix(stmts[1], "$$ LANGUAGE plpgsql") {
		t.Fatalf("expected PL/pgSQL dollar-quoted function to remain intact, got: %s", stmts[1])
	}
}

func TestAcquireAdvisoryLockLocalFallback(t *testing.T) {
	unlock, err := AcquireAdvisoryLock(context.Background(), nil, &dialect.SQLiteDialect{}, "test_lock")
	if err != nil {
		t.Fatalf("AcquireAdvisoryLock failed: %v", err)
	}
	if err := unlock(); err != nil {
		t.Fatalf("unlock failed: %v", err)
	}
}
