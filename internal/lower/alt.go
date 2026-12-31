package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers the values with alternatives: optionals, results and unions.
//
// Such a value is looked into in one way only. It is first put in a temporary of the
// compiler, which nothing else can assign to. A switch on that temporary then leads
// to one block for each alternative, and what an alternative holds is read only in
// its block. `or`, the test for presence, the type assertion and the type switch are
// all that pattern.

// wrap takes a value through the implicit conversions the checker recorded for it,
// starting at the step first: each builds a value with alternatives around the one
// before.
func (l *lowerer) wrap(o mir.Operand, first int32, span source.Span) mir.Operand {
	return l.wrapAs(o, first, false, span)
}

// wrapAs is wrap, and with lend set it is wrap for a value that is only looked at, as
// an operand of `==` is: a value of a move type that a place holds stays there, and
// what is built around it borrows it.
func (l *lowerer) wrapAs(o mir.Operand, first int32, lend bool, span source.Span) mir.Operand {
	for at := first; at != 0; at = l.conv(at).Next {
		o = l.wrapStep(o, l.conv(at), lend, false, span)
	}
	return o
}

// wrapStep is one step of wrapAs.
func (l *lowerer) wrapStep(o mir.Operand, conv check.Conv, lend bool, called bool, span source.Span) mir.Operand {
	T := &l.info.Types
	// stays is set when the value is not the conversion's to take over.
	stays := lend && o.Kind == mir.OperandCopy && !T.IsCopy(o.Type) && (!l.isTemp(o) || l.bits(o.Place))
	s := mir.Stmt{Rv: mir.RvBuild, Args: []mir.Operand{}}
	switch conv.Kind {
	case check.ConvNone:
		s.Alt = mir.AltAbsent
	case check.ConvSome, check.ConvValue:
		s.Alt = mir.AltPresent
	case check.ConvError:
		s.Alt = mir.AltAbsent
	case check.ConvMember:
		s.Alt = conv.Index
	case check.ConvInterface:
		if stays {
			return l.lendInterface(o, conv.To, false, span)
		}
		return l.intoInterface(o, conv.To, span)
	case check.ConvFunc:
		// The same function under a type that asks its callers for more.
		o.Type = conv.To
		return o
	case check.ConvRaw, check.ConvChan:
		// The same address, which no longer says what it points at; or one more handle of the
		// same channel, which does less.
		return l.compute(conv.To, mir.Stmt{Rv: mir.RvConvert, A: o}, span)
	default:
		broken("an implicit conversion of an unknown kind")
	}
	switch {
	case conv.Kind == check.ConvNone:
	case stays:
		s.Args, s.Mut = append(s.Args, o), called
	default:
		s.Args = append(s.Args, l.give(o))
	}
	o = l.compute(conv.To, s, span)
	if stays {
		l.f.Locals[o.Place.Root].Dependent = true
	}
	return o
}

// part takes value i of an expression that has several through the conversions the
// checker recorded for it.
func (l *lowerer) part(node int32, i int, v mir.Operand) mir.Operand {
	if first := l.info.PartConv(node, i); first != 0 {
		return l.wrap(v, first, l.span(node))
	}
	return v
}

// isNone reports whether an expression is the name `none`.
func (l *lowerer) isNone(node int32) bool {
	node = l.strip(node)
	if l.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	obj := l.info.Ref[node]
	return obj != 0 && l.obj(obj).Kind == check.ObjAbsent
}

// absent returns the boolean that says whether an optional holds nothing or, with
// negate set, whether it holds a value. The values it may hold are not looked at, so
// this works for every optional.
func (l *lowerer) absent(o mir.Operand, negate bool, t types.Type, span source.Span) mir.Operand {
	place := o.Place
	if o.Kind != mir.OperandCopy {
		place = l.hold(o, span)
	}
	tag := l.compute(types.Int, mir.Stmt{Rv: mir.RvTag, Base: place}, span)
	op := mir.OpEq
	if negate {
		op = mir.OpNe
	}
	return l.compute(t, mir.Stmt{Rv: mir.RvBinary, Op: op, A: tag, B: mir.Int(mir.AltAbsent)}, span)
}

// split ends the current block with a switch on the alternative a local holds.
func (l *lowerer) split(local int32, t types.Type, targets []int32, span source.Span) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	l.end(mir.Term{Kind: mir.TermSwitch, A: mir.Copy(mir.LocalPlace(local), t), Targets: targets, Span: span})
}

// taken copies what a local holds as one alternative into temporaries and returns
// them: one value, or the several values of a result that succeeded, or none. The
// current block is one where the local is that alternative.
func (l *lowerer) taken(local int32, t types.Type, alt int, span source.Span) []mir.Operand {
	T := &l.info.Types
	out := []mir.Operand{}
	holds := mir.Holds(*T, t, alt)
	if holds == types.Invalid {
		return out
	}
	from := mir.Payload(local, alt)
	if T.Kind(holds) != types.KindTuple {
		tmp := mir.LocalPlace(l.temp(holds, span))
		l.use(tmp, mir.Copy(from, holds), span)
		out = append(out, mir.Copy(tmp, holds))
		return out
	}
	for i := 0; i < T.Count(holds); i++ {
		pt := T.At(holds, i)
		tmp := mir.LocalPlace(l.temp(pt, span))
		l.use(tmp, mir.Copy(mir.Field(from, i), pt), span)
		out = append(out, mir.Copy(tmp, pt))
	}
	return out
}

// build assigns to a place one alternative of its type, holding values.
func (l *lowerer) build(dest mir.Place, alt int, values []mir.Operand, span source.Span) {
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: dest, Alt: int32(alt), Args: l.gives(values), Span: span})
}

