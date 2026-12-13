package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the rules of ownership that the tree alone shows: how an argument is
// passed, where `&` may stand, and which places a value of a move type can be taken out
// of. What depends on the order of statements (a value used after it moved, a borrow
// that is still alive) is checked on MIR, by the ownership checker.

// How far a place is from the variable at its bottom.
const (
	reachInside  uint8 = iota // an element, a map entry, what a pointer owns: it cannot be left empty
	reachWhole                // the variable itself
	reachField                // a field of the variable, through structs only
	reachPointee              // what a pointer points at, when the pointer is one of the two above
)

// modeName returns a mode as it is written.
func modeName(m types.Mode) string {
	switch m {
	case types.ModeInout:
		return "inout"
	case types.ModeSink:
		return "sink"
	}
	return "default"
}

// modeSpan returns where the mode of a group of parameters is written, with the space
// after it: what a fix removes.
func (c *checker) modeSpan(group int32) source.Span {
	g := c.tree.Node(group)
	from := c.span(group).Start
	if count := c.tree.ListLen(g.A); count > 0 {
		from = c.span(c.tree.ListAt(g.A, count-1)).End
	}
	to := c.span(g.B).Start
	text := c.tree.File.Text[from:to]
	for _, word := range []string{"inout", "sink"} {
		if at := strings.Index(text, word); at >= 0 {
			end := from + at + len(word)
			for end < to && c.tree.File.Text[end] == ' ' {
				end++
			}
			if v := c.varSpan(end, to); v.Start == end {
				end = v.End // `inout var`
			}
			return source.Span{Start: from + at, End: end}
		}
	}
	return c.span(group)
}

// varSpan returns where the word `var` of `inout var` stands between two offsets of
// the file, with the blanks after it, or an empty span when it is not there.
func (c *checker) varSpan(from int, to int) source.Span {
	at := strings.Index(c.tree.File.Text[from:to], "var")
	if at < 0 {
		return source.Span{Start: to, End: to}
	}
	end := from + at + len("var")
	for end < to && c.tree.File.Text[end] == ' ' {
		end++
	}
	return source.Span{Start: from + at, End: end}
}

// wholeSlice checks `inout var` on a parameter or a receiver: the type is a slice.
// what is "parameter" or "receiver", name the name it was given, or nothing. from and
// to are where the mode stands. It reports whether the mark holds.
func (c *checker) wholeSlice(t types.Type, what string, name string, from int, to int) bool {
	T := &c.info.Types
	if t == types.Invalid {
		return false
	}
	if T.Under(t) == types.KindSlice {
		return true
	}
	at := c.varSpan(from, to)
	word := source.Span{Start: at.Start, End: at.Start + len("var")}
	subject := "this " + what
	if name != "" && name != "_" {
		subject = "`" + name + "`"
	}
	d := diag.Diagnostic{
		Code:    diag.VarNotSlice,
		Message: "`inout var` is for a slice, and " + subject + " is " + c.a(t),
		Primary: diag.Label{Span: word, Text: "`inout` lends the variable already"},
		Notes:   []string{"`inout` lends a value of any type but a slice as the variable that holds it, and the function may assign it as a whole; only a slice needs `var`, because an `inout` slice without it is a window, which may be a part of the caller's slice"},
		Fixes:   []diag.Fix{{Span: at, Replacement: "", Text: "remove `var`"}},
	}
	if T.IsDynamic(t) && !T.IsUnion(t) {
		// An interface value that is lent holds the caller's value where it is: it
		// is not the caller's variable, and the word `var` would not make it one.
		d.Primary.Text = "`var` asks for the variable that owns a slice, and this is an interface value"
		d.Notes = []string{"an `inout` parameter of an interface type is lent the value the caller keeps, under the methods of the interface: those listed as `inout` may change it, and the parameter is not assigned as a whole. To let a method grow a slice through the interface, list that method as `inout var` in the interface"}
	}
	c.report(d)
	return false
}

// paramMode returns the mode of the parameter that argument i of a call goes to.
func (c *checker) paramMode(fi int32, i int) types.Mode {
	f := c.info.Funcs[fi]
	if len(f.Params) == 0 {
		return types.ModeDefault
	}
	return c.info.Objects[f.Params[min(i, len(f.Params)-1)]].Mode
}

// paramOf returns the parameter that argument i of a call goes to, or 0.
func (c *checker) paramOf(fi int32, i int) int32 {
	f := c.info.Funcs[fi]
	if len(f.Params) == 0 {
		return 0
	}
	return f.Params[min(i, len(f.Params)-1)]
}

// isBorrow reports whether an expression is written with `&` in front.
func (c *checker) isBorrow(node int32) bool {
	n := c.tree.Node(c.strip(node))
	return n.Kind == syntax.NodeUnary && n.Op == syntax.And
}

// borrowed checks `&x` where a borrow may stand. The operand it returns is the place
// that is borrowed, marked as written with `&`; node is the `&` expression.
func (c *checker) borrowed(node int32) operand {
	return c.borrowedIn(node, false)
}

// unwrapping is what consume is told when a form takes the value out of an optional,
// a result, a union or an interface value: there a fix can put `&` before the operand.
const unwrapping = "unwrapped"

// ampSpan returns where the `&` in front of an operand is written.
func (c *checker) ampSpan(operand int32) source.Span {
	text := c.tree.File.Text
	at := c.span(operand).Start
	for at > 0 && (text[at-1] == ' ' || text[at-1] == '(') {
		at--
	}
	if at > 0 && text[at-1] == '&' {
		return source.Span{Start: at - 1, End: c.span(operand).Start}
	}
	return c.span(operand)
}

// notAPlace reports `&` before a value that no variable holds, in a form that unwraps
// it: there is nothing to borrow, and the value can be taken as it is.
func (c *checker) notAPlace(operand int32) {
	at := c.ampSpan(operand)
	c.report(diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + c.text(operand) + "` is a value that no variable holds, so there is nothing to borrow",
		Primary: diag.Label{Span: source.Span{Start: at.Start, End: at.Start + 1}, Text: "`&` borrows what is inside a variable, a field or an element"},
		Notes:   []string{"a value that no variable holds is owned by its statement: what is inside it can be taken out as it is"},
		Fixes:   []diag.Fix{{Span: at, Replacement: "", Text: "remove the `&`"}},
	})
}

// entryMoved reports an entry of a map that is read as a value when its type is a move
// type. unwrapped is set where the entry is unwrapped at once, so that `&` fits.
func (c *checker) entryMoved(x operand, unwrapped bool) {
	entry := c.strip(x.node)
	n := c.tree.Node(entry)
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + c.text(entry) + "` cannot be read as a value: that would move the entry out of the map `" + c.text(n.A) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: c.a(x.typ) + " is moved, not copied"},
		Notes:   []string{c.moves(x.typ) + ": each value has one owner, and an entry stays in its map until `delete` takes it out"},
	}
	if unwrapped {
		at := c.span(x.node).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to look at the entry where it is, borrow it"}}
	} else {
		d.Help = append(d.Help, "to look at the entry where it is, borrow it: `&"+c.text(entry)+" or { ... }`, or `if v := &"+c.text(entry)+" { ... }`")
	}
	d.Help = append(d.Help, "to take the entry out of the map, write `delete("+c.text(n.A)+", "+c.text(n.B)+")`, which yields it as an optional")
	c.report(d)
}

// entryOptional turns an entry of a map into the optional it is read as: the key may
// be missing.
func (c *checker) entryOptional(x *operand) {
	t := c.optional(x.typ, x.node)
	for node := x.node; ; node = c.tree.Node(node).A {
		c.info.TypeOf[node] = t
		if c.tree.Node(node).Kind != syntax.NodeParen {
			break
		}
	}
	x.typ = t
}

// borrowedPlace returns the text of the place that a variable declared from `&...`
// borrows from.
func (c *checker) borrowedPlace(from int32) string {
	node := c.strip(from)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.strip(n.A)
	}
	if n := c.tree.Node(node); n.Kind == syntax.NodeOr || n.Kind == syntax.NodeTypeAssert {
		node = c.strip(n.A)
	}
	return c.text(node)
}

