package httpapi

import (
	"bytes"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"

	"go.laravel.com/web"

	"app/internal/backups"
	"app/internal/httpx"
)

// Field is a field of a request body: its name, and whether it must be present.
type Field struct {
	Name     string
	Required bool
}

// Fields are the fields of a checked body.
type Fields map[string]*string

// Text is a field's text, or "" when it was left out.
func (f Fields) Text(name string) string {
	if value := f[name]; value != nil {
		return *value
	}

	return ""
}

// Body reads the JSON object of a request and checks it: every field text, the required
// ones present, no others. What is wrong with it is the answer to send.
func Body(r *web.Request, fields ...Field) (Fields, *web.Response) {
	limit, _ := Limit(r.URL.Path)
	content, err := Read(r, limit)
	if err != nil {
		return nil, web.Fail(err)
	}
	if len(content) > limit {
		return nil, TooLarge(r.URL.Path)
	}
	if len(content) == 0 {
		return nil, Problem(http.StatusBadRequest, "request body is required")
	}

	value, err := parse(content)
	if err != nil {
		return nil, invalidBody(http.StatusBadRequest, detail{Message: syntaxProblem(content, err), Location: "body", Value: jsontext.Value(`""`)})
	}
	if value.Kind() != '{' {
		return nil, invalidBody(http.StatusUnprocessableEntity, detail{Message: "expected object", Location: "body", Value: value})
	}
	members := members(value)
	whole := members.value()

	var problems []detail
	for _, field := range fields {
		if field.Required && members.find(field.Name) == nil {
			problems = append(problems, detail{
				Message:  "expected required property " + field.Name + " to be present",
				Location: "body",
				Value:    whole,
			})
		}
	}
	read := Fields{}
	for _, member := range members {
		at := slices.IndexFunc(fields, func(f Field) bool { return f.Name == member.name })
		switch {
		case at < 0:
			problems = append(problems, detail{Message: "unexpected property", Location: "body." + member.name, Value: whole})
		case member.value.Kind() == '"':
			var text string
			if err := json.Unmarshal(member.value, &text); err != nil {
				return nil, web.Fail(err)
			}
			read[member.name] = &text
		case member.value.Kind() == 'n' && !fields[at].Required:
		default:
			problems = append(problems, detail{Message: "expected string", Location: "body." + member.name, Value: member.value})
		}
	}
	if len(problems) > 0 {
		return nil, invalidBody(http.StatusUnprocessableEntity, problems...)
	}

	return read, nil
}

// Read gives a request's body, and one byte more than limit when it is over it.
func Read(r *web.Request, limit int) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}

	return io.ReadAll(io.LimitReader(r.Body, int64(limit)+1))
}

// Limit is the most a request to path may send, and how the limit is described.
func Limit(path string) (int, string) {
	if path == "/_/api/import" {
		return backups.MaxBody, "16 MiB; use the command-line import for larger backups"
	}

	return 64 * 1024, "64 KiB"
}

// TooLarge answers a body over the limit.
func TooLarge(path string) *web.Response {
	_, label := Limit(path)

	return httpx.Text(http.StatusRequestEntityTooLarge, "Request exceeds "+label)
}

// parse reads content as exactly one JSON value.
func parse(content []byte) (jsontext.Value, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(content), jsontext.AllowDuplicateNames(true))
	value, err := decoder.ReadValue()
	if err != nil {
		return nil, err
	}
	value = value.Clone()
	if _, err := decoder.ReadToken(); err != io.EOF {
		return nil, errors.New("the body holds more than one JSON value")
	}
	if err := value.Compact(); err != nil {
		return nil, err
	}

	return value, nil
}

// syntaxProblem words why content is not JSON the way encoding/json does, which is how a
// client of a Go program expects to read it.
func syntaxProblem(content []byte, err error) string {
	if worded := jsonv1.Unmarshal(content, new(any)); worded != nil {
		return worded.Error()
	}

	return err.Error()
}

// object holds the members of a JSON object in the order they were sent. A name sent twice
// keeps its first place and its last value.
type object []member

type member struct {
	name  string
	value jsontext.Value
}

func members(value jsontext.Value) object {
	decoder := jsontext.NewDecoder(bytes.NewReader(value), jsontext.AllowDuplicateNames(true))
	_, _ = decoder.ReadToken()

	var read object
	for decoder.PeekKind() != '}' {
		token, err := decoder.ReadToken()
		if err != nil {
			break
		}
		name := token.String()
		item, err := decoder.ReadValue()
		if err != nil {
			break
		}
		if existing := read.find(name); existing != nil {
			existing.value = item.Clone()
		} else {
			read = append(read, member{name, item.Clone()})
		}
	}

	return read
}

func (o object) find(name string) *member {
	for i := range o {
		if o[i].name == name {
			return &o[i]
		}
	}

	return nil
}

func (o object) value() jsontext.Value {
	out := []byte{'{'}
	for i, member := range o {
		if i > 0 {
			out = append(out, ',')
		}
		out, _ = jsontext.AppendQuote(out, member.name)
		out = append(out, ':')
		out = append(out, member.value...)
	}

	return append(out, '}')
}
