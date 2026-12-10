//! Short names and destinations, free of the framework: how a name is normalized and validated,
//! and how a destination expands into the URL a visit redirects to. Each rule follows the Go app
//! this one replaces, so existing links behave exactly as they did.

pub mod template;
pub mod time;
pub mod url;

use template::{Env, Template};
pub use time::Time;
use url::{Url, Values};

/// The largest destination, before and after expansion.
pub const MAX_DESTINATION: usize = 64 * 1024;

const TOO_LARGE: &str = "Destination exceeds 64 KiB";

/// What a destination expands with: the path after the short name, its query string and the time.
#[derive(Debug, Clone)]
pub struct Environment {
    pub path: String,
    pub query: Values,
    pub now: Time,
}

/// The stored key of a short name: lowercase, without hyphens. `Meeting-Notes` and `meetingnotes`
/// are the same link.
pub fn normalize(short: &str) -> String {
    short.to_lowercase().replace('-', "")
}

/// Letters, numbers, underscores, hyphens and periods, starting with a letter, number or
/// underscore. `_` alone is reserved for internal routes.
pub fn validate_short(short: &str) -> Result<(), String> {
    if normalize(short) == "_" {
        return Err("The name _ is reserved for internal routes".into());
    }
    let word = |c: char| c.is_ascii_alphanumeric() || c == '_';
    let mut chars = short.chars();
    if !chars.next().is_some_and(word) || !chars.all(|c| word(c) || c == '-' || c == '.') {
        return Err(
            "Use letters, numbers, underscores, hyphens or periods; start with a letter, number or underscore".into(),
        );
    }

    Ok(())
}

/// A destination is an HTTP(S) or relative URL, or a Go template that expands to one.
pub fn validate_destination(destination: &str) -> Result<(), String> {
    if destination.trim().is_empty() {
        return Err("Enter a destination".into());
    }
    if has_controls(destination) {
        return Err("Destination cannot contain control characters".into());
    }
    if let Err(problem) = Template::parse(destination) {
        return Err(format!("Invalid Go template: {problem}"));
    }
    if destination.contains("{{") {
        return Ok(());
    }

    destination_url(destination).map(drop)
}

/// The URL a visit redirects to. A destination without a template gets the rest of the path
/// appended; the visit's query string is merged into the destination's.
pub fn expand(destination: &str, environment: &Environment) -> Result<Url, String> {
    validate_destination(destination)?;
    let destination = if destination.contains("{{") {
        destination.to_owned()
    } else if destination.ends_with('/') {
        format!("{destination}{{{{.Path}}}}")
    } else {
        format!("{destination}{{{{with .Path}}}}/{{{{.}}}}{{{{end}}}}")
    };
    let template = Template::parse(&destination)?;
    let env = Env {
        path: environment.path.clone(),
        now: environment.now,
        query: environment.query.clone(),
    };
    let expanded = template
        .execute(env, MAX_DESTINATION, TOO_LARGE)
        .map_err(|problem| format!("Could not expand destination: {problem}"))?;
    let mut url = destination_url(&expanded)?;
    if !environment.query.is_empty() {
        let (mut query, problem) = url::parse_query(&url.raw_query);
        if problem.is_some() {
            return Err("Destination has an invalid query string".into());
        }
        for (key, values) in &environment.query {
            query.entry(key.clone()).or_default().extend(values.iter().cloned());
        }
        url.raw_query = url::encode_query(&query);
    }
    if url.to_string().len() > MAX_DESTINATION {
        return Err(TOO_LARGE.into());
    }

    Ok(url)
}

fn has_controls(s: &str) -> bool {
    s.chars().any(char::is_control)
}

fn destination_url(s: &str) -> Result<Url, String> {
    if has_controls(s) {
        return Err("Destination cannot contain control characters".into());
    }
    let url = Url::parse(s).map_err(|_| "Destination is not a valid URL".to_owned())?;
    let web = matches!(url.scheme.as_str(), "http" | "https");
    if !url.scheme.is_empty() && !web {
        return Err("Destination must use HTTP, HTTPS or a relative URL".into());
    }
    if web && url.host.is_empty() {
        return Err("Destination must include a hostname".into());
    }
    if s.is_empty() {
        return Err("Destination expanded to an empty URL".into());
    }

    Ok(url)
}
