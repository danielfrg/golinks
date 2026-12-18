package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	apiimports "app/handlers/api/imports"
	apilinks "app/handlers/api/links"
	"app/handlers/api/resolutions"
	"app/handlers/api/settings"
	"app/handlers/compat"
	"app/handlers/exports"
	"app/handlers/mcp"
	"app/handlers/probes"
	"app/handlers/redirects"
	"app/internal/backups"
	"app/internal/httpapi"
	"app/internal/httpx"
	mcpserver "app/internal/mcp"
)

const megabyte = 1 << 20

// Bare routes have no session: /_/api, /_/mcp, the probes, the downloads, the first
// version's routes and the redirects.
func Bare(route *routing.Router, cfg *config.Config) {
	// /_/api, for scripts: guarded by its own header and origin rules instead of a session.
	route.Prefix("/_/api").Middleware(httpapi.Guard{}, httpx.UnparsedBody{}).Group(func(route *routing.Router) {
		route.Get("/links", apilinks.Index)
		route.Post("/links", apilinks.Store)
		route.Get("/links/{short}", apilinks.Show)
		route.Put("/links/{short}", apilinks.Update)
		route.Delete("/links/{short}", apilinks.Destroy)
		route.Get("/settings", settings.Show)
		route.Post("/resolve", resolutions.Store)
		// Room for the largest import, so the guard can answer an oversized one itself.
		route.Post("/import", apiimports.Store).Limits(web.Limits{Body: backups.MaxBody + megabyte})
	})

	// /_/mcp, for agents, not browsers: its guard checks the host and the origin.
	// It is given every method, so that it can say which one to use.
	route.Middleware(mcpserver.Guard{}, httpx.UnparsedBody{}).
		Any("/_/mcp", mcp.Store).
		Limits(web.Limits{Body: mcpserver.MaxBody + megabyte})

	route.Get("/_/readyz", probes.Ready)
	route.Get("/_/export", exports.Links)
	route.Get("/_/export-stats", exports.History)
	route.Get("/_/detail/{short}", compat.Detail)
	route.Get("/_/all", compat.All)
	route.Get("/_/search", compat.Search)
	route.Get("/_/help", compat.Help)
	route.Get("/_/opensearch", compat.OpenSearch)

	// Every other path is a short link. An unknown name renders the page, so it can be
	// created, which is why the fallback renders Inertia pages.
	route.Middleware(inertia.Middleware{Share: Share, ErrorPage: "Error"}).Fallback(redirects.Show)
}

// Share is what every page is given: the app's name, and the status the pages have always
// been given, which nothing sets.
func Share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{"name": config.From(r).App.Name, "status": nil}, nil
}
