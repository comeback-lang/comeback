package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// value lowers an expression that has one value and returns it as an operand. want is
// the type the context gives a constant, or the invalid type when the context gives
// none; an expression that is not a constant keeps its own type.
//
// Where the checker found that the value is stored as an alternative of a wider type,
// a T in a `T?` or a member in its union, the operand is that wider value.
//
// A value of a copy type that is read from what a call lends is copied at once, and the
// place is not lent any longer: in `s.Push(s.Top())` the receiver is free again.
func (l *lowerer) value(node int32, want types.Type) mir.Operand {
	first := l.info.Conv[node]
	if first == 0 {
		return l.unlent(l.plain(node, want), l.span(node))
	}
	o := mir.Operand{}
	if l.conv(first).Kind != check.ConvNone {
		// The expression has its own type here, and the first step says what it becomes.
		o = l.unlent(l.plain(node, types.Invalid), l.span(node))
	}
	return l.wrap(o, first, l.span(node))
}

// looked lowers an expression whose value is only looked at: an operand of a
// comparison. It is value, but for the implicit conversions, which borrow a value
// that a place holds in place of taking it over.
func (l *lowerer) looked(node int32, want types.Type) mir.Operand {
	first := l.info.Conv[node]
	if first == 0 {
		return l.plain(node, want)
	}
	o := mir.Operand{}
	if l.conv(first).Kind != check.ConvNone {
		o = l.plain(node, types.Invalid)
	}
	return l.wrapAs(o, first, true, l.span(node))
}

// plain lowers an expression to its value, before any implicit conversion.
func (l *lowerer) plain(node int32, want types.Type) mir.Operand {
	if v := l.info.ValueOf[node]; v.Kind != constant.Unknown {
		t := want
		if t == types.Invalid || l.info.Types.IsUntyped(t) {
			t = l.typeOf(node)
		}
		return mir.Const(v, t)
	}
	n := l.tree.Node(node)
	if l.info.InPlace[node] {
		// What an `or` found where it is, and only looks at.
		p, t := l.place(node)
		o := mir.Copy(p, t)
		o.Span = n.Span
		return o
	}
	switch n.Kind {
	case syntax.NodeParen:
		return l.value(n.A, want)
	case syntax.NodeFuncLit:
		return l.funcLit(node)
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeInstance:
		if n.Kind == syntax.NodeIndex && l.under(l.typeOf(n.A)) == types.KindMap {
			return l.lookup(node)
		}
		if fi := l.namedFunc(node); fi >= 0 {
			if l.info.Funcs[fi].Extern || l.info.Funcs[fi].Called {
				// Only a `c.Func` is made of a function of C, or of one that C calls: its address.
				if l.never[node] {
					fi = l.codeOf(fi)
				}
				return l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvCode, Func: l.funcAt[fi], Flag: l.never[node]}, n.Span)
			}
			// A function named by its declaration holds nothing.
			return l.closure(l.typeOf(node), l.funcAt[fi], []mir.Arg{}, true, n.Span)
		}
		if l.isMethodValue(node) {
			return l.methodValue(node)
		}
		p, t := l.place(node)
		o := mir.Copy(p, t)
		o.Span = n.Span
		return o
	case syntax.NodeSlice:
		return l.window(node)
	case syntax.NodeCall, syntax.NodeOr, syntax.NodePart:
		results := l.call(node)
		if len(results) != 1 {
			broken("an expression with " + plural(len(results)) + " where one value is needed")
		}
		return results[0]
	case syntax.NodeTypeAssert:
		return l.typeAssert(node)
	case syntax.NodeUnary:
		if n.Op == syntax.Arrow {
			return l.receiveExpr(node)
		}
		return l.unary(node)
	case syntax.NodeGoValue:
		return l.goValue(node)
	case syntax.NodeBinary:
		return l.binary(node)
	case syntax.NodeCompositeLit:
		return l.composite(node)
	}
	broken("an expression of the kind " + n.Kind.String())
	return mir.Operand{}
}

func plural(n int) string {
	if n == 0 {
		return "no values"
	}
	return "several values"
}

// A path is a place on the way to being used: the expressions in it have been
// computed, and its indices have not been checked yet.
//
// The two are apart for the sake of memory safety. A check is only worth something
// when no code of the program runs between it and the use of the place, because that
// code may make the slice shorter: in `s.items[i] = s.reset()` the index is in range
// before the call and may be out of range after it. So what a statement needs is
// computed first, in the order it is written, and every place is then checked right
// where it is used.
type path struct {
	root  mir.Place
	typ   types.Type // of the root
	steps []step
	// cap is set, in place of root, for a path that starts at a variable of a function
	// around the literal being lowered: the parameter that stands for the captured
	// place is found when the path is whole. at is where the program names the variable.
	cap int32
	at  source.Span
}

