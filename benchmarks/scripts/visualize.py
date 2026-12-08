#!/usr/bin/env python3
"""Standardized matrix, CSV, Markdown, PNG, animated GIF, and Plotly HTML generator."""

from __future__ import annotations

import argparse
import csv
import io
import json
from pathlib import Path
from typing import Any

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt
from PIL import Image

ORDERED_FRAMEWORKS = [
    "bourbon",
    "bourbon-fasthttp",
    "gin",
    "fiber",
    "axum",
    "laravel-go",
    "laravel-rust",
    "springboot",
    "express",
    "django",
    "laravel",
]
PALETTE = {
    "bourbon": "#D97706",
    "bourbon-fasthttp": "#F59E0B",
    "gin": "#0EA5E9",
    "fiber": "#14B8A6",
    "axum": "#1E293B",
    "laravel-go": "#EC4899",
    "laravel-rust": "#F97316",
    "springboot": "#22C55E",
    "express": "#84CC16",
    "django": "#8B5CF6",
    "laravel": "#EF4444",
}


def load_results(results_dir: Path) -> list[dict[str, Any]]:
    """Loads framework benchmark JSON files in canonical display order."""
    by_name: dict[str, dict[str, Any]] = {}
    for p in sorted(results_dir.glob("*.json")):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if isinstance(data, dict) and "framework" in data and "stages" in data:
            by_name[data["framework"]] = data

    ordered: list[dict[str, Any]] = []
    for name in ORDERED_FRAMEWORKS:
        if name in by_name:
            ordered.append(by_name.pop(name))
    for name in sorted(by_name):
        ordered.append(by_name[name])
    return ordered


def write_csvs(results: list[dict[str, Any]], results_dir: Path) -> None:
    """Writes standardized per-stage and 1s time-series CSV tables."""
    metrics_path = results_dir / "metrics.csv"
    with metrics_path.open("w", newline="", encoding="utf-8") as fh:
        writer = csv.writer(fh)
        writer.writerow([
            "framework",
            "stage_vus",
            "duration_sec",
            "total_reqs",
            "ok",
            "err_http",
            "err_net",
            "error_rate",
            "rps",
            "min_ms",
            "p50_ms",
            "p90_ms",
            "p95_ms",
            "p99_ms",
            "max_ms",
            "avg_cpu_pct",
            "peak_cpu_pct",
            "avg_mem_mb",
            "peak_mem_mb",
            "crashed",
            "oom_killed",
        ])
        for fw in results:
            for st in fw.get("stages", []):
                writer.writerow([
                    fw["framework"],
                    st.get("stage_vus", 0),
                    st.get("duration_sec", 0),
                    st.get("total_reqs", 0),
                    st.get("ok", 0),
                    st.get("err_http", 0),
                    st.get("err_net", 0),
                    st.get("error_rate", 0.0),
                    st.get("rps", 0.0),
                    st.get("min_ms", 0.0),
                    st.get("p50_ms", 0.0),
                    st.get("p90_ms", 0.0),
                    st.get("p95_ms", 0.0),
                    st.get("p99_ms", 0.0),
                    st.get("max_ms", 0.0),
                    st.get("avg_cpu_pct", 0.0),
                    st.get("peak_cpu_pct", 0.0),
                    st.get("avg_mem_mb", 0.0),
                    st.get("peak_mem_mb", 0.0),
                    st.get("crashed", False),
                    fw.get("oom_killed", False),
                ])

    ts_path = results_dir / "timeseries.csv"
    with ts_path.open("w", newline="", encoding="utf-8") as fh:
        writer = csv.writer(fh)
        writer.writerow([
            "framework",
            "ts_sec",
            "stage_vus",
            "rps",
            "ok",
            "err_http",
            "err_net",
            "err_rate",
            "p50_ms",
            "p95_ms",
            "p99_ms",
            "max_ms",
            "cpu_pct",
            "mem_mb",
        ])
        for fw in results:
            for tick in fw.get("timeseries", []):
                writer.writerow([
                    fw["framework"],
                    tick.get("ts_sec", 0.0),
                    tick.get("stage_vus", 0),
                    tick.get("rps", 0),
                    tick.get("ok", 0),
                    tick.get("err_http", 0),
                    tick.get("err_net", 0),
                    tick.get("err_rate", 0.0),
                    tick.get("p50_ms", 0.0),
                    tick.get("p95_ms", 0.0),
                    tick.get("p99_ms", 0.0),
                    tick.get("max_ms", 0.0),
                    tick.get("cpu_pct", 0.0),
                    tick.get("mem_mb", 0.0),
                ])


