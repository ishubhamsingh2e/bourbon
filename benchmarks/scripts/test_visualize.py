#!/usr/bin/env python3
"""Unit tests verifying standardized benchmark report, matrix PNG, GIF, and HTML outputs."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

from PIL import Image

sys.path.insert(0, str(Path(__file__).resolve().parent))
import bench
import visualize


def sample_framework_json(name: str, scale: float, crash_vu: int | None) -> dict:
    stages = []
    timeseries = []
    t = 1.0
    for vus in (50, 100, 250):
        crashed = crash_vu is not None and vus >= crash_vu
        rps = round(scale * (1000 if not crashed else 120), 2)
        p95 = round(5.0 / scale if not crashed else 420.0, 2)
        stages.append({
            "stage_vus": vus,
            "duration_sec": 3,
            "total_reqs": int(rps * 3),
            "ok": int(rps * 3),
            "err_http": 0 if not crashed else 80,
            "err_net": 0 if not crashed else 20,
            "error_rate": 0.0 if not crashed else 0.35,
            "rps": rps,
            "min_ms": 0.4,
            "p50_ms": p95 * 0.4,
            "p90_ms": p95 * 0.85,
            "p95_ms": p95,
            "p99_ms": p95 * 1.4,
            "max_ms": p95 * 2.0,
            "avg_cpu_pct": min(99.5, 25.0 + vus / 4.0),
            "peak_cpu_pct": min(100.0, 30.0 + vus / 3.0),
            "avg_mem_mb": round(30.0 / scale + vus * 0.1, 2),
            "peak_mem_mb": round(35.0 / scale + vus * 0.12, 2),
            "crashed": crashed,
        })
        for _ in range(3):
            timeseries.append({
                "ts_sec": t,
                "stage_vus": vus,
                "rps": int(rps),
                "ok": int(rps),
                "err_http": 0 if not crashed else 25,
                "err_net": 0 if not crashed else 5,
                "err_rate": 0.0 if not crashed else 0.35,
                "p50_ms": p95 * 0.4,
                "p95_ms": p95,
                "p99_ms": p95 * 1.4,
                "max_ms": p95 * 2.0,
                "cpu_pct": min(100.0, 25.0 + vus / 4.0),
                "mem_mb": round(30.0 / scale + vus * 0.1, 2),
            })
            t += 1.0
        if crashed:
            break

    return {
        "framework": name,
        "limits": {"cpus": 1.0, "memory_gb": 4.0},
        "peak_rps": max(s["rps"] for s in stages),
        "latency_knee_vus": crash_vu,
        "crash_vus": crash_vu,
        "peak_cpu_pct": max(s["peak_cpu_pct"] for s in stages),
        "peak_mem_mb": max(s["peak_mem_mb"] for s in stages),
        "oom_killed": False,
        "exit_code": 0,
        "stages": stages,
        "timeseries": timeseries,
    }


class VisualizeAndHelpersTest(unittest.TestCase):
    def test_parse_mem_mb(self) -> None:
        self.assertAlmostEqual(bench.parse_mem_mb("128MiB / 4GiB"), 128.0)
        self.assertAlmostEqual(bench.parse_mem_mb("1.5GiB / 4GiB"), 1536.0)
        self.assertAlmostEqual(bench.parse_mem_mb("512KiB / 4GiB"), 0.5)

    def test_generate_all_outputs(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            out_dir = Path(tmp)
            fixtures = [
                sample_framework_json("bourbon", 3.2, None),
                sample_framework_json("gin", 3.4, None),
                sample_framework_json("django", 0.3, 250),
            ]
            for fw in fixtures:
                (out_dir / f"{fw['framework']}.json").write_text(json.dumps(fw), encoding="utf-8")

            visualize.generate_all(out_dir)

            for fname in ("metrics.csv", "timeseries.csv", "summary.md", "matrix.png", "lifetime.gif", "dashboard.html"):
                target = out_dir / fname
                self.assertTrue(target.exists(), f"missing output {fname}")
                self.assertGreater(target.stat().st_size, 0)

            summary = (out_dir / "summary.md").read_text(encoding="utf-8")
            self.assertIn("Executive Comparison Matrix", summary)
            self.assertIn("bourbon", summary)
            self.assertIn("250", summary)

            with Image.open(out_dir / "matrix.png") as png:
                self.assertEqual(png.format, "PNG")

            with Image.open(out_dir / "lifetime.gif") as gif:
                self.assertEqual(gif.format, "GIF")
                self.assertTrue(getattr(gif, "is_animated", False))

            html = (out_dir / "dashboard.html").read_text(encoding="utf-8")
            self.assertIn("Plotly", html)


if __name__ == "__main__":
    unittest.main()
