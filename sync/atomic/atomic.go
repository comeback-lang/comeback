// Package atomic holds the source of the package `sync/atomic` of comeback, which cb compiles
// with every program that imports it: numbers and flags that many goroutines change.
//
// The file that ends in `.cb` is comeback. This one only carries it, so that cb is one
// file and needs no other to build a program.
package atomic

import _ "embed"

// File is one source file of the package.
type File struct {
	Name string // its name, which says what it is built for as the name of any file does
	Text string
}

//go:embed atomic.cb
var atomicText string

// Files returns the source files of the package for every target, in the order of their
// names.
func Files() []File {
	return []File{{Name: "atomic.cb", Text: atomicText}}
}
