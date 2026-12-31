package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds what the checker says of a value whose type is a type parameter. An
// operation on such a value is allowed when every type the parameter may stand for
// allows it: the type table answers that for each question the checker asks, and what
// is here turns a refusal into a message in terms of the type parameter.

// What an operation needs of the type of its operand.
const (
	needAdds    uint8 = iota + 1 // `+`: numbers and strings
	needNumber                   // numbers
	needInteger                  // integers
	needBoolean                  // booleans
	needOrder                    // `<`: numbers, strings, closed enums
	needEqual                    // `==`
)

// needOf says what a binary or a unary operator needs of its operands.
func needOf(op syntax.Kind, unary bool) uint8 {
	switch op {
	case syntax.Add:
		if unary {
			return needNumber
		}
		return needAdds
	case syntax.Sub, syntax.Mul, syntax.Quo:
		return needNumber
	case syntax.Rem, syntax.And, syntax.Or, syntax.AndNot, syntax.Shl, syntax.Shr:
		return needInteger
	case syntax.Xor:
		return needInteger
	case syntax.LogicalAnd, syntax.LogicalOr, syntax.Not:
		return needBoolean
	case syntax.Equal, syntax.NotEqual:
		return needEqual
	case syntax.Less, syntax.LessEqual, syntax.Greater, syntax.GreaterEqual:
		return needOrder
	}
	return 0
}

// meets reports whether a type has what an operation needs.
func (c *checker) meets(t types.Type, need uint8) bool {
	T := &c.info.Types
	switch need {
	case needAdds:
		return T.Adds(t)
	case needNumber:
		return T.IsNumeric(t)
	case needInteger:
		return T.IsInteger(t)
	case needBoolean:
		return T.IsBoolean(t)
	case needOrder:
		return T.Ordered(t)
	case needEqual:
		return T.Comparable(t)
	}
	return true
}

// forEvery adds, to the message on an operation that a type parameter does not allow,
// the type of its set that lacks the operation and the constraint that would allow it.
// It does nothing for a type that is no type parameter.
func (c *checker) forEvery(d *diag.Diagnostic, typ types.Type, need uint8) {
	T := &c.info.Types
	if typ == types.Invalid || T.Under(typ) != types.KindParam || need == 0 {
		return
	}
	p := T.Underlying(typ)
	name := c.typeName(p)
	works, such := "", ""
	switch need {
	case needAdds:
		works, such = "numbers and strings", "~int | ~float64 | ~string"
	case needNumber:
		works, such = "numbers", "~int | ~float64"
	case needInteger:
		works, such = "integers", "~int | ~uint"
	case needBoolean:
		works, such = "booleans", "~bool"
	case needOrder:
		works, such = "numbers and strings", "~int | ~float64 | ~string"
	case needEqual:
		works = "types that can be compared"
	}
	set, known := T.StandsFor(p)
	found := false
	for _, each := range set {
		if known && !found && !c.meets(each, need) {
			d.Notes = append(d.Notes, "`"+name+"` may stand for "+c.a(each)+", or for a type declared as one, and the operation works on "+works)
			found = true
		}
	}
	if !found {
		d.Notes = append(d.Notes, "`"+name+"` may stand for any type that its constraint admits, and the operation works on "+works)
	}
	d.Notes = append(d.Notes, "an operation on a value of a type parameter is allowed when every type the parameter may stand for allows it: the function is checked once, for all of them")
	switch {
	case need == needEqual:
		d.Help = append(d.Help, "give `"+name+"` the constraint `comparable`"+c.howGiven(typ))
	case !known:
		d.Help = append(d.Help, "give `"+name+"` a constraint that lists the types the operation works on, such as `"+such+"`")
	}
	if label, ok := c.declaredParam(p); ok {
		d.Related = append(d.Related, label)
	}
}

