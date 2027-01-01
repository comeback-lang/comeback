package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers `go`.
//
// A goroutine runs one function value of the type `once func()`, which owns all that it needs.
// `go func() { ... }()` gives it the literal. For any other call the compiler writes the
// function: `go f(a, b)` computes the parts of the call (see check.Info.Goes) where the
// statement stands, and the function starts by taking each into a variable of its own. Then it
// makes the call as the program wrote it, with the variables in the places of the parts. So
// the call lends, converts and moves them as it would anywhere else, and what is left of them
// is freed when it has returned. Where the result goes to a channel, that comes before the
// result is sent: whoever receives it finds everything done that the call left behind, as after
// a plain call.

// goPart is a part of the call of a `go` statement: a value that is computed where the
// statement stands. A call that yields several values is a part with one for each.
type goPart struct {
	node   int32
	values []mir.Operand
	list   bool // the node is a call that yields several values
}

func (l *lowerer) goStmt(node int32) {
	l.starts(node, mir.Operand{})
}

// goValue lowers `go f(a, b)` where a value is needed: a channel with room for one value, on which
// the goroutine sends what f returned. It has the only handle that sends, and closes the channel.
func (l *lowerer) goValue(node int32) mir.Operand {
	T := &l.info.Types
	n := l.tree.Node(node)
	t := l.typeOf(node)
	made := l.compute(T.Chan(T.Elem(t), types.ChanBoth), mir.Stmt{Rv: mir.RvMakeChan, A: mir.Int(1)}, n.Span)
	ch := l.hold(made, n.Span)
	l.starts(node, mir.Copy(ch, made.Type))
	return l.compute(t, mir.Stmt{Rv: mir.RvConvert, A: mir.Copy(ch, made.Type)}, n.Span)
}

// starts lowers a `go`. back is the channel for what the call returns, or nothing.
func (l *lowerer) starts(node int32, back mir.Operand) {
	n := l.tree.Node(node)
	start := l.runtimeFunc(rtir.Start)
	f := l.prog.Funcs[start]
	task := f.Locals[f.Params[0]].Type
	call := l.strip(n.A)
	run := mir.Operand{}
	if fi, ok := l.literal(l.strip(l.tree.Node(call).A)); ok && l.callOf(call).Kind == check.CallValue && l.bare(fi) {
		run = l.literalAs(l.strip(l.tree.Node(call).A), task)
	} else {
		run = l.callLater(call, l.info.Goes[node], back, task, n.Span)
	}
	l.invoke(mir.Term{Kind: mir.TermCall, Func: start, Args: []mir.Arg{{Value: l.give(run), Pass: mir.PassMove}}, Dests: []mir.Place{}, Span: n.Span})
}

// bare reports whether a function has no parameters and no results.
func (l *lowerer) bare(fi int32) bool {
	f := l.info.Funcs[fi]
	return len(f.Params) == 0 && len(f.Results) == 0 && !f.Fails
}

