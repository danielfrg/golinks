//! `/_/mcp`. Go: `internal/mcp` (`TestToolsAndContracts`, `TestPagingAndSanitizedFailures`,
//! `TestHTTPPolicy`, `TestPolicyMethodsAndBodyLimit`, `TestMalformedAuthoritiesAndOrigins`) and
//! `TestMCPEndpoint`.

use app::actions::links;
use app::http::middleware::{parse_allowed_hosts, request_host};
use laravel::db;
use laravel::http::Method;
use laravel::testing::TestRequest;
use laravel::testing::prelude::*;
use serde_json::Value;

fn read_only() -> Application {
    app::testing::configure().with_env("GOLINKS_READONLY", "true").create()
}

fn allowing_example() -> Application {
    app::testing::configure()
        .with_env("GOLINKS_MCP_ALLOWED_HOSTS", "example.net")
        .create()
}

fn post(app: &Application, host: &str, body: Value) -> TestRequest {
    app.post("/_/mcp")
        .header("host", host)
        .header("content-type", "application/json")
        .header("accept", "application/json, text/event-stream")
        .body(body.to_string())
}

async fn rpc(app: &Application, method: &str, params: Value) -> Value {
    let response = post(
        app,
        "localhost",
        json!({ "jsonrpc": "2.0", "id": 1, "method": method, "params": params }),
    )
    .await;
    response.assert_ok();
    serde_json::from_str(&response.text()).unwrap()
}

/// A tool's structured output, or its error text.
async fn call(app: &Application, name: &str, arguments: Value) -> Result<Value, String> {
    let answer = rpc(app, "tools/call", json!({ "name": name, "arguments": arguments })).await;
    let result = &answer["result"];
    if result["isError"] == true {
        return Err(result["content"][0]["text"].as_str().unwrap().to_owned());
    }
    let text: Value = serde_json::from_str(result["content"][0]["text"].as_str().unwrap()).unwrap();
    assert_eq!(
        text, result["structuredContent"],
        "the text and structured content agree"
    );
    Ok(result["structuredContent"].clone())
}

#[laravel::test]
async fn tools_are_described_exactly_as_before(app: Application) {
    let answer = rpc(&app, "tools/list", json!({})).await;
    let expected: Value = serde_json::from_str(include_str!("fixtures/go-mcp-tools.json")).unwrap();
    assert_eq!(answer["result"]["tools"], expected);
    assert_eq!(answer["result"]["cacheScope"], "public");

    let initialized = rpc(
        &app,
        "initialize",
        json!({ "protocolVersion": "2025-06-18", "capabilities": {} }),
    )
    .await;
    assert_eq!(
        initialized["result"],
        json!({
            "protocolVersion": "2025-06-18",
            "capabilities": { "logging": {}, "tools": { "listChanged": true } },
            "serverInfo": { "name": "golinks", "version": "0.1.0" },
        })
    );
    let newest = rpc(&app, "initialize", json!({ "protocolVersion": "1999-01-01" })).await;
    assert_eq!(newest["result"]["protocolVersion"], "2025-11-25");
}

