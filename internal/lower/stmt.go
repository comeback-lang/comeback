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

func (l *lowerer) stmt(node int32) {
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeBlock:
		l.stmts(n.A)
	case syntax.NodeConstDecl, syntax.NodeTypeDecl:
		// Constants are values the checker computed, and types need no code.
	case syntax.NodeVarDecl:
		for i := 0; i < l.tree.ListLen(n.A); i++ {
			l.varSpec(l.tree.ListAt(n.A, i))
		}
	case syntax.NodeExprStmt:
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
		l.forStmt(node)
	case syntax.NodeRange:
		l.rangeStmt(node)
	case syntax.NodeSwitch:
		l.switchStmt(node)
	case syntax.NodeTypeSwitch:
		l.typeSwitch(node)
	case syntax.NodeReturn:
		l.returnStmt(node)
	case syntax.NodeBreak, syntax.NodeContinue:
		j, ok := l.jumps[l.info.Aux[node]]
		if !ok {
			broken("a `break` or `continue` without a statement to refer to")
		}
		if n.Kind == syntax.NodeBreak {
			l.jump(j.exit, n.Span)
		} else {
			l.jump(j.next, n.Span)
		}
		l.dead()
	case syntax.NodeFallthrough:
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
				l.use(l.variable(obj), mir.Zero(l.info.Objects[obj].Type), l.span(ident))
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
		l.value(value, types.Invalid) // computed for what computing it may do
		return
	}
	t := l.info.Objects[obj].Type
	v := l.value(value, t)
	l.use(l.variable(obj), v, l.span(ident))
}

// store puts a value into the variable a name declares or refers to.
func (l *lowerer) store(ident int32, v mir.Operand) {
	obj := l.info.Ref[ident]
	if obj == 0 || l.blank(ident) {
		return
	}
	l.use(l.variable(obj), v, l.span(ident))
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
	return target{path: l.path(node), typ: l.typeOf(node)}
}

// reach returns the place a target stands for, with its indices checked and the
// entry of a map made. No code of the program may run between this and the use of
// the place.
func (l *lowerer) reach(t target, span source.Span) mir.Place {
	p, _ := l.commit(t.path)
	if t.entry {
		return l.entry(p, t.owner, t.key, t.keyAt, span)
	}
	return p
}

// put assigns a value to a target.
func (l *lowerer) put(t target, v mir.Operand, span source.Span) {
	if t.blank {
		return
	}
	l.use(l.reach(t, span), v, span)
}

// isPlace reports whether an expression names a variable or a part of one.
func (l *lowerer) isPlace(node int32) bool {
	T := &l.info.Types
	node = l.strip(node)
	n := l.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		obj := l.info.Ref[node]
		return obj != 0 && l.info.Objects[obj].Kind == check.ObjVar
	case syntax.NodeSelector:
		return l.isPlace(n.A)
	case syntax.NodeIndex:
		if k := T.Under(l.typeOf(n.A)); k == types.KindSlice || k == types.KindMap {
			return true
		}
		return l.isPlace(n.A)
	}
	return false
}

// appendCall returns the node of `append(p, ...)` when an expression is such a call
// whose first argument is a place, and 0 otherwise.
func (l *lowerer) appendCall(node int32) int32 {
	node = l.strip(node)
	n := l.tree.Node(node)
	if n.Kind != syntax.NodeCall {
		return 0
	}
	if c := l.info.Calls[node]; c.Kind != check.CallBuiltin || c.Builtin != check.BuiltinAppend {
		return 0
	}
	if !l.isPlace(l.tree.ListAt(n.B, 0)) {
		return 0
	}
	return node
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
		v := l.fix(l.value(y, t.typ), span)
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
		if n.Op == syntax.Define {
			l.declare(lhs, rhs)
			return
		}
		t := l.target(lhs)
		if t.blank {
			l.value(rhs, types.Invalid)
			return
		}
		l.put(t, l.value(rhs, t.typ), span)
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
		for i := 0; i < right; i++ {
			rhs := l.tree.ListAt(n.B, i)
			if call := l.appendCall(rhs); call != 0 && n.Op == syntax.Assign && !targets[i].blank {
				more, spread := l.appendArgs(targets[i].typ, call)
				values = append(values, mir.Operand{})
				grows = append(grows, true)
				added = append(added, more)
				spreads = append(spreads, spread)
				continue
			}
			values = append(values, l.fix(l.value(rhs, targets[i].typ), span))
			grows = append(grows, false)
			added = append(added, []mir.Operand{})
			spreads = append(spreads, false)
		}
		for i, t := range targets {
			if grows[i] {
				l.appendApply(l.reach(t, span), t.typ, added[i], spreads[i], span)
				continue
			}
			l.put(t, values[i], span)
		}
	}
}

