package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks the types that say a value may not be there: the optional `T?` and
// the result `T ! E`, with `none`, `or` and the test for presence `if v := x`.

// optional returns the type `T?`. node is where the program asks for it.
func (c *checker) optional(elem types.Type, node int32) types.Type {
	return c.info.Types.Optional(elem)
}

// result returns the type `T ! E`.
func (c *checker) result(value types.Type, err types.Type, node int32) types.Type {
	return c.info.Types.Result(value, err)
}

// wraps reports whether a type is an optional or a result: a value of it has to be
// handled before what it holds can be used.
func (c *checker) wraps(t types.Type) bool {
	k := c.info.Types.Under(t)
	return t != types.Invalid && (k == types.KindOptional || k == types.KindResult)
}

// inside returns the type of the one value an optional or a result holds, or the
// invalid type when a result holds no value or several.
func (c *checker) inside(t types.Type) types.Type {
	T := &c.info.Types
	if T.Under(t) == types.KindOptional {
		return T.Elem(t)
	}
	if value := T.Value(t); T.Kind(value) != types.KindTuple {
		return value
	}
	return types.Invalid
}

// holds says what a value of an optional or result type is: "a `User`, or nothing".
func (c *checker) holds(t types.Type) string {
	T := &c.info.Types
	if T.Under(t) == types.KindOptional {
		return c.a(T.Elem(t)) + ", or nothing"
	}
	value, err := T.Value(t), "an error of type `"+c.typeName(T.Err(t))+"`"
	switch {
	case T.Kind(value) != types.KindTuple:
		return c.a(value) + ", or " + err
	case T.Count(value) == 0:
		return "nothing, or " + err
	}
	return strconv.Itoa(T.Count(value)) + " values, or " + err
}

// typed returns an operand that stands for some value of a type.
func typed(t types.Type) operand {
	return operand{mode: modeValue, typ: t}
}

// ---- Implicit conversions

// The outcomes of looking for the way a value takes into a type.
const (
	wayNone      = 0 // the value does not fit
	wayFound     = 1
	wayAmbiguous = 2 // the value fits two alternatives of one type
)

// way is how a value comes to fit the type of the place it is stored in.
type way struct {
	state int
	// steps are the implicit conversions on the way, the innermost first. With no step
	// the value is assignable as it is.
	steps []Conv
	// leaf is the type an untyped value takes before the first step.
	leaf types.Type
	// first and second are two alternatives of the type in that the value fits both.
	first  types.Type
	second types.Type
	in     types.Type
	// twice is set when the value is an optional and the type is an optional
	// interface: the optional could be what the interface holds, or be unwrapped.
	twice bool
}

// way finds how the value of an operand fits a target type. A value that is assignable
// by Go's rule fits as it is. Beyond that, a `T` fits `T?`, `none` fits any optional, a
// `T` or an `E` fits `T ! E`, a member fits its union, and a value of a type that has
// the methods fits an interface; each of these is a step that lowering carries out.
// Nothing is recorded or reported here.
func (c *checker) way(x operand, target types.Type) way {
	T := &c.info.Types
	untyped := x.mode != modeNone && T.IsUntyped(x.typ)
	if x.mode != modeNone && !untyped && T.AssignableTo(x.typ, target) {
		return way{state: wayFound, leaf: target}
	}
	c.resolveNamed(target)
	if x.mode != modeNone && !untyped && T.IsParam(target) {
		// A value is assignable to a type parameter only when it has that type: no
		// step leads into one, also where every type of its set would take the value.
		return way{}
	}
	if x.mode != modeNone && !untyped && c.stepAlone(x.typ, target) {
		// A function that takes `inout` where one that takes `inout var` is asked for.
		return way{state: wayFound, leaf: x.typ, steps: []Conv{{Kind: ConvFunc, To: target}}}
	}
	if x.mode != modeNone && !untyped && T.Forgets(x.typ, target) {
		// A raw pointer that says what it points at, where `unsafe.Pointer` is asked for.
		return way{state: wayFound, leaf: x.typ, steps: []Conv{{Kind: ConvRaw, To: target}}}
	}
	if x.mode != modeNone && !untyped && T.Narrows(x.typ, target) {
		// A channel that sends and receives, where one that does one of the two is asked for.
		return way{state: wayFound, leaf: x.typ, steps: []Conv{{Kind: ConvChan, To: target}}}
	}
	switch T.Under(target) {
	case types.KindOptional:
		if x.mode == modeNone {
			return way{state: wayFound, steps: []Conv{{Kind: ConvNone, To: target}}}
		}
		w := c.way(x, T.Elem(target))
		if w.state == wayFound && !untyped && T.Under(x.typ) == types.KindOptional && len(w.steps) > 0 && w.steps[0].Kind == ConvInterface {
			// An optional on its way into an optional interface: the interface can hold
			// the optional itself, and would then be present also when the optional is
			// absent. The two readings differ, and the compiler does not pick.
			return way{state: wayAmbiguous, in: target, first: T.Elem(target), twice: true}
		}
		if w.state == wayFound {
			w.steps = append(w.steps, Conv{Kind: ConvSome, To: target})
		}
		return w
	case types.KindResult:
		value, err := T.Value(target), T.Err(target)
		we := c.way(x, err)
		if we.state == wayFound {
			we.steps = append(we.steps, Conv{Kind: ConvError, To: target})
		}
		if T.Kind(value) == types.KindTuple {
			// No value, or several: one expression can only be the error.
			return we
		}
		wv := c.way(x, value)
		if wv.state == wayFound {
			wv.steps = append(wv.steps, Conv{Kind: ConvValue, To: target})
		}
		switch {
		case wv.state == wayAmbiguous:
			return wv
		case we.state == wayAmbiguous:
			return we
		case wv.state == wayFound && we.state == wayFound:
			// A constant that only one of the two sides can hold goes to that side:
			// `1.5` is no `int`, so in an `int ! float64` it is the error. One that
			// neither can hold is taken as the value, where it is reported as such.
			if untyped && x.mode == modeConst && wv.leaf != types.Invalid && we.leaf != types.Invalid {
				asValue, asError := c.representable(x, wv.leaf), c.representable(x, we.leaf)
				if !asError {
					return wv
				}
				if !asValue {
					return we
				}
			}
			return way{state: wayAmbiguous, first: value, second: err, in: target}
		case wv.state == wayFound:
			return wv
		}
		return we
	case types.KindInterface:
		if !T.IsUnion(target) {
			// A value of any type that has the methods. A constant takes the type it
			// has by default: `var a any = 1` holds an `int`.
			if x.mode == modeNone {
				return way{}
			}
			leaf := x.typ
			if untyped {
				leaf = T.Default(x.typ)
			}
			if leaf == types.UntypedNull {
				// The null pointer of no type in particular is no value to hold.
				return way{}
			}
			if c.flaw(leaf, target).Kind != types.NoFlaw {
				return way{}
			}
			return way{state: wayFound, leaf: leaf, steps: []Conv{{Kind: ConvInterface, To: target}}}
		}
		if x.mode != modeNone && !untyped {
			if at := T.MemberIndex(target, x.typ); at >= 0 {
				return way{state: wayFound, leaf: x.typ, steps: []Conv{{Kind: ConvMember, To: target, Index: int32(at)}}}
			}
		}
		found := way{}
		for i := 0; i < T.NumMembers(target); i++ {
			member := T.Member(target, i)
			if T.MayCarryError(member) {
				// A result cannot be a member, and was reported where it is listed.
				continue
			}
			if untyped && c.enumOf(member) != types.Invalid {
				// A constant with no type never becomes a member of a closed enum through
				// a union: which enum is meant would hang on the values that the members
				// of each have, and a member added to one of them would change it. The
				// program names the member (specification, Enums; ruling of 2026-12-15).
				continue
			}
			w := c.way(x, member)
			if w.state == wayAmbiguous {
				return w
			}
			if w.state != wayFound {
				continue
			}
			if found.state == wayFound {
				// A constant that only one of the two members can hold is that member:
				// `1.5` is no `int`. A member that cannot hold it is no candidate.
				before, now := true, true
				if untyped && x.mode == modeConst {
					before, now = c.representable(x, found.leaf), c.representable(x, w.leaf)
				}
				if !now {
					continue
				}
				if before {
					return way{state: wayAmbiguous, first: found.first, second: member, in: target}
				}
			}
			found = w
			found.first = member
			found.steps = append(found.steps, Conv{Kind: ConvMember, To: target, Index: int32(i)})
		}
		return found
	}
	if untyped && c.fitsKind(x.typ, target) {
		return way{state: wayFound, leaf: target}
	}
	return way{}
}

// representable reports whether a constant fits a type, and says nothing when it does
// not.
func (c *checker) representable(x operand, target types.Type) bool {
	before := c.diags
	_, ok := c.represent(x.val, target, x.node)
	c.diags = before
	return ok
}

// fitsKind reports whether an untyped value is the kind of value a type holds: a number
// for a numeric type, and so on. Whether a constant also fits the range of the type is
// found when it is converted, where a value that is too large gets its own message.
func (c *checker) fitsKind(untyped types.Type, target types.Type) bool {
	T := &c.info.Types
	switch untyped {
	case types.UntypedBool:
		return T.IsBoolean(target)
	case types.UntypedString:
		return T.IsString(target)
	case types.UntypedNull:
		return T.IsRaw(target)
	}
	return T.IsNumeric(target) || c.isEnum(target)
}

// follow takes an operand along the way that was found for it: an untyped operand gets
// its type, and the steps are recorded for lowering. The operand comes back with the
// target type, or invalid when a constant did not fit or a window would be stored.
func (c *checker) follow(x *operand, w way, target types.Type) {
	T := &c.info.Types
	if x.mode != modeNone && T.IsUntyped(x.typ) {
		c.convertUntyped(x, w.leaf)
		if x.mode == modeInvalid {
			return
		}
	}
	if len(w.steps) == 0 {
		return
	}
	if x.mode != modeNone && c.anyView && T.HoldsBorrow(x.typ) && showsAny(w.steps) {
		c.viewRefused(c.span(x.node), x.typ, "an interface value cannot hold a view, and "+c.a(target)+" is asked for here", "an interface value can be kept anywhere, and for any time")
		x.mode = modeInvalid
		return
	}
	if x.mode != modeNone && c.storedAsInterface(c.span(x.node), x.typ, w.steps) {
		x.mode = modeInvalid
		return
	}
	if x.mode != modeNone && x.window && T.Under(x.typ) == types.KindSlice && !(c.lendsWindow && (shown(w.steps) || c.lendsWithin && within(w.steps)) && (!c.amongValues || c.lentAsWhole(*x))) {
		c.noWindow(*x, "stored in "+c.a(target))
		x.mode = modeInvalid
		return
	}
	node := x.node
	if x.mode == modeNone {
		// `none` has no value of its own to compute: the step replaces the name itself.
		node = c.strip(node)
	}
	c.info.Conv[node] = c.steps(w.steps, x.typ)
	*x = operand{mode: modeValue, typ: target, node: x.node}
}

// shown reports whether every step of a way is a conversion to an interface type: the
// value is seen as an interface value and nothing more. An argument that is lent for
// reading stays where it is on such a way, and the interface value holds its address,
// so a window can go that way: nothing is stored that could outlive it.
func shown(steps []Conv) bool {
	for _, s := range steps {
		if s.Kind != ConvInterface {
			return false
		}
	}
	return len(steps) > 0
}

// within reports whether a value is put into an optional and nothing more: a function may be
// seen under a type that asks its callers for more on the way.
func within(steps []Conv) bool {
	for i, s := range steps {
		if s.Kind != ConvFunc {
			return s.Kind == ConvSome && i == len(steps)-1
		}
	}
	return false
}

// showsAny reports whether one of the steps makes an interface value, which may be put in an
// optional or a result by the next.
func showsAny(steps []Conv) bool {
	for _, s := range steps {
		if s.Kind == ConvInterface {
			return true
		}
	}
	return false
}

// steps stores a chain of conversions and returns the index of its first step. from is
// the type of the value before the first step.
func (c *checker) steps(list []Conv, from types.Type) int32 {
	first := int32(len(c.info.Convs))
	for i, s := range list {
		s.Next = 0
		if i < len(list)-1 {
			s.Next = first + int32(i) + 1
		}
		if s.Kind == ConvInterface {
			c.stores(from)
		}
		from = s.To
		c.info.Convs = append(c.info.Convs, s)
	}
	return first
}

// ambiguous reports a value that fits two alternatives of the type it is stored in. A
// result type whose value and error cannot be told apart is reported where it is written,
// or where the type arguments that make it are.
func (c *checker) ambiguous(x operand, w way, context string) {
	T := &c.info.Types
	if in := T.Underlying(w.in); c.indistinct[in] || c.mixed(in) {
		return
	}
	text := c.tree.Text(x.node)
	first, second := c.typeName(w.first), c.typeName(w.second)
	d := diag.Diagnostic{
		Code:    diag.AmbiguousWrap,
		Message: "`" + c.text(x.node) + "` could be the value or the error of `" + c.typeName(w.in) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: "this fits `" + first + "` and `" + second + "`"},
		Notes:   []string{"a value is wrapped by itself only when one alternative can take it; here " + context + " could hold it in two ways, and the compiler does not guess"},
		Fixes: []diag.Fix{
			{Span: c.span(x.node), Replacement: first + "(" + text + ")", Text: "for the value, say so with a conversion"},
			{Span: c.span(x.node), Replacement: second + "(" + text + ")", Text: "for the error, convert to its type"},
		},
	}
	if w.twice {
		held := c.typeName(w.first)
		d = diag.Diagnostic{
			Code:    diag.AmbiguousWrap,
			Message: "`" + c.text(x.node) + "` is " + c.a(x.typ) + ", and it could be stored in " + c.a(w.in) + " in two ways",
			Primary: diag.Label{Span: c.span(x.node), Text: "an optional, on its way into an optional `" + held + "`"},
			Notes: []string{
				"the `" + held + "` could hold the optional itself, and would then be there also when `" + c.text(x.node) + "` is absent; or the optional could be unwrapped, and nothing stored when it is absent. The two differ, and the compiler does not guess",
			},
			Help:  []string{"to store nothing when `" + c.text(x.node) + "` is absent, test it first: `if v := " + c.text(x.node) + " { ... } else { ... }`, and store `v` in one block and `none` in the other"},
			Fixes: []diag.Fix{{Span: c.span(x.node), Replacement: held + "(" + text + ")", Text: "to store the optional itself, say so with a conversion"}},
		}
		c.report(d)
		return
	}
	if T.IsUnion(w.in) {
		d.Message = "`" + c.text(x.node) + "` could be more than one member of `" + c.typeName(w.in) + "`"
		d.Fixes = []diag.Fix{
			{Span: c.span(x.node), Replacement: first + "(" + text + ")", Text: "say which member is meant with a conversion"},
			{Span: c.span(x.node), Replacement: second + "(" + text + ")", Text: "or the other one"},
		}
	}
	// A conversion to a type with a cleanup method of another package is that
	// package's to write: no fix offers one.
	kept := []diag.Fix{}
	for i, t := range []types.Type{w.first, w.second} {
		pkg := c.elsewhere(t)
		if pkg < 0 {
			kept = append(kept, d.Fixes[i])
			continue
		}
		d.Notes = append(d.Notes, "`"+c.typeName(t)+"` has a cleanup method, so only package `"+c.info.Packages[pkg].Path+"` converts a value to it: here the conversion is not a way to say which is meant")
		d.Help = append(d.Help, "for a `"+c.typeName(t)+"`, use what package `"+c.info.Packages[pkg].Path+"` exports to make one")
	}
	if len(kept) == 1 {
		kept[0].Text = "say which is meant with a conversion"
		if T.IsUnion(w.in) {
			kept[0].Text = "say which member is meant with a conversion"
		}
	}
	d.Fixes = kept
	c.report(d)
}

// ambiguousCase reports a `case` whose comparison would wrap the value of the `switch`
// in a way that is not clear. The value is wrapped for that one case only, so the
// message stands on the case, and no conversion of the value is offered: it would
// change how every other case compares.
func (c *checker) ambiguousCase(tag operand, w way) {
	value := c.text(tag.node)
	d := diag.Diagnostic{
		Code:    diag.AmbiguousWrap,
		Message: "this `case` cannot be compared with `" + value + "`, which could be stored in " + c.a(w.in) + " in two ways",
		Primary: diag.Label{Span: c.span(c.caseNode), Text: "this is " + c.a(w.in)},
		Related: []diag.Label{{Span: c.span(tag.node), Text: "this is " + c.a(tag.typ) + ", and it is compared with each `case` using `==`"}},
		Notes:   []string{"for the comparison one side takes the type of the other; here `" + value + "` fits `" + c.typeName(w.first) + "` and `" + c.typeName(w.second) + "`, and the compiler does not guess"},
		Help:    []string{"compare the two with `==` before the `switch`, where a conversion says which is meant"},
	}
	if w.twice {
		held := c.typeName(w.first)
		d.Notes = []string{"the `" + held + "` could hold the optional itself, and would then be there also when `" + value + "` is absent; or the optional could be unwrapped. The two differ, and the compiler does not guess"}
		d.Help = []string{"compare the two with `==` before the `switch`, where a conversion says which is meant, as in `" + held + "(" + c.tree.Text(tag.node) + ") == " + c.tree.Text(c.caseNode) + "`"}
	}
	c.report(d)
}

// unwrapFirst reports two operands of a comparison that do not go together when one
// of them is an optional or a result whose value would go with the other side: the
// mistake is that it was not unwrapped. A result is never compared, so when one side
// is a result it is the one to handle, whatever the other side is. lead starts the
// message, as in "`==` needs a value on each side".
func (c *checker) unwrapFirst(left operand, right operand, lead string, comparison bool) bool {
	T := &c.info.Types
	sides := []operand{left, right}
	if T.Under(right.typ) == types.KindResult && T.Under(left.typ) != types.KindResult {
		sides = []operand{right, left}
	}
	for _, side := range sides {
		other := right
		if side.node == right.node {
			other = left
		}
		if !c.wraps(side.typ) || c.inside(side.typ) == types.Invalid {
			continue
		}
		held := typed(c.inside(side.typ))
		if c.wraps(other.typ) && c.inside(other.typ) != types.Invalid {
			other = typed(c.inside(other.typ))
		}
		if c.unifies(held, other, comparison) {
			c.mayBeAbsent(side, lead+", and `"+c.text(side.node)+"` "+c.lost(side.typ), true)
			return true
		}
	}
	return false
}

// noType reports `none` where nothing says which optional type is meant.
func (c *checker) noType(x operand) {
	c.report(diag.Diagnostic{
		Code:    diag.NoneWithoutType,
		Message: "`none` has no type here",
		Primary: diag.Label{Span: c.span(x.node), Text: "nothing says which optional type this is the absent value of"},
		Notes:   []string{"`none` takes its type from the place it is stored in: a variable, a parameter or a result of an optional type, written `T?`"},
		Help:    []string{"name the type, in a declaration such as `var x int? = none` or with a conversion such as `int?(none)`"},
	})
}

// noneNotOptional reports `none` stored in a place whose type is never absent.
func (c *checker) noneNotOptional(x operand, target types.Type, context string, decl int32) {
	d := diag.Diagnostic{
		Code:    diag.NoneWithoutType,
		Message: "`none` cannot be stored in " + context + ", which is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: c.a(target) + " is always there"},
		Notes:   []string{"`none` is the absent value of an optional type, written `T?`"},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
		if !c.partOfCb(decl) {
			may, but := c.absentForm(target)
			d.Help = []string{"if " + context + " may be absent, declare it as `" + may + "`" + but}
		}
	}
	if c.returning != 0 && c.returning == c.strip(x.node) && c.fn >= 0 {
		f := c.returnsAs(c.fn)
		if f.Waits != 0 && target == c.info.Error {
			return // `(row, error) from t`, which was reported: with `!`, nothing is returned here
		}
		if c.info.Source(f) != 0 && c.info.LendsWindow(f, c.nth, target) {
			if len(f.Results) > 1 {
				// None among several results lends a place or nothing.
				d.Help = []string{c.nothingToLend(c.fn)}
			} else {
				d.Help = append(d.Help, "or "+c.nothingToLend(c.fn))
			}
		}
	}
	c.report(d)
}