// step is one field or one index of a path, the place as it is under another name for
// its type, or what a pointer in the place owns.
type step struct {
	as    types.Type  // when valid: the type the place is seen as, and nothing else is set
	deref bool        // what the pointer owns, when the place holds a pointer; nothing else is set
	field int         // the field, or -1 for an index
	index mir.Operand // the index: a constant, or a temporary of type int
	at    source.Span // the index expression
	whole source.Span // the expression that is indexed, with its index
}

// path lowers an expression that names a variable or a part of one, as far as
// computing what it is made of. An expression that only has a value (a call, a
// literal) is put in a temporary, which is then the root.
func (l *lowerer) path(node int32) path {
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeParen:
		return l.path(n.A)
	case syntax.NodeUnary:
		if n.Op == syntax.And {
			return l.found(n.A)
		}
		if n.Op == syntax.Mul {
			// `*p`: what the pointer owns.
			return l.base(n.A)
		}
	case syntax.NodeIdent:
		if l.info.ValueOf[node].Kind != constant.Unknown {
			break
		}
		obj := l.info.Ref[node]
		if l.namedFunc(node) >= 0 {
			break // a function used as a value
		}
		if obj == 0 || l.obj(obj).Kind != check.ObjVar {
			broken("the name `" + l.tree.Name(node) + "` used as a variable")
		}
		if l.foreign(obj) {
			return path{cap: obj, at: n.Span, typ: l.obj(obj).Type, steps: []step{}}
		}
		return path{root: l.variable(obj), typ: l.obj(obj).Type, steps: []step{}}
	case syntax.NodeSelector:
		if l.info.ValueOf[node].Kind != constant.Unknown {
			break
		}
		if l.isMethodValue(node) {
			break // a method used as a value
		}
		sel := l.selection(l.info.Sel[node])
		if sel.Kind != types.FieldSel {
			broken("a selector that is not a field")
		}
		p := l.base(n.A)
		for _, field := range sel.Path {
			p.steps = append(p.steps, step{field: int(field)})
		}
		if f, ok := l.borrowing(node); ok {
			// What a field of a view borrows is a place of its own, which stays where it
			// is when the view is given another one: it is found here, and not when the
			// path is used.
			at, _ := l.commit(p)
			o := l.led(at, l.borrowIn(f), false, n.Span)
			return path{root: o.Place, typ: o.Type, steps: []step{}}
		}
		return p
	case syntax.NodeIndex:
		if l.info.ValueOf[node].Kind != constant.Unknown || l.under(l.typeOf(n.A)) == types.KindMap {
			break // a constant, or what a map holds under a key: a value, not a place
		}
		if l.namedFunc(node) >= 0 {
			break // a function with its type arguments, used as a value
		}
		p := l.path(n.A)
		index := mir.Operand{}
		if v := l.info.ValueOf[n.B]; v.Kind != constant.Unknown {
			i, _ := constant.ToInt(v)
			index = mir.Int(int64(i.Uint64()))
		} else {
			index = l.index(n.B)
		}
		p.steps = append(p.steps, step{field: -1, index: index, at: l.span(n.B), whole: l.span(node)})
		return p
	case syntax.NodeOr:
		if l.info.InPlace[node] {
			return l.orPlace(node, false)
		}
	case syntax.NodeCall:
		// A conversion of a copy type yields a value of its own. A value of a move
		// type has one owner, so a place seen through another name for its type is
		// the place itself: `delete(M(t.m), k)` deletes from `t.m`, also when `t.m`
		// never held an entry and has no header that the two could share, and
		// `len(Names(t.list))` reads the slice where it is. The same holds for a
		// function seen under a type that takes by `inout var` what it takes by `inout`.
		// So does a part of what the expression made, as in `Names(mk().list)`: it stays
		// a part of that. The whole of what the expression made is a value, which
		// conversion gives a temporary of its new type.
		T := &l.info.Types
		if l.info.ValueOf[node].Kind == constant.Unknown && l.callOf(node).Kind == check.CallConversion && l.tree.ListLen(n.B) == 1 {
			arg := l.tree.ListAt(n.B, 0)
			if T.Relabels(l.typeOf(arg), l.typeOf(node)) && !T.IsCopy(l.typeOf(arg)) && l.sameValue(arg) && (l.placeUnder(arg) || l.partUnder(arg)) {
				p := l.path(arg)
				p.steps = append(p.steps, step{as: l.typeOf(node)})
				return p
			}
		}
	}
	if l.lentPlace(node) {
		// What a call lends is a place like a variable: what it becomes is the affair of
		// the one who asks for the path.
		o := l.plain(node, types.Invalid)
		return path{root: o.Place, typ: o.Type, steps: []step{}}
	}
	// A path is read, written or lent, and never used up: a value of a move type that
	// the expression read from a place stays there.
	o := l.value(node, types.Invalid)
	if o.Kind == mir.OperandCopy && l.info.Types.IsBorrow(o.Type) {
		return path{root: o.Place, typ: o.Type, steps: []step{}} // an optional of a place
	}
	root := l.view(o, n.Span)
	if at := root.Root; l.isLiteral(node) && !l.info.Types.HasZero(o.Type) && len(root.Proj) == 0 && !l.f.Locals[at].Dependent && !l.f.Locals[at].Carried && !l.f.Locals[at].Ref {
		l.literals[at] = at
	}
	return path{root: root, typ: o.Type, steps: []step{}}
}

