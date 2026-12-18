// Package links holds the rules of short links and the operations every face shares: the
// page, /_/api, MCP and the redirects. Nothing here knows about HTTP.
package links

import (
	"errors"
	"regexp"
	"strings"
)

var shortPattern = regexp.MustCompile(`^\w[\w\-\.]*$`)

// Normalize gives the stored key of a short name: lowercase, without hyphens. Meeting-Notes
// and meetingnotes are the same link.
func Normalize(short string) string {
	return strings.ReplaceAll(strings.ToLower(short), "-", "")
}

// ValidateShort accepts letters, numbers, underscores, hyphens and periods, starting with a
// letter, number or underscore. The name _ alone is where the internal routes live.
func ValidateShort(short string) error {
	if Normalize(short) == "_" {
		return errors.New("The name _ is reserved for internal routes")
	}
	if !shortPattern.MatchString(short) {
		return errors.New("Use letters, numbers, underscores, hyphens or periods; start with a letter, number or underscore")
	}

	return nil
}
