package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

func (c *checker) stmtList(list int32) {
	for i := 0; i < c.tree.ListLen(list); i++ {
		c.stmt(c.tree.ListAt(list, i))
	}
}

func (c *checker) stmt(node int32) {
	n := c.tree.Node(node)
	label := c.pending
	c.pending = ""
	switch n.Kind {
	case syntax.NodeBlock:
		c.open()
		c.stmtList(n.A)
		c.closeScope()
	case syntax.NodeExprStmt:
		c.exprStmt(node)
	case syntax.NodeAssign:
		switch n.Op {
		case syntax.Define:
			c.shortDecl(node)
		case syntax.Assign:
			c.assignment(node)
		default:
			c.opAssign(node)
		}
	case syntax.NodeIncDec:
		x := c.lhs(n.A)
		if x.mode == modeInvalid {
			return
		}
		if !c.place(&x, n.A, "`"+c.text(n.A)+"` is changed") {
			return
		}
		if c.absentPlace(node, x) {
			return
		}
		if !c.info.Types.IsNumeric(x.typ) {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidOperation,
				Message: "`" + n.Op.String() + "` needs a number, and `" + c.text(n.A) + "` is " + c.describe(x),
				Primary: diag.Label{Span: n.Span, Text: "`++` adds 1 to a number, and `--` takes 1 away"},
			})
		}
	case syntax.NodeVarDecl:
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			c.localVar(c.tree.ListAt(n.A, i))
		}
	case syntax.NodeConstDecl:
		for _, obj := range c.collectConsts(node) {
			c.resolveConst(obj)
			c.declare(obj)
		}
	case syntax.NodeTypeDecl:
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			c.resolveType(c.declareType(c.tree.ListAt(n.A, i)))
		}
	case syntax.NodeIf:
		c.open()
		if n.A != 0 {
			c.stmt(n.A)
		}
		if c.tree.Node(n.B).Kind == syntax.NodeAssign {
			c.ifPresent(node)
			c.closeScope()
			return
		}
		x := c.expr(n.B)
		c.condition(&x, "if")
		c.stmt(n.C)
		if n.D != 0 {
			c.stmt(n.D)
		}
		c.closeScope()
	case syntax.NodeFor:
		c.open()
		if n.A != 0 {
			c.stmt(n.A)
		}
		if n.B != 0 {
			x := c.expr(n.B)
			c.condition(&x, "for")
		}
		if n.C != 0 {
			c.stmt(n.C)
		}
		c.targets = append(c.targets, target{node: node, label: label, loop: true})
		c.stmt(n.D)
		c.leaveTarget()
		c.closeScope()
	case syntax.NodeRange:
		c.rangeStmt(node, label)
	case syntax.NodeSwitch:
		c.switchStmt(node, label)
	case syntax.NodeTypeSwitch:
		c.typeSwitch(node, label)
	case syntax.NodeReturn:
		c.returnStmt(node)
	case syntax.NodeBreak, syntax.NodeContinue:
		c.branch(node)
	case syntax.NodeFallthrough:
		if node != c.fallOK {
			c.report(diag.Diagnostic{
				Code:    diag.MisplacedBranch,
				Message: "`fallthrough` stands where it cannot be used",
				Primary: diag.Label{Span: n.Span, Text: "not the last statement of a `case`"},
				Notes:   []string{"`fallthrough` goes on with the statements of the next `case`, so it must be the last statement of a `case` that has another one after it"},
			})
		}
	case syntax.NodeLabeled:
		if n.B == 0 {
			return
		}
		switch c.tree.Node(n.B).Kind {
		case syntax.NodeFor, syntax.NodeRange, syntax.NodeSwitch, syntax.NodeTypeSwitch:
			c.pending = c.tree.Name(n.A)
		}
		c.stmt(n.B)
	}
}

// leaveTarget takes the innermost loop or switch off the list of statements that a
// `break` can leave.
func (c *checker) leaveTarget() {
	kept := []target{}
	for i := 0; i < len(c.targets)-1; i++ {
		kept = append(kept, c.targets[i])
	}
	c.targets = kept
}

// ---- Places

// lhs checks an expression that is written to. Storing into a variable is not a use
// of it, so the variable at the bottom of the place is not marked as used.
func (c *checker) lhs(node int32) operand {
	root := c.strip(node)
	path := []int32{}
	for {
		n := c.tree.Node(root)
		if n.Kind != syntax.NodeSelector && n.Kind != syntax.NodeIndex && n.Kind != syntax.NodeParen {
			break
		}
		path = append(path, root)
		root = n.A
	}
	outer, outerPlace := c.skipUse, c.written
	c.skipUse, c.written = root, path
	x := c.expr(node)
	c.skipUse, c.written = outer, outerPlace
	return x
}

// entryInPlace reports a write to part of a map entry, as in `m[k].x = 1`. It says
// whether it did: node selects from, or indexes, the entry x.
func (c *checker) entryInPlace(node int32, x operand) bool {
	if x.mode != modeMapEntry {
		return false
	}
	onPath := false
	for _, p := range c.written {
		onPath = onPath || p == node
	}
	if !onPath {
		return false
	}
	entry := c.text(c.tree.Node(node).A)
	c.report(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: "changing part of a map entry in place is not supported yet",
		Primary: diag.Label{Span: c.span(node), Text: "this writes into the entry `" + entry + "`"},
		Notes:   []string{"the key may be missing, so an entry is changed in place through a borrow, written `&" + entry + "`, and borrows arrive with a later version of cb"},
		Help:    []string{"build the new value and store it whole: `" + entry + " = ...`"},
	})
	return true
}

// place checks that an operand can be written to. action says what the statement does,
// for the message about a read only parameter.
func (c *checker) place(x *operand, node int32, action string) bool {
	switch x.mode {
	case modeInvalid:
		return false
	case modeVar, modeMapEntry:
		if x.root != 0 && c.readOnly(x.root) {
			c.frozen(node, x.root, action)
			x.mode = modeInvalid
			return false
		}
		return true
	}
	c.notAssignable(node, *x)
	x.mode = modeInvalid
	return false
}

// notAssignable reports an expression on the left of an assignment that is not a place.
func (c *checker) notAssignable(node int32, x operand) {
	T := &c.info.Types
	inner := c.strip(node)
	n := c.tree.Node(inner)
	d := diag.Diagnostic{
		Code:    diag.NotAssignable,
		Message: "`" + c.text(node) + "` cannot be assigned to",
		Primary: diag.Label{Span: c.span(node), Text: "not a variable, a field of one, an element or a map entry"},
	}
	switch {
	case x.mode == modeConst && n.Kind == syntax.NodeIdent && c.info.Ref[inner] != 0:
		o := c.info.Objects[c.info.Ref[inner]]
		d.Message = "`" + o.Name + "` is a constant and cannot be assigned to"
		d.Primary.Text = "a constant keeps its value"
		if o.Ident != 0 {
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared as a constant here"}}
			d.Help = []string{"declare `" + o.Name + "` with `var` if it has to change"}
		}
	case x.mode == modeConst:
		d.Primary.Text = "this is a constant"
	case n.Kind == syntax.NodeIndex && T.Under(c.info.TypeOf[n.A]) == types.KindString:
		d.Message = "`" + c.text(node) + "` cannot be assigned to: a string cannot be changed in place"
		d.Primary.Text = "this is one byte of a string"
		d.Help = []string{"to change bytes, work on a slice of them: `b := []byte(" + c.text(n.A) + ")`"}
	case x.mode == modeFunc:
		d.Primary.Text = "this is a function"
	case x.mode == modeType:
		d.Primary.Text = "this is a type"
	case x.mode == modeBuiltin:
		d.Primary.Text = "this is a builtin function"
	case n.Kind == syntax.NodeCall:
		d.Primary.Text = "the result of a call is a value, not a place"
	case n.Kind == syntax.NodeSelector || n.Kind == syntax.NodeIndex:
		d.Primary.Text = "this is part of a value that no variable holds"
		d.Notes = []string{"the value is gone when the statement ends, so nothing could read what was assigned"}
	}
	c.report(d)
}