// leave ends the current block with a return, which leaves every scope. The deferred
// calls run first, while everything the function declared is still there.
func (l *lowerer) leave(span source.Span) {
	if l.inBody() {
		// The function around the loop returns, with what the body gave.
		l.returnOut(span)
		return
	}
	l.runDefers(span, l.fn < 0 || !l.info.Funcs[l.fn].Fails)
	// A result that borrows is lent with what it borrows from up to here: between the
	// statement that made the value and the return, and while the deferred calls
	// ran, nothing has changed what the caller is about to read through it.
	kept := l.kept
	l.kept = []carried{}
	if l.f.Blocks[l.cur].Term.Kind == mir.TermNone {
		// Also where nothing gets to the return, as after a `panic`: the verifier asks
		// for it wherever a result is given such a value.
		for _, c := range kept {
			// The carrier is made where the program wrote the return: that is the
			// use a message points at.
			sources := []mir.Arg{}
			for _, source := range c.sources {
				source.Value.Span = span
				sources = append(sources, source)
			}
			l.carry(c.owner, sources, span)
		}
	}
	l.exit(span)
}

// exit returns from the function once its deferred calls have run.
func (l *lowerer) exit(span source.Span) {
	l.ends(0, span)
	l.returns(span)
}

// returns ends the current block with the return, where every scope has ended.
func (l *lowerer) returns(span source.Span) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	if l.inBody() && len(l.order) > 0 && !l.gone[l.cur] {
		l.emit(l.running(span)) // the calls that it put off wait on (see later.go)
	}
	l.end(mir.Term{Kind: mir.TermReturn, Span: span})
	l.dead()
}

// resultType returns the one type a call of a function that can fail yields: its
// results, or its error.
func (l *lowerer) resultType(cf check.Func) types.Type {
	T := &l.info.Types
	list := []types.Type{}
	for i, obj := range cf.Results {
		t := l.obj(obj).Type
		if len(cf.Results) > 1 && l.info.LendsAt(cf, i) {
			t = l.lentType(cf, i)
		}
		list = append(list, t)
	}
	// The signature of a function type that a template writes holds the error as the
	// template wrote it, with its type parameters.
	if len(list) == 1 {
		return T.Result(list[0], l.sub(cf.Err))
	}
	return T.Result(T.Tuple(list), l.sub(cf.Err))
}

// ---- or

// orExpr lowers `x or return`, `x or { ... }` and `x or e { ... }`. It returns the
// values of the expression: one as a rule, several when x is a call that yields
// several, none when x holds no value or the expression is a statement.
func (l *lowerer) orExpr(node int32) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	x := l.value(n.A, types.Invalid)
	wt := x.Type
	// The value is taken apart on each way, and is over there: what is left of it,
	// nothing as a rule, is not carried to where the ways meet.
	held := l.hold(x, span).Root
	l.release(held)
	absent, present := l.block(), l.block()
	l.split(held, wt, []int32{absent, present}, span)
	l.cur = absent
	handler := l.tree.Node(n.C)
	if handler.Kind == syntax.NodeReturn {
		l.passOn(held, wt, n.C)
		l.cur = present
		values := l.takenOut(n.A, held, wt, mir.AltPresent, span)
		l.over(held, span)
		return values
	}
	// What to go on with, when the block gives that: it outlives the block.
	fallback, holds := l.goesOn(node), mir.Holds(*T, wt, mir.AltPresent)
	results := []landing{}
	if fallback {
		results = l.landings(node, holds, span)
	}
	end := source.Span{Start: handler.Span.End - 1, End: handler.Span.End}
	l.open(true)
	// The error of a result is a variable of the block: `err`, or the name it gives.
	if obj := l.info.Implicit[node]; obj != 0 && T.Under(wt) == types.KindResult {
		l.use(l.variable(obj), mir.Copy(mir.Payload(held, mir.AltAbsent), T.Err(wt)), span)
	}
	l.over(held, span)
	count := l.tree.ListLen(handler.A)
	switch {
	case fallback:
		for i := 0; i < count-1; i++ {
			l.stmt(l.tree.ListAt(handler.A, i))
		}
		l.landGiven(results, l.tree.ListAt(handler.A, count-1))
		l.close(end)
		join := l.block()
		l.jump(join, span)
		l.cur = present
		l.landHeld(results, mir.Payload(held, mir.AltPresent), holds, span)
		l.over(held, span)
		l.jump(join, span)
		l.cur = join
		return l.landed(results)
	case l.info.Aux[node] == check.OrLeaves:
		l.stmts(handler.A)
		l.close(end)
		// The checker found that the block never reaches its end.
		l.end(mir.Term{Kind: mir.TermUnreachable, Span: span})
		l.cur = present
		values := l.takenOut(n.A, held, wt, mir.AltPresent, span)
		l.over(held, span)
		return values
	}
	// The block ends, and nothing waits for a value.
	l.stmts(handler.A)
	l.close(end)
	join := l.block()
	l.jump(join, span)
	l.cur = present
	l.over(held, span)
	l.jump(join, span)
	l.cur = join
	return []mir.Operand{}
}

// passOn lowers the `return` of `x or return`, in the block where x holds no value:
// the error of a result becomes the error of the function, and the absence of an
// optional becomes its own absence, or a plain return.
func (l *lowerer) passOn(held int32, wt types.Type, handler int32) {
	T := &l.info.Types
	span := l.span(handler)
	switch {
	case T.Under(wt) == types.KindResult:
		e := l.taken(held, wt, mir.AltAbsent, span)[0]
		e = l.wrap(e, l.info.Conv[handler], span)
		res := l.rets()[0]
		e.Type = T.Err(l.f.Locals[res].Type)
		l.build(mir.LocalPlace(res), mir.AltAbsent, []mir.Operand{e}, span)
	case len(l.rets()) == 1:
		l.build(mir.LocalPlace(l.rets()[0]), mir.AltAbsent, []mir.Operand{}, span)
	}
	l.over(held, span)
	l.leave(span)
}

// ---- The test for presence

// A spot is a value with alternatives that is looked at where it is: nothing is taken
// out of it. The test ends in two blocks. In present, value is the place of what it
// holds. In absent, err is the place of the error when the value is a result.
type spot struct {
	absent  int32
	present int32
	value   mir.Place
	vt      types.Type
	fails   bool
	err     mir.Place
	et      types.Type
}

