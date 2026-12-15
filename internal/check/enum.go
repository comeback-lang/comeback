package check

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Closed enums (specification, Enums): a defined type whose only values are the members
// declared with it. This file holds the declaration and what the other rules ask about
// an enum; each rule that names one (constants, conversions, operators, `switch`) is
// where the rule for every other type is.

// isEnum reports whether t is a closed enum. A type that is still to be resolved is
// resolved first, since its kind is not known before.
func (c *checker) isEnum(t types.Type) bool {
	if t == types.Invalid {
		return false
	}
	c.resolveNamed(t)
	return c.info.Types.IsEnum(t)
}

// declareMembers creates the objects of the members of a closed enum and declares them
// in the scope the type is declared in. The body is read as a `const` block is: a line
// that gives no values repeats the values of the nearest line above that does, and a
// body that gives none above a line counts it from zero.
func (c *checker) declareMembers(typeObj int32, enum int32) {
	n := c.tree.Node(enum)
	from := int32(0)
	objs := []int32{}
	for j := 0; j < c.tree.ListLen(n.B); j++ {
		spec := c.tree.ListAt(n.B, j)
		s := c.tree.Node(spec)
		if c.tree.ListLen(s.C) > 0 {
			from = spec
		}
		for k := 0; k < c.tree.ListLen(s.A); k++ {
			ident := c.tree.ListAt(s.A, k)
			obj := c.add(Object{Kind: ObjConst, Name: c.tree.Name(ident), Ident: ident, Func: -1, spec: spec, from: from, place: int32(k), iota: int64(j), member: typeObj + 1})
			objs = append(objs, obj)
			c.declare(obj)
		}
	}
	c.enums[typeObj] = objs
}

// enumObjects returns the objects of the closed enums declared so far, in the order of
// their declaration.
func (c *checker) enumObjects() []int32 {
	objs := []int32{}
	for obj := range c.enums {
		objs = append(objs, obj)
	}
	sort.Slice(objs, func(i int, j int) bool { return objs[i] < objs[j] })
	return objs
}

// enumBase returns the integer type under a closed enum, read once: `int` when none is
// written, and types.Invalid when what is written is no integer type.
func (c *checker) enumBase(typeObj int32) types.Type {
	if t, ok := c.bases[typeObj]; ok {
		return t
	}
	T := &c.info.Types
	o := c.info.Objects[typeObj]
	enum := c.tree.Node(c.tree.Node(o.spec).B)
	base := types.Int
	if enum.A != 0 {
		// Held as invalid while it is read: a type under an enum that names the enum.
		c.bases[typeObj] = types.Invalid
		base = c.typ(enum.A)
		if base != types.Invalid {
			c.resolveNamed(base)
		}
		if base != types.Invalid && !T.IsInteger(base) {
			d := diag.Diagnostic{
				Code:    diag.BadEnum,
				Message: "`" + o.Name + "` is declared as an enum of `" + c.typeName(base) + "`, which is no integer type",
				Primary: diag.Label{Span: c.span(enum.A), Text: "expected an integer type"},
				Notes:   []string{"the members of a closed enum are stored as the integer type that follows `enum`, and as an `int` when none is written"},
				Help:    []string{"write an integer type, as in `enum uint8 { ... }`, or leave the type out"},
			}
			if T.IsEnum(base) {
				d.Notes = append(d.Notes, "`"+c.typeName(base)+"` is a closed enum itself: a second enum has members of its own and nothing of the first")
			}
			c.report(d)
			base = types.Invalid
		}
	}
	c.bases[typeObj] = base
	return base
}

// resolveEnum completes the type of a closed enum: the integer type under it and its
// members, each with a value of its own.
func (c *checker) resolveEnum(obj int32) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	spec := c.tree.Node(o.spec)
	base := c.enumBase(obj)
	objs := c.enums[obj]
	if base != types.Invalid {
		// The type is an enum from here on, with no members yet: what the members are
		// given as values may ask.
		T.SetUnderlying(o.Type, T.Enum(base, []types.EnumMember{}))
		c.namedAs[spec.B] = o.Type
	}
	members := []types.EnumMember{}
	first := []int32{}
	repeated := map[int32]bool{}
	for _, m := range objs {
		if c.info.Objects[m].state == unresolved {
			c.resolveConst(m)
		}
		mo := c.info.Objects[m]
		if base == types.Invalid || mo.state != resolved || mo.Type == types.Invalid {
			continue
		}
		value := int64(mo.Value.I.Uint64())
		same := -1
		for i, other := range members {
			if other.Value == value {
				same = i
			}
		}
		if same >= 0 {
			// The lines that repeat one line above them are one mistake, with one
			// fix: it is reported at the first of them, which names the others.
			also := []string{}
			if mo.from != 0 && mo.spec != mo.from {
				if repeated[mo.from] {
					continue
				}
				repeated[mo.from] = true
				for _, later := range objs {
					if lo := c.info.Objects[later]; later != m && lo.from == mo.from && lo.spec != lo.from && lo.iota > mo.iota {
						also = append(also, "`"+lo.Name+"`")
					}
				}
			}
			c.membersAlike(o.Name, c.info.Objects[first[same]], mo, also)
			continue
		}
		members = append(members, types.EnumMember{Name: mo.Name, Value: value, Ident: mo.Ident})
		first = append(first, m)
	}
	if len(objs) == 0 && base != types.Invalid {
		enum := c.tree.Node(spec.B)
		c.report(diag.Diagnostic{
			Code:    diag.BadEnum,
			Message: "enum `" + o.Name + "` has no members",
			Primary: diag.Label{Span: source.Span{Start: enum.Span.Start, End: enum.Span.End}, Text: "a type with no value"},
			Notes:   []string{"the members of a closed enum are its only values: with none, no variable of `" + o.Name + "` could ever be given a value"},
			Help:    []string{"declare the members between the braces, one on a line: `type " + o.Name + " enum { First; Second }`"},
		})
	}
	o = c.info.Objects[obj]
	if base == types.Invalid {
		o.Type = types.Invalid
	} else {
		T.SetEnumMembers(o.Type, members)
	}
	o.state = resolved
	c.info.Objects[obj] = o
	c.info.TypeOf[spec.A] = o.Type
}

