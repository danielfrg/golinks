package links

import (
	"bytes"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"text/template"
	"time"
	"unicode"
)

// MaxDestination is the largest destination, before and after expansion.
const MaxDestination = 64 * 1024

var errTooLarge = errors.New("Destination exceeds 64 KiB")

// Environment is what a destination expands with: the path after the short name, the time,
// and the visit's query string.
type Environment struct {
	Path  string
	Now   time.Time
	Query url.Values
}

var helpers = template.FuncMap{
	"PathEscape":  url.PathEscape,
	"QueryEscape": url.QueryEscape,
	"TrimPrefix":  strings.TrimPrefix,
	"TrimSuffix":  strings.TrimSuffix,
	"ToLower":     strings.ToLower,
	"ToUpper":     strings.ToUpper,
	"Match": func(pattern, s string) bool {
		matched, _ := regexp.MatchString(pattern, s)

		return matched
	},
}

// ValidateDestination accepts an HTTP(S) or relative URL, or a Go template that may expand
// to one.
func ValidateDestination(destination string) error {
	if strings.TrimSpace(destination) == "" {
		return errors.New("Enter a destination")
	}
	if hasControls(destination) {
		return errors.New("Destination cannot contain control characters")
	}
	if _, err := parse(destination); err != nil {
		return errors.New("Invalid Go template: " + err.Error())
	}
	if strings.Contains(destination, "{{") {
		return nil
	}
	_, err := destinationURL(destination)

	return err
}

// Expand gives the URL a visit redirects to. A destination without a template gets the rest
// of the path appended; the visit's query string is added to the destination's.
func Expand(destination string, env Environment) (*url.URL, error) {
	if err := ValidateDestination(destination); err != nil {
		return nil, err
	}
	if !strings.Contains(destination, "{{") {
		if strings.HasSuffix(destination, "/") {
			destination += "{{.Path}}"
		} else {
			destination += "{{with .Path}}/{{.}}{{end}}"
		}
	}
	tmpl, err := parse(destination)
	if err != nil {
		return nil, err
	}

	var out boundedBuffer
	env.Now = env.Now.UTC()
	if err := tmpl.Execute(&out, env); err != nil {
		return nil, errors.New("Could not expand destination: " + err.Error())
	}
	expanded, err := destinationURL(out.String())
	if err != nil {
		return nil, err
	}

	if len(env.Query) > 0 {
		query, err := url.ParseQuery(expanded.RawQuery)
		if err != nil {
			return nil, errors.New("Destination has an invalid query string")
		}
		for key, values := range env.Query {
			for _, value := range values {
				query.Add(key, value)
			}
		}
		expanded.RawQuery = query.Encode()
	}
	if len(expanded.String()) > MaxDestination {
		return nil, errTooLarge
	}

	return expanded, nil
}

func parse(destination string) (*template.Template, error) {
	return template.New("destination").Funcs(helpers).Parse(destination)
}

// boundedBuffer stops a template that would write more than a destination may hold.
type boundedBuffer struct{ bytes.Buffer }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > MaxDestination {
		return 0, errTooLarge
	}

	return b.Buffer.Write(p)
}

func hasControls(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

func destinationURL(s string) (*url.URL, error) {
	if hasControls(s) {
		return nil, errors.New("Destination cannot contain control characters")
	}
	parsed, err := url.Parse(s)
	if err != nil {
		return nil, errors.New("Destination is not a valid URL")
	}
	web := parsed.Scheme == "http" || parsed.Scheme == "https"
	if parsed.Scheme != "" && !web {
		return nil, errors.New("Destination must use HTTP, HTTPS or a relative URL")
	}
	if web && parsed.Host == "" {
		return nil, errors.New("Destination must include a hostname")
	}
	if s == "" {
		return nil, errors.New("Destination expanded to an empty URL")
	}

	return parsed, nil
}
