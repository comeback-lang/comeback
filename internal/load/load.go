// Package load turns what the command line names into the packages of a build.
//
// A package is a directory. The file `cb.mod` at the root of a program names its module
// path, and the import path of a package is that path followed by the path of its
// directory below the root. The loader finds `cb.mod` by walking up from the package it
// is asked to build, reads the files of that package, follows their imports, and returns
// every package of the program in the order they are initialized, with all their files
// as one build: one space of offsets, so that a message can show places in several
// files.
//
// The loader reads only what it needs of a file: the package clause and the imports,
// which stand before everything else. A file it cannot make sense of is left to the
// parser, which says what is wrong with it.
package load

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/nfc"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/version"
)

// ModFile is the name of the file that marks the root of a module.
const ModFile = "cb.mod"

// Extension is the extension of a comeback source file.
const Extension = ".cb"

// Import is one import of a file.
type Import struct {
	File    int         // the file, an index into the parts of the build
	Span    source.Span // the path as it is written, quotes included
	Path    string
	Name    string // the name that the file gives it, `.` for all of its names, or empty
	Package int    // the package it names, an index into Program.Packages; -1 when none was loaded
}

// Package is one package of a build.
type Package struct {
	Path    string    // its import path; the name of the package for a program without a module
	Name    string    // the name in its package clause; empty when no file has one
	Dir     string    // its directory, as messages show it
	Files   []int     // its files, as indices into the parts of the build, in the order of their names
	Imports []Import  // the imports of its files, in the order they are written
	Deps    []int     // the packages it imports, each once
	Left    []LeftOut // the files of its directory that are not built for the target
	// C has the C files of its directory, which are compiled with it, and CLeft those that are not.
	C     []CFile
	CLeft []LeftOut
	// Clause is where its first file names it.
	Clause source.Span
	// Held is set for the package `runtime`, whose files cb holds: they are compiled with
	// every program. It stands after the packages of the program, and initializes
	// nothing.
	Held bool
	// Builtin is set for `unsafe`, a package that cb holds itself and that has no files. It
	// stands after the packages of the program, and initializes nothing.
	Builtin bool
	// Header is for a header of C, whose declarations stand in one file that cb wrote, the path that the
	// program writes, as `sqlite3.h`, and else empty. Of says what else is known of it, and Uses where the
	// program first writes each name of it. File is where it lies in the folder of the package that imports
	// it, or would lie there.
	Header string
	Of     header.Made
	Uses   []Use
	Beside int // 1 and the number of the package in whose folder the header lies, or 0
	File   CFile
}

// CFile is a file of C in the directory of a package.
type CFile struct {
	Name  string // its name in the directory
	Shown string // its path, as messages show it
	Path  string // its path from the root of the file system
}

// builtins lists the import paths of the packages that cb holds itself and that have no
// files. While a program is loaded, an import of the first is known by the number -2, of a
// second by -3, and so on; -1 stands for an import that names nothing.
var builtins = []string{"unsafe"}

// IsBuiltin reports whether an import path names a package that cb holds itself.
func IsBuiltin(path string) bool {
	for _, b := range builtins {
		if b == path {
			return true
		}
	}
	return false
}

// Program is what a build is made of.
type Program struct {
	// File holds every source file of the build, one part for each. When loading
	// failed, a part for `cb.mod` may follow them, so that a message can show it.
	File source.File
	// Shown is what the messages of the loader are rendered against: File, and after
	// its parts the `cb.mod` of the program when a message shows it.
	Shown  source.File
	Module string // the module path; empty for a program without a `cb.mod`
	// Packages has the packages in the order they are initialized: the packages a
	// package imports come before it, and among those that are ready the one whose
	// path sorts first goes next.
	Packages []Package
	Target   int // the package that was asked for
	// Names has, for each file of the build, the name that a built program gives it
	// where a panic says where it happened: its path below the root of the module,
	// with `/` between the elements, or its name in its directory for a program
	// without a `cb.mod`. So no folder of the machine that built the program is
	// written into it, and the same sources build to the same program in any folder.
	Names []string
	// Root is the directory of `cb.mod`, or that of the package for a program without one, from the
	// root of the file system. The C files of the program read no other file but those of the system.
	Root string
	// Texts has what the program was read from where that is not what the disk has.
	Texts Texts
	name  string
}

// PackageOf returns the package of a file of the build.
func (p Program) PackageOf(file int) int {
	for i, pkg := range p.Packages {
		for _, f := range pkg.Files {
			if f == file {
				return i
			}
		}
	}
	return -1
}

// Name returns what the executable of the program is called when nothing else is
// said: the name of the directory of its package, or of its first file.
func (p Program) Name() string {
	return p.name
}

type place struct {
	file int // an index into the files of the loader; modPlace for `cb.mod`
	span source.Span
}

const modPlace = -1

type found struct {
	span source.Span
	path string
	ok   bool // the literal is a string the lexer accepts
}

type file struct {
	held   bool   // a file of the package `runtime`, which cb holds
	shown  string // the path as messages show it
	text   string
	start  int
	pkg    int
	name   string // the name in the package clause, or empty
	clause source.Span
}

const (
	loading uint8 = iota + 1
	loaded
)

type pkg struct {
	path    string
	dir     string // absolute
	shown   string
	files   []int
	left    []LeftOut
	c       []CFile
	cLeft   []LeftOut
	imports []Import
	state   uint8
	at      place // the import that loaded it first
	named   bool  // at is set: the package was reached through an import
	header  int   // of a header, its number from 1 on
}

type problemKind uint8

const (
	badPath problemKind = iota
	standard
	otherModule
	noModule
	notFound
	notInModule
	internalOnly
	importsMain
	cycle
	clauseDiffers
	caseDiffers
	noneForTarget
)

type problem struct {
	kind  problemKind
	at    place
	path  string
	text  string   // badPath: what is wrong; notFound: the directory that was looked in
	fix   string   // a path to write instead, or empty; caseDiffers: the other spelling
	notes []string // more to say
	other place    // a second place, where the kind has one
	twice bool     // caseDiffers: other is set, an import of the other spelling
	spelt bool     // notFound: fix is the path as its directories are named on the disk
	how   spelling // caseDiffers, and notFound when spelt: how the path differs
	empty bool     // notFound: the directory is there, and holds no source files
	below []string // notFound: the packages in the directories below it
	chain []place  // cycle: the imports of the circle, in order
	names []string // cycle: the packages of the circle, in order; clauseDiffers: the two names
	from  int      // the package that imports
	to    int      // the package that is imported, where it was loaded
}

type loader struct {
	on      target.Target // what the program is built for, which decides its files
	texts   Texts         // of the files that have another text in memory than on the disk
	runtime int           // the package `runtime` among the packages, or 0 before it has a place
	// libraries has the packages that come with cb and that the program imports, by path.
	libraries map[string]library
	headers   []Header
	made      []header.Made // of each header, once they are read
	shown     source.File   // the files that a message about a header shows
	hasShown  bool
	cwd       string
	root      string // the directory of `cb.mod`, absolute; empty when there is none
	module    string
	hasMod    bool
	mod       source.File
	modSpan   source.Span // where `cb.mod` names the module path
	searched  string      // the directory the search for `cb.mod` started in
	files     []file
	size      int
	pkgs      []pkg
	byDir     map[string]int
	stack     []int
	via       []place
	problems  []problem
	diags     []diag.Diagnostic
}

// standardNames has the first element of the import paths of Go's standard library,
// which comeback's own will follow, and `arena`, which only comeback has: a path that starts
// with one of them is taken for a package of the standard library, and never for one of the
// program's own.
var standardNames = []string{
	"archive", "arena", "bufio", "bytes", "cmp", "compress", "container", "context", "crypto",
	"database", "debug", "embed", "encoding", "errors", "expvar", "flag", "fmt", "go",
	"hash", "html", "image", "index", "io", "iter", "log", "maps", "math", "mime", "net",
	"os", "path", "plugin", "reflect", "regexp", "runtime", "slices", "sort", "strconv",
	"strings", "structs", "sync", "syscall", "testing", "text", "time", "unicode",
	"unique", "unsafe", "weak",
}

