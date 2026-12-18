package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/web"

	"app/internal/httpx"
	"app/internal/settings"
)

// Guard stands in front of changes through /_/api, which has no authentication: a page of
// another site cannot send its header, its origin must be this host, and the body must be
// JSON of a size the route takes.
type Guard struct{}

func (Guard) Handle(r *web.Request, next web.Next) *web.Response {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return next(r)
	}

	if settings.From(r).ReadOnly && r.URL.Path != "/_/api/resolve" {
		return httpx.Text(http.StatusMethodNotAllowed, "Golinks is read-only")
	}
	if r.Header.Get("X-Golink") != "1" {
		return httpx.Text(http.StatusForbidden, "X-Golink header is required")
	}
	if origins, sent := r.Header["Origin"]; sent && !sameHost(origins[0], r.Host) {
		return httpx.Text(http.StatusForbidden, "Origin does not match the request host")
	}
	if !IsJSON(r.Header.Get("Content-Type")) {
		return httpx.Text(http.StatusUnsupportedMediaType, "Use application/json")
	}
	if limit, _ := Limit(r.URL.Path); r.ContentLength > int64(limit) {
		return TooLarge(r.URL.Path)
	}

	return next(r)
}

// IsJSON reports whether a Content-Type is JSON, with any parameters.
func IsJSON(contentType string) bool {
	media, _, _ := strings.Cut(contentType, ";")

	return strings.EqualFold(strings.TrimSpace(media), "application/json")
}

// sameHost reports whether origin is an HTTP(S) origin of exactly the request's host.
func sameHost(origin, host string) bool {
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	web := parsed.Scheme == "http" || parsed.Scheme == "https"

	return web && parsed.Host == host && parsed.User == nil && parsed.RawQuery == "" &&
		parsed.Fragment == "" && (parsed.Path == "" || parsed.Path == "/")
}
