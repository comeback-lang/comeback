package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds shared values: the type `shared T` as it is written, `shared(v)`, which
// makes one, and the rule that what several owners share is read through each of them and
// written through none. How a shared value is reached through is in pointee, with pointers.

// sharedCompared says why two shared values have no `==`.
const sharedCompared = "`==` between two shared values could ask whether they are one value or whether their values are equal, so it is not defined"

// sharedCallee reports whether the function of a call, or the left side of a product, is the
// predeclared `shared`: where a type is expected, `shared (T)` and `shared *T` are then types.
func (c *checker) sharedCallee(node int32) bool {
	node = c.strip(node)
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	o := c.info.Objects[c.lookup(c.tree.Name(node))]
	return o.Kind == ObjBuiltin && o.Builtin == BuiltinShared
}

// sharedType returns the type of the shared values that hold the type written at node.
func (c *checker) sharedType(node int32) types.Type {
	// What is shared lives on the heap, so a type may hold itself behind one.
	c.indirect++
	elem := c.typeExpr(node)
	c.indirect--
	if elem == types.Invalid {
		return types.Invalid
	}
	return c.info.Types.Shared(elem)
}

// sharedPointer returns `shared *T`, with the marks of optionals that stand behind it, for the
// T that is written at node.
func (c *checker) sharedPointer(node int32, marks []int32) types.Type {
	T := &c.info.Types
	c.indirect++
	elem := c.typeExpr(node)
	c.indirect--
	if elem == types.Invalid {
		return types.Invalid
	}
	t := T.Shared(T.Pointer(elem))
	for i := len(marks) - 1; i >= 0 && t != types.Invalid; i-- {
		t = c.optional(t, marks[i])
	}
	return t
}

// sharedView reports a shared type written over the type t at node, which may hold a view.
func (c *checker) sharedView(node int32, t types.Type) {
	if t != types.Invalid {
		c.viewRefused(c.span(node), t, "a shared value cannot hold a view", "a shared value lives for as long as any of its owners does", "hold the view in a variable, and pass that to the functions that use it")
	}
}

// sharedCall checks `shared(v)`, which moves a value to the heap and yields its first owner.
// Of a type it is the type of a shared value, as in the conversion `(shared (T))(x)`.
func (c *checker) sharedCall(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if !c.builtinCount(node, 1, 1) {
		return invalid()
	}
	arg := c.tree.ListAt(n.B, 0)
	c.sharing = c.strip(arg)
	x := c.argument(arg)
	c.sharing = 0
	if x.mode == modeInvalid {
		return invalid()
	}
	if x.typ != types.Invalid && T.HoldsBorrow(x.typ) {
		c.sharedView(arg, x.typ)
		return invalid()
	}
	if x.mode == modeType {
		// The type by itself is looked at with every other type that is written.
		return operand{mode: modeType, typ: T.Shared(x.typ)}
	}
	if x.mode == modeNone {
		return c.badArgument(arg, "`shared(none)` has no type: `none` is the missing value of every optional type", "an optional of what?",
			[]string{}, []string{"for a shared value that may be missing, declare the type: `var s shared T? = none`"})
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid || c.sharedByMany(c.span(arg), x.typ) {
		return invalid()
	}
	before := x
	c.boxes(node, before)
	how := "shared"
	c.noWindow(x, how)
	c.given(before, &x, how)
	if x.mode == modeInvalid {
		return invalid()
	}
	return operand{mode: modeValue, typ: T.Shared(x.typ)}
}

// sharedOn finds, in a place, the shared value that it is reached through: the `cfg` of
// `cfg.table[0]` and of `&*cfg`. What lies behind it is read by all its owners and written
// by none. It returns 0 for a place that no shared value leads to, and in a package that comes
// with cb for what a raw pointer in the shared value leads to: a lock is such a pointer.
func (c *checker) sharedOn(node int32) int32 {
	T := &c.info.Types
	for node = c.bare(node); node != 0; {
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeSelector && c.info.Sel[node] != 0, n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			if c.lentAt(node) != 0 {
				return 0 // what a field of a view borrows, which is read only in itself
			}
			from := c.info.TypeOf[c.strip(n.A)]
			if T.IsShared(from) {
				return c.strip(n.A)
			}
			if T.Under(from) == types.KindRaw && c.at >= 0 && c.info.Packages[c.at].Held {
				return 0
			}
			node = c.bare(n.A)
		case n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSlice, n.Kind == syntax.NodeOr, n.Kind == syntax.NodeTypeAssert,
			n.Kind == syntax.NodeUnary && n.Op == syntax.And:
			node = c.bare(n.A)
		default:
			return 0
		}
	}
	return 0
}

