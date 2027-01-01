package lsp

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/json"
)

// largest is the most bytes that a message may have. A client that announces more is not one of this protocol.
const largest = 1 << 30

// arrival says what stands at the start of the bytes that have arrived.
type arrival uint8

const (
	partly arrival = iota // the beginning of a message
	whole                 // a message
	broken                // what is no message
)

// cut takes the next message off the bytes that have arrived. It returns the text of the message and what is behind it.
// A message is a few lines that say how long it is, an empty line, and that many bytes.
func cut(arrived string) (string, string, arrival) {
	end := strings.Index(arrived, "\r\n\r\n")
	if end < 0 {
		if len(arrived) > 1<<16 {
			return "", arrived, broken
		}
		return "", arrived, partly
	}
	size := -1
	for _, line := range strings.Split(arrived[:end], "\r\n") {
		name, value, is := strings.Cut(line, ":")
		if !is {
			return "", arrived, broken
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 || n > largest {
				return "", arrived, broken
			}
			size = n
		}
	}
	body := arrived[end+4:]
	switch {
	case size < 0:
		return "", arrived, broken
	case len(body) < size:
		return "", arrived, partly
	}
	return body[:size], body[size:], whole
}

// framed returns a message as it goes over the wire.
func framed(message json.Value) string {
	text := message.Write()
	return "Content-Length: " + strconv.Itoa(len(text)) + "\r\n\r\n" + text
}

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
