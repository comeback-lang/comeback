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
// The second makes LLVM IR of that very text, and no file is read any more. What the file defines
// stands in the IR, and so does whatever a C file may not do to a program (see readIR). The passes of
// clang are left out, so that they run once, in the third step, which makes the object.

// cObject is what clang made of a C file.
type cObject struct {
	file    mir.CFile
	path    string // the object file
	symbols []cSymbol
}

// takenAway has the environment variables that would have clang read or write files that no one named
// on the command line of cb.
var takenAway = []string{"CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "OBJC_INCLUDE_PATH", "DEPENDENCIES_OUTPUT", "SUNPRO_DEPENDENCIES"}

// cFlags returns the arguments with which clang reads a C file. A program is the same whenever and in
// whatever folder it is built, so the date is not in it and neither is the folder.
func cFlags(opts Options, musl toolchain.Musl, root string) []string {
	args := []string{"-std=gnu17", "-w", "-fno-color-diagnostics", "-fno-autolink", "-fno-diagnostics-show-option",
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
	for _, folder := range opts.Includes {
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
		if err != nil || out.Code != 0 {
			diags = append(diags, files.refused(opts, clang, flags, program, f, asked, out, err)...)
			continue
		}
		if found := files.readElsewhere(opts, program, f, out.Stderr, base+".d"); len(found) > 0 {
			diags = append(diags, found...)
			continue
		}
		text, err := host.ReadFile(base + ".i")
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+base+".i`", err)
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
			object.symbols = unlisted(listed)
			made = append(made, object)
			continue
		}
		asked = joined(flags, []string{"-Xclang", "-disable-llvm-passes", "-S", "-emit-llvm", "-o", base + ".ll", base + ".i"})
		out, err = host.RunWithout(takenAway, clang.Path, asked)
		if err != nil || out.Code != 0 {
			diags = append(diags, files.refused(opts, clang, flags, program, f, asked, out, err)...)
			continue
		}
		ir, err := host.ReadFile(base + ".ll")
		if err != nil {
			return []cObject{}, files.file, fileError("cannot read `"+base+".ll`", err)
		}
		read := readIR(ir)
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
			return []cObject{}, files.file, clangFailed(opts, clang, asked, out, err, "", program.Libraries)
		}
		object.symbols = read.symbols
		if code, err := host.ReadFile(object.path); err == nil && kept.dir != "" {
			kept.keep(key, packed(listed(read.symbols), code), maxObjects)
		}
		made = append(made, object)
	}
	return made, files.file, diags
}

