package check

import (
	"strconv"
	"strings"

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
	for i := range f.Results {
		if info.LendsAt(f, i) {
			return true
		}
	}
	return false
}

// LendsAt reports whether result i of a function is a place that it lends its caller. Among
// several results one that is copied is a value, as is a view.
func (info *Info) LendsAt(f Func, i int) bool {
	src := info.Source(info.Returning(f, i))
	if src == 0 || info.Objects[src].Mode == types.ModeSink {
		return false
	}
	if len(f.Results) > 1 {
		_, place := info.Types.PlaceAt(f.Sig, i)
		return place
	}
	result := info.Objects[f.Results[0]].Type
	if result != types.Invalid && info.Types.HoldsBorrow(result) {
		// A view is a value, which holds what it borrows, and a slice of views may be a
		// window of others.
		return info.Types.SelfNamed(f.Sig) && info.WindowOfViews(result)
	}
	return info.Types.Lends(f.Sig, 0) != 0 || info.Types.Under(result) != types.KindFunc
}

// Lent returns the type of the place that a function which lends hands out, where result is
// what the function is declared to return: for `Entry? from c` that is `Entry`.
func (info *Info) Lent(f Func, result types.Type) types.Type {
	if info.Types.Lends(f.Sig, 0)&types.LendsMaybe != 0 {
		return info.Types.Elem(info.Types.Underlying(result))
	}
	return result
}

// LendsWindow reports whether what a function lends as its result i is a window: it is declared
// to return a slice as such. A type parameter stands for the place itself, also for one of a
// slice.
func (info *Info) LendsWindow(f Func, i int, lent types.Type) bool {
	return info.Types.Under(lent) == types.KindSlice && info.Types.Lends(f.Sig, i)&types.LendsWhole == 0
}

// LendsHandle reports whether what a function lends as its result i is the handle of a map: it is declared to
// return a map as such, and lends it to be read.
func (info *Info) LendsHandle(f Func, i int, lent types.Type) bool {
	return info.Types.Under(lent) == types.KindMap && info.Types.LendsBits(lent, info.Types.Lends(f.Sig, i), info.LendsToWrite(f, i))
}

// placeOfCall makes the operand of a call that lends its caller a place. x is the value that
// the call would have without the clause, with what it borrows from in lenders. opened is
// set where the form around the call takes a borrow out of an optional or a result.
func (c *checker) placeOfCall(node int32, x operand, opened bool) operand {
	T := &c.info.Types
	f := c.info.Funcs[c.info.Calls[node].Func]
	held := x.typ
	if f.Fails {
		held = T.Value(held)
	}
	held = c.info.Lent(f, held)
	place := c.partLent(node, node, held, 0, x.lenders)
	switch {
	case !f.Fails && T.Lends(f.Sig, 0)&types.LendsMaybe == 0:
		return place
	case opened:
		c.info.Aux[node] = CallOpened
		place.typ, place.window, place.ro = x.typ, false, false
		return place
	case T.IsCopy(held):
		// The value is copied out of the place, and what the call yields holds the copy.
		if !c.info.Objects[place.root].rootless {
			c.copiedPlace[node] = true
		}
		return operand{mode: modeValue, typ: x.typ, node: node}
	}
	c.notOpened(node, x.typ, held, x.lenders)
	return invalid()
}

// partLent makes the operand of a place that a call lends, for the node that stands for it:
// the call, or one part of what it returns, which is its result i. lenders are what the place may be a part of.
func (c *checker) partLent(call int32, node int32, held types.Type, i int, lenders []lender) operand {
	f := c.info.Funcs[c.info.Calls[call].Func]
	window := c.info.LendsWindow(f, i, held)
	o := Object{Kind: ObjVar, Name: c.text(call), Type: held, Func: c.fn, Window: window, Borrow: !window, Handle: c.info.LendsHandle(f, i, held), From: node, Used: true, call: call, state: resolved}
	// What the place may be a part of: variables, and what the views in others borrow.
	roots, behind := []int32{}, []int32{}
	for _, from := range lenders {
		o.ReadOnly = o.ReadOnly || !from.write
		switch {
		case from.arg != 0 && c.behindRaw(from.arg) != 0:
			// Storage behind a raw pointer: when it ends is for the program to know.
			o.raw = true
		case from.behind:
			// What a view borrows is a place of something else, and goes on where the view
			// has no name.
			o.behind = true
			if !from.temp {
				behind = append(behind, from.root)
			}
		case from.temp:
			o.rootless = true
		default:
			roots = append(roots, from.root)
		}
	}
	// Where a view and another value are both named, the ownership checker follows the first.
	if o.behind = o.behind && len(roots) == 0 && !o.rootless; o.behind {
		roots = behind
	}
	if !o.rootless && len(roots) > 0 {
		o.Source = roots[0]
	}
	obj := c.add(o)
	for i := 1; i < len(roots) && !o.rootless; i++ {
		c.binds = append(c.binds, bound{borrow: obj, source: roots[i]})
	}
	c.info.Implicit[node] = obj
	return operand{mode: modeVar, typ: held, node: node, root: obj, window: window, ro: window && o.ReadOnly, reach: reachInside, called: node}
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
	case syntax.NodePart:
		return c.info.Implicit[node]
	case syntax.NodeSelector:
		if obj := c.info.Implicit[node]; obj != 0 && c.info.Objects[obj].field == node {
			return obj
		}
	case syntax.NodeOr:
		if obj := c.info.Found[node]; obj != 0 && c.info.Aux[node] == int32(OrPlace) {
			return obj
		}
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
	several bool       // the clause names several values, one of which the place is a part of
}

// resultLent returns which result of its call a place is, of the object that stands for the place.
func (c *checker) resultLent(o Object) int {
	if n := c.tree.Node(o.From); o.From != 0 && n.Kind == syntax.NodePart {
		return int(n.B)
	}
	return 0
}

// lentUnderClause returns the function that a call which lends a place calls, as the result nth of
// it is seen.
func (c *checker) lentUnderClause(call int32, nth int) Func {
	return c.info.Returning(c.info.Funcs[c.info.Calls[call].Func], nth)
}

// whoLends returns the words for the function that a call calls which lends a place as its result
// nth.
func (c *checker) whoLends(call int32, nth int) lendsBy {
	made := c.info.Calls[call]
	f := c.lentUnderClause(call, nth)
	if callee := c.strip(c.tree.Node(call).A); made.Kind == CallValue && c.tree.Node(callee).Kind != syntax.NodeFuncLit {
		by := lendsBy{name: "`" + c.text(callee) + "`", source: "what is passed to it", related: []diag.Label{}, value: c.info.TypeOf[callee]}
		args, all := []string{}, true
		for _, from := range c.givenTo(call, f) {
			all = all && from != 0
			if from != 0 {
				args = append(args, "`"+c.text(c.placeOf(from))+"`")
			}
		}
		if all {
			by.source, by.several = list(args), len(args) > 1
		}
		return by
	}
	by := lendsBy{name: f.shown(), source: c.lentOf(f), related: c.declaredWithFrom(made.Func, nth), several: len(c.info.SourceVars(f)) > 1}
	if c.listedOn(f) {
		by.source, by.listed = "the value that it is called on", true
	}
	return by
}

// toWrite says how the function that a call goes to would lend its caller the same place to be
// written, or nothing where that is not for the program to change.
func (c *checker) toWrite(call int32, nth int) string {
	f := c.lentUnderClause(call, nth)
	switch {
	case c.foreign(f.Object):
		return ""
	case c.listedOn(f):
		return "list the method as `inout " + c.info.Types.Listed(f.Name, f.Sig) + "` in the interface"
	}
	reads := []string{}
	for _, src := range c.info.SourceVars(f) {
		if c.info.Objects[src].Mode != types.ModeInout {
			reads = append(reads, "the "+c.what(src)+" `"+c.info.Objects[src].Name+"`")
		}
	}
	return "declare " + list(reads) + " of " + f.shown() + " in the mode `inout`"
}

