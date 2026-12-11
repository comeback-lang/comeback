package syntax

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// The tests in this file keep doc/spec/grammar.ebnf, the lexer, the parser and the
// parser's tests in step with each other.

const grammarPath = "../../doc/spec/grammar.ebnf"

// The character classes the grammar defines in prose.
var proseClasses = []string{"newline", "unicode_char", "unicode_letter", "unicode_digit"}

// The roots: everything in the grammar must be reachable from one of them.
var grammarRoots = []string{"SourceFile", "token"}

type production struct {
	name   string
	line   int
	names  []string // the productions its right side refers to
	tokens []string // the quoted tokens of its right side
}

// readGrammar reads the productions of an EBNF file in the notation of the Go
// specification and checks that each is well formed.
func readGrammar(t *testing.T, text string) []production {
	t.Helper()
	type item struct {
		kind string // "name", "token", or the punctuation itself
		text string
		line int
	}
	items := []item{}
	line := 1
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(text[i:], "//"):
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '"' || c == '`':
			end := strings.IndexByte(text[i+1:], c)
			if end < 0 || strings.Contains(text[i+1:i+1+end], "\n") {
				t.Fatalf("grammar line %d: a quoted token is not closed", line)
			}
			if end == 0 {
				t.Fatalf("grammar line %d: empty token", line)
			}
			items = append(items, item{"token", text[i+1 : i+1+end], line})
			i += end + 2
		case strings.HasPrefix(text[i:], "…"):
			items = append(items, item{"…", "…", line})
			i += len("…")
		case strings.IndexByte("=.|()[]{}", c) >= 0:
			items = append(items, item{string(c), string(c), line})
			i++
		default:
			r, _ := utf8.DecodeRuneInString(text[i:])
			if !unicode.IsLetter(r) && r != '_' {
				t.Fatalf("grammar line %d: unexpected character %q", line, r)
			}
			start := i
			for i < len(text) {
				r, size := utf8.DecodeRuneInString(text[i:])
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
					break
				}
				i += size
			}
			items = append(items, item{"name", text[start:i], line})
		}
	}

	prods := []production{}
	pos := 0
	closers := map[string]string{"(": ")", "[": "]", "{": "}"}
	for pos < len(items) {
		head := items[pos]
		if head.kind != "name" || pos+1 >= len(items) || items[pos+1].kind != "=" {
			t.Fatalf("grammar line %d: expected `name =` at the start of a production, found %q", head.line, head.text)
		}
		p := production{name: head.text, line: head.line}
		pos += 2
		stack := []string{}
		operand := false // whether the previous item can end a term
		for {
			if pos >= len(items) {
				t.Fatalf("grammar: production %s (line %d) does not end with a period", p.name, p.line)
			}
			it := items[pos]
			pos++
			if it.kind == "." && len(stack) == 0 {
				break
			}
			switch it.kind {
			case "name":
				p.names = append(p.names, it.text)
				operand = true
			case "token":
				p.tokens = append(p.tokens, it.text)
				operand = true
			case "…":
				if !operand || pos >= len(items) || items[pos].kind != "token" || items[pos-2].kind != "token" {
					t.Fatalf("grammar line %d: … must stand between two tokens", it.line)
				}
				operand = false
			case "|":
				if !operand {
					t.Fatalf("grammar line %d: empty alternative in %s", it.line, p.name)
				}
				operand = false
			case "(", "[", "{":
				stack = append(stack, closers[it.kind])
				operand = false
			case ")", "]", "}":
				if len(stack) == 0 || stack[len(stack)-1] != it.kind {
					t.Fatalf("grammar line %d: unbalanced %s in %s", it.line, it.kind, p.name)
				}
				if !operand {
					t.Fatalf("grammar line %d: empty group or alternative in %s", it.line, p.name)
				}
				stack = stack[:len(stack)-1]
				operand = true
			default:
				t.Fatalf("grammar line %d: unexpected %q in %s", it.line, it.text, p.name)
			}
		}
		if !operand {
			t.Fatalf("grammar line %d: production %s is empty or ends with an operator", p.line, p.name)
		}
		prods = append(prods, p)
	}
	return prods
}

func loadGrammar(t *testing.T) ([]production, map[string]production) {
	t.Helper()
	data, err := os.ReadFile(grammarPath)
	if err != nil {
		t.Fatal(err)
	}
	prods := readGrammar(t, string(data))
	byName := map[string]production{}
	for _, p := range prods {
		if _, dup := byName[p.name]; dup {
			t.Errorf("grammar line %d: production %s is defined twice", p.line, p.name)
		}
		byName[p.name] = p
	}
	return prods, byName
}

