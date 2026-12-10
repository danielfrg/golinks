//! Importing backups from the command line (Go: `TestImportCommand`), and the one-time import of
//! the Go app's database (Go: `TestExistingDatabaseUpgrade`, `TestDatabaseUpgradeFailureLeavesDataIntact`).

use app::actions::links;
use laravel::testing::prelude::*;
use laravel::time::Timestamp;
use rusqlite::Connection;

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

/// A database in the shape the Go app (and the app before it) left behind.
fn old_database(name: &str, extra_clicks: Option<&str>) -> String {
    let path = scratch(name);
    let old = Connection::open(&path).unwrap();
    old.execute_batch(
        "CREATE TABLE Links(ID TEXT PRIMARY KEY,Short TEXT NOT NULL,Long TEXT NOT NULL,Created INTEGER NOT NULL,LastEdit INTEGER NOT NULL,Owner TEXT NOT NULL DEFAULT '');
         CREATE TABLE Stats(ID TEXT NOT NULL,Created INTEGER NOT NULL,Clicks INTEGER);
         INSERT INTO Links VALUES('wiki','Wiki','https://example.org/',1654294500,1654294560,'');
         INSERT INTO Stats VALUES('wiki',1654294500,3),('wiki',1654294500,4),('wiki',1654294560,NULL),('deleted',1654294500,5);",
    )
    .unwrap();
    if let Some(clicks) = extra_clicks {
        old.execute("INSERT INTO Stats VALUES('wiki',1654294620,?1)", [clicks])
            .unwrap();
    }
    path.to_string_lossy().into_owned()
}

// Go: TestExistingDatabaseUpgrade.
#[laravel::test]
async fn the_go_database_imports_with_its_history(app: Application) {
    let path = old_database("golink.db", None);
    app.command_args(["import:legacy", &path])
        .await
        .assert_successful()
        .assert_error_output_contains("Left out 1 history rows");

    let wiki = links::get("wiki").await.unwrap();
    assert_eq!(wiki.short, "Wiki");
    assert_eq!(wiki.clicks, 7);
    assert_eq!(wiki.created.as_second(), 1_654_294_500);
    assert_eq!(wiki.last_edit.as_second(), 1_654_294_560);
    links::record_click("wiki", Timestamp::from_second(1_654_294_500).unwrap())
        .await
        .unwrap();
    assert_eq!(links::get("wiki").await.unwrap().clicks, 8);

    links::delete("wiki").await.unwrap();
    links::insert("wiki", "https://example.org/new").await.unwrap();
    assert_eq!(links::get("wiki").await.unwrap().clicks, 0, "deleted history returned");

    app.command_args(["import:legacy", &path]).await.assert_failed();
    // As a step of every start, it imports once and then leaves the links alone.
    app.command_args(["import:legacy", "--if-empty", &path])
        .await
        .assert_successful()
        .assert_error_output_contains("nothing to import");
    assert_eq!(links::get("wiki").await.unwrap().long, "https://example.org/new");
}

// Go: TestDatabaseUpgradeFailureLeavesDataIntact.
#[laravel::test]
async fn invalid_go_history_imports_nothing_and_leaves_the_file_alone(app: Application) {
    let path = old_database("invalid.db", Some("invalid"));
    app.command_args(["import:legacy", &path]).await.assert_failed();
    assert!(links::list().await.unwrap().is_empty());

    let old = Connection::open(&path).unwrap();
    let rows: i64 = old
        .query_row("SELECT COUNT(*) FROM Stats", [], |row| row.get(0))
        .unwrap();
    assert_eq!(rows, 5);
}
