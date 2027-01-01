package build

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/sha256"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// The C files of a package go through clang in three steps.
//
// The first expands their includes and their macros, and says which files were read for that. A file
// from elsewhere is refused there (see readElsewhere). The text that comes of it is the key under
// which the object is kept, so a header that changes makes a new object, and so does one that
// appears in a folder that is searched earlier.
//
// The second makes LLVM IR of that very text, and reads no other file (see readLater). What the file
// defines stands in the IR, and so does whatever a C file may not do to a program (see readIR). The passes
// of clang are left out, so that they run once, in the third step, which makes the object.

// cObject is what clang made of a C file.
type cObject struct {
	file    mir.CFile
	path    string // the object file
	symbols []cSymbol
	taken   []string  // the names that the file uses and that a header of the system declares
	written []string  // the names that clang has it use, and that the file does not name
	asks    []string  // every name that the object asks of others
	calls   []cSymbol // the functions of others that it calls
}

// takenAway has the environment variables that would have clang read or write files that no one named
// on the command line of cb.
var takenAway = []string{"CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "OBJC_INCLUDE_PATH", "DEPENDENCIES_OUTPUT", "SUNPRO_DEPENDENCIES"}

// noAssembly has clang refuse assembly.
const noAssembly = "-fno-gnu-inline-asm"

// cFlags returns the arguments with which clang reads a C file. A program is the same whenever and in
// whatever folder it is built, so the date is not in it and neither is the folder.
func cFlags(opts Options, musl toolchain.Musl, root string) []string {
	args := []string{"-std=gnu17", "-w", "-fno-color-diagnostics", "-fno-autolink", "-fno-diagnostics-show-option",
		"-fno-crash-diagnostics",
		// What a C file defines is for the program, and no library that is loaded with it gets it in the
		// place of its own: glibc would write to a `stdout` that the program defines.
		"-fvisibility=hidden",
		// clang looks for the file of an `#embed` beside the C file and then in the folder where it runs,
		// which is that of the user. No path leads on from here, so it finds nothing there, and a program
		// is the same wherever its build is started.
		"-Xclang", "-working-directory", "-Xclang", "/dev/null",
		"-ffile-compilation-dir=.", "-ffile-prefix-map=" + root + string(filepath.Separator) + "=",
		"-Wno-builtin-macro-redefined", `-D__DATE__="redacted"`, `-D__TIME__="redacted"`, `-D__TIMESTAMP__="redacted"`}
	if opts.Target.System == "linux" {
		// Without it one large frame steps over the guard below the stack. On macOS clang does it
		// unasked.
		args = append(args, "-fstack-clash-protection")
	}
	switch {
	case opts.Debug:
		args = append(args, "-g")
	case traced(opts.Target):
		args = append(args, "-gline-tables-only")
	}
	if !opts.Assembly {
		args = append(args, noAssembly)
	}
	for _, folder := range headerFolders(opts, root) {
		args = append(args, "-isystem", folder)
	}
	if musl.Headers != "" {
		args = append(args, "-nostdlibinc", "-isystem", musl.Headers)
	}
	return args
}

// withAssembly returns the arguments with which clang reads a header for its types alone. No assembly of it comes into the
// program (see onlyRead), so clang may read what stands there without the word of whoever builds the program.
func withAssembly(flags []string) []string {
	list := []string{}
	for _, flag := range flags {
		if flag != noAssembly {
			list = append(list, flag)
		}
	}
	return list
}

// compileC has clang make an object of each C file of a program. temporary is the start of the paths of
// the files that go between. A mistake is shown against the file that is returned, which has the
// files of the program and after them those of C.
func compileC(opts Options, clang toolchain.Clang, musl toolchain.Musl, both []string, program mir.Program, file source.File, temporary string) ([]cObject, source.File, []diag.Diagnostic) {
	if len(program.CFiles) == 0 {
		return []cObject{}, file, []diag.Diagnostic{}
	}
	kept, diags := keptObjects()
	if len(diags) > 0 {
		return []cObject{}, file, diags
	}
	all := joined(both, cFlags(opts, musl, program.Root))
	identity, known := clang.Identity(joined(all, []string{"-c"}), "cpp-output")
	if !known || opts.Sanitize {
		// See compile: with AddressSanitizer an object holds a path that is another in every build.
		kept = objects{}
	}
	files := pages{file: file}
	made := []cObject{}
	for i, f := range program.CFiles {
		base, flags := temporary+".c"+strconv.Itoa(i+1), all
		if f.Reads {
			flags = withAssembly(all)
		}
		files.asking, files.named = "", ""
		of := f.Pkg // of the header, where the file is for one
		if f.Text != "" {
			// The functions around those that have their body in a header.
			files.asking, files.named = base+".h.c", program.Packages[f.Pkg].Header
			if err := host.WriteFile(files.asking, f.Text); err != nil {
				return []cObject{}, files.file, fileError("cannot write `"+files.asking+"`", err)
			}
			f.Pkg = program.Owner(f.Pkg)
		} else if !inTree(program, f.Path) {
			diags = append(diags, diag.Diagnostic{
				Code:      diag.CFileReads,
				Message:   "the C file `" + f.Shown + "` is a link that leads out of the program",
				Unlocated: true,
				Notes:     []string{onlyOwn},
				Help:      []string{"put the file itself into the directory of the package"},
			})
			continue
		}
		text, from, wrong := files.expand(opts, clang, flags, program, f, base)
		if len(wrong) > 0 {
			diags = append(diags, files.joined(program, f, wrong)...)
			continue
		}
		raw := rawNames(text, from)
		if files.asking != "" {
			// The place of the file is another in every build.
			raw = strings.ReplaceAll(raw, files.asking, f.Name)
			from = append(from, f.Name)
		}
		if raw != text {
			text = raw
			if err := host.WriteFile(base+".i", text); err != nil {
				return []cObject{}, files.file, fileError("cannot write `"+base+".i`", err)
			}
		}
		if !f.Reads && optionForLinker(text) {
			diags = append(diags, files.option(f))
			continue
		}
		// The text does not show them, and whether two structs are one depends on them (see describe).
		renamings, wrong := files.renamings(opts, clang, flags, program, f, base)
		if len(wrong) > 0 {
			return []cObject{}, files.file, wrong
		}
		object := cObject{file: f, path: base + ".o"}
		key := ""
		if kept.dir != "" {
			key = cKey(identity, joined(flags, irFlags(opts)), text+onlyMark(f)+renamings)
		}
		if whole, found := kept.find(key); found {
			listed, code := unpacked(whole)
			if err := host.WriteFile(object.path, code); err != nil {
				return []cObject{}, files.file, fileError("cannot write `"+object.path+"`", err)
			}
			object.symbols, object.taken, object.written, object.calls = unlisted(listed)
			object.asks = namesOf(code).asks
			made = append(made, object)
			continue
		}
		asked := joined(flags, []string{"-Xclang", "-disable-llvm-passes",
			"-Xclang", "-dependency-file", "-Xclang", base + ".r", "-Xclang", "-MT", "-Xclang", "x", "-Xclang", "-sys-header-deps",
			// The driver leaves this one out for a text whose macros are expanded, and `__builtin_FILE()`
			// is given its value here.
			"-Xclang", "-fmacro-prefix-map=" + program.Root + string(filepath.Separator) + "=",
			// clang has a list of what its sanitizers leave out, which is next to empty, and a file that
			// is read here.
			"-fno-sanitize-ignorelist",
			"-S", "-emit-llvm", "-o", base + ".ll", base + ".i"})
		out, err := host.RunWithout(takenAway, clang.Path, asked)
		failed := err != nil || out.Code != 0
		if !failed || host.Exists(base+".r") {
			if found := files.readLater(f, base+".i", base+".r"); len(found) > 0 {
				diags = append(diags, found...)
				continue
			}
		} else if name := namedLater(text); name != "" {
			diags = append(diags, files.later(f, name)...)
			continue
		} else {
			// What clang wrote may show a piece of a file that it did not list.
			out.Stderr = ""
		}
		if failed {
			diags = append(diags, files.joined(program, f, files.refused(opts, clang, flags, program, f, asked, out, err, base))...)
			continue
		}
		ir, err := host.ReadFile(base + ".ll")
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+base+".ll`", err)
		}
		if f.Text != "" {
			ir = onlyRead(ir, opts.Target.System, f.Reads)
		}
		read := readIR(ir, opts.Target.System)
		if found := files.forbidden(opts, f, read); len(found) > 0 {
			diags = append(diags, found...)
			continue
		}
		// The IR names its source with the folder it lies in, and the object would hold that name.
		if err := host.WriteFile(base+".ll", renamed(ir, f.Name)); err != nil {
			return []cObject{}, files.file, fileError("cannot write `"+base+".ll`", err)
		}
		asked = joined(irFlags(opts), both, []string{"-c", "-o", object.path, base + ".ll"})
		out, err = host.Run(clang.Path, asked)
		if err != nil || out.Code != 0 {
			if forbidden := files.notToBeCalled(program, f, of, ir, opts.Target.System, out.Stderr); len(forbidden) > 0 {
				diags = append(diags, forbidden...)
				continue
			}
			return []cObject{}, files.file, clangFailed(opts, clang, asked, out, err, "", program)
		}
		code, err := host.ReadFile(object.path)
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+object.path+"`", err)
		}
		own := namesOf(code)
		byAssembly, byClang := read.asked(own)
		uses := []cSymbol{}
		uses = append(uses, read.uses...)
		uses = append(uses, byAssembly...)
		object.symbols, object.taken = joinedSymbols(read, own), takenFrom(program, text, from, uses)
		object.written, object.asks = byClang, own.asks
		bodies := withBody(text)
		for _, s := range read.uses {
			// clang says so of a body that is `inline` where it optimizes, and else leaves it out.
			s.copied = s.copied || s.form != "" && bodies[s.name]
			if !strings.HasPrefix(s.name, "llvm.") {
				object.calls = append(object.calls, s)
			}
		}
		if strings.Contains(f.Text, formOf) {
			if wrong := files.describe(opts, clang, flags, program, base, renamings, object.calls); len(wrong) > 0 {
				return []cObject{}, files.file, wrong
			}
		}
		// Assembly may take in a file, which cb cannot see: `.incbin`, and macros that put the word together.
		if kept.dir != "" && !read.assembly {
			kept.keep(key, packed(listed(object.symbols, object.taken, object.written, object.calls), code), maxObjects)
		}
		made = append(made, object)
	}
	if len(diags) > 0 {
		diags = append(diags, files.otherForms(program, made)...)
		diag.Sort(diags)
	}
	return made, files.file, diags
}

