package build

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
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
@"gr\C3\B6\C3\9Fe" = weak_odr global i32 0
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
define ptr @"calloc@@X"(i64 noundef %0, i64 noundef %1) #0 {
define ptr @"\01@"(i64 noundef %0) #0 {
define dso_local win64cc i32 @t10(i32 noundef %0) #0 {
define dso_local cc 10 i32 @t11(ptr swiftself %0, i32 inreg noundef %1) #0 {
define aarch64_vector_pcs <4 x i32> @t12(<4 x i32> noundef %0) #0 {
declare i32 @printf(ptr noundef, ...) #1
declare void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1 immarg) #2
!llvm.ident = !{!9}
`
	read := readIR(ir, "darwin")
	symbols := []cSymbol{
		{name: "counter"}, {name: "tentative", weak: true},
		{"second", "(i32) -> i32", "", true}, {"third", "(i32) -> i32", "", false},
		{"fourth", "(i8 signext, i8 zeroext, i16) -> i8 signext", "", false},
		{"chosen", unknownForm, "", false}, {name: "part"}, {name: "renamed"}, {name: "größe", weak: true},
		{"t1", "(i8 signext, i8 zeroext, i16) -> i8 signext", "", false},
		{"t2", "(i8 zeroext, float, double) -> i8 zeroext", "", false},
		{"t4", "()", "", true},
		{"t7", "(double, double) -> { double, double }", "", false},
		{"t8", "(ptr sret(%struct.big), ptr byval(%struct.big), i32)", "", false},
		{"t9", "(i32, ...) -> i32", "", false},
		{"a name, (odd)", "(<2 x float>, [2 x i64]) -> <2 x float>", "", false},
		{"write", "(i32, ptr, i64) -> i64", "", false},
		{"calloc", "(i64, i64) -> ptr", "", false},
		{"@", "(i64) -> ptr", "", false},
		{"t10", "(i32) -> i32", "win64cc", false},
		{"t11", "(ptr, i32) -> i32", "cc 10, swiftself, inreg", false},
		{"t12", "(<4 x i32>) -> <4 x i32>", "aarch64_vector_pcs", false},
	}
	if !reflect.DeepEqual(read.symbols, symbols) {
		t.Errorf("symbols:\n got %+v\nwant %+v", read.symbols, symbols)
	}
	if uses := []cSymbol{{name: "away"}, {name: "other"}, {"inlined", "(i32) -> i32", "", false}, {"printf", "(ptr, ...) -> i32", "", false}}; !reflect.DeepEqual(read.uses, uses) {
		t.Errorf("uses:\n got %+v\nwant %+v", read.uses, uses)
	}
	if read.assembly || read.options {
		t.Errorf("got assembly=%v and options=%v where the IR has none", read.assembly, read.options)
	}
	taken, written := []string{"abs", "errno"}, []string{"rint"}
	if got, names, more := unlisted(listed(symbols, taken, written)); !reflect.DeepEqual(got, symbols) || !reflect.DeepEqual(names, taken) || !reflect.DeepEqual(more, written) {
		t.Errorf("written and read again: got %+v, %q and %q", got, names, more)
	}
	for _, line := range []string{
		`module asm ".incbin \22/etc/passwd\22"`,
		`module asm(target_features: "+cmov,+cx8", target_cpu: "x86-64")`,
		`  call void asm sideeffect "nop", "~{dirflag}"() #3, !srcloc !6`,
		`  %2 = call i32 asm "movl $1, $0", "=r,r"(i32 %1) #3`,
		`  callbr void asm sideeffect "", ""()`,
	} {
		if !readIR(line+"\n", "linux").assembly {
			t.Errorf("no assembly is seen in %q", line)
		}
	}
	for _, line := range []string{`!llvm.dependent-libraries = !{!0}`, `!llvm.linker.options = !{!7, !8}`} {
		if !readIR(line, "linux").options {
			t.Errorf("no option for the linker is seen in %q", line)
		}
	}
	if got := renamed(ir, "a.c"); strings.Contains(got, "/p/") || !strings.Contains(got, "\nsource_filename = \"a.c\"\n%struct.pair") {
		t.Errorf("the name of the source is still in\n%s", got)
	}
	if got := renamed(ir, "gr\xf6\"\\.c"); !strings.Contains(got, `source_filename = "gr\F6\22\5C.c"`+"\n") {
		t.Errorf("a name with signs that the IR writes in another way:\n%s", got)
	}
}

