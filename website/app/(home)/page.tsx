import Link from 'next/link';
import {
  RiAddLine,
  RiArrowRightLine,
  RiBookOpenLine,
  RiTerminalLine,
} from '@remixicon/react';
import { CopyButton } from '@/components/copy-button';
import { GlassOverlay } from '@/components/glass-overlay';
import { HeroCodeShowcase } from '@/components/hero-code-showcase';
import { ShikiCode } from '@/components/shiki-code';
import { WorkspaceConfigurator } from '@/components/workspace-configurator';
import { BenchmarkExplorer } from '@/components/benchmark-explorer';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Spotlight } from '@/components/ui/spotlight';

const ENGINE_SWAP_CODE = `package main

import (
\t"context"
\t"net/http"

\t_ "github.com/ishubhamsingh2e/bourbon/adapters/fasthttp" // [!code ++]
\t"github.com/ishubhamsingh2e/bourbon/framework/core"
\t"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func main() {
\tapp := router.NewApp(core.WithAddr(":8080"))
\tapp.Router().Handle("/api/user", func(c *core.Context) error {
\t\treturn c.JSON(http.StatusOK, map[string]any{"ok": true})
\t})
\t_ = app.Run(context.Background())
}`;

const NAV_ITEMS = [
  { id: 'framework', label: 'The framework' },
  { id: 'routing', label: 'Routing & handlers' },
  { id: 'architecture', label: 'Zero-dep stdlib' },
  { id: 'engines', label: 'Swappable engines' },
  { id: 'workspace', label: 'Workspace CLI' },
  { id: 'benchmarks', label: 'Benchmarks' },
  { id: 'faq', label: 'FAQ' },
  { id: 'start', label: 'Get started' },
];

const FRAMEWORK_PILLARS = [
  {
    number: '01',
    category: 'Requests & routing',
    items: [
      {
        title: 'Radix Trie router',
        description:
          'Zero-allocation path matching with route groups, prefixes, and clean method dispatch.',
      },
      {
        title: 'Pooled Context',
        description:
          'Reusable request Context structs and JSON buffers keep allocations near zero under load.',
      },
      {
        title: 'Explicit middleware',
        description:
          'Standard Go functions for recovery, logging, CORS, and rate limiting with no hidden globals.',
      },
      {
        title: 'Validation & OpenAPI',
        description:
          'Interface-driven validation and OpenAPI contracts defined directly in framework/ ports.',
      },
    ],
  },
  {
    number: '02',
    category: 'Data & storage',
    items: [
      {
        title: 'Database ports',
        description:
          'Clean database.DB interfaces with independent adapters for SQLite, PostgreSQL, and MySQL.',
      },
      {
        title: 'Cache',
        description:
          'In-memory memcache in adapters/stdlib behind the same interface as external cache drivers.',
      },
      {
        title: 'File storage',
        description:
          'Local filesystem driver included out of the box, swappable without touching handlers.',
      },
      {
        title: 'Zero-dep stdlib',
        description:
          'adapters/stdlib provides memstore, localfs, templates, and cron with zero external dependencies.',
      },
    ],
  },
  {
    number: '03',
    category: 'Users & runtime',
    items: [
      {
        title: 'Auth & JWT',
        description:
          'Port-based authentication with stdlib session/token helpers and an optional adapters/jwt module.',
      },
      {
        title: 'Events & jobs',
        description:
          'In-process event bus, background job dispatch, and realtime hooks ready for local or worker runs.',
      },
      {
        title: 'Cron & mail',
        description:
          'Scheduled tasks and devmail/smtp delivery configured through plain Go structs.',
      },
      {
        title: 'Graceful shutdown',
        description:
          'Context-driven app.Run(ctx) lifecycle that drains active connections cleanly on exit.',
      },
    ],
  },
  {
    number: '04',
    category: 'Architecture & CLI',
    items: [
      {
        title: 'Four project layouts',
        description:
          'Scaffold feature, layered, hexagonal, or minimal services via bourbon.yaml and the CLI.',
      },
      {
        title: 'Go workspaces',
        description:
          'Optional go.work generation isolates framework/, adapters/*, and app modules cleanly.',
      },
      {
        title: 'Adapter isolation',
        description:
          'Every heavy driver lives in its own Go module and compiles only when imported.',
      },
      {
        title: '8.0 MB baseline RSS',
        description:
          'Compile small, single-binary Go services without dragging unused drivers into production.',
      },
    ],
  },
];

