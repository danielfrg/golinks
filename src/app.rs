use laravel::foundation::ApplicationBuilder;
use laravel::{Application, inertia};

use crate::config::golinks::Golinks;
use crate::http::middleware::{HandleInertiaRequests, parse_allowed_hosts, referrer_policy, same_origin_referrer};
use crate::{http, routes};

laravel::db::migrations!(fn migrations = "database/migrations");

pub fn configure() -> ApplicationBuilder {
    Application::configure()
        .with_migrations(migrations())
        .with_schema(laravel::db::schema!("database/schema"))
        .with_config(|config, _| {
            // The framework's own name is its default; this app has one.
            if config.app.name == "Laravel" {
                "Golinks".clone_into(&mut config.app.name);
            }
        })
        // Settings that cannot be used stop the app from starting.
        .booted(async |app| {
            let config = app.config();
            config
                .section::<Golinks>()
                .is_read_only()
                .map_err(laravel::Error::msg)?;
            public_origin(&config.app.url).map_err(laravel::Error::msg)?;
            parse_allowed_hosts(&config.section::<Golinks>().mcp_allowed_hosts)
                .map_err(|problem| laravel::Error::msg(format!("GOLINKS_MCP_ALLOWED_HOSTS: {problem}")))?;

            Ok(())
        })
        .with_errors(|errors, _| {
            errors.respond(http::errors::respond);
        })
        .with_routing(|routing, _| {
            routing
                .web(routes::web::routes)
                .routes(routes::api::routes)
                .routes(routes::mcp::routes)
                .routes(routes::internal::routes)
                .health("/_/healthz");
        })
        .with_middleware(|middleware, config| {
            middleware.trust_hosts(trusted_hosts(&config.app.url, config.section::<Golinks>()));

            middleware.append(referrer_policy).web(|web| {
                web.append(same_origin_referrer)
                    .append(inertia::middleware(HandleInertiaRequests));
            });
        })
}

/// `APP_URL` as the origin short links are shown under, without a trailing slash. It must be an
/// HTTP(S) origin: no path, query, fragment or credentials.
pub fn public_origin(app_url: &str) -> Result<String, &'static str> {
    let invalid = "APP_URL must be an HTTP(S) origin without a path";
    let url = url::Url::parse(app_url).map_err(|_| invalid)?;
    if !matches!(url.scheme(), "http" | "https")
        || url.host_str().is_none_or(str::is_empty)
        || !url.username().is_empty()
        || url.password().is_some()
        || url.query().is_some()
        || url.fragment().is_some()
        || url.path() != "/"
    {
        return Err(invalid);
    }

    Ok(app_url.trim_end_matches('/').to_owned())
}

/// The hosts the app answers to in production: its own address and subdomains, localhost (a
/// port-forward, a probe, an agent on the same machine), the other hosts it is reached at, and
/// the extra hosts MCP is reached at.
fn trusted_hosts(app_url: &str, config: &Golinks) -> Vec<String> {
    let mut hosts: Vec<String> = ["localhost", "127.0.0.1", "[::1]"].map(String::from).into();
    if let Some(host) = url::Url::parse(app_url)
        .ok()
        .and_then(|url| url.host_str().map(str::to_owned))
    {
        hosts.push(format!("*.{host}"));
        hosts.push(host);
    }
    hosts.extend(config.extra_hosts());
    hosts.extend(config.mcp_hosts());

    hosts
}

pub fn create() -> Application {
    configure().create()
}
