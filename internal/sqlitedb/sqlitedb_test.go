package sqlitedb_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/internal/sqlitedb"
)

func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	pool, dialect, err := sqlitedb.Driver.Open(db.Config{URL: url})
	if err != nil {
		t.Fatalf("open %s: %v", url, err)
	}
	if dialect != db.SQLite {
		t.Fatalf("dialect = %v, want SQLite", dialect)
	}
	t.Cleanup(func() { _ = pool.Close() })

	return pool
}

// file returns a database path in a fresh directory and the URL that opens it.
func file(t *testing.T, query string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "database.sqlite")

	return path, "sqlite://" + path + query
}

func write(t *testing.T, pool *sql.DB) {
	t.Helper()
	if _, err := pool.Exec("create table if not exists notes (id integer primary key, body text)"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec("insert into notes (body) values ('hello')"); err != nil {
		t.Fatal(err)
	}
}

func pragma(t *testing.T, pool *sql.DB, name string) string {
	t.Helper()
	var value string
	if err := pool.QueryRow("pragma " + name).Scan(&value); err != nil {
		t.Fatal(err)
	}

	return value
}

func assertNoWALFiles(t *testing.T, path string) {
	t.Helper()
	for _, suffix := range []string{"-wal", "-shm"} {
		if found, _ := filepath.Glob(path + suffix); len(found) > 0 {
			t.Errorf("found %s: the database must not use WAL", found[0])
		}
	}
}

func TestAFileDatabaseKeepsTheRollbackJournal(t *testing.T) {
	path, url := file(t, "")
	pool := open(t, url)
	write(t, pool)

	if got := pragma(t, pool, "journal_mode"); got != "delete" {
		t.Errorf("journal_mode = %s, want delete", got)
	}
	if got := pragma(t, pool, "synchronous"); got != "2" {
		t.Errorf("synchronous = %s, want 2 (full)", got)
	}
	assertNoWALFiles(t, path)
}

func TestTheURLMayAskForWAL(t *testing.T) {
	_, url := file(t, "?journal_mode=wal&synchronous=normal")
	pool := open(t, url)
	write(t, pool)

	if got := pragma(t, pool, "journal_mode"); got != "wal" {
		t.Errorf("journal_mode = %s, want wal", got)
	}
	if got := pragma(t, pool, "synchronous"); got != "1" {
		t.Errorf("synchronous = %s, want 1 (normal)", got)
	}
}

func TestAnUnknownJournalModeIsRefused(t *testing.T) {
	_, url := file(t, "?journal_mode=memory")
	_, _, err := sqlitedb.Driver.Open(db.Config{URL: url})
	if err == nil || !strings.Contains(err.Error(), "journal_mode") {
		t.Fatalf("err = %v, want one naming journal_mode", err)
	}
}

func TestAnUnknownSynchronousIsRefused(t *testing.T) {
	_, url := file(t, "?synchronous=off")
	_, _, err := sqlitedb.Driver.Open(db.Config{URL: url})
	if err == nil || !strings.Contains(err.Error(), "synchronous") {
		t.Fatalf("err = %v, want one naming synchronous", err)
	}
}

func TestOldStyleParametersAreAccepted(t *testing.T) {
	path, url := file(t, "?mode=rwc&journal_mode=delete&synchronous=full&busy_timeout=7000")
	pool := open(t, url)
	write(t, pool)

	if got := pragma(t, pool, "busy_timeout"); got != "7000" {
		t.Errorf("busy_timeout = %s, want 7000", got)
	}
	if got := pragma(t, pool, "journal_mode"); got != "delete" {
		t.Errorf("journal_mode = %s, want delete", got)
	}
	assertNoWALFiles(t, path)
}

func TestTheBusyTimeoutDefaultsToFiveSeconds(t *testing.T) {
	_, url := file(t, "")
	if got := pragma(t, open(t, url), "busy_timeout"); got != "5000" {
		t.Errorf("busy_timeout = %s, want 5000", got)
	}
}

func TestASecondPoolLeavesTheJournalAlone(t *testing.T) {
	path, url := file(t, "")
	server, worker := open(t, url), open(t, url)
	write(t, server)
	write(t, worker)
	write(t, server)

	for name, pool := range map[string]*sql.DB{"server": server, "worker": worker} {
		if got := pragma(t, pool, "journal_mode"); got != "delete" {
			t.Errorf("%s: journal_mode = %s, want delete", name, got)
		}
	}
	assertNoWALFiles(t, path)
}

func TestADatabaseLeftInWALIsBroughtBack(t *testing.T) {
	path, url := file(t, "")
	wal := open(t, url+"?journal_mode=wal")
	write(t, wal)
	_ = wal.Close()

	pool := open(t, url)
	write(t, pool)
	if got := pragma(t, pool, "journal_mode"); got != "delete" {
		t.Errorf("journal_mode = %s, want delete", got)
	}
	assertNoWALFiles(t, path)
}

func TestForeignKeysAreEnforced(t *testing.T) {
	_, url := file(t, "")
	pool := open(t, url)
	for _, statement := range []string{
		"create table parents (id integer primary key)",
		"create table children (id integer primary key, parent_id integer not null references parents (id))",
	} {
		if _, err := pool.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	_, err := pool.Exec("insert into children (parent_id) values (7)")
	if err == nil {
		t.Fatal("a child without its parent was accepted")
	}
	if got := sqlitedb.Driver.Failure(err); got != db.ForeignKeyViolation {
		t.Errorf("Failure = %v, want ForeignKeyViolation", got)
	}
}

func TestAnInMemoryDatabaseHoldsOneConnection(t *testing.T) {
	pool := open(t, "sqlite::memory:")
	write(t, pool)

	var count int
	if err := pool.QueryRow("select count(*) from notes").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("count = %d, want 1", count)
	}
}

func TestARelativePathIsUnderTheBasePath(t *testing.T) {
	base := t.TempDir()
	pool, _, err := sqlitedb.Driver.Open(db.Config{URL: "sqlite:database.sqlite", BasePath: base})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	write(t, pool)

	if found, _ := filepath.Glob(filepath.Join(base, "database.sqlite")); len(found) != 1 {
		t.Errorf("no database at %s", base)
	}
}
