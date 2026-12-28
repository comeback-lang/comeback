package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
)

// TestDirectives finds the lines that have clang read a file, and those that define a macro.
func TestDirectives(t *testing.T) {
	for text, want := range map[string]string{
		"#include \"a.h\" // b\n":                                   "1 include \"a.h\"",
		" #\tinclude_next <a.h>":                                    "1 include <a.h>",
		"\n# embed NAME limit(3)\n":                                 "2 embed NAME limit(3)",
		"#import<a.h>\r\n#include \"b.h\"\r\n":                      "1 include <a.h>|2 include \"b.h\"",
		"#included \"a.h\"\n#error 'x' file not found\nint i;":      "",
		"#include /* a */ \"a.h\"":                                  "1 include \"a.h\"",
		"/* a */ #/**/include <a.h>":                                "1 include <a.h>",
		"/* a\n * a */ # embed A /* b\n */\n#include B":             "2 embed A|4 include B",
		"\ufeff#include A":                                          "1 include A",
		"\f%:include <a.h>":                                         "1 include <a.h>",
		"#inc\\\nlude \\ \n<a.h>\n#include B":                       "1 include <a.h>|4 include B",
		"/* #include <a.h>\n#include <b.h>\n*/\n#include <c.h>":     "4 include <c.h>",
		"// a \\\n#include <a.h>\n#include <b.h>":                   "3 include <b.h>",
		"char s[] = \"/*\"; // */\n#include <a.h>":                  "2 include <a.h>",
		"char s[] = \"\\\"/*\", c = '\"';\n#include <a.h>":          "2 include <a.h>",
		"#include <sys//a.h>\n#include \"b/*.h\"\n#include \"c\\\"": "1 include <sys//a.h>|2 include \"b/*.h\"|3 include \"c\\\"",
		"#define A \"a.h\"\n#define B(x) <x.h>\n#if A < B /* < */":  "1 define A \"a.h\"|2 define B(x) <x.h>",
		"_Pragma(\"GCC dependency \\\"include.h\\\"\")":             "",
		"/* never closed\n#include <a.h>":                           "",
		"#include":                                                  "1 include ",
	} {
		got := []string{}
		for _, d := range directives("a.c", text) {
			if d.path != "a.c" || d.from > d.to || d.to > len(text) {
				t.Errorf("%q: the line is from %d to %d of %s", text, d.from, d.to, d.path)
			}
			got = append(got, strings.TrimRight(string(rune('0'+d.line)), "")+" "+d.kind+" "+d.behind)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: got %q, want %q", text, strings.Join(got, "|"), want)
		}
	}
}

// TestAsking finds the line that asks for a file which is not there.
func TestAsking(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "there.h"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text, name string
		line       int // 0 where none is found
		macro      string
	}{
		{"#include <b.h>\n#include <a.h>\n#include <a.h>", "a.h", 2, ""},
		{"#include \".//a.h\"", "a.h", 1, ""},
		{"#include \"b\\a.h\"", "b/a.h", 1, ""},
		{"#include \"there.h\"\n#include <there.h>", "there.h", 2, ""},
		{"#include \"there.h\"", "there.h", 1, ""},
		{"#define A <b.h>\n#define B \"a.h\"\n#include A\n#include B", "a.h", 4, "B"},
		{"#include A(b)\n#include \"b.h\"", "a.h", 1, ""},
		{"#include A\n#include \"b.h\"", "a.h", 1, "A"},
		{"#include A\n#include B", "a.h", 0, ""},
		{"#include \"b.h\"", "a.h", 0, ""},
	} {
		l := asking(directives(filepath.Join(root, "a.c"), c.text), c.name)
		if l.line.line != c.line || l.found != (c.line > 0) || l.macro != c.macro || l.name == "" {
			t.Errorf("%q: got line %d, macro %q and name %q", c.text, l.line.line, l.macro, l.name)
		}
	}
}

// TestReaching finds the way from the program to a header of the system.
func TestReaching(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.c"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	lines := []directive{}
	for path, text := range map[string]string{
		filepath.Join(root, "a.c"): "#include <b.h>\n#include <sys/a.h>\n",
		"/usr/include/sys/a.h":     "#include <sys/c.h>\n",
		"/usr/include/sys/c.h":     "#include <d.h>\n#include <sys/a.h>\n",
		"/usr/include/e.h":         "#include <e.h>\n",
	} {
		lines = append(lines, directives(path, text)...)
	}
	program := mir.Program{Root: root}
	for path, want := range map[string]int{"/usr/include/sys/c.h": 2, "/usr/include/sys/a.h": 2, "/usr/include/b.h": 1, "/usr/include/e.h": 0} {
		if d, found := reaching(program, lines, path); found != (want > 0) || d.line != want {
			t.Errorf("%s: got line %d", path, d.line)
		}
	}
}

func TestLegible(t *testing.T) {
	for name, want := range map[string]string{
		"a b.h": "a b.h", "gr\u00f6\u00dfe.h": "gr\u00f6\u00dfe.h", "z\xe9.h": `z\xe9.h`, "a\u200bb.h": `a\u{200b}b.h`, "a\tb": `a\u{9}b`,
	} {
		if got := legible(name); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestPerhapsMisspelt asks whether a name with a backslash may stand behind one that is not there.
func TestPerhapsMisspelt(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{`a\b.h`, "in/c.h", `in/d\e\f.h`} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]bool{"/a/b.h": true, "/a/c.h": false, "/in/d/e/f.h": true, "/in/d/e": false, "/in/c.h/x.h": false, "/gone/b.h": false} {
		if got := perhapsMisspelt(root + path); got != want {
			t.Errorf("%s: got %v", path, got)
		}
	}
}
