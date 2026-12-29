package build

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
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
		"  at main.cb:3:1\n  |\n3 | extern func tmpnam()\n  | ^^^^^^^^^^^^^^^^^^^^ declared here, and used by the program\n  |\n" +
		"note: the linker said: the use of `tmpnam' is dangerous, better use `mkstemp'\n" +
		"note: the program was built. The words come from the library that has the function, and cb cannot tell whether the program calls it in a way that is safe\n" +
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

// TestTheLastLine: beside a warning the line leads to the error, which is what keeps the program from being built.
func TestTheLastLine(t *testing.T) {
	bad, other := diag.Diagnostic{Code: "E0201"}, diag.Diagnostic{Code: "E0703"}
	warns := diag.Diagnostic{Code: "W0303", Warning: true}
	for _, tc := range []struct {
		diags []diag.Diagnostic
		want  string
	}{
		{[]diag.Diagnostic{bad}, "1 error; run `cb explain E0201` to read more about it"},
		{[]diag.Diagnostic{bad, other}, "2 errors; run `cb explain E0201` to read more about the first"},
		{[]diag.Diagnostic{warns, warns}, "2 warnings; run `cb explain W0303` to read more about the first"},
		{[]diag.Diagnostic{warns, bad}, "1 error and 1 warning; run `cb explain E0201` to read more about the error"},
		{[]diag.Diagnostic{warns, other, bad, warns}, "2 errors and 2 warnings; run `cb explain E0703` to read more about the first error"},
	} {
		if got := counted(tc.diags); got != tc.want {
			t.Errorf("got  %s\nwant %s", got, tc.want)
		}
	}
}

// TestWarnedWhere: a warning belongs to the function whose call the linker names, whatever its words are,
// and a call in a C file or in a library is none of the program.
func TestWarnedWhere(t *testing.T) {
	program := mir.Program{
		Packages: []mir.Package{{Name: "main"}},
		Funcs:    []mir.Func{{Name: "main.main"}, {Name: "main.fresh", Extern: "fresh"}, {Name: "main.stale", Extern: "stale"}, {Name: "main.old", Extern: "stale"}},
	}
	const place = "main.cb:7:(.text+0x5): warning: "
	for _, c := range []struct {
		name, stderr string
		want         []string // the functions and what is said of them
	}{
		{"another function is named first", "ld: x.o: in function `main.stale':\n" + place + "call `fresh' in place of `stale'\n", []string{"stale: call `fresh' in place of `stale'"}},
		{"no function is named", "ld: x.o: in function `main.fresh':\n" + place + "this function will go away\n", []string{"fresh: this function will go away"}},
		{"one of two names of a function", "ld: x.o: in function `main.old':\n" + place + "`stale' is old\n", []string{"stale: `stale' is old"}},
		{"a call that was put into main", "ld: x.o: in function `main.main':\n" + place + "`fresh' is old\n" + place + "`fresh' is old\n", []string{"fresh: `fresh' is old"}},
		{"a call in a C file", "ld: a.o: in function `mine':\n" + place + "`fresh' is old\n", []string{}},
		{"words about a file", "ld: warning: a.o: missing .note.GNU-stack section\n", []string{}},
	} {
		got := []string{}
		for _, d := range warned(program, c.stderr) {
			_, name, _ := strings.Cut(d.Message, "C function `")
			got = append(got, strings.TrimSuffix(name, "`")+strings.TrimPrefix(d.Notes[0], "the linker said"))
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestCommandsSpeakEnglish: a program that cb runs for its words gives them in English.
func TestCommandsSpeakEnglish(t *testing.T) {
	t.Setenv("LC_ALL", "it_IT.UTF-8")
	t.Setenv("CB_TEST_VARIABLE", "kept")
	const script = "echo $LC_ALL $CB_TEST_VARIABLE"
	if out, err := host.Run("sh", []string{"-c", script}); err != nil || out.Stdout != "C kept\n" {
		t.Errorf("got %q, %v", out.Stdout, err)
	}
	if out, err := host.RunWithout([]string{"CB_TEST_VARIABLE"}, "sh", []string{"-c", script}); err != nil || out.Stdout != "C\n" {
		t.Errorf("without a variable: got %q, %v", out.Stdout, err)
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
		{[]diag.Diagnostic{wrong, warning, warning}, "1 error and 2 warnings; run `cb explain E0201` to read more about the error"},
	} {
		if got := counted(c.diags); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
