package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

func (l *lowerer) stmts(list int32) {
	for i := 0; i < l.tree.ListLen(list); i++ {
		l.stmt(l.tree.ListAt(list, i))
	}
}

// stmt lowers a statement in a scope of its own. A statement that has a block, or a
// header that may declare variables, is a block for what it declares.
func (l *lowerer) stmt(node int32) {
	n := l.tree.Node(node)
	block := false
	switch n.Kind {
	case syntax.NodeBlock, syntax.NodeUnsafe, syntax.NodeIf, syntax.NodeFor, syntax.NodeRange, syntax.NodeSwitch, syntax.NodeTypeSwitch, syntax.NodeSelect:
		block = true
	}
	l.open(block)
	l.statement(node)
	l.close(source.Span{Start: n.Span.End - 1, End: n.Span.End})
}

func (l *lowerer) statement(node int32) {
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeBlock:
		l.stmts(n.A)
	case syntax.NodeUnsafe:
		// A block like any other: the word allows what stands in it, and changes
		// nothing of what the statements do.
		l.stmts(l.tree.Node(n.A).A)
	case syntax.NodeConstDecl, syntax.NodeTypeDecl:
		// Constants are values the checker computed, and types need no code.
	case syntax.NodeVarDecl:
		for i := 0; i < l.tree.ListLen(n.A); i++ {
			l.varSpec(l.tree.ListAt(n.A, i))
		}
	case syntax.NodeExprStmt:
		if in := l.tree.Node(l.strip(n.A)); in.Kind == syntax.NodeUnary && in.Op == syntax.And {
			// `&x or { ... }`: x is looked at where it is.
			l.orPlace(l.strip(in.A), true)
			return
		} else if in.Kind == syntax.NodeUnary && in.Op == syntax.Arrow {
			// `<-ch`: what comes ends with the statement.
			l.receiveExpr(l.strip(n.A))
			return
		}
		l.unused = l.strip(n.A)
		l.call(n.A)
		l.unused = 0
	case syntax.NodeAssign:
		l.assignment(node)
	case syntax.NodeIncDec:
		op := mir.OpAdd
		if n.Op == syntax.Dec {
			op = mir.OpSub
		}
		t := l.target(n.A)
		p := l.reach(t, n.Span)
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBinary, Op: op, Dest: p, A: mir.Copy(p, t.typ), B: one(t.typ), Span: n.Span})
	case syntax.NodeIf:
		l.ifStmt(node)
	case syntax.NodeFor:
		l.loops++
		l.forStmt(node)
		l.loops--
	case syntax.NodeRange:
		l.loops++
		l.rangeStmt(node)
		l.loops--
	case syntax.NodeDefer:
		l.deferStmt(node)
	case syntax.NodeGo:
		l.goStmt(node)
	case syntax.NodeSend:
		l.sendStmt(node)
	case syntax.NodeSwitch:
		l.switchStmt(node)
	case syntax.NodeTypeSwitch:
		l.typeSwitch(node)
	case syntax.NodeSelect:
		l.selectStmt(node)
	case syntax.NodeReturn:
		l.returnStmt(node)
	case syntax.NodeBreak, syntax.NodeContinue:
		l.leaveTo(n.Kind == syntax.NodeContinue, l.info.Aux[node], n.Span)
	case syntax.NodeFallthrough:
		l.ends(l.falls, n.Span)
		l.jump(l.through, n.Span)
		l.dead()
	case syntax.NodeLabeled:
		l.stmt(n.B)
	default:
		broken("a statement of the kind " + n.Kind.String())
	}
}

// varSpec lowers one line of a `var` declaration inside a function.
func (l *lowerer) varSpec(spec int32) {
	n := l.tree.Node(spec)
	names, values := l.tree.ListLen(n.A), l.tree.ListLen(n.C)
	switch {
	case values == 0:
		for i := 0; i < names; i++ {
			ident := l.tree.ListAt(n.A, i)
			if obj := l.info.Ref[ident]; obj != 0 && !l.blank(ident) {
				// A variable of a type without a zero value has no value until it is
				// assigned, which the ownership checker sees to before every use.
				v := l.variable(obj)
				if t := l.obj(obj).Type; l.info.Types.HasZero(t) {
					l.use(v, mir.Zero(t), l.span(ident))
				}
			}
		}
	case values == names:
		for i := 0; i < names; i++ {
			l.declare(l.tree.ListAt(n.A, i), l.tree.ListAt(n.C, i))
		}
	default:
		value := l.tree.ListAt(n.C, 0)
		results := l.call(value)
		for i := 0; i < names; i++ {
			l.store(l.tree.ListAt(n.A, i), l.part(value, i, results[i]))
		}
	}
}

// declare gives the variable a name declares the value of an expression.
func (l *lowerer) declare(ident int32, value int32) {
	obj := l.info.Ref[ident]
	if obj == 0 || l.blank(ident) {
		if inner, amp := l.borrowOf(value); amp && l.info.Conv[value] != 0 {
			// `var _ Shape = &place`: the place is looked at where it is. Nothing
			// is lent, since no variable is there to hold it.
			place, t := l.commit(l.pathFor(inner, false))
			l.discard(mir.Copy(place, t), l.span(value))
			return
		}
		if inner := l.tree.Node(l.strip(value)); l.isPlace(value) && (inner.Kind != syntax.NodeIndex || l.info.Types.Under(l.typeOf(inner.A)) != types.KindMap) {
			// `var _, x = sts[0], 1` and `var _ Shape = sts[0]`: the place is
			// looked at where it is, as in `_ = sts[0]` (ruling of 2026-12-13). It
			// is not converted to the type the declaration names, which would move
			// it out of its place.
			place, t := l.commit(l.pathFor(value, false))
			l.discard(mir.Copy(place, t), l.span(value))
			return
		}
		if l.staysUnder(value) {
			// So is a part that stays in what the expression made, as in
			// `var _ Shape = mk()[0]`, which dies whole with the statement.
			place, t := l.place(value)
			l.discard(mir.Copy(place, t), l.span(value))
			return
		}
		// Computed for what computing it may do.
		l.discard(l.value(value, types.Invalid), l.span(value))
		return
	}
	o := l.obj(obj)
	if (borrows(o) || windows(o)) && l.depend(obj, value) {
		return
	}
	if l.carries(o) {
		l.carryInto(obj, l.value(value, o.Type), l.span(ident))
		return
	}
	v := l.value(value, o.Type)
	if windows(o) {
		v = l.windowOf(v, o.Written, l.span(value))
	}
	l.set(l.variable(obj), v, l.span(ident))
}

