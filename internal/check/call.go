package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// argument checks one argument of a call. A call without a value is reported here,
// in the words that fit an argument.
func (c *checker) argument(node int32) operand {
	x := c.expr(node)
	if x.mode == modeNoValue {
		c.noValue(node, "so it cannot be an argument")
		x.mode = modeInvalid
	}
	return x
}

// rest checks the arguments from a position on only for their own mistakes, after the
// call itself could not be checked.
func (c *checker) rest(list int32, from int) {
	for i := from; i < c.tree.ListLen(list); i++ {
		if arg := c.tree.ListAt(list, i); c.isBorrow(arg) {
			// What is called is unknown, and it may take the argument by `inout`:
			// the `&` is in its place as far as anyone can tell.
			c.borrowed(arg)
			continue
		}
		// It may take a `once func` as well.
		c.onceArg = c.strip(c.tree.ListAt(list, i))
		x := c.argument(c.tree.ListAt(list, i))
		c.onceArg = 0
		if x.mode == modeType {
			// What is called is unknown, and it may take a type, as `new(int)` does.
			continue
		}
		c.unplaced(&x)
	}
}

// unplaced checks an operand by itself, where the place it goes to could not be checked.
// `none` and `unsafe.Null` would have taken their type from that place, and are not asked
// for one on top of what was reported.
func (c *checker) unplaced(x *operand) {
	if x.mode == modeNone {
		return
	}
	c.single(x)
	if x.typ != types.UntypedNull {
		c.defaultType(x)
	}
}

// call checks a call, which may be a conversion or the call of a builtin.
func (c *checker) call(node int32) operand {
	n := c.tree.Node(node)
	count := c.tree.ListLen(n.B)
	if callee := c.strip(n.A); c.tree.Node(callee).Kind == syntax.NodeString {
		d := diag.Diagnostic{
			Code:    diag.NotCallable,
			Message: "a string cannot be called",
			Primary: diag.Label{Span: c.span(n.A), Text: "this is a string, not a function"},
			Notes:   []string{"only functions can be called"},
		}
		if count == 0 {
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "println(" + c.tree.Text(n.A) + ")", Text: "to print the string, pass it to `println`", Choice: true}}
		}
		c.report(d)
		c.rest(n.B, 0)
		return invalid()
	}
	if g, ok := c.madeNames[n.A]; ok && g.fn < 0 && g.as == types.Invalid {
		return c.measuredField(node, n.A, g)
	}
	// How the value of the call is used, for a call whose result borrows.
	use := c.usedAs(node)
	opened := c.opens == node || use == useDropped
	read, readAs := c.partRead, c.partUse
	c.expect(n.A, useCalled)
	if c.starts(node) {
		c.expect(n.A, useStarted)
	} else {
		c.onlyLooks(n.A)
		c.partUse.called = true
	}
	f := c.expr(n.A)
	c.useNode, c.partRead = 0, 0
	if f.mode == modeType {
		c.partRead, c.partUse = read, readAs // an `or` that is only read under another name
	}
	if c.starts(node) && f.mode == modeMethod && !c.receiverStarted(node) {
		c.rest(n.B, 0)
		return invalid()
	}
	x := c.callAs(node, f)
	if _, _, ok := c.cursorOf(x.typ); ok && x.mode == modeValue && c.info.Calls[node].Kind == CallFunc && !c.graphKnown(c.tree.ListAt(n.B, 0), c.info.Calls[node].Func, true) {
		return invalid()
	}
	if x.mode == modeValue && c.info.Types.Kind(x.typ) == types.KindTuple && c.info.Types.Borrows(c.info.Funcs[c.info.Calls[node].Func].Sig) {
		return c.partsOf(node, node, x)
	}
	if x.mode == modeValue && c.severalIn(x.typ) && c.info.Types.Borrows(c.info.Funcs[c.info.Calls[node].Func].Sig) {
		return c.severalOpened(node, x, opened || c.returnedWhole == node)
	}
	if len(x.lenders) > 0 && x.lenders[0].call == node && c.info.Lends(c.info.Funcs[c.info.Calls[node].Func]) {
		return c.placeOfCall(node, x, opened)
	}
	if len(x.lenders) > 0 {
		x.node = node
		c.carriedAt(node, &x, use)
	}
	return x
}

// callAs checks a call whose function has been read as f. A `range` loop over a
// function is such a call: the loop has read what it ranges over to see what it is.
func (c *checker) callAs(node int32, f operand) operand {
	n := c.tree.Node(node)
	switch f.mode {
	case modeInvalid:
		c.rest(n.B, 0)
		return invalid()
	case modeType:
		if T := &c.info.Types; c.bareCell(f.typ) && !c.leadsBack(node, f.typ) {
			if T.IsRoom(f.typ) {
				return c.roomOf(node, f.typ)
			}
			return c.cellOf(node, f.typ)
		}
		return c.conversion(node, f.typ)
	case modeBuiltin:
		return c.builtin(node, c.info.Objects[f.obj].Builtin)
	case modeFunc, modeMethod:
		fi := c.info.Objects[f.obj].Func
		if c.info.Funcs[fi].Template() {
			// The type arguments, or those the call did not write, are worked out
			// from the arguments.
			list, partly := c.partial[c.strip(n.A)]
			if !partly {
				list = []types.Type{}
			}
			return c.argumentsFor(node, fi, true, list)
		}
		kind := CallFunc
		if f.mode == modeMethod {
			kind = CallMethod
		}
		if c.info.Funcs[fi].Abstract {
			kind = CallInterface
		}
		c.info.Calls[node] = Call{Kind: kind, Func: fi}
		if c.info.Funcs[fi].Unsafe {
			c.crossing(node, n.A, crossCall)
		}
		if c.info.Funcs[fi].Extern {
			c.crossing(node, n.A, crossExtern)
		}
		return c.arguments(node, fi)
	case modeNoValue:
		c.noValue(n.A, "so there is nothing here to call")
		c.rest(n.B, 0)
		return invalid()
	}
	c.single(&f)
	called := f.typ
	if T := &c.info.Types; f.mode != modeInvalid && T.Under(f.typ) == types.KindFunc {
		return c.callValue(node, f)
	}
	if f.mode != modeInvalid && c.info.Types.IsCFunc(f.typ) {
		return c.callPointer(node, f)
	}
	if T := &c.info.Types; f.mode != modeInvalid && c.wraps(f.typ) && (T.Under(T.Elem(f.typ)) == types.KindFunc || T.IsCFunc(T.Elem(f.typ))) {
		c.mayBeAbsent(f, "`"+c.text(n.A)+"` cannot be called: it "+c.lost(f.typ), true)
		c.rest(n.B, 0)
		return invalid()
	}
	if T := &c.info.Types; f.mode != modeInvalid && T.IsShared(f.typ) && T.IsMutating(T.Elem(T.Underlying(f.typ))) {
		// With the `*` that is missing the call would be refused as well.
		c.sharedCalled(n.A, n.A, "called")
		c.rest(n.B, 0)
		return invalid()
	}
	if f.mode != modeInvalid && c.info.Types.Underlying(f.typ) != types.Invalid { // a type with an error of its own says nothing here
		d := diag.Diagnostic{
			Code:    diag.NotCallable,
			Message: "`" + c.text(n.A) + "` is " + c.describe(f) + " and cannot be called",
			Primary: diag.Label{Span: c.span(n.A), Text: "this is not a function"},
			Notes:   []string{"only functions can be called"},
		}
		if !c.starWanted(&d, n.A, called, true, func(elem types.Type) bool { return c.oneKind(elem, types.KindFunc) || c.info.Types.IsCFunc(elem) }) {
			c.shapeless(&d, called, "a call", "~func(int) int", "")
		}
		c.stillToCome(&d, n.A, called, func(elem types.Type) bool { return c.oneKind(elem, types.KindFunc) })
		c.readPacked(&d, n.A, called, c.info.Types.IsCFunc)
		c.sharedAsName(&d, n.A)
		c.report(d)
	}
	c.rest(n.B, 0)
	return invalid()
}

// results returns what a call of a function yields.
func (c *checker) results(fi int32) operand {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	list := []types.Type{}
	for _, r := range f.Results {
		t := c.info.Objects[r].Type
		if t == types.Invalid {
			return invalid()
		}
		list = append(list, t)
	}
	if f.Fails {
		// A function that can fail yields one value: its results, or the error.
		switch {
		case f.Err == types.Invalid:
			return invalid()
		case len(list) == 1:
			return operand{mode: modeValue, typ: T.Result(list[0], f.Err)}
		}
		return operand{mode: modeValue, typ: T.Result(T.Tuple(list), f.Err)}
	}
	switch len(list) {
	case 0:
		return operand{mode: modeNoValue}
	case 1:
		return operand{mode: modeValue, typ: list[0]}
	}
	return operand{mode: modeValue, typ: T.Tuple(list)}
}

// expectedAt returns the type that argument i of the call node is expected as, the
// type parameters of the call that nothing has said yet, and what a message calls the
// parameter. Where the call works its type arguments out (infer), the type is that of
// the parameter with what the written list and the arguments in args say so far in
// place.
func (c *checker) expectedAt(node int32, fi int32, name string, i int, infer bool, written []types.Type, args []operand) (types.Type, []types.Type, string) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	want, context, _ := c.parameterAt(node, fi, name, i)
	unsaid := []types.Type{}
	if nparams := len(f.Params); infer && nparams > 0 {
		spread := c.tree.Node(node).Flag&syntax.FlagVariadic != 0
		declared := c.info.Objects[f.Params[min(i, nparams-1)]].Type
		if T.Variadic(f.Sig) && i >= nparams-1 && !spread && declared != types.Invalid {
			declared = T.Elem(declared)
		}
		want, unsaid = c.expectedSoFar(fi, written, args, spread, declared)
	}
	return want, unsaid, context
}

// parameter returns the type argument i of a call must have, what to call the
// parameter in a message, and the node that declares it.
func (c *checker) parameter(fi int32, name string, i int) (types.Type, string, int32) {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	at := min(i, len(f.Params)-1)
	o := c.info.Objects[f.Params[at]]
	t := o.Type
	if T.Variadic(f.Sig) && i >= len(f.Params)-1 && t != types.Invalid {
		t = T.Elem(t)
	}
	if o.Name == "" || o.Name == "_" {
		return t, "argument " + strconv.Itoa(i+1) + " of `" + name + "`", 0
	}
	return t, "parameter `" + o.Name + "` of `" + name + "`", o.Ident
}

// parameterAt is parameter for the call at node. A call through a value is checked against
// the first function that was written with its type (signatureFor), which may have nothing
// to do with the value: its parameters are then not those that a message can name.
func (c *checker) parameterAt(node int32, fi int32, name string, i int) (types.Type, string, int32) {
	t, context, decl := c.parameter(fi, name, i)
	if c.typeAlone(node, fi) {
		return t, "argument " + strconv.Itoa(i+1) + " of `" + name + "`", 0
	}
	return t, context, decl
}

// typeAlone reports whether nothing but the type is known of the function that the call at
// node calls: it is a value, and the function fi that the call is checked against is not
// what the value was declared with, as it is in `f func(n int)`, `f := func(n int) {}`,
// `f := g`, and for a value of a type `Visit` that is declared as `func(n int)`. It is asked
// for every call of a value, so it looks at a few nodes and no more.
func (c *checker) typeAlone(node int32, fi int32) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	decl, callee := c.info.Funcs[fi].Decl, c.strip(n.A)
	switch {
	case n.Kind == syntax.NodeCall && c.info.Calls[node].Kind == CallPointer:
		return true
	case n.Kind != syntax.NodeCall || c.info.Calls[node].Kind != CallValue || decl != 0 && decl == callee:
		return false
	case decl == 0:
		return true
	}
	if t := c.info.TypeOf[callee]; t != types.Invalid && T.Kind(t) == types.KindNamed && T.Decl(t) != 0 && c.strip(c.tree.Node(T.Decl(t)).B) == decl {
		return false
	}
	at := c.calledFrom(n.A)
	if at == 0 {
		return true
	}
	if c.tree.Node(callee).Kind == syntax.NodeIdent {
		if lit := c.info.Objects[c.info.Ref[callee]].Lit; lit != 0 {
			return c.info.Funcs[lit-1].Decl != decl
		}
		// `f := g`: the statement stands right behind its two names.
		if int(at)+2 < len(c.tree.Nodes) {
			if s := c.tree.Node(at + 2); s.Kind == syntax.NodeAssign && s.Op == syntax.Define && c.tree.ListLen(s.A) == 1 && c.tree.ListAt(s.A, 0) == at {
				g := c.info.Objects[c.info.Ref[at+1]]
				return g.Kind != ObjFunc || c.info.Funcs[g.Func].Decl != decl
			}
		}
	}
	const near = 200 // the names of a group and the word of a mode stand between
	from, to := c.span(at).End, c.span(decl).Start
	return to < from || to-from > near || strings.ContainsAny(c.tree.File.Text[from:to], "(){}[];\n")
}

// calledFrom returns the name that declares the variable or the field whose value a call
// calls, or 0 where the value has no name.
func (c *checker) calledFrom(callee int32) int32 {
	T := &c.info.Types
	callee = c.strip(callee)
	switch n := c.tree.Node(callee); {
	case n.Kind == syntax.NodeIdent:
		return c.info.Objects[c.info.Ref[callee]].Ident
	case n.Kind == syntax.NodeSelector && c.info.Sel[callee] != 0:
		t := c.info.TypeOf[c.strip(n.A)]
		if t != types.Invalid && T.Points(t) {
			t = T.Elem(T.Underlying(t))
		}
		return c.fieldDecl(t, c.info.Selections[c.info.Sel[callee]], c.tree.Name(n.B))
	}
	return 0
}

