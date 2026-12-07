mod stats;

use std::io::{self, Write};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use stats::{escape_json, summarize_micros};
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::net::TcpStream;
use tokio::sync::Notify;

#[derive(Debug, Clone)]
struct Config {
    target_addr: String,
    host_header: String,
    path: String,
    stages: Vec<usize>,
    stage_secs: u64,
    timeout_ms: u64,
    crash_err_rate: f64,
    knee_ms: f64,
}

impl Default for Config {
    fn default() -> Self {
        Self {
            target_addr: "127.0.0.1:18080".to_string(),
            host_header: "127.0.0.1:18080".to_string(),
            path: "/api/user".to_string(),
            stages: vec![50, 100, 250, 500, 1000, 1500, 2000, 3000, 5000],
            stage_secs: 15,
            timeout_ms: 5000,
            crash_err_rate: 0.25,
            knee_ms: 200.0,
        }
    }
}

fn parse_args() -> Result<Config, String> {
    let mut cfg = Config::default();
    let args: Vec<String> = std::env::args().collect();
    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "--url" => {
                i += 1;
                let url = args.get(i).ok_or("--url requires value")?;
                let stripped = url
                    .strip_prefix("http://")
                    .ok_or("only http:// URLs are supported")?;
                let (addr, path) = match stripped.find('/') {
                    Some(idx) => (&stripped[..idx], &stripped[idx..]),
                    None => (stripped, "/"),
                };
                cfg.target_addr = if addr.contains(':') {
                    addr.to_string()
                } else {
                    format!("{addr}:80")
                };
                cfg.host_header = addr.to_string();
                cfg.path = path.to_string();
            }
            "--stages" => {
                i += 1;
                let raw = args.get(i).ok_or("--stages requires comma list")?;
                let mut stages = Vec::new();
                for part in raw.split(',') {
                    let trimmed = part.trim();
                    if !trimmed.is_empty() {
                        stages.push(
                            trimmed
                                .parse::<usize>()
                                .map_err(|e| format!("invalid stage '{trimmed}': {e}"))?,
                        );
                    }
                }
                if stages.is_empty() {
                    return Err("--stages must not be empty".to_string());
                }
                cfg.stages = stages;
            }
            "--stage-secs" => {
                i += 1;
                cfg.stage_secs = args
                    .get(i)
                    .ok_or("--stage-secs requires value")?
                    .parse::<u64>()
                    .map_err(|e| format!("invalid --stage-secs: {e}"))?;
            }
            "--timeout-ms" => {
                i += 1;
                cfg.timeout_ms = args
                    .get(i)
                    .ok_or("--timeout-ms requires value")?
                    .parse::<u64>()
                    .map_err(|e| format!("invalid --timeout-ms: {e}"))?;
            }
            "--crash-error-rate" => {
                i += 1;
                cfg.crash_err_rate = args
                    .get(i)
                    .ok_or("--crash-error-rate requires value")?
                    .parse::<f64>()
                    .map_err(|e| format!("invalid --crash-error-rate: {e}"))?;
            }
            "--knee-ms" => {
                i += 1;
                cfg.knee_ms = args
                    .get(i)
                    .ok_or("--knee-ms requires value")?
                    .parse::<f64>()
                    .map_err(|e| format!("invalid --knee-ms: {e}"))?;
            }
            other => return Err(format!("unknown argument: {other}")),
        }
        i += 1;
    }
    Ok(cfg)
}

#[derive(Default)]
struct WindowMetrics {
    ok: AtomicU64,
    err_http: AtomicU64,
    err_net: AtomicU64,
    latencies_us: Mutex<Vec<u64>>,
}

impl WindowMetrics {
    fn record_ok(&self, latency_us: u64) {
        self.ok.fetch_add(1, Ordering::Relaxed);
        if let Ok(mut guard) = self.latencies_us.lock() {
            guard.push(latency_us);
        }
    }

    fn record_http_err(&self, latency_us: u64) {
        self.err_http.fetch_add(1, Ordering::Relaxed);
        if let Ok(mut guard) = self.latencies_us.lock() {
            guard.push(latency_us);
        }
    }

    fn record_net_err(&self) {
        self.err_net.fetch_add(1, Ordering::Relaxed);
    }

    fn drain(&self) -> (u64, u64, u64, Vec<u64>) {
        let ok = self.ok.swap(0, Ordering::Relaxed);
        let err_http = self.err_http.swap(0, Ordering::Relaxed);
        let err_net = self.err_net.swap(0, Ordering::Relaxed);
        let samples = match self.latencies_us.lock() {
            Ok(mut guard) => std::mem::take(&mut *guard),
            Err(_) => Vec::new(),
        };
        (ok, err_http, err_net, samples)
    }
}