// rawPast finds, in a place that the shared value at by leads to, the raw pointer that the place
// lies behind: the `by.to` of `(*by.to).n`. It returns 0 where there is none.
func (c *checker) rawPast(node int32, by int32) int32 {
	for node = c.bare(node); node != 0 && node != by; {
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeSelector, syntax.NodeUnary, syntax.NodeIndex, syntax.NodeSlice, syntax.NodeOr, syntax.NodeTypeAssert:
		default:
			return 0
		}
		if (n.Kind == syntax.NodeSelector || n.Kind == syntax.NodeUnary && n.Op == syntax.Mul) && c.info.Types.Under(c.info.TypeOf[c.strip(n.A)]) == types.KindRaw {
			return c.strip(n.A)
		}
		node = c.bare(n.A)
	}
	return 0
}

// sharedHeld finds the shared value that the method value written at node holds where it owns its
// receiver: the receiver itself, or what the receiver is a field of. The method is then called
// on what is shared, where it is. It returns 0 where there is none, and where an index or a
// call stands between: the method value then needs a receiver of its own.
func (c *checker) sharedHeld(node int32) int32 {
	for node = c.strip(c.tree.Node(node).A); ; {
		if c.info.Types.IsShared(c.info.TypeOf[node]) {
			return node
		}
		n := c.tree.Node(node)
		field := n.Kind == syntax.NodeSelector && c.info.Sel[node] != 0 && c.lentAt(node) == 0
		if !field && !(n.Kind == syntax.NodeUnary && n.Op == syntax.Mul) {
			return 0
		}
		node = c.strip(n.A)
	}
}

// sharedOpened reports whether an argument is a shared value of the type that its parameter
// asks for, where the parameter only reads it: the call is then lent what is shared.
func (c *checker) sharedOpened(x operand, asked types.Type) bool {
	T := &c.info.Types
	if !T.IsShared(x.typ) || x.typ == asked {
		return false
	}
	elem := T.Elem(T.Underlying(x.typ))
	// A parameter of a function type may be given a function that changes what it captured,
	// and is one that changes nothing just as well.
	return elem == asked || T.Kind(elem) == types.KindFunc && T.Mutating(elem) == asked
}

// sharedSays returns what an argument of the type have says about the type parameters in the
// type of its parameter: the type itself, or that of the value a shared value leads to, where
// the parameter p asks for a type that is built the same way and only reads it.
func (c *checker) sharedSays(have types.Type, want types.Type, p Object) types.Type {
	T := &c.info.Types
	if p.Mode != types.ModeDefault || !T.IsShared(have) || T.IsShared(want) {
		return have
	}
	elem := T.Elem(T.Underlying(have))
	from, to := T.Origin(elem), T.Origin(want)
	if from == to && (from != types.Invalid || T.Kind(elem) == T.Kind(want) && T.Kind(want) != types.KindParam) {
		return elem
	}
	return have
}

// sharedFor reports whether a value of the type elem is wanted as a shared one: the type t is that of
// the shared values that hold it, or an optional of one.
func (c *checker) sharedFor(t types.Type, elem types.Type) bool {
	T := &c.info.Types
	if t != types.Invalid && T.Kind(t) == types.KindOptional {
		t = T.Elem(t)
	}
	return t != types.Invalid && T.IsShared(t) && T.Elem(T.Underlying(t)) == elem
}

// sharedOffer names `shared` where a program writes `&` before a literal, as in Go.
func sharedOffer(literal string) string {
	return "for a value that several owners read and none of them changes, write `shared(" + inBrief(literal) + ")`"
}