// arguments checks the arguments of a call of a function or method of the file.
func (c *checker) arguments(node int32, fi int32) operand {
	return c.argumentsFor(node, fi, false, []types.Type{})
}

// argumentsFor does the work of arguments. With infer, fi is a function with type
// parameters, and written are the type arguments that the call wrote: the arguments are
// checked by themselves, the rest of the type arguments is worked out from them (see
// infer), and they are then passed to the instance, as to any function.
func (c *checker) argumentsFor(node int32, fi int32, infer bool, written []types.Type) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	c.resolve(c.info.Funcs[fi].Object)
	f := c.info.Funcs[fi]
	name := c.text(n.A)
	result := invalid()
	if !infer {
		result = c.results(fi)
	}
	variadic := T.Variadic(f.Sig)
	nparams, nargs := len(f.Params), c.tree.ListLen(n.B)
	values := c.valuesOf(node, fi)
	args := []operand{}
	// later lists the arguments whose check as a function that is lent waits for the
	// type arguments: what their parameter is depends on them.
	later := []int{}
	for i := 0; i < nargs; i++ {
		c.oneCall = c.strip(c.tree.ListAt(n.B, i))
		if arg := c.tree.ListAt(n.B, i); f.Dots > 0 && i >= nparams {
			// Behind the `...` of a function of C: nothing says what is expected.
			if c.isBorrow(arg) {
				args = append(args, c.borrowed(arg))
			} else {
				args = append(args, c.argument(arg))
			}
		} else if c.isBorrow(arg) {
			if nparams > 0 {
				at := f.Params[min(i, nparams-1)]
				if p := c.info.Objects[at]; p.Mode == types.ModeInout && !p.Whole && T.CalledUnder(p.Type) {
					// A function value that is lent to be called, and never replaced:
					// one that borrows may stand there.
					c.expect(c.operandOf(arg), useLent)
				} else if p.Mode == types.ModeInout {
					// Lent as the variable that holds it: the words for a function
					// value that borrows, which is no such variable.
					c.varArg, c.varParam = c.strip(c.operandOf(arg)), at
				}
			}
			args = append(args, c.borrowed(arg))
			c.useNode, c.varArg, c.varParam = 0, 0, 0
		} else {
			if nparams > 0 {
				// A function passed for a parameter in the default mode is lent for the
				// call, so a literal there may borrow what it captures.
				p := c.info.Objects[f.Params[min(i, nparams-1)]]
				// A parameter whose type is a type parameter takes a function when
				// the type argument is one; the argument is read as one that may be,
				// and checked once the type argument is known.
				open := infer && p.Type != types.Invalid && T.IsParam(p.Type) && T.Under(p.Type) != types.KindFunc
				// What the argument is expected as, where it is a function literal
				// or a function with type parameters: the type of its parameter, as
				// far as the list and the arguments before it say it.
				// Only a function literal, and a function with type parameters where
				// the type of the parameter is known, ask what is expected of them.
				want, unsaid, context := types.Invalid, []types.Type{}, ""
				if !infer || c.tree.Node(c.strip(arg)).Kind == syntax.NodeFuncLit {
					want, unsaid, context = c.expectedAt(node, fi, name, i, infer, written, args)
				}
				c.expecting(arg, want, unsaid, context)
				if open && p.Mode == types.ModeDefault {
					// Unless the list or an argument before this one has said that
					// the type argument is no function type: the argument is then
					// read as for any other parameter, and a function literal in it
					// is a value that is kept.
					said := c.saidSoFar(fi, written, args, n.Flag&syntax.FlagVariadic != 0, p.Type)
					open = said == types.Invalid || T.Under(said) == types.KindFunc
				}
				if i < len(f.Params) && p.Mode != types.ModeInout && p.Type != types.Invalid && !(variadic && i >= nparams-1) {
					c.litArg, c.argFor, c.argThrough = c.strip(arg), f.Params[i], 0
					if callee := c.strip(n.A); c.info.Calls[node].Kind == CallValue && f.Decl != callee {
						c.argFor, c.argThrough = 0, callee
					}
					if T.IsOnce(p.Type) {
						c.onceArg = c.strip(arg)
					}
				}
				if i >= nparams && !variadic {
					c.onceArg = c.strip(arg) // one too many, which is reported for all of them
				}
				inside := i < nparams && !(variadic && i >= nparams-1) && c.optionalLent(node, fi, f.Params[i]) && c.callsInside(p.Type)
				if p.Mode == types.ModeDefault && p.Type != types.Invalid && (T.Under(p.Type) == types.KindFunc || open || inside) && !(variadic && i >= nparams-1) {
					before := len(c.diags)
					c.expect(arg, useLent)
					if c.starts(node) {
						c.expect(arg, useStored) // the goroutine owns it, and lends it
					} else {
						c.onlyLooks(arg)
						c.partUse.called = true
					}
					x := c.argument(arg)
					c.useNode, c.partRead = 0, 0
					// The function that is called may call it: the place that holds
					// it is reached as a call reaches it.
					// One that an instance only reads is lent as any other value is.
					if open && (x.mode == modeInvalid || T.Under(x.typ) != types.KindFunc) {
						// No function after all: what every other argument gets.
						c.borrowThroughLocal(arg, before, c.starts(node))
						if x.mode != modeInvalid && T.HoldsMutating(x.typ) {
							later = append(later, i)
						}
					} else if open {
						later = append(later, i)
					}
					if !infer && x.mode == modeFunc && c.info.Funcs[c.info.Objects[x.obj].Func].Template() {
						// A function with type parameters: the instance that the type
						// of the parameter asks for. Where the call still works out
						// its own type arguments, that waits until every argument
						// has said what it says (see infer).
						c.instanceFor(&x, want, unsaid, context, false)
					}
					if inside && x.mode != modeInvalid && T.Under(x.typ) != types.KindFunc {
						// `none`, or an optional that is lent as it is.
						c.borrowThroughLocal(arg, before, c.starts(node))
						if T.LendsMutating(x.typ, p.Type) && !c.alone(arg, x, "lent to be called") {
							x.mode = modeInvalid
						}
					} else if open || inside {
						// Asked about later, with the parameter that the instance has, or
						// where the argument is passed.
					} else if x.mode != modeInvalid && !p.NoCall && T.Under(x.typ) == types.KindFunc && !c.alone(arg, x, "lent to be called") {
						x.mode = modeInvalid
					} else if x.mode != modeInvalid && !c.usesUp(arg, x, "given to `"+name+"`") {
						x.mode = modeInvalid
					}
					c.onceArg, c.litArg = 0, 0
					args = append(args, x)
					continue
				}
			}
			before := len(c.diags)
			if nparams > 0 && i < nparams && c.info.Source(f) == f.Params[i] && c.info.Objects[f.Params[i]].Mode == types.ModeSink && !c.starts(node) {
				// The sequence that an adapter takes over, with what it borrows from.
				c.expect(arg, useGiven)
			}
			if i >= nparams-1 && values == ValuesLent && !c.starts(node) && c.lendsFunctions(node, fi) {
				// A literal may borrow what it captures here too: the function may call it, and keeps none.
				c.expect(arg, useLent)
			}
			if nparams > 0 && !infer {
				c.forNode, c.forType = c.strip(arg), c.info.Objects[f.Params[min(i, nparams-1)]].Type
			}
			if (i < nparams && c.info.Objects[f.Params[i]].Mode == types.ModeDefault && !(variadic && i == nparams-1) || i >= nparams-1 && values == ValuesLent) && !c.starts(node) {
				c.onlyLooks(arg)
			}
			x := c.argument(arg)
			c.useNode, c.forNode, c.onceArg, c.litArg, c.partRead = 0, 0, 0, 0, 0
			if x.parts != 0 && nargs == 1 && n.Flag&syntax.FlagVariadic == 0 && c.takesParts(f, T.Count(x.typ), variadic) {
				n.B, _ = c.partsFor(x, T.Count(x.typ), 0, 0)
				c.tree.Nodes[node] = n
				return c.argumentsFor(node, fi, infer, written)
			}
			if nparams > 0 && c.info.Objects[f.Params[min(i, nparams-1)]].Mode != types.ModeInout {
				c.borrowThroughLocal(arg, before, c.starts(node) || c.info.Objects[f.Params[min(i, nparams-1)]].Mode == types.ModeSink)
			}
			if !infer && nparams > 0 && x.mode == modeFunc && c.info.Funcs[c.info.Objects[x.obj].Func].Template() {
				// A function with type parameters, as above.
				want, unsaid, context := c.expectedAt(node, fi, name, i, infer, written, args)
				c.instanceFor(&x, want, unsaid, context, false)
			}
			if nparams > 0 && x.mode != modeInvalid && T.Under(x.typ) != types.KindFunc && T.HoldsMutating(x.typ) && !(variadic && i >= nparams-1) {
				// An optional that may hold a `mutating func`, or a value of a type
				// parameter whose types all hold one, lent to a parameter in the
				// default mode: the function that is called may call what it holds,
				// so the place is reached as a call reaches it. One that is wrapped
				// for the parameter is asked about where it is passed.
				if infer && T.Mentions(c.info.Objects[f.Params[min(i, nparams-1)]].Type) {
					later = append(later, i)
				} else if p := c.info.Objects[f.Params[min(i, nparams-1)]]; p.Mode == types.ModeDefault && !p.NoCall && T.LendsMutating(x.typ, p.Type) && !c.alone(arg, x, "lent to be called") {
					x.mode = modeInvalid
				}
			}
			args = append(args, x)
		}
	}
	worked := inference{bound: []types.Type{}, said: []int{}}
	template := fi
	if infer && nargs == nparams && c.cursorArgs(node, fi, args) {
		return invalid()
	}
	if infer && c.countsFit(node, args, nparams, variadic) {
		worked = c.infer(node, fi, written, args)
		if !worked.ok {
			if nargs == 1 && args[0].mode == modeValue && T.Kind(args[0].typ) == types.KindTuple {
				// The results of a call that were to be the arguments: nothing
				// more is said about them.
				return invalid()
			}
			for i := range args {
				if args[i].mode != modeInvalid && args[i].typ == types.UntypedNull {
					// The null pointer, which was to take its type from the
					// parameter: that there is none yet is what was reported.
					continue
				}
				if args[i].mode == modeFunc && c.info.Funcs[c.info.Objects[args[i].obj].Func].Template() {
					// A function with type parameters that waited for the type
					// arguments of this call: that they were not found is what
					// was reported, and it is no second mistake.
					args[i].mode = modeInvalid
					continue
				}
				c.discard(&args[i])
			}
			return invalid()
		}
		fi = worked.inst
		f = c.info.Funcs[fi]
		kind := CallFunc
		if f.Method {
			// A method with type parameters of its own: what was selected is
			// this instance of it.
			kind = CallMethod
			c.selected(c.strip(n.A), fi)
		}
		values = c.valuesOf(node, fi) // the elements have the types of the instance now
		c.info.Calls[node] = Call{Kind: kind, Func: fi}
		if f.Unsafe {
			c.crossing(node, n.A, crossCall)
		}
		result = c.results(fi)
		for _, i := range later {
			// What was left open above, for the parameter the instance has.
			p := c.info.Objects[f.Params[min(i, nparams-1)]]
			arg := c.tree.ListAt(n.B, i)
			switch {
			case args[i].mode == modeInvalid || p.Mode != types.ModeDefault || p.NoCall:
			case T.Under(p.Type) == types.KindFunc && T.Under(args[i].typ) == types.KindFunc && !c.alone(arg, args[i], "lent to be called"):
				args[i].mode = modeInvalid
			case T.Under(args[i].typ) != types.KindFunc && T.LendsMutating(args[i].typ, p.Type) && !c.alone(arg, args[i], "lent to be called"):
				args[i].mode = modeInvalid
			}
		}
	}
	spread := n.Flag&syntax.FlagVariadic != 0
	if f.Dots > 0 && spread {
		c.spreadBehindDots(node, name)
		for i := range args {
			c.discard(&args[i])
		}
		return result
	}
	if f.Dots > 0 {
		fi = c.dotted(fi, name, args)
		f = c.info.Funcs[fi]
		nparams = len(f.Params)
		call := c.info.Calls[node]
		call.Func = fi
		c.info.Calls[node] = call
	}

	if c.starts(node) {
		for i := range args {
			c.partNow = 0
			if arg := args[i].node; arg != 0 && c.tree.Node(arg).Kind == syntax.NodePart {
				c.partNow = arg
			}
			if nparams > 0 && !c.argumentStarted(args[i], c.info.Objects[f.Params[min(i, nparams-1)]], name) {
				args[i].mode = modeInvalid
			}
		}
		c.partNow = 0
	}

	// f(g()), where g returns several values that become the arguments.
	if nargs == 1 && !spread && args[0].mode == modeValue && T.Kind(args[0].typ) == types.KindTuple {
		parts := args[0].typ
		count := T.Count(parts)
		if f.Dots > 0 && count > nparams {
			c.partsBehindDots(args[0].node, name, count)
			return result
		}
		if count != nparams && !(variadic && count >= nparams-1) {
			c.argumentCount(node, fi, count, "`"+c.text(args[0].node)+"` returns "+strconv.Itoa(count)+" values")
			return result
		}
		for i := 0; i < count; i++ {
			t, context, decl := c.parameterAt(node, fi, name, i)
			if c.paramMode(fi, i) == types.ModeInout {
				if args[0].parts != 0 {
					c.partsLentOn(args[0], i, context, decl)
					return result
				}
				d := diag.Diagnostic{
					Code:    diag.MissingBorrow,
					Message: context + " is `inout`, so it takes a variable, and result " + strconv.Itoa(i+1) + " of `" + c.text(args[0].node) + "` is no variable",
					Primary: diag.Label{Span: c.span(args[0].node), Text: "the results of this call become the arguments"},
					Notes:   []string{"an `inout` parameter borrows the caller's value for writing, and the argument is written with `&`, which shows where the call is made that the value may come back changed"},
					Help:    []string{"store the results in variables first, and pass the one for " + context + " with `&`"},
				}
				if decl != 0 {
					d.Related = []diag.Label{{Span: c.span(decl), Text: "declared `inout` here"}}
				}
				c.report(d)
				continue
			}
			c.assignable(T.At(parts, i), t, args[0].node, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(args[0].node)+"`", context, decl)
		}
		call := c.info.Calls[node]
		call.Spread, call.Values = true, values
		c.info.Calls[node] = call
		c.lends(node, fi, args, &result, true)
		return result
	}

	if spread {
		last := c.tree.ListAt(n.B, nargs-1)
		if !variadic {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidVariadic,
				Message: "`" + name + "` does not take a variable number of arguments, so `...` cannot spread a slice into it",
				Primary: diag.Label{Span: source.Span{Start: c.span(last).Start, End: n.Span.End - 1}, Text: "`...` passes the elements of a slice as the arguments of a `...` parameter"},
				Related: []diag.Label{{Span: c.span(c.tree.Node(f.Decl).B), Text: "`" + name + "` has no `...` parameter"}},
			})
			for i := range args {
				c.discard(&args[i])
			}
			return result
		}
		if nargs != nparams {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidVariadic,
				Message: "with `...`, a call gives one argument for each parameter: `" + name + "` has " + strconv.Itoa(nparams) + ", and " + given(nargs),
				Primary: diag.Label{Span: source.Span{Start: c.span(last).Start, End: n.Span.End - 1}, Text: "this slice becomes the whole `...` parameter"},
				Notes:   []string{"a `...` parameter takes either separate values or one slice followed by `...`, never both"},
			})
			for i := range args {
				c.discard(&args[i])
			}
			return result
		}
		c.asArgument = true
		for i := range args {
			o := c.info.Objects[f.Params[i]]
			_, context, decl := c.parameterAt(node, fi, name, i)
			c.lendsWithin = c.optionalLent(node, fi, f.Params[i])
			c.pass(&args[i], o.Mode, o.Type, context, decl, false, f.Params[i])
			c.lendsWithin = false
		}
		c.asArgument = false
		c.lends(node, fi, args, &result, false)
		return result
	}

	if nargs != nparams && !(variadic && nargs >= nparams-1) {
		if arg := c.tree.ListAt(n.B, 0); nargs == 1 && args[0].mode == modeInvalid && c.isBorrow(arg) && c.oneOfSeveral(c.operandOf(arg)) {
			// `&` in front of a call that gives all the arguments was reported.
			return result
		}
		if held := args; nargs == 1 && held[0].mode == modeValue && (T.Under(held[0].typ) == types.KindResult || T.Under(held[0].typ) == types.KindOptional) && T.Kind(T.Value(held[0].typ)) == types.KindTuple && T.Count(T.Value(held[0].typ)) == nparams {
			// `f(g())`, where g returns as many values as f takes, or an error.
			c.mayBeAbsent(held[0], "`"+name+"` takes "+plural(nparams, "argument")+", and `"+c.text(held[0].node)+"` may hold an error in place of its "+strconv.Itoa(nparams)+" values", false)
			c.discard(&args[0])
			return result
		}
		c.argumentCount(node, fi, nargs, "")
		for i := range args {
			c.discard(&args[i])
		}
		if nargs == 0 && f.Sig != types.Invalid && c.rangeable(f.Sig) || c.info.Source(f) != 0 {
			// The report offered the function itself: that the call has no value is
			// not said on top of it. Nor is it said of a call that lends a place that
			// it lends none, where it does not say of what.
			result.mode = modeInvalid
		}
		return result
	}
	if values != ValuesKept {
		call := c.info.Calls[node]
		call.Values = values
		c.info.Calls[node] = call
	}
	c.asArgument = true
	for i := range args {
		t, context, decl := c.parameterAt(node, fi, name, i)
		before := len(c.diags)
		had := args[i].typ
		if args[i].mode == modeInvalid || args[i].mode == modeNone {
			had = types.Invalid
		}
		if args[i].mode == modeInvalid {
			c.nilStored(args[i].node, t, context, decl)
		}
		among := variadic && i >= nparams-1
		if !among {
			c.lentAsElement(node, i, &args[i], c.paramMode(fi, i), t)
		}
		c.partNow = 0
		if arg := args[i].node; arg != 0 && c.tree.Node(arg).Kind == syntax.NodePart {
			c.partNow = arg
		}
		// The values of a `...` parameter are stored in a slice that is made for the call,
		// which most of them are only lent to.
		c.lendsWithin = !among && c.optionalLent(node, fi, c.paramOf(fi, i))
		if c.amongValues = among && values == ValuesLent; c.amongValues {
			c.lendsWithin = c.lentInOptionals(node, fi, c.paramOf(fi, i), t)
		}
		c.pass(&args[i], c.paramMode(fi, i), t, context, decl, among && values != ValuesLent, c.paramOf(fi, i))
		c.lendsWithin, c.amongValues = false, false
		if worked.ok && len(c.diags) > before {
			c.workedOutFrom(before, node, template, worked, i, had, args)
		}
	}
	c.asArgument = false
	c.lends(node, fi, args, &result, false)
	return result
}

