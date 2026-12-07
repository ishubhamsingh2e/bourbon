package migrator_test

import (
	"path/filepath"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func TestCreateMigrationFile(t *testing.T) {
	tempDir := t.TempDir()
	path, err := migrator.Create(tempDir, "add-orders-table", "", "")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if filepath.Base(path) == "" {
		t.Fatalf("invalid path returned: %s", path)
	}

	pathEmpty, err := migrator.Create(tempDir, "", "", "")
	if err != nil {
		t.Fatalf("Create with empty name failed: %v", err)
	}
	if !filepath.IsAbs(pathEmpty) && filepath.Base(pathEmpty) == "" {
		t.Fatalf("invalid path returned for empty name: %s", pathEmpty)
	}
}
