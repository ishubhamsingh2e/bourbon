package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/storage"
)

type memDisk struct {
	mu    sync.RWMutex
	files map[string][]byte
}

func newMemDisk() *memDisk { return &memDisk{files: make(map[string][]byte)} }

func (m *memDisk) Put(_ context.Context, p string, r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.files[p] = b
	m.mu.Unlock()
	return nil
}

func (m *memDisk) Get(_ context.Context, p string) (io.ReadCloser, error) {
	m.mu.RLock()
	b, ok := m.files[p]
	m.mu.RUnlock()
	if !ok {
		return nil, errors.New("not found")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memDisk) Delete(_ context.Context, p string) error {
	m.mu.Lock()
	delete(m.files, p)
	m.mu.Unlock()
	return nil
}

func (m *memDisk) Exists(_ context.Context, p string) (bool, error) {
	m.mu.RLock()
	_, ok := m.files[p]
	m.mu.RUnlock()
	return ok, nil
}

func (m *memDisk) Size(_ context.Context, p string) (int64, error) {
	m.mu.RLock()
	b, ok := m.files[p]
	m.mu.RUnlock()
	if !ok {
		return 0, errors.New("not found")
	}
	return int64(len(b)), nil
}

func (m *memDisk) URL(_ context.Context, p string, _ ...time.Duration) (string, error) {
	return "mem://" + p, nil
}

func TestStorageHelpersAndDisks(t *testing.T) {
	ctx := context.Background()
	pub := newMemDisk()
	priv := newMemDisk()
	disks := storage.NewDisks("public", map[string]storage.Storage{
		"public":  pub,
		"private": priv,
	})

	if err := storage.PutString(ctx, disks.Default(), "hello.txt", "world"); err != nil {
		t.Fatalf("PutString failed: %v", err)
	}
	if err := storage.Copy(ctx, pub, "hello.txt", "copy.txt"); err != nil {
		t.Fatalf("Copy failed: %v", err)
	}
	if err := storage.Move(ctx, pub, "copy.txt", "moved.txt"); err != nil {
		t.Fatalf("Move failed: %v", err)
	}
	got, err := storage.GetString(ctx, pub, "moved.txt")
	if err != nil || got != "world" {
		t.Fatalf("GetString mismatch: got=%q err=%v", got, err)
	}
	if ok, _ := pub.Exists(ctx, "copy.txt"); ok {
		t.Fatalf("expected copy.txt to be deleted after Move")
	}
	if d, err := disks.Disk("private"); err != nil || d != priv {
		t.Fatalf("expected private disk, got err=%v", err)
	}
}