// TestNameInC reads names that are written for the linker itself. Only on macOS a `_` stands before each
// name of C, so on Linux one that a file gives itself with it is another name.
func TestNameInC(t *testing.T) {
	for _, c := range []struct{ quoted, system, want string }{
		{`\01_write`, "darwin", "write"},
		{`\01_write`, "linux", "_write"},
		{`\01__libc_start_main`, "linux", "__libc_start_main"},
		{`\01__libc_start_main`, "wasi", "__libc_start_main"},
		{`\01write`, "linux", "write"},
		{`write@@X`, "linux", "write"},
		{`memcpy@GLIBC_2.2.5`, "linux", "memcpy"},
		{`gr\C3\B6\C3\9Fe`, "linux", "größe"},
		{`a\22b\5Cc`, "linux", `a"b\c`},
		{`write\00x`, "linux", "write"},
	} {
		if got := nameInC(c.quoted, c.system); got != c.want {
			t.Errorf("%s on %s: got %q, want %q", c.quoted, c.system, got, c.want)
		}
	}
	for _, c := range []struct{ text, system, want string }{
		{"@__main_void(", "wasi", "main"},
		{"@__main_argc_argv", "wasi", "main"},
		{"@__main_void(", "linux", "__main_void"},
		{"@__main_voided(", "wasi", "__main_voided"},
	} {
		if got, _ := irName(c.text, c.system); got != c.want {
			t.Errorf("%s on %s: got %q, want %q", c.text, c.system, got, c.want)
		}
	}
}

// TestOfCompiler holds the names that belong to the library of a compiler apart from those that a library
// of C may have: the ones of GMP start with two underscores as well.
func TestOfCompiler(t *testing.T) {
	for _, name := range []string{"__udivti3", "__muloti4", "__aarch64_ldadd8_relax", "__atomic_load_16", "__extendhfsf2", "__truncdfbf2", "__fixdfti", "__floatuntidf", "__popcountdi2", "__muldc3", "__powidf2", "__cpu_model", "__clear_cache", "__unordtf2", "__fixunssfdi", "__ashlti3", "__udivmoddi4", "__addvsi3", "__negdi2", "__bswapsi2", "__absvdi2", "__getf2"} {
		if !ofCompiler(name) {
			t.Errorf("%s belongs to the compiler", name)
		}
	}
	for _, name := range []string{"__gmpz_set_si", "__gmp_printf", "__gmpn_add_n", "udivti3", "__db_env", "__own", "__exit", "__notify", "__gettc", "__nextdi", "__getsc", "__subdi", "__fixdi", "__powersf2"} {
		if ofCompiler(name) {
			t.Errorf("%s does not belong to the compiler", name)
		}
	}
}