const ROUTING_CODE = `func main() {
\tapp := router.NewApp(core.WithAddr(":8080"))
\tapp.Use(router.Recovery())

\tapp.Router().Prefix("/api/v1",
\t\tfunc(v1 core.Router[core.HandlerFunc]) {
\t\t\tv1.Handle("/posts/{id}",
\t\t\t	router.Methods(router.MethodHandlers{
\t	\t		Get: showPost,
\t	\t	}))
\t})

\t_ = app.Run(context.Background())
}

func showPost(c *core.Context) error {
\tid := c.Param("id")
\treturn c.JSON(http.StatusOK, map[string]any{"id": id})
}`;

const MIDDLEWARE_CODE = `func RequireHeader(name string) core.HTTPMiddleware {
\treturn core.Middleware(
\t \tfunc(c *core.Context, next core.HandlerFunc) error {
\t\t\tif c.Header(name) == "" {
\t\t\t\treturn c.JSON(
\t\t\t\t http.StatusUnauthorized, map[string]string{
\t\t\t\t"error": "missing required header",
\t\t\t})
\t\t}
\t\treturn next(c)
\t})
}`;

const STDLIB_MODULES = [
  {
    path: 'github.com/ishubhamsingh2e/bourbon/framework',
    badge: '1 external dep',
    summary:
      'Contracts only: core.App, Context, Transport, Router[H], database.DB, auth ports, validation, and OpenAPI interfaces.',
  },
  {
    path: 'github.com/ishubhamsingh2e/bourbon/adapters/stdlib',
    badge: '0 external deps',
    summary:
      'memcache, memstore, localfs, template engine, in-process events/jobs/realtime, cron, devmail/smtp, and auth.',
  },
  {
    path: 'github.com/ishubhamsingh2e/bourbon/adapters/*',
    badge: 'Opt-in modules',
    summary:
      'Independent modules for fasthttp, sqlite, postgres, mysql, and jwt. Compiled only when imported.',
  },
];

const FAQS = [
  {
    question: 'Why does Bourbon separate framework/ from adapters/?',
    answer:
      'Keeping contracts in framework/ and implementations in adapters/* prevents dependency bloat. If your service only needs net/http and PostgreSQL, you never compile fasthttp, SQLite, or MySQL into your binary.',
  },
  {
    question: 'Does Bourbon rely on reflection or global state?',
    answer:
      'No. Route registration, middleware chaining, and adapter wiring are explicit Go calls. Handlers receive *core.Context and return an error so control flow stays readable from main.go to the database layer.',
  },
  {
    question: 'Can I start with net/http and switch to fasthttp later?',
    answer:
      'Yes. Bourbon uses net/http by default and supports blank-importing adapters/fasthttp to swap the transport layer without rewriting your routes, handlers, or middleware.',
  },
  {
    question: 'What project layouts does the Bourbon CLI generate?',
    answer:
      'The CLI supports feature-based, layered, hexagonal, and minimal layouts, with optional go.work multi-module workspace support and selectable database and auth adapters.',
  },
  {
    question: 'How were the benchmark numbers measured?',
    answer:
      'All frameworks were benchmarked sequentially inside resource-capped Docker containers (1 vCPU, 512 MB RAM) using default configurations. Full methodology and raw numbers are in the Benchmarks section.',
  },
];

function GlassCodePanel({
  code,
  copyText,
  copyLabel,
  diff = false,
}: {
  code: string;
  copyText?: string;
  copyLabel: string;
  diff?: boolean;
}) {
  return (
    <div className="relative min-w-0 overflow-hidden rounded-2xl border border-zinc-950/15 bg-zinc-950/88 text-zinc-100 shadow-[0_20px_48px_-24px_rgba(0,0,0,0.55),inset_0_1px_0_0_rgba(255,255,255,0.1)] backdrop-blur-xl dark:border-white/10 dark:bg-zinc-900/65">
      <GlassOverlay variant="dark" />
      <div className="absolute top-3.5 right-3.5 z-10">
        <CopyButton
          text={copyText ?? code}
          label={copyLabel}
          className="rounded-lg border-0 bg-transparent text-zinc-400 hover:bg-white/[0.08] hover:text-zinc-100"
        />
      </div>
      <ShikiCode
        code={code}
        lang="go"
        diff={diff}
        className={
          diff
            ? 'relative z-[1] text-xs leading-6'
            : 'relative z-[1] text-xs leading-6 [&>pre>code]:p-5'
        }
      />
    </div>
  );
}