// argumentCount reports a call with the wrong number of arguments. because says where
// the count comes from when it is not the list written at the call.
func (c *checker) argumentCount(node int32, fi int32, count int, because string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	f := c.info.Funcs[fi]
	name := c.text(n.A)
	nparams := len(f.Params)
	if count == 1 && c.unopened != 0 && c.tree.ListLen(n.B) == 1 && c.strip(c.tree.ListAt(n.B, 0)) == c.unopened {
		return // its several values may be the arguments: that they have to be unwrapped is told
	}
	variadic := T.Variadic(f.Sig)
	takes := plural(nparams, "argument")
	switch {
	case variadic:
		takes = "at least " + plural(nparams-1, "argument")
	case f.Dots > 0:
		takes = "at least " + plural(nparams, "argument")
	case nparams == 0:
		takes = "no arguments"
	}
	d := diag.Diagnostic{
		Code:    diag.WrongArgumentCount,
		Message: "`" + name + "` takes " + takes + ", but " + given(count),
	}
	decl := c.tree.Node(f.Decl)
	nargs := c.tree.ListLen(n.B)
	switch {
	case c.typeAlone(node, fi):
		c.countOfValue(&d, node, fi, count, because)
	case f.Decl == 0:
		// A method of a predeclared type: there is no declaration to show.
		first, last := c.tree.ListAt(n.B, 0), c.tree.ListAt(n.B, nargs-1)
		d.Primary = diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "unexpected"}
		d.Notes = []string{"the method is `" + f.Name + strings.TrimPrefix(c.typeName(f.Sig), "func") + "`"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Replacement: "", Text: "call it without arguments"}}
	case because != "":
		d.Primary = diag.Label{Span: c.span(c.tree.ListAt(n.B, 0)), Text: because}
		d.Related = []diag.Label{{Span: c.span(decl.B), Text: "`" + name + "` declares " + plural(nparams, "parameter")}}
	case count > nparams:
		first, last := c.tree.ListAt(n.B, nparams), c.tree.ListAt(n.B, nargs-1)
		label := "unexpected argument"
		if count-nparams > 1 {
			label = "unexpected arguments"
		}
		d.Primary = diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: label}
		if nparams == 0 {
			at := decl.A
			if decl.Kind == syntax.NodeFuncType || at == 0 {
				at = f.Decl // the type of a parameter or a field, which has no name of its own
			}
			d.Related = []diag.Label{{Span: c.span(at), Text: "`" + name + "` is declared here without parameters"}}
			if f.Sig != types.Invalid && c.tree.Node(c.strip(n.A)).Kind == syntax.NodeIdent {
				d.Fixes = []diag.Fix{{Span: n.Span, Replacement: name + "()", Text: "call it without arguments"}}
			}
		} else {
			d.Related = []diag.Label{{Span: c.span(decl.B), Text: "`" + name + "` declares " + plural(nparams, "parameter")}}
		}
	default:
		missing := []string{}
		needed := nparams
		if variadic {
			needed = nparams - 1
		}
		for i := count; i < needed; i++ {
			o := c.info.Objects[f.Params[i]]
			if o.Name == "" || o.Name == "_" {
				missing = append(missing, "argument "+strconv.Itoa(i+1))
			} else {
				missing = append(missing, "`"+o.Name+"`")
			}
		}
		label := "an argument for " + list(missing) + " is missing"
		if len(missing) > 1 {
			label = "arguments for " + list(missing) + " are missing"
		}
		declares := plural(nparams, "parameter")
		if f.Dots > 0 {
			declares += " before the `...`"
		}
		d.Primary = diag.Label{Span: source.Span{Start: n.Span.End - 1, End: n.Span.End}, Text: label}
		d.Related = []diag.Label{{Span: c.span(decl.B), Text: "`" + name + "` declares " + declares}}
		if count == 0 && nargs == 0 && f.Sig != types.Invalid && c.rangeable(f.Sig) {
			// Go writes `range s.All()`, for a method that returns the function.
			d.Notes = []string{"`" + name + "` is a function that a loop ranges over: " + list(missing) + " is the body of the loop, which the loop passes itself. Such a function is named, not called, where a loop ranges over it and where it is passed as a sequence"}
			d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(n.A).End, End: n.Span.End}, Replacement: "", Text: "write `" + name + "` without `()`"}}
		}
		c.lockAlone(&d, n)
	}
	c.report(d)
}

// countOfValue completes the message on a call with the wrong number of arguments where the
// function is a value of which the type alone is known: the message shows that.
func (c *checker) countOfValue(d *diag.Diagnostic, node int32, fi int32, count int, because string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	f := c.info.Funcs[fi]
	name, nparams, nargs := c.text(n.A), len(f.Params), c.tree.ListLen(n.B)
	written := "`" + name + "` is a " + pick(f.OfC, "pointer to a function of C", "function") + " of the type `" + unmarked(c.typeName(c.info.TypeOf[c.strip(n.A)])) + "`"
	if at := c.calledFrom(n.A); at != 0 {
		d.Related = []diag.Label{{Span: c.span(at), Text: written}}
	} else {
		d.Notes = append(d.Notes, written)
	}
	switch {
	case because != "":
		d.Primary = diag.Label{Span: c.span(c.tree.ListAt(n.B, 0)), Text: because}
	case count > nparams:
		first, last := c.tree.ListAt(n.B, nparams), c.tree.ListAt(n.B, nargs-1)
		d.Primary = diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: pick(count-nparams > 1, "unexpected arguments", "unexpected argument")}
		if nparams == 0 {
			d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: "", Text: "call it without arguments"}}
		}
	default:
		needed := nparams
		if T.Variadic(f.Sig) {
			needed = nparams - 1
		}
		missing := []string{}
		for i := count; i < needed; i++ {
			missing = append(missing, "`"+c.typeName(c.info.Objects[f.Params[i]].Type)+"`")
		}
		d.Primary = diag.Label{Span: source.Span{Start: n.Span.End - 1, End: n.Span.End}, Text: pick(len(missing) > 1, "arguments of the types "+list(missing)+" are missing", "an argument of the type "+list(missing)+" is missing")}
	}
}

// list joins phrases as a sentence does: "a", "a and b", "a, b and c".
func list(items []string) string {
	text := ""
	for i, item := range items {
		switch {
		case i == 0:
		case i == len(items)-1:
			text += " and "
		default:
			text += ", "
		}
		text += item
	}
	return text
}

// ---- Builtins

// builtinCount checks the number of arguments of a builtin.
func (c *checker) builtinCount(node int32, least int, most int) bool {
	n := c.tree.Node(node)
	count := c.tree.ListLen(n.B)
	if count >= least && (most < 0 || count <= most) {
		return true
	}
	name := c.text(n.A)
	takes := plural(least, "argument")
	switch {
	case most < 0:
		takes = "at least " + plural(least, "argument")
	case most > least:
		takes = strconv.Itoa(least) + " or " + plural(most, "argument")
	}
	d := diag.Diagnostic{
		Code:    diag.WrongArgumentCount,
		Message: "`" + name + "` takes " + takes + ", but " + given(count),
		Primary: diag.Label{Span: source.Span{Start: n.Span.End - 1, End: n.Span.End}, Text: "an argument is missing"},
	}
	if most >= 0 && count > most {
		first, last := c.tree.ListAt(n.B, most), c.tree.ListAt(n.B, count-1)
		d.Primary = diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "unexpected"}
	}
	c.report(d)
	c.rest(n.B, 0)
	return false
}

// badArgument reports an argument a builtin cannot take.
func (c *checker) badArgument(node int32, message string, label string, notes []string, help []string) operand {
	d := diag.Diagnostic{
		Code:    diag.InvalidArgument,
		Message: message,
		Primary: diag.Label{Span: c.span(node), Text: label},
		Notes:   notes,
		Help:    help,
	}
	c.onlyUnderLock(&d, node, c.info.TypeOf[c.strip(node)])
	c.report(d)
	return invalid()
}

