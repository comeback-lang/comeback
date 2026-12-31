package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds what the checker knows about values that are not plain data: a type
// with a cleanup method, the marker `nocopy`, and the copy of a receiver that a method
// changes for nothing.

// cleanupDecl checks the declaration of a method named `cleanup`: the compiler calls it
// when the owner of a value dies, so it has an `inout` receiver, no parameters and no
// results. It says whether the declaration can stand.
func (c *checker) cleanupDecl(decl int32, typeName string) bool {
	d := c.tree.Node(decl)
	recv := c.tree.Node(d.D)
	sig := c.tree.Node(d.B)
	calls := "the compiler calls `cleanup` when the owner of " + article(typeName) + " dies, on the value itself, just before its fields are freed"
	switch {
	case recv.Flag&syntax.FlagInout == 0:
		mode := "the default mode, which only reads the value"
		if recv.Flag&syntax.FlagSink != 0 {
			mode = "the mode `sink`, which takes the value over"
		}
		diagnostic := diag.Diagnostic{
			Code:    diag.BadCleanup,
			Message: "the cleanup method of `" + typeName + "` needs an `inout` receiver",
			Primary: diag.Label{Span: recv.Span, Text: "declared in " + mode},
			Notes:   []string{calls + ": the method changes the value in place and leaves it where it is"},
		}
		text := c.tree.File.Text
		switch {
		case recv.A == 0:
			diagnostic.Help = []string{"give the receiver a name and the mode: `func (v inout " + typeName + ") cleanup()`"}
		case recv.Flag&syntax.FlagSink != 0:
			from, to := c.span(recv.A).End, c.span(recv.B).Start
			if at := strings.Index(text[from:to], "sink"); at >= 0 {
				diagnostic.Fixes = []diag.Fix{{Span: source.Span{Start: from + at, End: from + at + len("sink")}, Replacement: "inout", Text: "declare the receiver `inout`"}}
			}
		default:
			diagnostic.Fixes = []diag.Fix{{Span: c.span(recv.B), Replacement: "inout " + c.tree.Text(recv.B), Text: "declare the receiver `inout`"}}
		}
		c.report(diagnostic)
		return false
	case c.tree.ListLen(sig.A) > 0:
		first, last := c.tree.ListAt(sig.A, 0), c.tree.ListAt(sig.A, c.tree.ListLen(sig.A)-1)
		c.report(diag.Diagnostic{
			Code:    diag.BadCleanup,
			Message: "the cleanup method of `" + typeName + "` cannot have parameters",
			Primary: diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "nothing passes a value for this"},
			Notes:   []string{calls + ", and it has nothing to pass"},
			Help:    []string{"keep what the method needs in the fields of `" + typeName + "`"},
		})
		return false
	case c.tree.ListLen(sig.B) > 0 || sig.C != 0:
		span := source.Span{}
		if c.tree.ListLen(sig.B) > 0 {
			span = source.Span{Start: c.span(c.tree.ListAt(sig.B, 0)).Start, End: c.span(c.tree.ListAt(sig.B, c.tree.ListLen(sig.B)-1)).End}
		}
		what := "a value"
		if sig.C != 0 {
			what = "an error"
			if span.End == 0 {
				span = c.span(sig.C)
			} else {
				span.End = c.span(sig.C).End
			}
		}
		c.report(diag.Diagnostic{
			Code:    diag.BadCleanup,
			Message: "the cleanup method of `" + typeName + "` cannot return " + what,
			Primary: diag.Label{Span: span, Text: "nothing receives this"},
			Notes:   []string{calls + ": " + what + " that it returned would have nowhere to go"},
			Help:    []string{"deal with a failure inside the method; a method that the program calls, such as `func (v sink " + typeName + ") Close() ! error`, can report one"},
		})
		return false
	}
	return true
}

// cleanupUsed reports `x.cleanup`, called or not: the name is reserved for the call
// that the compiler makes, so that nothing is cleaned up twice.
func (c *checker) cleanupUsed(node int32, x operand, sel types.Selection) {
	n := c.tree.Node(node)
	t := c.typeName(x.typ)
	if c.info.Types.Points(x.typ) {
		t = c.typeName(c.info.Types.Elem(x.typ))
	}
	owner := "`" + t + "`"
	if len(sel.Path) > 0 && sel.Recv != types.Invalid {
		// The method is promoted from an embedded field: it is the cleanup method of
		// the type that declares it.
		owner = "`" + c.typeName(sel.Recv) + "`, promoted to `" + t + "`,"
	}
	sooner := "to release the value sooner, let its owner end: give the value to a function that takes it as a `sink` parameter, or close the block the variable lives in"
	if c.info.Types.IsShared(c.info.TypeOf[c.strip(n.A)]) || c.sharedOn(n.A) != 0 {
		sooner = "a value that is shared is released when the last of its owners ends: keep fewer of them, or end them sooner, by closing the block that a variable lives in or by giving a field or an entry another value"
	}
	c.report(diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "the cleanup method of " + owner + " cannot be called",
		Primary: diag.Label{Span: c.span(n.B), Text: "the compiler calls this when the owner of the value dies"},
		Notes:   []string{"`cleanup` runs once for every value, when its owner dies; a call written in the program would make it run twice"},
		Help: []string{
			sooner,
			"for something the program does on purpose, declare a method under another name, such as `Close`",
		},
	})
}

// cleanupAsked reports an interface that lists a method named `cleanup`.
func (c *checker) cleanupAsked(ident int32) {
	c.report(diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "an interface cannot ask for a method named `cleanup`",
		Primary: diag.Label{Span: c.span(ident), Text: "this name is kept for the method the compiler calls"},
		Notes:   []string{"`cleanup` runs once for every value, when its owner dies; through an interface the program could call it a second time"},
		Help:    []string{"ask for a method under another name, such as `Close`"},
	})
}

// noCopyHere reports `nocopy`, or the marker `unsafe.NoShare`, anywhere but as the type of a field of a
// struct.
func (c *checker) noCopyHere(node int32, t types.Type) {
	name, example := "`nocopy`", "`type Token struct { id int; _ nocopy }`"
	does := "a struct with a field of this type is a move type, so its values are never copied silently"
	if c.info.Types.IsNoShare(t) {
		name, example = "`"+c.typeName(t)+"`", "`type Count struct { n "+c.unsafeName()+".Cell[int]; _ "+c.typeName(t)+" }`"
		does = "one goroutine at a time reaches a value of a struct with a field of this type, so its methods need no lock"
	}
	d := diag.Diagnostic{
		Code:    diag.BadNoCopy,
		Message: name + " can only be the type of a field of a struct",
		Primary: diag.Label{Span: c.span(node), Text: "not the type of a field"},
		Notes:   []string{name + " holds nothing and takes no space; " + does},
		Help:    []string{"declare a struct with the marker, as in " + example + ", and use that type here"},
	}
	if at := c.span(node).Start; node == c.embeds {
		d.Message = name + " cannot be embedded: it marks a struct as the type of one of its fields"
		d.Primary.Text = "this would give the struct the fields and methods of the marker, which has none"
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "_ ", Text: "a field that nothing reads is named `_`"}}
	}
	c.report(d)
}

