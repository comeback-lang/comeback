package check

import (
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
// in the scope the type is declared in. A line that gives values is read as a line of a
// `const` block is, with `iota` as the number of the line. A line that gives none
// declares one member, which counts on from the member above it: its value is that one
// plus one, and 0 when it is the first. A line named `_` declares no member; its object
// is kept for the value that the line below counts on from.
func (c *checker) declareMembers(typeObj int32, enum int32) {
	n := c.tree.Node(enum)
	above := int32(0)
	objs := []int32{}
	for j := 0; j < c.tree.ListLen(n.B); j++ {
		spec := c.tree.ListAt(n.B, j)
		s := c.tree.Node(spec)
		from := int32(0)
		if c.tree.ListLen(s.C) > 0 {
			from = spec
		}
		for k := 0; k < c.tree.ListLen(s.A); k++ {
			ident := c.tree.ListAt(s.A, k)
			obj := c.add(Object{Kind: ObjConst, Name: c.tree.Name(ident), Ident: ident, Func: -1, spec: spec, from: from, place: int32(k), iota: int64(j), member: typeObj + 1, above: above})
			objs = append(objs, obj)
			c.declare(obj)
		}
		if len(objs) > 0 {
			above = objs[len(objs)-1]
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
		c.basing[typeObj] = true
		base = c.typ(enum.A)
		if base != types.Invalid {
			c.resolveNamed(base)
		}
		c.basing[typeObj] = false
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
	blanks := []int32{}
	named := 0
	for _, m := range objs {
		if c.info.Objects[m].state == unresolved {
			c.resolveConst(m)
		}
		mo := c.info.Objects[m]
		if mo.Name == "_" {
			// The line leaves its value out and declares no member.
			if base != types.Invalid && mo.state == resolved && mo.Type != types.Invalid {
				blanks = append(blanks, m)
			}
			continue
		}
		named++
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
			c.membersAlike(o.Name, c.info.Objects[first[same]], mo)
			continue
		}
		members = append(members, types.EnumMember{Name: mo.Name, Value: value, Ident: mo.Ident})
		first = append(first, m)
	}
	for _, b := range blanks {
		bo := c.info.Objects[b]
		for i, m := range members {
			if m.Value == int64(bo.Value.I.Uint64()) {
				c.givenWhatIsLeftOut(o.Name, c.info.Objects[first[i]], bo)
				break
			}
		}
	}
	if named == 0 && base != types.Invalid {
		enum := c.tree.Node(spec.B)
		d := diag.Diagnostic{
			Code:    diag.BadEnum,
			Message: "enum `" + o.Name + "` has no members",
			Primary: diag.Label{Span: source.Span{Start: enum.Span.Start, End: enum.Span.End}, Text: "a type with no value"},
			Notes:   []string{"the members of a closed enum are its only values: with none, no variable of `" + o.Name + "` could ever be given a value"},
			Help:    []string{"declare the members between the braces, one on a line: `type " + o.Name + " enum { First; Second }`"},
		}
		if len(objs) > 0 {
			d.Notes = append(d.Notes, "a line named `_` leaves its value out and declares no member")
		}
		c.report(d)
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

// membersAlike reports two members of one enum that have the same value.
func (c *checker) membersAlike(enum string, first Object, second Object) {
	value := second.Value.I.String()
	// The second is written as the first, `Default = Idle`: a second name for one
	// value is what is meant, and how the first came to its value is beside the point.
	alias := second.from != 0 && c.tree.Text(c.tree.ListAt(c.tree.Node(second.from).C, int(second.place))) == first.Name
	// A member that is given no value: where its value comes from is said.
	counted := func(o Object) string {
		if o.from != 0 || alias {
			return ""
		}
		if o.above == 0 {
			return ", as the first member"
		}
		if above := c.info.Objects[o.above]; above.Name != "_" {
			return ", counted on from `" + above.Name + "`"
		}
		return ", counted on from the line above"
	}
	d := diag.Diagnostic{
		Code:    diag.EnumSameValue,
		Message: "members `" + first.Name + "` and `" + second.Name + "` of `" + enum + "` have the same value, " + value,
		Primary: diag.Label{Span: c.span(second.Ident), Text: "`" + second.Name + "` is " + value + " here" + counted(second)},
		Related: []diag.Label{{Span: c.span(first.Ident), Text: "`" + first.Name + "` is " + value + " here" + counted(first)}},
		Notes:   []string{"the members of a closed enum are its values, so each has a value of its own: a `switch` could not tell the two apart, and nothing could say which name the value has"},
		Help:    []string{"to give `" + first.Name + "` a second name, declare it outside the enum: `const " + second.Name + " = " + first.Name + "`"},
	}
	switch {
	case second.from == 0:
		d.Notes = append(d.Notes, "`"+second.Name+"` is given no value, so it has the value of the member above it plus one")
		d.Help = []string{"give `" + second.Name + "` a value of its own" + c.ownValue(second)}
	case first.from == 0 && !alias:
		d.Notes = append(d.Notes, pick(first.above == 0, "`"+first.Name+"` is given no value, and the first member then has the value 0", "`"+first.Name+"` is given no value, so it has the value of the member above it plus one"))
		d.Help = append(d.Help, "to keep both, give one of them a value that no member has"+c.ownValue(second))
	}
	c.report(d)
}

// givenWhatIsLeftOut reports a member that has the value which a line named `_` leaves
// out of the same enum: the two lines say opposite things about one value.
func (c *checker) givenWhatIsLeftOut(enum string, member Object, blank Object) {
	value := blank.Value.I.String()
	at, other := member, blank
	atText, otherText := "`"+member.Name+"` is "+value+" here", "this line leaves "+value+" out"
	if blank.iota > member.iota {
		at, other = blank, member
		atText, otherText = otherText, atText
	}
	c.report(diag.Diagnostic{
		Code:    diag.EnumSameValue,
		Message: "member `" + member.Name + "` of `" + enum + "` has the value " + value + ", which a line named `_` leaves out",
		Primary: diag.Label{Span: c.span(at.Ident), Text: atText},
		Related: []diag.Label{{Span: c.span(other.Ident), Text: otherText}},
		Notes:   []string{"a line named `_` declares no member: it says that no member of `" + enum + "` has its value, and `" + member.Name + "` has that value"},
		Help:    []string{"remove the line named `_`, or give `" + member.Name + "` a value of its own" + c.ownValue(member)},
	})
}

// freeValue returns a value that no line of a closed enum has yet, for a help: the one
// after the greatest that is given or, where the type under the enum cannot hold that,
// the nearest one below it that is free. It reports false when it finds none.
func (c *checker) freeValue(typeObj int32) (string, bool) {
	T := &c.info.Types
	base := c.enumBase(typeObj)
	if base == types.Invalid {
		return "", false
	}
	greatest, any := constant.Int{}, false
	taken := map[string]bool{}
	for _, m := range c.enums[typeObj] {
		mo := c.info.Objects[m]
		if mo.state != resolved || mo.Type == types.Invalid {
			continue
		}
		taken[mo.Value.I.String()] = true
		if !any || constant.Cmp(mo.Value.I, greatest) > 0 {
			greatest, any = mo.Value.I, true
		}
	}
	one := constant.FromInt64(1)
	if next, ok := constant.Add(greatest, one); ok && next.Fits(T.Bits(base), !T.IsUnsigned(base)) {
		return next.String(), true
	}
	next := greatest
	for tries := 0; tries < 1024; tries++ {
		below, ok := constant.Sub(next, one)
		if !ok || !below.Fits(T.Bits(base), !T.IsUnsigned(base)) {
			break
		}
		if !taken[below.String()] {
			return below.String(), true
		}
		next = below
	}
	return "", false
}

// ownValue returns the end of a help that tells the program to give a member a value of
// its own: an example with a value that is free, where there is one.
func (c *checker) ownValue(member Object) string {
	if free, ok := c.freeValue(member.member - 1); ok {
		return ", as in `" + member.Name + " = " + free + "`"
	}
	return ""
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
// the enum. The value is an integer constant that the integer type under the enum can
// hold: what the line gives, with no type or of that integer type, or the value of the
// member above plus one when the line gives none.
func (c *checker) memberValue(obj int32) (types.Type, constant.Value) {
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
			Message: pick(n == 1, pick(o.Name == "_", "a line", "member `"+o.Name+"`"), "a line") + " of `" + enum.Name + "` is written with a type",
			Primary: diag.Label{Span: c.span(spec.B), Text: "the members of `" + enum.Name + "` are of type `" + enum.Name + "`"},
			Notes:   []string{"every member of a closed enum has the type of the enum, and the integer type they are stored as is written once, after `enum`"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(last).End, End: c.span(spec.B).End}, Replacement: "", Text: "remove the type"}},
		})
	}
	base := c.enumBase(typeObj)
	if base == types.Invalid || enum.Type == types.Invalid {
		return types.Invalid, constant.Value{}
	}
	// What the value is called in a message: `_` declares no member.
	what := "member `" + o.Name + "` of `" + enum.Name + "`"
	if o.Name == "_" {
		what = "the line named `_` in `" + enum.Name + "`"
	}
	var x operand
	value := o.Ident
	counted := ""
	if o.from == 0 {
		// The line gives no value: it declares one member, which counts on.
		if n != 1 {
			if o.place == 0 {
				c.joinedByCommas(enum.Name, names)
			}
			return types.Invalid, constant.Value{}
		}
		next := constant.FromInt64(0)
		if o.above != 0 {
			if c.info.Objects[o.above].state == unresolved {
				c.resolveConst(o.above)
			}
			above := c.info.Objects[o.above]
			if above.state == resolving {
				// The member above needs this one for its own value. It is reported
				// where it names this one, or a member that counts on from it.
				if c.countCycle == 0 {
					c.countCycle = o.above
				}
				return types.Invalid, constant.Value{}
			}
			if above.Type == types.Invalid {
				// The mistake above was reported, and it is this line's too: one
				// mistake, one message.
				return types.Invalid, constant.Value{}
			}
			next, _ = constant.Add(above.Value.I, constant.FromInt64(1))
			counted = "`" + o.Name + "` is given no value, so it has the value of `" + above.Name + "` plus one, " + next.String()
			if above.Name == "_" {
				counted = "`" + o.Name + "` is given no value, so it has the value of the line above it plus one, " + next.String()
			}
		}
		x = operand{mode: modeConst, typ: types.UntypedInt, val: constant.MakeInt(next), node: o.Ident}
	} else {
		if count := c.tree.ListLen(spec.C); count != n {
			if o.place == 0 {
				c.countMismatch(names, spec.C, "member", false)
			}
			return types.Invalid, constant.Value{}
		}
		value = c.tree.ListAt(spec.C, int(o.place))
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
				Message: "the value of " + what + " is not constant",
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
			Message: what + " is given " + given,
			Primary: diag.Label{Span: c.span(value), Text: "expected an integer constant"},
			Notes:   []string{"the value of a member is an integer constant with no type, or one of type `" + c.typeName(base) + "`, which the members of `" + enum.Name + "` are stored as"},
		}
		if T.IsInteger(x.typ) {
			d.Primary.Text = "this is " + c.a(x.typ) + ", and the members of `" + enum.Name + "` are stored as `" + c.typeName(base) + "`"
			d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: c.typeName(base) + "(" + c.tree.Text(value) + ")", Text: "convert it to `" + c.typeName(base) + "`"}}
		}
		c.report(d)
		return types.Invalid, constant.Value{}
	}
	reported := len(c.diags)
	v, ok := c.represent(x.val, base, value)
	if !ok {
		if len(c.diags) == reported+1 {
			// The message is that of any constant; where the value and the type come
			// from is said.
			d := &c.diags[reported]
			if counted != "" {
				d.Notes = append(d.Notes, counted)
				d.Help = append(d.Help, "give "+pick(o.Name == "_", "this line", "`"+o.Name+"`")+" a value that `"+c.typeName(base)+"` can hold, or write a wider type after `enum`")
			}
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

// openEnum returns the object of a closed enum whose declaration is still being
// resolved, so that the values of its members are not all known; 0 for another type.
func (c *checker) openEnum(t types.Type) int32 {
	if t == types.Invalid || c.info.Types.Kind(t) != types.KindNamed {
		return 0
	}
	decl := c.info.Types.Decl(t)
	if decl == 0 {
		return 0
	}
	obj := c.info.Ref[c.tree.Node(decl).A]
	if _, enum := c.enums[obj]; !enum || obj == 0 || c.info.Objects[obj].state != resolving {
		return 0
	}
	return obj
}

// enumNotComplete reports what needs a closed enum to be complete inside the
// declaration of that enum, where it is not: a constant that would be one of its
// members, or a type whose declaration needs the enum. text says what is at use, and
// help what to write instead, where there is something.
func (c *checker) enumNotComplete(use int32, enum int32, text string, help string) {
	if c.circleOfEnum(enum) {
		return
	}
	o := c.info.Objects[enum]
	d := diag.Diagnostic{
		Code:    diag.InitCycle,
		Message: "`" + o.Name + "` is defined in terms of itself",
		Primary: diag.Label{Span: c.span(use), Text: text + ", while the values of the members of `" + o.Name + "` are computed"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"a closed enum is complete when the value of every member is known; until then it is the type of no value, so the value of a member cannot need one"},
	}
	if help != "" {
		d.Help = []string{help}
	}
	c.report(d)
}

// circleOfEnum notes that a circle is reported for the declaration of a closed enum, at
// the enum or at one of its members, and reports whether one was reported for the same
// declaration before. For every other object it reports false.
func (c *checker) circleOfEnum(obj int32) bool {
	enum := obj
	if o := c.info.Objects[obj]; o.member != 0 {
		enum = o.member - 1
	}
	if _, ok := c.enums[enum]; !ok {
		return false
	}
	before := c.circled[enum]
	c.circled[enum] = true
	return before
}

// countsOnItself reports a member whose value needs a member below it that is given no
// value: that one counts on from the members above it, up to the member itself. use is
// where the member names the one below, used.
func (c *checker) countsOnItself(use int32, used int32) {
	rootObj := c.countCycle
	root := c.info.Objects[rootObj]
	c.countCycle = 0
	o := c.info.Objects[used]
	if o.member == 0 || o.from != 0 || o.above == 0 {
		c.selfReference(use, rootObj)
		return
	}
	if c.circleOfEnum(rootObj) {
		return
	}
	chain := "`" + o.Name + "` counts on from `" + c.info.Objects[o.above].Name + "`"
	for at := o.above; at != rootObj; {
		next := c.info.Objects[at]
		if next.from != 0 || next.above == 0 {
			break
		}
		chain += ", which counts on from `" + c.info.Objects[next.above].Name + "`"
		at = next.above
	}
	c.report(diag.Diagnostic{
		Code:    diag.InitCycle,
		Message: "`" + root.Name + "` is defined in terms of itself",
		Primary: diag.Label{Span: c.span(use), Text: chain},
		Related: []diag.Label{{Span: c.span(root.Ident), Text: "`" + root.Name + "` is declared here"}},
		Notes: []string{
			"the value of a constant must be known before the constant is used",
			"a member of a closed enum that is given no value has the value of the member above it plus one",
		},
		Help: []string{"give `" + o.Name + "` a value of its own, or write the value of `" + root.Name + "` without it"},
	})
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
	if open := c.openEnum(t); open != 0 {
		// Inside the declaration of the enum itself: which values it has is what is
		// being computed, so the question has no answer yet.
		c.enumNotComplete(node, open, "this constant would have to be a member of `"+name+"`", "inside the declaration of `"+name+"`, compute with the number of a member: `"+c.typeName(c.enumBase(open))+"(...)` around a member is an integer constant")
		return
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
	if label, ok := c.declaredParam(t); ok && c.info.Types.IsParam(t) {
		d.Related = []diag.Label{label}
		d.Notes = append(d.Notes, "`"+name+"` stands for a closed enum, and a number is converted to one only when it is the value of a member")
	} else if decl := c.info.Types.Decl(t); decl != 0 {
		d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "`" + name + "` is declared here, and its members are its only values"}}
		// A value that the declaration leaves out on purpose: the line that does it.
		if typeObj := c.info.Ref[c.tree.Node(decl).A]; typeObj != 0 {
			for _, m := range c.enums[typeObj] {
				if mo := c.info.Objects[m]; mo.Name == "_" && mo.state == resolved && mo.Type != types.Invalid && mo.Value.I.String() == value {
					d.Related = append(d.Related, diag.Label{Span: c.span(mo.Ident), Text: "this line leaves the value " + value + " out"})
					break
				}
			}
		}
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
	if c.openEnum(side.typ) != 0 {
		// Inside the declaration of the enum: the value of a member is a number, and
		// a conversion to the enum would need the enum to be complete.
		d.Help = []string{"compute with the numbers: `" + computed + "` is an integer constant, which is what the value of a member is"}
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
			d.Fixes = []diag.Fix{{Span: source.Span{Start: lineStart, End: lineStart}, Replacement: indent + "default:\n", Text: "add a `default`", Choice: true}}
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
		d.Fixes = []diag.Fix{{Span: source.Span{Start: lineStart, End: lineStart}, Replacement: add, Text: adding, Choice: true}}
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
	return c.enumWithin(t, depth, enumReach)
}

// enumReach is how many types deep a closed enum is looked for.
const enumReach = 8

// enumWithin is enumInside with the reach that it has.
func (c *checker) enumWithin(t types.Type, depth int, reach int) types.Type {
	return c.enumBehind(t, depth, reach, map[types.Type]int{})
}

// enumBehind is enumWithin for a type that was reached on the way. seen has the structs that were looked
// into, and how deep each of them lay: from further away nothing more is in reach. The types of a library
// lead to each other on many ways, and each of them is looked into once or twice so.
func (c *checker) enumBehind(t types.Type, depth int, reach int, seen map[types.Type]int) types.Type {
	T := &c.info.Types
	if t == types.Invalid || depth > reach {
		return types.Invalid
	}
	c.resolveNamed(t)
	switch {
	case T.IsEnum(t):
		return t
	case T.IsRawTyped(t):
		return c.enumBehind(T.Elem(T.Underlying(t)), depth+1, reach, seen)
	case depth == 0:
		return types.Invalid
	case T.IsCell(t):
		return c.enumBehind(T.CellElem(t), depth+1, reach, seen)
	}
	switch T.Under(t) {
	case types.KindArray, types.KindPointer, types.KindShared, types.KindSlice, types.KindOptional, types.KindChan:
		return c.enumBehind(T.Elem(T.Underlying(t)), depth+1, reach, seen)
	case types.KindStruct:
		if at, looked := seen[t]; looked && at <= depth {
			return types.Invalid
		}
		seen[t] = depth
		for i := 0; i < T.NumFields(t); i++ {
			if e := c.enumBehind(T.Field(t, i).Type, depth+1, reach, seen); e != types.Invalid {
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

// enumOf returns the closed enum that a member of a union is, by itself or as what an
// optional holds, and types.Invalid for every other type.
func (c *checker) enumOf(t types.Type) types.Type {
	T := &c.info.Types
	if t == types.Invalid {
		return types.Invalid
	}
	c.resolveNamed(t)
	// However many times the enum is made optional: a `State??` holds a `State`.
	for depth := 0; depth < 16 && T.Under(t) == types.KindOptional; depth++ {
		t = T.Elem(T.Underlying(t))
		if t == types.Invalid {
			return types.Invalid
		}
		c.resolveNamed(t)
	}
	if T.IsEnum(t) {
		return t
	}
	return types.Invalid
}

// constantInUnion says, in a message about a constant with no type that fits no type of
// a union, that the union lists closed enums and that the constant is none of their
// members by itself: the program names the member. When one member of one enum has the
// value, the fix writes it; when several have, the help lists them. It reports whether
// the union lists an enum and the constant is a number.
func (c *checker) constantInUnion(d *diag.Diagnostic, node int32, target types.Type, untyped bool) bool {
	T := &c.info.Types
	if target == types.Invalid || !untyped {
		return false
	}
	// The union may be what an optional holds, or the value of a result: the constant
	// goes the same way into each of them.
	for depth := 0; depth < 16; depth++ {
		switch {
		case T.Under(target) == types.KindOptional:
			target = T.Elem(T.Underlying(target))
		case T.Under(target) == types.KindResult && T.Kind(T.Value(target)) != types.KindTuple:
			target = T.Value(target)
		default:
			depth = 16
		}
		if target == types.Invalid {
			return false
		}
	}
	v := c.info.ValueOf[c.strip(node)]
	if !T.IsUnion(target) || (v.Kind != constant.Integer && v.Kind != constant.Float) {
		return false
	}
	// The constant as the program wrote it, when it is one literal.
	text := "`" + c.text(node) + "`"
	enums, named := []string{}, []string{}
	written := ""
	// Whether the one name can be written here and is the whole answer: no member
	// that is not exported has the value too, and the name means the member here.
	sure := true
	for i := 0; i < T.NumMembers(target); i++ {
		enum := c.enumOf(T.Member(target, i))
		if enum == types.Invalid {
			continue
		}
		name := c.typeName(enum)
		enums = append(enums, "`"+name+"`")
		whole, ok := constant.ToInt(v)
		if !ok {
			continue
		}
		m, ok := c.memberOf(enum, whole)
		if !ok {
			continue
		}
		if T.Package(enum) >= 0 && c.hidden(m.Name, T.Package(enum)) {
			named = append(named, "a member of `"+name+"` that is not exported")
			sure = false
			continue
		}
		// The package of the enum, as its name is written here, goes before the member.
		written = m.Name
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			written = name[:dot+1] + m.Name
		}
		named = append(named, "`"+written+"` of `"+name+"`")
		if o := c.info.Objects[c.lookup(written)]; o.Kind != ObjConst || o.member == 0 || o.Type != enum || o.Name != m.Name {
			// A local name hides the member where the constant is written.
			named[len(named)-1] += ", a name that means something else here"
			sure = false
		}
	}
	if len(enums) == 0 {
		return false
	}
	d.Notes = append(d.Notes, "a constant with no type is never taken as a member of a closed enum through a union: what the union holds would hang on the values that the members of "+list(enums)+" have, and a member added later could change it")
	switch {
	case len(named) == 0:
		d.Help = []string{"name the member that is meant"}
	case len(named) == 1 && sure:
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: written, Text: "name the member: " + text + " is the value of " + named[0]}}
	case len(named) == 1:
		d.Help = []string{"name the member that is meant: " + text + " is the value of " + named[0]}
	default:
		d.Help = []string{"name the member that is meant: " + text + " is the value of " + strings.Join(named[:len(named)-1], ", ") + " and of " + named[len(named)-1]}
	}
	return true
}
