package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// calling is a program that declares two functions of C and calls one of them.
const calling = `package main

import "c"

extern func get_pid() c.int
extern func never_called() c.int

func main() {
	unsafe {
		println(int(get_pid()))
	}
}
`

func buildCalling(t *testing.T) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "calling.cb")
	if err := os.WriteFile(source, []byte(calling), 0o644); err != nil {
		t.Fatal(err)
	}
	return Build(Options{Source: source, Output: filepath.Join(dir, "calling")})
}

// TestUndefinedReadsEveryLinker holds the reading of a linker's words to the three
// forms the linkers cb meets write them in.
func TestUndefinedReadsEveryLinker(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stderr string
		want   string
	}{
		{"GNU ld", "/usr/bin/ld: /tmp/calling-1.o: in function `main.main':\ncalling.cb:(.text+0x2e0): undefined reference to `get_pid'\nclang: error: linker command failed with exit code 1 (use -v to see invocation)\n", "get_pid"},
		{"GNU ld, twice", "x.o: undefined reference to `get_pid'\ny.o: undefined reference to `get_pid'\n", "get_pid"},
		{"lld", "ld.lld: error: undefined symbol: get_pid\n>>> referenced by calling.cb\n>>>               /tmp/calling-1.o:(main.main)\n", "get_pid"},
		{"wasm-ld", "wasm-ld: error: /tmp/calling-1.o: undefined symbol: get_pid\n", "get_pid"},
		{"the linker of macOS", "Undefined symbols for architecture arm64:\n  \"_get_pid\", referenced from:\n      _main.main in calling-1.o\nld: symbol(s) not found for architecture arm64\n", "get_pid"},
		{"two symbols", "a.o: undefined reference to `first'\na.o: undefined reference to `second'\n", "first second"},
		{"another failure", "clang: error: no such file or directory: 'calling.ll'\n", ""},
	} {
		names, lines := undefined(tc.stderr)
		if got := strings.Join(names, " "); got != tc.want || len(lines) != len(names) {
			t.Errorf("%s: got the symbols %q with %d lines, want %q", tc.name, got, len(lines), tc.want)
		}
	}
}

// TestAbsentReadsEveryLinker holds the reading of what the linkers say of a library that they do not
// find to the four forms that they write it in.
func TestAbsentReadsEveryLinker(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stderr string
		want   string
	}{
		{"GNU ld", "/usr/bin/ld: cannot find -lsqlite3: No such file or directory\nclang: error: linker command failed with exit code 1 (use -v to see invocation)\n", "sqlite3"},
		{"GNU ld, two of them, one twice", "/usr/bin/ld: cannot find -lz\n/usr/bin/ld: cannot find -lssl\n/usr/bin/ld: cannot find -lz\n", "z ssl"},
		{"lld", "ld.lld: error: unable to find library -lsqlite3\n", "sqlite3"},
		{"wasm-ld", "wasm-ld: error: unable to find library -lsqlite3\n", "sqlite3"},
		{"the linker of macOS", "ld: library 'sqlite3' not found\nclang: error: linker command failed with exit code 1 (use -v to see invocation)\n", "sqlite3"},
		{"the older linker of macOS", "ld: library not found for -lsqlite3\n", "sqlite3"},
		{"another failure", "x.o: undefined reference to `library'\n", ""},
	} {
		names, lines := absent(tc.stderr)
		if got := strings.Join(names, " "); got != tc.want || len(lines) != len(names) {
			t.Errorf("%s: got the libraries %q with %d lines, want %q", tc.name, got, len(lines), tc.want)
		}
	}
}