// The path `unsafe` itself is not refused: cb holds that package (see builtins).

func isStandard(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	for _, name := range standardNames {
		if name == first {
			return true
		}
	}
	return false
}

// Single returns the program that one file is by itself: a package with no module
// around it, which can import nothing of its own. The file is built for the target
// given whatever its name and its `//cb:build` line say, as a file that the command
// line names is. reader reads the headers of C that it imports.
func Single(src source.File, on target.Target, reader Reader) (Program, []diag.Diagnostic) {
	l := loader{on: target.Or(on), byDir: map[string]int{}, libraries: map[string]library{}}
	l.pkgs = append(l.pkgs, pkg{state: loading})
	l.stack = append(l.stack, 0)
	l.via = append(l.via, place{})
	l.addFile(0, src.Path, src.Text)
	l.follow(0)
	l.readHeaders(0, reader)
	return l.finish(0, strings.TrimSuffix(filepath.Base(src.Path), Extension))
}

// Load reads the program that the command line names, one directory or the files of one
// package, as it is built for a target. A directory is built of the files that are for
// the target, by their names and their `//cb:build` lines. A file that is named itself
// is built whatever they say, as in Go: so a file can be checked by itself on any
// machine.
func Load(targets []string, on target.Target) (Program, []diag.Diagnostic) {
	return LoadWith(targets, on, NoReader{})
}

// LoadWith is Load with what reads the headers of C that the program imports.
func LoadWith(targets []string, on target.Target, reader Reader) (Program, []diag.Diagnostic) {
	return LoadFrom(Texts{}, targets, on, reader)
}

// LoadFrom is LoadWith for a program of which some files have another text in memory than on
// the disk.
func LoadFrom(texts Texts, targets []string, on target.Target, reader Reader) (Program, []diag.Diagnostic) {
	l := loader{on: target.Or(on), texts: texts, byDir: map[string]int{}, libraries: map[string]library{}}
	cwd, err := host.WorkingDirectory()
	if err == nil {
		l.cwd = cwd
	}
	dir := ""
	shown := ""
	named := []string{} // the files of the package, as messages show them
	name := ""
	directory := len(targets) == 1 && host.IsDirectory(targets[0])
	if directory {
		shown = filepath.Clean(targets[0])
		dir = absolute(targets[0])
		entries, err := host.ListDir(dir)
		if err != nil {
			return l.failed(fileError("cannot read the directory `"+targets[0]+"`", err))
		}
		names, skipped := sources(entries)
		if len(names) == 0 {
			d := diag.Diagnostic{
				Code:      diag.NoSourceFiles,
				Message:   "no comeback source files in `" + shown + "`",
				Unlocated: true,
				Notes:     []string{"a package is a directory, and its files are the files of that directory that end in `" + Extension + "`"},
				Help:      []string{"name the directory of a package, or the files of one"},
			}
			d.Notes = append(d.Notes, skipped...)
			return l.failed([]diag.Diagnostic{d})
		}
		for _, n := range names {
			named = append(named, filepath.Join(shown, n))
		}
		name = filepath.Base(dir)
	} else {
		seen := map[string]bool{}
		for i, target := range targets {
			if seen[absolute(target)] {
				continue // a file that is named twice is one file
			}
			seen[absolute(target)] = true
			here := filepath.Dir(absolute(target))
			if i == 0 {
				dir = here
				shown = filepath.Dir(target)
				name = strings.TrimSuffix(filepath.Base(target), Extension)
			}
			if here != dir {
				return l.failed([]diag.Diagnostic{{
					Code:      diag.SeveralDirectories,
					Message:   "`" + targets[0] + "` and `" + target + "` are in two directories",
					Unlocated: true,
					Notes:     []string{"the files named on the command line are built as one package, and a package is the files of one directory"},
					Help:      []string{"name the files of one directory, or name the directory of the package that the program starts in: the packages it imports are found by their paths"},
				}})
			}
			named = append(named, target)
		}
	}
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "program"
	}

	l.searched = dir
	if problems := l.findModule(dir); len(problems) > 0 {
		return l.failed(problems)
	}
	path := ""
	if l.hasMod {
		path = l.pathOf(dir)
	}
	l.pkgs = append(l.pkgs, pkg{path: path, dir: dir, shown: shown, state: loading})
	l.byDir[dir] = 0
	l.stack = append(l.stack, 0)
	l.via = append(l.via, place{})
	// Every file that cannot be read is reported, not only the first.
	unread := []diag.Diagnostic{}
	l.addC(0, directory)
	for _, n := range named {
		text, err := l.texts.Read(n)
		if err != nil {
			unread = append(unread, readError(n, err)...)
			continue
		}
		if directory && l.leave(0, filepath.Base(n), text) {
			continue
		}
		l.addFile(0, n, text)
	}
	if len(unread) > 0 {
		return l.failed(unread)
	}
	if len(l.pkgs[0].files) == 0 {
		return l.failed([]diag.Diagnostic{noFile("no file of the package in `"+shown+"` is built for "+l.on.Shown(), source.Span{}, false, l.pkgs[0].left, l.on)})
	}
	l.follow(0)
	l.readHeaders(0, reader)
	return l.finish(0, name)
}

func absolute(path string) string {
	abs, err := host.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}

func fileError(message string, err error) []diag.Diagnostic {
	return []diag.Diagnostic{{
		Code:      diag.FileError,
		Message:   message,
		Unlocated: true,
		Notes:     []string{"the operating system reported: " + err.Error()},
	}}
}

// readError returns the message for a source file or a module file that could not be
// read, shown as the user named it. A file that is not a regular file, or that is too
// large, has a message of its own: the operating system did not refuse it, cb did.
func readError(shown string, err error) []diag.Diagnostic {
	switch e := err.(type) {
	case host.NotRegularError:
		return []diag.Diagnostic{{
			Code:      diag.FileError,
			Message:   "`" + shown + "` is " + e.Kind + ", not a file that can be read as a source",
			Unlocated: true,
			Notes:     []string{"cb reads only regular files, and links to them: reading " + e.Kind + " may never end, and a folder from anyone may hold one"},
			Help:      []string{"remove it, or give it a name that does not end in `" + Extension + "`"},
		}}
	case host.TooLargeError:
		return []diag.Diagnostic{{
			Code:      diag.FileError,
			Message:   "`" + shown + "` is too large to be read as a source",
			Unlocated: true,
			Notes: []string{
				"it holds " + strconv.FormatInt(e.Size, 10) + " bytes or more, and a file that cb reads holds at most " + strconv.Itoa(host.MaxSource>>20) + " MiB, so that no folder can make cb run out of memory",
			},
			Help: []string{"a file of this size is most likely made by a program: split what it holds over several files of its package"},
		}}
	}
	return fileError("cannot read `"+shown+"`", err)
}

// failed returns a build that stopped before a file of the program was read.
func (l *loader) failed(diags []diag.Diagnostic) (Program, []diag.Diagnostic) {
	file := source.New("", "")
	if l.hasMod || l.mod.Path != "" {
		file = l.mod
	}
	return Program{File: source.New("", ""), Shown: file, Packages: []Package{}}, diags
}

// sources returns the names of the files of a directory that belong to its package,
// in the order of their names, and a note for each kind of file that was left out.
func sources(entries []host.Entry) ([]string, []string) {
	names := []string{}
	tests, hidden := []string{}, []string{}
	for _, e := range entries {
		if e.Dir || !strings.HasSuffix(e.Name, Extension) {
			continue
		}
		switch {
		case strings.HasPrefix(e.Name, "_") || strings.HasPrefix(e.Name, "."):
			hidden = append(hidden, e.Name)
		case strings.HasSuffix(e.Name, "_test"+Extension):
			tests = append(tests, e.Name)
		default:
			names = append(names, e.Name)
		}
	}
	sort.Strings(names)
	notes := []string{}
	if len(tests) > 0 {
		notes = append(notes, "left out: "+list(tests)+", since files that end in `_test"+Extension+"` are the tests of a package, which `cb test` will build")
	}
	if len(hidden) > 0 {
		notes = append(notes, "left out: "+list(hidden)+", since a file whose name starts with `_` or `.` is no part of its package")
	}
	return names, notes
}