// origin adds to a diagnostic where the optional or result type of an expression comes
// from: the declaration of the variable, the function that was called, or the rule
// that makes the expression optional.
func (c *checker) origin(d *diag.Diagnostic, node int32, t types.Type) {
	inner := c.strip(node)
	n := c.tree.Node(inner)
	name := c.a(t)
	switch n.Kind {
	case syntax.NodeIdent:
		if obj := c.info.Ref[inner]; obj != 0 && c.info.Objects[obj].Ident != 0 {
			o := c.info.Objects[obj]
			if T := &c.info.Types; o.Type != t && T.Points(o.Type) {
				name = c.a(o.Type) // `p` in `p.Name()`, where it is `*p` that may be missing
			}
			d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here, as " + name})
		}
	case syntax.NodeCall:
		call := c.info.Calls[inner]
		switch {
		case call.Kind == CallFunc || call.Kind == CallMethod || call.Kind == CallInterface:
			if f := c.info.Funcs[call.Func]; f.Decl != 0 {
				d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(f.Decl).A), Text: f.shown() + " is declared to return `" + c.typeName(t) + "`"})
			}
		case call.Kind == CallBuiltin && call.Builtin == BuiltinDelete:
			d.Notes = append(d.Notes, "`delete` yields the entry it removed as an optional, because the key may be missing")
		case call.Kind == CallBuiltin && call.Builtin == BuiltinPop:
			d.Notes = append(d.Notes, "`pop` yields the element it took off as an optional, because the slice may be empty")
		case call.Kind == CallToEnum:
			d.Notes = append(d.Notes, "a conversion to a closed enum of a value that is known only when the program runs yields an optional, because the value may be that of no member")
		}
	case syntax.NodeIndex:
		if of := c.info.TypeOf[n.A]; of != types.Invalid && c.info.Types.Under(of) == types.KindMap {
			d.Notes = append(d.Notes, "reading a map yields an optional, because the key may be missing")
		}
	case syntax.NodeUnary:
		if n.Op == syntax.Arrow {
			d.Notes = append(d.Notes, "a receive yields an optional, because the channel may be closed, with nothing left in it")
		}
	case syntax.NodeTypeAssert:
		d.Notes = append(d.Notes, "a type assertion yields an optional, because the value may hold another type")
	}
}

// mayBeAbsent reports an optional or a result that is used as the value it may hold.
// headline is the first line. enclosed says that a fix has to put the expression in
// parentheses, because something is selected from it or it is indexed.
func (c *checker) mayBeAbsent(x operand, headline string, enclosed bool) {
	c.mayBeAbsentIn(x, headline, enclosed, false, []string{})
}

// mayBeAbsentIn is mayBeAbsent with what is known of where the value goes: taken says that
// it is taken over there, and more is added to the help, after what holds everywhere.
func (c *checker) mayBeAbsentIn(x operand, headline string, enclosed bool, taken bool, more []string) {
	if c.changedThrough(x) {
		c.changesAbsent(x, headline)
		return
	}
	text, written := c.absentText(x, c.text(x.node), true), c.absentText(x, c.tree.Text(x.node), true)
	d := c.absentValue(x, headline)
	failing := c.info.Types.Under(x.typ) == types.KindResult
	lent := c.lentOnward(x) // `f(&x.n)`, `y := &x.n` and `range &x.list`
	leaves := c.passesOn(x, lent)
	if held := c.borrowFirst(x, leaves, enclosed, taken); len(held) > 0 {
		said := len(held)
		held = append(held, more...)
		d.Help = held
		if u, ok := c.declaredFrom(x); ok && leaves && !taken && c.borrowsValue(u.value) && c.readOnlyCall(x) == "" {
			// A borrow of the optional: where every use needs the value, it is the
			// value that is borrowed (see fixAtDeclarations). A value that is taken over
			// has to leave its place, which a borrow does not let it do, and a function
			// that may not be called where it is may not be called through a borrow.
			u.held = said
			c.wantedAt(d.Primary.Span, u)
		} else if ok && lent && !leaves && c.orReturn(0, x, true) {
			u.moved = true // the error can be passed on where the variable is declared
			c.wantedAt(d.Primary.Span, u)
		}
		c.report(d)
		return
	}
	_, declared := c.declaredFrom(x) // the value can be asked for once, where the variable gets it
	turns := !lent && !c.info.Types.IsCopy(x.typ) && c.loopedPast(x.node)
	if turns {
		// What an `or` takes out in one turn of a loop is gone in the next.
		leaves, lent = leaves && declared, true
	}
	if leaves {
		fix := diag.Fix{Span: source.Span{Start: c.span(x.node).End, End: c.span(x.node).End}, Replacement: " or return", Text: "to leave the function when there is no value, write `or return`", Choice: true}
		if failing {
			fix.Text, fix.Choice = "to pass the error on to the caller, write `or return`", false
		}
		if enclosed {
			fix.Span = c.span(x.node)
			fix.Replacement = "(" + written + " or return)"
		} else if written != c.tree.Text(x.node) {
			fix.Span = c.span(x.node)
			fix.Replacement = written + " or return"
		}
		d.Fixes = []diag.Fix{fix}
		if u, ok := c.declaredFrom(x); ok {
			c.wantedAt(d.Primary.Span, u)
		}
	}
	if c.inside(x.typ) != types.Invalid {
		tested := c.absentText(x, c.text(x.node), false)
		if c.isBorrow(x.node) && c.tree.Node(c.strip(c.operandOf(x.node))).Kind == syntax.NodeCall {
			tested = c.text(c.operandOf(x.node)) // what a call returns is held by the test itself
		} else if lent && !c.inNoPlace(x) || enclosed && c.callLends(c.strip(x.node)) {
			tested = "&" + tested // the value where it is, and no copy of it
		}
		d.Help = []string{"`" + text + " or { ... }` gives a value to use in its place, and `if v := " + tested + pick(failing, " { ... } else { ... }` runs the first block", " { ... }` runs") + " only when the value is there"}
		if turns {
			d.Help = []string{"`if v := " + tested + pick(failing, " { ... } else { ... }` runs the first block", " { ... }` runs") + " only when the value is there, and borrows it where it is, in every turn of the loop: an `or` would take the value out of `" + c.text(x.node) + "` in the first one"}
		}
	} else {
		d.Help = []string{"`" + text + " or { ... }` handles the error where it happens"}
	}
	d.Help = append(d.Help, more...)
	c.report(d)
}

// sliceOfOptionals says how a slice of optionals is written, for a value whose type the program
// wrote as `[]T?`: that is one slice, or nothing, and may stand for `[](T?)`.
func (c *checker) sliceOfOptionals(x operand) []string {
	T := &c.info.Types
	if _, made := c.declaredFrom(x); made || c.tree.Node(c.strip(x.node)).Kind == syntax.NodeCall || T.Under(x.typ) != types.KindOptional {
		return []string{}
	}
	held := c.inside(x.typ)
	if held == types.Invalid || T.Kind(held) != types.KindSlice {
		return []string{}
	}
	return []string{"a slice of elements that may each be absent is written `" + c.typeName(T.Slice(T.Optional(T.Elem(held)))) + "`: `" + c.typeName(x.typ) + "` is one slice, or nothing"}
}

// loopedPast reports whether an expression stands in a loop that the variable it starts at is
// declared before: what the expression takes out of the variable is gone in the next turn.
func (c *checker) loopedPast(node int32) bool {
	root := c.rootOf(node)
	if root == 0 || c.info.Objects[root].Kind != ObjVar || c.info.Objects[root].Ident == 0 {
		return false
	}
	at, declared := c.span(node), c.span(c.info.Objects[root].Ident).Start
	for _, n := range c.tree.Nodes {
		if (n.Kind == syntax.NodeFor || n.Kind == syntax.NodeRange) && n.Span.Start > declared && n.Span.Start <= at.Start && n.Span.End >= at.End {
			return true
		}
	}
	return false
}

// absentValue is the part of the message on a value that may be missing which says what the
// value is, where it comes from, and the rule. headline is the first line.
func (c *checker) absentValue(x operand, headline string) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:    diag.MayBeAbsent,
		Message: headline,
		Primary: diag.Label{Span: c.span(x.node), Text: "this is " + c.a(x.typ) + ": " + c.holds(x.typ)},
	}
	if c.selectedThrough(x) {
		d.Primary.Text = "`" + c.absentText(x, c.text(x.node), false) + "` is " + c.a(x.typ) + ": " + c.holds(x.typ)
	}
	c.origin(&d, x.node, x.typ)
	if c.info.Types.Under(x.typ) == types.KindResult {
		d.Notes = append(d.Notes, "a result is handled before its value is used: the program says what happens when it holds an error")
	} else {
		d.Notes = append(d.Notes, "an optional is unwrapped before it is used: the program says what happens when there is no value")
	}
	return d
}

// absentText returns what may be missing as the program would write it, from the text of the
// expression, and with or set as it is written before an `or`. That is the expression, and
// with a `*` where a field or a method was selected through a pointer: in `p.Name()` for a `p`
// of the type `*(Dog?)` it is `*p` that may be missing, and `p` is always there.
func (c *checker) absentText(x operand, text string, or bool) string {
	switch {
	case c.selectedThrough(x):
		return pick(or, "(*"+text+")", "*"+text)
	case or:
		return c.beforeOr(x.node, text)
	}
	return text
}

// selectedThrough reports whether an operand is what the pointer, or the shared value, at its
// node leads to.
func (c *checker) selectedThrough(x operand) bool {
	T := &c.info.Types
	t := c.info.TypeOf[c.strip(x.node)]
	return t != types.Invalid && t != x.typ && T.Points(t) && T.Elem(T.Underlying(t)) == x.typ
}

// sharedAbove is sharedOn for an operand: the shared value that it is reached through, which
// is the one at its node where a field or a method was selected through that.
func (c *checker) sharedAbove(x operand) int32 {
	if at := c.strip(x.node); c.selectedThrough(x) && c.info.Types.IsShared(c.info.TypeOf[at]) {
		return at
	}
	return c.sharedOn(x.node)
}

// beforeOr returns an expression as it is written before an `or`, from its text. An `or`
// binds tighter than the prefix operators, but for the `<-` and the `&` that it handles, and
// tighter than all others: `(*p) or return`, and `&(*p) or return` for a borrow of the same.
// What follows an `or return` is the value that it returns, which it does not take, so that
// is put in parentheses as well. A borrow has none around it: `(&x) or return` borrows
// nothing.
func (c *checker) beforeOr(node int32, text string) string {
	n := c.tree.Node(node)
	for n.Kind == syntax.NodeParen && c.isBorrow(node) && strings.HasPrefix(text, "(") && strings.HasSuffix(text, ")") {
		node, text = n.A, strings.TrimSpace(text[1:len(text)-1])
		n = c.tree.Node(node)
	}
	switch {
	case n.Kind == syntax.NodeUnary && n.Op == syntax.And:
		of := c.tree.Node(n.A)
		if of.Kind == syntax.NodeUnary && of.Op == syntax.Mul || of.Kind == syntax.NodeOr && c.tree.Node(of.C).Kind == syntax.NodeReturn {
			return "&(" + text[1:] + ")"
		}
	case n.Kind == syntax.NodeOr && c.tree.Node(n.C).Kind == syntax.NodeReturn:
		return "(" + text + ")"
	case n.Kind == syntax.NodeUnary && n.Op != syntax.Arrow, n.Kind == syntax.NodeBinary:
		return "(" + text + ")"
	}
	return text
}

// boxes remembers what a call of `new` or of `shared` moves to the heap, where that is an
// optional or a result, for boxedAbsent.
func (c *checker) boxes(node int32, x operand) {
	if !c.wraps(x.typ) {
		return
	}
	if len(c.boxed) == 0 {
		c.boxed = map[int32]operand{}
	}
	c.boxed[node] = x
}

// boxedAbsent reports whether a value that does not fit its place is a call of `new` or of
// `shared` which was given an optional or a result, where the value inside would have made
// what the place asks for: `new(v)` for a `*T`, with `v` a `T ! E`. What is wrong is then
// `v`, which is used as the value that it may hold, and not the pointer.
func (c *checker) boxedAbsent(x operand, target types.Type) bool {
	T := &c.info.Types
	v, ok := c.boxed[c.strip(x.node)]
	if !ok || c.inside(v.typ) == types.Invalid {
		return false
	}
	switch x.typ {
	case T.Pointer(v.typ):
		return c.fits(T.Pointer(c.inside(v.typ)), target)
	case T.Shared(v.typ):
		return c.fits(T.Shared(c.inside(v.typ)), target)
	}
	return false // the call was checked before for other type arguments
}

// borrowsValue reports whether a variable is declared from `&place`, with no `or` for the
// place: `h := &g or return` says already what happens when there is no value, and takes no
// second `or`.
func (c *checker) borrowsValue(value int32) bool {
	return c.isBorrow(value) && c.tree.Node(c.strip(c.operandOf(value))).Kind != syntax.NodeOr
}

// borrowFirst returns the help for an optional that holds a value of a move type in a
// place which cannot give it away, as `t.next` for a `t` that the caller lent: `or`
// would take the value out of there, so the way is a borrow in a statement of its own, or
// `take` where the value is taken over. A result is one too where its error, or a value that is
// taken over, would have to leave the place. leaves says that `or return` may stand here, and
// enclosed and taken are as in mayBeAbsentIn. The answer is empty for every other value.
func (c *checker) borrowFirst(x operand, leaves bool, enclosed bool, taken bool) []string {
	T := &c.info.Types
	none := []string{}
	failing := T.Under(x.typ) == types.KindResult
	if !failing && T.Under(x.typ) != types.KindOptional || x.dropped || c.isBorrow(x.node) || c.inside(x.typ) == types.Invalid {
		return none
	}
	if T.IsCopy(x.typ) {
		if at := c.bottomOf(c.soughtIn(x.node)); at == c.strip(x.node) || !c.callLends(at) || !c.lentOnward(x) {
			return none
		}
		// `&s.At(0).at.n`: behind a call an `or` takes a copy, which nothing is borrowed from,
		// so the place is borrowed first, up to what may be missing.
		return c.borrowBefore(x, c.spare("v", "found"), c.absentText(x, c.text(c.strip(x.node)), false), "", "to use the value where it is, ", leaves, enclosed)
	}
	if failing && T.IsCopy(T.Err(x.typ)) && !(taken && !T.IsCopy(c.inside(x.typ))) {
		return none // the `or` looks at the value where it is, and copies the error
	}
	if n := c.tree.Node(c.strip(x.node)); n.Kind == syntax.NodeCall || n.Kind == syntax.NodeOr || n.Kind == syntax.NodeTypeAssert || n.Kind == syntax.NodeUnary && n.Op == syntax.Arrow {
		return none // a value of its own
	}
	if ok, _ := c.movable(x); ok && !(failing && c.lentOnward(x)) {
		return none
	}
	name, place, first := c.spare("v", "found"), c.absentText(x, c.text(x.node), false), ""
	if declared, part, ok := c.keptFirst(x); ok {
		place, first = part, "after `"+declared+"`, "
	}
	if failing && c.returning != 0 && c.returning == c.strip(x.node) && c.fn >= 0 && c.info.LendsAt(c.info.Funcs[c.fn], c.nth) {
		// The function lends what it returns, and takes nothing over.
		return []string{
			"to leave the function where there is no value, say so behind the place: `" + place + " or { panic(\"...\") }`",
			"or test for it first: `if " + name + " := &" + place + " { ... } else { ... }`, which returns `" + name + "` in the first block",
		}
	}
	if taken {
		if out := c.takeFirst(x, name, place, first, leaves); len(out) > 0 {
			return out
		}
		if out := c.ownFirst(x); len(out) > 0 {
			return out
		}
	}
	if help := c.readOnlyCall(x); help != "" {
		return []string{help}
	}
	if from, whole := c.mutatingFrom(x); whole {
		place = c.borrowedPlace(from)
	}
	return c.borrowBefore(x, name, place, first, "to use the value where it is, ", leaves, enclosed)
}

// borrowBefore returns the help that says how what an optional or a result holds is borrowed
// where it is, before the statement that is checked. why starts the help, and the other
// parameters are as in borrowFirst.
func (c *checker) borrowBefore(x operand, name string, place string, first string, why string, leaves bool, enclosed bool) []string {
	failing := c.info.Types.Under(x.typ) == types.KindResult
	// An error is not dropped without a word, so the test of a result has an `else`.
	test := "`if " + name + " := &" + place + pick(failing, " { ... } else { ... }`", " { ... }`")
	runs := pick(failing, "runs the first block", "runs") + " only when the value is there, and borrows it"
	leave := pick(failing, "passes the error on to the caller", "leaves the function when there is no value")
	if c.fn < 0 {
		return []string{"a package variable is given its value outside every function, where nothing can be borrowed first: work the value out in a function, which looks at it in " + test}
	}
	if !c.standsAlone(x.node) {
		return []string{why + first + "test for it in a statement of its own: " + test + " " + runs}
	}
	use := ""
	if enclosed {
		use = ", and `" + name + "` is used in its place"
	}
	out := []string{}
	if leaves && c.behindRaw(x.node) == 0 && !c.info.Objects[c.lentAt(c.bottomOf(c.soughtIn(x.node)))].rootless {
		// What a raw pointer leads to, and what a call lends of a value that no variable holds,
		// is borrowed for the block of a test, and no longer.
		held := place
		if strings.HasPrefix(place, "*") {
			held = "(" + place + ")" // `or` binds tighter
		}
		out = append(out, why+first+"borrow it before this statement: `"+name+" := &"+held+" or return` "+leave+use)
	}
	out = append(out, pick(len(out) > 0, "or ", why+first)+"write "+test+", which "+runs)
	return out
}

// changedThrough reports whether the program changes a value where it is through x, which may
// be missing, where no `or` at x would do: `x.n = 4`, `x[0]++`, `x.list = append(x.list, v)`,
// and a call of a method that changes its receiver, on x or on a part of it. What an `or`
// yields of a place is only read, or taken out of there. An `or` under an `&` lends the value
// where it is, so `f(&x.n)` counts only where nothing can be lent for writing. A value that a
// call made is in no place, and is changed in none; what a call lends may be written.
func (c *checker) changedThrough(x operand) bool {
	T := &c.info.Types
	use := c.strip(x.node)
	at := c.bottomOf(c.soughtIn(use))
	lent := c.callLends(at)
	// What a call lends is written behind the `or` at the use, where it lends to write.
	held := c.tree.Node(at).Kind == syntax.NodeIdent || lent && (at != use || !c.lendsToWrite(at))
	value := c.inside(x.typ)
	for c.wraps(value) {
		value = c.inside(value) // as in an `(int?)?`, where the next `or` is told next
	}
	if !held && (lent || x.mode == modeVar || x.mode == modeMapEntry || x.place) || value == types.Invalid || T.IsRaw(value) {
		return false
	}
	// Under an `&` as well, an `or return` takes a result whose error is moved out of its place,
	// and a part of what a call lends is not borrowed twice in one expression.
	moves := T.Under(x.typ) == types.KindResult && !T.IsCopy(T.Err(x.typ)) && !lent
	sealed := held && (lent || moves || len(c.onlyReadHelp(x)) > 0)
	for _, n := range c.tree.Nodes {
		switch {
		case n.Kind == syntax.NodeAssign && n.Op == syntax.Define:
			for i := 0; !held && i < c.tree.ListLen(n.B); i++ {
				if v := c.tree.ListAt(n.B, i); c.isBorrow(v) && c.writesTo(c.underAmp(v), use, value) {
					return true
				}
			}
		case n.Kind == syntax.NodeAssign, n.Kind == syntax.NodeRange && n.Op != syntax.Define:
			for i := 0; i < c.tree.ListLen(n.A); i++ {
				if c.writesTo(c.tree.ListAt(n.A, i), use, value) {
					return true
				}
			}
			if held && n.Kind == syntax.NodeAssign && c.tree.ListLen(n.A) == 1 && c.tree.ListLen(n.B) == 1 && c.growsAt(c.tree.ListAt(n.A, 0), c.tree.ListAt(n.B, 0), use) {
				return true
			}
		case n.Kind == syntax.NodeIncDec:
			if c.writesTo(n.A, use, value) {
				return true
			}
		case n.Kind == syntax.NodeCall:
			for i := 0; sealed && i < c.tree.ListLen(n.B); i++ {
				if arg := c.tree.ListAt(n.B, i); c.isBorrow(arg) && c.writesTo(c.underAmp(arg), use, value) {
					return true
				}
			}
		case n.Kind == syntax.NodeSelector && held && c.reaches(n.A, use):
			// A method that changes its receiver, called or taken as a value.
			t, _ := c.typeOfPart(n.A, use, value)
			if T.Points(t) {
				t = T.Elem(T.Underlying(t))
			}
			if t == types.Invalid {
				continue
			}
			sel := T.Lookup(t, c.tree.Name(n.B))
			if sel.Kind == types.MethodSel && sel.Method.Mode == types.ModeInout || sel.Kind == types.InterfaceSel && sel.Asked.Mode == types.ModeInout {
				return true
			}
		}
	}
	return false
}

// writesTo reports whether a write to a place changes what stands at use, which holds a value of
// the type t: the place is that, or a part of it, and no raw pointer lies between the two.
func (c *checker) writesTo(place int32, use int32, t types.Type) bool {
	if !c.reaches(place, use) {
		return false
	}
	_, raw := c.typeOfPart(place, use, t)
	return !raw
}

