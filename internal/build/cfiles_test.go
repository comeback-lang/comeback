package build

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// TestSystemFolders reads the folders of headers as clang lists them on Linux and on macOS.
func TestSystemFolders(t *testing.T) {
	said := `clang version 22.1.8
Target: arm64-apple-darwin27.2.1
 "/Users/ada/llvm22/bin/clang-22" -cc1 -E -o /tmp/a.i
clang -cc1 version 22.1.8 based upon LLVM 22.1.8
ignoring nonexistent directory "/usr/local/include"
#include "..." search starts here:
#include <...> search starts here:
 /opt/two words/include
 /Users/ada/llvm22/lib/clang/22/include
 /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk/usr/include
 /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk/System/Library/Frameworks (framework directory)
End of search list.
 /not/in/the/list
#include <...> search starts here:
 /nor/in/a/list/that/the/file/writes
End of search list.
`
	want := []string{
		"/opt/two words/include",
		"/Users/ada/llvm22/lib/clang/22/include",
		"/Users/ada/llvm22/lib/clang/22",
		"/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk/usr/include",
		"/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk/System/Library/Frameworks",
	}
	if got := systemFolders(said); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestInFolder(t *testing.T) {
	for _, c := range []struct {
		path, folder string
		want         bool
	}{
		{"/usr/include/string.h", "/usr/include", true},
		{"/usr/include/sys/types.h", "/usr/include/", true},
		{"/etc/passwd", "/usr/include", false},
		{"/etc/passwd", "/", true},
		{"/usr/include-other/x.h", "/usr/include", false},
		{"/usr/include", "/usr/include", false},
		{"string.h", "/usr/include", false},
	} {
		if got := inFolder(c.path, c.folder); got != c.want {
			t.Errorf("inFolder(%q, %q) = %v", c.path, c.folder, got)
		}
	}
}

// TestClimbed goes up from folders and from links to folders, as the system does when it opens a file.
func TestClimbed(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "a", "b", "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("a", "b", "c"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/a/b/x.h":          "/a/b/x.h",
		"/a/./b//x.h":       "/a/b/x.h",
		"/a/b/../x.h":       "/a/x.h",
		"/link/x.h":         "/link/x.h",
		"/link/../x.h":      "/a/b/x.h",
		"/link/../../x.h":   "/a/x.h",
		"/a/../link/../x.h": "/a/b/x.h",
	} {
		if got, err := climbed(dir + path); err != nil || got != dir+want {
			t.Errorf("climbed(%q) = %q, %v, want %q", path, strings.TrimPrefix(got, dir), err, want)
		}
	}
	if got, err := climbed("/../../usr"); err != nil || got != "/usr" {
		t.Errorf("above the root: got %q, %v", got, err)
	}
	if got, err := climbed(dir + "/absent/../x.h"); err == nil {
		t.Errorf("above a folder that is not there: got %q", got)
	}
}

