package mir

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/types"
)

// How a struct goes to a function of C by value depends on the system and on every field: some go in registers, by
// rules that differ from one processor to the next, and others on the stack. clang knows these rules, and LLVM leaves
// them to it. So cb writes a function of C around each call of that kind, which takes the addresses of the structs and
// has nothing but numbers and pointers for its parameters. A function that takes any number of arguments and has its
// body in a header is called in the same way: no other file has it.

// BehindDots reports whether a parameter of a function of C stands for an argument behind its `...`.
func (f Func) BehindDots(i int) bool {
	return f.Dots > 0 && i >= int(f.Dots)-1
}

// ThroughC returns the functions of C that a program calls, or takes the address of, through such a function, by their
// places in Funcs. The place of one in the list, counted from one, names the function around it, so that the emitter
// and what writes the C agree on it.
func ThroughC(p Program) []int32 {
	used := make([]bool, len(p.Funcs))
	use := func(at int32) {
		if at >= 0 && int(at) < len(used) {
			used[at] = true
		}
	}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.NamesFunc() {
					use(s.Func)
				}
			}
			if b.Term.Kind == TermCall {
				use(b.Term.Func)
			}
		}
	}
	list := []int32{}
	for i, f := range p.Funcs {
		// One that nothing uses may be missing in the library, and that is no mistake.
		if used[i] && p.OnlyInC(f) {
			list = append(list, int32(i))
		}
	}
	return list
}

// OnlyInC reports whether only C can call a function.
func (p Program) OnlyInC(f Func) bool {
	return f.Extern != "" && (p.structsByValue(f) || p.InHeader(f) != "")
}

// structsByValue reports whether a function takes or returns a struct of C.
func (p Program) structsByValue(f Func) bool {
	for _, list := range [][]int32{f.Params, f.Results} {
		for _, local := range list {
			if p.Types.CStruct(f.Locals[local].Type) {
				return true
			}
		}
	}
	return false
}

// CalledThroughC returns the functions of a program that C calls and that take or return a struct, by their places in
// Funcs. C calls a function in C in the place of each, which hands the addresses of the structs on. It is numbered
// behind those of ThroughC, so the first of them has the number behind the last of these.
func CalledThroughC(p Program) []int32 {
	list := []int32{}
	for _, at := range CalledByC(p) {
		if p.structsByValue(p.Funcs[at]) {
			list = append(list, at)
		}
	}
	return list
}

// InHeader returns how C names a function of a header that only C can call, and nothing for any other.
func (p Program) InHeader(f Func) string {
	if int(f.Pkg) >= len(p.Packages) || f.Pkg < 0 {
		return ""
	}
	found := ""
	name := f.Name
	// One that takes any number of arguments has the types of a call behind its name.
	if at := strings.Index(name, " ..."); at >= 0 {
		name = name[:at]
	}
	for _, through := range p.Packages[f.Pkg].Through {
		if through.Name != f.Extern {
			continue
		}
		if strings.HasSuffix(name, "."+through.Of) {
			return through.C
		}
		// Two functions of a header may have one symbol.
		if found == "" {
			found = through.C
		}
	}
	return found
}

// StructInHeader returns the struct of a header that a type is or is declared over, and types.Invalid for any other type.
// How a struct goes to a function of C depends on all that the header says of it, so it goes by its name there.
func (p Program) StructInHeader(t types.Type) types.Type {
	for t != types.Invalid && p.Types.Kind(t) == types.KindNamed {
		if pkg := p.Types.Package(t); pkg >= 0 && int(pkg) < len(p.Packages) && p.Packages[pkg].Header != "" {
			return t
		}
		t = p.Types.DeclaredOver(t)
	}
	return types.Invalid
}