// borrows reports whether a local holds the address of a place that something else
// owns: one that was declared with `&`, and a window that stands for the place it was
// declared from, which owns its slice.
func borrows(o check.Object) bool {
	return o.Borrow || o.Stands
}

// addresses reports whether a local that stands for a place holds the address of it, as each does but one that
// is given the handle of a map.
func addresses(o check.Object) bool {
	return borrows(o) && !o.Handle
}

// windows reports whether a local holds the bits of a window, a length of its own over
// elements that something else owns.
func windows(o check.Object) bool {
	return o.Window && !o.Stands
}

// refer makes a variable that borrows stand for a place: a borrow gets its address, a
// window the bits of the slice that is there.
func (l *lowerer) refer(obj int32, place mir.Place, span source.Span) {
	l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: l.variable(obj), Base: place, Mut: l.obj(obj).Written, Span: span})
}

// windowUnder returns the `x[low:high]` that an expression is, with bounds that are
// computed when the program runs, also where conversions between names for one type show
// it under another one, as in `Nums(xs[1:])`: the window is cut as what it is, and only
// what uses it sees the name. ok is false for every other expression, and for the
// `s[:n]` of `s = s[:n]`, which is no window.
func (l *lowerer) windowUnder(node int32) (int32, bool) {
	node = l.strip(node)
	if inner, _, named := l.renamed(node); named {
		node = inner
	}
	ok := l.tree.Node(node).Kind == syntax.NodeSlice && l.info.ValueOf[node].Kind == constant.Unknown && !l.shortens(node)
	return node, ok
}

// cutUnder returns the window that is written under a `&`, as in `&x[low:high]`: see
// windowUnder.
func (l *lowerer) cutUnder(value int32) (int32, bool) {
	inner, ok := l.borrowOf(value)
	if !ok {
		return 0, false
	}
	return l.windowUnder(inner)
}

// depend gives a variable that borrows the place of `&x` to stand for, or the window
// `&s[a:b]`, and reports whether the value was written with `&`. A window that is
// written without it is a value like another, which the variable takes the bits of.
func (l *lowerer) depend(obj int32, value int32) bool {
	inner, ok := l.borrowOf(value)
	o := l.obj(obj)
	span := l.span(value)
	if !ok {
		if borrows(o) && l.lentPlace(value) {
			// What a call lends is read where it is, also without `&`.
			place, _ := l.commit(l.pathFor(value, o.Written))
			l.refer(obj, place, span)
			return true
		}
		return false
	}
	if window, ok := l.cutUnder(value); ok {
		c := l.cut(window, o.Written)
		at := l.variable(obj)
		v := l.slice(c)
		v.Type = l.typeOf(inner)
		l.use(at, v, span)
		return true
	}
	if first := l.info.Conv[value]; first != 0 && o.Seen && l.asInterfaces(value) {
		// An interface value that is lent the place, as an argument for a parameter
		// declared `inout` with an interface type is: a temporary holds the method
		// table and the address of the place, and the variable stands for it.
		write := o.Written
		from := inner
		if l.tree.Node(inner).Kind == syntax.NodeOr {
			// `&x or { ... }`: the place is what `or` finds, as for a borrow that is
			// declared from the form.
			from = value
		}
		place, t := l.commit(l.pathFor(from, write))
		at := mir.Copy(place, t)
		at.Span = span
		shown := l.shownAs(at, first, write, span)
		l.refer(obj, shown.Place, span)
		return true
	}
	place, _ := l.commit(l.pathFor(value, o.Written))
	l.refer(obj, place, span)
	return true
}

// dependent returns the object of the local borrow or window that a name refers to,
// or 0.
func (l *lowerer) dependent(node int32) int32 {
	node = l.strip(node)
	if l.tree.Node(node).Kind != syntax.NodeIdent {
		return 0
	}
	obj := l.info.Ref[node]
	if obj == 0 || l.obj(obj).Kind != check.ObjVar {
		return 0
	}
	o := l.obj(obj)
	if borrows(o) || windows(o) {
		return obj
	}
	if o.Param && o.Mode == types.ModeDefault && l.info.Types.Under(o.Type) == types.KindSlice {
		// A slice parameter in the default mode is a window in a header of the
		// function's own: the one thing it is ever assigned is another window of
		// itself, which the checker saw to.
		return obj
	}
	return 0
}

// store puts a value into the variable a name declares or refers to.
func (l *lowerer) store(ident int32, v mir.Operand) {
	obj := l.info.Ref[ident]
	if obj == 0 || l.blank(ident) {
		l.discard(v, l.span(ident))
		return
	}
	l.set(l.variable(obj), v, l.span(ident))
}

// ---- Assignment

// target is what the left side of an assignment names.
type target struct {
	blank bool
	entry bool        // an entry of a map: path is the map, key the key
	path  path        // the place assigned to, or the map
	typ   types.Type  // the type of the value assigned
	owner types.Type  // entry: the type of the map
	key   mir.Operand // entry: the key, fixed
	lent  bool        // a field of a view that borrows: field is the field, and what it is given is a borrow
	field types.Field
	keyAt source.Span // entry: where the key is written
}

// target lowers the left side of an assignment as far as it can be before the right
// side: what the place is made of, or the map and its key. The indices are checked
// and the entry of a map is made by reach, when the right side has been computed.
func (l *lowerer) target(node int32) target {
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	if l.blank(node) {
		return target{blank: true}
	}
	if n.Kind == syntax.NodeIndex {
		if mt := l.typeOf(n.A); T.Under(mt) == types.KindMap {
			m := l.path(n.A)
			u := T.Underlying(mt)
			key := l.fix(l.value(n.B, T.Key(u)), n.Span)
			return target{entry: true, path: m, typ: T.Elem(u), owner: mt, key: key, keyAt: l.span(n.B)}
		}
	}
	if f, ok := l.borrowing(node); ok {
		// The field is given another place to refer to, or another window. What it
		// referred to stays as it is.
		p := l.base(n.A)
		p.steps = append(p.steps, step{field: int(l.selection(l.info.Sel[node]).Path[0])})
		return target{path: p, typ: l.borrowIn(f), lent: true, field: f}
	}
	return target{path: l.path(node), typ: l.typeOf(node)}
}

// right lowers the value that a target is given.
func (l *lowerer) right(t target, value int32) mir.Operand {
	if t.lent {
		return l.lentTo(t.field, value)
	}
	return l.value(value, t.typ)
}

// reach returns the place a target stands for, with its indices checked and the
// entry of a map made. No code of the program may run between this and the use of
// the place.
func (l *lowerer) reach(t target, span source.Span) mir.Place {
	p, _ := l.commit(t.path)
	if t.entry {
		return l.entry(p, t.owner, t.key, t.keyAt, span, false)
	}
	return p
}