// underAmp returns the place that an `&` stands in front of: `x.n` for `&x.n`, and for
// `&x.n or { ... }`.
func (c *checker) underAmp(borrow int32) int32 {
	of := c.strip(c.operandOf(borrow))
	for c.tree.Node(of).Kind == syntax.NodeOr {
		of = c.strip(c.tree.Node(of).A)
	}
	return of
}

// lentOnward reports whether a part of the value that x may hold stands under an `&`, as in
// `f(&x.n)`, in `y := &x.n` and in `range &x.list`.
func (c *checker) lentOnward(x operand) bool {
	use := c.strip(x.node)
	for i, n := range c.tree.Nodes {
		if n.Kind != syntax.NodeUnary || n.Op != syntax.And || !c.isBorrow(int32(i)) {
			continue
		}
		if of := c.underAmp(int32(i)); of != use && c.reaches(of, use) {
			return true
		}
	}
	return false
}

// bottomOf returns the expression that a place is a part of: `p` for `p.items[i].name`.
func (c *checker) bottomOf(place int32) int32 {
	at := c.strip(place)
	for c.isPart(at) {
		at = c.strip(c.tree.Node(at).A)
	}
	return at
}

// soughtIn returns the place that a value is looked for in: what a type assertion looks into,
// `a` for `a.(T)` and for `a.(T).n`, and the place itself for every other.
func (c *checker) soughtIn(place int32) int32 {
	at := c.bottomOf(place)
	for c.tree.Node(at).Kind == syntax.NodeTypeAssert {
		place = c.strip(c.tree.Node(at).A)
		at = c.bottomOf(place)
	}
	return place
}

// callLends reports whether an expression is a call that lends its caller a place, or nothing.
func (c *checker) callLends(node int32) bool {
	call := c.info.Calls[node]
	if call.Kind != CallFunc && call.Kind != CallMethod && call.Kind != CallInterface && call.Kind != CallValue {
		return false
	}
	return c.info.LendsAt(c.info.Funcs[call.Func], 0)
}

// lendsToWrite reports whether what a call lends can be written through.
func (c *checker) lendsToWrite(call int32) bool {
	return c.info.Types.LendsToWrite(c.info.Funcs[c.info.Calls[call].Func].Sig, 0)
}

// passesOn reports whether `or return` may stand after x, which may be missing: the function
// returns something that takes what is missing, and the error of a result can leave the place
// that it is in. A copy of it can, and one of a move type where x can give it away, which a
// borrow never does. borrows says that x stands under an `&`.
func (c *checker) passesOn(x operand, borrows bool) bool {
	T := &c.info.Types
	if !c.orReturn(0, x, true) {
		return false
	}
	if T.Under(x.typ) != types.KindResult || T.IsCopy(T.Err(x.typ)) || c.callLends(c.strip(x.node)) {
		return true
	}
	if n := c.tree.Node(c.strip(x.node)); n.Kind == syntax.NodeCall || x.mode != modeVar && x.mode != modeMapEntry && !x.place {
		return true // a value of its own
	}
	ok, _ := c.movable(x)
	return ok && !borrows
}

// growsAt reports whether `to = append(to, ...)` grows a part of what stands at use: the `x`
// of `x.list = append(x.list, v)`.
func (c *checker) growsAt(to int32, value int32, use int32) bool {
	v := c.strip(value)
	if call := c.info.Calls[v]; call.Kind != CallBuiltin || call.Builtin != BuiltinAppend || c.tree.ListLen(c.tree.Node(v).B) == 0 {
		return false
	}
	first := c.tree.ListAt(c.tree.Node(v).B, 0)
	// A type assertion stands for no place of its own, and is written alike on both sides.
	return c.strip(first) != use && c.reaches(first, use) && (c.samePlace(to, first) || c.text(to) == c.text(first))
}

// isPart reports whether a place is reached through another: a field, an element, a window, or
// what a pointer owns.
func (c *checker) isPart(node int32) bool {
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeSelector || n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeSlice || n.Kind == syntax.NodeUnary && n.Op == syntax.Mul
}

// reaches reports whether a place is what stands at use, or is reached through it: `p`, `p.at`
// and `p.at[1]` for the `p` in the last of them.
func (c *checker) reaches(place int32, use int32) bool {
	at := c.strip(place)
	for at != use && c.isPart(at) {
		at = c.strip(c.tree.Node(at).A)
	}
	return at == use
}

// typeOfPart finds a part that is reached through what stands at use, where that has the type t:
// a field, an element, a window, or what a pointer owns.
//
// # Returns
//
// The type of the part, which is the invalid type for an entry of a map, that may be missing
// itself, and where there is no such part; and whether a raw pointer lies on the way.
func (c *checker) typeOfPart(place int32, use int32, t types.Type) (types.Type, bool) {
	T := &c.info.Types
	at := c.strip(place)
	if at == use {
		return t, false
	}
	n := c.tree.Node(at)
	of, raw := c.typeOfPart(n.A, use, t)
	for c.wraps(of) {
		of = c.inside(of) // told next
	}
	raw = raw || T.IsRaw(of)
	if T.Points(of) && n.Kind != syntax.NodeIndex && n.Kind != syntax.NodeSlice {
		of = T.Elem(T.Underlying(of))
		if n.Kind == syntax.NodeUnary {
			return of, raw
		}
	}
	switch {
	case of == types.Invalid:
	case n.Kind == syntax.NodeSelector:
		if sel := T.Lookup(of, c.tree.Name(n.B)); sel.Kind == types.FieldSel {
			return sel.Type, raw
		}
	case n.Kind == syntax.NodeIndex && (T.Under(of) == types.KindArray || T.Under(of) == types.KindSlice):
		return T.Elem(T.Underlying(of)), raw
	case n.Kind == syntax.NodeSlice && T.Under(of) == types.KindArray:
		return T.Slice(T.Elem(T.Underlying(of))), raw
	case n.Kind == syntax.NodeSlice:
		return of, raw
	}
	return types.Invalid, raw
}

// changesAbsent reports an optional or a result where the value that it may hold is changed in
// place, as in `x++` and `x.n = 4`. An `or` at the use would change nothing but what it
// yields, so the value is borrowed before the statement, or is there from the declaration of
// the variable on. more is added to the help.
func (c *checker) changesAbsent(x operand, headline string, more ...string) {
	d := c.absentValue(x, headline)
	d.Help = c.changeFirst(x, c.passesOn(x, true))
	if u, ok := c.declaredFrom(x); ok && c.orReturn(0, x, true) && len(c.onlyReadHelp(x)) == 0 {
		u.moved = true
		if c.borrowsValue(u.value) {
			u.held = len(d.Help)
		}
		c.wantedAt(d.Primary.Span, u)
	}
	d.Help = append(d.Help, more...)
	c.report(d)
}

// changeFirst returns the help for a value that is changed in place and may be missing: how it
// is borrowed first, or what keeps it from being changed at all. leaves says that `or return`
// may stand here.
func (c *checker) changeFirst(x operand, leaves bool) []string {
	text, name := c.absentText(x, c.text(c.strip(x.node)), false), c.spare("v", "found")
	if help := c.onlyReadHelp(x); len(help) > 0 {
		return help
	}
	if c.inNoPlace(x) {
		return []string{"store the value in a variable, and use that: `" + name + " := " + c.absentText(x, c.text(x.node), true) + " or " + pick(leaves, "return", "{ ... }") + "`"}
	}
	return c.borrowBefore(x, name, text, "", "to change the value where it is, ", leaves, true)
}

// inNoPlace reports whether a value that may be missing is one that the expression made, and
// that nothing holds: no variable, no call that lends a place, and nothing that a type
// assertion looks into.
func (c *checker) inNoPlace(x operand) bool {
	at := c.bottomOf(c.soughtIn(x.node))
	return x.mode != modeVar && x.mode != modeMapEntry && !x.place && !c.callLends(at) && c.tree.Node(at).Kind != syntax.NodeIdent
}

// onlyReadHelp returns the help for a value that may be missing, and that nothing is changed
// through where it is there: it is shared, or lies in what is only read. The answer is empty
// for every other value.
func (c *checker) onlyReadHelp(x operand) []string {
	T := &c.info.Types
	if by := c.sharedAbove(x); by != 0 {
		_, help := c.sharedNotes(by)
		return help
	}
	if t := c.inside(x.typ); T.IsShared(t) {
		return []string{"nothing changes what " + c.a(t) + " leads to, for it may have any number of owners: build a value that holds what is to be there, and store `shared(...)` of that in place of the one that is there now"}
	}
	from := c.soughtIn(x.node)
	if at := c.bottomOf(from); c.callLends(at) && !c.lendsToWrite(at) {
		d := diag.Diagnostic{}
		c.callReads(&d, at, 0)
		if len(d.Help) == 0 {
			d.Help = []string{"what `" + c.text(at) + "` returns is lent for reading"}
		}
		return d.Help
	}
	root := c.rootOf(from)
	if !c.sealed(root, from) {
		return []string{}
	}
	o := c.info.Objects[root]
	switch {
	case root != 0 && o.Param:
		return []string{"`" + o.Name + "` is only read here: " + c.modeHelp(root, types.ModeInout)}
	case root != 0:
		return []string{"`" + o.Name + "` is only read here, and so is what it holds"}
	}
	return []string{"`" + c.absentText(x, c.text(c.strip(x.node)), false) + "` is only read here, and so is what it holds"}
}

// goesLent reports whether a place that is lent for writing is an optional or a result, where
// a place of the type t is asked for and the value that it may hold is one.
func (c *checker) goesLent(x operand, t types.Type) bool {
	T := &c.info.Types
	if x.mode == modeInvalid || x.mode == modeMapEntry || !c.wraps(x.typ) || c.inside(x.typ) == types.Invalid || t == types.Invalid {
		return false
	}
	held := c.inside(x.typ)
	if held == t {
		return true
	}
	w := c.way(typed(held), t)
	return T.IsDynamic(t) && c.way(x, t).state != wayFound && w.state == wayFound && len(w.steps) == 1 && w.steps[0].Kind == ConvInterface
}

// lendsAbsent reports an optional or a result that is lent for writing where the value it may
// hold is asked for, as in `add(&x)`. An `or` under the `&` borrows the value where it is. x
// stands without the `&`, and amp says whether the program wrote one.
func (c *checker) lendsAbsent(x operand, headline string, amp bool) {
	d := c.absentValue(x, headline)
	failing := c.info.Types.Under(x.typ) == types.KindResult
	leaves := c.passesOn(x, true)
	text, written := c.text(c.strip(x.node)), c.beforeOr(x.node, c.tree.Text(x.node))
	name := c.spare("v", "found")
	d.Help = c.onlyReadHelp(x)
	switch {
	case len(d.Help) > 0:
	case c.inNoPlace(x):
		d.Help = []string{"store the value in a variable, and lend that: `" + name + " := " + c.beforeOr(x.node, c.text(x.node)) + " or " + pick(leaves, "return", "{ ... }") + "`, then `&" + name + "`"}
	case c.fn < 0:
		d.Help = c.borrowBefore(x, name, text, "", "", false, false)
	default:
		if leaves {
			end := c.span(x.node).End
			fix := diag.Fix{Span: source.Span{Start: end, End: end}, Replacement: " or return", Text: "to leave the function when there is no value, write `or return`", Choice: true}
			if failing {
				fix.Text, fix.Choice = "to pass the error on to the caller, write `or return`", false
			}
			if !amp {
				fix.Text += ", and `&` to lend the value"
				written = "&" + written
			}
			if written != c.tree.Text(x.node) {
				fix.Span = c.span(x.node)
				fix.Replacement = written + " or return"
			}
			d.Fixes = []diag.Fix{fix}
		}
		if u, ok := c.declaredFrom(x); ok && amp && c.orReturn(0, x, true) {
			u.moved = !leaves // the error of a move type is not passed on from under an `&`
			c.wantedAt(d.Primary.Span, u)
		}
		d.Help = []string{"to lend the value where it is there, borrow it first: `if " + name + " := &" + text + pick(failing, " { ... } else { ... }`", " { ... }`") + ", and pass `&" + name + "`"}
	}
	c.report(d)
}

// mutatingFrom returns, for a variable that borrows an optional `mutating func`, what it was
// declared from, and true: every call of the function is a write to the place that holds it,
// which is the place that was borrowed. It returns false for everything else.
func (c *checker) mutatingFrom(x operand) (int32, bool) {
	if !c.info.Types.IsMutating(c.inside(x.typ)) || c.fn < 0 || c.tree.Node(c.bare(x.node)).Kind != syntax.NodeIdent {
		return 0, false
	}
	root := c.rootOf(x.node)
	o := c.info.Objects[root]
	return o.From, root != 0 && o.Kind == ObjVar && o.Borrow && c.isBorrow(o.From)
}

// readOnlyCall returns the help of borrowFirst for an optional `mutating func` that is
// reached through a parameter which only reads: no call of it is allowed there, however the
// function is borrowed. It returns "" for every other value.
func (c *checker) readOnlyCall(x operand) string {
	T := &c.info.Types
	if !T.IsMutating(c.inside(x.typ)) || c.fn < 0 {
		return ""
	}
	root := c.rootOf(x.node)
	if from, whole := c.mutatingFrom(x); whole {
		root = c.rootOf(c.operandOf(from))
	}
	o := c.info.Objects[root]
	called := o.Param && o.Mode == types.ModeDefault && T.Under(c.inside(o.Type)) == types.KindFunc
	if !o.Param || called || !c.locked(root) {
		return ""
	}
	return "a call of the `" + c.typeName(c.inside(x.typ)) + "` may change what the function captured, and `" + o.Name + "` is only read here: " + c.modeHelp(root, types.ModeInout)
}

// takeFirst returns the help of borrowFirst for a value that is taken over where it goes:
// `take` moves it out of a place that may be changed, and leaves `none` there; a place
// that may not be gives a copy, where the type has one. name is what a borrow is called,
// and place and first are as in borrowFirst. The answer is empty where neither is a way.
func (c *checker) takeFirst(x operand, name string, place string, first string, leaves bool) []string {
	out := []string{}
	failing := c.info.Types.Under(x.typ) == types.KindResult
	made := c.rootOf(x.node) == 0 // a part of a value that is given a name first
	if failing {
		// `take` leaves `none`, which no result holds.
	} else if made && first != "" || !made && !c.sealed(c.rootOf(x.node), x.node) {
		out = append(out, "to give the value away, "+first+"take it out of where it is: `take(&"+place+") or "+pick(leaves, "return", "{ ... }")+"` yields the value and leaves `none` in its place")
	}
	if inside := c.inside(x.typ); inside != types.Invalid && c.cloneable(inside) && c.fn >= 0 {
		out = append(out, pick(len(out) > 0, "or give away a copy: ", "to give away a copy, "+first+"borrow the value: ")+"`if "+name+" := &"+place+pick(failing, " { ... } else { ... }` runs the first block", " { ... }` runs")+" only when the value is there, and `clone("+name+")` copies it")
	}
	return out
}

// ownFirst returns the help of borrowFirst for a value that is taken over where it goes,
// and that the function cannot give away, for it is only lent what holds the value: a
// parameter that is lent is declared `sink`, also where a variable borrows from it, and for
// anything else the help says whose the value is. The type of a function literal is mostly
// given by the place it goes to, so no other mode is offered for a parameter of one.
func (c *checker) ownFirst(x operand) []string {
	root := c.rootOf(x.node)
	o := c.info.Objects[root]
	if root == 0 || o.Kind != ObjVar || c.fn < 0 {
		return []string{}
	}
	if from := c.rootOf(c.madeFrom(root)); from != 0 && o.Borrow && !o.Param && c.givenPlace(o.Name) == 0 {
		root, o = from, c.info.Objects[from]
	}
	if o.Param && o.Mode == types.ModeDefault && o.Func >= 0 && !c.info.Funcs[o.Func].Lit && (!c.captured(root) || c.mayGive(root)) {
		return []string{c.modeHelp(root, types.ModeSink)}
	}
	_, from := c.movable(x)
	return []string{"the value stays where it is: it cannot be moved out of " + from}
}

// standsAlone reports whether an expression of the statement being checked can be borrowed
// in a statement that stands before that one. It cannot where it is looked at only after
// something else was found to hold, or once more for each turn of a loop, and where it
// names what the statement declares.
func (c *checker) standsAlone(node int32) bool {
	at := c.inStmt
	if at == 0 {
		return false
	}
	if found, always := c.alwaysRead(at, node); !found || !always {
		return false
	}
	for _, n := range c.tree.Nodes {
		if n.Kind == syntax.NodeIf && n.D == at {
			return false // an `else if`: nothing can stand before it
		}
	}
	return !c.namesOwn(node, c.span(at))
}

// alwaysRead finds an expression in a part of the tree.
//
// # Returns
//
// Whether it is there, and whether it is worked out once whenever that part is.
func (c *checker) alwaysRead(at int32, node int32) (bool, bool) {
	if at == node {
		return true, true
	}
	n := c.tree.Node(at)
	for _, child := range c.tree.Children(at) {
		found, always := c.alwaysRead(child, node)
		if !found {
			continue
		}
		switch n.Kind {
		case syntax.NodeBinary:
			always = always && (child == n.A || n.Op != syntax.LogicalAnd && n.Op != syntax.LogicalOr)
		case syntax.NodeOr:
			always = always && child == n.A
		case syntax.NodeFor:
			always = always && child == n.A
		case syntax.NodeCase, syntax.NodeCommCase, syntax.NodeFuncLit:
			always = false
		}
		return true, always
	}
	return false, false
}

// namesOwn reports whether an expression names a local variable that is declared inside a
// part of the program.
func (c *checker) namesOwn(node int32, within source.Span) bool {
	if c.tree.Node(node).Kind == syntax.NodeIdent {
		o := c.info.Objects[c.info.Ref[node]]
		if o.Kind == ObjVar && o.Func >= 0 && o.Ident != 0 {
			at := c.span(o.Ident)
			return within.Start <= at.Start && at.End <= within.End
		}
		return false
	}
	for _, child := range c.tree.Children(node) {
		if c.namesOwn(child, within) {
			return true
		}
	}
	return false
}

// mayMiss returns the help for an optional that is returned where the function promises
// a value: context is what the message calls the place it goes to.
func (c *checker) mayMiss(x operand, target types.Type, context string) []string {
	T := &c.info.Types
	if T.Under(x.typ) != types.KindOptional || !strings.HasPrefix(context, "the result of ") || c.fn < 0 || len(c.info.Funcs[c.fn].Results) != 1 {
		return []string{}
	}
	f := c.info.Funcs[c.fn]
	if f.Lit {
		return []string{} // its type is given by the place it goes to, as a rule
	}
	if ok, _ := c.movable(x); !ok && (x.mode == modeVar || x.place) && !T.IsCopy(x.typ) {
		return []string{} // what cannot be moved is not returned as an optional either
	}
	if f.Fails && T.Under(target) == types.KindResult {
		target = T.Elem(T.Underlying(target))
	}
	if c.way(typed(x.typ), T.Optional(target)).state != wayFound {
		return []string{}
	}
	// The parentheses of a result list are not those of a type, so a type that begins with
	// one is written in a list of its own, as every optional is before a `!`.
	declared := c.typeName(T.Optional(target))
	if f.Fails || strings.HasPrefix(declared, "(") {
		declared = "(" + declared + ")"
	}
	if f.Fails && f.Err != types.Invalid {
		declared += " ! " + c.typeName(f.Err)
	}
	out := []string{"to let the caller see that there may be no value, declare the result as `" + declared + "`"}
	if inner := c.strip(x.node); c.tree.Node(inner).Kind == syntax.NodeCall {
		out = append(out, "where the value is there unless the program is wrong, say so: `"+c.text(x.node)+" or { panic(\"...\") }`")
	}
	return out
}

