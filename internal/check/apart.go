package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Types that a type argument alone tells apart.
//
// `type Ref[T any] struct { at uint32 }` names its type parameter in no field. A `Ref[Node]`
// and a `Ref[Symbol]` are built alike, and which of the two a value is stands in its type and
// nowhere else. A conversion between them would change nothing in the value, and have it name
// a `Symbol` that has nothing to do with the `Node`. So none is written, and no message offers
// one. Where a part of the type names the type parameter, the two are built apart, and what
// converts then converts for what the types are made of.

// An apart is what tells two types apart that are built alike: two instances of one
// declaration, and the type parameter whose argument differs and that no part of it names.
type apart struct {
	from  types.Type
	to    types.Type
	param types.Type
}

// toldByName returns what tells two types apart that a conversion must not join. It looks at
// what the two are declared over, at what optionals of them hold, and at every type that the
// constraint of a type parameter names. A term with `~` names a form and not the types that
// have it: code that is written for every type of a form converts by the form, as it does
// between two numbers. An interface that lists methods is met by its methods, for each type
// argument alike, and a value is given for it with no conversion.
func (c *checker) toldByName(from types.Type, to types.Type) (apart, bool) {
	return c.toldWithin(from, to, 0)
}

func (c *checker) toldWithin(from types.Type, to types.Type, depth int) (apart, bool) {
	T := &c.info.Types
	if from == to || from == types.Invalid || to == types.Invalid || depth > 64 || T.IsUntyped(from) || T.IsUntyped(to) {
		return apart{}, false
	}
	if T.IsParam(from) || T.IsParam(to) {
		for _, a := range c.standing(from) {
			for _, b := range c.standing(to) {
				if T.IsParam(a) || T.IsParam(b) {
					continue
				}
				if found, ok := c.toldWithin(a, b, depth+1); ok {
					return found, true
				}
			}
		}
		return apart{}, false
	}
	for _, a := range c.instancesUnder(from) {
		for _, b := range c.instancesUnder(to) {
			if T.Origin(a) != T.Origin(b) {
				continue
			}
			made := T.Underlying(T.Origin(a))
			given, asked := T.TypeArgs(a), T.TypeArgs(b)
			for i, p := range T.TypeParams(a) {
				if given[i] != asked[i] && !T.MentionsParam(made, p) {
					return apart{from: a, to: b, param: p}, true
				}
			}
		}
	}
	a, b := T.Underlying(from), T.Underlying(to)
	if T.Kind(a) == types.KindOptional && T.Kind(b) == types.KindOptional {
		return c.toldWithin(T.Elem(a), T.Elem(b), depth+1)
	}
	return apart{}, false
}

// standing returns the types that a type may stand for: itself, but for a type parameter.
func (c *checker) standing(t types.Type) []types.Type {
	T := &c.info.Types
	if !T.IsParam(t) {
		return []types.Type{t}
	}
	set, _ := T.StandsFor(t)
	return set
}

// instancesUnder returns the instances that a type is or is declared over, one name after the
// other: `Ref[Node]` for `type NodeRef Ref[Node]`.
func (c *checker) instancesUnder(t types.Type) []types.Type {
	T := &c.info.Types
	out := []types.Type{}
	for depth := 0; depth < 64; depth++ {
		if T.Origin(t) != types.Invalid {
			out = append(out, t)
		}
		over := c.overOnce(t)
		if over == t {
			break
		}
		t = over
	}
	return out
}

// notWritten reports whether a conversion between two types is one that this package does not
// write: another package does, or nobody.
func (c *checker) notWritten(from types.Type, to types.Type) bool {
	if pkg, _ := c.keptBy(from, to); pkg >= 0 {
		return true
	}
	_, told := c.toldByName(from, to)
	return told
}

// conversionApart reports a conversion between two types that a type argument alone tells apart.
func (c *checker) conversionApart(node int32, from types.Type, to types.Type) bool {
	found, told := c.toldByName(from, to)
	if !told {
		return false
	}
	T := &c.info.Types
	n := c.tree.Node(node)
	arg := c.tree.ListAt(n.B, 0)
	d := diag.Diagnostic{
		Code:    diag.InvalidConversion,
		Message: "`" + c.text(arg) + "`, which is " + c.a(from) + ", cannot be converted to `" + c.typeName(to) + "`",
		Primary: diag.Label{Span: n.Span, Text: c.a(found.from) + " does not become " + c.a(found.to) + " by a conversion"},
		Notes:   []string{c.toldNote(found)},
	}
	if label, ok := c.declaredParam(found.param); ok && T.Package(T.Origin(found.from)) == c.at {
		d.Related = []diag.Label{label}
	}
	d.Help = c.madeInstead(found, from, to, arg)
	c.report(d)
	return true
}

