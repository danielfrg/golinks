# Golinks

A golinks service. Ready for self-hosting.

Go links are intuitive, easy-to-remember short links.
[Read more about them](https://golinks.github.io/golinks/).

**Personal project**: This is completely vibe coded for my own personal use. I won't be accepting feature requests or PRs. You're welcome to fork it and make it your own.

![Golinks](docs/screenshot.png)

## Installation

### Docker

```zsh
docker run -it \
  -p 127.0.0.1:8080:8080 \
  -v golinks-data:/data \
  -e APP_URL=http://localhost:8080 \
  -e APP_KEY=$(docker run --rm ghcr.io/danielfrg/golinks:latest key:generate --show) \
  ghcr.io/danielfrg/golinks:latest
```

- Open [http://localhost:8080](http://localhost:8080)
- The SQLite database is stored at `/data/database.sqlite`
- The container runs as UID/GID 65532 with a read-only root; it writes only to `/data` and `/tmp`

Published images support Linux AMD64 and ARM64. `latest` tracks `main`.

## Usage

Create a link in the UI and `go/name` redirects to its destination.

Names are case-insensitive and ignore hyphens: `meeting-notes` and `MeetingNotes` are the
same link.

Destinations can also be Go URL templates. For example, `go/g/something`
searches Google:

```text
https://www.google.com/{{if .Path}}search?q={{QueryEscape .Path}}{{end}}
```

Use **Try a path** in the editor to preview a template. Add `+` to a short
link (`go/name+`) to open its details instead of redirecting.

### Browser redirects

This works great with some of the [Redirect extensions](https://chromewebstore.google.com/detail/redirector/jegbdohdgebjljoljfeinojeobdabpjo?hl=en)

Config:

```
Redirect: http://go/*
To: https://go.example.net/$1
Example: http://go/page → https://go.example.net/page
```

You might also need this in Chrome, so searches for `go/name` also redirect:

```
Redirect: ^https:\/\/www\.google\.com\/search\?.*q=go(?:%2F|\/)([^&]+).*$
To: https://go.example.net/$1
```

### Backups

Use **Export links** and **Import links** in the footer to move links between
instances as JSONL files. Or with the CLI:

```shell
docker run --rm -v golinks-data:/data -v "$PWD:/backup:ro" ghcr.io/danielfrg/golinks:latest \
  import --links /backup/golinks.jsonl --stats /backup/golinks-stats.csv
```

### API

Scripts can manage links through the JSON API under `/_/api`: `GET`/`POST /_/api/links`,
`GET`/`PUT`/`DELETE /_/api/links/{short}`, `GET /_/api/settings`, `POST /_/api/resolve`
(preview a destination) and `POST /_/api/import`. Changes need the `X-Golink: 1` header and a
JSON body.

### MCP

Agents can manage links through the MCP endpoint at `/_/mcp` (Streamable HTTP).
Tools: `search_links`, `get_link`, `resolve_link`, `create_link`, and
`update_link`.

MCP only accepts requests addressed to localhost. Behind a proxy, set
`GOLINKS_MCP_ALLOWED_HOSTS` to the hostnames agents use.

### Security

There is no authentication: anyone who can reach the service can manage links,
so run it on a trusted network or behind an authenticated proxy.

## Configuration

| Variable                    | Default                                                  |
| --------------------------- | -------------------------------------------------------- |
| `APP_URL`                   | `http://localhost` (the image needs it set)              |
| `APP_KEY`                   | none; generate one with `key:generate --show`            |
| `DATABASE_URL`              | `sqlite:///data/database.sqlite` in the image            |
| `GOLINKS_READONLY`          | `false`                                                  |
| `GOLINKS_TRUSTED_HOSTS`     | unset (other hostnames the app is reached at)            |
| `GOLINKS_MCP_ALLOWED_HOSTS` | unset (MCP allows localhost only)                        |
| `SERVER_HOST`, `SERVER_PORT`| `0.0.0.0`, `8080` in the image                           |

`APP_URL` is the origin short links are shown under. In production the app only answers
its own hosts: the `APP_URL` host and its subdomains, localhost, `GOLINKS_TRUSTED_HOSTS` and
`GOLINKS_MCP_ALLOWED_HOSTS`. Liveness is `/_/healthz` (answered on any host); readiness is
`/_/readyz`. The database keeps SQLite's rollback journal and never a write-ahead log, so it
may live on network storage; leave `DATABASE_URL` without parameters.

### Upgrading from the Rust version

Earlier images kept their links in `/data/database.sqlite` too, in a format this version
does not write. It refuses to start on that file. To bring the links across, stop the old
container, move the file aside and import it once:

```shell
docker run --rm -v golinks-data:/data busybox \
  mv /data/database.sqlite /data/database.rust.sqlite
docker run --rm -v golinks-data:/data ghcr.io/danielfrg/golinks:latest \
  golinks:import /data/database.rust.sqlite
```

The old file is only read. The command prints how many links and visit counts it found and
copied, and refuses a database that already has links. Delete `database.rust.sqlite` once the
new version is serving.

## Development

Requires Go 1.27, Node 26, pnpm 10, and just.

```shell
cp .env.example .env
just install
go run . key:generate
go run . migrate
just dev
```

`just dev` runs the server and the Vite dev server together, restarting on changes. Open
[http://localhost:8000](http://localhost:8000). Run `just check` before sending changes. See
`AGENTS.md` for project structure and conventions.

`resources/js/design-system/` holds the theme and shared components, synced from
the shared design system. Don't edit it by hand.

## Build

```zsh
just build
```

```zsh
just smoke
```