// expanded returns the arguments with which clang expands the includes and the macros of a C file, writes the
// text that comes of it to a file, and to list what it read for that.
func (p *pages) expanded(f mir.CFile, flags []string, list string, to string) []string {
	return joined(flags, []string{"-E", "-v", "-MD", "-MF", list, "-MT", "x", "-o", to, p.given(f)})
}

// expand has clang expand the includes and the macros of a C file, or only the includes with more, and
// returns the text and the files that were read for it. base is the start of the paths of the files that go
// between.
func (p *pages) expand(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, base string, more ...string) (string, []string, []diag.Diagnostic) {
	list := base + ".d"
	asked := joined(p.expanded(f, flags, list, base+".i"), more)
	out, err := host.RunWithout(takenAway, clang.Path, asked)
	failed := err != nil || out.Code != 0
	if host.Exists(list) {
		// Before any mistake, which may show what stands in a file from elsewhere.
		if _, found := p.readElsewhere(opts, program, f, out.Stderr, list, false); len(found) > 0 {
			return "", []string{}, found
		}
	} else if err == nil {
		// clang takes the list away where a header is missing.
		if absent := missingForWASI(opts, clang); len(absent) > 0 {
			return "", []string{}, absent
		}
		return "", []string{}, p.missing(opts, clang, flags, program, f, asked, base, []string{})
	}
	if failed {
		return "", []string{}, p.refused(opts, clang, flags, program, f, asked, out, err, base)
	}
	text, err := host.ReadFile(base + ".i")
	if err != nil {
		return "", []string{}, fileError("cannot read `"+base+".i`", err)
	}
	rule, err := host.ReadFile(list)
	if err != nil {
		return "", []string{}, fileError("cannot read `"+list+"`", err)
	}
	return text, filesRead(rule), []diag.Diagnostic{}
}

