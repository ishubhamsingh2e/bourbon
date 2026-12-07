# Security Policy

> **Experimental Notice (`v0.0.1`)**: Bourbon `0.0.*` releases are experimental. Review security controls carefully before deploying in production environments.

---

## Reporting a Vulnerability

If you discover a security vulnerability in Bourbon, please report it via private disclosure rather than opening a public issue.

- **Email**: `security@bourbon.dev`
- **Response Target**: Within 48 hours

---

## Security Mechanisms in Bourbon

1. **Timing-Safe Authentication**: Token signatures (`auth/token.go`, `adapters/jwt`), CSRF secrets (`middleware/csrf.go`), and password digests (`auth/password.go`) use constant-time comparisons (`crypto/subtle.ConstantTimeCompare`, `hmac.Equal`).
2. **Path Normalization in Local Storage**: `storage/localfs` cleans relative object keys with `filepath.Clean` and rejects `..` and rooted paths; `middleware/static` serves files through Go's `fs.FS` abstraction.
3. **Structured Problem Details**: `controller.ProblemDetail` provides RFC 7807 `application/problem+json` error payloads so handlers can return sanitized error responses.
4. **HTTP Timeouts**: `app.App` configures `ReadTimeout`, `WriteTimeout`, and `IdleTimeout` on `http.Server`, and `middleware.Timeout` wraps handler execution with context deadlines.
