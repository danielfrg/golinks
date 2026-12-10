use laravel::prelude::*;

use crate::http::handlers::links;

pub fn routes(route: &mut Router) {
    route.get("/", links::index);

    route.fallback(async || laravel::abort(404));
}