// probe lowers the test of a form that unwraps under `&`: an optional or a result in
// a place, an entry of a map that may be missing, or a type assertion on a place. The
// place is borrowed for the test, to be written when write is set.
func (l *lowerer) probe(node int32, write bool, span source.Span) spot {
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	s := spot{}
	outer := l.writes
	l.writes = write
	switch {
	case n.Kind == syntax.NodeIndex && T.Under(l.typeOf(n.A)) == types.KindMap:
		mt := l.typeOf(n.A)
		u := T.Underlying(mt)
		from := l.path(n.A)
		// The key is only compared with those of the map.
		key := l.compared(n.B, T.Key(u), n.Span)
		key.Type = T.Key(u)
		l.hashable(key, l.span(n.B))
		m, _ := l.commit(from)
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: T.Elem(u), Ref: true, Dependent: true, Span: span})
		ref := mir.LocalPlace(int32(len(l.f.Locals) - 1))
		if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
			l.dead()
		}
		s.absent, s.present = l.block(), l.block()
		l.end(mir.Term{Kind: mir.TermFind, A: mir.Copy(m, mt), X: key, Dests: []mir.Place{ref}, Mut: write, Then: s.present, Else: s.absent, Span: span})
		s.value, s.vt = ref, T.Elem(u)
	case n.Kind == syntax.NodeTypeAssert:
		xt := l.typeOf(n.A)
		t := l.nodeType(n.B)
		place, _ := l.place(n.A)
		held := l.stand(place, xt, write, span)
		ways := l.ask(held, xt, t, write, span)
		s.absent, s.vt = l.cur, t
		if len(ways) == 1 && ways[0].value.Type == t {
			s.present, s.value = ways[0].block, ways[0].value.Place
			break
		}
		if !T.IsDynamic(t) {
			broken("a borrow of a value that is seen as a value of another type")
		}
		// What is found is lent to an interface value of the type that is asked for.
		local := l.temp(t, span)
		l.f.Locals[local].Dependent = true
		s.present, s.value = l.block(), mir.LocalPlace(local)
		for _, way := range ways {
			l.cur = way.block
			l.lendInto(s.value, t, way.value, write, span)
			l.jump(s.present, span)
		}
		l.cur = s.absent
	default:
		place, t := l.commit(l.found(node))
		if T.IsBorrow(t) {
			// What a call lends, or nothing: the value itself is the caller's own.
			held := place.Root
			s.absent, s.present = l.block(), l.block()
			l.split(held, t, []int32{s.absent, s.present}, span)
			l.cur = s.present
			o := l.led(mir.Payload(held, mir.AltPresent), mir.Holds(*T, t, mir.AltPresent), write, span)
			s.value, s.vt = o.Place, o.Type
			if T.Under(t) == types.KindResult {
				s.fails, s.err, s.et = true, mir.Payload(held, mir.AltAbsent), T.Err(t)
			}
			break
		}
		held := l.stand(place, t, write, span)
		s.absent, s.present = l.block(), l.block()
		l.split(held, t, []int32{s.absent, s.present}, span)
		s.value, s.vt = mir.Payload(held, mir.AltPresent), mir.Holds(*T, t, mir.AltPresent)
		if T.Under(t) == types.KindResult {
			s.fails, s.err, s.et = true, mir.Payload(held, mir.AltAbsent), T.Err(t)
		}
	}
	l.writes = outer
	return s
}

// orPlace lowers `x or ...` under a `&`: what x holds is used where it is. It returns
// the place of what x holds, for the statements after the form. With looked set the form
// is a statement: only its block looks at x, and nothing is used after it.
func (l *lowerer) orPlace(node int32, looked bool) path {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	write := l.writes
	if obj := l.info.Implicit[node]; obj != 0 {
		write = write || l.obj(obj).Written // through the error, in the block
	}
	s := l.probe(n.A, write, span)
	handler := l.tree.Node(n.C)
	join := int32(-1)
	given := []landing{}
	if l.goesOn(node) {
		// The block gives a place in place of the one that a call lends, or that is found here.
		lent := l.info.Found[node]
		if lent == 0 {
			lent = l.info.Implicit[l.strip(n.A)]
		}
		given = []landing{l.landing(s.vt, true, lent, span)}
		// The place is lent for reading to a variable that the body of a loop over a function gives it, where nothing
		// is written through that variable from there on.
		given[0].write = given[0].write && write
	}
	l.cur = s.absent
	if handler.Kind == syntax.NodeReturn {
		// The error is passed on as a copy: the checker allows no other under `&`.
		switch {
		case s.fails:
			e := l.wrap(mir.Copy(s.err, s.et), l.info.Conv[n.C], handler.Span)
			res := l.rets()[0]
			e.Type = T.Err(l.f.Locals[res].Type)
			l.build(mir.LocalPlace(res), mir.AltAbsent, []mir.Operand{e}, handler.Span)
		case len(l.rets()) == 1:
			l.build(mir.LocalPlace(l.rets()[0]), mir.AltAbsent, []mir.Operand{}, handler.Span)
		}
		l.leave(handler.Span)
	} else {
		l.open(true)
		if obj := l.info.Implicit[node]; obj != 0 && s.fails {
			l.failed(obj, s, span)
		}
		// The statements of the block are no part of the place.
		outer := l.writes
		l.writes = false
		if count := l.tree.ListLen(handler.A); len(given) > 0 {
			for i := 0; i < count-1; i++ {
				l.stmt(l.tree.ListAt(handler.A, i))
			}
			l.landGiven(given, l.tree.ListAt(handler.A, count-1))
		} else {
			l.stmts(handler.A)
		}
		l.writes = outer
		l.close(source.Span{Start: handler.Span.End - 1, End: handler.Span.End})
		if l.info.Aux[node] == check.OrLeaves {
			l.end(mir.Term{Kind: mir.TermUnreachable, Span: span})
		} else {
			join = l.block()
			l.jump(join, span)
		}
	}
	l.cur = s.present
	// What was found is given a local of its own at once: what is known of the test
	// does not last past the next call.
	found := s.value
	if len(given) > 0 {
		found = mir.LocalPlace(given[0].local)
		l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: found, Base: s.value, Mut: given[0].write, Span: span})
	} else if !looked && (len(found.Proj) > 0 || found.Global) {
		found = mir.LocalPlace(l.stand(s.value, s.vt, write, span))
	}
	if join >= 0 {
		l.jump(join, span)
		l.cur = join
	}
	return path{root: found, typ: s.vt, steps: []step{}}
}

