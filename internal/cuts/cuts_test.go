package cuts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// TestOpen reads where the brackets of a small text are open, and to which declaration
// they belong.
func TestOpen(t *testing.T) {
	text := "package main\n\nvar a = \"{\" // (\n\nfunc f(\n\tn int,\n) {\n}\n"
	open := Open(text)
	if len(open) != len(text)+1 {
		t.Fatalf("%d answers for %d cuts", len(open), len(text)+1)
	}
	function := strings.Index(text, "func")
	first, last := strings.Index(text, "f(")+2, strings.LastIndex(text, "}")
	closed := strings.Index(text, ") {") + 1
	for cut, got := range open {
		want := Closed
		if cut >= first && cut <= last && cut != closed && cut != closed+1 {
			want = function
		}
		if got != want {
			t.Errorf("cut after %q: %d, want %d", text[:cut], got, want)
		}
	}
}

// TestOpenIsNoProgram holds [Open] to the parser: no cut that leaves a bracket open is a
// program. The tests that cut every program skip such a cut on the strength of it.
func TestOpenIsNoProgram(t *testing.T) {
	paths, err := filepath.Glob("../syntax/testdata/parse/*/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for cut, from := range Open(text) {
			if from == Closed {
				continue
			}
			seen++
			file := source.New(path, text[:cut])
			toks, wrong := syntax.Lex(file)
			if _, found := syntax.Parse(file, toks); len(wrong)+len(found) == 0 {
				t.Errorf("%s cut at byte %d leaves a bracket open and is a program", path, cut)
			}
		}
	}
	if seen < 10000 {
		t.Errorf("only %d cuts leave a bracket open", seen)
	}
}

// TestProgramOf tells a cut inside a word from one inside a comment.
func TestProgramOf(t *testing.T) {
	program := func(text string) Program {
		toks, _ := syntax.Lex(source.New("cut.cb", text))
		return ProgramOf(Closed, toks)
	}
	whole := "package main\n\nvar count = 1 // how many\n"
	comment := strings.Index(whole, "// how")
	if program(whole[:comment+4]) != program(whole[:comment+6]) {
		t.Error("two cuts of a comment are two programs")
	}
	if name := strings.Index(whole, "count"); program(whole[:name+2]) == program(whole[:name+3]) {
		t.Error("two cuts of a name are one program")
	}
}
