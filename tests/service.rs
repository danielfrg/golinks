//! The Go app's `internal/linkservice` test: the operations HTTP and MCP share.

use app::actions::links::{self, Error};
use app::links::url;
use laravel::testing::prelude::*;

fn read_only() -> Application {
    app::testing::configure().with_env("GOLINKS_READONLY", "true").create()
}

// Go: TestLinkServiceContracts.
#[laravel::test]
async fn shared_link_operations_validate_and_resolve(app: Application) {
    app.travel_to("2026-10-16T12:00:00Z".parse::<laravel::time::Timestamp>().unwrap());
    let link = links::create("Meeting-Notes", "https://example.net/notes")
        .await
        .unwrap();
    links::get("meetingnotes").await.unwrap();
    assert!(matches!(
        links::create("meetingnotes", "https://example.net/other").await,
        Err(Error::Conflict)
    ));
    for destination in ["", "javascript:alert(1)"] {
        assert!(matches!(
            links::update(&link.short, destination).await,
            Err(Error::Invalid(_))
        ));
    }
    assert!(matches!(
        links::create("_", "https://example.net").await,
        Err(Error::Invalid(_))
    ));

    links::create("alias", "/Meeting-Notes").await.unwrap();
    assert_eq!(
        links::resolve("alias", "", &url::Values::new()).await.unwrap(),
        "/Meeting-Notes"
    );
    links::create("search", "https://example.net/?q={{QueryEscape .Path}}")
        .await
        .unwrap();
    let query = url::parse_query("page=2").0;
    assert_eq!(
        links::resolve("search", "a/b c", &query).await.unwrap(),
        "https://example.net/?page=2&q=a%2Fb+c"
    );
    for short in ["search", "alias"] {
        assert_eq!(links::get(short).await.unwrap().clicks, 0, "resolution counted a visit");
    }
}

#[laravel::test(app = read_only)]
async fn read_only_mode_refuses_writes(_app: Application) {
    assert!(matches!(
        links::create("new", "https://example.net").await,
        Err(Error::ReadOnly)
    ));
    assert!(matches!(
        links::update("new", "https://example.net").await,
        Err(Error::ReadOnly)
    ));
}

#[laravel::test]
fn public_urls_escape_the_name(_app: Application) {
    assert_eq!(links::public_url("Docs-Home"), "http://go.test/Docs-Home");
    assert_eq!(links::public_url("a b"), "http://go.test/a%20b");
}