// cKey returns the name under which the object is kept that clang makes of a text of C with its includes
// and its macros expanded.
func cKey(identity string, args []string, text string) string {
	return sha256.Sum(objectText("C ", identity, args, text))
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

// shownBelow returns a path as shownAs does where it was written from the C file on, and else as it is.
func shownBelow(f mir.CFile, path string) string {
	if strings.HasPrefix(path, filepath.Dir(f.Path)+string(filepath.Separator)) {
		return shownAs(f, path)
	}
	return path
}

// inTree reports whether a path leads to a file of the tree of the program, every link followed.
func inTree(program mir.Program, path string) bool {
	root, err := host.RealPath(program.Root)
	if err != nil {
		return false
	}
	real, err := host.RealPath(path)
	return err == nil && strings.HasPrefix(real, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

// inFolder reports whether a path that clang gave names a file below a folder of the system. A file
// that is reached through such a folder is the system's, also where a link leads out of it, and one
// that is reached by climbing out of it is not.
func inFolder(path string, folder string) bool {
	rest, below := strings.CutPrefix(path, strings.TrimSuffix(folder, "/")+"/")
	if !below {
		return false
	}
	depth := 0
	for _, element := range strings.Split(rest, "/") {
		switch element {
		case "..":
			depth--
		case ".", "":
		default:
			depth++
		}
		if depth < 0 {
			return false
		}
	}
	return true
}

// systemFolders returns the folders in which clang says that it looks for headers.
func systemFolders(said string) []string {
	folders := []string{}
	inList := false
	for _, line := range strings.Split(said, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "#include "):
			inList = true
		case strings.HasPrefix(line, "End of search list"):
			inList = false
		case inList && strings.HasPrefix(line, " "):
			folder := strings.TrimSuffix(strings.TrimSpace(line), " (framework directory)")
			folders = append(folders, folder)
			if own, is := strings.CutSuffix(folder, "/include"); is && strings.HasSuffix(filepath.Dir(own), "/clang") {
				// The folder of clang itself, where the lists of its sanitizers lie as well.
				folders = append(folders, own)
			}
		}
	}
	return folders
}

// filesRead returns the files that a rule for make names behind its colon, as clang writes it: a space
// in a name stands behind a backslash, and a dollar sign is doubled.
func filesRead(rule string) []string {
	_, rest, _ := strings.Cut(rule, ":")
	files := []string{}
	name := ""
	for i := 0; i < len(rest); i++ {
		b := rest[i]
		next := byte(0)
		if i+1 < len(rest) {
			next = rest[i+1]
		}
		switch {
		case b == '\\' && (next == ' ' || next == '#' || next == '\\'):
			name += string(rune(next))
			i++
		case b == '\\' && (next == '\n' || next == '\r'):
		case b == '$' && next == '$':
			name += "$"
			i++
		case b == ' ' || b == '\n' || b == '\r' || b == '\t':
			if name != "" {
				files = append(files, name)
			}
			name = ""
		default:
			name += rest[i : i+1]
		}
	}
	if name != "" {
		files = append(files, name)
	}
	return files
}

// readElsewhere reports each file that a C file reads and that belongs neither to the program nor to
// the system. A package comes from anyone, and could put any file of the machine that builds it into
// the program. said is what clang wrote, and rule the file with the list of what it read.
func (p *pages) readElsewhere(opts Options, program mir.Program, f mir.CFile, said string, rule string) []diag.Diagnostic {
	text, err := host.ReadFile(rule)
	if err != nil {
		return fileError("cannot read `"+rule+"`", err)
	}
	folders := joined(systemFolders(said), opts.Includes)
	own, others := []string{}, []string{}
	for _, path := range filesRead(text) {
		system := false
		for _, folder := range folders {
			system = system || inFolder(path, folder)
		}
		switch {
		case system:
		case inTree(program, path):
			own = append(own, path)
		default:
			others = append(others, path)
		}
	}
	diags := []diag.Diagnostic{}
	for _, path := range others {
		d := diag.Diagnostic{
			Code:    diag.CFileReads,
			Message: "the C file `" + f.Shown + "` reads `" + filepath.Clean(shownBelow(f, path)) + "`, which is no file of the program",
			Notes:   []string{onlyOwn},
			Help:    []string{"copy the file to the program; or, where it is a header of a library, name its folder when you build: `cb build --c-include=FOLDER`"},
		}
		span, found := p.included(f, own, path)
		d.Primary = diag.Label{Span: span, Text: "read from here"}
		d.Unlocated = !found
		diags = append(diags, d)
	}
	return diags
}

// onlyOwn says which files a C file may read: those below the folder of `cb.mod`, or that of the package
// for a program without one.
const onlyOwn = "a C file reads the files of its program and the headers of the system, and no others: a package may come from anyone, and could put any file of the machine that builds it into the program"

// included finds the line of a file of the program that has another file read.
func (p *pages) included(f mir.CFile, own []string, path string) (source.Span, bool) {
	for _, from := range own {
		text, err := host.ReadSource(from)
		if err != nil {
			continue
		}
		at := 0
		for _, line := range strings.Split(text, "\n") {
			start := at
			at += len(line) + 1
			word := strings.TrimLeft(line, " \t")
			rest, directive := strings.CutPrefix(word, "#")
			if !directive {
				continue
			}
			rest = strings.TrimLeft(rest, " \t")
			if !strings.HasPrefix(rest, "include") && !strings.HasPrefix(rest, "embed") && !strings.HasPrefix(rest, "import") {
				continue
			}
			open := strings.IndexAny(line, "\"<")
			if open < 0 {
				continue
			}
			length := strings.IndexAny(line[open+1:], "\">")
			if length < 0 {
				continue
			}
			written := line[open+1 : open+1+length]
			if written != path && filepath.Join(filepath.Dir(from), written) != filepath.Clean(path) && !strings.HasSuffix(path, "/"+written) {
				continue
			}
			if part, read := p.page(from, shownAs(f, from)); read {
				return source.Span{Start: part.Start + start + open, End: part.Start + start + open + length + 2}, true
			}
		}
	}
	return source.Span{}, false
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
// what failed may have been the text with its macros expanded, where the places are others.
func (p *pages) refused(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, asked []string, out host.Output, err error) []diag.Diagnostic {
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program.Libraries)
	}
	if missing := missingForWASI(opts, clang); len(missing) > 0 {
		return missing
	}
	again, err := host.RunWithout(takenAway, clang.Path, joined(flags, []string{"-fsyntax-only", "-fno-caret-diagnostics", f.Path}))
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program.Libraries)
	}
	diags := []diag.Diagnostic{}
	reached := map[source.Span]bool{}
	follows := false
	for _, m := range mistakes(again.Stderr) {
		if m.note {
			if len(diags) == 0 || follows {
				continue
			}
			last := &diags[len(diags)-1]
			if span, _, in := p.place(program, f, m); in && len(last.Related) < 3 {
				last.Related = append(last.Related, diag.Label{Span: span, Text: ticked(m.text)})
			}
			continue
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
		return clangFailed(opts, clang, asked, out, err, "", program.Libraries)
	}
	return diags
}

