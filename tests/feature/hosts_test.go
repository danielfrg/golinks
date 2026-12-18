package feature_test

import (
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/tests"
)

func production(t *testing.T, vars map[string]string) *laraveltest.Client {
	env := map[string]string{"APP_ENV": "production", "APP_DEBUG": "false", "APP_URL": "https://go.example.com"}
	for name, value := range vars {
		env[name] = value
	}

	return tests.New(t, laraveltest.Env(env))
}

func TestOnlyTheAppsOwnHostsAreAnsweredInProduction(t *testing.T) {
	client := production(t, map[string]string{
		"GOLINKS_TRUSTED_HOSTS":     "public.example.net",
		"GOLINKS_MCP_ALLOWED_HOSTS": "mcp.example.net",
	})

	for _, host := range []string{"go.example.com", "GO.example.com", "sub.go.example.com", "public.example.net", "mcp.example.net", "localhost", "localhost:8080", "127.0.0.1:8080", "[::1]:8080"} {
		client.Get("http://" + host + "/_/readyz").AssertOK()
		client.Get("http://" + host + "/").AssertOK()
	}
	for _, host := range []string{"evil.example.net", "example.com", "go.example.com.evil.test", "192.0.2.7"} {
		client.Get("http://" + host + "/").AssertBadRequest()
		client.Get("http://" + host + "/_/readyz").AssertBadRequest()
		client.Get("http://" + host + "/wiki").AssertBadRequest()
		send(client, "POST", "http://"+host+"/_/api/links", `{"short":"a","long":"https://host/"}`, "Content-Type", "application/json", "X-Golink", "1").AssertBadRequest()
		// Probes do not know the app's name.
		client.Get("http://" + host + "/_/healthz").AssertOK()
	}
	client.AssertDatabaseEmpty("links")
}

func TestOnlyTheHostsOfMCPOpenMCP(t *testing.T) {
	client := production(t, map[string]string{
		"GOLINKS_TRUSTED_HOSTS":     "public.example.net",
		"GOLINKS_MCP_ALLOWED_HOSTS": "mcp.example.net",
	})
	ping := rpc("ping", nil)

	mcpPost(client, "mcp.example.net", ping).AssertOK()
	mcpPost(client, "localhost:8080", ping).AssertOK()
	mcpPost(client, "public.example.net", ping).AssertForbidden()
	mcpPost(client, "go.example.com", ping).AssertForbidden()
	mcpPost(client, "evil.example.net", ping).AssertBadRequest()
}

func TestWithoutExtraHostsOnlyTheAppURLsAndLocalhostAreAnswered(t *testing.T) {
	client := production(t, nil)

	client.Get("http://public.example.net/_/readyz").AssertBadRequest()
	client.Get("http://go.example.com/_/readyz").AssertOK()
	client.Get("http://localhost/_/readyz").AssertOK()
}

func TestSettingsThatCannotBeUsedStopTheStart(t *testing.T) {
	for name, c := range map[string]struct {
		vars map[string]string
		want string
	}{
		"read-only that is not a boolean": {map[string]string{"GOLINKS_READONLY": "maybe"}, `GOLINKS_READONLY: invalid boolean "maybe"`},
		"an MCP host that is a pattern":   {map[string]string{"GOLINKS_MCP_ALLOWED_HOSTS": "*.example.net"}, "GOLINKS_MCP_ALLOWED_HOSTS: MCP allowed hosts must contain exact hostnames or IP addresses"},
		"an app URL with a path":          {map[string]string{"APP_URL": "https://go.example.com/links"}, "APP_URL must be an HTTP(S) origin without a path"},
	} {
		t.Run(name, func(t *testing.T) {
			options := bootstrap.Options()
			options.Env = config.NewEnv(tests.Env(c.vars))

			_, err := laravel.New(options)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestTheAppIsNamedGolinks(t *testing.T) {
	options := bootstrap.Options()
	env := tests.Env(nil)
	delete(env, "APP_NAME")
	options.Env = config.NewEnv(env)

	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if got := app.Config().App.Name; got != "Golinks" {
		t.Errorf("name = %q, want Golinks", got)
	}
}
