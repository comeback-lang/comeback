package build

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/sha256"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
)

// A header that a program imports goes through clang in up to four steps.
//
// The first expands its includes and says which files were read for that: what holds for a C file holds for
// a header too (see readElsewhere). The text that comes of it says which macros there are, and it is the key
// under which the answer of the others is kept, together with the names that the program takes.
//
// The second writes out the macros among them that may stand for something else wherever they are read, with a mark in
// the place of such a word (see header.Expand). Most headers need none of it.
//
// The third is given a file that asks for each of the names in every way in which C could mean it, and
// refuses the lines that do not fit (see header.Ask).
//
// The last one makes LLVM IR of the lines that are left, with what a debugger wants to know. Nothing of it
// becomes a part of the program: what the functions of the header are called with is checked as if the
// program had declared them.

// maxAsked is the size, in bytes, that the kept answers may have together with the objects.
const maxAsked = maxObjects

// headerReader reads the headers of C that a program imports, as the options say.
type headerReader struct {
	opts Options
}

// Read reads the headers. clang is looked for only here, so only where a program imports one.
func (r headerReader) Read(root string, headers []load.Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
	opts := r.opts
	opts.Target = target.Or(opts.Target)
	t, diags := findTools(opts)
	if len(diags) > 0 {
		return []header.Made{}, file, diags
	}
	dir, err := host.MakeTempDir("cb-header-")
	if err != nil {
		return []header.Made{}, file, fileError("cannot create a directory for temporary files", err)
	}
	made := []header.Made{}
	for i, h := range headers {
		one, shown, wrong := readHeader(opts, t, root, h, file, dir, i)
		// One page shown after another: the places of a message are those in the file it came with.
		file = shown
		diags = append(diags, wrong...)
		made = append(made, one)
	}
	if err := host.RemoveAll(dir); err != nil && len(diags) == 0 {
		diags = fileError("cannot remove the temporary directory `"+dir+"`", err)
	}
	return made, file, diags
}

// readHeader has clang read one header, the one with a number among those of the program, and makes what the
// program gets of it.
//
// clang has declarations of its own for the functions of C that it knows, such as malloc and strlen, and puts their
// types in place of those that the header writes: `unsigned long` where it says `size_t`. So it reads the header
// without them. A header that is refused then may need them, as with `strlen("abc")` where C wants a constant, and is
// read again with them. Where it is refused once more, that is what the program is told: clang then knows in which
// header a function stands that nothing declares.
func readHeader(opts Options, t tools, root string, h load.Header, file source.File, dir string, number int) (header.Made, source.File, []diag.Diagnostic) {
	made, read, diags := readHeaderWith(opts, t, root, h, file, filepath.Join(dir, "h"+strconv.Itoa(number+1)), number, []string{"-fno-builtin"})
	refused := false
	for _, d := range diags {
		refused = refused || d.Code == diag.HeaderRefused
	}
	if !refused {
		return made, read, diags
	}
	return readHeaderWith(opts, t, root, h, file, filepath.Join(dir, "k"+strconv.Itoa(number+1)), number, []string{})
}

