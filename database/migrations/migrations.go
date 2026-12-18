package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "2026_12_18_000001_create_links_table", Run: createLinksTable},
	{Name: "2026_12_18_000002_create_link_clicks_table", Run: createLinkClicksTable},
}
