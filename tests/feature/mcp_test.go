package feature_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/tests"
)

// mcpPost sends a body to the MCP endpoint the way an agent does, at the host given.
func mcpPost(client *laraveltest.Client, host, body string, headers ...string) *webtest.Response {
	headers = append([]string{"Content-Type", "application/json", "Accept", "application/json, text/event-stream"}, headers...)

	return send(client, "POST", "http://"+host+"/_/mcp", body, headers...)
}

func rpc(method string, params any) string {
	message := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		message["params"] = params
	}

	return string(mustJSON(message))
}

// result is the result of a request that was answered, as it was written.
func result(t *testing.T, client *laraveltest.Client, method string, params any) string {
	t.Helper()
	res := mcpPost(client, "localhost", rpc(method, params)).
		AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertHeader("Cache-Control", "no-cache, no-transform")
	const before, after = `{"jsonrpc":"2.0","id":1,"result":`, `}`
	if !strings.HasPrefix(res.Body, before) || !strings.HasSuffix(res.Body, after) {
		t.Fatalf("%s answered %s", method, res.Body)
	}

	return res.Body[len(before) : len(res.Body)-len(after)]
}

// call runs a tool and gives its structured output, or the error text the agent is told.
func call(t *testing.T, client *laraveltest.Client, name string, arguments any) (map[string]any, error) {
	t.Helper()
	var answer struct {
		Content           []struct{ Type, Text string }
		StructuredContent map[string]any
		IsError           bool
	}
	if err := json.Unmarshal([]byte(result(t, client, "tools/call", map[string]any{"name": name, "arguments": arguments})), &answer); err != nil {
		t.Fatal(err)
	}
	if len(answer.Content) != 1 || answer.Content[0].Type != "text" {
		t.Fatalf("content = %+v", answer.Content)
	}
	if answer.IsError {
		return nil, errors.New(answer.Content[0].Text)
	}
	var text map[string]any
	if err := json.Unmarshal([]byte(answer.Content[0].Text), &text); err != nil || !reflect.DeepEqual(text, answer.StructuredContent) {
		t.Fatalf("the text and the structured content differ: %s (%v)", answer.Content[0].Text, err)
	}

	return answer.StructuredContent, nil
}

func refusal(t *testing.T, client *laraveltest.Client, name string, arguments any) string {
	t.Helper()
	if _, err := call(t, client, name, arguments); err != nil {
		return err.Error()
	}

	return ""
}

