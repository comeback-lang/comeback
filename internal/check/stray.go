package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file warns of an address that is kept longer than what it leads to: one that is taken of a
// value which no variable holds, as in `p := (c.NewText(name) or { return }).Ptr()`. The value is gone
// when the statement ends, and `p` leads nowhere from then on. As an argument of a call in that
// statement the same address is right.
//
// It is a warning and no error, since what a raw pointer leads to is answered for by an `unsafe` block.
// It is given only where the program says all that there is to know: the address is taken of the value
// itself, of a part of it or of what it owns, or it is an address that the value holds and that its
// cleanup method sees to. What a function of C returns is never followed.

// stray looks through a program that was accepted for addresses that are kept too long. Packages that
// come with cb are left out.
func (c *checker) stray() []diag.Diagnostic {
	s := strayFinds{own: map[int32]ownAddress{}, diags: []diag.Diagnostic{}}
	held := map[int32]bool{} // `if p := f() { ... }`: what `f` returned lives until the block is left, and `p` with it
	for i := 1; i < len(c.tree.Nodes); i++ {
		if n := c.tree.Nodes[i]; n.Kind == syntax.NodeIf {
			held[n.B] = true
		}
	}
	for i := 1; i < len(c.tree.Nodes); i++ {
		n := c.tree.Nodes[i]
		kept, does := []int32{}, ""
		switch n.Kind {
		case syntax.NodeAssign:
			if n.Op != syntax.Assign && n.Op != syntax.Define || held[int32(i)] {
				continue
			}
			kept, does = c.keptIn(n.A, n.B), "is stored here"
		case syntax.NodeVarSpec:
			if n.C == 0 {
				continue
			}
			kept, does = c.keptIn(n.A, n.C), "is stored here"
		case syntax.NodeReturn:
			for at := 0; n.A != 0 && at < c.tree.ListLen(n.A); at++ {
				kept = append(kept, c.tree.ListAt(n.A, at))
			}
			does = "is returned here"
		case syntax.NodeSend:
			kept, does = []int32{n.B}, "is sent here"
		case syntax.NodeDefer, syntax.NodeGo, syntax.NodeGoValue:
			call := c.tree.Node(c.strip(n.A))
			if call.Kind != syntax.NodeCall || c.tree.Node(c.strip(call.A)).Kind == syntax.NodeFuncLit && call.B == 0 {
				continue
			}
			for at := 0; at < c.tree.ListLen(call.B); at++ {
				kept = append(kept, c.tree.ListAt(call.B, at))
			}
			does = "the goroutine is given"
			if n.Kind == syntax.NodeDefer {
				does = "the deferred call is given"
			}
		}
		if len(kept) == 0 || c.writtenByCb(int32(i)) {
			continue
		}
		for _, value := range kept {
			c.strayIn(&s, value, does)
		}
	}
	return s.diags
}

// strayFinds is what stray has found: own has the methods that were asked what they return.
type strayFinds struct {
	own   map[int32]ownAddress
	diags []diag.Diagnostic
}

// ownAddress says of a method whether it returns an address that is of no use without its receiver, and
// whether a cleanup method sees to that address.
type ownAddress struct {
	owns, cleaned bool
}

// writtenByCb reports whether a node stands in a package that comes with cb.
func (c *checker) writtenByCb(node int32) bool {
	pkg := c.filePkg[c.tree.File.Index(c.span(node).Start)]
	return pkg < 0 || c.info.Packages[pkg].Held || c.info.Packages[pkg].Builtin || c.info.Packages[pkg].Header != ""
}

// keptIn returns the values that a statement stores in the places of a list, those for `_` left out.
func (c *checker) keptIn(places int32, values int32) []int32 {
	kept := []int32{}
	for i := 0; i < c.tree.ListLen(values); i++ {
		if c.tree.ListLen(places) == c.tree.ListLen(values) {
			if place := c.tree.Node(c.tree.ListAt(places, i)); place.Kind == syntax.NodeIdent && c.tree.Name(c.tree.ListAt(places, i)) == "_" {
				continue
			}
		}
		kept = append(kept, c.tree.ListAt(values, i))
	}
	return kept
}

