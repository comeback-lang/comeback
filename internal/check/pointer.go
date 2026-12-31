package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds owning pointers, and the builtins that put a value on the heap, copy
// it, and take it out of a place that cannot be left empty: `new`, `clone`, `swap`,
// `replace`, `take` and `pop`.

// pointee returns what a pointer owns, or what a shared value leads to: a place when the
// pointer is one. What a pointer that can be given away points at can be taken out of it,
// which frees the allocation.
func (c *checker) pointee(x operand) operand {
	T := &c.info.Types
	y := operand{mode: modeValue, typ: T.Elem(x.typ)}
	if T.IsShared(x.typ) {
		// What is shared stays where it is, also behind a value that a call just made:
		// others may own it as well.
		if x.mode == modeVar {
			y.mode, y.root = modeVar, x.root
		} else {
			y.place, y.root = true, x.root
		}
		return y
	}
	if x.mode == modeVar {
		y.mode, y.root = modeVar, x.root
		if x.reach == reachWhole || x.reach == reachField {
			y.reach = reachPointee
		}
	}
	if x.mode != modeVar && x.place {
		// What a pointer owns that a conversion shows under another type: still a
		// part of the place the pointer lives in.
		y.place, y.root = true, x.root
		if x.reach == reachWhole || x.reach == reachField {
			y.reach = reachPointee
		}
	}
	return y
}

