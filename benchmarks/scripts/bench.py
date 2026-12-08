#!/usr/bin/env python3
"""Sequential isolated container benchmark runner with 1s CPU/RAM telemetry."""

from __future__ import annotations

import argparse
import json
import os
import re
import signal
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any

try:
    from visualize import generate_all
except ImportError:
    generate_all = None

ROOT_DIR = Path(__file__).resolve().parents[2]
BENCH_DIR = Path(__file__).resolve().parents[1]
RUNNER_DIR = BENCH_DIR / "runner"
DEFAULT_FRAMEWORKS = [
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
CONTAINER_PORT = 8080
HOST_PORT = 18080
HOST_URL = f"http://127.0.0.1:{HOST_PORT}/api/user"


def parse_mem_mb(raw: str) -> float:
    """Extracts used memory in MiB from `docker stats` MemUsage string."""
    used = raw.split("/")[0].strip()
    match = re.match(r"^([0-9]+(?:\.[0-9]+)?)\s*([a-zA-Z]+)$", used)
    if not match:
        return 0.0
    val = float(match.group(1))
    unit = match.group(2).lower()
    factors = {
        "b": 1.0 / (1024 * 1024),
        "kb": 1000.0 / (1024 * 1024),
        "kib": 1.0 / 1024.0,
        "mb": 1000.0 * 1000.0 / (1024 * 1024),
        "mib": 1.0,
        "gb": 1000.0 * 1000.0 * 1000.0 / (1024 * 1024),
        "gib": 1024.0,
    }
    return round(val * factors.get(unit, 1.0), 2)


def sample_docker_container(container_name: str) -> dict[str, Any]:
    """Captures instantaneous CPU%, RAM MB, and OOM/exit state for a container."""
    sample: dict[str, Any] = {
        "cpu_pct": 0.0,
        "mem_mb": 0.0,
        "mem_pct": 0.0,
        "running": False,
        "oom_killed": False,
        "exit_code": 0,
    }

    inspect = subprocess.run(
        [
            "docker",
            "inspect",
            "--format",
            "{{.State.Running}}|{{.State.OOMKilled}}|{{.State.ExitCode}}",
            container_name,
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    if inspect.returncode == 0 and "|" in inspect.stdout:
        running, oom, code = inspect.stdout.strip().split("|", 2)
        sample["running"] = running.lower() == "true"
        sample["oom_killed"] = oom.lower() == "true"
        try:
            sample["exit_code"] = int(code)
        except ValueError:
            sample["exit_code"] = 0

    if not sample["running"]:
        return sample

    stats = subprocess.run(
        [
            "docker",
            "stats",
            "--no-stream",
            "--format",
            "{{.CPUPerc}}|{{.MemUsage}}|{{.MemPerc}}",
            container_name,
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    if stats.returncode == 0 and "|" in stats.stdout:
        cpu_raw, mem_raw, mem_pct_raw = stats.stdout.strip().split("|", 2)
        try:
            sample["cpu_pct"] = round(float(cpu_raw.strip().rstrip("%")), 2)
        except ValueError:
            pass
        sample["mem_mb"] = parse_mem_mb(mem_raw)
        try:
            sample["mem_pct"] = round(float(mem_pct_raw.strip().rstrip("%")), 2)
        except ValueError:
            pass

    return sample


class ContainerTelemetryMonitor:
    """Polls Docker CPU/RAM metrics every second throughout container runtime."""

    def __init__(self, container_name: str, interval_sec: float = 1.0) -> None:
        self.container_name = container_name
        self.interval_sec = interval_sec
        self._stop = threading.Event()
        self._start = time.monotonic()
        self._lock = threading.Lock()
        self.samples: list[dict[str, Any]] = []
        self._thread = threading.Thread(target=self._run, daemon=True)

    def start(self) -> None:
        self._start = time.monotonic()
        self._thread.start()

    def stop(self) -> list[dict[str, Any]]:
        self._stop.set()
        self._thread.join(timeout=3.0)
        with self._lock:
            return list(self.samples)

    def _run(self) -> None:
        while not self._stop.is_set():
            snap = sample_docker_container(self.container_name)
            snap["ts_sec"] = round(time.monotonic() - self._start, 2)
            with self._lock:
                self.samples.append(snap)
            self._stop.wait(self.interval_sec)


def ensure_rust_runner() -> Path:
    """Builds the Rust Tokio swarm worker binary if missing."""
    binary = RUNNER_DIR / "target" / "release" / "bench-runner"
    if os.name == "nt":
        binary = binary.with_suffix(".exe")
    if binary.exists():
        return binary
    print("[setup] Building Rust swarm load runner...")
    if shutil_which("cargo"):
        subprocess.run(["cargo", "build", "--release"], cwd=RUNNER_DIR, check=True)
    else:
        subprocess.run(
            [
                "docker", "run", "--rm",
                "-v", f"{RUNNER_DIR}:/app",
                "-w", "/app",
                "rust:1-bookworm",
                "cargo", "build", "--release",
            ],
            check=True,
        )
    if not binary.exists():
        raise RuntimeError(f"Rust binary not found at {binary}")
    return binary


def shutil_which(cmd: str) -> str | None:
    import shutil
    return shutil.which(cmd)


def cleanup_containers(names: list[str]) -> None:
    """Force-removes any benchmark containers to ensure isolation."""
    for name in names:
        subprocess.run(["docker", "rm", "-f", name], capture_output=True, check=False)


def build_image(framework: str) -> str:
    """Builds Docker image for one framework cleanly."""
    tag = f"bourbon-bench-{framework}:latest"
    app_dir = BENCH_DIR / "apps" / framework
    dockerfile = app_dir / "Dockerfile"
    print(f"\n[{framework}] Building Docker image ({tag})...")
    if framework in ("bourbon", "bourbon-fasthttp"):
        subprocess.run(
            ["docker", "build", "-f", str(dockerfile), "-t", tag, "."],
            cwd=ROOT_DIR,
            check=True,
        )
    else:
        subprocess.run(
            ["docker", "build", "-t", tag, "."],
            cwd=app_dir,
            check=True,
        )
    return tag


def wait_until_ready(url: str, timeout_sec: float = 60.0) -> None:
    """Polls target endpoint until HTTP 200 JSON payload arrives."""
    deadline = time.monotonic() + timeout_sec
    last_err: Exception | None = None
    while time.monotonic() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=2.0) as resp:
                if resp.status == 200:
                    return
        except (urllib.error.URLError, TimeoutError, ConnectionError) as exc:
            last_err = exc
        time.sleep(0.5)
    raise RuntimeError(f"Service at {url} did not become ready within {timeout_sec}s: {last_err}")


def merge_telemetry(ticks: list[dict[str, Any]], container_samples: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Attaches nearest container CPU/RAM sample to each 1s swarm tick."""
    if not container_samples:
        for t in ticks:
            t.setdefault("cpu_pct", 0.0)
            t.setdefault("mem_mb", 0.0)
        return ticks

    for tick in ticks:
        t_sec = float(tick.get("ts_sec", 0.0))
        nearest = min(container_samples, key=lambda s: abs(float(s["ts_sec"]) - t_sec))
        tick["cpu_pct"] = nearest.get("cpu_pct", 0.0)
        tick["mem_mb"] = nearest.get("mem_mb", 0.0)
    return ticks


def enrich_stages(
    stages: list[dict[str, Any]],
    ticks: list[dict[str, Any]],
) -> list[dict[str, Any]]:
    """Computes average and peak CPU% and RAM MB per VU stage from merged ticks."""
    for stage in stages:
        vus = stage["stage_vus"]
        matched = [t for t in ticks if t.get("stage_vus") == vus]
        if matched:
            cpus = [float(t.get("cpu_pct", 0.0)) for t in matched]
            mems = [float(t.get("mem_mb", 0.0)) for t in matched]
            stage["avg_cpu_pct"] = round(sum(cpus) / len(cpus), 2)
            stage["peak_cpu_pct"] = round(max(cpus), 2)
            stage["avg_mem_mb"] = round(sum(mems) / len(mems), 2)
            stage["peak_mem_mb"] = round(max(mems), 2)
        else:
            stage["avg_cpu_pct"] = 0.0
            stage["peak_cpu_pct"] = 0.0
            stage["avg_mem_mb"] = 0.0
            stage["peak_mem_mb"] = 0.0
    return stages


def run_single_framework(
    framework: str,
    runner_bin: Path,
    stages: str,
    stage_secs: int,
    crash_err_rate: float,
    knee_ms: float,
    results_dir: Path,
) -> dict[str, Any]:
    """Builds, boots, monitors, benchmarks, and tears down a single framework container."""
    container_name = f"bench-{framework}"
    cleanup_containers([container_name])
    tag = build_image(framework)

    monitor = ContainerTelemetryMonitor(container_name, interval_sec=1.0)
    ticks: list[dict[str, Any]] = []
    stage_rows: list[dict[str, Any]] = []
    summary_row: dict[str, Any] = {}
    final_inspect: dict[str, Any] = {"oom_killed": False, "exit_code": 0}

    try:
        print(f"[{framework}] Starting isolated container (1 CPU, 512MB RAM)...")
        subprocess.run(
            [
                "docker",
                "run",
                "-d",
                "--name",
                container_name,
                "--cpus=1.0",
                "--memory=512m",
                "--memory-swap=512m",
                "-p",
                f"{HOST_PORT}:{CONTAINER_PORT}",
                tag,
            ],
            check=True,
            capture_output=True,
            text=True,
        )

        wait_until_ready(HOST_URL, timeout_sec=60.0)
        monitor.start()

        print(f"[{framework}] Launching Rust user swarm ({stages})...")
        cmd = [
            str(runner_bin),
            "--url",
            HOST_URL,
            "--stages",
            stages,
            "--stage-secs",
            str(stage_secs),
            "--crash-error-rate",
            str(crash_err_rate),
            "--knee-ms",
            str(knee_ms),
        ]
        proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        assert proc.stdout is not None
        for line in proc.stdout:
            line = line.strip()
            if not line:
                continue
            try:
                evt = json.loads(line)
            except json.JSONDecodeError:
                print(f"[{framework}][runner] {line}")
                continue
            kind = evt.get("type")
            if kind == "tick":
                ticks.append(evt)
            elif kind == "stage":
                stage_rows.append(evt)
                print(
                    f"[{framework}] VUs={evt['stage_vus']:>5} | RPS={evt['rps']:>9.1f} | "
                    f"p95={evt['p95_ms']:>7.2f}ms | err={evt['error_rate']*100:>5.1f}% | "
                    f"crashed={evt['crashed']}"
                )
            elif kind == "summary":
                summary_row = evt
        proc.wait()
    finally:
        container_samples = monitor.stop()
        final_inspect = sample_docker_container(container_name)
        cleanup_containers([container_name])

    merged_ticks = merge_telemetry(ticks, container_samples)
    enriched_stages = enrich_stages(stage_rows, merged_ticks)

    peak_cpu = max((float(s.get("cpu_pct", 0.0)) for s in container_samples), default=0.0)
    peak_mem = max((float(s.get("mem_mb", 0.0)) for s in container_samples), default=0.0)

    result = {
        "framework": framework,
        "limits": {"cpus": 1.0, "memory_gb": 4.0},
        "peak_rps": summary_row.get("peak_rps", 0.0),
        "latency_knee_vus": summary_row.get("latency_knee_vus"),
        "crash_vus": summary_row.get("crash_vus"),
        "peak_cpu_pct": round(peak_cpu, 2),
        "peak_mem_mb": round(peak_mem, 2),
        "oom_killed": final_inspect.get("oom_killed", False),
        "exit_code": final_inspect.get("exit_code", 0),
        "stages": enriched_stages,
        "timeseries": merged_ticks,
    }

    out_path = results_dir / f"{framework}.json"
    out_path.write_text(json.dumps(result, indent=2), encoding="utf-8")
    print(f"[{framework}] Saved telemetry -> {out_path}")
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description="Run isolated 1 CPU / 512MB framework swarm benchmarks sequentially.")
    parser.add_argument("--frameworks", default=",".join(DEFAULT_FRAMEWORKS), help="Comma-separated framework names")
    parser.add_argument("--stages", default="50,100,250,500,1000,1500,2000,3000,5000", help="Virtual user concurrency stages")
    parser.add_argument("--stage-secs", type=int, default=15, help="Duration of each concurrency stage in seconds")
    parser.add_argument("--crash-error-rate", type=float, default=0.25, help="Error threshold (0..1) marking saturation/crash")
    parser.add_argument("--knee-ms", type=float, default=200.0, help="p95 latency ms marking latency knee")
    parser.add_argument("--cooldown", type=int, default=5, help="Cooldown seconds between containers")
    parser.add_argument("--results-dir", default=str(BENCH_DIR / "results"), help="Output directory for JSON and visuals")
    args = parser.parse_args()

    frameworks = [f.strip() for f in args.frameworks.split(",") if f.strip()]
    results_dir = Path(args.results_dir)
    results_dir.mkdir(parents=True, exist_ok=True)

    def handle_sig(_signum: int, _frame: Any) -> None:
        cleanup_containers([f"bench-{fw}" for fw in frameworks])
        sys.exit(130)

    signal.signal(signal.SIGINT, handle_sig)
    signal.signal(signal.SIGTERM, handle_sig)

    cleanup_containers([f"bench-{fw}" for fw in frameworks])
    runner_bin = ensure_rust_runner()

    for idx, fw in enumerate(frameworks):
        run_single_framework(
            framework=fw,
            runner_bin=runner_bin,
            stages=args.stages,
            stage_secs=args.stage_secs,
            crash_err_rate=args.crash_error_rate,
            knee_ms=args.knee_ms,
            results_dir=results_dir,
        )
        if idx < len(frameworks) - 1 and args.cooldown > 0:
            print(f"[cooldown] Waiting {args.cooldown}s before launching next framework...")
            time.sleep(args.cooldown)

    if generate_all is not None:
        generate_all(results_dir)
    else:
        print("[warn] matplotlib/pillow/plotly not installed; skipping chart generation (run visualize.py locally).")
    print(f"\nBenchmark suite complete! Artifacts written to {results_dir}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
