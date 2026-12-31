package needs_test

import (
	"os"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/needs"
	"github.com/comeback-lang/comeback/internal/source"
)

var words = map[needs.Need]string{needs.Reads: "reads", needs.Writes: "writes", needs.Whole: "whole"}

// TestBodies asks what each function of testdata/bodies.cb needs that has a line `// needs:` above it. A function with
// type parameters is asked for once for each list of type arguments, and its line holds for all of them.
func TestBodies(t *testing.T) {
	path := "testdata/bodies.cb"
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	program, diags := build.Lowered([]string{path})
	if diag.Failed(diags) {
		t.Fatalf("the program is not correct:\n%s", diag.Render(source.New(path, string(text)), diags[0]))
	}
	want, line := map[string][]string{}, ""
	for _, row := range strings.Split(string(text), "\n") {
		if said, is := strings.CutPrefix(row, "// needs: "); is {
			line = said
		} else if name, is := strings.CutPrefix(row, "func "); is && line != "" {
			want[name[:strings.IndexAny(name, "([")]] = strings.Fields(line)
			line = ""
		}
	}
	if len(want) < 50 {
		t.Fatalf("%d functions have a line, and more than 50 are expected", len(want))
	}
	asked := map[string]bool{}
	for i, f := range program.Funcs {
		name, _, _ := strings.Cut(strings.TrimPrefix(f.Name, "main."), "[")
		row, is := want[name]
		if !is {
			continue
		}
		asked[name] = true
		got := needs.Of(program, int32(i))
		if len(got) != len(f.Params) {
			t.Errorf("%s has %d parameters, and %d answers", f.Name, len(f.Params), len(got))
			continue
		}
		for k, word := range row {
			if word != "-" && words[got[k]] != word {
				t.Errorf("%s: parameter %d is said to need `%s`, and it needs `%s`", f.Name, k, words[got[k]], word)
			}
		}
	}
	for name := range want {
		if !asked[name] {
			t.Errorf("no function with the name %s is in the program", name)
		}
	}
}