func list(names []string) string {
	quoted := []string{}
	for i, name := range names {
		if i == 4 {
			quoted = append(quoted, "and "+strconv.Itoa(len(names)-i)+" more")
			break
		}
		quoted = append(quoted, "`"+name+"`")
	}
	return strings.Join(quoted, ", ")
}

// pathOf returns the import path of a directory of the module.
func (l *loader) pathOf(dir string) string {
	rel, err := filepath.Rel(l.root, dir)
	if err != nil || rel == "." {
		return l.module
	}
	return l.module + "/" + filepath.ToSlash(rel)
}

// show returns a directory or a file as messages name it: from the working directory
// when it lies below it, and in full otherwise.
func (l *loader) show(path string) string {
	if l.cwd == "" {
		return path
	}
	rel, err := filepath.Rel(l.cwd, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return rel
}

// leave keeps a file out of its package when it is not built for the target, and
// reports whether it did.
func (l *loader) leave(p int, name string, text string) bool {
	why := WhyLeftOut(name, text, l.on)
	if why == "" {
		return false
	}
	l.pkgs[p].left = append(l.pkgs[p].left, LeftOut{Name: name, Why: why})
	return true
}

// addFile reads the package clause and the imports of a file and gives the file its
// place in the build.
func (l *loader) addFile(p int, shown string, text string) {
	src := source.New(shown, text)
	toks, _ := syntax.Lex(src)
	f := file{shown: shown, text: text, start: l.size, pkg: p}
	index := len(l.files)
	i := 0
	if toks[i].Kind == syntax.Package && toks[i+1].Kind == syntax.Ident {
		f.name = src.Slice(toks[i+1].Span)
		f.clause = source.Span{Start: toks[i+1].Span.Start + f.start, End: toks[i+1].Span.End + f.start}
		i += 2
		for {
			for toks[i].Kind == syntax.Semicolon {
				i++
			}
			if toks[i].Kind != syntax.Import {
				break
			}
			i++
			grouped := toks[i].Kind == syntax.LeftParen
			if grouped {
				i++
			}
			for {
				if grouped && toks[i].Kind == syntax.Semicolon {
					i++
					continue
				}
				name := ""
				if (toks[i].Kind == syntax.Ident || toks[i].Kind == syntax.Period) && toks[i+1].Kind == syntax.String {
					name = src.Slice(toks[i].Span)
					i++
				}
				if toks[i].Kind != syntax.String {
					break
				}
				path, err := strconv.Unquote(src.Slice(toks[i].Span))
				if err == nil && !toks[i].Bad {
					span := source.Span{Start: toks[i].Span.Start + f.start, End: toks[i].Span.End + f.start}
					l.pkgs[p].imports = append(l.pkgs[p].imports, Import{File: index, Span: span, Path: path, Name: name, Package: -1})
				}
				i++
				if !grouped {
					break
				}
			}
			if grouped && toks[i].Kind == syntax.RightParen {
				i++
			}
		}
	}
	l.files = append(l.files, f)
	l.pkgs[p].files = append(l.pkgs[p].files, index)
	l.size += len(text) + 1
}

// follow resolves the imports of a package whose files are read, and loads the
// packages they name.
func (l *loader) follow(p int) {
	// The files of a directory are one package.
	first := -1
	for _, f := range l.pkgs[p].files {
		name := l.files[f].name
		if name == "" {
			continue
		}
		if first < 0 {
			first = f
			continue
		}
		if name != l.files[first].name {
			l.problems = append(l.problems, problem{
				kind:  clauseDiffers,
				at:    place{file: f, span: l.files[f].clause},
				other: place{file: first, span: l.files[first].clause},
				names: []string{l.files[first].name, name},
				from:  p,
			})
			break
		}
	}
	for i := 0; i < len(l.pkgs[p].imports); i++ {
		imp := l.pkgs[p].imports[i]
		if strings.HasSuffix(imp.Path, HeaderExtension) {
			l.pkgs[p].imports[i].Package = l.headerPackage(p, imp)
			continue
		}
		l.pkgs[p].imports[i].Package = l.resolve(p, place{file: imp.File, span: imp.Span}, imp.Path)
	}
	l.pkgs[p].state = loaded
}

// name returns the name of a package: the one its first file gives it.
func (l *loader) name(p int) string {
	for _, f := range l.pkgs[p].files {
		if l.files[f].name != "" {
			return l.files[f].name
		}
	}
	return ""
}

// resolve finds the package an import names and returns its index, or -1 when the
// import names nothing that can be built, which it then reports.
func (l *loader) resolve(from int, at place, path string) int {
	if why, relative := wrongPath(path); why != "" {
		fix := ""
		if relative && l.hasMod {
			target := filepath.Join(l.pkgs[from].dir, filepath.FromSlash(path))
			if within(l.root, target) && host.IsDirectory(target) {
				fix = l.pathOf(target)
			}
		}
		l.problems = append(l.problems, problem{kind: badPath, at: at, path: path, text: why, fix: fix, from: from})
		return -1
	}
	for i, b := range builtins {
		if b == path {
			return -2 - i
		}
	}
	if path == runtimePath {
		return l.runtimePackage()
	}
	if p, held := l.libraryPackage(path); held {
		return p
	}
	inModule := l.hasMod && (path == l.module || strings.HasPrefix(path, l.module+"/"))
	// Two paths that differ only by case, or by the Unicode form of a letter, are two
	// directories on one disk and one directory on another: a program never has both.
	if l.hasMod && !inModule {
		if head := l.moduleHead(path); alike(head, l.module) {
			l.problems = append(l.problems, problem{kind: caseDiffers, at: at, path: path, fix: l.spelt(l.module + path[len(head):]), text: l.module, how: spell(head, l.module), from: from})
			return -1
		}
	}
	if inModule {
		for _, known := range l.pkgs {
			if known.path == path || !alike(known.path, path) {
				continue
			}
			l.problems = append(l.problems, problem{kind: caseDiffers, at: at, path: path, fix: known.path, other: known.at, twice: known.named, how: spell(path, known.path), from: from})
			return -1
		}
	}
	if !inModule {
		first, _, _ := strings.Cut(path, "/")
		kind := noModule
		fix := ""
		switch {
		case isStandard(path):
			kind = standard
		case strings.Contains(first, ".") && l.hasMod:
			kind = otherModule
		case l.hasMod:
			kind = notInModule
			if host.IsDirectory(filepath.Join(l.root, filepath.FromSlash(path))) {
				fix = l.module + "/" + path
			}
		}
		l.problems = append(l.problems, problem{kind: kind, at: at, path: path, fix: fix, from: from})
		return -1
	}
	// A package below a directory named `internal` belongs to the tree around that
	// directory.
	elements := strings.Split(path, "/")
	for i := len(elements) - 1; i >= 0; i-- {
		if elements[i] != "internal" {
			continue
		}
		parent := strings.Join(elements[:i], "/")
		own := l.pkgs[from].path
		if own != parent && !strings.HasPrefix(own, parent+"/") {
			l.problems = append(l.problems, problem{kind: internalOnly, at: at, path: path, text: parent, from: from})
			return -1
		}
		break
	}
	dir := l.root
	if path != l.module {
		dir = filepath.Join(l.root, filepath.FromSlash(strings.TrimPrefix(path, l.module+"/")))
	}
	if known, ok := l.byDir[dir]; ok {
		if l.pkgs[known].state == loading {
			// The package is being loaded: this import closes a circle.
			chain := []place{}
			names := []string{}
			inside := false
			for i, p := range l.stack {
				if p == known {
					inside = true
				}
				if !inside {
					continue
				}
				names = append(names, l.pkgs[p].path)
				if i+1 < len(l.stack) {
					chain = append(chain, l.via[i+1])
				}
			}
			chain = append(chain, at)
			l.problems = append(l.problems, problem{kind: cycle, at: at, path: path, chain: chain, names: names, from: from})
			return -1
		}
		return l.importable(from, at, path, known)
	}
	// The path is written as its directories are named, code point for code point
	// (rulings of 2026-12-13): a disk that takes upper and lower case for the same
	// would find `Shapes` in `shapes` and another would not, and the same holds for the
	// two Unicode forms of a letter, so the names are compared here, and a program
	// that builds on one system builds on all.
	if path != l.module {
		cur, spelled, differs, how := l.root, l.module, false, spelling{}
		for _, element := range strings.Split(strings.TrimPrefix(path, l.module+"/"), "/") {
			entries, err := host.ListDir(cur)
			if err != nil {
				break
			}
			exact, folded := false, []string{}
			for _, e := range entries {
				if !alike(e.Name, element) {
					continue
				}
				// A link to a directory is listed as what it is, a link: it counts
				// as the directory it leads to, as it does when the package is read.
				if !e.Dir && !host.IsDirectory(filepath.Join(cur, e.Name)) {
					continue
				}
				if e.Name == element {
					exact = true
				} else {
					folded = append(folded, e.Name)
				}
			}
			if !exact && len(folded) == 0 {
				differs = false
				break
			}
			if !exact && len(folded) > 1 {
				// Two directories differ from the element, and from each other, by
				// case or the form of a letter alone: neither is the one the path
				// names, and cb cannot tell which was meant.
				shown := []string{}
				for _, name := range folded {
					shown = append(shown, "`"+l.show(filepath.Join(cur, name))+"`")
					how = how.with(spell(element, name))
				}
				l.problems = append(l.problems, problem{kind: notFound, at: at, path: path, text: "cb looked in `" + l.show(filepath.Join(cur, element)) + "`, and the directories there differ from it " + how.alone() + ": " + strings.Join(shown[:len(shown)-1], ", ") + " and " + shown[len(shown)-1], spelt: true, how: how, from: from})
				return -1
			}
			if !exact {
				how = how.with(spell(element, folded[0]))
				element, differs = folded[0], true
			}
			cur, spelled = filepath.Join(cur, element), spelled+"/"+element
		}
		if differs && spelled != path {
			text := "cb looked in `" + l.show(dir) + "`, and the directory is named `" + l.show(cur) + "`"
			if how.formed {
				text += " in another Unicode form"
			}
			if entries, err := host.ListDir(cur); err == nil {
				if names, _ := sources(entries); len(names) == 0 {
					// The directory holds no package: the one below it, if there is
					// one, is what the path may have meant.
					below := []string{}
					for _, other := range l.modulePaths() {
						if strings.HasPrefix(other, spelled+"/") {
							below = append(below, other)
						}
					}
					if how.formed {
						text += "; it holds no comeback source files"
					} else {
						text += ", which holds no comeback source files"
					}
					if len(below) == 1 {
						spelled = below[0]
						text += "; the one package below it is `" + spelled + "`"
					}
				}
			}
			l.problems = append(l.problems, problem{kind: notFound, at: at, path: path, text: text, fix: spelled, spelt: true, how: how, from: from})
			return -1
		}
	}
	names, notes := []string{}, []string{}
	if host.IsDirectory(dir) {
		entries, err := host.ListDir(dir)
		if err != nil {
			l.diags = append(l.diags, fileError("cannot read the directory `"+l.show(dir)+"`", err)...)
			return -1
		}
		names, notes = sources(entries)
	}
	if len(names) == 0 {
		why := "which does not exist"
		if host.IsDirectory(dir) {
			why = "which holds no comeback source files"
		}
		fix, below, empty := "", []string{}, host.IsDirectory(dir)
		all := l.modulePaths()
		if near, ok := Closest(path, all); ok {
			fix = near
		}
		if empty {
			// The directory is there: the packages below it may be what was meant.
			for _, other := range all {
				if strings.HasPrefix(other, path+"/") {
					below = append(below, other)
				}
			}
			if len(below) == 1 {
				fix = below[0]
			}
		}
		l.problems = append(l.problems, problem{kind: notFound, at: at, path: path, text: "cb looked in `" + l.show(dir) + "`, " + why, notes: notes, fix: fix, from: from, empty: empty, below: below})
		return -1
	}
	p := len(l.pkgs)
	l.pkgs = append(l.pkgs, pkg{path: path, dir: dir, shown: l.show(dir), state: loading, at: at, named: true})
	l.byDir[dir] = p
	l.stack = append(l.stack, p)
	l.via = append(l.via, at)
	unread := false
	l.addC(p, true)
	for _, n := range names {
		shown := filepath.Join(l.show(dir), n)
		text, err := l.texts.Read(filepath.Join(dir, n))
		if err != nil {
			l.diags = append(l.diags, readError(shown, err)...)
			unread = true
			continue
		}
		if !l.leave(p, n, text) {
			l.addFile(p, shown, text)
		}
	}
	if len(l.pkgs[p].files) == 0 && !unread {
		l.problems = append(l.problems, problem{kind: noneForTarget, at: at, path: path, from: from, to: p})
	}
	l.follow(p)
	kept := []int{}
	vias := []place{}
	for i, s := range l.stack {
		if s != p {
			kept = append(kept, s)
			vias = append(vias, l.via[i])
		}
	}
	l.stack = kept
	l.via = vias
	return l.importable(from, at, path, p)
}

// spelt returns a path of the module as its directories are named on the disk, where
// each element of it names one directory but for case and the Unicode form of its
// letters; otherwise it returns the path as it is.
func (l *loader) spelt(path string) string {
	if !strings.HasPrefix(path, l.module+"/") {
		return path
	}
	cur, out := l.root, l.module
	for _, element := range strings.Split(path[len(l.module)+1:], "/") {
		entries, err := host.ListDir(cur)
		if err != nil {
			return path
		}
		match := []string{}
		for _, e := range entries {
			if !alike(e.Name, element) || (!e.Dir && !host.IsDirectory(filepath.Join(cur, e.Name))) {
				continue
			}
			if e.Name == element {
				match = []string{e.Name}
				break
			}
			match = append(match, e.Name)
		}
		if len(match) != 1 {
			return path
		}
		cur, out = filepath.Join(cur, match[0]), out+"/"+match[0]
	}
	return out
}

// importable refuses the import of a program: a package named `main` is where a build
// ends.
func (l *loader) importable(from int, at place, path string, p int) int {
	if l.name(p) != "main" {
		return p
	}
	other := place{}
	for _, f := range l.pkgs[p].files {
		if l.files[f].name == "main" {
			other = place{file: f, span: l.files[f].clause}
			break
		}
	}
	l.problems = append(l.problems, problem{kind: importsMain, at: at, path: path, other: other, from: from, to: p})
	return -1
}

func within(root string, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// wrongPath says what is wrong with an import path, or nothing. The second result is
// set for a path that is written from the directory of the file, as `./store`.
func wrongPath(path string) (string, bool) {
	if path == "" {
		return "the path is empty", false
	}
	for _, r := range path {
		if r <= ' ' || r == 0x7f || r == 0xFFFD || strings.ContainsRune("!\"#$%&'()*,:;<=>?[\\]^`{|}", r) {
			return "a path cannot hold the character " + strconv.QuoteRune(r), false
		}
	}
	for _, element := range strings.Split(path, "/") {
		if element == "." || element == ".." {
			return "an import names a package by its whole path, from the module path on, and never from the directory of the file", true
		}
	}
	switch {
	case strings.HasPrefix(path, "/"):
		return "a path names a package from the module path on, not a place on the disk, and does not start with `/`", false
	case strings.HasSuffix(path, "/"):
		return "a path does not end with `/`", false
	case strings.Contains(path, "//"):
		return "a path has no empty element: `//` stands in it", false
	}
	return "", false
}

// modulePaths returns the import paths of the directories of the module that hold
// comeback source files.
func (l *loader) modulePaths() []string {
	paths := []string{}
	pending := []string{l.root}
	for visited := 0; visited < len(pending) && visited < 2000; visited++ {
		dir := pending[visited]
		entries, err := host.ListDir(dir)
		if err != nil {
			continue
		}
		names, _ := sources(entries)
		if len(names) > 0 {
			paths = append(paths, l.pathOf(dir))
		}
		for _, e := range entries {
			if e.Dir && !strings.HasPrefix(e.Name, ".") && !strings.HasPrefix(e.Name, "_") {
				pending = append(pending, filepath.Join(dir, e.Name))
			}
		}
	}
	sort.Strings(paths)
	return paths
}

// Closest returns the candidate closest to a path that names nothing, if one is close
// enough to be what was meant.
func Closest(path string, candidates []string) (string, bool) {
	best, bestDistance, ok := "", 0, false
	limit := min(len(path)/4+1, 3)
	for _, candidate := range candidates {
		d := distance(path, candidate)
		if d > 0 && d <= limit && (!ok || d < bestDistance) {
			best, bestDistance, ok = candidate, d, true
		}
	}
	return best, ok
}

// distance returns the number of single character edits that turn a into b.
func distance(a string, b string) int {
	x, y := []rune(a), []rune(b)
	previous := make([]int, len(y)+1)
	current := make([]int, len(y)+1)
	for j := 0; j <= len(y); j++ {
		previous[j] = j
	}
	for i := 1; i <= len(x); i++ {
		current[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			current[j] = min(previous[j-1]+cost, previous[j]+1, current[j-1]+1)
		}
		for j := 0; j <= len(y); j++ {
			previous[j] = current[j]
		}
	}
	return previous[len(y)]
}

// finish puts the packages in the order they are initialized and reports what was
// found on the way.
func (l *loader) finish(target int, name string) (Program, []diag.Diagnostic) {
	l.addLibraries()
	l.addRuntime()
	// Go's order since its version 1.21, which does not depend on how the files of a
	// program are listed: the packages are sorted by import path, and the first one in
	// that order whose imports are all initialized goes next.
	sorted := []int{}
	for i := range l.pkgs {
		if i != l.runtime {
			sorted = append(sorted, i)
		}
	}
	sort.SliceStable(sorted, func(a, b int) bool { return l.pkgs[sorted[a]].path < l.pkgs[sorted[b]].path })
	position := make([]int, len(l.pkgs))
	done := make([]bool, len(l.pkgs))
	order := []int{}
	// The package `runtime` is there before every other, and needs no turn: it gives no
	// package variable a value and has no `init`. It stands after the packages of the
	// program, so that what those declare keeps its place.
	done[l.runtime] = true
	for len(order) < len(l.pkgs)-1 {
		next := -1
		for _, p := range sorted {
			if done[p] {
				continue
			}
			ready := true
			for _, imp := range l.pkgs[p].imports {
				if imp.Package >= 0 && !done[imp.Package] {
					ready = false
				}
			}
			if ready {
				next = p
				break
			}
		}
		if next < 0 {
			// Only a circle of imports leaves nothing ready, and that is reported.
			for _, p := range sorted {
				if !done[p] {
					next = p
					break
				}
			}
		}
		done[next] = true
		position[next] = len(order)
		order = append(order, next)
	}

	position[l.runtime] = len(order)
	order = append(order, l.runtime)

	// The packages without files that cb holds itself follow, each only when some file
	// imports it.
	held := make([]int, len(builtins))
	for i := range held {
		held[i] = -1
	}
	for _, p := range l.pkgs {
		for _, imp := range p.imports {
			if imp.Package <= -2 {
				held[-2-imp.Package] = 0
			}
		}
	}
	after := len(order)
	for i := range held {
		if held[i] == 0 {
			held[i] = after
			after++
		}
	}

	prog := Program{Module: l.module, Packages: []Package{}, Target: position[target], name: name, Root: l.root, Texts: l.texts}
	if prog.Root == "" {
		prog.Root = l.pkgs[target].dir
	}
	for _, p := range order {
		from := l.pkgs[p]
		out := Package{Path: from.path, Name: l.name(p), Dir: from.shown, Files: from.files, Left: from.left, C: from.c, CLeft: from.cLeft, Held: p == l.runtime || l.isLibrary(p), Imports: []Import{}, Deps: []int{}}
		if from.header > 0 {
			h := l.headers[from.header-1]
			out.Header, out.Uses, out.Name = h.Written, h.Uses, h.Name
			out.File = CFile{Name: filepath.Base(h.File), Shown: h.Shown, Path: h.File}
			if h.Own {
				out.Beside = position[h.From] + 1
			}
			if from.header <= len(l.made) {
				out.Of = l.made[from.header-1]
			}
		}
		if out.Path == "" {
			out.Path = out.Name
		}
		if out.Path == "" {
			out.Path = "main"
		}
		for _, f := range from.files {
			if l.files[f].name != "" {
				out.Clause = l.files[f].clause
				break
			}
		}
		for _, imp := range from.imports {
			if imp.Package <= -2 {
				imp.Package = held[-2-imp.Package]
			} else if imp.Package >= 0 {
				imp.Package = position[imp.Package]
			}
			if imp.Package >= 0 {
				seen := false
				for _, d := range out.Deps {
					seen = seen || d == imp.Package
				}
				if !seen {
					out.Deps = append(out.Deps, imp.Package)
				}
			}
			out.Imports = append(out.Imports, imp)
		}
		prog.Packages = append(prog.Packages, out)
	}
	for i, b := range builtins {
		if held[i] >= 0 {
			prog.Packages = append(prog.Packages, Package{Path: b, Name: b, Files: []int{}, Imports: []Import{}, Deps: []int{}, Builtin: true})
		}
	}

	parts := l.parts()
	prog.Names = []string{}
	for _, f := range l.files {
		if f.held {
			prog.Names = append(prog.Names, f.shown)
			continue
		}
		prog.Names = append(prog.Names, l.builtName(f))
	}
	diags := l.diags
	modStart := l.size
	shownMod := false
	for _, p := range l.problems {
		d, usesMod := l.describe(p, modStart)
		shownMod = shownMod || usesMod
		diags = append(diags, d)
	}
	prog.File = source.Join(parts)
	prog.Shown = prog.File
	if shownMod {
		parts = append(parts, l.mod)
		prog.Shown = source.Join(parts)
	} else if l.hasShown {
		prog.Shown = l.shown
	}
	diag.Sort(diags)
	return prog, diags
}

// parts returns the files of the program.
func (l *loader) parts() []source.File {
	parts := []source.File{}
	for _, f := range l.files {
		if f.held {
			parts = append(parts, source.NewHeld(f.shown, f.text))
		} else {
			parts = append(parts, source.New(f.shown, f.text))
		}
	}
	return parts
}

// builtName returns the name a built program gives a file: its path below the root of
// the module, or its name in its directory when there is no module.
func (l *loader) builtName(f file) string {
	base := filepath.Base(f.shown)
	if !l.hasMod || l.pkgs[f.pkg].dir == "" {
		return base
	}
	rel, err := filepath.Rel(l.root, filepath.Join(l.pkgs[f.pkg].dir, base))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return base
	}
	return filepath.ToSlash(rel)
}

// describe turns what was found about an import into its message. The second result
// says whether the message shows `cb.mod`.
func (l *loader) describe(p problem, modStart int) (diag.Diagnostic, bool) {
	module := diag.Label{Span: source.Span{Start: l.modSpan.Start + modStart, End: l.modSpan.End + modStart}}
	quoted := "`" + p.path + "`"
	replace := func(text string, path string) []diag.Fix {
		return []diag.Fix{{Span: p.at.span, Replacement: strconv.Quote(path), Text: text}}
	}
	if p.path == "C" && (p.kind == noModule || p.kind == notInModule) {
		return diag.Diagnostic{
			Code:    diag.PackageNotFound,
			Message: "there is no package `C`: a program imports a header of C itself",
			Primary: diag.Label{Span: p.at.span, Text: "this is the way in which cgo comes to C"},
			Notes:   []string{"a header is a package whose functions, types and constants have the names that they have in C; a comment above an import holds no code of C"},
			Help: []string{
				"import each header by its path, under a name: with `import std \"stdlib.h\"` the function `abs` is `std.abs`",
				"the types of C, as `c.int`, and the helpers for its strings are in the package `c`: `import \"c\"`",
				"a function that is written in C goes into a `.c` file in the folder of the package",
			},
		}, false
	}
	switch p.kind {
	case badPath:
		d := diag.Diagnostic{
			Code:    diag.BadImportPath,
			Message: "`" + l.textAt(p.at) + "` is not the path of a package",
			Primary: diag.Label{Span: p.at.span, Text: p.text},
			Notes:   []string{"an import path is the module path of the program followed by the directory of the package below the root of the module, with `/` between the elements, as in `\"example.com/app/store\"`"},
		}
		if p.fix != "" {
			d.Fixes = replace("write the whole path of the package", p.fix)
		}
		return d, false
	case standard:
		d := diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "packages of the standard library are not supported yet",
			Primary: diag.Label{Span: p.at.span, Text: quoted + " is a package of the standard library"},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet", "this version of cb builds the packages of one module, and nothing comes with it but the builtin functions and the packages `arena`, `iter`, `runtime`, `sync` and `sync/atomic`"},
		}
		if p.path == "fmt" || p.path == "log" {
			d.Help = []string{"to print a line, call the builtin `println`, which needs no import"}
		}
		return d, false
	case otherModule:
		module.Text = "this program is the module `" + l.module + "`"
		return diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "packages of other modules are not supported yet",
			Primary: diag.Label{Span: p.at.span, Text: quoted + " is not a package of this module"},
			Related: []diag.Label{module},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet", "a path that does not start with the module path of the program names a package of another module, which cb would have to fetch: that arrives with `require` and `cb get`"},
			Help:    []string{"a package of this program is imported as `\"" + l.module + "/...\"`"},
		}, true
	case noModule:
		return diag.Diagnostic{
			Code:    diag.NoModule,
			Message: "package " + quoted + " cannot be found: the program has no `" + ModFile + "`",
			Primary: diag.Label{Span: p.at.span, Text: "a package of the program's own, which is found through its module"},
			Notes: []string{
				"the file `" + ModFile + "` at the root of a program names its module path, and the path of a package is that path followed by its directory; a program without one is one package by itself",
				"cb looked for `" + ModFile + "` in `" + l.show(l.searched) + "` and in every directory above it",
			},
			Help: []string{"create it at the root of the program with `cb mod init <module path>`, as in `cb mod init example.com/app`; a directory `store` below it is then the package `\"example.com/app/store\"`"},
		}, false
	case notInModule:
		module.Text = "the paths of this program's packages start with `" + l.module + "`"
		d := diag.Diagnostic{
			Code:    diag.PackageNotFound,
			Message: "package " + quoted + " does not exist",
			Primary: diag.Label{Span: p.at.span, Text: "this is no package of the module `" + l.module + "`, and none of the standard library"},
			Related: []diag.Label{module},
			Notes:   []string{"an import names a package by its whole path: the module path, then the directory of the package below the root of the module"},
		}
		if p.fix != "" {
			d.Fixes = replace("the directory `"+p.path+"` of this module is the package `"+p.fix+"`", p.fix)
		}
		return d, true
	case notFound:
		module.Text = "the packages of `" + l.module + "` are the directories below this file"
		d := diag.Diagnostic{
			Code:    diag.PackageNotFound,
			Message: "package " + quoted + " does not exist",
			Primary: diag.Label{Span: p.at.span, Text: p.text},
			Related: []diag.Label{module},
			Notes:   []string{"the path of a package is the module path followed by the directory of the package below the root of the module"},
		}
		d.Notes = append(d.Notes, p.notes...)
		if p.spelt {
			how := p.how
			if !how.formed {
				d.Notes = append(d.Notes, "a path is written as its directories are named, letter for letter. A disk that takes upper and lower case for the same letter would find this directory and another would not, so cb compares the names itself: a program that builds on one system builds on all")
			} else {
				if p.fix != "" {
					d.Notes = append(d.Notes, how.points("in the path", "in the name of the directory")+": "+forms)
				}
				d.Notes = append(d.Notes, "a path is written as its directories are named, code point for code point. "+upper(how.disk())+" would find this directory and another would not, so cb compares the names itself: a program that builds on one system builds on all")
			}
			if p.fix != "" {
				d.Fixes = replace("write the path as the directories are named: `"+p.fix+"`", p.fix)
				if how.formed {
					d.Fixes = replace("write the path as the directories are named: `"+p.fix+"`, "+how.as(), p.fix)
					d.Help = []string{"to keep the path as it is written, rename the directory to the name the path writes, code point for code point"}
				}
			} else {
				// Two directories match but for case or form, and only the program's
				// author knows which one was meant.
				d.Help = []string{"write the path as the directory you mean is named; a disk that takes upper and lower case for the same letter cannot hold both, so give the two directories names that differ by more than case"}
				if how.formed {
					d.Help = []string{"write the path as the directory you mean is named, code point for code point; " + how.disk() + " cannot hold both, so give the two directories names that differ by more than that"}
				}
			}
		} else if len(p.below) == 1 {
			d.Fixes = replace("the one package below it is `"+p.fix+"`", p.fix)
			d.Fixes[0].Choice = true
			d.Help = []string{"to keep the path, add a file that starts with `package " + filepath.Base(p.path) + "` to the directory"}
		} else if p.fix != "" {
			d.Fixes = replace("a package of this module with a name close to it is `"+p.fix+"`", p.fix)
			d.Fixes[0].Choice = true
		} else if p.empty {
			d.Help = []string{"add a file that starts with `package " + filepath.Base(p.path) + "` to the directory, or correct the path"}
			if len(p.below) > 0 {
				d.Notes = append(d.Notes, "the packages below it are `"+strings.Join(p.below, "`, `")+"`")
			}
		} else {
			d.Help = []string{"create the directory with a file that starts with `package " + filepath.Base(p.path) + "`, or correct the path"}
		}
		return d, true
	case internalOnly:
		return diag.Diagnostic{
			Code:    diag.InternalPackage,
			Message: "package " + quoted + " is internal to `" + p.text + "`",
			Primary: diag.Label{Span: p.at.span, Text: "imported here by `" + l.pkgs[p.from].path + "`, which is outside `" + p.text + "`"},
			Notes:   []string{"a package below a directory named `internal` can be imported only by the packages of the tree that holds that directory: here `" + p.text + "` and the packages below it"},
			Help:    []string{"use what `" + p.text + "` offers to the packages outside it, or move the package out of `internal` if others are meant to use it"},
		}, false
	case importsMain:
		d := diag.Diagnostic{
			Code:    diag.ImportOfProgram,
			Message: "package " + quoted + " is a program and cannot be imported",
			Primary: diag.Label{Span: p.at.span, Text: "this imports a `package main`"},
			Notes:   []string{"a package named `main` is a program: a build ends in it, and nothing can use it from outside"},
			Help:    []string{"move what both need into a package of its own, and import that from both"},
		}
		if p.other.span.End > p.other.span.Start {
			d.Related = []diag.Label{{Span: p.other.span, Text: "the package is named `main` here"}}
		}
		return d, false
	case cycle:
		names := []string{}
		names = append(names, p.names...)
		names = append(names, p.names[0])
		told := "`" + names[0] + "` imports itself"
		if len(p.names) > 1 {
			told = "`" + names[0] + "` imports `" + names[1] + "`"
			for i := 2; i < len(names); i++ {
				told += ", which imports `" + names[i] + "`"
			}
		}
		d := diag.Diagnostic{
			Code:    diag.ImportCycle,
			Message: "the imports form a circle: " + told,
			Primary: diag.Label{Span: p.at.span, Text: "this import closes the circle"},
			Notes:   []string{"a package is initialized after every package it imports, so the imports of a program can never lead back to where they started"},
			Help:    []string{"move what the packages need of each other into a package that imports none of them"},
		}
		if len(p.names) == 1 {
			d.Help = []string{"a package uses its own names as they are, without an import: remove this one"}
		}
		for i := 0; i+1 < len(p.chain); i++ {
			d.Related = append(d.Related, diag.Label{Span: p.chain[i].span, Text: "`" + names[i] + "` imports `" + names[i+1] + "` here"})
		}
		return d, false
	case noneForTarget:
		return noFile("no file of package "+quoted+" is built for "+l.on.Shown(), p.at.span, true, l.pkgs[p.to].left, l.on), false
	case caseDiffers:
		how := p.how
		d := diag.Diagnostic{
			Code:    diag.ImportCaseDiffers,
			Message: "the import paths " + quoted + " and `" + p.fix + "` differ only " + how.differ(),
			Primary: diag.Label{Span: p.at.span, Text: "this path is written with `" + differing(p.path, p.fix) + "`"},
			Notes: []string{
				"some disks tell `" + differing(p.path, p.fix) + "` and `" + differing(p.fix, p.path) + "` apart as two directories and others, as those of macOS and Windows usually are, take them for one: a program that used both spellings would be two packages on one machine and one package on another",
			},
			Fixes: replace("write the path as `"+p.fix+"`, the spelling the program already uses", p.fix),
		}
		if how.formed {
			form := how.points("in this path", "in the other") + ": " + forms + ". Some disks tell the two forms apart as two names and others, as those of macOS usually do, take them for one"
			if how.cased {
				d.Notes = append(d.Notes, form)
			} else {
				d.Notes = []string{form + ": a program that used both spellings would be two packages on one machine and one package on another"}
			}
			d.Primary.Text = "this path writes `" + nfc.String(how.mine) + "` as " + nfc.Points(how.mine)
			d.Fixes = replace("write the path as `"+p.fix+"`, the spelling the program already uses, "+how.as(), p.fix)
		}
		if p.text != "" {
			head := l.moduleHead(p.path)
			module.Text = "the module path is written `" + p.text + "`"
			d.Message = "the import path " + quoted + " and the module path `" + p.text + "` differ only " + how.differ()
			d.Primary.Text = "this path starts with `" + head + "`"
			d.Related = []diag.Label{module}
			d.Notes = []string{
				"the path of a package starts with the module path exactly as `" + ModFile + "` writes it: upper and lower case letters are different letters in a path",
				"a path that differed from another only by case would name two directories on one disk and one directory on another, as the disks of macOS and Windows usually tell no cases apart",
			}
			if how.formed {
				d.Primary.Text += ", which writes `" + nfc.String(how.mine) + "` as " + nfc.Points(how.mine)
				exactly := "the path of a package starts with the module path exactly as `" + ModFile + "` writes it, code point for code point: "
				if how.cased {
					exactly += "upper and lower case letters are different letters in a path, and "
				}
				d.Notes = []string{
					exactly + how.points("in this path", "in `"+ModFile+"`") + ". " + forms,
					"a path that differed from another only " + how.differ() + " would name two directories on one disk and one directory on another, as the disks of macOS usually take the two for one",
				}
			}
			with := ", with the module path as `" + ModFile + "` has it"
			if p.path[len(head):] != p.fix[len(p.text):] {
				// The directories after the module path are spelt otherwise too.
				with += " and the directories as they are named"
			}
			d.Fixes = replace("write the path as `"+p.fix+"`"+with, p.fix)
			return d, true
		}
		if p.twice {
			d.Related = []diag.Label{{Span: p.other.span, Text: "the same path is written with `" + differing(p.fix, p.path) + "` here"}}
			if how.formed {
				d.Related[0].Text = "the same path writes `" + nfc.String(how.theirs) + "` as " + nfc.Points(how.theirs) + " here"
			}
		}
		return d, false
	}
	shownDir := l.pkgs[p.from].shown
	if shownDir == "" {
		shownDir = "."
	}
	return diag.Diagnostic{
		Code:    diag.PackageClauseDiffers,
		Message: "the files of the directory `" + shownDir + "` name two packages, `" + p.names[0] + "` and `" + p.names[1] + "`",
		Primary: diag.Label{Span: p.at.span, Text: "this file is of package `" + p.names[1] + "`"},
		Related: []diag.Label{{Span: p.other.span, Text: "this one is of package `" + p.names[0] + "`"}},
		Notes:   []string{"a package is a directory: its files all start with the same package clause"},
		Help:    []string{"if the file belongs to another package, move it to a directory of its own"},
		Fixes:   []diag.Fix{{Span: p.at.span, Replacement: p.names[0], Text: "name the package `" + p.names[0] + "` here too"}},
	}, false
}

