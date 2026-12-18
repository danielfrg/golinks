package backups_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/internal/backups"
	"app/internal/links"
	"app/tests"
)

const sample = `{"short":"Meeting-Notes","long":"https://host/","created":"2022-06-03T22:15:29Z","lastEdit":"2022-06-04T22:15:29Z","clicks":7}`

func export(t *testing.T, ctx context.Context) (snapshot, stats string) {
	t.Helper()
	var jsonl, csv bytes.Buffer
	if err := backups.Export(ctx, &jsonl); err != nil {
		t.Fatal(err)
	}
	if err := backups.ExportStats(ctx, &csv); err != nil {
		t.Fatal(err)
	}

	return jsonl.String(), csv.String()
}

func clear(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := db.Exec(ctx, "DELETE FROM links"); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotsRoundTripAndImportOnce(t *testing.T) {
	ctx := tests.New(t).Context()
	stats := "meetingnotes,1654294500,3\nmeetingnotes,1654294560,5\n"

	result, err := backups.Import(ctx, sample, &stats)
	if err != nil || result.Imported != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	link, err := links.Get(ctx, "meetingnotes")
	if err != nil || link.Clicks != 8 || link.Created.Unix() != 1_654_294_529 {
		t.Fatalf("link = %+v, %v", link, err)
	}

	result, err = backups.Import(ctx, sample, &stats)
	if err != nil || result.Skipped != 1 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if again, _ := links.Get(ctx, "meetingnotes"); again.Clicks != 8 {
		t.Errorf("a repeated import counted clicks again: %d", again.Clicks)
	}

	snapshot, csv := export(t, ctx)
	if csv != stats {
		t.Errorf("history = %q, want %q", csv, stats)
	}
	clear(t, ctx)
	if _, err := backups.Import(ctx, snapshot, &csv); err != nil {
		t.Fatal(err)
	}
	if restored, err := links.Get(ctx, link.Short); err != nil || restored != link {
		t.Errorf("restored %+v, %v; want %+v", restored, err, link)
	}

	updated, err := links.Update(ctx, link.Short, "https://new/")
	if err != nil || !updated.Created.Equal(link.Created) {
		t.Errorf("updated = %+v, %v", updated, err)
	}
}

func TestExportsHoldOnlyLinkFields(t *testing.T) {
	ctx := tests.New(t).Context()
	if _, err := links.Create(ctx, "wiki", "https://example.org/"); err != nil {
		t.Fatal(err)
	}

	snapshot, _ := export(t, ctx)
	var record map[string]any
	if err := json.Unmarshal([]byte(snapshot), &record); err != nil {
		t.Fatal(err)
	}
	if len(record) != 5 {
		t.Errorf("fields = %v, want five", record)
	}
	for _, field := range []string{"short", "long", "created", "lastEdit", "clicks"} {
		if _, ok := record[field]; !ok {
			t.Errorf("missing %s in %s", field, snapshot)
		}
	}
	if !strings.HasSuffix(snapshot, "\n") {
		t.Error("a record ends with a newline")
	}
}

func TestExportsAreWrittenTheWayTheyAlwaysWere(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC))
	ctx := client.Context()
	for short, long := range map[string]string{
		"b-side": "https://host/?a=1&b=<x>",
		"Alpha":  "https://host/\u00e9\u2028",
	} {
		if _, err := links.Create(ctx, short, long); err != nil {
			t.Fatal(err)
		}
	}
	for _, second := range []int64{1_760_000_040, 1_760_000_099, 1_760_000_100} {
		if err := links.RecordClick(ctx, "bside", time.Unix(second, 0)); err != nil {
			t.Fatal(err)
		}
	}
	if err := links.RecordClick(ctx, "alpha", time.Unix(1_760_000_100, 0)); err != nil {
		t.Fatal(err)
	}

	snapshot, stats := export(t, ctx)

	wantSnapshot := `{"short":"Alpha","long":"https://host/é\u2028","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":1}
{"short":"b-side","long":"https://host/?a=1\u0026b=\u003cx\u003e","created":"2026-10-13T00:00:00Z","lastEdit":"2026-10-13T00:00:00Z","clicks":3}
`
	if snapshot != wantSnapshot {
		t.Errorf("links:\n%s\nwant:\n%s", snapshot, wantSnapshot)
	}
	if want := "bside,1760000040,2\nalpha,1760000100,1\nbside,1760000100,1\n"; stats != want {
		t.Errorf("history = %q, want %q", stats, want)
	}
}