// put assigns a value to a target.
func (l *lowerer) put(t target, v mir.Operand, span source.Span) {
	if t.blank {
		l.discard(v, span)
		return
	}
	if t.entry {
		// The entry gets a value in place of the one it had, if it had one: the map
		// frees that, and what is stored is the first value of what is left.
		p, _ := l.commit(t.path)
		l.fill(l.entry(p, t.owner, t.key, t.keyAt, span, true), v, span)
		return
	}
	if h, ok := l.whole(t.path); ok {
		// A result that a deferred literal is handed through a holder: whatever the
		// holder had, it holds this value from here on. A value that is read from the
		// result itself, as in `r = r.next`, is out of it before that.
		if v.Reads() && !v.Place.Global && v.Place.Root == h {
			v = l.fix(v, span)
		}
		v.Type = t.typ
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: mir.LocalPlace(h), Alt: mir.AltPresent, Args: []mir.Operand{l.give(v)}, Span: span})
		return
	}
	l.use(l.reach(t, span), v, span)
}

// discard is what `_ = v` does with the value: nothing, but a place that is read for
// it is looked at, so that it has to hold a value there, as for any other use.
func (l *lowerer) discard(v mir.Operand, span source.Span) {
	if v.Kind == mir.OperandCopy && !l.isTemp(v) {
		l.read(v, span)
	}
	if v.Kind == mir.OperandConst && l.info.Types.HasCleanup(v.Type) {
		// A value of a type with a cleanup method, written as a constant, is made
		// here and dies here: held in a temporary, it is freed as the value a call
		// returns is, and its cleanup method runs.
		l.hold(v, span)
	}
}

// isPlace reports whether an expression names a variable or a part of one, also a part
// that is reached through a conversion between names for one type, as `Bag(b).items`.
// A method that is used as a value, as `b.m`, is none: it is a function value that the
// expression makes, held in a temporary, also where `b` is a variable.
func (l *lowerer) isPlace(node int32) bool {
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		obj := l.info.Ref[node]
		return obj != 0 && l.obj(obj).Kind == check.ObjVar
	case syntax.NodeSelector:
		if l.isMethodValue(node) {
			return false
		}
		return l.placeUnder(n.A)
	case syntax.NodeIndex:
		if k := T.Under(l.typeOf(n.A)); k == types.KindSlice || k == types.KindMap {
			return true
		}
		return l.placeUnder(n.A)
	case syntax.NodeUnary:
		return n.Op == syntax.Mul && l.placeUnder(n.A)
	case syntax.NodeCall, syntax.NodeOr, syntax.NodePart:
		return l.info.InPlace[node] || l.lentPlace(node)
	}
	return false
}

// appendCall returns the node of `append(p, ...)` when an expression is such a call
// whose first argument is a place that is named plainly, and 0 otherwise. The checker
// lets the result of such a call go back to that very place alone.
func (l *lowerer) appendCall(node int32) int32 {
	node = l.strip(node)
	n := l.tree.Node(node)
	if n.Kind != syntax.NodeCall {
		return 0
	}
	if c := l.callOf(node); c.Kind != check.CallBuiltin || c.Builtin != check.BuiltinAppend {
		return 0
	}
	if first := l.tree.ListAt(n.B, 0); !l.isPlace(first) || !l.namedPlainly(first) {
		return 0
	}
	return node
}

// namedPlainly reports whether a place is named by a variable, its fields, its elements
// and what its pointers own, with no call on the way. A slice that is reached through a
// conversion, as `Bag(b).items`, is taken over by `append` as a value is, and grows for
// whatever place the result is given to.
func (l *lowerer) namedPlainly(node int32) bool {
	for {
		node = l.strip(node)
		n := l.tree.Node(node)
		switch n.Kind {
		case syntax.NodeIdent:
			return true
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeUnary:
			node = n.A
		default:
			return false
		}
	}
}

var assignOps = map[syntax.Kind]mir.Op{
	syntax.AddAssign: mir.OpAdd, syntax.SubAssign: mir.OpSub, syntax.MulAssign: mir.OpMul,
	syntax.QuoAssign: mir.OpDiv, syntax.RemAssign: mir.OpRem, syntax.AndAssign: mir.OpAnd,
	syntax.OrAssign: mir.OpOr, syntax.XorAssign: mir.OpXor, syntax.AndNotAssign: mir.OpAndNot,
	syntax.ShlAssign: mir.OpShl, syntax.ShrAssign: mir.OpShr,
}

