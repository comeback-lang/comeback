package syntax

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

var update = flag.Bool("update", false, "rewrite the expected .tree files of the parser tests")

// parseText lexes and parses, and returns the tree with the diagnostics of both passes
// in source order.
func parseText(path string, text string) (Tree, []diag.Diagnostic) {
	return parseFile(source.New(path, text))
}

// parseFile is parseText for a file that was prepared.
func parseFile(file source.File) (Tree, []diag.Diagnostic) {
	toks, lexDiags := Lex(file)
	tree, parseDiags := Parse(file, toks)
	diags := append(lexDiags, parseDiags...)
	diag.Sort(diags)
	return tree, diags
}

// TestParseCases parses every testdata/parse/<Production>/<case>.cb and compares the
// tree, followed by the diagnostics exactly as a user would see them, with <case>.tree. The files of
// testdata/held are read as files of the packages that come with cb, where more directives are known.
func TestParseCases(t *testing.T) {
	paths, err := filepath.Glob("testdata/parse/*/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	held, err := filepath.Glob("testdata/held/*.cb")
	if err != nil || len(held) == 0 {
		t.Fatal("no files of the packages that come with cb", err)
	}
	paths = append(paths, held...)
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
			file := source.New(name+".cb", string(text))
			if strings.HasPrefix(name, "testdata/held/") {
				file = source.NewHeld(filepath.Base(path), string(text))
			}
			tree, diags := parseFile(file)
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
		if n.Kind == NodeNone || n.Kind >= nodeKindCount {
			t.Errorf("node %d has the unexpected kind %d", index, n.Kind)
		}
		for _, child := range tree.Children(index) {
			walk(child, n.Span)
		}
	}
	if len(tree.Files) == 0 || tree.Files[0].Root != tree.Root || tree.Files[0].Package != tree.Package {
		t.Errorf("the tree does not start with its first file")
	}
	for _, file := range tree.Files {
		walk(file.Root, source.Span{Start: 0, End: size})
		if file.Package != 0 {
			if tree.Nodes[file.Package].Kind != NodeIdent {
				t.Errorf("the package node is not an identifier")
			}
			seen[file.Package] = true
		}
	}
}

// TestParseSeveralFiles parses a build of three files into one tree. Each file has a
// root of its own, a mistake is reported in the file that holds it, and nothing that
// is left open in one file reaches into the next.
func TestParseSeveralFiles(t *testing.T) {
	first := "package store\n\nimport \"app/shapes\"\n\nfunc Open() {\n\tprintln(\"open\"\n"
	second := "package store\n\nfunc Close() {}\n\nconst x = /* never closed"
	third := "package main\n\nimport st \"app/store\"\n\nfunc main() { st.Open( }\n"
	file := source.Join([]source.File{source.New("store/a.cb", first), source.New("store/b.cb", second), source.New("main.cb", third)})
	toks, lexDiags := Lex(file)
	ends := 0
	for _, tok := range toks {
		if tok.Kind == EOF {
			ends++
		}
	}
	if ends != 3 {
		t.Fatalf("got %d EOF tokens, want one for each file", ends)
	}
	tree, parseDiags := Parse(file, toks)
	checkTree(t, tree)
	if len(tree.Files) != 3 {
		t.Fatalf("got %d files, want 3", len(tree.Files))
	}
	parts := file.Parts()
	for i, want := range []string{"store", "store", "main"} {
		root := tree.Node(tree.Files[i].Root)
		if got := tree.Name(tree.Files[i].Package); got != want {
			t.Errorf("file %d: package %q, want %q", i, got, want)
		}
		if root.Span.Start != parts[i].Start || root.Span.End != parts[i].Start+len(parts[i].Text) {
			t.Errorf("file %d: the root spans %d..%d, the file %d..%d", i, root.Span.Start, root.Span.End, parts[i].Start, parts[i].Start+len(parts[i].Text))
		}
	}
	// The function of the second file and the import of the third are there, whatever
	// the first file left open.
	dump := Dump(tree)
	for _, want := range []string{"name: Ident Close", "name: Ident st\n      path: String \"app/store\""} {
		if !strings.Contains(dump, want) {
			t.Errorf("the tree lacks %q:\n%s", want, dump)
		}
	}
	diags := append(lexDiags, parseDiags...)
	diag.Sort(diags)
	where := []string{}
	for _, d := range diags {
		path, line, _ := file.Where(d.Primary.Span.Start)
		where = append(where, path+":"+strconv.Itoa(line))
	}
	if got, want := strings.Join(where, " "), "store/a.cb:5 store/a.cb:6 store/b.cb:5 main.cb:5"; got != want {
		t.Errorf("mistakes at %s, want %s", got, want)
		for _, d := range diags {
			t.Log(diag.Render(file, d))
		}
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
