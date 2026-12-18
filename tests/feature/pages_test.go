package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/internal/backups"
	"app/internal/links"
	"app/tests"
)

func TestTheDirectoryListsLinksWithItsSettings(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC))
	link(t, client, "wiki", "https://host/")
	link(t, client, "Alpha", "https://host/a")

	client.Get("/").
		AssertOK().
		AssertInertia("Links/Index").
		AssertPropCount("links", 2).
		AssertProp("links.0", map[string]any{
			"short":    "Alpha",
			"long":     "https://host/a",
			"created":  "2026-10-16T12:00:00Z",
			"lastEdit": "2026-10-16T12:00:00Z",
			"clicks":   0,
		}).
		AssertProp("links.1.short", "wiki").
		AssertProp("publicUrl", "http://go.test").
		AssertProp("readOnly", false).
		AssertProp("name", "Golinks").
		AssertPropMissing("links.0.owner")
}

func TestLinksAreCreatedEditedAndDeletedFromThePage(t *testing.T) {
	client := tests.New(t).From("/?edit=x")

	client.PostJSON("/_/links", map[string]any{"short": "Meeting-Notes", "long": "https://host/"}).
		AssertOK().
		AssertInertia("Links/Index").
		AssertPropCount("links", 1)
	client.PostJSON("/_/links", map[string]any{"short": "meetingnotes", "long": "https://other/"}).
		AssertInvalidMessage("short", "A link with that name already exists (case and hyphens are ignored)")
	client.PostJSON("/_/links", map[string]any{"short": "a/b", "long": "https://host/"}).
		AssertInvalidMessage("short", "Use letters, numbers, underscores, hyphens or periods; start with a letter, number or underscore")
	client.PostJSON("/_/links", map[string]any{"short": "_", "long": "https://host/"}).
		AssertInvalidMessage("short", "The name _ is reserved for internal routes")
	client.PostJSON("/_/links", map[string]any{"short": "ok", "long": "javascript:alert(1)"}).
		AssertInvalidMessage("long", "Destination must use HTTP, HTTPS or a relative URL")
	client.PostJSON("/_/links", map[string]any{}).AssertInvalid("short")
	client.PostJSON("/_/links", map[string]any{"short": "ok"}).AssertInvalidMessage("long", "Enter a destination")
	client.AssertDatabaseCount("links", 1)

	client.PutJSON("/_/links/meetingnotes", map[string]any{"long": "https://new/"}).AssertOK().AssertInertia("Links/Index")
	if got := get(t, client, "Meeting-Notes").Long; got != "https://new/" {
		t.Errorf("destination = %q", got)
	}
	client.PutJSON("/_/links/meetingnotes", map[string]any{"long": ""}).AssertInvalidMessage("long", "Enter a destination")
	client.PutJSON("/_/links/missing", map[string]any{"long": "https://new/"}).AssertNotFound()

	client.Delete("/_/links/meetingnotes").AssertOK().AssertPropCount("links", 0)
	client.AssertDatabaseEmpty("links")
	client.Delete("/_/links/meetingnotes").AssertNotFound()
}

func TestAChangeGoesBackToThePageItCameFrom(t *testing.T) {
	client := tests.New(t).WithoutRedirects().From("/?edit=wiki")

	visit(client, "POST", "/_/links", `{"short":"wiki","long":"https://host/"}`).AssertRedirect("/?edit=wiki")
	visit(client, "POST", "/_/links", `{"short":"wiki","long":"https://host/"}`).
		AssertRedirectBackWithErrors("short").
		AssertHeader("Referrer-Policy", "same-origin")
	visit(client, "PUT", "/_/links/wiki", `{"long":"https://new/"}`).AssertStatus(http.StatusSeeOther).AssertHeader("Location", "/?edit=wiki")
	visit(client, "DELETE", "/_/links/wiki", "").AssertStatus(http.StatusSeeOther).AssertHeader("Location", "/?edit=wiki")
	visit(client, "POST", "/_/imports", `{"links":"{broken"}`).AssertRedirectBackWithErrors("links")
}

func TestThePageTrimsWhatIsTyped(t *testing.T) {
	client := tests.New(t).From("/")

	client.PostJSON("/_/links", map[string]any{"short": " spaced ", "long": " https://host/ "}).AssertOK()

	if got := get(t, client, "spaced"); got.Short != "spaced" || got.Long != "https://host/" {
		t.Errorf("stored %+v", got)
	}
}

func TestChangesNeedThePageAndNotAnotherSite(t *testing.T) {
	client := tests.New(t)

	client.WithHeader("Sec-Fetch-Site", "cross-site").
		PostJSON("/_/links", map[string]any{"short": "a", "long": "https://host/"}).
		AssertForbidden()
	client.WithHeader("Sec-Fetch-Site", "cross-site").Delete("/_/links/a").AssertForbidden()
	client.AssertDatabaseEmpty("links")
}

func TestReadOnlyPagesRefuseChanges(t *testing.T) {
	client := tests.ReadOnly(t)

	client.Get("/").AssertInertia("Links/Index").AssertProp("readOnly", true)
	client.PostJSON("/_/links", map[string]any{"short": "a", "long": "https://host/"}).AssertMethodNotAllowed()
	client.PutJSON("/_/links/a", map[string]any{"long": "https://host/"}).AssertMethodNotAllowed()
	client.PostJSON("/_/imports", map[string]any{"links": snapshot}).AssertMethodNotAllowed()
	client.Delete("/_/links/a").AssertMethodNotAllowed()
	client.AssertDatabaseEmpty("links")
}