// takenFrom returns the place that a part is taken out of, in `Two{f: one(), g: other()}.f`.
// The literal is made at zero and filled, and a panic in between frees what it has. Where a
// part of one of its parts is taken out, that part is freed in pieces, and a piece behind
// a pointer cannot be reached while the pointer is still zero. So the piece is taken out
// of a value of its own, which is there only once every part has its value: the literal is
// moved into it first. A literal that is only looked at stays where it was made.
func (l *lowerer) takenFrom(o mir.Operand) mir.Place {
	at, literal := l.literals[o.Place.Root]
	if o.Place.Global || !literal || len(o.Place.Proj) < 2 {
		return o.Place
	}
	if at == o.Place.Root {
		t := l.f.Locals[at].Type
		at = l.temp(t, l.f.Locals[at].Span)
		l.dieWith(at, o.Place.Root)
		l.use(mir.LocalPlace(at), mir.Copy(mir.LocalPlace(o.Place.Root), t), l.f.Locals[at].Span)
		l.literals[o.Place.Root] = at
	}
	return mir.Place{Root: at, Proj: o.Place.Proj}
}

// dieWith gives a local that was just made the place of another one in the innermost
// scope, where that is: the two end one after the other, and what one of them holds dies
// when the value of the other would have.
func (l *lowerer) dieWith(local int32, other int32) {
	in := l.scopes[len(l.scopes)-1].locals
	last := len(in) - 1
	for i := 0; i < last && in[last] == local; i++ {
		if in[i] != other {
			continue
		}
		for j := last; j > i+1; j-- {
			in[j] = in[j-1]
		}
		in[i+1] = local
		return
	}
}

// isLiteral reports whether an expression is a literal, with or without parentheses and
// conversions around it.
func (l *lowerer) isLiteral(node int32) bool {
	for {
		node = l.strip(node)
		n := l.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeCompositeLit:
			return true
		case n.Kind != syntax.NodeCall || l.info.ValueOf[node].Kind != constant.Unknown || l.callOf(node).Kind != check.CallConversion || l.tree.ListLen(n.B) != 1:
			return false
		}
		node = l.tree.ListAt(n.B, 0)
	}
}

// found lowers the place that is written under a `&`: a place of the program, or what an
// `or` finds in one.
func (l *lowerer) found(node int32) path {
	if inner := l.strip(node); l.tree.Node(inner).Kind == syntax.NodeOr && !l.info.Held[inner] {
		return l.orPlace(inner, false)
	}
	return l.path(node)
}

// placeUnder reports whether an expression is a place, or a place seen through
// conversions between names for one type: `Bag(Bag2(b))` is `b`.
func (l *lowerer) placeUnder(node int32) bool {
	T := &l.info.Types
	if l.isPlace(node) {
		return true
	}
	node = l.strip(node)
	n := l.tree.Node(node)
	if n.Kind != syntax.NodeCall || l.info.ValueOf[node].Kind != constant.Unknown || l.callOf(node).Kind != check.CallConversion || l.tree.ListLen(n.B) != 1 {
		return false
	}
	arg := l.tree.ListAt(n.B, 0)
	return T.Relabels(l.typeOf(arg), l.typeOf(node)) && !T.IsCopy(l.typeOf(arg)) && l.sameValue(arg) && l.placeUnder(arg)
}

// partUnder reports whether an expression is a part of something, of a place or of what
// the expression made, or such a part seen through conversions between names for one type:
// `Names(mk().list)`.
func (l *lowerer) partUnder(node int32) bool {
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	if l.info.ValueOf[node].Kind != constant.Unknown {
		return false
	}
	switch n.Kind {
	case syntax.NodeSelector:
		return l.namedFunc(node) < 0 && !l.isMethodValue(node)
	case syntax.NodeIndex:
		return l.namedFunc(node) < 0 && l.under(l.typeOf(n.A)) != types.KindMap
	case syntax.NodeUnary:
		return n.Op == syntax.Mul
	case syntax.NodeCall:
		if l.callOf(node).Kind != check.CallConversion || l.tree.ListLen(n.B) != 1 {
			return false
		}
		arg := l.tree.ListAt(n.B, 0)
		return T.Relabels(l.typeOf(arg), l.typeOf(node)) && !T.IsCopy(l.typeOf(arg)) && l.sameValue(arg) && l.partUnder(arg)
	}
	return false
}

