// Package settings holds the app's own settings: read-only mode, the hostnames it is
// reached at, and the origin short links are shown under.
package settings

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Settings struct {
	// ReadOnly serves links without changing them: no create, update, delete or import, and
	// MCP has no write tools.
	ReadOnly bool
	// TrustedHosts are other hostnames the app is reached at besides APP_URL's, as written.
	// MCP does not answer on them.
	TrustedHosts []string
	// MCPHosts are the hostnames the MCP endpoint answers to besides localhost.
	MCPHosts []string
	// PublicURL is the origin short links are shown under, without a trailing slash.
	PublicURL string
}

// Load reads GOLINKS_READONLY, GOLINKS_TRUSTED_HOSTS and GOLINKS_MCP_ALLOWED_HOSTS, and
// takes the public origin from the application's URL.
func Load(env *config.Env, appURL string) (Settings, error) {
	readOnly, err := parseBool(env.String("GOLINKS_READONLY", ""))
	if err != nil {
		return Settings{ReadOnly: true}, err
	}
	mcpHosts, err := ParseAllowedHosts(env.String("GOLINKS_MCP_ALLOWED_HOSTS", ""))
	if err != nil {
		return Settings{ReadOnly: readOnly}, fmt.Errorf("GOLINKS_MCP_ALLOWED_HOSTS: %w", err)
	}
	publicURL, err := PublicOrigin(appURL)
	if err != nil {
		return Settings{ReadOnly: readOnly}, err
	}

	return Settings{
		ReadOnly:     readOnly,
		TrustedHosts: hosts(env.String("GOLINKS_TRUSTED_HOSTS", "")),
		MCPHosts:     mcpHosts,
		PublicURL:    publicURL,
	}, nil
}

// From gives the settings the application was started with.
func From(ctx context.Context) Settings {
	return laravel.ServicesOf[interface{ GolinksSettings() Settings }](ctx).GolinksSettings()
}

// PublicOrigin is APP_URL as the origin short links are shown under. It must be an HTTP(S)
// origin: no path, query, fragment or credentials.
func PublicOrigin(appURL string) (string, error) {
	invalid := errors.New("APP_URL must be an HTTP(S) origin without a path")
	parsed, err := url.Parse(appURL)
	if err != nil {
		return "", invalid
	}
	web := parsed.Scheme == "http" || parsed.Scheme == "https"
	if !web || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery ||
		parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", invalid
	}

	return strings.TrimRight(appURL, "/"), nil
}

// Hosts are the hosts the app answers to in production: its own address and subdomains,
// localhost (a port-forward, a probe, an agent on the same machine), the other hosts it is
// reached at, and the hosts MCP is reached at.
func (s Settings) Hosts() []string {
	answered := []string{"localhost", "127.0.0.1", "::1"}
	if parsed, err := url.Parse(s.PublicURL); err == nil && parsed.Hostname() != "" {
		host := strings.ToLower(parsed.Hostname())
		answered = append(answered, "*."+host, host)
	}
	answered = append(answered, s.TrustedHosts...)

	return append(answered, s.MCPHosts...)
}

// ParseAllowedHosts reads a comma-separated list of exact hostnames or IP addresses: never
// a URL, a wildcard or a port.
func ParseAllowedHosts(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var allowed []string
	for part := range strings.SplitSeq(value, ",") {
		host := strings.ToLower(strings.TrimSpace(part))
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		}
		if !ValidHost(host) {
			return nil, errors.New("MCP allowed hosts must contain exact hostnames or IP addresses")
		}
		allowed = append(allowed, host)
	}

	return allowed, nil
}

// ValidHost reports whether host is an exact DNS name, in lowercase, or an IP address.
func ValidHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}

	return true
}

func parseBool(value string) (bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return false, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("GOLINKS_READONLY: invalid boolean %q", value)
	}

	return parsed, nil
}

func hosts(list string) []string {
	var named []string
	for part := range strings.SplitSeq(list, ",") {
		if host := strings.ToLower(strings.TrimSpace(part)); host != "" {
			named = append(named, host)
		}
	}

	return named
}