// strayIn follows a value that is kept to the addresses in it: through a literal, a conversion, an
// `or`, and the builtins that store what they are given.
func (c *checker) strayIn(s *strayFinds, node int32, does string) {
	node = c.strip(node)
	if node == 0 {
		return
	}
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeCompositeLit:
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			element := c.tree.ListAt(n.B, i)
			if at := c.tree.Node(element); at.Kind == syntax.NodeKeyValue {
				element = at.B
			}
			c.strayIn(s, element, does)
		}
		return
	case syntax.NodeOr:
		c.strayIn(s, n.A, does)
		if c.info.Aux[node] == int32(OrFallback) {
			block := c.tree.Node(n.C)
			last := c.tree.Node(c.tree.ListAt(block.A, c.tree.ListLen(block.A)-1))
			if last.Kind == syntax.NodeExprStmt {
				c.strayIn(s, last.A, does)
			}
			if last.Kind == syntax.NodeValues {
				for i := 0; i < c.tree.ListLen(last.A); i++ {
					c.strayIn(s, c.tree.ListAt(last.A, i), does)
				}
			}
		}
		return
	case syntax.NodeCall:
		first, stores := 0, false
		if call := c.info.Calls[node]; call.Kind == CallBuiltin {
			switch call.Builtin {
			case BuiltinAppend:
				first, stores = 1, true
			case BuiltinNew, BuiltinShared:
				stores = true
			case BuiltinSlice:
				c.strayIn(s, c.tree.ListAt(n.B, 0), does)
				return
			}
		}
		if stores {
			for i := first; i < c.tree.ListLen(n.B); i++ {
				c.strayIn(s, c.tree.ListAt(n.B, i), does)
			}
			return
		}
	}
	if !c.mayBeAddress(c.info.TypeOf[node]) {
		return
	}
	if from, cleaned := c.goesWith(s, node, 0); from != 0 {
		s.diags = append(s.diags, c.strayFound(node, from, does, cleaned))
	}
}

// mayBeAddress reports whether a value of a type is a raw pointer, or one that may be missing.
func (c *checker) mayBeAddress(t types.Type) bool {
	T := &c.info.Types
	if t == types.Invalid {
		return false
	}
	switch T.Under(t) {
	case types.KindOptional, types.KindResult:
		return T.IsRaw(T.Elem(T.Underlying(t)))
	}
	return T.IsRaw(t)
}

// goesWith returns the value that the address at a node leads into and is of no use without, or 0. With
// recv it is the receiver of that object which is looked for, and else a value that no variable holds.
// The second result says that the address is one that a cleanup method sees to.
func (c *checker) goesWith(s *strayFinds, node int32, recv int32) (int32, bool) {
	node = c.strip(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeSelector:
		// An address that a field holds leads anywhere, unless the cleanup method of the value sees to it.
		if c.info.Sel[node] == 0 || !c.seesTo(c.info.TypeOf[c.strip(n.A)], c.info.Selections[c.info.Sel[node]]) {
			return 0, false
		}
		from, _ := c.valueOf(s, n.A, recv)
		return from, true
	case syntax.NodeCall:
	default:
		return 0, false
	}
	switch call := c.info.Calls[node]; call.Kind {
	case CallConversion:
		return c.goesWith(s, c.tree.ListAt(n.B, 0), recv)
	case CallBuiltin:
		switch call.Builtin {
		case BuiltinAdd:
			return c.goesWith(s, c.tree.ListAt(n.B, 0), recv)
		case BuiltinAddr, BuiltinSliceData, BuiltinCellData:
			return c.valueOf(s, c.operandOf(c.tree.ListAt(n.B, 0)), recv)
		}
	case CallMethod:
		callee, method := c.tree.Node(c.strip(n.A)), call.Func
		if of := c.info.Funcs[method].Of; of != 0 {
			method = of - 1 // as it is written, with its type parameters
		}
		f := c.info.Funcs[method]
		if callee.Kind != syntax.NodeSelector || f.Recv == 0 || c.info.Objects[f.Recv].Mode == types.ModeSink {
			return 0, false
		}
		if gives := c.returnsOwn(s, method); gives.owns {
			from, cleaned := c.valueOf(s, callee.A, recv)
			return from, cleaned || gives.cleaned
		}
	}
	return 0, false
}

