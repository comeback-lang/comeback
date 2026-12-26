package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds `same(a, b)`, which says whether two shared values lead to one value. `==` is
// not defined between them, since it would leave open which of two questions is asked.

// sameCall checks `same(a, b)`. Both are only looked at.
func (c *checker) sameCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if !c.builtinCount(node, 2, 2) {
		return invalid()
	}
	first, second := c.tree.ListAt(n.B, 0), c.tree.ListAt(n.B, 1)
	x, y := c.argument(first), c.argument(second)
	c.single(&x)
	c.defaultType(&x)
	c.single(&y)
	c.defaultType(&y)
	switch {
	case x.mode == modeInvalid || y.mode == modeInvalid:
		return invalid()
	case !T.IsShared(x.typ):
		return c.notShared(first, x, second, y)
	case !T.IsShared(y.typ):
		return c.notShared(second, y, first, x)
	case x.typ != y.typ:
		d := diag.Diagnostic{
			Code:    diag.MismatchedTypes,
			Message: "`same` asks about two shared values of one type, and these are " + c.a(x.typ) + " and " + c.a(y.typ),
			Primary: diag.Label{Span: c.span(second), Text: "this is " + c.a(y.typ)},
			Related: []diag.Label{{Span: c.span(first), Text: "this is " + c.a(x.typ)}},
		}
		switch {
		case T.Underlying(x.typ) == T.Underlying(y.typ):
			// The name of a type stands before the parentheses as it is.
			one, other := c.text(first), c.text(second)
			if one != c.tree.Text(first) || other != c.tree.Text(second) {
				one, other = "a", "b" // the text of one of them was cut short
			}
			left, right := one, c.typeName(x.typ)+"("+other+")"
			if T.Kind(x.typ) == types.KindShared {
				left, right = c.typeName(y.typ)+"("+one+")", other
			}
			d.Help = []string{"convert one of them, as in `same(" + left + ", " + right + ")`: a conversion adds an owner, and leads to the value that was there"}
		case !T.Mentions(x.typ) && !T.Mentions(y.typ):
			d.Notes = []string{"a value keeps the type it was shared with, so shared values of these two types never lead to one value"}
		}
		c.report(d)
		return invalid()
	}
	return operand{mode: modeValue, typ: types.Bool}
}

// notShared reports an argument of `same` that is no shared value. at is the argument, read as x,
// and beside is the other one, read as y.
func (c *checker) notShared(at int32, x operand, beside int32, y operand) operand {
	T := &c.info.Types
	text := c.text(at)
	notes := []string{"`same(a, b)` says whether two shared values lead to one value; only a shared value has several owners"}
	help := []string{}
	star := c.tree.Node(c.strip(at))
	starred := star.Kind == syntax.NodeUnary && star.Op == syntax.Mul && T.IsShared(c.info.TypeOf[star.A])
	switch _, _, cursor := c.cursorOf(x.typ); {
	case starred:
		help = append(help, "leave out the `*`: `"+c.text(star.A)+"` is the shared value")
	case c.wraps(x.typ) && c.inside(x.typ) != types.Invalid && T.IsShared(c.inside(x.typ)):
		notes = append(notes, "`"+text+"` may hold "+pick(T.Under(x.typ) == types.KindResult, "an error", "no value"))
		help = append(help, "take the shared value out first, as in `v := "+text+" or { ... }`, and give that to `same`")
	case T.Under(x.typ) == types.KindInterface:
		notes = append(notes, "an interface value may hold a shared value, and which type it holds is known when the program runs")
		help = append(help, "take the shared value out first, with a `switch` on the type")
	case cursor:
		help = append(help, "`==` says whether two cursors are the same place of the same graph")
	case T.Under(x.typ) == types.KindPointer && T.IsShared(T.Elem(T.Underlying(x.typ))):
		help = append(help, "`*` names the shared value that the pointer owns: `*"+c.enclose(at)+"`")
	case T.Under(x.typ) == types.KindPointer:
		notes = append(notes, "an owning pointer is the only pointer to its value, so two of them are never the same")
		if T.Comparable(T.Elem(T.Underlying(x.typ))) {
			help = append(help, "to compare what they point at, write `*` before each side, as in `*p == *q`")
		}
	default:
		if x.typ == y.typ && T.Comparable(x.typ) {
			help = append(help, "to ask whether the two are equal, write `"+text+" == "+c.text(beside)+"`")
		}
	}
	return c.badShape(at, x.typ, "`same` asks about two shared values, and `"+text+"` is "+c.describe(x), "not a shared value", notes, help, "`same`", "~shared int")
}

// sameInstead returns the help that names `same`, for a comparison of shared values with `==`. It
// is empty where the program has a function of its own under the name.
func (c *checker) sameInstead() []string {
	if obj := c.lookup(builtinNames[BuiltinSame]); obj == 0 || c.info.Objects[obj].Kind != ObjBuiltin {
		return []string{}
	}
	return []string{"to ask whether two shared values lead to one value, write `same(a, b)`"}
}
