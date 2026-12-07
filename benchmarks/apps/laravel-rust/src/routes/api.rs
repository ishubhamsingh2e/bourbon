use laravel::prelude::*;
use serde_json::json;

pub fn routes(route: &mut Router) {
    route.get("/version", async || Json(json!({ "laravel": laravel::VERSION })));
    route.get("/user", async || {
        Json(json!({
            "id": 1001,
            "username": "alice_dev",
            "email": "alice@example.com",
            "role": "member",
            "active": true
        }))
    });
}
