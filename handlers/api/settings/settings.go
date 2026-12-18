// Package settings tells /_/api clients what the directory needs to know about the app.
package settings

import (
	"net/http"

	"go.laravel.com/web"

	"app/internal/httpapi"
	"app/internal/settings"
)

func Show(r *web.Request) *web.Response {
	own := settings.From(r)

	return httpapi.OK(http.StatusOK, struct {
		PublicURL string `json:"publicUrl"`
		ReadOnly  bool   `json:"readOnly"`
	}{own.PublicURL, own.ReadOnly})
}
