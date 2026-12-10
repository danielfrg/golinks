mod handle_inertia_requests;

use laravel::http::{Next, middleware};
use laravel::prelude::*;

pub use handle_inertia_requests::HandleInertiaRequests;

/// A short link's destination must never learn which page or link led to it.
#[middleware]
pub async fn referrer_policy(request: Request, next: Next) -> Response {
    next.run(request).await.with_header("referrer-policy", "no-referrer")
}
