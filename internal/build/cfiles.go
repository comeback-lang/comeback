package build

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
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
	taken   []string // the names that the file uses and that a header of the system declares
	written []string // the names that clang has it use, and that the file does not name
	asks    []string // every name that the object asks of others
}

// takenAway has the environment variables that would have clang read or write files that no one named
// on the command line of cb.
var takenAway = []string{"CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "OBJC_INCLUDE_PATH", "DEPENDENCIES_OUTPUT", "SUNPRO_DEPENDENCIES"}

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
	if traced(opts.Target) {
		args = append(args, "-gline-tables-only")
	}
	if !opts.Assembly {
		args = append(args, "-fno-gnu-inline-asm")
	}
	for _, folder := range headerFolders(opts, root) {
		args = append(args, "-isystem", folder)
	}
	if musl.Headers != "" {
		args = append(args, "-nostdlibinc", "-isystem", musl.Headers)
	}
	return args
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
	flags := joined(both, cFlags(opts, musl, program.Root))
	identity, known := clang.Identity(joined(flags, []string{"-c"}), "cpp-output")
	if !known || opts.Sanitize {
		// See compile: with AddressSanitizer an object holds a path that is another in every build.
		kept = objects{}
	}
	files := pages{file: file}
	made := []cObject{}
	for i, f := range program.CFiles {
		if !inTree(program, f.Path) {
			diags = append(diags, diag.Diagnostic{
				Code:      diag.CFileReads,
				Message:   "the C file `" + f.Shown + "` is a link that leads out of the program",
				Unlocated: true,
				Notes:     []string{onlyOwn},
				Help:      []string{"put the file itself into the directory of the package"},
			})
			continue
		}
		base := temporary + ".c" + strconv.Itoa(i+1)
		asked := joined(flags, []string{"-E", "-v", "-MD", "-MF", base + ".d", "-MT", "x", "-o", base + ".i", f.Path})
		out, err := host.RunWithout(takenAway, clang.Path, asked)
		failed := err != nil || out.Code != 0
		list := base + ".d"
		if host.Exists(list) {
			// Before any mistake, which may show what stands in a file from elsewhere.
			if found := files.readElsewhere(opts, program, f, out.Stderr, list, false, []string{}); len(found) > 0 {
				diags = append(diags, found...)
				continue
			}
		} else {
			// clang takes the list away where a header is missing. What it wrote may then show a piece of
			// a file that no list names.
			failed, out.Stderr = true, ""
		}
		if failed {
			diags = append(diags, files.refused(opts, clang, flags, program, f, asked, out, err, base+".s")...)
			continue
		}
		text, err := host.ReadFile(base + ".i")
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+base+".i`", err)
		}
		rule, err := host.ReadFile(list)
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+list+"`", err)
		}
		from := filesRead(rule)
		if raw := rawNames(text, from); raw != text {
			text = raw
			if err := host.WriteFile(base+".i", text); err != nil {
				return []cObject{}, files.file, fileError("cannot write `"+base+".i`", err)
			}
		}
		if optionForLinker(text) {
			diags = append(diags, files.option(f))
			continue
		}
		object := cObject{file: f, path: base + ".o"}
		key := ""
		if kept.dir != "" {
			key = cKey(identity, joined(flags, irFlags(opts)), text)
		}
		if whole, found := kept.find(key); found {
			listed, code := unpacked(whole)
			if err := host.WriteFile(object.path, code); err != nil {
				return []cObject{}, files.file, fileError("cannot write `"+object.path+"`", err)
			}
			object.symbols, object.taken, object.written = unlisted(listed)
			object.asks = namesOf(code).asks
			made = append(made, object)
			continue
		}
		asked = joined(flags, []string{"-Xclang", "-disable-llvm-passes",
			"-Xclang", "-dependency-file", "-Xclang", base + ".r", "-Xclang", "-MT", "-Xclang", "x", "-Xclang", "-sys-header-deps",
			// The driver leaves this one out for a text whose macros are expanded, and `__builtin_FILE()`
			// is given its value here.
			"-Xclang", "-fmacro-prefix-map=" + program.Root + string(filepath.Separator) + "=",
			// clang has a list of what its sanitizers leave out, which is next to empty, and a file that
			// is read here.
			"-fno-sanitize-ignorelist",
			"-S", "-emit-llvm", "-o", base + ".ll", base + ".i"})
		out, err = host.RunWithout(takenAway, clang.Path, asked)
		failed = err != nil || out.Code != 0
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
			diags = append(diags, files.refused(opts, clang, flags, program, f, asked, out, err, base+".s")...)
			continue
		}
		ir, err := host.ReadFile(base + ".ll")
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+base+".ll`", err)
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
		// Assembly may take in a file, which cb cannot see: `.incbin`, and macros that put the word together.
		if kept.dir != "" && !read.assembly {
			kept.keep(key, packed(listed(object.symbols, object.taken, object.written), code), maxObjects)
		}
		made = append(made, object)
	}
	return made, files.file, diags
}

