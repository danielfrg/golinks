//! The Go app's `internal/store` tests (`sqlite_test.go`, `snapshots_test.go`), case for case.

use app::actions::backups::{self, ImportResult};
use app::actions::links::{self, Error};
use laravel::db;
use laravel::testing::prelude::*;
use laravel::time::Timestamp;

const SAMPLE_SNAPSHOT: &str = r#"{"short":"Meeting-Notes","long":"https://host/","created":"2022-06-03T22:15:29Z","lastEdit":"2022-06-04T22:15:29Z","clicks":7}"#;

async fn click_rows() -> i64 {
    db::query!("SELECT COUNT(*) FROM link_clicks")
        .scalar::<i64>()
        .await
        .unwrap()
        .unwrap_or(0)
}

// Go: TestPersistenceAndConflicts (persistence across a restart is checked by the container smoke).
#[laravel::test]
async fn names_conflict_regardless_of_case_and_hyphens(_app: Application) {
    let list = links::list().await.unwrap();
    assert!(list.is_empty());
    let created = links::insert("Meeting-Notes", "https://host/").await.unwrap();
    assert!(matches!(
        links::insert("MEETINGNOTES", "https://other/").await,
        Err(Error::Conflict)
    ));
    let updated = links::update("meetingnotes", "https://new/").await.unwrap();
    assert_eq!(updated.created, created.created);

    let clicks = (0..20).map(|_| links::record_click(&created.short, Timestamp::now()));
    for click in futures_like(clicks).await {
        click.unwrap();
    }
    let got = links::get("MEETINGNOTES").await.unwrap();
    assert_eq!(got.long, "https://new/");
    assert_eq!(got.clicks, 20);

    links::delete(&got.short).await.unwrap();
    assert!(matches!(links::get(&got.short).await, Err(Error::NotFound)));
    assert_eq!(click_rows().await, 0);
}

async fn futures_like<F: Future>(futures: impl Iterator<Item = F>) -> Vec<F::Output> {
    let mut out = Vec::new();
    for future in futures {
        out.push(future.await);
    }
    out
}

// Go: TestSnapshotsRoundTripAndIdempotence.
#[laravel::test]
async fn snapshots_round_trip_and_import_once(_app: Application) {
    let stats = "meetingnotes,1654294500,3\nmeetingnotes,1654294560,5\n";
    let result = backups::import(SAMPLE_SNAPSHOT, Some(stats)).await.unwrap();
    assert_eq!(result.imported, 1);
    let link = links::get("meetingnotes").await.unwrap();
    assert_eq!(link.clicks, 8);
    assert_eq!(link.created.as_second(), 1_654_294_529);

    let result = backups::import(SAMPLE_SNAPSHOT, Some(stats)).await.unwrap();
    assert_eq!(result.skipped, 1);
    assert_eq!(links::get("meetingnotes").await.unwrap().clicks, 8);

    let snapshot = backups::export().await.unwrap();
    let csv = backups::export_stats().await.unwrap();
    assert_eq!(csv, stats);
    db::query!("DELETE FROM links").delete().await.unwrap();
    backups::import(&snapshot, Some(&csv)).await.unwrap();
    assert_eq!(links::get(&link.short).await.unwrap(), link);

    let updated = links::update(&link.short, "https://new/").await.unwrap();
    assert_eq!(updated.created, link.created);
}

// Go: TestExportUsesApplicationFields.
#[laravel::test]
async fn exports_hold_only_link_fields(_app: Application) {
    links::insert("wiki", "https://example.org/").await.unwrap();
    let out = backups::export().await.unwrap();
    let record: serde_json::Map<String, serde_json::Value> = serde_json::from_str(out.trim()).unwrap();
    let fields: Vec<&str> = record.keys().map(String::as_str).collect();
    assert_eq!(fields.len(), 5, "{out}");
    for field in ["short", "long", "created", "lastEdit", "clicks"] {
        assert!(record.contains_key(field), "missing {field} in {out}");
    }
    assert!(out.ends_with('\n'));
}

// Go: TestLinksOnlyExportImportPreservesData.
#[laravel::test]
async fn links_only_backups_keep_click_counts(_app: Application) {
    backups::import(SAMPLE_SNAPSHOT, None).await.unwrap();
    let out = backups::export().await.unwrap();
    let expected = links::get("meetingnotes").await.unwrap();
    db::query!("DELETE FROM links").delete().await.unwrap();

    backups::import(&out, None).await.unwrap();
    assert_eq!(links::get("meetingnotes").await.unwrap(), expected);
    let result = backups::import(&out, None).await.unwrap();
    assert_eq!(
        result,
        ImportResult {
            imported: 0,
            skipped: 1,
            skipped_stats: 0
        }
    );
    assert_eq!(
        links::get("meetingnotes").await.unwrap().clicks,
        expected.clicks,
        "repeat import duplicated clicks"
    );
}

// Go: TestSnapshotFailuresAreAtomic.
#[laravel::test]
async fn invalid_backups_import_nothing(_app: Application) {
    for input in [
        format!("{SAMPLE_SNAPSHOT}\n{{broken"),
        format!(
            "{SAMPLE_SNAPSHOT}\n{}",
            SAMPLE_SNAPSHOT.replace("Meeting-Notes", "meetingnotes")
        ),
        SAMPLE_SNAPSHOT.replace("https://host/", "javascript:alert(1)"),
    ] {
        assert!(
            matches!(backups::import(&input, None).await, Err(backups::Error::Invalid(_))),
            "accepted {input}"
        );
        assert!(links::list().await.unwrap().is_empty(), "partial import");
    }
    let invalid_csv = backups::import(SAMPLE_SNAPSHOT, Some("meetingnotes,not-a-number,4")).await;
    assert!(matches!(invalid_csv, Err(backups::Error::Invalid(_))));
    assert!(links::list().await.unwrap().is_empty(), "partial CSV import");

    backups::import(SAMPLE_SNAPSHOT, None).await.unwrap();
    assert_eq!(links::get("meetingnotes").await.unwrap().clicks, 7);
}

// Go: TestSnapshotRoundTripWithJSONEscaping.
#[laravel::test]
async fn large_destinations_round_trip(_app: Application) {
    let destination = format!("https://host.test/?q={}", "&".repeat(40000));
    links::insert("large", &destination).await.unwrap();
    let snapshot = backups::export().await.unwrap();
    assert!(snapshot.contains("\\u0026"), "exports escape like Go's encoder");
    db::query!("DELETE FROM links").delete().await.unwrap();

    backups::import(&snapshot, None).await.unwrap();
    assert_eq!(links::get("large").await.unwrap().long, destination);
}

// Go: TestImportSkipsOrphanStatsAndValidatesThem.
#[laravel::test]
async fn history_of_absent_links_is_skipped_but_still_checked(_app: Application) {
    let result = backups::import(
        SAMPLE_SNAPSHOT,
        Some("meetingnotes,1654294500,3\ndeleted,1654294500,7\n"),
    )
    .await
    .unwrap();
    assert_eq!((result.imported, result.skipped_stats), (1, 1));
    assert_eq!(links::get("meetingnotes").await.unwrap().clicks, 3);

    db::query!("DELETE FROM links").delete().await.unwrap();
    let malformed = backups::import(SAMPLE_SNAPSHOT, Some("deleted,not-a-time,7\n")).await;
    assert!(malformed.is_err(), "malformed orphan CSV must still fail");
}
