use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Deserialize)]
pub struct CalibrateRequest {
    pub target_url: String,
    #[serde(default = "default_samples")]
    pub samples: usize,
}

fn default_samples() -> usize {
    8
}

#[derive(Debug, Clone, Serialize)]
pub struct CalibrationResult {
    pub server_offset_ms: f64,
    pub rtt_p50_us: u64,
    pub rtt_p99_us: u64,
    pub jitter_us: u64,
    pub samples: usize,
}

#[derive(Debug, Clone, Deserialize)]
pub struct ExecuteJobRequest {
    pub job_id: String,
    pub base_url: String,
    pub jsessionid: String,
    pub fire_at_unix_ms: i64,
    #[serde(default)]
    pub lead_ms: i64,
    #[serde(default = "default_wave_interval_ms")]
    pub wave_interval_ms: u64,
    #[serde(default = "default_max_waves")]
    pub max_waves: usize,
    #[serde(default = "default_max_concurrent_groups")]
    pub max_concurrent_groups: usize,
    #[serde(default)]
    pub server_offset_ms: f64,
    #[serde(default)]
    pub rtt_p50_us: u64,
    pub groups: Vec<TargetGroup>,
}

fn default_wave_interval_ms() -> u64 {
    35
}

fn default_max_waves() -> usize {
    12
}

fn default_max_concurrent_groups() -> usize {
    2
}

#[derive(Debug, Clone, Deserialize)]
pub struct TargetGroup {
    pub group_key: String,
    pub candidates: Vec<TargetCandidate>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct TargetCandidate {
    pub target_id: String,
    pub class_id: String,
    pub endpoint: String,
    pub name: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Outcome {
    Filled,
    NotOpenYet,
    Full,
    AuthExpired,
    RateLimited,
    ConflictOrError,
    TransportError,
}

#[derive(Debug, Clone, Serialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum ExecutionEvent {
    ClockSample {
        job_id: String,
        server_offset_ms: f64,
        rtt_p50_us: u64,
        rtt_p99_us: u64,
        jitter_us: u64,
        at_unix_ms: i64,
    },
    WarmupReady {
        job_id: String,
        groups: usize,
        candidates: usize,
        at_unix_ms: i64,
    },
    WaveFired {
        job_id: String,
        group_key: String,
        class_id: String,
        wave: usize,
        at_unix_ms: i64,
    },
    AttemptResult {
        job_id: String,
        group_key: String,
        target_id: String,
        class_id: String,
        wave: usize,
        status_code: u16,
        success: bool,
        outcome: Outcome,
        message: String,
        latency_us: u64,
        at_unix_ms: i64,
    },
    GroupCompleted {
        job_id: String,
        group_key: String,
        class_id: String,
        at_unix_ms: i64,
    },
    CircuitTripped {
        job_id: String,
        reason: String,
        at_unix_ms: i64,
    },
    JobFinished {
        job_id: String,
        status: String,
        at_unix_ms: i64,
    },
}

#[derive(Debug, Clone, Serialize)]
pub struct HealthResponse {
    pub ok: bool,
    pub engine: &'static str,
    pub version: &'static str,
}

pub fn now_unix_ms() -> i64 {
    chrono::Utc::now().timestamp_millis()
}
