use laravel::inertia;
use laravel::prelude::*;

use crate::http::handlers::{compat, exports, health, redirects};
use crate::http::middleware::HandleInertiaRequests;

/// Routes without a session: probes, downloads, the old app's routes and the redirects.
pub fn routes(route: &mut Router) {
    route.get("/_/readyz", health::ready);
    route.get("/_/export", exports::links);
    route.get("/_/export-stats", exports::history);
    route.get("/_/detail/{short}", compat::detail);
    route.get("/_/all", compat::all);
    route.get("/_/search", compat::search);
    route.get("/_/help", compat::help);
    route.get("/_/opensearch", compat::opensearch);

    // An unknown name renders the page, so it can be created.
    route
        .fallback(redirects::show)
        .middleware(inertia::middleware(HandleInertiaRequests));
}