func (l *lowerer) assignment(node int32) {
	n := l.tree.Node(node)
	span := n.Span
	left, right := l.tree.ListLen(n.A), l.tree.ListLen(n.B)
	for i := 0; n.Op == syntax.Assign && left == right && i < left; i++ {
		l.neverComesBack(l.tree.ListAt(n.B, i), l.waysInC(l.tree.ListAt(n.A, i)))
	}
	if n.Op != syntax.Assign && n.Op != syntax.Define {
		// x op= y
		op := assignOps[n.Op]
		t := l.target(l.tree.ListAt(n.A, 0))
		y := l.tree.ListAt(n.B, 0)
		if op == mir.OpShl || op == mir.OpShr {
			// The count is lowered first, so that the entry of a map is reached last.
			count := l.fix(l.count(y, span), span)
			p := l.reach(t, span)
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBinary, Op: op, Dest: p, A: mir.Copy(p, t.typ), B: count, Span: span})
			return
		}
		v := l.fix(l.operand(l.value(y, t.typ)), span)
		p := l.reach(t, span)
		result := l.arithmetic(op, t.typ, mir.Copy(p, t.typ), v, l.span(y), span)
		l.use(p, result, span)
		return
	}
	switch {
	case left == 1 && right == 1:
		lhs, rhs := l.tree.ListAt(n.A, 0), l.tree.ListAt(n.B, 0)
		if call := l.appendCall(rhs); call != 0 && n.Op == syntax.Assign {
			// p = append(p, ...): the slice grows where it is.
			t := l.target(lhs)
			values, spread := l.appendArgs(t.typ, call)
			l.appendApply(l.reach(t, span), t.typ, values, spread, span)
			return
		}
		if inner := l.strip(rhs); l.shortens(inner) {
			// p = p[:n]: the slice is made shorter where it is. The two sides are one
			// place, which the checker saw to, so the place is found once.
			base, _, high := l.bounds(l.cut(inner, false))
			l.shorten(base, high, span)
			return
		}
		if n.Op == syntax.Define {
			l.declare(lhs, rhs)
			return
		}
		if obj := l.dependent(lhs); obj != 0 {
			// `u = &place` gives a borrow another place to stand for, and a variable
			// that holds a window is given another window. `u = value` without `&`
			// writes through the borrow, as an assignment to the place would.
			o := l.obj(obj)
			if _, amp := l.borrowOf(rhs); amp || windows(o) || o.Param || borrows(o) && o.ReadOnly && l.lentPlace(rhs) {
				if !l.depend(obj, rhs) {
					v := l.value(rhs, o.Type)
					if windows(o) {
						v = l.windowOf(v, o.Written, l.span(rhs))
					}
					l.use(l.variable(obj), v, span)
				}
				return
			}
		}
		t := l.target(lhs)
		if t.blank {
			l.discard(l.value(rhs, types.Invalid), span)
			return
		}
		l.put(t, l.right(t, rhs), span)
	case right == 1:
		// Several results of one call.
		targets := []target{}
		for i := 0; i < left; i++ {
			targets = append(targets, l.left(l.tree.ListAt(n.A, i), n.Op == syntax.Define))
		}
		value := l.tree.ListAt(n.B, 0)
		results := l.call(value)
		for i, t := range targets {
			l.put(t, l.part(value, i, results[i]), span)
		}
	default:
		// Every value is computed before any is assigned, as in `a, b = b, a`.
		targets := []target{}
		for i := 0; i < left; i++ {
			targets = append(targets, l.left(l.tree.ListAt(n.A, i), n.Op == syntax.Define))
		}
		// A value that is `append(p, ...)` for the place p it is assigned to grows
		// the slice where it is, as it does in an assignment of its own: what is
		// appended is computed with the other values, and added when p is assigned.
		values := []mir.Operand{}
		grows := []bool{}
		added := [][]mir.Operand{}
		spreads := []bool{}
		// A borrow that is given another place, `u, v = &a, &b`: the place is found
		// with the other values, and the variable stands for it when it is assigned.
		// bound has the variable, or 0.
		bound := []int32{}
		// A slice that is made shorter where it is, `p = p[:n]`: the bounds are
		// compared with the length where the value stands, and the slice is made
		// shorter when p is assigned. cuts has the place, or nothing.
		cuts := []mir.Place{}
		short := []bool{}
		for i := 0; i < right; i++ {
			rhs := l.tree.ListAt(n.B, i)
			bound = append(bound, 0)
			short = append(short, false)
			cuts = append(cuts, mir.Place{})
			if targets[i].blank {
				// The blank name takes no value: what is written for it is looked
				// at where it is, as in `_ = x`, and never moved out of its place.
				l.discard(l.value(rhs, types.Invalid), span)
				values = append(values, mir.Operand{})
				grows = append(grows, false)
				added = append(added, []mir.Operand{})
				spreads = append(spreads, false)
				continue
			}
			if inner := l.strip(rhs); l.shortens(inner) {
				base, _, high := l.bounds(l.cut(inner, false))
				cuts[i] = base
				short[i] = true
				values = append(values, high)
				grows = append(grows, false)
				added = append(added, []mir.Operand{})
				spreads = append(spreads, false)
				continue
			}
			if call := l.appendCall(rhs); call != 0 && (n.Op == syntax.Assign || !l.declares(l.tree.ListAt(n.A, i))) && !targets[i].blank {
				more, spread := l.appendArgs(targets[i].typ, call)
				values = append(values, mir.Operand{})
				grows = append(grows, true)
				added = append(added, more)
				spreads = append(spreads, spread)
				continue
			}
			if obj := l.dependent(l.tree.ListAt(n.A, i)); obj != 0 {
				inner, amp := l.borrowOf(rhs)
				if amp || borrows(l.obj(obj)) && l.lentPlace(rhs) && (l.obj(obj).ReadOnly || l.declares(l.tree.ListAt(n.A, i))) {
					o := l.obj(obj)
					bound[i] = obj
					if window, ok := l.cutUnder(rhs); ok {
						v := l.slice(l.cut(window, o.Written))
						v.Type = l.typeOf(inner)
						values = append(values, v)
					} else if place, t := l.commit(l.pathFor(rhs, o.Written)); windows(o) || o.Handle {
						// The window that a call lends: the variable takes its bits. So it does of a map
						// that it has the handle of, which another assignment of the statement may replace.
						values = append(values, l.bitsOf(place, t, o.Written, l.span(rhs)))
					} else {
						values = append(values, mir.Copy(mir.LocalPlace(l.stand(place, t, o.Written, l.span(rhs))), t))
					}
					grows = append(grows, false)
					added = append(added, []mir.Operand{})
					spreads = append(spreads, false)
					continue
				}
				if o := l.obj(obj); windows(o) {
					// A variable that holds a window is given another one: the bits
					// of a window, or a window of a slice that is where it is.
					v := l.value(rhs, o.Type)
					if w := l.windowOf(v, o.Written, l.span(rhs)); w.Place.Root != v.Place.Root || w.Kind != v.Kind {
						values = append(values, w)
					} else {
						values = append(values, l.fix(v, span))
					}
					bound[i] = obj
					grows = append(grows, false)
					added = append(added, []mir.Operand{})
					spreads = append(spreads, false)
					continue
				}
			}
			values = append(values, l.fix(l.right(targets[i], rhs), span))
			grows = append(grows, false)
			added = append(added, []mir.Operand{})
			spreads = append(spreads, false)
		}
		for i, t := range targets {
			if t.blank {
				continue
			}
			if lhs := l.strip(l.tree.ListAt(n.A, i)); n.Op != syntax.Assign && l.declares(lhs) && l.carries(l.obj(l.info.Ref[lhs])) {
				// A new variable that holds a function value which borrows is a
				// carrier, with an owner beside it.
				l.carryInto(l.info.Ref[lhs], values[i], l.span(lhs))
				continue
			}
			if grows[i] {
				l.appendApply(l.reach(t, span), t.typ, added[i], spreads[i], span)
				continue
			}
			if short[i] {
				// Another value of the statement may have made the slice shorter
				// still: the length is compared again, so that the slice never
				// grows back over elements it gave up.
				l.check(mir.PanicSliceHigh, values[i], l.length(cuts[i], t.typ, span), span)
				l.shorten(cuts[i], values[i], span)
				continue
			}
			if obj := bound[i]; obj != 0 {
				if borrows(l.obj(obj)) {
					l.refer(obj, values[i].Place, span)
				} else {
					l.use(l.variable(obj), values[i], span)
				}
				continue
			}
			l.put(t, values[i], span)
		}
	}
}

