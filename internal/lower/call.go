package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// pending is one argument of a call on its way to being passed.
//
// A value that the callee gets for itself, a copy or a value that is moved in, is
// computed where it is written. A place that the callee only borrows, lent for reading
// or handed over to be written, is used by the call itself: what it is made of is
// computed where it is written, and its indices are checked last, when every argument
// has been computed, so that no code of the program runs between the check and the
// call.
type pending struct {
	pass  mir.PassKind
	typ   types.Type  // of the parameter
	value mir.Operand // a value that is ready
	late  bool        // a place to check last: path, or the window that cut describes
	write bool        // late, with as: the place is lent to be written
	path  path
	cut   cut
	wide  bool        // late: cut is set, not path
	under types.Type  // late, with as: the name the place or window is shown under, as in `Stack(xs[1:])`
	as    int32       // late: the conversions that show the place as an interface value, or 0
	span  source.Span // late: of the argument
	// among are the values that a call gives to a `...` parameter and that stay where they are. They
	// are shown to the call in an array, and the parameter is a window of that. typ is the type of
	// the parameter then, and late is not set.
	among []pending
}

// passOf returns how a value goes to a parameter or a receiver. A copy type is copied,
// whatever the mode: the copy is a value of its own. A move type is lent unless the
// function asks for more: `inout` to write it, `sink` to keep it.
func (l *lowerer) passOf(obj int32) mir.PassKind {
	o := l.obj(obj)
	switch {
	case o.Mode == types.ModeInout:
		return mir.PassInout
	case l.info.Types.IsCopy(o.Type):
		return mir.PassCopy
	case o.Mode == types.ModeSink:
		return mir.PassMove
	}
	return mir.PassLend
}

// settle returns an argument as the call passes it, with the indices of a place
// checked. Nothing of the program may run between this and the call.
func (l *lowerer) settle(p pending) mir.Arg {
	if len(p.among) > 0 {
		return mir.Arg{Value: l.besideEachOther(p), Pass: p.pass}
	}
	v := p.value
	if p.pass == mir.PassRef && !p.late {
		if !v.Reads() {
			v = mir.Copy(l.hold(v, p.span), v.Type) // lent where it is, so it is somewhere
		}
	}
	if p.late {
		if p.wide {
			v = l.slice(p.cut)
			if p.as != 0 {
				if p.under != types.Invalid {
					v.Type = p.under
				}
				v.Span = p.span
				v = l.shownAs(v, p.as, p.write, p.span)
			}
		} else {
			place, t := l.commit(p.path)
			v = mir.Copy(place, p.typ)
			v.Span = p.span
			if p.as != 0 {
				at := mir.Copy(place, t)
				if p.under != types.Invalid {
					at.Type = p.under
				}
				at.Span = p.span
				v = l.shownAs(at, p.as, p.write, p.span)
			}
		}
	}
	v.Type = p.typ
	if p.pass == mir.PassRef {
		l.lentUntil(v.Place)
	}
	if p.pass == mir.PassMove {
		v = l.give(v)
	}
	return mir.Arg{Value: v, Pass: p.pass}
}

// besideEachOther returns the parameter that a call is given for values that are lent to it
// together: see inFrame.
func (l *lowerer) besideEachOther(p pending) mir.Operand {
	held := []mir.Operand{}
	for _, one := range p.among {
		held = append(held, l.settle(one).Value)
	}
	return l.inFrame(held, p.typ, true, p.span)
}

// inFrame returns what a `...` parameter of the slice type t is given for values: a window of an
// array in the frame. The array has the bits of each of them and owns none where they are lent, and
// takes them over where they are not.
func (l *lowerer) inFrame(values []mir.Operand, t types.Type, lent bool, span source.Span) mir.Operand {
	T := &l.info.Types
	array := T.Array(T.Elem(T.Underlying(t)), int64(len(values)))
	local := l.temp(array, span)
	if lent {
		l.f.Locals[local].Dependent, l.f.Locals[local].Pinned = true, true
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: mir.LocalPlace(local), Args: values, Span: span})
	} else {
		l.use(mir.LocalPlace(local), mir.Zero(array), span)
		for i, v := range values {
			l.fill(mir.IndexConst(mir.LocalPlace(local), int64(i)), v, span)
		}
	}
	window := l.compute(t, mir.Stmt{Rv: mir.RvWindow, Base: mir.LocalPlace(local), A: mir.Int(0), B: mir.Int(int64(len(values)))}, span)
	l.f.Locals[window.Place.Root].Dependent = true
	return window
}

// call lowers a call and returns its results: none, one or several.
func (l *lowerer) call(node int32) []mir.Operand {
	node = l.strip(node)
	if values, ok := l.yielded[node]; ok {
		return values
	}
	n := l.tree.Node(node)
	if n.Kind == syntax.NodeOr {
		return l.orExpr(node)
	}
	if n.Kind == syntax.NodePart {
		return []mir.Operand{l.partOf(node)}
	}
	if n.Kind != syntax.NodeCall {
		return []mir.Operand{l.value(node, types.Invalid)}
	}
	if v := l.info.ValueOf[node]; v.Kind != constant.Unknown {
		return []mir.Operand{l.value(node, types.Invalid)}
	}
	target := l.callOf(node)
	switch target.Kind {
	case check.CallConversion:
		return []mir.Operand{l.conversion(node)}
	case check.CallToEnum:
		// The checked conversion: an optional of the enum, tested on the value as it
		// stands.
		x := l.value(l.tree.ListAt(n.B, 0), types.Invalid)
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvMember, A: x}, n.Span)}
	case check.CallBuiltin:
		switch target.Builtin {
		case check.BuiltinReplace, check.BuiltinSwap, check.BuiltinDelete:
			if held, holding := l.reserveChanged(node); holding {
				out := l.builtin(node, target.Builtin)
				l.stand(mir.LocalPlace(held), l.f.Locals[held].Type, false, n.Span)
				return out
			}
		}
		return l.builtin(node, target.Builtin)
	case check.CallInterface:
		return l.callInterface(node)
	case check.CallValue:
		return l.callValue(node)
	case check.CallPointer:
		return l.callPointer(node)
	case check.CallFunc, check.CallMethod:
	default:
		broken("a call the checker did not resolve")
	}
	span := n.Span
	callee := l.info.Funcs[target.Func]
	list := []pending{}
	held, holding := int32(0), false
	if target.Kind == check.CallMethod {
		// The receiver: the value the method was selected on, or the embedded field
		// that has the method.
		selector := l.strip(n.A)
		sel := l.selection(l.info.Sel[selector])
		receiver := l.selected(l.tree.Node(selector).A, sel)
		if len(sel.Path) > 0 {
			// In a function with type parameters the receiver may be a shared value, which one
			// of them stands for, and the field one of what it leads to.
			receiver.steps = append(receiver.steps, step{deref: true})
		}
		for _, field := range sel.Path {
			receiver.steps = append(receiver.steps, step{field: int(field)})
		}
		// The method of an embedded pointer is called on what the pointer owns.
		receiver.steps = append(receiver.steps, step{deref: true})
		recv := pending{pass: l.passTo(callee, callee.Recv), typ: l.obj(callee.Recv).Type, span: l.span(l.tree.Node(selector).A)}
		if looks(recv.pass) || recv.pass == mir.PassInout {
			// The method works on the place itself. It is checked after the arguments
			// are computed: computing them may have changed what its indices are
			// compared with.
			recv.late, recv.path = true, receiver
			if l.rest(n.B) {
				// A slice receiver declared `inout` without `var` is lent a window, as such
				// a parameter is. What a type parameter stands for is lent as the constraint
				// lists the method.
				window := recv.pass == mir.PassInout && l.info.Types.Under(recv.typ) == types.KindSlice && !l.obj(callee.Recv).Whole && !l.throughParam(node)
				held, holding = l.heldReceiver(recv, window)
				if !holding {
					if held, holding = l.reserveLed(recv, n.B, -1); holding {
						l.f.Locals[held].Receiver = true
					}
				}
			}
		} else {
			p, _ := l.commit(receiver)
			recv.value = mir.Copy(p, recv.typ)
			recv.value.Span = recv.span
			if l.rest(n.B) {
				recv.value = l.fixFor(node, recv.value, span)
			}
		}
		list = append(list, recv)
	}
	for _, p := range l.arguments(node, callee) {
		list = append(list, p)
	}
	if holding {
		// Every argument is computed: what the receiver lends was held until here.
		l.stand(mir.LocalPlace(held), l.f.Locals[held].Type, false, span)
	}
	list = l.apart(list, false, span)
	return l.yielding(node, callee, list, callee.Method, func(args []mir.Arg, dests []mir.Place) mir.Term {
		return mir.Term{Kind: mir.TermCall, Func: l.funcAt[target.Func], Args: args, Dests: dests, Span: span}
	}, span)
}

