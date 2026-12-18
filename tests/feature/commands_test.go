package feature_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/internal/links"
	"app/tests"
)

func TestTheImportCommandReadsBackupFiles(t *testing.T) {
	client := tests.New(t)
	dir := t.TempDir()
	backup, history := filepath.Join(dir, "links.jsonl"), filepath.Join(dir, "stats.csv")
	if err := os.WriteFile(backup, []byte(snapshot+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(history, []byte("wiki,1760313600,11\ngone,1760313600,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	client.CommandArgs([]string{"import", "--links", backup, "--stats", history}).
		AssertSuccessful().
		AssertOutputContains("Imported 1 links; skipped 0 existing links.").
		AssertOutputContains("Skipped 1 stats rows for links absent from the snapshot.")
	if got := get(t, client, "wiki"); got.Long != "https://host/" || got.Clicks != 11 {
		t.Errorf("imported %+v", got)
	}
	client.CommandArgs([]string{"import", "--links", backup}).
		AssertSuccessful().
		AssertOutputContains("Imported 0 links; skipped 1 existing links.").
		AssertOutputMissing("stats rows")

	client.Command("import").AssertExitCode(2)
	client.CommandArgs([]string{"import", "--links", filepath.Join(dir, "missing.jsonl")}).AssertFailed()
	if err := os.WriteFile(backup, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	client.CommandArgs([]string{"import", "--links", backup}).
		AssertExitCode(1).
		AssertErrorOutputContains("Invalid backup: links record 1: invalid JSON at line 1 column 2")
	client.AssertDatabaseCount("links", 1)
}

// The schema the Rust version made, as SQLite recorded it, with rows the way it wrote them.
const rustDatabase = "CREATE TABLE `migrations` (`id` integer primary key autoincrement not null, `migration` varchar not null, `batch` integer not null);" +
	"INSERT INTO migrations (migration, batch) VALUES ('2026_12_10_000001_create_links_table', 1), ('2026_12_10_000002_create_link_clicks_table', 1);" +
	"CREATE TABLE `links` (`id` integer primary key autoincrement not null, `key` text not null, `short` text not null, `long` text not null, `created_at` datetime not null, `updated_at` datetime not null);" +
	"CREATE UNIQUE INDEX `links_key_unique` on `links` (`key`);" +
	"CREATE TABLE `link_clicks` (`link_id` integer not null, `minute` datetime not null, `clicks` integer not null, primary key (`link_id`, `minute`), constraint `link_clicks_link_id_foreign` foreign key (`link_id`) references `links` (`id`) on delete cascade, constraint `link_clicks_clicks_check` check (`clicks` >= 0));" +
	"INSERT INTO links (id, key, short, long, created_at, updated_at) VALUES " +
	"(1, 'wiki', 'wiki', 'https://example.org/wiki/', '2026-12-18T20:34:50+00:00', '2026-12-18T21:00:00+00:00')," +
	"(2, 'old', 'old', 'https://h/?a=1&b=<x>', '0001-01-01T00:00:00+00:00', '0001-01-01T00:00:00+00:00')," +
	"(4, 'meetingnotes', 'Meeting-Notes', 'https://host/{{.Path}} ', '2026-10-13T00:00:00+00:00', '2026-10-13T00:00:59+00:00');" +
	"INSERT INTO link_clicks (link_id, minute, clicks) VALUES " +
	"(1, '2026-12-18T20:34:00+00:00', 1), (1, '2026-12-18T20:35:00+00:00', 4), (2, '0001-01-01T00:00:00+00:00', 3), (4, '2026-10-13T00:00:00+00:00', 3);"

// rustEra makes a database file as the Rust version left one.
func rustEra(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "database.rust.sqlite")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(rustDatabase); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestTheLinksOfTheRustVersionAreBroughtAcross(t *testing.T) {
	client := tests.New(t)
	old := rustEra(t)
	before, _ := os.ReadFile(old)

	client.CommandArgs([]string{"golinks:import", old}).
		AssertSuccessful().
		AssertOutputContains("links").
		AssertOutputContains("link_clicks").
		AssertErrorOutputContains("Imported.")
	client.AssertDatabaseCount("links", 3)
	client.AssertDatabaseCount("link_clicks", 4)

	listed := client.Get("/_/api/links").AssertOK()
	want := `{"links":[` +
		`{"short":"Meeting-Notes","long":"https://host/{{.Path}} ","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:59Z","clicks":3},` +
		`{"short":"old","long":"https://h/?a=1&b=<x>","created":"0001-01-01T00:00:00Z","lastEdit":"0001-01-01T00:00:00Z","clicks":3},` +
		`{"short":"wiki","long":"https://example.org/wiki/","created":"2026-12-18T20:34:50Z","lastEdit":"2026-12-18T21:00:00Z","clicks":5}]}`
	if listed.Body != want {
		t.Errorf("links = %s\nwant    %s", listed.Body, want)
	}
	history := client.Get("/_/export-stats").AssertOK()
	if want := "old,-62135596800,3\nmeetingnotes,1791849600,3\nwiki,1797626040,1\nwiki,1797626100,4\n"; history.Body != want {
		t.Errorf("history = %q\nwant      %q", history.Body, want)
	}

	// The links go on as before: a visit in a minute that came across adds to it, and a
	// new link takes the next number.
	client.TravelTo(time.Date(2026, 12, 18, 20, 35, 30, 0, time.UTC))
	send(client.WithoutRedirects(), "GET", "/wiki/page", "").AssertStatus(302).AssertHeader("Location", "https://example.org/wiki/page")
	client.AssertDatabaseHas("link_clicks", db.Values{"link_id": 1, "clicks": 5})
	if _, err := links.Create(client.Context(), "new", "https://host/"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("links", db.Values{"id": 5, "key": "new"})

	if after, _ := os.ReadFile(old); string(after) != string(before) {
		t.Error("the old database was written")
	}
	for _, beside := range []string{"-journal", "-wal", "-shm"} {
		if _, err := os.Stat(old + beside); err == nil {
			t.Errorf("%s was left beside the old database", beside)
		}
	}
}

func TestNothingIsImportedIntoADatabaseThatHasLinks(t *testing.T) {
	client := tests.New(t)
	link(t, client, "mine", "https://host/")

	client.CommandArgs([]string{"golinks:import", rustEra(t)}).
		AssertExitCode(1).
		AssertErrorOutputContains("Nothing was imported: the database already has links: 1.")
	client.AssertDatabaseCount("links", 1)
}

func TestAnOldDatabaseThatCannotBeTrustedIsRefused(t *testing.T) {
	client := tests.New(t)

	client.CommandArgs([]string{"golinks:import", filepath.Join(t.TempDir(), "nothing.sqlite")}).
		AssertExitCode(1).
		AssertErrorOutputContains("there is no database at that path")
	client.Command("golinks:import").AssertExitCode(2)

	for _, beside := range []string{"-journal", "-wal"} {
		old := rustEra(t)
		if err := os.WriteFile(old+beside, []byte("unfinished"), 0o600); err != nil {
			t.Fatal(err)
		}
		client.CommandArgs([]string{"golinks:import", old}).
			AssertExitCode(1).
			AssertErrorOutputContains("the old database was not closed cleanly or is still in use; stop the old server first")
	}
	// A journal that was emptied holds nothing.
	old := rustEra(t)
	if err := os.WriteFile(old+"-journal", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	client.CommandArgs([]string{"golinks:import", old}).AssertSuccessful()
}

func TestAnOldDatabaseThatCannotBeReadImportsNothing(t *testing.T) {
	client := tests.New(t)
	broken := func(change string) string {
		path := rustEra(t)
		old, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer old.Close()
		if _, err := old.Exec(change); err != nil {
			t.Fatal(err)
		}

		return path
	}

	for name, c := range map[string]struct{ change, want string }{
		"a time that is not one": {"UPDATE links SET updated_at = 'yesterday' WHERE id = 4", `links.updated_at of row 4: "yesterday" is not a time`},
		"a visit at no time":     {"UPDATE link_clicks SET minute = '' WHERE link_id = 2", `link_clicks.minute of link 2: "" is not a time`},
		"no table of visits":     {"DROP TABLE link_clicks", "the old database's visits could not be read"},
		"no table of links":      {"DROP TABLE link_clicks; DROP TABLE links", "the old database's links could not be read"},
	} {
		t.Run(name, func(t *testing.T) {
			client.CommandArgs([]string{"golinks:import", broken(c.change)}).
				AssertExitCode(1).
				AssertErrorOutputContains(c.want)
			client.AssertDatabaseEmpty("links")
			client.AssertDatabaseEmpty("link_clicks")
		})
	}

	notADatabase := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(notADatabase, []byte("not a database at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	client.CommandArgs([]string{"golinks:import", notADatabase}).AssertExitCode(1)
	client.AssertDatabaseEmpty("links")
}