// lendsUnderOther reports a conversion under `&`, or as the receiver of a method that
// changes its receiver, which would lend a value as a type that differs from its own
// in having a cleanup method, also in what two optionals hold, at any depth. A
// conversion of a value of a move type is that value itself, so what is done through
// the borrow is done to it: a value could be put there, or taken from there, behind
// the back of the cleanup method. whole is the expression that lends, operand the
// conversion, and does says what lends: "`&H(x)` would lend", "`Push` changes its
// receiver, and `Stack(g)` would lend".
//
// x is the operand that is converted, and x.place says that it is a place of the
// program; the help names the move into a variable only where x can give its value
// away (see givesAway). Whatever is no whole value
// that the expression made (see wholeMade) is looked at as a place is: a part of such a
// value, what a pointer owns, a window. A whole value that an expression made, as the
// result of a call, is refused only where the type with the cleanup method is the one
// it had: it dies as that type, whatever was put in it through the borrow. One that is
// converted into such a type is moved to a temporary of the new type by the lowering
// (see conversion there), and is cleaned up as it; what the conversions inside that one
// made of the value no longer matters, so `&Ck?((func() int)?(mk()))` lends a `Ck?`.
func (c *checker) lendsUnderOther(whole int32, operand int32, does string, x operand) bool {
	T := &c.info.Types
	node := c.strip(operand)
	made := !x.place && c.wholeMade(operand)
	for {
		n := c.tree.Node(node)
		if n.Kind != syntax.NodeCall || c.info.Calls[node].Kind != CallConversion || c.tree.ListLen(n.B) != 1 {
			return false
		}
		arg := c.strip(c.tree.ListAt(n.B, 0))
		from, to := c.info.TypeOf[arg], c.info.TypeOf[node]
		if from == types.Invalid || to == types.Invalid || T.IsCopy(from) || !T.Relabels(from, to) {
			return false // a copy, or a value of its own: nothing is seen as another type
		}
		if made && !T.Mentions(from) && !T.Mentions(to) && (T.CleanedHeld(from, to) || T.HasCleanup(to) && from != to) {
			// The lowering moves a whole temporary to a temporary of the type it is
			// converted to where the two types are such, and made says that the value
			// is a whole temporary: from here on the value is of that type, and dies
			// as it. Through a type parameter the move is made in some instances
			// only, so there every conversion is looked at.
			return false
		}
		// The type with the cleanup method, and whether it is on the side of the value:
		// the two types themselves, or what two optionals hold where they are two
		// types, also through every type a type parameter may stand for.
		with, onFrom, stand := types.Invalid, false, ""
		for _, side := range c.cleanupsBetween(from, to) {
			if made && !side.onFrom {
				continue
			}
			with, onFrom, stand = side.with, side.onFrom, c.standsNote(side)
			break
		}
		if with != types.Invalid {
			why := "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. Through a borrow as `" + c.typeName(to) + "`, a value could be put in the place or taken from it without that method knowing"
			if !onFrom {
				why = "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. A value that is put in the place through a borrow as `" + c.typeName(to) + "` dies as what `" + c.text(arg) + "` is, " + c.a(from) + ", and the method never runs for it"
			}
			d := diag.Diagnostic{
				Code:    diag.WrongType,
				Message: does + " " + c.a(from) + " as " + c.a(to),
				Primary: diag.Label{Span: c.span(whole), Text: "`" + c.text(arg) + "` is " + c.a(from) + ", and the conversion is that same place under another type"},
				Notes: []string{
					"a value of a move type has one owner, so `" + c.text(node) + "` is no copy: it is `" + c.text(arg) + "` itself, seen as " + c.a(to) + ", and whatever is done through the borrow is done to `" + c.text(arg) + "`",
				},
				Help: []string{"lend the place as what it is, to a parameter or a variable of type `" + c.typeName(from) + "`"},
			}
			if c.givesAway(x) {
				// Only a place that may be left without a value: not a parameter that
				// the caller lent, an element or a window.
				d.Help[0] += "; or move the value into a variable of type `" + c.typeName(to) + "` with the conversion, and lend that variable"
			}
			if made {
				// A value that the expression made: it has no place of its own to lend
				// as what it is, and a variable takes it over as what it becomes.
				why = "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. The value that `" + c.text(arg) + "` gives dies as " + c.a(from) + " when the statement ends, so the method would run for whatever was put in its place through a borrow as `" + c.typeName(to) + "`: a value that was never made as " + c.a(with)
				d.Primary.Text = "`" + c.text(arg) + "` gives " + c.a(from) + ", and the conversion is that same value under another type"
				d.Notes = []string{"a value of a move type has one owner, so `" + c.text(node) + "` is no copy: it is the value that `" + c.text(arg) + "` gives, seen as " + c.a(to) + ", and whatever is done through the borrow is done to that value"}
				d.Help = []string{"move the value into a variable of type `" + c.typeName(to) + "` with the conversion, and lend that variable: there the value is " + c.a(to) + ", and dies as one"}
				switch {
				case node != c.strip(operand):
					// A conversion inside another: the words above say what to do.
				case c.tree.Node(c.strip(whole)).Kind == syntax.NodeUnary:
					name := c.spare("lent", "given")
					d.Help = []string{"move the value into a variable of type `" + c.typeName(to) + "` with the conversion, and lend that variable: `" + name + " := " + c.text(node) + "`, then `&" + name + "`; there the value is " + c.a(to) + ", and dies as one"}
				default:
					// The receiver of a method that changes it.
					name := c.spare("made", "given")
					d.Help = []string{"move the value into a variable of type `" + c.typeName(to) + "` with the conversion, and call the method on that variable: `" + name + " := " + c.text(node) + "`; there the value is " + c.a(to) + ", and dies as one"}
				}
			}
			if stand != "" {
				// A type parameter that may stand for the type, or for one that holds it.
				why = stand + ". " + why
			}
			d.Notes = append(d.Notes, why)
			c.report(d)
			return true
		}
		node = arg
	}
}

// wholeMade reports whether what the conversions of an operand show is a whole value
// that the expression made: the result of a call or of an operator, a literal, a
// function that is named, with its type arguments or without, a method that is used as
// a value, what an `or` gives, and what a conversion builds where it is no other name
// for the value it is given, as `[]byte(s)` builds a slice. The lowering holds such a
// value in a temporary of its own. Everything else is reached in a value that stands
// somewhere, and is no whole value of its own: a field, an element, what a pointer
// owns, a window, what an assertion reaches.
//
// It is asked only of an operand that is no place of the program (see
// lendsUnderOther), so a name alone is a function or a constant here, and never a
// variable: for a variable the answer would be wrong.
func (c *checker) wholeMade(operand int32) bool {
	T := &c.info.Types
	node := c.strip(operand)
	for {
		n := c.tree.Node(node)
		if n.Kind != syntax.NodeCall || c.info.Calls[node].Kind != CallConversion || c.tree.ListLen(n.B) != 1 {
			break
		}
		arg := c.strip(c.tree.ListAt(n.B, 0))
		from, to := c.info.TypeOf[arg], c.info.TypeOf[node]
		if from == types.Invalid || to == types.Invalid || T.IsCopy(from) || !T.Relabels(from, to) {
			return true // a value of its own, whatever it was built from
		}
		node = arg
	}
	switch n := c.tree.Node(node); n.Kind {
	case syntax.NodeCall, syntax.NodeCompositeLit, syntax.NodeFuncLit, syntax.NodeIdent, syntax.NodeInstance, syntax.NodeBinary, syntax.NodeOr:
		return true
	case syntax.NodeIndex:
		// A function with one type argument is written as an element is.
		return c.info.Inst[node] != 0
	case syntax.NodeSelector:
		// A function of another package or a method, and not a field.
		return c.info.Sel[node] == 0 || c.info.Selections[c.info.Sel[node]].Kind != types.FieldSel
	}
	return false
}

// cleanedAs returns the type with a cleanup method that t is, or the first such type
// that a type parameter t may stand for; otherwise the invalid type.
func (c *checker) cleanedAs(t types.Type) types.Type {
	T := &c.info.Types
	if T.HasCleanup(t) {
		return t
	}
	if T.Under(t) == types.KindParam {
		set, _ := T.StandsFor(t)
		for _, each := range set {
			if T.HasCleanup(each) {
				return each
			}
		}
	}
	return types.Invalid
}

// cleanupSide is a type with a cleanup method that keeps two types apart where a value
// of the one is seen as the other (see cleanupsBetween).
type cleanupSide struct {
	with   types.Type // the type with the cleanup method
	onFrom bool       // whether it is on the side of the value that is seen as the other
	param  types.Type // the type parameter of that side it was found through, or the invalid type
	member types.Type // the type of that parameter's set which is the type or holds it
}

// cleanupsBetween returns the types with a cleanup method that keep from and to apart,
// where a value of from is seen as one of to (see types.Table.Relabels): from or to
// itself, and what two optionals hold at every depth at which they are two types, on
// either side. A type with a cleanup method does not hide what it holds: for
// `type OCk (func() int)?` with one and a `fns.Closer?`, both `OCk` and `fns.Closer`
// are returned. A type parameter is looked at as every type it may stand for, in turn,
// so that `F Ck? | Gate?` is kept apart from a `(func() int)?` by the `Ck` that one of
// its types holds.
//
// The walk has no bound on its depth, since a type is finite; a pair of types that it
// meets again, as two type parameters that name each other do, adds nothing new.
func (c *checker) cleanupsBetween(from types.Type, to types.Type) []cleanupSide {
	found := []cleanupSide{}
	none := [2]types.Type{types.Invalid, types.Invalid}
	c.cleanupsAt(from, to, none, none, map[[2]types.Type]bool{}, &found)
	return found
}

