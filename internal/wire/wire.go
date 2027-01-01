// Package wire cuts the messages apart that an editor sends, and frames those that it gets: the Language Server Protocol
// and the Debug Adapter Protocol have the same frame around their messages.
package wire

import (
	"strconv"
	"strings"
)

// largest is the most bytes that a message may have. A client that announces more is not one of this protocol.
const largest = 1 << 30

// Arrival says what stands at the start of the bytes that have arrived.
type Arrival uint8

const (
	Partly Arrival = iota // the beginning of a message
	Whole                 // a message
	Broken                // what is no message
)

// Cut takes the next message off the bytes that have arrived. It returns the text of the message and what is behind it.
// A message is a few lines that say how long it is, an empty line, and that many bytes.
func Cut(arrived string) (string, string, Arrival) {
	end := strings.Index(arrived, "\r\n\r\n")
	if end < 0 {
		if len(arrived) > 1<<16 {
			return "", arrived, Broken
		}
		return "", arrived, Partly
	}
	size := -1
	for _, line := range strings.Split(arrived[:end], "\r\n") {
		name, value, is := strings.Cut(line, ":")
		if !is {
			return "", arrived, Broken
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 || n > largest {
				return "", arrived, Broken
			}
			size = n
		}
	}
	body := arrived[end+4:]
	switch {
	case size < 0:
		return "", arrived, Broken
	case len(body) < size:
		return "", arrived, Partly
	}
	return body[:size], body[size:], Whole
}

// Framed returns the text of a message as it goes over the wire.
func Framed(text string) string {
	return "Content-Length: " + strconv.Itoa(len(text)) + "\r\n\r\n" + text
}
