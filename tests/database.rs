//! The database as the container uses it: a file with SQLite's rollback journal, written by
//! concurrent requests. Go: `TestDatabaseSettings` and the concurrent clicks of
//! `TestPersistenceAndConflicts`.

use app::actions::links;
use laravel::db;
use laravel::task;
use laravel::testing::prelude::*;
use laravel::time::Timestamp;

/// The `DATABASE_URL` options of `.env.example`.
fn image_options() -> String {
    let example = std::fs::read_to_string(concat!(env!("CARGO_MANIFEST_DIR"), "/.env.example")).unwrap();
    let url = example
        .split("DATABASE_URL=")
        .nth(1)
        .unwrap()
        .split_whitespace()
        .next()
        .unwrap();
    url.trim_matches(['"', '\\']).split_once('?').unwrap().1.to_owned()
}

fn file_database() -> Application {
    let dir = std::env::temp_dir().join(format!("golinks-test-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    let file = dir.join("database.sqlite");
    let _ = std::fs::remove_file(&file);
    let url = format!("sqlite://{}?{}", file.display(), image_options());

    app::configure()
        .for_testing(env!("CARGO_MANIFEST_DIR"))
        .with_envs([
            ("APP_ENV", "testing"),
            ("APP_URL", "http://go.test"),
            ("CACHE_STORE", "memory"),
            ("DB_CONNECTION", "sqlite"),
            ("GOLINKS_MCP_ALLOWED_HOSTS", ""),
            ("GOLINKS_READONLY", "false"),
            ("GOLINKS_TRUSTED_HOSTS", ""),
            ("OTEL_SDK_DISABLED", "true"),
            ("SESSION_DRIVER", "memory"),
        ])
        .with_env("DATABASE_URL", &url)
        .create()
}

#[laravel::test(app = file_database)]
async fn the_database_keeps_a_rollback_journal_and_counts_concurrent_clicks(app: Application) {
    app.command("migrate --force").await.assert_successful();

    let mode = db::query!("PRAGMA journal_mode").scalar::<String>().await.unwrap();
    let timeout = db::query!("PRAGMA busy_timeout").scalar::<i64>().await.unwrap();
    let synchronous = db::query!("PRAGMA synchronous").scalar::<i64>().await.unwrap();
    let foreign_keys = db::query!("PRAGMA foreign_keys").scalar::<i64>().await.unwrap();
    assert_eq!(
        (mode.as_deref(), timeout, synchronous, foreign_keys),
        (Some("delete"), Some(5000), Some(2), Some(1))
    );

    let link = links::insert("Meeting-Notes", "https://host/").await.unwrap();
    let short = link.short.clone();
    let (a, b, c, d, e) = task::join!(
        clicks(&short, 4),
        clicks(&short, 4),
        clicks(&short, 4),
        clicks(&short, 4),
        clicks(&short, 4)
    );
    for result in [a, b, c, d, e] {
        result.unwrap();
    }
    assert_eq!(links::get("MEETINGNOTES").await.unwrap().clicks, 20);

    links::delete(&short).await.unwrap();
    let left = db::query!("SELECT COUNT(*) FROM link_clicks")
        .scalar::<i64>()
        .await
        .unwrap();
    assert_eq!(left, Some(0));
}

async fn clicks(short: &str, n: usize) -> Result<(), links::Error> {
    for _ in 0..n {
        links::record_click(short, Timestamp::now()).await?;
    }
    Ok(())
}
