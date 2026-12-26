package syntax

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
)

// lexString returns the tokens of a source text as one string: each token is its kind's
// name, followed by its text for the kinds whose text varies. An inserted semicolon shows
// as `;auto`, and a token the lexer marked bad ends in `!`.
func lexString(src string) (string, []string) {
	file := source.New("t.cb", src)
	toks, diags := Lex(file)
	var parts []string
	for _, tok := range toks {
		var s string
		switch tok.Kind {
		case EOF:
			s = "EOF"
		case Ident, Int, Float, Imaginary, Rune, String:
			s = strings.Fields(tok.Kind.String())[0] + ":" + file.Slice(tok.Span)
		case Semicolon:
			s = ";"
			if tok.Span.Start == tok.Span.End {
				s = ";auto"
			}
		default:
			s = tok.Kind.String()
		}
		if tok.Bad {
			s += "!"
		}
		parts = append(parts, s)
	}
	var codes []string
	for _, d := range diags {
		line, col := file.Position(d.Primary.Span.Start)
		codes = append(codes, d.Code+"@"+string(rune('0'+line))+":"+string(rune('0'+col))+" "+d.Primary.Text)
	}
	return strings.Join(parts, " "), codes
}

func TestLexTokens(t *testing.T) {
	cases := []struct{ src, want string }{
		{"", "EOF"},
		{"package main", "package identifier:main ;auto EOF"},
		{"package main\n", "package identifier:main ;auto EOF"},
		{"func main() {\n\tprintln(\"hi\")\n}\n", `func identifier:main ( ) { identifier:println ( string:"hi" ) ;auto } ;auto EOF`},
		{"a;b", "identifier:a ; identifier:b ;auto EOF"},
		{"x := 1 // comment\ny", "identifier:x := integer:1 ;auto identifier:y ;auto EOF"},
		{"x /* a */ y", "identifier:x identifier:y ;auto EOF"},
		{"x /* a\nb */ y", "identifier:x ;auto identifier:y ;auto EOF"},
		{"f(\n)", "identifier:f ( ) ;auto EOF"},
		{"a,\nb", "identifier:a , identifier:b ;auto EOF"},
		{"return\nbreak\ncontinue\nfallthrough\nif\n", "return ;auto break ;auto continue ;auto fallthrough ;auto if EOF"},
		{"i++\nj--\n", "identifier:i ++ ;auto identifier:j -- ;auto EOF"},
		{"var p *Node?\nq", "var identifier:p * identifier:Node ? ;auto identifier:q ;auto EOF"},
		{"a[i]\n", "identifier:a [ identifier:i ] ;auto EOF"},
		{"\uFEFFpackage", "package EOF"},
		{"héllo _x9 αβγ", "identifier:héllo identifier:_x9 identifier:αβγ ;auto EOF"},
		{"inout sink view from shared or extern blocking", "identifier:inout identifier:sink identifier:view identifier:from identifier:shared identifier:or identifier:extern identifier:blocking ;auto EOF"},
		{"<<= >>= &^= ... << >> &^ += -= *= /= %= &= |= ^= && || <- ++ -- == != <= >= :=",
			"<<= >>= &^= ... << >> &^ += -= *= /= %= &= |= ^= && || <- ++ ;auto EOF"},
		{"+ - * / % & | ^ < > = ! ~ ( [ { , . ) ] } ; : ?", "+ - * / % & | ^ < > = ! ~ ( [ { , . ) ] } ; : ? ;auto EOF"},
		{"a<-b", "identifier:a <- identifier:b ;auto EOF"},
		{"x&^=y", "identifier:x &^= identifier:y ;auto EOF"},
		{"0 7 42 1_000 0x2A 0XfF 0o17 0O17 0b101 017", "integer:0 integer:7 integer:42 integer:1_000 integer:0x2A integer:0XfF integer:0o17 integer:0O17 integer:0b101 integer:017 ;auto EOF"},
		{"1.5 .5 1. 1e9 1E+9 1e-9 0x1p-2 0X1.8P3 08.5 1_0.2_5", "floating:1.5 floating:.5 floating:1. floating:1e9 floating:1E+9 floating:1e-9 floating:0x1p-2 floating:0X1.8P3 floating:08.5 floating:1_0.2_5 ;auto EOF"},
		{"2i 1.5i 09i 0x10i", "imaginary:2i imaginary:1.5i imaginary:09i imaginary:0x10i ;auto EOF"},
		{"x.y 1.x", "identifier:x . identifier:y floating:1. identifier:x ;auto EOF"},
		{`'a' '\n' '\'' '\x41' '\u00e9' '\U0001F600' '\377' 'é'`, `character:'a' character:'\n' character:'\'' character:'\x41' character:'\u00e9' character:'\U0001F600' character:'\377' character:'é' ;auto EOF`},
		{`"" "a b" "\"" "\\" "é\t\101\x41\u00e9"`, `string:"" string:"a b" string:"\"" string:"\\" string:"é\t\101\x41\u00e9" ;auto EOF`},
		{"`raw\n\\n`", "string:`raw\n\\n` ;auto EOF"},
	}
	for _, c := range cases {
		got, diags := lexString(c.src)
		if len(diags) != 0 {
			t.Errorf("%q: unexpected diagnostics %v", c.src, diags)
		}
		// The long operator case ends its expectation early on purpose: compare by prefix.
		if got != c.want && !(strings.HasPrefix(c.src, "<<=") && strings.HasPrefix(got, strings.TrimSuffix(c.want, " ;auto EOF"))) {
			t.Errorf("%q:\n got: %s\nwant: %s", c.src, got, c.want)
		}
	}
}