// constantForEvery says, in the message on a constant that meets a value of a type
// parameter, which type of the parameter's set the constant is no value of, and with
// declared where the parameter is declared. It reports whether the message is about
// such a pair.
func (c *checker) constantForEvery(d *diag.Diagnostic, constant operand, typ types.Type, declared bool) bool {
	T := &c.info.Types
	if constant.mode == modeNone || typ == types.Invalid || !T.IsUntyped(constant.typ) || constant.typ == types.UntypedNull || T.Under(typ) != types.KindParam {
		return false
	}
	p := T.Underlying(typ)
	name, text := c.typeName(p), c.text(constant.node)
	set, known := T.StandsFor(p)
	found := false
	for _, each := range set {
		if known && !found && !c.fitsKind(constant.typ, each) {
			d.Notes = []string{"`" + name + "` may stand for " + c.a(each) + ", or for a type declared as one, and `" + text + "` is no value of such a type"}
			found = true
		}
	}
	if !found {
		d.Notes = []string{"`" + name + "` may stand for any type that its constraint admits, and `" + text + "` is a value of only some of them"}
	}
	d.Notes = append(d.Notes, "a constant goes with a value of a type parameter when it is a value of every type the parameter may stand for: the function is checked once, for all of them")
	if !known {
		d.Help = append(d.Help, "give `"+name+"` a constraint that lists types `"+text+"` is a value of, such as `"+pick(constant.typ == types.UntypedString, "~string", pick(constant.typ == types.UntypedBool, "~bool", "~int | ~float64"))+"`")
	}
	if label, ok := c.declaredParam(p); ok && declared {
		d.Related = append(d.Related, label)
	}
	return true
}

// eachConverts adds, to the message on a conversion that involves a type parameter, the
// types that do not convert: a conversion is allowed when every type the one side may
// stand for converts to every type of the other.
func (c *checker) eachConverts(d *diag.Diagnostic, from types.Type, to types.Type) {
	T := &c.info.Types
	if from == types.Invalid || to == types.Invalid || (T.Under(from) != types.KindParam && T.Under(to) != types.KindParam) {
		return
	}
	said := false
	a, knownA := T.StandsFor(from)
	b, knownB := T.StandsFor(to)
	for _, p := range []types.Type{from, to} {
		if _, known := T.StandsFor(p); !known && !said {
			d.Notes = append(d.Notes, "`"+c.typeName(p)+"` may stand for any type that its constraint admits, and not every type converts")
			// The example goes by the other side: a number is not converted to text.
			other, such := to, ", such as `~int | ~float64`"
			if p == to {
				other = from
			}
			switch {
			case T.IsString(other):
				such = ", such as `~string`"
			case T.Under(other) != types.KindParam && !T.IsNumeric(other):
				such = ""
			}
			d.Help = append(d.Help, "give `"+c.typeName(p)+"` a constraint that lists types which convert"+such)
			said = true
		}
	}
	for _, x := range a {
		for _, y := range b {
			if said || !knownA || !knownB || T.ConvertsUnderName(x, y) {
				continue
			}
			left, right := c.a(x), c.a(y)
			if T.Under(from) == types.KindParam {
				left = "`" + c.typeName(from) + "` may stand for " + c.a(x)
			}
			if T.Under(to) == types.KindParam {
				right = c.a(y) + ", which `" + c.typeName(to) + "` may stand for"
			}
			if T.ConvertibleTo(x, y) {
				// The two convert, by the step of a function, which is taken by no type
				// parameter: each type of the set is only seen under another name.
				step := left + ", which becomes " + c.a(y) + " only by the step of a function to a type that asks its callers for more"
				if T.Under(to) == types.KindParam {
					step += ", and `" + c.typeName(to) + "` may stand for " + c.a(y)
				}
				d.Notes = append(d.Notes, step+": a type parameter takes no such step, at the top or in what an optional holds")
			} else {
				d.Notes = append(d.Notes, left+", which does not convert to "+right)
			}
			said = true
		}
	}
	d.Notes = append(d.Notes, "a conversion that involves a type parameter is allowed when every type it may stand for converts: the function is checked once, for all of them")
	shown := types.Invalid
	for _, p := range []types.Type{from, to} {
		u := T.Underlying(p)
		if label, ok := c.declaredParam(u); ok && T.Under(p) == types.KindParam && u != shown {
			d.Related = append(d.Related, label)
			shown = u
		}
	}
}

// shortest returns the length of the shortest array among the types a type parameter
// stands for, with the words that name it, and -1 when it stands for no array.
func (c *checker) shortest(t types.Type) (int64, string) {
	T := &c.info.Types
	set, known := T.StandsFor(t)
	length, of := int64(-1), ""
	if !known {
		return length, of
	}
	for _, each := range set {
		if T.Under(each) != types.KindArray {
			continue
		}
		if n := T.Len(T.Underlying(each)); length < 0 || n < length {
			length, of = n, "`"+c.typeName(each)+"`, which `"+c.typeName(t)+"` may stand for and which is an array of "+elements(n)
		}
	}
	return length, of
}