// deref checks `*p`: what a pointer owns, as a place. In front of a type it is the
// type of a pointer, as in the conversion `(*T)(x)`.
func (c *checker) deref(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	was := c.readFor()
	x := c.readPart(n.A)
	if x.mode == modeType {
		return operand{mode: modeType, typ: T.Pointer(x.typ)}
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	if _, _, ok := c.cursorOf(x.typ); ok && !c.inArena() {
		return c.atCursor(node, x, was)
	}
	if T.Points(x.typ) {
		return c.pointee(x)
	}
	if T.Under(x.typ) == types.KindRaw {
		// What a raw pointer points at: a place that no variable holds.
		y := c.rawPointee(node, n.A, x)
		if y.mode != modeInvalid {
			c.crossing(node, n.A, crossDeref)
		}
		return y
	}
	if _, _, ok := c.cursorOf(T.Elem(x.typ)); ok && T.Kind(x.typ) == types.KindOptional {
		c.mayBeAbsent(x, "`*` reads the value that a cursor is at, and `"+c.text(n.A)+"` "+c.lost(x.typ), true)
		return invalid()
	}
	if c.wraps(x.typ) && T.Points(T.Elem(x.typ)) {
		c.mayBeAbsent(x, "`*` reads what "+pick(T.IsShared(T.Elem(x.typ)), "is shared", "a pointer owns")+", and `"+c.text(n.A)+"` "+c.lost(x.typ), true)
		return invalid()
	}
	d := diag.Diagnostic{
		Code:    diag.InvalidOperation,
		Message: "`*` reads what a pointer owns, and `" + c.text(n.A) + "` is " + c.describe(x),
		Primary: diag.Label{Span: n.Span, Text: "`*` cannot be applied to " + c.kindOf(x)},
	}
	if c.readPacked(&d, n.A, x.typ, func(value types.Type) bool { return T.Under(value) == types.KindRaw }) {
		c.report(d)
		return invalid()
	}
	if x.root != 0 && x.mode == modeVar {
		// In Go this would be a pointer. Here a borrow is used like the value it borrows.
		o := c.info.Objects[x.root]
		star := source.Span{Start: n.Span.Start, End: c.span(n.A).Start}
		switch {
		case o.Param && o.Mode == types.ModeInout:
			d.Notes = []string{"an `inout` " + c.what(x.root) + " is used like the value it borrows: reading it reads the caller's value, and assigning to it changes the caller's value"}
			d.Fixes = []diag.Fix{{Span: star, Replacement: "", Text: "remove the `*`"}}
		case o.Borrow:
			d.Notes = []string{"a borrow is used like the value it borrows: reading it reads that value, and assigning to it writes through"}
			d.Fixes = []diag.Fix{{Span: star, Replacement: "", Text: "remove the `*`"}}
		}
		if len(d.Fixes) > 0 && !T.IsCopy(x.typ) {
			// Without the `*` the value would be moved out of the borrow where it is
			// stored or passed on: the fix holds only where it is read in place.
			name := c.text(n.A)
			d.Fixes = []diag.Fix{}
			d.Help = []string{"use `" + name + "` where the value is read or written: it stands for the value it borrows"}
			if c.cloneable(x.typ) {
				d.Help = append(d.Help, "to keep a value of its own, take a copy: `clone("+name+")`")
			} else {
				d.Help = append(d.Help, "`"+c.typeName(x.typ)+"` is moved, not copied, so no second value of it can be read out of `"+name+"`")
			}
		}
	}
	c.report(d)
	return invalid()
}

// newCall checks `new(expr)`, which moves a value to the heap and yields its owner, and
// `new(T)`, which starts from the zero value of a type.
func (c *checker) newCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	arg := c.tree.ListAt(n.B, 0)
	x := c.argument(arg)
	if x.mode == modeInvalid {
		return invalid()
	}
	if x.typ != types.Invalid && T.HoldsBorrow(x.typ) {
		c.viewRefused(c.span(arg), x.typ, "a pointer cannot own a view", "a pointer can be kept anywhere, and for any time", "hold the view in a variable, and pass that to the functions that use it")
		return invalid()
	}
	if x.mode == modeType {
		c.info.Aux[node] = NewOfType
		c.complete(x.typ)
		if !T.HasZero(x.typ) {
			c.noZero(arg, x.typ, "the value that `new("+c.text(arg)+")` puts on the heap", "`new` of a type starts from its zero value", "give `new` the value to start from: `new(...)` takes any expression", false)
			return invalid()
		}
		return operand{mode: modeValue, typ: T.Pointer(x.typ)}
	}
	if x.mode == modeNone {
		return c.badArgument(arg, "`new(none)` has no type: `none` is the missing value of every optional type", "an optional of what?",
			[]string{}, []string{"for a pointer that may be missing, declare the type: `var p *T? = none`"})
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	before := x
	c.boxes(node, before)
	how := "moved to the heap by `new`"
	c.noWindow(x, how)
	c.given(before, &x, how)
	if x.mode == modeInvalid {
		return invalid()
	}
	return operand{mode: modeValue, typ: T.Pointer(x.typ)}
}

// uncloneable says what keeps `clone` from copying a value of a type, or "" when it
// can: a cleanup method, a `nocopy` field, a cell, a function value or an interface
// value.
func (c *checker) uncloneable(t types.Type, seen map[types.Type]bool) string {
	T := &c.info.Types
	if t == types.Invalid || seen[t] {
		return ""
	}
	seen[t] = true
	if T.IsParam(t) && T.Cloneable(t) {
		// What its constraint says holds whatever the types of its set are built as.
		return ""
	}
	name := "`" + c.typeName(t) + "`"
	if T.HasCleanup(t) {
		return name + " has a cleanup method: a copy would release twice what the value holds"
	}
	if T.IsView(t) && !T.IsCopy(t) {
		return name + " is a view that owns a part of what it holds, and refers to what other values own for the rest: a second one would keep nothing of that"
	}
	if T.IsView(t) {
		return name + " is a view, which refers to what other values own: a second one would refer to the same values, as an assignment makes it, and would keep nothing"
	}
	inside := func(u types.Type) string {
		return c.uncloneable(u, seen)
	}
	switch T.Under(t) {
	case types.KindParam:
		if !T.Cloneable(t) {
			return name + " may stand for a type that `clone` cannot copy: one with a cleanup method, a function, an interface; its constraint does not say `cloneable`"
		}
		return ""
	case types.KindFunc:
		return name + " is a function type: what a function value captured cannot be copied"
	case types.KindNoCopy:
		if T.IsNoShare(t) {
			return "a type with the marker `" + c.markerName() + "` is a move type, and only its author knows what a second value of it would be"
		}
		return "a `nocopy` field marks a value that must not be copied"
	case types.KindInterface:
		if T.IsDynamic(t) {
			return name + " is an interface: the type of the value it holds is not known here, and may be one that cannot be copied"
		}
		for i := 0; i < T.NumMembers(t); i++ {
			if why := inside(T.Member(t, i)); why != "" {
				return why
			}
		}
	case types.KindSlice:
		if T.HoldsBorrow(T.Elem(t)) && T.IsCopy(T.Elem(t)) {
			return "" // the new slice has the same views, copied
		}
		return inside(T.Elem(t))
	case types.KindArray, types.KindOptional, types.KindPointer:
		return inside(T.Elem(t))
	case types.KindMap:
		if why := inside(T.Key(t)); why != "" {
			return why
		}
		return inside(T.Elem(t))
	case types.KindResult:
		if why := inside(T.Value(t)); why != "" {
			return why
		}
		return inside(T.Err(t))
	case types.KindStruct:
		if T.IsRoom(t) {
			return name + " is a room, which may hold nothing: a copy would read what is not there"
		}
		if T.IsCell(t) {
			return name + " is a cell: a copy would read what it holds, which another may be writing while the value is lent for reading"
		}
		for i := 0; i < T.NumFields(t); i++ {
			if why := inside(T.Field(t, i).Type); why != "" {
				return why
			}
		}
	}
	return ""
}

// cloneParam completes the message on a `clone` that is refused because of a type
// parameter: it names the parameter and the constraint that would allow the copy. It
// reports whether a type parameter is what stands in the way.
func (c *checker) cloneParam(d *diag.Diagnostic, t types.Type) bool {
	T := &c.info.Types
	p := c.uncloneableParam(t, map[types.Type]bool{})
	if p == types.Invalid {
		return false
	}
	name := c.typeName(p)
	d.Notes = append(d.Notes, "the function is checked once, for every type `"+name+"` may stand for")
	if _, known := T.StandsFor(p); known {
		d.Help = []string{"embed `cloneable` in the constraint of `" + name + "`; the types it lists that `clone` cannot copy are then no longer admitted"}
	} else {
		d.Help = []string{"give `" + name + "` the constraint `cloneable`" + c.howGiven(p) + "; with `copyable` a plain assignment copies, and `clone` is not needed"}
	}
	if label, ok := c.declaredParam(p); ok {
		d.Related = append(d.Related, label)
	}
	return true
}

// uncloneableParam finds the type parameter in a type whose constraint does not make
// its values cloneable, or returns an invalid type.
func (c *checker) uncloneableParam(t types.Type, seen map[types.Type]bool) types.Type {
	T := &c.info.Types
	if t == types.Invalid || seen[t] {
		return types.Invalid
	}
	seen[t] = true
	if T.IsParam(t) && T.Cloneable(t) {
		return types.Invalid
	}
	if T.HasCleanup(t) {
		return types.Invalid
	}
	inside := func(u types.Type) types.Type {
		return c.uncloneableParam(u, seen)
	}
	switch T.Under(t) {
	case types.KindParam:
		if !T.Cloneable(t) {
			return T.Underlying(t)
		}
	case types.KindArray, types.KindOptional, types.KindSlice, types.KindPointer:
		return inside(T.Elem(t))
	case types.KindMap:
		if p := inside(T.Key(t)); p != types.Invalid {
			return p
		}
		return inside(T.Elem(t))
	case types.KindResult:
		if p := inside(T.Value(t)); p != types.Invalid {
			return p
		}
		return inside(T.Err(t))
	case types.KindStruct:
		for i := 0; i < T.NumFields(t) && !T.IsCell(t); i++ {
			if p := inside(T.Field(t, i).Type); p != types.Invalid {
				return p
			}
		}
	}
	return types.Invalid
}

// paramInside finds a type parameter that a value of a type holds and that may stand
// for a type with a raw pointer in it, or returns an invalid type.
func (c *checker) paramInside(t types.Type, seen map[types.Type]bool) types.Type {
	T := &c.info.Types
	if t == types.Invalid || seen[t] {
		return types.Invalid
	}
	seen[t] = true
	inside := func(u types.Type) types.Type {
		return c.paramInside(u, seen)
	}
	switch T.Under(t) {
	case types.KindParam:
		if T.HoldsRaw(t) {
			return T.Underlying(t)
		}
	case types.KindArray, types.KindOptional, types.KindSlice, types.KindPointer:
		return inside(T.Elem(t))
	case types.KindMap:
		if p := inside(T.Key(t)); p != types.Invalid {
			return p
		}
		return inside(T.Elem(t))
	case types.KindResult:
		if p := inside(T.Value(t)); p != types.Invalid {
			return p
		}
		return inside(T.Err(t))
	case types.KindStruct:
		for i := 0; i < T.NumFields(t) && !T.IsCell(t); i++ {
			if p := inside(T.Field(t, i).Type); p != types.Invalid {
				return p
			}
		}
	}
	return types.Invalid
}

// rawInside finds a raw pointer that a value of a type holds, for the message of a
// `clone` that is refused: the fields that lead to it, as far as fields lead, and its
// type. It returns an invalid type when the value holds none.
func (c *checker) rawInside(t types.Type, seen map[types.Type]bool) (string, types.Type) {
	T := &c.info.Types
	if t == types.Invalid || seen[t] {
		return "", types.Invalid
	}
	seen[t] = true
	switch T.Under(t) {
	case types.KindRaw:
		return "", t
	case types.KindInterface:
		for i := 0; i < T.NumMembers(t); i++ {
			if _, raw := c.rawInside(T.Member(t, i), seen); raw != types.Invalid {
				return "", raw
			}
		}
	case types.KindArray, types.KindOptional, types.KindSlice, types.KindPointer:
		_, raw := c.rawInside(T.Elem(t), seen)
		return "", raw
	case types.KindMap:
		if _, raw := c.rawInside(T.Key(t), seen); raw != types.Invalid {
			return "", raw
		}
		_, raw := c.rawInside(T.Elem(t), seen)
		return "", raw
	case types.KindResult:
		if _, raw := c.rawInside(T.Value(t), seen); raw != types.Invalid {
			return "", raw
		}
		_, raw := c.rawInside(T.Err(t), seen)
		return "", raw
	case types.KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			field := T.Field(t, i)
			path, raw := c.rawInside(field.Type, seen)
			if raw == types.Invalid {
				continue
			}
			if path != "" && T.Under(field.Type) == types.KindStruct {
				return field.Name + "." + path, raw
			}
			return field.Name, raw
		}
	}
	return "", types.Invalid
}

