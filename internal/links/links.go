package links

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/internal/settings"
)

// Link is a short link as every face shows it.
type Link struct {
	Short    string    `json:"short" db:"short"`
	Long     string    `json:"long" db:"long"`
	Created  time.Time `json:"created" db:"created_at"`
	LastEdit time.Time `json:"lastEdit" db:"updated_at"`
	Clicks   int64     `json:"clicks" db:"clicks"`
}

var (
	ErrNotFound = errors.New("Link not found")
	ErrConflict = errors.New("A link with that name already exists (case and hyphens are ignored)")
	ErrReadOnly = errors.New("Golinks is read-only")
)

// InvalidError is a name or a destination that the rules refuse, with the sentence the
// person who typed it is shown.
type InvalidError struct {
	// Field is what was refused: "short" for the name, "long" for the destination.
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return e.Message }

const selectLinks = `SELECT l.short, l.long, l.created_at, l.updated_at,
	COALESCE((SELECT SUM(c.clicks) FROM link_clicks c WHERE c.link_id = l.id), 0) AS clicks
	FROM links l`

// List gives every link, by name ignoring case.
func List(ctx context.Context) ([]Link, error) {
	found, err := db.Select[Link](ctx, selectLinks+" ORDER BY l.short COLLATE NOCASE, l.short")
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = []Link{}
	}

	return found, nil
}

// Get gives the link with this name; case and hyphens are ignored.
func Get(ctx context.Context, short string) (Link, error) {
	found, err := db.Select[Link](ctx, selectLinks+" WHERE l.key = ?", Normalize(short))
	if err != nil {
		return Link{}, err
	}
	if len(found) == 0 {
		return Link{}, ErrNotFound
	}

	return found[0], nil
}

// Create makes a link, unless one with the same normalized name exists.
func Create(ctx context.Context, short, long string) (Link, error) {
	if settings.From(ctx).ReadOnly {
		return Link{}, ErrReadOnly
	}
	if err := ValidateShort(short); err != nil {
		return Link{}, &InvalidError{Field: "short", Message: err.Error()}
	}
	if err := ValidateDestination(long); err != nil {
		return Link{}, &InvalidError{Field: "long", Message: err.Error()}
	}

	now := Now(ctx)
	inserted, err := db.Exec(ctx,
		"INSERT INTO links (key, short, long, created_at, updated_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (key) DO NOTHING",
		Normalize(short), short, long, now, now)
	if err != nil {
		return Link{}, err
	}
	if changed, err := inserted.RowsAffected(); err != nil {
		return Link{}, err
	} else if changed == 0 {
		return Link{}, ErrConflict
	}

	return Get(ctx, short)
}

// Update replaces a link's destination. Its name and creation time stay.
func Update(ctx context.Context, short, long string) (Link, error) {
	if settings.From(ctx).ReadOnly {
		return Link{}, ErrReadOnly
	}
	if err := ValidateDestination(long); err != nil {
		return Link{}, &InvalidError{Field: "long", Message: err.Error()}
	}

	updated, err := db.Exec(ctx, "UPDATE links SET long = ?, updated_at = ? WHERE key = ?", long, Now(ctx), Normalize(short))
	if err != nil {
		return Link{}, err
	}
	if changed, err := updated.RowsAffected(); err != nil {
		return Link{}, err
	} else if changed == 0 {
		return Link{}, ErrNotFound
	}

	return Get(ctx, short)
}

// Delete removes a link and its visit history.
func Delete(ctx context.Context, short string) error {
	if settings.From(ctx).ReadOnly {
		return ErrReadOnly
	}

	deleted, err := db.Exec(ctx, "DELETE FROM links WHERE key = ?", Normalize(short))
	if err != nil {
		return err
	}
	if changed, err := deleted.RowsAffected(); err != nil {
		return err
	} else if changed == 0 {
		return ErrNotFound
	}

	return nil
}

// RecordClick counts a visit in the minute it happened.
func RecordClick(ctx context.Context, short string, at time.Time) error {
	_, err := db.Exec(ctx,
		`INSERT INTO link_clicks (link_id, minute, clicks) SELECT id, ?, 1 FROM links WHERE key = ?
		ON CONFLICT (link_id, minute) DO UPDATE SET clicks = clicks + 1`,
		at.UTC().Truncate(time.Minute), Normalize(short))

	return err
}

// Visited gives the link a visit to short means: the name itself, or, when there is none,
// the name without the punctuation a sentence may leave after it (go/wiki. is go/wiki).
func Visited(ctx context.Context, short string) (Link, error) {
	link, err := Get(ctx, short)
	if errors.Is(err, ErrNotFound) {
		if trimmed := strings.TrimRight(short, ".,()[]{}"); trimmed != short {
			return Get(ctx, trimmed)
		}
	}

	return link, err
}

// Resolve says where a link would redirect, without visiting it.
func Resolve(ctx context.Context, short, path string, query url.Values) (string, error) {
	link, err := Visited(ctx, short)
	if err != nil {
		return "", err
	}

	return Destination(ctx, link.Long, path, query)
}

// Destination expands long with the rest of a visit's path and its query string, as of now.
func Destination(ctx context.Context, long, path string, query url.Values) (string, error) {
	expanded, err := Expand(long, Environment{Path: path, Query: query, Now: date.Now(ctx)})
	if err != nil {
		return "", &InvalidError{Field: "long", Message: err.Error()}
	}

	return expanded.String(), nil
}

// PublicURL is the address a short link is shown and shared as.
func PublicURL(ctx context.Context, short string) string {
	return strings.TrimRight(settings.From(ctx).PublicURL, "/") + "/" + url.PathEscape(short)
}

// Now is the current time to the second, which is what a link keeps.
func Now(ctx context.Context) time.Time {
	return date.Now(ctx).UTC().Truncate(time.Second)
}
