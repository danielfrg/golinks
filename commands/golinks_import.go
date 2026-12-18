package commands

import (
	"context"
	"strconv"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/internal/importer"
)

// GolinksImport brings the links across from the database the app's Rust version kept,
// once. The old file is only read, and nothing is imported into a database that already has
// links.
type GolinksImport struct{}

func (*GolinksImport) Name() string { return "golinks:import" }
func (*GolinksImport) Description() string {
	return "Bring the links across from the Rust version's database, once"
}

func (*GolinksImport) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "path", Description: "The old database file, such as /data/database.rust.sqlite", Required: true},
	}
}

func (*GolinksImport) Run(ctx context.Context, c *console.Console) error {
	if err := migrateNew(ctx); err != nil {
		return err
	}
	counts, err := importer.Run(ctx, c.Args[0])
	if err != nil {
		c.Errorf("Nothing was imported: %v.", err)

		return console.Exit(1)
	}

	rows := make([][]string, 0, len(counts))
	for _, count := range counts {
		rows = append(rows, []string{count.Table, strconv.Itoa(count.Old), strconv.Itoa(count.New)})
	}
	c.Table([]string{"Table", "Old database", "Imported"}, rows)
	c.Success("Imported.")

	return nil
}
