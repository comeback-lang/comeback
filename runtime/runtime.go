// Package runtime holds the source of the package `runtime` of comeback, which is part of
// every program that cb builds: the values of the panics that a failed check raises, and
// the interface `runtime.Error` by which a program knows them.
//
// The files that end in `.cb` are comeback. This one only carries them, so that cb is one
// file and needs no other to build a program.
package runtime

import _ "embed"

// File is one source file of the package.
type File struct {
	Name string // its name, which says what it is built for as the name of any file does
	Text string
}

//go:embed chan.cb
var chanText string

//go:embed crew.cb
var crewText string

//go:embed error.cb
var errorText string

//go:embed lock.cb
var lockText string

//go:embed lock_alone.cb
var lockAloneText string

//go:embed panic.cb
var panicText string

//go:embed sched.cb
var schedText string

//go:embed stop.cb
var stopText string

//go:embed system_darwin.cb
var darwinText string

//go:embed system_linux.cb
var linuxText string

//go:embed tables.cb
var tablesText string

//go:embed unwind.cb
var unwindText string

// Files returns the source files of the package for every target, in the order of their
// names.
func Files() []File {
	return []File{
		{Name: "chan.cb", Text: chanText},
		{Name: "crew.cb", Text: crewText},
		{Name: "error.cb", Text: errorText},
		{Name: "lock.cb", Text: lockText},
		{Name: "lock_alone.cb", Text: lockAloneText},
		{Name: "panic.cb", Text: panicText},
		{Name: "sched.cb", Text: schedText},
		{Name: "stop.cb", Text: stopText},
		{Name: "system_darwin.cb", Text: darwinText},
		{Name: "system_linux.cb", Text: linuxText},
		{Name: "tables.cb", Text: tablesText},
		{Name: "unwind.cb", Text: unwindText},
	}
}
