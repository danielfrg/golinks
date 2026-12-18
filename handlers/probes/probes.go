// Package probes answers the readiness check. Liveness is /_/healthz, which the framework
// answers on any host.
package probes

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

// Ready answers while the database does.
func Ready(r *web.Request) *web.Response {
	if _, err := db.SelectOne[int](r, "SELECT 1"); err != nil {
		return web.Text("Database unavailable").
			WithStatus(http.StatusServiceUnavailable).
			WithHeader("Cache-Control", "no-store")
	}

	return web.Text("ok\n").WithHeader("Cache-Control", "no-store")
}
