# Agent Instructions

Golinks is a self-hosted short-link service.
A full-stack Laravel for Go application (`go.laravel.com`) serves the redirects, an Inertia + Svelte 5 +
TypeScript directory page, a JSON API under `/_/api` and an MCP endpoint, backed by SQLite.

Read `PRODUCT.md` for user intent and `DESIGN.md` before changing the frontend.
The `README.md` and `justfile` are for humans: keep them current when changes are
user facing, avoid big restructures.

## Project Layout

- `main.go` — The entry point.
- `bootstrap/app.go` — The application's options: routes, middleware (trusted hosts, the referrer policies, Inertia), how errors are shaped, the database driver, migrations, commands and services. A setting that cannot be used stops the start here.
- `routes/` — `web.go` (the page and its changes, the only routes with a session), `bare.go` (`/_/api`, `/_/mcp`, the probes, the downloads, the first version's routes and the fallback that serves the short links) and `errors.go` (`RenderError`: errors outside the page keep the first version's shapes).
- `handlers/` — Request handlers by resource: `links/` renders the page and saves its changes; `imports/` imports a backup from the page; `redirects/` is the fallback that turns `/name/rest?query` into a redirect; `compat/` keeps the first version's routes; `exports/` the backups; `probes/` readiness; `api/links`, `api/settings`, `api/resolutions` and `api/imports` the JSON API; `mcp/` the MCP endpoint.
- `internal/` — The app's own logic:
  - `links/` — Every rule of a link, free of HTTP. `names.go` and `destination.go` are pure (names, and destinations expanded with Go's `text/template`, `net/url` and `time`); `links.go` holds the operations every face shares (list, get, create, update, delete, visits, resolve) and is the only writer of `links` and `link_clicks` besides the imports.
  - `backups/` — JSON-lines and CSV export and import.
  - `importer/` — The one-time move of the links from the database the Rust version kept (`golinks:import`).
  - `mcp/` — The MCP endpoint, hand-written: `mcp.go` answers JSON-RPC messages (stateless, one answer per POST), `tools.go` holds the tools, `schema.go` checks their arguments, `guard.go` is its host and origin policy.
  - `httpapi/` — What the handlers of `/_/api` share: `Guard` (the write guard), `Body` (a request body checked field by field) and the `application/problem+json` answers.
  - `httpx/` — The plain-text answers of the routes outside the page, the referrer policies, how allowed methods are listed, and `UnparsedBody`.
  - `settings/` — The app's own settings (`GOLINKS_*`) and the public origin taken from `APP_URL`.
  - `sqlitedb/` — The SQLite driver. See "The database" below.
- `services/` — What is built once at start and reached with `services.From(ctx)`: the settings. Packages under `internal/` reach them with `settings.From(ctx)`.
- `commands/` — Console commands: `start` (what the container runs: migrations, then the server), `import` (backup files) and `golinks:import` (the Rust version's database).
- `database/migrations/` — `links` and `link_clicks` (visits per minute), listed in `migrations.go`.
- `resources/views/app.html` — The root view the page is rendered into. `resources/resources.go` embeds the views in the binary and gives the root view `preferences`.
- `resources/js/pages/` — Inertia Svelte pages (`Links/Index.svelte`, `Error.svelte`).
- `resources/js/components/` — Svelte components; `resources/js/lib/` — frontend helpers.
- `resources/js/design-system/` — Synced design system; never edited by hand.
- `resources/css/app.css` — App layout and golinks-specific pieces.
- `tests/tests.go` — `tests.New(t)`, the client every feature test starts from; it sets every variable the app reads, so a local `.env` cannot change a result. `tests/feature/` holds the feature tests, one file per face. Rules are tested beside their package.
- `tests/fixtures/` — `go-links.json` (8,692 expansions, URLs, query strings, escapes, time layouts and names, produced by the first Go version) and `go-mcp-tools.json` (the tools as they were described). `internal/links/golden_test.go` and `tests/feature/mcp_test.go` hold the app to them.
- `Dockerfile`, `scripts/container-smoke.sh`, `.github/workflows/` — The container image, the script that checks it the way it is deployed, and the workflows: `build-image.yml` runs `ci.yml`, smoke-tests the image on both architectures and publishes `latest` and `sha-<commit>` from `main`.

## The database

SQLite, in one file, which may live on network storage. That decides one rule that must not be broken:

- **Never list the framework's SQLite driver** (`go.laravel.com/db/sqlite`) in `bootstrap/app.go`. It turns WAL on for every file database and has no setting to stop it; WAL needs memory shared between processes and is not safe on network storage. `internal/sqlitedb` is the same driver with the journal taken from the URL: `journal_mode` defaults to `delete` and `synchronous` to `full`. The image's and `.env.example`'s `DATABASE_URL` have no parameters. A test fails if the framework's driver is ever listed or either URL asks for WAL, and the smoke check fails if a `-wal` file appears.
- The image's database is `/data/database.sqlite`. Times are stored in SQLite's own format, in UTC, to the second.
- The Rust version kept its links in a file of the same name and the same tables, with RFC 3339 times and its own migration records. The app refuses to start on that file; `golinks:import <file>` reads it (read-only, never written) and copies `links` and `link_clicks` into a new database, once. It refuses a database that already has links, a file with a journal or a write-ahead log beside it, and the app's own file.
- Tests run on an in-memory database made fresh for each test; `tests/feature/database_test.go` uses a file opened the way the image opens it.

## Behavior Invariants

- All internal routes live under `/_/`; never reserve ordinary short names for operational routes. Assets are the framework's `/build/`. Every other path is a short link, handled by the fallback in `routes/bare.go`.
- Destinations expand with Go's `text/template`, print with `net/url` and format times with Go's layouts. Any change to `internal/links` must keep `internal/links/golden_test.go` passing; do not swap in a library with other semantics.
- Redirects are `302` with `Cache-Control: no-store` and count a visit per minute on `GET` only. The rest of the path is taken from the request as it was sent (`handlers/redirects`): the framework routes `/name/` as `/name`, but a final slash belongs to the destination. Every response sends `Referrer-Policy: no-referrer`, except the page, which keeps its referrer within the app (`same-origin`) so a failed save returns to the open editor.
- The page, `/_/api` and MCP share `internal/links`: the same validation, the same errors. MCP tells agents only sanitized errors (`Link not found`, `Links unavailable; try again`).
- `/_/api` writes need `X-Golink: 1`, a same-host `Origin` (when sent) and a JSON body of at most 64 KiB (16 MiB for `/_/api/import`). Its errors are `application/problem+json` with `title`, `status`, `detail` and, for an invalid body, `errors`. Its answers leave `<`, `>` and `&` as they are; the exports and MCP's text escape them, as Go's `encoding/json` does.
- `/_/api` and `/_/mcp` read their bodies themselves (`httpx.UnparsedBody`), so a body that is not JSON is answered in their own shapes and a name sent twice keeps its last value. The page's forms go through the framework, which trims what is typed.
- Errors outside the page keep the first version's shapes (`routes.RenderError`): plain text for the redirects and the routes under `/_/`, and `Method not allowed` with `Allow: GET, HEAD` for anything but a read of a short link.
- Read-only mode (`GOLINKS_READONLY`) refuses changes everywhere and hides the write tools from MCP.
- In production the app only answers its trusted hosts (`settings.Hosts`): the `APP_URL` host and its subdomains, localhost, `GOLINKS_TRUSTED_HOSTS` and `GOLINKS_MCP_ALLOWED_HOSTS`. Only the last also opens MCP. `/_/healthz` is the only route exempt. The framework reads a `Host` header that is not a host at all as `localhost` before any of the app's code runs.
- There is no authentication: the app runs on a trusted network or behind an authenticated proxy.
- Backups keep the first version's formats: links as JSON lines (written by `json.Encoder`) and history as `name,unix minute,clicks` CSV.
- MCP's answers are part of what agents rely on: the tools as `tests/fixtures/go-mcp-tools.json` describes them, ids echoed as sent, the wording of refused arguments.

## Commands

- Run everything locally: `pnpm dev` (the server, restarted on changes, and Vite)
- Run tests: `go test ./...` (filter by name, e.g. `go test ./tests/feature -run Redirect`)
- Run app commands: `go run . <command>` (e.g. `go run . route:list`, `go run . migrate`), or `laravel <command>`
- Vet Go: `go vet ./...`
- Format Go: `gofmt -w .`
- Typecheck frontend: `pnpm types:check`
- Frontend unit tests: `pnpm test` (`node --test` on `resources/js/lib/*.test.ts`)
- Lint/format frontend: `pnpm check` / `pnpm check:fix`
- Build frontend assets: `pnpm build`
- Everything at once: `just check`
- The app uses pnpm; where the bundled skills or framework docs say `npm run <script>`, use `pnpm <script>`.
- Container: `just image` builds it and `just smoke` runs `scripts/container-smoke.sh` against it. The image is distroless (no shell), runs as a non-root user with a read-only root, and writes only to `/data` and `/tmp`.

## Conventions

- Check the installed framework docs first. Never guess Laravel for Go APIs from Laravel PHP, from the Rust version or from other Go frameworks: use the `writing-laravel-go-apps` skill to locate and read the exact Markdown docs for the installed `go.laravel.com` version.
- Check sibling files before adding new code and match the application's existing patterns. One package per domain under `internal/`; do not grow a shared `actions` or `utils` package.
- Keep handlers lean and resource-oriented, using standard CRUD actions (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`): decode, call the domain package, render or encode. When an operation doesn't fit those verbs, create a focused sub-resource handler package.
- Write Go a Go programmer would call good. Errors are values: `internal/links` has a small set of its own (`ErrNotFound`, `ErrConflict`, `ErrReadOnly`, `*InvalidError`), and each face maps them to its answers in one place. `context.Context` comes first and carries the database, the clock and the settings. Declare a small interface where it is used; use concrete types everywhere else. No generic repositories.
- Use comments sparingly: only for a non-obvious *why*, never to narrate what the code does.
- Time comes from the application's clock (`date.Now(ctx)`, `links.Now(ctx)`), so tests can travel in time. Never `time.Now()` in a rule.
- Keep tests straightforward and focused on app behavior. Rules get table-driven tests beside the package; each face gets feature tests in `tests/feature`. Answers that clients rely on byte for byte are compared as text, not as decoded JSON. The test client follows redirects unless told otherwise (`WithoutRedirects`). Do not test framework behavior itself.

## Frontend Conventions

- `DESIGN.md` owns the theme, typography, layout, and interaction rules; read it before changing the frontend.
- The page gets its links as Inertia props and changes them with Inertia visits to the web routes under `/_/`. Its state (search, editor, help) lives in the URL and changes with Inertia's client-side `router.push`/`router.replace`. The template preview is the one call to `/_/api` (`/_/api/resolve`).
- Helpers imported by unit tests (`resources/js/lib/*.ts`) import each other with relative paths and the `.ts` extension, so `node --test` can load them.
- `resources/js/design-system/` is synced from the shared design system with `pnpm sync` and is never edited by hand.
- `resources/js/app.ts` imports the synced design-system CSS first, then `app.css` last, so app rules win ties with the theme; prefer tokens and class selectors over `!important`. `app.css` keeps `@layer ui-sdk;` as its first statement.
- The saved color scheme is applied before the page paints by a script that `pnpm build` (and `pnpm dev`) writes to `public/build/preferences.html` and the root view includes. It sits beside the built assets, so no path outside `/_/` and `/build/` is taken.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas:

- `writing-laravel-go-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Go style.
- `database-and-models` — Queries, connections, forward-only migrations and the schema builder (the app uses plain SQL through `db`, no models).
- `validation-and-input` — Typed request bodies (`r.Bind`, `r.Validate`), query structs and custom rules.
- `testing-laravel-go-apps` — Writing feature tests, database setup, and running commands in tests.
- `inertia-frontend` — Building Inertia v3 pages, shared props, and Vite Plus assets. Its examples are React; this app's pages are Svelte 5.
- `auth-and-authorization`, `queues-and-workflows` — Not used by this app, which has no users and no queue.
- `upgrading-laravel-go` — Upgrading `go.laravel.com` to the latest release and applying applicable changes from the bundled `docs/upgrade.md`.
