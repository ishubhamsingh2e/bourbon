/// Percentile latency summary in milliseconds.
#[derive(Debug, Clone, Default)]
pub struct LatencyStats {
    pub min_ms: f64,
    pub p50_ms: f64,
    pub p90_ms: f64,
    pub p95_ms: f64,
    pub p99_ms: f64,
    pub max_ms: f64,
}

/// Computes percentile statistics from latency samples measured in microseconds.
pub fn summarize_micros(samples: &mut [u64]) -> LatencyStats {
    if samples.is_empty() {
        return LatencyStats::default();
    }
    samples.sort_unstable();
    let last = samples.len() - 1;
    let at = |pct: f64| -> f64 {
        let idx = ((pct * last as f64).round() as usize).min(last);
        samples[idx] as f64 / 1000.0
    };
    LatencyStats {
        min_ms: samples[0] as f64 / 1000.0,
        p50_ms: at(0.50),
        p90_ms: at(0.90),
        p95_ms: at(0.95),
        p99_ms: at(0.99),
        max_ms: samples[last] as f64 / 1000.0,
    }
}

/// Escapes minimal JSON string characters cleanly without adding serde bloat.
pub fn escape_json(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for ch in s.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c => out.push(c),
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn computes_percentiles_accurately() {
        let mut raw: Vec<u64> = (1..=100).map(|v| v * 1000).collect();
        let stats = summarize_micros(&mut raw);
        assert_eq!(stats.min_ms, 1.0);
        assert_eq!(stats.max_ms, 100.0);
        assert!((stats.p50_ms - 50.0).abs() <= 1.0);
        assert!((stats.p95_ms - 95.0).abs() <= 1.0);
        assert!((stats.p99_ms - 99.0).abs() <= 1.0);
    }

    #[test]
    fn empty_samples_returns_zeros() {
        let mut raw = Vec::new();
        let stats = summarize_micros(&mut raw);
        assert_eq!(stats.p95_ms, 0.0);
        assert_eq!(stats.max_ms, 0.0);
    }
}