// place returns where in the files of the program a mistake is. One in a header of the system is
// shown where the program includes that, which the second result says.
func (p *pages) place(program mir.Program, f mir.CFile, m cMistake) (source.Span, bool, bool) {
	if inTree(program, m.path) {
		if part, read := p.page(m.path, shownAs(f, m.path)); read {
			return word(part, m.line, m.column), false, true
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

// word returns the word, the name of a header, or else the one character at a place that clang names.
func word(part source.File, line int, column int) source.Span {
	start := part.LineStart(line) + column - 1
	text := part.Line(line)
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
	out := ""
	open := false
	for i := 0; i < len(text); i++ {
		if text[i] != '\'' {
			out += text[i : i+1]
			continue
		}
		letters := i > 0 && i+1 < len(text) && isWordByte(text[i-1]) && isWordByte(text[i+1])
		if letters && !open {
			out += "'"
			continue
		}
		open = !open
		out += "`"
	}
	return out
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
	if header, _, missing := strings.Cut(strings.TrimPrefix(m.text, "'"), "' file not found"); missing {
		d.Message = "the header `" + header + "` was not found"
		d.Primary.Text = "clang finds no file of this name"
		if strings.HasSuffix(m.text, "file not found") {
			if near := nearHeader(m.path, header); near != "" {
				d.Help = append(d.Help, "write `#include \""+near+"\"`, which is there")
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
		} else {
			d.Help = append(d.Help, "write the name in quotes, `#include \""+header+"\"`: the name of a file of the program stands in quotes, and that of a header of the system in angle brackets")
		}
	}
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
	for at := strings.Index(text, "#pragma"); at >= 0; {
		line, rest, _ := strings.Cut(text[at:], "\n")
		words := strings.Fields(strings.ReplaceAll(line, "(", " "))
		if len(words) > 1 && (words[1] == "comment" || words[1] == "detect_mismatch") {
			return true
		}
		next := strings.Index(rest, "#pragma")
		if next < 0 {
			return false
		}
		at += len(line) + 1 + next
	}
	return false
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
