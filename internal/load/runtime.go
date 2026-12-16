package load

import "github.com/comeback-lang/comeback/runtime"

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