func TestToolsAreDescribedExactlyAsBefore(t *testing.T) {
	client := tests.New(t)

	var listed struct {
		Tools      any
		CacheScope string
		TTL        *int `json:"ttlMs"`
	}
	if err := json.Unmarshal([]byte(result(t, client, "tools/list", nil)), &listed); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("../fixtures/go-mcp-tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected any
	if err := json.Unmarshal(fixture, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(listed.Tools, expected) {
		t.Errorf("the tools are not described as in the fixture:\n%s", mustJSON(listed.Tools))
	}
	if listed.CacheScope != "public" || listed.TTL == nil || *listed.TTL != 0 {
		t.Errorf("cacheScope = %q, ttlMs = %v", listed.CacheScope, listed.TTL)
	}
}

func TestTheProtocolIsAnsweredAsBefore(t *testing.T) {
	client := tests.New(t)
	const newest = `{"protocolVersion":"2025-11-25","capabilities":{"logging":{},"tools":{"listChanged":true}},"serverInfo":{"name":"golinks","version":"0.1.0"}}`

	for _, c := range []struct {
		method string
		params any
		want   string
	}{
		{"initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}, strings.Replace(newest, "2025-11-25", "2025-06-18", 1)},
		{"initialize", map[string]any{"protocolVersion": "2024-11-05"}, strings.Replace(newest, "2025-11-25", "2024-11-05", 1)},
		{"initialize", map[string]any{"protocolVersion": "1999-01-01"}, newest},
		{"initialize", map[string]any{"protocolVersion": 5}, newest},
		{"initialize", nil, newest},
		{"ping", nil, `{}`},
		{"logging/setLevel", map[string]any{"level": "debug"}, `{}`},
		{"resources/list", nil, `{"resources":[],"cacheScope":"public","ttlMs":0}`},
		{"prompts/list", nil, `{"prompts":[],"cacheScope":"public","ttlMs":0}`},
	} {
		if got := result(t, client, c.method, c.params); got != c.want {
			t.Errorf("%s %v\n got  %s\n want %s", c.method, c.params, got, c.want)
		}
	}

	cursor := mcpPost(client, "localhost", rpc("tools/list", map[string]any{"cursor": "x"})).AssertOK()
	if want := `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"invalid params"}}`; cursor.Body != want {
		t.Errorf("a cursor is answered %s", cursor.Body)
	}
	if !strings.HasPrefix(result(t, client, "tools/list", map[string]any{"cursor": nil}), `{"tools":[{"name":"create_link","description":"Create a short link. Fails if its normalized name already exists.","annotations":{"destructiveHint":false,"idempotentHint":false,"openWorldHint":false,"readOnlyHint":false},"inputSchema":{"type":"object","properties":{"destination":{"type":"string"},"short":{"type":"string"}},"required":["short","destination"],"additionalProperties":false},"outputSchema":`) {
		t.Error("the list of tools is not written as it was")
	}
}

func TestAnIDIsEchoedAsItWasSent(t *testing.T) {
	client := tests.New(t)

	for _, id := range []string{`1`, `"abc"`, `0`, `-7`, `{"a":1}`, `"<&>"`} {
		res := mcpPost(client, "localhost", `{"jsonrpc":"2.0","id":`+id+`,"method":"ping"}`).AssertOK()
		if want := `{"jsonrpc":"2.0","id":` + id + `,"result":{}}`; res.Body != want {
			t.Errorf("id %s: %s", id, res.Body)
		}
	}
}

func TestToolsFollowTheLinkContracts(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC))

	created := result(t, client, "tools/call", map[string]any{"name": "create_link", "arguments": map[string]any{"short": "Docs-Home", "destination": "https://example.net/docs?a=1&b=<x>"}})
	want := `{"content":[{"type":"text","text":"{\"clicks\":0,\"created\":\"2026-10-16T12:00:00Z\",\"lastEdit\":\"2026-10-16T12:00:00Z\",\"long\":\"https://example.net/docs?a=1\\u0026b=\\u003cx\\u003e\",\"public_url\":\"http://go.test/Docs-Home\",\"short\":\"Docs-Home\"}"}],` +
		`"structuredContent":{"clicks":0,"created":"2026-10-16T12:00:00Z","lastEdit":"2026-10-16T12:00:00Z","long":"https://example.net/docs?a=1&b=<x>","public_url":"http://go.test/Docs-Home","short":"Docs-Home"}}`
	if created != want {
		t.Errorf("created\n got  %s\n want %s", created, want)
	}

	if got := refusal(t, client, "create_link", map[string]any{"short": "docshome", "destination": "https://example.net/other"}); got != "Short link already exists" {
		t.Errorf("a conflict is told as %q", got)
	}
	if got := refusal(t, client, "create_link", map[string]any{"short": "bad", "destination": "javascript:alert(1)"}); got != "Invalid short link or destination" {
		t.Errorf("a refused destination is told as %q", got)
	}
	if got := refusal(t, client, "create_link", map[string]any{"short": "a b", "destination": "https://example.net/"}); got != "Invalid short link or destination" {
		t.Errorf("a refused name is told as %q", got)
	}
	got, err := call(t, client, "get_link", map[string]any{"short": "docshome"})
	if err != nil || got["public_url"] != "http://go.test/Docs-Home" {
		t.Errorf("got %v, %v", got, err)
	}

	if _, err := call(t, client, "update_link", map[string]any{"short": "DocsHome", "destination": "https://example.net/new"}); err != nil {
		t.Fatal(err)
	}
	if got := refusal(t, client, "update_link", map[string]any{"short": "nope", "destination": "https://example.net/new"}); got != "Link not found" {
		t.Errorf("an update of nothing is told as %q", got)
	}
	found := result(t, client, "tools/call", map[string]any{"name": "search_links", "arguments": map[string]any{"query": "NEW", "limit": 1}})
	if !strings.HasSuffix(found, `"structuredContent":{"links":[{"clicks":0,"created":"2026-10-16T12:00:00Z","lastEdit":"2026-10-16T12:00:00Z","long":"https://example.net/new","public_url":"http://go.test/Docs-Home","short":"Docs-Home"}],"next_offset":null,"total":1}}`) {
		t.Errorf("found %s", found)
	}
	for _, limit := range []any{0, -1, 101, 1e30} {
		if got := refusal(t, client, "search_links", map[string]any{"limit": limit}); got != "limit must be 1 to 100 and offset must be nonnegative" {
			t.Errorf("limit %v is told as %q", limit, got)
		}
	}
	for _, limit := range []any{1, 100, 1.0, 1e2, nil} {
		if _, err := call(t, client, "search_links", map[string]any{"limit": limit}); err != nil {
			t.Errorf("limit %v: %v", limit, err)
		}
	}
	if got := refusal(t, client, "search_links", map[string]any{"offset": -1}); got != "limit must be 1 to 100 and offset must be nonnegative" {
		t.Errorf("a negative offset is told as %q", got)
	}
	if got := refusal(t, client, "search_links", map[string]any{"sort": "bad"}); got != "sort must be name or clicks" {
		t.Errorf("an unknown sort is told as %q", got)
	}
	if got := refusal(t, client, "get_link", map[string]any{"short": "missing"}); got != "Link not found" {
		t.Errorf("a missing link is told as %q", got)
	}

	if _, err := call(t, client, "create_link", map[string]any{"short": "alias", "destination": "/Docs-Home"}); err != nil {
		t.Fatal(err)
	}
	resolved := result(t, client, "tools/call", map[string]any{"name": "resolve_link", "arguments": map[string]any{"short": "alias.", "path": "a b", "query": "x=1&y=2"}})
	if want := `{"content":[{"type":"text","text":"{\"url\":\"/Docs-Home/a%20b?x=1\\u0026y=2\"}"}],"structuredContent":{"url":"/Docs-Home/a%20b?x=1&y=2"}}`; resolved != want {
		t.Errorf("resolved\n got  %s\n want %s", resolved, want)
	}
	if got := refusal(t, client, "resolve_link", map[string]any{"short": "alias", "query": "%zz"}); got != "Invalid query string" {
		t.Errorf("a bad query is told as %q", got)
	}
	if got := refusal(t, client, "resolve_link", map[string]any{"short": "nope"}); got != "Link not found" {
		t.Errorf("a missing link is told as %q", got)
	}
	if got := get(t, client, "alias").Clicks; got != 0 {
		t.Errorf("resolving counted a click")
	}
}

func TestArgumentsAreCheckedAgainstTheirSchemas(t *testing.T) {
	client := tests.New(t)

	for _, c := range []struct {
		name      string
		arguments any
		want      string
	}{
		{"search_links", map[string]any{"nope": 1}, `unexpected additional properties ["nope"]`},
		{"search_links", map[string]any{"offset": "x"}, `validating /properties/offset: type: x has type "string", want "integer"`},
		{"search_links", map[string]any{"limit": 1.5}, `validating /properties/limit: type: 1.5 has type "number", want one of "null, integer"`},
		{"create_link", map[string]any{}, `required: missing properties: ["short" "destination"]`},
		{"get_link", map[string]any{"short": 5}, `validating /properties/short: type: 5 has type "integer", want "string"`},
	} {
		if got := refusal(t, client, c.name, c.arguments); got != `validating "arguments": validating root: `+c.want {
			t.Errorf("%s %v is told as %q", c.name, c.arguments, got)
		}
	}
	if got := refusal(t, client, "get_link", []int{1, 2}); got != `validating "arguments": unmarshaling arguments: json: cannot unmarshal "[1,2]" into Go value of type map[string]interface {}` {
		t.Errorf("arguments that are a list are told as %q", got)
	}
	if _, err := call(t, client, "search_links", nil); err != nil {
		t.Errorf("no arguments at all: %v", err)
	}

	for name, want := range map[string]string{"unknown_tool": `unknown tool "unknown_tool"`, "": `unknown tool ""`} {
		res := mcpPost(client, "localhost", rpc("tools/call", map[string]any{"name": name, "arguments": map[string]any{}})).AssertOK()
		if body := `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":` + string(mustJSON(want)) + `}}`; res.Body != body {
			t.Errorf("tool %q: %s", name, res.Body)
		}
	}
}

func TestReadOnlyModeHasNoWriteTools(t *testing.T) {
	client := tests.ReadOnly(t)

	var listed struct{ Tools []struct{ Name string } }
	if err := json.Unmarshal([]byte(result(t, client, "tools/list", nil)), &listed); err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(listed.Tools))
	for i, tool := range listed.Tools {
		names[i] = tool.Name
	}
	if want := []string{"get_link", "resolve_link", "search_links"}; !reflect.DeepEqual(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}

	for _, name := range []string{"create_link", "update_link"} {
		mcpPost(client, "localhost", rpc("tools/call", map[string]any{"name": name, "arguments": map[string]any{"short": "x", "destination": "https://example.net"}})).
			AssertOK().
			AssertJSONPath("error.code", -32602)
	}
	client.AssertDatabaseEmpty("links")
}

