// Package localfs provides a local disk filesystem implementation of storage.Storage.
package localfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/storage"
)

// Config configures local filesystem storage settings.
type Config struct {
	RootDir string
	BaseURL string
}

// Open satisfies the storage.Driver interface.
func (c Config) Open() (storage.Storage, error) {
	root := c.RootDir
	if root == "" {
		root = "storage/app"
	}
	return New(root, c.BaseURL)
}

// Storage implements storage.Storage on top of the local operating system filesystem.
type Storage struct {
	rootDir string
	baseURL string
}

// New constructs a LocalFS storage driver rooted at rootDir.
func New(rootDir string, baseURL ...string) (*Storage, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("localfs: invalid root directory: %w", err)
	}

	if err := os.MkdirAll(absRoot, 0755); err != nil {
		return nil, fmt.Errorf("localfs: failed creating root directory: %w", err)
	}

	base := "/storage"
	if len(baseURL) > 0 && baseURL[0] != "" {
		base = baseURL[0]
	}

	return &Storage{
		rootDir: absRoot,
		baseURL: strings.TrimRight(base, "/"),
	}, nil
}

// Option configures LocalFS Storage.
type Option func(*Storage)

// WithBaseURL sets the public URL prefix returned by Storage.URL.
func WithBaseURL(baseURL string) Option {
	return func(s *Storage) {
		if baseURL != "" {
			s.baseURL = strings.TrimRight(baseURL, "/")
		}
	}
}

// NewWithOptions constructs a LocalFS storage driver rooted at rootDir with functional options.
func NewWithOptions(rootDir string, opts ...Option) (*Storage, error) {
	s, err := New(rootDir)
	if err != nil {
		return nil, err
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s, nil
}

// Handler returns an http.Handler that safely serves files from rootDir via os.Root,
// blocking path traversal and symlink escapes.
func (s *Storage) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		relPath := strings.TrimPrefix(r.URL.Path, "/")
		if relPath == "" {
			http.NotFound(w, r)
			return
		}
		root, rel, err := s.openRootRel(relPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()

		file, err := root.Open(rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()

		info, err := file.Stat()
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}

		if ct := mime.TypeByExtension(path.Ext(rel)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		http.ServeContent(w, r, info.Name(), info.ModTime(), file)
	})
}

func (s *Storage) resolveRelative(relPath string) (string, error) {
	cleaned := filepath.Clean(relPath)
	if cleaned == "." || strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", errors.New("localfs: path traversal attempted")
	}
	return cleaned, nil
}

func (s *Storage) openRootRel(path string) (*os.Root, string, error) {
	rel, err := s.resolveRelative(path)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(s.rootDir)
	if err != nil {
		return nil, "", fmt.Errorf("localfs: failed opening root: %w", err)
	}
	return root, rel, nil
}

// Put writes stream content to the specified relative path, blocking symlink escapes via os.Root.
func (s *Storage) Put(ctx context.Context, path string, content io.Reader) error {
	root, rel, err := s.openRootRel(path)
	if err != nil {
		return err
	}
	defer root.Close()

	if dir := filepath.Dir(rel); dir != "." {
		if err := root.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("localfs: failed creating directories for '%s': %w", path, err)
		}
	}

	file, err := root.Create(rel)
	if err != nil {
		return fmt.Errorf("localfs: failed creating file '%s': %w", path, err)
	}
	defer file.Close()

	if _, err := io.Copy(file, content); err != nil {
		return fmt.Errorf("localfs: failed writing content to '%s': %w", path, err)
	}

	return nil
}

// Get opens the file for reading, blocking symlink escapes via os.Root.
func (s *Storage) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	root, rel, err := s.openRootRel(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	file, err := root.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("localfs: file '%s' not found: %w", path, err)
	}

	return file, nil
}

// Delete removes the file at relative path, blocking symlink escapes via os.Root.
func (s *Storage) Delete(ctx context.Context, path string) error {
	root, rel, err := s.openRootRel(path)
	if err != nil {
		return err
	}
	defer root.Close()

	err = root.Remove(rel)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("localfs: failed deleting file '%s': %w", path, err)
	}

	return nil
}

// Exists checks if the file exists within the root directory.
func (s *Storage) Exists(ctx context.Context, path string) (bool, error) {
	root, rel, err := s.openRootRel(path)
	if err != nil {
		return false, err
	}
	defer root.Close()

	stat, err := root.Stat(rel)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}

	return !stat.IsDir(), nil
}

// Size returns the file size in bytes within the root directory.
func (s *Storage) Size(ctx context.Context, path string) (int64, error) {
	root, rel, err := s.openRootRel(path)
	if err != nil {
		return 0, err
	}
	defer root.Close()

	stat, err := root.Stat(rel)
	if err != nil {
		return 0, fmt.Errorf("localfs: failed reading file stats '%s': %w", path, err)
	}

	return stat.Size(), nil
}

// URL returns the public URL for the relative path.
func (s *Storage) URL(ctx context.Context, path string, ttl ...time.Duration) (string, error) {
	cleaned := strings.TrimLeft(filepath.ToSlash(filepath.Clean(path)), "/")
	return fmt.Sprintf("%s/%s", s.baseURL, cleaned), nil
}
