package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// A short link. key is the name as stored: lowercase, without hyphens, so Meeting-Notes and
// meetingnotes are the same link.
func createLinksTable(ctx context.Context) error {
	return schema.Create(ctx, "links", func(table *schema.Blueprint) {
		table.ID()
		table.Text("key").Unique()
		table.Text("short")
		table.Text("long")
		table.Timestamp("created_at")
		table.Timestamp("updated_at")
	})
}