// cleanupsAt is cleanupsBetween for a and b, which are from and to or what they hold.
// params holds, for each side, the type parameter that the walk went through first on
// that side, or the invalid type, and members the type of its set that was taken.
func (c *checker) cleanupsAt(a types.Type, b types.Type, params [2]types.Type, members [2]types.Type, seen map[[2]types.Type]bool, found *[]cleanupSide) {
	T := &c.info.Types
	pair := [2]types.Type{a, b}
	if a == b || a == types.Invalid || b == types.Invalid || seen[pair] {
		return
	}
	seen[pair] = true
	for i, side := range pair {
		if T.Under(side) != types.KindParam {
			continue
		}
		set, _ := T.StandsFor(side)
		for _, each := range set {
			p, m := params, members
			if p[i] == types.Invalid {
				p[i], m[i] = side, each
			}
			if i == 0 {
				c.cleanupsAt(each, b, p, m, seen, found)
			} else {
				c.cleanupsAt(a, each, p, m, seen, found)
			}
		}
		return
	}
	if T.HasCleanup(a) {
		*found = append(*found, cleanupSide{with: a, onFrom: true, param: params[0], member: members[0]})
	}
	if T.HasCleanup(b) {
		*found = append(*found, cleanupSide{with: b, onFrom: false, param: params[1], member: members[1]})
	}
	ua, ub := T.Underlying(a), T.Underlying(b)
	if T.Kind(ua) == types.KindOptional && T.Kind(ub) == types.KindOptional {
		c.cleanupsAt(T.Elem(ua), T.Elem(ub), params, members, seen, found)
	}
}

// standsNote says, of a type with a cleanup method that was found through a type
// parameter, that the parameter may stand for it, or for a type that holds it; it is
// empty where no type parameter was gone through.
func (c *checker) standsNote(s cleanupSide) string {
	if s.param == types.Invalid {
		return ""
	}
	note := "`" + c.typeName(s.param) + "` may stand for `" + c.typeName(s.member) + "`"
	if s.member != s.with {
		note += ", which holds a `" + c.typeName(s.with) + "`"
	}
	return note + ", and the function is checked once, for every type its type parameters may stand for"
}

// copyReceiver returns the receiver of a method when the method gets a copy of the
// caller's value: a receiver of a copy type, in the default mode, with a name.
func (c *checker) copyReceiver(fi int32) int32 {
	f := c.info.Funcs[fi]
	if f.Recv == 0 {
		return 0
	}
	o := c.info.Objects[f.Recv]
	if o.Mode != types.ModeDefault || o.Type == types.Invalid || o.Name == "_" || o.Name == "" || !c.info.Types.IsCopy(o.Type) {
		return 0
	}
	return f.Recv
}

// ofCopy reports whether a variable is the copy that the method being checked has of its
// receiver, or a borrow of a place in that copy.
func (c *checker) ofCopy(obj int32) bool {
	if c.copyRecv == 0 {
		return false
	}
	for obj != 0 && obj != c.copyRecv {
		if !c.info.Objects[obj].Borrow {
			return false
		}
		obj = c.info.Objects[obj].Source
	}
	return obj != 0
}

// receiverWritten records a write to the copy a method has of its receiver. call is the
// call that the place is lent to for writing, or 0.
func (c *checker) receiverWritten(node int32, call int32) {
	if c.recvWrite != 0 {
		if c.recvCall == 0 && call != 0 {
			// The call may read what was written before it, so it is the call that is reported.
			c.recvWrite, c.recvCall = node, call
		}
		return
	}
	c.recvWrite, c.recvCall, c.recvFrom = node, call, c.stmtEnd
	switch {
	case c.fn >= 0 && c.info.Funcs[c.fn].Lit:
		// A function literal may run before a read that stands above it.
		c.recvFrom = 0
	case c.loopFrom != 0:
		// A loop runs its condition again, and what its body holds above the write.
		c.recvFrom = c.loopFrom
	}
}

// receiverLentTo records a call whose results nobody uses as a write to the copy a method has
// of its receiver, where that is all it is lent for writing. What a call is given besides that
// leads out of the method, as a function value or a second place does, may be what the call is
// made for: then it reads the copy. So may a function that only the running program knows.
func (c *checker) receiverLentTo(call int32) {
	if c.copyRecv == 0 {
		return
	}
	T := &c.info.Types
	n := c.tree.Node(call)
	places := []int32{}
	switch c.info.Calls[call].Kind {
	case CallFunc, CallBuiltin:
	case CallMethod:
		on := c.tree.Node(c.strip(n.A)).A
		if f := c.info.Funcs[c.info.Calls[call].Func]; f.Recv != 0 && c.info.Objects[f.Recv].Mode == types.ModeInout {
			places = append(places, on)
		} else if T.LeadsOut(c.info.TypeOf[c.strip(on)]) {
			return
		}
	default:
		return
	}
	for i := 0; i < c.tree.ListLen(n.B); i++ {
		arg := c.tree.ListAt(n.B, i)
		if c.isBorrow(arg) {
			places = append(places, c.operandOf(arg))
		} else if T.LeadsOut(c.info.TypeOf[c.strip(arg)]) {
			return
		}
	}
	for _, place := range places {
		if !c.ofCopy(c.rootOf(place)) || T.LeadsOut(c.info.TypeOf[c.strip(place)]) {
			return
		}
	}
	for _, place := range places {
		c.spareRead(place)
		c.receiverWritten(place, call)
	}
}

// spareRead takes the name that a place begins with from those that are read: the place is
// named to be written.
func (c *checker) spareRead(place int32) {
	for {
		place = c.placeIn(place)
		switch n := c.tree.Node(place); {
		case n.Kind == syntax.NodeIdent:
			c.recvSpared = append(c.recvSpared, place)
			return
		case n.Kind == syntax.NodeSelector, n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSlice, n.Kind == syntax.NodeUnary:
			place = n.A
		default:
			return
		}
	}
}

// copyChanged reports Go's value receiver mistake at the end of a method: it writes to
// its own copy of the receiver and never reads what it wrote, so the method changes
// nothing.
func (c *checker) copyChanged(fi int32) {
	if c.copyRecv == 0 || c.recvWrite == 0 || c.recvKept {
		return
	}
	for _, node := range c.recvReads {
		if c.span(node).Start >= c.recvFrom && !oneOf(c.recvSpared, node) {
			return
		}
	}
	f := c.info.Funcs[fi]
	o := c.info.Objects[f.Recv]
	recv := c.tree.Node(c.tree.Node(f.Decl).D)
	d := diag.Diagnostic{
		Code:    diag.CopyChanged,
		Message: "method `" + f.Name + "` changes its own copy of the receiver `" + o.Name + "`, and nothing else",
		Primary: diag.Label{Span: c.span(c.recvWrite), Text: "this changes the copy, which is gone when the method returns"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode: the method gets a copy of the caller's `" + c.typeName(o.Type) + "`"}},
		Notes:   []string{"a receiver of a copy type in the default mode is a copy that belongs to the method; the value the method was called on stays as it was, and nothing reads the copy after it is changed"},
		Fixes:   []diag.Fix{{Span: c.span(recv.B), Replacement: "inout " + c.tree.Text(recv.B), Text: "to change the caller's value, declare the receiver `inout`", Choice: true}},
	}
	if c.recvCall != 0 {
		// The call may do more than change the copy.
		d.Message = "method `" + f.Name + "` lends its own copy of the receiver `" + o.Name + "` for writing, and what is written is lost"
		d.Primary.Text = "`" + c.text(c.tree.Node(c.recvCall).A) + "` may change this, which is part of the copy and gone when the method returns"
		if place := c.strip(c.recvWrite); c.tree.Node(place).Kind == syntax.NodeIdent && c.info.Ref[place] == c.copyRecv {
			d.Primary.Text = "`" + c.text(c.tree.Node(c.recvCall).A) + "` may change this, which is the copy and gone when the method returns"
		}
		d.Notes = []string{"a receiver of a copy type in the default mode is a copy that belongs to the method, and the value the method was called on stays as it was"}
		d.Help = []string{"if only a copy is meant to change, say so with a variable of its own: `own := " + o.Name + "`"}
	}
	c.report(d)
}

// typeUse is a type that a declaration names: in the signature or the body of a
// function, or in the value of a package variable.
type typeUse struct {
	from int32
	typ  types.Type
}

// names records that the declaration being checked names a type, for the order of
// initialization: see throughCleanups.
func (c *checker) names(t types.Type) {
	if c.depends == 0 || t == types.Invalid {
		return
	}
	for _, have := range c.typeUses {
		if have.from == c.depends && have.typ == t {
			return
		}
	}
	c.typeUses = append(c.typeUses, typeUse{from: c.depends, typ: t})
}

// cleaned adds to found the types with a cleanup method that a value of the type t
// holds, itself included: the methods that run when such a value dies. What an
// interface value holds is not known from its type; the declaration that stored it
// names the type it stored. A raw pointer holds nothing, and what a room holds is never
// freed by itself; a type declared over either may have a cleanup method of its own. With
// inCells unset what a cell holds is left out.
func (c *checker) cleaned(t types.Type, inCells bool, seen map[types.Type]bool, found []types.Type) []types.Type {
	T := &c.info.Types
	if t == types.Invalid || seen[t] {
		return found
	}
	seen[t] = true
	if T.HasCleanup(t) {
		found = append(found, t)
	}
	if T.IsRaw(t) || T.IsRoom(t) || !inCells && T.IsCell(t) {
		return found
	}
	u := T.Underlying(t)
	switch T.Kind(u) {
	case types.KindSlice, types.KindArray, types.KindOptional, types.KindPointer, types.KindShared, types.KindChan:
		found = c.cleaned(T.Elem(u), inCells, seen, found)
	case types.KindMap:
		found = c.cleaned(T.Key(u), inCells, seen, found)
		found = c.cleaned(T.Elem(u), inCells, seen, found)
	case types.KindResult:
		found = c.cleaned(T.Elem(u), inCells, seen, found)
		found = c.cleaned(T.Err(u), inCells, seen, found)
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			found = c.cleaned(T.Field(u, i).Type, inCells, seen, found)
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			found = c.cleaned(T.At(u, i), inCells, seen, found)
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			found = c.cleaned(T.Member(u, i), inCells, seen, found)
		}
	}
	return found
}

