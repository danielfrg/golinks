package settings_test

import (
	"slices"
	"strings"
	"testing"

	"go.laravel.com/config"

	"app/internal/settings"
)

func load(t *testing.T, vars map[string]string) (settings.Settings, error) {
	t.Helper()

	return settings.Load(config.NewEnv(vars), "https://go.example.com")
}

func TestReadOnlyDefaultsToWritableAndRefusesWhatIsNotABoolean(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"", false}, {"false", false}, {"FALSE", false}, {"0", false}, {"f", false},
		{"true", true}, {"True", true}, {"1", true}, {"t", true}, {" true ", true},
	}
	for _, c := range cases {
		own, err := load(t, map[string]string{"GOLINKS_READONLY": c.value})
		if err != nil || own.ReadOnly != c.want {
			t.Errorf("GOLINKS_READONLY=%q: read-only = %v, %v; want %v", c.value, own.ReadOnly, err, c.want)
		}
	}

	own, err := load(t, map[string]string{"GOLINKS_READONLY": "maybe"})
	if err == nil || !strings.Contains(err.Error(), `GOLINKS_READONLY: invalid boolean "maybe"`) {
		t.Errorf("err = %v, want one naming GOLINKS_READONLY", err)
	}
	if !own.ReadOnly {
		t.Error("a setting that cannot be read must not leave the app writable")
	}
}

func TestPublicOriginIsAnHTTPOriginWithoutAPath(t *testing.T) {
	for appURL, want := range map[string]string{
		"http://127.0.0.1:8080":   "http://127.0.0.1:8080",
		"https://go.example.net/": "https://go.example.net",
		"https://go.example.net":  "https://go.example.net",
	} {
		if got, err := settings.PublicOrigin(appURL); err != nil || got != want {
			t.Errorf("PublicOrigin(%q) = %q, %v; want %q", appURL, got, err, want)
		}
	}
	for _, invalid := range []string{
		"javascript:alert(1)",
		"https://go.example.net/path",
		"https://user@go.example.net",
		"https://go.example.net/?q",
		"https://go.example.net/#top",
		"go.example.net",
		"",
	} {
		if got, err := settings.PublicOrigin(invalid); err == nil {
			t.Errorf("PublicOrigin(%q) = %q, want an error", invalid, got)
		}
	}
}

func TestAnAppURLThatIsNotAnOriginStopsTheLoad(t *testing.T) {
	_, err := settings.Load(config.NewEnv(nil), "https://go.example.net/path")
	if err == nil || !strings.Contains(err.Error(), "APP_URL must be an HTTP(S) origin without a path") {
		t.Errorf("err = %v, want one naming APP_URL", err)
	}
}

func TestAllowedHostsAreExactNamesOrAddresses(t *testing.T) {
	for _, value := range []string{"https://example.net", "*.example.net", "bad:8080", "a,,b", "-a.example.net", "a..b"} {
		if hosts, err := settings.ParseAllowedHosts(value); err == nil {
			t.Errorf("ParseAllowedHosts(%q) = %v, want an error", value, hosts)
		}
	}

	hosts, err := settings.ParseAllowedHosts("Example.net, [::1], 192.0.2.7")
	if want := []string{"example.net", "::1", "192.0.2.7"}; err != nil || !slices.Equal(hosts, want) {
		t.Errorf("hosts = %v, %v; want %v", hosts, err, want)
	}
	if hosts, err := settings.ParseAllowedHosts("  "); err != nil || hosts != nil {
		t.Errorf("an empty list = %v, %v; want none", hosts, err)
	}

	_, err = load(t, map[string]string{"GOLINKS_MCP_ALLOWED_HOSTS": "*.example.net"})
	if err == nil || !strings.HasPrefix(err.Error(), "GOLINKS_MCP_ALLOWED_HOSTS: ") {
		t.Errorf("err = %v, want one naming GOLINKS_MCP_ALLOWED_HOSTS", err)
	}
}

func TestTheAppAnswersItsOwnHostsLocalhostAndTheExtraOnes(t *testing.T) {
	own, err := load(t, map[string]string{
		"GOLINKS_TRUSTED_HOSTS":     "Public.example.net, ,other.example.net",
		"GOLINKS_MCP_ALLOWED_HOSTS": "mcp.example.net",
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"localhost", "127.0.0.1", "::1",
		"*.go.example.com", "go.example.com",
		"public.example.net", "other.example.net",
		"mcp.example.net",
	}
	if got := own.Hosts(); !slices.Equal(got, want) {
		t.Errorf("hosts = %v, want %v", got, want)
	}
	if !slices.Equal(own.MCPHosts, []string{"mcp.example.net"}) {
		t.Errorf("MCP hosts = %v", own.MCPHosts)
	}
}
