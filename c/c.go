// Package c holds the source of the package `c` of comeback, which cb compiles with every program that
// imports it: what a string needs to go to C, and to come back from it. The types of C, such as
// `c.int`, stand in the compiler, since their widths follow the target.
//
// The file that ends in `.cb` is comeback. This one only carries it, so that cb is one
// file and needs no other to build a program.
package c

import _ "embed"

// File is one source file of the package.
type File struct {
	Name string // its name, which says what it is built for as the name of any file does
	Text string
}

//go:embed text.cb
var textText string

// Files returns the source files of the package for every target, in the order of their
// names.
func Files() []File {
	return []File{
		{Name: "text.cb", Text: textText},
	}
}
