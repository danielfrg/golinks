// Package imports imports a backup sent to /_/api as the text of its files.
package imports

import (
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/web"

	"app/internal/backups"
	"app/internal/httpapi"
)

func Store(r *web.Request) *web.Response {
	body, refused := httpapi.Body(r, httpapi.Field{Name: "links", Required: true}, httpapi.Field{Name: "stats"})
	if refused != nil {
		return refused
	}
	result, err := backups.Import(r, body.Text("links"), body["stats"])
	if errors.Is(err, backups.ErrInvalid) {
		return httpapi.Problem(http.StatusUnprocessableEntity, err.Error())
	}
	if err != nil {
		r.Report(fmt.Errorf("import: %w", err))

		return httpapi.Problem(http.StatusInternalServerError, "Could not access links. Try again.")
	}

	return httpapi.OK(http.StatusOK, result)
}
