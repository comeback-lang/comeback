package load

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// HeaderExtension is what the path of a header of C ends in: `import sqlite "sqlite3.h"`.
const HeaderExtension = ".h"

// Header is a header of C that the program imports. It becomes a package, with the names that the program
// takes from it and nothing else: clang is asked for each of them.
type Header struct {
	Path    string      // the import path of its package
	Written string      // what the program writes: `sqlite3.h`
	Own     bool        // it lies in the folder of the package, and is no header of the system
	File    string      // the path that it has there, or would have, from the root of the file system
	Shown   string      // that path, as messages show it
	Name    string      // the name that the first file to import it gives it
	At      source.Span // where that file writes the path
	From    int         // the package of that file, an index into Program.Packages once the program is made
	Uses    []Use
	ForC    []string // the names that functions of the program have for C, as C writes them
	ByHand  []string // the names in C of functions that the program declares itself, `extern func`
}

// Use is a name that the program takes from a header, and the place where it first writes it.
type Use struct {
	Name string // as a program writes it
	Span source.Span
	ForC bool // a function of the program has it for C, and the program does not take it from the header
}

// Reader reads the headers of a program.
type Reader interface {
	// Read is given the directory of `cb.mod`, the headers and the files of the program. It returns what the
	// program gets of each header, or else what is wrong, and the files that the messages show: those of the
	// program, and after them files of C.
	Read(root string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic)
}

// NoReader is the reader of a caller that has no clang at hand.
type NoReader struct{}

// Read refuses the first header.
func (NoReader) Read(_ string, headers []Header, file source.File) ([]header.Made, source.File, []diag.Diagnostic) {
	return []header.Made{}, file, []diag.Diagnostic{{
		Code:    diag.HeaderNotFound,
		Message: "the header `" + headers[0].Written + "` is not read here",
		Primary: diag.Label{Span: headers[0].At, Text: "clang reads a header, and is not asked here"},
		Notes:   []string{"`cb check`, `cb build` and `cb run` read the headers that a program imports"},
	}}
}

// headerPackage returns the package of a header that a file imports, and makes one for it the first time.
func (l *loader) headerPackage(from int, imp Import) int {
	if l.pkgs[from].header > 0 {
		// The file that cb wrote for a header names another one by the path of its package.
		for p, known := range l.pkgs {
			if known.header > 0 && known.path == imp.Path {
				return p
			}
		}
		return -1
	}
	if d, wrong := l.wrongHeader(imp); wrong {
		l.diags = append(l.diags, d)
		return -1
	}
	h := Header{Path: imp.Path, Written: imp.Path, Name: imp.Name, At: imp.Span}
	file, wrong := l.besidePackage(from, imp)
	if len(wrong) > 0 {
		l.diags = append(l.diags, wrong...)
		return -1
	}
	h.Own, h.File = file != "", filepath.Join(l.pkgs[from].dir, filepath.FromSlash(imp.Path))
	h.Shown = l.show(h.File)
	if h.Own && l.hasMod {
		h.Path = l.pathOf(l.pkgs[from].dir) + "/" + imp.Path
	}
	taken := false
	for p, known := range l.pkgs {
		if known.header == 0 {
			continue
		}
		other := l.headers[known.header-1]
		if other.Own == h.Own && (h.Own && other.File == h.File || !h.Own && other.Written == h.Written) {
			return p
		}
		taken = taken || known.path == h.Path
	}
	if taken {
		// The module is called as the folder of a header of the system is, and has a header of the same name.
		// Two packages of one path would be one for the file that cb writes for a third header.
		from := "of_the_system/"
		if h.Own {
			from = "of_the_program/"
		}
		h.Path = from + h.Path
	}
	if h.Name == "main" || h.Name == "init" {
		h.Name = "header"
	}
	h.From = from
	l.headers = append(l.headers, h)
	l.pkgs = append(l.pkgs, pkg{path: h.Path, state: loaded, header: len(l.headers)})
	return len(l.pkgs) - 1
}

