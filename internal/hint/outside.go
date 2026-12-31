package hint

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// Outside is what is known of the files that lie beside those of the program, and that another program is built from:
// one for another target, one with the tests, or one of other files of the directory.
type Outside struct {
	// Names has every name that stands in them. What one of them names gets no hint, since the change would leave
	// that file as it is.
	Names map[string]bool
	// Varies has the names of the program that they declare as well, in another way perhaps, and the types that they
	// give a method.
	Varies map[string]bool
	// Others is set where there is such a file and it is no test.
	Others bool
	// Raw is set where one of them, and no test, may have raw pointers or functions of C, and RawOwn where that one is
	// in the package that was named.
	Raw    bool
	RawOwn bool
}

// varying adds to the names of Varies each that is declared with one of them, over any number of steps. What a function
// needs is read from the names that it writes: the type of every expression in it comes from the declaration of one, or
// from what such a declaration names in turn. So a function that writes none of these names needs the same in every
// program that has it.
func (h *program) varying(names map[string]bool) map[string]bool {
	in := map[string]bool{}
	for name, is := range names {
		if is {
			in[name] = true
		}
	}
	for more := len(in) > 0; more; {
		more = false
		for i, n := range h.tree.Nodes {
			own := []int32{}
			switch n.Kind {
			case syntax.NodeTypeSpec, syntax.NodeFuncDecl:
				own = append(own, n.A)
				if t := h.tree.Node(n.B); n.Kind == syntax.NodeTypeSpec && t.Kind == syntax.NodeEnumType {
					for k := 0; k < h.tree.ListLen(t.B); k++ {
						own = h.every(own, h.tree.Node(h.tree.ListAt(t.B, k)).A)
					}
				}
			case syntax.NodeVarSpec:
				own = h.every(own, n.A)
			case syntax.NodeConstDecl:
				// A constant without a value has the one of the line above it.
				for k := 0; k < h.tree.ListLen(n.A); k++ {
					own = h.every(own, h.tree.Node(h.tree.ListAt(n.A, k)).A)
				}
			default:
				continue
			}
			for _, ident := range own {
				if name := h.tree.Name(ident); name != "" && name != "_" && !in[name] && !h.held(n.Span.Start) && h.writes(int32(i), in, false) {
					in[name], more = true, true
				}
			}
		}
	}
	return in
}

// every adds the nodes of a list.
func (h *program) every(nodes []int32, list int32) []int32 {
	for k := 0; k < h.tree.ListLen(list); k++ {
		nodes = append(nodes, h.tree.ListAt(list, k))
	}
	return nodes
}

// writes reports whether one of some names stands in a part of the text. Without body that of a function does not count.
func (h *program) writes(node int32, names map[string]bool, body bool) bool {
	n := h.tree.Node(node)
	if n.Kind == syntax.NodeIdent {
		return names[h.tree.Name(node)]
	}
	for _, child := range h.tree.Children(node) {
		if n.Kind == syntax.NodeFuncDecl && child == n.C && !body {
			continue
		}
		if h.writes(child, names, body) {
			return true
		}
	}
	return false
}

// inferred adds the declared types of the package that was named which the type of a variable is written with. Where the
// declaration has no type, that one need not be named by anything in it: `var Hook = kept{}.hook`.
func (h *program) inferred(list []int32, ident int32) []int32 {
	T := h.info.Types
	for _, o := range h.info.Objects {
		if ident == 0 || o.Ident != ident {
			continue
		}
		in := map[string]bool{}
		file := source.New("", T.String(o.Type))
		toks, _ := syntax.Lex(file)
		for _, t := range toks {
			in[file.Slice(t.Span)] = true
		}
		for at, of := range h.info.Objects {
			if of.Kind == check.ObjType && of.Pkg == h.info.Target && of.Func < 0 && (in[of.Name] || T.Parts(o.Type) > cutPast) {
				list = append(list, int32(at))
			}
		}
	}
	return list
}