// Go: TestToolsAndContracts.
#[laravel::test]
async fn tools_follow_the_link_contracts(app: Application) {
    let tools = rpc(&app, "tools/list", json!({})).await;
    assert_eq!(tools["result"]["tools"].as_array().unwrap().len(), 5);

    call(
        &app,
        "create_link",
        json!({ "short": "Docs-Home", "destination": "https://example.net/docs" }),
    )
    .await
    .unwrap();
    assert_eq!(
        call(
            &app,
            "create_link",
            json!({ "short": "docshome", "destination": "https://example.net/other" })
        )
        .await,
        Err("Short link already exists".into())
    );
    assert_eq!(
        call(
            &app,
            "create_link",
            json!({ "short": "bad", "destination": "javascript:alert(1)" })
        )
        .await,
        Err("Invalid short link or destination".into())
    );
    let got = call(&app, "get_link", json!({ "short": "docshome" })).await.unwrap();
    assert_eq!(got["public_url"], "http://go.test/Docs-Home");

    call(
        &app,
        "update_link",
        json!({ "short": "DocsHome", "destination": "https://example.net/new" }),
    )
    .await
    .unwrap();
    let page = call(&app, "search_links", json!({ "query": "NEW", "limit": 1 }))
        .await
        .unwrap();
    assert_eq!(page["total"], 1);
    for n in [0, -1, 101] {
        assert_eq!(
            call(&app, "search_links", json!({ "limit": n })).await,
            Err("limit must be 1 to 100 and offset must be nonnegative".into())
        );
    }
    assert!(call(&app, "search_links", json!({ "offset": -1 })).await.is_err());
    assert_eq!(
        call(&app, "get_link", json!({ "short": "missing" })).await,
        Err("Link not found".into())
    );

    call(
        &app,
        "create_link",
        json!({ "short": "alias", "destination": "/Docs-Home" }),
    )
    .await
    .unwrap();
    let resolved = call(&app, "resolve_link", json!({ "short": "alias" })).await.unwrap();
    assert_eq!(resolved["url"], "/Docs-Home");
    assert_eq!(
        call(&app, "resolve_link", json!({ "short": "alias", "query": "%zz" })).await,
        Err("Invalid query string".into())
    );
    assert_eq!(links::get("alias").await.unwrap().clicks, 0, "resolve counted a click");
}

#[laravel::test]
async fn arguments_are_checked_against_their_schemas(app: Application) {
    for (name, arguments, message) in [
        (
            "search_links",
            json!({ "nope": 1 }),
            r#"unexpected additional properties ["nope"]"#,
        ),
        (
            "search_links",
            json!({ "offset": "x" }),
            r#"validating /properties/offset: type: x has type "string", want "integer""#,
        ),
        (
            "search_links",
            json!({ "limit": 1.5 }),
            r#"validating /properties/limit: type: 1.5 has type "number", want one of "null, integer""#,
        ),
        (
            "create_link",
            json!({}),
            r#"required: missing properties: ["short" "destination"]"#,
        ),
        (
            "get_link",
            json!({ "short": 5 }),
            r#"validating /properties/short: type: 5 has type "integer", want "string""#,
        ),
    ] {
        let error = call(&app, name, arguments).await.unwrap_err();
        assert_eq!(error, format!("validating \"arguments\": validating root: {message}"));
    }
    assert!(call(&app, "search_links", json!({ "limit": null })).await.is_ok());

    let unknown = rpc(&app, "tools/call", json!({ "name": "unknown_tool", "arguments": {} })).await;
    assert_eq!(
        unknown["error"],
        json!({ "code": -32602, "message": "unknown tool \"unknown_tool\"" })
    );
}

#[laravel::test(app = read_only)]
async fn read_only_mode_has_no_write_tools(app: Application) {
    let tools = rpc(&app, "tools/list", json!({})).await;
    assert_eq!(tools["result"]["tools"].as_array().unwrap().len(), 3);
    let refused = rpc(
        &app,
        "tools/call",
        json!({ "name": "create_link", "arguments": { "short": "x", "destination": "https://example.net" } }),
    )
    .await;
    assert_eq!(refused["error"]["code"], -32602, "a read-only write tool exists");
}

// Go: TestPagingAndSanitizedFailures.
#[laravel::test]
async fn search_pages_and_failures_say_nothing_of_the_database(app: Application) {
    for i in 0..23 {
        links::insert(&format!("link{i:02}"), "https://example.net")
            .await
            .unwrap();
    }
    let first = call(&app, "search_links", json!({})).await.unwrap();
    assert_eq!(
        (first["total"].clone(), first["links"].as_array().unwrap().len()),
        (json!(23), 20)
    );
    assert_eq!(first["next_offset"], 20);
    let last = call(&app, "search_links", json!({ "offset": 20, "sort": "clicks" }))
        .await
        .unwrap();
    assert_eq!(last["links"].as_array().unwrap().len(), 3);
    assert_eq!(last["next_offset"], Value::Null);
    let empty = call(&app, "search_links", json!({ "offset": 1_000_000 }))
        .await
        .unwrap();
    assert!(empty["links"].as_array().unwrap().is_empty());
    assert!(call(&app, "search_links", json!({ "sort": "bad" })).await.is_err());

    db::query!("DROP TABLE link_clicks").statement().await.unwrap();
    let error = call(&app, "get_link", json!({ "short": "link00" })).await.unwrap_err();
    assert_eq!(error, "Links unavailable; try again");
}