// TestExternNotFound checks what cb says when the linker finds no function for an
// `extern` declaration: the declaration, and the linker's own words.
func TestExternNotFound(t *testing.T) {
	version := `if [ "$1" = "--version" ]; then echo 'clang version 22.1.0'; exit 0; fi
` + compiles
	fakeClang(t, version+"echo \"/usr/bin/ld: /tmp/calling-1.o: in function \\`main.main':\" >&2\n"+
		"echo \"calling.cb:(.text+0x2e0): undefined reference to \\`get_pid'\" >&2\n"+
		"echo 'clang: error: linker command failed with exit code 1 (use -v to see invocation)' >&2\nexit 1\n")
	text, ok := buildCalling(t)
	want := "error[E0308]: the linker found no function `get_pid` in the C library\n" +
		"  at calling.cb:5:1\n" +
		"  |\n" +
		"5 | extern func get_pid() c.int\n" +
		"  | ^^^^^^^^^^^^^^^^^^^^^^^^^^^ declared here as a function of C\n" +
		"  |\n" +
		"note: the linker said: calling.cb:(.text+0x2e0): undefined reference to `get_pid'\n" +
		"note: the name of an `extern` function is the name the function has in C, letter for letter, unless `//cb:symbol` gives another one, and the program is linked with the C library of this machine only\n" +
		"help: check the name against the C header that declares the function\n" +
		"help: a function of another library needs that library, which a directive above the import of `c` names, as in `//cb:link sqlite3`\n" +
		"\ncb: found 1 error; run `cb explain E0308` to read more about it\n"
	if ok || !strings.HasSuffix(text, want[strings.Index(want, "  |\n"):]) || !strings.HasPrefix(text, "error[E0308]: the linker found no function `get_pid` in the C library\n") {
		t.Errorf("got ok=%v and\n%s\nwant\n%s", ok, text, want)
	}

	// The linker of macOS writes the symbol with a `_` before the name of C.
	fakeClang(t, version+"echo 'Undefined symbols for architecture arm64:' >&2\n"+
		"echo '  \"_get_pid\", referenced from:' >&2\necho '      _main.main in calling-1.o' >&2\nexit 1\n")
	text, ok = buildCalling(t)
	if ok || !strings.HasPrefix(text, "error[E0308]: the linker found no function `get_pid` in the C library\n") || !strings.Contains(text, "note: the linker said: \"_get_pid\", referenced from:\n") {
		t.Errorf("the linker of macOS: got ok=%v and\n%s", ok, text)
	}

	// A symbol that the program did not declare is no mistake of the program.
	fakeClang(t, version+"echo \"x.o: undefined reference to \\`cb.alloc'\" >&2\nexit 1\n")
	text, ok = buildCalling(t)
	if ok || !strings.HasPrefix(text, "error[E0303]: clang could not build the program\n") {
		t.Errorf("a symbol of cb's own: got ok=%v and\n%s", ok, text)
	}
}

// declared is a program that calls a function of C with other values than the C
// library of WebAssembly defines it with: a `long` has 32 bits there.
const declared = `package main

extern func labs(n int64) int64
extern func abs(n int32) int32

func main() {
	unsafe {
		println(labs(-5), abs(-6))
	}
}
`

