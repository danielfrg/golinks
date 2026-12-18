package feature_test

import (
	"reflect"
	"testing"

	"app/bootstrap"
	"app/tests"
)

func TestTheHealthCheckAnswers(t *testing.T) {
	client := tests.New(t)

	client.Get("/_/healthz").AssertOK()
	client.Head("/_/healthz").AssertOK()
}

func TestReadinessChecksTheDatabaseAndIsNeverCached(t *testing.T) {
	client := tests.New(t)

	client.Get("/_/readyz").AssertOK().AssertSee("ok").AssertHeader("Cache-Control", "no-store")
	client.Head("/_/readyz").AssertOK().AssertHeader("Cache-Control", "no-store")
}

func TestTheApplicationNeverListsTheFrameworksSQLiteDriver(t *testing.T) {
	drivers := bootstrap.Options().Drivers
	if len(drivers) == 0 {
		t.Fatal("no database driver is listed")
	}
	for _, driver := range drivers {
		if reflect.TypeOf(driver).PkgPath() == "go.laravel.com/db/sqlite" {
			t.Fatal("the framework's SQLite driver turns WAL on; use internal/sqlitedb")
		}
	}
}
