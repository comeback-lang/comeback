package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds what is said of a cursor where the program did not write what it meant: the
// arguments of the functions that make one, and the names that a cursor has not.

// cursorArgs looks at the arguments of a call of `CursorOf`, `Follow` or `RefOf` whose type
// arguments are not written, before those are worked out. A cursor of a type that is declared
// over one is given as the cursor that it is, as where it is read. Arguments that the function
// does not take are reported here, where it can be said what the program meant, and not as type
// arguments that nothing says; it returns true then.
func (c *checker) cursorArgs(node int32, fi int32, args []operand) bool {
	pkg := c.info.Packages[c.info.Funcs[fi].Pkg]
	name := c.info.Funcs[fi].Name
	if !pkg.Held || pkg.Path != "arena" || c.inArena() || name != "CursorOf" && name != "Follow" && name != "RefOf" {
		return false
	}
	for _, x := range args {
		if x.mode == modeInvalid || x.mode == modeType || x.mode == modeBuiltin || x.mode == modeNone || x.mode == modeNoValue || x.amp || x.typ == types.Invalid || x.typ == types.UntypedNull {
			return false
		}
	}
	T := &c.info.Types
	list := c.tree.Node(node).B
	if _, _, ok := c.cursorOf(args[0].typ); ok && name != "CursorOf" && c.cursorUnder(args[0].typ) != args[0].typ {
		at := c.asCursor(c.tree.ListAt(list, 0), args[0])
		c.tree.Lists[int(list)+1] = at
		args[0] = c.expr(at)
	}
	d := diag.Diagnostic{Code: diag.WrongType}
	// The name of the function, which another one of the package may be meant for.
	callee := c.span(c.strip(c.tree.Node(node).A))
	callee.Start = callee.End - len(name)
	graph, _, cursor := c.cursorOf(args[0].typ)
	to, ref := c.info.ofArena(args[0].typ, "Ref")
	first := c.text(args[0].node)
	if name == "RefOf" {
		if !ref {
			return false
		}
		d.Message = "`" + first + "` is a Ref already, and `RefOf` returns the one of a cursor"
		d.Primary = diag.Label{Span: c.span(args[0].node), Text: "this is " + c.a(args[0].typ)}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.tree.Text(args[0].node), Text: "use the Ref"}}
		c.report(d)
		return true
	}
	if len(args) != 2 || !strings.HasSuffix(c.tree.Text(c.strip(c.tree.Node(node).A)), name) {
		return false
	}
	second := c.text(args[1].node)
	takes := pick(name == "Follow", "a cursor", "the graph")
	if !cursor {
		graph = args[0].typ
	}
	if ref {
		// The two in the other order.
		in := args[1].typ
		if g, _, ok := c.cursorOf(in); ok == (name == "Follow") {
			in = pickType(ok, g, in)
		} else {
			in = types.Invalid
		}
		if in == types.Invalid || len(c.info.logsOf(in, to[0])) != 1 {
			return false
		}
		d.Message = "`" + name + "` takes " + takes + " first and then the Ref, and `" + first + "` is " + c.a(args[0].typ)
		d.Primary = diag.Label{Span: c.span(args[0].node), Text: "the Ref stands where " + takes + " is asked for"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(args[0].node).Start, End: c.span(args[1].node).End}, Replacement: c.tree.Text(args[1].node) + ", " + c.tree.Text(args[0].node), Text: "write them in the other order"}}
		c.report(d)
		return true
	}
	to, ref = c.info.ofArena(args[1].typ, "Ref")
	if T.Kind(args[0].typ) == types.KindOptional && ref {
		in := T.Elem(args[0].typ)
		if g, _, ok := c.cursorOf(in); ok && name == "Follow" {
			in = g
		} else if T.Points(in) {
			in = T.Elem(T.Underlying(in))
		}
		if len(c.info.logsOf(in, to[0])) == 1 {
			c.mayBeAbsent(args[0], "`"+first+"` "+c.lost(args[0].typ)+", but `"+name+"` takes "+takes, false)
			return true
		}
	}
	switch {
	case name == "CursorOf" && cursor:
		d.Code = diag.NoLogInGraph
		d.Message = "`" + first + "` is a cursor, and `CursorOf` takes the graph itself"
		d.Primary = diag.Label{Span: c.span(args[0].node), Text: "this is " + c.a(args[0].typ) + ", a place in a graph"}
		d.Notes = []string{"a cursor borrows its graph, so every Ref of the graph is followed from it"}
		d.Fixes = []diag.Fix{{Span: callee, Replacement: "Follow", Text: "follow the Ref in the graph of `" + first + "`"}}
	case name == "CursorOf" && ref && T.IsView(args[0].typ):
		c.noGraph(args[0].node, args[0].typ, to[0], true)
		return true
	case name == "Follow" && !cursor && ref && len(c.info.logsOf(graph, to[0])) == 1:
		d.Message = "`" + first + "` is a graph, and `Follow` goes on from a cursor in one"
		d.Primary = diag.Label{Span: c.span(args[0].node), Text: "this is " + c.a(args[0].typ)}
		d.Fixes = []diag.Fix{{Span: callee, Replacement: "CursorOf", Text: "make a cursor of the Ref in the graph"}}
	case T.IsInteger(T.Default(args[1].typ)) && (cursor || T.Under(graph) == types.KindStruct):
		// A Ref that was kept as a number. Of which type the value is only the program knows,
		// unless the graph has one Log alone.
		of, logs := types.Invalid, 0
		for i := 0; T.Under(graph) == types.KindStruct && i < T.NumFields(graph); i++ {
			if held, ok := c.info.ofArena(T.Field(graph, i).Type, "Log"); ok {
				of, logs = held[0], logs+1
			}
		}
		param := c.info.Objects[c.info.Funcs[fi].Params[1]]
		if logs == 1 {
			c.assign(&args[1], T.Instance(T.Origin(param.Type), []types.Type{of}), "parameter `"+param.Name+"` of `"+name+"`", param.Ident)
			return true
		}
		d.Message = "`" + second + "` is a number, and `" + name + "` takes the Ref of a value"
		d.Primary = diag.Label{Span: c.span(args[1].node), Text: "this does not say of which type the value is"}
		d.Help = []string{"for an index that was kept as a number, as in a file, `" + c.arenaName() + ".RefFrom[T](" + pick(args[1].typ == types.Uint32 || T.IsUntyped(args[1].typ), second, "uint32("+second+")") + ")` makes the Ref again, with the type of the value in place of `T`"}
	default:
		return false
	}
	c.report(d)
	return true
}

