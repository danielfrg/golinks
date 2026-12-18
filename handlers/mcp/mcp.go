// Package mcp serves the MCP endpoint at /_/mcp.
package mcp

import (
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/internal/httpapi"
	"app/internal/httpx"
	"app/internal/mcp"
	"app/internal/settings"
)

// Store takes one JSON-RPC message, or a batch, and gives its answer.
func Store(r *web.Request) *web.Response {
	accept := r.Header.Get("Accept")
	if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
		return httpx.Text(http.StatusBadRequest, "Accept must contain both 'application/json' and 'text/event-stream'")
	}
	if !httpapi.IsJSON(r.Header.Get("Content-Type")) {
		return httpx.Text(http.StatusUnsupportedMediaType, "Content-Type must be 'application/json'")
	}
	body, err := httpapi.Read(r, mcp.MaxBody)
	if err != nil {
		return web.Fail(err)
	}
	if len(body) > mcp.MaxBody {
		return mcp.TooLarge()
	}

	answer := mcp.Handle(r, body, settings.From(r).ReadOnly)
	switch {
	case answer.Refused != "":
		return httpx.Text(http.StatusBadRequest, answer.Refused)
	case answer.Body == nil:
		return web.NoContent().WithStatus(http.StatusAccepted)
	}

	return web.Text(string(answer.Body)).
		WithHeader("Content-Type", "application/json").
		WithHeader("Cache-Control", "no-cache, no-transform")
}