// wrongHeader reports an import of a header that is not written as one is.
func (l *loader) wrongHeader(imp Import) (diag.Diagnostic, bool) {
	const needs = "a header has no package clause, so the file that imports it gives it a name, and writes what it takes from it behind that: `sqlite.sqlite3_open`"
	offered := headerName(imp.Path)
	written := "import " + offered + " " + strconv.Quote(imp.Path)
	d := diag.Diagnostic{
		Code:    diag.HeaderImport,
		Message: "the import of the header `" + imp.Path + "` gives it no name",
		Primary: diag.Label{Span: imp.Span, Text: "a name stands before the path of a header"},
		Notes:   []string{needs},
		Fixes:   []diag.Fix{{Span: imp.Span, Replacement: offered + " " + strconv.Quote(imp.Path), Text: "name it after its file"}},
	}
	switch imp.Name {
	case "":
		return d, true
	case ".":
		d.Message = "the names of the header `" + imp.Path + "` cannot be used without a name before them"
		d.Notes = []string{needs, "a header of C declares hundreds of names, and any of them could be one of the program after the next update of its library"}
		d.Primary.Text = "`.` stands where the name belongs"
		d.Fixes = []diag.Fix{}
		d.Help = []string{"give it a name: `" + written + "`"}
		return d, true
	case "_":
		d.Message = "the import of the header `" + imp.Path + "` does nothing"
		d.Primary.Text = "`_` imports a package for what it does as the program starts"
		d.Notes = []string{"a header only declares, and nothing in it runs"}
		d.Fixes = []diag.Fix{}
		d.Help = []string{"remove the import, or give the header a name: `" + written + "`"}
		return d, true
	case "c":
		d.Message = "a header cannot be imported under the name `c`"
		d.Primary.Text = "this header needs another name"
		d.Notes = []string{"`c` is the package with the types of C, such as `c.int`, in every file: were it a header here, `c.int` would be looked for in the header"}
		d.Fixes = []diag.Fix{}
		d.Help = []string{"give the header a name of its own, and import the types of C beside it: `" + written + "` and `import \"c\"`"}
		return d, true
	}
	d.Fixes = []diag.Fix{}
	d.Message = "`" + imp.Path + "` is no path of a header"
	d.Notes = []string{"a header is looked for in the folder of the package, and after that in the folders in which clang looks for the headers of the system"}
	for _, r := range imp.Path {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_+-./", r) {
			continue
		}
		d.Primary.Text = "the path of a header cannot hold the character " + strconv.QuoteRune(r)
		d.Notes = append(d.Notes, "it is made of the letters A to Z, digits, `_`, `+`, `-`, `.` and `/`, so that it means the same to every C compiler and on every disk")
		return d, true
	}
	if strings.HasPrefix(imp.Path, "/") {
		d.Primary.Text = "this names a place on the disk, which another machine does not have"
		d.Help = []string{"where the header belongs to a library, write its name alone, and name its folder when you build: `cb build --c-include=FOLDER`"}
		return d, true
	}
	for _, element := range strings.Split(imp.Path, "/") {
		switch element {
		case ".", "..":
			d.Primary.Text = "`" + element + "` cannot stand in it"
			d.Help = []string{"write a small header in the folder of the package that includes the other one, `#include \"" + imp.Path + "\"`, and import that"}
			return d, true
		case "", HeaderExtension:
			d.Primary.Text = "a part of the path has no name"
			return d, true
		}
	}
	return diag.Diagnostic{}, false
}

// headerName makes a name out of the path of a header, to offer it for the import.
func headerName(path string) string {
	base := strings.TrimSuffix(path[strings.LastIndexByte(path, '/')+1:], HeaderExtension)
	name := ""
	for i := 0; i < len(base); i++ {
		b := base[i]
		switch {
		case b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_':
			name += base[i : i+1]
		case b >= '0' && b <= '9':
			if name == "" {
				name = "h"
			}
			name += base[i : i+1]
		default:
			name += "_"
		}
	}
	toks, _ := syntax.Lex(source.New("", name))
	if name == "c" || name == "" || strings.Trim(name, "_") == "" || toks[0].Kind != syntax.Ident {
		name += "_h"
	}
	return name
}