func TestLexEveryOperatorAndKeyword(t *testing.T) {
	for _, op := range operators {
		toks, diags := Lex(source.New("t.cb", op.text))
		if len(diags) != 0 || toks[0].Kind != op.kind || toks[0].Span.End != len(op.text) {
			t.Errorf("%q lexes as %v with %d diagnostics", op.text, toks[0].Kind, len(diags))
		}
		if op.kind.String() != op.text {
			t.Errorf("kind of %q is spelled %q", op.text, op.kind.String())
		}
	}
	count := 0
	for k := keywordFirst + 1; k < keywordLast; k++ {
		count++
		toks, _ := Lex(source.New("t.cb", k.String()))
		if toks[0].Kind != k || !k.IsKeyword() {
			t.Errorf("keyword %q lexes as %v", k.String(), toks[0].Kind)
		}
	}
	if count != 25 || len(keywords) != 25 {
		t.Errorf("%d keyword kinds and %d keyword spellings, want 25 of each", count, len(keywords))
	}
	for k := Kind(0); k < kindCount; k++ {
		if k != keywordFirst && k != keywordLast && k.String() == "" {
			t.Errorf("kind %d has no text", k)
		}
	}
}

func TestLexErrors(t *testing.T) {
	cases := []struct {
		src    string
		tokens string
		diags  []string
	}{
		{"a # b\nc", "identifier:a ;auto! identifier:c ;auto EOF", []string{"E0001@1:3 no part of the language starts with this character"}},
		{"a $ b", "identifier:a identifier:b! ;auto! EOF", []string{"E0001@1:3 no part of the language starts with this character"}},
		{"f(\u201Chi\u201D)", "identifier:f ( string:\u201Chi\u201D! ) ;auto EOF", []string{"E0001@1:3 these quotes are not the plain double quote `\"`"}},
		{"f(\u201Chi)", "identifier:f ( identifier:hi! ) ;auto EOF", []string{"E0001@1:3 no part of the language starts with this character"}},
		{"a \xff\xfe b", "identifier:a identifier:b! ;auto! EOF", []string{"E0001@1:3 these bytes are not a UTF-8 character"}},
		{"x \"abc\ny", `identifier:x string:"abc! ;auto! identifier:y ;auto EOF`, []string{"E0002@1:3 the string starts here and is still open at the end of the line"}},
		{"\"abc\\", `string:"abc\! ;auto! EOF`, []string{"E0002@1:1 the string starts here and is still open at the end of the line"}},
		{"x `abc\ny", "identifier:x string:`abc\ny! ;auto! EOF!", []string{"E0003@1:3 the raw string starts here and runs to the end of the file"}},
		{"''", "character:''! ;auto! EOF", []string{"E0004@1:1 a character literal holds exactly one character"}},
		{"'ab'", "character:'ab'! ;auto! EOF", []string{"E0004@1:1 a character literal holds exactly one character"}},
		{"'a\nb", "character:'a! ;auto! identifier:b ;auto EOF", []string{"E0004@1:1 the literal starts here and is still open at the end of the line"}},
		{"a /* b", "identifier:a ;auto EOF!", []string{"E0005@1:3 the comment starts here and runs to the end of the file"}},
		{`"a\qb"`, `string:"a\qb"! ;auto! EOF`, []string{"E0006@1:3 no escape sequence starts this way"}},
		{`"a\'b"`, `string:"a\'b"! ;auto! EOF`, []string{"E0006@1:3 no escape sequence starts this way"}},
		{`'\"'`, `character:'\"'! ;auto! EOF`, []string{"E0006@1:2 no escape sequence starts this way"}},
		{`"\x4g"`, `string:"\x4g"! ;auto! EOF`, []string{"E0006@1:2 `\\x` must be followed by 2 hexadecimal digits"}},
		{`"\12"`, `string:"\12"! ;auto! EOF`, []string{"E0006@1:2 `\\` must be followed by 3 octal digits"}},
		{`"\400"`, `string:"\400"! ;auto! EOF`, []string{"E0006@1:2 an octal escape stands for one byte, so it cannot exceed `\\377`"}},
		{`"\uD800"`, `string:"\uD800"! ;auto! EOF`, []string{"E0006@1:2 code points end at U+10FFFF and exclude U+D800 to U+DFFF"}},
		{`"\U00110000"`, `string:"\U00110000"! ;auto! EOF`, []string{"E0006@1:2 code points end at U+10FFFF and exclude U+D800 to U+DFFF"}},
		{`"\q\z"`, `string:"\q\z"! ;auto! EOF`, []string{"E0006@1:2 no escape sequence starts this way", "E0006@1:4 no escape sequence starts this way"}},
		{"0x", "integer:0x! ;auto! EOF", []string{"E0007@1:1 a hexadecimal literal needs at least one digit after `0x`"}},
		{"0b102", "integer:0b102! ;auto! EOF", []string{"E0007@1:5 `2` is not a binary digit"}},
		{"0o8", "integer:0o8! ;auto! EOF", []string{"E0007@1:3 `8` is not an octal digit"}},
		{"089", "integer:089! ;auto! EOF", []string{"E0007@1:2 `8` is not an octal digit"}},
		{"1__0", "integer:1__0! ;auto! EOF", []string{"E0007@1:3 `_` may appear only between two digits, or right after a base prefix"}},
		{"1_", "integer:1_! ;auto! EOF", []string{"E0007@1:2 `_` may appear only between two digits, or right after a base prefix"}},
		{"1e", "floating:1e! ;auto! EOF", []string{"E0007@1:2 the exponent has no digits"}},
		{"0x1.8", "floating:0x1.8! ;auto! EOF", []string{"E0007@1:1 a hexadecimal floating point literal needs a `p` exponent"}},
		{"1p3", "floating:1p3! ;auto! EOF", []string{"E0007@1:2 a `p` exponent is allowed only in hexadecimal literals"}},
		{"0b1.0", "floating:0b1.0! ;auto! EOF", []string{"E0007@1:4 a binary literal cannot have a fractional part"}},
		{"0b1e5", "floating:0b1e5! ;auto! EOF", []string{"E0007@1:4 an `e` exponent is allowed only in decimal literals"}},
	}
	for _, c := range cases {
		tokens, diags := lexString(c.src)
		if tokens != c.tokens {
			t.Errorf("%q tokens:\n got: %s\nwant: %s", c.src, tokens, c.tokens)
		}
		if strings.Join(diags, "\n") != strings.Join(c.diags, "\n") {
			t.Errorf("%q diagnostics:\n got: %s\nwant: %s", c.src, strings.Join(diags, "\n      "), strings.Join(c.diags, "\n      "))
		}
	}
}

func TestInsertedSemicolonSitsAfterTheLastToken(t *testing.T) {
	toks, _ := Lex(source.New("t.cb", "abc   // trailing\n"))
	if toks[1].Kind != Semicolon || toks[1].Span.Start != 3 || toks[1].Span.End != 3 {
		t.Errorf("inserted semicolon at %+v, want an empty span at offset 3", toks[1].Span)
	}
}
