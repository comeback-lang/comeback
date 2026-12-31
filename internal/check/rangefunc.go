package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the `range` loop over a function.
//
// `for v := range f { ... }` calls f once, with the body of the loop as the function
// that f knows as `yield`: f calls it for every turn, and it returns false when the
// loop has ended. The loop is checked as that call is, `f(func(v V) bool { ... })`, with
// a function literal that does not escape: the body borrows what it uses of the
// function around it, f is reached as a call reaches it, and what the call lends is
// lent for the whole loop. The parser has made the call and the literal of every
// `range` loop (see syntax.NodeRange); they are read here, where the loop turns out to
// range over a function.
//
// The body differs from a literal in what leaves it. `break`, `continue` and the
// labels are those of the function around the loop, and `return` returns from that
// function. Each is recorded with the loop (Func.Exits, Func.Returns), and the body
// says how it was left in a variable that the function around it has for the loop
// (Func.State).

// overFunc reports whether a `range` loop over x is a loop over a function.
func (c *checker) overFunc(x operand) bool {
	switch x.mode {
	case modeFunc, modeMethod:
		return !c.info.Types.IsCFunc(x.typ)
	case modeInvalid, modeType, modeBuiltin, modeNoValue, modeNone:
		return false
	}
	return x.typ != types.Invalid && c.info.Types.Under(x.typ) == types.KindFunc
}

// returnsFrom returns the function that a `return` leaves: the one that is being checked, or,
// in the body of a loop over a function, the function around the loop.
func (c *checker) returnsFrom() int32 {
	fi := c.fn
	for fi >= 0 && c.info.Funcs[fi].Loop {
		fi = c.info.Funcs[fi].Outer
	}
	return fi
}

// inLoopBody reports whether what is being checked stands in the body of a loop over
// a function, with nothing but such bodies between it and the function around them.
func (c *checker) inLoopBody() bool {
	return c.fn >= 0 && c.info.Funcs[c.fn].Loop
}

// inTurnOf reports whether nothing but bodies of loops over functions stand between the code that is
// being checked and the function that declares a variable. Such a body runs while that function waits
// for the loop, so it may give a borrow or a window of the function another place, as the body of any
// other loop does.
func (c *checker) inTurnOf(obj int32) bool {
	home := c.info.Objects[obj].Func
	for fi := c.fn; fi >= 0 && c.info.Funcs[fi].Loop; {
		if fi = c.info.Funcs[fi].Outer; fi == home {
			return true
		}
	}
	return false
}

// ledElsewhere records, for every body of a loop over a function around the code that is being checked,
// that it gives a borrow or a window from outside of the loop another place, by the name at node.
func (c *checker) ledElsewhere(obj int32, node int32) {
	if !c.captured(obj) || !c.inTurnOf(obj) {
		return
	}
	home := c.info.Objects[obj].Func
	for fi := c.fn; fi >= 0 && fi != home; fi = c.info.Funcs[fi].Outer {
		f := c.info.Funcs[fi]
		f.Leads = append(f.Leads, node)
		c.info.Funcs[fi] = f
	}
}

// throughAt is a write through a borrow or a window, by the name at node.
type throughAt struct {
	obj  int32
	node int32
}

// ledWrites finds, for every body of a loop over a function that gives a borrow or a window another
// place, whether the program may write through the variable in the loop or after it. A write that comes
// before the loop is no reason to have the new place for writing. It runs when every function has been
// checked, since a write may come after the loop.
func (c *checker) ledWrites() {
	for fi, f := range c.info.Funcs {
		for i, held := range f.Captures {
			if held.Led != 0 && c.info.Objects[held.Obj].Written {
				c.info.Funcs[fi].Captures[i].LedToWrite = c.writtenFrom(held.Obj, c.turnsFrom(held.Obj, held.Led))
			}
		}
	}
}