// rangesAbsent reports a loop over an optional or a result. node is the loop. Where the
// value inside can be ranged over, it is unwrapped as everywhere; where it cannot, an `or`
// would lead nowhere, and the message says what the loop may be meant to do.
func (c *checker) rangesAbsent(node int32, x operand) {
	T := &c.info.Types
	n := c.tree.Node(node)
	over := n.B
	if c.isBorrow(over) {
		over = c.operandOf(over)
	}
	headline := "a loop cannot range over `" + c.text(over) + "`, which " + c.lost(x.typ)
	call := c.tree.Node(c.strip(n.B)).Kind == syntax.NodeCall
	one := c.tree.ListLen(n.A) == 1 && n.Op == syntax.Define
	elem := c.inside(x.typ)
	if c.holdsMany(elem) {
		more := c.sliceOfOptionals(x)
		if made := c.info.Calls[c.strip(n.B)]; call && one && made.Kind == CallBuiltin && made.Builtin == BuiltinPop {
			// What is popped can be ranged over itself: only the program knows which of
			// the two loops is meant.
			more = append(more, "to run the loop once for each value that is popped, write `for "+c.text(c.tree.ListAt(n.A, 0))+" := "+c.text(n.B)+" { ... }`")
		}
		c.mayBeAbsentIn(x, headline, false, false, more)
		return
	}
	d := c.absentValue(x, headline)
	if elem == types.Invalid {
		// A result with no value, or with several.
		d.Help = []string{"handle the error in a statement before the loop, and loop over a value that is there by then"}
		c.report(d)
		return
	}
	name := c.spare("v", "found")
	if count := c.tree.ListLen(n.A); count > 0 && n.Op == syntax.Define {
		if last := c.tree.ListAt(n.A, count-1); c.tree.Node(last).Kind == syntax.NodeIdent && c.tree.Name(last) != "_" {
			name = c.tree.Name(last)
		}
	}
	place, first := c.text(over), ""
	if (x.mode == modeVar || x.mode == modeMapEntry || x.place) && !T.IsCopy(x.typ) {
		if declared, part, ok := c.keptFirst(x); ok {
			place, first = part, "after `"+declared+"`, "
		}
		place = "&" + place
	}
	once := "to run the body once, where there is a value, " + first + "write `if " + name + " := " + place + " { ... }"
	if T.Under(x.typ) == types.KindResult {
		// Only an `else` block may let go of the error.
		once += " else { ... }`, whose `else` block sees the error as `err`"
	} else {
		once += "`"
	}
	switch each := call && T.Under(x.typ) == types.KindOptional && c.callChanges(c.strip(n.B)); {
	case each && one:
		// `for x := next(&s)` runs once for each value, until there is none.
		d.Fixes = []diag.Fix{{
			Span:        source.Span{Start: c.span(c.tree.ListAt(n.A, 0)).End, End: c.span(n.B).Start},
			Replacement: " := ",
			Text:        "without `range`, the loop makes the call for each turn, and ends when it yields no value",
		}}
		if made := c.info.Calls[c.strip(n.B)]; made.Kind == CallBuiltin && made.Builtin != BuiltinPop {
			// `take` and `delete` yield nothing the second time, unless the body puts
			// another value there.
			d.Help = []string{once}
		}
	case each:
		d.Help = []string{"to make the call for each turn, until it yields no value, write `for " + name + " := " + place + " { ... }`"}
	default:
		d.Notes = append(d.Notes, "a `range` loop goes over a number, a string, an array, a slice, a map, a channel or a function that has a `yield`, and "+pick(T.Under(elem) == types.KindParam, "what `"+c.typeName(elem)+"` stands for need be none of these", c.a(elem)+" is none of these"))
		d.Help = []string{once}
		if T.Under(x.typ) == types.KindResult && c.orReturn(0, x, true) {
			d.Help = append(d.Help, "to pass the error on to the caller, write `"+name+" := "+place+" or return` in place of the loop, and use `"+name+"` after it")
		}
	}
	c.report(d)
}

// holdsMany reports whether a `range` loop can go over a value of a type.
func (c *checker) holdsMany(t types.Type) bool {
	T := &c.info.Types
	if t == types.Invalid {
		return false
	}
	t = c.leading(t)
	switch T.Under(t) {
	case types.KindArray, types.KindSlice, types.KindMap, types.KindChan:
		return true
	case types.KindFunc:
		return c.rangeable(T.Underlying(t))
	}
	return T.IsInteger(t) || T.IsString(t)
}

// callChanges reports whether a call is given something that it may change, so that the
// same call may yield another value the next time: an argument written with `&`, a
// receiver in the mode `inout`, or a value with a cell in it, which changes also where it
// is only read. A function value is taken to change what it captured.
func (c *checker) callChanges(node int32) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	call := c.info.Calls[node]
	if call.Kind == CallBuiltin && call.Builtin == BuiltinDelete {
		return true // the map is named without `&`
	}
	if call.Kind == CallBuiltin && call.Builtin != BuiltinPop && call.Builtin != BuiltinTake {
		return false
	}
	for i := 0; i < c.tree.ListLen(n.B); i++ {
		arg := c.tree.ListAt(n.B, i)
		if t := c.info.TypeOf[c.strip(arg)]; c.isBorrow(arg) || t != types.Invalid && T.HoldsCell(t) {
			return true
		}
	}
	if call.Kind != CallFunc && call.Kind != CallMethod && call.Kind != CallInterface {
		return true
	}
	if at := c.info.Sel[c.strip(n.A)]; call.Kind == CallInterface && at != 0 {
		// The method that an interface or a constraint lists: it has a mode, and no
		// receiver of its own.
		return c.info.Selections[at].Asked.Mode == types.ModeInout
	}
	recv := c.info.Funcs[call.Func].Recv
	return recv != 0 && (c.info.Objects[recv].Mode == types.ModeInout || T.HoldsCell(c.info.Objects[recv].Type))
}

// declUse is a use of a local variable that E0502 reports, where the variable was
// declared with `:=` from the expression whose optional or result it holds.
type declUse struct {
	obj   int32 // the variable
	use   int32 // the identifier that uses it
	value int32 // the expression it was declared from
	// held is, for a variable that borrows an optional, how many helps the message begins
	// with that say how to borrow the value at the use.
	held int
	// moved says that the fix may only stand at the declaration: the use changes the value in
	// place, and has no fix of its own.
	moved bool
}

// wantedAt remembers the use that a message is about, for fixAtDeclarations.
func (c *checker) wantedAt(at source.Span, u declUse) {
	if len(c.declUses) == 0 {
		c.declUses = map[source.Span]declUse{}
	}
	c.declUses[at] = u
}

// declaredFrom finds where a variable used as the value it may hold was declared, when
// `or return` may go there instead: a local of the function that uses it, declared
// alone with `:=` from one expression, and given that expression's type.
//
// # Returns
//
// The use, and true; false when the variable is not such a local.
func (c *checker) declaredFrom(x operand) (declUse, bool) {
	use := c.strip(x.node)
	if c.fn < 0 || c.tree.Node(use).Kind != syntax.NodeIdent {
		return declUse{}, false
	}
	obj := c.info.Ref[use]
	if obj == 0 {
		return declUse{}, false
	}
	o := c.info.Objects[obj]
	if o.Kind != ObjVar || o.Param || o.Result || o.Func != c.fn || o.Ident == 0 || o.Type != x.typ {
		return declUse{}, false
	}
	for _, n := range c.tree.Nodes {
		if n.Kind == syntax.NodeAssign && n.Op == syntax.Define && c.tree.ListLen(n.A) == 1 && c.tree.ListLen(n.B) == 1 && c.tree.ListAt(n.A, 0) == o.Ident {
			// In `if v := f() { ... }` and in `switch v := a.(type) { ... }` the variable is not
			// what the expression is.
			value := c.tree.ListAt(n.B, 0)
			if T := &c.info.Types; c.isBorrow(value) && (T.Under(o.Type) == types.KindResult && !T.IsCopy(T.Err(o.Type)) || c.behindRaw(value) != 0) {
				// The error does not leave what is borrowed, and what a raw pointer leads to
				// is borrowed for the block of a test.
				return declUse{}, false
			}
			return declUse{obj: obj, use: use, value: value}, c.info.TypeOf[c.strip(value)] == o.Type
		}
	}
	return declUse{}, false
}

// fixAtDeclarations moves the fix of E0502 to the declaration of the variable it
// reports, as `x := f() or return`, which is where a person writes it, rather than at
// the use, as `(x or return) + y`. It does so only when every use of the variable is
// reported by E0502: each then needs the value, so the variable can hold the value
// from the start. A use that is not reported takes the optional or the result whole,
// as an `or` or a test for presence does, and the fix stays where it was. The uses that
// are right for the value as well do not keep it there (see rightForValue).
func (c *checker) fixAtDeclarations() {
	if len(c.declUses) == 0 {
		return
	}
	// The uses that are reported, and the variables they use in the order first seen.
	reported := map[declUse]bool{}
	var uses []declUse
	var vars []int32
	seen := map[int32]bool{}
	for _, d := range c.diags {
		if u, ok := c.declUses[d.Primary.Span]; ok && d.Code == diag.MayBeAbsent {
			reported[declUse{obj: u.obj, use: u.use}] = true
			uses = append(uses, u)
			if !seen[u.obj] {
				seen[u.obj] = true
				vars = append(vars, u.obj)
			}
		}
	}
	right := c.rightForValue(uses)
	every := map[int32]bool{}
	for _, obj := range vars {
		every[obj] = true
		decl := c.info.Objects[obj].Ident
		for node, o := range c.info.Ref {
			if o == obj && int32(node) != decl && !right[int32(node)] && !reported[declUse{obj: obj, use: int32(node)}] {
				every[obj] = false
				break
			}
		}
	}
	for i := range c.diags {
		d := &c.diags[i]
		u, ok := c.declUses[d.Primary.Span]
		borrows := u.held > 0 && u.held <= len(d.Help)
		if !ok || d.Code != diag.MayBeAbsent || !every[u.obj] || (len(d.Fixes) != 1 && !borrows && !u.moved) {
			continue
		}
		name := c.info.Objects[u.obj].Name
		span := c.span(u.value)
		fix := diag.Fix{Span: source.Span{Start: span.End, End: span.End}, Replacement: " or return"}
		if borrows {
			// `&place or return` borrows what the place holds.
			help := []string{"to test for the value instead, write `if " + name + " := " + c.text(u.value) + pick(c.info.Types.Under(c.info.Objects[u.obj].Type) == types.KindResult, " { ... } else { ... }`", " { ... }`") + " where `" + name + "` is declared: it runs only when the value is there"}
			help = append(help, d.Help[u.held:]...)
			d.Help = help
		}
		if written := c.beforeOr(u.value, c.tree.Text(u.value)); written != c.tree.Text(u.value) {
			fix.Span = span
			fix.Replacement = written + " or return"
		}
		if c.info.Types.Under(c.info.Objects[u.obj].Type) == types.KindResult {
			fix.Text = "to pass the error on to the caller, write `or return` where `" + name + "` is declared"
		} else {
			fix.Text, fix.Choice = "to leave the function when there is no value, write `or return` where `"+name+"` is declared", true
		}
		d.Fixes = []diag.Fix{fix}
	}
}

// rightForValue finds, for the variables of the uses that are reported, the uses that take
// the optional or the result whole, and that are as right for a variable which holds the
// value itself from the start (see returnedAsValue and replacedAfterUse). A use that a
// message is about has a fix of its own, and what stands in a function literal inside the
// function of the variable runs at any other time, or never: neither is one of them.
func (c *checker) rightForValue(reported []declUse) map[int32]bool {
	vars := map[int32]bool{}
	for _, u := range reported {
		vars[u.obj] = true
	}
	told := map[source.Span]bool{}
	for _, d := range c.diags {
		told[d.Primary.Span] = true
	}
	right := map[int32]bool{}
	literals := []source.Span{}
	for _, n := range c.tree.Nodes {
		if n.Kind == syntax.NodeFuncLit && n.Flag&syntax.FlagLoop == 0 {
			literals = append(literals, n.Span)
		}
	}
	for _, n := range c.tree.Nodes {
		returns := n.Kind == syntax.NodeReturn && c.tree.ListLen(n.A) == 1
		if !returns && (n.Kind != syntax.NodeAssign || n.Op != syntax.Assign || c.tree.ListLen(n.A) != 1 || c.tree.ListLen(n.B) != 1) {
			continue
		}
		use := c.strip(c.tree.ListAt(n.A, 0))
		obj := c.info.Ref[use]
		if c.tree.Node(use).Kind != syntax.NodeIdent || !vars[obj] || c.info.Objects[obj].Borrow || told[c.span(use)] {
			continue
		}
		if returns && !c.returnedAsValue(obj) || !returns && !c.replacedAfterUse(obj, c.tree.ListAt(n.B, 0), reported) {
			continue
		}
		at, declared := c.span(use), c.span(c.info.Objects[obj].Ident)
		apart := false
		for _, l := range literals {
			apart = apart || l.Start <= at.Start && at.End <= l.End && !(l.Start <= declared.Start && declared.End <= l.End)
		}
		right[use] = !apart
	}
	return right
}

// returnedAsValue reports whether `return x` gives the caller the same for a variable that
// holds an optional or a result as after an `or return` where it is declared: the value as
// the value, and what is missing as what the `or return` would have given.
func (c *checker) returnedAsValue(obj int32) bool {
	T := &c.info.Types
	o := c.info.Objects[obj]
	f := c.info.Funcs[o.Func]
	for f.Loop {
		f = c.info.Funcs[f.Outer] // the body of a loop over a function (see returnsFrom)
	}
	value := c.inside(o.Type)
	if len(f.Results) != 1 || value == types.Invalid {
		return false
	}
	result := c.info.Objects[f.Results[0]].Type
	if T.Under(o.Type) == types.KindOptional && !T.AssignableTo(o.Type, result) {
		return false // as an `int?` returned for an `(int?)?`: a value that holds nothing
	}
	return c.fits(value, result)
}

// replacedAfterUse reports whether `x = v` gives a variable that holds an optional or a
// result another value, where working out `v` needs the value that it held, as in
// `x = Sum{new(x), y}`. Any other assignment may stand there for what is missing, as in
// `if failed { x = 0 }`, which an `or return` where `x` is declared would never reach.
func (c *checker) replacedAfterUse(obj int32, v int32, reported []declUse) bool {
	v = c.strip(v)
	given := c.info.TypeOf[v]
	if written := c.tree.Node(v); given == types.Invalid && written.Kind == syntax.NodeCompositeLit && written.A != 0 {
		given = c.info.TypeOf[written.A] // what is wrong may stand inside the literal
	}
	if call := c.info.Calls[v]; given == types.Invalid && call.Kind == CallBuiltin && call.Builtin == BuiltinAppend && c.tree.ListLen(c.tree.Node(v).B) > 0 {
		// `x = append(x, y)`, where what is wrong is `x`: the call gives back what it is given.
		if first := c.strip(c.tree.ListAt(c.tree.Node(v).B, 0)); c.info.Ref[first] == obj {
			given = c.inside(c.info.Objects[obj].Type)
		}
	}
	if given == types.Invalid || c.wraps(given) || !c.fits(given, c.inside(c.info.Objects[obj].Type)) {
		return false
	}
	for _, u := range reported {
		if u.obj != obj {
			continue
		}
		if found, always := c.alwaysRead(v, u.use); found && always {
			return true
		}
	}
	return false
}

// prefixBeforeOr reports a prefix operator on an optional or a result, put in
// parentheses before an `or`, as in `(-find(k)) or { 0 }`. `or` binds tighter than a
// prefix operator, so `-find(k) or { 0 }` negates what the `or` yields; the parentheses
// turn that around, and the operator meets the value before anything said what happens
// without it. The fix removes them.
func (c *checker) prefixBeforeOr(node int32, x operand, op string, needs string) {
	n := c.tree.Node(node)
	whole := c.tree.Node(c.orWhole).A
	d := diag.Diagnostic{
		Code:    diag.MayBeAbsent,
		Message: "`" + op + "` needs " + needs + ", and `" + c.text(n.A) + "` " + c.lost(x.typ),
		Primary: diag.Label{Span: c.span(x.node), Text: "this is " + c.a(x.typ) + ": " + c.holds(x.typ)},
	}
	c.origin(&d, x.node, x.typ)
	d.Related = append(d.Related, diag.Label{Span: c.handlerSpan(c.orWhole), Text: "this `or` handles what stands in the parentheses, the `" + op + "` included"})
	d.Notes = append(d.Notes, "`or` binds tighter than a prefix operator: without the parentheses, `"+op+"` is applied to what the `or` yields, which is always a value")
	d.Fixes = []diag.Fix{{Span: c.span(whole), Replacement: c.tree.Text(node), Text: "remove the parentheses"}}
	c.report(d)
}

// lost says how an optional or a result may fail to hold its value: "may be absent".
func (c *checker) lost(t types.Type) string {
	if c.info.Types.Under(t) == types.KindResult {
		return "may hold an error"
	}
	return "may be absent"
}

// ---- Comparing with none

// namesNone reports whether an expression is the name `none`, with its own meaning.
func (c *checker) namesNone(node int32) bool {
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.lookup(c.tree.Name(node))
	return obj != 0 && c.info.Objects[obj].Kind == ObjAbsent
}

// compareNone checks `x == none` and `x != none`, which ask whether an optional holds a
// value. They are allowed for every optional, also one whose values cannot be compared.
func (c *checker) compareNone(node int32, x operand, y operand) operand {
	T := &c.info.Types
	if x.mode == modeNone && y.mode == modeNone {
		c.noType(x)
		return invalid()
	}
	none, other := &y, &x
	if x.mode == modeNone {
		none, other = &x, &y
	}
	c.single(other)
	if other.mode == modeInvalid {
		return invalid()
	}
	if T.IsUntyped(other.typ) || T.Under(other.typ) != types.KindOptional {
		c.defaultType(other)
		if other.mode == modeInvalid {
			return invalid()
		}
		d := diag.Diagnostic{
			Code:    diag.NeverAbsent,
			Message: "`" + c.text(other.node) + "` is always there: it is " + c.describe(*other),
			Primary: diag.Label{Span: c.span(none.node), Text: "only an optional, written `T?`, can be compared with `none`"},
			Related: []diag.Label{{Span: c.span(other.node), Text: "this is " + c.kindOf(*other)}},
		}
		c.oneValue(&d, other.node, other.typ)
		c.roomAsked(&d, other.typ)
		c.stillToCome(&d, other.node, other.typ, func(types.Type) bool { return true })
		if T.Under(other.typ) == types.KindResult {
			d.Message = "`" + c.text(other.node) + "` is a result, not an optional: it is " + c.describe(*other)
			d.Help = []string{"to act on the error, write `" + c.text(other.node) + " or { ... }`; to act on the value, `if v := " + c.text(other.node) + " { ... }`"}
		}
		if T.IsRaw(other.typ) {
			d.Notes = []string{"a raw pointer is never missing, but it may be null, which is another thing: the null pointer has a name of its own"}
			d.Fixes = []diag.Fix{{Span: c.span(none.node), Replacement: c.unsafeName() + ".Null", Text: "compare with the null pointer"}}
		}
		c.report(d)
		return invalid()
	}
	c.follow(none, way{state: wayFound, steps: []Conv{{Kind: ConvNone, To: other.typ}}}, other.typ)
	c.info.Aux[node] = 1
	return operand{mode: modeValue, typ: types.UntypedBool}
}

// ---- or

// handlerSpan returns the span of an `or` handler with its keyword: `or return`.
func (c *checker) handlerSpan(node int32) source.Span {
	n := c.tree.Node(node)
	at := c.between(n.A, n.C, "or")
	return source.Span{Start: at.Start, End: n.Span.End}
}

