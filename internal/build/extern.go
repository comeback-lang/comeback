package build

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// undefined returns the symbols that a linker says it did not find, each with the
// line that says so. The linkers cb meets say it in three ways:
//
//	undefined reference to `name'            GNU ld
//	undefined symbol: name                   lld, and wasm-ld
//	"_name", referenced from:                the linker of macOS
//
// The linker of macOS writes the symbol as the object file has it, with a `_` before
// the name of C.
func undefined(stderr string) (names []string, lines []string) {
	names, lines = []string{}, []string{}
	add := func(name string, line string) {
		for _, have := range names {
			if have == name {
				return
			}
		}
		if name != "" {
			names = append(names, name)
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if at := strings.Index(line, "undefined reference to `"); at >= 0 {
			rest := line[at+len("undefined reference to `"):]
			if end := strings.Index(rest, "'"); end >= 0 {
				add(rest[:end], line)
			}
			continue
		}
		if at := strings.Index(line, "undefined symbol: "); at >= 0 {
			name := strings.TrimSpace(line[at+len("undefined symbol: "):])
			if cut := strings.IndexAny(name, " \t"); cut >= 0 {
				name = name[:cut]
			}
			add(name, line)
			continue
		}
		if at := strings.Index(line, "\", referenced from:"); at >= 0 {
			if from := strings.Index(line, "\""); from >= 0 && from < at {
				add(strings.TrimPrefix(line[from+1:at], "_"), line)
			}
		}
	}
	return names, lines
}

// notFound reports each function of C that the program declares with `extern` and the
// linker did not find, at its declaration, with the linker's own words. It returns
// nothing when the linker failed for another reason, which is then no mistake of the
// program: a function that the package `runtime` declares is none of its. made has the C files of
// the program.
func notFound(program mir.Program, made []cObject, stderr string, on target.Target) []diag.Diagnostic {
	names, lines := undefined(stderr)
	diags := []diag.Diagnostic{}
	for _, f := range program.Funcs {
		if f.Extern == "" || program.Packages[f.Pkg].Held {
			continue
		}
		for i, name := range names {
			if name != f.Extern {
				continue
			}
			word := source.Span{Start: f.Span.Start, End: f.Span.Start + len("extern")}
			where := "in the C library"
			linked := "with the C library of " + target.Or(on).Shown()
			for _, object := range made {
				if object.file.Pkg == f.Pkg {
					where = "in the C files of the package or in the C library"
				}
			}
			more := "a function of another library needs that library, which a directive above the import of `c` names, as in `//cb:link sqlite3`"
			if len(program.Libraries) > 0 {
				list := []string{}
				for _, l := range program.Libraries {
					list = append(list, l.Name)
				}
				where += " or in a library that the program names"
				if len(list) == 1 {
					where = strings.TrimSuffix(where, "a library that the program names") + "`" + list[0] + "`"
				}
				linked += " and with " + quoted(list)
				more = "a function of another library needs that library, which the directive `//cb:link` names"
			} else {
				linked += " only"
			}
			d := diag.Diagnostic{
				Code:    diag.ExternNotFound,
				Message: "the linker found no function `" + f.Extern + "` " + where,
				Primary: diag.Label{Span: f.Span, Text: "declared here as a function of C"},
				Related: []diag.Label{},
				Notes: []string{
					"the linker said: " + lines[i],
					"the name of an `extern` function is the name the function has in C, letter for letter, unless `//cb:symbol` gives another one, and the program is linked " + linked,
				},
				Help: []string{"check the name against the C header that declares the function", more},
			}
			if f.Span.End-f.Span.Start < len("extern") {
				d.Primary.Span = word
			}
			d = inFiles(program, made, f, d)
			if on.WASI {
				d.Help = append(d.Help, "wasi-libc leaves out what WebAssembly has no way to do, such as processes and signals: a function that the C library of another system has may be missing here")
			}
			diags = append(diags, d)
		}
	}
	return diags
}

// inFiles adds to the message about a function of C that was not found what the C files of its package
// say: that it is `static` in one of them, that one defines a name like it, or that one was not
// compiled.
func inFiles(program mir.Program, made []cObject, f mir.Func, d diag.Diagnostic) diag.Diagnostic {
	files, names, holders := []string{}, []string{}, []string{}
	for _, object := range made {
		if object.file.Pkg != f.Pkg {
			continue
		}
		files = append(files, object.file.Name)
		for _, s := range object.symbols {
			if s.form != "" {
				names = append(names, s.name)
				holders = append(holders, object.file.Name)
			}
		}
		text, err := host.ReadSource(object.file.Path)
		if err != nil {
			continue
		}
		if _, static, found := defines(text, f.Extern); found && static {
			d.Notes = append(d.Notes, "`"+object.file.Name+"` defines `"+f.Extern+"` as `static`, so only that file can call it")
			d.Help = []string{"take the word `static` away from it in `" + object.file.Name + "`"}
			return d
		}
	}
	if len(files) > 0 {
		d.Notes = append(d.Notes, "no C file of the package defines it: "+quoted(files))
	}
	if near, found := load.Closest(f.Extern, names); found {
		for i, name := range names {
			if name == near {
				help := []string{"write `" + near + "`, which `" + holders[i] + "` defines"}
				help = append(help, d.Help...)
				d.Help = help
				break
			}
		}
	}
	for _, left := range program.CLeft {
		if left.Pkg == f.Pkg {
			d.Notes = append(d.Notes, "`"+left.Name+"` is not compiled with the package: "+left.Why)
		}
	}
	return d
}

// mismatch is one function that the linker of WebAssembly found with two signatures:
// the one the program calls it with, and the one the C library defines it with.
type mismatch struct {
	name    string
	called  string // as the program passes it, in the linker's words: `(i64) -> i64`
	defined string // as the library defines it
	library string // the file of the library that holds it, without its directory
}

// mismatches returns the functions that wasm-ld says are called with other values than
// they are defined with. It warns of each in three lines and links the module all the
// same, with a trap in the place of the call:
//
//	wasm-ld: warning: function signature mismatch: labs
//	>>> defined as (i64) -> i64 in /tmp/cb-build-1/p.o
//	>>> defined as (i32) -> i32 in /usr/share/wasi-sysroot/lib/wasm32-wasip1/libc.a(labs.c.obj)
//
// The line of the library is the one that names a member of an archive; where neither
// does, the first line is the program's, which the linker reads first.
func mismatches(stderr string) []mismatch {
	out := []mismatch{}
	lines := strings.Split(stderr, "\n")
	for i := 0; i < len(lines); i++ {
		at := strings.Index(lines[i], "function signature mismatch: ")
		if at < 0 {
			continue
		}
		m := mismatch{name: strings.TrimSpace(lines[i][at+len("function signature mismatch: "):])}
		forms, files := []string{}, []string{}
		for i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), ">>> defined as ") {
			i++
			rest := strings.TrimPrefix(strings.TrimSpace(lines[i]), ">>> defined as ")
			form, file := rest, ""
			if in := strings.LastIndex(rest, " in "); in >= 0 {
				form, file = rest[:in], rest[in+len(" in "):]
			}
			forms = append(forms, form)
			files = append(files, file)
		}
		if m.name == "" || len(forms) != 2 {
			continue
		}
		own := 0
		if strings.Contains(files[0], ".a(") && !strings.Contains(files[1], ".a(") {
			own = 1
		}
		m.called, m.defined, m.library = forms[own], forms[1-own], files[1-own]
		if slash := strings.LastIndexAny(m.library, "/\\"); slash >= 0 {
			m.library = m.library[slash+1:]
		}
		known := false
		for _, have := range out {
			known = known || have.name == m.name
		}
		if !known {
			out = append(out, m)
		}
	}
	return out
}

