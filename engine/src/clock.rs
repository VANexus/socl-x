use crate::pool::parse_http_target;
use crate::types::CalibrationResult;
use chrono::DateTime;
use std::time::{Duration, Instant};
use thiserror::Error;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;

#[derive(Debug, Error)]
pub enum ClockError {
    #[error("invalid target url: {0}")]
    InvalidUrl(String),
    #[error("io error: {0}")]
    Io(#[from] std::io::Error),
    #[error("no valid samples collected")]
    NoSamples,
}

pub async fn calibrate(target_url: &str, samples: usize) -> Result<CalibrationResult, ClockError> {
    let parsed = parse_http_target(target_url).map_err(ClockError::InvalidUrl)?;
    let n = if samples >= 8 {
        samples.max(22).min(32)
    } else {
        samples.clamp(1, 32)
    };

    let mut stream = TcpStream::connect((parsed.host.as_str(), parsed.port)).await?;
    let _ = stream.set_nodelay(true);

    let path = if parsed.base_path.is_empty() {
        "/".to_string()
    } else {
        format!("{}/", parsed.base_path)
    };
    let req = format!(
        "HEAD {path} HTTP/1.1\r\nHost: {}\r\nUser-Agent: socl-engine/0.1\r\nConnection: keep-alive\r\n\r\n",
        parsed.host_header
    );

    let mut rtts_us = Vec::with_capacity(n);
    let mut mid_offsets_ms = Vec::with_capacity(n);
    let mut edge_offsets_ms = Vec::new();
    let mut prev_sample: Option<(i64, f64)> = None;
    let mut buf = vec![0u8; 4096];

    for i in 0..n {
        let mut attempt_ok = false;
        for _retry in 0..2 {
            let t0_wall = chrono::Utc::now().timestamp_micros() as f64 / 1000.0;
            let t0 = Instant::now();
            if stream.write_all(req.as_bytes()).await.is_err() {
                stream = TcpStream::connect((parsed.host.as_str(), parsed.port)).await?;
                let _ = stream.set_nodelay(true);
                stream.write_all(req.as_bytes()).await?;
            }

            let mut total = 0usize;
            let mut closed_early = false;
            let mut header_end = 0usize;
            loop {
                let read_n = tokio::time::timeout(Duration::from_secs(3), stream.read(&mut buf[total..]))
                    .await
                    .map_err(|_| std::io::Error::new(std::io::ErrorKind::TimedOut, "clock probe timeout"))??;
                if read_n == 0 {
                    closed_early = true;
                    break;
                }
                total += read_n;
                if let Some(pos) = find_header_end(&buf[..total]) {
                    header_end = pos;
                    break;
                }
                if total == buf.len() {
                    closed_early = true;
                    break;
                }
            }
            if closed_early {
                stream = TcpStream::connect((parsed.host.as_str(), parsed.port)).await?;
                let _ = stream.set_nodelay(true);
                continue;
            }

            let rtt = t0.elapsed();
            let t1_wall = chrono::Utc::now().timestamp_micros() as f64 / 1000.0;
            let rtt_us = rtt.as_micros() as u64;
            rtts_us.push(rtt_us);

            let headers = String::from_utf8_lossy(&buf[..header_end]);
            if let Some(date_str) = extract_header(&headers, "date")
                && let Ok(dt) = DateTime::parse_from_rfc2822(date_str)
            {
                let server_sec = dt.timestamp();
                let server_ms = (server_sec * 1000) as f64;
                let local_mid_ms = (t0_wall + t1_wall) / 2.0;
                // Unbiased midpoint fallback for HTTP Date 1-second truncation
                mid_offsets_ms.push(server_ms + 500.0 - local_mid_ms);
                // Second-boundary edge detection (Christian's algorithm ±25ms)
                if let Some((prev_sec, prev_mid)) = prev_sample
                    && server_sec == prev_sec + 1
                {
                    let edge_local_ms = (prev_mid + local_mid_ms) / 2.0;
                    edge_offsets_ms.push(server_ms - edge_local_ms);
                }
                prev_sample = Some((server_sec, local_mid_ms));
            }
            if let Some(conn) = extract_header(&headers, "connection")
                && conn.eq_ignore_ascii_case("close")
            {
                if i + 1 < n {
                    stream = TcpStream::connect((parsed.host.as_str(), parsed.port)).await?;
                    let _ = stream.set_nodelay(true);
                }
            }
            attempt_ok = true;
            break;
        }
        if !attempt_ok {
            continue;
        }

        if i + 1 < n {
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
    }

    if rtts_us.is_empty() {
        return Err(ClockError::NoSamples);
    }

    rtts_us.sort_unstable();
    let p50 = rtts_us[rtts_us.len() / 2];
    let p99_idx = ((rtts_us.len() as f64) * 0.99).ceil() as usize;
    let p99 = rtts_us[p99_idx.saturating_sub(1).min(rtts_us.len() - 1)];
    let jitter = rtts_us[rtts_us.len() - 1].saturating_sub(rtts_us[0]);

    let server_offset_ms = if !edge_offsets_ms.is_empty() {
        edge_offsets_ms.sort_by(|a, b| a.total_cmp(b));
        edge_offsets_ms[edge_offsets_ms.len() / 2]
    } else if !mid_offsets_ms.is_empty() {
        mid_offsets_ms.sort_by(|a, b| a.total_cmp(b));
        mid_offsets_ms[mid_offsets_ms.len() / 2]
    } else {
        0.0
    };

    Ok(CalibrationResult {
        server_offset_ms,
        rtt_p50_us: p50,
        rtt_p99_us: p99,
        jitter_us: jitter,
        samples: rtts_us.len(),
    })
}

fn find_header_end(buf: &[u8]) -> Option<usize> {
    buf.windows(4).position(|w| w == b"\r\n\r\n").map(|p| p + 4)
}

fn extract_header<'a>(headers: &'a str, name: &str) -> Option<&'a str> {
    for line in headers.lines().skip(1) {
        if let Some((k, v)) = line.split_once(':')
            && k.trim().eq_ignore_ascii_case(name)
        {
            return Some(v.trim());
        }
    }
    None
}
