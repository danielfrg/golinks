use app::config::golinks::Golinks;
use laravel::testing::prelude::*;

fn settings(readonly: &str) -> Golinks {
    Golinks {
        readonly: readonly.to_owned(),
        trusted_hosts: String::new(),
        mcp_allowed_hosts: String::new(),
    }
}

// Go: TestSettings.
#[laravel::test]
fn settings_default_to_writable_and_reject_invalid_values() {
    assert_eq!(settings("").is_read_only(), Ok(false));
    assert_eq!(settings("false").is_read_only(), Ok(false));
    assert_eq!(settings("true").is_read_only(), Ok(true));
    assert_eq!(settings("1").is_read_only(), Ok(true));
    assert!(settings("maybe").is_read_only().is_err());

    assert_eq!(
        app::public_origin("http://127.0.0.1:8080"),
        Ok("http://127.0.0.1:8080".to_owned())
    );
    assert_eq!(
        app::public_origin("https://go.example.net/"),
        Ok("https://go.example.net".to_owned())
    );
    for invalid in [
        "javascript:alert(1)",
        "https://go.example.net/path",
        "https://user@go.example.net",
        "https://go.example.net/?q",
        "https://go.example.net/#top",
        "go.example.net",
    ] {
        assert!(app::public_origin(invalid).is_err(), "accepted {invalid}");
    }
}

#[laravel::test]
async fn the_app_is_named_golinks(app: Application) {
    assert_eq!(app.config().app.name, "Golinks");
}
