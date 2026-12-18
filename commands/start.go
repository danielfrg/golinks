package commands

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/db"

	"app/database/migrations"
)

// Shorter than a container runtime's own grace period, which is 30 seconds by default, so
// the server finishes what it is doing before it would be killed.
const stopGrace = 25 * time.Second

// Start migrates the database, then serves. This is what the container runs.
type Start struct{}

func (*Start) Name() string        { return "start" }
func (*Start) Description() string { return "Migrate the database, then serve" }

func (*Start) Run(ctx context.Context, c *console.Console) error {
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if madeElsewhere(ctx) {
		c.Error("This database was made by the app's Rust version. Move it aside and bring its links across with `golinks:import <file>`.")

		return console.Exit(1)
	}

	return run(ctx, c.Error, process(binary, "migrate", "--force"), process(binary, "serve"))
}

// madeElsewhere reports whether the database records migrations this app does not have: the
// Rust version's tables have the same names, and migrating over them would only fail.
func madeElsewhere(ctx context.Context) bool {
	recorded, err := db.Select[string](ctx, "SELECT migration FROM migrations")
	if err != nil {
		return false
	}

	return slices.ContainsFunc(recorded, func(name string) bool {
		return !slices.ContainsFunc(migrations.All, func(own db.Migration) bool { return own.Name == name })
	})
}

// run migrates, then serves until it is asked to stop, which is a clean exit. A server that
// stops by itself is said aloud and ends the command with exit code 1, so whatever runs the
// app starts it again.
func run(ctx context.Context, say func(string), migrate, serve func(context.Context) error) error {
	if err := migrate(ctx); err != nil {
		return err
	}

	err := serve(ctx)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		say("The server stopped: " + err.Error() + ".")
	} else {
		say("The server stopped; stopping.")
	}

	return console.Exit(1)
}

// process runs this program again with other arguments, as a child that shares its output.
// When ctx is cancelled the child is asked to stop, and killed if it has not within the
// grace.
func process(binary string, args ...string) func(context.Context) error {
	return func(ctx context.Context) error {
		child := exec.Command(binary, args...)
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			return err
		}

		exited := make(chan error, 1)
		go func() { exited <- child.Wait() }()

		select {
		case err := <-exited:
			return err
		case <-ctx.Done():
		}

		_ = child.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(stopGrace):
			_ = child.Process.Kill()
			<-exited
		}

		return nil
	}
}