// borrowedIn is borrowed for a form that may unwrap what it borrows: with unwrap set
// the `&` stands before the value of `if v := &x`, and the operand may then be a map
// entry, or a type assertion.
func (c *checker) borrowedIn(node int32, unwrap bool) operand {
	T := &c.info.Types
	amp := c.strip(node)
	n := c.tree.Node(amp)
	inner := c.strip(n.A)
	kind := c.tree.Node(inner).Kind
	if kind == syntax.NodeOr || kind == syntax.NodeTypeAssert {
		c.ampFor = inner
	}
	x := c.expr(n.A)
	c.ampFor = 0
	if kind == syntax.NodeTypeAssert && x.mode != modeInvalid && !unwrap {
		c.report(diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`" + c.text(amp) + "` borrows what the assertion finds, and it may find nothing",
			Primary: diag.Label{Span: c.span(amp), Text: "a borrow that may be absent cannot be kept or passed on"},
			Help: []string{
				"say what to do when the value is of another type: `" + c.text(amp) + " or { ... }`",
				"or run a block only when it is of this type: `if v := " + c.text(amp) + " { ... }`",
			},
		})
		c.setType(node, types.Invalid)
		return invalid()
	}
	if x.mode == modeMapEntry && unwrap {
		c.entryOptional(&x)
		x.mode, x.amp, x.node = modeVar, true, node
		c.setType(node, x.typ)
		return x
	}
	if x.mode == modeMapEntry {
		entry := c.text(n.A)
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`&" + entry + "` borrows an entry that may not be there",
			Primary: diag.Label{Span: c.span(amp), Text: "the key may be missing from the map"},
			Notes:   []string{"a borrow needs a value to refer to, and a map has one only for the keys it holds"},
			Help: []string{
				"say what to do when the key is missing: `&" + entry + " or { ... }`",
				"or run a block only when the key is there: `if v := &" + entry + " { ... }`",
			},
		})
		c.setType(node, types.Invalid)
		return invalid()
	}
	c.single(&x)
	switch {
	case x.mode == modeInvalid:
		c.setType(node, types.Invalid)
		return invalid()
	case x.dropped:
		// The `&` was reported, and what is left is a value.
		c.defaultType(&x)
		x.node = node
		c.setType(node, x.typ)
		return x
	case x.mode == modeConst:
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`" + c.text(n.A) + "` is a constant and cannot be borrowed",
			Primary: diag.Label{Span: c.span(amp), Text: "`&` borrows a place: a variable, a field, an element or what a pointer owns"},
			Help:    []string{"store the value in a variable and borrow the variable"},
		})
		c.defaultType(&x)
		c.setType(node, types.Invalid)
		return invalid()
	}
	c.defaultType(&x)
	if x.mode == modeInvalid {
		c.setType(node, types.Invalid)
		return invalid()
	}
	if x.lent != 0 {
		// A slice the caller lent: as read only as the parameter.
		x.root = x.lent
	}
	x.amp = true
	x.ro = false
	x.node = node
	c.setType(node, x.typ)
	if T.Kind(x.typ) != types.KindTuple {
		c.info.TypeOf[amp] = x.typ
	}
	return x
}

// setType records the type of an expression and of the parentheses around it.
func (c *checker) setType(node int32, t types.Type) {
	for {
		c.info.TypeOf[node] = t
		n := c.tree.Node(node)
		if n.Kind != syntax.NodeParen {
			return
		}
		node = n.A
	}
}

// modeAsName reports a parameter of a function type or of an interface method that is
// named `inout` or `sink` and has no mode: a mode follows the name it applies to, so
// the word is the name, and in these two places a name has no use. It returns the mode
// that was meant.
func (c *checker) modeAsName(name int32, method bool) types.Mode {
	word := c.tree.Name(name)
	mode := types.ModeDefault
	switch word {
	case "inout":
		mode = types.ModeInout
	case "sink":
		mode = types.ModeSink
	default:
		return mode
	}
	where := "a function type"
	if method {
		where = "a method of an interface"
	}
	at := c.span(name).Start
	c.report(diag.Diagnostic{
		Code:    diag.ModeAsName,
		Message: "`" + word + "` is the name of this parameter, not its mode",
		Primary: diag.Label{Span: c.span(name), Text: "read as a name: a mode follows the name it applies to"},
		Notes:   []string{"a mode stands after the name of its parameter, so that a parameter that Go code names `" + word + "` keeps its meaning; in " + where + " the name of a parameter is never used, so the mode was most likely meant"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "_ ", Text: "name the parameter `_`, and `" + word + "` is its mode"}},
		Help:    []string{"if `" + word + "` is meant as the name, give the parameter another name or none"},
	})
	return mode
}

// operandOf returns what `&x` borrows: the node of x.
func (c *checker) operandOf(node int32) int32 {
	return c.tree.Node(c.strip(node)).A
}

// pass checks one argument against the parameter it goes to: the mode says whether the
// argument is lent, lent for writing, or given away. context names the parameter, and
// decl is the node that declares it. value is set for one of the values of a `...`
// parameter, which are stored in a slice that the call builds. param is the parameter,
// or 0.
func (c *checker) pass(x *operand, mode types.Mode, t types.Type, context string, decl int32, value bool, param int32) {
	if x.mode == modeInvalid {
		return
	}
	node := x.node
	switch {
	case x.amp && mode != types.ModeInout:
		inner := c.operandOf(node)
		amp := c.strip(node)
		does := "only reads its argument"
		if mode == types.ModeSink || value {
			does = "takes its argument over"
		}
		d := diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`&` marks an argument that the function may change, and " + context + " is not `inout`",
			Primary: diag.Label{Span: source.Span{Start: c.span(amp).Start, End: c.span(inner).Start}, Text: "the function " + does},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(amp).Start, End: c.span(inner).Start}, Replacement: "", Text: "remove the `&`"}},
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: "declared here without `inout`"}}
			if word := c.text(decl); (word == "inout" || word == "sink") && mode == types.ModeDefault {
				// `func fill(inout []byte)`: the word is the name of the parameter.
				d.Related[0].Text = "`" + word + "` is the name of this parameter, not its mode"
				d.Notes = []string{"a mode follows the name of the parameter it applies to, so that a parameter that Go code names `" + word + "` keeps its meaning"}
				d.Help = []string{"to declare the mode, give the parameter a name and write `" + word + "` after it, as in `p " + word + " []byte`" + pick(word == "sink", "; an argument for a `sink` parameter takes no `&` either", "")}
			}
		}
		c.report(d)
		x.mode = modeInvalid
	case x.amp:
		c.lend(x, t, context, decl)
		if x.mode != modeInvalid && param != 0 {
			c.lentTo(x, param, context, decl)
		}
	case mode == types.ModeInout:
		d := diag.Diagnostic{
			Code:    diag.MissingBorrow,
			Message: context + " is `inout`, so the argument is written with `&`",
			Primary: diag.Label{Span: c.span(node), Text: "the function may change this"},
			Notes:   []string{"an `inout` parameter borrows the caller's value for writing; the `&` shows, where the call is made, that the value may come back changed"},
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: "declared `inout` here"}}
		}
		probe := *x
		if probe.mode == modeVar || probe.mode == modeMapEntry {
			at := c.span(node).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "add the `&`"}}
		} else {
			d.Help = []string{"store the value in a variable, and pass the variable with `&`"}
		}
		c.report(d)
		c.discard(x)
		x.mode = modeInvalid
	default:
		before := *x
		c.assign(x, t, context, decl)
		how := ""
		switch {
		case x.mode == modeInvalid:
			return
		case value:
			how = "passed as one of the values of a `...` parameter"
		case mode == types.ModeSink:
			how = "passed to " + context + ", which is `sink`"
		case c.wrapped(node):
			// The argument is stored in a new value that the call owns.
			how = "wrapped into " + c.a(t) + " for " + context
		default:
			return // lent for the call
		}
		c.noWindow(*x, how)
		c.given(before, x, how)
	}
}

