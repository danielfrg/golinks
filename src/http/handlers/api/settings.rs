use laravel::prelude::*;
use serde_json::json;

use super::ok;
use crate::actions::links;

/// What the directory needs to know about the app.
pub async fn show() -> Response {
    let public_url = crate::public_origin(&laravel::config().app.url).unwrap_or_default();

    ok(
        StatusCode::OK,
        &json!({ "publicUrl": public_url, "readOnly": links::read_only() }),
    )
}
