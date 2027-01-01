package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// inference is what the arguments of a call said about the type parameters of the
// function that is called: the instance that is called then, and for each type
// parameter the type it stands for and the argument that said so first (-1 for a type
// argument that the program wrote, or one that a constraint gave).
type inference struct {
	ok    bool
	inst  int32
	bound []types.Type
	said  []int
	// rebound says which type arguments a later argument changed: a declared type
	// that took the place of the unnamed type it is declared as.
	rebound []bool
	given   int // how many type arguments the program wrote
}

// inferCheck is the check of worked out type arguments against their constraints,
// kept for later when it is asked for before every declaration is read.
type inferCheck struct {
	// asked says, for the type arguments that the type of a parameter gave a
	// function which is passed, what asked for them; it is empty for a call.
	asked  string
	g      int32
	node   int32   // the function as the call names it
	blame  []int32 // for each type parameter, the node that said what it is
	bound  []types.Type
	given  int // how many type arguments the program wrote
	worked []bool
	// consts says which type arguments a constant without a type decided.
	consts []bool
}

// mentionsAny reports whether one of the type parameters is a part of the type x.
func (c *checker) mentionsAny(x types.Type, params []types.Type) bool {
	for _, p := range params {
		if c.info.Types.MentionsParam(x, p) {
			return true
		}
	}
	return false
}

// countsFit reports whether a call gives as many arguments as the function takes.
// When it does not, the type arguments are not worked out: the count is what is wrong.
func (c *checker) countsFit(node int32, args []operand, nparams int, variadic bool) bool {
	T := &c.info.Types
	spread := c.tree.Node(node).Flag&syntax.FlagVariadic != 0
	count := len(args)
	if count == 1 && !spread && args[0].mode == modeValue && T.Kind(args[0].typ) == types.KindTuple {
		count = T.Count(args[0].typ)
	}
	if spread {
		return variadic && count == nparams
	}
	return count == nparams || (variadic && count >= nparams-1)
}

