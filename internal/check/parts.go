package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks the calls of functions that return several values of which some borrow
// from an argument:
//
//	func splitAt(s inout []T, i int) ([]T, []T) from s { ... }
//
//	left, right := &splitAt(&xs, 3)
//
// Each value that borrows is a place, or a view, as the one result of a function is: it is
// bound, read, written and passed on by the same rules. So a statement that takes several
// values from such a call is written again, in the tree of the checker, as one that takes one
// value for each name: `left, right := &p, &q`, where p and q are the parts of the call. The
// passes that follow see that statement alone.

// callParts are the values of a call that returns several.
type callParts struct {
	first int32     // the node of the first part; the others follow it
	list  []operand // what each part is, as the call was last checked
	// fresh is set from the check of the call until its first part is taken: a body that is
	// checked again has the parts in it, and the first of them checks the call again.
	fresh bool
	// amp is set where the statement had an `&` in front of the values, for the `or` whose parts
	// these are: its block then gives places.
	amp bool
}

// partsOf makes the operands of a call that returns several values of which some borrow. x
// is the value that the call would have without the clause, with what it borrows from in
// lenders. The operand that is returned stands for all of them, where nothing takes them apart.
//
// of is the expression that the values are parts of: the call, or the `or` that takes them out of
// the result of a function that can fail.
func (c *checker) partsOf(of int32, call int32, x operand) operand {
	T := &c.info.Types
	f := c.info.Funcs[c.info.Calls[call].Func]
	count := T.Count(x.typ)
	made, known := c.parts[of]
	if !known {
		made.first = int32(len(c.tree.Nodes))
		for i := 0; i < count; i++ {
			c.addNode(syntax.Node{Kind: syntax.NodePart, Span: c.span(of), A: of, B: int32(i)})
		}
	}
	made.list, made.fresh = []operand{}, true
	for i := 0; i < count; i++ {
		part := made.first + int32(i)
		y := operand{mode: modeValue, typ: T.At(x.typ, i), node: part}
		lenders := []lender{}
		for _, from := range x.lenders {
			if (types.Source{Only: from.only}).About(i) {
				lenders = append(lenders, from)
			}
		}
		if len(lenders) > 0 && c.info.LendsAt(f, i) {
			y = c.partLent(call, part, y.typ, c.info.LendsWindow(f, i, y.typ), lenders)
		}
		made.list = append(made.list, y)
	}
	c.parts[of] = made
	c.info.Several[call] = made.first
	x.parts, x.lenders = made.first, []lender{}
	return x
}

// severalIn reports whether a type is the result of a function that returns several values, or an
// error.
func (c *checker) severalIn(t types.Type) bool {
	T := &c.info.Types
	return t != types.Invalid && T.Under(t) == types.KindResult && T.Kind(T.Value(t)) == types.KindTuple && T.Count(T.Value(t)) > 1
}

// lendsSeveral reports whether an operand is a call of a function that can fail and returns several
// values, of which some borrow: what the form around the call takes apart.
func (c *checker) lendsSeveral(x operand) bool {
	return x.mode == modeValue && len(x.lenders) > 0 && c.severalIn(x.typ)
}

// severalOpened makes the operand of a call that returns several values of which some borrow, or an
// error. Only a form that takes the values out of the result gets them: opened is set for one.
func (c *checker) severalOpened(node int32, x operand, opened bool) operand {
	if !opened {
		T := &c.info.Types
		c.notOpened(node, x.typ, T.Value(x.typ), x.lenders)
		c.unopened = node
		return invalid()
	}
	c.info.Aux[node] = CallOpened
	x.node = node
	return x
}

// lentUnder reports whether the operand of a `&` is a call, or an `or` behind one: the names on the
// left of a statement then borrow what the call lends.
func (c *checker) lentUnder(value int32) bool {
	node := c.strip(c.operandOf(value))
	if c.tree.Node(node).Kind == syntax.NodeOr {
		node = c.strip(c.tree.Node(node).A)
	}
	return c.tree.Node(node).Kind == syntax.NodeCall
}

// part checks one of the values of a call. The call itself is checked where the first of them
// stands, unless the statement that takes them has just done so.
func (c *checker) part(node int32) operand {
	n := c.tree.Node(node)
	call := c.strip(n.A)
	made := c.parts[call]
	c.partNow = node
	if n.B == 0 {
		c.partsTold = 0
		if !made.fresh {
			made.list = []operand{}
			c.parts[call] = made
			c.expr(n.A)
			made = c.parts[call]
		}
		made.fresh = false
		c.parts[call] = made
	}
	if int(n.B) >= len(made.list) {
		return invalid()
	}
	return made.list[n.B]
}

// partTold reports whether a value is one of those of a call for which a message was told
// already of another: the mistake is in the call then, and told once. It remembers the call.
func (c *checker) partTold(value int32) bool {
	n := c.tree.Node(c.bare(value))
	if n.Kind != syntax.NodePart {
		return false
	}
	call := c.strip(n.A)
	told := c.partsTold == call && n.B > 0
	c.partsTold = call
	return told
}

