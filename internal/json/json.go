// Package json reads and writes JSON as values, without reflection: what the language server says and hears.
package json

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind says what a value is.
type Kind uint8

// The kinds of value. Missing is what an object has under a name that it does not have.
const (
	Missing Kind = iota
	Null
	Bool
	Number
	String
	Array
	Object
)

// Value is one JSON value.
type Value struct {
	Kind  Kind
	Text  string   // of a string what it says, and of a number how it is written
	True  bool     // of a truth value
	Items []Value  // the elements of an array, or the values of an object
	Names []string // the names in an object, one for each of Items
}

// maxDepth is how deep values may lie in each other: nothing that is meant lies deeper.
const maxDepth = 500

// Get returns what an object has under a name, or a value of the kind Missing.
func (v Value) Get(name string) Value {
	if v.Kind == Object {
		for i, n := range v.Names {
			if n == name {
				return v.Items[i]
			}
		}
	}
	return Value{}
}

// At returns what lies under several names, each in what the one before it has.
func (v Value) At(names ...string) Value {
	for _, name := range names {
		v = v.Get(name)
	}
	return v
}

// Int returns a whole number, and whether the value is one that an int can hold.
func (v Value) Int() (int, bool) {
	if v.Kind != Number {
		return 0, false
	}
	n, err := strconv.Atoi(v.Text)
	if err != nil {
		f, wrong := strconv.ParseFloat(v.Text, 64)
		if wrong != nil || f != float64(int(f)) || f > 1<<52 || f < -(1<<52) {
			return 0, false
		}
		n = int(f)
	}
	return n, true
}

// Str makes a string.
func Str(text string) Value { return Value{Kind: String, Text: text} }

// Int makes a whole number.
func Int(n int) Value { return Value{Kind: Number, Text: strconv.Itoa(n)} }

// Flag makes a truth value.
func Flag(is bool) Value { return Value{Kind: Bool, True: is} }

// Nothing makes null.
func Nothing() Value { return Value{Kind: Null} }

// List makes an array.
func List(items []Value) Value { return Value{Kind: Array, Items: items} }

// Strings makes an array of strings.
func Strings(texts []string) Value {
	items := []Value{}
	for _, t := range texts {
		items = append(items, Str(t))
	}
	return List(items)
}

// New makes an object with nothing in it.
func New() Value { return Value{Kind: Object, Items: []Value{}, Names: []string{}} }

// With returns an object with one more name in it.
func (v Value) With(name string, item Value) Value {
	out := Value{Kind: Object, Items: []Value{}, Names: []string{}}
	out.Items = append(out.Items, v.Items...)
	out.Items = append(out.Items, item)
	out.Names = append(out.Names, v.Names...)
	out.Names = append(out.Names, name)
	return out
}

// Write returns a value as JSON, on one line.
func (v Value) Write() string {
	var b strings.Builder
	v.write(&b)
	return b.String()
}

func (v Value) write(b *strings.Builder) {
	switch v.Kind {
	case Bool:
		b.WriteString(strconv.FormatBool(v.True))
	case Number:
		b.WriteString(v.Text)
	case String:
		quote(b, v.Text)
	case Array:
		b.WriteString("[")
		for i, item := range v.Items {
			if i > 0 {
				b.WriteString(",")
			}
			item.write(b)
		}
		b.WriteString("]")
	case Object:
		b.WriteString("{")
		for i, item := range v.Items {
			if i > 0 {
				b.WriteString(",")
			}
			quote(b, v.Names[i])
			b.WriteString(":")
			item.write(b)
		}
		b.WriteString("}")
	default:
		b.WriteString("null")
	}
}

// quote writes a string. What is no UTF-8 is written as U+FFFD.
func quote(b *strings.Builder, text string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	plain := 0
	for i := 0; i < len(text); {
		c := text[i]
		if c >= utf8.RuneSelf {
			r, width := utf8.DecodeRuneInString(text[i:])
			if r == utf8.RuneError && width == 1 {
				b.WriteString(text[plain:i] + "\uFFFD")
				plain = i + 1
			}
			i += width
			continue
		}
		escape := ""
		switch {
		case c == '"':
			escape = `\"`
		case c == '\\':
			escape = `\\`
		case c == '\n':
			escape = `\n`
		case c == '\r':
			escape = `\r`
		case c == '\t':
			escape = `\t`
		case c < 0x20 || c == 0x7f:
			escape = `\u00` + string(hex[c>>4]) + string(hex[c&15])
		}
		i++
		if escape != "" {
			b.WriteString(text[plain:i-1] + escape)
			plain = i
		}
	}
	b.WriteString(text[plain:])
	b.WriteByte('"')
}

// reader reads one text.
type reader struct {
	text string
	at   int
}

// Parse reads a text that holds one value and nothing else.
func Parse(text string) (Value, error) {
	r := reader{text: text}
	v, err := r.value(0)
	if err != nil {
		return Value{}, err
	}
	r.blanks()
	if r.at < len(text) {
		return Value{}, r.wrong("nothing more was expected")
	}
	return v, nil
}

func (r *reader) wrong(what string) error {
	return errors.New(what + " at byte " + strconv.Itoa(r.at))
}

func (r *reader) blanks() {
	for r.at < len(r.text) && (r.text[r.at] == ' ' || r.text[r.at] == '\t' || r.text[r.at] == '\n' || r.text[r.at] == '\r') {
		r.at++
	}
}

// next goes past a character, and reports whether it was the one there.
func (r *reader) next(c byte) bool {
	r.blanks()
	if r.at < len(r.text) && r.text[r.at] == c {
		r.at++
		return true
	}
	return false
}

func (r *reader) word(word string, v Value) (Value, error) {
	if !strings.HasPrefix(r.text[r.at:], word) {
		return Value{}, r.wrong("no JSON value")
	}
	r.at += len(word)
	return v, nil
}