// lend checks an argument written with `&` against the `inout` parameter it is lent
// to. Under `&` the only conversion is from a type to an interface it implements.
func (c *checker) lend(x *operand, t types.Type, context string, decl int32) {
	T := &c.info.Types
	if t == types.Invalid {
		x.mode = modeInvalid
		return
	}
	node := x.node
	inner := c.operandOf(node)
	w := c.way(*x, t)
	switch {
	case w.state == wayFound && len(w.steps) == 0:
	case w.state == wayFound && len(w.steps) == 1 && w.steps[0].Kind == ConvInterface:
		// The function gets the method table and the address of the caller's value.
		if x.window && T.Under(x.typ) == types.KindSlice {
			for i := 0; i < T.NumIMethods(t); i++ {
				m := T.IMethod(t, i)
				if !m.Whole {
					continue
				}
				// A method of the interface may grow the value, and a window cannot.
				declared := diag.Label{}
				if m.Func >= 0 && int(m.Func) < len(c.info.Funcs) && c.info.Funcs[m.Func].Decl != 0 {
					declared = diag.Label{Span: c.span(c.info.Funcs[m.Func].Decl), Text: "the interface lists `" + m.Name + "` as `inout var`: it may grow the value"}
				}
				c.wholeNeeded(*x, inner, "`"+c.typeName(t)+"` lists `"+m.Name+"` as `inout var`", declared, "")
				x.mode = modeInvalid
				return
			}
		}
		c.info.Conv[node] = c.steps(w.steps, x.typ)
	case w.state == wayFound:
		d := diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(node) + "` lends " + c.a(x.typ) + ", but " + context + " is `" + c.typeName(t) + "`",
			Primary: diag.Label{Span: c.span(node), Text: "a borrow cannot be wrapped into " + c.a(t)},
			Notes:   []string{"`&` lends the place itself, so that the function can change it; a value wrapped for the call would be a new one, and what the function did to it would be lost"},
			Help:    []string{"declare a variable of type `" + c.typeName(t) + "`, and lend that"},
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
		}
		c.report(d)
		x.mode = modeInvalid
		return
	case T.IsDynamic(t):
		y := *x
		y.node = inner
		c.doesNotImplement(y, x.typ, t, context, decl)
		x.mode = modeInvalid
		return
	default:
		y := *x
		y.node = inner
		c.wrongType(inner, c.kindOf(y), c.describe(y), t, context, decl, false)
		x.mode = modeInvalid
		return
	}
	if c.sealed(x.root, node) {
		c.frozen(node, x.root, "`"+c.text(node)+"` lends `"+c.text(inner)+"` for writing")
		x.mode = modeInvalid
		return
	}
	c.wrote(x.root, node)
}

// ranged reports whether a `range` loop around the statement walks a variable, or a
// part of it.
func (c *checker) ranged(root int32) bool {
	for _, r := range c.ranging {
		if root != 0 && r.root == root && r.fn == c.fn && !r.isMap {
			return true
		}
	}
	return false
}

// lentTo checks a slice that is lent for writing against the parameter it goes to: a
// parameter that is declared `inout var` takes the variable that owns the slice, and a
// window is none.
func (c *checker) lentTo(x *operand, param int32, context string, decl int32) {
	T := &c.info.Types
	o := c.info.Objects[param]
	if o.Type == types.Invalid || T.Under(o.Type) != types.KindSlice || T.Under(x.typ) != types.KindSlice {
		return
	}
	if !o.Whole && c.ranged(x.root) {
		if _, seen := c.loopLent[param]; !seen {
			c.loopLent[param] = c.span(x.node)
		}
	}
	if !x.window {
		return
	}
	if !o.Whole {
		if _, seen := c.windowLent[param]; !seen {
			c.windowLent[param] = c.span(x.node)
		}
		return
	}
	declared := diag.Label{}
	if decl != 0 {
		declared = diag.Label{Span: c.span(decl), Text: "declared `inout var` here: the function may grow it"}
	}
	c.wholeNeeded(*x, c.operandOf(x.node), context+" is `inout var`", declared, "a function that only writes elements needs no `var`: "+context+" can then be declared `inout`, and takes a window")
	x.mode = modeInvalid
}

// wholeNeeded reports a window where the variable that owns a slice is needed: what is
// lent to a parameter declared `inout var`, the receiver of a method that takes it so,
// or a value seen as an interface that lists such a method. node is the window as it
// is written, lead the first half of the message, declared a label on the declaration
// that asks for the variable, and otherwise a last way out, or nothing.
func (c *checker) wholeNeeded(x operand, node int32, lead string, declared diag.Label, otherwise string) {
	inner := c.strip(node)
	n := c.tree.Node(inner)
	d := diag.Diagnostic{
		Code:    diag.WindowLentWhole,
		Message: lead + ", and `" + c.text(node) + "` is a window",
		Primary: diag.Label{Span: c.span(node), Text: "a window: it refers to elements that another slice owns"},
		Notes:   []string{"what is lent as `inout var` is the variable that owns a slice: the function may grow the slice, cut it short and give the variable another one. A window has no length of its own to change, and what it refers to belongs to another variable"},
	}
	if declared.Text != "" {
		d.Related = append(d.Related, declared)
	}
	last := func() {
		if otherwise != "" {
			d.Help = append(d.Help, otherwise)
		}
	}
	switch {
	case n.Kind == syntax.NodeIdent && x.lent != 0:
		// A parameter of this function that is a window of its caller's slice: it
		// can be declared `inout var` in its turn.
		o := c.info.Objects[x.lent]
		d.Primary.Text = "`" + o.Name + "` is an `inout` slice: a window of the caller's slice"
		d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared `inout`, without `var`"})
		c.wantsVar(d, x.lent)
		return
	case n.Kind == syntax.NodeIdent && x.root != 0:
		o := c.info.Objects[x.root]
		d.Primary.Text = "`" + o.Name + "` holds a window"
		if o.Ident != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here: it refers to a slice that another place owns"})
		}
		d.Help = append(d.Help, "lend the variable that owns the slice in place of `"+o.Name+"`")
	case n.Kind == syntax.NodeSlice:
		d.Primary.Text = "a part of `" + c.text(n.A) + "`: a window"
		owner := true
		if base := c.strip(n.A); c.tree.Node(base).Kind == syntax.NodeIdent && c.info.Ref[base] != 0 {
			o := c.info.Objects[c.info.Ref[base]]
			owner = !o.Window && !o.Borrow && !(o.Param && !o.Whole && o.Mode != types.ModeSink)
		} else if c.tree.Node(c.strip(n.A)).Kind == syntax.NodeSlice {
			owner = false
		}
		if owner {
			d.Help = append(d.Help, "lend the whole slice: `&"+c.text(n.A)+"`")
		} else {
			d.Help = append(d.Help, "lend the variable that owns the slice in place of a part of `"+c.text(n.A)+"`")
		}
	default:
		d.Help = append(d.Help, "lend the variable that owns the slice")
	}
	last()
	c.report(d)
}

// given checks a value that was stored, returned or handed over. before is the operand
// as it was read, and x what the conversions to its new place made of it.
func (c *checker) given(before operand, x *operand, how string) {
	if x.mode == modeInvalid || before.mode == modeMapEntry {
		return
	}
	if before.window && c.info.Types.Under(before.typ) == types.KindSlice {
		return // a window: reported by the rules on windows
	}
	if !c.consume(&before, how) {
		x.mode = modeInvalid
	}
}

// starting reports whether the code being checked runs while the package is
// initialized: the value of a package variable, or the body of an `init` function.
func (c *checker) starting() bool {
	fi := c.fn
	for fi >= 0 && c.info.Funcs[fi].Lit {
		// A literal that escapes is not part of `init`, wherever it is written.
		if c.info.Funcs[fi].Escapes {
			return false
		}
		fi = c.info.Funcs[fi].Outer
	}
	if fi < 0 {
		return true
	}
	f := c.info.Funcs[fi]
	return !f.Method && f.Name == "init"
}

// modeHelp says how a parameter gets the mode a function needs for what it does.
func (c *checker) modeHelp(obj int32, mode types.Mode) string {
	o := c.info.Objects[obj]
	if mode == types.ModeSink {
		return "to take the value over, declare the " + c.what(obj) + " `sink`: `" + o.Name + " sink " + c.typeName(o.Type) + "`; the caller then gives it away"
	}
	if T := &c.info.Types; T.Under(o.Type) == types.KindPointer && T.Kind(o.Type) != types.KindNamed {
		// What Go writes as a pointer parameter that the function changes.
		return "to change the caller's value, declare the " + c.what(obj) + " `inout`, with the type the pointer owns: `" + o.Name + " inout " + c.typeName(T.Elem(o.Type)) + "`; the caller then passes a variable as `&x`, and what a pointer owns as `&*p`"
	}
	if o.Func >= 0 && c.info.Funcs[o.Func].Recv == obj {
		// A receiver is written before the method, with no `&`.
		return "to change the caller's value, declare the receiver `inout`: `" + o.Name + " inout " + c.typeName(o.Type) + "`; a call of the method is written as before"
	}
	return "to change the caller's value, declare the " + c.what(obj) + " `inout`: `" + o.Name + " inout " + c.typeName(o.Type) + "`; the caller then passes it with `&`"
}

