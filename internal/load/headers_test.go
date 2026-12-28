package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// inModule writes files into a new module `app` and returns its folder.
func inModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["cb.mod"] = "module app\ncb 0.1\n"
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// readerOf is a reader that a test writes as a function.
type readerOf func(root string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic)

func (r readerOf) Read(root string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
	return r(root, headers, file)
}

// TestHeadersOfAProgram: each header is read once, with the names that all files take from it, and a header
// in the folder of a package is another one than that of the system with the same name.
func TestHeadersOfAProgram(t *testing.T) {
	dir := inModule(t, map[string]string{
		"main.cb":       "package main\n\nimport (\n\t\"app/one\"\n\ttime \"time.h\"\n)\n\nfunc main() {\n\tone.Use()\n\tprintln(time.A, time.B, time.A)\n}\n",
		"more.cb":       "package main\n\nimport t \"time.h\"\n\nfunc more(x point) int {\n\treturn t.C + x.t.D\n}\n",
		"one/one.cb":    "package one\n\nimport clock \"time.h\"\nimport deep \"in/deep.h\"\n\n// Use uses it.\nfunc Use() {\n\tprintln(clock.B, clock.E, deep.F)\n}\n",
		"one/time.h":    "",
		"one/in/a.cb":   "package in\n",
		"one/in/deep.h": "",
	})
	got := []string{}
	reader := readerOf(func(root string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
		if at, err := filepath.EvalSymlinks(dir); err != nil || root != dir && root != at {
			t.Errorf("the root is %s, want %s", root, dir)
		}
		for _, h := range headers {
			line := h.Path + " as " + h.Name + ":"
			if h.Own {
				line = "own " + line
			}
			for _, use := range h.Uses {
				line += " " + use.Name
				if file.Slice(use.Span) != use.Name {
					t.Errorf("%s: the place of `%s` shows `%s`", h.Path, use.Name, file.Slice(use.Span))
				}
			}
			got = append(got, line)
		}
		return make([]header.Made, len(headers)), file, []diag.Diagnostic{}
	})
	if _, diags := LoadWith([]string{dir}, target.Native, reader); len(diags) > 0 {
		t.Fatalf("got %v", diags)
	}
	want := "own app/one/time.h as clock: B E\nown app/one/in/deep.h as deep: F\ntime.h as time: A B C"
	if all := strings.Join(got, "\n"); all != want {
		t.Errorf("got\n%s\nwant\n%s", all, want)
	}
}

// TestHeadersOfOnePath: a header of the system may lie in a folder that is called as the module is, and have the name
// of a header of the program. Each of the two is a package of its own, also for the file that is written for a third.
func TestHeadersOfOnePath(t *testing.T) {
	for _, imports := range []string{"import own \"time.h\"\nimport other \"app/time.h\"\n", "import other \"app/time.h\"\nimport own \"time.h\"\n"} {
		dir := inModule(t, map[string]string{
			"main.cb": "package main\n\n" + imports + "\nfunc main() {\n\tprintln(own.A, other.B)\n}\n",
			"more.cb": "package main\n\n" + imports + "\nfunc more() {\n\tprintln(own.C, other.D)\n}\n",
			"time.h":  "",
		})
		got := map[string]string{}
		reader := readerOf(func(root string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
			for _, h := range headers {
				line := h.Written
				for _, use := range h.Uses {
					line += " " + use.Name
				}
				got[h.Path] = line
			}
			return make([]header.Made, len(headers)), file, []diag.Diagnostic{}
		})
		if _, diags := LoadWith([]string{dir}, target.Native, reader); len(diags) > 0 {
			t.Fatalf("got %v", diags)
		}
		first, second := "time.h A C", "app/time.h B D"
		if len(got) != 2 || got["app/time.h"] == got["of_the_system/app/time.h"]+got["of_the_program/app/time.h"] {
			t.Errorf("got %v", got)
		}
		for path, line := range got {
			if line != first && line != second || !strings.HasSuffix(path, "app/time.h") {
				t.Errorf("%s: %s", path, line)
			}
		}
	}
}

// TestHeadersAreReadLast: where the program itself has a mistake in its imports, no header is read.
func TestHeadersAreReadLast(t *testing.T) {
	reader := readerOf(func(root string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
		t.Errorf("%d headers were read", len(headers))
		return []header.Made{}, file, []diag.Diagnostic{}
	})
	for name, imports := range map[string]string{
		"no header":          "import \"c\"\n",
		"a missing package":  "import own \"own.h\"\nimport \"app/nothing\"\n",
		"a header, no name":  "import own \"own.h\"\nimport \"other.h\"\n",
		"in another case":    "import own \"OWN.h\"\n",
		"a path that climbs": "import own \"../own.h\"\n",
	} {
		dir := inModule(t, map[string]string{"main.cb": "package main\n\n" + imports + "\nfunc main() {\n}\n", "own.h": ""})
		if _, diags := LoadWith([]string{dir}, target.Native, reader); len(diags) == 0 && name != "no header" {
			t.Errorf("%s: nothing was reported", name)
		}
	}
}

// TestHeaderName: a name that is offered for a header is one that a program can write.
func TestHeaderName(t *testing.T) {
	for path, want := range map[string]string{
		"sqlite3.h":     "sqlite3",
		"sys/stat.h":    "stat",
		"3d.h":          "h3d",
		"my-lib+.h":     "my_lib_",
		"c.h":           "c_h",
		"type.h":        "type_h",
		"-.h":           "__h",
		"x.y.h":         "x_y",
		"openssl/ssl.h": "ssl",
	} {
		if got := headerName(path); got != want {
			t.Errorf("headerName(%q) = %q, want %q", path, got, want)
		}
	}
}