// isArena reports whether package `arena` declares an object.
func (c *checker) isArena(obj int32) bool {
	for i, p := range c.info.Packages {
		if p.Held && p.Path == "arena" {
			return c.scopes[c.pkgScopes[i]].names[c.info.Objects[obj].Name] == obj
		}
	}
	return false
}

// valuesIn returns the nodes of a list, such as the arguments of a call.
func (c *checker) valuesIn(list int32) []int32 {
	nodes := []int32{}
	for i := 0; i < c.tree.ListLen(list); i++ {
		nodes = append(nodes, c.tree.ListAt(list, i))
	}
	return nodes
}

// pickType returns a where yes is set, and else b.
func pickType(yes bool, a types.Type, b types.Type) types.Type {
	if yes {
		return a
	}
	return b
}

// listForSpan completes the message on a list of what a Span leads to, as a cursor reads one,
// where the Span itself is asked for.
func (c *checker) listForSpan(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	_, items := c.info.ofArena(found, "Items")
	_, links := c.info.ofArena(found, "Links")
	if _, span := c.info.ofArena(target, "Span"); !span || !items && !links {
		return false
	}
	d.Notes = []string{"a Span that is read through a cursor is a view of what it leads to; what a graph keeps is the Span"}
	if link := c.strip(node); c.cursorRead(link) != 0 {
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.asValueRead(link, c.cursorRead(link)), Text: "read the Span itself, from the value"}}
	}
	return true
}

// cursorMade says how a cursor is made, where a program writes a conversion or a literal for one:
// args are the values that it gives. It is empty for every other type.
func (c *checker) cursorMade(t types.Type, args []int32) []string {
	if _, _, ok := c.cursorOf(t); !ok {
		return []string{}
	}
	with := "(g, r)"
	if len(args) == 2 {
		with = "(" + c.text(args[0]) + ", " + c.text(args[1]) + ")"
	}
	made := []string{"a cursor is made by `" + c.arenaName() + ".CursorOf" + with + "`, of a graph and the Ref of a value in it"}
	if c.cursorUnder(t) != t {
		made = append(made, "`"+c.typeName(t)+"("+c.arenaName()+".CursorOf"+with+")` makes "+c.a(t)+" of it")
	}
	return made
}

// cursorLiteral reports a literal of a cursor whose fields are named: a cursor is made by a
// function, which holds the Ref to the graph.
func (c *checker) cursorLiteral(n syntax.Node, t types.Type) bool {
	made := c.cursorMade(t, []int32{})
	if len(made) == 0 || c.inArena() {
		return false
	}
	c.report(diag.Diagnostic{
		Code:    diag.NotExported,
		Message: "a literal of `" + c.typeName(t) + "` cannot be written: the fields of a cursor are not exported",
		Primary: diag.Label{Span: c.span(c.tree.Node(c.tree.ListAt(n.B, 0)).A), Text: "what a cursor has as fields can be used inside `arena` only"},
		Help:    made,
	})
	c.elementsOnly(n.B)
	return true
}

