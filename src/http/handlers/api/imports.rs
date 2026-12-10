use laravel::prelude::*;

use super::{Field, body, ok, problem, text};
use crate::actions::backups;

/// Imports a backup sent as the text of its files.
pub async fn store(request: Request) -> Response {
    let fields = [
        Field {
            name: "links",
            required: true,
        },
        Field {
            name: "stats",
            required: false,
        },
    ];
    let input = match body(&request, &fields) {
        Ok(input) => input,
        Err(response) => return response,
    };
    let stats = input.get("stats").and_then(serde_json::Value::as_str);
    match backups::import(text(&input, "links"), stats).await {
        Ok(result) => ok(StatusCode::OK, &result),
        Err(backups::Error::Invalid(message)) => {
            problem(StatusCode::UNPROCESSABLE_ENTITY, &format!("Invalid backup: {message}"))
        }
        Err(backups::Error::Database(error)) => {
            tracing::error!(%error, "import");
            problem(StatusCode::INTERNAL_SERVER_ERROR, "Could not access links. Try again.")
        }
    }
}
