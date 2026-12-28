package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// cMain is a program that calls one function of the C file beside it.
const cMain = `package main

import "c"

extern func twice(n c.int) c.int

func main() {
	unsafe {
		println(int(twice(21)))
	}
}
`

const cTwice = "int twice(int n) { return 2 * n; }\n"

// TestCFiles builds programs with C files whose messages, or whose files, are not the same on every
// machine. The other cases are must-fail cases and run cases, called c_file and so on.
func TestCFiles(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("set CB_GOLDEN=1 and CB_BIN to run the test of the C files")
	}
	bin := os.Getenv("CB_BIN")
	// written puts files into a directory of their own, with a program that calls the C beside it.
	written := func(t *testing.T, files map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		all := map[string]string{"app/cb.mod": "module app\ncb 0.1\n", "app/main.cb": cMain}
		for name, text := range files {
			all[name] = text
		}
		for name, text := range all {
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return filepath.Join(dir, "app")
	}
	cb := func(dir string, environment []string, args ...string) (string, bool) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), environment...)
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	refused := []struct {
		name  string
		files map[string]string
		parts []string
	}{
		{"static", map[string]string{"app/a.c": "static " + cTwice + "int use(void) { return twice(1); }\n"}, []string{
			"error[E0308]: the linker found no function `twice` in the C files of the package or in the C library\n",
			"note: `a.c` defines `twice` as `static`, so only that file can call it\n",
			"help: take the word `static` away from it in `a.c`\n",
		}},
		{"misspelt", map[string]string{"app/a.c": "int twise(int n) { return 2 * n; }\n"}, []string{
			"note: no C file of the package defines it: `a.c`\n",
			"help: write `twise`, which `a.c` defines\n",
		}},
		{"a function that nobody has", map[string]string{"app/a.c": "// absent(1) stands in a comment.\nint absent(int n);\n" + "int twice(int n) { return absent(n); }\n"}, []string{
			"error[E0312]: the C file `a.c` calls `absent`, which the linker does not find\n  at a.c:3:27\n",
			"help: where a library has it, name the library above the import of `c`, as in `//cb:link sqlite3`\n",
		}},
		{"left out", map[string]string{"app/a_wasip1.c": cTwice, "app/b.cpp": cTwice, "app/_c.c": cTwice, "app/d_test.c": cTwice}, []string{
			"error[E0308]: the linker found no function `twice` in the C library\n",
			"note: `_c.c` is not compiled with the package: its name starts with `_`\n",
			"note: `a_wasip1.c` is not compiled with the package: its name ends in `_wasip1`\n",
			"note: `b.cpp` is not compiled with the package: cb compiles C with a package, and no other language\n",
			"note: `d_test.c` is not compiled with the package: its name ends in `_test`\n",
		}},
		{"a mistake that shows in a header of the system", map[string]string{"app/a.c": "#define size_t 3\n#include <string.h>\n" + cTwice}, []string{
			"2 | #include <string.h>\n  | ^^^^^^^^^^^^^^^^^^^ clang refuses what is read from here\n",
			"note: the mistake is in line ",
			"\ncb: found 1 error;",
		}},
		{"a struct by value", map[string]string{"app/a.c": "struct point { double x, y; };\nstruct point twice(struct point p) { return p; }\n"}, []string{
			"error[E0309]: the C function `twice` does not take and return what this declaration says\n",
			" -> struct`\n",
			"note: a struct that C takes or returns by value has no way yet from an `extern` declaration\n",
			"help: let the C function take and return a pointer to the struct\n",
		}},
		{"a header of a library that is not installed", map[string]string{"app/a.c": "#include <openssl/no_such_header.h>\n" + cTwice}, []string{
			"help: install the files for building with it: `apt install libssl-dev` on Debian and Ubuntu, ",
			"help: where the header lies in a folder of its own, name the folder: `cb build --c-include=FOLDER`\n",
		}},
	}
	for _, c := range refused {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, ok := cb(written(t, c.files), nil, "build", "-o", "none", ".")
			for _, part := range c.parts {
				if ok || !strings.Contains(out, part) {
					t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
				}
			}
		})
	}
	t.Run("a link that leads out", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"twice.c": cTwice, "shapes.h": "", "app/in/b.h": "#define TWO 2\n"})
		if err := os.Symlink("../twice.c", filepath.Join(dir, "a.c")); err != nil {
			t.Fatal(err)
		}
		out, ok := cb(dir, nil, "build", "-o", "none", ".")
		if ok || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` is a link that leads out of the program\n") {
			t.Errorf("a C file that is a link to elsewhere: got ok=%v and\n%s", ok, out)
		}
		// A header may be such a link no more than the file itself, and one that stays in the program may.
		if err := os.Remove(filepath.Join(dir, "a.c")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte("#include \"b.h\"\n#include \"c.h\"\n"+cTwice), 0o644); err != nil {
			t.Fatal(err)
		}
		for link, to := range map[string]string{"b.h": "in/b.h", "c.h": "../shapes.h"} {
			if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
				t.Fatal(err)
			}
		}
		out, ok = cb(dir, nil, "build", "-o", "none", ".")
		if want := "2 | #include \"c.h\"\n  |          ^^^^^ read from here\n"; ok || !strings.Contains(out, want) || !strings.Contains(out, "found 1 error") {
			t.Errorf("a header that is a link to elsewhere: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("names with a backslash", func(t *testing.T) {
		t.Parallel()
		// clang lists the link as `x/value.h`, which is a file of the program as well.
		dir := written(t, map[string]string{"value.h": "#define TWO 2\n", "app/x/value.h": "#define TWO 3\n", "app/a.c": "#include \"x\\value.h\"\nint twice(int n) { return TWO * n; }\n"})
		if err := os.Symlink("../value.h", filepath.Join(dir, "x\\value.h")); err != nil {
			t.Fatal(err)
		}
		out, ok := cb(dir, nil, "run", ".")
		if ok || !strings.HasPrefix(out, "error[E1116]: a name with a backslash in it stands beside what the C file `a.c` reads: `x\\value.h`\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("names with the end of a line", func(t *testing.T) {
		t.Parallel()
		// clang lists the link as two files, `value.h-R"(` in the program and `/usr/include/x)"`. Only the
		// macro can write the name on two lines, in one text.
		dir := written(t, map[string]string{"value.h": "#define TWO 2\n", "app/value.h-R\"(": "", "app/value.h-R\"(\n/usr/include/a": ""})
		if err := os.Symlink("../../../../value.h", filepath.Join(dir, "value.h-R\"(\n", "usr", "include", "x)\"")); err != nil {
			t.Fatal(err)
		}
		text := "#define NAME <" + dir + "/value.h-R\"(\n/usr/include/x)\">\n#include NAME\nint twice(int n) { return TWO * n; }\n"
		if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, ok := cb(dir, nil, "run", "."); ok || !strings.HasPrefix(out, "error[E1116]: a name with the end of a line in it stands beside what the C file `a.c` reads: `value.h-R\"(\\n`\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a file from elsewhere before one that is missing", func(t *testing.T) {
		t.Parallel()
		// clang gives no list of what it read for these, and its message would show a piece of the file.
		for name, end := range map[string]string{"a header": "#include \"nowhere.h\"\n", "a file": "const char all[] = {\n#embed \"nowhere.bin\"\n};\n"} {
			dir := written(t, map[string]string{"word.h": "#define WORD \"a word\"\n", "app/a.c": "#include \"link.h\"\n_Static_assert(0, WORD);\n" + end + cTwice})
			if err := os.Symlink("../word.h", filepath.Join(dir, "link.h")); err != nil {
				t.Fatal(err)
			}
			if out, ok := cb(dir, nil, "run", "."); ok || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` reads `link.h`, which is no file of the program\n") || strings.Contains(out, "a word") {
				t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
			}
		}
	})
	t.Run("a file from elsewhere under a name that clang corrects", func(t *testing.T) {
		t.Parallel()
		// clang says that it finds no such file, looks for one of a close name, and goes on in that. Where
		// another header is missing it gives no list of what it read.
		for _, line := range []string{"#include <in/../../word.h>", "#include \"in/../../word.h;\""} {
			dir := written(t, map[string]string{"word.h": "hunter2 x;\n", "app/in/a.h": "", "app/a.c": line + "\n#include \"nowhere.h\"\n" + cTwice})
			if out, ok := cb(dir, nil, "run", "."); ok || strings.Contains(out, "hunter2") || !strings.Contains(out, "word.h") {
				t.Errorf("%s: got ok=%v and\n%s", line, ok, out)
			}
		}
		dir := written(t, map[string]string{"app/own.h": "", "app/a.c": "#include \"own.h \"\n" + cTwice})
		if out, ok := cb(dir, nil, "run", "."); ok || !strings.Contains(out, "error[E1115]: the header `own.h ` was not found\n") || !strings.Contains(out, "help: write `#include \"own.h\"`, which is there\n") {
			t.Errorf("a space at the end: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a message of clang that a file writes", func(t *testing.T) {
		t.Parallel()
		// Behind a header that is missing clang may read a file that is in no list, so nothing that it says
		// from there on is shown.
		word := "#include <in/../../word.h>\n"
		inside := "a.c:3:10: error: 'x.h' file not found, did you mean 'b"
		first := "the header `in/../../word.h` was not found\n"
		for name, c := range map[string]struct{ outside, text, want string }{
			"an attribute": {"#define WORD \"hunter2\"\n", word + "void uf(int x) __attribute__((diagnose_if(1, \"'\" WORD \"' file not found\", \"error\")));\nvoid ug(void) { uf(1); }\n#include \"nowhere.h\"\n", first},
			"a macro":      {"#define WORD \"hunter2.h\"\n", word + "#include WORD\n", first},
			"a header":     {"#include \"hunter2/private.h\"\n", word, first},
			"a note":       {"#define WORD \"hunter2\"\n", word + "#if 0\n#include M\n#endif\n#line 3 \"a.c\"\n#pragma GCC error \"' file not found\"\n#line 3 \"a.c\"\nstatic void uf(int x) __attribute__((overloadable, enable_if(x > 5, \"' file not found, \" WORD)));\n#line 3 \"a.c\"\nvoid ug(void) { uf(1); }\n#include \"nowhere.h\"\n", first},
			"a name":       {"hunter2\n", "#include \"!" + inside + "\"\n#if 0\n#include \"x.h\"\n#endif\n#include \"nowhere.h\"\n", "the header `!a.c:3:10: error: 'x.h` was not found\n"},
			"a word":       {"hunter2\n", "__attribute__((unavailable(\"' file not found\"))) extern int\n#include <in/../../word.h>\n;\n#include \"nowhere.h\"\n", first},
		} {
			dir := written(t, map[string]string{"word.h": c.outside, "app/in/a.h": "", "app/a.c": c.text + cTwice})
			if err := os.Symlink("../word.h", filepath.Join(dir, inside)); err != nil {
				t.Fatal(err)
			}
			if out, ok := cb(dir, nil, "run", "."); ok || strings.Contains(out, "hunter2") || !strings.Contains(out, "error[E1115]: "+c.want) || strings.Contains(out, "which is there") {
				t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
			}
		}
		dir := written(t, map[string]string{"app/a.c": "#error 'x' file not found, did you mean 'y'?\n" + cTwice})
		if out, ok := cb(dir, nil, "run", "."); ok || !strings.HasPrefix(out, "error[E1115]: `x` file not found, did you mean `y`?\n") || strings.Contains(out, "help") {
			t.Errorf("a directive: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a header that is missing", func(t *testing.T) {
		t.Parallel()
		// The message names it, wherever and however the line stands that asks for it.
		plain := "the header `zlibx.h` was not found\n"
		for name, c := range map[string]struct{ text, want, help string }{
			"behind a comment":            {"/* zlib\n * for x */ #include <zlibx.h>\n", plain, "--c-include=FOLDER"},
			"with a comment in the line":  {"#include /* zlib */ \"zlibx.h\"\n", plain, "--c-include=FOLDER"},
			"over two lines":              {"#inc\\\nlude \"zlibx.h\"\n", plain, "--c-include=FOLDER"},
			"with a byte order mark":      {"\ufeff#include \"zlibx.h\"\n", plain, "--c-include=FOLDER"},
			"in a line of another file":   {"#line 7 \"sub\\\\gen.y\"\n#include \"zlibx.h\"\n", plain, "--c-include=FOLDER"},
			"with a byte that is no text": {"#include \"z\xe9.h\"\n", "the header `z<0xE9>.h` was not found\n", "--c-include=FOLDER"},
			"behind a mistake":            {"int x = y;\n#include \"zlibx.h\"\n", plain, "--c-include=FOLDER"},
			"named by a macro":            {"#define H <own.h>\n#include H\n", "the header `own.h`, which `H` stands for, was not found\n", "write the name in quotes, `#define H \"own.h\"`:"},
			"with a sign too many":        {"#define H \"own.h;\"\n#include H\n", "the header `own.h;`, which `H` stands for, was not found\n", "write `#define H \"own.h\"`, which is there\n"},
			"with a space too many":       {"#include <stdio.h >\n", "the header `stdio.h ` was not found\n", "write `#include <stdio.h>`, which is there\n"},
			"a file between brackets":     {"const char all[] = {\n#embed <own.h>\n};\n", "the file `own.h` was not found\n", "write the name in quotes, `#embed \"own.h\"`:"},
		} {
			dir := written(t, map[string]string{"app/own.h": "int own;\n", "app/a.c": c.text + cTwice})
			if out, ok := cb(dir, nil, "run", "."); ok || !strings.Contains(out, "error[E1115]: "+c.want) || !strings.Contains(out, c.help) || strings.Contains(out, "gave up") {
				t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
			}
		}
	})
	t.Run("a clang that ends without a word on what it read", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"word.h": "#define WORD \"a word\"\n", "app/a.c": "#include \"link.h\"\n_Static_assert(0, WORD);\n#pragma clang __debug crash\n" + cTwice})
		if err := os.Symlink("../word.h", filepath.Join(dir, "link.h")); err != nil {
			t.Fatal(err)
		}
		out, ok := cb(dir, nil, "run", ".")
		if ok || !strings.HasPrefix(out, "error[E1115]: clang gave up on the C file `a.c`, and names no line of it\n") || strings.Contains(out, "a word") || strings.Contains(out, "clang said") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a file that is read only for the message", func(t *testing.T) {
		t.Parallel()
		// The pragma counts when clang looks for mistakes, and not when it expands the macros.
		count := "#pragma pack(push, __COUNTER__)\n#if __COUNTER__ == 1\n#include \"../word.h\"\n#endif\n"
		for name, rest := range map[string]string{"a mistake": "int x = y;\n", "a header that is missing": "#include \"nowhere.h\"\n"} {
			dir := written(t, map[string]string{"word.h": "hunter2 x;\n", "app/a.c": count + rest + cTwice})
			if out, ok := cb(dir, nil, "run", "."); ok || strings.Contains(out, "hunter2") || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` reads `../word.h`, which is no file of the program\n  at a.c:3:10\n") {
				t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
			}
		}
		// And this one counts only when it expands them.
		count = strings.ReplaceAll(count, "pack(push, __COUNTER__)", "omp __COUNTER__")
		dir := written(t, map[string]string{"word.h": "#define KEY(a, b) a\nKEY(hunter2)\n", "app/a.c": strings.Replace(count, "#endif", "#include \"nowhere.h\"\n#endif", 1) + cTwice})
		if out, ok := cb(dir, nil, "run", "."); ok || strings.Contains(out, "hunter2") {
			t.Errorf("a header that is missing in the first run: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a function that clang calls by itself", func(t *testing.T) {
		t.Parallel()
		files := func(own string, other string) map[string]string {
			return map[string]string{
				"app/main.cb":     strings.Replace(strings.Replace(cMain, `import "c"`, "import (\n\t\"app/other\"\n\t\"c\"\n)", 1), "int(twice(21))", "int(twice(21)), other.Use()", 1),
				"app/a.c":         own + cTwice,
				"app/other/b.cb":  "package other\n\nimport \"c\"\n\nextern func use() c.int\n\n// Use calls a function of C.\nfunc Use() int {\n\tunsafe {\n\t\treturn int(use())\n\t}\n}\n",
				"app/other/b.c":   other,
				"app/other/own.h": "int ready;\n",
			}
		}
		// The name stands in a text, which is none of assembly, and in the name of a file.
		for name, rest := range map[string]string{
			"a text":      "const char *word = \"nearbyint\";\n",
			"a line mark": "#include \"nearbyint.h\"\n",
			"assembly":    "__asm__(\"# nearbyint\\n\");\n",
		} {
			all := files("double nearbyint(double x) { return 7777; }\n", rest+"#include <math.h>\nint use(void) { __asm__ volatile(\"nop\"); volatile double d = 2.4; return nearbyint(d); }\n")
			all["app/other/nearbyint.h"] = ""
			if out, ok := cb(written(t, all), nil, "run", "--c-asm", "."); ok || !strings.Contains(out, "error[E1118]: the C file `a.c` defines `nearbyint`, ") {
				t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
			}
		}
		// Assembly calls it by its name, and the file has the header that declares it.
		if runtime.GOARCH == "amd64" {
			call := func(before string) string {
				return "int use(void) { int n; __asm__ volatile(\"" + before + "call getppid@PLT\" : \"=a\"(n) :: \"memory\", \"cc\", \"rcx\", \"rdx\", \"rsi\", \"rdi\", \"r8\", \"r9\", \"r10\", \"r11\"); return n; }\n"
			}
			for name, rest := range map[string]string{
				"a call of assembly":            call(""),
				"a call where there may be one": call(".weak getppid\\n"),
				"assembly of its own":           "__asm__(\".text\\n.weak getppid\\n.globl use\\nuse: jmp getppid@PLT\");\n",
			} {
				all := files("int getppid(void) { return 7777; }\n", "#include <unistd.h>\n"+rest)
				if out, ok := cb(written(t, all), nil, "run", "--c-asm", "."); ok || !strings.Contains(out, "error[E1118]: the C file `a.c` defines `getppid`, and `other/b.c`, of the package `other`, means the one of the system\n") {
					t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
				}
			}
			// The names of the program that instructions of clang have as well: none of these is ever a call.
			all := files("int prefetch(int n) { return n + 5; }\nint start(int n) { return n + 7; }\n",
				"#include \"both.h\"\n__asm__(\".text\\ntramp: jmp prefetch@PLT\\ntramp2: jmp start@PLT\");\nint tramp(int) __asm__(\"tramp\"), tramp2(int) __asm__(\"tramp2\");\nvoid fill(int *p) { *p = 1; }\nint use(void) { int n[9]; fill(n); __builtin_prefetch(n); return tramp(n[0]) * 100 + tramp2(n[0]); }\n")
			all["app/other/both.h"] = "int prefetch(int);\nint start(int);\n"
			if out, ok := cb(written(t, all), nil, "run", "--c-asm", "."); !ok || out != "42 608\n" {
				t.Errorf("names of instructions: got ok=%v and\n%s", ok, out)
			}
		}
		for name, c := range map[string]struct{ own, other string }{
			"nearbyint": {"double nearbyint(double x) { return 7777; }\n", "#include <math.h>\nint use(void) { volatile double d = 2.4; return nearbyint(d); }\n"},
			"wcslen":    {"unsigned long wcslen(const int *text) { return 7777; }\n", "static int text[] = {1, 2, 3, 0};\nint use(void) { int *p = text; unsigned long n = 0; __asm__ volatile(\"\" : \"+r\"(p)); while (p[n]) n++; return n; }\n"},
		} {
			out, ok := cb(written(t, files(c.own, c.other)), nil, "run", "-O", "--c-asm", ".")
			if ok && name == "wcslen" && out == "42 3\n" {
				// A clang may leave the loop as it is.
				continue
			}
			for _, part := range []string{
				"error[E1118]: the C file `a.c` defines `" + name + "`, and `other/b.c`, of the package `other`, means the one of the system\n",
				"note: clang has `other/b.c` call `" + name + "` for something that the file writes in another way, and the linker would give it this one without a word: ",
			} {
				if ok || !strings.Contains(out, part) {
					t.Errorf("%s: got ok=%v and\n%s\nwithout\n%s", name, ok, out, part)
				}
			}
		}
	})
	t.Run("an inline function of two packages", func(t *testing.T) {
		t.Parallel()
		// With `-O` clang looks at the copy in the header, and `other/b.c` asks for the function of `a.c`.
		out, ok := cb(written(t, map[string]string{
			"app/main.cb":    strings.Replace(strings.Replace(cMain, `import "c"`, "import (\n\t\"app/other\"\n\t\"c\"\n)", 1), "int(twice(21))", "int(twice(21)), other.Use()", 1),
			"app/a.h":        "inline int down(const void *a, const void *b) { return *(const int *)b - *(const int *)a; }\n",
			"app/a.c":        "#include \"a.h\"\nextern inline int down(const void *a, const void *b);\n" + cTwice,
			"app/other/b.cb": "package other\n\nimport \"c\"\n\nextern func use() c.int\n\n// Use calls a function of C.\nfunc Use() int {\n\tunsafe {\n\t\treturn int(use())\n\t}\n}\n",
			"app/other/b.c":  "#include \"../a.h\"\n#include <stdlib.h>\nint use(void) { int n[] = {3, 1, 2}; qsort(n, 3, sizeof *n, down); return n[0] * 100 + n[1] * 10 + n[2]; }\n",
		}), nil, "run", "-O", ".")
		if !ok || out != "42 321\n" {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a function that a library asks the program for", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" {
			t.Skip("the linker of macOS looks for such a function when the library is made")
		}
		clang, diags := toolchain.FindClang()
		if len(diags) > 0 {
			t.Skip("no clang")
		}
		ask := "int next(void);\n"
		dir := written(t, map[string]string{"asks.c": ask + "int asked(void) { return next() + 1; }\n", "app/a.c": ask + "int asked(void);\nint next(void) { return 20; }\nint twice(int n) { return 2 * asked(); }\n"})
		folder := filepath.Dir(dir)
		if out, err := exec.Command(clang.Path, "-shared", "-fPIC", "-o", filepath.Join(folder, "libcbasks.so"), filepath.Join(folder, "asks.c")).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		path := filepath.Join(dir, "main.cb")
		if err := os.WriteFile(path, []byte(strings.Replace(cMain, "import \"c\"", "//cb:link cbasks\nimport \"c\"", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		out, ok := cb(dir, nil, "build", "--c-lib="+folder, "-o", "none", ".")
		for _, part := range []string{
			"error[E1118]: a library that is loaded with the program asks for `next`, which the C file `a.c` keeps for the program\n  at a.c:3:5\n",
			"help: where the library is meant to have it, say so in front of the definition: `__attribute__((visibility(\"default\")))`\n",
		} {
			if ok || !strings.Contains(out, part) {
				t.Errorf("got ok=%v and\n%s\nwithout\n%s", ok, out, part)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte("int asked(void);\n__attribute__((visibility(\"default\"))) int next(void) { return 20; }\nint twice(int n) { return 2 * asked(); }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, ok := cb(dir, []string{"LD_LIBRARY_PATH=" + folder}, "run", "--c-lib="+folder, "."); !ok || out != "42\n" {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("names of assembly", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"app/a.c": "__asm__(\".globl write\\n.globl _write\\nwrite:\\n_write:\\n\\t.byte 0\\n\");\n" + cTwice}
		if out, ok := cb(written(t, files), nil, "run", "--c-asm", "."); ok || !strings.HasPrefix(out, "error[E1118]: the C file `a.c` defines `write`, which other code of the program uses as well\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a name of assembly with a version", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("only ELF has them")
		}
		t.Parallel()
		files := map[string]string{"app/a.c": "long own(int a, const void *b, unsigned long n) { return n; }\n__asm__(\".symver own,write@@V1\");\n" + cTwice}
		if out, ok := cb(written(t, files), nil, "run", "--c-asm", "."); ok || !strings.HasPrefix(out, "error[E1118]: the C file `a.c` defines `write`, which other code of the program uses as well\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("assembly in two files, and a sanitizer", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{
			"app/a.c": "int one = 1;\nvoid relax(void) { __asm__ volatile(\"nop\"); }\n" + cTwice,
			"app/z.c": "int two = 2;\nvoid rest(void) { __asm__ volatile(\"nop\"); }\n",
		}
		if out, ok := cb(written(t, files), nil, "run", "--c-asm", "--sanitize=address", "."); !ok || out != "42\n" {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a variable that the C library has as well", func(t *testing.T) {
		t.Parallel()
		// Nothing in the program means the one of the library, and the library does not get this one.
		dir := written(t, map[string]string{"app/a.c": "void *stderr;\nvoid perror(const char *text);\nint twice(int n) { perror(\"twice\"); return 2 * n; }\n"})
		if out, ok := cb(dir, nil, "run", "."); !ok || !strings.Contains(out, "42\n") || !strings.Contains(out, "twice: ") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a name with a control character", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"app/a.c": "#include \"own\x01.h\"\n" + cTwice, "app/own\x01.h": ""})
		if out, ok := cb(dir, nil, "run", "."); ok || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` reads a file with a control character in its name: `") || !strings.Contains(out, "own\\x01.h`\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a directive that a macro writes, of a file that is not there", func(t *testing.T) {
		t.Parallel()
		text := "#define HASH #\nHASH include \"nowhere.h\"\n" + cTwice
		if out, ok := cb(written(t, map[string]string{"app/a.c": text}), nil, "run", "."); ok || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` reads `nowhere.h` with a directive that a macro or a pragma writes\n  at a.c:2:15\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a folder of headers in the program", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"value.h": "#define TWO 2\n", "app/in/own.h": "#define TWO 2\n", "app/a.c": "#include <own.h>\nint twice(int n) { return TWO * n; }\n"})
		if out, ok := cb(dir, nil, "run", "--c-include=in", "."); !ok || out != "42\n" {
			t.Errorf("a header there: got ok=%v and\n%s", ok, out)
		}
		if err := os.Symlink("../../value.h", filepath.Join(dir, "in", "link.h")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte("#include <link.h>\nint twice(int n) { return TWO * n; }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, ok := cb(dir, nil, "run", "--c-include=in", "."); ok || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` reads `in/link.h`, which is no file of the program\n") {
			t.Errorf("a link out of it: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a folder with letters outside of ASCII", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"caf\u00e9 \u65e5/app/cb.mod": "module app\ncb 0.1\n", "caf\u00e9 \u65e5/app/main.cb": cMain,
			"caf\u00e9 \u65e5/app/a.c":               "#include \"gr\u00f6\u00dfe.h\"\n#include <stdlib.h>\nint twice(int n) { return TWO * abs(n); }\n",
			"caf\u00e9 \u65e5/app/gr\u00f6\u00dfe.h": "#define TWO 2\n"})
		dir = filepath.Join(filepath.Dir(dir), "caf\u00e9 \u65e5", "app")
		if out, ok := cb(dir, nil, "run", "."); !ok || out != "42\n" {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("names that a header gives to functions", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("the headers of glibc do it")
		}
		t.Parallel()
		dir := written(t, map[string]string{
			"app/a.c":    cTwice + "int __isoc99_sscanf(const char *s, const char *f, ...) { return 0; }\n",
			"app/b/b.cb": "package b\n\nimport \"c\"\n\nextern func scan() c.int\n\nfunc Scan() int {\n\tunsafe {\n\t\treturn int(scan())\n\t}\n}\n",
			// The label comes from a header outside of the program, as those of the system write it.
			"headers/scan.h": "extern int sscanf(const char *s, const char *f, ...) __asm__(\"\" \"__isoc99_sscanf\");\n",
			"app/b/b.c":      "#include <scan.h>\nint scan(void) {\n\tint n = 0;\n\treturn sscanf(\"7\", \"%d\", &n) + n;\n}\n",
			"app/main.cb":    strings.Replace(cMain, "import \"c\"\n", "import (\n\t\"app/b\"\n\t\"c\"\n)\n", 1) + "\nfunc scanned() int {\n\treturn b.Scan()\n}\n",
		})
		if out, ok := cb(dir, nil, "run", "--c-include=../headers", "."); ok || !strings.HasPrefix(out, "error[E1118]: the C file `a.c` defines `__isoc99_sscanf`, and `b/b.c`, of the package `b`, means the one of the system\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("names with a tab", func(t *testing.T) {
		t.Parallel()
		// The parts of the name of the link are files of the program, seen from where cb runs.
		dir := written(t, map[string]string{"value.h": "#define TWO 2\n", "app/x": "", "app/y.h": "", "app/a.c": "#include \"x\ty.h\"\nint twice(int n) { return TWO * n; }\n"})
		if err := os.Symlink("../value.h", filepath.Join(dir, "x\ty.h")); err != nil {
			t.Fatal(err)
		}
		if out, ok := cb(dir, nil, "run", "."); ok || !strings.Contains(out, "error[E1116]: the C file `a.c` reads `x\ty.h`, which is no file of the program\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a way up behind a link of the system", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"elsewhere/in/a.h": "", "elsewhere/value.h": "#define TWO 2\n", "folder/two.h": "#include \"link/../value.h\"\n", "app/a.c": "#include <two.h>\nint twice(int n) { return TWO * n; }\n"})
		above := filepath.Dir(dir)
		if err := os.Symlink("../elsewhere/in", filepath.Join(above, "folder", "link")); err != nil {
			t.Fatal(err)
		}
		out, ok := cb(dir, nil, "run", "--c-include=../folder", ".")
		if ok || !strings.HasPrefix(out, "error[E1116]: the C file `a.c` reads `") || !strings.Contains(out, "value.h`, which is no file of the program\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("the list of folders cannot be forged", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"value.h": "#define TWO 2\n"})
		folder := filepath.Dir(dir)
		// clang prints the macro where it prints its own list, before it opens the header.
		text := "#define LIST R\"(\n#include <...> search starts here:\n " + folder + "\nEnd of search list.\n)\"\n#pragma clang __debug macro LIST\n#include \"" + folder + "/value.h\"\nint twice(int n) { return TWO * n; }\n"
		if err := os.WriteFile(filepath.Join(dir, "a.c"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, ok := cb(dir, nil, "run", "."); ok || !strings.Contains(out, "error[E1116]: the C file `a.c` reads `"+filepath.Join(folder, "value.h")+"`, which is no file of the program\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("a C file that is no file", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"app/in/b.h": ""})
		if err := os.Symlink("in", filepath.Join(dir, "a.c")); err != nil {
			t.Fatal(err)
		}
		out, ok := cb(dir, nil, "build", "-o", "none", ".")
		if ok || !strings.HasPrefix(out, "error[E0304]: cannot read the C file `a.c`\nnote: the operating system reported: it is a directory, not a regular file\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("second names of functions", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("the object files of macOS have no second names")
		}
		t.Parallel()
		for name, text := range map[string]string{
			"alias": "static int real(int n) { return 2 * n; }\nint twice(int n) __attribute__((alias(\"real\")));\n",
			"weak":  "static int real(int n) { return 2 * n; }\n#pragma weak twice = real\nint twice(int n);\n",
			"ifunc": "static int real(int n) { return 2 * n; }\nstatic void *choose(void) { return real; }\nint twice(int n) __attribute__((ifunc(\"choose\")));\n",
		} {
			if out, ok := cb(written(t, map[string]string{"app/a.c": text}), nil, "run", "."); !ok || out != "42\n" {
				t.Errorf("%s: got ok=%v and\n%s", name, ok, out)
			}
		}
		wrong := "static int real(char *n) { return 2; }\nint twice(char *n) __attribute__((alias(\"real\")));\n"
		if out, ok := cb(written(t, map[string]string{"app/a.c": wrong}), nil, "run", "."); ok || !strings.Contains(out, "note: `a.c` defines it as `(pointer) -> i32`\n") {
			t.Errorf("a second name with other parameters: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("folders of headers", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"app/a.c": "#include <two.h>\nint twice(int n) { return TWO * n; }\n", "two words/two.h": "#include \"value.h\"\n", "two words/value.h": "#define TWO 2\n"})
		folder := filepath.Join(filepath.Dir(dir), "two words")
		for _, flag := range []string{"--c-include=" + folder, "--c-include=../two words"} {
			if out, ok := cb(dir, nil, "run", flag, "."); !ok || out != "42\n" {
				t.Errorf("%s: got ok=%v and\n%s", flag, ok, out)
			}
		}
		// The environment names folders for a C compiler, and not for the C files of a program.
		if out, ok := cb(dir, []string{"CPATH=" + folder, "C_INCLUDE_PATH=" + folder}, "run", "."); ok || !strings.Contains(out, "the header `two.h` was not found") {
			t.Errorf("CPATH: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("assembly that is allowed", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"app/a.c": "int twice(int n) {\n\t__asm__ volatile(\"nop\");\n\treturn 2 * n;\n}\n"})
		cache := "CB_CACHE=" + t.TempDir()
		for range 2 {
			if out, ok := cb(dir, []string{cache}, "run", "--c-asm", "."); !ok || out != "42\n" {
				t.Errorf("with --c-asm: got ok=%v and\n%s", ok, out)
			}
			// The object that was kept is not taken where assembly is not allowed.
			if out, ok := cb(dir, []string{cache}, "run", "."); ok || !strings.Contains(out, "error[E1117]") {
				t.Errorf("without --c-asm: got ok=%v and\n%s", ok, out)
			}
		}
	})
	t.Run("objects that are kept", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"app/a.c": "#include \"two.h\"\nint twice(int n) { return TWO * n; }\n", "app/two.h": "#define TWO 2\n"})
		folder := t.TempDir()
		cache := "CB_CACHE=" + folder
		kept := func() int {
			files, err := os.ReadDir(filepath.Join(folder, "objects"))
			if err != nil {
				t.Fatal(err)
			}
			return len(files)
		}
		for i, step := range []struct {
			header string
			want   string
			files  int
		}{{"#define TWO 2\n", "42\n", 2}, {"#define TWO 2\n", "42\n", 2}, {"#define TWO 3\n", "63\n", 3}} {
			if err := os.WriteFile(filepath.Join(dir, "two.h"), []byte(step.header), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, ok := cb(dir, []string{cache}, "run", "."); !ok || out != step.want {
				t.Errorf("run %d: got ok=%v and\n%s, want\n%s", i+1, ok, out, step.want)
			}
			if got := kept(); got != step.files {
				t.Errorf("run %d: %d objects are kept, want %d", i+1, got, step.files)
			}
		}
		// What the object was found to define is kept with it.
		if err := os.WriteFile(filepath.Join(dir, "b.c"), []byte(cTwice), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, ok := cb(dir, []string{cache}, "run", "."); ok || !strings.Contains(out, "error[E1118]: `twice` is defined in two C files, `a.c` and `b.c`\n") {
			t.Errorf("a second definition beside a kept object: got ok=%v and\n%s", ok, out)
		}
	})
	t.Run("the same program in every folder", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("the linker of macOS gives each program a signature")
		}
		t.Parallel()
		programs := []string{}
		for range 2 {
			dir := written(t, map[string]string{"app/a.c": "#include <assert.h>\nconst char *file(void) { return __builtin_FILE(); }\nint twice(int n) { assert(n > 0); return 2 * n; }\n"})
			if out, ok := cb(dir, []string{"CB_CACHE=off"}, "build", "-o", "program", "."); !ok {
				t.Fatalf("the build failed:\n%s", out)
			}
			text, err := os.ReadFile(filepath.Join(dir, "program"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(text), dir) {
				t.Errorf("the program holds the folder it was built in")
			}
			programs = append(programs, string(text))
		}
		if programs[0] != programs[1] {
			t.Errorf("a program with a C file is another in each folder")
		}
	})
	t.Run("one command", func(t *testing.T) {
		t.Parallel()
		dir := written(t, map[string]string{"app/a.c": cTwice})
		out, ok := cb(dir, nil, "build", "--manifest", "command", ".")
		if ok || !strings.HasPrefix(out, "error[E0304]: no single command builds this program, so `--manifest` has none to write\n") {
			t.Errorf("got ok=%v and\n%s", ok, out)
		}
	})
}