// seesTo reports whether the cleanup method of a type uses a field of the value, itself or in a method
// that it calls on it. What else the value holds may belong to another one.
func (c *checker) seesTo(t types.Type, field types.Selection) bool {
	found := c.info.Types.Lookup(t, types.Cleanup)
	if field.Kind != types.FieldSel || len(field.Path) != 1 || found.Kind != types.MethodSel || len(found.Path) != 0 {
		return false
	}
	asked, methods := map[int32]bool{found.Method.Func: true}, []int32{found.Method.Func}
	for at := 0; at < len(methods); at++ {
		fi := methods[at]
		if fi < 0 || int(fi) >= len(c.info.Funcs) {
			continue
		}
		if of := c.info.Funcs[fi].Of; of != 0 {
			fi = of - 1
		}
		body, self := c.tree.Node(c.declOf(fi)).C, c.info.Funcs[fi].Recv
		if body == 0 || self == 0 {
			continue
		}
		for _, node := range c.under(body) {
			n := c.tree.Node(node)
			if n.Kind != syntax.NodeSelector || c.info.Sel[node] == 0 || c.info.Ref[c.strip(n.A)] != self {
				continue
			}
			switch used := c.info.Selections[c.info.Sel[node]]; {
			case used.Kind == types.FieldSel && len(used.Path) == 1 && used.Path[0] == field.Path[0]:
				return true
			case used.Kind == types.MethodSel && len(used.Path) == 0 && !asked[used.Method.Func]:
				asked[used.Method.Func] = true
				methods = append(methods, used.Method.Func)
			}
		}
	}
	return false
}

// under returns a node and every one below it.
func (c *checker) under(node int32) []int32 {
	all := []int32{node}
	for at := 0; at < len(all); at++ {
		for _, child := range c.tree.Children(all[at]) {
			all = append(all, child)
		}
	}
	return all
}

// returnsOwn says what address a method returns, by what each `return` in it gives. fi is the method as
// it is written, and no instance of it.
func (c *checker) returnsOwn(s *strayFinds, fi int32) ownAddress {
	if known, asked := s.own[fi]; asked {
		return known
	}
	s.own[fi] = ownAddress{} // for a method that calls itself
	f := c.info.Funcs[fi]
	body := c.tree.Node(c.declOf(fi)).C
	if body == 0 {
		return ownAddress{}
	}
	nodes := []int32{body}
	for at := 0; at < len(nodes); at++ {
		n := c.tree.Node(nodes[at])
		if n.Kind == syntax.NodeReturn && n.A != 0 && c.tree.ListLen(n.A) == 1 {
			if from, cleaned := c.goesWith(s, c.tree.ListAt(n.A, 0), f.Recv); from != 0 {
				s.own[fi] = ownAddress{owns: true, cleaned: cleaned}
				return s.own[fi]
			}
		}
		if n.Kind != syntax.NodeFuncLit {
			for _, child := range c.tree.Children(nodes[at]) {
				nodes = append(nodes, child)
			}
		}
	}
	return ownAddress{}
}

