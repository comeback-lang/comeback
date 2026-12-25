package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks the functions that lend their caller a place: those whose `from` clause
// stands behind a result that is no function value.
//
//	func (c Cache) Get(key string) Entry? from c { return c.entries[key] }
//	func (c inout Cache) At(i int) Entry from c { return c.items[i] }
//
// What such a function returns is a place of the parameter that the clause names, which
// stays where it is. So a call of it is a place too: it is read, lent, and written where the
// parameter is `inout`, and nothing is moved out of it. To the rest of the checker the call
// stands for a local variable that was declared with `&` from the argument: an object that
// no name declares (Object.call). Every rule on borrows and windows holds for it as it does
// for such a variable.

// Lends reports whether a function lends its caller a place of the parameter that its `from`
// clause names. A function value that is returned as such borrows in another way: see from.go.
func (info *Info) Lends(f Func) bool {
	src := info.Source(f)
	if src == 0 || info.Objects[src].Mode == types.ModeSink || len(f.Results) != 1 {
		return false
	}
	result := info.Objects[f.Results[0]].Type
	if result != types.Invalid && info.Types.HoldsBorrow(result) {
		// A view is a value, which holds what it borrows, and a slice of views may be a
		// window of others.
		return info.Types.Lends(f.Sig)&types.LendsSelf != 0 && info.WindowOfViews(result)
	}
	return info.Types.Lends(f.Sig)&^types.LendsSelf != 0 || info.Types.Under(result) != types.KindFunc
}

// Lent returns the type of the place that a function which lends hands out, where result is
// what the function is declared to return: for `Entry? from c` that is `Entry`.
func (info *Info) Lent(f Func, result types.Type) types.Type {
	if info.Types.Lends(f.Sig)&types.LendsMaybe != 0 {
		return info.Types.Elem(info.Types.Underlying(result))
	}
	return result
}

// LendsWindow reports whether what a function lends is a window: it is declared to return a
// slice as such. A type parameter stands for the place itself, also for one of a slice.
func (info *Info) LendsWindow(f Func, lent types.Type) bool {
	return info.Types.Under(lent) == types.KindSlice && info.Types.Lends(f.Sig)&types.LendsWhole == 0
}

// placeOfCall makes the operand of a call that lends its caller a place. x is the value that
// the call would have without the clause, with what it borrows from in lenders. opened is
// set where the form around the call takes a borrow out of an optional or a result.
func (c *checker) placeOfCall(node int32, x operand, opened bool) operand {
	T := &c.info.Types
	f := c.info.Funcs[c.info.Calls[node].Func]
	from := x.lenders[0]
	held := x.typ
	if f.Fails {
		held = T.Value(held)
	}
	held = c.info.Lent(f, held)
	window := c.info.LendsWindow(f, held)
	o := Object{Kind: ObjVar, Name: c.text(node), Type: held, Func: c.fn, Window: window, Borrow: !window, ReadOnly: !from.write, From: node, Source: from.root, Used: true, call: node, state: resolved}
	switch {
	case from.arg != 0 && c.behindRaw(from.arg) != 0:
		// Storage behind a raw pointer: when it ends is for the program to know.
		o.Source = 0
	case from.temp && from.behind:
		// What a view borrows is a place of something else, and goes on where the view
		// has no name.
		o.Source, o.behind = 0, true
	case from.behind:
		o.behind = true
	case from.temp:
		o.Source, o.rootless = 0, true
	}
	obj := c.add(o)
	c.info.Implicit[node] = obj
	place := operand{mode: modeVar, typ: held, node: node, root: obj, window: window, ro: window && o.ReadOnly, reach: reachInside, called: node}
	switch {
	case !f.Fails && T.Lends(f.Sig)&types.LendsMaybe == 0:
		return place
	case opened:
		c.info.Aux[node] = CallOpened
		place.typ, place.window, place.ro = x.typ, false, false
		return place
	case T.IsCopy(held):
		// The value is copied out of the place, and what the call yields holds the copy.
		return operand{mode: modeValue, typ: x.typ, node: node}
	}
	c.notOpened(node, x.typ, held, from)
	return invalid()
}

// lentAt returns the place that a call lends its caller, for a call and for the `or` that
// takes it out of an optional or a result, and the place that a field of a view borrows, for
// the selector that reads it, or 0 for every other expression. Where the block
// of the `or` gives a value to use instead, the expression is a value too, of a copy type.
// That is asked of the block and never of the type: a type parameter may stand for a copy
// type, and what is written through the place is written there for every type argument.
func (c *checker) lentAt(node int32) int32 {
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeCall:
		if obj := c.info.Implicit[node]; obj != 0 && c.info.Objects[obj].call == node {
			return obj
		}
	case syntax.NodeSelector:
		if obj := c.info.Implicit[node]; obj != 0 && c.info.Objects[obj].field == node {
			return obj
		}
	case syntax.NodeOr:
		inner := c.strip(n.A)
		if c.tree.Node(inner).Kind != syntax.NodeCall {
			return 0
		}
		if obj := c.lentAt(inner); obj != 0 && c.info.Aux[node] != int32(OrFallback) {
			return obj
		}
	}
	return 0
}

// lendsBy is what a message says of a call that lends a place: the function that is called, and
// what the place is a part of. For a function that has a declaration these are its name and
// that of the parameter, and related shows its clause. A function value is named as the call
// writes it, and what is lent is a place of the argument: its type names no parameter, and says
// in what mode it takes the argument. A method that an interface lists has no name for the
// value that it is called on.
type lendsBy struct {
	name    string
	source  string
	related []diag.Label
	value   types.Type // the type of a function value that is called, or types.Invalid
	listed  bool       // an interface lists the method, and lends a place of what it is called on
}

// whoLends returns the words for the function that a call which lends a place calls.
func (c *checker) whoLends(call int32) lendsBy {
	made := c.info.Calls[call]
	f := c.info.Funcs[made.Func]
	if callee := c.strip(c.tree.Node(call).A); made.Kind == CallValue && c.tree.Node(callee).Kind != syntax.NodeFuncLit {
		by := lendsBy{name: "`" + c.text(callee) + "`", source: "what is passed to it", related: []diag.Label{}, value: c.info.TypeOf[callee]}
		if from := c.lentFrom(call); from != 0 {
			by.source = "`" + c.text(c.placeOf(from)) + "`"
		}
		return by
	}
	by := lendsBy{name: f.shown(), source: "`" + c.info.Objects[c.info.Source(f)].Name + "`", related: c.declaredWithFrom(made.Func)}
	if c.listedOn(made.Func) {
		by.source, by.listed = "the value that it is called on", true
	}
	return by
}

// toWrite says how the function that a call goes to would lend its caller the same place to be
// written, or nothing where that is not for the program to change.
func (c *checker) toWrite(call int32) string {
	fi := c.info.Calls[call].Func
	f := c.info.Funcs[fi]
	src := c.info.Source(f)
	switch {
	case c.foreign(f.Object):
		return ""
	case c.listedOn(fi):
		return "list the method as `inout " + c.info.Types.Listed(f.Name, f.Sig) + "` in the interface"
	}
	return "declare the " + c.what(src) + " `" + c.info.Objects[src].Name + "` of " + f.shown() + " in the mode `inout`"
}

// lentWindowGiven reports an assignment that gives the window which a call lends another
// slice. l is the left side of it, node the call or the `or` around one.
func (c *checker) lentWindowGiven(l int32, node int32) {
	call := c.info.Objects[c.lentAt(node)].call
	src := c.info.Objects[c.info.Source(c.info.Funcs[c.info.Calls[call].Func])]
	by := c.whoLends(call)
	owner := "assign the place that owns it, in a function that takes `" + src.Name + " inout " + c.typeName(src.Type) + "`"
	if by.value != types.Invalid {
		owner = "assign the place of " + by.source + " that owns it"
	} else if by.listed {
		owner = "assign the place that owns it, in a method of the type that has it"
	}
	c.report(diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: "`" + c.text(node) + "` is a window, and cannot be given another slice",
		Primary: diag.Label{Span: c.span(l), Text: "this refers to elements that something else owns"},
		Related: by.related,
		Notes:   []string{"a function that returns a slice with a `from` clause lends a window, which may be a part of a slice, as `xs[1:3]` is: its elements can be written, its length cannot change"},
		Help: []string{
			"to change elements, name them: `" + c.text(l) + "[i] = ...`",
			"to replace the slice, " + owner,
		},
	})
}

