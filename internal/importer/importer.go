// Package importer brings the links across from the database the app's Rust version kept,
// once. The old file is only read. Links and their visits are copied in one transaction,
// with their times written again the way this app stores them; anything that cannot be read
// stops the import and leaves the new database as it was.
package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/db"
	_ "modernc.org/sqlite"
)

// Count is the rows of one table: in the old database, and in the new one after the import.
type Count struct {
	Table    string
	Old, New int
}

var (
	// ErrNotEmpty: the import never merges into a database that already has links.
	ErrNotEmpty = errors.New("the database already has links")
	// ErrNoSuchFile: there is no old database at the path given.
	ErrNoSuchFile = errors.New("there is no database at that path")
	// ErrSameFile: the path given is the database the app itself writes.
	ErrSameFile = errors.New("that is the database this app writes; move the old file aside and import it from there")
	// ErrInUse: a journal or a write-ahead log beside the old file holds changes that would
	// not be read.
	ErrInUse = errors.New("the old database was not closed cleanly or is still in use; stop the old server first")
)

// Run copies the links and their visits from the database at oldPath into the app's own.
func Run(ctx context.Context, oldPath string) ([]Count, error) {
	info, err := os.Stat(oldPath)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("%w: %s", ErrNoSuchFile, oldPath)
	}
	// The file is read as it stands, without its journal or its write-ahead log, so either
	// one means there are changes the import would miss.
	for _, beside := range []string{"-journal", "-wal"} {
		if left, err := os.Stat(oldPath + beside); err == nil && left.Size() > 0 {
			return nil, fmt.Errorf("%w: %s", ErrInUse, oldPath+beside)
		}
	}
	if same, err := isOwnDatabase(ctx, info); err != nil {
		return nil, err
	} else if same {
		return nil, ErrSameFile
	}
	if existing, err := db.SelectOne[int](ctx, "SELECT COUNT(*) FROM links"); err != nil {
		return nil, err
	} else if existing > 0 {
		return nil, fmt.Errorf("%w: %d", ErrNotEmpty, existing)
	}

	old, err := open(oldPath)
	if err != nil {
		return nil, err
	}
	defer old.Close()

	counts := []Count{{Table: "links"}, {Table: "link_clicks"}}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if counts[0].Old, err = copyLinks(ctx, old); err != nil {
			return err
		}
		if counts[1].Old, err = copyClicks(ctx, old); err != nil {
			return err
		}
		for i, count := range counts {
			if counts[i].New, err = db.SelectOne[int](ctx, "SELECT COUNT(*) FROM "+count.Table); err != nil {
				return err
			}
			if counts[i].New != count.Old {
				return fmt.Errorf("%s: %d rows were read and %d are stored", count.Table, count.Old, counts[i].New)
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return counts, nil
}

// open opens the old database read-only and immutable: nothing is written beside it, not
// even a lock.
func open(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro&immutable=1"}

	return sql.Open("sqlite", location.String())
}

// isOwnDatabase reports whether the file is the one the app's own connection has open.
func isOwnDatabase(ctx context.Context, file os.FileInfo) (bool, error) {
	type attached struct {
		File string `db:"file"`
	}
	databases, err := db.Select[attached](ctx, "SELECT file FROM pragma_database_list WHERE name = 'main'")
	if err != nil {
		return false, err
	}
	for _, database := range databases {
		if own, err := os.Stat(database.File); err == nil && os.SameFile(own, file) {
			return true, nil
		}
	}

	return false, nil
}

func copyLinks(ctx context.Context, old *sql.DB) (int, error) {
	rows, err := old.QueryContext(ctx, `SELECT id, "key", short, long, CAST(created_at AS TEXT), CAST(updated_at AS TEXT) FROM links ORDER BY id`)
	if err != nil {
		return 0, fmt.Errorf("the old database's links could not be read: %w", err)
	}
	defer rows.Close()

	copied := 0
	for rows.Next() {
		var (
			id               int64
			key, short, long string
			created, updated string
		)
		if err := rows.Scan(&id, &key, &short, &long, &created, &updated); err != nil {
			return 0, err
		}
		createdAt, err := parseTime(created)
		if err != nil {
			return 0, fmt.Errorf("links.created_at of row %d: %w", id, err)
		}
		updatedAt, err := parseTime(updated)
		if err != nil {
			return 0, fmt.Errorf("links.updated_at of row %d: %w", id, err)
		}
		// The rows keep their numbers, which is what their visits name them by.
		if _, err := db.Exec(ctx, `INSERT INTO links (id, "key", short, long, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, key, short, long, createdAt, updatedAt); err != nil {
			return 0, fmt.Errorf("links row %d: %w", id, err)
		}
		copied++
	}

	return copied, rows.Err()
}

func copyClicks(ctx context.Context, old *sql.DB) (int, error) {
	rows, err := old.QueryContext(ctx, "SELECT link_id, CAST(minute AS TEXT), clicks FROM link_clicks ORDER BY link_id, minute")
	if err != nil {
		return 0, fmt.Errorf("the old database's visits could not be read: %w", err)
	}
	defer rows.Close()

	copied := 0
	for rows.Next() {
		var (
			link, clicks int64
			minute       string
		)
		if err := rows.Scan(&link, &minute, &clicks); err != nil {
			return 0, err
		}
		at, err := parseTime(minute)
		if err != nil {
			return 0, fmt.Errorf("link_clicks.minute of link %d: %w", link, err)
		}
		if _, err := db.Exec(ctx, "INSERT INTO link_clicks (link_id, minute, clicks) VALUES (?, ?, ?)", link, at, clicks); err != nil {
			return 0, fmt.Errorf("link_clicks of link %d at %s: %w", link, minute, err)
		}
		copied++
	}

	return copied, rows.Err()
}

// The Rust version wrote times as RFC 3339 text ("2026-12-15T18:21:44+00:00"). This app
// writes SQLite's own format, and SQLite compares times as text, so every time is read here
// and written again.
var layouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
}

// parseTime reads a time the old database stored, to the second. One without an offset is
// UTC.
func parseTime(text string) (time.Time, error) {
	trimmed := strings.TrimSpace(text)
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC().Truncate(time.Second), nil
		}
	}

	return time.Time{}, fmt.Errorf("%q is not a time", text)
}
