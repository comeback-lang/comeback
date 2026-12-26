package rtir

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/target"
)

// CFunction is a function of the C library as the module of a program declares it for
// the support routines and for the code the emitter writes by itself.
type CFunction struct {
	Name     string
	Result   string   // the type it returns as LLVM writes it, `void` for none
	Params   []string // the types of its parameters
	Variadic bool     // it takes more arguments after those
	Text     string   // the whole declaration, without the word `declare`
}

// emitted lists the functions of C that the emitter declares by itself, outside the
// groups: the release of memory, and the two calls it makes under the address
// sanitizer.
var emitted = []string{declFree, "void @__asan_unpoison_memory_region(ptr, i64)", "void @__asan_poison_memory_region(ptr, i64)"}

// ErrnoFunction returns the declaration of the function of C that yields the address
// of `errno` on a target, which is how each C library lets a program reach the
// variable: `__error` on macOS, and `__errno_location` on Linux and in wasi-libc.
func ErrnoFunction(on target.Target) string {
	if target.Or(on).System == "darwin" {
		return "ptr @__error()"
	}
	return "ptr @__errno_location()"
}

// CFunctions returns the functions of C that a module built for a target may declare
// without the program naming them, by name. A module holds one declaration of a
// function: a program that declares one of these with `extern` gets this declaration,
// and its own must pass the same values. The functions of LLVM itself, whose names
// start with `llvm.`, are no names of C and are left out. What only a program that starts
// goroutines declares is among them, also for one that starts none: a declaration that is
// right does not become wrong with the first `go` statement.
func CFunctions(on target.Target) map[string]CFunction {
	on = target.Or(on)
	on.Threads = !on.WASI
	texts := []string{}
	for _, g := range Groups(on) {
		texts = append(texts, g.Declares...)
	}
	texts = append(texts, emitted...)
	texts = append(texts, ErrnoFunction(on))
	out := map[string]CFunction{}
	for _, text := range texts {
		at := strings.Index(text, " @")
		open := strings.Index(text, "(")
		shut := strings.LastIndex(text, ")")
		if at < 0 || open < at || shut < open {
			continue
		}
		f := CFunction{Name: text[at+2 : open], Result: text[:at], Params: []string{}, Text: text}
		if strings.HasPrefix(f.Name, "llvm.") {
			continue
		}
		for _, p := range strings.Split(text[open+1:shut], ",") {
			p = strings.TrimSpace(p)
			switch p {
			case "":
			case "...":
				f.Variadic = true
			default:
				f.Params = append(f.Params, p)
			}
		}
		out[f.Name] = f
	}
	return out
}

// Reserved reports whether name is one that a program cannot declare with `extern`,
// because the module of a program defines it, or because it is known to be no function:
// `main`, where the system starts the program; `__main_void`, where a module
// of WebAssembly starts; `__stack_low`, a variable the linker of WebAssembly gives a
// module, which the routines read for the low end of the stack; `environ`, `stdin`, `stdout`
// and `stderr`, variables of the C library, with `__stdoutp`, the name of the third on
// macOS; and `__executable_start` and `_mh_execute_header`, with which the linkers
// of Linux and macOS mark where a program starts in memory. The answer is the same for every
// target, so that a program that builds for one builds for the others. Every other
// name the module defines holds a dot, which no name of comeback and no declaration
// with `extern` can hold; a test reads the text of the routines and holds the list to
// it.
func Reserved(name string) bool {
	switch name {
	case "main", "__main_void", "environ", "stdin", "stdout", "stderr", "__stdoutp", "__stack_low", "__executable_start", "_mh_execute_header":
		return true
	}
	return false
}