// failed gives the variable of the error the one that a test under `&` found: a borrow of it
// where it stays in its place. The error of a call that lends a place or fails is the
// caller's own, and moves.
func (l *lowerer) failed(obj int32, s spot, span source.Span) {
	if borrows(l.obj(obj)) {
		l.refer(obj, s.err, span)
		return
	}
	l.use(l.variable(obj), mir.Copy(s.err, s.et), span)
}

// ifBorrowed lowers `if v := &x { ... } else { ... }`: the first block runs with a
// borrow of what x holds, the second with a borrow of its error.
func (l *lowerer) ifBorrowed(node int32, operand int32) {
	n := l.tree.Node(node)
	decl := l.tree.Node(n.B)
	span := decl.Span
	name := l.tree.ListAt(decl.A, 0)
	bound := int32(0)
	if !l.blank(name) {
		bound = l.info.Ref[name]
	}
	failed := l.info.Implicit[node]
	write := (bound != 0 && l.obj(bound).Written) || (failed != 0 && l.obj(failed).Written)
	s := l.probe(operand, write, span)
	done := l.block()
	l.cur = s.present
	l.open(true)
	if bound != 0 {
		l.refer(bound, s.value, span)
	}
	l.stmt(n.C)
	l.close(source.Span{Start: l.span(n.C).End - 1, End: l.span(n.C).End})
	l.jump(done, n.Span)
	l.cur = s.absent
	l.open(true)
	if failed != 0 && n.D != 0 && s.fails {
		l.failed(failed, s, span)
	}
	if n.D != 0 {
		l.stmt(n.D)
	}
	l.close(source.Span{Start: n.Span.End - 1, End: n.Span.End})
	l.jump(done, n.Span)
	l.cur = done
}

// onlyTested reports whether `if _ := x { ... }` leaves x as it is: x stands in a place, or
// is a part that stays in what the expression made, what it holds would move, and neither
// block gets any of it.
func (l *lowerer) onlyTested(node int32) bool {
	T := &l.info.Types
	n := l.tree.Node(node)
	decl := l.tree.Node(n.B)
	if !l.unnamed(decl) {
		return false
	}
	value := l.tree.ListAt(decl.B, 0)
	t := l.typeOf(value)
	if T.Under(t) == types.KindResult && !T.IsCopy(T.Err(t)) && n.D != 0 {
		return false
	}
	return (l.isPlace(value) || l.staysUnder(value)) && !T.IsCopy(t)
}

// unnamed reports whether a declaration names nothing but `_`.
func (l *lowerer) unnamed(decl syntax.Node) bool {
	for i := 0; i < l.tree.ListLen(decl.A); i++ {
		if !l.blank(l.tree.ListAt(decl.A, i)) {
			return false
		}
	}
	return true
}

// ifThere lowers `if _ := x { ... } else { ... }` for an x that stays as it is.
func (l *lowerer) ifThere(node int32) {
	n := l.tree.Node(node)
	span := l.tree.Node(n.B).Span
	s := l.probe(l.tree.ListAt(l.tree.Node(n.B).B, 0), false, span)
	done := l.block()
	l.cur = s.present
	l.stmt(n.C)
	l.jump(done, n.Span)
	l.cur = s.absent
	if n.D != 0 {
		l.open(true)
		if obj := l.info.Implicit[node]; obj != 0 && s.fails {
			l.use(l.variable(obj), mir.Copy(s.err, s.et), span)
		}
		l.stmt(n.D)
		l.close(source.Span{Start: n.Span.End - 1, End: n.Span.End})
	}
	l.jump(done, n.Span)
	l.cur = done
}

// ifIs lowers `if _ := x.(T) { ... } else { ... }`, which asks whether x holds a T as the
// comparison `x.(T) != none` does: nothing is taken out of x. An x that no variable holds is
// freed at the end of the statement, as what any other `if _ := x` tests.
func (l *lowerer) ifIs(node int32, assert int32) {
	n := l.tree.Node(node)
	span := l.tree.Node(n.B).Span
	is := l.asked(assert, true, types.Bool)
	then, els, done := l.block(), l.block(), l.block()
	l.branch(is, then, els, span)
	l.cur = then
	l.stmt(n.C)
	l.jump(done, n.Span)
	l.cur = els
	if n.D != 0 {
		l.stmt(n.D)
	}
	l.jump(done, n.Span)
	l.cur = done
}

// ifPresent lowers `if v := x { ... } else { ... }`, where x is an optional or a
// result: the first block runs with what x holds, the second without it.
func (l *lowerer) ifPresent(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	if n.A != 0 {
		l.stmt(n.A)
	}
	decl := l.tree.Node(n.B)
	span := decl.Span
	value := l.tree.ListAt(decl.B, 0)
	if inner, ok := l.borrowOf(value); ok {
		if l.info.Several[l.strip(inner)] == 0 {
			l.ifBorrowed(node, inner)
			return
		}
		value = inner // several values that a call lends
	}
	several := l.info.Several[l.strip(value)]
	if l.onlyTested(node) {
		l.ifThere(node)
		return
	}
	if inner := l.strip(l.tree.ListAt(decl.B, 0)); l.unnamed(decl) && l.tree.Node(inner).Kind == syntax.NodeTypeAssert {
		l.ifIs(node, inner)
		return
	}
	x := l.value(value, types.Invalid)
	wt := x.Type
	// The value is taken apart on each way, and is over there.
	held := l.hold(x, span).Root
	l.release(held)
	then, els, done := l.block(), l.block(), l.block()
	l.split(held, wt, []int32{els, then}, span)
	l.cur = then
	l.open(true)
	if !l.unnamed(decl) || !T.HasCleanup(wt) {
		// What a value with a cleanup method holds is not taken out of it: the method
		// finds it whole.
		values := l.takenOut(value, held, wt, mir.AltPresent, span)
		for i, v := range values {
			lent := T.IsBorrow(wt)
			if several != 0 {
				_, lent = l.lentCall(several + int32(i))
			}
			if name := l.tree.ListAt(decl.A, i); lent && !l.blank(name) && borrows(l.obj(l.info.Ref[name])) {
				l.refer(l.info.Ref[name], v.Place, span) // what the call lends stays where it is
				continue
			}
			l.store(l.tree.ListAt(decl.A, i), v)
		}
	}
	l.over(held, span)
	l.stmt(n.C)
	l.close(source.Span{Start: l.span(n.C).End - 1, End: l.span(n.C).End})
	l.jump(done, n.Span)
	l.cur = els
	l.open(true)
	if obj := l.info.Implicit[node]; obj != 0 && n.D != 0 && T.Under(wt) == types.KindResult {
		l.use(l.variable(obj), mir.Copy(mir.Payload(held, mir.AltAbsent), T.Err(wt)), span)
	}
	l.over(held, span)
	if n.D != 0 {
		l.stmt(n.D)
	}
	l.close(source.Span{Start: n.Span.End - 1, End: n.Span.End})
	l.jump(done, n.Span)
	l.cur = done
}