func (r *reader) value(depth int) (Value, error) {
	r.blanks()
	if r.at >= len(r.text) {
		return Value{}, r.wrong("a value was expected, and the text ends")
	}
	if depth > maxDepth {
		return Value{}, r.wrong("the values lie too deep in each other")
	}
	switch c := r.text[r.at]; {
	case c == 'n':
		return r.word("null", Nothing())
	case c == 't':
		return r.word("true", Flag(true))
	case c == 'f':
		return r.word("false", Flag(false))
	case c == '"':
		text, err := r.str()
		if err != nil {
			return Value{}, err
		}
		return Str(text), nil
	case c == '[':
		return r.array(depth)
	case c == '{':
		return r.object(depth)
	case c == '-' || c >= '0' && c <= '9':
		return r.number()
	}
	return Value{}, r.wrong("no JSON value")
}

func (r *reader) array(depth int) (Value, error) {
	r.at++
	items := []Value{}
	if r.next(']') {
		return List(items), nil
	}
	for {
		item, err := r.value(depth + 1)
		if err != nil {
			return Value{}, err
		}
		items = append(items, item)
		if r.next(']') {
			return List(items), nil
		}
		if !r.next(',') {
			return Value{}, r.wrong("`,` or `]` was expected")
		}
	}
}

func (r *reader) object(depth int) (Value, error) {
	r.at++
	out := New()
	if r.next('}') {
		return out, nil
	}
	for {
		r.blanks()
		if r.at >= len(r.text) || r.text[r.at] != '"' {
			return Value{}, r.wrong("a name was expected")
		}
		name, err := r.str()
		if err != nil {
			return Value{}, err
		}
		if !r.next(':') {
			return Value{}, r.wrong("`:` was expected")
		}
		item, err := r.value(depth + 1)
		if err != nil {
			return Value{}, err
		}
		out.Names = append(out.Names, name)
		out.Items = append(out.Items, item)
		if r.next('}') {
			return out, nil
		}
		if !r.next(',') {
			return Value{}, r.wrong("`,` or `}` was expected")
		}
	}
}

func (r *reader) digits() int {
	n := 0
	for r.at < len(r.text) && r.text[r.at] >= '0' && r.text[r.at] <= '9' {
		r.at++
		n++
	}
	return n
}

func (r *reader) number() (Value, error) {
	start := r.at
	if r.text[r.at] == '-' {
		r.at++
	}
	first := r.at
	n := r.digits()
	if n == 0 || n > 1 && r.text[first] == '0' {
		return Value{}, r.wrong("no number")
	}
	if r.at < len(r.text) && r.text[r.at] == '.' {
		r.at++
		if r.digits() == 0 {
			return Value{}, r.wrong("a digit was expected")
		}
	}
	if r.at < len(r.text) && (r.text[r.at] == 'e' || r.text[r.at] == 'E') {
		r.at++
		if r.at < len(r.text) && (r.text[r.at] == '+' || r.text[r.at] == '-') {
			r.at++
		}
		if r.digits() == 0 {
			return Value{}, r.wrong("a digit was expected")
		}
	}
	return Value{Kind: Number, Text: r.text[start:r.at]}, nil
}

// str reads a string, from its first quotation mark to behind its last.
func (r *reader) str() (string, error) {
	r.at++
	start := r.at
	for r.at < len(r.text) && r.text[r.at] != '"' && r.text[r.at] != '\\' && r.text[r.at] >= 0x20 {
		r.at++
	}
	if r.at < len(r.text) && r.text[r.at] == '"' {
		r.at++
		return r.text[start : r.at-1], nil
	}
	var b strings.Builder
	b.WriteString(r.text[start:r.at])
	for r.at < len(r.text) {
		c := r.text[r.at]
		r.at++
		switch {
		case c == '"':
			return b.String(), nil
		case c < 0x20:
			r.at--
			return "", r.wrong("a character that a string cannot hold as it is")
		case c != '\\':
			b.WriteByte(c)
		default:
			if err := r.escape(&b); err != nil {
				return "", err
			}
		}
	}
	return "", r.wrong("the text ends in a string")
}

// escape reads what stands behind a `\`.
func (r *reader) escape(b *strings.Builder) error {
	if r.at >= len(r.text) {
		return r.wrong("the text ends in a string")
	}
	c := r.text[r.at]
	r.at++
	switch c {
	case '"', '\\', '/':
		b.WriteByte(c)
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case 'n':
		b.WriteByte('\n')
	case 'r':
		b.WriteByte('\r')
	case 't':
		b.WriteByte('\t')
	case 'u':
		one, ok := r.unit()
		if !ok {
			return r.wrong("four hexadecimal digits were expected")
		}
		// A character beyond the first 65,536 is written as two halves. A half that stands alone is none.
		if one >= 0xD800 && one < 0xDC00 && strings.HasPrefix(r.text[r.at:], `\u`) {
			before := r.at
			r.at += 2
			if two, is := r.unit(); is && two >= 0xDC00 && two < 0xE000 {
				b.WriteRune(rune(0x10000 + (one-0xD800)<<10 + (two - 0xDC00)))
				return nil
			}
			r.at = before
		}
		b.WriteRune(rune(one)) // U+FFFD for a half
	default:
		return r.wrong("no such escape")
	}
	return nil
}

// unit reads four hexadecimal digits.
func (r *reader) unit() (int, bool) {
	if r.at+4 > len(r.text) {
		return 0, false
	}
	n, err := strconv.ParseUint(r.text[r.at:r.at+4], 16, 16)
	if err != nil || r.text[r.at] == '+' {
		return 0, false
	}
	r.at += 4
	return int(n), true
}
