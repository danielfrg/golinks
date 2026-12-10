use laravel::prelude::*;

use crate::actions::backups;

/// `Export links`: every link as JSON lines.
pub async fn links() -> laravel::Result<Response> {
    let body = backups::export()
        .await
        .map_err(|_| laravel::Error::msg("Could not export links"))?;

    Ok(body.with_headers([
        ("content-type", "application/x-ndjson"),
        ("content-disposition", r#"attachment; filename="golinks.jsonl""#),
    ]))
}

/// `Export history`: every minute's visit count as CSV.
pub async fn history() -> laravel::Result<Response> {
    let body = backups::export_stats()
        .await
        .map_err(|_| laravel::Error::msg("Could not export click counts"))?;

    Ok(body.with_headers([
        ("content-type", "text/csv"),
        ("content-disposition", r#"attachment; filename="golinks-stats.csv""#),
    ]))
}