// ---- Unions and interface values

// intoInterface returns a value as an interface value of the type to. A value of a
// type that is no interface is stored as it is. A union is stored as the member it
// holds. An interface value is seen as the other interface type.
func (l *lowerer) intoInterface(o mir.Operand, to types.Type, span source.Span) mir.Operand {
	T := &l.info.Types
	switch {
	case T.IsUnion(o.Type):
		ut := o.Type
		held := l.hold(o, span).Root
		l.release(held)
		result := mir.LocalPlace(l.temp(to, span))
		done := l.block()
		targets := []int32{}
		for i := 0; i < T.NumMembers(ut); i++ {
			targets = append(targets, l.block())
		}
		l.split(held, ut, targets, span)
		for i := 0; i < T.NumMembers(ut); i++ {
			l.cur = targets[i]
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvInterface, Dest: result, A: l.give(mir.Copy(mir.Payload(held, i), T.Member(ut, i))), Span: span})
			l.over(held, span)
			l.jump(done, span)
		}
		l.cur = done
		return mir.Copy(result, to)
	case T.IsDynamic(o.Type):
		if T.Underlying(o.Type) == T.Underlying(to) {
			o.Type = to // the same values under another name
			return o
		}
		return l.compute(to, mir.Stmt{Rv: mir.RvAs, A: l.give(o)}, span)
	}
	return l.compute(to, mir.Stmt{Rv: mir.RvInterface, A: l.give(o)}, span)
}

// lendInterface returns an interface value of the type to that holds a value lent: the
// value stays where it is, and the interface value depends on it. It is intoInterface
// for a value that a call only reads. With write set the value is lent to be written:
// the interface value holds the address of the place, and a method that changes its
// receiver changes the place.
func (l *lowerer) lendInterface(o mir.Operand, to types.Type, write bool, span source.Span) mir.Operand {
	T := &l.info.Types
	if T.IsDynamic(o.Type) && T.Underlying(o.Type) == T.Underlying(to) {
		o.Type = to // the same values under another name
		return o
	}
	local := l.temp(to, span)
	l.f.Locals[local].Dependent = true
	l.lendInto(mir.LocalPlace(local), to, o, write, span)
	return mir.Copy(mir.LocalPlace(local), to)
}

// lendInto stores in a dependent local an interface value of the type to that holds a
// value lent, to be written when write is set.
func (l *lowerer) lendInto(result mir.Place, to types.Type, o mir.Operand, write bool, span source.Span) {
	T := &l.info.Types
	switch {
	case T.IsDynamic(o.Type) && T.Underlying(o.Type) == T.Underlying(to) && !write:
		o.Type = to
		l.use(result, o, span)
	case T.IsUnion(o.Type):
		ut := o.Type
		held := l.stand(o.Place, ut, write, span)
		done := l.block()
		targets := []int32{}
		for i := 0; i < T.NumMembers(ut); i++ {
			targets = append(targets, l.block())
		}
		l.split(held, ut, targets, span)
		for i := 0; i < T.NumMembers(ut); i++ {
			l.cur = targets[i]
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvInterface, Dest: result, A: mir.Copy(mir.Payload(held, i), T.Member(ut, i)), Flag: true, Mut: write, Span: span})
			l.jump(done, span)
		}
		l.cur = done
	case T.IsDynamic(o.Type):
		// To be written, the value is reached where the interface value holds it: a
		// copy of the two words would keep a small value for itself.
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvAs, Dest: result, A: o, Mut: write, Span: span})
	default:
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvInterface, Dest: result, A: o, Flag: true, Mut: write, Span: span})
	}
}

// isA reports whether a value of the type m, which is no interface, is found where a
// type assertion or a case of a type switch asks for t: t is m itself, a union that
// lists m, or an interface that m implements. It is the rule of the checker.
func (l *lowerer) isA(m types.Type, t types.Type) bool {
	T := &l.info.Types
	switch {
	case m == t:
		return true
	case T.IsUnion(t):
		return T.MemberIndex(t, m) >= 0
	case T.IsDynamic(t):
		return T.Implements(m, t).Kind == types.NoFlaw
	}
	return false
}

// as returns a value of the type m, for which isA holds, as a value of the type t.
func (l *lowerer) as(o mir.Operand, t types.Type, span source.Span) mir.Operand {
	T := &l.info.Types
	switch {
	case o.Type == t:
		return o
	case T.IsUnion(t):
		return l.compute(t, mir.Stmt{Rv: mir.RvBuild, Alt: int32(T.MemberIndex(t, o.Type)), Args: []mir.Operand{l.give(o)}}, span)
	}
	return l.compute(t, mir.Stmt{Rv: mir.RvInterface, A: l.give(o)}, span)
}

// seen returns a value that a case found as the type t the case names. Under `&`
// nothing is taken: the value is of that type where it is, or it is lent to an
// interface value of that type, to be written when write is set.
func (l *lowerer) seen(o mir.Operand, t types.Type, amp bool, write bool, span source.Span) mir.Operand {
	if !amp {
		return l.as(o, t, span)
	}
	if o.Type == t {
		return o
	}
	if !l.info.Types.IsDynamic(t) {
		broken("a borrow of a value that is seen as a value of another type")
	}
	return l.lendInterface(o, t, write, span)
}