// turnsFrom returns where the outermost loop begins that a name stands in and that begins behind the declaration
// of a variable: the first place in the text that may run after what stands at the name.
func (c *checker) turnsFrom(obj int32, node int32) int {
	declared, at := c.span(c.info.Objects[obj].Ident).Start, c.span(node)
	first := at.Start
	for _, n := range c.tree.Nodes {
		if (n.Kind == syntax.NodeFor || n.Kind == syntax.NodeRange) && declared < n.Span.Start && n.Span.Start < first && at.End <= n.Span.End {
			first = n.Span.Start
		}
	}
	return first
}

// writtenFrom reports whether the program writes through a borrow or a window behind a place in the text, by
// the name of the variable or by that of a borrow which was made from it. A borrow that is written through
// anywhere is made for writing everywhere, so one that is made of the variable there counts as well.
func (c *checker) writtenFrom(obj int32, from int) bool {
	made := []int32{obj}
	seen := map[int32]bool{obj: true}
	// also adds a borrow that is made of one of them, at a node or where it is declared.
	also := func(borrow int32, at int32) bool {
		if !seen[borrow] {
			seen[borrow] = true
			made = append(made, borrow)
		}
		if at == 0 {
			at = c.info.Objects[borrow].Ident
		}
		return c.info.Objects[borrow].Written && c.span(at).Start >= from
	}
	for i := 0; i < len(made); i++ {
		for k, o := range c.info.Objects {
			if (o.Borrow || o.Window) && o.Source == made[i] && also(int32(k), 0) {
				return true
			}
		}
		for _, b := range c.binds {
			if b.source == made[i] && also(b.borrow, b.at) {
				return true
			}
		}
	}
	for _, w := range c.throughs {
		if seen[w.obj] && c.span(w.node).Start >= from {
			return true
		}
	}
	return false
}

// returnsThrough records a `return` that leaves the function around the body of a
// loop over a function: every body on the way is left by it, and the function has
// variables that hold the values on their way out. A `return` without values (bare)
// returns the results as they stand, and hands nothing out.
func (c *checker) returnsThrough(bare bool) {
	T := &c.info.Types
	home := c.returnsFrom()
	if home < 0 || home == c.fn {
		return
	}
	for fi := c.fn; fi != home; fi = c.info.Funcs[fi].Outer {
		f := c.info.Funcs[fi]
		if bare {
			f.Bare = true
		} else {
			f.Returns = true
		}
		c.info.Funcs[fi] = f
	}
	h := c.info.Funcs[home]
	if bare || len(h.Rets) > 0 {
		return
	}
	held := []types.Type{}
	if h.Fails {
		if whole := c.results(home); whole.mode == modeValue && whole.typ != types.Invalid {
			held = append(held, whole.typ)
		}
	} else {
		for _, r := range h.Results {
			if t := c.info.Objects[r].Type; t != types.Invalid {
				held = append(held, t)
			}
		}
		if len(held) != len(h.Results) {
			held = []types.Type{}
		}
	}
	rets := []int32{}
	for _, t := range held {
		rets = append(rets, c.add(Object{Kind: ObjVar, Type: T.Optional(t), Func: home, Used: true, state: resolved}))
	}
	h.Rets = rets
	c.info.Funcs[home] = h
}

// putsOff records a `defer` statement in the body of a loop over a function: the call runs when the
// function around the loop returns, so every body on the way hands on the list in which it waits.
func (c *checker) putsOff() {
	home := c.returnsFrom()
	if home < 0 || home == c.fn {
		return
	}
	for fi := c.fn; fi != home; fi = c.info.Funcs[fi].Outer {
		c.info.Funcs[fi].PutsOff = true
	}
	if c.info.Funcs[home].Later == 0 {
		later := c.add(Object{Kind: ObjVar, Type: types.Int, Func: home, Used: true, state: resolved})
		c.info.Funcs[home].Later = later
	}
}