// orExpr checks `x or return`, `x or { ... }` and `x or e { ... }`.
func (c *checker) orExpr(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	statement := c.orStmt == node
	c.orStmt = 0
	if statement {
		c.lendable = node // `&x or { ... }` is a statement as well
	}
	c.orWhole, c.orOperand = node, c.strip(n.A)
	// Under `&` the form borrows what it finds, where it is, and so does the one whose
	// place a function returns.
	amp, lends := c.ampFor == node || c.info.InPlace[node], c.orLends == node
	holds, borrows := c.ampHolds == node, c.ampFor == node
	looks, used := c.partRead == node && !amp, c.partUse
	part := looks && c.leavesAhead(n.C)
	c.ampFor, c.unwrapOf, c.ampHolds, c.partRead = 0, 0, 0, 0
	if kind := c.tree.Node(c.strip(n.A)).Kind; part && (kind == syntax.NodeTypeAssert || kind == syntax.NodeOr) {
		c.partRead = c.strip(n.A)
	}
	if amp && c.tree.Node(c.strip(n.A)).Kind == syntax.NodeTypeAssert {
		c.ampFor = c.strip(n.A)
		if holds {
			c.ampHolds = c.ampFor
		}
	}
	if !amp {
		c.unwrapOf = c.strip(n.A)
	}
	c.opens = c.strip(n.A)
	x := c.expr(n.A)
	c.ampFor, c.unwrapOf, c.opens, c.partRead = 0, 0, 0, 0
	c.orWhole = node // an `or` in an index of the operand was entered since
	// Several values that a call lends are taken apart by the statement around the `or`, which says
	// of each name whether it borrows.
	several, lenders := c.lendsSeveral(x), x.lenders
	if several {
		amp = false
	}
	// What a call lends is taken where it is, with and without `&`. The error of a result
	// is no part of that: it is the caller's own. Where the place that is lent holds an
	// optional itself, as an element of an `arena.Log[*Node?]` does, it is a place like any
	// other, and what it holds is not taken out without `&`.
	lent := x.mode == modeVar && c.lentOpened(n.A)
	// What a variable, a part of one, an entry or a raw pointer leads to stays there when
	// it is copied. What a call made is in no variable, and a type assertion says of itself
	// where it looked.
	if amp && c.loopFor == node && c.leadsLoop(x) {
		amp = false
	}
	if part && c.lookedInto[c.strip(n.A)] && x.typ != types.Invalid && T.Under(x.typ) == types.KindResult && !T.IsCopy(T.Err(x.typ)) {
		// `((o or { return }) or e { ... }).name`: the block is given the error, so the result is
		// taken out of where the first `or` found it, if it can be.
		y := x
		y.node = n.A
		if c.takenAfterAll(y) {
			c.asTakenOut(n.A, &x)
			part = false
		}
	}
	if part && !lent && (c.lookedInto[c.strip(n.A)] || c.staysFound(x, used)) {
		amp = true
		c.info.InPlace[node], c.lookedInto[node] = true, true
		c.mayGiveLater(node, x)
	}
	stays := lent || (x.mode == modeVar || x.mode == modeMapEntry || x.place) && (x.root != 0 || x.lent != 0 || c.rootOf(n.A) != 0 || c.behindRaw(n.A) != 0)
	if at := c.strip(n.A); c.tree.Node(at).Kind == syntax.NodeTypeAssert {
		stays = c.copiedPlace[at]
	}
	told := len(c.diags)
	switch {
	case x.mode == modeMapEntry && amp:
		c.entryOptional(&x)
		x.mode = modeVar
	case x.mode == modeMapEntry && !T.IsCopy(x.typ):
		// As the value of a new local variable, the `or` can be a borrow.
		c.entryMoved(x, true, c.lendable == node)
		x.mode = modeInvalid
	default:
		c.single(&x)
		c.defaultType(&x)
	}
	place := x.mode == modeVar || x.place
	dropped := false
	if lends && amp && x.mode != modeInvalid && !place {
		amp = false // a value that the function made, which the `return` refuses
	}
	if holds && x.mode != modeInvalid && !place {
		amp = false // a value that the loop holds
		c.info.Held[node] = true
	}
	if amp && x.mode != modeInvalid && !place {
		if !x.dropped {
			c.notAPlace(n.A)
		}
		amp, dropped = false, true
	}
	if x.lent != 0 {
		x.root = x.lent
	}
	if x.mode != modeInvalid && !c.wraps(x.typ) {
		d := diag.Diagnostic{
			Code:    diag.NeverAbsent,
			Message: "`" + c.text(n.A) + "` is always there, so `or` has nothing to handle",
			Primary: diag.Label{Span: c.handlerSpan(node), Text: "`or` handles a value that is missing, or an error"},
			Related: []diag.Label{{Span: c.span(n.A), Text: "this is " + c.kindOf(x) + ", which is neither an optional nor a result"}},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(n.A).End, End: n.Span.End}, Replacement: "", Text: "remove the `or`"}},
		}
		c.oneValue(&d, n.A, x.typ)
		c.roomAsked(&d, x.typ)
		if T.IsChan(x.typ) && T.ChanDir(x.typ) != types.ChanSends {
			at, text := c.span(n.A).Start, c.text(n.A)
			switch elem := T.Elem(T.Underlying(x.typ)); {
			case borrows:
				d.Fixes = []diag.Fix{}
				d.Help = []string{"receive from the channel, and handle that nothing comes: `<-" + text + " or { ... }`, without the `&`, since what comes is owned by this function"}
			case n.B != 0 && T.Under(elem) == types.KindResult:
				d.Fixes = []diag.Fix{}
				d.Help = []string{"receive from the channel, and handle that nothing comes before the error of what does: `(<-" + text + " or { ... }) or " + c.text(n.B) + " { ... }`"}
			case n.B != 0:
				d.Fixes = []diag.Fix{}
				d.Help = []string{"receive from the channel, and handle that nothing comes, for which there is no error to name: `<-" + text + " or { ... }`"}
			default:
				d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "<-", Text: "receive from the channel, and handle that nothing comes"}}
			}
		}
		if star := c.starBefore(n.A); star >= 0 && T.Points(x.typ) && c.wraps(T.Elem(x.typ)) {
			// `*p or { ... }` handles `p`, which a unary operator does not take
			// along: what the pointer owns is the optional.
			owned := "*" + c.text(n.A)
			d.Notes = []string{"`or` belongs to the operand right before it: in `" + owned + " or { ... }` that is `" + c.text(n.A) + "`, and the `*` applies to what the `or` gives"}
			d.Help = []string{"to handle what `" + c.text(n.A) + "` owns, which is " + c.a(T.Elem(x.typ)) + ", put the `*` in parentheses with it: `(" + owned + ")`"}
			d.Fixes = []diag.Fix{{Span: source.Span{Start: star, End: c.span(n.A).End}, Replacement: "(" + owned + ")", Text: "handle what `" + c.text(n.A) + "` owns"}}
		}
		c.report(d)
		x.mode = modeInvalid
	}
	value, failing := types.Invalid, false
	if x.mode != modeInvalid {
		failing = T.Under(x.typ) == types.KindResult
		if failing {
			value = T.Value(x.typ)
		} else {
			value = T.Elem(x.typ)
		}
	}
	passes := c.tree.Node(n.C).Kind == syntax.NodeReturn
	switch {
	case x.mode == modeInvalid:
	case amp && !lent && failing && passes && !T.IsCopy(T.Err(x.typ)):
		// The error would leave the place it is borrowed in.
		_, from := c.movable(x)
		if from == "" {
			// A whole local variable, which could give its value away: here it is
			// the borrow that keeps the error where it is.
			from = "`" + c.text(x.node) + "`, which the `&` only borrows"
		}
		c.cannotMove(x, passingOn, from)
		x.mode = modeInvalid
	case amp && !statement && T.Kind(value) == types.KindTuple && T.Count(value) > 0:
		c.notYet(c.ampSpan(n.A), "borrows of the values of a result that holds several", []string{"handle the result without `&`, in a variable of its own"})
		x.mode = modeInvalid
	case lent:
	case !amp && T.HasCleanup(x.typ):
		c.keptWhole(x, n.A, place, func(name string) string {
			if T.IsNothing(value) {
				return "`&" + name + " or { ... }`"
			}
			return "`v := &" + name + " or { ... }`"
		})
		x.mode = modeInvalid
	case !amp && place && (!T.IsCopy(value) || (failing && !T.IsCopy(T.Err(x.typ)))):
		// What the value holds is taken out of it.
		y := x
		y.node = n.A
		if !c.consume(&y, unwrapping) {
			x.mode = modeInvalid
		}
	}
	if looks && !amp && len(c.diags) == told+1 && c.diags[told].Code == diag.MovedOutOfPlace {
		// Another block, or another error, would have left it where it is.
		c.toPlace[node] = true
		if why := c.whyTaken(node, c.info.TypeOf[c.strip(n.A)]); len(why) > 0 && !noted(c.diags[told], why[0]) {
			c.diags[told].Notes = append(c.diags[told].Notes, why...)
		}
		c.toPlace[node] = false
	}
	x.amp = amp
	if passes {
		if x.mode == modeInvalid || !c.orReturn(node, x, false) {
			return invalid()
		}
	} else {
		wants, amped := []bool{}, c.ampSeveral == node || c.parts[node].amp
		if x.mode != modeInvalid && !statement && (several || lent && !(amp && lends)) {
			wants = c.placesWanted(c.strip(n.A), value, several, amp || several && amped)
		} else if x.mode != modeInvalid && !statement && amp && borrows && !lent && !lends && T.Kind(value) != types.KindTuple {
			wants = append(wants, true)
		}
		fine := c.orBlock(node, x, value, failing, statement, wants)
		c.ampSeveral = 0
		if !fine {
			return invalid()
		}
		if several {
			gifts := c.gifts
			y := c.partsOf(node, c.strip(n.A), operand{mode: modeValue, typ: value, node: node, lenders: lenders})
			made := c.parts[node]
			made.amp = amped
			c.parts[node] = made
			c.partsGiven(node, gifts)
			return y
		}
	}
	if lent && !amp && c.info.Aux[node] != int32(OrFallback) {
		o := c.info.Objects[x.root]
		return operand{mode: modeVar, typ: value, root: x.root, reach: reachInside, window: o.Window, ro: o.Window && o.ReadOnly, called: x.called}
	}
	if amp {
		if c.info.Aux[node] == int32(OrFallback) {
			c.report(diag.Diagnostic{
				Code:    diag.NotBorrowable,
				Message: "under `&`, the block of this `or` cannot give a value to use instead",
				Primary: diag.Label{Span: c.span(n.C), Text: "a borrow of `" + c.text(n.A) + "` cannot refer to the value of this block"},
				Related: []diag.Label{{Span: c.ampSpan(n.A), Text: "the `&` borrows what `" + c.text(n.A) + "` holds, where it is"}},
				Notes:   []string{"a borrow needs a place to refer to; when the value is missing, the block has to leave: with `return`, `break`, `continue` or a call of `panic`"},
				Help:    []string{"leave the block with `return`, `break`, `continue` or `panic`", "or, to go on with another value where `" + c.text(n.A) + "` has none, test for it: `if v := &" + c.text(n.A) + " { ... } else { ... }`"},
			})
			return invalid()
		}
		if obj := c.info.Found[node]; obj != 0 && c.info.Aux[node] == int32(OrPlace) {
			return operand{mode: modeVar, typ: value, root: obj, reach: reachInside}
		}
		// What is left is the value where it is.
		return operand{mode: modeVar, typ: value, root: x.root, reach: reachInside, window: lent && c.info.Objects[x.root].Window}
	}
	if stays && T.IsCopy(value) && (lent || !failing || T.IsCopy(T.Err(x.typ))) {
		// A result whose error is moved is used up by the `or`, and no write to what it
		// held is lost: nothing can read it any more.
		c.copiedPlace[node] = true
	}
	switch {
	case several:
		return c.partsOf(node, c.strip(n.A), operand{mode: modeValue, typ: value, node: node, lenders: lenders})
	case T.Kind(value) != types.KindTuple:
		return operand{mode: modeValue, typ: value, dropped: dropped}
	case T.Count(value) == 0:
		return operand{mode: modeNoValue}
	}
	return operand{mode: modeValue, typ: value, dropped: dropped}
}

// lentOpened reports whether a node is a call that lends a place or nothing, where the form
// around it takes what is lent out of the optional or the result.
func (c *checker) lentOpened(node int32) bool {
	node = c.strip(node)
	return c.tree.Node(node).Kind == syntax.NodeCall && c.info.Aux[node] == CallOpened
}

// lookedAt returns the `x or { ... }` of an expression `&x or { ... }`, or 0 for any other
// expression.
func (c *checker) lookedAt(node int32) int32 {
	n := c.tree.Node(c.strip(node))
	if n.Kind != syntax.NodeUnary || n.Op != syntax.And {
		return 0
	}
	or := c.strip(n.A)
	if o := c.tree.Node(or); o.Kind != syntax.NodeOr || c.tree.Node(o.C).Kind != syntax.NodeBlock {
		return 0
	}
	return or
}

// lookAt checks the statement `&x or { ... }`: the block runs where x holds no value, and
// sees the error of a result where it is. Nothing is taken out of x, and no borrow of a
// value is left, so that it may hold one or not (rulings of 2026-12-16). amp is the node
// of the `&`, and or the form that stands under it.
func (c *checker) lookAt(amp syntax.Node, or int32) {
	c.unwrapsUnder(or)
	c.ampFor, c.orStmt = or, or
	c.expr(amp.A)
	c.ampFor, c.orStmt = 0, 0
}

// starBefore returns where a `*` stands right before a node, with only blanks between,
// or -1: the `*` of `*p or { ... }`, which applies to what the `or` gives.
func (c *checker) starBefore(node int32) int {
	text := c.tree.File.Slice(source.Span{Start: 0, End: c.span(node).Start})
	i := len(text) - 1
	for i >= 0 && (text[i] == ' ' || text[i] == '\t') {
		i--
	}
	if i >= 0 && text[i] == '*' {
		return i
	}
	return -1
}

// keptWhole reports a form that would take what a value holds out of it, where the type of
// the value has a cleanup method: that method has to find the value whole, as it has to find
// every field of a struct. at is the value as it is written, place says that it has a place
// to borrow from, and borrowed is the form that borrows.
func (c *checker) keptWhole(x operand, at int32, place bool, borrowed func(name string) string) {
	name := c.typeName(x.typ)
	text := c.text(at)
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + text + "` cannot be unwrapped as a value: the type `" + name + "` has a cleanup method",
		Primary: diag.Label{Span: c.span(at), Text: "this would take what the `" + name + "` holds out of it"},
		Notes:   []string{"the cleanup method of " + c.a(x.typ) + " runs when the owner of the value dies, and it must find the value whole: what it holds can be looked at, and not taken out"},
	}
	if place {
		d.Help = []string{"to look at what it holds, where it is, borrow it: " + borrowed(text)}
	} else {
		d.Help = []string{"to look at what it holds, give the value a name and borrow it: `x := " + text + "`, and then " + borrowed("x")}
	}
	c.report(d)
}

// orReturn checks `x or return` against what the enclosing function returns. An error
// is passed on when the function returns errors of a type that takes it, and absence
// when the function returns an optional or nothing. With quiet set nothing is reported
// or recorded: the answer says whether `or return` could be written after x.
func (c *checker) orReturn(node int32, x operand, quiet bool) bool {
	T := &c.info.Types
	if c.fn < 0 {
		if !quiet {
			c.report(diag.Diagnostic{
				Code:    diag.ErrorDiscarded,
				Message: "`or return` is used outside a function",
				Primary: diag.Label{Span: c.handlerSpan(node), Text: "there is no function here to return from"},
				Help:    []string{"give a value to use instead, as in `or { ... }`, or compute the value in a function"},
			})
		}
		return false
	}
	fn := c.returnsFrom()
	if !quiet {
		c.returnsThrough(false)
	}
	f := c.info.Funcs[fn]
	if T.Under(x.typ) == types.KindResult {
		err := T.Err(x.typ)
		switch {
		case f.Fails && f.Err == types.Invalid:
			return false // the error type of the function was reported
		case f.Fails:
			w := c.way(typed(err), f.Err)
			if w.state == wayFound {
				if !quiet && c.storedAsInterface(c.handlerSpan(node), err, w.steps, c.errorNamed(err)...) {
					return false
				}
				if !quiet && len(w.steps) > 0 {
					c.info.Conv[c.tree.Node(node).C] = c.steps(w.steps, err)
				}
				return true
			}
			if !quiet {
				d := diag.Diagnostic{
					Code:    diag.ErrorTypeMismatch,
					Message: "`or return` passes on " + c.a(err) + ", but " + f.shown() + " returns errors of type `" + c.typeName(f.Err) + "`",
					Primary: diag.Label{Span: c.handlerSpan(node), Text: c.a(err) + " is not " + c.a(f.Err)},
					Related: []diag.Label{{Span: c.span(c.errNode(fn)), Text: f.shown() + " is declared with this error type"}},
					Notes:   []string{"`or return` passes the error on as it is, so its type must be assignable to the error type of the enclosing function"},
					Help:    []string{"say which error the caller gets, in a block: `or { return ... }` with " + c.a(f.Err) + "; inside the block the error is named `err`"},
				}
				if T.IsDynamic(f.Err) {
					// Say what keeps the error from being one of the interface.
					l := c.lack(err, f.Err, c.flaw(err, f.Err))
					if l.told {
						return false
					}
					d.Primary.Text = "`" + c.typeName(err) + "` does not implement `" + c.typeName(f.Err) + "`: it " + l.reason
					d.Related = append(d.Related, l.related...)
					d.Notes = append(d.Notes, l.notes...)
				}
				c.report(d)
			}
			return false
		}
		if !quiet {
			d := diag.Diagnostic{
				Code:    diag.ErrorDiscarded,
				Message: "`or return` would discard the error of `" + c.text(c.tree.Node(node).A) + "`",
				Primary: diag.Label{Span: c.handlerSpan(node), Text: f.shown() + " cannot return " + c.a(err)},
				Related: []diag.Label{{Span: c.nameSpan(fn), Text: f.shown() + " is declared without an error type"}},
				Notes:   []string{"`or return` passes the error on to the caller, which only a function declared with `! " + c.typeName(err) + "` can do"},
				Help:    []string{"handle the error here, in a block: `or { ... }`"},
			}
			if !c.entry(fn) {
				d.Help = []string{"declare that " + f.shown() + " can fail, by adding `! " + c.typeName(err) + "` after its results, or handle the error here, in a block: `or { ... }`"}
			}
			if len(f.Results) == 1 {
				// A named type that is a result underneath: one value for the caller.
				if rt := c.info.Objects[f.Results[0]].Type; rt != types.Invalid && T.Under(rt) == types.KindResult {
					d.Related = []diag.Label{{Span: c.resultsSpan(fn), Text: f.shown() + " returns a `" + c.typeName(rt) + "`, a type of its own: for `or return` the function itself has to say `!`"}}
					d.Help = []string{"write the result of " + f.shown() + " as `" + c.typeName(T.Underlying(rt)) + "`, or handle the error here, in a block: `or { ... }`"}
					if name := c.info.Objects[f.Results[0]].Name; name != "" && name != "_" {
						// The whole result has a name, as a function that recovers may need.
						d.Help = []string{"return the error as the value of `" + name + "`: `or err { return err }`", "or name the value alone, `(" + name + " " + c.typeName(T.Value(rt)) + ") ! " + c.typeName(T.Err(rt)) + "`: for `or return` the function itself has to say `!`"}
					}
				}
			}
			c.report(d)
		}
		return false
	}
	// An optional: its absence is passed on.
	switch {
	case !f.Fails && len(f.Results) == 0:
		return true
	case !f.Fails && len(f.Results) == 1:
		t := c.info.Objects[f.Results[0]].Type
		if t == types.Invalid {
			return false
		}
		if T.Under(t) == types.KindOptional {
			return true
		}
	}
	if quiet {
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.AbsenceNotReturned,
		Message: "`or return` cannot pass on the absence of `" + c.text(c.tree.Node(node).A) + "`",
		Primary: diag.Label{Span: c.handlerSpan(node), Text: f.shown() + " has no way to return \"nothing\""},
		Notes:   []string{"on an optional, `or return` returns `none` from a function whose result is optional, and simply returns from a function without results"},
	}
	if f.Fails {
		d.Related = []diag.Label{{Span: c.span(c.errNode(fn)), Text: f.shown() + " returns an error of this type, and absence is not an error"}}
		d.Help = []string{"say which error the caller gets, in a block: `or { return ... }` with " + c.a(f.Err)}
	} else {
		d.Related = []diag.Label{{Span: c.resultsSpan(fn), Text: f.shown() + " returns this, which is never absent"}}
		d.Help = []string{"say what is returned, in a block: `or { return ... }`, or give a value to go on with: `or { ... }`"}
	}
	c.report(d)
	return false
}

// entry reports whether a function is `main` or an `init`, whose signature is fixed.
func (c *checker) entry(fi int32) bool {
	f := c.info.Funcs[fi]
	return !f.Method && (f.Name == "main" || f.Name == "init")
}

