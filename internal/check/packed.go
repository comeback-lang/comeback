package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file has what a message says of a value that C has at any address, as in a packed struct. The header gives a
// program a type with the bytes of it, which are read with `Get` and written with `Set` (see anywhere in package
// header).

// packedValue returns the type of the value whose bytes a type has, and Invalid for every other type.
func (c *checker) packedValue(t types.Type) types.Type {
	T := &c.info.Types
	pkg := c.ofHeader(t)
	if pkg < 0 {
		return types.Invalid
	}
	for _, packed := range c.info.Packages[pkg].Of.Packed {
		if packed != T.Name(t) {
			continue
		}
		for _, m := range T.Methods(t) {
			if m.Name == "Get" {
				return T.At(T.Results(m.Sig), 0)
			}
		}
	}
	return types.Invalid
}

// packedNote says why a type has only the bytes of a value.
func (c *checker) packedNote(t types.Type, value types.Type) string {
	return "C has " + c.a(value) + " at any address here, as in a packed struct, so `" + c.typeName(t) + "` holds the bytes of one: `Get` reads the value, and `Set` writes it"
}

// packedAs returns how a method of what node names is called. What a `*` reads is reached without it.
func (c *checker) packedAs(node int32) string {
	if n := c.tree.Node(c.strip(node)); n.Kind == syntax.NodeUnary && n.Op == syntax.Mul {
		return c.enclose(n.A)
	}
	return c.enclose(node)
}

// readBytes is the fix that reads the value whose bytes node has, with then written behind it.
func (c *checker) readBytes(node int32, then string, does string) diag.Fix {
	as, at := c.packedAs(node), c.span(node)
	if as == c.tree.Text(node) {
		return diag.Fix{Span: source.Span{Start: at.End, End: at.End}, Replacement: ".Get()" + then, Text: does}
	}
	return diag.Fix{Span: at, Replacement: as + ".Get()" + then, Text: does}
}

// readPacked adds, to a message on something that wants a value of another kind, that node, of type t, has the bytes
// of one, and how it is read where takes accepts it. It reports whether node is of such a type.
func (c *checker) readPacked(d *diag.Diagnostic, node int32, t types.Type, takes func(value types.Type) bool) bool {
	value := c.packedValue(t)
	if value == types.Invalid {
		return false
	}
	d.Notes = append(d.Notes, c.packedNote(t, value))
	if takes(value) {
		d.Fixes = []diag.Fix{c.readBytes(node, "", "read the value")}
	}
	return true
}

// worksOn reports whether an operator is defined on two values of a type.
func (c *checker) worksOn(op syntax.Kind, t types.Type) bool {
	T := &c.info.Types
	switch op {
	case syntax.Add:
		return T.Adds(t)
	case syntax.Sub, syntax.Mul, syntax.Quo:
		return T.IsNumeric(t)
	case syntax.Rem, syntax.And, syntax.Or, syntax.Xor, syntax.AndNot:
		return T.IsInteger(t)
	case syntax.Equal, syntax.NotEqual:
		return T.Comparable(t)
	case syntax.Less, syntax.LessEqual, syntax.Greater, syntax.GreaterEqual:
		return T.Ordered(t)
	}
	return false
}

// packedSide is one side of an operator: the value that is meant, and how it is written.
type packedSide struct {
	x    operand
	text string
}

// packedSide returns that side for an operand, which may have the bytes of its value only.
func (c *checker) packedSide(x operand) packedSide {
	if value := c.packedValue(x.typ); value != types.Invalid {
		return packedSide{x: operand{mode: modeValue, typ: value, node: x.node}, text: c.packedAs(x.node) + ".Get()"}
	}
	return packedSide{x: x, text: c.tree.Text(x.node)}
}