// sharedField adds, to the message on a name that a struct does not have, that `shared Thing` in
// the struct declares a field with the name `shared`, where a `Thing` has the name.
func (c *checker) sharedField(d *diag.Diagnostic, t types.Type, name string) bool {
	T := &c.info.Types
	if T.Under(t) != types.KindStruct {
		return false
	}
	of := ""
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); f.Name == "shared" && T.LookupFrom(f.Type, name, c.at).Kind != types.NotFound {
			of = c.typeName(f.Type)
		}
	}
	if of == "" {
		return false
	}
	c.sharedNamed(d, of)
	d.Help[len(d.Help)-1] += ", and write `.value." + name + "`"
	return true
}

// sharedKey is sharedField for a key of a literal, which names the type of the field `shared`.
func (c *checker) sharedKey(d *diag.Diagnostic, t types.Type, name string) bool {
	T := &c.info.Types
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); f.Name == "shared" && c.typeName(f.Type) == name {
			c.sharedNamed(d, name)
			return true
		}
	}
	return false
}

// sharedWanted adds, to the message on a value of a wrong type, how a value is shared, where
// the program has the value and a shared one is asked for, and how a value is had from a shared
// one, where it is the other way round.
func (c *checker) sharedWanted(d *diag.Diagnostic, node int32, target types.Type) bool {
	T := &c.info.Types
	inner := c.strip(node)
	found := c.info.TypeOf[inner]
	if found == types.Invalid || target == types.Invalid {
		return false
	}
	if T.Under(target) == types.KindResult && T.Kind(T.Value(target)) != types.KindTuple {
		target = T.Value(target)
	}
	if T.Kind(target) == types.KindOptional && T.IsShared(T.Elem(target)) && !T.IsShared(found) {
		target = T.Elem(target)
	}
	if c.sharedOther(d, node, found, target) {
		return true
	}
	if T.IsShared(found) == T.IsShared(target) {
		return false
	}
	if T.IsShared(target) {
		elem := T.Elem(T.Underlying(target))
		switch n := c.tree.Node(inner); {
		case T.Kind(target) != types.KindShared:
			return false // a type with a name of its own, which a conversion leads to
		case found == elem || T.IsUntyped(found) && T.Default(found) == elem:
			d.Notes = []string{"a shared value is made of a value: `shared(...)` moves it into storage that all its owners read"}
			if name := c.onlyLent(inner); name != "" && !T.IsCopy(elem) {
				// The caller lent it: nothing here can move it.
				d.Help = []string{"declare the parameter as `" + name + " " + c.typeName(target) + "`: the caller shares the value once, and each copy is one more owner"}
				if c.cloneable(elem) && c.uncloneable(elem, map[types.Type]bool{}) == "" {
					d.Help = append(d.Help, "or share a copy of the value, `shared(clone("+name+"))`")
				}
			} else if n.Kind == syntax.NodeIdent || n.Kind == syntax.NodeCall || n.Kind == syntax.NodeCompositeLit || n.Kind >= syntax.NodeInt && n.Kind <= syntax.NodeString {
				d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "shared(" + c.tree.Text(node) + ")", Text: "share the value"}}
			} else {
				d.Help = []string{"to share the value, write `shared(" + c.text(node) + ")`"}
			}
		case T.Kind(found) == types.KindPointer && T.Elem(found) == elem:
			d.Notes = []string{"a pointer is the one owner of its value, and a shared value has any number of owners: neither becomes the other"}
			if n.Kind == syntax.NodeCall && c.info.Calls[inner].Kind == CallBuiltin && c.info.Calls[inner].Builtin == BuiltinNew && c.info.Aux[inner] != NewOfType {
				d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: "shared", Text: "share the value"}}
			} else if made := c.madeBy(inner, BuiltinNew); made != 0 {
				// Moving the value out twice, once for each owner that is wanted, is refused.
				name := c.tree.Name(inner)
				d.Related = append(d.Related, diag.Label{Span: c.span(made), Text: "`" + name + "` is made here, as a pointer"})
				d.Help = []string{"make it shared from the start, `" + name + " := shared(" + inBrief(c.tree.Text(made)) + ")`: each copy of `" + name + "` is then one more owner",
					"where the value is changed first, share it once it is complete, `" + c.spare("owner", "own") + " := shared(*" + name + ")`, and use that from there on"}
			} else if name := c.onlyLent(inner); name != "" {
				d.Help = []string{"declare the parameter as `" + name + " " + c.typeName(target) + "`: the caller shares the value once, and each copy is one more owner"}
			} else {
				d.Help = []string{"to share what the pointer owns, move it out: `shared(*" + c.enclose(node) + ")`"}
			}
		default:
			return false
		}
		return true
	}
	if elem := T.Elem(T.Underlying(found)); elem != target {
		return false
	}
	of := "*" + c.enclose(node)
	if inner == c.forNode && strings.HasPrefix(c.forWhat, "field `shared`") {
		c.sharedNamed(d, c.typeName(target))
		return true
	}
	switch {
	case c.lentField:
		// A lent field of a view: the value is lent where its owners read it, with no copy.
		d.Notes = []string{"the field refers to a value that lives elsewhere, and " + c.a(found) + " is one of the owners of that value"}
		if name := c.spare("owner", "shared"); c.placeWanted && c.tree.Node(inner).Kind == syntax.NodeCall {
			d.Help = []string{"to lend the value that is shared, keep the owner in a variable first, `" + name + " := " + c.text(inner) + "`, and write `*" + name + "`"}
		} else {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: of, Text: "lend the value that is shared"}}
		}
	case T.IsCopy(target) && !c.placeWanted:
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "*" + c.enclose(node), Text: "copy the value that is shared"}}
		return true
	case c.placeWanted:
		d.Notes = []string{"a shared value may have any number of owners, and each of them may read the value at any time, so nothing ever changes it"}
		if c.cloneable(target) {
			d.Help = []string{"to change a copy of your own, make one, as in `mine := clone(" + of + ")`, and lend that"}
		}
	default:
		d.Notes = []string{"a shared value may have any number of owners, so none of them gives the value away"}
		if c.cloneable(target) && c.uncloneable(target, map[types.Type]bool{}) == "" {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "clone(*" + c.enclose(node) + ")", Text: "make a copy of it", Choice: true}}
		} else {
			d.Help = []string{"what keeps the value is declared as " + c.a(found) + ", and is one more owner; a parameter that only reads or calls it is declared as " + c.a(target) + " without `sink`"}
		}
	}
	return true
}