// cKey returns the name under which the object is kept that clang makes of a text of C with its includes
// and its macros expanded. The number at the start is that of the way in which its names are written with
// it (see listed), and changes with that: an object that another cb kept would be read wrong otherwise.
func cKey(identity string, args []string, text string) string {
	return sha256.Sum(objectText("C 19 ", identity, args, text))
}

// onlyMark is what the key of a file has besides its text where what its headers define is only looked at.
func onlyMark(f mir.CFile) string {
	if f.Reads {
		return "\n// cb reads the headers only\n"
	}
	return ""
}

// pages is the files that messages show: those of the program and, after them, files of C.
type pages struct {
	file  source.File
	paths []string // the files of C among them, by their full paths
	parts []source.File
	// asking is for a header the file of C that includes it, which clang is given in its place, and named
	// is how the program writes the header. Both are empty for a C file.
	asking string
	named  string
}

// given returns the path of the file that clang is given.
func (p *pages) given(f mir.CFile) string {
	if p.asking != "" {
		return p.asking
	}
	return f.Path
}

// called returns what a message calls the file that clang reads.
func (p *pages) called(f mir.CFile) string {
	if p.asking != "" {
		return "the header `" + p.named + "`"
	}
	return "the C file `" + f.Shown + "`"
}

// joined returns what is said of a C file that clang refuses. In one that includes several headers for a function that
// takes structs of them, that is one message, which names the function: each header was read by itself before.
func (p *pages) joined(program mir.Program, f mir.CFile, found []diag.Diagnostic) []diag.Diagnostic {
	if !f.Joins || len(found) == 0 {
		return found
	}
	d := p.apart(program, f, "clang said of that: "+found[0].Message)
	if len(found[0].Notes) == 0 {
		return []diag.Diagnostic{d}
	}
	if said, own := strings.CutPrefix(found[0].Notes[0], "clang said: "); own {
		// It refuses a line that cb wrote, which it did for one function (see mistake).
		d.Primary.Span = found[0].Primary.Span
		d.Notes[len(d.Notes)-1] = "clang said of that: " + said
	}
	return []diag.Diagnostic{d}
}

// functionOf returns the function, plus one, for which cb wrote a line of C, given what stands behind writtenFor there,
// or the one that is given where nothing does.
func functionOf(program mir.Program, needs string, otherwise int32) int32 {
	if function, err := strconv.Atoi(needs); err == nil && function > 0 && function <= len(program.Funcs) {
		return int32(function)
	}
	return otherwise
}

// otherBehind says in what a struct is another one where other headers stand before its own.
func otherBehind(kind string, differs string) string {
	word := "struct"
	if strings.HasPrefix(kind, "union ") {
		word = "union"
	}
	return "behind the others, `" + kind + "` is another " + word + " than where its header is read by itself: " + differs + ". Something in the headers before it, such as a macro, changes that"
}

// notToBeCalled reports the calls of functions that a header forbids to call with `__attribute__((error("...")))`. clang
// says so only where it makes the object: before, the call could still go away. of is the package of the header for which
// cb wrote the file, and ir what clang made of it.
func (p *pages) notToBeCalled(program mir.Program, f mir.CFile, of int32, ir string, system string, said string) []diag.Diagnostic {
	diags := []diag.Diagnostic{}
	told := map[string]bool{}
	for _, line := range strings.Split(said, "\n") {
		_, call, is := strings.Cut(line, "error: call to '")
		name, why, declared := strings.Cut(call, "' declared with 'error' attribute: ")
		if !is || !declared || told[name] {
			continue
		}
		told[name] = true // clang says it of each call
		d := diag.Diagnostic{
			Code:    diag.CFileRefused,
			Message: p.called(f) + " forbids to call `" + name + "`",
			Related: []diag.Label{},
			Notes:   []string{"the header says of that: " + ticked(why)},
			Help:    []string{"call another function of the header in its place"},
		}
		if f.Text == "" {
			span, found := p.call(f, name)
			d.Primary, d.Unlocated = diag.Label{Span: span, Text: "this is not to be called"}, !found
			d.Message = p.called(f) + " calls `" + name + "`, which its declaration forbids"
			d.Notes[0] = "the declaration says of that: " + ticked(why)
			d.Help[0] = "call another function in its place"
			diags = append(diags, d)
			continue
		}
		before := len(diags)
		for i, calls := range callsTo(program, f, of, callersOf(ir, name, system)) {
			if calls > 0 {
				d.Primary = diag.Label{Span: program.Funcs[i].Span, Text: "the program calls this"}
				if calls > 1 {
					d.Primary.Text = "this function of the header calls it"
				}
				diags = append(diags, d)
			}
		}
		if d.Unlocated = len(diags) == before; d.Unlocated {
			diags = append(diags, d)
		}
	}
	return diags
}