// yielding makes a call whose arguments are computed, and returns what it yields: the values,
// the place that it lends, or the carrier of a function value that borrows. first is set where
// the receiver is the first of the arguments, and term makes the call itself.
func (l *lowerer) yielding(node int32, callee check.Func, list []pending, first bool, term func(args []mir.Arg, dests []mir.Place) mir.Term, span source.Span) []mir.Operand {
	// A function with `from`: what its results borrow from.
	sources, carries := []mir.Arg{}, false
	lends := l.info.Lends(callee)
	viewed := l.yieldsView(callee)
	named := l.info.Sources(callee)
	if !viewed && (lends || l.deferring == node) {
		named = []check.Named{}
	}
	for _, src := range named {
		from := l.sourceAt(callee, src.Obj, first)
		if viewed || l.info.Types.HoldsBorrow(l.obj(src.Obj).Type) && !src.Self {
			l.sourced(list, from, span)
			continue
		}
		if from >= 0 && from < len(list) && list[from].pass == mir.PassMove {
			// An adapter takes the function value over: the result borrows from what
			// that borrowed from.
			if c, ok := l.carriedBy(list[from].value); ok {
				sources, carries = append(sources, c.sources...), true
			} else if v := list[from].value; v.Reads() && !v.Place.Global && len(v.Place.Proj) == 0 && l.f.Locals[v.Place.Root].Carried {
				carries = true
			}
		}
	}
	args, after := []mir.Arg{}, []lentPart{}
	for _, p := range list {
		args = append(args, l.settle(p))
	}
	// A function value of a type that promises to change nothing only reads what it borrows, also
	// where the call was lent that to be written: once the call has come back, the place is lent
	// for reading, and the caller may go on reading it.
	reads := l.deferring != node && l.yieldsReader(callee)
	for _, src := range named {
		from := l.sourceAt(callee, src.Obj, first)
		if viewed || from < 0 || from >= len(args) {
			continue
		}
		behind := l.info.Types.HoldsBorrow(l.obj(src.Obj).Type) && !src.Self
		if len(src.Path) > 0 && args[from].Value.Kind == mir.OperandCopy {
			// A constructor that names a field: that alone stays lent.
			where := args[from].Value.Span
			if where.End <= where.Start {
				where = span
			}
			part := l.partLent(&args[from], src.Path, where)
			if part.write {
				part.write = !reads || !foundAgain(part.place)
				after = append(after, part)
			} else {
				sources = append(sources, l.partHeld(part))
			}
			carries = true
			continue
		}
		if behind && args[from].Value.Reads() {
			// The argument is a view, and the result borrows what the view does.
			at := args[from].Value
			where := at.Span
			if where.End <= where.Start {
				where = span
			}
			sources, carries = append(sources, l.behind(at.Place, at.Type, where)), true
		} else if args[from].Value.Kind == mir.OperandCopy && (looks(args[from].Pass) || args[from].Pass == mir.PassInout) {
			// A constructor: the argument stays lent for as long as the result is used.
			// A temporary stands for it, for the call and for the carrier of the result.
			at := args[from].Value
			if at.Span.End <= at.Span.Start && !at.Place.Global {
				at.Span = l.f.Locals[at.Place.Root].Span // a window that the argument makes
			}
			write := args[from].Pass == mir.PassInout
			stood := mir.Copy(mir.LocalPlace(l.standFor(at.Place, at.Type, write, write, at.Span)), at.Type)
			stood.Span = at.Span
			args[from].Value = stood
			if write && reads && foundAgain(at.Place) {
				after, carries = append(after, lentPart{place: at.Place, typ: at.Type, written: true, span: at.Span}), true
				continue
			}
			source := mir.Arg{Value: stood, Pass: mir.PassRef}
			if write {
				source.Pass = mir.PassInout
			}
			sources, carries = append(sources, source), true
		}
	}
	dests, results := l.yields(callee, span)
	holds := l.deferring != node
	l.made(term(args, dests), node)
	if lends && holds && len(callee.Results) > 1 {
		if callee.Fails {
			return results // the form around the call takes them out
		}
		for i := range results {
			if l.info.LendsAt(callee, i) {
				results[i] = l.lentResult(l.info.Several[node]+int32(i), callee, dests[i].Root, span)
			}
		}
		return results
	}
	if lends && holds {
		return []mir.Operand{l.lentResult(node, callee, dests[0].Root, span)}
	}
	if holds {
		for _, part := range after {
			sources = append(sources, l.partHeld(part))
		}
	}
	if carries && len(results) == 1 {
		return []mir.Operand{l.carry(results[0].Place.Root, sources, span)}
	}
	return results
}

// yieldsReader reports whether a function returns one function value whose type promises that a
// call of it changes nothing it captured.
func (l *lowerer) yieldsReader(callee check.Func) bool {
	T := &l.info.Types
	results := l.resultsOf(callee)
	return len(results) == 1 && T.Under(results[0]) == types.KindFunc && !T.IsMutating(results[0])
}

// foundAgain reports whether a place that a call was lent can be lent again when the call has come
// back: a variable or a part of one. An element that is reached through an index would have to be
// looked for again, with a check of the index, since a call may change the length of a slice.
func foundAgain(p mir.Place) bool {
	for _, step := range p.Proj {
		if step.Kind == mir.ProjIndex {
			return false
		}
	}
	return !p.Global
}

// A lentPart is a field of an argument that the clause of the callee names, for a function
// value that borrows from there. written is set where the call is lent it for writing, and write
// where the function value is lent it so.
type lentPart struct {
	place   mir.Place
	typ     types.Type
	write   bool
	written bool
	span    source.Span
}

// partLent returns the part of an argument that a path of fields leads to. The call is lent
// the whole argument, which would be in the way of a borrow for writing that is held already:
// that is made right after the call. An argument that is reached through an index is not looked
// for again there: a temporary stands for it from before the call.
func (l *lowerer) partLent(arg *mir.Arg, path []int32, span source.Span) lentPart {
	part := lentPart{typ: arg.Value.Type, write: arg.Pass == mir.PassInout, written: arg.Pass == mir.PassInout, span: span}
	indexed := false
	for _, step := range arg.Value.Place.Proj {
		indexed = indexed || step.Kind == mir.ProjIndex
	}
	if part.write && indexed {
		at := l.stand(arg.Value.Place, arg.Value.Type, true, span)
		arg.Value.Place = mir.LocalPlace(at)
	}
	part.place = arg.Value.Place
	for _, field := range path {
		part.place = mir.Field(part.place, int(field))
		part.typ = l.info.Types.Field(part.typ, int(field)).Type
	}
	return part
}

// partHeld makes the temporary that stands for such a part, as the carrier of the function
// value holds it.
func (l *lowerer) partHeld(part lentPart) mir.Arg {
	source := mir.Arg{Value: mir.Copy(mir.LocalPlace(l.standFor(part.place, part.typ, part.write, part.written, part.span)), part.typ), Pass: mir.PassRef}
	source.Value.Span = part.span
	if part.write {
		source.Pass = mir.PassInout
	}
	return source
}

// sourced gives the argument that a view borrows from a place of its own, where it is a value
// that no place holds, as `none` is: the statement after the call says what is borrowed.
func (l *lowerer) sourced(list []pending, at int, span source.Span) {
	if at >= 0 && at < len(list) && !list[at].late && !list[at].value.Reads() {
		list[at].value = mir.Copy(l.hold(list[at].value, span), list[at].value.Type)
	}
}

// sourceAt returns the place among the arguments of a call of what the result borrows from:
// the receiver, which is the first of them where first is set, or a parameter.
func (l *lowerer) sourceAt(callee check.Func, src int32, first bool) int {
	lead := 0
	if first {
		lead = 1
	}
	for i, obj := range callee.Params {
		if obj == src {
			return i + lead
		}
	}
	return lead - 1
}