// sharedOther completes the message on a value of the type found, where one of the type target is
// asked for, and one of the two is shared: for what is shared in one way and asked for in
// another.
func (c *checker) sharedOther(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	if !T.IsShared(found) {
		return false
	}
	inner := c.strip(node)
	from := T.Elem(T.Underlying(found))
	switch {
	case T.Kind(target) == types.KindPointer && T.Elem(target) == from:
		d.Notes = []string{"a pointer is the one owner of its value, and a shared value has any number of owners: neither becomes the other"}
		d.Help = []string{"a parameter `" + c.spare("c", "v", "p") + " " + c.typeName(from) + "` in the default mode reads the value whatever owns it: a variable, a pointer or a shared value", "what keeps the value is declared as " + c.a(found)}
		return true
	case !T.IsShared(target):
		return false
	}
	to := T.Elem(T.Underlying(target))
	n := c.tree.Node(inner)
	switch {
	case T.Kind(from) == types.KindPointer && T.Elem(from) == to && n.Kind == syntax.NodeCall && c.sharedCallee(n.A) && c.tree.ListLen(n.B) == 1:
		// `shared(p)`, for what `p` owns.
		arg := c.tree.ListAt(n.B, 0)
		d.Notes = []string{"`" + c.text(inner) + "` shares the pointer, and what is asked for shares the value that the pointer owns"}
		if made := c.tree.Node(c.strip(arg)); made.Kind == syntax.NodeCall && c.info.Calls[c.strip(arg)].Kind == CallBuiltin && c.info.Calls[c.strip(arg)].Builtin == BuiltinNew && c.info.Aux[c.strip(arg)] != NewOfType {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "shared(" + c.tree.Text(c.tree.ListAt(made.B, 0)) + ")", Text: "share the value"}}
		} else if c.onlyLent(c.strip(arg)) == "" && c.tree.Node(c.strip(arg)).Kind == syntax.NodeIdent {
			d.Fixes = []diag.Fix{{Span: c.span(arg), Replacement: "*" + c.enclose(arg), Text: "move the value out of the pointer, and share that"}}
		} else {
			d.Help = []string{"to share what the pointer owns, move it out: `shared(*" + c.enclose(arg) + ")`"}
		}
		return true
	case T.IsDynamic(to) && !T.IsDynamic(from) && T.Implements(from, to).Kind == types.NoFlaw:
		d.Notes = []string{"what is shared stays as it was made, for every owner, so no owner makes another value of it"}
		d.Help = []string{"make the interface value first, and share that: `shared(" + c.typeName(to) + "(...))`, with the value itself for the dots"}
		if n.Kind == syntax.NodeCall && c.sharedCallee(n.A) && c.tree.ListLen(n.B) == 1 {
			arg := c.tree.ListAt(n.B, 0)
			d.Help = []string{}
			d.Fixes = []diag.Fix{{Span: c.span(arg), Replacement: c.typeName(to) + "(" + c.tree.Text(arg) + ")", Text: "make the interface value first, and share that"}}
		}
		return true
	}
	return false
}

