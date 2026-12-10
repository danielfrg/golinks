//! The Go app's `internal/links` tests, case for case.

use app::links::{self, Environment, Time, url};

fn environment(path: &str, query: &str) -> Environment {
    Environment {
        path: path.to_owned(),
        query: url::parse_query(query).0,
        // 2026-10-13T00:00:00Z
        now: Time::from_unix(1_791_849_600, 0),
    }
}

// Go: TestShortNames.
#[test]
fn short_names() {
    assert_eq!(links::normalize("Meeting-Notes"), "meetingnotes");
    for name in ["a", "Meeting-Notes", "a.b", "_test", "_api", "api", "API", "a-p-i"] {
        assert!(links::validate_short(name).is_ok(), "{name:?}");
    }
    for name in ["", ".help", "a/b", "a b", "a+", "-a", "_", "_-", "_--"] {
        assert!(links::validate_short(name).is_err(), "accepted {name:?}");
    }
}

// Go: TestExpand.
#[test]
fn expand() {
    let cases = [
        (
            "escaped",
            "https://host/a%2f/b",
            "extra",
            "",
            "https://host/a%2f/b/extra",
        ),
        ("slash", "https://host/a/", "b//c", "", "https://host/a/b//c"),
        ("query", "/rel?a=1", "", "a=2&b=2", "/rel?a=1&a=2&b=2"),
        ("legacy query append", "/rel?a=1", "path", "", "/rel?a=1/path"),
        (
            "legacy fragment append",
            "https://host/#frag",
            "path",
            "",
            "https://host/#frag/path",
        ),
        (
            "path escape",
            "https://host/{{PathEscape .Path}}",
            "a/b+c",
            "",
            "https://host/a%2Fb+c",
        ),
        (
            "query escape",
            "https://host/?q={{QueryEscape .Path}}",
            "a/b+c",
            "x=1",
            "https://host/?q=a%2Fb%2Bc&x=1",
        ),
        (
            "prefix",
            r#"https://host/{{TrimPrefix .Path "BUG-"}}"#,
            "BUG-12",
            "",
            "https://host/12",
        ),
        (
            "suffix",
            r#"https://host/{{TrimSuffix .Path "/"}}"#,
            "abc/",
            "",
            "https://host/abc",
        ),
        ("lower", "https://host/{{ToLower .Path}}", "ABC", "", "https://host/abc"),
        ("upper", "https://host/{{ToUpper .Path}}", "abc", "", "https://host/ABC"),
        (
            "match",
            r#"https://host/{{if Match "^[0-9]+$" .Path}}id/{{else}}search/{{end}}{{.Path}}"#,
            "12",
            "",
            "https://host/id/12",
        ),
        (
            "bad regex",
            r#"https://host/{{if Match "[" .Path}}yes{{else}}no{{end}}"#,
            "",
            "",
            "https://host/no",
        ),
        (
            "date",
            r#"https://host/{{.Now.Format "2006-01-02"}}"#,
            "",
            "",
            "https://host/2026-10-13",
        ),
        ("relative", "/other", "sub", "", "/other/sub"),
        ("protocol relative", "//host/", "", "", "//host/"),
    ];
    for (name, long, path, query, want) in cases {
        let got = links::expand(long, &environment(path, query)).map(|url| url.to_string());
        assert_eq!(got.as_deref(), Ok(want), "{name}");
    }
}

// Go: TestInvalidDestinations.
#[test]
fn invalid_destinations() {
    for destination in [
        "",
        "javascript:alert(1)",
        "data:text/plain,a",
        "https://host/\n",
        "https://host/{{",
    ] {
        assert!(
            links::validate_destination(destination).is_err(),
            "accepted {destination:?}"
        );
    }
    for destination in [
        "https://host/{{.Unknown}}",
        "{{.Path}}:alert(1)",
        "https://host/{{.Path}}",
        "{{range .Path}}x{{end}}",
    ] {
        let path = if destination.contains("host/{{.Path}}") {
            "\n"
        } else {
            "javascript"
        };
        assert!(
            links::expand(destination, &environment(path, "")).is_err(),
            "expanded unsafe {destination:?}"
        );
    }
    let unbounded = links::expand("https://host/{{.Path}}", &environment(&"a".repeat(65536), ""));
    assert!(unbounded.is_err(), "unbounded expansion");
}

// Go: TestTemplateDoesNotProvideIdentity.
#[test]
fn templates_do_not_provide_an_identity() {
    assert!(
        links::expand("https://host/{{.User}}", &environment("docs", "")).is_err(),
        "templates must not provide a user field"
    );
}
