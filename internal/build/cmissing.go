package build

import (
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
)

// This file tells of a file that a C file has clang read, and that is not there.
//
// clang gives no list of what it read where it misses a file, and what it says then may hold a piece of a
// file from elsewhere. So none of that is shown. clang is run once more, and told to go on behind such a
// line. It then gives the list, in which the file that is not there has the name that C gives it. What is told
// comes from that list and from the files that it names, which cb reads itself. It never comes from
// another run than the list: a C file can tell two runs of clang apart, and have each read other files.

// directive is a line of C that has clang read a file, or that says what a macro stands for.
type directive struct {
	path   string // of the file that the line stands in
	line   int    // its number, where it starts
	from   int    // where the line starts in the file, in bytes
	to     int    // where it ends, with the lines that a backslash joins to it
	kind   string // `include`, `embed` or `define`
	behind string // what stands behind that word, without the comments
}

// directives returns those lines of a C file. path is that of the file.
func directives(path string, text string) []directive {
	found := []directive{}
	var bare strings.Builder // the line that is looked at, without its comments
	number, first, start := 1, 1, 0
	begun := false    // the line has something but spaces and comments
	rest := false     // the rest of the line is a comment
	closes := byte(0) // ends the text or the name that is looked at
	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == '\n' {
			if d, is := directiveOf(bare.String()); is {
				d.path, d.line, d.from, d.to = path, first, start, i
				found = append(found, d)
			}
			bare.Reset()
			number++
			begun, rest, closes = false, false, 0
			continue
		}
		if length := joinedBy(text[i:]); length > 0 {
			number++
			i += length - 1
			continue
		}
		b := text[i]
		switch {
		case rest:
			continue
		case closes != 0:
			if b == closes {
				closes = 0
			} else if b == '\\' && i+1 < len(text) && text[i+1] != '\n' && !strings.HasPrefix(strings.TrimLeft(bare.String(), blanks), "#") {
				// In a directive a backslash belongs to the name of the file, and elsewhere it stands before a
				// quote that ends nothing.
				i++
			}
		case strings.HasPrefix(text[i:], "//"):
			rest = true
			continue
		case strings.HasPrefix(text[i:], "/*"):
			length := len(text) - i
			if end := strings.Index(text[i+2:], "*/"); end >= 0 {
				length = end + 4
			}
			number += strings.Count(text[i:i+length], "\n")
			i += length - 1
			bare.WriteByte(' ')
			continue
		case b == '"' || b == '\'':
			closes = b
		case b == '<':
			if d, is := directiveOf(bare.String()); is && d.kind != "define" && d.behind == "" {
				closes = '>'
			}
		}
		if !begun && strings.IndexByte(blanks, b) < 0 {
			begun, first, start = true, number, i
		}
		bare.WriteByte(b)
	}
	return found
}

// blanks are the bytes that C takes for a space inside of a line.
const blanks = " \t\f\v\r"

// joinedBy returns the length of a backslash with the end of the line behind it, which joins the next line to
// this one, or 0 where a text starts with something else.
func joinedBy(text string) int {
	behind, is := strings.CutPrefix(text, "\\")
	if !is {
		return 0
	}
	behind = strings.TrimLeft(behind, blanks)
	if !strings.HasPrefix(behind, "\n") {
		return 0
	}
	return len(text) - len(behind) + 1
}

// directiveOf takes a line apart whose comments are taken out.
func directiveOf(line string) (directive, bool) {
	line = strings.TrimLeft(strings.TrimPrefix(line, "\ufeff"), blanks)
	rest, is := strings.CutPrefix(line, "#")
	if !is {
		rest, is = strings.CutPrefix(line, "%:")
	}
	if !is {
		return directive{}, false
	}
	rest = strings.TrimLeft(rest, blanks)
	for _, word := range []string{"include_next", "include", "import", "embed", "define"} {
		behind, is := strings.CutPrefix(rest, word)
		if !is || behind != "" && isWordByte(behind[0]) {
			continue
		}
		if word != "embed" && word != "define" {
			word = "include"
		}
		return directive{kind: word, behind: strings.Trim(behind, blanks)}, true
	}
	return directive{}, false
}

