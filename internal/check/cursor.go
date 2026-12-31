package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks the reading of a cursor, a place in a graph of values that name each other
// by the Refs of package `arena`:
//
//	n := arena.CursorOf(file, root)
//	for n.kind == Name {
//		n = n.parent or { return false }
//	}
//
// A cursor has no fields that a program can name. What is read through it is a part of the
// value that it is at, and a link there is read as the cursor of what it leads to. The checker
// writes each such expression again, in its own tree, as a call of a function of the package,
// which lends the value from the graph with a `from` clause: `element(n).kind`, and
// `linkMaybe(n, fieldOffset())`. So every rule on what a call lends holds for a cursor, and the
// passes that follow see calls alone.

// A wroteFunc is what an identifier stands for that the checker wrote: a function with type
// parameters and its type arguments, or, where fn is -1, the type as, or what measures the
// field sel of a struct of the type of.
type wroteFunc struct {
	fn   int32 // the template, or -1
	args []types.Type
	as   types.Type
	of   types.Type
	sel  types.Selection
}

// A cursorKind is how a type of package `arena` reads through a cursor.
type cursorKind uint8

const (
	noLink cursorKind = iota
	linkOne
	linkOptional
	linkItems
	linkLinks
)

// linkFuncs are the functions of package `arena` that read each kind of link.
var linkFuncs = [...]string{linkOne: "link", linkOptional: "linkMaybe", linkItems: "items", linkLinks: "links"}

// ofArena reports whether a type is an instance of a type of package `arena` with a name, and
// returns its type arguments.
func (info *Info) ofArena(t types.Type, name string) ([]types.Type, bool) {
	T := &info.Types
	if T.Kind(t) != types.KindNamed || T.Origin(t) == types.Invalid || T.Name(T.Origin(t)) != name {
		return []types.Type{}, false
	}
	if pkg := T.Package(t); pkg < 0 || !info.Packages[pkg].Held || info.Packages[pkg].Path != "arena" {
		return []types.Type{}, false
	}
	return T.TypeArgs(t), true
}

// cursorOf returns the type of the graph and the type of the value of a cursor, also of one
// whose type is declared over a cursor.
func (c *checker) cursorOf(t types.Type) (types.Type, types.Type, bool) {
	if args, ok := c.info.ofArena(c.cursorUnder(t), "Cursor"); ok {
		return args[0], args[1], true
	}
	return types.Invalid, types.Invalid, false
}

// cursorAt reports whether a type is that of a cursor at a value of the type of.
func (c *checker) cursorAt(t types.Type, of types.Type) bool {
	_, at, ok := c.cursorOf(t)
	return ok && at == of
}

// cursorUnder returns the type that a type is declared over, through every declaration, where
// it is a view.
func (c *checker) cursorUnder(t types.Type) types.Type {
	T := &c.info.Types
	for depth := 0; depth < 64 && T.IsView(t); depth++ {
		over := c.overOnce(t)
		if over == t {
			break
		}
		t = over
	}
	return t
}

// overOnce returns the type that a type is declared over, where that is a type with a name too:
// `File` for `type Other File`. It returns every other type itself.
func (c *checker) overOnce(t types.Type) types.Type {
	T := &c.info.Types
	if t == types.Invalid || T.Kind(t) != types.KindNamed {
		return t
	}
	decl := t
	if o := T.Origin(t); o != types.Invalid {
		decl = o
	}
	if T.Decl(decl) == 0 {
		return t
	}
	over := c.declaredOver[c.info.Ref[c.tree.Node(T.Decl(decl)).A]]
	if over == types.Invalid || T.Kind(over) != types.KindNamed {
		return t
	}
	if decl != t {
		// `Place[int]`, of `type Place[K any] arena.Cursor[Graph[K], Node[K]]`.
		over = T.Subst(over, T.TypeParams(decl), T.TypeArgs(t))
	}
	return over
}

// inArena reports whether the package that is being checked is `arena` itself, where a cursor
// is the struct that it is declared as.
func (c *checker) inArena() bool {
	return c.at >= 0 && c.info.Packages[c.at].Held && c.info.Packages[c.at].Path == "arena"
}

// linkOf returns how a field of a type is read through a cursor, and the type of the value
// that the link leads to.
func (c *checker) linkOf(t types.Type) (cursorKind, types.Type) {
	T := &c.info.Types
	if to, ok := c.info.ofArena(t, "Ref"); ok {
		return linkOne, to[0]
	}
	if T.Kind(t) == types.KindOptional {
		if to, ok := c.info.ofArena(T.Elem(t), "Ref"); ok {
			return linkOptional, to[0]
		}
	}
	if of, ok := c.info.ofArena(t, "Span"); ok {
		if to, ok := c.info.ofArena(of[0], "Ref"); ok {
			return linkLinks, to[0]
		}
		return linkItems, of[0]
	}
	return noLink, types.Invalid
}

// LogOffset returns where the one field of a struct that is an `arena.Log` of a type lies in it,
// in bytes, and false where there is none, or more than one.
func (info *Info) LogOffset(graph types.Type, of types.Type) (int64, bool) {
	fields := info.logsOf(graph, of)
	if len(fields) != 1 {
		return 0, false
	}
	return info.Types.Offset(graph, fields[0], info.Layout), true
}

// logsOf returns the fields of a struct that are an `arena.Log` of a type. Only a struct that
// holds its fields itself has any: what a view borrows lies elsewhere, and a type parameter
// stands for more than one graph.
func (info *Info) logsOf(graph types.Type, of types.Type) []int {
	T := &info.Types
	fields := []int{}
	if T.Under(graph) != types.KindStruct || T.HoldsBorrow(graph) || T.IsParam(graph) {
		return fields
	}
	for i := 0; i < T.NumFields(graph); i++ {
		if held, ok := info.ofArena(T.Field(graph, i).Type, "Log"); ok && held[0] == of {
			fields = append(fields, i)
		}
	}
	return fields
}

