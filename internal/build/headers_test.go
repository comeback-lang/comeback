package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// withHeader writes a program that imports the header `own.h` under the name `own`, and returns its folder.
func withHeader(t *testing.T, own string, body string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"cb.mod":  "module app\ncb 0.1\n",
		"main.cb": "package main\n\nimport own \"own.h\"\n\nfunc main() {\n" + body + "}\n",
		"own.h":   own,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// changedReader is a reader that a test writes as a function.
type changedReader func(root string, headers []load.Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic)

func (r changedReader) Read(root string, headers []load.Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
	return r(root, headers, file)
}

// TestWrongLayouts plants mistakes in what clang says of the structs of a header. Each is found before the
// program is built: C and the program would write to different places otherwise.
func TestWrongLayouts(t *testing.T) {
	if _, diags := toolchain.FindClang(); len(diags) > 0 {
		t.Skip("no clang")
	}
	t.Setenv(CacheVariable, "off")
	dir := withHeader(t, "struct pair { char first; long second; };\nstruct more { struct pair *all; int count; };\n", "\tvar p own.struct_pair\n\tvar m own.struct_more\n\tprintln(p.first, m.count)\n")
	for name, c := range map[string]struct {
		plant func(l *header.Layout)
		want  string
	}{
		"nothing":      {func(l *header.Layout) {}, ""},
		"the size":     {func(l *header.Layout) { l.Size += 8 }, "`struct_pair` has a size of 16, and in C 24"},
		"the place":    {func(l *header.Layout) { l.Align = 4 }, "`struct_pair` has an alignment of 8, and in C 4"},
		"a field":      {func(l *header.Layout) { l.Fields[1].At = 4 }, "`struct_pair` has the field `second` at 8, and in C 4"},
		"another name": {func(l *header.Layout) { l.Fields[1].Name = "third" }, "`struct_pair` has the field `third` at -1, and in C 8"},
	} {
		opts := Options{Target: target.Native}
		found := 0
		reader := changedReader(func(root string, headers []load.Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
			made, shown, diags := headerReader{opts: opts}.Read(root, headers, file)
			for i := range made {
				for j := range made[i].Layouts {
					if made[i].Layouts[j].Name == "struct_pair" {
						found++
						c.plant(&made[i].Layouts[j])
					}
				}
			}
			return made, shown, diags
		})
		prog, loaded := load.LoadWith([]string{dir}, opts.Target, reader)
		_, file, diags := middle(prog, loaded, opts.Target, true, asked{})
		said := Report(file, diags, opts)
		if found != 1 {
			t.Fatalf("%s: `struct_pair` was found %d times:\n%s", name, found, said)
		}
		if c.want == "" && len(diags) > 0 || c.want != "" && (len(diags) == 0 || diags[0].Code != "E0305" || !strings.Contains(said, c.want)) {
			t.Errorf("%s: got\n%s\nwithout\n%s", name, said, c.want)
		}
	}
}

// TestAnswersAboutHeadersAreKept: what clang said of the names of a header is used again as long as the
// header, and what the program takes from it, stay the same.
func TestAnswersAboutHeadersAreKept(t *testing.T) {
	found, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang")
	}
	record, meanwhile := filepath.Join(t.TempDir(), "record"), filepath.Join(t.TempDir(), "meanwhile")
	fakeClang(t, `case " $* " in *" -E "*) echo E;; *" -fsyntax-only "*) echo q;; *" -emit-llvm "*) echo l;; esac >> '`+record+`'
case " $* " in *" -emit-llvm "*) [ -s '`+meanwhile+`' ] && . '`+meanwhile+`';; esac
exec '`+found.Path+`' "$@"
`)
	t.Setenv(CacheVariable, filepath.Join(t.TempDir(), "cache"))
	const own = "#define SIZE 3\nstruct pair { int first, second; };\n"
	dir := withHeader(t, own, "\tprintln(own.SIZE)\n")
	step := func(name string, path string, text string, want string, says string) {
		t.Helper()
		if path != "" {
			if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		said, ok := Check(Options{Source: dir, Target: target.Native})
		if ok != (says == "") || !strings.Contains(said, says) {
			t.Errorf("%s: got ok=%v and\n%s", name, ok, said)
		}
		if got := ran(t, record); got != want {
			t.Errorf("%s: clang was asked %q, want %q", name, got, want)
		}
	}
	step("the first time", "", "", "Eql", "")
	step("nothing changed", "", "", "E", "")
	step("another value", "own.h", strings.Replace(own, "3", "4", 1), "Eql", "")
	step("the first value again", "own.h", own, "E", "")
	// The header is another one while clang reads it for the last time, and then the first one again.
	write := func(path string, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "own.h"), own+"// a comment\n")
	write(meanwhile, "printf '#define SIZE 9\\n' > '"+filepath.Join(dir, "own.h")+"'\n")
	step("a header that changes meanwhile", "", "", "Eql", "")
	write(meanwhile, "")
	step("the header from before that", "own.h", own+"// a comment\n", "Eql", "")
	step("nothing changed since", "", "", "E", "")
	main := "package main\n\nimport own \"own.h\"\n\nfunc main() {\n\tvar p own.struct_pair\n\tprintln(own.SIZE, p.first)\n}\n"
	// Once it is known which structs the program gets, clang says how each is placed.
	step("another name", "main.cb", main, "Eqll", "")
	step("a name that is not there", "main.cb", strings.Replace(main, "own.SIZE", "own.SIZES", 1), "Eqll", "the header `own.h` has no `SIZES`")
	step("the same mistake", "", "", "E", "the header `own.h` has no `SIZES`")
	// Such a header is read once more without the lines that ask for something, and all of it again with the functions
	// that clang knows by itself.
	step("a header that clang refuses", "own.h", own+"int broken(;\n", "EqqEqq", "error[E1122]: expected parameter declarator\n")
	// clang leaves some pragmas out of the text that it writes, and they change what the names mean.
	step("a use of the constant alone", "main.cb", strings.Replace(strings.Replace(main, ", p.first", "", 1), "\tvar p own.struct_pair\n", "", 1), "EqqEqq", "error[E1122]: expected parameter declarator\n")
	const counted = own + "unsigned long strlen(const char *);\nenum { LENGTH = strlen(\"abc\") };\n"
	step("a header that needs these functions", "own.h", counted, "EqqEql", "")
	step("the same header once more", "", "", "EqqE", "")
	const pragmas = own + "#pragma push_macro(\"SIZE\")\n#undef SIZE\n#define SIZE 5\n"
	step("a pragma", "own.h", own+"#pragma pack()\n", "Eql", "")
	step("a pragma that clang does not show", "own.h", own+"#pragma pack()\n#pragma GCC poison SIZE\n", "Eql", "`SIZE` is a macro that stands for no constant")
	step("the same once more", "", "", "E", "`SIZE` is a macro that stands for no constant")
	// Where macros are set aside, clang is asked for those that are left.
	step("a macro that is not taken back", "own.h", pragmas, "Eql", "")
	step("a macro that is taken back", "own.h", pragmas+"#pragma pop_macro(\"SIZE\")\n", "EEql", "")
	step("the same as before", "", "", "EE", "")
	// Any file can put such a pragma together.
	write(filepath.Join(dir, "do.h"), "#define DO(x) _Pragma(#x)\n")
	step("a pragma made by a macro", "own.h", "#include \"do.h\"\n"+own+"DO(GCC poison SIZE)\n", "Eql", "`SIZE` is a macro that stands for no constant")
	step("the macro does something else", "do.h", "#define DO(x) _Pragma(\"pack()\")\n", "Eql", "")
}

