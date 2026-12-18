// Package sqlitedb is the app's SQLite driver. It is the framework's own driver with one
// difference: the journal. The framework always turns on WAL, which needs shared memory
// between processes and is not safe on network storage, where the database lives. Here
// the rollback journal and full synchronous writes are the default, and WAL is only used when
// the URL asks for it:
//
//	sqlite:storage/app/database.sqlite                              delete, full
//	sqlite:storage/app/database.sqlite?journal_mode=wal&synchronous=normal  for development
//
// List [Driver] in the application's options, never go.laravel.com/db/sqlite's.
package sqlitedb

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"modernc.org/sqlite"

	"go.laravel.com/db"
)

// Driver opens sqlite: URLs.
var Driver db.Driver = driver{}

type driver struct{}

func (driver) Schemes() []string {
	return []string{"sqlite"}
}

// Open creates the database file when it doesn't exist, but not its directory. Connections
// enforce foreign keys, wait for a lock (five seconds unless busy_timeout says otherwise),
// start writing transactions with a write lock, and write times in UTC.
func (driver) Open(cfg db.Config) (*sql.DB, db.Dialect, error) {
	if cfg.Password != nil {
		return nil, 0, errors.New("sqlitedb: SQLite connections don't log in with a password")
	}
	rest := strings.TrimPrefix(cfg.URL[len("sqlite:"):], "//")
	path, query, _ := strings.Cut(rest, "?")

	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, 0, err
	}
	journal, err := choice(params, "journal_mode", "delete", "wal")
	if err != nil {
		return nil, 0, err
	}
	synchronous, err := choice(params, "synchronous", "full", "normal")
	if err != nil {
		return nil, 0, err
	}
	busy, err := milliseconds(params, "busy_timeout", 5000)
	if err != nil {
		return nil, 0, err
	}
	// URLs written for other SQLite libraries carry a mode; the file is always opened to
	// read, write and create.
	params.Del("mode")

	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busy))
	params.Add("_pragma", fmt.Sprintf("synchronous(%s)", synchronous))
	params.Set("_time_format", "sqlite")
	params.Set("_timezone", "UTC")
	params.Set("_txlock", "immediate")
	// A double-quoted name is an identifier, never text: by default SQLite reads an unknown
	// "column" as the string 'column'.
	params.Set("_dqs", "0")

	memory := path == ":memory:"
	if !memory {
		// After busy_timeout, so a connection that finds the file locked waits its turn.
		params.Add("_pragma", fmt.Sprintf("journal_mode(%s)", journal))
	}
	if !memory && !filepath.IsAbs(path) && cfg.BasePath != "" {
		path = filepath.Join(cfg.BasePath, path)
	}

	connector, err := sqlite.NewConnector(path + "?" + params.Encode())
	if err != nil {
		return nil, 0, err
	}
	pool := sql.OpenDB(cfg.WrapConnector(connector))
	cfg.Apply(pool)
	if memory {
		// Each connection to :memory: is a database of its own, so the pool keeps one
		// connection open for as long as it lives.
		pool.SetMaxOpenConns(1)
		pool.SetMaxIdleConns(1)
		pool.SetConnMaxIdleTime(0)
		pool.SetConnMaxLifetime(0)
	}

	return pool, db.SQLite, nil
}

// choice takes name out of the URL's parameters: the first of allowed when it is absent.
func choice(params url.Values, name string, allowed ...string) (string, error) {
	value := strings.ToLower(params.Get(name))
	params.Del(name)
	if value == "" {
		return allowed[0], nil
	}
	if !slices.Contains(allowed, value) {
		return "", fmt.Errorf("sqlitedb: %s=%s is not supported; use %s", name, value, strings.Join(allowed, " or "))
	}

	return value, nil
}

func milliseconds(params url.Values, name string, fallback int) (int, error) {
	value := params.Get(name)
	params.Del(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("sqlitedb: %s=%s is not a number of milliseconds", name, value)
	}

	return parsed, nil
}

// Code returns "": SQLite's errors have no SQLSTATE.
func (driver) Code(error) string { return "" }

// CommitRejected reports whether a failed COMMIT is known not to have committed. An I/O
// error (primary code 10) leaves the outcome uncertain; any other error means it did not.
func (driver) CommitRejected(err error) bool {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return false
	}

	return sqliteErr.Code()&0xff != 10
}

func (driver) Failure(err error) db.Failure {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return db.OtherFailure
	}

	switch sqliteErr.Code() {
	case 2067, 1555: // SQLITE_CONSTRAINT_UNIQUE, SQLITE_CONSTRAINT_PRIMARYKEY
		return db.UniqueViolation
	case 787: // SQLITE_CONSTRAINT_FOREIGNKEY
		return db.ForeignKeyViolation
	case 275: // SQLITE_CONSTRAINT_CHECK
		return db.CheckViolation
	case 5, 6, 517: // SQLITE_BUSY, SQLITE_LOCKED, SQLITE_BUSY_SNAPSHOT
		return db.LockTimeout
	}
	if sqliteErr.Code()&0xff == 14 { // SQLITE_CANTOPEN and its extended codes
		return db.ConnectionFailure
	}

	return db.OtherFailure
}
