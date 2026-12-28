package header

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/comeback-lang/comeback/internal/toolchain"
)

// TestDiffers compares what clang says of a struct behind its header alone, and behind another header as well.
func TestDiffers(t *testing.T) {
	t.Parallel()
	found, diags := toolchain.FindClang()
	if len(diags) > 0 {
		t.Skip("no clang")
	}
	const pixel = "struct rgb { char r, g, b; }; struct bgr { char b, g, r; };\n#ifdef BGR\ntypedef struct bgr pixel;\n#else\ntypedef struct rgb pixel;\n#endif\n"
	for _, c := range []struct {
		name, before, header, want string
	}{
		{"nothing before it", "", "struct item { int a; };", ""},
		{"a macro that it does not use", "#define other 1", "struct item { int a; };", ""},
		{"a field with another name", "#define a another", "struct item { int a, b; };", ""},
		{"by two macros", "#define a first\n#define first second", "struct item { int a, b; };", ""},
		{"in a struct in it", "#define a another", "struct in { int a; }; struct item { struct in a; struct { int a; } n; };", ""},
		{"with a macro of the same name behind it", "", "struct item { int a, b; };\n#define a b", ""},
		{"a name that is forbidden behind it", "", "struct item { int malloc; };\n#pragma GCC poison malloc", ""},
		{"a macro that the header sets aside", "#define a another", "#pragma push_macro(\"a\")\n#undef a\nstruct item { int a, b; };\n#pragma pop_macro(\"a\")", ""},
		{"what a pointer leads to", "#define MORE int more;", "#ifndef MORE\n#define MORE\n#endif\nstruct far { MORE int n; }; struct item { struct far *p; };", ""},
		{"a struct twice", "#define a another", "struct in { int a; }; struct item { struct in x, y[2]; };", ""},
		{"names of C that comeback cannot write", "#define a a$b\n#define b l\u00b7l", "struct item { int a, b; };", ""},
		{"a name that comes out of a macro with parameters", "#define NAME(n) x_##n\n#define a NAME(a)", "struct item { int a; };", "it has no field `a` there"},

		{"two fields the other way round", "#define TURNED", "#ifdef TURNED\nstruct item { int b, a; };\n#else\nstruct item { int a, b; };\n#endif", "its field `a` is at byte 4 there, not at byte 0"},
		{"other names without a macro for them", "#define BGR", "#ifdef BGR\nstruct item { int blue, red; };\n#else\nstruct item { int r, b; };\n#endif", "it has no field `r` there"},
		{"a name that is another field there", "#define key name", "#pragma push_macro(\"key\")\n#ifdef key\n#undef key\nstruct item { int name, key; };\n#else\nstruct item { int key, name; };\n#endif\n#pragma pop_macro(\"key\")", "its field `key` is at byte 4 there, not at byte 0"},
		{"another struct in it", "#define BGR", pixel + "struct item { int n; pixel p; };", "its field `p.r` is at byte 6 there, not at byte 4"},
		{"an array of others", "#define BGR", pixel + "struct item { pixel p[2]; int n; };", "its field `p.r` is at byte 2 there, not at byte 0"},
		{"a field more", "#define MORE int more;", "#ifndef MORE\n#define MORE\n#endif\nstruct item { int a; MORE };", "it has a field `more` there as well"},
		{"a field less", "#define SHORT", "struct item {\n#ifndef SHORT\nint a;\n#endif\nint b; };", "it has no field `a` there"},
		{"a longer field", "#define word long long", "#ifndef word\n#define word int\n#endif\nstruct item { word a; };", "its field `a` has 8 bytes there, not 4 bytes"},
		{"another kind of number", "#define word float", "#ifndef word\n#define word int\n#endif\nstruct item { word a; };", "its field `a` is of another type there"},
		{"other elements", "#define KIND short v[4]", "#ifndef KIND\n#define KIND int v[2]\n#endif\nstruct item { KIND; };", "its field `v` is of another type there"},
		{"in a union without a name", "#define PART double d", "#ifndef PART\n#define PART long long d\n#endif\nstruct item { union { long long n; PART; }; };", "its field `d` is of another type there"},
		{"a union in the place of a struct", "#define struct_or_union union", "#ifndef struct_or_union\n#define struct_or_union struct\n#endif\nstruct item { int n; struct_or_union { char c; } u; };", "its field `u` is of another type there"},
		{"bits", "#define BITS 3", "#ifndef BITS\n#define BITS 5\n#endif\nstruct item { int a : BITS, b : 2; };", "its field `a` has 3 bits there, not 5 bits"},
		{"bits at another place", "#define BITS 3", "#ifndef BITS\n#define BITS 5\n#endif\nstruct item { int : BITS, b : 2; };", "its field `b` is at bit 3 there, not at bit 5"},
		{"a union with its members in another order", "#define TURNED", "#ifdef TURNED\nstruct item { int n; union { float f; int b; }; };\n#else\nstruct item { int n; union { int b; float f; }; };\n#endif", "its fields are in another order there"},
		{"a field without a name", "#define ROOM 3", "#ifndef ROOM\n#define ROOM 4\n#endif\nstruct item { struct { int : ROOM; } room; int n; };", ""},
		{"bits in the place of a byte", "#define FIELD int : 1, b : 8", "#ifndef FIELD\n#define FIELD char a, b\n#endif\nstruct item { FIELD; };", "it has no field `a` there"},
		{"a byte at another bit", "#define BITS 1", "#ifndef BITS\n#define BITS 8\n#endif\nstruct item { int : BITS, b : 8; };", "its field `b` is at bit 1 there, not at bit 8"},
		{"in a field with another name", "#define in within\n#define word float", "#ifndef word\n#define word int\n#endif\nstruct item { struct { word v; } in; };", "its field `in.v` is of another type there"},
		{"any place", "#define PLACE packed", "#ifndef PLACE\n#define PLACE aligned(4)\n#endif\nstruct item { int a; } __attribute__((PLACE));", "it may lie at any byte there, not only at a multiple of 4"},
		{"room behind the fields", "#define PLACE 16", "#ifndef PLACE\n#define PLACE 8\n#endif\nstruct item { long long a; } __attribute__((aligned(PLACE)));", "it has 16 bytes there, not 8 bytes"},
		{"another place alone", "#define PLACE 8", "#ifndef PLACE\n#define PLACE 4\n#endif\nstruct item { int a, b; } __attribute__((aligned(PLACE)));", "it lies at a multiple of 8 bytes there, not of 4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			const asked = "\ntypedef struct item cb_s7;\ntypedef char cb_a7[_Alignof(cb_s7)];\ncb_s7 cb_form_7(cb_s7 v, cb_a7 *a) { return v; }\n"
			alone := described(t, found.Path, c.header+asked)
			if got := Differs(alone, described(t, found.Path, c.before+"\n"+c.header+asked)); got != c.want {
				t.Errorf("got  %q\nwant %q\nfor %s", got, c.want, alone)
			}
		})
	}
}

// described returns what clang says of `struct item` in a text of C, for one system: how C places fields is the same on
// all that comeback has, where they have the sizes above.
func described(t *testing.T, clang string, text string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "a.c")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		out, err := exec.Command(clang, append([]string{"--target=x86_64-unknown-linux-gnu", "-o", "-", path}, args...)...).Output()
		if err != nil {
			said := ""
			if e, is := err.(*exec.ExitError); is {
				said = string(e.Stderr)
			}
			t.Fatalf("%v: %s\n%s", err, said, text)
		}
		return string(out)
	}
	return Described(run("-g", "-S", "-emit-llvm", "-Xclang", "-disable-llvm-passes"), Renamings(run("-E", "-dD")), "cb_s", "cb_a")["7"]
}
