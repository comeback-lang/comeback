package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// call lowers a call and returns its results: none, one or several.
func (l *lowerer) call(node int32) []mir.Operand {
	node = l.strip(node)
	n := l.tree.Node(node)
	if n.Kind == syntax.NodeOr {
		return l.orExpr(node)
	}
	if n.Kind != syntax.NodeCall {
		return []mir.Operand{l.value(node, types.Invalid)}
	}
	if v := l.info.ValueOf[node]; v.Kind != constant.Unknown {
		return []mir.Operand{l.value(node, types.Invalid)}
	}
	target := l.info.Calls[node]
	switch target.Kind {
	case check.CallConversion:
		return []mir.Operand{l.conversion(node)}
	case check.CallBuiltin:
		return l.builtin(node, target.Builtin)
	case check.CallInterface:
		return l.callInterface(node)
	case check.CallFunc, check.CallMethod:
	default:
		broken("a call the checker did not resolve")
	}
	span := n.Span
	callee := l.info.Funcs[target.Func]
	args := []mir.Arg{}
	receiver := path{}
	lent := false // the receiver is `inout`: the method works on the place itself
	if target.Kind == check.CallMethod {
		// The receiver: the value the method was selected on, or the embedded field
		// that has the method.
		selector := l.strip(n.A)
		sel := l.info.Selections[l.info.Sel[selector]]
		receiver = l.path(l.tree.Node(selector).A)
		for _, field := range sel.Path {
			receiver.steps = append(receiver.steps, step{field: int(field)})
		}
		recv := l.info.Objects[callee.Recv]
		lent = recv.Mode == types.ModeInout
		if !lent {
			p, _ := l.commit(receiver)
			arg := mir.Arg{Value: mir.Copy(p, recv.Type)}
			if l.rest(n.B) {
				arg.Value = l.fix(arg.Value, span)
			}
			args = append(args, arg)
		}
	}

	values := l.arguments(node, callee)
	if lent {
		// The place is checked after the arguments are computed: computing them
		// may have changed what its indices are compared with.
		p, _ := l.commit(receiver)
		args = append(args, mir.Arg{Value: mir.Copy(p, l.info.Objects[callee.Recv].Type), Ref: true})
	}
	for _, v := range values {
		args = append(args, mir.Arg{Value: v})
	}
	dests, results := l.yields(callee, span)
	l.invoke(mir.Term{Kind: mir.TermCall, Func: target.Func, Args: args, Dests: dests, Span: span})
	return results
}

// arguments lowers the arguments of a call of a function or a method: one value for
// each parameter, of the type of the parameter.
func (l *lowerer) arguments(node int32, callee check.Func) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	target := l.info.Calls[node]
	// The values of the arguments, one for each parameter.
	params := len(callee.Params)
	variadic := T.Variadic(callee.Sig)
	paramType := func(i int) types.Type {
		t := l.info.Objects[callee.Params[min(i, params-1)]].Type
		if variadic && i >= params-1 {
			return T.Elem(T.Underlying(t))
		}
		return t
	}
	values := []mir.Operand{}
	count := l.tree.ListLen(n.B)
	spread := n.Flag&syntax.FlagVariadic != 0
	switch {
	case target.Spread:
		from := l.tree.ListAt(n.B, 0)
		for i, v := range l.call(from) {
			values = append(values, l.part(from, i, v))
		}
	case spread:
		for i := 0; i < count; i++ {
			values = append(values, l.argument(n.B, i, l.info.Objects[callee.Params[i]].Type))
		}
	default:
		for i := 0; i < count; i++ {
			values = append(values, l.argument(n.B, i, paramType(i)))
		}
	}
	if variadic && !spread {
		// The values past the fixed parameters become one slice.
		fixed := params - 1
		st := l.info.Objects[callee.Params[fixed]].Type
		extra := len(values) - fixed
		packed := mir.Zero(st)
		if extra > 0 {
			size := mir.Int(int64(extra))
			packed = l.compute(st, mir.Stmt{Rv: mir.RvMakeSlice, A: size, B: size}, span)
			for i := 0; i < extra; i++ {
				l.use(mir.IndexConst(packed.Place, int64(i)), values[fixed+i], span)
			}
		}
		kept := []mir.Operand{}
		for i := 0; i < fixed; i++ {
			kept = append(kept, values[i])
		}
		kept = append(kept, packed)
		values = kept
	}
	for i := range values {
		values[i].Type = l.info.Objects[callee.Params[i]].Type
	}
	return values
}

// yields makes the temporaries the results of a call go to, and returns them as
// places and as the values of the call.
func (l *lowerer) yields(callee check.Func, span source.Span) ([]mir.Place, []mir.Operand) {
	results := []mir.Operand{}
	dests := []mir.Place{}
	if callee.Fails {
		// One value: what the function declares, or its error.
		t := l.resultType(callee)
		dest := mir.LocalPlace(l.temp(t, span))
		dests = append(dests, dest)
		results = append(results, mir.Copy(dest, t))
	} else {
		for _, obj := range callee.Results {
			t := l.info.Objects[obj].Type
			dest := mir.LocalPlace(l.temp(t, span))
			dests = append(dests, dest)
			results = append(results, mir.Copy(dest, t))
		}
	}
	return dests, results
}

