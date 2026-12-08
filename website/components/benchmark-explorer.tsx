'use client';

import { useEffect, useMemo, useState } from 'react';
import Link from 'next/link';
import type { ECElementEvent, EChartsOption } from 'echarts';
import { useTheme } from 'fumadocs-ui/provider/base';
import {
  RiArrowRightUpLine,
  RiCpuLine,
  RiDashboard3Line,
  RiHardDrive2Line,
  RiPulseLine,
  RiTimerLine,
  type RemixiconComponentType,
} from '@remixicon/react';
import { clsx } from 'clsx';
import { EChart } from '@/components/echart';
import {
  BENCHMARK_ENV,
  BENCHMARK_RESULTS,
  type BenchmarkSample,
  type BenchmarkStage,
  type FrameworkBenchmark,
} from '@/lib/generated-benchmarks';

type MetricKey = 'rps' | 'p50Ms' | 'p95Ms' | 'peakMemMb';
type SeriesMetricKey = 'rps' | 'p95Ms' | 'memMb';
type FamilyFilter = 'all' | 'Go' | 'Rust' | 'other';

interface BenchmarkExplorerProps {
  variant?: 'spotlight' | 'full';
}

const METRICS: {
  id: MetricKey;
  label: string;
  unit: string;
  higherIsBetter: boolean;
  description: string;
  Icon: RemixiconComponentType;
}[] = [
    {
      id: 'rps',
      label: 'Throughput',
      unit: 'req/s',
      higherIsBetter: true,
      description: 'Sustained HTTP/1.1 requests per second (higher is better)',
      Icon: RiDashboard3Line,
    },
    {
      id: 'p50Ms',
      label: 'p50 Latency',
      unit: 'ms',
      higherIsBetter: false,
      description: 'Median response time at selected concurrency (lower is better)',
      Icon: RiTimerLine,
    },
    {
      id: 'p95Ms',
      label: 'p95 Latency',
      unit: 'ms',
      higherIsBetter: false,
      description: '95th percentile tail latency (lower is better)',
      Icon: RiTimerLine,
    },
    {
      id: 'peakMemMb',
      label: 'Memory (RSS)',
      unit: 'MB',
      higherIsBetter: false,
      description: 'Peak container memory footprint during stage (lower is better)',
      Icon: RiHardDrive2Line,
    },
  ];

const SERIES_METRICS: { id: SeriesMetricKey; label: string; unit: string }[] = [
  { id: 'rps', label: 'Live RPS', unit: 'req/s' },
  { id: 'p95Ms', label: 'p95 Latency', unit: 'ms' },
  { id: 'memMb', label: 'RAM (MB)', unit: 'MB' },
];

function getStage(fw: FrameworkBenchmark, vus: number): BenchmarkStage {
  return fw.stages.find((s) => s.vus === vus) ?? fw.stages[0];
}

function getMetricValue(stage: BenchmarkStage, metric: MetricKey): number {
  return stage[metric];
}

function formatMetric(value: number, metric: MetricKey): string {
  if (metric === 'rps') {
    return value.toLocaleString('en-US', { maximumFractionDigits: 1 });
  }
  return value.toFixed(metric === 'peakMemMb' ? 1 : 2);
}