// neverCleaned reports a package variable of a type whose values are to be cleaned up (ruling of
// 2026-12-12): no package variable is ever freed. What a cell holds may be taken out while the
// program runs, so it is not asked for. value is what the variable is declared with, or 0: a
// variable of an interface type does not say in its type what it holds.
func (c *checker) neverCleaned(obj int32, value int32) bool {
	o := c.info.Objects[obj]
	if o.Name == "_" {
		return false // what is given to the blank name is cleaned up at once
	}
	found := c.cleaned(o.Type, false, map[types.Type]bool{}, []types.Type{})
	at := c.span(o.Ident)
	if T := &c.info.Types; len(found) == 0 && value != 0 && (T.Under(o.Type) == types.KindInterface || T.Kind(T.Underlying(o.Type)) == types.KindOptional && T.Under(T.Elem(T.Underlying(o.Type))) == types.KindInterface) {
		held := c.strip(value)
		for c.tree.Node(held).Kind == syntax.NodeCall && c.info.Calls[held].Kind == CallConversion && c.tree.ListLen(c.tree.Node(held).B) == 1 {
			held = c.strip(c.tree.ListAt(c.tree.Node(held).B, 0))
		}
		found = c.cleaned(c.info.TypeOf[held], false, map[types.Type]bool{}, []types.Type{})
		at = c.span(held)
	}
	if len(found) == 0 {
		return false
	}
	with := c.typeName(found[0])
	what := "it is a `" + with + "`"
	if o.Type != found[0] {
		what = "it holds a `" + with + "`"
	}
	d := diag.Diagnostic{
		Code:    diag.NeverCleanedUp,
		Message: "the package variable `" + o.Name + "` would never be cleaned up: " + what + ", which has a cleanup method",
		Primary: diag.Label{Span: at, Text: "a package variable is never freed, so the cleanup method would never run"},
		Help:    []string{"keep the value in a variable of `main`, and lend it to the functions that use it: it is then cleaned up when `main` returns"},
	}
	if sel := c.info.Types.Lookup(found[0], types.Cleanup); sel.Kind == types.MethodSel {
		if decl := c.info.Funcs[sel.Method.Func].Decl; decl != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the cleanup method of `" + with + "` is declared here"}}
		}
	}
	c.report(d)
	return true
}

// throughCleanups gives every declaration the cleanup methods that may run in it. No
// program names a cleanup method: the compiler calls it where the owner of a value
// dies. A value is made where its type is named, in a literal, a declaration or a
// conversion, and it reaches the place where it dies through calls and package
// variables, which the order of initialization follows already. So a declaration that
// names a type is taken to run the cleanup method of every type a value of it holds:
// whatever such a method reads must have its value before the declaration runs.
func (c *checker) throughCleanups() {
	T := &c.info.Types
	for _, use := range c.typeUses {
		for _, t := range c.cleaned(use.typ, true, map[types.Type]bool{}, []types.Type{}) {
			sel := T.Lookup(t, types.Cleanup)
			if sel.Kind != types.MethodSel {
				continue
			}
			obj := c.info.Funcs[sel.Method.Func].Object
			known := false
			for _, have := range c.uses[use.from] {
				known = known || have == obj
			}
			if known || obj == use.from {
				continue
			}
			list := c.uses[use.from]
			list = append(list, obj)
			c.uses[use.from] = list
			c.cleanupUse[edge{from: use.from, to: obj}] = t
		}
	}
}

// keptBy returns the package that alone converts between two types: the one that
// declares the type with a cleanup method, when the conversion is written in another.
// The second result is that type.
func (c *checker) keptBy(from types.Type, to types.Type) (int32, types.Type) {
	pkg, kept, _ := c.keptSide(from, to)
	return pkg, kept
}

// keptSide is keptBy, and tells too whether the type with the cleanup method is on the
// side of to, so that the conversion makes a value of it.
func (c *checker) keptSide(from types.Type, to types.Type) (int32, types.Type, bool) {
	T := &c.info.Types
	if from == to || T.OnlyType(from) == T.OnlyType(to) {
		return -1, types.Invalid, false // the value is of that type already
	}
	if pkg, kept := c.foreignType(to); pkg >= 0 {
		return pkg, kept, true
	}
	if from != types.Invalid && !T.IsUntyped(from) {
		if pkg, kept := c.foreignType(from); pkg >= 0 {
			return pkg, kept, false
		}
		if T.Relabels(from, to) {
			// Optionals whose values are seen under another type: the conversion
			// makes or takes apart a value of what they hold, also of what a type
			// that a type parameter may stand for holds.
			for _, s := range c.cleanupsBetween(from, to) {
				if pkg, _ := c.foreignType(s.with); pkg >= 0 {
					return pkg, s.with, !s.onFrom
				}
			}
		}
	}
	return -1, types.Invalid, false
}

// heldApart returns what two optionals hold where a conversion between them relabels
// their values (see types.Table.Relabels), at the depth where the two stop being the
// same type: for `Ck??` and `(func() int)??` the `Ck` and the `func() int`. Two optionals
// with names of their own that hold one type, `type A Ints?` and `type B Ints?`, are apart
// by those names. Otherwise it returns the two types themselves.
func (c *checker) heldApart(from types.Type, to types.Type) (types.Type, types.Type) {
	T := &c.info.Types
	if !T.Relabels(from, to) {
		return from, to
	}
	a, b := from, to
	for a != b {
		ua, ub := T.Underlying(a), T.Underlying(b)
		if T.Kind(ua) != types.KindOptional || T.Kind(ub) != types.KindOptional || T.HasCleanup(a) || T.HasCleanup(b) || ua == ub && T.IsDefined(a) && T.IsDefined(b) {
			break
		}
		a, b = T.Elem(ua), T.Elem(ub)
	}
	return a, b
}

// foreignType returns the package that declares a type with a cleanup method, when that is
// not the package being checked, and the type; or -1. For a type parameter it answers
// for the first such type that the parameter may stand for: what only the other
// package does with a value of the type, a function does not do through a parameter.
func (c *checker) foreignType(t types.Type) (int32, types.Type) {
	T := &c.info.Types
	if t == types.Invalid {
		return -1, types.Invalid
	}
	if T.Under(t) == types.KindParam {
		set, _ := T.StandsFor(t)
		for _, each := range set {
			if T.HasCleanup(each) && T.Package(each) >= 0 && T.Package(each) != c.at {
				return T.Package(each), each
			}
		}
		return -1, types.Invalid
	}
	if !T.HasCleanup(t) || T.Package(t) < 0 || T.Package(t) == c.at {
		return -1, types.Invalid
	}
	return T.Package(t), t
}