// arenaFunc returns the index of a function of package `arena`, by its name.
func (c *checker) arenaFunc(name string) int32 {
	for i, p := range c.info.Packages {
		if p.Held && p.Path == "arena" {
			obj := c.scopes[c.pkgScopes[i]].names[name]
			c.resolve(obj)
			return c.info.Objects[obj].Func
		}
	}
	return -1
}

// ---- What the checker writes

// A readFor is what the code around an expression has said of it, for one that is written again
// and checked once more.
type readFor struct {
	useNode, opens, oneCall, listed, askedOf int32
	useKind                                  uint8
	listedCalled                             bool
}

func (c *checker) readFor() readFor {
	return readFor{useNode: c.useNode, useKind: c.useKind, opens: c.opens, oneCall: c.oneCall, listed: c.listed, listedCalled: c.listedCalled, askedOf: c.askedOf}
}

// rewritten checks an expression that was written again, as what was said of it before asks for.
func (c *checker) rewritten(node int32, n syntax.Node, was readFor) operand {
	c.tree.Nodes[node] = n
	c.useNode, c.useKind, c.opens, c.oneCall = was.useNode, was.useKind, was.opens, was.oneCall
	c.listed, c.listedCalled, c.askedOf = was.listed, was.listedCalled, was.askedOf
	return c.exprNode(node)
}

// already returns a node that has been read as x, for the check of what is written around it:
// x is what the next check of the node gives, so that the expression is checked once.
func (c *checker) already(node int32, x operand) int32 {
	c.readAs[node] = x
	return node
}

// callOf writes a call of a function of package `arena` with its type arguments, over the span
// of a node.
func (c *checker) callOf(node int32, name string, targs []types.Type, args ...int32) syntax.Node {
	callee := c.addNode(syntax.Node{Kind: syntax.NodeIdent, Span: c.span(node), Name: c.tree.Names.Intern(name)})
	c.madeNames[callee] = wroteFunc{fn: c.arenaFunc(name), args: targs}
	return syntax.Node{Kind: syntax.NodeCall, Span: c.span(node), A: callee, B: c.addList(args)}
}

// lentElement writes the call that lends the value a cursor is at, which was read as x at node.
func (c *checker) lentElement(node int32, x operand) syntax.Node {
	graph, of, _ := c.cursorOf(x.typ)
	return c.callOf(node, "element", []types.Type{graph, of}, c.asCursor(node, x))
}

// asCursor is already for a cursor: one whose type is declared over a cursor is converted, by a
// call that the checker writes.
func (c *checker) asCursor(node int32, x operand) int32 {
	under := c.cursorUnder(x.typ)
	if c.already(node, x); under == x.typ {
		return node
	}
	callee := c.addNode(syntax.Node{Kind: syntax.NodeIdent, Span: c.span(node), Name: c.tree.Names.Intern("Cursor")})
	c.madeNames[callee] = wroteFunc{fn: -1, as: under}
	return c.addNode(syntax.Node{Kind: syntax.NodeCall, Span: c.span(node), A: callee, B: c.addList([]int32{node})})
}

// givenName checks the name of a function, or of a type, that the checker wrote.
func (c *checker) givenName(node int32, g wroteFunc) operand {
	if g.as != types.Invalid {
		return operand{mode: modeType, typ: g.as}
	}
	inst := c.instFunc(g.fn, g.args)
	f := c.info.Funcs[inst]
	c.info.Inst[node] = inst + 1
	if !f.Open {
		c.use(f.Object)
	}
	return operand{mode: modeFunc, typ: f.Sig, obj: f.Object}
}

// offsetOf writes the call that measures where a field lies in a struct, over the span of a
// node. What it yields is known where the function is lowered: the struct may be an instance of
// a type whose type arguments are type parameters here.
func (c *checker) offsetOf(node int32, of types.Type, sel types.Selection) int32 {
	at := c.addNode(syntax.Node{Kind: syntax.NodeIdent, Span: c.span(node), Name: c.tree.Names.Intern("fieldOffset")})
	c.madeNames[at] = wroteFunc{fn: -1, of: of, sel: sel}
	return c.addNode(syntax.Node{Kind: syntax.NodeCall, Span: c.span(node), A: at, B: c.addList([]int32{})})
}

// measuredField checks a call that offsetOf wrote.
func (c *checker) measuredField(node int32, callee int32, g wroteFunc) operand {
	c.info.Calls[node] = Call{Kind: CallBuiltin, Builtin: BuiltinFieldOffset}
	c.info.TypeOf[callee] = g.of
	c.info.Selections = append(c.info.Selections, g.sel)
	c.info.Sel[node] = int32(len(c.info.Selections) - 1)
	return operand{mode: modeValue, typ: types.Uintptr}
}

// ---- What a program writes

// throughCursor checks a selector whose operand has been read as x, which is a cursor. The
// selector is written again: as a call, for a link, and otherwise as a selector of the value
// that the cursor is at.
func (c *checker) throughCursor(node int32, x operand, was readFor) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	graph, of, _ := c.cursorOf(x.typ)
	name := c.tree.Name(n.B)
	if x.mode == modeVar && x.root != 0 {
		// Also where the program is about to assign to what it selects.
		c.info.Objects[x.root].Used = true
	}
	if sel := T.LookupFrom(of, name, c.at); sel.Kind == types.FieldSel && !c.hidden(name, sel.Pkg) && c.liesWithin(of, sel.Path) {
		if kind, to := c.linkOf(sel.Type); kind != noLink {
			steps := []types.Type{to}
			if kind == linkLinks {
				// The list lies in the Log of the Refs, and what they lead to in another.
				steps = append(steps, T.TypeArgs(sel.Type)[0])
			}
			for _, step := range steps {
				if logs := c.info.logsOf(graph, step); len(logs) != 1 || c.maySplit(graph, step) {
					c.linkNowhere(node, graph, of, step, sel)
					return invalid()
				}
			}
			return c.rewritten(node, c.callOf(node, linkFuncs[kind], []types.Type{graph, of, to}, c.asCursor(n.A, x), c.offsetOf(n.B, of, sel)), was)
		}
	}
	n.A = c.addNode(c.lentElement(n.A, x))
	return c.rewritten(node, n, was)
}