// viewOut reports a `return` in the body of a loop over a function that gives a result of a
// type t which borrows: a view borrows from what the caller lent, and no variable carries that
// out of the bodies yet. `none` and an error borrow nothing, and are not asked for here. value
// is what is returned.
func (c *checker) viewOut(t types.Type, value int32) bool {
	if !c.inLoopBody() || !c.info.Types.HoldsBorrow(t) {
		return false
	}
	if results := c.info.Funcs[c.returnsFrom()].Results; len(results) == 1 && c.info.Objects[results[0]].Name == "" {
		// Views among several results, and in one with a name, are refused where they are declared.
		help := "leave the loop first, as with `break`, and return the view after the loop"
		if item := c.itemIn(value); item != "" {
			help = "`" + item + "` is an item of the loop, and what it borrows may be gone after its turn: keep what finds it again, such as its number, leave the loop with `break`, and make the view again after the loop"
		}
		says := []string{help, "or loop over a method that gives one item at a time, `for x := it.next() { ... }`: its signature says what the item borrows from, and what is returned may refer to that"}
		if item := c.itemIn(value); item != "" {
			if places := c.loopedByPlace(c.info.Funcs[c.fn].Range, item); len(places) > 0 {
				says = places
			}
		}
		c.notYet(c.span(value), "views, returned from inside a loop over a function,", says)
	}
	return true
}

// itemIn returns the name of an item of a loop over a function that an expression uses, where
// the item is a view or is lent to the loop, or "".
func (c *checker) itemIn(node int32) string {
	if obj := c.info.Ref[node]; c.tree.Node(node).Kind == syntax.NodeIdent && obj != 0 {
		o := c.info.Objects[obj]
		if o.Kind == ObjVar && o.Param && o.Func >= 0 && c.info.Funcs[o.Func].Loop && !c.plainValue(o.Type) {
			return o.Name
		}
		return ""
	}
	for _, child := range c.tree.Children(node) {
		if child == 0 {
			continue
		}
		if name := c.itemIn(child); name != "" {
			return name
		}
	}
	return ""
}

// failing reports whether a value that was assigned to the result of a function which may
// fail is its error.
func (c *checker) failing(value int32) bool {
	for at := c.info.Conv[value]; at != 0; at = c.info.Convs[at].Next {
		if c.info.Convs[at].Kind == ConvError {
			return true
		}
	}
	return false
}

// leavesThrough records a `break` or a `continue` of the statement t that stands in
// the body of a loop over a function, where t is around that loop: the body, and
// every such body between it and t, is left by it.
func (c *checker) leavesThrough(t target, again bool) {
	for fi := c.fn; fi >= 0 && fi != t.fn && c.info.Funcs[fi].Loop; fi = c.info.Funcs[fi].Outer {
		f := c.info.Funcs[fi]
		if f.Outer == t.fn && f.Range == t.node {
			return // the loop itself
		}
		known := false
		for _, e := range f.Exits {
			known = known || (e.Continue == again && e.Target == t.node)
		}
		if !known {
			f.Exits = append(f.Exits, Exit{Continue: again, Target: t.node})
			c.info.Funcs[fi] = f
		}
	}
}

