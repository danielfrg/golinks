//! Importing backups from the command line. Go: `TestImportCommand`.

use app::actions::links;
use laravel::testing::prelude::*;

fn scratch(name: &str) -> std::path::PathBuf {
    let dir = std::env::temp_dir().join(format!("golinks-import-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    let path = dir.join(name);
    let _ = std::fs::remove_file(&path);
    path
}

// Go: TestImportCommand.
#[laravel::test]
async fn the_import_command_reads_backup_files(app: Application) {
    let snapshot = scratch("links.jsonl");
    std::fs::write(
        &snapshot,
        r#"{"short":"wiki","long":"https://wiki.test/","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":0}"#,
    )
    .unwrap();
    app.command_args(["import", "--links", snapshot.to_str().unwrap()])
        .await
        .assert_successful()
        .assert_output_contains("Imported 1 links; skipped 0 existing links.");
    app.command("import").await.assert_failed();
    assert_eq!(links::get("wiki").await.unwrap().long, "https://wiki.test/");
}