// cKey returns the name under which the object is kept that clang makes of a text of C with its includes
// and its macros expanded. The number at the start is that of the way in which its names are written with
// it (see listed), and changes with that: an object that another cb kept would be read wrong otherwise.
func cKey(identity string, args []string, text string) string {
	return sha256.Sum(objectText("C 7 ", identity, args, text))
}

// pages is the files that messages show: those of the program and, after them, files of C.
type pages struct {
	file  source.File
	paths []string // the files of C among them, by their full paths
	parts []source.File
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
	above := strings.TrimSuffix(f.Shown, f.Name)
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
	absent lacking // the file that is not there, where the mistake is about one
}

// lacking is a file that a line of C has clang read, and that is not there.
type lacking struct {
	kind   string // the word of the directive: `include` or `embed`
	name   string // without its quotes
	in     string // the path of the file that has it read
	macro  string // the macro that stands for it, where the line has one in its place
	angled bool   // the line has the name between angle brackets
	near   string // the name of one that is there: this one without a sign too many at an end
	quoted bool   // the file is there, and is not found between angle brackets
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
// files it reads for that as well, in list, since a file can have clang read others in each run:
// `__COUNTER__` counts what one run looks at and another does not.
func (p *pages) refused(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, asked []string, out host.Output, err error, list string) []diag.Diagnostic {
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	if missing := missingForWASI(opts, clang); len(missing) > 0 {
		return missing
	}
	look := joined(flags, []string{"-v", "-fsyntax-only", "-fno-caret-diagnostics",
		"-Xclang", "-dependency-file", "-Xclang", list, "-Xclang", "-MT", "-Xclang", "x", "-Xclang", "-sys-header-deps"})
	again, err := host.RunWithout(takenAway, clang.Path, joined(look, []string{f.Path}))
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	found, absent := []cMistake{}, []string{}
	missing := !host.Exists(list)
	if missing {
		// A header is not there, or a file of `#embed`, of which clang says nothing where it lists what it
		// reads. So it is asked once for what is missing, and once more for the list, for which it goes on
		// behind such a line.
		plain, err := host.RunWithout(takenAway, clang.Path, joined(flags, []string{"-fsyntax-only", "-fno-caret-diagnostics", f.Path}))
		if err == nil {
			found = notThere(mistakes(untilMissing(plain.Stderr)))
		}
		for _, m := range found {
			absent = append(absent, m.missing())
		}
		host.RunWithout(takenAway, clang.Path, joined(look, []string{"-Xclang", "-MG", f.Path}))
	}
	if !host.Exists(list) {
		return []diag.Diagnostic{gaveUp(f, CommandLine(clang.Path, asked), "")}
	}
	if elsewhere := p.readElsewhere(opts, program, f, again.Stderr, list, missing, absent); len(elsewhere) > 0 {
		return elsewhere
	}
	if missing {
		// The list is that of another run than the messages, and a C file can tell the two apart. So
		// nothing is shown but the name of a file that is missing, where the list has it as well.
		rule, err := host.ReadFile(list)
		if err != nil {
			return fileError("cannot read `"+list+"`", err)
		}
		found, out.Stderr = named(found, filesRead(rule)), ""
	} else {
		found = mistakes(behindFolders(again.Stderr))
	}
	diags := []diag.Diagnostic{}
	reached := map[source.Span]bool{}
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
	folders := foldersOf(opts, program, again.Stderr)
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
		if isMissing(m) {
			m.absent = p.lacks(program, f, m, folders)
		}
		// What is wrong in a header of the system comes from the file that includes it, and the first
		// mistake says it: the others follow from that one.
		span, inSystem, _ := p.place(program, f, m)
		if follows = inSystem && reached[span]; follows {
			continue
		}
		reached[span] = inSystem
		diags = append(diags, p.mistake(program, f, m, opts.Target))
	}
	if len(diags) == 0 {
		return []diag.Diagnostic{gaveUp(f, CommandLine(clang.Path, asked), out.Stderr)}
	}
	return diags
}

// noSuchFile stands behind the name in what clang says of a file that is not there: `'x.h' file not found`.
const noSuchFile = "' file not found"

