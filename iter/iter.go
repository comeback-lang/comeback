// Package iter holds the source of the package `iter` of comeback, which cb compiles
// with every program that imports it: the types of the functions that a `range` loop
// ranges over.
//
// The file that ends in `.cb` is comeback. This one only carries it, so that cb is one
// file and needs no other to build a program.
package iter

import _ "embed"

// File is one source file of the package.
type File struct {
	Name string // its name, which says what it is built for as the name of any file does
	Text string
}

//go:embed iter.cb
var iterText string

// Files returns the source files of the package for every target, in the order of their
// names.
func Files() []File {
	return []File{
		{Name: "iter.cb", Text: iterText},
	}
}
