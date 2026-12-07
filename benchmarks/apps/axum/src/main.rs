use axum::{routing::get, Json, Router};
use serde::Serialize;

#[derive(Serialize)]
struct UserPayload {
    id: u32,
    username: &'static str,
    email: &'static str,
    role: &'static str,
    active: bool,
}

async fn get_user() -> Json<UserPayload> {
    Json(UserPayload {
        id: 1001,
        username: "alice_dev",
        email: "alice@example.com",
        role: "member",
        active: true,
    })
}

#[tokio::main]
async fn main() {
    let app = Router::new().route("/api/user", get(get_user));
    let listener = tokio::net::TcpListener::bind("0.0.0.0:8080")
        .await
        .expect("bind failed");
    axum::serve(listener, app).await.expect("serve failed");
}