// TestRawNames writes the names of files as they are, and leaves alone what is no name of a file.
func TestRawNames(t *testing.T) {
	text := "# 1 \"/p/jos\\303\\251/a.c\" 2\nchar s[] = \"\\303\\251\";\n# 7 \"/p/a\\\\303\\\"\\001\\351.h\" 1 3\n #pragma x \"\\303\"\n# 2 \"/p/a.c\"\nint i;\n"
	want := "# 1 \"/p/jos\xc3\xa9/a.c\" 2\nchar s[] = \"\\303\\251\";\n# 7 \"/p/a\\\\303\\\"\\001\xe9.h\" 1 3\n #pragma x \"\\303\"\n# 2 \"/p/a.c\"\nint i;\n"
	from := []string{"/p/jos\xc3\xa9/a.c", "/p/a\\303\"\x01\xe9.h"}
	if got := rawNames(text, from); got != want {
		t.Errorf("got\n%q, want\n%q", got, want)
	}
	// A string that goes over many lines may have one that looks like these.
	for _, text := range []string{"", "# 1 \"\\303", "# 1 \"\\", "int i;", "# 1 \\303\\251 \"\\351\" end\n", "# 1 \"\\351\"\n", "# x \"/p/jos\\303\\251/a.c\"\n", "# 1 \"/p/jos\\303\\251/a.c\" z\n"} {
		if got := rawNames(text, from); got != text {
			t.Errorf("%q: got %q", text, got)
		}
	}
}