// invoke ends the current block with a terminator that continues in a new block: a
// call, or another step that may panic.
func (l *lowerer) invoke(t mir.Term) {
	if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
		l.dead()
	}
	next := l.block()
	t.Then = next
	l.end(t)
	l.cur = next
}

// callInterface lowers the call of a method that an interface asks for. On an
// interface value the call goes through its method table. On a union it goes to the
// method of the member the value holds: a switch on the tag, and a direct call.
func (l *lowerer) callInterface(node int32) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	callee := l.info.Funcs[l.info.Calls[node].Func]
	selector := l.strip(n.A)
	sel := l.info.Selections[l.info.Sel[selector]]
	from := l.tree.Node(selector).A
	receiver := l.value(from, types.Invalid)
	if l.rest(n.B) || T.IsUnion(receiver.Type) {
		// The value the method is called on is the one the receiver had before the
		// arguments ran.
		receiver = mir.Copy(l.hold(receiver, span), receiver.Type)
	}
	values := l.arguments(node, callee)
	dests, results := l.yields(callee, span)
	if !T.IsUnion(receiver.Type) {
		if receiver.Kind != mir.OperandCopy {
			receiver = mir.Copy(l.hold(receiver, span), receiver.Type)
		}
		args := []mir.Arg{{Value: receiver}}
		for _, v := range values {
			args = append(args, mir.Arg{Value: v})
		}
		l.invoke(mir.Term{Kind: mir.TermCallMethod, Slot: sel.Index, Args: args, Dests: dests, Span: span})
		return results
	}
	ut := receiver.Type
	held := receiver.Place.Root
	done := l.block()
	targets := []int32{}
	for i := 0; i < T.NumMembers(ut); i++ {
		targets = append(targets, l.block())
	}
	l.split(held, ut, targets, span)
	for i := 0; i < T.NumMembers(ut); i++ {
		l.cur = targets[i]
		own := T.Lookup(T.Member(ut, i), sel.Asked.Name)
		if own.Kind != types.MethodSel {
			broken("a member of a union without a method the union lists")
		}
		method := l.info.Funcs[own.Method.Func]
		place := mir.Payload(held, i)
		for _, field := range own.Path {
			place = mir.Field(place, int(field))
		}
		args := []mir.Arg{{Value: mir.Copy(place, l.info.Objects[method.Recv].Type)}}
		for _, v := range values {
			args = append(args, mir.Arg{Value: v})
		}
		l.end(mir.Term{Kind: mir.TermCall, Func: own.Method.Func, Args: args, Dests: dests, Then: done, Span: span})
	}
	l.cur = done
	return results
}

// rest reports whether any argument of a list may run code of the program.
func (l *lowerer) rest(list int32) bool {
	for i := 0; i < l.tree.ListLen(list); i++ {
		if l.calls(l.tree.ListAt(list, i)) {
			return true
		}
	}
	return false
}

// argument lowers argument i of a list. Its value is fixed when a later argument
// could change it.
func (l *lowerer) argument(list int32, i int, want types.Type) mir.Operand {
	node := l.tree.ListAt(list, i)
	v := l.value(node, want)
	for j := i + 1; j < l.tree.ListLen(list); j++ {
		if l.calls(l.tree.ListAt(list, j)) {
			return l.fix(v, l.span(node))
		}
	}
	return v
}