// reachable returns the productions that can be reached from a root.
func reachable(byName map[string]production, root string) map[string]bool {
	seen := map[string]bool{}
	var visit func(name string)
	visit = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		for _, ref := range byName[name].names {
			visit(ref)
		}
	}
	visit(root)
	return seen
}

func isSyntactic(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func TestGrammarIsClosed(t *testing.T) {
	prods, byName := loadGrammar(t)
	prose := map[string]bool{}
	for _, name := range proseClasses {
		prose[name] = true
		if _, defined := byName[name]; defined {
			t.Errorf("%s is defined in prose and must not have a production", name)
		}
	}
	for _, p := range prods {
		for _, ref := range p.names {
			if _, ok := byName[ref]; !ok && !prose[ref] {
				t.Errorf("grammar line %d: %s refers to %s, which is not defined", p.line, p.name, ref)
			}
		}
	}
	used := map[string]bool{}
	for _, root := range grammarRoots {
		if _, ok := byName[root]; !ok {
			t.Fatalf("the grammar has no production %s", root)
		}
		for name := range reachable(byName, root) {
			used[name] = true
		}
	}
	for _, p := range prods {
		if !used[p.name] {
			t.Errorf("grammar line %d: production %s cannot be reached from %s", p.line, p.name, strings.Join(grammarRoots, " or "))
		}
	}
	for name := range reachable(byName, "token") {
		if isSyntactic(name) {
			t.Errorf("the lexical production token reaches the syntactic production %s", name)
		}
	}
}

// TestGrammarMatchesLexer compares the keyword and operator lists of the grammar with
// the tables the lexer works from.
func TestGrammarMatchesLexer(t *testing.T) {
	_, byName := loadGrammar(t)
	compare := func(what string, grammar []string, lexer []string) {
		sort.Strings(grammar)
		sort.Strings(lexer)
		if strings.Join(grammar, " ") != strings.Join(lexer, " ") {
			t.Errorf("%s differ\n grammar: %s\n lexer:   %s", what, strings.Join(grammar, " "), strings.Join(lexer, " "))
		}
	}
	lexerKeywords := []string{}
	for text := range keywords {
		lexerKeywords = append(lexerKeywords, text)
	}
	compare("keywords", append([]string{}, byName["keyword"].tokens...), lexerKeywords)

	lexerOperators := []string{}
	for _, op := range operators {
		lexerOperators = append(lexerOperators, op.text)
	}
	compare("operators", append([]string{}, byName["operator"].tokens...), lexerOperators)

	// Every token a syntactic production quotes must be a keyword or an operator.
	known := map[string]bool{}
	for _, text := range lexerKeywords {
		known[text] = true
	}
	for _, text := range lexerOperators {
		known[text] = true
	}
	// comeback's own keywords are contextual: the lexer returns them as identifiers.
	for _, text := range contextual {
		known[text] = true
	}
	for name, p := range byName {
		if !isSyntactic(name) {
			continue
		}
		for _, tok := range p.tokens {
			if !known[tok] {
				t.Errorf("grammar line %d: %s uses the token %q, which the lexer does not produce", p.line, name, tok)
			}
		}
	}
}

// TestEveryProductionHasParserTests requires a directory of cases for each syntactic
// production, with at least one case that parses without a diagnostic, and no directory
// for a production the grammar does not have.
func TestEveryProductionHasParserTests(t *testing.T) {
	_, byName := loadGrammar(t)
	want := []string{}
	for name := range reachable(byName, "SourceFile") {
		if isSyntactic(name) {
			want = append(want, name)
		}
	}
	sort.Strings(want)
	for _, name := range want {
		dir := filepath.Join("testdata", "parse", name)
		cases, err := filepath.Glob(filepath.Join(dir, "*.cb"))
		if err != nil {
			t.Fatal(err)
		}
		if len(cases) == 0 {
			t.Errorf("production %s has no parser tests: add cases under %s", name, dir)
			continue
		}
		clean := 0
		for _, path := range cases {
			tree, err := os.ReadFile(strings.TrimSuffix(path, ".cb") + ".tree")
			if err != nil {
				t.Errorf("%v", err)
				continue
			}
			if !strings.Contains(string(tree), "\nerror[") {
				clean++
			}
		}
		if clean == 0 {
			t.Errorf("production %s has no case that parses cleanly", name)
		}
	}
	entries, err := os.ReadDir(filepath.Join("testdata", "parse"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if _, ok := byName[entry.Name()]; !ok || !isSyntactic(entry.Name()) {
			t.Errorf("testdata/parse/%s does not match a syntactic production of the grammar", entry.Name())
		}
	}
	trees, err := filepath.Glob("testdata/parse/*/*.tree")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range trees {
		if _, err := os.Stat(strings.TrimSuffix(path, ".tree") + ".cb"); err != nil {
			t.Errorf("%s has no .cb file beside it", path)
		}
	}
}
