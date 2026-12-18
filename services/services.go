package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/internal/settings"
)

type Services struct {
	// Settings are the app's own: read-only mode, its hostnames and its public origin.
	Settings settings.Settings
}

func New(env *config.Env, app *laravel.App) Services {
	// Settings that cannot be used stop the start in bootstrap's register, which runs first.
	own, _ := settings.Load(env, app.Config().App.URL)

	return Services{Settings: own}
}

// GolinksSettings is how the packages under internal/, which cannot import this one, reach
// the settings.
func (s *Services) GolinksSettings() settings.Settings {
	return s.Settings
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
