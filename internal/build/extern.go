package build

import (
	"path/filepath"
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
		if _, rest, found := strings.Cut(line, "undefined reference to symbol '"); found {
			name, _, _ := strings.Cut(rest, "'")
			name, _, _ = strings.Cut(name, "@") // the version of it that the library has
			add(name, line)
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
	told := map[source.Span]bool{}
	for _, f := range program.Funcs {
		// One with `...` stands there once for each list of types that is passed.
		if f.Extern == "" || f.Extern == mir.ThroughPointer || program.Packages[f.Pkg].Held || told[f.Span] {
			continue
		}
		for i, name := range names {
			if name != f.Extern {
				continue
			}
			told[f.Span] = true
			word := source.Span{Start: f.Span.Start, End: f.Span.Start + len("extern")}
			where := "in the C library"
			linked := "with the C library of " + target.Or(on).Shown()
			if on.Musl() {
				linked = "with musl, the C library of static programs"
			}
			for _, object := range made {
				if object.file.Text == "" && object.file.Pkg == program.Owner(f.Pkg) {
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
				Primary: diag.Label{Span: f.Span, Text: declaredHere(program, f)},
				Related: []diag.Label{},
				Notes: []string{
					"the linker said: " + lines[i],
					"the name of an `extern` function is the name the function has in C, letter for letter, unless `//cb:symbol` gives another one, and the program is linked " + linked,
				},
				Help: []string{"check the name against the C header that declares the function", more},
			}
			if h := program.Packages[f.Pkg].Header; h != "" {
				// The name is that of the header, and the library is what is missing.
				d.Notes[1] = "a header only declares: the function itself is in a library, or in a C file, and the program is linked " + linked
				d.Help = []string{"name the library above the import of the header: `//cb:link NAME`"}
				if program.Packages[f.Pkg].Beside > 0 {
					d.Help = append(d.Help, "or put the C file that defines it into the folder of the package, beside the header; where a library is all in one header, that is a C file which includes it in the way that the header itself describes")
				}
				if belongs, _ := includedOf("#include <"+h+">", program.Libraries); len(belongs) > 0 {
					d.Help = []string{"name the library above the import of the header: `//cb:link " + strings.Join(belongs, " ") + "`"}
				}
				for _, inline := range program.Packages[f.Pkg].Inline {
					if inline == f.Extern {
						d.Notes[1] = "the header gives `" + inline + "` a body with `inline` and without `static`: C may put that into a function which calls it, and wants one C file that has the function for everybody else"
						d.Help = []string{"write a C file in the folder of the package that includes the header and declares the function once more with `extern`: `extern __typeof__(" + inline + ") " + inline + ";`"}
					}
				}
				for _, whole := range program.Packages[f.Pkg].Whole {
					if whole == f.Extern {
						d.Notes[1] = "the header holds `" + whole + "` itself, with its body, and belongs into one C file of the program: cb reads it for what it declares, and compiles no function of it that others may call"
						d.Help = []string{"write a C file in the folder of the package that includes the header, which is all that it needs", "or make the function `static` in the header"}
					}
				}
			} else {
				for _, p := range program.Packages {
					for _, whole := range p.Whole {
						if whole == f.Extern {
							d.Notes[1] = "the header `" + p.Header + "` holds `" + whole + "`, with its body, and belongs into one C file of the program: cb reads it for what it declares, and compiles no function of it that others may call"
							d.Help = []string{"write a C file in the folder of the package that includes the header, which is all that it needs"}
						}
					}
				}
				d.Primary.Text += " as a function of C"
				if f.Span.End-f.Span.Start < len("extern") {
					d.Primary.Span = word
				}
			}
			if file, name := unnamed(lines[i], stderr); file == "" {
				d = inFiles(program, made, f, d)
			} else {
				d.Message = "`" + f.Extern + "` is a function of the library `" + name + "`, which the program does not name"
				d.Notes[1] = "a library that the program names brings `" + file + "` along for its own calls. A program names every library whose functions it calls itself"
				d.Help = []string{"name the library too, above the import of `c`: `//cb:link " + name + "`"}
				if len(program.Libraries) > 0 {
					d.Help = []string{"name the library too: `//cb:link " + program.Libraries[len(program.Libraries)-1].Name + " " + name + "`"}
				}
			}
			if on.Musl() {
				d.Help = append(d.Help, "musl leaves out what only glibc has: a program that is built without `--link=static` finds that")
			}
			if on.WASI {
				d.Help = append(d.Help, "wasi-libc leaves out what WebAssembly has no way to do, such as processes and signals: a function that the C library of another system has may be missing here")
			}
			diags = append(diags, d)
		}
	}
	return diags
}

// unnamed returns the library in which GNU ld found a function, where the program does not name it and
// another library brings it along: the file and the name of the library. said is the line that names
// the function, and the next one has the file:
//
//	ld: main.o: undefined reference to symbol 'crc32'
//	ld: /usr/lib/libz.so.1: error adding symbols: DSO missing from command line
func unnamed(said string, stderr string) (string, string) {
	_, after, found := strings.Cut(stderr, said)
	if !found || !strings.Contains(said, "undefined reference to symbol '") {
		return "", ""
	}
	line, _, _ := strings.Cut(strings.TrimLeft(after, "\r\n"), "\n")
	path, _, found := strings.Cut(line, ": error adding symbols: DSO missing")
	if !found {
		return "", ""
	}
	if at := strings.LastIndex(path, ": "); at >= 0 {
		path = path[at+2:]
	}
	file := filepath.Base(path)
	name, _, _ := strings.Cut(strings.TrimPrefix(file, "lib"), ".so")
	return file, name
}

// neededByC reports each function that C asks for and the linker did not find: a C file of the program, at
// the place where it calls the function, or a library, where the program names it. The file returned has
// the C files that are shown.
func neededByC(program mir.Program, file source.File, made []cObject, stderr string, on target.Target) (source.File, []diag.Diagnostic) {
	names, lines := undefined(stderr)
	files := pages{file: file}
	diags := []diag.Diagnostic{}
	for i, name := range names {
		d := diag.Diagnostic{Code: diag.CallNotFound, Related: []diag.Label{}, Notes: []string{"the linker said: " + lines[i]}}
		found := false
		for _, object := range made {
			part, read := files.page(object.file.Path, object.file.Shown)
			if !read || found {
				continue
			}
			at, calls := calls(part.Text, name)
			if !calls {
				continue
			}
			found = true
			d.Message = "the C file `" + object.file.Shown + "` calls `" + name + "`, which the linker does not find"
			d.Primary = diag.Label{Span: source.Span{Start: part.Start + at, End: part.Start + at + len(name)}, Text: "no library that the program names has this function"}
			d.Help = []string{"where a library has it, name the library above the import of `c`, as in `//cb:link sqlite3`", "where the package is to have it, put the C file that defines it into its folder", "or write it in comeback, with this name for C: `//cb:symbol " + name + "` above `extern func " + name + "(...) { ... }`"}
			if on.Musl() {
				d.Notes = append(d.Notes, "a static program is linked with musl, which leaves out what only glibc has: a program that is built without `--link=static` finds that")
			}
			if belongs, header := includedOf(part.Text, program.Libraries); header != "" {
				d.Help[0] = "`" + object.file.Name + "` includes `" + header + "`, whose library is named above the import of `c`: `//cb:link " + strings.Join(belongs, " ") + "`"
			}
			d = withoutName(program, object.file.Pkg, name, d)
		}
		for _, l := range program.Libraries {
			if found || !asks(stderr, l.Name, name) {
				continue
			}
			found = true
			d.Message = "the library `" + l.Name + "` calls `" + name + "`, which the linker does not find"
			d.Primary = diag.Label{Span: l.Span, Text: "this library needs a function that nothing in the program has"}
			d.Help = []string{"where another library has it, name that one behind this one: `//cb:link " + l.Name + " OTHER`"}
			if on.Musl() {
				d.Notes = append(d.Notes, "a static program is linked with musl, and a library that was built for glibc asks for functions that only glibc has")
				d.Help = append(d.Help, "or build the library for musl, as with `CC=musl-gcc`, or put its source into the folder of a package")
			}
			d = withoutName(program, -1, name, d)
		}
		if found {
			diags = append(diags, d)
		}
	}
	return files.file, diags
}

// withoutName changes the message on a function that C calls and nothing has, where the program has one of that name
// with `extern func` and a body, and has not said that this is its name for C too. pkg is the package whose C file
// calls it, or -1 where a library does.
func withoutName(program mir.Program, pkg int32, name string, d diag.Diagnostic) diag.Diagnostic {
	for _, f := range program.Funcs {
		if !f.Called || f.Symbol != "" || f.Name != name && !strings.HasSuffix(f.Name, "."+name) || pkg >= 0 && f.Pkg != pkg {
			continue
		}
		d.Primary.Text = "nothing has this name for C"
		d.Related = []diag.Label{{Span: f.Span, Text: "C knows this function by its address alone, as a value that it is given"}}
		d.Notes = append(d.Notes, "a function that C calls has a name of its own for the linker, so that two packages may each have an `"+name+"`: `//cb:symbol` gives it one for C")
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: f.Span.Start, End: f.Span.Start}, Replacement: "//cb:symbol " + name + "\n", Text: "name it for C"}}
		return d
	}
	return d
}

