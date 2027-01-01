// Package lldb holds what cb gives the debugger LLDB: how the values of a comeback program are shown, its goroutines,
// and where it stops for a panic.
//
// The file `comeback.py` is Python, which LLDB reads. This one only carries it, so that cb is one file.
package lldb

import _ "embed"

// Name is how the file is called that LLDB reads. Python knows the module by it.
const Name = "comeback.py"

//go:embed comeback.py
var text string

// Text returns what stands in the file.
func Text() string { return text }
