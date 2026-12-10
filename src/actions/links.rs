//! The link operations every caller shares (the web pages, `/_/api`, MCP and the redirects), with
//! the same validation and the same errors.

use laravel::db;
use laravel::time::Timestamp;
use serde::Serialize;

use crate::config::golinks::Golinks;
use crate::links::{self, Environment, url};

/// A short link as every caller sees it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, db::FromRow)]
pub struct Link {
    pub short: String,
    pub long: String,
    #[serde(serialize_with = "go_time")]
    #[db(rename = "created_at")]
    pub created: Timestamp,
    #[serde(rename = "lastEdit", serialize_with = "go_time")]
    #[db(rename = "updated_at")]
    pub last_edit: Timestamp,
    pub clicks: i64,
}

/// A time the way Go's `encoding/json` writes one stored to the second.
pub fn go_time<S: serde::Serializer>(time: &Timestamp, serializer: S) -> std::result::Result<S::Ok, S::Error> {
    serializer.serialize_str(&format_time(*time))
}

pub fn format_time(time: Timestamp) -> String {
    time.strftime("%Y-%m-%dT%H:%M:%SZ").to_string()
}

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("Link not found")]
    NotFound,
    #[error("A link with that name already exists (case and hyphens are ignored)")]
    Conflict,
    #[error("Golinks is read-only")]
    ReadOnly,
    /// A name or destination that fails validation, with the reason.
    #[error("{0}")]
    Invalid(String),
    #[error("{0}")]
    Database(laravel::Error),
}

pub type Result<T> = std::result::Result<T, Error>;

impl From<laravel::Error> for Error {
    fn from(error: laravel::Error) -> Self {
        Self::Database(error)
    }
}

/// Whether the app only serves links (`GOLINKS_READONLY`).
pub fn read_only() -> bool {
    laravel::config().section::<Golinks>().is_read_only().unwrap_or(true)
}

/// The current time, to the second the database keeps.
pub fn now() -> Timestamp {
    Timestamp::from_second(laravel::now().timestamp().as_second()).unwrap_or(Timestamp::UNIX_EPOCH)
}

/// Every link, by name ignoring case.
pub async fn list() -> Result<Vec<Link>> {
    let links = db::query!(
        "SELECT l.short, l.long, l.created_at, l.updated_at,
            COALESCE((SELECT SUM(c.clicks) FROM link_clicks c WHERE c.link_id = l.id), 0) AS clicks
         FROM links l ORDER BY l.short COLLATE NOCASE, l.short"
    )
    .select_as::<Link>()
    .await?;

    Ok(links)
}

/// The link with this name; case and hyphens are ignored.
pub async fn get(short: &str) -> Result<Link> {
    let key = links::normalize(short);
    db::query!(
        "SELECT l.short, l.long, l.created_at, l.updated_at,
            COALESCE((SELECT SUM(c.clicks) FROM link_clicks c WHERE c.link_id = l.id), 0) AS clicks
         FROM links l WHERE l.key = {key}"
    )
    .select_one_as::<Link>()
    .await?
    .ok_or(Error::NotFound)
}

/// Creates a link, unless one with the same normalized name exists.
pub async fn create(short: &str, long: &str) -> Result<Link> {
    if read_only() {
        return Err(Error::ReadOnly);
    }
    insert(short, long).await
}

/// Creates a link without the read-only check: the store under the service, as in the Go app.
pub async fn insert(short: &str, long: &str) -> Result<Link> {
    links::validate_short(short).map_err(Error::Invalid)?;
    links::validate_destination(long).map_err(Error::Invalid)?;
    let key = links::normalize(short);
    let now = now();
    let inserted = db::query!(
        "INSERT INTO links (key, short, long, created_at, updated_at) VALUES ({key}, {short}, {long}, {now}, {now})
         ON CONFLICT (key) DO NOTHING"
    )
    .insert()
    .await?;
    if inserted.rows_affected() == 0 {
        return Err(Error::Conflict);
    }
    get(short).await
}

/// Replaces a link's destination. Its name and creation time stay.
pub async fn update(short: &str, long: &str) -> Result<Link> {
    if read_only() {
        return Err(Error::ReadOnly);
    }
    links::validate_destination(long).map_err(Error::Invalid)?;
    let key = links::normalize(short);
    let now = now();
    let updated = db::query!("UPDATE links SET long = {long}, updated_at = {now} WHERE key = {key}")
        .update()
        .await?;
    if updated == 0 {
        return Err(Error::NotFound);
    }
    get(short).await
}

/// Deletes a link and its visit history.
pub async fn delete(short: &str) -> Result<()> {
    let key = links::normalize(short);
    let deleted = db::query!("DELETE FROM links WHERE key = {key}").delete().await?;
    if deleted == 0 {
        return Err(Error::NotFound);
    }
    Ok(())
}

/// Counts a visit in the minute it happened.
pub async fn record_click(short: &str, at: Timestamp) -> Result<()> {
    let key = links::normalize(short);
    let minute = Timestamp::from_second(at.as_second().div_euclid(60) * 60).map_err(laravel::Error::from)?;
    db::query!(
        "INSERT INTO link_clicks (link_id, minute, clicks) SELECT id, {minute}, 1 FROM links WHERE key = {key}
         ON CONFLICT (link_id, minute) DO UPDATE SET clicks = clicks + 1"
    )
    .insert()
    .await?;
    Ok(())
}

/// The link a visit to `short` means: the name itself, or, when there is none, the name without
/// the punctuation a sentence may leave after it (`go/wiki.` is `go/wiki`).
pub async fn find_visited(short: &str) -> Result<Link> {
    match get(short).await {
        Err(Error::NotFound) => {
            let trimmed = short.trim_end_matches(['.', ',', '(', ')', '[', ']', '{', '}']);
            if trimmed == short {
                return Err(Error::NotFound);
            }
            get(trimmed).await
        }
        found => found,
    }
}

/// Where a link would redirect, without visiting it.
pub async fn resolve(short: &str, path: &str, query: &url::Values) -> Result<String> {
    let link = find_visited(short).await?;
    expand(&link.long, path, query)
}

/// Expands a destination with the rest of a visit's path and its query string.
pub fn expand(long: &str, path: &str, query: &url::Values) -> Result<String> {
    let environment = Environment {
        path: path.to_owned(),
        query: query.clone(),
        now: go_now(),
    };
    links::expand(long, &environment)
        .map(|url| url.to_string())
        .map_err(Error::Invalid)
}

/// The time a destination template sees, to the nanosecond like Go's `time.Now()`.
fn go_now() -> links::Time {
    let now = laravel::now().timestamp();
    links::Time::from_unix(now.as_second(), u32::try_from(now.subsec_nanosecond()).unwrap_or(0))
}

/// The URL a short link is shown and shared as.
pub fn public_url(short: &str) -> String {
    let origin = &laravel::config().app.url;
    format!("{}/{}", origin.trim_end_matches('/'), url::path_escape(short))
}