// liesWithin reports whether a field lies in a value of a type itself, and not in what a pointer
// there leads to.
func (c *checker) liesWithin(t types.Type, path []int32) bool {
	T := &c.info.Types
	for _, at := range path {
		if T.Under(t) != types.KindStruct || int(at) >= T.NumFields(t) {
			return false
		}
		t = T.Field(t, int(at)).Type
	}
	return true
}

// maySplit reports whether another field of a graph may be a Log of the type of as well, for
// some type arguments of the function that is checked: `Log[Edge[K]]` beside `Log[Edge[V]]`.
func (c *checker) maySplit(graph types.Type, of types.Type) bool {
	return c.info.Types.Mentions(graph) && len(c.maybeLogs(graph, of)) > 0
}

// maybeLogs returns the fields of a graph, beside its one Log of the type of, that are such a
// Log as well for some type arguments: a Log of another type, or a field whose type is a type
// parameter. It returns none for a graph that has no Log of the type.
func (c *checker) maybeLogs(graph types.Type, of types.Type) []int {
	T := &c.info.Types
	sure, maybe := c.info.logsOf(graph, of), []int{}
	if len(sure) == 0 {
		return maybe
	}
	log := T.Field(graph, sure[0]).Type
	for i := 0; i < T.NumFields(graph); i++ {
		t := T.Field(graph, i).Type
		if _, ok := c.info.ofArena(t, "Log"); t != log && (ok || T.IsParam(t)) && c.mayBeOne(t, log) {
			maybe = append(maybe, i)
		}
	}
	return maybe
}

// mayBeOne reports whether two types may be one, for some type arguments of the type parameters
// that they mention.
func (c *checker) mayBeOne(a types.Type, b types.Type) bool {
	return c.madeOne(a, b, &paramsSaid{}, 0)
}

// A paramsSaid holds what each type parameter stands for, in the order in which it was found, and
// counts the pairs of types that were asked for.
type paramsSaid struct {
	params, as []types.Type
	asked      int
}

// tried returns a list of its own that says the same, for a question whose answer is one of
// several.
func (s *paramsSaid) tried() *paramsSaid {
	return &paramsSaid{params: types.CopyOf(s.params), as: types.CopyOf(s.as), asked: s.asked}
}

// of returns what a type stands for: the type itself, for all but a type parameter of the list.
func (s *paramsSaid) of(t types.Type) types.Type {
	for i := 0; i < len(s.params); i++ {
		if s.params[i] == t {
			t, i = s.as[i], -1
		}
	}
	return t
}

// partOf reports whether a type parameter is a part of a type, once what the list says is put in
// the place of each other one.
func (c *checker) partOf(param types.Type, t types.Type, said *paramsSaid) bool {
	parts := []types.Type{param}
	for i := 0; i < len(said.params); i++ {
		known := false
		for _, part := range parts {
			known = known || part == said.params[i]
		}
		if !known && c.mentionsAny(said.as[i], parts) {
			parts = append(parts, said.params[i])
			i = -1
		}
	}
	return c.mentionsAny(t, parts)
}

// madeOne reports whether two types may be one, where said holds the type parameters that stand
// for a type already, and adds what each other one has to stand for. It answers true where it
// does not know.
func (c *checker) madeOne(a types.Type, b types.Type, said *paramsSaid, depth int) bool {
	T := &c.info.Types
	a, b = said.of(a), said.of(b)
	said.asked++
	if a == b || depth > 32 || said.asked > 2000 {
		return true
	}
	if !T.IsParam(a) {
		a, b = b, a
	}
	if T.IsParam(a) {
		// No type is a part of its own type arguments: `K` is never `Node[K]`.
		if c.partOf(a, b, said) || !c.admitsAlso(a, b, said, depth) {
			return false
		}
		said.params, said.as = append(said.params, a), append(said.as, b)
		return true
	}
	if !T.Mentions(a) && !T.Mentions(b) || T.Kind(a) != T.Kind(b) {
		return false
	}
	switch T.Kind(a) {
	case types.KindNamed:
		if T.Origin(a) == types.Invalid || T.Origin(a) != T.Origin(b) {
			return false
		}
		of := T.TypeArgs(b)
		for i, t := range T.TypeArgs(a) {
			if !c.madeOne(t, of[i], said, depth+1) {
				return false
			}
		}
		return true
	case types.KindChan:
		return T.ChanDir(a) == T.ChanDir(b) && c.madeOne(T.Elem(a), T.Elem(b), said, depth+1)
	case types.KindOptional, types.KindSlice, types.KindPointer, types.KindShared:
		return c.madeOne(T.Elem(a), T.Elem(b), said, depth+1)
	case types.KindArray:
		return T.Len(a) == T.Len(b) && c.madeOne(T.Elem(a), T.Elem(b), said, depth+1)
	case types.KindMap:
		return c.madeOne(T.Key(a), T.Key(b), said, depth+1) && c.madeOne(T.Elem(a), T.Elem(b), said, depth+1)
	case types.KindStruct:
		if T.NumFields(a) != T.NumFields(b) {
			return false
		}
		for i := 0; i < T.NumFields(a); i++ {
			if f, g := T.Field(a, i), T.Field(b, i); f.Name != g.Name || !c.madeOne(f.Type, g.Type, said, depth+1) {
				return false
			}
		}
	}
	return true
}

