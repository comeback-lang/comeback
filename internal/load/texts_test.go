package load

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

// TestTexts checks which text a file is read with.
func TestTexts(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("a.cb", []byte("disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.cb", "link.cb"); err != nil {
		t.Skip(err)
	}
	read := func(texts Texts, path string) string {
		text, err := texts.Read(path)
		if err != nil {
			return "error"
		}
		return text
	}
	none := Texts{}
	one := none.With("a.cb", "first")
	two := one.With("b.cb", "other").With("./a.cb", "second")
	full, err := filepath.Abs("a.cb")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		texts Texts
		path  string
		want  string
	}{
		{"nothing in memory", none, "a.cb", "disk"},
		{"in memory", one, "a.cb", "first"},
		{"by its path from the root", one, full, "first"},
		{"by another spelling", one, "x/../a.cb", "first"},
		{"put in the place of another", two, "a.cb", "second"},
		{"in memory alone", two, "b.cb", "other"},
		{"in neither", one, "b.cb", "error"},
		{"by a link to it", one, "link.cb", "first"},
		{"changed by a link to it", none.With("link.cb", "third"), "a.cb", "third"},
	} {
		if got := read(c.texts, c.path); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if len(none.Paths()) != 0 || len(one.Paths()) != 1 || len(two.Paths()) != 2 {
		t.Errorf("the files in memory: %v, %v, %v", none.Paths(), one.Paths(), two.Paths())
	}
}

// TestLoadFrom checks that every file of a program is read with its text in memory: `cb.mod`, a file of the
// package and one of a package that it imports.
func TestLoadFrom(t *testing.T) {
	dir := module(t, map[string]string{
		"cb.mod":       "module example.com/wrong\n\ncb 0.1\n",
		"main.cb":      "package other\n",
		"util/util.cb": "package other\n",
	})
	texts := Texts{}.With(filepath.Join(dir, "cb.mod"), "module example.com/x\n\ncb 0.1\n")
	texts = texts.With(filepath.Join(dir, "main.cb"), "package main\n\nimport \"example.com/x/util\"\n\nfunc main() { util.F() }\n")
	texts = texts.With(filepath.Join(dir, "util/util.cb"), "package util\n\nfunc F() {}\n")
	prog, diags := LoadFrom(texts, []string{dir}, target.Target{}, nil)
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	if prog.Module != "example.com/x" {
		t.Errorf("the module is %q", prog.Module)
	}
	names := map[string]bool{}
	for _, p := range prog.Packages {
		names[p.Path] = true
	}
	if !names["example.com/x/util"] {
		t.Errorf("the packages are %v", names)
	}
	if text, held := prog.Texts.Held(filepath.Join(dir, "main.cb")); !held || text == "package other\n" {
		t.Errorf("the program was read from %q, %t", text, held)
	}
}