// lentIn returns the call, or the `or` around one, that a place is found through: the first
// part of `a.At(k).list[0]`. For a place that starts at a variable that is the variable.
func (c *checker) lentIn(node int32) int32 {
	for {
		node = c.bare(node)
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeSelector && c.lentAt(node) != 0:
			return node
		case n.Kind == syntax.NodeSelector && c.info.Sel[node] != 0, n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSlice, n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			node = n.A
		default:
			return node
		}
	}
}

// optionalNotLent reports an assignment to a call that lends a place or nothing: what the
// call lends is what the optional holds, and not the place of the optional.
func (c *checker) optionalNotLent(node int32, call int32) {
	f := c.info.Funcs[c.info.Calls[call].Func]
	result := c.info.Objects[f.Results[0]].Type
	src := c.info.Objects[c.info.Source(f)]
	by := c.whoLends(call)
	text, held := c.text(node), "`"+c.typeName(c.info.Lent(f, result))+"`"
	nothing := "nothing"
	if f.Fails {
		nothing = "gives an error"
	}
	unwrap, writes := "unwrap it", text
	if src.Mode != types.ModeInout {
		if other, _ := c.twin(call, true); other != "" {
			// `(a.Get(k) or { return }) = v` would be refused in turn.
			sel, whole := c.span(c.tree.Node(c.strip(c.tree.Node(call).A)).B), c.span(call)
			unwrap = "call `" + other + "` and unwrap what it lends"
			writes = c.tree.File.Slice(source.Span{Start: whole.Start, End: sel.Start}) + other + c.tree.File.Slice(source.Span{Start: sel.End, End: whole.End})
		}
	}
	help := []string{"to give the value that is there another one, " + unwrap + ": `(" + writes + " or { return }) = ...`, with a block that leaves"}
	if by.listed && !c.foreign(f.Object) {
		help = append(help, "to fill a place that is empty, let the interface list a method that sets it, as `inout Set"+f.Name+"(v "+c.typeName(c.info.Lent(f, result))+")`")
	} else if by.value == types.Invalid && !by.listed && !c.foreign(f.Object) {
		help = append(help, "to fill a place that is empty, write a function that takes `"+src.Name+" inout "+c.typeName(src.Type)+"` and assigns it there")
	}
	c.report(diag.Diagnostic{
		Code:    diag.NotAssignable,
		Message: "`" + text + "` cannot be assigned to: " + by.name + " lends the " + held + " that is there, or " + nothing,
		Primary: diag.Label{Span: c.span(node), Text: "there may be no " + held + " here to write to"},
		Related: by.related,
		Notes:   []string{"what the call lends is the value inside, where there is one. The place of the optional, which could be filled or emptied, stays with " + by.source},
		Help:    help,
	})
}

// An asking is how the form around a call uses what the call gives. at is the `!` in front
// of the call, the `nil` it is compared with, or the list of names that are given its value.
type asking struct {
	how int
	at  int32
}

const (
	askWhether = iota + 1 // `if c.Get(k) {`, or a part of `&&` and `||`
	askNot                // `!c.Get(k)`
	askNil                // `c.Get(k) != nil`
	askTwo                // `v, ok := c.Get(k)`
	askClone              // `clone(c.Get(k))`
)

// ask notes how the form around a call uses it.
func (c *checker) ask(node int32, how int, at int32) {
	if node = c.strip(node); c.tree.Node(node).Kind == syntax.NodeCall {
		c.askedHow[node] = asking{how: how, at: at}
	}
}

// oneWithNone returns the message about a call that gives one value or none, or one value or
// an error, where the program gives it two names, as Go returns a second value that says
// whether there is one. typ is the type of the call.
func (c *checker) oneWithNone(node int32, typ types.Type, names int32) diag.Diagnostic {
	text := c.text(node)
	count := c.tree.ListLen(names)
	d := diag.Diagnostic{
		Code:    diag.AssignmentCount,
		Message: "comeback has no two value form of `" + text + "`",
		Primary: diag.Label{Span: c.span(node), Text: "this yields one value of type `" + c.typeName(typ) + "`, which may be absent"},
		Related: []diag.Label{{Span: source.Span{Start: c.span(c.tree.ListAt(names, 0)).Start, End: c.span(c.tree.ListAt(names, count-1)).End}, Text: plural(count, "name")}},
		Notes:   []string{"where Go would return a second value that says whether there is one, the type of the result does: `" + c.typeName(typ) + "`"},
		Help:    []string{"`if v := " + text + " { ... } else { ... }` runs the first block when there is one, and `v := " + text + " or { return }` goes on only then"},
	}
	if c.info.Types.Under(typ) == types.KindResult {
		d.Primary.Text = "this yields one value of type `" + c.typeName(typ) + "`, which may hold an error instead"
		d.Notes = []string{"where Go would return the error as a second value, the type of the result says that there may be one: `" + c.typeName(typ) + "`"}
		d.Help = []string{"`if v := " + text + " { ... } else { ... }` runs the first block when there is one, and the second sees the error as `err`; `v := " + text + " or { return }` goes on only without an error"}
	}
	return d
}

// notOpened reports a call that lends a place or nothing, where the form around it does not
// say what happens when there is none.
func (c *checker) notOpened(node int32, typ types.Type, held types.Type, from lender) {
	asked := c.askedHow[node]
	if asked.how == askTwo && c.tree.ListLen(asked.at) == 2 {
		d := c.oneWithNone(node, typ, asked.at)
		d.Primary.Text = "this lends one `" + c.typeName(held) + "`, " + pick(c.info.Types.Under(typ) == types.KindResult, "or gives an error", "which may be absent")
		d.Related = append(d.Related, c.declaredWithFrom(from.fn-1)...)
		c.report(d)
		return
	}
	text := c.text(node)
	of := "a value that no variable holds"
	if !from.temp {
		of = "`" + c.text(from.arg) + "`"
	}
	d := diag.Diagnostic{
		Code:    diag.LentNotOpened,
		Message: "`" + text + "` lends " + c.a(held) + " that stays in " + of + ", and it " + c.lost(typ),
		Primary: diag.Label{Span: c.span(node), Text: "this has to be unwrapped here, where the call is"},
		Related: c.declaredWithFrom(from.fn - 1),
		Notes:   []string{"a borrow that may be absent is no value of its own: it is not stored or passed on, and only a function that says `from` itself returns it", c.moves(held) + ", so no copy of it is made either"},
		Help: []string{
			"say what happens without it: `" + text + " or { ... }`",
			"or run a block only when it is there: `if v := " + text + " { ... }`",
		},
	}
	if c.info.Types.Under(typ) == types.KindResult {
		d.Help[1] = "or run one block when it is there and another for the error: `if v := " + text + " { ... } else { ... }`"
	} else if asked.how == askWhether || asked.how == askNot || asked.how == askNil {
		d.Primary.Text = "this has to be unwrapped here, or compared with `none`"
		d.Notes = []string{d.Notes[0]}
		d.Help = []string{"to use what is there, run a block only when it is: `if v := " + text + " { ... }`"}
	}
	switch {
	case c.info.Types.Under(typ) == types.KindResult:
	case asked.how == askWhether:
		end := c.span(node).End
		d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: " != none", Text: "to ask only whether it is there, compare it with `none`"}}
	case asked.how == askNot:
		d.Fixes = []diag.Fix{{Span: c.span(asked.at), Replacement: c.tree.Text(node) + " == none", Text: "to ask only whether there is none, compare it with `none`"}}
	case asked.how == askNil:
		d.Fixes = []diag.Fix{{Span: c.span(asked.at), Replacement: "none", Text: "to ask only whether it is there, compare it with `none`: comeback has no `nil`"}}
	}
	if asked.how == askClone {
		d.Help[0] = "to keep a copy of it, unwrap it first: `clone(" + text + " or { return })`"
	}
	if c.returned == node && c.fn >= 0 && c.results(c.fn).typ == typ {
		if name, by := c.takenOutBy(c.info.Implicit[node]); name != "" {
			d.Help = append(d.Help, "to take the value out and return it, call `"+name+"` in place of `"+by+"`")
		}
		x := operand{mode: modeVar, typ: held, node: node, root: c.info.Implicit[node], window: c.info.LendsWindow(c.info.Funcs[from.fn-1], held)}
		if fixes := c.placeClause(node, x); !from.temp && len(fixes) > 0 {
			fixes[0].Text = "to hand on what `" + text + "` lends, say in the signature what it borrows from"
			d.Primary.Text = "this has to be unwrapped here, or be returned by a function that lends it as well"
			d.Fixes = append(d.Fixes, fixes...)
		}
	}
	c.report(d)
}

