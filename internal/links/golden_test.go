package links

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"
)

// Every case of the fixture was produced by the first Go version of this app: its Expand,
// ValidateDestination, ValidateShort and Normalize, and Go's net/url and time. Existing
// destinations must keep expanding to exactly the same URLs.
type golden struct {
	Expand []struct {
		Template      string  `json:"template"`
		Path          string  `json:"path"`
		Query         string  `json:"query"`
		Now           int64   `json:"now"`
		ValidateError *string `json:"validate_error"`
		URL           *string `json:"url"`
		Error         *string `json:"error"`
	} `json:"expand"`
	URLs []struct {
		Raw    string  `json:"raw"`
		Error  *string `json:"error"`
		String string  `json:"string"`
	} `json:"urls"`
	Queries []struct {
		Raw     string  `json:"raw"`
		Error   *string `json:"error"`
		Encoded string  `json:"encoded"`
	} `json:"queries"`
	Escapes []struct {
		Raw   string `json:"raw"`
		Path  string `json:"path"`
		Query string `json:"query"`
	} `json:"escapes"`
	Times []struct {
		Layout string `json:"layout"`
		Now    int64  `json:"now"`
		Out    string `json:"out"`
	} `json:"times"`
	Shorts []struct {
		Short      string  `json:"short"`
		Normalized string  `json:"normalized"`
		Error      *string `json:"error"`
	} `json:"shorts"`
}

func fixture(t *testing.T) golden {
	t.Helper()
	raw, err := os.ReadFile("../../tests/fixtures/go-links.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases golden
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}

	return cases
}

func text(s *string) string {
	if s == nil {
		return "<nil>"
	}

	return *s
}

func message(err error) string {
	if err == nil {
		return "<nil>"
	}

	return err.Error()
}

func TestExpansionsMatchTheFixture(t *testing.T) {
	cases := fixture(t).Expand
	if len(cases) < 8000 {
		t.Fatalf("the fixture has %d expansions", len(cases))
	}
	failed := 0
	for _, c := range cases {
		gotValidate := message(ValidateDestination(c.Template))

		gotURL, gotError := "<nil>", "<nil>"
		query, err := url.ParseQuery(c.Query)
		if err != nil {
			gotError = "query: " + err.Error()
		} else if expanded, err := Expand(c.Template, Environment{Path: c.Path, Query: query, Now: time.Unix(c.Now, 0)}); err != nil {
			gotError = err.Error()
		} else {
			gotURL = expanded.String()
		}

		got := fmt.Sprintf("validate=%s url=%s error=%s", gotValidate, gotURL, gotError)
		want := fmt.Sprintf("validate=%s url=%s error=%s", text(c.ValidateError), text(c.URL), text(c.Error))
		if got != want {
			if failed++; failed <= 20 {
				t.Errorf("%q path=%q query=%q\n got  %s\n want %s", c.Template, c.Path, c.Query, got, want)
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d expansions differ", failed, len(cases))
	}
}

func TestURLsPrintAsInTheFixture(t *testing.T) {
	for _, c := range fixture(t).URLs {
		parsed, err := url.Parse(c.Raw)
		if (err != nil) != (c.Error != nil) {
			t.Errorf("%q: err = %v, want %s", c.Raw, err, text(c.Error))
			continue
		}
		if err == nil && parsed.String() != c.String {
			t.Errorf("%q prints as %q, want %q", c.Raw, parsed.String(), c.String)
		}
	}
}

func TestQueryStringsParseAndEncodeAsInTheFixture(t *testing.T) {
	for _, c := range fixture(t).Queries {
		values, err := url.ParseQuery(c.Raw)
		if (err != nil) != (c.Error != nil) {
			t.Errorf("%q: err = %v, want %s", c.Raw, err, text(c.Error))
		}
		if got := values.Encode(); got != c.Encoded {
			t.Errorf("%q encodes as %q, want %q", c.Raw, got, c.Encoded)
		}
	}
}

func TestEscapesMatchTheFixture(t *testing.T) {
	for _, c := range fixture(t).Escapes {
		if got := url.PathEscape(c.Raw); got != c.Path {
			t.Errorf("PathEscape(%q) = %q, want %q", c.Raw, got, c.Path)
		}
		if got := url.QueryEscape(c.Raw); got != c.Query {
			t.Errorf("QueryEscape(%q) = %q, want %q", c.Raw, got, c.Query)
		}
	}
}

func TestTimeLayoutsMatchTheFixture(t *testing.T) {
	for _, c := range fixture(t).Times {
		if got := time.Unix(c.Now, 0).UTC().Format(c.Layout); got != c.Out {
			t.Errorf("%q at %d = %q, want %q", c.Layout, c.Now, got, c.Out)
		}
	}
}

func TestShortNamesMatchTheFixture(t *testing.T) {
	for _, c := range fixture(t).Shorts {
		if got := Normalize(c.Short); got != c.Normalized {
			t.Errorf("Normalize(%q) = %q, want %q", c.Short, got, c.Normalized)
		}
		if got := message(ValidateShort(c.Short)); got != text(c.Error) {
			t.Errorf("ValidateShort(%q) = %s, want %s", c.Short, got, text(c.Error))
		}
	}
}