// addNode adds a node that the checker writes to the tree, and returns its index.
func (c *checker) addNode(n syntax.Node) int32 {
	node := int32(len(c.tree.Nodes))
	c.tree.Nodes = append(c.tree.Nodes, n)
	c.info.TypeOf = append(c.info.TypeOf, types.Invalid)
	c.info.ValueOf = append(c.info.ValueOf, constant.Value{})
	c.info.Ref = append(c.info.Ref, 0)
	c.info.Sel = append(c.info.Sel, 0)
	c.info.Aux = append(c.info.Aux, 0)
	c.info.Calls = append(c.info.Calls, Call{})
	c.info.Conv = append(c.info.Conv, 0)
	c.info.Tag = append(c.info.Tag, 0)
	c.info.Inst = append(c.info.Inst, 0)
	c.info.Implicit = append(c.info.Implicit, 0)
	c.walked = append(c.walked, true)
	return node
}

// addList adds a list of nodes to the tree, and returns it.
func (c *checker) addList(nodes []int32) int32 {
	list := int32(len(c.tree.Lists))
	c.tree.Lists = append(c.tree.Lists, int32(len(nodes)))
	for _, node := range nodes {
		c.tree.Lists = append(c.tree.Lists, node)
	}
	return list
}

// partsFor returns the list of the parts of a value that is given to several names, or to several
// parameters, and false where it has none, or another number of them. names is the list of the
// names, or 0. amp is the `&` in front of the value, or 0: it binds each name to its place, where
// the part is one, and says nothing of the blank name.
func (c *checker) partsFor(x operand, count int, names int32, amp int32) (int32, bool) {
	if x.parts == 0 || c.info.Types.Count(x.typ) != count {
		return 0, false
	}
	nodes := []int32{}
	for i := 0; i < count; i++ {
		part, blank := x.parts+int32(i), false
		if names != 0 {
			name := c.strip(c.tree.ListAt(names, i))
			blank = c.tree.Node(name).Kind == syntax.NodeIdent && c.tree.Name(name) == "_"
		}
		if made := c.parts[c.strip(c.tree.Node(part).A)]; amp != 0 && !blank && made.list[i].mode == modeVar {
			part = c.addNode(syntax.Node{Kind: syntax.NodeUnary, Op: syntax.And, Span: c.span(amp), A: part})
		}
		nodes = append(nodes, part)
	}
	return c.addList(nodes), true
}

// severalFrom checks the one value that an assignment, or a declaration with `:=`, gives to
// several names. Where it is a call whose values borrow, the statement is written again with a
// part of the call for each name, and is to be checked once more.
func (c *checker) severalFrom(node int32, n syntax.Node, value int32) (operand, bool) {
	amp := int32(0)
	if c.isBorrow(value) {
		if c.lentUnder(value) {
			amp, value = value, c.operandOf(value)
		}
	}
	c.ampBefore(amp, value)
	x := c.expr(value)
	parts, ok := c.partsFor(x, c.tree.ListLen(n.A), n.A, amp)
	if ok {
		n.B = parts
		c.tree.Nodes[node] = n
		return x, true
	}
	if amp != 0 && x.parts == 0 && x.mode != modeInvalid {
		c.notLentAnd(amp, x)
		return invalid(), false
	}
	return x, false
}

// ampBefore notes the `&` in front of the value that several names are given: where the value is an
// `or`, its block gives places too.
func (c *checker) ampBefore(amp int32, value int32) {
	c.ampSeveral = 0
	if amp != 0 {
		c.ampSeveral = c.strip(value)
	}
}

// notLentAnd reports `&` in front of a call that several names are given the values of, where
// none of them is a place.
func (c *checker) notLentAnd(amp int32, x operand) {
	at, text := c.span(amp), "`"+c.text(c.operandOf(amp))+"`"
	c.report(diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "what " + text + " returns are values that no variable holds, so there is nothing to borrow",
		Primary: diag.Label{Span: source.Span{Start: at.Start, End: at.Start + 1}, Text: "`&` borrows what is inside a variable, a field or an element"},
		Notes:   []string{"each name on the left becomes the owner of the value that it is given"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: at.Start, End: c.span(c.operandOf(amp)).Start}, Replacement: "", Text: "remove the `&`"}},
	})
}

// oneOfSeveral reports whether an expression is a call that returns several values, or one of
// them: a message is then about one value of the call, and nothing that is written around the
// call would change that one.
func (c *checker) oneOfSeveral(node int32) bool {
	node = c.strip(node)
	kind := c.tree.Node(node).Kind
	return kind == syntax.NodePart || kind == syntax.NodeCall && c.info.Types.Kind(c.info.TypeOf[node]) == types.KindTuple
}

// namesFor writes names for so many values, as a message shows them, of which none means
// anything yet where the message is told.
func (c *checker) namesFor(count int) string {
	out := c.nameFor(0, count)
	for i := 1; i < count; i++ {
		if i == 4 {
			return out + ", ..."
		}
		out += ", " + c.nameFor(i, count)
	}
	return out
}