// TestMismatchesReadsTheLinkerOfWebAssembly holds the reading of the warning wasm-ld
// gives for a function that is called with other values than it is defined with.
func TestMismatchesReadsTheLinkerOfWebAssembly(t *testing.T) {
	warning := "wasm-ld: warning: function signature mismatch: labs\n" +
		">>> defined as (i64) -> i64 in /tmp/cb-build-1/declared.o\n" +
		">>> defined as (i32) -> i32 in /usr/share/wasi-sysroot/lib/wasm32-wasip1/libc.a(labs.c.obj)\n"
	for _, tc := range []struct {
		name   string
		stderr string
		want   []mismatch
	}{
		{"one function", warning, []mismatch{{"labs", "(i64) -> i64", "(i32) -> i32", "libc.a(labs.c.obj)"}}},
		{"the library first", "wasm-ld: warning: function signature mismatch: usleep\n>>> defined as (i32) -> i32 in /sysroot/lib/libc.a(usleep.c.obj)\n>>> defined as (i64) -> void in p.o\n",
			[]mismatch{{"usleep", "(i64) -> void", "(i32) -> i32", "libc.a(usleep.c.obj)"}}},
		{"two functions, one of them twice", warning + "wasm-ld: warning: function signature mismatch: atoi\n>>> defined as (i32, i32) -> i32 in p.o\n>>> defined as (i32) -> i32 in libc.a(atoi.c.obj)\n" + warning,
			[]mismatch{{"labs", "(i64) -> i64", "(i32) -> i32", "libc.a(labs.c.obj)"}, {"atoi", "(i32, i32) -> i32", "(i32) -> i32", "libc.a(atoi.c.obj)"}}},
		{"a warning cut short", "wasm-ld: warning: function signature mismatch: labs\n>>> defined as (i64) -> i64 in p.o\n", []mismatch{}},
		{"another warning", "wasm-ld: warning: something else\n", []mismatch{}},
		{"nothing", "", []mismatch{}},
	} {
		got := mismatches(tc.stderr)
		same := len(got) == len(tc.want)
		for i := 0; same && i < len(got); i++ {
			same = got[i] == tc.want[i]
		}
		if !same {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestExternMismatch checks what cb says when the linker of WebAssembly links a call
// that cannot work: an error at the declaration with both signatures, and no module.
func TestExternMismatch(t *testing.T) {
	version := `if [ "$1" = "--version" ]; then echo 'clang version 22.1.0'; exit 0; fi
`
	// The stand in writes the module, as the linker does, and warns.
	fakeClang(t, version+`out=""
while [ $# -gt 0 ]; do
	if [ "$1" = "-o" ]; then out="$2"; fi
	shift
done
echo module > "$out"
echo 'wasm-ld: warning: function signature mismatch: labs' >&2
echo '>>> defined as (i64) -> i64 in /tmp/cb-build-1/declared.o' >&2
echo '>>> defined as (i32) -> i32 in /usr/share/wasi-sysroot/lib/wasm32-wasip1/libc.a(labs.c.obj)' >&2
exit 0
`)
	dir := t.TempDir()
	source, output := filepath.Join(dir, "declared.cb"), filepath.Join(dir, "declared.wasm")
	if err := os.WriteFile(source, []byte(declared), 0o644); err != nil {
		t.Fatal(err)
	}
	text, ok := Build(Options{Source: source, Output: output})
	want := "error[E0309]: the C function `labs` does not take and return what this declaration says\n" +
		"  at declared.cb:3:1\n" +
		"  |\n" +
		"3 | extern func labs(n int64) int64\n" +
		"  | ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ declared here: the program calls it as `(i64) -> i64`\n" +
		"  |\n" +
		"note: the linker said: function signature mismatch: labs; the C library of this machine (`libc.a(labs.c.obj)`) defines it as `(i32) -> i32`\n" +
		"note: in WebAssembly a function is called with exactly the values it is defined with. The linker puts a trap where such a call would be, so the program would stop at its first call of `labs`; cb builds no program that is known to\n" +
		"help: declare `labs` as its C header does, with the types of package `c`: `c.long` and `c.size_t` have the width the target gives them, which is 32 bits for WebAssembly, where `int64`, `uint64` and `uintptr` have 64 bits on every target\n" +
		"help: the other systems cb builds for cannot make this check: there the same declaration links, and the call is wrong without a word\n" +
		"\ncb: found 1 error; run `cb explain E0309` to read more about it\n"
	if ok || !strings.HasSuffix(text, want[strings.Index(want, "  |\n"):]) || !strings.HasPrefix(text, "error[E0309]: ") {
		t.Errorf("got ok=%v and\n%s\nwant\n%s", ok, text, want)
	}
	if _, err := os.Stat(output); err == nil {
		t.Errorf("the module that would trap was left behind")
	}
}
