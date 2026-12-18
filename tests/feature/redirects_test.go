package feature_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/tests"
)

// redirect asserts a 302 to exactly location, which is never cached and never followed.
func redirect(t *testing.T, client *laraveltest.Client, method, path, location string) {
	t.Helper()
	res := send(client.WithoutRedirects(), method, path, "").
		AssertStatus(http.StatusFound).
		AssertHeader("Cache-Control", "no-store")
	if got := res.Header.Get("Location"); got != location {
		t.Errorf("%s %s goes to %q, want %q", method, path, got, location)
	}
	if res.Body != "" {
		t.Errorf("%s %s has a body: %q", method, path, res.Body)
	}
}

func TestShortLinksRedirectWithTheirPaths(t *testing.T) {
	client := tests.New(t)
	link(t, client, "meeting-notes", "https://host/base%2f/{{.Path}}?a=1")
	link(t, client, "alias", "/meetingnotes")
	link(t, client, "a.b", "https://dots/")
	for _, name := range []string{"apiary", "api-client", "assets", "healthz", "build"} {
		link(t, client, name, "https://host/")
	}

	for path, want := range map[string]string{
		"/MeetingNotes/a//b?x=2":     "https://host/base%2f/a//b?a=1&x=2",
		"/meetingnotes/a/../b":       "https://host/base%2f/a/../b?a=1",
		"/meetingnotes/a%2Fb":        "https://host/base%2f/a/b?a=1",
		"/meetingnotes/a/":           "https://host/base%2f/a/?a=1",
		"/meetingnotes//":            "https://host/base%2f//?a=1",
		"/meetingnotes/%E2%82%AC":    "https://host/base//%E2%82%AC?a=1",
		"/meetingnotes.":             "https://host/base%2f/?a=1",
		"/meetingnotes).":            "https://host/base%2f/?a=1",
		"/meetingnotes?a=2&b=%20":    "https://host/base%2f/?a=1&a=2&b=+",
		"/%6deetingnotes":            "https://host/base%2f/?a=1",
		"/alias":                     "/meetingnotes",
		"/alias/":                    "/meetingnotes",
		"/alias/x/":                  "/meetingnotes/x/",
		"/a.b":                       "https://dots/",
		"/a.b.":                      "https://dots/",
		"/A-.B/x":                    "https://dots/x",
		"/apiary":                    "https://host/",
		"/api-client":                "https://host/",
		"/assets":                    "https://host/",
		"/healthz":                   "https://host/",
		"/build":                     "https://host/",
		"/build/x.js":                "https://host/x.js",
		"/meetingnotes/x?q=a;b":      "https://host/base%2f/x?a=1",
		"/meetingnotes/x?b=%zz&c=ok": "https://host/base%2f/x?a=1&c=ok",
	} {
		redirect(t, client, "GET", path, want)
	}

	before := get(t, client, "meetingnotes").Clicks
	redirect(t, client, "HEAD", "/meetingnotes", "https://host/base%2f/?a=1")
	if got := get(t, client, "meetingnotes").Clicks; got != before {
		t.Errorf("a HEAD was counted: %d clicks, want %d", got, before)
	}
	redirect(t, client, "GET", "/meetingnotes", "https://host/base%2f/?a=1")
	if got := get(t, client, "meetingnotes").Clicks; got != before+1 {
		t.Errorf("a GET was not counted: %d clicks, want %d", got, before+1)
	}

	plus := client.WithoutRedirects().Get("/meetingnotes+").AssertStatus(http.StatusFound).AssertHeaderMissing("Cache-Control")
	if got := plus.Header.Get("Location"); got != "/_/detail/meetingnotes" {
		t.Errorf("a plus goes to %q", got)
	}
	detail := client.Get("/_/detail/meetingnotes").AssertOK().AssertHeader("Content-Type", "application/json")
	var fields map[string]any
	if err := json.Unmarshal([]byte(detail.Body), &fields); err != nil || fields["Short"] != "meeting-notes" {
		t.Errorf("details = %s (%v)", detail.Body, err)
	}

	for _, target := range []string{"/_/api/nope", "/_/assets/missing.js", "/_/assets/.keep", "/_/api%2fnope", "/_", "/_/nope", "/missing", "/missing/x", "/a."} {
		res := client.Get(target).AssertNotFound().AssertHeader("X-Content-Type-Options", "nosniff")
		if res.Body != "404 page not found\n" {
			t.Errorf("GET %s answers %q", target, res.Body)
		}
	}
	// A browser is shown the page, so the name can be created.
	client.WithHeader("Accept", "text/html,application/xhtml+xml").Get("/missing").
		AssertNotFound().
		AssertInertia("Links/Index").
		AssertPropCount("links", 8).
		AssertProp("readOnly", false)
}

