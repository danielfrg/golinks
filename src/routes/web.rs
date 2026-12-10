use laravel::http::middleware::LimitBody;
use laravel::prelude::*;

use crate::actions::backups::MAX_IMPORT_BODY;
use crate::http::handlers::{imports, links};

/// The page and the changes it makes. Internal routes live under `/_/`, so every other name is
/// free for a short link.
pub fn routes(route: &mut Router) {
    route.get("/", links::index);
    route.post("/_/links", links::store);
    route.put("/_/links/{short}", links::update);
    route.delete("/_/links/{short}", links::destroy);
    route
        .post("/_/imports", imports::store)
        .middleware(LimitBody::bytes(MAX_IMPORT_BODY));
}
