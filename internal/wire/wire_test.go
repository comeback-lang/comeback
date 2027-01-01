package wire

import (
	"strconv"
	"strings"
	"testing"
)

// TestCut checks what stands at the start of some bytes.
func TestCut(t *testing.T) {
	for _, c := range []struct {
		name    string
		arrived string
		text    string
		rest    string
		how     Arrival
	}{
		{"nothing", "", "", "", Partly},
		{"half a line", "Content-Le", "", "Content-Le", Partly},
		{"no text yet", "Content-Length: 2\r\n\r\n", "", "Content-Length: 2\r\n\r\n", Partly},
		{"one", "Content-Length: 2\r\n\r\n{}", "{}", "", Whole},
		{"one and the start of another", "Content-Length: 2\r\n\r\n{}Con", "{}", "Con", Whole},
		{"an empty one", "Content-Length: 0\r\n\r\nx", "", "x", Whole},
		{"another line and other letters", "Content-Type: a; charset=utf-8\r\ncontent-length:3\r\n\r\nabc", "abc", "", Whole},
		{"bytes and not letters are counted", "Content-Length: 2\r\n\r\n\u00e9", "\u00e9", "", Whole},
		{"no length", "Content-Type: a\r\n\r\n{}", "", "Content-Type: a\r\n\r\n{}", Broken},
		{"no number", "Content-Length: two\r\n\r\n{}", "", "Content-Length: two\r\n\r\n{}", Broken},
		{"less than nothing", "Content-Length: -1\r\n\r\n{}", "", "Content-Length: -1\r\n\r\n{}", Broken},
		{"more than any message has", "Content-Length: 99999999999\r\n\r\n{}", "", "Content-Length: 99999999999\r\n\r\n{}", Broken},
		{"another protocol", "GET / HTTP/1.1\r\n\r\n", "", "GET / HTTP/1.1\r\n\r\n", Broken},
	} {
		text, rest, how := Cut(c.arrived)
		if text != c.text || rest != c.rest || how != c.how {
			t.Errorf("%s: Cut gives %q, %q, %d", c.name, text, rest, how)
		}
	}
	endless := strings.Repeat("a", 1<<16+1)
	if _, _, how := Cut(endless); how != Broken {
		t.Errorf("a line without an end gives %d", how)
	}
}

// TestFramed: messages that arrive in pieces of any size are the ones that were sent.
func TestFramed(t *testing.T) {
	sent := []string{`{"a": 1}`, "", "\r\n\r\n", strings.Repeat("\u00e9", 200)}
	all := ""
	for _, text := range sent {
		all += Framed(text)
	}
	for size := 1; size <= len(all); size++ {
		got, arrived := []string{}, ""
		for at := 0; at < len(all); at += size {
			arrived += all[at:min(at+size, len(all))]
			for {
				text, rest, how := Cut(arrived)
				if how != Whole {
					break
				}
				got, arrived = append(got, text), rest
			}
		}
		if strings.Join(got, "|") != strings.Join(sent, "|") || arrived != "" {
			t.Fatalf("in pieces of %s bytes: %q, and %q is left", strconv.Itoa(size), got, arrived)
		}
	}
}
