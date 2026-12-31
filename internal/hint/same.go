package hint

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// What a call lends for writing is out of the reach of everything else until the call is over, and what it lends for
// reading may be a copy. A program can tell the two apart in four ways only, and this file has them: by a raw pointer
// that leads to the place, by the order in which the arguments of a call are read, by the type of a function, which has
// the word `mutating` where a literal lends for writing what it captured and where a parameter is lent to be called, and
// by an `or` in the place itself, which takes a value out or leaves it there as the mode asks: the value ends in another
// place then, and its cleanup runs at another time.

// raws reports whether the package that was named has raw pointers, or functions of C, and whether any package of the
// program has: those that come with cb keep theirs to themselves.
//
// In such a package a mode may tell the reader of what is written through a raw pointer, and keep callers from what a
// value leads to while that is done. So it gets no hint. In the others nothing is said of a parameter. What is lent for
// reading does not change until the call is over, and a small value of any type is handed over as a copy for that
// reason. A raw pointer can change it all the same, and what writes there need not even be called by the function: it may
// be another goroutine that the function waits for, or the cleanup of a value that it ends.
func (h *program) raws() (bool, bool) {
	own, any := false, false
	for _, n := range h.tree.Nodes {
		if n.Kind == syntax.NodeUnsafe && !h.held(n.Span.Start) {
			own, any = own || h.inTarget(n.Span.Start), true
		}
	}
	for _, f := range h.info.Funcs {
		if (f.Unsafe || f.Extern) && f.Decl > 0 && !h.held(h.declared(f)) {
			own, any = own || f.Pkg == h.info.Target, true
		}
	}
	return own, any
}

func (h *program) held(at int) bool {
	return h.tree.File.Part(at).Held
}

// inTarget reports whether a place in the text is in the package that was named.
func (h *program) inTarget(at int) bool {
	for _, file := range h.info.Packages[h.info.Target].Files {
		if int(file) == h.tree.File.Index(at) {
			return true
		}
	}
	return false
}

// cutPast is how many parts a type may have for package types to write all of it.
const cutPast = 200