// onlyRead reports, and returns true for, a place that is lent for writing and is an
// index that only reads: a byte of a string, or an element of a value of a type
// parameter whose types are built in more than one way. Such an index gives the
// element and no place that holds it. action starts the message: "`&s[0]` lends for
// writing what", "`Set` changes its receiver, and `x[0]`".
func (c *checker) onlyRead(node int32, action string) bool {
	T := &c.info.Types
	at := c.strip(node)
	for {
		n := c.tree.Node(at)
		switch n.Kind {
		case syntax.NodeSelector:
			if c.info.Selections[c.info.Sel[at]].Kind != types.FieldSel {
				return false
			}
			at = c.strip(n.A)
			continue
		case syntax.NodeIndex:
			base := c.info.TypeOf[c.strip(n.A)]
			if base == types.Invalid {
				return false
			}
			switch T.Under(base) {
			case types.KindArray:
				at = c.strip(n.A)
				continue
			case types.KindString:
				c.report(diag.Diagnostic{
					Code:    diag.ReadOnly,
					Message: action + " is a byte read out of a string",
					Primary: diag.Label{Span: c.span(at), Text: "this reads a byte of `" + c.text(n.A) + "`, and is no place in it"},
					Notes:   []string{"a string is never changed: it is shared as it is, by every value that was made from it. An index on a string gives the byte, and nothing can be written through it"},
					Help:    []string{"to change the bytes, work on a `[]byte`: `b := []byte(" + c.text(n.A) + ")`; to change a copy of the one byte, put it in a variable and lend that"},
				})
				return true
			case types.KindParam:
				name := c.typeName(base)
				d := diag.Diagnostic{
					Code:    diag.ReadOnly,
					Message: action + " is an element read out of " + c.a(base),
					Primary: diag.Label{Span: c.span(at), Text: "an index on " + c.a(base) + " only reads"},
					Notes:   []string{"the types that `" + name + "` may stand for are built in more than one way, so an index gives the element and no place that holds it: for one type that place could be written, and for another, as a string, it could not"},
					Help:    []string{"give `" + name + "` a constraint with one underlying type, such as `~[]" + c.typeName(c.info.TypeOf[at]) + "`: an index is then a place, as it is on that type"},
				}
				if label, ok := c.declaredParam(base); ok {
					d.Related = append(d.Related, label)
				}
				c.report(d)
				return true
			}
		}
		return false
	}
}

// needsDefault reports a `switch` without a `default` on a value of a type parameter
// that may stand for a closed enum: a switch on a closed enum names every member or
// has a `default`, and which members there are is known for each use only.
func (c *checker) needsDefault(node int32, tag int32, t types.Type) {
	T := &c.info.Types
	if T.Under(t) != types.KindParam {
		return
	}
	if set, known := T.StandsFor(t); known {
		enum := false
		for _, each := range set {
			enum = enum || c.isEnum(each)
		}
		if !enum {
			return
		}
	}
	name := c.typeName(t)
	n := c.tree.Node(node)
	d := diag.Diagnostic{
		Code:    diag.EnumSwitch,
		Message: "this `switch` on " + c.a(t) + " needs a `default`: `" + name + "` may stand for a closed enum",
		Primary: diag.Label{Span: c.span(tag), Text: "this is " + c.a(t) + ", a type parameter"},
		Notes:   []string{"a `switch` on a closed enum has a case for every member, or a `default`. The function is checked once, for every type `" + name + "` may stand for, and which members a closed enum has is known for each use only"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: c.lineStart(n.Span.End - 1), End: c.lineStart(n.Span.End - 1)}, Replacement: c.indentOf(node) + "default:\n", Text: "add a `default`", Choice: true}},
	}
	if label, ok := c.declaredParam(t); ok {
		d.Related = append(d.Related, label)
	}
	c.report(d)
}