// keptFrom reports a function or a variable of a C file that a library asks the program for, as `libfl`
// does for `yylex`: what a C file defines is kept from the libraries that are loaded with the program,
// unless it says otherwise. The linkers of Linux write:
//
//	/usr/bin/ld: program: hidden symbol `yylex' in a.o is referenced by DSO
func keptFrom(file source.File, made []cObject, stderr string) (source.File, []diag.Diagnostic) {
	files := pages{file: file}
	diags := []diag.Diagnostic{}
	for _, line := range strings.Split(stderr, "\n") {
		_, behind, is := strings.Cut(line, " symbol ")
		if !is || !strings.Contains(line, "is referenced by DSO") {
			continue
		}
		name := strings.TrimLeft(behind, "`'\"")
		if end := strings.IndexAny(name, "`'\" :"); end >= 0 {
			name = name[:end]
		}
		for _, object := range made {
			for _, s := range object.symbols {
				if s.name != name {
					continue
				}
				d := diag.Diagnostic{
					Code:    diag.CSymbolTwice,
					Message: "a library that is loaded with the program asks for `" + name + "`, which the C file `" + object.file.Shown + "` keeps for the program",
					Primary: diag.Label{Text: "defined here for the program alone"},
					Related: []diag.Label{},
					Notes: []string{
						"what a C file defines is not shown to the libraries that are loaded with the program: one of them may have the name for something else, and would write to a variable of the program or call its function",
						"the linker said: " + strings.TrimSpace(line),
					},
					Help: []string{"where the library is meant to have it, say so in front of the definition: `__attribute__((visibility(\"default\")))`"},
				}
				diags = append(diags, files.located(object.file, name, d))
			}
		}
	}
	return files.file, diags
}