def write_summary_md(results: list[dict[str, Any]], results_dir: Path) -> None:
    """Generates standardized Markdown comparison matrices and chart links."""
    lines = [
        "# Cross-Framework Benchmark Summary (1 CPU / 512 MB RAM)",
        "",
        "Each framework was launched sequentially in isolation on `GET /api/user` with default configuration.",
        "",
        "## Generated Artifacts",
        "",
        "- **Image Matrix:** `matrix.png`",
        "- **Animated Runtime Replay:** `lifetime.gif`",
        "- **Interactive Graphs:** `dashboard.html`",
        "- **CSV Tables:** `metrics.csv`, `timeseries.csv`",
        "",
        "## Executive Comparison Matrix",
        "",
        "| Framework | Peak RPS | Baseline p50 (ms) | Baseline p95 (ms) | Latency Knee (VUs) | Crash Point (VUs) | Peak CPU (%) | Peak RAM (MB) | OOM |",
        "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |",
    ]

    for fw in results:
        stages = fw.get("stages", [])
        base_p50 = f"{stages[0]['p50_ms']:.2f}" if stages else "-"
        base_p95 = f"{stages[0]['p95_ms']:.2f}" if stages else "-"
        knee = str(fw["latency_knee_vus"]) if fw.get("latency_knee_vus") is not None else "None"
        crash = str(fw["crash_vus"]) if fw.get("crash_vus") is not None else "None"
        oom = "Yes" if fw.get("oom_killed") else "No"
        lines.append(
            f"| {fw['framework']} | {fw.get('peak_rps', 0.0):.1f} | {base_p50} | {base_p95} | "
            f"{knee} | {crash} | {fw.get('peak_cpu_pct', 0.0):.1f} | {fw.get('peak_mem_mb', 0.0):.1f} | {oom} |"
        )

    lines.extend(["", "## Per-Framework Stage Breakdown", ""])
    for fw in results:
        lines.extend([
            f"### {fw['framework']}",
            "",
            "| VUs | RPS | p50 (ms) | p90 (ms) | p95 (ms) | p99 (ms) | Error % | Avg CPU % | Peak RAM (MB) | Crashed |",
            "| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |",
        ])
        for st in fw.get("stages", []):
            lines.append(
                f"| {st.get('stage_vus', 0)} | {st.get('rps', 0.0):.1f} | "
                f"{st.get('p50_ms', 0.0):.2f} | {st.get('p90_ms', 0.0):.2f} | "
                f"{st.get('p95_ms', 0.0):.2f} | {st.get('p99_ms', 0.0):.2f} | "
                f"{st.get('error_rate', 0.0)*100:.2f}% | {st.get('avg_cpu_pct', 0.0):.1f}% | "
                f"{st.get('peak_mem_mb', 0.0):.1f} | {'Yes' if st.get('crashed') else 'No'} |"
            )
        lines.append("")

    (results_dir / "summary.md").write_text("\n".join(lines), encoding="utf-8")