func TestSearchPagesAndFailuresSayNothingOfTheDatabase(t *testing.T) {
	client := tests.New(t)
	for i := range 23 {
		link(t, client, fmt.Sprintf("link%02d", i), "https://example.net")
	}
	send(client.WithoutRedirects(), "GET", "/link07", "")
	send(client.WithoutRedirects(), "GET", "/link05", "")
	send(client.WithoutRedirects(), "GET", "/link05", "")
	names := func(page map[string]any) []string {
		var short []string
		for _, found := range page["links"].([]any) {
			short = append(short, found.(map[string]any)["short"].(string))
		}

		return short
	}

	first, err := call(t, client, "search_links", map[string]any{})
	if err != nil || first["total"] != 23.0 || len(names(first)) != 20 || first["next_offset"] != 20.0 || names(first)[0] != "link00" {
		t.Errorf("the first page = %v, %v", first, err)
	}
	last, _ := call(t, client, "search_links", map[string]any{"offset": 20, "sort": "clicks"})
	if got := names(last); len(got) != 3 || last["next_offset"] != nil || got[2] != "link22" {
		t.Errorf("the last page = %v", last)
	}
	byClicks, _ := call(t, client, "search_links", map[string]any{"sort": "clicks", "limit": 3})
	if got := names(byClicks); !reflect.DeepEqual(got, []string{"link05", "link07", "link00"}) || byClicks["next_offset"] != 3.0 {
		t.Errorf("by clicks = %v", byClicks)
	}
	matching, _ := call(t, client, "search_links", map[string]any{"query": "LINK1", "limit": 100})
	if matching["total"] != 10.0 {
		t.Errorf("matching = %v", matching)
	}
	empty, _ := call(t, client, "search_links", map[string]any{"offset": 1_000_000})
	if len(empty["links"].([]any)) != 0 || empty["total"] != 23.0 || empty["next_offset"] != nil {
		t.Errorf("past the end = %v", empty)
	}

	if _, err := db.Exec(client.Context(), "DROP TABLE link_clicks"); err != nil {
		t.Fatal(err)
	}
	for name, arguments := range map[string]any{
		"get_link":     map[string]any{"short": "link00"},
		"search_links": map[string]any{},
		"resolve_link": map[string]any{"short": "link00"},
	} {
		if got := refusal(t, client, name, arguments); got != "Links unavailable; try again" {
			t.Errorf("%s with a broken database is told as %q", name, got)
		}
	}
}

