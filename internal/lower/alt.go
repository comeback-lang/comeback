package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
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
	for at := first; at != 0; at = l.info.Convs[at].Next {
		conv := l.info.Convs[at]
		s := mir.Stmt{Rv: mir.RvBuild, Args: []mir.Operand{}}
		switch conv.Kind {
		case check.ConvNone:
			s.Alt = mir.AltAbsent
		case check.ConvSome, check.ConvValue:
			s.Alt = mir.AltPresent
			s.Args = append(s.Args, o)
		case check.ConvError:
			s.Alt = mir.AltAbsent
			s.Args = append(s.Args, o)
		case check.ConvMember:
			s.Alt = conv.Index
			s.Args = append(s.Args, o)
		case check.ConvInterface:
			o = l.intoInterface(o, conv.To, span)
			continue
		default:
			broken("an implicit conversion of an unknown kind")
		}
		o = l.compute(conv.To, s, span)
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
	return obj != 0 && l.info.Objects[obj].Kind == check.ObjAbsent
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
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: dest, Alt: int32(alt), Args: values, Span: span})
}

// leave ends the current block with a return.
func (l *lowerer) leave(span source.Span) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	l.end(mir.Term{Kind: mir.TermReturn, Span: span})
	l.dead()
}

// resultType returns the one type a call of a function that can fail yields: its
// results, or its error.
func (l *lowerer) resultType(cf check.Func) types.Type {
	T := &l.info.Types
	list := []types.Type{}
	for _, obj := range cf.Results {
		list = append(list, l.info.Objects[obj].Type)
	}
	if len(list) == 1 {
		return T.Result(list[0], cf.Err)
	}
	return T.Result(T.Tuple(list), cf.Err)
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
	held := l.hold(x, span).Root
	absent, present := l.block(), l.block()
	l.split(held, wt, []int32{absent, present}, span)
	l.cur = absent
	handler := l.tree.Node(n.C)
	if handler.Kind == syntax.NodeReturn {
		l.passOn(held, wt, n.C)
		l.cur = present
		return l.taken(held, wt, mir.AltPresent, span)
	}
	// The error of a result is a variable of the block: `err`, or the name it gives.
	if obj := l.info.Implicit[node]; obj != 0 && T.Under(wt) == types.KindResult {
		l.use(l.variable(obj), mir.Copy(mir.Payload(held, mir.AltAbsent), T.Err(wt)), span)
	}
	count := l.tree.ListLen(handler.A)
	switch l.info.Aux[node] {
	case check.OrFallback:
		// The last statement of the block is the value to go on with.
		vt := mir.Holds(*T, wt, mir.AltPresent)
		result := mir.LocalPlace(l.temp(vt, span))
		for i := 0; i < count-1; i++ {
			l.stmt(l.tree.ListAt(handler.A, i))
		}
		last := l.tree.Node(l.tree.ListAt(handler.A, count-1))
		v := l.value(last.A, vt)
		v.Type = vt
		l.use(result, v, last.Span)
		join := l.block()
		l.jump(join, span)
		l.cur = present
		l.use(result, mir.Copy(mir.Payload(held, mir.AltPresent), vt), span)
		l.jump(join, span)
		l.cur = join
		return []mir.Operand{mir.Copy(result, vt)}
	case check.OrLeaves:
		l.stmts(handler.A)
		// The checker found that the block never reaches its end.
		l.end(mir.Term{Kind: mir.TermUnreachable, Span: span})
		l.cur = present
		return l.taken(held, wt, mir.AltPresent, span)
	}
	// The block ends, and nothing waits for a value.
	l.stmts(handler.A)
	join := l.block()
	l.jump(join, span)
	l.cur = present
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
		res := l.f.Results[0]
		e.Type = T.Err(l.f.Locals[res].Type)
		l.build(mir.LocalPlace(res), mir.AltAbsent, []mir.Operand{e}, span)
	case len(l.f.Results) == 1:
		l.build(mir.LocalPlace(l.f.Results[0]), mir.AltAbsent, []mir.Operand{}, span)
	}
	l.leave(span)
}

