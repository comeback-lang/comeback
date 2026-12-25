package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers the functions that lend their caller a place: those whose `from` clause
// stands behind a result that is no function value (check.Info.Lends).
//
// Such a function returns a borrow (types.KindBorrow), alone or in an optional or a result.
// A call of it yields that value in a temporary, and nothing but the forms that open an
// optional or a result ever sees it: what the borrow leads to is given a local at once, one
// that stands for a place or that holds a window, as a variable declared with `&` has. From
// there on the place is lowered like any other.

// lentType returns the type of what a function that lends yields: the borrow, in the optional
// or the result that the function is declared to return.
func (l *lowerer) lentType(cf check.Func) types.Type {
	T := &l.info.Types
	held := l.lentOf(cf)
	t := T.Borrow(held, l.info.LendsToWrite(cf), l.info.LendsWindow(cf, held))
	if T.Lends(cf.Sig)&types.LendsMaybe != 0 {
		t = T.Optional(t)
	}
	if cf.Fails {
		t = T.Result(t, l.sub(cf.Err))
	}
	return t
}

// lentOf returns the type of the place that a function lends.
func (l *lowerer) lentOf(cf check.Func) types.Type {
	return l.info.Lent(cf, l.obj(cf.Results[0]).Type)
}

// passTo returns how a value goes to a parameter of a function, or to its receiver. The one
// that a function lends a place of is lent where it is, a value of a copy type too: what the
// function returns is a part of it. A slice is lent as one is everywhere else, by its bits,
// since its elements are where they are: but for a function that may return the place of the
// slice itself. A view is copied: what is returned is a part of what it borrows, and only
// `from &p` says that it may be a part of the view.
func (l *lowerer) passTo(cf check.Func, obj int32) mir.PassKind {
	pass := l.passOf(obj)
	viewed := l.yieldsView(cf)
	if pass == mir.PassInout || l.info.Source(cf) != obj || !viewed && !l.info.Lends(cf) {
		return pass
	}
	t := l.obj(obj).Type
	if l.info.Types.HoldsBorrow(t) && !l.fromSelf(cf) {
		return pass
	}
	if l.under(t) == types.KindSlice {
		if viewed && !l.info.Types.RefersToSlice(l.obj(cf.Results[0]).Type) {
			return pass
		}
		if held := t; !viewed && (l.lentOf(cf) != held || l.info.LendsWindow(cf, held)) {
			return pass
		}
	}
	return mir.PassRef
}

// yieldsView reports whether a function returns a view, or a value that may hold one.
func (l *lowerer) yieldsView(cf check.Func) bool {
	if len(cf.Results) != 1 || l.info.Source(cf) == 0 {
		return false
	}
	t := l.obj(cf.Results[0]).Type
	return t != types.Invalid && l.info.Types.HoldsBorrow(t)
}

// fromSelf reports whether the `from` clause of a function names the variable that holds a
// view, as `from &p` does.
func (l *lowerer) fromSelf(cf check.Func) bool {
	return l.info.Types.Lends(cf.Sig)&types.LendsSelf != 0
}

// clause returns where the `from` clause of a function stands, or where one would.
func (l *lowerer) clause(cf check.Func) source.Span {
	if cf.Decl == 0 || cf.Lit {
		return source.Span{}
	}
	sig := l.tree.Node(l.tree.Node(cf.Decl).B)
	if sig.Kind != syntax.NodeSignature {
		return source.Span{}
	}
	if sig.E != 0 {
		return l.tree.Node(sig.E).Span
	}
	return source.Span{Start: sig.Span.End, End: sig.Span.End}
}

// borrowing returns the field of a view that an expression reads, when the field borrows
// what it was given, and whether that is so.
func (l *lowerer) borrowing(node int32) (types.Field, bool) {
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	if n.Kind != syntax.NodeSelector || l.info.Sel[node] == 0 {
		return types.Field{}, false
	}
	of := l.typeOf(n.A)
	if of == types.Invalid || !T.IsView(of) {
		return types.Field{}, false
	}
	sel := l.selection(l.info.Sel[node])
	if sel.Kind != types.FieldSel || len(sel.Path) != 1 {
		return types.Field{}, false
	}
	f := T.Field(T.Underlying(of), int(sel.Path[0]))
	return f, T.Lent(f)
}

// borrowIn returns the type of the borrow that such a field holds.
func (l *lowerer) borrowIn(f types.Field) types.Type {
	T := &l.info.Types
	return T.Borrow(f.Type, false, T.LentBits(f))
}

// lentTo lowers what a field of a view that borrows is given: the borrow of the place that
// an expression names, or the zero value of the borrow for `none`, `[]T{}` and `map[K]V{}`.
func (l *lowerer) lentTo(f types.Field, value int32) mir.Operand {
	b := l.borrowIn(f)
	inner := l.strip(value)
	if n := l.tree.Node(inner); l.isNone(value) || n.Kind == syntax.NodeCompositeLit && l.tree.ListLen(n.B) == 0 {
		return mir.Zero(b)
	}
	span := l.span(value)
	place := mir.Place{}
	if window, cuts := l.windowUnder(inner); cuts {
		place = l.slice(l.cut(window)).Place
	} else {
		place, _ = l.commit(l.pathFor(value, false))
	}
	into := mir.LocalPlace(l.temp(b, span))
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: into, Base: place, Span: span})
	return mir.Copy(into, b)
}