func TestTheEndpointSpeaksStreamableHTTP(t *testing.T) {
	client := tests.New(t)
	ping := rpc("ping", nil)
	text := func(res *webtest.Response, status int, body string) {
		t.Helper()
		res.AssertStatus(status).AssertHeader("Content-Type", "text/plain; charset=utf-8").AssertHeader("Cache-Control", "no-store")
		if res.Body != body {
			t.Errorf("body = %q, want %q", res.Body, body)
		}
	}

	for _, notification := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"nope"}`,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`,
		`[{"jsonrpc":"2.0","method":"notifications/initialized"}]`,
		`[]`, `{}`, `5`, `null`,
	} {
		accepted := mcpPost(client, "localhost", notification).AssertStatus(http.StatusAccepted).AssertHeader("Cache-Control", "no-store")
		if accepted.Body != "" {
			t.Errorf("%s is answered %q", notification, accepted.Body)
		}
	}

	batch := mcpPost(client, "localhost", `[`+ping+`,{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":"b","method":"ping"}]`).AssertOK()
	if want := `[{"jsonrpc":"2.0","id":1,"result":{}},{"jsonrpc":"2.0","id":"b","result":{}}]`; batch.Body != want {
		t.Errorf("a batch is answered %s", batch.Body)
	}

	text(mcpPost(client, "localhost", rpc("nope", nil)), 400, "JSON RPC not handled: \"nope\" unsupported\n")
	text(mcpPost(client, "localhost", `{"jsonrpc":"2.0","id":1}`), 400, "JSON RPC not handled: \"\" unsupported\n")
	text(mcpPost(client, "localhost", `[`+ping+`,`+rpc("nope", nil)+`]`), 400, "JSON RPC not handled: \"nope\" unsupported\n")
	text(mcpPost(client, "localhost", `{bad`), 400, "malformed payload: unmarshaling jsonrpc message: invalid character 'b' looking for beginning of object key string\n")
	text(mcpPost(client, "localhost", ``), 400, "malformed payload: unmarshaling jsonrpc message: unexpected end of JSON input\n")

	text(send(client, "POST", "http://localhost/_/mcp", ping, "Content-Type", "application/json"), 400, "Accept must contain both 'application/json' and 'text/event-stream'\n")
	text(send(client, "POST", "http://localhost/_/mcp", ping, "Content-Type", "application/json", "Accept", "application/json"), 400, "Accept must contain both 'application/json' and 'text/event-stream'\n")
	text(send(client, "POST", "http://localhost/_/mcp", ping, "Content-Type", "text/plain", "Accept", "application/json, text/event-stream"), 415, "Content-Type must be 'application/json'\n")
}

