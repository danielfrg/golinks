package httpx

import (
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"
)

// ListedMethods writes the methods a route of the app's own answers the way they have
// always been listed: in the order of the methods, separated by commas alone.
type ListedMethods struct{}

func (ListedMethods) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	listed := res.Header.Get("Allow")
	internal := r.URL.Path == "/_" || strings.HasPrefix(r.URL.Path, "/_/")
	page := r.URL.Path == "/" && r.Method == http.MethodOptions
	if listed == "" || (!internal && !page) {
		return res
	}

	var allowed []string
	for method := range strings.SplitSeq(listed, ",") {
		allowed = append(allowed, strings.TrimSpace(method))
	}
	slices.SortStableFunc(allowed, func(a, b string) int {
		return slices.Index(methods, a) - slices.Index(methods, b)
	})
	res.Header.Set("Allow", strings.Join(allowed, ","))

	return res
}

var methods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodOptions,
}
