package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"path"
	"strings"
)

// PutBytes writes raw bytes to key on s.
func PutBytes(ctx context.Context, s Storage, key string, data []byte) error {
	if s == nil {
		return errors.New("storage: backend cannot be nil")
	}
	return s.Put(ctx, key, bytes.NewReader(data))
}

// PutString writes string content to key on s.
func PutString(ctx context.Context, s Storage, key, content string) error {
	if s == nil {
		return errors.New("storage: backend cannot be nil")
	}
	return s.Put(ctx, key, strings.NewReader(content))
}

// GetBytes reads the full object at key from s.
func GetBytes(ctx context.Context, s Storage, key string) ([]byte, error) {
	if s == nil {
		return nil, errors.New("storage: backend cannot be nil")
	}
	rc, err := s.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}

// GetString reads the full object at key from s as a string.
func GetString(ctx context.Context, s Storage, key string) (string, error) {
	b, err := GetBytes(ctx, s, key)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Copy duplicates srcKey to dstKey on s.
func Copy(ctx context.Context, s Storage, srcKey, dstKey string) error {
	if s == nil {
		return errors.New("storage: backend cannot be nil")
	}
	rc, err := s.Get(ctx, srcKey)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	return s.Put(ctx, dstKey, rc)
}

// Move copies srcKey to dstKey and removes srcKey on s.
func Move(ctx context.Context, s Storage, srcKey, dstKey string) error {
	if err := Copy(ctx, s, srcKey, dstKey); err != nil {
		return err
	}
	return s.Delete(ctx, srcKey)
}

// SaveUpload streams an uploaded multipart file into s under an optional prefix directory,
// generating a collision-free random key that preserves the original file extension.
func SaveUpload(ctx context.Context, s Storage, fh *multipart.FileHeader, prefix ...string) (string, error) {
	if s == nil {
		return "", errors.New("storage: backend cannot be nil")
	}
	if fh == nil {
		return "", errors.New("storage: file header cannot be nil")
	}
	f, err := fh.Open()
	if err != nil {
		return "", fmt.Errorf("storage: open upload: %w", err)
	}
	defer func() { _ = f.Close() }()

	rnd := make([]byte, 16)
	_, _ = rand.Read(rnd)
	name := hex.EncodeToString(rnd) + path.Ext(fh.Filename)
	key := name
	if len(prefix) > 0 && strings.Trim(prefix[0], "/") != "" {
		key = strings.Trim(prefix[0], "/") + "/" + name
	}

	if err := s.Put(ctx, key, f); err != nil {
		return "", err
	}
	return key, nil
}

// Disks is an explicit code-configured registry of named storage disks (e.g. "public", "private", "archive").
type Disks struct {
	defaultDisk string
	disks       map[string]Storage
}

// NewDisks constructs a Disks registry with a designated default disk name.
func NewDisks(defaultDisk string, disks map[string]Storage) *Disks {
	copied := make(map[string]Storage, len(disks))
	for k, v := range disks {
		if v != nil {
			copied[k] = v
		}
	}
	return &Disks{
		defaultDisk: defaultDisk,
		disks:       copied,
	}
}

// Disk returns the named storage.Storage backend or an error if not configured.
func (d *Disks) Disk(name string) (Storage, error) {
	if d == nil {
		return nil, errors.New("storage: disks registry is nil")
	}
	if name == "" {
		name = d.defaultDisk
	}
	s, ok := d.disks[name]
	if !ok {
		return nil, fmt.Errorf("storage: disk %q is not configured", name)
	}
	return s, nil
}

// Default returns the default configured storage.Storage backend, or nil if missing.
func (d *Disks) Default() Storage {
	s, _ := d.Disk("")
	return s
}