// found is one way a value can be of the type a type assertion or a case asks for: a
// block that runs when it is, and the value as that type, to read in that block.
type found struct {
	block int32
	value mir.Operand
}

// ask lowers the question whether the value a temporary holds, a union or an interface
// value, is of the type t. It ends the current block. Each way of being a t gets a
// block of its own, which is left as the current block of nobody: the caller goes
// through them. Control continues in the current block when the value is no t. write
// is set when what is found is borrowed to be written: an interface value that is seen
// as another interface type then holds the address of what the first holds.
func (l *lowerer) ask(held int32, xt types.Type, t types.Type, write bool, span source.Span) []found {
	return l.waysTo(held, xt, t, write, false, span)
}

// waysTo is ask, and with look set only the answer is wanted: what is found stays in held, and the
// value of a way is not to be used.
func (l *lowerer) waysTo(held int32, xt types.Type, t types.Type, write bool, look bool, span source.Span) []found {
	T := &l.info.Types
	ways := []found{}
	if T.IsUnion(xt) {
		// The tag says which member the value holds, and of each it is known whether
		// it is a t.
		miss := l.block()
		targets := []int32{}
		for m := 0; m < T.NumMembers(xt); m++ {
			member := T.Member(xt, m)
			if !l.isA(member, t) {
				targets = append(targets, miss)
				continue
			}
			hit := l.block()
			targets = append(targets, hit)
			ways = append(ways, found{block: hit, value: mir.Copy(mir.Payload(held, m), member)})
		}
		l.split(held, xt, targets, span)
		l.cur = miss
		return ways
	}
	switch {
	case T.IsDynamic(t):
		// Whether the value has the methods is found when the program runs. Where it
		// has, it is the same value under the other interface type: it moves there,
		// or is lent there when it is only looked at.
		if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
			l.dead()
		}
		hit, miss := l.block(), l.block()
		l.end(mir.Term{Kind: mir.TermIs, A: mir.Copy(mir.LocalPlace(held), xt), Type: t, Then: hit, Else: miss, Span: span})
		if look {
			l.cur = miss
			ways = append(ways, found{block: hit})
			return ways
		}
		l.cur = hit
		local := l.temp(t, span)
		a := mir.Move(mir.LocalPlace(held), xt)
		lent := l.f.Locals[held].Ref || l.f.Locals[held].Dependent
		if lent {
			l.f.Locals[local].Dependent = true
			a = mir.Copy(mir.LocalPlace(held), xt)
		}
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvAs, Dest: mir.LocalPlace(local), A: a, Flag: true, Mut: write && lent, Span: span})
		ways = append(ways, found{block: hit, value: mir.Copy(mir.LocalPlace(local), t)})
		l.cur = miss
	case T.IsUnion(t):
		// One test for each member that the interface value can hold.
		for m := 0; m < T.NumMembers(t); m++ {
			member := T.Member(t, m)
			if T.Implements(member, xt).Kind != types.NoFlaw {
				continue
			}
			ways = append(ways, l.is(held, xt, member, span))
		}
	default:
		ways = append(ways, l.is(held, xt, t, span))
	}
	return ways
}

// is ends the current block with the test whether an interface value holds a value
// of the type c, which is no interface. Control continues in the current block when
// it does not.
func (l *lowerer) is(held int32, xt types.Type, c types.Type, span source.Span) found {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	hit, miss := l.block(), l.block()
	l.end(mir.Term{Kind: mir.TermIs, A: mir.Copy(mir.LocalPlace(held), xt), Type: c, Then: hit, Else: miss, Span: span})
	l.cur = miss
	return found{block: hit, value: mir.Copy(mir.Concrete(held, c), c)}
}

// typeAssert lowers `x.(T)`: an optional that holds the value as a T when x is one.
func (l *lowerer) typeAssert(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	x := l.value(n.A, types.Invalid)
	xt := x.Type
	ot := l.typeOf(node)
	t := T.Elem(ot)
	held := int32(0)
	if T.IsCopy(t) {
		// What is found is copied out: the value is only read, where it is.
		held = l.view(x, span).Root
	} else {
		// What is found is taken out, and the value is used up.
		held = l.hold(x, span).Root
	}
	l.release(held)
	result := mir.LocalPlace(l.temp(ot, span))
	done := l.block()
	ways := l.ask(held, xt, t, false, span)
	l.build(result, mir.AltAbsent, []mir.Operand{}, span)
	l.over(held, span)
	l.jump(done, span)
	for _, way := range ways {
		l.cur = way.block
		l.build(result, mir.AltPresent, []mir.Operand{l.as(way.value, t, span)}, span)
		l.over(held, span)
		l.jump(done, span)
	}
	l.cur = done
	return mir.Copy(result, ot)
}

// asked lowers `x.(T) == none` and, with negate, `x.(T) != none`: the question whether
// x is a T. The value is looked at where it is, and nothing is taken out of it.
func (l *lowerer) asked(node int32, negate bool, t types.Type) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	x := l.value(n.A, types.Invalid)
	held := l.view(x, span).Root
	result := mir.LocalPlace(l.temp(t, span))
	done := l.block()
	ways := l.ask(held, x.Type, T.Elem(l.typeOf(node)), false, span)
	l.use(result, mir.Const(constant.MakeBool(!negate), t), span)
	l.jump(done, span)
	for _, way := range ways {
		l.cur = way.block
		l.use(result, mir.Const(constant.MakeBool(negate), t), span)
		l.jump(done, span)
	}
	l.cur = done
	return mir.Copy(result, t)
}

