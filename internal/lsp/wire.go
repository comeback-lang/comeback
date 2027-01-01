package lsp

import "github.com/comeback-lang/comeback/internal/json"

// The numbers of the errors that the protocol knows.
const (
	parseError       = -32700
	invalidRequest   = -32600
	methodNotFound   = -32601
	invalidParams    = -32602
	notInitialized   = -32002
	requestCancelled = -32800
	contentModified  = -32801
	serverCancelled  = -32802
	requestFailed    = -32803
)

// message is one that arrived.
type message struct {
	method string
	params json.Value
	id     json.Value
	asks   bool // it has a number, so it waits for an answer
}

// read returns the message that a text holds, or the number of what is wrong with it.
func read(text string) (message, int) {
	v, err := json.Parse(text)
	if err != nil {
		return message{}, parseError
	}
	m := message{method: v.Get("method").Text, params: v.Get("params"), id: v.Get("id")}
	m.asks = m.id.Kind == json.Number || m.id.Kind == json.String
	if v.Kind != json.Object || m.method == "" && !m.asks {
		return m, invalidRequest
	}
	return m, 0
}

func answer(id json.Value, result json.Value) json.Value {
	return json.New().With("jsonrpc", json.Str("2.0")).With("id", id).With("result", result)
}

func refusal(id json.Value, code int, why string) json.Value {
	wrong := json.New().With("code", json.Int(code)).With("message", json.Str(why))
	return json.New().With("jsonrpc", json.Str("2.0")).With("id", id).With("error", wrong)
}

func notice(method string, params json.Value) json.Value {
	return json.New().With("jsonrpc", json.Str("2.0")).With("method", json.Str(method)).With("params", params)
}
