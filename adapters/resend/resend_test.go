package resend_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	resendadapter "github.com/ishubhamsingh2e/bourbon/adapters/resend"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
)

func TestResendMailerContract(t *testing.T) {
	var authHeader string
	var gotPayload map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/emails" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		authHeader = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"email_123"}`))
	}))
	defer srv.Close()

	mailer, err := resendadapter.New(resendadapter.Config{
		APIKey:     "re_test_key",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	contracts.VerifyMailerContract(t, mailer)

	if authHeader != "Bearer re_test_key" {
		t.Fatalf("unexpected auth header: %q", authHeader)
	}
	if gotPayload["subject"] != "Contract Test Subject" {
		t.Fatalf("unexpected subject: %v", gotPayload["subject"])
	}
}
