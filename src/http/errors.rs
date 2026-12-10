//! Error responses outside the page keep the Go app's shapes: plain text for the redirects and
//! the routes under `/_/`, problem JSON for `/_/api`, and the MCP SDK's text for `/_/mcp`.

use laravel::http::Method;
use laravel::prelude::*;

use crate::http::handlers::api;
use crate::http::handlers::compat::{not_found, text};

/// The page's own routes, whose errors the page shows.
const PAGE_ROUTES: [&str; 2] = ["/_/links", "/_/imports"];

pub fn respond(response: Response, error: &laravel::Error, request: &Request) -> Response {
    let path = request.path();
    let status = response.status();
    let is_page = path == "/" && *request.method() == Method::GET
        || PAGE_ROUTES
            .iter()
            .any(|route| path == *route || path.starts_with(&format!("{route}/")));
    if is_page {
        return response;
    }
    let message = error.to_string();
    let invalid_json = status == StatusCode::BAD_REQUEST && message.starts_with("Invalid JSON body: ");
    let content = request.content().map(|bytes| bytes.as_ref()).unwrap_or_default();
    let reason = message.trim_start_matches("Invalid JSON body: ");

    if path == "/_/mcp" {
        let answer = match status {
            _ if invalid_json => text(
                StatusCode::BAD_REQUEST,
                &format!("malformed payload: unmarshaling jsonrpc message: {reason}"),
            ),
            StatusCode::PAYLOAD_TOO_LARGE => text(
                status,
                &format!("request body exceeds {} bytes", crate::http::handlers::mcp::MAX_BODY),
            ),
            _ => return response,
        };
        return answer.with_header("cache-control", "no-store");
    }
    if path == "/_" || path.starts_with("/_/") {
        return match status {
            _ if invalid_json && path.starts_with("/_/api/") => api::malformed(content, reason),
            StatusCode::PAYLOAD_TOO_LARGE if path.starts_with("/_/api/") => api::too_large(path),
            StatusCode::NOT_FOUND => not_found(),
            StatusCode::METHOD_NOT_ALLOWED => with_allow(text(status, "Method Not Allowed"), &response),
            _ => response,
        };
    }
    // Every other path is a short link, which answers only GET and HEAD.
    match status {
        StatusCode::NOT_FOUND | StatusCode::METHOD_NOT_ALLOWED
            if !matches!(*request.method(), Method::GET | Method::HEAD) =>
        {
            text(StatusCode::METHOD_NOT_ALLOWED, "Method not allowed").with_header("allow", "GET, HEAD")
        }
        _ => response,
    }
}

/// Go lists the allowed methods sorted, separated by `, `.
fn with_allow(answer: Response, original: &Response) -> Response {
    let Some(allow) = original.headers().get("allow").and_then(|allow| allow.to_str().ok()) else {
        return answer;
    };
    let mut methods: Vec<&str> = allow.split(',').map(str::trim).collect();
    methods.sort_unstable();
    let allow = methods.join(", ");
    answer.with_header("allow", allow)
}