// differing returns the first element of a path that another path, which differs from
// it only by case, spells otherwise.
func differing(path string, other string) string {
	mine := strings.Split(path, "/")
	theirs := strings.Split(other, "/")
	for i := 0; i < len(mine) && i < len(theirs); i++ {
		if mine[i] != theirs[i] {
			return mine[i]
		}
	}
	return path
}

// textAt returns the source text at a place of the build.
func (l *loader) textAt(at place) string {
	f := l.files[at.file]
	return f.text[at.span.Start-f.start : at.span.End-f.start]
}

// findModule looks for `cb.mod` in a directory and in those above it, and reads it.
func (l *loader) findModule(dir string) []diag.Diagnostic {
	for at := dir; ; {
		path := filepath.Join(at, ModFile)
		if host.Exists(path) && !host.IsDirectory(path) {
			text, err := l.texts.Read(path)
			if err != nil {
				return readError(l.show(path), err)
			}
			l.root = at
			l.mod = source.New(l.show(path), text)
			mod, diags := ParseMod(l.mod)
			if len(diags) > 0 {
				return diags
			}
			l.hasMod = true
			l.module = mod.Path
			l.modSpan = mod.PathSpan
			return []diag.Diagnostic{}
		}
		parent := filepath.Dir(at)
		if parent == at {
			return []diag.Diagnostic{}
		}
		at = parent
	}
}