// left returns the target of one name or expression on the left of an assignment or
// of a short declaration.
func (l *lowerer) left(node int32, define bool) target {
	if !define {
		return l.target(node)
	}
	obj := l.info.Ref[node]
	if obj == 0 || l.blank(node) {
		return target{blank: true}
	}
	t := l.info.Objects[obj].Type
	return target{path: path{root: l.variable(obj), typ: t, steps: []step{}}, typ: t}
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
	cond := l.value(n.B, types.Bool)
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
		cond := l.value(n.B, types.Bool)
		l.branch(cond, body, exit, l.span(n.B))
	} else {
		l.jump(body, n.Span)
	}
	l.jumps[node] = jump{exit: exit, next: post}
	l.cur = body
	l.stmt(n.D)
	l.jump(post, n.Span)
	l.cur = post
	if n.C != 0 {
		l.stmt(n.C)
	}
	l.jump(header, n.Span)
	l.cur = exit
}

func (l *lowerer) rangeStmt(node int32) {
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
	// give assigns the value of one iteration to one of the loop's variables.
	give := func(variable int32, v mir.Operand) {
		if variable == 0 || l.blank(variable) {
			return
		}
		t := l.left(variable, define)
		if first := l.info.PartConv(variable, 0); first != 0 {
			// The variable is of a wider type: an optional of what the loop yields, say.
			v = l.wrap(v, first, l.span(variable))
		}
		v.Type = t.typ
		l.put(t, v, l.span(variable))
	}
	used := func(variable int32) bool {
		return variable != 0 && !l.blank(variable)
	}
	header, body, post, exit := l.block(), l.block(), l.block(), l.block()
	l.jumps[node] = jump{exit: exit, next: post}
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
	switch {
	case T.IsInteger(u):
		// for i := range n
		limit := l.fix(l.value(n.B, over), span)
		i := counter(over)
		l.jump(header, span)
		l.cur = header
		less(i, over, limit)
		l.cur = body
		give(keyNode, mir.Copy(i, over))
		l.stmt(n.C)
		l.jump(post, span)
		l.cur = post
		step(i, over, one(over))
	case T.Kind(u) == types.KindSlice || T.Kind(u) == types.KindArray || T.Kind(u) == types.KindString:
		// The value ranged over is computed once. A slice or string is held by its
		// header, which fixes the length; an array is copied only when the loop reads
		// its elements.
		base := mir.Place{}
		limit := mir.Operand{}
		if T.Kind(u) == types.KindArray {
			limit = mir.Int(T.Len(u))
			if used(valueNode) {
				value := l.value(n.B, over)
				tmp := l.temp(over, span)
				l.use(mir.LocalPlace(tmp), value, span)
				base = mir.LocalPlace(tmp)
			} else {
				l.value(n.B, over)
			}
		} else {
			value := l.value(n.B, over)
			tmp := l.temp(over, span)
			l.use(mir.LocalPlace(tmp), value, span)
			base = mir.LocalPlace(tmp)
			limit = l.compute(types.Int, mir.Stmt{Rv: mir.RvLen, A: mir.Copy(base, over)}, span)
		}
		i := counter(types.Int)
		l.jump(header, span)
		l.cur = header
		less(i, types.Int, limit)
		l.cur = body
		by := mir.Int(1)
		if T.Kind(u) == types.KindString {
			packed := l.compute(types.Int, mir.Stmt{Rv: mir.RvDecode, A: mir.Copy(base, over), B: mir.Copy(i, types.Int)}, span)
			by = l.compute(types.Int, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpShr, A: packed, B: mir.Const(constant.MakeInt(constant.FromInt64(32)), types.Uint)}, span)
			give(keyNode, mir.Copy(i, types.Int))
			if used(valueNode) {
				give(valueNode, l.compute(types.Int32, mir.Stmt{Rv: mir.RvConvert, A: packed}, span))
			}
		} else {
			element := mir.Operand{}
			if used(valueNode) {
				element = mir.Copy(mir.Index(base, i.Root), T.Elem(u))
				if !define {
					// As for a map: the element is read before anything is assigned.
					element = l.fix(element, span)
				}
			}
			give(keyNode, mir.Copy(i, types.Int))
			give(valueNode, element)
		}
		l.stmt(n.C)
		l.jump(post, span)
		l.cur = post
		step(i, types.Int, by)
	case T.Kind(u) == types.KindMap:
		// The loop walks the positions the map had entries at when it started, so
		// the body may assign, delete and insert.
		// The body may also change what the map is reached through, so the way to
		// it is checked again before every entry.
		from := l.path(n.B)
		m, _ := l.commit(from)
		end := l.compute(types.Int, mir.Stmt{Rv: mir.RvMapEnd, Base: m}, span)
		pos := counter(types.Int)
		l.jump(header, span)
		l.cur = header
		m, _ = l.commit(from)
		at := l.compute(types.Int, mir.Stmt{Rv: mir.RvMapNext, Base: m, A: mir.Copy(pos, types.Int), B: end}, span)
		found := l.compute(types.Bool, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpGe, A: at, B: mir.Int(0)}, span)
		l.branch(found, body, exit, span)
		l.cur = body
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBinary, Op: mir.OpAdd, Dest: pos, A: at, B: mir.Int(1), Span: span})
		// Both parts of the entry are read before either is assigned: what the loop
		// assigns to may be an expression that runs code of the program, and that
		// code may replace the map, which leaves the position meaning nothing.
		key, value := mir.Operand{}, mir.Operand{}
		if used(keyNode) {
			key = l.compute(T.Key(u), mir.Stmt{Rv: mir.RvMapKey, Base: m, A: at}, span)
		}
		if used(valueNode) {
			value = l.compute(T.Elem(u), mir.Stmt{Rv: mir.RvMapValue, Base: m, A: at}, span)
		}
		give(keyNode, key)
		give(valueNode, value)
		l.stmt(n.C)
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
	tagged := n.B != 0
	tag := mir.Operand{}
	tagType := types.Bool
	if tagged {
		tagType = l.typeOf(n.B)
		tag = l.fix(l.value(n.B, tagType), span)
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
	for i := 0; i < count; i++ {
		c := l.tree.Node(l.tree.ListAt(n.C, i))
		if c.Flag&syntax.FlagDefault != 0 {
			fallback = bodies[i]
			continue
		}
		for j := 0; j < l.tree.ListLen(c.A); j++ {
			v := l.tree.ListAt(c.A, j)
			cond := mir.Operand{}
			switch {
			case tagged && l.isNone(v):
				cond = l.absent(tag, false, types.Bool, l.span(v))
			case tagged && l.info.Tag[v] != 0:
				// For this case the value of the switch is wrapped first, as the left
				// side of `==` would be.
				first := l.info.Tag[v]
				to := types.Invalid
				for at := first; at != 0; at = l.info.Convs[at].Next {
					to = l.info.Convs[at].To
				}
				wide := l.fix(l.wrap(tag, first, l.span(v)), l.span(v))
				cond = l.compare(mir.OpEq, types.Bool, wide, l.value(v, to), l.span(v))
			case tagged:
				cond = l.compare(mir.OpEq, types.Bool, tag, l.value(v, tagType), l.span(v))
			default:
				cond = l.value(v, tagType)
			}
			next := l.block()
			l.branch(cond, bodies[i], next, l.span(v))
			l.cur = next
		}
	}
	l.jump(fallback, span)
	outer := l.through
	l.jumps[node] = jump{exit: exit, next: -1}
	for i := 0; i < count; i++ {
		c := l.tree.Node(l.tree.ListAt(n.C, i))
		l.through = -1
		if i+1 < count {
			l.through = bodies[i+1]
		}
		l.cur = bodies[i]
		l.stmts(c.B)
		l.jump(exit, span)
	}
	l.through = outer
	l.cur = exit
}

func (l *lowerer) returnStmt(node int32) {
	if l.fn >= 0 && l.info.Funcs[l.fn].Fails {
		l.returnFailing(node)
		return
	}
	n := l.tree.Node(node)
	span := n.Span
	count := l.tree.ListLen(n.A)
	results := l.f.Results
	values := []mir.Operand{}
	switch {
	case count == 0:
	case count == 1 && len(results) > 1:
		value := l.tree.ListAt(n.A, 0)
		for i, v := range l.call(value) {
			values = append(values, l.part(value, i, v))
		}
	default:
		for i := 0; i < count; i++ {
			v := l.value(l.tree.ListAt(n.A, i), l.f.Locals[results[i]].Type)
			if count > 1 {
				v = l.fix(v, span) // a result may be named in the value of another
			}
			values = append(values, v)
		}
	}
	for i, v := range values {
		v.Type = l.f.Locals[results[i]].Type
		l.use(mir.LocalPlace(results[i]), v, span)
	}
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	l.end(mir.Term{Kind: mir.TermReturn, Span: span})
	l.dead()
}