// orBlock checks the block of an `or` expression. value is what the operand holds
// when it is there, or the invalid type when the operand could not be checked.
//
// wants says for each value of the operand whether the block has to give a place for it, where a
// call lends one (see placesWanted). It is empty where nothing is lent.
func (c *checker) orBlock(node int32, x operand, value types.Type, failing bool, statement bool, wants []bool) bool {
	T := &c.info.Types
	n := c.tree.Node(node)
	block := c.tree.Node(n.C)
	ok := x.mode != modeInvalid
	first := int32(len(c.info.Objects)) // the variables of the block are those from here on
	given := []gift{}
	c.open()
	if n.B != 0 {
		if typed := c.lookup(c.tree.Name(n.B)); typed != 0 && c.info.Objects[typed].Kind == ObjType {
			// `o or Res{...}` was meant as a value: what follows `or` is a block,
			// and the name before it is read as the name of an error.
			literal := c.tree.File.Slice(source.Span{Start: c.span(n.B).Start, End: block.Span.End})
			taken := "this is taken as the name of an error, and `" + c.text(n.A) + "` has none"
			if failing {
				taken = "this is taken as the name of the error of `" + c.text(n.A) + "`"
			}
			c.report(diag.Diagnostic{
				Code:    diag.NothingToBind,
				Message: "after `or`, `" + c.tree.Name(n.B) + "{...}` is read as a name and a block, not as a value",
				Primary: diag.Label{Span: c.span(n.B), Text: taken},
				Notes:   []string{"`or` is followed by a block, `or { ... }`, or by a name and a block, `or e { ... }`, which names the error of a result; a value to go on with is the last thing in the block"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(n.B).Start, End: block.Span.End}, Replacement: "{ " + literal + " }", Text: "put the value in the block"}},
			})
			c.close()
			return false
		}
	}
	switch {
	case failing || x.mode == modeInvalid:
		// The error is in scope as `err`, or under the name the program gives it. After
		// a mistake in the operand it is declared all the same, without a type, so that
		// the block can name it without a second message.
		o := Object{Kind: ObjVar, Name: "err", Func: c.fn, state: resolved, Used: true}
		if failing {
			o.Type = T.Err(x.typ)
		}
		if x.amp && x.called == 0 && x.mode != modeInvalid && !(c.lookedInto[node] && T.IsCopy(o.Type)) {
			// The error stays where it is: the block sees it through a borrow. An `or` that only
			// looks, where the program wrote no `&`, copies an error of a copy type: it may turn
			// out later to take the value out of its place all the same (see takeOut).
			o.Borrow, o.ReadOnly, o.Source, o.From = true, c.sealed(x.root, n.A), x.root, n.A
		}
		if n.B != 0 {
			o.Name, o.Ident, o.Used = c.tree.Name(n.B), n.B, false
			c.info.TypeOf[n.B] = o.Type
		}
		obj := c.add(o)
		c.declare(obj)
		c.info.Implicit[node] = obj
	case n.B != 0:
		d := diag.Diagnostic{
			Code:    diag.NothingToBind,
			Message: "an `or` block on an optional has nothing to name",
			Primary: diag.Label{Span: c.span(n.B), Text: "`" + c.text(n.A) + "` is " + c.holds(x.typ) + ": there is no error"},
			Notes:   []string{"`or e { ... }` names the error of a result, written `T ! E`; an optional that is absent carries no information"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(n.B).Start, End: block.Span.Start}, Replacement: "", Text: "remove the name"}},
		}
		c.report(d)
		ok = false
	}
	// The statements of the block have a scope of their own inside the one that holds
	// the error, as the block of an `if` has inside its header: a block may declare
	// its own `err`.
	c.open()
	single := value != types.Invalid && T.Kind(value) != types.KindTuple
	several := value != types.Invalid && T.Kind(value) == types.KindTuple && T.Count(value) > 0
	wanted := !statement && (single || several)
	count := c.tree.ListLen(block.A)
	last := int32(0)
	if count > 0 {
		last = c.tree.ListAt(block.A, count-1)
	}
	ends := OrEnds
	if last != 0 && c.tree.Node(last).Kind == syntax.NodeValues && (wanted || x.mode == modeInvalid) {
		// The last statement is a list of values, one for each that the operand holds.
		sending := c.sending
		c.sending = offer{}
		for i := 0; i < count-1; i++ {
			c.stmt(c.tree.ListAt(block.A, i))
		}
		c.sending = sending
		ends, given = c.orList(node, x, value, wants, last, first)
		ok = ok && ends == OrFallback
	} else if last != 0 && c.tree.Node(last).Kind == syntax.NodeExprStmt && (wanted || x.mode == modeInvalid) {
		// The last statement is an expression: the value to use, unless it is a call
		// that never returns. What the others give away is no part of that value.
		sending := c.sending
		c.sending = offer{}
		for i := 0; i < count-1; i++ {
			c.stmt(c.tree.ListAt(block.A, i))
		}
		c.sending = sending
		e := c.tree.Node(last).A
		reported := len(c.diags)
		y := operand{mode: modeNoValue}
		if len(wants) == 1 && wants[0] && !c.leavesAhead(n.C) {
			// A place is wanted, which is borrowed where it is.
			gifts, nodes, fine := c.blockGives(node, x, value, wants, []int32{e}, first)
			if fine {
				c.tree.Nodes[last].A = nodes[0]
				c.lentToo(c.foundOr(node, x, value), gifts[0])
				ends = OrPlace
			}
			c.info.Aux[node] = int32(ends)
			c.closeScope()
			c.closeScope()
			return ok && fine
		}
		if c.lookedAt(e) != 0 {
			// `&x or { ... }` only looks, and has no value: a statement, here too.
			c.stmt(last)
		} else {
			y = c.expr(e)
		}
		switch {
		case y.mode == modeNoValue && c.lookedAt(e) != 0 && len(c.diags) > reported:
			ok = false // what is wrong with that statement was reported
		case y.mode == modeNoValue && c.terminates(last):
			ends = OrLeaves
		case x.mode == modeInvalid:
			// What the block has to end in is not known, after a mistake in the operand,
			// and neither is what an `or` at its end has to.
			if len(c.diags) == reported+1 && c.diags[reported].Code == diag.OrBlockEnd {
				kept := []diag.Diagnostic{}
				kept = append(kept, c.diags[:reported]...)
				c.diags = kept
			}
			if y.mode != modeNoValue {
				c.discard(&y)
			}
		case y.mode == modeNoValue:
			c.orEnd(node, x, value, last, "`"+c.text(e)+"` returns nothing", []source.Span{})
			ok = false
		case several && y.mode == modeValue && T.Kind(y.typ) == types.KindTuple && T.Count(y.typ) == T.Count(value):
			ends, given = c.orCall(node, x, value, wants, last, y, first)
			ok = ends == OrFallback
		case several:
			label := "one value cannot stand for " + strconv.Itoa(T.Count(value))
			if y.mode == modeValue && T.Kind(y.typ) == types.KindTuple {
				label = strconv.Itoa(T.Count(y.typ)) + " values cannot stand for " + strconv.Itoa(T.Count(value))
			} else {
				c.discard(&y)
			}
			c.orEnd(node, x, value, last, label, []source.Span{})
			ok = false
		case x.amp && c.orLends == node:
			c.valueForPlace(node, e, y)
			ok = false
		default:
			before := y
			c.assign(&y, value, "the value of this `or` expression", 0)
			c.noWindow(y, "used as the value of an `or` block")
			c.given(before, &y, "used as the value of an `or` block")
			if y.mode == modeInvalid {
				ok = false
			}
			ends = OrFallback
		}
	} else {
		reported := len(c.diags)
		sending, leaving := c.sending, c.leaving
		c.sending, c.leaving = offer{}, c.stillChosen(last) // no value comes of the block
		c.stmtList(block.A)
		c.sending, c.leaving = sending, leaving
		leaves := false
		if last != 0 {
			k := c.tree.Node(last).Kind
			leaves = c.terminates(last) || k == syntax.NodeBreak || k == syntax.NodeContinue
		}
		switch {
		case leaves:
			ends = OrLeaves
		case wanted && x.mode != modeInvalid:
			c.orEnd(node, x, value, 0, "the block ends here without a value", c.strays(reported, last))
			ok = false
		}
	}
	c.info.Aux[node] = int32(ends)
	c.gifts = given
	c.closeScope()
	c.closeScope()
	return ok
}

// valueForPlace reports the block of an `or` that a function which lends returns, where the
// block ends in the value at: what is returned is a place, and the block has none to give.
func (c *checker) valueForPlace(node int32, at int32, y operand) {
	fn := c.returnsFrom()
	f := c.returnsAs(fn)
	n := c.tree.Node(node)
	d := diag.Diagnostic{
		Code:    diag.LentNotOpened,
		Message: "the block of this `or` cannot give a value to return instead: `" + f.Name + "` lends the caller a place",
		Primary: diag.Label{Span: c.span(at), Text: "nothing would own the value of this block"},
		Related: []diag.Label{{Span: c.span(n.A), Text: "what `" + c.text(n.A) + "` holds is lent, where it is"}},
		Notes:   []string{"a place that is lent has an owner. When there is none to lend, the block has to leave: with `return`, `break`, `continue` or a call of `panic`"},
	}
	if _, ok := c.startsAt(y.root, c.info.SourceVars(f)...); ok && (y.mode == modeVar || y.window) {
		start := c.span(at).Start
		d.Primary.Text = "this would be a copy, and no place of " + c.lentOf(f)
		if !c.info.Types.IsCopy(y.typ) {
			d.Primary.Text = "this would be moved out of " + c.lentOf(f)
		}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: "return ", Text: "to lend this place where `" + c.text(n.A) + "` has none, return it"}}
	} else {
		d.Help = []string{"to lend another place where `" + c.text(n.A) + "` has none, return that in the block: `or { return ... }`", c.nothingToLend(fn)}
	}
	c.report(d)
}

// strays takes back the reports of values that are computed and never used inside the
// last statement of an `or` block that has to end in a value, and returns where those
// values stand. In `x := f() or { if c { 1 } }` the `1` was meant as the value of the
// block: that the block has none is the one mistake, and its message points at the `1`.
// first is the number of reports before the block was checked.
func (c *checker) strays(first int, last int32) []source.Span {
	found := []source.Span{}
	if last == 0 {
		return found
	}
	within := c.span(last)
	kept := []diag.Diagnostic{}
	for i, d := range c.diags {
		if i >= first && d.Code == diag.UnusedValue && d.Primary.Span.Start >= within.Start && d.Primary.Span.End <= within.End {
			found = append(found, d.Primary.Span)
			continue
		}
		kept = append(kept, d)
	}
	c.diags = kept
	return found
}

// orEnd reports an `or` block that neither leaves nor ends in the value that is wanted.
// at is the statement that was taken for the value, or 0 for the end of the block. stray
// holds the values inside the last statement that the block does not end in.
func (c *checker) orEnd(node int32, x operand, value types.Type, at int32, label string, stray []source.Span) {
	T := &c.info.Types
	n := c.tree.Node(node)
	end := c.span(n.C).End
	d := diag.Diagnostic{
		Code:    diag.OrBlockEnd,
		Message: "this `or` block must leave or end in " + c.a(value),
		Primary: diag.Label{Span: source.Span{Start: end - 1, End: end}, Text: label},
		Related: []diag.Label{{Span: c.span(n.A), Text: "`" + c.text(n.A) + "` is " + c.holds(x.typ) + ", and its value is used"}},
		Help:    []string{"end the block with a value of type `" + c.typeName(value) + "`, or leave with `return`, `break`, `continue` or `panic`"},
	}
	if at != 0 {
		d.Primary.Span = c.span(at)
	}
	if x.amp && c.lendsHere(node) {
		d.Message = "this `or` block must leave: `" + c.info.Funcs[c.returnsFrom()].Name + "` lends the caller a place"
		d.Primary.Text = "the block ends after this, without leaving"
		d.Related = []diag.Label{{Span: c.span(n.A), Text: "what `" + c.text(n.A) + "` holds is lent, where it is"}}
		d.Help = []string{"leave the block with `return`, `break`, `continue` or `panic`"}
		c.report(d)
		return
	}
	if x.called != 0 && (x.amp || !T.IsCopy(value)) || x.amp && !c.lookedInto[node] {
		// What is lent is used where it is, and so is what the block gives.
		d.Message = "this `or` block must leave or end in a place: what `" + c.text(n.A) + "` " + pick(x.called != 0, "lends is used", "holds is borrowed") + " where it is"
		if x.called == 0 {
			d.Related = []diag.Label{{Span: c.ampSpan(n.A), Text: "the `&` borrows what `" + c.text(n.A) + "` holds, where it is"}}
		}
		d.Help = []string{
			"end the block with a place that holds " + c.a(value) + ", a variable or a part of one, or leave with `return`, `break`, `continue` or `panic`",
			"or, to go on without it, test for it: `if v := " + pick(x.amp, "&", "") + c.text(n.A) + " { ... } else { ... }`",
		}
		c.report(d)
		return
	}
	if c.lookedInto[node] {
		// Nothing is taken out, so the block has no value to put in its place.
		d.Message = "this `or` block must leave: what `" + c.text(n.A) + "` holds is read where it is"
		d.Primary.Text = "the block ends after this, without leaving"
		d.Related = []diag.Label{{Span: c.span(n.A), Text: "what `" + c.text(n.A) + "` holds stays here, and is only read"}}
		d.Help = []string{"leave the block with `return`, `break`, `continue` or `panic`", "or, to go on with another value where `" + c.text(n.A) + "` has none, test for it: `if v := &" + c.text(n.A) + " { ... } else { ... }`"}
		c.report(d)
		return
	}
	for _, span := range stray {
		d.Related = append(d.Related, diag.Label{Span: span, Text: "this is not the value of the block: it stands inside another statement, which has no value"})
	}
	if len(stray) > 0 {
		d.Help = []string{"end the block with a value of type `" + c.typeName(value) + "` after that statement, or leave with `return`, `break`, `continue` or `panic`"}
	}
	if T.Kind(value) == types.KindTuple {
		count := strconv.Itoa(T.Count(value))
		each := []string{}
		for i := 0; i < T.Count(value); i++ {
			each = append(each, "`"+c.typeName(T.At(value, i))+"`")
		}
		d.Message = "this `or` block must leave or end in " + count + " values: `" + c.text(n.A) + "` yields as many"
		d.Help = []string{"end the block with a list of " + count + " values, of the types " + list(each) + ", or leave with `return`, `break`, `continue` or `panic`"}
		if len(x.lenders) > 0 {
			d.Notes = []string{"what a call lends is used where it is, so for a value that is lent the block gives a place: a variable or a part of one"}
		}
	}
	c.report(d)
}

// ---- Testing for presence

// unnamed reports whether a declaration names nothing but `_`.
func (c *checker) unnamed(decl syntax.Node) bool {
	for i := 0; i < c.tree.ListLen(decl.A); i++ {
		if l := c.tree.ListAt(decl.A, i); c.tree.Node(l).Kind != syntax.NodeIdent || c.tree.Name(l) != "_" {
			return false
		}
	}
	return true
}

// ifPresent checks `if v := x { ... } else { ... }`, where x is an optional or a
// result: the first block runs with the value, and the second without it. The scope
// of the statement is open, and its init statement has been checked.
func (c *checker) ifPresent(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	decl := c.tree.Node(n.B)
	nl, nr := c.tree.ListLen(decl.A), c.tree.ListLen(decl.B)
	names := source.Span{Start: c.span(c.tree.ListAt(decl.A, 0)).Start, End: c.span(c.tree.ListAt(decl.A, nl-1)).End}
	parts := []types.Type{}
	x := invalid()
	amp := false
	// The loop `for v := x { ... }` is this test, made before each turn.
	loop := n.Flag&syntax.FlagLoop != 0
	if nr != 1 {
		for i := 0; i < nr; i++ {
			y := c.expr(c.tree.ListAt(decl.B, i))
			c.single(&y)
			c.defaultType(&y)
		}
		first, last := c.tree.ListAt(decl.B, 0), c.tree.ListAt(decl.B, nr-1)
		d := diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "a test for presence takes one value, and here are " + strconv.Itoa(nr),
			Primary: diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: plural(nr, "value")},
			Notes:   []string{"`if v := x { ... }` tests one optional or one result, and runs the block when it holds a value"},
			Help:    []string{"to declare variables for a condition, end the declaration with `;` and write the condition after it"},
		}
		if loop {
			d.Message = "a loop that runs while a value is there takes one value, and here are " + strconv.Itoa(nr)
			d.Notes = []string{"`for v := x { ... }` looks at one optional before each turn, and runs the turn when it holds a value"}
			d.Help = []string{"to declare the variables of a loop with a condition, end the declaration with `;` and go on with the condition and a second `;`, as in `for i, j := 0, n; i < j; i++ { ... }`"}
		}
		c.report(d)
	} else {
		value := c.tree.ListAt(decl.B, 0)
		if c.isBorrow(value) {
			// The names borrow what the value holds, where it is.
			amp = true
			x = c.borrowedIn(value, true)
			if x.mode != modeInvalid && x.mode != modeVar && !x.place && !c.lendsSeveral(x) {
				if !x.dropped {
					c.notAPlace(c.operandOf(value))
				}
				amp = false
			}
		} else {
			unnamed := c.unnamed(decl)
			c.unwrapOf = c.strip(value)
			if unnamed && c.tree.Node(c.unwrapOf).Kind == syntax.NodeTypeAssert {
				c.askedOf = c.unwrapOf // it is only asked: nothing is taken out
			}
			c.opens = c.strip(value)
			x = c.expr(value)
			c.unwrapOf, c.askedOf, c.opens = 0, 0, 0
			if x.mode == modeMapEntry && !T.IsCopy(x.typ) && unnamed {
				// The entry is looked up, and stays in its map.
				c.entryOptional(&x)
				x.mode = modeValue
			}
			if x.mode == modeMapEntry && !T.IsCopy(x.typ) {
				c.entryMoved(x, true, true)
				x.mode = modeInvalid
			}
			c.single(&x)
			c.defaultType(&x)
		}
		if x.lent != 0 {
			x.root = x.lent
		}
		switch {
		case x.mode == modeInvalid:
		case !c.wraps(x.typ):
			d := diag.Diagnostic{
				Code:    diag.NeverAbsent,
				Message: "`" + c.text(value) + "` is always there: it is " + c.describe(x),
				Primary: diag.Label{Span: c.span(value), Text: "`if v := x` tests whether an optional or a result holds a value"},
				Help:    []string{"Go's form takes a condition after a semicolon, as in `if v := " + c.text(value) + "; v > 0 { ... }`"},
			}
			c.oneValue(&d, value, x.typ)
			c.roomAsked(&d, x.typ)
			if T.IsBoolean(x.typ) && nl == 1 && !loop {
				end := c.span(value).End
				d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "; " + c.tree.Text(c.tree.ListAt(decl.A, 0)), Text: "to test the value itself, name it as the condition"}}
				d.Help = []string{}
			}
			if at := c.span(value).Start; T.IsChan(x.typ) && T.ChanDir(x.typ) != types.ChanSends {
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "<-", Text: "receive from the channel, and ask whether something came"}}
			}
			if loop {
				c.alwaysThere(&d, value, x)
			}
			c.report(d)
			x.mode = modeInvalid
		case loop && T.Under(x.typ) == types.KindResult:
			c.loopOnResult(decl, x)
			x.mode = modeInvalid
		case T.Under(x.typ) == types.KindOptional:
			parts = append(parts, T.Elem(x.typ))
		case T.Kind(T.Value(x.typ)) != types.KindTuple:
			parts = append(parts, T.Value(x.typ))
		default:
			for i := 0; i < T.Count(T.Value(x.typ)); i++ {
				parts = append(parts, T.At(T.Value(x.typ), i))
			}
			if len(parts) == 0 {
				c.report(diag.Diagnostic{
					Code:    diag.NothingToBind,
					Message: "`" + c.text(value) + "` yields no value to name",
					Primary: diag.Label{Span: names, Text: "there is nothing for this name"},
					Related: []diag.Label{{Span: c.span(value), Text: "this is " + c.holds(x.typ)}},
					Help:    []string{"to act on the error, write `" + c.text(value) + " or { ... }`"},
				})
				x.mode = modeInvalid
			}
		}
		if x.mode != modeInvalid && len(parts) != nl {
			help := placesHelp(len(parts), nl, "name")
			if len(parts) == 1 && nl == 2 {
				help = "write one name: the block runs only when there is a value, so there is nothing left that a second name, as `ok` in Go, could say"
			}
			c.report(diag.Diagnostic{
				Code:    diag.AssignmentCount,
				Message: "`" + c.text(value) + "` holds " + plural(len(parts), "value") + ", but " + thereAre(nl, "name") + " on the left",
				Primary: diag.Label{Span: c.span(value), Text: "this is " + c.holds(x.typ)},
				Related: []diag.Label{{Span: names, Text: plural(nl, "name")}},
				Help:    []string{help},
			})
			x.mode = modeInvalid
		}
	}
	lent := callParts{list: []operand{}}
	if x.mode != modeInvalid {
		// `if _ := x` looks at x where it is, unless the second block gets an error that
		// moves.
		moves := T.Under(x.typ) == types.KindResult && !T.IsCopy(T.Err(x.typ))
		named := moves && n.D != 0
		for i := 0; i < nl; i++ {
			if l := c.tree.ListAt(decl.A, i); c.tree.Node(l).Kind == syntax.NodeIdent && c.tree.Name(l) != "_" {
				named = true
				moves = moves || !T.IsCopy(parts[i])
			}
		}
		switch {
		case c.lendsSeveral(x):
			// What the call lends stays where it is, and each name gets its part.
			call := c.strip(c.tree.ListAt(decl.B, 0))
			if amp {
				call = c.strip(c.operandOf(call))
			}
			c.partsOf(call, call, operand{mode: modeValue, typ: T.Value(x.typ), node: call, lenders: x.lenders})
			lent = c.parts[call]
		case amp && len(parts) > 1:
			c.notYet(c.ampSpan(c.operandOf(c.tree.ListAt(decl.B, 0))), "borrows of the values of a result that holds several", []string{"take the values out without `&`, from a variable of its own"})
			x.mode = modeInvalid
		case x.mode == modeVar && c.lentOpened(c.tree.ListAt(decl.B, 0)):
			// What a call lends stays where it is.
		case !amp && named && T.HasCleanup(x.typ):
			c.keptWhole(x, c.tree.ListAt(decl.B, 0), x.mode == modeVar || x.place, func(name string) string {
				if loop {
					return "`for v := &" + name + " { ... }`"
				}
				return "`if v := &" + name + " { ... }`"
			})
			x.mode = modeInvalid
		case !amp && named && moves && (x.mode == modeVar || x.place):
			// What the value holds is taken out of it.
			if !c.consume(&x, unwrapping) {
				x.mode = modeInvalid
			}
		}
	}
	// The names are in scope in the first block only.
	c.open()
	declared := []int32{}
	for i := 0; i < nl; i++ {
		l := c.tree.ListAt(decl.A, i)
		if c.tree.Node(l).Kind != syntax.NodeIdent {
			c.report(diag.Diagnostic{
				Code:    diag.NoNewVariables,
				Message: "`:=` declares variables, and `" + c.text(l) + "` is not a name",
				Primary: diag.Label{Span: c.span(l), Text: "only names can stand on the left of `:=`"},
			})
			continue
		}
		t := types.Invalid
		if x.mode != modeInvalid {
			t = parts[i]
		}
		if c.tree.Name(l) == "_" {
			// `if _ := x` tests without naming the value (ruling of 2026-12-11).
			c.info.TypeOf[l] = t
			continue
		}
		kind := local{}
		from, whole := c.tree.ListAt(decl.B, 0), x
		if i < len(lent.list) {
			from, whole = lent.first+int32(i), lent.list[i]
		}
		if amp && x.mode != modeInvalid && (len(lent.list) == 0 || whole.mode == modeVar) {
			// A borrow of a slice is a window that can be written through.
			ro := c.sealed(whole.root, from)
			kind = local{borrow: T.Under(t) != types.KindSlice, window: T.Under(t) == types.KindSlice, ro: ro, stands: (nl == 1 || len(lent.list) > 0) && c.ownsSlice(whole, t, from, c.tree.Name(l), ro)}
		}
		if !amp && whole.mode == modeVar && whole.called != 0 && !T.IsCopy(t) {
			// Bound to what the call lends, to read it.
			kind = local{borrow: T.Under(t) != types.KindSlice, window: T.Under(t) == types.KindSlice, ro: true, reads: true}
		}
		obj := c.variable(l, t, kind, from, whole.root)
		declared = append(declared, obj)
	}
	c.stmt(n.C)
	for _, obj := range declared {
		o := c.info.Objects[obj]
		if o.Used || o.Type == types.Invalid || c.keptToBeFreed(o) {
			continue
		}
		// A name that nothing reads: the test was for presence alone.
		d := diag.Diagnostic{
			Code:    diag.UnusedVariable,
			Message: "variable `" + o.Name + "` is declared and never used",
			Primary: diag.Label{Span: c.span(o.Ident), Text: "nothing reads `" + o.Name + "`"},
		}
		value := c.tree.ListAt(decl.B, 0)
		if T.Under(x.typ) == types.KindOptional && nl == 1 {
			asked := value
			if c.isBorrow(value) {
				asked = c.operandOf(value) // the comparison only reads: it takes no `&`
			}
			d.Fixes = []diag.Fix{{Span: c.span(n.B), Replacement: c.tree.Text(asked) + " != none", Text: "to ask only whether a value is there, compare with `none`"}}
		} else {
			d.Fixes = []diag.Fix{{Span: c.span(o.Ident), Replacement: "_", Text: "to test without naming the value, write `_`"}}
		}
		c.report(d)
		c.info.Objects[obj].Used = true
	}
	c.closeScope()
	if n.D == 0 {
		if x.mode != modeInvalid && T.Under(x.typ) == types.KindResult {
			// Without the second block the error would be dropped without a word.
			value := c.tree.ListAt(decl.B, 0)
			end := c.span(n.C).End
			c.report(diag.Diagnostic{
				Code:    diag.IgnoredError,
				Message: "this test has no `else` block, so the error of `" + c.text(value) + "` would be dropped",
				Primary: diag.Label{Span: c.span(value), Text: "this is " + c.a(x.typ) + ": " + c.holds(x.typ)},
				Related: []diag.Label{{Span: source.Span{Start: end - 1, End: end}, Text: "an `else` block is expected here"}},
				Notes:   []string{"a test for presence on a result needs its `else` block, which sees the error as `err`; the only way to discard an error is to write the discard, and an empty `else` block is that"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: " else {\n" + c.indentOf(node) + "}", Text: "add the `else` block; left empty, it discards the error in plain sight", Choice: true}},
			})
		}
		return
	}
	// The second block of a result sees the error as `err`.
	outer := c.gone
	c.gone = []int32{}
	for _, g := range outer {
		c.gone = append(c.gone, g)
	}
	for i := 0; i < nl; i++ {
		if l := c.tree.ListAt(decl.A, i); c.tree.Node(l).Kind == syntax.NodeIdent {
			c.gone = append(c.gone, l)
		}
	}
	c.open()
	if x.mode == modeInvalid || T.Under(x.typ) == types.KindResult {
		o := Object{Kind: ObjVar, Name: "err", Func: c.fn, state: resolved, Used: true}
		if x.mode != modeInvalid {
			o.Type = T.Err(x.typ)
		}
		if amp && x.called == 0 && x.mode != modeInvalid && len(lent.list) == 0 {
			o.Borrow, o.ReadOnly, o.Source, o.From = true, c.sealed(x.root, c.tree.ListAt(decl.B, 0)), x.root, c.tree.ListAt(decl.B, 0)
		}
		obj := c.add(o)
		c.declare(obj)
		c.info.Implicit[node] = obj
	}
	c.stmt(n.D)
	c.closeScope()
	c.gone = outer
}

