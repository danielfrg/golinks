// Package backups moves links between instances: links as JSON lines and their visit
// history as CSV, in the formats the app has always written.
package backups

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"app/internal/links"
)

// MaxBody is the most a browser may upload; the command line has no limit.
const MaxBody = 16 << 20

// ErrInvalid is a backup that cannot be imported; nothing of it was written.
var ErrInvalid = errors.New("Invalid backup")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Result counts what an import did.
type Result struct {
	Imported     int `json:"imported"`
	Skipped      int `json:"skipped"`
	SkippedStats int `json:"skippedStats"`
}

// Export writes every link as one JSON object per line.
func Export(ctx context.Context, w io.Writer) error {
	all, err := links.List(ctx)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(w)
	for _, link := range all {
		if err := encoder.Encode(link); err != nil {
			return err
		}
	}

	return nil
}

// ExportStats writes every minute's visit count as name,unix minute,clicks, oldest first.
func ExportStats(ctx context.Context, w io.Writer) error {
	type click struct {
		Key    string    `db:"key"`
		Minute time.Time `db:"minute"`
		Clicks int64     `db:"clicks"`
	}
	clicks, err := db.Select[click](ctx,
		"SELECT l.key, c.minute, c.clicks FROM link_clicks c JOIN links l ON l.id = c.link_id ORDER BY c.minute, l.key")
	if err != nil {
		return err
	}

	out := csv.NewWriter(w)
	for _, row := range clicks {
		record := []string{row.Key, strconv.FormatInt(row.Minute.Unix(), 10), strconv.FormatInt(row.Clicks, 10)}
		if err := out.Write(record); err != nil {
			return err
		}
	}
	out.Flush()

	return out.Error()
}

type bucket struct {
	minute time.Time
	clicks int64
}

// Import adds the links of a backup that do not exist yet, with their history. Links that
// exist are skipped and keep their own. Without a history file, a link's click count becomes
// one visit bucket at its last edit. A backup with anything wrong in it imports nothing.
func Import(ctx context.Context, linksJSONL string, statsCSV *string) (Result, error) {
	snapshots, err := parseLinks(linksJSONL)
	if err != nil {
		return Result{}, err
	}
	names := make(map[string]bool, len(snapshots))
	for _, link := range snapshots {
		names[links.Normalize(link.Short)] = true
	}

	var result Result
	history := map[string][]bucket{}
	if statsCSV != nil {
		reader := csv.NewReader(strings.NewReader(*statsCSV))
		reader.FieldsPerRecord = 3
		for row := 1; ; row++ {
			fields, err := reader.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return Result{}, invalid("stats line %d: %v", row, err)
			}
			minute, minuteErr := strconv.ParseInt(fields[1], 10, 64)
			clicks, clicksErr := strconv.ParseInt(fields[2], 10, 64)
			if minuteErr != nil || clicksErr != nil || clicks < 0 {
				return Result{}, invalid("stats line %d: invalid timestamp or click count", row)
			}
			if !names[fields[0]] {
				result.SkippedStats++
				continue
			}
			at, err := moment(minute)
			if err != nil {
				return Result{}, err
			}
			history[fields[0]] = append(history[fields[0]], bucket{at, clicks})
		}
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		for _, link := range snapshots {
			key := links.Normalize(link.Short)
			inserted, err := db.Exec(ctx,
				"INSERT INTO links (key, short, long, created_at, updated_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (key) DO NOTHING",
				key, link.Short, link.Long, link.Created.UTC().Truncate(time.Second), link.LastEdit.UTC().Truncate(time.Second))
			if err != nil {
				return err
			}
			if changed, err := inserted.RowsAffected(); err != nil {
				return err
			} else if changed == 0 {
				result.Skipped++
				continue
			}
			result.Imported++

			buckets := history[key]
			if statsCSV == nil && link.Clicks > 0 {
				buckets = []bucket{{link.LastEdit.UTC().Truncate(time.Minute), link.Clicks}}
			}
			for _, b := range buckets {
				_, err := db.Exec(ctx,
					`INSERT INTO link_clicks (link_id, minute, clicks) SELECT id, ?, ? FROM links WHERE key = ?
					ON CONFLICT (link_id, minute) DO UPDATE SET clicks = clicks + excluded.clicks`,
					b.minute, b.clicks, key)
				if err != nil {
					return err
				}
			}
		}

		return nil
	})
	if err != nil {
		return Result{}, err
	}

	return result, nil
}

// parseLinks reads the links of a JSON-lines backup, checked the way they are when created.
func parseLinks(jsonl string) ([]links.Link, error) {
	var snapshots []links.Link
	names := map[string]bool{}
	decoder := json.NewDecoder(strings.NewReader(jsonl))
	for record := 1; ; record++ {
		var link links.Link
		err := decoder.Decode(&link)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, invalid("links record %d: %s", record, decodeProblem(jsonl, err))
		}
		if err := links.ValidateShort(link.Short); err != nil {
			return nil, invalid("links record %d: %v", record, err)
		}
		if err := links.ValidateDestination(link.Long); err != nil {
			return nil, invalid("links record %d: %v", record, err)
		}
		if link.Clicks < 0 {
			return nil, invalid("links record %d: clicks cannot be negative", record)
		}
		key := links.Normalize(link.Short)
		if names[key] {
			return nil, invalid("links record %d: duplicate normalized name %q", record, link.Short)
		}
		names[key] = true
		snapshots = append(snapshots, link)
	}

	return snapshots, nil
}

// decodeProblem words a record that is not JSON by where it stops being JSON.
func decodeProblem(jsonl string, err error) string {
	syntax, ok := errors.AsType[*json.SyntaxError](err)
	if !ok {
		return err.Error()
	}
	read := jsonl[:min(int(syntax.Offset), len(jsonl))]
	line := strings.Count(read, "\n") + 1
	column := len(read) - (strings.LastIndex(read, "\n") + 1)

	return fmt.Sprintf("invalid JSON at line %d column %d", line, column)
}

// The years a stored time can be read back from.
var earliest, latest = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

func moment(seconds int64) (time.Time, error) {
	if seconds < earliest.Unix() || seconds > latest.Unix() {
		return time.Time{}, fmt.Errorf("a visit at %d seconds is not a time the database can keep", seconds)
	}

	return time.Unix(seconds, 0).UTC(), nil
}