// yieldOf returns the type of `yield`, the one parameter of a function that a loop
// ranges over, or reports why a loop cannot range over the function. sig is the type
// of the function, and x what the loop wrote.
func (c *checker) yieldOf(node int32, x operand, sig types.Type) (types.Type, bool) {
	T := &c.info.Types
	n := c.tree.Node(node)
	over := "`" + c.text(n.B) + "`"
	form := "a loop ranges over a function that takes one parameter and returns nothing, as `func(yield func(V) bool)` is: the function calls `yield` with the value of each turn, and `yield` returns false when the loop has ended"
	refuse := func(label string, help []string, fixes []diag.Fix) (types.Type, bool) {
		c.report(diag.Diagnostic{
			Code:    diag.InvalidRange,
			Message: "a loop cannot range over " + over + ", " + c.aFunction(x, sig),
			Primary: diag.Label{Span: c.span(n.B), Text: label},
			Notes:   []string{form},
			Help:    help,
			Fixes:   fixes,
		})
		return types.Invalid, false
	}
	if sig == types.Invalid || T.Kind(sig) != types.KindFunc {
		return types.Invalid, false
	}
	results := T.Results(sig)
	if T.Count(sig) == 0 && T.Count(results) == 1 {
		// `range s.All`, where `All` returns the function or the value to range over.
		if inner := T.Underlying(T.At(results, 0)); T.Kind(inner) == types.KindFunc && c.rangeable(inner) {
			end := c.span(n.B).End
			return refuse("this function takes no `yield`: it returns the function to range over", []string{}, []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "()", Text: "call it, and range over what it returns"}})
		}
		switch T.Under(T.At(results, 0)) {
		case types.KindSlice, types.KindArray, types.KindMap:
			end := c.span(n.B).End
			return refuse("this function takes no `yield`: it returns "+c.a(T.At(results, 0)), []string{}, []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "()", Text: "call it, and range over what it returns"}})
		}
	}
	switch {
	case T.Count(sig) != 1 || T.Variadic(sig):
		takes := "takes " + plural(T.Count(sig), "parameter")
		if T.Count(sig) == 0 {
			takes = "takes no parameter"
		}
		if T.Variadic(sig) {
			takes = "takes any number of arguments"
		}
		return refuse("this function "+takes+", and one that a loop ranges over takes one: the function `yield`, which the body of the loop becomes", []string{}, []diag.Fix{})
	case T.Count(results) == 1 && T.Under(T.At(results, 0)) == types.KindResult:
		// `func(yield func(int) bool) ! E`, with a value or without one.
		return refuse("this function can fail with "+c.a(T.Err(T.At(results, 0)))+", and a loop has no place for the error of the function it ranges over", []string{"to hand an error out of the loop, assign it to a variable that is declared before the loop"}, []diag.Fix{})
	case T.Count(results) != 0:
		return refuse("this function returns "+pick(T.Count(results) == 1, "a value", "values")+", and a loop has no place for what the function it ranges over returns", []string{"to hand a value out of the loop, assign it to a variable that is declared before the loop"}, []diag.Fix{})
	}
	yield := T.At(sig, 0)
	if yield == types.Invalid {
		return types.Invalid, false
	}
	y := T.Promising(T.Underlying(yield))
	switch {
	case T.Kind(y) != types.KindFunc:
		return refuse("its parameter is "+c.a(yield)+", not a function: there is nothing the body of the loop could be passed as", []string{}, []diag.Fix{})
	case T.ParamMode(sig, 0) != types.ModeDefault:
		mode := pick(T.ParamMode(sig, 0) == types.ModeSink, "sink", "inout")
		why := "a function that is given away may be kept and called after the loop has ended"
		if mode == "inout" {
			why = "the function could put another function in its place"
		}
		return refuse("its parameter is taken with `"+mode+"`, and the body of a loop is only lent to be called: "+why, []string{"declare the parameter without `" + mode + "`: a function parameter in the default mode is lent to be called"}, []diag.Fix{})
	case !T.IsMutating(yield):
		return refuse("its parameter is "+c.a(yield)+", a function that changes nothing it captured, and the body of a loop changes the function around it: its variables, and where the loop stands", []string{"write the type of the parameter as `" + c.typeName(y) + "`: a function type that is written as the type of a parameter is a `mutating func`"}, []diag.Fix{})
	case T.Variadic(y):
		return refuse("its `yield` takes any number of values, and a loop has variables for at most two", []string{}, []diag.Fix{})
	case T.Count(y) > 2:
		return refuse("its `yield` takes "+strconv.Itoa(T.Count(y))+" values, and a loop has variables for at most two", []string{"yield the values in a struct, and range over that"}, []diag.Fix{})
	}
	back := T.Results(y)
	if T.Count(back) != 1 || T.At(back, 0) != types.Bool {
		returns := "returns nothing"
		switch {
		case T.Count(back) == 1 && T.At(back, 0) != types.Invalid:
			returns = "returns " + c.a(T.At(back, 0))
		case T.Count(back) > 1:
			returns = "returns " + strconv.Itoa(T.Count(back)) + " values"
		}
		return refuse("its `yield` "+returns+", and the body of a loop returns a `bool`: false says that the loop has ended, and the function must then return", []string{"declare the parameter as `yield func(...) bool`, and return when a call of it gives false"}, []diag.Fix{})
	}
	if T.Borrows(y) {
		return refuse("its `yield` returns a `bool` that borrows from what it is passed, and the body of a loop returns one of its own", []string{"declare the parameter without the clause: `yield func(...) bool`"}, []diag.Fix{})
	}
	return yield, true
}