// lentWindowGiven reports an assignment that gives the window which a call lends another
// slice. l is the left side of it, node the call or the `or` around one.
func (c *checker) lentWindowGiven(l int32, node int32) {
	lent := c.info.Objects[c.lentAt(node)]
	call, nth := lent.call, c.resultLent(lent)
	src := c.info.Objects[c.info.Source(c.lentUnderClause(call, nth))]
	by := c.whoLends(call, nth)
	owner := "assign the place that owns it, in a function that takes `" + src.Name + " inout " + c.typeName(src.Type) + "`"
	if by.several {
		owner = "assign the place that owns it"
	} else if by.value != types.Invalid {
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
	by := c.whoLends(call, 0)
	text, held := c.text(node), "`"+c.typeName(c.info.Lent(f, result))+"`"
	nothing := "nothing"
	if f.Fails {
		nothing = "gives an error"
	}
	unwrap, writes := "unwrap it", text
	if !c.info.LendsToWrite(f, 0) {
		if other, _ := c.twin(call, true); other != "" {
			// `(a.Get(k) or { return }) = v` would be refused in turn.
			sel, whole := c.span(c.tree.Node(c.strip(c.tree.Node(call).A)).B), c.span(call)
			unwrap = "call `" + other + "` and unwrap what it lends"
			writes = c.tree.File.Slice(source.Span{Start: whole.Start, End: sel.Start}) + other + c.tree.File.Slice(source.Span{Start: sel.End, End: whole.End})
		}
	}
	help := c.startedHelp(call, node)
	help = append(help, "to give the value that is there another one, "+unwrap+": `("+writes+" or { return }) = ...`, with a block that leaves")
	if by.listed && !c.foreign(f.Object) {
		help = append(help, "to fill a place that is empty, let the interface list a method that sets it, as `inout Set"+f.Name+"(v "+c.typeName(c.info.Lent(f, result))+")`")
	} else if by.value == types.Invalid && !by.listed && !by.several && !c.foreign(f.Object) {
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
// of the call, the `nil` it is compared with, the list of names that are given its value, or the `go`.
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
	askGo                 // `go c.Get(k)`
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

// viewsAmong labels the results that borrow of a function whose signature has no clause for them: views, and what
// holds views. held is the tuple of what it returns.
func (c *checker) viewsAmong(fi int32, held types.Type) []diag.Label {
	labels := []diag.Label{}
	decl := c.declOf(fi)
	if decl == 0 {
		return labels
	}
	sig, i := c.tree.Node(c.tree.Node(decl).B), 0
	for k := 0; k < c.tree.ListLen(sig.B); k++ {
		group := c.tree.Node(c.tree.ListAt(sig.B, k))
		if t := c.info.Types.At(held, i); c.info.Types.HoldsBorrow(t) {
			is := pick(c.info.Types.IsView(t), "is a view, which borrows", "holds views, which borrow")
			labels = append(labels, diag.Label{Span: c.span(group.B), Text: "`" + c.typeName(t) + "` " + is + " from what " + c.info.Funcs[fi].shown() + " is given"})
		}
		i += max(c.tree.ListLen(group.A), 1)
	}
	return labels
}

// notOpened reports a call that lends a place or nothing, where the form around it does not
// say what happens when there is none. lenders is empty where no clause says what the call lends from, or where the
// argument was wrong.
func (c *checker) notOpened(node int32, typ types.Type, held types.Type, lenders []lender) {
	fn, kept := c.info.Calls[node].Func, true
	if len(lenders) > 0 {
		fn = lenders[0].fn - 1
	}
	asked := c.askedHow[node]
	several := c.info.Types.Kind(held) == types.KindTuple
	if !several && asked.how == askTwo && c.tree.ListLen(asked.at) == 2 {
		d := c.oneWithNone(node, typ, asked.at)
		d.Primary.Text = "this lends one `" + c.typeName(held) + "`, " + pick(c.info.Types.Under(typ) == types.KindResult, "or gives an error", "which may be absent")
		d.Related = append(d.Related, c.declaredWithFrom(fn, -1)...)
		c.report(d)
		return
	}
	if asked.how == askGo && c.tree.Node(asked.at).Kind == syntax.NodeGoValue {
		c.lentToBringBack(asked.at, typ, held)
		return
	}
	text := c.text(node)
	in := []string{}
	for _, from := range lenders {
		if from.temp {
			kept = false
			in = append(in, "a value that no variable holds")
		} else {
			in = append(in, "`"+c.text(from.arg)+"`")
		}
	}
	of := choice(in)
	if several {
		count := c.info.Types.Count(held)
		names := c.namesFor(count)
		d := diag.Diagnostic{
			Code:    diag.LentNotOpened,
			Message: "`" + text + "` returns " + strconv.Itoa(count) + " values that borrow from " + of + ", or an error",
			Primary: diag.Label{Span: c.span(node), Text: "this has to be unwrapped here, where the call is"},
			Related: c.declaredWithFrom(fn, -1),
			Notes:   []string{"values that borrow are no result of their own: they are not stored together or passed on, and only a function that says `from` itself returns them"},
			Help: []string{
				"say what happens without them: `" + names + " := " + text + " or { ... }`",
				"or run one block when they are there and another for the error: `if " + names + " := " + text + " { ... } else { ... }`",
			},
		}
		if len(lenders) == 0 {
			d.Message = "`" + text + "` returns " + strconv.Itoa(count) + " values with a borrow among them, or an error"
			d.Notes = []string{"values that borrow are not stored together: each is given a name here, where the call is, and only a `return` hands all of them on as they are"}
			d.Related = append(d.Related, c.viewsAmong(fn, held)...)
		}
		if asked.how == askGo {
			d.Help = []string{"start a function literal that says what happens: `go func() { if " + names + " := " + text + " { ... } else { ... } }()`"}
		}
		c.report(d)
		return
	}
	borrow, writing := text, ""
	if c.info.LendsToWrite(c.info.Funcs[fn], 0) {
		borrow, writing = "&"+text, "; with the `&`, what is there can be written through `v`"
	}
	d := diag.Diagnostic{
		Code:    diag.LentNotOpened,
		Message: "`" + text + "` lends " + c.a(held) + " that stays in " + of + ", and it " + c.lost(typ),
		Primary: diag.Label{Span: c.span(node), Text: "this has to be unwrapped here, where the call is"},
		Related: c.declaredWithFrom(fn, -1),
		Notes:   []string{"a borrow that may be absent is no value of its own: it is not stored or passed on, and only a function that says `from` itself returns it", c.moves(held) + ", so no copy of it is made either"},
		Help: []string{
			"say what happens without it: `" + text + " or { ... }`",
			"or run a block only when it is there: `if v := " + borrow + " { ... }`" + writing,
		},
	}
	if c.info.Types.Under(typ) == types.KindResult {
		d.Help[1] = "or run one block when it is there and another for the error: `if v := " + borrow + " { ... } else { ... }`" + writing
	} else if asked.how == askWhether || asked.how == askNot || asked.how == askNil {
		d.Primary.Text = "this has to be unwrapped here, or compared with `none`"
		d.Notes = []string{d.Notes[0]}
		d.Help = []string{"to use what is there, run a block only when it is: `if v := " + borrow + " { ... }`" + writing}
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
	if asked.how == askGo {
		d.Help = []string{"start a function literal that says what happens: `go func() { if v := " + text + " { ... } }()`"}
	}
	if asked.how == askClone {
		d.Help[0] = "to keep a copy of it, unwrap it first: `clone(" + text + " or { return })`"
	}
	if c.returned == node && c.fn >= 0 && c.results(c.fn).typ == typ {
		if name, by := c.takenOutBy(c.info.Implicit[node]); name != "" {
			d.Help = append(d.Help, "to take the value out and return it, call `"+name+"` in place of `"+by+"`")
		}
		x := operand{mode: modeVar, typ: held, node: node, root: c.info.Implicit[node], window: c.info.LendsWindow(c.info.Funcs[fn], 0, held)}
		if fixes := c.placeClause(node, x); kept && len(fixes) > 0 {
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
	f := c.returnsAs(fn)
	named := c.info.SourceVars(f)
	result := c.info.Objects[f.Results[c.nth]].Type
	whole := c.results(fn)
	if result == types.Invalid || whole.mode == modeInvalid {
		x := c.expr(value)
		if x.mode != modeNone {
			c.discard(&x)
		}
		return
	}
	held, maybe := c.info.Lent(f, result), T.Lends(f.Sig, c.nth)&types.LendsMaybe != 0
	context := "the result of " + f.shown()
	to := whole.typ
	if len(f.Results) > 1 {
		context, to = "result "+strconv.Itoa(c.nth+1)+" of "+f.shown(), result
	}
	c.expects(value, result, context)
	inner := c.strip(value)
	if n := c.tree.Node(inner); n.Kind == syntax.NodeUnary && n.Op == syntax.And && c.tree.Node(c.strip(n.A)).Kind != syntax.NodeCompositeLit {
		at := c.ampSpan(n.A)
		c.report(diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`return` takes no `&` in " + f.shown() + ", which lends a place",
			Primary: diag.Label{Span: source.Span{Start: at.Start, End: at.Start + 1}, Text: "the signature says already that the result is a borrow"},
			Related: c.declaredWithFrom(fn, c.nth),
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
	c.unwrapsUnder(inner) // and so is what an `or` on the way to the place finds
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
	fits := x.mode != modeNone && !T.IsUntyped(x.typ) && (x.typ == held || c.info.LendsWindow(f, c.nth, held) && T.AssignableTo(x.typ, held))
	if maybe && !fits && x.mode == modeVar && T.Under(x.typ) == types.KindOptional && T.Elem(T.Underlying(x.typ)) == held {
		// A place that holds an optional, an entry of a map, or what another call lends.
		fits = true
	}
	if f.Fails && !fits && x.called != 0 && x.typ == to {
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
	if !fits && x.mode == modeVar && x.root != 0 && T.Points(x.typ) && T.Elem(T.Underlying(x.typ)) == held {
		shared := T.IsShared(x.typ)
		at := c.span(value).Start
		d := diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(value) + "` is of type `" + c.typeName(x.typ) + "`, but " + f.shown() + " lends " + c.a(held),
			Primary: diag.Label{Span: c.span(value), Text: pick(shared, "this is one of the owners, and not the value that they share", "this is the pointer, and not what it owns")},
			Related: c.declaredWithFrom(fn, c.nth),
		}
		if or := c.tree.Node(c.strip(value)); or.Kind == syntax.NodeOr {
			// `*` binds closer than `or`, and what is unwrapped has no name.
			d.Help = []string{"to lend what " + pick(shared, "is shared", "the pointer owns") + ", borrow it in a variable, `v := &" + c.text(c.strip(or.A)) + " or { ... }`, and return `*v`"}
		} else {
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "*", Text: "to lend what " + pick(shared, "is shared", "the pointer owns") + ", name that"}}
		}
		c.report(d)
		return
	}
	if !fits {
		// `none`, an error, or a value of another type.
		if x.mode != modeNone && c.way(x, result).state == wayFound {
			if _, ok := c.startsAt(x.root, named...); ok && (x.mode == modeVar || x.place) && !T.IsUntyped(x.typ) {
				c.wrappedReturned(x, value, fn)
				return
			}
			c.ownReturned(x, value, fn)
			return
		}
		before := x
		c.returning, c.placeWanted = inner, true
		c.assign(&x, to, context, c.resultNode(fn, c.nth))
		c.returning, c.placeWanted = outer, false
		if x.mode == modeInvalid || before.mode == modeNone {
			return
		}
		c.noWindow(x, "returned")
		c.given(before, &x, "returned")
		return
	}
	window := c.info.LendsWindow(f, c.nth, held)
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
	if made, as, seen := c.seenOnWay(value); seen {
		c.viewLent(made, as, fn)
		return
	}
	raw := x.root == 0 && (c.behindRaw(value) != 0 || c.rawWindow(value))
	if other, ok := c.startsAt(x.root, named...); !ok && !raw {
		c.otherReturned(value, fn, other)
		return
	}
	if raw {
		// Storage behind a raw pointer, which is reached in an `unsafe` block: that it is part
		// of what the clause names is for the program to know.
		return
	}
	c.places = append(c.places, placeReturned{value: value, fn: fn, nth: c.nth, root: x.root, typ: x.typ})
	if c.info.LendsToWrite(f, c.nth) {
		// The caller may write through what it is lent.
		if c.sealed(x.root, value) {
			c.readingLent(value, x, f)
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
	nth   int // which of the results the place is
	root  int32
	typ   types.Type
}

// placesReturned asks once more, when every function has been checked, whether each place
// that is returned is one of a parameter which the clause names: a borrow may be given
// another place after the `return`, and be returned in the next turn of a loop.
func (c *checker) placesReturned() {
	for _, p := range c.places {
		if c.info.Types.Lends(c.info.Funcs[p.fn].Sig, p.nth)&types.LendsWhole != 0 && c.handleOf(p.value, p.root) {
			c.from(p.value)
			c.nth = p.nth
			c.windowAsPlace(operand{typ: p.typ}, p.value, p.fn)
			c.nth = 0
			continue
		}
		if other, ok := c.startsAt(p.root, c.info.SourceVars(c.info.Returning(c.info.Funcs[p.fn], p.nth))...); !ok {
			c.from(p.value)
			c.nth = p.nth
			c.otherReturned(p.value, p.fn, other)
			c.nth = 0
		}
	}
}

// handleOf reports whether what is written at a node is the handle of a map that root has, and no place that holds
// the map: what a call lends so, a variable that is given that, or a field of a view.
func (c *checker) handleOf(node int32, root int32) bool {
	T := &c.info.Types
	if root == 0 || T.Under(c.info.Objects[root].Type) != types.KindMap {
		return false
	}
	node = c.strip(node)
	for n := c.tree.Node(node); n.Kind == syntax.NodeCall && c.info.Calls[node].Kind == CallConversion && c.tree.ListLen(n.B) == 1; n = c.tree.Node(node) {
		node = c.strip(c.tree.ListAt(n.B, 0))
	}
	o := c.info.Objects[root]
	if o.field != 0 {
		f, ok := c.borrowingField(node)
		return ok && o.field == node && T.LentBits(f)
	}
	return o.Handle && (c.tree.Node(node).Kind == syntax.NodeIdent || c.strip(o.From) == node)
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
	// inferred is set where the function returns a view beside this value: the clause that the
	// signature leaves out speaks of the view alone.
	inferred := c.clauseInferred(c.fn)
	sig := c.tree.Node(c.tree.Node(f.Decl).B)
	own := c.declOf(c.fn) != 0 && c.ownClauses(sig, c.nth)
	if !c.takesClause(c.fn) && !inferred && !own || c.nth >= len(f.Results) {
		return none
	}
	beside := []int32{}
	for i, other := range f.Results {
		o := c.info.Objects[other]
		if i != c.nth && (o.Type == types.Invalid || o.Name != "") {
			return none
		}
		if i != c.nth && !own && !T.IsCopy(o.Type) {
			// The clause would speak of this one as well.
			value := c.besideReturned(i)
			if value == 0 {
				return none
			}
			beside = append(beside, value)
		}
	}
	r := c.info.Objects[f.Results[c.nth]]
	if r.Type == types.Invalid || r.Name != "" {
		return none
	}
	held, how := r.Type, T.LendingOf(r.Type, false, false) // among others too: they are copied
	maybe := how&types.LendsMaybe != 0
	if maybe {
		held = T.Elem(T.Underlying(held))
	}
	window := T.Under(held) == types.KindSlice && how&types.LendsWhole == 0
	switch {
	case T.HoldsBorrow(held), T.Under(held) == types.KindFunc, maybe && (f.Fails || len(f.Results) > 1), x.mode == modeMapEntry && !maybe, x.window && !window:
		return none
	case x.typ == held, window && T.AssignableTo(x.typ, held), maybe && x.typ == r.Type:
	default:
		return none
	}
	params := c.lentParams(x, node)
	if len(params) == 0 {
		return none
	}
	if decl := c.declOf(c.fn); decl != 0 {
		// The other `return` statements have a part in the clause as well.
		params = c.inOrder(c.returnedOf(c.tree.Node(decl).C, c.mayName(c.fn), params))
	}
	ways, _ := c.lentWays(x.root)
	names, called, along := []string{}, []string{}, true
	for _, p := range params {
		along = along && !(inferred && !c.info.Names(f, p))
		for _, value := range beside {
			along = along && c.startsIn(value, p)
		}
		// What a view owns goes with the view, and what it borrows does not.
		view := T.HoldsBorrow(c.info.Objects[p].Type) && !ways[p]
		names = append(names, pick(view, "&", "")+c.info.Objects[p].Name)
		called = append(called, "`"+c.info.Objects[p].Name+"`")
	}
	what, stays := c.a(held), "that stays in"
	if window {
		what, stays = "elements", "that stay in"
	}
	if ways[params[0]] && T.HoldsBorrow(c.info.Objects[params[0]].Type) {
		stays = "that " + choice(called) + pick(len(called) > 1, " borrow", " borrows")
	} else {
		stays += " " + choice(called)
	}
	text := "to lend the caller " + what + " " + stays + ", say so in the signature"
	if own {
		from := []string{}
		for i := range f.Results {
			from = append(from, pick(i == c.nth, inList(names), ""))
		}
		return []diag.Fix{c.clausesBehind(sig, from, text)}
	}
	if !along {
		return c.clauseForEach(sig, names, text)
	}
	return []diag.Fix{c.clauseAdded(f.Decl, inList(names), text)}
}

// clauseForEach returns the fix of placeClause for a function whose other results borrow from
// something else, or are the caller's own: a clause behind each result that borrows. names is what
// the result that is looked at borrows from. There is none where it is not plain what another view
// refers to.
func (c *checker) clauseForEach(sig syntax.Node, names []string, text string) []diag.Fix {
	T := &c.info.Types
	none := []diag.Fix{}
	f, decl := c.info.Funcs[c.fn], c.declOf(c.fn)
	if decl == 0 || c.tree.ListLen(sig.B) != len(f.Results) {
		return none
	}
	from, lent := []string{}, 0
	for i, r := range f.Results {
		t := c.info.Objects[r].Type
		one := []string{}
		switch {
		case i == c.nth:
			one = names
		case T.IsCopy(t) && !T.HoldsBorrow(t):
		case T.HoldsBorrow(t):
			for _, obj := range c.info.SourceVars(f) {
				one = append(one, c.info.Objects[obj].Name)
			}
			if len(one) == 0 {
				return none
			}
		default:
			given := c.returnsAt(c.tree.Node(decl).C, i, c.mayName(c.fn), returns{params: []int32{}})
			if len(given.params) > 0 && given.other {
				return none
			}
			for _, p := range c.inOrder(given.params) {
				one = append(one, c.info.Objects[p].Name)
			}
		}
		if len(one) == 0 {
			from = append(from, "")
			continue
		}
		from = append(from, inList(one))
		lent++
	}
	if lent > 1 {
		text = "to lend the caller what stays where it is, say behind each result what it borrows from"
	}
	return []diag.Fix{c.clausesBehind(sig, from, text)}
}

// unwrappedClause is placeClause for a function that returns what an `or` finds in the place
// x, or a part of that, as in `return (c.base or { panic("no base") }).name`: with a clause
// the `or` unwraps where the place is.
func (c *checker) unwrappedClause(x operand) []diag.Fix {
	none := []diag.Fix{}
	if c.returned == 0 {
		return none
	}
	for node := c.returned; node != c.strip(x.node); node = c.strip(c.tree.Node(node).A) {
		switch c.tree.Node(node).Kind {
		case syntax.NodeOr, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeTypeAssert:
		default:
			return none
		}
	}
	whole := c.ahead(c.returned)
	if !whole.place || c.tree.Node(c.returned).Kind == syntax.NodeTypeAssert {
		return none // an assertion that is the whole of what is returned gives an optional of its own
	}
	return c.placeClause(c.returned, operand{mode: modeVar, node: c.returned, typ: whole.typ, root: x.root, window: x.window})
}

// inOrder returns parameters of the function being checked in the order of its signature.
func (c *checker) inOrder(params []int32) []int32 {
	list := []int32{}
	for _, p := range c.mayName(c.fn) {
		if oneOf(params, p) {
			list = append(list, p)
		}
	}
	return list
}

// besideReturned returns what the `return` that is checked gives for the result i, or 0.
func (c *checker) besideReturned(i int) int32 {
	if i < c.tree.ListLen(c.returnedWith) {
		return c.tree.ListAt(c.returnedWith, i)
	}
	return 0
}

// startsIn reports whether a value of a `return` is written as a part of the parameter p, or as
// a view that is made of such parts alone. The value need not have been checked yet.
func (c *checker) startsIn(value int32, p int32) bool {
	value = c.bare(value)
	n := c.tree.Node(value)
	switch n.Kind {
	case syntax.NodeIdent:
		obj := c.lookup(c.tree.Name(value))
		if obj == p {
			return true
		}
		_, ok := c.startsAt(obj, p)
		return ok
	case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodePart, syntax.NodeTypeAssert:
		return c.startsIn(n.A, p)
	case syntax.NodeOr:
		if c.tree.Node(c.strip(n.A)).Kind == syntax.NodeCall {
			return c.leavesAhead(n.C) && c.startsIn(n.A, p)
		}
		return c.ahead(value).place && c.startsIn(n.A, p)
	case syntax.NodeCall:
		// What the call lends is a part of what it is given for the names in its clause.
		fi := c.calledBefore(value)
		if fi < 0 || !c.info.Lends(c.info.Funcs[fi]) || c.info.Funcs[fi].Fails {
			return false
		}
		from := c.givenTo(value, c.info.Funcs[fi])
		for _, arg := range from {
			if arg == 0 || !c.startsIn(arg, p) {
				return false
			}
		}
		return len(from) > 0
	case syntax.NodeCompositeLit:
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			field := c.tree.ListAt(n.B, i)
			if at := c.tree.Node(field); at.Kind == syntax.NodeKeyValue {
				field = at.B
			}
			if c.namesOther(field, p) {
				return false
			}
		}
		return true
	}
	return false
}

// calledBefore returns the function that a call names, or -1. The call need not have been checked
// yet: it calls a function by its name, or a method of a variable.
func (c *checker) calledBefore(call int32) int32 {
	callee := c.strip(c.tree.Node(call).A)
	n := c.tree.Node(callee)
	switch n.Kind {
	case syntax.NodeIdent:
		if o := c.info.Objects[c.lookup(c.tree.Name(callee))]; o.Kind == ObjFunc {
			return o.Func
		}
	case syntax.NodeSelector:
		on := c.strip(n.A)
		if c.tree.Node(on).Kind != syntax.NodeIdent {
			return -1
		}
		o := c.info.Objects[c.lookup(c.tree.Name(on))]
		if o.Kind != ObjVar || o.Type == types.Invalid {
			return -1
		}
		if sel := c.info.Types.Lookup(o.Type, c.tree.Name(n.B)); sel.Kind == types.MethodSel && len(sel.Path) == 0 {
			return sel.Method.Func
		}
	}
	return -1
}

// namesOther reports whether an expression names a variable that is no part of p.
func (c *checker) namesOther(node int32, p int32) bool {
	node = c.strip(node)
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeIdent {
		obj := c.lookup(c.tree.Name(node))
		if o := c.info.Objects[obj]; o.Kind != ObjVar || c.info.Types.IsCopy(o.Type) {
			return false
		}
		_, ok := c.startsAt(obj, p)
		return !ok && obj != p
	}
	if n.Kind == syntax.NodeSelector {
		return c.namesOther(n.A, p)
	}
	for _, child := range c.tree.Children(node) {
		if c.namesOther(child, p) {
			return true
		}
	}
	return false
}

// lentParams returns the parameters, and the receiver, of the function being checked that the
// place x is a part of, where a `from` clause could name them, or none. node is where x is
// returned.
func (c *checker) lentParams(x operand, node int32) []int32 {
	none := []int32{}
	if c.fn < 0 || x.root == 0 {
		return none
	}
	ways, ok := c.lentWays(x.root)
	if !ok {
		return none
	}
	found, writes := []int32{}, false
	for _, p := range c.mayName(c.fn) {
		if through, reached := ways[p]; reached {
			found = append(found, p)
			// Nothing is written through what a view borrows, whatever its mode.
			writes = writes || !through && c.info.Objects[p].Mode == types.ModeInout
		}
	}
	// An `or` on the way does not stand in it: with a clause it lends the place itself.
	if len(found) < len(ways) || writes && (c.locked(x.root) || c.cut(node) != 0 || c.sharedOn(node) != 0 || c.lenderIn(node)) {
		return none
	}
	return found
}

// lentWays returns the parameters of the function being checked that everything a variable
// stands for is a part of, each with whether that is reached through what a view borrows. The
// second result is false where some of it is a part of something else, or where one parameter
// is reached in both ways.
func (c *checker) lentWays(root int32) (map[int32]bool, bool) {
	ways, seen, ok := map[int32]bool{}, map[int32]bool{}, true
	var follow func(obj int32, through bool)
	reach := func(p int32, through bool) {
		if before, twice := ways[p]; twice && before != through {
			ok = false
		}
		ways[p] = through
	}
	follow = func(obj int32, through bool) {
		if obj == 0 || seen[obj] || !ok {
			ok = ok && obj != 0
			return
		}
		seen[obj] = true
		o := c.info.Objects[obj]
		if o.Param && oneOf(c.mayName(c.fn), obj) {
			reach(obj, through)
			return
		}
		switch {
		case o.field != 0:
			follow(o.Source, true)
			return
		case o.behind, o.rootless, o.raw, o.Param, c.viewAt(obj) != 0:
			ok = false
			return
		case o.Borrow, o.Window:
			follow(o.Source, through)
		case through && o.From != 0:
			// A view of this function: what it borrows is what it was made of.
			made := false
			for _, p := range c.mayName(c.fn) {
				if c.startsIn(o.From, p) {
					reach(p, true)
					made = true
				}
			}
			ok = ok && made
		case through && o.Source != 0:
			follow(o.Source, true) // the views of a slice, one after the other in a loop
		default:
			ok = false
			return
		}
		for _, b := range c.binds {
			if b.borrow == obj {
				follow(b.source, through)
			}
		}
	}
	follow(root, false)
	return ways, ok && len(ways) > 0
}

// mayName returns the parameters, and the receiver, of a function that a `from` clause may
// name.
func (c *checker) mayName(fi int32) []int32 {
	f, found := c.info.Funcs[fi], []int32{}
	if f.Recv != 0 && c.canLend(f.Recv) {
		found = append(found, f.Recv)
	}
	for _, p := range f.Params {
		if c.canLend(p) {
			found = append(found, p)
		}
	}
	return found
}

// returnedOf adds to found the parameters of the function being checked that the `return`
// statements below a node give a place of, as they are written, for the result that is looked
// at. The statements need not have been checked yet.
func (c *checker) returnedOf(node int32, params []int32, found []int32) []int32 {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeFuncLit {
		return found
	}
	if n.Kind == syntax.NodeReturn && c.nth < c.tree.ListLen(n.A) {
		at := c.strip(c.tree.ListAt(n.A, c.nth))
		for part := c.tree.Node(at); part.Kind == syntax.NodeSelector || part.Kind == syntax.NodeIndex || part.Kind == syntax.NodeSlice || part.Kind == syntax.NodeTypeAssert || part.Kind == syntax.NodeOr; part = c.tree.Node(at) {
			at = c.strip(part.A)
		}
		if c.tree.Node(at).Kind == syntax.NodeIdent {
			for _, p := range params {
				if c.info.Objects[p].Name == c.tree.Name(at) && !oneOf(found, p) {
					found = append(found, p)
				}
			}
		}
	}
	for _, child := range c.tree.Children(node) {
		found = c.returnedOf(child, params, found)
	}
	return found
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
		if T.IsOnce(x.typ) {
			return []string{"a function that stays where it is, for the caller to call, has a type without `once`: a call of a `once func` takes it from where it is"}
		}
		if len(f.Results) > 1 {
			return []string{"to let the caller call the function where it is, " + lentBeside}
		}
		if T.Under(c.info.Objects[f.Results[0]].Type) == types.KindOptional {
			return []string{"to let the caller call the function where it is, return a view with a field for it, as `Found?` with `type Found view struct { Call " + c.typeName(x.typ) + " }`: the field refers to the function that `" + c.text(x.node) + "` holds"}
		}
		declare := ", and declare the result with `from " + name + "`"
		if c.info.Names(f, p) {
			declare = ""
		}
		return []string{"to let the caller call the function where it is, return a function literal that calls `" + c.text(x.node) + "`" + declare + ": the literal is a function value that borrows from `" + name + "`"}
	}
	return []string{}
}

// startsAt reports whether everything that a variable stands for is part of one of the variables
// that named has: the variable itself, or a borrow or a window that was made from it, however often.
// Where it is not, the first variable is returned that something else was made from, or 0
// for a value that no variable holds.
func (c *checker) startsAt(root int32, named ...int32) (int32, bool) {
	if root == 0 {
		return 0, false
	}
	for _, at := range c.reached(root) {
		o := c.info.Objects[at]
		if oneOf(named, at) || o.field != 0 || o.behind {
			// What a view borrows is known to the ownership checker, which follows it.
			continue
		}
		if c.viewAt(at) != 0 {
			return at, false
		}
		if (o.Borrow || o.Window) && !o.rootless && !o.raw && o.Source != 0 {
			continue
		}
		if o.rootless || o.raw || (o.Borrow || o.Window) && o.Source == 0 {
			return 0, false
		}
		return at, false
	}
	return 0, true
}

// oneOf reports whether a variable is one of those in a list.
func oneOf(list []int32, obj int32) bool {
	for _, one := range list {
		if one == obj {
			return true
		}
	}
	return false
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

// returnsAs returns a function as the result is seen that the `return` in hand gives: with the
// clause of that result, where each has its own.
func (c *checker) returnsAs(fn int32) Func {
	return c.info.Returning(c.info.Funcs[fn], c.nth)
}

// lentNote says what a function with a `from` clause returns.
func (c *checker) lentNote(fn int32) string {
	f := c.returnsAs(fn)
	obj := c.info.Source(f)
	name := "`" + c.info.Objects[obj].Name + "`"
	if len(c.info.SourceVars(f)) > 1 {
		of := c.lentOf(f)
		return "a result `" + c.clauseOf(f) + "` is lent and not given: the caller uses it where it is, in " + of + ", and frees nothing. So what is returned is a place of one of them: the parameter itself, or a field, an element or a window of it"
	}
	place, what := name, c.what(obj)
	if named := c.info.Sources(f); len(named) == 1 && len(named[0].Path) > 0 {
		place, what = "`"+c.info.SourceText(named[0])+"`", "field"
	}
	return "a result `" + c.clauseOf(f) + "` is lent and not given: the caller uses it where it is, in " + name + ", and frees nothing. So what is returned is a place of " + place + ": the " + what + " itself, or a field, an element or a window of it"
}

// pointerLent reports a place that is returned where the result is declared as a pointer to
// the type of the place, which is how Go lends one.
func (c *checker) pointerLent(x operand, value int32, fn int32) {
	f := c.returnsAs(fn)
	have, want := c.typeName(x.typ), c.typeName(c.info.Objects[f.Results[c.nth]].Type)
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(value) + "` is of type `" + have + "`, but the result of " + f.shown() + " is `" + want + "`",
		Primary: diag.Label{Span: c.span(value), Text: "expected `" + want + "`, found `" + have + "`"},
		Related: c.declaredWithFrom(fn, c.nth),
		Notes:   []string{"a pointer owns a value that lives on the heap. A place that is lent is written with its own type, and the `from` clause says that the caller gets the place itself, and no copy"},
		Help:    []string{"declare the result `" + have + "`"},
	}
	if node := c.resultNode(fn, c.nth); node != 0 && !f.Lit {
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: have, Text: "to lend the caller the place, declare the result with its type"}}
	}
	c.report(d)
}

// absentReturned reports a place that may hold nothing, returned by a function that lends one
// which is there: an entry of a map, an optional, or what another call lends.
func (c *checker) absentReturned(x operand, value int32, fn int32) {
	f := c.returnsAs(fn)
	result := c.typeName(c.info.Objects[f.Results[c.nth]].Type)
	text := c.text(value)
	if x.mode == modeMapEntry {
		c.entryOptional(&x)
	}
	x.node = value
	d := c.absentValue(x, "`"+text+"` may be absent, and "+f.shown()+" lends "+c.a(c.info.Objects[f.Results[c.nth]].Type)+" that is there")
	d.Related = append(d.Related, c.declaredWithFrom(fn, c.nth)...)
	if node := c.resultNode(fn, c.nth); node != 0 && !f.Fails && !f.Lit {
		end := c.span(node).End
		d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "?", Text: "to let the caller see that there may be none, declare the result `" + result + "?`"}}
	}
	d.Help = []string{"to leave the function where there is none, say so behind the place: `" + text + " or { panic(\"...\") }`"}
	c.report(d)
}

// seenOnWay is seenHere for each part that a place is reached through: in
// `(x.(I) or { ... }).(A)` what `x` holds is seen as an `I` first, which is made there. It returns
// the expression that makes the view, and the interface type.
func (c *checker) seenOnWay(node int32) (int32, types.Type, bool) {
	for node != 0 {
		node = c.strip(node)
		if _, as, seen := c.seenHere(node); seen {
			return node, as, true
		}
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeOr, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeUnary, syntax.NodeTypeAssert:
			node = n.A
		default:
			node = 0
		}
	}
	return 0, types.Invalid, false
}

// viewLent reports what an assertion finds, seen as the interface type as, where a place is
// returned: the interface value is made there, and belongs to the function.
func (c *checker) viewLent(value int32, as types.Type, fn int32) {
	f := c.returnsAs(fn)
	of := c.lentOf(f)
	c.report(diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is no place of " + of + ", and " + f.shown() + " returns only what it lends from there",
		Primary: diag.Label{Span: c.span(value), Text: c.a(as) + " is made here, which belongs to " + f.shown() + " and is gone when the function returns"},
		Related: c.declaredWithFrom(fn, c.nth),
		Notes:   []string{c.lentNote(fn), "to see a value as an interface type, as `x.(I)` does, is to make a value of its own: the methods that were found, and what they are called on. It is no place of " + of},
		Help:    c.viewedHelp(value, c.info.SourceVars(f)),
	})
}