// nameIn returns the name of a file with which a piece of C starts, in quotes or between angle brackets, and
// whether it stands between those.
func nameIn(text string) (string, bool) {
	ends := ""
	switch {
	case strings.HasPrefix(text, "\""):
		ends = "\""
	case strings.HasPrefix(text, "<"):
		ends = ">"
	default:
		return "", false
	}
	name, _, closed := strings.Cut(text[1:], ends)
	if !closed {
		return "", false
	}
	return name, ends == ">"
}

// macroIn returns the macro with which a piece of C starts. One with arguments, `OWN(x.h)`, stands for more
// than one name, and is none here.
func macroIn(text string) string {
	end := 0
	for end < len(text) && isWordByte(text[end]) {
		end++
	}
	if strings.HasPrefix(strings.TrimLeft(text[end:], blanks), "(") {
		return ""
	}
	return text[:end]
}

// asListed returns the name of a file as clang writes it in its list: with a `/` for each backslash, and
// without a `./` at the start, which some of the names there have all the same.
func asListed(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	for len(name) > 2 && strings.HasPrefix(name, "./") {
		name = strings.TrimLeft(name[2:], "/")
	}
	return name
}

// lacking is a file that a line of C has clang read, and that is not there.
type lacking struct {
	line   directive // the one that has it read
	found  bool      // whether that is known: macros may put the name together
	name   string    // as it is written in C
	macro  string    // the macro that stands for it, where the line has one in its place
	angled bool      // it stands between angle brackets, as far as that is known
}

// asking returns the line that asks for a file which is not there. name is what asListed returns for it.
func asking(lines []directive, name string) lacking {
	means := map[string]string{} // the macros that stand for it, with what they stand for
	for _, d := range lines {
		macro := macroIn(d.behind)
		if d.kind != "define" || macro == "" {
			continue
		}
		text := strings.TrimLeft(d.behind[len(macro):], blanks)
		if written, _ := nameIn(text); written != "" && asListed(written) == name {
			means[macro] = text
		}
	}
	there, put := lacking{name: name}, []directive{}
	for _, d := range lines {
		if d.kind == "define" {
			continue
		}
		text, macro := d.behind, macroIn(d.behind)
		if means[macro] != "" {
			text = means[macro]
		}
		written, angled := nameIn(text)
		if written == "" {
			put = append(put, d)
			continue
		}
		if asListed(written) != name {
			continue
		}
		l := lacking{line: d, found: true, name: written, macro: macro, angled: angled}
		if angled || !host.Exists(beside(d.path, written)) {
			return l
		}
		// Another line asks for a file of this name that is there, unless it cannot be read.
		if !there.found {
			there = l
		}
	}
	if !there.found && len(put) == 1 {
		return lacking{line: put[0], found: true, name: name, macro: macroIn(put[0].behind)}
	}
	return there
}

// reaching returns the line of a file of the program from which clang came to a header of the system, as far
// as the names in the lines tell.
func reaching(program mir.Program, lines []directive, path string) (directive, bool) {
	looked := map[string]bool{path: true}
	for wanted := []string{path}; len(wanted) > 0; {
		above := []string{}
		for _, d := range lines {
			written, _ := nameIn(d.behind)
			if d.kind != "include" || written == "" {
				continue
			}
			for _, to := range wanted {
				if to != written && !strings.HasSuffix(to, "/"+written) {
					continue
				}
				if inTree(program, d.path) {
					return d, true
				}
				if !looked[d.path] {
					looked[d.path] = true
					above = append(above, d.path)
				}
			}
		}
		wanted = above
	}
	return directive{}, false
}

// at returns where a line is in what messages show: the name in it, or else the whole line.
func (p *pages) at(f mir.CFile, d directive) (source.Span, bool) {
	part, read := p.page(d.path, shownAs(f, d.path))
	if !read || d.to > len(part.Text) {
		return source.Span{}, false
	}
	whole := part.Text[d.from:d.to]
	named := macroIn(d.behind)
	if name, angled := nameIn(d.behind); angled {
		named = "<" + name + ">"
	} else if name != "" {
		named = "\"" + name + "\""
	}
	start, length := strings.LastIndex(whole, named), len(named)
	if start < 0 || length == 0 {
		first, _, _ := strings.Cut(whole, "\n")
		start, length = 0, len(strings.TrimRight(first, blanks))
	}
	return source.Span{Start: part.Start + d.from + start, End: part.Start + d.from + start + length}, true
}