// ---- Returning a place

// returnPlace checks the value of a `return` in a function that lends its caller a place:
// the value is a place of the parameter that the clause names, or `none` or an error where
// the function can return one.
func (c *checker) returnPlace(value int32, fn int32) {
	T := &c.info.Types
	f := c.info.Funcs[fn]
	src := c.info.Source(f)
	result := c.info.Objects[f.Results[0]].Type
	whole := c.results(fn)
	if result == types.Invalid || whole.mode == modeInvalid {
		x := c.expr(value)
		if x.mode != modeNone {
			c.discard(&x)
		}
		return
	}
	held, maybe := c.info.Lent(f, result), T.Lends(f.Sig)&types.LendsMaybe != 0
	context := "the result of " + f.shown()
	c.expects(value, result, context)
	inner := c.strip(value)
	if n := c.tree.Node(inner); n.Kind == syntax.NodeUnary && n.Op == syntax.And && c.tree.Node(c.strip(n.A)).Kind != syntax.NodeCompositeLit {
		at := c.ampSpan(n.A)
		c.report(diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`return` takes no `&` in " + f.shown() + ", which lends a place",
			Primary: diag.Label{Span: source.Span{Start: at.Start, End: at.Start + 1}, Text: "the signature says already that the result is a borrow"},
			Related: c.declaredWithFrom(fn),
			Fixes:   []diag.Fix{{Span: at, Replacement: "", Text: "remove the `&`"}},
		})
		c.returnPlace(n.A, fn)
		return
	}
	outer, outerTo, outerOr := c.returning, c.returningTo, c.orLends
	if n := c.tree.Node(inner); n.Kind == syntax.NodeOr && c.tree.Node(c.strip(n.A)).Kind != syntax.NodeCall {
		// What the `or` finds in a place is lent where it is.
		c.ampFor, c.orLends = inner, inner
	}
	c.opens = inner
	c.returning, c.returningTo = inner, result
	x := c.expr(value)
	c.returning, c.returningTo, c.orLends = outer, outerTo, outerOr
	c.ampFor, c.opens = 0, 0
	if x.mode == modeInvalid {
		return
	}
	if x.mode == modeMapEntry && maybe {
		// The entry stays in its map, and there may be none.
		c.entryOptional(&x)
		x.mode = modeVar
	}
	if x.mode == modeMapEntry && x.typ == held {
		c.absentReturned(x, value, fn)
		return
	}
	if x.mode != modeNone {
		c.single(&x)
	}
	if x.mode == modeInvalid {
		return
	}
	if x.lent != 0 {
		x.root = x.lent
	}
	fits := x.mode != modeNone && !T.IsUntyped(x.typ) && (x.typ == held || c.info.LendsWindow(f, held) && T.AssignableTo(x.typ, held))
	if maybe && !fits && x.mode == modeVar && T.Under(x.typ) == types.KindOptional && T.Elem(T.Underlying(x.typ)) == held {
		// A place that holds an optional, an entry of a map, or what another call lends.
		fits = true
	}
	if f.Fails && !fits && x.called != 0 && x.typ == whole.typ {
		fits = true // what another call lends, or its error
	}
	if !fits && x.mode != modeNone && T.Under(x.typ) == types.KindOptional && T.Elem(T.Underlying(x.typ)) == held {
		c.absentReturned(x, value, fn)
		return
	}
	if !fits && x.mode == modeVar && T.Under(result) == types.KindPointer && T.Elem(T.Underlying(result)) == x.typ {
		c.pointerLent(x, value, fn)
		return
	}
	if !fits && x.mode == modeVar && x.root != 0 && T.Under(x.typ) == types.KindPointer && T.Elem(T.Underlying(x.typ)) == held {
		at := c.span(value).Start
		c.report(diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(value) + "` is of type `" + c.typeName(x.typ) + "`, but " + f.shown() + " lends " + c.a(held),
			Primary: diag.Label{Span: c.span(value), Text: "this is the pointer, and not what it owns"},
			Related: c.declaredWithFrom(fn),
			Fixes:   []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "*", Text: "to lend what the pointer owns, name that"}},
		})
		return
	}
	if !fits {
		// `none`, an error, or a value of another type.
		if x.mode != modeNone && c.way(x, result).state == wayFound {
			if _, ok := c.startsAt(x.root, src); ok && (x.mode == modeVar || x.place) && !T.IsUntyped(x.typ) {
				c.wrappedReturned(x, value, fn)
				return
			}
			c.ownReturned(x, value, fn)
			return
		}
		before := x
		c.returning = inner
		c.assign(&x, whole.typ, context, c.resultNode(fn, 0))
		c.returning = outer
		if x.mode == modeInvalid || before.mode == modeNone {
			return
		}
		c.noWindow(x, "returned")
		c.given(before, &x, "returned")
		return
	}
	window := c.info.LendsWindow(f, held)
	if n := c.tree.Node(c.strip(value)); window && n.Kind == syntax.NodeCompositeLit && c.tree.ListLen(n.B) == 0 && fn == c.fn {
		return // `[]T{}`: a window of nothing
	}
	if x.window && !window {
		c.windowAsPlace(x, value, fn)
		return
	}
	if x.mode != modeVar && !x.window && !x.place {
		c.ownReturned(x, value, fn)
		return
	}
	if _, as, seen := c.seenHere(value); seen {
		c.viewLent(value, as, fn)
		return
	}
	if other, ok := c.startsAt(x.root, src); !ok {
		c.otherReturned(value, fn, other)
		return
	}
	if fn != c.fn {
		c.notYet(c.span(value), "places that are lent to the caller, returned from inside a loop over a function,", []string{"leave the loop first, as with `break`, and return the place after the loop"})
		return
	}
	c.places = append(c.places, placeReturned{value: value, fn: fn, root: x.root})
	if c.info.LendsToWrite(f) {
		// The caller may write through what it is lent.
		if c.sealed(x.root, value) {
			c.frozen(value, x.root, "the caller of "+f.shown()+" may write to what is returned")
			return
		}
		if !window && c.lentInterface(value, x, "returned as a place that the caller may give another value") {
			return
		}
		c.wrote(x.root, value)
	}
}

// A placeReturned is a place that a function which lends returns: the value of the `return`,
// and the variable that the place starts at.
type placeReturned struct {
	value int32
	fn    int32
	root  int32
}

// placesReturned asks once more, when every function has been checked, whether each place
// that is returned is one of the parameter which the clause names: a borrow may be given
// another place after the `return`, and be returned in the next turn of a loop.
func (c *checker) placesReturned() {
	for _, p := range c.places {
		if other, ok := c.startsAt(p.root, c.info.Source(c.info.Funcs[p.fn])); !ok {
			c.from(p.value)
			c.otherReturned(p.value, p.fn, other)
		}
	}
}