// toldNote says why no conversion joins two types that a type argument alone tells apart.
func (c *checker) toldNote(found apart) string {
	T := &c.info.Types
	name := T.Name(found.param)
	return "nothing in " + c.a(T.Origin(found.from)) + " is made of its `" + name + "`, so what a value of it belongs to is told by its type alone. A conversion would leave the value as it is and have it stand for something else"
}

// madeInstead returns the help on a conversion that nobody writes: how a value of the type
// asked for is made where it is really meant. from is the type of the value, to is the type
// asked for, and arg is the value itself, or 0 where no part of it is shown.
func (c *checker) madeInstead(found apart, from types.Type, to types.Type, arg int32) []string {
	T := &c.info.Types
	asked := found.to
	if c.isOver(to, found.to) {
		asked = to
	}
	meant := "where " + c.a(asked) + " is what is meant, "
	value, simple, named := "x", false, false
	if arg != 0 && c.isOver(from, found.from) {
		switch c.tree.Node(c.strip(arg)).Kind {
		case syntax.NodeIdent, syntax.NodeSelector:
			simple, named = true, true
		case syntax.NodeCall:
			simple = true
		}
		value = c.text(c.strip(arg))
	}
	if c.isRef(found.to) {
		// `arena.RefFrom[Symbol](r.Index())`.
		written := c.typeName(found.to)
		at := strings.Index(written, "[")
		name := written[:at] + "From" + written[at:]
		switch {
		case !simple || from != found.from:
			return []string{"where " + c.a(found.to) + " is what is meant, `" + name + "` makes one from a `uint32`"}
		case asked != found.to:
			return []string{meant + "make one: `" + c.typeName(asked) + "(" + name + "(" + value + ".Index()))`"}
		}
		return []string{meant + "make one: `" + name + "(" + value + ".Index())`"}
	}
	made := T.Underlying(found.to)
	if pkg := T.Package(T.Origin(found.to)); pkg != c.at && (c.keepsFields(found.to) || T.HasCleanup(found.to) || T.Kind(made) != types.KindStruct && !T.IsBasic(made)) {
		return []string{meant + "use what package `" + c.info.Packages[pkg].Path + "` exports to make one"}
	}
	if T.Kind(made) != types.KindStruct {
		if simple {
			return []string{meant + "say that nothing but its `" + c.typeName(made) + "` is taken over: `" + c.convName(asked) + "(" + c.convName(made) + "(" + value + "))`"}
		}
		return []string{meant + "convert to `" + c.typeName(made) + "` first"}
	}
	fields := T.NumFields(made)
	if fields == 0 {
		return []string{meant + "make one with a literal: `" + c.typeName(asked) + "{}`"}
	}
	if named && fields <= 3 && T.IsCopy(found.from) {
		parts := []string{}
		for i := 0; i < fields; i++ {
			name := T.Field(made, i).Name
			parts = append(parts, name+": "+value+"."+name)
		}
		return []string{meant + "make one from the fields: `" + c.typeName(asked) + "{" + strings.Join(parts, ", ") + "}`"}
	}
	return []string{meant + "make one from its fields, with a literal: `" + c.typeName(asked) + "{...}`"}
}

// isOver reports whether a type is an instance or is declared over it: both `Ref[Node]` and
// `NodeRef`, for `type NodeRef Ref[Node]`.
func (c *checker) isOver(t types.Type, instance types.Type) bool {
	for _, each := range c.instancesUnder(t) {
		if each == instance {
			return true
		}
	}
	return false
}

// toldBeside puts into a message on an operation with two types that a type argument alone
// tells them apart, where that is so: no conversion is offered then, and the reader is told why.
func (c *checker) toldBeside(d *diag.Diagnostic, x operand, y operand) {
	if x.typ == types.Invalid || y.typ == types.Invalid {
		return
	}
	if found, told := c.toldByName(x.typ, y.typ); told {
		d.Notes = []string{c.toldNote(found)}
		d.Help = append(d.Help, c.madeInstead(found, x.typ, y.typ, x.node)...)
	}
}