// packedOperands adds, to a message on an operator that does not take its two sides, how the values are given to it
// where one of these has the bytes of a value only. It reports whether that is so.
func (c *checker) packedOperands(d *diag.Diagnostic, op syntax.Kind, x operand, y operand) bool {
	T := &c.info.Types
	of := x.typ
	if c.packedValue(of) == types.Invalid {
		of = y.typ
	}
	if c.packedValue(of) == types.Invalid {
		return false
	}
	d.Notes, d.Help, d.Fixes = []string{c.packedNote(of, c.packedValue(of))}, []string{}, []diag.Fix{}
	a, b := c.packedSide(x), c.packedSide(y)
	does := "read the value"
	if a.x.typ != x.typ && b.x.typ != y.typ {
		does = "read both values"
	}
	whole := func(left string, right string) {
		between := c.tree.File.Text[c.span(x.node).End:c.span(y.node).Start]
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(x.node).Start, End: c.span(y.node).End}, Replacement: left + between + right, Text: does}}
	}
	if op == syntax.LogicalAnd || op == syntax.LogicalOr {
		flag := func(s packedSide, was operand) (string, bool) {
			if s.x.typ != was.typ && T.IsNumeric(s.x.typ) {
				return s.text + " != 0", true
			}
			return s.text, T.IsBoolean(s.x.typ)
		}
		left, first := flag(a, x)
		right, second := flag(b, y)
		if first && second {
			whole(left, right)
		}
		return true
	}
	to := a.x.typ
	switch {
	case a.x.typ == b.x.typ:
	case T.IsUntyped(b.x.typ) && c.way(b.x, a.x.typ).state == wayFound:
	case T.IsUntyped(a.x.typ) && c.way(a.x, b.x.typ).state == wayFound:
		to = b.x.typ
	case T.IsUntyped(a.x.typ) || T.IsUntyped(b.x.typ) || !T.IsNumeric(a.x.typ) || !T.IsNumeric(b.x.typ) || c.notWritten(a.x.typ, b.x.typ) || c.notWritten(b.x.typ, a.x.typ):
		return true
	default:
		// Toward the type that loses less, as in conversionFix.
		if T.IsFloat(b.x.typ) && !T.IsFloat(a.x.typ) || T.IsFloat(b.x.typ) == T.IsFloat(a.x.typ) && T.Bits(b.x.typ) > T.Bits(a.x.typ) {
			to = b.x.typ
			a.text = c.typeName(to) + "(" + a.text + ")"
		} else {
			b.text = c.typeName(to) + "(" + b.text + ")"
		}
	}
	if c.worksOn(op, to) {
		whole(a.text, b.text)
	} else if op == syntax.Equal || op == syntax.NotEqual {
		d.Help = []string{"read both with `Get`, and compare the parts that matter, one by one"}
	}
	return true
}

// packedCondition adds, to the message on a condition that is no boolean, how the value itself is asked, and reports
// whether x is of such a type.
func (c *checker) packedCondition(d *diag.Diagnostic, x operand) bool {
	T := &c.info.Types
	if !c.readPacked(d, x.node, x.typ, func(value types.Type) bool { return T.IsBoolean(value) }) {
		return false
	}
	if T.IsNumeric(c.packedValue(x.typ)) {
		d.Fixes = []diag.Fix{c.readBytes(x.node, " != 0", "read the value, and compare it with zero")}
	}
	return true
}

// asWanted returns how a value is written where one of the type t is wanted, and whether there is a way: as it stands,
// read out of its bytes, or converted.
func (c *checker) asWanted(x operand, t types.Type) (string, bool) {
	T := &c.info.Types
	side := c.packedSide(x)
	switch {
	case side.x.mode == modeInvalid || side.x.typ == types.Invalid:
		return "", false
	case side.x.mode == modeConst && T.IsUntyped(side.x.typ):
		return side.text, c.way(side.x, t).state == wayFound && c.representable(side.x, t)
	case c.way(side.x, t).state == wayFound:
		return side.text, true
	}
	if T.IsUntyped(side.x.typ) || !T.IsNumeric(side.x.typ) || !T.IsNumeric(t) || c.notWritten(side.x.typ, t) {
		return "", false
	}
	return c.typeName(t) + "(" + side.text + ")", true
}