// untilMissing returns what clang says up to the first file that it does not find, and with that. Behind it
// clang may read a file that no one named: it looks for one with nearly the name, and goes on in what it
// finds.
func untilMissing(said string) string {
	at := strings.Index(said, noSuchFile)
	if at < 0 {
		return said
	}
	rest, _, _ := strings.Cut(said[at:], "\n")
	return said[:at] + rest
}

// isMissing reports whether a mistake is about a file that is not there.
func isMissing(m cMistake) bool {
	return !m.note && strings.HasPrefix(m.text, "'") && strings.Contains(m.text, noSuchFile)
}

// missing returns the name of the file that is not there, as clang says it.
func (m cMistake) missing() string {
	name, _, _ := strings.Cut(strings.TrimPrefix(m.text, "'"), noSuchFile)
	return name
}

// notOpened stands before the path in what clang says of a file that is there and that it cannot read:
// `cannot open file '/home/jo/x.h': Permission denied`.
const notOpened = "cannot open file '"

// named returns the mistakes about files whose names are in a list of what clang read.
func named(found []cMistake, list []string) []cMistake {
	kept := []cMistake{}
	for _, m := range found {
		is := false
		text := asListed(strings.TrimPrefix(m.text, "'"))
		path, closed := strings.CutPrefix(m.text, notOpened)
		path = asListed(path[:max(strings.LastIndex(path, "': "), 0)])
		for _, name := range list {
			name = asListed(name)
			is = is || strings.HasPrefix(text, name+noSuchFile) || closed && (path == name || strings.HasSuffix(path, "/"+name))
		}
		if is {
			kept = append(kept, m)
		}
	}
	return kept
}

// notThere returns the mistakes about files that are not there, or that clang cannot open.
func notThere(said []cMistake) []cMistake {
	found := []cMistake{}
	for _, m := range said {
		if isMissing(m) || !m.note && strings.HasPrefix(m.text, notOpened) {
			found = append(found, m)
		}
	}
	return found
}

// lacks says what is known of a file that is not there. Its name is what clang says. The line that has it
// read tells the rest, where it can be found and read; a line with another directive has written the message
// itself, and lacks no file.
func (p *pages) lacks(program mir.Program, f mir.CFile, m cMistake, folders []string) lacking {
	line := p.lineAt(program, f, m, folders)
	kind, behind := readsFile(line)
	if kind == "" {
		return lacking{}
	}
	name := m.missing()
	_, rest, _ := strings.Cut(m.text, noSuchFile)
	m.path = p.holder(f, m)
	l := lacking{kind: kind, name: name, in: m.path, angled: strings.HasPrefix(behind, "<")}
	end := 0
	for end < len(behind) && isWordByte(behind[end]) {
		end++
	}
	if !strings.HasPrefix(strings.TrimLeft(behind[end:], " \t"), "(") {
		// One with arguments, `#include OWN(x.h)`, stands for more than one name.
		l.macro = behind[:end]
	}
	// clang looks for the name without the signs at its ends that are no letters and no digits.
	if near := strings.TrimFunc(name, isSign); near != "" && rest == ", did you mean '"+near+"'?" && p.offered(program, m, near) {
		l.near = near
	}
	l.quoted = strings.HasPrefix(rest, " with <angled> include") && p.offered(program, m, name)
	return l
}

// holder returns the path of the file that holds the line of a mistake: a C file that a tool wrote may name
// another one with `#line`, and clang looks beside the C file all the same.
func (p *pages) holder(f mir.CFile, m cMistake) string {
	if part, read := p.page(f.Path, f.Shown); read {
		if _, found := renumbered(part, m.path, m.line); found {
			return f.Path
		}
	}
	if !filepath.IsAbs(m.path) {
		return filepath.Join(filepath.Dir(f.Path), m.path)
	}
	return m.path
}

// offered reports whether a message may tell a program to have a file read. One outside of the program may
// not be read, so it is not offered.
func (p *pages) offered(program mir.Program, m cMistake, name string) bool {
	within := !filepath.IsAbs(name) && !strings.Contains("/"+name+"/", "/../")
	return within || inTree(program, beside(m.path, name))
}

func isSign(r rune) bool {
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
}