// typeSwitch lowers a type switch. The cases are asked in the order they are written,
// and the first that the value is of is taken. Over a union the tag answers every
// question when the program is compiled, so the whole is one switch on it; over an
// interface value each case is a test of its own.
func (l *lowerer) typeSwitch(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	if n.A != 0 {
		l.stmt(n.A)
	}
	guard := n.B
	if g := l.tree.Node(guard); g.Kind == syntax.NodeAssign {
		guard = l.tree.ListAt(g.B, 0)
	}
	// Under `&` the value is looked at where it is, and the variable of each case
	// borrows what the case found.
	amp := false
	if inner, ok := l.borrowOf(guard); ok {
		amp, guard = true, inner
	}
	subject := l.tree.Node(l.strip(guard)).A
	xt := l.typeOf(subject)
	// A switch with a case that takes what the value holds uses the value up. Any
	// other only reads it, where it is, and a variable of a move type that no case
	// reads is given nothing.
	takes := l.info.Aux[l.strip(guard)] == check.SwitchTakes
	wants := func(obj int32) bool {
		return amp || takes || T.IsCopy(l.obj(obj).Type)
	}
	held := int32(0)
	if amp {
		write := false
		for i := 0; i < l.tree.ListLen(n.C); i++ {
			if obj := l.info.Implicit[l.tree.ListAt(n.C, i)]; obj != 0 && l.obj(obj).Written {
				write = true
			}
		}
		place, _ := l.commit(l.pathFor(subject, write))
		held = l.stand(place, xt, write, span)
	} else {
		x := l.value(subject, types.Invalid)
		xt = x.Type
		if takes {
			held = l.hold(x, span).Root
		} else {
			held = l.view(x, span).Root
		}
	}
	// bind gives the variable of a case what the case found: the value, or under `&`
	// the place of it.
	bind := func(obj int32, v mir.Place, found mir.Operand, at source.Span) {
		if !amp {
			l.use(v, found, at)
			return
		}
		if found.Kind != mir.OperandCopy {
			broken("a borrow of a value that is seen as a value of another type")
		}
		l.refer(obj, found.Place, at)
	}
	count := l.tree.ListLen(n.C)
	bodies := []int32{}
	for i := 0; i < count; i++ {
		bodies = append(bodies, l.block())
	}
	exit := l.block()
	fallback := exit
	// The variable of the switch is the value as the type of the case in a case that
	// names one type, and the value itself in any other. In a case that names one
	// member of a union it is what the member holds, read where the case starts:
	// direct has that member for each case, or -1.
	direct := []int32{}
	targets := []int32{}
	for i := 0; i < T.NumMembers(xt); i++ {
		targets = append(targets, -1)
	}
	start := l.cur
	for i := 0; i < count; i++ {
		direct = append(direct, -1)
		clause := l.tree.ListAt(n.C, i)
		c := l.tree.Node(clause)
		if c.Flag&syntax.FlagDefault != 0 {
			fallback = bodies[i]
			continue
		}
		obj := l.info.Implicit[clause]
		narrowed := obj != 0 && l.tree.ListLen(c.A) == 1 && wants(obj)
		for j := 0; j < l.tree.ListLen(c.A); j++ {
			t := l.nodeType(l.tree.ListAt(c.A, j))
			if !T.IsUnion(xt) {
				ways := l.waysTo(held, xt, t, obj != 0 && amp && l.obj(obj).Written, !narrowed, c.Span)
				next := l.cur
				for _, way := range ways {
					l.cur = way.block
					if narrowed {
						bind(obj, l.early(obj), l.seen(way.value, t, amp, l.obj(obj).Written, c.Span), c.Span)
					}
					l.jump(bodies[i], c.Span)
				}
				l.cur = next
				continue
			}
			for m := range targets {
				member := T.Member(xt, m)
				if targets[m] >= 0 || !l.isA(member, t) {
					continue // an earlier case took the member, or this one does not
				}
				targets[m] = bodies[i]
				switch {
				case !narrowed:
				case member == t:
					direct[i] = int32(m)
				default:
					// The case names an interface or another union: the member is
					// stored in one on the way to the case.
					targets[m] = l.block()
					l.cur = targets[m]
					bind(obj, l.early(obj), l.seen(mir.Copy(mir.Payload(held, m), member), t, amp, l.obj(obj).Written, c.Span), c.Span)
					l.jump(bodies[i], c.Span)
				}
			}
		}
	}
	if T.IsUnion(xt) {
		for i := range targets {
			if targets[i] < 0 {
				targets[i] = fallback
			}
		}
		l.cur = start
		l.split(held, xt, targets, span)
	} else {
		l.jump(fallback, span)
	}
	outer := l.through
	l.through = -1
	l.jumps[node] = jump{exit: exit, next: -1, depth: len(l.scopes)}
	for i := 0; i < count; i++ {
		clause := l.tree.ListAt(n.C, i)
		c := l.tree.Node(clause)
		l.cur = bodies[i]
		l.open(true)
		if obj := l.info.Implicit[clause]; obj != 0 {
			// The variable of the case lives as long as the case does.
			v := l.adopt(obj)
			vt := l.obj(obj).Type
			switch {
			case !wants(obj):
			case direct[i] >= 0:
				bind(obj, v, mir.Copy(mir.Payload(held, int(direct[i])), vt), c.Span)
			case l.tree.ListLen(c.A) != 1 || c.Flag&syntax.FlagDefault != 0:
				bind(obj, v, mir.Copy(mir.LocalPlace(held), vt), c.Span)
			}
		}
		l.stmts(c.B)
		l.close(source.Span{Start: c.Span.End - 1, End: c.Span.End})
		l.jump(exit, span)
	}
	l.through = outer
	l.cur = exit
}

// ---- Maps

// compared lowers a key that a lookup or `delete` only compares with the keys of a map.
// A place of a move type that the map sees as an interface value is lent where it is,
// as an argument is: nothing leaves it.
func (l *lowerer) compared(node int32, want types.Type, span source.Span) mir.Operand {
	if l.staysPut(node) {
		return l.settle(l.lent(node, mir.PassLend, want)).Value
	}
	// A key that is wrapped into an optional or a union on its way to the type of
	// the keys is built around a borrow: what a place holds stays there.
	key := l.read(l.looked(node, want), span)
	if key.Kind == mir.OperandConst && l.info.Types.HasCleanup(want) {
		// A key of a type with a cleanup method, written as a constant, is a value
		// the statement makes. It is held in a temporary, which is cleaned up when
		// the statement is over, as the key of `m[k] = v` is where the map has it.
		key.Type = want
		key = mir.Copy(l.hold(key, span), want)
	}
	return key
}

