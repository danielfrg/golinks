package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/imports"
	"app/handlers/links"
	"app/internal/backups"
)

// Web is the page and the changes it makes. Internal routes live under /_/, so every other
// name is free for a short link.
func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", links.Index)
	route.Post("/_/links", links.Store)
	route.Put("/_/links/{short}", links.Update)
	route.Delete("/_/links/{short}", links.Destroy)
	route.Post("/_/imports", imports.Store).Limits(web.Limits{Body: backups.MaxBody})
}