// left returns the target of one name or expression on the left of an assignment or
// of a short declaration.
func (l *lowerer) left(node int32, define bool) target {
	if !define || (!l.blank(node) && !l.declares(node)) {
		// An assignment, also the one that `:=` makes to a name its block already
		// declares: `row, n := append(row, 1), 2` grows `row` where it is.
		return l.target(node)
	}
	obj := l.info.Ref[node]
	if obj == 0 || l.blank(node) {
		return target{blank: true}
	}
	t := l.obj(obj).Type
	return target{path: path{root: l.variable(obj), typ: t, steps: []step{}}, typ: t}
}

// declares reports whether a name on the left of `:=` is declared there. A name that
// its block already declares is assigned.
func (l *lowerer) declares(node int32) bool {
	node = l.strip(node)
	obj := l.info.Ref[node]
	return obj != 0 && l.obj(obj).Ident == node
}

// ---- Control flow

func (l *lowerer) ifStmt(node int32) {
	n := l.tree.Node(node)
	if l.tree.Node(n.B).Kind == syntax.NodeAssign {
		l.ifPresent(node)
		return
	}
	if n.A != 0 {
		l.stmt(n.A)
	}
	cond := l.condition(n.B)
	then, done := l.block(), l.block()
	els := done
	if n.D != 0 {
		els = l.block()
	}
	l.branch(cond, then, els, l.span(n.B))
	l.cur = then
	l.stmt(n.C)
	l.jump(done, n.Span)
	if n.D != 0 {
		l.cur = els
		l.stmt(n.D)
		l.jump(done, n.Span)
	}
	l.cur = done
}

func (l *lowerer) forStmt(node int32) {
	n := l.tree.Node(node)
	if n.A != 0 {
		l.stmt(n.A)
	}
	header, body, post, exit := l.block(), l.block(), l.block(), l.block()
	l.jump(header, n.Span)
	l.cur = header
	if n.B != 0 {
		cond := l.condition(n.B)
		l.branch(cond, body, exit, l.span(n.B))
	} else {
		l.jump(body, n.Span)
	}
	l.jumps[node] = jump{exit: exit, next: post, depth: len(l.scopes)}
	l.cur = body
	l.stmt(n.D)
	l.jump(post, n.Span)
	l.cur = post
	// The value a turn leaves is read by what the program wrote next: the post
	// statement, or the condition when there is none.
	next := n.Span
	switch {
	case n.C != 0:
		next = l.span(n.C)
	case n.B != 0:
		next = l.span(n.B)
	}
	l.turn(n.A, n.Span, next)
	if n.C != 0 {
		l.stmt(n.C)
	}
	l.jump(header, n.Span)
	l.cur = exit
}

// turn starts the variables a three clause loop declares anew, before its post
// statement runs: each turn of the loop has variables of its own, which begin with the
// values the turn before left, as in Go since 1.22. Only a function literal that holds
// a copy of a variable can tell the difference, so it is done for the variables that
// such a literal captures: the variable of the turn ends, and what the post statement
// changes is the variable of the next turn. A value of a move type is not copied: it is still
// there, or the literal took it over, and only the ownership checker is told where the next turn
// has the variable (see mir.Local.Turn). read is where the program reads what the turn before left,
// for a message about that read.
func (l *lowerer) turn(init int32, span source.Span, read source.Span) {
	if init == 0 {
		return
	}
	n := l.tree.Node(init)
	if n.Kind != syntax.NodeAssign || n.Op != syntax.Define {
		return
	}
	for i := 0; i < l.tree.ListLen(n.A); i++ {
		obj := l.info.Ref[l.tree.ListAt(n.A, i)]
		if obj == 0 || l.blank(l.tree.ListAt(n.A, i)) {
			continue
		}
		o := l.obj(obj)
		if borrows(o) || windows(o) {
			continue
		}
		if !l.info.Types.IsCopy(o.Type) {
			if v := l.variable(obj); !v.Global && len(v.Proj) == 0 {
				l.f.Locals[v.Root].Turn = l.cur + 1
			}
			continue
		}
		if !l.copied[obj] {
			continue
		}
		l.open(false)
		v := l.variable(obj)
		next := mir.LocalPlace(l.temp(o.Type, span))
		l.use(next, mir.Copy(v, o.Type), read)
		l.emit(mir.Stmt{Kind: mir.StmtEnd, Locals: []int32{v.Root}, Span: span})
		l.use(v, mir.Copy(next, o.Type), read)
		l.close(span)
	}
}

