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

// wholeSlice checks `inout var` on a parameter or a receiver: the type is a slice, or
// an interface type, whose `inout` without the word lends the caller's value under the
// interface and not the caller's variable. what is "parameter" or "receiver", name the
// name it was given, or nothing. from and to are where the mode stands. It reports
// whether the mark holds.
func (c *checker) wholeSlice(t types.Type, what string, name string, from int, to int) bool {
	T := &c.info.Types
	if t == types.Invalid {
		return false
	}
	c.resolveNamed(t)
	if T.Kind(t) == types.KindNamed && T.Underlying(t) == types.Invalid {
		// A type that is being declared, and names itself in its own declaration, as
		// an interface type does in a method it lists: what it is declared as is
		// known when the declarations are done, and the question is asked then.
		c.wholesAsked = append(c.wholesAsked, wholeAsked{t: t, what: what, name: name, from: from, to: to})
		return true
	}
	if T.Under(t) == types.KindSlice || T.LendsUnder(t) || T.CalledUnder(t) {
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
		Message: "`inout var` is for a slice, an interface type or a function type, and " + subject + " is " + c.a(t),
		Primary: diag.Label{Span: word, Text: "`inout` lends the variable already"},
		Notes:   []string{"`inout` lends a value of any other type as the variable that holds it, and the function may assign it as a whole. A slice and an interface value need `var` for that: an `inout` slice without it is a window, which may be a part of the caller's slice, and an `inout` interface value without it holds the caller's value where it is, which may be of any type that implements the interface"},
		Fixes:   []diag.Fix{{Span: at, Replacement: "", Text: "remove `var`"}},
	}
	if T.Under(t) == types.KindParam {
		// A type parameter whose set has no one underlying type: `inout` lends the
		// variable whatever the type stands for, a slice included.
		name := c.typeName(t)
		d.Message = "`inout var` is for a type that is known to be a slice, an interface type or a function type, and " + subject + " is " + c.a(t)
		d.Notes = []string{"`inout " + name + "` lends the variable for every type `" + name + "` may stand for, and the function may assign it as a whole: a caller with a slice lends the variable that owns it, as `inout var` asks for a slice type that is written out", "only a type parameter whose constraint gives every type one underlying type that is a slice, as `~[]int` does, has the two forms of a slice: `inout` for a window and `inout var` for the variable"}
		if label, ok := c.declaredParam(t); ok {
			d.Related = append(d.Related, label)
		}
	}
	if T.IsUnion(t) {
		// A closed union is written as an interface and held as a value.
		d.Message = "`inout var` is for a slice, an interface type or a function type, and " + subject + " is " + c.a(t) + ", which is a closed union"
		d.Notes = []string{"a value of a closed union is kept in the variable itself, as a struct is: `inout` lends that variable, and the function may assign it as a whole. Every other interface type is different: a caller may lend a value of any type that fits it, so `var` is what asks for a variable of the interface type itself"}
	}
	c.report(d)
	return false
}

// wholeAsked is an `inout var` on a type that was still being declared where the word
// was read.
type wholeAsked struct {
	t        types.Type
	what     string
	name     string
	from, to int
}

// wholesLate asks wholeSlice again for the types that were being declared.
func (c *checker) wholesLate() {
	asked := c.wholesAsked
	c.wholesAsked = []wholeAsked{}
	for _, w := range asked {
		if c.info.Types.Underlying(w.t) != types.Invalid {
			if len(c.fileScopes) > 0 {
				c.enterFile(int32(c.tree.File.Index(w.from)))
			}
			c.wholeSlice(w.t, w.what, w.name, w.from, w.to)
		}
	}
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

// unwrapped returns the text of `&x.(T)` or of `&x or { ... }` for a message, with the
// block of the second cut short.
func (c *checker) unwrapped(amp int32) string {
	return "&" + c.unwrappedText(c.tree.Node(c.strip(amp)).A)
}

// borrowThroughLocal rewords what was reported, from a position of the list on, for
// an argument that unwraps a value which cannot be taken out of where it is, as in
// `size(a.(Stack) or { ... })` with `a` lent to this function. The fix that puts `&`
// before the operand is right for the value of a new variable; an argument for a
// parameter that only reads takes no `&`, so the way is a local variable. owns is set for
// a `sink` parameter and for a call that a goroutine makes, which a borrow is not given to.
func (c *checker) borrowThroughLocal(arg int32, from int, owns bool) {
	kind := c.tree.Node(c.strip(arg)).Kind
	if kind != syntax.NodeOr && kind != syntax.NodeTypeAssert {
		return
	}
	for i := from; i < len(c.diags); i++ {
		d := c.diags[i]
		switch last := len(d.Help) - 1; {
		case d.Code != diag.MovedOutOfPlace:
			continue
		case len(d.Fixes) == 1 && d.Fixes[0].Replacement == "&":
			c.diags[i].Fixes = []diag.Fix{}
		case last >= 0 && strings.HasPrefix(d.Help[last], throughVariable):
			others := []string{}
			others = append(others, d.Help[:last]...)
			c.diags[i].Help = others
		default:
			continue
		}
		if owns {
			continue
		}
		c.diags[i].Help = append(c.diags[i].Help, "to lend the call the value where it is, declare a local variable for the borrow before the call, `v := &"+c.unwrappedText(arg)+"`, and pass `v`")
	}
}

// unwrappedText returns the text of `x.(T)` or of `x or { ... }` for a message, with
// the block of the second cut short.
func (c *checker) unwrappedText(node int32) string {
	inner := c.strip(node)
	if n := c.tree.Node(inner); n.Kind == syntax.NodeOr {
		if left := c.tree.Node(n.C).Kind; left == syntax.NodeReturn || left == syntax.NodeBreak || left == syntax.NodeContinue {
			return c.text(n.A) + " or " + c.text(n.C)
		}
		return c.text(n.A) + " or { ... }"
	}
	return c.text(node)
}

// borrowToOwner reports `x = &y.(T) or { ... }` where `x` is a variable that owns its
// value: an owner is not given a borrow. value is the `&` expression, which is checked
// as the borrow it is, so that its own mistakes are reported in place of this one.
func (c *checker) borrowToOwner(obj int32, value int32) {
	before := len(c.diags)
	x := c.borrowed(value)
	if len(c.diags) > before || x.mode == modeInvalid {
		return
	}
	o := c.info.Objects[obj]
	text := c.unwrapped(value)
	d := diag.Diagnostic{
		Code:    diag.BorrowMisplaced,
		Message: "`" + o.Name + "` holds a value of its own, and `" + text + "` is a borrow",
		Primary: diag.Label{Span: c.span(c.tree.Node(c.strip(value)).A), Text: "this borrows a value where it is: something else owns it"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here, and holds a value of its own"}},
		Notes:   []string{"a variable holds a value of its own, or a borrow, for its whole life: the value of an owner is freed when it dies or is given another, and what a borrow refers to never is"},
		Help:    []string{"declare a new variable for the borrow, `v := " + text + "`, and use `v`"},
	}
	if c.cloneable(x.typ) {
		d.Help = append(d.Help, "or give `"+o.Name+"` a value of its own from that borrow: `"+o.Name+" = clone(v)`")
	}
	c.report(d)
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
// type. unwrapped is set where the entry is unwrapped at once, and lendable where a `&` in
// front of it would make a borrow of that.
func (c *checker) entryMoved(x operand, unwrapped bool, lendable bool) {
	entry := c.strip(x.node)
	n := c.tree.Node(entry)
	if x.root != 0 && c.returning != 0 && c.returning == entry && c.clauseTold(x.root, "returned") {
		return
	}
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + c.text(entry) + "` cannot be read as a value: that would move the entry out of the map `" + c.text(n.A) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: c.a(x.typ) + " is moved, not copied"},
		Notes:   []string{c.moves(x.typ) + ": each value has one owner, and an entry stays in its map until `delete` takes it out"},
	}
	d.Notes = append(d.Notes, c.whyTaken(c.unwrappedIn(x.node), x.typ)...)
	if c.holdsOnce(x.typ) {
		// A borrow of it could not call it: the function is taken out of the map.
	} else if unwrapped && lendable {
		at := c.span(x.node).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to look at the entry where it is, borrow it"}}
	} else if unwrapped {
		// A borrow stands only in some places: a local variable is one.
		use := "to look at the entry where it is, borrow it in a variable of its own, `v := &" + c.text(entry) + " or { ... }`, and use `v`"
		if c.givenToGoroutine(entry) {
			d.Related = []diag.Label{{Span: c.going.keyword, Text: goneOn}}
			use = "to look at the entry where it is, borrow it in a variable of its own, `v := &" + c.text(entry) + " or { ... }`"
			if c.cloneable(x.typ) {
				use += ", and give the goroutine a copy, `clone(v)`"
			}
		}
		d.Help = append(d.Help, use)
	} else {
		d.Help = append(d.Help, "to look at the entry where it is, borrow it: `&"+c.text(entry)+" or { ... }`, or `if v := &"+c.text(entry)+" { ... }`")
	}
	fixes := c.placeClause(x.node, x)
	if unwrapped {
		if fixes = c.unwrappedClause(x); c.clauseAgain(fixes) {
			return
		}
	}
	if len(fixes) > 0 {
		d.Help, d.Fixes = []string{}, append(d.Fixes, fixes...)
	}
	if by := c.sharedOn(entry); by != 0 {
		// Every owner reads the map, and none takes anything out of it.
		d.Related = []diag.Label{{Span: c.span(by), Text: "this is " + c.a(c.info.TypeOf[by]) + ", whose other owners read the same map"}}
		d.Notes = []string{c.moves(x.typ) + ": each value has one owner, and an entry of a map that is shared stays where it is"}
		if c.cloneable(x.typ) {
			d.Help = append(d.Help, "for a value of its own, clone it there: `clone(v)`")
		}
		c.report(d)
		return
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
	return c.text(c.borrowedAt(from))
}

// borrowedAt returns the place that a borrow stands for, or that it looks for a value in.
func (c *checker) borrowedAt(from int32) int32 {
	node := c.strip(from)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.strip(n.A)
	}
	if n := c.tree.Node(node); n.Kind == syntax.NodeOr || n.Kind == syntax.NodeTypeAssert {
		node = c.strip(n.A)
	}
	return node
}

// spare returns the first of some names that nothing in scope has, to offer for a
// variable that a fix declares before the statement being checked.
func (c *checker) spare(first string, more ...string) string {
	name := first
	if c.taken(first) || syntax.IsKeyword(first) {
		name = first + "2"
		for c.taken(name) {
			name += "2"
		}
		for i := len(more) - 1; i >= 0; i-- {
			if !c.taken(more[i]) {
				name = more[i]
			}
		}
	}
	c.nameNow = append(c.nameNow, name)
	return name
}

// taken reports whether a name means something here, or would be declared a second time
// further on: by the statement being checked, or by one after it in the same block.
func (c *checker) taken(name string) bool {
	if c.lookup(name) != 0 {
		return true
	}
	if c.inStmt == 0 {
		return false
	}
	if c.introduces(c.inStmt, name, true) {
		return true
	}
	for _, n := range c.tree.Nodes {
		list := n.A
		switch n.Kind {
		case syntax.NodeBlock:
		case syntax.NodeCase, syntax.NodeCommCase:
			list = n.B
		default:
			continue
		}
		for i, after := 0, false; i < c.tree.ListLen(list); i++ {
			at := c.tree.ListAt(list, i)
			if after && c.introduces(at, name, false) {
				return true
			}
			after = after || at == c.inStmt
		}
	}
	return false
}

// nextSpare returns the next of some names that nothing in scope has and that was not
// given before, and remembers it: for several variables that one help declares. When the
// names are used up it goes over them again with a number behind each.
func (c *checker) nextSpare(given map[string]bool, names ...string) string {
	for turn := 1; ; turn++ {
		for _, name := range names {
			if turn > 1 {
				name += strconv.Itoa(turn)
			}
			if !given[name] && !c.taken(name) {
				given[name] = true
				c.nameNow = append(c.nameNow, name)
				return name
			}
		}
	}
}

// introduces reports whether a statement declares a variable, a constant or a type of a name: in the
// block that the statement stands in, or, with inside set, anywhere in it.
func (c *checker) introduces(at int32, name string, inside bool) bool {
	n := c.tree.Node(at)
	names := int32(0)
	switch {
	case (n.Kind == syntax.NodeAssign || n.Kind == syntax.NodeRange) && n.Op == syntax.Define:
		names = n.A
	case n.Kind == syntax.NodeVarSpec || n.Kind == syntax.NodeConstSpec || n.Kind == syntax.NodeParam:
		names = n.A
	case n.Kind == syntax.NodeOr && n.B != 0 && c.tree.Name(n.B) == name:
		return true
	case n.Kind == syntax.NodeTypeSpec && c.tree.Name(n.A) == name:
		return true
	}
	if n.Kind != syntax.NodeRange || inside {
		for i := 0; names != 0 && i < c.tree.ListLen(names); i++ {
			if l := c.tree.ListAt(names, i); c.tree.Node(l).Kind == syntax.NodeIdent && c.tree.Name(l) == name {
				return true
			}
		}
	}
	if !inside && n.Kind != syntax.NodeVarDecl && n.Kind != syntax.NodeConstDecl && n.Kind != syntax.NodeTypeDecl {
		return false
	}
	for _, child := range c.tree.Children(at) {
		if c.introduces(child, name, inside) {
			return true
		}
	}
	return false
}

// lentPlace returns the place that a variable was lent as an interface value, as the
// program wrote it: a variable that is declared with an interface type from `&place`,
// where the place is of a type that has the methods. A variable that sees what an
// interface value or a union holds has no such place.
func (c *checker) lentPlace(o Object) (string, bool) {
	if !o.Seen || o.From == 0 || c.seenFrom(o.From) {
		return "", false
	}
	n := c.tree.Node(c.strip(o.From))
	if n.Kind != syntax.NodeUnary || n.Op != syntax.And {
		return "", false
	}
	if t := c.info.TypeOf[c.strip(n.A)]; t == types.Invalid || c.info.Types.IsDynamic(t) {
		return "", false
	}
	return c.borrowedPlace(o.From), true
}

// lenderIn reports whether an expression names an interface value that is lent what
// it holds.
func (c *checker) lenderIn(node int32) bool {
	node = c.strip(node)
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.info.Ref[node]
	return obj != 0 && c.lender(obj)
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
	c.unwrapsUnder(inner)
	if kind == syntax.NodeOr || kind == syntax.NodeTypeAssert {
		c.ampFor = inner
	}
	// Whether the place is lent to a parameter of a function type that only calls it.
	called := c.usedAs(n.A) == useLent
	if unwrap {
		c.opens = inner
	}
	x := c.expr(n.A)
	c.ampFor, c.opens = 0, 0
	if c.loopFor == inner && c.opensFor(x, c.rangedOver) {
		c.setType(node, x.typ)
		return x
	}
	if kind == syntax.NodeOr && x.mode == modeVar && T.IsNothing(x.typ) {
		place := c.text(c.tree.Node(inner).A)
		c.report(diag.Diagnostic{
			Code:    diag.NoValue,
			Message: "`&" + place + " or ...` yields no value",
			Primary: diag.Label{Span: c.span(amp), Text: "`" + place + "` holds an error or nothing, so there is no value to borrow, and one is needed here"},
			Help:    []string{"to look at the error where it is, use it as a statement: `&" + place + " or { ... }`"},
		})
		c.setType(node, types.Invalid)
		return invalid()
	}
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
	if x.parts != 0 {
		c.severalBorrowed(x)
		c.setType(node, types.Invalid)
		return invalid()
	}
	if unwrap && c.lendsSeveral(x) {
		c.setType(node, x.typ)
		return x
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
	case x.mode == modeConst || c.address(n.A) != 0:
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
	if conv := c.widened(n.A); conv != 0 {
		// The place holds a function that takes `inout`, and the borrow would be of
		// one that takes `inout var`: whoever writes through it could store a function
		// that grows its parameter where the place's own type lets a window be lent.
		if called {
			c.convertedToCall(conv, amp)
		} else {
			c.notWider(conv, "`"+c.text(amp)+"` would lend", c.span(amp), "through this borrow it", "borrow that", []diag.Label{})
		}
		c.setType(node, types.Invalid)
		return invalid()
	}
	if c.lendsUnderOther(amp, n.A, "`"+c.text(amp)+"` would lend", x) {
		c.setType(node, types.Invalid)
		return invalid()
	}
	if conv := c.copiedUnder(n.A); conv != 0 {
		c.copyLent(amp, conv)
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

// copiedUnder returns, for the operand of an `&` or the receiver of a method that
// changes it, the conversion or the `or` that copies the value of a variable or of a
// part of one, or 0: the borrow would be of the copy (rulings of 2026-12-13 and
// 2026-12-25). The operand is that expression, a conversion or an `or` around it, or a
// part of what it made, a field or an element (`Warm(h).k`, `Twin(p)[0]`,
// `(o or { return }).x`): every part of a copy is the copy's. A conversion of a move
// type between two types of one form is the place itself, an `or` moves a value of a
// move type out of its place, and a value that a call or a literal makes belongs to no
// variable, so none of these is found here. What a raw pointer, a shared value or a field
// of a view refers to is no part of the copy that the pointer, the owner or the view is.
func (c *checker) copiedUnder(node int32) int32 {
	T := &c.info.Types
	for {
		node = c.strip(node)
		n := c.tree.Node(node)
		if n.Kind == syntax.NodeSelector && c.info.Sel[node] != 0 && c.info.Selections[c.info.Sel[node]].Kind == types.FieldSel {
			if base := c.info.TypeOf[c.strip(n.A)]; c.leadsOn(base) || T.HoldsBorrow(base) && !T.IsCopy(c.info.TypeOf[node]) {
				return 0
			}
			node = n.A
			continue
		}
		if n.Kind == syntax.NodeIndex {
			if k := T.Under(c.info.TypeOf[c.strip(n.A)]); k == types.KindArray || k == types.KindSlice {
				node = n.A
				continue
			}
			return 0
		}
		if n.Kind == syntax.NodeOr {
			if c.copiedPlace[node] {
				return node
			}
			node = n.A
			continue
		}
		if n.Kind != syntax.NodeCall || c.info.Calls[node].Kind != CallConversion || c.tree.ListLen(n.B) != 1 {
			return 0
		}
		if c.copiedPlace[node] {
			return node
		}
		node = c.tree.ListAt(n.B, 0)
	}
}

// leadsOn reports whether a value of a type refers to another, which its copies refer to as
// well: a raw pointer, an owner of a shared value and a channel.
func (c *checker) leadsOn(t types.Type) bool {
	k := c.info.Types.Under(t)
	return k == types.KindRaw || k == types.KindShared || k == types.KindChan
}

// copyShape describes where the copy that copiedUnder found stands in what the program
// wrote. part is a field or an element of the copy; direct says that only fields and
// elements stand between the conversion and the whole, so the same text with the
// variable in place of the conversion names the part of the variable itself (`h.k`
// for `Warm(h).k`); same is that text. writable says the variable may be changed here,
// so that a fix that names it compiles. opened says that an `or` takes out what the
// converted optional or result holds, as in `(Name?(o) or { return }).x`.
type copyShape struct {
	part, direct, writable, opened bool
	same                           string
}

// shapeOfCopy works out the copyShape of whole, which copiedUnder took to conv.
func (c *checker) shapeOfCopy(whole int32, conv int32, arg int32) copyShape {
	s := copyShape{direct: true}
	for node := c.strip(whole); node != conv; {
		n := c.tree.Node(node)
		switch n.Kind {
		case syntax.NodeSelector, syntax.NodeIndex:
			s.part = true
			node = c.strip(n.A)
		case syntax.NodeOr:
			s.direct, s.opened = false, true
			node = c.strip(n.A)
		default:
			s.direct = false
			node = c.strip(c.tree.ListAt(n.B, 0))
		}
	}
	if s.direct {
		ws, cs := c.span(whole), c.span(conv)
		text := c.tree.Text(whole)
		s.same = text[:cs.Start-ws.Start] + c.tree.Text(arg) + text[cs.End-ws.Start:]
		for i := 0; i < len(s.same); i++ {
			if s.same[i] == '\n' {
				s.direct, s.same = false, ""
				break
			}
		}
	}
	if an := c.tree.Node(arg); an.Kind == syntax.NodeIdent {
		o := c.info.Objects[c.info.Ref[arg]]
		s.writable = o.Kind == ObjVar && o.Func >= 0 && !o.ReadOnly && (!o.Param || o.Mode == types.ModeInout)
	}
	return s
}

// foundCopy has the words for the copy that an `or` without an `&` makes of what it
// finds: found is what stays where it is ("what `o` holds"), copy what the program would
// change instead ("part of a copy of what `o` holds"), and help says how the place is
// changed, where it can be, and how a copy is.
type foundCopy struct {
	found, copy string
	help        []string
}

// foundCopied works out the foundCopy of whole, which copiedUnder took to the `or`. The
// help ends in before, the variable that it declares or the part of it that whole names,
// and after. lent says that whole stands under an `&`. A statement that it writes is
// written whole, unless it goes on over several lines or is long: then the block of the
// `or` is left out.
func (c *checker) foundCopied(whole int32, or int32, before string, after string, lent bool) foundCopy {
	n := c.tree.Node(or)
	from := c.strip(n.A)
	f := foundCopy{found: "what `" + c.text(from) + "` holds"}
	if k := c.tree.Node(from).Kind; k == syntax.NodeCall || k == syntax.NodeTypeAssert {
		f.found = "what `" + c.text(from) + "` finds"
	}
	// outer is the `or` with the parentheses around it, for which the variable stands.
	part, direct, outer := false, true, whole
	for node := whole; ; {
		outer = node
		node = c.strip(node)
		if node == or {
			break
		}
		at := c.tree.Node(node)
		switch at.Kind {
		case syntax.NodeSelector, syntax.NodeIndex:
			part = true
			node = at.A
		case syntax.NodeOr:
			direct = false
			node = at.A
		default:
			direct = false
			node = c.tree.ListAt(at.B, 0)
		}
	}
	f.copy = pick(part, "part of ", "") + "a copy of " + f.found
	v := c.spare("v", "w", "found")
	written := func(node int32) string {
		text := c.tree.Text(node)
		if strings.Contains(text, "\n") {
			return shortened(text)
		}
		return text
	}
	use := v
	if ws, os := c.span(whole), c.span(outer); direct && part {
		text := c.tree.Text(whole)
		use = text[:os.Start-ws.Start] + v + text[os.End-ws.Start:]
		if strings.Contains(use, "\n") {
			direct = false
		}
	}
	handled := written(or)
	if len(handled) > 60 || strings.Contains(c.tree.Text(or), "\n") {
		handled = written(n.A) + " or "
		if n.B != 0 {
			handled += c.text(n.B) + " "
		}
		handled += "{ ... }"
	}
	copied := "to work on a copy, say so: store it in a variable, `" + v + " := " + handled + "`, and " + before + use + after
	change := before + use + after
	if !direct {
		// A conversion or another `or` stands around it: the variable is not what the
		// program names there.
		copied = "to work on a copy, say so: store it in a variable, `" + v + " := " + c.tree.Text(whole) + "`, and " + before + v + after
		if strings.Contains(c.tree.Text(whole), "\n") {
			copied = "to work on a copy, say so: store it in a variable `" + v + "`, and " + before + v + after
		}
		change = "change `" + v + "`, which is " + c.a(c.info.TypeOf[or])
	}
	in := from
	if at := c.tree.Node(from); at.Kind == syntax.NodeTypeAssert {
		in = at.A // what the assertion finds lies in the value that it is made on
	}
	root := c.rootOf(in)
	if o := c.info.Objects[root]; root != 0 && !c.sealed(root, in) && !o.ReadOnly && c.behindRaw(in) == 0 {
		if c.info.Aux[or] == int32(OrFallback) {
			// The test of a result has an `else` block, which sees the error.
			test := "`if " + v + " := &" + written(from) + " { ... }" + pick(c.info.Types.Under(c.info.TypeOf[from]) == types.KindResult, " else { ... }", "") + "`"
			f.help = append(f.help, "to change "+f.found+", borrow it where there is a value: "+test+", and in the block "+change)
			if lent && direct {
				f.help = append(f.help, "or leave the block of the `or`, with `return`, `break`, `continue` or `panic`: the `or` then unwraps in place")
			}
		} else {
			f.help = append(f.help, "to change "+f.found+", borrow it first, `"+v+" := &"+handled+"`, and "+change)
		}
	}
	f.help = append(f.help, copied)
	return f
}

// openedCopy is the help for a copy that a conversion made of an optional or a result, out of
// which an `or` took the value: arg is what was converted, whole what is lent or the
// receiver, and before and after say what is done with the variable.
func (c *checker) openedCopy(whole int32, arg int32, before string, after string) []string {
	help, v := []string{}, c.spare("v", "w", "found")
	root := c.rootOf(arg)
	if o := c.info.Objects[root]; root != 0 && !c.sealed(root, arg) && !o.ReadOnly && c.behindRaw(arg) == 0 {
		help = append(help, "to change what `"+c.text(arg)+"` holds, borrow it first, without the conversion, `"+v+" := &"+c.text(arg)+" or { ... }`, and change `"+v+"`")
	}
	help = append(help, "to work on a copy, say so: store it in a variable, `"+v+" := "+c.text(whole)+"`, and "+before+v+after)
	return help
}

// whyCopied says why an `or` on the way to what an `&` stands before copies what it finds, and
// does not unwrap in place (see ahead): something on the way is no place. help names a way out
// that foundCopied does not know, or is empty.
func (c *checker) whyCopied(amp int32, or int32) (why string, help []string) {
	inPlace := "on the way to a place under `&` an `or` unwraps in place where its block leaves"
	if c.info.Aux[or] == int32(OrFallback) {
		return inPlace + ". A block that gives a value has no place to give, so the `or` copies a value of a copy type out of the place it finds it in, as an assignment does", []string{}
	}
	for node := c.strip(c.tree.Node(amp).A); node != 0; {
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeOr && node != or && c.info.Aux[node] == int32(OrFallback):
			return "on the way to a place under `&` an `or` unwraps in place, as long as the block of every `or` on that way leaves. The block of `" + c.text(node) + "` gives a value, which is no place, so `" + c.text(or) + "` copies what it finds, as an assignment does", []string{}
		case n.Kind == syntax.NodeOr && node != or && c.leadsOn(c.info.TypeOf[node]):
			what := pick(c.info.Types.Under(c.info.TypeOf[node]) == types.KindRaw, "raw pointer", "shared value")
			v := c.spare("v", "w", "found")
			return "an `or` that finds a " + what + " copies it, and no `or` after it on the way unwraps in place: `" + c.text(or) + "` copies what it finds, as an assignment does", []string{"take the " + what + " out first, `" + v + " := " + c.text(node) + "`, and reach the place through `" + v + "`"}
		case n.Kind == syntax.NodeCall && c.info.Calls[node].Kind == CallConversion && c.tree.ListLen(n.B) == 1:
			return "a conversion of a value of a copy type makes a value of its own, so the `or` under it copies what it finds, as an assignment does", []string{}
		case n.Kind == syntax.NodeCall:
			return "on the way from a variable to a place under `&` an `or` unwraps in place. This way begins at what the call `" + c.text(node) + "` lends, and there an `or` without an `&` of its own copies what it finds, as an assignment does", []string{}
		}
		node = c.strip(n.A)
	}
	return "an `or` without an `&` before it copies a value of a copy type out of the place it finds it in, as an assignment does", []string{}
}

// copyLent reports an `&` before a conversion or an `or` that copies the value of a
// place, or before a part of what such an expression made.
func (c *checker) copyLent(amp int32, conv int32) {
	T := &c.info.Types
	if c.tree.Node(conv).Kind == syntax.NodeOr {
		f := c.foundCopied(c.tree.Node(amp).A, conv, "lend `&", "`", true)
		why, help := c.whyCopied(amp, conv)
		for _, line := range f.help {
			help = append(help, line)
		}
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`" + c.text(amp) + "` would lend " + f.copy + ", and not the value where it is",
			Primary: diag.Label{Span: c.span(amp), Text: "`" + c.text(c.strip(c.tree.Node(amp).A)) + "` is " + f.copy + ", made for this one expression"},
			Notes:   []string{why + ": what is written through the borrow would be written to the copy, which is gone when the statement ends, and " + f.found + " would stay as it was"},
			Help:    help,
		})
		return
	}
	arg := c.strip(c.tree.ListAt(c.tree.Node(conv).B, 0))
	whole := c.strip(c.tree.Node(amp).A)
	from, to := c.info.TypeOf[arg], c.info.TypeOf[conv]
	place := c.text(arg)
	s := c.shapeOfCopy(whole, conv, arg)
	v := c.spare("v", "w", "copied")
	d := diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + c.text(amp) + "` would lend a copy of `" + place + "`, and not `" + place + "`",
		Primary: diag.Label{Span: c.span(amp), Text: "`" + c.text(whole) + "` is a copy of `" + place + "`, made for this one expression"},
		Notes:   []string{"a conversion of a value of a copy type makes a value of its own, as an assignment does: what is written through the borrow would be written to the copy, which is gone when the statement ends, and `" + place + "` would stay as it was"},
		Help: []string{
			"to change `" + place + "`, lend it as what it is, `&" + place + "`, to a parameter or a variable of type `" + c.typeName(from) + "`",
			"to work on a copy, say so: store the converted value in a variable, `" + v + " := " + c.text(whole) + "`, and lend that with `&" + v + "`",
		},
	}
	switch {
	case s.part:
		d.Message = "`" + c.text(amp) + "` would lend part of a copy of `" + place + "`, and not part of `" + place + "`"
		d.Primary.Text = "`" + c.text(whole) + "` is part of a copy of `" + place + "`, made for this one expression"
		d.Help = []string{"to work on a copy, say so: store it in a variable, `" + v + " := " + c.text(whole) + "`, and lend that with `&" + v + "`"}
		if s.direct {
			help := []string{"to change `" + place + "`, lend its own part: `&" + s.same + "`"}
			help = append(help, d.Help...)
			d.Help = help
			if s.writable {
				d.Fixes = []diag.Fix{{Span: c.span(whole), Replacement: s.same, Text: "lend the part of `" + place + "`"}}
			}
		}
	case T.IsInterface(to) && whole == conv:
		d.Notes = []string{"a `" + c.typeName(from) + "` is a copy type, so converting `" + place + "` to `" + c.typeName(to) + "` copies it into the interface value, as an assignment does: what is written through the borrow would be written to the copy, which is gone when the statement ends, and `" + place + "` would stay as it was"}
		d.Help = []string{
			"to change `" + place + "`, lend `" + place + "` itself: `&" + place + "` is lent as " + c.a(to) + " without a copy, and what is written through it lands in `" + place + "`",
			"to work on a copy, say so: store it in a variable, `var " + v + " " + c.typeName(to) + " = " + place + "`, and lend that with `&" + v + "`",
		}
		if s.writable {
			d.Fixes = []diag.Fix{{Span: c.span(amp), Replacement: "&" + place, Text: "lend `" + place + "` itself"}}
		}
	case from != types.Invalid && to != types.Invalid && T.Underlying(from) != T.Underlying(to) && !(T.IsNumeric(from) && T.IsNumeric(to)):
		// Between two kinds of types, as from a string to its bytes: nothing written
		// to the new value could reach the old one.
		d.Notes = []string{"a conversion of `" + place + "` to `" + c.text(c.tree.Node(conv).A) + "` builds a new value out of the old one, of another kind: what is written through the borrow would be written to the new value, which is gone when the statement ends, and `" + place + "` would stay as it was"}
		d.Help = []string{"store the converted value in a variable, `" + v + " := " + c.text(whole) + "`, and lend that with `&" + v + "`: what the call writes is then there to read"}
	}
	if s.opened {
		d.Help, d.Fixes = c.openedCopy(whole, arg, "lend `&", "`"), []diag.Fix{}
	}
	c.report(d)
}

