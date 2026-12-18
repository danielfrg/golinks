package links_test

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/internal/links"
	"app/tests"
)

func invalid(err error) bool {
	_, ok := errors.AsType[*links.InvalidError](err)

	return ok
}

func TestNamesConflictRegardlessOfCaseAndHyphens(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	if all, err := links.List(ctx); err != nil || all == nil || len(all) != 0 {
		t.Fatalf("an empty directory lists as %v, %v; want an empty list", all, err)
	}
	created, err := links.Create(ctx, "Meeting-Notes", "https://host/")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := links.Create(ctx, "MEETINGNOTES", "https://other/"); !errors.Is(err, links.ErrConflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}

	client.Travel(time.Hour)
	updated, err := links.Update(ctx, "meetingnotes", "https://new/")
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Created.Equal(created.Created) || !updated.LastEdit.After(created.LastEdit) {
		t.Errorf("an update keeps the creation time and moves the last edit: %v", updated)
	}

	for range 20 {
		if err := links.RecordClick(ctx, created.Short, client.Now()); err != nil {
			t.Fatal(err)
		}
	}
	got, err := links.Get(ctx, "MEETINGNOTES")
	if err != nil || got.Long != "https://new/" || got.Clicks != 20 || got.Short != "Meeting-Notes" {
		t.Fatalf("got %+v, %v", got, err)
	}

	if err := links.Delete(ctx, got.Short); err != nil {
		t.Fatal(err)
	}
	if _, err := links.Get(ctx, got.Short); !errors.Is(err, links.ErrNotFound) {
		t.Errorf("err = %v, want not found", err)
	}
	if err := links.Delete(ctx, got.Short); !errors.Is(err, links.ErrNotFound) {
		t.Errorf("deleting what is gone: err = %v, want not found", err)
	}
	client.AssertDatabaseEmpty("link_clicks")
}

func TestLinksKeepWholeSecondsInUTC(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 14, 0, 7, 987_654_321, time.FixedZone("", 2*60*60)))

	link, err := links.Create(client.Context(), "wiki", "https://host/")
	if err != nil {
		t.Fatal(err)
	}

	want := time.Date(2026, 10, 16, 12, 0, 7, 0, time.UTC)
	if !link.Created.Equal(want) || link.Created.Location() != time.UTC || !link.LastEdit.Equal(want) {
		t.Errorf("created %v, last edit %v; want %v", link.Created, link.LastEdit, want)
	}
}

func TestVisitsAreCountedPerMinute(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if _, err := links.Create(ctx, "wiki", "https://host/"); err != nil {
		t.Fatal(err)
	}

	for _, second := range []int64{1_760_000_040, 1_760_000_099, 1_760_000_100} {
		if err := links.RecordClick(ctx, "WIKI", time.Unix(second, 0)); err != nil {
			t.Fatal(err)
		}
	}
	if err := links.RecordClick(ctx, "missing", client.Now()); err != nil {
		t.Errorf("a visit of nothing is not an error: %v", err)
	}

	client.AssertDatabaseCount("link_clicks", 2)
	client.AssertDatabaseHas("link_clicks", db.Values{"minute": time.Unix(1_760_000_040, 0), "clicks": 2})
	client.AssertDatabaseHas("link_clicks", db.Values{"minute": time.Unix(1_760_000_100, 0), "clicks": 1})
}