// valueOf returns the value that a place lies in: the name of the receiver recv, or with recv 0 a value
// that no variable holds, and 0 for every other. The second result says that the place is no part of the value itself,
// and goes with its cleanup method.
func (c *checker) valueOf(s *strayFinds, node int32, recv int32) (int32, bool) {
	T := &c.info.Types
	shown := int32(0)
	for {
		node = c.strip(node)
		n := c.tree.Node(node)
		t := c.info.TypeOf[node]
		if t == types.Invalid {
			return 0, false
		}
		switch n.Kind {
		case syntax.NodeIdent:
			if recv != 0 && c.info.Ref[node] == recv {
				return node, false
			}
			return 0, false
		case syntax.NodeSelector:
			if c.info.Sel[node] == 0 || c.lentAt(node) != 0 || c.leadsOn(c.info.TypeOf[c.strip(n.A)]) {
				return 0, false
			}
			node = n.A
		case syntax.NodeIndex, syntax.NodeSlice, syntax.NodeTypeAssert:
			node = n.A
		case syntax.NodeUnary:
			if n.Op != syntax.Mul && n.Op != syntax.And || c.leadsOn(c.info.TypeOf[c.strip(n.A)]) {
				return 0, false
			}
			node = n.A
		case syntax.NodeOr:
			if shown == 0 {
				shown = node
			}
			if recv == 0 && c.lostOn(node) == node {
				return shown, false
			}
			node = n.A
		case syntax.NodeCompositeLit:
			if recv != 0 || T.IsCopy(t) {
				return 0, false
			}
			return pickNode(shown, node), false
		case syntax.NodeCall:
			call := c.info.Calls[node]
			if call.Kind == CallConversion && T.Relabels(c.info.TypeOf[c.strip(c.tree.ListAt(n.B, 0))], t) {
				node = c.tree.ListAt(n.B, 0)
				continue
			}
			if call.Kind == CallBuiltin && call.Builtin == BuiltinSlice {
				// `unsafe.Slice(p, n)` is the memory that `p` leads to.
				return c.goesWith(s, c.tree.ListAt(n.B, 0), recv)
			}
			if recv != 0 || T.IsCopy(t) || c.lentAt(node) != 0 || c.callLends(node) {
				return 0, false
			}
			return pickNode(shown, node), false
		default:
			return 0, false
		}
	}
}

// pickNode returns the first of two nodes that is one.
func pickNode(first int32, second int32) int32 {
	if first != 0 {
		return first
	}
	return second
}

// strayFound is the warning for the address at a node, which leads into the value at from. does says
// what the statement does with the address.
func (c *checker) strayFound(node int32, from int32, does string, cleaned bool) diag.Diagnostic {
	ends := "no variable holds this value, so it is freed when the statement ends"
	if cleaned {
		ends = "no variable holds this value, so its cleanup method runs when the statement ends"
	}
	v := c.unwrittenName(node, "v", "w", "held")
	d := diag.Diagnostic{
		Code:    diag.StrayAddress,
		Warning: true,
		Message: "the address that " + does + " leads nowhere once the statement ends",
		Primary: diag.Label{Span: c.span(node), Text: "this address is of no use without the value that it was taken from"},
		Related: []diag.Label{{Span: c.span(from), Text: ends}},
		Notes:   []string{"a raw pointer does not hold what it leads to, and cb does not follow it. An address of such a value is good for a call in the same statement"},
	}
	switch does {
	case "is returned here":
		d.Help = []string{"return the value itself, and take its address where that is used: whoever has the value keeps the address good"}
		return d
	case "is sent here":
		d.Help = []string{"send the value itself, and take its address where that is used: whoever receives the value keeps the address good"}
		return d
	case "the goroutine is given":
		d.Help = []string{"give the goroutine the value itself, and take its address there: the goroutine then keeps the address good"}
		return d
	}
	text, taken := c.tree.Text(node), c.tree.Text(from)
	if c.tree.Node(from).Kind == syntax.NodeOr {
		taken = "(" + taken + ")"
	}
	then := "take the address from that"
	if rest, is := strings.CutPrefix(text, taken); is && v+rest == shortened(v+rest) {
		then = "take the address from that, `" + v + rest + "`"
	}
	d.Help = []string{"give the value a name, which holds it for as long as the address is used: `" + v + " := " + c.text(from) + "`, and " + then}
	return d
}

// unwrittenName returns the first of some names that the file around a node does not write, for a variable
// that a help declares once the whole file was read.
func (c *checker) unwrittenName(node int32, names ...string) string {
	file := c.tree.File.Index(c.span(node).Start)
	for _, name := range names {
		taken := false
		for i := 1; i < len(c.tree.Nodes) && !taken; i++ {
			taken = c.tree.Nodes[i].Kind == syntax.NodeIdent && c.tree.Name(int32(i)) == name && c.tree.File.Index(c.tree.Nodes[i].Span.Start) == file
		}
		if !taken {
			return name
		}
	}
	return names[len(names)-1] + "2"
}