// copyReceived reports a method that changes its receiver, called on a conversion or an
// `or` that makes a copy of a variable or of a part of one, or on a part of what such an
// expression made: `Kelvin(c).Warm()` would warm the copy and leave `c` as it was.
func (c *checker) copyReceived(recv int32, conv int32, name string, declared diag.Label) {
	T := &c.info.Types
	if c.tree.Node(conv).Kind == syntax.NodeOr {
		f := c.foundCopied(recv, conv, "call `"+name+"` on `", "`", false)
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`" + name + "` changes its receiver, and `" + c.text(c.strip(recv)) + "` is " + f.copy + ", not the value where it is",
			Primary: diag.Label{Span: c.span(recv), Text: "`" + c.text(c.strip(recv)) + "` is " + f.copy + ", made for this one call"},
			Related: []diag.Label{declared},
			Notes:   []string{"an `or` without an `&` before it copies a value of a copy type out of the place it finds it in, as an assignment does: `" + name + "` would change the copy, which is gone when the statement ends, and " + f.found + " would stay as it was"},
			Help:    f.help,
		})
		return
	}
	arg := c.strip(c.tree.ListAt(c.tree.Node(conv).B, 0))
	whole := c.strip(recv)
	from, to := c.info.TypeOf[arg], c.info.TypeOf[conv]
	place := c.text(arg)
	s := c.shapeOfCopy(whole, conv, arg)
	v := c.spare("v", "w", "copied")
	d := diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + name + "` changes its receiver, and `" + c.text(whole) + "` is a copy of `" + place + "`, not `" + place + "`",
		Primary: diag.Label{Span: c.span(recv), Text: "`" + c.text(whole) + "` is a copy of `" + place + "`, made for this one call"},
		Related: []diag.Label{declared},
		Notes:   []string{"a conversion of a value of a copy type makes a value of its own, as an assignment does: `" + name + "` would change the copy, which is gone when the statement ends, and `" + place + "` would stay as it was"},
		Help: []string{
			"to change `" + place + "`, change it as what it is, a `" + c.typeName(from) + "`: convert, call and store the result back, as in `" + v + " := " + c.text(whole) + "`, then `" + name + "` on `" + v + "`, then `" + place + " = " + c.typeName(from) + "(" + v + ")`",
			"to work on a copy, say so: store the converted value in a variable, `" + v + " := " + c.text(whole) + "`, and call `" + name + "` on `" + v + "`",
		},
	}
	if outer := c.info.TypeOf[whole]; whole != conv && outer != types.Invalid && from != types.Invalid && !T.ConvertibleTo(outer, from) {
		// A second conversion stands around the one that copies, and what it yields
		// does not convert back, as an interface value does not: the way back to the
		// place goes through the conversion that copied.
		d.Help[0] = "to change `" + place + "`, change it as what it is, a `" + c.typeName(from) + "`: convert, call and store the result back, as in `" + v + " := " + c.text(conv) + "`, then `" + name + "` on `" + v + "`, then `" + place + " = " + c.typeName(from) + "(" + v + ")`"
	}
	switch {
	case s.part:
		d.Message = "`" + name + "` changes its receiver, and `" + c.text(whole) + "` is part of a copy of `" + place + "`, not part of `" + place + "`"
		d.Primary.Text = "`" + c.text(whole) + "` is part of a copy of `" + place + "`, made for this one call"
		d.Help = []string{"to work on a copy, say so: store it in a variable, `" + v + " := " + c.text(whole) + "`, and call `" + name + "` on `" + v + "`"}
		if s.direct {
			help := []string{"to change `" + place + "`, call `" + name + "` on its own part: `" + s.same + "`"}
			help = append(help, d.Help...)
			d.Help = help
			if s.writable {
				d.Fixes = []diag.Fix{{Span: c.span(whole), Replacement: s.same, Text: "call `" + name + "` on the part of `" + place + "`"}}
			}
		}
	case whole == conv && from != types.Invalid && (from == to || T.IsInterface(to)):
		if from == to {
			// The conversion names the type the place already has: the copy is all it
			// does.
			d.Help[0] = "`" + place + "` is " + c.a(from) + " already: call `" + name + "` on `" + place + "` itself, and the method changes `" + place + "`"
		} else {
			d.Notes = []string{"a `" + c.typeName(from) + "` is a copy type, so converting `" + place + "` to `" + c.typeName(to) + "` copies it into the interface value, as an assignment does: `" + name + "` would change the copy, which is gone when the statement ends, and `" + place + "` would stay as it was"}
			d.Help = []string{
				"`" + place + "` is " + c.a(from) + ", which has the method: call `" + name + "` on `" + place + "` itself, and the method changes `" + place + "`",
				"to work on a copy, say so: store it in a variable, `var " + v + " " + c.typeName(to) + " = " + place + "`, and call `" + name + "` on `" + v + "`",
			}
		}
		if s.writable {
			d.Fixes = []diag.Fix{{Span: c.span(whole), Replacement: place, Text: "call `" + name + "` on `" + place + "`"}}
		}
	case from != types.Invalid && to != types.Invalid && T.Underlying(from) != T.Underlying(to) && !(T.IsNumeric(from) && T.IsNumeric(to)):
		// Between two kinds of types, as from a string to its bytes.
		d.Notes = []string{"a conversion of `" + place + "` to `" + c.text(c.tree.Node(conv).A) + "` builds a new value out of the old one, of another kind: `" + name + "` would change the new value, which is gone when the statement ends, and `" + place + "` would stay as it was"}
		d.Help = []string{"store the converted value in a variable, `" + v + " := " + c.text(whole) + "`, and call `" + name + "` on `" + v + "`: what the method changes is then there to read"}
	}
	if s.opened {
		d.Help, d.Fixes = c.openedCopy(whole, arg, "call `"+name+"` on `", "`"), []diag.Fix{}
	}
	c.report(d)
}

// widened returns, for an expression that is a place seen through conversions, the
// conversion that takes a function to a type that asks its callers for more: one that
// takes by `inout var` what the function takes by `inout`. It returns 0 when there is
// none.
func (c *checker) widened(node int32) int32 {
	T := &c.info.Types
	for {
		node = c.strip(node)
		n := c.tree.Node(node)
		if n.Kind != syntax.NodeCall || c.info.Calls[node].Kind != CallConversion || c.tree.ListLen(n.B) != 1 {
			return 0
		}
		arg := c.tree.ListAt(n.B, 0)
		from, to := c.info.TypeOf[arg], c.info.TypeOf[node]
		if a, b := c.heldApart(from, to); T.Widens(from, to) || a != from && T.Widens(a, b) {
			// The step at the top, or in what two optionals hold, at any depth.
			return node
		}
		node = arg
	}
}

// convertedToCall reports a place that holds a function and is lent, through a
// conversion to a type that asks its callers for more, to a parameter that only calls
// what it is lent: the place is lent to it as it is, and the conversion is what is
// wrong.
func (c *checker) convertedToCall(conv int32, amp int32) {
	arg := c.tree.ListAt(c.tree.Node(conv).B, 0)
	to := c.info.TypeOf[conv]
	c.report(diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "`" + c.text(amp) + "` would lend `" + c.text(arg) + "` through a conversion, and a place is lent as what it is",
		Primary: diag.Label{Span: c.span(amp), Text: "`" + c.text(arg) + "` is " + c.a(c.info.TypeOf[arg]) + ", and no conversion makes its place " + c.a(to)},
		Notes:   []string{c.mayStandFor(c.info.TypeOf[arg], to) + ", and a place that holds one is lent with `&` to a parameter that only calls it, one that is declared `inout` without `var`. Nothing is converted for that: the place is lent as it is"},
		Help:    []string{"remove the conversion: `&" + c.text(arg) + "` is lent to be called"},
	})
}

// notWider reports a place that holds a function and would be lent for writing through
// a conversion to a type that asks its callers for more. lends starts the message, at
// is what is marked, who names what could write the place, and then says what to do
// with the variable the help proposes.
func (c *checker) notWider(conv int32, lends string, at source.Span, who string, then string, related []diag.Label) {
	arg := c.tree.ListAt(c.tree.Node(conv).B, 0)
	to := c.info.TypeOf[conv]
	c.report(diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: lends + " `" + c.text(arg) + "` for writing as " + c.a(to) + ", which it is not",
		Primary: diag.Label{Span: at, Text: "`" + c.text(arg) + "` is " + c.a(c.info.TypeOf[arg]) + ", and " + who + " could be given " + c.storedThrough(c.info.TypeOf[arg], to)},
		Related: related,
		Notes:   []string{c.mayStandFor(c.info.TypeOf[arg], to) + ", as a value that is read or moved. The place that holds it keeps its own type, " + c.keptType(c.info.TypeOf[arg], to) + ", so it is never lent for writing under the other type"},
		Help:    []string{"move the function into a variable of type `" + c.typeName(to) + "`, and " + then + ": `e := " + c.text(conv) + "`"},
	})
}

// promisesLess reports whether a function type to is a `mutating func` where from is
// not: the difference that lets a function of type from stand where to is asked for.
func (c *checker) promisesLess(from types.Type, to types.Type) bool {
	T := &c.info.Types
	for depth := 0; depth < 64 && T.Under(from) == types.KindOptional && T.Under(to) == types.KindOptional; depth++ {
		// In what optionals hold, as a conversion between them takes the step at any
		// depth.
		from, to = T.Elem(T.Underlying(from)), T.Elem(T.Underlying(to))
	}
	return T.Under(from) == types.KindFunc && T.IsMutating(to) && !T.IsMutating(from)
}

// storedThrough names what could be stored in a place that holds a function of type
// from, were the place lent for writing as one of type to, which asks its callers for
// more.
func (c *checker) storedThrough(from types.Type, to types.Type) string {
	if c.promisesLess(from, to) {
		return "a function that changes what it captured"
	}
	return "a function that takes its parameter by `inout var`"
}

// mayStandFor says why a function of type from can stand where one of type to is
// asked for.
func (c *checker) mayStandFor(from types.Type, to types.Type) string {
	if c.promisesLess(from, to) {
		return "a function that changes nothing it captured can stand where a `mutating func` is asked for"
	}
	return "a function that takes `inout` can stand where one that takes `inout var` is asked for"
}

// keptType says what the type of a place that holds a function of type from allows,
// and a place of type to would not.
func (c *checker) keptType(from types.Type, to types.Type) string {
	if c.promisesLess(from, to) {
		return "through which the function is called while others read the place"
	}
	return "through which a window may be lent"
}

// ownsSlice reports whether a local that is declared with `&` from a value is the place
// it borrows, and not a window of its own: the place owns its slice, it can be written,
// and the function gives the local no other value. x is what is borrowed, t the type
// of the local, value the `&` expression and name the name of the local.
func (c *checker) ownsSlice(x operand, t types.Type, value int32, name string, ro bool) bool {
	if c.info.Types.Under(t) != types.KindSlice || x.window || x.lent != 0 || ro || name == "" || name == "_" {
		return false
	}
	if x.called != 0 && c.info.Objects[c.info.Implicit[x.called]].Window {
		return false // the optional or the result of a call that lends a window
	}
	inner := c.strip(c.operandOf(value))
	if c.tree.Node(inner).Kind == syntax.NodeOr {
		inner = c.strip(c.tree.Node(inner).A)
	}
	if c.tree.Node(inner).Kind == syntax.NodeTypeAssert {
		// What an interface value holds may be a window that was lent under it.
		return false
	}
	_, found := c.rebound(name)
	return !found
}

// holdsWindow reports whether an expression is the name of a variable that holds a
// window, or of a slice parameter that was lent one.
func (c *checker) holdsWindow(node int32) bool {
	node = c.strip(node)
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.info.Ref[node]
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	return o.Window || (o.Param && o.Mode != types.ModeSink && !o.Whole && c.info.Types.Under(o.Type) == types.KindSlice)
}

// stands reports whether an expression, with or without `&` before it, is the name of
// a local that stands for a place which owns its slice.
func (c *checker) stands(node int32) bool {
	node = c.strip(node)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.strip(n.A)
	}
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.info.Ref[node]
	return obj != 0 && c.info.Objects[obj].Stands
}

// A stoodUse is a use that was accepted because a variable stands for the place it was
// declared from: the variable, and the expression that was lent or called on.
type stoodUse struct {
	obj  int32
	node int32
}

// placeBehind returns the local that stands for a place which owns its slice, where an
// expression that is lent, or that a method is called on, is that local: with or without
// `&` before it, and also under a conversion, which shows the slice where it is under
// another name of its type. It returns 0 for any other expression.
func (c *checker) placeBehind(node int32) int32 {
	node = c.strip(node)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.strip(n.A)
	}
	if node = c.bare(node); !c.stands(node) {
		return 0
	}
	return c.info.Ref[node]
}

// standsAt reports a use that is accepted because of what placeBehind finds. The use is
// kept: the variable may still be given a window further down, in a way that only the
// check of that statement finds.
func (c *checker) standsAt(node int32) bool {
	obj := c.placeBehind(node)
	if obj != 0 {
		c.stood = append(c.stood, stoodUse{obj: obj, node: node})
	}
	return obj != 0
}

// unstand is called where a variable is given a value that makes it a window: a window
// that only the check of the statement shows, as `row = w`, or a place that does not
// own its slice. One that stood for the place it was declared from is a window from
// here on, as it would have been from its declaration had the scan of the function
// seen this statement: the scan reads names and forms, and `row, n := ...` assigns
// `row` only when the block already declares it, which the check of the statement
// knows. Every use that was accepted before is reported, so that the variable is a
// window in all of the function or in none of it.
func (c *checker) unstand(obj int32, at int32) {
	o := c.info.Objects[obj]
	if obj == 0 || !o.Stands {
		return
	}
	o.Stands = false
	c.info.Objects[obj] = o
	if c.defining {
		c.assignedAgain[at] = true
	}
	if _, found := c.rebound(o.Name); !found {
		if names, known := c.rebinds[c.outermost()]; known {
			names[o.Name] = at
		}
	}
	name := "`" + o.Name + "`"
	c.unstoodAt, c.unstoodCount = len(c.diags), 0
	for _, use := range c.stood {
		if use.obj != obj {
			continue
		}
		c.unstoodCount++
		d := diag.Diagnostic{
			Code:    diag.WindowLentWhole,
			Message: name + " is used as the variable that owns a slice, and it is given a window later in the function",
			Primary: diag.Label{Span: c.span(use.node), Text: "this needs the variable that owns the slice, which " + name + " is only while it is never given a window"},
			Related: []diag.Label{{Span: c.span(at), Text: c.givenAgain(o.Name, at)}},
			Notes:   []string{standsNote},
			Help:    []string{"declare another variable for the window, and leave " + name + " as it is"},
		}
		c.report(d)
	}
}

// standsNote says when a variable stands for the place it was declared from.
const standsNote = "a variable that is declared with `&` from a place that owns its slice stands for that place: it can be lent as `inout var`, grown with `append`, cut short at its end, changed by `swap`, `replace`, `take` and `pop`, and given a slice to put there, and `&` before another such place makes it stand for that one. One that is given a window is a window with a length of its own, wherever in the function that happens"

// madeWindow reports whether a variable that holds a window was declared with `&` from
// a place that owns its slice, and is a window only because the function gives it one
// somewhere: the place where that happens.
func (c *checker) madeWindow(obj int32) (int32, bool) {
	o := c.info.Objects[obj]
	if obj == 0 || o.From == 0 || o.ReadOnly || !c.isBorrow(o.From) {
		return 0, false
	}
	from := c.strip(c.operandOf(o.From))
	if c.tree.Node(from).Kind == syntax.NodeOr {
		from = c.strip(c.tree.Node(from).A)
	}
	if kind := c.tree.Node(from).Kind; kind == syntax.NodeTypeAssert || kind == syntax.NodeSlice || c.holdsWindow(from) {
		return 0, false
	}
	at, again := c.rebound(o.Name)
	return at, again && at != 0
}

// givenAgain words the label at the place where a variable that was declared from a
// place that owns its slice is given another value.
func (c *checker) givenAgain(name string, at int32) string {
	switch {
	case strings.HasPrefix(c.standGiven[at], "&"):
		other := c.standGiven[at][1:]
		text := "`" + name + "` is given a borrow of `" + other + "` here, and a borrow of a variable that stands for a place is a window of the slice there: so `" + name + "` is a window with a length of its own, and not the place it was declared from"
		if place := c.standPlace[at]; place != "" {
			text += ". The place itself is given with `" + place + "`"
		}
		return text
	case c.standGiven[at] != "":
		return "`" + name + "` is given `" + c.standGiven[at] + "` without `&` here, which is a window of the slice that `" + c.standGiven[at] + "` stands for: so `" + name + "` is a window with a length of its own, and not the place it was declared from"
	case c.assignedAgain[at] && c.windowGiven[at]:
		return "`" + name + "` is already declared in this block, so `:=` gives it a window here: it is a window with a length of its own, and not the place it was declared from"
	case c.assignedAgain[at]:
		return "`" + name + "` is already declared in this block, so `:=` gives it another value here: it is a window with a length of its own, and not the place it was declared from"
	case c.windowGiven[at]:
		return "`" + name + "` is given a window here, so it is a window with a length of its own, and not the place it was declared from"
	}
	return "`" + name + "` is given another value here, so it is a window with a length of its own, and not the place it was declared from"
}

// outermost returns the function around the code being checked that is no literal, or
// -1.
func (c *checker) outermost() int32 {
	fi := c.fn
	for fi >= 0 && int(fi) < len(c.info.Funcs) && c.info.Funcs[fi].Lit {
		fi = c.info.Funcs[fi].Outer
	}
	if fi < 0 || int(fi) >= len(c.info.Funcs) || c.info.Funcs[fi].Decl == 0 {
		return -1
	}
	return fi
}

// rebound reports whether the function around the code being checked gives a variable
// of a name another value somewhere, and where. A function literal is judged with the
// function it is written in. Outside a function everything counts as given another
// value.
func (c *checker) rebound(name string) (int32, bool) {
	fi := c.outermost()
	if fi < 0 {
		return 0, true
	}
	names, known := c.rebinds[fi]
	if !known {
		names = map[string]int32{}
		c.rebinding(c.bodyOf(fi), names)
		c.rebinds[fi] = names
	}
	at, found := names[name]
	return at, found
}

// bodyOf returns the body of a function, for a scan of what is written in it. The declaration itself is no place to begin: that
// of a function with type parameters has no kind that such a scan knows.
func (c *checker) bodyOf(fi int32) int32 {
	return c.tree.Node(c.info.Funcs[fi].Decl).C
}

// rebinding collects, below a node, the names that the function makes windows: a name
// that an assignment gives a value written as a window, and a name on the left of an
// assignment with an operator or among the variables of a `range` loop that assigns.
// A borrow that a function literal uses and that is given another place is found by
// the loan checker, which follows the flow.
func (c *checker) rebinding(node int32, out map[string]int32) {
	n := c.tree.Node(node)
	note := func(e int32) {
		e = c.strip(e)
		if c.tree.Node(e).Kind != syntax.NodeIdent {
			return
		}
		if _, seen := out[c.tree.Name(e)]; !seen {
			out[c.tree.Name(e)] = e
		}
	}
	switch {
	case n.Kind == syntax.NodeAssign && n.Op == syntax.Assign:
		// A name that is given a window. A place that is given with `&`, and a value
		// that owns its elements, leave a variable that stands for a place what it
		// is (rulings of 2026-12-12): the one makes it borrow the other place, the
		// other is written to the place. A variable that holds a window is such a
		// value only for the check of the statement, which knows what the name is.
		left, right := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
		for i := 0; i < left && left == right; i++ {
			if l, r := c.strip(c.tree.ListAt(n.A, i)), c.tree.ListAt(n.B, i); c.cutValue(r) && !c.cutsItself(l, r) {
				note(l)
				c.windowGiven[l] = true
			}
		}
	case (n.Kind == syntax.NodeAssign && n.Op != syntax.Define) || (n.Kind == syntax.NodeRange && n.Op == syntax.Assign):
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			note(c.tree.ListAt(n.A, i))
		}
	}
	for _, child := range c.tree.Children(node) {
		c.rebinding(child, out)
	}
}

// cutsItself reports whether an assignment is written as one that cuts a slice short
// where it is: `row = row[:n]`, with no low bound or with one written as `0`, and
// without `&`. For a variable that owns its slice, and for one that stands for a place
// which owns its slice (ruling of 2026-12-13), the slice loses its last elements and
// stays where it is.
func (c *checker) cutsItself(l int32, r int32) bool {
	if !c.slicesItself(l, r) {
		return false
	}
	n := c.tree.Node(c.strip(r))
	return n.B == 0 || c.text(n.B) == "0"
}

// slicesItself reports whether an assignment gives a variable a part of its own slice:
// `s = s[a:b]`, with any bounds, and without `&`.
func (c *checker) slicesItself(l int32, r int32) bool {
	l, r = c.strip(l), c.strip(r)
	n := c.tree.Node(r)
	if n.Kind != syntax.NodeSlice || c.tree.Node(l).Kind != syntax.NodeIdent {
		return false
	}
	of := c.strip(n.A)
	return c.tree.Node(of).Kind == syntax.NodeIdent && c.tree.Name(of) == c.tree.Name(l)
}

// cutValue reports whether a value is written as a window: `s[a:b]`, with or without
// `&` before it.
func (c *checker) cutValue(node int32) bool {
	node = c.strip(node)
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.strip(n.A)
	}
	return c.tree.Node(node).Kind == syntax.NodeSlice
}

// windowValue reports whether a value that is written without `&` is a window, before
// it is checked: a slice expression, the name of a variable or a parameter that holds
// a window, or one of those under a conversion. Everything else that has a slice type
// owns its elements: a call, a literal, a variable that owns its slice.
func (c *checker) windowValue(node int32) bool {
	node = c.strip(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeSlice:
		return true
	case syntax.NodeIdent:
		obj := c.lookup(c.tree.Name(node))
		if obj == 0 {
			return false
		}
		o := c.info.Objects[obj]
		return o.Kind == ObjVar && (o.Window || (o.Param && o.Mode != types.ModeSink && !o.Whole && o.Type != types.Invalid && c.info.Types.Under(o.Type) == types.KindSlice))
	case syntax.NodeCall:
		// A conversion of a window is a window: `Row(w)`, `[]int(w)`.
		callee := c.strip(n.A)
		if c.tree.ListLen(n.B) != 1 {
			return false
		}
		switch c.tree.Node(callee).Kind {
		case syntax.NodeSliceType:
		case syntax.NodeIdent:
			if obj := c.lookup(c.tree.Name(callee)); obj == 0 || c.info.Objects[obj].Kind != ObjType {
				return false
			}
		default:
			return false
		}
		return c.windowValue(c.tree.ListAt(n.B, 0))
	}
	return false
}

