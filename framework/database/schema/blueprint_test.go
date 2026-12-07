package schema

import (
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
)

func TestBlueprintSQLAcrossDialects(t *testing.T) {
	fn := func(tbl *Blueprint) {
		tbl.ID()
		tbl.String("title", 120).NotNull()
		tbl.Bool("published").Default(false)
		tbl.JSON("meta").Nullable()
		tbl.ForeignID("user_id").References("users", "id").OnDelete("CASCADE")
		tbl.Timestamps()
		tbl.Index("user_id")
	}

	pgStmts := CreateSQL(&dialect.PostgresDialect{}, "posts", fn)
	if len(pgStmts) != 2 || !strings.Contains(pgStmts[0], "UUID PRIMARY KEY") || !strings.Contains(pgStmts[0], "JSONB") {
		t.Fatalf("unexpected postgres DDL: %v", pgStmts)
	}

	myStmts := CreateSQL(&dialect.MySQLDialect{}, "posts", fn)
	if !strings.Contains(myStmts[0], "`posts`") || !strings.Contains(myStmts[0], "TINYINT(1)") {
		t.Fatalf("unexpected mysql DDL: %v", myStmts)
	}

	altStmts := AlterSQL(&dialect.SQLiteDialect{}, "posts", func(tbl *Blueprint) {
		tbl.Text("summary").Nullable()
		tbl.DropColumn("legacy")
	})
	if len(altStmts) != 2 || !strings.Contains(altStmts[0], "ADD COLUMN") || !strings.Contains(altStmts[1], "DROP COLUMN") {
		t.Fatalf("unexpected alter DDL: %v", altStmts)
	}
}