// readOnly reports whether a variable is lent to the function for reading only: a
// parameter or receiver of a move type in the default mode, and one of any type that the
// `from` clause of the function names, which is the caller's place and no copy of it.
func (c *checker) readOnly(obj int32) bool {
	o := c.info.Objects[obj]
	return o.Kind == ObjVar && o.Param && o.Mode == types.ModeDefault && o.Type != types.Invalid && (!c.info.Types.IsCopy(o.Type) || c.isSource(obj) && !c.copied(obj))
}

// copied reports whether a parameter of a view type holds a copy although the clause of the
// function names it: `from p` lends the caller what the view borrows, and not the view.
func (c *checker) copied(obj int32) bool {
	o, T := c.info.Objects[obj], &c.info.Types
	return T.HoldsBorrow(o.Type) && T.IsCopy(o.Type) && !c.info.NamesSelf(c.info.Funcs[o.Func], obj)
}

// moves says why a type is a move type, as a clause: "a slice is a move type", "a
// `Box` holds a slice, which makes it a move type".
func (c *checker) moves(t types.Type) string {
	return c.info.Types.WhyMoves(t)
}

// frozen reports a write through a parameter or receiver that is read only. verb says
// what the write does, to follow the name of the place: "is assigned", "is grown".
func (c *checker) frozen(node int32, root int32, action string) {
	c.frozenAs(node, root, action, false)
}

// appendedTo reports whether the statement being checked is `x = append(x, ...)`, for the
// x at node: what is written is the length of the slice, and not its elements alone.
func (c *checker) appendedTo(node int32) bool {
	if c.inStmt == 0 {
		return false
	}
	n := c.tree.Node(c.inStmt)
	if n.Kind != syntax.NodeAssign || n.Op != syntax.Assign || c.tree.ListLen(n.A) != 1 || c.tree.ListLen(n.B) != 1 || c.strip(c.tree.ListAt(n.A, 0)) != c.strip(node) {
		return false
	}
	call := c.tree.Node(c.strip(c.tree.ListAt(n.B, 0)))
	if call.Kind != syntax.NodeCall || c.tree.Node(c.strip(call.A)).Kind != syntax.NodeIdent || c.tree.ListLen(call.B) == 0 {
		return false
	}
	o := c.info.Objects[c.lookup(c.tree.Name(c.strip(call.A)))]
	return o.Kind == ObjBuiltin && o.Builtin == BuiltinAppend && c.writtenAlike(c.tree.ListAt(call.B, 0), node)
}

// frozenAs is frozen for a write that may also be one to the length of a slice, as the one
// of `pop`: such a parameter is declared `inout var`, where it is itself the slice.
func (c *checker) frozenAs(node int32, root int32, action string, length bool) {
	if by := c.sharedOn(node); by != 0 {
		c.sharedWritten(node, by, action)
		return
	}
	if cut := c.cut(node); cut != 0 && !c.locked(root) {
		c.cutWritten(node, cut, action)
		return
	}
	if or := c.foundOn(node); or != 0 && !c.locked(root) {
		c.foundWritten(node, or, action)
		return
	}
	o := c.info.Objects[root]
	if c.settled(root) {
		c.frozenGlobal(node, root, action)
		return
	}
	if !o.Param {
		c.frozenLocal(node, root, action)
		return
	}
	what := c.what(root)
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but the " + what + " `" + o.Name + "` is read only",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what the caller lent"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode, which borrows it for reading"}},
		Notes:   []string{c.moves(o.Type) + ", and a " + what + " of a move type is lent by the caller; only the mode `inout` lets the function change it"},
	}
	if c.info.Types.IsCopy(o.Type) {
		// A copy anywhere else, and the caller's place here.
		d.Related = append(d.Related, c.declaredWithFrom(o.Func, -1)...)
		d.Notes = []string{"what the function returns is a place of `" + o.Name + "`, so the function is lent the caller's value itself, also of a type that is copied everywhere else; only the mode `inout` lets it change that"}
	}
	if o.Loop {
		c.info.Objects[root].Used = true // one mistake, one message
		by := c.rangedBy(root)
		d.Primary.Text = "this would change what " + by + " lends for reading"
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value where " + by + " has it: its `yield` takes the value in the default mode, which lends it for reading"}}
		d.Notes = []string{c.moves(o.Type) + ", and the function that a loop ranges over lends each value as its `yield` says: only a `yield` that takes the value with `inout` lets the loop change it"}
	}
	f := c.info.Funcs[o.Func]
	whole := (length || c.appendedTo(node)) && !o.Loop && c.tree.Node(c.strip(c.placeOf(node))).Kind == syntax.NodeIdent && c.info.Types.Under(o.Type) == types.KindSlice
	mode := pick(whole, "inout var", "inout")
	if f.Recv == root {
		recv := c.tree.Node(c.tree.Node(f.Decl).D)
		d.Fixes = []diag.Fix{{Span: c.span(recv.B), Replacement: mode + " " + c.tree.Text(recv.B), Text: "declare the receiver `" + mode + "`"}}
	} else if at := c.askedOfLit(root); at >= 0 {
		// The type that the literal is given for says how its parameters are lent.
		given := c.info.Objects[f.GivenFor]
		lender := "the function type that it is given for"
		if f.GivenFor != 0 && given.Ident != 0 {
			lender = "`" + given.Name + "`"
			d.Related = append(d.Related, diag.Label{Span: c.span(given.Ident), Text: "`" + given.Name + "` is declared here, as `" + c.typeName(c.namedAsWritten(given.Type, given.Ident, f.Sig)) + "`: it lends the value for reading"})
		}
		d.Help = []string{"a function literal is lent what " + lender + " says: to change the value where it is, declare that parameter as `" + mode + " " + c.typeName(o.Type) + "` there, and here as well"}
		if c.cloneable(o.Type) {
			d.Help = append(d.Help, "to change a copy, make one that this function owns: `"+c.spare("mine", "own")+" := clone("+o.Name+")`")
		}
	} else {
		d.Help = []string{c.modeHelp(root, types.ModeInout)}
		if whole {
			d.Help[0] = "to change how many elements the caller's slice has, declare the " + what + " `inout var`: `" + o.Name + " inout var " + c.typeName(o.Type) + "`; the caller then passes the variable that owns the slice with `&`"
		}
	}
	if c.lentSlice(root) && c.tree.Node(c.strip(node)).Kind == syntax.NodeIdent {
		// The whole parameter is assigned: the one thing it can be given is another
		// window of itself.
		other := ", or of any slice that is reached through a parameter in the default mode, as in `" + o.Name + " = t.rows[i][:]` with a parameter `t`"
		if c.isSource(root) {
			other = ", and of nothing else, since the `from` clause names it"
		}
		d.Help = append(d.Help, "a slice "+what+" can be given another window of itself, as in `"+o.Name+" = "+o.Name+"[1:]`"+other+"; for a slice that the function owns, declare a variable: `mine := clone("+o.Name+")`")
	}
	c.report(d)
}

// askedOfLit returns which parameter of a function literal a variable is, where the literal is
// given for a function type that lends it for reading, and -1 for every other variable.
func (c *checker) askedOfLit(obj int32) int {
	T := &c.info.Types
	o := c.info.Objects[obj]
	if !o.Param || o.Loop || o.Func < 0 || !c.info.Funcs[o.Func].Lit || c.info.Funcs[o.Func].Wanted == types.Invalid {
		return -1
	}
	wanted := T.Underlying(c.info.Funcs[o.Func].Wanted)
	if T.Kind(wanted) == types.KindOptional {
		wanted = T.Underlying(T.Elem(wanted))
	}
	for i, p := range c.info.Funcs[o.Func].Params {
		if p == obj && T.Kind(wanted) == types.KindFunc && i < T.Count(wanted) && T.ParamMode(wanted, i) == types.ModeDefault {
			return i
		}
	}
	return -1
}

// frozenNote is what every message on a frozen package variable says about the rule.
const frozenNote = "a package variable is written only while the program is initialized: by its own value and in the body of an `init` function, of its own package or of one that imports it; when `main` starts every package variable is frozen, so that every part of the program, and later every goroutine, can read it without asking"

// frozenGlobal reports a write to a package variable from code that runs after the
// program is initialized.
func (c *checker) frozenGlobal(node int32, root int32, action string) {
	o := c.info.Objects[root]
	o.Name = c.asWritten(root)
	if c.changedByMethods(node, c.info.TypeOf[c.strip(node)], action) {
		return
	}
	if c.foreign(root) {
		// A variable of another package: nothing about it can be changed here but
		// where it is written.
		p := c.info.Packages[o.Pkg]
		c.report(diag.Diagnostic{
			Code:    diag.ReadOnly,
			Message: action + ", but the package variable `" + o.Name + "` is read only once the program is initialized",
			Primary: diag.Label{Span: c.span(node), Text: "this runs after `" + o.Name + "` was frozen"},
			Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a variable of package `" + p.Path + "`"}},
			Notes:   []string{frozenNote},
			Help: []string{
				"for a value that is set once, assign it in an `init` function of this package: every `init` runs before `main` starts",
				"state that changes while the program runs is kept in a local variable, of `main` for example, and passed with `&` to the functions that change it",
			},
		})
		return
	}
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but the package variable `" + o.Name + "` is read only once the program is initialized",
		Primary: diag.Label{Span: c.span(node), Text: "this runs after `" + o.Name + "` was frozen"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is a package variable"}},
		Notes:   []string{frozenNote},
	}
	if c.fn >= 0 {
		fi := c.fn
		for c.info.Funcs[fi].Lit && c.info.Funcs[fi].Outer >= 0 {
			fi = c.info.Funcs[fi].Outer
		}
		if f := c.info.Funcs[fi]; f.Name == "main" && !f.Method {
			d.Help = []string{"declare `" + o.Name + "` as a local variable of `main`, and pass it with `&` to the functions that change it"}
			c.lockedItself(&d, o)
			c.report(d)
			return
		}
	}
	d.Help = []string{
		"for state that changes while the program runs, keep the variable in `main` and take it here as an `inout` parameter: `" + o.Name + " inout " + c.typeName(o.Type) + "`",
		"for a value that is computed once, fill the variable in an `init` function; a helper called from `init` takes it as an `inout` parameter too",
	}
	c.lockedItself(&d, o)
	c.report(d)
}

// dropped reports whether a call is a statement of its own, also one in the header of another
// statement, or a deferred one, so that nothing uses what it yields.
func (c *checker) dropped(call int32) bool {
	for _, at := range []int32{c.inStmt, c.inHeader} {
		n := c.tree.Node(at)
		if at != 0 && (n.Kind == syntax.NodeExprStmt || n.Kind == syntax.NodeDefer) && c.strip(n.A) == call {
			return true
		}
	}
	return false
}

// writable checks that a builtin may write through its argument. yields says that the call is a
// value which the write brings about, as the entry that `delete` takes out of a map.
func (c *checker) writable(x operand, action string, yields bool) bool {
	if c.sealed(x.root, x.node) {
		c.frozen(x.node, x.root, action)
		return false
	}
	if or := c.lostOn(x.node); or != 0 && !yields {
		c.lostWritten(x.node, or, action)
		return false
	}
	c.wrote(x.root, x.node)
	return true
}

// size checks a length or capacity given to make. It returns the value when it is a
// constant, and -1 otherwise.
func (c *checker) size(node int32, what string) int64 {
	T := &c.info.Types
	x := c.argument(node)
	c.single(&x)
	if x.mode == modeInvalid {
		return -1
	}
	if c.enumAsNumber(x, node, diag.InvalidArgument, "the "+what+" given to `make`") {
		return -1
	}
	if x.mode == modeConst && (x.val.Kind == constant.Integer || x.val.Kind == constant.Float) {
		v, whole := constant.ToInt(x.val)
		switch {
		case !whole:
			c.badArgument(node, "the "+what+" given to `make` must be a whole number, and this is "+x.val.String(), "not a whole number", []string{}, []string{})
			return -1
		case v.Sign() < 0:
			c.badArgument(node, "the "+what+" given to `make` cannot be negative, and this is "+v.String(), "negative", []string{}, []string{})
			return -1
		}
		if T.IsUntyped(x.typ) {
			c.convertUntyped(&x, types.Int)
		}
		if x.mode == modeInvalid || !v.Fits(63, false) {
			return -1
		}
		return int64(v.Uint64())
	}
	if c.holdsShape(x, "`make`", "~int") {
		c.mayBeAbsent(x, "the "+what+" given to `make` must be an integer, and `"+c.text(node)+"` "+c.lost(x.typ), false)
		return -1
	}
	if !T.IsInteger(x.typ) {
		c.badShape(node, x.typ, "the "+what+" given to `make` must be an integer, and `"+c.text(node)+"` is "+c.describe(x), "not an integer", []string{}, []string{}, "`make`", "~int")
		return -1
	}
	c.defaultType(&x)
	return -1
}

// pure reports whether evaluating an expression does nothing but yield its value: it has no
// call in it, no receive, and no assignment, which the block of an `or` may have.
func (c *checker) pure(node int32) bool {
	return !c.has(node, c.callWritten) && !c.has(node, c.givesAgain) && !c.has(node, c.receives)
}

// has reports whether an expression, or a part of it, is what a function asks for.
func (c *checker) has(node int32, asked func(int32) bool) bool {
	if asked(node) {
		return true
	}
	for _, child := range c.tree.Children(node) {
		if c.has(child, asked) {
			return true
		}
	}
	return false
}

// callWritten reports whether a node is a call that the program wrote. What is read through a
// cursor, or compared, is a call that the checker wrote, which does nothing but yield a value.
func (c *checker) callWritten(node int32) bool {
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeCall {
		return false
	}
	_, made := c.madeNames[n.A]
	return !made
}

// givesAgain reports whether a node is a statement that gives a variable another value.
func (c *checker) givesAgain(node int32) bool {
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeAssign && n.Op != syntax.Define || n.Kind == syntax.NodeIncDec
}

