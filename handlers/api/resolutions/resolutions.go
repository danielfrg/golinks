// Package resolutions previews where a destination would redirect.
package resolutions

import (
	"net/http"
	"net/url"

	"go.laravel.com/web"

	"app/internal/httpapi"
	"app/internal/links"
)

// Store expands a destination without saving or visiting anything.
func Store(r *web.Request) *web.Response {
	body, refused := httpapi.Body(r,
		httpapi.Field{Name: "long", Required: true},
		httpapi.Field{Name: "path", Required: true},
		httpapi.Field{Name: "query", Required: true},
	)
	if refused != nil {
		return refused
	}
	query, err := url.ParseQuery(body.Text("query"))
	if err != nil {
		return httpapi.Problem(http.StatusUnprocessableEntity, "Query string is invalid")
	}
	destination, err := links.Destination(r, body.Text("long"), body.Text("path"), query)
	if err != nil {
		return httpapi.Problem(http.StatusUnprocessableEntity, err.Error())
	}

	return httpapi.OK(http.StatusOK, struct {
		URL string `json:"url"`
	}{destination})
}