// readHeaderWith does the work of readHeader with some more flags for clang. base is the path of the files that it
// writes, without what tells them apart.
func readHeaderWith(opts Options, t tools, root string, h load.Header, file source.File, base string, number int, more []string) (header.Made, source.File, []diag.Diagnostic) {
	// A header may hold assembly in a function that the program does not take. A file that is compiled for
	// the program with the header in it is asked about that (see forbidden).
	opts.Assembly = true
	flags := joined(t.both, cFlags(opts, t.musl, root), more)
	program := mir.Program{Root: root}
	files := pages{file: file, asking: base + ".c", named: h.Written}
	f := mir.CFile{Name: filepath.Base(h.File), Shown: h.Shown, Path: h.File}
	fails := func(diags []diag.Diagnostic) (header.Made, source.File, []diag.Diagnostic) {
		return header.Made{}, files.file, atImport(h, diags)
	}
	include := "<" + h.Written + ">"
	if h.Own {
		if strings.ContainsAny(h.File, "\"\n") {
			return fails([]diag.Diagnostic{{
				Code:    diag.HeaderNotFound,
				Message: "the header `" + h.Written + "` cannot be read",
				Primary: diag.Label{Span: h.At, Text: "it lies below a folder with a sign in its name that C has no way to write"},
				Notes:   []string{"C writes the path of a header between two quotes, and none can stand in it: `" + visible(h.File) + "`"},
				Help:    []string{"give the folder another name"},
			}})
		}
		include = "\"" + h.File + "\""
	}
	if err := host.WriteFile(files.asking, "#include "+include+"\n"); err != nil {
		return fails(fileError("cannot write `"+files.asking+"`", err))
	}
	text, read, diags := files.expand(opts, t.clang, flags, program, f, base, "-dD")
	if len(diags) > 0 {
		return fails(diags)
	}
	scan := header.ReadText(text)
	before := contentsOf(read, files.asking)
	final := ""
	if before.setAside {
		final, _, diags = files.expand(opts, t.clang, flags, program, f, base, "-dM")
		if len(diags) > 0 {
			return fails(diags)
		}
		scan = scan.WithMacros(final)
	}
	written := []string{}
	for _, use := range h.Uses {
		if !use.ForC {
			written = append(written, use.Name)
		}
	}
	names := header.Named(written, h.ForC, scan)
	label := "cb_h" + strconv.Itoa(number+1)
	if len(names) == 0 {
		return header.Write(names, "", map[int]bool{}, scan, label), files.file, diags
	}
	kept, diags := keptObjects()
	if len(diags) > 0 {
		return fails(diags)
	}
	key := ""
	if identity, known := t.clang.Identity(joined(flags, []string{"-c"}), "cpp-output"); known && kept.dir != "" && before.digest != "" {
		// The place of the asking file is another in every build. The text alone does not tell two headers apart:
		// clang leaves out of it some of the pragmas that change what the later runs find, such as `GCC poison`.
		key = sha256.Sum(objectText("header 13 "+strings.Join(h.ByHand, " ")+" ", identity, flags, header.Ask(include, names, []string{}, map[int]bool{})+before.digest+strings.ReplaceAll(strings.ReplaceAll(text+final, base, "cb:h"), inMarkers(base), "cb:h")))
	} else {
		kept = objects{}
	}
	if whole, found := kept.find(key); found {
		lines, ir := unpacked(whole)
		return withInclude(header.Write(names, ir, listedLines(lines), scan.WithChanges(lines), label), include), files.file, diags
	}
	if asking := header.Expand(include, names, scan); asking != "" {
		written, wrong, diags := files.writeOut(opts, t, flags, program, f, asking, base)
		if len(diags) > 0 {
			return fails(diags)
		}
		scan = scan.WithExpanded(names, written, wrong)
	}
	refused := header.NotAsked(names, scan)
	placed := []string{}
	wrong, diags := files.askFor(opts, t, flags, program, f, header.Ask(include, names, placed, refused), names, placed, refused, base)
	if len(diags) > 0 {
		return fails(diags)
	}
	alone := func(out host.Output) (header.Made, source.File, []diag.Diagnostic) {
		// The header is refused by itself, so it is shown without the lines that ask for something.
		if err := host.WriteFile(files.asking, header.Alone(include)); err != nil {
			return fails(fileError("cannot write `"+files.asking+"`", err))
		}
		asked := joined(flags, []string{"-fsyntax-only", files.asking})
		return fails(files.refusedBy(opts, t.clang, flags, program, f, asked, out, base))
	}
	if wrong {
		return alone(host.Output{Code: 1})
	}
	asked := joined(flags, []string{"-v", "-g", "-S", "-emit-llvm", "-Xclang", "-disable-llvm-passes"}, listing(base+".r"), []string{"-o", base + ".ll", files.asking})
	ir := ""
	for again := true; again; {
		if err := host.WriteFile(files.asking, header.Ask(include, names, placed, refused)); err != nil {
			return fails(fileError("cannot write `"+files.asking+"`", err))
		}
		out, err := host.RunWithout(takenAway, t.clang.Path, asked)
		if err != nil {
			return fails(clangFailed(opts, t.clang, asked, out, err, "", program))
		}
		if host.Exists(base + ".r") {
			if _, found := files.readElsewhere(opts, program, f, out.Stderr, base+".r", false); len(found) > 0 {
				return fails(found)
			}
		} else {
			out.Stderr = "" // it may show a piece of any file
		}
		if out.Code == 0 {
			if ir, err = host.ReadFile(base + ".ll"); err != nil {
				return fails(fileError("cannot read `"+base+".ll`", err))
			}
			// The IR does not say of how many bytes the place of a struct is a multiple. Which ones the program
			// gets is known only now, so that is asked in a second run.
			again = len(placed) == 0
			if again {
				placed = header.Placed(names, ir, refused, scan, label)
				again = len(placed) > 0
			}
			continue
		}
		// clang refuses a function of the C library that nothing declares once, where it first stands, and
		// takes it for declared behind that. Without that line it refuses the next one.
		before := len(refused)
		wrong, diags := files.askFor(opts, t, flags, program, f, header.Ask(include, names, placed, refused), names, placed, refused, base)
		if len(diags) > 0 {
			return fails(diags)
		}
		if wrong || len(refused) == before {
			// What clang said may be about code that it makes for a function of the header.
			return alone(out)
		}
	}
	if scan.AsksNever() {
		if scan, diags = files.askNever(opts, t, flags, program, f, include, scan, header.Nevers(names, h.ByHand, ir, refused, scan, label), base); len(diags) > 0 {
			return fails(diags)
		}
	}
	if key != "" && contentsOf(read, files.asking) == before {
		// No file was changed between the runs, each of which reads the header again.
		kept.keep(key, packed(writtenLines(refused)+scan.Changes(), ir), maxAsked)
	}
	return withInclude(header.Write(names, ir, refused, scan, label), include), files.file, diags
}

