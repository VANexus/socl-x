use crate::clock;
use crate::executor;
use crate::types::{CalibrateRequest, ExecuteJobRequest, ExecutionEvent, HealthResponse};
use axum::extract::{Path, State};
use axum::http::StatusCode;
use axum::response::sse::{Event, KeepAlive, Sse};
use axum::routing::{get, post};
use axum::{Json, Router};
use futures_util::stream::{self, Stream};
use std::collections::HashMap;
use std::convert::Infallible;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use tokio::sync::broadcast;
use tokio_stream::StreamExt;
use tokio_stream::wrappers::BroadcastStream;
use tokio_util::sync::CancellationToken;

struct JobChannel {
    cancel: CancellationToken,
    tx: broadcast::Sender<ExecutionEvent>,
    history: Mutex<Vec<ExecutionEvent>>,
}

#[derive(Clone, Default)]
pub struct AppState {
    jobs: Arc<Mutex<HashMap<String, Arc<JobChannel>>>>,
}

pub fn router(state: AppState) -> Router {
    Router::new()
        .route("/health", get(health))
        .route("/calibrate", post(calibrate))
        .route("/jobs/execute", post(execute_job))
        .route("/jobs/{id}/cancel", post(cancel_job))
        .route("/events/{id}", get(job_events))
        .with_state(state)
}

async fn health() -> Json<HealthResponse> {
    Json(HealthResponse {
        ok: true,
        engine: "socl-engine",
        version: env!("CARGO_PKG_VERSION"),
    })
}

async fn calibrate(
    Json(req): Json<CalibrateRequest>,
) -> Result<Json<crate::types::CalibrationResult>, (StatusCode, String)> {
    clock::calibrate(&req.target_url, req.samples)
        .await
        .map(Json)
        .map_err(|e| (StatusCode::BAD_GATEWAY, e.to_string()))
}

async fn execute_job(
    State(state): State<AppState>,
    Json(req): Json<ExecuteJobRequest>,
) -> StatusCode {
    let (tx, _) = broadcast::channel(512);
    let cancel = CancellationToken::new();
    let chan = Arc::new(JobChannel {
        cancel: cancel.clone(),
        tx,
        history: Mutex::new(Vec::new()),
    });

    {
        let mut guard = state.jobs.lock().unwrap();
        guard.insert(req.job_id.clone(), chan.clone());
    }

    tokio::spawn(async move {
        let chan_emit = chan.clone();
        executor::run_job(req, cancel, move |evt| {
            if let Ok(mut hist) = chan_emit.history.lock() {
                hist.push(evt.clone());
            }
            let _ = chan_emit.tx.send(evt);
        })
        .await;
    });

    StatusCode::ACCEPTED
}

async fn cancel_job(State(state): State<AppState>, Path(id): Path<String>) -> StatusCode {
    let chan = state.jobs.lock().unwrap().get(&id).cloned();
    if let Some(c) = chan {
        c.cancel.cancel();
        StatusCode::OK
    } else {
        StatusCode::NOT_FOUND
    }
}

async fn job_events(
    State(state): State<AppState>,
    Path(id): Path<String>,
) -> Result<Sse<impl Stream<Item = Result<Event, Infallible>>>, StatusCode> {
    let chan = state
        .jobs
        .lock()
        .unwrap()
        .get(&id)
        .cloned()
        .ok_or(StatusCode::NOT_FOUND)?;

    let rx = chan.tx.subscribe();
    let hist = chan.history.lock().unwrap().clone();
    let hist_stream = stream::iter(hist.into_iter().map(|evt| {
        let data = serde_json::to_string(&evt).unwrap_or_else(|_| "{}".into());
        Ok::<Event, Infallible>(Event::default().data(data))
    }));
    let live_stream = BroadcastStream::new(rx).filter_map(|item| match item {
        Ok(evt) => {
            let data = serde_json::to_string(&evt).unwrap_or_else(|_| "{}".into());
            Some(Ok::<Event, Infallible>(Event::default().data(data)))
        }
        Err(_) => None,
    });

    let combined = hist_stream.chain(live_stream);
    Ok(Sse::new(combined).keep_alive(KeepAlive::new().interval(Duration::from_secs(10))))
}