// membersAlike reports two members of one enum that have the same value. also names
// the members below the second that repeat the same line, and so share its mistake.
func (c *checker) membersAlike(enum string, first Object, second Object, also []string) {
	value := second.Value.I.String()
	d := diag.Diagnostic{
		Code:    diag.EnumSameValue,
		Message: "members `" + first.Name + "` and `" + second.Name + "` of `" + enum + "` have the same value, " + value,
		Primary: diag.Label{Span: c.span(second.Ident), Text: "`" + second.Name + "` is " + value + " here"},
		Related: []diag.Label{{Span: c.span(first.Ident), Text: "`" + first.Name + "` is " + value + " here"}},
		Notes:   []string{"the members of a closed enum are its values, so each has a value of its own: a `switch` could not tell the two apart, and nothing could say which name the value has"},
		Help:    []string{"to give `" + first.Name + "` a second name, declare it outside the enum: `const " + second.Name + " = " + first.Name + "`"},
	}
	if second.from != 0 && second.spec != second.from {
		d.Notes = append(d.Notes, "`"+second.Name+"` is given no value, so it repeats the line above that gives one, `= "+c.listText(c.tree.Node(second.from).C)+"`, as a line of a `const` block does; that line counts when it is written with `iota`")
		if len(also) > 0 {
			d.Notes = append(d.Notes, list(also)+pick(len(also) == 1, " repeats", " repeat")+" that line too")
		}
		// A line that gives one plain number: written with `iota` it has the same value,
		// and the lines after it count on from there.
		from := c.tree.Node(second.from)
		if c.tree.ListLen(from.A) == 1 && c.tree.ListLen(from.C) == 1 {
			value := c.tree.ListAt(from.C, 0)
			// The least int64 has no positive counterpart to write after `iota -`.
			if n, err := strconv.ParseInt(c.tree.Text(value), 10, 64); err == nil && n-first.iota != math.MinInt64 {
				counted := "iota"
				if k := n - first.iota; k > 0 {
					counted = "iota + " + strconv.FormatInt(k, 10)
				} else if k < 0 {
					counted = "iota - " + strconv.FormatInt(-k, 10)
				}
				d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: counted, Text: "count on from `" + c.tree.Name(c.tree.ListAt(from.A, 0)) + "`: write its value with `iota`, which is the number of the line"}}
			}
		}
	}
	c.report(d)
}

// overEnum reports a type that is defined over a closed enum, `type Mode State`. It
// would be a second type with the same set whose members are all of the first type.
func (c *checker) overEnum(o Object, at int32, enum types.Type) {
	name := c.typeName(enum)
	c.report(diag.Diagnostic{
		Code:    diag.BadEnum,
		Message: "type `" + o.Name + "` is defined over `" + name + "`, a closed enum",
		Primary: diag.Label{Span: c.span(at), Text: "`" + o.Name + "` would have the set of `" + name + "` and no member of its own"},
		Notes:   []string{"the members of `" + name + "` are of type `" + name + "`, so every value of `" + o.Name + "` would be written with a conversion; this version of comeback has no such type"},
		Help:    []string{"for a type with members of its own, declare a second enum: `type " + o.Name + " enum { ... }`"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(at).Start, End: c.span(at).Start}, Replacement: "= ", Text: "declare `" + o.Name + "` as another name of `" + name + "`"}},
	})
}

// listText returns the text of a list of expressions as the program wrote it.
func (c *checker) listText(list int32) string {
	n := c.tree.ListLen(list)
	if n == 0 {
		return ""
	}
	return c.tree.File.Slice(source.Span{Start: c.span(c.tree.ListAt(list, 0)).Start, End: c.span(c.tree.ListAt(list, n-1)).End})
}