// wrappedReturned reports a place of the parameter that is returned as a value of another
// type, which would be made around it: an interface value, a union, or an optional in a place
// that holds none.
func (c *checker) wrappedReturned(x operand, value int32, fn int32) {
	T := &c.info.Types
	f := c.returnsAs(fn)
	result := c.info.Objects[f.Results[c.nth]].Type
	held := c.info.Lent(f, result)
	text, name, have := "`"+c.text(value)+"`", f.shown(), "`"+c.typeName(x.typ)+"`"
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: text + " is " + c.a(x.typ) + ", and " + name + " lends a place that holds " + c.a(held),
		Primary: diag.Label{Span: c.span(value), Text: "to return this, " + c.a(held) + " would be made around it here, and nobody would own that"},
		Related: c.declaredWithFrom(fn, c.nth),
		Notes:   []string{c.lentNote(fn)},
		Help:    []string{"declare the result with the type of the place, " + have + ": what is lent can be passed where " + c.a(held) + " is asked for"},
	}
	if node := c.resultNode(fn, c.nth); result == held && node != 0 && !f.Lit {
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(x.typ), Text: "declare the result with the type of the place: what is lent can be passed where " + c.a(held) + " is asked for"}}
	}
	if !T.IsDynamic(held) {
		d.Notes = append(d.Notes, c.lentOf(f)+" holds "+c.a(x.typ)+" there, and no `"+c.typeName(held)+"`")
	}
	c.report(d)
}