// onlyLent returns the name of the parameter that is written at node, where its caller only
// lent it: nothing in the function moves it. It returns "" for everything else.
func (c *checker) onlyLent(node int32) string {
	obj := c.info.Ref[node]
	if c.tree.Node(node).Kind != syntax.NodeIdent || obj == 0 {
		return ""
	}
	if o := c.info.Objects[obj]; o.Param && o.Mode != types.ModeSink && !o.Loop {
		return o.Name
	}
	return ""
}

// sharedNamed says that a struct has a field with the name `shared`, of the type of, where the
// program means one that is shared and has no name.
func (c *checker) sharedNamed(d *diag.Diagnostic, of string) {
	d.Notes = append(d.Notes, "`shared "+of+"` in a struct declares a field with the name `shared`, of the type `"+of+"`: a shared value is not embedded")
	d.Help = append(d.Help, "give the field a name in front of its type, as in `value shared "+of+"`")
}

// inBrief shortens the text of a literal for a help to what its type says: `Config{...}`.
func inBrief(text string) string {
	if at := strings.IndexByte(text, '{'); at > 0 && len(text) > 40 && strings.HasSuffix(text, "}") {
		return text[:at] + "{...}"
	}
	return shortened(text)
}

// sharedNotes says why nothing is written through the shared value at by, and what is
// written instead.
func (c *checker) sharedNotes(by int32) ([]string, []string) {
	T := &c.info.Types
	t := c.info.TypeOf[by]
	elem := T.Elem(T.Underlying(t))
	notes := []string{c.a(t) + " may have any number of owners, and each of them may read the value at any time, so nothing ever changes it"}
	help := []string{}
	made := c.madeShared(by)
	if made != 0 {
		// The owner is made in this function: the value can still be changed before that.
		help = append(help, "to give the value what it is to hold, change it before it is shared: keep it in a variable of its own, `"+c.spare("value", "whole")+" := "+inBrief(c.tree.Text(made))+"`, and share that when it is complete")
	}
	mine, then := c.spare("mine", "own"), "`shared(...)` then shares that"
	if root := c.rootOf(by); root != 0 && c.info.Objects[root].Kind == ObjVar && !c.sealed(root, by) && !(c.info.Objects[root].Param && c.info.Objects[root].Mode == types.ModeDefault) && c.isPath(by) {
		then = "change that, and store it as the new value, `" + c.text(by) + " = shared(" + mine + ")`: the other owners keep the value that they have"
		if place := c.readOutOf(by); place != "" {
			then = "change that, and store it where `" + c.text(by) + "` was read from, `" + place + " = shared(" + mine + ")`: `" + c.text(by) + "` is one more owner, and giving it another value would change nothing else"
		}
	}
	if c.cloneable(elem) && c.uncloneable(elem, map[types.Type]bool{}) == "" {
		help = append(help, "to change a copy of your own, make it first: `"+mine+" := "+c.ownCopy(by, elem)+"`; "+then)
	} else if made == 0 {
		help = append(help, "build a new value that holds what is to be there, and share that")
	}
	if made == 0 {
		help = append(help, "a value that several owners change needs a lock around it: `shared(sync.NewMutex(...))` makes a `shared sync.Mutex[T]`")
	}
	return notes, help
}

