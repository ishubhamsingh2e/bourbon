'use client';

import Link from 'next/link';
import { RiComputerLine, RiMoonLine, RiSunLine } from '@remixicon/react';
import { useTheme } from 'fumadocs-ui/provider/base';
import { useEffect, useState } from 'react';
import { BourbonLogo } from '@/components/bourbon-logo';

interface FooterLink {
  label: string;
  href: string;
  external?: boolean;
}

const FOOTER_COLUMNS: { title: string; links: FooterLink[] }[] = [
  {
    title: 'Documentation',
    links: [
      { label: 'Getting Started', href: '/docs/getting-started/installation' },
      { label: 'Workspace Setup', href: '/docs/getting-started/workspace-setup' },
      { label: 'Project Structures', href: '/docs/getting-started/project-structures' },
      { label: 'Routing & Context', href: '/docs/core/routing' },
      { label: 'Database & Migrations', href: '/docs/data/database-and-models' },
    ],
  },
  {
    title: 'Architecture',
    links: [
      { label: 'Lifecycle & DI', href: '/docs/core/lifecycle-and-di' },
      { label: 'Middleware Pipeline', href: '/docs/core/middleware' },
      { label: 'Auth & RBAC', href: '/docs/data/auth-and-rbac' },
      { label: 'Hybrid HTTP/2 SSE', href: '/docs/web/realtime-and-proxy' },
      { label: 'Events, Jobs & Cron', href: '/docs/web/events-jobs-schedule' },
    ],
  },
  {
    title: 'Tooling & Ops',
    links: [
      { label: 'CLI Reference', href: '/docs/operations/cli-reference' },
      { label: 'Observability & OpenAPI', href: '/docs/operations/observability-openapi' },
      { label: 'Testing & Contracts', href: '/docs/operations/testing' },
      { label: 'Benchmarks Explorer', href: '/docs/benchmarks' },
      { label: 'Templates & Assets', href: '/docs/web/templating' },
    ],
  },
  {
    title: 'Project',
    links: [
      { label: 'GitHub Repository', href: 'https://github.com/ishubhamsingh2e/bourbon', external: true },
      { label: 'Releases (v0.0.1)', href: 'https://github.com/ishubhamsingh2e/bourbon/releases', external: true },
      { label: 'Issue Tracker', href: 'https://github.com/ishubhamsingh2e/bourbon/issues', external: true },
      { label: 'MIT License', href: 'https://github.com/ishubhamsingh2e/bourbon/blob/main/LICENSE', external: true },
    ],
  },
];

export function Footer() {
  const { theme, setTheme } = useTheme();
  const [mounted, setMounted] = useState(false);

  useEffect(() => {
    setMounted(true);
  }, []);

  const currentTheme = mounted ? (theme ?? 'system') : 'system';

  return (
    <footer className="border-t border-border bg-background/95">
      <div className="mx-auto max-w-350 px-4 py-12 sm:px-6 lg:px-8">
        <div className="grid grid-cols-1 gap-10 md:grid-cols-12">
          <div className="md:col-span-4 flex flex-col gap-3">
            <Link href="/" className="w-fit no-underline">
              <BourbonLogo showVersion size="sm" />
            </Link>
            <p className="max-w-xs text-sm leading-relaxed text-muted-foreground">
              High-flexibility, small-footprint Go web framework with inbuilt net/http defaults, optional fasthttp adapter, HTTP/2 SSE server, and interactive CLI tooling.
            </p>
            <div className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
              <span className="rounded border border-border bg-muted/60 px-2 py-0.5 font-mono">
                Go 1.26+
              </span>
              <span className="rounded border border-border bg-muted/60 px-2 py-0.5 font-mono">
                MIT Licensed
              </span>
            </div>
          </div>

          <div className="md:col-span-8 grid grid-cols-2 gap-8 sm:grid-cols-4">
            {FOOTER_COLUMNS.map((col) => (
              <div key={col.title} className="flex flex-col gap-3">
                <h3 className="text-xs font-semibold tracking-tight text-foreground">
                  {col.title}
                </h3>
                <ul className="m-0 flex list-none flex-col gap-2 p-0">
                  {col.links.map((item) => (
                    <li key={item.href}>
                      {item.external ? (
                        <a
                          href={item.href}
                          target="_blank"
                          rel="noreferrer"
                          className="text-sm text-muted-foreground transition-colors hover:text-foreground no-underline"
                        >
                          {item.label}
                        </a>
                      ) : (
                        <Link
                          href={item.href}
                          className="text-sm text-muted-foreground transition-colors hover:text-foreground no-underline"
                        >
                          {item.label}
                        </Link>
                      )}
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </div>
        </div>

        <div className="mt-12 flex flex-col items-start justify-between gap-4 border-t border-border pt-6 sm:flex-row sm:items-center">
          <p className="text-xs text-muted-foreground">
            Built with Go, swappable HTTP adapters, and strict port-and-adapter boundaries. Copyright © {new Date().getFullYear()} Bourbon Contributors.
          </p>

          <div
            role="group"
            aria-label="Color theme switcher"
            className="inline-flex items-center rounded-full border border-border bg-muted/50 p-0.5"
          >
            {[
              { id: 'system', label: 'System theme', Icon: RiComputerLine },
              { id: 'light', label: 'Light theme', Icon: RiSunLine },
              { id: 'dark', label: 'Dark theme', Icon: RiMoonLine },
            ].map(({ id, label, Icon }) => {
              const active = currentTheme === id;
              return (
                <button
                  key={id}
                  type="button"
                  aria-label={label}
                  aria-pressed={active}
                  onClick={() => setTheme(id)}
                  className={`inline-flex size-7 cursor-pointer items-center justify-center rounded-full transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring ${active
                      ? 'bg-background text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground'
                    }`}
                >
                  <Icon className="size-3.5" aria-hidden="true" />
                </button>
              );
            })}
          </div>
        </div>
      </div>
    </footer>
  );
}
