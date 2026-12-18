package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// Visits of a link, counted per minute. Deleting a link deletes its history.
func createLinkClicksTable(ctx context.Context) error {
	return schema.Create(ctx, "link_clicks", func(table *schema.Blueprint) {
		table.ForeignID("link_id").Constrained().CascadeOnDelete()
		table.Timestamp("minute")
		table.Integer("clicks")

		table.Primary("link_id", "minute")
		table.Check("link_clicks_clicks_check", "clicks >= 0")
	})
}
