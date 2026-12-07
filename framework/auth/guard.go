package auth

import "context"

// SecurityGuard intercepts authentication attempts before and after provider verification.
type SecurityGuard interface {
	Name() string
	BeforeAuth(ctx context.Context, cred Credential) error
	AfterAuth(ctx context.Context, cred Credential, p *Principal, authErr error) error
}
