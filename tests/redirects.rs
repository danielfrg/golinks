//! Redirects and the routes under `/_/`. Go: `TestRedirectsAndPaths`, `TestAPINamespace` (its
//! shortcut half), `TestInternalRoutesUseUnderscore`, `TestOperationalProbes` and the redirect
//! half of `TestMutationGuardsAndPreview`.

use app::actions::links;
use laravel::http::Method;
use laravel::testing::prelude::*;

// Go: TestRedirectsAndPaths.
#[laravel::test]
async fn short_links_redirect_with_their_paths(app: Application) {
    links::insert("meeting-notes", "https://host/base%2f/{{.Path}}?a=1")
        .await
        .unwrap();
    links::insert("alias", "/meetingnotes").await.unwrap();
    for name in ["apiary", "api-client", "assets", "healthz"] {
        links::insert(name, "https://host/").await.unwrap();
    }
    for (path, want) in [
        ("/MeetingNotes/a//b?x=2", "https://host/base%2f/a//b?a=1&x=2"),
        ("/meetingnotes/a/../b", "https://host/base%2f/a/../b?a=1"),
        ("/meetingnotes/a%2Fb", "https://host/base%2f/a/b?a=1"),
        ("/meetingnotes.", "https://host/base%2f/?a=1"),
        ("/alias", "/meetingnotes"),
        ("/apiary", "https://host/"),
        ("/api-client", "https://host/"),
        ("/assets", "https://host/"),
        ("/healthz", "https://host/"),
    ] {
        app.get(path)
            .await
            .assert_status(302)
            .assert_header("location", want)
            .assert_header("cache-control", "no-store");
    }

    let before = links::get("meetingnotes").await.unwrap().clicks;
    app.request(Method::HEAD, "/meetingnotes").await.assert_status(302);
    assert_eq!(links::get("meetingnotes").await.unwrap().clicks, before, "HEAD counted");
    app.get("/meetingnotes").await.assert_status(302);
    assert_eq!(
        links::get("meetingnotes").await.unwrap().clicks,
        before + 1,
        "GET was not counted"
    );

    app.get("/meetingnotes+")
        .await
        .assert_status(302)
        .assert_header("location", "/_/detail/meetingnotes");
    let detail = app.get("/_/detail/meetingnotes").await;
    detail.assert_ok();
    let body: serde_json::Value = serde_json::from_str(&detail.text()).unwrap();
    assert_eq!(body["Short"], "meeting-notes");

    for target in [
        "/_/api/nope",
        "/_/assets/missing.js",
        "/_/assets/.keep",
        "/_/api%2fnope",
        "/_",
        "/_/nope",
    ] {
        app.get(target).await.assert_not_found();
    }
    app.get("/missing").await.assert_not_found();
    app.get("/missing")
        .header("accept", "text/html")
        .await
        .assert_not_found()
        .assert_see(r"Links\/Index");
}

#[laravel::test]
async fn redirects_keep_non_ascii_and_bad_templates_fail_without_redirecting(app: Application) {
    // Go sends the destination's bytes as they are, UTF-8 included.
    links::insert("q", "https://host/?q=é").await.unwrap();
    let response = app.get("/q").await;
    response.assert_status(302);
    assert_eq!(
        response.headers()["location"].as_bytes(),
        "https://host/?q=é".as_bytes()
    );

    links::insert("bad", "{{.Path}}:alert(1)").await.unwrap();
    let response = app.get("/bad/javascript").await;
    response.assert_status(422);
    assert!(response.header("location").is_none());

    app.get("/bad%zz").await.assert_status(400);
}

// Go: TestAPINamespace (shortcuts).
#[laravel::test]
async fn ordinary_names_are_never_reserved(app: Application) {
    links::insert("api", "https://host/").await.unwrap();
    for (target, want) in [
        ("/api", "https://host/"),
        ("/API", "https://host/"),
        ("/a-p-i", "https://host/"),
        ("/api/docs", "https://host/docs"),
        ("/api/links", "https://host/links"),
    ] {
        app.get(target).await.assert_status(302).assert_header("location", want);
    }
}

// Go: TestInternalRoutesUseUnderscore.
#[laravel::test]
async fn internal_routes_live_under_underscore(app: Application) {
    for name in ["healthz", "readyz", "export", "export-stats", "opensearch"] {
        app.get(format!("/_/{name}")).await.assert_ok();
        app.get(format!("/.{name}")).await.assert_not_found();
    }
}

// Go: TestOperationalProbes (the framework answers /_/healthz before any middleware).
#[laravel::test]
async fn readiness_is_never_cached(app: Application) {
    for method in ["GET", "HEAD"] {
        app.request(method.parse().unwrap(), "/_/readyz")
            .await
            .assert_ok()
            .assert_header("cache-control", "no-store");
    }
    app.request(Method::HEAD, "/_/healthz").await.assert_ok();
}

#[laravel::test]
async fn old_routes_still_lead_to_the_directory(app: Application) {
    links::insert("wiki", "https://host/").await.unwrap();
    app.get("/_/all")
        .await
        .assert_status(302)
        .assert_header("location", "/");
    app.get("/_/search?q=a%20b&x=1")
        .await
        .assert_status(302)
        .assert_header("location", "/?q=a+b");
    app.get("/_/help")
        .await
        .assert_status(302)
        .assert_header("location", "/?help=1");
    app.get("/_/detail/WIKI")
        .header("accept", "text/html")
        .await
        .assert_status(302)
        .assert_header("location", "/?edit=wiki");
    app.get("/_/detail/missing").await.assert_not_found();
    app.get("/_/opensearch")
        .await
        .assert_ok()
        .assert_header("content-type", "application/opensearchdescription+xml")
        .assert_see(r#"template="http://go.test/{searchTerms}""#);
}

#[laravel::test]
async fn destinations_never_learn_the_referrer_but_the_page_keeps_its_own(app: Application) {
    links::insert("wiki", "https://host/").await.unwrap();
    app.get("/wiki").await.assert_header("referrer-policy", "no-referrer");
    app.get("/_/readyz")
        .await
        .assert_header("referrer-policy", "no-referrer");
    // A failed save goes back to the open editor, which needs the page's own referrer.
    app.get("/").await.assert_header("referrer-policy", "same-origin");
    app.get("/missing")
        .header("accept", "text/html")
        .await
        .assert_header("referrer-policy", "same-origin");
}
