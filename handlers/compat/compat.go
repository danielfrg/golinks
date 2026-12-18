// Package compat keeps the routes of the app's first version: link details, the old
// directory and search addresses, and the OpenSearch description browsers use to add go
// links as a search engine.
package compat

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"go.laravel.com/web"

	"app/internal/httpx"
	"app/internal/links"
	"app/internal/settings"
)

// details is a link as the old details route wrote it: with capitalized names.
type details struct {
	Short, Long       string
	Created, LastEdit time.Time
	Clicks            int64
}

// Detail shows a link's details: the editor in a browser, JSON otherwise.
func Detail(r *web.Request) *web.Response {
	link, err := links.Get(r, r.PathValue("short"))
	if errors.Is(err, links.ErrNotFound) {
		return httpx.NotFound()
	}
	if err != nil {
		r.Report(fmt.Errorf("load link: %w", err))

		return httpx.Text(http.StatusInternalServerError, "Could not load link")
	}
	if httpx.AcceptsHTML(r) {
		return httpx.Redirect("/?edit=" + url.QueryEscape(link.Short))
	}

	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(details{link.Short, link.Long, link.Created, link.LastEdit, link.Clicks}); err != nil {
		return web.Fail(err)
	}

	return web.Text(out.String()).WithHeader("Content-Type", "application/json")
}

func All(r *web.Request) *web.Response {
	return httpx.Redirect("/")
}

func Search(r *web.Request) *web.Response {
	return httpx.Redirect("/?q=" + url.QueryEscape(r.URL.Query().Get("q")))
}

func Help(r *web.Request) *web.Response {
	return httpx.Redirect("/?help=1")
}

type openSearch struct {
	XMLName     xml.Name `xml:"OpenSearchDescription"`
	XMLNS       string   `xml:"xmlns,attr"`
	Name        string   `xml:"ShortName"`
	Description string
	Encoding    string `xml:"InputEncoding"`
	URL         struct {
		Type     string `xml:"type,attr"`
		Template string `xml:"template,attr"`
	} `xml:"Url"`
}

func OpenSearch(r *web.Request) *web.Response {
	description := openSearch{
		XMLNS:       "http://a9.com/-/spec/opensearch/1.1/",
		Name:        "Golinks",
		Description: "Golinks short links",
		Encoding:    "UTF-8",
	}
	description.URL.Type = "text/html"
	description.URL.Template = settings.From(r).PublicURL + "/{searchTerms}"

	out := bytes.NewBufferString(xml.Header)
	if err := xml.NewEncoder(out).Encode(description); err != nil {
		return web.Fail(err)
	}

	return web.Text(out.String()).WithHeader("Content-Type", "application/opensearchdescription+xml")
}