// notOpened stands before the path in what clang says of a file that is there and that it cannot read:
// `cannot open file '/home/jo/x.h': Permission denied`.
const notOpened = "cannot open file '"

// missing reports the first file that a C file has clang read and that is not there. asked are the arguments
// of the run that failed, and base is the start of the paths of the files that go between.
func (p *pages) missing(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, asked []string, base string) []diag.Diagnostic {
	list := base + ".m"
	out, err := host.RunWithout(takenAway, clang.Path, joined(expanded(f, flags, list, base+".n"), []string{"-Xclang", "-MG", "-ferror-limit=0"}))
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	if !host.Exists(list) {
		return []diag.Diagnostic{gaveUp(f, CommandLine(clang.Path, asked), "")}
	}
	files, elsewhere := p.readElsewhere(opts, program, f, out.Stderr, list, true)
	if len(elsewhere) > 0 {
		return elsewhere
	}
	if len(files.absent) == 0 {
		return []diag.Diagnostic{gaveUp(f, CommandLine(clang.Path, asked), out.Stderr)}
	}
	name := asListed(files.absent[0])
	for _, m := range mistakes(behindFolders(out.Stderr)) {
		path, is := strings.CutPrefix(m.text, notOpened)
		if m.note || !is {
			continue
		}
		path = asListed(path[:max(strings.LastIndex(path, "': "), 0)])
		if path == name || strings.HasSuffix(path, "/"+name) || len(files.absent) == 1 {
			return []diag.Diagnostic{p.mistake(program, f, m, opts.Target)}
		}
	}
	d, _ := p.absent(opts, program, f, files, out.Stderr, name)
	return []diag.Diagnostic{d}
}

// corrected returns the name of a file that is not there, where clang goes on with another one in its place:
// `'x.h ' file not found, did you mean 'x.h'?`. It gives its list then.
func corrected(m cMistake) (string, bool) {
	rest, is := strings.CutPrefix(m.text, "'")
	name, hint, says := strings.Cut(rest, "' file not found")
	return asListed(name), is && says && !m.note && (strings.HasPrefix(hint, ", did you mean '") || strings.HasPrefix(hint, " with <angled> include"))
}

// absent returns the message about a file that is not there, and whether the line is known that asks for it.
// files are those that clang read, said is what it wrote, and name is what asListed returns for the file.
func (p *pages) absent(opts Options, program mir.Program, f mir.CFile, files readFiles, said string, name string) (diag.Diagnostic, bool) {
	lines := []directive{}
	for _, path := range files.read {
		if text, err := host.ReadSource(path); err == nil {
			lines = append(lines, directives(path, text)...)
		}
	}
	l := asking(lines, name)
	d := diag.Diagnostic{
		Code:      diag.CFileRefused,
		Unlocated: true,
		Related:   []diag.Label{},
		Notes:     []string{compiledWith(program, f)},
	}
	if l.found && inTree(program, l.line.path) {
		d = p.noFile(program, l, d, opts.Target, systemFolders(said, headerFolders(opts, program.Root)))
		span, located := p.at(f, l.line)
		d.Primary.Span, d.Unlocated = span, !located
		return d, true
	}
	d.Message, _ = notFoundAs(l)
	if !l.found || l.line.kind == "include" {
		d = installed(l.name, d, opts.Target)
	}
	if from, reached := reaching(program, lines, l.line.path); l.found && reached {
		span, located := p.at(f, from)
		d.Primary, d.Unlocated = diag.Label{Span: span, Text: "clang comes from here to a line that asks for it"}, !located
		d.Notes = append(d.Notes, "the "+wordFor(l)+" is asked for in line "+strconv.Itoa(l.line.line)+" of `"+l.line.path+"`")
	}
	return d, l.found
}