// Mod is what a `cb.mod` says.
type Mod struct {
	Path     string
	PathSpan source.Span
	Version  string
}

// later has the directives of `cb.mod` that arrive with modules.
var later = []string{"require", "replace", "retract", "exclude", "toolchain"}

// ParseMod reads a `cb.mod`: a line `module <path>` and a line `cb <version>`.
func ParseMod(file source.File) (Mod, []diag.Diagnostic) {
	mod := Mod{}
	diags := []diag.Diagnostic{}
	moduleAt, versionAt := source.Span{}, source.Span{}
	hasModule, hasVersion := false, false
	offset := 0
	for _, line := range strings.SplitAfter(file.Text, "\n") {
		start := offset
		offset += len(line)
		text := line
		if at := strings.Index(text, "//"); at >= 0 {
			text = text[:at]
		}
		words := []source.Span{}
		for i := 0; i < len(text); {
			if text[i] == ' ' || text[i] == '\t' || text[i] == '\r' || text[i] == '\n' {
				i++
				continue
			}
			j := i
			for j < len(text) && text[j] != ' ' && text[j] != '\t' && text[j] != '\r' && text[j] != '\n' {
				j++
			}
			words = append(words, source.Span{Start: start + i, End: start + j})
			i = j
		}
		if len(words) == 0 {
			continue
		}
		whole := source.Span{Start: words[0].Start, End: words[len(words)-1].End}
		word := file.Slice(words[0])
		switch {
		case word == "module":
			switch {
			case hasModule:
				diags = append(diags, diag.Diagnostic{
					Code:    diag.BadModFile,
					Message: "`" + ModFile + "` names the module twice",
					Primary: diag.Label{Span: whole, Text: "a second `module` line"},
					Related: []diag.Label{{Span: moduleAt, Text: "the module is named here"}},
					Notes:   []string{"a `" + ModFile + "` is the root of one module, and names it once"},
					Fixes:   []diag.Fix{{Span: lineOf(file, whole), Replacement: "", Text: "remove the line"}},
				})
			case len(words) != 2:
				d := diag.Diagnostic{
					Code:    diag.BadModFile,
					Message: "the `module` line of `" + ModFile + "` names one path",
					Primary: diag.Label{Span: whole, Text: "expected `module` and the module path, as in `module example.com/app`"},
					Notes:   []string{"the module path is the start of the import path of every package of the program"},
				}
				diags = append(diags, d)
				hasModule = true
				moduleAt = whole
			default:
				path := strings.Trim(file.Slice(words[1]), "\"`")
				hasModule = true
				moduleAt = whole
				mod.Path = path
				mod.PathSpan = words[1]
				if why := wrongModulePath(path); why != "" {
					diags = append(diags, diag.Diagnostic{
						Code:    diag.BadModFile,
						Message: "`" + path + "` cannot be the path of a module",
						Primary: diag.Label{Span: words[1], Text: why},
						Notes:   []string{"a module path is made of elements with `/` between them, each of letters, digits, `.`, `_`, `-` and `~`, as in `example.com/app`; it is the start of the import path of every package of the program"},
					})
				}
			}
		case word == "cb":
			switch {
			case hasVersion:
				diags = append(diags, diag.Diagnostic{
					Code:    diag.BadModFile,
					Message: "`" + ModFile + "` names the language version twice",
					Primary: diag.Label{Span: whole, Text: "a second `cb` line"},
					Related: []diag.Label{{Span: versionAt, Text: "the version is named here"}},
					Fixes:   []diag.Fix{{Span: lineOf(file, whole), Replacement: "", Text: "remove the line"}},
				})
			case len(words) != 2:
				hasVersion = true
				versionAt = whole
				diags = append(diags, diag.Diagnostic{
					Code:    diag.BadModFile,
					Message: "the `cb` line of `" + ModFile + "` names one version",
					Primary: diag.Label{Span: whole, Text: "expected `cb` and the version of the language, as in `cb " + version.Language + "`"},
				})
			default:
				hasVersion = true
				versionAt = whole
				mod.Version = file.Slice(words[1])
				if d, wrong := wrongVersion(mod.Version, words[1]); wrong {
					diags = append(diags, d)
				}
			}
		case word == "go":
			diags = append(diags, diag.Diagnostic{
				Code:    diag.BadModFile,
				Message: "`" + ModFile + "` has no `go` line",
				Primary: diag.Label{Span: whole, Text: "this is a line of a `go.mod`"},
				Notes:   []string{"a `" + ModFile + "` names the version of the comeback language its module is written in, with a line `cb <version>`"},
				Fixes:   []diag.Fix{{Span: whole, Replacement: "cb " + version.Language, Text: "name the version of comeback"}},
			})
			hasVersion = true
			versionAt = whole
		case isLater(word):
			diags = append(diags, diag.Diagnostic{
				Code:    diag.NotImplemented,
				Message: "`" + word + "` lines in `" + ModFile + "` are not supported yet",
				Primary: diag.Label{Span: words[0], Text: "not supported by this version of cb"},
				Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet", "this version of cb builds the packages of one module: what names, fetches or replaces another module arrives with modules"},
				Help:    []string{"a `" + ModFile + "` has two lines for now: `module <path>` and `cb " + version.Language + "`"},
			})
		default:
			diags = append(diags, diag.Diagnostic{
				Code:    diag.BadModFile,
				Message: "`" + ModFile + "` has no line that starts with `" + word + "`",
				Primary: diag.Label{Span: words[0], Text: "expected `module` or `cb`"},
				Notes:   []string{"a `" + ModFile + "` has two lines: `module <path>`, which names the module, and `cb <version>`, which names the version of the language it is written in"},
			})
		}
	}
	end := source.Span{Start: len(file.Text), End: len(file.Text)}
	if !hasModule {
		diags = append(diags, diag.Diagnostic{
			Code:    diag.BadModFile,
			Message: "`" + ModFile + "` does not name its module",
			Primary: diag.Label{Span: source.Span{}, Text: "expected a line `module <path>`"},
			Notes:   []string{"the module path is the start of the import path of every package of the program: with `module example.com/app`, the directory `store` is the package `\"example.com/app/store\"`"},
			Help:    []string{"add the line, or write the file again with `cb mod init <module path>`"},
		})
	}
	if !hasVersion && len(diags) == 0 {
		lead := "\n"
		if strings.HasSuffix(file.Text, "\n") || file.Text == "" {
			lead = ""
		}
		diags = append(diags, diag.Diagnostic{
			Code:    diag.BadModFile,
			Message: "`" + ModFile + "` does not name the version of the language",
			Primary: diag.Label{Span: moduleAt, Text: "the module is named, and the version of comeback it is written in is not"},
			Notes:   []string{"the line `cb <version>` says which rules of the language the module is written to, so that a later cb reads it as it was meant"},
			Fixes:   []diag.Fix{{Span: end, Replacement: lead + "\ncb " + version.Language + "\n", Text: "add the line"}},
		})
	}
	return mod, diags
}