// callersOf returns the functions of a file from which a call leads to the function with a name, with the number of the
// calls on the shortest way. ir is what clang made of the file.
func callersOf(ir string, name string, system string) map[string]int {
	names, bodies := []string{}, []string{}
	for rest := ir; rest != ""; {
		line, behind, _ := strings.Cut(rest, "\n")
		if rest = behind; !strings.HasPrefix(line, "define ") {
			continue
		}
		body, after, _ := strings.Cut(rest, "\n}")
		caller, _ := irName(line[max(strings.IndexByte(line, '@'), 0):], system)
		names, bodies, rest = append(names, caller), append(bodies, body), after
	}
	far, found := map[string]int{name: 0}, []string{name}
	for i := 0; i < len(found); i++ {
		for k, body := range bodies {
			if _, known := far[names[k]]; !known && mentions(body, "@"+found[i]) {
				far[names[k]] = far[found[i]] + 1
				found = append(found, names[k])
			}
		}
	}
	return far
}

// callsTo returns for each function of the program how many calls lie between it and a function that is not to be called,
// or 0 where none leads there. It is 1 for that function itself: cb has a function of its own around each one that the
// program calls. of is the package of the header, and far what callersOf returns.
func callsTo(program mir.Program, f mir.CFile, of int32, far map[string]int) []int {
	around := map[int32]string{} // the functions that cb wrote behind the header
	for _, line := range strings.Split(f.Text, "\n") {
		line, needs, _ := strings.Cut(line, writtenFor)
		for _, word := range wordsInC(line) {
			if strings.HasPrefix(word, "cb_passes_") {
				around[functionOf(program, needs, 0)] = word
			}
		}
	}
	calls := []int{}
	for i, called := range program.Funcs {
		name, is := around[int32(i)+1]
		if !is {
			name = called.Extern
		}
		if called.Pkg != of {
			name = ""
		}
		calls = append(calls, far[name])
	}
	return calls
}