// notOurs says, in a message that would offer a conversion between two types, that only
// another package writes it, or that nobody does. It reports whether that is so.
func (c *checker) notOurs(d *diag.Diagnostic, from types.Type, to types.Type) bool {
	if found, told := c.toldByName(from, to); told {
		d.Notes = append(d.Notes, c.toldNote(found))
		d.Help = c.madeInstead(found, from, to, 0)
		return true
	}
	pkg, kept := c.keptBy(from, to)
	if pkg < 0 {
		return false
	}
	path := c.info.Packages[pkg].Path
	d.Notes = append(d.Notes, "a conversion between the two is written only in package `"+path+"`, which declares `"+c.typeName(kept)+"`: a type with a cleanup method has one place where its values are made and taken apart")
	d.Help = []string{"use what package `" + path + "` exports to go from one to the other"}
	return true
}

// conversionElsewhere reports a conversion from or to a type with a cleanup method that
// is written outside the package that declares the type (ruling of 2026-12-13): the
// type has one place where its values are made and taken apart.
func (c *checker) conversionElsewhere(node int32, from types.Type, to types.Type) bool {
	T := &c.info.Types
	pkg, with, makes := c.keptSide(from, to)
	if pkg < 0 {
		return false
	}
	path := c.info.Packages[pkg].Path
	n := c.tree.Node(node)
	arg := c.tree.ListAt(n.B, 0)
	given := c.a(from)
	if T.IsUntyped(from) {
		given = "a constant"
	}
	d := diag.Diagnostic{
		Code:    diag.ConversionElsewhere,
		Message: "`" + c.text(node) + "` makes " + c.a(with) + " out of " + given + ", which only package `" + path + "` does",
		Primary: diag.Label{Span: n.Span, Text: "a conversion to `" + c.typeName(with) + "`, written outside the package that declares the type"},
		Notes:   []string{"`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. The method counts on what its package put in the value, so the package that declares the type is the one place where a value of it is made out of something else"},
		Help:    []string{"use what package `" + path + "` exports to make " + c.a(with)},
	}
	// A type parameter that may stand for the type, or for an optional that holds it.
	stand := ""
	if _, kept := c.foreignType(to); makes && kept == with && with != to {
		stand = c.standsNote(cleanupSide{with: with, param: to, member: with})
	} else if _, kept := c.foreignType(from); !makes && kept == with && with != from {
		stand = c.standsNote(cleanupSide{with: with, param: from, member: with})
	} else {
		for _, s := range c.cleanupsBetween(from, to) {
			if s.with == with && s.onFrom != makes && stand == "" {
				stand = c.standsNote(s)
			}
		}
	}
	if makes && with != to && stand == "" {
		// Optionals of two types: the conversion makes a value of what they hold.
		d.Message = "`" + c.text(node) + "` makes " + c.a(to) + " out of " + given + ", which only package `" + path + "` does"
	}
	if makes && stand != "" {
		d.Notes = append(d.Notes, stand)
		d.Help = []string{"use what package `" + path + "` exports to make " + c.a(with) + ", outside this function"}
	}
	if !makes {
		// The type is named as the conversion writes it: `[]byte`, not `[]uint8`.
		written := c.text(c.strip(n.A))
		d.Message = "`" + c.text(node) + "` turns " + c.a(with) + " into `" + written + "`, which only package `" + path + "` does"
		if with != from && T.Under(from) != types.KindParam {
			// Optionals of two types: what the one holds is taken apart.
			d.Message = "`" + c.text(node) + "` turns " + c.a(from) + " into `" + written + "`, which only package `" + path + "` does"
		}
		d.Primary.Text = "a conversion from `" + c.typeName(with) + "`, written outside the package that declares the type"
		d.Notes = []string{"`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. A value that is turned into `" + written + "` dies as that, and the method never runs for it; so the package that declares the type is the one place where a value of it is taken apart"}
		if stand != "" {
			d.Notes = append(d.Notes, stand)
		}
		d.Help = []string{"use what package `" + path + "` exports to get at what `" + c.text(arg) + "` holds"}
	} else if with == to && T.Under(to) == types.KindStruct {
		d.Help = append(d.Help, "where the type exports its fields, a literal builds a value from them: `"+c.typeName(to)+"{...}`")
	}
	if sel := T.Lookup(with, types.Cleanup); sel.Kind == types.MethodSel {
		if decl := c.info.Funcs[sel.Method.Func].Decl; decl != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the cleanup method of `" + c.typeName(with) + "` is declared here, in package `" + path + "`"}}
		}
	}
	c.report(d)
	return true
}

// elsewhere returns the package that declares a type with a cleanup method, when that
// is not the package being checked, and -1 otherwise.
func (c *checker) elsewhere(t types.Type) int32 {
	pkg, _ := c.foreignType(t)
	return pkg
}

// madeElsewhere reports a value of a type with a cleanup method that is made outside
// the package that declares the type, by something other than a conversion.
func (c *checker) madeElsewhere(node int32, t types.Type, pkg int32, message string, label string) {
	path := c.info.Packages[pkg].Path
	stands := []string{}
	if _, kept := c.foreignType(t); kept != types.Invalid && kept != t {
		// A type parameter: the type with the cleanup method is one it may stand for.
		stands = []string{"`" + c.typeName(t) + "` may stand for `" + c.typeName(kept) + "`, and the function is checked once, for every type it may stand for"}
		t = kept
	}
	d := diag.Diagnostic{
		Code:    diag.ConversionElsewhere,
		Message: message + ", which only package `" + path + "` does",
		Primary: diag.Label{Span: c.span(node), Text: label + ", written outside the package that declares the type"},
		Notes:   []string{"`" + c.typeName(t) + "` has a cleanup method, which runs once for every value of the type, where the value dies. The method counts on what its package put in the value, so the package that declares the type is the one place where a value of it is made out of something else"},
		Help:    []string{"use what package `" + path + "` exports to make " + c.a(t)},
	}
	for _, note := range d.Notes {
		stands = append(stands, note)
	}
	d.Notes = stands
	if sel := c.info.Types.Lookup(t, types.Cleanup); sel.Kind == types.MethodSel {
		if decl := c.info.Funcs[sel.Method.Func].Decl; decl != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the cleanup method of `" + c.typeName(t) + "` is declared here, in package `" + path + "`"}}
		}
	}
	c.report(d)
}

// constantElsewhere reports an untyped constant that would be given a type with a
// cleanup method outside the package that declares the type (ruling of 2026-12-13):
// `var f files.Fd = 5`. A constant that is compared with a value of the type is not
// concerned.
func (c *checker) constantElsewhere(node int32, t types.Type) bool {
	pkg := c.elsewhere(t)
	if pkg < 0 {
		return false
	}
	if c.info.ValueOf[node].Kind == constant.Unknown {
		// A shift of a constant by a count that is not one, as `1 << n`: it is
		// computed when the program runs, in the type it is used as.
		return c.computedElsewhere(node, t)
	}
	c.madeElsewhere(node, t, pkg, "`"+c.text(node)+"` is a constant that would become "+c.a(t), "a constant used as a `"+c.typeName(t)+"`")
	return true
}

// computedElsewhere reports an operator that would yield a value of a type with a
// cleanup method outside the package that declares the type (ruling of 2026-12-13):
// `f + 1`, `f + g`, `-f`. Comparisons stay.
func (c *checker) computedElsewhere(node int32, t types.Type) bool {
	pkg := c.elsewhere(t)
	if pkg < 0 {
		return false
	}
	c.madeElsewhere(node, t, pkg, "`"+c.text(node)+"` computes "+c.a(t), "an operator that yields a `"+c.typeName(t)+"`")
	return true
}

// countsCleanup reports a loop that counts over a number of a type with a cleanup
// method: its variable would hold a value of the type that nothing made, one for
// each turn. over is the number and v the variable of the loop.
func (c *checker) countsCleanup(over int32, v int32, t types.Type) {
	if pkg := c.elsewhere(t); pkg >= 0 {
		c.madeElsewhere(over, t, pkg, "a loop over `"+c.text(over)+"` makes "+c.a(t)+" for each of its turns", "the variable `"+c.text(v)+"` would count in `"+c.typeName(t)+"` values")
		return
	}
	T := &c.info.Types
	d := diag.Diagnostic{
		Code:    diag.InvalidRange,
		Message: "a loop over `" + c.text(over) + "` would make " + c.a(t) + " for each of its turns, and `" + c.typeName(t) + "` has a cleanup method",
		Primary: diag.Label{Span: c.span(over), Text: "`" + c.text(v) + "` would count from 0 in `" + c.typeName(t) + "` values"},
		Notes:   []string{"`for i := range n` counts `i` from 0 to `n-1`, and `i` has the type of `n`. A cleanup method runs once for every value of its type and only ever sees a value that the program made, so the loop does not make them by counting"},
	}
	if under := T.Underlying(t); T.IsDefined(t) && under != t {
		start := c.span(over)
		d.Fixes = []diag.Fix{{Span: start, Replacement: c.typeName(under) + "(" + c.text(over) + ")", Text: "count over the number that `" + c.text(over) + "` holds"}}
	}
	c.report(d)
}