// placeGiven reports whether `row = &value` leaves a variable that stands for a place
// what it is: the value is a place that owns its slice and can be written, as the one
// the variable was declared from. x is what is borrowed.
func (c *checker) placeGiven(x operand, value int32, ro bool) bool {
	if c.info.Types.Under(x.typ) != types.KindSlice || x.window || x.lent != 0 || ro {
		return false
	}
	inner := c.strip(c.operandOf(value))
	if c.tree.Node(inner).Kind == syntax.NodeOr {
		inner = c.strip(c.tree.Node(inner).A)
	}
	// What an interface value holds may be a window that was lent under it.
	return c.tree.Node(inner).Kind != syntax.NodeTypeAssert && c.tree.Node(inner).Kind != syntax.NodeSlice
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

// modeAmongTypes reports a group of parameters such as those of `func(int, inout []byte)` and
// `func(int, p inout []byte)`, in a function type or in a method of an interface. The words in
// front of the type are the names of parameters that all have that type, and here the first
// ones are the names of types. It returns the mode of the last parameter and the types of the
// first ones as they were meant, and no types where the group is as it should be. Without a
// mode nothing is said: `func(source, sink Writer)` is Go. Neither is anything said of
// `func(node, parent inout node)`, which has two parameters of one type and one mode: a name
// that the program gives a type and that starts with a small letter is as good for a parameter.
func (c *checker) modeAmongTypes(group int32, abstract bool) (mode types.Mode, named []types.Type) {
	g := c.tree.Node(group)
	last := c.tree.ListLen(g.A) - 1
	if last < 1 || g.Flag&syntax.FlagVariadic != 0 {
		return types.ModeDefault, []types.Type{}
	}
	word := c.tree.Name(c.tree.ListAt(g.A, last))
	is, blank := "are the names of parameters here, not a type and a mode", "_ "
	switch {
	case g.Flag&syntax.FlagInout != 0:
		mode, blank = types.ModeInout, ""
	case g.Flag&syntax.FlagSink != 0:
		mode, blank = types.ModeSink, ""
	case word == "inout":
		mode = types.ModeInout
	case word == "sink":
		mode = types.ModeSink
	default:
		return types.ModeDefault, []types.Type{}
	}
	first, written := []string{}, ""
	for i := 0; i < last; i++ {
		name := c.tree.Name(c.tree.ListAt(g.A, i))
		obj := c.lookup(name)
		if obj == 0 || c.info.Objects[obj].Kind != ObjType || blank == "" && c.info.Objects[obj].Ident != 0 && !types.Exported(name) {
			return types.ModeDefault, []types.Type{}
		}
		first = append(first, "`"+name+"`")
		written += "_ " + name + ", "
	}
	for i := 0; i < last; i++ {
		named = append(named, c.sigType(c.tree.ListAt(g.A, i), abstract))
	}
	list := strings.Join(first, ", ")
	message, does := list+" and `"+word+"` "+is, "give each parameter a name, `_` where none is needed: `"+word+"` is then the mode of the last one"
	if blank == "" {
		message = list + " is the name of a parameter here, not its type"
		if last > 1 {
			message = list + " are the names of parameters here, not their types"
		}
		does = "give each parameter a name, `_` where none is needed"
	}
	names := source.Span{Start: c.span(c.tree.ListAt(g.A, 0)).Start, End: c.span(c.tree.ListAt(g.A, last)).End}
	c.report(diag.Diagnostic{
		Code:    diag.ModeAsName,
		Message: message,
		Primary: diag.Label{Span: names, Text: "read as names, all of them for the type `" + c.text(g.B) + "`"},
		Notes:   []string{"names that stand in front of one type, with commas between them, all have that type, as in Go: `func(a, b int)`. Where one parameter of a list has a name, all of them have one"},
		Fixes:   []diag.Fix{{Span: names, Replacement: written + blank + word, Text: does}},
	})
	return mode, named
}

// operandOf returns what `&x` borrows: the node of x.
func (c *checker) operandOf(node int32) int32 {
	return c.tree.Node(c.strip(node)).A
}

// amongValues says in a message where a value goes that is one of those for a `...` parameter.
const amongValues = "passed as one of the values of a `...` parameter"

// pass checks one argument against the parameter it goes to: the mode says whether the
// argument is lent, lent for writing, or given away. context names the parameter, and
// decl is the node that declares it. value is set for one of the values of a `...`
// parameter that are stored in a slice which the call builds, and takes over: see
// valuesOf. param is the parameter, or 0.
func (c *checker) pass(x *operand, mode types.Mode, t types.Type, context string, decl int32, value bool, param int32) {
	if x.mode == modeInvalid {
		return
	}
	node := x.node
	if mode == types.ModeInout && !x.amp && x.mode == modeType {
		c.single(x) // a type is no value, and no place either
		return
	}
	switch {
	case x.amp && mode != types.ModeSink && c.ofC(param):
		c.borrowForC(x, t, context, decl)
		x.mode = modeInvalid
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
		if kind := c.tree.Node(c.strip(inner)).Kind; (kind == syntax.NodeOr || kind == syntax.NodeTypeAssert) && !c.info.Types.IsCopy(x.typ) {
			// Without the `&` the form takes the value out of where it is, which
			// only some places allow: the way that always works is a local borrow.
			d.Fixes = []diag.Fix{}
			d.Help = []string{"to lend the call the value where it is, declare a local variable for the borrow before the call, `v := " + c.unwrapped(node) + "`, and pass `v`", "or remove the `&` where the value may be given away: it is then taken out of where it is"}
		}
		if kind := c.tree.Node(c.strip(inner)).Kind; c.sharedFor(t, x.typ) && (kind == syntax.NodeCompositeLit || kind == syntax.NodeIdent && c.onlyLent(c.strip(inner)) == "") {
			// Go's pointer to a value that others keep as well.
			d.Fixes = []diag.Fix{{Span: c.span(amp), Replacement: "shared(" + c.tree.Text(inner) + ")", Text: "to share the value, write `shared`" + pick(kind == syntax.NodeIdent, ", which takes `"+c.text(inner)+"` over", "")}}
		}
		c.lentToAll(&d, t, decl)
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
	case x.amp && c.receiverLent(node, t, context, decl, param):
		x.mode = modeInvalid
	case x.amp:
		told, before := len(c.diags), *x
		before.node = c.operandOf(node)
		c.lend(x, t, context, decl, param)
		if x.mode == modeInvalid {
			c.arrayAsSlice(told, before, t, true, param)
			c.heldPart(told, before, t)
		}
		if x.mode != modeInvalid && param != 0 {
			c.lentTo(x, param, context, decl)
		}
	case mode == types.ModeInout && c.goesLent(*x, t) && !c.sealed(x.root, x.node):
		c.lendsAbsent(*x, "`"+c.text(x.node)+"` "+c.lost(x.typ)+", but "+context+" is `"+c.typeName(t)+"`", false)
		x.mode = modeInvalid
	case mode == types.ModeInout && c.goesLent(*x, t):
		c.frozen(node, x.root, context+" is lent `"+c.text(node)+"` for writing")
		x.mode = modeInvalid
	case mode == types.ModeInout && c.placesApart(*x, t):
		// No `&` would help: the type is what is wrong.
		told := len(c.diags)
		c.placeWanted = true
		c.wrongType(x.node, c.kindOf(*x), c.describe(*x), t, context, decl, false)
		c.placeWanted = false
		c.arrayAsSlice(told, *x, t, true, param)
		c.heldPart(told, *x, t)
		if x.mode != modeMapEntry {
			// An entry is not looked at as a value, which it could not be moved out for:
			// the message says how it is lent.
			c.discard(x)
		}
		x.mode = modeInvalid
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
		if w := c.way(*x, t); w.state == wayFound && len(w.steps) > 0 && w.steps[0].Kind != ConvInterface && w.steps[0].Kind != ConvFunc {
			// The value would be wrapped or change its type, which no place does.
			d.Help = []string{"declare a variable of type `" + c.typeName(t) + "`, and lend that with `&`"}
		} else if probe.mode == modeVar || probe.mode == modeMapEntry {
			at := c.span(node).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "add the `&`"}}
		} else {
			d.Help = []string{"store the value in a variable, and pass the variable with `&`"}
		}
		c.report(d)
		c.discard(x)
		x.mode = modeInvalid
	case mode == types.ModeDefault && !value && c.sharedOpened(*x, t) && !c.ofC(param):
		if c.info.Types.HoldsMutating(c.info.Types.Elem(c.info.Types.Underlying(x.typ))) {
			c.sharedCalled(node, node, "lent to be called")
			x.mode = modeInvalid
			return
		}
		c.info.Opened[node] = true
		x.typ = t
	default:
		before := *x
		// A parameter in the default mode only reads: a window may be lent to it as
		// an interface value, as a whole slice may.
		c.lendsWindow = mode == types.ModeDefault && !value
		told := len(c.diags)
		c.assign(x, t, context, decl)
		c.lendsWindow = false
		if x.mode == modeInvalid && mode == types.ModeDefault && !value {
			c.arrayAsSlice(told, before, t, false, param)
			c.notLentWithin(told, before, t, param)
		}
		how := ""
		switch {
		case x.mode == modeInvalid:
			return
		case value:
			how = amongValues
		case mode == types.ModeSink:
			how = "passed to " + context + ", which is `sink`"
		case c.lendsWithin && c.lentWithin(node, before.typ):
			if !c.info.Objects[param].NoCall && !c.alone(node, before, "lent to be called") {
				x.mode = modeInvalid
				return
			}
			c.info.Within[node] = true
			return // lent for the call, inside an optional that borrows it
		case c.wrapped(node):
			// The argument is stored in a new value that the call owns.
			how = "wrapped into " + c.a(t) + " for " + context
		case c.amongValues:
			// Lent for the call as well, in the slice that is made for it. A window that is written
			// here is not, and neither is a variable that holds one.
			if !c.lentAsWhole(*x) {
				c.noWindow(*x, amongValues)
			}
			return
		default:
			return // lent for the call
		}
		told = len(c.diags)
		c.noWindow(*x, how)
		if f := c.info.Objects[param].Func; param != 0 && f >= 0 && c.info.Funcs[f].Extern {
			c.toExtern = f + 1
		}
		c.given(before, x, how)
		c.toExtern = 0
		if mode == types.ModeDefault && !value {
			c.notLentWithin(told, before, t, param)
		}
		if mode == types.ModeDefault && value {
			c.notLentAmong(told, t)
		}
	}
}

// valuesOf returns where the values go that a call gives to the `...` parameter of a function
// (ruling of 2026-12-12). A parameter in the default mode only reads them, so they are lent, as an
// argument for any such parameter is. Two kinds are taken over, for the reasons that lentWithin has
// for an optional: the slice that the function sees has the bytes of each value a second time, so
// none of them holds a cell; and a `once func` is used up where it is lent. A function that changes
// what it captured is lent, and not called: see E0433.
func (c *checker) valuesOf(node int32, fi int32) ValuesKind {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	if !T.Variadic(f.Sig) || len(f.Params) == 0 || c.tree.Node(node).Flag&syntax.FlagVariadic != 0 {
		return ValuesKept
	}
	p := c.info.Objects[f.Params[len(f.Params)-1]]
	if p.Mode != types.ModeDefault || p.Type == types.Invalid {
		return ValuesKept
	}
	if held := T.Elem(T.Underlying(p.Type)); held == types.Invalid || T.HoldsCell(held) || T.IsOnce(held) {
		return ValuesHeld
	}
	return ValuesLent
}

// lendsFunctions reports whether the values that a call lends to a `...` parameter are functions, or
// optionals that borrow one.
func (c *checker) lendsFunctions(node int32, fi int32) bool {
	T := &c.info.Types
	f := c.info.Funcs[fi]
	last := f.Params[len(f.Params)-1]
	held := T.Elem(T.Underlying(c.info.Objects[last].Type))
	return T.Under(held) == types.KindFunc || c.lentInOptionals(node, fi, last, held) && c.callsInside(held)
}

// lentAsWhole reports whether a slice that something else owns is one that the program names as a
// whole: a parameter, whatever part of a slice the caller gave for it, or a borrow of a place that
// holds a slice. What is cut out of a slice here, and a variable that holds that, is not.
func (c *checker) lentAsWhole(x operand) bool {
	return x.lent != 0 || c.stands(x.node)
}

// optionalLent reports whether a call lends what it is given for a parameter inside an optional
// (rulings of 2026-12-17 and 2026-12-18): the parameter is an optional in the default mode, and
// a `[]int` for a `([]int)?` stays with the caller as one for a `[]int` does. A deferred call
// keeps what it is given until it runs, so it takes the value over; and so does one whose
// result borrows from the parameter, since the optional is gone when the call returns.
func (c *checker) optionalLent(node int32, fi int32, param int32) bool {
	T := &c.info.Types
	if param == 0 || c.deferredCall != 0 && c.deferredCall == c.strip(node) {
		return false
	}
	p := c.info.Objects[param]
	if p.Mode != types.ModeDefault || p.Type == types.Invalid || T.Under(p.Type) != types.KindOptional || T.HasCleanup(p.Type) {
		return false
	}
	return !c.info.Names(c.info.Funcs[fi], param)
}

// lentInOptionals reports whether the elements of a `...` parameter are optionals that borrow what
// they are given, as an optional parameter does: see optionalLent.
func (c *checker) lentInOptionals(node int32, fi int32, param int32, held types.Type) bool {
	T := &c.info.Types
	if T.Under(held) != types.KindOptional || T.HasCleanup(held) || c.deferredCall != 0 && c.deferredCall == c.strip(node) {
		return false
	}
	return !c.info.Names(c.info.Funcs[fi], param)
}

// notLentWithin gives the messages from told on their reason, where they say that an argument
// cannot be moved into an optional: an argument for such a parameter is lent, and this one is not.
func (c *checker) notLentWithin(told int, x operand, t types.Type, param int32) {
	T := &c.info.Types
	if param == 0 || T.Under(t) != types.KindOptional || x.typ == types.Invalid || T.Under(x.typ) == types.KindOptional {
		return
	}
	held, why := T.Elem(T.Underlying(t)), ""
	callee := c.info.Objects[param].Func
	switch {
	case T.Under(held) == types.KindOptional:
		why = "an argument is lent inside one optional, and " + c.a(t) + " is two of them: the inner one takes the value over"
	case T.Under(held) == types.KindInterface && T.Under(x.typ) != types.KindInterface:
		why = "an argument is lent inside an optional as it is, and this one becomes " + c.a(held) + " on the way: that takes the value over"
	case T.HoldsCell(x.typ) && T.Mentions(x.typ):
		why = "an optional that is lent an argument has the bytes of the value a second time. " + upperFirst(c.a(x.typ)) + " may hold a cell, and a write through the cell would reach one of the two, so the optional takes the value over"
	case T.HoldsCell(x.typ):
		why = "an optional that is lent an argument has the bytes of the value a second time. " + upperFirst(c.a(x.typ)) + " holds a cell, and a write through the cell would reach one of the two, so the optional takes the value over"
	case callee >= 0 && c.info.Names(c.info.Funcs[callee], param):
		why = "what the function returns borrows from this argument, and an optional that only borrows it would be gone by then: so the optional takes the value over"
	case !c.lendsWithin && c.deferredCall != 0:
		why = "a deferred call keeps what it is given until the function returns, so the optional that is made for it takes the value over"
	default:
		return
	}
	for i := told; i < len(c.diags); i++ {
		if c.diags[i].Code == diag.MovedOutOfPlace {
			c.diags[i].Notes = append(c.diags[i].Notes, why)
		}
	}
}

// notLentAmong gives the messages from told on their reason, where they say that a value cannot be
// moved into the slice for a `...` parameter in the default mode: most values are only lent there.
func (c *checker) notLentAmong(told int, held types.Type) {
	T := &c.info.Types
	if !T.HoldsCell(held) {
		return
	}
	why := twiceThere + upperFirst(c.a(held)) + " holds a cell, and a write through the cell would reach one of the two, so the slice takes the value over"
	if T.Mentions(held) {
		why = twiceThere + upperFirst(c.a(held)) + " may hold a cell, and a write through the cell would reach one of the two, so the slice takes the value over"
	}
	for i := told; i < len(c.diags); i++ {
		if c.diags[i].Code == diag.MovedOutOfPlace {
			c.diags[i].Notes = append(c.diags[i].Notes, why)
		}
	}
}

// twiceThere begins the reason of notLentAmong.
const twiceThere = "the slice that a call makes for a `...` parameter has the bytes of each value a second time. "

// callsInside reports whether a parameter of the type t holds a function that is lent to be
// called, in one optional: a literal that is written for it may use the caller's variables. A
// `once func` is not lent there.
func (c *checker) callsInside(t types.Type) bool {
	T := &c.info.Types
	held := T.Elem(T.Underlying(t))
	return T.Under(held) == types.KindFunc && !T.IsOnce(held)
}

// lentWithin reports whether an argument of the type t is lent inside the optional that it is
// converted to. A value with a cell in it is not: the optional has a copy of its bytes, and what
// is written through the cell would be seen in one of the two. Nor is a `once func`, which the
// call uses up, or a view.
func (c *checker) lentWithin(node int32, t types.Type) bool {
	T := &c.info.Types
	if t == types.Invalid || T.IsUntyped(t) || T.IsCopy(t) || T.HoldsCell(t) || T.HoldsBorrow(t) || T.IsOnce(t) {
		return false
	}
	steps := []Conv{}
	for at := c.info.Conv[node]; at != 0; at = c.info.Convs[at].Next {
		steps = append(steps, c.info.Convs[at])
	}
	return within(steps)
}

// placesApart reports whether a value stands in no place of a type, where the types are of
// no use to each other either way: the message is then about the two types, and not about
// the `&` that is missing. Types that a conversion or a word would bring together, and
// those that lend has a message of its own for, are not among them.
func (c *checker) placesApart(x operand, asked types.Type) bool {
	T := &c.info.Types
	found := x.typ
	if x.mode == modeInvalid || x.mode == modeNoValue || x.mode == modeNone || found == types.Invalid || asked == types.Invalid || T.IsUntyped(found) || T.Kind(found) == types.KindTuple {
		return false
	}
	if T.IsDynamic(asked) || c.otherForm(found, asked) || c.unsaid(found, asked) || c.renamedApart(found, asked) || c.promised(asked, found) != types.Invalid {
		return false
	}
	return c.way(x, asked).state != wayFound && (T.IsCopy(found) || !T.Renames(found, asked))
}

// heldPart adds, to the message about a place that is lent as another type, how the part
// of it is lent that has the type: what a pointer owns, and what an optional holds. An entry
// of a map may be missing, so it is borrowed as an optional is before a part of it is lent.
// told is how many messages there were before that one.
func (c *checker) heldPart(told int, x operand, asked types.Type) {
	T := &c.info.Types
	if len(c.diags) != told+1 || c.diags[told].Code != diag.WrongType || x.typ == types.Invalid || (x.mode != modeVar && x.mode != modeMapEntry) || c.fn < 0 || c.sealed(x.root, x.node) {
		return
	}
	place := c.text(x.node)
	given := map[string]bool{}
	first := "borrow it first: "
	within := x.typ
	if x.mode == modeMapEntry {
		v := c.nextSpare(given, "v", "found")
		first = "borrow the entry first: `if " + v + " := &" + place + " { ... }`, "
		place = v
	}
	pointer := T.Under(within) == types.KindPointer
	if T.Under(within) == types.KindOptional {
		v := c.nextSpare(given, "v", "found")
		first += pick(x.mode == modeMapEntry, "then what it holds: ", "") + "`if " + v + " := &" + place + " { ... }`, "
		place, within = v, T.Elem(T.Underlying(within))
	}
	owned := T.Under(within) == types.KindPointer
	if owned {
		place, within = "*"+place, T.Elem(T.Underlying(within))
	}
	if within != asked || within == x.typ {
		return
	}
	help := ""
	switch {
	case pointer && x.mode != modeMapEntry:
		help = "to lend what the pointer owns, write `&" + place + "`"
	case pointer:
		help = "to lend what the pointer owns where the entry is there, " + first + "and pass `&" + place + "`"
	case owned:
		help = "to lend what the pointer owns where there is one, " + first + "and pass `&" + place + "`"
	default:
		help = "to lend the value where it is there, " + first + "and pass `&" + place + "`"
	}
	c.diags[told].Help = append(c.diags[told].Help, help)
}

// arrayAsSlice adds, to the message about an array that is given where a slice is asked
// for, how the whole of it is lent as a slice. told is how many messages there were
// before that one, and writes says that the elements may be written. A parameter that is
// `inout var` takes no part of an array, an entry of a map stands in no place, and what
// is only lent for reading is not lent on to be written.
func (c *checker) arrayAsSlice(told int, x operand, asked types.Type, writes bool, param int32) {
	T := &c.info.Types
	if len(c.diags) != told+1 || c.diags[told].Code != diag.WrongType || x.typ == types.Invalid || T.Under(x.typ) != types.KindArray || T.Under(asked) != types.KindSlice || T.Elem(T.Underlying(x.typ)) != T.Elem(T.Underlying(asked)) || x.root == 0 || x.mode == modeMapEntry {
		return
	}
	if writes && (c.sealed(x.root, x.node) || param != 0 && c.info.Objects[param].Whole) {
		return
	}
	place := c.text(x.node)
	if k := c.tree.Node(x.node).Kind; k == syntax.NodeUnary {
		place = "(" + place + ")" // `[:]` binds tighter than `*`
	}
	c.diags[told].Help = append(c.diags[told].Help, "to lend all elements of the array as a slice, write `"+pick(writes, "&", "")+place+"[:]`")
}

// otherForm reports whether two types are different types of one form, of which one has
// no name: `Row` and `[]int` for `type Row []int`, and one optional deep `Hook?` and
// `(func() int)?` for a declared function type `Hook`. A value goes from one to the
// other by an assignment; a place does not.
func (c *checker) otherForm(found types.Type, asked types.Type) bool {
	T := &c.info.Types
	if found == asked || found == types.Invalid || asked == types.Invalid {
		return false
	}
	return T.Underlying(found) == T.Underlying(asked) && (!T.IsDefined(found) || !T.IsDefined(asked)) || T.AssignableTo(found, asked)
}

// lentAsOther reports a place that is lent with `&` where a place of another type of
// the same form is asked for (ruling of 2026-12-13): under `&` the two types are the
// same type, as Go asks of two pointers. What is done to the place through the other
// type would be done to the caller's value: a value of the other type stored there, a
// cleanup method run for a value that is none of its type, or skipped for one that is.
// more is added to the help. called says that the place is lent to a parameter that
// only calls it, which would take the other name of the form if not for a cleanup
// method, and whole that the parameter is `inout var`.
func (c *checker) lentAsOther(node int32, found types.Type, asked types.Type, context string, decl int32, more []string, called bool, whole bool) {
	T := &c.info.Types
	inner := c.operandOf(node)
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(node) + "` lends " + c.a(found) + ", but " + context + " is `" + c.typeName(asked) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "`" + c.text(inner) + "` is " + c.a(found) + ", and it is lent as the place it is"},
		Notes:   []string{"`&` lends the place itself, and a place has one type. `" + c.typeName(found) + "` and `" + c.typeName(asked) + "` have the same form and are two types: a value goes from one to the other where it is assigned or converted, and a place that is lent stays what it is, since everything that is done through the borrow is done to it"},
	}
	with := found
	cleans := T.HasCleanup(found) || T.HasCleanup(asked)
	if !cleans && !T.IsCopy(found) {
		c.lentConverted(&d, node, inner, found, asked, whole, strings.HasPrefix(context, "parameter "))
	}
	if len(d.Fixes) == 0 {
		help := []string{"declare " + context + " as `" + c.typeName(found) + "`, or lend a variable of type `" + c.typeName(asked) + "`"}
		help = append(help, d.Help...)
		d.Help = help
	}
	if cleans {
		if T.HasCleanup(asked) {
			with = asked
		}
		d.Notes = append(d.Notes, "`"+c.typeName(with)+"` has a cleanup method: through a borrow of the other type, a value would be put in the place or taken from it without that method knowing")
		if called {
			// The parameter stores nothing: the rule on cleanup types is what refuses.
			d.Notes[len(d.Notes)-1] = "`" + c.typeName(with) + "` has a cleanup method, and a type with a cleanup method is told apart from the type it is made of everywhere: a value goes from one to the other only where a conversion is written, and a place is never lent as the other. That holds also for a parameter that only calls what it is lent"
		}
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	d.Help = append(d.Help, more...)
	c.report(d)
}

// lentUnwrapped writes the help of lentRenamed where `&` stands before an `or`, which
// there gives a borrow of what it unwraps. A conversion written around the `or` would
// unwrap the value itself and move it out of its place, so the conversion goes around
// the optional, under the `or`: `&Nums?(o) or { ... }` lends the place of `o`, seen as
// a `Nums?`, and the `or` unwraps the borrow. That is the fix. An entry of a map, what an
// assertion reaches and what a result `T ! E` holds are no optional that stands in a
// place: there the borrow is bound to a variable first and that variable is lent under
// the conversion, where the value they are reached in stands in a variable. A variable
// that borrows what an assertion finds is a window, since an interface value may have
// been lent a part of a slice: where grows says that the parameter is `inout var`, a
// function of its own takes the place as the type it has. amp is the `&` expression and
// from the operand of the `or`, found is the type of the place and asked the type that is
// asked for.
func (c *checker) lentUnwrapped(d *diag.Diagnostic, amp int32, from int32, found types.Type, asked types.Type, grows bool) {
	T := &c.info.Types
	place := c.strip(from)
	n := c.tree.Node(place)
	entry, in := T.Under(c.info.TypeOf[place]) != types.KindOptional, place
	switch {
	case n.Kind == syntax.NodeTypeAssert:
		entry, in = true, n.A
	case n.Kind == syntax.NodeIndex && c.info.Inst[place] == 0 && T.Under(c.info.TypeOf[c.strip(n.A)]) == types.KindMap:
		entry = true
	}
	moves := "a conversion written around the `or` would unwrap the value and move it out of its place"
	to := T.Optional(asked)
	_, rooted := c.placeRoot(in)
	switch {
	case !entry:
		d.Fixes = []diag.Fix{{Span: c.span(from), Replacement: c.convName(to) + "(" + c.tree.Text(from) + ")", Text: "write the conversion around the optional, under the `or`: the place itself is lent, seen as " + c.a(to) + ", and the `or` unwraps the borrow"}}
	case grows && n.Kind == syntax.NodeTypeAssert && T.Under(found) == types.KindSlice:
		name := c.spare("n", "m")
		d.Help = []string{"lend it as it is to a function of its own, with a parameter `" + name + " inout var " + c.typeName(found) + "`, and lend `&" + c.convName(asked) + "(" + name + ")` there: " + moves + ", and a variable that borrows what an assertion finds is a window, which cannot grow"}
	case !rooted:
		d.Help = []string{"put the value that `" + c.text(place) + "` is reached in in a variable first; then bind the borrow to a variable of its own, and lend that with the conversion under `&`, `&" + c.convName(asked) + "(...)`: " + moves}
	default:
		name := c.spare("lent", "given")
		d.Help = []string{"bind the borrow to a variable first, `" + name + " := " + c.unwrapped(amp) + "`, and lend that with the conversion under `&`, `&" + c.convName(asked) + "(" + name + ")`: " + moves}
	}
}

// lentRenamed reports a place that is lent with `&` where a place of another type is
// asked for, when the two are types with names of their own and one form, or optionals
// of such types (see renamedApart). A conversion written under `&` lends the place
// itself, seen as the other type, where its value is of a move type: that is the fix.
// The same holds for a window, `&Nums(a[0:2])`, and for a part of a value that an
// expression made or that a conversion shows already. A parameter that is `inout var`
// takes no window, so there the help lends the slice itself. Where `&` stands before an
// `or` that unwraps the place, a conversion around the `or` would unwrap a value and
// move it: the conversion goes around the optional, under the `or` (see lentUnwrapped).
// An `or` that does not stand under the `&` itself gives a value that the expression
// made, and is looked at as one. A conversion of a value of a copy type makes a value of
// its own, so there a variable of the other type is what to lend. x is the operand under
// `&`, and whole says that the parameter is `inout var`.
func (c *checker) lentRenamed(node int32, x operand, asked types.Type, context string, decl int32, whole bool) {
	T := &c.info.Types
	found := x.typ
	inner := c.operandOf(node)
	a, b := c.heldApart(found, asked)
	note := "`&` lends the place itself, and a place has one type. `" + c.typeName(a) + "` and `" + c.typeName(b) + "` are built the same way, and they are two types with names of their own: "
	if T.IsCopy(found) {
		note += "a value goes from one to the other only where a conversion says so, and a conversion of a value of a copy type makes a value of its own, as an assignment does. So no conversion under `&` lends `" + c.text(inner) + "` itself"
	} else {
		note += "a place of the one is lent as the other only where a conversion says so"
		if a != found {
			note += ". The same holds for optionals of them"
		}
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(node) + "` lends " + c.a(found) + ", but " + context + " is `" + c.typeName(asked) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "`" + c.text(inner) + "` is " + c.a(found) + ", and it is lent as the place it is"},
		Notes:   []string{note},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	if apart, told := c.toldByName(found, asked); told {
		d.Notes, d.Help = []string{c.toldNote(apart)}, c.madeInstead(apart, found, asked, 0)
	} else if T.IsCopy(found) && strings.HasPrefix(context, "variable ") {
		d.Help = []string{"a variable that holds a value of its own is given it by a conversion, without the `&`: `" + c.convName(asked) + "(" + c.text(inner) + ")`; what is written to it is then not written to `" + c.text(inner) + "`"}
	} else if T.IsCopy(found) {
		d.Help = []string{"declare a variable of type `" + c.typeName(asked) + "` that is given the value by a conversion, and lend that; what is written through the borrow is then written to that variable"}
		if c.tree.Node(c.strip(inner)).Kind == syntax.NodeIdent {
			name := c.spare("lent", "given")
			d.Help = []string{"declare a variable of type `" + c.typeName(asked) + "` that is given the value by a conversion, and lend that: `" + name + " := " + c.convName(asked) + "(" + c.text(inner) + ")`, then `&" + name + "`; what is written through the borrow is then written to `" + name + "`"}
		}
	} else {
		c.lentConverted(&d, node, inner, found, asked, whole, strings.HasPrefix(context, "parameter "))
	}
	c.report(d)
}