// ownCopy returns how the program copies the value of the type elem that the shared value at by
// leads to: `*n` where the type is copied, and `clone(*c)` where it is moved.
func (c *checker) ownCopy(by int32, elem types.Type) string {
	if c.info.Types.IsCopy(elem) {
		return c.starred(by)
	}
	return "clone(" + c.starred(by) + ")"
}

// readOutOf returns, for a variable that is given a copy of an element or of an entry where it is
// declared, by a loop, an `if` or `:=`, the element or the entry as the program would write
// it, as in `xs[i]`. It returns "" for every other expression, and where that place is only read.
func (c *checker) readOutOf(by int32) string {
	by = c.strip(by)
	obj := c.info.Ref[by]
	if c.tree.Node(by).Kind != syntax.NodeIdent || obj == 0 || c.info.Objects[obj].Param || c.info.Objects[obj].Func != c.fn || c.fn < 0 {
		return ""
	}
	place, key := c.readOutIn(c.info.Funcs[c.fn].Decl, c.info.Objects[obj].Ident)
	if place == 0 || c.sharedOn(place) != 0 || c.sealed(c.rootOf(place), place) {
		return ""
	}
	if key == "" {
		return c.text(place)
	}
	return c.text(place) + "[" + key + "]"
}

// readOutIn finds, below a node, the declaration of a variable that takes a copy of an element,
// and returns the element, or what a loop ranges over and the name of its index.
func (c *checker) readOutIn(node int32, ident int32) (int32, string) {
	n := c.tree.Node(node)
	if node == 0 || ident == 0 {
		return 0, ""
	}
	if n.Kind == syntax.NodeRange && n.Op == syntax.Define && c.tree.ListLen(n.A) == 2 && c.tree.ListAt(n.A, 1) == ident {
		over := c.strip(n.B)
		if t := c.info.TypeOf[over]; t == types.Invalid || !c.oneKind(t, types.KindSlice, types.KindMap) || c.tree.Node(over).Kind == syntax.NodeUnary {
			return 0, "" // with a `&` the variable is the element itself
		}
		key := c.tree.ListAt(n.A, 0)
		if c.tree.Node(key).Kind != syntax.NodeIdent || c.tree.Name(key) == "_" {
			return over, c.spare("i", "at", "index")
		}
		return over, c.tree.Name(key)
	}
	if n.Kind == syntax.NodeAssign && n.Op == syntax.Define && c.tree.ListLen(n.A) == 1 && c.tree.ListLen(n.B) == 1 && c.tree.ListAt(n.A, 0) == ident {
		from := c.strip(c.tree.ListAt(n.B, 0))
		if c.tree.Node(from).Kind == syntax.NodeOr {
			from = c.strip(c.tree.Node(from).A)
		}
		if c.tree.Node(from).Kind == syntax.NodeIndex && c.rootOf(from) != 0 {
			return from, ""
		}
		return 0, ""
	}
	for _, child := range c.tree.Children(node) {
		if place, key := c.readOutIn(child, ident); place != 0 {
			return place, key
		}
	}
	return 0, ""
}

// lastName returns the name that a path ends in, as `cfg` for `s.cfg`.
func (c *checker) lastName(path int32) string {
	path = c.strip(path)
	if n := c.tree.Node(path); n.Kind == syntax.NodeSelector {
		return c.tree.Name(n.B)
	}
	return c.tree.Name(path)
}

// isPath reports whether an expression names a variable, or a field that is reached from one
// without an index or a call: it can stand on the left of an assignment as it is written.
func (c *checker) isPath(node int32) bool {
	for node = c.strip(node); c.tree.Node(node).Kind == syntax.NodeSelector; node = c.strip(node) {
		node = c.tree.Node(node).A
	}
	return c.tree.Node(node).Kind == syntax.NodeIdent
}