func TestAVisitIsCountedInItsMinute(t *testing.T) {
	client := tests.New(t)
	link(t, client, "wiki", "https://host/")

	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 59, 0, time.UTC))
	redirect(t, client, "GET", "/wiki", "https://host/")
	client.Travel(time.Second)
	redirect(t, client, "GET", "/wiki/x", "https://host/x")
	redirect(t, client, "GET", "/WIKI.", "https://host/")

	history := client.Get("/_/export-stats").AssertOK()
	if want := "wiki,1792152000,1\nwiki,1792152060,2\n"; history.Body != want {
		t.Errorf("history = %q, want %q", history.Body, want)
	}
}

func TestRedirectsKeepNonASCIIAndBadTemplatesFailWithoutRedirecting(t *testing.T) {
	client := tests.New(t)

	// The destination's bytes are sent as they are, UTF-8 included.
	link(t, client, "q", "https://host/?q=é")
	redirect(t, client, "GET", "/q", "https://host/?q=é")

	link(t, client, "bad", "{{.Path}}:alert(1)")
	refused := client.WithoutRedirects().Get("/bad/javascript").
		AssertStatus(http.StatusUnprocessableEntity).
		AssertHeaderMissing("Location").
		AssertHeader("Content-Type", "text/plain; charset=utf-8")
	if want := "Destination must use HTTP, HTTPS or a relative URL\n"; refused.Body != want {
		t.Errorf("body = %q, want %q", refused.Body, want)
	}
	if got := get(t, client, "bad").Clicks; got != 0 {
		t.Errorf("a visit that went nowhere was counted")
	}
}

func TestOrdinaryNamesAreNeverReserved(t *testing.T) {
	client := tests.New(t)
	link(t, client, "api", "https://host/")

	for path, want := range map[string]string{
		"/api":       "https://host/",
		"/API":       "https://host/",
		"/a-p-i":     "https://host/",
		"/api/docs":  "https://host/docs",
		"/api/links": "https://host/links",
	} {
		redirect(t, client, "GET", path, want)
	}
}

func TestShortLinksAnswerOnlyGETAndHEAD(t *testing.T) {
	client := tests.New(t)
	link(t, client, "a", "https://host/")

	for _, target := range []string{"/a", "/a/b", "/missing", "/", "/build/x"} {
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			res := send(client, method, target, "").
				AssertStatus(http.StatusMethodNotAllowed).
				AssertHeader("Allow", "GET, HEAD")
			if res.Body != "Method not allowed\n" {
				t.Errorf("%s %s answers %q", method, target, res.Body)
			}
		}
	}
	if got := get(t, client, "a").Clicks; got != 0 {
		t.Errorf("a refused request was counted")
	}
}

func TestInternalRoutesLiveUnderUnderscore(t *testing.T) {
	client := tests.New(t)

	for _, name := range []string{"healthz", "readyz", "export", "export-stats", "opensearch"} {
		client.Get("/_/" + name).AssertOK()
		client.Get("/." + name).AssertNotFound()
	}
}