// ownReturned reports a value that the function made, returned where a place is lent: the
// caller would free nothing, and the value would have no owner.
func (c *checker) ownReturned(x operand, value int32, fn int32) {
	T := &c.info.Types
	f := c.returnsAs(fn)
	of, writes := c.lentOf(f), false
	for _, src := range c.info.SourceVars(f) {
		writes = writes || c.info.Objects[src].Mode == types.ModeInout
	}
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is no place of " + of + ", and " + f.shown() + " returns only what it lends from there",
		Primary: diag.Label{Span: c.span(value), Text: "this value is made here, and nobody would own it once " + f.shown() + " has returned"},
		Related: c.declaredWithFrom(fn, c.nth),
		Notes:   []string{c.lentNote(fn)},
	}
	held := c.info.Lent(f, c.info.Objects[f.Results[c.nth]].Type)
	inner := c.strip(value)
	n := c.tree.Node(inner)
	call := c.info.Calls[inner]
	d.Help = []string{}
	if x.mode == modeConst || n.Kind == syntax.NodeCompositeLit || n.Kind == syntax.NodeCall && call.Kind == CallBuiltin && call.Builtin == BuiltinMake {
		// A value that stands in where there is no place.
		d.Help = append(d.Help, c.nothingToLend(fn))
	}
	if c.info.WindowOfViews(c.info.Objects[f.Results[c.nth]].Type) {
		d.Help = append(d.Help, c.ownRows(f))
	} else {
		d = c.ownedReturn(d, fn, c.nth, true)
		if last := len(d.Help) - 1; len(d.Fixes) == 0 && !T.IsCopy(held) && c.cloneable(held) {
			d.Help[last] += pick(strings.HasSuffix(d.Help[last], "clause"), ", and return `clone(...)`", ". Return `clone(...)`") + " where a part of " + of + " is returned"
		}
	}
	if why := c.takenOnWay(value); len(why) > 0 {
		d.Notes = append(d.Notes, why...)
		leave := []string{"to lend the place, let the block leave"}
		leave = append(leave, d.Help...)
		d.Help = leave
	}
	switch {
	case T.IsCopy(held):
		d.Primary.Text = "this is a value, and no place of " + of + " holds it"
		if n.Kind == syntax.NodeSlice && T.Under(x.typ) == types.KindString {
			d.Notes = append(d.Notes, "a part of a string is a string of its own, and no window of it")
		}
		if T.Under(held) == types.KindString && n.Kind == syntax.NodeCall && call.Kind == CallConversion {
			d.Notes = append(d.Notes, ownBytes)
		}
		if decl := c.declOf(fn); decl != 0 && !T.Mentions(held) && !writes {
			d.Help = []string{}
			if x.mode == modeConst {
				d.Help = []string{c.nothingToLend(fn)}
			}
			d.Fixes = []diag.Fix{{Span: c.clauseSpan(c.clauseOver(c.tree.Node(c.tree.Node(decl).B), c.nth)), Replacement: "", Text: c.a(held) + " is copied, so the function can return any: remove the clause"}}
		}
	case n.Kind == syntax.NodeCall && call.Kind == CallBuiltin && call.Builtin == BuiltinClone:
		arg := c.tree.ListAt(n.B, 0)
		if _, ok := c.startsAt(c.rootOf(arg), c.info.SourceVars(f)...); ok && c.info.TypeOf[c.strip(arg)] == held {
			leave := []diag.Fix{{Span: c.span(value), Replacement: c.tree.Text(arg), Text: "to lend the caller the place itself, leave out `clone`"}}
			leave = append(leave, d.Fixes...)
			d.Fixes = leave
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
// window of what the function f is lent.
func (c *checker) ownRows(f Func) string {
	T := &c.info.Types
	named := c.info.SourceVars(f)
	if len(named) > 1 {
		return "for a slice that the caller comes to own, whose views borrow what those that are lent do, write the clause without the `&`: `" + strings.ReplaceAll(c.clauseOf(f), "&", "") + "`"
	}
	src := c.info.Objects[named[0]]
	do := "`" + src.Name + "` does"
	if !T.IsView(src.Type) {
		do = "those of `" + src.Name + "` do"
	}
	return "for a slice that the caller comes to own, whose views borrow what " + do + ", write the clause without the `&`: `from " + src.Name + "`"
}

// nothingToLend returns the help that says what a function which lends returns where there is
// nothing that it could lend.
func (c *checker) nothingToLend(fn int32) string {
	f := c.returnsAs(fn)
	result := c.info.Objects[f.Results[c.nth]].Type
	held := c.info.Lent(f, result)
	name := c.typeName(held)
	if at := c.resultNode(fn, c.nth); at != 0 && held == result && !f.Lit {
		name = c.tree.Text(at)
	}
	switch {
	case held != result:
		return "where there is nothing to lend, return `none`"
	case c.info.LendsWindow(f, c.nth, held):
		return "where there are no elements to lend, return `" + name + "{}`: that is a window of nothing"
	case f.Fails:
		return "where there is nothing to lend, return an error"
	}
	one := "`" + name + "? " + c.clauseOf(f) + "`"
	switch {
	case len(f.Results) == 2 && c.info.Types.Under(c.info.Objects[f.Results[1-c.nth]].Type) == types.KindBool:
		// `return row{}, false`, as in Go.
		return "to say whether there is one, declare one result that may be absent, and return `none` where there is nothing to lend: " + one
	case len(f.Results) > 1:
		return "where there may be nothing to lend, let a function of its own lend that place, with a result that may be absent: " + one
	}
	return "where there is nothing to lend, return `none`, and declare the result as an optional: " + one
}

// windowAsPlace reports a window, or the handle of a map, that is returned where the result is a type parameter: it
// stands for the place of a whole slice, or of a map, which the caller may give another value.
func (c *checker) windowAsPlace(x operand, value int32, fn int32) {
	f, T := c.returnsAs(fn), &c.info.Types
	name := c.typeName(x.typ)
	what, why := "a window", "a window is a part of a slice, and no place holds it"
	help := "declare the result as a slice, `[]" + c.typeName(T.Elem(x.typ)) + "`: such a result is a window"
	if T.Under(x.typ) == types.KindMap {
		what, why = "the handle of a map", "the handle leads to the entries, and not to the place that holds the map"
		help = "declare the result as a map, `map[" + c.typeName(T.Key(x.typ)) + "]" + c.typeName(T.Elem(x.typ)) + "`: such a result is the handle"
	}
	c.report(diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is " + what + ", and " + f.shown() + " returns the place that holds " + c.a(x.typ),
		Primary: diag.Label{Span: c.span(value), Text: why},
		Related: c.declaredWithFrom(fn, c.nth),
		Notes:   []string{"the result is declared with a type parameter, so it is the place of " + c.lentOf(f) + " that holds a whole `" + name + "`, for every type that the parameter stands for: a caller that is lent it for writing may give it another value"},
		Help:    []string{help},
	})
}

// unwrappedFrom finds the optional place that `or` takes the value from of which the place
// written at node is a part: the `c.base` of `(c.base or { ... }).name`. It returns 0 where there
// is none, where it is borrowed, and where the block gives a value in its place.
func (c *checker) unwrappedFrom(node int32) int32 {
	for node = c.strip(node); node != 0; {
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeSelector, n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSlice, n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			node = c.strip(n.A)
		case n.Kind == syntax.NodeOr:
			held := c.strip(n.A)
			if a := c.tree.Node(held); a.Kind == syntax.NodeUnary && a.Op == syntax.And || c.rootOf(held) == 0 || c.tree.Node(n.C).Kind == syntax.NodeBlock && !c.terminates(n.C) {
				return 0
			}
			return held
		default:
			return 0
		}
	}
	return 0
}