// placeClause returns the fix that lets a function lend its caller the place x, which it
// returns where the signature has no clause: the clause that names the parameter which x is
// a place of. There is none where such a function would be refused too. node is what the
// function returns.
func (c *checker) placeClause(node int32, x operand) []diag.Fix {
	T := &c.info.Types
	none := []diag.Fix{}
	if c.fn < 0 || c.returned == 0 || c.returned != c.strip(node) || x.root == 0 {
		return none
	}
	f := c.info.Funcs[c.fn]
	if !c.takesClause(c.fn) || len(f.Results) != 1 {
		return none
	}
	r := c.info.Objects[f.Results[0]]
	if r.Type == types.Invalid || r.Name != "" {
		return none
	}
	held, how := r.Type, T.LendingOf(r.Type)
	maybe := how&types.LendsMaybe != 0
	if maybe {
		held = T.Elem(T.Underlying(held))
	}
	window := T.Under(held) == types.KindSlice && how&types.LendsWhole == 0
	switch {
	case T.Under(held) == types.KindFunc, maybe && f.Fails, x.mode == modeMapEntry && !maybe, x.window && !window:
		return none
	case x.typ == held, window && T.AssignableTo(x.typ, held), maybe && x.typ == r.Type:
	default:
		return none
	}
	p := c.lentParam(x, node)
	if p == 0 {
		return none
	}
	// What a view owns goes with the view, and what it borrows does not.
	view := T.HoldsBorrow(c.info.Objects[p].Type) && c.info.Objects[x.root].field == 0
	what := c.a(held) + " that stays"
	if window {
		what = "elements that stay"
	}
	return c.clauseEdit(c.fn, p, view, "to lend the caller "+what+" in `"+c.info.Objects[p].Name+"`, say so in the signature")
}

// lentParam returns the parameter, or the receiver, of the function being checked that the
// place x is a part of, where a `from` clause could name it, or 0. node is where x is
// returned.
func (c *checker) lentParam(x operand, node int32) int32 {
	if c.fn < 0 || x.root == 0 {
		return 0
	}
	f := c.info.Funcs[c.fn]
	params := []int32{}
	if f.Recv != 0 {
		params = append(params, f.Recv)
	}
	params = append(params, f.Params...)
	root := x.root
	for c.info.Objects[root].field != 0 {
		// The view that is read may itself be what the caller lent.
		root = c.info.Objects[root].Source
	}
	if root == 0 {
		return 0
	}
	x.root = root
	for _, p := range params {
		o := c.info.Objects[p]
		if o.Name == "" || o.Name == "_" || o.Mode == types.ModeSink || o.Type == types.Invalid || o.Mode == types.ModeDefault && c.plainValue(o.Type) {
			continue
		}
		if _, ok := c.startsAt(x.root, p); !ok {
			continue
		}
		if o.Mode == types.ModeInout && (c.sealed(x.root, node) || c.lenderIn(node)) {
			return 0
		}
		return p
	}
	return 0
}

// calledInPlace returns the help for a function value that is returned and stays where it is,
// in a parameter that was lent: such a result of a function is a function value that borrows,
// and never the place of one.
func (c *checker) calledInPlace(x operand) []string {
	T := &c.info.Types
	if c.fn < 0 || c.returned == 0 || T.Under(x.typ) != types.KindFunc {
		return []string{}
	}
	f := c.info.Funcs[c.fn]
	params := []int32{}
	if f.Recv != 0 {
		params = append(params, f.Recv)
	}
	params = append(params, f.Params...)
	for _, p := range params {
		if _, ok := c.startsAt(x.root, p); !ok {
			continue
		}
		name := c.info.Objects[p].Name
		declare := ", and declare the result with `from " + name + "`"
		if c.info.Source(f) == p {
			declare = ""
		}
		return []string{"to let the caller call the function where it is, return a function literal that calls `" + c.text(x.node) + "`" + declare + ": the literal is a function value that borrows from `" + name + "`"}
	}
	return []string{}
}

// startsAt reports whether everything that a variable stands for is part of the variable
// src: the variable itself, or a borrow or a window that was made from it, however often.
// Where it is not, the first variable is returned that something else was made from, or 0
// for a value that no variable holds.
func (c *checker) startsAt(root int32, src int32) (int32, bool) {
	if root == 0 {
		return 0, false
	}
	for _, at := range c.reached(root) {
		o := c.info.Objects[at]
		if at == src || o.field != 0 || o.behind {
			// What a view borrows is known to the ownership checker, which follows it.
			continue
		}
		if c.viewAt(at) != 0 {
			return at, false
		}
		if (o.Borrow || o.Window) && !o.rootless && o.Source != 0 {
			continue
		}
		if o.rootless || (o.Borrow || o.Window) && o.Source == 0 {
			return 0, false
		}
		return at, false
	}
	return 0, true
}

// viewAt returns the value that makes a local variable a view, or 0 for one that is none: the
// variable is declared from what another value holds, seen as an interface type, or an
// assignment gives it that. A view is a value of its own, which lives as long as the variable
// does, and what is reached through it may be a copy that it holds.
func (c *checker) viewAt(obj int32) int32 {
	o := c.info.Objects[obj]
	if o.Kind != ObjVar || o.Param || !c.info.Types.IsDynamic(o.Type) {
		return 0
	}
	if o.Seen || o.Borrow && c.seenFrom(o.From) {
		if o.From != 0 {
			return o.From
		}
		return o.Ident
	}
	for _, b := range c.binds {
		if b.borrow != obj || b.at == 0 {
			continue
		}
		if _, _, seen := c.seenHere(b.at); seen || c.info.Conv[b.at] != 0 {
			return b.at
		}
	}
	return 0
}

// lentNote says what a function with a `from` clause returns.
func (c *checker) lentNote(fn int32) string {
	obj := c.info.Source(c.info.Funcs[fn])
	name := "`" + c.info.Objects[obj].Name + "`"
	self := pick(c.info.Types.Lends(c.info.Funcs[fn].Sig)&types.LendsSelf != 0, "&", "")
	return "a result `from " + self + c.info.Objects[obj].Name + "` is lent and not given: the caller uses it where it is, in " + name + ", and frees nothing. So what is returned is a place of " + name + ": the " + c.what(obj) + " itself, or a field, an element or a window of it"
}

// pointerLent reports a place that is returned where the result is declared as a pointer to
// the type of the place, which is how Go lends one.
func (c *checker) pointerLent(x operand, value int32, fn int32) {
	f := c.info.Funcs[fn]
	have, want := c.typeName(x.typ), c.typeName(c.info.Objects[f.Results[0]].Type)
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(value) + "` is of type `" + have + "`, but the result of " + f.shown() + " is `" + want + "`",
		Primary: diag.Label{Span: c.span(value), Text: "expected `" + want + "`, found `" + have + "`"},
		Related: c.declaredWithFrom(fn),
		Notes:   []string{"a pointer owns a value that lives on the heap. A place that is lent is written with its own type, and the `from` clause says that the caller gets the place itself, and no copy"},
		Help:    []string{"declare the result `" + have + "`"},
	}
	if node := c.resultNode(fn, 0); node != 0 && !f.Lit {
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: have, Text: "to lend the caller the place, declare the result with its type"}}
	}
	c.report(d)
}

// absentReturned reports a place that may hold nothing, returned by a function that lends one
// which is there: an entry of a map, an optional, or what another call lends.
func (c *checker) absentReturned(x operand, value int32, fn int32) {
	f := c.info.Funcs[fn]
	result := c.typeName(c.info.Objects[f.Results[0]].Type)
	text := c.text(value)
	if x.mode == modeMapEntry {
		c.entryOptional(&x)
	}
	x.node = value
	d := c.absentValue(x, "`"+text+"` may be absent, and "+f.shown()+" lends "+c.a(c.info.Objects[f.Results[0]].Type)+" that is there")
	d.Related = append(d.Related, c.declaredWithFrom(fn)...)
	if node := c.resultNode(fn, 0); node != 0 && !f.Fails && !f.Lit {
		end := c.span(node).End
		d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "?", Text: "to let the caller see that there may be none, declare the result `" + result + "?`"}}
	}
	d.Help = []string{"to leave the function where there is none, say so behind the place: `" + text + " or { panic(\"...\") }`"}
	c.report(d)
}