// contents is what the files say that clang read for a header.
type contents struct {
	digest   string // of the name and the text of each, and empty where one cannot be read
	changed  string // when each was last changed
	setAside bool   // one may set a macro aside with `#pragma push_macro` and take it back
}

// contentsOf reads the files that clang read for a header. All of them count: the text that clang writes leaves out
// some of what a pragma says, which any other file may put together with a macro, and each later run of clang reads
// the files again. Where clang sets a macro aside and takes it back, that text does not show it either.
func contentsOf(paths []string, asking string) contents {
	var texts, times strings.Builder
	c := contents{}
	for _, path := range paths {
		if path == asking {
			continue
		}
		text, err := host.ReadSource(path)
		file, wrong := host.FileAt(path)
		if err != nil || wrong != nil {
			return c
		}
		c.setAside = c.setAside || strings.Contains(text, "pop_macro")
		texts.WriteString(strconv.Quote(path) + " " + strconv.Itoa(len(text)) + "\n" + text)
		times.WriteString(strconv.FormatInt(file.Changed, 10) + "\n")
	}
	c.digest, c.changed = sha256.Sum(texts.String()), times.String()
	return c
}

// inMarkers returns a path as clang writes it between the quotes of a line marker: a byte outside of ASCII as a
// number.
func inMarkers(path string) string {
	var out strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] < 0x80 {
			out.WriteByte(path[i])
			continue
		}
		out.WriteString("\\" + strconv.FormatInt(int64(path[i]), 8))
	}
	return out.String()
}

// withInclude puts the line that includes the header in front of the functions of C that cb wrote for it, and keeps
// it for those that it writes later.
func withInclude(made header.Made, include string) header.Made {
	made.Include = "#include " + include + "\n" + header.End + "\n"
	if made.C != "" {
		made.C = made.Include + made.C
	}
	return made
}

// atUses gives each message about a declaration that cb wrote for a header the place where the program first
// writes that name of the header: nobody can change the declaration. It stands beside that place.
func atUses(prog load.Program, diags []diag.Diagnostic) []diag.Diagnostic {
	placed := []diag.Diagnostic{}
	for _, d := range diags {
		p := -1
		if !d.Unlocated {
			p = prog.PackageOf(prog.File.Index(d.Primary.Span.Start))
		}
		if p < 0 || prog.Packages[p].Header == "" || len(prog.Packages[p].Uses) == 0 {
			placed = append(placed, d)
			continue
		}
		related := []diag.Label{{Span: d.Primary.Span, Text: d.Primary.Text}}
		d.Primary = diag.Label{Span: firstUse(prog, p, d.Primary.Span), Text: "this is taken from the header `" + prog.Packages[p].Header + "`"}
		related = append(related, d.Related...)
		d.Related = related
		d.Fixes = []diag.Fix{}
		placed = append(placed, d)
	}
	return placed
}

// firstUse returns the place where the program first writes the name that a line of the file with the
// declarations of a header declares, or the first that it writes of the header.
func firstUse(prog load.Program, p int, span source.Span) source.Span {
	part := prog.File.Parts()[prog.File.Index(span.Start)]
	line := part.Line(part.LineOf(span.Start - part.Start))
	words := strings.FieldsFunc(line, func(r rune) bool { return r < 0x80 && !isWordByte(byte(r)) })
	for _, word := range words {
		for _, use := range prog.Packages[p].Uses {
			if use.Name == word {
				return use.Span
			}
		}
	}
	return prog.Packages[p].Uses[0].Span
}

