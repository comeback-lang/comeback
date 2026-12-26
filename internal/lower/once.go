package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers what a function that is called at most once takes over, and the calls of
// a parameter that is one: `f once func(...)`.
//
// A literal that is given for such a parameter may give away what it captured. Each place
// that it gives away is moved, where the literal is written, into a slot of the function
// around it: an optional, which the literal captures like any variable. The body starts by
// taking what the slot holds into a variable of its own, and leaves nothing in it. What the
// literal took over is so freed once, whether the literal is called or not: by the body that
// has it, or with the slot. A second call would find an empty slot, and panics. The rules on
// moves let no program get there.
//
// A function that has such a parameter in the default mode is lent the function value and does
// not own it. What it owns is the one call: a temporary of a move type that has no size, which
// it gives away where it calls the parameter, or gives it to another function that calls it
// at most once. The rules on moves find a second use of the one as they find it for every
// value. A parameter that is taken with `sink` is owned, and is itself moved to where it is
// called, or lent to that other function.

// calledOnce reports whether a variable is a parameter in the default mode whose type is a
// `once func`.
func (l *lowerer) calledOnce(obj int32) bool {
	if obj == 0 {
		return false
	}
	o := l.obj(obj)
	return o.Kind == check.ObjVar && o.Param && o.Mode == types.ModeDefault && l.info.Types.IsOnce(o.Type)
}

// oneCall is the type of the temporary that stands for the one call: an array of no
// elements, of a move type.
func (l *lowerer) oneCall() types.Type {
	T := &l.info.Types
	return T.Array(T.Slice(types.Bool), 0)
}

// receive starts the body of a function: it takes over what a literal was handed, and has the
// one call of each parameter that is a `once func`.
func (l *lowerer) receive(cf check.Func) {
	for i, c := range l.caps {
		if c.once {
			l.holdsCall(c.obj, l.f.Params[i])
		}
	}
	for _, obj := range cf.Params {
		if l.calledOnce(obj) {
			l.holdsCall(obj, l.locals[obj])
		}
	}
	for i, c := range l.caps {
		at := int32(-1)
		if c.given {
			at = l.unpacked(c, l.f.Params[i])
			if len(c.fields) == 0 {
				l.locals[c.obj] = at
			}
		}
		l.received = append(l.received, at)
	}
}

// unpacked takes a place that a literal was given out of its slot, into a variable of the
// literal, and returns the variable.
func (l *lowerer) unpacked(c capture, slot int32) int32 {
	T := &l.info.Types
	span := l.span(c.node)
	name := mir.Local{Kind: mir.LocalVar, Name: c.name, Type: T.Elem(c.typ), Span: span}
	mates := l.takesLater(c.obj, c.fields, span)
	l.f.Locals = append(l.f.Locals, name)
	own := int32(len(l.f.Locals) - 1)
	l.mates[own] = mates
	l.declared(own)
	says := "a `once func` was called a second time"
	if c.late > 0 {
		says = "a deferred function literal takes over a variable that holds nothing"
	}
	l.emptied(slot, c.typ, own, says, span)
	return own
}

// emptied moves what a slot holds, an optional of the type t, into a variable, and leaves
// nothing in the slot. says is the panic of a second time.
func (l *lowerer) emptied(slot int32, t types.Type, own int32, says string, span source.Span) {
	l.open(false)
	empty := mir.LocalPlace(l.temp(t, span))
	l.build(empty, mir.AltAbsent, []mir.Operand{}, span)
	found := l.compute(t, mir.Stmt{Rv: mir.RvReplace, Base: mir.LocalPlace(slot), A: l.give(mir.Copy(empty, t))}, span)
	gone, there := l.block(), l.block()
	l.split(found.Place.Root, t, []int32{gone, there}, span)
	l.cur = gone
	l.end(mir.Term{Kind: mir.TermPanic, A: mir.Const(constant.MakeString(says), types.String), Span: span})
	l.cur = there
	l.use(mir.LocalPlace(own), mir.Copy(mir.Payload(found.Place.Root, mir.AltPresent), l.f.Locals[own].Type), span)
	l.close(span)
}