// describe has clang say what C has in the structs of headers that a file of cb names, and writes that to the functions
// that show how C passes them (see throughC). clang describes the file for a debugger here, and no object is made of it.
// renamings has the macros that may have given a field another name.
func (p *pages) describe(opts Options, clang toolchain.Clang, flags []string, program mir.Program, base string, renamings string, calls []cSymbol) []diag.Diagnostic {
	asked := joined(flags, []string{"-g", "-S", "-emit-llvm", "-Xclang", "-disable-llvm-passes", "-o", base + ".g", base + ".i"})
	if out, err := host.RunWithout(takenAway, clang.Path, asked); err != nil || out.Code != 0 {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	ir, err := host.ReadFile(base + ".g")
	if err != nil {
		return fileError("cannot read `"+base+".g`", err)
	}
	described := header.Described(ir, renamings, "cb_s", "cb_a")
	for i, s := range calls {
		if number, is := strings.CutPrefix(s.name, formOf); is {
			calls[i].way = described[number]
		}
	}
	return []diag.Diagnostic{}
}

// renamings returns the macros of a file with several headers that stand for one name, as header.Renamings does, and
// nothing for another file.
func (p *pages) renamings(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, base string) (string, []diag.Diagnostic) {
	if !f.Joins {
		return "", []diag.Diagnostic{}
	}
	asked := joined(flags, []string{"-E", "-dD", "-o", base + ".m", p.given(f)})
	if out, err := host.RunWithout(takenAway, clang.Path, asked); err != nil || out.Code != 0 {
		return "", clangFailed(opts, clang, asked, out, err, "", program)
	}
	macros, err := host.ReadFile(base + ".m")
	if err != nil {
		return "", fileError("cannot read `"+base+".m`", err)
	}
	return header.Renamings(macros), []diag.Diagnostic{}
}

// apart returns the message about headers that one function needs and that do not go together.
func (p *pages) apart(program mir.Program, f mir.CFile, why string) diag.Diagnostic {
	headers, seen := []string{}, map[string]int{}
	paths := []string{}
	for _, line := range strings.Split(f.Text, "\n") {
		if name, is := strings.CutPrefix(line, "#include "); is {
			path := strings.Trim(name, "<>\"")
			paths = append(paths, strings.TrimPrefix(path, program.Root+string(filepath.Separator)))
			seen[filepath.Base(path)]++
		}
	}
	for _, path := range paths {
		if name := filepath.Base(path); seen[name] == 1 {
			path = name
		}
		headers = append(headers, "`"+path+"`")
	}
	last := len(headers) - 1
	return diag.Diagnostic{
		Code:    diag.CFileRefused,
		Message: "the headers " + strings.Join(headers[:last], ", ") + " and " + headers[last] + " do not go together into one file of C",
		Primary: diag.Label{Span: program.Funcs[f.For-1].Span, Text: "this takes or returns structs of several headers"},
		Related: []diag.Label{},
		Notes: []string{
			"how a struct goes to a function depends on all that its header says, so clang reads these headers one after the other in one file",
			why,
		},
		Help: []string{
			"where the function is one of yours, let it take the address of one of the structs, as an `unsafe.Ptr[T]`",
			"or declare one of them in the program, with the fields that it has in C, and name that one here",
		},
	}
}

// page returns a file of C as a part of what messages show, and reads it when it is not there yet.
func (p *pages) page(path string, shown string) (source.File, bool) {
	for i, known := range p.paths {
		if known == path {
			return p.parts[i], true
		}
	}
	text, err := host.ReadSource(path)
	if err != nil {
		return source.File{}, false
	}
	all := []source.File{}
	all = append(all, p.file.Parts()...)
	all = append(all, source.New(shown, text))
	p.file = source.Join(all)
	parts := p.file.Parts()
	p.paths = append(p.paths, path)
	p.parts = append(p.parts, parts[len(parts)-1])
	return parts[len(parts)-1], true
}

// shownAs returns the path that a message shows for a file of the tree of the program, given that of
// the C file that reads it.
func shownAs(f mir.CFile, path string) string {
	above := filepath.Dir(f.Shown)
	rest, err := filepath.Rel(filepath.Dir(f.Path), path)
	if err != nil {
		return path
	}
	return filepath.Join(above, rest)
}

// shownBelow returns a path as shownAs does where it is written from a folder of the program on, and else as
// it is.
func shownBelow(f mir.CFile, folder string, path string) string {
	if strings.HasPrefix(path, folder+string(filepath.Separator)) {
		return shownAs(f, path)
	}
	return path
}

// cMistake is one thing that clang says about a C file: an error, or a note that belongs to one.
type cMistake struct {
	path   string
	line   int
	column int
	from   []string // where the file was included from, the nearest first: path:line
	note   bool
	text   string
}

// mistakes reads what clang says about a C file. Each stands on a line of its own:
//
//	In file included from /p/a.c:3:
//	/p/a.h:4:19: error: use of undeclared identifier 'b'
//	/p/a.h:1:5: note: 'f' declared here
//
// The way to a file is said once, before the first mistake that is found on it.
func mistakes(said string) []cMistake {
	found := []cMistake{}
	from, ways := []string{}, map[string][]string{}
	for _, line := range strings.Split(said, "\n") {
		line = strings.TrimRight(line, "\r")
		if rest, above := strings.CutPrefix(line, "In file included from "); above {
			from = append(from, strings.TrimSuffix(rest, ":"))
			continue
		}
		for _, kind := range []string{": fatal error: ", ": error: ", ": note: "} {
			place, text, is := strings.Cut(line, kind)
			if !is {
				continue
			}
			m := cMistake{note: kind == ": note: ", text: text}
			m.path, m.line, m.column = placeOf(place)
			if len(from) > 0 {
				ways[m.path] = from
			}
			m.from = ways[m.path]
			if m.line > 0 {
				found = append(found, m)
			}
			break
		}
		from = []string{}
	}
	return found
}

// placeOf takes apart a place as clang writes it, path:line:column or path:line.
func placeOf(text string) (string, int, int) {
	numbers := []int{}
	for len(numbers) < 2 {
		at := strings.LastIndex(text, ":")
		if at < 0 {
			break
		}
		n, err := strconv.Atoi(text[at+1:])
		if err != nil {
			break
		}
		numbers = append(numbers, n)
		text = text[:at]
	}
	switch len(numbers) {
	case 2:
		return text, numbers[1], numbers[0]
	case 1:
		return text, numbers[0], 1
	}
	return text, 0, 0
}

// refused reports what clang finds wrong with a C file, where it is. asked are the arguments of the run
// that failed, and out and err what came of it. The file itself is given to clang once more for that:
// what failed may have been the text with its macros expanded, where the places are others. It says which
// files it reads for that as well, since a file can have clang read others in each run: `__COUNTER__` counts
// what one run looks at and another does not. base is the start of the paths of the files that go between.
func (p *pages) refused(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, asked []string, out host.Output, err error, base string) []diag.Diagnostic {
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	return p.refusedBy(opts, clang, flags, program, f, asked, out, base)
}

// refusedBy is refused where clang itself ran.
func (p *pages) refusedBy(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, asked []string, out host.Output, base string) []diag.Diagnostic {
	if missing := missingForWASI(opts, clang); len(missing) > 0 {
		return missing
	}
	list := base + ".s"
	look := joined(flags, []string{"-v", "-fsyntax-only", "-fno-caret-diagnostics",
		"-Xclang", "-dependency-file", "-Xclang", list, "-Xclang", "-MT", "-Xclang", "x", "-Xclang", "-sys-header-deps"})
	again, err := host.RunWithout(takenAway, clang.Path, joined(look, []string{p.given(f)}))
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	if !host.Exists(list) {
		return p.missing(opts, clang, flags, program, f, asked, base, []string{})
	}
	_, elsewhere := p.readElsewhere(opts, program, f, again.Stderr, list, false)
	if len(elsewhere) > 0 {
		return elsewhere
	}
	found := mistakes(behindFolders(again.Stderr))
	diags := []diag.Diagnostic{}
	reached, unknown := map[source.Span]bool{}, map[string]bool{}
	follows := false
	if len(found) == 0 {
		// Some mistakes show only where code is made: a function that is always inlined and asks for an
		// instruction which the processor may lack. What clang said then is told by the lines that it
		// names.
		for _, m := range mistakes(behindFolders(out.Stderr)) {
			// The column is one of the text with its macros expanded.
			m.column = 0
			if _, _, in := p.place(program, f, m); in {
				found = joinedMistakes(found, []cMistake{m})
			}
		}
	}
	names := []string{} // of files that are not there, where clang went on with others
	for _, m := range found {
		if name, is := corrected(m); is {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		diags = p.missing(opts, clang, flags, program, f, asked, base, names)
	}
	told := len(diags) > 0
	const mostNotes = 16 // of one mistake that are looked at: clang names each function that a call may mean
	notes := 0
	for _, m := range found {
		if m.note {
			notes++
			if len(diags) == 0 || follows || notes > mostNotes {
				continue
			}
			last := &diags[len(diags)-1]
			if span, _, in := p.place(program, f, m); in && len(last.Related) < 3 {
				last.Related = append(last.Related, diag.Label{Span: span, Text: ticked(m.text)})
			}
			continue
		}
		notes = 0
		if _, is := corrected(m); is && told {
			follows = true // what clang notes of it is told with it
			continue
		}
		// What is wrong in a header of the system comes from the file that includes it, and the first
		// mistake says it: the others follow from that one.
		span, inSystem, _ := p.place(program, f, m)
		if follows = inSystem && reached[span]; follows {
			continue
		}
		if p.asking != "" && unknown[m.text] {
			// A type that a header does not know is one mistake, however often it names it.
			follows = true
			continue
		}
		if p.asking != "" && m.path == p.asking && len(m.from) == 0 && len(diags) > 0 {
			// Behind the header, and it follows from what is told already.
			follows = true
			continue
		}
		unknown[m.text] = strings.HasPrefix(m.text, "unknown type name '")
		reached[span] = inSystem
		diags = append(diags, p.mistake(program, f, m, opts.Target))
	}
	if len(diags) == 0 {
		return []diag.Diagnostic{p.gaveUp(f, CommandLine(clang.Path, asked), out.Stderr)}
	}
	return diags
}

// joinedMistakes returns the first list with what the second one says of other places.
func joinedMistakes(first []cMistake, second []cMistake) []cMistake {
	all := []cMistake{}
	all = append(all, first...)
	for _, m := range second {
		known := false
		for _, other := range first {
			known = known || m.path == other.path && m.line == other.line && m.text == other.text
		}
		if !known {
			all = append(all, m)
		}
	}
	return all
}

// gaveUp returns the message about a C file that clang fails on without a word about its text, as it
// does where clang itself has a defect. said is what it wrote, behind the folders it looks in, or nothing
// where cb does not know which files clang read: it may show a piece of any of them.
func (p *pages) gaveUp(f mir.CFile, command string, said string) diag.Diagnostic {
	if _, closed, is := strings.Cut(said, " error: cannot open file '"); is {
		// A header that is there. The path that clang writes stands before the reason.
		line, _, _ := strings.Cut(closed, "\n")
		if at := strings.LastIndex(line, "': "); at >= 0 {
			return diag.Diagnostic{
				Code:      diag.CFileRefused,
				Message:   "clang cannot read `" + visible(shownBelow(f, filepath.Dir(f.Path), line[:at])) + "`",
				Unlocated: true,
				Notes:     []string{"the system said: " + strings.TrimSpace(line[at+len("': "):])},
				Help:      []string{"whoever builds a program needs the right to read each file of it"},
			}
		}
	}
	d := diag.Diagnostic{
		Code:      diag.CFileRefused,
		Message:   "clang gave up on " + p.called(f) + ", and names no line of it",
		Unlocated: true,
		Notes:     []string{"the command was: " + command},
		Help:      []string{"compile the file with this command: where clang fails there as well, this is a defect in clang, and else one in cb; please report it"},
	}
	if said == "" {
		d.Notes = append(d.Notes, "what clang wrote is not shown here: clang does not say which files it read for that, and a message of it can hold a piece of any file")
	}
	said = behindFolders(said)
	const most = 4
	lines := strings.Split(strings.TrimSpace(said), "\n")
	for i, line := range lines {
		if i == most {
			d.Notes = append(d.Notes, "clang said "+strconv.Itoa(len(lines)-most)+" more lines, left out here")
			break
		}
		if strings.TrimSpace(line) != "" {
			d.Notes = append(d.Notes, "clang said: "+strings.TrimSpace(line))
		}
	}
	return d
}

// behindFolders returns what clang writes behind the folders in which it looks for headers.
func behindFolders(said string) string {
	if _, behind, listed := strings.Cut(said, "\nEnd of search list.\n"); listed {
		return behind
	}
	return said
}

// place returns where in the files of the program a mistake is. One in a header of the system is
// shown where the program includes that, which the second result says. A file that a tool wrote may name
// the one it was made of with `#line`, and the mistake is shown there, or else where it stands.
func (p *pages) place(program mir.Program, f mir.CFile, m cMistake) (source.Span, bool, bool) {
	path := m.path
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(f.Path), path)
	}
	if p.owns(program, path) {
		if part, read := p.page(path, shownAs(f, path)); read && m.line <= part.LineCount() {
			return word(part, m.line, m.column), false, true
		}
	}
	if part, read := p.page(f.Path, f.Shown); read {
		if lines := renumbered(part, m.path, m.line, f.Path); len(lines) > 0 {
			line := lines[0]
			return word(part, line, m.column), false, true
		}
	}
	for _, from := range m.from {
		path, line, _ := placeOf(from)
		if !p.owns(program, path) {
			continue
		}
		if part, read := p.page(path, shownAs(f, path)); read {
			text := part.Line(line)
			start := part.LineStart(line) + part.Start + len(text) - len(strings.TrimLeft(text, " \t"))
			return source.Span{Start: start, End: start + len(strings.TrimSpace(text))}, true, true
		}
	}
	return source.Span{}, false, false
}