// cloneCall checks `clone(x)`: a copy of a value that owns everything it holds. The
// argument is only read.
func (c *checker) cloneCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	arg := c.tree.ListAt(n.B, 0)
	if c.isBorrow(arg) {
		// `clone` reads its argument: no mark is needed.
		inner := c.operandOf(arg)
		amp := c.strip(arg)
		c.ask(inner, askClone, 0)
		c.onlyLooks(inner)
		c.argument(inner) // as without the mark
		c.partRead = 0
		c.report(diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`&` marks an argument that the function may change, and `clone` only reads its argument",
			Primary: diag.Label{Span: source.Span{Start: c.span(amp).Start, End: c.span(inner).Start}, Text: "`clone` leaves this value as it is"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(amp).Start, End: c.span(inner).Start}, Replacement: "", Text: "remove the `&`"}},
		})
		return invalid()
	}
	c.ask(arg, askClone, 0)
	c.onlyLooks(arg)
	x := c.argument(arg)
	c.partRead = 0
	if x.mode == modeType {
		return c.badArgument(arg, "`clone` copies a value, and `"+c.text(arg)+"` is a type", "a value is expected here", []string{}, []string{})
	}
	if x.mode == modeNone {
		return c.badArgument(arg, "`clone(none)` has no type: `none` is the missing value of every optional type", "an optional of what?", []string{}, []string{})
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	c.complete(x.typ)
	if why := c.uncloneable(x.typ, map[types.Type]bool{}); why != "" {
		d := diag.Diagnostic{
			Code:    diag.CannotClone,
			Message: "`clone` cannot copy " + c.a(x.typ),
			Primary: diag.Label{Span: c.span(arg), Text: "this cannot be copied"},
			Notes:   []string{why},
		}
		if _, of, ok := c.cursorOf(x.typ); ok && c.cloneable(of) && c.uncloneable(of, map[types.Type]bool{}) == "" {
			d.Notes = []string{"a cursor borrows the graph, and what can be copied is the value that it is at"}
			d.Fixes = []diag.Fix{{Span: c.span(arg), Replacement: "*" + c.enclose(arg), Text: "copy the value that the cursor is at"}}
			c.report(d)
			return invalid()
		}
		if view := c.viewIn(x.typ); c.anyView && T.IsView(view) {
			d.Related = c.viewDeclared(view)
			d.Help = []string{"to keep the data, give `" + c.typeName(view) + "` a method that returns a struct which owns it: `Own`, by convention"}
			if owned, ok := c.ownedForm(view); ok && view != x.typ {
				d.Help = []string{"to keep the data, call the method `Own` of each `" + c.typeName(view) + "` that it holds, which returns " + c.a(owned)}
			} else if ok {
				text := c.tree.Text(arg)
				if c.tree.Node(c.bare(arg)).Kind == syntax.NodeOr {
					text = "(" + text + ")"
				}
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: text + ".Own()", Text: "to keep the data, call the method that returns " + c.a(owned), Choice: true}}
			}
			c.report(d)
			return invalid()
		}
		switch {
		case T.Mentions(x.typ) && c.cloneParam(&d, x.typ):
			// A type parameter that its constraint does not make cloneable.
		case T.IsDynamic(x.typ):
			d.Help = []string{"an interface whose values should be copied lists a method for it, as in `Clone() " + c.typeName(x.typ) + "`"}
		case T.HasCleanup(x.typ) && c.elsewhere(x.typ) >= 0:
			// The type is another package's: only that package can add the method.
			d.Help = []string{"use what package `" + c.info.Packages[c.elsewhere(x.typ)].Path + "` exports to make a second `" + c.typeName(x.typ) + "`, if it has such a function"}
		case T.HasCleanup(x.typ):
			d.Help = []string{"give the type a method that makes a second value of its own, with what it has to acquire for it"}
		case T.HoldsCell(x.typ):
			d.Help = []string{"give the type a method that makes a second value, written by the code that knows when its cells may be read"}
		}
		c.report(d)
		return invalid()
	}
	if T.Under(x.typ) == types.KindParam {
		// Its constraint says `cloneable`: each type it stands for is one that `clone`
		// copies, a copy type that holds a raw pointer among them.
		return operand{mode: modeValue, typ: x.typ}
	}
	if !T.IsCopy(x.typ) && T.HoldsRaw(x.typ) {
		// A move type that holds a raw pointer: the pointer would be copied as the
		// number it is, and nearly always it points into what the value owns.
		path, raw := c.rawInside(x.typ, map[types.Type]bool{})
		if p := c.paramInside(x.typ, map[types.Type]bool{}); raw == types.Invalid && p != types.Invalid {
			// The pointer is one that a type parameter may stand for.
			name := c.typeName(p)
			d := diag.Diagnostic{
				Code:    diag.CannotClone,
				Message: "`clone` cannot copy " + c.a(x.typ) + ": `" + name + "` may stand for a type that holds a raw pointer",
				Primary: diag.Label{Span: c.span(arg), Text: "this cannot be copied"},
				Notes: []string{
					"a copy type may be a raw pointer or hold one, and `clone` copies it as an assignment does; " + c.a(x.typ) + " is moved, not copied, and in a move type a raw pointer nearly always points into what the value owns, so the copy would point into the first value",
					"the function is checked once, for every type `" + name + "` may stand for",
				},
				Help: []string{"give `" + name + "` the constraint `cloneable`, which admits no type that holds a raw pointer; or list the types it may stand for, as in `~int | ~string`"},
			}
			if label, ok := c.declaredParam(p); ok {
				d.Related = append(d.Related, label)
			}
			c.report(d)
			return invalid()
		}
		where := "a raw pointer of type `" + c.typeName(raw) + "`"
		if path != "" {
			// The field is the pointer itself, or something that holds it.
			at := x.typ
			for _, name := range strings.Split(path, ".") {
				fields := T.Underlying(at)
				for i := 0; i < T.NumFields(fields); i++ {
					if T.Field(fields, i).Name == name {
						at = T.Field(fields, i).Type
						break
					}
				}
			}
			if T.IsRaw(at) {
				where = "a raw pointer, its field `" + path + "` of type `" + c.typeName(raw) + "`"
			} else {
				where += " in its field `" + path + "`"
			}
		}
		d := diag.Diagnostic{
			Code:    diag.CannotClone,
			Message: "`clone` cannot copy " + c.a(x.typ) + ", which holds a raw pointer",
			Primary: diag.Label{Span: c.span(arg), Text: "this cannot be copied"},
			Notes: []string{
				"`" + c.typeName(x.typ) + "` is moved, not copied, and holds " + where + ": `clone` would copy the pointer as the number it is, so the copy would point into what the first value owns, and would reach that storage after the first value freed it",
				"a type made only of numbers and raw pointers is a copy type, and `clone` copies it as an assignment does",
			},
		}
		switch {
		case T.Kind(x.typ) != types.KindNamed:
			d.Help = []string{"make the second value part by part, in code that says what each pointer of the copy points at"}
		case T.Package(x.typ) >= 0 && T.Package(x.typ) != c.at:
			d.Help = []string{"use what package `" + c.info.Packages[T.Package(x.typ)].Path + "` exports to make a second `" + c.typeName(x.typ) + "`, if it has such a function"}
		default:
			d.Help = []string{"give the type a method that makes the copy, by convention `Clone`: it copies what the value owns and points the new value's pointer at the copy"}
		}
		c.report(d)
		return invalid()
	}
	return operand{mode: modeValue, typ: x.typ}
}

// placeOf returns the place that an argument lends: what stands under its `&`, and the
// argument itself where the `&` is missing.
func (c *checker) placeOf(arg int32) int32 {
	if c.isBorrow(arg) {
		return c.operandOf(arg)
	}
	return arg
}