// viewLent reports what an assertion finds, seen as the interface type as, where a place is
// returned: the interface value is made there, and belongs to the function.
func (c *checker) viewLent(value int32, as types.Type, fn int32) {
	f := c.info.Funcs[fn]
	src := c.info.Objects[c.info.Source(f)]
	c.report(diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is no place of `" + src.Name + "`, and " + f.shown() + " returns only what it lends from there",
		Primary: diag.Label{Span: c.span(value), Text: c.a(as) + " is made here, which belongs to " + f.shown() + " and is gone when the function returns"},
		Related: c.declaredWithFrom(fn),
		Notes:   []string{c.lentNote(fn), "to see a value as an interface type, as `x.(I)` does, is to make a value of its own: the methods that were found, and what they are called on. It is no place of `" + src.Name + "`"},
		Help:    c.viewedHelp(value, c.info.Source(f)),
	})
}

// wrappedReturned reports a place of the parameter that is returned as a value of another
// type, which would be made around it: an interface value, a union, or an optional in a place
// that holds none.
func (c *checker) wrappedReturned(x operand, value int32, fn int32) {
	T := &c.info.Types
	f := c.info.Funcs[fn]
	src := c.info.Objects[c.info.Source(f)]
	result := c.info.Objects[f.Results[0]].Type
	held := c.info.Lent(f, result)
	text, name, have := "`"+c.text(value)+"`", f.shown(), "`"+c.typeName(x.typ)+"`"
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: text + " is " + c.a(x.typ) + ", and " + name + " lends a place that holds " + c.a(held),
		Primary: diag.Label{Span: c.span(value), Text: "to return this, " + c.a(held) + " would be made around it here, and nobody would own that"},
		Related: c.declaredWithFrom(fn),
		Notes:   []string{c.lentNote(fn)},
		Help:    []string{"declare the result with the type of the place, " + have + ": what is lent can be passed where " + c.a(held) + " is asked for"},
	}
	if node := c.resultNode(fn, 0); result == held && node != 0 && !f.Lit {
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(x.typ), Text: "declare the result with the type of the place: what is lent can be passed where " + c.a(held) + " is asked for"}}
	}
	if !T.IsDynamic(held) {
		d.Notes = append(d.Notes, "`"+src.Name+"` holds "+c.a(x.typ)+" there, and no "+"`"+c.typeName(held)+"`")
	}
	c.report(d)
}

// ownReturned reports a value that the function made, returned where a place is lent: the
// caller would free nothing, and the value would have no owner.
func (c *checker) ownReturned(x operand, value int32, fn int32) {
	T := &c.info.Types
	f := c.info.Funcs[fn]
	src := c.info.Objects[c.info.Source(f)]
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is no place of `" + src.Name + "`, and " + f.shown() + " returns only what it lends from there",
		Primary: diag.Label{Span: c.span(value), Text: "this value is made here, and nobody would own it once " + f.shown() + " has returned"},
		Related: c.declaredWithFrom(fn),
		Notes:   []string{c.lentNote(fn)},
	}
	help := "to return values that the caller owns, remove the `from` clause"
	held := c.info.Lent(f, c.info.Objects[f.Results[0]].Type)
	if !T.IsCopy(held) && c.cloneable(held) {
		help += ", and return `clone(...)` where a part of `" + src.Name + "` is returned"
	}
	if c.info.WindowOfViews(c.info.Objects[f.Results[0]].Type) {
		help = c.ownRows(src)
	}
	d.Help = []string{help}
	inner := c.strip(value)
	n := c.tree.Node(inner)
	call := c.info.Calls[inner]
	if x.mode == modeConst || n.Kind == syntax.NodeCompositeLit || n.Kind == syntax.NodeCall && call.Kind == CallBuiltin && call.Builtin == BuiltinMake {
		// A value that stands in where there is no place.
		d.Help = []string{c.nothingToLend(fn), help}
	}
	switch {
	case T.IsCopy(held):
		d.Primary.Text = "this is a value, and no place of `" + src.Name + "` holds it"
		if n.Kind == syntax.NodeSlice && T.Under(x.typ) == types.KindString {
			d.Notes = append(d.Notes, "a part of a string is a string of its own, and no window of it")
		}
		if decl := c.declOf(fn); decl != 0 && !T.Mentions(held) && src.Mode != types.ModeInout {
			d.Help = []string{}
			if x.mode == modeConst {
				d.Help = []string{c.nothingToLend(fn)}
			}
			d.Fixes = []diag.Fix{{Span: c.clauseSpan(c.tree.Node(c.tree.Node(decl).B).E), Replacement: "", Text: c.a(held) + " is copied, so the function can return any: remove the clause"}}
		}
	case n.Kind == syntax.NodeCall && call.Kind == CallBuiltin && call.Builtin == BuiltinClone:
		arg := c.tree.ListAt(n.B, 0)
		if _, ok := c.startsAt(c.rootOf(arg), c.info.Source(f)); ok && c.info.TypeOf[c.strip(arg)] == held {
			d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: c.tree.Text(arg), Text: "to lend the caller the place itself, leave out `clone`"}}
		}
	case n.Kind == syntax.NodeCall && (call.Kind == CallFunc || call.Kind == CallMethod) && c.info.Funcs[call.Func].Decl != 0:
		g := c.info.Funcs[call.Func]
		if decl := c.declOf(call.Func); decl != 0 && !c.foreign(g.Object) {
			d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(decl).A), Text: "`" + g.Name + "` gives its caller a value: its signature has no `from` clause"})
		}
	}
	c.report(d)
}

// ownRows returns the help that says how a function returns a slice of views of its own, and no
// window of what src holds.
func (c *checker) ownRows(src Object) string {
	T := &c.info.Types
	do := "`" + src.Name + "` does"
	if !T.IsView(src.Type) {
		do = "those of `" + src.Name + "` do"
	}
	return "for a slice that the caller comes to own, whose views borrow what " + do + ", write the clause without the `&`: `from " + src.Name + "`"
}

// nothingToLend returns the help that says what a function which lends returns where there is
// nothing that it could lend.
func (c *checker) nothingToLend(fn int32) string {
	f := c.info.Funcs[fn]
	result := c.info.Objects[f.Results[0]].Type
	held := c.info.Lent(f, result)
	name := c.typeName(held)
	if at := c.resultNode(fn, 0); at != 0 && held == result && !f.Lit {
		name = c.tree.Text(at)
	}
	switch {
	case held != result:
		return "where there is nothing to lend, return `none`"
	case c.info.LendsWindow(f, held):
		return "where there are no elements to lend, return `" + name + "{}`: that is a window of nothing"
	case f.Fails:
		return "where there is nothing to lend, return an error"
	}
	mark := pick(c.info.Types.Lends(f.Sig)&types.LendsSelf != 0, "&", "")
	return "where there is nothing to lend, return `none`, and declare the result as an optional: `" + name + "? from " + mark + c.info.Objects[c.info.Source(f)].Name + "`"
}

// windowAsPlace reports a window that is returned where the result is a type parameter: it
// stands for the place of a whole slice, which the caller may give another value.
func (c *checker) windowAsPlace(x operand, value int32, fn int32) {
	f := c.info.Funcs[fn]
	src := c.info.Objects[c.info.Source(f)]
	name := c.typeName(x.typ)
	c.report(diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is a window, and " + f.shown() + " returns the place that holds " + c.a(x.typ),
		Primary: diag.Label{Span: c.span(value), Text: "a window is a part of a slice, and no place holds it"},
		Related: c.declaredWithFrom(fn),
		Notes:   []string{"the result is declared with a type parameter, so it is the place of `" + src.Name + "` that holds a whole `" + name + "`, for every type that the parameter stands for: a caller that is lent it for writing may give it another value"},
		Help:    []string{"declare the result as a slice, `[]" + c.typeName(c.info.Types.Elem(x.typ)) + "`: such a result is a window"},
	})
}

