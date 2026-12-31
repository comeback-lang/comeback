package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Lowering an instance. An instance of a function with type parameters shares its
// syntax, its objects and every table of the checker with its template: the body was
// checked once, with the type parameters as types. Whatever the lowerer reads from
// those tables is therefore read through the functions below, which give it as the
// function being lowered has it: with the type arguments of its instance in place of
// the type parameters, and with the functions that this instance calls in place of
// those that the template names. For a function that is no instance they return what
// the checker recorded. No other file of the package reads the tables themselves,
// which a test holds it to.

// enter says which function the tables are read for: an entry of the checker's
// functions, or a negative number for the values of the package variables.
func (l *lowerer) enter(fi int32) {
	l.from, l.to = l.info.Subst(fi)
	l.root = -1
	if len(l.from) > 0 {
		l.root = l.info.Root(fi)
	}
}

// sub returns a type that the checker recorded as the function being lowered has it.
func (l *lowerer) sub(t types.Type) types.Type {
	if len(l.from) == 0 {
		return t
	}
	return l.info.Types.Subst(t, l.from, l.to)
}

// obj returns an object as the function being lowered has it. A parameter declared
// `inout T`, for a type parameter T that stands for a slice type, is the variable of
// the caller, which is what `inout var` says for a slice; and one declared `x T`, for a
// T that stands for a function type which may change what it captured, is lent for
// reading and never called.
func (l *lowerer) obj(obj int32) check.Object {
	o := l.info.Objects[obj]
	if o.Written {
		for _, c := range l.caps {
			if c.obj == obj && c.led != 0 {
				o.Written = c.toWrite
			}
		}
	}
	if o.Ret != 0 {
		o.Type = l.retType(o)
		return o
	}
	if len(l.from) == 0 || o.Type == types.Invalid {
		return o
	}
	declared := o.Type
	o.Type = l.sub(declared)
	if o.Param {
		o.Whole = o.Whole || l.info.Types.WholeFor(declared, o.Mode, o.Type)
		o.NoCall = o.NoCall || l.info.Types.ReadsFor(declared, o.Mode, o.Type)
	}
	return o
}

// nodeType returns the type of an expression or of a type that is written.
func (l *lowerer) nodeType(node int32) types.Type {
	return l.sub(l.info.TypeOf[node])
}

// conv returns a step of an implicit conversion.
func (l *lowerer) conv(at int32) check.Conv {
	c := l.info.Convs[at]
	c.To = l.sub(c.To)
	return c
}

// selection returns what a selector selects. A method that the template calls
// through a type parameter, because the constraint lists it, is the method that the
// type argument has: one of a declared type, which is called directly, or one that an
// interface type asks for.
func (l *lowerer) selection(at int32) types.Selection {
	T := &l.info.Types
	s := l.info.Selections[at]
	if len(l.from) == 0 {
		return s
	}
	if s.Kind == types.InterfaceSel && s.Recv != types.Invalid && T.IsParam(s.Recv) {
		if to := l.sub(s.Recv); !T.IsParam(to) {
			found := T.MethodOf(to, s.Asked.Name, s.Asked.Pkg)
			if found.Kind != types.MethodSel && found.Kind != types.InterfaceSel {
				broken("a type argument without a method that its constraint lists")
			}
			return l.reached(found)
		}
	}
	s.Type, s.Recv = l.sub(s.Type), l.sub(s.Recv)
	if s.Kind == types.MethodSel {
		// A method of an instance of a type: the instance of the method for the
		// type arguments that the function being lowered gives the type.
		s.Method.Func, s.Method.Sig = l.funcFor(s.Method.Func), l.sub(s.Method.Sig)
	}
	return s
}

// reached returns a method that a lookup found with the function that is compiled for
// it. The methods of an instance of a type with type parameters are found as their
// templates, since the type table does not copy them: the function is the instance
// of the method for the type arguments of the type it was found on.
func (l *lowerer) reached(sel types.Selection) types.Selection {
	if sel.Kind != types.MethodSel || !sel.Method.Generic {
		return sel
	}
	at, ok := l.instAt[check.InstKey(sel.Method.Func, l.info.Types.TypeArgs(sel.Recv))]
	if !ok {
		broken("a method of an instance of a type that the checker did not make")
	}
	sel.Method.Func = at
	return sel
}

// callOf returns what a call expression does, with the function that the function
// being lowered calls there.
func (l *lowerer) callOf(node int32) check.Call {
	c := l.info.Calls[node]
	switch c.Kind {
	case check.CallFunc, check.CallMethod, check.CallValue, check.CallPointer:
		c.Func = l.funcFor(c.Func)
	case check.CallInterface:
		if len(l.from) == 0 {
			break
		}
		// A method called through a type parameter.
		at := l.info.Sel[l.strip(l.tree.Node(node).A)]
		if at == 0 {
			break
		}
		if s := l.info.Selections[at]; s.Kind != types.InterfaceSel || s.Recv == types.Invalid || !l.info.Types.IsParam(s.Recv) {
			break
		}
		switch found := l.selection(at); found.Kind {
		case types.MethodSel:
			c.Kind, c.Func = check.CallMethod, found.Method.Func
		case types.InterfaceSel:
			c.Func = found.Asked.Func
		}
	}
	return c
}