// leaves reports whether a node goes on elsewhere than behind the expression that it is in: `x or
// return`, and a `return`, `break` or `continue` in the block of an `or`. What has one is computed
// for that, also where its value is known.
func (c *checker) leaves(node int32) bool {
	k := c.tree.Node(node).Kind
	return k == syntax.NodeReturn || k == syntax.NodeBreak || k == syntax.NodeContinue
}

func (c *checker) builtin(node int32, b Builtin) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	name := builtinNames[b]
	c.info.Calls[node] = Call{Kind: CallBuiltin, Builtin: b}
	count := c.tree.ListLen(n.B)
	arg := func(i int) int32 {
		return c.tree.ListAt(n.B, i)
	}
	if b == BuiltinAppend {
		return c.appendCall(node)
	}
	if n.Flag&syntax.FlagVariadic == 0 {
		switch b {
		case BuiltinNew:
			return c.newCall(node)
		case BuiltinShared:
			return c.sharedCall(node)
		case BuiltinSame:
			return c.sameCall(node)
		case BuiltinClone:
			return c.cloneCall(node)
		case BuiltinSwap:
			return c.swapCall(node)
		case BuiltinReplace:
			return c.replaceCall(node)
		case BuiltinTake:
			return c.takeCall(node)
		case BuiltinPop:
			return c.popCall(node)
		}
	}
	if n.Flag&syntax.FlagVariadic != 0 {
		last := arg(count - 1)
		c.report(diag.Diagnostic{
			Code:    diag.InvalidVariadic,
			Message: "`...` cannot spread a slice into the arguments of `" + name + "`",
			Primary: diag.Label{Span: source.Span{Start: c.span(last).Start, End: n.Span.End - 1}, Text: "of the builtins, only `append` takes a slice followed by `...`"},
		})
		c.rest(n.B, 0)
		return invalid()
	}
	if b >= BuiltinAddr {
		return c.unsafeCall(node, b)
	}
	switch b {
	case BuiltinLen, BuiltinCap:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		c.onlyLooks(arg(0))
		x := c.argument(arg(0))
		c.partRead = 0
		c.single(&x)
		c.defaultType(&x)
		c.readStarred(n.B, 0, &x, func(elem types.Type) bool { return c.counts(elem, b == BuiltinCap) })
		if x.mode == modeInvalid {
			return invalid()
		}
		if c.holdsShape(x, "`"+name+"`", "~[]int") {
			c.mayBeAbsentIn(x, "`"+name+"` cannot be applied to `"+c.text(arg(0))+"`, which "+c.lost(x.typ), false, false, c.sliceOfOptionals(x))
			return invalid()
		}
		measured, lacking := x.typ, ""
		if T.Under(c.leading(x.typ)) == types.KindParam {
			// Types that are built differently, each with a length of its own.
			measured = c.leading(x.typ)
			has, which := c.lengthy(measured, b == BuiltinCap)
			if has {
				return operand{mode: modeValue, typ: types.Int}
			}
			lacking = which
		}
		switch T.Under(x.typ) {
		case types.KindString:
			if b == BuiltinLen {
				if x.mode == modeConst {
					return operand{mode: modeConst, typ: types.Int, val: constant.MakeInt(constant.FromInt64(int64(len(x.val.S))))}
				}
				return operand{mode: modeValue, typ: types.Int}
			}
		case types.KindArray:
			if c.ofCopy(x.root) {
				c.spareRead(arg(0)) // the type says how long it is, and nothing is read
			}
			if c.pure(arg(0)) && !c.has(arg(0), c.leaves) {
				return operand{mode: modeConst, typ: types.Int, val: constant.MakeInt(constant.FromInt64(T.Len(T.Underlying(x.typ))))}
			}
			return operand{mode: modeValue, typ: types.Int}
		case types.KindSlice, types.KindChan:
			return operand{mode: modeValue, typ: types.Int}
		case types.KindMap:
			if b == BuiltinLen {
				return operand{mode: modeValue, typ: types.Int}
			}
		}
		has, lacks := "strings, arrays, slices, maps and channels have a length", "this has no length"
		if b == BuiltinCap {
			has, lacks = "arrays, slices and channels have a capacity", "this has no capacity"
		}
		if T.IsRaw(x.typ) {
			return c.badArgument(arg(0), "`"+name+"` cannot be applied to `"+c.text(arg(0))+"`, which is "+c.describe(x), lacks,
				[]string{has, "a raw pointer is an address and nothing more: it does not know how many elements lie there"},
				[]string{"keep the count in a variable beside the pointer, as C does"})
		}
		if lacking != "" {
			return c.badShapeFor(arg(0), measured, "`"+name+"` cannot be applied to `"+c.text(arg(0))+"`, which is "+c.describe(x), lacks, []string{has}, c.sharedMembers(measured, b == BuiltinCap), "`"+name+"`", "", lacking)
		}
		help := []string{}
		if b == BuiltinLen {
			help = c.countHelp(x.typ, arg(0))
		}
		return c.badShape(arg(0), measured, "`"+name+"` cannot be applied to `"+c.text(arg(0))+"`, which is "+c.describe(x), lacks, []string{has}, help, "`"+name+"`", "~[]int")

	case BuiltinCopy:
		if !c.builtinCount(node, 2, 2) {
			return invalid()
		}
		c.onlyLooks(arg(0)) // an `or` leaves it where it is, and the write is refused there
		dst := c.argument(arg(0))
		c.partRead = 0
		c.single(&dst)
		c.onlyLooks(arg(1))
		src := c.argument(arg(1))
		c.partRead = 0
		c.single(&src)
		c.defaultType(&src)
		if T.Under(dst.typ) == types.KindSlice {
			c.readStarred(n.B, 1, &src, func(elem types.Type) bool { return c.addsTo(T.Elem(dst.typ), elem) })
		}
		if dst.mode == modeInvalid || src.mode == modeInvalid {
			return invalid()
		}
		into, from := dst.typ, src.typ
		if c.holdsShape(dst, "`copy`", "~[]int") {
			c.changesAbsent(dst, "`copy` writes into a slice, and `"+c.text(arg(0))+"` "+c.lost(into))
			return invalid()
		}
		if T.Under(dst.typ) != types.KindSlice {
			return c.badShape(arg(0), into, "`copy` writes into a slice, and `"+c.text(arg(0))+"` is "+c.describe(dst), "not a slice", []string{}, []string{}, "`copy`", "~[]int")
		}
		if !c.writable(dst, "`copy` writes into `"+c.text(arg(0))+"`", false) {
			return invalid()
		}
		elem := T.Elem(dst.typ)
		if c.holdsShape(src, "`copy` from", "~[]"+c.typeName(elem)) {
			c.mayBeAbsent(src, "`copy` cannot copy from `"+c.text(arg(1))+"`, which "+c.lost(from), false)
			return invalid()
		}
		switch {
		case T.Under(src.typ) == types.KindSlice && T.Elem(src.typ) == elem:
			d, s, e := c.text(arg(0)), c.text(arg(1)), c.indexed(arg(1))
			if c.duplicated(arg(1), elem, "copy", "copy the elements one by one, each as a value of its own: `for i := 0; i < len("+s+"); i++ { "+d+"[i] = clone("+e+"[i]) }`", c.takingOut(arg(1), elem, "exchange them one by one: `swap(&"+d+"[i], &"+s+"[i])`")) {
				return invalid()
			}
		case T.Under(src.typ) == types.KindString && T.IsByte(elem):
		case T.IsByte(elem) && c.bytesOrStrings(src.typ):
			// A string or a slice of bytes, whichever the type parameter stands for.
		default:
			return c.badShape(arg(1), from, "`copy` cannot copy from `"+c.text(arg(1))+"`, which is "+c.describe(src), "the destination holds `"+c.typeName(elem)+"` elements", []string{"`copy(dst, src)` needs two slices with the same element type; a string may be copied into a slice of bytes"}, []string{}, "`copy` from", "~[]"+c.typeName(elem))
		}
		return operand{mode: modeValue, typ: types.Int}

	case BuiltinDelete:
		if !c.builtinCount(node, 2, 2) {
			return invalid()
		}
		c.onlyLooks(arg(0))
		m := c.argument(arg(0))
		c.partRead = 0
		c.single(&m)
		if m.mode == modeInvalid {
			c.rest(n.B, 1)
			return invalid()
		}
		emptied := m.typ
		if c.holdsShape(m, "`delete`", "~map[string]int") {
			c.rest(n.B, 1)
			c.changesAbsent(m, "`delete` removes an entry from a map, and `"+c.text(arg(0))+"` "+c.lost(emptied))
			return invalid()
		}
		if T.Under(m.typ) != types.KindMap {
			key := c.expr(arg(1))
			help := c.removeHelp(m.typ, arg(0), key, c.text(arg(1)))
			if T.Under(m.typ) == types.KindSlice {
				help = []string{"a slice has no `delete`; to drop its last element, shorten it: `s = s[:len(s)-1]`"}
			}
			return c.badShape(arg(0), emptied, "`delete` removes an entry from a map, and `"+c.text(arg(0))+"` is "+c.describe(m), "not a map", []string{}, help, "`delete`", "~map[string]int")
		}
		// The key is only compared with those of the map: it is lent.
		k := c.argument(arg(1))
		c.assign(&k, T.Key(m.typ), "the key of `"+c.typeName(m.typ)+"`", 0)
		if !c.writable(m, "`delete` removes an entry from `"+c.text(arg(0))+"`", !c.dropped(node)) {
			return invalid()
		}
		// `delete` yields the entry it removed, as an optional: the key may be missing.
		// As a statement the value is dropped.
		return operand{mode: modeValue, typ: T.Optional(T.Elem(m.typ))}

	case BuiltinClear:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		c.onlyLooks(arg(0))
		x := c.argument(arg(0))
		c.partRead = 0
		c.single(&x)
		if x.mode == modeInvalid {
			return invalid()
		}
		cleared := x.typ
		if c.holdsShape(x, "`clear`", "~[]int") {
			c.changesAbsent(x, "`clear` empties a map or zeroes a slice, and `"+c.text(arg(0))+"` "+c.lost(cleared))
			return invalid()
		}
		if k := T.Under(x.typ); k != types.KindMap && k != types.KindSlice {
			notes, help := c.clearHelp(x.typ, arg(0))
			return c.badShape(arg(0), cleared, "`clear` empties a map or zeroes a slice, and `"+c.text(arg(0))+"` is "+c.describe(x), "neither a map nor a slice", notes, help, "`clear`", "~[]int")
		}
		if !c.writable(x, "`clear` writes to `"+c.text(arg(0))+"`", false) {
			return invalid()
		}
		if T.Under(x.typ) == types.KindSlice && c.needsValue(T.Elem(x.typ)) {
			text := c.text(arg(0))
			help := "to empty the slice, shorten it: `" + text + " = " + text + "[:0]`"
			if inner := c.strip(arg(0)); c.tree.Node(inner).Kind != syntax.NodeIdent || x.root == 0 {
				// A window that an expression makes has no length of its own.
				help = "`" + text + "` is a window, and its elements belong to what it was made from: give each element a value of its own, or shorten the slice that owns them"
				if n := c.tree.Node(inner); n.Kind == syntax.NodeSlice && T.Under(c.info.TypeOf[n.A]) == types.KindArray {
					help = "`" + c.text(n.A) + "` is an array, which always holds every element: give each element a value of its own"
				}
			} else if o := c.info.Objects[x.root]; o.Param && o.Mode == types.ModeInout && !o.Whole {
				help = "`" + text + "` is an `inout` slice, whose length is the caller's: declare the parameter `inout var` to empty it with `" + text + " = " + text + "[:0]`"
			} else if o.Window && !o.Stands {
				help = "`" + text + "` is a window, and its elements belong to what it was made from: give each element a value of its own, or shorten the slice that owns them"
			}
			c.noZero(arg(0), T.Elem(x.typ), "each element of `"+text+"`", "`clear` sets every element to the zero value of its type", help, false)
			return invalid()
		}
		return operand{mode: modeNoValue}

	case BuiltinMake:
		if count == 0 {
			c.builtinCount(node, 1, 3)
			return invalid()
		}
		t := c.expr(arg(0))
		if t.mode == modeInvalid {
			c.rest(n.B, 1)
			return invalid()
		}
		if t.mode != modeType {
			c.rest(n.B, 1)
			return c.badArgument(arg(0), "the first argument of `make` is a type, and `"+c.text(arg(0))+"` is not one", "the type of a slice, a map or a channel is expected here", []string{}, []string{"as in `make([]int, 10)`, `make(map[string]int)` or `make(chan int)`"})
		}
		made := t.typ
		if k := T.Under(t.typ); k == types.KindSlice || k == types.KindMap || k == types.KindChan {
			if pkg := c.elsewhere(t.typ); pkg >= 0 {
				// Outside its package, a value of a type with a cleanup method is
				// made by what the package exports (ruling of 2026-12-13).
				c.rest(n.B, 1)
				c.madeElsewhere(node, t.typ, pkg, "`"+c.text(node)+"` makes "+c.a(t.typ), "`make` of `"+c.typeName(t.typ)+"`")
				return invalid()
			}
		}
		switch T.Under(t.typ) {
		case types.KindSlice:
			if count == 1 {
				c.report(diag.Diagnostic{
					Code:    diag.WrongArgumentCount,
					Message: "`make` of a slice needs a length",
					Primary: diag.Label{Span: source.Span{Start: n.Span.End - 1, End: n.Span.End}, Text: "the length is missing"},
					Help:    []string{"for an empty slice that can grow, write `make(" + c.text(arg(0)) + ", 0)` or the literal `" + c.text(arg(0)) + "{}`"},
				})
				return invalid()
			}
			if !c.builtinCount(node, 2, 3) {
				return invalid()
			}
			reported := len(c.diags)
			length := c.size(arg(1), "length")
			if length != 0 && len(c.diags) == reported && c.needsValue(T.Elem(t.typ)) {
				c.noZero(arg(1), T.Elem(t.typ), "each element of this slice", "`make` fills the slice with zero values", "make the slice empty and `append` its values: `make("+c.text(arg(0))+", 0, "+c.text(arg(1))+")`", false)
				if count == 3 {
					c.rest(n.B, 2)
				}
				return invalid()
			}
			if count == 3 {
				capacity := c.size(arg(2), "capacity")
				if length >= 0 && capacity >= 0 && length > capacity {
					return c.badArgument(arg(1), "the length "+strconv.FormatInt(length, 10)+" given to `make` is larger than the capacity "+strconv.FormatInt(capacity, 10), "the length", []string{"a slice cannot be longer than the room it has"}, []string{})
				}
			}
		case types.KindMap:
			if !c.builtinCount(node, 1, 2) {
				return invalid()
			}
			if count == 2 {
				c.size(arg(1), "size")
			}
		case types.KindChan:
			if !c.builtinCount(node, 1, 2) {
				return invalid()
			}
			if count == 2 {
				c.size(arg(1), "size")
			}
			if c.on.WASI {
				c.noGoroutines(n.Span, "channels", "this makes a channel")
			}
		default:
			c.rest(n.B, 1)
			help := []string{"a variable of this type starts at its zero value: `var x " + c.text(arg(0)) + "`"}
			if T.IsParam(made) {
				help = []string{}
			}
			if T.Points(made) && T.Kind(made) != types.KindNamed {
				elem := c.typeName(T.Elem(made))
				help = []string{"make the value, and " + pick(T.IsShared(made), "share it: `shared("+elem+"{ ... })`", "put it on the heap: `new("+elem+"{ ... })`")}
			}
			headline, label := "`make` builds slices, maps and channels, and `"+c.typeName(made)+"` is none of them", "not the type of a slice, a map or a channel"
			if T.Under(made) == types.KindParam {
				headline, label = "`make` cannot build a `"+c.typeName(made)+"`: the types it may stand for are not built in one way", "a type parameter without one underlying type"
			}
			return c.badShape(arg(0), made, headline, label, []string{}, help, "`make`", "~[]int")
		}
		return operand{mode: modeValue, typ: t.typ}

	case BuiltinClose:
		return c.closeCall(node)

	case BuiltinMin, BuiltinMax:
		if !c.builtinCount(node, 1, -1) {
			return invalid()
		}
		args := []operand{}
		for i := 0; i < count; i++ {
			x := c.argument(arg(i))
			c.single(&x)
			args = append(args, x)
		}
		acc := args[0]
		allConst := true
		for i, x := range args {
			if x.mode == modeInvalid || acc.mode == modeInvalid {
				return invalid()
			}
			if c.wraps(x.typ) && c.inside(x.typ) != types.Invalid && T.Ordered(c.inside(x.typ)) {
				c.mayBeAbsent(x, "`"+name+"` compares numbers or strings, and `"+c.text(x.node)+"` "+c.lost(x.typ), false)
				return invalid()
			}
			if !T.Ordered(x.typ) {
				d := diag.Diagnostic{
					Code:    diag.InvalidArgument,
					Message: "`" + name + "` compares numbers or strings, and `" + c.text(x.node) + "` is " + c.describe(x),
					Primary: diag.Label{Span: c.span(x.node), Text: "this cannot be ordered"},
				}
				c.onlyUnderLock(&d, x.node, x.typ)
				c.readPacked(&d, x.node, x.typ, T.Ordered)
				c.report(d)
				return invalid()
			}
			allConst = allConst && x.mode == modeConst
			if i == 0 {
				continue
			}
			before, y := acc, x
			if !c.unify(&acc, &y, false, true) {
				d := diag.Diagnostic{
					Code:    diag.MismatchedTypes,
					Message: "the arguments of `" + name + "` are of two types: " + c.kindOf(before) + " and " + c.kindOf(x),
					Primary: diag.Label{Span: c.span(x.node), Text: "this is " + c.kindOf(x)},
					Related: []diag.Label{{Span: c.span(before.node), Text: "this is " + c.kindOf(before)}},
					Notes:   []string{"`" + name + "` returns one of its arguments, so they must all be of one type"},
					Fixes:   c.conversionFix(before, x),
				}
				c.toldBeside(&d, before, x)
				c.report(d)
				return invalid()
			}
			if acc.mode == modeInvalid || y.mode == modeInvalid {
				return invalid()
			}
			if acc.mode == modeConst && y.mode == modeConst {
				op := syntax.Less
				if b == BuiltinMax {
					op = syntax.Greater
				}
				if better, _ := c.fold(op, y.val, acc.val, T.IsInteger(acc.typ) || c.isEnum(acc.typ)); better.B {
					acc.val = y.val
				}
			}
			acc.node = before.node
		}
		if allConst {
			return operand{mode: modeConst, typ: acc.typ, val: acc.val}
		}
		typ := T.Default(acc.typ)
		if typ != types.Invalid && !T.IsCopy(typ) {
			// A number or a string under a type with a cleanup method: the result
			// would be a second value with the bits of an argument.
			which := pick(b == BuiltinMax, "larger", "smaller")
			d := diag.Diagnostic{
				Code:    diag.MovedOutOfPlace,
				Message: "`" + name + "` would duplicate one of its arguments, and " + c.a(typ) + " is moved, not copied",
				Primary: diag.Label{Span: c.span(node), Text: "the result would be a copy of the " + which + " argument"},
				Notes:   []string{c.moves(typ) + ": `" + name + "` yields the " + which + " of its arguments as it is, and that value would then be owned twice"},
				Help:    []string{"compare the values and use the one that is wanted where it is, as in `if a < b { ... } else { ... }`"},
			}
			if under := T.Underlying(typ); c.elsewhere(typ) < 0 && T.IsDefined(typ) && len(args) == 2 {
				d.Help = append(d.Help, "or compare what they hold: `"+name+"("+c.typeName(under)+"("+c.text(args[0].node)+"), "+c.typeName(under)+"("+c.text(args[1].node)+"))` is "+c.a(under))
			}
			if len(args) == 1 {
				// Nothing is compared: the one argument is the result.
				only := c.text(args[0].node)
				d.Message = "`" + name + "` would duplicate its argument, and " + c.a(typ) + " is moved, not copied"
				d.Primary.Text = "the result would be a copy of `" + only + "`"
				d.Notes = []string{c.moves(typ) + ": `" + name + "` of one argument yields that argument as it is, and the value would then be owned twice"}
				d.Help = []string{"use `" + only + "` where it is: the " + which + " of one value is that value"}
			}
			c.report(d)
			return invalid()
		}
		for i := range args {
			c.convertUntyped(&args[i], typ)
		}
		return operand{mode: modeValue, typ: typ}

	case BuiltinPanic:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		// The panic owns its value, which is of any type and moves in as it would into
		// a variable of the type `any`.
		x := c.argument(arg(0))
		before := x
		c.assign(&x, c.info.Any, "the value of a panic", 0)
		c.given(before, &x, "given to `panic`")
		return operand{mode: modeNoValue}

	case BuiltinRecover:
		if !c.builtinCount(node, 0, 0) {
			return invalid()
		}
		if c.fn >= 0 && c.info.Funcs[c.fn].Loop {
			// The body of a loop over a function is called by that function, and by no
			// `defer` statement: the call would yield none, whatever is panicking.
			seq := c.text(c.tree.Node(c.info.Funcs[c.fn].Range).B)
			c.report(diag.Diagnostic{
				Code:    diag.RecoverInLoop,
				Message: "`recover` in the body of a loop over a function never stops a panic",
				Primary: diag.Label{Span: c.span(node), Text: "the body of the loop is called by `" + seq + "`, and by no `defer` statement: `recover` yields none here"},
				Related: []diag.Label{{Span: c.span(c.tree.Node(c.info.Funcs[c.fn].Range).B), Text: "the loop is one call of `" + seq + "`, which calls the body of the loop for every turn"}},
				Notes:   []string{"`recover` stops a panic when the function that a `defer` statement names calls it itself: in a function that such a function calls it yields none, and the panic goes on"},
				Help:    []string{"ask before the loop, as in `r := recover()`, and use `r` in the body"},
			})
			return operand{mode: modeValue, typ: T.Optional(c.info.Any)}
		}
		c.needsRuntime(rtir.Recovered)
		if c.fn >= 0 && c.info.Funcs[c.fn].Recovers == 0 {
			f := c.info.Funcs[c.fn]
			f.Recovers = node
			c.info.Funcs[c.fn] = f
		}
		return operand{mode: modeValue, typ: T.Optional(c.info.Any)}

	case BuiltinPrint, BuiltinPrintln:
		for i := 0; i < count; i++ {
			x := c.argument(arg(i))
			c.single(&x)
			c.defaultType(&x)
			switch {
			case x.mode == modeInvalid || T.IsBasic(x.typ):
			case c.wraps(x.typ):
				c.mayBeAbsent(x, "`"+name+"` cannot write `"+c.text(arg(i))+"`, which "+c.lost(x.typ), false)
			case c.printText(arg(i), x, name):
			case c.isEnum(x.typ):
				base := c.typeName(T.EnumBase(x.typ))
				d := diag.Diagnostic{
					Code:    diag.InvalidArgument,
					Message: "`" + name + "` cannot write `" + c.text(arg(i)) + "`, which is " + c.describe(x) + ", a closed enum",
					Primary: diag.Label{Span: c.span(arg(i)), Text: "a member of `" + c.typeName(x.typ) + "`: a name, not a number"},
					Notes: []string{
						"the builtin `" + name + "` writes numbers, strings and booleans",
						"a member is written by its name once the standard library arrives with `fmt`; writing its number here would say something else than `fmt` will",
					},
					Help:  []string{"for the name, give `" + c.typeName(x.typ) + "` a method `String() string` with a `switch` over its members, and write `" + name + "(" + c.enclose(arg(i)) + ".String())`"},
					Fixes: []diag.Fix{{Span: c.span(arg(i)), Replacement: base + "(" + c.tree.Text(arg(i)) + ")", Text: "write its number"}},
				}
				c.report(d)
			case T.IsCell(x.typ):
				x.node = arg(i)
				c.cellOperand(c.span(arg(i)), x, "`"+name+"` cannot write")
			case T.IsUnion(x.typ):
				c.badArgument(arg(i), "`"+name+"` cannot write `"+c.text(arg(i))+"`, which is "+c.describe(x), "this holds one of: "+c.members(x.typ), []string{"the builtin `" + name + "` writes numbers, strings and booleans; formatting of other values arrives with the standard library"}, []string{"switch on the type it holds, as in `switch v := " + c.text(arg(i)) + ".(type) { ... }`, and write the member"})
			case T.IsCFunc(x.typ):
				c.badArgument(arg(i), "`"+name+"` cannot write `"+c.text(arg(i))+"`, which is "+c.describe(x), "this is the address of a function of C", []string{"the builtin `" + name + "` writes numbers, strings and booleans; formatting of other values arrives with the standard library"}, []string{"to call the function, write `" + c.text(arg(i)) + "(...)`, in an `unsafe` block", "to write the address as a number, convert it there in two steps: `uintptr(" + c.unsafeName() + ".Pointer(" + c.text(arg(i)) + "))`"})
			case T.IsRaw(x.typ):
				c.badArgument(arg(i), "`"+name+"` cannot write `"+c.text(arg(i))+"`, which is "+c.describe(x), "a raw pointer is an address", []string{"the builtin `" + name + "` writes numbers, strings and booleans; formatting of other values arrives with the standard library"}, []string{"to write the address as a number, convert it: `uintptr(" + c.text(arg(i)) + ")`"})
			case T.IsDynamic(x.typ):
				c.badArgument(arg(i), "`"+name+"` cannot write `"+c.text(arg(i))+"`, which is "+c.describe(x), "an interface value holds a value of a type that is known only when the program runs", []string{"the builtin `" + name + "` writes numbers, strings and booleans; formatting of other values arrives with the standard library"}, []string{"switch on the type it holds, as in `switch v := " + c.text(arg(i)) + ".(type) { ... }`, and write that"})
			case T.IsParam(x.typ):
				d := diag.Diagnostic{
					Code:    diag.InvalidArgument,
					Message: "`" + name + "` cannot write `" + c.text(arg(i)) + "`, which is " + c.describe(x),
					Primary: diag.Label{Span: c.span(arg(i)), Text: "a value of a type parameter"},
					Notes:   []string{"the builtin `" + name + "` writes numbers, strings and booleans, and is given the type of each when the program is compiled; a type parameter stands for another type in each use of the function"},
					Help:    []string{"convert the value to the type to write, as in `" + name + "(int64(" + c.text(arg(i)) + "))`, where every type `" + c.typeName(x.typ) + "` may stand for converts to it"},
				}
				if label, ok := c.declaredParam(x.typ); ok {
					d.Related = append(d.Related, label)
				}
				c.report(d)
			default:
				d := diag.Diagnostic{
					Code:    diag.InvalidArgument,
					Message: "`" + name + "` cannot write `" + c.text(arg(i)) + "`, which is " + c.describe(x),
					Primary: diag.Label{Span: c.span(arg(i)), Text: "not a number, a string or a boolean"},
					Notes:   []string{"the builtin `" + name + "` writes numbers, strings and booleans; formatting of other values arrives with the standard library"},
					Help:    []string{"write its parts one by one"},
				}
				c.onlyUnderLock(&d, arg(i), x.typ)
				parts := d.Help
				d.Help = []string{}
				if !c.readAtomic(&d, arg(i), x.typ, c.goesToPrintln) && !c.stillToCome(&d, arg(i), x.typ, c.goesToPrintln) && !T.IsChan(x.typ) || T.Under(c.packedValue(x.typ)) == types.KindStruct {
					d.Help = parts
				}
				if T.Under(x.typ) == types.KindFunc {
					// A method or a function whose call was left out.
					d.Primary.Text = "this is a function, and it is not called here"
					d.Help = []string{"call it, and write what it returns"}
					if sig := T.Underlying(x.typ); T.Count(sig) == 0 && T.Count(T.Results(sig)) == 1 {
						end := c.span(arg(i)).End
						d.Help = []string{}
						d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "()", Text: "call it"}}
					}
				}
				c.starWanted(&d, arg(i), x.typ, false, func(elem types.Type) bool { return T.IsNumeric(elem) || T.IsString(elem) || T.IsBoolean(elem) })
				c.report(d)
			}
		}
		return operand{mode: modeNoValue}
	}
	return invalid()
}