// memberValue computes the type and the value of a member of a closed enum. The type is
// the enum. The value is an integer constant, with no type or of the integer type under
// the enum, that that type can hold.
func (c *checker) memberValue(obj int32) (types.Type, constant.Value) {
	o := c.info.Objects[obj]
	repeats := o.from != 0 && o.spec != o.from
	if repeats && c.flawedLine[o.from] {
		// The line that this one repeats was reported, and its mistake is this
		// line's too: one mistake, one message.
		return types.Invalid, constant.Value{}
	}
	reported := len(c.diags)
	typ, value := c.memberValueOf(obj)
	if typ == types.Invalid && o.from != 0 && !repeats && o.Name != "_" && len(c.diags) != reported {
		c.flawedLine[o.from] = true
	}
	return typ, value
}

// memberValueOf computes the value of one member, and reports what is wrong with it.
func (c *checker) memberValueOf(obj int32) (types.Type, constant.Value) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	typeObj := o.member - 1
	enum := c.info.Objects[typeObj]
	spec := c.tree.Node(o.spec)
	names := spec.A
	n := c.tree.ListLen(names)
	last := c.tree.ListAt(names, n-1)
	if spec.B != 0 && o.place == 0 {
		// The line is read on as if the type were not there, which is what the fix
		// leaves.
		c.report(diag.Diagnostic{
			Code:    diag.BadEnum,
			Message: pick(n == 1, "member `"+o.Name+"`", "a line") + " of `" + enum.Name + "` is written with a type",
			Primary: diag.Label{Span: c.span(spec.B), Text: "the members of `" + enum.Name + "` are of type `" + enum.Name + "`"},
			Notes:   []string{"every member of a closed enum has the type of the enum, and the integer type they are stored as is written once, after `enum`"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(last).End, End: c.span(spec.B).End}, Replacement: "", Text: "remove the type"}},
		})
	}
	if o.Name == "_" {
		// In a `const` block `_` leaves a value out. A member is a value of the type,
		// and one with no name could be written nowhere: not in a `switch`, not in a
		// message. Whether `_` should skip a value here is for the language designer;
		// until it is ruled, the form is refused, which leaves both ways open.
		c.report(diag.Diagnostic{
			Code:    diag.BadEnum,
			Message: "a member of `" + enum.Name + "` is named `_`",
			Primary: diag.Label{Span: c.span(o.Ident), Text: "a member needs a name"},
			Notes:   []string{"the members of a closed enum are its values, and each is written by its name: in a `switch`, in a comparison, in a message of the compiler. A value named `_` could be written nowhere"},
			Help:    []string{"to leave a number out, give the member after it a value of its own, as in `First = iota + 1`; to keep the number for later, give it a name"},
		})
		return types.Invalid, constant.Value{}
	}
	base := c.enumBase(typeObj)
	if base == types.Invalid || enum.Type == types.Invalid {
		return types.Invalid, constant.Value{}
	}
	x := operand{mode: modeConst, typ: types.UntypedInt, val: constant.MakeInt(constant.FromInt64(o.iota)), node: o.Ident}
	value := o.Ident
	count := 1
	if o.from != 0 {
		count = c.tree.ListLen(c.tree.Node(o.from).C)
	}
	if count != n {
		if o.place == 0 {
			if c.tree.ListLen(spec.C) == 0 && count == 1 {
				c.joinedByCommas(enum.Name, names)
			} else {
				c.countMismatch(names, c.tree.Node(o.from).C, "member", o.spec != o.from)
			}
		}
		return types.Invalid, constant.Value{}
	}
	if o.from != 0 {
		value = c.tree.ListAt(c.tree.Node(o.from).C, int(o.place))
		c.iota, c.iotaOK = o.iota, true
		x = c.expr(value)
		c.iotaOK = false
	}
	if x.mode == modeInvalid {
		return types.Invalid, constant.Value{}
	}
	if x.mode != modeConst {
		c.single(&x)
		if x.mode != modeInvalid {
			c.report(diag.Diagnostic{
				Code:    diag.NotConstant,
				Message: "the value of member `" + o.Name + "` of `" + enum.Name + "` is not constant",
				Primary: diag.Label{Span: c.span(value), Text: "this is computed when the program runs"},
				Notes:   []string{"the members of a closed enum are constants: their values are known when the program is compiled, built from literals, other constants and operators"},
			})
		}
		return types.Invalid, constant.Value{}
	}
	switch {
	case x.typ == types.UntypedInt || x.typ == types.UntypedRune || x.typ == types.UntypedFloat:
	case x.typ == base || x.typ == enum.Type:
		// A member written with the value of another is reported as two members with
		// one value, which says how to give a value a second name.
	default:
		given := "a value of type `" + c.typeName(x.typ) + "`"
		if T.IsUntyped(x.typ) {
			given = c.kindOf(x)
		}
		d := diag.Diagnostic{
			Code:    diag.MismatchedTypes,
			Message: "member `" + o.Name + "` of `" + enum.Name + "` is given " + given,
			Primary: diag.Label{Span: c.span(value), Text: "expected an integer constant"},
			Notes:   []string{"the value of a member is an integer constant with no type, or one of type `" + c.typeName(base) + "`, which the members of `" + enum.Name + "` are stored as"},
		}
		if T.IsInteger(x.typ) {
			d.Primary.Text = "this is " + c.a(x.typ) + ", and the members of `" + enum.Name + "` are stored as `" + c.typeName(base) + "`"
			if o.spec == o.from {
				d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: c.typeName(base) + "(" + c.tree.Text(value) + ")", Text: "convert it to `" + c.typeName(base) + "`"}}
			}
		}
		c.report(d)
		return types.Invalid, constant.Value{}
	}
	reported := len(c.diags)
	v, ok := c.represent(x.val, base, value)
	if !ok {
		if len(c.diags) == reported+1 {
			// The message is that of any constant; where the type comes from is said.
			d := &c.diags[reported]
			if under := c.tree.Node(c.tree.Node(enum.spec).B).A; under != 0 {
				d.Related = append(d.Related, diag.Label{Span: c.span(under), Text: "the members of `" + enum.Name + "` are stored as `" + c.typeName(base) + "`"})
			} else {
				d.Notes = append(d.Notes, "the members of `"+enum.Name+"` are stored as `int`, since no type follows `enum`")
			}
		}
		return types.Invalid, constant.Value{}
	}
	return enum.Type, v
}