func TestTheSharedOperationsValidateAndResolve(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC))
	ctx := client.Context()

	link, err := links.Create(ctx, "Meeting-Notes", "https://example.net/notes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := links.Get(ctx, "meetingnotes"); err != nil {
		t.Fatal(err)
	}
	if _, err := links.Create(ctx, "meetingnotes", "https://example.net/other"); !errors.Is(err, links.ErrConflict) {
		t.Errorf("err = %v, want a conflict", err)
	}
	for _, destination := range []string{"", "javascript:alert(1)"} {
		_, err := links.Update(ctx, link.Short, destination)
		if refused, ok := errors.AsType[*links.InvalidError](err); !ok || refused.Field != "long" {
			t.Errorf("Update(%q): err = %v, want the destination refused", destination, err)
		}
	}
	_, err = links.Create(ctx, "_", "https://example.net")
	if refused, ok := errors.AsType[*links.InvalidError](err); !ok || refused.Field != "short" {
		t.Errorf("err = %v, want the name refused", err)
	}
	if _, err := links.Update(ctx, "missing", "https://example.net"); !errors.Is(err, links.ErrNotFound) {
		t.Errorf("err = %v, want not found", err)
	}

	if _, err := links.Create(ctx, "alias", "/Meeting-Notes"); err != nil {
		t.Fatal(err)
	}
	if got, err := links.Resolve(ctx, "alias", "", nil); err != nil || got != "/Meeting-Notes" {
		t.Errorf("alias resolves to %q, %v", got, err)
	}
	if _, err := links.Create(ctx, "search", "https://example.net/?q={{QueryEscape .Path}}"); err != nil {
		t.Fatal(err)
	}
	if got, err := links.Resolve(ctx, "search", "a/b c", url.Values{"page": {"2"}}); err != nil || got != "https://example.net/?page=2&q=a%2Fb+c" {
		t.Errorf("search resolves to %q, %v", got, err)
	}
	if _, err := links.Create(ctx, "day", `https://example.net/{{.Now.Format "2006-01-02"}}`); err != nil {
		t.Fatal(err)
	}
	if got, err := links.Resolve(ctx, "day.", "", nil); err != nil || got != "https://example.net/2026-10-16" {
		t.Errorf("day resolves to %q, %v", got, err)
	}
	if _, err := links.Resolve(ctx, "nothing.", "", nil); !errors.Is(err, links.ErrNotFound) {
		t.Errorf("err = %v, want not found", err)
	}
	if _, err := links.Destination(ctx, "{{.Path}}:alert(1)", "javascript", nil); !invalid(err) {
		t.Errorf("err = %v, want the expansion refused", err)
	}

	for _, short := range []string{"search", "alias", "day"} {
		if got, _ := links.Get(ctx, short); got.Clicks != 0 {
			t.Errorf("resolving %s counted a visit", short)
		}
	}
}

func TestAVisitMayCarryThePunctuationOfASentence(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	for _, short := range []string{"wiki", "a.b"} {
		if _, err := links.Create(ctx, short, "https://host/"+short); err != nil {
			t.Fatal(err)
		}
	}

	for visited, want := range map[string]string{
		"wiki": "wiki", "wiki.": "wiki", "wiki).": "wiki", "WIKI,": "wiki", "wiki]}": "wiki",
		"a.b": "a.b", "a.b.": "a.b",
	} {
		if got, err := links.Visited(ctx, visited); err != nil || got.Short != want {
			t.Errorf("Visited(%q) = %q, %v; want %q", visited, got.Short, err, want)
		}
	}
	for _, visited := range []string{"wik", "wiki!", ".wiki", "a."} {
		if _, err := links.Visited(ctx, visited); !errors.Is(err, links.ErrNotFound) {
			t.Errorf("Visited(%q): err = %v, want not found", visited, err)
		}
	}
}

func TestReadOnlyModeRefusesChanges(t *testing.T) {
	ctx := tests.ReadOnly(t).Context()

	if _, err := links.Create(ctx, "new", "https://example.net"); !errors.Is(err, links.ErrReadOnly) {
		t.Errorf("create: err = %v, want read-only", err)
	}
	if _, err := links.Update(ctx, "new", "https://example.net"); !errors.Is(err, links.ErrReadOnly) {
		t.Errorf("update: err = %v, want read-only", err)
	}
	if err := links.Delete(ctx, "new"); !errors.Is(err, links.ErrReadOnly) {
		t.Errorf("delete: err = %v, want read-only", err)
	}
}

func TestPublicURLsEscapeTheName(t *testing.T) {
	ctx := tests.New(t).Context()

	for short, want := range map[string]string{
		"Docs-Home": "http://go.test/Docs-Home",
		"a b":       "http://go.test/a%20b",
	} {
		if got := links.PublicURL(ctx, short); got != want {
			t.Errorf("PublicURL(%q) = %q, want %q", short, got, want)
		}
	}
}
