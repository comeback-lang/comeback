package load

import (
	"github.com/comeback-lang/comeback/arena"
	"github.com/comeback-lang/comeback/c"
	"github.com/comeback-lang/comeback/iter"
	"github.com/comeback-lang/comeback/runtime"
	"github.com/comeback-lang/comeback/sync"
	"github.com/comeback-lang/comeback/sync/atomic"
)

// runtimePath is the import path of the package `runtime`, which is part of every
// program whether a file imports it or not.
const runtimePath = "runtime"

// runtimeShown is what the paths of the files of the package `runtime` start with in a
// message: they are in cb and not on the disk.
const runtimeShown = "cb:runtime/"

// runtimePackage returns the place of the package `runtime` among the packages, and
// gives it one the first time. Its files are read when those of the program are, so that
// the files of the program come first in the build.
func (l *loader) runtimePackage() int {
	if l.runtime == 0 {
		// The package that the command line names is there before any other: 0 is
		// never the place of this one.
		l.runtime = len(l.pkgs)
		l.pkgs = append(l.pkgs, pkg{path: runtimePath, state: loaded})
	}
	return l.runtime
}

// addRuntime reads the files of the package `runtime` that are for the target.
func (l *loader) addRuntime() {
	p := l.runtimePackage()
	for _, f := range runtime.Files() {
		if WhyLeftOut(f.Name, f.Text, l.on) != "" {
			continue
		}
		l.addFile(p, runtimeShown+f.Name, f.Text)
		l.files[len(l.files)-1].held = true
	}
	l.follow(p)
}

// libraryPaths has the import paths of the other packages that come with cb. Each is a part
// of the programs that import it.
var libraryPaths = []string{"arena", "c", "iter", "sync", "sync/atomic"}

// IsHeld reports whether an import path is that of a package that comes with cb and has files of comeback.
func IsHeld(path string) bool {
	held := path == "runtime"
	for _, library := range libraryPaths {
		held = held || path == library
	}
	return held
}

// heldFile is a source file that cb holds: its name, and its text.
type heldFile struct {
	name string
	text string
}

// libraryFiles returns the source files of one of these packages.
func libraryFiles(path string) []heldFile {
	files := []heldFile{}
	switch path {
	case "arena":
		for _, f := range arena.Files() {
			files = append(files, heldFile{name: f.Name, text: f.Text})
		}
	case "c":
		for _, f := range c.Files() {
			files = append(files, heldFile{name: f.Name, text: f.Text})
		}
	case "iter":
		for _, f := range iter.Files() {
			files = append(files, heldFile{name: f.Name, text: f.Text})
		}
	case "sync":
		for _, f := range sync.Files() {
			files = append(files, heldFile{name: f.Name, text: f.Text})
		}
	case "sync/atomic":
		for _, f := range atomic.Files() {
			files = append(files, heldFile{name: f.Name, text: f.Text})
		}
	}
	return files
}

// library is one of these packages in a program: its place among the packages, and whether
// its files were read.
type library struct {
	pkg  int
	read bool
}

// libraryPackage returns the place among the packages of the one with this path, which it
// gives it the first time, and whether there is one with this path. Its files are read when
// those of the program are.
func (l *loader) libraryPackage(path string) (int, bool) {
	for _, known := range libraryPaths {
		if known != path {
			continue
		}
		if _, found := l.libraries[path]; !found {
			l.libraries[path] = library{pkg: len(l.pkgs), read: false}
			l.pkgs = append(l.pkgs, pkg{path: path, state: loaded})
		}
		return l.libraries[path].pkg, true
	}
	return 0, false
}

// addLibraries reads the files of those that the program imports, and of those that these
// import. The path of a file starts with `cb:` in a message, as for the package `runtime`.
func (l *loader) addLibraries() {
	for again := true; again; {
		again = false
		for _, path := range libraryPaths {
			lib, imported := l.libraries[path]
			if !imported || lib.read {
				continue
			}
			l.libraries[path] = library{pkg: lib.pkg, read: true}
			again = true
			for _, f := range libraryFiles(path) {
				if WhyLeftOut(f.name, f.text, l.on) != "" {
					continue
				}
				l.addFile(lib.pkg, "cb:"+path+"/"+f.name, f.text)
				l.files[len(l.files)-1].held = true
			}
			l.follow(lib.pkg)
		}
	}
}

// isLibrary reports whether a package of the program is one of these.
func (l *loader) isLibrary(p int) bool {
	lib, found := l.libraries[l.pkgs[p].path]
	return found && lib.pkg == p
}
