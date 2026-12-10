mod import;
mod import_legacy;
mod start;

use std::io::Write;

use laravel::process::{Output, Process};

/// Migrates a database that has never been migrated, so an import works on a new, empty one.
async fn migrate_new() -> laravel::Result<()> {
    if laravel::db::query!("SELECT COUNT(*) FROM migrations")
        .scalar::<i64>()
        .await
        .is_ok()
    {
        return Ok(());
    }
    migrate().await
}

/// Runs this binary's `migrate --force`.
async fn migrate() -> laravel::Result<()> {
    let binary = std::env::current_exe()?.to_string_lossy().into_owned();
    Process::new([binary.as_str(), "migrate", "--force"])
        .on_output(forward)
        .run()
        .await?
        .ensure_successful()?;

    Ok(())
}

fn forward(output: &Output) {
    let _ = std::io::stderr().write_all(output.bytes());
}
