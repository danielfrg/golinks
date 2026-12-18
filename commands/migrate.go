package commands

import (
	"context"
	"os"

	"go.laravel.com/db"
)

// migrateNew migrates a database that has never been migrated, so an import works on a
// new, empty one.
func migrateNew(ctx context.Context) error {
	if _, err := db.SelectOne[int](ctx, "SELECT COUNT(*) FROM migrations"); err == nil {
		return nil
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}

	return process(binary, "migrate", "--force")(ctx)
}