// nameFor returns the name that namesFor has for value i of so many.
func (c *checker) nameFor(i int, count int) string {
	lists := []string{"abcdefghijklmnopqrstuvwxyz", "pqrstuvwxyzabcdefghijklmno", "uvwxyzabcdefghijklmnopqrst", "xyzabcdefghijklmnopqrstuvw"}
	for _, list := range lists {
		free := true
		for j := 0; j < count && j < 4 && free; j++ {
			free = !c.taken(list[j : j+1])
		}
		if free {
			return list[i%26 : i%26+1]
		}
	}
	names := []string{"first", "second", "third", "fourth"}
	return c.spare(names[min(i, 3)])
}

// aboutPart sees to a message about one of the values of a call: what it proposes to write
// around the value cannot be written around the call, so the values are named first.
func (c *checker) aboutPart(d *diag.Diagnostic) {
	if c.partNow == 0 {
		return
	}
	n := c.tree.Node(c.partNow)
	call := c.strip(n.A)
	at, text, name := c.span(call), c.text(call), c.nameFor(int(n.B), c.info.Types.Count(c.info.TypeOf[call]))
	if d.Primary.Span == at && d.Code != diag.MultipleValues && strings.HasPrefix(d.Message, "`"+text+"`") {
		d.Message = "result " + strconv.Itoa(int(n.B)+1) + " of " + d.Message
	}
	fixes, help, changed := []diag.Fix{}, []string{}, false
	for _, f := range d.Fixes {
		if f.Span.Start < at.Start || f.Span.End > at.End {
			fixes = append(fixes, f)
			continue
		}
		written := f.Replacement
		if f.Span == at {
			written = strings.ReplaceAll(written, c.tree.Text(call), name)
		} else {
			written += name
		}
		help, changed = append(help, f.Text+": `"+written+"`"), true
	}
	for _, h := range d.Help {
		if strings.Contains(h, "("+text+")") {
			h, changed = strings.ReplaceAll(h, "("+text+")", "("+name+")"), true
		}
		help = append(help, h)
	}
	if !changed {
		return
	}
	names := c.namesFor(c.info.Types.Count(c.info.TypeOf[call]))
	if or := c.tree.Node(call); or.Kind == syntax.NodeOr && or.Span == c.span(or.A) {
		text += " or return" // the `return` hands the error on without a word (see orPassedOn)
	}
	first := []string{"give the values names first: `" + names + " := " + text + "`"}
	first = append(first, help...)
	d.Fixes, d.Help = fixes, first
}

// severalBorrowed reports `&` in front of a call that returns several values, where one place
// is borrowed.
func (c *checker) severalBorrowed(x operand) {
	count, text := c.info.Types.Count(x.typ), c.text(x.node)
	c.report(diag.Diagnostic{
		Code:    diag.MultipleValues,
		Message: "`" + text + "` returns " + strconv.Itoa(count) + " values, and `&` borrows one place here",
		Primary: diag.Label{Span: c.span(x.node), Text: "this call yields " + strconv.Itoa(count) + " values: `" + c.typeName(x.typ) + "`"},
		Help:    []string{"give the values names first, with the `&` in front of the call: `" + c.namesFor(count) + " := &" + text + "`"},
	})
}

// partsLentOn reports a call whose values borrow, as the arguments of a function that takes one
// of them with `inout`: context names that parameter, and decl is where it is declared.
func (c *checker) partsLentOn(x operand, i int, context string, decl int32) {
	count, text := c.info.Types.Count(x.typ), c.text(x.node)
	f := c.info.Funcs[c.info.Calls[c.strip(x.node)].Func]
	d := diag.Diagnostic{
		Code:    diag.MissingBorrow,
		Message: context + " is `inout`, so it takes a variable, and result " + strconv.Itoa(i+1) + " of `" + text + "` is no variable",
		Primary: diag.Label{Span: c.span(x.node), Text: "the results of this call become the arguments"},
		Notes:   []string{"an `inout` parameter borrows the caller's value for writing, and the argument is written with `&`, which shows where the call is made that the value may come back changed"},
		Help:    []string{"give the results names first, with `&` in front of the call, and pass them one by one: `" + c.namesFor(count) + " := &" + text + "`"},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: "declared `inout` here"}}
	}
	if !c.info.LendsToWrite(f, i) {
		d.Help = []string{"what `" + text + "` lends can only be read: give a copy of it a name, and pass that with `&`"}
	}
	c.report(d)
}

// lendsPart reports whether one of the values of a call is a place that it lends.
func (c *checker) lendsPart(x operand) bool {
	if x.parts == 0 {
		return false
	}
	for _, y := range c.parts[c.strip(c.tree.Node(x.parts).A)].list {
		if y.mode == modeVar {
			return true
		}
	}
	return false
}

// takesParts reports whether a function takes the values of a call that borrow as its arguments,
// count of them: one that is lent for writing is written with `&`, which a call that stands for
// several arguments has no place for.
func (c *checker) takesParts(f Func, count int, variadic bool) bool {
	if count != len(f.Params) && !(variadic && count >= len(f.Params)-1) {
		return false
	}
	for i, p := range f.Params {
		if i < count && c.info.Objects[p].Mode == types.ModeInout {
			return false
		}
	}
	return true
}