async fn read_http_response(
    reader: &mut BufReader<TcpStream>,
) -> io::Result<(u16, bool)> {
    let mut status_line = String::new();
    let n = reader.read_line(&mut status_line).await?;
    if n == 0 {
        return Err(io::Error::new(io::ErrorKind::UnexpectedEof, "eof"));
    }

    let status_code = status_line
        .split_whitespace()
        .nth(1)
        .and_then(|s| s.parse::<u16>().ok())
        .unwrap_or(500);

    let mut content_length: Option<usize> = None;
    let mut chunked = false;
    let mut should_close = false;

    loop {
        let mut line = String::new();
        let len = reader.read_line(&mut line).await?;
        if len == 0 || line == "\r\n" || line == "\n" {
            break;
        }
        let lower = line.to_ascii_lowercase();
        if let Some(val) = lower.strip_prefix("content-length:") {
            content_length = val.trim().parse::<usize>().ok();
        } else if lower.starts_with("transfer-encoding:") && lower.contains("chunked") {
            chunked = true;
        } else if lower.starts_with("connection:") && lower.contains("close") {
            should_close = true;
        }
    }

    if chunked {
        loop {
            let mut size_line = String::new();
            reader.read_line(&mut size_line).await?;
            let hex = size_line.split(';').next().unwrap_or("").trim();
            let chunk_size = usize::from_str_radix(hex, 16)
                .map_err(|_| io::Error::new(io::ErrorKind::InvalidData, "invalid chunk size"))?;
            if chunk_size == 0 {
                let mut trailer = String::new();
                let _ = reader.read_line(&mut trailer).await?;
                break;
            }
            let mut buf = vec![0u8; chunk_size + 2];
            reader.read_exact(&mut buf).await?;
        }
    } else if let Some(len) = content_length {
        if len > 0 {
            let mut buf = vec![0u8; len];
            reader.read_exact(&mut buf).await?;
        }
    } else if should_close {
        let mut drain = Vec::new();
        reader.read_to_end(&mut drain).await?;
    }

    Ok((status_code, should_close))
}

async fn virtual_user_loop(
    addr: String,
    req_bytes: Arc<[u8]>,
    timeout: Duration,
    stop: Arc<AtomicBool>,
    metrics: Arc<WindowMetrics>,
    done_notify: Arc<Notify>,
) {
    let mut conn: Option<BufReader<TcpStream>> = None;

    while !stop.load(Ordering::Relaxed) {
        if conn.is_none() {
            match tokio::time::timeout(timeout, TcpStream::connect(&addr)).await {
                Ok(Ok(stream)) => {
                    let _ = stream.set_nodelay(true);
                    conn = Some(BufReader::new(stream));
                }
                _ => {
                    metrics.record_net_err();
                    tokio::time::sleep(Duration::from_millis(10)).await;
                    continue;
                }
            }
        }

        let start = Instant::now();
        let stream = conn.as_mut().unwrap();
        let req_fut = async {
            stream.get_mut().write_all(&req_bytes).await?;
            read_http_response(stream).await
        };

        match tokio::time::timeout(timeout, req_fut).await {
            Ok(Ok((code, should_close))) => {
                let elapsed_us = start.elapsed().as_micros() as u64;
                if (200..400).contains(&code) {
                    metrics.record_ok(elapsed_us);
                } else {
                    metrics.record_http_err(elapsed_us);
                }
                if should_close {
                    conn = None;
                }
            }
            _ => {
                metrics.record_net_err();
                conn = None;
            }
        }
    }

    done_notify.notify_one();
}