// renumbered returns the lines of a C file to which its `#line` directives give a name and a number. It is more
// than one where two of the directives say the same. own is the name that the file has before the first of them.
func renumbered(part source.File, path string, number int, own string) []int {
	lines := []int{}
	name, next := own, 1 // of the line that is looked at
	for line := 1; line <= part.LineCount(); line++ {
		if name == path && next == number {
			lines = append(lines, line)
		}
		next++
		rest, directive := strings.CutPrefix(strings.TrimSpace(part.Line(line)), "#")
		if !directive {
			continue
		}
		rest = strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(rest, " \t"), "line"), " \t")
		digits := 0
		for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
			digits++
		}
		n, err := strconv.Atoi(rest[:digits])
		if err != nil {
			continue
		}
		next = n
		if _, quoted, is := strings.Cut(rest[digits:], "\""); is {
			name = pathIn(quoted[:closing(quoted, '"')])
		}
	}
	return lines
}

// word returns the word, the name of a header, or else the one character at a place that clang names, and the
// whole line where the column is not known.
func word(part source.File, line int, column int) source.Span {
	text := part.Line(line)
	if column < 1 {
		start := part.Start + part.LineStart(line) + len(text) - len(strings.TrimLeft(text, " \t"))
		return source.Span{Start: start, End: start + len(strings.TrimSpace(text))}
	}
	column = min(column, len(text)+1)
	start := part.LineStart(line) + column - 1
	end := column - 1
	for end < len(text) && isWordByte(text[end]) {
		end++
	}
	if end == column-1 && end < len(text) {
		end++
		if closes := strings.IndexByte("\"<", text[end-1]); closes >= 0 {
			if length := strings.IndexByte(text[end:], "\">"[closes]); length >= 0 {
				end += length + 1
			}
		}
	}
	return source.Span{Start: part.Start + start, End: part.Start + start + end - (column - 1)}
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b >= 0x80
}

