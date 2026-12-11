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
func (l *lowerer) value(node int32, want types.Type) mir.Operand {
	first := l.info.Conv[node]
	if first == 0 {
		return l.plain(node, want)
	}
	o := mir.Operand{}
	if l.info.Convs[first].Kind != check.ConvNone {
		// The expression has its own type here, and the first step says what it becomes.
		o = l.plain(node, types.Invalid)
	}
	return l.wrap(o, first, l.span(node))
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
	switch n.Kind {
	case syntax.NodeParen:
		return l.value(n.A, want)
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex:
		if n.Kind == syntax.NodeIndex && l.under(l.typeOf(n.A)) == types.KindMap {
			return l.lookup(node)
		}
		p, t := l.place(node)
		return mir.Copy(p, t)
	case syntax.NodeSlice:
		return l.window(node)
	case syntax.NodeCall, syntax.NodeOr:
		results := l.call(node)
		if len(results) != 1 {
			broken("an expression with " + plural(len(results)) + " where one value is needed")
		}
		return results[0]
	case syntax.NodeTypeAssert:
		return l.typeAssert(node)
	case syntax.NodeUnary:
		return l.unary(node)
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
}

// step is one field or one index of a path.
type step struct {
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
	case syntax.NodeIdent:
		if l.info.ValueOf[node].Kind != constant.Unknown {
			break
		}
		obj := l.info.Ref[node]
		if obj == 0 || l.info.Objects[obj].Kind != check.ObjVar {
			broken("the name `" + l.tree.Name(node) + "` used as a variable")
		}
		return path{root: l.variable(obj), typ: l.info.Objects[obj].Type, steps: []step{}}
	case syntax.NodeSelector:
		if l.info.ValueOf[node].Kind != constant.Unknown {
			break
		}
		sel := l.info.Selections[l.info.Sel[node]]
		if sel.Kind != types.FieldSel {
			broken("a selector that is not a field")
		}
		p := l.path(n.A)
		for _, field := range sel.Path {
			p.steps = append(p.steps, step{field: int(field)})
		}
		return p
	case syntax.NodeIndex:
		if l.info.ValueOf[node].Kind != constant.Unknown || l.under(l.typeOf(n.A)) == types.KindMap {
			break // a constant, or what a map holds under a key: a value, not a place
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
	case syntax.NodeCall:
		// A map seen through another map type is the map itself: `delete(M(t.m), k)`
		// deletes from `t.m`, also when `t.m` never held an entry and has no header
		// that the two could share.
		T := &l.info.Types
		if l.info.Calls[node].Kind == check.CallConversion && l.tree.ListLen(n.B) == 1 {
			arg := l.tree.ListAt(n.B, 0)
			if T.Under(l.typeOf(node)) == types.KindMap && T.Under(l.typeOf(arg)) == types.KindMap && l.isPlace(arg) {
				return l.path(arg)
			}
		}
	}
	o := l.value(node, types.Invalid)
	return path{root: l.hold(o, n.Span), typ: o.Type, steps: []step{}}
}

// commit checks the indices of a path and returns the place, with its type. No code
// of the program may run between this and the use of the place.
func (l *lowerer) commit(p path) (mir.Place, types.Type) {
	T := &l.info.Types
	place, t := p.root, p.typ
	for _, s := range p.steps {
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
	o := l.value(node, types.Int)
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

// calls reports whether evaluating an expression may run code of the program, which
// could change a variable an earlier operand named.
func (l *lowerer) calls(node int32) bool {
	n := l.tree.Node(node)
	if n.Kind == syntax.NodeOr && l.tree.Node(n.C).Kind == syntax.NodeBlock {
		return true // the block may run anything
	}
	if n.Kind == syntax.NodeCall {
		call := l.info.Calls[node]
		pure := call.Kind == check.CallConversion
		if call.Kind == check.CallBuiltin {
			switch call.Builtin {
			case check.BuiltinLen, check.BuiltinCap, check.BuiltinMin, check.BuiltinMax:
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
		return l.fix(x, l.span(node))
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

// window lowers `x[low:high]`.
func (l *lowerer) window(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	// The bounds are computed first, in the order they are written, and compared
	// with the length only then: computing a bound may change the length.
	from := l.path(n.A)
	low, high := mir.Int(0), mir.Operand{}
	if n.B != 0 {
		low = l.index(n.B)
	}
	if n.C != 0 {
		high = l.index(n.C)
	}
	base, t := l.commit(from)
	size := l.length(base, t, span)
	if n.C != 0 {
		l.check(mir.PanicSliceHigh, high, size, l.span(n.C))
	} else {
		high = size
	}
	if n.B != 0 {
		l.check(mir.PanicSliceLow, low, high, l.span(n.B))
	}
	result := l.typeOf(node)
	if T.Under(result) != types.KindString && T.Under(result) != types.KindSlice {
		broken("a window of the type " + T.String(result))
	}
	return l.compute(result, mir.Stmt{Rv: mir.RvWindow, Base: base, A: low, B: high, Flag: l.info.Aux[node] == 1}, span)
}

var unaryOps = map[syntax.Kind]mir.Op{syntax.Sub: mir.OpNeg, syntax.Not: mir.OpNot, syntax.Xor: mir.OpCompl}

func (l *lowerer) unary(node int32) mir.Operand {
	n := l.tree.Node(node)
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
		result := l.temp(t, span)
		l.use(mir.LocalPlace(result), l.value(n.A, t), span)
		right, done := l.block(), l.block()
		if n.Op == syntax.LogicalAnd {
			l.branch(mir.Copy(mir.LocalPlace(result), t), right, done, span)
		} else {
			l.branch(mir.Copy(mir.LocalPlace(result), t), done, right, span)
		}
		l.cur = right
		l.use(mir.LocalPlace(result), l.value(n.B, t), span)
		l.jump(done, span)
		l.cur = done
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
			return l.absent(l.value(other, types.Invalid), op == mir.OpNe, t, span)
		}
		// The operands have one type: that of the side that is not an untyped constant.
		operands := l.info.TypeOf[n.A]
		if T.IsUntyped(operands) || operands == types.Invalid {
			operands = l.typeOf(n.B)
		}
		x := l.first(n.A, operands, n.B)
		y := l.value(n.B, operands)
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
	ct := l.info.TypeOf[node]
	if T.IsUntyped(ct) || ct == types.Invalid {
		ct = types.Uint
	}
	y := l.value(node, ct)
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
	if T.Underlying(x.Type) == T.Underlying(to) {
		x.Type = to // the same values under another name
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
	switch T.Kind(u) {
	case types.KindStruct:
		l.use(result, mir.Zero(t), span)
		for i := 0; i < count; i++ {
			e, v := part(i)
			field := i // by position, unless the element names its field
			if e != v {
				field = int(l.info.Aux[e])
			}
			ft := T.Field(u, field).Type
			l.use(mir.Field(result, field), l.value(v, ft), l.span(v))
		}
	case types.KindArray, types.KindSlice:
		if T.Kind(u) == types.KindArray {
			l.use(result, mir.Zero(t), span)
		} else {
			size := mir.Int(int64(l.info.Aux[node]))
			l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMakeSlice, Dest: result, A: size, B: size, Span: span})
		}
		elem := T.Elem(u)
		// An element with an index is put there, and one without follows the element
		// before it.
		at := int64(0)
		for i := 0; i < count; i++ {
			e, v := part(i)
			if e != v {
				index, _ := constant.ToInt(l.info.ValueOf[l.tree.Node(e).A])
				at = int64(index.Uint64())
			}
			l.use(mir.IndexConst(result, at), l.value(v, elem), l.span(v))
			at++
		}
	case types.KindMap:
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMakeMap, Dest: result, Span: span})
		for i := 0; i < count; i++ {
			e := l.tree.Node(l.tree.ListAt(n.B, i))
			key := l.fix(l.value(e.A, T.Key(u)), e.Span)
			value := l.fix(l.value(e.B, T.Elem(u)), e.Span)
			l.use(l.entry(result, t, key, l.span(e.A), e.Span), value, e.Span)
		}
	default:
		broken("a literal of the type " + T.String(t))
	}
	return mir.Copy(result, t)
}

// entry returns the place of the entry of a map under a key, creating the entry when
// the map has none. at is where the program wrote the key.
func (l *lowerer) entry(m mir.Place, t types.Type, key mir.Operand, at source.Span, span source.Span) mir.Place {
	T := &l.info.Types
	l.hashable(key, at)
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: T.Elem(T.Underlying(t)), Ref: true, Span: span})
	ref := mir.LocalPlace(int32(len(l.f.Locals) - 1))
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvMapEntry, Dest: ref, Base: m, A: key, Span: span})
	return ref
}