// unsaid reports whether a value of type v, stored where the target type is needed,
// would go between a type with a cleanup method and another type with no conversion
// written: the two have the same form, and one of them has no name, also as what two
// optionals hold, one optional deep, where the form is a function type, as a declared
// function type and the unnamed one meet there (see types.Table.AssignableTo); or v is
// a function type that would stand for target but for the cleanup method (see
// cleanupStep).
func (c *checker) unsaid(v types.Type, target types.Type) bool {
	T := &c.info.Types
	if v == target || v == types.Invalid || target == types.Invalid || T.IsUntyped(v) {
		return false
	}
	if with, _ := c.cleanupStep(v, target); with != types.Invalid {
		return true
	}
	if a, _ := c.heldUnsaid(v, target); a != types.Invalid {
		return true
	}
	return T.Underlying(v) == T.Underlying(target) && (T.HasCleanup(v) || T.HasCleanup(target)) && (!T.IsDefined(v) || !T.IsDefined(target))
}

// heldUnsaid returns the function types that two optionals hold, one optional deep,
// where the one has a cleanup method and the other is the unnamed type it is declared
// as: with no cleanup method, the two optionals would be assignable to each other. The
// type with the method comes first. Otherwise it returns the invalid types.
func (c *checker) heldUnsaid(v types.Type, target types.Type) (types.Type, types.Type) {
	T := &c.info.Types
	a, b := T.Underlying(v), T.Underlying(target)
	if T.HasCleanup(v) || T.HasCleanup(target) || T.Kind(a) != types.KindOptional || T.Kind(b) != types.KindOptional {
		return types.Invalid, types.Invalid
	}
	ea, eb := T.Elem(a), T.Elem(b)
	if ea == eb || T.IsParam(ea) || T.IsParam(eb) || T.IsDefined(ea) && T.IsDefined(eb) || T.Kind(T.Underlying(ea)) != types.KindFunc || T.Underlying(ea) != T.Underlying(eb) {
		return types.Invalid, types.Invalid
	}
	switch {
	case T.HasCleanup(ea):
		return ea, eb
	case T.HasCleanup(eb):
		return eb, ea
	}
	return types.Invalid, types.Invalid
}

// stepped returns the two function types between which a value of type v takes the
// step to target that Widens allows: v and target themselves, or what the two hold,
// one optional deep.
func (c *checker) stepped(v types.Type, target types.Type) (types.Type, types.Type) {
	T := &c.info.Types
	if a, b := T.Underlying(v), T.Underlying(target); T.Kind(a) == types.KindOptional && T.Kind(b) == types.KindOptional {
		return T.Elem(a), T.Elem(b)
	}
	return v, target
}

// namedApart reports whether a function of type v would stand for one of type target
// but for their names: the two are, or hold one optional deep, two types with names
// of their own, and a value goes from one such type to another only where a
// conversion says so.
func (c *checker) namedApart(v types.Type, target types.Type) bool {
	T := &c.info.Types
	a, b := c.stepped(v, target)
	return T.Widens(v, target) && (T.IsDefined(v) && T.IsDefined(target) || T.IsDefined(a) && T.IsDefined(b))
}

// cleanupStep returns the type with a cleanup method that keeps a function of type v
// from the step to target that Widens allows, and the other type of the two, or the
// invalid types when nothing does. A type with a cleanup method is told apart from
// every other type (ruling of 2026-12-20): a function value goes into it or out of it
// only where a conversion says so, also where its own type could stand for the other.
// The two types may be the optionals, or what they hold.
func (c *checker) cleanupStep(v types.Type, target types.Type) (types.Type, types.Type) {
	T := &c.info.Types
	if !T.Widens(v, target) || c.namedApart(v, target) {
		return types.Invalid, types.Invalid
	}
	a, b := c.stepped(v, target)
	switch {
	case T.HasCleanup(target):
		return target, v
	case T.HasCleanup(v):
		return v, target
	case T.HasCleanup(b):
		return b, a
	case T.HasCleanup(a):
		return a, b
	}
	return types.Invalid, types.Invalid
}

// stepAlone reports whether a function of type v takes the step to target that Widens
// allows with no conversion written: neither two names nor a cleanup method keep it
// from that step.
func (c *checker) stepAlone(v types.Type, target types.Type) bool {
	with, _ := c.cleanupStep(v, target)
	return c.info.Types.Widens(v, target) && !c.namedApart(v, target) && with == types.Invalid
}

// wrappedUnsaid returns the type that an optional target holds, at some depth, where a
// value of type v would be wrapped into the optional but for a cleanup method that
// keeps the two apart (see unsaid): `Cl` for a `func() int` given where a `Cl??` is
// asked for. Otherwise it returns the invalid type.
func (c *checker) wrappedUnsaid(v types.Type, target types.Type) types.Type {
	T := &c.info.Types
	if v == types.Invalid || target == types.Invalid || T.IsUntyped(v) {
		return types.Invalid
	}
	t := target
	for depth := 0; depth < 64 && T.Under(t) == types.KindOptional; depth++ {
		t = T.Elem(T.Underlying(t))
		if c.unsaid(v, t) {
			return t
		}
	}
	return types.Invalid
}

// cleanupUnsaid reports such a value (ruling of 2026-12-13). lead is the first half of
// the message, which says what the value is. The conversion is offered as a fix where
// the value is one expression of the program, which a call that returns several values
// is not.
func (c *checker) cleanupUnsaid(node int32, lead string, v types.Type, target types.Type, context string, decl int32) {
	c.cleanupUnsaidIn(node, lead, v, target, target, context, decl, true, false)
}

// cleanupUnsaidIn is cleanupUnsaid for a value that would be wrapped into an optional
// of asked, which holds target at some depth (see wrappedUnsaid); asked is target where
// nothing is wrapped. The fix converts the value to target, and the place that asks for
// it is then given it as it is given any value of its type: it takes the value over, but
// for a parameter that is lent it. So gives says whether the value can be given to it
// where it is, as the caller knows it: a value of a copy type is copied, and a window or
// a borrow gives nothing away. Where it cannot, the conversion is named and no fix is
// offered, since the converted value would be refused. moved says that the value stands in a place that is left without
// it: the label of the fix says so.
func (c *checker) cleanupUnsaidIn(node int32, lead string, v types.Type, target types.Type, asked types.Type, context string, decl int32, gives bool, moved bool) {
	T := &c.info.Types
	wrapped := asked != target
	// A parameter that has the word without having been written with it is named as
	// written, at the top and one optional deep: a function of the one type stands
	// for the other, and the cleanup method is what keeps the value out.
	if !wrapped {
		target = c.namedAsWritten(target, decl, v)
		asked = target
	} else if shown := c.namedAsWritten(asked, decl, v); shown != asked && T.Elem(asked) == target {
		asked, target = shown, T.Elem(shown)
	}
	with, other := v, target
	if T.HasCleanup(target) {
		with, other = target, v
	}
	held := false
	if a, b := c.heldUnsaid(v, target); a != types.Invalid {
		// Optionals of the two types: what they hold is told apart.
		with, other, held = a, b, true
	}
	note := "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. `" + c.typeName(other) + "` has the same form and no such method, so the two are told apart everywhere: a value goes from one to the other only where a conversion says so, and never by an assignment, an argument or a result alone"
	if held {
		note += ". So are optionals of the two, `" + c.typeName(v) + "` and `" + c.typeName(target) + "`"
	}
	if w, o := c.cleanupStep(v, target); w != types.Invalid {
		note = c.cleanupStepNote(w, o)
	}
	if wrapped {
		note += ". An optional is given a value of the type it holds, `" + c.typeName(target) + "`, and `" + c.typeName(v) + "` is not that type"
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: lead + ", but " + context + " is `" + c.typeName(asked) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "expected `" + c.typeName(asked) + "`, found `" + c.typeName(v) + "`"},
		Notes:   []string{note},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	if c.oneOfSeveral(node) {
		d.Help = []string{"store the values of the call in variables, and convert the one that is `" + c.typeName(v) + "`: `" + c.convName(target) + "(...)`"}
	} else if c.notOurs(&d, v, target) {
		// The conversion is another package's to write.
	} else if !gives {
		why := "`" + c.text(node) + "` cannot give its value away here"
		if c.isBorrow(node) {
			why = "`" + c.text(node) + "` lends a place, which gives no value away"
		}
		from := "a variable that is declared in this function and owns its value, a `sink` parameter or a value that is made for it"
		who, to := "an optional takes over the value it is given", "the optional"
		if !wrapped {
			who, to = context+" takes over the value it is given", "it"
		}
		d.Help = []string{who + ", and " + why + ". Give " + to + " a value that can be given away, as " + from + ", converted to `" + c.typeName(target) + "`: `" + c.convName(target) + "(...)`"}
	} else {
		label := "write the conversion"
		if wrapped && moved {
			label += ": the optional takes the value over, so `" + c.text(node) + "` is moved into it, and holds no value after that"
		}
		if wrapped && moved && c.loopedPast(node) {
			d.Help = []string{"an optional takes over the value it is given, so what is written here gives `" + c.text(node) + "` away, and the next turn of the loop would find nothing: give the optional a value that is made in the turn, converted to `" + c.typeName(target) + "`: `" + c.convName(target) + "(...)`"}
		} else {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.convName(target) + "(" + c.tree.Text(node) + ")", Text: label}}
		}
	}
	c.report(d)
}