// ticked writes what clang says with the quotes of cb: 'x' becomes `x`. An apostrophe between two
// letters is none of them.
func ticked(text string) string {
	var out strings.Builder
	open := false
	for i := 0; i < len(text); i++ {
		if text[i] != '\'' {
			out.WriteByte(text[i])
			continue
		}
		letters := i > 0 && i+1 < len(text) && isWordByte(text[i-1]) && isWordByte(text[i+1])
		if letters && !open {
			out.WriteByte('\'')
			continue
		}
		open = !open
		out.WriteByte('`')
	}
	return out.String()
}

// mistake returns the message about one error that clang found in a C file.
func (p *pages) mistake(program mir.Program, f mir.CFile, m cMistake, on target.Target) diag.Diagnostic {
	span, reached, located := p.place(program, f, m)
	d := diag.Diagnostic{
		Code:      diag.CFileRefused,
		Message:   ticked(m.text),
		Unlocated: !located,
		Primary:   diag.Label{Span: span, Text: "clang refuses this"},
		Related:   []diag.Label{},
		Notes:     []string{p.compiledWith(program, f)},
	}
	switch {
	case reached:
		d.Primary.Text = "clang refuses what is read from here"
		d.Notes = append(d.Notes, "the mistake is "+lineOfHeader(m.path, m.line))
	case p.asking != "" && m.path == p.asking && f.Text != "":
		d.Message = "clang refuses the C that cb writes for the functions of " + p.called(f)
		needs := ""
		if lines := strings.Split(f.Text, "\n"); m.line <= len(lines) {
			_, needs, _ = strings.Cut(lines[m.line-1], writtenFor)
		}
		if function := functionOf(program, needs, f.For); function > 0 {
			d.Primary.Span, d.Unlocated = program.Funcs[function-1].Span, false
		}
		d.Primary.Text = "this takes or returns a struct by value, or has its body in the header"
		d.Notes = []string{"clang said: " + ticked(m.text), "cb writes a function of C for each call that only C can make, behind the header, and something in the header changes what that means"}
		d.Help = append(d.Help, "write a function of C that takes the addresses of the structs, in a `.c` file of the package, and declare that one")
	case p.asking != "" && m.path == p.asking && m.line > 1:
		// The words of clang are about a line that cb wrote (see header.Alone).
		d.Message = p.called(f) + " leaves something open at its end"
		d.Primary.Text = "what is read from here goes on behind its last line"
		d.Help = append(d.Help, "look for a `;`, a `)` or a `}` that is missing, first of all behind the last declaration of the header")
	case p.asking != "" && !located:
		// It lies in a folder of the system, or in one that the command names.
		d.Primary.Text = "clang refuses what is read from here"
		d.Notes = append(d.Notes, "the mistake is "+lineOfHeader(m.path, m.line))
	}
	if strings.Contains(m.text, "inline assembly is disabled") {
		return p.assembly(f, d)
	}
	if _, rest, asks := strings.Cut(m.text, "requires target feature '"); asks && strings.HasPrefix(m.text, "always_inline function") {
		feature, _, _ := strings.Cut(rest, "'")
		who, where := "processor of this kind", "where the processor has it"
		if on.WASI {
			who, where = "runtime of WebAssembly", "in a module that is run where the runtime has it"
		}
		d.Notes = append(d.Notes, "a function of C is made for what every "+who+" has, and for what an attribute `target` of its own adds to that or takes away")
		d.Help = append(d.Help, "write `__attribute__((target(\""+feature+"\")))` before the function that calls it, or add `"+feature+"` behind a comma to the names that stand there already, and call that function only "+where)
	}
	if word, is := strings.CutPrefix(m.text, "unknown type name '"); p.asking != "" && is && ofCPlusPlus(strings.TrimSuffix(word, "'")) || located && strings.Contains(p.lineOf(span), "extern \"C\"") {
		d.Notes = append(d.Notes, "this is C++, which only a compiler for C++ reads")
		d.Help = append(d.Help, "a header for both languages has what is C++ in it between `#ifdef __cplusplus` and `#endif`; for a library that has only C++, write functions of C++ around it that are declared `extern \"C\"`, build them as a library, and import a header that declares them")
	} else if p.asking != "" && is && !strings.Contains(m.text, "did you mean") {
		d.Help = append(d.Help, "a header that needs another one includes it, and clang reads this one with nothing before it: where you cannot change it, write a header in the folder of the package that includes first the one with the type and then this one, and import that")
	}
	return d
}

// ofCPlusPlus reports whether a word begins a declaration of C++.
func ofCPlusPlus(word string) bool {
	return word == "class" || word == "namespace" || word == "template" || word == "using"
}