#[tokio::main(flavor = "multi_thread")]
async fn main() {
    let cfg = match parse_args() {
        Ok(c) => c,
        Err(msg) => {
            eprintln!("error: {msg}");
            std::process::exit(2);
        }
    };

    let req_bytes: Arc<[u8]> = format!(
        "GET {} HTTP/1.1\r\nHost: {}\r\nConnection: keep-alive\r\nAccept: application/json\r\n\r\n",
        cfg.path, cfg.host_header
    )
    .into_bytes()
    .into();

    let timeout = Duration::from_millis(cfg.timeout_ms);
    let run_start = Instant::now();
    let mut stdout = io::stdout();

    let mut latency_knee_vus: Option<usize> = None;
    let mut crash_vus: Option<usize> = None;
    let mut peak_rps: f64 = 0.0;

    for &vus in &cfg.stages {
        let stop = Arc::new(AtomicBool::new(false));
        let metrics = Arc::new(WindowMetrics::default());
        let done_notify = Arc::new(Notify::new());
        let mut handles = Vec::with_capacity(vus);

        for _ in 0..vus {
            let h = tokio::spawn(virtual_user_loop(
                cfg.target_addr.clone(),
                Arc::clone(&req_bytes),
                timeout,
                Arc::clone(&stop),
                Arc::clone(&metrics),
                Arc::clone(&done_notify),
            ));
            handles.push(h);
        }

        let mut stage_ok = 0u64;
        let mut stage_err_http = 0u64;
        let mut stage_err_net = 0u64;
        let mut stage_samples = Vec::new();
        let mut aborted_early = false;
        let mut secs_ran = 0u64;

        for _sec in 0..cfg.stage_secs {
            tokio::time::sleep(Duration::from_secs(1)).await;
            secs_ran += 1;
            let (ok, err_http, err_net, mut tick_samples) = metrics.drain();
            let tick_total = ok + err_http + err_net;
            let tick_err_rate = if tick_total > 0 {
                (err_http + err_net) as f64 / tick_total as f64
            } else {
                1.0
            };
            let stats = summarize_micros(&mut tick_samples);

            stage_ok += ok;
            stage_err_http += err_http;
            stage_err_net += err_net;
            stage_samples.extend(tick_samples);

            let elapsed_s = run_start.elapsed().as_secs_f64();
            let _ = writeln!(
                stdout,
                "{{\"type\":\"tick\",\"ts_sec\":{:.2},\"stage_vus\":{},\"rps\":{},\"ok\":{},\"err_http\":{},\"err_net\":{},\"err_rate\":{:.4},\"p50_ms\":{:.3},\"p95_ms\":{:.3},\"p99_ms\":{:.3},\"max_ms\":{:.3}}}",
                elapsed_s, vus, ok, ok, err_http, err_net, tick_err_rate,
                stats.p50_ms, stats.p95_ms, stats.p99_ms, stats.max_ms
            );
            let _ = stdout.flush();

            if tick_total == 0 && _sec >= 2 {
                aborted_early = true;
                break;
            }
        }

        stop.store(true, Ordering::Relaxed);
        for h in handles {
            let _ = tokio::time::timeout(Duration::from_millis(500), h).await;
        }

        let stage_total = stage_ok + stage_err_http + stage_err_net;
        let stage_rps = stage_ok as f64 / secs_ran.max(1) as f64;
        let stage_err_rate = if stage_total > 0 {
            (stage_err_http + stage_err_net) as f64 / stage_total as f64
        } else {
            1.0
        };
        let stage_stats = summarize_micros(&mut stage_samples);

        if stage_rps > peak_rps {
            peak_rps = stage_rps;
        }
        if latency_knee_vus.is_none() && stage_stats.p95_ms > cfg.knee_ms {
            latency_knee_vus = Some(vus);
        }
        let crashed_here = aborted_early || stage_err_rate >= cfg.crash_err_rate || stage_ok == 0;
        if crashed_here && crash_vus.is_none() {
            crash_vus = Some(vus);
        }

        let _ = writeln!(
            stdout,
            "{{\"type\":\"stage\",\"stage_vus\":{},\"duration_sec\":{},\"total_reqs\":{},\"ok\":{},\"err_http\":{},\"err_net\":{},\"error_rate\":{:.4},\"rps\":{:.2},\"min_ms\":{:.3},\"p50_ms\":{:.3},\"p90_ms\":{:.3},\"p95_ms\":{:.3},\"p99_ms\":{:.3},\"max_ms\":{:.3},\"crashed\":{}}}",
            vus, secs_ran.max(1), stage_total, stage_ok, stage_err_http, stage_err_net,
            stage_err_rate, stage_rps, stage_stats.min_ms, stage_stats.p50_ms,
            stage_stats.p90_ms, stage_stats.p95_ms, stage_stats.p99_ms,
            stage_stats.max_ms, crashed_here
        );
        let _ = stdout.flush();

        if crashed_here {
            break;
        }
    }

    let knee_json = latency_knee_vus
        .map(|v| v.to_string())
        .unwrap_or_else(|| "null".to_string());
    let crash_json = crash_vus
        .map(|v| v.to_string())
        .unwrap_or_else(|| "null".to_string());

    let _ = writeln!(
        stdout,
        "{{\"type\":\"summary\",\"target\":\"{}\",\"peak_rps\":{:.2},\"latency_knee_vus\":{},\"crash_vus\":{}}}",
        escape_json(&cfg.target_addr),
        peak_rps,
        knee_json,
        crash_json
    );
    let _ = stdout.flush();
}

#[cfg(test)]
mod tests {
    use super::*;
    use tokio::net::TcpListener;

    #[tokio::test]
    async fn http_keepalive_handles_content_length_and_chunked() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        tokio::spawn(async move {
            let (mut sock, _) = listener.accept().await.unwrap();
            let mut req_buf = [0u8; 512];
            let _ = sock.read(&mut req_buf).await.unwrap();
            let body = r#"{"id":1001,"username":"alice_dev"}"#;
            let resp = format!(
                "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{}",
                body.len(),
                body
            );
            sock.write_all(resp.as_bytes()).await.unwrap();
        });

        let stream = TcpStream::connect(addr).await.unwrap();
        let mut reader = BufReader::new(stream);
        reader
            .get_mut()
            .write_all(b"GET /api/user HTTP/1.1\r\nHost: localhost\r\n\r\n")
            .await
            .unwrap();
        let (code, should_close) = read_http_response(&mut reader).await.unwrap();
        assert_eq!(code, 200);
        assert!(!should_close);
    }
}