// notOfCursor completes the message on a name that is written after a cursor, or after a list
// that is read through one, and that neither has: what a function of the package does.
func (c *checker) notOfCursor(d *diag.Diagnostic, node int32, name string) bool {
	n := c.tree.Node(node)
	at := c.strip(n.A)
	asked := strings.ToLower(name)
	if cursor := c.wholeRead(at); cursor != 0 {
		text, pkg := c.text(cursor), c.arenaName()
		switch asked {
		case "ref", "refof":
			d.Help = []string{"`" + pkg + ".RefOf(" + text + ")` returns the Ref of the value"}
		case "follow":
			d.Help = []string{"`" + pkg + ".Follow(" + text + ", r)` is the cursor of what a Ref `r` names in the graph of `" + text + "`"}
		case "graph":
			d.Help = []string{"the graph is what the cursor was made of; from the cursor, `" + pkg + ".Follow(" + text + ", r)` leads to whatever a Ref `r` names in it"}
		default:
			return false
		}
		d.Notes = []string{"`" + text + "` is a cursor, which has the fields and the methods of the value that it is at, and none of its own"}
		return true
	}
	t := c.info.TypeOf[at]
	if c.isRef(t) {
		to, _ := c.info.ofArena(t, "Ref")
		_, similar := closest(name, c.info.Types.Names(t, c.at))
		if similar && c.info.Types.LookupFrom(to[0], name, c.at).Kind == types.NotFound {
			return false // `r.Indx()`, which means a method of the Ref itself
		}
		text := c.text(n.A)
		d.Notes = []string{"a Ref is the name of a value, and has none of its fields and methods"}
		d.Help = []string{"`" + c.arenaName() + ".Follow(n, " + text + ")` is the cursor of the value in the graph of a cursor `n`, and `Get(" + text + ")` of the Log lends the value"}
		return true
	}
	_, items := c.info.ofArena(t, "Items")
	_, links := c.info.ofArena(t, "Links")
	if !items && !links || asked != "ref" && asked != "refs" {
		return false
	}
	text := c.text(n.A)
	if asked == "ref" {
		i := "i"
		if src := c.tree.File.Text[c.span(node).End:]; strings.HasPrefix(src, "(") && strings.Index(src, ")") > 1 && strings.Index(src, ")") < 24 {
			i = src[1:strings.Index(src, ")")]
		}
		d.Help = []string{"`" + c.arenaName() + ".RefOf(" + text + ".Get(" + i + "))` is the Ref of the value at that place"}
	} else if cursor := c.cursorRead(at); cursor != 0 {
		d.Help = []string{"the Span itself is read from the value: `" + c.asValueRead(at, cursor) + ".Refs()` gives the Refs"}
	} else {
		return false
	}
	return true
}

// cursorAsked adds, to the message on a Ref where a cursor is asked for, what makes one of it.
func (c *checker) cursorAsked(d *diag.Diagnostic, node int32, target types.Type) bool {
	T := &c.info.Types
	if T.Kind(target) == types.KindOptional {
		target = T.Elem(target)
	}
	_, of, ok := c.cursorOf(target)
	found := c.info.TypeOf[c.strip(node)]
	maybe := T.Kind(found) == types.KindOptional
	if maybe {
		found = T.Elem(found)
	}
	if to, ref := c.info.ofArena(found, "Ref"); !ok || !ref || to[0] != of {
		return false
	}
	pkg, r := c.arenaName(), c.text(node)
	if maybe {
		r = "r"
	}
	d.Notes = []string{"a Ref names a value of a graph, and does not say of which: a cursor knows its graph"}
	d.Help = []string{"`" + pkg + ".Follow(n, " + r + ")` is the cursor of the value in the graph of a cursor `n`, and `" + pkg + ".CursorOf(g, " + r + ")` that in a graph `g`"}
	return true
}

// loopedByPlace says how the places of a list that is read through a cursor are looped over, for a
// loop over `All` whose cursors are kept longer than for a turn. loop is the loop, and item how
// it names what it is given. It is empty for a loop over anything else.
func (c *checker) loopedByPlace(loop int32, item string) []string {
	over := c.tree.Node(c.strip(c.tree.Node(loop).B))
	if over.Kind != syntax.NodeCall {
		return []string{}
	}
	sel := c.tree.Node(c.strip(over.A))
	if sel.Kind != syntax.NodeSelector || c.tree.Name(sel.B) != "All" {
		return []string{}
	}
	t := c.info.TypeOf[c.strip(sel.A)]
	_, items := c.info.ofArena(t, "Items")
	if _, links := c.info.ofArena(t, "Links"); !items && !links {
		return []string{}
	}
	text := c.text(sel.A)
	return []string{"loop over the places, and take each cursor with `Get`, which borrows from the graph and not from the turn: `for i := range " + text + ".Len() { " + item + " := " + text + ".Get(i) ... }`"}
}
