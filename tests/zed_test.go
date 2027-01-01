package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestZedSettings holds the settings that the extension of Zed names to what Zed does with them: it starts the program
// at `path` by itself, with what stands in `arguments` and nothing else, so that a path alone starts `cb` and no server.
func TestZedSettings(t *testing.T) {
	binary := regexp.MustCompile(`"binary": \{[^}]*\}`)
	for _, path := range []string{"../editors/zed/README.md", "../editors/zed/src/lib.rs"} {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		named := binary.FindAllString(strings.ReplaceAll(string(text), `\"`, `"`), -1)
		if len(named) != 1 || named[0] != `"binary": { "path": "/path/to/cb", "arguments": ["lsp"] }` {
			t.Errorf("%s names %q", path, named)
		}
	}
}

// TestZedTasks holds the tasks that Zed offers for an open program to what puts the button beside `func main`, and to the
// part of the extension that makes a session of them: they run `cb run`, and carry the tag of the query.
func TestZedTasks(t *testing.T) {
	var tasks []struct {
		Label, Command string
		Args, Tags     []string
	}
	text, err := os.ReadFile("../editors/zed/languages/comeback/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &tasks); err != nil || len(tasks) == 0 {
		t.Fatalf("%d tasks: %v", len(tasks), err)
	}
	query, err := os.ReadFile("../editors/zed/languages/comeback/runnables.scm")
	if err != nil {
		t.Fatal(err)
	}
	tag := regexp.MustCompile(`#set! tag ([a-z-]+)`).FindSubmatch(query)
	if tag == nil {
		t.Fatal("the query sets no tag")
	}
	for _, task := range tasks {
		if task.Command != "cb" || len(task.Args) != 2 || task.Args[0] != "run" || !strings.HasPrefix(task.Label, "cb run ") || !slices.Equal(task.Tags, []string{string(tag[1])}) {
			t.Errorf("the extension makes no session of this task, or it has no button: %+v", task)
		}
	}
}

// zedNames are the names of Zed's documentation that a theme may give a color. Zed takes a name that none of them
// fits by its beginning: `keyword.modifier.ownership` is colored as `keyword`.
var zedNames = []string{"attribute", "boolean", "comment", "comment.doc", "constant", "constant.builtin", "constructor", "embedded", "emphasis",
	"emphasis.strong", "enum", "function", "hint", "keyword", "label", "link_text", "link_uri", "namespace", "number", "operator", "predictive",
	"preproc", "primary", "property", "punctuation", "punctuation.bracket", "punctuation.delimiter", "punctuation.list_marker",
	"punctuation.special", "string", "string.escape", "string.regex", "string.special", "string.special.symbol", "tag", "tag.doctype",
	"text.literal", "title", "type", "type.builtin", "variable", "variable.parameter", "variable.special", "variant"}

// zedCaptures are the captures that Zed reads in each of the other queries.
var zedCaptures = map[string][]string{
	"brackets":    {"open", "close"},
	"indents":     {"indent", "start", "end", "outdent"},
	"outline":     {"annotation", "context", "context.extra", "item", "name"},
	"overrides":   {"comment.inclusive", "string"},
	"runnables":   {"run"},
	"textobjects": {"class.around", "class.inside", "comment.around", "function.around", "function.inside"},
}

// zedProgram is the program of which the outline is shown.
const zedProgram = `package main

// limit is how many there may be.
const limit = 3

var total int = 1

type Page struct {
	text string
	size int
}

type Reader interface {
	Read(p sink Page) int
}

type Color enum {
	Red
	Green(int)
}

func (p inout Page) grow(by int) {
	p.size += by
}

extern func abs(n c.int) c.int

func main() {
	hidden := 1
	println(hidden)
}
`

// zedOutline is what Zed lists of it: of each item its words of context and its name.
var zedOutline = []string{"const limit", "var total", "type Page", "text", "size", "type Reader", "Read ( )", "type Color", "Red", "Green",
	"func ( p Page ) grow ( )", "extern func abs ( )", "func main ( )"}

// TestZed reads the extension as its repository holds it (_OUT/zed-comeback): each query fits the grammar, has only
// captures that Zed knows, and finds something in a program; and the outline of a program names what it declares.
func TestZed(t *testing.T) {
	mode := editorsOn(t)
	tool := editorsTool(t, mode, "CB_TREE_SITTER", "the tree-sitter command line tool")
	parser := editorsTool(t, mode, "CB_TREE_SITTER_PARSER", "the parser built from editors/tree-sitter")
	dir := filepath.Join(editorsTool(t, mode, "CB_ZED", "the folder that `just zed-export` lays out"), "languages", "comeback")
	program := filepath.Join(t.TempDir(), "main.cb")
	if err := os.WriteFile(program, []byte(zedProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	lines := regexp.MustCompile(`(?m)^ +(?:pattern|capture): .*$`)
	capture := regexp.MustCompile("capture: (?:[0-9]+ - )?([a-z._]+), .* text: `(.*)`$")
	queries, err := filepath.Glob(filepath.Join(dir, "*.scm"))
	if err != nil || len(queries) != len(zedCaptures)+1 {
		t.Fatalf("%d queries, want %d: %v %v", len(queries), len(zedCaptures)+1, queries, err)
	}
	for _, query := range queries {
		name := strings.TrimSuffix(filepath.Base(query), ".scm")
		cmd := exec.Command(tool, "query", "--lib-path", parser, "--lang-name", "comeback", query, program)
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
			continue
		}
		if !strings.Contains(string(out), "capture: ") {
			t.Errorf("%s: nothing is found in the program\n%s", name, out)
		}
		text, err := os.ReadFile(query)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`@([a-z][a-z_.]*)`).FindAllStringSubmatch(regexp.MustCompile(`(?m);.*$`).ReplaceAllString(string(text), ""), -1) {
			known := slices.Contains(zedCaptures[name], m[1])
			for at := m[1]; name == "highlights" && at != "" && !known; {
				known = slices.Contains(zedNames, at)
				at = at[:max(strings.LastIndex(at, "."), 0)]
			}
			if !known {
				t.Errorf("%s: Zed knows no capture %q", name, m[1])
			}
		}
		if name != "outline" {
			continue
		}
		found, words := []string{}, []string{}
		ends := func() {
			if len(words) > 0 {
				found = append(found, strings.Join(words, " "))
			}
			words = []string{}
		}
		for _, line := range lines.FindAllString(string(out), -1) {
			if strings.HasPrefix(strings.TrimSpace(line), "pattern") {
				ends()
			} else if m := capture.FindStringSubmatch(line); m != nil && (m[1] == "name" || m[1] == "context") {
				words = append(words, m[2])
			}
		}
		ends()
		if !slices.Equal(found, zedOutline) {
			t.Errorf("the outline is\n%s\nwant\n%s", strings.Join(found, "\n"), strings.Join(zedOutline, "\n"))
		}
	}
}
