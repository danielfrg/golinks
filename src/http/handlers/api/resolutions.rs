use laravel::prelude::*;
use serde_json::json;

use super::{Field, body, ok, problem, text};
use crate::actions::links;
use crate::links::url;

/// Previews where a destination would redirect, without saving or visiting anything.
pub async fn store(request: Request) -> Response {
    let fields = [
        Field {
            name: "long",
            required: true,
        },
        Field {
            name: "path",
            required: true,
        },
        Field {
            name: "query",
            required: true,
        },
    ];
    let input = match body(&request, &fields) {
        Ok(input) => input,
        Err(response) => return response,
    };
    let (query, problem_found) = url::parse_query(text(&input, "query"));
    if problem_found.is_some() {
        return problem(StatusCode::UNPROCESSABLE_ENTITY, "Query string is invalid");
    }
    match links::expand(text(&input, "long"), text(&input, "path"), &query) {
        Ok(destination) => ok(StatusCode::OK, &json!({ "url": destination })),
        Err(error) => problem(StatusCode::UNPROCESSABLE_ENTITY, &error.to_string()),
    }
}