// sameValue reports whether the argument of a conversion goes into it as the value it
// is: the checker recorded no conversion for it, or only conversions between names for
// one interface type, as for the `s` of `MyShape(s)` with `type MyShape Shape`, and the
// step of a function to a type that asks its callers for more, as for the `f` of
// `(mutating func() int)?(f)`, which change nothing of the value.
func (l *lowerer) sameValue(node int32) bool {
	T := &l.info.Types
	from := l.typeOf(node)
	for at := l.info.Conv[node]; at != 0; at = l.conv(at).Next {
		conv := l.conv(at)
		if conv.Kind == check.ConvFunc && T.Relabels(from, conv.To) {
			from = conv.To
			continue
		}
		if conv.Kind != check.ConvInterface || !T.IsDynamic(from) || T.Underlying(from) != T.Underlying(conv.To) {
			return false
		}
		from = conv.To
	}
	return true
}

// base lowers the expression that a field or a method is selected on, or that `*` is
// written before: fields and methods are reached through a pointer, so the path goes on
// to what the pointer owns when the expression is one.
func (l *lowerer) base(node int32) path {
	if l.under(l.typeOf(node)) == types.KindRaw {
		return l.pointee(l.onlyRead(node, types.Invalid), l.span(node))
	}
	p := l.path(node)
	p.steps = append(p.steps, step{deref: true})
	return p
}

// ownMethod reports whether a method that was selected on an expression of a raw
// pointer type is one of that type itself, `type Handle unsafe.Ptr[T]` with a method
// on `Handle`: it is called on the pointer, and nothing is reached through it.
func (l *lowerer) ownMethod(node int32, sel types.Selection) bool {
	return sel.Kind == types.MethodSel && len(sel.Path) == 0 && sel.Recv == l.typeOf(node)
}

// selected lowers the expression a method is selected on: as base does, but for a
// method of a raw pointer type itself.
func (l *lowerer) selected(node int32, sel types.Selection) path {
	if l.under(l.typeOf(node)) == types.KindRaw && l.ownMethod(node, sel) {
		return l.path(node)
	}
	return l.base(node)
}

// pointee returns the place a raw pointer points at: a temporary that stands for it,
// as a borrow stands for a place. The value of the pointer is read once, here; nothing
// is lent and nothing is tested, so two such places never meet in the ownership
// checker, also where they are one place.
func (l *lowerer) pointee(pointer mir.Operand, span source.Span) path {
	T := &l.info.Types
	pointer = l.fix(pointer, span)
	elem := T.Elem(T.Underlying(pointer.Type))
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: elem, Ref: true, Dependent: true, Span: span})
	local := int32(len(l.f.Locals) - 1)
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvPointee, Dest: mir.LocalPlace(local), A: pointer, Mut: true, Span: span})
	return path{root: mir.LocalPlace(local), typ: elem, steps: []step{}}
}

// pathFor lowers the place a borrow stands for. write is set when the borrow is made to
// write through.
func (l *lowerer) pathFor(node int32, write bool) path {
	outer := l.writes
	l.writes = write
	p := l.path(node)
	l.writes = outer
	return p
}

// commit checks the indices of a path and returns the place, with its type. No code
// of the program may run between this and the use of the place.
func (l *lowerer) commit(p path) (mir.Place, types.Type) {
	T := &l.info.Types
	if p.cap != 0 {
		p = l.resolve(p)
	}
	place, t := p.root, p.typ
	for _, s := range p.steps {
		if s.as != types.Invalid {
			t = s.as
			continue
		}
		if s.deref || (s.field >= 0 && T.Points(t)) {
			// A field of what a pointer or a shared value leads to is reached through
			// it, also where the pointer is an embedded field on the way.
			if T.Points(t) {
				place, t = mir.Through(*T, place, t)
			}
			if s.deref {
				continue
			}
		}
		u := T.Underlying(t)
		if s.field >= 0 {
			place = mir.Field(place, s.field)
			t = T.Field(u, s.field).Type
			continue
		}
		elem := types.Uint8
		if T.Kind(u) != types.KindString {
			elem = T.Elem(u)
		}
		if s.index.Kind == mir.OperandConst {
			if T.Kind(u) != types.KindArray {
				// The checker compared a constant index only with the length of an array.
				l.check(mir.PanicIndex, s.index, l.length(place, t, s.whole), s.at)
			}
			i, _ := constant.ToInt(s.index.Value)
			place = mir.IndexConst(place, int64(i.Uint64()))
		} else {
			l.check(mir.PanicIndex, s.index, l.length(place, t, s.whole), s.at)
			place = mir.Index(place, s.index.Place.Root)
		}
		t = elem
	}
	return place, t
}

// place lowers an expression that names a variable or a part of one, and returns the
// place with its type, checked and ready for use.
func (l *lowerer) place(node int32) (mir.Place, types.Type) {
	return l.commit(l.path(node))
}

