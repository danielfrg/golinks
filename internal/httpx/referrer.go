package httpx

import "go.laravel.com/web"

// ReferrerPolicy keeps a short link's destination from learning which page or link led to
// it.
type ReferrerPolicy struct{}

func (ReferrerPolicy) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	if res.Header.Get("Referrer-Policy") == "" {
		res.Header.Set("Referrer-Policy", "no-referrer")
	}

	return res
}

// SameOriginReferrer lets the page and its changes send the referrer to the app itself, and
// nowhere else: a failed save goes back to the open editor.
type SameOriginReferrer struct{}

func (SameOriginReferrer) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	res.Header.Set("Referrer-Policy", "same-origin")

	return res
}
