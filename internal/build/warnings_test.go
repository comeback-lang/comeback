package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// TestWarnedOf reads which function a warning of the linker is about, in the words that glibc has.
func TestWarnedOf(t *testing.T) {
	for said, want := range map[string]string{
		"the use of `tmpnam' is dangerous, better use `mkstemp'":                                                                                 "tmpnam",
		"the `gets' function is dangerous and should not be used.":                                                                               "gets",
		"`sys_nerr' is deprecated; use `strerror' or `strerror_r' instead":                                                                       "sys_nerr",
		"setlogin is not implemented and will always fail":                                                                                       "setlogin",
		"Using 'getaddrinfo' in statically linked applications requires at runtime the shared libraries from the glibc version used for linking": "getaddrinfo",
		"":  "",
		"`": "",
	} {
		if got := warnedOf(said); got != want {
			t.Errorf("%q is about %q, want %q", said, got, want)
		}
	}
}

// TestWarned: a function is warned of once, whoever calls it and however often, and only where the
// program itself declares it.
func TestWarned(t *testing.T) {
	const text = "package main\n\nextern func tmpnam()\nextern func mkstemp()\nextern func held()\n"
	at := func(name string) source.Span {
		start := strings.Index(text, "extern func "+name)
		return source.Span{Start: start, End: start + len("extern func "+name+"()")}
	}
	program := mir.Program{
		Packages: []mir.Package{{Name: "main"}, {Name: "runtime", Held: true}},
		Funcs: []mir.Func{
			{Name: "main.main"},
			{Name: "main.tmpnam", Extern: "tmpnam", Span: at("tmpnam")},
			{Name: "main.mkstemp", Extern: "mkstemp", Span: at("mkstemp")},
			{Name: "runtime.held", Extern: "held", Pkg: 1, Span: at("held")},
		},
	}
	const stderr = "/usr/bin/ld: /tmp/x.o: in function `main.main':\n" +
		"/tmp/main.cb:12:(.text+0x5): warning: the use of `tmpnam' is dangerous, better use `mkstemp'\n" +
		"/usr/bin/ld: /tmp/main.cb:14:(.text+0x9): warning: the use of `tmpnam' is dangerous, better use `mkstemp'\n" +
		"/usr/bin/ld: warning: held is not implemented and will always fail\n" +
		"/usr/bin/ld: warning: old.o: missing .note.GNU-stack section implies executable stack\n"
	diags := warned(program, stderr)
	if len(diags) != 1 || diag.Failed(diags) {
		t.Fatalf("got %+v", diags)
	}
	const want = "warning[W0301]: the linker warns of the C function `tmpnam`\n" +
		"  at main.cb:3:1\n  |\n3 | extern func tmpnam()\n  | ^^^^^^^^^^^^^^^^^^^^ declared here, and called by the program\n  |\n" +
		"note: the linker said: the use of `tmpnam' is dangerous, better use `mkstemp'\n" +
		"note: the program was built. The words come from the C library, and cb cannot tell whether the program calls the function in a way that is safe\n" +
		"\ncb: found 1 warning; run `cb explain W0301` to read more about it\n"
	file := source.New("main.cb", text)
	if got := Report(file, diags, Options{}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := Report(file, diags, Options{JSON: true}); !strings.HasPrefix(got, `{"severity":"warning","code":"W0301",`) || strings.Count(got, "\n") != 1 {
		t.Errorf("got %s", got)
	}
	if got := Report(file, diags, Options{Color: true}); !strings.HasPrefix(got, "\x1b[1;33mwarning[W0301]\x1b[0m") || strings.Contains(got, "\x1b[1;31m") {
		t.Errorf("a warning has the color of an error: %q", got)
	}
}

func TestCounted(t *testing.T) {
	wrong, warning := diag.Diagnostic{Code: "E0201"}, diag.Diagnostic{Code: "W0301", Warning: true}
	for _, c := range []struct {
		diags []diag.Diagnostic
		want  string
	}{
		{[]diag.Diagnostic{wrong}, "1 error; run `cb explain E0201` to read more about it"},
		{[]diag.Diagnostic{wrong, wrong}, "2 errors; run `cb explain E0201` to read more about the first"},
		{[]diag.Diagnostic{warning}, "1 warning; run `cb explain W0301` to read more about it"},
		{[]diag.Diagnostic{wrong, warning, warning}, "1 error and 2 warnings; run `cb explain E0201` to read more about the first"},
	} {
		if got := counted(c.diags); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