// infer works out the type arguments of a call of a function with type parameters
// from its arguments, which have been checked by themselves: gfi is the function, given
// the type arguments that the program wrote, the first ones of the list or none. The
// rules are Go's:
//
//   - An argument with a type says what the type parameters in the type of its
//     parameter stand for. A declared type meets an unnamed type of the same
//     structure, and the first argument that says what a type parameter is decides it.
//   - A constraint that gives every type of its set one structure says what the type
//     parameters in that structure stand for: with `S ~[]E`, a slice type for `S` says
//     what `E` is.
//   - Constants without a type come last: a type parameter that nothing else decided
//     is the type such a constant has by itself, `float64` when one of several is
//     written with a point.
//
// And for what Go does not have: an argument for a parameter of type `T?` says what
// `T` is when it is an optional and when it is not; `none` says nothing; an argument
// written `&v` for an `inout` parameter says the type of `v` itself.
//
// A type parameter that nothing decided is reported, with the list to write. A type
// argument that does not satisfy its constraint is reported as one that was written.
func (c *checker) infer(node int32, gfi int32, given []types.Type, args []operand) inference {
	T := &c.info.Types
	n := c.tree.Node(node)
	failed := inference{bound: []types.Type{}, said: []int{}}
	gi := c.info.Funcs[gfi].generic - 1
	c.typeParams(gi)
	d := c.gdecls[gi]
	if d.state != resolved || len(given) > len(d.params) {
		// Too many type arguments are reported where the list is read.
		return failed
	}
	c.resolve(c.info.Funcs[gfi].Object)
	g := c.info.Funcs[gfi]
	if g.Sig == types.Invalid || !c.sound(gfi) {
		// What is wrong with the signature was said at the declaration.
		return failed
	}
	params := d.params
	bound, said := []types.Type{}, []int{}
	// A type argument that the program wrote is not changed by an argument.
	fixed, rebound := []bool{}, []bool{}
	consts, constAt, byConst := []types.Type{}, []int{}, []bool{}
	for i := range params {
		fixed = append(fixed, i < len(given))
		rebound = append(rebound, false)
		byConst = append(byConst, false)
		if i < len(given) {
			bound = append(bound, given[i])
		} else {
			bound = append(bound, types.Invalid)
		}
		said = append(said, -1)
		consts = append(consts, types.Invalid)
		constAt = append(constAt, -1)
	}
	nparams := len(g.Params)
	variadic := T.Variadic(g.Sig)
	spread := n.Flag&syntax.FlagVariadic != 0
	count := len(args)
	tuple := count == 1 && !spread && args[0].mode == modeValue && T.Kind(args[0].typ) == types.KindTuple
	if tuple {
		count = T.Count(args[0].typ)
	}
	// What the list says may say more through the constraints, before any argument.
	if bad := T.InferCore(params, bound, fixed); bad >= 0 {
		c.notBuiltAsConstraint(node, d, bad, bound, said, args, len(given), byConst)
		return failed
	}
	// quiet is set once an argument is wrong by itself: what it would have said is
	// missing, and a type parameter that stays open is no second mistake.
	quiet := false
	misfit := []int{}
	waiting := []int{}
	for i := 0; i < count && nparams > 0; i++ {
		p := c.info.Objects[g.Params[min(i, nparams-1)]]
		want := p.Type
		if variadic && i >= nparams-1 && !spread && want != types.Invalid {
			want = T.Elem(want)
		}
		if want == types.Invalid {
			quiet = true
			continue
		}
		if !c.mentionsAny(want, params) {
			continue
		}
		have := types.Invalid
		if tuple {
			have = T.At(args[0].typ, i)
		} else {
			x := args[i]
			switch {
			case x.mode == modeInvalid:
				quiet = true
				continue
			case x.mode == modeFunc && c.info.Funcs[c.info.Objects[x.obj].Func].Template():
				// A function with type parameters whose type arguments wait for
				// what the other arguments say: it is asked when they all spoke.
				waiting = append(waiting, i)
				continue
			case x.mode == modeType || x.mode == modeBuiltin || x.mode == modeNoValue:
				// No value at all: that is reported where the argument is passed.
				quiet = true
				continue
			case x.mode == modeNone || x.typ == types.UntypedNull:
				// `none` and the null pointer have no type of their own.
				continue
			case T.IsUntyped(x.typ):
				// For a parameter `T` or `T?`: the constant is wrapped for the second.
				plain := want
				if T.Kind(plain) == types.KindOptional {
					plain = T.Elem(plain)
				}
				for k, tp := range params {
					if tp != plain {
						continue
					}
					// Of several numbers the widest kind decides, as in Go: an
					// integer, then a code point, then a number with a point.
					number := x.typ >= types.UntypedInt && x.typ <= types.UntypedFloat
					wider := number && consts[k] >= types.UntypedInt && consts[k] < x.typ
					if consts[k] == types.Invalid || wider {
						consts[k] = x.typ
					}
					if constAt[k] < 0 || wider {
						constAt[k] = i
					}
				}
				continue
			}
			have = x.typ
			if !variadic || i < nparams-1 || spread {
				have = c.sharedSays(have, want, p)
			}
		}
		before, was := types.CopyOf(bound), copyFlags(fixed)
		fits, bad := c.argumentSays(want, have, params, bound, fixed, c.saysLoosely(p))
		if !fits {
			// An argument that does not fit its parameter says nothing. Whether it
			// may be passed is decided against the instance.
			misfit = append(misfit, i)
			continue
		}
		// What the argument itself said: the constraints may have said more.
		direct := types.CopyOf(before)
		T.Unify(want, have, params, direct, was, c.saysLoosely(p))
		for k := range bound {
			if before[k] != direct[k] {
				rebound[k] = before[k] != types.Invalid
				said[k] = i
			}
		}
		if bad >= 0 {
			if !quiet {
				c.notBuiltAsConstraint(node, d, bad, bound, said, args, len(given), byConst)
			}
			return failed
		}
	}
	for k := range params {
		if bound[k] == types.Invalid && consts[k] != types.Invalid {
			bound[k], said[k], byConst[k] = T.Default(consts[k]), constAt[k], true
		}
	}
	if bad := T.InferCore(params, bound, fixed); bad >= 0 {
		if !quiet {
			c.notBuiltAsConstraint(node, d, bad, bound, said, args, len(given), byConst)
		}
		return failed
	}
	// The functions with type parameters, passed where a function type is asked for:
	// each is the instance that the type of its parameter makes of it, with what is
	// known by now in place, and what the instance is says the rest, as any argument
	// does. So `Then(1, Text, Text)` is worked out from left to right. One whose
	// parameter does not say enough yet is asked again when another has spoken, and
	// the last round, in which none can speak, says what is missing for the first.
	done := []bool{}
	for range waiting {
		done = append(done, false)
	}
	left, lastRound := len(waiting), false
	for left > 0 && !quiet {
		spoke := false
		for w := 0; w < len(waiting) && !quiet; w++ {
			i := waiting[w]
			if done[w] {
				continue
			}
			p := c.info.Objects[g.Params[min(i, nparams-1)]]
			want := p.Type
			if variadic && i >= nparams-1 && !spread {
				want = T.Elem(want)
			}
			from, to, open := []types.Type{}, []types.Type{}, []types.Type{}
			for k, tp := range params {
				if bound[k] != types.Invalid {
					from, to = append(from, tp), append(to, bound[k])
				} else {
					open = append(open, tp)
				}
			}
			_, context, _ := c.parameter(gfi, c.text(n.A), i)
			if !c.instanceFor(&args[i], T.Subst(want, from, to), open, context, !lastRound) {
				// Refused, which was said and is the one mistake to report, or still
				// waiting for another argument.
				quiet = args[i].mode == modeInvalid
				continue
			}
			done[w], spoke = true, true
			left--
			before, was := types.CopyOf(bound), copyFlags(fixed)
			fits, bad := c.argumentSays(want, args[i].typ, params, bound, fixed, true)
			if !fits {
				misfit = append(misfit, i)
				continue
			}
			direct := types.CopyOf(before)
			T.Unify(want, args[i].typ, params, direct, was, true)
			for k := range bound {
				if before[k] != direct[k] {
					rebound[k] = before[k] != types.Invalid
					said[k] = i
				}
			}
			if bad >= 0 {
				if !quiet {
					c.notBuiltAsConstraint(node, d, bad, bound, said, args, len(given), byConst)
				}
				return failed
			}
		}
		if lastRound {
			break
		}
		lastRound = !spoke
	}
	missing := []int{}
	for k := range params {
		if bound[k] == types.Invalid {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		if !quiet {
			parts := types.Invalid
			if tuple {
				parts = args[0].typ
			}
			c.notInferred(node, gfi, d, bound, missing, misfit, args, said, len(given), parts)
		}
		return failed
	}
	check := inferCheck{g: gi, node: n.A, blame: []int32{}, bound: bound, given: len(given), worked: []bool{}, consts: byConst}
	for k := range params {
		at := n.A
		if said[k] >= 0 && !tuple {
			at = args[said[k]].node
		}
		check.blame = append(check.blame, at)
		check.worked = append(check.worked, said[k] >= 0)
	}
	if !c.declsDone || c.unsettled > 0 {
		c.infersLater = append(c.infersLater, check)
	} else if !c.checkInferred(check) {
		return failed
	}
	inst := c.instFunc(gfi, bound)
	c.info.Inst[c.strip(n.A)] = inst + 1
	if !c.info.Funcs[inst].Open {
		c.use(c.info.Funcs[inst].Object)
	}
	return inference{ok: true, inst: inst, bound: bound, said: said, rebound: rebound, given: len(given)}
}

// argumentSays lets the type have of one argument say what the type parameters in
// the type want of its parameter are, and then lets the constraints say what follows
// from it. An argument that does not fit leaves bound and fixed as they were. It
// returns whether the argument fit, and the first type parameter that is not built as
// its constraint says, or -1. The call and the question that is asked before an
// argument is read (saidSoFar) both go this way, so they never disagree.
func (c *checker) argumentSays(want types.Type, have types.Type, params []types.Type, bound []types.Type, fixed []bool, loose bool) (bool, int) {
	T := &c.info.Types
	before, was := types.CopyOf(bound), copyFlags(fixed)
	if !T.Unify(want, have, params, bound, fixed, loose) {
		for k := range bound {
			bound[k], fixed[k] = before[k], was[k]
		}
		return false, -1
	}
	return true, T.InferCore(params, bound, fixed)
}

// copyFlags returns a list of its own with the values of xs.
func copyFlags(xs []bool) []bool {
	out := []bool{}
	for _, x := range xs {
		out = append(out, x)
	}
	return out
}

// nothingSaid returns, for n type parameters, a list of types that says nothing yet and the
// list that says that none of them is fixed: what a question to the unifier starts
// from when it is asked apart from the call.
func nothingSaid(n int) ([]types.Type, []bool) {
	bound, fixed := []types.Type{}, []bool{}
	for i := 0; i < n; i++ {
		bound = append(bound, types.Invalid)
		fixed = append(fixed, false)
	}
	return bound, fixed
}

// boundSoFar returns what the list of a call and the arguments read so far make of
// the type parameters of the function gfi, with Invalid for one that nothing has said,
// and whether there is such a list at all (not for a function whose declaration is
// broken). It is asked before an argument is read, where how the argument is read
// depends on its parameter's type.
func (c *checker) boundSoFar(gfi int32, given []types.Type, args []operand, spread bool) ([]types.Type, bool) {
	T := &c.info.Types
	gi := c.info.Funcs[gfi].generic - 1
	c.typeParams(gi)
	d := c.gdecls[gi]
	g := c.info.Funcs[gfi]
	if d.state != resolved || len(given) > len(d.params) || g.Sig == types.Invalid {
		return []types.Type{}, false
	}
	bound, fixed := nothingSaid(len(d.params))
	for i := range given {
		bound[i], fixed[i] = given[i], true
	}
	if T.InferCore(d.params, bound, fixed) >= 0 {
		return []types.Type{}, false
	}
	nparams := len(g.Params)
	variadic := T.Variadic(g.Sig)
	for i := 0; i < len(args) && nparams > 0; i++ {
		p := c.info.Objects[g.Params[min(i, nparams-1)]]
		want, x := p.Type, args[i]
		if variadic && i >= nparams-1 && !spread && want != types.Invalid {
			want = T.Elem(want)
		}
		typed := x.mode != modeInvalid && x.mode != modeNone && x.mode != modeType && x.mode != modeBuiltin && x.mode != modeNoValue
		if typed && x.mode == modeFunc {
			typed = !c.info.Funcs[c.info.Objects[x.obj].Func].Template()
		}
		if want == types.Invalid || !typed || x.typ == types.Invalid || T.IsUntyped(x.typ) || T.Kind(x.typ) == types.KindTuple {
			continue
		}
		have := x.typ
		if !variadic || i < nparams-1 || spread {
			have = c.sharedSays(have, want, p)
		}
		if _, bad := c.argumentSays(want, have, d.params, bound, fixed, c.saysLoosely(p)); bad >= 0 {
			return []types.Type{}, false
		}
	}
	return bound, true
}

// saidSoFar returns what the list of a call and the arguments read so far make of the
// type parameter tp of the function gfi, or Invalid where they do not say. It is asked
// before an argument is read whose parameter is of the type tp: how such an argument
// is read depends on whether the type is a function type, and the argument itself
// decides that only when nothing before it has.
func (c *checker) saidSoFar(gfi int32, given []types.Type, args []operand, spread bool, tp types.Type) types.Type {
	bound, ok := c.boundSoFar(gfi, given, args, spread)
	if !ok {
		return types.Invalid
	}
	for k, p := range c.gdecls[c.info.Funcs[gfi].generic-1].params {
		if p == tp {
			return bound[k]
		}
	}
	return types.Invalid
}

// expectedSoFar returns the type that a parameter of the function gfi, written as
// declared, has by what the list of a call and the arguments read so far say, and the
// type parameters in it that nothing has said yet. The type is what a function
// literal, or a function with type parameters, that is the next argument is expected
// as, as far as it is known.
func (c *checker) expectedSoFar(gfi int32, given []types.Type, args []operand, spread bool, declared types.Type) (types.Type, []types.Type) {
	T := &c.info.Types
	open := []types.Type{}
	bound, ok := c.boundSoFar(gfi, given, args, spread)
	if !ok || declared == types.Invalid {
		return types.Invalid, open
	}
	from, to := []types.Type{}, []types.Type{}
	for k, p := range c.gdecls[c.info.Funcs[gfi].generic-1].params {
		if bound[k] != types.Invalid {
			from, to = append(from, p), append(to, bound[k])
		} else {
			open = append(open, p)
		}
	}
	return T.Subst(declared, from, to), open
}

// instanceFor makes of a function with type parameters that is passed as an argument
// the instance that the function type want asks for: the type arguments are what
// makes the function of that type. open lists the type parameters of the call that
// nothing has said yet, where the call itself is still being worked out: what the
// function has in their place says nothing here, and says what they are afterwards.
// what names the parameter for messages. It reports whether x is the instance now;
// when it is not, the reason is reported and x is no value. With wait set, a function
// whose type arguments another argument of the call may still say is left as it is,
// and nothing is reported: the call asks again.
func (c *checker) instanceFor(x *operand, want types.Type, open []types.Type, what string, wait bool) bool {
	T := &c.info.Types
	gfi := c.info.Objects[x.obj].Func
	gi := c.info.Funcs[gfi].generic - 1
	c.typeParams(gi)
	d := c.gdecls[gi]
	c.resolve(c.info.Funcs[gfi].Object)
	g := c.info.Funcs[gfi]
	failed := func(why string, bound []types.Type) bool {
		c.notFromExpected(x.node, gfi, d, bound, want, what, why)
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return false
	}
	never := func(found string, why string) bool {
		c.neverFits(x.node, gfi, want, what, found, why)
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return false
	}
	bound, fixed := nothingSaid(len(d.params))
	if d.state != resolved || g.Sig == types.Invalid || !c.sound(gfi) || want == types.Invalid {
		// What is wrong was said at the declaration, or where the type was written.
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return false
	}
	w := want
	if T.Under(w) == types.KindOptional {
		// An optional callback: the function is wrapped for it.
		w = T.Elem(T.Underlying(w))
	}
	if T.Under(w) != types.KindFunc {
		for _, o := range open {
			if w == o && wait {
				return false
			}
			if w == o {
				return failed("the type of "+what+" is `"+c.typeName(w)+"`, which this very argument would have to say", bound)
			}
		}
		return never("expected `"+c.typeName(want)+"`, found a function", "")
	}
	if !T.UnifyOpen(g.Sig, w, d.params, bound, fixed, open, true) || T.InferCore(d.params, bound, fixed) >= 0 {
		// What stands in the way, where it is the number of parameters or the mode
		// of one, which no type argument changes.
		why, asked := "", T.Promising(T.Underlying(w))
		if have, wanted := T.Count(g.Sig), T.Count(asked); have != wanted {
			why = "`" + c.text(x.node) + "` takes " + counted(have, "parameter") + ", and a `" + c.typeName(asked) + "` takes " + counted(wanted, "parameter")
		} else {
			for i := 0; i < have && why == ""; i++ {
				if a, b := T.ParamMode(g.Sig, i), T.ParamMode(asked, i); a != b {
					why = "parameter " + strconv.Itoa(i+1) + " of `" + c.text(x.node) + "` is " + modeSaid(a) + ", and that of a `" + c.typeName(asked) + "` is " + modeSaid(b) + ": the mode of a parameter is a part of a function type"
				}
			}
		}
		return never("no type arguments make `"+c.text(x.node)+"` a `"+c.typeName(asked)+"`", why)
	}
	for k, p := range d.params {
		if bound[k] == types.Invalid && wait && len(open) > 0 {
			return false
		}
		if bound[k] == types.Invalid {
			why := "`" + c.typeName(T.Promising(T.Underlying(w))) + "` does not say what `" + c.typeName(p) + "` is"
			if len(open) > 0 {
				why += ", and no other argument of the call does"
			}
			return failed(why, bound)
		}
	}
	check := inferCheck{g: gi, node: x.node, blame: []int32{}, bound: bound, given: 0, worked: []bool{}, consts: []bool{}}
	check.asked = what + " asks for a `" + c.typeName(T.Promising(T.Underlying(w))) + "`, and `" + c.text(x.node) + "` is written without its type arguments, so cb took them from that type"
	for range d.params {
		check.blame = append(check.blame, x.node)
		check.worked = append(check.worked, true)
		check.consts = append(check.consts, false)
	}
	if !c.declsDone || c.unsettled > 0 {
		c.infersLater = append(c.infersLater, check)
	} else if !c.checkInferred(check) {
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return false
	}
	inst := c.instFunc(gfi, bound)
	c.info.Inst[c.strip(x.node)] = inst + 1
	if !c.info.Funcs[inst].Open {
		c.use(c.info.Funcs[inst].Object)
	}
	if !c.graphKnown(x.node, inst, false) {
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return false
	}
	// The name is of the type of the instance, also where it is written in
	// parentheses.
	for at := x.node; ; at = c.tree.Node(at).A {
		c.info.TypeOf[at] = c.info.Funcs[inst].Sig
		if c.tree.Node(at).Kind != syntax.NodeParen {
			break
		}
	}
	*x = operand{mode: modeFunc, typ: c.info.Funcs[inst].Sig, obj: c.info.Funcs[inst].Object, node: x.node}
	return true
}

// neverFits reports a function with type parameters that is passed as an argument
// where no list of type arguments makes it what the parameter asks for: a list would
// not help, so none is offered. found is what the place of the argument says.
func (c *checker) neverFits(node int32, gfi int32, want types.Type, what string, found string, why string) {
	f := c.info.Funcs[gfi]
	_, said := c.typeParamNames(f.generic - 1)
	shown := want
	if T := &c.info.Types; T.Kind(want) == types.KindFunc {
		// The word `mutating` plays no part in what is wrong, and a parameter has it
		// without having been written with it.
		shown = T.Promising(want)
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(node) + "` is a `" + c.typeName(f.Sig) + "` for every " + said + ", but " + what + " is `" + c.typeName(shown) + "`",
		Primary: diag.Label{Span: c.span(node), Text: found},
		Related: []diag.Label{{Span: c.span(c.tree.Node(f.Decl).A), Text: "`" + f.Name + "` is declared here"}},
		Notes:   []string{"where a function type is expected of a function with type parameters, cb works its type arguments out from that type: the instance is the one that is of that type, and here there is none"},
	}
	if why != "" {
		d.Notes = append(d.Notes, why)
	}
	c.report(d)
}

// modeSaid returns the mode of a parameter as a message says it.
func modeSaid(m types.Mode) string {
	if m == types.ModeDefault {
		return "in the default mode"
	}
	return "`" + modeName(m) + "`"
}

// notFromExpected reports a function with type parameters that is used where a
// function type is expected, as an argument is, and whose type arguments that type
// does not give: why says what stands in the way.
func (c *checker) notFromExpected(node int32, gfi int32, d genericDecl, bound []types.Type, want types.Type, what string, why string) {
	f := c.info.Funcs[gfi]
	count := len(d.params)
	missing := []string{}
	for k, p := range d.params {
		if k >= len(bound) || bound[k] == types.Invalid {
			missing = append(missing, "`"+c.typeName(p)+"`")
		}
	}
	each := "a type for " + strings.Join(missing, ", ")
	if k := len(missing); k > 1 {
		each = "a type for each of " + strings.Join(missing[:k-1], ", ") + " and " + missing[k-1]
	}
	list := c.listWith(d, bound, count-1)
	c.report(diag.Diagnostic{
		Code:    diag.GenericNotValue,
		Message: "`" + c.text(node) + "` is no value without its type arguments",
		Primary: diag.Label{Span: c.span(node), Text: "a function with type parameters, given for " + what},
		Related: []diag.Label{{Span: c.span(c.tree.Node(f.Decl).A), Text: "`" + f.Name + "` is declared with " + counted(count, "type parameter") + " here"}},
		Notes: []string{
			"a function with type parameters stands for one function for each list of type arguments, so the value has to say which one it is",
			"where a function type is expected of such a function, cb works its type arguments out from that type; here " + why,
		},
		Help: []string{"write the type arguments in brackets: `" + c.text(node) + "[" + list + "]`, with " + each},
	})
}

// checkInferred checks type arguments that were worked out against the constraints of
// their type parameters, and with them the written ones whose constraint names a type
// parameter that was worked out: those waited for this.
func (c *checker) checkInferred(a inferCheck) bool {
	T := &c.info.Types
	d := c.gdecls[a.g]
	valid := true
	written, first := []types.Type{}, []types.Type{}
	for i := 0; i < a.given; i++ {
		written = append(written, d.params[i])
		first = append(first, a.bound[i])
	}
	for i, arg := range a.bound {
		if before := len(c.diags); i >= a.given && c.opaqueArg(a.blame[i], arg, d, i, true) {
			if len(c.diags) > before {
				c.saysWorkedOut(before, a, d, i)
			}
			valid = false
			continue
		}
		declared := T.ParamConstraint(d.params[i])
		if declared == types.Invalid {
			continue
		}
		if i < a.given && !T.Mentions(T.Subst(declared, written, first)) {
			// Checked where the list was read.
			continue
		}
		constraint := T.Subst(declared, d.params, a.bound)
		c.complete(arg)
		if T.NumIMethods(constraint) > 0 {
			c.flaw(arg, constraint)
		}
		if u := T.Satisfies(arg, constraint); u.Kind != types.Met {
			before := len(c.diags)
			c.unsatisfied(a.blame[i], arg, constraint, u, d, i)
			if len(c.diags) > before {
				c.saysWorkedOut(before, a, d, i)
			}
			valid = false
		}
	}
	return valid
}

// saysWorkedOut adds to the diagnostic at from, which refuses the type argument that was
// worked out for type parameter i, where that type comes from: the reader did not write
// it. For a constant without a type it says which type the constant is by itself, and
// offers the list to write.
func (c *checker) saysWorkedOut(from int, a inferCheck, d genericDecl, i int) {
	T := &c.info.Types
	param, name := c.typeName(d.params[i]), c.typeName(a.bound[i])
	is := "`" + param + "` is `" + name + "` in this call"
	if param == name {
		// Inside a function with type parameters, both may have one name.
		is = "in this call, the `" + param + "` of `" + d.name + "` is the `" + name + "` of the function that makes the call"
	}
	switch {
	case a.asked != "":
		// The function is not called where it is written: a type that is expected
		// of it said its type arguments.
		is = "`" + param + "` is `" + name + "` here"
		if param == name {
			is = "here, the `" + param + "` of `" + d.name + "` is the `" + name + "` of the function around it"
		}
		c.diags[from].Notes = append(c.diags[from].Notes, is+": "+a.asked)
		names, _ := c.typeParamNames(a.g)
		c.diags[from].Help = append(c.diags[from].Help, "where another `"+d.name+"` is meant, say which with its type arguments: `"+c.text(a.node)+"["+names+"]`")
	case a.consts[i]:
		c.diags[from].Notes = append(c.diags[from].Notes, is+": `"+c.text(a.blame[i])+"` is a constant without a type, and where no other argument says what `"+param+"` is, such a constant is the type it has by itself")
		other := types.CopyOf(a.bound)
		other[i] = types.Invalid
		if core := T.Core(d.params[i]); core != types.Invalid && !T.Mentions(core) {
			// The one type the constraint is made of, where the constant may be
			// of that type: a number with a point is no integer.
			had := a.bound[i]
			number := T.IsNumeric(had) && T.IsNumeric(core) && (T.IsFloat(core) || !T.IsFloat(had))
			if !number && !(T.IsString(had) && T.IsString(core)) && !(T.IsBoolean(had) && T.IsBoolean(core)) {
				return
			}
			other[i] = core
		}
		callee := c.text(c.bareCallee(a.node))
		help := "to call `" + d.name + "` with another type for `" + param + "`, write the type arguments: `" + callee + "[" + c.listWith(d, other, i) + "](...)`"
		if other[i] == types.Invalid {
			help += ", with a type for `" + param + "`"
		}
		c.diags[from].Help = append(c.diags[from].Help, help)
	case a.worked[i]:
		c.diags[from].Notes = append(c.diags[from].Notes, is+": cb worked it out from this argument")
	default:
		c.diags[from].Notes = append(c.diags[from].Notes, is+": cb worked it out from the arguments and the constraints of `"+d.name+"`")
	}
}

// checkInfersLater checks the worked out type arguments that were met too early.
func (c *checker) checkInfersLater() {
	for i := 0; i < len(c.infersLater); i++ {
		a := c.infersLater[i]
		c.from(a.node)
		c.checkInferred(a)
	}
	c.infersLater = []inferCheck{}
}

// listWith writes the list of type arguments that a call could be given, as far as
// type parameter last: the types that are known, and the names of the type parameters
// that are not.
func (c *checker) listWith(d genericDecl, bound []types.Type, last int) string {
	parts := []string{}
	lead := c.lead(d)
	for k, p := range d.params {
		if k > last {
			break
		}
		if k < lead {
			// A type parameter of the type of a method: no list writes it.
			continue
		}
		if bound[k] != types.Invalid {
			parts = append(parts, c.typeName(bound[k]))
		} else {
			parts = append(parts, c.typeName(p))
		}
	}
	return strings.Join(parts, ", ")
}

// saidByHeld reports whether a value of the type held would say the type parameters that a
// parameter p, of the type want, has in its type.
func (c *checker) saidByHeld(want types.Type, held types.Type, params []types.Type, bound []types.Type, p Object) bool {
	if c.info.Types.IsParam(want) {
		return false
	}
	said, fixed := types.CopyOf(bound), make([]bool, len(params))
	return c.info.Types.Unify(want, held, params, said, fixed, c.saysLoosely(p))
}

// notInferred reports a call whose arguments leave a type parameter open.
func (c *checker) notInferred(node int32, gfi int32, d genericDecl, bound []types.Type, missing []int, misfit []int, args []operand, said []int, given int, parts types.Type) {
	T := &c.info.Types
	n := c.tree.Node(node)
	g := c.info.Funcs[gfi]
	names := []string{}
	for _, k := range missing {
		names = append(names, "`"+c.typeName(d.params[k])+"`")
	}
	what := "the type argument " + names[0]
	if len(names) > 1 {
		what = "the type arguments " + strings.Join(names, ", ")
	}
	first := d.params[missing[0]]
	name := c.typeName(first)
	r := diag.Diagnostic{
		Code:    diag.NotInferred,
		Message: "cb cannot work out " + what + " of `" + g.Name + "` from this call",
		Primary: diag.Label{Span: c.span(n.A), Text: "no argument says what `" + name + "` is"},
		Related: []diag.Label{{Span: c.span(d.idents[missing[0]]), Text: "`" + name + "` is declared here"}},
		Notes:   []string{},
		Help:    []string{"write the type arguments in brackets: `" + c.text(c.bareCallee(n.A)) + "[" + c.listWith(d, bound, missing[len(missing)-1]) + "](...)`, with a type for " + pick(len(names) == 1, names[0], "each of "+strings.Join(names, ", "))},
	}
	if missing[len(missing)-1] < len(d.params)-1 {
		r.Help[0] += "; the type arguments after it are worked out from the arguments"
	}
	// Why nothing said it: no parameter has the type parameter in its type, or the
	// argument for the one that has is of another structure, or has no type.
	inParam := -1
	for i, p := range g.Params {
		if t := c.info.Objects[p].Type; t != types.Invalid && T.MentionsParam(t, first) && inParam < 0 {
			inParam = i
		}
	}
	switch {
	case inParam < 0:
		r.Primary.Text = "`" + name + "` is in the type of no parameter"
		r.Notes = append(r.Notes, "the type arguments of a call are worked out from its arguments, and no parameter of `"+g.Name+"` has `"+name+"` in its type; what the value of the call is used for is not looked at")
	default:
		p := c.info.Objects[g.Params[inParam]]
		ptype := c.typeName(p.Type)
		at := -1
		for _, i := range misfit {
			if min(i, len(g.Params)-1) == inParam && at < 0 {
				at = i
			}
		}
		// The argument that did not fit, which is one result of a call where the
		// results of that call are the arguments.
		have, where, lead := types.Invalid, int32(0), "of type"
		if at >= 0 && parts != types.Invalid && at < T.Count(parts) {
			have, where, lead = T.At(parts, at), args[0].node, "result "+strconv.Itoa(at+1)+" is of type"
		} else if at >= 0 && parts == types.Invalid && at < len(args) {
			have, where = args[at].typ, args[at].node
		}
		want := p.Type
		if T.Variadic(g.Sig) && at >= len(g.Params)-1 && n.Flag&syntax.FlagVariadic == 0 {
			want = T.Elem(want)
		}
		// What the argument says by itself, to tell an argument of another structure
		// from one that says another type than the call has already.
		alone, unfixed := nothingSaid(len(d.params))
		clash := -1
		if have != types.Invalid && T.Unify(want, have, d.params, alone, unfixed, c.saysLoosely(p)) {
			for k := range bound {
				if clash < 0 && bound[k] != types.Invalid && alone[k] != types.Invalid && alone[k] != bound[k] {
					clash = k
				}
			}
		}
		loosely, flags := types.CopyOf(bound), copyFlags(unfixed)
		switch {
		case clash >= 0:
			// The argument says another type for a type parameter that the call has
			// already: that is the mistake, and the type parameter which is left
			// open only follows from it.
			other := c.typeName(d.params[clash])
			from := "the list of type arguments says so"
			switch {
			case clash < c.lead(d) && c.tree.Node(c.strip(n.A)).Kind == syntax.NodeSelector:
				from = "`" + c.text(c.tree.Node(c.strip(n.A)).A) + "` is " + c.a(c.info.TypeOf[c.strip(c.tree.Node(c.strip(n.A)).A)])
			case clash < c.lead(d):
				from = "the value the method is called on says so"
			case clash >= given && said[clash] >= 0 && said[clash] < len(args) && parts == types.Invalid:
				from = "cb worked it out from `" + c.text(args[said[clash]].node) + "`"
			case clash >= given:
				from = "cb worked it out from the arguments before it"
			}
			// The types that are known stand in the type of the parameter, and the
			// others keep their names. A function parameter that was written without
			// `mutating` is named as written.
			so := types.CopyOf(bound)
			for k := range so {
				if so[k] == types.Invalid {
					so[k] = d.params[k]
				}
			}
			shown := want
			if T.IsMutating(shown) && c.markUnsaid(p.Ident) {
				shown = T.Promising(shown)
				ptype = c.typeName(T.Promising(p.Type))
			}
			asked := c.typeName(T.Subst(shown, d.params, so))
			r = diag.Diagnostic{
				Code:    diag.WrongType,
				Message: "`" + c.text(where) + "` is " + lead + " `" + c.typeName(have) + "`, but parameter `" + p.Name + "` of `" + g.Name + "` is `" + asked + "` in this call",
				Primary: diag.Label{Span: c.span(where), Text: "this says that `" + other + "` is `" + c.typeName(alone[clash]) + "`"},
				Related: []diag.Label{{Span: c.span(p.Ident), Text: "parameter `" + p.Name + "` is declared as `" + ptype + "`"}},
				Notes:   []string{"`" + other + "` is `" + c.typeName(bound[clash]) + "` in this call: " + from},
				Help:    []string{"make the argument agree with `" + c.typeName(bound[clash]) + "` for `" + other + "`, or change what says that `" + other + "` is `" + c.typeName(bound[clash]) + "`"},
			}
			if label, ok := c.declaredParam(d.params[clash]); ok {
				r.Related = append(r.Related, label)
			}
		case parts == types.Invalid && at >= 0 && at < len(args) && p.Mode == types.ModeInout && c.wraps(have) && !c.wraps(want) && args[at].mode != modeMapEntry && c.inside(have) != types.Invalid && c.saidByHeld(want, c.inside(have), d.params, bound, p):
			// The same for a place that is lent.
			lent := args[at]
			if lent.amp {
				lent.node, lent.amp = c.operandOf(where), false
			}
			if lent.amp != args[at].amp && c.sealed(lent.root, where) {
				c.frozen(where, lent.root, "`"+c.text(where)+"` lends `"+c.text(lent.node)+"` for writing")
			} else {
				c.lendsAbsent(lent, "`"+c.text(lent.node)+"` "+c.lost(have)+", but parameter `"+p.Name+"` of `"+g.Name+"` is `"+pick(want == p.Type, ptype, c.typeName(want))+"`", args[at].amp)
			}
			return
		case have != types.Invalid && p.Mode == types.ModeInout && T.Unify(p.Type, have, d.params, loosely, flags, true):
			// The argument would say it where a value is passed: `&` lends the
			// place, and nothing is converted on the way.
			amp := parts == types.Invalid && at < len(args) && args[at].amp
			r.Primary = diag.Label{Span: c.span(where), Text: pick(amp, "this lends a place of type `"+c.typeName(have)+"`, as the place it is", lead+" `"+c.typeName(have)+"`, and an `inout` parameter is lent a place as the place it is")}
			r.Related = append(r.Related, diag.Label{Span: c.span(p.Ident), Text: "parameter `" + p.Name + "` is declared as `" + pick(p.Whole, "inout var ", "inout ") + ptype + "`"})
			r.Notes = append(r.Notes, "`&` lends the place itself, and a place has one type: the function writes a `"+ptype+"` back into it. So for an `inout` parameter nothing is converted, and `"+c.typeName(have)+"` says what `"+name+"` is only where it is written as `"+ptype+"` is")
			r.Help = []string{"lend a variable whose type is written as `" + ptype + "` is; the type arguments in brackets would not change " + pick(amp, "what `"+c.text(where)+"` lends", "what is lent")}
		case parts == types.Invalid && at >= 0 && at < len(args) && c.cursorForRef(&r, args[at], p.Type):
			r.Related = append(r.Related, diag.Label{Span: c.span(p.Ident), Text: "parameter `" + p.Name + "` is declared as `" + ptype + "`"})
		case parts == types.Invalid && at >= 0 && at < len(args) && p.Mode != types.ModeInout && T.Under(have) == types.KindOptional && T.Under(want) != types.KindOptional && c.saidByHeld(want, T.Elem(T.Underlying(have)), d.params, bound, p):
			// What the optional holds would say it: that it may be absent is the mistake.
			c.mayBeAbsent(args[at], "`"+c.text(where)+"` "+c.lost(have)+", but parameter `"+p.Name+"` of `"+g.Name+"` is `"+pick(want == p.Type, ptype, c.typeName(want))+"`", false)
			return
		case have != types.Invalid:
			r.Primary = diag.Label{Span: c.span(where), Text: lead + " `" + c.typeName(have) + "`, which is not built as `" + c.typeName(want) + "` is"}
			r.Related = append(r.Related, diag.Label{Span: c.span(p.Ident), Text: "parameter `" + p.Name + "` is declared as `" + ptype + "`"})
			r.Notes = append(r.Notes, "an argument says what a type parameter is when its type has the structure of the parameter's type: `"+c.typeName(have)+"` has not that of `"+c.typeName(want)+"`, so it says nothing about `"+name+"`")
			// A value that is no optional, given for an optional parameter, says what a
			// type parameter is as the value the optional holds. A place that is lent
			// with `&` is never wrapped: it says it as the place it is, or not at all.
			lent := p.Mode == types.ModeInout
			wrapped := want
			if !lent && T.Under(want) == types.KindOptional && T.Under(have) != types.KindOptional && !T.IsParam(have) {
				wrapped = T.Elem(T.Underlying(want))
			}
			// The form may be the same, and the names what keeps the two apart: no
			// list of type arguments changes that.
			so := types.CopyOf(bound)
			formed := c.sameForm(wrapped, have, d.params, so, 0, marksStep)
			// An optional given for an optional of an optional says what it holds, and is
			// not taken as the value the outer optional holds, which it would be once
			// the type arguments are written. A place that is lent is wrapped by no
			// list of type arguments.
			outer := types.CopyOf(bound)
			held := !lent && !formed && T.Under(want) == types.KindOptional && T.Under(have) == types.KindOptional && T.Under(T.Elem(T.Underlying(want))) == types.KindOptional && c.sameForm(T.Elem(T.Underlying(want)), have, d.params, outer, 0, marksStep)
			// An optional of a type with a cleanup method is told apart from an
			// optional of an unnamed type as the two types are.
			kw, kh := wrapped, have
			if T.Kind(T.Underlying(wrapped)) == types.KindOptional && T.Kind(T.Underlying(have)) == types.KindOptional {
				kw, kh = T.Elem(T.Underlying(wrapped)), T.Elem(T.Underlying(have))
			}
			// What a value given for the optional is said to be, where it is wrapped.
			into := ""
			if wrapped != want {
				into = ". A value given for `" + c.typeName(want) + "` is the value the optional holds, so it has to be a `" + c.typeName(wrapped) + "` itself"
			}
			brackets := r.Help[0]
			switch {
			case held:
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, an optional, which says what it holds, `" + c.typeName(T.Elem(T.Underlying(have))) + "`, and that is not built as `" + c.typeName(T.Elem(T.Underlying(want))) + "` is"
				r.Notes = []string{"for a parameter of an optional type, an optional argument says what it holds, and is not taken as the value that the parameter's optional would hold: `" + c.typeName(have) + "` says `" + c.typeName(T.Elem(T.Underlying(have))) + "` for `" + c.typeName(T.Elem(T.Underlying(want))) + "`, and so says nothing about `" + name + "`"}
				// The argument, where it is one expression of the call and not one
				// result among several of the call that gives the arguments.
				arg, alone := operand{}, parts == types.Invalid && at < len(args)
				if alone {
					arg = args[at]
				}
				c.wrappedHelp(&r, n, d, outer, given, have, want, where, arg, alone)
			case T.HasCleanup(kw) && !T.IsDefined(kh) && T.Under(kw) == T.Kind(kh):
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, an unnamed type, which is no `" + c.typeName(wrapped) + "`"
				r.Notes = []string{"`" + c.typeName(kw) + "` has a cleanup method, which runs once for every value of the type, where the value dies. An unnamed type has no such method, so the two are told apart everywhere: a value of `" + c.typeName(have) + "` is no value of `" + c.typeName(wrapped) + "`, and says nothing about `" + name + "`" + into}
				c.formHelp(&r, p, d.params, wrapped, have, where, so, parts != types.Invalid, true)
			case formed && kh != have && T.HasCleanup(kh) && !T.IsDefined(kw) && T.Under(kh) == T.Kind(kw):
				// The cleanup method is on the side of the argument. One optional deep a
				// declared type says the type arguments through the unnamed type it is
				// declared as, a function type as `Ck` and any other, as a slice type
				// `Row`; one with a cleanup method does not: the two are told apart
				// there as they are at the top. The word `mutating` plays no part in
				// that, so a parameter that has it without having been written with it
				// is named as written, and the conversion goes to that type.
				shown := c.namedAsWritten(wrapped, p.Ident, have)
				if shown != wrapped {
					r.Related[len(r.Related)-1].Text = "parameter `" + p.Name + "` is declared as `" + c.typeName(shown) + "`"
				}
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, which holds a `" + c.typeName(kh) + "`, a type with a cleanup method, and is no `" + c.typeName(shown) + "`"
				r.Notes = []string{"`" + c.typeName(kh) + "` has a cleanup method, which runs once for every value of the type, where the value dies. `" + c.typeName(T.Elem(T.Underlying(shown))) + "` has the same form and no such method, so the two are told apart everywhere, one optional deep as well: a value of `" + c.typeName(have) + "` is no value of `" + c.typeName(shown) + "`, and says nothing about `" + name + "`"}
				c.formHelp(&r, p, d.params, shown, have, where, so, parts != types.Invalid, true)
			case formed && T.IsDefined(have) && !T.IsParam(have):
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, a type with a name of its own, which is no `" + c.typeName(wrapped) + "`"
				r.Notes = []string{"`" + c.typeName(have) + "` has the form of `" + c.typeName(wrapped) + "`, but the two are types with names of their own, and a value goes from one such type to another only where a conversion says so: a value of `" + c.typeName(have) + "` is no value of `" + c.typeName(wrapped) + "`, and says nothing about `" + name + "`"}
				c.formHelp(&r, p, d.params, wrapped, have, where, so, parts != types.Invalid, false)
			case formed && kw != wrapped && T.Under(kw) == types.KindFunc && T.IsDefined(kw) && T.IsDefined(kh) && !T.IsParam(kh):
				// Two function types with names of their own, one optional deep: the
				// step looks through one name, never through two. Where the two promise
				// the same, no conversion goes between the optionals either.
				known := T.Subst(wrapped, d.params, so)
				goes := "a value goes from one such optional to the other only where a conversion says so"
				if known == types.Invalid || T.Mentions(known) || !T.ConvertibleTo(have, known) {
					goes = "no value goes from an optional of one such type to an optional of the other, by an assignment or by a conversion"
				}
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, which holds a `" + c.typeName(kh) + "`, a type with a name of its own, and no `" + c.typeName(kw) + "`"
				r.Notes = []string{"one optional deep, an argument says what the type parameters are through the function it holds where at most one of the two function types has a name of its own. `" + c.typeName(kh) + "` and `" + c.typeName(kw) + "` both have one, and " + goes + ": `" + c.typeName(have) + "` is no `" + c.typeName(wrapped) + "`, and says nothing about `" + name + "`"}
				c.formHelp(&r, p, d.params, wrapped, have, where, so, parts != types.Invalid, false)
			case formed && T.IsParam(kh) && !T.IsParam(kw):
				// A type parameter of the function that makes the call is a type of
				// its own there, compared as itself, whatever form its constraint
				// gives its types; no step goes out of it, so no list of type
				// arguments makes the call either.
				held := pick(kh != have, "which holds a value of the type parameter `"+c.typeName(kh)+"`", "a type parameter of the function that makes this call")
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, " + held
				r.Notes = []string{"`" + c.typeName(kh) + "` is a type parameter of the function that makes this call, and an argument of its type is compared as the type it is: the form that its constraint gives its types, `" + c.typeName(T.Underlying(kh)) + "`, says nothing about `" + name + "`"}
				c.formHelp(&r, p, d.params, wrapped, have, where, so, parts != types.Invalid, false)
			case !formed && T.Under(have) == types.KindFunc && T.Under(wrapped) == types.KindFunc && T.Borrows(have) && !T.Borrows(wrapped) && c.sameForm(wrapped, have, d.params, types.CopyOf(bound), 0, marksAny):
				// The function lends what it returns, and its caller asks for a value.
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, which lends its result"
				r.Notes = []string{"parameter `" + p.Name + "` asks for a function whose result is a value of its own: what `" + d.name + "` gives the function is lent to it, and may be used by others once the function has returned"}
				r.Help = []string{"pass a function that returns a value which owns what it holds, so without a `from` after its result: `return clone(...)` makes one from a part of what it was lent"}
			case !formed && c.sameForm(wrapped, have, d.params, types.CopyOf(bound), 0, marksAny):
				// The form is the same but for what a function inside promises its
				// callers or asks of them: a step is taken one function at a time.
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, which holds functions that are not of the type `" + c.typeName(wrapped) + "` asks for"
				r.Notes = []string{"a function can stand where a function that asks its callers for more is asked for, such as a `mutating func`, one function at a time and one optional deep. What holds such functions keeps its type: `" + c.typeName(have) + "` is no `" + c.typeName(wrapped) + "` with a type in place of each type parameter, and says nothing about `" + name + "`"}
				r.Help = []string{"pass a value whose type is written as `" + c.typeName(wrapped) + "` is, with a type in place of each type parameter, and that is given each function as it is stored"}
				// Optionals convert where what they hold is only seen under the other
				// type: the conversion says the type arguments as it is written.
				loose := types.CopyOf(bound)
				c.sameForm(wrapped, have, d.params, loose, 0, marksAny)
				if known := T.Subst(wrapped, d.params, loose); known != types.Invalid && !T.Mentions(known) && T.Under(have) == types.KindOptional && T.ConvertibleTo(have, known) {
					r.Notes[0] += "; a conversion shows what an optional holds under the other type"
					c.formHelp(&r, p, d.params, wrapped, have, where, loose, parts != types.Invalid, false)
				}
			case formed:
				r.Primary.Text = lead + " `" + c.typeName(have) + "`, which has the form of `" + c.typeName(wrapped) + "` but not its names"
				r.Notes = []string{"an argument says what a type parameter is when its type is the parameter's type with a type in place of each type parameter. Inside a type, types are compared as they are written: a type with a name is neither the unnamed type it is declared as nor another type with a name. `" + c.typeName(have) + "` has the form of `" + c.typeName(wrapped) + "`, but says nothing about `" + name + "`"}
				c.formHelp(&r, p, d.params, wrapped, have, where, so, parts != types.Invalid, false)
			}
			if lent && len(r.Fixes) == 0 && len(r.Help) == 1 && r.Help[0] == brackets && (p.Whole || T.Under(want) != types.KindInterface) {
				// `&` lends the place as the type it has: a list of type arguments
				// changes nothing in that. A parameter of an interface type that is
				// `inout` without `var` is the one that keeps the brackets: there a
				// place is lent as an interface that its type implements, once the
				// type arguments say which interface that is.
				what := "what is lent"
				if at < len(args) && parts == types.Invalid && args[at].amp {
					what = "what `" + c.text(where) + "` lends"
				}
				r.Help = []string{"lend a variable whose type is written as `" + ptype + "` is, with a type in place of each type parameter; the type arguments in brackets would not change " + what}
			}
			if T.Under(want) == types.KindFunc && T.Under(have) == types.KindFunc {
				// A function that returns nothing, or several values, where one that
				// returns a value of the type parameter is asked for: no list of type
				// arguments makes it fit.
				asked, given := T.Results(T.Underlying(want)), T.Results(T.Underlying(have))
				if T.Count(asked) == 1 && T.At(asked, 0) == first && T.Count(given) != 1 && T.Count(T.Underlying(want)) == T.Count(T.Underlying(have)) {
					r.Help = []string{"pass a function that returns one value: one that returns " + pick(T.Count(given) == 0, "nothing", "several values") + " gives no one type for `" + name + "` to stand for"}
				}
			}
		case parts != types.Invalid:
			r.Notes = append(r.Notes, "the type arguments of a call are worked out from the types of its arguments; the results of `"+c.text(args[0].node)+"` do not say what `"+name+"` is")
		case inParam >= len(args):
			r.Notes = append(r.Notes, "the type arguments of a call are worked out from its arguments, and this call passes no argument for parameter `"+p.Name+"`, the only one that could say what `"+name+"` is")
		case args[inParam].mode != modeInvalid && args[inParam].typ == types.UntypedNull:
			r.Primary = diag.Label{Span: c.span(args[inParam].node), Text: "the null pointer has no type of its own"}
			r.Notes = append(r.Notes, "`"+c.text(args[inParam].node)+"` is a value of every raw pointer type, so it does not say which one parameter `"+p.Name+"` is")
		case inParam < len(args) && args[inParam].mode == modeNone:
			r.Primary = diag.Label{Span: c.span(args[inParam].node), Text: "`none` has no type of its own"}
			r.Notes = append(r.Notes, "`none` is the absent value of every optional type, so it does not say which one parameter `"+p.Name+"` is")
		case inParam < len(args) && args[inParam].mode != modeInvalid && T.IsUntyped(args[inParam].typ):
			r.Primary = diag.Label{Span: c.span(args[inParam].node), Text: "a constant without a type"}
			r.Notes = append(r.Notes, "a constant without a type says what a type parameter is only where the parameter is of that type itself, as in `x "+name+"`; parameter `"+p.Name+"` is `"+ptype+"`")
		default:
			r.Notes = append(r.Notes, "the type arguments of a call are worked out from the types of its arguments; the argument for parameter `"+p.Name+"`, of type `"+ptype+"`, does not say what `"+name+"` is")
		}
	}
	c.report(r)
}

// wrappedHelp offers the type arguments of a call written in brackets, where an optional
// argument of type have would be wrapped into the optional parameter of type want once
// they are written: outer holds the types that the argument says in that reading. The
// fix is offered where every type argument is known, the call writes no list of its
// own, the argument is then given for the parameter as a value is, and it can be given
// away where the wrap moves it; else the help names what to write. A place that cannot
// give its value away is told so where the help would name the brackets or a conversion
// for it, and is written into no call.
// arg is the argument where alone says that it is one expression of the call, and not
// one result of a call that gives several. The caller keeps the argument for an `inout`
// parameter away from here: no list of type arguments wraps a place that is lent.
func (c *checker) wrappedHelp(r *diag.Diagnostic, n syntax.Node, d genericDecl, outer []types.Type, given int, have types.Type, want types.Type, where int32, arg operand, alone bool) {
	T := &c.info.Types
	callee := c.bareCallee(n.A)
	all := true
	for k := range outer {
		all = all && outer[k] != types.Invalid
	}
	list := c.listWith(d, outer, len(d.params)-1)
	r.Help = []string{"write the type arguments in brackets, and the optional is given as the value that the parameter's optional holds: `" + c.text(callee) + "[" + list + "](...)`"}
	// The wrap moves the optional into the one that the parameter holds: a place
	// that cannot give its value away is refused there (E0701), with the brackets
	// and with a conversion around it alike.
	stuck := alone && !T.IsCopy(have) && (arg.mode == modeVar || arg.place) && !c.givesAway(arg)
	if stuck {
		r.Help = []string{"write the type arguments in brackets, `" + c.text(callee) + "[" + list + "](...)`, and pass an optional that can be given away: it is moved into the optional of the parameter, and `" + c.text(where) + "` cannot give its value away here"}
	}
	known := T.Subst(want, d.params, outer)
	if known == types.Invalid || T.Mentions(known) {
		return
	}
	if c.way(typed(have), known).state != wayFound || c.unsaid(have, known) {
		// The optional is not given for what the parameter's optional holds by
		// itself: a conversion has to say so too.
		in := T.Elem(T.Underlying(known))
		// An argument written with `&` has a mistake of its own: the conversion is
		// shown around the place, and not around a borrow.
		shown := c.text(where)
		if alone && arg.amp {
			shown = c.text(c.operandOf(where))
		}
		switch {
		case !T.ConvertibleTo(have, in) || c.notWritten(have, in):
			r.Help = []string{"write the type arguments in brackets, `" + c.text(callee) + "[" + list + "](...)`, with a value that is given for `" + c.typeName(in) + "`: `" + c.typeName(have) + "` is not one"}
		case !alone:
			// One result of a call that gives several: there is no one expression
			// to write the conversion around.
			r.Help = []string{"store the values of the call in variables, write the type arguments in brackets, `" + c.text(callee) + "[" + list + "](...)`, and convert the one that is `" + c.typeName(have) + "` to the type that the parameter's optional holds: `" + c.convName(in) + "(...)`"}
		case stuck:
			r.Help = []string{"write the type arguments in brackets, `" + c.text(callee) + "[" + list + "](...)`, and pass an optional that can be given away, converted to the type that the parameter's optional holds, `" + c.convName(in) + "(...)`: it is moved into the optional of the parameter, and `" + c.text(where) + "` cannot give its value away here"}
		case c.tree.ListLen(n.B) != 1:
			// The call has other arguments, which stay as they are.
			r.Help = []string{"write the type arguments in brackets, `" + c.text(callee) + "[" + list + "](...)`, and convert the optional to the type that the parameter's optional holds, since `" + c.typeName(have) + "` is not given for `" + c.typeName(in) + "` by itself: `" + c.convName(in) + "(" + shown + ")`"}
		default:
			r.Help = []string{"write the type arguments in brackets, and convert the optional to the type that the parameter's optional holds, since `" + c.typeName(have) + "` is not given for `" + c.typeName(in) + "` by itself: `" + c.text(callee) + "[" + list + "](" + c.convName(in) + "(" + shown + "))`"}
		}
		return
	}
	if stuck || !all || given > 0 || c.lead(d) > 0 {
		return
	}
	label := "write the type arguments in brackets, and the optional is given as the value that the parameter's optional holds"
	if alone && !T.IsCopy(have) && (arg.mode == modeVar || arg.place) && !arg.amp {
		// A wrap takes the value over, as an assignment does. An argument written
		// with `&` has a mistake of its own, which says what becomes of it.
		label += ": `" + c.text(where) + "` is moved into it"
	}
	r.Help = []string{}
	r.Fixes = []diag.Fix{{Span: c.span(callee), Replacement: c.tree.Text(callee) + "[" + list + "]", Text: label}}
}

// What sameForm asks of the words a function type carries.
const (
	marksExact = iota
	marksStep
	marksAny
)

// sameForm reports whether the type of a parameter, want, and the type of an argument,
// have, are of one form when every name in them is looked through. A type parameter of
// params in want stands for the first type it meets, which bound then holds, and for
// any type of that form after it. Unify compares a type inside another as it is
// written, so an argument whose type is alike may still say nothing. marks says what
// is asked of the words a function type carries: marksStep lets a step from have to
// want be taken at the top and one optional deep, marksExact asks for the same words,
// and marksAny looks through them.
func (c *checker) sameForm(want types.Type, have types.Type, params []types.Type, bound []types.Type, depth int, marks int) bool {
	T := &c.info.Types
	if want == types.Invalid || have == types.Invalid || depth > 8 {
		return false
	}
	below := marksExact
	if marks == marksAny {
		below = marksAny
	}
	for k, p := range params {
		if p != want || k >= len(bound) {
			continue
		}
		if bound[k] == types.Invalid {
			bound[k] = have
			return true
		}
		return c.sameForm(bound[k], have, []types.Type{}, []types.Type{}, depth+1, below)
	}
	if want == have {
		return true
	}
	a, b := T.Underlying(want), T.Underlying(have)
	if a == b && !T.Mentions(a) {
		return true
	}
	if T.Kind(a) != T.Kind(b) {
		return false
	}
	switch T.Kind(a) {
	case types.KindOptional:
		// A step goes one optional deep, as Widens says.
		inner := marks
		if depth > 0 && marks == marksStep {
			inner = marksExact
		}
		return c.sameForm(T.Elem(a), T.Elem(b), params, bound, depth+1, inner)
	case types.KindChan:
		return T.ChanDir(a) == T.ChanDir(b) && c.sameForm(T.Elem(a), T.Elem(b), params, bound, depth+1, below)
	case types.KindSlice, types.KindPointer, types.KindShared:
		return c.sameForm(T.Elem(a), T.Elem(b), params, bound, depth+1, below)
	case types.KindArray:
		return T.Len(a) == T.Len(b) && c.sameForm(T.Elem(a), T.Elem(b), params, bound, depth+1, below)
	case types.KindMap:
		return c.sameForm(T.Key(a), T.Key(b), params, bound, depth+1, below) && c.sameForm(T.Elem(a), T.Elem(b), params, bound, depth+1, below)
	case types.KindTuple:
		if T.Count(a) != T.Count(b) {
			return false
		}
		for i := 0; i < T.Count(a); i++ {
			if !c.sameForm(T.At(a, i), T.At(b, i), params, bound, depth+1, below) {
				return false
			}
		}
		return true
	case types.KindFunc:
		if T.Count(a) != T.Count(b) || T.Variadic(a) != T.Variadic(b) {
			return false
		}
		// What a function promises its callers is part of its form, as it is of its
		// type: only where a step is taken may the two differ in it, the way the step
		// allows.
		if marks != marksAny && !c.sameMarks(a, b, marks == marksStep) {
			return false
		}
		for i := 0; i < T.Count(a); i++ {
			if T.ParamMode(a, i) != T.ParamMode(b, i) || !c.sameForm(T.At(a, i), T.At(b, i), params, bound, depth+1, below) {
				return false
			}
		}
		return c.sameForm(T.Results(a), T.Results(b), params, bound, depth+1, below)
	}
	return false
}

// sameMarks reports whether two function types, want asked for and have given, say the
// same of `mutating` and `once`, of a result that borrows and of each parameter that is `inout
// var` or only read. With step, want may ask its callers for more than have, as Widens
// allows.
func (c *checker) sameMarks(want types.Type, have types.Type, step bool) bool {
	T := &c.info.Types
	if T.IsMutating(want) != T.IsMutating(have) && !(step && T.IsMutating(want)) || T.IsOnce(want) != T.IsOnce(have) && !(step && T.IsOnce(want)) {
		return false
	}
	if !T.SameSources(want, have) || T.Count(want) != T.Count(have) {
		return false
	}
	for i := 0; i < T.Count(want); i++ {
		if T.ParamWhole(want, i) != T.ParamWhole(have, i) && !(step && T.ParamWhole(want, i)) {
			return false
		}
		if T.ParamReads(want, i) != T.ParamReads(have, i) && !(step && T.ParamReads(have, i)) {
			return false
		}
	}
	return true
}

// formHelp says what to pass for parameter p, of type want, where an argument of type
// have is of its form but not of its type: a conversion to the type that bound makes
// of want, where one is written in this package, or a value made as that type.
// params are the type parameters of the function. many says that the argument is one
// result of a call, which is converted only once it is stored. cleanup says that a
// cleanup method keeps the two types apart.
func (c *checker) formHelp(r *diag.Diagnostic, p Object, params []types.Type, want types.Type, have types.Type, where int32, bound []types.Type, many bool, cleanup bool) {
	T := &c.info.Types
	lent := p.Mode == types.ModeInout
	what := "the value"
	if T.Under(have) == types.KindFunc {
		what = "the function"
	}
	known := T.Subst(want, params, bound)
	if known != types.Invalid && !T.Mentions(known) && T.ConvertibleTo(have, known) {
		pkg, _ := c.keptBy(have, known)
		found, told := c.toldByName(have, known)
		inner := c.operandOf(where)
		switch {
		case told:
			r.Notes = append(r.Notes, c.toldNote(found))
			r.Help = c.madeInstead(found, have, known, 0)
		case pkg >= 0:
			r.Help = []string{"use what package `" + c.info.Packages[pkg].Path + "` exports to make " + c.a(known)}
		case lent && c.isBorrow(where) && !T.IsCopy(have) && T.Relabels(have, known) && len(c.cleanupsBetween(have, known)) == 0:
			// The conversion under `&` lends the place itself, and says the type arguments.
			r.Help = []string{}
			c.lentConverted(r, where, inner, have, known, p.Whole, true)
		case lent && c.tree.Node(c.strip(inner)).Kind == syntax.NodeIdent:
			name := c.spare("lent", "given")
			r.Help = []string{"declare a variable of type `" + c.typeName(known) + "` that is given " + what + " by a conversion, and lend that: `" + name + " := " + c.convName(known) + "(" + c.text(inner) + ")`, then `&" + name + "`"}
		case lent:
			r.Help = []string{"declare a variable of type `" + c.typeName(known) + "` that is given " + what + " by a conversion, and lend that"}
		case many:
			r.Help = []string{"store the values of the call in variables, and convert the one that is `" + c.typeName(have) + "`: `" + c.convName(known) + "(...)`"}
		default:
			r.Help = []string{}
			r.Fixes = []diag.Fix{{Span: c.span(where), Replacement: c.convName(known) + "(" + c.tree.Text(where) + ")", Text: "write the conversion"}}
		}
		return
	}
	switch {
	case lent && cleanup:
		r.Help = []string{"lend a variable whose type is written as `" + c.typeName(want) + "` is, with a type in place of each type parameter, and that holds a value made as one by the package of the type"}
	case lent:
		r.Help = []string{"lend a variable whose type is written as `" + c.typeName(want) + "` is, with a type in place of each type parameter"}
	case cleanup && (T.Under(want) == types.KindStruct || T.Under(want) == types.KindArray || T.Under(want) == types.KindSlice || T.Under(want) == types.KindMap):
		r.Help = []string{"pass a value that is made as a `" + c.typeName(want) + "`: a literal of the type, or what a function of its package returns"}
	case cleanup:
		r.Help = []string{"pass a value that is made as a `" + c.typeName(want) + "` by the package of the type"}
	default:
		r.Help = []string{"pass a value whose type is written as `" + c.typeName(want) + "` is, with a type in place of each type parameter"}
	}
}

// bareCallee returns the name of a function as a call writes it, without a list of
// type arguments that the call wrote in part.
func (c *checker) bareCallee(node int32) int32 {
	node = c.strip(node)
	if k := c.tree.Node(node).Kind; (k == syntax.NodeIndex || k == syntax.NodeInstance) && c.hasPartial(node) {
		return c.tree.Node(node).A
	}
	return node
}

// hasPartial reports whether a node is a function with type parameters and the first
// ones of its type arguments, as a call may write it.
func (c *checker) hasPartial(node int32) bool {
	_, ok := c.partial[node]
	return ok
}

// notBuiltAsConstraint reports a call where the type that the arguments give a type
// parameter is not built as the constraint of the parameter says, as a slice type
// would be for `S ~[]E`.
func (c *checker) notBuiltAsConstraint(node int32, d genericDecl, k int, bound []types.Type, said []int, args []operand, given int, byConst []bool) {
	T := &c.info.Types
	n := c.tree.Node(node)
	at := n.A
	if said[k] >= 0 && said[k] < len(args) {
		at = args[said[k]].node
	}
	declared := T.ParamConstraint(d.params[k])
	name, param := c.typeName(bound[k]), c.typeName(d.params[k])
	r := diag.Diagnostic{
		Code:    diag.UnsatisfiedConstraint,
		Message: "`" + name + "` does not satisfy `" + c.constraintName(declared) + "`",
		Primary: diag.Label{Span: c.span(at), Text: "`" + name + "` is not built as `" + c.typeName(T.Core(d.params[k])) + "` is"},
		Related: []diag.Label{{Span: c.span(d.idents[k]), Text: "`" + param + "` is declared here, with the constraint `" + c.constraintName(declared) + "`"}},
		Notes:   []string{},
	}
	// A type that is built as the constraint says, with another type for a part
	// than the call has for it already.
	alone, unfixed := nothingSaid(len(d.params))
	if core := T.Core(d.params[k]); core != types.Invalid && T.Unify(core, T.Underlying(bound[k]), d.params, alone, unfixed, false) {
		for j := range bound {
			if bound[j] == types.Invalid || alone[j] == types.Invalid || alone[j] == bound[j] {
				continue
			}
			other := c.typeName(d.params[j])
			r.Primary.Text = "`" + name + "` is built as `" + c.typeName(core) + "` is with `" + c.typeName(alone[j]) + "` for `" + other + "`, and `" + other + "` is `" + c.typeName(bound[j]) + "` in this call"
			from := "the list of type arguments says that `" + other + "` is `" + c.typeName(bound[j]) + "`"
			if j >= given && said[j] >= 0 && said[j] < len(args) {
				from = "cb worked out that `" + other + "` is `" + c.typeName(bound[j]) + "` from `" + c.text(args[said[j]].node) + "`"
			} else if j >= given {
				from = "cb worked out that `" + other + "` is `" + c.typeName(bound[j]) + "` from the arguments"
			}
			r.Notes = append(r.Notes, from)
			break
		}
	}
	// Where the type comes from, unless the program wrote it in the list.
	switch {
	case k < given:
	case byConst[k]:
		r.Notes = append(r.Notes, "`"+param+"` is `"+name+"` in this call: `"+c.text(at)+"` is a constant without a type, and where no other argument says what `"+param+"` is, such a constant is the type it has by itself")
	case said[k] >= 0 && said[k] < len(args):
		r.Notes = append(r.Notes, "`"+param+"` is `"+name+"` in this call: cb worked it out from this argument")
	default:
		r.Notes = append(r.Notes, "`"+param+"` is `"+name+"` in this call: cb worked it out from the arguments and the constraints of `"+d.name+"`")
	}
	c.report(r)
}

// workedOutFrom adds, to what was reported when argument i was passed, where the type
// of its parameter comes from: a type parameter that another argument decided. The
// message names the instance, and without this nothing says why it is that one. had is
// the type the argument had before it was passed, or Invalid.
func (c *checker) workedOutFrom(from int, node int32, template int32, worked inference, i int, had types.Type, args []operand) {
	T := &c.info.Types
	g := c.info.Funcs[template]
	d := c.gdecls[g.generic-1]
	if len(g.Params) == 0 {
		return
	}
	declared := c.info.Objects[g.Params[min(i, len(g.Params)-1)]].Type
	if declared == types.Invalid {
		return
	}
	if T.Variadic(g.Sig) && i >= len(g.Params)-1 && c.tree.Node(node).Flag&syntax.FlagVariadic == 0 {
		declared = T.Elem(declared) // one of the values of a `...` parameter
	}
	for k, p := range d.params {
		by := worked.said[k]
		if by < 0 && k >= worked.given && T.MentionsParam(declared, p) {
			// No argument said it: a constraint did, from what the arguments said.
			c.diags[from].Notes = append(c.diags[from].Notes, "`"+c.typeName(p)+"` is `"+c.typeName(worked.bound[k])+"` in this call: cb worked it out from the constraints of `"+g.Name+"` and the arguments before this one")
			return
		}
		if by < 0 || by == i || by >= len(args) || !T.MentionsParam(declared, p) {
			continue
		}
		name := c.typeName(p)
		if name == c.typeName(worked.bound[k]) {
			continue // the type parameter of the caller has the same name: there is nothing to say
		}
		how := ", the first argument that says what `" + name + "` is"
		if worked.rebound[k] {
			how = ": a declared type is what the type parameter stands for, also where an argument before it has the unnamed type it is declared as"
		}
		c.diags[from].Notes = append(c.diags[from].Notes, "`"+name+"` is `"+c.typeName(worked.bound[k])+"` in this call: cb worked it out from `"+c.text(args[by].node)+"`"+how)
		// What this argument would have made of it, where it says anything.
		other := types.CopyOf(worked.bound)
		other[k] = types.Invalid
		switch {
		case had == types.Invalid || had == types.UntypedNull:
		case T.IsUntyped(had):
			if declared == p {
				other[k] = T.Default(had)
			}
		default:
			_, unfixed := nothingSaid(len(d.params))
			if !T.Unify(declared, had, d.params, other, unfixed, true) {
				other[k] = types.Invalid
			}
		}
		if other[k] == types.Invalid || other[k] == worked.bound[k] {
			// The argument is wrong in another way: no other type for the type
			// parameter would let it through.
			return
		}
		// The argument that said what the type parameter is must go with the other
		// type as well: a literal that is a value of it. A value that has a type
		// has that type alone, and the two arguments then never agree.
		fits := false
		switch first := args[by]; c.tree.Node(c.strip(first.node)).Kind {
		case syntax.NodeInt, syntax.NodeRune:
			fits = T.IsNumeric(other[k])
		case syntax.NodeFloat:
			fits = T.IsFloat(other[k])
		case syntax.NodeString:
			fits = T.IsString(other[k])
		}
		if !fits {
			c.diags[from].Notes = append(c.diags[from].Notes, "`"+name+"` stands for one type in a call, and the two arguments say two")
			return
		}
		if constraint := T.ParamConstraint(p); constraint != types.Invalid {
			// A list that the constraint refuses is no way out.
			asked := T.Subst(constraint, d.params, other)
			if T.Mentions(asked) || T.Satisfies(other[k], asked).Kind != types.Met {
				return
			}
		}
		callee := c.text(c.bareCallee(c.tree.Node(node).A))
		c.diags[from].Help = append(c.diags[from].Help, "to call `"+g.Name+"` with another type for `"+name+"`, write the type arguments: `"+callee+"["+c.listWith(d, other, k)+"](...)`")
		return
	}
}

// saysLoosely reports whether the argument for the parameter p says what the type
// parameters stand for as a value does, with what an assignment allows. An argument
// that is lent with `&` is the place it is, and says it only as its type is written.
// A parameter of a function type that is lent a function to call it stores nothing in
// that place, and takes one whose type asks its callers for less or has the other name
// of its form: there the place says what a value would.
func (c *checker) saysLoosely(p Object) bool {
	return p.Mode != types.ModeInout || !p.Whole && c.info.Types.CalledUnder(p.Type)
}
