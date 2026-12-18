// Package links is the links resource of /_/api.
package links

import (
	"net/http"

	"go.laravel.com/web"

	"app/internal/httpapi"
	"app/internal/links"
)

func Index(r *web.Request) *web.Response {
	all, err := links.List(r)
	if err != nil {
		return httpapi.Failure(r, err)
	}

	return httpapi.OK(http.StatusOK, struct {
		Links []links.Link `json:"links"`
	}{all})
}

func Show(r *web.Request) *web.Response {
	link, err := links.Get(r, r.PathValue("short"))
	if err != nil {
		return httpapi.Failure(r, err)
	}

	return httpapi.OK(http.StatusOK, link)
}

func Store(r *web.Request) *web.Response {
	body, refused := httpapi.Body(r, httpapi.Field{Name: "short", Required: true}, httpapi.Field{Name: "long", Required: true})
	if refused != nil {
		return refused
	}
	link, err := links.Create(r, body.Text("short"), body.Text("long"))
	if err != nil {
		return httpapi.Failure(r, err)
	}

	return httpapi.OK(http.StatusCreated, link)
}

func Update(r *web.Request) *web.Response {
	body, refused := httpapi.Body(r, httpapi.Field{Name: "long", Required: true})
	if refused != nil {
		return refused
	}
	link, err := links.Update(r, r.PathValue("short"), body.Text("long"))
	if err != nil {
		return httpapi.Failure(r, err)
	}

	return httpapi.OK(http.StatusOK, link)
}

func Destroy(r *web.Request) *web.Response {
	if err := links.Delete(r, r.PathValue("short")); err != nil {
		return httpapi.Failure(r, err)
	}

	return web.NoContent()
}