// TestNamedLater finds the directive that a macro has written.
func TestNamedLater(t *testing.T) {
	for text, want := range map[string]string{
		"# 1 \"/p/a.c\"\n#pragma once\nint i;\n":        "",
		"int i;\n #include \"nowhere.h\"\n":             "nowhere.h",
		"int i;\n# embed </nowhere/a.bin>\n":            "/nowhere/a.bin",
		"#include nothing\n#include_next <next.h>\n":    "next.h",
		"char s[] = \"#include\";\n#include \"open.h\n": "",
	} {
		if got := namedLater(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// TestAsked parts the names that an object asks for: those of assembly are its words, and no words of other
// texts, and those that clang makes of an instruction are clang's, also where assembly has the word.
func TestAsked(t *testing.T) {
	ir := `source_filename = "/p/wcslen.c"
module asm ".globl tramp"
module asm(target_features: "+cmov", target_cpu: "x86-64")
    ".globl later"
    "tramp:\09jmp a_impl@PLT\0A # rint fmaf fmin prefetch sqrtf128 fmod"
module asm "# the sincos of x"

@s = private constant [7 x i8] c"strlen\00"
  call void asm sideeffect "call ${1:P}\0A\09call getppid$$x\0Alea .part.7(%rip), $0; call _under", "~{memory}"() #3
  call void @g(ptr @"a asm \22puts\22")
declare double @llvm.rint.f64(double) #1
declare float @llvm.experimental.constrained.fma.f32(float, float, float, metadata, metadata)
declare double @llvm.minnum.f64(double, double) #1
declare void @llvm.prefetch.p0(ptr, i32, i32, i32) #1
declare fp128 @llvm.sqrt.f128(fp128) #1
declare void @llvm.lifetime.start.p0(ptr) #1
declare double @llvm.sin.f64(double) #1
declare void @known(ptr)
  %4 = frem double %1, %2
`
	asks := []string{"known", "a_impl", "impl", "rint", "fmaf", "fmin", "strlen", "wcslen", "getppid", "part", ".part.7", "under", "_under", "puts", "a_impl", "prefetch", "sqrtf128", "fmod", "sincos", "start"}
	may := []string{"globl", "known", "perhaps", "getppid"}
	for system, want := range map[string][]string{
		"linux":  {"globl", "a_impl", "getppid", "part", ".part.7", "_under", "prefetch"},
		"darwin": {"globl", "a_impl", "getppid", "part", ".part.7", "under", "_under", "prefetch"},
	} {
		byAssembly, byClang := readIR(ir, system).asked(names{asks: asks, may: may})
		got := []string{}
		for _, s := range byAssembly {
			got = append(got, s.name)
		}
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) || len(got)+len(byClang) != len(asks)-2+1 {
			t.Errorf("%s: got %q of assembly, want %q; and %q of clang", system, got, want, byClang)
		}
	}
}

// TestJoinedSymbols adds what assembly defines to what the IR defines, and leaves out what a sanitizer
// adds to every file.
func TestJoinedSymbols(t *testing.T) {
	object := names{defines: []defined{{name: "f"}, {name: "write"}, {name: "___asan_globals_registered", weak: true}, {name: "__odr_asan_gen_f"}, {name: "write"}}}
	read := cRead{symbols: []cSymbol{{name: "f", form: "()"}}}
	if got := joinedSymbols(read, object); len(got) != 1 {
		t.Errorf("a file without assembly: got %+v", got)
	}
	read.assembly = true
	if got, want := joinedSymbols(read, object), []cSymbol{{name: "f", form: "()"}, {name: "write", form: unknownForm}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// TestUntilMissing leaves out what clang says behind the first file that it does not find.
func TestUntilMissing(t *testing.T) {
	for said, want := range map[string]string{
		"":                     "",
		"a.c:1:2: error: no\n": "a.c:1:2: error: no\n",
		"a.c:1:2: error: no\na.c:2:3: error: 'x.h' file not found, did you mean 'y.h'?\nb:1:1: error: secret\n": "a.c:1:2: error: no\na.c:2:3: error: 'x.h' file not found, did you mean 'y.h'?",
		"a.c:2:3: fatal error: 'x.h' file not found\n":                                                          "a.c:2:3: fatal error: 'x.h' file not found",
		"a.c:2:3: fatal error: 'x.h' file not found":                                                            "a.c:2:3: fatal error: 'x.h' file not found",
	} {
		if got := untilMissing(said); got != want {
			t.Errorf("%q: got %q, want %q", said, got, want)
		}
	}
}

// TestFoldersOf: what `--c-include` names in the program is the program's, however clang writes it, and clang's
// own folder is the one above its headers.
func TestFoldersOf(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"in", "clang/v/include"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	program := mir.Program{Root: root}
	opts := Options{Includes: []string{root + "/in/", root + "/in/../clang/v/include", "/opt/headers/"}}
	want := []string{root + "/in", root + "/clang/v/include", "/opt/headers"}
	if got := headerFolders(opts, root); !reflect.DeepEqual(got, want) {
		t.Errorf("the folders are %q, want %q", got, want)
	}
	said := "#include <...> search starts here:\n " + strings.Join(want, "\n ") + "\n /usr/lib/clang/23/include\n /usr/include\nEnd of search list.\n"
	want = []string{"/opt/headers", "/usr/lib/clang/23/include", "/usr/lib/clang/23", "/usr/include", "/opt/headers"}
	if got := foldersOf(opts, program, said); !reflect.DeepEqual(got, want) {
		t.Errorf("outside of the program are %q, want %q", got, want)
	}
}

// TestNamed keeps what clang says of a missing file only where the list of what it read, which another run
// wrote, has the name as well: a C file can tell the two runs apart.
func TestNamed(t *testing.T) {
	list := []string{"/app/a.c", "x.h", "/opt/y.h", "in/z.h", "a/b.h", "closed.h", "caf\u00e9\xe9.h", "it' file not found, or so.h"}
	for text, want := range map[string]bool{
		"'x.h' file not found":                                   true,
		"'./x.h' file not found, did you mean 'xy.h'?":           true,
		"'/opt/y.h' file not found":                              true,
		"'z.h' file not found":                                   false,
		`'a\b.h' file not found`:                                 true,
		"'secret' file not found":                                false,
		"'caf\u00e9<0xE9>.h' file not found":                     true,
		"'it' file not found, or so.h' file not found":           true,
		"cannot open file '/app/closed.h': Permission denied":    true,
		"cannot open file '/app/notclosed.h': Permission denied": false,
		"cannot open file '/opt/y.h': Permission denied":         true,
	} {
		if got := named([]cMistake{{text: text}}, list); (len(got) == 1) != want {
			t.Errorf("%s: got %v, want %v", text, len(got) == 1, want)
		}
	}
}

// TestReadsFile takes the lines apart that have clang read a file.
func TestReadsFile(t *testing.T) {
	for line, want := range map[string][2]string{
		`_Pragma("GCC dependency \"include.h\"")`:        {"", ""},
		"#include \"a.h\" // b":                          {"include", "\"a.h\" // b"},
		" #\tinclude_next <a.h>":                         {"include", "<a.h>"},
		"# embed NAME limit(3)":                          {"embed", "NAME limit(3)"},
		"#import<a.h>":                                   {"include", "<a.h>"},
		"#include":                                       {"include", ""},
		"#included \"a.h\"":                              {"", ""},
		"#error 'x' file not found":                      {"", ""},
		"#pragma GCC error \"'include' file not found\"": {"", ""},
		"int i;":                     {"", ""},
		"#include /* a */ \"a.h\"":   {"include", "\"a.h\""},
		"/* a */ #/**/include <a.h>": {"include", "<a.h>"},
		" * a */ # embed A /* b":     {"embed", "A"},
		"\ufeff#include A":           {"include", "A"},
		"\f%:include <a.h>":          {"include", "<a.h>"},
		// The line is not known, or cb does not understand it.
		"":                   {"include", ""},
		"??=include \"a.h\"": {"include", ""},
	} {
		if kind, behind := readsFile(line); kind != want[0] || behind != want[1] {
			t.Errorf("%q: got %q and %q", line, kind, behind)
		}
	}
}

// TestTakenFrom finds the names that a C file takes from a header of the system, and leaves out those
// that a header of the program or the file itself declares, also where a pragma has clang take the header
// for one of the system.
func TestTakenFrom(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.c", "a.h", "q\".h"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte{}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := `# 1 "/p/a.c"
# 1 "<built-in>" 1
extern int own(int n);
# 1 "/p/a.c" 2
# 1 "/usr/include/stdlib.h" 1 3 4
extern int sscanf (const char *s, ...) __asm__ ("" "__isoc99_sscanf") ;
extern int abs (int __x) __attribute__ ((__nothrow__ ));
extern char *stdout_name; extern int own_name;
extern int (tolower) (int c);
extern int
 (toupper)
 (int c); extern int split
# 9 "/usr/include/stdlib.h" 3 4
 (int c);
extern int ((twofold)) (int c); extern int jumped (void); extern int jumped_to;
extern int field (int environ, int other);
struct state { int state; char state2[4]; } ; enum { state3 = '(' , state4 = '\"' };
static __inline int body (void) { return own(3) + state; }
extern int (*state5) (int), *state6;
extern void (*signal (int __sig, void (*__handler) (int))) (int);
# 2 "/p/a.c" 2
# 1 "/p/a.h" 1
# 12 "/home/dev/parser.y"
int own(int n);
int abs(int n);
# 2 "/p/a.h" 3
int own(int n);
# 1 "/p/q\".h" 1 3
int own(int n);
# 3 "/p/a.c" 2
int f(int n) { return abs(n) + own(n) + other(n); }
`
	text = strings.ReplaceAll(text, "\"/p/", "\""+root+"/")
	uses := []cSymbol{}
	for _, name := range []string{"abs", "own", "other", "__isoc99_sscanf", "tolower", "toupper", "split", "twofold"} {
		uses = append(uses, cSymbol{name: name, form: "(i32) -> i32"})
	}
	uses = append(uses, cSymbol{name: "signal", form: "(i32, ptr) -> ptr"})
	for _, name := range []string{"stdout_name", "state", "state2", "state3", "state5", "state6"} {
		uses = append(uses, cSymbol{name: name})
	}
	for _, name := range []string{"jumped", "jumped_to"} {
		uses = append(uses, cSymbol{name: name, form: unknownForm})
	}
	from := []string{root + "/a.c", "/usr/include/stdlib.h", root + "/a.h", root + "/q\".h"}
	if got, want := takenFrom(mir.Program{Root: root}, text, from, uses), []string{"__isoc99_sscanf", "abs", "stdout_name", "tolower", "toupper", "split", "twofold", "jumped", "jumped_to", "state5", "state6", "signal"}; !reflect.DeepEqual(got, want) {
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
