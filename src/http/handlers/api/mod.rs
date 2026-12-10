//! `/_/api`: the JSON API scripts use, with the request and error shapes of the Go app's Huma API
//! (`application/problem+json` with `title`, `status`, `detail` and, for invalid bodies, `errors`).

pub mod imports;
pub mod links;
pub mod resolutions;
pub mod settings;

use laravel::prelude::*;
use serde_json::{Map, Value, json};

use crate::actions::links::Error;

/// A JSON answer.
pub fn ok(status: StatusCode, body: &impl serde::Serialize) -> Response {
    Json(body)
        .with_status(status)
        .with_header("content-type", "application/json")
}

/// A Huma problem: the reason phrase as `title`, and `detail`.
pub fn problem(status: StatusCode, detail: &str) -> Response {
    problem_with(status, detail, None)
}

fn problem_with(status: StatusCode, detail: &str, errors: Option<Vec<Value>>) -> Response {
    let mut body = json!({
        "title": status.canonical_reason().unwrap_or_default(),
        "status": status.as_u16(),
        "detail": detail,
    });
    if let Some(errors) = errors {
        body["errors"] = Value::Array(errors);
    }
    Json(body)
        .with_status(status)
        .with_header("content-type", "application/problem+json")
}

/// The answer to a failed link operation.
pub fn failure(error: Error) -> Response {
    match error {
        Error::Invalid(message) => problem(StatusCode::UNPROCESSABLE_ENTITY, &message),
        Error::ReadOnly => problem(StatusCode::METHOD_NOT_ALLOWED, &error.to_string()),
        Error::NotFound => problem(StatusCode::NOT_FOUND, &error.to_string()),
        Error::Conflict => problem(StatusCode::CONFLICT, &error.to_string()),
        Error::Database(error) => {
            tracing::error!(%error, "database request");
            problem(StatusCode::INTERNAL_SERVER_ERROR, "Could not access links. Try again.")
        }
    }
}

/// A body field: its name, and whether it must be present.
pub struct Field {
    pub name: &'static str,
    pub required: bool,
}

/// The JSON object of a request body, checked the way Huma checks one: every field a string,
/// required ones present, no others.
pub fn body(request: &Request, fields: &[Field]) -> Result<Map<String, Value>, Response> {
    let content = request.content().map(|bytes| bytes.as_ref()).unwrap_or_default();
    if content.len() > body_limit(request.path()).0 {
        return Err(too_large(request.path()));
    }
    if content.iter().all(u8::is_ascii_whitespace) {
        return Err(problem(StatusCode::BAD_REQUEST, "request body is required"));
    }
    let value: Value = match serde_json::from_slice(content) {
        Ok(value) => value,
        Err(error) => return Err(malformed(content, &error.to_string())),
    };
    let Value::Object(object) = &value else {
        let errors = vec![json!({ "message": "expected object", "location": "body", "value": value })];
        return Err(problem_with(
            StatusCode::UNPROCESSABLE_ENTITY,
            "validation failed",
            Some(errors),
        ));
    };
    let mut errors = Vec::new();
    for field in fields {
        if field.required && !object.contains_key(field.name) {
            errors.push(json!({
                "message": format!("expected required property {} to be present", field.name),
                "location": "body",
                "value": value,
            }));
        }
    }
    for (key, item) in object {
        match fields.iter().find(|field| field.name == key) {
            None => errors
                .push(json!({ "message": "unexpected property", "location": format!("body.{key}"), "value": value })),
            Some(field) if !item.is_string() && !(item.is_null() && !field.required) => {
                errors.push(json!({ "message": "expected string", "location": format!("body.{key}"), "value": item }));
            }
            Some(_) => {}
        }
    }
    if !errors.is_empty() {
        return Err(problem_with(
            StatusCode::UNPROCESSABLE_ENTITY,
            "validation failed",
            Some(errors),
        ));
    }

    Ok(object.clone())
}

/// The most a request to `path` may send, and how the limit is described.
pub fn body_limit(path: &str) -> (usize, &'static str) {
    if path == "/_/api/import" {
        (
            crate::actions::backups::MAX_IMPORT_BODY,
            "16 MiB; use the command-line import for larger backups",
        )
    } else {
        (64 * 1024, "64 KiB")
    }
}

/// Go's answer to a body over the limit.
pub fn too_large(path: &str) -> Response {
    let label = body_limit(path).1;
    crate::http::handlers::compat::text(StatusCode::PAYLOAD_TOO_LARGE, &format!("Request exceeds {label}"))
}

/// Huma's answer to a body that is not JSON.
pub fn malformed(content: &[u8], error: &str) -> Response {
    let raw = String::from_utf8_lossy(content).into_owned();
    let errors = vec![json!({ "message": error, "location": "body", "value": raw })];
    problem_with(StatusCode::BAD_REQUEST, "validation failed", Some(errors))
}

/// A string field of a checked body.
pub fn text<'a>(body: &'a Map<String, Value>, name: &str) -> &'a str {
    body.get(name).and_then(Value::as_str).unwrap_or_default()
}
