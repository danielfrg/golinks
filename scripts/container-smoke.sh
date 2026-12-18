#!/usr/bin/env bash
# Runs the image the way it is deployed (read-only root, one data volume) and checks the page,
# the redirects, /_/api, MCP and the host rules, that links survive a graceful restart, that
# backups import from the browser API and the command line, that the links of the Rust version's
# database come across, and that the database never uses a write-ahead log.
set -euo pipefail
image_ref=${1:?usage: container-smoke.sh IMAGE}
smoke_dir=$(mktemp -d)
smoke_suffix=$(basename "$smoke_dir" | tr -cd '[:alnum:]')
helper_image=busybox:1.37
containers=()
volumes=()
cleanup() {
  if ((${#containers[@]})); then docker rm -f "${containers[@]}" >/dev/null 2>&1 || true; fi
  if ((${#volumes[@]})); then docker volume rm "${volumes[@]}" >/dev/null 2>&1 || true; fi
  rm -rf "$smoke_dir"
}
trap cleanup EXIT

[[ $(docker image inspect "$image_ref" --format '{{.Config.User}}') == 65532:65532 ]]
app_key=$(docker run --rm "$image_ref" key:generate --show)
[[ $app_key == base64:* ]]

new_volume() {
  smoke_volume="golinks-smoke-${smoke_suffix}-$1"
  volumes+=("$smoke_volume")
  docker volume create "$smoke_volume" >/dev/null
}
start_server() {
  server_name="golinks-smoke-${smoke_suffix}-$1"
  local data_volume=$2 listen_port
  listen_port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')
  base="http://127.0.0.1:$listen_port"
  containers+=("$server_name")
  docker run -d --name "$server_name" --read-only --tmpfs /tmp \
    -p "127.0.0.1:$listen_port:8080" -v "$data_volume:/data" \
    -e "APP_KEY=$app_key" -e "APP_URL=https://go.example.com" \
    -e "GOLINKS_TRUSTED_HOSTS=public.example.net" -e "GOLINKS_MCP_ALLOWED_HOSTS=mcp.example.net" \
    "$image_ref" >/dev/null
  for _ in {1..100}; do
    if curl --fail --silent "$base/_/readyz" >/dev/null; then return; fi
    sleep .2
  done
  docker logs "$server_name"
  return 1
}
stop_server() {
  docker stop --time 30 "$server_name" >/dev/null
  [[ $(docker inspect "$server_name" --format '{{.State.ExitCode}}') == 0 ]]
  docker rm "$server_name" >/dev/null
}
# The database is one file with a rollback journal: a write-ahead log needs memory shared
# between processes, which network storage cannot give.
no_wal() {
  local files
  files=$(docker run --rm -v "$1:/data" "$helper_image" ls /data)
  grep -qx 'database.sqlite' <<<"$files"
  if grep -Eq -- '-(wal|shm)$' <<<"$files"; then
    echo "The database uses a write-ahead log: $files" >&2
    return 1
  fi
}
request() {
  curl --fail --silent -H 'Content-Type: application/json' -H 'X-Golink: 1' "$@"
}
status() {
  curl --silent -o /dev/null -w '%{http_code}' "$@"
}
mcp() {
  curl --fail --silent -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -d "$1" "$base/_/mcp"
}

new_volume source; source_volume=$smoke_volume
start_server source "$source_volume"

# The page and its assets.
curl --fail --silent "$base/_/healthz" >/dev/null
curl --fail --silent "$base/" > "$smoke_dir/index.html"
python3 - "$smoke_dir/index.html" > "$smoke_dir/asset" <<'PY'
import re,sys
text=open(sys.argv[1]).read()
assert '"component":"Links/Index"' in text, 'the directory page is missing'
assert 'Golinks' in text
asset=re.search(r'src="(/build/assets/[^"]+\.js)"',text)
assert asset, 'built frontend asset missing'
print(asset.group(1))
PY
curl --fail --silent "$base$(cat "$smoke_dir/asset")" >/dev/null

# In production only the app's own hosts are answered; /_/healthz answers any, for probes.
[[ $(status -H 'Host: evil.example.net' "$base/") == 400 ]]
[[ $(status -H 'Host: evil.example.net' "$base/_/healthz") == 200 ]]
[[ $(status -H 'Host: go.example.com' "$base/") == 200 ]]
[[ $(status -H 'Host: public.example.net' "$base/") == 200 ]]
# MCP answers on localhost and its own hosts, not on the other hosts of the app.
ping='{"jsonrpc":"2.0","id":1,"method":"ping"}'
mcp_headers=(-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream')
[[ $(status -H 'Host: public.example.net' "${mcp_headers[@]}" -d "$ping" "$base/_/mcp") == 403 ]]
[[ $(status -H 'Host: mcp.example.net' "${mcp_headers[@]}" -d "$ping" "$base/_/mcp") == 200 ]]

# Links through /_/api, a preview, and redirects.
request -d '{"short":"wiki","long":"https://example.org/wiki/"}' "$base/_/api/links" >/dev/null
request -d '{"short":"search","long":"https://example.org/?q={{QueryEscape .Path}}"}' "$base/_/api/links" >/dev/null
request -d '{"short":"alias","long":"/wiki"}' "$base/_/api/links" >/dev/null
[[ $(status -H 'Content-Type: application/json' -d '{"short":"x","long":"https://example.org/"}' "$base/_/api/links") == 403 ]]
request -d '{"long":"https://example.org/?q={{QueryEscape .Path}}","path":"a b","query":""}' "$base/_/api/resolve" \
  | python3 -c 'import json,sys;assert json.load(sys.stdin)["url"]=="https://example.org/?q=a+b"'
for uri in /wiki /wiki /search/hello /alias; do
  [[ $(status "$base$uri") == 302 ]]
done
[[ $(curl --silent -o /dev/null -w '%{redirect_url}' "$base/search/a%20b?page=2") == 'https://example.org/?page=2&q=a+b' ]]
[[ $(status "$base/missing") == 404 ]]

# MCP: the same five tools, and a search that sees the links.
mcp '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}' \
  | python3 -c 'import json,sys;assert json.load(sys.stdin)["result"]["serverInfo"]["name"]=="golinks"'
mcp '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  | python3 -c 'import json,sys;assert [t["name"] for t in json.load(sys.stdin)["result"]["tools"]]==["create_link","get_link","resolve_link","search_links","update_link"]'
mcp '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_links","arguments":{"sort":"clicks"}}}' \
  | python3 -c 'import json,sys;r=json.load(sys.stdin)["result"]["structuredContent"];assert r["total"]==3 and [(l["short"],l["clicks"]) for l in r["links"]]==[("search",2),("wiki",2),("alias",1)], r'

# A graceful stop, and the links are still there after a restart.
curl --fail --silent "$base/_/api/links" > "$smoke_dir/expected.json"
no_wal "$source_volume"
stop_server
no_wal "$source_volume"
start_server source "$source_volume"
curl --fail --silent "$base/_/api/links" > "$smoke_dir/restarted.json"
cmp "$smoke_dir/expected.json" "$smoke_dir/restarted.json"

# Backups round trip through the browser's import.
curl --fail --silent "$base/_/export" > "$smoke_dir/golinks.jsonl"
curl --fail --silent "$base/_/export-stats" > "$smoke_dir/golinks-stats.csv"
python3 - "$smoke_dir" <<'PY'
import json,sys,pathlib
p=pathlib.Path(sys.argv[1]);links=(p/'golinks.jsonl').read_text();stats=(p/'golinks-stats.csv').read_text()
(p/'import.json').write_text(json.dumps({'links':links,'stats':stats}))
(p/'invalid.json').write_text(json.dumps({'links':json.dumps({'short':'fresh','long':'https://example.org/'})+'\n{broken'}))
PY
new_volume target; target_volume=$smoke_volume
start_server target "$target_volume"
request --data-binary "@$smoke_dir/import.json" "$base/_/api/import" >/dev/null
request --data-binary "@$smoke_dir/import.json" "$base/_/api/import" \
  | python3 -c 'import json,sys;r=json.load(sys.stdin);assert r["imported"]==0 and r["skipped"]==3, r'
[[ $(status -H 'Content-Type: application/json' -H 'X-Golink: 1' --data-binary "@$smoke_dir/invalid.json" "$base/_/api/import") == 422 ]]
curl --fail --silent "$base/_/api/links" > "$smoke_dir/restored.json"
cmp "$smoke_dir/expected.json" "$smoke_dir/restored.json"
curl --fail --silent "$base/_/export-stats" > "$smoke_dir/restored.csv"
cmp "$smoke_dir/golinks-stats.csv" "$smoke_dir/restored.csv"

# The command-line import, into a new volume.
chmod 755 "$smoke_dir"
chmod 644 "$smoke_dir/golinks.jsonl" "$smoke_dir/golinks-stats.csv"
new_volume cli; cli_volume=$smoke_volume
docker run --rm --read-only --tmpfs /tmp -v "$cli_volume:/data" -v "$smoke_dir:/backup:ro" "$image_ref" \
  import --links /backup/golinks.jsonl --stats /backup/golinks-stats.csv >/dev/null
start_server cli "$cli_volume"
curl --fail --silent "$base/_/api/links" > "$smoke_dir/cli.json"
cmp "$smoke_dir/expected.json" "$smoke_dir/cli.json"
if docker run --rm --read-only -v "$smoke_dir:/backup:ro" \
  -e 'DATABASE_URL=sqlite:///unwritable/database.sqlite' "$image_ref" \
  import --links /backup/golinks.jsonl 2>/dev/null; then
  echo 'Unwritable database should fail' >&2
  exit 1
fi
stop_server
no_wal "$cli_volume"

# The links of the Rust version's database come across into a new volume, once.
python3 - "$smoke_dir/database.rust.sqlite" <<'PY'
import sqlite3,sys
old=sqlite3.connect(sys.argv[1])
old.executescript("""
CREATE TABLE `migrations` (`id` integer primary key autoincrement not null, `migration` varchar not null, `batch` integer not null);
INSERT INTO migrations (migration, batch) VALUES ('2026_12_10_000001_create_links_table', 1), ('2026_12_10_000002_create_link_clicks_table', 1);
CREATE TABLE `links` (`id` integer primary key autoincrement not null, `key` text not null, `short` text not null, `long` text not null, `created_at` datetime not null, `updated_at` datetime not null);
CREATE UNIQUE INDEX `links_key_unique` on `links` (`key`);
CREATE TABLE `link_clicks` (`link_id` integer not null, `minute` datetime not null, `clicks` integer not null, primary key (`link_id`, `minute`), constraint `link_clicks_link_id_foreign` foreign key (`link_id`) references `links` (`id`) on delete cascade, constraint `link_clicks_clicks_check` check (`clicks` >= 0));
INSERT INTO links (id, key, short, long, created_at, updated_at) VALUES
  (1, 'wiki', 'wiki', 'https://example.org/wiki/', '2026-12-18T20:34:50+00:00', '2026-12-18T21:00:00+00:00'),
  (3, 'meetingnotes', 'Meeting-Notes', 'https://example.org/{{.Path}}', '2026-10-13T00:00:00+00:00', '2026-10-13T00:00:59+00:00');
INSERT INTO link_clicks (link_id, minute, clicks) VALUES
  (1, '2026-12-18T20:34:00+00:00', 1), (1, '2026-12-18T20:35:00+00:00', 4), (3, '2026-10-13T00:00:00+00:00', 3);
""")
old.commit(); old.close()
PY
chmod 644 "$smoke_dir/database.rust.sqlite"
new_volume rust; rust_volume=$smoke_volume
docker run --rm --read-only --tmpfs /tmp -v "$rust_volume:/data" -v "$smoke_dir:/backup:ro" "$image_ref" \
  golinks:import /backup/database.rust.sqlite >/dev/null
if docker run --rm --read-only --tmpfs /tmp -v "$rust_volume:/data" -v "$smoke_dir:/backup:ro" "$image_ref" \
  golinks:import /backup/database.rust.sqlite >/dev/null 2>&1; then
  echo 'A second import into a database with links should fail' >&2
  exit 1
fi
start_server rust "$rust_volume"
curl --fail --silent "$base/_/api/links" | python3 -c '
import json,sys
links=json.load(sys.stdin)["links"]
assert links==[
  {"short":"Meeting-Notes","long":"https://example.org/{{.Path}}","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:59Z","clicks":3},
  {"short":"wiki","long":"https://example.org/wiki/","created":"2026-12-18T20:34:50Z","lastEdit":"2026-12-18T21:00:00Z","clicks":5},
], links'
[[ $(curl --fail --silent "$base/_/export-stats") == $'meetingnotes,1791849600,3\nwiki,1797626040,1\nwiki,1797626100,4' ]]
[[ $(curl --silent -o /dev/null -w '%{redirect_url}' "$base/meetingnotes/a") == 'https://example.org/a' ]]
no_wal "$rust_volume"

# The app does not start on the Rust version's own file: it says to import it instead.
new_volume refused; refused_volume=$smoke_volume
docker run --rm -v "$refused_volume:/data" -v "$smoke_dir:/backup:ro" "$helper_image" \
  sh -c 'cp /backup/database.rust.sqlite /data/database.sqlite && chown -R 65532:65532 /data'
if refusal=$(docker run --rm --read-only --tmpfs /tmp -v "$refused_volume:/data" \
  -e "APP_KEY=$app_key" -e 'APP_URL=https://go.example.com' "$image_ref" 2>&1); then
  echo "The app started on the Rust version's database" >&2
  exit 1
fi
grep -q 'golinks:import' <<<"$refusal"

printf 'Container verified: page, host rules, API, redirects, MCP, nonroot storage, rollback journal, graceful stop, restart persistence, backup round trips and the import of the Rust database.\n'