// otherReturned reports a place that is returned and is no part of the parameter that the
// clause of the function names. other is the variable that it is a place of, or 0.
func (c *checker) otherReturned(value int32, fn int32, other int32) {
	f := c.info.Funcs[fn]
	src := c.info.Objects[c.info.Source(f)]
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is no place of `" + src.Name + "`, and " + f.shown() + " returns only what it lends from there",
		Primary: diag.Label{Span: c.span(value), Text: "this belongs to a value that no variable holds, which is gone when " + f.shown() + " returns"},
		Related: c.declaredWithFrom(fn),
		Notes:   []string{c.lentNote(fn)},
	}
	if c.behindRaw(value) != 0 {
		d.Primary.Text = "this is storage behind a raw pointer: nothing says that it is a place of `" + src.Name + "`"
		c.report(d)
		return
	}
	if other == 0 {
		c.report(d)
		return
	}
	o := c.info.Objects[other]
	o.Name = c.asWritten(other)
	at := c.viewAt(other)
	switch {
	case at != 0:
		d.Primary.Text = "`" + o.Name + "` belongs to " + f.shown() + ", and is gone when the function returns"
		if n := c.tree.Node(c.bare(value)); n.Kind != syntax.NodeIdent || c.info.Ref[c.bare(value)] != other {
			d.Primary.Text = "this is reached through `" + o.Name + "`, which belongs to " + f.shown() + " and is gone when the function returns"
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: "`" + o.Name + "` is given a value here that shows what another one holds as " + c.a(o.Type)})
		d.Notes = append(d.Notes, "to see a value as an interface type, as `&x.(I)` does, is to make a value of its own: the methods that were found, and what they are called on. It is no place of `"+src.Name+"`, and neither is what is reached through it")
		d.Help = c.viewedHelp(at, c.info.Source(f))
	case o.Func == -1:
		d.Primary.Text = "this is a place of the package variable `" + o.Name + "`"
		d.Help = []string{c.nothingToLend(fn), "a value that stands in where there is no other can be a field of `" + src.Name + "`, which is a place of it"}
	case o.Func != fn && f.Lit:
		// A variable that the literal captures.
		d.Primary.Text = "`" + o.Name + "` belongs to the function around the literal, and the clause of the literal does not name it"
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"})
		d.Help = []string{"to lend a place of `" + o.Name + "`, give the literal a parameter that `" + o.Name + "` is passed to, and name the parameter in the clause"}
	case o.Loop:
		d.Primary.Text = "this is lent to the body of the loop, and only while " + f.shown() + " runs"
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is what the function that the loop ranges over lends in each turn: nothing says that it is a place of `" + src.Name + "`"})
		d.Help = []string{"to lend an element, keep where it is, as its index, and return that place of `" + src.Name + "` after the loop"}
	case o.Param && o.Mode != types.ModeSink:
		d.Primary.Text = "this is a place of `" + o.Name + "`, which the caller lent only while " + f.shown() + " runs"
		d.Help = []string{"where every `return` gives a place of `" + o.Name + "`, name that in the clause: `from " + o.Name + "`", "to choose between places of two parameters, return what tells them apart, and let the caller choose"}
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "the " + c.what(other) + " `" + o.Name + "` is not what the clause names"})
		if root := c.rootOf(value); root != other {
			for _, b := range c.binds {
				if b.borrow == root && b.source == other && b.at != 0 {
					d.Related = append(d.Related, diag.Label{Span: c.span(b.at), Text: "`" + c.asWritten(root) + "` is given a place of `" + o.Name + "` here"})
					break
				}
			}
		}
	default:
		d.Primary.Text = "`" + o.Name + "` belongs to " + f.shown() + ", and is gone when the function returns"
		loop := false
		at, loop = c.copiedFrom(other, c.info.Source(f))
		switch {
		case at == 0 && o.Ident != 0:
			d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"})
			d.Help = []string{"to return values that the caller owns, remove the `from` clause"}
			if c.info.WindowOfViews(c.info.Objects[f.Results[0]].Type) {
				d.Help = []string{c.ownRows(src)}
			}
			if n := c.tree.Node(c.bare(value)); n.Kind == syntax.NodeIdent && !c.keyOfMap(other) {
				d.Help = []string{c.nothingToLend(fn), d.Help[0]}
			}
			if c.keyOfMap(other) {
				d.Primary.Text = "`" + o.Name + "` is a key of the map, which is copied into the variable"
				d.Notes = append(d.Notes, "the keys of a map are not lent: an entry is found by its key, so a key is never written where it is")
			}
		case at != 0:
			start := c.span(at).Start
			d.Primary.Text = "`" + o.Name + "` holds a copy, which belongs to " + f.shown() + " and is gone when the function returns"
			d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: pick(loop, "each "+pick(c.info.Types.Under(c.info.TypeOf[c.strip(at)]) == types.KindMap, "value", "element")+" is copied into `"+o.Name+"`", "the value is copied into `"+o.Name+"` here")})
			if to := c.tree.Node(c.info.Funcs[fn].Decl).C; c.mayChange(to, c.info.Objects[other].Name, o.Ident) {
				// With `&` the variable is the place, and what is written to it is written there.
				d.Help = []string{pick(loop, "to return the element itself, borrow the elements: `range &"+c.text(at)+"`", "to return the place itself, bind `"+o.Name+"` to it: `"+o.Name+" := &"+c.text(at)+"`") + ". The function also changes `" + o.Name + "`: with the `&` that would change the place, and another place is given with `" + o.Name + " = &...`"}
				break
			}
			d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: "&", Text: pick(loop, "to return the element itself, borrow the elements", "to return the place itself, bind `"+o.Name+"` to it with `&`")}}
		}
	}
	c.report(d)
}

// viewedHelp returns the way to lend what a view shows: ask the value that holds it for the
// type itself, or, where the view was made of a place, return that place. at is what the view
// was made of, and src what the clause names.
func (c *checker) viewedHelp(at int32, src int32) []string {
	name := c.info.Objects[src].Name
	asked := c.strip(at)
	for {
		n := c.tree.Node(asked)
		if n.Kind == syntax.NodeOr || n.Kind == syntax.NodeUnary && n.Op == syntax.And {
			asked = c.strip(n.A)
			continue
		}
		if n.Kind == syntax.NodeTypeAssert {
			if _, ok := c.startsAt(c.rootOf(n.A), src); ok {
				name = c.text(n.A)
			}
		} else if _, ok := c.startsAt(c.rootOf(asked), src); ok && !c.info.Types.IsDynamic(c.info.TypeOf[asked]) && c.info.TypeOf[asked] != types.Invalid {
			return []string{"to lend the place itself, declare the result `" + c.info.Types.String(c.info.TypeOf[asked]) + " from " + name + "` and return `" + c.text(asked) + "`"}
		}
		return []string{"to lend what `" + name + "` holds, ask `" + name + "` itself for a type that is no interface, as `&" + name + ".(T)` does, and return what that finds"}
	}
}

// keyOfMap reports whether a variable is given the keys of a map by a loop around the
// statement that is being checked.
func (c *checker) keyOfMap(obj int32) bool {
	for _, r := range c.ranging {
		if r.isMap && r.key != 0 && r.key == c.info.Objects[obj].Ident {
			return true
		}
	}
	return false
}