func TestOldRoutesStillLeadToTheDirectory(t *testing.T) {
	client := tests.New(t).WithoutRedirects()
	link(t, client, "wiki", "https://host/")

	for path, want := range map[string]string{
		"/_/all":                    "/",
		"/_/search?q=a%20b&x=1":     "/?q=a+b",
		"/_/search":                 "/?q=",
		"/_/search?q=%3Cx%3E%26%22": "/?q=%3Cx%3E%26%22",
		"/_/help":                   "/?help=1",
	} {
		res := client.Get(path).AssertStatus(http.StatusFound).AssertHeader("Content-Type", "text/html; charset=utf-8")
		if got := res.Header.Get("Location"); got != want {
			t.Errorf("%s goes to %q, want %q", path, got, want)
		}
	}
	all := client.Get("/_/all")
	if want := "<a href=\"/\">Found</a>.\n\n"; all.Body != want {
		t.Errorf("body = %q, want %q", all.Body, want)
	}
	search := client.Get("/_/search?q=%3Cx%3E%26%22")
	if want := "<a href=\"/?q=%3Cx%3E%26%22\">Found</a>.\n\n"; search.Body != want {
		t.Errorf("body = %q, want %q", search.Body, want)
	}

	edit := client.WithHeader("Accept", "text/html").Get("/_/detail/WIKI").AssertStatus(http.StatusFound)
	if got := edit.Header.Get("Location"); got != "/?edit=wiki" {
		t.Errorf("details go to %q in a browser", got)
	}
	client.Get("/_/detail/missing").AssertNotFound()

	description := client.Get("/_/opensearch").
		AssertOK().
		AssertHeader("Content-Type", "application/opensearchdescription+xml")
	want := `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/"><ShortName>Golinks</ShortName><Description>Golinks short links</Description><InputEncoding>UTF-8</InputEncoding><Url type="text/html" template="http://go.test/{searchTerms}"></Url></OpenSearchDescription>`
	if description.Body != want {
		t.Errorf("description = %s\nwant          %s", description.Body, want)
	}
}

func TestDetailsAreWrittenWithCapitalizedNames(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC))
	link(t, client, "Docs", "https://host/?a=1&b=<x>")

	details := client.Get("/_/detail/docs").AssertOK()
	want := `{"Short":"Docs","Long":"https://host/?a=1\u0026b=\u003cx\u003e","Created":"2026-10-16T12:00:00Z","LastEdit":"2026-10-16T12:00:00Z","Clicks":0}` + "\n"
	if details.Body != want {
		t.Errorf("details = %q\nwant      %q", details.Body, want)
	}
}

func TestBackupsDownloadAsFiles(t *testing.T) {
	client := tests.New(t)
	link(t, client, "wiki", "https://host/")

	client.Get("/_/export").
		AssertOK().
		AssertHeader("Content-Type", "application/x-ndjson").
		AssertHeader("Content-Disposition", `attachment; filename="golinks.jsonl"`).
		AssertSee(`"short":"wiki"`)
	client.Get("/_/export-stats").
		AssertOK().
		AssertHeader("Content-Type", "text/csv").
		AssertHeader("Content-Disposition", `attachment; filename="golinks-stats.csv"`)
}

func TestDestinationsNeverLearnTheReferrerButThePageKeepsItsOwn(t *testing.T) {
	client := tests.New(t).WithoutRedirects()
	link(t, client, "wiki", "https://host/")

	client.Get("/wiki").AssertHeader("Referrer-Policy", "no-referrer")
	client.Get("/_/readyz").AssertHeader("Referrer-Policy", "no-referrer")
	client.Get("/_/api/links").AssertHeader("Referrer-Policy", "no-referrer")
	client.Get("/missing").AssertHeader("Referrer-Policy", "no-referrer")
	// A failed save goes back to the open editor, which needs the page's own referrer.
	client.Get("/").AssertHeader("Referrer-Policy", "same-origin")
	client.WithHeader("Accept", "text/html").Get("/missing").AssertHeader("Referrer-Policy", "same-origin")
}