// arguments lowers the arguments of a call of a function or a method: one for each
// parameter, of the type of the parameter, passed the way the parameter is declared.
func (l *lowerer) arguments(node int32, callee check.Func) []pending {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	target := l.callOf(node)
	params := len(callee.Params)
	variadic := T.Variadic(callee.Sig)
	spread := n.Flag&syntax.FlagVariadic != 0
	// The parameters that get one argument each. The values past them become one
	// slice, unless the call spreads a slice of its own with `...`.
	fixed := params
	if variadic && !spread {
		fixed = params - 1
	}
	out := []pending{}
	// The values past the fixed parameters: what each holds, or where it stays.
	extra, among := []mir.Operand{}, []pending{}
	elem := types.Invalid
	if variadic && !spread {
		elem = T.Elem(T.Underlying(l.obj(callee.Params[fixed]).Type))
	}
	lends := target.Values == check.ValuesLent && !T.IsCopy(elem)
	// A copy that is counted, as a string is, is held beside the array, which is lent it as well: what
	// goes through the counts later can then lend the original in place of the copy. A copy of a view is
	// a view of its own wherever it stands.
	counted := target.Values == check.ValuesLent && T.IsCopy(elem) && T.NeedsDrop(elem) && !T.HoldsBorrow(elem) && l.deferring != node
	aside := func(v mir.Operand) pending {
		return pending{pass: mir.PassLend, typ: elem, late: true, path: path{root: l.view(v, span), typ: elem, steps: []step{}}, span: span}
	}
	reserved := []int32{}
	if target.Spread {
		from := l.tree.ListAt(n.B, 0)
		for i, v := range l.call(from) {
			t, pass := elem, mir.PassLend
			if i < fixed {
				t, pass = l.obj(callee.Params[i]).Type, l.passTo(callee, callee.Params[i])
			}
			if first := l.info.PartConv(from, i); pass == mir.PassLend && (lends || i < fixed) && l.onlyShown(first) {
				// The result is held until the call returns, and the interface value has its address.
				p := pending{pass: pass, typ: t, late: true, path: path{root: l.lentUntil(l.view(v, span)), typ: v.Type, steps: []step{}}, as: first, span: span}
				if i < fixed {
					out = append(out, p)
				} else {
					among = append(among, p)
				}
				continue
			}
			v = l.part(from, i, v)
			if i < fixed {
				out = append(out, pending{pass: pass, typ: t, value: v, span: span})
				continue
			}
			if lends || counted {
				among = append(among, aside(v))
				continue
			}
			extra = append(extra, v)
		}
	} else {
		for i := 0; i < l.tree.ListLen(n.B); i++ {
			if i >= fixed && !lends {
				if v := l.argument(n.B, i, elem); counted {
					among = append(among, aside(v))
				} else {
					extra = append(extra, v)
				}
				continue
			}
			obj := callee.Params[min(i, fixed)]
			t, pass := elem, mir.PassLend
			if i < fixed {
				t, pass = l.obj(obj).Type, l.passTo(callee, obj)
			}
			if looks(pass) || pass == mir.PassInout {
				p := l.lent(l.tree.ListAt(n.B, i), pass, t)
				if i < fixed && l.info.Within[l.tree.ListAt(n.B, i)] {
					// The function may call what the optional holds, unless it only
					// reads the parameter. Of the values of a `...` parameter it
					// calls none that changes what it captured.
					p.write = T.HoldsMutating(p.under) && !l.obj(obj).NoCall
				}
				if T.IsOnce(t) && !l.obj(obj).NoCall {
					p = l.lentOnce(l.tree.ListAt(n.B, i), p, l.deferring == node)
				}
				if l.after(n.B, i) {
					// A slice parameter declared `inout` without `var` is lent a
					// window, also where the argument is written `&st`.
					// One that the constraint of a type parameter lists as the
					// caller's variable is lent the variable, whatever the method
					// of the type argument takes: see listedWhole.
					window := pass == mir.PassInout && T.Under(t) == types.KindSlice && !l.obj(obj).Whole && !l.listedWhole(node, i)
					if local, ok := l.reserve(p, window); ok {
						reserved = append(reserved, local)
					} else if local, ok := l.reserveLed(p, n.B, i); ok {
						reserved = append(reserved, local)
					}
				}
				if i >= fixed {
					among = append(among, p)
				} else {
					out = append(out, p)
				}
				continue
			}
			v := mir.Operand{}
			l.neverComesBack(l.tree.ListAt(n.B, i), l.waysToArgument(callee, n.A, i))
			if node := l.tree.ListAt(n.B, i); l.info.Opened[node] {
				place, at := l.commit(l.base(node)) // as for `*x`
				if v = mir.Copy(place, at); l.after(n.B, i) {
					v = l.fix(v, l.span(node))
				}
			} else {
				v = l.argument(n.B, i, t)
			}
			out = append(out, pending{pass: pass, typ: t, value: v})
		}
	}
	// Every argument is computed: what the earlier ones lend was held until here.
	for _, local := range reserved {
		l.stand(mir.LocalPlace(local), l.f.Locals[local].Type, false, span)
	}
	if count := len(extra) + len(among); count > 0 && target.Values != check.ValuesKept && l.deferring == node {
		// A deferred call is given the values one by one, and puts them together when it runs.
		l.together = gathered{count: count, typ: l.obj(callee.Params[fixed]).Type, lent: len(among) > 0}
		for _, v := range extra {
			pass := mir.PassMove
			if T.IsCopy(elem) {
				pass = mir.PassCopy
			}
			out = append(out, pending{pass: pass, typ: elem, value: v, span: span})
		}
		for _, p := range among {
			out = append(out, p)
		}
	} else if variadic && !spread {
		// The slice is made for the call, and holds the values: one of a move type
		// leaves the place it is read from, unless it is only lent. Where the call only reads
		// them, they stand in the frame, and nothing is allocated.
		obj := callee.Params[fixed]
		st := l.obj(obj).Type
		packed := mir.Zero(st)
		switch {
		case len(among) > 0:
		case len(extra) > 0 && target.Values != check.ValuesKept:
			packed = l.inFrame(extra, st, false, span)
		case len(extra) > 0:
			size := mir.Int(int64(len(extra)))
			packed = l.compute(st, mir.Stmt{Rv: mir.RvMakeSlice, A: size, B: size}, span)
			for i, v := range extra {
				l.fill(mir.IndexConst(packed.Place, int64(i)), v, span)
			}
		}
		out = append(out, pending{pass: l.passTo(callee, obj), typ: st, value: packed, span: span, among: among})
	}
	return l.apart(out, false, span)
}

// apart reads the arguments that are copied before the call takes over the ones that
// are moved. `eat(d, d.n)` gives `d` away and passes what `d.n` held, as
// `eat(d, len(d.xs))` does: the arguments are computed in the order they are written,
// and the call takes them when all are known. moved says that the call takes something over
// already: what the function literal gives away that it is a call of.
func (l *lowerer) apart(list []pending, moved bool, span source.Span) []pending {
	for _, p := range list {
		moved = moved || p.pass == mir.PassMove
	}
	if !moved {
		return list
	}
	out := []pending{}
	for _, p := range list {
		if p.pass == mir.PassCopy && !p.late && p.value.Reads() && !l.isTemp(p.value) {
			p.value = l.fix(p.value, span)
		}
		out = append(out, p)
	}
	return out
}