// lentAsParam puts right the conversion that the message at told offers for a place of a type
// parameter which is lent as another type, or the other way round. One around an `or` would
// take the value out of its place, so it goes under the `or` (see lentUnwrapped). whole says
// that the slice itself is asked for: a variable that borrows a value of a type parameter is
// a window under a conversion, and stands for the slice where the conversion is in its
// declaration.
func (c *checker) lentAsParam(told int, node int32, found types.Type, asked types.Type, whole bool) {
	T := &c.info.Types
	d, inner := c.diags[told], c.operandOf(node)
	if len(d.Fixes) != 1 || !c.paramRelabels(inner, found, asked) {
		return
	}
	n := c.tree.Node(c.strip(inner))
	switch {
	case n.Kind == syntax.NodeOr:
		d.Fixes = []diag.Fix{}
		c.lentUnwrapped(&d, node, n.A, found, asked, whole && T.Under(asked) == types.KindSlice)
	case n.Kind == syntax.NodeIdent && whole && T.Under(asked) == types.KindSlice:
		o := c.info.Objects[c.info.Ref[c.strip(inner)]]
		if o.Kind != ObjVar || !o.Borrow && !o.Window || o.From == 0 || !c.isBorrow(o.From) {
			return
		}
		d.Fixes = []diag.Fix{}
		d.Help = []string{"write the conversion where `" + o.Name + "` is declared, `" + o.Name + " := &" + c.convName(asked) + "(" + c.text(c.operandOf(o.From)) + ")`: it stands for the slice itself then, and is lent as it is"}
	default:
		return
	}
	c.diags[told] = d
}

// lentConverted adds, to a message on a place of a move type that is lent as another
// type, the conversion under `&` that lends the place itself, seen as that type: as a
// change to apply, or in the help where the conversion does not go around the place.
// written says that the place is lent to a parameter, which may change it: one that is
// itself lent for reading only, or as a window, has to be declared in another mode first.
func (c *checker) lentConverted(d *diag.Diagnostic, node int32, inner int32, found types.Type, asked types.Type, whole bool, written bool) {
	T := &c.info.Types
	w := c.tree.Node(c.strip(inner))
	grows := whole && T.Under(asked) == types.KindSlice
	if o := c.info.Objects[c.rootOf(inner)]; written && o.Kind == ObjVar && o.Param {
		mode := pick(grows && w.Kind == syntax.NodeIdent, "inout var", "inout")
		if c.readOnly(c.rootOf(inner)) || grows && w.Kind == syntax.NodeIdent && c.holdsWindow(inner) {
			d.Help = []string{"`" + o.Name + "` is lent to this function " + pick(c.readOnly(c.rootOf(inner)), "for reading only", "as a window") + ": to lend it on, declare it `" + mode + "`, and write the conversion under `&`, `&" + c.convName(asked) + "(" + c.text(inner) + ")`"}
			return
		}
	}
	switch {
	case w.Kind == syntax.NodeOr:
		c.lentUnwrapped(d, node, w.A, found, asked, grows)
	case w.Kind == syntax.NodeSlice && grows:
		d.Help = []string{"a parameter that is `inout var` takes a whole slice, and no window of one"}
		of := c.info.TypeOf[c.strip(w.A)]
		switch {
		case of == types.Invalid || T.Under(of) != types.KindSlice:
		case c.holdsWindow(w.A) || c.stands(w.A):
			d.Help[0] += "; `" + c.text(c.strip(w.A)) + "` only borrows its slice, so what to lend is the variable that owns it, with the conversion `" + c.convName(asked) + "(...)` around it under `&`"
		default:
			d.Help[0] += ": `&" + c.convName(asked) + "(" + c.tree.Text(w.A) + ")` lends the slice itself, seen as " + c.a(asked)
		}
	case w.Kind == syntax.NodeSlice:
		d.Fixes = []diag.Fix{{Span: c.span(inner), Replacement: c.convName(asked) + "(" + c.tree.Text(inner) + ")", Text: "write the conversion under `&`: the window is lent, seen as " + c.a(asked)}}
	default:
		d.Fixes = []diag.Fix{{Span: c.span(inner), Replacement: c.convName(asked) + "(" + c.tree.Text(inner) + ")", Text: "write the conversion under `&`: the place itself is lent, seen as " + c.a(asked)}}
	}
}

// lentAcrossCleanup reports a place of a function type lent with `&` where a function
// type is asked for that its own could stand for, but for a cleanup method of one of
// the two (ruling of 2026-12-20).
func (c *checker) lentAcrossCleanup(node int32, found types.Type, asked types.Type, context string, decl int32) {
	inner := c.operandOf(node)
	with, other := c.cleanupStep(found, asked)
	note := "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. `" + c.typeName(other) + "` has no such method, so the two are told apart everywhere: a value goes from one to the other only where a conversion says so, also where a function of the one type could otherwise stand for one of the other, and a place of the one type is never lent as the other, also to a parameter that only calls it"
	what := "the function"
	if with == types.Invalid {
		// Optionals of a declared function type with a cleanup method and of the
		// unnamed type it is declared as (see heldUnsaid).
		with, other = c.heldUnsaid(found, asked)
		note = "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. `" + c.typeName(other) + "` has the same form and no such method, so the two are told apart everywhere, and so are optionals of them: a value goes from one to the other only where a conversion says so, and a place of the one type is never lent as the other, also to a parameter that only calls what it holds"
		what = "the value"
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(node) + "` lends " + c.a(found) + ", but " + context + " is `" + c.typeName(asked) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "`" + c.text(inner) + "` is " + c.a(found) + ", and it is lent as the place it is"},
		Notes:   []string{note},
		Help:    []string{"declare a variable of type `" + c.typeName(asked) + "` that is given " + what + " by a conversion, and lend that"},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	if !c.notOurs(&d, found, asked) && c.info.Types.IsDefined(asked) && c.tree.Node(c.strip(inner)).Kind == syntax.NodeIdent {
		name := c.spare("lent", "given")
		d.Help = []string{"declare a variable of type `" + c.typeName(asked) + "` that is given " + what + " by a conversion, and lend that: `" + name + " := " + c.convName(asked) + "(" + c.text(inner) + ")`, then `&" + name + "`"}
	}
	c.report(d)
}

// lentAcrossSet reports a place lent with `&` where a type is asked for that a
// conversion would show it as, but for a cleanup method that keeps the two apart: two
// types with names of their own, as `Ck?` and `Gate?`, or a type parameter that may
// stand for a type that has one, or that holds one, as `F Ck? | Gate?` does where a
// `(func() int)?` is asked for, at any depth and in either direction. A conversion
// under `&` would lend the same place and is refused for the same reason (see
// lendsUnderOther), so none is offered. gives says whether the place can give its value
// away: only then does the help name the move into a variable of the other type.
func (c *checker) lentAcrossSet(node int32, found types.Type, asked types.Type, side cleanupSide, context string, decl int32, gives bool) {
	inner := c.operandOf(node)
	why := "`" + c.typeName(side.with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. Through a borrow as `" + c.typeName(asked) + "`, a value could be put in the place or taken from it without that method knowing"
	if !side.onFrom {
		why = "`" + c.typeName(side.with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. A value that is put in the place through a borrow as `" + c.typeName(asked) + "` dies as what `" + c.text(inner) + "` is, " + c.a(found) + ", and the method never runs for it"
	}
	if stand := c.standsNote(side); stand != "" {
		why = stand + ". " + why
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(node) + "` lends " + c.a(found) + ", but " + context + " is `" + c.typeName(asked) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "`" + c.text(inner) + "` is " + c.a(found) + ", and it is lent as the place it is"},
		Notes:   []string{why + ". A conversion under `&` would lend the same place, so it is no way round"},
		Help:    []string{"lend the place as what it is, to a parameter or a variable of type `" + c.typeName(found) + "`"},
	}
	if gives {
		d.Help[0] += "; or move the value into a variable of type `" + c.typeName(asked) + "` with a conversion, and lend that variable"
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	for _, p := range []types.Type{found, asked} {
		if label, ok := c.declaredParam(p); ok && c.info.Types.IsParam(p) {
			d.Related = append(d.Related, label)
		}
	}
	c.notOurs(&d, found, asked)
	c.report(d)
}

// lend checks an argument written with `&` against the `inout` parameter it is lent
// to, param when the call names it. Under `&` the only conversion is from a type to an
// interface it implements. A function value that is lent to be called is not
// converted, and is lent also where its type asks its callers for less than the
// parameter's: the function calls it, and stores nothing in its place.
func (c *checker) lend(x *operand, t types.Type, context string, decl int32, param int32) {
	T := &c.info.Types
	if t == types.Invalid {
		x.mode = modeInvalid
		return
	}
	node := x.node
	inner := c.operandOf(node)
	w := c.way(*x, t)
	switch {
	case c.otherForm(x.typ, t) && T.CalledUnder(x.typ) && c.calledOnly(param) && !T.HasCleanup(x.typ) && !T.HasCleanup(t):
		// Lent to be called under the other name of its form: nothing is stored in
		// the place, which is what keeps two types of one form apart under `&`. A
		// type with a cleanup method is told apart everywhere. With `var` the
		// parameter would not take this place.
		c.noteLent(c.narrowLent, param, c.span(node))
	case c.otherForm(x.typ, t):
		more := []string{}
		if o := c.info.Objects[param]; param != 0 && o.Param && o.Mode == types.ModeInout && o.Whole && T.CalledUnder(o.Type) && !T.HasCleanup(x.typ) && !T.HasCleanup(t) {
			// Not for `x inout T` of an instance: there is no `var` to remove.
			if _, byArgument := c.wholeByArgument(param); !byArgument {
				more = append(more, "a function that only calls `"+o.Name+"` needs no `var`: declared `inout`, the parameter is lent a function to call it, and takes one of either type")
			}
		}
		c.lentAsOther(node, x.typ, t, context, decl, more, T.CalledUnder(x.typ) && c.calledOnly(param), param != 0 && c.info.Objects[param].Whole)
		x.mode = modeInvalid
		return
	case c.unsaid(x.typ, t) && T.Underlying(x.typ) != T.Underlying(t):
		// A function that could stand for the other but for a cleanup method: a place
		// of the one type is not lent as the other, also to be called.
		c.lentAcrossCleanup(node, x.typ, t, context, decl)
		x.mode = modeInvalid
		return
	case w.state != wayFound && !T.IsCopy(x.typ) && T.Renames(x.typ, t) && len(c.cleanupsBetween(x.typ, t)) > 0:
		// Two types that a conversion would show as each other, kept apart by a
		// cleanup method: two types with names of their own, or a type parameter
		// that may stand for a type with a cleanup method, or for one that holds
		// it, at any depth. The conversion under `&` is refused too.
		place := *x
		place.node, place.amp = inner, false
		c.lentAcrossSet(node, x.typ, t, c.cleanupsBetween(x.typ, t)[0], context, decl, c.givesAway(place))
		x.mode = modeInvalid
		return
	case w.state == wayFound && len(w.steps) == 0:
	case w.state == wayFound && len(w.steps) == 1 && w.steps[0].Kind == ConvInterface:
		// The function gets the method table and the address of the caller's value.
		if c.storedAsInterface(c.span(node), x.typ, w.steps, "to take every such type, make the function generic, with a constraint that says it shares nothing: a type parameter `T "+pick(T.NumIMethods(t) == 0, "unshared", "interface { unshared; "+c.typeName(t)+" }")+"` in place of `"+c.typeName(t)+"`") {
			x.mode = modeInvalid
			return
		}
		if x.window && T.Under(x.typ) == types.KindSlice {
			for i := 0; i < T.NumIMethods(t); i++ {
				m := T.IMethod(t, i)
				if !m.Whole {
					continue
				}
				if c.standsAt(node) {
					break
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
		if m, grows := T.GrowsThrough(t); grows && T.CalledUnder(x.typ) {
			// A method of the interface may replace the value, and a function value
			// that is lent to be called is not replaced.
			if c.lentInterface(inner, *x, "lent as a `"+c.typeName(t)+"`, which lists `"+m.Name+"` as `inout var`") {
				x.mode = modeInvalid
				return
			}
		}
		c.info.Conv[node] = c.steps(w.steps, x.typ)
	case w.state == wayFound && len(w.steps) == 1 && w.steps[0].Kind == ConvFunc && c.calledOnly(param):
		// Lent to be called: a call through the parameter's type gives the function
		// more than its own type asks for, and nothing is stored in the variable.
		// With `var` the parameter would not take this place.
		c.noteLent(c.narrowLent, param, c.span(node))
	case w.state == wayFound && len(w.steps) == 1 && w.steps[0].Kind == ConvFunc:
		// The function could store in the variable a function that grows its
		// parameter, and the variable's own type lets a window be lent through it.
		d := diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(node) + "` lends " + c.a(x.typ) + ", but " + context + " is `" + c.typeName(t) + "`",
			Primary: diag.Label{Span: c.span(node), Text: "what is lent with `&` can be assigned: `" + c.text(inner) + "` could be given " + c.storedThrough(x.typ, t)},
			Notes:   []string{"a function that takes `inout` can stand where one that takes `inout var` is asked for, but a variable that holds one cannot be lent for writing as if it held the other: what is stored in it through `" + c.typeName(t) + "` may grow its parameter, and `" + c.text(inner) + "` is of a type through which a window may be lent"},
			Help:    []string{"declare a variable of type `" + c.typeName(t) + "`, and lend that"},
		}
		if o := c.info.Objects[param]; param != 0 && o.Param && o.Mode == types.ModeInout && o.Whole && T.CalledUnder(o.Type) {
			// Not for `x inout T` of an instance: there is no `var` to remove.
			if _, byArgument := c.wholeByArgument(param); !byArgument {
				d.Help = append(d.Help, "a function that only calls `"+o.Name+"` needs no `var`: declared `inout`, the parameter is lent a function to call it, and takes one of either type")
			}
		}
		if c.promisesLess(x.typ, t) {
			d.Notes = []string{"a function that changes nothing it captured can stand where a `mutating func` is asked for, but a variable that holds one cannot be lent for writing as if it held the other: what is stored in it through `" + c.typeName(t) + "` may change what it captured, and `" + c.text(inner) + "` is of a type through which a function is called while others read the place"}
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
		}
		c.report(d)
		x.mode = modeInvalid
		return
	case w.state == wayFound:
		d := diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(node) + "` lends " + c.a(x.typ) + ", but " + context + " is `" + c.typeName(t) + "`",
			Primary: diag.Label{Span: c.span(node), Text: "a borrow cannot be wrapped into " + c.a(t)},
			Notes:   []string{"`&` lends the place itself, so that the function can change it; a value wrapped for the call would be a new one, and what the function did to it would be lost"},
			Help:    []string{"declare a variable of type `" + c.typeName(t) + "`, and lend that"},
		}
		if len(w.steps) == 1 && w.steps[0].Kind == ConvChan {
			d.Primary.Text = "what is lent with `&` can be assigned: `" + c.text(inner) + "` could be given a channel that is used one way only"
			d.Notes = []string{c.a(x.typ) + " can be stored where " + c.a(t) + " is asked for, but a variable that holds one cannot be lent for writing as if it held the other: what comes back through `" + c.typeName(t) + "` may do less than `" + c.text(inner) + "` promises"}
		}
		if len(w.steps) == 1 && w.steps[0].Kind == ConvRaw {
			// The same address either way, but what is stored through the borrow
			// would no longer say what it points at.
			d.Primary.Text = "what is lent with `&` can be assigned: `" + c.text(inner) + "` could be given the address of anything"
			d.Notes = []string{c.a(x.typ) + " can be stored where " + c.a(t) + " is asked for, but a variable that holds one cannot be lent for writing as if it held the other: what comes back through `" + c.typeName(t) + "` no longer says what it points at"}
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
		}
		c.report(d)
		x.mode = modeInvalid
		return
	case c.goesLent(*x, t):
		if c.onlyRead(inner, "`"+c.text(node)+"` lends for writing what") {
			x.mode = modeInvalid
			return
		}
		if c.sealed(x.root, node) {
			c.frozen(node, x.root, "`"+c.text(node)+"` lends `"+c.text(inner)+"` for writing")
			x.mode = modeInvalid
			return
		}
		y := *x
		y.node, y.amp = inner, false
		c.lendsAbsent(y, "`"+c.text(inner)+"` "+c.lost(x.typ)+", but "+context+" is `"+c.typeName(t)+"`", true)
		x.mode = modeInvalid
		return
	case T.IsDynamic(t):
		y := *x
		y.node = inner
		c.doesNotImplement(y, x.typ, t, context, decl)
		x.mode = modeInvalid
		return
	case c.promised(t, x.typ) != types.Invalid:
		// A function that may change what it captured, lent where a type that
		// promises otherwise is asked for.
		y := *x
		y.node = inner
		// A place of a type with a cleanup method, or one lent to `inout var`, is lent
		// only as the type it has: the word in the parameter's type is not enough.
		whole := param != 0 && c.info.Objects[param].Whole
		asIs := c.promised(t, x.typ) == t && (T.HasCleanup(x.typ) || whole) && x.typ != T.Mutating(T.Underlying(t))
		c.brokenPromise(y, node, t, c.promised(t, x.typ), context, decl, asIs)
		x.mode = modeInvalid
		return
	case c.renamedApart(x.typ, t):
		// Two types with names of their own and one form, or optionals of them: a
		// conversion says that the one is seen as the other, under `&` as well.
		place := *x
		place.node, place.amp = inner, false
		c.lentRenamed(node, place, t, context, decl, param != 0 && c.info.Objects[param].Whole)
		x.mode = modeInvalid
		return
	default:
		y := *x
		y.node = inner
		told := len(c.diags)
		c.placeWanted = true
		c.wrongType(inner, c.kindOf(y), c.describe(y), t, context, decl, false)
		c.placeWanted = false
		if len(c.diags) == told+1 {
			c.lentAsParam(told, node, x.typ, t, param != 0 && c.info.Objects[param].Whole)
		}
		x.mode = modeInvalid
		return
	}
	if c.onlyRead(inner, "`"+c.text(node)+"` lends for writing what") {
		x.mode = modeInvalid
		return
	}
	if c.sealed(x.root, node) {
		c.frozen(node, x.root, "`"+c.text(node)+"` lends `"+c.text(inner)+"` for writing")
		x.mode = modeInvalid
		return
	}
	if or := c.lostOn(node); or != 0 {
		c.lostLent(node, or)
		x.mode = modeInvalid
		return
	}
	c.changes(x.root, node, changeLend)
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
	if o.Type != types.Invalid && T.CalledUnder(o.Type) {
		c.calledTo(x, param)
		return
	}
	if o.Type != types.Invalid && o.Whole && T.LendsUnder(o.Type) {
		c.lentVariable(x, param, context, decl)
		return
	}
	if o.Type == types.Invalid || T.Under(o.Type) != types.KindSlice || T.Under(x.typ) != types.KindSlice {
		return
	}
	if !o.Whole && c.ranged(x.root) {
		if _, seen := c.loopLent[param]; !seen {
			c.loopLent[param] = c.span(x.node)
		}
	}
	if o.Whole {
		if held, t, reached := c.heldHere(c.bare(c.operandOf(x.node))); reached && c.heldWhole(c.operandOf(x.node), held, t, "lent as the variable that owns the slice") {
			x.mode = modeInvalid
			return
		}
	}
	if !x.window {
		return
	}
	if !o.Whole {
		// A window is taken here, so the variable may be given one further down.
		if _, seen := c.windowLent[param]; !seen && c.placeBehind(x.node) == 0 {
			c.windowLent[param] = c.span(x.node)
		}
		return
	}
	if c.standsAt(x.node) {
		// A local that stands for a place which owns its slice is lent as that place.
		return
	}
	declared := diag.Label{}
	if written, ok := c.wholeByArgument(param); ok {
		// The declaration says `inout T`, and the type argument is a slice.
		if decl != 0 {
			declared = diag.Label{Span: c.span(decl), Text: "declared `inout " + T.String(written) + "` here, with a type parameter that stands for `" + T.String(o.Type) + "` in this call: the function may give it another slice"}
		}
		c.wholeNeeded(*x, c.operandOf(x.node), context+" takes a whole slice", declared, "a function that only writes elements names the slice in its parameter, as in `inout []E`, and then takes a window")
		x.mode = modeInvalid
		return
	}
	if decl != 0 {
		declared = diag.Label{Span: c.span(decl), Text: "declared `inout var` here: the function may grow it"}
	}
	c.wholeNeeded(*x, c.operandOf(x.node), context+" is `inout var`", declared, "a function that only writes elements needs no `var`: "+context+" can then be declared `inout`, and takes a window")
	x.mode = modeInvalid
}

// calledTo checks a function value that is lent for writing against the parameter it
// goes to. A parameter that is declared `inout var` takes the variable that holds the
// value, which a function value that is itself only lent to be called is not. One
// without the word takes any function value; what a `var` parameter would not take is
// remembered, so that no message offers the word for a parameter with such a caller.
func (c *checker) calledTo(x *operand, param int32) {
	o := c.info.Objects[param]
	inner := c.operandOf(x.node)
	if o.Whole {
		if c.lentInterface(inner, *x, "lent as the variable that holds it") {
			x.mode = modeInvalid
		}
		return
	}
	c.noteCalled(param, len(x.lenders) > 0, inner, x.node)
}

// noteCalled remembers, for a parameter or receiver of a function type that is lent
// to be called, a use that lends it what the word `var` would not take as it is: a
// function value that borrows, one that is itself lent to be called, a borrow, or a
// local that holds a function literal or a method value, which borrows what it
// captured for as long as it is only called.
func (c *checker) noteCalled(param int32, borrows bool, inner int32, at int32) {
	if param == 0 {
		return
	}
	found := borrows
	if id := c.bare(inner); c.tree.Node(id).Kind == syntax.NodeIdent {
		if obj := c.info.Ref[id]; obj != 0 {
			o := c.info.Objects[obj]
			// A literal that captures nothing owns nothing it could copy: lent as the
			// variable that holds it, it stays what it is.
			lit := o.Lit != 0 && int(o.Lit-1) < len(c.info.Funcs) && len(c.info.Funcs[o.Lit-1].Captures) > 0
			found = found || c.calledOnly(obj) || len(o.Lenders) > 0 || o.Borrow || lit || o.Bound != 0
		}
	}
	if !found {
		return
	}
	c.noteLent(c.calledLent, param, c.span(at))
}

// noteLent records, in one of the maps of what a parameter is lent, the first call
// that lends param such a place. For a parameter of an instance the parameter of the
// declaration is recorded too: that is the one a message on the body speaks of.
func (c *checker) noteLent(lent map[int32]source.Span, param int32, at source.Span) {
	if _, seen := lent[param]; !seen {
		lent[param] = at
	}
	if declared := c.declaredParam0(param); declared != 0 {
		if _, seen := lent[declared]; !seen {
			lent[declared] = at
		}
	}
}

// declaredParam0 returns, for a parameter of an instance, the parameter of the
// declaration that the instance was made from, and 0 for any other parameter.
func (c *checker) declaredParam0(param int32) int32 {
	o := c.info.Objects[param]
	if o.Func < 0 || int(o.Func) >= len(c.info.Funcs) || c.info.Funcs[o.Func].Of == 0 {
		return 0
	}
	f := c.info.Funcs[o.Func]
	t := c.info.Funcs[f.Of-1]
	for k, p := range f.Params {
		if p == param && k < len(t.Params) {
			return t.Params[k]
		}
	}
	return 0
}

// lentVariable checks what is lent to a parameter of an interface type that is declared
// `inout var`, or that an instance has for an `inout T` whose T stands for the interface
// type: the function may give the caller's variable another value of the interface, so
// what is lent is a variable of the interface type itself. A variable of a type that
// implements the interface is none, and neither is an interface value that only lends
// what it holds.
func (c *checker) lentVariable(x *operand, param int32, context string, decl int32) {
	T := &c.info.Types
	o := c.info.Objects[param]
	inner := c.operandOf(x.node)
	written, byArgument := c.wholeByArgument(param)
	if c.info.Conv[x.node] != 0 {
		// The value would be lent under the interface, where it is.
		c.info.Conv[x.node] = 0
		t := c.typeName(o.Type)
		primary := "`" + c.text(inner) + "` holds " + c.a(x.typ) + " alone, and the function may store any `" + t + "` in what it is lent"
		if T.IsDynamic(x.typ) {
			// Another interface type: what it holds may fit, and the variable is of
			// one type all the same.
			primary = "`" + c.text(inner) + "` is a variable of type `" + c.typeName(x.typ) + "`, and what the function is lent is a variable of type `" + t + "`: a variable has one type"
		}
		d := diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(x.node) + "` lends " + c.a(x.typ) + ", and " + context + " takes a variable of type `" + t + "`",
			Primary: diag.Label{Span: c.span(x.node), Text: primary},
			Notes:   []string{"a parameter of an interface type that is declared `inout var` is the caller's variable, which the function may give another value: the variable has to be of the interface type itself, so that every value the function may store fits in it"},
			Help:    []string{"declare a variable of type `" + t + "`, and lend that"},
		}
		if byArgument {
			d.Notes = []string{"`inout " + T.String(written) + "` is the caller's variable for every type `" + T.String(written) + "` may stand for, and the function may give it another value: here `" + T.String(written) + "` stands for `" + t + "`, so the variable has to be of that type itself, and every value the function may store then fits in it"}
			if decl != 0 {
				d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: "declared `inout " + T.String(written) + "` here, with a type parameter that stands for `" + t + "` in this call"})
			}
		} else {
			if decl != 0 {
				d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: "declared `inout var` here: the function may give it another value"})
			}
			d.Help = append(d.Help, "a function that only calls the methods of the value needs no `var`: "+context+" can then be declared `inout`, and takes a value of any type that implements `"+t+"`")
		}
		c.report(d)
		x.mode = modeInvalid
		return
	}
	if c.lentInterface(inner, *x, "lent as the variable that holds it") {
		x.mode = modeInvalid
	}
}

// wholeByArgument reports whether a parameter of an instance takes the whole slice
// only because its type parameter stands for a slice, as `x inout T` does in `F[[]int]`,
// and gives the type as the declaration writes it.
func (c *checker) wholeByArgument(param int32) (types.Type, bool) {
	o := c.info.Objects[param]
	if o.Func < 0 || c.info.Funcs[o.Func].Of == 0 {
		return types.Invalid, false
	}
	f := c.info.Funcs[o.Func]
	t := c.info.Funcs[f.Of-1]
	for k, p := range f.Params {
		if p == param && k < len(t.Params) && !c.info.Objects[t.Params[k]].Whole {
			return c.info.Objects[t.Params[k]].Type, true
		}
	}
	return types.Invalid, false
}