// funcFor returns the entry that the function being lowered has for an entry that its
// template names: its own for a function literal of the template, and for an instance
// that the template asks for with its type parameters, the instance for the type
// arguments they stand for. Every other entry is returned as it is.
func (l *lowerer) funcFor(fi int32) int32 {
	if fi < 0 {
		return fi
	}
	f := l.info.Funcs[fi]
	switch {
	case f.Lit && f.Of == 0 && l.root >= 0:
		if at, ok := l.litCopy[litKey(l.root, fi)]; ok {
			return at
		}
	case f.Of != 0 && f.Open:
		targs := []types.Type{}
		for _, t := range f.TArgs {
			targs = append(targs, l.sub(t))
		}
		at, ok := l.instAt[check.InstKey(f.Of-1, targs)]
		if !ok {
			broken("an instance of a function that the checker did not make")
		}
		return at
	}
	return fi
}

// litKey is the key of the entry that an instance has for a literal of its template.
func litKey(root int32, lit int32) int64 {
	return int64(root)<<32 | int64(lit)
}

// self returns the function being lowered, or one of the literals in it, as its body
// names it: the body of an instance is that of its template, and names the parameters
// and the results of the template, which are read under the type arguments.
func (l *lowerer) self(fi int32) check.Func {
	f := l.info.Funcs[fi]
	if f.Of != 0 && !f.Lit {
		g := l.info.Funcs[f.Of-1]
		f.Params, f.Results, f.Recv = g.Params, g.Results, g.Recv
	}
	return f
}

// origin returns the entry that the objects of a function name as theirs: the
// template, or its literal, for an entry made for an instance.
func (l *lowerer) origin(fi int32) int32 {
	if fi >= 0 && l.info.Funcs[fi].Of != 0 {
		return l.info.Funcs[fi].Of - 1
	}
	return fi
}

// literal returns the entry of the function literal at a node, as the function being
// lowered has it.
func (l *lowerer) literal(node int32) (int32, bool) {
	fi, ok := l.litAt[node]
	if !ok {
		return 0, false
	}
	return l.funcFor(fi), true
}

// standIn has a node lowered as the name of a variable until standOut: a part of the call that a
// goroutine makes, which was computed before. Its type is that of the variable.
func (l *lowerer) standIn(node int32, obj int32, t types.Type) standsFor {
	old := standsFor{at: node, node: l.tree.Nodes[node], ref: l.info.Ref[node], typ: l.info.TypeOf[node]}
	l.tree.Nodes[node] = syntax.Node{Kind: syntax.NodeIdent, Span: old.node.Span}
	l.info.Ref[node], l.info.TypeOf[node] = obj, t
	return old
}

func (l *lowerer) standOut(old standsFor) {
	l.tree.Nodes[old.at], l.info.Ref[old.at], l.info.TypeOf[old.at] = old.node, old.ref, old.typ
}

// instName names an instance as the program writes it, without spaces: `Map[int,string]`.
func (l *lowerer) instName(cf check.Func) string {
	name := l.info.Funcs[cf.Of-1].Name + "["
	for i, t := range cf.TArgs {
		if i > 0 {
			name += ","
		}
		name += l.info.Types.String(t)
	}
	return name + "]"
}

// throughParam reports whether a call is one that the template writes through a type
// parameter, as `x.Stop()` for an x of type T whose constraint lists Stop, and that
// the function being lowered makes to a method of a declared type.
func (l *lowerer) throughParam(node int32) bool {
	return len(l.from) > 0 && l.info.Calls[node].Kind == check.CallInterface && l.callOf(node).Kind == check.CallMethod
}

// listedWhole reports whether a call that the template writes through a type parameter
// passes argument i to a parameter that the constraint lists as the caller's variable:
// one written `inout var`, or `inout T` for a type parameter that stands for a slice
// or an interface type here. What the type argument has may take that parameter by
// `inout`, which implements the listed one: a method of a declared type, or a method
// that an interface type or a closed union lists so. The call is then made as the
// constraint lists it, so that the body means the same for every type argument, as a
// call through an interface value does for every type behind it: the method is lent
// the variable as it is when the call is made, and an argument written after it may
// have changed it.
func (l *lowerer) listedWhole(node int32, i int) bool {
	if len(l.from) == 0 || l.info.Calls[node].Kind != check.CallInterface {
		return false
	}
	at := l.info.Sel[l.strip(l.tree.Node(node).A)]
	if at == 0 {
		return false
	}
	T := &l.info.Types
	s := l.info.Selections[at]
	if s.Kind != types.InterfaceSel || s.Recv == types.Invalid || !T.IsParam(s.Recv) {
		return false
	}
	sig := l.sub(s.Asked.Sig)
	return sig != types.Invalid && T.Kind(sig) == types.KindFunc && i < T.Count(sig) && T.ParamWhole(sig, i)
}
