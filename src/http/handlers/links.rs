use laravel::inertia::{self, Page, props};

/// The directory of links.
pub async fn index() -> Page {
    inertia::render("Links/Index", props! {})
}