// textMethod finds the method that gives the text of a value: `Error() string`, as an
// error has, or `String() string`.
func (c *checker) textMethod(t types.Type) (string, bool) {
	T := &c.info.Types
	c.complete(t)
	want := T.Func([]types.Type{}, []types.Mode{}, []bool{}, false, T.Tuple([]types.Type{types.String}))
	for _, name := range []string{"Error", "String"} {
		sel := T.Lookup(t, name)
		switch sel.Kind {
		case types.InterfaceSel:
			if sel.Asked.Sig == want {
				return name, true
			}
		case types.MethodSel:
			if c.methodSig(sel) == want && sel.Method.Mode == types.ModeDefault {
				return name, true
			}
		}
	}
	return "", false
}

// enclose returns the text of an expression as something can be selected from it: in
// parentheses when it is more than a name, a selection, an index or a call.
func (c *checker) enclose(node int32) string {
	switch c.tree.Node(node).Kind {
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeCall, syntax.NodeParen:
		return c.tree.Text(node)
	}
	return "(" + c.tree.Text(node) + ")"
}

// printText reports a value given to `print` or `println` that they cannot write, but
// that has a method which returns its text.
func (c *checker) printText(node int32, x operand, builtin string) bool {
	method, found := c.textMethod(x.typ)
	if !found {
		return false
	}
	c.report(diag.Diagnostic{
		Code:    diag.InvalidArgument,
		Message: "`" + builtin + "` cannot write `" + c.text(node) + "`, which is " + c.describe(x),
		Primary: diag.Label{Span: c.span(node), Text: "not a number, a string or a boolean"},
		Notes:   []string{"the builtin `" + builtin + "` writes numbers, strings and booleans; it does not call the method `" + method + "` by itself"},
		Fixes:   []diag.Fix{{Span: c.span(node), Replacement: c.enclose(node) + "." + method + "()", Text: "write the text that `" + method + "` returns"}},
	})
	return true
}

