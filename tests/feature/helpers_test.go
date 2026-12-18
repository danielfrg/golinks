package feature_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/internal/links"
)

// api sends a request the way /_/api clients send one.
func api(client *laraveltest.Client, method, path, body string) *webtest.Response {
	return send(client, method, path, body, "Content-Type", "application/json", "X-Golink", "1")
}

// visit sends a change the way the page does: as an Inertia visit from the page it is on.
func visit(client *laraveltest.Client, method, path, body string) *webtest.Response {
	return send(client, method, path, body,
		"Content-Type", "application/json",
		"Accept", "text/html, application/xhtml+xml",
		"X-Requested-With", "XMLHttpRequest",
		"X-Inertia", "true",
	)
}

// send makes a request with exactly the headers given, as name and value pairs.
func send(client *laraveltest.Client, method, path, body string, headers ...string) *webtest.Response {
	var content io.Reader
	if body != "" {
		content = strings.NewReader(body)
	}
	request, err := http.NewRequest(method, path, content)
	if err != nil {
		panic(err)
	}
	// A server is given the request's target as it was sent; the redirects read it.
	request.RequestURI = request.URL.RequestURI()
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Add(headers[i], headers[i+1])
	}

	return client.Do(request)
}

func link(t *testing.T, client *laraveltest.Client, short, long string) links.Link {
	t.Helper()
	created, err := links.Create(client.Context(), short, long)
	if err != nil {
		t.Fatal(err)
	}

	return created
}

func get(t *testing.T, client *laraveltest.Client, short string) links.Link {
	t.Helper()
	found, err := links.Get(client.Context(), short)
	if err != nil {
		t.Fatal(err)
	}

	return found
}

func mustJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	return encoded
}