// admitsAlso reports whether the constraint of a type parameter may admit a type, which may
// mention type parameters itself: for some type arguments, and not for all of them.
func (c *checker) admitsAlso(param types.Type, t types.Type, said *paramsSaid, depth int) bool {
	T := &c.info.Types
	asked := T.ParamConstraint(param)
	if asked == types.Invalid {
		return true
	}
	if T.IsParam(t) {
		return c.admitOne(asked, T.ParamConstraint(t), said, depth)
	}
	if !T.Mentions(t) && !T.Mentions(asked) {
		return T.Satisfies(t, asked).Kind == types.Met
	}
	if c.neverHas(t, T.ConstraintFlags(asked), map[types.Type]bool{}) {
		return false
	}
	terms := T.Terms(asked)
	for _, term := range terms {
		if c.termsMeet(term, types.Term{Type: t}, said, depth) {
			return true
		}
	}
	if len(terms) > 0 {
		return false
	}
	// A type has a method for all type arguments or for none; what the method takes and returns
	// may be what the constraint asks for with some of them.
	u := T.Satisfies(t, asked)
	return u.Kind != types.UnmetMethod || u.Flaw.Kind != types.MethodMissing && u.Flaw.Kind != types.MethodOfOtherPackage
}

// admitOne reports whether two constraints may admit one type both.
func (c *checker) admitOne(a types.Type, b types.Type, said *paramsSaid, depth int) bool {
	T := &c.info.Types
	if a == types.Invalid || b == types.Invalid {
		return true
	}
	flags := T.ConstraintFlags(a) | T.ConstraintFlags(b)
	of, others := T.Terms(a), T.Terms(b)
	if len(of) == 0 {
		of, others = others, of
	}
	for _, term := range of {
		if c.neverHas(term.Type, flags, map[types.Type]bool{}) {
			continue
		}
		if len(others) == 0 {
			return true
		}
		for _, other := range others {
			if c.termsMeet(term, other, said, depth) {
				return true
			}
		}
	}
	return len(of) == 0
}

// termsMeet reports whether two terms may admit one type both.
func (c *checker) termsMeet(a types.Term, b types.Term, said *paramsSaid, depth int) bool {
	T := &c.info.Types
	if a.Tilde || b.Tilde {
		a.Type, b.Type = T.Underlying(a.Type), T.Underlying(b.Type)
	}
	trial := said.tried()
	one := c.madeOne(a.Type, b.Type, trial, depth+1)
	said.asked = trial.asked
	return one
}

// neverHas reports whether a type lacks one of the properties that the flags of a constraint ask
// for whatever its type arguments are: a slice is never `comparable`, and a struct that has one
// is not either. seen holds the types that are being looked into.
func (c *checker) neverHas(t types.Type, flags uint8, seen map[types.Type]bool) bool {
	T := &c.info.Types
	comparable, copyable := flags&types.ConsComparable != 0, flags&types.ConsCopyable != 0
	cloneable := flags&types.ConsCloneable != 0
	if !comparable && !copyable && !cloneable || seen[t] {
		return false
	}
	seen[t] = true
	if !T.Mentions(t) {
		return comparable && !T.Comparable(t) || copyable && !T.IsCopy(t) || cloneable && !T.Clones(t)
	}
	switch T.Under(t) {
	case types.KindSlice, types.KindPointer:
		return comparable || copyable || c.neverHas(T.Elem(T.Underlying(t)), types.ConsCloneable, seen)
	case types.KindMap, types.KindShared:
		return comparable || copyable
	case types.KindArray, types.KindOptional:
		return c.neverHas(T.Elem(T.Underlying(t)), flags, seen)
	case types.KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			if c.neverHas(T.Field(t, i).Type, flags, seen) {
				return true
			}
		}
	}
	return false
}

// atCursor checks `*n` for a cursor that has been read as x: the value itself, whose fields are
// what they are declared to be.
func (c *checker) atCursor(node int32, x operand, was readFor) operand {
	n := c.tree.Node(node)
	lent := c.lentElement(n.A, x)
	lent.Span = n.Span
	return c.rewritten(node, lent, was)
}

// lentAsElement gives a function that reads a T the value of a cursor over T, where the program
// wrote the cursor: argument i of a call, which has been read as x.
func (c *checker) lentAsElement(call int32, i int, x *operand, mode types.Mode, t types.Type) {
	_, of, ok := c.cursorOf(x.typ)
	if !ok || x.mode == modeInvalid || x.amp || mode != types.ModeDefault || of != t || c.inArena() {
		return
	}
	list := c.tree.Node(call).B
	arg := c.tree.ListAt(list, i)
	at := c.addNode(c.lentElement(arg, *x))
	c.tree.Lists[int(list)+1+i] = at
	*x = c.expr(at)
}

// cursorsCompared checks `n == m` for two cursors, which have been read as x and y, or for what
// may be one: it is written again as a call. Two cursors are equal when they are the same place
// of the same graph.
func (c *checker) cursorsCompared(node int32, x operand, y operand) (operand, bool) {
	if x.mode == modeInvalid || y.mode == modeInvalid {
		return invalid(), false
	}
	name, one, ok := c.cursorsMeet(x.typ, y.typ)
	if !ok {
		return invalid(), false
	}
	graph, of, _ := c.cursorOf(one)
	n := c.tree.Node(node)
	call := c.callOf(node, name, []types.Type{graph, of}, c.asCursor(n.A, x), c.asCursor(n.B, y))
	if n.Op == syntax.NotEqual {
		call = syntax.Node{Kind: syntax.NodeUnary, Op: syntax.Not, Span: n.Span, A: c.addNode(call)}
	}
	return c.rewritten(node, call, c.readFor()), true
}