// exchanged checks an argument of `swap`, `replace`, `take` or `pop`: a place that is written
// with `&` and that can be written to.
func (c *checker) exchanged(arg int32, name string) operand {
	T := &c.info.Types
	if !c.isBorrow(arg) {
		x := c.argument(arg)
		if x.mode == modeType {
			c.single(&x) // a type is no value, and no place either
		}
		if x.mode == modeInvalid {
			return invalid()
		}
		if k := T.Under(x.typ); x.mode != modeNone && x.typ != types.Invalid && !T.IsUntyped(x.typ) && k != types.KindParam && (name == builtinNames[BuiltinPop] && k != types.KindSlice || name == builtinNames[BuiltinTake] && k != types.KindOptional) {
			return x // no `&` would help: the type is what is wrong
		}
		d := diag.Diagnostic{
			Code:    diag.MissingBorrow,
			Message: "`" + name + "` changes the place it is given, so the argument is written with `&`",
			Primary: diag.Label{Span: c.span(arg), Text: "`" + name + "` writes to this"},
			Notes:   []string{"the `&` shows, where the call is made, that the value may come back changed"},
		}
		if x.mode == modeVar || x.mode == modeMapEntry {
			at := c.span(arg).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "add the `&`"}}
		} else {
			d.Help = []string{"store the value in a variable, and pass the variable with `&`"}
		}
		c.report(d)
		c.discard(&x)
		return invalid()
	}
	x := c.borrowed(arg)
	if x.mode == modeInvalid {
		return invalid()
	}
	inner := c.operandOf(arg)
	pops := name == builtinNames[BuiltinPop]
	if pops && c.receiverPopped(inner) || !pops && c.receiverRenewed(inner, "`"+name+"` gives `"+c.text(inner)+"` a new value") {
		return invalid()
	}
	switch {
	case x.root == 0 && c.sharedOn(inner) != 0:
		c.sharedWritten(arg, c.sharedOn(inner), "`"+name+"` changes `"+c.text(inner)+"`")
		return invalid()
	case x.dropped || (x.root == 0 && c.behindRaw(inner) == 0):
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`" + name + "` changes a place, and `" + c.text(inner) + "` is a value that no variable holds",
			Primary: diag.Label{Span: c.span(arg), Text: "there is nothing here to change"},
			Help:    []string{"store the value in a variable first"},
		})
		return invalid()
	case c.lentInterface(inner, x, "changed as a whole by `"+name+"`"):
		return invalid()
	case pops && c.readOnly(x.root):
		c.frozenAs(arg, x.root, "`"+name+"` changes `"+c.text(inner)+"`", true)
		return invalid()
	case c.lentToRead(x.root):
		c.frozen(arg, x.root, "`"+name+"` changes `"+c.text(inner)+"`")
		return invalid()
	case x.window && T.Under(x.typ) == types.KindSlice && !c.standsAt(arg):
		// A variable that stands for a place which owns its slice is that place
		// (ruling of 2026-12-13): the builtin changes the slice there.
		if id := c.bare(inner); c.tree.Node(id).Kind == syntax.NodeIdent && c.info.Ref[id] != 0 {
			obj := c.info.Ref[id]
			o := c.info.Objects[obj]
			if at, made := c.madeWindow(obj); made {
				if c.refusedAgain[at] {
					// Without the statement that was reported, the variable is the
					// place, and may be changed.
					return invalid()
				}
				d := diag.Diagnostic{
					Code:    diag.WindowLength,
					Message: "`" + o.Name + "` is a window, and `" + name + "` cannot change a window as a whole",
					Primary: diag.Label{Span: c.span(arg), Text: "`" + o.Name + "` holds a window"},
					Related: []diag.Label{{Span: c.span(at), Text: c.givenAgain(o.Name, at)}},
					Notes:   []string{standsNote},
					Help:    []string{"declare another variable for the window, and leave `" + o.Name + "` as it is"},
				}
				c.report(d)
				return invalid()
			}
			if o.ReadOnly && o.Source != 0 && c.locked(o.Source) && o.From != 0 && c.isBorrow(o.From) && c.cut(o.From) == 0 {
				// Declared with `&` from a place that cannot be written: what stops
				// the change is that, and the message says where it comes from.
				c.frozenLocal(arg, obj, "`"+name+"` changes `"+o.Name+"`")
				return invalid()
			}
		}
		if pops {
			c.windowPopped(arg, inner, x)
			return invalid()
		}
		c.report(diag.Diagnostic{
			Code:    diag.WindowLength,
			Message: "`" + c.text(inner) + "` is a window, and `" + name + "` cannot change a window as a whole",
			Primary: diag.Label{Span: c.span(arg), Text: "this refers to elements that something else owns"},
			Notes:   []string{"`swap`, `replace` and `take` change values that their places own; a window is a part of a slice, and what it refers to is not its own to give"},
			Help:    c.insteadOfWindow(name, inner, x),
		})
		return invalid()
	case c.sealed(x.root, arg):
		c.frozen(arg, x.root, "`"+name+"` changes `"+c.text(inner)+"`")
		return invalid()
	}
	c.wrote(x.root, arg)
	return x
}

// insteadOfWindow returns what can be done where a builtin function that exchanges values is
// given a window.
func (c *checker) insteadOfWindow(name string, inner int32, x operand) []string {
	text := c.text(inner)
	switch {
	case c.info.Objects[x.root].field != 0 && c.info.Objects[x.root].field == c.strip(inner):
		return []string{c.fieldAssignedHelp(text)}
	case x.ro && c.info.Objects[x.root].Param && c.info.Objects[x.root].Mode == types.ModeDefault:
		return []string{c.modeHelp(x.root, types.ModeInout) + "; its elements can then be changed, as in `" + name + "(&" + text + "[i], ...)`"}
	case x.ro:
		return []string{}
	}
	return []string{"to change elements, name them: `" + name + "(&" + text + "[i], ...)`"}
}

// fieldAssignedHelp returns the advice to assign a field of a view, written as text, in place
// of a builtin function that exchanges values: what the field refers to is not the view's.
func (c *checker) fieldAssignedHelp(text string) string {
	if c.swapWith != 0 {
		if inner := c.operandOf(c.swapWith); c.lentPath(inner) {
			other := c.text(inner)
			return "to exchange what two fields refer to, assign them: `" + text + ", " + other + " = " + other + ", " + text + "`"
		}
	}
	return "to let the view refer to another value, assign the field: `" + text + " = ...`"
}

// lentPath reports whether a place that may not be checked yet is a field of a view which
// borrows. It answers for the names of a variable and of fields, `r.head.Key`, and says no
// where it cannot tell.
func (c *checker) lentPath(node int32) bool {
	T := &c.info.Types
	node = c.strip(node)
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeSelector {
		return false
	}
	f, ok := c.fieldNamed(c.pathType(n.A), c.tree.Name(n.B))
	return ok && T.IsView(c.pathType(n.A)) && T.Lent(f)
}

// pathType returns the type of a place that is written with the names of a variable and of
// fields, and may not be checked yet, or types.Invalid.
func (c *checker) pathType(node int32) types.Type {
	node = c.strip(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		if obj := c.lookup(c.tree.Name(node)); obj != 0 && c.info.Objects[obj].Kind == ObjVar {
			return c.info.Objects[obj].Type
		}
	case syntax.NodeSelector:
		if f, ok := c.fieldNamed(c.pathType(n.A), c.tree.Name(n.B)); ok {
			return f.Type
		}
	}
	return types.Invalid
}

