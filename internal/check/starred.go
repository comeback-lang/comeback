package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file offers the `*` that a program leaves out. Fields and methods are reached through a
// shared value and through a pointer by themselves; an operator, a call and a conversion need the
// value, and `*` names it. An index, a window, a loop and the builtins that only read are given
// what a shared value leads to (through.go), and need the `*` for a pointer.

// starNote says where the `*` is left out and where it is not.
func starNote(shared bool) string {
	return pick(shared, "fields, methods, elements, `len`, `cap`, a loop and what `append` and `copy` read are reached through a shared value", "fields and methods are reached through a pointer") + " by themselves; everything else is done with the value it leads to, which `*` names"
}

// starWanted offers, in the message d on the value at node, the value that it leads to, where
// that is one that takes would accept. enclosed is set where the program goes on behind it, as
// with an index or a call. It reports whether it did.
func (c *checker) starWanted(d *diag.Diagnostic, node int32, t types.Type, enclosed bool, takes func(elem types.Type) bool) bool {
	T := &c.info.Types
	text := "*" + c.enclose(node)
	if enclosed {
		text = "(" + text + ")"
	}
	if _, of, ok := c.cursorOf(t); ok {
		if !takes(of) {
			return false
		}
		d.Notes = []string{"a cursor has the fields and the methods of the value that it is at; everything else is done with the value, which `*` names"}
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: text, Text: "use the value that the cursor is at"}}
		return true
	}
	if t == types.Invalid || !T.Points(t) || !takes(T.Elem(T.Underlying(t))) {
		return false
	}
	shared := T.IsShared(t)
	d.Notes = []string{starNote(shared)}
	d.Help = []string{}
	d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: text, Text: "use the value that " + pick(shared, "is shared", "the pointer owns")}}
	return true
}

// oneKind reports whether a type is built in one of the ways.
func (c *checker) oneKind(t types.Type, kinds ...types.Kind) bool {
	for _, k := range kinds {
		if c.info.Types.Under(t) == k {
			return true
		}
	}
	return false
}

// starConverted completes the message d on the conversion at node of the value at arg, of type t,
// where a `*` is missing in it, or where the program shares a value, or takes one out, as if that
// were a conversion.
func (c *checker) starConverted(d *diag.Diagnostic, node int32, arg int32, t types.Type, target types.Type) bool {
	T := &c.info.Types
	switch {
	case T.IsShared(target) && T.Elem(T.Underlying(target)) == t && T.Kind(target) == types.KindShared:
		d.Notes = []string{"no conversion makes a shared value: the builtin `shared` moves a value into storage that all its owners read"}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "shared(" + c.tree.Text(arg) + ")", Text: "share the value"}}
		return true
	case T.Points(t) && T.Elem(T.Underlying(t)) == target:
		d.Notes = []string{starNote(T.IsShared(t))}
		if T.IsCopy(target) {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "*" + c.enclose(arg), Text: "copy the value"}}
		} else if c.cloneable(target) && c.uncloneable(target, map[types.Type]bool{}) == "" {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "clone(*" + c.enclose(arg) + ")", Text: "make a copy of the value", Choice: true}}
		}
		return true
	}
	return c.starWanted(d, arg, t, false, func(elem types.Type) bool {
		text := T.Under(target) == types.KindString
		return T.IsNumeric(elem) && T.IsNumeric(target) || text && T.Under(elem) == types.KindSlice && T.IsByte(T.Elem(elem)) ||
			T.IsString(elem) && T.Under(target) == types.KindSlice && T.IsByte(T.Elem(target))
	})
}

// rangedOver is a test for starWanted: whether a loop ranges over a value of the type.
func (c *checker) rangedOver(elem types.Type) bool {
	return c.info.Types.IsInteger(elem) || c.oneKind(elem, types.KindString, types.KindArray, types.KindSlice, types.KindMap, types.KindChan, types.KindFunc)
}

