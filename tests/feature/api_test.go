package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"app/internal/backups"
	"app/internal/links"
	"app/tests"
)

const snapshot = `{"short":"wiki","long":"https://host/","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":7}`

func TestLinksAreManagedThroughTheAPI(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC))

	api(client, "GET", "/_/api/links", "").AssertOK().AssertExactJSON(map[string]any{"links": []any{}})
	created := api(client, "POST", "/_/api/links", `{"short":"Meeting-Notes","long":"https://host/"}`).
		AssertStatus(http.StatusCreated).
		AssertHeader("Content-Type", "application/json")
	if want := `{"short":"Meeting-Notes","long":"https://host/","created":"2026-10-16T12:00:00Z","lastEdit":"2026-10-16T12:00:00Z","clicks":0}`; created.Body != want {
		t.Errorf("created = %s\nwant      %s", created.Body, want)
	}
	api(client, "POST", "/_/api/links", `{"short":"meetingnotes","long":"https://other/"}`).
		AssertStatus(http.StatusConflict).
		AssertExactJSON(map[string]any{"title": "Conflict", "status": 409, "detail": "A link with that name already exists (case and hyphens are ignored)"})
	api(client, "POST", "/_/api/links", `{"short":"a/b","long":"https://host/"}`).AssertStatus(http.StatusUnprocessableEntity)

	client.Travel(time.Minute)
	updated := api(client, "PUT", "/_/api/links/meetingnotes", `{"long":"https://new/"}`).AssertOK()
	if want := `{"short":"Meeting-Notes","long":"https://new/","created":"2026-10-16T12:00:00Z","lastEdit":"2026-10-16T12:01:00Z","clicks":0}`; updated.Body != want {
		t.Errorf("updated = %s\nwant      %s", updated.Body, want)
	}
	api(client, "GET", "/_/api/links/MEETING-NOTES", "").AssertOK().AssertJSONPath("long", "https://new/")
	listed := api(client, "GET", "/_/api/links", "").AssertOK().AssertJSONCount("links", 1)
	if strings.Contains(listed.Body, "$schema") {
		t.Errorf("the list names a schema: %s", listed.Body)
	}

	deleted := api(client, "DELETE", "/_/api/links/meetingnotes", "").AssertStatus(http.StatusNoContent)
	if deleted.Body != "" {
		t.Errorf("a deletion answers %q, want nothing", deleted.Body)
	}
	api(client, "GET", "/_/api/links/meetingnotes", "").
		AssertStatus(http.StatusNotFound).
		AssertHeader("Content-Type", "application/problem+json").
		AssertExactJSON(map[string]any{"title": "Not Found", "status": 404, "detail": "Link not found"})
	api(client, "DELETE", "/_/api/links/meetingnotes", "").AssertStatus(http.StatusNotFound)
	api(client, "GET", "/_/api/links", "").AssertExactJSON(map[string]any{"links": []any{}})
}

func TestAPIAnswersLeaveTextAsItIs(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC))

	created := api(client, "POST", "/_/api/links", `{"short":"amp","long":"https://example.org/<>&é\u2028"}`).AssertStatus(http.StatusCreated)
	if want := `{"short":"amp","long":"https://example.org/<>&é` + "\u2028" + `","created":"2026-10-16T12:00:00Z","lastEdit":"2026-10-16T12:00:00Z","clicks":0}`; created.Body != want {
		t.Errorf("created = %s\nwant      %s", created.Body, want)
	}

	// Destinations are stored as sent, untrimmed, as before.
	api(client, "POST", "/_/api/links", `{"short":"spaced","long":"https://host/ "}`).AssertStatus(http.StatusCreated)
	if got := get(t, client, "spaced").Long; got != "https://host/ " {
		t.Errorf("stored %q", got)
	}
}