// oneValue rewrites a message that says a value is always there for a value of a type
// parameter without one underlying type: the parameter may stand for an optional, and
// the body, which is checked once, still handles its value as one value.
func (c *checker) oneValue(d *diag.Diagnostic, node int32, typ types.Type) {
	T := &c.info.Types
	if T.Under(typ) != types.KindParam {
		return
	}
	name := c.typeName(typ)
	d.Message = "`" + c.text(node) + "` is of the type parameter `" + name + "`, and a value of a type parameter is not asked whether it is there"
	if constraint := T.ParamConstraint(typ); constraint != types.Invalid && T.NumTerms(constraint) > 0 {
		listed := false
		for i := 0; i < T.NumTerms(constraint); i++ {
			if k := T.Under(T.TermAt(constraint, i).Type); k == types.KindOptional || k == types.KindResult || k == types.KindParam {
				listed = true
			}
		}
		if !listed {
			// Every type that the constraint lists is known, and none may be absent.
			d.Notes = append(d.Notes, "the constraint of `"+name+"` lists no optional type: whatever `"+name+"` stands for, "+article(name)+" is one value, which is always there")
			if label, ok := c.declaredParam(typ); ok {
				d.Related = append(d.Related, label)
			}
			return
		}
	}
	for i := range d.Related {
		// What the parameter stands for is not known: the label says no more than that.
		if strings.HasSuffix(d.Related[i].Text, "which is neither an optional nor a result") {
			d.Related[i].Text = "this is of type `" + name + "`, which is not known to be an optional or a result"
		}
	}
	kinds := "an optional type and for one that is none"
	if T.MayBeResult(typ) != types.Invalid {
		kinds = "an optional type, for a result type and for one that is neither"
	}
	d.Notes = append(d.Notes, "`"+name+"` may stand for "+kinds+", and the function is checked once, for every type `"+name+"` may stand for: in it "+article(name)+" is one value, whatever it holds")
	d.Help = append(d.Help, "to take a value that may be missing, give the parameter the type `"+name+"?`")
	if label, ok := c.declaredParam(typ); ok {
		d.Related = append(d.Related, label)
	}
}

// An unsizedCall is an expression that would be a constant for a type that is known
// and is none for a type parameter: a call of `unsafe.Sizeof`, `Alignof` or `Offsetof`
// whose answer depends on one, or a constant converted to one. node is the expression
// and of the type it asks about, or converts to. field says that the call asks where a
// field lies, and conv that the expression is a conversion.
type unsizedCall struct {
	node  int32
	of    types.Type
	field bool
	conv  bool
}

// unsizedIn adds, to a message on a value that should be a constant, why a call of
// `unsafe.Sizeof` and the like inside it is none: it asks about a type parameter.
func (c *checker) unsizedIn(d *diag.Diagnostic, node int32) {
	within := c.span(node)
	for _, u := range c.unsized {
		at := c.span(u.node)
		if at.Start < within.Start || at.End > within.End {
			continue
		}
		if u.conv {
			d.Notes = append(d.Notes, "`"+c.text(u.node)+"` is no constant here: a constant converted to a type parameter is a value, made when the program runs for the type that stands for `"+c.typeName(u.of)+"`")
			d.Help = []string{"keep the constant without the conversion, and convert where it is used"}
			return
		}
		what := "what " + c.a(u.of) + " takes"
		if u.field {
			what = "where a field of " + c.a(u.of) + " lies"
		}
		d.Notes = append(d.Notes, "`"+c.text(u.node)+"` is no constant here: "+what+" is known for each use of the function, and the function is checked once, for every type its type parameters may stand for")
		d.Help = []string{"compute with it when the program runs, in a variable; a size that must be a constant needs a type that is known here"}
		return
	}
}

// declaredParam returns the label that shows where a type parameter is declared, with
// its constraint.
func (c *checker) declaredParam(p types.Type) (diag.Label, bool) {
	T := &c.info.Types
	decl := T.Decl(p)
	if decl == 0 {
		return diag.Label{}, false
	}
	name := c.typeName(p)
	label := diag.Label{Span: c.span(decl), Text: "`" + name + "` is declared here"}
	if constraint := T.ParamConstraint(p); constraint != types.Invalid {
		label.Text = "`" + name + "` is declared here, with the constraint `" + c.constraintName(constraint) + "`"
	}
	if declared := T.Name(p); declared != name && declared != "" {
		// A method whose receiver gives the type parameter a name of its own.
		label.Text = "`" + name + "` is the name that the receiver gives `" + declared + "`, which is declared here"
		if constraint := T.ParamConstraint(p); constraint != types.Invalid {
			label.Text += ", with the constraint `" + c.constraintName(constraint) + "`"
		}
	}
	return label, true
}

