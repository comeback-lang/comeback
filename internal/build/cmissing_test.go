package build

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// TestDirectives finds the lines that have clang read a file, and those that define a macro.
func TestDirectives(t *testing.T) {
	for text, want := range map[string]string{
		"#include \"a.h\" // b\n":                                   "1 include \"a.h\"",
		" #\tinclude_next <a.h>":                                    "1 include_next <a.h>",
		"\n# embed NAME limit(3)\n":                                 "2 embed NAME limit(3)",
		"#import<a.h>\r\n#include \"b.h\"\r\n":                      "1 import <a.h>|2 include \"b.h\"",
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
		"#warning use src/*.h\n #  error a \"/* b\n#include <a.h>":  "3 include <a.h>",
		"s = R\"(\n#include <b.h>\n/* \")\";\n#include <a.h>":       "4 include <a.h>",
		"s = u8R\"x(\n)\"\n)x\"; // \"\n#include <a.h>":             "4 include <a.h>",
		"s = VAR\"(\";\n#include <a.h>":                             "2 include <a.h>",
		"#define A \"\\\"/*\"\n#include A(b) // c":                  "1 define A \"\\\"/*\"|2 include A(b)",
		" #  \t include  \"a  b.h\"  \n#include  F( a,\t  b )":      "1 include \"a  b.h\"|2 include F( a,\tb )",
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

// TestWhereANameStands finds the name of the file in the line that asks for it.
func TestWhereANameStands(t *testing.T) {
	for text, want := range map[string]string{
		"#include \"a.h\" // \"a.h\" is ours": "9 \"a.h\"",
		"#include A /* A is ours */":          "9 A",
		"/* <a.h> */ # include /* */ <a.h>":   "28 <a.h>",
		"#include P(a) + 1":                   "9 P(a)",
		"#embed A limit(1)":                   "7 A",
		"#embed \"a\" limit(1)":               "7 \"a\"",
		"#include \\\n<a.h>":                  "11 <a.h>",
		"#include P(a":                        "9 P(a",
	} {
		for _, d := range directives("a.c", text) {
			if got := strconv.Itoa(d.at) + " " + text[d.at:d.end]; got != want {
				t.Errorf("%q: got %q, want %q", text, got, want)
			}
		}
	}
}

// TestLongLines takes lines apart that a program made, in a time that grows with their length alone.
func TestLongLines(t *testing.T) {
	blank := strings.Repeat(" ", 1<<20)
	for _, text := range []string{blank + "#include \"a.h\"", "#" + blank + "include \"a.h\"", "#include \"" + blank + "\"", "#include <" + blank + ">", "#include /*" + blank + "*/ A", "#include" + blank + "A" + blank, "#define A " + strings.Repeat("\"\"<", 1<<19)} {
		if found := directives("a.c", text); len(found) != 1 {
			t.Errorf("%q: got %d lines", text[:20], len(found))
		}
	}
}

// TestManyLinesOfOneNumber finds a line among thousands that a `#line` gives the same number, each of which goes on
// over all those behind it.
func TestManyLinesOfOneNumber(t *testing.T) {
	text := "/*\n" + strings.Repeat("#line 5 \"x\" \\\n", 1<<16) + "*/\n#line 5 \"x\"\n#include \"a.h\"\n"
	if d, is := lineOf(step{path: "a.c", called: "x", line: 5, kind: "include", name: "a.h"}, text); !is || d.line != 1<<16+4 {
		t.Errorf("got line %d", d.line)
	}
}

// TestAsking finds the line with an `#embed` that asks for a file which is not there.
func TestAsking(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "there.bin"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text, name string
		line       int // 0 where none is found
		macro      string
	}{
		{"#include <a>\n#embed <b>\n#embed <a>\n#embed <a>", "a", 3, ""},
		{"#embed \".//a\" limit(1)", "a", 1, ""},
		{"#embed \"b\\a\"", "b/a", 1, ""},
		{"#embed \"there.bin\"\n#embed <there.bin>", "there.bin", 2, ""},
		{"#embed \"there.bin\"", "there.bin", 1, ""},
		{"#define A <b>\n#define B C\n#define C \"a\"\n#embed A\n#embed B", "a", 5, "B"},
		{"#define A A\n#embed A", "a", 2, "A"},
		{"#embed A(b)\n#embed \"b\"", "a", 1, "A(b)"},
		{"#embed A\n#embed B", "a", 0, ""},
		{"#embed \"b\"", "a", 0, ""},
	} {
		l := asking(directives(filepath.Join(root, "a.c"), c.text), c.name)
		if l.line.line != c.line || l.found != (c.line > 0) || l.macro != c.macro || l.name == "" {
			t.Errorf("%q: got line %d, macro %q and name %q", c.text, l.line.line, l.macro, l.name)
		}
	}
}

// TestSteps reads what clang carried out from the text that it makes of a C file.
func TestSteps(t *testing.T) {
	text := `# 1 "/p/a.c"
# 1 "<built-in>" 1
# 1 "<built-in>" 3
#include "none.h" /* clang -E -dI */
# 1 "/p/a.c" 2
#include <s.h> /* clang -E -dI */
# 1 "/p/a.c"
# 1 "/sys/s.h" 1 3 4

#include <t.h> /* clang -E -dI */
int s;
# 2 "/p/a.c" 2

#include "b\c.h" /* clang -E -dI */
# 1 "/p/b\\\"c.h" 1
#include_next <s.h> /* clang -E -dI */
# 4 "/p/a.c" 2
# 70 "a.y"
char s[] = R"(
#include "raw.h" /* clang -E -dI */
# 9 "/etc/word" 1
)" R"x()";
)x";
#import "d.h" /* clang -E -dI */`
	want := []step{
		{path: "<built-in>", called: "<built-in>", line: 1, kind: "include", name: "none.h", above: -1},
		{path: "/p/a.c", called: "/p/a.c", line: 1, kind: "include", name: "s.h", angled: true, into: "/sys/s.h", above: -1},
		{path: "/sys/s.h", called: "/sys/s.h", line: 2, kind: "include", name: "t.h", angled: true, above: 1},
		{path: "/p/a.c", called: "/p/a.c", line: 3, kind: "include", name: `b\c.h`, into: `/p/b\"c.h`, above: -1},
		{path: `/p/b\"c.h`, called: `/p/b\"c.h`, line: 1, kind: "include_next", name: "s.h", angled: true, above: 3},
		{path: "/p/a.c", called: "a.y", line: 71, kind: "import", name: "d.h", above: -1},
	}
	if got := steps(text); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for _, other := range []string{"", "\n", "# 1 \"/p/a.c\" 2\n# 1 \"b\" 2\n#include", "#include \"a.h\" /* clang -E -dI */", "# 1 \"a", "# x \"a\" 1"} {
		if got := steps(other); len(got) != 0 {
			t.Errorf("%q: got %+v", other, got)
		}
	}
}

// TestOpenBehind tells whether a line of C ends in a raw text.
func TestOpenBehind(t *testing.T) {
	for _, c := range []struct{ line, open, want string }{
		{`int a;`, ``, ``},
		{`s = R"(`, ``, `)"`},
		{`s = R"(a)" "b" LR"x()"`, ``, `)x"`},
		{`)" , c = '"', R"(`, `)"`, `)"`},
		{`)x"`, `)"`, `)"`},
		{`s = "R\"(" VAR"(" '\''`, ``, ``},
		{`s = R"a b(`, ``, ``},
		{``, `)"`, `)"`},
	} {
		if got := openBehind(c.line, c.open); got != c.want {
			t.Errorf("%s: got %q, want %q", c.line, got, c.want)
		}
	}
}

// TestAskedFor tells a file that is not there from one that clang does not read again.
func TestAskedFor(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "own.h"), []byte{}, 0o644); err != nil {
		t.Fatal(err)
	}
	a, lib := filepath.Join(root, "a.c"), filepath.Join(root, "lib", "b.h")
	read := []string{a, lib, "/usr/include/stdio.h"}
	for name, c := range map[string]struct {
		taken []step
		want  []int
	}{
		"in quotes, beside one file and not the other": {[]step{{path: a, name: "own.h", into: "x"}, {path: a, name: "own.h"}, {path: lib, name: "own.h"}}, []int{2}},
		"the next one of the name":                     {[]step{{path: a, name: "own.h", angled: true, into: "x"}, {path: a, name: "own.h", angled: true}, {path: lib, name: "own.h", kind: "include_next"}}, []int{2}},
		"two times":                                    {[]step{{path: a, name: "own.h", angled: true}, {path: a, name: "c.h"}, {path: lib, name: "own.h", angled: true}}, []int{0, 2}},
		"there, and not to be read":                    {[]step{{path: a, name: "own.h"}}, []int{0}},
		"in no file that was read":                     {[]step{{path: "/etc/word", name: "own.h", angled: true}}, []int{}},
		"in one that is named as another one that was": {[]step{{path: `\usr/include/stdio.h`, name: "own.h", angled: true}, {path: ".//usr/include/stdio.h", name: "own.h", angled: true}}, []int{}},
		"with a dot beside one that is there":          {[]step{{path: a, name: "own.h", angled: true, into: "x"}, {path: a, name: "./own.h", angled: true}, {path: lib, name: "own.h", kind: "include_next"}}, []int{2}},
		"with another sign beside one that is there":   {[]step{{path: a, name: "own.h", angled: true, into: "x"}, {path: a, name: "own.h", angled: true}, {path: a, name: `.\own.h`}}, []int{2}},
	} {
		if got := askedFor(c.taken, read, "own.h"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

// TestLineOf finds the line of a file that clang names by the number which it has after a `#line`.
func TestLineOf(t *testing.T) {
	for _, c := range []struct {
		text string
		s    step
		want int // 0 where there is none
	}{
		{"int a;\n#include <a.h>\n", step{line: 2, kind: "include", name: "a.h", angled: true}, 2},
		{"int a;\n#include \"a.h\"\n", step{line: 2, kind: "include", name: "a.h", angled: true}, 0},
		{"/*\n*/ #include A\n", step{line: 2, kind: "include", name: "a.h"}, 2},
		{"#line 70 \"a.y\"\n\n#include A\n", step{called: "a.y", line: 71, kind: "include", name: "a.h"}, 3},
		{"#line 3\n#include \"b.h\"\n#include \"a.h\"\n#include \"a.h\"\n", step{line: 4, kind: "include", name: "a.h"}, 3},
		{"#include \"a.h\"\n", step{line: 9, kind: "include", name: "a.h"}, 1},
		{"#include A\n#include \"a.h\"\n", step{line: 9, kind: "include", name: "a.h"}, 0},
		{"#line 5 \"p.y\"\n#include A\n#line 5 \"p.y\"\n#include \"a.h\"\n", step{called: "p.y", line: 5, kind: "include", name: "a.h"}, 4},
		{"#line 5 \"p.y\"\n#include A\n#line 5 \"p.y\"\n#include B\n", step{called: "p.y", line: 5, kind: "include", name: "a.h"}, 0},
		{"#include A\n#include \"b.h\"\n", step{line: 9, kind: "include", name: "a.h"}, 1},
		{"#include A\n#include B\n", step{line: 9, kind: "include", name: "a.h"}, 0},
		{"#line 5 \"src\\\\parse.y\"\nint a;\n#include A\n#include B\n", step{called: `src\parse.y`, line: 6, kind: "include", name: "a.h"}, 3},
		{"#line 1 \"x.y\"\n#include \"b.h\"\n#line 1 \"x.y\"\n#include \"a.h\"\n#include \"a.h\"\n", step{called: "x.y", line: 1, kind: "include", name: "a.h"}, 4},
		{"#include \"a.h\"\n", step{line: 1, kind: "embed", name: "a.h"}, 0},
	} {
		c.s.path = "a.c"
		if c.s.called == "" {
			c.s.called = c.s.path
		}
		d, is := lineOf(c.s, c.text)
		if is != (c.want > 0) || d.line != c.want || is && !strings.HasPrefix(c.text[d.from:], "#include") {
			t.Errorf("%q: got line %d", c.text, d.line)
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
	for _, file := range []string{`a\b.h`, "in/c.h", `in/d\e\f.h`, `in/\g.h`} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]bool{"/a/b.h": true, "/a/c.h": false, "/in/d/e/f.h": true, "/in/d/e": false, "/in/c.h/x.h": false, "/gone/b.h": false, "/in//g.h": true, "/in//c.h": false} {
		if got := perhapsMisspelt(root + path); got != want {
			t.Errorf("%s: got %v", path, got)
		}
	}
}