// noFile returns the message about a file that a line of the program asks for and that is not there. folders
// are those in which clang looks for headers.
func (p *pages) noFile(program mir.Program, l lacking, d diag.Diagnostic, on target.Target, folders []string) diag.Diagnostic {
	d.Message, d.Primary.Text = notFoundAs(l)
	from := filepath.Base(l.line.path)
	there := beside(l.line.path, l.name)
	own := host.Exists(there) && inTree(program, there)
	near := l.near(program, folders)
	_, unread := host.ReadSource(there)
	switch {
	case own && host.IsDirectory(there):
		use := "read"
		if l.line.kind == "embed" {
			use = "put into the program"
		}
		d.Notes = append(d.Notes, "`"+l.name+"` is a folder, and only a file can be "+use)
		d.Help = append(d.Help, "name a file of the folder")
		return d
	case own && !l.angled && unread != nil:
		d.Primary.Text = "clang cannot open the file of this name"
		d.Notes = append(d.Notes, "the file is there, and cannot be read: "+unread.Error())
		return d
	case own && l.line.kind == "embed":
		d.Help = append(d.Help, "write the name in quotes, "+l.written("\""+l.name+"\"")+": between angle brackets clang does not look beside `"+from+"`")
		return d
	case own:
		d.Help = append(d.Help, "write the name in quotes, "+l.written("\""+l.name+"\"")+": the name of a file of the program stands in quotes, and that of a header of the system in angle brackets")
		return d
	case near != "" && l.angled:
		d.Help = append(d.Help, "write "+l.written("<"+near+">")+", which is there")
		return d
	case near != "":
		d.Help = append(d.Help, "write "+l.written("\""+near+"\"")+", which is there")
		return d
	case l.line.kind == "embed":
		d.Help = append(d.Help, "write the path from the folder of `"+from+"` on, and put the file there where the program does not have it yet")
		return d
	}
	if near := nearHeader(l.line.path, l.name); near != "" {
		d.Help = append(d.Help, "write "+l.written("\""+near+"\"")+", which is there")
	}
	return installed(l.name, d, on)
}

// near returns the name of a file that is there and that has fewer signs at its ends than the one that is
// not: `own.h` for `own.h;`. It is empty where there is none.
func (l lacking) near(program mir.Program, folders []string) string {
	name := strings.TrimFunc(l.name, isSign)
	if name == "" || name == l.name {
		return ""
	}
	there := beside(l.line.path, name)
	if host.Exists(there) && !l.angled && inTree(program, there) {
		return name
	}
	if filepath.IsAbs(name) || strings.Contains("/"+name+"/", "/../") {
		// It may lead anywhere, and a C file may not read what is neither the program's nor the system's.
		return ""
	}
	for _, folder := range folders {
		if host.Exists(folder + string(filepath.Separator) + name) {
			return name
		}
	}
	return ""
}

func isSign(r rune) bool {
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
}

// beside returns the path of a file that another one names, as clang opens it: a `..` in the name leads above
// the folder that really lies there, where the element before it is a link.
func beside(path string, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Dir(path) + string(filepath.Separator) + name
}

// wordFor returns the word for a file that is not there.
func wordFor(l lacking) string {
	if l.line.kind == "include" {
		return "header"
	}
	return "file"
}

// notFoundAs returns the message and the label for a file that is not there.
func notFoundAs(l lacking) (string, string) {
	start := "the " + wordFor(l) + " `" + legible(l.name) + "`"
	if l.macro != "" {
		return start + ", which `" + l.macro + "` stands for, was not found", "clang finds no file of the name that this stands for"
	}
	return start + " was not found", "clang finds no file of this name"
}

// legible returns the name of a file with a number for each byte that is no text, and for each character that
// nobody would see.
func legible(name string) string {
	var out strings.Builder
	for at := 0; at < len(name); {
		r, size := utf8.DecodeRuneInString(name[at:])
		switch {
		case r == utf8.RuneError && size == 1:
			out.WriteString(`\x` + strconv.FormatUint(uint64(name[at]), 16))
		case r != ' ' && !unicode.IsPrint(r):
			out.WriteString(`\u{` + strconv.FormatInt(int64(r), 16) + "}")
		default:
			out.WriteString(name[at : at+size])
		}
		at += size
	}
	return out.String()
}

// written returns the piece of C with which a line asks for another name. A macro stands for the name alone.
func (l lacking) written(name string) string {
	if l.macro != "" {
		return "`#define " + l.macro + " " + name + "`"
	}
	return "`#" + l.line.kind + " " + name + "`"
}

// installed adds to the message about a header that is not there where it may come from.
func installed(header string, d diag.Diagnostic, on target.Target) diag.Diagnostic {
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