#[laravel::test]
async fn the_endpoint_speaks_streamable_http(app: Application) {
    let ping = json!({ "jsonrpc": "2.0", "id": 1, "method": "ping" });
    post(
        &app,
        "localhost",
        json!({ "jsonrpc": "2.0", "method": "notifications/initialized" }),
    )
    .await
    .assert_status(202);
    post(&app, "localhost", json!([ping.clone()]))
        .await
        .assert_ok()
        .assert_json(json!([{ "jsonrpc": "2.0", "id": 1, "result": {} }]));
    post(
        &app,
        "localhost",
        json!({ "jsonrpc": "2.0", "id": 1, "method": "nope" }),
    )
    .await
    .assert_status(400)
    .assert_see(r#"JSON RPC not handled: "nope" unsupported"#);
    app.post("/_/mcp")
        .header("host", "localhost")
        .header("content-type", "application/json")
        .body(ping.to_string())
        .await
        .assert_status(400);
    app.post("/_/mcp")
        .header("host", "localhost")
        .header("content-type", "text/plain")
        .header("accept", "application/json, text/event-stream")
        .body(ping.to_string())
        .await
        .assert_status(415);
}

// Go: TestMCPEndpoint and TestPolicyMethodsAndBodyLimit.
#[laravel::test]
async fn only_posts_are_answered_and_bodies_are_limited(app: Application) {
    for method in [Method::GET, Method::HEAD, Method::PUT, Method::DELETE] {
        app.request(method, "/_/mcp")
            .header("host", "localhost")
            .await
            .assert_status(405)
            .assert_header("allow", "POST")
            .assert_header("cache-control", "no-store");
    }
    post(&app, "localhost", json!(" ".repeat(1 << 20)))
        .await
        .assert_status(413);
}

// Go: TestHTTPPolicy.
#[laravel::test(app = allowing_example)]
async fn only_allowed_hosts_and_their_own_origins_are_answered(app: Application) {
    let ping = json!({ "jsonrpc": "2.0", "id": 1, "method": "ping" });
    for (host, origin, status) in [
        ("localhost:8080", "", 200),
        ("[::1]:8080", "", 200),
        ("example.net", "", 200),
        ("evil.net", "", 403),
        ("example.net", "https://evil.net", 403),
        ("example.net", "null", 403),
        ("example.net", "https://example.net/", 403),
        ("example.net", "https://example.net", 200),
        ("example.net", "https://user@example.net", 403),
    ] {
        let mut request = post(&app, host, ping.clone());
        if !origin.is_empty() {
            request = request.header("origin", origin);
        }
        request.await.assert_status(status).assert_header(
            "cache-control",
            if status == 200 {
                "no-cache, no-transform"
            } else {
                "no-store"
            },
        );
    }
}

// Go: TestMalformedAuthoritiesAndOrigins.
#[laravel::test(app = allowing_example)]
async fn malformed_authorities_and_origins_are_refused(app: Application) {
    let ping = json!({ "jsonrpc": "2.0", "id": 1, "method": "ping" });
    for (host, origin) in [
        ("example.net:", ""),
        ("example.net:99999", ""),
        ("example.net.evil", ""),
        ("example.net", "https://example.net?"),
        ("example.net", "https://example.net#"),
        ("example.net:8080", "https://example.net"),
    ] {
        let mut request = post(&app, host, ping.clone());
        if !origin.is_empty() {
            request = request.header("origin", origin);
        }
        request.await.assert_status(403);
    }
    assert_eq!(request_host("user@example.net"), None);
}

// Go: TestHTTPPolicy (the parsing of GOLINKS_MCP_ALLOWED_HOSTS).
#[laravel::test]
fn allowed_hosts_are_exact_names_or_addresses() {
    for value in ["https://example.net", "*.example.net", "bad:8080", "a,,b"] {
        assert!(parse_allowed_hosts(value).is_err(), "accepted {value:?}");
    }
    assert_eq!(
        parse_allowed_hosts("example.net, [::1]"),
        Ok(vec!["example.net".to_owned(), "::1".to_owned()])
    );
}