// shapeless adds, to the message on an operation that looks inside a value of a type
// parameter, why the types of its set do not allow it and the constraint that would.
// op names the operation ("an index", "`len`"), such is a constraint that allows it,
// and reason, when it is not empty, is what the caller found out about the set. It
// does nothing for a type that is no type parameter.
func (c *checker) shapeless(d *diag.Diagnostic, typ types.Type, op string, such string, reason string) {
	T := &c.info.Types
	if typ == types.Invalid || !T.IsParam(typ) {
		return
	}
	name := c.typeName(typ)
	once := "the function is checked once, for every type `" + name + "` may stand for: " + strings.TrimSuffix(op, " from") + " is allowed when all of them have one underlying type, and that type allows it"
	set, known := T.StandsFor(typ)
	core := T.Core(typ)
	switch {
	case reason != "":
		// The caller knows more than how the types are built.
		d.Notes = append(d.Notes, reason)
		if such != "" {
			d.Help = append(d.Help, "give `"+name+"` a constraint with one underlying type, such as `"+such+"`: "+op+" then does all that it does on that type")
		}
	case core != types.Invalid:
		d.Notes = append(d.Notes, "every type that `"+name+"` may stand for has the underlying type `"+c.typeName(core)+"`")
	case !known:
		d.Notes = append(d.Notes, "`"+name+"` may stand for any type that its constraint admits, and nothing says how those types are built", once)
		d.Help = append(d.Help, "give `"+name+"` a constraint that says how its types are built, such as `"+such+"`")
	default:
		// Either two types of the set are built differently, or one of them is not
		// built as its underlying type is.
		said := false
		help := "give `" + name + "` a constraint with one underlying type, such as `" + such + "`, or write the function once for each way its types are built"
		if cons := T.ParamConstraint(typ); cons != types.Invalid {
			flags := T.ConstraintFlags(cons)
			for i := 0; i < T.NumTerms(cons) && !said; i++ {
				term := T.TermAt(cons, i)
				if T.Barred(flags, term) {
					continue
				}
				switch {
				case T.IsParam(term.Type):
					d.Notes = append(d.Notes, "the constraint of `"+name+"` lists the type parameter `"+c.typeName(term.Type)+"`, and the types that one stands for are not known to be built as the others are", once)
					said = true
				case T.HasCleanup(term.Type):
					d.Notes = append(d.Notes, "the constraint of `"+name+"` lists `"+c.typeName(term.Type)+"`, which has a cleanup method: a value of it is not built or copied as a value of its underlying type is", once)
					help = "a function for `" + c.typeName(term.Type) + "` alone takes that type and needs no type parameter; a constraint `~" + c.typeName(T.Underlying(term.Type)) + "` admits every type that is built that way and has no cleanup method"
					said = true
				case T.OfC(term.Type) != types.NotOfC:
					d.Notes = append(d.Notes, "the constraint of `"+name+"` lists `"+c.typeName(term.Type)+"`, a type of package `c`, which is not built as a type of comeback is", once)
					said = true
				}
			}
		}
		for i := 1; i < len(set) && !said; i++ {
			if T.Underlying(set[i]) != T.Underlying(set[0]) {
				d.Notes = append(d.Notes, "`"+name+"` may stand for "+c.a(set[0])+" and for "+c.a(set[i])+", which are built differently", once)
				said = true
			}
		}
		if !said {
			d.Notes = append(d.Notes, once)
		}
		d.Help = append(d.Help, help)
	}
	if label, ok := c.declaredParam(typ); ok {
		d.Related = append(d.Related, label)
	}
}

// badShape is badArgument for an argument of a builtin that may be of a type parameter:
// the message then says what the types of its set lack.
func (c *checker) badShape(node int32, typ types.Type, message string, label string, notes []string, help []string, op string, such string) operand {
	return c.badShapeFor(node, typ, message, label, notes, help, op, such, "")
}