// TestFilesRead reads a rule for make as clang writes it.
func TestFilesRead(t *testing.T) {
	rule := "x: /p/a.c /usr/include/string.h \\\n  /p/two\\ words/b.h /p/price$$/c.h \\\n  /p/\\#d.h /p/x\ty.h /p/back\\\\\\ slash.h\n"
	want := []string{"/p/a.c", "/usr/include/string.h", "/p/two words/b.h", "/p/price$/c.h", "/p/#d.h", "/p/x\ty.h", "/p/back\\ slash.h"}
	if got := filesRead(rule); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMistakes(t *testing.T) {
	said := `In file included from /p/a.c:3:
In file included from /p/a.h:1:
/p/b.h:4:19: error: use of undeclared identifier 'b'
/p/b.h:1:5: note: 'f' declared here
/p/b.h:9: error: a mistake with no column
/p/a.c:7:1: fatal error: 'x: y.h' file not found
2 errors generated.
clang: error: no such file or directory
`
	want := []cMistake{
		{path: "/p/b.h", line: 4, column: 19, from: []string{"/p/a.c:3", "/p/a.h:1"}, text: "use of undeclared identifier 'b'"},
		{path: "/p/b.h", line: 1, column: 5, from: []string{"/p/a.c:3", "/p/a.h:1"}, note: true, text: "'f' declared here"},
		{path: "/p/b.h", line: 9, column: 1, from: []string{"/p/a.c:3", "/p/a.h:1"}, text: "a mistake with no column"},
		{path: "/p/a.c", line: 7, column: 1, text: "'x: y.h' file not found"},
	}
	got := mistakes(said)
	if len(got) != len(want) {
		t.Fatalf("got %d mistakes, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("got %+v, want %+v", got[i], want[i])
		}
	}
}

// TestGaveUp reports a clang that fails without a word about the text of a C file.
func TestGaveUp(t *testing.T) {
	said := "clang version 22.1.8\n#include <...> search starts here:\n /usr/include\nEnd of search list.\nPLEASE submit a bug report\nStack dump:\n\n0.\tProgram arguments: clang\n1.\tParser at end of file\n2.\tand more\n"
	d := gaveUp(mir.CFile{Shown: "x/a.c"}, "clang a.c", said)
	want := []string{"the command was: clang a.c", "clang said: PLEASE submit a bug report", "clang said: Stack dump:", "clang said: 0.\tProgram arguments: clang", "clang said 2 more lines, left out here"}
	if !reflect.DeepEqual(d.Notes, want) || d.Message != "clang gave up on the C file `x/a.c`, and names no line of it" {
		t.Errorf("got %q with the notes %q", d.Message, d.Notes)
	}
}

func TestTicked(t *testing.T) {
	for text, want := range map[string]string{
		"use of undeclared identifier 'm'":               "use of undeclared identifier `m`",
		"expected ';' after return statement":            "expected `;` after return statement",
		"can't convert 'char *' to 'int'":                "can't convert `char *` to `int`",
		"no quotes":                                      "no quotes",
		"assigning to 'char *' from type 'const char *'": "assigning to `char *` from type `const char *`",
	} {
		if got := ticked(text); got != want {
			t.Errorf("ticked(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestWord(t *testing.T) {
	file := source.Join([]source.File{source.New("a.cb", "package main\n"), source.New("a.c", "int a;\n#include <x/y.h>\n#include \"z.h\"\n\tint b2 = ;\n")})
	part := file.Parts()[1]
	for _, c := range []struct {
		line, column int
		want         string
	}{{1, 5, "a"}, {1, 1, "int"}, {1, 6, ";"}, {1, 7, ""}, {2, 10, "<x/y.h>"}, {3, 10, "\"z.h\""}, {4, 6, "b2"}, {4, 11, ";"}} {
		if got := file.Slice(word(part, c.line, c.column)); got != c.want {
			t.Errorf("line %d, column %d: got %q, want %q", c.line, c.column, got, c.want)
		}
	}
}

func TestOptionForLinker(t *testing.T) {
	for text, want := range map[string]bool{
		"int a;\n#pragma comment(lib, \"x\")\n":             true,
		"int a;\n#pragma pack(1)\n#pragma  comment ( lib )": true,
		"#pragma detect_mismatch(\"a\", \"b\")":             true,
		"#pragma pack(1)\nint comment;\n#pragma pack()":     false,
		"#pragma GCC system_header\n":                       false,
		"#pragma":                                           false,
		"int a;\n":                                          false,
		"const char *u = \"#pragma comment(lib, x)\";\n":    false,
		"  #pragma comment(lib, \"x\")\n":                   true,
	} {
		if got := optionForLinker(text); got != want {
			t.Errorf("optionForLinker(%q) = %v", text, got)
		}
	}
}

// TestReadIR reads the lines of LLVM IR that matter, as clang writes them for the three systems.
func TestReadIR(t *testing.T) {
	ir := `; ModuleID = 'a.i'
source_filename = "/p/a.c"
%struct.pair = type { double, double }

@counter = dso_local global i32 3, align 4
@.str = private unnamed_addr constant [13 x i8] c" asm redacted", align 1
@own = internal global i32 0, align 4
@away = external global i32, align 4
@other = extern_weak global ptr, align 8
@tentative = common global i32 0, align 4
@second = weak alias i32 (i32), ptr @shown
@third = dso_local alias i32 (i32), ptr @second
@fourth = alias i8 (i8, i8, i16), ptr @t1
@chosen = dso_local ifunc i32 (i32), ptr @resolver
@part = alias i8, getelementptr (i8, ptr @counter, i64 1)
@"\01_renamed" = global i32 0
@llvm.used = appending global [1 x ptr] [ptr @own], section "llvm.metadata"

define dso_local signext i8 @t1(i8 noundef signext %0, i8 noundef zeroext %1, i16 noundef %2) #0 !dbg !10 {
  %1 = call i32 (ptr, ...) @printf(ptr noundef @.str)
  ret i8 0
}
define hidden zeroext i1 @t2(i1 noundef zeroext %0, float noundef %1, double noundef %2) #0 {
define internal i32 @shown(i32 noundef %0) #0 {
define available_externally i32 @inlined(i32 noundef %0) #0 {
define weak void @t4() #0 {
define dso_local { double, double } @t7(double %0, double %1) #0 {
define dso_local void @t8(ptr dead_on_unwind noalias writable sret(%struct.big) align 8 %0, ptr noundef byval(%struct.big) align 8 %1, i32 noundef %2) #0 {
define i32 @t9(i32 noundef %0, ...) #0 {
define <2 x float> @"a name, (odd)"(<2 x float> %0, [2 x i64] %1) section "x(y)" {
define i64 @"\01_write"(i32 noundef %0, ptr noundef %1, i64 noundef %2) #0 {
define dso_local win64cc i32 @t10(i32 noundef %0) #0 {
define dso_local cc 10 i32 @t11(ptr swiftself %0, i32 inreg noundef %1) #0 {
define aarch64_vector_pcs <4 x i32> @t12(<4 x i32> noundef %0) #0 {
declare i32 @printf(ptr noundef, ...) #1
declare void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1 immarg) #2
!llvm.ident = !{!9}
`
	read := readIR(ir)
	symbols := []cSymbol{
		{name: "counter"}, {name: "tentative"},
		{"second", "(i32) -> i32", ""}, {"third", "(i32) -> i32", ""},
		{"fourth", "(i8 signext, i8 zeroext, i16) -> i8 signext", ""},
		{"chosen", unknownForm, ""}, {name: "part"}, {name: "renamed"},
		{"t1", "(i8 signext, i8 zeroext, i16) -> i8 signext", ""},
		{"t2", "(i8 zeroext, float, double) -> i8 zeroext", ""},
		{"t4", "()", ""},
		{"t7", "(double, double) -> { double, double }", ""},
		{"t8", "(ptr sret(%struct.big), ptr byval(%struct.big), i32)", ""},
		{"t9", "(i32, ...) -> i32", ""},
		{"a name, (odd)", "(<2 x float>, [2 x i64]) -> <2 x float>", ""},
		{"write", "(i32, ptr, i64) -> i64", ""},
		{"t10", "(i32) -> i32", "win64cc"},
		{"t11", "(ptr, i32) -> i32", "cc 10, swiftself, inreg"},
		{"t12", "(<4 x i32>) -> <4 x i32>", "aarch64_vector_pcs"},
	}
	if !reflect.DeepEqual(read.symbols, symbols) {
		t.Errorf("symbols:\n got %q\nwant %q", read.symbols, symbols)
	}
	if uses := []cSymbol{{name: "away"}, {name: "other"}, {"printf", "(ptr, ...) -> i32", ""}}; !reflect.DeepEqual(read.uses, uses) {
		t.Errorf("uses:\n got %q\nwant %q", read.uses, uses)
	}
	if read.assembly || read.options {
		t.Errorf("got assembly=%v and options=%v where the IR has none", read.assembly, read.options)
	}
	taken := []string{"abs", "errno"}
	if got, names := unlisted(listed(symbols, taken)); !reflect.DeepEqual(got, symbols) || !reflect.DeepEqual(names, taken) {
		t.Errorf("written and read again: got %q and %q", got, names)
	}
	for _, line := range []string{
		`module asm ".incbin \22/etc/passwd\22"`,
		`  call void asm sideeffect "nop", "~{dirflag}"() #3, !srcloc !6`,
		`  %2 = call i32 asm "movl $1, $0", "=r,r"(i32 %1) #3`,
		`  callbr void asm sideeffect "", ""()`,
	} {
		if !readIR(line + "\n").assembly {
			t.Errorf("no assembly is seen in %q", line)
		}
	}
	for _, line := range []string{`!llvm.dependent-libraries = !{!0}`, `!llvm.linker.options = !{!7, !8}`} {
		if !readIR(line).options {
			t.Errorf("no option for the linker is seen in %q", line)
		}
	}
	if got := renamed(ir, "a.c"); strings.Contains(got, "/p/") || !strings.Contains(got, "\nsource_filename = \"a.c\"\n%struct.pair") {
		t.Errorf("the name of the source is still in\n%s", got)
	}
}

// TestTakenFrom finds the names that a C file takes from a header of the system, and leaves out those
// that a header of the program or the file itself declares.
func TestTakenFrom(t *testing.T) {
	text := `# 1 "/p/a.c"
# 1 "<built-in>" 1
# 1 "/p/a.c" 2
# 1 "/usr/include/stdlib.h" 1 3 4
extern int abs (int __x) __attribute__ ((__nothrow__ ));
extern char *stdout_name; extern int own_name;
extern int field (int environ, int other);
# 2 "/p/a.c" 2
# 1 "/p/a.h" 1
int own(int n);
int abs(int n);
# 3 "/p/a.c" 2
int f(int n) { return abs(n) + own(n) + other(n); }
`
	uses := []cSymbol{{"abs", "(i32) -> i32", ""}, {"own", "(i32) -> i32", ""}, {"other", "(i32) -> i32", ""}, {name: "stdout_name"}}
	if got, want := takenFrom(text, uses), []string{"abs", "stdout_name"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestRenumbered finds the lines of a file that a tool wrote by what its directives call them.
func TestRenumbered(t *testing.T) {
	part := source.New("a.c", "int a;\n#line 12 \"parse.y\"\nint b;\nint c;\n# 5\nint d;\n  #  line 40 \"a.c\"\nint e;\n")
	for _, c := range []struct {
		path         string
		number, want int
	}{{"parse.y", 12, 3}, {"parse.y", 13, 4}, {"parse.y", 5, 6}, {"a.c", 40, 8}, {"parse.y", 40, 0}, {"other.y", 12, 0}} {
		if got, found := renumbered(part, c.path, c.number); got != c.want || found != (c.want > 0) {
			t.Errorf("%s:%d: got line %d, %v, want %d", c.path, c.number, got, found, c.want)
		}
	}
}

func TestSpoken(t *testing.T) {
	for form, want := range map[string]string{
		"()": "()",
		"(i8 signext, i8 zeroext, i16) -> i8 signext":          "(i8, u8, i16) -> i8",
		"(ptr, double, float, ...) -> ptr":                     "(pointer, f64, f32, ...) -> pointer",
		"(ptr sret(%struct.big), ptr byval(%struct.big), i32)": "(struct, i32) -> struct",
		"([2 x double]) -> %struct.pair":                       "(struct) -> struct",
		"(<2 x float>, { i64, i64 }) -> { double, double }":    "(struct, struct) -> struct",
	} {
		if got := spoken(form); got != want {
			t.Errorf("spoken(%q) = %q, want %q", form, got, want)
		}
	}
}

// TestDefines finds definitions in the text of a C file as they are written, among all that looks
// like one.
func TestDefines(t *testing.T) {
	text := `#include "a.h" /* int f(void) { } */
// int f(void) { }
#define f(x) \
	int f(void) { }
extern int variable;
int f(int f);
static const char *text = "int f(void) { }", quote = '"';
struct s { int f; int variable; } made = { 1, 2 };
typedef int (*pointer)(int f);

static int hidden(int n) { int f = n; return f; }

int f(int n)
{
	return n;
}

int variable;
int first, second = 3;
long array[] = { 1, 2 };
EXPORT(int) macro(int n) { return n; }
int old(a, b) int a; { return a + b; }
void declared(void);
`
	line := func(at int) int { return strings.Count(text[:at], "\n") + 1 }
	for _, c := range []struct {
		name   string
		line   int
		static bool
	}{
		{"f", 13, false}, {"hidden", 11, true}, {"variable", 18, false}, {"first", 19, false}, {"second", 19, false},
		{"array", 20, false}, {"macro", 21, false}, {"made", 8, false}, {"text", 7, true},
	} {
		at, static, found := defines(text, c.name)
		if !found || line(at) != c.line || static != c.static || !strings.HasPrefix(text[at:], c.name) {
			t.Errorf("%s: found=%v static=%v in line %d, want line %d and static=%v", c.name, found, static, line(at), c.line, c.static)
		}
	}
	for _, name := range []string{"declared", "nothing", "n"} {
		if at, _, found := defines(text, name); found {
			t.Errorf("%s is found in line %d, and is defined nowhere", name, line(at))
		}
	}
	for _, broken := range []string{"/* f", "\"f", "'\\", "#define f \\", "f", "f(", "}}} int f(void) {", ""} {
		defines(broken, "f")
	}
}