// fieldNamed returns the field of a struct type that has a name.
func (c *checker) fieldNamed(t types.Type, name string) (types.Field, bool) {
	T := &c.info.Types
	if t == types.Invalid || T.Under(t) != types.KindStruct {
		return types.Field{}, false
	}
	for i := range T.NumFields(t) {
		if f := T.Field(t, i); f.Name == name {
			return f, true
		}
	}
	return types.Field{}, false
}

// lentToRead reports whether a variable is what a loop over `&s` lends on each turn, a
// slice, where `s` can only be read: what stops a change is that, and not that the
// variable refers to a slice which another place owns.
func (c *checker) lentToRead(obj int32) bool {
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	return !o.Param && o.Window && o.ReadOnly && o.From == 0 && o.Source != 0 && c.locked(o.Source)
}

// lender reports whether a variable is an interface value that only lends what it
// holds: an `inout` parameter of an interface type, which has the caller's value under
// the interface and not the caller's variable, or a variable that sees what another
// value holds as an interface type, under `&`. A parameter that is declared `inout var`
// is the caller's variable, and no lender.
func (c *checker) lender(obj int32) bool {
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	if o.Kind != ObjVar || !c.info.Types.IsDynamic(o.Type) {
		return false
	}
	return (o.Param && o.Mode == types.ModeInout && !o.Whole) || o.Seen || (o.Borrow && c.seenFrom(o.From))
}

// askedToGrow reports an interface value that only lends what it holds and is asked,
// under `&`, whether what it holds has the methods of an interface type which lists a
// method as `inout var`. What it holds may be a window: a part of a slice can be lent
// for writing under an interface type that lists no such method, and the test would
// find the type of the slice, with every method it has. The method would then give
// another length to elements that another variable owns. held is the value that is
// asked, t the type it is asked for and at the node that names t.
func (c *checker) askedToGrow(held int32, t types.Type, at int32) bool {
	T := &c.info.Types
	if !T.IsDynamic(t) || T.IsUnion(t) {
		return false
	}
	m, grows := T.GrowsThrough(t)
	if !grows {
		return false
	}
	inner := c.bare(held)
	from, _, seen := c.seenHere(inner)
	obj := int32(0)
	if c.tree.Node(inner).Kind == syntax.NodeIdent {
		obj = c.info.Ref[inner]
	}
	if !seen && !c.lender(obj) {
		return false
	}
	o := c.info.Objects[obj]
	name := "`" + c.text(inner) + "`"
	d := diag.Diagnostic{
		Code:    diag.WindowLentWhole,
		Message: name + " only lends what it holds, which may be a window, and `" + c.typeName(t) + "` lists `" + m.Name + "` as `inout var`",
		Primary: diag.Label{Span: c.span(at), Text: "a method listed as `inout var` may grow the value it is called on"},
		Notes:   []string{"an interface value that is lent holds the caller's value where it is, and that may be a part of a slice, as in `f(&buf[2:])`: a window has no length of its own to change, and what it refers to belongs to another variable. Whether " + name + " holds one is not known here, so it is not asked for a method that grows"},
	}
	switch {
	case seen:
		d.Related = []diag.Label{{Span: c.span(inner), Text: "this sees what `" + c.text(from) + "` holds as an interface type"}}
		d.Help = []string{"ask `" + c.text(from) + "` itself, when that one owns what it holds"}
	case o.Param && o.Mode == types.ModeInout:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: name + " is an `inout` parameter of an interface type: the caller lends a value under it, a whole variable or a part of a slice"}}
		d.Help = []string{"declare the parameter as an interface that lists `" + m.Name + "` as `inout var`: the caller then lends a variable that owns its slice, and `" + o.Name + "." + m.Name + "` can be called with no test"}
	default:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: name + " sees what another value holds as an interface type"}}
		d.Help = []string{"ask the value that " + name + " was made from, when that one owns what it holds"}
		if src := o.Source; src != 0 && c.locked(src) {
			// What it was made from is read only: no method that changes it can be
			// called through it, test or no test.
			so := c.info.Objects[src]
			whose := "`" + c.asWritten(src) + "`, which is read only"
			if so.Param {
				whose = "the " + c.what(src) + " `" + so.Name + "`, which the caller lent for reading"
			}
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: name + " borrows from " + whose}}
			d.Notes = append(d.Notes, "what can be done through a borrow is what can be done to the place it was made from: here no method that changes the value can be called through "+name)
			d.Help = []string{"call `" + m.Name + "` on the value " + name + " was made from, once that one can be changed"}
			if so.Param && so.Mode == types.ModeDefault {
				d.Help = []string{"to change what the caller lent, declare the " + c.what(src) + " `" + so.Name + "` in the mode `inout`, and call `" + m.Name + "` on the value " + name + " was made from"}
				if text := c.text(o.From); strings.HasPrefix(text, "&") {
					d.Help[0] += ", `" + strings.TrimPrefix(text, "&") + "`"
				}
			}
		}
	}
	c.report(d)
	return true
}

// wholeWrite is a place that is given a whole value through a borrow of an interface
// type.
type wholeWrite struct {
	borrow int32
	node   int32
	doing  string
}

// lentInterface reports an interface value that only lends what it holds and is
// changed as a whole: what it lends lives in a place that may be of a type which
// another value of the interface does not fit in. A borrow of an interface type that
// is changed as a whole is remembered: what it may stand for is known when every
// function has been checked (lentWholes).
func (c *checker) lentInterface(node int32, x operand, doing string) bool {
	if held, t, reached := c.heldHere(c.bare(node)); reached {
		return c.heldWhole(node, held, t, doing)
	}
	if c.info.Types.CalledUnder(x.typ) {
		return c.calledWhole(node, doing)
	}
	inner := c.bare(node)
	if held, t, seen := c.seenHere(inner); seen {
		c.lentSeen(node, held, t, doing)
		return true
	}
	if c.tree.Node(inner).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.info.Ref[inner]
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	switch {
	case c.lender(obj):
		c.lentWhole(node, 0, obj, doing)
		return true
	case o.Kind == ObjVar && o.Borrow && c.info.Types.IsDynamic(o.Type):
		c.wholes = append(c.wholes, wholeWrite{borrow: obj, node: node, doing: doing})
	}
	return false
}

// seenHere reports whether an expression is what an assertion found, seen as a set of
// methods: `x.(I)`, with `&` in front of it or `or` behind it. Written where a place
// is asked for, it is an interface value that is lent what x holds, as a variable
// declared from it is (seenFrom). It returns x and the type I.
func (c *checker) seenHere(node int32) (int32, types.Type, bool) {
	for hops := 0; hops < 8 && node != 0; hops++ {
		n := c.tree.Node(c.strip(node))
		switch {
		case n.Kind == syntax.NodeOr:
			node = n.A
		case n.Kind == syntax.NodeUnary && n.Op == syntax.And:
			node = n.A
		case n.Kind == syntax.NodeTypeAssert && n.B != 0:
			t := c.info.TypeOf[n.B]
			return n.A, t, t != types.Invalid && c.info.Types.IsDynamic(t)
		default:
			return 0, types.Invalid, false
		}
	}
	return 0, types.Invalid, false
}