// lent lowers an argument that the callee borrows: `x` for a parameter that reads a
// value of a move type, `&x` for an `inout` parameter. What the place is made of is
// computed here. An argument that is no place (the result of a call, a literal, a
// value that is wrapped on its way) is held by a temporary, which is lent instead.
func (l *lowerer) lent(node int32, pass mir.PassKind, want types.Type) pending {
	p := pending{pass: pass, typ: want, late: true, span: l.span(node)}
	if pass == mir.PassRef {
		pass = mir.PassLend // read where it is as well, and passed by its address
	}
	if l.info.Opened[node] {
		p.path = l.base(node) // what a shared value leads to, as for `*x`
		return p
	}
	if l.info.Within[node] {
		// The call sees it inside an optional, which borrows it.
		p.as, p.under = l.info.Conv[node], l.typeOf(node)
		if window, cuts := l.windowUnder(node); cuts {
			p.wide, p.cut = true, l.cut(window, false)
		} else if l.placeUnder(node) || l.partUnder(node) {
			p.path = l.pathFor(node, false)
		} else {
			o := l.unlent(l.plain(node, types.Invalid), l.span(node))
			p.path = path{root: l.view(o, l.span(node)), typ: o.Type, steps: []step{}}
		}
		return p
	}
	for {
		if pass == mir.PassLend && l.widerOnly(node) && (l.placeUnder(node) || l.partUnder(node)) {
			// A function in a place, seen under a type that asks its callers for more:
			// it is lent where it is, as it would be under its own type. So is a place
			// seen through conversions between names for one type on the way, as in
			// `take((func() int)(p))`, and a part of what the expression made, as in
			// `take(mk().f)`.
			break
		}
		if l.info.Conv[node] != 0 || l.info.ValueOf[node].Kind != constant.Unknown {
			if pass == mir.PassLend && l.staysPut(node) {
				// The place is lent as an interface value: nothing leaves it.
				p.path, p.as = l.pathFor(node, false), l.info.Conv[node]
				return p
			}
			if inner, ok := l.borrowOf(node); ok && pass == mir.PassInout && l.asInterfaces(node) && (l.isPlace(inner) || l.staysUnder(inner)) {
				// The place is lent to be written, as an interface value that holds
				// its address: the callee changes it through the methods of the
				// interface. So is a part that stays in what the expression made.
				p.path, p.as, p.write = l.pathFor(inner, true), l.info.Conv[node], true
				return p
			}
			if inner, ok := l.borrowOf(node); ok && pass == mir.PassInout && l.tree.Node(inner).Kind == syntax.NodeSlice && l.asInterfaces(node) {
				// A window is lent to be written, as an interface value: it is cut
				// when the call is made, and the interface value holds the address of
				// what it was cut into, which owns nothing.
				p.wide, p.cut, p.as, p.write = true, l.cut(inner, true), l.info.Conv[node], true
				return p
			}
			if pass == mir.PassLend && l.tree.Node(l.strip(node)).Kind == syntax.NodeSlice && l.asInterfaces(node) {
				// A window is lent to be read, as an interface value: it is cut when
				// the call is made, and the interface value holds the address of what
				// it was cut into, which owns nothing.
				p.wide, p.cut, p.as = true, l.cut(l.strip(node), false), l.info.Conv[node]
				return p
			}
			if inner, ok := l.borrowOf(node); ok && pass == mir.PassInout && l.asInterfaces(node) {
				// The same under `&`, as in `set(&Stack(xs[0:2]), 9)`: the place or
				// the window is lent to be written where it is.
				if place, to, named := l.renamed(inner); named {
					switch {
					case l.tree.Node(place).Kind == syntax.NodeSlice && !l.shortens(place):
						p.wide, p.cut, p.as, p.write, p.under = true, l.cut(place, true), l.info.Conv[node], true, to
						return p
					case l.isPlace(place):
						p.path, p.as, p.write, p.under = l.pathFor(place, true), l.info.Conv[node], true, to
						return p
					}
				}
			}
			if inner, to, ok := l.renamed(node); ok && pass == mir.PassLend && l.asInterfaces(node) {
				// A place or a window under another name for its type, as in
				// `top(Stack(xs[1:]))`: it is lent as what it is, and the interface
				// value says the name.
				switch {
				case l.tree.Node(inner).Kind == syntax.NodeSlice && !l.shortens(inner):
					p.wide, p.cut, p.as, p.under = true, l.cut(inner, false), l.info.Conv[node], to
					return p
				case l.isPlace(inner):
					p.path, p.as, p.under = l.pathFor(inner, false), l.info.Conv[node], to
					return p
				}
			}
			if inner, ok := l.borrowOf(node); ok && pass == mir.PassInout && l.asInterfaces(node) && l.tree.Node(inner).Kind == syntax.NodeOr {
				// What an `or` under the `&` finds in a place, as in
				// `look(&a.(Named) or { return })` for a parameter of another interface
				// type: it is lent to be written where it is, as a variable that holds
				// the borrow would be. It is not stored in a value of the interface
				// type, which would own what it holds.
				p.path, p.as, p.write = l.pathFor(node, true), l.info.Conv[node], true
				return p
			}
			if pass == mir.PassLend && l.onlyShown(l.info.Conv[node]) {
				// What is made for the call, a copy too, stands in the frame, and the interface
				// value has its address: a box is for a value that is kept.
				o := l.unlent(l.plain(node, types.Invalid), l.span(node))
				p.path, p.as = path{root: l.lentUntil(l.view(o, l.span(node))), typ: o.Type, steps: []step{}}, l.info.Conv[node]
				return p
			}
			o := l.value(node, want)
			p.path = path{root: l.view(o, l.span(node)), typ: o.Type, steps: []step{}}
			return p
		}
		n := l.tree.Node(node)
		if n.Kind != syntax.NodeParen {
			break
		}
		node = n.A
	}
	write := pass == mir.PassInout
	window, cuts := l.cutUnder(node)
	if !cuts {
		window, cuts = l.windowUnder(node)
	}
	if cuts {
		// A window is cut when the call is made, like the place it is cut from.
		p.wide, p.cut = true, l.cut(window, write)
		return p
	}
	p.path = l.pathFor(node, write)
	return p
}

// reserve holds the place that an argument lends while the arguments after it are
// computed (ruling of 2026-12-12): the call is to see the value as it is where the
// argument is written, so a later argument may read it and may not change or move it,
// as in `two(st[1:], push(&st))`. The place is taken when the call is made, after every
// argument, so without this the call would see the slice as `push` left it, in
// silence. What is held is the variable and the fields that lead to the part, borrowed
// for reading by a temporary that is used once more when every argument is known; the
// ownership checker does the rest, and no index is checked here. It applies to what is
// lent for reading, and to a window, whose ends are fixed where it is written: window
// is set for an argument that a slice parameter declared `inout` without `var` takes,
// which is a window however it is written. A window that is lent for writing holds its slice
// as a loop holds what it walks (ruling of 2026-12-30): a later argument may change the
// elements, which the call sees as in Go, and may not give the slice another value or another
// length, as in `set(&xs, 0, grow(&xs))`. Nothing uses the window before the call is made, and it is
// cut then. Where an index leads to the slice, everything that could be named until there is held,
// with its elements. Of a slice or an array that is lent in part, or that an index leads into, only
// that part is held: `sum(xs[:2], bump(&xs[2:]))` lends two that share nothing. A variable that is lent whole for writing
// needs none: the call is lent the variable itself, and sees what a later argument did
// to it in Go too. The same holds for a function value, which is lent to be called and
// to nothing else. A part that is lent whole for writing is found through a slice or a
// pointer, and that one is held: see reservePart. ok is false when nothing is held.
func (l *lowerer) reserve(p pending, window bool) (int32, bool) {
	T := &l.info.Types
	if !p.late {
		return 0, false
	}
	if !looks(p.pass) && !p.wide && !window {
		return l.reservePart(p)
	}
	if T.Under(p.typ) == types.KindFunc || p.late && p.as != 0 && T.Under(p.under) == types.KindFunc {
		return 0, false // lent as it is, or inside an optional
	}
	from := p.path
	if p.wide {
		from = p.cut.from
	}
	if from.cap != 0 {
		from = l.resolve(from)
	}
	place, t := from.root, from.typ
	if !place.Global && len(place.Proj) == 0 && l.f.Locals[place.Root].Kind == mir.LocalTemp && !l.f.Locals[place.Root].Ref {
		// A value that was made for the call: nothing else reaches it.
		return 0, false
	}
	named := true // the part itself, and not only what leads to it
	index := mir.Operand{}
	for _, s := range from.steps {
		if s.as != types.Invalid {
			if T.Underlying(s.as) == T.Underlying(t) {
				// The same place under another name for its type. An optional of a
				// function seen as an optional of a function that asks more is held
				// as what it is.
				t = s.as
			}
			continue
		}
		if s.deref || (s.field >= 0 && T.Points(t)) {
			// What a pointer owns is a part like a field: `p.a` and `p.b` are two
			// parts of it. A selector writes this step for every type, and it says
			// something only for a pointer and for a shared value.
			if T.Points(t) {
				place, t = mir.Through(*T, place, t)
			}
			if s.deref {
				continue
			}
		}
		if s.field < 0 || T.Under(t) != types.KindStruct {
			named, index = false, s.index
			break
		}
		place = mir.Field(place, s.field)
		t = T.Field(T.Underlying(t), s.field).Type
	}
	local := l.stand(place, t, false, p.span)
	kind := T.Under(t)
	switch held := &l.f.Blocks[l.cur].Stmts[len(l.f.Blocks[l.cur].Stmts)-1]; {
	case named && !looks(p.pass):
		held.Flag = true
	case kind != types.KindSlice && kind != types.KindArray:
		// All that could be named is held.
	case named && p.wide:
		held.A, held.B = p.cut.low, p.cut.high
	case !named && index.Kind != mir.OperandNone:
		held.Args = []mir.Operand{index}
	}
	l.f.Locals[local].Lent = true
	return local, true
}

// heldReceiver holds what the receiver of a method call lends while the arguments of
// the call are computed (rulings of 2026-12-13 and 2026-12-29), as reserve does for an
// argument: in `st.Show(push(&st))` the method is to see `st` as it is where the call
// is written, and in `rows[0].Push(grow(&rows))` it is to change the element that the
// call names there. A variable that is lent whole for writing is not held, as among the
// arguments: `st.Push(push(&st))` pushes onto what `push` left. window is set for a
// slice receiver declared `inout` without `var`, which is lent a window.
func (l *lowerer) heldReceiver(recv pending, window bool) (int32, bool) {
	local, ok := l.reserve(recv, window)
	if ok {
		l.f.Locals[local].Receiver = true
	}
	return local, ok
}

