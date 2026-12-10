//! Routes kept from the app before this one: link details, the old directory and search URLs,
//! and the OpenSearch description browsers use to add go links as a search engine.

use laravel::prelude::*;
use serde::Serialize;

use crate::actions::backups::go_json;
use crate::actions::links::{self, Error, Link, format_time};
use crate::links::url::query_escape;

#[laravel::query]
pub struct Search {
    #[default]
    q: String,
}

/// A link's details: the editor in a browser, JSON otherwise.
pub async fn detail(Params(short): Params<String>, request: Request) -> laravel::Result<Response> {
    let link = match links::get(&short).await {
        Ok(link) => link,
        Err(Error::NotFound) => return Ok(not_found()),
        Err(_) => return Ok(text(StatusCode::INTERNAL_SERVER_ERROR, "Could not load link")),
    };
    if accepts_html(&request) {
        return Ok(redirect(&format!("/?edit={}", query_escape(&link.short))));
    }

    Ok(format!("{}\n", go_json(&Legacy::from(&link))).with_header("content-type", "application/json"))
}

pub async fn all() -> Response {
    redirect("/")
}

pub async fn search(Query(search): Query<Search>) -> Response {
    redirect(&format!("/?q={}", query_escape(&search.q)))
}

pub async fn help() -> Response {
    redirect("/?help=1")
}

pub async fn opensearch() -> Response {
    let origin = crate::public_origin(&laravel::config().app.url).unwrap_or_default();
    let template = xml_escape(&format!("{origin}/{{searchTerms}}"));
    let body = format!(
        "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<OpenSearchDescription xmlns=\"http://a9.com/-/spec/opensearch/1.1/\"><ShortName>Golinks</ShortName><Description>Golinks short links</Description><InputEncoding>UTF-8</InputEncoding><Url type=\"text/html\" template=\"{template}\"></Url></OpenSearchDescription>"
    );

    body.with_header("content-type", "application/opensearchdescription+xml")
}

/// The JSON of the old details route: Go's field names, capitalized.
#[derive(Serialize)]
#[serde(rename_all = "PascalCase")]
struct Legacy {
    short: String,
    long: String,
    created: String,
    last_edit: String,
    clicks: i64,
}

impl From<&Link> for Legacy {
    fn from(link: &Link) -> Self {
        Self {
            short: link.short.clone(),
            long: link.long.clone(),
            created: format_time(link.created),
            last_edit: format_time(link.last_edit),
            clicks: link.clicks,
        }
    }
}

pub fn accepts_html(request: &Request) -> bool {
    request
        .header("accept")
        .is_some_and(|accept| accept.to_lowercase().contains("text/html"))
}

/// A `302` to `location`, exactly as given.
pub fn found(location: &str) -> Response {
    match laravel::http::HeaderValue::from_bytes(location.as_bytes()) {
        Ok(location) => StatusCode::FOUND.with_header("location", location),
        Err(_) => text(StatusCode::INTERNAL_SERVER_ERROR, "Invalid redirect"),
    }
}

/// Go's `http.Redirect`: a `302` with a short HTML body that links to the page.
fn redirect(location: &str) -> Response {
    let body = format!("<a href=\"{}\">Found</a>.\n\n", xml_escape(location));
    body.with_status(StatusCode::FOUND)
        .with_headers([("location", location), ("content-type", "text/html; charset=utf-8")])
}

/// Go's `http.NotFound`.
pub fn not_found() -> Response {
    text(StatusCode::NOT_FOUND, "404 page not found")
}

/// Go's `http.Error`: plain text and a newline.
pub fn text(status: StatusCode, message: &str) -> Response {
    format!("{message}\n").with_status(status).with_headers([
        ("content-type", "text/plain; charset=utf-8"),
        ("x-content-type-options", "nosniff"),
    ])
}

fn xml_escape(s: &str) -> String {
    s.replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&#34;")
        .replace('\'', "&#39;")
}
