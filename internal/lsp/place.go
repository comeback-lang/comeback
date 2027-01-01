package lsp

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/json"
	"github.com/comeback-lang/comeback/internal/source"
)

// lines is a text with the places where its lines begin. For the protocol a line ends at a line feed, at a carriage
// return, or at the two together.
type lines struct {
	text   string
	starts []int
}

func linesOf(text string) lines {
	l := lines{text: text, starts: []int{0}}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' || text[i] == '\r' && (i+1 == len(text) || text[i+1] != '\n') {
			l.starts = append(l.starts, i+1)
		}
	}
	return l
}

// position returns the line and the character of an offset, both from 0. Characters are bytes, or, with wide, the units
// of UTF-16.
func (l lines) position(offset int, wide bool) (int, int) {
	offset = min(max(offset, 0), len(l.text))
	low, high := 0, len(l.starts)-1
	for low < high {
		middle := (low + high + 1) / 2
		if l.starts[middle] <= offset {
			low = middle
		} else {
			high = middle - 1
		}
	}
	if !wide {
		return low, offset - l.starts[low]
	}
	units := 0
	for i := l.starts[low]; i < offset; {
		r, size := utf8.DecodeRuneInString(l.text[i:])
		units += unitsOf(r)
		i += size
	}
	return low, units
}

// offset returns the offset of a line and a character. A character past the end of its line is that end, and a line past
// the last one is the end of the text.
func (l lines) offset(line int, character int, wide bool) int {
	if line < 0 {
		return 0
	}
	if line >= len(l.starts) {
		return len(l.text)
	}
	at, end := l.starts[line], len(l.text)
	if line+1 < len(l.starts) {
		end = l.starts[line+1]
	}
	for end > at && (l.text[end-1] == '\n' || l.text[end-1] == '\r') {
		end--
	}
	for units := 0; at < end && units < character; {
		r, size := utf8.DecodeRuneInString(l.text[at:end])
		if wide {
			units += unitsOf(r)
		} else {
			units += size
		}
		at += size
	}
	return at
}

func unitsOf(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// rangeOf returns a span of the text as the protocol writes it.
func (l lines) rangeOf(span source.Span, wide bool) json.Value {
	return json.New().With("start", l.point(span.Start, wide)).With("end", l.point(span.End, wide))
}

func (l lines) point(offset int, wide bool) json.Value {
	line, character := l.position(offset, wide)
	return json.New().With("line", json.Int(line)).With("character", json.Int(character))
}

// spanOf returns the span that a range of the protocol names, and whether it is one.
func (l lines) spanOf(v json.Value, wide bool) (source.Span, bool) {
	start, first := l.offsetOf(v.Get("start"), wide)
	end, second := l.offsetOf(v.Get("end"), wide)
	return source.Span{Start: start, End: max(start, end)}, first && second
}

func (l lines) offsetOf(v json.Value, wide bool) (int, bool) {
	line, first := v.Get("line").Int()
	character, second := v.Get("character").Int()
	return l.offset(line, character, wide), first && second
}

// pathOf returns the path of the file that a URI names, and whether it names one of this machine.
func pathOf(uri string) (string, bool) {
	const scheme = "file://"
	if len(uri) < len(scheme) || !strings.EqualFold(uri[:len(scheme)], scheme) {
		return "", false
	}
	rest := uri[len(scheme):]
	if slash := strings.Index(rest, "/"); slash >= 0 && (slash == 0 || strings.EqualFold(rest[:slash], "localhost")) {
		rest = rest[slash:]
	} else {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(rest); i++ {
		if rest[i] == '%' && i+2 < len(rest) {
			if n, err := strconv.ParseUint(rest[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		b.WriteByte(rest[i])
	}
	return filepath.Clean(b.String()), true
}

// uriOf returns the URI of a file by its path from the root.
func uriOf(path string) string {
	const plain = "/-._~!$&'()*+,;=@"
	var b strings.Builder
	b.WriteString("file://")
	for i := 0; i < len(path); i++ {
		c := path[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte(plain, c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c)+0x100, 16)[1:]))
		}
	}
	return b.String()
}