// reservePart holds what a part that is lent whole for writing is reached through,
// while the arguments after it are computed (ruling of 2026-12-12): in
// `whole(&grid[0], pushRow(&grid))` the call is to write the element that the argument
// names where it is written. The part is found when the call is made, so without this
// the function would write the element of the slice as `pushRow` left it, and in
// `whole(&p.a, replace(&p))` the field of the new value the pointer owns, in silence.
//
// What is held is the slice that is indexed, or the innermost pointer the part is
// reached through: as a loop holds what it walks, so a later argument may change other
// parts, and may not replace, grow or move what the part lives in. Where the way to
// the part goes on through another slice or pointer after an index, what could be
// named until there is borrowed for reading instead, and nothing in it changes: no
// index is checked here, so the place of the element cannot be named. A variable, a
// field of one through structs and an element of an array move with nothing a later
// argument does, and need none. ok is false when nothing is held.
func (l *lowerer) reservePart(p pending) (int32, bool) {
	T := &l.info.Types
	if p.pass != mir.PassInout || p.wide {
		return 0, false
	}
	from := p.path
	if from.cap != 0 {
		from = l.resolve(from)
	}
	place, t := from.root, from.typ
	if !place.Global && len(place.Proj) == 0 && l.f.Locals[place.Root].Kind == mir.LocalTemp && !l.f.Locals[place.Root].Ref {
		// A value that was made for the call: nothing else reaches it.
		return 0, false
	}
	// place is the part as far as it can be named without checking an index, and at
	// its type; blind is set once it can be named no further.
	at := t
	held, heldType := mir.Place{}, types.Invalid
	found, blind, deep := false, false, false
	for _, s := range from.steps {
		if s.as != types.Invalid {
			t = s.as // the same place under another name for its type
			if !blind {
				at = t
			}
			continue
		}
		if s.deref || (s.field >= 0 && T.Points(t)) {
			if T.Points(t) {
				// What a pointer leads to is another place when the pointer is given
				// another value, and what is shared may have had no other owner.
				if blind {
					held, heldType, found, deep = place, at, true, true
				} else {
					held, heldType, found = place, t, true
					place, _ = mir.Through(*T, place, t)
				}
				t = T.Elem(T.Underlying(t))
				if !blind {
					at = t
				}
			}
			if s.deref {
				continue
			}
		}
		u := T.Underlying(t)
		if s.field >= 0 {
			t = T.Field(u, s.field).Type
			if !blind {
				place, at = mir.Field(place, s.field), t
			}
			continue
		}
		switch {
		case T.Kind(u) == types.KindString:
			return 0, false // no part of a string is lent for writing
		case T.Kind(u) == types.KindArray && s.index.Kind == mir.OperandConst && !blind:
			// An element of an array at a constant index is a part like a field.
			i, _ := constant.ToInt(s.index.Value)
			t = T.Elem(u)
			place, at = mir.IndexConst(place, int64(i.Uint64())), t
			continue
		case T.Kind(u) == types.KindArray:
			// An element of an array stays where it is, and its place cannot be
			// named without checking the index.
			blind = true
		case blind:
			held, heldType, found, deep = place, at, true, true
		default:
			// An element of a slice moves when the slice grows or is replaced.
			held, heldType, found, blind = place, t, true, true
		}
		t = T.Elem(u)
	}
	if !found {
		return 0, false
	}
	local := l.stand(held, heldType, false, p.span)
	if !deep {
		// Held as a loop holds what it walks: the parts stay free to change.
		l.f.Blocks[l.cur].Stmts[len(l.f.Blocks[l.cur].Stmts)-1].Flag = true
	}
	l.f.Locals[local].Lent, l.f.Locals[local].Part = true, true
	return local, true
}

// reserveLed holds what an argument or a receiver that is lent whole for writing is reached through, where that is a borrow
// which a later argument of the list gives another place (ruling of 2026-12-30), as in
// `cur.Add(o or { cur = &rows[1]; 6 })`: the call is about the place that the borrow leads to where the argument is
// written. What the place holds may change until the call is made, as reserve says, so the hold asks only that the borrow
// goes on to lead there: it is one for writing (see mir.StmtBorrow). A function value that is lent is held in no other way
// either: see reserve. i is the argument, or -1 for the receiver.
func (l *lowerer) reserveLed(p pending, list int32, i int) (int32, bool) {
	T := &l.info.Types
	called := T.Under(p.typ) == types.KindFunc || p.as != 0 && T.Under(p.under) == types.KindFunc
	if p.pass != mir.PassInout && !called || !p.late || p.wide {
		return 0, false
	}
	from := p.path
	if from.cap != 0 {
		from = l.resolve(from)
	}
	return l.holdLed(from.root, p.span, list, i)
}

// reserveChanged is reserveLed for the place that a call of a builtin function changes: `append(cur.cells, ...)`.
func (l *lowerer) reserveChanged(call int32) (int32, bool) {
	list := l.tree.Node(call).B
	if l.tree.ListLen(list) < 2 {
		return 0, false
	}
	at := l.tree.ListAt(list, 0)
	node := l.strip(at)
	for {
		n := l.tree.Node(node)
		if n.Kind != syntax.NodeSelector && n.Kind != syntax.NodeIndex && n.Kind != syntax.NodeUnary {
			break
		}
		node = l.strip(n.A)
	}
	obj := l.dependent(node)
	if obj == 0 {
		return 0, false
	}
	root, met := l.known(obj)
	if !met {
		return 0, false // a literal captured what it uses of the variable, which it may give no other place
	}
	return l.holdLed(root, l.span(at), list, 0)
}

// holdLed is what the two have in common. root is where the borrow is.
func (l *lowerer) holdLed(root mir.Place, span source.Span, list int32, i int) (int32, bool) {
	if root.Global || !l.f.Locals[root.Root].Ref {
		return 0, false
	}
	for j := i + 1; j < l.tree.ListLen(list); j++ {
		if l.leadsElsewhere(l.tree.ListAt(list, j), root.Root) {
			local := l.stand(mir.LocalPlace(root.Root), l.f.Locals[root.Root].Type, true, span)
			l.f.Locals[local].Lent = true
			return local, true
		}
	}
	return 0, false
}

// leadsElsewhere reports whether an expression has a statement that assigns to the borrow which a local is: in the block
// of an `or`, as no other statement stands in an expression but those of a function literal, which may not do it.
func (l *lowerer) leadsElsewhere(node int32, local int32) bool {
	n := l.tree.Node(node)
	if n.Kind == syntax.NodeAssign {
		for i := 0; i < l.tree.ListLen(n.A); i++ {
			if obj := l.dependent(l.tree.ListAt(n.A, i)); obj != 0 {
				if at, met := l.known(obj); met && !at.Global && at.Root == local {
					return true
				}
			}
		}
	}
	for _, child := range l.tree.Children(node) {
		if l.leadsElsewhere(child, local) {
			return true
		}
	}
	return false
}

// renamed returns what an argument is under conversions between names for one type of
// a move type, as `Stack(xs[1:])` is `xs[1:]`, and the type the outermost of them gives
// it. ok is false when the argument is no such conversion.
func (l *lowerer) renamed(node int32) (int32, types.Type, bool) {
	T := &l.info.Types
	to := types.Invalid
	for {
		node = l.strip(node)
		n := l.tree.Node(node)
		if n.Kind != syntax.NodeCall || l.info.ValueOf[node].Kind != constant.Unknown || l.callOf(node).Kind != check.CallConversion || l.tree.ListLen(n.B) != 1 {
			break
		}
		arg := l.tree.ListAt(n.B, 0)
		if T.Underlying(l.typeOf(node)) != T.Underlying(l.typeOf(arg)) || T.IsCopy(l.typeOf(arg)) || !l.sameValue(arg) {
			break
		}
		if to == types.Invalid {
			to = l.typeOf(node)
		}
		node = arg
	}
	return node, to, to != types.Invalid
}

// staysPut reports whether an argument is a place of a move type, or a part that stays
// in what the expression made, that the call sees as an interface value and nothing
// more. Such a value is lent where it is: the rule of the checker, which counts no move
// for it.
func (l *lowerer) staysPut(node int32) bool {
	return (l.asInterfaceOnly(node, node) || l.asInterfaces(node) && l.staysUnder(node)) && !l.info.Types.IsCopy(l.typeOf(node))
}

// staysUnder reports whether an expression is a part that cannot be moved out of the
// value it is a part of, also where no variable holds that value: an element of an
// array, as `mk().list[i]`, a field of a value with a cleanup method, what a shared value
// or a raw pointer leads to, and any part of these. Every other field can be moved out of
// what the expression made.
func (l *lowerer) staysUnder(node int32) bool {
	T := &l.info.Types
	for l.partUnder(node) {
		node = l.strip(node)
		switch n := l.tree.Node(node); n.Kind {
		case syntax.NodeIndex:
			return true
		case syntax.NodeCall:
			node = l.tree.ListAt(n.B, 0)
		case syntax.NodeSelector:
			if _, lent := l.borrowing(node); lent || T.IsShared(l.typeOf(n.A)) || T.IsRaw(l.typeOf(n.A)) || l.cleanedWhole(l.typeOf(n.A), l.selection(l.info.Sel[node])) || l.madeWithCleanup(n.A) {
				return true
			}
			node = n.A
		default:
			// `*c` is left: what a shared value leads to has other owners too, and what a raw
			// pointer leads to is owned elsewhere.
			if T.IsShared(l.typeOf(n.A)) || T.IsRaw(l.typeOf(n.A)) {
				return true
			}
			node = n.A
		}
	}
	return false
}

