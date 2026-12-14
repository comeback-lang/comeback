// Command cbtokens prints what the compiler reads each token of a comeback file as, for
// the tests of the highlighters in editors/: they must give every token the class that
// the compiler's lexer and parser give it.
//
//	go run ./tools/cbtokens path...
//	go run ./tools/cbtokens -lists
//
// For each file named, and each file ending in .cb under a directory named, it prints one
// JSON object a line: the path, the number of mistakes the lexer and the parser reported
// (a file with none is a program whose every token the highlighters must agree on), and
// the tokens, comments included, each with its class (see syntax.Class), its byte offsets,
// and its line and byte column from 0, as tree-sitter counts them. With -lists it prints
// the keywords, the contextual keywords and the operators from the lexer's own tables.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

type token struct {
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Class  string `json:"class"`
	Text   string `json:"text"`
}

type file struct {
	Path     string  `json:"path"`
	Mistakes int     `json:"mistakes"`
	Tokens   []token `json:"tokens"`
}

type lists struct {
	Keywords   []string `json:"keywords"`
	Contextual []string `json:"contextual"`
	Operators  []string `json:"operators"`
}

func main() {
	showLists := flag.Bool("lists", false, "print the keywords, contextual keywords and operators")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: cbtokens path... | cbtokens -lists")
	}
	flag.Parse()
	out := json.NewEncoder(os.Stdout)
	if *showLists {
		if err := out.Encode(lists{syntax.KeywordList(), syntax.ContextualList(), syntax.OperatorList()}); err != nil {
			fail(err)
		}
		return
	}
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	paths := []string{}
	for _, arg := range flag.Args() {
		info, err := os.Stat(arg)
		if err != nil {
			fail(err)
		}
		if !info.IsDir() {
			paths = append(paths, arg)
			continue
		}
		err = filepath.WalkDir(arg, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".cb") {
				paths = append(paths, path)
			}
			return err
		})
		if err != nil {
			fail(err)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			fail(err)
		}
		src := source.New(path, string(data))
		classified, diags := syntax.Classify(src)
		f := file{Path: path, Mistakes: len(diags), Tokens: []token{}}
		for _, tok := range classified {
			line, column := position(src.Text, tok.Span.Start)
			f.Tokens = append(f.Tokens, token{
				Start: tok.Span.Start, End: tok.Span.End, Line: line, Column: column,
				Class: tok.Class.String(), Text: src.Slice(tok.Span),
			})
		}
		if err := out.Encode(f); err != nil {
			fail(err)
		}
	}
}

// position returns the line and the byte column of an offset, both from 0.
func position(text string, offset int) (int, int) {
	line := strings.Count(text[:offset], "\n")
	return line, offset - (strings.LastIndexByte(text[:offset], '\n') + 1)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "cbtokens:", err)
	os.Exit(1)
}