// joinedByCommas reports the members of a line that are joined by commas and given no
// values, as other languages separate the members of an enum. The fix leaves each on a
// line of its own where a line ends after the comma, and after `;` otherwise.
func (c *checker) joinedByCommas(enum string, names int32) {
	n := c.tree.ListLen(names)
	text := c.tree.File.Text
	quoted := []string{}
	fixed := ""
	at := c.span(c.tree.ListAt(names, 0)).Start
	for i := 0; i < n; i++ {
		span := c.span(c.tree.ListAt(names, i))
		between := text[at:span.Start]
		if comma := strings.IndexByte(between, ','); comma >= 0 {
			// The comma goes; a member that follows on the same line gets a `;`.
			rest := between[comma+1:]
			if strings.Contains(rest, "\n") {
				between = between[:comma] + rest
			} else {
				between = between[:comma] + ";" + rest
			}
		}
		fixed += between + text[span.Start:span.End]
		at = span.End
		quoted = append(quoted, "`"+c.tree.Name(c.tree.ListAt(names, i))+"`")
	}
	whole := source.Span{Start: c.span(c.tree.ListAt(names, 0)).Start, End: at}
	c.report(diag.Diagnostic{
		Code:    diag.BadEnum,
		Message: "members " + list(quoted) + " of `" + enum + "` are joined by commas",
		Primary: diag.Label{Span: whole, Text: "one line declares these " + strconv.Itoa(n) + " members"},
		Notes:   []string{"a comma joins the names that one line declares, and such a line gives each of them a value, as in `A, B = 1, 2`; members that count up stand one on a line, or after `;`"},
		Fixes:   []diag.Fix{{Span: whole, Replacement: fixed, Text: "separate the members with `;` or new lines"}},
	})
}

// membersOf lists the members of a closed enum with their values, for a message: the
// first eight, and how many more there are.
func (c *checker) membersOf(t types.Type) string {
	T := &c.info.Types
	base := T.EnumBase(t)
	members := T.EnumMembers(t)
	// Outside its package a member that is not exported has no name to write.
	named := []types.EnumMember{}
	for _, m := range members {
		if T.Package(t) < 0 || !c.hidden(m.Name, T.Package(t)) {
			named = append(named, m)
		}
	}
	parts := []string{}
	for i, m := range named {
		if i == 8 && len(named) > 9 {
			parts = append(parts, strconv.Itoa(len(named)-8)+" more")
			break
		}
		value := strconv.FormatInt(m.Value, 10)
		if T.IsUnsigned(base) {
			value = strconv.FormatUint(uint64(m.Value), 10)
		}
		parts = append(parts, "`"+m.Name+"` ("+value+")")
	}
	if hidden := len(members) - len(named); hidden > 0 {
		parts = append(parts, strconv.Itoa(hidden)+pick(hidden == 1, " that is", " that are")+" not exported")
	}
	return list(parts)
}

// memberOf returns the member of a closed enum that has the value of an integer
// constant.
func (c *checker) memberOf(t types.Type, i constant.Int) (types.EnumMember, bool) {
	T := &c.info.Types
	base := T.EnumBase(t)
	if !i.Fits(T.Bits(base), !T.IsUnsigned(base)) {
		return types.EnumMember{}, false
	}
	return T.EnumMemberOf(t, int64(i.Uint64()))
}

// noSuchMember reports a constant that meets a closed enum and has the value of none
// of its members.
func (c *checker) noSuchMember(node int32, value string, t types.Type) {
	name := c.typeName(t)
	message := "the constant `" + value + "` is no member of `" + name + "`"
	if written := c.text(node); written != value {
		// A constant with a name, or one that is computed: what it comes to is said.
		message = "`" + written + "`, which is " + value + ", is no member of `" + name + "`"
	}
	d := diag.Diagnostic{
		Code:    diag.NoSuchMember,
		Message: message,
		Primary: diag.Label{Span: c.span(node), Text: "no member of `" + name + "` has the value " + value},
		Notes:   []string{"a closed enum has only the values of its members; those of `" + name + "` are " + c.membersOf(t)},
		Help:    []string{"name the member that is meant"},
	}
	if len(c.info.Types.EnumMembers(t)) == 0 {
		d.Notes = []string{"a closed enum has only the values of its members"}
	}
	if decl := c.info.Types.Decl(t); decl != 0 {
		d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "`" + name + "` is declared here, and its members are its only values"}}
	}
	c.report(d)
}