// wholeNeeded reports a window where the variable that owns a slice is needed: what is
// lent to a parameter declared `inout var`, the receiver of a method that takes it so,
// or a value seen as an interface that lists such a method. node is the window as it
// is written, lead the first half of the message, declared a label on the declaration
// that asks for the variable, and otherwise a last way out, or nothing. A conversion
// around a window shows the same window, so the message is about what is in it.
func (c *checker) wholeNeeded(x operand, node int32, lead string, declared diag.Label, otherwise string) {
	inner := c.bare(node)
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
	// What a help lends in place of the window keeps the conversions around it.
	as := func(place string) string {
		if c.strip(node) == inner {
			return "`&" + place + "`"
		}
		around, in := c.span(node), c.span(inner)
		src := c.tree.File.Text
		return "`&" + shortened(src[around.Start:in.Start]+place+src[in.End:around.End]) + "`"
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
		from := int32(0)
		if o.From != 0 && c.isBorrow(o.From) {
			from = c.strip(c.operandOf(o.From))
		}
		at, again := c.rebound(o.Name)
		held := from
		if held != 0 && c.tree.Node(held).Kind == syntax.NodeOr {
			held = c.strip(c.tree.Node(held).A)
		}
		switch {
		case held != 0 && c.tree.Node(held).Kind == syntax.NodeTypeAssert:
			// What an interface value holds: nothing says whether it was lent a part.
			d.Related = append(d.Related, diag.Label{Span: c.span(held), Text: "this borrows what an interface value holds, and an interface value may have been lent a part of a slice"})
			asked := c.strip(c.tree.Node(held).A)
			if c.tree.Node(asked).Kind == syntax.NodeIdent && c.info.Ref[asked] != 0 && !c.info.Objects[c.info.Ref[asked]].Param {
				// A variable of the function: it owns what it holds, which can leave it.
				d.Help = append(d.Help, "take the value out of the interface value, without `&`: a variable that holds it owns its slice")
			} else {
				d.Help = append(d.Help, "lend the variable that owns the slice in place of `"+o.Name+"`")
			}
		case from != 0 && c.tree.Node(from).Kind == syntax.NodeIdent && c.info.Ref[from] != 0 && c.info.Objects[c.info.Ref[from]].Param && c.holdsWindow(from):
			// A borrow of a parameter that is a window of its caller's slice.
			param := c.info.Objects[c.info.Ref[from]]
			d.Related = append(d.Related, diag.Label{Span: c.span(param.Ident), Text: "`" + param.Name + "` is declared `inout`, without `var`: a window of the caller's slice"})
			d.Help = append(d.Help, "declare `"+param.Name+"` as `inout var` when its callers lend it variables: `"+o.Name+"` is then that variable")
		case from != 0 && c.stands(from):
			// A borrow of a variable that is the place: the variable can be lent.
			d.Help = append(d.Help, "`"+c.text(from)+"` is the place that owns the slice: lend "+as(c.text(from)))
		case from != 0 && again && at != 0 && c.refusedAgain[at] && !o.ReadOnly && c.tree.Node(from).Kind != syntax.NodeSlice && !c.holdsWindow(from):
			// The assignment that makes the variable a window was reported: without
			// it the variable is the place, and this use is fine.
			return
		case from != 0 && again && at != 0 && !o.ReadOnly && c.tree.Node(from).Kind != syntax.NodeSlice && !c.holdsWindow(from):
			// Declared from a place that owns its slice, and given another value
			// somewhere: from then on it has a length of its own.
			d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: c.givenAgain(o.Name, at)})
			d.Help = append(d.Help, "declare another variable for the other value: without it, `"+o.Name+"` is the place it was declared from, `"+o.Name+" := "+c.text(o.From)+"`, and can be lent with "+as(o.Name))
		default:
			d.Help = append(d.Help, "lend the variable that owns the slice in place of `"+o.Name+"`")
		}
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
			d.Help = append(d.Help, "lend the whole slice: "+as(c.text(n.A)))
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
	if o.Func >= 0 && mode == types.ModeInout {
		if by := c.lentByLock(o.Func); strings.HasPrefix(by, "R") {
			return "`" + by + "` lends the value for reading, to many goroutines at a time: to change it, call `" + by[1:] + "`, with the parameter `" + o.Name + " inout " + c.typeName(o.Type) + "`"
		}
	}
	if o.Loop && mode == types.ModeSink {
		return "a function whose `yield` takes the value with `sink` gives each value to the loop, as `func(yield func(_ sink " + c.typeName(o.Type) + ") bool)` does"
	}
	if by := c.changesInLoop(obj); by != "" {
		return "to change the values where they are, range over `" + by + "`, whose `yield` takes them with `inout`"
	}
	if o.Loop {
		return "to change the values where they are, range over a function whose `yield` takes them with `inout`, as `func(yield func(_ inout " + c.typeName(o.Type) + ") bool)` does"
	}
	listed := c.listedToo(obj, mode)
	if mode == types.ModeSink {
		declared := c.typeName(o.Type)
		if c.takesRest(obj) {
			declared = "..." + strings.TrimPrefix(declared, "[]")
		}
		return "to take the value over, declare the " + c.what(obj) + " `sink`: `" + o.Name + " sink " + declared + "`; the caller then gives it away" + listed
	}
	if c.takesRest(obj) {
		// The values of such a parameter are put in a slice that is made for the call.
		return "to change the caller's value, declare the parameter `inout`, without the `...`: `" + o.Name + " inout " + c.typeName(o.Type) + "`; the caller then passes a slice with `&`" + listed
	}
	if T := &c.info.Types; T.Under(o.Type) == types.KindPointer && T.Kind(o.Type) != types.KindNamed {
		// What Go writes as a pointer parameter that the function changes.
		return "to change the caller's value, declare the " + c.what(obj) + " `inout`, with the type the pointer owns: `" + o.Name + " inout " + c.typeName(T.Elem(o.Type)) + "`; the caller then passes a variable as `&x`, and what a pointer owns as `&*p`" + listed
	}
	if o.Func >= 0 && c.info.Funcs[o.Func].Recv == obj {
		// A receiver is written before the method, with no `&`.
		return "to change the caller's value, declare the receiver `inout`: `" + o.Name + " inout " + c.typeName(o.Type) + "`; a call of the method is written as before" + listed
	}
	return "to change the caller's value, declare the " + c.what(obj) + " `inout`: `" + o.Name + " inout " + c.typeName(o.Type) + "`; the caller then passes it with `&`" + listed
}

// takesRest reports whether a variable is a `...` parameter.
func (c *checker) takesRest(obj int32) bool {
	o := c.info.Objects[obj]
	if !o.Param || o.Func < 0 {
		return false
	}
	f := c.info.Funcs[o.Func]
	return f.Sig != types.Invalid && c.info.Types.Variadic(f.Sig) && len(f.Params) > 0 && f.Params[len(f.Params)-1] == obj
}

// listedToo returns what is added to a help that gives a parameter or the receiver of a
// method another mode, where an interface lists the method as it is: the type implements
// the interface only when both say the same. It returns "" for every other parameter, and
// for a receiver that the interface lists in the new mode already.
func (c *checker) listedToo(obj int32, mode types.Mode) string {
	T := &c.info.Types
	o := c.info.Objects[obj]
	if !o.Param || o.Func < 0 || !c.info.Funcs[o.Func].Method {
		return ""
	}
	f := c.info.Funcs[o.Func]
	for _, l := range c.info.Objects {
		if l.Kind != ObjType || l.state != resolved || l.Type == types.Invalid || T.Under(l.Type) != types.KindInterface {
			continue
		}
		if i := T.IMethodSpelled(l.Type, f.Name); i >= 0 && T.IMethod(l.Type, i).Sig == f.Sig && !(f.Recv == obj && T.IMethod(l.Type, i).Mode == mode) {
			return "; the interface `" + c.typeName(l.Type) + "` lists `" + f.Name + "`, and has to list it the same way"
		}
	}
	return ""
}

// wrapped reports whether an expression goes through an implicit conversion that stores
// it in a new value: an optional, a result or a union. A value that is lent as an
// interface value is not stored, and neither is a function that is seen under a type
// that asks its callers for more.
func (c *checker) wrapped(node int32) bool {
	for step := c.info.Conv[node]; step != 0; step = c.info.Convs[step].Next {
		if k := c.info.Convs[step].Kind; k != ConvInterface && k != ConvFunc && k != ConvRaw && k != ConvChan {
			return true
		}
	}
	return false
}

// mayBeCleaned reports whether a value of a type is cleaned up as a whole: the type
// has a cleanup method, or is a type parameter that may stand for a type that has one.
func (c *checker) mayBeCleaned(t types.Type) bool {
	T := &c.info.Types
	if T.Under(t) != types.KindParam {
		return T.HasCleanup(t)
	}
	set, known := T.StandsFor(t)
	if !known {
		return true
	}
	for _, each := range set {
		if T.HasCleanup(each) {
			return true
		}
	}
	return false
}

// cleanedOnTheWay looks at the embedded fields that a selector passes on its way from
// the value at node to the field it names, and returns the one nearest to the field
// whose type is cleaned up as a whole, as the program would write it, with its type;
// an empty text when there is none.
func (c *checker) cleanedOnTheWay(node int32, sel types.Selection) (string, types.Type) {
	T := &c.info.Types
	t := c.info.TypeOf[c.bare(node)]
	if sel.Kind != types.FieldSel || len(sel.Path) < 2 || t == types.Invalid {
		return "", types.Invalid
	}
	written, found, foundType := c.text(node), "", types.Invalid
	for i := 0; i+1 < len(sel.Path); i++ {
		if T.Points(t) || T.Under(t) == types.KindRaw {
			t = T.Elem(T.Underlying(t))
		}
		if T.Under(t) != types.KindStruct || int(sel.Path[i]) >= T.NumFields(t) {
			break
		}
		f := T.Field(t, int(sel.Path[i]))
		written += "." + f.Name
		t = f.Type
		if c.mayBeCleaned(t) {
			found, foundType = written, t
		}
	}
	return found, foundType
}

// staysTogether reports whether a field stays in the value of type t that a selector
// finds it in: the value, or an embedded field on the way to the one that is named, is
// cleaned up as a whole.
func (c *checker) staysTogether(t types.Type, sel types.Selection) bool {
	T := &c.info.Types
	for i, at := range sel.Path {
		if c.mayBeCleaned(t) {
			return true
		}
		if i+1 == len(sel.Path) || T.Under(t) != types.KindStruct || int(at) >= T.NumFields(t) {
			return false
		}
		t = T.Field(t, int(at)).Type
	}
	return false
}

// cleanedAsMade looks at a value that no variable holds and that a field is read out of,
// through the conversions written around it and behind a pointer, and returns the
// outermost form of it whose type is cleaned up as a whole, as the program would write
// it, with its type; an empty text when there is none.
func (c *checker) cleanedAsMade(node int32) (string, types.Type) {
	T := &c.info.Types
	for {
		node = c.strip(node)
		t := c.info.TypeOf[node]
		if t == types.Invalid {
			return "", types.Invalid
		}
		behind := T.Points(t)
		if behind {
			t = T.Elem(T.Underlying(t))
		}
		if c.mayBeCleaned(t) {
			if behind {
				return c.starred(node), t
			}
			return c.text(node), t
		}
		n := c.tree.Node(node)
		if n.Kind != syntax.NodeCall || c.info.Calls[node].Kind != CallConversion || c.tree.ListLen(n.B) != 1 {
			return "", types.Invalid
		}
		node = c.tree.ListAt(n.B, 0)
	}
}

// heldByNone is what movable says of a place inside of a value that the expression made.
const heldByNone = "a value that no variable holds"

// movable reports whether a value of a move type can be taken out of a place: the
// place is a whole local variable or `sink` parameter, or a field of one. When it
// cannot, the second result says what the place is part of, to follow "out of".
func (c *checker) movable(x operand) (bool, string) {
	T := &c.info.Types
	if by := c.sharedOn(x.node); by != 0 {
		return false, "what `" + c.text(by) + "` shares"
	}
	// The innermost step that leaves the variable: an element of a slice, an entry of
	// a map. A field of it is as much inside the collection as the element is.
	inner := c.bare(x.node)
	pointer := int32(0)
	// cleaned is the value that is cleaned up as a whole and that the field belongs to,
	// as it is written. A field that is reached through embedded fields belongs to each
	// of them: one with a cleanup method is cleaned up as a whole, as the value is.
	cleaned, cleanedType := "", types.Invalid
	for {
		n := c.tree.Node(inner)
		if n.Kind == syntax.NodeSelector {
			if at := c.info.Sel[inner]; at != 0 && cleaned == "" {
				cleaned, cleanedType = c.cleanedOnTheWay(n.A, c.info.Selections[at])
			}
			if x.root == 0 && cleaned == "" {
				cleaned, cleanedType = c.cleanedAsMade(n.A)
			}
			inner = c.bare(n.A)
		} else if n.Kind == syntax.NodeCall && c.info.Calls[inner].Kind == CallConversion && c.tree.ListLen(n.B) == 1 {
			// A conversion shows the same value under another type: the value is
			// where its operand is.
			inner = c.bare(c.tree.ListAt(n.B, 0))
		} else if n.Kind == syntax.NodeUnary && n.Op == syntax.Mul && T.Under(c.info.TypeOf[c.bare(n.A)]) == types.KindPointer {
			// What a pointer points at leaves the heap with the pointer, so the
			// pointer has to leave its place as well.
			inner = c.bare(n.A)
		} else {
			break
		}
		if t := c.info.TypeOf[inner]; pointer == 0 && t != types.Invalid && T.Under(t) == types.KindPointer {
			pointer = inner // the field is read through this pointer
		}
		if t := c.info.TypeOf[inner]; cleaned == "" && t != types.Invalid && c.mayBeCleaned(t) {
			cleaned, cleanedType = c.text(inner), t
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
	// whole names the value that is cleaned up as a whole and that the field belongs to;
	// an empty text when there is none.
	whole := ""
	if cleaned != "" {
		whole = "`" + cleaned + "`, " + hasCleanup(c.typeName(cleanedType))
		if T.Under(cleanedType) == types.KindParam {
			// A type parameter: the type with the cleanup method is one it may stand for.
			whole = "`" + cleaned + "`, " + mayHaveCleanup(c.typeName(cleanedType))
		}
	}
	if x.root == 0 {
		if part == "" && c.rawReceiver(x) {
			part = rawStorage + "`" + c.text(x.node) + "` points at"
		}
		if pointer := c.behindRaw(x.node); part == "" && pointer != 0 {
			part = rawStorage + "`" + c.text(pointer) + "` points at"
		}
		if part == "" {
			part = whole
		}
		if part == "" {
			part = heldByNone
		}
		return false, part
	}
	o := c.info.Objects[x.root]
	name := "`" + c.asWritten(x.root) + "`"
	if o.undecided && o.consumedAt == 0 && c.tree.Node(inner).Kind == syntax.NodeIdent {
		c.info.Objects[x.root].consumedAt = x.node
	}
	if c.captured(x.root) && !c.mayGive(x.root) {
		return false, "the variable " + name + ", which the function literal captured"
	}
	switch {
	case o.Func == -1:
		return false, "the package variable " + name
	case o.field != 0:
		return false, "what " + name + " borrows"
	case o.call != 0 && c.cursorRead(o.call) != 0:
		return false, "the graph, which `" + c.text(c.cursorRead(o.call)) + "` only reads"
	case o.call != 0 && o.Source != 0:
		return false, "`" + c.asWritten(o.Source) + "`, which " + name + " only lends"
	case o.call != 0:
		return false, "the place that " + name + " only lends"
	case o.Borrow && o.From != 0:
		return false, "`" + c.borrowedPlace(o.From) + "`, which " + name + " only borrows"
	case o.Borrow:
		return false, "the place that " + name + " only borrows"
	case o.Param && o.Loop && o.Mode == types.ModeDefault:
		return false, "the loop variable " + name + ", which " + c.rangedBy(x.root) + " lends for the turn"
	case o.Param && o.Loop && o.Mode == types.ModeInout:
		return false, "the loop variable " + name + ", which " + c.rangedBy(x.root) + " lends for the turn, to be changed where it is"
	case o.Param && o.Mode == types.ModeDefault:
		return false, "the " + c.what(x.root) + " " + name + ", which the caller lent"
	case o.Param && o.Mode == types.ModeInout:
		return false, "the " + c.what(x.root) + " " + name + ", which the caller lent for writing"
	case part != "":
		return false, part
	case whole != "":
		return false, whole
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

// rawReceiver reports whether an operand is what a raw pointer points at, named by the
// pointer alone: the receiver of `p.M()`, which is the place `*p`.
func (c *checker) rawReceiver(x operand) bool {
	if x.mode != modeVar || x.root != 0 || x.node == 0 {
		return false
	}
	t := c.info.TypeOf[x.node]
	return t != types.Invalid && t != x.typ && c.info.Types.Under(t) == types.KindRaw
}

// starred writes the place a raw pointer expression points at.
func (c *checker) starred(pointer int32) string {
	switch c.tree.Node(pointer).Kind {
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeParen, syntax.NodeCall, syntax.NodeIndex:
		return "*" + c.text(pointer)
	}
	return "*(" + c.text(pointer) + ")"
}

// rawStorage is how movable starts the name of a place behind a raw pointer.
const rawStorage = "the storage that "

// mayHaveCleanup is how movable names a value of a type parameter whose fields stay
// together in the uses of the function for a type with a cleanup method.
func mayHaveCleanup(name string) string {
	return "whose type `" + name + "` may stand for a type with a cleanup method"
}

// hasCleanup is how movable names a value whose fields stay together.
func hasCleanup(name string) string {
	return "whose type `" + name + "` has a cleanup method"
}

// givesAway reports whether the value of an operand could be moved into a variable,
// which is what consume asks, and reports nothing. It is asked where a help is worded,
// so that the move is named only where it compiles. A window owns no value to give.
func (c *checker) givesAway(x operand) bool {
	if x.mode == modeInvalid || x.typ == types.Invalid || x.window {
		return false
	}
	if x.mode != modeVar && !x.place {
		return true
	}
	if x.root != 0 {
		// movable notes where a parameter whose mode is not decided yet is taken
		// over; a question asked for a help decides nothing.
		was := c.info.Objects[x.root].consumedAt
		defer func() { c.info.Objects[x.root].consumedAt = was }()
	}
	ok, _ := c.movable(x)
	return ok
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
	switch {
	case !ok && c.takenAfterAll(*x):
		return true
	case !ok:
		c.cannotMove(*x, how, from)
	case c.captured(x.root) && len(c.info.Objects[x.root].Lenders) > 0:
		c.carriedTaken(*x)
	default:
		c.gave(*x)
		return true
	}
	x.mode = modeInvalid
	return false
}

// swapFor returns, for a value of the assignment that exchanges two places, the call
// of swap that does the same: `swap(&a, &b)`. For any other value it returns "".
func (c *checker) swapFor(node int32) string {
	if c.exchange == 0 {
		return ""
	}
	n := c.tree.Node(c.exchange)
	node = c.strip(node)
	first, second := c.strip(c.tree.ListAt(n.B, 0)), c.strip(c.tree.ListAt(n.B, 1))
	if node != first && node != second || !c.swappable(first, second) {
		return ""
	}
	return "swap(&" + c.text(c.tree.ListAt(n.A, 0)) + ", &" + c.text(c.tree.ListAt(n.A, 1)) + ")"
}

// swappable reports whether swap takes the two places of the assignment that exchanges
// them. first is checked by then: it is written as the second place is, and the first
// place of the assignment has the type of second.
func (c *checker) swappable(first int32, second int32) bool {
	T := &c.info.Types
	n := c.tree.Node(c.exchange)
	place := c.strip(c.tree.ListAt(n.A, 0))
	if a, b := c.info.TypeOf[place], c.info.TypeOf[first]; a == types.Invalid || a != b {
		return false
	}
	for _, node := range []int32{place, first} {
		at := c.tree.Node(node)
		if at.Kind == syntax.NodeIndex && c.info.TypeOf[at.A] != types.Invalid && T.Under(c.info.TypeOf[at.A]) == types.KindMap {
			return false // an entry of a map stands in no place
		}
		root := c.rootOf(node)
		if root == 0 || c.sealed(root, node) {
			return false
		}
	}
	return c.lentTogether(place, first)
}

// lentTogether reports whether swap may be lent two places at once, as the ownership
// checker sees them. Two parts of one variable are two elements, or lie apart in it. Where
// a borrow is on the way to one of them, all that it borrows is lent for as long as the
// borrow is used, so that has to lie apart from the other place.
func (c *checker) lentTogether(a int32, b int32) bool {
	from, to := c.reachedBy(a), c.reachedBy(b)
	for i, p := range from {
		for j, q := range to {
			if p.root != q.root && p.root != 0 && q.root != 0 {
				continue
			}
			if p.place == 0 || q.place == 0 {
				return false // nothing says that the two lie apart
			}
			apart, alike := c.lieApart(p.place, q.place)
			return apart || alike && i == 0 && j == 0
		}
	}
	return true
}

// lentPart is a variable, and the part of it that a place is reached through: the node of
// an expression, or 0 where only the variable is known. The variable is 0 as well where
// nothing is known.
type lentPart struct {
	root  int32
	place int32
}

// reachedBy returns a place, and after it what each borrow and each window on the way to
// it was made from, as far as the chain goes.
func (c *checker) reachedBy(node int32) []lentPart {
	out := []lentPart{{root: c.rootOf(node), place: node}}
	seen := map[int32]bool{}
	for i := 0; i < len(out); i++ {
		root := out[i].root
		o := c.info.Objects[root]
		if root == 0 || seen[root] || o.Kind != ObjVar || o.Param || !(o.Borrow || o.Window) {
			continue
		}
		seen[root] = true
		again := false
		for _, b := range c.binds {
			again = again || b.borrow == root && b.at != 0
		}
		from := c.madeFrom(root)
		switch part := c.rootOf(from); {
		case !again && c.givenPlace(o.Name) != 0:
			// An assignment further on in the function gives it another place, which a
			// loop may come back from.
			out = append(out, lentPart{})
		case !again && part != 0:
			out = append(out, lentPart{root: part, place: from})
		default:
			// An assignment gave it another place, or it was made from what is no place
			// of a variable as it is written, such as the result of a call.
			for _, part := range c.reached(root) {
				if part != root {
					out = append(out, lentPart{root: part})
				}
			}
		}
	}
	return out
}

// madeFrom returns the place that a borrow or a window was declared from, a node, or 0. The
// variable of a loop stands for an element of what the loop ranges over. What an `or` or a
// type assertion finds under a `&` lies in the place that it looks into.
func (c *checker) madeFrom(obj int32) int32 {
	o := c.info.Objects[obj]
	from := o.From
	for i := 0; from == 0 && i < len(c.tree.Nodes); i++ {
		n := c.tree.Nodes[i]
		if n.Kind != syntax.NodeRange || n.Op != syntax.Define {
			continue
		}
		for k := 0; k < c.tree.ListLen(n.A); k++ {
			if c.tree.ListAt(n.A, k) == o.Ident {
				from = n.B
			}
		}
	}
	from = c.bare(from)
	if !c.isBorrow(from) {
		return from
	}
	from = c.bare(c.operandOf(from))
	for c.tree.Node(from).Kind == syntax.NodeOr || c.tree.Node(from).Kind == syntax.NodeTypeAssert {
		from = c.bare(c.tree.Node(from).A)
	}
	return from
}

// lieApart compares two parts of one variable, by the steps that lead from the variable to
// each.
//
// # Returns
//
// Whether they lie apart, as two fields of one struct do, whatever is written before and
// after them; and whether they are two elements, or the same part of two elements, which
// are one place or two that do not overlap.
func (c *checker) lieApart(a int32, b int32) (bool, bool) {
	from, to := c.stepsTo(a), c.stepsTo(b)
	indexed := false
	for i := 0; i < len(from) && i < len(to); i++ {
		if from[i] != to[i] {
			return true, false
		}
		indexed = indexed || from[i] == anyIndex
	}
	return false, indexed && len(from) == len(to)
}

// anyIndex is the step to an element of a slice or an array, or to an entry of a map: no
// two of them are told apart.
const anyIndex = int32(-1)

// stepsTo returns the steps from a variable to a part of it: the index of each field, and
// anyIndex. What a pointer owns and what a window shows need no step of their own, since
// there is one way on from either.
func (c *checker) stepsTo(node int32) []int32 {
	node = c.bare(node)
	out := []int32{}
	switch n := c.tree.Node(node); n.Kind {
	case syntax.NodeSelector:
		if c.info.Sel[node] != 0 && c.lentAt(node) == 0 {
			out = c.stepsTo(n.A)
			out = append(out, c.info.Selections[c.info.Sel[node]].Path...)
		}
	case syntax.NodeIndex:
		out = c.stepsTo(n.A)
		out = append(out, anyIndex)
	case syntax.NodeSlice, syntax.NodeUnary:
		return c.stepsTo(n.A)
	}
	return out
}

// swapInstead turns the message about a value of the assignment that exchanges two
// places into the one message of the statement, whose fix exchanges the values where
// they are: `a, b = b, a` becomes `swap(&a, &b)`. It is offered only where replace or
// take would be, since swap takes the places they take. It returns false for the
// second value, whose message the first one already gave.
func (c *checker) swapInstead(d *diag.Diagnostic, node int32) bool {
	if c.exchangeSaid {
		return false
	}
	c.exchangeSaid = true
	d.Notes = append(d.Notes, "an assignment that exchanges two values takes each out of its place before it stores the other, and this place cannot be left empty in between; `swap` exchanges the two values where they are")
	d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(c.exchange), Replacement: c.swapFor(node), Text: "exchange the two values in place"})
	return true
}

// keptFirst returns, for a part of a value that no variable holds, the declaration of a
// variable for that value, and the part written with the variable: `whole := mk()` and
// `whole.pair[1]` for `mk().pair[1]`. Nothing can be written to the part itself, and no
// borrow of it outlives its statement. ok is false for a part of a variable, for what a
// raw pointer points at, and outside a function, where no variable can be declared before.
func (c *checker) keptFirst(x operand) (declared string, part string, ok bool) {
	if x.root != 0 || c.fn < 0 || c.rawReceiver(x) || c.behindRaw(x.node) != 0 {
		return "", "", false
	}
	node := c.bare(x.node)
	whole, written := node, node // the second with its parentheses, which a name needs no more
	for down := true; down; {
		n := c.tree.Node(whole)
		switch {
		case n.Kind == syntax.NodeSelector && c.info.Sel[whole] != 0, n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			whole, written = c.bare(n.A), n.A
			if c.strip(n.A) != whole {
				written = whole // a conversion stands around it
			}
		default:
			down = false
		}
	}
	if whole == node {
		return "", "", false
	}
	name := c.spare("whole", "kept")
	at, in := c.span(written), c.span(node)
	text := c.tree.File.Text
	return name + " := " + c.text(whole), text[in.Start:at.Start] + name + text[at.End:in.End], true
}

// clonedText is the source text of a node with a `clone` around the place that it leads to, which the
// text place names: the conversions on the way stay as they are, as in `Names(clone(b.names))`.
func (c *checker) clonedText(node int32, place string) string {
	at := c.bare(node)
	if at == c.strip(node) {
		return "clone(" + place + ")"
	}
	all, inner := c.span(node), c.span(at)
	return c.tree.File.Text[all.Start:inner.Start] + "clone(" + place + ")" + c.tree.File.Text[inner.End:all.End]
}

// callInstead is the help for a method of an embedded interface whose field the program does not name, where a
// goroutine or a method value would take that field out of x: what owns the whole value can make the call. declared
// declares a variable for a value that has none.
func (c *checker) callInstead(x operand, how string, declared string) string {
	literal := pick(how == toGoroutine, "start a function literal that makes the call", "write a function literal that calls the method")
	o := c.info.Objects[x.root]
	switch {
	case x.root == 0 && declared == "":
		return literal
	case x.root == 0:
		return "keep the whole in a variable, `" + declared + "`, and " + literal + ": it takes the variable over"
	case o.Func == -1:
		return literal + ", on `" + o.Name + "`"
	case o.Borrow || o.call != 0 || o.field != 0 || o.Param && o.Loop:
		// A goroutine holds no borrow, and nor does what is kept.
		return "call the method here, where `" + o.Name + "` is lent, and " + pick(how == toGoroutine, "give the goroutine what it returns", "keep what it returns")
	}
	return literal + ": it takes `" + o.Name + "` over as a whole"
}

// cannotMove reports a value of a move type taken out of a place that cannot be left
// empty, with the three choices of the place table.
func (c *checker) cannotMove(x operand, how string, from string) {
	T := &c.info.Types
	text := c.text(x.node)
	place := c.text(c.bare(x.node))
	if c.rawReceiver(x) {
		// What a method is called on through a raw pointer: the place is `*p`.
		text, place = c.starred(x.node), c.starred(x.node)
	}
	cursor := c.wholeRead(c.bare(x.node))
	if cursor != 0 {
		// The value that a cursor is at, which the program may have named by the cursor.
		place = "*" + c.enclose(cursor)
		if text == c.text(cursor) {
			text = place
		}
	}
	o := Object{}
	if x.root != 0 {
		o = c.info.Objects[x.root]
		if c.clauseTold(x.root, how) {
			return
		}
	}
	once := c.holdsOnce(x.typ)
	if once && how == unwrapping && o.Param && o.Mode == types.ModeDefault && !o.NoCall && c.info.Funcs[o.Func].Recv != x.root && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent {
		c.notYet(c.span(x.node), "calls of the function that an optional parameter lends, where that is a `once func`,", []string{"declare the parameter `" + o.Name + " sink " + c.typeName(o.Type) + "`: it owns what it is given then, and the function in it is called through `if f := " + o.Name + " { ... }`"})
		return
	}
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: "`" + text + "` cannot be " + how + ": that would move it out of " + from,
		Primary: diag.Label{Span: c.span(x.node), Text: c.a(x.typ) + " is moved, not copied"},
		Notes:   []string{c.moves(x.typ) + ": each value has one owner, and only a whole local variable or a `sink` parameter can give its value away"},
	}
	if strings.HasPrefix(how, spreading) {
		d.Notes = append(d.Notes, "`append` with `...` takes over a slice whose elements are moved; it only reads one whose elements are copied")
	}
	if T.IsOnce(x.typ) && (how == "called" || strings.HasPrefix(how, "given to ")) {
		d.Primary.Text = "this is " + c.a(x.typ) + ", and it is used up here"
		notes := []string{"a call of a `once func` uses it up, since the function may have given away what it captured"}
		notes = append(notes, d.Notes...)
		d.Notes = notes
	}
	if how == capturing && c.started != "" {
		d.Message = "`" + text + "` cannot be captured by " + c.escaping() + ": that would move it out of " + from
		d.Notes = append(d.Notes, diag.GoGives)
	}
	if o.Ident != 0 && c.tree.Node(c.bare(x.node)).Kind != syntax.NodeIdent {
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
	}
	lent := o.Param && o.Mode != types.ModeSink && o.Func != -1
	if lent && (how == capturing || !c.captured(x.root) || c.mayGive(x.root)) {
		// Inside a literal that captured the parameter, the literal is what stands
		// in the way, and not the mode of the parameter.
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the " + pick(o.Mode == types.ModeInout, "mode `inout`", "default mode") + ", which borrows it from the caller"}}
		if o.Loop {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is the value where " + c.rangedBy(x.root) + " has it: its `yield` takes the value " + pick(o.Mode == types.ModeInout, "with `inout`", "in the default mode") + ", which lends it"}}
		}
	}
	if by := c.sharedOn(x.node); by != 0 {
		// What stands in the way is that it is shared, wherever the owner comes from.
		d.Related = []diag.Label{{Span: c.span(by), Text: "this is " + c.a(c.info.TypeOf[by]) + ", whose other owners read the same value"}}
	}
	if how == capturing && c.started != "" {
		d.Related = append(d.Related, diag.Label{Span: c.startedAt, Text: goneOn})
	}
	// open is set for a value of a type parameter whose constraint lists no types and
	// says neither `copyable` nor `cloneable`.
	open := false
	if T.Kind(x.typ) == types.KindParam && !c.cloneable(x.typ) {
		constraint := T.ParamConstraint(x.typ)
		open = constraint == types.Invalid || T.NumTerms(constraint) == 0
	}
	// at is the place that the helps below write to, and first what makes it one.
	at, first := place, ""
	declared, part, made := c.keptFirst(x)
	if made {
		at, first = part, "keep the whole in a variable, `"+declared+"`, and "
	}
	help := []string{}
	if c.asserted != types.Invalid && how != unwrapping && !made && c.tree.Node(c.bare(x.node)).Kind != syntax.NodeOr {
		v := c.spare("v", "found")
		help = append(help, "to use what `"+place+"` holds where it is, borrow it: `if "+v+" := &"+place+".("+c.typeName(c.asserted)+") { ... }` runs the block only when it holds "+c.a(c.asserted)+", which is `"+v+"` there")
	}
	if c.cloneable(x.typ) && how == capturing {
		help = append(help, "to give the "+pick(c.started != "", "goroutine", "function")+" a copy of its own, make it before the literal and use that inside: `mine := clone("+place+")`")
	} else if how == toGoroutine && c.cloneable(x.typ) {
		help = append(help, "to give the goroutine a copy, write `"+c.clonedText(x.node, place)+"` in the call")
	} else if c.cloneable(x.typ) {
		help = append(help, "to store a copy of its own, write `"+c.clonedText(x.node, place)+"`")
	}
	if how == capturing && c.partCopied != "" && !c.cloneable(x.typ) {
		help = append(help, "to give the "+pick(c.started != "", "goroutine", "function")+" a copy of what it uses of `"+text+"`, make it before the literal and use that inside, as in `mine := "+c.partCopied+"`")
	}
	if strings.HasPrefix(how, methodHeld) && o.call != 0 && c.cursorRead(o.call) != 0 {
		help = append(help, "or write a function literal that calls the method: it holds the cursor, and borrows the graph as that does")
	}
	if name, by := c.takenOutBy(x.root); name != "" {
		help = append(help, "to take the value out, call `"+name+"` in place of `"+by+"`: it gives the value to the caller")
	}
	inLiteral := c.captured(x.root) && !c.mayGive(x.root)
	if how == "returned" && !inLiteral {
		fixes := c.placeClause(x.node, x)
		if c.clauseAgain(fixes) {
			return
		}
		d.Fixes = append(d.Fixes, fixes...)
		if fix, ok := c.lendsRows(x.node, x.root); ok {
			d.Fixes = append(d.Fixes, fix)
		}
		help = append(help, c.calledInPlace(x)...)
	}
	lends := false // the function could lend its caller what it returns
	if how == unwrapping && !inLiteral {
		fixes := c.unwrappedClause(x)
		if c.clauseAgain(fixes) {
			return
		}
		d.Fixes, lends = append(d.Fixes, fixes...), len(fixes) > 0
	}
	switch {
	case inLiteral && how == capturing:
		d.Notes = append(d.Notes, "the function literal around this one may be called more than once, so the one inside cannot take over what the one around it captured: the second call would find nothing")
	case inLiteral && c.keepsResult(x.root):
		d.Notes = append(d.Notes, "`"+o.Name+"` is a result of the function: what it holds when the deferred calls have run is what the function returns, so a deferred function literal gives no result away")
	case inLiteral && c.runsOnce(c.fn) && !c.mayCall(x.root):
		d.Notes = append(d.Notes, "the function literal around this one may be called more than once, so this one cannot give away what that one captured: the second call would find nothing")
	case inLiteral:
		d.Notes = append(d.Notes, "a function literal may be called more than once, so it cannot give away what it captured: the second call would find nothing")
	}
	if strings.Contains(from, "`, whose type `") {
		d.Notes = append(d.Notes, "the cleanup method runs when the owner of the value dies, and it must find every field in place")
	}
	if how == capturing && c.partly.Part != 0 {
		d.Related = append(d.Related, c.usedPart(c.partly))
		d.Notes = append(d.Notes, takesWhole)
	}
	if how == capturing && c.escapesAt != 0 {
		text := "the function literal is not only called here: it is stored, returned or given away, so it owns what it captures"
		if c.started != "" {
			text = "a goroutine " + c.started + " the function literal, so it owns what it captures"
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(c.escapesAt), Text: text})
	}
	if how == capturing && lent && c.captureNote != "" {
		d.Notes = append(d.Notes, c.captureNote)
	}
	if how == capturing && lent {
		d.Fixes = append(d.Fixes, c.captureFix...)
	}
	switch {
	case c.sharedOn(x.node) != 0:
		// Nothing can be written there, so nothing can be left in it.
		if by, n := c.sharedOn(x.node), c.tree.Node(c.bare(x.node)); n.Kind == syntax.NodeUnary && n.Op == syntax.Mul && c.strip(n.A) == by && how != capturing {
			help = append(help, "to give away one more owner and not the value, write `"+c.text(by)+"`, and declare what takes it as "+c.a(c.info.TypeOf[by]))
		}
	case inLiteral && how == capturing:
		// The copy made before the literal is the way.
	case inLiteral && c.swapFor(x.node) != "":
		if !c.swapInstead(&d, x.node) {
			return
		}
		help = []string{}
	case inLiteral && T.Under(x.typ) == types.KindOptional:
		help = append(help, "to take the value and leave none behind, write `take(&"+place+")`")
	case inLiteral && !open:
		help = append(help, "to take the value and leave another in its place, write `replace(&"+place+", ...)`")
	case inLiteral:
		// A function over every type has no other value of the type to leave behind,
		// and a `sink` parameter would be captured all the same.
	case how == capturing && !lent:
		// What the literal uses cannot be moved, so it cannot own it.
	case lent && o.Loop:
		// What the loop may do with a value is said by the function it ranges over.
		help = append(help, "a function whose `yield` takes the value with `sink` gives each value to the loop, as `func(yield func(_ sink "+c.typeName(o.Type)+") bool)` does")
	case lent && c.info.Funcs[o.Func].Lit:
		// The type of a function literal is mostly given by what it is passed or
		// assigned to: a `sink` parameter would make it another type.
	case lent && c.info.Funcs[o.Func].Recv == x.root && c.info.Funcs[o.Func].Name == "cleanup" && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent:
		help = append(help, c.endsItself(x.root)...)
	case lent && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeIdent:
		if how == toGoroutine || how == capturing && c.started != "" {
			help = append(help, c.sharedInstead(x.root)...)
		}
		help = append(help, "to take the caller's value over, declare the "+c.what(x.root)+" `sink`")
		if T.Kind(o.Type) == types.KindPointer && !o.Loop && o.Mode == types.ModeDefault && c.info.Funcs[o.Func].Recv != x.root && !T.HoldsBorrow(o.Type) {
			// Two values that point at one is what Go would make here.
			help = append(help, "for one value that several owners read and none of them changes, declare the "+c.what(x.root)+" as `"+o.Name+" shared "+c.typeName(T.Elem(o.Type))+"`: each copy of it is one more owner")
		}
	case lent && o.Mode == types.ModeDefault && (x.reach == reachField || x.reach == reachPointee):
		// A field of a `sink` parameter can be given away, and so can what it points at.
		help = append(help, "to take the caller's value over, declare the "+c.what(x.root)+" `sink`")
	case !lent && c.unnamedField(c.bare(x.node)) && (how == toGoroutine && strings.Contains(from, "`, whose type `") || c.unnamedHidden(c.bare(x.node)) || x.root != 0 && o.Func == -1 && !c.starting()):
		// The program calls a method of an embedded interface, and does not name the field or cannot, or the field
		// is one of a package variable, which gives nothing away.
		help = append(help, c.callInstead(x, how, declared))
	case how == unwrapping && once && x.root != 0 && o.Func != -1 && !c.sealed(x.root, x.node):
		// A borrow would leave it in place, and could not call it.
		help = append(help, "to take the function out and leave none behind, "+first+"unwrap `take(&"+at+")`")
	case how == unwrapping:
		// The form takes out what the value holds: only a borrow leaves it in place.
	case x.root != 0 && o.Func == -1 && !c.starting():
		// A package variable is frozen once the program runs: nothing can be taken out.
	case x.root != 0 && c.sealed(x.root, x.node):
		// Nothing can be written to the place, so nothing can be left in it.
	case c.lenderIn(x.node):
		// An interface value that is lent a place is not changed as a whole.
		lo := c.info.Objects[c.info.Ref[c.strip(x.node)]]
		if lentPlace, ok := c.lentPlace(lo); ok {
			help = append(help, "`"+lo.Name+"` is lent `"+lentPlace+"` and stays in this function; a value that goes elsewhere is one of its own, made from `"+lentPlace+"`: a copy, or a `clone`")
		}
	case c.swapFor(x.node) != "":
		if !c.swapInstead(&d, x.node) {
			return
		}
		help = []string{}
	case x.root == 0 && c.fn < 0 && !c.rawReceiver(x) && c.behindRaw(x.node) == 0:
		// Outside a function no variable can be declared before, and nothing can be
		// written to a part of a value that no variable holds.
	case T.Under(x.typ) == types.KindOptional:
		help = append(help, "to take the value and leave none behind, "+first+"write `take(&"+at+")`")
	case open:
		// A function over every type has no other value of the type to leave behind.
	case once:
		help = append(help, c.onceTaken(x, first, at)...)
	default:
		help = append(help, "to take the value and leave another in its place, "+first+"write `replace(&"+at+", ...)`")
	}
	if open && how != capturing {
		// A type parameter whose constraint could say more.
		name := T.String(x.typ)
		help = append(help, "let the constraint say what is needed: with `"+name+" copyable` "+c.a(x.typ)+" is copied, and with `"+name+" cloneable` a copy of its own is made by `clone("+place+")`")
	}
	if open && how == capturing {
		name := T.String(x.typ)
		help = append(help, "let the constraint say what is needed: with `"+name+" copyable` the literal captures a copy, and with `"+name+" cloneable` a copy of its own is made before the literal, by `mine := clone("+place+")`")
	}
	// A borrow is no help to a form that passes the error on: the error is moved all the same.
	passes := how == passingOn
	if or := c.tree.Node(c.orWhole); how == unwrapping && or.Kind == syntax.NodeOr && c.strip(or.A) == c.strip(x.node) && T.Under(x.typ) == types.KindResult {
		passes = c.tree.Node(or.C).Kind == syntax.NodeReturn && !T.IsCopy(T.Err(x.typ))
	}
	switch {
	case passes && T.OnlyFails(x.typ):
		help = append(help, "to look at the error where it is, "+first+"give the `or` a block and borrow: `&"+at+" or { ... }`; inside the block, `err` borrows the error")
	case passes && how == unwrapping:
		help = append(help, "to handle the error where it is, "+first+"borrow and give the `or` a block: `v := &"+at+" or { ... }`; inside the block, `err` borrows the error")
	case passes:
		help = append(help, "to handle the error where it is, give the `or` a block: inside it, `err` borrows the error")
	}
	if how != capturing && how != unwrapping && c.swapFor(x.node) == "" {
		// The last element is the one that can leave its slice for good.
		help = c.popInstead(x, help)
	}
	view := []string{}
	if lent && !o.Loop {
		view = c.viewWay(x.node)
	}
	if T.Under(x.typ) == types.KindSlice {
		// What a parser or a reader keeps is most often lent.
		view, help = help, view
	}
	help = append(help, view...)
	if fn := c.fn; inLiteral {
		// Where nothing but the literal is in the way, one that is called at most once
		// could give the value away.
		c.fn = o.Func
		could := c.givesAway(x)
		c.fn = fn
		if could {
			first := c.onceWanted()
			first = append(first, help...)
			first = append(first, c.onceInstead()...)
			help = first
		}
	}
	d.Help = help
	if strings.HasPrefix(from, rawStorage) {
		// Storage behind a raw pointer gives its value up through `unsafe.Read`.
		u := c.unsafeName()
		read := u + ".Read(" + u + ".Addr(&" + place + "))"
		if n := c.tree.Node(c.bare(x.node)); n.Kind == syntax.NodeUnary && n.Op == syntax.Mul {
			read = u + ".Read(" + c.text(n.A) + ")"
		}
		if c.rawReceiver(x) {
			read = u + ".Read(" + c.text(x.node) + ")"
		}
		d.Notes = append(d.Notes, "the compiler does not know whether storage behind a raw pointer holds a value, so reading a place there never empties it")
		first := []string{"to take the value out of the storage, write `" + read + "`: the storage then holds no value, and is given one with `" + u + ".Write` before it is read or assigned again"}
		first = append(first, d.Help...)
		d.Help = first
	}
	if lends {
		// A borrow in a variable of the function could not be returned.
	} else if once {
		// A borrow of it could not call it.
	} else if (strings.HasPrefix(how, newVariable) || how == unwrapping) && !passes && made {
		// A borrow of a part of a value that no variable holds is gone with it.
		borrow := "&" + at
		if or := c.unwrappedIn(x.node); how == unwrapping && or != 0 && c.lendable != or {
			borrow = "v := &" + at + " or { ... }"
		}
		d.Help = append(d.Help, "to look at the value where it is, "+first+"borrow from that: `"+borrow+"`")
	} else if (strings.HasPrefix(how, newVariable) || how == unwrapping) && !passes && (x.node == c.bare(x.node) || how == unwrapping && c.tree.Node(c.bare(x.node)).Kind == syntax.NodeOr) {
		// A new variable can borrow the value where it is, and so can a form that
		// unwraps it.
		at := c.span(x.node).Start
		// Not where a `&` stands before it already, as in `dst, n := &a.(T) or {...}, 2`
		// with a `dst` that the block declares: the value is assigned, not declared.
		if before := strings.TrimRight(c.tree.File.Slice(source.Span{Start: c.tree.File.LineStart(c.tree.File.LineOf(at)), End: at}), " \t("); strings.HasSuffix(before, "&") && !c.toPlace[c.unwrappedIn(x.node)] {
			// Nothing to add.
		} else if or := c.unwrappedIn(x.node); how == unwrapping && or != 0 && c.lendable != or {
			d.Help = append(d.Help, throughVariable+"`v := &"+c.unwrappedText(or)+"`, and use `v`")
		} else if how == unwrapping && or != 0 && !c.leavesAhead(c.tree.Node(or).C) && !c.endsInPlace(or) {
			d.Help = append(d.Help, "to look at the value where it is, borrow it, `&"+c.unwrappedText(or)+"`: the block then has to leave, or to end in the place of another `"+c.typeName(c.inside(x.typ))+"`")
		} else if again := c.convertedAfter(x, how); again != 0 {
			d.Help = append(d.Help, "to look at the value where it is, borrow it, `&"+c.text(x.node)+"`, and lend it as the `"+c.typeName(x.typ)+"` that it is: `"+c.text(again)+"` would lend it as another type, which is not done with a type that has a cleanup method")
		} else {
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to look at the value where it is, borrow it"}}
		}
	}
	if how == unwrapping {
		d.Message = "`" + text + "` cannot be unwrapped as a value: that would move what it holds out of " + from
		d.Notes = append(d.Notes, c.whyTaken(c.unwrappedIn(x.node), x.typ)...)
	}
	c.report(d)
}

