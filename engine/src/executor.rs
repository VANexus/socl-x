use crate::clock;
use crate::pool::{RawHttpConn, bake_request, parse_http_target};
use crate::types::{ExecuteJobRequest, ExecutionEvent, Outcome, now_unix_ms};
use serde::Deserialize;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::{Duration, Instant};
use tokio::sync::Semaphore;
use tokio_util::sync::CancellationToken;

#[derive(Debug, Deserialize)]
struct JwxtJson {
    #[serde(default)]
    success: bool,
    #[serde(default)]
    message: String,
}

pub fn classify_response(status_code: u16, body: &str) -> (bool, Outcome, String) {
    let trimmed = body.trim();
    if status_code == 403 || status_code == 429 || trimmed.contains("频繁") || trimmed.contains("限流") {
        return (false, Outcome::RateLimited, trimmed.to_string());
    }
    if status_code == 302 || trimmed.contains("登录") {
        return (false, Outcome::AuthExpired, "登录会话失效".to_string());
    }
    if let Ok(parsed) = serde_json::from_str::<JwxtJson>(trimmed) {
        if parsed.success {
            let msg = if parsed.message.is_empty() {
                "提交成功".to_string()
            } else {
                parsed.message
            };
            return (true, Outcome::Filled, msg);
        }
        let msg = if parsed.message.is_empty() {
            trimmed.to_string()
        } else {
            parsed.message
        };
        if msg.contains("已选") {
            return (true, Outcome::Filled, msg);
        }
        if msg.contains("未到")
            || msg.contains("未开放")
            || msg.contains("非选课时间")
            || msg.contains("不在选课时间")
        {
            return (false, Outcome::NotOpenYet, msg);
        }
        if msg.contains("满") || msg.contains("人数") {
            return (false, Outcome::Full, msg);
        }
        return (false, Outcome::ConflictOrError, msg);
    }

    if trimmed.contains("已选") {
        return (true, Outcome::Filled, trimmed.to_string());
    }
    if trimmed.contains("未到") || trimmed.contains("未开放") || trimmed.contains("非选课时间") {
        return (false, Outcome::NotOpenYet, trimmed.to_string());
    }
    if trimmed.contains("满") || trimmed.contains("人数") {
        return (false, Outcome::Full, trimmed.to_string());
    }
    (false, Outcome::ConflictOrError, trimmed.to_string())
}