// starShape is starWanted for an argument of a builtin function, which op names. such is how the
// builtin says what it takes.
func (c *checker) starShape(d *diag.Diagnostic, node int32, t types.Type, op string, such string) bool {
	takes := func(elem types.Type) bool { return c.shapeOf(elem, op, such) }
	switch op {
	case "`append`", "`copy`", "`clear`", "`delete`":
		// With the `*` the write would be refused.
		if t == types.Invalid || !c.info.Types.IsShared(t) || !takes(t) {
			return false
		}
		d.Notes, d.Help = c.sharedNotes(node)
		return true
	case "`len`", "`cap`", "`make`", "`append` with `...`", "`copy` from":
		return c.starWanted(d, node, t, false, takes)
	}
	return false
}

// pointsAtMissing adds, to the message on an argument of a builtin function that is a pointer or
// a shared value, that what it owns may be missing, where the value that would be there does. op
// and such are those of starShape.
func (c *checker) pointsAtMissing(d *diag.Diagnostic, node int32, t types.Type, op string, such string) bool {
	T := &c.info.Types
	if t == types.Invalid || !T.Points(t) {
		return false
	}
	held := T.Elem(T.Underlying(t))
	if !c.wraps(held) || c.inside(held) == types.Invalid || !c.shapeOf(c.inside(held), op, such) {
		return false
	}
	if c.isBorrow(node) {
		node = c.operandOf(node)
	}
	text, v := c.text(node), c.spare("v", "found")
	d.Notes = append(d.Notes, "what `"+text+"` owns is "+c.a(held)+": "+c.holds(held))
	if T.IsShared(t) && (op == "`append`" || op == "`copy`" || op == "`clear`" || op == "`delete`" || op == "`pop`") {
		notes := []string{}
		notes, d.Help = c.sharedNotes(node) // nothing is written there
		d.Notes = append(d.Notes, notes...)
		return true
	}
	d.Help = []string{"to use the value that may be there, borrow it: `if " + v + " := &*" + c.enclose(node) + " { ... }` runs the block only when there is one, which is `" + v + "` there"}
	return true
}

// holdsShape reports whether an argument of a builtin function is an optional or a result, where
// the value that it may hold would do. op and such are those of starShape.
func (c *checker) holdsShape(x operand, op string, such string) bool {
	return x.mode != modeInvalid && x.mode != modeNone && c.wraps(x.typ) && c.inside(x.typ) != types.Invalid && c.shapeOf(c.inside(x.typ), op, such)
}

// shapeOf reports whether a value of a type would do as the argument of a builtin function. op and such are
// those of starShape.
func (c *checker) shapeOf(t types.Type, op string, such string) bool {
	T := &c.info.Types
	of := c.leading(t)
	switch op {
	case "`len`", "`cap`":
		return c.counts(of, op == "`cap`")
	case "`make`":
		return T.IsInteger(t)
	case "`append`", "`copy`", "`pop`":
		return c.oneKind(of, types.KindSlice)
	case "`clear`":
		return c.oneKind(of, types.KindSlice, types.KindMap)
	case "`delete`":
		return c.oneKind(of, types.KindMap)
	case "`append` with `...`", "`copy` from":
		return T.Under(of) == types.KindSlice && "~[]"+c.typeName(T.Elem(of)) == such || T.Under(of) == types.KindString && (such == "~[]byte" || such == "~[]uint8")
	}
	return false
}

// sharedAsName adds, to a message on the value at node, that `shared` is the name of a parameter
// there and not the word of the language.
func (c *checker) sharedAsName(d *diag.Diagnostic, node int32) {
	node = c.strip(node)
	if c.tree.Node(node).Kind != syntax.NodeIdent || c.tree.Name(node) != "shared" {
		return
	}
	o := c.info.Objects[c.info.Ref[node]]
	if o.Ident == 0 {
		return
	}
	d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`shared` is declared here, as a name"})
	if o.Param {
		d.Notes = append(d.Notes, "in the parameters of a function `shared "+c.typeName(o.Type)+"` is a parameter with the name `shared`, as in Go; one without a name of the shared type is written `_ shared "+c.typeName(o.Type)+"`")
	}
}

