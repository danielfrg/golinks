package commands

import (
	"context"
	"errors"
	"flag"
	"os"

	"go.laravel.com/console"

	"app/internal/backups"
)

// Import imports a backup: the links of Export links and, optionally, the history of Export
// history. Links that exist are skipped; an invalid backup imports nothing.
type Import struct {
	links, stats string
}

func (*Import) Name() string        { return "import" }
func (*Import) Description() string { return "Import a backup of links, and optionally their history" }

func (i *Import) Flags(flags *flag.FlagSet) {
	flags.StringVar(&i.links, "links", "", "The JSON-lines `file` of links")
	flags.StringVar(&i.stats, "stats", "", "The CSV `file` of visit history")
}

func (i *Import) Run(ctx context.Context, c *console.Console) error {
	if i.links == "" {
		return console.Usagef("the --links file is required")
	}
	links, err := os.ReadFile(i.links)
	if err != nil {
		return err
	}
	var stats *string
	if i.stats != "" {
		history, err := os.ReadFile(i.stats)
		if err != nil {
			return err
		}
		stats = new(string(history))
	}
	if err := migrateNew(ctx); err != nil {
		return err
	}

	result, err := backups.Import(ctx, string(links), stats)
	if errors.Is(err, backups.ErrInvalid) {
		c.Error(err.Error())

		return console.Exit(1)
	}
	if err != nil {
		return err
	}
	c.Linef("Imported %d links; skipped %d existing links.", result.Imported, result.Skipped)
	if result.SkippedStats > 0 {
		c.Linef("Skipped %d stats rows for links absent from the snapshot.", result.SkippedStats)
	}

	return nil
}
