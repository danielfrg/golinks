package httpx

import "go.laravel.com/web"

// UnparsedBody leaves a request's body for its handler to read. The framework reads a JSON
// body before a handler runs and refuses one it cannot use in its own words; /_/api and
// /_/mcp answer a body that is not JSON in theirs, as they always have.
type UnparsedBody struct{}

func (UnparsedBody) Handle(r *web.Request, next web.Next) *web.Response {
	route := r.Route()
	route.Standard = true
	r.SetRoute(route)

	return next(r)
}