// index lowers an index or a bound to an `int` held in a temporary.
func (l *lowerer) index(node int32) mir.Operand {
	span := l.span(node)
	o := l.onlyRead(node, types.Int)
	if l.info.Types.Underlying(o.Type) != types.Int {
		return l.compute(types.Int, mir.Stmt{Rv: mir.RvConvert, A: o}, span)
	}
	o.Type = types.Int
	if o.Kind == mir.OperandConst {
		return o
	}
	local := l.temp(types.Int, span)
	l.use(mir.LocalPlace(local), o, span)
	return mir.Copy(mir.LocalPlace(local), types.Int)
}

// onlyRead lowers a value on the way to a place: an index, or a raw pointer. The place may be
// lent to be written, and what leads to it is read all the same.
func (l *lowerer) onlyRead(node int32, want types.Type) mir.Operand {
	outer := l.writes
	l.writes = false
	o := l.value(node, want)
	l.writes = outer
	return o
}

// condition lowers the condition of an `if` or a `for`. What it makes on the way is
// over before control divides, so that each way starts with nothing left behind.
func (l *lowerer) condition(node int32) mir.Operand {
	l.open(false)
	cond := l.value(node, types.Bool)
	if plain := l.operand(cond); plain.Type != cond.Type {
		// A condition of a bool type with a cleanup method: what it says is kept as
		// a plain bool, since a value the condition made is cleaned up before
		// control divides.
		kept := l.temp(plain.Type, l.span(node))
		l.use(mir.LocalPlace(kept), plain, l.span(node))
		cond = mir.Copy(mir.LocalPlace(kept), plain.Type)
	}
	l.close(l.span(node))
	return cond
}

// calls reports whether evaluating an expression may run code of the program, which
// could change a variable an earlier operand named.
func (l *lowerer) calls(node int32) bool {
	n := l.tree.Node(node)
	if n.Kind == syntax.NodeOr && l.tree.Node(n.C).Kind == syntax.NodeBlock {
		return true // the block may run anything
	}
	if n.Kind == syntax.NodeCall {
		call := l.callOf(node)
		pure := call.Kind == check.CallConversion
		if call.Kind == check.CallBuiltin {
			switch call.Builtin {
			case check.BuiltinLen, check.BuiltinCap, check.BuiltinMin, check.BuiltinMax, check.BuiltinSame:
				pure = true
			}
		}
		if !pure {
			return true
		}
	}
	for _, child := range l.tree.Children(node) {
		if l.calls(child) {
			return true
		}
	}
	return false
}

// first returns the left operand of an operation, fixed when evaluating the right
// operand could change it.
func (l *lowerer) first(node int32, want types.Type, right int32) mir.Operand {
	x := l.value(node, want)
	if l.calls(right) {
		return l.read(x, l.span(node))
	}
	return x
}

// length returns the length of what a place holds: an array, a slice or a string.
func (l *lowerer) length(p mir.Place, t types.Type, span source.Span) mir.Operand {
	T := &l.info.Types
	u := T.Underlying(t)
	if T.Kind(u) == types.KindArray {
		return mir.Int(T.Len(u))
	}
	return l.compute(types.Int, mir.Stmt{Rv: mir.RvLen, A: mir.Copy(p, t)}, span)
}

// A cut is a window on its way to being made: what it is cut from and its bounds are
// computed, in the order they are written, and nothing is compared with the length
// yet, since computing a bound may change the length.
type cut struct {
	node  int32
	from  path
	low   mir.Operand
	high  mir.Operand
	write bool // elements are written through the window
}

// cut lowers `x[low:high]` as far as computing x and the bounds. write says that elements are
// written through the window.
func (l *lowerer) cut(node int32, write bool) cut {
	n := l.tree.Node(node)
	c := cut{node: node, from: l.pathFor(n.A, write), low: mir.Int(0), write: write}
	if n.B != 0 {
		c.low = l.index(n.B)
	}
	if n.C != 0 {
		c.high = l.index(n.C)
	}
	return c
}

// window lowers `x[low:high]`.
func (l *lowerer) window(node int32) mir.Operand {
	return l.slice(l.cut(node, false))
}

// bounds finds the place a cut is taken from and compares the bounds with the length.
// It returns the place and the two bounds.
func (l *lowerer) bounds(c cut) (mir.Place, mir.Operand, mir.Operand) {
	n := l.tree.Node(c.node)
	low, high := c.low, c.high
	base, t := l.commit(c.from)
	size := l.length(base, t, n.Span)
	if n.C != 0 {
		l.check(mir.PanicSliceHigh, high, size, l.span(n.C))
	} else {
		high = size
	}
	if n.B != 0 {
		l.check(mir.PanicSliceLow, low, high, l.span(n.B))
	}
	return base, low, high
}

// slice compares the bounds of a cut with the length and makes the window. No code of
// the program may run between this and the use of the window.
func (l *lowerer) slice(c cut) mir.Operand {
	T := &l.info.Types
	node := c.node
	span := l.span(node)
	base, low, high := l.bounds(c)
	result := l.typeOf(node)
	if T.Under(result) != types.KindString && T.Under(result) != types.KindSlice {
		broken("a window of the type " + T.String(result))
	}
	if l.shortens(node) {
		broken("a slice that is made shorter where it is, outside an assignment to it")
	}
	window := l.compute(result, mir.Stmt{Rv: mir.RvWindow, Base: base, A: low, B: high, Mut: c.write}, span)
	if T.Under(result) == types.KindSlice {
		// A window of a slice covers elements that the slice owns. A window of a
		// string is a string, which shares its bytes.
		l.f.Locals[window.Place.Root].Dependent = true
	}
	return window
}