// spreadAbsent reports the `y` of `append(x, y...)` where it is an optional or a result that may
// hold the slice. grown is the type of what is grown.
func (c *checker) spreadAbsent(last int32, y operand, grown types.Type) {
	c.mayBeAbsent(y, "`"+c.text(last)+"...` cannot be added to a `"+c.typeName(grown)+"`: it "+c.lost(y.typ), true)
}

// appendCall checks a call of append.
func (c *checker) appendCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	target, statement := int32(0), c.appendStmt == node
	if c.appendFor == node {
		target = c.appendTo
	}
	c.appendFor, c.appendTo, c.appendStmt = 0, 0, 0
	count := c.tree.ListLen(n.B)
	if count == 0 {
		c.builtinCount(node, 1, -1)
		return invalid()
	}
	first := c.tree.ListAt(n.B, 0)
	s := c.argument(first)
	grows := func(what string, lent int32) operand {
		c.rest(n.B, 1)
		if lent != 0 {
			note, help := c.lengthHelp(lent)
			c.wantsVar(diag.Diagnostic{
				Code:    diag.InvalidArgument,
				Message: "`" + c.text(first) + "` is a window and cannot grow",
				Primary: diag.Label{Span: c.span(first), Text: what},
				Notes:   []string{note},
				Help:    []string{help},
			}, lent)
			return invalid()
		}
		help := c.lentGrown(s.root)
		help = append(help, "to grow a slice of its own that starts with these elements, copy them first: `clone("+c.text(first)+")`")
		return c.badArgument(first, "`"+c.text(first)+"` is a window and cannot grow", what,
			[]string{"a window refers to part of a slice that something else owns, and has no room of its own; `append` needs the slice that owns the buffer"},
			help)
	}
	back := target != 0 && c.samePlace(target, first)
	absent := c.holdsShape(s, "`append`", "~[]int") && !T.IsShared(c.inside(s.typ))
	if absent && s.mode == modeMapEntry {
		c.rest(n.B, 1)
		c.entryHoldsOptional(first, s)
		return invalid()
	}
	switch s.mode {
	case modeVar, modeMapEntry:
		if back && c.appendFromZero(first, s) {
			c.rest(n.B, 1)
			return invalid()
		}
		// A variable that stands for a place which owns its slice grows that slice
		// (ruling of 2026-12-12). The assignment the call stands in has noted the use.
		if o := c.info.Objects[s.root]; s.root != 0 && s.window && T.Under(s.typ) == types.KindSlice && !c.readOnly(s.root) && !c.stands(first) {
			if o.Param {
				return grows("`"+o.Name+"` is an `inout` "+c.what(s.root)+": a window of the caller's slice", s.root)
			}
			if at, made := c.madeWindow(s.root); made {
				c.rest(n.B, 1)
				if c.refusedAgain[at] {
					// Without the statement that was reported, the variable is the
					// place, and may grow.
					return invalid()
				}
				d := diag.Diagnostic{
					Code:    diag.InvalidArgument,
					Message: "`" + c.text(first) + "` is a window and cannot grow",
					Primary: diag.Label{Span: c.span(first), Text: "`" + o.Name + "` holds a window"},
					Related: []diag.Label{{Span: c.span(at), Text: c.givenAgain(o.Name, at)}},
					Notes:   []string{standsNote},
					Help:    []string{"declare another variable for the window, and leave `" + o.Name + "` as it is"},
				}
				c.report(d)
				return invalid()
			}
			if o.ReadOnly && o.Source != 0 && c.locked(o.Source) && o.From != 0 && c.isBorrow(o.From) && c.cut(o.From) == 0 {
				// Declared with `&` from a place that cannot be written: what stops
				// the growth is that, and the message says where it comes from.
				c.rest(n.B, 1)
				c.frozenLocal(first, s.root, "`append` grows `"+c.text(first)+"`")
				return invalid()
			}
			if f, ok := c.borrowingField(first); ok {
				c.rest(n.B, 1)
				return c.badArgument(first, "`"+c.text(first)+"` is a window and cannot grow", "`"+f.Name+"` borrows what it is given, and owns no elements",
					[]string{"a field of a view refers to a slice that something else owns, and has no room of its own; `append` needs the slice that owns the buffer"},
					[]string{"to grow a slice of its own that starts with these elements, copy them first: `clone(" + c.text(first) + ")`", "or " + c.sinkField(f)})
			}
			return grows("`"+o.Name+"` holds a window", 0)
		}
		if by := c.sharedOn(first); by != 0 {
			// The same: a write to the place is told where it is assigned.
			if target == 0 || !c.samePlace(target, first) {
				c.sharedGrown(first, by)
			}
			c.rest(n.B, 1)
			return invalid()
		}
		if cursor := c.cursorRead(c.strip(c.lentIn(first))); cursor != 0 {
			// The same. The place on the left has not been read as one of a cursor yet.
			if target == 0 || c.text(target) != c.text(first) {
				c.throughWritten(first, cursor, "`append` takes over `"+c.text(first)+"`")
			}
			c.rest(n.B, 1)
			return invalid()
		}
		if s.root != 0 && c.readOnly(s.root) {
			// When the result goes back to the same place, the assignment has said it.
			if target == 0 || !c.samePlace(target, first) {
				c.frozen(first, s.root, "`append` takes over `"+c.text(first)+"`")
			}
			c.rest(n.B, 1)
			return invalid()
		}
		if T := &c.info.Types; T.IsShared(s.typ) && T.Under(T.Elem(T.Underlying(s.typ))) == types.KindSlice {
			// The next line says it: a shared slice does not grow, wherever the result goes.
			break
		}
		if absent && !statement || c.info.Types.IsChan(s.typ) {
			break // no slice, wherever the result goes
		}
		if target == 0 || !c.samePlace(target, first) {
			d := diag.Diagnostic{
				Code:    diag.AppendNotAssigned,
				Message: "the result of `append` must be assigned back to `" + c.text(first) + "`",
				Primary: diag.Label{Span: n.Span, Text: "`append` takes over `" + c.text(first) + "` and returns the slice that replaces it"},
				Notes:   []string{"`append` may move the elements to a larger buffer, so the slice it was given is no longer valid; the result goes back where the argument came from"},
			}
			switch {
			case !c.samePlace(first, first):
				// Written twice, it would still not be certain to be one place: there
				// is a call in it, which may return something else the second time.
				if target != 0 && c.sameTree(target, first) {
					d.Related = []diag.Label{{Span: c.span(target), Text: "this is computed on its own, and may name another place"}}
				} else if target != 0 {
					d.Related = []diag.Label{{Span: c.span(target), Text: "the result goes to `" + c.text(target) + "` instead"}}
				}
				if c.has(first, c.callWritten) {
					d.Notes = append(d.Notes, "`"+c.text(first)+"` contains a call, and cb does not assume that two calls return the same value")
				} else {
					d.Notes = append(d.Notes, "`"+c.text(first)+"` assigns to a variable where it is computed, and would do so twice")
				}
				d.Help = []string{"compute " + pick(c.has(first, c.callWritten), "the result of the call", "what the brackets hold") + " once, into a variable, and use the variable in both places"}
				if at := c.lentAt(c.lentIn(first)); at != 0 {
					// A call that lends a place of its argument, `a.At(k).list`.
					d.Help = []string{"make the call once, and bind a variable to what it lends: `v := &" + c.unwrappedText(c.lentIn(first)) + "`; then use `v` in both places"}
				}
			case statement:
				d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.Start, End: n.Span.Start}, Replacement: c.tree.Text(first) + " = ", Text: "assign the result back"}}
			case target != 0:
				d.Related = []diag.Label{{Span: c.span(target), Text: "the result goes to `" + c.text(target) + "` instead"}}
				d.Help = []string{"write `" + c.text(first) + " = " + c.text(node) + "`"}
			default:
				d.Help = []string{"write `" + c.text(first) + " = " + c.text(node) + "` in a statement of its own, then use `" + c.text(first) + "`"}
			}
			c.report(d)
			c.rest(n.B, 1)
			return invalid()
		}
	default:
		c.single(&s)
		if s.mode != modeInvalid && s.window {
			return grows("a slice expression yields a window", 0)
		}
		if s.mode != modeInvalid && s.place {
			// A slice in its place, seen under another name for its type, as
			// `Names(t.list)`: `append` takes it over as it takes a value, so the
			// place has to be one that can give its value away.
			before := s
			before.node = first
			if !c.consume(&before, "taken over by `append`") {
				c.rest(n.B, 1)
				return invalid()
			}
		}
	}
	if s.mode == modeInvalid {
		c.rest(n.B, 1)
		return invalid()
	}
	grown := s.typ
	if absent {
		// `append(x, y...)`: what is added may be missing as well, and may be `x` itself.
		y, last := invalid(), c.tree.ListAt(n.B, count-1)
		if n.Flag&syntax.FlagVariadic != 0 && count == 2 && !c.isBorrow(last) {
			y = c.argument(last)
			c.single(&y)
		} else {
			c.rest(n.B, 1)
		}
		if elem := T.Elem(T.Underlying(c.inside(s.typ))); c.holdsShape(y, "`append` with `...`", "~[]"+c.typeName(elem)) {
			defer c.spreadAbsent(last, y, c.inside(s.typ))
		}
		headline, more := "`append` adds to a slice, and `"+c.text(first)+"` "+c.lost(s.typ), c.sliceOfOptionals(s)
		if ok, _ := c.movable(s); back && !ok {
			// The slice grows where it is.
			c.changesAbsent(s, headline, more...)
			return invalid()
		}
		c.mayBeAbsentIn(s, headline, false, !back, more)
		if !back {
			// `y := append(x, 1)`: with a slice in `x` the result goes back to `x`, so the
			// value is taken out of it here, and the fix stays here as well.
			delete(c.declUses, c.span(first))
		}
		return invalid()
	}
	if T.Under(s.typ) != types.KindSlice {
		c.rest(n.B, 1)
		added := []int32{}
		for i := 1; i < count; i++ {
			added = append(added, c.tree.ListAt(n.B, i))
		}
		return c.badShape(first, grown, "`append` adds to a slice, and `"+c.text(first)+"` is "+c.describe(s), "not a slice", []string{}, c.growHelp(grown, first, added, n.Flag&syntax.FlagVariadic != 0), "`append`", "~[]int")
	}
	elem := T.Elem(s.typ)
	if n.Flag&syntax.FlagVariadic != 0 {
		last := c.tree.ListAt(n.B, count-1)
		if count != 2 {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidVariadic,
				Message: "with `...`, `append` takes the slice to grow and one slice to add, but " + given(count-1) + " after the first",
				Primary: diag.Label{Span: source.Span{Start: c.span(last).Start, End: n.Span.End - 1}, Text: "`...` adds every element of this slice"},
				Notes:   []string{"`append` adds either separate values or one slice followed by `...`, never both"},
			})
			c.rest(n.B, 1)
			return invalid()
		}
		c.onlyLooks(last)
		y := c.argument(last)
		c.partRead = 0
		c.single(&y)
		c.defaultType(&y)
		c.readStarred(n.B, count-1, &y, func(added types.Type) bool { return c.addsTo(elem, added) })
		if y.mode == modeInvalid {
			return invalid()
		}
		added := y.typ
		if c.holdsShape(y, "`append` with `...`", "~[]"+c.typeName(elem)) {
			c.spreadAbsent(last, y, grown)
			return invalid()
		}
		switch {
		case T.Under(y.typ) == types.KindSlice && T.Elem(y.typ) == elem:
			if !c.givesElements(first, c.tree.ListAt(n.B, count-1), y, elem) {
				return invalid()
			}
		case T.Under(y.typ) == types.KindString && T.IsByte(elem):
		case T.IsByte(elem) && c.bytesOrStrings(y.typ):
			// A string or a slice of bytes, whichever the type parameter stands for.
		default:
			return c.badShape(last, added, "`"+c.text(last)+"...` cannot be added to a `"+c.typeName(grown)+"`: it is "+c.describe(y), "the elements must be `"+c.typeName(elem)+"`", []string{}, []string{}, "`append` with `...`", "~[]"+c.typeName(elem))
		}
		return operand{mode: modeValue, typ: s.typ}
	}
	for i := 1; i < count; i++ {
		c.expects(c.tree.ListAt(n.B, i), elem, "an element of `"+c.typeName(s.typ)+"`")
		x := c.argument(c.tree.ListAt(n.B, i))
		before := x
		c.assign(&x, elem, "an element of `"+c.typeName(s.typ)+"`", 0)
		c.taking(c.tree.ListAt(n.B, i), s.typ, "", func() {
			c.noWindow(x, "stored in a slice")
			c.given(before, &x, "stored in `"+c.text(c.tree.ListAt(n.B, 0))+"`")
		})
	}
	return operand{mode: modeValue, typ: s.typ}
}

