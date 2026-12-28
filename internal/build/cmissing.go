package build

import (
	"path/filepath"
	"slices"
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
// line. It then gives the list, in which the file that is not there has the name that C gives it, and writes
// each `#include` that it carried out into the text that comes of the file. What is told comes from that run
// and from the files that its list names, which cb reads itself. It never comes from another run than the
// list: a C file can tell two runs of clang apart, and have each read other files.

// directive is a line of C that has clang read a file, or that says what a macro stands for.
type directive struct {
	path   string // of the file that the line stands in
	line   int    // its number, where it starts
	from   int    // where the line starts in the file, in bytes
	to     int    // where it ends, with the lines that a backslash joins to it
	kind   string // `include`, `include_next`, `import`, `embed` or `define`
	behind string // what stands behind that word, without the comments
	at     int    // where the name of the file starts in the file, or what stands in its place
	end    int    // where that ends
}

// directives returns those lines of a C file. path is that of the file.
func directives(path string, text string) []directive {
	found := []directive{}
	for rest, at, number := text, 0, 1; ; {
		d, is, length, lines := lineAt(path, rest)
		if is {
			d.line, d.from, d.to, d.at, d.end = number+d.line-1, d.from+at, d.to+at, d.at+at, d.end+at
			found = append(found, d)
		}
		if length >= len(rest) {
			return found
		}
		rest = rest[length+1:]
		at += length + 1
		number += lines
	}
}

// lineAt takes the line apart with which a text of C starts, and reports whether it is one of those above. It
// also returns where the line ends, and over how many it goes with those that a backslash, a comment or a raw
// text joins to it. A place where nothing stands gets a space, however long it is.
func lineAt(path string, text string) (directive, bool, int, int) {
	var bare strings.Builder // the line without its comments
	places := []int{}        // where each byte of it stands in the file
	number, first, start := 1, 1, 0
	blank := true     // the byte before this one is a space, or none
	rest := false     // the rest of the line is a comment, or words that no one reads as C
	closes := byte(0) // ends the text or the name that is looked at
	names := false    // a backslash belongs to the name of the file there
	i := 0
	for ; i < len(text) && text[i] != '\n'; i++ {
		if length := joinedBy(text[i:]); length > 0 {
			number++
			i += length - 1
			continue
		}
		b := text[i]
		inside := closes != 0
		switch {
		case rest:
			continue
		case inside:
			if b == closes {
				closes = 0
			} else if b == '\\' && i+1 < len(text) && text[i+1] != '\n' && !names {
				// It stands before a quote that ends nothing.
				bare.WriteByte(b)
				places = append(places, i)
				i++
				b = text[i]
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
			b = ' '
		case b == '"' && raw(bare.String()):
			// A text that goes on to its own end over any number of lines, whatever stands in them.
			length := 1
			if closer := closerOf(text[i:]); closer != "" {
				if end := strings.Index(text[i:], closer); end >= 0 {
					length = end + len(closer)
				}
			}
			number += strings.Count(text[i:i+length], "\n")
			i += length - 1
		case b == '"' || b == '\'':
			d, is := directiveOf(bare.String())
			closes, names = b, is && d.kind != "define"
		case b == '<':
			if d, is := directiveOf(bare.String()); is && d.kind != "define" && d.behind == "" {
				closes, names = '>', true
			}
		}
		if !inside && strings.IndexByte(blanks, b) >= 0 {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		if bare.Len() == 0 {
			first, start = number, i
		}
		bare.WriteByte(b)
		places = append(places, i)
		rest = !inside && says(bare.String())
	}
	d, is := directiveOf(bare.String())
	if !is {
		return directive{}, false, i, number
	}
	d.path, d.line, d.from, d.to = path, first, start, i
	if piece := pieceOf(d.behind); piece != "" {
		at := len(strings.TrimRight(bare.String(), blanks)) - len(d.behind)
		d.at, d.end = places[at], places[at+len(piece)-1]+1
	}
	return d, true, i, number
}

// blanks are the bytes that C takes for a space inside of a line.
const blanks = " \t\f\v\r"

// raw reports whether a line ends with what makes a raw text of the one that a quote opens: `R`, `LR`, `u8R`.
func raw(line string) bool {
	word := line[len(strings.TrimRightFunc(line, func(r rune) bool { return r < 0x80 && isWordByte(byte(r)) })):]
	return word == "R" || word == "LR" || word == "uR" || word == "UR" || word == "u8R"
}

// closerOf returns what ends a raw text, of which text starts with the quote: `)x"` for `"x(`. It is empty where
// no such text starts there.
func closerOf(text string) string {
	between, _, opens := strings.Cut(text[1:min(len(text), 18)], "(")
	if !opens || strings.ContainsAny(between, " )\\\"\t\n\v\f") {
		return ""
	}
	return ")" + between + "\""
}

// openBehind returns what ends the raw text in which a line of C without comments ends, and nothing where it
// ends in none. open is the same for the line before it.
func openBehind(line string, open string) string {
	closes := byte(0) // ends the text that is looked at
	for i := 0; i < len(line); i++ {
		if open != "" {
			end := strings.Index(line[i:], open)
			if end < 0 {
				return open
			}
			i += end + len(open) - 1
			open = ""
			continue
		}
		b := line[i]
		switch {
		case closes != 0 && b == '\\':
			i++
		case closes != 0:
			if b == closes {
				closes = 0
			}
		case b == '"' && raw(line[:i]):
			open = closerOf(line[i:])
			i += max(len(open)-1, 0)
		case b == '"' || b == '\'':
			closes = b
		}
	}
	return open
}

// says reports whether a line is an `#error` or a `#warning`, whose words are no C: a `/*` among them opens no
// comment.
func says(line string) bool {
	word, is := strings.CutPrefix(strings.TrimLeft(line, blanks), "#")
	word = strings.TrimLeft(word, blanks)
	return is && (strings.HasPrefix(word, "error") || strings.HasPrefix(word, "warning"))
}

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

// macroIn returns the macro with which a piece of C starts.
func macroIn(text string) string {
	end := 0
	for end < len(text) && isWordByte(text[end]) {
		end++
	}
	return text[:end]
}

// pieceOf returns what says which file is read, of what stands behind the word of a directive: the name with
// its quotes or brackets, or a macro with its arguments.
func pieceOf(behind string) string {
	if name, _ := nameIn(behind); name != "" {
		return behind[:len(name)+2]
	}
	macro := macroIn(behind)
	args := strings.TrimLeft(behind[len(macro):], blanks)
	if macro == "" || !strings.HasPrefix(args, "(") {
		return macro
	}
	start, open := len(behind)-len(args), 0
	for i := start; i < len(behind); i++ {
		switch behind[i] {
		case '(':
			open++
		case ')':
			open--
		}
		if open == 0 {
			return behind[:i+1]
		}
	}
	return behind
}

// asListed returns the name of a file as clang writes it in its list: with a `/` for each backslash, and
// without a `./` at the start, which some of the names there have all the same.
func asListed(name string) string {
	return withoutDot(strings.ReplaceAll(name, `\`, "/"))
}

// withoutDot returns the name of a file without a `./` at its start, which leads nowhere.
func withoutDot(name string) string {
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
	macro  string    // the macro that stands for it, with its arguments, where the line has one in its place
	angled bool      // it stands between angle brackets, as far as that is known
	behind bool      // clang found the file with the line in one of its folders for headers
}

// asking returns the line with an `#embed` that asks for a file which is not there. clang says nothing of
// such a line, so it is looked for here. name is what asListed returns for the file.
func asking(lines []directive, name string) lacking {
	means := map[string]string{} // what each macro stands for
	for _, d := range lines {
		if macro := macroIn(d.behind); d.kind == "define" && macro != "" {
			means[macro] = strings.TrimLeft(d.behind[len(macro):], blanks)
		}
	}
	there, put := lacking{name: name}, []directive{}
	for _, d := range lines {
		if d.kind != "embed" {
			continue
		}
		text, macro := d.behind, macroIn(d.behind)
		for range 16 { // one macro may stand for another
			if means[macroIn(text)] == "" {
				break
			}
			text = means[macroIn(text)]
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
		return lacking{line: put[0], found: true, name: name, macro: pieceOf(put[0].behind)}
	}
	return there
}

// step is a line with an `#include` that clang carried out, as it writes it when it is told to: with the
// macros in it expanded.
type step struct {
	path   string // of the file that the line stands in
	called string // what a `#line` calls that file there
	line   int    // the number of the line, which a `#line` may change too
	kind   string // `include`, `include_next` or `import`
	name   string // of the file that is asked for
	angled bool   // it stands between angle brackets
	into   string // the path of the file in which clang went on, or nothing where there was none
	above  int    // the step that led to the file of this line, or -1
}

// steps returns what clang carried out, in its order. text is what came of the C file, in which each of those
// lines stands with a comment of clang behind it:
//
//	# 3 "/p/a.c"
//	#include "a.h" /* clang -E -dI */
//	# 1 "/p/a.h" 1
//	int a;
//	# 4 "/p/a.c" 2
//
// clang counts a raw text as one line, over however many it goes. What stands in one may look like these lines,
// and is none of them. Still a step says no more than where something may be looked for, in the files that
// clang read.
func steps(text string) []step {
	type entered struct {
		path   string
		called string
		line   int
		above  int
	}
	taken := []step{}
	on, depth := []entered{}, 0 // the files that clang is in, each asked for by the one before it
	last := -1                  // the step behind which nothing stands yet
	open := ""                  // ends the raw text that is looked at
	for rest := text; rest != ""; {
		line, behind, _ := strings.Cut(rest, "\n")
		rest = behind
		if open != "" {
			if open = openBehind(line, open); open == "" {
				on[depth-1].line++
			}
			continue
		}
		if name, number, flag, is := marker(line); is {
			switch {
			case flag == '1' || depth == 0:
				if last >= 0 {
					taken[last].into = name
				}
				in := entered{path: name, called: name, line: number, above: last}
				if depth == len(on) {
					on = append(on, in)
				}
				on[depth] = in
				depth++
				last = -1
				continue
			case flag == '2' && depth > 1:
				depth--
				last = -1
			}
			on[depth-1].called, on[depth-1].line = name, number
			continue
		}
		if depth == 0 {
			continue
		}
		in := on[depth-1]
		if s, is := carriedOut(line); is {
			s.path, s.called, s.line, s.above = in.path, in.called, in.line, in.above
			last = len(taken)
			taken = append(taken, s)
		} else if line != "" {
			last = -1
			open = openBehind(line, "")
		}
		if open == "" {
			on[depth-1].line++
		}
	}
	return taken
}

// marker takes a line apart with which clang says where the next one comes from: `# 3 "/p/a.c" 2`. The flag is
// 1 where a file starts, and 2 where clang is back in the one before it.
func marker(line string) (string, int, byte, bool) {
	name, is := markedFile(line)
	if !is {
		return "", 0, 0, false
	}
	number, quoted, _ := strings.Cut(strings.TrimPrefix(line, "# "), " \"")
	n, err := strconv.Atoi(number)
	flags := strings.TrimLeft(quoted[closing(quoted, '"')+1:], " ")
	if flags == "" {
		flags = "0"
	}
	return name, n, flags[0], err == nil
}

// carriedOut takes a line apart that clang writes for an `#include`.
func carriedOut(line string) (step, bool) {
	line, is := strings.CutSuffix(line, " /* clang -E -dI */")
	kind, quoted, parted := strings.Cut(strings.TrimPrefix(line, "#"), " ")
	if !is || !parted || !strings.HasPrefix(line, "#") || len(quoted) < 2 {
		return step{}, false
	}
	return step{kind: kind, name: quoted[1 : len(quoted)-1], angled: quoted[0] == '<'}, true
}

// throughFolder reports whether clang found the file in the folders in which it looks for headers, and not beside
// the one with the line.
func (s step) throughFolder() bool {
	return s.into != "" && (s.angled || !host.Exists(beside(s.path, s.name)))
}

// askedFor returns the steps that asked for a file which is not there, by their numbers. clang goes on behind
// such a line as it does behind one whose file it does not read again: `#pragma once`. name is what asListed
// returns for the file, and read are the files that clang read.
func askedFor(taken []step, read []string, name string) []int {
	among := map[string]bool{}
	for _, path := range read {
		among[path] = true
	}
	inFolders := map[string]bool{} // the names, as they are written, of which clang found a file in its folders
	for _, s := range taken {
		if s.kind != "include_next" && s.throughFolder() {
			inFolders[withoutDot(s.name)] = true
		}
	}
	asked, there := []int{}, []int{}
	for i, s := range taken {
		// A C file can write lines that look like those of clang. So a step counts only where the file with its
		// line is in the list, under the very name: no other one is opened.
		if asListed(s.name) != name || s.into != "" || !among[s.path] {
			continue
		}
		if s.kind != "include_next" && (inFolders[withoutDot(s.name)] || !s.angled && host.Exists(beside(s.path, s.name))) {
			there = append(there, i)
			continue
		}
		asked = append(asked, i)
	}
	if len(asked) == 0 {
		return there
	}
	return asked
}

// lineOf returns the line of a file with which a step was taken. text is that of the file.
func lineOf(s step, text string) (directive, bool) {
	part := source.New(s.path, text)
	numbers := renumbered(part, s.called, s.line, s.path)
	if !slices.Contains(numbers, s.line) {
		numbers = append(numbers, s.line)
	}
	named, put := []directive{}, []directive{} // the lines with the name itself, and those with a macro
	for _, n := range numbers[:min(len(numbers), 8)] {
		if n < 1 || n > part.LineCount() {
			continue
		}
		start := part.LineStart(n)
		if d, is, _, _ := lineAt(s.path, text[start:]); is && d.line == 1 && d.fits(s) {
			d.line, d.from, d.to, d.at, d.end = n, d.from+start, d.to+start, d.at+start, d.end+start
			named, put = d.among(named, put)
		}
	}
	if len(named) > 0 {
		return named[0], true
	}
	if len(put) == 1 {
		return put[0], true
	}
	// A comment that starts on a line before it may end on the one that is meant.
	called := map[int]bool{}
	for _, n := range numbers {
		called[n] = true
	}
	all := []directive{}
	for _, d := range directives(s.path, text) {
		if d.fits(s) {
			all = append(all, d)
			if called[d.line] {
				named, put = d.among(named, put)
			}
		}
	}
	switch {
	case len(named) > 0:
		return named[0], true
	case len(all) == 1:
		// A `#line` may take its number from a macro, and only one line can be meant.
		return all[0], true
	}
	return directive{}, false
}

// among adds a line to those with the name of a file, or to those with a macro in its place.
func (d directive) among(named []directive, put []directive) ([]directive, []directive) {
	if name, _ := nameIn(d.behind); name != "" {
		named = append(named, d)
	} else {
		put = append(put, d)
	}
	return named, put
}

// fits reports whether a line may be the one with which a step was taken.
func (d directive) fits(s step) bool {
	name, angled := nameIn(d.behind)
	return d.kind == s.kind && (name == "" && d.behind != "" || name == s.name && angled == s.angled)
}

// at returns where a line is in what messages show: the name in it, or else the whole line.
func (p *pages) at(f mir.CFile, d directive) (source.Span, bool) {
	part, read := p.page(d.path, shownAs(f, d.path))
	if !read || d.to > len(part.Text) {
		return source.Span{}, false
	}
	start, end := d.at, d.end
	if start >= end || strings.Contains(part.Text[start:end], "\n") {
		first, _, _ := strings.Cut(part.Text[d.from:d.to], "\n")
		start, end = d.from, d.from+len(strings.TrimRight(first, blanks))
	}
	return source.Span{Start: part.Start + start, End: part.Start + end}, true
}

// notOpened stands before the path in what clang says of a file that is there and that it cannot read:
// `cannot open file '/home/jo/x.h': Permission denied`.
const notOpened = "cannot open file '"

// missing reports the first file that a C file has clang read and that is not there, or each of those that
// names has. asked are the arguments of the run that failed, and base is the start of the paths of the files
// that go between. Nothing is reported where names has some, and each of them is there.
func (p *pages) missing(opts Options, clang toolchain.Clang, flags []string, program mir.Program, f mir.CFile, asked []string, base string, names []string) []diag.Diagnostic {
	list := base + ".m"
	// The text is written to the output of clang: a file with it would be taken away again after a mistake.
	out, err := host.RunWithout(takenAway, clang.Path, joined(p.expanded(f, flags, list, "-"), []string{"-Xclang", "-MG", "-ferror-limit=0", "-dI"}))
	if err != nil {
		return clangFailed(opts, clang, asked, out, err, "", program)
	}
	if !host.Exists(list) {
		return []diag.Diagnostic{p.gaveUp(f, CommandLine(clang.Path, asked), "")}
	}
	files, elsewhere := p.readElsewhere(opts, program, f, out.Stderr, list, true)
	if len(elsewhere) > 0 {
		return elsewhere
	}
	absent := []string{} // each once
	for _, path := range files.absent {
		if name := asListed(path); !slices.Contains(absent, name) && (len(names) == 0 || slices.Contains(names, name)) {
			absent = append(absent, name)
		}
	}
	if len(absent) == 0 && len(names) > 0 {
		return []diag.Diagnostic{}
	}
	if len(absent) == 0 {
		return []diag.Diagnostic{p.gaveUp(f, CommandLine(clang.Path, asked), out.Stderr)}
	}
	if len(names) == 0 {
		// clang would read other files behind it if this one were there, so the others may be asked for only
		// because it is not.
		absent = []string{absent[0]}
		for _, m := range mistakes(behindFolders(out.Stderr)) {
			path, is := strings.CutPrefix(m.text, notOpened)
			if m.note || !is {
				continue
			}
			path = asListed(path[:max(strings.LastIndex(path, "': "), 0)])
			if path == absent[0] || strings.HasSuffix(path, "/"+absent[0]) || len(files.absent) == 1 {
				return []diag.Diagnostic{p.mistake(program, f, m, opts.Target)}
			}
		}
	}
	taken := steps(out.Stdout)
	folders := joined(headerFolders(opts, program.Root), systemFolders(out.Stderr, headerFolders(opts, program.Root)))
	diags := []diag.Diagnostic{}
	for _, name := range absent {
		diags = append(diags, p.absent(program, f, files.read, taken, name, folders, opts.Target))
	}
	return diags
}

// corrected returns the name of a file that is not there, where clang goes on with another one in its place:
// `'x.h ' file not found, did you mean 'x.h'?`. It gives its list then.
func corrected(m cMistake) (string, bool) {
	rest, is := strings.CutPrefix(m.text, "'")
	name, hint, says := strings.Cut(rest, "' file not found")
	return asListed(name), is && says && !m.note && (strings.HasPrefix(hint, ", did you mean '") || strings.HasPrefix(hint, " with <angled> include"))
}

// absent returns the message about a file that is not there. read are the files that clang read, taken is what
// it carried out, name is what asListed returns for the file, and folders are those in which it looks for
// headers.
func (p *pages) absent(program mir.Program, f mir.CFile, read []string, taken []step, name string, folders []string, on target.Target) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:      diag.CFileRefused,
		Unlocated: true,
		Related:   []diag.Label{},
		Notes:     []string{p.compiledWith(program, f)},
	}
	l, from := lacking{name: name}, -1 // the step that led to the file with the line
	asked := askedFor(taken, read, name)
	if len(asked) > 0 {
		s := taken[asked[0]]
		l = lacking{line: directive{path: s.path, kind: s.kind}, found: true, name: s.name, angled: s.angled}
		if line, is := stepIn(s); is {
			l.line = line
			if written, _ := nameIn(line.behind); written == "" {
				l.macro = pieceOf(line.behind)
			}
		}
		from = s.above
		l.behind = from >= 0 && taken[from].throughFolder()
	} else {
		lines := []directive{}
		for _, path := range read {
			if text, err := host.ReadSource(path); err == nil {
				lines = append(lines, directives(path, text)...)
			}
		}
		l = asking(lines, name)
		for i, s := range taken {
			if l.found && s.into != "" && asListed(s.into) == asListed(l.line.path) {
				from = i
				break
			}
		}
	}
	if l.found && p.owns(program, l.line.path) {
		d = p.noFile(program, l, d, on, folders)
		if l.line.line == 0 {
			// A `#line` may give a line any number, so that it is not found by that.
			d.Notes = append(d.Notes, "it is asked for in `"+shownAs(f, l.line.path)+"`")
			return d
		}
		span, located := p.at(f, l.line)
		d.Primary.Span, d.Unlocated = span, !located
		known := []source.Span{span}
		for _, i := range asked[:min(len(asked), 12)] { // each of them has its file read again
			line, is := stepIn(taken[i])
			if !is || !p.owns(program, taken[i].path) || len(d.Related) == 3 {
				continue
			}
			if again, read := p.at(f, line); read && !slices.Contains(known, again) {
				known = append(known, again)
				d.Related = append(d.Related, diag.Label{Span: again, Text: "it is asked for here too"})
			}
		}
		return d
	}
	l.macro = "" // no piece of a file is shown that is not the program's
	d.Message, _ = notFoundAs(l)
	if wordFor(l) == "header" || !l.found {
		d = installed(l.name, d, on)
	}
	if !l.found || l.line.path == p.asking {
		return d
	}
	d.Notes = append(d.Notes, "the "+wordFor(l)+" is asked for "+lineOfHeader(l.line.path, l.line.line))
	for from >= 0 && !p.owns(program, taken[from].path) {
		from = taken[from].above
	}
	if from >= 0 {
		if line, is := stepIn(taken[from]); is {
			span, located := p.at(f, line)
			d.Primary, d.Unlocated = diag.Label{Span: span, Text: "clang comes from here to a line that asks for it"}, !located
		}
	}
	return d
}

// owns reports whether a file is one of the program: the one that includes a header for cb is none, wherever it
// lies.
func (p *pages) owns(program mir.Program, path string) bool {
	return path != p.asking && inTree(program, path)
}

// stepIn returns the line with which a step was taken, out of the file in which it stands.
func stepIn(s step) (directive, bool) {
	text, err := host.ReadSource(s.path)
	if err != nil {
		return directive{}, false
	}
	return lineOf(s, text)
}

// lineOfHeader names a line of a header that is no file of the program. Its number is 0 where it is not known.
func lineOfHeader(path string, line int) string {
	if at, err := climbed(path); err == nil {
		path = at
	}
	if line == 0 {
		return "in `" + path + "`"
	}
	return "in line " + strconv.Itoa(line) + " of `" + path + "`"
}

// noFile returns the message about a file that a line of the program asks for and that is not there. folders
// are those in which clang looks for headers.
func (p *pages) noFile(program mir.Program, l lacking, d diag.Diagnostic, on target.Target, folders []string) diag.Diagnostic {
	d.Message, d.Primary.Text = notFoundAs(l)
	from := filepath.Base(l.line.path)
	there := beside(l.line.path, l.name)
	own := l.line.kind != "include_next" && host.Exists(there) && inTree(program, there) && filepath.Clean(there) != filepath.Clean(l.line.path)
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
	if l.line.kind == "include_next" && l.behind {
		d.Notes = append(d.Notes, "`#include_next` looks only in the folders behind the one in which clang found `"+from+"`")
	} else if near := nearHeader(l.line.path, l.name); near != "" && l.line.kind != "include_next" {
		d.Help = append(d.Help, "write "+l.written("\""+near+"\"")+", which is there")
	}
	return installed(l.name, d, on)
}

// near returns the name of a file that is there and that has fewer signs at its ends than the one that is
// not: `own.h` for `own.h;`, or a `/` for each backslash. It is empty where there is none.
func (l lacking) near(program mir.Program, folders []string) string {
	for _, name := range []string{strings.ReplaceAll(l.name, `\`, "/"), strings.TrimFunc(l.name, isSign)} {
		if name == "" || name == l.name {
			continue
		}
		if there := beside(l.line.path, name); !l.angled && isFile(there) && inTree(program, there) {
			return name
		}
		if filepath.IsAbs(name) || strings.Contains("/"+name+"/", "/../") {
			// It may lead anywhere, and a C file may not read what is neither the program's nor the system's.
			continue
		}
		if l.line.kind == "embed" {
			continue // clang looks for one in none of the folders
		}
		for _, folder := range folders {
			if isFile(folder + string(filepath.Separator) + name) {
				return name
			}
		}
	}
	return ""
}

func isFile(path string) bool {
	return host.Exists(path) && !host.IsDirectory(path)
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
	if l.line.kind == "embed" || !l.found {
		return "file"
	}
	return "header"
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
	if l.macro != "" && macroIn(l.macro) == l.macro {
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
	if filepath.IsAbs(header) {
		d.Notes = append(d.Notes, "a path that starts with `/` leads to one place alone, and clang looks for the file in no folder")
		d.Help = append(d.Help, "write the name that the header has below its folder, as in `#include <x.h>`, and name the folder when you build where the system has it elsewhere: `cb build --c-include=FOLDER`")
		return d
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
		if strings.HasSuffix(f.Name, ".h") && f.Name != filepath.Base(from) {
			names = append(names, f.Name)
		}
	}
	near, _ := load.Closest(header, names)
	return near
}
