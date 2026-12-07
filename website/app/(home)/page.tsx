import Link from 'next/link';
import {
  ArrowRight,
  Cpu,
  Layers,
  Rocket,
  Terminal,
  Zap,
} from 'lucide-react';
import { CopyButton } from '@/components/copy-button';
import { WorkspaceConfigurator } from '@/components/workspace-configurator';
import { BenchmarkExplorer } from '@/components/benchmark-explorer';

const PILLARS = [
  {
    title: 'High Flexibility',
    metric: '4 Layouts · Pluggable Adapters',
    description:
      'Adopt feature, layered, hexagonal, or minimal structures via bourbon.yaml, swap SQLite/Postgres/MySQL/fasthttp/JWT adapters cleanly, or drop down to raw net/http and WrapHTTP.',
    Icon: Layers,
    href: '/docs/getting-started/project-structures',
    linkLabel: 'Explore project layouts',
  },
  {
    title: 'Moving Fast',
    metric: 'Zero-Boilerplate CLI & Generators',
    description:
      'Scaffold services or adopt existing Go repos with bourbon new and bourbon init, generate full domain slices via bourbon make app, and iterate with live-reload bourbon app dev.',
    Icon: Rocket,
    href: '/docs/getting-started/workspace-setup',
    linkLabel: 'Configure workspace',
  },
  {
    title: 'High Performance',
    metric: '26,767.9 RPS · 35.38 ns/op Router',
    description:
      'Zero-allocation Radix Trie matching on inbuilt net/http or swappable adapters/fasthttp, pooled JSON responses, and a dedicated HTTP/2 SSE server so streams never block REST APIs.',
    Icon: Zap,
    href: '/docs/core/routing',
    linkLabel: 'Explore routing & core',
  },
  {
    title: 'Small Footprint',
    metric: '8.1 MB RAM · Zero Core Drivers',
    description:
      'Keep framework/go.mod free of heavy external drivers. Ship single-binary Go apps with 8.1 MB baseline RSS (39.1 MB at 1,500 VUs) and embedded templates.',
    Icon: Cpu,
    href: '/docs/benchmarks',
    linkLabel: 'Inspect benchmarks',
  },
];

const HERO_SNIPPET = `package main

import (
\t"context"
\t"github.com/ishubhamsingh2e/bourbon/framework/core"
\t"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func main() {
\tapp := router.NewApp(core.WithAddr(":8080"))
\tapp.Use(router.Recovery(nil))

\tapp.Router().Get("/api/user", func(c *core.Context) error {
\t\treturn c.JSON(200, map[string]any{"id": 1001, "active": true})
\t})

\t_ = app.Run(context.Background())
}`;