// declaredAtUses gives each function of a header the place where the program first writes it, for what is
// found out about it later, as by the linker. It also keeps which of them have a body that no file has for others,
// and what a function of C is written with that calls one of them.
func declaredAtUses(prog load.Program, program mir.Program) {
	for i, p := range prog.Packages {
		if p.Header == "" {
			continue
		}
		program.Packages[i].FromC = mir.CFile{Pkg: int32(i), Name: "cb:" + p.Header + ".c", Shown: p.File.Shown, Path: p.File.Path, Text: p.Of.Include}
		program.Packages[i].Spelled, program.Packages[i].Through = inC(p.Of.Spelled), inC(p.Of.Through)
	}
	for i, f := range program.Funcs {
		if f.Extern == "" || int(f.Pkg) >= len(prog.Packages) {
			continue
		}
		for at, p := range prog.Packages {
			// The program may declare a function itself that such a header holds.
			if p.Header != "" && int32(at) != f.Pkg && p.Of.Scan.Body(f.Extern) == header.Whole {
				program.Packages[at].Whole = append(program.Packages[at].Whole, f.Extern)
			}
		}
		p := prog.Packages[f.Pkg]
		if p.Header != "" && len(p.Uses) > 0 && !f.Made {
			program.Funcs[i].Span = firstUse(prog, int(f.Pkg), f.Span)
		}
		if p.Header == "" {
			continue
		}
		switch p.Of.Scan.Body(f.Extern) {
		case header.Inline:
			program.Packages[f.Pkg].Inline = append(program.Packages[f.Pkg].Inline, f.Extern)
		case header.Whole:
			program.Packages[f.Pkg].Whole = append(program.Packages[f.Pkg].Whole, f.Extern)
		}
	}
}

// inC hands on how C writes what a header declares.
func inC(names []header.Spelled) []mir.Spelled {
	list := []mir.Spelled{}
	for _, n := range names {
		list = append(list, mir.Spelled{Name: n.Name, C: n.C, Of: n.Of})
	}
	return list
}

// declaredHere says what stands at the place of a function of C.
func declaredHere(program mir.Program, f mir.Func) string {
	if header := program.Packages[f.Pkg].Header; header != "" {
		return "taken from the header `" + header + "` here"
	}
	return "declared here"
}

// listing returns the arguments with which clang writes the list of what it reads to a file beside its
// other work.
func listing(path string) []string {
	return []string{"-Xclang", "-dependency-file", "-Xclang", path, "-Xclang", "-MT", "-Xclang", "x", "-Xclang", "-sys-header-deps"}
}

// writeOut returns what clang writes for a file with macros of the header, whose text is given, and what it refuses in
// each line of that. It goes on behind such a line (see header.Expand).
func (p *pages) writeOut(opts Options, t tools, flags []string, program mir.Program, f mir.CFile, text string, base string) (string, map[int]string, []diag.Diagnostic) {
	wrong := map[int]string{}
	if err := host.WriteFile(p.asking, text); err != nil {
		return "", wrong, fileError("cannot write `"+p.asking+"`", err)
	}
	list := base + ".w"
	asked := joined(flags, []string{"-E", "-v", "-fno-caret-diagnostics", "-ferror-limit=0"}, listing(list), []string{"-o", "-", p.asking})
	out, err := host.RunWithout(takenAway, t.clang.Path, asked)
	if err != nil {
		return "", wrong, clangFailed(opts, t.clang, asked, out, err, "", program)
	}
	if host.Exists(list) {
		if _, found := p.readElsewhere(opts, program, f, out.Stderr, list, false); len(found) > 0 {
			return "", wrong, found
		}
	}
	for _, m := range mistakes(behindFolders(out.Stderr)) {
		if !m.note && m.path == p.asking {
			wrong[m.line] += m.text + "\n"
		}
	}
	return out.Stdout, wrong, []diag.Diagnostic{}
}