// convName writes a type as a conversion to it is written: an unnamed type of a function, a
// pointer, a shared value or a channel takes parentheses there, as in `(func() int)(f)`.
func (c *checker) convName(t types.Type) string {
	T := &c.info.Types
	if !T.IsDefined(t) && (T.Kind(t) == types.KindFunc || T.Kind(t) == types.KindPointer || T.Kind(t) == types.KindShared || T.Kind(t) == types.KindChan) {
		return "(" + c.typeName(t) + ")"
	}
	e, depth := t, 0
	for ; depth < 64 && !T.IsDefined(e) && T.Kind(e) == types.KindOptional; depth++ {
		e = T.Elem(e)
	}
	if depth > 0 && T.IsDefined(e) && strings.Contains(c.typeName(e), "[") {
		// An optional of an instance, at any depth: `Gen[int]?(f)` would read as an
		// index, and `Gen[int]??(f)` as an error that is passed on.
		s := "(" + c.typeName(e) + ")?"
		for ; depth > 1; depth-- {
			s = "(" + s + ")?"
		}
		return s
	}
	return c.typeName(t)
}

// cleanupStepNote says why a function of the one type does not stand for one of the
// other with no conversion written, though it could but for a cleanup method: with is
// the type that has the method, and other the type without it.
func (c *checker) cleanupStepNote(with types.Type, other types.Type) string {
	return "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. `" + c.typeName(other) + "` has no such method, so the two are told apart everywhere: a value goes from one to the other only where a conversion says so, also where a function of the one type could otherwise stand for one of the other"
}

// receiverRenewed reports a cleanup method that gives its receiver a new value as a
// whole (ruling of 2026-12-13): an assignment, `++`, `--`, a compound assignment, or
// `swap`, `replace` and `take`. The value the receiver held would be cleaned up again
// where it is assigned over or handed out, which runs the method again and again; and
// the new value would never be cleaned up. Its fields may still be changed. place is
// the node that names what is written, and how says what writes it.
func (c *checker) receiverRenewed(place int32, how string) bool {
	o, f, ok := c.cleanupReceiver(place)
	if !ok {
		c.renewed(place, place, -1, renewAssign)
		return false
	}
	name := c.typeName(f.RecvType)
	d := diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "the cleanup method of `" + name + "` cannot give its receiver `" + o.Name + "` a new value",
		Primary: diag.Label{Span: c.span(place), Text: how},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value that is being cleaned up"}},
		Notes: []string{
			"the value that `" + o.Name + "` held would be cleaned up again where it is replaced, which runs this method again, with no end; and the new value would never be cleaned up",
		},
		Help: []string{
			"change the fields of `" + o.Name + "` one by one, which is allowed, or keep what is left to do in a value of another type",
		},
	}
	switch c.info.Types.Under(f.RecvType) {
	case types.KindStruct:
	case types.KindSlice, types.KindMap:
		// The old value may be taken over, as `b = append(b, 9)` takes it, and is
		// then not cleaned up again; the new one still never is.
		d.Notes = []string{"a cleanup method runs once for each value, where the value dies: a new value given to `" + o.Name + "` as a whole would never be cleaned up, and the value it replaces, unless something takes it over as `append` does, would be cleaned up again, which runs this method again, with no end"}
		d.Help = []string{"a cleanup method releases what its receiver stands for and leaves the value as it is; what is left to do with the elements belongs in a value of another type"}
	default:
		d.Help = []string{"a cleanup method releases what its receiver stands for and leaves the value as it is; to compute a new number or text, write it to a variable of its own"}
	}
	c.report(d)
	return true
}

// receiverPopped reports a cleanup method that takes elements out of its receiver with
// `pop`: the receiver keeps its length, as it keeps its value (see receiverRenewed).
// place is the node that names the slice.
func (c *checker) receiverPopped(place int32) bool {
	o, f, ok := c.cleanupReceiver(place)
	if !ok {
		c.renewed(place, place, -1, renewPop)
		return false
	}
	name := c.typeName(f.RecvType)
	c.report(diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "the cleanup method of `" + name + "` cannot take elements out of its receiver `" + o.Name + "`",
		Primary: diag.Label{Span: c.span(place), Text: "`pop` makes `" + o.Name + "` shorter by one"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value that is being cleaned up"}},
		Notes:   []string{c.poppedNote(o.Name)},
		Help: []string{
			"to do something with each element first, loop over them: `for i := range " + o.Name + " { ... " + o.Name + "[i] ... }`",
			"to take the elements out one by one, make `" + name + "` a struct with a field that holds the slice: a field of the receiver may be changed",
		},
	})
	return true
}

// poppedNote says why a cleanup method takes no element out of its receiver.
func (c *checker) poppedNote(name string) string {
	return "a cleanup method releases what its receiver stands for and leaves the value as it is: when the method returns, the elements that `" + name + "` holds are cleaned up one after the other"
}

// cleanupReceiver reports whether a place is, as a whole, the receiver of the cleanup
// method that is being checked, and returns it and the method.
func (c *checker) cleanupReceiver(place int32) (Object, Func, bool) {
	o, f, ok := c.methodReceiver(place)
	if !ok || f.Name != types.Cleanup {
		return Object{}, Func{}, false
	}
	return o, f, true
}

// methodReceiver reports whether a place is, as a whole, the receiver of a method, and
// returns it and the method.
func (c *checker) methodReceiver(place int32) (Object, Func, bool) {
	node := c.strip(place)
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return Object{}, Func{}, false
	}
	obj := c.info.Ref[node]
	if obj == 0 {
		return Object{}, Func{}, false
	}
	o := c.info.Objects[obj]
	if o.Kind != ObjVar || !o.Param || o.Func < 0 {
		return Object{}, Func{}, false
	}
	f := c.info.Funcs[o.Func]
	if !f.Method || f.Recv != obj {
		return Object{}, Func{}, false
	}
	return o, f, true
}

// How a method gives its receiver a new value, for the label that shows where.
const (
	renewAssign uint8 = iota // a statement assigns it, or gives it to `replace` or `swap`
	renewLend                // it is lent whole for writing
	renewBorrow              // a variable borrows it whole
	renewByCall              // a method that is called on it may give it one
	renewPop                 // `pop` takes an element out of it
)

// renewal is a way a method gives its receiver a new value: a statement of its own, or
// a call of another method on the receiver, which may do so in turn.
type renewal struct {
	fn   int32 // the method
	node int32 // the statement, the argument or the call
	call int32 // the method that is called on the receiver, or -1
	how  uint8 // one of the renew constants
}