// sharedResult adds, to a message on `shared` at node where it is assigned, or on a `return` without a
// value for a node of 0, that the results of the function hold the type `shared T` and no result
// with the name `shared`.
func (c *checker) sharedResult(d *diag.Diagnostic, node int32) {
	if node != 0 && (c.tree.Node(node).Kind != syntax.NodeIdent || c.tree.Name(node) != "shared") {
		return
	}
	for fi := c.fn; fi >= 0; fi = c.info.Funcs[fi].Outer {
		f := c.info.Funcs[fi]
		sig := c.tree.Node(c.tree.Node(f.Decl).B)
		for i := 0; f.Decl != 0 && sig.Kind == syntax.NodeSignature && i < c.tree.ListLen(sig.B); i++ {
			r := c.tree.Node(c.tree.ListAt(sig.B, i))
			if n := c.tree.Node(r.B); c.tree.ListLen(r.A) == 0 && n.Kind == syntax.NodeSharedType {
				d.Related = append(d.Related, diag.Label{Span: n.Span, Text: "read as a type: " + c.a(c.info.TypeOf[r.B])})
				d.Notes = append(d.Notes, "in a list of results where no other result has a name, `"+c.text(r.B)+"` is a type, that of a value that several owners share")
				d.Help = append(d.Help, "for a result that the function assigns by its name, use another name, as in `(common "+c.text(n.A)+")`")
				if node != 0 {
					c.sharedSaid["result "+strconv.Itoa(int(fi))] = true
				}
				return
			}
		}
		if !f.Lit || node == 0 {
			return
		}
	}
}

// doubled reports whether the value at node leads to another that leads on, as a pointer to a
// shared value does.
func (c *checker) doubled(node int32) bool {
	T := &c.info.Types
	t := c.info.TypeOf[c.strip(node)]
	return t != types.Invalid && T.Points(t) && T.Points(T.Elem(T.Underlying(t)))
}

// sharedBraces completes the message on `{ ... }` at node, written where a shared value of the type t is
// expected, or behind its name: the value is written so, and then shared.
func (c *checker) sharedBraces(d *diag.Diagnostic, node int32, t types.Type) {
	T := &c.info.Types
	elem := T.Elem(T.Underlying(t))
	d.Notes = []string{"braces build a value, and a shared value is made of one: `shared(...)` moves it into storage that all its owners read"}
	d.Help = []string{}
	n := c.tree.Node(node)
	switch T.Under(elem) {
	case types.KindStruct, types.KindArray, types.KindSlice, types.KindMap:
	default:
		return
	}
	braces := n.Span
	if n.A != 0 {
		braces.Start = c.span(n.A).End
	}
	made := "shared(" + c.typeName(elem) + c.tree.File.Slice(braces) + ")"
	if T.Kind(t) == types.KindNamed {
		made = c.typeName(t) + "(" + made + ")"
	}
	d.Fixes = []diag.Fix{{Span: n.Span, Replacement: made, Text: "make the value, and share it"}}
}

// sharedOnValue reports `shared v` where v is a value: a builtin is called, and the word in front of
// a type makes a type. It returns false for a type.
func (c *checker) sharedOnValue(node int32) bool {
	value := c.tree.Node(node).A
	root := c.strip(value)
	for c.tree.Node(root).Kind == syntax.NodeSelector {
		root = c.strip(c.tree.Node(root).A)
	}
	if c.tree.Node(root).Kind != syntax.NodeIdent {
		return false
	}
	o := c.info.Objects[c.lookup(c.tree.Name(root))]
	if o.Kind != ObjVar && o.Kind != ObjConst {
		return false
	}
	before := len(c.diags)
	if c.expr(value); len(c.diags) > before {
		return true // the value has a mistake of its own
	}
	c.report(diag.Diagnostic{
		Code:    diag.NotAType,
		Message: "`" + c.text(value) + "` is not a type",
		Primary: diag.Label{Span: c.span(value), Text: "`shared` is followed by a type here, and this is a value"},
		Notes:   []string{"in front of a type the word makes another type, `shared T`; a value is shared by the builtin of the same name, which is called"},
		Fixes:   []diag.Fix{{Span: c.span(node), Replacement: "shared(" + c.tree.Text(value) + ")", Text: "share the value"}},
	})
	return true
}