// wrapped reports whether an expression goes through an implicit conversion that stores
// it in a new value: an optional, a result or a union. A value that is lent as an
// interface value is not stored.
func (c *checker) wrapped(node int32) bool {
	for step := c.info.Conv[node]; step != 0; step = c.info.Convs[step].Next {
		if c.info.Convs[step].Kind != ConvInterface {
			return true
		}
	}
	return false
}

// movable reports whether a value of a move type can be taken out of a place: the
// place is a whole local variable or `sink` parameter, or a field of one. When it
// cannot, the second result says what the place is part of, to follow "out of".
func (c *checker) movable(x operand) (bool, string) {
	T := &c.info.Types
	// The innermost step that leaves the variable: an element of a slice, an entry of
	// a map. A field of it is as much inside the collection as the element is.
	inner := c.bare(x.node)
	pointer, cleaned := int32(0), int32(0)
	for {
		n := c.tree.Node(inner)
		if n.Kind == syntax.NodeSelector {
			inner = c.bare(n.A)
		} else if n.Kind == syntax.NodeCall && c.info.Calls[inner].Kind == CallConversion && c.tree.ListLen(n.B) == 1 {
			// A conversion shows the same value under another type: the value is
			// where its operand is.
			inner = c.bare(c.tree.ListAt(n.B, 0))
		} else {
			break
		}
		if t := c.info.TypeOf[inner]; pointer == 0 && t != types.Invalid && T.Under(t) == types.KindPointer {
			pointer = inner // the field is read through this pointer
		}
		if t := c.info.TypeOf[inner]; cleaned == 0 && t != types.Invalid && T.HasCleanup(t) {
			cleaned = inner // the field belongs to a value that is cleaned up as a whole
		}
	}
	part := ""
	if n := c.tree.Node(inner); n.Kind == syntax.NodeIndex && c.info.TypeOf[n.A] != types.Invalid {
		switch T.Under(c.info.TypeOf[n.A]) {
		case types.KindMap:
			part = "the map `" + c.text(n.A) + "`"
		case types.KindArray:
			part = "the array `" + c.text(n.A) + "`"
		default:
			part = "the slice `" + c.text(n.A) + "`"
		}
	}
	if x.root == 0 {
		if part == "" {
			part = "a value that no variable holds"
		}
		return false, part
	}
	o := c.info.Objects[x.root]
	name := "`" + o.Name + "`"
	if o.undecided && o.consumedAt == 0 && c.tree.Node(inner).Kind == syntax.NodeIdent {
		c.info.Objects[x.root].consumedAt = x.node
	}
	if c.captured(x.root) {
		return false, "the variable " + name + ", which the function literal captured"
	}
	switch {
	case o.Func == -1:
		return false, "the package variable " + name
	case o.Borrow && o.From != 0:
		return false, "`" + c.borrowedPlace(o.From) + "`, which " + name + " only borrows"
	case o.Borrow:
		return false, "the place that " + name + " only borrows"
	case o.Param && o.Mode == types.ModeDefault:
		return false, "the " + c.what(x.root) + " " + name + ", which the caller lent"
	case o.Param && o.Mode == types.ModeInout:
		return false, "the " + c.what(x.root) + " " + name + ", which the caller lent for writing"
	case part != "":
		return false, part
	case cleaned != 0:
		return false, "`" + c.text(cleaned) + "`, " + hasCleanup(c.typeName(c.info.TypeOf[cleaned]))
	case x.reach == reachWhole || x.reach == reachField:
		return true, ""
	case x.reach == reachPointee:
		// The value leaves the heap, and the pointer goes with it.
		return true, ""
	case pointer != 0:
		return false, "what `" + c.text(pointer) + "` points at"
	}
	return false, name
}

// hasCleanup is how movable names a value whose fields stay together.
func hasCleanup(name string) string {
	return "whose type `" + name + "` has a cleanup method"
}

// consume checks a value that is stored, given away or returned. A value of a copy
// type is copied. A value of a move type moves: that is fine for a value no variable
// holds, and for a place only when the place may be left without a value. how says
// what happens to the value: "stored in `xs`", "returned".
func (c *checker) consume(x *operand, how string) bool {
	if x.mode == modeInvalid {
		return false
	}
	if (x.mode != modeVar && !x.place) || x.typ == types.Invalid || c.info.Types.IsCopy(x.typ) {
		return true
	}
	ok, from := c.movable(*x)
	if ok {
		return true
	}
	c.cannotMove(*x, how, from)
	x.mode = modeInvalid
	return false
}

// cannotMove reports a value of a move type taken out of a place that cannot be left
// empty, with the three choices of the place table.
func (c *checker) cannotMove(x operand, how string, from string) {
	T := &c.info.Types
	text := c.text(x.node)
	place := c.text(c.bare(x.node))
	o := Object{}
	if x.root != 0 {
		o = c.info.Objects[x.root]
	}
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + text + "` cannot be " + how + ": that would move it out of " + from,
		Primary: diag.Label{Span: c.span(x.node), Text: c.a(x.typ) + " is moved, not copied"},
		Notes:   []string{c.moves(x.typ) + ": each value has one owner, and only a whole local variable or a `sink` parameter can give its value away"},
	}
	if o.Ident != 0 && c.tree.Node(c.bare(x.node)).Kind != syntax.NodeIdent {
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
	}
	lent := o.Param && o.Mode != types.ModeSink && o.Func != -1
	if lent {
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the " + pick(o.Mode == types.ModeInout, "mode `inout`", "default mode") + ", which borrows it from the caller"}}
	}
	help := []string{}
	if c.cloneable(x.typ) && how == capturing {
		help = append(help, "to give the function a copy of its own, make it before the literal and use that inside: `mine := clone("+place+")`")
	} else if c.cloneable(x.typ) {
		help = append(help, "to store a copy of its own, write `clone("+place+")`")
	}
	inLiteral := c.captured(x.root)
	if inLiteral && how == capturing {
		d.Notes = append(d.Notes, "the function literal around this one may be called more than once, so the one inside cannot take over what the one around it captured: the second call would find nothing")
	} else if inLiteral {
		d.Notes = append(d.Notes, "a function literal may be called more than once, so it cannot give away what it captured: the second call would find nothing")
	}
	if strings.Contains(from, "`, whose type `") {
		d.Notes = append(d.Notes, "the cleanup method runs when the owner of the value dies, and it must find every field in place")
	}
	if how == capturing && c.escapesAt != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(c.escapesAt), Text: "the function literal is not only called here: it is stored, returned or given away, so it owns what it captures"})
	}
	switch {
	case inLiteral && how == capturing:
		// The copy made before the literal is the way.
	case inLiteral && T.Under(x.typ) == types.KindOptional:
		help = append(help, "to take the value and leave none behind, write `take(&"+place+")`")
	case inLiteral:
		help = append(help, "to take the value and leave another in its place, write `replace(&"+place+", ...)`")
	case how == capturing && !lent:
		// What the literal uses cannot be moved, so it cannot own it.
	case lent && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent:
		help = append(help, "to take the caller's value over, declare the "+c.what(x.root)+" `sink`")
	case lent && o.Mode == types.ModeDefault && (x.reach == reachField || x.reach == reachPointee):
		// A field of a `sink` parameter can be given away, and so can what it points at.
		help = append(help, "to take the caller's value over, declare the "+c.what(x.root)+" `sink`")
	case how == unwrapping:
		// The form takes out what the value holds: only a borrow leaves it in place.
	case x.root != 0 && o.Func == -1 && !c.starting():
		// A package variable is frozen once the program runs: nothing can be taken out.
	case x.root != 0 && c.locked(x.root):
		// Nothing can be written to the place, so nothing can be left in it.
	case T.Under(x.typ) == types.KindOptional:
		help = append(help, "to take the value and leave none behind, write `take(&"+place+")`")
	default:
		help = append(help, "to take the value and leave another in its place, write `replace(&"+place+", ...)`")
	}
	if how == passingOn {
		help = append(help, "to handle the error where it is, give the `or` a block: inside it, `err` borrows the error")
	}
	d.Help = help
	if (strings.HasPrefix(how, newVariable) || how == unwrapping) && x.node == c.bare(x.node) {
		// A new variable can borrow the value where it is, and so can a form that
		// unwraps it.
		at := c.span(x.node).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to look at the value where it is, borrow it"}}
	}
	if how == unwrapping {
		d.Message = "`" + text + "` cannot be unwrapped as a value: that would move what it holds out of " + from
	}
	c.report(d)
}

