# Bourbon Cross-Framework Swarm Benchmark Suite

Benchmarks **Bourbon**, **Go Gin**, **Go Fiber**, **Axum**, **Laravel Go**, **Laravel Rust**, **Spring Boot**, **Express**, **Django**, and **Laravel** sequentially under strictly capped **`1 vCPU` (`--cpus=1.0`) and `512 MB RAM` (`--memory=512m`)** containers serving an identical read-only JSON endpoint (`GET /api/user`) with zero manual performance tuning.

## Architecture

1. **Sequential Python Orchestrator ([scripts/bench.py](scripts/bench.py)):**
   - Builds and starts **strictly one container at a time**, waits for `/api/user` readiness, monitors **1-second CPU% & RAM MB** (`docker stats` + `docker inspect`), cools down 5s between apps, and cleans up every container cleanly.
2. **Rust Async Swarm Worker ([runner/src/main.rs](runner/src/main.rs)):**
   - Compiled Cargo + Tokio HTTP/1.1 keep-alive load generator spawning concurrent virtual users across stages (`50 -> 100 -> 250 -> 500 -> 1000 -> 1500 -> 2000 -> 3000 -> 5000`) while emitting live 1-second NDJSON telemetry ticks and detecting latency knees and crashes.
3. **Standardized Visualizer ([scripts/visualize.py](scripts/visualize.py)):**
   - Produces `results/summary.md`, `results/metrics.csv`, `results/timeseries.csv`, `results/matrix.png` (multi-panel image matrix), `results/lifetime.gif` (animated runtime replay), and `results/dashboard.html` (interactive Plotly graphs).

## Prerequisites

- Docker (Docker Desktop, OrbStack, or Colima)
- Rust (`cargo` / `rustc`)
- Python 3.9+

## Usage

```bash
cd benchmarks
python3 -m venv .venv
.venv/bin/pip install -r requirements.txt
.venv/bin/python scripts/bench.py
```

Run a subset of frameworks or shorter stages:

```bash
.venv/bin/python scripts/bench.py --frameworks bourbon,gin,fiber --stages 50,250,500,1000 --stage-secs 10
```