// heldHere reports whether an expression is what an assertion found as the type it
// has, a slice or a function value, written where a place is asked for: `x.(T)` with
// `&` in front of it or `or` behind it. It is the value that x holds, where it is,
// and x may only lend that value. It returns x and the type T.
func (c *checker) heldHere(node int32) (int32, types.Type, bool) {
	T := &c.info.Types
	for hops := 0; hops < 8 && node != 0; hops++ {
		n := c.tree.Node(c.strip(node))
		switch {
		case n.Kind == syntax.NodeOr:
			node = n.A
		case n.Kind == syntax.NodeUnary && n.Op == syntax.And:
			node = n.A
		case n.Kind == syntax.NodeTypeAssert && n.B != 0:
			t := c.info.TypeOf[n.B]
			return n.A, t, t != types.Invalid && !T.IsDynamic(t) && (T.Under(t) == types.KindSlice || T.CalledUnder(t))
		default:
			return 0, types.Invalid, false
		}
	}
	return 0, types.Invalid, false
}

// heldWhole checks a whole value given to what an assertion found as the type it has,
// a slice or a function value, written where it is used: held is the value that was
// asked. An interface value that only lends what it holds may hold a window, or a
// function value that is lent to be called, and neither is replaced, given another
// length or lent as a variable. What another assertion found, seen as a set of methods,
// is such an interface value. A borrow of an interface type is remembered, as one
// that is changed as a whole is (lentWholes).
func (c *checker) heldWhole(node int32, held int32, t types.Type, doing string) bool {
	inner := c.bare(held)
	from, _, seen := c.seenHere(inner)
	obj := int32(0)
	if c.tree.Node(inner).Kind == syntax.NodeIdent {
		obj = c.info.Ref[inner]
	}
	if !seen && obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	if !seen && !c.lender(obj) {
		if o.Kind == ObjVar && o.Borrow && c.info.Types.IsDynamic(o.Type) {
			c.wholes = append(c.wholes, wholeWrite{borrow: obj, node: node, doing: doing})
		}
		return false
	}
	name := "`" + c.text(inner) + "`"
	lends := "which " + name + " only lends"
	if seen {
		lends = "which it only lends"
	}
	may := "a window of a slice that another variable owns, whose length is not its own"
	if c.info.Types.CalledUnder(t) {
		may = "a function value that is lent to be called, which nothing replaces"
	}
	d := diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: "`&" + c.text(held) + ".(" + c.typeName(t) + ")` reaches what " + name + " holds, " + lends + ", and cannot be " + doing,
		Primary: diag.Label{Span: c.span(node), Text: "what " + name + " holds may be " + may},
		Notes:   []string{"an interface value that is lent holds another value where it is. Reached as the type it has, that value is read, written in its parts and called, and it is not replaced or lent as a variable: whoever lent it may have lent a part of a slice, or a function value that is only lent to be called"},
	}
	switch {
	case seen:
		d.Related = []diag.Label{{Span: c.span(inner), Text: "this lends what `" + c.text(from) + "` holds"}}
	case o.Param:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: name + " is an `inout` " + c.what(obj) + " of an interface type: it lends the caller's value, not the caller's variable"}}
	default:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: name + " lends what another value holds"}}
	}
	d.Help = c.storeHelp(held)
	c.report(d)
	return true
}

// lentSeen reports a whole value given to what an assertion found, seen as a set of
// methods and written where it is used: held is the value that was asked.
func (c *checker) lentSeen(node int32, held int32, seen types.Type, doing string) {
	t := c.typeName(seen)
	source := c.text(held)
	d := diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: "`&" + source + ".(" + t + ")` lends what `" + source + "` holds, seen as a `" + t + "`, and cannot be " + doing,
		Primary: diag.Label{Span: c.span(node), Text: "what `" + source + "` holds lives in a place that another `" + t + "` may not fit in"},
		Notes:   []string{"a borrow of what a value holds under an interface type reaches the value where it is: its methods can be called, also those that change it, and it can be passed on; it cannot be replaced, since the place it lives in holds only the types it was declared for, and another `" + t + "` may be of none of them"},
	}
	d.Help = c.storeHelp(held)
	c.report(d)
}

// lentGiven reports a borrow that is changed as a whole and that an assignment gave
// what an assertion found, seen as a set of methods: at is the value it was given, and
// held the value that was asked.
func (c *checker) lentGiven(w wholeWrite, at int32, held int32) {
	b := c.info.Objects[w.borrow]
	t := c.typeName(b.Type)
	source := c.text(held)
	d := diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: "`" + b.Name + "` may lend what `" + source + "` holds, seen as a `" + t + "`, and cannot be " + w.doing,
		Primary: diag.Label{Span: c.span(w.node), Text: "what `" + source + "` holds lives in a place that another `" + t + "` may not fit in"},
		Related: []diag.Label{{Span: c.span(at), Text: "`" + b.Name + "` is given what `" + source + "` holds here, as a `" + t + "`"}},
		Notes:   []string{"a borrow of what a value holds under an interface type reaches the value where it is: its methods can be called, also those that change it, and it can be passed on; it cannot be replaced, since the place it lives in holds only the types it was declared for, and another `" + t + "` may be of none of them"},
	}
	d.Help = c.storeHelp(held)
	c.report(d)
}

// storeHelp says how another value is stored in a value that an assertion asked: by an
// assignment to it, where it can be assigned. A parameter that only lends the caller's
// value cannot, and the two ways out of that are named in its place; a variable that is
// itself a view has neither. What another assertion found lives in the value that one
// asked, and what an `or` finds is assigned to through a borrow of it.
func (c *checker) storeHelp(held int32) []string {
	if from, _, seen := c.seenHere(c.bare(held)); seen {
		return c.storeHelp(from)
	}
	source := c.text(held)
	if inner := c.bare(held); c.tree.Node(inner).Kind == syntax.NodeIdent {
		if obj := c.info.Ref[inner]; obj != 0 && c.lender(obj) {
			o := c.info.Objects[obj]
			if !o.Param {
				return []string{}
			}
			t := c.typeName(o.Type)
			return []string{
				"`" + o.Name + "` lends the caller's value itself: to give the caller another value, return it, and let the caller assign it",
				"or declare `" + o.Name + "` as `inout var " + t + "`: the caller then lends a variable of type `" + t + "` itself, which `" + o.Name + " = ...` gives another value",
			}
		}
	}
	if c.unwrapsIn(held) {
		v := c.spare("v", "w", "found")
		return []string{"to store another value, borrow the place first, `" + v + " := &" + c.text(c.strip(held)) + "`, and assign to `" + v + "`: `" + v + " = ...`"}
	}
	return []string{"to store another value, assign to `" + source + "` itself: `" + source + " = ...`"}
}

// lentWholes reports every borrow that is changed as a whole and that may stand for an
// interface value which only lends what it holds. It runs when every function has
// been checked: the borrow may be given such a value after the statement that changes
// it, in a loop.
func (c *checker) lentWholes() {
	T := &c.info.Types
	for _, w := range c.wholes {
		c.from(w.node)
		seen := map[int32]bool{w.borrow: true}
		queue := []int32{w.borrow}
		found := int32(0)
		for at := 0; at < len(queue) && found == 0; at++ {
			sources := []int32{c.info.Objects[queue[at]].Source}
			for _, b := range c.binds {
				if b.borrow == queue[at] {
					sources = append(sources, b.source)
					if held, _, viewed := c.seenHere(b.at); viewed && found == 0 {
						// Given, by an assignment, what an assertion found as a set
						// of methods: the borrow is then an interface value that is
						// lent, whatever the value that was asked.
						c.lentGiven(w, b.at, held)
						found = -1
					}
				}
			}
			for _, s := range sources {
				if found != 0 {
					break
				}
				if s == 0 || seen[s] || !(T.IsDynamic(c.info.Objects[s].Type) || T.CalledUnder(c.info.Objects[s].Type)) {
					continue
				}
				seen[s] = true
				if c.lender(s) || c.calledOnly(s) {
					found = s
					break
				}
				if c.info.Objects[s].Borrow {
					queue = append(queue, s)
				}
			}
		}
		if found > 0 {
			c.lentWhole(w.node, w.borrow, found, w.doing)
		}
	}
}

