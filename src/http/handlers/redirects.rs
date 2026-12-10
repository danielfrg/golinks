//! Every path that is not the page or under `/_/` is a short link: `/name` redirects to the
//! link's destination, with the rest of the path and the query string expanded into it.

use laravel::http::Method;
use laravel::prelude::*;

use super::compat::{accepts_html, found, not_found, text};
use crate::actions::links::{self, Error};
use crate::links::url;

pub async fn show(request: Request) -> laravel::Result<Response> {
    // Go's server answers a path with an invalid escape before any handler runs...
    let Ok(path) = url::path_unescape(request.path()) else {
        return Ok(text(StatusCode::BAD_REQUEST, "Bad Request"));
    };
    if path == "/_" || path.starts_with("/_/") {
        return Ok(not_found());
    }
    let rest = path.strip_prefix('/').unwrap_or(&path);
    let (short, remainder) = rest.split_once('/').unwrap_or((rest, ""));
    if let Some(details) = short.strip_suffix('+') {
        return Ok(found(&format!("/_/detail/{details}")));
    }

    let link = match links::find_visited(short).await {
        Ok(link) => link,
        Err(Error::NotFound) if accepts_html(&request) => {
            let page = super::links::page().await?.with_status(StatusCode::NOT_FOUND);
            // The page keeps the referrer within the app, as `/` does.
            return Ok(page.into_response().with_header("referrer-policy", "same-origin"));
        }
        Err(Error::NotFound) => return Ok(not_found()),
        Err(error) => {
            tracing::error!(%error, "resolve link");
            return Ok(text(
                StatusCode::INTERNAL_SERVER_ERROR,
                "Could not resolve link. Try again.",
            ));
        }
    };
    let (query, _) = url::parse_query(request.uri().query().unwrap_or_default());
    let destination = match links::expand(&link.long, remainder, &query) {
        Ok(destination) => destination,
        Err(error) => return Ok(text(StatusCode::UNPROCESSABLE_ENTITY, &error.to_string())),
    };
    if request.method() == Method::GET
        && let Err(error) = links::record_click(&link.short, links::now()).await
    {
        tracing::error!(%error, "record click");
    }

    Ok(found(&destination).with_header("cache-control", "no-store"))
}