// otherReturned reports a place that is returned and is no part of the parameter that the
// clause of the function names. other is the variable that it is a place of, or 0.
func (c *checker) otherReturned(value int32, fn int32, other int32) {
	if c.partTold(value) {
		return
	}
	f := c.returnsAs(fn)
	of := c.lentOf(f)
	d := diag.Diagnostic{
		Code:    diag.ReturnNotLent,
		Message: "`" + c.text(value) + "` is no place of " + of + ", and " + f.shown() + " returns only what it lends from there",
		Primary: diag.Label{Span: c.span(value), Text: "this belongs to a value that no variable holds, which is gone when " + f.shown() + " returns"},
		Related: c.declaredWithFrom(fn, c.nth),
		Notes:   []string{c.lentNote(fn)},
	}
	if c.behindRaw(value) != 0 {
		d.Primary.Text = "this is storage behind a raw pointer: nothing says that it is a place of " + of
		c.report(d)
		return
	}
	if root := c.rootOf(value); other == 0 && root != 0 {
		from := c.info.Objects[root].From
		if from != 0 && (c.behindRaw(from) != 0 || c.rawWindow(from)) {
			name := "`" + c.asWritten(root) + "`"
			d.Primary.Text = name + " refers to storage behind a raw pointer: nothing says that it is a place of " + of
			d.Related = append(d.Related, diag.Label{Span: c.span(from), Text: name + " is made here"})
			d.Help = []string{"where that is part of " + of + ", say so by returning the place itself inside the `unsafe` block, and no variable that stands for it: `return " + strings.TrimPrefix(c.text(from), "&") + "`"}
		}
	}
	if other == 0 {
		if held := c.unwrappedFrom(value); held != 0 {
			// `(c.base or { ... }).name`: the block leaves, and what is unwrapped is a copy.
			if _, ok := c.startsAt(c.rootOf(held), c.info.SourceVars(f)...); ok {
				d.Primary.Text = "this belongs to a copy of what `" + c.text(held) + "` holds, which is gone when " + f.shown() + " returns"
				d.Help = []string{"to lend a place of what is held there, borrow it in a variable, `v := &" + c.text(held) + " or { ... }`, and return the place of `v`"}
			}
		}
		c.report(d)
		return
	}
	o := c.info.Objects[other]
	o.Name = c.asWritten(other)
	for _, src := range c.info.SourceVars(f) {
		if src != other && c.info.Objects[src].Name == o.Name {
			// Another variable of the same name hides the parameter.
			d.Message = "`" + c.text(value) + "` is a place of another variable `" + o.Name + "`, and " + f.shown() + " returns only what it lends from its parameter `" + o.Name + "`"
		}
	}
	at := c.viewAt(other)
	switch {
	case at != 0:
		d.Primary.Text = "`" + o.Name + "` belongs to " + f.shown() + ", and is gone when the function returns"
		if n := c.tree.Node(c.bare(value)); n.Kind != syntax.NodeIdent || c.info.Ref[c.bare(value)] != other {
			d.Primary.Text = "this is reached through `" + o.Name + "`, which belongs to " + f.shown() + " and is gone when the function returns"
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: "`" + o.Name + "` is given a value here that shows what another one holds as " + c.a(o.Type)})
		d.Notes = append(d.Notes, "to see a value as an interface type, as `&x.(I)` does, is to make a value of its own: the methods that were found, and what they are called on. It is no place of "+of+", and neither is what is reached through it")
		d.Help = c.viewedHelp(at, c.info.SourceVars(f))
	case o.Func == -1:
		d.Primary.Text = "this is a place of the package variable `" + o.Name + "`"
		d.Help = []string{c.nothingToLend(fn), "a value that stands in where there is no other can be a field of " + of + ", which is a place of it"}
	case o.Func != fn && f.Lit:
		// A variable that the literal captures.
		d.Primary.Text = "`" + o.Name + "` belongs to the function around the literal, and the clause of the literal does not name it"
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"})
		d.Help = []string{"to lend a place of `" + o.Name + "`, give the literal a parameter that `" + o.Name + "` is passed to, and name the parameter in the clause"}
	case o.Loop:
		d.Primary.Text = "this is lent to the body of the loop, and only while " + f.shown() + " runs"
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is what the function that the loop ranges over lends in each turn: nothing says that it is a place of " + of})
		d.Help = []string{"to lend an element, return the place of " + of + " where it is, which its index finds: what the loop hands to its body is lent for one turn"}
	case o.Param && o.Mode != types.ModeSink:
		d.Primary.Text = "this is a place of `" + o.Name + "`, which the caller lent only while " + f.shown() + " runs"
		_, alone := c.startsAt(c.rootOf(value), other)
		instead := alone && c.returnsOnce(fn) && len(f.Results) == 1
		text := "to lend the caller a place of `" + o.Name + "`, name that"
		if !instead {
			text = "to return places of `" + o.Name + "` as well, name it too: " + clauseKeeps(len(c.info.SourceVars(f))+1, "the result")
		}
		if fix, ok := c.clauseWider(fn, []int32{other}, instead, text); ok {
			d.Fixes = []diag.Fix{fix}
		} else {
			d.Help = []string{"where every `return` gives a place of `" + o.Name + "`, name that in the clause: `from " + o.Name + "`"}
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "the " + c.what(other) + " `" + o.Name + "` is not what the clause names"})
		if root := c.rootOf(value); root != other {
			for _, b := range c.binds {
				if b.borrow == root && b.source == other && b.at != 0 {
					by := "`" + c.asWritten(root) + "` is given"
					if c.ampMade[b.at] {
						by = "the block of the `or` gives"
					}
					d.Related = append(d.Related, diag.Label{Span: c.span(b.at), Text: by + " a place of `" + o.Name + "` here"})
					break
				}
			}
		}
	default:
		d.Primary.Text = "`" + o.Name + "` belongs to " + f.shown() + ", and is gone when the function returns"
		loop := false
		at, loop = c.copiedFrom(other, c.info.SourceVars(f))
		switch {
		case at == 0 && o.Ident != 0:
			d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"})
			if n := c.tree.Node(c.bare(value)); n.Kind == syntax.NodeIdent && !c.keyOfMap(other) {
				d.Help = append(d.Help, c.nothingToLend(fn))
			}
			if c.info.WindowOfViews(c.info.Objects[f.Results[c.nth]].Type) {
				d.Help = append(d.Help, c.ownRows(f))
			} else {
				d = c.ownedReturn(d, fn, c.nth, c.tree.Node(c.bare(value)).Kind == syntax.NodeIdent)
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
// was made of, and named what the clause names.
func (c *checker) viewedHelp(at int32, named []int32) []string {
	name := c.info.Objects[named[0]].Name
	asked := c.strip(at)
	for {
		n := c.tree.Node(asked)
		if n.Kind == syntax.NodeOr || n.Kind == syntax.NodeUnary && n.Op == syntax.And {
			asked = c.strip(n.A)
			continue
		}
		if n.Kind == syntax.NodeTypeAssert {
			if _, ok := c.startsAt(c.rootOf(n.A), named...); ok {
				name = c.text(n.A)
			}
		} else if _, ok := c.startsAt(c.rootOf(asked), named...); ok && !c.info.Types.IsDynamic(c.info.TypeOf[asked]) && c.info.TypeOf[asked] != types.Invalid {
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
// place of one of the variables in named whose value was copied, or 0. For the variable of a loop that is
// the slice or the map which the loop ranges over, and true is returned with it.
func (c *checker) copiedFrom(obj int32, named []int32) (int32, bool) {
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
			if _, ok := c.startsAt(r.root, named...); ok {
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
	if _, ok := c.startsAt(c.rootOf(at), named...); !ok {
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
	return n.Kind == syntax.NodeCall || n.Kind == syntax.NodePart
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
	if c.captured(obj) && !c.inTurnOf(obj) {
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
	if T.Under(x.typ) == types.KindSlice || !c.rooted(x, r, false, "") || c.leadsAway(obj, r) {
		return true
	}
	c.ledElsewhere(obj, c.strip(l))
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
	call, nth := c.info.Objects[root].call, c.resultLent(c.info.Objects[root])
	if c.partTold(value) {
		return
	}
	f := c.lentUnderClause(call, nth)
	// The first argument that no variable holds.
	from, src := int32(0), Object{}
	for i, at := range c.givenTo(call, f) {
		if at != 0 {
			if _, held := c.placeRoot(at); held && !c.convertedTo(at, c.info.Objects[c.info.SourceVars(f)[i]].Type) {
				continue
			}
		}
		from, src = at, c.info.Objects[c.info.SourceVars(f)[i]]
		break
	}
	d := diag.Diagnostic{
		Code:    diag.BorrowOutlives,
		Message: "`" + c.text(call) + "` lends a place of a value that no variable holds, and a variable cannot be bound to it",
		Primary: diag.Label{Span: c.span(call), Text: "what the call lends is gone when the statement ends"},
		Related: c.whoLends(call, nth).related,
		Notes:   []string{"a value that no variable holds lives until the end of its statement: what is lent of it can be used in that statement, and not kept in a variable"},
	}
	T := &c.info.Types
	switch {
	case from != 0 && c.listedOn(f):
		d.Primary = diag.Label{Span: c.span(from), Text: "this value has no name: it is dropped when the statement ends"}
		d.Help = []string{"give the value a name first, and call the method on that: `value := " + c.text(c.beforeUnnamed(from)) + "`"}
	case from == 0 && T.Variadic(f.Sig) && c.info.Names(f, f.Params[len(f.Params)-1]):
		at := call
		if list := c.tree.Node(call).B; c.tree.ListLen(list) >= len(f.Params) {
			at = c.tree.ListAt(list, len(f.Params)-1)
		}
		d.Primary = diag.Label{Span: c.span(at), Text: "the values passed for `" + src.Name + "` are put in a slice made for the call: it has no name, and is dropped when the statement ends"}
		d.Help = []string{"put the values in a slice of the type `" + T.String(src.Type) + "` that has a name, and spread that over the parameter: what the call lends is then a place of that slice"}
	case from != 0 && c.convertedTo(from, src.Type):
		as := "`" + T.String(src.Type) + "`"
		d.Primary = diag.Label{Span: c.span(from), Text: "`" + c.text(from) + "` is made " + c.a(src.Type) + " for the call: that value has no name, and is dropped when the statement ends"}
		d.Help = []string{"hold the value in a variable of the type " + as + " first, and call the function with that variable"}
	case from != 0:
		d.Primary = diag.Label{Span: c.span(from), Text: "this value has no name: it is dropped when the statement ends"}
		d.Help = []string{"give the value a name first, and call the function with that: `items := " + c.text(from) + "`"}
	}
	c.report(d)
}

// convertedTo reports whether an argument is made a value of its own for the call: an interface
// value, or an optional, of the type of the parameter.
func (c *checker) convertedTo(arg int32, param types.Type) bool {
	written, kind := c.info.TypeOf[c.strip(arg)], c.info.Types.Under(param)
	return written != types.Invalid && written != param && (kind == types.KindInterface || kind == types.KindOptional)
}

// lentFrom returns what a call lends places of, for each name of the clause: the argument, or
// what a method is called on, or 0 where the call does not write it as one argument.
func (c *checker) lentFrom(call int32) []int32 {
	return c.givenTo(call, c.info.Funcs[c.info.Calls[call].Func])
}

// givenTo returns what a call of the function f gives for each name in the clause of that, or 0
// for a value that is made for the call.
func (c *checker) givenTo(call int32, f Func) []int32 {
	n := c.tree.Node(call)
	list := []int32{}
	for _, src := range c.info.SourceVars(f) {
		at := int32(0)
		if sel := c.tree.Node(c.strip(n.A)); src == f.Recv && sel.Kind == syntax.NodeSelector {
			at = sel.A
		}
		for i, p := range f.Params {
			if p == src && i < c.tree.ListLen(n.B) && !(c.info.Types.Variadic(f.Sig) && i == len(f.Params)-1 && n.Flag&syntax.FlagVariadic == 0) {
				at = c.tree.ListAt(n.B, i)
			}
		}
		list = append(list, at)
	}
	return list
}

// frozenCall reports a write to what a call lends for reading.
func (c *checker) frozenCall(node int32, root int32, action string) {
	call := c.info.Objects[root].call
	if cursor := c.cursorRead(call); cursor != 0 {
		c.throughWritten(node, cursor, action)
		return
	}
	if at := c.readGiven[call]; at != 0 {
		c.frozenGiven(node, root, at, action)
		return
	}
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but what `" + c.text(call) + "` returns is lent for reading",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what the call only lets the caller read"},
	}
	c.callReads(&d, call, c.resultLent(c.info.Objects[root]))
	c.report(d)
}

// frozenGiven reports a write to what an `or` goes on with, where the block gives a place that can only be read.
func (c *checker) frozenGiven(node int32, root int32, at int32, action string) {
	text := c.text(at)
	c.report(diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but the place may be `" + text + "`, which can only be read",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what `" + text + "` holds"},
		Related: []diag.Label{{Span: c.span(at), Text: c.givenWhere(c.info.Objects[root])}},
		Notes:   []string{givenBoth},
		Help:    c.givenToWrite(at),
	})
}

// givenBeside returns the object that stands for what is found in front of an `or` whose block gives a place too, for a
// variable that is bound to that.
func (c *checker) givenBeside(root int32) Object {
	for steps := 0; root != 0 && steps < len(c.info.Objects); steps++ {
		o := c.info.Objects[root]
		if o.call != 0 || o.found != 0 || !o.Borrow && !o.Window {
			return o
		}
		root = o.Source
	}
	return Object{}
}

// lentGrown returns the help for `append` with a window that a call lends: the slice grows
// in a function that has the value which owns it. root is what the window starts at.
func (c *checker) lentGrown(root int32) []string {
	for steps := 0; root != 0 && steps < len(c.info.Objects); steps++ {
		o := c.info.Objects[root]
		if o.call != 0 {
			nth := c.resultLent(o)
			f := c.lentUnderClause(o.call, nth)
			src := c.info.Objects[c.info.Source(f)]
			if by := c.whoLends(o.call, nth); by.value != types.Invalid {
				return []string{"to grow the slice itself, append to it where it is, as a place of " + by.source + ": what " + by.name + " returns is a window, which may be a part of a slice"}
			} else if by.listed {
				return []string{"to grow the slice itself, append to it in a method of the type that has it: what " + by.name + " returns is a window, which may be a part of a slice"}
			}
			if len(c.info.SourceVars(f)) > 1 {
				return []string{"to grow the slice itself, append to it where it is, as a place of what " + f.shown() + " is passed: what the function returns is a window, which may be a part of a slice"}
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
func (c *checker) callReads(d *diag.Diagnostic, call int32, nth int) {
	if cursor := c.cursorRead(call); cursor != 0 {
		d.Notes = append(d.Notes, "a cursor borrows the whole graph for reading, and other cursors may be at the same value")
		d.Help = append(d.Help, c.cursorWrites(c.info.TypeOf[c.strip(cursor)], c.text(cursor))...)
		return
	}
	f := c.lentUnderClause(call, nth)
	by := c.whoLends(call, nth)
	d.Related = append(d.Related, by.related...)
	if view := c.viewNamed(f); view != "" {
		d.Notes = append(d.Notes, viewReads(by, view))
		return
	}
	d.Notes = append(d.Notes, "the result of a function with a `from` clause can be written through where the function takes "+pick(by.several, "every parameter", "the parameter")+" that the clause names with `inout`: "+c.takesToRead(by, f))
	if by.value != types.Invalid {
		d.Help = append(d.Help, "to write through what the call returns, give "+by.name+" a function that takes the parameter with `inout`, and a type that says so")
		return
	}
	if other, does := c.twin(call, true); other != "" {
		d.Help = append(d.Help, "to write through what the call returns, call `"+other+"` in place of "+f.shown()+": it "+does+", and takes the receiver with `inout`")
	} else if how := c.toWrite(call, nth); how != "" {
		d.Help = append(d.Help, "to write through what the call returns, "+how)
	}
}

// takesToRead says of a function f that it only reads what it lends a place of.
func (c *checker) takesToRead(by lendsBy, f Func) string {
	if by.value != types.Invalid {
		return by.name + " is of the type `" + c.typeName(by.value) + "`, which takes " + pick(by.several, "one of them", "it") + " in the default mode, for reading"
	}
	if by.listed {
		return by.name + " is listed without a mode, so " + by.source + " is lent to it for reading"
	}
	reads := []string{}
	for _, src := range c.info.SourceVars(f) {
		if o := c.info.Objects[src]; o.Mode != types.ModeInout {
			reads = append(reads, "`"+o.Name+"`")
		}
	}
	return by.name + " takes " + list(reads) + " in the default mode, which lends " + pick(len(reads) > 1, "them", "it") + " for reading"
}

// viewNamed returns the name of the first view that the clause of a function names, in quotes,
// or an empty text.
func (c *checker) viewNamed(f Func) string {
	for _, src := range c.info.SourceVars(f) {
		if o := c.info.Objects[src]; o.Type != types.Invalid && c.info.Types.HoldsBorrow(o.Type) {
			return "`" + o.Name + "`"
		}
	}
	return ""
}

// viewReads is the note for a write through what a call lends of a view. view is the name that
// the function has for it.
func viewReads(by lendsBy, view string) string {
	what, mode := by.source, by.source
	if by.several {
		what, mode = view, view
	}
	if by.value != types.Invalid {
		mode = "the parameter"
		if by.several {
			what = "what " + by.name + " is passed for one of its parameters"
		}
	}
	return what + " is a view, and what a function lends of a view is lent for reading, whatever the mode of " + mode + " is: a view reads what it refers to"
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

// resultRead returns which result of that call the variable stands for.
func (c *checker) resultRead(root int32) int {
	for steps := 0; root != 0 && steps < len(c.info.Objects); steps++ {
		o := c.info.Objects[root]
		if o.call != 0 || !o.Borrow && !o.Window {
			return c.resultLent(o)
		}
		root = o.Source
	}
	return 0
}

// givenBoth says what may be done to a place that is found in front of an `or`, or that its block gives.
const givenBoth = "what is used after the `or` is the place that is found in front of it, or the one that the block gives: it can be written through where both can"

// givenWhere labels what the block of an `or` gives, for an object that stands for what is found in front of the `or`.
func (c *checker) givenWhere(o Object) string {
	if o.found != 0 {
		return "the block of the `or` gives this place where `" + o.Name + "` holds none"
	}
	return "the block of the `or` gives this place where the call lends none"
}

// givenToWrite returns the help for a write through what the block of an `or` gives at a node, where it
// can only be read.
func (c *checker) givenToWrite(at int32) []string {
	o := c.info.Objects[c.rootOf(c.placeOf(at))]
	if o.Param && o.Mode == types.ModeDefault {
		return []string{"to change what the caller lent, declare the " + c.what(c.rootOf(c.placeOf(at))) + " `" + o.Name + "` in the mode `inout`"}
	}
	if c.settled(c.rootOf(c.placeOf(at))) {
		return []string{"a package variable is written in the body of an `init` function: let the block give a local variable, which can be written through"}
	}
	return []string{"let the block give a place that can be written, or leave with `return`, `break`, `continue` or `panic`"}
}

// givenToRead returns what the block of an `or` gives for reading only, where a variable stands for
// that or for what the call in front of the `or` lends to be written, or 0.
func (c *checker) givenToRead(root int32) int32 {
	for steps := 0; root != 0 && steps < len(c.info.Objects); steps++ {
		o := c.info.Objects[root]
		if o.call != 0 || c.readGiven[o.found] != 0 {
			return c.readGiven[o.call+o.found]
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
		call, nth := c.info.Objects[o.Source].call, c.resultLent(c.info.Objects[o.Source])
		f := c.lentUnderClause(call, nth)
		by := c.whoLends(call, nth)
		d.Related = append(d.Related, by.related...)
		if view := c.viewNamed(f); view != "" {
			d.Notes = []string{viewReads(by, view)}
			return
		}
		d.Notes = []string{"the result of a function with a `from` clause can be written through where the function takes " + pick(by.several, "every parameter", "the parameter") + " that the clause names with `inout`: " + c.takesToRead(by, f)}
		if by.value != types.Invalid {
			d.Help = []string{"to write through `" + o.Name + "`, give " + by.name + " a function that takes the parameter with `inout`, and a type that says so; then bind `" + o.Name + "` with `&` in front of the call"}
			return
		}
		if other, does := c.twin(call, true); other != "" {
			d.Help = []string{"to write through `" + o.Name + "`, call `" + other + "` in place of " + f.shown() + ", and bind `" + o.Name + "` with `&` in front of the call: `" + other + "` " + does + ", and takes the receiver with `inout`"}
		} else if how := c.toWrite(call, nth); how != "" {
			d.Help = []string{"to write through `" + o.Name + "`, " + how + ", and bind `" + o.Name + "` with `&` in front of the call"}
		}
		return
	}
	if o.From != 0 {
		at := c.span(o.From).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to write through `" + o.Name + "`, bind it with `&`"}}
	}
}