// lineAt returns the line of a file that a mistake is about, with those that a backslash joins to it. The file
// is one of the program or lies in the folders of the system. For any other the line is empty.
func (p *pages) lineAt(program mir.Program, f mir.CFile, m cMistake, folders []string) string {
	path := m.path
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(f.Path), path)
	}
	text, number := "", m.line
	at, err := climbed(path)
	system := false
	for _, folder := range folders {
		system = system || err == nil && inFolder(at, folder)
	}
	if part, read := p.page(f.Path, f.Shown); read && path != f.Path {
		// A file that a tool wrote names the one it was made of.
		if line, found := renumbered(part, m.path, m.line); found {
			text, number = part.Text, line
		}
	}
	if text == "" && (system || inTree(program, path)) {
		if whole, err := host.ReadSource(path); err == nil {
			text = whole
		}
	}
	lines := strings.Split(text, "\n")
	if number < 1 || number > len(lines) {
		return ""
	}
	first := number - 1
	for first > 0 && strings.HasSuffix(strings.TrimRight(lines[first-1], " \t\r"), "\\") {
		first--
	}
	var whole strings.Builder
	for _, line := range lines[first : number-1] {
		whole.WriteString(strings.TrimSuffix(strings.TrimRight(line, " \t\r"), "\\"))
	}
	whole.WriteString(strings.TrimRight(lines[number-1], "\r"))
	return whole.String()
}