// askFor has clang look at the asking file, whose text is given, and adds the lines that it refuses to refused.
// The first result says that it refuses something else, which is the header itself.
func (p *pages) askFor(opts Options, t tools, flags []string, program mir.Program, f mir.CFile, text string, names []header.Name, placed []string, refused map[int]bool, base string) (bool, []diag.Diagnostic) {
	if err := host.WriteFile(p.asking, text); err != nil {
		return false, fileError("cannot write `"+p.asking+"`", err)
	}
	list := base + ".q"
	asked := joined(flags, []string{"-v", "-fsyntax-only", "-fno-caret-diagnostics", "-ferror-limit=0"}, listing(list), []string{p.asking})
	out, err := host.RunWithout(takenAway, t.clang.Path, asked)
	if err != nil {
		return false, clangFailed(opts, t.clang, asked, out, err, "", program)
	}
	if host.Exists(list) {
		if _, found := p.readElsewhere(opts, program, f, out.Stderr, list, false); len(found) > 0 {
			return false, found
		}
	}
	other := false
	for _, m := range mistakes(behindFolders(out.Stderr)) {
		switch {
		case m.note:
		case m.path == p.asking && header.Asks(names, placed, m.line):
			refused[m.line] = true
		default:
			other = true
		}
	}
	return other, []diag.Diagnostic{}
}

// askNever has clang say which of the pointers that a program gets of a header lead to a function that never returns.
func (p *pages) askNever(opts Options, t tools, flags []string, program mir.Program, f mir.CFile, include string, scan header.Scan, list []header.NeverGiven, base string) (header.Scan, []diag.Diagnostic) {
	text, first := header.AskNever(include, list)
	if err := host.WriteFile(p.asking, text); err != nil {
		return scan, fileError("cannot write `"+p.asking+"`", err)
	}
	asked := joined(flags, []string{"-v", "-fsyntax-only", "-fno-caret-diagnostics", "-ferror-limit=0"}, listing(base+".n"), []string{p.asking})
	out, err := host.RunWithout(takenAway, t.clang.Path, asked)
	if err != nil {
		return scan, clangFailed(opts, t.clang, asked, out, err, "", program)
	}
	if host.Exists(base + ".n") {
		if _, found := p.readElsewhere(opts, program, f, out.Stderr, base+".n", false); len(found) > 0 {
			return scan, found
		}
	}
	answers := map[int]string{}
	for _, m := range mistakes(behindFolders(out.Stderr)) {
		if !m.note && m.path == p.asking && m.line >= first {
			answers[m.line-first] = m.text
		}
	}
	return scan.WithNever(list, answers), []diag.Diagnostic{}
}

// writtenLines writes numbers of lines as one text, and listedLines reads it.
func writtenLines(lines map[int]bool) string {
	numbers := []int{}
	for line := range lines {
		numbers = append(numbers, line)
	}
	sort.Ints(numbers)
	text := ""
	for _, n := range numbers {
		text += strconv.Itoa(n) + " "
	}
	return text
}

func listedLines(text string) map[int]bool {
	lines := map[int]bool{}
	for _, word := range strings.Fields(text) {
		if n, err := strconv.Atoi(word); err == nil {
			lines[n] = true
		}
	}
	return lines
}

// atImport gives the messages about a header the place where the program imports it, unless they show a
// file of the program, and the codes of a header.
func atImport(h load.Header, diags []diag.Diagnostic) []diag.Diagnostic {
	placed := []diag.Diagnostic{}
	for _, d := range diags {
		missing := d.Code == diag.CFileRefused && d.Message == "the header `"+h.Written+"` was not found"
		switch {
		case missing && !h.Own:
			d.Code = diag.HeaderNotFound
			d.Primary.Text = "neither the folder of the package nor clang has a header of this name"
			d.Unlocated = true
			notes := []string{}
			for i := 1; i < len(d.Notes); i++ {
				notes = append(notes, d.Notes[i])
			}
			d.Notes = notes
			if near := nearHeader(h.File, filepath.Base(h.Written)); near != "" {
				near = strings.TrimSuffix(h.Written, filepath.Base(h.Written)) + near
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: h.At, Replacement: strconv.Quote(near), Text: "import `" + near + "`, which is there"}}
			}
		case d.Code == diag.CFileRefused:
			d.Code = diag.HeaderRefused
		}
		if d.Unlocated && (d.Code == diag.HeaderNotFound || d.Code == diag.HeaderRefused || d.Code == diag.CFileReads) {
			d.Unlocated = false
			if d.Primary.Text == "" {
				d.Primary.Text = "this imports it"
			}
			d.Primary.Span = h.At
		} else if d.Code == diag.HeaderRefused || d.Code == diag.CFileReads {
			d.Related = append(d.Related, diag.Label{Span: h.At, Text: "imported here"})
		}
		placed = append(placed, d)
	}
	return placed
}