// asNumber writes an operand as the number of a member, for a help: a value of a
// closed enum is converted to the integer type under it, and anything else stays as it
// is written.
func (c *checker) asNumber(x operand) string {
	text := c.text(x.node)
	if x.mode == modeNone || c.info.Types.IsUntyped(x.typ) || !c.isEnum(x.typ) {
		return text
	}
	return c.typeName(c.info.Types.EnumBase(x.typ)) + "(" + text + ")"
}

// enumOperator reports arithmetic on a closed enum: an operator with two operands, or
// with one when y has no node. side is the operand that is of the enum.
func (c *checker) enumOperator(at source.Span, op string, x operand, y operand, side operand) {
	T := &c.info.Types
	name := c.typeName(side.typ)
	computed := op + c.asNumber(x)
	if y.node != 0 {
		computed = c.asNumber(x) + " " + op + " " + c.asNumber(y)
	}
	d := diag.Diagnostic{
		Code:    diag.EnumOperator,
		Message: "the operator `" + op + "` is not defined on `" + name + "`, a closed enum",
		Primary: diag.Label{Span: at, Text: "the result could be a value that no member of `" + name + "` has"},
		Related: []diag.Label{{Span: c.span(side.node), Text: "this is " + c.a(side.typ)}},
		Notes:   []string{"a closed enum has only the values of its members, so its values are compared and never computed with"},
		Help:    []string{"compute with the number and convert the result, which is checked and yields `" + name + "?`: `" + name + "(" + computed + ")`"},
	}
	if x.mode == modeConst && (y.node == 0 || y.mode == modeConst) {
		// Constants are computed and converted when the program is compiled.
		d.Help = []string{"compute with the numbers and convert the result: `" + name + "(" + computed + ")` is checked when the program is compiled, and is a member of `" + name + "` or an error"}
	}
	// The other operand, when it has a type of its own that is no enum: the program
	// computes a value of that type, and the member is what does not fit.
	other := x
	if side.node == x.node {
		other = y
	}
	text := y.node != 0 && other.mode == modeConst && (other.val.Kind == constant.String || other.val.Kind == constant.Bool)
	if y.node != 0 && other.mode != modeNone && other.mode != modeInvalid && (text || !T.IsUntyped(other.typ) && !c.isEnum(other.typ)) {
		d.Primary.Text = "the other operand is " + c.kindOf(other) + ", and a member of `" + name + "` is no number to compute with"
		d.Help = []string{}
		number := c.typeName(T.EnumBase(side.typ)) + "(" + c.tree.Text(side.node) + ")"
		switch {
		case text:
		case T.IsInteger(other.typ):
			d.Fixes = []diag.Fix{{Span: c.span(side.node), Replacement: c.typeName(other.typ) + "(" + c.tree.Text(side.node) + ")", Text: "convert the member to its number"}}
		case T.IsFloat(other.typ):
			d.Fixes = []diag.Fix{{Span: c.span(side.node), Replacement: c.typeName(other.typ) + "(" + number + ")", Text: "convert the member to its number, and the number to " + c.a(other.typ)}}
		}
	}
	switch op {
	case "|", "&", "^", "&^":
		d.Notes = append(d.Notes, "flags that are combined are written in Go's form, a defined integer type with a `const` block: that form stays open, so `Read | Write` is a value of it")
	}
	c.report(d)
}

// memberOfType reports `State.Idle`, a member written after its type as other
// languages write it, and `State.Idel`, a name that no member has. The members of a
// closed enum are constants of the scope the type is declared in. It reports whether
// it took the selector as such a mistake: a method of the type is left to the caller.
func (c *checker) memberOfType(node int32, typeNode int32, name string, t types.Type) bool {
	T := &c.info.Types
	for _, m := range T.Methods(t) {
		if m.Name == name {
			return false
		}
	}
	enum := c.typeName(t)
	// The package of the type, as it is written here, goes before the member.
	prefix := ""
	if written := c.tree.Text(typeNode); strings.LastIndexByte(written, '.') >= 0 {
		prefix = written[:strings.LastIndexByte(written, '.')+1]
	}
	for _, m := range T.EnumMembers(t) {
		if m.Name != name || (T.Package(t) >= 0 && c.hidden(m.Name, T.Package(t))) {
			continue
		}
		c.report(diag.Diagnostic{
			Code:    diag.NoFieldOrMethod,
			Message: "`" + name + "` is a member of `" + enum + "`, and a member is written without its type",
			Primary: diag.Label{Span: c.span(node), Text: "written `" + prefix + name + "`"},
			Notes:   []string{"the members of a closed enum are constants of the package that declares it, as the constants of a `const` block are: `" + prefix + name + "` is of type `" + enum + "` wherever it is written"},
			Fixes:   []diag.Fix{{Span: c.span(node), Replacement: prefix + name, Text: "name the member"}},
		})
		return true
	}
	c.report(diag.Diagnostic{
		Code:    diag.NoFieldOrMethod,
		Message: "`" + enum + "` has no member and no method named `" + name + "`",
		Primary: diag.Label{Span: c.span(c.tree.Node(node).B), Text: "not a member of `" + enum + "`"},
		Notes:   []string{"the members of `" + enum + "` are " + c.membersOf(t), "a member is written without its type, as `" + prefix + c.firstMember(t) + "`"},
	})
	return true
}

