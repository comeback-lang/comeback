package check

import (
	"strings"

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
func (c *checker) cleanupUsed(node int32, x operand) {
	n := c.tree.Node(node)
	t := c.typeName(x.typ)
	if c.info.Types.Under(x.typ) == types.KindPointer {
		t = c.typeName(c.info.Types.Elem(x.typ))
	}
	c.report(diag.Diagnostic{
		Code:    diag.BadCleanup,
		Message: "the cleanup method of `" + t + "` cannot be called",
		Primary: diag.Label{Span: c.span(n.B), Text: "the compiler calls this when the owner of the value dies"},
		Notes:   []string{"`cleanup` runs once for every value, when its owner dies; a call written in the program would make it run twice"},
		Help: []string{
			"to release the value sooner, let its owner end: give the value to a function that takes it as a `sink` parameter, or close the block the variable lives in",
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

// noCopyHere reports `nocopy` anywhere but as the type of a field of a struct.
func (c *checker) noCopyHere(node int32) {
	c.report(diag.Diagnostic{
		Code:    diag.BadNoCopy,
		Message: "`nocopy` can only be the type of a field of a struct",
		Primary: diag.Label{Span: c.span(node), Text: "not the type of a field"},
		Notes:   []string{"`nocopy` holds nothing and takes no space; a struct with a field of this type is a move type, so its values are never copied silently"},
		Help:    []string{"declare a struct with the marker, as in `type Token struct { id int; _ nocopy }`, and use that type here"},
	})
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

// receiverWritten records a write to the copy a method has of its receiver.
func (c *checker) receiverWritten(node int32) {
	if c.recvWrite != 0 {
		return
	}
	c.recvWrite, c.recvAfter = node, c.stmtEnd
	// A write in a loop, or in a function literal, may run before a read that stands
	// above it.
	c.recvAgain = c.fn >= 0 && c.info.Funcs[c.fn].Lit
	for _, t := range c.targets {
		c.recvAgain = c.recvAgain || t.loop
	}
}

// receiverRead records a read of the copy a method has of its receiver.
func (c *checker) receiverRead(node int32) {
	if c.recvWrite != 0 && c.span(node).Start >= c.recvAfter {
		c.recvLater = true
	} else {
		c.recvEarlier = true
	}
}

// copyChanged reports Go's value receiver mistake at the end of a method: it writes to
// its own copy of the receiver and never reads what it wrote, so the method changes
// nothing.
func (c *checker) copyChanged(fi int32) {
	if c.copyRecv == 0 || c.recvWrite == 0 || c.recvLater || (c.recvAgain && c.recvEarlier) {
		return
	}
	f := c.info.Funcs[fi]
	o := c.info.Objects[f.Recv]
	recv := c.tree.Node(c.tree.Node(f.Decl).D)
	c.report(diag.Diagnostic{
		Code:    diag.CopyChanged,
		Message: "method `" + f.Name + "` changes its own copy of the receiver `" + o.Name + "`, and nothing else",
		Primary: diag.Label{Span: c.span(c.recvWrite), Text: "this changes the copy, which is gone when the method returns"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode: the method gets a copy of the caller's `" + c.typeName(o.Type) + "`"}},
		Notes:   []string{"a receiver of a copy type in the default mode is a copy that belongs to the method; the value the method was called on stays as it was, and nothing reads the copy after it is changed"},
		Fixes:   []diag.Fix{{Span: c.span(recv.B), Replacement: "inout " + c.tree.Text(recv.B), Text: "to change the caller's value, declare the receiver `inout`"}},
	})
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
// names the type it stored.
func (c *checker) cleaned(t types.Type, seen map[types.Type]bool, found []types.Type) []types.Type {
	T := &c.info.Types
	if t == types.Invalid || seen[t] {
		return found
	}
	seen[t] = true
	if T.HasCleanup(t) {
		found = append(found, t)
	}
	u := T.Underlying(t)
	switch T.Kind(u) {
	case types.KindSlice, types.KindArray, types.KindOptional, types.KindPointer:
		found = c.cleaned(T.Elem(u), seen, found)
	case types.KindMap:
		found = c.cleaned(T.Key(u), seen, found)
		found = c.cleaned(T.Elem(u), seen, found)
	case types.KindResult:
		found = c.cleaned(T.Elem(u), seen, found)
		found = c.cleaned(T.Err(u), seen, found)
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			found = c.cleaned(T.Field(u, i).Type, seen, found)
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			found = c.cleaned(T.At(u, i), seen, found)
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			found = c.cleaned(T.Member(u, i), seen, found)
		}
	}
	return found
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
		for _, t := range c.cleaned(use.typ, map[types.Type]bool{}, []types.Type{}) {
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