func TestLinksOnlyBackupsKeepClickCounts(t *testing.T) {
	ctx := tests.New(t).Context()
	if _, err := backups.Import(ctx, sample, nil); err != nil {
		t.Fatal(err)
	}
	snapshot, stats := export(t, ctx)
	// Without history, the clicks are one bucket in the minute of the last edit.
	if want := "meetingnotes,1654380900,7\n"; stats != want {
		t.Errorf("history = %q, want %q", stats, want)
	}
	expected, _ := links.Get(ctx, "meetingnotes")
	clear(t, ctx)

	if _, err := backups.Import(ctx, snapshot, nil); err != nil {
		t.Fatal(err)
	}
	if restored, err := links.Get(ctx, "meetingnotes"); err != nil || restored != expected {
		t.Errorf("restored %+v, %v; want %+v", restored, err, expected)
	}
	result, err := backups.Import(ctx, snapshot, nil)
	if want := (backups.Result{Skipped: 1}); err != nil || result != want {
		t.Errorf("result = %+v, %v; want %+v", result, err, want)
	}
	if again, _ := links.Get(ctx, "meetingnotes"); again.Clicks != expected.Clicks {
		t.Errorf("a repeated import duplicated clicks: %d", again.Clicks)
	}
}

func TestInvalidBackupsImportNothing(t *testing.T) {
	ctx := tests.New(t).Context()
	cases := []struct {
		name, links string
		stats       *string
		want        string
	}{
		{"a record that is not JSON", sample + "\n{broken", nil, "Invalid backup: links record 2: invalid JSON at line 2 column 2"},
		{"a record cut short", sample + "\n" + `{"short":"x"`, nil, "Invalid backup: links record 2: unexpected EOF"},
		{"the same name twice", sample + "\n" + strings.Replace(sample, "Meeting-Notes", "meetingnotes", 1), nil, `Invalid backup: links record 2: duplicate normalized name "meetingnotes"`},
		{"a destination that is refused", strings.Replace(sample, "https://host/", "javascript:alert(1)", 1), nil, "Invalid backup: links record 1: Destination must use HTTP, HTTPS or a relative URL"},
		{"a name that is refused", strings.Replace(sample, "Meeting-Notes", "a b", 1), nil, "Invalid backup: links record 1: Use letters, numbers, underscores, hyphens or periods; start with a letter, number or underscore"},
		{"no name at all", "null", nil, "Invalid backup: links record 1: Use letters, numbers, underscores, hyphens or periods; start with a letter, number or underscore"},
		{"negative clicks", strings.Replace(sample, "7", "-7", 1), nil, "Invalid backup: links record 1: clicks cannot be negative"},
		{"a name that is not text", `{"short":5}`, nil, "Invalid backup: links record 1: json: cannot unmarshal number into Go struct field Link.short of type string"},
		{"a record that is not an object", `[1]`, nil, "Invalid backup: links record 1: json: cannot unmarshal array into Go value of type links.Link"},
		{"history that is not a number", sample, new("meetingnotes,not-a-number,4"), "Invalid backup: stats line 1: invalid timestamp or click count"},
		{"history with negative clicks", sample, new("meetingnotes,60,-4"), "Invalid backup: stats line 1: invalid timestamp or click count"},
		{"history with a field missing", sample, new("meetingnotes,60,1\nmeetingnotes,120\n"), "Invalid backup: stats line 2: record on line 2: wrong number of fields"},
		{"history of a link that is absent, still checked", sample, new("deleted,not-a-time,7\n"), "Invalid backup: stats line 1: invalid timestamp or click count"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := backups.Import(ctx, c.links, c.stats)
			if !errors.Is(err, backups.ErrInvalid) || err.Error() != c.want {
				t.Errorf("err = %v\nwant %s", err, c.want)
			}
			if all, _ := links.List(ctx); len(all) != 0 {
				t.Errorf("an invalid backup wrote %d links", len(all))
			}
		})
	}

	if _, err := backups.Import(ctx, sample, nil); err != nil {
		t.Fatal(err)
	}
	if link, _ := links.Get(ctx, "meetingnotes"); link.Clicks != 7 {
		t.Errorf("clicks = %d, want 7", link.Clicks)
	}
}