func (l *lowerer) rangeStmt(node int32) {
	if body, ok := l.loopBodyOf(node); ok {
		l.rangeFunc(node, body)
		return
	}
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	define := n.Op == syntax.Define
	keyNode, valueNode := int32(0), int32(0)
	if l.tree.ListLen(n.A) > 0 {
		keyNode = l.tree.ListAt(n.A, 0)
	}
	if l.tree.ListLen(n.A) > 1 {
		valueNode = l.tree.ListAt(n.A, 1)
	}
	used := func(variable int32) bool {
		return variable != 0 && !l.blank(variable)
	}
	// store assigns the value of one iteration to where one of the loop's variables
	// is, as left found it.
	store := func(variable int32, t target, v mir.Operand) {
		if first := l.info.PartConv(variable, 0); first != 0 {
			// The variable is of a wider type: an optional of what the loop yields, say.
			v = l.wrap(v, first, l.span(variable))
		}
		v.Type = t.typ
		l.put(t, v, l.span(variable))
	}
	// give assigns the value of one iteration to one of the loop's variables.
	give := func(variable int32, v mir.Operand) {
		if used(variable) {
			store(variable, l.left(variable, define), v)
		}
	}
	// both assigns the two values of one iteration as an assignment of several
	// values does: where each of them goes is worked out before either is assigned,
	// so that in `for i, xs[i] = range ys` the element is the one at the `i` that
	// the turn before left.
	both := func(key mir.Operand, value mir.Operand) {
		if define || !used(keyNode) || !used(valueNode) {
			give(keyNode, key)
			give(valueNode, value)
			return
		}
		first, second := l.left(keyNode, false), l.left(valueNode, false)
		store(keyNode, first, key)
		store(valueNode, second, value)
	}
	header, body, post, exit := l.block(), l.block(), l.block(), l.block()
	l.jumps[node] = jump{exit: exit, next: post, depth: len(l.scopes)}
	// What one turn of the loop declares and makes lives until the turn is over.
	turn := source.Span{Start: n.Span.End - 1, End: n.Span.End}
	counter := func(t types.Type) mir.Place {
		p := mir.LocalPlace(l.temp(t, span))
		l.use(p, mir.Const(constant.MakeInt(constant.FromInt64(0)), t), span)
		return p
	}
	less := func(i mir.Place, t types.Type, limit mir.Operand) {
		cond := l.compute(types.Bool, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpLt, A: mir.Copy(i, t), B: limit}, span)
		l.branch(cond, body, exit, span)
	}
	step := func(i mir.Place, t types.Type, by mir.Operand) {
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBinary, Op: mir.OpAdd, Dest: i, A: mir.Copy(i, t), B: by, Span: span})
	}

	over := l.typeOf(n.B)
	u := T.Underlying(over)
	// A loop over `&x` lends each element where it is, to the variable of the loop:
	// for writing when the body writes through that variable.
	_, lends := l.borrowOf(n.B)
	lent := func(variable int32) int32 {
		if !lends || !used(variable) {
			return 0
		}
		return l.info.Ref[variable]
	}
	write := false
	for _, variable := range []int32{keyNode, valueNode} {
		if obj := lent(variable); obj != 0 && l.obj(obj).Written {
			write = true
		}
	}
	switch {
	case T.IsInteger(u):
		// for i := range n
		// A count of a type with a cleanup method is read, and the loop counts in
		// its underlying type: the checker has refused a variable of the loop, so
		// no value of that type is made.
		limit := l.fix(l.operand(l.value(n.B, over)), span)
		counted := limit.Type
		if limit.Kind == mir.OperandConst {
			counted = over
		}
		i := counter(counted)
		l.jump(header, span)
		l.cur = header
		less(i, counted, limit)
		l.cur = body
		l.open(true)
		give(keyNode, mir.Copy(i, counted))
		l.stmt(n.C)
		l.close(turn)
		l.jump(post, span)
		l.cur = post
		step(i, counted, one(counted))
	case l.info.Drained[node] && !T.IsCopy(over):
		// The loop owns what it ranges over, and the first element that is left leaves it on each
		// turn. What is there when the loop ends is freed with the temporary.
		own := l.temp(over, span)
		l.f.Locals[own].Drain = true
		l.use(mir.LocalPlace(own), l.value(n.B, over), l.span(n.B))
		holds, i := T.Elem(u), mir.Place{}
		if T.Kind(u) == types.KindMap {
			holds = T.Tuple([]types.Type{T.Key(u), T.Elem(u)})
		} else if used(keyNode) {
			i = counter(types.Int)
		}
		l.jump(header, span)
		l.cur = header
		l.open(true)
		came := l.compute(T.Optional(holds), mir.Stmt{Rv: mir.RvPop, Flag: true, Base: mir.LocalPlace(own)}, l.span(n.B))
		over := l.block()
		l.split(came.Place.Root, came.Type, []int32{mir.AltAbsent: over, mir.AltPresent: body}, span)
		l.cur = over
		l.ends(l.jumps[node].depth, span)
		l.jump(exit, span)
		l.cur = body
		parts := l.taken(came.Place.Root, came.Type, mir.AltPresent, span)
		if T.Kind(u) == types.KindMap {
			both(parts[0], parts[1])
		} else {
			both(mir.Copy(i, types.Int), parts[0])
		}
		l.stmt(n.C)
		l.close(turn)
		l.jump(post, span)
		l.cur = post
		if T.Kind(u) != types.KindMap && used(keyNode) {
			step(i, types.Int, mir.Int(1))
		}
	case T.Kind(u) == types.KindSlice || T.Kind(u) == types.KindArray || T.Kind(u) == types.KindString:
		// The value ranged over is computed once. A slice or string is held by its
		// header, which fixes the length; an array is copied only when the loop reads
		// its elements.
		base := mir.Place{}
		limit := mir.Operand{}
		measured := false
		window, cuts := l.cutUnder(n.B)
		switch {
		case lends && T.Kind(u) == types.KindArray:
			// The array stays where it is, and the loop stands for it.
			place, _ := l.commit(l.pathFor(n.B, write))
			base = mir.LocalPlace(l.stand(place, over, write, l.span(n.B)))
			limit = mir.Int(T.Len(u))
		case cuts && T.Kind(u) == types.KindSlice:
			// The loop borrows a part of a slice: it holds the window, made for
			// writing when the body writes through the variable of the loop.
			v := l.slice(l.cut(window, write))
			v.Type = over
			tmp := l.temp(over, span)
			l.f.Locals[tmp].Dependent = true
			l.use(mir.LocalPlace(tmp), v, l.span(n.B))
			base = mir.LocalPlace(tmp)
			measured = true
		case lends:
			// The loop borrows the whole slice until it ends: nothing else changes
			// the slice meanwhile, and nothing else reaches it when the loop writes.
			place, _ := l.commit(l.pathFor(n.B, write))
			tmp := l.temp(over, span)
			l.f.Locals[tmp].Dependent = true
			l.emit(mir.Stmt{Kind: mir.StmtBorrow, Dest: mir.LocalPlace(tmp), Base: place, Mut: write, Span: l.span(n.B)})
			base = mir.LocalPlace(tmp)
			measured = true
		case T.Kind(u) == types.KindArray:
			limit = mir.Int(T.Len(u))
			if used(valueNode) {
				value := l.value(n.B, over)
				tmp := l.temp(over, span)
				l.use(mir.LocalPlace(tmp), value, span)
				base = mir.LocalPlace(tmp)
			} else {
				l.value(n.B, over)
			}
		default:
			// The loop reads the slice and does not use it up: it borrows it. What
			// it borrows is held, not frozen: the body may assign elements.
			at, before := l.cur, len(l.f.Blocks[l.cur].Stmts)
			base = l.view(l.value(n.B, over), span)
			if l.cur != at {
				before = 0 // behind the check of an index, as in `range rows[k].cells`
			}
			if stmts := l.f.Blocks[l.cur].Stmts; len(stmts) > before && T.Kind(u) == types.KindSlice {
				if last := stmts[len(stmts)-1]; l.bits(last.Dest) && last.Dest.Root == base.Root && (last.Kind == mir.StmtBorrow || last.Rv == mir.RvUse && last.A.Kind == mir.OperandCopy && !T.IsCopy(last.A.Type)) {
					l.f.Blocks[l.cur].Stmts[len(stmts)-1].Flag = true
				}
			}
			measured = true
		}
		i := counter(types.Int)
		l.jump(header, span)
		l.cur = header
		if measured {
			// The length is asked of what the loop holds on every turn, so that the
			// hold lasts as long as the loop does.
			limit = l.compute(types.Int, mir.Stmt{Rv: mir.RvLen, A: mir.Copy(base, over)}, span)
		}
		less(i, types.Int, limit)
		l.cur = body
		l.open(true)
		by := mir.Int(1)
		if T.Kind(u) == types.KindString {
			packed := l.compute(types.Int, mir.Stmt{Rv: mir.RvDecode, A: mir.Copy(base, over), B: mir.Copy(i, types.Int)}, span)
			by = l.compute(types.Int, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpShr, A: packed, B: mir.Const(constant.MakeInt(constant.FromInt64(32)), types.Uint)}, span)
			switch {
			case used(valueNode) && used(keyNode) && !define:
				both(mir.Copy(i, types.Int), l.compute(types.Int32, mir.Stmt{Rv: mir.RvConvert, A: packed}, span))
			case used(valueNode):
				give(keyNode, mir.Copy(i, types.Int))
				give(valueNode, l.compute(types.Int32, mir.Stmt{Rv: mir.RvConvert, A: packed}, span))
			default:
				give(keyNode, mir.Copy(i, types.Int))
			}
		} else {
			element := mir.Operand{}
			if used(valueNode) && !lends {
				element = mir.Copy(mir.Index(base, i.Root), T.Elem(u))
				if !define {
					// As for a map: the element is read before anything is assigned.
					element = l.fix(element, span)
				}
			}
			if obj := lent(valueNode); obj != 0 {
				give(keyNode, mir.Copy(i, types.Int))
				l.refer(obj, mir.Index(base, i.Root), l.span(valueNode))
			} else {
				both(mir.Copy(i, types.Int), element)
			}
		}
		l.stmt(n.C)
		l.close(turn)
		l.jump(post, span)
		l.cur = post
		step(i, types.Int, by)
	case T.Kind(u) == types.KindMap:
		// The loop walks the positions the map had entries at when it started, so
		// the body may assign, delete and insert.
		// The loop stands for the map until it ends. A loop that copies holds the
		// variable and leaves its entries to the body; one that lends each entry
		// borrows the map as a whole.
		place := mir.Place{}
		if lends {
			place, _ = l.commit(l.pathFor(n.B, write))
		} else {
			place, _ = l.commit(l.path(n.B))
		}
		m := mir.Place{}
		from := n.B
		if inner, amp := l.borrowOf(n.B); amp {
			from = inner
		}
		if obj := l.dependent(from); obj != 0 && l.obj(obj).Handle {
			// A variable that has the handle of a map may be given another one in the body: the loop has
			// the handle for itself, as a loop over a window has that.
			m = l.bitsOf(place, over, false, l.span(n.B)).Place
		} else {
			m = mir.LocalPlace(l.stand(place, over, write, l.span(n.B)))
			if !lends {
				l.f.Blocks[l.cur].Stmts[len(l.f.Blocks[l.cur].Stmts)-1].Flag = true
			}
		}
		end := l.compute(types.Int, mir.Stmt{Rv: mir.RvMapEnd, Base: m}, span)
		pos := counter(types.Int)
		l.jump(header, span)
		l.cur = header
		at := l.compute(types.Int, mir.Stmt{Rv: mir.RvMapNext, Base: m, A: mir.Copy(pos, types.Int), B: end}, span)
		found := l.compute(types.Bool, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpGe, A: at, B: mir.Int(0)}, span)
		l.branch(found, body, exit, span)
		l.cur = body
		l.open(true)
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBinary, Op: mir.OpAdd, Dest: pos, A: at, B: mir.Int(1), Span: span})
		// Both parts of the entry are read before either is assigned: what the loop
		// assigns to may be an expression that runs code of the program, and that
		// code may replace the map, which leaves the position meaning nothing.
		key, value := mir.Operand{}, mir.Operand{}
		// part makes a variable of the loop stand for a part of the entry where the
		// map holds it, and reports whether the variable is one that borrows.
		part := func(variable int32, rv mir.RvalueKind) bool {
			obj := lent(variable)
			if obj == 0 || !(borrows(l.obj(obj)) || windows(l.obj(obj))) {
				return false
			}
			dest := l.variable(obj)
			mut := rv == mir.RvMapValue && l.obj(obj).Written
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: rv, Dest: dest, Base: m, A: at, Flag: l.f.Locals[dest.Root].Ref, Mut: mut, Span: l.span(variable)})
			return true
		}
		keyLent, valueLent := part(keyNode, mir.RvMapKey), part(valueNode, mir.RvMapValue)
		if used(keyNode) && !keyLent {
			key = l.compute(T.Key(u), mir.Stmt{Rv: mir.RvMapKey, Base: m, A: at}, span)
		}
		if used(valueNode) && !valueLent {
			value = l.compute(T.Elem(u), mir.Stmt{Rv: mir.RvMapValue, Base: m, A: at}, span)
		}
		switch {
		case !keyLent && !valueLent:
			both(key, value)
		case !keyLent:
			give(keyNode, key)
		case !valueLent:
			give(valueNode, value)
		}
		l.stmt(n.C)
		l.close(turn)
		l.jump(post, span)
		l.cur = post
	case T.Kind(u) == types.KindChan:
		// for v := range ch: each turn receives, until the channel is closed and empty. The
		// loop has a handle of its own, as the body may give the variable another channel.
		ch := l.read(l.looked(n.B, types.Invalid), l.span(n.B))
		l.jump(header, span)
		l.cur = header
		l.open(true)
		came := l.compute(T.Optional(T.Elem(u)), mir.Stmt{Rv: mir.RvReceive, A: ch}, l.span(n.B))
		over := l.block()
		l.split(came.Place.Root, came.Type, []int32{mir.AltAbsent: over, mir.AltPresent: body}, span)
		l.cur = over
		l.ends(l.jumps[node].depth, span)
		l.jump(exit, span)
		l.cur = body
		if used(keyNode) {
			give(keyNode, l.taken(came.Place.Root, came.Type, mir.AltPresent, l.span(keyNode))[0])
		}
		l.stmt(n.C)
		l.close(turn)
		l.jump(post, span)
		l.cur = post
	default:
		broken("a range over the type " + T.String(over))
	}
	l.jump(header, span)
	l.cur = exit
}