// cursorsMeet reports whether `==` compares the values of two types as cursors: both are one type
// of cursor, or either may be missing. It returns the function that compares them, and the type.
func (c *checker) cursorsMeet(x types.Type, y types.Type) (string, types.Type, bool) {
	T := &c.info.Types
	name, one := "same", types.Invalid
	if c.inArena() {
		return "", types.Invalid, false
	}
	for _, t := range []types.Type{x, y} {
		if T.Kind(t) == types.KindOptional {
			name, t = "sameMaybe", T.Elem(t)
		}
		if _, _, ok := c.cursorOf(t); !ok || one != types.Invalid && t != one {
			return "", types.Invalid, false
		}
		one = t
	}
	if name != "same" && c.cursorUnder(one) != one {
		return "", types.Invalid, false
	}
	return name, one, true
}

// A `switch` over cursors compares its value with each `case` as `==` does. Since that is a call,
// the switch is written again as one without a value: the value is given to a variable, whose name
// no program can write, and each case is the comparison.

// switchHeld writes the declaration of the variable for the value of a `switch`, which was read
// as tag at the node value. The scope of the switch is open.
func (c *checker) switchHeld(node int32, value int32, tag operand) {
	ident := c.switchValue(value)
	held := syntax.Node{Kind: syntax.NodeAssign, Op: syntax.Define, Span: c.span(value), A: c.addList([]int32{ident}), B: c.addList([]int32{c.already(value, tag)})}
	at := c.addNode(held)
	c.shortDecl(at)
	obj := c.info.Ref[ident]
	c.info.Objects[obj].Used = true // also where there is no case
	c.info.Objects[obj].Name = ""   // a message names no variable that the program has not
	c.tree.Nodes[node].B, c.tree.Nodes[node].D = 0, at
}

// switchValue writes the name of the variable that holds the value of a `switch`: a keyword.
func (c *checker) switchValue(value int32) int32 {
	return c.addNode(syntax.Node{Kind: syntax.NodeIdent, Span: c.span(value), Name: c.tree.Names.Intern("switch")})
}

// caseHeld writes the comparison in the place of a `case`, which was read as x at the node with
// the index i of the list, and which can be compared with the value of the switch.
func (c *checker) caseHeld(list int32, i int, value int32, x operand) {
	v := c.tree.ListAt(list, i)
	at := c.addNode(syntax.Node{Kind: syntax.NodeBinary, Op: syntax.Equal, Span: c.span(v), A: c.switchValue(value), B: c.already(v, x)})
	c.tree.Lists[int(list)+1+i] = at
	c.expr(at)
}

// ---- Graphs

// graphKnown holds the call of a function of package `arena` that makes a cursor, or its use as
// a value, to the graph: that has one field which is a Log of the type of the Ref, and where a
// cursor is made of the graph itself, one that can be named here. at is where the graph is
// written, or the function.
func (c *checker) graphKnown(at int32, fi int32, called bool) bool {
	f := c.info.Funcs[fi]
	if f.Of == 0 || c.inArena() {
		return true
	}
	made := f.Of-1 == c.arenaFunc("CursorOf")
	if !made && f.Of-1 != c.arenaFunc("Follow") {
		return true
	}
	T := &c.info.Types
	graph, of := f.TArgs[0], f.TArgs[len(f.TArgs)-1]
	logs := c.info.logsOf(graph, of)
	if len(logs) != 1 || c.maySplit(graph, of) {
		c.noGraph(at, graph, of, called && made)
		return false
	}
	field := T.Field(graph, logs[0])
	if !made || !c.hidden(field.Name, field.Pkg) {
		return true
	}
	path, given := c.info.Packages[field.Pkg].Path, c.typeName(graph)
	help := "`" + path + "` exports no function that returns one: it is written there, " + c.proposedGiver(graph, of, logs[0])
	if by := c.cursorGiver(graph, f.Results); by != "" {
		help = "`" + path + "` has " + by + ", which returns one"
	}
	d := diag.Diagnostic{
		Code:    diag.NoLogInGraph,
		Message: "a cursor of `" + given + "` is made by `" + path + "` only: the field that has the " + c.logName(of) + " is not exported",
		Primary: diag.Label{Span: c.span(at), Text: "`" + field.Name + "` of this value can be used inside `" + path + "` only"},
		Notes:   []string{"whoever has a cursor can read all that its links lead to, so a cursor is made where the field of the Log can be named"},
		Help:    []string{help},
	}
	c.report(d)
	return false
}

// proposedGiver shows the head of a method that returns a cursor of a graph, at the type of, as
// the package that declares the graph writes it: for every instance of a type that has type
// parameters, unless another field is such a Log too in some of them. at is the field that has
// the Log.
func (c *checker) proposedGiver(graph types.Type, of types.Type, at int) string {
	T := &c.info.Types
	on := graph
	if o := T.Origin(graph); o != types.Invalid {
		on, of = o, T.TypeArgs(T.Field(o, at).Type)[0]
	}
	if c.maySplit(on, of) {
		return "for a graph whose type arguments are known, since " + c.a(on) + " may have more than one " + c.logName(of)
	}
	T.View(T.Package(on))
	recv, to := c.typeName(on), c.typeName(of)
	T.View(c.at)
	return "as in `func (g " + recv + ") Place(r arena.Ref[" + to + "]) arena.Cursor[" + recv + ", " + to + "] from g`"
}

