// Package tests holds what every feature test starts from.
package tests

import (
	"maps"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(Env(nil)),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}

// ReadOnly is a client of an app that only serves links.
func ReadOnly(t testing.TB) *laraveltest.Client {
	return New(t, laraveltest.Env(map[string]string{"GOLINKS_READONLY": "true"}))
}

// Env is the environment every test starts from, with vars on top. A test never reads the
// settings of a developer's .env: every variable the app reads is set here.
func Env(vars map[string]string) map[string]string {
	env := map[string]string{
		"APP_ENV":   "testing",
		"APP_DEBUG": "true",
		"APP_NAME":  "Golinks",
		"APP_URL":   "http://go.test",
		// Any sqlite: URL makes each test a fresh in-memory database.
		"DATABASE_URL":              "sqlite:storage/app/database.sqlite",
		"GOLINKS_READONLY":          "false",
		"GOLINKS_TRUSTED_HOSTS":     "",
		"GOLINKS_MCP_ALLOWED_HOSTS": "",
		"CACHE_STORE":               "memory",
		"INERTIA_SSR":               "false",
		"OTEL_SDK_DISABLED":         "true",
		"QUEUE_CONNECTION":          "sync",
		"SESSION_DRIVER":            "memory",
	}
	maps.Copy(env, vars)

	return env
}