func (l *lowerer) switchStmt(node int32) {
	n := l.tree.Node(node)
	span := n.Span
	if n.A != 0 {
		l.stmt(n.A)
	}
	if n.D != 0 {
		// The value of a switch over cursors, whose cases are comparisons. What it is made
		// from belongs to the switch, as for every other value, and lives until its end.
		l.statement(n.D)
	}
	tagged := n.B != 0
	tag := mir.Operand{}
	tagType := types.Bool
	if tagged {
		tagType = l.typeOf(n.B)
		tag = l.read(l.looked(n.B, tagType), span) // compared with every case
		if tag.Kind == mir.OperandConst {
			tag = mir.Copy(l.hold(tag, span), tagType)
		}
	}
	count := l.tree.ListLen(n.C)
	bodies := []int32{}
	for i := 0; i < count; i++ {
		bodies = append(bodies, l.block())
	}
	exit := l.block()
	fallback := exit
	// A switch on a closed enum that has no `default` names every member, so no value
	// of the type gets past its cases. One that does was made in `unsafe` and is no
	// member: the program ends there with a fatal error, and the mistake does not
	// spread.
	// A case may hold a `break` in the block of an `or`, which leaves the switch.
	l.jumps[node] = jump{exit: exit, next: -1, depth: len(l.scopes)}
	trap := tagged && l.info.Types.IsEnum(tagType)
	for i := 0; i < count; i++ {
		if l.tree.Node(l.tree.ListAt(n.C, i)).Flag&syntax.FlagDefault != 0 {
			trap = false
		}
	}
	if trap {
		fallback = l.block()
		at := l.cur
		l.cur = fallback
		l.end(mir.Term{Kind: mir.TermTrap, A: tag, Span: span})
		l.cur = at
	}
	for i := 0; i < count; i++ {
		c := l.tree.Node(l.tree.ListAt(n.C, i))
		if c.Flag&syntax.FlagDefault != 0 {
			fallback = bodies[i]
			continue
		}
		for j := 0; j < l.tree.ListLen(c.A); j++ {
			v := l.tree.ListAt(c.A, j)
			cond := mir.Operand{}
			// What a case makes to be compared is over before control divides.
			l.open(false)
			switch {
			case tagged && l.isNone(v):
				cond = l.absent(tag, false, types.Bool, l.span(v))
			case tagged && l.info.Tag[v] != 0:
				// For this case the value of the switch is wrapped first, as the left
				// side of `==` would be.
				first := l.info.Tag[v]
				to := types.Invalid
				for at := first; at != 0; at = l.conv(at).Next {
					to = l.conv(at).To
				}
				wide := l.read(l.wrapAs(tag, first, true, l.span(v)), l.span(v))
				cond = l.compare(mir.OpEq, types.Bool, wide, l.looked(v, to), l.span(v))
			case tagged:
				cond = l.compare(mir.OpEq, types.Bool, tag, l.looked(v, tagType), l.span(v))
			default:
				cond = l.value(v, tagType)
			}
			l.close(l.span(v))
			next := l.block()
			l.branch(cond, bodies[i], next, l.span(v))
			l.cur = next
		}
	}
	l.jump(fallback, span)
	outer, falls := l.through, l.falls
	for i := 0; i < count; i++ {
		c := l.tree.Node(l.tree.ListAt(n.C, i))
		l.through = -1
		if i+1 < count {
			l.through = bodies[i+1]
		}
		l.cur = bodies[i]
		l.falls = len(l.scopes)
		l.open(true)
		l.stmts(c.B)
		l.close(source.Span{Start: c.Span.End - 1, End: c.Span.End})
		l.jump(exit, span)
	}
	l.through, l.falls = outer, falls
	l.cur = exit
}

