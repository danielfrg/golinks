// Package httpapi holds what the handlers of /_/api share: the guard on its changes, how a
// request body is checked, and the shape of its answers. Errors are
// application/problem+json with title, status, detail and, for an invalid body, errors.
package httpapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/web"

	"app/internal/links"
)

// written leaves text as it is: <, > and & are not escaped, as they never have been here.
var written = json.JoinOptions(jsontext.EscapeForHTML(false), jsontext.EscapeForJS(false))

// OK is a JSON answer.
func OK(status int, body any) *web.Response {
	return encoded(status, "application/json", body)
}

// Problem is an error answer: the status's reason phrase as its title, and detail.
func Problem(status int, detail string) *web.Response {
	return encoded(status, "application/problem+json", problem{
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
	})
}

// Failure is the answer to a link operation that failed.
func Failure(r *web.Request, err error) *web.Response {
	if invalid, ok := errors.AsType[*links.InvalidError](err); ok {
		return Problem(http.StatusUnprocessableEntity, invalid.Message)
	}
	switch {
	case errors.Is(err, links.ErrReadOnly):
		return Problem(http.StatusMethodNotAllowed, err.Error())
	case errors.Is(err, links.ErrNotFound):
		return Problem(http.StatusNotFound, err.Error())
	case errors.Is(err, links.ErrConflict):
		return Problem(http.StatusConflict, err.Error())
	}
	r.Report(fmt.Errorf("database request: %w", err))

	return Problem(http.StatusInternalServerError, "Could not access links. Try again.")
}

type problem struct {
	Title  string   `json:"title"`
	Status int      `json:"status"`
	Detail string   `json:"detail"`
	Errors []detail `json:"errors,omitempty"`
}

// detail is one thing wrong with a body: what, where, and the value found there.
type detail struct {
	Message  string         `json:"message"`
	Location string         `json:"location"`
	Value    jsontext.Value `json:"value"`
}

func invalidBody(status int, details ...detail) *web.Response {
	return encoded(status, "application/problem+json", problem{
		Title:  http.StatusText(status),
		Status: status,
		Detail: "validation failed",
		Errors: details,
	})
}

func encoded(status int, contentType string, body any) *web.Response {
	out, err := json.Marshal(body, written)
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(string(out)).WithStatus(status).WithHeader("Content-Type", contentType)
}
