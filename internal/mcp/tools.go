package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"

	"app/internal/links"
)

const unavailable = "Links unavailable; try again"

// tool is something an agent can do: search, inspect and preview links without visiting
// them, and create and update them under the same rules as the page and /_/api.
type tool struct {
	name        string
	description string
	writes      bool
	input       schema
	output      json.RawMessage
	run         func(ctx context.Context, arguments map[string]any) (any, error)
}

// definition is a tool as tools/list describes it.
type definition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Annotations annotations     `json:"annotations"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Output      json.RawMessage `json:"outputSchema"`
}

type annotations struct {
	Destructive bool `json:"destructiveHint"`
	Idempotent  bool `json:"idempotentHint"`
	OpenWorld   bool `json:"openWorldHint"`
	ReadOnly    bool `json:"readOnlyHint"`
}

const (
	linkOutput = `{"type":"object","properties":{"clicks":{"type":"integer"},"created":{"type":"string"},"lastEdit":{"type":"string"},"long":{"type":"string"},"public_url":{"type":"string"},"short":{"type":"string"}},"required":["short","long","created","lastEdit","clicks","public_url"],"additionalProperties":false}`
	writeInput = `{"type":"object","properties":{"destination":{"type":"string"},"short":{"type":"string"}},"required":["short","destination"],"additionalProperties":false}`
)

// The tools, by name.
var tools = []tool{
	{
		name:        "create_link",
		description: "Create a short link. Fails if its normalized name already exists.",
		writes:      true,
		input:       parseSchema(writeInput),
		output:      json.RawMessage(linkOutput),
		run: func(ctx context.Context, arguments map[string]any) (any, error) {
			created, err := links.Create(ctx, text(arguments, "short"), text(arguments, "destination"))

			return shown(ctx, created, err)
		},
	},
	{
		name:        "get_link",
		description: "Get a short link and its stored destination without visiting it.",
		input:       parseSchema(`{"type":"object","properties":{"short":{"type":"string"}},"required":["short"],"additionalProperties":false}`),
		output:      json.RawMessage(linkOutput),
		run: func(ctx context.Context, arguments map[string]any) (any, error) {
			found, err := links.Get(ctx, text(arguments, "short"))

			return shown(ctx, found, err)
		},
	},
	{
		name:        "resolve_link",
		description: "Preview the immediate redirect, including relative aliases, without following it or recording a visit. query is a URL query string.",
		input:       parseSchema(`{"type":"object","properties":{"path":{"type":"string"},"query":{"type":"string"},"short":{"type":"string"}},"required":["short"],"additionalProperties":false}`),
		output:      json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}},"required":["url"],"additionalProperties":false}`),
		run:         resolve,
	},
	{
		name:        "search_links",
		description: "Search short links and destinations without visiting them. Sort by name or descending clicks.",
		input:       parseSchema(`{"type":"object","properties":{"limit":{"type":["null","integer"],"description":"Maximum results, 1 to 100 (default 20)"},"offset":{"type":"integer","description":"Zero-based result offset"},"query":{"type":"string"},"sort":{"type":"string","description":"name (default) or clicks"}},"additionalProperties":false}`),
		output:      json.RawMessage(`{"type":"object","properties":{"links":{"type":["null","array"],"items":` + linkOutput + `},"next_offset":{"type":["null","integer"]},"total":{"type":"integer"}},"required":["links","total","next_offset"],"additionalProperties":false}`),
		run:         search,
	},
	{
		name:        "update_link",
		description: "Replace the destination of an existing short link.",
		writes:      true,
		input:       parseSchema(writeInput),
		output:      json.RawMessage(linkOutput),
		run: func(ctx context.Context, arguments map[string]any) (any, error) {
			updated, err := links.Update(ctx, text(arguments, "short"), text(arguments, "destination"))

			return shown(ctx, updated, err)
		},
	},
}

// definitions describes the tools; read-only mode leaves out the ones that write.
func definitions(readOnly bool) []definition {
	described := []definition{}
	for _, tool := range tools {
		if readOnly && tool.writes {
			continue
		}
		described = append(described, definition{
			Name:        tool.name,
			Description: tool.description,
			Annotations: annotations{Idempotent: !tool.writes, ReadOnly: !tool.writes},
			InputSchema: tool.input.raw,
			Output:      tool.output,
		})
	}

	return described
}