// passingOn is what cannotMove is told when `&x or return` would move the error out
// of the place that is borrowed.
const passingOn = "handled by `or return`, which passes its error on"

// newVariable starts what consume is told when the value goes to a variable that the
// statement declares: such a variable can be a borrow.
const newVariable = "stored in the new variable"

// cloneable reports whether `clone` accepts a value of a type: everything but a type
// with a cleanup method or a `nocopy` field, a function value and an interface value.
func (c *checker) cloneable(t types.Type) bool {
	return c.info.Types.Cloneable(t)
}

// ---- Variables that hold dependent values

// local says what a new local variable is, by the value it is declared from: an owner,
// a window or a borrow.
type local struct {
	window bool
	borrow bool
	ro     bool  // nothing can be written through it
	open   bool  // a window given without `&`: to write through when the function does
	lit    int32 // the function literal it is declared from, plus one
	bound  int32 // the method value it is declared from, plus one
}

// cut finds, in a place that is written or lent, a window that is written where it is
// used and without `&`: the `xs[0:2]` of `xs[0:2][0]`. Such a window is one to read
// through, like a variable declared `w := xs[0:2]`. The window that the place itself
// is, as in `&xs[0:2]`, is not one of them. It returns 0 when there is none.
func (c *checker) cut(node int32) int32 {
	node = c.bare(node)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.bare(n.A)
	}
	for top := true; node != 0; top = false {
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeSlice && !top:
			return node
		case n.Kind == syntax.NodeSlice || n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeSelector:
			node = c.bare(n.A)
		case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			node = c.bare(n.A)
		default:
			return 0
		}
	}
	return 0
}

// sealed reports whether nothing may be written through a place: its variable is
// locked, or the place goes through a window that was made without `&`.
func (c *checker) sealed(root int32, node int32) bool {
	return c.locked(root) || c.cut(node) != 0
}

// cutWritten reports a write through a window that is written where it is used.
func (c *checker) cutWritten(node int32, cut int32, action string) {
	window := "`" + c.text(cut) + "`"
	c.report(diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but " + window + " is a read only window",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what the window only reads"},
		Related: []diag.Label{{Span: c.span(cut), Text: window + " is a window made without `&`"}},
		Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use the slice while it is alive"},
		Help:    []string{"give the window a name and write through that: `w := &" + c.text(cut) + "`"},
	})
}

// locked reports whether nothing may be written through a variable: a parameter or
// receiver of a move type in the default mode, or a local that depends on something
// that cannot be written.
func (c *checker) locked(obj int32) bool {
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	return c.readOnly(obj) || ((o.Borrow || o.Window) && o.ReadOnly) || c.settled(obj)
}

// settled reports whether a variable is a package variable that the code being checked
// can no longer write: every package variable is frozen when initialization ends.
func (c *checker) settled(obj int32) bool {
	o := c.info.Objects[obj]
	return o.Kind == ObjVar && o.Func == -1 && !c.starting()
}

// wrote records that the function writes through a variable. A local borrow or a
// window that is written through is exclusive.
func (c *checker) wrote(obj int32, node int32) {
	if obj == 0 {
		return
	}
	o := c.info.Objects[obj]
	if (o.Borrow || o.undecided || o.open) && o.writtenAt == 0 {
		c.info.Objects[obj].writtenAt = node
	}
	if o.Borrow || o.Window || o.undecided {
		c.info.Objects[obj].Written = true
	}
	if o.Borrow {
		// The write reaches what the variable borrows, so the variable is of use.
		c.info.Objects[obj].Used = true
	}
	// A write through a borrow or a window of a package variable writes the variable.
	for root, n := obj, 0; root != 0 && n < 64; n++ {
		at := c.info.Objects[root]
		if at.Kind == ObjVar && at.Func == -1 {
			c.wroteGlobal(node, root)
			break
		}
		root = at.Source
	}
}

// seenFrom reports whether the value a borrow is declared from is `&x.(I)` for a set
// of methods I, alone or before `or`: the variable is then an interface value that is
// lent what the assertion found, not a place.
func (c *checker) seenFrom(value int32) bool {
	if value == 0 {
		return false
	}
	n := c.tree.Node(c.strip(value))
	if n.Kind == syntax.NodeOr {
		n = c.tree.Node(c.strip(n.A))
	}
	if n.Kind != syntax.NodeUnary || n.Op != syntax.And {
		return false
	}
	n = c.tree.Node(c.strip(n.A))
	if n.Kind == syntax.NodeOr {
		// The `&` stands before the whole of `x.(I) or ...`.
		n = c.tree.Node(c.strip(n.A))
	}
	if n.Kind != syntax.NodeTypeAssert || n.B == 0 {
		return false
	}
	t := c.info.TypeOf[n.B]
	return t != types.Invalid && c.info.Types.IsDynamic(t)
}

// bound is a borrow or a window, and a variable it was given a part of to stand for.
type bound struct {
	borrow int32
	source int32
	at     int32 // the value the borrow was given, when an assignment gave it
}

// spreadWrites marks as written through every borrow and window that a borrow which is
// written through was made from: `cur = &*next` with a `cur` that is assigned through
// writes to what `next` borrows. It runs when every function has been checked, since a
// write may come after the borrow it reaches.
func (c *checker) spreadWrites() {
	reach := func(borrow int32, source int32) bool {
		if borrow == 0 || source == 0 {
			return false
		}
		b, s := c.info.Objects[borrow], c.info.Objects[source]
		if !b.Written || s.Written || !(s.Borrow || s.Window) {
			return false
		}
		c.info.Objects[source].Written = true
		return true
	}
	for changed := true; changed; {
		changed = false
		for i, o := range c.info.Objects {
			if (o.Borrow || o.Window) && reach(int32(i), o.Source) {
				changed = true
			}
		}
		for _, b := range c.binds {
			if reach(b.borrow, b.source) {
				changed = true
			}
		}
	}
}

// rooted checks that what a variable is to borrow outlives the statement: a temporary
// does not. name is the variable when it is declared here from `&value`: it can then
// hold the value itself.
func (c *checker) rooted(x operand, value int32, window bool, name string) bool {
	if x.root != 0 {
		return true
	}
	d := diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + c.text(value) + "` refers to a value that is gone when the statement ends",
		Primary: diag.Label{Span: c.span(value), Text: "no variable holds what this " + pick(window, "is a window of", "borrows")},
		Notes:   []string{"a value that no variable holds lives until the end of its statement: a borrow of it can be passed to a call of that statement, and cannot be kept in a variable"},
	}
	if name == "" {
		d.Help = []string{"give the value a name first, and " + pick(window, "take the window from", "borrow") + " that variable"}
	} else {
		operand := c.operandOf(value)
		d.Primary.Text = "no variable holds what this borrows"
		d.Fixes = []diag.Fix{{Span: c.ampSpan(operand), Replacement: "", Text: "remove the `&`, and `" + name + "` holds the value itself"}}
		if c.tree.Node(c.bare(operand)).Kind == syntax.NodeCompositeLit {
			d.Help = []string{"for a value that lives on the heap, write `new(" + c.text(operand) + ")`, which has the type `*" + c.typeName(x.typ) + "`"}
		}
	}
	c.report(d)
	return false
}