// copiedFrom returns the value that a local variable was declared with, where that is a
// place of the variable src whose value was copied, or 0. For the variable of a loop that is
// the slice or the map which the loop ranges over, and true is returned with it.
func (c *checker) copiedFrom(obj int32, src int32) (int32, bool) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	if o.Borrow || o.Window || o.Ident == 0 {
		return 0, false
	}
	if o.From == 0 {
		for i := len(c.ranging) - 1; i >= 0; i-- {
			r := c.ranging[i]
			held := T.Underlying(c.info.TypeOf[c.strip(r.over)])
			if r.fn != o.Func || r.root != o.Source || r.key == o.Ident || T.Elem(held) != o.Type {
				continue
			}
			if _, ok := c.startsAt(r.root, src); ok {
				return r.over, true
			}
		}
		return 0, false
	}
	if c.isBorrow(o.From) {
		return 0, false
	}
	at := c.strip(o.From)
	if n := c.tree.Node(at); n.Kind == syntax.NodeOr {
		at = c.strip(n.A)
	}
	if n := c.tree.Node(at); n.Kind == syntax.NodeIndex && T.Under(c.info.TypeOf[c.strip(n.A)]) == types.KindString {
		return 0, false // a byte of a string is no place
	}
	if _, ok := c.startsAt(c.rootOf(at), src); !ok {
		return 0, false
	}
	return o.From, false
}

// mayChange reports whether code below a node may change a variable of a name: assign it or
// a part of it, lend it to be written, or call a method on it that changes its receiver. It
// reads names and forms, so that code which is not checked yet counts too. ident is where the
// variable is declared.
func (c *checker) mayChange(node int32, name string, ident int32) bool {
	n := c.tree.Node(node)
	is := func(e int32) bool {
		for {
			e = c.strip(e)
			at := c.tree.Node(e)
			switch {
			case at.Kind == syntax.NodeSelector, at.Kind == syntax.NodeIndex, at.Kind == syntax.NodeSlice, at.Kind == syntax.NodeUnary && at.Op == syntax.Mul:
				e = at.A
			default:
				return at.Kind == syntax.NodeIdent && e != ident && c.tree.Name(e) == name
			}
		}
	}
	switch {
	case n.Kind == syntax.NodeAssign, n.Kind == syntax.NodeRange:
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			if is(c.tree.ListAt(n.A, i)) {
				return true
			}
		}
	case n.Kind == syntax.NodeIncDec, n.Kind == syntax.NodeUnary && n.Op == syntax.And:
		if is(n.A) {
			return true
		}
	case n.Kind == syntax.NodeCall:
		if sel := c.tree.Node(c.strip(n.A)); sel.Kind == syntax.NodeSelector && is(sel.A) {
			for _, f := range c.info.Funcs {
				if f.Method && f.Recv != 0 && f.Name == c.tree.Name(sel.B) && c.info.Objects[f.Recv].Mode == types.ModeInout {
					return true
				}
			}
		}
	}
	for _, child := range c.tree.Children(node) {
		if c.mayChange(child, name, ident) {
			return true
		}
	}
	return false
}

// ---- What a variable may be bound to

// mayLend reports whether a value is written as one that a call may lend: the call, or an
// `or` behind it.
func (c *checker) mayLend(node int32) bool {
	n := c.tree.Node(c.strip(node))
	if n.Kind == syntax.NodeOr {
		n = c.tree.Node(c.strip(n.A))
	}
	return n.Kind == syntax.NodeCall
}

// readsAnother checks `v = c.Get(k)` for a variable v that is bound to what a call lent,
// without `&`: it reads what this call lends from here on.
func (c *checker) readsAnother(l int32, r int32, obj int32) bool {
	T := &c.info.Types
	o := c.info.Objects[obj]
	name := "`" + o.Name + "`"
	c.lhs(l)
	x := c.expr(r)
	if x.mode == modeInvalid {
		return true
	}
	if c.captured(obj) {
		c.report(c.givenInside(l, obj))
		return true
	}
	if x.called == 0 || x.mode != modeVar || x.typ != o.Type {
		before := x
		c.assign(&x, o.Type, "variable "+name, o.Ident)
		if x.mode == modeInvalid {
			return true
		}
		c.readsNoValue(obj, before, r)
		return true
	}
	if T.Under(x.typ) == types.KindSlice || !c.rooted(x, r, false, "") || c.givenAfterCall(obj, r) {
		return true
	}
	c.binds = append(c.binds, bound{borrow: obj, source: x.root, at: r})
	return true
}

// readsNoValue reports a value of its own that is assigned to a variable which is bound to
// what a call lends: the variable owns nothing, and nothing is written through it.
func (c *checker) readsNoValue(obj int32, x operand, value int32) {
	o := c.info.Objects[obj]
	name, text := "`"+o.Name+"`", c.text(value)
	d := diag.Diagnostic{
		Code:    diag.OwnerOrWindow,
		Message: name + " reads a place that something else owns, and cannot be given `" + text + "`, a value of its own",
		Primary: diag.Label{Span: c.span(value), Text: "nothing would own this value"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is bound to a place here, since what it is declared from lends one"}},
		Notes:   []string{"a variable that is declared from a call which lends a place is bound to that place: it owns nothing, and with `=` it is given another place to read"},
		Help:    []string{"hold the value in a variable of its own: `var " + c.spare("other", "second", "another") + " " + c.typeName(o.Type) + " = " + text + "`"},
	}
	if x.mode == modeVar && x.root != 0 {
		at := c.span(value).Start
		d.Message = name + " reads a place that something else owns, and `" + text + "` would be moved into it"
		d.Primary.Text = "without `&` this is a value, and nothing would own it"
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to read `" + text + "` through " + name + " from here on, borrow it"}}
	}
	c.report(d)
}

// lentByTemporary reports a call that lends a place of a value which no variable holds,
// where a variable is to be bound to it: the value is gone when the statement ends.
func (c *checker) lentByTemporary(value int32, root int32) {
	call := c.info.Objects[root].call
	from := c.lentFrom(call)
	d := diag.Diagnostic{
		Code:    diag.BorrowOutlives,
		Message: "`" + c.text(call) + "` lends a place of a value that no variable holds, and a variable cannot be bound to it",
		Primary: diag.Label{Span: c.span(call), Text: "what the call lends is gone when the statement ends"},
		Related: c.whoLends(call).related,
		Notes:   []string{"a value that no variable holds lives until the end of its statement: what is lent of it can be used in that statement, and not kept in a variable"},
	}
	f := c.info.Funcs[c.info.Calls[call].Func]
	src := c.info.Objects[c.info.Source(f)]
	T := &c.info.Types
	written := types.Invalid
	if from != 0 {
		written = c.info.TypeOf[c.strip(from)]
	}
	switch kind := T.Under(src.Type); {
	case from != 0 && c.listedOn(c.info.Calls[call].Func):
		d.Primary = diag.Label{Span: c.span(from), Text: "this value has no name: it is dropped when the statement ends"}
		d.Help = []string{"give the value a name first, and call the method on that: `value := " + c.text(from) + "`"}
	case from == 0 && T.Variadic(f.Sig) && c.info.Source(f) == f.Params[len(f.Params)-1]:
		at := call
		if list := c.tree.Node(call).B; c.tree.ListLen(list) >= len(f.Params) {
			at = c.tree.ListAt(list, len(f.Params)-1)
		}
		d.Primary = diag.Label{Span: c.span(at), Text: "the values passed for `" + src.Name + "` are put in a slice made for the call: it has no name, and is dropped when the statement ends"}
		d.Help = []string{"put the values in a slice of the type `" + T.String(src.Type) + "` that has a name, and spread that over the parameter: what the call lends is then a place of that slice"}
	case from != 0 && written != types.Invalid && written != src.Type && (kind == types.KindInterface || kind == types.KindOptional):
		as := "`" + T.String(src.Type) + "`"
		d.Primary = diag.Label{Span: c.span(from), Text: "`" + c.text(from) + "` is made " + c.a(src.Type) + " for the call: that value has no name, and is dropped when the statement ends"}
		d.Help = []string{"hold the value in a variable of the type " + as + " first, and call the function with that variable"}
	case from != 0:
		d.Primary = diag.Label{Span: c.span(from), Text: "this value has no name: it is dropped when the statement ends"}
		d.Help = []string{"give the value a name first, and call the function with that: `items := " + c.text(from) + "`"}
	}
	c.report(d)
}

// lentFrom returns the argument, or the receiver, of a call that the call lends a place of,
// or 0 where the call does not write it as one argument.
func (c *checker) lentFrom(call int32) int32 {
	n := c.tree.Node(call)
	f := c.info.Funcs[c.info.Calls[call].Func]
	src := c.info.Source(f)
	if src == f.Recv {
		if sel := c.tree.Node(c.strip(n.A)); sel.Kind == syntax.NodeSelector {
			return sel.A
		}
		return 0
	}
	for i, p := range f.Params {
		if p == src && i < c.tree.ListLen(n.B) && !(c.info.Types.Variadic(f.Sig) && i == len(f.Params)-1 && n.Flag&syntax.FlagVariadic == 0) {
			return c.tree.ListAt(n.B, i)
		}
	}
	return 0
}

// frozenCall reports a write to what a call lends for reading.
func (c *checker) frozenCall(node int32, root int32, action string) {
	call := c.info.Objects[root].call
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but what `" + c.text(call) + "` returns is lent for reading",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what the call only lets the caller read"},
	}
	c.callReads(&d, call)
	c.report(d)
}