func isLater(word string) bool {
	for _, name := range later {
		if name == word {
			return true
		}
	}
	return false
}

// lineOf widens a span to its whole line, line end included.
func lineOf(file source.File, span source.Span) source.Span {
	line := file.LineOf(span.Start)
	start := file.LineStart(line)
	end := start + len(file.Line(line))
	if end < len(file.Text) && file.Text[end] == '\r' {
		end++
	}
	if end < len(file.Text) && file.Text[end] == '\n' {
		end++
	}
	return source.Span{Start: start, End: end}
}

// wrongModulePath says what is wrong with a module path, or nothing.
func wrongModulePath(path string) string {
	if path == "" {
		return "the path is empty"
	}
	for _, r := range path {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-~/", r)
		if !ok {
			return "a module path cannot hold the character " + strconv.QuoteRune(r)
		}
	}
	for _, element := range strings.Split(path, "/") {
		switch {
		case element == "":
			return "a module path has no empty element, and neither starts nor ends with `/`"
		case strings.HasPrefix(element, "."):
			return "no element of a module path starts with `.`"
		}
	}
	if isStandard(path) {
		first, _, _ := strings.Cut(path, "/")
		return "`" + first + "` is where the paths of the standard library start"
	}
	return ""
}

// wrongVersion checks the version a `cb.mod` asks for against the language this cb
// compiles.
func wrongVersion(text string, at source.Span) (diag.Diagnostic, bool) {
	asked, ok := numbers(text)
	if !ok {
		return diag.Diagnostic{
			Code:    diag.BadModFile,
			Message: "`" + text + "` is not a version of comeback",
			Primary: diag.Label{Span: at, Text: "expected a version such as `" + version.Language + "`"},
			Notes:   []string{"the `cb` line names the version of the language the module is written in: two numbers with a dot between them"},
			Fixes:   []diag.Fix{{Span: at, Replacement: version.Language, Text: "name the version this cb compiles"}},
		}, true
	}
	have, _ := numbers(version.Language)
	if asked[0] > have[0] || asked[0] == have[0] && asked[1] > have[1] {
		return diag.Diagnostic{
			Code:    diag.BadModFile,
			Message: "the module is written in comeback " + text + ", and this cb compiles comeback " + version.Language,
			Primary: diag.Label{Span: at, Text: "a later version of the language than this cb knows"},
			Notes:   []string{"the `cb` line of `" + ModFile + "` names the oldest cb that can build the module"},
			Help:    []string{"build the module with a cb of version " + text + " or later"},
		}, true
	}
	return diag.Diagnostic{}, false
}

