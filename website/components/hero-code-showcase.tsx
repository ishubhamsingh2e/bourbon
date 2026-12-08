'use client';

import { useState } from 'react';
import { CopyButton } from '@/components/copy-button';
import { GlassOverlay } from '@/components/glass-overlay';
import { ShikiCode } from '@/components/shiki-code';

type EngineMode = 'default' | 'fasthttp';

const SNIPPETS: Record<EngineMode, string> = {
  default: `package main

import (
\t"context"
\t"net/http"

\t"github.com/ishubhamsingh2e/bourbon/framework/core"
\t"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func main() {
\tapp := router.NewApp(core.WithAddr(":8080"))
\tapp.Use(router.Recovery())

\tapp.Router().Prefix("/api/v1", func(v1 core.Router[core.HandlerFunc]) {
\t\tv1.Handle("/user", router.Methods(router.MethodHandlers{
\t\t\tGet: func(c *core.Context) error {
\t\t\t\treturn c.JSON(http.StatusOK, map[string]any{"id": 1001, "active": true})
\t\t\t},
\t\t}))
\t})

\t_ = app.Run(context.Background())
}`,
  fasthttp: `package main

import (
\t"context"
\t"net/http"

\t_ "github.com/ishubhamsingh2e/bourbon/adapters/fasthttp"
\t"github.com/ishubhamsingh2e/bourbon/framework/core"
\t"github.com/ishubhamsingh2e/bourbon/framework/router"
)

func main() {
\tapp := router.NewApp(core.WithAddr(":8080"))
\tapp.Use(router.Recovery())

\tapp.Router().Prefix("/api/v1", func(v1 core.Router[core.HandlerFunc]) {
\t\tv1.Handle("/user", router.Methods(router.MethodHandlers{
\t\t\tGet: func(c *core.Context) error {
\t\t\t\treturn c.JSON(http.StatusOK, map[string]any{"id": 1001, "active": true})
\t\t\t},
\t\t}))
\t})

\t_ = app.Run(context.Background())
}`,
};

const METRICS: Record<
  EngineMode,
  { rps: string; p50: string; ram: string; alloc: string }
> = {
  default: {
    rps: '17,174',
    p50: '1.74 ms',
    ram: '8.5 MB',
    alloc: '0 B/op',
  },
  fasthttp: {
    rps: '25,811',
    p50: '1.41 ms',
    ram: '8.0 MB',
    alloc: '0 B/op',
  },
};

export function HeroCodeShowcase() {
  const [mode, setMode] = useState<EngineMode>('fasthttp');
  const code = SNIPPETS[mode];
  const m = METRICS[mode];

  return (
    <div className="relative mx-auto w-full max-w-3xl overflow-hidden rounded-2xl border border-zinc-950/15 bg-zinc-950/88 text-left text-zinc-100 shadow-[0_20px_48px_-24px_rgba(0,0,0,0.55),inset_0_1px_0_0_rgba(255,255,255,0.1)] backdrop-blur-xl dark:border-white/10 dark:bg-zinc-900/65">
      <GlassOverlay variant="dark" />
      <div className="relative z-[1] flex flex-wrap items-center justify-between gap-2 border-b border-white/10 bg-white/[0.03] px-4 py-2.5">
        <div className="flex items-center gap-3">
          <div className="flex items-center gap-1.5" aria-hidden="true">
            <span className="size-2.5 rounded-full bg-zinc-700" />
            <span className="size-2.5 rounded-full bg-zinc-700" />
            <span className="size-2.5 rounded-full bg-zinc-700" />
          </div>
          <span className="font-mono text-xs text-zinc-400">main.go</span>
        </div>

        <div className="flex items-center gap-2">
          <div
            role="tablist"
            aria-label="HTTP adapter"
            className="inline-flex rounded-md border border-white/10 bg-white/[0.04] p-0.5 text-[11px]"
          >
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'default'}
              onClick={() => setMode('default')}
              className={`rounded px-2.5 py-1 font-mono transition-colors ${
                mode === 'default'
                  ? 'bg-white/10 text-zinc-100'
                  : 'text-zinc-400 hover:text-zinc-200'
              }`}
            >
              Default net/http
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'fasthttp'}
              onClick={() => setMode('fasthttp')}
              className={`rounded px-2.5 py-1 font-mono transition-colors ${
                mode === 'fasthttp'
                  ? 'bg-amber-500/15 text-amber-300'
                  : 'text-zinc-400 hover:text-zinc-200'
              }`}
            >
              fasthttp
            </button>
          </div>
          <CopyButton
            text={code}
            label="Copy starter Go code"
            className="rounded-lg border-0 bg-transparent text-zinc-400 hover:bg-white/[0.08] hover:text-zinc-100"
          />
        </div>
      </div>

      <ShikiCode code={code} lang="go" className="relative z-[1] [&>pre>code]:p-5" />

      <div className="relative z-[1] grid grid-cols-2 divide-x divide-y divide-white/10 border-t border-white/10 bg-white/[0.03] text-center sm:grid-cols-4 sm:divide-y-0">
        <div className="px-4 py-3">
          <div className="font-mono text-sm font-semibold text-amber-400">{m.rps}</div>
          <div className="text-[11px] text-zinc-400">Peak RPS (1 CPU)</div>
        </div>
        <div className="px-4 py-3">
          <div className="font-mono text-sm font-semibold text-zinc-100">{m.p50}</div>
          <div className="text-[11px] text-zinc-400">Median p50</div>
        </div>
        <div className="px-4 py-3">
          <div className="font-mono text-sm font-semibold text-zinc-100">{m.ram}</div>
          <div className="text-[11px] text-zinc-400">Baseline RAM</div>
        </div>
        <div className="px-4 py-3">
          <div className="font-mono text-sm font-semibold text-zinc-100">{m.alloc}</div>
          <div className="text-[11px] text-zinc-400">Static route</div>
        </div>
      </div>
    </div>
  );
}