// ---- The test for presence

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
	x := l.value(l.tree.ListAt(decl.B, 0), types.Invalid)
	wt := x.Type
	held := l.hold(x, span).Root
	then, done := l.block(), l.block()
	els := done
	if n.D != 0 {
		els = l.block()
	}
	l.split(held, wt, []int32{els, then}, span)
	l.cur = then
	values := l.taken(held, wt, mir.AltPresent, span)
	for i, v := range values {
		l.store(l.tree.ListAt(decl.A, i), v)
	}
	l.stmt(n.C)
	l.jump(done, n.Span)
	if n.D != 0 {
		l.cur = els
		if obj := l.info.Implicit[node]; obj != 0 && T.Under(wt) == types.KindResult {
			l.use(l.variable(obj), mir.Copy(mir.Payload(held, mir.AltAbsent), T.Err(wt)), span)
		}
		l.stmt(n.D)
		l.jump(done, n.Span)
	}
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
		result := mir.LocalPlace(l.temp(to, span))
		done := l.block()
		targets := []int32{}
		for i := 0; i < T.NumMembers(ut); i++ {
			targets = append(targets, l.block())
		}
		l.split(held, ut, targets, span)
		for i := 0; i < T.NumMembers(ut); i++ {
			l.cur = targets[i]
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvInterface, Dest: result, A: mir.Copy(mir.Payload(held, i), T.Member(ut, i)), Span: span})
			l.jump(done, span)
		}
		l.cur = done
		return mir.Copy(result, to)
	case T.IsDynamic(o.Type):
		if T.Underlying(o.Type) == T.Underlying(to) {
			o.Type = to // the same values under another name
			return o
		}
		return l.compute(to, mir.Stmt{Rv: mir.RvAs, A: o}, span)
	}
	return l.compute(to, mir.Stmt{Rv: mir.RvInterface, A: o}, span)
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
		return l.compute(t, mir.Stmt{Rv: mir.RvBuild, Alt: int32(T.MemberIndex(t, o.Type)), Args: []mir.Operand{o}}, span)
	}
	return l.compute(t, mir.Stmt{Rv: mir.RvInterface, A: o}, span)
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
// through them. Control continues in the current block when the value is no t.
func (l *lowerer) ask(held int32, xt types.Type, t types.Type, span source.Span) []found {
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
		// Whether the value has the methods is found when the program runs.
		ot := T.Optional(t)
		seen := l.compute(ot, mir.Stmt{Rv: mir.RvAsMaybe, A: mir.Copy(mir.LocalPlace(held), xt)}, span)
		miss, hit := l.block(), l.block()
		l.split(seen.Place.Root, ot, []int32{miss, hit}, span)
		ways = append(ways, found{block: hit, value: mir.Copy(mir.Payload(seen.Place.Root, mir.AltPresent), t)})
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
	held := l.hold(x, span).Root
	if T.IsDynamic(xt) && T.IsDynamic(t) {
		return l.compute(ot, mir.Stmt{Rv: mir.RvAsMaybe, A: mir.Copy(mir.LocalPlace(held), xt)}, span)
	}
	result := mir.LocalPlace(l.temp(ot, span))
	done := l.block()
	ways := l.ask(held, xt, t, span)
	l.build(result, mir.AltAbsent, []mir.Operand{}, span)
	l.jump(done, span)
	for _, way := range ways {
		l.cur = way.block
		l.build(result, mir.AltPresent, []mir.Operand{l.as(way.value, t, span)}, span)
		l.jump(done, span)
	}
	l.cur = done
	return mir.Copy(result, ot)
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
	x := l.value(l.tree.Node(guard).A, types.Invalid)
	xt := x.Type
	held := l.hold(x, span).Root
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
		narrowed := obj != 0 && l.tree.ListLen(c.A) == 1
		for j := 0; j < l.tree.ListLen(c.A); j++ {
			t := l.info.TypeOf[l.tree.ListAt(c.A, j)]
			if !T.IsUnion(xt) {
				ways := l.ask(held, xt, t, c.Span)
				next := l.cur
				for _, way := range ways {
					l.cur = way.block
					if narrowed {
						l.use(l.variable(obj), l.as(way.value, t, c.Span), c.Span)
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
					l.use(l.variable(obj), l.as(mir.Copy(mir.Payload(held, m), member), t, c.Span), c.Span)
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
	l.jumps[node] = jump{exit: exit, next: -1}
	for i := 0; i < count; i++ {
		clause := l.tree.ListAt(n.C, i)
		c := l.tree.Node(clause)
		l.cur = bodies[i]
		if obj := l.info.Implicit[clause]; obj != 0 {
			vt := l.info.Objects[obj].Type
			switch {
			case direct[i] >= 0:
				l.use(l.variable(obj), mir.Copy(mir.Payload(held, int(direct[i])), vt), c.Span)
			case l.tree.ListLen(c.A) != 1 || c.Flag&syntax.FlagDefault != 0:
				l.use(l.variable(obj), mir.Copy(mir.LocalPlace(held), vt), c.Span)
			}
		}
		l.stmts(c.B)
		l.jump(exit, span)
	}
	l.through = outer
	l.cur = exit
}

// ---- Maps

// lookup lowers the read of `m[k]`: an optional that holds the value under the key
// when the map has one. No entry is made.
func (l *lowerer) lookup(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	u := T.Underlying(l.typeOf(n.A))
	from := l.path(n.A)
	key := l.fix(l.value(n.B, T.Key(u)), n.Span)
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
	l.build(mir.LocalPlace(l.f.Results[0]), mir.AltPresent, values, span)
}

// returnFailing lowers a `return` in a function declared with `! E`.
func (l *lowerer) returnFailing(node int32) {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	cf := l.info.Funcs[l.fn]
	res := l.f.Results[0]
	rt := l.f.Locals[res].Type
	count := l.tree.ListLen(n.A)
	first := int32(0)
	if count > 0 {
		first = l.tree.ListAt(n.A, 0)
	}
	resultType := func(i int) types.Type {
		return l.info.Objects[cf.Results[i]].Type
	}
	values := []mir.Operand{}
	switch {
	case count == 0:
		// Success, with the results as they stand.
		for i, obj := range cf.Results {
			values = append(values, mir.Copy(l.variable(obj), resultType(i)))
		}
		l.succeed(values, span)
	case count == 1 && len(cf.Results) > 1 && T.Kind(l.info.TypeOf[first]) == types.KindTuple:
		// The values of a call become the values of this function.
		for i, v := range l.call(first) {
			v = l.part(first, i, v)
			v.Type = resultType(i)
			values = append(values, v)
		}
		l.succeed(values, span)
	case count == 1:
		// One expression is the whole result: the checker recorded whether it is the
		// value or the error, unless it is a result of this type already.
		v := l.value(first, rt)
		v.Type = rt
		l.use(mir.LocalPlace(res), v, span)
	default:
		for i := 0; i < count; i++ {
			// A result may be named in the value of another.
			v := l.fix(l.value(l.tree.ListAt(n.A, i), resultType(i)), span)
			v.Type = resultType(i)
			values = append(values, v)
		}
		l.succeed(values, span)
	}
	l.leave(span)
}