// rangeable reports whether a loop can range over a function of the type sig, without
// a word on why not.
func (c *checker) rangeable(sig types.Type) bool {
	T := &c.info.Types
	if T.Count(sig) != 1 || T.Variadic(sig) || T.Count(T.Results(sig)) != 0 || T.ParamMode(sig, 0) != types.ModeDefault {
		return false
	}
	yield := T.At(sig, 0)
	if yield == types.Invalid || !T.IsMutating(yield) {
		return false
	}
	y := T.Promising(T.Underlying(yield))
	if T.Kind(y) != types.KindFunc || T.Variadic(y) || T.Count(y) > 2 {
		return false
	}
	if T.Borrows(y) {
		return false
	}
	back := T.Results(y)
	return T.Count(back) == 1 && T.At(back, 0) == types.Bool
}

// aFunction says what a function that a loop is written over is, for a message: "a
// function of the type `func(int) int`".
func (c *checker) aFunction(x operand, sig types.Type) string {
	// The type as a program writes it: the mark of a `from` clause has no spelling.
	sig = c.info.Types.Owning(sig)
	switch x.mode {
	case modeFunc:
		return "a function of the type `" + c.typeName(sig) + "`"
	case modeMethod:
		return "a method of the type `" + c.typeName(sig) + "`"
	}
	return c.describe(x)
}

// rangeFunc checks a `range` loop over a function, which x is. The scope of the loop
// is open.
func (c *checker) rangeFunc(node int32, label string, x operand) {
	T := &c.info.Types
	n := c.tree.Node(node)
	count := c.tree.ListLen(n.A)
	sig := types.Invalid
	switch x.mode {
	case modeFunc, modeMethod:
		fi := c.info.Objects[x.obj].Func
		c.resolve(c.info.Funcs[fi].Object)
		f := c.info.Funcs[fi]
		if f.Template() {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidRange,
				Message: "a loop cannot range over `" + c.text(n.B) + "` without its type arguments",
				Primary: diag.Label{Span: c.span(n.B), Text: "`" + f.Name + "` is declared with type parameters, and nothing here says what they are"},
				Notes:   []string{"the type arguments of a call are worked out from its arguments; the one argument of this call is the body of the loop, whose variables take their types from the function"},
				Help:    []string{"write the type arguments, as in `range " + c.text(n.B) + "[int]`"},
			})
			c.loopAnyway(node, label)
			return
		}
		sig = f.Sig
	default:
		sig = T.Promising(T.Underlying(x.typ))
	}
	yield, ok := c.yieldOf(node, x, sig)
	if !ok {
		c.loopAnyway(node, label)
		return
	}
	y := T.Promising(T.Underlying(yield))
	if count > T.Count(y) {
		yields := "yields " + plural(T.Count(y), "value") + " on each turn"
		if T.Count(y) == 0 {
			yields = "yields no value"
		}
		d := diag.Diagnostic{
			Code:    diag.InvalidRange,
			Message: "`" + c.text(n.B) + "` " + yields + ", and this loop has " + plural(count, "variable"),
			Primary: diag.Label{Span: c.span(c.tree.ListAt(n.A, T.Count(y))), Text: "there is nothing for this variable"},
			Related: []diag.Label{{Span: c.span(n.B), Text: "its `yield` is " + c.a(yield)}},
			Notes:   []string{"the variables of a loop over a function are the parameters of its `yield`, in their order"},
		}
		if T.Count(y) == 0 {
			d.Help = []string{"write the loop without variables: `for range " + c.text(n.B) + " { ... }`"}
		}
		c.report(d)
		c.loopAnyway(node, label)
		return
	}
	lit := c.tree.ListAt(c.tree.Node(n.D).B, 0)
	c.loopOf[lit] = node
	c.targets = append(c.targets, target{node: node, label: label, loop: true, fn: c.fn})
	c.callAs(n.D, x)
	c.leaveTarget()
}

