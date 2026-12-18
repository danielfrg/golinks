// Package redirects serves the short links. Every path that is not the page or under /_/ is
// one: /name redirects to the link's destination, with the rest of the path and the query
// string expanded into it.
package redirects

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/web"

	linkpages "app/handlers/links"
	"app/internal/httpx"
	"app/internal/links"
)

func Show(r *web.Request) *web.Response {
	path := sent(r)
	if path == "/_" || strings.HasPrefix(path, "/_/") {
		return httpx.NotFound()
	}
	short, remainder, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if details, ok := strings.CutSuffix(short, "+"); ok {
		return httpx.Found("/_/detail/" + details)
	}

	link, err := links.Visited(r, short)
	if errors.Is(err, links.ErrNotFound) {
		if !httpx.AcceptsHTML(r) {
			return httpx.NotFound()
		}

		// An unknown name shows the page, ready to create it, with the page's own referrer.
		return linkpages.Page(r).WithStatus(http.StatusNotFound).WithHeader("Referrer-Policy", "same-origin")
	}
	if err != nil {
		r.Report(fmt.Errorf("resolve link: %w", err))

		return httpx.Text(http.StatusInternalServerError, "Could not resolve link. Try again.")
	}

	destination, err := links.Destination(r, link.Long, remainder, r.URL.Query())
	if err != nil {
		return httpx.Text(http.StatusUnprocessableEntity, err.Error())
	}
	if r.Method == http.MethodGet {
		if err := links.RecordClick(r, link.Short, links.Now(r)); err != nil {
			r.Report(fmt.Errorf("record click: %w", err))
		}
	}

	return httpx.Found(destination).WithHeader("Cache-Control", "no-store")
}

// sent is the path as the visitor sent it. The framework routes /name/ as /name, but the
// rest of a short link's path belongs to its destination, final slash included.
func sent(r *web.Request) string {
	target, err := url.ParseRequestURI(r.RequestURI)
	if err != nil {
		return r.URL.Path
	}

	return target.Path
}