pub async fn run_job<F>(req: ExecuteJobRequest, cancel: CancellationToken, emit: F)
where
    F: Fn(ExecutionEvent) + Send + Sync + 'static,
{
    let emit = Arc::new(emit);
    let target = match parse_http_target(&req.base_url) {
        Ok(t) => t,
        Err(e) => {
            emit(ExecutionEvent::JobFinished {
                job_id: req.job_id,
                status: format!("failed: {e}"),
                at_unix_ms: now_unix_ms(),
            });
            return;
        }
    };

    let mut server_offset_ms = req.server_offset_ms;
    let mut rtt_p50_us = req.rtt_p50_us;

    let remaining_ms = req.fire_at_unix_ms - now_unix_ms();
    if remaining_ms > 3000 {
        if let Ok(cal) = clock::calibrate(&req.base_url, 6).await {
            server_offset_ms = cal.server_offset_ms;
            rtt_p50_us = cal.rtt_p50_us;
            emit(ExecutionEvent::ClockSample {
                job_id: req.job_id.clone(),
                server_offset_ms: cal.server_offset_ms,
                rtt_p50_us: cal.rtt_p50_us,
                rtt_p99_us: cal.rtt_p99_us,
                jitter_us: cal.jitter_us,
                at_unix_ms: now_unix_ms(),
            });
        }
    }

    let total_candidates: usize = req.groups.iter().map(|g| g.candidates.len()).sum();
    emit(ExecutionEvent::WarmupReady {
        job_id: req.job_id.clone(),
        groups: req.groups.len(),
        candidates: total_candidates,
        at_unix_ms: now_unix_ms(),
    });

    // Precise fire timing with lead compensation + spin-wait
    let adjust_ms = server_offset_ms + (rtt_p50_us as f64 / 2000.0) + req.lead_ms as f64;
    let target_unix_ms = (req.fire_at_unix_ms as f64 - adjust_ms).round() as i64;
    let wait_ms = target_unix_ms - now_unix_ms();
    if wait_ms > 0 {
        let fire_instant = Instant::now() + Duration::from_millis(wait_ms as u64);
        if wait_ms > 8 {
            tokio::select! {
                _ = cancel.cancelled() => {
                    emit(ExecutionEvent::JobFinished {
                        job_id: req.job_id,
                        status: "cancelled".into(),
                        at_unix_ms: now_unix_ms(),
                    });
                    return;
                }
                _ = tokio::time::sleep(Duration::from_millis((wait_ms - 5) as u64)) => {}
            }
        }
        while Instant::now() < fire_instant {
            if cancel.is_cancelled() {
                emit(ExecutionEvent::JobFinished {
                    job_id: req.job_id,
                    status: "cancelled".into(),
                    at_unix_ms: now_unix_ms(),
                });
                return;
            }
            std::hint::spin_loop();
        }
    }

    let circuit_open = Arc::new(AtomicBool::new(false));
    let transport_errors = Arc::new(AtomicUsize::new(0));
    let completed_groups = Arc::new(AtomicUsize::new(0));
    let sem = Arc::new(Semaphore::new(req.max_concurrent_groups.clamp(1, 8)));

    let mut handles = Vec::with_capacity(req.groups.len());
    for group in req.groups.clone() {
        let permit_sem = sem.clone();
        let target = target.clone();
        let jsessionid = req.jsessionid.clone();
        let job_id = req.job_id.clone();
        let emit = emit.clone();
        let cancel = cancel.clone();
        let circuit_open = circuit_open.clone();
        let transport_errors = transport_errors.clone();
        let completed_groups = completed_groups.clone();
        let wave_interval = Duration::from_millis(req.wave_interval_ms.max(10));
        let max_waves = req.max_waves.clamp(1, 50);

        handles.push(tokio::spawn(async move {
            let Ok(_permit) = permit_sem.acquire_owned().await else {
                return;
            };
            let mut conn = RawHttpConn::new(target.clone());
            let _ = conn.warm_up().await;

            for cand in group.candidates {
                if cancel.is_cancelled() || circuit_open.load(Ordering::Acquire) {
                    return;
                }
                let frame = bake_request(&target, &cand.endpoint, &cand.class_id, &jsessionid);
                let mut advance_to_next_candidate = false;

                for wave in 1..=max_waves {
                    if cancel.is_cancelled() || circuit_open.load(Ordering::Acquire) {
                        return;
                    }
                    emit(ExecutionEvent::WaveFired {
                        job_id: job_id.clone(),
                        group_key: group.group_key.clone(),
                        class_id: cand.class_id.clone(),
                        wave,
                        at_unix_ms: now_unix_ms(),
                    });

                    let t0 = Instant::now();
                    match conn.send_baked(&frame).await {
                        Ok(resp) => {
                            let latency_us = t0.elapsed().as_micros() as u64;
                            transport_errors.store(0, Ordering::Release);
                            let (success, outcome, message) =
                                classify_response(resp.status_code, &resp.body);

                            emit(ExecutionEvent::AttemptResult {
                                job_id: job_id.clone(),
                                group_key: group.group_key.clone(),
                                target_id: cand.target_id.clone(),
                                class_id: cand.class_id.clone(),
                                wave,
                                status_code: resp.status_code,
                                success,
                                outcome,
                                message: message.clone(),
                                latency_us,
                                at_unix_ms: now_unix_ms(),
                            });

                            match outcome {
                                Outcome::Filled => {
                                    completed_groups.fetch_add(1, Ordering::AcqRel);
                                    emit(ExecutionEvent::GroupCompleted {
                                        job_id: job_id.clone(),
                                        group_key: group.group_key.clone(),
                                        class_id: cand.class_id.clone(),
                                        at_unix_ms: now_unix_ms(),
                                    });
                                    return;
                                }
                                Outcome::NotOpenYet => {
                                    if wave < max_waves {
                                        tokio::select! {
                                            _ = cancel.cancelled() => return,
                                            _ = tokio::time::sleep(wave_interval) => {}
                                        }
                                    }
                                }
                                Outcome::Full => {
                                    advance_to_next_candidate = true;
                                    break;
                                }
                                Outcome::AuthExpired | Outcome::RateLimited => {
                                    if !circuit_open.swap(true, Ordering::AcqRel) {
                                        emit(ExecutionEvent::CircuitTripped {
                                            job_id: job_id.clone(),
                                            reason: format!("{outcome:?}: {message}"),
                                            at_unix_ms: now_unix_ms(),
                                        });
                                    }
                                    return;
                                }
                                _ => {
                                    return;
                                }
                            }
                        }
                        Err(e) => {
                            let latency_us = t0.elapsed().as_micros() as u64;
                            let errs = transport_errors.fetch_add(1, Ordering::AcqRel) + 1;
                            emit(ExecutionEvent::AttemptResult {
                                job_id: job_id.clone(),
                                group_key: group.group_key.clone(),
                                target_id: cand.target_id.clone(),
                                class_id: cand.class_id.clone(),
                                wave,
                                status_code: 0,
                                success: false,
                                outcome: Outcome::TransportError,
                                message: e.to_string(),
                                latency_us,
                                at_unix_ms: now_unix_ms(),
                            });
                            if errs >= 3 && !circuit_open.swap(true, Ordering::AcqRel) {
                                emit(ExecutionEvent::CircuitTripped {
                                    job_id: job_id.clone(),
                                    reason: format!("consecutive transport errors: {errs}"),
                                    at_unix_ms: now_unix_ms(),
                                });
                                return;
                            }
                            if wave < max_waves {
                                tokio::time::sleep(wave_interval).await;
                            }
                        }
                    }
                }

                if !advance_to_next_candidate {
                    return;
                }
            }
        }));
    }

    for h in handles {
        let _ = h.await;
    }

    let status = if cancel.is_cancelled() {
        "cancelled"
    } else if circuit_open.load(Ordering::Acquire) {
        "failed"
    } else if completed_groups.load(Ordering::Acquire) == req.groups.len() {
        "succeeded"
    } else if completed_groups.load(Ordering::Acquire) > 0 {
        "partial"
    } else {
        "failed"
    };

    emit(ExecutionEvent::JobFinished {
        job_id: req.job_id,
        status: status.to_string(),
        at_unix_ms: now_unix_ms(),
    });
}