// returnStmt lowers a `return`. A named result that is returned in its own position stays
// where it is (stays).
func (l *lowerer) returnStmt(node int32) {
	if fi := l.returner(); fi >= 0 && l.info.Lends(l.info.Funcs[fi]) {
		switch cf := l.info.Funcs[fi]; {
		case len(cf.Results) > 1 && cf.Fails:
			l.returnSeveralOr(node)
		case len(cf.Results) > 1:
			l.returnSeveral(node)
		default:
			l.returnLent(node)
		}
		return
	}
	if l.fails() {
		l.returnFailing(node)
		return
	}
	n := l.tree.Node(node)
	span := n.Span
	count := l.tree.ListLen(n.A)
	if l.inBody() && (count == 0 || l.info.Aux[node] == check.ReturnsStanding) {
		// The results as they stand, which the function around the loop has.
		l.handBack(loopBare, false, span)
		return
	}
	results := l.rets()
	values := []mir.Operand{}
	stays := make([]bool, len(results))
	switch {
	case count == 0:
	case count == 1 && len(results) > 1:
		value := l.tree.ListAt(n.A, 0)
		for i, v := range l.call(value) {
			values = append(values, l.part(value, i, v))
		}
	default:
		for i := 0; i < count; i++ {
			if stays[i] = l.stays(node, n.A, i, results[i]); stays[i] {
				values = append(values, mir.Operand{})
				continue
			}
			if fi := l.returner(); fi >= 0 {
				l.neverComesBack(l.tree.ListAt(n.A, i), l.waysToResult(l.info.Funcs[fi]))
			}
			v := l.value(l.tree.ListAt(n.A, i), l.f.Locals[results[i]].Type)
			if count > 1 {
				v = l.fix(v, span) // a result may be named in the value of another
			}
			values = append(values, v)
		}
	}
	l.computed(node)
	for i, v := range values {
		if stays[i] {
			continue
		}
		v.Type = l.f.Locals[results[i]].Type
		if c, borrowed := l.carriedBy(v); borrowed && len(c.sources) > 0 && !l.inBody() {
			l.kept = append(l.kept, carried{owner: results[i], sources: c.sources})
		}
		l.use(mir.LocalPlace(results[i]), v, span)
	}
	l.leave(span)
}

// names reports whether an expression names a variable.
func (l *lowerer) names(node int32, obj int32) bool {
	if l.tree.Node(node).Kind == syntax.NodeIdent && l.info.Ref[node] == obj {
		return true
	}
	for _, child := range l.tree.Children(node) {
		if l.names(child, obj) {
			return true
		}
	}
	return false
}

// changes reports whether computing an expression may change a variable: it calls a
// function, or a block in it assigns something. A conversion and the builtins that only
// compute a value change nothing.
func (l *lowerer) changes(node int32) bool {
	switch n := l.tree.Node(node); n.Kind {
	case syntax.NodeAssign, syntax.NodeIncDec:
		return true
	case syntax.NodeCall:
		switch call := l.callOf(node); call.Kind {
		case check.CallConversion:
		case check.CallBuiltin:
			switch call.Builtin {
			case check.BuiltinLen, check.BuiltinCap, check.BuiltinMin, check.BuiltinMax, check.BuiltinNew, check.BuiltinSame, check.BuiltinShared, check.BuiltinMake:
			default:
				return true
			}
		default:
			return true
		}
	}
	for _, child := range l.tree.Children(node) {
		if l.changes(child) {
			return true
		}
	}
	return false
}
