package hint

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Who stores a function in a place of a declared type need not write the name of that type: it is enough to name a
// struct that has a field of it, or a function that has such a parameter. So what other files and other packages may
// store there is told by all the names that lead to the type.

// names is a declaration of package level: the objects that it declares, and those that it says the type of each
// with. The second list has what another package can see of it.
type names struct {
	own     []int32
	refs    []int32
	visible []int32
}

// leadTo reports whether a name that leads to a declared type stands in a file that is out of sight, and whether
// another package can write one.
func (h *program) leadTo(t int32) (bool, bool) {
	decls := h.declarations()
	outside, promised := false, false
	for i := 0; i < 2; i++ {
		in := map[int32]bool{t: true}
		for more := true; more; {
			more = false
			for _, d := range decls {
				list := d.refs
				if i == 1 {
					list = d.visible
				}
				for _, ref := range list {
					for _, own := range d.own {
						if in[ref] && !in[own] {
							in[own], more = true, true
						}
					}
				}
			}
		}
		for at, o := range h.info.Objects {
			if in[int32(at)] && i == 0 {
				outside = outside || h.named[o.Name]
			}
			if in[int32(at)] && i == 1 {
				promised = promised || h.promised(o.Name)
			}
		}
	}
	return outside, promised
}

// declarations returns the declarations of the package that was named.
func (h *program) declarations() []names {
	at := map[int32]int32{} // the objects by the name that declares each
	for i, o := range h.info.Objects {
		if o.Ident != 0 && (o.Kind == check.ObjFunc || o.Pkg == h.info.Target && o.Func < 0) {
			at[o.Ident] = int32(i)
		}
	}
	out := []names{}
	for i, n := range h.tree.Nodes {
		d := names{own: []int32{}, refs: []int32{}, visible: []int32{}}
		switch n.Kind {
		case syntax.NodeTypeSpec:
			d.own = h.declares(d.own, at, n.A)
			d.refs = h.refs(d.refs, n.B, false)
			d.visible = h.refs(d.visible, n.B, true)
		case syntax.NodeVarSpec, syntax.NodeConstSpec:
			for k := 0; k < h.tree.ListLen(n.A); k++ {
				d.own = h.declares(d.own, at, h.tree.ListAt(n.A, k))
			}
			d.refs = h.refs(d.refs, int32(i), false)
			for k := 0; k < h.tree.ListLen(n.A); k++ {
				d.refs = h.inferred(d.refs, h.tree.ListAt(n.A, k))
			}
			d.visible = append(d.visible, d.refs...)
		case syntax.NodeFuncDecl:
			d.refs = h.refs(d.refs, n.B, false)
			if n.D == 0 {
				d.own = h.declares(d.own, at, n.A)
				d.visible = append(d.visible, d.refs...)
			} else {
				// Whoever calls the method has a value of the type first.
				d.own = h.refs(d.own, n.D, false)
				if n.A != 0 && types.Exported(h.tree.Name(n.A)) {
					d.visible = append(d.visible, d.refs...)
				}
			}
		}
		if len(d.own) > 0 {
			out = append(out, d)
		}
	}
	return out
}

func (h *program) declares(own []int32, at map[int32]int32, ident int32) []int32 {
	if o, is := at[ident]; is {
		own = append(own, o)
	}
	return own
}

// refs adds the objects that are named in a part of the text. With visible the fields of a struct are left out that
// have a name of their own which another package cannot write.
func (h *program) refs(list []int32, node int32, visible bool) []int32 {
	n := h.tree.Node(node)
	if n.Kind == syntax.NodeIdent && int(node) < len(h.info.Ref) && h.info.Ref[node] != 0 {
		list = append(list, h.info.Ref[node])
	}
	if visible && n.Kind == syntax.NodeField && n.Flag&syntax.FlagEmbedded == 0 {
		seen := false
		for k := 0; k < h.tree.ListLen(n.A); k++ {
			seen = seen || types.Exported(h.tree.Name(h.tree.ListAt(n.A, k)))
		}
		if !seen {
			return list
		}
	}
	for _, child := range h.tree.Children(node) {
		list = h.refs(list, child, visible)
	}
	return list
}