// cursorGiver returns what a message says of an exported function, or method, of the package of a
// graph that returns a cursor of the type that results is of, or may return one, or "".
func (c *checker) cursorGiver(graph types.Type, results []int32) string {
	T := &c.info.Types
	if len(results) != 1 {
		return ""
	}
	want := c.info.Objects[results[0]].Type
	for _, f := range c.info.Funcs {
		if f.Pkg != T.Package(graph) || f.Of != 0 || f.Object == 0 || !types.Exported(f.Name) || len(f.Results) != 1 {
			continue
		}
		gives := c.info.Objects[f.Results[0]].Type
		if T.Kind(gives) == types.KindOptional {
			gives = T.Elem(gives)
		}
		if _, _, ok := c.cursorOf(gives); !ok || !c.mayBeOne(c.cursorUnder(gives), want) {
			continue
		}
		if f.Recv == 0 {
			return "the function `" + f.Name + "`"
		}
		if recv := c.info.Objects[f.Recv].Type; types.Exported(T.Name(recv)) {
			return "the method `" + f.Name + "` of `" + c.typeName(recv) + "`"
		}
	}
	return ""
}

// logName writes the type of a Log, as a message shows it: `arena.Log[Node]`.
func (c *checker) logName(of types.Type) string {
	return "`arena.Log[" + c.typeName(of) + "]`"
}

// noGraph reports a cursor that is to be made in a value that is no graph for it. of is what the
// cursor is to be at, and at the graph where given is set, and else the function.
func (c *checker) noGraph(at int32, graph types.Type, of types.Type, given bool) {
	T := &c.info.Types
	name, text := c.typeName(graph), c.text(at)
	if !given {
		text = "the graph"
	}
	d := diag.Diagnostic{
		Code:    diag.NoLogInGraph,
		Message: "a cursor needs a graph, a struct that has Logs as fields, and " + pick(given, "`"+text+"` is ", "this one is ") + c.a(graph),
		Primary: diag.Label{Span: c.span(at), Text: "`" + name + "` is no struct"},
		Notes:   []string{"a cursor borrows the graph, and follows a link in the one field of the graph that is an `arena.Log` of the type that the link leads to"},
	}
	inside := types.Invalid
	if T.Points(graph) {
		inside = T.Elem(T.Underlying(graph))
	}
	_, isLog := c.info.ofArena(graph, "Log")
	switch {
	case T.IsParam(graph):
		d.Message = "a cursor needs a graph whose fields are known, and `" + name + "` is a type parameter"
		d.Primary.Text = "any type may stand for `" + name + "` here"
		d.Notes = append(d.Notes, "a function with type parameters is checked once, for all of its type arguments, so the field has to be known where it is written")
		d.Help = []string{"write the function for the type of the graph, or let it take the Log alone, as in `nodes " + "arena.Log[" + c.typeName(of) + "]`"}
	case inside != types.Invalid && len(c.info.logsOf(inside, of)) == 1:
		d.Primary.Text = "this " + pick(T.IsShared(graph), "is shared", "is a pointer") + ", and the graph is what it leads to"
		if given {
			d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: "*" + c.tree.Text(at), Text: "lend the graph itself"}}
		}
	case isLog:
		d.Primary.Text = "this is a Log alone"
		d.Help = []string{"declare the graph, as in `type Graph struct { nodes " + name + " }`, and lend that"}
		if given {
			d.Help = append(d.Help, "or read the value without a cursor: `"+text+".Get(r)` lends it")
		}
	case T.IsView(graph):
		d.Primary.Text = "`" + name + "` is a view, which only borrows what its fields show"
		d.Help = []string{"lend the struct that has the Log itself"}
	case T.Under(graph) == types.KindStruct:
		c.noLog(&d, graph, of)
	}
	c.report(d)
}

// noLog makes a message say why a struct is no graph for a cursor at a value of type of: it has
// no Log of that type, or several.
func (c *checker) noLog(d *diag.Diagnostic, graph types.Type, of types.Type) {
	T := &c.info.Types
	name, log := c.typeName(graph), c.logName(of)
	logs, others, nested := c.info.logsOf(graph, of), []string{}, ""
	sure, maybe := len(logs), c.maybeLogs(graph, of)
	for i := 0; i < T.NumFields(graph); i++ {
		f := T.Field(graph, i)
		if held, ok := c.info.ofArena(f.Type, "Log"); ok && held[0] != of {
			others = append(others, "`"+c.typeName(held[0])+"`")
		} else if T.Under(f.Type) == types.KindStruct && len(c.info.logsOf(f.Type, of)) == 1 && !c.hidden(f.Name, f.Pkg) {
			nested = f.Name
		}
	}
	for _, i := range maybe {
		logs = append(logs, i)
	}
	if len(logs) > 1 {
		names := []string{}
		for k, i := range logs {
			names = append(names, "`"+T.Field(graph, i).Name+"`")
			if decl := c.fieldDecl(graph, types.Selection{Path: []int32{int32(i)}}, T.Field(graph, i).Name); decl != 0 {
				d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: "`" + T.Field(graph, i).Name + "` is " + pick(k < sure, "one", "one for some type arguments")})
			}
		}
		d.Message = "`" + name + "` has " + strconv.Itoa(len(logs)) + " fields that are an " + log + ", so a cursor cannot tell which one a Ref is of"
		d.Primary.Text = list(names) + " may each have the value"
		_, refs := c.info.ofArena(of, "Ref")
		if len(maybe) > 0 {
			d.Message = "`" + name + "` may have more than one " + log + ", so a cursor cannot tell which one a Ref is of"
			d.Notes = append(d.Notes, "which of the fields is meant depends on the type arguments, and a function with type parameters is checked once, for all of them")
		}
		switch {
		case refs:
			d.Help = []string{"keep all of these Refs in one Log: a Span says which part of it is meant"}
		case len(maybe) > 0:
			d.Help = []string{"write the function for a graph whose type arguments are known, or let it take the Log itself, as in `nodes " + strings.Trim(log, "`") + "`"}
		case T.Mentions(of):
			d.Help = []string{"give the values of one of them a type of their own: a Ref then says by its type which Log it is of"}
		default:
			d.Help = []string{"give the values of one of them a type of their own, as in `type Other " + c.typeName(of) + "`: a Ref then says by its type which Log it is of"}
		}
		return
	}
	d.Message = "`" + name + "` has no field that is an " + log + ", so it has no value that such a cursor could be at"
	d.Primary.Text = "no Log of `" + c.typeName(of) + "` in this graph"
	if len(others) > 0 {
		d.Notes = append(d.Notes, "the Logs of `"+name+"` have values of "+pick(len(others) == 1, "the type ", "the types ")+list(others))
	}
	if nested != "" {
		d.Help = []string{"the field `" + nested + "` has such a Log: a cursor can be made of that field, and follows links inside it"}
	}
}