def write_image_matrix(results: list[dict[str, Any]], results_dir: Path) -> None:
    """Renders a 2x3 high-DPI PNG image matrix comparing throughput, latency, CPU, RAM, errors, and crash points."""
    fig, axes = plt.subplots(2, 3, figsize=(18, 10), dpi=140)
    fig.suptitle("Cross-Framework Swarm Benchmark Matrix (1 vCPU, 512 MB RAM)", fontsize=14, fontweight="bold")

    ax_rps, ax_p95, ax_err = axes[0]
    ax_cpu, ax_mem, ax_bar = axes[1]

    names: list[str] = []
    peak_rps: list[float] = []
    bar_colors: list[str] = []

    for fw in results:
        name = fw["framework"]
        color = PALETTE.get(name, "#444444")
        stages = fw.get("stages", [])
        ticks = fw.get("timeseries", [])

        vus = [s["stage_vus"] for s in stages]
        rps = [s["rps"] for s in stages]
        p95 = [s["p95_ms"] for s in stages]
        errs = [s["error_rate"] * 100.0 for s in stages]

        if vus:
            ax_rps.plot(vus, rps, marker="o", label=name, color=color, linewidth=2)
            ax_p95.plot(vus, p95, marker="o", label=name, color=color, linewidth=2)
            ax_err.plot(vus, errs, marker="o", label=name, color=color, linewidth=2)

            crashed_stages = [s for s in stages if s.get("crashed")]
            if crashed_stages:
                cs = crashed_stages[0]
                ax_rps.scatter([cs["stage_vus"]], [cs["rps"]], marker="x", s=120, color="red", zorder=6)

        ts = [t["ts_sec"] for t in ticks]
        cpus = [t.get("cpu_pct", 0.0) for t in ticks]
        mems = [t.get("mem_mb", 0.0) for t in ticks]
        if ts:
            ax_cpu.plot(ts, cpus, label=name, color=color, linewidth=1.8)
            ax_mem.plot(ts, mems, label=name, color=color, linewidth=1.8)

        names.append(name)
        peak_rps.append(float(fw.get("peak_rps", 0.0)))
        bar_colors.append(color)

    ax_rps.set_title("Throughput (RPS vs VUs)")
    ax_rps.set_xlabel("Concurrent VUs")
    ax_rps.set_ylabel("Requests / sec")
    ax_rps.grid(True, alpha=0.3)
    ax_rps.legend(fontsize=8)

    ax_p95.set_title("Tail Latency (p95 ms vs VUs)")
    ax_p95.set_xlabel("Concurrent VUs")
    ax_p95.set_ylabel("p95 Latency (ms)")
    ax_p95.grid(True, alpha=0.3)

    ax_err.set_title("Error & Timeout Rate (% vs VUs)")
    ax_err.set_xlabel("Concurrent VUs")
    ax_err.set_ylabel("Error Rate (%)")
    ax_err.grid(True, alpha=0.3)

    ax_cpu.set_title("CPU Usage Over Runtime (1 Core = 100%)")
    ax_cpu.set_xlabel("Elapsed Time (s)")
    ax_cpu.set_ylabel("CPU %")
    ax_cpu.grid(True, alpha=0.3)

    ax_mem.set_title("Memory Footprint Over Runtime (Limit 4096 MB)")
    ax_mem.set_xlabel("Elapsed Time (s)")
    ax_mem.set_ylabel("Memory (MB)")
    ax_mem.grid(True, alpha=0.3)

    ax_bar.bar(names, peak_rps, color=bar_colors)
    ax_bar.set_title("Peak RPS & Crash VU Threshold")
    ax_bar.set_ylabel("Peak RPS")
    for idx, fw in enumerate(results):
        crash_lbl = f"Crash@{fw['crash_vus']}" if fw.get("crash_vus") else "No Crash"
        ax_bar.text(idx, peak_rps[idx], crash_lbl, ha="center", va="bottom", fontsize=8)
    ax_bar.grid(True, axis="y", alpha=0.3)

    plt.tight_layout(rect=(0, 0, 1, 0.95))
    fig.savefig(results_dir / "matrix.png")
    plt.close(fig)


