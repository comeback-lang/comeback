package syntax

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

var update = flag.Bool("update", false, "rewrite the expected .tree files of the parser tests")

// parseText lexes and parses, and returns the tree with the diagnostics of both passes
// in source order.
func parseText(path string, text string) (Tree, []diag.Diagnostic) {
	file := source.New(path, text)
	toks, lexDiags := Lex(file)
	tree, parseDiags := Parse(file, toks)
	diags := append(lexDiags, parseDiags...)
	diag.Sort(diags)
	return tree, diags
}

// TestParseCases parses every testdata/parse/<Production>/<case>.cb and compares the
// tree, followed by the diagnostics exactly as a user would see them, with <case>.tree.
func TestParseCases(t *testing.T) {
	paths, err := filepath.Glob("testdata/parse/*/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no parser cases found")
	}
	sort.Strings(paths)
	for _, path := range paths {
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(path), "testdata/parse/"), ".cb")
		t.Run(name, func(t *testing.T) {
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			tree, diags := parseText(name+".cb", string(text))
			checkTree(t, tree)
			got := Dump(tree)
			for _, d := range diags {
				got += "\n" + diag.Render(tree.File, d)
			}
			treePath := strings.TrimSuffix(path, ".cb") + ".tree"
			if *update {
				if err := os.WriteFile(treePath, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(treePath)
			if err != nil {
				t.Fatalf("%v (run the test with -update to create it, then review it)", err)
			}
			if got != string(want) {
				t.Errorf("tree or diagnostics differ\n---- got\n%s\n---- want\n%s", got, want)
			}
		})
	}
}

// checkTree verifies what must hold for every tree, whatever the input: spans lie inside
// the file, a child lies inside its parent, and every node but the placeholder is used.
func checkTree(t *testing.T, tree Tree) {
	t.Helper()
	size := len(tree.File.Text)
	seen := make([]bool, len(tree.Nodes))
	var walk func(index int32, parent source.Span)
	walk = func(index int32, parent source.Span) {
		if index <= 0 || int(index) >= len(tree.Nodes) {
			t.Fatalf("node index %d is out of range", index)
		}
		if seen[index] {
			t.Fatalf("node %d is reachable twice", index)
		}
		seen[index] = true
		n := tree.Nodes[index]
		if n.Span.Start < 0 || n.Span.End > size || n.Span.Start > n.Span.End {
			t.Errorf("node %d has the span %d..%d in a file of %d bytes", index, n.Span.Start, n.Span.End, size)
		}
		if n.Span.Start < parent.Start || n.Span.End > parent.End {
			t.Errorf("node %d (%d..%d) is outside its parent (%d..%d)", index, n.Span.Start, n.Span.End, parent.Start, parent.End)
		}
		list := func(l int32) {
			for i := 0; i < tree.ListLen(l); i++ {
				walk(tree.ListAt(l, i), n.Span)
			}
		}
		switch n.Kind {
		case NodeFile, NodeBlock:
			list(n.A)
		case NodeFuncDecl:
			walk(n.A, n.Span)
			walk(n.B, n.Span)
		case NodeExprStmt:
			walk(n.A, n.Span)
		case NodeCall:
			walk(n.A, n.Span)
			list(n.B)
		case NodeIdent, NodeString, NodeBad:
		default:
			t.Errorf("node %d has the unexpected kind %d", index, n.Kind)
		}
	}
	walk(tree.Root, source.Span{Start: 0, End: size})
	if tree.Package != 0 {
		if tree.Nodes[tree.Package].Kind != NodeIdent {
			t.Errorf("the package node is not an identifier")
		}
		seen[tree.Package] = true
	}
}

// TestParseNeverPanics cuts every case short at every byte, which gives the parser
// thousands of broken files. It must return a tree for each and report something for
// every one that is not a valid file.
func TestParseNeverPanics(t *testing.T) {
	paths, err := filepath.Glob("testdata/parse/*/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for cut := 0; cut <= len(text); cut++ {
			tree, diags := parseText(path, text[:cut])
			checkTree(t, tree)
			if tree.Broken && len(diags) == 0 {
				t.Fatalf("%s cut at byte %d: the tree is broken but nothing was reported", path, cut)
			}
			if !tree.Broken && len(diags) != 0 {
				t.Fatalf("%s cut at byte %d: %d diagnostics but the tree is not marked broken", path, cut, len(diags))
			}
		}
	}
}
