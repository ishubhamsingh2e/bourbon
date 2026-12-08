package jwt_test

import (
	"context"
	"testing"
	"time"

	jwtadapter "github.com/ishubhamsingh2e/bourbon/adapters/jwt"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

func TestJWTProviderOperations(t *testing.T) {
	ctx := context.Background()
	provider := jwtadapter.NewTokenProvider([]byte("jwt_super_secret_key_1234567890"))

	principal := auth.Principal{
		ID:          "usr_99",
		Roles:       []string{"admin", "moderator"},
		Permissions: []auth.Permission{"users.create", "users.delete"},
		Metadata:    map[string]any{"email": "admin@example.com"},
	}

	token, err := provider.IssueAccessToken(ctx, principal, time.Hour)
	if err != nil {
		t.Fatalf("IssueAccessToken failed: %v", err)
	}

	validated, err := provider.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: token})
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}

	if validated.ID != "usr_99" {
		t.Errorf("ID mismatch: %s", validated.ID)
	}
	if !validated.HasRole("admin") {
		t.Errorf("missing admin role")
	}
	if validated.Metadata["email"] != "admin@example.com" {
		t.Errorf("metadata email mismatch: %v", validated.Metadata)
	}

	// Tampered token test
	if _, err = provider.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: token + "evil"}); err == nil {
		t.Errorf("expected error on tampered token")
	}
}