func TestMistakesInHeaders(t *testing.T) {
	found, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang")
	}
	t.Setenv(toolchain.ClangVariable, found.Path)
	t.Setenv(CacheVariable, "off")
	for _, test := range []struct {
		name, own, body string
		says            []string
	}{
		{"a declaration without its end", "int first(void);\nint last(int a)\n", "\tunsafe {\n\t\t_ = own.first()\n\t}\n", []string{"own.h:2:16\n", "clang refuses this"}},
		{"an open brace", "#define SIZE 3\nstatic inline int one(void) { return 1;\n", "\tprintln(own.SIZE)\n", []string{"error[E1122]: the header `own.h` leaves something open at its end\n", "help: look for a `;`, a `)` or a `}` that is missing"}},
		{"a word at the end", "#define SIZE 3\nextern\n", "\tprintln(own.SIZE)\n", []string{"error[E1122]: the header `own.h` leaves something open at its end\n"}},
		{"a class", "#define SIZE 3\nclass Shape { int n; };\n", "\tprintln(own.SIZE)\n", []string{"note: this is C++, which only a compiler for C++ reads"}},
		{"a block of C++", "#define SIZE 3\nextern \"C\" {\nint f(void);\n}\n", "\tprintln(own.SIZE)\n", []string{"note: this is C++, which only a compiler for C++ reads", "between `#ifdef __cplusplus` and `#endif`"}},
	} {
		said, ok := Check(Options{Source: withHeader(t, test.own, test.body), Target: target.Native})
		if ok {
			t.Errorf("%s: accepted", test.name)
		}
		for _, says := range test.says {
			if !strings.Contains(said, says) {
				t.Errorf("%s: no %q in\n%s", test.name, says, said)
			}
		}
	}
}

// A mistake in a header of a library is named with its place, although no line of it is shown.
func TestMistakeInHeaderOfLibrary(t *testing.T) {
	found, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang")
	}
	t.Setenv(toolchain.ClangVariable, found.Path)
	t.Setenv(CacheVariable, "off")
	folder := t.TempDir()
	for name, text := range map[string]string{"lib.h": "#include \"conf.h\"\n#define SIZE 3\n", "conf.h": "\nvoid read(FILE *from);\n"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := withHeader(t, "", "")
	if err := os.WriteFile(filepath.Join(dir, "main.cb"), []byte("package main\n\nimport lib \"lib.h\"\n\nfunc main() {\n\tprintln(lib.SIZE)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said, ok := Check(Options{Source: dir, Target: target.Native, Includes: []string{folder}})
	want := "note: the mistake is in line 2 of `" + filepath.Join(folder, "conf.h") + "`"
	if ok || !strings.Contains(said, want) {
		t.Errorf("got ok=%v and no %q in\n%s", ok, want, said)
	}
}