// readsFile takes a line of C apart that has clang read a file: the word of the directive, `include` or
// `embed`, and what stands behind it. A line that is not known, or in which only the word is found, counts as
// one that includes a header, with nothing behind it. The word is empty for a line that reads no file.
func readsFile(line string) (string, string) {
	var code strings.Builder // the line without its comments
	for rest := line; rest != ""; {
		before, comment, opens := strings.Cut(rest, "/*")
		if _, behind, closes := strings.Cut(before, "*/"); closes {
			// The comment starts on a line before this one.
			code.Reset()
			before = behind
		}
		code.WriteString(before)
		if !opens {
			break
		}
		_, rest, _ = strings.Cut(comment, "*/")
		code.WriteString(" ")
	}
	bare := strings.TrimLeft(strings.TrimPrefix(code.String(), "\ufeff"), " \t\f\v")
	rest, directive := strings.CutPrefix(bare, "#")
	if !directive {
		rest, directive = strings.CutPrefix(bare, "%:")
	}
	rest = strings.TrimLeft(rest, " \t\f\v")
	for _, word := range []string{"include_next", "include", "import", "embed"} {
		if behind, is := strings.CutPrefix(rest, word); is && directive && (behind == "" || !isWordByte(behind[0])) {
			if word != "embed" {
				word = "include"
			}
			return word, strings.TrimSpace(behind)
		}
	}
	if line == "" || !directive && strings.Contains(line, "include") && !strings.Contains(line, "_Pragma") {
		return "include", ""
	}
	return "", ""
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
func gaveUp(f mir.CFile, command string, said string) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.CFileRefused,
		Message:   "clang gave up on the C file `" + f.Shown + "`, and names no line of it",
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
	if inTree(program, path) {
		if part, read := p.page(path, shownAs(f, path)); read && m.line <= part.LineCount() {
			return word(part, m.line, m.column), false, true
		}
	}
	if part, read := p.page(f.Path, f.Shown); read {
		if line, found := renumbered(part, m.path, m.line); found {
			return word(part, line, m.column), false, true
		}
	}
	for _, from := range m.from {
		path, line, _ := placeOf(from)
		if !inTree(program, path) {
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

// renumbered returns the line of a C file that `#line` directives give another name and another number.
func renumbered(part source.File, path string, number int) (int, bool) {
	name, next := "", 0 // of the line that is looked at
	for line := 1; line <= part.LineCount(); line++ {
		if name == path && next == number {
			return line, true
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
			name, _, _ = strings.Cut(quoted, "\"")
		}
	}
	return 0, false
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
		Notes:     []string{"`" + f.Name + "` is a C file of the package `" + program.Packages[f.Pkg].Name + "`, and is compiled with it, as C17 with the extensions of GNU"},
	}
	if reached {
		d.Primary.Text = "clang refuses what is read from here"
		d.Notes = append(d.Notes, "the mistake is in line "+strconv.Itoa(m.line)+" of `"+m.path+"`")
	}
	if strings.Contains(m.text, "inline assembly is disabled") {
		return assembly(f, d)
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
	switch m.absent.kind {
	case "embed":
		return p.noFile(program, m, d)
	case "include":
		return p.noHeader(program, m, d, on)
	}
	return d
}

// noFile returns the message about a file that a line puts into the program as it is, `#embed "x"`, and
// that is not there.
func (p *pages) noFile(program mir.Program, m cMistake, d diag.Diagnostic) diag.Diagnostic {
	d.Message, d.Primary.Text = notFoundAs("file", m.absent)
	from := filepath.Base(m.absent.in)
	beside := beside(m.absent.in, m.absent.name)
	switch {
	case host.IsDirectory(beside) && inTree(program, beside):
		d.Notes = append(d.Notes, "`"+m.absent.name+"` is a folder, and only a file can be put into the program")
		d.Help = append(d.Help, "name a file of the folder")
		return d
	case host.Exists(beside) && inTree(program, beside) && !m.absent.angled && m.absent.macro == "":
		d.Primary.Text = "clang cannot open the file of this name"
		if _, err := host.ReadSource(beside); err != nil {
			d.Notes = append(d.Notes, "the file is there, and cannot be read: "+err.Error())
		}
		return d
	case host.Exists(beside) && inTree(program, beside):
		// clang would have found it but for the brackets, which may stand in a macro.
		d.Help = append(d.Help, "write the name in quotes, "+m.absent.written("embed", "\""+m.absent.name+"\"")+": between angle brackets clang does not look beside `"+from+"`")
		return d
	}
	d.Help = append(d.Help, "write the path from the folder of `"+from+"` on, and put the file there where the program does not have it yet")
	return d
}

// beside returns the path of a file that another one names, as clang opens it: a `..` in the name leads above
// the folder that really lies there, where the element before it is a link.
func beside(path string, name string) string {
	return filepath.Dir(path) + string(filepath.Separator) + name
}

// notFoundAs returns the message and the label for a file that is not there. what is the word for it.
func notFoundAs(what string, l lacking) (string, string) {
	if l.macro != "" {
		return "the " + what + " `" + l.name + "`, which `" + l.macro + "` stands for, was not found", "clang finds no file of the name that this stands for"
	}
	return "the " + what + " `" + l.name + "` was not found", "clang finds no file of this name"
}

// written returns the piece of C with which a line has another file read. A macro stands for the name alone.
func (l lacking) written(word string, name string) string {
	if l.macro != "" {
		return "`#define " + l.macro + " " + name + "`"
	}
	return "`#" + word + " " + name + "`"
}

// noHeader returns the message about a header that is not there.
func (p *pages) noHeader(program mir.Program, m cMistake, d diag.Diagnostic, on target.Target) diag.Diagnostic {
	header := m.absent.name
	d.Message, d.Primary.Text = notFoundAs("header", m.absent)
	switch {
	case m.absent.near != "" && m.absent.angled:
		d.Help = append(d.Help, "write "+m.absent.written("include", "<"+m.absent.near+">")+", which is there")
		return d
	case m.absent.near != "":
		d.Help = append(d.Help, "write "+m.absent.written("include", "\""+m.absent.near+"\"")+", which is there")
		return d
	case m.absent.quoted:
		d.Help = append(d.Help, "write the name in quotes, "+m.absent.written("include", "\""+header+"\"")+": the name of a file of the program stands in quotes, and that of a header of the system in angle brackets")
		return d
	}
	if inTree(program, m.absent.in) {
		if near := nearHeader(m.absent.in, header); near != "" {
			d.Help = append(d.Help, "write "+m.absent.written("include", "\""+near+"\"")+", which is there")
		}
	}
	switch {
	case on.Musl():
		d.Notes = append(d.Notes, "a static program is compiled with the headers of musl, and the others that this machine has belong to its glibc")
		d.Help = append(d.Help, "where the header belongs to a library, put the source of the library, with its headers, into the folder of the package")
	case on.WASI:
		d.Notes = append(d.Notes, "a module for "+on.Name+" is compiled with the headers of wasi-libc, and not with those of this machine")
		d.Help = append(d.Help, "where the header belongs to a library, put the source of the library, with its headers, into the folder of the package")
	default:
		d.Help = append(d.Help, installsHeader(header)...)
	}
	d.Help = append(d.Help, "where the header lies in a folder of its own, name the folder: `cb build --c-include=FOLDER`")
	return d
}

// nearHeader returns the header beside a C file whose name is close to one that was not found, or nothing.
func nearHeader(from string, header string) string {
	files, err := host.ListFiles(filepath.Dir(from))
	if err != nil {
		return ""
	}
	names := []string{}
	for _, f := range files {
		if strings.HasSuffix(f.Name, ".h") {
			names = append(names, f.Name)
		}
	}
	near, _ := load.Closest(header, names)
	return near
}

// assembly returns the message about assembly in a C file.
func assembly(f mir.CFile, d diag.Diagnostic) diag.Diagnostic {
	d.Code = diag.CFileOptions
	d.Message = "the C file `" + f.Shown + "` holds assembly"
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
		Message:   "the C file `" + f.Shown + "` holds an option for the linker",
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
		diags = append(diags, assembly(f, diag.Diagnostic{Unlocated: true}))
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
