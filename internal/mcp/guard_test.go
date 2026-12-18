package mcp

import "testing"

func TestRequestHostTakesOnlyWellFormedAuthorities(t *testing.T) {
	for authority, want := range map[string]string{
		"localhost":        "localhost",
		"localhost:8080":   "localhost",
		"Example.NET":      "example.net",
		"example.net:443":  "example.net",
		"127.0.0.1:8080":   "127.0.0.1",
		"[::1]":            "::1",
		"[::1]:8080":       "::1",
		"a-b.example.test": "a-b.example.test",
	} {
		if got, ok := RequestHost(authority); !ok || got != want {
			t.Errorf("RequestHost(%q) = %q, %v; want %q", authority, got, ok, want)
		}
	}
	for _, authority := range []string{
		"", "example.net:", "example.net:99999", "example.net:0", "example.net:http",
		"user@example.net", "example.net/path", "example.net?x", "::1", "exa mple.net", "*.example.net",
		"-a.example.net",
	} {
		if got, ok := RequestHost(authority); ok {
			t.Errorf("RequestHost(%q) = %q, want it refused", authority, got)
		}
	}
}

func TestAnOriginMustBeTheRequestsOwn(t *testing.T) {
	cases := []struct {
		origins   []string
		authority string
		want      bool
	}{
		{[]string{"https://example.net"}, "example.net", true},
		{[]string{"http://EXAMPLE.net"}, "example.net", true},
		{[]string{"http://localhost:8080"}, "localhost:8080", true},
		{[]string{"https://evil.net"}, "example.net", false},
		{[]string{"null"}, "example.net", false},
		{[]string{""}, "example.net", false},
		{[]string{"https://example.net/"}, "example.net", false},
		{[]string{"https://example.net?"}, "example.net", false},
		{[]string{"https://example.net#"}, "example.net", false},
		{[]string{"https://user@example.net"}, "example.net", false},
		{[]string{"https://example.net"}, "example.net:8080", false},
		{[]string{"ftp://example.net"}, "example.net", false},
		{[]string{"https://example.net", "https://example.net"}, "example.net", false},
	}
	for _, c := range cases {
		if got := ownOrigin(c.origins, c.authority); got != c.want {
			t.Errorf("ownOrigin(%q, %q) = %v, want %v", c.origins, c.authority, got, c.want)
		}
	}
}
