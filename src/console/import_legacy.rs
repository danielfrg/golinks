//! Temporary: copies the database of the Go app this one replaces. Delete it, its test and the
//! `rusqlite` dependency once the production database has been imported.

use laravel::console::{Console, command};
use laravel::db;
use laravel::time::Timestamp;
use rusqlite::{Connection, OpenFlags};

/// Import the links and visit history of the Go app's database (golink.db), which is only read.
/// The database being imported into must have no links; with `--if-empty`, a database that
/// already has links is left alone and the command succeeds, so it can run on every start.
///
/// Links keep their stored names, destinations and times as they are. History is summed per
/// link and minute; history of links that no longer exist is not carried over.
#[command("import:legacy")]
pub async fn import_legacy(
    /// The Go app's database file.
    path: String,
    /// Do nothing, successfully, when the database already has links.
    #[arg(long)]
    if_empty: bool,
    console: &mut Console,
) -> laravel::Result<()> {
    super::migrate_new().await?;
    let existing = db::query!("SELECT COUNT(*) FROM links")
        .scalar::<i64>()
        .await?
        .unwrap_or(0);
    if existing > 0 && if_empty {
        console.info("This database already has links; nothing to import.");
        return Ok(());
    }
    if existing > 0 {
        console.error("This database already has links. Import into an empty one.");
        return Err(laravel::Error::msg("the database is not empty"));
    }

    let legacy = read(&path).map_err(|error| laravel::Error::msg(format!("could not read {path}: {error}")))?;
    let clicks: i64 = legacy.history.iter().map(|row| row.2).sum();
    console.info(format!(
        "Read {} links and {} minutes of history ({clicks} visits).",
        legacy.links.len(),
        legacy.history.len()
    ));

    db::transaction(async |_| {
        for (key, short, long, created, edited) in &legacy.links {
            let (created, edited) = (Timestamp::from_second(*created)?, Timestamp::from_second(*edited)?);
            db::query!(
                "INSERT INTO links (key, short, long, created_at, updated_at) VALUES ({key}, {short}, {long}, {created}, {edited})"
            )
            .insert()
            .await?;
        }
        for (key, minute, clicks) in &legacy.history {
            let minute = Timestamp::from_second(*minute)?;
            db::query!(
                "INSERT INTO link_clicks (link_id, minute, clicks) SELECT id, {minute}, {clicks} FROM links WHERE key = {key}"
            )
            .insert()
            .await?;
        }
        Ok(())
    })
    .await?;

    if legacy.orphans > 0 {
        console.info(format!(
            "Left out {} history rows of links that no longer exist.",
            legacy.orphans
        ));
    }
    console.success("Imported.");

    Ok(())
}

struct Legacy {
    links: Vec<(String, String, String, i64, i64)>,
    history: Vec<(String, i64, i64)>,
    orphans: i64,
}

/// The Go app's tables, read the way its upgrade read them: history rows that are not integers
/// stop the import, and duplicate minutes of a link are summed.
fn read(path: &str) -> rusqlite::Result<Legacy> {
    let old = Connection::open_with_flags(path, OpenFlags::SQLITE_OPEN_READ_ONLY)?;

    let invalid: i64 = old.query_row(
        "SELECT COUNT(*) FROM Stats s JOIN Links l ON l.ID = s.ID
         WHERE typeof(s.Created) != 'integer' OR s.Clicks < 0 OR (s.Clicks IS NOT NULL AND typeof(s.Clicks) != 'integer')",
        [],
        |row| row.get(0),
    )?;
    if invalid > 0 {
        return Err(rusqlite::Error::InvalidParameterName(format!(
            "cannot import click history: {invalid} invalid rows"
        )));
    }

    let links = old
        .prepare("SELECT ID, Short, Long, Created, LastEdit FROM Links ORDER BY ID")?
        .query_map([], |row| {
            Ok((row.get(0)?, row.get(1)?, row.get(2)?, row.get(3)?, row.get(4)?))
        })?
        .collect::<rusqlite::Result<_>>()?;
    let history = old
        .prepare(
            "SELECT s.ID, s.Created, SUM(COALESCE(s.Clicks, 0)) FROM Stats s JOIN Links l ON l.ID = s.ID
             GROUP BY s.ID, s.Created ORDER BY s.Created, s.ID",
        )?
        .query_map([], |row| Ok((row.get(0)?, row.get(1)?, row.get(2)?)))?
        .collect::<rusqlite::Result<_>>()?;
    let orphans = old.query_row(
        "SELECT COUNT(*) FROM Stats s WHERE NOT EXISTS (SELECT 1 FROM Links l WHERE l.ID = s.ID)",
        [],
        |row| row.get(0),
    )?;

    Ok(Legacy {
        links,
        history,
        orphans,
    })
}
