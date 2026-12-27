// Package sync holds the source of the package `sync` of comeback, which cb compiles
// with every program that imports it: what goroutines share beside channels.
//
// The file that ends in `.cb` is comeback. This one only carries it, so that cb is one
// file and needs no other to build a program.
package sync

import _ "embed"

// File is one source file of the package.
type File struct {
	Name string // its name, which says what it is built for as the name of any file does
	Text string
}

//go:embed each.cb
var eachText string

//go:embed each_alone.cb
var eachAloneText string

//go:embed group.cb
var groupText string

//go:embed group_alone.cb
var groupAloneText string

//go:embed sync.cb
var syncText string

// Files returns the source files of the package for every target, in the order of their
// names.
func Files() []File {
	return []File{
		{Name: "each.cb", Text: eachText},
		{Name: "each_alone.cb", Text: eachAloneText},
		{Name: "group.cb", Text: groupText},
		{Name: "group_alone.cb", Text: groupAloneText},
		{Name: "sync.cb", Text: syncText},
	}
}
