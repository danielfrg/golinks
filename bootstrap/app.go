package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/internal/httpx"
	"app/internal/settings"
	"app/internal/sqlitedb"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	// The app's own settings, read when the configuration is built and used by the
	// middleware, which is set up after it and is not given the environment.
	var own settings.Settings

	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			// The framework's own name is its default; this app has one.
			if cfg.App.Name == "Laravel" {
				cfg.App.Name = "Golinks"
			}
			own, _ = settings.Load(env, cfg.App.URL)
		},
		Register: register,
		Routes: laravel.Routes{
			Web:    routes.Web,
			Bare:   routes.Bare,
			Health: "/_/healthz",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Replace(middleware.TrustHosts{Hosts: own.Hosts()})

			m.Global.Append(httpx.ReferrerPolicy{}, httpx.ListedMethods{})

			m.Web.Append(httpx.SameOriginReferrer{})
			m.Web.Append(inertia.Middleware{Share: routes.Share, ErrorPage: "Error"})
		},
		Errors:    web.Errors{Render: routes.RenderError},
		Views:     resources.Views,
		ViewFuncs: resources.ViewFuncs,

		// Never the framework's SQLite driver: it turns WAL on, and the database is on
		// network storage.
		Drivers:    []db.Driver{sqlitedb.Driver},
		Migrations: migrations.All,

		Commands: commands.All,

		Services: laravel.BuildServices(services.New),
	}
}

// register stops the start on a setting of the app's own that cannot be used.
func register(app *laravel.Registrar) error {
	_, err := settings.Load(app.Env(), app.Config().App.URL)

	return err
}