func TestOnlyPostsAreAnsweredAndBodiesAreLimited(t *testing.T) {
	client := tests.New(t)

	for _, method := range []string{"GET", "HEAD", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		res := send(client, method, "http://localhost/_/mcp", "").
			AssertStatus(http.StatusMethodNotAllowed).
			AssertHeader("Allow", "POST").
			AssertHeader("Cache-Control", "no-store")
		if method != "HEAD" && res.Body != "Use Streamable HTTP POST for MCP\n" {
			t.Errorf("%s is answered %q", method, res.Body)
		}
	}

	tooLarge := mcpPost(client, "localhost", strings.Repeat(" ", 1<<20+1)).
		AssertStatus(http.StatusRequestEntityTooLarge).
		AssertHeader("Cache-Control", "no-store")
	if want := "request body exceeds 1048576 bytes\n"; tooLarge.Body != want {
		t.Errorf("body = %q, want %q", tooLarge.Body, want)
	}
	mcpPost(client, "localhost", rpc("ping", nil)+strings.Repeat(" ", 1<<20-100)).AssertOK()
}

func TestOnlyAllowedHostsAndTheirOwnOriginsAreAnswered(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"GOLINKS_MCP_ALLOWED_HOSTS": "example.net"}))
	ping := rpc("ping", nil)

	for _, c := range []struct {
		host, origin string
		status       int
	}{
		{"localhost:8080", "", 200},
		{"127.0.0.1", "", 200},
		{"[::1]:8080", "", 200},
		{"example.net", "", 200},
		{"EXAMPLE.net", "", 200},
		{"evil.net", "", 403},
		{"go.test", "", 403},
		{"example.net.evil", "", 403},
		{"example.net:99999", "", 403},
		{"example.net", "https://evil.net", 403},
		{"example.net", "null", 403},
		{"example.net", "https://example.net/", 403},
		{"example.net", "https://example.net?", 403},
		{"example.net", "https://example.net#", 403},
		{"example.net", "https://user@example.net", 403},
		{"example.net:8080", "https://example.net", 403},
		{"example.net", "https://example.net", 200},
		{"example.net", "http://EXAMPLE.net", 200},
		{"localhost:8080", "http://localhost:8080", 200},
	} {
		var headers []string
		if c.origin != "" {
			headers = []string{"Origin", c.origin}
		}
		res := mcpPost(client, c.host, ping, headers...).AssertStatus(c.status)
		if c.status == 200 {
			res.AssertHeader("Cache-Control", "no-cache, no-transform")
		} else {
			res.AssertHeader("Cache-Control", "no-store").AssertHeader("Content-Type", "text/plain; charset=utf-8")
		}
	}

	refused := mcpPost(client, "evil.net", ping)
	if refused.Body != "MCP host is not allowed\n" {
		t.Errorf("another host is told %q", refused.Body)
	}
	refused = mcpPost(client, "example.net", ping, "Origin", "https://evil.net")
	if refused.Body != "MCP origin is not allowed\n" {
		t.Errorf("another origin is told %q", refused.Body)
	}
	mcpPost(client, "example.net", ping, "Origin", "https://example.net", "Origin", "https://example.net").AssertForbidden()
	// The host is checked before the method, so another site learns nothing more.
	send(client, "GET", "http://evil.net/_/mcp", "").AssertForbidden()
}