// enumAsNumber reports a value of a closed enum where an integer is needed: an index, a
// length, a count. The fix writes the conversion to `int`. It reports whether x was one.
func (c *checker) enumAsNumber(x operand, node int32, code string, what string) bool {
	if x.mode == modeInvalid || x.mode == modeNone || c.info.Types.IsUntyped(x.typ) || !c.isEnum(x.typ) {
		return false
	}
	name := c.typeName(x.typ)
	c.report(diag.Diagnostic{
		Code:    code,
		Message: what + " must be an integer, and `" + c.text(node) + "` is of type `" + name + "`, a closed enum",
		Primary: diag.Label{Span: c.span(node), Text: "a member of `" + name + "`, not a number"},
		Notes:   []string{"a closed enum is no integer: its values are names from a fixed set, and a member has a number only as what it is stored as"},
		Fixes:   []diag.Fix{{Span: c.span(node), Replacement: "int(" + c.text(node) + ")", Text: "convert it to its number"}},
	})
	return true
}

// enumStep reports `++` or `--` on a value of a closed enum.
func (c *checker) enumStep(at source.Span, op string, x operand) {
	name := c.typeName(x.typ)
	sign := "+"
	if op == "--" {
		sign = "-"
	}
	base := c.typeName(c.info.Types.EnumBase(x.typ))
	c.report(diag.Diagnostic{
		Code:    diag.EnumOperator,
		Message: "`" + op + "` is not defined on `" + name + "`, a closed enum",
		Primary: diag.Label{Span: at, Text: "the result could be a value that no member of `" + name + "` has"},
		Notes:   []string{"a closed enum has only the values of its members, so its values are compared and never computed with"},
		Help:    []string{"compute with the number and convert the result, which is checked and yields `" + name + "?`: `" + name + "(" + base + "(" + c.text(x.node) + ") " + sign + " 1)`"},
	})
}

// enumConversion checks a conversion `T(x)` in which the type or the value is a closed
// enum. It reports whether the conversion is one it rules on; a value of T converted to
// T is left to the rule of every type.
//
//   - To an enum, a constant is checked here and stays a constant: it is a member or an
//     error that lists the members.
//   - To an enum, a number or a member of another enum known only when the program runs
//     yields `T?`. The test is on the value as it stands, before any narrowing.
//   - From an enum, every integer type is allowed and yields the value of the member.
//   - A float and a string are refused both ways, and so is every other type.
func (c *checker) enumConversion(node int32, arg int32, x operand, target types.Type) (operand, bool) {
	T := &c.info.Types
	to := c.isEnum(target)
	untyped := T.IsUntyped(x.typ)
	from := !untyped && c.isEnum(x.typ)
	if to && x.typ == target {
		if x.mode == modeConst {
			return operand{mode: modeConst, typ: target, val: x.val}, true
		}
		return operand{}, false
	}
	if untyped && x.mode != modeConst {
		// A number with no type that is computed when the program runs, as a shift of a
		// constant by a variable: it takes its own type first.
		if x.typ != types.UntypedInt && x.typ != types.UntypedRune {
			c.noEnumConversion(node, arg, x, target)
			return invalid(), true
		}
		c.convertUntyped(&x, T.Default(x.typ))
		if x.mode == modeInvalid {
			return invalid(), true
		}
		untyped = false
	}
	number := false
	switch {
	case untyped:
		number = x.val.Kind == constant.Integer || x.val.Kind == constant.Float
	default:
		number = T.IsInteger(x.typ) || from
	}
	switch {
	case to && !number:
		c.noEnumConversion(node, arg, x, target)
		return invalid(), true
	case to && x.mode == modeConst:
		v, ok := c.represent(x.val, target, arg)
		if !ok {
			return invalid(), true
		}
		return operand{mode: modeConst, typ: target, val: v}, true
	case to:
		c.info.Calls[node] = Call{Kind: CallToEnum}
		return operand{mode: modeValue, typ: T.Optional(target)}, true
	case !T.IsInteger(target):
		c.noEnumConversion(node, arg, x, target)
		return invalid(), true
	case x.mode == modeConst:
		v, ok := c.represent(x.val, target, arg)
		if !ok {
			return invalid(), true
		}
		return operand{mode: modeConst, typ: target, val: v}, true
	}
	return operand{mode: modeValue, typ: target}, true
}

