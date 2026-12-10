mod handle_inertia_requests;

use laravel::http::{Method, Next, middleware};
use laravel::prelude::*;

use crate::actions::links;
use crate::config::golinks::Golinks;
use crate::http::handlers::api;
use crate::http::handlers::compat::text;
use crate::links::url::Url;

pub use handle_inertia_requests::HandleInertiaRequests;

/// A short link's destination must never learn which page or link led to it. The page's own
/// requests keep the referrer within the app, so a failed save returns to the open editor.
#[middleware]
pub async fn referrer_policy(request: Request, next: Next) -> Response {
    let response = next.run(request).await;
    if response.headers().contains_key("referrer-policy") {
        return response;
    }
    response.with_header("referrer-policy", "no-referrer")
}

/// The page and its changes send the referrer to the app itself, and nowhere else.
#[middleware]
pub async fn same_origin_referrer(request: Request, next: Next) -> Response {
    next.run(request).await.with_header("referrer-policy", "same-origin")
}

/// Guards changes through `/_/api`, which has no authentication: a browser page of another site
/// cannot send its header, its origin must be this host, and the body must be JSON.
#[middleware]
pub async fn guard_api(request: Request, next: Next) -> Response {
    if matches!(*request.method(), Method::GET | Method::HEAD | Method::OPTIONS) {
        return next.run(request).await;
    }
    if links::read_only() && request.path() != "/_/api/resolve" {
        return text(StatusCode::METHOD_NOT_ALLOWED, "Golinks is read-only");
    }
    if request.header("x-golink") != Some("1") {
        return text(StatusCode::FORBIDDEN, "X-Golink header is required");
    }
    if let Some(origin) = request.header("origin")
        && !same_host_origin(origin, request.header("host").unwrap_or_default())
    {
        return text(StatusCode::FORBIDDEN, "Origin does not match the request host");
    }
    if !is_json(request.header("content-type")) {
        return text(StatusCode::UNSUPPORTED_MEDIA_TYPE, "Use application/json");
    }
    if content_length(&request).is_some_and(|length| length > api::body_limit(request.path()).0) {
        return api::too_large(request.path());
    }
    next.run(request).await
}

fn content_length(request: &Request) -> Option<usize> {
    request.header("content-length")?.parse().ok()
}

/// Go's check of `/_/api` origins: an HTTP(S) origin of exactly the request's host.
fn same_host_origin(origin: &str, host: &str) -> bool {
    Url::parse(origin).is_ok_and(|url| {
        url.host == host
            && matches!(url.scheme.as_str(), "http" | "https")
            && url.user.is_none()
            && url.raw_query.is_empty()
            && url.fragment.is_empty()
            && matches!(url.path.as_str(), "" | "/")
    })
}

/// Whether a `Content-Type` is JSON, with any parameters.
pub fn is_json(content_type: Option<&str>) -> bool {
    content_type
        .and_then(|value| value.split(';').next())
        .is_some_and(|media| media.trim().eq_ignore_ascii_case("application/json"))
}

/// Guards `/_/mcp`, which has no authentication: it only answers on localhost and the hosts of
/// `GOLINKS_MCP_ALLOWED_HOSTS`, never to a web page of another site, and only to POST.
#[middleware]
pub async fn protect_mcp(request: Request, next: Next) -> Response {
    let authority = request.header("host").unwrap_or_default();
    let allowed =
        request_host(authority).is_some_and(|host| laravel::config().section::<Golinks>().allows_mcp_host(&host));
    let response = if !allowed {
        text(StatusCode::FORBIDDEN, "MCP host is not allowed")
    } else if !origin_allowed(&request, authority) {
        text(StatusCode::FORBIDDEN, "MCP origin is not allowed")
    } else if *request.method() != Method::POST {
        text(StatusCode::METHOD_NOT_ALLOWED, "Use Streamable HTTP POST for MCP").with_header("allow", "POST")
    } else if content_length(&request).is_some_and(|length| length > crate::http::handlers::mcp::MAX_BODY) {
        let limit = crate::http::handlers::mcp::MAX_BODY;
        text(
            StatusCode::PAYLOAD_TOO_LARGE,
            &format!("request body exceeds {limit} bytes"),
        )
    } else {
        next.run(request).await
    };

    if response.headers().contains_key("cache-control") {
        return response;
    }
    response.with_header("cache-control", "no-store")
}

/// A request's `Origin`, if it sent one, must be this exact HTTP(S) origin and nothing more.
fn origin_allowed(request: &Request, authority: &str) -> bool {
    let mut origins = request.headers().get_all("origin").iter();
    let Some(first) = origins.next() else { return true };
    if origins.next().is_some() {
        return false;
    }
    let Ok(origin) = first.to_str() else { return false };
    if origin.contains('#') {
        return false;
    }
    Url::parse(origin).is_ok_and(|url| {
        matches!(url.scheme.as_str(), "http" | "https")
            && url.host.eq_ignore_ascii_case(authority)
            && url.user.is_none()
            && url.path.is_empty()
            && url.raw_query.is_empty()
            && !url.force_query
            && url.fragment.is_empty()
    })
}

/// The host of a request's authority, lowercased, if the authority is well formed: a hostname or
/// IP address (IPv6 in brackets) with an optional port, and nothing else.
pub fn request_host(authority: &str) -> Option<String> {
    let url = Url::parse(&format!("http://{authority}")).ok()?;
    if url.host != authority || url.user.is_some() || !url.path.is_empty() || !url.raw_query.is_empty() {
        return None;
    }
    let (host, port) = split_host_port(&url.host);
    let host = host.to_lowercase();
    if !valid_host(&host) {
        return None;
    }
    match port {
        Some(port) => {
            let port: u32 = port.parse().ok()?;
            if !(1..=65535).contains(&port) {
                return None;
            }
        }
        None if authority.ends_with(':') => return None,
        None => {}
    }
    if host.contains(':') && !authority.starts_with('[') {
        return None;
    }
    Some(host)
}

fn split_host_port(host: &str) -> (&str, Option<&str>) {
    if let Some(rest) = host.strip_prefix('[') {
        let (address, after) = rest.split_once(']').unwrap_or((rest, ""));
        return (address, after.strip_prefix(':').filter(|port| !port.is_empty()));
    }
    match host.rsplit_once(':') {
        Some((name, port)) if !name.contains(':') => (name, (!port.is_empty()).then_some(port)),
        _ => (host, None),
    }
}

/// An exact DNS name or IP address: never a URL, a wildcard or a port.
pub fn valid_host(host: &str) -> bool {
    if host.parse::<std::net::IpAddr>().is_ok() {
        return true;
    }
    if host.is_empty() || host.len() > 253 {
        return false;
    }
    host.split('.').all(|label| {
        !label.is_empty()
            && label.len() <= 63
            && !label.starts_with('-')
            && !label.ends_with('-')
            && label
                .bytes()
                .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == b'-')
    })
}

/// Go's `ParseAllowedHosts`: a comma-separated list of exact hostnames or IP addresses.
pub fn parse_allowed_hosts(value: &str) -> Result<Vec<String>, String> {
    if value.trim().is_empty() {
        return Ok(Vec::new());
    }
    value
        .split(',')
        .map(|part| {
            let host = part.trim().to_lowercase();
            let host = host
                .strip_prefix('[')
                .and_then(|h| h.strip_suffix(']'))
                .map_or(host.clone(), str::to_owned);
            if valid_host(&host) {
                Ok(host)
            } else {
                Err("MCP allowed hosts must contain exact hostnames or IP addresses".to_owned())
            }
        })
        .collect()
}
