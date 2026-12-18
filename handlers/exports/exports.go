// Package exports serves the backups: every link, and every minute's visit count.
package exports

import (
	"bytes"
	"context"
	"errors"
	"io"

	"go.laravel.com/web"

	"app/internal/backups"
)

// Links is Export links: every link as JSON lines.
func Links(r *web.Request) *web.Response {
	return download(r, "application/x-ndjson", "golinks.jsonl", "Could not export links", backups.Export)
}

// History is Export history: every minute's visit count as CSV.
func History(r *web.Request) *web.Response {
	return download(r, "text/csv", "golinks-stats.csv", "Could not export click counts", backups.ExportStats)
}

func download(r *web.Request, contentType, name, failure string, export func(context.Context, io.Writer) error) *web.Response {
	var out bytes.Buffer
	if err := export(r, &out); err != nil {
		return web.Fail(errors.Join(errors.New(failure), err))
	}

	return web.Text(out.String()).
		WithHeader("Content-Type", contentType).
		WithHeader("Content-Disposition", `attachment; filename="`+name+`"`)
}
