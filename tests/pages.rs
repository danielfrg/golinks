//! The directory page and the changes it makes, and the backup round trip through it. Go:
//! `TestAppBackupRoundTrip`, `TestBrowserImport` (the page's import), and the page half of
//! `TestMutationGuardsAndPreview`.

use app::actions::links;
use laravel::http::Method;
use laravel::testing::prelude::*;
use laravel::time::Timestamp;

fn read_only() -> Application {
    app::testing::configure().with_env("GOLINKS_READONLY", "true").create()
}

#[laravel::test]
async fn the_directory_lists_links_with_their_settings(app: Application) {
    links::insert("wiki", "https://host/").await.unwrap();
    app.get("/")
        .await
        .assert_ok()
        .assert_inertia()
        .component("Links/Index")
        .equals("links.0.short", "wiki")
        .equals("links.0.clicks", 0)
        .equals("publicUrl", "http://go.test")
        .equals("readOnly", false)
        .missing("links.0.owner");
}

#[laravel::test]
async fn links_are_created_edited_and_deleted_from_the_page(app: Application) {
    app.post("/_/links")
        .json(json!({ "short": "Meeting-Notes", "long": "https://host/" }))
        .header("x-inertia", "true")
        .await
        .assert_redirect();
    app.post("/_/links")
        .json(json!({ "short": "meetingnotes", "long": "https://other/" }))
        .header("x-inertia", "true")
        .await
        .assert_invalid(&["short"])
        .assert_invalid_messages(&[("short", "already exists")]);
    app.post("/_/links")
        .json(json!({ "short": "a/b", "long": "https://host/" }))
        .header("x-inertia", "true")
        .await
        .assert_invalid_messages(&[("short", "Use letters")]);
    app.post("/_/links")
        .json(json!({ "short": "ok", "long": "javascript:alert(1)" }))
        .header("x-inertia", "true")
        .await
        .assert_invalid_messages(&[("long", "HTTP, HTTPS or a relative URL")]);

    app.put("/_/links/meetingnotes")
        .json(json!({ "long": "https://new/" }))
        .header("x-inertia", "true")
        .await
        .assert_redirect();
    assert_eq!(links::get("Meeting-Notes").await.unwrap().long, "https://new/");

    app.delete("/_/links/meetingnotes")
        .header("x-inertia", "true")
        .await
        .assert_redirect();
    assert!(links::list().await.unwrap().is_empty());
    app.delete("/_/links/meetingnotes")
        .header("x-inertia", "true")
        .await
        .assert_not_found();
}

#[laravel::test]
async fn changes_need_the_page_and_not_another_site(app: Application) {
    app.post("/_/links")
        .json(json!({ "short": "a", "long": "https://host/" }))
        .header("sec-fetch-site", "cross-site")
        .await
        .assert_status(403);
    assert!(links::list().await.unwrap().is_empty());
}

#[laravel::test(app = read_only)]
async fn read_only_pages_refuse_changes(app: Application) {
    app.get("/").await.assert_inertia().equals("readOnly", true);
    app.post("/_/links")
        .json(json!({ "short": "a", "long": "https://host/" }))
        .await
        .assert_status(405);
    app.post("/_/imports")
        .json(json!({ "links": "" }))
        .await
        .assert_status(405);
    app.request(Method::DELETE, "/_/links/a").await.assert_status(405);
}

// Go: TestBrowserImport (through the page).
#[laravel::test]
async fn backups_import_from_the_page(app: Application) {
    let snapshot = r#"{"short":"wiki","long":"https://host/","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":7}"#;
    let response = app
        .post("/_/imports")
        .json(json!({ "links": snapshot }))
        .header("x-inertia", "true")
        .await;
    response.assert_redirect();
    assert_eq!(links::get("wiki").await.unwrap().clicks, 7);

    let broken = format!("{}\n{{broken", snapshot.replace("wiki", "docs"));
    app.post("/_/imports")
        .json(json!({ "links": broken }))
        .header("x-inertia", "true")
        .await
        .assert_invalid(&["links"]);
    assert_eq!(
        links::list().await.unwrap().len(),
        1,
        "an invalid import wrote partial data"
    );

    let history = snapshot.replace("wiki", "history");
    app.post("/_/imports")
        .json(json!({ "links": history, "stats": "history,1760313600,11\n" }))
        .await
        .assert_redirect();
    assert_eq!(links::get("history").await.unwrap().clicks, 11);

    let large = format!(r#"{{"short":"large","long":"https://host/?q={}"}}"#, "&".repeat(40000));
    app.post("/_/imports")
        .json(json!({ "links": large }))
        .await
        .assert_redirect();
    app.post("/_/imports")
        .json(json!({ "links": "" }))
        .await
        .assert_redirect();
    let oversized = " ".repeat(app::actions::backups::MAX_IMPORT_BODY + 1);
    app.post("/_/imports")
        .header("content-type", "application/json")
        .body(oversized)
        .await
        .assert_status(413);
}

// Go: TestAppBackupRoundTrip.
#[laravel::test]
async fn a_backup_restores_the_same_links_history_and_redirects(app: Application) {
    links::insert("Meeting-Notes", "https://example.org/notes?x=1&x=2")
        .await
        .unwrap();
    links::insert("search", "https://example.org/search?q={{QueryEscape .Path}}")
        .await
        .unwrap();
    links::insert("alias", "/meetingnotes").await.unwrap();
    links::update("meetingnotes", "https://example.org/current?x=1&x=2")
        .await
        .unwrap();
    for minute in [1_760_000_000, 1_760_000_060, 1_760_000_060] {
        links::record_click("meetingnotes", Timestamp::from_second(minute).unwrap())
            .await
            .unwrap();
    }
    let paths = ["/MeetingNotes", "/search/space%20here", "/alias"];
    let mut locations = Vec::new();
    for path in paths {
        let response = app.request(Method::HEAD, path).await;
        response.assert_status(302);
        locations.push(response.header("location").unwrap().to_owned());
    }
    let expected = links::list().await.unwrap();
    let exported = app.get("/_/export").await;
    exported
        .assert_ok()
        .assert_header("content-disposition", r#"attachment; filename="golinks.jsonl""#);
    let history = app.get("/_/export-stats").await;
    history
        .assert_ok()
        .assert_header("content-disposition", r#"attachment; filename="golinks-stats.csv""#);
    let (exported, history) = (exported.text(), history.text());

    for with_history in [false, true] {
        laravel::db::query!("DELETE FROM links").delete().await.unwrap();
        let stats = with_history.then_some(history.as_str());
        let result = app::actions::backups::import(&exported, stats).await.unwrap();
        assert_eq!((result.imported, result.skipped), (3, 0));
        let again = app::actions::backups::import(&exported, stats).await.unwrap();
        assert_eq!((again.imported, again.skipped), (0, 3));
        assert_eq!(links::list().await.unwrap(), expected);
        if with_history {
            assert_eq!(
                app::actions::backups::export_stats().await.unwrap(),
                history,
                "history changed"
            );
        }
        for (path, location) in paths.iter().zip(&locations) {
            app.request(Method::HEAD, *path)
                .await
                .assert_status(302)
                .assert_header("location", location);
        }
    }
}