// lentWhole reports a whole value given to an interface value that only lends what it
// holds: the variable lender, or the borrow through of it (0 when lender is written
// itself).
func (c *checker) lentWhole(node int32, through int32, lender int32, doing string) {
	if c.calledOnly(lender) {
		c.calledReplaced(node, through, lender, doing)
		return
	}
	o := c.info.Objects[lender]
	t := c.typeName(o.Type)
	name := "`" + o.Name + "`"
	d := diag.Diagnostic{Code: diag.WindowLength}
	subject := name + " lends"
	if through != 0 {
		b := c.info.Objects[through]
		subject = "`" + b.Name + "` borrows " + name + ", which lends"
		d.Related = append(d.Related, diag.Label{Span: c.span(b.Ident), Text: "`" + b.Name + "` is a borrow that can stand for " + name})
	}
	if o.Param {
		d.Message = subject + " the caller's value, not the caller's variable, and cannot be " + doing
		d.Primary = diag.Label{Span: c.span(node), Text: "the caller's variable may be of a type that another `" + t + "` does not fit in"}
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: name + " is an `inout` " + c.what(lender) + " of an interface type"})
		d.Notes = []string{"an `inout` " + c.what(lender) + " of an interface type borrows the caller's value under the interface: the caller may have lent a variable of any type that implements `" + t + "`, so the methods of the value can be called and it can be passed on, and it cannot be replaced by a value of another type"}
		d.Help = []string{
			"to give the caller another value, return it, and let the caller assign it: `x = f(...)`",
			"to change the caller's variable where it is, declare " + name + " as `inout var " + t + "`: the caller then lends a variable of type `" + t + "` itself, and no value of another type under the interface",
		}
		c.report(d)
		return
	}
	// A variable that sees what another value holds as an interface type.
	held, place, source := "what another value holds", "the value lives in a place", ""
	from := int32(0)
	if lentPlace, ok := c.lentPlace(o); ok {
		// A variable that was declared with an interface type from `&place`.
		source = lentPlace
		held, place = "`"+source+"`", "`"+source+"` is a place"
	} else if o.Source != 0 && c.info.Objects[o.Source].Name != "" {
		source = c.info.Objects[o.Source].Name
		from = o.Source
		held, place = "what `"+source+"` holds", "`"+source+"` is a place"
	}
	d.Message = subject + " " + held + ", seen as a `" + t + "`, and cannot be " + doing
	d.Primary = diag.Label{Span: c.span(node), Text: place + " that another `" + t + "` may not fit in"}
	d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: name + " borrows " + held + " here, as a `" + t + "`"})
	d.Notes = []string{"a borrow of what a value holds under an interface type reaches the value where it is: its methods can be called, also those that change it, and it can be passed on; it cannot be replaced, since the place it lives in holds only the types it was declared for, and another `" + t + "` may be of none of them"}
	switch {
	case from != 0 && c.lender(from) && c.info.Objects[from].Param:
		// What it sees is the caller's value, which no assignment here replaces.
		t := c.typeName(c.info.Objects[from].Type)
		d.Help = []string{
			"`" + source + "` lends the caller's value itself: to give the caller another value, return it, and let the caller assign it",
			"or declare `" + source + "` as `inout var " + t + "`: the caller then lends a variable of type `" + t + "` itself, which `" + source + " = ...` gives another value",
		}
	case from != 0 && c.lender(from):
		// What it sees is seen through another view, and nothing is stored through
		// that one either.
	case source != "":
		d.Help = []string{"to store another value, assign to `" + source + "` itself: `" + source + " = ...`"}
	}
	c.report(d)
}

// calledOnly reports whether a variable is a function value that is lent to be called:
// an `inout` parameter or receiver of a function type that is not declared `inout
// var`. The function calls it, which may change what it captured, and never puts
// another function value in its place: the caller may have lent a value that borrows.
func (c *checker) calledOnly(obj int32) bool {
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	return o.Kind == ObjVar && o.Param && o.Mode == types.ModeInout && !o.Whole && c.info.Types.CalledUnder(o.Type)
}

// calledWhole checks a place of a function type that is given a whole value, written
// at node: a function value that is lent to be called is not replaced, and a borrow of
// a function type that is changed as a whole is remembered, as one of an interface
// type is (lentWholes).
func (c *checker) calledWhole(node int32, doing string) bool {
	inner := c.bare(node)
	if c.tree.Node(inner).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.info.Ref[inner]
	if obj == 0 {
		return false
	}
	switch o := c.info.Objects[obj]; {
	case c.calledOnly(obj):
		c.calledReplaced(node, 0, obj, doing)
		return true
	case o.Kind == ObjVar && o.Borrow:
		c.wholes = append(c.wholes, wholeWrite{borrow: obj, node: node, doing: doing})
	}
	return false
}

// calledReplaced reports a whole value given to a function value that is lent to be
// called: the parameter lender, or the borrow through of it (0 when lender is written
// itself). The word `var` is the way out, and is offered where the program compiles
// with it.
func (c *checker) calledReplaced(node int32, through int32, lender int32, doing string) {
	o := c.info.Objects[lender]
	name := "`" + o.Name + "`"
	what := c.what(lender)
	d := diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: name + " is lent to be called, not as the caller's variable, and cannot be " + doing,
		Primary: diag.Label{Span: c.span(node), Text: "this would put another function value in the caller's place"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is an `inout` " + what + " of a function type: it is called, and is not replaced"}},
		Notes:   []string{"an `inout` " + what + " of a function type lends the caller's function value to be called: a call may change what a `mutating func` captured, and the value stays the one the caller has. The caller may have lent a function value that borrows, as the result of a function with a `from` clause, which nothing may replace. A " + what + " that is declared `inout var` is the caller's variable, and takes another function value"},
	}
	if through != 0 {
		b := c.info.Objects[through]
		d.Message = "`" + b.Name + "` borrows " + name + ", which is lent to be called, not as the caller's variable, and cannot be " + doing
		d.Related = append(d.Related, diag.Label{Span: c.span(b.Ident), Text: "`" + b.Name + "` is a borrow that can stand for " + name})
	}
	c.wantsVar(d, lender)
}

// swapCall checks `swap(&a, &b)`, which exchanges the values of two places.
func (c *checker) swapCall(node int32) operand {
	n := c.tree.Node(node)
	if !c.builtinCount(node, 2, 2) {
		return invalid()
	}
	first, second := c.tree.ListAt(n.B, 0), c.tree.ListAt(n.B, 1)
	c.swapWith = second
	x := c.exchanged(first, "swap")
	if _, lent := c.borrowingField(c.operandOf(first)); lent && x.mode == modeInvalid {
		// The message about a field of a view speaks of both.
		c.swapWith = 0
		c.rest(n.B, 1)
		return invalid()
	}
	c.swapWith = first
	y := c.exchanged(second, "swap")
	c.swapWith = 0
	if x.mode == modeInvalid || y.mode == modeInvalid {
		return invalid()
	}
	if x.typ != y.typ {
		c.report(diag.Diagnostic{
			Code:    diag.MismatchedTypes,
			Message: "`swap` exchanges two values of one type, and these are " + c.a(x.typ) + " and " + c.a(y.typ),
			Primary: diag.Label{Span: c.span(second), Text: "this is " + c.a(y.typ)},
			Related: []diag.Label{{Span: c.span(first), Text: "this is " + c.a(x.typ)}},
			Notes:   []string{"each place gets the value of the other, so each value must fit the other place as it is"},
		})
		return invalid()
	}
	return operand{mode: modeNoValue}
}

