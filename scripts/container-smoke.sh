#!/usr/bin/env bash
# Runs the image the way it is deployed (read-only root, one data volume) and checks the page,
# the redirects, /_/api, MCP and the host rules, that links survive a graceful restart, and that
# backups and the Go app's database import from the browser API and the command line.
set -euo pipefail
image_ref=${1:?usage: container-smoke.sh IMAGE}
smoke_dir=$(mktemp -d)
smoke_suffix=$(basename "$smoke_dir" | tr -cd '[:alnum:]')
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
assert 'Links\\/Index' in text, 'the directory page is missing'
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
stop_server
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
  -e 'DATABASE_URL=sqlite:///unwritable/database.sqlite?mode=rwc' "$image_ref" \
  import --links /backup/golinks.jsonl 2>/dev/null; then
  echo 'Unwritable database should fail' >&2
  exit 1
fi

# The one-time import of the Go app's database.
python3 - "$smoke_dir/golink.db" <<'PY'
import sqlite3,sys
db=sqlite3.connect(sys.argv[1])
db.executescript("""
CREATE TABLE Links(ID TEXT PRIMARY KEY,Short TEXT NOT NULL,Long TEXT NOT NULL,Created INTEGER NOT NULL,LastEdit INTEGER NOT NULL,Owner TEXT NOT NULL DEFAULT '');
CREATE TABLE Stats(ID TEXT NOT NULL REFERENCES Links(ID) ON DELETE CASCADE,Created INTEGER NOT NULL,Clicks INTEGER NOT NULL CHECK (Clicks >= 0),PRIMARY KEY (ID, Created));
INSERT INTO Links VALUES('meetingnotes','Meeting-Notes','https://example.org/{{.Path}}',1654294500,1654294560,'');
INSERT INTO Stats VALUES('meetingnotes',1654294500,3),('meetingnotes',1654294560,4);
""")
db.commit()
PY
chmod 644 "$smoke_dir/golink.db"
new_volume legacy; legacy_volume=$smoke_volume
docker run --rm --read-only --tmpfs /tmp -v "$legacy_volume:/data" -v "$smoke_dir:/backup:ro" "$image_ref" \
  import:legacy --if-empty /backup/golink.db >/dev/null
# Run again, as on a restart, it leaves the imported links alone.
docker run --rm --read-only --tmpfs /tmp -v "$legacy_volume:/data" -v "$smoke_dir:/backup:ro" "$image_ref" \
  import:legacy --if-empty /backup/golink.db >/dev/null
start_server legacy "$legacy_volume"
curl --fail --silent "$base/_/api/links/meetingnotes" \
  | python3 -c 'import json,sys;l=json.load(sys.stdin);assert l=={"short":"Meeting-Notes","long":"https://example.org/{{.Path}}","created":"2022-06-03T22:15:00Z","lastEdit":"2022-06-03T22:16:00Z","clicks":7}, l'
[[ $(curl --silent -o /dev/null -w '%{redirect_url}' "$base/MeetingNotes/a") == 'https://example.org/a' ]]

printf 'Container verified: page, host rules, API, redirects, MCP, nonroot storage, graceful stop, restart persistence, backup round trips and the legacy import.\n'