// shortens reports whether a node is the `s[:n]` of `s = s[:n]`, which makes a slice
// shorter where it is: the slice stays the owner it was.
func (l *lowerer) shortens(node int32) bool {
	return l.tree.Node(node).Kind == syntax.NodeSlice && l.info.Aux[node] == 1
}

// shorten makes the slice in a place shorter where it is, to the length high.
func (l *lowerer) shorten(base mir.Place, high mir.Operand, span source.Span) {
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvWindow, Dest: base, Base: base, A: mir.Int(0), B: high, Flag: true, Span: span})
}

var unaryOps = map[syntax.Kind]mir.Op{syntax.Sub: mir.OpNeg, syntax.Not: mir.OpNot, syntax.Xor: mir.OpCompl}

func (l *lowerer) unary(node int32) mir.Operand {
	n := l.tree.Node(node)
	if n.Op == syntax.And || n.Op == syntax.Mul {
		// A borrow where a value is read, or what a pointer owns: what the place holds.
		p, pt := l.place(node)
		return mir.Copy(p, pt)
	}
	t := l.typeOf(node)
	x := l.value(n.A, t)
	if n.Op == syntax.Add {
		return x
	}
	op, ok := unaryOps[n.Op]
	if !ok {
		broken("the unary operator " + n.Op.String())
	}
	return l.compute(t, mir.Stmt{Rv: mir.RvUnary, Op: op, A: x}, n.Span)
}

var binaryOps = map[syntax.Kind]mir.Op{
	syntax.Add: mir.OpAdd, syntax.Sub: mir.OpSub, syntax.Mul: mir.OpMul, syntax.Quo: mir.OpDiv, syntax.Rem: mir.OpRem,
	syntax.And: mir.OpAnd, syntax.Or: mir.OpOr, syntax.Xor: mir.OpXor, syntax.AndNot: mir.OpAndNot,
	syntax.Shl: mir.OpShl, syntax.Shr: mir.OpShr,
	syntax.Equal: mir.OpEq, syntax.NotEqual: mir.OpNe, syntax.Less: mir.OpLt, syntax.LessEqual: mir.OpLe,
	syntax.Greater: mir.OpGt, syntax.GreaterEqual: mir.OpGe,
}

func (l *lowerer) binary(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	t := l.typeOf(node)
	if n.Op == syntax.LogicalAnd || n.Op == syntax.LogicalOr {
		// The right operand is evaluated only when the left one does not decide.
		// The sides of a bool type with a cleanup method are read, and the result is
		// computed as a plain bool: it becomes a value of that type where both ways
		// meet, as the result of `c + d` is one.
		plain := t
		if !T.IsCopy(t) {
			plain = T.Underlying(t)
		}
		side := func(node int32) mir.Operand {
			o := l.operand(l.value(node, t))
			o.Type = plain
			return o
		}
		result := l.temp(plain, span)
		l.use(mir.LocalPlace(result), side(n.A), span)
		right, done := l.block(), l.block()
		if n.Op == syntax.LogicalAnd {
			l.branch(mir.Copy(mir.LocalPlace(result), plain), right, done, span)
		} else {
			l.branch(mir.Copy(mir.LocalPlace(result), plain), done, right, span)
		}
		l.cur = right
		// What the right operand makes is over where it has been computed: the other
		// way never made it.
		l.open(false)
		l.use(mir.LocalPlace(result), side(n.B), span)
		l.close(l.span(n.B))
		l.jump(done, span)
		l.cur = done
		if plain != t {
			made := l.temp(t, span)
			o := mir.Copy(mir.LocalPlace(result), plain)
			o.Type = t
			l.use(mir.LocalPlace(made), o, span)
			return mir.Copy(mir.LocalPlace(made), t)
		}
		return mir.Copy(mir.LocalPlace(result), t)
	}
	op, ok := binaryOps[n.Op]
	if !ok {
		broken("the binary operator " + n.Op.String())
	}
	switch op {
	case mir.OpShl, mir.OpShr:
		return l.shift(op, t, l.first(n.A, t, n.B), n.B, span)
	case mir.OpEq, mir.OpNe, mir.OpLt, mir.OpLe, mir.OpGt, mir.OpGe:
		if l.info.Aux[node] == 1 && (l.isNone(n.A) || l.isNone(n.B)) {
			// A comparison with `none` asks which alternative an optional is.
			other := n.A
			if l.isNone(n.A) {
				other = n.B
			}
			if inner := l.strip(other); l.tree.Node(inner).Kind == syntax.NodeTypeAssert && l.info.Conv[other] == 0 && l.info.Conv[inner] == 0 {
				return l.asked(inner, op == mir.OpNe, t)
			}
			return l.absent(l.value(other, types.Invalid), op == mir.OpNe, t, span)
		}
		// The operands have one type: that of the side that is not an untyped constant.
		operands := l.nodeType(n.A)
		if T.IsUntyped(operands) || operands == types.Invalid {
			operands = l.typeOf(n.B)
		}
		x := l.looked(n.A, operands)
		if l.calls(n.B) {
			x = l.read(x, l.span(n.A))
		}
		y := l.looked(n.B, operands)
		return l.compare(op, t, x, y, span)
	}
	x := l.first(n.A, t, n.B)
	y := l.value(n.B, t)
	return l.arithmetic(op, t, x, y, l.span(n.B), span)
}

