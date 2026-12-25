use socl_engine::ipc;
use std::path::Path;
use tokio::net::UnixListener;
use tracing_subscriber::EnvFilter;

#[tokio::main]
async fn main() {
    tracing_subscriber::fmt()
        .with_env_filter(EnvFilter::from_default_env().add_directive("info".parse().unwrap()))
        .init();

    let sock_path = std::env::var("ENGINE_SOCK").unwrap_or_else(|_| "/tmp/socl-engine.sock".into());
    if Path::new(&sock_path).exists() {
        let _ = std::fs::remove_file(&sock_path);
    }

    let listener = UnixListener::bind(&sock_path).expect("failed to bind unix domain socket");
    tracing::info!("socl-engine listening on unix://{sock_path}");

    let app = ipc::router(ipc::AppState::default());
    axum::serve(listener, app)
        .await
        .expect("socl-engine server failed");
}