// boxesFuncs reports whether a program stores a value in an interface or a union whose type is written with a function
// type, as `func()` is and `Box[func()]`, or gives a function with type parameters such a type. It can ask for the type
// while it runs then, and a panic prints it.
func boxesFuncs(p mir.Program) bool {
	tells := func(f mir.Func, o mir.Operand) bool {
		of := o.Type
		if o.Kind == mir.OperandCopy || o.Kind == mir.OperandMove {
			of = mir.PlaceType(p, f, o.Place)
		}
		return of == types.Invalid || p.Types.Parts(of) > cutPast || strings.Contains(p.Types.String(of), "func(")
	}
	for _, f := range p.Funcs {
		if strings.Contains(f.Name, "func(") {
			return true // the type arguments are a part of the name
		}
		for _, block := range f.Blocks {
			if block.Term.Kind == mir.TermPanic && tells(f, block.Term.A) {
				return true
			}
			for _, s := range block.Stmts {
				if s.Kind != mir.StmtAssign {
					continue
				}
				if s.Rv == mir.RvInterface && tells(f, s.A) {
					return true
				}
				if s.Rv == mir.RvBuild && p.Types.Under(mir.PlaceType(p, f, s.Dest)) == types.KindInterface {
					for _, o := range s.Args {
						if tells(f, o) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// literals returns where the function literals of the program are.
func (h *program) literals() []source.Span {
	out := []source.Span{}
	for _, n := range h.tree.Nodes {
		if n.Kind == syntax.NodeFuncLit {
			out = append(out, n.Span)
		}
	}
	return out
}

// inLiteral reports whether a place in the text is in a function literal.
func (h *program) inLiteral(at int) bool {
	for _, span := range h.lits {
		if span.Start <= at && at < span.End {
			return true
		}
	}
	return false
}

// opens reports whether an `or` stands in a part of the text.
func (h *program) opens(at int32) bool {
	if h.tree.Node(at).Kind == syntax.NodeOr {
		return true
	}
	for _, child := range h.tree.Children(at) {
		if h.opens(child) {
			return true
		}
	}
	return false
}

// opensFunc reports whether an `or` of the program gives a value that holds a function, or may. One that is called
// there is taken out when its type is a `mutating func`, and stays when it is not.
func (h *program) opensFunc() bool {
	T := h.info.Types
	for i, n := range h.tree.Nodes {
		if n.Kind != syntax.NodeOr || h.held(n.Span.Start) {
			continue
		}
		if t := h.info.TypeOf[i]; t == types.Invalid || T.HoldsFunc(t) || T.Mentions(t) {
			return true
		}
	}
	return false
}

// marked reports whether a type is a function type without a name, or an optional of one. Such a parameter is a
// `mutating func` in the default mode, and has the type that is written in every other.
func (h *program) marked(t types.Type) bool {
	T := h.info.Types
	if T.Kind(t) == types.KindOptional {
		t = T.Elem(t)
	}
	return T.Kind(t) == types.KindFunc
}

// unsettled reports whether a call may be another one in another program that has it: a name in it is declared there in
// another way. Where open is set the parameter takes values of several types, and every name in the function around the
// call counts, since what is lent has its type from one of them.
func (h *program) unsettled(call int32, open bool) bool {
	if len(h.varies) == 0 {
		return false
	}
	if !open || h.writes(call, h.varies, true) {
		return h.writes(call, h.varies, true)
	}
	at := h.tree.Node(call).Span.Start
	root := h.tree.Node(h.tree.Files[h.tree.File.Index(at)].Root)
	for i := 0; i < h.tree.ListLen(root.A); i++ {
		d := h.tree.Node(h.tree.ListAt(root.A, i))
		if at < d.Span.Start || at >= d.Span.End {
			continue
		}
		for _, child := range h.tree.Children(h.tree.ListAt(root.A, i)) {
			if (d.Kind != syntax.NodeFuncDecl || child != d.A) && h.writes(child, h.varies, true) {
				return true
			}
		}
	}
	return false
}

// mayBeCopied reports whether a value of a type is copied where it is given to a parameter in the default mode, for
// some list of type arguments where the type is one of a function that has type parameters.
func (h *program) mayBeCopied(t types.Type) bool {
	return h.info.Types.IsCopy(t) || h.info.Types.Mentions(t)
}

// plain reports whether nothing runs while an expression is computed that could write a place: it is made of names,
// literals, fields, elements and operators. Where calm is set it cannot panic either, so it has no element, no part of
// a slice, no conversion, no operator that may, and no map, since a key can be a value that cannot be compared.
func (h *program) plain(at int32, calm bool) bool {
	n := h.tree.Node(at)
	switch n.Kind {
	case syntax.NodeNone, syntax.NodeIdent, syntax.NodeInt, syntax.NodeFloat, syntax.NodeRune, syntax.NodeString, syntax.NodeFuncLit:
		return true
	case syntax.NodeSelector:
		return h.plain(n.A, calm)
	case syntax.NodeUnary:
		return n.Op != syntax.Arrow && h.plain(n.A, calm)
	case syntax.NodeCall:
		c := h.info.Calls[at]
		if c.Kind == check.CallConversion && calm {
			return false
		}
		if c.Kind != check.CallConversion && (c.Kind != check.CallBuiltin || c.Builtin != check.BuiltinLen && c.Builtin != check.BuiltinCap && c.Builtin != check.BuiltinMin && c.Builtin != check.BuiltinMax) {
			return false
		}
		for i := 0; i < h.tree.ListLen(n.B); i++ {
			if !h.plain(h.tree.ListAt(n.B, i), calm) {
				return false
			}
		}
		return true
	case syntax.NodeIndex, syntax.NodeSlice, syntax.NodeBinary, syntax.NodeParen, syntax.NodeCompositeLit, syntax.NodeKeyValue:
		if calm && (n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeSlice || n.Kind == syntax.NodeBinary && !calmOperator(n.Op) || n.Kind == syntax.NodeCompositeLit && h.info.Types.Under(h.info.TypeOf[at]) == types.KindMap) {
			return false
		}
		for _, child := range h.tree.Children(at) {
			if n.Kind == syntax.NodeCompositeLit && child == n.A {
				continue // the type
			}
			if !h.plain(child, calm) {
				return false
			}
		}
		return true
	}
	return false
}

// ordered reports whether an argument, or what is called, is done with before the arguments behind it are computed: it
// cannot panic, or it is a call. What it lends is found when the call is made.
func (h *program) ordered(at int32) bool {
	c := h.tree.Node(at)
	return h.plain(at, true) || c.Kind == syntax.NodeCall && (h.info.Calls[at].Kind == check.CallFunc || h.info.Calls[at].Kind == check.CallMethod)
}

// calmOperator reports whether an operator never panics. A division may, a shift by less than nothing, and the
// comparison of two interface values that hold what cannot be compared.
func calmOperator(op syntax.Kind) bool {
	switch op {
	case syntax.Quo, syntax.Rem, syntax.Shl, syntax.Shr, syntax.Equal, syntax.NotEqual:
		return false
	}
	return true
}