// linkNowhere reports a link that is read through a cursor and that leads to no value of the
// graph: the field sel of a value of type of, which leads to one of type to.
func (c *checker) linkNowhere(node int32, graph types.Type, of types.Type, to types.Type, sel types.Selection) {
	T := &c.info.Types
	n := c.tree.Node(node)
	name, text := c.tree.Name(n.B), c.text(n.A)
	d := diag.Diagnostic{
		Code:  diag.NoLogInGraph,
		Notes: []string{"a field that is a link is read through a cursor as the cursor of what it leads to: the link is followed in the one field of the graph that is an `arena.Log` of that type"},
	}
	if T.IsParam(graph) {
		d.Message = "the link `" + name + "` cannot be followed here: the graph is of the type parameter `" + c.typeName(graph) + "`, whose fields are not known"
		d.Help = []string{"write the function for the type of the graph"}
	} else {
		c.noLog(&d, graph, to)
		d.Message = "the link `" + name + "` cannot be followed: " + strings.Split(d.Message, ", so ")[0]
	}
	if kind, _ := c.linkOf(sel.Type); kind == linkLinks {
		d.Notes[0] = "a Span of Refs is read through a cursor as the list of what they lead to: the Refs lie in the one field of the graph that is an `arena.Log` of such Refs, and the values in the one that is a Log of their type"
	}
	d.Primary = diag.Label{Span: c.span(n.B), Text: "`" + name + "` is " + c.a(sel.Type)}
	if decl := c.fieldDecl(of, sel, name); decl != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: "`" + name + "` is declared here"})
	}
	d.Help = append(d.Help, "`(*"+text+")."+name+"` reads the "+pick(strings.HasPrefix(c.typeName(sel.Type), "arena.Span"), "Span", "Ref")+" itself, which the Log that it is of can be asked with")
	c.report(d)
}

// ---- What a cursor is not used for

// cursorRead returns the cursor whose value a call lends that the checker wrote, or 0 for every
// other call.
func (c *checker) cursorRead(call int32) int32 {
	n := c.tree.Node(call)
	if n.Kind != syntax.NodeCall || len(c.madeNames) == 0 {
		return 0
	}
	if made, ok := c.madeNames[n.A]; !ok || made.fn < 0 {
		return 0
	}
	return c.tree.ListAt(n.B, 0)
}

// wholeRead returns the cursor whose value an expression reads as a whole, or 0 for every other
// expression.
func (c *checker) wholeRead(node int32) int32 {
	cursor := c.cursorRead(node)
	if cursor == 0 || c.madeNames[c.tree.Node(node).A].fn != c.arenaFunc("element") {
		return 0
	}
	if _, of, ok := c.cursorOf(c.info.TypeOf[c.strip(cursor)]); !ok || c.info.TypeOf[node] != of {
		return 0
	}
	return cursor
}

// throughWritten reports a write through a cursor, which node stands for. action says what was
// to be done.
func (c *checker) throughWritten(node int32, cursor int32, action string) {
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but a cursor only reads the graph",
		Primary: diag.Label{Span: c.span(node), Text: "this would change the value that `" + c.text(cursor) + "` is at"},
		Notes:   []string{"a cursor borrows the whole graph for reading, and other cursors may be at the same value"},
		Help:    c.cursorWrites(c.info.TypeOf[c.strip(cursor)], c.text(cursor)),
	}
	c.report(d)
}

// cursorWrites says how the value that a cursor is at is changed. text is how the program
// writes the cursor.
func (c *checker) cursorWrites(t types.Type, text string) []string {
	graph, of, ok := c.cursorOf(t)
	if !ok {
		return []string{}
	}
	T := &c.info.Types
	keep := "keep the Ref of the value, `r := " + c.arenaName() + ".RefOf(" + text + ")`, "
	logs := c.info.logsOf(graph, of)
	if len(logs) != 1 {
		return []string{keep + "and change the value through its Log once no cursor is in use"}
	}
	log := T.Field(graph, logs[0])
	if c.hidden(log.Name, log.Pkg) {
		return []string{keep + "and give it to a function of `" + c.info.Packages[log.Pkg].Path + "` that changes the value: the Log that has it, `" + log.Name + "`, can be used inside that package only"}
	}
	g := c.freeName("g", "graph", "whole")
	return []string{keep + "and change the value through its Log once no cursor is in use: `" + g + "." + log.Name + ".At(r)` lends it for writing, where `" + g + "` is the `" + c.typeName(graph) + "`"}
}

// arenaName returns the name that a message gives package `arena`.
func (c *checker) arenaName() string {
	for i, p := range c.info.Packages {
		if p.Held && p.Path == "arena" {
			return c.info.Types.Packages()[i]
		}
	}
	return "arena"
}

