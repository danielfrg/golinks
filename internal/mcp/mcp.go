// Package mcp is the MCP endpoint: JSON-RPC messages over HTTP POST, one answer per request,
// no sessions. It is written by hand because what it answers (its initialize, the empty
// resources and prompts, ids echoed exactly as sent, the wording of refused arguments) is
// what agents already rely on.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
)

// MaxBody is the most an MCP request may send.
const MaxBody = 1 << 20

// Newest first; a client that asks for one of these gets it, and any other gets the newest.
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const invalidParams = -32602

// Answer is what one POST is answered with.
type Answer struct {
	// Body is a JSON-RPC answer, or a list of them for a batch. It is nil when there was
	// nothing to answer: the request held only notifications.
	Body []byte
	// Refused is why the request is not handled, in plain text.
	Refused string
}

// Handle answers a POST body: one JSON-RPC message, or a batch of them.
func Handle(ctx context.Context, body []byte, readOnly bool) Answer {
	var raw json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return Answer{Refused: "malformed payload: unmarshaling jsonrpc message: " + err.Error()}
	}

	var batch []json.RawMessage
	if bytes.HasPrefix(bytes.TrimLeft(raw, " \t\r\n"), []byte("[")) {
		if err := json.Unmarshal(raw, &batch); err != nil {
			return Answer{Refused: "malformed payload: unmarshaling jsonrpc message: " + err.Error()}
		}
		var answers []jsontext.Value
		for _, message := range batch {
			answered, refused := answer(ctx, message, readOnly)
			if refused != "" {
				return Answer{Refused: refused}
			}
			if answered != nil {
				answers = append(answers, answered)
			}
		}
		if len(answers) == 0 {
			return Answer{}
		}

		return Answer{Body: encode(answers)}
	}

	answered, refused := answer(ctx, raw, readOnly)

	return Answer{Body: answered, Refused: refused}
}

// answer gives the answer to one message, nil for a notification, or why it is not handled.
func answer(ctx context.Context, raw json.RawMessage, readOnly bool) (jsontext.Value, string) {
	// A message that is not an object, or whose method is not text, is one with no method.
	var message map[string]json.RawMessage
	_ = json.Unmarshal(raw, &message)
	var method string
	_ = json.Unmarshal(message["method"], &method)
	if len(message["id"]) == 0 || string(message["id"]) == "null" {
		return nil, ""
	}
	id, params := compact(message["id"]), message["params"]

	switch method {
	case "initialize":
		return result(id, initialize(params)), ""
	case "ping", "logging/setLevel":
		return result(id, struct{}{}), ""
	case "tools/list":
		if hasCursor(params) {
			return failure(id, invalidParams, "invalid params"), ""
		}

		return result(id, toolList{Tools: definitions(readOnly), CacheScope: "public"}), ""
	case "resources/list":
		return result(id, resourceList{Resources: []struct{}{}, CacheScope: "public"}), ""
	case "prompts/list":
		return result(id, promptList{Prompts: []struct{}{}, CacheScope: "public"}), ""
	case "tools/call":
		return call(ctx, id, params, readOnly), ""
	}

	return nil, fmt.Sprintf("JSON RPC not handled: %s unsupported", strconv.Quote(method))
}

type toolList struct {
	Tools      []definition `json:"tools"`
	CacheScope string       `json:"cacheScope"`
	TTL        int          `json:"ttlMs"`
}

type resourceList struct {
	Resources  []struct{} `json:"resources"`
	CacheScope string     `json:"cacheScope"`
	TTL        int        `json:"ttlMs"`
}

type promptList struct {
	Prompts    []struct{} `json:"prompts"`
	CacheScope string     `json:"cacheScope"`
	TTL        int        `json:"ttlMs"`
}

func hasCursor(params json.RawMessage) bool {
	var sent struct {
		Cursor json.RawMessage `json:"cursor"`
	}
	_ = json.Unmarshal(params, &sent)

	return len(sent.Cursor) > 0 && string(sent.Cursor) != "null"
}

type initialized struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Logging struct{} `json:"logging"`
		Tools   struct {
			ListChanged bool `json:"listChanged"`
		} `json:"tools"`
	} `json:"capabilities"`
	ServerInfo struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"serverInfo"`
}

func initialize(params json.RawMessage) initialized {
	var asked struct {
		ProtocolVersion json.RawMessage `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &asked)
	var version string
	_ = json.Unmarshal(asked.ProtocolVersion, &version)
	if !slices.Contains(protocolVersions, version) {
		version = protocolVersions[0]
	}

	var answer initialized
	answer.ProtocolVersion = version
	answer.Capabilities.Tools.ListChanged = true
	answer.ServerInfo.Name, answer.ServerInfo.Version = "golinks", "0.1.0"

	return answer
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callResult struct {
	Content           []content `json:"content"`
	StructuredContent any       `json:"structuredContent,omitempty"`
	IsError           bool      `json:"isError,omitzero"`
}

func call(ctx context.Context, id jsontext.Value, params json.RawMessage, readOnly bool) jsontext.Value {
	var sent struct {
		Name      json.RawMessage `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	_ = json.Unmarshal(params, &sent)
	var name string
	_ = json.Unmarshal(sent.Name, &name)
	if len(sent.Arguments) == 0 || string(sent.Arguments) == "null" {
		sent.Arguments = json.RawMessage("{}")
	}

	tool := find(name, readOnly)
	if tool == nil {
		return failure(id, invalidParams, "unknown tool "+strconv.Quote(name))
	}
	arguments, err := validate(tool.input, sent.Arguments)
	if err != nil {
		return result(id, failed(`validating "arguments": `+err.Error()))
	}
	output, err := tool.run(ctx, arguments)
	if err != nil {
		return result(id, failed(err.Error()))
	}
	// The text is the same output, written the way the exports are: with <, > and & escaped.
	text, err := json.Marshal(output)
	if err != nil {
		return result(id, failed(unavailable))
	}

	return result(id, callResult{Content: []content{{Type: "text", Text: string(text)}}, StructuredContent: output})
}

// failed is a tool error the agent reads and can act on.
func failed(text string) callResult {
	return callResult{Content: []content{{Type: "text", Text: text}}, IsError: true}
}

func result(id jsontext.Value, value any) jsontext.Value {
	return encode(struct {
		JSONRPC string         `json:"jsonrpc"`
		ID      jsontext.Value `json:"id"`
		Result  any            `json:"result"`
	}{"2.0", id, value})
}

func failure(id jsontext.Value, code int, text string) jsontext.Value {
	type rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}

	return encode(struct {
		JSONRPC string         `json:"jsonrpc"`
		ID      jsontext.Value `json:"id"`
		Error   rpcError       `json:"error"`
	}{"2.0", id, rpcError{code, text}})
}

func encode(value any) jsontext.Value {
	out, err := jsonv2.Marshal(value, jsontext.EscapeForHTML(false), jsontext.EscapeForJS(false))
	if err != nil {
		return jsontext.Value(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"internal error"}}`)
	}

	return out
}

func compact(raw json.RawMessage) jsontext.Value {
	value := jsontext.Value(slices.Clone(raw))
	_ = value.Compact()

	return value
}
