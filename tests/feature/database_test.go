package feature_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/internal/links"
	"app/tests"
)

// onFile is a client whose database is a file opened the way the image opens it, with a
// pool of connections as the server has, where every other test shares one connection.
func onFile(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "database.sqlite")
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(tests.Env(map[string]string{
		"DATABASE_URL": "sqlite://" + path + imageOptions(t),
	})))
	client.Command("migrate --force").AssertSuccessful()

	return client, path
}

var databaseURL = regexp.MustCompile(`DATABASE_URL="?(sqlite:[^\s"\\]*)`)

// imageOptions are the parameters of the image's DATABASE_URL, which .env.example shares.
func imageOptions(t *testing.T) string {
	t.Helper()
	var parameters []string
	for _, file := range []string{"../../Dockerfile", "../../.env.example"} {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		found := databaseURL.FindSubmatch(content)
		if found == nil {
			t.Fatalf("%s sets no DATABASE_URL", file)
		}
		_, query, _ := strings.Cut(string(found[1]), "?")
		if strings.Contains(strings.ToLower(query), "wal") {
			t.Fatalf("%s asks for WAL, which network storage cannot have", file)
		}
		if query != "" {
			query = "?" + query
		}
		parameters = append(parameters, query)
	}
	if parameters[0] != parameters[1] {
		t.Fatalf("the image opens the database with %q and .env.example with %q", parameters[0], parameters[1])
	}

	return parameters[0]
}

func pragma(t *testing.T, client *laraveltest.Client, name string) string {
	t.Helper()
	value, err := db.SelectOne[string](client.Context(), "PRAGMA "+name)
	if err != nil {
		t.Fatal(err)
	}

	return value
}

func TestTheDatabaseKeepsARollbackJournalAndCountsConcurrentClicks(t *testing.T) {
	client, path := onFile(t)
	ctx := client.Context()

	for name, want := range map[string]string{"journal_mode": "delete", "busy_timeout": "5000", "synchronous": "2", "foreign_keys": "1"} {
		if got := pragma(t, client, name); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}

	created, err := links.Create(ctx, "Meeting-Notes", "https://host/")
	if err != nil {
		t.Fatal(err)
	}
	var visitors sync.WaitGroup
	failures := make(chan error, 20)
	for range 5 {
		visitors.Go(func() {
			for range 4 {
				if err := links.RecordClick(ctx, created.Short, client.Now()); err != nil {
					failures <- err
				}
			}
		})
	}
	visitors.Wait()
	close(failures)
	for err := range failures {
		t.Errorf("a click was lost: %v", err)
	}
	if got := get(t, client, "MEETINGNOTES").Clicks; got != 20 {
		t.Errorf("clicks = %d, want 20", got)
	}

	if err := links.Delete(ctx, created.Short); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseEmpty("link_clicks")

	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); err == nil {
			t.Errorf("found %s: the database must not use WAL", path+suffix)
		}
	}
}

func TestTheAppsOwnDatabaseIsNotImportedIntoItself(t *testing.T) {
	client, path := onFile(t)
	link(t, client, "mine", "https://host/")

	client.CommandArgs([]string{"golinks:import", path}).
		AssertExitCode(1).
		AssertErrorOutputContains("that is the database this app writes; move the old file aside and import it from there")
	client.AssertDatabaseCount("links", 1)
}

func TestTheAppDoesNotStartOnTheRustVersionsDatabase(t *testing.T) {
	path := rustEra(t)
	before, _ := os.ReadFile(path)
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(tests.Env(map[string]string{"DATABASE_URL": "sqlite://" + path})))

	client.Command("start").
		AssertExitCode(1).
		AssertErrorOutputContains("This database was made by the app's Rust version. Move it aside and bring its links across with `golinks:import <file>`.")

	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the Rust version's database was written")
	}
}
