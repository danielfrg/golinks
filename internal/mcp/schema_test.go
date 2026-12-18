package mcp

import (
	"encoding/json"
	"testing"
)

func TestArgumentsAreCheckedAgainstTheirSchema(t *testing.T) {
	search, write, get := find("search_links", false).input, find("create_link", false).input, find("get_link", false).input
	cases := []struct {
		name      string
		schema    schema
		arguments string
		want      string
	}{
		{"accepted", search, `{"query":"x","limit":5,"offset":0,"sort":"name"}`, ""},
		{"a null where null is allowed", search, `{"limit":null}`, ""},
		{"a whole number written as a float", search, `{"limit":1.0}`, ""},
		{"nothing at all", search, `{}`, ""},
		{"an unknown property", search, `{"nope":1}`, `validating root: unexpected additional properties ["nope"]`},
		{"unknown properties, in the order sent", search, `{"zz":1,"aa":2}`, `validating root: unexpected additional properties ["zz" "aa"]`},
		{"text where a number belongs", search, `{"offset":"x"}`, `validating root: validating /properties/offset: type: x has type "string", want "integer"`},
		{"a fraction where a whole number belongs", search, `{"limit":1.5}`, `validating root: validating /properties/limit: type: 1.5 has type "number", want one of "null, integer"`},
		{"a null where it is not allowed", search, `{"offset":null}`, `validating root: validating /properties/offset: type: <invalid reflect.Value> has type "null", want "integer"`},
		{"the first wrong property by name", search, `{"sort":5,"query":5}`, `validating root: validating /properties/query: type: 5 has type "integer", want "string"`},
		{"a wrong type before an unknown property", search, `{"limit":"x","nope":1}`, `validating root: validating /properties/limit: type: x has type "string", want one of "null, integer"`},
		{"everything missing", write, `{}`, `validating root: required: missing properties: ["short" "destination"]`},
		{"one missing", write, `{"short":"x"}`, `validating root: required: missing properties: ["destination"]`},
		{"an unknown property before a missing one", write, `{"destination":"x","extra":1}`, `validating root: unexpected additional properties ["extra"]`},
		{"a number for a name", get, `{"short":5}`, `validating root: validating /properties/short: type: 5 has type "integer", want "string"`},
		{"a list for a name", get, `{"short":["a",1,null,{"b":2}]}`, `validating root: validating /properties/short: type: [a 1 <invalid reflect.Value> map[b:2]] has type "array", want "string"`},
		{"an object for a name", get, `{"short":{"b":2,"a":[true]}}`, `validating root: validating /properties/short: type: map[a:[true] b:2] has type "object", want "string"`},
		{"a boolean for a name", get, `{"short":true}`, `validating root: validating /properties/short: type: true has type "boolean", want "string"`},
		{"a list of arguments", get, `[1,2]`, `unmarshaling arguments: json: cannot unmarshal "[1,2]" into Go value of type map[string]interface {}`},
		{"text for arguments", get, `"x"`, `unmarshaling arguments: json: cannot unmarshal "\"x\"" into Go value of type map[string]interface {}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := validate(c.schema, json.RawMessage(c.arguments))
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != c.want {
				t.Errorf("validate(%s)\n got  %q\n want %q", c.arguments, got, c.want)
			}
		})
	}
}