// looks reports whether a value is passed to be read where it is.
func looks(pass mir.PassKind) bool {
	return pass == mir.PassLend || pass == mir.PassRef
}

// lentCall returns the function that a call expression calls, when it lends the caller a
// place, and whether that is so.
func (l *lowerer) lentCall(node int32) (check.Func, bool) {
	if l.tree.Node(node).Kind != syntax.NodeCall {
		return check.Func{}, false
	}
	c := l.callOf(node)
	if (c.Kind != check.CallFunc && c.Kind != check.CallMethod) || c.Func < 0 {
		return check.Func{}, false
	}
	cf := l.info.Funcs[c.Func]
	return cf, l.info.Lends(cf)
}

// lentPlace reports whether an expression is the place that a call lends: the call, or the
// `or` that takes the place out of an optional or a result. It is the rule of the checker
// (see lentAt there).
func (l *lowerer) lentPlace(node int32) bool {
	node = l.strip(node)
	n := l.tree.Node(node)
	if n.Kind == syntax.NodeOr {
		_, ok := l.lentCall(l.strip(n.A))
		return ok && l.info.Aux[node] != check.OrFallback
	}
	cf, ok := l.lentCall(node)
	return ok && !cf.Fails && l.info.Types.Lends(cf.Sig)&types.LendsMaybe == 0
}

// writesLent reports whether what a call lends is written through. The checker found it from
// everything that is done to the place.
func (l *lowerer) writesLent(call int32) bool {
	obj := l.info.Implicit[l.strip(call)]
	if obj != 0 && l.obj(obj).ReadOnly {
		// A function that is called there, in a place that is lent for reading, is one that
		// changes nothing it captured.
		return false
	}
	return l.writes || obj != 0 && l.obj(obj).Written
}

// led binds a local to what a borrow leads to, and returns it. The borrow is in the place p,
// and has the type b.
func (l *lowerer) led(p mir.Place, b types.Type, write bool, span source.Span) mir.Operand {
	T := &l.info.Types
	held := T.Elem(b)
	if !T.HoldsBits(b) {
		local := l.stand(mir.Lent(p), held, write, span)
		l.leads[local] = true
		return mir.Copy(mir.LocalPlace(local), held)
	}
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: held, Dependent: true, Span: span})
	local := int32(len(l.f.Locals) - 1)
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(local), Base: mir.Lent(p), Mut: write, Span: span})
	l.leads[local] = true
	return mir.Copy(mir.LocalPlace(local), held)
}

// unlent returns a value that is read from a place which a call lends, copied out of there
// where its type is copied. Every other value is returned as it is.
func (l *lowerer) unlent(o mir.Operand, span source.Span) mir.Operand {
	if o.Kind != mir.OperandCopy || o.Place.Global || !l.info.Types.IsCopy(o.Type) {
		return o
	}
	if !l.leads[o.Place.Root] {
		return o
	}
	return mir.Copy(l.hold(o, span), o.Type)
}

// says adds, after a call that yields a borrow, the statement that says what is borrowed: the
// place that the call was lent for the parameter which the `from` clause names.
func (l *lowerer) says(t mir.Term) {
	if t.Kind != mir.TermCall || !l.prog.Funcs[t.Func].LendsPlace(l.info.Types) {
		return
	}
	T := l.info.Types
	callee := l.prog.Funcs[t.Func]
	arg := t.Args[callee.From-1]
	span := t.Span
	if arg.Value.Span.End > arg.Value.Span.Start {
		span = arg.Value.Span
	}
	base := arg.Value.Place
	if T.HoldsBorrow(callee.Locals[callee.Params[callee.From-1]].Type) && !callee.FromSelf {
		base = mir.Lent(base) // what the view borrows, and nothing of the view
	}
	l.emit(mir.Stmt{Kind: mir.StmtHeld, Dest: t.Dests[0], Base: base, Mut: T.Writes(T.Borrowed(callee.Locals[callee.Results[0]].Type)), Span: span})
}

// lentResult returns the value of a call that lends a place, which the call put in the local
// dest: the place, or the optional or the result that holds the borrow, where the form around
// the call opens it. Everywhere else such a value has a copy of what is lent.
func (l *lowerer) lentResult(node int32, cf check.Func, dest int32, span source.Span) mir.Operand {
	T := &l.info.Types
	t := l.f.Locals[dest].Type
	if T.Kind(t) == types.KindBorrow {
		o := l.led(mir.LocalPlace(dest), t, l.writesLent(node), span)
		o.Span = span
		return o
	}
	if l.info.Aux[node] == check.CallOpened {
		return mir.Copy(mir.LocalPlace(dest), t)
	}
	plain := l.obj(cf.Results[0]).Type
	if cf.Fails {
		plain = l.resultType(cf)
	}
	result := mir.LocalPlace(l.temp(plain, span))
	l.release(dest)
	absent, present, done := l.block(), l.block(), l.block()
	l.split(dest, t, []int32{absent, present}, span)
	l.cur = absent
	l.build(result, mir.AltAbsent, l.taken(dest, t, mir.AltAbsent, span), span)
	l.over(dest, span)
	l.jump(done, span)
	l.cur = present
	l.build(result, mir.AltPresent, l.takenOut(node, dest, t, mir.AltPresent, span), span)
	l.over(dest, span)
	l.jump(done, span)
	l.cur = done
	return mir.Copy(result, plain)
}