// badShapeFor is badShape with what the caller found out about the set, in words.
func (c *checker) badShapeFor(node int32, typ types.Type, message string, label string, notes []string, help []string, op string, such string, reason string) operand {
	d := diag.Diagnostic{
		Code:    diag.InvalidArgument,
		Message: message,
		Primary: diag.Label{Span: c.span(node), Text: label},
		Notes:   notes,
		Help:    help,
	}
	if !c.starShape(&d, node, typ, op, such) && !c.pointsAtMissing(&d, node, typ, op, such) {
		c.shapeless(&d, typ, op, such, reason)
	}
	c.onlyUnderLock(&d, node, typ)
	c.stillToCome(&d, node, typ, func(elem types.Type) bool { return c.shapeOf(elem, op, such) })
	c.readPacked(&d, node, typ, func(value types.Type) bool { return c.shapeOf(value, op, such) })
	c.report(d)
	return invalid()
}

// lengthy reports whether every type that a type parameter stands for has a length, or
// a capacity: `len` and `cap` are then allowed on a value of it, however differently
// the types are built.
//
// Where one of the types has none, the second result says which, in words.
func (c *checker) lengthy(t types.Type, capacity bool) (bool, string) {
	T := &c.info.Types
	set, known := T.StandsFor(t)
	if !known {
		return false, ""
	}
	lacks := "length"
	if capacity {
		lacks = "capacity"
	}
	for _, each := range set {
		has := false
		switch T.Under(each) {
		case types.KindArray, types.KindSlice:
			has = true
		case types.KindString, types.KindMap:
			has = !capacity
		}
		if !has && T.IsShared(each) && c.counts(c.leading(each), capacity) {
			return false, "`" + c.typeName(t) + "` may stand for " + c.a(each) + ", and a value of a type parameter is not read through a shared value: the function is checked once, for every type `" + c.typeName(t) + "` may stand for"
		}
		if !has {
			return false, "`" + c.typeName(t) + "` may stand for " + c.a(each) + ", which has no " + lacks + ": the function is checked once, for every type `" + c.typeName(t) + "` may stand for"
		}
	}
	return true, ""
}

// elementOf returns the type of the elements that an index reads from a value of a
// type parameter whose types are built in more than one way: strings, arrays and
// slices with one element type, which is copied. Otherwise it returns Invalid and,
// where the set says why, the reason in words.
func (c *checker) elementOf(t types.Type) (types.Type, string) {
	T := &c.info.Types
	name := c.typeName(t)
	set, known := T.StandsFor(t)
	if !known {
		return types.Invalid, ""
	}
	elem, from := types.Invalid, types.Invalid
	for _, each := range set {
		e := types.Invalid
		switch T.Under(each) {
		case types.KindString:
			e = types.Uint8
		case types.KindArray, types.KindSlice:
			e = T.Elem(each)
		case types.KindMap:
			return types.Invalid, "`" + name + "` may stand for " + c.a(each) + " beside types that are built differently: an index is a key there and a position elsewhere"
		default:
			return types.Invalid, "`" + name + "` may stand for " + c.a(each) + ", which has no elements"
		}
		if elem != types.Invalid && e != elem {
			return types.Invalid, "`" + name + "` may stand for " + c.a(from) + " and for " + c.a(each) + ", whose elements are of different types: `" + c.typeName(elem) + "` and `" + c.typeName(e) + "`"
		}
		elem, from = e, each
	}
	if elem == types.Invalid {
		return types.Invalid, ""
	}
	if !T.IsCopy(elem) {
		return types.Invalid, "the types that `" + name + "` may stand for are built differently, so an element can only be read out of a `" + name + "`, and " + c.a(elem) + " is moved, not copied"
	}
	return elem, ""
}

// bytesOrStrings reports whether every type that a type parameter stands for is a
// string or a slice of bytes: `append(b, s...)` and `copy(b, s)` take such a value for
// a slice of bytes, as they take a string.
func (c *checker) bytesOrStrings(t types.Type) bool {
	T := &c.info.Types
	if T.Under(t) != types.KindParam {
		return false
	}
	set, known := T.StandsFor(t)
	if !known {
		return false
	}
	for _, each := range set {
		switch {
		case T.Under(each) == types.KindString:
		case T.Under(each) == types.KindSlice && T.IsByte(T.Elem(each)):
		default:
			return false
		}
	}
	return true
}