// initial checks the value a new local variable is declared from, and says what kind
// of variable that makes. With typed set the declaration names a type, and a constant
// keeps its kind until it is assigned to that type.
func (c *checker) initial(value int32, name string, typed bool) (operand, local) {
	T := &c.info.Types
	if c.isBorrow(value) {
		x := c.borrowed(value)
		if x.mode == modeInvalid {
			return x, local{}
		}
		if x.dropped {
			return x, local{} // a value the variable owns
		}
		window := T.Under(x.typ) == types.KindSlice
		if !c.rooted(x, value, window, name) {
			return invalid(), local{}
		}
		// A borrow of a slice is a window, and what can be done through a borrow is
		// what can be done to the place it was made from.
		return x, local{borrow: !window, window: window, ro: c.sealed(x.root, value)}
	}
	c.expect(value, useHeld)
	self := c.selfName
	if c.tree.Node(c.strip(value)).Kind == syntax.NodeFuncLit {
		c.selfName = name
	}
	c.heldLit, c.heldBound = 0, 0
	x := c.expr(value)
	lit, bound := c.heldLit, c.heldBound
	c.useNode, c.heldLit, c.heldBound, c.selfName = 0, 0, 0, self
	if typed && x.mode == modeNone {
		return x, local{} // `none`, for the type the declaration names
	}
	c.single(&x)
	if !typed {
		c.defaultType(&x)
	}
	if x.mode == modeInvalid {
		return x, local{}
	}
	if x.window && T.Under(x.typ) == types.KindSlice {
		if !c.rooted(x, value, true, "") {
			return invalid(), local{}
		}
		if _, seen := c.kept[x.lent]; x.lent != 0 && !seen && c.tree.Node(c.bare(value)).Kind == syntax.NodeIdent {
			c.kept[x.lent] = c.span(value)
		}
		return x, local{window: true, ro: x.ro, open: !x.ro}
	}
	if !c.consume(&x, newVariable+" `"+name+"`") {
		return invalid(), local{}
	}
	return x, local{lit: lit, bound: bound}
}

// variable declares a local variable of a kind. from is the value it is declared from,
// and root the variable that value is part of.
func (c *checker) variable(ident int32, t types.Type, kind local, from int32, root int32) int32 {
	obj := c.add(Object{Kind: ObjVar, Name: c.tree.Name(ident), Type: t, Ident: ident, Func: c.fn, Window: kind.window, Borrow: kind.borrow, ReadOnly: kind.ro, open: kind.open, From: from, Source: root, Lit: kind.lit, Bound: kind.bound, state: resolved})
	c.declare(obj)
	c.info.TypeOf[ident] = t
	if kind.borrow {
		c.standsFor(obj, from)
	}
	return obj
}

// standsFor records, for a borrow that is given `&v` with a variable v, that it stands
// for v itself. The variable a borrow is made from is otherwise the one at the root of
// the place, which for a borrow of a borrow is the first of them.
func (c *checker) standsFor(obj int32, value int32) {
	if value == 0 || !c.isBorrow(value) {
		return
	}
	inner := c.bare(c.operandOf(value))
	if c.tree.Node(inner).Kind != syntax.NodeIdent {
		return
	}
	if source := c.info.Ref[inner]; source != 0 && source != obj {
		c.binds = append(c.binds, bound{borrow: obj, source: source})
	}
}

// frozenLocal reports a write through a local that depends on something read only.
func (c *checker) frozenLocal(node int32, root int32, action string) {
	o := c.info.Objects[root]
	// The write is what the variable was for: it is not reported as unused as well.
	c.info.Objects[root].Used = true
	is := "is a read only window"
	if o.Borrow {
		is = "is a borrow that cannot be written through"
	}
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but `" + o.Name + "` " + is,
		Primary: diag.Label{Span: c.span(node), Text: "this would change what `" + o.Name + "` only reads"},
	}
	switch {
	case c.locked(o.Source):
		so := c.info.Objects[o.Source]
		what := "`" + so.Name + "`, which is read only"
		if c.settled(o.Source) {
			what = "the package variable `" + so.Name + "`, which is read only once the package is initialized"
		}
		if so.Param {
			what = "the " + c.what(o.Source) + " `" + so.Name + "`, which the caller lent for reading"
		}
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` " + pick(o.Borrow, "borrows from ", "is a window of ") + what}}
		d.Notes = []string{"what can be done through a borrow or a window is what can be done to the place it was made from"}
		if so.Param && so.Mode == types.ModeDefault {
			d.Help = []string{"to change what the caller lent, declare the " + c.what(o.Source) + " `" + so.Name + "` in the mode `inout`"}
		}
		if c.settled(o.Source) {
			d.Help = []string{"a package variable is written in the body of an `init` function; state that changes while the program runs belongs in a local variable, passed with `&` to the functions that change it"}
		}
	case o.From != 0 && c.cut(o.From) != 0:
		cut := c.cut(o.From)
		window := "`" + c.text(cut) + "`"
		d.Related = []diag.Label{{Span: c.span(cut), Text: "`" + o.Name + "` is made through " + window + ", a window made without `&`"}}
		d.Notes = []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use the slice while it is alive"}
		d.Help = []string{"give the window a name and make `" + o.Name + "` through that: `" + pick(o.Name == "w", "part", "w") + " := &" + c.text(cut) + "`"}
	case o.Window && o.From != 0:
		d.Related = []diag.Label{{Span: c.span(o.From), Text: "`" + o.Name + "` is a window made without `&`"}}
		d.Notes = []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use the slice while it is alive"}
		if inner := c.bare(o.From); c.tree.Node(inner).Kind == syntax.NodeSlice {
			at := c.span(o.From).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "make the window with `&`"}}
		}
	default:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
	}
	c.report(d)
}

// escapes reports a window that is put where only a value that owns its storage may
// go. how says what happens to it: "returned", "stored in a literal".
func (c *checker) escapes(x operand, how string) {
	T := &c.info.Types
	text := c.text(x.node)
	owner := "another value"
	root := x.root
	for root != 0 && c.info.Objects[root].Window && c.info.Objects[root].Source != 0 {
		root = c.info.Objects[root].Source
	}
	lent := false
	if root != 0 {
		owner = "`" + c.info.Objects[root].Name + "`"
		if o := c.info.Objects[root]; o.Param && o.Mode != types.ModeSink {
			lent = true
			if T.Under(o.Type) == types.KindSlice {
				owner = "the caller of this function"
			}
		}
	}
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: "`" + text + "` is a window and cannot be " + how,
		Primary: diag.Label{Span: c.span(x.node), Text: "this refers to elements that " + owner + " owns"},
		Notes:   []string{"a window borrows part of a slice or an array: it can be read, passed as an argument and held in a local variable, but it is never returned, given away, or stored in a struct, a slice, a map or a package variable, since it must not outlive what it borrows from"},
	}
	if inner := c.bare(x.node); c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 {
		if o := c.info.Objects[c.info.Ref[inner]]; o.Window && !o.Param {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` holds a window"}}
		}
	}
	if how == "returned" && lent {
		d.Notes = append(d.Notes, "a function that returns a window of what it was lent says so in its signature with `from`, which arrives with a later version of cb")
	}
	if c.cloneable(T.Elem(x.typ)) {
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: "clone(" + c.tree.Text(x.node) + ")", Text: "to keep the elements, copy them into a slice of their own"}}
	}
	c.report(d)
}