// besidePackage returns the path of a header that lies in the folder of the package that imports it, from
// the root of the file system, or nothing where none lies there. The names are compared here, as those of
// packages are: a disk that takes `X.h` for `x.h` finds a header that another does not.
func (l *loader) besidePackage(from int, imp Import) (string, []diag.Diagnostic) {
	if l.pkgs[from].dir == "" {
		return "", []diag.Diagnostic{}
	}
	cur, spelled, exact := l.pkgs[from].dir, []string{}, true
	elements := strings.Split(imp.Path, "/")
	for i, element := range elements {
		entries, err := host.ListDir(cur)
		if err != nil {
			return "", []diag.Diagnostic{}
		}
		other, found := "", false
		for _, e := range entries {
			if !alike(e.Name, element) || host.IsDirectory(filepath.Join(cur, e.Name)) != (i+1 < len(elements)) {
				continue
			}
			if e.Name == element {
				other, found = element, true
				break
			}
			if other == "" {
				other = e.Name
			}
		}
		if other == "" {
			return "", []diag.Diagnostic{}
		}
		exact = exact && found
		cur, spelled = filepath.Join(cur, other), append(spelled, other)
	}
	if exact {
		return cur, []diag.Diagnostic{}
	}
	path := strings.Join(spelled, "/")
	return "", []diag.Diagnostic{{
		Code:    diag.HeaderNotFound,
		Message: "the header `" + imp.Path + "` was not found",
		Primary: diag.Label{Span: imp.Span, Text: "the file in the folder of the package is `" + path + "`"},
		Notes:   []string{"a disk that takes upper and lower case for the same letter would find it and another would not, so cb compares the names itself: a program that builds on one system builds on all"},
		Fixes:   []diag.Fix{{Span: imp.Span, Replacement: strconv.Quote(path), Text: "write the path as the file is named"}},
	}}
}

// readHeaders has the headers read that the program imports, once all its files are known, and adds the file
// with the declarations of each. target is the package that was asked for.
func (l *loader) readHeaders(target int, reader Reader) {
	if len(l.headers) == 0 || len(l.diags) > 0 || len(l.problems) > 0 {
		return
	}
	byHand := l.byHand()
	for p, known := range l.pkgs {
		if known.header > 0 {
			h := known.header - 1
			l.headers[h].Uses, l.headers[h].ForC = l.usesOf(p)
			l.headers[h].ByHand = byHand
		}
	}
	root := l.root
	if root == "" {
		root = l.pkgs[target].dir
	}
	made, shown, diags := reader.Read(root, l.headers, source.Join(l.parts()))
	if len(diags) > 0 {
		l.diags = append(l.diags, diags...)
		l.shown, l.hasShown = shown, true
		return
	}
	l.made = made
	for p := range l.pkgs {
		n := l.pkgs[p].header - 1
		if n < 0 {
			continue
		}
		// A type that a header before it has as well is the type of that one.
		taken, known := []header.Taken{}, map[string]bool{}
		for i := range n {
			t := header.Taken{Path: l.headers[i].Path, Types: []string{}}
			for _, name := range header.Shared(made[i], made[n]) {
				if !known[name] {
					known[name] = true
					t.Types = append(t.Types, name)
				}
			}
			taken = append(taken, t)
		}
		l.addFile(p, "cb:"+l.headers[n].Path, made[n].Text(l.headers[n].Name, taken))
		l.files[len(l.files)-1].held = true
		l.follow(p)
	}
}

