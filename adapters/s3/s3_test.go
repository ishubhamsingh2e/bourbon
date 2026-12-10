package s3_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	s3adapter "github.com/ishubhamsingh2e/bourbon/adapters/s3"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
)

func newMockS3Server(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.RWMutex
	objects := make(map[string][]byte)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		switch r.Method {
		case http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			objects[key] = body
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			mu.RLock()
			data, ok := objects[key]
			mu.RUnlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			mu.RLock()
			data, ok := objects[key]
			mu.RUnlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			mu.Lock()
			delete(objects, key)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestS3StorageContract(t *testing.T) {
	srv := newMockS3Server(t)
	store, err := s3adapter.Open(context.Background(), s3adapter.Config{
		Bucket:          "bourbon-test",
		Region:          "us-east-1",
		Endpoint:        srv.URL,
		AccessKeyID:     "test-access",
		SecretAccessKey: "test-secret",
		UsePathStyle:    true,
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	contracts.VerifyStorageContract(t, store)

	presigned, err := store.URL(context.Background(), "contract_tests/file.txt", 5*time.Minute)
	if err != nil || !strings.Contains(presigned, "X-Amz-Signature=") {
		t.Fatalf("expected presigned URL, got %q err=%v", presigned, err)
	}
}