// madeShared returns the value that the shared value at by was made of, where that is a
// variable of this function which is declared from `shared(...)`, or 0.
func (c *checker) madeShared(by int32) int32 {
	return c.madeBy(by, BuiltinShared)
}

// madeBy is madeShared for a variable that is declared from a call of either builtin, `shared`
// or `new`.
func (c *checker) madeBy(by int32, builtin Builtin) int32 {
	by = c.strip(by)
	obj := c.info.Ref[by]
	if c.tree.Node(by).Kind != syntax.NodeIdent || obj == 0 || c.info.Objects[obj].Param || c.info.Objects[obj].Func != c.fn || c.fn < 0 {
		return 0
	}
	return c.madeIn(c.info.Funcs[c.fn].Decl, c.info.Objects[obj].Ident, builtin)
}

// madeIn finds, below a node, the declaration `ident := shared(value)`, or `ident := new(value)`,
// and returns the value, or 0.
func (c *checker) madeIn(node int32, ident int32, builtin Builtin) int32 {
	n := c.tree.Node(node)
	if node == 0 || ident == 0 {
		return 0
	}
	if (n.Kind == syntax.NodeAssign && n.Op == syntax.Define || n.Kind == syntax.NodeVarSpec) && n.A != 0 {
		values := n.B
		if n.Kind == syntax.NodeVarSpec {
			values = n.C
		}
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			if c.tree.ListAt(n.A, i) != ident || c.tree.ListLen(values) != c.tree.ListLen(n.A) {
				continue
			}
			value := c.strip(c.tree.ListAt(values, i))
			call := c.tree.Node(value)
			if call.Kind != syntax.NodeCall || c.tree.Node(c.strip(call.A)).Kind != syntax.NodeIdent || c.tree.ListLen(call.B) != 1 {
				continue
			}
			o := c.info.Objects[c.lookup(c.tree.Name(c.strip(call.A)))]
			if o.Kind == ObjBuiltin && o.Builtin == builtin && !(builtin == BuiltinNew && c.info.Aux[value] == NewOfType) {
				return c.tree.ListAt(call.B, 0)
			}
		}
	}
	for _, child := range c.tree.Children(node) {
		if found := c.madeIn(child, ident, builtin); found != 0 {
			return found
		}
	}
	return 0
}

// sharedWritten reports a write to a place that the shared value at by leads to.
func (c *checker) sharedWritten(node int32, by int32, action string) {
	c.sharedTold(by)
	raw := c.rawPast(node, by)
	if key := strconv.Itoa(int(c.fn)) + " " + strconv.Itoa(int(c.rootOf(by))) + " " + c.text(by) + pick(raw != 0, " raw", ""); strings.HasSuffix(action, " is assigned") {
		if c.sharedSaid[key] {
			return // the next line of the same run: `c.name = "a"; c.port = 80`
		}
		c.sharedSaid[key] = true
	}
	d := diag.Diagnostic{
		Code:    diag.SharedWritten,
		Message: action + ", but what `" + c.text(by) + "` shares is never written",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what every owner of the value reads"},
		Related: []diag.Label{{Span: c.span(by), Text: "this is " + c.a(c.info.TypeOf[by])}},
	}
	d.Notes, d.Help = c.sharedNotes(by)
	if raw != 0 {
		p := c.spare("p", "at")
		d.Message = action + ", but it is reached through `" + c.text(by) + "`, and nothing is written through a shared value"
		d.Primary.Text = "every owner of the value holds the raw pointer that leads here"
		d.Notes = []string{"what a raw pointer leads to is no part of the value, and nobody but the program knows who else reads it at the same time"}
		d.Help = []string{"where nobody else does, copy the pointer first, `" + p + " := " + c.text(raw) + "`, and write through `" + p + "`"}
	}
	c.report(d)
}

// sharedTold notes that a use of the shared value at by was reported: its variable is then not
// reported as unused as well.
func (c *checker) sharedTold(by int32) {
	if root := c.rootOf(by); root != 0 {
		c.info.Objects[root].Used = true
	}
}