// entryHoldsOptional reports `append(m[k], v)` for a map whose entries are optional slices:
// an entry that is there may still hold no slice.
func (c *checker) entryHoldsOptional(entry int32, x operand) {
	T := &c.info.Types
	text := c.text(entry)
	d := c.absentValue(x, "`append` adds to a slice, and `"+text+"` "+c.lost(x.typ))
	d.Notes = []string{"an entry of this map holds " + c.a(x.typ) + ", so there may be no slice in it also where the key is there"}
	m := c.info.TypeOf[c.strip(c.tree.Node(c.strip(entry)).A)]
	given := map[string]bool{}
	v := c.nextSpare(given, "v", "entry")
	found := c.nextSpare(given, "found", "list")
	d.Help = []string{"to add to the slice that is there, borrow the entry, and then what it holds: `if " + v + " := &" + text + " { if " + found + " := &" + v + " { ... } }`, with `" + found + " = append(" + found + ", ...)` in the block"}
	if T.Under(x.typ) == types.KindOptional && m != types.Invalid && T.Kind(m) == types.KindMap {
		held := c.typeName(T.Map(T.Key(m), c.inside(x.typ)))
		d.Help = append(d.Help, "a map says by itself whether a key is there: where that is all the optional is for, declare the map as `"+held+"`, and `"+text+" = append("+text+", ...)` starts a slice for a key that is missing")
	}
	c.report(d)
}

// spreading is how a slice is given away that `append` with `...` takes the elements of.
const spreading = "added to "

// givesElements checks the slice at from, read as x, whose elements `append(to, from...)` adds.
// Elements of a copy type are copied, and the slice is only read. Elements of a move type are
// moved, all of them at once, so the slice is given over as a single element is: it has to own
// them, and to stand where it can be left without a value. The result is false where something
// was reported.
func (c *checker) givesElements(to int32, from int32, x operand, elem types.Type) bool {
	T := &c.info.Types
	if elem == types.Invalid || T.IsCopy(elem) {
		return true
	}
	text, taker, how := c.text(from), c.text(to), ""
	switch c.tree.Node(c.strip(to)).Kind {
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeUnary:
		how = spreading + "`" + taker + "`"
	default:
		// `append([][]int{}, xs...)`: nothing holds the slice that grows.
		how, taker = spreading+"another slice", ""
	}
	// A parameter that is a slice of the caller is a window too, and is told as what it is.
	param := x.window && x.root != 0 && c.info.Objects[x.root].Param && c.tree.Node(c.bare(from)).Kind == syntax.NodeIdent
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Primary: diag.Label{Span: c.span(from), Text: "each of these elements has one owner"},
		Notes:   []string{c.moves(elem) + ": `append` with `...` moves the elements, and takes over the slice that owns them"},
	}
	by, itself, stands := c.sharedOn(from), taker != "" && c.samePlace(to, from), false
	switch {
	case itself:
		d.Message = "the elements of `" + text + "` cannot be added to it a second time"
	case by != 0:
		d.Message = "the elements of `" + text + "` cannot be moved: `" + c.text(by) + "` is shared"
		d.Primary.Text = "every owner of `" + c.text(by) + "` reads these elements"
	case x.window && !param:
		d.Message = "the elements of `" + text + "` cannot be moved: it is a window, which owns none of them"
		d.Primary.Text = "the value that owns these elements keeps them"
		if inner := c.bare(from); c.stands(inner) {
			// It borrows the whole slice: every other message calls it that.
			stands = true
			o := c.info.Objects[c.info.Ref[inner]]
			d.Message = "the elements of `" + text + "` cannot be moved: it is a borrow, which owns none of them"
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` borrows a slice that another place owns"}}
		}
	case c.mayBeCleaned(x.typ):
		d.Message = "the elements of `" + text + "` cannot be moved out of it: `" + c.typeName(x.typ) + "` has a cleanup method"
		d.Notes = append(d.Notes, "the cleanup method runs when the owner of the value dies, and it must find every element in place")
	case param:
		x.mode, x.reach = modeVar, reachWhole
		_, out := c.movable(x)
		c.cannotMove(x, how, out)
		return false
	default:
		before := x
		c.given(before, &x, how)
		return x.mode != modeInvalid
	}
	whole := text
	if n := c.tree.Node(c.strip(from)); n.Kind == syntax.NodeUnary && n.Op == syntax.Mul {
		whole = "*" + c.enclose(n.A) // also where the program leaves the `*` out
	}
	switch copied, ok := c.cloneText(from, x.typ, whole); {
	case ok && c.cloneable(elem):
		d.Fixes = []diag.Fix{{Span: c.span(from), Replacement: copied, Text: "add copies of the elements", Choice: true}}
	case c.cloneable(elem) && itself:
		// The slice grows while the loop runs: its length is taken before.
		d.Help = []string{"add the elements one by one, each as a value of its own, up to the length that the slice has before: `n := len(" + text + ")`, and then `for i := 0; i < n; i++ { " + taker + " = append(" + taker + ", clone(" + c.indexed(from) + "[i])) }`"}
	case itself:
		d.Help = []string{"`" + text + "` has each of these elements already: for a slice to have one value twice, let each element be a shared value, `shared " + c.typeName(elem) + "`, whose copies lead to one value"}
	case stands && !c.sealed(c.rootOf(from), from):
		d.Help = []string{"to move all of them, and leave the place that `" + text + "` borrows with an empty slice, take the slice out of there: `replace(&" + text + ", " + c.typeName(x.typ) + "{})...`"}
	case c.cloneable(elem) && taker != "":
		d.Help = []string{"add the elements one by one, each as a value of its own: `for i := 0; i < len(" + text + "); i++ { " + taker + " = append(" + taker + ", clone(" + c.indexed(from) + "[i])) }`"}
	case c.cloneable(elem):
		d.Help = []string{"add the elements one by one, each as a value of its own, with `clone`"}
	default:
		moving := "move the elements one by one: `replace` or `take` takes each out of a slice that can be written, and `append` adds it"
		if T.Under(elem) != types.KindOptional {
			// `take` leaves `none` behind, which only an optional element can hold.
			moving = "move the elements one by one: `replace` takes each out of a slice that can be written, in exchange for another value of its type, and `append` adds it"
		}
		d.Help = []string{c.takingOut(from, elem, moving)}
	}
	c.report(d)
	return false
}

// takingOut returns the help for elements of the slice at src that are to go into another slice and
// cannot be cloned: other, but for a slice that is shared or only read, which nothing is taken
// out of.
func (c *checker) takingOut(src int32, elem types.Type, other string) string {
	why := "that is shared"
	if c.sharedOn(src) == 0 {
		if !c.sealed(c.rootOf(src), src) {
			return other
		}
		why = "that is only read, as `" + c.text(src) + "` is here"
	}
	return "nothing is taken out of a slice " + why + ": to have the elements in both slices, let each of them be a shared value itself, `shared " + c.typeName(elem) + "`, whose copies lead to one value"
}

// duplicated reports elements of a move type that `copy` would duplicate bit by bit: two
// slices would then own what one element holds. src is the slice the elements come from,
// and the two helps say what to write for elements that `clone` copies and for those it
// does not.
func (c *checker) duplicated(src int32, elem types.Type, name string, cloning string, moving string) bool {
	T := &c.info.Types
	if elem == types.Invalid || T.IsCopy(elem) {
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + name + "` would duplicate the elements of `" + c.text(src) + "`, and " + c.a(elem) + " is moved, not copied",
		Primary: diag.Label{Span: c.span(src), Text: "each of these elements has one owner"},
		Notes:   []string{c.moves(elem) + ": `" + name + "` copies elements as they are, and two slices would then own what one element holds"},
	}
	if c.cloneable(elem) {
		d.Help = []string{cloning}
	} else {
		d.Help = []string{moving}
		if T.Under(elem) != types.KindOptional {
			// `take` leaves `none` behind, which only an optional element can hold.
			d.Help = []string{strings.Replace(moving, "`replace` or `take` takes each out of a slice that can be written", "`replace` takes each out of a slice that can be written, in exchange for another value of its type", 1)}
		}
	}
	c.report(d)
	return true
}

// samePlace reports whether two expressions name the same storage: the same variable,
// the same field of it, the same element.
func (c *checker) samePlace(a int32, b int32) bool {
	a, b = c.strip(a), c.strip(b)
	na, nb := c.tree.Node(a), c.tree.Node(b)
	if na.Kind != nb.Kind {
		return false
	}
	switch na.Kind {
	case syntax.NodeIdent:
		return c.info.Ref[a] != 0 && c.info.Ref[a] == c.info.Ref[b]
	case syntax.NodeSelector:
		return c.tree.Name(na.B) == c.tree.Name(nb.B) && c.samePlace(na.A, nb.A)
	case syntax.NodeIndex:
		return c.samePlace(na.A, nb.A) && c.sameValue(na.B, nb.B)
	case syntax.NodeUnary:
		return na.Op == syntax.Mul && nb.Op == syntax.Mul && c.samePlace(na.A, nb.A)
	}
	return false
}

// sameValue reports whether two expressions of one statement are certain to have the
// same value: the same constant, the same place, or the same expression written
// twice with no call in it, such as `i%5` and `i % 5`.
func (c *checker) sameValue(a int32, b int32) bool {
	a, b = c.strip(a), c.strip(b)
	va, vb := c.info.ValueOf[a], c.info.ValueOf[b]
	if va.Kind != constant.Unknown || vb.Kind != constant.Unknown {
		return va.Kind == vb.Kind && va.String() == vb.String()
	}
	if c.samePlace(a, b) {
		return true
	}
	return c.pure(a) && c.pure(b) && c.sameTree(a, b)
}

// sameTree reports whether two expressions are written alike: the same operations on
// the same names and literals, whatever the spaces and parentheses.
func (c *checker) sameTree(a int32, b int32) bool {
	a, b = c.strip(a), c.strip(b)
	na, nb := c.tree.Node(a), c.tree.Node(b)
	if na.Kind != nb.Kind || na.Op != nb.Op || na.Flag != nb.Flag {
		return false
	}
	if na.Kind == syntax.NodeIdent && c.info.Ref[a] != c.info.Ref[b] {
		return false
	}
	ca, cb := c.tree.Children(a), c.tree.Children(b)
	if len(ca) != len(cb) {
		return false
	}
	if len(ca) == 0 {
		wa, given := c.madeNames[a]
		if wb, also := c.madeNames[b]; given && also && wa.sel.Kind == types.NotFound {
			// The span of a name that the checker wrote is the one of what was read.
			return wa.fn == wb.fn && wa.as == wb.as
		}
		return c.tree.Text(a) == c.tree.Text(b)
	}
	for i := range ca {
		if !c.sameTree(ca[i], cb[i]) {
			return false
		}
	}
	return true
}

// noWindow reports a window that is put where only a value that owns its storage may
// go. how says what happens to it: "returned", "stored in a literal". A parameter that
// is a slice of the caller is a window too, and is reported as what it is: a value the
// function was lent.
func (c *checker) noWindow(x operand, how string) {
	if x.mode == modeInvalid || !x.window || c.info.Types.Under(x.typ) != types.KindSlice {
		return
	}
	if x.lent != 0 && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent {
		y := x
		y.mode, y.root, y.reach = modeVar, x.lent, reachWhole
		_, from := c.movable(y)
		c.cannotMove(y, how, from)
		return
	}
	c.escapes(x, how)
}
