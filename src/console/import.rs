use std::path::PathBuf;

use laravel::console::{Console, command};

use crate::actions::backups;

/// Import a backup: the links of `Export links` and, optionally, the history of `Export
/// history`. Existing links are skipped; an invalid backup imports nothing.
#[command("import")]
pub async fn import(
    /// The JSON-lines file of links.
    #[arg(long)]
    links: PathBuf,
    /// The CSV file of visit history.
    #[arg(long)]
    stats: Option<PathBuf>,
    console: &mut Console,
) -> laravel::Result<()> {
    let links = std::fs::read_to_string(&links)?;
    let stats = stats.map(std::fs::read_to_string).transpose()?;
    super::migrate_new().await?;

    let result = backups::import(&links, stats.as_deref())
        .await
        .map_err(|error| laravel::Error::msg(error.to_string()))?;
    console.line(format!(
        "Imported {} links; skipped {} existing links.",
        result.imported, result.skipped
    ));
    if result.skipped_stats > 0 {
        console.line(format!(
            "Skipped {} stats rows for links absent from the snapshot.",
            result.skipped_stats
        ));
    }

    Ok(())
}
