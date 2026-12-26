package syntax

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

const byteOrderMark = '\uFEFF'

// notText is what no source file may hold, wherever it stands, also in a string and in a comment.
// Editors show nothing of it, or something else.
type notText int

const (
	isText notText = iota
	notUTF8
	zeroByte
	lostMark // a byte order mark that is not at the start of the file
	kindsOfText
)

func kindOf(r rune, width int) notText {
	switch {
	case r == utf8.RuneError && width <= 1:
		return notUTF8
	case r == 0:
		return zeroByte
	case r == byteOrderMark:
		return lostMark
	}
	return isText
}

// utf16 reports a file that is written in UTF-16, as some tools for Windows do. Every second byte
// of its text is zero, so nothing else can be said of it.
func (l *lexer) utf16() bool {
	if !strings.HasPrefix(l.src, "\xFF\xFE") && !strings.HasPrefix(l.src, "\xFE\xFF") {
		return false
	}
	l.report(diag.Diagnostic{
		Code:    diag.UnexpectedCharacter,
		Message: "the file is written in UTF-16, and source is UTF-8",
		Primary: diag.Label{Span: source.Span{Start: 0, End: 2}, Text: "these two bytes begin a file in UTF-16"},
		Help:    []string{"save the file with UTF-8 encoding"},
	})
	return true
}

// checkText reports what the file holds that is not text, once the tokens are known: what helps
// depends on where it stands. Of each kind the first few places are reported, and the last of these
// says how many there are.
func (l *lexer) checkText(from int) {
	const most = 3
	found, last := [kindsOfText]int{}, [kindsOfText]int{}
	at := 0 // the token that comes next
	for i := from; i < len(l.src); {
		if c := l.src[i]; c != 0 && c < utf8.RuneSelf {
			i++
			continue
		}
		r, width := utf8.DecodeRuneInString(l.src[i:])
		kind := kindOf(r, width)
		start := i
		i += width
		if kind == isText {
			continue
		}
		for i < len(l.src) {
			next, w := utf8.DecodeRuneInString(l.src[i:])
			if kindOf(next, w) != kind {
				break
			}
			i += w
		}
		found[kind]++
		if found[kind] > most {
			continue
		}
		for at < len(l.toks) && l.toks[at].Span.End <= start {
			at++
		}
		quote := byte(0)
		if at < len(l.toks) && l.toks[at].Span.Start < start {
			switch in := l.toks[at]; in.Kind {
			case String:
				quote = l.src[in.Span.Start]
			case Rune:
				if in.Span.Start+1 == start && l.byteAt(i) == '\'' {
					quote = '\'' // beside another character it is one too many
				}
			}
		}
		last[kind] = len(l.diags)
		l.report(l.notTextAt(kind, source.Span{Start: start, End: i}, quote))
	}
	for kind, n := range found {
		if n > most {
			d := &l.diags[last[kind]]
			d.Notes = append(d.Notes, "the file has "+strconv.Itoa(n-most)+" more such places")
		}
	}
}

// notTextAt returns the message for a stretch that is not text. quote is how the literal begins
// that it stands in, or 0 outside of one.
func (l *lexer) notTextAt(kind notText, span source.Span, quote byte) diag.Diagnostic {
	d := diag.Diagnostic{Code: diag.UnexpectedCharacter, Primary: diag.Label{Span: span}}
	written := escaped(l.src[span.Start:span.End], kind)
	switch kind {
	case notUTF8:
		d.Message = "source is not valid UTF-8"
		d.Primary.Text = "these bytes are not a UTF-8 character"
		if span.End-span.Start == 1 {
			d.Primary.Text = "this byte is not a UTF-8 character"
		}
		d.Help = []string{"save the file with UTF-8 encoding"}
		if quote == '"' || quote == '\'' {
			d.Help = append(d.Help, "for a byte that is no text, write an escape sequence: `"+written+"`")
		}
		return d
	case zeroByte:
		d.Message = "source holds a zero byte"
		d.Primary.Text = "this is the character U+0000, which is no part of a text and which most tools do not show"
	case lostMark:
		d.Message = "source holds a byte order mark that is not at the start of the file"
		d.Primary.Text = "this is the character U+FEFF, which nothing shows"
	}
	if quote != '`' && l.src[max(span.Start-1, 0)] == '\\' {
		quote = 0 // an escape sequence begins already
	}
	switch quote {
	case '"', '\'':
		d.Fixes = []diag.Fix{{Span: span, Replacement: written, Text: "write it as an escape sequence"}}
	case '`':
		d.Help = []string{"a raw string cannot hold it: write it between double quotes, as `" + written + "`"}
	default:
		d.Fixes = []diag.Fix{{Span: span, Text: "take it out"}}
	}
	return d
}

// escaped writes a stretch that is not text the way a string literal can hold it.
func escaped(text string, kind notText) string {
	const digits = "0123456789abcdef"
	if kind == lostMark {
		return strings.Repeat(`\uFEFF`, len(text)/len(string(byteOrderMark)))
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		b.WriteString(`\x`)
		b.WriteByte(digits[text[i]>>4])
		b.WriteByte(digits[text[i]&15])
	}
	return b.String()
}