func TestABackupIsReadTheWayItAlwaysWas(t *testing.T) {
	ctx := tests.New(t).Context()
	backup := `{"Short":"mini","LONG":"https://h/","extra":1}

{"short":"off","long":"https://h/","created":"2026-10-13T02:00:00.5+02:00","lastEdit":"2026-10-13T02:00:59+02:00","clicks":3}`

	result, err := backups.Import(ctx, backup, nil)
	if want := (backups.Result{Imported: 2}); err != nil || result != want {
		t.Fatalf("result = %+v, %v; want %+v", result, err, want)
	}

	// A record without times was made in the year 1, and a time keeps whole seconds in UTC.
	mini, _ := links.Get(ctx, "mini")
	if mini.Long != "https://h/" || !mini.Created.Equal(time.Time{}) || mini.Clicks != 0 {
		t.Errorf("mini = %+v", mini)
	}
	off, _ := links.Get(ctx, "off")
	if !off.Created.Equal(time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)) || !off.LastEdit.Equal(time.Date(2026, 10, 13, 0, 0, 59, 0, time.UTC)) {
		t.Errorf("off = %+v", off)
	}
	if _, stats := export(t, ctx); stats != "off,1791849600,3\n" {
		t.Errorf("history = %q", stats)
	}
}

func TestLargeDestinationsRoundTrip(t *testing.T) {
	ctx := tests.New(t).Context()
	destination := "https://host.test/?q=" + strings.Repeat("&", 40000)
	if _, err := links.Create(ctx, "large", destination); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := export(t, ctx)
	if !strings.Contains(snapshot, `\u0026`) {
		t.Error("an export escapes & the way it always has")
	}
	clear(t, ctx)

	if _, err := backups.Import(ctx, snapshot, nil); err != nil {
		t.Fatal(err)
	}
	if link, _ := links.Get(ctx, "large"); link.Long != destination {
		t.Error("the destination changed on the way")
	}
}

func TestHistoryOfAbsentLinksIsSkipped(t *testing.T) {
	ctx := tests.New(t).Context()
	stats := "meetingnotes,1654294500,3\nmeetingnotes,1654294500,2\ndeleted,1654294500,7\n"

	result, err := backups.Import(ctx, sample, &stats)
	if want := (backups.Result{Imported: 1, SkippedStats: 1}); err != nil || result != want {
		t.Fatalf("result = %+v, %v; want %+v", result, err, want)
	}
	if link, _ := links.Get(ctx, "meetingnotes"); link.Clicks != 5 {
		t.Errorf("clicks = %d, want the two rows of one minute added up", link.Clicks)
	}
}

func TestAVisitOutsideTheYearsADatabaseKeepsIsRefused(t *testing.T) {
	ctx := tests.New(t).Context()

	_, err := backups.Import(ctx, sample, new("meetingnotes,999999999999999,1\n"))
	if err == nil || errors.Is(err, backups.ErrInvalid) {
		t.Errorf("err = %v, want a failure that is not the backup's wording", err)
	}
	if all, _ := links.List(ctx); len(all) != 0 {
		t.Error("the import wrote links")
	}
}