// takenOut is taken for the value of an expression that may be a call which lends a place:
// what the value holds is then the place that the borrow leads to.
func (l *lowerer) takenOut(node int32, local int32, t types.Type, alt int, span source.Span) []mir.Operand {
	T := &l.info.Types
	holds := mir.Holds(*T, t, alt)
	if holds == types.Invalid || T.Kind(holds) != types.KindBorrow {
		return l.taken(local, t, alt, span)
	}
	return []mir.Operand{l.led(mir.Payload(local, alt), holds, l.writesLent(node), span)}
}

// ---- Returning a place

// returnLent lowers a `return` of a function that lends its caller a place.
func (l *lowerer) returnLent(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	cf := l.self(l.returner())
	res := l.rets()[0]
	b := T.Borrowed(l.f.Locals[res].Type)
	write := T.Writes(b)
	value := l.tree.ListAt(n.A, 0)
	inner := l.strip(value)
	if l.isNone(value) {
		l.build(mir.LocalPlace(res), mir.AltAbsent, []mir.Operand{}, span)
		l.leave(span)
		return
	}
	if first := l.info.Conv[value]; first != 0 {
		// The error: what is returned as a place goes through no conversion.
		o := l.plain(value, types.Invalid)
		for at := first; at != 0 && l.conv(at).Kind != check.ConvError; at = l.conv(at).Next {
			o = l.wrapStep(o, l.conv(at), false, span)
		}
		l.build(mir.LocalPlace(res), mir.AltAbsent, []mir.Operand{l.fix(o, span)}, span)
		l.leave(span)
		return
	}
	if l.opensInto(inner, cf) {
		// A place that holds an optional, an entry of a map, or what another function
		// lends: what is there is lent on, and what is not there is said.
		s := l.probe(inner, write, span)
		l.cur = s.absent
		errs := []mir.Operand{}
		if s.fails {
			errs = append(errs, mir.Copy(s.err, s.et))
		}
		l.build(mir.LocalPlace(res), mir.AltAbsent, errs, span)
		l.leave(span)
		l.cur = s.present
		l.lend(res, b, s.value, span)
		l.leave(span)
		return
	}
	place := mir.Place{}
	window, cuts := l.windowUnder(inner)
	switch lit := l.tree.Node(inner); {
	case T.HoldsBits(b) && lit.Kind == syntax.NodeCompositeLit:
		// `[]T{}`: a window of nothing.
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: T.Elem(b), Dependent: true, Span: span})
		place = mir.LocalPlace(int32(len(l.f.Locals) - 1))
		l.use(place, mir.Zero(T.Elem(b)), span)
	case cuts:
		c := l.cut(window)
		c.write = write
		place = l.slice(c).Place
	case lit.Kind == syntax.NodeOr && !l.lentPlace(inner):
		// What the `or` finds in a place of the function's own source.
		outer := l.writes
		l.writes = write
		at := l.orPlace(inner, false)
		l.writes = outer
		place, _ = l.commit(at)
	default:
		place, _ = l.commit(l.pathFor(value, write))
	}
	l.lend(res, b, place, l.span(value))
	l.leave(span)
}

// opensInto reports whether a value that is returned by a function that lends is an optional
// or a result whose borrow is lent on: the function returns one too, and the value is no
// place of what it lends.
func (l *lowerer) opensInto(node int32, cf check.Func) bool {
	T := &l.info.Types
	n := l.tree.Node(node)
	if other, ok := l.lentCall(node); ok && l.info.Aux[node] == check.CallOpened {
		return cf.Fails == other.Fails && !l.lentPlace(node)
	}
	if T.Lends(cf.Sig)&types.LendsMaybe == 0 {
		return false
	}
	if n.Kind == syntax.NodeIndex && l.under(l.typeOf(n.A)) == types.KindMap {
		return true
	}
	t := l.typeOf(node)
	return t != l.lentOf(cf) && l.under(t) == types.KindOptional
}

// lend gives the result of a function that lends the borrow of a place.
func (l *lowerer) lend(res int32, b types.Type, place mir.Place, span source.Span) {
	T := &l.info.Types
	into := res
	if l.f.Locals[res].Type != b {
		into = l.temp(b, span)
	}
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(into), Base: place, Mut: T.Writes(b), Span: span})
	if into != res {
		l.build(mir.LocalPlace(res), mir.AltPresent, []mir.Operand{mir.Copy(mir.LocalPlace(into), b)}, span)
	}
}