// noEnumConversion reports a conversion with a closed enum that does not exist: the
// other type is no integer type and no closed enum.
func (c *checker) noEnumConversion(node int32, arg int32, x operand, target types.Type) {
	T := &c.info.Types
	n := c.tree.Node(node)
	to := c.isEnum(target)
	enum, other := target, x.typ
	if !to {
		enum, other = x.typ, target
	}
	name := c.typeName(enum)
	base := c.typeName(T.EnumBase(enum))
	d := diag.Diagnostic{
		Code:    diag.EnumConversion,
		Message: "`" + c.text(arg) + "`, which is " + c.describe(x) + ", cannot be converted to `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: n.Span, Text: "no conversion from " + c.kindOf(x) + " to `" + c.typeName(target) + "`"},
		Notes:   []string{"a closed enum converts with the integer types and with other closed enums, and with nothing else: `" + name + "(n)` of a number known when the program runs yields `" + name + "?`, and `" + base + "(v)` is the number of a member"},
	}
	if to {
		d.Primary.Text = "`" + name + "` is a closed enum, and this is no integer"
	} else {
		d.Primary.Text = "`" + c.text(arg) + "` is a member of `" + name + "`, and `" + c.typeName(target) + "` is no integer type"
	}
	switch {
	case T.IsNumeric(other) && !T.IsInteger(other) || other == types.UntypedFloat:
		if to {
			d.Notes = append(d.Notes, "Go converts a float to an integer type by cutting off its fraction; a member is never reached that way without it being written")
			d.Help = []string{"convert the float to an integer first, which cuts off its fraction: `" + c.text(n.A) + "(" + base + "(" + c.text(arg) + "))`"}
		} else {
			d.Fixes = []diag.Fix{{Span: c.span(arg), Replacement: base + "(" + c.tree.Text(arg) + ")", Text: "convert the member to its number first"}}
		}
	case T.IsString(other) || other == types.UntypedString:
		if to {
			d.Notes = append(d.Notes, "the names of the members are not kept in the program, so no text is looked up among them")
			d.Help = []string{"compare the text in a `switch` and return the member for each: `case \"" + c.firstMember(enum) + "\": return " + c.firstMember(enum) + "`"}
		} else {
			d.Notes = append(d.Notes, "in Go, `string(n)` of an integer is the text of the code point `n`: neither the name of the member nor its digits")
			d.Help = []string{"for the name, write a `String` method on `" + name + "` with a `switch` over its members"}
		}
	}
	c.report(d)
}

// firstMember returns the name of the first member of a closed enum, for an example in a
// help.
func (c *checker) firstMember(t types.Type) string {
	members := c.info.Types.EnumMembers(t)
	if len(members) == 0 {
		return "Member"
	}
	return members[0].Name
}

// Info.Aux of a `switch` on a closed enum that has no `default`.
const (
	// SwitchNamesAll: the cases name every member, so the switch has a clause for every
	// value of the type.
	SwitchNamesAll = 1
	// SwitchReported: the switch was reported for the members it leaves out.
	SwitchReported = 2
)