// packedWanted adds, to the report of a value that does not have the type its place needs, what a program writes where
// one of the two is such a type. It returns true when it had something to say.
func (c *checker) packedWanted(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	if c.packedElements(d, node, found, target) {
		return true
	}
	x := typed(found)
	x.node = node
	if T.IsUntyped(found) {
		x = operand{mode: modeConst, typ: found, val: c.info.ValueOf[c.strip(node)], node: node}
	}
	if to := c.packedValue(target); to != types.Invalid {
		d.Notes = append(d.Notes, c.packedNote(target, to))
		c.packedSet(d, node, x, to)
		return true
	}
	if value := c.packedValue(found); value != types.Invalid {
		d.Notes = append(d.Notes, c.packedNote(found, value))
		at := c.span(node).Start
		if at > 0 && c.tree.File.Text[at-1] == '&' || c.lentForWriting(node) {
			d.Help = []string{throughCopy("lend", c.packedAs(node))}
		} else if as, ok := c.asWanted(x, target); ok && c.way(typed(value), target).state == wayFound {
			d.Fixes = []diag.Fix{c.readBytes(node, "", "read the value")}
		} else if ok {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: as, Text: "read the value and convert it"}}
		}
		return true
	}
	if T.IsRawTyped(found) && T.IsRawTyped(target) {
		at, wanted := T.Elem(T.Underlying(found)), T.Elem(T.Underlying(target))
		if value := c.packedValue(at); value != types.Invalid && value == wanted {
			d.Notes = append(d.Notes, "what "+article(c.typeName(target))+" leads to lies at a multiple of "+strconv.FormatInt(T.Align(value, c.on.Layout), 10)+" bytes, and C has this one at any address")
			place := "x"
			if call := c.tree.Node(c.strip(node)); call.Kind == syntax.NodeCall && c.tree.ListLen(call.B) == 1 {
				if arg := c.tree.Node(c.tree.ListAt(call.B, 0)); arg.Kind == syntax.NodeUnary && arg.Op == syntax.And {
					place = c.packedAs(arg.A)
				}
			}
			d.Help = []string{throughCopy("give the address of", place)}
			return true
		}
	}
	return false
}

// packedSet adds, to the report of the value x at node, which stands where something with the bytes of a value of type
// to is given another one, how that is written.
func (c *checker) packedSet(d *diag.Diagnostic, node int32, x operand, to types.Type) {
	as, ok := c.asWanted(x, to)
	if !ok {
		if c.info.Types.IsNumeric(x.typ) && x.mode == modeConst && c.info.Types.IsNumeric(to) {
			d.Notes = append(d.Notes, "`"+c.text(node)+"` is no value of `"+c.typeName(to)+"`")
		}
		return
	}
	for _, n := range c.tree.Nodes {
		switch {
		case n.Kind == syntax.NodeAssign && n.Op == syntax.Assign:
			for i := 0; i < c.tree.ListLen(n.B); i++ {
				if c.strip(c.tree.ListAt(n.B, i)) != c.strip(node) || i >= c.tree.ListLen(n.A) {
					continue
				}
				place := c.tree.ListAt(n.A, i)
				set := c.packedAs(place) + ".Set(" + as + ")"
				if c.tree.ListLen(n.A) == 1 {
					d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(place).Start, End: c.span(node).End}, Replacement: set, Text: "write the value"}}
				} else {
					d.Help = []string{"write it in a statement of its own: `" + set + "`"}
				}
				return
			}
		case n.Kind == syntax.NodeKeyValue && c.strip(n.B) == c.strip(node):
			d.Help = []string{"leave it out here, and write it once a variable has the struct: `x." + c.text(n.A) + ".Set(" + as + ")`"}
			return
		}
	}
}

// packedElements adds, to the report of an array that stands where one with other elements is wanted, how the elements
// are read or written where those of one of the two have the bytes of a value only.
func (c *checker) packedElements(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	if T.Under(found) != types.KindArray || T.Under(target) != types.KindArray {
		return false
	}
	have, want := T.Elem(T.Underlying(found)), T.Elem(T.Underlying(target))
	if value := c.packedValue(have); value != types.Invalid {
		d.Notes = append(d.Notes, c.packedNote(have, value))
		from := c.packedAs(node)
		d.Help = []string{"read the elements one by one: `for i := range " + from + " { to[i] = " + from + "[i].Get() }`"}
		return true
	}
	if value := c.packedValue(want); value != types.Invalid {
		d.Notes = append(d.Notes, c.packedNote(want, value))
		d.Help = []string{"write the elements one by one, each with `Set`: `for i := range from { to[i].Set(from[i]) }`"}
		return true
	}
	return false
}

