# Bourbon Framework

[![Go Report Card](https://goreportcard.com/badge/github.com/ishubhamsingh2e/bourbon)](https://goreportcard.com/report/github.com/ishubhamsingh2e/bourbon)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

> **Experimental (`v0.0.1`)**: Bourbon is in early experimental development. All `0.0.*` releases are experimental and subject to breaking API changes.

**A batteries-included web framework and developer CLI for Go.**

Bourbon combines an explicit `main.go` bootstrap, a Radix Trie HTTP router, middleware, dependency injection, database ports with embedded SQL migrations, authentication/RBAC, server-rendered templates, in-process events/jobs/SSE, and project scaffolding CLI tools.

---

## Documentation Portal

Technical guides are available in [website/docs/](website/docs/index.md):

- **[Getting Started](website/docs/getting-started.md)**: Installing the CLI, scaffolding a project, and booting an app.
- **[Architecture & Design Philosophy](website/docs/architecture.md)**: Repository layout, port-and-adapter contracts, and provider lifecycle.
- **[Configuration & Dependency Injection](website/docs/config-and-di.md)**: Environment/file configuration loading and the DI container.
- **[Routing & Middleware](website/docs/routing-and-middleware.md)**: Radix Trie routing, versioning, REST resources, and middleware.
- **[Validation & Error Handling](website/docs/validation.md)**: Schema validation rules and RFC 7807 Problem Details.
- **[Database, Models & Migrations](website/docs/database-and-orm.md)**: Pluggable `database.DB` port, transactions, and SQL migrations.
- **[Authentication & RBAC](website/docs/authentication-and-rbac.md)**: Session/token guards, wildcard RBAC permissions, and password hashing.
- **[Templating](website/docs/templating.md)**: Server-rendered `html/template` engine and helper functions.
- **[Events, Background Jobs & Real-Time](website/docs/events-and-jobs.md)**: In-process event bus, job queue/worker, cron scheduler, and SSE.
- **[Storage & Mailers](website/docs/storage-and-mail.md)**: Local filesystem storage and SMTP/devmail mailers.
- **[Observability & OpenAPI](website/docs/observability-and-openapi.md)**: Health probes (`/healthz`, `/readyz`), Prometheus `/metrics`, and OpenAPI 3.0 builder.
- **[Testing & Contract Verification](website/docs/testing.md)**: Fluent HTTP test client (`testutil`), `:memory:` SQLite testing, and adapter contract suites.
- **[CLI Reference](website/docs/cli-reference.md)**: `bourbon new`, `bourbon dev`, `bourbon make`, `bourbon migrate`, and diagnostics.

---

## Core Capabilities

- **Explicit Builder Pattern**: Clear `main.go` bootstrap via `app.New(...)` and `core.Provider` lifecycles (`Register`, `Boot`, `Shutdown`).
- **Radix Trie Routing**: `router.Engine` supporting `{id}` params, Django-style `r.Handle(pattern, handler)` + `router.Methods(...)` dispatch, `r.Prefix` grouping/versioning, and native `*core.Context` or `http.Handler` handlers.
- **Request Context**: `*core.Context` (`core/`) with JSON/query/form binding, JSON/string/blob/stream/template responses, and request-scoped helpers.
- **Data Layer & SQL Migrations**: `database.DB` port, `database.WithTx` unit-of-work transactions, `scany/v2` generic query helpers, and SQL migrations powered by `pressly/goose/v3`.
- **Isolated Hexagonal Auth & RBAC**: `AuthManager` & `RBACAuthorizer` contracts in `framework/auth` with `auth/transport/{http,bourbon}` middlewares, and concrete providers/stores/guards in `adapters/stdlib/auth/*` (or `adapters/jwt`).
- **View & Templating**: `view.Renderer` contract in `framework/view` with `adapters/stdlib/template` (`html/template` engine).
- **Async & Real-Time**: In-process event bus, job queue and worker pool, cron/interval scheduler, and Server-Sent Events (SSE).
- **Observability & OpenAPI**: Kubernetes-style `/healthz` and `/readyz` probes, Prometheus text exposition (`/metrics`), and code-first OpenAPI 3.0 JSON + Swagger UI handlers.
- **Developer CLI**: Live-reload dev server (`bourbon dev`), project scaffolding (`bourbon new`), code generators (`bourbon make`), and SQL migration runner (`bourbon migrate`).

---

## Quick Start

### 1. Install the CLI

Requires Go `1.25.7` or newer.

```bash
# Install the Bourbon CLI binary (v0.0.1)
go install github.com/ishubhamsingh2e/bourbon/cli@v0.0.1

# Verify installation
bourbon --version
bourbon doctor
```

### 2. Scaffold a New Project

Choose a `--profile` (`fullstack`, `api`, `web`, `worker`) and `--structure` (`feature` or `layered`):

```bash
bourbon new my-api --profile=api --structure=feature --db=sqlite
cd my-api
```

### 3. Start the Development Server

```bash
bourbon dev
```

`bourbon dev` watches `.go`, `.html`, `.yaml`, `.yml`, and `.env` files, recompiles your binary on changes, and restarts the server (listening on `0.0.0.0:8080` by default).

---

## Code Example

```go
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/config"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

type Settings struct {
	AppName string `env:"APP_NAME,default=bourbon-app"`
	Host    string `env:"HOST,default=0.0.0.0"`
	Port    int    `env:"PORT,default=8080"`
}

func (s Settings) Addr() string {
	return fmt.Sprintf("%s:%d", s.Host, s.Port)
}

func main() {
	var cfg Settings
	_ = config.LoadEnv(&cfg, ".env")

	application := router.NewApp(
		core.WithAddr(cfg.Addr()),
	)

	r := application.Router()
	r.Use(router.Recovery())
	r.Use(router.Logger())
	r.Use(router.RequestID())
	r.Use(router.CORS())
	r.Use(router.Timeout(15 * time.Second))

	r.Handle("/healthz", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "healthy"})
	})

	r.Prefix("/api/v1", func(v1 router.Router[core.HandlerFunc]) {
		v1.Handle("/hello", router.Methods(router.MethodHandlers{
			Get: func(c *core.Context) error {
				return c.JSON(http.StatusOK, map[string]string{
					"message": "Welcome to Bourbon!",
				})
			},
		}))
	})

	log.Printf("Starting %s on %s", cfg.AppName, cfg.Addr())
	if err := application.Run(context.Background()); err != nil {
		log.Fatalf("Server terminated: %v", err)
	}
}
```

---

## Benchmarks

Run the benchmarks locally:

```bash
cd framework
GOWORK=off go test -benchmem -bench=. ./benchmarks
```

---

## Adapters

Official adapters included in `adapters/` as independent Go modules:

- **Stdlib Implementations**: [adapters/stdlib](adapters/stdlib) (zero-dependency `cache/memcache`, `session/memstore`, `storage/localfs`, `events/inprocess`, `jobs/{inprocess,sqlqueue}`, `mail/{devmail,smtp}`, `realtime/inprocess`, `schedule/cron`, `template`, and `auth/{mem,defaults,guards,providers}`)
- **Databases**: [adapters/sqlite](adapters/sqlite) (`modernc.org/sqlite`), [adapters/postgres](adapters/postgres) (`pgx/v5`), [adapters/mysql](adapters/mysql) (`go-sql-driver/mysql`)
- **HTTP Engine**: [adapters/fasthttp](adapters/fasthttp) (`valyala/fasthttp` high-throughput `core.HTTPDriver` adapter; inbuilt `net/http` is the zero-dep default)
- **Tokens**: [adapters/jwt](adapters/jwt) (JWT `auth.AuthProvider` & `auth.AccessTokenIssuer` adapter)

---

## Examples

- **[examples/todo](examples/todo)**: Minimal SSR CRUD application (SQLite + `schema.Blueprint` Go migrations + `cmd/seed` + `template.Engine` pages, layout-only CSS, no auth/cache).
- **[examples/ecommerce](examples/ecommerce)**: Full SSR storefront (SQLite + `adapters/stdlib/auth/providers/session` + `adapters/stdlib/auth/guards/bruteforce` + `adapters/stdlib/cache/memcache` + `adapters/stdlib/storage/localfs` disk uploads + layout-only CSS).
- **[examples/chat](examples/chat)**: Realtime chat rooms (`framework/realtime` SSE + password-protected random rooms + Bun/React frontend with layout-only CSS).

Frontend (`examples/chat/frontend`) and Docusaurus docs (`website/`) use **Bun only** (`bun install && bun run build`).

---

## Contributing

1. Fork the repository and create your branch (`git checkout -b feature/my-feature`).
2. Run static checks and tests locally (`go vet ./... && go test ./...`).
3. Verify formatting using `gofmt`.
4. Open a pull request against `main`.

---

## License

Distributed under the MIT License. See [LICENSE](LICENSE) for details.
