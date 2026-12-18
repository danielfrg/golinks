package commands

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/console"
)

// These tests run real children, the way the container does.

func shell(script string) func(context.Context) error {
	return process("sh", "-c", script)
}

func TestWhenTheServerDiesTheStartFails(t *testing.T) {
	var said string
	err := run(t.Context(), func(message string) { said = message }, shell("exit 0"), shell("sleep 0.1; exit 3"))

	exit, ok := errors.AsType[*console.ExitError](err)
	if !ok || exit.Code != 1 {
		t.Fatalf("err = %v, want exit code 1 so the container restarts", err)
	}
	if !strings.Contains(said, "exit status 3") {
		t.Errorf("said %q, want why the server stopped", said)
	}
}

func TestBeingAskedToStopStopsTheServerAndIsNotAFailure(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())

	done := make(chan error, 1)
	go func() { done <- run(ctx, func(string) {}, shell("exit 0"), shell("exec sleep 30")) }()
	time.Sleep(200 * time.Millisecond)
	stop()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("err = %v, want nil: a container that is told to stop exits with 0", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server was not stopped")
	}
}

func TestAFailedMigrationStartsNothing(t *testing.T) {
	started := false
	serve := func(context.Context) error { started = true; return nil }

	err := run(t.Context(), func(string) {}, shell("exit 2"), serve)

	if err == nil {
		t.Fatal("err = nil, want the migration's failure")
	}
	if started {
		t.Error("the server was started on a database that did not migrate")
	}
}