// kindMismatch reports a value of one kind assigned to a variable of the other: a
// variable holds a value it owns, or a window, for its whole life.
func (c *checker) kindMismatch(l int32, obj int32, x operand, value int32) {
	o := c.info.Objects[obj]
	d := diag.Diagnostic{Code: diag.OwnerOrWindow}
	if o.Window {
		d.Message = "`" + o.Name + "` holds a window, and `" + c.text(value) + "` is a slice that owns its elements"
		d.Primary = diag.Label{Span: c.span(value), Text: "nothing would own this slice"}
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` holds a window"}}
		d.Notes = []string{"a variable holds a value it owns, or a window, for its whole life: an owner frees its elements when it dies, and a window never does"}
		if x.mode == modeVar && x.root != 0 && c.tree.Node(c.bare(value)).Kind != syntax.NodeCall {
			end := c.span(value).End
			d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "[:]", Text: "to look at `" + c.text(value) + "` through `" + o.Name + "`, take a window of it"}}
		} else {
			d.Help = []string{"store the slice in a variable of its own, and take a window of that"}
		}
	} else {
		d.Message = "`" + o.Name + "` owns its elements, and `" + c.text(value) + "` is a window"
		d.Primary = diag.Label{Span: c.span(value), Text: "this refers to elements that something else owns"}
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared as an owner"}}
		d.Notes = []string{"a variable holds a value it owns, or a window, for its whole life: an owner frees its elements when it dies, and a window never does"}
		if c.cloneable(c.info.Types.Elem(x.typ)) {
			d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: "clone(" + c.tree.Text(value) + ")", Text: "to keep the elements, copy them into a slice of their own"}}
		}
		d.Help = []string{"to look at the elements without a copy, declare a new variable for the window"}
	}
	_ = l
	c.report(d)
}

// rebind checks an assignment that gives a local another value to depend on: a borrow
// that is given another place with `&`, and a variable that holds a window. It reports
// whether the assignment was one; an assignment that writes through a borrow is not.
func (c *checker) rebind(l int32, r int32) bool {
	T := &c.info.Types
	inner := c.strip(l)
	if c.tree.Node(inner).Kind != syntax.NodeIdent || c.tree.Name(inner) == "_" {
		return false
	}
	obj := c.lookup(c.tree.Name(inner))
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	if c.lentSlice(obj) && c.windowLike(r) {
		return c.rebindParameter(l, r, obj)
	}
	if o.Kind != ObjVar || o.Func == -1 || o.Param || o.Type == types.Invalid || !(o.Borrow || o.Window || o.undecided) {
		return false
	}
	if o.Borrow && !c.isBorrow(r) {
		return false // the value is written through the borrow
	}
	c.lhs(l)
	name := "`" + o.Name + "`"
	if c.captured(obj) && !o.undecided {
		if c.isBorrow(r) {
			c.borrowed(r)
		} else {
			c.expr(r)
		}
		c.reboundInLiteral(l, obj)
		return true
	}
	if c.isBorrow(r) {
		x := c.borrowed(r)
		if x.mode == modeInvalid || x.dropped {
			return true
		}
		if c.captured(obj) {
			c.reboundInLiteral(l, obj)
			return true
		}
		window := T.Under(x.typ) == types.KindSlice
		if !c.rooted(x, r, window, "") {
			return true
		}
		if w := c.way(x, o.Type); w.state != wayFound || len(w.steps) != 0 {
			y := x
			y.node = c.operandOf(r)
			c.wrongType(y.node, c.kindOf(y), c.describe(y), o.Type, "variable "+name, o.Ident, false)
			return true
		}
		ro := c.sealed(x.root, r)
		c.binds = append(c.binds, bound{borrow: obj, source: x.root, at: r}, bound{borrow: obj, source: o.Source})
		c.standsFor(obj, r)
		switch {
		case o.Borrow && ro && !o.ReadOnly && o.writtenAt != 0:
			c.report(diag.Diagnostic{
				Code:    diag.ReadOnly,
				Message: name + " is written through, and `" + c.text(c.operandOf(r)) + "` cannot be written",
				Primary: diag.Label{Span: c.span(r), Text: "this place is read only"},
				Related: []diag.Label{{Span: c.span(o.writtenAt), Text: name + " is written through here"}},
				Notes:   []string{"a borrow that the function writes through borrows only places that can be written, wherever in the function it is given them"},
				Help:    []string{"declare a second variable for the borrow that only reads"},
			})
		case o.Borrow && ro:
			c.info.Objects[obj].ReadOnly, c.info.Objects[obj].Source = true, x.root
		case o.Borrow:
		case o.undecided:
			c.decide(obj, local{window: true, ro: ro}, r, x.root)
		case ro && !o.ReadOnly && o.open:
			c.narrowed = append(c.narrowed, narrowing{window: obj, value: r, root: x.root})
		case ro && !o.ReadOnly:
			c.readOnlyWindow(obj, r, x.root)
		}
		return true
	}
	value := c.strip(r)
	if c.tree.Node(value).Kind == syntax.NodeCall {
		c.appendFor, c.appendTo = value, l
	}
	x := c.expr(r)
	c.appendFor, c.appendTo = 0, 0
	before := x
	c.assign(&x, o.Type, "variable "+name, o.Ident)
	if x.mode == modeInvalid {
		return true
	}
	if _, seen := c.kept[before.lent]; before.lent != 0 && !seen && c.tree.Node(c.bare(r)).Kind == syntax.NodeIdent {
		c.kept[before.lent] = c.span(r)
	}
	if !(before.window && T.Under(before.typ) == types.KindSlice) {
		// A slice that owns its elements.
		if o.undecided {
			c.info.Objects[obj].undecided = false
			c.given(before, &x, "stored in "+name)
			return true
		}
		c.kindMismatch(l, obj, before, r)
		return true
	}
	if c.captured(obj) {
		c.reboundInLiteral(l, obj)
		return true
	}
	if !c.rooted(before, r, true, "") {
		return true
	}
	// What is written through this variable is written through the window it is
	// given, wherever in the function that happens.
	c.binds = append(c.binds, bound{borrow: obj, source: before.root, at: r})
	switch {
	case o.undecided:
		c.decide(obj, local{window: true, ro: before.ro, open: !before.ro}, r, before.root)
	case before.ro && !o.ReadOnly && o.open:
		c.narrowed = append(c.narrowed, narrowing{window: obj, value: r, root: before.root})
	case before.ro && !o.ReadOnly:
		c.readOnlyWindow(obj, r, before.root)
	}
	return true
}

// narrowing is a read only window that is given to a variable which holds a window
// and may be written through (`rest := w` with `w inout []T`, then `rest = rest[1:]`).
// The variable is a read only window when the function writes through it nowhere, and
// the assignment is then right; that is known when every function has been checked.
type narrowing struct {
	window int32 // the variable
	value  int32 // the read only window it is given
	root   int32 // the variable that window is part of
}

// narrowedWindows reports the read only windows that were given to variables which
// the function writes through.
func (c *checker) narrowedWindows() {
	for _, n := range c.narrowed {
		if c.info.Objects[n.window].Written {
			c.readOnlyWindow(n.window, n.value, n.root)
		}
	}
}

// lentSlice reports whether a variable is a slice parameter or receiver in the default
// mode: a read only window of what the caller lent, in a header that is the callee's
// own.
func (c *checker) lentSlice(obj int32) bool {
	o := c.info.Objects[obj]
	return o.Kind == ObjVar && o.Param && o.Func != -1 && o.Mode == types.ModeDefault && o.Type != types.Invalid && c.info.Types.Under(o.Type) == types.KindSlice
}

// windowLike reports whether an expression is written as a window or as a variable:
// `p[a:b]`, `rest`. Everything else that is assigned to a slice parameter is reported
// as a write to something read only.
func (c *checker) windowLike(r int32) bool {
	n := c.tree.Node(c.strip(r))
	return n.Kind == syntax.NodeSlice || n.Kind == syntax.NodeIdent
}

// selfWindow is an assignment that gives a slice parameter a window held in a local
// variable. The variable must be a window of the parameter and of nothing else,
// wherever in the function it is given its windows, so it is checked when every
// function has been.
type selfWindow struct {
	param  int32
	local  int32
	target int32
	value  int32
}

// rebindParameter checks `p = r` for a slice parameter in the default mode. The
// parameter is the callee's own header, so it may be given another window of itself:
// nothing the caller sees changes. It may not be given a window of anything else: the
// parameter stands for what the caller lent under that name.
func (c *checker) rebindParameter(l int32, r int32, obj int32) bool {
	T := &c.info.Types
	o := c.info.Objects[obj]
	c.lhs(l)
	x := c.expr(r)
	if x.mode == modeInvalid {
		return true
	}
	before := x
	c.assign(&x, o.Type, c.what(obj)+" `"+o.Name+"`", o.Ident)
	if x.mode == modeInvalid {
		return true
	}
	if c.captured(obj) {
		c.reboundInLiteral(l, obj)
		return true
	}
	if inner := c.bare(r); c.tree.Node(inner).Kind == syntax.NodeIdent && before.root != 0 && c.info.Objects[before.root].undecided {
		// A variable that was declared without a value and is given its windows
		// further down: what it holds is known when the function has been checked.
		c.selfWindows = append(c.selfWindows, selfWindow{param: obj, local: before.root, target: l, value: r})
		return true
	}
	if !(before.window && T.Under(before.typ) == types.KindSlice) || before.root == 0 {
		c.notOfItself(l, r, obj, 0, 0)
		return true
	}
	if before.root == obj {
		return true
	}
	if s := c.info.Objects[before.root]; s.Kind == ObjVar && s.Func != -1 && !s.Param && s.Window {
		c.selfWindows = append(c.selfWindows, selfWindow{param: obj, local: before.root, target: l, value: r})
		return true
	}
	c.notOfItself(l, r, obj, before.root, 0)
	return true
}

// notOfItself reports a slice parameter in the default mode that is given something
// else than a window of itself. other is the variable the value is a window of, when
// there is one, and at is where a local window was given it.
func (c *checker) notOfItself(l int32, r int32, obj int32, other int32, at int32) {
	o := c.info.Objects[obj]
	what := c.what(obj)
	value := c.strip(r)
	written := c.text(value)
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: "the " + what + " `" + o.Name + "` can be given another window of itself, and `" + written + "` is not one",
		Primary: diag.Label{Span: c.span(r), Text: "not a window of `" + o.Name + "`"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode: a read only window of what the caller lent"}},
		Notes:   []string{"`" + o.Name + "` stands for the slice the caller lent under that name; the function may move its ends, as in `" + o.Name + " = " + o.Name + "[1:]`, and may not make it stand for another slice"},
	}
	named := c.tree.Node(value).Kind == syntax.NodeIdent
	if other != 0 {
		of := c.info.Objects[other].Name
		if !named {
			of = c.text(c.strip(c.tree.Node(value).A))
		}
		d.Primary.Text = "a window of `" + of + "`"
		if at != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: "`" + written + "` is given a window of `" + of + "` here"})
		}
	}
	if named {
		d.Help = []string{"use `" + written + "` itself where its elements are needed, and leave `" + o.Name + "` as it is"}
	} else {
		d.Help = []string{"to look at other elements, declare a variable for the window: `rest := " + written + "`"}
	}
	c.report(d)
}

// ofParameter checks the windows that slice parameters were given through local
// variables: each variable holds windows of that parameter alone. It runs when every
// function has been checked, since a variable may be given another window after the
// assignment that uses it.
func (c *checker) ofParameter() {
	for _, w := range c.selfWindows {
		if !c.info.Objects[w.local].Window {
			// The variable never held a window: it owns a slice, or nothing.
			c.notOfItself(w.target, w.value, w.param, 0, 0)
			continue
		}
		seen := map[int32]bool{}
		other, at := c.strayed(w.local, w.param, seen)
		if other != 0 {
			c.notOfItself(w.target, w.value, w.param, other, at)
		}
	}
}

// strayed follows what a local window was made from, and returns the first variable
// that is not the parameter, with the place where the window of it was given; 0 when
// every window comes from the parameter.
func (c *checker) strayed(local int32, param int32, seen map[int32]bool) (int32, int32) {
	if seen[local] {
		return 0, 0
	}
	seen[local] = true
	sources := []bound{}
	if s := c.info.Objects[local].Source; s != 0 {
		sources = append(sources, bound{borrow: local, source: s})
	}
	for _, b := range c.binds {
		if b.borrow == local && b.source != 0 {
			sources = append(sources, b)
		}
	}
	for _, b := range sources {
		if b.source == param {
			continue
		}
		s := c.info.Objects[b.source]
		if s.Kind == ObjVar && s.Func != -1 && !s.Param && s.Window {
			if other, at := c.strayed(b.source, param, seen); other != 0 {
				return other, at
			}
			continue
		}
		return b.source, b.at
	}
	return 0, 0
}

// reboundInLiteral reports a borrow or a window of the function around a literal that
// the literal gives something else to refer to. What a borrow refers to must outlive
// it, and that is checked in the function that declares it: the literal may run when
// what it names here is gone.
func (c *checker) reboundInLiteral(l int32, obj int32) {
	o := c.info.Objects[obj]
	name := "`" + o.Name + "`"
	what, other, help := "a borrow", "another place", "to write the value that "+name+" borrows, assign without `&`"
	if !o.Borrow {
		what, other, help = "a window", "other elements", "to look at other elements inside the literal, declare a window there: `mine := ...`"
	}
	c.report(diag.Diagnostic{
		Code:    diag.CaptureRebound,
		Message: name + " is " + what + " of the function around this literal, and cannot be given " + other + " inside it",
		Primary: diag.Label{Span: c.span(l), Text: "this would change what " + name + " refers to"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is declared here, outside the function literal"}},
		Notes:   []string{"what " + what + " refers to must outlive it, and cb checks that in the function that declares it; a function literal runs when it is called, which that check cannot follow"},
		Help:    []string{help, "or give " + name + " its new value in the function that declares it, with what the literal returns"},
	})
}

// readOnlyWindow reports a window to read through that is assigned to a variable
// whose window the function writes through.
func (c *checker) readOnlyWindow(obj int32, r int32, root int32) {
	o := c.info.Objects[obj]
	name := "`" + o.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: name + " is a window to write through, and `" + c.text(r) + "` is a read only window",
		Primary: diag.Label{Span: c.span(r), Text: "nothing can be written through this"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is declared as a window to write through"}},
		Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use the slice while it is alive"},
	}
	switch {
	case c.locked(root):
		so := c.info.Objects[root]
		d.Related = append(d.Related, diag.Label{Span: c.span(so.Ident), Text: "`" + so.Name + "` is read only"})
		d.Help = []string{"declare a second variable for the window that is only read"}
	case c.tree.Node(c.bare(r)).Kind == syntax.NodeSlice && !c.isBorrow(r):
		at := c.span(r).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "make the window with `&`"}}
	}
	if o.open {
		// A window that was given without `&`: it is one to write through because the
		// function writes through it, here or through a window made of it.
		d.Message = name + " is written through, and `" + c.text(r) + "` is a read only window"
		from := "a slice that can be written, without `&`"
		if o.From != 0 && c.tree.Node(c.bare(o.From)).Kind == syntax.NodeIdent {
			from = "`" + c.text(o.From) + "` without `&`, and `" + c.text(o.From) + "` can be written"
		}
		d.Notes = append(d.Notes, name+" was given "+from+": such a variable holds a window to write through when the function writes through it anywhere, and a read only window otherwise")
		switch via := c.writtenVia(obj); {
		case o.writtenAt != 0:
			d.Related[0] = diag.Label{Span: c.span(o.writtenAt), Text: name + " is written through here"}
		case via != 0:
			// The write is made through another variable, which holds what this one
			// held when it was made: a window with `&` here would take it away from
			// that variable.
			vo := c.info.Objects[via]
			d.Related[0] = diag.Label{Span: c.span(vo.Ident), Text: "`" + vo.Name + "` is made from " + name + ", and is written through"}
			d.Fixes = []diag.Fix{}
			d.Help = []string{"declare a second variable for the window that is only read"}
		}
	}
	c.report(d)
}