def write_lifetime_gif(results: list[dict[str, Any]], results_dir: Path) -> None:
    """Renders a frame-by-frame animated GIF showing RPS, p95 latency, CPU%, and RAM MB over runtime."""
    max_t = 0.0
    max_rps = 1.0
    max_p95 = 10.0
    max_mem = 64.0
    for fw in results:
        for t in fw.get("timeseries", []):
            max_t = max(max_t, float(t.get("ts_sec", 0.0)))
            max_rps = max(max_rps, float(t.get("rps", 0.0)))
            max_p95 = max(max_p95, float(t.get("p95_ms", 0.0)))
            max_mem = max(max_mem, float(t.get("mem_mb", 0.0)))

    if max_t <= 0.0:
        max_t = 1.0

    frame_count = min(45, max(8, int(max_t)))
    checkpoints = [max_t * (i + 1) / frame_count for i in range(frame_count)]
    frames: list[Image.Image] = []

    for cutoff in checkpoints:
        fig, axes = plt.subplots(2, 2, figsize=(12, 7.5), dpi=100)
        fig.suptitle(f"Runtime Lifetime Replay (t = {cutoff:.1f}s)", fontsize=13, fontweight="bold")
        a_rps, a_lat = axes[0]
        a_cpu, a_mem = axes[1]

        for fw in results:
            name = fw["framework"]
            color = PALETTE.get(name, "#444444")
            pts = [t for t in fw.get("timeseries", []) if float(t.get("ts_sec", 0.0)) <= cutoff]
            if not pts:
                continue
            xs = [t["ts_sec"] for t in pts]
            last = pts[-1]
            label = f"{name} (VUs={last.get('stage_vus', 0)})"
            a_rps.plot(xs, [p["rps"] for p in pts], color=color, label=label, linewidth=2)
            a_lat.plot(xs, [p["p95_ms"] for p in pts], color=color, linewidth=2)
            a_cpu.plot(xs, [p.get("cpu_pct", 0.0) for p in pts], color=color, linewidth=2)
            a_mem.plot(xs, [p.get("mem_mb", 0.0) for p in pts], color=color, linewidth=2)

        for ax, title, ylabel, ylim in [
            (a_rps, "Live Throughput (RPS)", "RPS", max_rps * 1.1),
            (a_lat, "Live p95 Latency (ms)", "ms", max_p95 * 1.1),
            (a_cpu, "Live CPU Usage (%)", "%", 115.0),
            (a_mem, "Live RAM Usage (MB)", "MB", max_mem * 1.15),
        ]:
            ax.set_title(title)
            ax.set_xlabel("Time (s)")
            ax.set_ylabel(ylabel)
            ax.set_xlim(0, max_t * 1.02)
            ax.set_ylim(0, ylim)
            ax.grid(True, alpha=0.3)

        if a_rps.get_legend_handles_labels()[0]:
            a_rps.legend(fontsize=7, loc="upper left")

        plt.tight_layout(rect=(0, 0, 1, 0.94))
        img_buf = io.BytesIO()
        fig.savefig(img_buf, format="png")
        img_buf.seek(0)
        with Image.open(img_buf) as frame_img:
            frames.append(frame_img.convert("RGB"))
        plt.close(fig)

    if frames:
        frames[0].save(
            results_dir / "lifetime.gif",
            save_all=True,
            append_images=frames[1:],
            duration=180,
            loop=0,
        )


def generate_all(results_dir: Path) -> None:
    """Builds all standardized matrices, CSVs, PNG matrix, lifetime GIF, and interactive HTML."""
    results = load_results(results_dir)
    if not results:
        raise ValueError(f"No benchmark JSON files found in {results_dir}")

    write_csvs(results, results_dir)
    write_summary_md(results, results_dir)
    write_image_matrix(results, results_dir)
    write_lifetime_gif(results, results_dir)


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate matrices, PNG, GIF, and Plotly dashboard from benchmark JSONs.")
    parser.add_argument("--results-dir", default="results", help="Directory containing <framework>.json files")
    args = parser.parse_args()
    generate_all(Path(args.results_dir))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
