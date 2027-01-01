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

// lentType returns the type of what a function that lends yields as its result i: the borrow, in
// the optional or the result that the function is declared to return. Several results stand
// together in the result of a function that can fail: see resultType.
func (l *lowerer) lentType(cf check.Func, i int) types.Type {
	T := &l.info.Types
	held := l.info.Lent(cf, l.obj(cf.Results[i]).Type)
	writes := l.info.LendsToWrite(cf, i)
	t := T.Borrow(held, writes, T.LendsBits(held, T.Lends(cf.Sig, i), writes))
	if T.Lends(cf.Sig, i)&types.LendsMaybe != 0 {
		t = T.Optional(t)
	}
	if cf.Fails && len(cf.Results) == 1 {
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
// function returns is a part of it (see types.LentWhole).
func (l *lowerer) passTo(cf check.Func, obj int32) mir.PassKind {
	pass := l.passOf(obj)
	o := l.obj(obj)
	if o.Mode != types.ModeDefault || !l.info.Names(cf, obj) {
		return pass
	}
	T := l.info.Types
	for i, r := range cf.Results {
		as := l.info.Returning(cf, i)
		if !l.info.Names(as, obj) {
			continue // it borrows from other parameters
		}
		how, t := T.Lends(cf.Sig, i), l.obj(r).Type
		if len(cf.Results) > 1 && how&types.LendsPlace == 0 && !T.HoldsBorrow(t) {
			continue // a value that borrows nothing
		}
		if T.LentWhole(o.Type, l.info.NamesSelf(as, obj), t, how) {
			return mir.PassRef
		}
	}
	return pass
}

// yieldsView reports whether a function returns a view, or a value that may hold one.
func (l *lowerer) yieldsView(cf check.Func) bool {
	if !l.info.Types.Borrows(cf.Sig) {
		return false
	}
	for _, r := range cf.Results {
		if t := l.obj(r).Type; t != types.Invalid && l.info.Types.HoldsBorrow(t) {
			return true
		}
	}
	return false
}

// clauses returns where the clauses of a function stand whose results have their own, with an
// empty place for a result without one, or nothing for any other function.
func (l *lowerer) clauses(cf check.Func) []source.Span {
	each := []source.Span{}
	if cf.Decl == 0 {
		return each
	}
	sig, some := l.tree.Node(l.tree.Node(cf.Decl).B), false
	if sig.Kind != syntax.NodeSignature || sig.E != 0 {
		return each
	}
	for i := 0; i < l.tree.ListLen(sig.B); i++ {
		at := source.Span{}
		if clause := l.tree.Node(l.tree.ListAt(sig.B, i)).C; clause != 0 {
			at, some = l.tree.Node(clause).Span, true
		}
		each = append(each, at)
	}
	if !some {
		return []source.Span{}
	}
	return each
}

// clause returns where the `from` clause of a function stands, or where one would.
func (l *lowerer) clause(cf check.Func) source.Span {
	if cf.Decl == 0 {
		return source.Span{}
	}
	sig := l.tree.Node(l.tree.Node(cf.Decl).B)
	if sig.Kind != syntax.NodeSignature {
		return source.Span{}
	}
	if sig.E != 0 {
		return l.tree.Node(sig.E).Span
	}
	if cf.Lit {
		// The type of a literal is the one that is asked for where it stands, so no place is
		// given for a clause that it lacks.
		return source.Span{}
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
	// It is lent as an argument for a parameter in the default mode is, conversions to the
	// type of the field included: what they make is held for the statement.
	place := l.settle(l.lent(value, mir.PassLend, f.Type)).Value.Place
	into := mir.LocalPlace(l.temp(b, span))
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: into, Base: place, Span: span})
	return mir.Copy(into, b)
}

// looks reports whether a value is passed to be read where it is.
func looks(pass mir.PassKind) bool {
	return pass == mir.PassLend || pass == mir.PassRef
}

// lentCall returns the function that a call expression calls, when it lends the caller a
// place, and whether that is so. For one of several values of a call it says that of the value.
func (l *lowerer) lentCall(node int32) (check.Func, bool) {
	if n := l.tree.Node(node); n.Kind == syntax.NodePart {
		call := l.strip(n.A)
		if or := l.tree.Node(call); or.Kind == syntax.NodeOr {
			call = l.strip(or.A)
		}
		cf := l.info.Funcs[l.callOf(call).Func]
		return cf, l.info.LendsAt(cf, int(n.B)) && l.info.Aux[node] != check.OrFallback
	}
	if l.tree.Node(node).Kind != syntax.NodeCall {
		return check.Func{}, false
	}
	c := l.callOf(node)
	if (c.Kind != check.CallFunc && c.Kind != check.CallMethod && c.Kind != check.CallValue && c.Kind != check.CallInterface) || c.Func < 0 {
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
	if n.Kind == syntax.NodePart {
		return ok
	}
	return ok && len(cf.Results) == 1 && !cf.Fails && l.info.Types.Lends(cf.Sig, 0)&types.LendsMaybe == 0
}

// partOf returns one of the values of a call that returns several. The call is made where the
// first of them stands.
func (l *lowerer) partOf(node int32) mir.Operand {
	n := l.tree.Node(node)
	call := l.strip(n.A)
	if n.B == 0 {
		l.parts[call] = l.call(call)
	}
	return l.parts[call][n.B]
}

// writesLent reports whether what a call lends is written through. The checker found it from
// everything that is done to the place.
func (l *lowerer) writesLent(call int32) bool {
	return l.writesTo(l.info.Implicit[l.strip(call)])
}

// writesTo is writesLent for the object that stands for the place.
func (l *lowerer) writesTo(obj int32) bool {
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
	o := l.bitsOf(mir.Lent(p), held, write, span)
	l.leads[o.Place.Root] = true
	return o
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

// says adds, after a call that yields borrows, the statements that say what is borrowed: for
// each of them the place that the call was lent for every parameter which the `from` clause
// names.
func (l *lowerer) says(t mir.Term) {
	now := l.typed()
	l.sayHeld(now, now.HeldAfter(l.f, t), t.Span)
}

// saysReturning adds, where the function around a loop has seen that it returns because the body did, what the body gave
// its slots in the turns that return: site is the block of the call that the loop is.
func (l *lowerer) saysReturning(site int32) {
	now, t := l.typed(), l.f.Blocks[site].Term
	l.sayHeld(now, now.HeldReturning(l.f, t), t.Span)
}

// sayHeld adds the statements for what a call yields.
func (l *lowerer) sayHeld(now mir.Program, list []mir.Holding, over source.Span) {
	last := int32(-1)
	for _, held := range list {
		if len(held.From) == 0 {
			broken("a call that yields a borrow of nothing it is given")
		}
		for _, callee := range held.From {
			span := over
			if at := callee.Given.Value.Span; held.Adds {
				span = callee.Span
			} else if at.End > at.Start {
				span = at
			}
			l.emit(mir.Stmt{Kind: mir.StmtHeld, Dest: held.Dest, Part: held.Part, Base: callee.Named(), Mut: now.Types.LentToWrite(held.Type) && !callee.Behind, Behind: callee.Behind, Flag: held.Adds || held.Dest.Root == last, Span: span})
			last = held.Dest.Root
		}
	}
}

// typed returns the program as it is so far, for the questions that ask for its types: it
// gets them when lowering ends.
func (l *lowerer) typed() mir.Program {
	now := l.prog
	now.Types = l.info.Types
	return now
}

// followed is typed for the questions that follow what a function borrows: in the types that the passes
// get, a field of a view that borrows is of the type of a borrow (see types.Table.Backend).
func (l *lowerer) followed() mir.Program {
	now := l.prog
	now.Types = l.info.Types.Backend()
	return now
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
	if first := l.info.Several[l.strip(node)]; first != 0 && holds != types.Invalid && T.Kind(holds) == types.KindTuple {
		// Several values, of which some are lent.
		values := []mir.Operand{}
		for i := 0; i < T.Count(holds); i++ {
			from, vt := mir.Field(mir.Payload(local, alt), i), T.At(holds, i)
			if T.Kind(vt) == types.KindBorrow {
				values = append(values, l.led(from, vt, l.writesLent(first+int32(i)), span))
				continue
			}
			tmp := mir.LocalPlace(l.temp(vt, span))
			l.use(tmp, mir.Copy(from, vt), span)
			values = append(values, mir.Copy(tmp, vt))
		}
		return values
	}
	if holds == types.Invalid || T.Kind(holds) != types.KindBorrow {
		return l.taken(local, t, alt, span)
	}
	return []mir.Operand{l.led(mir.Payload(local, alt), holds, l.writesLent(node), span)}
}

// ---- Returning a place

// returnSeveral lowers a `return` of a function that returns several values, of which some are
// places that it lends its caller.
func (l *lowerer) returnSeveral(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	cf := l.self(l.returner())
	results, values := l.rets(), []mir.Operand{}
	for i, res := range results {
		value, t := l.tree.ListAt(n.A, i), l.f.Locals[res].Type
		if l.info.LendsAt(cf, i) {
			l.lend(res, t, l.placeOut(value, t, T.Writes(t)), l.span(value))
			values = append(values, mir.Operand{})
			continue
		}
		values = append(values, l.fix(l.value(value, t), span))
	}
	for i, res := range results {
		if !l.info.LendsAt(cf, i) {
			v := values[i]
			v.Type = l.f.Locals[res].Type
			l.use(mir.LocalPlace(res), v, span)
		}
	}
	l.leave(span)
}

// returnSeveralOr lowers a `return` of a function that can fail and returns several values, of which
// some are places that it lends its caller: the values, or the error.
func (l *lowerer) returnSeveralOr(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	cf := l.self(l.returner())
	res := l.rets()[0]
	rt := l.f.Locals[res].Type
	if l.tree.ListLen(n.A) == 1 {
		l.returnedError(l.tree.ListAt(n.A, 0), res, span)
		return
	}
	values := []mir.Operand{}
	for i := range cf.Results {
		value, t := l.tree.ListAt(n.A, i), T.At(T.Value(rt), i)
		if !l.info.LendsAt(cf, i) {
			v := l.fix(l.value(value, t), span)
			v.Type = t
			values = append(values, v)
			continue
		}
		into, at := mir.LocalPlace(l.temp(t, l.span(value))), l.placeOut(value, t, T.Writes(t))
		l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: into, Base: at, Mut: T.Writes(t), Span: l.span(value)})
		values = append(values, mir.Copy(into, t))
	}
	l.build(mir.LocalPlace(res), mir.AltPresent, values, span)
	l.leave(span)
}

// returnedError lowers the `return` of an error, in a function that lends its caller a place: the
// error goes through its conversions, and what is returned as a place through none.
func (l *lowerer) returnedError(value int32, res int32, span source.Span) {
	o := l.plain(value, types.Invalid)
	for at := l.info.Conv[value]; at != 0 && l.conv(at).Kind != check.ConvError; at = l.conv(at).Next {
		o = l.wrapStep(o, l.conv(at), false, false, span)
	}
	l.build(mir.LocalPlace(res), mir.AltAbsent, []mir.Operand{l.fix(o, span)}, span)
	l.leave(span)
}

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
	if l.info.Conv[value] != 0 {
		l.returnedError(value, res, span)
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
	l.lend(res, b, l.placeOut(value, b, write), l.span(value))
	l.leave(span)
}

// placeOut returns the place that a function lends its caller as the borrow of type b, for the
// value of a `return`.
func (l *lowerer) placeOut(value int32, b types.Type, write bool) mir.Place {
	T := &l.info.Types
	inner, span := l.strip(value), l.span(value)
	place := mir.Place{}
	window, cuts := l.windowUnder(inner)
	switch lit := l.tree.Node(inner); {
	case T.HoldsBits(b) && lit.Kind == syntax.NodeCompositeLit:
		// `[]T{}`: a window of nothing.
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: T.Elem(b), Dependent: true, Span: span})
		place = mir.LocalPlace(int32(len(l.f.Locals) - 1))
		l.use(place, mir.Zero(T.Elem(b)), span)
	case cuts:
		place = l.slice(l.cut(window, write)).Place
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
	return place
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
	if T.Lends(cf.Sig, 0)&types.LendsMaybe == 0 {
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
