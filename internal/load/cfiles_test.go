package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/target"
)

// TestCFiles checks which files of C belong to a package, for each target.
func TestCFiles(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"cb.mod": "module app\ncb 0.1\n", "main.cb": "package main\n\nimport \"app/in\"\n", "in/in.cb": "package in\n",
		"a.c": "", "b_linux.c": "", "b_darwin.c": "", "b_wasip1.c": "", "c_test.c": "", "_d.c": "", ".e.c": "", "f.cpp": "", "g.S": "", "h.h": "", "in/i+j-k.l.c": "",
		"sub.c/x.c": "",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wasi, _ := target.Lookup("wasm32-wasip1")
	linux := target.Native
	linux.System = "linux"
	names := func(p Package) (string, string) {
		taken, left := []string{}, []string{}
		for _, f := range p.C {
			taken = append(taken, f.Name)
			if f.Path != filepath.Join(dir, f.Name) && f.Path != filepath.Join(dir, "in", f.Name) {
				t.Errorf("%s lies at %s", f.Name, f.Path)
			}
		}
		for _, f := range p.CLeft {
			left = append(left, f.Name)
		}
		return strings.Join(taken, " "), strings.Join(left, " ")
	}
	for _, c := range []struct {
		on    target.Target
		files []string
		taken string
		left  string
		in    string
	}{
		{linux, []string{dir}, "a.c b_linux.c", ".e.c _d.c b_darwin.c b_wasip1.c c_test.c f.cpp g.S", "i+j-k.l.c"},
		{wasi, []string{dir}, "a.c b_wasip1.c", ".e.c _d.c b_darwin.c b_linux.c c_test.c f.cpp g.S", "i+j-k.l.c"},
		{linux, []string{filepath.Join(dir, "main.cb")}, "", ".e.c _d.c a.c b_darwin.c b_linux.c b_wasip1.c c_test.c f.cpp g.S", "i+j-k.l.c"},
	} {
		prog, diags := Load(c.files, c.on)
		if len(diags) > 0 || prog.Root != dir {
			t.Fatalf("%v: root %q, %+v", c.files, prog.Root, diags)
		}
		if taken, left := names(prog.Packages[prog.Target]); taken != c.taken || left != c.left {
			t.Errorf("%v for %s: the package has %q and leaves out %q", c.files, c.on.Shown(), taken, left)
		}
		if taken, _ := names(prog.Packages[0]); taken != c.in {
			t.Errorf("%v: the imported package has %q", c.files, taken)
		}
	}
}

func TestPlainName(t *testing.T) {
	for name, want := range map[string]string{
		"a.c": "", "A_9+-.c": "", "a b.c": "a space", "@a.c": "`@`", "\u00fc.c": "`\u00fc`", "a\nb.c": "a control character", "a\"b.c": "`\"`", "a$b.c": "`$`",
	} {
		if got, plain := plainName(name); got != want || plain != (want == "") {
			t.Errorf("plainName(%q) = %q, %v", name, got, plain)
		}
	}
}
