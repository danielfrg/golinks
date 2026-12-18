package mcp

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// schema is a tool's input schema: the JSON agents are shown, and what of it arguments are
// checked against.
type schema struct {
	raw        json.RawMessage
	properties map[string][]string
	required   []string
}

func parseSchema(raw string) schema {
	var read struct {
		Properties map[string]struct {
			Type json.RawMessage `json:"type"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal([]byte(raw), &read); err != nil {
		panic(err)
	}
	parsed := schema{raw: json.RawMessage(raw), properties: map[string][]string{}, required: read.Required}
	for name, property := range read.Properties {
		var one string
		var several []string
		if json.Unmarshal(property.Type, &one) == nil {
			several = []string{one}
		} else if err := json.Unmarshal(property.Type, &several); err != nil {
			panic(err)
		}
		parsed.properties[name] = several
	}

	return parsed
}

// validate checks a tool's arguments against its schema and gives them decoded. The first
// problem is worded the way agents have always been told it.
func validate(s schema, raw json.RawMessage) (map[string]any, error) {
	names, ok := memberNames(raw)
	if !ok {
		var compacted bytes.Buffer
		_ = json.Compact(&compacted, raw)

		return nil, fmt.Errorf("unmarshaling arguments: json: cannot unmarshal %s into Go value of type map[string]interface {}", strconv.Quote(compacted.String()))
	}
	var arguments map[string]any
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return nil, errors.New("unmarshaling arguments: " + err.Error())
	}

	for _, name := range slices.Sorted(maps.Keys(s.properties)) {
		value, sent := arguments[name]
		if !sent {
			continue
		}
		wanted, actual := s.properties[name], kind(value)
		if slices.Contains(wanted, actual) || (actual == "integer" && slices.Contains(wanted, "number")) {
			continue
		}
		want := "want " + strconv.Quote(wanted[0])
		if len(wanted) > 1 {
			want = "want one of " + strconv.Quote(strings.Join(wanted, ", "))
		}

		return nil, fmt.Errorf("validating root: validating /properties/%s: type: %s has type %q, %s", name, printed(value), actual, want)
	}

	var unexpected []string
	for _, name := range names {
		if _, known := s.properties[name]; !known {
			unexpected = append(unexpected, strconv.Quote(name))
		}
	}
	if len(unexpected) > 0 {
		return nil, fmt.Errorf("validating root: unexpected additional properties [%s]", strings.Join(unexpected, " "))
	}

	var missing []string
	for _, name := range s.required {
		if _, sent := arguments[name]; !sent {
			missing = append(missing, strconv.Quote(name))
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("validating root: required: missing properties: [%s]", strings.Join(missing, " "))
	}

	return arguments, nil
}

// memberNames are the names of a JSON object in the order they were sent, each once.
func memberNames(raw json.RawMessage) ([]string, bool) {
	decoder := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true))
	if open, err := decoder.ReadToken(); err != nil || open.Kind() != '{' {
		return nil, false
	}
	var names []string
	for decoder.PeekKind() != '}' {
		token, err := decoder.ReadToken()
		if err != nil {
			return nil, false
		}
		name := token.String()
		if err := decoder.SkipValue(); err != nil {
			return nil, false
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names, true
}

func kind(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		if value == math.Trunc(value) {
			return "integer"
		}

		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	}

	return "object"
}

// printed is a decoded JSON value the way the wording of a refusal has always shown it.
func printed(value any) string {
	switch value := value.(type) {
	case nil:
		return "<invalid reflect.Value>"
	case string:
		return value
	case []any:
		items := make([]string, len(value))
		for i, item := range value {
			items[i] = printed(item)
		}

		return "[" + strings.Join(items, " ") + "]"
	case map[string]any:
		entries := make([]string, 0, len(value))
		for name, item := range value {
			entries = append(entries, name+":"+printed(item))
		}
		sort.Strings(entries)

		return "map[" + strings.Join(entries, " ") + "]"
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	}

	return fmt.Sprint(value)
}
