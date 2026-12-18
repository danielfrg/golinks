package mcp

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"app/internal/httpx"
	"app/internal/settings"
)

// Guard stands in front of /_/mcp, which has no authentication: it only answers on
// localhost and the hosts of GOLINKS_MCP_ALLOWED_HOSTS, never to a page of another site,
// and only to POST.
type Guard struct{}

func (Guard) Handle(r *web.Request, next web.Next) *web.Response {
	res := guarded(r, next)
	if res.Header.Get("Cache-Control") == "" {
		res.Header.Set("Cache-Control", "no-store")
	}

	return res
}

func guarded(r *web.Request, next web.Next) *web.Response {
	host, ok := RequestHost(r.Host)
	if !ok || !allowed(host, settings.From(r).MCPHosts) {
		return httpx.Text(http.StatusForbidden, "MCP host is not allowed")
	}
	if origins, sent := r.Header["Origin"]; sent && !ownOrigin(origins, r.Host) {
		return httpx.Text(http.StatusForbidden, "MCP origin is not allowed")
	}
	if r.Method != http.MethodPost {
		return httpx.Text(http.StatusMethodNotAllowed, "Use Streamable HTTP POST for MCP").WithHeader("Allow", "POST")
	}
	if r.ContentLength > MaxBody {
		return TooLarge()
	}

	return next(r)
}

// TooLarge answers a body over the limit.
func TooLarge() *web.Response {
	return httpx.Text(http.StatusRequestEntityTooLarge, fmt.Sprintf("request body exceeds %d bytes", MaxBody))
}

func allowed(host string, hosts []string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || slices.Contains(hosts, host)
}

// ownOrigin reports whether a request's Origin is this exact HTTP(S) origin and nothing
// more.
func ownOrigin(origins []string, authority string) bool {
	if len(origins) != 1 || strings.Contains(origins[0], "#") {
		return false
	}
	parsed, err := url.Parse(origins[0])
	if err != nil {
		return false
	}
	web := parsed.Scheme == "http" || parsed.Scheme == "https"

	return web && strings.EqualFold(parsed.Host, authority) && parsed.User == nil && parsed.Path == "" &&
		parsed.RawQuery == "" && !parsed.ForceQuery && parsed.Fragment == ""
}

// RequestHost gives the host of a request's authority, in lowercase, when the authority is
// well formed: a hostname or an IP address (IPv6 in brackets) with an optional port, and
// nothing else.
func RequestHost(authority string) (string, bool) {
	parsed, err := url.Parse("http://" + authority)
	if err != nil || parsed.Host != authority || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if !settings.ValidHost(host) {
		return "", false
	}
	if port := parsed.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return "", false
		}
	} else if strings.HasSuffix(authority, ":") {
		return "", false
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(authority, "[") {
		return "", false
	}

	return host, true
}