// loopAnyway checks the body of a `range` loop that could not be checked as a loop
// over a function, for its own mistakes: its variables are declared without a type.
func (c *checker) loopAnyway(node int32, label string) {
	n := c.tree.Node(node)
	for i := 0; i < c.tree.ListLen(n.A); i++ {
		v := c.tree.ListAt(n.A, i)
		if n.Op == syntax.Define && c.tree.Node(v).Kind == syntax.NodeIdent {
			c.variable(v, types.Invalid, local{}, 0, 0)
		} else if n.Op != syntax.Define {
			c.target(v)
		}
	}
	c.targets = append(c.targets, target{node: node, label: label, loop: true, fn: c.fn})
	c.stmt(n.C)
	c.leaveTarget()
}

// loopBody checks the body of a `range` loop over a function as the function it is
// passed as: node is the NodeFuncLit that the parser made of it. The type that is
// expected of it is that of `yield`, and its parameters are the variables of the loop.
func (c *checker) loopBody(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	loop := c.loopOf[node]
	r := c.tree.Node(loop)
	c.useNode = 0
	want := types.Invalid
	if c.wantLit == node+1 {
		want = c.wantType
	}
	c.wantLit = 0
	if loop == 0 || want == types.Invalid {
		return invalid()
	}
	y := T.Promising(T.Underlying(want))
	if T.Kind(y) != types.KindFunc {
		return invalid()
	}
	count := c.tree.ListLen(r.A)
	fi := int32(len(c.info.Funcs))
	obj := c.add(Object{Kind: ObjFunc, Func: fi, Type: y, state: resolved})
	f := Func{Decl: node, Object: obj, Lit: true, Loop: true, Range: loop, Outer: c.fn, Pkg: c.at, File: c.file, Sig: y, Params: []int32{}, Results: []int32{}, Exits: []Exit{}, Rets: []int32{}}
	valid := true
	for i := 0; i < T.Count(y); i++ {
		o := Object{Kind: ObjVar, Type: T.At(y, i), Func: fi, Param: true, Mode: T.ParamMode(y, i), Whole: T.ParamWhole(y, i), NoCall: T.ParamReads(y, i), state: resolved}
		valid = valid && o.Type != types.Invalid
		if i < count && r.Op == syntax.Define {
			v := c.tree.ListAt(r.A, i)
			if c.tree.Node(v).Kind != syntax.NodeIdent {
				c.report(diag.Diagnostic{
					Code:    diag.NoNewVariables,
					Message: "`:=` declares variables, and `" + c.text(v) + "` is not a name",
					Primary: diag.Label{Span: c.span(v), Text: "only names can stand on the left of `:=`"},
					Help:    []string{"to assign to it, write `=`"},
				})
			} else {
				o.Ident, o.Name, o.Loop = v, c.tree.Name(v), true
				c.info.TypeOf[v] = o.Type
			}
		}
		f.Params = append(f.Params, c.add(o))
	}
	f.Results = append(f.Results, c.add(Object{Kind: ObjVar, Type: types.Bool, Func: fi, Result: true, state: resolved}))
	// How the body was left, for the function around the loop to read.
	f.State = c.add(Object{Kind: ObjVar, Type: types.Int, Func: c.fn, Used: true, state: resolved})
	c.info.Funcs = append(c.info.Funcs, f)
	writes := len(c.litWrites)
	saved := c.enter(fi)
	// The body is part of the function around the loop for what `break`, `continue`
	// and a label refer to.
	c.targets, c.labels = saved.targets, saved.labels
	c.open()
	for _, p := range f.Params {
		c.declare(p)
	}
	if r.Op == syntax.Assign {
		// `for k, v = range f`: each turn assigns what it is given.
		for i := 0; i < count; i++ {
			v := c.tree.ListAt(r.A, i)
			lhs, blank := c.target(v)
			t := T.At(y, i)
			if blank || lhs.mode == modeInvalid || t == types.Invalid {
				continue
			}
			if !T.IsCopy(t) && T.ParamMode(y, i) != types.ModeSink {
				c.report(diag.Diagnostic{
					Code:    diag.RangeCopiesMove,
					Message: "this loop would copy each value that `" + c.text(r.B) + "` yields into `" + c.text(v) + "`, and " + c.a(t) + " is never copied silently",
					Primary: diag.Label{Span: c.span(v), Text: "`" + c.text(v) + "` would be a copy of the value"},
					Notes:   []string{c.moves(t) + ": each value has one owner, and the function lends the value to the loop for one turn"},
					Help:    []string{"declare the variables of the loop with `:=`: each is then the value where it is, for that turn"},
				})
				continue
			}
			context, decl := c.contextOf(v)
			c.assignable(t, lhs.typ, v, 0, "the value of this loop", context, decl)
		}
	}
	// The block of the loop is a scope of its own, inside that of the loop variables,
	// as in every loop: `v := v * 10` declares a variable of the turn.
	c.open()
	c.stmtList(c.tree.Node(n.C).A)
	c.closeScope()
	c.followAgain(writes)
	c.closeScope()
	saved.labels = c.labels
	c.leaveFunc(saved)
	if c.fn < 0 || !c.info.Funcs[c.fn].Lit {
		c.litWrites = []litWrite{}
	}
	c.captures(fi)
	f = c.info.Funcs[fi]
	if r.Op == syntax.Assign {
		// The variables that each turn assigns are written by the body, and are no
		// part of its text.
		list, seen := f.Captures, map[string]bool{}
		for _, held := range list {
			seen[c.placeKey(held.Node)] = true
		}
		for i := 0; i < count; i++ {
			c.capturesIn(c.tree.ListAt(r.A, i), fi, &list, seen)
		}
		f.Captures = list
	}
	// What no name reaches: where the loop stands, and the values of a `return` on
	// their way out.
	f.Captures = append(f.Captures, Capture{Obj: f.State, Type: types.Int})
	if home := c.returnsFrom(); f.Returns && home >= 0 {
		for _, ret := range c.info.Funcs[home].Rets {
			f.Captures = append(f.Captures, Capture{Obj: ret, Type: c.info.Objects[ret].Type})
		}
	}
	if home := c.returnsFrom(); f.PutsOff && home >= 0 {
		f.Captures = append(f.Captures, Capture{Obj: c.info.Funcs[home].Later, Type: types.Int})
	}
	// The body writes where the loop stands, whatever else it does.
	f.Mutates = true
	c.info.Funcs[fi] = f
	if !valid {
		return invalid()
	}
	return operand{mode: modeValue, typ: T.Mutating(y)}
}

