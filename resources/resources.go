package resources

import (
	"context"
	"embed"
	"html/template"
	"io/fs"
	"os"

	"go.laravel.com/config"
)

//go:embed views
var files embed.FS

var Views, _ = fs.Sub(files, "views")

// ViewFuncs adds what the root view needs beyond the framework's helpers.
func ViewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{"preferences": func() template.HTML { return preferences(ctx) }}
}

// preferences is the script the frontend build writes beside its assets, which applies the
// saved color scheme before the page paints. Without a build there is none.
func preferences(ctx context.Context) template.HTML {
	script, err := os.ReadFile(config.From(ctx).App.PublicPath("build", "preferences.html"))
	if err != nil {
		return ""
	}

	return template.HTML(script)
}
