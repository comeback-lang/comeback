package build

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/source"
)

// Debugged says what a debugger has to know of a program beside the program itself.
type Debugged struct {
	// Root is the folder, from the root of the file system, below which the files of the program are found under the
	// names that it has for them.
	Root string
	// Held has the files that no disk has, above all those of the packages that come with cb. The path of each starts
	// with `cb:`.
	Held []source.File
}

// ForDebugger compiles a program as Build does, and returns beside it what a debugger has to know of it.
func ForDebugger(opts Options) (Debugged, string, bool) {
	opts.Debug = true
	program, file, diags := built(opts)
	said, ok := Report(file, diags, opts), !diag.Failed(diags)
	if !ok {
		return Debugged{}, said, false
	}
	known := Debugged{Root: program.Root, Held: []source.File{}}
	for _, part := range program.File.Parts() {
		if strings.HasPrefix(part.Path, "cb:") {
			known.Held = append(known.Held, part)
		}
	}
	return known, said, true
}

// besides copies the object files of a program to where the program will lie, and returns their names there. The linker of
// macOS leaves the debug information in them, and writes into the program where each of them is. (dsymutil, which gathers
// it from there, leaves out every type that no variable has, and so most of what an interface value may hold.)
func besides(output string, objects []string) ([]string, []diag.Diagnostic) {
	out := []string{}
	for i, object := range objects {
		to := output + "." + strconv.Itoa(i) + ".o"
		data, err := host.ReadFile(object)
		if err == nil {
			err = host.WriteFile(to, data)
		}
		if err != nil {
			return []string{}, fileError("cannot write `"+to+"`", err)
		}
		out = append(out, to)
	}
	return out, []diag.Diagnostic{}
}
