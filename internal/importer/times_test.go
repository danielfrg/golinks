package importer

import (
	"testing"
	"time"
)

func TestOldTimesAreReadInEveryShapeTheyWereWritten(t *testing.T) {
	want := time.Date(2026, 12, 15, 18, 21, 44, 0, time.UTC)
	for _, text := range []string{
		"2026-12-15T18:21:44+00:00",
		"2026-12-15T18:21:44Z",
		"2026-12-15T18:21:44.633912+00:00",
		"2026-12-15T20:21:44+02:00",
		"2026-12-15T18:21:44",
		"2026-12-15 18:21:44",
		"2026-12-15 18:21:44.5",
		"2026-12-15 18:21:44+00:00",
		" 2026-12-15T18:21:44Z ",
	} {
		got, err := parseTime(text)
		if err != nil || !got.Equal(want) || got.Location() != time.UTC {
			t.Errorf("parseTime(%q) = %v, %v; want %v", text, got, err, want)
		}
	}

	if got, err := parseTime("0001-01-01T00:00:00+00:00"); err != nil || !got.IsZero() {
		t.Errorf("the year 1 = %v, %v", got, err)
	}
	for _, text := range []string{"", "yesterday", "1760000000", "2026-12-15"} {
		if got, err := parseTime(text); err == nil {
			t.Errorf("parseTime(%q) = %v, want an error", text, got)
		}
	}
}
