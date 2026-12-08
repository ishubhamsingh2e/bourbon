package localfs

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLocalFSOperations(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "bourbon_storage_test_*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	store, err := New(tempDir, "https://cdn.example.com/uploads")
	if err != nil {
		t.Fatalf("New LocalFS failed: %v", err)
	}

	ctx := context.Background()
	content := []byte("hello storage world")

	// 1. Put file
	err = store.Put(ctx, "sub/dir/test.txt", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	// 2. Exists
	exists, err := store.Exists(ctx, "sub/dir/test.txt")
	if err != nil || !exists {
		t.Fatalf("expected file to exist, got: %v, err: %v", exists, err)
	}

	// 3. Size
	size, err := store.Size(ctx, "sub/dir/test.txt")
	if err != nil || size != int64(len(content)) {
		t.Fatalf("expected size %d, got %d, err: %v", len(content), size, err)
	}

	// 4. Get file
	rc, err := store.Get(ctx, "sub/dir/test.txt")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	defer rc.Close()

	readBytes, err := io.ReadAll(rc)
	if err != nil || string(readBytes) != "hello storage world" {
		t.Fatalf("content mismatch: %s", string(readBytes))
	}

	// 5. URL
	url, _ := store.URL(ctx, "sub/dir/test.txt")
	if url != "https://cdn.example.com/uploads/sub/dir/test.txt" {
		t.Errorf("URL mismatch: %s", url)
	}

	// 6. Delete
	err = store.Delete(ctx, "sub/dir/test.txt")
	if err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	existsAfter, _ := store.Exists(ctx, "sub/dir/test.txt")
	if existsAfter {
		t.Errorf("file should not exist after deletion")
	}

	// 7. Prevent directory traversal
	err = store.Put(ctx, "../../secret.txt", bytes.NewReader(content))
	if err == nil || !strings.Contains(err.Error(), "traversal") {
		t.Errorf("expected directory traversal error, got: %v", err)
	}
}

func TestLocalFSRejectsSymlinkEscape(t *testing.T) {
	rootDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := outsideDir + "/secret.txt"
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	if err := os.Symlink(outsideFile, rootDir+"/escape.txt"); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := os.Symlink(outsideDir, rootDir+"/escape_dir"); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	store, err := New(rootDir, "https://cdn.example.com/uploads")
	if err != nil {
		t.Fatalf("New LocalFS failed: %v", err)
	}

	ctx := context.Background()
	if rc, err := store.Get(ctx, "escape.txt"); err == nil {
		rc.Close()
		t.Fatal("expected symlink Get outside root to fail")
	}
	if err := store.Put(ctx, "escape.txt", bytes.NewReader([]byte("overwrite"))); err == nil {
		t.Fatal("expected symlink Put outside root to fail")
	}
	// Deleting a symlink inside root may unlink the symlink itself, but must never delete the outside target.
	_ = store.Delete(ctx, "escape.txt")
	if _, err := os.Stat(outsideFile); err != nil {
		t.Fatalf("outside target was affected by Delete: %v", err)
	}

	// Traversing through a symlinked directory to an outside file must fail for Get, Put, and Delete.
	if rc, err := store.Get(ctx, "escape_dir/secret.txt"); err == nil {
		rc.Close()
		t.Fatal("expected symlinked dir Get outside root to fail")
	}
	if err := store.Put(ctx, "escape_dir/secret.txt", bytes.NewReader([]byte("overwrite"))); err == nil {
		t.Fatal("expected symlinked dir Put outside root to fail")
	}
	if err := store.Delete(ctx, "escape_dir/secret.txt"); err == nil {
		t.Fatal("expected symlinked dir Delete outside root to fail")
	}
}

func TestLocalFSHandlerAndOptions(t *testing.T) {
	store, err := NewWithOptions(t.TempDir(), WithBaseURL("/uploads"))
	if err != nil {
		t.Fatalf("NewWithOptions failed: %v", err)
	}
	if err := store.Put(context.Background(), "docs/readme.txt", strings.NewReader("hello-handler")); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	h := store.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/readme.txt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "hello-handler" {
		t.Fatalf("Handler GET mismatch: code=%d body=%q", rec.Code, rec.Body.String())
	}

	// Traversal must return 404
	bad := httptest.NewRecorder()
	h.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/../../etc/passwd", nil))
	if bad.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on traversal, got %d", bad.Code)
	}
}