export default function HomePage() {
  const quickInstall = 'go install github.com/ishubhamsingh2e/bourbon/cli@latest';

  return (
    <main className="flex flex-col">
      {/* Hero Section */}
      <section className="bourbon-grid-bg relative border-b border-border">
        <div className="mx-auto max-w-[1400px] px-4 py-14 sm:px-6 lg:px-8 lg:py-20">
          <div className="grid grid-cols-1 items-center gap-10 lg:grid-cols-12">
            <div className="flex flex-col gap-5 lg:col-span-7">
              <div className="inline-flex w-fit items-center gap-2 rounded-full border border-border bg-background/90 px-3 py-1 text-xs text-muted-foreground shadow-2xs">
                <span className="font-mono font-semibold text-amber-600 dark:text-amber-400">
                  v0.0.1 Experimental
                </span>
                <span className="text-border">/</span>
                <span>Go 1.26 · Inbuilt net/http + Swappable fasthttp</span>
              </div>

              <h1 className="max-w-2xl text-4xl font-semibold tracking-tight text-foreground sm:text-5xl lg:text-[3.4rem] lg:leading-[1.08]">
                High flexibility. High performance. Small footprint.
              </h1>

              <p className="max-w-xl text-base leading-relaxed text-muted-foreground sm:text-lg">
                Move fast in Go without lock-in. Bourbon pairs unified <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-sm text-foreground">router</code> &amp; swappable HTTP adapters with isolated hexagonal auth, <strong className="font-medium text-foreground">8.1 MB</strong> baseline memory, and an interactive workspace CLI.
              </p>

              <div className="flex flex-wrap items-center gap-3 pt-1">
                <Link
                  href="/docs/getting-started/installation"
                  className="inline-flex h-10 items-center gap-2 rounded-lg bg-primary px-5 text-sm font-medium text-primary-foreground no-underline transition-colors hover:bg-primary/90"
                >
                  <span>Get Started</span>
                  <ArrowRight className="size-4" aria-hidden="true" />
                </Link>
                <a
                  href="#workspace-setup"
                  className="inline-flex h-10 items-center gap-2 rounded-lg border border-border bg-background px-5 text-sm font-medium text-foreground no-underline transition-colors hover:bg-muted"
                >
                  <span>Configure Workspace</span>
                </a>
                <Link
                  href="/docs/benchmarks"
                  className="inline-flex h-10 items-center gap-2 rounded-lg px-3 text-sm font-medium text-muted-foreground no-underline transition-colors hover:text-foreground"
                >
                  <span>Benchmarks (26.7k RPS)</span>
                </Link>
              </div>

              <div className="mt-1 flex max-w-xl items-center justify-between gap-2 rounded-lg border border-border bg-background/95 px-3 py-2 shadow-2xs">
                <div className="flex min-w-0 items-center gap-2 font-mono text-xs text-foreground">
                  <Terminal className="size-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                  <code className="truncate">{quickInstall}</code>
                </div>
                <CopyButton text={quickInstall} label="Copy go install command" />
              </div>
            </div>

            <div className="lg:col-span-5">
              <div className="overflow-hidden rounded-xl border border-border bg-zinc-950 text-zinc-100 shadow-sm">
                <div className="flex items-center justify-between border-b border-zinc-800 px-4 py-2.5">
                  <span className="font-mono text-xs text-zinc-400">main.go</span>
                  <CopyButton
                    text={HERO_SNIPPET}
                    label="Copy starter Go code"
                    className="border-zinc-800 bg-zinc-900 text-zinc-300 hover:bg-zinc-800 hover:text-white"
                  />
                </div>
                <pre className="m-0 overflow-x-auto p-4 font-mono text-xs leading-relaxed text-zinc-100">
                  <code>{HERO_SNIPPET}</code>
                </pre>
                <div className="grid grid-cols-2 divide-x divide-y divide-zinc-800 border-t border-zinc-800 bg-zinc-900/60 text-center sm:grid-cols-4 sm:divide-y-0">
                  <div className="px-3 py-2.5">
                    <div className="font-mono text-sm font-semibold text-amber-400">26,767</div>
                    <div className="text-[11px] text-zinc-400">Peak RPS (1 CPU)</div>
                  </div>
                  <div className="px-3 py-2.5">
                    <div className="font-mono text-sm font-semibold text-zinc-100">1.39 ms</div>
                    <div className="text-[11px] text-zinc-400">Median p50</div>
                  </div>
                  <div className="px-3 py-2.5">
                    <div className="font-mono text-sm font-semibold text-zinc-100">8.1 MB</div>
                    <div className="text-[11px] text-zinc-400">Baseline RAM</div>
                  </div>
                  <div className="px-3 py-2.5">
                    <div className="font-mono text-sm font-semibold text-zinc-100">0 B/op</div>
                    <div className="text-[11px] text-zinc-400">Static route</div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Core Pillars */}
      <section className="mx-auto w-full max-w-[1400px] px-4 py-14 sm:px-6 lg:px-8">
        <div className="mb-10 flex flex-col gap-2">
          <h2 className="text-2xl font-semibold tracking-tight text-foreground sm:text-3xl">
            Built for speed, flexibility, and minimal footprint.
          </h2>
          <p className="max-w-2xl text-sm text-muted-foreground sm:text-base">
            Every core subsystem—routing, validation, migrations, realtime SSE, observability, and scaffolding—works together through explicit Go contracts.
          </p>
        </div>

        <div className="grid grid-cols-1 gap-x-12 gap-y-10 md:grid-cols-2">
          {PILLARS.map(({ title, metric, description, Icon, href, linkLabel }) => (
            <Link
              key={href}
              href={href}
              className="group flex flex-col gap-2.5 border-t border-border pt-6 no-underline"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2.5">
                  <Icon
                    className="size-4 shrink-0 text-amber-600 dark:text-amber-400"
                    aria-hidden="true"
                  />
                  <h3 className="text-base font-semibold tracking-tight text-foreground transition-colors group-hover:text-amber-600 dark:group-hover:text-amber-400">
                    {title}
                  </h3>
                </div>
                <span className="font-mono text-xs text-muted-foreground">{metric}</span>
              </div>
              <p className="text-sm leading-relaxed text-muted-foreground">
                {description}
              </p>
              <span className="inline-flex items-center gap-1 text-xs font-medium text-foreground/75 transition-colors group-hover:text-foreground">
                <span>{linkLabel}</span>
                <ArrowRight className="size-3.5" aria-hidden="true" />
              </span>
            </Link>
          ))}
        </div>
      </section>

      {/* Interactive Workspace Setup Section */}
      <section id="workspace-setup" className="border-t border-border bg-muted/20 py-14">
        <div className="mx-auto max-w-[1400px] px-4 sm:px-6 lg:px-8">
          <div className="mb-6 flex flex-col gap-2">
            <h2 className="text-2xl font-semibold tracking-tight text-foreground sm:text-3xl">
              Configure your workspace interactively.
            </h2>
            <p className="max-w-2xl text-sm text-muted-foreground sm:text-base">
              Pick a layout, database adapter, auth guard, and optional Go workspace (<code className="rounded bg-muted px-1 py-0.5 font-mono text-xs text-foreground">go.work</code>) — then run the exact generated CLI command.
            </p>
          </div>
          <WorkspaceConfigurator />
        </div>
      </section>

      {/* Interactive Benchmarks Spotlight */}
      <section className="border-t border-border py-14">
        <div className="mx-auto max-w-[1400px] px-4 sm:px-6 lg:px-8">
          <div className="mb-6 flex flex-col gap-2">
            <h2 className="text-2xl font-semibold tracking-tight text-foreground sm:text-3xl">
              Measured under strict 1 vCPU &amp; 512 MB caps.
            </h2>
            <p className="max-w-2xl text-sm text-muted-foreground sm:text-base">
              Real container telemetry across Go, Rust, Node.js, Java, Python, and PHP frameworks using default configurations with zero manual tuning.
            </p>
          </div>
          <BenchmarkExplorer variant="spotlight" />
        </div>
      </section>
    </main>
  );
}