// decide makes a variable that was declared without a value a window, at its first
// assignment. What the function did with it before must fit a window too.
func (c *checker) decide(obj int32, kind local, from int32, root int32) {
	o := c.info.Objects[obj]
	o.undecided, o.Window, o.ReadOnly, o.open, o.From, o.Source = false, true, kind.ro, kind.open, from, root
	if o.Written {
		// What was written through the variable before this point in the text went
		// to elements another variable owns, so the variable is of use.
		o.Used = true
	}
	c.info.Objects[obj] = o
	name := "`" + o.Name + "`"
	switch {
	case o.consumedAt != 0:
		c.report(diag.Diagnostic{
			Code:    diag.DependentEscapes,
			Message: name + " holds a window, so it cannot be given away",
			Primary: diag.Label{Span: c.span(o.consumedAt), Text: name + " is given away here"},
			Related: []diag.Label{{Span: c.span(from), Text: "and it is assigned a window here"}},
			Notes:   []string{"a variable holds a value it owns, or a window, for its whole life; a window is never returned, given away or stored, since it must not outlive what it borrows from"},
			Help:    []string{"to keep the elements, copy them into a slice of their own: `clone(" + c.text(from) + ")`"},
		})
	case o.writtenAt != 0 && kind.ro:
		d := diag.Diagnostic{
			Code:    diag.ReadOnly,
			Message: name + " is written through, and `" + c.text(from) + "` is a read only window",
			Primary: diag.Label{Span: c.span(from), Text: "nothing can be written through this"},
			Related: []diag.Label{{Span: c.span(o.writtenAt), Text: name + " is written through here"}},
			Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use the slice while it is alive"},
		}
		if c.tree.Node(c.bare(from)).Kind == syntax.NodeSlice && !c.locked(root) {
			at := c.span(from).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "make the window with `&`"}}
		}
		c.report(d)
	}
}

// writtenVia returns a borrow or a window that was made from a variable and that the
// function writes through, or 0.
func (c *checker) writtenVia(obj int32) int32 {
	for i, o := range c.info.Objects {
		if (o.Borrow || o.Window) && o.Written && o.Source == obj && int32(i) != obj {
			return int32(i)
		}
	}
	for _, b := range c.binds {
		if b.source == obj && b.borrow != obj && c.info.Objects[b.borrow].Written {
			return b.borrow
		}
	}
	return 0
}