// lookup lowers the read of `m[k]`: an optional that holds the value under the key
// when the map has one. No entry is made.
func (l *lowerer) lookup(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	u := T.Underlying(l.typeOf(n.A))
	from := l.path(n.A)
	key := l.compared(n.B, T.Key(u), n.Span)
	key.Type = T.Key(u)
	l.hashable(key, l.span(n.B))
	m, _ := l.commit(from)
	return l.compute(T.Optional(T.Elem(u)), mir.Stmt{Rv: mir.RvMapLookup, Base: m, A: key}, n.Span)
}

// hashable checks, before a statement looks a key up in a map, that the key holds no
// value of a type that cannot be compared. Only a key with an interface value in it
// can, and which type that holds is known when the program runs.
func (l *lowerer) hashable(key mir.Operand, span source.Span) {
	if l.info.Types.HoldsDynamic(key.Type) {
		l.invoke(mir.Term{Kind: mir.TermAssert, Panic: mir.PanicHash, X: key, Span: span})
	}
}

// compare returns `x op y` as a value of the boolean type t. Two values that hold
// interface values are compared by a terminator: the comparison panics when it meets
// two values of one type that cannot be compared.
func (l *lowerer) compare(op mir.Op, t types.Type, x mir.Operand, y mir.Operand, span source.Span) mir.Operand {
	if (op != mir.OpEq && op != mir.OpNe) || !l.info.Types.HoldsDynamic(x.Type) {
		return l.compute(t, mir.Stmt{Rv: mir.RvBinary, Op: op, A: x, B: y}, span)
	}
	result := mir.LocalPlace(l.temp(types.Bool, span))
	l.invoke(mir.Term{Kind: mir.TermCompare, Op: op, X: x, Y: y, Dests: []mir.Place{result}, Span: span})
	return mir.Copy(result, t)
}

// ---- Returning from a function that can fail

// succeed assigns to the result of a function that can fail the success that holds
// values: one for each result the function declares.
func (l *lowerer) succeed(values []mir.Operand, span source.Span) {
	l.build(mir.LocalPlace(l.rets()[0]), mir.AltPresent, values, span)
}

// returnFailing lowers a `return` in a function declared with `! E`.
func (l *lowerer) returnFailing(node int32) {
	n := l.tree.Node(node)
	if l.inBody() && (l.tree.ListLen(n.A) == 0 || l.info.Aux[node] == check.ReturnsStanding) {
		// The results as they stand, which the function around the loop has.
		l.handBack(loopBare, false, n.Span)
		return
	}
	l.returnFailingAs(node, mir.Operand{}, false, n.Span)
}

// returnFailingAs does the work of returnFailing. It also returns for the body of a
// loop over a function that was left by a `return`: node is 0 then, and the function
// returns its results as they stand, or, with given, the result that the body
// computed, whole.
func (l *lowerer) returnFailingAs(node int32, whole mir.Operand, given bool, span source.Span) {
	T := &l.info.Types
	cf := l.self(l.returner())
	res := l.rets()[0]
	rt := l.f.Locals[res].Type
	count, list := 0, int32(0)
	if node != 0 {
		list = l.tree.Node(node).A
		count = l.tree.ListLen(list)
	}
	first := int32(0)
	if count > 0 {
		first = l.tree.ListAt(list, 0)
	}
	if given {
		count = 1
	}
	resultType := func(i int) types.Type {
		return l.obj(cf.Results[i]).Type
	}
	// A deferred call may read and assign the results the function gives names to,
	// so the values of the `return` are stored in them first, the deferred calls run,
	// and the result is gathered from them afterwards.
	named := len(l.order) > 0 && l.namesResults(cf)
	// A result that is returned by its name in its own position stays where it is.
	stays := make([]bool, len(cf.Results))
	if named && !given && count == 1 && len(cf.Results) == 1 {
		stays[0] = l.stays(node, list, 0, l.variable(cf.Results[0]).Root)
	}
	standing := func() []mir.Operand {
		out := []mir.Operand{}
		for i, obj := range cf.Results {
			out = append(out, mir.Copy(l.variable(obj), resultType(i)))
		}
		return out
	}
	last := func(values []mir.Operand) []mir.Operand {
		if !named {
			return values
		}
		for i, obj := range cf.Results {
			if !stays[i] {
				l.use(l.variable(obj), values[i], span)
			}
		}
		l.runDefers(span, true)
		return standing()
	}
	values := []mir.Operand{}
	switch {
	case count == 0, count == 1 && len(cf.Results) == 1 && stays[0]:
		// Success, with the results as they stand.
		if named {
			l.runDefers(span, true)
		}
		l.succeed(standing(), span)
	case !given && count == 1 && len(cf.Results) > 1 && T.Kind(l.nodeType(first)) == types.KindTuple:
		// The values of a call become the values of this function.
		for i, v := range l.call(first) {
			v = l.part(first, i, v)
			v.Type = resultType(i)
			values = append(values, v)
		}
		l.succeed(last(values), span)
	case count == 1:
		// One expression is the whole result: the checker recorded whether it is the
		// value or the error, unless it is a result of this type already.
		v := whole
		if !given {
			v = l.value(first, rt)
		}
		v.Type = rt
		if named {
			// Success goes through the named results; an error leaves them behind.
			whole := l.hold(l.fix(v, span), span)
			present, failed := l.block(), l.block()
			targets := make([]int32, 2)
			targets[mir.AltPresent], targets[mir.AltAbsent] = present, failed
			l.split(whole.Root, rt, targets, span)
			l.cur = failed
			l.use(mir.LocalPlace(res), mir.Copy(whole, rt), span)
			l.leave(span)
			l.cur = present
			l.succeed(last(l.taken(whole.Root, rt, mir.AltPresent, span)), span)
		} else {
			l.use(mir.LocalPlace(res), v, span)
		}
	default:
		for i := 0; i < count; i++ {
			if named {
				stays[i] = l.stays(node, list, i, l.variable(cf.Results[i]).Root)
			}
			if stays[i] {
				values = append(values, mir.Operand{})
				continue
			}
			// A result may be named in the value of another.
			v := l.fix(l.value(l.tree.ListAt(list, i), resultType(i)), span)
			v.Type = resultType(i)
			values = append(values, v)
		}
		l.computed(node)
		l.succeed(last(values), span)
	}
	if named {
		l.exit(span)
		return
	}
	l.leave(span)
}