// asks reports whether a linker says that a library asks for a name that it did not find. GNU ld names the
// member of the library on the line, or on one before it, for a function and all that it asks for;
// lld and the linker of macOS name it on the lines that follow.
func asks(stderr string, library string, name string) bool {
	lines := strings.Split(stderr, "\n")
	holds := func(line string) bool {
		for _, ending := range []string{".a", ".so", ".dylib"} {
			if strings.Contains(line, "lib"+library+ending) {
				return true
			}
		}
		return false
	}
	for i, line := range lines {
		found, _ := undefined(line)
		if len(found) != 1 || found[0] != name {
			continue
		}
		if holds(line) {
			return true
		}
		if strings.Contains(line, "undefined reference") {
			for at := i - 1; at >= 0; at-- {
				if strings.Contains(lines[at], ": in function ") {
					return holds(lines[at])
				}
			}
			return false
		}
		for at := i + 1; at < len(lines); at++ {
			if next, _ := undefined(lines[at]); len(next) > 0 || strings.TrimSpace(lines[at]) == "" {
				break
			}
			if holds(lines[at]) {
				return true
			}
		}
	}
	return false
}

// inFiles adds to the message about a function of C that was not found what the C files of its package
// say: that it is `static` in one of them, that one defines a name like it, or that one was not
// compiled.
func inFiles(program mir.Program, made []cObject, f mir.Func, d diag.Diagnostic) diag.Diagnostic {
	files, names, holders := []string{}, []string{}, []string{}
	for _, object := range made {
		if object.file.Text != "" || object.file.Pkg != f.Pkg {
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

// warned returns a warning for each function of C that the program calls and the linker warns of, at its
// declaration, with the words of the linker. The C library of Linux has such words for functions that
// nobody should call any more, any other library can have them, and GNU ld repeats them behind the
// function that has the call:
//
//	main.o: in function `main.tmpnam':
//	main.cb:12:(.text+0x5): warning: the use of `tmpnam' is dangerous, better use `mkstemp'
//
// That is the function of the program that stands for the one of C, or one that clang put its call into.
// Then the words tell which one is meant, where they begin with its name. A warning about a call in a C
// file or in a library is left out, and so is one that is about no function.
func warned(program mir.Program, stderr string) []diag.Diagnostic {
	said := map[int]string{} // what is said of each function
	within := ""
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if _, name, is := strings.Cut(line, ": in function `"); is {
			within = strings.TrimSuffix(strings.TrimSuffix(name, ":"), "'")
			continue
		}
		_, words, is := strings.Cut(line, "warning: ")
		if !is {
			continue
		}
		at, ours := -1, within == ""
		for i, f := range program.Funcs {
			ours = ours || f.Name == within
			if f.Extern == "" || f.Extern == mir.ThroughPointer || program.Packages[f.Pkg].Held {
				continue
			}
			if f.Name == within || at < 0 && warnedOf(words) == f.Extern {
				at = i
			}
		}
		if _, known := said[at]; ours && at >= 0 && !known {
			said[at] = words
		}
	}
	diags := []diag.Diagnostic{}
	for i, f := range program.Funcs {
		words, is := said[i]
		if !is {
			continue
		}
		diags = append(diags, diag.Diagnostic{
			Code:    diag.LinkerWarns,
			Warning: true,
			Message: "the linker warns of the C function `" + f.Extern + "`",
			Primary: diag.Label{Span: f.Span, Text: declaredHere(program, f) + ", and used by the program"},
			Related: []diag.Label{},
			Notes: []string{
				"the linker said: " + words,
				"the program was built. The words come from the library that has the function, and cb cannot tell whether the program calls it in a way that is safe",
			},
		})
	}
	return diags
}

// warnedOf returns the function that a warning of the linker is about: the first name in quotes, or the
// first word where nothing is quoted. A second name is what to call in its place.
func warnedOf(said string) string {
	at := strings.IndexAny(said, "`'")
	if at < 0 {
		word, _, _ := strings.Cut(said, " ")
		return word
	}
	name := said[at+1:]
	if end := strings.IndexAny(name, "`'"); end >= 0 {
		name = name[:end]
	}
	return name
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
		if f.Extern == "" || f.Extern == mir.ThroughPointer || program.Packages[f.Pkg].Held {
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
				Primary: diag.Label{Span: f.Span, Text: declaredHere(program, f) + ": the program calls it as `" + m.called + "`"},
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
