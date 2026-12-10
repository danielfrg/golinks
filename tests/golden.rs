//! Every case of `tests/fixtures/go-links.json` was produced by the Go app's own code: its
//! `links.Expand`, `ValidateDestination`, `ValidateShort` and `Normalize`, and Go's `net/url` and
//! `time`, at commit 9b8d59c of `main`. The Rust port must give the same answers.

use std::collections::BTreeMap;

use app::links::{self, Environment, Time, url};
use serde::Deserialize;

#[derive(Deserialize)]
struct Fixture {
    expand: Vec<ExpandCase>,
    urls: Vec<UrlCase>,
    queries: Vec<QueryCase>,
    escapes: Vec<EscapeCase>,
    times: Vec<TimeCase>,
    shorts: Vec<ShortCase>,
}

#[derive(Deserialize)]
struct ExpandCase {
    template: String,
    path: String,
    query: String,
    now: i64,
    validate_error: Option<String>,
    url: Option<String>,
    error: Option<String>,
}

#[derive(Deserialize)]
struct UrlCase {
    raw: String,
    error: Option<String>,
    #[serde(default)]
    string: String,
}

#[derive(Deserialize)]
struct QueryCase {
    raw: String,
    error: Option<String>,
    encoded: String,
}

#[derive(Deserialize)]
struct EscapeCase {
    raw: String,
    path: String,
    query: String,
}

#[derive(Deserialize)]
struct TimeCase {
    layout: String,
    now: i64,
    out: String,
}

#[derive(Deserialize)]
struct ShortCase {
    short: String,
    normalized: String,
    error: Option<String>,
}

fn fixture() -> Fixture {
    serde_json::from_str(include_str!("fixtures/go-links.json")).expect("the fixture is valid JSON")
}

fn outcome(case: &ExpandCase) -> (Option<String>, Option<String>, Option<String>) {
    let validate_error = links::validate_destination(&case.template).err();
    let (query, problem) = url::parse_query(&case.query);
    if let Some(problem) = problem {
        return (validate_error, None, Some(format!("query: {}", problem.0)));
    }
    let environment = Environment {
        path: case.path.clone(),
        query,
        now: Time::from_unix(case.now, 0),
    };
    match links::expand(&case.template, &environment) {
        Ok(url) => (validate_error, Some(url.to_string()), None),
        Err(error) => (validate_error, None, Some(error)),
    }
}

#[test]
fn expansions_match_go() {
    let mut mismatches = BTreeMap::new();
    let fixture = fixture();
    for case in &fixture.expand {
        let (validate_error, url, error) = outcome(case);
        let expected = (&case.validate_error, &case.url, &case.error);
        // Query parse errors only say that the query failed; Go's wording is not shown anywhere.
        let error_matches = match (&error, &case.error) {
            (Some(a), Some(b)) if a.starts_with("query: ") && b.starts_with("query: ") => true,
            (a, b) => a == b,
        };
        if validate_error != case.validate_error || url != case.url || !error_matches {
            mismatches.insert(
                format!("{:?} path={:?} query={:?}", case.template, case.path, case.query),
                format!("got {:?}\n  want {:?}", (validate_error, url, error), expected),
            );
        }
    }
    let report: Vec<String> = mismatches.iter().take(40).map(|(k, v)| format!("{k}\n  {v}")).collect();
    assert!(
        mismatches.is_empty(),
        "{} of {} cases differ from Go:\n{}",
        mismatches.len(),
        fixture.expand.len(),
        report.join("\n")
    );
}

#[test]
fn urls_print_like_go() {
    for case in fixture().urls {
        match (url::Url::parse(&case.raw), &case.error) {
            (Ok(parsed), None) => assert_eq!(parsed.to_string(), case.string, "{:?}", case.raw),
            (Err(_), Some(_)) => {}
            (got, want) => panic!("{:?}: got {got:?}, want error {want:?}", case.raw),
        }
    }
}

#[test]
fn query_strings_parse_and_encode_like_go() {
    for case in fixture().queries {
        let (values, problem) = url::parse_query(&case.raw);
        assert_eq!(problem.is_some(), case.error.is_some(), "{:?}", case.raw);
        assert_eq!(url::encode_query(&values), case.encoded, "{:?}", case.raw);
    }
}

#[test]
fn escapes_match_go() {
    for case in fixture().escapes {
        assert_eq!(url::path_escape(&case.raw), case.path, "{:?}", case.raw);
        assert_eq!(url::query_escape(&case.raw), case.query, "{:?}", case.raw);
    }
}

#[test]
fn time_layouts_match_go() {
    for case in fixture().times {
        assert_eq!(
            Time::from_unix(case.now, 0).format(&case.layout),
            case.out,
            "{:?} at {}",
            case.layout,
            case.now
        );
    }
}

#[test]
fn short_names_match_go() {
    for case in fixture().shorts {
        assert_eq!(links::normalize(&case.short), case.normalized, "{:?}", case.short);
        assert_eq!(links::validate_short(&case.short).err(), case.error, "{:?}", case.short);
    }
}