// renewed records that the method whose receiver a place is gives it a new value at
// node, in the way how, or calls the method call on it, which may. The cleanup method
// reports its own statements where they are, and only its calls are recorded.
func (c *checker) renewed(place int32, node int32, call int32, how uint8) {
	o, f, ok := c.methodReceiver(place)
	if !ok || o.Mode != types.ModeInout || (f.Name == types.Cleanup && call < 0) {
		return
	}
	c.renewals = append(c.renewals, renewal{fn: o.Func, node: node, call: call, how: how})
}

// renewedHere is the label of the place where a method gives its receiver a new value.
func (c *checker) renewedHere(r renewal) string {
	name := "`" + c.info.Funcs[r.fn].Name + "`"
	switch r.how {
	case renewLend:
		return name + " lends its receiver whole for writing here"
	case renewBorrow:
		return name + " borrows its receiver whole here"
	case renewByCall:
		return name + " calls `" + c.info.Funcs[r.call].Name + "` on its receiver here"
	case renewPop:
		return name + " takes an element out of its receiver here"
	}
	return name + " gives its receiver a new value here"
}

// renewingCalls reports, when every function has been checked, a cleanup method that
// calls on its receiver a method which may give the receiver a new value: one that
// assigns it as a whole, gives it to `replace`, `swap` or `take`, lends it whole for
// writing, lets a variable borrow it whole, or calls such a method on it in turn
// (ruling of 2026-12-13). A method of a slice type that takes a window never does. The methods of
// a type are all declared in its package, so what each may do is a fixed point over
// that package.
func (c *checker) renewingCalls() {
	// first[fn] is the renewal that shows how the method fn gives its receiver a new
	// value, or -1.
	first := make([]int32, len(c.info.Funcs))
	for i := range first {
		first[i] = -1
	}
	for i, r := range c.renewals {
		if r.call < 0 && first[r.fn] < 0 {
			first[r.fn] = int32(i)
		}
	}
	for changed := true; changed; {
		changed = false
		for i, r := range c.renewals {
			if r.call >= 0 && first[r.fn] < 0 && first[r.call] >= 0 {
				first[r.fn] = int32(i)
				changed = true
			}
		}
	}
	for _, r := range c.renewals {
		f := c.info.Funcs[r.fn]
		if r.call < 0 || f.Name != types.Cleanup || first[r.call] < 0 {
			continue
		}
		c.from(r.node)
		o := c.info.Objects[f.Recv]
		called := c.info.Funcs[r.call].Name
		d := diag.Diagnostic{
			Code:    diag.BadCleanup,
			Message: "the cleanup method of `" + c.typeName(f.RecvType) + "` cannot call `" + called + "` on its receiver `" + o.Name + "`, since `" + called + "` may give it a new value",
			Primary: diag.Label{Span: c.span(r.node), Text: "`" + called + "` is lent `" + o.Name + "` whole for writing"},
			Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value that is being cleaned up"}},
			Notes: []string{
				"a method that gives its receiver a new value, called on the value that is being cleaned up, would have the value it held cleaned up again, which runs this method again, with no end",
			},
			Help: []string{"change the fields of `" + o.Name + "` here, or call a method that changes them one by one and leaves `" + o.Name + "` as a whole as it is"},
		}
		switch c.info.Types.Under(f.RecvType) {
		case types.KindStruct:
		case types.KindSlice:
			d.Help = []string{"change the elements of `" + o.Name + "` here, or call a method whose receiver is declared `inout` without `var`: it takes a window of the elements, and never gives `" + o.Name + "` a new value"}
		case types.KindMap:
			d.Help = []string{"change the entries of `" + o.Name + "` here, or call a method that changes them and leaves `" + o.Name + "` as a whole as it is"}
		default:
			d.Help = []string{"a cleanup method releases what its receiver stands for and leaves the value as it is: call a method that only reads `" + o.Name + "`"}
		}
		// Follow the calls to the statement that gives the new value.
		at, seen := first[r.call], 0
		for c.renewals[at].call >= 0 && seen < len(c.renewals) {
			d.Related = append(d.Related, diag.Label{Span: c.span(c.renewals[at].node), Text: c.renewedHere(c.renewals[at])})
			at = first[c.renewals[at].call]
			seen++
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(c.renewals[at].node), Text: c.renewedHere(c.renewals[at])})
		if c.renewals[at].how == renewPop {
			d.Message = "the cleanup method of `" + c.typeName(f.RecvType) + "` cannot call `" + called + "` on its receiver `" + o.Name + "`, since `" + called + "` takes elements out of it"
			d.Notes = []string{c.poppedNote(o.Name)}
		}
		c.report(d)
	}
}

// receiverLent reports, and returns true for, the receiver of a cleanup method that is
// lent whole for writing: the function that is lent it may give it a new value, which
// cleans the old one up again, with no end. So may the methods that a parameter of an
// interface type lists as `inout`, since each is lent the value whole. A slice
// parameter that is not declared `inout var` takes a window and never gives the
// variable a new value, and a field of the receiver may be lent.
func (c *checker) receiverLent(arg int32, t types.Type, context string, decl int32, param int32) bool {
	o, f, ok := c.methodReceiver(c.operandOf(arg))
	if !ok {
		return false
	}
	if param != 0 && !c.info.Objects[param].Whole && c.info.Types.Under(f.RecvType) == types.KindSlice {
		// A slice parameter that is not declared `inout var` takes a window: the
		// function writes elements, and never gives the variable a new value.
		return false
	}
	if f.Name != types.Cleanup {
		c.renewed(c.operandOf(arg), arg, -1, renewLend)
		return false
	}
	name := c.typeName(f.RecvType)
	d := diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "the cleanup method of `" + name + "` cannot lend its receiver `" + o.Name + "` whole for writing",
		Primary: diag.Label{Span: c.span(arg), Text: context + " may give `" + o.Name + "` a new value"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value that is being cleaned up"}},
		Notes: []string{
			"a function that is lent `" + o.Name + "` whole for writing may assign it, and the value it held would then be cleaned up again, which runs this method again, with no end",
		},
		Help: []string{"lend the function the fields it changes, one by one, as `&" + o.Name + ".field`"},
	}
	if decl != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: "declared `inout` here"})
	}
	switch {
	case c.info.Types.Under(t) == types.KindInterface:
		d.Notes = []string{"the methods that the interface lists as `inout` are lent `" + o.Name + "` whole for writing, and may assign it: the value it held would then be cleaned up again, which runs this method again, with no end"}
		d.Help = []string{"change the fields of `" + o.Name + "` here, and pass `" + o.Name + "` without `&` to a parameter that only reads"}
	case c.info.Types.Under(f.RecvType) == types.KindStruct:
	case c.info.Types.Under(f.RecvType) == types.KindSlice:
		d.Help = []string{"a function that only writes the elements needs no `var`: declare its parameter `inout`, and it takes a window; a function that only reads them takes `" + o.Name + "` without `&`"}
	default:
		d.Help = []string{"a cleanup method releases what its receiver stands for and leaves the value as it is: give the function a parameter that only reads, and pass `" + o.Name + "` without `&`"}
	}
	c.report(d)
	return true
}

// receiverBorrowed reports, and returns true for, the receiver of a cleanup method that
// a local variable borrows whole, as in `b := &r`: an assignment of `b` would give `r`
// a new value, and so would a function or a method that `b` is lent to, which cleans
// the old value up again, with no end. value is the `&` expression, and who the words for
// the variable.
func (c *checker) receiverBorrowed(value int32, who string) bool {
	o, f, ok := c.cleanupReceiver(c.operandOf(value))
	if !ok {
		c.renewed(c.operandOf(value), value, -1, renewBorrow)
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "the cleanup method of `" + c.typeName(f.RecvType) + "` cannot lend its receiver `" + o.Name + "` whole for writing",
		Primary: diag.Label{Span: c.span(value), Text: who + " would borrow `" + o.Name + "` whole"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value that is being cleaned up"}},
		Notes: []string{
			"a variable that borrows `" + o.Name + "` whole could give it a new value, by an assignment or through a function or a method that the variable is lent to: the value `" + o.Name + "` held would then be cleaned up again, which runs this method again, with no end",
		},
		Help: []string{"use `" + o.Name + "` and its fields where they are, or borrow a field, as `&" + o.Name + ".field`"},
	}
	switch c.info.Types.Under(f.RecvType) {
	case types.KindStruct:
	case types.KindSlice:
		d.Help = []string{"use `" + o.Name + "` where it is, or borrow a window of its elements, as `&" + o.Name + "[:]`, which never gives it a new value"}
	default:
		d.Help = []string{"use `" + o.Name + "` where it is"}
	}
	c.report(d)
	return true
}
