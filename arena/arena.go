// Package arena holds the source of the package `arena` of comeback, which cb compiles with
// every program that imports it: values that refer to each other by handles and by Refs.
//
// The file that ends in `.cb` is comeback. This one only carries it, so that cb is one
// file and needs no other to build a program.
package arena

import _ "embed"

// File is one source file of the package.
type File struct {
	Name string // its name, which says what it is built for as the name of any file does
	Text string
}

//go:embed arena.cb
var arenaText string

//go:embed cursor.cb
var cursorText string

//go:embed log.cb
var logText string

// Files returns the source files of the package for every target, in the order of their
// names.
func Files() []File {
	return []File{
		{Name: "arena.cb", Text: arenaText},
		{Name: "cursor.cb", Text: cursorText},
		{Name: "log.cb", Text: logText},
	}
}