// replaceCall checks `replace(&place, v)`, which stores v and yields what the place
// held.
func (c *checker) replaceCall(node int32) operand {
	n := c.tree.Node(node)
	if !c.builtinCount(node, 2, 2) {
		return invalid()
	}
	first, second := c.tree.ListAt(n.B, 0), c.tree.ListAt(n.B, 1)
	x := c.exchanged(first, "replace")
	if x.mode == modeInvalid {
		c.rest(n.B, 1)
		return invalid()
	}
	place := "`" + c.text(c.operandOf(first)) + "`"
	v := c.argument(second)
	before := v
	c.assign(&v, x.typ, "the value that `replace` stores in "+place, 0)
	if v.mode == modeInvalid {
		return invalid()
	}
	how := "stored in " + place
	c.noWindow(v, how)
	c.given(before, &v, how)
	if v.mode == modeInvalid {
		return invalid()
	}
	return operand{mode: modeValue, typ: x.typ}
}

// takeCall checks `take(&opt)`, which empties an optional place and yields what it
// held.
func (c *checker) takeCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	arg := c.tree.ListAt(n.B, 0)
	x := c.exchanged(arg, "take")
	if x.mode == modeInvalid {
		return invalid()
	}
	if T.Under(x.typ) != types.KindOptional {
		inner, help := c.text(c.placeOf(arg)), []string{}
		is := c.a(x.typ)
		switch root := c.rootOf(c.placeOf(arg)); {
		case x.mode == modeMapEntry:
			entry := c.tree.Node(c.strip(arg))
			is = "an entry of a map, which holds " + is
			help = append(help, "to take the entry out of the map, write `delete("+c.text(entry.A)+", "+c.text(entry.B)+")`, which yields it as an optional")
		case root != 0 && c.info.Objects[root].Kind == ObjVar && !c.sealed(root, c.placeOf(arg)):
			help = append(help, "to take the value and leave another in its place, write `replace(&"+inner+", ...)`")
		}
		return c.badArgument(arg, "`take` empties an optional, and `"+inner+"` is "+is, "there is no `none` to leave behind here",
			[]string{"`take(&place)` yields what an optional place holds and leaves `none` in it"}, help)
	}
	return operand{mode: modeValue, typ: x.typ}
}

// popCall checks `pop(&s)`, which moves the last element out of a slice and makes the
// slice shorter by one. The slice may be empty, so the call yields an optional.
func (c *checker) popCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	arg := c.tree.ListAt(n.B, 0)
	x := c.exchanged(arg, builtinNames[BuiltinPop])
	if x.mode == modeInvalid {
		return invalid()
	}
	if place := c.placeOf(arg); c.holdsShape(x, "`pop`", "~[]int") && x.mode != modeMapEntry {
		if !c.isBorrow(arg) && c.sealed(x.root, place) {
			c.frozen(arg, x.root, "`pop` changes `"+c.text(place)+"`")
			return invalid()
		}
		x.node = place
		c.lendsAbsent(x, "`pop` takes the last element out of a slice, and `"+c.text(place)+"` "+c.lost(x.typ), c.isBorrow(arg))
		return invalid()
	}
	if T.Under(x.typ) != types.KindSlice {
		inner := c.text(c.placeOf(arg))
		help := []string{}
		under := T.Under(x.typ)
		of := c.tree.Node(c.strip(c.placeOf(arg)))
		if of.Kind == syntax.NodeIndex && c.info.TypeOf[of.A] != types.Invalid && T.Under(c.info.TypeOf[of.A]) == types.KindSlice {
			help = append(help, "`pop` is given the slice, not an element of it: `pop(&"+c.text(of.A)+")` takes the last element out")
			under = types.KindInvalid
		}
		switch under {
		case types.KindString:
			help = append(help, "a string is cut short by an assignment: `"+inner+" = "+inner+"[:len("+inner+")-1]` leaves out its last byte")
		case types.KindPointer:
			if T.Under(T.Elem(T.Underlying(x.typ))) == types.KindSlice {
				help = append(help, "the slice is what the pointer owns: `pop(&*"+inner+")`")
			}
		case types.KindArray:
			help = append(help, "an array holds a value at every index for as long as it lives; keep the values in a slice to take them out one by one")
		case types.KindMap:
			help = append(help, "`delete("+inner+", key)` removes an entry of a map and yields what it held")
		case types.KindOptional:
			if T.Under(T.Elem(T.Underlying(x.typ))) == types.KindSlice {
				help = append(help, "look inside first, and pop from what it holds: `if s := &"+inner+" { ... pop(&s) ... }`")
			} else {
				help = append(help, "`take(&"+inner+")` yields what an optional holds and leaves `none` in it")
			}
		}
		return c.badShape(arg, x.typ, "`pop` takes the last element out of a slice, and `"+inner+"` is "+c.a(x.typ), "not a slice", []string{}, help, "`pop`", "~[]int")
	}
	return operand{mode: modeValue, typ: T.Optional(T.Elem(x.typ))}
}

// windowPopped reports `pop` of a window. arg is the argument, and inner the window that
// stands under its `&`.
func (c *checker) windowPopped(arg int32, inner int32, x operand) {
	text := c.text(inner)
	d := diag.Diagnostic{
		Code:    diag.WindowLength,
		Message: "`" + text + "` is a window, and `pop` cannot take an element out of a window",
		Primary: diag.Label{Span: c.span(arg), Text: "this refers to elements that something else owns"},
	}
	if id := c.strip(inner); c.tree.Node(id).Kind == syntax.NodeIdent && x.root != 0 {
		if o := c.info.Objects[x.root]; o.Param && o.Mode == types.ModeInout && !o.Whole {
			note, help := c.lengthHelp(x.root)
			d.Primary.Text = "`" + o.Name + "` is an `inout` " + c.what(x.root) + ": a window of the caller's slice"
			d.Notes, d.Help = []string{note}, []string{help}
			c.wantsVar(d, x.root)
			return
		}
	}
	d.Notes = []string{"`pop` moves the last element out of a slice and makes the slice shorter by one; a window is a part of a slice, and what it refers to is not its own to give"}
	d.Help = []string{"pop from the slice that owns the elements"}
	if w := c.tree.Node(c.strip(inner)); w.Kind == syntax.NodeSlice && w.C == 0 && c.info.TypeOf[w.A] != types.Invalid && c.info.Types.Under(c.info.TypeOf[w.A]) == types.KindSlice && !c.holdsWindow(w.A) {
		// A window up to the end of its slice: the last element is the same.
		d.Help[0] = "`" + text + "` ends where `" + c.text(w.A) + "` ends, so the last element is the same: `pop(&" + c.text(w.A) + ")`"
	}
	if c.tree.Node(c.strip(inner)).Kind == syntax.NodeIdent {
		d.Help = append(d.Help, "to look at the last element of the window, write `"+text+"[len("+text+")-1]`")
	}
	c.report(d)
}
