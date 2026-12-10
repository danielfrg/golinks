use laravel::inertia;
use laravel::prelude::*;
use laravel::validation::InvalidInput;

use crate::actions::{backups, links};

#[laravel::input]
#[validate(anyone)]
pub struct NewImport {
    /// The JSON lines of `Export links`.
    links: Option<String>,
    /// The CSV of `Export history`, if any.
    stats: Option<String>,
}

/// Imports a backup chosen in the browser; the page shows the counts flashed as `import`.
pub async fn store(Valid(form): Valid<NewImport>) -> laravel::Result<Redirect> {
    if links::read_only() {
        laravel::abort!(405, "Golinks is read-only");
    }
    let text = form.links.unwrap_or_default();
    match backups::import(&text, form.stats.as_deref()).await {
        Ok(result) => {
            inertia::flash("import", result)?;
            Ok(Redirect::back())
        }
        Err(backups::Error::Invalid(message)) => {
            let mut errors = InvalidInput::new();
            errors.add("links", format!("Invalid backup: {message}"));
            Err(errors.into())
        }
        Err(backups::Error::Database(error)) => Err(error),
    }
}