// cursorWanted adds, to the message on a cursor where another type is asked for, what the
// program can write: the Ref, where one is stored, and the value, or a copy of it.
func (c *checker) cursorWanted(d *diag.Diagnostic, node int32, target types.Type) bool {
	T := &c.info.Types
	found := c.info.TypeOf[c.strip(node)]
	_, of, ok := c.cursorOf(found)
	if !ok && c.listForSpan(d, node, found, target) {
		return true
	}
	if !ok {
		return T.Kind(found) == types.KindOptional && c.cursorForRef(d, operand{mode: modeValue, typ: found, node: node}, target)
	}
	want := target
	if T.Kind(want) == types.KindOptional {
		want = T.Elem(want)
	}
	if to, ref := c.info.ofArena(want, "Ref"); ref {
		if to[0] != of {
			return false
		}
		d.Notes = []string{"a cursor is a view, which borrows the graph; what a graph, a map or a slice keeps of a place in it is the Ref"}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.arenaName() + ".RefOf(" + c.tree.Text(node) + ")", Text: "take the Ref of the value"}}
		return true
	}
	if want != of {
		return false
	}
	switch {
	case c.placeWanted && c.returning != 0 && !c.info.LendsToWrite(c.info.Funcs[c.returnsFrom()], c.nth):
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "*" + c.enclose(node), Text: "lend the value that the cursor is at"}}
	case c.placeWanted:
		d.Notes = []string{"a cursor only reads the graph, and other cursors may be at the same value"}
		d.Help = c.cursorWrites(found, c.text(node))
	case T.IsCopy(of):
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "*" + c.enclose(node), Text: "copy the value that the cursor is at"}}
	case c.cloneable(of) && c.uncloneable(of, map[types.Type]bool{}) == "":
		d.Notes = []string{"the value stays in the graph, which a cursor only reads"}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: "clone(*" + c.enclose(node) + ")", Text: "make a copy of the value", Choice: true}}
	default:
		d.Notes = []string{"the value stays in the graph, which a cursor only reads"}
	}
	return true
}

// cursorForRef completes the message on an argument, or on a value that is stored, which is a
// cursor, or may be one, where a Ref is asked for. It reports whether it is that.
func (c *checker) cursorForRef(d *diag.Diagnostic, x operand, target types.Type) bool {
	T := &c.info.Types
	if x.mode == modeInvalid || x.typ == types.Invalid {
		return false
	}
	want, typ, maybe := target, x.typ, false
	if T.Kind(want) == types.KindOptional {
		want = T.Elem(want)
	}
	if T.Kind(typ) == types.KindOptional {
		typ, maybe = T.Elem(typ), true
	}
	_, of, ok := c.cursorOf(typ)
	if to, ref := c.info.ofArena(want, "Ref"); !ok || !ref || to[0] != of && !T.IsParam(to[0]) {
		return false
	}
	d.Primary = diag.Label{Span: c.span(x.node), Text: "this is " + c.a(x.typ) + ", and a Ref is asked for"}
	d.Notes = []string{"a link that is read through a cursor is a cursor already, of what the link leads to"}
	d.Help, d.Fixes = []string{}, []diag.Fix{}
	if !maybe {
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.arenaName() + ".RefOf(" + c.tree.Text(x.node) + ")", Text: "take the Ref of the value"}}
		return true
	}
	if cursor := c.cursorRead(c.strip(x.node)); cursor != 0 {
		d.Help = []string{"the Ref itself is read from the value: `" + c.asValueRead(x.node, cursor) + "`, which may be none too"}
		if target != want && target != types.Invalid {
			d.Help = []string{}
			d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.asValueRead(x.node, cursor), Text: "read the Ref itself, from the value"}}
		}
	}
	return true
}

// asValueRead writes a link that is read through a cursor as the field of the value itself:
// `(*n).parent` for `n.parent`.
func (c *checker) asValueRead(link int32, cursor int32) string {
	return "(*" + c.enclose(cursor) + ")" + c.tree.Text(link)[len(c.tree.Text(cursor)):]
}

// cursorBeside adds, to the message on a comparison of a cursor, or of what may be one, with a
// Ref, that Refs are compared.
func (c *checker) cursorBeside(d *diag.Diagnostic, x operand, y operand) {
	T := &c.info.Types
	at, other, maybe := x.typ, y.typ, false
	if at == types.Invalid || other == types.Invalid {
		return
	}
	if T.Kind(at) == types.KindOptional {
		at, maybe = T.Elem(at), true
	}
	if T.Kind(other) == types.KindOptional {
		other = T.Elem(other)
	}
	_, of, ok := c.cursorOf(at)
	if to, ref := c.info.ofArena(other, "Ref"); !ok || !ref || to[0] != of {
		return
	}
	d.Notes = []string{"a cursor is a place in a graph, and a Ref is what the graph keeps of it"}
	if !maybe {
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.arenaName() + ".RefOf(" + c.tree.Text(x.node) + ")", Text: "compare the Refs"}}
		return
	}
	if n := c.tree.Node(c.strip(x.node)); n.Kind == syntax.NodeCall && c.cursorRead(c.strip(x.node)) != 0 {
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.asValueRead(c.strip(x.node), c.cursorRead(c.strip(x.node))), Text: "compare the Refs: the value itself has the Ref"}}
	}
}

// withoutMade takes out of a message what it shows of a function that only the checker calls: no
// program has written its name.
func (c *checker) withoutMade(d *diag.Diagnostic) {
	if len(c.madeNames) == 0 || len(d.Related) == 0 {
		return
	}
	kept := []diag.Label{}
	for _, label := range d.Related {
		if !c.madeShown(label.Span) {
			kept = append(kept, label)
		}
	}
	d.Related = kept
}

// madeShown reports whether a part of the source lies in a function that only the checker calls.
func (c *checker) madeShown(at source.Span) bool {
	for _, name := range [...]string{"element", "link", "linkMaybe", "items", "links", "same", "sameMaybe"} {
		if fi := c.arenaFunc(name); fi >= 0 {
			if in := c.span(c.info.Funcs[fi].Decl); in.Start <= at.Start && at.End <= in.End {
				return true
			}
		}
	}
	return false
}
