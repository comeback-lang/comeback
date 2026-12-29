package syntax

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
)

// classified renders the tokens of a program as `text class`, one a line.
func classified(t *testing.T, text string) string {
	t.Helper()
	file := source.New("c.cb", text)
	toks, diags := Classify(file)
	if len(diags) > 0 {
		t.Fatalf("the program has a mistake: %s", diags[0].Message)
	}
	lines := []string{}
	for _, tok := range toks {
		lines = append(lines, file.Slice(tok.Span)+" "+tok.Class.String())
	}
	return strings.Join(lines, "\n")
}

func TestClassifyEveryClass(t *testing.T) {
	text := "// Package c.\npackage c\n\n/* two\nlines */\nfunc f(n int, s string, r rune) (float64, int) {\n" +
		"\treturn 1.5e3, 0o17\n}\n\nfunc g() {\n\tx := 0x_1F + 'a' + len(`raw`) + len(\"s\\n\")\n\tx++\n}\n"
	want := []string{
		"// Package c. comment", "package keyword", "c name",
		"/* two\nlines */ comment",
		"func keyword", "f name", "( punctuation", "n name", "int name", ", punctuation",
		"s name", "string name", ", punctuation", "r name", "rune name", ") punctuation",
		"( punctuation", "float64 name", ", punctuation", "int name", ") punctuation",
		"{ punctuation", "return keyword", "1.5e3 number.float", ", punctuation",
		"0o17 number.int", "} punctuation",
		"func keyword", "g name", "( punctuation", ") punctuation", "{ punctuation",
		"x name", ":= operator", "0x_1F number.int", "+ operator", "'a' rune", "+ operator",
		"len name", "( punctuation", "`raw` string.raw", ") punctuation", "+ operator",
		"len name", "( punctuation", "\"s\\n\" string", ") punctuation",
		"x name", "++ operator", "} punctuation",
	}
	if got := classified(t, text); got != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

// A contextual word is a keyword only where the parser reads it as one.
func TestClassifyContextualWords(t *testing.T) {
	text := "package c\n\nfunc take(sink []int) {}\n\nfunc grow(xs inout var []int, ys sink []int) {}\n\n" +
		"func (b inout Box) Set(or int) {}\n\nfunc find() int? {\n\treturn none\n}\n\n" +
		"func use() int {\n\tor := 1\n\tn := find() or { or }\n\treturn n\n}\n"
	got := classified(t, text)
	for _, line := range []string{
		"sink name\n[ punctuation",                      // (sink []int): sink is the parameter's name
		"xs name\ninout keyword.ownership\nvar keyword", // inout var
		"ys name\nsink keyword.ownership",
		"b name\ninout keyword.ownership\nBox name",
		"Set name\n( punctuation\nor name\nint name", // a parameter named or
		"or name\n:= operator",                       // a variable named or
		") punctuation\nor keyword.absence\n{ punctuation\nor name\n} punctuation",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("the classes do not hold\n%s\ngot:\n%s", line, got)
		}
	}
}

// enum is a keyword only where it starts a closed enum; a type, a variable or a parameter
// may still be named enum, as in Go.
func TestClassifyEnumAsName(t *testing.T) {
	text := "package c\n\ntype enum int\n\ntype T enum\n\nfunc pick(enum []int) int {\n\treturn len(enum)\n}\n"
	got := classified(t, text)
	if strings.Count(got, "enum name") != 4 || strings.Contains(got, "enum keyword") {
		t.Errorf("enum is not a name everywhere:\n%s", got)
	}
}

// `&` borrows as a prefix and is an operator between two operands; `?` and `!` in a
// type are markers of the type, and `!` before an operand is the logical not.
func TestClassifyMarkers(t *testing.T) {
	text := "package c\n\ntype E struct{}\n\nfunc (e E) Error() string {\n\treturn \"\"\n}\n\n" +
		"func parse(s string) int ! E {\n\treturn 0\n}\n\n" +
		"func check(s string) ! E {\n\treturn\n}\n\n" +
		"func rest(p []int) []int from &p {\n\treturn p\n}\n\n" +
		"func use(p inout []int, f func() []int?) {\n" +
		"\tq := &p\n\tk := 6 & 3\n\tok := !(k == 2)\n\tn := int?(k)\n\tfor _, v := range &p {\n\t\tv = 1\n\t}\n\t_, _, _ = q, ok, n\n}\n"
	got := classified(t, text)
	for _, line := range []string{
		"int name\n! operator.result\nE name",
		") punctuation\n! operator.result\nE name",
		"int name\n? operator.optional\n) punctuation",
		"q name\n:= operator\n& operator.borrow\np name",
		"6 number.int\n& operator\n3 number.int",
		"ok name\n:= operator\n! operator\n( punctuation",
		"int name\n? operator.optional\n( punctuation\nk name",
		"range keyword\n& operator.borrow\np name",
		"from keyword.ownership\n& operator.borrow\np name",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("the classes do not hold\n%s\ngot:\n%s", line, got)
		}
	}
}

