// Package httpx holds the app's own HTTP pieces: the plain answers of the routes outside the
// page, the referrer policies, and the shape of errors.
package httpx

import (
	"html"
	"net/http"
	"strings"

	"go.laravel.com/web"
)

// Text is a plain-text answer with a status: the message and a newline, never sniffed.
func Text(status int, message string) *web.Response {
	return web.Text(message+"\n").
		WithStatus(status).
		WithHeader("Content-Type", "text/plain; charset=utf-8").
		WithHeader("X-Content-Type-Options", "nosniff")
}

// NotFound is what a path that is nothing answers.
func NotFound() *web.Response {
	return Text(http.StatusNotFound, "404 page not found")
}

// Found is a 302 to location, exactly as given, with no body.
func Found(location string) *web.Response {
	res := web.Text("").WithStatus(http.StatusFound)
	res.Header.Del("Content-Type")
	res.Header.Set("Location", location)

	return res
}

// Redirect is a 302 with a short HTML body that links to the page, for a person whose
// browser does not follow it.
func Redirect(location string) *web.Response {
	res := web.HTML("<a href=\"" + html.EscapeString(location) + "\">Found</a>.\n\n").WithStatus(http.StatusFound)
	res.Header.Set("Content-Type", "text/html; charset=utf-8")
	res.Header.Set("Location", location)

	return res
}

// AcceptsHTML reports whether the request comes from something that shows pages.
func AcceptsHTML(r *web.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
}