// alwaysThere words for the loop `for v := x { ... }` the report of an operand that is
// no optional. Where a `range` loop takes such an operand, the word was left out.
func (c *checker) alwaysThere(d *diag.Diagnostic, value int32, x operand) {
	T := &c.info.Types
	d.Primary.Text = "`for v := x` runs while an optional holds a value"
	d.Help = []string{"a loop with a condition declares its variables before a `;`, as in `for i := 0; i < n; i++ { ... }`"}
	over := ""
	switch T.Under(x.typ) {
	case types.KindArray, types.KindSlice:
		over = "the elements of " + c.a(x.typ)
	case types.KindMap:
		over = "the entries of " + c.a(x.typ)
	case types.KindFunc:
		over = "what a function yields"
	default:
		switch {
		case T.IsChan(x.typ) && T.ChanDir(x.typ) != types.ChanSends:
			over = "what comes on the channel"
		case T.IsString(x.typ):
			over = "the characters of a string"
		case T.IsInteger(x.typ):
			over = "the numbers below an integer"
		}
	}
	if over == "" {
		return
	}
	start := c.span(value).Start
	d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: "range ", Text: "to loop over " + over + ", write `range`"}}
	if !T.IsInteger(x.typ) {
		// After `for i := 0` the condition may be what was left out.
		d.Help = []string{}
	}
}

// loopOnResult reports `for v := x { ... }` on a result: the loop would end at the
// first error and drop it.
func (c *checker) loopOnResult(decl syntax.Node, x operand) {
	T := &c.info.Types
	value := c.tree.ListAt(decl.B, 0)
	names := source.Span{Start: c.span(c.tree.ListAt(decl.A, 0)).Start, End: c.span(c.tree.ListAt(decl.A, c.tree.ListLen(decl.A)-1)).End}
	left := c.tree.File.Slice(names)
	d := diag.Diagnostic{
		Code:    diag.IgnoredError,
		Message: "a loop on `" + c.text(value) + "` would end at its first error, and drop it",
		Primary: diag.Label{Span: c.span(value), Text: "this is " + c.a(x.typ) + ": " + c.holds(x.typ)},
		Notes:   []string{"`for v := x { ... }` runs while an optional holds a value, and ends without a word when it holds none; an error is handled, passed on to the caller, or discarded in writing"},
	}
	if T.Under(T.Value(x.typ)) == types.KindOptional {
		d.Help = []string{
			"say in the header what an error does, and the loop runs on the optional that is left: `for " + left + " := " + c.text(value) + " or return { ... }`",
			"or, to end the loop at an error and discard it in writing: `for " + left + " := " + c.text(value) + " or break { ... }`",
		}
	} else {
		d.Help = []string{
			"write the loop without a header, and say in its body what an error does: `for { " + left + " := " + c.text(value) + " or return; ... }`",
			"or, to end the loop at an error and discard it in writing: `for { " + left + " := " + c.text(value) + " or break; ... }`",
		}
	}
	c.report(d)
}

// ---- Errors that are ignored, and values without a zero

// ignoredError reports a call whose result is dropped although it may hold an error.
func (c *checker) ignoredError(node int32, x operand) {
	T := &c.info.Types
	if p := c.carried(x.typ); T.IsParam(p) {
		c.ignoredParam(node, x, p, source.Span{})
		return
	}
	direct := T.Under(x.typ) == types.KindResult
	err := c.a(T.Err(c.carried(x.typ)))
	span := c.span(node)
	d := diag.Diagnostic{
		Code:    diag.IgnoredError,
		Message: "the error of `" + c.text(node) + "` is ignored",
		Primary: diag.Label{Span: span, Text: "this call can fail with " + err + ", and nothing looks at it"},
		Notes:   []string{"an error is handled, passed on to the caller, or discarded in writing; it is never dropped without a trace"},
		Help:    []string{"to handle it here, write `" + c.text(node) + " or { ... }`; inside the block the error is named `err`"},
	}
	if c.tree.Node(c.strip(node)).Kind != syntax.NodeCall {
		d.Primary.Text = "what is left here can still hold " + err + ", and nothing looks at it"
	}
	switch {
	case direct:
	case T.Kind(x.typ) == types.KindTuple:
		d.Primary.Text = "one of the values of this call is `" + c.typeName(c.carried(x.typ)) + "`, which can hold " + err + ", and nothing looks at it"
		d.Help = []string{"to handle it, give the values names and write `or { ... }` after the one that can hold the error"}
	default:
		// A result that may be absent as a whole.
		d.Primary.Text = "this is " + c.a(x.typ) + ": when it is there it can hold " + err + ", and nothing looks at it"
		d.Help = []string{"to handle both, write one `or` for the absence and a second one for the error: `" + c.text(node) + " or { ... } or { ... }`"}
	}
	if f, found := c.declared(c.info.Calls[c.strip(node)]); found && f.Decl != 0 {
		if sig := c.tree.Node(c.tree.Node(f.Decl).B); sig.C != 0 {
			d.Related = []diag.Label{{Span: c.span(sig.C), Text: f.shown() + " is declared with this error type"}}
		}
	}
	if direct && c.orReturn(0, x, true) {
		d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: span.End, End: span.End}, Replacement: " or return", Text: "to pass the error on to the caller, write `or return`"})
	}
	blanks := "_"
	if T.Kind(x.typ) == types.KindTuple {
		for i := 1; i < T.Count(x.typ); i++ {
			blanks += ", _"
		}
	}
	d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: span.Start, End: span.Start}, Replacement: blanks + " = ", Text: "to discard the error on purpose, assign the result to `_`", Choice: true})
	c.report(d)
}

// inResult writes a type as it stands on one side of the `!` of a result type: a
// result there takes parentheses.
func (c *checker) inResult(t types.Type) string {
	if c.info.Types.Kind(t) == types.KindResult {
		return "(" + c.typeName(t) + ")"
	}
	return c.typeName(t)
}

// errNode returns the node that gives a function its error type: what follows the `!`
// of its signature, or the one result whose type is a result under another name.
func (c *checker) errNode(fi int32) int32 {
	f := c.info.Funcs[fi]
	if f.Through != 0 {
		return f.Through
	}
	return c.tree.Node(c.tree.Node(f.Decl).B).C
}

// carried returns the result type whose error is lost when a value of type t is
// dropped: t itself, a result that an optional may hold, or one of several values.
// A type parameter with the constraint `returnable` may stand for a result type, and
// is returned as it is. It returns types.Invalid when t carries no error.
func (c *checker) carried(t types.Type) types.Type {
	T := &c.info.Types
	if T.Kind(t) == types.KindTuple {
		for i := 0; i < T.Count(t); i++ {
			if r := c.carried(T.At(t, i)); r != types.Invalid {
				return r
			}
		}
		return types.Invalid
	}
	switch T.Under(t) {
	case types.KindResult:
		return t
	case types.KindOptional:
		return c.carried(T.Elem(t))
	}
	return T.MayBeResult(t)
}

// ignoredParam reports a value that is dropped although its type is a type parameter
// with the constraint `returnable`, or holds one: what the parameter stands for may be
// a result type, and the error it holds would be lost. keyword is set for the call of a
// `defer` or a `go` statement, and is where that word stands.
func (c *checker) ignoredParam(node int32, x operand, p types.Type, keyword source.Span) {
	T := &c.info.Types
	name, text := "`"+c.typeName(p)+"`", c.text(node)
	span := c.span(node)
	d := diag.Diagnostic{
		Code:    diag.IgnoredError,
		Message: "the value of `" + text + "` is dropped, and it may hold an error",
		Primary: diag.Label{Span: span, Text: "this call gives " + c.a(x.typ) + ", which may stand for a result type, and nothing looks at it"},
		Notes: []string{
			name + " has the constraint `returnable`, which admits result types such as `int ! error`: what it stands for is known where the function is called, and not here",
			"an error is handled, passed on to the caller, or discarded in writing; it is never dropped without a trace",
		},
		Help: []string{"return the value or store it, so that the caller, who knows its type, handles what it holds"},
	}
	switch {
	case c.tree.Node(c.strip(node)).Kind != syntax.NodeCall:
		d.Primary.Text = "what is left here is " + c.a(x.typ) + ", which may stand for a result type, and nothing looks at it"
		if x.typ != p {
			d.Primary.Text = "what is left here is " + c.a(x.typ) + ", and " + name + " may stand for a result type: nothing looks at the error it may hold"
		}
	case T.Kind(x.typ) == types.KindTuple:
		one := p
		for i := 0; i < T.Count(x.typ); i++ {
			if T.MayBeResult(T.At(x.typ, i)) == p {
				one = T.At(x.typ, i)
				break
			}
		}
		d.Primary.Text = "one of the values of this call is " + article(c.typeName(p)) + ", which may stand for a result type, and nothing looks at it"
		if one != p {
			d.Primary.Text = "one of the values of this call is " + c.a(one) + ", and " + name + " may stand for a result type: nothing looks at the error it may hold"
		}
	case x.typ != p:
		d.Primary.Text = "this call gives " + c.a(x.typ) + ", and " + name + " may stand for a result type: nothing looks at the error it may hold"
	}
	if decl := T.Decl(p); decl != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: name + " is declared here, with the constraint " + c.asReturnable(p)})
	}
	blanks := "_"
	if T.Kind(x.typ) == types.KindTuple {
		for i := 1; i < T.Count(x.typ); i++ {
			blanks += ", _"
		}
	}
	if keyword != (source.Span{}) && c.tree.File.Slice(keyword) == "go" {
		d.Message = "the value of `" + text + "` is dropped, and it may hold an error: a goroutine has nobody to return it to"
		d.Related = append(d.Related, diag.Label{Span: keyword, Text: "the function goes on, and does not see what the call returns"})
		d.Help = []string{"to discard the value on purpose, with the error it may hold, start a function literal that says so: `go func() { " + blanks + " = " + text + " }()`"}
		c.report(d)
		return
	}
	if keyword != (source.Span{}) {
		d.Message = "the value of the deferred call `" + text + "` is dropped, and it may hold an error"
		d.Related = append(d.Related, diag.Label{Span: keyword, Text: "the call runs when the function returns, where no statement can take its value"})
		d.Help = []string{"to discard the value on purpose, with the error it may hold, defer a function literal that says so: `defer func() { " + blanks + " = " + text + " }()`"}
		c.report(d)
		return
	}
	d.Fixes = append(d.Fixes, diag.Fix{Span: source.Span{Start: span.Start, End: span.Start}, Replacement: blanks + " = ", Text: "to discard the value on purpose, with the error it may hold, assign it to `_`", Choice: true})
	c.report(d)
}

// noZero reports a place that would start at the zero value of a type that has none.
// what names the place: "variable `s`"; label says what leaves it without a value.
// declared is set for a variable or a named result, which a later version follows to
// its first assignment.
func (c *checker) noZero(at int32, t types.Type, what string, label string, help string, declared bool) {
	T := &c.info.Types
	why := c.a(t) + " holds a type that has no zero value"
	// The closed enum that leaves the type without one, when that is the reason.
	enum := types.Invalid
	switch k := T.Under(t); {
	case T.IsParam(t):
		why = "`" + c.typeName(t) + "` stands for every type its constraint admits, and some of those have no zero value: an owning pointer, a function value, an interface value. The function is checked once, for all of them"
	case c.isEnum(t):
		enum = t
		why = "the zero value of a closed enum is the member with the value 0, and `" + c.typeName(t) + "` has none"
	case T.HasCleanup(t):
		why = "`" + c.typeName(t) + "` has a cleanup method, which runs once for every value of the type: it only ever sees a value that the program made, and none is chosen for it. An optional, `" + c.typeName(t) + "?`, says that there may be none"
	case T.IsCell(t):
		why = "a cell starts as the zero value of what it holds, and " + c.a(T.CellElem(t)) + " has none"
	case T.IsFilled(t):
		why = refAlways(c.typeName(t))
	case k == types.KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			if f := T.Field(t, i); c.fieldNeedsValue(f) {
				why = "its field `" + f.Name + "` is " + c.a(f.Type) + ", which has no zero value"
				if T.Lent(f) {
					why = "its field `" + f.Name + "` borrows " + c.a(f.Type) + ", and there is none that it could refer to"
				} else if c.isEnum(f.Type) {
					enum = f.Type
				}
				break
			}
		}
	case k == types.KindArray:
		why = "its elements are of type `" + c.typeName(T.Elem(t)) + "`, which has no zero value"
		if c.isEnum(T.Elem(t)) {
			enum = T.Elem(t)
		}
	case k == types.KindResult:
		why = "a result is a value or an error, and neither can be chosen for the program"
	case T.IsUnion(t):
		why = "a union holds exactly one of its members, and none of them can be chosen for the program"
	case k == types.KindInterface:
		why = "an interface value holds a value of some type that implements it, and none can be chosen for the program"
	case k == types.KindPointer:
		why = "an owning pointer always points at a value on the heap, and none can be chosen for the program"
	case k == types.KindShared:
		why = "a shared value always leads to the value that it shares, and none can be chosen for the program"
	case k == types.KindChan:
		why = "a channel is made with `make`, and none can be chosen for the program: in Go this would be a nil channel, on which every send and every receive waits for ever"
	case k == types.KindFunc:
		why = "a function value always refers to a function, and none can be chosen for the program"
	}
	d := diag.Diagnostic{
		Code:    diag.NoZeroValue,
		Message: what + " needs a value: `" + c.typeName(t) + "` has no zero value",
		Primary: diag.Label{Span: c.span(at), Text: label},
		Notes:   []string{why},
		Help:    []string{help},
	}
	if T.IsParam(t) {
		d.Message = what + " needs a value: `" + c.typeName(t) + "` may stand for a type that has no zero value"
		if label, found := c.declaredParam(t); found {
			d.Related = append(d.Related, label)
		}
	}
	if enum != types.Invalid {
		if enum != t {
			d.Notes = append(d.Notes, "the zero value of a closed enum is the member with the value 0, and `"+c.typeName(enum)+"` has none")
		}
		d.Notes = append(d.Notes, "the members of `"+c.typeName(enum)+"` are "+c.membersOf(enum))
	}
	if declared {
		d.Notes = append(d.Notes, "this version of cb asks for the value in the declaration; a later version follows a variable to its first assignment")
	}
	c.report(d)
}

// refAlways says why a type of the given name, which is `arena.Ref` or one declared over it, has no
// zero value, and what is written where there may be none.
func refAlways(name string) string {
	return "`" + name + "` always names a value of a Log, and none can be chosen for the program. An optional, `" + name + "?`, says that there may be none, and takes no more room"
}

// entryFromZero reports an update in place of a map entry whose type has no zero value,
// as in `m[k]++`: the update starts from the zero value when the key is missing. A type
// of another package with a cleanup method is left to the rule on its operators, and so is
// one that has no operators, as a struct has none.
func (c *checker) entryFromZero(node int32, place int32, x operand) bool {
	if x.mode != modeMapEntry || !c.needsValue(x.typ) || c.elsewhere(x.typ) >= 0 {
		return false
	}
	switch c.info.Types.Under(x.typ) {
	case types.KindStruct, types.KindShared, types.KindArray, types.KindFunc, types.KindChan:
		return false
	}
	entry := c.text(place)
	c.noZero(place, x.typ, "the entry `"+entry+"`", "`"+c.tree.Node(node).Op.String()+"` starts from the zero value when the key is missing", "change the entry where there is one, and say what happens where there is none: `if e := &"+entry+" { ... } else { "+entry+" = ... }`", false)
	return true
}