// changesInLoop returns, as the program would write it, a method to range over that lets the
// loop of a loop variable change what it reads: `nodes.Each` where the loop ranges over
// `nodes.All()`. It is empty where the type has no such method.
func (c *checker) changesInLoop(obj int32) string {
	o := c.info.Objects[obj]
	if !o.Loop || o.Func < 0 || !c.info.Funcs[o.Func].Loop {
		return ""
	}
	call := c.tree.Node(c.strip(c.tree.Node(c.info.Funcs[o.Func].Range).B))
	if call.Kind != syntax.NodeCall {
		return ""
	}
	sel := c.tree.Node(c.strip(call.A))
	if sel.Kind != syntax.NodeSelector {
		return ""
	}
	if name := c.changingLoop(c.info.TypeOf[sel.A]); name != "" {
		return c.receiverText(sel.A) + "." + name
	}
	return ""
}

// rangedBy names, for a message, what the loop of a loop variable ranges over, as it
// is written: "`s.All`".
func (c *checker) rangedBy(obj int32) string {
	o := c.info.Objects[obj]
	if !o.Loop || o.Func < 0 || !c.info.Funcs[o.Func].Loop {
		return "the function"
	}
	return "`" + c.text(c.tree.Node(c.info.Funcs[o.Func].Range).B) + "`"
}