// The semicolons that the lexer inserts are not in the text; the ones that are written
// are punctuation. A comment at the end of the file, and one that ends a line with a
// carriage return, end where their text does.
func TestClassifyTextOnly(t *testing.T) {
	text := "package c; // one\r\nvar x = 1 /* two */\n// three"
	want := "package keyword\nc name\n; punctuation\n// one comment\nvar keyword\nx name\n= operator\n1 number.int\n/* two */ comment\n// three comment"
	if got := classified(t, text); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// `enum` is a keyword where it starts a closed enum, and a name everywhere else, as in
// Go code that calls a type or a variable so.
func TestClassifyEnum(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"package c\n\ntype State enum {\n\tIdle\n}\n", "enum keyword"},
		{"package c\n\ntype Opcode enum uint8 {\n\tSync = 'S'\n}\n", "enum keyword"},
		{"package c\n\ntype enum int\n\ntype T enum\n\nvar x enum\n", "enum name, enum name, enum name"},
	} {
		file := source.New("c.cb", c.text)
		toks, diags := Classify(file)
		if len(diags) != 0 {
			t.Errorf("%q was not accepted: %s", c.text, diags[0].Message)
		}
		got := []string{}
		for _, tok := range toks[2:] {
			if file.Slice(tok.Span) == "enum" {
				got = append(got, "enum "+tok.Class.String())
			}
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%q: got %v, want %s", c.text, got, c.want)
		}
	}
}

// `extern` and `blocking` are keywords in front of a declaration of a function of C, and names everywhere else.
func TestClassifyWordsOfExtern(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"package c\n\nextern func f()\n", "extern keyword.contextual"},
		{"package c\n\nextern blocking func f()\n", "extern keyword.contextual, blocking keyword.contextual"},
		{"package c\n\ntype extern int\n\nfunc blocking(x extern) {}\n", "extern name, blocking name, extern name"},
	} {
		file := source.New("c.cb", c.text)
		toks, diags := Classify(file)
		if len(diags) != 0 {
			t.Errorf("%q was not accepted: %s", c.text, diags[0].Message)
		}
		got := []string{}
		for _, tok := range toks[2:] {
			if word := file.Slice(tok.Span); word == "extern" || word == "blocking" {
				got = append(got, word+" "+tok.Class.String())
			}
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%q: got %v, want %s", c.text, got, c.want)
		}
	}
}

// `mutating` and `once` are keywords in front of `func` in a type, where they are the
// mark of the type, and names everywhere else.
func TestClassifyWordsBeforeFunc(t *testing.T) {
	for _, word := range []string{"mutating", "once"} {
		for _, c := range []struct{ text, want string }{
			{"package c\n\nfunc run(f @ func()) {\n\tf()\n}\n", "keyword.ownership"},
			{"package c\n\nfunc run(@ func()) {\n}\n", "keyword.ownership"},
			{"package c\n\nfunc run(f sink @ func()) {\n\tf()\n}\n", "keyword.ownership"},
			{"package c\n\nfunc run(@ int) int {\n\t@ := @ + 1\n\treturn @\n}\n", "name, name, name, name"},
			{"package c\n\ntype @ int\n\nfunc run(f @, g func()) @ {\n\treturn f\n}\n", "name, name, name"},
			{"package c\n\ntype T struct {\n\t@ func()\n}\n", "name"},
			{"package c\n\nfunc run(@ @ func()) {\n}\n", "name, keyword.ownership"},
			{"package c\n\nfunc run() (@ @ func()) {\n\treturn\n}\n", "name, keyword.ownership"},
		} {
			text := strings.ReplaceAll(c.text, "@", word)
			file := source.New("c.cb", text)
			toks, diags := Classify(file)
			if len(diags) != 0 {
				t.Errorf("%q was not accepted: %s", text, diags[0].Message)
			}
			got := []string{}
			for _, tok := range toks[2:] {
				if file.Slice(tok.Span) == word {
					got = append(got, tok.Class.String())
				}
			}
			if strings.Join(got, ", ") != c.want {
				t.Errorf("%q: got %v, want %s", text, got, c.want)
			}
		}
	}
}

// The words the parser reads as keywords only when they are written where they are not
// supported yet still get their class, beside the message.
func TestClassifyUnsupported(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"package c\n\nvar z = 2i\n", "2i number.imaginary"},
	} {
		file := source.New("c.cb", c.text)
		toks, diags := Classify(file)
		if len(diags) == 0 {
			t.Errorf("%q was accepted", c.text)
		}
		got := []string{}
		for _, tok := range toks[2:] {
			if class := tok.Class; class == ClassContextual || class == ClassImaginary || file.Slice(tok.Span) == "enum" {
				got = append(got, file.Slice(tok.Span)+" "+class.String())
			}
		}
		if strings.Join(got, ", ") != c.want {
			t.Errorf("%q: got %v, want %s", c.text, got, c.want)
		}
	}
}

func TestClassLists(t *testing.T) {
	if words := KeywordList(); len(words) != 25 || words[0] != "break" || words[24] != "var" {
		t.Errorf("keywords: %v", words)
	}
	if words := ContextualList(); strings.Join(words, " ") != "inout sink view from shared or extern blocking enum unsafe mutating once" {
		t.Errorf("contextual keywords: %v", words)
	}
	if ops := OperatorList(); len(ops) != len(operators) || ops[0] != "<<=" {
		t.Errorf("operators: %v", ops)
	}
	for c := ClassNone; c < classCount; c++ {
		if c.String() == "" {
			t.Errorf("class %d has no name", c)
		}
	}
}
