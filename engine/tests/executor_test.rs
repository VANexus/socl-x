use socl_engine::executor::run_job;
use socl_engine::types::{
    ExecuteJobRequest, ExecutionEvent, Outcome, TargetCandidate, TargetGroup, now_unix_ms,
};
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpListener;
use tokio_util::sync::CancellationToken;

async fn spawn_mock_jwxt<F>(handler: F) -> String
where
    F: Fn(&str, usize) -> (u16, String) + Send + Sync + 'static,
{
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr = listener.local_addr().unwrap();
    let handler = Arc::new(handler);
    let seq = Arc::new(AtomicUsize::new(0));

    tokio::spawn(async move {
        loop {
            let Ok((mut sock, _)) = listener.accept().await else {
                break;
            };
            let handler = handler.clone();
            let seq = seq.clone();
            tokio::spawn(async move {
                let mut buf = vec![0u8; 4096];
                loop {
                    let Ok(n) = sock.read(&mut buf).await else {
                        break;
                    };
                    if n == 0 {
                        break;
                    }
                    let req = String::from_utf8_lossy(&buf[..n]).into_owned();
                    let first_line = req.lines().next().unwrap_or("");
                    let idx = seq.fetch_add(1, Ordering::AcqRel) + 1;
                    let (code, body) = handler(first_line, idx);
                    let resp = format!(
                        "HTTP/1.1 {code} OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: keep-alive\r\n\r\n{body}",
                        body.len()
                    );
                    if sock.write_all(resp.as_bytes()).await.is_err() {
                        break;
                    }
                }
            });
        }
    });

    format!("http://{addr}/jsxsd")
}

#[tokio::test]
async fn speculative_waves_then_full_fallback_to_filled() {
    let base_url = spawn_mock_jwxt(|line, idx| {
        if line.contains("jx0404id=c1") {
            if idx <= 2 {
                (200, r#"{"success":false,"message":"未到选课时间"}"#.into())
            } else {
                (200, r#"{"success":false,"message":"人数已满"}"#.into())
            }
        } else {
            (200, r#"{"success":true,"message":"选课成功"}"#.into())
        }
    })
    .await;

    let req = ExecuteJobRequest {
        job_id: "job-speculative".into(),
        base_url,
        jsessionid: "JSESS123".into(),
        fire_at_unix_ms: now_unix_ms(),
        lead_ms: 0,
        wave_interval_ms: 15,
        max_waves: 5,
        max_concurrent_groups: 1,
        server_offset_ms: 0.0,
        rtt_p50_us: 0,
        groups: vec![TargetGroup {
            group_key: "math".into(),
            candidates: vec![
                TargetCandidate {
                    target_id: "t1".into(),
                    class_id: "c1".into(),
                    endpoint: "bxxkOper".into(),
                    name: "数理统计A".into(),
                },
                TargetCandidate {
                    target_id: "t2".into(),
                    class_id: "c2".into(),
                    endpoint: "bxxkOper".into(),
                    name: "数理统计B".into(),
                },
            ],
        }],
    };

    let events = Arc::new(std::sync::Mutex::new(Vec::new()));
    let events_c = events.clone();
    run_job(req, CancellationToken::new(), move |evt| {
        events_c.lock().unwrap().push(evt);
    })
    .await;

    let evts = events.lock().unwrap();
    let not_open = evts
        .iter()
        .filter(|e| matches!(e, ExecutionEvent::AttemptResult { outcome: Outcome::NotOpenYet, .. }))
        .count();
    let full = evts
        .iter()
        .filter(|e| matches!(e, ExecutionEvent::AttemptResult { outcome: Outcome::Full, .. }))
        .count();
    let filled = evts
        .iter()
        .filter(|e| matches!(e, ExecutionEvent::AttemptResult { outcome: Outcome::Filled, class_id, .. } if class_id == "c2"))
        .count();

    assert_eq!(not_open, 2, "expected 2 NotOpenYet waves");
    assert_eq!(full, 1, "expected 1 Full fallback trigger");
    assert_eq!(filled, 1, "expected candidate c2 to fill");
}

#[tokio::test]
async fn circuit_breaker_trips_on_auth_expired() {
    let base_url = spawn_mock_jwxt(|_, _| (200, "请先登录系统".into())).await;

    let req = ExecuteJobRequest {
        job_id: "job-auth-fail".into(),
        base_url,
        jsessionid: "EXPIRED".into(),
        fire_at_unix_ms: now_unix_ms(),
        lead_ms: 0,
        wave_interval_ms: 15,
        max_waves: 5,
        max_concurrent_groups: 1,
        server_offset_ms: 0.0,
        rtt_p50_us: 0,
        groups: vec![TargetGroup {
            group_key: "eng".into(),
            candidates: vec![TargetCandidate {
                target_id: "t1".into(),
                class_id: "e1".into(),
                endpoint: "bxxkOper".into(),
                name: "职场英语".into(),
            }],
        }],
    };

    let events = Arc::new(std::sync::Mutex::new(Vec::new()));
    let events_c = events.clone();
    run_job(req, CancellationToken::new(), move |evt| {
        events_c.lock().unwrap().push(evt);
    })
    .await;

    let evts = events.lock().unwrap();
    let tripped = evts
        .iter()
        .any(|e| matches!(e, ExecutionEvent::CircuitTripped { .. }));
    let finished_failed = evts
        .iter()
        .any(|e| matches!(e, ExecutionEvent::JobFinished { status, .. } if status == "failed"));
    assert!(tripped, "expected circuit breaker to trip");
    assert!(finished_failed, "expected job to finish as failed");
}
