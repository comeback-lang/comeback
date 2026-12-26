package syntax

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// whatHelps writes the help and the fixes of a message on one line.
func whatHelps(d diag.Diagnostic) string {
	parts := append([]string{}, d.Help...)
	for _, f := range d.Fixes {
		parts = append(parts, f.Text+" ["+f.Replacement+"]")
	}
	return strings.Join(parts, "; ")
}

// repaired applies the fixes of the messages to the text, the last one first.
func repaired(src string, diags []diag.Diagnostic) string {
	for i := len(diags) - 1; i >= 0; i-- {
		for _, f := range diags[i].Fixes {
			src = src[:f.Span.Start] + f.Replacement + src[f.Span.End:]
		}
	}
	return src
}

// What is not text is reported once wherever it stands, and what helps depends on the place.
func TestWhatIsNotText(t *testing.T) {
	const (
		utf8   = "save the file with UTF-8 encoding"
		escape = "write it as an escape sequence "
		out    = "take it out []"
	)
	cases := []struct {
		name  string
		src   string
		want  string // the message
		at    string // the stretch it shows
		helps string
	}{
		{"zero byte in a string", "x(\"a\x00b\")", "source holds a zero byte", "\x00", escape + `[\x00]`},
		{"zero bytes in a string", "x(\"a\x00\x00b\")", "source holds a zero byte", "\x00\x00", escape + `[\x00\x00]`},
		{"zero byte in a character", "x('\x00')", "source holds a zero byte", "\x00", escape + `[\x00]`},
		{"zero byte beside a character", "x('a\x00')", "source holds a zero byte", "\x00", out},
		{"mark before a character", "x('\uFEFFa')", "source holds a byte order mark that is not at the start of the file", "\uFEFF", out},
		{"zero byte in a raw string", "x(`a\x00b`)", "source holds a zero byte", "\x00",
			"a raw string cannot hold it: write it between double quotes, as `\\x00`"},
		{"zero byte in a comment", "x // a\x00b", "source holds a zero byte", "\x00", out},
		{"zero byte in a block comment", "x /* a\x00b */", "source holds a zero byte", "\x00", out},
		{"zero byte in code", "x(\x00 1)", "source holds a zero byte", "\x00", out},
		{"zero byte in a name", "x\x00y", "source holds a zero byte", "\x00", out},
		{"zero byte at the end", "x\n\x00", "source holds a zero byte", "\x00", out},
		{"mark in a string", "x(\"a\uFEFFb\")", "source holds a byte order mark that is not at the start of the file", "\uFEFF",
			escape + `[\uFEFF]`},
		{"mark in a comment", "x // \uFEFF", "source holds a byte order mark that is not at the start of the file", "\uFEFF", out},
		{"mark in code", "x(\uFEFF1)", "source holds a byte order mark that is not at the start of the file", "\uFEFF", out},
		{"two marks at the start", "\uFEFF\uFEFFx", "source holds a byte order mark that is not at the start of the file", "\uFEFF", out},
		{"byte in a string", "x(\"a\xffb\")", "source is not valid UTF-8", "\xff",
			utf8 + "; for a byte that is no text, write an escape sequence: `\\xff`"},
		{"bytes in a character", "x('\xe2\x82')", "source is not valid UTF-8", "\xe2\x82",
			utf8 + "; for a byte that is no text, write an escape sequence: `\\xe2\\x82`"},
		{"byte in a raw string", "x(`\xff`)", "source is not valid UTF-8", "\xff", utf8},
		{"byte in a comment", "x // caff\xe8", "source is not valid UTF-8", "\xe8", utf8},
		{"byte in a name", "caff\xe8", "source is not valid UTF-8", "\xe8", utf8},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, diags := Lex(source.New("t.cb", c.src))
			if len(diags) != 1 {
				t.Fatalf("%d messages, want one: %+v", len(diags), diags)
			}
			d := diags[0]
			if at := c.src[d.Primary.Span.Start:d.Primary.Span.End]; d.Code != diag.UnexpectedCharacter || d.Message != c.want || at != c.at {
				t.Errorf("%s: %s at %q, want %s at %q", d.Code, d.Message, at, c.want, c.at)
			}
			if got := whatHelps(d); got != c.helps {
				t.Errorf("what helps:\n got: %s\nwant: %s", got, c.helps)
			}
			if len(d.Fixes) == 0 {
				return
			}
			if _, again := Lex(source.New("t.cb", repaired(c.src, diags))); len(again) != 0 {
				t.Errorf("the program with the fix has %+v", again)
			}
		})
	}
}

// A backslash in front of a zero byte begins an escape sequence, and the byte is taken out: with
// an escape sequence in its place there would be two backslashes, and other text after them.
func TestWhatIsNotTextBehindABackslash(t *testing.T) {
	src := "x(\"\\\x00n\")"
	_, diags := Lex(source.New("t.cb", src))
	if got := repaired(src, diags); got != `x("\n")` {
		t.Errorf("the program with the fix is %q", got)
	}
}

// A file saved in another encoding holds hundreds of such places.
func TestOfManyPlacesTheFirstAreReported(t *testing.T) {
	src := "// \xe8\n// \xe8\n// \x00\n// \xe8\n// \xe8\n// \xe8\n"
	_, diags := Lex(source.New("t.cb", src))
	var got []string
	for _, d := range diags {
		got = append(got, d.Message+strings.Join(d.Notes, ""))
	}
	want := []string{"source is not valid UTF-8", "source is not valid UTF-8", "source holds a zero byte",
		"source is not valid UTF-8the file has 2 more such places"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("messages:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAFileInUTF16(t *testing.T) {
	for _, src := range []string{"\xff\xfep\x00", "\xfe\xff\x00p"} {
		toks, diags := Lex(source.New("t.cb", src))
		if len(toks) != 1 || toks[0].Kind != EOF || !toks[0].Bad {
			t.Errorf("%q has the tokens %+v, want a bad end of the file alone", src, toks)
		}
		if len(diags) != 1 || diags[0].Message != "the file is written in UTF-16, and source is UTF-8" {
			t.Errorf("%q has the messages %+v", src, diags)
		}
	}
}

// What only looks like it is text.
func TestWhatIsText(t *testing.T) {
	for _, src := range []string{"\uFEFFx", "x(\"\uFFFD\")", "// \u200B caffè \U0001F600", `x("\x00\uFEFF\xff")`} {
		if _, diags := Lex(source.New("t.cb", src)); len(diags) != 0 {
			t.Errorf("%q has the messages %+v", src, diags)
		}
	}
}