// lineOf returns the line of a file of C in which a mistake stands.
func (p *pages) lineOf(span source.Span) string {
	part := p.file.Parts()[p.file.Index(span.Start)]
	return part.Line(part.LineOf(span.Start - part.Start))
}

// compiledWith says how a C file comes to be compiled, or a header to be read.
func (p *pages) compiledWith(program mir.Program, f mir.CFile) string {
	if p.asking != "" {
		return "clang reads the header `" + p.named + "` by itself for the program that imports it, as C17 with the extensions of GNU"
	}
	return "`" + f.Name + "` is a C file of the package `" + program.Packages[f.Pkg].Name + "`, and is compiled with it, as C17 with the extensions of GNU"
}

// assembly returns the message about assembly in a C file.
func (p *pages) assembly(f mir.CFile, d diag.Diagnostic) diag.Diagnostic {
	d.Code = diag.CFileOptions
	d.Message = p.called(f) + " holds assembly"
	d.Primary.Text = "assembly stands here"
	d.Notes = []string{"assembly can put any file of the machine that builds the program into it, and a package may come from anyone, so whoever builds a program has to allow it"}
	d.Help = []string{"where you trust the C files of the program, build it with `--c-asm`", "or use what clang has for the purpose, a function such as `__builtin_bswap32` or `__atomic_fetch_add`, which every processor understands"}
	return d
}

// optionForLinker reports whether a text of C with its macros expanded holds a pragma that writes an
// option for the linker into the object. It is refused also where the linker of the system would not
// read it, so that a program is right on every system or on none.
func optionForLinker(text string) bool {
	const pragma = "#pragma"
	for from := 0; ; {
		at := strings.Index(text[from:], pragma)
		if at < 0 {
			return false
		}
		at += from
		from = at + len(pragma)
		if start := strings.LastIndexByte(text[:at], '\n') + 1; strings.TrimSpace(text[start:at]) != "" {
			// It stands in a string, and so does all else on the line.
			end := strings.IndexByte(text[at:], '\n')
			if end < 0 {
				return false
			}
			from = at + end
			continue
		}
		line, _, _ := strings.Cut(text[at:], "\n")
		words := strings.Fields(strings.ReplaceAll(line, "(", " "))
		if len(words) > 1 && (words[1] == "comment" || words[1] == "detect_mismatch") {
			return true
		}
	}
}

// option returns the message about a pragma of a C file that speaks to the linker.
func (p *pages) option(f mir.CFile) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.CFileOptions,
		Message:   p.called(f) + " holds an option for the linker",
		Unlocated: true,
		Notes:     []string{"a pragma can name a library, or any file, that the linker then takes into the program without a word"},
		Help:      []string{"take the pragma out, and name the library above the import that needs it: `//cb:link NAME`"},
	}
	part, found := p.page(f.Path, f.Shown)
	if !found {
		return d
	}
	for line := 1; line <= part.LineCount(); line++ {
		text := part.Line(line)
		if !strings.Contains(strings.ToLower(text), "pragma") || !strings.Contains(text, "comment") && !strings.Contains(text, "detect_mismatch") {
			continue
		}
		start := part.Start + part.LineStart(line) + len(text) - len(strings.TrimLeft(text, " \t"))
		d.Unlocated = false
		d.Primary = diag.Label{Span: source.Span{Start: start, End: start + len(strings.TrimSpace(text))}, Text: "this pragma writes it into the object file"}
		break
	}
	return d
}

// forbidden reports what stands in the IR of a C file and may not be in a program. It is a second look:
// clang and optionForLinker find both in the C itself, where the message can show the place.
func (p *pages) forbidden(opts Options, f mir.CFile, read cRead) []diag.Diagnostic {
	diags := []diag.Diagnostic{}
	if read.assembly && !opts.Assembly {
		diags = append(diags, p.assembly(f, diag.Diagnostic{Unlocated: true}))
	}
	if read.options {
		diags = append(diags, p.option(f))
	}
	return diags
}

// notUsed reports the C files of each package that declares no function of C. They would be compiled
// into every program that imports the package, and nothing could call what they hold.
func notUsed(prog load.Program, tree syntax.Tree) []diag.Diagnostic {
	declares := make([]bool, len(prog.Packages))
	for _, n := range tree.Nodes {
		if n.Kind == syntax.NodeFuncDecl && n.Flag&syntax.FlagExtern != 0 {
			if p := prog.PackageOf(prog.File.Index(n.Span.Start)); p >= 0 {
				declares[p] = true
			}
		}
	}
	for i, p := range prog.Packages {
		for _, imp := range p.Imports {
			// What a header of the package declares, its C files may hold.
			declares[i] = declares[i] || imp.Package >= 0 && prog.Packages[imp.Package].Header != ""
		}
	}
	diags := []diag.Diagnostic{}
	for i, p := range prog.Packages {
		if len(p.C) == 0 || declares[i] {
			continue
		}
		names := []string{}
		for _, f := range p.C {
			names = append(names, f.Name)
		}
		what, is, holds := "the C file "+quoted(names), "is", "it holds"
		if len(names) > 1 {
			what, is, holds = "the C files "+quoted(names), "are", "they hold"
		}
		diags = append(diags, diag.Diagnostic{
			Code:    diag.CFileNotTaken,
			Message: what + " " + is + " compiled with the package `" + p.Path + "`, which declares no function of C",
			Primary: diag.Label{Span: p.Clause, Text: "nothing in this package can call what " + holds},
			Related: []diag.Label{},
			Notes:   []string{"a C file in the directory of a package becomes a part of every program that imports the package"},
			Help: []string{
				"declare what the package calls: `extern func name(n c.int) c.int`",
				"or, where the C is no part of the package, put it into another directory, or start its name with `_`",
			},
		})
	}
	return diags
}