// lentForWriting reports whether node is an argument for a parameter that is `inout`.
func (c *checker) lentForWriting(node int32) bool {
	T := &c.info.Types
	for _, n := range c.tree.Nodes {
		if n.Kind != syntax.NodeCall {
			continue
		}
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			if c.strip(c.tree.ListAt(n.B, i)) != c.strip(node) {
				continue
			}
			sig := c.info.TypeOf[c.strip(n.A)]
			return sig != types.Invalid && T.Under(sig) == types.KindFunc && i < T.Count(T.Underlying(sig)) && T.ParamMode(T.Underlying(sig), i) == types.ModeInout
		}
	}
	return false
}

// throughCopy is the help where something is lent, or asked for its address, that has only the bytes of a value.
func throughCopy(does string, place string) string {
	return does + " a variable that has the value, `v := " + place + ".Get()`, and write what it holds afterwards with `" + place + ".Set(v)`"
}

// packedField adds, to the message on a field that the bytes of a value do not have, how that of the value itself is
// reached. of is what the field is selected from, and at the name. It reports whether the value has the field.
func (c *checker) packedField(d *diag.Diagnostic, of int32, at int32, t types.Type, name string) bool {
	value := c.packedValue(t)
	if value == types.Invalid || c.info.Types.LookupFrom(value, name, c.at).Kind == types.NotFound {
		return false
	}
	d.Primary.Text = c.a(value) + " has this " + pick(c.called(c.span(at)), "method", "field")
	d.Notes = []string{c.packedNote(t, value)}
	place := c.packedAs(of)
	if c.getsValue(c.span(at)) || c.lentAsPlace(of) {
		d.Help = []string{"read the value, change it, and write it back: `v := " + place + ".Get()`, then `v." + name + "` gets what it is to hold, and `" + place + ".Set(v)`"}
		return true
	}
	d.Fixes = []diag.Fix{c.readBytes(of, "", "read the value")}
	return true
}

// lentAsPlace reports whether an `&` stands before the place that node is the first part of.
func (c *checker) lentAsPlace(node int32) bool {
	at := c.span(node).Start
	return at > 0 && c.tree.File.Text[at-1] == '&'
}

// packedChanged reports a change of such a value by an operator, and says whether t is of such a type. y is the right
// side, and an invalid operand where there is none, as in `n++`.
func (c *checker) packedChanged(statement int32, node int32, t types.Type, y operand) bool {
	T := &c.info.Types
	value := c.packedValue(t)
	if value == types.Invalid {
		return false
	}
	n := c.tree.Node(statement)
	op, by, ok := syntax.Add, "1", true
	switch {
	case n.Kind == syntax.NodeAssign:
		op = plainOp(n.Op)
		if op == syntax.Shl || op == syntax.Shr {
			by, ok = c.packedSide(y).text, y.mode != modeInvalid && T.IsInteger(c.packedSide(y).x.typ) || y.mode == modeConst
		} else if T.Under(value) == types.KindRaw {
			by = c.tree.Text(y.node)
		} else {
			by, ok = c.asWanted(y, value)
		}
		if c.tree.Node(y.node).Kind == syntax.NodeBinary && by == c.tree.Text(y.node) {
			by = "(" + by + ")"
		}
	case n.Op != syntax.Inc:
		op = syntax.Sub
	}
	place, minus := c.packedAs(node), ""
	if op == syntax.Sub {
		minus = "-"
	}
	d := diag.Diagnostic{
		Code:    diag.InvalidOperation,
		Message: "`" + n.Op.String() + "` needs a number, and `" + c.text(node) + "` is of type `" + c.typeName(t) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "this holds the bytes of " + c.a(value)},
		Notes:   []string{c.packedNote(t, value)},
	}
	shifts := (op == syntax.Shl || op == syntax.Shr) && T.IsInteger(value)
	if ok && (shifts || c.worksOn(op, value)) {
		d.Fixes = []diag.Fix{{Span: n.Span, Replacement: place + ".Set(" + place + ".Get() " + op.String() + " " + by + ")", Text: "read the value, and write the new one"}}
	} else if T.Under(value) == types.KindRaw && (op == syntax.Add || op == syntax.Sub) && (n.Kind != syntax.NodeAssign || T.IsInteger(y.typ)) {
		d.Help = []string{"`unsafe.Add` moves a raw pointer: `" + place + ".Set(unsafe.Add(" + place + ".Get(), " + minus + by + "))`"}
	}
	c.report(d)
	return true
}