export function BenchmarkExplorer({ variant = 'full' }: BenchmarkExplorerProps) {
  const [metric, setMetric] = useState<MetricKey>('rps');
  const [seriesMetric, setSeriesMetric] = useState<SeriesMetricKey>('rps');
  const [selectedVus, setSelectedVus] = useState<number>(50);
  const [family, setFamily] = useState<FamilyFilter>('all');
  const [selectedSeriesId, setSelectedSeriesId] = useState<string>('bourbon-fasthttp');
  const { resolvedTheme } = useTheme();
  const [mounted, setMounted] = useState(false);

  useEffect(() => {
    setMounted(true);
  }, []);

  const isDark = mounted ? resolvedTheme === 'dark' : false;
  const textColor = isDark ? '#e4e4e7' : '#27272a';
  const mutedColor = isDark ? '#a1a1aa' : '#71717a';
  const gridColor = isDark ? 'rgba(63, 63, 70, 0.55)' : 'rgba(228, 228, 231, 0.9)';
  const tooltipBg = isDark ? '#09090b' : '#ffffff';
  const tooltipBorder = isDark ? '#27272a' : '#e4e4e7';

  const metricMeta = METRICS.find((m) => m.id === metric) ?? METRICS[0];
  const seriesMetricMeta = SERIES_METRICS.find((m) => m.id === seriesMetric) ?? SERIES_METRICS[0];

  const rows = useMemo(() => {
    const filtered = BENCHMARK_RESULTS.filter((fw) => {
      if (family === 'all') return true;
      if (family === 'Go' || family === 'Rust') return fw.language === family;
      return fw.language !== 'Go' && fw.language !== 'Rust';
    }).map((fw) => {
      const stage = getStage(fw, selectedVus);
      return {
        fw,
        stage,
        value: getMetricValue(stage, metric),
      };
    });

    filtered.sort((a, b) =>
      metricMeta.higherIsBetter ? b.value - a.value : a.value - b.value,
    );
    return filtered;
  }, [family, metric, metricMeta.higherIsBetter, selectedVus]);

  const barOption = useMemo<EChartsOption>(() => {
    // Reverse for horizontal bar chart so top-ranked appears at the top
    const ordered = [...rows].reverse();
    const categories = ordered.map((r) => `${r.fw.label}`);
    const data = ordered.map((r) => {
      const isBourbon = r.fw.id === 'bourbon' || r.fw.id === 'bourbon-fasthttp';
      const isFocused = variant === 'full' && r.fw.id === selectedSeriesId;
      return {
        value: r.value,
        frameworkId: r.fw.id,
        itemStyle: {
          color: isBourbon
            ? isDark
              ? '#f59e0b'
              : '#d97706'
            : r.fw.accent,
          opacity: isBourbon || isFocused ? 1 : 0.78,
          borderRadius: [0, 4, 4, 0],
          borderColor: isFocused && !isBourbon ? textColor : 'transparent',
          borderWidth: isFocused && !isBourbon ? 1.5 : 0,
        },
        meta: r,
      };
    });

    return {
      animationDuration: 350,
      backgroundColor: 'transparent',
      grid: {
        top: 12,
        right: 92,
        bottom: 12,
        left: 12,
        containLabel: true,
      },
      tooltip: {
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
        backgroundColor: tooltipBg,
        borderColor: tooltipBorder,
        borderWidth: 1,
        textStyle: { color: textColor, fontSize: 12, fontFamily: 'Geist Variable, sans-serif' },
        formatter: (params: unknown) => {
          const item = Array.isArray(params) ? params[0] : params;
          const datum = (item as { data?: { meta?: (typeof rows)[number] } })?.data;
          const m = datum?.meta;
          if (!m) return '';
          return [
            `<div style="font-weight:600;margin-bottom:4px;">${m.fw.label} <span style="font-weight:400;color:${mutedColor}">(${m.fw.engine})</span></div>`,
            `<div style="font-family:monospace;font-size:11px;line-height:1.6;">`,
            `RPS: <b>${m.stage.rps.toLocaleString('en-US')}</b> req/s<br/>`,
            `p50 / p95: <b>${m.stage.p50Ms.toFixed(2)} ms</b> / <b>${m.stage.p95Ms.toFixed(2)} ms</b><br/>`,
            `Peak RAM: <b>${m.stage.peakMemMb.toFixed(1)} MB</b> · CPU: <b>${m.stage.peakCpuPct.toFixed(1)}%</b><br/>`,
            `Errors: <b>${m.stage.errorRatePct.toFixed(2)}%</b> (${selectedVus} VUs)`,
            `</div>`,
          ].join('');
        },
      },
      xAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: gridColor, type: 'dashed' } },
        axisLabel: {
          color: mutedColor,
          fontSize: 11,
          formatter: (v: number) =>
            metric === 'rps' && v >= 1000 ? `${(v / 1000).toFixed(0)}k` : `${v}`,
        },
      },
      yAxis: {
        type: 'category',
        data: categories,
        axisLine: { lineStyle: { color: gridColor } },
        axisTick: { show: false },
        axisLabel: {
          color: textColor,
          fontSize: 12,
          fontWeight: 500,
        },
      },
      series: [
        {
          name: metricMeta.label,
          type: 'bar',
          barMaxWidth: 20,
          data,
          label: {
            show: true,
            position: 'right',
            color: textColor,
            fontFamily: 'Geist Mono Variable, monospace',
            fontSize: 11,
            formatter: (params: { data?: unknown }) => {
              const d = params.data as { value?: number; meta?: (typeof rows)[number] } | undefined;
              const val = Number(d?.value ?? 0);
              const errBadge =
                d?.meta && (d.meta.stage.crashed || d.meta.stage.errorRatePct > 5)
                  ? ` (${d.meta.stage.errorRatePct.toFixed(0)}% err)`
                  : '';
              return `${formatMetric(val, metric)} ${metricMeta.unit}${errBadge}`;
            },
          },
        },
      ],
    };
  }, [
    gridColor,
    isDark,
    metric,
    metricMeta.label,
    metricMeta.unit,
    mutedColor,
    rows,
    selectedSeriesId,
    selectedVus,
    textColor,
    tooltipBg,
    tooltipBorder,
    variant,
  ]);

  const timeSeriesOption = useMemo<EChartsOption>(() => {
    const visibleFws = rows.map((r) => r.fw);
    const maxSec = Math.max(
      1,
      ...visibleFws.flatMap((fw) => fw.timeseries.map((s) => Math.round(s.tSec))),
    );
    const xSeconds = Array.from({ length: maxSec }, (_, i) => i + 1);

    const series = visibleFws.map((fw) => {
      const bySec = new Map<number, BenchmarkSample>();
      fw.timeseries.forEach((pt) => {
        bySec.set(Math.max(1, Math.round(pt.tSec)), pt);
      });
      const isHighlighted = fw.id === selectedSeriesId || fw.id === 'bourbon' || fw.id === 'bourbon-fasthttp';
      return {
        name: fw.label,
        type: 'line' as const,
        smooth: 0.25,
        showSymbol: false,
        lineStyle: {
          width: isHighlighted ? 2.6 : 1.5,
          opacity: isHighlighted ? 1 : 0.72,
        },
        itemStyle: {
          color: fw.id === 'bourbon' ? (isDark ? '#f59e0b' : '#d97706') : fw.accent,
        },
        emphasis: { focus: 'series' as const },
        data: xSeconds.map((sec) => bySec.get(sec)?.[seriesMetric] ?? null),
      };
    });

    const selectedMap: Record<string, boolean> = {};
    visibleFws.forEach((fw) => {
      selectedMap[fw.label] =
        fw.id === 'bourbon' || fw.id === 'bourbon-fasthttp' ||
        fw.id === 'fiber' ||
        fw.id === 'gin' ||
        fw.id === 'axum' ||
        fw.id === 'express' ||
        fw.id === selectedSeriesId;
    });

    return {
      animationDuration: 300,
      backgroundColor: 'transparent',
      tooltip: {
        trigger: 'axis',
        backgroundColor: tooltipBg,
        borderColor: tooltipBorder,
        borderWidth: 1,
        textStyle: { color: textColor, fontSize: 11, fontFamily: 'Geist Mono Variable, monospace' },
        valueFormatter: (val) =>
          val === null || val === undefined ? 'stopped' : `${val} ${seriesMetricMeta.unit}`,
      },
      legend: {
        type: 'scroll',
        top: 0,
        selected: selectedMap,
        textStyle: { color: mutedColor, fontSize: 11 },
        pageTextStyle: { color: mutedColor },
      },
      grid: {
        top: 38,
        left: 16,
        right: 20,
        bottom: 52,
        containLabel: true,
      },
      xAxis: {
        type: 'category',
        data: xSeconds.map((s) => `${s}s`),
        axisLine: { lineStyle: { color: gridColor } },
        axisLabel: { color: mutedColor, fontSize: 11 },
      },
      yAxis: {
        type: 'value',
        splitLine: { lineStyle: { color: gridColor, type: 'dashed' } },
        axisLabel: {
          color: mutedColor,
          fontSize: 11,
          formatter: (v: number) =>
            seriesMetric === 'rps' && v >= 1000 ? `${(v / 1000).toFixed(0)}k` : `${v}`,
        },
      },
      dataZoom: [
        { type: 'inside', start: 0, end: 100 },
        {
          type: 'slider',
          height: 18,
          bottom: 8,
          borderColor: gridColor,
          textStyle: { color: mutedColor, fontSize: 10 },
        },
      ],
      series,
    };
  }, [
    gridColor,
    isDark,
    mutedColor,
    rows,
    selectedSeriesId,
    seriesMetric,
    seriesMetricMeta.unit,
    textColor,
    tooltipBg,
    tooltipBorder,
  ]);

  const inspectedFramework = useMemo(
    () => BENCHMARK_RESULTS.find((f) => f.id === selectedSeriesId) ?? BENCHMARK_RESULTS[0],
    [selectedSeriesId],
  );

  const bourbonRow = rows.find((r) => r.fw.id === 'bourbon-fasthttp') ?? rows.find((r) => r.fw.id === 'bourbon');
  const expressRow = rows.find((r) => r.fw.id === 'express');

  function handleBarClick(params: ECElementEvent) {
    const datum = params.data as { frameworkId?: string } | undefined;
    if (datum?.frameworkId) {
      setSelectedSeriesId(datum.frameworkId);
    }
  }

  return (
    <div className="not-prose flex flex-col gap-6">
      <div className="flex flex-col border-t border-b border-border py-5">
        <div className="flex flex-col gap-4 pb-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex flex-col gap-1">
            <div className="flex items-center gap-2">
              <RiCpuLine className="size-4 text-amber-600 dark:text-amber-400" aria-hidden="true" />
              <h3 className="text-sm font-semibold tracking-tight text-foreground">
                Isolated Container Swarm Benchmark ({BENCHMARK_ENV.cpuLimit}, {BENCHMARK_ENV.memoryLimit})
              </h3>
            </div>
            <p className="text-xs text-muted-foreground">
              {metricMeta.description} · Endpoint{' '}
              <code className="rounded bg-muted px-1 py-0.5 font-mono text-[11px]">
                {BENCHMARK_ENV.endpoint}
              </code>
            </p>
          </div>

          {variant === 'spotlight' ? (
            <Link
              href="/docs/benchmarks"
              className="inline-flex w-fit items-center gap-1 rounded-md border border-border bg-background px-3 py-1.5 text-xs font-medium text-foreground no-underline transition-colors hover:bg-muted"
            >
              <span>Full telemetry</span>
              <RiArrowRightUpLine className="size-3.5" aria-hidden="true" />
            </Link>
          ) : null}
        </div>

        <div className="flex flex-col gap-3 border-t border-b border-border py-3 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
          <div role="tablist" aria-label="Benchmark metric" className="flex flex-wrap items-center gap-1">
            {METRICS.map((item) => {
              const active = item.id === metric;
              return (
                <button
                  key={item.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setMetric(item.id)}
                  className={clsx(
                    'inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors',
                    active
                      ? 'bg-primary text-primary-foreground'
                      : 'border border-border bg-background text-muted-foreground hover:text-foreground',
                  )}
                >
                  <item.Icon className="size-3.5" aria-hidden="true" />
                  <span>{item.label}</span>
                </button>
              );
            })}
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <div className="flex items-center gap-1" role="group" aria-label="Runtime filter">
              {([
                { id: 'all', label: 'All' },
                { id: 'Go', label: 'Go' },
                { id: 'Rust', label: 'Rust' },
                { id: 'other', label: 'JS/JVM/Py/PHP' },
              ] as const).map((item) => {
                const active = family === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setFamily(item.id)}
                    className={clsx(
                      'cursor-pointer rounded-md px-2 py-1 text-xs font-medium transition-colors',
                      active
                        ? 'bg-muted text-foreground ring-1 ring-border'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {item.label}
                  </button>
                );
              })}
            </div>

            <div className="flex items-center gap-1" role="group" aria-label="Virtual user concurrency">
              <span className="mr-1 font-mono text-[11px] text-muted-foreground">VUs:</span>
              {BENCHMARK_ENV.stages.map((vus) => {
                const active = selectedVus === vus;
                return (
                  <button
                    key={vus}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setSelectedVus(vus)}
                    className={clsx(
                      'cursor-pointer rounded px-2 py-1 font-mono text-[11px] font-medium transition-colors',
                      active
                        ? 'bg-amber-600 text-white dark:bg-amber-500 dark:text-zinc-950'
                        : 'bg-muted/70 text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {vus}
                  </button>
                );
              })}
            </div>
          </div>
        </div>

        <div className="pt-4">
          <EChart
            option={barOption}
            height={Math.max(220, rows.length * 36 + 32)}
            ariaLabel={`Apache ECharts comparison of ${metricMeta.label} at ${selectedVus} virtual users`}
            onItemClick={variant === 'full' ? handleBarClick : undefined}
          />

          {bourbonRow && expressRow ? (
            <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3 text-xs text-muted-foreground">
              <span>
                At <strong className="font-mono text-foreground">{selectedVus} VUs</strong>: {bourbonRow.fw.label} delivers{' '}
                <strong className="font-mono text-foreground">{bourbonRow.stage.rps.toLocaleString('en-US')} RPS</strong>{' '}
                at <strong className="font-mono text-foreground">{bourbonRow.stage.p50Ms.toFixed(2)} ms</strong> p50 and{' '}
                <strong className="font-mono text-foreground">{bourbonRow.stage.peakMemMb.toFixed(1)} MB</strong> RAM (
                {(bourbonRow.stage.rps / Math.max(1, expressRow.stage.rps)).toFixed(1)}x Express throughput).
              </span>
              <span className="font-mono text-[11px]">Zero manual tuning · Click bars/legend to explore</span>
            </div>
          ) : null}
        </div>
      </div>

      {variant === 'full' ? (
        <div className="mt-4 flex flex-col gap-10 border-t border-border pt-8">
          <section className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2">
                <RiPulseLine className="size-4 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                <div>
                  <h4 className="text-sm font-semibold text-foreground">
                    1-Second Telemetry Replay (50 → 1,500 VUs)
                  </h4>
                  <p className="text-xs text-muted-foreground">
                    Click legend items to compare runtimes; drag bottom zoom bar to inspect load steps. Highlighted:{' '}
                    <span className="font-medium text-foreground">{inspectedFramework.label}</span>.
                  </p>
                </div>
              </div>

              <div role="tablist" aria-label="Time-series telemetry metric" className="flex items-center gap-1">
                {SERIES_METRICS.map((item) => {
                  const active = item.id === seriesMetric;
                  return (
                    <button
                      key={item.id}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => setSeriesMetric(item.id)}
                      className={clsx(
                        'cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium transition-colors',
                        active
                          ? 'bg-primary text-primary-foreground'
                          : 'border border-border bg-background text-muted-foreground hover:text-foreground',
                      )}
                    >
                      {item.label}
                    </button>
                  );
                })}
              </div>
            </div>

            <EChart
              option={timeSeriesOption}
              height={340}
              ariaLabel="Interactive Apache ECharts multi-series time-series benchmark chart"
            />
          </section>

          <section className="flex flex-col gap-3 border-t border-border pt-8">
            <h4 className="text-sm font-semibold text-foreground">
              Stage Breakdown Matrix ({selectedVus} Concurrent Virtual Users)
            </h4>
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-border bg-muted/40 text-muted-foreground">
                    <th className="px-4 py-2.5 font-medium">Framework</th>
                    <th className="px-4 py-2.5 font-medium">Runtime</th>
                    <th className="px-4 py-2.5 text-right font-medium">RPS</th>
                    <th className="px-4 py-2.5 text-right font-medium">p50</th>
                    <th className="px-4 py-2.5 text-right font-medium">p95</th>
                    <th className="px-4 py-2.5 text-right font-medium">RAM</th>
                    <th className="px-4 py-2.5 text-right font-medium">Error %</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border font-mono tabular-nums">
                  {rows.map(({ fw, stage }) => (
                    <tr
                      key={fw.id}
                      onClick={() => setSelectedSeriesId(fw.id)}
                      className={clsx(
                        'cursor-pointer transition-colors hover:bg-muted/30',
                        (fw.id === 'bourbon' || fw.id === 'bourbon-fasthttp') && 'bg-amber-500/6',
                        fw.id === selectedSeriesId && fw.id !== 'bourbon' && fw.id !== 'bourbon-fasthttp' && 'bg-muted/40',
                      )}
                    >
                      <td className="px-4 py-2.5 font-sans font-medium text-foreground">
                        {fw.label}
                      </td>
                      <td className="px-4 py-2.5 font-sans text-muted-foreground">
                        {fw.language}
                      </td>
                      <td className="px-4 py-2.5 text-right">{stage.rps.toLocaleString('en-US')}</td>
                      <td className="px-4 py-2.5 text-right">{stage.p50Ms.toFixed(2)} ms</td>
                      <td className="px-4 py-2.5 text-right">{stage.p95Ms.toFixed(2)} ms</td>
                      <td className="px-4 py-2.5 text-right">{stage.peakMemMb.toFixed(1)} MB</td>
                      <td
                        className={clsx(
                          'px-4 py-2.5 text-right',
                          stage.errorRatePct > 0 ? 'text-destructive' : 'text-muted-foreground',
                        )}
                      >
                        {stage.errorRatePct.toFixed(2)}%
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        </div>
      ) : null}
    </div>
  );
}