// convertedAfter returns a conversion of the new variable that a value was to be stored in, further on in the function, or 0.
// Where the type of the value or the other one has a cleanup method, the variable can be converted as long as it owns the
// value, and not as a borrow of it.
func (c *checker) convertedAfter(x operand, how string) int32 {
	_, rest, _ := strings.Cut(how, "`")
	name, _, found := strings.Cut(rest, "`")
	fi := c.outermost()
	if !found || fi < 0 || !strings.HasPrefix(how, newVariable) {
		return 0
	}
	return c.convertedBelow(c.bodyOf(fi), name, x.typ, c.span(x.node).End)
}

func (c *checker) convertedBelow(node int32, name string, from types.Type, after int) int32 {
	n := c.tree.Node(node)
	if n.Span.End <= after {
		return 0
	}
	if n.Kind == syntax.NodeCall && n.Span.Start >= after && c.tree.ListLen(n.B) == 1 && c.namesType(n.A) {
		to := c.info.Objects[c.lookup(c.tree.Name(c.strip(n.A)))].Type
		if arg := c.bare(c.tree.ListAt(n.B, 0)); c.tree.Node(arg).Kind == syntax.NodeIdent && c.tree.Name(arg) == name && to != from && (c.info.Types.HasCleanup(from) || c.info.Types.HasCleanup(to)) {
			return node
		}
	}
	for _, child := range c.tree.Children(node) {
		if at := c.convertedBelow(child, name, from, after); at != 0 {
			return at
		}
	}
	return 0
}

// throughVariable starts the help for a value that an `or` unwraps where a borrow cannot
// stand: on the way to a part of the value, or as the value of a variable that exists.
const throughVariable = "to look at the value where it is, borrow it in a variable of its own, "

// unwrappedIn returns the `or` that unwraps a value, or what a type assertion finds in
// it, and 0 where another form does.
func (c *checker) unwrappedIn(node int32) int32 {
	or := c.tree.Node(c.orWhole)
	if c.orWhole == 0 || or.Kind != syntax.NodeOr {
		return 0
	}
	of := c.strip(or.A)
	if of != c.strip(node) && c.tree.Node(of).Kind == syntax.NodeTypeAssert {
		of = c.strip(c.tree.Node(of).A)
	}
	if of != c.strip(node) {
		return 0
	}
	return c.orWhole
}

// popInstead adds `pop` to the helps for an element that cannot be moved out of its
// slice, where the element is the last one, `s[len(s)-1]`, or may be, `s[n-1]`. The
// first is what a program writes to take the last element, so there `pop` comes first;
// for the second the help says what it holds for, and comes last. Nothing is added where
// `pop` could not be given the slice: a window, storage behind a raw pointer, and what
// is only read, but for a parameter, which can be declared for it.
func (c *checker) popInstead(x operand, help []string) []string {
	T := &c.info.Types
	n := c.tree.Node(c.bare(x.node))
	if n.Kind != syntax.NodeIndex || c.info.TypeOf[n.A] == types.Invalid || T.Under(c.info.TypeOf[n.A]) != types.KindSlice {
		return help
	}
	index := c.tree.Node(c.strip(n.B))
	if index.Kind != syntax.NodeBinary || index.Op != syntax.Sub || c.tree.Text(index.B) != "1" || c.info.ValueOf[n.B].Kind != constant.Unknown {
		return help
	}
	slice := c.strip(n.A)
	if x.root == 0 || c.tree.Node(slice).Kind == syntax.NodeSlice {
		return help
	}
	last := false
	if of := c.tree.Node(c.strip(index.A)); of.Kind == syntax.NodeCall && c.info.Calls[c.strip(index.A)].Kind == CallBuiltin && c.info.Calls[c.strip(index.A)].Builtin == BuiltinLen {
		last = c.tree.ListLen(of.B) == 1 && c.text(c.strip(c.tree.ListAt(of.B, 0))) == c.text(slice)
	}
	text := c.text(slice)
	yields := c.a(T.Optional(x.typ))
	o := c.info.Objects[x.root]
	if hides := c.lookup(builtinNames[BuiltinPop]); hides != 0 && c.info.Objects[hides].Kind != ObjBuiltin {
		if last && !c.sealed(x.root, slice) && (!c.holdsWindow(slice) || c.stands(slice)) {
			help = append(help, "the predeclared `pop` takes the last element out of a slice and makes the slice shorter by one; the `pop` that is declared in this program hides it here")
		}
		return help
	}
	if c.readOnly(x.root) && !o.Loop && last && !c.info.Funcs[o.Func].Lit {
		// The caller only lent the slice: the declaration has to say that it changes.
		mode := "inout"
		if c.tree.Node(slice).Kind == syntax.NodeIdent {
			mode = "inout var"
		}
		help = append(help, "to take the last element out of what the caller has, declare the "+c.what(x.root)+" `"+o.Name+"` in the mode `"+mode+"`, and write `pop(&"+text+")`: it makes the slice shorter by one and yields "+yields+", `none` when the slice is empty")
		return help
	}
	if c.sealed(x.root, slice) || c.holdsWindow(slice) && !c.stands(slice) {
		return help
	}
	if !last {
		help = append(help, "if `"+c.text(n.B)+"` is the index of the last element, `pop(&"+text+")` takes that element out and makes the slice shorter by one; it yields "+yields)
		return help
	}
	first := []string{"to take the last element out, write `pop(&" + text + ")`: it makes the slice shorter by one as well, so no cut such as `" + text + " = " + text + "[:len(" + text + ")-1]` follows it, and it yields " + yields + ", `none` when the slice is empty"}
	first = append(first, help...)
	return first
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

// clonesElems reports whether `clone` copies the elements of a slice into one of its own:
// elements that can be cloned, and views that are copied, which refer to the same values
// afterwards.
func (c *checker) clonesElems(t types.Type) bool {
	T := &c.info.Types
	elem := T.Elem(T.Underlying(t))
	return c.cloneable(elem) || T.HoldsBorrow(elem) && T.IsCopy(elem) && !T.HoldsRaw(elem)
}

// ---- Variables that hold dependent values

// local says what a new local variable is, by the value it is declared from: an owner,
// a window or a borrow.
type local struct {
	window bool
	borrow bool
	stands bool  // with window: it is the place it was declared from, which owns its slice
	ro     bool  // nothing can be written through it
	open   bool  // a window given without `&`: to write through when the function does
	cutAt  int32 // the window made without `&` that a loop reaches its elements through
	// sharedAt is the shared value that a loop reaches its elements through.
	sharedAt int32
	lit      int32 // the function literal it is declared from, plus one
	bound    int32 // the method value it is declared from, plus one
	seen     bool  // with borrow: an interface value that is lent the place it was declared from
	reads    bool  // bound to what a call lends, without `&`: see Object.reads
	// lenders is what the function value that the variable is declared from borrows
	// from, for the result of a call of a function with `from`.
	lenders []lender
	failed  bool // its value was refused: that nothing reads the variable is not told as well
}

// cut finds, in a place that is written or lent, a window that is written where it is
// used and without `&`: the `xs[0:2]` of `xs[0:2][0]`. Such a window is one to read
// through, like a variable declared `w := xs[0:2]`. The window that the place itself
// is, as in `&xs[0:2]`, is not one of them. It returns 0 when there is none.
func (c *checker) cut(node int32) int32 {
	node = c.bare(node)
	top := true // node is the whole of the place
	if n := c.tree.Node(node); n.Kind == syntax.NodeUnary && n.Op == syntax.And {
		node = c.bare(n.A)
		// What an `or` or a type assertion finds under a `&` lies in the place that it
		// looks into.
		for c.tree.Node(node).Kind == syntax.NodeOr || c.tree.Node(node).Kind == syntax.NodeTypeAssert {
			node = c.bare(c.tree.Node(node).A)
			top = false
		}
	}
	for ; node != 0; top = false {
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeSlice && !top:
			return node
		case n.Kind == syntax.NodeSelector && c.lentAt(node) != 0:
			return 0 // what a field of a view borrows, which is read only in itself
		case n.Kind == syntax.NodeSlice || n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeSelector:
			node = c.placeIn(n.A)
		case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			node = c.placeIn(n.A)
		default:
			return 0
		}
	}
	return 0
}

// sealed reports whether nothing may be written through a place: its variable is
// locked, or the place goes through a window or an `or` that was written without `&`, or lies
// in what is shared.
func (c *checker) sealed(root int32, node int32) bool {
	return c.locked(root) || c.cut(node) != 0 || c.sharedOn(node) != 0 || c.foundOn(node) != 0
}

// cutWritten reports a write through a window that is written where it is used.
func (c *checker) cutWritten(node int32, cut int32, action string) {
	window := "`" + c.text(cut) + "`"
	c.report(diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but " + window + " is a read only window",
		Primary: diag.Label{Span: c.span(node), Text: "this would change what the window only reads"},
		Related: []diag.Label{{Span: c.span(cut), Text: window + " is a window made without `&`"}},
		Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive"},
		Help:    []string{c.windowNamed(cut)},
	})
}

// windowNamed says how to write through a window that is written where it is used: it is
// made with `&`, and given a name. A window of a window has both made so, one after the
// other, and a part of a value that no variable holds is lent only when the value has a
// name first.
func (c *checker) windowNamed(cut int32) string {
	// The windows on the way to the value, the innermost last, and that value.
	windows, base := []int32{}, cut
	for on := true; on; {
		node := c.strip(base)
		switch n := c.tree.Node(node); {
		case n.Kind == syntax.NodeSlice:
			windows = append(windows, node)
			base = n.A
		case n.Kind == syntax.NodeIndex, n.Kind == syntax.NodeSelector && c.info.Sel[node] != 0, n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			base = n.A
		default:
			on = false
		}
	}
	steps := []string{}
	name := ""
	if c.rootOf(base) == 0 {
		name = c.spare("whole", "kept")
		value := c.tree.Node(c.strip(base))
		held := (value.Kind == syntax.NodeOr || value.Kind == syntax.NodeTypeAssert) && c.rootOf(value.A) != 0
		steps = append(steps, "`"+name+" := "+pick(held, "&", "")+shortened(c.tree.Text(c.strip(base)))+"`")
	}
	given := map[string]bool{}
	for i := len(windows) - 1; i >= 0; i-- {
		at, text := c.span(windows[i]), c.tree.Text(windows[i])
		if name != "" {
			in := c.span(base)
			text = c.tree.File.Text[at.Start:in.Start] + name + c.tree.File.Text[in.End:at.End]
		}
		name, base = c.nextSpare(given, "w", "part", "window"), windows[i]
		steps = append(steps, "`"+name+" := &"+shortened(text)+"`")
	}
	return "give the window a name and write through that: " + strings.Join(steps, ", then ")
}