// mismatched reports each function of C that the program declares with `extern` and
// that the linker of WebAssembly found defined with other values, at its declaration,
// with both signatures as the linker writes them. Only that linker can tell: in
// WebAssembly a function carries its signature, and on the other systems cb builds for
// a symbol is a name and nothing more.
func mismatched(program mir.Program, stderr string, on target.Target) []diag.Diagnostic {
	found := mismatches(stderr)
	diags := []diag.Diagnostic{}
	for _, f := range program.Funcs {
		if f.Extern == "" || program.Packages[f.Pkg].Held {
			continue
		}
		for _, m := range found {
			if m.name != f.Extern {
				continue
			}
			where := "the C library of " + target.Or(on).Shown()
			if m.library != "" {
				where += " (`" + m.library + "`)"
			}
			diags = append(diags, diag.Diagnostic{
				Code:    diag.ExternMismatch,
				Message: "the C function `" + f.Extern + "` does not take and return what this declaration says",
				Primary: diag.Label{Span: f.Span, Text: "declared here: the program calls it as `" + m.called + "`"},
				Related: []diag.Label{},
				Notes: []string{
					"the linker said: function signature mismatch: " + m.name + "; " + where + " defines it as `" + m.defined + "`",
					"in WebAssembly a function is called with exactly the values it is defined with. The linker puts a trap where such a call would be, so the program would stop at its first call of `" + f.Extern + "`; cb builds no program that is known to",
				},
				Help: []string{
					"declare `" + f.Extern + "` as its C header does, with the types of package `c`: `c.long` and `c.size_t` have the width the target gives them, which is 32 bits for WebAssembly, where `int64`, `uint64` and `uintptr` have 64 bits on every target",
					"the other systems cb builds for cannot make this check: there the same declaration links, and the call is wrong without a word",
				},
			})
		}
	}
	return diags
}