// callLater returns the function value that makes a call later: it owns the parts of the call,
// which are computed here, in the order they are written. A place that is given away is left
// once all of them are known, as it is by a call that takes its argument over. So the literal
// of `go func(n int) { ... }(len(xs))` takes what it captures last, when `len(xs)` is known.
//
// Where back is a channel, the function has a handle of it, and sends there what the call returned.
func (l *lowerer) callLater(call int32, nodes []int32, back mir.Operand, task types.Type, span source.Span) mir.Operand {
	T := &l.info.Types
	parts, literal := []goPart{}, -1
	for _, node := range nodes {
		part := goPart{node: node, values: []mir.Operand{}}
		at := l.span(node)
		if fi, ok := l.literal(node); ok && l.info.Funcs[fi].Started {
			literal = len(parts)
		} else if l.callOf(call).Spread && l.strip(l.tree.ListAt(l.tree.Node(call).B, 0)) == node {
			part.values, part.list = l.call(node), true
		} else if l.info.GoesRead[node] {
			place, t := l.commit(l.base(node))
			now := mir.LocalPlace(l.temp(t, at))
			l.use(now, mir.Copy(place, t), at)
			part.values = append(part.values, mir.Copy(now, t))
		} else {
			part.values = append(part.values, l.unlent(l.plain(node, types.Invalid), at))
		}
		for i, v := range part.values {
			if T.IsCopy(v.Type) || !v.Reads() {
				part.values[i] = mir.Copy(l.hold(v, at), v.Type)
			}
		}
		parts = append(parts, part)
	}
	if literal >= 0 {
		at := parts[literal].node
		parts[literal].values = append(parts[literal].values, l.literalAs(at, T.Once(l.typeOf(at))))
	}
	held, params := []mir.Arg{}, []mir.Local{}
	for _, part := range parts {
		at := l.span(part.node)
		for _, v := range part.values {
			if l.keptAsIs(v.Type) {
				held = append(held, mir.Arg{Value: v, Pass: mir.PassCopy})
				params = append(params, paramFor("", v.Type, mir.PassInout))
				continue
			}
			t := T.Optional(v.Type)
			slot := l.temp(t, at)
			l.f.Locals[slot].Slot = true
			l.build(mir.LocalPlace(slot), mir.AltPresent, []mir.Operand{v}, at)
			pass := mir.PassMove
			if T.IsCopy(t) {
				pass = mir.PassCopy
			}
			held = append(held, mir.Arg{Value: l.give(mir.Copy(mir.LocalPlace(slot), t)), Pass: pass})
			params = append(params, paramFor("", t, mir.PassInout))
		}
	}
	if back.Reads() {
		held = append(held, mir.Arg{Value: back, Pass: mir.PassCopy})
		params = append(params, paramFor("", back.Type, mir.PassInout))
	}
	l.started[l.f.Name]++
	name := l.f.Name + ".go" + strconv.Itoa(l.started[l.f.Name])
	fn := l.thunk(name, span, params, []types.Type{}, int32(len(params)), types.Invalid, func(ps []int32, rs []int32) {
		olds := []standsFor{}
		next := 0
		result := int32(-1)
		if back.Reads() {
			result = l.ownVar(T.Elem(back.Type), span)
			l.open(true)
		}
		for _, part := range parts {
			names := []mir.Operand{}
			obj := int32(0)
			for _, v := range part.values {
				at := l.span(part.node)
				own := l.ownVar(v.Type, at)
				switch {
				case !l.keptAsIs(v.Type):
					l.emptied(ps[next], T.Optional(v.Type), own, "a goroutine was started twice", at)
				case T.NeedsDrop(v.Type):
					// The one owner goes on to the variable, and the zero value stays.
					l.emit(mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvReplace, Dest: mir.LocalPlace(own), Base: mir.LocalPlace(ps[next]), A: mir.Zero(v.Type), Span: at})
				default:
					l.use(mir.LocalPlace(own), mir.Copy(mir.LocalPlace(ps[next]), v.Type), at)
				}
				next++
				names = append(names, mir.Copy(mir.LocalPlace(own), v.Type))
				obj = int32(len(l.info.Objects))
				l.info.Objects = append(l.info.Objects, check.Object{Kind: check.ObjVar, Type: v.Type, Func: l.fn, Used: true})
				l.locals[obj] = own
			}
			if part.list {
				l.yielded[part.node] = names
				continue
			}
			olds = append(olds, l.standIn(part.node, obj, part.values[0].Type))
		}
		if back.Reads() {
			ch := mir.Copy(mir.LocalPlace(ps[next]), back.Type)
			elem := T.Elem(back.Type)
			v := l.give(l.call(call)[0])
			v.Type = elem
			l.use(mir.LocalPlace(result), v, span)
			l.close(span)
			left := l.compute(T.Optional(elem), mir.Stmt{Rv: mir.RvSend, A: ch, B: l.give(mir.Copy(mir.LocalPlace(result), elem))}, span)
			l.check(mir.PanicSend, left, mir.Operand{}, span)
			was := l.compute(types.Bool, mir.Stmt{Rv: mir.RvClose, A: ch}, span)
			l.check(mir.PanicClose, was, mir.Operand{}, span)
		} else {
			l.unused = call
			l.call(call)
			l.unused = 0
		}
		for i := len(olds) - 1; i >= 0; i-- {
			l.standOut(olds[i])
		}
		for _, part := range parts {
			delete(l.yielded, part.node)
		}
	})
	made := l.prog.Funcs[fn]
	made.Started = true
	l.prog.Funcs[fn] = made
	return l.closure(task, fn, held, true, span)
}

// keptAsIs reports whether the function that a goroutine starts with holds a value of type t as it
// is, and not in a slot that is emptied when the goroutine begins: a copy type that owns nothing,
// or that has a zero value to be left behind. So what is counted, such as a string or a channel, has
// one owner in the goroutine, and it ends where the call that was started ends: whoever waits for
// the result finds nothing held any more, and no owner is counted that nobody asks for.
func (l *lowerer) keptAsIs(t types.Type) bool {
	T := &l.info.Types
	return T.IsCopy(t) && (!T.NeedsDrop(t) || T.HasZero(t))
}

// ownVar adds a variable to the function being lowered, which ends with the block that is open.
func (l *lowerer) ownVar(t types.Type, span source.Span) int32 {
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalVar, Type: t, Span: span})
	own := int32(len(l.f.Locals) - 1)
	l.declared(own)
	return own
}

// standsFor is a node of the tree that is lowered as the name of a variable for a while.
type standsFor struct {
	at   int32
	node syntax.Node
	ref  int32
	typ  types.Type
}