// rootOf returns the variable that a place is part of, or 0 for a part of a value that
// no variable holds.
func (c *checker) rootOf(node int32) int32 {
	for {
		node = c.placeIn(node)
		switch n := c.tree.Node(node); n.Kind {
		case syntax.NodeIdent:
			return c.info.Ref[node]
		case syntax.NodeSelector:
			if c.info.Sel[node] == 0 {
				return c.info.Ref[node] // a package variable of another package
			}
			if obj := c.lentAt(node); obj != 0 {
				return obj
			}
			node = n.A
		case syntax.NodeIndex, syntax.NodeSlice:
			node = n.A
		case syntax.NodeUnary:
			if n.Op != syntax.Mul && n.Op != syntax.And {
				return 0
			}
			node = n.A
		default:
			return c.lentAt(node)
		}
	}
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

// changes records a write through a variable that a function literal took from a
// function around it, or through a package variable: the literal that is being
// checked may change what it captured, and so may each literal around it, up to the
// function that declares the variable. Such a literal has a `mutating func` type.
//
// A borrow or a window stands for what it was made from and for every place an
// assignment gave it, before the write or after it: one that is written through
// borrows only places that can be written, wherever it is given them. So the write is
// followed through all of them, and followed again when the body of the literal ends,
// by which time every place its own borrows are given is known.
func (c *checker) changes(obj int32, node int32, how uint8) {
	if c.fn < 0 || !c.info.Funcs[c.fn].Lit {
		return
	}
	if !c.again {
		c.litWrites = append(c.litWrites, litWrite{obj: obj, node: node, how: how})
	}
	for _, root := range c.reached(obj) {
		at := c.info.Objects[root]
		if at.Kind != ObjVar || !c.sees(at.Func) {
			continue
		}
		for fi := c.fn; fi >= 0 && fi != at.Func && c.info.Funcs[fi].Lit; fi = c.info.Funcs[fi].Outer {
			part := node
			if root != obj {
				part = 0
			}
			c.litParts[fi] = append(c.litParts[fi], part)
			if how <= changeLend && c.renews(node) {
				c.info.Funcs[fi].Renews = append(c.info.Funcs[fi].Renews, root)
			}
			if !c.info.Funcs[fi].Mutates {
				c.info.Funcs[fi].Mutates = true
				c.info.Funcs[fi].MutatesAt, c.info.Funcs[fi].MutatesWhat, c.info.Funcs[fi].MutatesHow = node, root, how
			}
		}
	}
}

// renews reports whether a write to the place at a node may give a view something else to borrow: the place is a field
// that borrows, or holds a view.
func (c *checker) renews(node int32) bool {
	at := c.strip(node)
	if _, lent := c.borrowingField(at); lent {
		return true
	}
	t := c.info.TypeOf[at]
	return t == types.Invalid || c.info.Types.HoldsBorrow(t)
}

// sees reports whether what the function fi declares is known to the code being checked:
// fi is the function that is checked, or one around it, or -1 for the package. What a literal
// inside that function declares is not, and is met where the writes of the literal are
// followed again.
func (c *checker) sees(fi int32) bool {
	if fi < 0 {
		return true
	}
	at := c.fn
	for at >= 0 && at != fi && c.info.Funcs[at].Lit {
		at = c.info.Funcs[at].Outer
	}
	return at == fi
}

// litWrite is a write made inside a function literal: the variable it goes through,
// its node, and what it is (see MutatesHow). global is set for the entry that asks
// whether the write reaches a package variable.
type litWrite struct {
	obj    int32
	node   int32
	how    uint8
	global bool
}

// reached returns a variable and every variable it may stand for: what a borrow or a
// window was made from, and what every place an assignment gave it is part of, as far
// as the chain goes.
func (c *checker) reached(obj int32) []int32 {
	out := []int32{}
	seen := map[int32]bool{}
	todo := []int32{obj}
	for i := 0; i < len(todo); i++ {
		root := todo[i]
		if root == 0 || seen[root] {
			continue
		}
		seen[root] = true
		out = append(out, root)
		o := c.info.Objects[root]
		if o.field != 0 || o.behind {
			// What a view borrows is no part of the variable that holds the view. The place that
			// the block of an `or` gives is.
			for _, b := range c.binds {
				if b.borrow == root && b.at != 0 {
					todo = append(todo, b.source)
				}
			}
			continue
		}
		if o.Borrow || o.Window || o.call != 0 {
			// A variable that holds a copy stands for itself alone.
			todo = append(todo, o.Source)
		}
		for _, b := range c.binds {
			if b.borrow == root {
				todo = append(todo, b.source)
			}
		}
	}
	return out
}

// wroteGlobals records a write through a variable that reaches a package variable, from
// inside function literals.
func (c *checker) wroteGlobals(obj int32, node int32) {
	if c.fn < 0 || !c.info.Funcs[c.fn].Lit {
		return
	}
	if !c.again {
		c.litWrites = append(c.litWrites, litWrite{obj: obj, node: node, global: true})
	}
	for _, root := range c.reached(obj) {
		if at := c.info.Objects[root]; at.Kind == ObjVar && at.Func == -1 {
			c.wroteGlobal(node, root)
			break
		}
	}
}

// followAgain follows the writes of the function literal whose body ends, from the
// one numbered start on, once more: a borrow of the literal may have been given a
// place of a function around it after it was written through.
func (c *checker) followAgain(start int) {
	c.again = true
	for i := start; i < len(c.litWrites); i++ {
		w := c.litWrites[i]
		if w.global {
			c.wroteGlobals(w.obj, w.node)
		} else {
			c.changes(w.obj, w.node, w.how)
		}
	}
	c.again = false
}

// The ways a function literal changes what it captured, for MutatesHow.
const (
	changeAssign uint8 = iota // it assigns the variable or a part of it
	changeLend                // it lends the variable for writing
	changeCall                // it calls a `mutating func` that the variable holds
	changePass                // it lends such a function to a call, to be called
	changeByOne               // it uses a value that one goroutine at a time may reach
)

// wrote records that the function writes through a variable. A local borrow or a
// window that is written through is exclusive.
func (c *checker) wrote(obj int32, node int32) {
	if obj == 0 {
		return
	}
	o := c.info.Objects[obj]
	c.changes(obj, node, changeAssign)
	if (o.Borrow || o.undecided || o.open) && o.writtenAt == 0 {
		c.info.Objects[obj].writtenAt = node
	}
	if o.Borrow || o.Window || o.undecided {
		c.info.Objects[obj].Written = true
		c.throughs = append(c.throughs, throughAt{obj: obj, node: node})
	}
	if o.partAt == 0 && c.tree.Node(c.bare(node)).Kind != syntax.NodeIdent {
		c.info.Objects[obj].partAt = node
	}
	if o.Borrow || (o.Loop && o.Mode == types.ModeInout) {
		// The write reaches what the variable borrows, so the variable is of use. So
		// is a variable of a loop over a function that lends each value for writing.
		c.info.Objects[obj].Used = true
	}
	// A write through a borrow or a window of a package variable writes the variable.
	c.wroteGlobals(obj, node)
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

// spreadHandles finds the variables that hold the handle of a map: `best := a.Tags()`, `best := &m` with a
// `best = b.Tags()` further on, and what is given such a variable in turn. What a call lends by the handle has no
// place of the caller's that an address could name. Where a call lends a place that has a map, as one does that is
// declared with a type parameter, a variable which only reads takes the handle that is there: the place may be
// a variable that has a handle itself, and is given another one. So it does of the field of a view, which has nothing
// but the handle. It runs when it is known what is written through.
func (c *checker) spreadHandles() {
	T := c.info.Types
	reach := func(borrow int32, source int32) bool {
		if borrow == 0 || source == 0 {
			return false
		}
		b, s := c.info.Objects[borrow], c.info.Objects[source]
		if field, ok := c.borrowingField(s.field); !s.Handle && s.call == 0 && (s.field == 0 || !ok || !T.LentBits(field)) {
			return false
		}
		if b.Handle || !b.Borrow || b.Written || b.field != 0 || b.Seen || T.Under(b.Type) != types.KindMap {
			return false
		}
		c.info.Objects[borrow].Handle = true
		return true
	}
	for changed := true; changed; {
		changed = false
		for i, o := range c.info.Objects {
			if o.call == 0 && reach(int32(i), o.Source) {
				changed = true
			}
		}
		for _, b := range c.binds {
			// What a call lends stands for what an `or` behind it goes on with: the block may give a handle.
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
	if x.root != 0 && (c.info.Objects[x.root].call == 0 || !c.info.Objects[x.root].rootless) {
		return true
	}
	if x.root != 0 {
		c.lentByTemporary(value, x.root)
		return false
	}
	if place := c.optionalOf(value); c.behindRaw(place) != 0 || c.rawWindow(value) {
		// Storage behind a raw pointer does not end with the statement. When it
		// ends is for the program to know.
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
			d.Help = []string{"for a value that lives on the heap, write `new(" + inBrief(c.tree.Text(operand)) + ")`, which has the type `*" + c.typeName(x.typ) + "`", sharedOffer(c.tree.Text(operand))}
			if value == c.forNode && c.sharedFor(c.forType, x.typ) {
				d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: "shared(" + c.tree.Text(operand) + ")", Text: "to share the value, write `shared`"}}
				d.Help = []string{}
			}
		}
	}
	c.reportResult(value, d)
	return false
}

// optionalOf returns the place that `&x or { ... }` and `&x.(T) or { ... }` borrow from: the
// optional, or the interface value, whose value is lent where it lies. Any other expression
// is its own place.
func (c *checker) optionalOf(value int32) int32 {
	if !c.isBorrow(value) {
		return value
	}
	of := c.strip(c.operandOf(value))
	if c.tree.Node(of).Kind != syntax.NodeOr {
		return value
	}
	of = c.strip(c.tree.Node(of).A)
	if c.tree.Node(of).Kind == syntax.NodeTypeAssert {
		of = c.tree.Node(of).A
	}
	return of
}

// initial checks the value a new local variable is declared from, and says what kind
// of variable that makes. With typed set the declaration names a type, declared, and
// a constant keeps its kind until it is assigned to that type.
func (c *checker) initial(value int32, name string, typed bool, declared types.Type) (operand, local) {
	T := &c.info.Types
	if c.isBorrow(value) {
		c.borrowing = c.strip(c.operandOf(value))
		x := c.borrowed(value)
		c.borrowing = 0
		if x.mode == modeInvalid {
			return x, local{}
		}
		if x.dropped {
			return x, local{} // a value the variable owns
		}
		if c.receiverBorrowed(value, "`"+name+"`") {
			return invalid(), local{}
		}
		window := T.Under(x.typ) == types.KindSlice
		if !c.rooted(x, value, window, name) {
			return invalid(), local{}
		}
		// A borrow of a slice is a window, and what can be done through a borrow is
		// what can be done to the place it was made from.
		ro := c.sealed(x.root, value)
		return x, local{borrow: !window, window: window, ro: ro, stands: c.ownsSlice(x, x.typ, value, name, ro)}
	}
	use := useHeld
	if typed && T.Under(declared) == types.KindInterface {
		use = useStored // the interface value owns the function that is put in it
	}
	c.expect(value, use)
	self := c.selfName
	if c.tree.Node(c.strip(value)).Kind == syntax.NodeFuncLit {
		c.selfName = name
	}
	c.heldLit, c.heldBound = 0, 0
	lendable := c.lendable
	c.lendable = c.strip(value)
	x := c.expr(value)
	c.lendable = lendable
	lit, bound := c.heldLit, c.heldBound
	c.useNode, c.heldLit, c.heldBound, c.selfName = 0, 0, 0, self
	if typed && x.mode == modeNone {
		return x, local{} // `none`, for the type the declaration names
	}
	if typed && !c.expected(&x, declared, "variable `"+name+"`") {
		return x, local{}
	}
	if x.called != 0 && x.mode == modeVar && !T.IsCopy(x.typ) && (!typed || declared == x.typ) {
		// What a call lends is read where it is: the variable is bound to the place.
		if !c.rooted(x, value, x.window, "") {
			return invalid(), local{}
		}
		window := T.Under(x.typ) == types.KindSlice
		return x, local{borrow: !window, window: window, ro: true, reads: true}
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
	if len(x.lenders) > 0 && typed && declared != x.typ {
		c.carriedAs(value, x, declared, name)
		return invalid(), local{}
	}
	if typed && c.way(x, declared).state != wayFound {
		return x, local{} // the types are what is wrong, which the declaration reports
	}
	if typed && c.storedAsInterface(c.span(value), x.typ, c.way(x, declared).steps) {
		return invalid(), local{} // before a borrow is offered, which would lead here again
	}
	if !c.consume(&x, newVariable+" `"+name+"`") {
		return invalid(), local{}
	}
	return x, local{lit: lit, bound: bound, lenders: x.lenders}
}

// variable declares a local variable of a kind. from is the value it is declared from,
// and root the variable that value is part of.
func (c *checker) variable(ident int32, t types.Type, kind local, from int32, root int32) int32 {
	obj := c.add(Object{Kind: ObjVar, Name: c.tree.Name(ident), Type: t, Ident: ident, Func: c.fn, Window: kind.window, Borrow: kind.borrow, Seen: kind.seen, Stands: kind.window && kind.stands, ReadOnly: kind.ro, open: kind.open, cutAt: kind.cutAt, sharedAt: kind.sharedAt, From: from, Source: root, Lit: kind.lit, Bound: kind.bound, Lenders: kind.lenders, reads: kind.reads, Used: kind.failed, rootless: (kind.window || kind.borrow) && root == 0, state: resolved})
	c.declare(obj)
	c.info.TypeOf[ident] = t
	if kind.borrow {
		c.standsFor(obj, from)
		if from != 0 && c.ofCopy(root) && c.isBorrow(from) && c.info.TypeOf[c.strip(c.operandOf(from))] == t {
			// A borrow of what an optional holds reads whether the value is there.
			c.spareRead(from)
		}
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
	if o.call != 0 {
		c.frozenCall(node, root, action)
		return
	}
	if o.field != 0 {
		c.frozenField(node, root, action)
		return
	}
	if at := c.readGiven[o.found]; o.found != 0 && at != 0 {
		c.frozenGiven(node, root, at, action)
		return
	} else if o.found != 0 {
		c.frozen(node, o.Source, action)
		return
	}
	if o.Source != 0 && c.info.Objects[o.Source].found != 0 && c.readGiven[c.info.Objects[o.Source].found] == 0 {
		o.Source = c.info.Objects[o.Source].Source
	}
	c.sealedTold(root)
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
	switch at := c.givenToRead(root); {
	case at != 0:
		d.Related = []diag.Label{
			{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"},
			{Span: c.span(at), Text: strings.Replace(c.givenWhere(c.givenBeside(root)), "place where", "place, which can only be read, where", 1)},
		}
		d.Notes, d.Help = []string{givenBoth}, c.givenToWrite(at)
	case o.reads:
		c.boundToRead(&d, o)
	case o.sharedAt != 0 || o.From != 0 && c.sharedOn(o.From) != 0:
		by := o.sharedAt
		if by == 0 {
			by = c.sharedOn(o.From)
		}
		d.Related = []diag.Label{{Span: c.span(by), Text: "`" + o.Name + "` refers to a part of what `" + c.text(by) + "` shares"}}
		d.Notes, d.Help = c.sharedNotes(by)
	case c.locked(o.Source):
		so := c.info.Objects[o.Source]
		so.Name = c.asWritten(o.Source)
		what := "`" + so.Name + "`, which is read only"
		if c.settled(o.Source) {
			what = "the package variable `" + so.Name + "`, which is read only once the program is initialized"
		}
		if so.Param {
			what = "the " + c.what(o.Source) + " `" + so.Name + "`, which the caller lent for reading"
		}
		if so.call != 0 {
			what = "what `" + so.Name + "` lends for reading"
		}
		here := strings.Replace(what, ",", " here,", 1)
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` " + pick(o.Borrow, "borrows from ", "is a window of ") + what}}
		for _, b := range c.binds {
			if b.borrow == root && b.source == o.Source && b.at != 0 {
				// Not where it is declared: an assignment gave it that place.
				d.Related[0] = diag.Label{Span: c.span(b.at), Text: "`" + o.Name + "` is given this here, a part of " + what}
				if bare := c.bare(c.placeOf(b.at)); c.tree.Node(bare).Kind == syntax.NodeIdent {
					d.Related[0].Text = "`" + o.Name + "` is given " + here
				}
				break
			}
		}
		d.Notes = []string{"what can be done through a borrow or a window is what can be done to the place it was made from"}
		if call := c.readCall(o.Source); call != 0 {
			c.callReads(&d, call, c.resultRead(o.Source))
		}
		if so.Param && so.Mode == types.ModeDefault {
			d.Help = []string{"to change what the caller lent, declare the " + c.what(o.Source) + " `" + so.Name + "` in the mode `inout`"}
		}
		if c.settled(o.Source) {
			d.Help = []string{"a package variable is written in the body of an `init` function; state that changes while the program runs belongs in a local variable, passed with `&` to the functions that change it"}
		}
		if w := c.info.Objects[o.Source]; w.Window && !w.Param && w.From != 0 && c.tree.Node(c.bare(w.From)).Kind == syntax.NodeSlice {
			// What `o` borrows from is a window, and the window says why it is read
			// only: it was made without `&`, or from a place that is read only.
			base := w.Source
			for base != 0 && c.info.Objects[base].Window && !c.info.Objects[base].Param && c.info.Objects[base].Source != 0 && c.info.Objects[base].Source != base {
				base = c.info.Objects[base].Source
			}
			if b := c.info.Objects[base]; base != 0 && b.Param && b.Mode == types.ModeDefault {
				d.Related = append(d.Related, diag.Label{Span: c.span(w.From), Text: "`" + w.Name + "` is a window of the " + c.what(base) + " `" + b.Name + "`, which the caller lent for reading"})
				d.Help = []string{"to change what the caller lent, declare the " + c.what(base) + " `" + b.Name + "` in the mode `inout`, and make `" + w.Name + "` with `&`"}
			} else if !c.locked(base) {
				d.Related = append(d.Related, diag.Label{Span: c.span(w.From), Text: "`" + w.Name + "` is a window made without `&`, to read through"})
				d.Notes = append(d.Notes, "`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive")
				at := c.span(w.From).Start
				d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "make the window with `&`"}}
			}
		}
	case o.cutAt != 0 || (o.From != 0 && c.cut(o.From) != 0):
		cut := o.cutAt
		if cut == 0 {
			cut = c.cut(o.From)
		}
		window := "`" + c.text(cut) + "`"
		d.Related = []diag.Label{{Span: c.span(cut), Text: "`" + o.Name + "` is made through " + window + ", a window made without `&`"}}
		d.Notes = []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive"}
		d.Help = []string{"give the window a name and make `" + o.Name + "` through that: `" + pick(o.Name == "w", "part", "w") + " := &" + c.text(cut) + "`"}
	case o.From != 0 && !o.Window && c.foundOn(o.From) != 0:
		or := c.foundOn(o.From)
		v := c.spare("v", "w", "found")
		held := c.text(c.tree.Node(or).A)
		d.Related = []diag.Label{{Span: c.span(or), Text: "`" + o.Name + "` refers to a part of what this `or` finds, which is only read without an `&`"}}
		d.Help = []string{"borrow the value first, `" + v + " := &" + held + " or { ... }`, and make `" + o.Name + "` through `" + v + "`"}
	case o.Window && o.From != 0:
		d.Related = []diag.Label{{Span: c.span(o.From), Text: "`" + o.Name + "` is a window made without `&`"}}
		d.Notes = []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive"}
		if inner := c.bare(o.From); c.tree.Node(inner).Kind == syntax.NodeSlice {
			at := c.span(o.From).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "make the window with `&`"}}
		}
	default:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
	}
	if bare := c.bare(node); o.Borrow && c.tree.Node(bare).Kind == syntax.NodeIdent && c.info.Ref[bare] == root {
		// `cur = cur.next`: the whole borrow is assigned, which may be meant to move
		// the borrow on to another place. That is written with `&`.
		does := "borrow"
		if o.reads {
			does = "read"
		}
		help := []string{"to make `" + o.Name + "` " + does + " another place from here on, lend it that place: `" + o.Name + " = &...`. Without `&` an assignment writes to the place that `" + o.Name + "` borrows"}
		for _, other := range d.Help {
			help = append(help, other)
		}
		d.Help = help
	}
	c.report(d)
}

// clauseTold reports whether a value that starts at the variable root, and that is used as how
// says, needs no message: the signature says that the result borrows, and its clause was
// reported.
func (c *checker) clauseTold(root int32, how string) bool {
	for c.info.Objects[root].field != 0 && c.info.Objects[root].Source != 0 {
		root = c.info.Objects[root].Source // what a field of the view borrows
	}
	for fi := c.fn; fi >= 0; fi = c.info.Funcs[fi].Outer {
		if waits := c.info.Funcs[fi].Waits; waits != 0 && (waits == root || waits < 0 && how == "returned" && c.info.Objects[root].Param) {
			return true
		}
		if !c.info.Funcs[fi].Lit {
			break
		}
	}
	return false
}

// clauseAgain reports whether the clause that a message is about to propose for one of several
// values of a `return` is the one that was proposed for another of them: the signature lacks it
// once, and that is told once.
func (c *checker) clauseAgain(fixes []diag.Fix) bool {
	if len(fixes) == 0 {
		return false
	}
	again := c.nth > 0 && fixes[0].Span == c.clauseSaid.Span && fixes[0].Replacement == c.clauseSaid.Replacement
	c.clauseSaid = fixes[0]
	return again
}

// escapes reports a window that is put where only a value that owns its storage may
// go. how says what happens to it: "returned", "stored in a literal".
func (c *checker) escapes(x operand, how string) {
	T := &c.info.Types
	text := c.text(x.node)
	owner := "another value"
	root := x.root
	for root != 0 && c.info.Objects[root].Window && c.info.Objects[root].Source != 0 && c.info.Objects[root].field == 0 {
		root = c.info.Objects[root].Source
	}
	if root != 0 && c.clauseTold(root, how) {
		return
	}
	behind := c.rawWindow(x.node)
	if root != 0 && c.info.Objects[root].Window && c.info.Objects[root].From != 0 && c.rawWindow(c.info.Objects[root].From) {
		behind = true // a variable that holds a window `unsafe.Slice` made
	}
	if root != 0 {
		owner = "`" + c.info.Objects[root].Name + "`"
		if o := c.info.Objects[root]; o.Param && o.Mode != types.ModeSink && T.Under(o.Type) == types.KindSlice {
			owner = "the caller of this function"
		} else if o.field != 0 {
			owner = "`" + o.Name + "` borrows, which another value"
		}
	}
	// A variable that stands for the place it was declared from is a borrow of the
	// whole slice: every other message calls it that.
	stands := c.stands(x.node)
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: "`" + text + "` is " + pick(stands, "a borrow", "a window") + " and cannot be " + how,
		Primary: diag.Label{Span: c.span(x.node), Text: "this refers to " + pick(stands, "a slice", "elements") + " that " + owner + " owns"},
		Notes:   []string{"a window borrows part of a slice or an array: it can be read, passed as an argument, held in a local variable and in a field of a `view struct`, and a function that says so with `from` returns it. It is never given away, or stored in another struct, a slice, a map or a package variable, since it must not outlive what it borrows from"},
	}
	if behind {
		d.Primary.Text = "this refers to elements behind a raw pointer, which a window does not own"
	}
	if inner := c.bare(x.node); c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 {
		if o := c.info.Objects[c.info.Ref[inner]]; o.Window && !o.Param {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` " + pick(o.Stands, "borrows a slice that another place owns", "holds a window")}}
		}
	}
	if stands {
		d.Notes = []string{"a borrow refers to a value where it is, as a window refers to part of a slice: it can be read, written through, passed as an argument, held in a local variable and in a field of a `view struct`, and a function that says so with `from` returns it. It is never given away, or stored in another struct, a slice, a map or a package variable, since it must not outlive what it borrows from"}
	}
	fixes := c.placeClause(x.node, x)
	c.clauseMissing(fixes)
	if c.clauseAgain(fixes) {
		return
	}
	d.Fixes = append(d.Fixes, fixes...)
	if fix, ok := c.lendsRows(x.node, root); ok {
		d.Fixes = append(d.Fixes, fix)
	}
	d.Help = c.viewWay(x.node)
	if clause := c.clauseForReading(x.node, x); len(fixes) == 0 && clause != "" {
		d.Help = c.forReading(x.node, x, clause)
	}
	switch {
	case stands && len(d.Help) > 0:
	case stands && c.givenToGoroutine(c.strip(x.node)) && c.cloneable(x.typ):
		d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(x.node), Replacement: "clone(" + c.tree.Text(x.node) + ")", Text: "to give the goroutine a copy, clone it", Choice: true})
	case stands:
		// A copy is not what a borrow of the whole slice is for.
		d.Help = []string{"use the borrow where it is: its methods can be called on it, and a function literal that is only called can use it"}
	case c.clonesElems(x.typ):
		// `clone` reads its argument: an `&` before the window goes.
		text := c.tree.Text(x.node)
		if c.isBorrow(x.node) {
			text = c.tree.Text(c.operandOf(x.node))
		}
		if copied, ok := c.cloneText(x.node, x.typ, text); ok {
			d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(x.node), Replacement: copied, Text: "to keep the elements, copy them into a slice of their own", Choice: true})
		} else {
			// A type with a cleanup method is not cloned.
			d.Help = append(d.Help, "`"+c.typeName(x.typ)+"` has a cleanup method, so `clone` makes no second value of it: use a value that owns its elements, made where the type's package makes them")
		}
	}
	c.report(d)
}

// cloneText returns the text that copies a window of type t, written as text, into a
// slice of its own. A type with a cleanup method is never cloned: a window that a
// conversion to it makes is cloned inside the conversion, `Bag(clone(s[1:]))`, where
// the package that declares the type writes that conversion; otherwise there is no
// such text.
func (c *checker) cloneText(node int32, t types.Type, text string) (string, bool) {
	T := &c.info.Types
	if T.Mentions(t) && !T.Cloneable(t) && !c.clonesElems(t) {
		// A type parameter that its constraint does not make cloneable.
		return "", false
	}
	if !T.HasCleanup(t) {
		return "clone(" + text + ")", true
	}
	inner := c.strip(node)
	if c.isBorrow(node) {
		inner = c.strip(c.operandOf(node))
	}
	n := c.tree.Node(inner)
	if n.Kind != syntax.NodeCall || c.info.Calls[inner].Kind != CallConversion || c.tree.ListLen(n.B) != 1 || c.elsewhere(t) >= 0 {
		return "", false
	}
	arg := c.tree.ListAt(n.B, 0)
	if from := c.info.TypeOf[arg]; from == types.Invalid || T.HasCleanup(from) || !c.clonesElems(from) {
		return "", false
	}
	return c.tree.Text(n.A) + "(clone(" + c.tree.Text(arg) + "))", true
}

// valueText names a value for a message: what is written, or one of the values of a call that
// returns several.
func (c *checker) valueText(value int32) string {
	if n := c.tree.Node(value); n.Kind == syntax.NodePart {
		return "result " + strconv.Itoa(int(n.B)+1) + " of `" + c.text(value) + "`"
	}
	return "`" + c.text(value) + "`"
}

// kindMismatch reports a value of one kind assigned to a variable of the other: a
// variable holds a value it owns, or a window, for its whole life. what names the value.
func (c *checker) kindMismatch(l int32, obj int32, x operand, value int32, what string) {
	o := c.info.Objects[obj]
	d := diag.Diagnostic{Code: diag.OwnerOrWindow}
	if o.Window {
		d.Message = "`" + o.Name + "` holds a window, and " + what + " is a slice that owns its elements"
		d.Primary = diag.Label{Span: c.span(value), Text: "nothing would own this slice"}
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` holds a window"}}
		d.Notes = []string{"a variable holds a value it owns, or a window, for its whole life: an owner frees its elements when it dies, and a window never does"}
		if kind := c.tree.Node(c.bare(value)).Kind; x.mode == modeVar && x.root != 0 && kind != syntax.NodeCall && kind != syntax.NodeOr && kind != syntax.NodePart {
			end := c.span(value).End
			d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "[:]", Text: "to look at `" + c.text(value) + "` through `" + o.Name + "`, take a window of it"}}
		} else {
			d.Help = []string{"store the slice in a variable of its own, and take a window of that"}
		}
	} else {
		d.Message = "`" + o.Name + "` owns its elements, and " + what + " is a window"
		d.Primary = diag.Label{Span: c.span(value), Text: "this refers to elements that something else owns"}
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared as an owner"}}
		d.Notes = []string{"a variable holds a value it owns, or a window, for its whole life: an owner frees its elements when it dies, and a window never does"}
		if copied, ok := c.cloneText(value, x.typ, c.tree.Text(value)); ok && c.clonesElems(x.typ) {
			if c.info.Types.IsShared(o.Type) && !strings.HasPrefix(copied, "shared(") {
				copied = "shared(" + copied + ")"
			}
			d.Fixes = []diag.Fix{{Span: c.span(value), Replacement: copied, Text: "to keep the elements, copy them into a slice of their own", Choice: true}}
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
	if c.info.Objects[obj].Stands {
		// A variable that stands for a place which owns its slice (rulings of
		// 2026-12-12). `row = &place` makes it borrow another such place, which is
		// seen to below; a value that owns its elements is written to the place, as
		// `u = v` is through a borrow of any other type; a window makes the variable
		// a window with a length of its own, in all of the function.
		switch {
		case c.isBorrow(r):
		case !c.windowValue(r) || c.cutsItself(inner, r):
			c.stood = append(c.stood, stoodUse{obj: obj, node: inner})
			return false
		default:
			c.windowGiven[inner] = true
			if value := c.strip(r); c.tree.Node(value).Kind == syntax.NodeIdent {
				// The value is not checked yet: the name is looked up here.
				if given := c.lookup(c.tree.Name(value)); given != 0 && c.info.Objects[given].Stands {
					c.standGiven[inner] = c.tree.Name(value)
				}
			}
			c.unstand(obj, inner)
		}
	}
	o := c.info.Objects[obj]
	if o.undecided && c.slicesItself(inner, r) {
		// `s = s[a:b]` before any other assignment: a cut fits a slice that owns its
		// elements and a window alike, so it does not decide which the variable is,
		// and writes nothing through it. Where the variable is an owner, which is
		// known when every function has been checked, the cut shortens it in place.
		c.lhs(l)
		if x := c.expr(r); x.mode != modeInvalid {
			cut := selfCut{obj: obj, target: l, value: c.strip(r), inLiteral: c.captured(obj) && !c.inTurnOf(obj)}
			if cut.inLiteral {
				cut.rebound = c.givenInside(l, obj)
			}
			c.ledElsewhere(obj, inner)
			c.selfCuts = append(c.selfCuts, cut)
			c.changes(obj, l, changeAssign)
		}
		return true
	}
	if c.lentSlice(obj) && c.windowLike(r) {
		return c.rebindParameter(l, r, obj)
	}
	if o.Kind != ObjVar || o.Func == -1 || o.Param || o.Type == types.Invalid || !(o.Borrow || o.Window || o.undecided) {
		return false
	}
	if o.Borrow && !c.isBorrow(r) {
		if o.reads && c.mayLend(r) {
			return c.readsAnother(l, r, obj)
		}
		return false // the value is written through the borrow
	}
	c.lhs(l)
	name := "`" + o.Name + "`"
	if c.captured(obj) && !o.undecided && !c.inTurnOf(obj) {
		if c.isBorrow(r) {
			c.borrowed(r)
		} else {
			c.expr(r)
		}
		c.report(c.givenInside(l, obj))
		return true
	}
	if c.isBorrow(r) {
		x := c.borrowed(r)
		if x.mode == modeInvalid || x.dropped || c.receiverBorrowed(r, "`"+o.Name+"`") {
			return true
		}
		if c.captured(obj) && !c.inTurnOf(obj) {
			c.report(c.windowInLiteral(l, r, x, obj))
			return true
		}
		window := T.Under(x.typ) == types.KindSlice
		if !c.rooted(x, r, window, "") {
			return true
		}
		if c.otherForm(x.typ, o.Type) {
			c.lentAsOther(r, x.typ, o.Type, "variable "+name, o.Ident, []string{}, false, false)
			return true
		}
		if w := c.way(x, o.Type); w.state != wayFound || len(w.steps) != 0 {
			if w.state == wayFound && c.lender(obj) {
				// An interface value that is lent a place holds the address of that
				// one place for as long as it lives.
				held := "what it holds"
				if lentPlace, ok := c.lentPlace(o); ok {
					held = "`" + lentPlace + "`"
				} else if o.Source != 0 && c.info.Objects[o.Source].Name != "" {
					held = "what `" + c.info.Objects[o.Source].Name + "` holds"
				}
				c.report(diag.Diagnostic{
					Code:    diag.WindowLength,
					Message: name + " is lent " + held + " as " + c.a(o.Type) + ", and cannot be lent another place",
					Primary: diag.Label{Span: c.span(r), Text: "this would make " + name + " stand for `" + c.text(c.operandOf(r)) + "`"},
					Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is declared here, as an interface value that is lent a place"}},
					Notes:   []string{"an interface value that is lent a place holds the address of that place, under the methods of the interface: they can be called, also those that change the place, and the value can be passed on; it is given no other place and no other value while it lives"},
					Help:    []string{"declare a variable of its own for the other place: `var " + c.spare("other", "second", "another") + " " + c.typeName(o.Type) + " = " + c.text(r) + "`"},
				})
				return true
			}
			y := x
			y.node, y.amp = c.operandOf(r), false
			if w.state != wayFound && c.renamedApart(x.typ, o.Type) {
				c.lentRenamed(r, y, o.Type, "variable "+name, o.Ident, false)
				return true
			}
			c.placeWanted = true
			c.wrongType(y.node, c.kindOf(y), c.describe(y), o.Type, "variable "+name, o.Ident, false)
			c.placeWanted = false
			return true
		}
		ro := c.sealed(x.root, r)
		if o.Stands && !c.placeGiven(x, r, ro) {
			// A window, or a place that does not own its slice: the variable is a
			// window from its declaration on.
			c.windowGiven[inner] = x.window || x.lent != 0
			if under := c.strip(c.operandOf(r)); c.tree.Node(under).Kind == syntax.NodeIdent && c.stands(under) {
				// `row = &other` for a variable that stands for a place: a borrow of a
				// borrow is a window. The place itself is what to borrow.
				given := c.info.Objects[c.info.Ref[under]]
				c.standGiven[inner] = "&" + given.Name
				if given.From != 0 && c.isBorrow(given.From) && c.placed[c.info.Ref[under]] == 0 {
					c.standPlace[inner] = o.Name + " = " + c.text(given.From)
				}
			}
			c.unstand(obj, inner)
			o = c.info.Objects[obj]
		}
		if o.Stands && c.placed[obj] == 0 {
			// The first other place the variable is given.
			c.placed[obj] = inner
		}
		if c.leadsAway(obj, r) {
			return true
		}
		c.ledElsewhere(obj, inner)
		c.binds = append(c.binds, bound{borrow: obj, source: x.root, at: r}, bound{borrow: obj, source: o.Source})
		c.standsFor(obj, r)
		switch {
		case o.Borrow && ro && !o.ReadOnly && o.writtenAt != 0:
			c.report(c.writtenGiven(obj, r, diag.Label{Span: c.span(o.writtenAt), Text: name + " is written through here"}))
			c.sealedTold(x.root)
		case o.Borrow && ro:
			if !o.ReadOnly || o.sealed {
				c.info.Objects[obj].sealed = true
				c.sealedGiven = append(c.sealedGiven, narrowing{window: obj, value: r, root: x.root})
			}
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
	if before.called != 0 && before.mode == modeVar && !before.window && T.Under(before.typ) == types.KindSlice {
		// The place of a slice that a call lends: the variable is a window of the slice
		// that is there, as one that is declared from the call is.
		before.window, before.ro = true, c.sealed(before.root, r)
	}
	if !(before.window && T.Under(before.typ) == types.KindSlice) {
		// A slice that owns its elements.
		if o.undecided {
			c.info.Objects[obj].undecided = false
			c.given(before, &x, "stored in "+name)
			c.changes(obj, l, changeAssign)
			return true
		}
		c.kindMismatch(l, obj, before, r, c.valueText(r))
		return true
	}
	if c.captured(obj) && !c.inTurnOf(obj) {
		c.report(c.windowInLiteral(l, r, before, obj))
		return true
	}
	if !c.rooted(before, r, true, "") {
		return true
	}
	// What is written through this variable is written through the window it is
	// given, wherever in the function that happens.
	if c.leadsAway(obj, r) {
		return true
	}
	c.ledElsewhere(obj, inner)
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
		c.from(n.value)
		if c.info.Objects[n.window].Written {
			c.readOnlyWindow(n.window, n.value, n.root)
		}
	}
}

// writtenGiven is the message for a borrow that the function writes through and that is
// given a place which cannot be written. at says where the write is made.
func (c *checker) writtenGiven(obj int32, r int32, at diag.Label) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: "`" + c.info.Objects[obj].Name + "` is written through, and `" + c.text(c.operandOf(r)) + "` cannot be written",
		Primary: diag.Label{Span: c.span(r), Text: "this place is read only"},
		Related: []diag.Label{at},
		Notes:   []string{"a borrow that the function writes through borrows only places that can be written, wherever in the function it is given them"},
		Help:    []string{"declare a second variable for the borrow that only reads"},
	}
	if by := c.sharedOn(c.placeOf(r)); by != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(by), Text: "what `" + c.text(by) + "` shares is read by all its owners, and written by none"})
		return d
	}
	if cut := c.cut(r); cut != 0 && !c.locked(c.rootOf(cut)) {
		// The place could be written, were the window on the way to it made with `&`.
		d.Related = append(d.Related, diag.Label{Span: c.span(cut), Text: "`" + c.text(cut) + "` is a window made without `&`, to read through"})
		d.Help = []string{"where the elements are to be written, " + c.windowNamed(cut) + ", and borrow from that", d.Help[0]}
	}
	return d
}

