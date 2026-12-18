// Package links serves the directory page and saves the changes made on it.
package links

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/links"
	"app/internal/settings"
)

// Index is the directory of links, with the editor, help and import over it. Which of
// those is open lives in the URL and is read by the page.
func Index(r *web.Request) *web.Response {
	return Page(r)
}

// Page renders the directory. An unknown short name shows it too, ready to create the name.
func Page(r *web.Request) *web.Response {
	all, err := links.List(r)
	if err != nil {
		return web.Fail(err)
	}
	own := settings.From(r)

	return inertia.Render("Links/Index", inertia.Props{
		"links":     all,
		"publicUrl": own.PublicURL,
		"readOnly":  own.ReadOnly,
	})
}

type NewLink struct {
	Short string `json:"short"`
	Long  string `json:"long"`
}

type EditLink struct {
	Long string `json:"long"`
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[NewLink]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := links.Create(r, form.Short, form.Long); err != nil {
		return Refused(err)
	}

	return web.Back()
}

func Update(r *web.Request) *web.Response {
	form, err := r.Bind[EditLink]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := links.Update(r, r.PathValue("short"), form.Long); err != nil {
		return Refused(err)
	}

	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	if err := links.Delete(r, r.PathValue("short")); err != nil {
		return Refused(err)
	}

	return web.Back()
}

// Refused answers a change the page made that failed: the editor shows a refused name or
// destination next to its field.
func Refused(err error) *web.Response {
	if invalid, ok := errors.AsType[*links.InvalidError](err); ok {
		return web.Invalid(invalid.Field, invalid.Message)
	}
	switch {
	case errors.Is(err, links.ErrConflict):
		return web.Invalid("short", err.Error())
	case errors.Is(err, links.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, links.ErrReadOnly):
		return web.Abortf(http.StatusMethodNotAllowed, "%s", err.Error())
	}

	return web.Fail(err)
}
