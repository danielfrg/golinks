# Agent Instructions

Golinks is a self-hosted short-link service.
A full-stack Laravel for Rust application serves the redirects, an Inertia + Svelte 5 +
TypeScript directory page, a JSON API under `/_/api` and an MCP endpoint, backed by SQLite.

Read `PRODUCT.md` for user intent and `DESIGN.md` before changing the frontend.
The `README.md` and `justfile` are for humans: keep them current when changes are
user facing, avoid big restructures.

## Migration

The app was ported from a Go + Svelte implementation (on `main` before the port, commit
`9b8d59c`). `src/console/import_legacy.rs` (`import:legacy <golink.db>`) copies that app's
database once (`--if-empty` makes it a no-op once links exist, so it can run on every start) and is temporary: delete it with its tests in `tests/import.rs`, the legacy step
of `scripts/container-smoke.sh` and the `rusqlite` dependency once production is imported.
Remove this section then.

## Project Layout

- `src/app.rs` — Application configuration (`Application::configure()`): settings checks, error shapes, routing, trusted hosts and middleware.
- `src/routes/` — Route definitions: `web.rs` (the page and its changes), `api.rs` (`/_/api`), `mcp.rs` (`/_/mcp`), and `internal.rs` (probes, downloads, the old app's routes and the redirect fallback). Only `web.rs` runs the `web` group.
- `src/http/handlers/` — `links.rs` renders the page and saves its changes; `imports.rs` imports a backup from the page; `redirects.rs` is the fallback that turns `/name/rest?query` into a redirect; `compat.rs` keeps the old app's routes; `exports.rs` the backups; `api/` the JSON API; `mcp.rs` the MCP endpoint.
- `src/http/middleware/` — `HandleInertiaRequests`, the referrer policies, `guard_api` (the `/_/api` write guard) and `protect_mcp` (the MCP host and origin policy).
- `src/http/errors.rs` — Error responses outside the page keep the Go app's shapes.
- `src/actions/` — The operations every caller shares: `links.rs` (list, get, create, update, delete, visits, resolve) and `backups.rs` (JSON-lines and CSV export and import).
- `src/links/` — Framework-free: names and destinations (`mod.rs`), and ports of Go's `text/template` (`template/`), `net/url` (`url.rs`) and time layouts (`time.rs`), so destinations expand exactly as they did in Go.
- `src/mcp/` — The MCP endpoint: `mod.rs` answers JSON-RPC messages (stateless, one answer per POST), `tools.rs` holds the tools, `schema.rs` checks their arguments.
- `src/console/` — `start` (what the container runs: migrations, then the server), `import` (backup files) and the temporary `import:legacy`.
- `src/config/` — `golinks.rs` holds the app's own settings (`GOLINKS_*`); `database.rs` stores times to the second.
- `database/migrations/` — `links` and `link_clicks` (visits per minute).
- `resources/js/pages/` — Inertia Svelte pages (`Links/Index.svelte`, `Error.svelte`).
- `resources/js/components/` — Svelte components; `resources/js/lib/` — frontend helpers.
- `resources/js/design-system/` — Synced design system; never edited by hand.
- `resources/css/app.css` — App layout and golinks-specific pieces.
- `tests/` — Feature tests (`#[laravel::test]`) and the ported Go tests. `tests/golden.rs` checks the template, URL and time ports against `tests/fixtures/go-links.json`, produced by the Go code; `tests/mcp.rs` checks the tools against `tests/fixtures/go-mcp-tools.json`. Tests run on an in-memory SQLite database and never read the settings of `.env` (`src/testing.rs` sets every variable the app reads).

## Behavior Invariants

- Keep SQLite's rollback journal (`journal_mode=delete`, set in `DATABASE_URL`); the database lives on network storage. `tests/database.rs` checks that the image and `.env.example` agree.
- All internal routes live under `/_/`; never reserve ordinary short names for operational routes. Assets are the framework's `/build/`. Every other path is a short link, handled by the fallback in `src/routes/internal.rs`.
- Destinations expand with Go template semantics, Go URL printing and Go time layouts. Any change to `src/links/` must keep `tests/golden.rs` passing; do not swap in a crate with other semantics.
- Redirects are `302` with `Cache-Control: no-store` and count a visit per minute on `GET` only. Every response sends `Referrer-Policy: no-referrer`, except the page, which keeps its referrer within the app (`same-origin`) so a failed save returns to the open editor.
- The page, `/_/api` and MCP share `src/actions/links.rs`: the same validation, the same errors. MCP write tools use the same validation as the HTTP API. MCP tells agents only sanitized errors (`Link not found`, `Links unavailable; try again`).
- `/_/api` writes need `X-Golink: 1`, a same-host `Origin` (when sent) and a JSON body of at most 64 KiB (16 MiB for `/_/api/import`). Its errors are Huma-style `application/problem+json`.
- Read-only mode (`GOLINKS_READONLY`) refuses changes everywhere and hides the write tools from MCP.
- In production the app only answers its trusted hosts (`trusted_hosts` in `src/app.rs`): the `APP_URL` host and its subdomains, localhost, `GOLINKS_TRUSTED_HOSTS` and `GOLINKS_MCP_ALLOWED_HOSTS`. Only the last also opens MCP. `/_/healthz` is the only route exempt.
- There is no authentication: the app runs on a trusted network or behind an authenticated proxy.
- Backups keep the Go app's formats: links as JSON lines (written like Go's `json.Encoder`) and history as `name,unix minute,clicks` CSV.