// sealedBorrows reports the places that cannot be written and that were given to a
// borrow which the function writes through by way of another one: `q := &p.kids[0]`
// before `p = &shown.kids[0]`, with a `q` that is assigned through. That `q` is written
// may be read after the place was given, so it is asked when every function has been
// checked. A borrow that is made from p later is read only itself, and a write through
// it has been refused where it stands.
func (c *checker) sealedBorrows() {
	for _, n := range c.sealedGiven {
		if !c.info.Objects[n.window].Written {
			continue
		}
		via := c.writtenVia(n.window)
		if via == 0 {
			continue
		}
		c.from(n.value)
		o, vo := c.info.Objects[n.window], c.info.Objects[via]
		at := diag.Label{Span: c.span(vo.Ident), Text: "`" + vo.Name + "` is made from `" + o.Name + "`, and is written through"}
		if vo.writtenAt != 0 {
			at = diag.Label{Span: c.span(vo.writtenAt), Text: "`" + vo.Name + "`, which is made from `" + o.Name + "`, is written through here"}
		}
		c.report(c.writtenGiven(n.window, n.value, at))
	}
}

// sealedTold forgets the places that a borrow was given so far: a write has just been
// refused because the borrow is read only, or what was made from it is, and one message
// about that is enough.
func (c *checker) sealedTold(obj int32) {
	if obj == 0 || !c.info.Objects[obj].sealed {
		return
	}
	left := []narrowing{}
	for _, n := range c.sealedGiven {
		if n.window != obj {
			left = append(left, n)
		}
	}
	c.sealedGiven = left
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

// lentBeside reports whether a variable is a parameter or the receiver, in the default
// mode and of a move type, of the function that a given slice parameter belongs to.
// What the caller lent for reading is there, unchanged, for the whole call, under
// whichever parameter the function reaches it, and however deep: an element of a
// `[][]int`, a field of a struct, what a pointer owns (ruling of 2026-12-12). A
// parameter of a copy type is not lent: it is a copy of the function's own, which the
// function may change. Neither is one of a type that is a copy type for some of the
// types its type parameters admit: the body is right for each of them.
//
// Nothing is lent beside the parameter that a `from` clause names: the caller keeps the
// argument of that one lent for as long as it uses the result, and every other argument
// for the call alone (see besideSource).
func (c *checker) lentBeside(other int32, param int32) bool {
	return !c.besideSource(other, param) && c.lentForCall(other, param)
}

// besideSource reports whether a slice parameter is one that the `from` clause of
// its function names, and other is another variable that the caller lent for the call.
func (c *checker) besideSource(other int32, param int32) bool {
	return other != param && c.isSource(param) && c.lentForCall(other, param)
}

// isSource reports whether a variable is a parameter that the `from` clause of its
// function names.
func (c *checker) isSource(param int32) bool {
	o := c.info.Objects[param]
	return o.Func != -1 && c.info.Names(c.info.Funcs[o.Func], param)
}

// lentForCall is the first half of lentBeside: what the caller keeps unchanged for as
// long as the function runs.
func (c *checker) lentForCall(other int32, param int32) bool {
	if other == 0 || other == noVariable {
		return false
	}
	o := c.info.Objects[other]
	return o.Kind == ObjVar && o.Param && o.Func != -1 && o.Func == c.info.Objects[param].Func && o.Mode == types.ModeDefault && o.Type != types.Invalid && !c.info.Types.MayCopy(o.Type)
}

// rebindParameter checks `p = r` for a slice parameter in the default mode. The
// parameter is the callee's own header, so it may be given another window of itself:
// nothing the caller sees changes. It may also be given another slice parameter in the
// default mode, or a window of one: the caller lent both for the whole call, and the
// function can change neither. It may not be given a window of anything else, which
// could change or go away while the parameter still refers to it.
func (c *checker) rebindParameter(l int32, r int32, obj int32) bool {
	T := &c.info.Types
	o := c.info.Objects[obj]
	c.info.Objects[obj].Cut = true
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
	if c.captured(obj) && !c.inTurnOf(obj) {
		c.report(c.givenInside(l, obj))
		return true
	}
	c.ledElsewhere(obj, c.strip(l))
	if inner := c.bare(r); c.tree.Node(inner).Kind == syntax.NodeIdent && before.root != 0 && c.info.Objects[before.root].undecided {
		// A variable that was declared without a value and is given its windows
		// further down: what it holds is known when the function has been checked.
		c.selfWindows = append(c.selfWindows, selfWindow{param: obj, local: before.root, target: l, value: r})
		return true
	}
	if !(before.window && T.Under(before.typ) == types.KindSlice) || before.root == 0 {
		c.notOfItself(l, r, obj, 0, 0, 0)
		return true
	}
	if before.root == obj {
		return true
	}
	if c.lentBeside(before.root, obj) {
		return true
	}
	if s := c.info.Objects[before.root]; s.Kind == ObjVar && s.Func != -1 && !s.Param && (s.Window || s.Borrow) {
		c.selfWindows = append(c.selfWindows, selfWindow{param: obj, local: before.root, target: l, value: r})
		return true
	}
	c.notOfItself(l, r, obj, before.root, 0, 0)
	return true
}

// notOfItself reports a slice parameter in the default mode that is given something
// else than a window of itself. other is the variable the value is a window of, when
// there is one, or noVariable for a value that no variable holds. via is the local
// window or borrow that the value went through, when there is one, and at is where
// that local was given it by an assignment: 0 when it was declared with it.
func (c *checker) notOfItself(l int32, r int32, obj int32, other int32, at int32, via int32) {
	if c.besideSource(other, obj) {
		c.notOfSource(r, obj, other, at, via)
		return
	}
	o := c.info.Objects[obj]
	what := c.what(obj)
	value := c.strip(r)
	written := c.text(value)
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: "the " + what + " `" + o.Name + "` can be given a window of a slice that the caller lent for reading, and `" + written + "` is not one",
		Primary: diag.Label{Span: c.span(r), Text: "not a window of `" + o.Name + "`, nor of a slice that is reached through a parameter in the default mode"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared in the default mode: a read only window of what the caller lent"}},
		Notes:   []string{"`" + o.Name + "` is the function's own view of a slice the caller lent for reading. It may move its ends, as in `" + o.Name + " = " + o.Name + "[1:]`, and it may stand for a window of any slice that is reached through a parameter in the default mode, as another slice parameter, an element of one or a field of a struct: the caller keeps all of those unchanged until the function returns. Anything else could change or go away while `" + o.Name + "` still refers to it"},
	}
	ofSource := c.isSource(obj)
	if ofSource {
		d.Message = "the " + what + " `" + o.Name + "` can be given a window of itself and of nothing else, and `" + written + "` is not one"
		d.Primary.Text = "not a window of `" + o.Name + "`"
		d.Related = append(d.Related, c.declaredWithFrom(o.Func, -1)...)
		d.Notes[0] = "`" + o.Name + "` is a read only view of a slice the caller lent, and the callers keep that one lent for as long as they use the result, since the `from` clause names it. So `" + o.Name + "` may move its ends, as in `" + o.Name + " = " + o.Name + "[1:]`. Anything else could change or go away while the result still refers to it"
	}
	named := c.tree.Node(value).Kind == syntax.NodeIdent
	if other != 0 {
		unheld := "a value that no variable holds"
		made := at
		if at == 0 && via != 0 {
			made = c.info.Objects[via].From
		}
		if made != 0 && (c.rawWindow(made) || c.behindRaw(made) != 0) {
			unheld = "storage behind a raw pointer"
		}
		of := unheld
		switch {
		case !named:
			of = "`" + c.text(c.strip(c.tree.Node(value).A)) + "`"
		case other != noVariable:
			of = "`" + c.info.Objects[other].Name + "`"
		}
		d.Primary.Text = "a window of " + of
		// Where the value comes from, and what that is: a variable of the function's
		// own is the one declared at that point, whatever else has its name.
		source, own, local := unheld, "", false
		if other != noVariable {
			s := c.info.Objects[other]
			source = "`" + s.Name + "`"
			switch {
			case s.Kind == ObjVar && s.Func == -1:
				own = ": " + source + " is a package variable"
			case s.Kind == ObjVar && !s.Param:
				own, local = ": "+source+" is a variable of the function's own", true
			}
		}
		switch {
		case via != 0:
			v := c.info.Objects[via]
			kind := "a window"
			if v.Borrow || v.Stands || (at != 0 && c.isBorrow(at)) || (at == 0 && v.From != 0 && c.isBorrow(v.From)) {
				kind = "a borrow"
			}
			if at != 0 {
				d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: "`" + v.Name + "` is given " + kind + " of " + source + " here" + own})
			} else {
				d.Related = append(d.Related, diag.Label{Span: c.span(v.Ident), Text: "`" + v.Name + "` is declared as " + kind + " of " + source + own})
			}
		case local && c.info.Objects[other].Ident != 0:
			d.Related = append(d.Related, diag.Label{Span: c.span(c.info.Objects[other].Ident), Text: source + " is declared here: a variable of the function's own"})
		}
		// Another parameter that is no slice lent for reading to this function: say
		// what it is.
		if other == noVariable {
			other = 0
		}
		if s := c.info.Objects[other]; other != 0 && s.Param && s.Ident != 0 && s.Func != -1 {
			name := "`" + s.Name + "`"
			switch {
			case s.Func != o.Func:
				d.Related = append(d.Related, diag.Label{Span: c.span(s.Ident), Text: name + " is a parameter of the function around this literal, lent for that call"})
			case s.Mode == types.ModeInout:
				d.Related = append(d.Related, diag.Label{Span: c.span(s.Ident), Text: name + " is declared `inout`: the function may change what it holds"})
			case s.Mode == types.ModeSink:
				d.Related = append(d.Related, diag.Label{Span: c.span(s.Ident), Text: name + " is declared `sink`: the function owns it, and frees it when it returns"})
			case s.Mode == types.ModeDefault && s.Type != types.Invalid && c.info.Types.IsCopy(s.Type):
				d.Related = append(d.Related, diag.Label{Span: c.span(s.Ident), Text: name + " is a copy of the function's own: the function may change it"})
			case s.Mode == types.ModeDefault && s.Type != types.Invalid && c.info.Types.MayCopy(s.Type):
				d.Related = append(d.Related, diag.Label{Span: c.span(s.Ident), Text: name + " is " + c.a(s.Type) + ", a copy type for some type arguments: " + name + " is then a copy of the function's own, which goes away when the function returns"})
				if ofSource {
					break
				}
				d.Notes = append(d.Notes, "a parameter in the default mode is lent by the caller only when its type is moved. The body of a function with type parameters is checked once, for every type they admit, so "+name+" counts as lent only if "+c.a(s.Type)+" is moved for every type argument")
			}
		}
	}
	switch {
	case named:
		d.Help = []string{"use `" + written + "` itself where its elements are needed, and leave `" + o.Name + "` as it is"}
	case other == 0 && via == 0 && c.tree.Node(value).Kind == syntax.NodeSlice:
		// A window of a value that no variable holds: a variable for the window
		// would outlive the value.
		d.Help = []string{"to look at other elements, give the value a name first, and declare a variable for a window of that one; leave `" + o.Name + "` as it is"}
	default:
		d.Help = []string{"to look at other elements, declare a variable for the window: `rest := " + written + "`"}
	}
	c.report(d)
}

// notOfSource reports a slice parameter that the `from` clause of its function names,
// and that is given a window of something else which the caller lent. The arguments are
// those of notOfItself.
func (c *checker) notOfSource(r int32, obj int32, other int32, at int32, via int32) {
	o, s := c.info.Objects[obj], c.info.Objects[other]
	f := c.info.Funcs[o.Func]
	name, source := "`"+o.Name+"`", "`"+s.Name+"`"
	d := diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: name + " is given a window of " + source + ", and `" + f.Name + "` may return only what borrows from " + name,
		Primary: diag.Label{Span: c.span(r), Text: "this comes from " + source + ", which the `from` clause does not name"},
		Related: c.declaredWithFrom(o.Func, -1),
		Notes:   []string{"the `from` clause names the one parameter that the result borrows from, and the callers keep that argument lent for as long as they use the result. The argument of " + source + " is lent for the call alone: it may change or go away while the result is still used. So " + name + " may move its ends, as in `" + o.Name + " = " + o.Name + "[1:]`, and stands for a window of nothing else"},
		Help:    []string{"where only this function reads the elements, declare a variable for the window: `" + c.spare("rest", "part", "window") + " := " + c.text(r) + "`", "where the result is to read them, let the caller choose what it passes as " + name},
	}
	for _, v := range c.info.SourceVars(f) {
		if v != other {
			continue
		}
		// The clause names it too, and each of the two for itself.
		d.Message = name + " is given a window of " + source + ", and stands for what the caller lent as " + name
		d.Primary.Text = "this comes from " + source
		d.Notes = []string{"the `from` clause names " + name + " and " + source + ", each for what its own argument lends. So " + name + " may move its ends, as in `" + o.Name + " = " + o.Name + "[1:]`, and stands for a window of nothing else"}
		d.Help[1] = "to return the elements of " + source + ", return the window of it by itself: `return " + c.text(r) + "`"
	}
	if c.tree.Node(c.strip(r)).Kind == syntax.NodeIdent {
		d.Help[0] = "where only this function reads the elements, use `" + c.text(r) + "` itself, and leave " + name + " as it is"
	}
	if via != 0 {
		where := c.span(c.info.Objects[via].Ident)
		if at != 0 {
			where = c.span(at)
		}
		d.Related = append(d.Related, diag.Label{Span: where, Text: "`" + c.info.Objects[via].Name + "` refers to " + source + " from here on"})
	}
	c.report(d)
}

// selfCut is an assignment `s = s[a:b]` that a local slice declared without a value is
// given before any other assignment.
type selfCut struct {
	obj    int32
	target int32
	value  int32

	// inLiteral is set for a cut inside a function literal of a slice that is declared around
	// it. Where the slice ends up a window, the cut is refused with rebound.
	inLiteral bool
	rebound   diag.Diagnostic
}

// ownerCuts checks the cuts of slices declared without a value that came before any
// assignment said what the slices are. Each is the cut of an owner where its slice
// ended up one, and of a window elsewhere. It runs when every function has been
// checked, since the assignment that decides may come after the cut in the text.
func (c *checker) ownerCuts() {
	for _, s := range c.selfCuts {
		c.from(s.target)
		switch o := c.info.Objects[s.obj]; {
		case !o.Window && !o.Borrow:
			c.ownerCut(s.target, s.value)
		case o.Window && s.inLiteral:
			c.report(s.rebound)
		case o.Window && !o.ReadOnly && (!o.open || o.Written):
			// A cut without `&` is a read only window, and the variable is one to
			// write through, as it is after a cut of a window it was given before.
			c.readOnlyWindow(s.obj, s.value, s.obj)
		}
	}
}

// ofParameter checks the windows that slice parameters were given through local
// variables: each variable holds windows of that parameter alone. It runs when every
// function has been checked, since a variable may be given another window after the
// assignment that uses it.
func (c *checker) ofParameter() {
	for _, w := range c.selfWindows {
		c.from(w.target)
		if !c.info.Objects[w.local].Window && !c.info.Objects[w.local].Borrow {
			// The variable never held a window: it owns a slice, or nothing.
			c.notOfItself(w.target, w.value, w.param, 0, 0, 0)
			continue
		}
		seen := map[int32]bool{}
		other, at, via := c.strayed(w.local, w.param, seen)
		if other != 0 {
			c.notOfItself(w.target, w.value, w.param, other, at, via)
		}
	}
}

// noVariable stands, where a variable is named as the source of a window or a borrow,
// for a value that no variable holds.
const noVariable = int32(-1)

// strayed follows what a local window or borrow was made from, and returns the first
// variable that is not the parameter, nor another one that the caller lent for
// reading: with the place where the window of it was given, when an assignment gave
// it, and the local that was given it. The variable is noVariable for a local that was
// declared from a value that no variable holds, as the variable of a loop over
// `range &rows()`, whose value is gone when the loop ends, or that an assignment gave a
// window made from a raw pointer. It is 0 when every window
// comes from what the caller lent.
func (c *checker) strayed(local int32, param int32, seen map[int32]bool) (int32, int32, int32) {
	if seen[local] {
		return 0, 0, 0
	}
	seen[local] = true
	sources := []bound{}
	o := c.info.Objects[local]
	if o.Source != 0 {
		sources = append(sources, bound{borrow: local, source: o.Source})
	} else if o.From != 0 || o.rootless {
		return noVariable, 0, local
	}
	for _, b := range c.binds {
		if b.borrow != local {
			continue
		}
		if b.source == 0 && b.at != 0 {
			// An assignment gave it what no variable holds, as a window made from a raw
			// pointer.
			return noVariable, b.at, local
		}
		if b.source != 0 {
			sources = append(sources, b)
		}
	}
	for _, b := range sources {
		if b.source == param || c.lentBeside(b.source, param) {
			continue
		}
		s := c.info.Objects[b.source]
		if s.Kind == ObjVar && s.Func != -1 && !s.Param && (s.Window || s.Borrow) {
			if other, at, via := c.strayed(b.source, param, seen); other != 0 {
				return other, at, via
			}
			continue
		}
		return b.source, b.at, local
	}
	return 0, 0, 0
}

// windowInLiteral is the message for a window, x, that a function literal gives at r to a slice
// of the function around it. A slice that is declared without a value holds no window before
// that, and holds a slice of its own where it is given one.
func (c *checker) windowInLiteral(l int32, r int32, x operand, obj int32) diag.Diagnostic {
	d := c.givenInside(l, obj)
	o := c.info.Objects[obj]
	if !o.undecided {
		return d
	}
	name := "`" + o.Name + "`"
	d.Message = name + " belongs to the function around this literal, and cannot be given a window inside it"
	d.Primary = diag.Label{Span: c.span(r), Text: "this refers to elements that something else owns"}
	d.Notes = []string{name + " is declared without a value, and is a window or a slice of its own by what it is given first", d.Notes[0]}
	d.Help = []string{"to look at the elements inside the literal alone, declare a window there: `mine := ...`"}
	from := c.strip(r)
	if c.isBorrow(r) {
		from = c.operandOf(r)
	}
	if copied, ok := c.cloneText(from, x.typ, c.tree.Text(from)); ok && c.cloneable(c.info.Types.Elem(x.typ)) {
		d.Fixes = []diag.Fix{{Span: c.span(r), Replacement: copied, Text: "to keep the elements, copy them into a slice of their own", Choice: true}}
	}
	return d
}

// givenInside is the message for a borrow or a window of the function around a literal that
// the literal gives something else to refer to. What a borrow refers to must outlive
// it, and that is checked in the function that declares it: the literal may run when
// what it names here is gone.
func (c *checker) givenInside(l int32, obj int32) diag.Diagnostic {
	o := c.info.Objects[obj]
	name := "`" + o.Name + "`"
	what, other, help := "a borrow", "another place", "to write the value that "+name+" borrows, assign without `&`"
	if !o.Borrow {
		what, other, help = "a window", "other elements", "to look at other elements inside the literal, declare a window there: `mine := ...`"
	}
	return diag.Diagnostic{
		Code:    diag.CaptureRebound,
		Message: name + " is " + what + " of the function around this literal, and cannot be given " + other + " inside it",
		Primary: diag.Label{Span: c.span(l), Text: "this would change what " + name + " refers to"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is declared here, outside the function literal"}},
		Notes:   []string{"what " + what + " refers to must outlive it, and cb checks that in the function that declares it; a function literal runs when it is called, which that check cannot follow"},
		Help:    []string{help, "or give " + name + " its new value in the function that declares it, with what the literal returns"},
	}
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
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " holds a window that is made with `&`, to write through"}},
		Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive"},
	}
	switch {
	case c.locked(root):
		so := c.info.Objects[root]
		if so.call != 0 {
			d.Notes = []string{}
			c.callReads(&d, so.call, c.resultLent(so))
		} else if so.Ident != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(so.Ident), Text: "`" + so.Name + "` is read only"})
		}
		help := []string{"declare a second variable for the window that is only read"}
		help = append(help, d.Help...)
		d.Help = help
	case c.tree.Node(c.bare(r)).Kind == syntax.NodeSlice && !c.isBorrow(r):
		at := c.span(r).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "make the window with `&`"}}
	}
	if at, made := c.madeWindow(obj); made && c.cutsItself(o.Ident, r) {
		// Written as a cut of the slice in the place the variable was declared from,
		// which it would be if the variable were given a window nowhere.
		d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: c.givenAgain(o.Name, at)})
		d.Notes = append(d.Notes, "were "+name+" given a window nowhere, it would stand for `"+c.text(c.lent(o.From))+"`, and `"+o.Name+" = "+c.text(r)+"` would cut the slice there short")
		d.Help = append(d.Help, "to cut the slice in `"+c.text(c.lent(o.From))+"` short, declare another variable for the window, and leave "+name+" as it is")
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
			Notes:   []string{"`s[a:b]` is a window to read through; `&s[a:b]` is one that elements can be written through, and nothing else may use that part of the slice while it is alive"},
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
