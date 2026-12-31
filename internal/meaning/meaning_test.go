package meaning_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/build"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/meaning"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// cases returns the run cases that are one file.
func cases(t *testing.T) []string {
	paths, err := filepath.Glob("../../tests/run/*.cb")
	if err != nil || len(paths) < 500 {
		t.Fatalf("%d run cases (%v)", len(paths), err)
	}
	return paths
}

// fixed reports whether the name of a thing is one that the program cannot give another.
func fixed(open build.Opened, table meaning.Table, thing meaning.Thing, listed map[string]bool) bool {
	if thing.Held {
		return true
	}
	switch thing.Kind {
	case meaning.Package, meaning.Predeclared, meaning.Failure, meaning.Nothing:
		return true
	case meaning.Func:
		f := open.Info.Funcs[open.Info.Objects[thing.Object].Func]
		return thing.Name == "main" || thing.Name == "init" || f.Extern || f.Called
	case meaning.Method:
		return thing.Name == "cleanup" || listed[thing.Name]
	}
	return false
}

// converted has the cases in which a value of one struct type becomes one of another type, or a constraint asks for a
// struct with certain fields: the fields of the two have the same names, and are two things.
var converted = map[string]bool{
	"conversion_of_copy_to_cleanup_type.cb":      true,
	"conversion_temporary_of_cleanup_type.cb":    true,
	"conversion_seen_through_two_names.cb":       true,
	"generic_term_over_another_parameter.cb":     true,
	"inference_declared_type_with_parameters.cb": true,
	"what_or_finds_lent_in_place_cleaned.cb":     true,
}

// TestRename gives most of what a run case declares another name, everywhere where the table says that it is named, and
// the program has to be as right as it was: a name that the table misses, or takes for another thing, is a mistake
// then. A third of the things keep their names, another third in each case, so that a thing which the table takes for
// two is found as well.
func TestRename(t *testing.T) {
	for number, path := range cases(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			open := build.Open(build.Options{Source: path})
			table := meaning.Of(open.Tree, open.Info)
			listed := map[string]bool{"Error": true}
			for _, n := range open.Tree.Nodes {
				if n.Kind == syntax.NodeMethodSpec && open.Tree.File.Part(n.Span.Start).Held {
					listed[open.Tree.Name(n.A)] = true
				}
			}
			out, at := strings.Builder{}, 0
			start := 0
			for _, part := range open.Tree.File.Parts() {
				if part.Path == path {
					start = part.Start
				}
			}
			kept := func(n meaning.Name) bool {
				// The methods that an interface asks for have one name.
				if thing := table.Things[n.Thing]; thing.Kind == meaning.Method || thing.Kind == meaning.Field && converted[filepath.Base(path)] {
					return (len(thing.Name)+number)%3 == 0
				}
				return (int(n.Thing)+number)%3 == 0
			}
			for _, n := range table.Names {
				if kept(n) || fixed(open, table, table.Things[n.Thing], listed) || open.Tree.File.Part(n.Span.Start).Path != path {
					continue
				}
				out.Write(text[at : n.Span.End-start])
				out.WriteString("Q")
				at = n.Span.End - start
			}
			out.Write(text[at:])
			said, ok := build.Check(build.Options{Source: path, Texts: load.Texts{}.With(path, out.String())})
			if !ok {
				t.Errorf("with other names the program is not right any more:\n%s", said[:min(len(said), 600)])
			}
		})
	}
}