// target checks one expression on the left of `=`. The second result is true for the
// blank name, which takes any value.
func (c *checker) target(node int32) (operand, bool) {
	inner := c.strip(node)
	if n := c.tree.Node(inner); n.Kind == syntax.NodeIdent && c.tree.Name(inner) == "_" {
		return invalid(), true
	}
	x := c.lhs(node)
	if x.mode == modeInvalid {
		return x, false
	}
	if !c.place(&x, node, "`"+c.text(node)+"` is assigned") {
		return x, false
	}
	return x, false
}

// holdsWindow reports an assignment to a variable that holds a window. It is checked
// after the right side, so that a mistake there is the one message.
func (c *checker) holdsWindow(node int32, x operand) bool {
	inner := c.strip(node)
	if c.tree.Node(inner).Kind != syntax.NodeIdent || x.root == 0 || !c.info.Objects[x.root].Window {
		return false
	}
	o := c.info.Objects[x.root]
	c.report(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: "assigning to a variable that holds a window is not supported yet",
		Primary: diag.Label{Span: c.span(node), Text: "`" + o.Name + "` refers to part of a slice that something else owns"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` was declared from a slice expression here"}},
		Notes:   []string{"the rules for giving such a variable another value arrive with a later version of cb"},
		Help:    []string{"declare a new variable for the new window"},
	})
	return true
}

// contextOf names the left side of an assignment for a message about types, and
// returns the node that declares it when it is a plain variable.
func (c *checker) contextOf(node int32) (string, int32) {
	inner := c.strip(node)
	if c.tree.Node(inner).Kind == syntax.NodeIdent && c.info.Ref[inner] != 0 {
		obj := c.info.Ref[inner]
		o := c.info.Objects[obj]
		return c.what(obj) + " `" + o.Name + "`", o.Ident
	}
	return "`" + c.text(node) + "`", 0
}

// ---- Assignments

func (c *checker) assignment(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	switch {
	case nl == nr:
		for i := 0; i < nl; i++ {
			c.assignOne(c.tree.ListAt(n.A, i), c.tree.ListAt(n.B, i))
		}
	case nr == 1:
		lefts := []operand{}
		blanks := []bool{}
		for i := 0; i < nl; i++ {
			x, blank := c.target(c.tree.ListAt(n.A, i))
			lefts = append(lefts, x)
			blanks = append(blanks, blank)
		}
		value := c.tree.ListAt(n.B, 0)
		x := c.expr(value)
		if !c.several(&x, n.A, value, "place") {
			return
		}
		for i := 0; i < nl; i++ {
			if blanks[i] || lefts[i].mode == modeInvalid || c.holdsWindow(c.tree.ListAt(n.A, i), lefts[i]) {
				continue
			}
			context, decl := c.contextOf(c.tree.ListAt(n.A, i))
			c.assignable(T.At(x.typ, i), lefts[i].typ, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", context, decl)
		}
	default:
		c.countMismatch(n.A, n.B, "place", false)
		for i := 0; i < nl; i++ {
			c.target(c.tree.ListAt(n.A, i))
		}
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(n.B, i))
			c.single(&x)
			c.defaultType(&x)
		}
	}
}

// several checks the one value on the right of an assignment or declaration with
// several names on the left: it must be a call that returns that many values.
func (c *checker) several(x *operand, names int32, value int32, what string) bool {
	T := &c.info.Types
	nl := c.tree.ListLen(names)
	left := source.Span{Start: c.span(c.tree.ListAt(names, 0)).Start, End: c.span(c.tree.ListAt(names, nl-1)).End}
	switch {
	case x.mode == modeInvalid:
		return false
	case x.mode == modeMapEntry:
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "comeback has no two value form of `" + c.text(value) + "`",
			Primary: diag.Label{Span: c.span(value), Text: "this yields one value of type `" + c.typeName(x.typ) + "?`, which may be absent"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Notes:   []string{"in Go the second value tells a missing key from a zero value; in comeback the optional type `" + c.typeName(x.typ) + "?` does that"},
			Help:    []string{"`if v := " + c.text(value) + " { ... } else { ... }` runs the first block when the key is there, and `" + c.text(value) + " or { ... }` gives a value to use when it is not"},
		})
		return false
	case x.mode == modeValue && c.tree.Node(c.strip(value)).Kind == syntax.NodeTypeAssert && x.typ != types.Invalid:
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "comeback has no two value form of `" + c.text(value) + "`",
			Primary: diag.Label{Span: c.span(value), Text: "this yields one value of type `" + c.typeName(x.typ) + "`, which may be absent"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Notes:   []string{"in Go the second value says whether the assertion held; in comeback the optional type `" + c.typeName(x.typ) + "` does that"},
			Help:    []string{"`if v := " + c.text(value) + " { ... } else { ... }` runs the first block when the assertion holds, and `" + c.text(value) + " or { ... }` gives a value to use when it does not"},
		})
		return false
	case x.mode == modeValue && T.Under(x.typ) == types.KindResult && T.Kind(T.Value(x.typ)) == types.KindTuple && T.Count(T.Value(x.typ)) == nl:
		c.mayBeAbsent(*x, "`"+c.text(value)+"` may hold an error instead of its "+strconv.Itoa(nl)+" values", false)
		return false
	case x.mode == modeValue && T.Kind(x.typ) == types.KindTuple && T.Count(x.typ) == nl:
		return true
	case x.mode == modeValue && T.Kind(x.typ) == types.KindTuple:
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "`" + c.text(value) + "` returns " + strconv.Itoa(T.Count(x.typ)) + " values, but there are " + plural(nl, what) + " on the left",
			Primary: diag.Label{Span: c.span(value), Text: "returns `" + c.typeName(x.typ) + "`"},
			Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
			Help:    []string{"give every value a place, and use `_` for a value that is not needed"},
		})
		return false
	}
	c.single(x)
	if x.mode == modeInvalid {
		return false
	}
	c.defaultType(x)
	c.report(diag.Diagnostic{
		Code:    diag.AssignmentCount,
		Message: plural(nl, what) + " cannot take 1 value",
		Primary: diag.Label{Span: c.span(value), Text: "1 value"},
		Related: []diag.Label{{Span: left, Text: plural(nl, what)}},
		Notes:   []string{"each name on the left takes one value from the right; only a call that returns several values can fill several names"},
	})
	return false
}

// assignOne checks `l = r`.
func (c *checker) assignOne(l int32, r int32) {
	T := &c.info.Types
	lhs, blank := c.target(l)
	if blank {
		x := c.expr(r)
		c.single(&x)
		c.defaultType(&x)
		return
	}
	value := c.strip(r)
	if c.tree.Node(value).Kind == syntax.NodeCall {
		c.appendFor, c.appendTo = value, l
	}
	x := c.expr(r)
	c.appendFor, c.appendTo = 0, 0
	if lhs.mode == modeInvalid {
		c.single(&x)
		c.defaultType(&x)
		return
	}
	if x.mode == modeInvalid || c.holdsWindow(l, lhs) {
		return
	}
	if x.window && T.Under(x.typ) == types.KindSlice {
		vn := c.tree.Node(value)
		if vn.Kind != syntax.NodeSlice || !c.samePlace(l, vn.A) {
			how := "assigned to a variable that exists already"
			if c.tree.Node(c.strip(l)).Kind != syntax.NodeIdent {
				how = "stored in `" + c.text(l) + "`"
			}
			c.noWindow(x, how)
			return
		}
		// `s = s[:n]` shortens a slice in place. With a low bound it would move the
		// start of a slice that owns its buffer.
		if vn.B != 0 {
			if low := c.info.ValueOf[c.strip(vn.B)]; low.Kind != constant.Integer || !low.I.IsZero() {
				c.report(diag.Diagnostic{
					Code:    diag.OwnerResliced,
					Message: "`" + c.text(l) + "` owns its buffer from the first element, so its start cannot move",
					Primary: diag.Label{Span: c.span(vn.B), Text: "a low bound above zero"},
					Notes:   []string{"a slice that owns its buffer can be shortened at the end, as in `s = s[:n]`, but it always starts where the buffer starts"},
					Help:    []string{"keep an index that says where the part still needed starts, or look at that part through a new variable: `rest := " + c.text(value) + "`"},
				})
				return
			}
		}
		c.info.Aux[value] = 1
	}
	context, decl := c.contextOf(l)
	c.assign(&x, lhs.typ, context, decl)
}

// plainOp returns the operator of an assignment operator: `+` for `+=`.
func plainOp(op syntax.Kind) syntax.Kind {
	switch op {
	case syntax.AddAssign:
		return syntax.Add
	case syntax.SubAssign:
		return syntax.Sub
	case syntax.MulAssign:
		return syntax.Mul
	case syntax.QuoAssign:
		return syntax.Quo
	case syntax.RemAssign:
		return syntax.Rem
	case syntax.AndAssign:
		return syntax.And
	case syntax.OrAssign:
		return syntax.Or
	case syntax.XorAssign:
		return syntax.Xor
	case syntax.ShlAssign:
		return syntax.Shl
	case syntax.ShrAssign:
		return syntax.Shr
	}
	return syntax.AndNot
}

// opAssign checks `l op= r`.
func (c *checker) opAssign(node int32) {
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	if nl != 1 || nr != 1 {
		first, last := c.tree.ListAt(n.A, 0), c.tree.ListAt(n.B, nr-1)
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "`" + n.Op.String() + "` takes one place and one value, and here are " + strconv.Itoa(nl) + " and " + strconv.Itoa(nr),
			Primary: diag.Label{Span: c.between(c.tree.ListAt(n.A, nl-1), c.tree.ListAt(n.B, 0), n.Op.String()), Text: "this updates one place"},
			Related: []diag.Label{{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: "write one statement for each place"}},
		})
		for i := 0; i < nl; i++ {
			c.lhs(c.tree.ListAt(n.A, i))
		}
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(n.B, i))
			c.single(&x)
			c.defaultType(&x)
		}
		return
	}
	l, r := c.tree.ListAt(n.A, 0), c.tree.ListAt(n.B, 0)
	x := c.lhs(l)
	y := c.expr(r)
	c.single(&y)
	if x.mode == modeInvalid || !c.place(&x, l, "`"+c.text(l)+"` is changed") {
		c.defaultType(&y)
		return
	}
	if y.mode != modeInvalid && c.absentPlace(node, x) {
		return
	}
	// The place is read as a value: `m[k] += v` starts from zero when the key is missing.
	x.mode = modeVar
	op := plainOp(n.Op)
	if op == syntax.Shl || op == syntax.Shr {
		c.shift(node, op, x, y)
		return
	}
	c.binaryOp(node, op, x, y)
}

// ---- Declarations in a function

// windowOf says whether a value that initializes a variable is a window: a slice
// expression on a slice or an array, as it is or converted to another slice type.
func (c *checker) windowOf(value int32) bool {
	T := &c.info.Types
	inner := c.bare(value)
	return c.tree.Node(inner).Kind == syntax.NodeSlice && T.Under(c.info.TypeOf[inner]) == types.KindSlice && T.Under(c.info.TypeOf[value]) == types.KindSlice
}

// copiesWindow reports a variable that would be a second name for a window, or for a
// slice the caller lent.
func (c *checker) copiesWindow(value int32) bool {
	T := &c.info.Types
	inner := c.bare(value)
	if c.tree.Node(inner).Kind != syntax.NodeIdent || c.info.Ref[inner] == 0 {
		return false
	}
	obj := c.info.Ref[inner]
	t := c.info.TypeOf[inner]
	if t == types.Invalid || T.Under(t) != types.KindSlice || T.Under(c.info.TypeOf[value]) != types.KindSlice {
		return false
	}
	x := operand{mode: modeValue, typ: t, node: value, window: true}
	switch {
	case c.info.Objects[obj].Window:
	case c.readOnly(obj):
		x.lent = obj
	default:
		return false
	}
	c.noWindow(x, "copied to another variable")
	return true
}

func (c *checker) localVar(spec int32) {
	n := c.tree.Node(spec)
	declared := types.Invalid
	if n.B != 0 {
		declared = c.typ(n.B)
	}
	result := c.initializers(n.A, declared, n.B, n.C, []int32{})
	paired := c.tree.ListLen(n.A) == c.tree.ListLen(n.C)
	for k := 0; k < c.tree.ListLen(n.A); k++ {
		ident := c.tree.ListAt(n.A, k)
		t, window := result[k], false
		if c.tree.ListLen(n.C) == 0 && c.needsValue(t) {
			c.noZero(ident, t, "variable `"+c.tree.Name(ident)+"`", "declared without a value", "give it a value in the declaration: `var "+c.tree.Name(ident)+" "+c.text(n.B)+" = ...`", true)
		}
		if paired {
			value := c.tree.ListAt(n.C, k)
			window = t != types.Invalid && c.windowOf(value)
			if c.copiesWindow(value) {
				t = types.Invalid
			}
		}
		obj := c.add(Object{Kind: ObjVar, Name: c.tree.Name(ident), Type: t, Ident: ident, Func: c.fn, Window: window, state: resolved})
		c.declare(obj)
		c.info.TypeOf[ident] = t
	}
}

// shortDecl checks `a, b := x, y`.
func (c *checker) shortDecl(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	nl, nr := c.tree.ListLen(n.A), c.tree.ListLen(n.B)
	// What each name on the left is: a variable of this scope that is assigned again
	// (its object), a new variable (0), or not a name at all (-1).
	existing := make([]int32, nl)
	names := true
	for i := 0; i < nl; i++ {
		l := c.tree.ListAt(n.A, i)
		if c.tree.Node(l).Kind != syntax.NodeIdent {
			c.report(diag.Diagnostic{
				Code:    diag.NoNewVariables,
				Message: "`:=` declares variables, and `" + c.text(l) + "` is not a name",
				Primary: diag.Label{Span: c.span(l), Text: "only names can stand on the left of `:=`"},
				Help:    []string{"to assign to it, write `=`"},
			})
			existing[i] = -1
			names = false
			continue
		}
		if obj, ok := c.scopes[c.current].names[c.tree.Name(l)]; ok {
			existing[i] = obj
		}
	}
	typesOf := make([]types.Type, nl)
	windows := make([]bool, nl)
	switch {
	case nl == nr:
		for i := 0; i < nl; i++ {
			l, r := c.tree.ListAt(n.A, i), c.tree.ListAt(n.B, i)
			x := c.expr(r)
			if existing[i] > 0 {
				o := c.info.Objects[existing[i]]
				if o.Kind == ObjVar {
					c.assign(&x, o.Type, c.what(existing[i])+" `"+o.Name+"`", o.Ident)
					c.noWindow(x, "assigned to a variable that exists already")
				} else {
					c.single(&x)
					c.defaultType(&x)
				}
				continue
			}
			c.single(&x)
			c.defaultType(&x)
			if x.mode == modeInvalid || existing[i] < 0 {
				continue
			}
			if c.copiesWindow(r) {
				continue
			}
			typesOf[i], windows[i] = x.typ, c.windowOf(r)
			_ = l
		}
	case nr == 1:
		value := c.tree.ListAt(n.B, 0)
		x := c.expr(value)
		if c.several(&x, n.A, value, "variable") {
			for i := 0; i < nl; i++ {
				part := T.At(x.typ, i)
				if existing[i] > 0 {
					if o := c.info.Objects[existing[i]]; o.Kind == ObjVar {
						c.assignable(part, o.Type, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", c.what(existing[i])+" `"+o.Name+"`", o.Ident)
					}
					continue
				}
				typesOf[i] = part
			}
		}
	default:
		c.countMismatch(n.A, n.B, "variable", false)
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(n.B, i))
			c.single(&x)
			c.defaultType(&x)
		}
	}
	// Declare the new variables, now that the values have been checked: a value on the
	// right cannot refer to a variable this statement declares.
	fresh := 0
	for i := 0; i < nl; i++ {
		l := c.tree.ListAt(n.A, i)
		switch {
		case existing[i] < 0 || c.tree.Name(l) == "_":
		case existing[i] > 0:
			c.info.Ref[l] = existing[i]
			o := c.info.Objects[existing[i]]
			x := operand{mode: modeVar, typ: o.Type, root: existing[i], node: l}
			switch {
			case o.Kind != ObjVar:
				x.mode = modeConst
				c.notAssignable(l, x)
			case o.Type != types.Invalid:
				c.place(&x, l, "`"+o.Name+"` is assigned")
			}
		default:
			fresh++
			obj := c.add(Object{Kind: ObjVar, Name: c.tree.Name(l), Type: typesOf[i], Ident: l, Func: c.fn, Window: windows[i], state: resolved})
			c.declare(obj)
			c.info.TypeOf[l] = typesOf[i]
		}
	}
	if fresh == 0 && names {
		d := diag.Diagnostic{
			Code:    diag.NoNewVariables,
			Message: "`:=` declares no new variable here",
			Primary: diag.Label{Span: c.between(c.tree.ListAt(n.A, nl-1), c.tree.ListAt(n.B, 0), ":="), Text: "every name on the left exists already in this block"},
			Notes:   []string{"`:=` declares at least one new variable; `=` assigns to variables that exist"},
		}
		blank := true
		for i := 0; i < nl; i++ {
			blank = blank && c.tree.Name(c.tree.ListAt(n.A, i)) == "_"
		}
		if blank {
			d.Primary.Text = "`_` is not a variable"
		}
		d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: "=", Text: "assign instead"}}
		c.report(d)
	}
}

// ---- Statements that are expressions

func (c *checker) exprStmt(node int32) {
	n := c.tree.Node(node)
	inner := c.strip(n.A)
	in := c.tree.Node(inner)
	unused := func(message string, label string, help []string) {
		c.report(diag.Diagnostic{
			Code:    diag.UnusedValue,
			Message: message,
			Primary: diag.Label{Span: c.span(n.A), Text: label},
			Help:    help,
		})
	}
	switch in.Kind {
	case syntax.NodeCall:
		c.appendStmt = inner
		x := c.expr(n.A)
		c.appendStmt = 0
		call := c.info.Calls[inner]
		switch {
		case x.mode == modeInvalid || x.mode == modeNoValue:
		case call.Kind == CallConversion:
			unused("the result of this conversion is not used", "this computes a value and drops it", []string{"assign it to a variable, or remove the statement"})
		case call.Kind == CallBuiltin && call.Builtin != BuiltinCopy && call.Builtin != BuiltinDelete:
			unused("the result of `"+builtinNames[call.Builtin]+"` is not used", "this computes a value and drops it", []string{"assign it to a variable, or remove the statement"})
		case x.mode == modeValue && c.carried(x.typ) != types.Invalid:
			c.ignoredError(n.A, x)
		}
	case syntax.NodeOr:
		// As a statement, `f() or { ... }` asks for no value: the block may simply end.
		// What the `or` leaves may be a result of its own, and that one is not dropped.
		c.orStmt = inner
		x := c.expr(n.A)
		c.orStmt = 0
		if x.mode == modeValue && c.carried(x.typ) != types.Invalid {
			c.ignoredError(n.A, x)
		}
	case syntax.NodeString:
		c.expr(n.A)
		c.report(diag.Diagnostic{
			Code:    diag.UnusedValue,
			Message: "this string is not used",
			Primary: diag.Label{Span: c.span(n.A), Text: "a value by itself does nothing"},
			Fixes:   []diag.Fix{{Span: c.span(n.A), Replacement: "println(" + c.tree.Text(n.A) + ")", Text: "to print it, pass it to `println`"}},
		})
	default:
		x := c.expr(n.A)
		switch x.mode {
		case modeInvalid:
		case modeFunc, modeBuiltin, modeMethod:
			what, callable := "function", false
			switch x.mode {
			case modeBuiltin:
				b := c.info.Objects[x.obj].Builtin
				what, callable = "builtin", b == BuiltinPrint || b == BuiltinPrintln
			case modeMethod:
				what, callable = "method", len(c.info.Funcs[c.info.Objects[x.obj].Func].Params) == 0
			default:
				callable = len(c.info.Funcs[c.info.Objects[x.obj].Func].Params) == 0
			}
			d := diag.Diagnostic{
				Code:    diag.UnusedValue,
				Message: "the " + what + " `" + c.text(n.A) + "` is named but not called",
				Primary: diag.Label{Span: c.span(n.A), Text: "a name by itself does nothing"},
			}
			if callable {
				d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: c.tree.Text(n.A) + "()", Text: "to call it, add parentheses"}}
			} else {
				d.Help = []string{"to call it, add its arguments in parentheses"}
			}
			c.report(d)
		default:
			c.single(&x)
			if x.mode == modeInvalid {
				return
			}
			c.defaultType(&x)
			unused("`"+c.text(n.A)+"` is computed and never used", "a value by itself does nothing", []string{"assign it to a variable, or remove the statement"})
		}
	}
}

// ---- Loops and switches

func (c *checker) rangeStmt(node int32, label string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	count := c.tree.ListLen(n.A)
	c.open()
	x := invalid()
	over := c.strip(n.B)
	if on := c.tree.Node(over); on.Kind == syntax.NodeUnary && on.Op == syntax.And {
		c.expr(on.A)
		c.report(diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "loops that borrow each element, written `range &x`, are not supported yet",
			Primary: diag.Label{Span: on.Span, Text: "not supported by this version of cb"},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
			Help:    []string{"loop over the indices and use the element in place: `for i := range " + c.text(on.A) + " { ... " + c.text(on.A) + "[i] ... }`"},
		})
	} else {
		x = c.expr(n.B)
		c.single(&x)
	}
	key, value := types.Invalid, types.Invalid
	if x.mode != modeInvalid {
		c.complete(x.typ)
		switch {
		case T.IsInteger(x.typ):
			c.defaultType(&x)
			if x.mode == modeInvalid {
				break
			}
			key = x.typ
			if count > 1 {
				c.report(diag.Diagnostic{
					Code:    diag.InvalidRange,
					Message: "a loop over a number yields one value, and this loop has " + strconv.Itoa(count) + " variables",
					Primary: diag.Label{Span: c.span(c.tree.ListAt(n.A, 1)), Text: "there is nothing for this variable"},
					Notes:   []string{"`for i := range n` counts `i` from 0 to `n-1`"},
				})
				key = types.Invalid
			}
		case T.IsString(x.typ):
			c.defaultType(&x)
			key, value = types.Int, types.Int32
		case T.Under(x.typ) == types.KindArray, T.Under(x.typ) == types.KindSlice:
			key, value = types.Int, T.Elem(x.typ)
		case T.Under(x.typ) == types.KindMap:
			key, value = T.Key(x.typ), T.Elem(x.typ)
		case c.wraps(x.typ):
			c.mayBeAbsent(x, "a loop cannot range over `"+c.text(n.B)+"`, which "+c.lost(x.typ), false)
		default:
			c.report(diag.Diagnostic{
				Code:    diag.InvalidRange,
				Message: "`" + c.text(n.B) + "` is " + c.describe(x) + ", which a loop cannot range over",
				Primary: diag.Label{Span: c.span(n.B), Text: "not a number, a string, an array, a slice or a map"},
			})
		}
	}
	if count > 2 {
		c.report(diag.Diagnostic{
			Code:    diag.InvalidRange,
			Message: "a `range` loop has at most two variables, and this one has " + strconv.Itoa(count),
			Primary: diag.Label{Span: c.span(c.tree.ListAt(n.A, 2)), Text: "there is nothing for this variable"},
		})
	}
	if count >= 2 && value != types.Invalid && !T.IsCopy(value) {
		second := c.tree.ListAt(n.A, 1)
		if c.tree.Node(second).Kind != syntax.NodeIdent || c.tree.Name(second) != "_" {
			d := diag.Diagnostic{
				Code:    diag.RangeCopiesMove,
				Message: "this loop would copy each element of `" + c.text(n.B) + "`, and " + c.a(value) + " is never copied silently",
				Primary: diag.Label{Span: c.span(second), Text: "`" + c.text(second) + "` would be a copy of an element"},
				Notes: []string{
					c.moves(value) + " is a move type: each value has one owner, and a copy has to be asked for",
					"`range &" + c.text(n.B) + "`, which lends each element in place, arrives with a later version of cb",
				},
			}
			if T.Under(x.typ) == types.KindMap {
				// The honest state of things: the keys can be listed, and an entry can
				// be taken out, but not read in place until borrows exist.
				d.Notes = append(d.Notes, "reading the entry of one key in place, `&"+c.text(n.B)+"[k]`, arrives with a later version of cb too; `delete("+c.text(n.B)+", k)` takes an entry out of the map and yields it as an optional")
				d.Help = []string{"loop over the keys alone: `for k := range " + c.text(n.B) + "`"}
			} else {
				d.Help = []string{"loop over the indices and use the element in place: `for i := range " + c.text(n.B) + " { ... " + c.text(n.B) + "[i] ... }`"}
			}
			c.report(d)
			value = types.Invalid
		}
	}
	for i := 0; i < count && i < 2; i++ {
		v := c.tree.ListAt(n.A, i)
		t, what := key, "the index of this loop"
		if i == 1 {
			t, what = value, "the element of this loop"
		}
		if T.Under(x.typ) == types.KindMap && x.mode != modeInvalid && i == 0 {
			what = "the key of this loop"
		}
		if n.Op == syntax.Define {
			if c.tree.Node(v).Kind != syntax.NodeIdent {
				c.report(diag.Diagnostic{
					Code:    diag.NoNewVariables,
					Message: "`:=` declares variables, and `" + c.text(v) + "` is not a name",
					Primary: diag.Label{Span: c.span(v), Text: "only names can stand on the left of `:=`"},
					Help:    []string{"to assign to it, write `=`"},
				})
				continue
			}
			obj := c.add(Object{Kind: ObjVar, Name: c.tree.Name(v), Type: t, Ident: v, Func: c.fn, state: resolved})
			c.declare(obj)
			c.info.TypeOf[v] = t
			continue
		}
		lhs, blank := c.target(v)
		if blank || lhs.mode == modeInvalid || t == types.Invalid {
			continue
		}
		context, decl := c.contextOf(v)
		c.assignable(t, lhs.typ, v, 0, what, context, decl)
	}
	c.targets = append(c.targets, target{node: node, label: label, loop: true})
	c.stmt(n.C)
	c.leaveTarget()
	c.closeScope()
}

func (c *checker) switchStmt(node int32, label string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	c.open()
	if n.A != 0 {
		c.stmt(n.A)
	}
	tag := invalid()
	noneOnly := false
	if n.B != 0 {
		tag = c.expr(n.B)
		c.single(&tag)
		c.defaultType(&tag)
		// An optional of a type without `==` can still be asked whether it is there:
		// `case none` looks at nothing it holds. Any other case is reported where it
		// stands.
		noneOnly = tag.mode != modeInvalid && !T.Comparable(tag.typ) && T.Under(tag.typ) == types.KindOptional
		if tag.mode != modeInvalid && !T.Comparable(tag.typ) && !noneOnly {
			d := diag.Diagnostic{
				Code:    diag.NotComparable,
				Message: "a `switch` compares its value with each `case`, and values of type `" + c.typeName(tag.typ) + "` cannot be compared",
				Primary: diag.Label{Span: c.span(n.B), Text: "`==` is not defined on `" + c.typeName(tag.typ) + "`"},
			}
			d.Notes, d.Help = c.noEquality(tag.typ)
			if T.IsUnion(tag.typ) {
				d.Help = []string{"switch on the type it holds: `switch v := " + c.tree.Text(n.B) + ".(type) { ... }`"}
			}
			c.report(d)
			tag.mode = modeInvalid
		}
	}
	c.targets = append(c.targets, target{node: node, label: label})
	seen := map[string]int32{}
	defaultAt := int32(0)
	cases := c.tree.ListLen(n.C)
	for i := 0; i < cases; i++ {
		clause := c.tree.ListAt(n.C, i)
		cn := c.tree.Node(clause)
		if cn.Flag&syntax.FlagDefault != 0 {
			if defaultAt != 0 {
				c.report(diag.Diagnostic{
					Code:    diag.DuplicateCase,
					Message: "this `switch` has two `default` clauses",
					Primary: diag.Label{Span: source.Span{Start: cn.Span.Start, End: cn.Span.Start + len("default")}, Text: "a second `default`"},
					Related: []diag.Label{{Span: source.Span{Start: c.span(defaultAt).Start, End: c.span(defaultAt).Start + len("default")}, Text: "the first is here"}},
				})
			} else {
				defaultAt = clause
			}
		}
		for k := 0; k < c.tree.ListLen(cn.A); k++ {
			v := c.tree.ListAt(cn.A, k)
			x := c.expr(v)
			if n.B == 0 {
				c.condition(&x, "case")
				continue
			}
			if x.mode == modeNone {
				// `case none:` asks whether an optional is absent.
				switch {
				case tag.mode == modeInvalid:
				case T.Under(tag.typ) != types.KindOptional:
					c.report(diag.Diagnostic{
						Code:    diag.NeverAbsent,
						Message: "`" + c.text(n.B) + "` is always there: it is " + c.describe(tag),
						Primary: diag.Label{Span: c.span(v), Text: "only an optional, written `T?`, can be compared with `none`"},
						Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.kindOf(tag)}},
					})
				default:
					if first, twice := seen["none"]; twice {
						c.report(diag.Diagnostic{
							Code:    diag.DuplicateCase,
							Message: "`none` appears in two cases of this `switch`",
							Primary: diag.Label{Span: c.span(v), Text: "this case can never be chosen"},
							Related: []diag.Label{{Span: c.span(first), Text: "the first case with this value"}},
							Notes:   []string{"the cases are tried in order, and the first that matches is taken"},
						})
						continue
					}
					seen["none"] = v
					c.follow(&x, way{state: wayFound, steps: []Conv{{Kind: ConvNone, To: tag.typ}}}, tag.typ)
				}
				continue
			}
			c.single(&x)
			if x.mode == modeInvalid || tag.mode == modeInvalid {
				c.defaultType(&x)
				continue
			}
			if noneOnly {
				held := c.typeName(T.Elem(tag.typ))
				c.report(diag.Diagnostic{
					Code:    diag.NotComparable,
					Message: "this `case` is compared with `" + c.text(n.B) + "` using `==`, and values of type `" + c.typeName(tag.typ) + "` cannot be compared",
					Primary: diag.Label{Span: c.span(v), Text: "`==` is not defined on `" + c.typeName(tag.typ) + "`"},
					Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.kindOf(tag)}},
					Notes:   []string{"an optional can be compared when the type it holds can, and `" + held + "` cannot: slices and maps have no `==`"},
					Help:    []string{"`case none` is the one case such a `switch` can have; to look at the value, take it out first with `if v := " + c.tree.Text(n.B) + "`"},
				})
				c.defaultType(&x)
				tag.mode = modeInvalid
				continue
			}
			// The two are compared as `tag == case` would compare them, and that may
			// wrap the value of the switch for this one case: an `int` compared with
			// an `int?` is made an `int?`. What `==` would record on the value itself
			// is recorded on the case, since the value keeps its type for the others.
			if !T.IsUntyped(x.typ) && !T.Comparable(x.typ) && c.viaInterface(x, tag.typ) && c.way(x, tag.typ).state == wayFound {
				// As for `==`: the case would be stored in an interface value and then
				// compared, and for a type without `==` that could only panic.
				c.report(diag.Diagnostic{
					Code:    diag.NotComparable,
					Message: "`" + c.text(v) + "` is of type `" + c.typeName(x.typ) + "`, whose values cannot be compared with `==`",
					Primary: diag.Label{Span: c.span(v), Text: "this would be stored in " + c.a(tag.typ) + " and then compared"},
					Related: []diag.Label{{Span: c.span(n.B), Text: "a `switch` compares this with each `case` using `==`"}},
					Notes: []string{
						"two interface values are equal when they hold values of the same type that are equal; for a type without `==` there is no answer, and the comparison stops the program with a panic",
						"slices and maps have no `==`, and neither has a struct or an array that holds one",
					},
				})
				continue
			}
			before, t := x, tag
			key, shown, leaf := c.caseKey(x, tag.typ)
			kept := c.info.Conv[t.node]
			c.caseNode, c.caseTag = v, t.node
			fits := c.unify(&t, &x, true, true)
			c.caseNode, c.caseTag = 0, 0
			if !fits && c.unwrapFirst(tag, before, "a `case` is compared using `==`, which needs a value on each side", true) {
				continue
			}
			if !fits {
				c.report(diag.Diagnostic{
					Code:    diag.MismatchedTypes,
					Message: "this `case` is " + c.kindOf(before) + ", but the `switch` compares values of type `" + c.typeName(tag.typ) + "`",
					Primary: diag.Label{Span: c.span(v), Text: "this is " + c.kindOf(before)},
					Related: []diag.Label{{Span: c.span(n.B), Text: "this is `" + c.typeName(tag.typ) + "`"}},
					Notes:   []string{"each `case` is compared with the value of the `switch` using `==`, so they must be of one type"},
				})
				continue
			}
			if c.info.Conv[t.node] != kept {
				c.info.Tag[v] = c.info.Conv[t.node]
				c.info.Conv[t.node] = kept
			}
			if x.mode == modeInvalid || t.mode == modeInvalid {
				continue
			}
			if !T.Comparable(t.typ) {
				d := diag.Diagnostic{
					Code:    diag.NotComparable,
					Message: "this `case` is compared with `" + c.text(n.B) + "` using `==`, and values of type `" + c.typeName(t.typ) + "` cannot be compared",
					Primary: diag.Label{Span: c.span(v), Text: "this is " + c.kindOf(before)},
					Related: []diag.Label{{Span: c.span(n.B), Text: "this is " + c.kindOf(tag)}},
				}
				d.Notes, d.Help = c.noEquality(t.typ)
				c.report(d)
				continue
			}
			if key == "" {
				continue
			}
			if first, twice := seen[key]; twice {
				d := diag.Diagnostic{
					Code:    diag.DuplicateCase,
					Message: "the value " + shown + " appears in two cases of this `switch`",
					Primary: diag.Label{Span: c.span(v), Text: "this case can never be chosen"},
					Related: []diag.Label{{Span: c.span(first), Text: "the first case with this value"}},
					Notes:   []string{"the cases are tried in order, and the first that matches is taken"},
				}
				if c.tree.Text(first) != c.tree.Text(v) {
					// Two spellings of one value, as `0.1` and `0.10000000001` are in a
					// `float32`: say what they both are.
					d.Message = "`" + c.text(v) + "` is the value of an earlier case of this `switch`"
					d.Notes = append(d.Notes, "`"+c.text(first)+"` and `"+c.text(v)+"` are the same value of type `"+c.typeName(leaf)+"`: "+shown)
				}
				c.report(d)
				continue
			}
			seen[key] = v
		}
		c.open()
		outer := c.fallOK
		c.fallOK = 0
		if length := c.tree.ListLen(cn.B); length > 0 {
			last := c.tree.ListAt(cn.B, length-1)
			if c.tree.Node(last).Kind == syntax.NodeFallthrough {
				c.fallOK = last
				if i == cases-1 {
					c.report(diag.Diagnostic{
						Code:    diag.MisplacedBranch,
						Message: "`fallthrough` in the last clause of a `switch` has nowhere to go",
						Primary: diag.Label{Span: c.span(last), Text: "no clause follows this one"},
						Fixes:   []diag.Fix{{Span: c.lineOf(last), Replacement: "", Text: "remove it"}},
					})
				}
			}
		}
		c.stmtList(cn.B)
		c.fallOK = outer
		c.closeScope()
	}
	c.leaveTarget()
	c.closeScope()
}

// caseKey names the constant of a `case` together with the type it is compared as, so
// that two cases with one value are found also when the value is wrapped on its way:
// the `1` of `case 1` in a switch over an `int?`, or over an `any`. shown is the value
// alone, for the message. Both are empty for a case that is not a constant.
func (c *checker) caseKey(x operand, tag types.Type) (string, string, types.Type) {
	T := &c.info.Types
	if x.mode != modeConst {
		return "", "", types.Invalid
	}
	leaf := x.typ
	if T.IsUntyped(x.typ) {
		w := c.way(x, tag)
		if w.state != wayFound || w.leaf == types.Invalid {
			return "", "", types.Invalid
		}
		leaf = w.leaf
	}
	before := c.diags
	v, fits := c.represent(x.val, leaf, x.node)
	c.diags = before
	if !fits {
		return "", "", types.Invalid
	}
	return strconv.Itoa(int(leaf)) + " " + v.String(), v.String(), leaf
}

// lineOf returns the span of the whole line a statement stands on, with its line
// break, when the statement is alone on it. A fix that removes the statement removes
// that. Otherwise it is the span of the statement.
func (c *checker) lineOf(node int32) source.Span {
	span := c.span(node)
	text := c.tree.File.Text
	start, end := span.Start, span.End
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
		start--
	}
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	if (start == 0 || text[start-1] == '\n') && end < len(text) && text[end] == '\n' {
		return source.Span{Start: start, End: end + 1}
	}
	return span
}

// ---- Leaving a statement

// collectLabels finds the labels of a function body, which are in scope in all of it.
func (c *checker) collectLabels(node int32) {
	if node == 0 {
		return
	}
	n := c.tree.Node(node)
	// A statement can stand anywhere an expression can, in the block of an `or`: the
	// whole tree of the body is searched.
	if n.Kind == syntax.NodeLabeled {
		name := c.tree.Name(n.A)
		twice := false
		for _, l := range c.labels {
			if l.name == name {
				c.report(diag.Diagnostic{
					Code:    diag.Redeclared,
					Message: "label `" + name + "` is declared twice",
					Primary: diag.Label{Span: c.span(n.A), Text: "declared again here"},
					Related: []diag.Label{{Span: c.span(l.ident), Text: "first declared here"}},
					Notes:   []string{"a label can be declared only once in a function"},
				})
				twice = true
			}
		}
		if !twice {
			c.labels = append(c.labels, label{name: name, ident: n.A})
		}
	}
	for _, child := range c.tree.Children(node) {
		c.collectLabels(child)
	}
}

func (c *checker) branch(node int32) {
	n := c.tree.Node(node)
	word := "break"
	if n.Kind == syntax.NodeContinue {
		word = "continue"
	}
	leave := func(t target) {
		c.info.Aux[node] = t.node
		if n.Kind == syntax.NodeBreak {
			c.broken[t.node] = true
		}
	}
	if n.A == 0 {
		for i := len(c.targets) - 1; i >= 0; i-- {
			if n.Kind == syntax.NodeBreak || c.targets[i].loop {
				leave(c.targets[i])
				return
			}
		}
		d := diag.Diagnostic{
			Code:    diag.MisplacedBranch,
			Message: "`" + word + "` is not inside a loop",
			Primary: diag.Label{Span: n.Span, Text: "there is no loop here to go on with"},
		}
		if n.Kind == syntax.NodeBreak {
			d.Message = "`break` is not inside a loop or a `switch`"
			d.Primary.Text = "there is nothing here to leave"
			if c.fn >= 0 && len(c.info.Funcs[c.fn].Results) == 0 {
				d.Help = []string{"to leave the function, write `return`"}
			}
		}
		c.report(d)
		return
	}
	name := c.tree.Name(n.A)
	at := -1
	names := []string{}
	for i, l := range c.labels {
		names = append(names, l.name)
		if l.name == name {
			at = i
		}
	}
	if at < 0 {
		d := diag.Diagnostic{
			Code:    diag.UndefinedLabel,
			Message: "label `" + name + "` is not declared in this function",
			Primary: diag.Label{Span: c.span(n.A), Text: "no statement has this label"},
		}
		if similar, found := closest(name, names); found {
			d.Fixes = []diag.Fix{{Span: c.span(n.A), Replacement: similar, Text: "a label with a similar name exists"}}
			// The label that was most likely meant is not also reported as unused.
			for i, l := range c.labels {
				if l.name == similar {
					l.used = true
					c.labels[i] = l
				}
			}
		} else {
			d.Help = []string{"a label is written before a loop, as in `" + name + ":` on the line above `for`"}
		}
		c.report(d)
		return
	}
	l := c.labels[at]
	l.used = true
	c.labels[at] = l
	for i := len(c.targets) - 1; i >= 0; i-- {
		if c.targets[i].label != name {
			continue
		}
		if n.Kind == syntax.NodeContinue && !c.targets[i].loop {
			c.report(diag.Diagnostic{
				Code:    diag.MisplacedBranch,
				Message: "`continue` goes on with a loop, and label `" + name + "` names a `switch`",
				Primary: diag.Label{Span: c.span(n.A), Text: "not the label of a loop"},
				Related: []diag.Label{{Span: c.span(l.ident), Text: "`" + name + "` labels a `switch`"}},
			})
			return
		}
		leave(c.targets[i])
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.MisplacedBranch,
		Message: "`" + word + " " + name + "` is not inside the statement that `" + name + "` labels",
		Primary: diag.Label{Span: n.Span, Text: "outside the statement labelled `" + name + "`"},
		Related: []diag.Label{{Span: c.span(l.ident), Text: "`" + name + "` is declared here"}},
		Notes:   []string{"a label names the loop or `switch` written after it, and `" + word + "` can refer to it only from inside that statement"},
	})
}

// resultNode returns the node that declares result i of a function: its name, or its
// type when it has none.
func (c *checker) resultNode(fi int32, i int) int32 {
	if through := c.info.Funcs[fi].Through; through != 0 {
		return through
	}
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[fi].Decl).B)
	at := 0
	for g := 0; g < c.tree.ListLen(sig.B); g++ {
		group := c.tree.Node(c.tree.ListAt(sig.B, g))
		names := c.tree.ListLen(group.A)
		if names == 0 {
			if at == i {
				return group.B
			}
			at++
			continue
		}
		if i < at+names {
			return c.tree.ListAt(group.A, i-at)
		}
		at += names
	}
	return 0
}

// resultsSpan returns the span of the results in a function's signature.
func (c *checker) resultsSpan(fi int32) source.Span {
	sig := c.tree.Node(c.tree.Node(c.info.Funcs[fi].Decl).B)
	count := c.tree.ListLen(sig.B)
	return source.Span{Start: c.span(c.tree.ListAt(sig.B, 0)).Start, End: c.span(c.tree.ListAt(sig.B, count-1)).End}
}

func (c *checker) returnStmt(node int32) {
	T := &c.info.Types
	n := c.tree.Node(node)
	if c.fn < 0 {
		// In the `or` block of the value of a package variable.
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			x := c.expr(c.tree.ListAt(n.A, i))
			c.discard(&x)
		}
		c.report(diag.Diagnostic{
			Code:    diag.MisplacedBranch,
			Message: "`return` is used outside a function",
			Primary: diag.Label{Span: n.Span, Text: "there is no function here to return from"},
			Notes:   []string{"the value of a package variable is computed before `main` starts"},
			Help:    []string{"end the block with the value to use instead, or stop the program with `panic`"},
		})
		return
	}
	f := c.info.Funcs[c.fn]
	decl := c.tree.Node(f.Decl)
	count, results := c.tree.ListLen(n.A), len(f.Results)
	if f.Fails {
		c.returnResult(node)
		return
	}
	values := source.Span{}
	if count > 0 {
		values = source.Span{Start: c.span(c.tree.ListAt(n.A, 0)).Start, End: c.span(c.tree.ListAt(n.A, count-1)).End}
	}
	check := func() []operand {
		list := []operand{}
		for i := 0; i < count; i++ {
			x := c.expr(c.tree.ListAt(n.A, i))
			if x.mode != modeNone {
				// `none` is not asked for its type here: the number of values is the
				// mistake, and one mistake gets one message.
				c.single(&x)
				c.defaultType(&x)
			}
			list = append(list, x)
		}
		return list
	}
	switch {
	case count == 0 && results == 0:
	case count == 0:
		if c.info.Objects[f.Results[0]].Name != "" {
			return // the named results are returned as they stand
		}
		d := diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "this `return` gives no value, but `" + f.Name + "` returns " + plural(results, "value"),
			Primary: diag.Label{Span: n.Span, Text: "a value is missing"},
			Related: []diag.Label{{Span: c.resultsSpan(c.fn), Text: "`" + f.Name + "` promises this"}},
		}
		if rt := c.info.Objects[f.Results[0]].Type; results == 1 && c.info.Types.Kind(rt) == types.KindOptional {
			d.Primary.Text = "a value, or `none`, is missing"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.End, End: n.Span.End}, Replacement: " none", Text: "to return no value, say so with `none`"}}
		}
		c.report(d)
	case results == 0:
		list := check()
		d := diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "`" + f.Name + "` has no result, but this `return` gives " + plural(count, "value"),
			Primary: diag.Label{Span: values, Text: "unexpected"},
			Related: []diag.Label{{Span: c.span(decl.A), Text: "`" + f.Name + "` is declared here without a result"}},
		}
		entry := !f.Method && (f.Name == "main" || f.Name == "init")
		switch {
		case count == 1 && list[0].mode == modeNone:
			d.Primary.Text = "`none` is the absent value of an optional, and there is no result to be absent"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.Start + len("return"), End: values.End}, Replacement: "", Text: "to leave the function, write `return` alone"}}
		case count == 1 && list[0].mode != modeInvalid && !entry && (T.IsBasic(list[0].typ) || T.Kind(list[0].typ) == types.KindNamed):
			end := c.span(decl.B).End
			d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: " " + c.typeName(list[0].typ), Text: "declare the result"}}
		}
		c.report(d)
	case count == results:
		for i := 0; i < count; i++ {
			x := c.expr(c.tree.ListAt(n.A, i))
			context := "the result of `" + f.Name + "`"
			if results > 1 {
				context = "result " + strconv.Itoa(i+1) + " of `" + f.Name + "`"
			}
			c.assign(&x, c.info.Objects[f.Results[i]].Type, context, c.resultNode(c.fn, i))
			c.noWindow(x, "returned")
		}
	case count == 1:
		value := c.tree.ListAt(n.A, 0)
		x := c.expr(value)
		if x.mode == modeValue && T.Kind(x.typ) == types.KindTuple && T.Count(x.typ) == results {
			for i := 0; i < results; i++ {
				c.assignable(T.At(x.typ, i), c.info.Objects[f.Results[i]].Type, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", "result "+strconv.Itoa(i+1)+" of `"+f.Name+"`", c.resultNode(c.fn, i))
			}
			return
		}
		if x.mode == modeInvalid {
			return
		}
		gives := "1 value"
		if x.mode == modeValue && T.Kind(x.typ) == types.KindTuple {
			gives = strconv.Itoa(T.Count(x.typ)) + " values"
		} else {
			c.single(&x)
			c.defaultType(&x)
			if x.mode == modeInvalid {
				return
			}
		}
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "`" + f.Name + "` returns " + plural(results, "value") + ", but this `return` gives " + gives,
			Primary: diag.Label{Span: values, Text: gives},
			Related: []diag.Label{{Span: c.resultsSpan(c.fn), Text: "`" + f.Name + "` promises " + plural(results, "value")}},
		})
	default:
		check()
		c.report(diag.Diagnostic{
			Code:    diag.WrongResultCount,
			Message: "`" + f.Name + "` returns " + plural(results, "value") + ", but this `return` gives " + strconv.Itoa(count),
			Primary: diag.Label{Span: values, Text: plural(count, "value")},
			Related: []diag.Label{{Span: c.resultsSpan(c.fn), Text: "`" + f.Name + "` promises " + plural(results, "value")}},
		})
	}
}

// terminates reports whether a statement always leaves the function or never ends, by
// Go's rules for terminating statements. A function with results must end in one.
func (c *checker) terminates(node int32) bool {
	if node == 0 {
		return false
	}
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeReturn:
		return true
	case syntax.NodeExprStmt:
		call := c.info.Calls[c.strip(n.A)]
		return call.Kind == CallBuiltin && call.Builtin == BuiltinPanic
	case syntax.NodeBlock:
		length := c.tree.ListLen(n.A)
		return length > 0 && c.terminates(c.tree.ListAt(n.A, length-1))
	case syntax.NodeIf:
		return n.D != 0 && c.terminates(n.C) && c.terminates(n.D)
	case syntax.NodeFor:
		return n.B == 0 && !c.broken[node]
	case syntax.NodeLabeled:
		return c.terminates(n.B)
	case syntax.NodeSwitch:
		if c.broken[node] {
			return false
		}
		hasDefault := false
		for i := 0; i < c.tree.ListLen(n.C); i++ {
			clause := c.tree.Node(c.tree.ListAt(n.C, i))
			if clause.Flag&syntax.FlagDefault != 0 {
				hasDefault = true
			}
			length := c.tree.ListLen(clause.B)
			if length == 0 {
				return false
			}
			last := c.tree.ListAt(clause.B, length-1)
			if c.tree.Node(last).Kind != syntax.NodeFallthrough && !c.terminates(last) {
				return false
			}
		}
		return hasDefault
	case syntax.NodeTypeSwitch:
		// A type switch that covers every member of a union has a clause for every value.
		// One that does not was reported, and is taken to cover them here: the message
		// about the missing cases is the only one.
		if c.broken[node] || c.info.Aux[node] == 0 {
			return false
		}
		for i := 0; i < c.tree.ListLen(n.C); i++ {
			clause := c.tree.Node(c.tree.ListAt(n.C, i))
			length := c.tree.ListLen(clause.B)
			if length == 0 || !c.terminates(c.tree.ListAt(clause.B, length-1)) {
				return false
			}
		}
		return true
	}
	return false
}