// sharedMeant reports a list of parameters or results such as `(ok, shared bool)`, which is
// one of types since `shared` would be its only name with a type behind it, where nothing
// declares a type with the name of another entry. It returns the type that stands behind
// `shared`, for the signature to go on as it was meant, with a name for each entry, and zero
// where there is nothing to report. what is "parameter" or "result".
func (c *checker) sharedMeant(list int32, what string) int32 {
	count := c.tree.ListLen(list)
	if count < 2 {
		return 0
	}
	last := c.tree.Node(c.tree.ListAt(list, count-1))
	of := c.tree.Node(last.B)
	if c.tree.ListLen(last.A) > 0 || last.Flag != 0 || of.Kind != syntax.NodeSharedType {
		return 0
	}
	unknown, written := int32(0), ""
	each := c.text(of.A)
	for i := 0; i+1 < count; i++ {
		p := c.tree.Node(c.tree.ListAt(list, i))
		if c.tree.ListLen(p.A) > 0 || p.Flag != 0 || c.tree.Node(p.B).Kind != syntax.NodeIdent {
			return 0
		}
		name := c.tree.Name(p.B)
		written += name + " " + each + ", "
		if unknown == 0 && c.namesNothing(name) {
			unknown = p.B
		}
	}
	if unknown == 0 {
		return 0
	}
	if _, kind, found := c.similar(c.tree.Name(unknown), false); found && kind == "type" {
		return 0 // a type whose name is misspelled
	}
	c.report(diag.Diagnostic{
		Code:    diag.Undefined,
		Message: "undefined type `" + c.tree.Name(unknown) + "`",
		Primary: diag.Label{Span: c.span(unknown), Text: "this is read as a type, and nothing with this name is declared"},
		Related: []diag.Label{{Span: of.Span, Text: "this is a type, that of a value that several owners share"}},
		Notes:   []string{"a list of " + what + "s in which `shared` would be the only name with a type behind it is a list of types"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(c.tree.ListAt(list, 0)).Start, End: of.Span.End}, Replacement: written + "shared " + each, Text: "for names, give each its type"}},
	})
	return of.A
}

// nameMeant returns the name that is written at an entry of a list which sharedMeant or
// markMeant reported.
func (c *checker) nameMeant(node int32) string {
	switch c.tree.Node(node).Kind {
	case syntax.NodeSharedType:
		return "shared"
	case syntax.NodeFuncType:
		return c.funcMark(node)
	}
	return c.tree.Name(node)
}

// sharedListed adds a note to the message on a method with another signature than the one an
// interface lists, where a parameter of the listed one is `shared T` and that of the method a `T`.
func (c *checker) sharedListed(notes *[]string, have types.Type, asked types.Type) {
	T := &c.info.Types
	for i := 0; i < T.Count(asked) && i < T.Count(have); i++ {
		if of := T.At(asked, i); T.Kind(of) == types.KindShared && T.Elem(of) == T.At(have, i) {
			elem := c.typeName(T.Elem(of))
			*notes = append(*notes, "in a method that an interface lists, `(shared "+elem+")` is a parameter without a name, of the type `shared "+elem+"`; for one of the type `"+elem+"` write another name, or the type alone")
			return
		}
	}
}

// namedShared adds a note to the message on a function of another type than the one asked for,
// where a parameter of it has the name `shared`: the word was most likely meant for the type. It
// reports whether it did.
func (c *checker) namedShared(notes *[]string, signature int32) bool {
	if sig := c.tree.Node(signature); sig.Kind == syntax.NodeSignature {
		for i := 0; i < c.tree.ListLen(sig.A); i++ {
			p := c.tree.Node(c.tree.ListAt(sig.A, i))
			if p.Kind == syntax.NodeParam && c.tree.ListLen(p.A) == 1 && c.tree.Name(c.tree.ListAt(p.A, 0)) == "shared" && p.B != 0 {
				of := c.text(p.B)
				*notes = append(*notes, "in the parameters of a function `shared "+of+"` is a parameter with the name `shared`, as in Go; one without a name of the shared type is written `_ shared "+of+"`")
				return true
			}
		}
	}
	return false
}