func find(name string, readOnly bool) *tool {
	for i := range tools {
		if tools[i].name == name && !(readOnly && tools[i].writes) {
			return &tools[i]
		}
	}

	return nil
}

// link is a link as agents see it: with the address it is shared as. Its fields are in the
// order of their names, which is the order the answers have always had.
type link struct {
	Clicks    int64     `json:"clicks"`
	Created   time.Time `json:"created"`
	LastEdit  time.Time `json:"lastEdit"`
	Long      string    `json:"long"`
	PublicURL string    `json:"public_url"`
	Short     string    `json:"short"`
}

func present(ctx context.Context, found links.Link) link {
	return link{
		Clicks:    found.Clicks,
		Created:   found.Created,
		LastEdit:  found.LastEdit,
		Long:      found.Long,
		PublicURL: links.PublicURL(ctx, found.Short),
		Short:     found.Short,
	}
}

// shown turns what a link operation returned into what the agent is told.
func shown(ctx context.Context, found links.Link, err error) (any, error) {
	if err != nil {
		return nil, safe(ctx, err)
	}

	return present(ctx, found), nil
}

func resolve(ctx context.Context, arguments map[string]any) (any, error) {
	query, err := url.ParseQuery(text(arguments, "query"))
	if err != nil {
		return nil, errors.New("Invalid query string")
	}
	destination, err := links.Resolve(ctx, text(arguments, "short"), text(arguments, "path"), query)
	if err != nil {
		return nil, safe(ctx, err)
	}

	return struct {
		URL string `json:"url"`
	}{destination}, nil
}

type page struct {
	Links      []link `json:"links"`
	NextOffset *int   `json:"next_offset"`
	Total      int    `json:"total"`
}

func search(ctx context.Context, arguments map[string]any) (any, error) {
	limit, offset := 20, 0
	if sent, ok := arguments["limit"].(float64); ok {
		limit = whole(sent)
	}
	if sent, ok := arguments["offset"].(float64); ok {
		offset = whole(sent)
	}
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, errors.New("limit must be 1 to 100 and offset must be nonnegative")
	}
	sort := text(arguments, "sort")
	if sort != "" && sort != "name" && sort != "clicks" {
		return nil, errors.New("sort must be name or clicks")
	}
	query := strings.ToLower(text(arguments, "query"))

	all, err := links.List(ctx)
	if err != nil {
		return nil, safe(ctx, err)
	}
	found := slices.DeleteFunc(all, func(l links.Link) bool {
		return !strings.Contains(strings.ToLower(l.Short+" "+l.Long), query)
	})
	slices.SortStableFunc(found, func(a, b links.Link) int {
		if sort == "clicks" && a.Clicks != b.Clicks {
			return cmp.Compare(b.Clicks, a.Clicks)
		}

		return cmp.Compare(a.Short, b.Short)
	})

	start := min(offset, len(found))
	end := start + min(limit, len(found)-start)
	answer := page{Links: []link{}, Total: len(found)}
	if end < len(found) {
		answer.NextOffset = &end
	}
	for _, l := range found[start:end] {
		answer.Links = append(answer.Links, present(ctx, l))
	}

	return answer, nil
}

// whole is a number an argument's schema accepted as an integer, kept within range.
func whole(n float64) int {
	return int(max(math.MinInt32, min(math.MaxInt32, n)))
}

func text(arguments map[string]any, name string) string {
	value, _ := arguments[name].(string)

	return value
}

// safe is what an agent is told about a failure: never the database's own words.
func safe(ctx context.Context, err error) error {
	if _, invalid := errors.AsType[*links.InvalidError](err); invalid {
		return errors.New("Invalid short link or destination")
	}
	switch {
	case errors.Is(err, links.ErrNotFound):
		return errors.New("Link not found")
	case errors.Is(err, links.ErrConflict):
		return errors.New("Short link already exists")
	case errors.Is(err, links.ErrReadOnly):
		return links.ErrReadOnly
	}
	laravel.Report(ctx, fmt.Errorf("MCP tool failed: %w", err))

	return errors.New(unavailable)
}