// madeWithCleanup reports whether an expression is a conversion of a value whose own type
// has a cleanup method: the value dies as what it was made, so its fields stay together
// under the other type too.
func (l *lowerer) madeWithCleanup(node int32) bool {
	T := &l.info.Types
	for {
		node = l.strip(node)
		n := l.tree.Node(node)
		if n.Kind != syntax.NodeCall || l.callOf(node).Kind != check.CallConversion || l.tree.ListLen(n.B) != 1 {
			return false
		}
		node = l.tree.ListAt(n.B, 0)
		if T.HasCleanup(l.typeOf(node)) {
			return true
		}
	}
}

// cleanedWhole reports whether a value of type t, or an embedded field on the way from
// it to the field that a selector names, has a cleanup method. A field that is reached
// through a pointer or a shared value is a field of what that leads to.
func (l *lowerer) cleanedWhole(t types.Type, sel types.Selection) bool {
	T := &l.info.Types
	if T.Points(t) {
		t = T.Elem(T.Underlying(t))
	}
	for i, at := range sel.Path {
		if T.HasCleanup(t) {
			return true
		}
		if i+1 == len(sel.Path) || T.Under(t) != types.KindStruct {
			return false
		}
		t = T.Field(t, int(at)).Type
	}
	return false
}

// asInterfaceOnly reports whether an argument is a place that the call sees as an
// interface value and nothing more: place is the argument without its `&`.
func (l *lowerer) asInterfaceOnly(node int32, place int32) bool {
	return l.asInterfaces(node) && l.isPlace(place)
}

// onlyShown reports whether there are conversions from first on, and each is one to an interface type.
func (l *lowerer) onlyShown(first int32) bool {
	for at := first; at != 0; at = l.conv(at).Next {
		if l.conv(at).Kind != check.ConvInterface {
			return false
		}
	}
	return first != 0
}

// asInterfaces reports whether the call sees an argument as an interface value and
// nothing more: every conversion on its way is one to an interface type.
func (l *lowerer) asInterfaces(node int32) bool {
	if l.info.ValueOf[node].Kind != constant.Unknown || l.info.Conv[node] == 0 {
		return false
	}
	for at := l.info.Conv[node]; at != 0; at = l.conv(at).Next {
		if l.conv(at).Kind != check.ConvInterface {
			return false
		}
	}
	return true
}

// widerOnly reports whether the one conversion on the way of an argument is that of a
// function to a type that takes by `inout var` what the function takes by `inout`:
// the value is the same, and nothing is built around it.
func (l *lowerer) widerOnly(node int32) bool {
	if l.info.ValueOf[node].Kind != constant.Unknown || l.info.Conv[node] == 0 {
		return false
	}
	for at := l.info.Conv[node]; at != 0; at = l.conv(at).Next {
		if l.conv(at).Kind != check.ConvFunc {
			return false
		}
	}
	return true
}

// shownAs takes a value that stays where it is through conversions to interface
// types, or into an optional, starting at the step first. What it returns holds the value
// lent, to be written when write is set.
func (l *lowerer) shownAs(o mir.Operand, first int32, write bool, span source.Span) mir.Operand {
	from := o
	for at := first; at != 0; at = l.conv(at).Next {
		if conv := l.conv(at); conv.Kind == check.ConvInterface {
			o = l.lendInterface(o, conv.To, write, span)
		} else {
			o = l.wrapStep(o, conv, true, write, span)
		}
	}
	if o.Kind == mir.OperandCopy && !o.Place.Global && len(o.Place.Proj) == 0 && l.isTemp(o) {
		l.shows[o.Place.Root] = shown{from: from, first: first, write: write}
	}
	return o
}

// yields makes the temporaries the results of a call go to, and returns them as
// places and as the values of the call.
func (l *lowerer) yields(callee check.Func, span source.Span) ([]mir.Place, []mir.Operand) {
	results := []mir.Operand{}
	dests := []mir.Place{}
	for _, t := range l.resultsOf(callee) {
		dest := mir.LocalPlace(l.temp(t, span))
		dests = append(dests, dest)
		results = append(results, mir.Copy(dest, t))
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
	l.says(t)
}

// callInterface lowers the call of a method that an interface asks for. On an
// interface value the call goes through its method table. On a union it goes to the
// method of the member the value holds: a switch on the tag, and a direct call.
//
// The value the method is called on is lent to it, as a receiver in the default mode
// is. A union that is a copy type is copied instead, before the arguments run.
func (l *lowerer) callInterface(node int32) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	callee := l.info.Funcs[l.callOf(node).Func]
	selector := l.strip(n.A)
	sel := l.selection(l.info.Sel[selector])
	from := l.tree.Node(selector).A
	xt := l.typeOf(from)
	receiver := l.base(from)
	if T.Points(xt) || T.Under(xt) == types.KindRaw {
		xt = T.Elem(T.Underlying(xt)) // the interface value that the pointer leads to
	}
	// A method that the interface lists as `inout` changes what the value holds.
	changes := sel.Asked.Mode == types.ModeInout
	if sel.Asked.Mode == types.ModeSink && !T.IsCopy(xt) {
		return l.callConsuming(node, sel, receiver, xt)
	}
	// What the method is called on is held while the arguments are computed.
	lends := pending{pass: mir.PassLend, typ: xt, late: true, path: receiver, span: l.span(from)}
	if changes {
		lends.pass = mir.PassInout
	}
	if !T.IsUnion(xt) {
		kept, keeping := int32(0), false
		if l.rest(n.B) {
			kept, keeping = l.heldReceiver(lends, false)
		}
		rest := l.arguments(node, callee)
		if keeping {
			l.stand(mir.LocalPlace(kept), l.f.Locals[kept].Type, false, span)
		}
		list := []pending{lends}
		list = append(list, rest...)
		return l.yielding(node, callee, list, true, func(args []mir.Arg, dests []mir.Place) mir.Term {
			return mir.Term{Kind: mir.TermCallMethod, Slot: sel.Index, Args: args, Dests: dests, Span: span}
		}, span)
	}
	ut := xt
	if l.info.Types.Borrows(callee.Sig) {
		// The result borrows: a function that the compiler writes makes the switch, with
		// the clause that the union lists, and is called as any function is.
		fn, pass := l.unionMethod(ut, sel.Asked, span)
		list := []pending{{pass: pass, typ: ut, late: true, path: receiver, span: lends.span}}
		kept, keeping := int32(0), false
		if pass == mir.PassCopy {
			place, _ := l.commit(receiver)
			list[0] = pending{pass: pass, typ: ut, value: mir.Copy(l.hold(mir.Copy(place, ut), span), ut)}
		} else if l.rest(n.B) {
			lends.pass = pass
			kept, keeping = l.heldReceiver(lends, false)
		}
		list = append(list, l.arguments(node, callee)...)
		if keeping {
			l.stand(mir.LocalPlace(kept), l.f.Locals[kept].Type, false, span)
		}
		return l.yielding(node, callee, list, true, func(args []mir.Arg, dests []mir.Place) mir.Term {
			return mir.Term{Kind: mir.TermCall, Func: fn, Args: args, Dests: dests, Span: span}
		}, span)
	}
	held := int32(0)
	rest := []pending{}
	first := mir.Arg{}
	if T.IsCopy(ut) && !changes {
		place, _ := l.commit(receiver)
		held = l.hold(mir.Copy(place, ut), span).Root
		rest = l.arguments(node, callee)
		first = mir.Arg{Value: mir.Copy(mir.LocalPlace(held), ut), Pass: mir.PassCopy}
	} else {
		kept, keeping := int32(0), false
		if l.rest(n.B) {
			kept, keeping = l.heldReceiver(lends, false)
		}
		rest = l.arguments(node, callee)
		if keeping {
			l.stand(mir.LocalPlace(kept), l.f.Locals[kept].Type, false, span)
		}
		place, _ := l.commit(receiver)
		first = mir.Arg{Value: mir.Copy(place, ut), Pass: mir.PassLend}
		if changes {
			// The method works on the member where it is.
			first.Pass = mir.PassInout
		}
		if l.deferring != node {
			held = l.stand(place, ut, changes, span)
		}
	}
	dests, results := l.yields(callee, span)
	if l.deferring == node {
		// The call is held back with the value it is made on and its arguments.
		t := mir.Term{Kind: mir.TermCall, Args: []mir.Arg{first}, Dests: dests, Span: span}
		for _, p := range rest {
			t.Args = append(t.Args, l.settle(p))
		}
		l.made(t, node)
		l.deferred.union, l.deferred.name, l.deferred.pkg = ut, sel.Asked.Name, sel.Asked.Pkg
		return results
	}
	l.dispatch(held, ut, sel.Asked.Name, sel.Asked.Pkg, false, func() []mir.Arg {
		args := []mir.Arg{}
		for _, p := range rest {
			args = append(args, l.settle(p))
		}
		return args
	}, dests, span)
	return results
}

