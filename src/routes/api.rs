use laravel::http::middleware::LimitBody;
use laravel::prelude::*;

use crate::actions::backups::MAX_IMPORT_BODY;
use crate::http::handlers::api::{imports, links, resolutions, settings};
use crate::http::middleware::guard_api;

/// `/_/api`, for scripts: no session, guarded by `guard_api` instead.
pub fn routes(route: &mut Router) {
    route.prefix("/_/api").middleware(guard_api).group(|route| {
        route.get("/links", links::index);
        route.post("/links", links::store);
        route.get("/links/{short}", links::show);
        route.put("/links/{short}", links::update);
        route.delete("/links/{short}", links::destroy);
        route.get("/settings", settings::show);
        route.post("/resolve", resolutions::store);
        // Room for the largest import, so the guard can answer an oversized one itself...
        route
            .post("/import", imports::store)
            .middleware(LimitBody::bytes(MAX_IMPORT_BODY + 1024 * 1024));
    });
}
