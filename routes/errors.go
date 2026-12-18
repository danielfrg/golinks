package routes

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/internal/httpapi"
	"app/internal/httpx"
	mcpserver "app/internal/mcp"
)

// The page's own routes, whose errors the page shows.
var pageRoutes = []string{"/_/links", "/_/imports"}

// RenderError gives the errors outside the page the shapes they have always had: plain text
// for the redirects and the routes under /_/. A nil answer leaves the error to the framework.
func RenderError(r *web.Request, err error) *web.Response {
	path, status := r.URL.Path, web.StatusOf(err)
	if isPage(r) {
		return nil
	}

	if path == "/_" || strings.HasPrefix(path, "/_/") {
		switch {
		case status == http.StatusRequestEntityTooLarge && path == "/_/mcp":
			return mcpserver.TooLarge().WithHeader("Cache-Control", "no-store")
		case status == http.StatusRequestEntityTooLarge && strings.HasPrefix(path, "/_/api/"):
			return httpapi.TooLarge(path)
		case status == http.StatusNotFound:
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				return httpx.NotFound()
			}

			// A path under /_/ that is nothing would only ever be read.
			return httpx.NotFound().WithHeader("Allow", "GET,HEAD")
		case status == http.StatusMethodNotAllowed:
			res := httpx.Text(status, "Method Not Allowed")
			if refused, ok := errors.AsType[*web.Error](err); ok && refused.Header.Get("Allow") != "" {
				res.Header.Set("Allow", refused.Header.Get("Allow"))
			}

			return res
		}

		return nil
	}

	// Every other path is a short link, which answers only GET and HEAD.
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	if !reads && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
		return httpx.Text(http.StatusMethodNotAllowed, "Method not allowed").WithHeader("Allow", "GET, HEAD")
	}

	return nil
}

func isPage(r *web.Request) bool {
	if r.URL.Path == "/" && r.Method == http.MethodGet {
		return true
	}

	return slices.ContainsFunc(pageRoutes, func(route string) bool {
		return r.URL.Path == route || strings.HasPrefix(r.URL.Path, route+"/")
	})
}