// callConsuming lowers the call of a method that an interface lists as `sink`, on a
// value of a move type: the call takes the value over, as a method with a `sink`
// receiver takes over what it is called on. The value leaves its place before the
// arguments run when one of them may run code of the program, so that what they do
// cannot reach it, and nothing holds it when the call is over.
//
// Through the method table of an interface value the entry of the method consumes
// what the value holds, whatever the receiver of the method of the type is, and the
// call frees the box. On a union the value is taken into a temporary, the method of
// the member it holds is called on that, in the way its receiver is declared, and
// what the method did not take over dies with the temporary.
func (l *lowerer) callConsuming(node int32, sel types.Selection, receiver path, xt types.Type) []mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	span := n.Span
	callee := l.info.Funcs[l.callOf(node).Func]
	from := l.tree.Node(l.strip(n.A)).A
	place, _ := l.commit(receiver)
	v := mir.Copy(place, xt)
	v.Span = l.span(from)
	if !T.IsUnion(xt) {
		if l.rest(n.B) || place.Global || len(place.Proj) > 0 {
			// The call frees the box where it finds the value, so the value it is
			// given is a local as a whole: a field, or what a pointer owns, leaves
			// its place first.
			if v = l.fixFor(node, v, span); l.isTemp(v) {
				l.f.Locals[v.Place.Root].Given = sel.Asked.Name
			}
		}
		list := []pending{{pass: mir.PassMove, typ: xt, value: v}}
		for _, p := range l.arguments(node, callee) {
			list = append(list, p)
		}
		list = l.apart(list, false, span)
		args := []mir.Arg{}
		for _, p := range list {
			args = append(args, l.settle(p))
		}
		dests, results := l.yields(callee, span)
		l.made(mir.Term{Kind: mir.TermCallMethod, Slot: sel.Index, Args: args, Dests: dests, Span: span}, node)
		return results
	}
	if l.deferring == node {
		// The call is held back with the value it is made on and its arguments, and
		// the value is consumed when the call runs.
		list := []pending{{pass: mir.PassMove, typ: xt, value: v}}
		for _, p := range l.arguments(node, callee) {
			list = append(list, p)
		}
		list = l.apart(list, false, span)
		dests, results := l.yields(callee, span)
		t := mir.Term{Kind: mir.TermCall, Dests: dests, Span: span}
		for _, p := range list {
			t.Args = append(t.Args, l.settle(p))
		}
		l.made(t, node)
		l.deferred.union, l.deferred.name, l.deferred.pkg = xt, sel.Asked.Name, sel.Asked.Pkg
		return results
	}
	held := l.hold(v, span).Root
	l.f.Locals[held].Given = sel.Asked.Name
	rest := l.apart(l.arguments(node, callee), false, span)
	dests, results := l.yields(callee, span)
	l.dispatch(held, xt, sel.Asked.Name, sel.Asked.Pkg, true, func() []mir.Arg {
		args := []mir.Arg{}
		for _, p := range rest {
			args = append(args, l.settle(p))
		}
		return args
	}, dests, span)
	return results
}

// rest reports whether any argument of a list may run code of the program.
func (l *lowerer) rest(list int32) bool {
	return l.after(list, -1)
}

// after reports whether an argument of a list that comes after argument i may run code
// of the program.
func (l *lowerer) after(list int32, i int) bool {
	for j := i + 1; j < l.tree.ListLen(list); j++ {
		if l.calls(l.tree.ListAt(list, j)) {
			return true
		}
	}
	return false
}

// argument lowers argument i of a list, for a use that stores its value. The value is
// fixed when a later argument could change it.
func (l *lowerer) argument(list int32, i int, want types.Type) mir.Operand {
	node := l.tree.ListAt(list, i)
	if l.deferring != 0 && l.tree.Node(l.deferring).B == list {
		return l.givenLater(node, want, l.after(list, i))
	}
	v := l.value(node, want)
	if l.after(list, i) {
		return l.fix(v, l.span(node))
	}
	return v
}