// lentGrown returns the help for `append` with a window that a call lends: the slice grows
// in a function that has the value which owns it. root is what the window starts at.
func (c *checker) lentGrown(root int32) []string {
	for steps := 0; root != 0 && steps < len(c.info.Objects); steps++ {
		o := c.info.Objects[root]
		if o.call != 0 {
			f := c.info.Funcs[c.info.Calls[o.call].Func]
			src := c.info.Objects[c.info.Source(f)]
			if by := c.whoLends(o.call); by.value != types.Invalid {
				return []string{"to grow the slice itself, append to it where it is, as a place of " + by.source + ": what " + by.name + " returns is a window, which may be a part of a slice"}
			} else if by.listed {
				return []string{"to grow the slice itself, append to it in a method of the type that has it: what " + by.name + " returns is a window, which may be a part of a slice"}
			}
			return []string{"to grow the slice itself, append to it in a function that takes `" + src.Name + " inout " + c.typeName(src.Type) + "`, where the slice is a place of `" + src.Name + "`: what " + f.shown() + " returns is a window, which may be a part of a slice"}
		}
		if !o.Borrow && !o.Window {
			break
		}
		root = o.Source
	}
	return []string{}
}

// callReads gives a message the words of a call that lends for reading: where the function
// is declared so, and how it would lend for writing.
func (c *checker) callReads(d *diag.Diagnostic, call int32) {
	fi := c.info.Calls[call].Func
	f := c.info.Funcs[fi]
	src := c.info.Objects[c.info.Source(f)]
	by := c.whoLends(call)
	d.Related = append(d.Related, by.related...)
	if c.info.Types.HoldsBorrow(src.Type) {
		d.Notes = append(d.Notes, viewReads(by))
		return
	}
	d.Notes = append(d.Notes, "the result of a function with a `from` clause can be written through where the function takes the parameter that the clause names with `inout`: "+c.takesToRead(by))
	if by.value != types.Invalid {
		d.Help = append(d.Help, "to write through what the call returns, give "+by.name+" a function that takes the parameter with `inout`, and a type that says so")
		return
	}
	if other, does := c.twin(call, true); other != "" {
		d.Help = append(d.Help, "to write through what the call returns, call `"+other+"` in place of "+f.shown()+": it "+does+", and takes the receiver with `inout`")
	} else if how := c.toWrite(call); how != "" {
		d.Help = append(d.Help, "to write through what the call returns, "+how)
	}
}

// takesToRead says of a function that it only reads what it lends a place of.
func (c *checker) takesToRead(by lendsBy) string {
	if by.value != types.Invalid {
		return by.name + " is of the type `" + c.typeName(by.value) + "`, which takes it in the default mode, for reading"
	}
	if by.listed {
		return by.name + " is listed without a mode, so " + by.source + " is lent to it for reading"
	}
	return by.name + " takes " + by.source + " in the default mode, which lends it for reading"
}

// viewReads is the note for a write through what a call lends of a view.
func viewReads(by lendsBy) string {
	mode := by.source
	if by.value != types.Invalid {
		mode = "the parameter"
	}
	return by.source + " is a view, and what a function lends of a view is lent for reading, whatever the mode of " + mode + " is: a view reads what it refers to"
}

// readCall returns the call that lends for reading what a variable stands for, or 0. The
// variable is the object of the call, or a borrow of what it lends, however often.
func (c *checker) readCall(root int32) int32 {
	for steps := 0; root != 0 && steps < len(c.info.Objects); steps++ {
		o := c.info.Objects[root]
		if o.call != 0 {
			if o.ReadOnly {
				return o.call
			}
			return 0
		}
		if !o.Borrow && !o.Window {
			return 0
		}
		root = o.Source
	}
	return 0
}

// boundToRead words the message about a write through a variable that is bound, without
// `&`, to what a call lends.
func (c *checker) boundToRead(d *diag.Diagnostic, o Object) {
	d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is bound to what the call lends without `&`, which is to read it"}}
	d.Notes = []string{"a function with a `from` clause lends a place that stays where it is. A variable that is declared from the call reads that place, and one that is declared with `&` before the call can be written through: the `&` shows that the write reaches another value"}
	if o.Source != 0 && c.info.Objects[o.Source].call != 0 && c.locked(o.Source) {
		fi := c.info.Calls[c.info.Objects[o.Source].call].Func
		f := c.info.Funcs[fi]
		src := c.info.Objects[c.info.Source(f)]
		by := c.whoLends(c.info.Objects[o.Source].call)
		d.Related = append(d.Related, by.related...)
		if c.info.Types.HoldsBorrow(src.Type) {
			d.Notes = []string{viewReads(by)}
			return
		}
		d.Notes = []string{"the result of a function with a `from` clause can be written through where the function takes the parameter that the clause names with `inout`: " + c.takesToRead(by)}
		if by.value != types.Invalid {
			d.Help = []string{"to write through `" + o.Name + "`, give " + by.name + " a function that takes the parameter with `inout`, and a type that says so; then bind `" + o.Name + "` with `&` in front of the call"}
			return
		}
		if other, does := c.twin(c.info.Objects[o.Source].call, true); other != "" {
			d.Help = []string{"to write through `" + o.Name + "`, call `" + other + "` in place of " + f.shown() + ", and bind `" + o.Name + "` with `&` in front of the call: `" + other + "` " + does + ", and takes the receiver with `inout`"}
		} else if how := c.toWrite(c.info.Objects[o.Source].call); how != "" {
			d.Help = []string{"to write through `" + o.Name + "`, " + how + ", and bind `" + o.Name + "` with `&` in front of the call"}
		}
		return
	}
	if o.From != 0 {
		at := c.span(o.From).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to write through `" + o.Name + "`, bind it with `&`"}}
	}
}

// lentOrValue reports the block of an `or` that ends in a value, behind a call that lends a
// place: the place and the value of the block are not one kind of thing.
func (c *checker) lentOrValue(node int32, x operand) {
	n := c.tree.Node(node)
	text := c.text(n.A)
	held := c.info.Objects[x.root].Type
	d := diag.Diagnostic{
		Code:    diag.LentNotOpened,
		Message: "the block of this `or` cannot give a value to use instead of what `" + text + "` lends",
		Primary: diag.Label{Span: c.span(n.C), Text: "nothing would own the value of this block"},
		Related: []diag.Label{{Span: c.span(n.A), Text: "this lends " + c.a(held) + " that stays where it is"}},
		Notes:   []string{c.moves(held) + ", so what is lent is used where it is, and no copy of it is made. Without it, the block has to leave: with `return`, `break`, `continue` or a call of `panic`"},
		Help:    []string{"to go on with another value where there is none, test for it: `if v := " + text + " { ... } else { ... }`"},
	}
	if c.cloneable(held) {
		d.Help = append(d.Help, "or keep a value of its own in both ways: `var v "+c.typeName(held)+" = ...`, and `if found := "+text+" { v = clone(found) }`")
	}
	c.report(d)
}