func TestBackupsImportFromThePage(t *testing.T) {
	client := tests.New(t).From("/")

	client.PostJSON("/_/imports", map[string]any{"links": snapshot}).
		AssertOK().
		AssertInertia("Links/Index").
		AssertFlash("import", map[string]any{"imported": 1, "skipped": 0, "skippedStats": 0})
	if got := get(t, client, "wiki").Clicks; got != 7 {
		t.Errorf("clicks = %d, want 7", got)
	}
	client.PostJSON("/_/imports", map[string]any{"links": snapshot}).
		AssertFlash("import", map[string]any{"imported": 0, "skipped": 1, "skippedStats": 0})

	broken := strings.Replace(snapshot, "wiki", "docs", 1) + "\n{broken"
	client.PostJSON("/_/imports", map[string]any{"links": broken}).
		AssertInvalidMessage("links", "Invalid backup: links record 2: invalid JSON at line 2 column 2")
	client.AssertDatabaseCount("links", 1)

	client.PostJSON("/_/imports", map[string]any{"links": strings.Replace(snapshot, "wiki", "history", 1), "stats": "history,1760313600,11\ngone,1760313600,2\n"}).
		AssertFlash("import", map[string]any{"imported": 1, "skipped": 0, "skippedStats": 1})
	if got := get(t, client, "history").Clicks; got != 11 {
		t.Errorf("clicks = %d, want the history's 11", got)
	}
	// A history file that was not chosen is no history: the count is kept.
	client.PostJSON("/_/imports", map[string]any{"links": strings.Replace(snapshot, "wiki", "plain", 1), "stats": ""}).AssertOK()
	if got := get(t, client, "plain").Clicks; got != 7 {
		t.Errorf("clicks = %d, want 7", got)
	}

	large := `{"short":"large","long":"https://host/?q=` + strings.Repeat("&", 40000) + `"}`
	client.PostJSON("/_/imports", map[string]any{"links": large}).AssertOK()
	client.PostJSON("/_/imports", map[string]any{"links": ""}).AssertOK().AssertFlash("import.imported", 0)
	client.PostJSON("/_/imports", map[string]any{}).AssertOK().AssertFlash("import.imported", 0)

	client.PostBody("/_/imports", "application/json", []byte(strings.Repeat(" ", backups.MaxBody+1))).
		AssertStatus(http.StatusRequestEntityTooLarge)
}

func TestABackupRestoresTheSameLinksHistoryAndRedirects(t *testing.T) {
	client := tests.New(t).WithoutRedirects()
	ctx := client.Context()
	link(t, client, "Meeting-Notes", "https://example.org/notes?x=1&x=2")
	link(t, client, "search", "https://example.org/search?q={{QueryEscape .Path}}")
	link(t, client, "alias", "/meetingnotes")
	if _, err := links.Update(ctx, "meetingnotes", "https://example.org/current?x=1&x=2"); err != nil {
		t.Fatal(err)
	}
	for _, minute := range []int64{1_760_000_000, 1_760_000_060, 1_760_000_060} {
		if err := links.RecordClick(ctx, "meetingnotes", time.Unix(minute, 0)); err != nil {
			t.Fatal(err)
		}
	}

	paths := []string{"/MeetingNotes", "/search/space%20here", "/alias"}
	var locations []string
	for _, path := range paths {
		locations = append(locations, client.Head(path).AssertStatus(http.StatusFound).Header.Get("Location"))
	}
	expected, _ := links.List(ctx)
	exported, history := client.Get("/_/export").AssertOK().Body, client.Get("/_/export-stats").AssertOK().Body

	for _, stats := range []*string{nil, &history} {
		if _, err := db.Exec(ctx, "DELETE FROM links"); err != nil {
			t.Fatal(err)
		}
		result, err := backups.Import(ctx, exported, stats)
		if err != nil || result.Imported != 3 || result.Skipped != 0 {
			t.Fatalf("result = %+v, %v", result, err)
		}
		again, err := backups.Import(ctx, exported, stats)
		if err != nil || again.Imported != 0 || again.Skipped != 3 {
			t.Fatalf("again = %+v, %v", again, err)
		}
		restored, _ := links.List(ctx)
		for i := range expected {
			if restored[i] != expected[i] {
				t.Errorf("restored %+v, want %+v", restored[i], expected[i])
			}
		}
		if stats != nil {
			if got := client.Get("/_/export-stats").Body; got != history {
				t.Errorf("history changed: %q, want %q", got, history)
			}
		}
		for i, path := range paths {
			if got := client.Head(path).AssertStatus(http.StatusFound).Header.Get("Location"); got != locations[i] {
				t.Errorf("%s goes to %q, want %q", path, got, locations[i])
			}
		}
	}
}

func TestAPathThatIsNothingUnderThePageIsAnErrorPage(t *testing.T) {
	client := tests.New(t)

	client.Get("/_/links").AssertMethodNotAllowed().AssertHeader("Allow", "POST")
	client.PatchJSON("/_/links/a", map[string]any{}).AssertMethodNotAllowed().AssertHeader("Allow", "PUT,DELETE")
}