// arithmetic adds `x op y` for an arithmetic operator, with the check a division needs.
func (l *lowerer) arithmetic(op mir.Op, t types.Type, x mir.Operand, y mir.Operand, divisor source.Span, span source.Span) mir.Operand {
	T := &l.info.Types
	if (op == mir.OpDiv || op == mir.OpRem) && T.IsInteger(T.Underlying(t)) {
		zero := y.Kind == mir.OperandConst && constant.ToFloat(y.Value) == 0
		if y.Kind != mir.OperandConst || zero {
			y = l.fix(y, span)
			l.check(mir.PanicDivide, y, mir.Operand{}, divisor)
		}
	}
	return l.compute(t, mir.Stmt{Rv: mir.RvBinary, Op: op, A: x, B: y}, span)
}

// shift adds `x << count` or `x >> count`.
func (l *lowerer) shift(op mir.Op, t types.Type, x mir.Operand, count int32, span source.Span) mir.Operand {
	y := l.count(count, span)
	return l.compute(t, mir.Stmt{Rv: mir.RvBinary, Op: op, A: x, B: y}, span)
}

// count lowers the count of a shift. A count of a signed type is checked: it must not
// be negative.
func (l *lowerer) count(node int32, span source.Span) mir.Operand {
	T := &l.info.Types
	ct := l.nodeType(node)
	if T.IsUntyped(ct) || ct == types.Invalid {
		ct = types.Uint
	}
	y := l.operand(l.value(node, ct))
	if y.Kind != mir.OperandConst && !T.IsUnsigned(T.Underlying(y.Type)) {
		y = l.fix(y, span)
		l.check(mir.PanicShift, y, mir.Operand{}, l.span(node))
	}
	return y
}

// conversion lowers `T(x)` for an x that is not a constant.
func (l *lowerer) conversion(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	to := l.typeOf(node)
	x := l.value(l.tree.ListAt(n.B, 0), types.Invalid)
	if T.Relabels(x.Type, to) {
		// The same values under another name, or the same function under a type that
		// asks its callers for more, or optionals of such values. A value of a copy
		// type that becomes one of a move type, as `Fd(n)` of an int where `Fd` has a
		// cleanup method, is a value of its own from here on. It is copied first, so
		// that giving it away does not take `n` with it, and it is held in a temporary
		// of its new type, so that it is cleaned up as that type wherever it dies:
		// also when nothing takes it, as in `use(&Fd(n))`.
		if T.IsCopy(x.Type) && !T.IsCopy(to) {
			x = l.fix(x, n.Span)
			x.Type = to
			local := l.temp(to, n.Span)
			l.use(mir.LocalPlace(local), x, n.Span)
			return mir.Copy(mir.LocalPlace(local), to)
		}
		if T.HasCleanup(to) && x.Type != to && l.isTemp(x) && !l.bits(x.Place) {
			// A value of a move type that the expression made, as `Row(mk())` or
			// `Gen(one)`, and that becomes one of a type with a cleanup method, is
			// moved to a temporary of its new type for the same reason: the temporary
			// of the type it had would die as that, and the method would never run
			// for it. A place, as in `len(Row(xs))`, is left where it is: what uses
			// the value decides whether it is only read or taken. So is a window, as
			// in `len(Row(xs[1:]))`: its temporary only borrows what it shows.
			x.Type = to
			local := l.temp(to, n.Span)
			l.use(mir.LocalPlace(local), x, n.Span)
			return mir.Copy(mir.LocalPlace(local), to)
		}
		if T.CleanedHeld(x.Type, to) && l.isTemp(x) && !l.bits(x.Place) {
			// An optional that the expression made, as `Ck?(mk())`, and that becomes
			// one of a type with a cleanup method is moved to a temporary of its new
			// type for the same reason: the temporary of the type it had would die as
			// that, and the method would never run for what it holds. A place is left
			// where it is: what uses the value decides whether it is only read or
			// taken.
			x.Type = to
			local := l.temp(to, n.Span)
			l.use(mir.LocalPlace(local), x, n.Span)
			return mir.Copy(mir.LocalPlace(local), to)
		}
		x.Type = to
		return x
	}
	return l.compute(to, mir.Stmt{Rv: mir.RvConvert, A: x}, n.Span)
}

