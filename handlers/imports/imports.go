// Package imports imports a backup chosen on the page.
package imports

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	linkpages "app/handlers/links"
	"app/internal/backups"
	"app/internal/links"
	"app/internal/settings"
)

type NewImport struct {
	// Links is the JSON lines of Export links.
	Links string `json:"links"`
	// Stats is the CSV of Export history, if any.
	Stats *string `json:"stats"`
}

// Store imports the backup; the page shows the counts flashed as import.
func Store(r *web.Request) *web.Response {
	if settings.From(r).ReadOnly {
		return linkpages.Refused(links.ErrReadOnly)
	}
	form, err := r.Bind[NewImport]()
	if err != nil {
		return web.Fail(err)
	}

	result, err := backups.Import(r, form.Links, form.Stats)
	if errors.Is(err, backups.ErrInvalid) {
		return web.Invalid("links", err.Error())
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "import", result)

	return web.Back()
}