export default function HomePage() {
  const quickInstall = 'go install github.com/ishubhamsingh2e/bourbon/cli@latest';

  return (
    <main className="flex flex-col">
      {/* Hero Section */}
      <section className="relative overflow-hidden border-b border-border">
        <Spotlight
          className="-top-40 left-0 md:-top-20 md:left-60"
          fill="currentColor"
        />

        <div className="relative z-10 mx-auto max-w-7xl border-x border-border/70">
          <div className="px-6 py-16 lg:px-12 lg:py-24">
            <Badge
              variant="outline"
              className="mb-6 gap-2 rounded-full px-3.5 py-1 font-mono text-xs"
            >
              <span>v0.0.1</span>
              <span className="text-muted-foreground">/</span>
              <span className="font-sans text-muted-foreground">
                Go 1.26 · Contracts-first · net/http &amp; fasthttp
              </span>
            </Badge>

            <h1 className="max-w-3xl text-4xl font-medium tracking-[-0.04em] text-foreground sm:text-5xl lg:text-[3.75rem] lg:leading-[1.04]">
              Explicit Go. Zero magic.
            </h1>

            <p className="mt-5 max-w-2xl text-base leading-7 text-muted-foreground sm:text-lg">
              A contracts-first Go framework for services that stay readable at scale. Massive throughput, 8.0 MB baseline RSS, and plain Go interfaces with swappable adapters.
            </p>

            <div className="mt-8 flex flex-wrap items-center justify-between gap-3">
              <Button
                render={<Link href="/docs/getting-started/installation" />}
                nativeButton={false}
                size="lg"
                className="rounded-full"
              >
                Get started
                <RiArrowRightLine data-icon="inline-end" />
              </Button>

              <Card className="relative w-full max-w-md overflow-hidden rounded-full border-zinc-950/12 bg-white/75 py-1 shadow-[0_12px_32px_-16px_rgba(0,0,0,0.15),inset_0_1px_0_0_rgba(255,255,255,0.8)] backdrop-blur-xl sm:w-auto dark:border-white/10 dark:bg-zinc-900/65 dark:shadow-[0_16px_36px_-20px_rgba(0,0,0,0.55),inset_0_1px_0_0_rgba(255,255,255,0.1)]">
                <GlassOverlay variant="adaptive" />
                <CardContent className="relative z-[1] flex items-center justify-between gap-2 py-0 pr-1.5 pl-4">
                  <div className="flex min-w-0 items-center gap-2 font-mono text-xs text-foreground">
                    <RiTerminalLine
                      className="size-3.5 shrink-0 text-muted-foreground"
                      aria-hidden="true"
                    />
                    <code className="truncate">{quickInstall}</code>
                  </div>
                  <CopyButton
                    text={quickInstall}
                    label="Copy go install command"
                    className="border-0 bg-transparent hover:bg-black/5 dark:hover:bg-white/[0.08]"
                  />
                </CardContent>
              </Card>
            </div>
          </div>

          <div className="border-t border-border bg-muted/20 p-6 lg:p-10">
            <HeroCodeShowcase />
          </div>
        </div>
      </section>

      {/* Two-Column Sticky Editorial Layout */}
      <div className="mx-auto w-full max-w-7xl border-x border-border/70 xl:grid xl:grid-cols-[220px_minmax(0,1fr)]">
        <aside className="hidden xl:block">
          <nav
            aria-label="Page sections"
            className="sticky top-20 flex flex-col gap-1 p-6 text-sm"
          >
            {NAV_ITEMS.map((item) => (
              <a
                key={item.id}
                href={`#${item.id}`}
                className="rounded-md px-2.5 py-1.5 text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground"
              >
                {item.label}
              </a>
            ))}
          </nav>
        </aside>

        <div className="min-w-0 xl:border-l xl:border-border [&>section]:scroll-mt-16 [&>section]:border-t [&>section]:border-border [&>section:first-child]:border-t-0">
          {/* 01-04 Pillars */}
          <section id="framework" className="px-6 pt-16 lg:px-10 lg:pt-20">
            <div className="max-w-3xl pb-12">
              <h2 className="text-2xl font-medium tracking-[-0.03em] text-foreground sm:text-3xl">
                Contracts first. Idiomatic Go.
              </h2>
              <p className="mt-3 text-base leading-relaxed text-muted-foreground">
                Routing, context pooling, middleware, auth, storage, and database ports designed to work as one cohesive framework on top of Go&apos;s standard library.
              </p>
            </div>

            <div className="-mx-6 divide-y divide-border border-t border-border lg:-mx-10">
              {FRAMEWORK_PILLARS.map((pillar) => (
                <div
                  key={pillar.number}
                  className="grid grid-cols-1 gap-6 px-6 py-8 lg:grid-cols-[minmax(0,1fr)_minmax(0,3fr)] lg:gap-10 lg:px-10 lg:py-10"
                >
                  <h3 className="flex items-baseline gap-3 font-mono text-sm font-medium text-foreground">
                    <span className="text-muted-foreground">{pillar.number}</span>
                    <span>{pillar.category}</span>
                  </h3>
                  <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
                    {pillar.items.map((item) => (
                      <div key={item.title}>
                        <h4 className="text-sm font-medium text-foreground">
                          {item.title}
                        </h4>
                        <p className="mt-1.5 text-sm leading-relaxed text-muted-foreground">
                          {item.description}
                        </p>
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </section>

          {/* Routing & Handlers */}
          <section id="routing" className="px-6 py-16 lg:px-10 lg:py-20">
            <div className="max-w-2xl">
              <h3 className="text-2xl font-medium tracking-[-0.02em] text-foreground">
                Familiar from the first file.
              </h3>
              <p className="mt-3 text-base leading-relaxed text-muted-foreground">
                Routes dispatch to standard Go functions that return an error, middleware wraps handlers explicitly, and builds finish in milliseconds.
              </p>
            </div>

            <div className="mt-12 flex flex-col gap-12">
              <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] lg:gap-10">
                <div>
                  <h4 className="text-lg font-medium tracking-[-0.02em] text-foreground">
                    Expressive Radix Trie routing.
                  </h4>
                  <p className="mt-2 text-sm leading-relaxed text-muted-foreground">
                    Group endpoints with Prefix, match path parameters without allocations, and return JSON responses straight from *core.Context.
                  </p>
                  <Link
                    href="/docs/core/routing"
                    className="mt-4 inline-flex items-center gap-1.5 text-sm font-medium text-foreground hover:underline"
                  >
                    <RiBookOpenLine className="size-4 text-muted-foreground" />
                    Routing docs
                  </Link>
                </div>

                <GlassCodePanel code={ROUTING_CODE} copyLabel="Copy routing example" />
              </div>

              <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] lg:gap-10">
                <div>
                  <h4 className="text-lg font-medium tracking-[-0.02em] text-foreground">
                    Zero-magic middleware functions.
                  </h4>
                  <p className="mt-2 text-sm leading-relaxed text-muted-foreground">
                    Every middleware is a plain wrapper around core.HandlerFunc. Inspect headers, short-circuit with an error response, or pass control downstream.
                  </p>
                  <Link
                    href="/docs/core/middleware"
                    className="mt-4 inline-flex items-center gap-1.5 text-sm font-medium text-foreground hover:underline"
                  >
                    <RiBookOpenLine className="size-4 text-muted-foreground" />
                    Middleware docs
                  </Link>
                </div>

                <GlassCodePanel code={MIDDLEWARE_CODE} copyLabel="Copy middleware example" />
              </div>
            </div>
          </section>

          {/* Module Boundary */}
          <section id="architecture" className="px-6 py-16 lg:px-10 lg:py-20">
            <div className="max-w-2xl">
              <h3 className="text-2xl font-medium tracking-[-0.02em] text-foreground">
                Customizable down to the transport.
              </h3>
              <p className="mt-3 text-base leading-relaxed text-muted-foreground">
                Bourbon separates contracts from implementations. Keep only what your service uses and swap drivers through Go interfaces without touching business logic.
              </p>
            </div>

            <div className="mt-10 grid grid-cols-1 gap-4 md:grid-cols-3">
              {STDLIB_MODULES.map((mod) => (
                <Card
                  key={mod.path}
                  className="relative overflow-hidden rounded-2xl border-zinc-950/12 bg-white/75 shadow-[0_16px_40px_-24px_rgba(0,0,0,0.12),inset_0_1px_0_0_rgba(255,255,255,0.8)] backdrop-blur-xl dark:border-white/10 dark:bg-zinc-900/65 dark:shadow-[0_20px_48px_-24px_rgba(0,0,0,0.55),inset_0_1px_0_0_rgba(255,255,255,0.1)]"
                >
                  <GlassOverlay variant="adaptive" />
                  <CardContent className="relative z-[1] flex flex-col gap-3 p-5">
                    <div className="flex items-center justify-between gap-2">
                      <Badge variant="secondary" className="font-mono text-[11px]">
                        {mod.badge}
                      </Badge>
                    </div>
                    <code className="break-all font-mono text-xs text-foreground">
                      {mod.path}
                    </code>
                    <p className="text-sm leading-relaxed text-muted-foreground">
                      {mod.summary}
                    </p>
                  </CardContent>
                </Card>
              ))}
            </div>
          </section>

          {/* Swappable HTTP Engines */}
          <section id="engines" className="px-6 py-16 lg:px-10 lg:py-20">
            <div className="mb-10 max-w-2xl">
              <h3 className="text-2xl font-medium tracking-[-0.02em] text-foreground">
                One import line to swap HTTP engines.
              </h3>
              <p className="mt-3 text-base leading-relaxed text-muted-foreground">
                Start on Go&apos;s inbuilt net/http server. Blank-import adapters/fasthttp when you want higher throughput without rewriting routes or handlers.
              </p>
            </div>

            <GlassCodePanel
              code={ENGINE_SWAP_CODE}
              copyText={ENGINE_SWAP_CODE.replace(' // [!code ++]', '')}
              copyLabel="Copy fasthttp swap example"
              diff
            />
          </section>

          {/* Workspace Configurator */}
          <section id="workspace" className="bg-muted/15 px-6 py-16 lg:px-10 lg:py-20">
            <div className="mb-10 max-w-2xl">
              <h3 className="text-2xl font-medium tracking-[-0.02em] text-foreground">
                Generate only what your repo needs.
              </h3>
              <p className="mt-3 text-base leading-relaxed text-muted-foreground">
                Choose a project structure, database driver, auth strategy, and optional go.work file to produce the exact CLI command.
              </p>
            </div>
            <WorkspaceConfigurator />
          </section>

          {/* Benchmarks */}
          <section id="benchmarks" className="px-6 py-16 lg:px-10 lg:py-20">
            <div className="mb-10 max-w-2xl">
              <h3 className="text-2xl font-medium tracking-[-0.02em] text-foreground">
                Measured under 1 vCPU and 512 MB RAM.
              </h3>
              <p className="mt-3 text-base leading-relaxed text-muted-foreground">
                Sequential container benchmarks across Go, Rust, Node.js, Java, Python, and PHP frameworks running default configurations.
              </p>
            </div>
            <BenchmarkExplorer variant="spotlight" />
          </section>

          {/* FAQ */}
          <section id="faq" className="px-6 py-16 lg:px-10 lg:py-20">
            <div className="grid grid-cols-1 gap-8 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] lg:gap-12">
              <div>
                <h3 className="text-2xl font-medium tracking-[-0.02em] text-foreground">
                  Bourbon FAQ.
                </h3>
                <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
                  Common questions about architecture, zero-magic design, adapters, and benchmark methodology.
                </p>
              </div>

              <div className="divide-y divide-border border-y border-border">
                {FAQS.map((faq) => (
                  <details key={faq.question} className="group py-4">
                    <summary className="flex cursor-pointer list-none items-center justify-between gap-4 text-sm font-medium text-foreground">
                      <span>{faq.question}</span>
                      <RiAddLine className="size-4 shrink-0 text-muted-foreground transition-transform group-open:rotate-45" />
                    </summary>
                    <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
                      {faq.answer}
                    </p>
                  </details>
                ))}
              </div>
            </div>
          </section>

          {/* Bottom CTA */}
          <section id="start" className="bg-muted/15 px-6 py-16 lg:px-10 lg:py-24">
            <div className="max-w-2xl">
              <h2 className="text-3xl font-medium tracking-[-0.03em] text-foreground sm:text-4xl">
                Start building with Bourbon.
              </h2>
              <p className="mt-4 text-base leading-relaxed text-muted-foreground">
                Install the CLI, scaffold your preferred Go layout, and ship services with zero hidden magic.
              </p>
              <div className="mt-8 flex flex-wrap items-center gap-3">
                <Button
                  render={<Link href="/docs/getting-started/installation" />}
                  nativeButton={false}
                  size="lg"
                  className="rounded-full"
                >
                  Read the Docs
                  <RiArrowRightLine data-icon="inline-end" />
                </Button>
              </div>
            </div>
          </section>
        </div>
      </div>
    </main>
  );
}