// numbers reads a version of two numbers, as `0.1`.
func numbers(text string) ([2]int, bool) {
	out := [2]int{}
	parts := strings.Split(text, ".")
	if len(parts) != 2 {
		return out, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || part == "" || len(part) > 1 && part[0] == '0' || part[0] == '+' {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Init writes the `cb.mod` of a new module into a directory. It returns the path of
// the file, and what is wrong when it could not be written.
func Init(dir string, path string) (string, []diag.Diagnostic) {
	file := filepath.Join(dir, ModFile)
	if why := wrongModulePath(path); why != "" {
		return file, []diag.Diagnostic{{
			Code:      diag.BadModFile,
			Message:   "`" + path + "` cannot be the path of a module",
			Unlocated: true,
			Notes:     []string{why, "a module path is made of elements with `/` between them, each of letters, digits, `.`, `_`, `-` and `~`, as in `example.com/app`"},
		}}
	}
	if host.Exists(file) {
		return file, []diag.Diagnostic{{
			Code:      diag.BadModFile,
			Message:   "`" + file + "` exists already",
			Unlocated: true,
			Notes:     []string{"a directory is the root of one module, and `cb mod init` never writes over a `" + ModFile + "`"},
			Help:      []string{"to rename the module, change its `module` line and the imports that start with the old path"},
		}}
	}
	if err := host.WriteFile(file, "module "+path+"\n\ncb "+version.Language+"\n"); err != nil {
		return file, fileError("cannot write `"+file+"`", err)
	}
	return file, []diag.Diagnostic{}
}