func TestAPIErrorsAreProblems(t *testing.T) {
	client := tests.New(t)
	cases := []struct {
		name, method, path, body string
		status                   int
		want                     string
	}{
		{"a field missing", "POST", "/_/api/links", `{"short":"x"}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"expected required property long to be present","location":"body","value":{"short":"x"}}]}`},
		{"fields that are not known, in the order sent", "POST", "/_/api/links", `{"z":1,"short":"x","long":"https://host/","a":{"q":1}}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"unexpected property","location":"body.z","value":{"z":1,"short":"x","long":"https://host/","a":{"q":1}}},{"message":"unexpected property","location":"body.a","value":{"z":1,"short":"x","long":"https://host/","a":{"q":1}}}]}`},
		{"fields that are not text", "POST", "/_/api/links", `{"short":1,"long":null}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"expected string","location":"body.short","value":1},{"message":"expected string","location":"body.long","value":null}]}`},
		{"a list", "POST", "/_/api/links", `[1, 2]`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"expected object","location":"body","value":[1,2]}]}`},
		{"text", "PUT", "/_/api/links/x", `"str"`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"expected object","location":"body","value":"str"}]}`},
		{"what is not JSON", "POST", "/_/api/links", `{bad`, 400,
			`{"title":"Bad Request","status":400,"detail":"validation failed","errors":[{"message":"invalid character 'b' looking for beginning of object key string","location":"body","value":""}]}`},
		{"more than one value", "POST", "/_/api/links", `{"short":"x","long":"y"} x`, 400,
			`{"title":"Bad Request","status":400,"detail":"validation failed","errors":[{"message":"invalid character 'x' after top-level value","location":"body","value":""}]}`},
		{"only spaces", "POST", "/_/api/links", `   `, 400,
			`{"title":"Bad Request","status":400,"detail":"validation failed","errors":[{"message":"unexpected end of JSON input","location":"body","value":""}]}`},
		{"nothing", "POST", "/_/api/links", ``, 400, `{"title":"Bad Request","status":400,"detail":"request body is required"}`},
		{"nothing to resolve", "POST", "/_/api/resolve", ``, 400, `{"title":"Bad Request","status":400,"detail":"request body is required"}`},
		{"a name that is refused", "POST", "/_/api/links", `{"short":"a b","long":"https://host/"}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"Use letters, numbers, underscores, hyphens or periods; start with a letter, number or underscore"}`},
		{"a destination that is refused", "POST", "/_/api/links", `{"short":"ok","long":"javascript:alert(1)"}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"Destination must use HTTP, HTTPS or a relative URL"}`},
		{"a template that does not parse", "POST", "/_/api/links", `{"short":"ok","long":"https://host/{{"}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"Invalid Go template: template: destination:1: unclosed action"}`},
		{"no destination", "PUT", "/_/api/links/x", `{"long":"  "}`, 422,
			`{"title":"Unprocessable Entity","status":422,"detail":"Enter a destination"}`},
		{"a link that is not there", "PUT", "/_/api/links/missing", `{"long":"https://new/"}`, 404,
			`{"title":"Not Found","status":404,"detail":"Link not found"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := api(client, c.method, c.path, c.body).
				AssertStatus(c.status).
				AssertHeader("Content-Type", "application/problem+json")
			if res.Body != c.want {
				t.Errorf("body = %s\nwant   %s", res.Body, c.want)
			}
		})
	}
	if all, _ := links.List(client.Context()); len(all) != 0 {
		t.Errorf("a refused request made %d links", len(all))
	}
}

func TestANameSentTwiceKeepsItsLastValue(t *testing.T) {
	client := tests.New(t)

	api(client, "POST", "/_/api/links", `{"short":"first","short":"second","long":"https://host/"}`).
		AssertStatus(http.StatusCreated).
		AssertJSONPath("short", "second")
}

func TestTheAPILivesUnderUnderscore(t *testing.T) {
	client := tests.New(t)

	for _, target := range []string{"/_", "/_/nope", "/_/api", "/_/api/nope", "/_/api%2fnope", "/_/apiary", "/.api/links"} {
		res := client.Get(target).AssertNotFound().AssertHeader("Content-Type", "text/plain; charset=utf-8")
		if res.Body != "404 page not found\n" {
			t.Errorf("GET %s answers %q", target, res.Body)
		}
	}
	for _, name := range []string{"_", "_-", "_--"} {
		api(client, "POST", "/_/api/links", `{"short":"`+name+`","long":"https://host/"}`).
			AssertStatus(http.StatusUnprocessableEntity).
			AssertJSONPath("detail", "The name _ is reserved for internal routes")
	}
	api(client, "POST", "/_/api/links", `{"short":"api","long":"https://host/"}`).AssertStatus(http.StatusCreated)
}

func TestInternalRoutesAnswerOnlyTheirOwnMethods(t *testing.T) {
	client := tests.New(t)
	cases := []struct {
		method, path string
		status       int
		allow, body  string
	}{
		{"PATCH", "/_/api/links", 405, "GET,HEAD,POST", "Method Not Allowed\n"},
		{"PATCH", "/_/api/links/a", 405, "GET,HEAD,PUT,DELETE", "Method Not Allowed\n"},
		{"DELETE", "/_/api/settings", 405, "GET,HEAD", "Method Not Allowed\n"},
		{"GET", "/_/api/resolve", 405, "POST", "Method Not Allowed\n"},
		{"GET", "/_/api/import", 405, "POST", "Method Not Allowed\n"},
		{"POST", "/_/readyz", 405, "GET,HEAD", "Method Not Allowed\n"},
		{"POST", "/_/export", 405, "GET,HEAD", "Method Not Allowed\n"},
		{"POST", "/_/detail/x", 405, "GET,HEAD", "Method Not Allowed\n"},
		{"POST", "/_/api/nope", 404, "GET,HEAD", "404 page not found\n"},
		{"POST", "/_/nope", 404, "GET,HEAD", "404 page not found\n"},
		{"DELETE", "/_", 404, "GET,HEAD", "404 page not found\n"},
	}
	for _, c := range cases {
		res := send(client, c.method, c.path, "").AssertStatus(c.status).AssertHeader("Allow", c.allow)
		if res.Body != c.body {
			t.Errorf("%s %s answers %q, want %q", c.method, c.path, res.Body, c.body)
		}
	}
}

func TestLinkAnswersHaveNoIdentity(t *testing.T) {
	client := tests.New(t)
	if _, err := backups.Import(client.Context(), snapshot, nil); err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{"/_/api/links", "/_/api/links/wiki", "/_/detail/wiki"} {
		res := client.Get(target).AssertOK()
		if strings.Contains(strings.ToLower(res.Body), `"owner"`) {
			t.Errorf("identity in %s", target)
		}
	}
	client.Get("/_/api/links/wiki").AssertExactJSON(map[string]any{
		"short":    "wiki",
		"long":     "https://host/",
		"created":  "2026-10-13T00:00:00Z",
		"lastEdit": "2026-10-13T00:00:00Z",
		"clicks":   7,
	})
}

func TestBackupsImportThroughTheAPI(t *testing.T) {
	client := tests.New(t)
	body := func(fields map[string]any) string { return string(mustJSON(fields)) }
	backup := body(map[string]any{"links": snapshot})

	first := api(client, "POST", "/_/api/import", backup).AssertOK()
	if want := `{"imported":1,"skipped":0,"skippedStats":0}`; first.Body != want {
		t.Errorf("first import = %s, want %s", first.Body, want)
	}
	api(client, "POST", "/_/api/import", backup).AssertOK().AssertExactJSON(map[string]any{"imported": 0, "skipped": 1, "skippedStats": 0})
	if got := get(t, client, "wiki").Clicks; got != 7 {
		t.Errorf("clicks = %d, want 7", got)
	}

	broken := body(map[string]any{"links": strings.Replace(snapshot, "wiki", "docs", 1) + "\n{broken"})
	api(client, "POST", "/_/api/import", broken).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertExactJSON(map[string]any{"title": "Unprocessable Entity", "status": 422, "detail": "Invalid backup: links record 2: invalid JSON at line 2 column 2"})
	if all, _ := links.List(client.Context()); len(all) != 1 {
		t.Errorf("an invalid import wrote partial data: %d links", len(all))
	}

	history := body(map[string]any{"links": strings.Replace(snapshot, "wiki", "history", 1), "stats": "history,1760313600,11\n"})
	api(client, "POST", "/_/api/import", history).AssertOK()
	if got := get(t, client, "history").Clicks; got != 11 {
		t.Errorf("clicks = %d, want the history's 11", got)
	}
	withoutHistory := body(map[string]any{"links": strings.Replace(snapshot, "wiki", "plain", 1), "stats": nil})
	api(client, "POST", "/_/api/import", withoutHistory).AssertOK()
	if got := get(t, client, "plain").Clicks; got != 7 {
		t.Errorf("clicks = %d, want 7: a null history is no history", got)
	}

	large := body(map[string]any{"links": `{"short":"large","long":"https://host/?q=` + strings.Repeat("&", 40000) + `"}`})
	api(client, "POST", "/_/api/import", large).AssertOK()

	send(client, "POST", "/_/api/import", backup, "Content-Type", "application/json").AssertForbidden()
	send(client, "POST", "/_/api/import", backup, "Content-Type", "application/json", "X-Golink", "1", "Origin", "https://other.test").AssertForbidden()
	tooLarge := api(client, "POST", "/_/api/import", strings.Repeat(" ", backups.MaxBody+1)).AssertStatus(http.StatusRequestEntityTooLarge)
	if want := "Request exceeds 16 MiB; use the command-line import for larger backups\n"; tooLarge.Body != want {
		t.Errorf("body = %q, want %q", tooLarge.Body, want)
	}
	api(client, "POST", "/_/api/import", `{"links":""}`).AssertOK()
	api(client, "POST", "/_/api/import", `{}`).AssertStatus(http.StatusUnprocessableEntity)
}

func TestReadOnlyAPIsRefuseWrites(t *testing.T) {
	client := tests.ReadOnly(t)

	for _, c := range []struct{ method, path, body string }{
		{"POST", "/_/api/import", `{"links":""}`},
		{"POST", "/_/api/links", `{"short":"a","long":"https://host/"}`},
		{"PUT", "/_/api/links/a", `{"long":"https://host/"}`},
		{"DELETE", "/_/api/links/a", ""},
	} {
		res := api(client, c.method, c.path, c.body).AssertStatus(http.StatusMethodNotAllowed)
		if res.Body != "Golinks is read-only\n" {
			t.Errorf("%s %s answers %q", c.method, c.path, res.Body)
		}
	}
	// Read-only comes first: a caller without the header is told the same.
	send(client, "POST", "/_/api/links", `{}`).AssertStatus(http.StatusMethodNotAllowed)

	api(client, "GET", "/_/api/settings", "").AssertExactJSON(map[string]any{"publicUrl": "http://go.test", "readOnly": true})
	api(client, "GET", "/_/api/links", "").AssertOK()
	api(client, "POST", "/_/api/resolve", `{"long":"https://host/","path":"a","query":""}`).
		AssertOK().
		AssertExactJSON(map[string]any{"url": "https://host/a"})
}

func TestChangesNeedTheHeaderTheOriginAndJSON(t *testing.T) {
	client := tests.New(t)
	body := `{"short":"a","long":"https://host/"}`

	refusals := []struct {
		name    string
		headers []string
		status  int
		want    string
	}{
		{"no header", []string{"Content-Type", "application/json"}, 403, "X-Golink header is required\n"},
		{"another value", []string{"Content-Type", "application/json", "X-Golink", "true"}, 403, "X-Golink header is required\n"},
		{"another site", []string{"Content-Type", "application/json", "X-Golink", "1", "Origin", "https://evil.test"}, 403, "Origin does not match the request host\n"},
		{"an origin with a path", []string{"Content-Type", "application/json", "X-Golink", "1", "Origin", "http://go.test/x"}, 403, "Origin does not match the request host\n"},
		{"an empty origin", []string{"Content-Type", "application/json", "X-Golink", "1", "Origin", ""}, 403, "Origin does not match the request host\n"},
		{"text", []string{"Content-Type", "text/plain", "X-Golink", "1"}, 415, "Use application/json\n"},
		{"no content type", []string{"X-Golink", "1"}, 415, "Use application/json\n"},
	}
	for _, c := range refusals {
		res := send(client, "POST", "/_/api/links", body, c.headers...).
			AssertStatus(c.status).
			AssertHeader("Content-Type", "text/plain; charset=utf-8").
			AssertHeader("X-Content-Type-Options", "nosniff")
		if res.Body != c.want {
			t.Errorf("%s: %q, want %q", c.name, res.Body, c.want)
		}
	}
	client.AssertDatabaseEmpty("links")

	send(client, "POST", "http://go.test/_/api/links", body, "Content-Type", "application/json", "X-Golink", "1", "Origin", "http://go.test").AssertStatus(http.StatusCreated)
	send(client, "POST", "http://go.test:8080/_/api/links", `{"short":"b","long":"https://host/"}`, "Content-Type", "Application/JSON; charset=utf-8", "X-Golink", "1", "Origin", "http://go.test:8080/").AssertStatus(http.StatusCreated)

	large := `{"short":"c","long":"https://host/` + strings.Repeat("a", 65536) + `"}`
	tooLarge := api(client, "POST", "/_/api/links", large).AssertStatus(http.StatusRequestEntityTooLarge)
	if tooLarge.Body != "Request exceeds 64 KiB\n" {
		t.Errorf("body = %q", tooLarge.Body)
	}

	api(client, "POST", "/_/api/resolve", `{"long":"https://host/?q={{QueryEscape .Path}}","path":"a b","query":"x=1"}`).
		AssertOK().
		AssertExactJSON(map[string]any{"url": "https://host/?q=a+b&x=1"})
	api(client, "POST", "/_/api/resolve", `{"long":"https://host/","path":"","query":"%zz"}`).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("detail", "Query string is invalid")
	api(client, "POST", "/_/api/resolve", `{"long":"https://host/{{.Nope}}","path":"","query":""}`).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("detail", `Could not expand destination: template: destination:1:15: executing "destination" at <.Nope>: can't evaluate field Nope in type links.Environment`)

	for _, target := range []string{"/", "/_/healthz", "/_/readyz", "/_/api/settings"} {
		client.Get(target).AssertOK()
	}
}