// composite lowers a composite literal into a temporary.
func (l *lowerer) composite(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	t := l.typeOf(node)
	u := T.Underlying(t)
	result := mir.LocalPlace(l.temp(t, span))
	count := l.tree.ListLen(n.B)
	// part returns the node that holds the value of element i.
	part := func(i int) (int32, int32) {
		e := l.tree.ListAt(n.B, i)
		if en := l.tree.Node(e); en.Kind == syntax.NodeKeyValue {
			return e, en.B
		}
		return e, e
	}
	// The parts of a value with a cleanup method are all computed before the room for
	// them is made. A part can leave the function, as `parse(s) or return` does, and
	// what is freed then is what was built: a cleanup method never sees the room of a
	// value that was not finished.
	staged := []mir.Operand{}
	first := T.Kind(u) == types.KindStruct && T.ZeroCleans(t) ||
		(T.Kind(u) == types.KindArray || T.Kind(u) == types.KindSlice) && T.ZeroCleans(T.Elem(u))
	switch T.Kind(u) {
	case types.KindStruct:
		for i := 0; first && i < count; i++ {
			e, v := part(i)
			field := i
			if e != v {
				field = int(l.info.Aux[e])
			}
			f := T.Field(u, field)
			l.neverComesBack(v, l.waysToField(t, f.Name))
			if T.Lent(f) {
				staged = append(staged, l.lentTo(f, v))
			} else {
				staged = append(staged, l.fix(l.value(v, f.Type), l.span(v)))
			}
		}
		l.use(result, mir.Zero(t), span)
		for i := 0; i < count; i++ {
			e, v := part(i)
			field := i // by position, unless the element names its field
			if e != v {
				field = int(l.info.Aux[e])
			}
			f := T.Field(u, field)
			l.neverComesBack(v, l.waysToField(t, f.Name))
			switch {
			case first:
				l.fill(mir.Field(result, field), staged[i], l.span(v))
			case T.Lent(f):
				l.fill(mir.Field(result, field), l.lentTo(f, v), l.span(v))
			default:
				l.fill(mir.Field(result, field), l.value(v, f.Type), l.span(v))
			}
		}
	case types.KindArray, types.KindSlice:
		elem := T.Elem(u)
		for i := 0; first && i < count; i++ {
			_, v := part(i)
			staged = append(staged, l.fix(l.value(v, elem), l.span(v)))
		}
		if T.Kind(u) == types.KindArray {
			l.use(result, mir.Zero(t), span)
		} else {
			size := mir.Int(int64(l.info.Aux[node]))
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMakeSlice, Dest: result, A: size, B: size, Span: span})
		}
		// An element with an index is put there, and one without follows the element
		// before it.
		at := int64(0)
		for i := 0; i < count; i++ {
			e, v := part(i)
			if e != v {
				index, _ := constant.ToInt(l.info.ValueOf[l.tree.Node(e).A])
				at = int64(index.Uint64())
			}
			if first {
				l.fill(mir.IndexConst(result, at), staged[i], l.span(v))
			} else {
				l.fill(mir.IndexConst(result, at), l.value(v, elem), l.span(v))
			}
			at++
		}
	case types.KindMap:
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMakeMap, Dest: result, Span: span})
		for i := 0; i < count; i++ {
			e := l.tree.Node(l.tree.ListAt(n.B, i))
			key := l.fix(l.value(e.A, T.Key(u)), e.Span)
			value := l.fix(l.value(e.B, T.Elem(u)), e.Span)
			l.fill(l.entry(result, t, key, l.span(e.A), e.Span, true), value, e.Span)
		}
	default:
		broken("a literal of the type " + T.String(t))
	}
	return mir.Copy(result, t)
}

// entry returns the place of the entry of a map under a key, creating the entry when
// the map has none. at is where the program wrote the key. With fresh the value of an
// entry that is there is given up, and the caller stores the first value of the place.
func (l *lowerer) entry(m mir.Place, t types.Type, key mir.Operand, at source.Span, span source.Span, fresh bool) mir.Place {
	T := &l.info.Types
	if key.Kind == mir.OperandConst && T.HasCleanup(key.Type) {
		// A key of a type with a cleanup method, written as a constant, is a value
		// the statement makes: held in a temporary, it moves to the map, and is freed
		// where the map has the key already, as a key that a variable gave is.
		key = mir.Copy(l.hold(key, at), key.Type)
	}
	l.hashable(key, at)
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: T.Elem(T.Underlying(t)), Ref: true, Dependent: true, Span: span})
	ref := mir.LocalPlace(int32(len(l.f.Locals) - 1))
	// The map takes the key over: it keeps it in a new entry.
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMapEntry, Dest: ref, Base: m, A: l.give(key), Flag: fresh, Span: span})
	return ref
}