// appendFromZero reports `m[k] = append(m[k], ...)` on a map whose entries have no
// zero value. Like `m[k]++`, the form starts from the zero value when the key is
// missing (ruling of 2026-12-11). It has no operator, so the rule holds alike inside
// and outside the package that declares the type.
func (c *checker) appendFromZero(first int32, x operand) bool {
	if x.mode != modeMapEntry || !c.needsValue(x.typ) {
		return false
	}
	entry := c.text(first)
	e := c.spare("e", "entry")
	if c.info.Types.IsShared(x.typ) {
		// The slice behind the entry has other owners, and does not grow under them.
		mine := c.spare("mine", "own")
		c.noZero(first, x.typ, "the entry `"+entry+"`", "`append` starts from the zero value when the key is missing", "what an entry shares never changes: grow a copy and store that, and say what happens where there is no entry: `if "+e+" := "+entry+" { "+mine+" := clone(*"+e+"); "+mine+" = append("+mine+", ...); "+entry+" = shared("+mine+") } else { "+entry+" = shared(...) }`", false)
		return true
	}
	c.noZero(first, x.typ, "the entry `"+entry+"`", "`append` starts from the zero value when the key is missing", "grow the entry where there is one, and say what happens where there is none: `if "+e+" := &"+entry+" { "+e+" = append("+e+", ...) } else { "+entry+" = ... }`", false)
	return true
}

// fieldNeedsValue is needsValue for a field of a struct. A field that borrows starts as a
// window of nothing, an empty map or an absent value, and has no other zero value: there is
// nothing that it could refer to.
func (c *checker) fieldNeedsValue(f types.Field) bool {
	T := &c.info.Types
	if f.Type != types.Invalid && T.Lent(f) {
		return !T.LentBits(f) && T.Under(f.Type) != types.KindOptional
	}
	return c.needsValue(f.Type)
}

// needsValue reports whether a type is known and has no zero value.
func (c *checker) needsValue(t types.Type) bool {
	if t == types.Invalid {
		return false
	}
	c.complete(t)
	return !c.info.Types.HasZero(t)
}

// errorHandled checks the error type of a result type, with a value or without one: it
// is no result type, no type parameter with the constraint `returnable`, and no
// optional of either. An
// error is handled by `or`, whose block may ignore it, and by the `else` of a test for
// presence: an error that may itself hold an error would be lost there without a word.
//
// An error type that mentions a type parameter of a list that is being read waits for
// the list: the constraint that says what the parameter may stand for may come later
// in it.
//
// Before every type of the program is declared, the check waits until they are: whether
// an error may hold an error depends on what its type is declared as.
func (c *checker) errorHandled(err types.Type, errNode int32) bool {
	if c.inList > 0 && c.info.Types.Mentions(err) {
		c.resultsLater = append(c.resultsLater, resultLater{err: err, errNode: errNode, file: c.file})
		return true
	}
	if !c.typesDone {
		c.resultsWait = append(c.resultsWait, resultLater{err: err, errNode: errNode, file: c.file})
		return true
	}
	return c.errorHandledNow(err, errNode)
}

// errorHandledNow is errorHandled where every constraint that the error type mentions
// is known.
func (c *checker) errorHandledNow(err types.Type, errNode int32) bool {
	T := &c.info.Types
	if T.CarriesError(err) {
		// A result type, or an optional of one, written as the error.
		name := "`" + c.typeName(err) + "`"
		is := name + " is a result type"
		if T.Under(err) != types.KindResult {
			is = name + " may hold a result"
		}
		c.report(diag.Diagnostic{
			Code:    diag.IndistinctResult,
			Message: is + ", and cannot be the error of a result type",
			Primary: diag.Label{Span: c.span(errNode), Text: "an error of this type may hold an error of its own"},
			Notes:   []string{"an error is handled by `or`, and the block that handles it may ignore it: one that holds an error of its own would be lost there without a trace"},
			Help: []string{
				"give the error a type of its own that says what went wrong, as in `type Failure struct { ... }`",
				"to pass a result on as it is, make it the value: a result as the value is handled after the error of the result that holds it",
			},
		})
		return false
	}
	p := T.MayBeResult(err)
	if p == types.Invalid {
		return true
	}
	name := "`" + c.typeName(p) + "`"
	d := diag.Diagnostic{
		Code:    diag.IndistinctResult,
		Message: name + " may stand for a result type, and cannot be the error of a result type",
		Primary: diag.Label{Span: c.span(errNode), Text: "an error of this type may hold an error of its own"},
		Notes: []string{
			name + " has the constraint `returnable`, which admits result types such as `int ! error`",
			"an error is handled by `or`, and the block that handles it may ignore it: one that holds an error of its own would be lost there without a trace",
		},
		Help: []string{"give the " + name + " back as a value: alone, as the result `" + c.typeName(p) + "`, or beside the other values"},
	}
	if decl := T.Decl(p); decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: name + " is declared here, with the constraint " + c.asReturnable(p)}}
	}
	c.report(d)
	return false
}

// distinct checks that the value and the error of a result type can be told apart: no
// expression may be assignable to both. A type parameter with the constraint
// `returnable` is not the value: it may stand for a result type whose own error is the
// error. As the error it is refused by errorHandled, which is asked first.
//
// A result type that mentions a type parameter of a list that is being read waits for
// the list, as its error does, and so does every result type for the types of the program:
// what can be stored where depends on what a type is declared as, and on the methods
// that it has. One that is refused then is a type of the program already: indistinct has
// it, so that no later message is about the same mistake.
func (c *checker) distinct(value types.Type, err types.Type, valueNode int32, errNode int32) bool {
	later := resultLater{value: value, err: err, valueNode: valueNode, errNode: errNode, whole: true, file: c.file}
	if c.inList > 0 && (c.info.Types.Mentions(value) || c.info.Types.Mentions(err)) {
		c.resultsLater = append(c.resultsLater, later)
		return true
	}
	if !c.typesDone {
		c.resultsWait = append(c.resultsWait, later)
		return true
	}
	return c.distinctNow(value, err, valueNode, errNode)
}

// distinctNow is distinct where every constraint that the two types mention is known.
func (c *checker) distinctNow(value types.Type, err types.Type, valueNode int32, errNode int32) bool {
	T := &c.info.Types
	if !c.errorHandledNow(err, errNode) {
		return false
	}
	for _, t := range []types.Type{value} {
		p := T.MayBeResult(t)
		if p == types.Invalid {
			continue
		}
		name := "`" + c.typeName(p) + "`"
		whole := "`" + c.inResult(value) + " ! " + c.inResult(err) + "`"
		d := diag.Diagnostic{
			Code:    diag.IndistinctResult,
			Message: "the value and the error of " + whole + " cannot be told apart for every type " + name + " stands for",
			Primary: diag.Label{Span: source.Span{Start: c.span(valueNode).Start, End: c.span(errNode).End}, Text: name + " may stand for a result type such as `int ! " + c.inResult(err) + "`: " + c.a(err) + " would then be an error of the value as well"},
			Notes: []string{
				name + " has the constraint `returnable`, which admits result types",
				"where a `T ! E` is expected, a `T` is the value and an `E` is the error, with no keyword to say which; so neither type may be assignable to the other",
			},
			Help: []string{
				"write " + name + " alone: the caller, who knows what it stands for, handles the error it may hold",
				"where the function can fail by itself, give the " + name + " back inside a value of its own, such as a struct with one field of type " + name + ", or beside another value: either is told apart from the error whatever " + name + " stands for",
				"or give " + name + " the constraint `any`, which admits no result type",
			},
		}
		if decl := T.Decl(p); decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: name + " is declared here, with the constraint " + c.asReturnable(p)}}
		}
		c.report(d)
		return false
	}
	forward, backward := c.way(typed(value), err), c.way(typed(err), value)
	if forward.state == wayNone && backward.state == wayNone {
		return true
	}
	d := diag.Diagnostic{
		Code:    diag.IndistinctResult,
		Message: "the value and the error of `" + c.inResult(value) + " ! " + c.inResult(err) + "` cannot be told apart",
		Primary: diag.Label{Span: source.Span{Start: c.span(valueNode).Start, End: c.span(errNode).End}, Text: c.a(err) + " can be stored where " + c.a(value) + " is expected"},
		Notes:   []string{"where a `T ! E` is expected, a `T` is the value and an `E` is the error, with no keyword to say which; so neither type may be assignable to the other"},
		Help:    []string{"give the error a type of its own, as in `type Failure struct { ... }`"},
	}
	if value == err {
		d.Primary.Text = "the value and the error have the same type"
	} else if forward.state != wayNone {
		d.Primary.Text = c.a(value) + " can be stored where " + c.a(err) + " is expected"
	}
	if value != err && T.IsDynamic(value) && backward.state != wayNone {
		d.Help = []string{"say what the value can be with a type that an error is not: a struct that holds the `" + c.typeName(value) + "`, or a union that lists the types it may have"}
	}
	c.report(d)
	return false
}

// ---- Returning from a function that can fail

// orPassedOn writes `return f(x)` again as `return f(x) or return`, for a call whose several values
// borrow: the values are then returned one by one, and the error is passed on. x is what the call
// is, and has the type of the result of the function around it.
func (c *checker) orPassedOn(value int32, x operand) (int32, operand) {
	T := &c.info.Types
	span, call := c.span(value), c.strip(value)
	to := c.addNode(syntax.Node{Kind: syntax.NodeReturn, Span: source.Span{Start: span.End, End: span.End}, A: c.addList([]int32{})})
	or := c.addNode(syntax.Node{Kind: syntax.NodeOr, Span: span, A: value, C: to})
	c.info.Aux[or] = int32(OrEnds)
	c.info.TypeOf[or] = T.Value(x.typ)
	return or, c.partsOf(or, call, operand{mode: modeValue, typ: T.Value(x.typ), node: or, lenders: x.lenders})
}

// returnResult checks a `return` in a function declared with `! E`.
func (c *checker) returnResult(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	fn := c.returnsFrom()
	f := c.info.Funcs[fn]
	count, results := c.tree.ListLen(n.A), len(f.Results)
	whole := c.results(fn)
	promises := func() string {
		switch results {
		case 0:
			return "nothing, or an error"
		case 1:
			return "1 value, or an error"
		}
		return strconv.Itoa(results) + " values, or an error"
	}
	declared := c.span(c.errNode(fn))
	if results > 0 && f.Through == 0 {
		declared.Start = c.resultsSpan(fn).Start
	}
	switch {
	case count == 0:
		if results == 0 || c.info.Objects[f.Results[0]].Name != "" {
			return // success, with the named results as they stand
		}
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "this `return` gives nothing, but " + f.shown() + " returns " + promises(),
			Primary: diag.Label{Span: n.Span, Text: "a value or an error is missing"},
			Related: []diag.Label{{Span: declared, Text: f.shown() + " promises this"}},
		})
	case count == 1 && results == 0 && c.isNil(c.tree.ListAt(n.A, 0)):
		// Go's `return nil`: no error.
		value := c.span(c.tree.ListAt(n.A, 0))
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "this `return` says \"no error\" with `nil`, which comeback does not have",
			Primary: diag.Label{Span: value, Text: "a `return` without a value is success"},
			Related: []diag.Label{{Span: declared, Text: f.shown() + " returns nothing, or an error"}},
			Notes:   []string{"in Go a function that can fail returns an error value, and `nil` says that there is none; in comeback the function either succeeds or returns an error, so success needs no word"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: n.Span.Start + len("return"), End: value.End}, Replacement: "", Text: "return without a value"}},
		})
	case count == 1:
		value := c.tree.ListAt(n.A, 0)
		if results == 1 {
			// The one value of a function that may fail: what is expected of a
			// function literal, or of a function with type parameters, is the
			// type of the result.
			c.expects(value, c.info.Objects[f.Results[0]].Type, "the result of "+f.shown())
		}
		outer, outerTo := c.returning, c.returningTo
		if results == 1 {
			c.returning, c.returningTo = c.strip(value), c.info.Objects[f.Results[0]].Type
		}
		defer func() { c.returning, c.returningTo = outer, outerTo }()
		if results > 1 {
			c.returnedWhole = c.strip(value)
		}
		x := c.expr(value)
		c.returnedWhole = 0
		if x.parts != 0 && results > 1 || whole.mode != modeInvalid && c.lendsSeveral(x) && x.typ == whole.typ {
			if x.parts == 0 {
				value, x = c.orPassedOn(value, x)
			}
			if parts, ok := c.partsFor(x, results, 0, 0); ok {
				n.A = parts
				c.tree.Nodes[node] = n
				c.returnStmt(node)
				return
			}
		}
		if results == 1 && !c.expected(&x, c.info.Objects[f.Results[0]].Type, "the result of "+f.shown()) {
			return
		}
		if x.mode == modeValue && T.Kind(x.typ) == types.KindTuple && T.Count(x.typ) == results && results > 1 {
			// The values of a call become the values of this function.
			for i := 0; i < results; i++ {
				c.assignable(T.At(x.typ, i), c.info.Objects[f.Results[i]].Type, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", "result "+strconv.Itoa(i+1)+" of "+f.shown(), c.resultNode(fn, i))
			}
			return
		}
		if whole.mode == modeInvalid {
			if x.mode != modeNone {
				c.single(&x)
				c.defaultType(&x)
			}
			return
		}
		if results != 1 && x.mode != modeInvalid && x.mode != modeNoValue {
			// One expression can only be the error here, or a whole result of the same type.
			probe := x
			if probe.mode != modeNone {
				c.single(&probe)
			}
			if probe.mode == modeInvalid {
				return
			}
			if c.way(probe, whole.typ).state == wayNone {
				c.defaultType(&probe)
				if probe.mode == modeInvalid {
					return
				}
				d := diag.Diagnostic{
					Code:    diag.WrongResultCount,
					Message: f.shown() + " returns " + promises() + ", and `" + c.text(value) + "` is neither",
					Primary: diag.Label{Span: c.span(value), Text: "this is " + c.kindOf(probe) + ", not " + c.a(f.Err)},
					Related: []diag.Label{{Span: declared, Text: f.shown() + " promises this"}},
				}
				if results == 0 {
					d.Help = []string{"a `return` without a value is success; to fail, return " + c.a(f.Err)}
				}
				c.report(d)
				return
			}
			x = probe
		}
		context := "the result of " + f.shown()
		before := x
		c.assign(&x, whole.typ, context, 0)
		c.noWindow(x, "returned")
		c.given(before, &x, "returned")
	case count == results:
		for i := 0; i < count; i++ {
			c.nth, c.returned = i, c.strip(c.tree.ListAt(n.A, i))
			if results > 1 && c.info.LendsAt(f, i) {
				c.returnPlace(c.tree.ListAt(n.A, i), fn)
				continue
			}
			c.expects(c.tree.ListAt(n.A, i), c.info.Objects[f.Results[i]].Type, "result "+strconv.Itoa(i+1)+" of "+f.shown())
			x := c.expr(c.tree.ListAt(n.A, i))
			before := x
			c.assign(&x, c.info.Objects[f.Results[i]].Type, "result "+strconv.Itoa(i+1)+" of "+f.shown(), c.resultNode(fn, i))
			c.noWindow(x, "returned")
			c.given(before, &x, "returned")
		}
	default:
		// Go returns a value and an error side by side: `return n, nil` for success and
		// `return 0, err` for failure. Each gets a message of its own, and a `nil`
		// among the values is not reported a second time as a name nothing declares.
		first, last := c.tree.ListAt(n.A, 0), c.tree.ListAt(n.A, count-1)
		together := count == results+1 && whole.mode != modeInvalid
		fails := false
		for i := 0; i < count; i++ {
			at := c.tree.ListAt(n.A, i)
			if c.isNil(at) {
				continue
			}
			x := c.expr(at)
			if x.mode == modeNone {
				continue
			}
			c.single(&x)
			if at == last && together && x.mode != modeInvalid && x.mode != modeNoValue {
				fails = c.way(x, f.Err).state != wayNone
			}
			c.defaultType(&x)
		}
		before := c.span(c.tree.ListAt(n.A, count-2))
		if together && c.isNil(last) {
			c.report(diag.Diagnostic{
				Code:    diag.WrongResultCount,
				Message: "this `return` says \"no error\" with `nil`, which comeback does not have",
				Primary: diag.Label{Span: c.span(last), Text: "returning " + pick(results == 1, "the value", "the values") + " alone is success"},
				Related: []diag.Label{{Span: declared, Text: f.shown() + " returns " + promises() + ": never both"}},
				Notes:   []string{"in Go a function returns its values and an error side by side, and `nil` says that there is no error; in comeback the result is one or the other, so success needs no word"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: before.End, End: c.span(last).End}, Replacement: "", Text: "return " + pick(results == 1, "the value", "the values") + " alone"}},
			})
			return
		}
		if fails {
			values := source.Span{Start: c.span(first).Start, End: before.End}
			c.report(diag.Diagnostic{
				Code:    diag.WrongResultCount,
				Message: f.shown() + " returns " + promises() + ", but this `return` gives both",
				Primary: diag.Label{Span: values, Text: "nobody would see " + pick(results == 1, "this value", "these values") + ": the error is all that is returned"},
				Related: []diag.Label{{Span: declared, Text: f.shown() + " promises this"}, {Span: c.span(last), Text: "this is the error"}},
				Notes:   []string{"in Go a function that fails returns a value beside the error, which the caller is trusted to ignore; in comeback the result is one or the other, and there is nothing to ignore"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: values.Start, End: c.span(last).Start}, Replacement: "", Text: "return the error alone"}},
			})
			return
		}
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: f.shown() + " returns " + promises() + ", but this `return` gives " + plural(count, "value"),
			Primary: diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: plural(count, "value")},
			Related: []diag.Label{{Span: declared, Text: f.shown() + " promises this"}},
		})
	}
}

// isNil reports whether an expression is Go's `nil`, which no declaration of the
// program gives another meaning.
func (c *checker) isNil(node int32) bool {
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeIdent && c.tree.Name(node) == "nil" && c.lookup("nil") == 0
}

// pick returns one of two texts.
func pick(first bool, a string, b string) string {
	if first {
		return a
	}
	return b
}

// discard checks an operand whose value goes nowhere, after a mistake that has been
// reported: nothing more is said about a `none` that has no type there.
func (c *checker) discard(x *operand) {
	if x.mode == modeNone {
		x.mode = modeInvalid
		return
	}
	c.single(x)
	c.defaultType(x)
}

// a returns the name of a type with its article, for a message: "an `int`".
func (c *checker) a(t types.Type) string {
	return article(c.typeName(t))
}

// article puts a name in a message with its article: "an `int`", "a `User`".
func article(name string) string {
	return types.Article(name)
}

// absentPlace reports `x++` or `x += y` on a place whose value may be absent, where the value
// would do there. node is the statement. y is what is on the right, and invalid for the first
// form, which has nothing there.
func (c *checker) absentPlace(node int32, x operand, y operand) bool {
	n := c.tree.Node(node)
	if !c.wraps(x.typ) || !c.changedBy(n.Op, c.inside(x.typ), y) {
		return false
	}
	x.node = n.A
	if n.Kind == syntax.NodeAssign {
		x.node = c.tree.ListAt(n.A, 0)
	}
	text := c.text(x.node)
	c.changesAbsent(x, "`"+n.Op.String()+"` changes `"+text+"` in place, and `"+text+"` "+c.lost(x.typ))
	return true
}

// changedBy reports whether a value of a type can be changed by `x++`, which has no y, or by
// `x op= y`.
func (c *checker) changedBy(op syntax.Kind, t types.Type, y operand) bool {
	T := &c.info.Types
	for c.wraps(t) {
		t = c.inside(t) // as in an `(int?)?`, where the next `or` is told next
	}
	switch {
	case t == types.Invalid:
		return false
	case y.mode == modeInvalid:
		return T.IsNumeric(t)
	}
	other := y
	if c.wraps(other.typ) && c.inside(other.typ) != types.Invalid {
		other = typed(c.inside(other.typ)) // told next
	}
	switch op {
	case syntax.ShlAssign, syntax.ShrAssign:
		return T.IsInteger(t) && T.IsInteger(other.typ)
	case syntax.RemAssign, syntax.AndAssign, syntax.OrAssign, syntax.XorAssign, syntax.AndNotAssign:
		return T.IsInteger(t) && c.unifies(typed(t), other, false)
	}
	return (T.IsNumeric(t) || op == syntax.AddAssign && T.IsString(t)) && c.unifies(typed(t), other, false)
}
