use laravel::inertia::{self, Page, props};
use laravel::prelude::*;
use laravel::validation::InvalidInput;

use crate::actions::links::{self, Error};

/// The directory of links, with the editor, help and import over it. Which of those is open
/// lives in the URL and is read by the page.
pub async fn index() -> laravel::Result<Page> {
    page().await
}

/// The directory as an unknown short name shows it: with a `404`, ready to create the name.
pub async fn page() -> laravel::Result<Page> {
    let links = links::list().await?;
    let public_url = crate::public_origin(&laravel::config().app.url).unwrap_or_default();

    Ok(inertia::render(
        "Links/Index",
        props! {
            links,
            publicUrl => public_url,
            readOnly => links::read_only(),
        },
    ))
}

#[laravel::input]
#[validate(anyone)]
pub struct NewLink {
    short: Option<String>,
    long: Option<String>,
}

#[laravel::input]
#[validate(anyone)]
pub struct EditLink {
    long: Option<String>,
}

pub async fn store(Valid(form): Valid<NewLink>) -> laravel::Result<Redirect> {
    let short = form.short.unwrap_or_default();
    let long = form.long.unwrap_or_default();
    links::create(&short, &long).await.map_err(field_error)?;

    Ok(Redirect::back())
}

pub async fn update(Params(short): Params<String>, Valid(form): Valid<EditLink>) -> laravel::Result<Redirect> {
    let long = form.long.unwrap_or_default();
    links::update(&short, &long).await.map_err(field_error)?;

    Ok(Redirect::back())
}

pub async fn destroy(Params(short): Params<String>) -> laravel::Result<Redirect> {
    if links::read_only() {
        laravel::abort!(405, "Golinks is read-only");
    }
    links::delete(&short).await.map_err(field_error)?;

    Ok(Redirect::back())
}

/// The editor shows a failed save next to the field it concerns.
fn field_error(error: Error) -> laravel::Error {
    match error {
        Error::Conflict => invalid_error("short", Error::Conflict.to_string()),
        Error::Invalid(message) if is_name_problem(&message) => invalid_error("short", message),
        Error::Invalid(message) => invalid_error("long", message),
        Error::NotFound => laravel::abort(404),
        Error::ReadOnly => laravel::abort(405),
        Error::Database(error) => error,
    }
}

fn is_name_problem(message: &str) -> bool {
    message.starts_with("Use letters") || message.starts_with("The name _")
}

fn invalid_error(field: &str, message: String) -> laravel::Error {
    let mut errors = InvalidInput::new();
    errors.add(field, message);
    errors.into()
}
