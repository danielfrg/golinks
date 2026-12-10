use laravel::Application;
use laravel::foundation::ApplicationBuilder;

/// Create a fresh application for tests, reading `.env.testing` or `.env` with the overrides below.
pub fn create() -> Application {
    configure().create()
}

/// Tests never read the database or the settings of `.env`: every variable the app reads is set
/// here, so a local `.env` cannot change a result.
pub fn configure() -> ApplicationBuilder {
    crate::configure()
        .for_testing(env!("CARGO_MANIFEST_DIR"))
        .with_envs([
            ("APP_ENV", "testing"),
            ("APP_DEBUG", "true"),
            ("APP_NAME", "Golinks"),
            ("APP_URL", "http://go.test"),
            ("CACHE_STORE", "memory"),
            ("DATABASE_URL", "sqlite::memory:"),
            ("DB_CONNECTION", "sqlite"),
            ("GOLINKS_MCP_ALLOWED_HOSTS", ""),
            ("GOLINKS_READONLY", "false"),
            ("GOLINKS_TRUSTED_HOSTS", ""),
            ("INERTIA_SSR", "false"),
            ("OTEL_SDK_DISABLED", "true"),
            ("QUEUE_CONNECTION", "sync"),
            ("SESSION_DRIVER", "memory"),
        ])
        .refresh_database()
}