// sharedGrown reports `append` to a slice that the shared value at by leads to, whose result
// goes elsewhere.
func (c *checker) sharedGrown(node int32, by int32) {
	d := diag.Diagnostic{
		Code:    diag.SharedWritten,
		Message: "`append` takes over `" + c.text(node) + "`, but what `" + c.text(by) + "` shares is never written",
		Primary: diag.Label{Span: c.span(node), Text: "every owner of the value reads these elements where they are"},
		Related: []diag.Label{{Span: c.span(by), Text: "this is " + c.a(c.info.TypeOf[by])}},
	}
	notes, help := c.sharedNotes(by)
	d.Notes = notes
	if c.cloneable(c.info.TypeOf[c.strip(node)]) {
		d.Help = []string{"to make a slice of its own that starts with these elements, copy them first: `append(clone(" + c.text(node) + "), ...)`"}
	}
	d.Help = append(d.Help, help...)
	c.sharedTold(by)
	c.report(d)
}

// sharedCalled reports a call of a function that may change what it captured, where the
// function lies in what the shared value at by leads to. doing is "called" or "lent to be
// called". Where node is by, the program left out the `*`.
func (c *checker) sharedCalled(node int32, by int32, doing string) {
	T := &c.info.Types
	node, by = c.strip(node), c.strip(by)
	held := c.info.TypeOf[node]
	if node == by {
		held = T.Elem(T.Underlying(held))
	}
	d := diag.Diagnostic{
		Code:    diag.SharedWritten,
		Message: "`" + c.text(node) + "` cannot be " + doing + ": a `mutating func` may change what it captured, and what `" + c.text(by) + "` shares is never written",
		Primary: diag.Label{Span: c.span(node), Text: "the function may change what it captured"},
	}
	if node != by {
		d.Related = []diag.Label{{Span: c.span(by), Text: "this is " + c.a(c.info.TypeOf[by])}}
	}
	d.Notes = []string{c.a(c.info.TypeOf[by]) + " may have any number of owners, and each of them may call the function at any time: a call that changes what others call is a write"}
	d.Help = []string{"where the function that is kept there changes nothing it captured, its type is written without `mutating`, and every owner may call it"}
	if T.IsOnce(held) {
		d.Message = "`" + c.text(node) + "` cannot be " + doing + ": a call uses a `once func` up, and what `" + c.text(by) + "` shares is never written"
		d.Primary.Text = "the function is called at most once"
		d.Notes = []string{c.a(c.info.TypeOf[by]) + " may have any number of owners, and each of them may call the function at any time: the first call would use it up for all of them"}
		d.Help = []string{"where the function that is kept there gives away and changes nothing it captured, its type is written without `once`, and every owner may call it, as often as it wants"}
	}
	c.sharedTold(by)
	c.report(d)
}

// sharedReceiver reports the call of a method that changes or takes over a receiver which the
// shared value at by leads to. action says what the method does, and declared where it says so.
func (c *checker) sharedReceiver(node int32, by int32, action string, declared diag.Label) {
	d := diag.Diagnostic{
		Code:    diag.SharedWritten,
		Message: action + ", but what `" + c.text(by) + "` shares is never written",
		Primary: diag.Label{Span: c.span(node), Text: "through " + c.a(c.info.TypeOf[by]) + " only methods with a receiver in the default mode are called"},
		Related: []diag.Label{declared},
	}
	d.Notes, d.Help = c.sharedNotes(by)
	c.sharedTold(by)
	c.report(d)
}

// sharedEntry reports a write to a part of the entry of a map, `m[k].x = 1`, where the entry is one
// of the owners of a shared value.
func (c *checker) sharedEntry(node int32, entry string) {
	owner, mine := c.spare("e", "entry", "owner"), c.spare("mine", "own")
	c.report(diag.Diagnostic{
		Code:    diag.SharedWritten,
		Message: "`" + c.text(node) + "` is assigned, but what `" + entry + "` shares is never written",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what every owner of the value reads"},
		Notes:   []string{"an entry of the map is one of the owners of the value. It may have any number of others, and each of them may read the value at any time, so nothing ever changes it"},
		Help:    []string{"to give the entry another value, change a copy and store that: `if " + owner + " := " + entry + " { " + mine + " := clone(*" + owner + "); ... ; " + entry + " = shared(" + mine + ") }`"},
	})
}