// holdsCall makes the temporary that stands for the one call of a parameter.
func (l *lowerer) holdsCall(obj int32, param int32) {
	o, t := l.obj(obj), l.oneCall()
	span := l.f.Locals[param].Span
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Name: o.Name, Type: t, Once: param + 1, Span: span})
	at := int32(len(l.f.Locals) - 1)
	l.keep(at)
	l.single[obj] = at
	l.use(mir.LocalPlace(at), mir.Zero(t), span)
}

// lentOnce is what an argument for a `once func` parameter becomes where it names one of the
// function: being lent on may be its one call, so it uses the parameter up as a call does.
func (l *lowerer) lentOnce(node int32, p pending) pending {
	at := l.strip(node)
	if l.tree.Node(at).Kind != syntax.NodeIdent {
		return p
	}
	obj := l.info.Ref[at]
	switch {
	case l.calledOnce(obj):
		l.spend(obj, l.span(at))
	case obj != 0 && l.obj(obj).Kind == check.ObjVar && l.info.Types.IsOnce(l.obj(obj).Type):
		place, t := l.commit(l.pathFor(at, true))
		return pending{pass: p.pass, typ: p.typ, value: mir.Copy(l.usedUp(place, t, l.span(at)), t), span: p.span}
	}
	return p
}

// usedUp moves a `once func` that the function owns into a temporary, where it is called or
// lent on, and returns the temporary.
func (l *lowerer) usedUp(place mir.Place, t types.Type, span source.Span) mir.Place {
	held := mir.Copy(place, t)
	held.Span = span
	own := mir.LocalPlace(l.temp(t, span))
	l.use(own, held, span)
	return own
}

// spend gives the one call of a parameter away, where the parameter is called, or given to a
// function that calls it. span is where the program names it.
func (l *lowerer) spend(obj int32, span source.Span) {
	at, ok := l.single[obj]
	if !ok {
		broken("a call of a `once func` in a function that does not have it")
	}
	t := l.oneCall()
	call := mir.Move(mir.LocalPlace(at), t)
	call.Span = span
	l.use(mir.LocalPlace(l.temp(t, span)), call, span)
}

// waits makes the slots of the literals that a deferred call is lent. The call runs when the
// function returns, so what such a literal took over stays until then: its slots belong to the
// function, and hold nothing until the statement runs. What the literal that a `defer`
// statement calls itself takes over stays with the function (see late.go).
func (l *lowerer) waits(node int32) {
	call := l.tree.Node(l.strip(l.tree.Node(node).A))
	if call.Kind != syntax.NodeCall {
		return
	}
	for i := range l.tree.ListLen(call.B) {
		lit := l.strip(l.tree.ListAt(call.B, i))
		if l.tree.Node(lit).Kind != syntax.NodeFuncLit {
			continue
		}
		fi, ok := l.literal(lit)
		if !ok {
			continue
		}
		slots := []int32{}
		for _, c := range l.lits[fi] {
			at := int32(-1)
			if c.given && !l.info.Funcs[fi].Escapes {
				l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Type: c.typ, Slot: true, Span: l.span(lit)})
				at = int32(len(l.f.Locals) - 1)
				l.keep(at)
				l.build(mir.LocalPlace(at), mir.AltAbsent, []mir.Operand{}, l.span(lit))
			}
			slots = append(slots, at)
		}
		l.waiting[fi] = slots
	}
}

// slot returns the local in which a literal is handed capture i, which it takes over.
func (l *lowerer) slot(fi int32, i int, t types.Type, span source.Span) int32 {
	if slots, ok := l.waiting[fi]; ok && slots[i] >= 0 {
		return slots[i]
	}
	at := l.temp(t, span)
	l.f.Locals[at].Slot = true
	return at
}