// enumSwitch holds a `switch` on a closed enum that has no `default` to the rule of the
// type: its cases name every member. named says which members the cases name, by value,
// and opaque is the first case that is no constant, if there is one: nothing proves what
// such a case covers, so a switch that has one needs a `default`.
func (c *checker) enumSwitch(node int32, t types.Type, named map[int64]bool, opaque int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	name := c.typeName(t)
	// Whether the switch can reach its end already: adding empty cases then changes
	// nothing about what follows it.
	open := c.tree.ListLen(n.C) == 0 || c.broken[node]
	for i := 0; i < c.tree.ListLen(n.C); i++ {
		clause := c.tree.Node(c.tree.ListAt(n.C, i))
		length := c.tree.ListLen(clause.B)
		if length == 0 {
			open = true
			continue
		}
		last := c.tree.ListAt(clause.B, length-1)
		if c.tree.Node(last).Kind != syntax.NodeFallthrough && !c.terminates(last) {
			open = true
		}
	}
	indent := c.indentOf(node)
	end := n.Span.End
	lineStart := c.lineStart(end - 1)
	if opaque != 0 {
		d := diag.Diagnostic{
			Code:    diag.EnumSwitch,
			Message: "this `switch` on `" + name + "` has a case that is no constant, so it needs a `default`",
			Primary: diag.Label{Span: c.span(opaque), Text: "nothing proves which members of `" + name + "` this covers"},
			Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.a(t) + ", a closed enum"}},
			Notes:   []string{"a `switch` on a closed enum names every member in its cases, or has a `default`; a case that is computed when the program runs names none"},
		}
		if open && lineStart >= 0 {
			d.Fixes = []diag.Fix{{Span: source.Span{Start: lineStart, End: lineStart}, Replacement: indent + "default:\n", Text: "add a `default`"}}
		} else {
			d.Help = []string{"add a `default:`"}
		}
		c.report(d)
		c.info.Aux[node] = SwitchReported
		return
	}
	// A member of another package that is not exported has no name here: no case can be
	// written for it, and a `default` takes its place.
	prefix := ""
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		prefix = name[:dot+1]
	}
	missing, unnamed := []string{}, []string{}
	add := ""
	for _, m := range T.EnumMembers(t) {
		if named[m.Value] {
			continue
		}
		missing = append(missing, "`"+prefix+m.Name+"`")
		if T.Package(t) >= 0 && c.hidden(m.Name, T.Package(t)) {
			unnamed = append(unnamed, "`"+m.Name+"`")
			continue
		}
		add += indent + "case " + prefix + m.Name + ":\n"
	}
	if len(missing) == 0 {
		c.info.Aux[node] = SwitchNamesAll
		return
	}
	adding := pick(len(missing) == 1, "add the missing case", "add the missing cases")
	private := ""
	if len(unnamed) > 0 {
		add += indent + "default:\n"
		private = list(unnamed) + pick(len(unnamed) == 1, " is not exported, so it", " are not exported, so they") + " cannot be named outside package `" + c.info.Packages[T.Package(t)].Path + "`"
		adding = pick(len(unnamed) == len(missing), "add a `default`: ", "add the cases that can be written and a `default`: ") + private
	}
	d := diag.Diagnostic{
		Code:    diag.EnumSwitch,
		Message: "this `switch` does not name every member of `" + name + "`",
		Primary: diag.Label{Span: c.span(n.B), Text: "no case for " + list(missing)},
		Notes:   []string{"a `switch` on a closed enum has a case for every member, or a `default`; that is how the compiler shows every place a new member has to be dealt with"},
	}
	if decl := T.Decl(t); decl != 0 {
		d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the members of `" + name + "` are declared here"}}
	}
	switch {
	case open && lineStart >= 0:
		d.Fixes = []diag.Fix{{Span: source.Span{Start: lineStart, End: lineStart}, Replacement: add, Text: adding}}
	case len(unnamed) > 0:
		d.Help = []string{"add a `default:`; " + private}
	default:
		d.Help = []string{"add a case for " + list(missing) + ", or a `default:`"}
	}
	c.report(d)
	c.info.Aux[node] = SwitchReported
}

// enumInside returns the closed enum that a type of an `extern` signature is or names:
// the type itself, or what a typed raw pointer leads to, through arrays, structs, cells
// and the other types that hold values. It returns types.Invalid when there is none. C
// could write any number where the enum is. A type that is passed by value and is no
// enum is left to the rule that says what C has in its place.
func (c *checker) enumInside(t types.Type, depth int) types.Type {
	T := &c.info.Types
	if t == types.Invalid || depth > 8 {
		return types.Invalid
	}
	c.resolveNamed(t)
	switch {
	case T.IsEnum(t):
		return t
	case T.IsRawTyped(t):
		return c.enumInside(T.Elem(T.Underlying(t)), depth+1)
	case depth == 0:
		return types.Invalid
	case T.IsCell(t):
		return c.enumInside(T.CellElem(t), depth+1)
	}
	switch T.Under(t) {
	case types.KindArray, types.KindPointer, types.KindSlice, types.KindOptional:
		return c.enumInside(T.Elem(T.Underlying(t)), depth+1)
	case types.KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			if e := c.enumInside(T.Field(t, i).Type, depth+1); e != types.Invalid {
				return e
			}
		}
	}
	return types.Invalid
}

// enumWanted says, in a message about a value of the wrong type, what to write when a
// closed enum is on one side and a type it does not convert with by itself is on the
// other: a number where a member is expected, a member where a float is expected, a
// member of another enum. It reports whether it had something to say.
func (c *checker) enumWanted(d *diag.Diagnostic, found types.Type, target types.Type, node int32) bool {
	T := &c.info.Types
	if found == types.Invalid || target == types.Invalid || T.IsUntyped(found) {
		return false
	}
	switch {
	case c.isEnum(target) && (T.IsInteger(found) || c.isEnum(found)):
		name := c.typeName(target)
		d.Notes = append(d.Notes, "a closed enum has only the values of its members, so "+pick(c.isEnum(found), "a member of another enum", "a number")+" becomes "+c.a(target)+" by a conversion that is checked")
		d.Help = []string{"`" + name + "(" + c.text(node) + ")` yields `" + name + "?`, which is none when no member of `" + name + "` has the value: say what happens then, as in `" + name + "(" + c.text(node) + ") or { ... }`"}
		if v := c.info.ValueOf[c.strip(node)]; v.Kind == constant.Integer {
			// A constant is converted when the program is compiled.
			d.Help = []string{"`" + name + "(" + c.text(node) + ")` converts the constant when the program is compiled: it is a member of `" + name + "` when one has the value " + v.String() + ", and an error otherwise"}
		}
		return true
	case c.isEnum(found) && T.IsNumeric(target) && !T.IsInteger(target):
		base := c.typeName(T.EnumBase(found))
		d.Notes = append(d.Notes, "a closed enum converts with the integer types only")
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(target) + "(" + base + "(" + c.tree.Text(node) + "))", Text: "convert the member to its number, and that to `" + c.typeName(target) + "`"}}
		return true
	}
	return false
}