// builtin lowers the call of a builtin function.
func (l *lowerer) builtin(node int32, b check.Builtin) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	arg := func(i int) int32 {
		return l.tree.ListAt(n.B, i)
	}
	count := l.tree.ListLen(n.B)
	none := []mir.Operand{}
	switch b {
	case check.BuiltinLen, check.BuiltinCap:
		x := l.value(arg(0), types.Invalid)
		if u := T.Underlying(x.Type); T.Kind(u) == types.KindArray {
			return []mir.Operand{mir.Int(T.Len(u))}
		}
		rv := mir.RvLen
		if b == check.BuiltinCap {
			rv = mir.RvCap
		}
		return []mir.Operand{l.compute(types.Int, mir.Stmt{Rv: rv, A: x}, span)}
	case check.BuiltinAppend:
		// An append that is not `p = append(p, ...)`: the checker allows it only when
		// the first argument is a new value, which a temporary then holds.
		first := l.value(arg(0), l.typeOf(node))
		first.Type = l.typeOf(node)
		p := l.hold(l.fix(first, span), span)
		l.appendTo(p, l.typeOf(node), node)
		return []mir.Operand{mir.Copy(p, l.typeOf(node))}
	case check.BuiltinCopy:
		dst := l.argument(n.B, 0, types.Invalid)
		src := l.value(arg(1), types.Invalid)
		return []mir.Operand{l.compute(types.Int, mir.Stmt{Rv: mir.RvCopy, A: dst, B: src}, span)}
	case check.BuiltinDelete:
		from := l.path(arg(0))
		u := T.Underlying(l.typeOf(arg(0)))
		key := l.fix(l.value(arg(1), T.Key(u)), span)
		key.Type = T.Key(u)
		l.hashable(key, l.span(arg(1)))
		m, _ := l.commit(from)
		if l.unused == node {
			l.emit(mir.Stmt{Kind: mir.StmtDelete, Base: m, A: key, Span: span})
			return none
		}
		// The entry that was removed is the value of the call.
		key.Type = T.Key(u)
		return []mir.Operand{l.compute(T.Optional(T.Elem(u)), mir.Stmt{Rv: mir.RvMapTake, Base: m, A: key}, span)}
	case check.BuiltinClear:
		p, _ := l.place(arg(0))
		l.emit(mir.Stmt{Kind: mir.StmtClear, Base: p, Span: span})
		return none
	case check.BuiltinMake:
		t := l.typeOf(node)
		if T.Under(t) == types.KindMap {
			// A size is only a hint, which this version does not use; its value is
			// still computed, for what computing it may do.
			if count > 1 {
				l.value(arg(1), types.Int)
			}
			return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvMakeMap}, span)}
		}
		size := l.index(arg(1))
		l.check(mir.PanicMakeLen, size, mir.Operand{}, l.span(arg(1)))
		room := size
		if count > 2 {
			room = l.index(arg(2))
			l.check(mir.PanicMakeCap, size, room, l.span(arg(2)))
		}
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvMakeSlice, A: size, B: room}, span)}
	case check.BuiltinMin, check.BuiltinMax:
		t := l.typeOf(node)
		op := mir.OpMin
		if b == check.BuiltinMax {
			op = mir.OpMax
		}
		result := l.argument(n.B, 0, t)
		for i := 1; i < count; i++ {
			result = l.compute(t, mir.Stmt{Rv: mir.RvBinary, Op: op, A: result, B: l.argument(n.B, i, t)}, span)
		}
		return []mir.Operand{result}
	case check.BuiltinPanic:
		message := l.value(arg(0), types.String)
		if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
			l.dead()
		}
		l.end(mir.Term{Kind: mir.TermPanic, A: message, Span: span})
		l.dead()
		return none
	case check.BuiltinPrint, check.BuiltinPrintln:
		args := []mir.Operand{}
		for i := 0; i < count; i++ {
			args = append(args, l.argument(n.B, i, types.Invalid))
		}
		l.emit(mir.Stmt{Kind: mir.StmtPrint, Args: args, Flag: b == check.BuiltinPrintln, Span: span})
		return none
	}
	broken("a builtin without a lowering")
	return none
}

// appendTo lowers the call `append(p, ...)` for a slice that is already in the place
// p, and leaves the longer slice there.
func (l *lowerer) appendTo(p mir.Place, t types.Type, node int32) {
	values, spread := l.appendArgs(t, node)
	l.appendApply(p, t, values, spread, l.span(node))
}

// appendArgs lowers what an `append` adds: single values, or with `...` one slice or
// string whose elements are added. The values are fixed, so that the caller may do
// other work before it applies them.
func (l *lowerer) appendArgs(t types.Type, node int32) ([]mir.Operand, bool) {
	T := &l.info.Types
	n := l.tree.Node(node)
	values := []mir.Operand{}
	if n.Flag&syntax.FlagVariadic != 0 {
		values = append(values, l.fix(l.value(l.tree.ListAt(n.B, 1), types.Invalid), n.Span))
		return values, true
	}
	elem := T.Elem(T.Underlying(t))
	for i := 1; i < l.tree.ListLen(n.B); i++ {
		values = append(values, l.fix(l.value(l.tree.ListAt(n.B, i), elem), n.Span))
	}
	return values, false
}

// appendApply adds lowered values to the slice in the place p.
func (l *lowerer) appendApply(p mir.Place, t types.Type, values []mir.Operand, spread bool, span source.Span) {
	if spread {
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvAppend, Dest: p, A: mir.Copy(p, t), B: values[0], Span: span})
		return
	}
	if len(values) > 0 {
		l.appendValues(p, t, values, span)
	}
}

// appendValues adds values to the end of the slice in the place p.
func (l *lowerer) appendValues(p mir.Place, t types.Type, values []mir.Operand, span source.Span) {
	slice := mir.Copy(p, t)
	old := l.compute(types.Int, mir.Stmt{Rv: mir.RvLen, A: slice}, span)
	l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvGrow, Dest: p, A: slice, B: mir.Int(int64(len(values))), Span: span})
	for i, v := range values {
		at := old
		if i > 0 {
			at = l.compute(types.Int, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpAdd, A: old, B: mir.Int(int64(i))}, span)
		}
		l.use(mir.Index(p, at.Place.Root), v, span)
	}
}
