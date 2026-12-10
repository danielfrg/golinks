//! `/_/api`. Go: `TestManagement`, `TestAPINamespace`, `TestLinkResponsesHaveNoIdentity`,
//! `TestBrowserImport` and `TestMutationGuardsAndPreview`.

use app::actions::{backups, links};
use laravel::http::Method;
use laravel::testing::TestRequest;
use laravel::testing::prelude::*;

fn read_only() -> Application {
    app::testing::configure().with_env("GOLINKS_READONLY", "true").create()
}

/// A request the way `/_/api` clients send one.
fn api(app: &Application, method: Method, path: &str, body: &str) -> TestRequest {
    app.request(method, path)
        .header("content-type", "application/json")
        .header("x-golink", "1")
        .body(body.to_owned())
}

// Go: TestManagement.
#[laravel::test]
async fn links_are_managed_through_the_api(app: Application) {
    for (method, path, body, status) in [
        (Method::GET, "/_/api/links", "", 200),
        (
            Method::POST,
            "/_/api/links",
            r#"{"short":"Meeting-Notes","long":"https://host/"}"#,
            201,
        ),
        (
            Method::POST,
            "/_/api/links",
            r#"{"short":"meetingnotes","long":"https://other/"}"#,
            409,
        ),
        (
            Method::POST,
            "/_/api/links",
            r#"{"short":"a/b","long":"https://host/"}"#,
            422,
        ),
        (
            Method::PUT,
            "/_/api/links/meetingnotes",
            r#"{"long":"https://new/"}"#,
            200,
        ),
        (Method::GET, "/_/api/links/meetingnotes", "", 200),
        (Method::DELETE, "/_/api/links/meetingnotes", "", 204),
        (Method::GET, "/_/api/links/meetingnotes", "", 404),
    ] {
        api(&app, method.clone(), path, body).await.assert_status(status);
    }
    let listed = api(&app, Method::GET, "/_/api/links", "").await;
    assert!(listed.text().contains(r#""links":[]"#), "{}", listed.text());
    assert!(!listed.text().contains("$schema"));
}

#[laravel::test]
async fn api_errors_are_problems(app: Application) {
    api(&app, Method::POST, "/_/api/links", r#"{"short":"x"}"#)
        .await
        .assert_status(422)
        .assert_header("content-type", "application/problem+json")
        .assert_json(json!({
            "title": "Unprocessable Entity",
            "status": 422,
            "detail": "validation failed",
            "errors": [{
                "message": "expected required property long to be present",
                "location": "body",
                "value": { "short": "x" },
            }],
        }));
    api(
        &app,
        Method::POST,
        "/_/api/links",
        r#"{"short":"x","long":"https://host/","extra":1}"#,
    )
    .await
    .assert_status(422);
    api(
        &app,
        Method::POST,
        "/_/api/links",
        r#"{"short":1,"long":"https://host/"}"#,
    )
    .await
    .assert_status(422);
    api(&app, Method::POST, "/_/api/links", "{bad")
        .await
        .assert_status(400)
        .assert_header("content-type", "application/problem+json");
    api(&app, Method::POST, "/_/api/links", "").await.assert_status(400);
    api(&app, Method::PUT, "/_/api/links/missing", r#"{"long":"https://new/"}"#)
        .await
        .assert_status(404)
        .assert_json(json!({ "title": "Not Found", "status": 404, "detail": "Link not found" }));
    // Destinations are stored as sent, untrimmed, as before.
    api(
        &app,
        Method::POST,
        "/_/api/links",
        r#"{"short":"spaced","long":"https://host/ "}"#,
    )
    .await
    .assert_status(201);
    assert_eq!(links::get("spaced").await.unwrap().long, "https://host/ ");
}

// Go: TestAPINamespace (the API half; the shortcut half is in tests/redirects.rs).
#[laravel::test]
async fn the_api_lives_under_underscore(app: Application) {
    for target in [
        "/_",
        "/_/nope",
        "/_/api",
        "/_/api/nope",
        "/_/api%2fnope",
        "/_/apiary",
        "/.api/links",
    ] {
        app.get(target).await.assert_not_found();
    }
    for name in ["_", "_-", "_--"] {
        api(
            &app,
            Method::POST,
            "/_/api/links",
            &format!(r#"{{"short":"{name}","long":"https://host/"}}"#),
        )
        .await
        .assert_status(422)
        .assert_see("reserved");
    }
    api(
        &app,
        Method::POST,
        "/_/api/links",
        r#"{"short":"api","long":"https://host/"}"#,
    )
    .await
    .assert_status(201);
}

// Go: TestLinkResponsesHaveNoIdentity.
#[laravel::test]
async fn link_responses_have_no_identity(app: Application) {
    let snapshot = r#"{"short":"wiki","long":"https://host/","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":0}"#;
    backups::import(snapshot, None).await.unwrap();
    for target in ["/_/api/links", "/_/api/links/wiki", "/_/detail/wiki"] {
        let response = app.get(target).await;
        response.assert_ok();
        assert!(
            !response.text().to_lowercase().contains(r#""owner""#),
            "identity in {target}"
        );
    }
    app.get("/_/api/links/wiki").await.assert_json(json!({
        "short": "wiki",
        "long": "https://host/",
        "created": "2026-10-13T00:00:00Z",
        "lastEdit": "2026-10-13T00:00:00Z",
        "clicks": 0,
    }));
}

// Go: TestBrowserImport.
#[laravel::test]
async fn backups_import_through_the_api(app: Application) {
    let snapshot = r#"{"short":"wiki","long":"https://host/","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":7}"#;
    let body = json!({ "links": snapshot }).to_string();
    for expected in [r#""imported":1"#, r#""skipped":1"#] {
        let response = api(&app, Method::POST, "/_/api/import", &body).await;
        response.assert_ok();
        assert!(response.text().contains(expected), "{}", response.text());
    }
    assert_eq!(links::get("wiki").await.unwrap().clicks, 7);

    let bad = json!({ "links": format!("{}\n{{broken", snapshot.replace("wiki", "docs")) }).to_string();
    api(&app, Method::POST, "/_/api/import", &bad).await.assert_status(422);
    assert_eq!(
        links::list().await.unwrap().len(),
        1,
        "invalid import wrote partial data"
    );

    let history = json!({ "links": snapshot.replace("wiki", "history"), "stats": "history,1760313600,11\n" });
    api(&app, Method::POST, "/_/api/import", &history.to_string())
        .await
        .assert_ok();
    assert_eq!(links::get("history").await.unwrap().clicks, 11);

    let large = json!({ "links": format!(r#"{{"short":"large","long":"https://host/?q={}"}}"#, "&".repeat(40000)) });
    api(&app, Method::POST, "/_/api/import", &large.to_string())
        .await
        .assert_ok();

    app.post("/_/api/import")
        .header("content-type", "application/json")
        .body(body.clone())
        .await
        .assert_status(403);
    api(&app, Method::POST, "/_/api/import", &body)
        .header("origin", "https://other.test")
        .await
        .assert_status(403);
    api(
        &app,
        Method::POST,
        "/_/api/import",
        &" ".repeat(backups::MAX_IMPORT_BODY + 1),
    )
    .await
    .assert_status(413);
    api(&app, Method::POST, "/_/api/import", r#"{"links":""}"#)
        .await
        .assert_ok();
}

#[laravel::test(app = read_only)]
async fn read_only_apis_refuse_writes(app: Application) {
    let body = json!({ "links": "" }).to_string();
    api(&app, Method::POST, "/_/api/import", &body).await.assert_status(405);
    api(
        &app,
        Method::POST,
        "/_/api/links",
        r#"{"short":"a","long":"https://host/"}"#,
    )
    .await
    .assert_status(405);
    api(&app, Method::GET, "/_/api/settings", "")
        .await
        .assert_json(json!({ "publicUrl": "http://go.test", "readOnly": true }));
    api(
        &app,
        Method::POST,
        "/_/api/resolve",
        r#"{"long":"https://host/","path":"a","query":""}"#,
    )
    .await
    .assert_ok();
}

// Go: TestMutationGuardsAndPreview.
#[laravel::test]
async fn changes_need_the_header_the_origin_and_json(app: Application) {
    let body = r#"{"short":"a","long":"https://host/"}"#;
    app.post("/_/api/links")
        .header("content-type", "application/json")
        .body(body)
        .await
        .assert_status(403)
        .assert_see("X-Golink header is required");
    api(&app, Method::POST, "/_/api/links", body)
        .header("origin", "https://evil.test")
        .await
        .assert_status(403)
        .assert_see("Origin does not match the request host");
    api(&app, Method::POST, "/_/api/links", body)
        .header("origin", "http://go.test")
        .await
        .assert_status(201);
    api(&app, Method::POST, "/_/api/links", body)
        .header("content-type", "text/plain")
        .await
        .assert_status(415);
    let large = format!(r#"{{"short":"b","long":"https://host/{}"}}"#, "a".repeat(65536));
    api(&app, Method::POST, "/_/api/links", &large)
        .await
        .assert_status(413)
        .assert_see("Request exceeds 64 KiB");
    api(
        &app,
        Method::POST,
        "/_/api/resolve",
        r#"{"long":"https://host/?q={{QueryEscape .Path}}","path":"a b","query":"x=1"}"#,
    )
    .await
    .assert_ok()
    .assert_json(json!({ "url": "https://host/?q=a+b&x=1" }));
    api(
        &app,
        Method::POST,
        "/_/api/resolve",
        r#"{"long":"https://host/","path":"","query":"%zz"}"#,
    )
    .await
    .assert_status(422)
    .assert_see("Query string is invalid");
    for target in ["/", "/_/healthz", "/_/readyz", "/_/api/settings"] {
        app.get(target).await.assert_ok();
    }
    app.request(Method::PATCH, "/_/api/links/a").await.assert_status(405);
    app.post("/a")
        .await
        .assert_status(405)
        .assert_header("allow", "GET, HEAD");
    app.post("/").await.assert_status(405);
}