// shown lowers argument i of a list, for a use that only reads its value.
func (l *lowerer) shown(list int32, i int, want types.Type) mir.Operand {
	node := l.tree.ListAt(list, i)
	v := l.value(node, want)
	if l.after(list, i) {
		return l.read(v, l.span(node))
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
	case check.BuiltinAddr:
		// The place is named and stays as it is: nothing is lent.
		place, _ := l.commit(l.pathFor(arg(0), false))
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvAddr, Base: place}, span)}
	case check.BuiltinCellData:
		// The address of what the cell holds, which is its one field.
		place, _ := l.commit(l.pathFor(arg(0), false))
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvAddr, Base: mir.Field(place, 0)}, span)}
	case check.BuiltinRoom:
		// An empty room is held in a temporary as a cell is, so that a conversion to a type
		// with a cleanup method finds a value to take over: that type has no zero value.
		t := l.typeOf(node)
		result := mir.LocalPlace(l.temp(t, span))
		l.use(result, mir.Zero(t), span)
		return []mir.Operand{mir.Copy(result, t)}
	case check.BuiltinCell:
		// A new cell around the value, which it takes over.
		t := l.typeOf(node)
		v := l.fix(l.value(arg(0), T.CellElem(t)), l.span(arg(0)))
		result := mir.LocalPlace(l.temp(t, span))
		l.use(result, mir.Zero(t), span)
		l.fill(mir.Field(result, 0), v, span)
		return []mir.Operand{mir.Copy(result, t)}
	case check.BuiltinSliceData:
		place, t := l.commit(l.pathFor(arg(0), false))
		held := mir.Copy(place, t)
		held.Span = l.span(arg(0))
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvData, A: held}, span)}
	case check.BuiltinStringData:
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvData, A: l.value(arg(0), types.String)}, span)}
	case check.BuiltinAdd:
		t := l.typeOf(node)
		p := l.fix(l.value(arg(0), t), span)
		by := l.value(arg(1), types.Invalid)
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvOffset, A: p, B: by}, span)}
	case check.BuiltinErrno:
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvErrno}, span)}
	case check.BuiltinRead:
		// The value leaves the storage as it is: the temporary owns it.
		p := l.fix(l.value(arg(0), types.Invalid), span)
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvRead, A: p}, span)}
	case check.BuiltinWrite:
		// The first value of the storage: what was there is no value, and is not freed.
		l.neverComesBack(arg(1), behindPointer(l.waysInC(arg(0))))
		p := l.fix(l.value(arg(0), types.Invalid), span)
		elem := T.Elem(T.Underlying(p.Type))
		v := l.fix(l.value(arg(1), elem), span)
		place, _ := l.commit(l.pointee(p, span))
		l.fill(place, v, span)
		return none
	case check.BuiltinAtomicLoad, check.BuiltinAtomicStore, check.BuiltinAtomicSwap, check.BuiltinAtomicCompareAndSwap,
		check.BuiltinAtomicAdd, check.BuiltinAtomicAnd, check.BuiltinAtomicOr:
		op := mir.AtomicLoad + mir.AtomicOp(b-check.BuiltinAtomicLoad)
		if count > 1 {
			l.neverComesBack(arg(count-1), behindPointer(l.waysInC(arg(0)))) // the value that goes there
		}
		p := l.fix(l.value(arg(0), types.Invalid), span)
		elem := T.Elem(T.Underlying(p.Type))
		values := []mir.Operand{}
		for i := 1; i < count; i++ {
			values = append(values, l.fix(l.value(arg(i), elem), span))
		}
		t := l.typeOf(node)
		if op == mir.AtomicStore {
			t = types.Int // nothing reads it
		}
		out := l.compute(t, mir.Stmt{Rv: mir.RvAtomic, Atomic: op, A: p, Args: values}, span)
		if op == mir.AtomicStore {
			return none
		}
		return []mir.Operand{out}
	case check.BuiltinSlice:
		p := l.fix(l.value(arg(0), types.Invalid), span)
		length := l.index(arg(1))
		t := l.typeOf(node)
		l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: t, Dependent: true, Span: span})
		local := int32(len(l.f.Locals) - 1)
		l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvRawSlice, Dest: mir.LocalPlace(local), A: p, B: length, Mut: true, Span: span})
		return []mir.Operand{mir.Copy(mir.LocalPlace(local), t)}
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
		dst := l.shown(n.B, 0, types.Invalid)
		src := l.value(arg(1), types.Invalid)
		return []mir.Operand{l.compute(types.Int, mir.Stmt{Rv: mir.RvCopy, A: dst, B: src}, span)}
	case check.BuiltinDelete:
		from := l.path(arg(0))
		u := T.Underlying(l.typeOf(arg(0)))
		// The key is only compared with those of the map.
		key := l.compared(arg(1), T.Key(u), span)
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
		if T.Under(t) == types.KindChan {
			room := mir.Int(0)
			if count > 1 {
				room = l.index(arg(1))
				l.check(mir.PanicMakeChan, room, mir.Operand{}, l.span(arg(1)))
			}
			return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvMakeChan, A: room}, span)}
		}
		size := l.index(arg(1))
		l.check(mir.PanicMakeLen, size, mir.Operand{}, l.span(arg(1)))
		room := size
		if count > 2 {
			room = l.index(arg(2))
			l.check(mir.PanicMakeCap, size, room, l.span(arg(2)))
		}
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvMakeSlice, A: size, B: room}, span)}
	case check.BuiltinClose:
		was := l.compute(types.Bool, mir.Stmt{Rv: mir.RvClose, A: l.looked(arg(0), types.Invalid)}, span)
		l.check(mir.PanicClose, was, mir.Operand{}, span)
		return none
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
		value := l.thrown(arg(0))
		if l.f.Blocks[l.cur].Term.Kind != mir.TermNone {
			l.dead()
		}
		l.end(mir.Term{Kind: mir.TermPanic, A: value, Span: span})
		l.dead()
		return none
	case check.BuiltinRecover:
		return []mir.Operand{l.recovered(l.typeOf(node), span)}
	case check.BuiltinNew:
		// The value moves to the heap, and the pointer is its one owner.
		t := l.typeOf(node)
		elem := T.Elem(T.Underlying(t))
		v := mir.Zero(elem)
		if l.info.Aux[node] != check.NewOfType {
			v = l.give(l.value(arg(0), elem))
			v.Type = elem
		}
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvNew, A: v}, span)}
	case check.BuiltinSame:
		// Both are looked at where they are. The first gets one more owner for the time only
		// where the second calls something, which could end it. Two values on the heap never
		// lie at one address, so the addresses say whether there is one or two.
		x := l.looked(arg(0), types.Invalid)
		if l.calls(arg(1)) {
			x = l.read(x, l.span(arg(0)))
		}
		y := l.looked(arg(1), types.Invalid)
		at := func(o mir.Operand, node int32) mir.Operand {
			place, elem := mir.Through(*T, o.Place, o.Type)
			return l.compute(T.Raw(elem), mir.Stmt{Rv: mir.RvAddr, Base: place}, l.span(node))
		}
		first, second := at(x, arg(0)), at(y, arg(1))
		return []mir.Operand{l.compute(types.Bool, mir.Stmt{Rv: mir.RvBinary, Op: mir.OpEq, A: first, B: second}, span)}
	case check.BuiltinShared:
		// The value moves to the heap, and the handle that is made is its first owner.
		t := l.typeOf(node)
		elem := T.Elem(T.Underlying(t))
		v := l.give(l.value(arg(0), elem))
		v.Type = elem
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvShare, A: v}, span)}
	case check.BuiltinSwap:
		// Both places are checked when both are known: no code of the program runs
		// between the checks and the exchange.
		first, second := l.pathFor(arg(0), true), l.pathFor(arg(1), true)
		x, _ := l.commit(first)
		y, _ := l.commit(second)
		l.emit(mir.Stmt{Kind: mir.StmtSwap, Dest: x, Base: y, Span: span})
		return none
	case check.BuiltinReplace:
		// The new value is one of its own before the place is looked at: it is never
		// read from the place it goes to.
		t := l.typeOf(node)
		l.neverComesBack(arg(1), l.waysInC(arg(0)))
		into := l.pathFor(arg(0), true)
		v := l.fix(l.value(arg(1), t), span)
		v.Type = t
		place, _ := l.commit(into)
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvReplace, Base: place, A: l.give(v)}, span)}
	case check.BuiltinTake:
		// `none` takes the place of what the optional held.
		t := l.typeOf(node)
		from := l.pathFor(arg(0), true)
		empty := mir.LocalPlace(l.temp(t, span))
		l.build(empty, mir.AltAbsent, []mir.Operand{}, span)
		place, _ := l.commit(from)
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvReplace, Base: place, A: l.give(mir.Copy(empty, t))}, span)}
	case check.BuiltinPop:
		// The element moves out, and the slice is shorter by one: one step, after which
		// no element of the slice is without a value.
		from := l.pathFor(arg(0), true)
		place, _ := l.commit(from)
		return []mir.Operand{l.compute(l.typeOf(node), mir.Stmt{Rv: mir.RvPop, Base: place}, span)}
	case check.BuiltinClone:
		// The value is read where it is, and the copy owns everything it holds. A copy
		// of a value of a copy type is the value.
		t := l.typeOf(node)
		x := l.value(arg(0), t)
		if T.IsCopy(t) {
			return []mir.Operand{x}
		}
		return []mir.Operand{l.compute(t, mir.Stmt{Rv: mir.RvClone, A: l.read(x, span)}, span)}
	case check.BuiltinTypeName:
		return []mir.Operand{mir.Const(constant.MakeString(T.String(l.typeOf(arg(0)))), types.String)}
	case check.BuiltinLogOffset:
		// The checker makes sure that there is such a field wherever a cursor is made. A
		// function with type parameters may still be asked for with a graph that has none,
		// as one that is handed no cursor: it gets a number that no field lies at.
		offset, ok := l.info.LogOffset(l.typeOf(arg(0)), T.TypeArgs(l.typeOf(arg(1)))[0])
		if !ok {
			offset = 1
		}
		return []mir.Operand{mir.Const(constant.MakeInt(constant.FromInt64(offset)), types.Uintptr)}
	case check.BuiltinFieldOffset:
		in, offset := l.typeOf(n.A), int64(0)
		for _, field := range l.selection(l.info.Sel[node]).Path {
			offset += T.Offset(in, int(field), l.info.Layout)
			in = T.Field(in, int(field)).Type
		}
		return []mir.Operand{mir.Const(constant.MakeInt(constant.FromInt64(offset)), types.Uintptr)}
	case check.BuiltinSizeof, check.BuiltinAlignof:
		// A constant wherever the type is known when the program is checked. In a
		// function with type parameters it is known for each instance, which is here;
		// the operand is not evaluated.
		size := T.Size(l.typeOf(arg(0)), l.info.Layout)
		if b == check.BuiltinAlignof {
			size = T.Align(l.typeOf(arg(0)), l.info.Layout)
		}
		return []mir.Operand{mir.Const(constant.MakeInt(constant.FromInt64(size)), types.Uintptr)}
	case check.BuiltinOffsetof:
		sel := l.strip(arg(0))
		field := l.selection(l.info.Sel[sel])
		offset := T.Offset(l.typeOf(l.tree.Node(sel).A), int(field.Path[0]), l.info.Layout)
		return []mir.Operand{mir.Const(constant.MakeInt(constant.FromInt64(offset)), types.Uintptr)}
	case check.BuiltinPrint, check.BuiltinPrintln:
		args := []mir.Operand{}
		for i := 0; i < count; i++ {
			shown := l.shown(n.B, i, types.Invalid)
			if shown.Span.End == 0 {
				shown.Span = l.span(arg(i))
			}
			args = append(args, shown)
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
	held, holding := l.reserveChanged(node)
	release := func() {
		if holding {
			l.stand(mir.LocalPlace(held), l.f.Locals[held].Type, false, n.Span)
		}
	}
	if n.Flag&syntax.FlagVariadic != 0 {
		more := l.value(l.tree.ListAt(n.B, 1), types.Invalid)
		if T.IsCopy(T.Elem(T.Underlying(t))) {
			// The elements are copied: the slice itself is only read.
			values = append(values, l.read(more, n.Span))
		} else {
			// The elements are moved, and the slice is given over with them.
			values = append(values, l.give(l.fix(more, n.Span)))
		}
		release()
		return values, true
	}
	elem := T.Elem(T.Underlying(t))
	for i := 1; i < l.tree.ListLen(n.B); i++ {
		values = append(values, l.fix(l.value(l.tree.ListAt(n.B, i), elem), n.Span))
	}
	release()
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
		l.fill(mir.Index(p, at.Place.Root), v, span)
	}
}