// namesForC returns where a file writes the names that its functions with a body have for C: behind the directive
// `//cb:symbol`.
func namesForC(text string, toks []syntax.Token) []source.Span {
	const directive = "//cb:symbol"
	names := []source.Span{}
	next := 0
	for at := 0; ; {
		found := strings.Index(text[at:], directive)
		if found < 0 {
			return names
		}
		start := at + found
		at = start + len(directive)
		// Between the word and the name there are blanks, as many as the program writes.
		behind := at
		for at < len(text) && (text[at] == ' ' || text[at] == '\t') {
			at++
		}
		if line := strings.LastIndexByte(text[:start], '\n') + 1; at == behind || strings.Trim(text[line:start], " \t") != "" {
			continue
		}
		end := at
		for end < len(text) && text[end] > ' ' {
			end++
		}
		for next < len(toks) && toks[next].Span.Start < end {
			next++
		}
		// The head ends where the body begins, or the line where there is none. A struct without a name has braces and
		// ends of lines of its own.
		depth, fields, inHead := 0, 0, true
		for i := next; inHead && i < len(toks); i++ {
			switch toks[i].Kind {
			case syntax.LeftParen:
				depth++
			case syntax.RightParen:
				depth--
			case syntax.LeftBrace:
				if fields > 0 || toks[i-1].Kind == syntax.Struct || toks[i-1].Kind == syntax.Interface {
					fields++
					continue
				}
				if depth == 0 && end > at {
					names = append(names, source.Span{Start: at, End: end})
				}
				inHead = false
			case syntax.RightBrace:
				fields--
			case syntax.Semicolon:
				inHead = depth > 0 || fields > 0
			case syntax.EOF:
				inHead = false
			}
		}
	}
}

// byHand returns the names in C of the functions that the program declares with `extern func`, each once: what a header says
// of such a function holds for it as well. One that has a body is among them, which does no harm.
func (l *loader) byHand() []string {
	names, seen := []string{}, map[string]bool{}
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, f := range l.files {
		if f.held || !strings.Contains(f.text, "extern") {
			continue
		}
		src := source.New(f.shown, f.text)
		toks, _ := syntax.Lex(src)
		for i := 0; i+2 < len(toks); i++ {
			at := i + 1
			if src.Slice(toks[at].Span) == "blocking" {
				at++
			}
			if src.Slice(toks[i].Span) == "extern" && at+1 < len(toks) && toks[at].Kind == syntax.Func && toks[at+1].Kind == syntax.Ident {
				add(src.Slice(toks[at+1].Span))
			}
		}
		for _, line := range strings.Split(f.text, "\n") {
			if name, is := strings.CutPrefix(strings.TrimSpace(line), "//cb:symbol "); is {
				add(strings.TrimSpace(name))
			}
		}
	}
	return names
}

// usesOf returns the names that the program takes from a header, each once, in the order in which it writes
// them. A variable may have the name of the import in a function: what is selected from that is looked for
// in the header as well, which does no harm. And so is each name that a function of the program has for C, whichever
// package imports the header: where the header declares it, the two have to say the same. forC has all of these as C
// writes them.
func (l *loader) usesOf(p int) (uses []Use, forC []string) {
	uses, forC = []Use{}, []string{}
	seen, named := map[string]bool{}, map[string]bool{}
	for _, from := range l.pkgs {
		for _, imp := range from.imports {
			if imp.Package != p {
				continue
			}
			f := l.files[imp.File]
			src := source.New(f.shown, f.text)
			toks, _ := syntax.Lex(src)
			for i := 0; i+2 < len(toks); i++ {
				if toks[i].Kind != syntax.Ident || toks[i+1].Kind != syntax.Period || toks[i+2].Kind != syntax.Ident || src.Slice(toks[i].Span) != imp.Name || i > 0 && toks[i-1].Kind == syntax.Period {
					continue
				}
				name := src.Slice(toks[i+2].Span)
				if !seen[name] {
					seen[name] = true
					uses = append(uses, Use{Name: name, Span: source.Span{Start: toks[i+2].Span.Start + f.start, End: toks[i+2].Span.End + f.start}})
				}
			}
		}
	}
	for _, f := range l.files {
		if f.held || !strings.Contains(f.text, "//cb:symbol") {
			continue
		}
		src := source.New(f.shown, f.text)
		toks, _ := syntax.Lex(src)
		for _, at := range namesForC(f.text, toks) {
			name := src.Slice(at)
			if !named[name] {
				named[name] = true
				forC = append(forC, name)
			}
			if written := header.Writable(name); !seen[written] {
				seen[written] = true
				uses = append(uses, Use{Name: written, Span: source.Span{Start: at.Start + f.start, End: at.End + f.start}, ForC: true})
			}
		}
	}
	return uses, forC
}