## Commands

- Run tests: `cargo test` (filter by name, e.g. `cargo test redirects`)
- Run app commands: `laravel <command>` (e.g. `laravel route:list`, `laravel migrate`), or `cargo run -- <command>` if the `laravel` CLI is not installed
- Lint Rust: `cargo clippy --all-targets`
- Format Rust: `cargo fmt`
- Run everything locally: `pnpm dev` (server and Vite)
- Typecheck frontend: `pnpm types:check`
- Frontend unit tests: `pnpm test` (`node --test` on `resources/js/lib/*.test.ts`)
- Lint/format frontend: `pnpm check` / `pnpm check:fix`
- Build frontend assets: `pnpm build`
- Everything at once: `just check`
- The app uses pnpm; where the bundled skills or framework docs say `npm run <script>`, use `pnpm <script>`.
- Container: `just image` builds it and `just smoke` runs `scripts/container-smoke.sh` against it. The image is distroless (no shell), runs as a non-root user with a read-only root, and writes only to `/data`.

## Conventions

- Check the installed framework docs first. Never guess Laravel for Rust APIs from Laravel PHP or other Rust frameworks—use the `writing-laravel-rust-apps` skill to locate and read the exact Markdown docs for the installed `laravel-rust` version.
- Check sibling files before adding new code and match the application's existing patterns. Be disciplined about creating new folders—organize cleanly by domain.
- Keep handlers lean and resource-oriented, using standard CRUD actions (`index`, `show`, `create`, `store`, `edit`, `update`, `destroy`). When an operation doesn't fit those verbs, create a focused sub-resource handler module rather than adding custom verb functions to an existing resource.
- Write expressive, direct, idiomatic Rust. Favor clear domain names, short cohesive functions, and shallow structure over layers of indirection (no speculative repositories or abstract wrappers). Use comments sparingly—only for a non-obvious *why*, never to narrate what the code does.
- Keep tests straightforward and focused on app behavior. Write HTTP feature tests (`app.get`, `app.post`, etc.) and test the link rules directly. Verify changes with real tests rather than throwaway scripts, and do not test framework behavior itself.

## Frontend Conventions

- `DESIGN.md` owns the theme, typography, layout, and interaction rules; read it before changing the frontend.
- The page gets its links as Inertia props and changes them with Inertia visits to the web routes under `/_/`. Its state (search, editor, help) lives in the URL and changes with Inertia's client-side `router.push`/`router.replace`. The template preview is the one call to `/_/api` (`/_/api/resolve`).
- Helpers imported by unit tests (`resources/js/lib/*.ts`) import each other with relative paths and the `.ts` extension, so `node --test` can load them.
- `resources/js/design-system/` is synced from the shared design system with `pnpm sync` and is never edited by hand.
- `resources/js/app.ts` imports the synced design-system CSS first, then `app.css` last, so app rules win ties with the theme; prefer tokens and class selectors over `!important`. `app.css` keeps `@layer ui-sdk;` as its first statement.
- The saved color scheme is applied before the page paints by `resources/views/preferences.html`, which `pnpm build` writes and the root view includes. It is a view rather than a public file, so no path outside `/_/` and `/build/` is taken.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas:

- `writing-laravel-rust-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Rust style.
- `database-and-models` — Typed queries, connections and migrations (the app uses `db::query!`, no models).
- `validation-and-input` — Typed request bodies (`Valid<T>`), query structs (`Query<T>`), and custom rules.
- `testing-laravel-rust-apps` — Writing feature tests and swapping services.
- `inertia-frontend` — Building Inertia v3 pages, shared props, and Vite Plus assets (this app uses Svelte).
- `upgrading-laravel-rust` — Upgrading `laravel-rust` to the latest release and applying applicable changes from the bundled `docs/upgrade.md`.
