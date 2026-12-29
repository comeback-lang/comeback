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

func invalid() operand {
	return operand{mode: modeInvalid}
}

// strip removes the parentheses around an expression.
func (c *checker) strip(node int32) int32 {
	for node != 0 && c.tree.Node(node).Kind == syntax.NodeParen {
		node = c.tree.Node(node).A
	}
	return node
}

// address returns the constant that an expression names where a macro of a header of C
// declares it with an address for its value, and 0 for every other expression. What is
// read out of such a constant is a value of a raw pointer type, not a constant.
func (c *checker) address(node int32) int32 {
	obj := c.info.Ref[c.strip(node)]
	if obj == 0 || c.info.Objects[obj].Kind != ObjConst || !c.info.Types.IsRaw(c.info.Objects[obj].Type) {
		return 0
	}
	return obj
}

// bare removes the parentheses and the conversions around an expression: what is left
// says where its value comes from.
func (c *checker) bare(node int32) int32 {
	for node != 0 {
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeParen:
			node = n.A
		case n.Kind == syntax.NodeCall && c.info.Calls[node].Kind == CallConversion && c.tree.ListLen(n.B) == 1:
			node = c.tree.ListAt(n.B, 0)
		default:
			return node
		}
	}
	return node
}

// between finds a token written between two nodes, such as the operator of a binary
// expression. When it is not found the span of both nodes is returned.
func (c *checker) between(from int32, to int32, text string) source.Span {
	start, end := c.span(from).End, c.span(to).Start
	src := c.tree.File.Text
	if start <= end && end <= len(src) {
		if at := strings.Index(src[start:end], text); at >= 0 {
			return source.Span{Start: start + at, End: start + at + len(text)}
		}
	}
	return source.Span{Start: c.span(from).Start, End: c.span(to).End}
}

// expr checks an expression and records what it learned about it.
func (c *checker) expr(node int32) operand {
	if len(c.readAs) > 0 {
		if x, ok := c.readAs[node]; ok {
			delete(c.readAs, node)
			return x
		}
	}
	c.qualify(node)
	x := c.exprNode(node)
	x.node = node
	if x.mode == modeInvalid || x.mode == modeNoValue || x.mode == modeBuiltin || x.mode == modeNone {
		x.typ = types.Invalid
	}
	if x.typ != types.Invalid && x.mode != modeType && c.info.Types.IsConstraintOnly(x.typ) {
		// A value of a type that is a constraint only. There is none: the mistake is
		// reported where the type is written, and nothing more is said of the value.
		x = invalid()
		x.node = node
	}
	if x.typ != types.Invalid && c.info.Types.GivenUp(x.typ) {
		// So is a value of a type that could not be made: its fields and its elements
		// are not known.
		x = invalid()
		x.node = node
	}
	c.info.TypeOf[node] = x.typ
	if x.mode == modeConst {
		c.info.ValueOf[node] = x.val
	}
	return x
}

func (c *checker) exprNode(node int32) operand {
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		if len(c.madeNames) > 0 {
			if g, ok := c.madeNames[node]; ok {
				return c.givenName(node, g)
			}
		}
		return c.ident(node)
	case syntax.NodeInt:
		v, ok := constant.ParseInt(c.tree.Text(node))
		if !ok {
			c.report(diag.Diagnostic{
				Code:    diag.ConstantOverflow,
				Message: "this integer constant is too large",
				Primary: diag.Label{Span: n.Span, Text: "needs more than " + strconv.Itoa(constant.Bits) + " bits"},
				Notes:   []string{"integer constants are exact up to " + strconv.Itoa(constant.Bits) + " bits in this compiler"},
			})
			return invalid()
		}
		return operand{mode: modeConst, typ: types.UntypedInt, val: constant.MakeInt(v)}
	case syntax.NodeFloat:
		f, ok := constant.ParseFloat(c.tree.Text(node))
		if !ok {
			c.report(diag.Diagnostic{
				Code:    diag.ConstantOverflow,
				Message: "this floating point constant is too large",
				Primary: diag.Label{Span: n.Span, Text: "larger than a `float64` can hold"},
				Notes:   []string{"floating point constants are held as `float64` in this compiler, whose largest value is about 1.8e308"},
			})
			return invalid()
		}
		return operand{mode: modeConst, typ: types.UntypedFloat, val: constant.MakeFloat(f)}
	case syntax.NodeRune:
		text, err := strconv.Unquote(c.tree.Text(node))
		runes := []rune(text)
		if err != nil || len(runes) != 1 {
			return invalid() // the lexer reported it
		}
		return operand{mode: modeConst, typ: types.UntypedRune, val: constant.MakeInt(constant.FromInt64(int64(runes[0])))}
	case syntax.NodeString:
		text, err := strconv.Unquote(c.tree.Text(node))
		if err != nil {
			return invalid() // the lexer reported it
		}
		return operand{mode: modeConst, typ: types.UntypedString, val: constant.MakeString(text)}
	case syntax.NodeParen:
		return c.expr(n.A)
	case syntax.NodeUnary:
		return c.unary(node)
	case syntax.NodeGoValue:
		return c.goValue(node)
	case syntax.NodeBinary:
		if n.Op == syntax.Equal || n.Op == syntax.NotEqual {
			// `x.(T) == none` asks whether x is a T, and x keeps what it holds.
			a, b := c.strip(n.A), c.strip(n.B)
			if c.tree.Node(a).Kind == syntax.NodeTypeAssert && c.namesNone(b) {
				c.askedOf = a
			}
			if c.tree.Node(b).Kind == syntax.NodeTypeAssert && c.namesNone(a) {
				c.askedOf = b
			}
		}
		if (n.Op == syntax.Equal || n.Op == syntax.NotEqual) && c.namesNone(c.strip(n.B)) {
			c.opens = c.strip(n.A)
		}
		nilAt := int32(0)
		switch {
		case n.Op == syntax.LogicalAnd || n.Op == syntax.LogicalOr:
			c.ask(n.A, askWhether, 0)
			c.ask(n.B, askWhether, 0)
		case (n.Op == syntax.Equal || n.Op == syntax.NotEqual) && c.isNil(c.strip(n.B)):
			nilAt = n.B
			c.ask(n.A, askNil, nilAt)
		}
		before := len(c.diags)
		if asks := n.Op == syntax.Equal || n.Op == syntax.NotEqual; asks && (c.isNil(c.strip(n.B)) || c.namesNone(c.strip(n.B))) {
			// A `once func` that is asked whether it is there: the message on the
			// comparison says that it always is.
			c.onceArg = c.strip(n.A)
		}
		if n.Op == syntax.Equal || n.Op == syntax.NotEqual {
			c.onlyLooks(n.A) // a comparison reads its operands
		}
		x := c.expr(n.A)
		c.onceArg, c.partRead = 0, 0
		if nilAt != 0 && x.mode == modeInvalid && len(c.diags) == before+1 && c.diags[before].Code == diag.LentNotOpened {
			return x // the message on the call names `nil` too
		}
		if (n.Op == syntax.Equal || n.Op == syntax.NotEqual) && c.namesNone(c.strip(n.A)) {
			c.opens = c.strip(n.B)
		}
		if asks := n.Op == syntax.Equal || n.Op == syntax.NotEqual; asks && (c.isNil(c.strip(n.A)) || c.namesNone(c.strip(n.A))) {
			c.onceArg = c.strip(n.B)
		}
		if n.Op == syntax.Equal || n.Op == syntax.NotEqual {
			c.onlyLooks(n.B)
		}
		y := c.expr(n.B)
		c.askedOf, c.opens, c.onceArg, c.partRead = 0, 0, 0, 0
		if (n.Op == syntax.Equal || n.Op == syntax.NotEqual) && (x.mode == modeNone || y.mode == modeNone) {
			return c.compareNone(node, x, y)
		}
		if n.Op == syntax.Equal || n.Op == syntax.NotEqual {
			if z, ok := c.cursorsCompared(node, x, y); ok {
				return z
			}
			c.nilCompared(node, x, n.B, n.Op == syntax.Equal)
			c.nilCompared(node, y, n.A, n.Op == syntax.Equal)
		}
		c.single(&x)
		c.single(&y)
		if n.Op == syntax.Shl || n.Op == syntax.Shr {
			return c.shift(node, n.Op, x, y)
		}
		return c.binaryOp(node, n.Op, x, y)
	case syntax.NodeCall:
		wanted, as, what := c.forNode, c.forType, c.forWhat
		x := c.call(node)
		c.forNode, c.forType, c.forWhat = wanted, as, what
		return x
	case syntax.NodePart:
		return c.part(node)
	case syntax.NodeSelector:
		return c.selector(node)
	case syntax.NodeIndex:
		return c.index(node)
	case syntax.NodeSlice:
		return c.sliceExpr(node)
	case syntax.NodeCompositeLit:
		// What the parts are needed for is not what the whole is needed for.
		wanted, as, what := c.forNode, c.forType, c.forWhat
		x := c.composite(node, types.Invalid)
		c.forNode, c.forType, c.forWhat = wanted, as, what
		return x
	case syntax.NodeArrayType, syntax.NodeSliceType, syntax.NodeMapType, syntax.NodeChanType, syntax.NodeStructType:
		t := c.typ(node)
		if t == types.Invalid {
			return invalid()
		}
		return operand{mode: modeType, typ: t}
	case syntax.NodeFuncLit:
		return c.funcLit(node)
	case syntax.NodeInstance:
		return c.instanceExpr(node)
	case syntax.NodeOptionalType, syntax.NodeResultType, syntax.NodeInterfaceType, syntax.NodePointerType, syntax.NodeSharedType, syntax.NodeFuncType:
		if n.Kind == syntax.NodeOptionalType && c.questionOnValue(node) || n.Kind == syntax.NodeSharedType && c.sharedOnValue(node) {
			return invalid()
		}
		t := c.typ(node)
		if t == types.Invalid {
			return invalid()
		}
		return operand{mode: modeType, typ: t}
	case syntax.NodeOr:
		return c.orExpr(node)
	case syntax.NodeTypeAssert:
		return c.typeAssert(node)
	case syntax.NodeKeyValue:
		c.report(diag.Diagnostic{
			Code:    diag.InvalidLiteral,
			Message: "`key: value` can only be written inside a composite literal",
			Primary: diag.Label{Span: n.Span, Text: "there is no literal around this"},
		})
		c.expr(n.B)
	}
	return invalid()
}

// ident checks a name used as an expression.
func (c *checker) ident(node int32) operand {
	name := c.tree.Name(node)
	if name == "_" {
		c.report(diag.Diagnostic{
			Code:    diag.BlankValue,
			Message: "`_` has no value",
			Primary: diag.Label{Span: c.span(node), Text: "`_` can only be assigned to"},
			Notes:   []string{"the blank name `_` takes a value and drops it; nothing can be read from it"},
		})
		return invalid()
	}
	obj := c.lookup(name)
	if obj == 0 {
		if name == "iota" && c.iotaOK {
			return operand{mode: modeConst, typ: types.UntypedInt, val: constant.MakeInt(constant.FromInt64(c.iota))}
		}
		c.undefined(node)
		return invalid()
	}
	c.info.Ref[node] = obj
	if o := c.info.Objects[obj]; o.Ident != 0 && o.state == unresolved && o.Func == -1 {
		c.resolve(obj)
		if c.countCycle != 0 {
			c.countsOnItself(node, obj)
		}
	}
	o := c.info.Objects[obj]
	if o.state == resolving {
		c.selfReference(node, obj)
		return invalid()
	}
	switch o.Kind {
	case ObjPackage:
		c.packageAsValue(node, obj)
		return invalid()
	case ObjConst:
		if o.Type == types.Invalid {
			return invalid()
		}
		if o.member != 0 {
			// What is done with the member asks what its enum is.
			c.resolveNamed(o.Type)
		}
		if c.info.Types.IsRaw(o.Type) {
			// A macro of a header stands for an address. No other constant is computed from it.
			c.info.ValueOf[node] = o.Value
			return operand{mode: modeValue, typ: o.Type}
		}
		return operand{mode: modeConst, typ: o.Type, val: o.Value}
	case ObjVar:
		if o.Func == -1 {
			c.use(obj)
		} else if node != c.skipUse || o.Window {
			c.info.Objects[obj].Used = true
		}
		if node != c.skipUse && c.ofCopy(obj) {
			c.recvReads = append(c.recvReads, node)
			// A function literal reads when it is called, wherever it is written.
			c.recvKept = c.recvKept || c.fn >= 0 && c.info.Funcs[c.fn].Lit && c.info.Objects[obj].Func != c.fn
		}
		if o.Type == types.Invalid {
			return invalid()
		}
		if c.lentOnce(obj) && !toCall(c.usedAs(node)) && c.onceArg != node && !c.partOfCb(node) {
			c.onceKept(node, obj)
			return invalid()
		}
		x := operand{mode: modeVar, typ: o.Type, root: obj, window: o.Window, ro: o.Window && o.ReadOnly, reach: reachWhole}
		if o.Borrow {
			x.reach = reachInside
		}
		if o.Lit != 0 {
			// A local that holds a function literal: the literal borrows what it
			// captured for as long as the local is only called, or lent to a call.
			// A local of a type that is no function type, such as an optional, is
			// lent as a value and not as a function: what reads it may keep it.
			if use := c.usedAs(node); use != useCalled && !(use == useLent && c.info.Types.Under(o.Type) == types.KindFunc) {
				how := c.escapeHow
				if c.varArg != 0 && c.varArg == c.strip(node) && how == "" {
					c.escapeHow = "`" + o.Name + "` is lent as the variable that holds it here, and the function may take the function literal out of it: so the literal owns what it captures"
				}
				c.escapeBy(o.Lit-1, node, use == useReturned)
				c.escapeHow = how
			}
		}
		if o.Bound != 0 {
			if use := c.usedAs(node); use != useCalled && !(use == useLent && c.info.Types.Under(o.Type) == types.KindFunc) {
				c.unbind(obj, node)
			}
		}
		if o.Param && o.Mode != types.ModeSink && !o.Whole && c.info.Types.Under(o.Type) == types.KindSlice {
			// A slice the caller lent is a window: one to read through in the default
			// mode, and one to write through for `inout`. One that is declared `inout
			// var` is the caller's variable, which owns its slice.
			x.window, x.lent, x.ro = true, obj, o.Mode == types.ModeDefault
		}
		if len(o.Lenders) > 0 {
			// A variable that holds a function value which borrows.
			x.lenders = o.Lenders
			x.node = node
			c.carriedAt(node, &x, c.usedAs(node))
			if x.mode == modeInvalid {
				return invalid()
			}
		}
		return x
	case ObjType:
		if o.Type == types.Invalid {
			return invalid()
		}
		if o.generic != 0 {
			c.bareType(node, obj)
			return invalid()
		}
		c.names(o.Type)
		if c.info.Types.IsConstraintOnly(o.Type) {
			c.constraintAsType(node, o.Type)
			return invalid()
		}
		return operand{mode: modeType, typ: o.Type}
	case ObjFunc:
		c.use(obj)
		if o.Func >= 0 && (c.info.Funcs[o.Func].Extern || c.info.Funcs[o.Func].Called) && o.Type != types.Invalid && !toCall(c.usedAs(node)) {
			// Where it is not called it is the address of the function of C. The type of
			// one is made only there: a program that has none in its text has none.
			return operand{mode: modeFunc, typ: c.info.Types.CFunc(o.Type), obj: obj}
		}
		return operand{mode: modeFunc, typ: o.Type, obj: obj}
	case ObjBuiltin:
		return operand{mode: modeBuiltin, obj: obj}
	case ObjAbsent:
		return operand{mode: modeNone}
	case ObjGeneric:
		c.bareGeneric(node, obj, false)
	}
	return invalid()
}

// selfReference reports a declaration that needs itself.
func (c *checker) selfReference(use int32, obj int32) {
	o := c.info.Objects[obj]
	if c.circleOfEnum(obj) {
		return
	}
	d := diag.Diagnostic{
		Code:    diag.InitCycle,
		Message: "`" + o.Name + "` is defined in terms of itself",
		Primary: diag.Label{Span: c.span(use), Text: "`" + o.Name + "` is used here, inside its own declaration"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
	}
	switch o.Kind {
	case ObjType:
		if _, enum := c.enums[obj]; enum {
			d.Primary.Text = "`" + o.Name + "` is used here, while the values of its members are computed"
			d.Notes = []string{"a closed enum is complete when the value of every member is known; until then it is the type of no value, so the value of a member cannot need one"}
		}
	case ObjConst:
		d.Notes = []string{"the value of a constant must be known before the constant is used"}
	case ObjVar:
		d.Notes = []string{"the type of `" + o.Name + "` comes from its value, and its value needs the type of `" + o.Name + "`"}
		d.Help = []string{"write the type in the declaration, as in `var " + o.Name + " int = ...`"}
	}
	c.report(d)
}

// ---- What an operand is, in words

// kindOf names the type of an operand for a message: the type in backquotes, or a
// phrase for an untyped constant.
func (c *checker) kindOf(x operand) string {
	switch x.typ {
	case types.UntypedBool:
		return "a boolean"
	case types.UntypedInt:
		return "an integer constant"
	case types.UntypedRune:
		return "a character constant"
	case types.UntypedFloat:
		return "a floating point constant"
	case types.UntypedString:
		return "a string"
	case types.UntypedNull:
		return "the null pointer"
	}
	return "`" + c.typeName(x.typ) + "`"
}

// describe says what an operand is, to follow "is": "a string", "of type `int`".
func (c *checker) describe(x operand) string {
	if c.info.Types.IsUntyped(x.typ) {
		return c.kindOf(x)
	}
	return "of type `" + c.typeName(x.typ) + "`"
}

// ---- One value

// noValue reports a call that stands where a value is needed.
func (c *checker) noValue(node int32, consequence string) {
	node = c.strip(node)
	call := c.tree.Node(node)
	name := c.text(call.A)
	d := diag.Diagnostic{
		Code:    diag.NoValue,
		Message: "`" + name + "` does not return a value",
		Primary: diag.Label{Span: call.Span, Text: "this call produces no value, " + consequence},
		Help:    []string{"call `" + name + "` in a statement of its own"},
	}
	if call.Kind == syntax.NodeOr {
		// What handles the error goes with the call.
		d.Primary.Text = "this produces no value, " + consequence
		d.Help = []string{"write `" + c.text(node) + "` as a statement of its own"}
	}
	target := c.info.Calls[node]
	switch target.Kind {
	case CallFunc, CallMethod, CallInterface:
		if decl := c.info.Funcs[target.Func].Decl; decl != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "`" + name + "` is declared here without a result"}}
		}
	case CallBuiltin:
		switch target.Builtin {
		case BuiltinPrint, BuiltinPrintln:
			d.Notes = []string{"the builtin `" + name + "` writes its arguments to standard output and returns nothing"}
		default:
			d.Notes = []string{"the builtin `" + name + "` returns nothing"}
			if target.Builtin >= BuiltinAddr {
				// A function of a package that cb holds, named with its package.
				d.Notes = []string{"`" + name + "` stores a value and returns nothing"}
			}
		}
	}
	c.yieldsNothing(&d, call)
	c.report(d)
}

// single makes sure an operand is one value. Anything else is reported, and the operand
// becomes invalid.
func (c *checker) single(x *operand) {
	T := &c.info.Types
	switch x.mode {
	case modeInvalid, modeConst, modeVar:
		return
	case modeValue:
		if T.Kind(x.typ) != types.KindTuple {
			return
		}
		c.report(diag.Diagnostic{
			Code:    diag.MultipleValues,
			Message: "`" + c.text(x.node) + "` returns " + strconv.Itoa(T.Count(x.typ)) + " values, and one is needed here",
			Primary: diag.Label{Span: c.span(x.node), Text: "this call yields " + strconv.Itoa(T.Count(x.typ)) + " values: `" + c.typeName(x.typ) + "`"},
			Help:    []string{"take the values apart first, as in `" + c.namesFor(T.Count(x.typ)) + " := " + c.text(x.node) + "`"},
		})
	case modeNoValue:
		c.noValue(x.node, "but a value is needed here")
	case modeType:
		help := "to make a value of this type, convert one, as in `" + c.text(x.node) + "(x)`, or write a literal"
		if T.IsCell(x.typ) {
			// A cell has no literal, and nothing converts to one: it is made around the
			// value it starts with.
			help = "a cell is made around the value it starts with, as in `" + c.text(x.node) + "(v)`"
			if T.IsRoom(x.typ) {
				help = "a room starts empty, and is made with empty parentheses: `" + c.text(x.node) + "()`"
			}
		}
		if n := c.tree.Node(c.strip(x.node)); n.Kind == syntax.NodeCall && c.sharedCallee(n.A) {
			help = "`shared` makes a shared value of a value, and `" + c.typeName(T.Elem(T.Underlying(x.typ))) + "` is a type: write the value that is shared there"
		}
		c.report(diag.Diagnostic{
			Code:    diag.TypeNotValue,
			Message: "`" + c.text(x.node) + "` is a type, not a value",
			Primary: diag.Label{Span: c.span(x.node), Text: "a value is needed here"},
			Help:    []string{help},
		})
	case modeBuiltin:
		name := c.info.Objects[x.obj].Name
		if c.info.Objects[x.obj].Builtin >= BuiltinAddr {
			// A function of a package that cb holds, named as the file names it.
			name = c.text(x.node)
			c.report(diag.Diagnostic{
				Code:    diag.InvalidOperation,
				Message: "`" + name + "` can only be called",
				Primary: diag.Label{Span: c.span(x.node), Text: "`" + name + "` is not called here"},
				Notes:   []string{"the compiler knows this function and checks each call of it by rules of its own, so it is not a value: it cannot be stored or passed"},
				Help:    []string{"to pass it on, write a function literal that calls it"},
			})
			break
		}
		d := diag.Diagnostic{
			Code:    diag.InvalidOperation,
			Message: "the builtin `" + name + "` can only be called",
			Primary: diag.Label{Span: c.span(x.node), Text: "`" + name + "` is not called here"},
			Notes:   []string{"a builtin function is not a value: it cannot be stored or passed"},
		}
		if name == "shared" {
			d.Help = []string{"to share a value, write it in parentheses, with no `&`: `shared(value)`"}
		}
		c.report(d)
	case modeFunc:
		c.funcValue(x)
		return
	case modeMethod:
		c.report(diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "methods used as values are not supported yet",
			Primary: diag.Label{Span: c.span(x.node), Text: "`" + c.text(x.node) + "` is a method, and it is not called here"},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		})
	case modeNone:
		c.noType(*x)
	case modeMapEntry:
		// Reading `m[k]` yields an optional, because the key may be missing.
		if T.IsCopy(x.typ) {
			c.entryOptional(x)
			*x = operand{mode: modeValue, typ: x.typ, node: x.node}
			return
		}
		c.entryMoved(*x, false, false)
	}
	x.mode = modeInvalid
	c.info.TypeOf[x.node] = types.Invalid
}

// ---- Untyped constants

// limits says which values an integer type holds.
func (c *checker) limits(t types.Type) string {
	T := &c.info.Types
	bits := T.Bits(t)
	one := constant.FromUint64(1)
	if T.IsUnsigned(t) {
		top, _ := constant.Shl(one, uint(bits))
		top, _ = constant.Sub(top, one)
		return "`" + c.typeName(t) + "` holds whole numbers from 0 to " + top.String()
	}
	top, _ := constant.Shl(one, uint(bits-1))
	low := constant.Neg(top)
	top, _ = constant.Sub(top, one)
	return "`" + c.typeName(t) + "` holds whole numbers from " + low.String() + " to " + top.String()
}

// represent returns a constant as a value of the given type. A value the type cannot
// hold is reported.
func (c *checker) represent(val constant.Value, target types.Type, node int32) (constant.Value, bool) {
	T := &c.info.Types
	if T.Under(target) == types.KindParam {
		return c.representEach(val, target, node)
	}
	switch {
	case T.IsRaw(target):
		// The null pointer, which is the one constant of a raw pointer type.
		return val, val.Kind == constant.Integer
	case T.IsBoolean(target):
		return val, val.Kind == constant.Bool
	case T.IsString(target):
		return val, val.Kind == constant.String
	case c.isEnum(target):
		// An untyped constant meets a closed enum only as the value of a member.
		if val.Kind != constant.Integer && val.Kind != constant.Float {
			return val, false
		}
		if i, whole := constant.ToInt(val); whole {
			if _, ok := c.memberOf(target, i); ok {
				return constant.MakeInt(i), true
			}
		}
		c.noSuchMember(node, val.String(), target)
		return val, false
	case T.IsInteger(target):
		if val.Kind != constant.Integer && val.Kind != constant.Float {
			return val, false
		}
		i, whole := constant.ToInt(val)
		if !whole {
			c.report(diag.Diagnostic{
				Code:    diag.ConstantTruncated,
				Message: "the constant `" + val.String() + "` is not a whole number, and `" + c.typeName(target) + "` holds only whole numbers",
				Primary: diag.Label{Span: c.span(node), Text: "this would lose its fraction"},
				Notes:   []string{"a constant is never rounded silently; a value computed when the program runs can be converted, and then the fraction is cut off"},
			})
			return val, false
		}
		if T.IsUntyped(target) {
			return constant.MakeInt(i), true
		}
		if !i.Fits(T.Bits(target), !T.IsUnsigned(target)) {
			c.report(diag.Diagnostic{
				Code:    diag.ConstantOverflow,
				Message: "the constant `" + i.String() + "` does not fit in `" + c.typeName(target) + "`",
				Primary: diag.Label{Span: c.span(node), Text: "`" + c.typeName(target) + "` cannot hold " + i.String()},
				Notes:   []string{c.limits(target)},
			})
			return val, false
		}
		return constant.MakeInt(i), true
	case T.IsFloat(target):
		if val.Kind != constant.Integer && val.Kind != constant.Float {
			return val, false
		}
		f := constant.ToFloat(val)
		if T.Under(target) == types.KindFloat32 {
			// What is still exact is rounded once, to the float32: an integer, and a
			// literal, whose text is at hand. Anything else was rounded to a float64
			// when it was computed.
			r, ok := constant.Round32(f)
			inner, negative := c.strip(node), false
			if in := c.tree.Node(inner); node != 0 && in.Kind == syntax.NodeUnary && in.Op == syntax.Sub {
				inner, negative = c.strip(in.A), true
			}
			switch {
			case val.Kind == constant.Integer:
				r, ok = val.I.Float32()
			case node != 0 && c.tree.Node(inner).Kind == syntax.NodeFloat:
				r, ok = constant.ParseFloat32(c.tree.Text(inner))
				if negative {
					r = -r
				}
			}
			if !ok {
				c.report(diag.Diagnostic{
					Code:    diag.ConstantOverflow,
					Message: "the constant `" + val.String() + "` does not fit in `" + c.typeName(target) + "`",
					Primary: diag.Label{Span: c.span(node), Text: "larger than a `float32` can hold"},
					Notes:   []string{"the largest `float32` is about 3.4e38"},
				})
				return val, false
			}
			f = r
		}
		return constant.MakeFloat(f), true
	}
	return val, false
}

// representEach checks a constant that is used as a value of a type parameter: it must
// be a value of every type the parameter may stand for. The constant keeps the value
// it has: which type it becomes is known for each instance.
func (c *checker) representEach(val constant.Value, target types.Type, node int32) (constant.Value, bool) {
	T := &c.info.Types
	set, known := T.StandsFor(target)
	if !known {
		return val, false
	}
	name := c.typeName(target)
	for _, each := range set {
		before := c.diags
		_, ok := c.represent(val, each, node)
		c.diags = before
		if ok {
			continue
		}
		d := diag.Diagnostic{
			Code:    diag.ConstantOverflow,
			Message: "the constant `" + val.String() + "` is no value of `" + c.typeName(each) + "`, which `" + name + "` may stand for",
			Primary: diag.Label{Span: c.span(node), Text: "used as " + c.a(target)},
			Notes:   []string{"a constant that is used as " + c.a(target) + " must be a value of every type that `" + name + "` may stand for: the function is compiled for each of them"},
		}
		if T.IsInteger(each) && !T.IsUntyped(each) && (val.Kind == constant.Integer || val.Kind == constant.Float) {
			if _, whole := constant.ToInt(val); whole {
				d.Notes = append(d.Notes, c.limits(each))
			} else {
				d.Notes = append(d.Notes, "`"+c.typeName(each)+"` holds only whole numbers, and a constant is never rounded silently")
			}
		}
		if p := T.Underlying(target); T.Decl(p) != 0 {
			d.Related = []diag.Label{{Span: c.span(T.Decl(p)), Text: "`" + c.typeName(p) + "` is declared here, with the constraint `" + c.constraintName(T.ParamConstraint(p)) + "`"}}
		}
		c.report(d)
		return val, false
	}
	return val, true
}

// convertUntyped gives an untyped operand a type. It returns false when the operand is
// not the kind of value the type holds, and leaves the report to the caller. A constant
// that is the right kind but does not fit is reported here, and the operand becomes
// invalid.
func (c *checker) convertUntyped(x *operand, target types.Type) bool {
	T := &c.info.Types
	if x.mode == modeInvalid || !T.IsUntyped(x.typ) || target == types.Invalid || T.IsUntyped(target) {
		return true
	}
	numeric := false
	switch x.typ {
	case types.UntypedBool:
		if !T.IsBoolean(target) {
			return false
		}
	case types.UntypedString:
		if !T.IsString(target) {
			return false
		}
	case types.UntypedNull:
		if !T.IsRaw(target) {
			return false
		}
	default:
		numeric = true
		if !T.IsNumeric(target) && !c.isEnum(target) {
			return false
		}
	}
	if !c.operands && c.constantElsewhere(x.node, target) {
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return true
	}
	if x.mode == modeConst {
		v, ok := c.represent(x.val, target, x.node)
		if !ok {
			x.mode = modeInvalid
			c.info.TypeOf[x.node] = types.Invalid
			return true
		}
		x.val, x.typ = v, target
		c.info.TypeOf[x.node] = target
		c.info.ValueOf[x.node] = v
		if T.IsParam(target) {
			// No constant any more: what it is as a value is known for each instance,
			// so what is computed from it is computed when the program runs.
			x.mode = modeValue
			x.known = true
		}
		return true
	}
	// A value computed when the program runs that has no type yet: the result of a
	// comparison, or a constant shifted by a count that is not constant.
	if numeric && !T.IsInteger(target) {
		c.report(diag.Diagnostic{
			Code:    diag.InvalidShift,
			Message: "a shift cannot produce " + c.a(target),
			Primary: diag.Label{Span: c.span(x.node), Text: "this shift is used as " + c.a(target)},
			Notes:   []string{"a constant that is shifted by a count known only when the program runs takes its type from where the result is used, and only integers can be shifted"},
			Help:    []string{"give the shifted value an integer type, as in `int(1) << n`, and convert the result"},
		})
		x.mode = modeInvalid
		c.info.TypeOf[x.node] = types.Invalid
		return true
	}
	c.finalize(x.node, target)
	x.typ = target
	return true
}

// finalize records the type that an untyped expression computed at run time finally
// takes, in the expression and in its operands.
func (c *checker) finalize(node int32, target types.Type) {
	T := &c.info.Types
	if !T.IsUntyped(c.info.TypeOf[node]) {
		return
	}
	c.info.TypeOf[node] = target
	if c.info.ValueOf[node].Kind != constant.Unknown {
		if v, ok := c.represent(c.info.ValueOf[node], target, node); ok {
			c.info.ValueOf[node] = v
		}
		return
	}
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeParen, syntax.NodeUnary:
		c.finalize(n.A, target)
	case syntax.NodeBinary:
		switch {
		case isComparison(n.Op):
			// Its operands got their types when the comparison was checked.
		case n.Op == syntax.Shl || n.Op == syntax.Shr:
			c.finalize(n.A, target)
		default:
			c.finalize(n.A, target)
			c.finalize(n.B, target)
		}
	}
}

// defaultType gives an untyped operand the type it has when nothing asks for another:
// `int` for an integer constant, and so on.
func (c *checker) defaultType(x *operand) {
	if x.mode != modeInvalid && x.typ == types.UntypedNull {
		c.nullAlone(x.node)
		x.mode = modeInvalid
		return
	}
	if x.mode != modeInvalid && c.info.Types.IsUntyped(x.typ) {
		c.convertUntyped(x, c.info.Types.Default(x.typ))
	}
}

// ---- Assignability

// fits reports whether a value of the type v is stored where a target type is asked for.
func (c *checker) fits(v types.Type, target types.Type) bool {
	return c.way(typed(v), target).state == wayFound
}

// wrongType reports a value that does not have the type its place needs.
func (c *checker) wrongType(node int32, found string, is string, target types.Type, context string, decl int32, fix bool) {
	// A function that promises can stand where a `mutating func` is asked for, so the
	// word plays no part in what is wrong with this value, and this parameter has it
	// without having been written with it: the type is named as written.
	target = c.namedAsWritten(target, decl, c.info.TypeOf[c.strip(node)])
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(node) + "` is " + is + ", but " + context + " is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "expected `" + c.typeName(target) + "`, found " + found},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	twins := c.twins(&d, c.info.TypeOf[node], target, c.asArgument && c.tree.Node(c.strip(node)).Kind != syntax.NodeFuncLit)
	if !twins && c.rawWanted(&d, node, c.info.TypeOf[c.strip(node)], target) {
		c.report(d)
		return
	}
	if !twins {
		c.wordWritten(&d, node, target)
		c.onlyTheWord(&d, node, target)
		if lit := c.tree.Node(c.strip(node)); lit.Kind == syntax.NodeFuncLit {
			c.namedShared(&d.Notes, lit.B)
		}
		if c.clausesApart(&d, node, target) {
			return
		}
		if c.givenToSync(&d, node, target, decl) || c.stillToCome(&d, node, c.info.TypeOf[c.strip(node)], func(elem types.Type) bool { return c.fits(elem, target) }) {
			c.report(d)
			return
		}
	}
	switch T := &c.info.Types; {
	case twins:
	case T.IsUnion(target):
		d.Notes = []string{c.a(target) + " holds exactly one of: " + c.members(target)}
	case T.Under(target) == types.KindResult && T.Kind(T.Value(target)) != types.KindTuple:
		d.Notes = []string{c.a(target) + " takes " + c.a(T.Value(target)) + " as its value, or " + c.a(T.Err(target)) + " as its error"}
	case T.Under(target) == types.KindResult:
		d.Notes = []string{"one value can only be the error here: " + c.a(T.Err(target))}
	case c.oneWay(c.info.TypeOf[node], target):
		d.Notes = []string{oneWayOnly}
	}
	switch {
	case c.cursorWanted(&d, node, target):
		// A cursor where a Ref is stored, or where the value is asked for.
	case c.cursorAsked(&d, node, target):
		// A Ref where a cursor is asked for.
	case c.refWanted(&d, node, target):
		// A number where a Ref of an arena is asked for.
	case c.sharedWanted(&d, node, target):
		// A shared value where the value is asked for, or the other way round.
	case c.ownerWanted(&d, node, target):
		// A view where the program has a value that owns its data.
	case fix && c.notOurs(&d, c.info.TypeOf[c.strip(node)], target):
		// The conversion is another package's to write.
	case twins && fix:
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(target) + "(" + c.tree.Text(node) + ")", Text: "the two types are built alike: convert the value"}}
	case c.constantInUnion(&d, node, target, c.info.Types.IsUntyped(c.info.TypeOf[c.strip(node)])):
		// A constant with no type where a union that lists closed enums is expected.
	case c.enumWanted(&d, c.info.TypeOf[c.strip(node)], target, node):
		// A number where a member is expected, or a member where a float is.
	case fix && c.isEnum(c.info.TypeOf[c.strip(node)]):
		d.Notes = []string{"a closed enum is no integer: its values are names from a fixed set, and a member has a number only as what it is stored as"}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(target) + "(" + c.tree.Text(node) + ")", Text: "convert the member to its number"}}
	case fix && c.tree.Node(c.strip(node)).Kind == syntax.NodeBinary:
		// Converting the result and converting the operands are both reasonable, and
		// they differ when the operation loses precision: say so instead of choosing.
		d.Notes = []string{"comeback, like Go, never converts between types by itself"}
		d.Help = []string{"to convert the result, write `" + c.typeName(target) + "(" + c.text(node) + ")`; to compute in `" + c.typeName(target) + "`, convert the operands instead"}
	case fix:
		d.Notes = []string{"comeback, like Go, never converts between types by itself"}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(target) + "(" + c.tree.Text(node) + ")", Text: "convert the value"}}
	}
	if T, found := &c.info.Types, c.info.TypeOf[c.strip(node)]; !twins && found != types.Invalid && target != types.Invalid {
		switch {
		case T.IsParam(target) && T.IsParam(found):
			d.Notes = append(d.Notes, "two type parameters are two types, also when their constraints are the same: each stands for a type of its own in a use of the function")
		case T.IsParam(target) && c.constantForEvery(&d, operand{mode: modeConst, typ: found, node: node}, target, false):
			// A constant: the type of the set that it is no value of is named.
			d.Fixes = []diag.Fix{}
		case T.IsParam(target):
			d.Notes = append(d.Notes, "a value is assignable to a type parameter only when it has that very type: `"+c.typeName(target)+"` may stand for a type other than `"+c.typeName(found)+"`")
		case T.IsParam(found):
			d.Notes = append(d.Notes, "a value of a type parameter is assignable only where that very type is expected: `"+c.typeName(found)+"` may stand for a type other than `"+c.typeName(target)+"`")
		default:
			// One optional deep a function takes the step it takes at the top, and a
			// declared function type meets its unnamed form; a type parameter meets
			// no other type there either, nor deeper, where nothing meets.
			p, o, depth := found, target, 0
			for ; depth < 64 && T.Under(p) == types.KindOptional && T.Under(o) == types.KindOptional; depth++ {
				p, o = T.Elem(T.Underlying(p)), T.Elem(T.Underlying(o))
			}
			if depth > 0 && T.IsParam(p) != T.IsParam(o) {
				if T.IsParam(o) {
					p, o = o, p
				}
				d.Notes = append(d.Notes, pick(depth == 1, "one optional deep", "in what optionals hold, however deep")+", as at the top, a type parameter meets no other type, under another name or by a step: `"+c.typeName(p)+"` may stand for a type other than `"+c.typeName(o)+"`")
				if label, ok := c.declaredParam(p); ok {
					d.Related = append(d.Related, label)
				}
			}
		}
		if len(d.Fixes) == 0 && len(d.Help) == 0 && c.paramRelabels(node, found, target) {
			// Every type of the set is built as the other type is: the conversion
			// shows the value under it.
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.convName(target) + "(" + c.tree.Text(node) + ")", Text: "convert it"}}
		}
		if m, p, into := c.paramStep(found, target); len(d.Fixes) == 0 && len(d.Help) == 0 && m != types.Invalid && !c.oneOfSeveral(node) {
			// The step is taken from the form that every type of the set is built as.
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.convName(target) + "(" + c.convName(m) + "(" + c.tree.Text(node) + "))", Text: "convert it to `" + c.typeName(m) + "`, the form that every type of `" + c.typeName(p) + "` is built as, and take the step from there"}}
			if T.IsParam(T.Underlying(p)) {
				d.Fixes[0].Text = "convert it to `" + c.typeName(m) + "`, which " + c.everyType(p, found, target, into) + " is shown as with nothing but a name changed, and take the step from there"
			}
		}
		for i, p := range []types.Type{target, found} {
			if label, ok := c.declaredParam(p); ok && T.IsParam(p) && (i == 0 || p != target) {
				d.Related = append(d.Related, label)
			}
		}
	}
	c.assignedBack(&d, node)
	c.report(d)
}

// assignedBack adds, to the message on a value of a wrong type, what is meant by
// `s = pop(&s)` and `m = delete(m, key)`: both change what they are given where it is,
// and yield what they took out of it, where `append` yields the slice.
func (c *checker) assignedBack(d *diag.Diagnostic, node int32) {
	call := c.info.Calls[c.strip(node)]
	if c.inStmt == 0 || c.tree.Node(c.strip(node)).Kind != syntax.NodeCall || call.Kind != CallBuiltin || (call.Builtin != BuiltinPop && call.Builtin != BuiltinDelete) {
		return
	}
	stmt, args := c.tree.Node(c.inStmt), c.tree.Node(c.strip(node)).B
	if stmt.Kind != syntax.NodeAssign || stmt.Op != syntax.Assign || c.tree.ListLen(stmt.A) != 1 || c.tree.ListLen(stmt.B) != 1 || c.strip(c.tree.ListAt(stmt.B, 0)) != c.strip(node) || c.tree.ListLen(args) == 0 {
		return
	}
	from, to := c.tree.ListAt(args, 0), c.tree.ListAt(stmt.A, 0)
	if c.isBorrow(from) {
		from = c.operandOf(from)
	}
	if !c.writtenAlike(from, to) {
		return
	}
	name, took := "`"+builtinNames[call.Builtin]+"`", pick(call.Builtin == BuiltinPop, "the element it took off", "the entry it removed")
	d.Notes = append(d.Notes, name+" changes `"+c.text(to)+"` where it is, and yields "+took+": nothing is assigned back. Only the result of `append` is")
	d.Help = []string{}
	d.Fixes = []diag.Fix{{Span: source.Span{Start: stmt.Span.Start, End: c.span(node).Start}, Replacement: "", Text: "make the call alone"}}
}

// holdsWider reports whether two types differ only in the functions they hold, where
// each function of the first could stand for one of the second: a `[]func(s inout []T)`
// and a `[]func(s inout var []T)`. A function goes that way as a value of its own, and
// what holds functions does not.
func (c *checker) holdsWider(found types.Type, target types.Type) bool {
	a, _ := c.heldWider(found, target)
	return a != types.Invalid
}

// heldWider returns the two function types of holdsWider: the one that the first type
// holds and the one that the second holds in its place, or the invalid types.
func (c *checker) heldWider(found types.Type, target types.Type) (types.Type, types.Type) {
	T := &c.info.Types
	for depth := 0; depth < 8; depth++ {
		k := T.Under(found)
		if k != T.Under(target) {
			return types.Invalid, types.Invalid
		}
		switch k {
		case types.KindSlice, types.KindArray, types.KindPointer, types.KindShared, types.KindOptional:
		case types.KindMap:
			if T.Key(T.Underlying(found)) != T.Key(T.Underlying(target)) {
				return types.Invalid, types.Invalid
			}
		default:
			return types.Invalid, types.Invalid
		}
		found, target = T.Elem(T.Underlying(found)), T.Elem(T.Underlying(target))
		if T.Widens(found, target) {
			return found, target
		}
	}
	return types.Invalid, types.Invalid
}

// assign checks that an operand can be stored where a value of the target type is
// needed, and gives an untyped operand that type. context names what takes the value,
// as "parameter `n` of `fib`", and decl is the node that declares it, or 0.
func (c *checker) assign(x *operand, target types.Type, context string, decl int32) {
	T := &c.info.Types
	if T.GivenUp(target) {
		target = types.Invalid
	}
	if !c.expected(x, target, context) {
		return
	}
	if x.mode != modeNone {
		c.single(x)
	}
	if x.mode == modeInvalid {
		c.nilStored(x.node, target, context, decl)
		return
	}
	if target == types.Invalid {
		x.mode = modeInvalid
		return
	}
	w := c.way(*x, target)
	switch {
	case w.state == wayFound:
		c.follow(x, w, target)
		return
	case w.state == wayAmbiguous:
		c.ambiguous(*x, w, context)
	case c.cellAside(*x, target):
		c.cellMismatch(*x, target, context, decl)
	case x.mode == modeNone:
		c.noneNotOptional(*x, target, context, decl)
	case x.typ == types.UntypedNull && T.IsDynamic(target):
		c.nullAlone(x.node)
	case T.IsUntyped(x.typ) && T.IsDynamic(target):
		c.doesNotImplement(*x, T.Default(x.typ), target, context, decl)
	case T.IsUntyped(x.typ):
		c.wrongType(x.node, c.kindOf(*x), c.describe(*x), target, context, decl, false)
	case c.optionalsApart(x.typ, target):
		c.optionalsApartWrong(*x, target, context, decl)
	case c.wraps(x.typ) && c.inside(x.typ) != types.Invalid && c.way(typed(c.inside(x.typ)), target).state == wayFound && !c.unsaid(x.typ, target):
		c.mayBeAbsentIn(*x, "`"+c.text(x.node)+"` "+c.lost(x.typ)+", but "+context+" is `"+c.typeName(target)+"`", false, !c.lendsWindow, c.mayMiss(*x, target, context))
	case c.boxedAbsent(*x, target):
		// `new(v)`, where a pointer to the value that `v` may hold is asked for.
		v := c.boxed[c.strip(x.node)]
		c.mayBeAbsentIn(v, "`"+c.text(v.node)+"` "+c.lost(v.typ)+", but `"+c.text(x.node)+"` goes to "+context+", which is `"+c.typeName(target)+"`", false, true, []string{})
	case T.Kind(x.typ) == types.KindOptional && c.cursorAt(T.Elem(x.typ), target):
		// `show(n.next)`, where a cursor is passed as the value that it is at.
		c.mayBeAbsent(*x, "`"+c.text(x.node)+"` "+c.lost(x.typ)+", but "+context+" is `"+c.typeName(target)+"`", false)
	case T.IsDynamic(target):
		c.doesNotImplement(*x, x.typ, target, context, decl)
	case c.unsaid(x.typ, target):
		// A conversion lends what is lent, and gives away what is given away.
		gives := c.lendsWindow || T.IsCopy(x.typ) || c.givesAway(*x)
		c.cleanupUnsaidIn(x.node, "`"+c.text(x.node)+"` is "+c.describe(*x), x.typ, target, target, context, decl, gives, false)
	case c.wrappedUnsaid(x.typ, target) != types.Invalid:
		// A value that an optional would hold, but for a cleanup method.
		held := !T.IsCopy(x.typ) && (x.mode == modeVar || x.place)
		c.cleanupUnsaidIn(x.node, "`"+c.text(x.node)+"` is "+c.describe(*x), x.typ, c.wrappedUnsaid(x.typ, target), target, context, decl, T.IsCopy(x.typ) || c.givesAway(*x), held)
	case c.promised(target, x.typ) != types.Invalid:
		c.wrongPromise(*x, target, c.promised(target, x.typ), context, decl)
	case c.modesDiffer(x.typ, target):
		c.wrongModes(*x, target, context, decl)
	case c.namedApart(x.typ, target) || c.namedApart(c.heldPair(x.typ, target)):
		c.namedApartWrong(*x, target, context, decl)
	case c.renamedApart(x.typ, target):
		c.renamedApartWrong(*x, target, context, decl)
	case c.holdsWider(x.typ, target):
		d := diag.Diagnostic{
			Code:    diag.WrongType,
			Message: "`" + c.text(x.node) + "` is " + c.describe(*x) + ", but " + context + " is `" + c.typeName(target) + "`",
			Primary: diag.Label{Span: c.span(x.node), Text: "expected `" + c.typeName(target) + "`, found " + c.kindOf(*x)},
			Notes:   []string{"a function that takes `inout` can stand where one that takes `inout var` is asked for, one function at a time: what holds such functions keeps its type, since through `" + c.typeName(target) + "` a function that grows its parameter could be stored, and through `" + c.typeName(x.typ) + "` it could then be called with a window"},
			Help:    []string{"build the `" + c.typeName(target) + "` from the functions themselves"},
		}
		a, b := c.heldWider(x.typ, target)
		if c.promisesLess(a, b) {
			d.Notes = []string{"a function that changes nothing it captured can stand where a `mutating func` is asked for, one function at a time: what holds such functions keeps its type, since through `" + c.typeName(target) + "` a function that changes what it captured could be stored, and through `" + c.typeName(x.typ) + "` it could then be called through a place that others read"}
		}
		if with, other := c.cleanupStep(a, b); with != types.Invalid {
			// Not even one function at a time: the cleanup method keeps them apart.
			d.Notes = []string{c.cleanupStepNote(with, other) + ". What holds such functions keeps its type as well"}
			d.Help = []string{"build the `" + c.typeName(target) + "` from the functions themselves, each with the conversion written: `" + c.convName(b) + "(...)`"}
			if T.Kind(T.Underlying(target)) == types.KindOptional {
				d.Help = []string{"build the `" + c.typeName(target) + "` from what `" + c.text(x.node) + "` holds, with the conversion written: `" + c.convName(b) + "(...)`"}
			}
		}
		if decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
		}
		c.report(d)
	default:
		c.wrongType(x.node, c.kindOf(*x), c.describe(*x), target, context, decl, T.IsNumeric(x.typ) && T.IsNumeric(target) || c.isEnum(x.typ) && T.IsInteger(target))
	}
	x.mode = modeInvalid
}

// passedOtherwise returns the parameter to name when two function types pass one in another
// way, when the types are alike in everything else, and -1 otherwise.
func (c *checker) passedOtherwise(found types.Type, target types.Type) int {
	T := &c.info.Types
	a, b := T.Underlying(found), T.Underlying(target)
	if T.Kind(a) != types.KindFunc || T.Kind(b) != types.KindFunc || a == b {
		return -1
	}
	if T.Count(a) != T.Count(b) || T.Variadic(a) != T.Variadic(b) || T.Results(a) != T.Results(b) {
		return -1
	}
	// A function that takes `inout` can stand where `inout var` is asked for, so that
	// difference is named only when no parameter differs in a way that nothing mends.
	first, refused := -1, -1
	for i := T.Count(a) - 1; i >= 0; i-- {
		if T.At(a, i) != T.At(b, i) {
			return -1
		}
		switch {
		case T.ParamMode(a, i) != T.ParamMode(b, i), T.ParamWhole(a, i) && !T.ParamWhole(b, i):
			refused = i
		case T.ParamWhole(a, i) != T.ParamWhole(b, i):
			first = i
		}
	}
	if refused >= 0 {
		return refused
	}
	return first
}

// modesDiffer reports whether a function, or an optional of one, differs from the
// type asked for in how a parameter is passed, for wrongModes. One optional deep that
// is said only where the names are not what keeps the two apart: see namedApartWrong.
func (c *checker) modesDiffer(found types.Type, target types.Type) bool {
	return c.passedOtherwise(found, target) >= 0 || !c.namedApart(found, target) && !c.namedApart(c.heldPair(found, target)) && c.passedOtherwise(c.heldPair(found, target)) >= 0
}

// heldPair returns the function types that wrongModes compares for a value of type
// found stored where target is asked for: what two optionals hold, the value itself
// where an optional would wrap it, and otherwise the two types.
func (c *checker) heldPair(found types.Type, target types.Type) (types.Type, types.Type) {
	T := &c.info.Types
	a, b := T.Underlying(found), T.Underlying(target)
	if T.Kind(b) != types.KindOptional {
		return found, target
	}
	if T.Kind(a) == types.KindOptional {
		return T.Elem(a), T.Elem(b)
	}
	return found, T.Elem(b)
}

// passing names the way a function type passes a parameter, for a message.
func (c *checker) passing(sig types.Type, i int) string {
	T := &c.info.Types
	switch {
	case T.ParamWhole(sig, i):
		return "by `inout var`"
	case T.ParamMode(sig, i) == types.ModeInout:
		return "by `inout`"
	case T.ParamMode(sig, i) == types.ModeSink:
		return "by `sink`"
	}
	return "in the default mode"
}

// markUnsaid reports whether decl is the name of a parameter whose function type is a
// `mutating func` without having been written with the word: an unnamed function type
// as the type of a parameter in the default mode.
func (c *checker) markUnsaid(decl int32) bool {
	group, known := c.paramGroup[decl]
	if !known {
		return false
	}
	g := c.tree.Node(group)
	t := c.tree.Node(c.strip(g.B))
	return g.Flag&(syntax.FlagInout|syntax.FlagSink|syntax.FlagVariadic) == 0 && t.Kind == syntax.NodeFuncType && t.Flag&(syntax.FlagMutating|syntax.FlagOnce) == 0
}

// heldMarkUnsaid reports whether decl is the name of a parameter in the default mode
// whose type is an optional of an unnamed function type written without `mutating`,
// as `g (func() int)?`: the function it holds is a `mutating func` (rulings of
// 2026-12-17), and a message names the type as it is written.
func (c *checker) heldMarkUnsaid(decl int32) bool {
	group, known := c.paramGroup[decl]
	if !known {
		return false
	}
	g := c.tree.Node(group)
	t := c.tree.Node(c.strip(g.B))
	if g.Flag&(syntax.FlagInout|syntax.FlagSink|syntax.FlagVariadic) != 0 || t.Kind != syntax.NodeOptionalType {
		return false
	}
	in := c.tree.Node(c.strip(t.A))
	return in.Kind == syntax.NodeFuncType && in.Flag&(syntax.FlagMutating|syntax.FlagOnce) == 0
}

// namedAsWritten returns the type of the parameter decl as the program writes it, where it
// is a `mutating func`, or an optional of one, only by the rule on parameters in the
// default mode, and v, the type of the value given for it, does not have the word: a
// message about another mistake then names the type without it. One optional deep the
// value has the word where it is a `mutating func`, an optional of one, or a type
// parameter whose types are built as one of the two: the type keeps the word then,
// since the conversion that the value needs is written with it. It keeps it too where
// the type of the value is not known.
func (c *checker) namedAsWritten(t types.Type, decl int32, v types.Type) types.Type {
	T := &c.info.Types
	switch {
	case T.IsMutating(t) && c.markUnsaid(decl) && !T.IsMutating(v):
		return T.Promising(t)
	case T.Kind(t) == types.KindOptional && T.IsMutating(T.Elem(t)) && c.heldMarkUnsaid(decl):
		if v == types.Invalid || T.HoldsMutating(v) || T.IsMutating(T.Underlying(v)) {
			return t
		}
		return T.Optional(T.Promising(T.Elem(t)))
	}
	return t
}

// promised returns the function type in target whose promise a value of type v would
// break: target itself, or what an optional or a result of that type holds, when it
// is v without the word `mutating`. It returns the invalid type when there is none.
func (c *checker) promised(target types.Type, v types.Type) types.Type {
	T := &c.info.Types
	t := target
	for depth := 0; depth < 4 && t != types.Invalid && c.wraps(t); depth++ {
		t = c.inside(t)
	}
	if T.Under(v) == types.KindOptional && c.wraps(target) {
		// An optional of a function that may change what it captured, where an
		// optional of one that promises is asked for.
		v = T.Elem(v)
	}
	if t != types.Invalid && c.promisesLess(t, v) && (T.Promising(T.Underlying(v)) == T.Underlying(t) || T.Widens(T.Promising(T.Underlying(v)), T.Underlying(t))) {
		// Where the parameters differ as well, they differ only in the way a step
		// allows: what keeps the function out is the promise.
		return t
	}
	return types.Invalid
}

// writtenFunc returns the function type that is written at a type node, or inside the
// optional or the result that is written there, and 0 when there is none or when the
// node is not in a file of the package that is being checked.
func (c *checker) writtenFunc(node int32) int32 {
	if node == 0 || c.filePkg[c.fileOf(node)] != c.at {
		return 0
	}
	for depth := 0; depth < 6; depth++ {
		node = c.strip(node)
		switch n := c.tree.Node(node); n.Kind {
		case syntax.NodeFuncType:
			return node
		case syntax.NodeOptionalType, syntax.NodeResultType:
			node = n.A
		default:
			return 0
		}
	}
	return 0
}

// wrongPromise reports a function that may change what it captured where the type that
// is needed promises that a call changes nothing: a `mutating func` where the same
// type without the word is asked for. inner is that type: target itself, or what the
// optional or the result that is asked for holds.
func (c *checker) wrongPromise(x operand, target types.Type, inner types.Type, context string, decl int32) {
	if c.lentToBeCalled(x, context) {
		return
	}
	c.brokenPromise(x, x.node, target, inner, context, decl, false)
}

// brokenPromise does the work of wrongPromise, also for a place that is lent with `&`
// at the node lender: x is then the place, and lender the node that lends it. asIs
// says that the place is lent only as the type it has, so that `mutating` in the
// type of the parameter would not be enough.
func (c *checker) brokenPromise(x operand, lender int32, target types.Type, inner types.Type, context string, decl int32, asIs bool) {
	T := &c.info.Types
	if !c.holdsOnce(x.typ) && c.sharedByCalls(x, target, decl) {
		return
	}
	marked := c.typeName(T.Mutating(T.Underlying(inner)))
	word, once := "mutating", c.holdsOnce(x.typ)
	if once {
		word, marked = "once", c.typeName(T.Once(T.Underlying(inner)))
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(x.node) + "` may change what it captured, but " + context + " is `" + c.typeName(target) + "`, which promises that a call changes nothing",
		Primary: diag.Label{Span: c.span(x.node), Text: "this is " + c.a(x.typ)},
		Notes:   []string{"a function type without `mutating` promises that calling the function changes nothing the function captured, so a function of such a type can be called through a place that is only read. A function that keeps a state of its own has a `mutating func` type, and a call through a value of that type needs the place that holds it for writing"},
		Help:    []string{"a place for a function that changes what it captured has the type `" + marked + "`"},
	}
	if once {
		d.Message = "`" + c.text(x.node) + "` is called at most once, but " + context + " is `" + c.typeName(target) + "`, which may be called any number of times"
		d.Notes = []string{"a `once func` may give away what it captured, so a second call would find nothing; a function type without the word promises that every call finds what it needs"}
		d.Help = []string{"a place for a function that is called at most once has the type `" + marked + "`"}
	}
	if lender != x.node && !once {
		d.Message = "`" + c.text(lender) + "` lends a function that may change what it captured, but " + context + " is `" + c.typeName(target) + "`, which promises that a call changes nothing"
		d.Primary = diag.Label{Span: c.span(lender), Text: "`" + c.text(x.node) + "` is " + c.a(x.typ) + ", and it is lent as the place it is"}
	}
	if inner != target && once {
		d.Message = strings.TrimSuffix(d.Message, ", which may be called any number of times") + ", and " + c.a(inner) + " may be called any number of times"
	} else if inner != target {
		d.Message = strings.TrimSuffix(d.Message, ", which promises that a call changes nothing") + ", and " + c.a(inner) + " promises that a call changes nothing"
	}
	if related, note := c.whyChanges(x.node); !once {
		d.Related = append(d.Related, related...)
		if note != "" {
			d.Notes = append(d.Notes, note)
		}
	} else {
		d.Related = append(d.Related, c.firstChange(c.bare(x.node))...)
	}
	written := decl
	if decl != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: context + " is declared here"})
	}
	group, param := c.paramGroup[decl]
	if param {
		written = c.tree.Node(group).B
	}
	switch at := c.writtenFunc(written); {
	case asIs && T.HasCleanup(x.typ):
		d.Help = []string{"`" + c.typeName(x.typ) + "` has a cleanup method, so a place of it is lent only as " + c.a(x.typ) + ": declare " + context + " as `" + c.typeName(x.typ) + "`"}
	case asIs:
		d.Help = []string{"a parameter declared `inout var` is lent the caller's variable as it is, of type `" + c.typeName(x.typ) + "`: declare " + context + " as `" + c.typeName(x.typ) + "`, or without `var`, as `inout " + marked + "`, if it only calls the function"}
	case T.Underlying(inner) != inner:
		// The type has a name, and its declaration is where the word goes.
		d.Help = []string{"`" + c.typeName(inner) + "` is declared without `mutating`. A type for functions that may change what they captured says so in its declaration: `type " + c.typeName(inner) + " " + marked + "`"}
		if once {
			d.Help = []string{"`" + c.typeName(inner) + "` is declared without `once`. A type for functions that are called at most once says so in its declaration: `type " + c.typeName(inner) + " " + marked + "`"}
		}
	case param && c.tree.Node(group).Flag&syntax.FlagVariadic != 0:
		// A `...` parameter is only read, so a `mutating func` in it could not be
		// called: the word in front of its type would lead nowhere.
		name := c.tree.Name(decl)
		d.Help = []string{"the functions of a `...` parameter are reached through a slice that is only read, so none of them can be one that changes what it captured. To take such functions, declare the parameter `" + name + " inout []" + marked + "`; the caller then lends a slice of them, as in `&fs`"}
		if once {
			d.Help = []string{"the functions of a `...` parameter are reached through a slice that is only read, so none of them can be used up. To take such functions, declare the parameter `" + name + " sink []" + marked + "`; the caller then gives a slice of them away"}
		}
	case at != 0 && c.tree.Node(at).Flag&syntax.FlagMutating == 0:
		// The type is written here, in this package: the word goes in front of it.
		start := c.span(at).Start
		d.Help = []string{}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: word + " ", Text: "say in the type that the function " + pick(once, "is called at most once", "may change what it captured")}}
	}
	c.report(d)
}

// lentToBeCalled reports a function parameter in the default mode that is given to a
// place of the type the parameter is written with, and reports whether it did. Such a
// parameter is a `mutating func` only because it is lent to be called: what stands in
// the way is that the function is the caller's, and not what the function may do.
// The parameter declared `sink` has the type that is written, and its value to give.
func (c *checker) lentToBeCalled(x operand, context string) bool {
	node := c.bare(x.node)
	if c.tree.Node(node).Kind != syntax.NodeIdent || c.info.Ref[node] <= 0 {
		return false
	}
	o := c.info.Objects[c.info.Ref[node]]
	group, param := c.paramGroup[o.Ident]
	if !param || !o.Param || o.Mode != types.ModeDefault || o.Func < 0 {
		return false
	}
	written := c.tree.Node(group).B
	at := c.writtenFunc(written)
	if at == 0 || c.tree.Node(at).Flag&syntax.FlagMutating != 0 {
		return false
	}
	name := "`" + o.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.MovedOutOfPlace,
		Message: name + " cannot be given to " + context + ": that would move it out of the parameter " + name + ", which the caller lent",
		Primary: diag.Label{Span: c.span(x.node), Text: "a function that is lent to be called stays with the caller"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is declared in the default mode, which borrows it from the caller"}},
		Notes: []string{
			"a function parameter in the default mode is lent for the call. It may be any function, also one that changes what it captured, which is why " + name + " is " + c.a(x.typ) + " here",
			"a function value is a move type: each value has one owner, and only a whole local variable or a `sink` parameter can give its value away",
		},
	}
	start := c.span(written).Start
	if c.tree.ListLen(c.tree.Node(group).A) == 1 {
		d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: start}, Replacement: "sink ", Text: "to take the caller's function over, declare the parameter `sink`: its type is then the one that is written"}}
	} else {
		d.Help = []string{"to take the caller's function over, declare the parameter `sink`, in a group of its own: its type is then the one that is written"}
	}
	c.report(d)
	return true
}

// whyChanges says why the function value that node is may change what it captured: where a literal
// does, as labels, and for a method value what the value that it holds is.
func (c *checker) whyChanges(node int32) ([]diag.Label, string) {
	node = c.bare(node)
	related := c.firstChange(node)
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeSelector || c.info.Sel[node] == 0 || c.info.Selections[c.info.Sel[node]].Kind != types.MethodSel {
		return related, ""
	}
	held := "`" + c.text(node) + "` holds the value its method is called on, and "
	if on := c.info.TypeOf[n.A]; on != types.Invalid && c.info.Types.OfOneGoroutine(on) {
		one, declared := c.ofOne(on)
		related = append(related, declared...)
		return related, held + one + ", so a function that promises to change nothing, which several may call at once, does not hold it"
	}
	return related, held + "`" + c.tree.Name(n.B) + "` takes that value by `inout`: each call changes what the function value holds"
}

// firstChange returns, for a function literal that may change what it captured, or for
// a variable that was declared from such a literal, a label at the first place where
// the literal does so, in the words of what it does there.
func (c *checker) firstChange(node int32) []diag.Label {
	who := "the literal"
	if n := c.tree.Node(node); n.Kind == syntax.NodeIdent && c.info.Ref[node] > 0 && c.info.Objects[c.info.Ref[node]].Lit > 0 {
		who = "the literal that `" + c.tree.Name(node) + "` holds"
		node = c.info.Funcs[c.info.Objects[c.info.Ref[node]].Lit-1].Decl
	}
	if c.tree.Node(node).Kind != syntax.NodeFuncLit {
		return []diag.Label{}
	}
	T := &c.info.Types
	for _, f := range c.info.Funcs {
		if !f.Lit || f.Decl != node || f.MutatesAt == 0 {
			continue
		}
		o := c.info.Objects[f.MutatesWhat]
		what := "`" + o.Name + "`"
		where := ", a variable of the function around it"
		if o.Func == -1 {
			what, where = "the package variable "+what, ""
		}
		text := who + " changes " + what + " here" + where
		switch {
		case f.MutatesHow == changeByOne:
			one, declared := c.ofOne(c.info.TypeOf[f.MutatesAt])
			text = who + " uses " + what + " here" + where + ", and " + one
			labels := []diag.Label{{Span: c.span(f.MutatesAt), Text: text}}
			labels = append(labels, declared...)
			return labels
		case f.MutatesHow == changeLend:
			text = who + " lends " + what + " for writing here" + where
		case (f.MutatesHow == changeCall || f.MutatesHow == changePass) && T.Under(o.Type) == types.KindFunc:
			text = who + " calls " + what + " here, " + c.a(o.Type)
			if f.MutatesHow == changePass {
				text = who + " lends " + what + " to be called here, " + c.a(o.Type)
			}
			if where != "" {
				text += " of the function around it"
			}
		case f.MutatesHow == changeCall:
			text = who + " calls a `mutating func` that " + what + " holds here" + where
		case f.MutatesHow == changePass:
			text = who + " lends a `mutating func` that " + what + " holds to be called here" + where
		}
		return []diag.Label{{Span: c.span(f.MutatesAt), Text: text}}
	}
	return []diag.Label{}
}

// wrongModes reports a function value stored where a function type is needed that
// differs from its own only in how parameters are passed.
func (c *checker) wrongModes(x operand, target types.Type, context string, decl int32) {
	T := &c.info.Types
	// One optional deep the functions are what the optionals hold, or the function an
	// optional would wrap.
	fa, fb := c.heldPair(x.typ, target)
	a, b := T.Underlying(fa), T.Underlying(fb)
	i := c.passedOtherwise(fa, fb)
	ordinal := "parameter " + strconv.Itoa(i+1)
	asked := "`" + c.typeName(c.namedAsWritten(target, decl, x.typ)) + "`"
	this, that := "this takes ", asked+" takes it "
	if fa != x.typ {
		this = "the function this holds takes "
	}
	if fb != target {
		that = "the function " + asked + " holds takes it "
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", but " + context + " is " + asked,
		Primary: diag.Label{Span: c.span(x.node), Text: this + ordinal + " " + c.passing(a, i) + ", and " + that + c.passing(b, i)},
		Notes:   []string{"the type of a function says how each parameter is passed, since that is what a call does with its arguments: two function types are the same only when every parameter is passed the same way"},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	switch {
	case c.modeWritten(&d, x.node, a, b, i):
	case T.ParamMode(a, i) == types.ModeInout && T.ParamMode(b, i) == types.ModeDefault && c.readsUnderLock(decl) != "":
		by := c.readsUnderLock(decl)
		d.Help = []string{"`" + by + "` lends the value for reading, to many goroutines at a time: to change it, call `" + by[1:] + "`"}
	case T.Widens(x.typ, target) && c.notOurs(&d, x.typ, target):
		// The conversion is another package's to write.
	case T.Widens(x.typ, target):
		// Both types have a name: the value goes from one to the other by a conversion.
		owns := "the variable that owns the slice"
		if T.CalledUnder(T.At(a, i)) {
			owns = "the variable that holds the function value"
		}
		d.Notes = append(d.Notes, "a function that takes `inout` can stand where one that takes `inout var` is asked for, since whoever calls it lends "+owns+", which is more than it needs; but `"+c.typeName(x.typ)+"` and `"+c.typeName(target)+"` are two types with names of their own, and a value goes from one such type to another only where a conversion says so")
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.typeName(target) + "(" + c.tree.Text(x.node) + ")", Text: "convert it"}}
	case T.ParamWhole(a, i) && T.ParamMode(b, i) == types.ModeInout:
		d.Notes = append(d.Notes, c.wholeNote(a, i, fb))
	case T.ParamWhole(b, i) && T.ParamMode(a, i) == types.ModeInout:
		since := "the variable that owns a slice can be lent as a window"
		if T.CalledUnder(T.At(a, i)) {
			since = "a variable that holds a function value can be lent to have it called"
		} else if T.LendsUnder(T.At(a, i)) {
			since = "a variable of an interface type can be lent as the value it holds"
		}
		d.Help = []string{"a function literal of the type asked for can call it and lend its own parameter on, since " + since}
		if T.Count(a) == 1 && T.Count(T.Results(a)) == 0 && c.tree.Node(c.strip(x.node)).Kind == syntax.NodeIdent && fa == x.typ && fb == target {
			d.Help = []string{"a function literal of the type asked for can call it, since " + since + ": `func(s inout var " + c.typeName(T.At(a, i)) + ") { " + c.text(x.node) + "(&s) }`"}
		}
	}
	c.report(d)
}

// namedApartWrong reports a function stored where a function that asks its callers for
// more is asked for, or an optional of one where an optional of such a function is,
// when the two functions are of types with names of their own: what Widens allows, but
// for the names.
func (c *checker) namedApartWrong(x operand, target types.Type, context string, decl int32) {
	a, b := c.stepped(x.typ, target)
	into := target
	if !c.namedApart(x.typ, target) {
		// A function that an optional of another declared type would wrap: the
		// conversion is to what the optional holds, and the optional wraps that.
		a, b = c.heldPair(x.typ, target)
		into = b
	}
	note := c.mayStandFor(a, b) + ", but `" + c.typeName(a) + "` and `" + c.typeName(b) + "` are two types with names of their own, and a value goes from one such type to another only where a conversion says so"
	if a != x.typ {
		note = "an optional of a function can stand where an optional of a function that asks its callers for more is asked for, one optional deep, as the function itself can; but `" + c.typeName(a) + "` and `" + c.typeName(b) + "` are two types with names of their own, and a value goes from one such type to another only where a conversion says so"
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", but " + context + " is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: "expected `" + c.typeName(target) + "`, found `" + c.typeName(x.typ) + "`"},
		Notes:   []string{note},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	if !c.notOurs(&d, x.typ, target) {
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.convName(into) + "(" + c.tree.Text(x.node) + ")", Text: "convert it"}}
	}
	c.report(d)
}

// optionalsApart reports a value of an optional type stored where an optional of another
// type is asked for, when a conversion between the two only shows what they hold under
// the other type: `Ints?` for `[]int?`, `(func() int)??` for `Hook??`, `Hook?` for `Gate?`.
// The value is no value of the other optional, and saying that it may be absent would
// offer `or return`, which compiles there and changes what the program does. The step
// one optional deep is left to the messages about it, and so are a type with a cleanup
// method where the other type is its unnamed form, and a type parameter.
func (c *checker) optionalsApart(v types.Type, target types.Type) bool {
	T := &c.info.Types
	if v == target || v == types.Invalid || target == types.Invalid || T.IsUntyped(v) || T.Under(v) != types.KindOptional || T.Under(target) != types.KindOptional {
		return false
	}
	if T.AssignableTo(v, target) || T.Widens(v, target) || !T.Relabels(v, target) || !T.ConvertibleTo(v, target) {
		return false
	}
	if a, b := c.heldApart(v, target); T.IsParam(a) || T.IsParam(b) {
		// A type parameter has a note of its own (see wrongType).
		return false
	}
	return !c.unsaid(v, target)
}

// optionalsApartWrong reports such a value (see optionalsApart), with the conversion.
func (c *checker) optionalsApartWrong(x operand, target types.Type, context string, decl int32) {
	if c.renamedApart(x.typ, target) {
		c.renamedApartWrong(x, target, context, decl)
		return
	}
	T := &c.info.Types
	a, b := c.heldApart(x.typ, target)
	note := "`" + c.typeName(x.typ) + "` and `" + c.typeName(target) + "` are optionals of two types. An optional is given where one of another type is asked for only one optional deep, and only for a declared function type and the unnamed type it is declared as, or a function that can stand for the other; a conversion shows what the optional holds under the other type, and gives `none` for `none`"
	switch {
	case c.cleanedAs(a) != types.Invalid && c.cleanedAs(b) != types.Invalid:
		note = "`" + c.typeName(a) + "` and `" + c.typeName(b) + "` are two types, each with a cleanup method of its own, which runs once for every value of the type, where the value dies. So the two are told apart everywhere, and so are optionals of them: a value goes from one to the other only where a conversion says so"
	case c.cleanedAs(a) != types.Invalid || c.cleanedAs(b) != types.Invalid:
		with, other := a, b
		if c.cleanedAs(a) == types.Invalid {
			with, other = b, a
		}
		note = "`" + c.typeName(with) + "` has a cleanup method, which runs once for every value of the type, where the value dies. `" + c.typeName(other) + "` is no such type, so the two are told apart everywhere"
		if a != x.typ {
			// The two are held by the optionals, not the optionals themselves.
			note += ", and so are optionals of them"
		}
		note += ": a value goes from one to the other only where a conversion says so"
	case T.Widens(a, b):
		note = c.mayStandFor(a, b) + ", one optional deep as well, and no deeper: `" + c.typeName(x.typ) + "` and `" + c.typeName(target) + "` are two types. A conversion shows what the optional holds under the other type, and gives `none` for `none`"
	case T.IsDefined(x.typ) != T.IsDefined(target):
		// An optional with a name of its own, and one that would meet what it is
		// declared as only through a second name.
		named, other := target, x.typ
		if T.IsDefined(x.typ) {
			named, other = x.typ, target
		}
		note = "`" + c.typeName(named) + "` is a type with a name of its own, declared as `" + c.typeName(T.Underlying(named)) + "`. A value is given for such a type where it is of that very type, and `" + c.typeName(other) + "` is not: one name is crossed at a time. A conversion shows what the optional holds under the other type, and gives `none` for `none`"
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", but " + context + " is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: "expected `" + c.typeName(target) + "`, found `" + c.typeName(x.typ) + "`"},
		Notes:   []string{note},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	switch {
	case c.notOurs(&d, x.typ, target):
		// The conversion is another package's to write.
	case c.oneOfSeveral(x.node):
		d.Help = []string{"store the values of the call in variables, and convert the one that is `" + c.typeName(x.typ) + "`: `" + c.convName(target) + "(...)`"}
	default:
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.convName(target) + "(" + c.tree.Text(x.node) + ")", Text: "convert it"}}
	}
	c.report(d)
}

// paramRelabels reports whether the value of node, of type found, where target is asked
// for, converts by being seen under the other type, where one of the two is a type
// parameter or an optional of one: `(func() int)?(h)` for an `h H?` and `H ~func() int`.
// A conversion between two type parameters, one that makes a new value and one that
// only another package writes are not offered.
func (c *checker) paramRelabels(node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	if T.IsUntyped(found) || !T.Relabels(found, target) || !T.ConvertibleTo(found, target) {
		return false
	}
	a, b := c.heldApart(found, target)
	if T.IsParam(a) == T.IsParam(b) {
		return false
	}
	if c.notWritten(found, target) {
		return false
	}
	return !c.oneOfSeveral(node)
}

// paramStep returns the type that a value of type v is converted to first, on its way
// to target, where the two differ by the step of a function (see types.Widens) and one
// of them is a type parameter, or an optional of one at the same depth as the other. A
// type parameter takes no step, and the form that every type of its set is built as
// does: `(func() int)?` for an `H?` on its way to a `(mutating func() int)?`, where
// `H ~func() int`, and `(mutating func() int)?` for a `(func() int)?` on its way to an
// `F?`, where `F ~mutating func() int`. param is the type parameter, and into tells
// whether it is on the side of target. It returns Invalid where there is no such way,
// or where a conversion on it is one that only another package writes.
//
// A type parameter without one underlying type, as `F Hook? | Gate?` or
// `F ~func() int | Ck`, has no form of its own; the way then goes through the type that
// each type of its set is shown as with nothing but a name changed (see stepForm).
func (c *checker) paramStep(v types.Type, target types.Type) (middle types.Type, param types.Type, into bool) {
	T := &c.info.Types
	none := types.Invalid
	if v == types.Invalid || target == types.Invalid || T.IsUntyped(v) || T.ConvertibleTo(v, target) {
		return none, none, false
	}
	a, b := v, target
	depth := 0
	for ; depth < 64 && T.Under(a) == types.KindOptional && T.Under(b) == types.KindOptional; depth++ {
		a, b = T.Elem(T.Underlying(a)), T.Elem(T.Underlying(b))
	}
	if T.IsParam(a) == T.IsParam(b) {
		return none, none, false
	}
	param, into = a, false
	if T.IsParam(b) {
		param, into = b, true
	}
	middle = T.Underlying(param)
	if T.IsParam(middle) {
		// No one underlying type: what every type of the set is shown as.
		other := b
		if into {
			other = a
		}
		middle = c.stepForm(param, other)
	}
	if middle == types.Invalid || T.IsParam(middle) || T.Kind(middle) != types.KindFunc && T.Kind(middle) != types.KindOptional {
		// No form that every type of the set has, or one that is no function type.
		return none, none, false
	}
	for i := 0; i < depth; i++ {
		middle = T.Optional(middle)
	}
	if !T.ConvertibleTo(v, middle) || !T.ConvertibleTo(middle, target) {
		return none, none, false
	}
	if c.notWritten(v, middle) || c.notWritten(middle, target) {
		return none, none, false
	}
	return middle, param, into
}

// everyType names the types that a type parameter stands for, where the parameter is
// one side of a step or what the optionals of that side hold: "every type that `F` may
// stand for", and "every type that `F?` may be" for an optional of it.
func (c *checker) everyType(param types.Type, found types.Type, target types.Type, into bool) string {
	side := found
	if into {
		side = target
	}
	if side == param || side == types.Invalid {
		return "every type that `" + c.typeName(param) + "` may stand for"
	}
	return "every type that `" + c.typeName(side) + "` may be"
}

// stepForm returns, for a type parameter without one underlying type, the type that
// every type of its set is shown as by a conversion that changes a name alone, when
// that is one type for all of them and a function type under the optionals that other,
// the type on the far side of a step, has too: `(func() int)?` for `F Hook? | Gate?`
// and a `(mutating func() int)?`, and `func() int` for `F ~func() int | Ck` and a
// `mutating func() int`. It returns Invalid where the set has no such type.
func (c *checker) stepForm(param types.Type, other types.Type) types.Type {
	T := &c.info.Types
	set, known := T.StandsFor(param)
	if !known {
		return types.Invalid
	}
	form := types.Invalid
	for _, each := range set {
		a, b, depth := each, other, 0
		for T.Under(a) == types.KindOptional && T.Under(b) == types.KindOptional {
			a, b = T.Elem(T.Underlying(a)), T.Elem(T.Underlying(b))
			depth++
		}
		shown := T.Underlying(a)
		if T.IsParam(a) || T.Kind(shown) != types.KindFunc {
			return types.Invalid
		}
		for i := 0; i < depth; i++ {
			shown = T.Optional(shown)
		}
		if form != types.Invalid && shown != form {
			return types.Invalid
		}
		form = shown
	}
	return form
}

// renamedApart reports whether a value of type v is one of target under another name,
// where the two names are types of their own: `Hk` and `G` for `type Hk func() int` and
// `type G func() int`, or optionals of them, at any depth. A conversion says so, and
// nothing else does. Types with a cleanup method are left to the messages about them,
// and numbers, strings and booleans to the message that says no type converts by
// itself.
func (c *checker) renamedApart(v types.Type, target types.Type) bool {
	T := &c.info.Types
	if v == target || v == types.Invalid || target == types.Invalid || T.IsUntyped(v) || !T.Relabels(v, target) {
		return false
	}
	a, b := c.heldApart(v, target)
	return a != b && T.IsDefined(a) && T.IsDefined(b) && !T.IsParam(a) && !T.IsParam(b) && T.Underlying(a) == T.Underlying(b) && !T.IsBasic(a) && !T.HasCleanup(a) && !T.HasCleanup(b)
}

// renamedApartWrong reports a value stored where another type of the same form is
// asked for, when both types have names of their own (see renamedApart).
func (c *checker) renamedApartWrong(x operand, target types.Type, context string, decl int32) {
	T := &c.info.Types
	a, b := c.heldApart(x.typ, target)
	note := "`" + c.typeName(a) + "` and `" + c.typeName(b) + "` are built the same way, and they are two types with names of their own: a value goes from one such type to the other only where a conversion says so"
	if a != x.typ {
		note += ". The same holds for optionals of them, and `none` is given for `none` by the conversion between the optionals"
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", but " + context + " is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(x.node), Text: "expected `" + c.typeName(target) + "`, found `" + c.typeName(x.typ) + "`"},
		Notes:   []string{note},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	if o := T.Origin(a); o != types.Invalid && o == T.Origin(b) && c.keepsFields(a) {
		// Two instances of a type of another package, which does not show how it is made.
		d.Notes = []string{"`" + c.typeName(a) + "` and `" + c.typeName(b) + "` are instances of one type for different type arguments, and a value of the one is no value of the other"}
		c.report(d)
		return
	}
	if found, told := c.toldByName(x.typ, target); told {
		shown := x.node
		if c.oneOfSeveral(x.node) {
			shown = 0 // the call gives several values, and no part of it is this one
		}
		d.Notes, d.Help = []string{c.toldNote(found)}, c.madeInstead(found, x.typ, target, shown)
	} else if c.oneOfSeveral(x.node) {
		d.Help = []string{"store the values of the call in variables, and convert the one that is `" + c.typeName(x.typ) + "`: `" + c.convName(target) + "(...)`"}
	} else {
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.convName(target) + "(" + c.tree.Text(x.node) + ")", Text: "convert it"}}
	}
	c.report(d)
}

// keepsFields reports whether t is a struct with a field that belongs to another package: what
// its fields mean is known there only.
func (c *checker) keepsFields(t types.Type) bool {
	T := &c.info.Types
	if T.Under(t) != types.KindStruct {
		return false
	}
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); c.hidden(f.Name, f.Pkg) {
			return true
		}
	}
	return false
}

// wholeNote says why a function that takes parameter i by `inout var` does not stand
// where a function that takes it by `inout` is asked for: sig is its type, and target
// the type that is asked for.
func (c *checker) wholeNote(sig types.Type, i int, target types.Type) string {
	T := &c.info.Types
	if t := T.At(sig, i); T.CalledUnder(t) {
		return "a function that takes a function value by `inout var` may put another one in the caller's variable, and one that is called through `" + c.typeName(target) + "` may be lent a function value that is not the caller's to replace, as one that borrows"
	}
	if t := T.At(sig, i); T.LendsUnder(t) {
		return "a function that takes an interface value by `inout var` may give the caller's variable another value, and one that is called through `" + c.typeName(target) + "` may be lent a value of any type that implements `" + c.typeName(t) + "`, in whose place another `" + c.typeName(t) + "` may not fit"
	}
	return "a function that takes a slice by `inout var` may grow it, and one that is called through `" + c.typeName(target) + "` may be lent a window, which cannot grow"
}

// assignable checks one value of a call that returns several: a value of type v, stored
// where the target type is needed. what names the value, and index is its position
// among the values of the node at. The implicit conversions it goes through are
// recorded under that node and position.
func (c *checker) assignable(v types.Type, target types.Type, at int32, index int, what string, context string, decl int32) bool {
	T := &c.info.Types
	if v == types.Invalid || target == types.Invalid || T.GivenUp(target) || T.AssignableTo(v, target) {
		return true
	}
	if w := c.way(typed(v), target); w.state == wayFound {
		if c.storedAsInterface(c.span(at), v, w.steps) {
			return false
		}
		c.info.Parts = append(c.info.Parts, PartConv{Node: at, Index: int32(index), Conv: c.steps(w.steps, v)})
		return true
	}
	if c.unsaid(v, target) {
		c.cleanupUnsaid(at, what+" is of type `"+c.typeName(v)+"`", v, target, context, decl)
		return false
	}
	if in := c.wrappedUnsaid(v, target); in != types.Invalid {
		// One result of a call: a value that the call made, which is given away.
		c.cleanupUnsaidIn(at, what+" is of type `"+c.typeName(v)+"`", v, in, target, context, decl, true, false)
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.WrongType,
		Message: what + " is of type `" + c.typeName(v) + "`, but " + context + " is `" + c.typeName(target) + "`",
		Primary: diag.Label{Span: c.span(at), Text: "expected `" + c.typeName(target) + "`, found `" + c.typeName(v) + "`"},
	}
	if decl != 0 {
		d.Related = []diag.Label{{Span: c.span(decl), Text: context + " is declared here"}}
	}
	if T.IsDynamic(target) {
		l := c.lack(v, target, c.flaw(v, target))
		if l.told {
			return false
		}
		d.Code = l.code
		d.Message = what + " is of type `" + c.typeName(v) + "`, which does not implement `" + c.typeName(target) + "`: it " + l.reason
		d.Primary.Text = context + " is " + c.a(target)
		related := l.related
		related = append(related, d.Related...)
		d.Related = related
		d.Notes, d.Help = l.notes, l.help
	}
	c.report(d)
	return false
}

// condition checks the condition of an `if`, a `for` or a `case`.
func (c *checker) condition(x *operand, keyword string) {
	T := &c.info.Types
	c.single(x)
	if x.mode == modeInvalid {
		return
	}
	if T.IsBoolean(x.typ) {
		c.defaultType(x)
		return
	}
	if c.wraps(x.typ) {
		c.mayBeAbsent(*x, "the condition of this `"+keyword+"` "+c.lost(x.typ)+": `"+c.text(x.node)+"` is not a boolean", false)
		x.mode = modeInvalid
		return
	}
	d := diag.Diagnostic{
		Code:    diag.NotBoolean,
		Message: "the condition of this `" + keyword + "` is " + c.kindOf(*x) + ", not a boolean",
		Primary: diag.Label{Span: c.span(x.node), Text: "`" + keyword + "` needs a value that is `true` or `false`"},
		Notes:   []string{"comeback, like Go, does not read a number or a string as true or false"},
	}
	switch {
	case T.IsNumeric(x.typ):
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.tree.Text(x.node) + " != 0", Text: "compare it with zero"}}
	case T.IsString(x.typ):
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: c.tree.Text(x.node) + " != \"\"", Text: "compare it with the empty string"}}
	case c.packedCondition(&d, *x), c.readAtomic(&d, x.node, x.typ, T.IsBoolean), c.stillToCome(&d, x.node, x.typ, T.IsBoolean):
	default:
		c.starWanted(&d, x.node, x.typ, false, T.IsBoolean)
	}
	c.defaultType(x)
	c.report(d)
	x.mode = modeInvalid
}

// ---- Operators

func isComparison(op syntax.Kind) bool {
	switch op {
	case syntax.Equal, syntax.NotEqual, syntax.Less, syntax.LessEqual, syntax.Greater, syntax.GreaterEqual:
		return true
	}
	return false
}

// pointerAsked returns, for a place x written under `&` as the value node of a
// `return` whose result is a pointer to the type of the place, or an optional of such
// a pointer, the result type that hands out the value itself: `T`, or `T?`, with the
// error of a function that can fail. It returns "" for every other `&`.
func (c *checker) pointerAsked(node int32, x operand) string {
	T := &c.info.Types
	if node != c.returning || c.returningTo == types.Invalid || x.typ == types.Invalid {
		return ""
	}
	fails := ""
	if f := c.info.Funcs[c.returnsFrom()]; f.Fails {
		fails = " ! " + c.text(c.errNode(c.returnsFrom()))
	}
	switch to := c.returningTo; {
	case T.Kind(to) == types.KindPointer && T.Elem(to) == x.typ:
		return c.typeName(x.typ) + fails
	case T.Kind(to) == types.KindOptional && T.Kind(T.Elem(to)) == types.KindPointer && T.Elem(T.Elem(to)) == x.typ:
		return c.typeName(T.Optional(x.typ)) + fails
	}
	return ""
}

func (c *checker) unary(node int32) operand {
	x := c.unaryOf(node)
	if op := c.tree.Node(node).Op; x.mode != modeInvalid && op != syntax.And && op != syntax.Mul && op != syntax.Arrow && c.computedElsewhere(node, x.typ) {
		return invalid()
	}
	return x
}

// unaryOf is unary without the rule on types with a cleanup method.
func (c *checker) unaryOf(node int32) operand {
	n := c.tree.Node(node)
	T := &c.info.Types
	switch n.Op {
	case syntax.And:
		before := len(c.diags)
		x := c.expr(n.A)
		if x.mode == modeInvalid {
			if kind := c.tree.Node(c.strip(n.A)).Kind; (kind == syntax.NodeOr || kind == syntax.NodeTypeAssert) && len(c.diags) == before+1 && c.diags[before].Code == diag.MovedOutOfPlace {
				// The value cannot be taken out of where it is, and the program did
				// not ask for that: it wrote `&`, a borrow, where none can stand.
				if or := c.tree.Node(c.strip(n.A)); or.Kind == syntax.NodeOr && T.OnlyFails(c.info.TypeOf[c.strip(or.A)]) {
					// The program looks at an error: the report says how that is done.
					return invalid()
				}
				c.diags[before] = diag.Diagnostic{
					Code:    diag.BorrowMisplaced,
					Message: "`&` cannot be used here",
					Primary: diag.Label{Span: source.Span{Start: n.Span.Start, End: n.Span.Start + 1}, Text: "a borrow is not a value that can be stored, returned or computed with"},
					Notes: []string{
						"`&` lends a place for a call or to a local variable: it is written on an argument for an `inout` parameter, on the value of a local variable (`v := &x`), after `range`, before what `if v := ...`, `or` and a type assertion unwrap, and on the arguments of `swap`, `replace`, `take` and `pop`",
						"without the `&` the value would be taken out of where it is, which this place does not allow",
					},
					Help: []string{"to use the value where it is, declare a local variable for the borrow, `v := " + c.unwrapped(node) + "`, and use `v`"},
				}
			}
			return invalid()
		}
		at := c.ampSpan(n.A)
		wanted := node == c.forNode && c.sharedFor(c.forType, x.typ)
		d := diag.Diagnostic{
			Code:    diag.BorrowMisplaced,
			Message: "`&` cannot be used here",
			Primary: diag.Label{Span: source.Span{Start: n.Span.Start, End: n.Span.Start + 1}, Text: "a borrow is not a value that can be stored, returned or computed with"},
			Notes: []string{
				"`&` lends a place for a call or to a local variable: it is written on an argument for an `inout` parameter, on the value of a local variable (`v := &x`), after `range`, before what `if v := ...`, `or` and a type assertion unwrap, and on the arguments of `swap`, `replace`, `take` and `pop`",
				"comeback has no pointers to variables; a value that lives on the heap is made with `new` and has the type `*T`",
			},
			Fixes: []diag.Fix{{Span: at, Replacement: "", Text: "remove the `&`"}},
		}
		if inner := c.strip(n.A); c.tree.Node(inner).Kind == syntax.NodeCompositeLit {
			d.Message = "`&` before a literal does not exist in comeback"
			d.Primary.Text = "this would be Go's pointer to a new value"
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "new(" + c.tree.Text(n.A) + ")", Text: "to put the value on the heap, write `new`"}}
			if d.Help = []string{sharedOffer(c.tree.Text(n.A))}; node == c.returning && T.IsShared(c.returningTo) || wanted {
				d.Fixes[0].Replacement, d.Fixes[0].Text = "shared("+c.tree.Text(n.A)+")", "to share the value, write `shared`"
				d.Help = []string{}
			}
			if node == c.sharing {
				d.Fixes = []diag.Fix{{Span: at, Replacement: "", Text: "remove the `&`: `shared` takes the value itself, and moves it to the heap"}}
				d.Help = []string{}
			}
		} else if wanted && x.root != 0 && c.tree.Node(inner).Kind == syntax.NodeIdent && !c.info.Objects[x.root].Param {
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "shared(" + c.tree.Text(inner) + ")", Text: "to share the value, write `shared`, which takes `" + c.text(inner) + "` over"}}
		} else if help := c.pointerField(node, x); len(help) > 0 {
			// Without the `&` the value would be no pointer either.
			place := c.text(inner)
			d.Primary.Text = "this would be a pointer to `" + place + "`, a place that something else owns"
			d.Notes = []string{"comeback has no pointers to variables, fields or elements: " + c.a(T.Pointer(x.typ)) + " owns a value that lives on the heap, and is made with `new`"}
			d.Fixes = []diag.Fix{}
			d.Help = help
			if c.tree.Node(inner).Kind == syntax.NodeIdent && x.root != 0 && !c.info.Objects[x.root].Param && !c.captured(x.root) && c.info.Objects[x.root].Func == c.fn {
				d.Help = append(d.Help, "to give the field the value itself, on the heap, write `new("+place+")`")
			}
		} else if view := c.viewWay(node); len(view) > 0 && !T.IsCopy(x.typ) {
			d.Help = view
		} else if result := c.pointerAsked(node, x); result != "" {
			// A pointer to the place is what the function promises: without the
			// `&` the value would be no pointer either, so nothing is deleted.
			place := c.text(inner)
			d.Primary.Text = "this would be a pointer to `" + place + "`, a place that something else owns"
			d.Notes = []string{"comeback has no pointers to variables, fields or elements: " + c.a(T.Pointer(x.typ)) + " owns a value that lives on the heap, and is made with `new`"}
			d.Fixes = []diag.Fix{}
			d.Help = []string{"to hand out the value itself, declare the result `" + result + "` and return `" + place + "`: a value of a copy type is copied, and one of a move type is cloned, or taken out with `replace`"}
			if from := c.lentParams(x, n.A); len(from) == 1 && !(T.Kind(c.returningTo) == types.KindOptional && c.info.Funcs[c.fn].Fails) {
				// What the program asks for is what the clause says.
				d.Help = []string{"to lend the caller the value where it is, declare the result `" + result + " from " + c.info.Objects[from[0]].Name + "` and return `" + place + "`"}
				if T.IsCopy(x.typ) {
					d.Help = append(d.Help, "to give the caller a value of its own, declare the result `"+result+"` and return `"+place+"`, which is a copy")
				} else if c.cloneable(x.typ) {
					d.Help = append(d.Help, "to give the caller a value of its own, declare the result `"+result+"` and return `clone("+place+")`")
				}
			} else {
				d.Help = append(d.Help, "to let the caller use the value where it is, take a function and call it with the place: `use("+place+")` for a parameter `use func("+c.typeName(x.typ)+")`, or `change(&"+place+")` for `change func(_ inout "+c.typeName(x.typ)+")`")
			}
		}
		c.report(d)
		return invalid()
	case syntax.Mul:
		return c.deref(node)
	case syntax.Arrow:
		return c.receive(node)
	}
	if n.Op == syntax.Not {
		c.ask(n.A, askNot, node)
	}
	x := c.expr(n.A)
	c.single(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	if (n.Op == syntax.Add || n.Op == syntax.Sub || n.Op == syntax.Xor) && !T.IsUntyped(x.typ) && c.isEnum(x.typ) {
		x.node = n.A
		c.enumOperator(source.Span{Start: n.Span.Start, End: c.span(n.A).Start}, n.Op.String(), x, operand{}, x)
		return invalid()
	}
	ok, needs := false, ""
	switch n.Op {
	case syntax.Add, syntax.Sub:
		ok, needs = T.IsNumeric(x.typ), "a number"
	case syntax.Not:
		ok, needs = T.IsBoolean(x.typ), "a boolean"
	case syntax.Xor:
		ok, needs = T.IsInteger(x.typ), "an integer"
	}
	op := n.Op.String()
	if !ok && c.wraps(x.typ) && c.orOperand == node {
		c.prefixBeforeOr(node, x, op, needs)
		return invalid()
	}
	if !ok && c.wraps(x.typ) {
		c.mayBeAbsent(x, "`"+op+"` needs "+needs+", and `"+c.text(n.A)+"` "+c.lost(x.typ), true)
		return invalid()
	}
	if !ok && T.IsCell(x.typ) {
		x.node = n.A
		c.cellOperand(n.Span, x, "has no operator `"+op+"`")
		return invalid()
	}
	if !ok {
		d := diag.Diagnostic{
			Code:    diag.InvalidOperation,
			Message: "`" + op + "` needs " + needs + ", and `" + c.text(n.A) + "` is " + c.describe(x),
			Primary: diag.Label{Span: n.Span, Text: "`" + op + "` cannot be applied to " + c.kindOf(x)},
		}
		if n.Op == syntax.Not && T.IsNumeric(x.typ) {
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: c.tree.Text(n.A) + " == 0", Text: "to test a number for zero, compare it"}}
		}
		takes := func(elem types.Type) bool {
			return n.Op == syntax.Not && T.IsBoolean(elem) || n.Op == syntax.Xor && T.IsInteger(elem) || n.Op != syntax.Not && n.Op != syntax.Xor && T.IsNumeric(elem)
		}
		if !c.readAtomic(&d, n.A, x.typ, takes) && !c.stillToCome(&d, n.A, x.typ, takes) && !c.starWanted(&d, n.A, x.typ, false, takes) {
			c.forEvery(&d, x.typ, needOf(n.Op, true))
		}
		if n.Op == syntax.Not && T.IsNumeric(c.packedValue(x.typ)) {
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: c.packedAs(n.A) + ".Get() == 0", Text: "read the value, and compare it with zero"}}
		}
		c.report(d)
		return invalid()
	}
	if x.mode != modeConst {
		return operand{mode: modeValue, typ: x.typ}
	}
	val := x.val
	switch n.Op {
	case syntax.Sub:
		if val.Kind == constant.Float {
			val = constant.MakeFloat(-val.F)
		} else {
			val = constant.MakeInt(constant.Neg(val.I))
		}
	case syntax.Not:
		val = constant.MakeBool(!val.B)
	case syntax.Xor:
		if T.IsUnsigned(x.typ) {
			mask, _ := constant.Shl(constant.FromUint64(1), uint(T.Bits(x.typ)))
			mask, _ = constant.Sub(mask, constant.FromUint64(1))
			r, _ := constant.Xor(val.I, mask)
			val = constant.MakeInt(r)
		} else {
			r, fits := constant.Not(val.I)
			if !fits {
				c.tooLarge(node)
				return invalid()
			}
			val = constant.MakeInt(r)
		}
	}
	if !T.IsUntyped(x.typ) {
		v, fits := c.represent(val, x.typ, node)
		if !fits {
			return invalid()
		}
		val = v
	}
	return operand{mode: modeConst, typ: x.typ, val: val}
}

// tooLarge reports a constant expression whose value passed the compiler's limit.
func (c *checker) tooLarge(node int32) {
	c.report(diag.Diagnostic{
		Code:    diag.ConstantOverflow,
		Message: "the value of this constant expression is too large",
		Primary: diag.Label{Span: c.span(node), Text: "needs more than " + strconv.Itoa(constant.Bits) + " bits"},
		Notes:   []string{"integer constants are exact up to " + strconv.Itoa(constant.Bits) + " bits in this compiler"},
	})
}

// class sorts the untyped types into booleans, strings and numbers.
func class(t types.Type) int {
	switch t {
	case types.UntypedBool:
		return 0
	case types.UntypedString:
		return 1
	case types.UntypedNull:
		return 3
	}
	return 2
}

// unify gives two operands of one operation a common type: an untyped operand takes
// the type of the other, and two untyped numbers take the wider kind. It returns false
// when the types do not go together, and leaves the report to the caller. An operand
// may come back invalid, when a constant did not fit; that has been reported.
//
// In a comparison one side may also be wrapped to the type of the other, as the `h` of
// `c.head == h` is when `c.head` is optional. both says whether that may happen to y
// too: the value of a `switch` is compared with every case and keeps its type.
func (c *checker) unify(x *operand, y *operand, comparison bool, both bool) bool {
	T := &c.info.Types
	if x.mode != modeInvalid && y.mode != modeInvalid && x.typ == types.UntypedNull && y.typ == types.UntypedNull {
		// The null pointer compares with a raw pointer, which gives it a type, and
		// with nothing else: here neither side has one.
		c.nullAlone(x.node)
		x.mode = modeInvalid
		return true
	}
	xu, yu := T.IsUntyped(x.typ), T.IsUntyped(y.typ)
	wrap := func(from *operand, to *operand) bool {
		w := c.way(*from, to.typ)
		switch {
		case w.state == wayFound && (len(w.steps) > 0 || T.IsUntyped(from.typ)):
			c.follow(from, w, to.typ)
			return true
		case w.state == wayAmbiguous && c.caseNode != 0 && from.node == c.caseTag:
			c.ambiguousCase(*from, w)
			from.mode = modeInvalid
			return true
		case w.state == wayAmbiguous:
			c.ambiguous(*from, w, "the other side of the comparison")
			from.mode = modeInvalid
			return true
		}
		return false
	}
	switch {
	case comparison && xu && !yu && (c.wraps(y.typ) || T.IsInterface(y.typ)):
		return wrap(x, y)
	case comparison && yu && !xu && both && (c.wraps(x.typ) || T.IsInterface(x.typ)):
		return wrap(y, x)
	case xu && yu:
		if class(x.typ) != class(y.typ) {
			return false
		}
		if class(x.typ) == 2 {
			// Integer, character, floating point: the later one wins.
			wide := max(x.typ, y.typ)
			x.typ, y.typ = wide, wide
		}
		return true
	case xu:
		return c.convertUntyped(x, y.typ)
	case yu:
		return c.convertUntyped(y, x.typ)
	}
	if x.typ == y.typ {
		return true
	}
	if !comparison {
		return false
	}
	if T.AssignableTo(x.typ, y.typ) || T.AssignableTo(y.typ, x.typ) {
		return true
	}
	// When each side could be wrapped to the type of the other, as an `any` and an
	// `any?` can, the answer must not depend on which one stands on the left: a T is
	// made a T?, and nothing is stored in an interface for the sake of a comparison.
	if both && c.viaInterface(*x, y.typ) && !c.viaInterface(*y, x.typ) && c.way(*y, x.typ).state == wayFound {
		return wrap(y, x)
	}
	return wrap(x, y) || (both && wrap(y, x))
}

// viaInterface reports whether the way of a value to a type puts it into an
// interface value.
func (c *checker) viaInterface(x operand, target types.Type) bool {
	w := c.way(x, target)
	if w.twice {
		// An optional that the interface of an optional interface could hold.
		return true
	}
	for _, step := range w.steps {
		if step.Kind == ConvInterface {
			return true
		}
	}
	return false
}

// unifies reports whether two values could stand on the two sides of an operator,
// without recording or reporting anything.
func (c *checker) unifies(x operand, y operand, comparison bool) bool {
	T := &c.info.Types
	xu, yu := T.IsUntyped(x.typ), T.IsUntyped(y.typ)
	switch {
	case xu && yu:
		return class(x.typ) == class(y.typ)
	case xu:
		return c.fitsKind(x.typ, y.typ)
	case yu:
		return c.fitsKind(y.typ, x.typ)
	}
	return x.typ == y.typ || (comparison && (T.AssignableTo(x.typ, y.typ) || T.AssignableTo(y.typ, x.typ)))
}

// conversionFix offers to convert one side of an operation on two numeric types.
func (c *checker) conversionFix(x operand, y operand) []diag.Fix {
	T := &c.info.Types
	for _, pair := range [][2]operand{{x, y}, {y, x}} {
		// A member beside an integer: its number is compared.
		member, number := pair[0], pair[1]
		if member.mode != modeNone && number.mode != modeNone && !T.IsUntyped(member.typ) && !T.IsUntyped(number.typ) && c.isEnum(member.typ) && T.IsInteger(number.typ) {
			return []diag.Fix{{
				Span:        c.span(member.node),
				Replacement: c.typeName(number.typ) + "(" + c.tree.Text(member.node) + ")",
				Text:        "convert the member to its number",
			}}
		}
	}
	if T.IsUntyped(x.typ) || T.IsUntyped(y.typ) || !T.IsNumeric(x.typ) || !T.IsNumeric(y.typ) {
		return []diag.Fix{}
	}
	// Convert toward the type that loses less: an integer becomes a float, and a
	// narrow type becomes the wide one.
	from, to := y, x
	switch {
	case T.IsFloat(x.typ) != T.IsFloat(y.typ):
		if T.IsFloat(y.typ) {
			from, to = x, y
		}
	case T.Bits(y.typ) > T.Bits(x.typ):
		from, to = x, y
	}
	if c.notWritten(from.typ, to.typ) {
		return []diag.Fix{}
	}
	return []diag.Fix{{
		Span:        c.span(from.node),
		Replacement: c.typeName(to.typ) + "(" + c.tree.Text(from.node) + ")",
		Text:        "convert one side to the type of the other",
	}}
}

// paramWithoutEquality finds, in a type whose values hold values of other types in
// themselves, a type parameter that may stand for a type without `==`, or Invalid.
func (c *checker) paramWithoutEquality(typ types.Type, depth int) types.Type {
	T := &c.info.Types
	if typ == types.Invalid || depth > 16 {
		return types.Invalid
	}
	if T.IsParam(typ) {
		if T.Comparable(typ) {
			return types.Invalid
		}
		return typ
	}
	switch T.Kind(T.Underlying(typ)) {
	case types.KindArray, types.KindOptional:
		return c.paramWithoutEquality(T.Elem(typ), depth+1)
	case types.KindStruct:
		u := T.Underlying(typ)
		for i := 0; i < T.NumFields(u); i++ {
			if p := c.paramWithoutEquality(T.Field(u, i).Type, depth+1); p != types.Invalid {
				return p
			}
		}
	}
	return types.Invalid
}

// neverCompared reports whether a type has no `==` whatever its type parameters stand
// for: it holds, in itself, a value of a type that is never compared, such as a slice or a cell.
func (c *checker) neverCompared(typ types.Type, depth int) bool {
	T := &c.info.Types
	if typ == types.Invalid || depth > 16 || T.IsParam(typ) {
		return false
	}
	switch T.Kind(T.Underlying(typ)) {
	case types.KindArray, types.KindOptional:
		return c.neverCompared(T.Elem(typ), depth+1)
	case types.KindStruct:
		if T.IsCell(typ) {
			return true
		}
		u := T.Underlying(typ)
		for i := 0; i < T.NumFields(u); i++ {
			if c.neverCompared(T.Field(u, i).Type, depth+1) {
				return true
			}
		}
		return false
	}
	return !T.Comparable(typ)
}

// holdsOwnCell reports whether a type holds a cell whatever its type parameters stand for.
func (c *checker) holdsOwnCell(typ types.Type) bool {
	T := &c.info.Types
	if !T.HoldsCell(typ) || T.IsParam(typ) {
		return false
	}
	under := T.Underlying(typ)
	switch T.Kind(under) {
	case types.KindArray, types.KindOptional:
		return c.holdsOwnCell(T.Elem(under))
	case types.KindStruct:
		if T.IsCell(typ) {
			return true
		}
		for i := range T.NumFields(under) {
			if c.holdsOwnCell(T.Field(under, i).Type) {
				return true
			}
		}
		return false
	}
	return !T.Mentions(typ)
}

// noEquality says why the values of a type have no `==`, and what to do in its
// place: the notes and the help of a message. `==`, `!=` and a `switch` say the same.
func (c *checker) noEquality(typ types.Type) ([]string, []string) {
	T := &c.info.Types
	if p := c.paramWithoutEquality(typ, 0); p != types.Invalid && p != typ && !c.neverCompared(typ, 0) {
		// A type made with a type parameter that may stand for a type without `==`.
		name := "`" + c.typeName(p) + "`"
		return []string{c.a(typ) + " can be compared when " + name + " can, and " + name + " stands for every type its constraint admits, also for one that has no `==`"},
			[]string{"give " + name + " the constraint `comparable`" + c.inPlace(p)}
	}
	if T.IsParam(typ) {
		name := "`" + c.typeName(typ) + "`"
		return []string{name + " stands for every type that its constraint admits, also for one that has no `==`"},
			[]string{"give " + name + " the constraint `comparable`" + c.howGiven(typ)}
	}
	at, held := typ, T.Kind(typ) == types.KindOptional
	if held {
		at = T.Elem(typ)
	}
	if _, _, ok := c.cursorOf(at); ok {
		if held {
			return []string{"`==` asks of two cursors whether they are the same place of the same graph; an optional of `" + c.typeName(at) + "`, a type that is declared over a cursor, has no `==`"},
				[]string{"take the cursor out first, as in `if q := ... { ... }`, and compare that"}
		}
		return []string{"`==` and `!=` ask of two cursors of one type whether they are the same place of the same graph"}, []string{}
	}
	if u := T.Underlying(typ); T.Kind(u) == types.KindOptional && u != typ {
		if _, _, ok := c.cursorOf(T.Elem(u)); ok {
			return []string{"`==` compares two optionals of cursors, and `" + c.typeName(typ) + "` is a type of its own, which is declared over one"},
				[]string{"convert the value to the optional, as in `" + c.typeName(u) + "(x)`, and compare that"}
		}
	}
	if u := T.Underlying(typ); T.Kind(u) == types.KindArray {
		if _, _, ok := c.cursorOf(T.Elem(u)); ok {
			return []string{"`==` compares two cursors, and no array of cursors"}, []string{"compare the elements, one by one"}
		}
	}
	switch {
	case T.Under(typ) == types.KindArray && T.IsView(T.Elem(T.Underlying(typ))) && c.refersTo(T.Elem(T.Underlying(typ))):
		notes, _ := c.noEquality(T.Elem(T.Underlying(typ)))
		return notes, []string{"compare the fields that matter of each element, one by one"}
	case T.Under(typ) == types.KindStruct && T.IsView(typ) && c.refersTo(typ):
		return []string{c.a(typ) + " is a view, and a field of it borrows: two views may refer to the same values or to equal ones, and `==` would not say which is meant"},
			[]string{"compare the fields that matter, one by one"}
	case T.HoldsCell(typ) && (!T.Mentions(typ) || c.holdsOwnCell(typ)):
		what := "a cell"
		if !T.IsCell(typ) {
			what = c.a(typ) + " holds a cell, and a cell"
		}
		return []string{what + " is never compared: a comparison would read what the cell holds, which another may be writing while the value is lent for reading"},
			[]string{"give the type a method that compares, written by the code that knows when its cells may be read"}
	case T.IsPartial(typ):
		if T.NumFields(T.Underlying(typ)) == 1 && T.Field(T.Underlying(typ), 0).Name == "_" {
			return []string{c.notSeen(typ)}, []string{"write a function of C that compares two of them, in a `.c` file of the package"}
		}
		return []string{c.notSeen(typ)}, []string{"compare the fields that matter, one by one"}
	case T.Under(typ) == types.KindResult:
		return []string{"a result is a value or an error; it is handled, not compared"},
			[]string{"take the value out first, with `or` or with `if v := ...`, and compare that"}
	case T.Under(typ) == types.KindOptional:
		inner, _ := c.noEquality(T.Elem(typ))
		why := "slices and maps have no `==`"
		if len(inner) > 0 && !strings.HasPrefix(inner[0], "slices and maps") {
			why = inner[0]
		}
		return []string{"an optional can be compared when the type it holds can, and `" + c.typeName(T.Elem(typ)) + "` cannot: " + why},
			[]string{"to ask whether a value is there, compare with `none`"}
	case T.IsUnion(typ):
		return []string{"a union can be compared when every member can, and slices and maps have no `==`"},
			[]string{"switch on the type it holds, and compare the members"}
	case T.Under(typ) == types.KindFunc:
		return []string{"function values are never compared: two of them are the same function only if they are one value, and a value has one owner"}, []string{}
	case T.Under(typ) == types.KindPointer:
		help := []string{}
		if T.Comparable(T.Elem(typ)) {
			help = []string{"to compare what they point at, write `*` before each side, as in `*p == *q`"}
		}
		return []string{"an owning pointer is the only pointer to its value, so two of them are never the same"}, help
	case T.IsShared(typ):
		help := []string{}
		if T.Comparable(T.Elem(typ)) {
			help = []string{"to compare the values that are shared, write `*` before each side, as in `*a == *b`"}
		} else {
			help = []string{"compare what tells two of the values apart, such as a name or a number"}
		}
		help = append(help, c.sameInstead()...)
		return []string{sharedCompared}, help
	}
	if part, field := c.partWithoutEquality(typ, "", 0); part != types.Invalid && part != typ {
		// A struct or an array: the part that has no `==` is named, with its reason.
		in := ""
		if field != "" {
			in = " in its field `" + field + "`"
		}
		help := []string{}
		var what, why string
		switch T.Under(part) {
		case types.KindFunc:
			what, why = "a function", "function values are never compared"
		case types.KindPointer:
			what, why = "an owning pointer", "an owning pointer is the only pointer to its value, so two of them are never the same"
		case types.KindShared:
			what, why = "a shared value", sharedCompared
			help = c.sameInstead()
		case types.KindResult:
			what, why = "a result", "a result is handled, not compared"
		case types.KindMap:
			what, why = "a map", "slices and maps have no `==`"
		default:
			what, why = "a slice", "slices and maps have no `==`"
			help = []string{"compare the lengths and then the elements, one by one"}
		}
		if T.HoldsCell(part) {
			what, why = "a cell", "a cell is never compared"
		}
		if T.IsPartial(part) {
			what, why = c.a(part), c.notSeen(part)
			help = []string{"compare the fields that matter, one by one"}
		}
		return []string{c.a(typ) + " holds " + what + in + ", and " + why}, help
	}
	if k := T.Under(typ); T.Kind(typ) == types.KindNamed && (k == types.KindSlice || k == types.KindMap) {
		return []string{c.a(typ) + " is " + pick(k == types.KindMap, "a map", "a slice") + ", and slices and maps have no `==`"},
			[]string{"compare the lengths and then the elements, one by one"}
	}
	return []string{"slices and maps have no `==`, and neither has a struct or an array that holds one"},
		[]string{"compare the lengths and then the elements, one by one"}
}

// partWithoutEquality finds, in a struct, an array or an optional, the first part
// whose values have no `==` by what it is, and the fields that lead to it, as
// `head.next`. It returns the type itself for a type that is such a part.
func (c *checker) partWithoutEquality(typ types.Type, path string, depth int) (types.Type, string) {
	T := &c.info.Types
	if typ == types.Invalid || depth > 16 || T.IsParam(typ) || T.Comparable(typ) {
		return types.Invalid, ""
	}
	if T.IsPartial(typ) {
		return typ, path
	}
	switch T.Kind(T.Underlying(typ)) {
	case types.KindArray, types.KindOptional:
		return c.partWithoutEquality(T.Elem(typ), path, depth+1)
	case types.KindStruct:
		u := T.Underlying(typ)
		for i := 0; i < T.NumFields(u); i++ {
			f := T.Field(u, i)
			name := f.Name
			if path != "" {
				name = path + "." + f.Name
			}
			if part, at := c.partWithoutEquality(f.Type, name, depth+1); part != types.Invalid {
				return part, at
			}
		}
		return types.Invalid, ""
	}
	return typ, path
}

// binaryOp checks `x op y` for every operator but the shifts. node is the expression
// or, for `x op= y`, the assignment.
func (c *checker) binaryOp(node int32, op syntax.Kind, x operand, y operand) operand {
	was := c.operands
	c.operands = true
	r := c.binaryOpOf(node, op, x, y)
	c.operands = was
	if r.mode != modeInvalid && !isComparison(op) && c.computedElsewhere(node, r.typ) {
		return invalid()
	}
	return r
}

// binaryOpOf is binaryOp without the rule on types with a cleanup method.
func (c *checker) binaryOpOf(node int32, op syntax.Kind, x operand, y operand) operand {
	T := &c.info.Types
	if x.mode == modeInvalid || y.mode == modeInvalid {
		return invalid()
	}
	text := op.String()
	at := c.between(x.node, y.node, text)
	comparison := isComparison(op)
	for _, side := range []operand{x, y} {
		if side.mode != modeNone && T.IsCell(side.typ) {
			c.cellOperand(at, side, "has no operator `"+text+"`")
			return invalid()
		}
	}
	if !comparison && op != syntax.LogicalAnd && op != syntax.LogicalOr {
		// Before a constant on the other side is taken for a member: `s + 5` is
		// arithmetic whatever the 5 is.
		for _, side := range []operand{x, y} {
			if side.mode != modeNone && !T.IsUntyped(side.typ) && c.isEnum(side.typ) {
				c.enumOperator(at, text, x, y, side)
				return invalid()
			}
		}
	}
	before, after := x, y
	if op == syntax.Equal || op == syntax.NotEqual {
		// A value compared with an interface value is stored in one first. When its
		// own type has no `==`, the comparison could only panic.
		for _, side := range []operand{before, after} {
			other := after
			if side.node == after.node {
				other = before
			}
			if side.mode == modeNone || other.mode == modeNone || T.IsUntyped(side.typ) || T.IsUntyped(other.typ) || T.Comparable(side.typ) || !c.viaInterface(side, other.typ) || c.way(side, other.typ).state != wayFound {
				continue
			}
			notes := []string{"two interface values are equal when they hold values of the same type that are equal; for a type without `==` there is no answer, and the comparison stops the program with a panic"}
			why, help := c.noEquality(side.typ)
			notes = append(notes, why...)
			if p := c.paramWithoutEquality(side.typ, 0); p == types.Invalid || c.neverCompared(side.typ, 0) {
				help = []string{} // it is about two values of that type, and not about a constraint
			}
			c.report(diag.Diagnostic{
				Code:    diag.NotComparable,
				Message: "`" + c.text(side.node) + "` is of type `" + c.typeName(side.typ) + "`, whose values cannot be compared with `" + text + "`",
				Primary: diag.Label{Span: at, Text: "`" + text + "` is not defined on `" + c.typeName(side.typ) + "`"},
				Related: []diag.Label{{Span: c.span(side.node), Text: "this would be stored in " + c.a(other.typ) + " and then compared"}},
				Notes:   notes,
				Help:    help,
			})
			return invalid()
		}
	}
	if !c.unify(&x, &y, comparison, true) {
		// An optional or a result on one side, whose value would go with the other side.
		if c.unwrapFirst(before, after, "`"+text+"` needs a value on each side", comparison) {
			return invalid()
		}
		d := diag.Diagnostic{
			Code:    diag.MismatchedTypes,
			Message: "`" + c.text(x.node) + " " + text + " " + c.text(y.node) + "` mixes two types: " + c.kindOf(before) + " and " + c.kindOf(after),
			Primary: diag.Label{Span: at, Text: "`" + text + "` needs both sides to be of one type"},
			Related: []diag.Label{
				{Span: c.span(x.node), Text: "this is " + c.kindOf(before)},
				{Span: c.span(y.node), Text: "this is " + c.kindOf(after)},
			},
			Notes: []string{"comeback, like Go, never converts between types by itself"},
			Fixes: c.conversionFix(before, after),
		}
		c.toldBeside(&d, before, after)
		for _, pair := range [][2]operand{{before, after}, {after, before}} {
			other := pair[1]
			takes := func(elem types.Type) bool {
				return elem == other.typ || T.IsUntyped(other.typ) && c.way(other, elem).state == wayFound
			}
			c.starWanted(&d, pair[0].node, pair[0].typ, false, takes)
			c.stillToCome(&d, pair[0].node, pair[0].typ, takes)
			c.cursorBeside(&d, pair[0], other)
		}
		if !c.packedOperands(&d, op, before, after) && !c.readAtomic(&d, x.node, before.typ, allTypes) {
			c.readAtomic(&d, y.node, after.typ, allTypes)
		}
		// A number beside a union that lists closed enums: it is none of their members
		// by itself.
		for _, pair := range [][2]operand{{before, after}, {after, before}} {
			number, union := pair[0], pair[1]
			if number.mode != modeConst || !T.IsUntyped(number.typ) || union.mode == modeNone || T.IsUntyped(union.typ) {
				continue
			}
			if in := (diag.Diagnostic{}); c.constantInUnion(&in, number.node, union.typ, true) {
				d.Notes, d.Help, d.Fixes = in.Notes, in.Help, in.Fixes
			}
		}
		// A constant beside a value of a type parameter that may stand for a type
		// the constant is no value of.
		if c.constantForEvery(&d, before, after.typ, true) || c.constantForEvery(&d, after, before.typ, true) {
			d.Fixes = []diag.Fix{}
		}
		c.rawOperands(&d, op, before, after)
		c.report(d)
		return invalid()
	}
	if x.mode == modeInvalid || y.mode == modeInvalid {
		return invalid()
	}
	typ := x.typ
	ok, works := false, ""
	switch op {
	case syntax.Add:
		ok, works = T.Adds(typ), "numbers and strings"
	case syntax.Sub, syntax.Mul, syntax.Quo:
		ok, works = T.IsNumeric(typ), "numbers"
	case syntax.Rem, syntax.And, syntax.Or, syntax.Xor, syntax.AndNot:
		ok, works = T.IsInteger(typ), "integers"
	case syntax.LogicalAnd, syntax.LogicalOr:
		ok, works = T.IsBoolean(typ), "booleans"
	case syntax.Equal, syntax.NotEqual:
		ok = T.IsUntyped(typ) || (T.Comparable(x.typ) && T.Comparable(y.typ))
		if !ok {
			d := diag.Diagnostic{
				Code:    diag.NotComparable,
				Message: "values of type `" + c.typeName(typ) + "` cannot be compared with `" + text + "`",
				Primary: diag.Label{Span: at, Text: "`" + text + "` is not defined on `" + c.typeName(typ) + "`"},
			}
			d.Notes, d.Help = c.noEquality(typ)
			c.packedOperands(&d, op, x, y)
			if T.Under(typ) == types.KindParam {
				d.Notes, d.Help = []string{}, []string{}
				c.forEvery(&d, typ, needEqual)
			}
			c.report(d)
			return invalid()
		}
	case syntax.Less, syntax.LessEqual, syntax.Greater, syntax.GreaterEqual:
		ok, works = T.Ordered(typ), "numbers and strings"
	}
	if !ok && c.wraps(typ) {
		// `i < find(k)`: beside an optional or a result, `i` was given that type as well. The
		// side to unwrap is the one that had it from the start.
		side := before
		if !c.wraps(side.typ) {
			side = after
		}
		c.mayBeAbsent(side, "`"+text+"` needs a value on each side, and `"+c.text(side.node)+"` "+c.lost(side.typ), true)
		return invalid()
	}
	if !ok {
		d := diag.Diagnostic{
			Code:    diag.InvalidOperation,
			Message: "the operator `" + text + "` is not defined on " + c.kindOf(before),
			Primary: diag.Label{Span: at, Text: "`" + text + "` works on " + works},
			Related: []diag.Label{{Span: c.span(x.node), Text: "this is " + c.kindOf(before)}},
		}
		c.rawOperands(&d, op, x, y)
		c.packedOperands(&d, op, x, y)
		c.forEvery(&d, typ, needOf(op, false))
		c.stillToCome(&d, before.node, typ, func(elem types.Type) bool {
			return T.IsNumeric(elem) || op == syntax.Add && T.IsString(elem) || (op == syntax.LogicalAnd || op == syntax.LogicalOr) && T.IsBoolean(elem)
		})
		switch {
		case op == syntax.Rem && T.IsFloat(typ):
			d.Help = []string{"the remainder of floating point numbers is a library function, which arrives with the standard library"}
		case (op == syntax.And || op == syntax.Or) && T.IsBoolean(typ):
			d.Fixes = []diag.Fix{{Span: at, Replacement: text + text, Text: "for booleans, write the operator twice"}}
		}
		c.report(d)
		return invalid()
	}
	// A float that is not a constant may be divided by zero: the result is an
	// infinity or not a number, as the arithmetic of floats defines.
	if (op == syntax.Quo || op == syntax.Rem) && (y.mode == modeConst || y.known) && isZero(y.val) && (T.IsInteger(typ) || x.mode == modeConst) {
		c.report(diag.Diagnostic{
			Code:    diag.DivisionByZero,
			Message: "division by zero",
			Primary: diag.Label{Span: c.span(y.node), Text: "this divisor is the constant 0"},
			Notes:   []string{"dividing an integer by zero stops the program with a panic, so a divisor that is known to be zero is rejected when the program is compiled"},
		})
		return invalid()
	}
	if x.mode == modeConst && y.mode == modeConst {
		// The members of a closed enum are compared as the whole numbers they are.
		val, fits := c.fold(op, x.val, y.val, T.IsInteger(typ) || c.isEnum(typ))
		if !fits {
			if x.val.Kind == constant.Float || y.val.Kind == constant.Float {
				c.report(diag.Diagnostic{
					Code:    diag.ConstantOverflow,
					Message: "the value of this constant expression is too large",
					Primary: diag.Label{Span: c.span(node), Text: "larger than a `float64` can hold"},
					Notes:   []string{"floating point constants are held as `float64` values in this compiler, and the largest is about 1.8e308"},
				})
				return invalid()
			}
			c.tooLarge(node)
			return invalid()
		}
		if comparison {
			return operand{mode: modeConst, typ: types.UntypedBool, val: val}
		}
		if !T.IsUntyped(typ) {
			v, fits := c.represent(val, typ, node)
			if !fits {
				return invalid()
			}
			val = v
		}
		return operand{mode: modeConst, typ: typ, val: val}
	}
	if comparison {
		if T.IsUntyped(typ) {
			// Neither side has a type: both take the default.
			c.convertUntyped(&x, T.Default(typ))
			c.convertUntyped(&y, T.Default(typ))
			if x.mode == modeInvalid || y.mode == modeInvalid {
				return invalid()
			}
		}
		return operand{mode: modeValue, typ: types.UntypedBool}
	}
	return operand{mode: modeValue, typ: typ}
}

func isZero(v constant.Value) bool {
	switch v.Kind {
	case constant.Integer:
		return v.I.IsZero()
	case constant.Float:
		return v.F == 0
	}
	return false
}

// fold computes a constant operation. integer says whether both operands have integer
// types: only then is a division an integer division. The second result is false when
// the value passed the compiler's limit.
func (c *checker) fold(op syntax.Kind, x constant.Value, y constant.Value, integer bool) (constant.Value, bool) {
	switch {
	case x.Kind == constant.Bool:
		switch op {
		case syntax.LogicalAnd:
			return constant.MakeBool(x.B && y.B), true
		case syntax.LogicalOr:
			return constant.MakeBool(x.B || y.B), true
		case syntax.Equal:
			return constant.MakeBool(x.B == y.B), true
		case syntax.NotEqual:
			return constant.MakeBool(x.B != y.B), true
		}
	case x.Kind == constant.String:
		if op == syntax.Add {
			return constant.MakeString(x.S + y.S), true
		}
		return constant.MakeBool(compare(op, strings.Compare(x.S, y.S))), true
	case integer:
		a, _ := constant.ToInt(x)
		b, _ := constant.ToInt(y)
		r, ok := constant.Int{}, true
		switch op {
		case syntax.Add:
			r, ok = constant.Add(a, b)
		case syntax.Sub:
			r, ok = constant.Sub(a, b)
		case syntax.Mul:
			r, ok = constant.Mul(a, b)
		case syntax.Quo:
			r = constant.Quo(a, b)
		case syntax.Rem:
			r = constant.Rem(a, b)
		case syntax.And:
			r, ok = constant.And(a, b)
		case syntax.Or:
			r, ok = constant.Or(a, b)
		case syntax.Xor:
			r, ok = constant.Xor(a, b)
		case syntax.AndNot:
			r, ok = constant.AndNot(a, b)
		default:
			return constant.MakeBool(compare(op, constant.Cmp(a, b))), true
		}
		return constant.MakeInt(r), ok
	default:
		f, g := constant.ToFloat(x), constant.ToFloat(y)
		r := 0.0
		switch op {
		case syntax.Add:
			r = f + g
		case syntax.Sub:
			r = f - g
		case syntax.Mul:
			r = f * g
		case syntax.Quo:
			r = f / g
		default:
			order := 0
			switch {
			case f < g:
				order = -1
			case f > g:
				order = 1
			}
			return constant.MakeBool(compare(op, order)), true
		}
		if r != r || r-r != 0 {
			return constant.Value{}, false // not a number, or infinite
		}
		return constant.MakeFloat(r), true
	}
	return constant.Value{}, false
}

// compare turns the order of two values (below, equal, above) into the result of a
// comparison operator.
func compare(op syntax.Kind, order int) bool {
	switch op {
	case syntax.Equal:
		return order == 0
	case syntax.NotEqual:
		return order != 0
	case syntax.Less:
		return order < 0
	case syntax.LessEqual:
		return order <= 0
	case syntax.Greater:
		return order > 0
	}
	return order >= 0
}

// shift checks `x << y` and `x >> y`. node is the expression or, for `x <<= y`, the
// assignment.
func (c *checker) shift(node int32, op syntax.Kind, x operand, y operand) operand {
	r := c.shiftOf(node, op, x, y)
	if r.mode != modeInvalid && c.computedElsewhere(node, r.typ) {
		return invalid()
	}
	return r
}

// shiftOf is shift without the rule on types with a cleanup method.
func (c *checker) shiftOf(node int32, op syntax.Kind, x operand, y operand) operand {
	T := &c.info.Types
	if x.mode == modeInvalid || y.mode == modeInvalid {
		return invalid()
	}
	text := op.String()
	bad := func(at int32, message string, label string, notes []string) operand {
		d := diag.Diagnostic{
			Code:    diag.InvalidShift,
			Message: message,
			Primary: diag.Label{Span: c.span(at), Text: label},
			Notes:   notes,
		}
		c.starWanted(&d, at, c.info.TypeOf[c.strip(at)], false, func(elem types.Type) bool { return T.IsInteger(elem) })
		c.readPacked(&d, at, c.info.TypeOf[c.strip(at)], func(value types.Type) bool { return T.IsInteger(value) })
		c.report(d)
		return invalid()
	}
	if !T.IsUntyped(x.typ) && c.isEnum(x.typ) {
		c.enumOperator(c.between(x.node, y.node, text), text, x, y, x)
		return invalid()
	}
	if c.enumAsNumber(y, y.node, diag.InvalidShift, "a shift count") {
		return invalid()
	}
	// The count.
	count := uint(0)
	switch {
	case y.mode == modeConst:
		if y.val.Kind != constant.Integer && y.val.Kind != constant.Float {
			return bad(y.node, "a shift count must be an integer, and `"+c.text(y.node)+"` is "+c.describe(y), "this says how many bits to shift by", []string{})
		}
		n, whole := constant.ToInt(y.val)
		switch {
		case !whole:
			return bad(y.node, "a shift count must be a whole number, and this is "+y.val.String(), "this says how many bits to shift by", []string{})
		case n.Sign() < 0:
			return bad(y.node, "a shift count cannot be negative, and this is "+n.String(), "this says how many bits to shift by", []string{"to shift the other way, use the other operator: `<<` moves bits up and `>>` moves them down"})
		case !n.Fits(64, false):
			return bad(y.node, "the shift count "+n.String()+" is too large", "a shift count is at most "+constant.FromUint64(1<<64-1).String(), []string{})
		case !n.Fits(16, false) && x.mode == modeConst:
			return bad(y.node, "the shift count "+n.String()+" is too large", "no integer constant has this many bits", []string{"a constant is shifted when the program is compiled, where a count this large is taken for a mistake, as in Go; a variable may be shifted by any count, and then every bit is shifted out"})
		case !n.Fits(16, false):
			// A variable shifted by this much: computed when the program runs, where
			// every bit is shifted out. The count is not used here.
			n = constant.Int{}
		}
		count = uint(n.Uint64())
		if T.IsUntyped(y.typ) {
			c.convertUntyped(&y, types.Uint)
		}
	case c.wraps(y.typ) && T.IsInteger(c.inside(y.typ)):
		c.mayBeAbsent(y, "a shift count must be an integer, and `"+c.text(y.node)+"` "+c.lost(y.typ), true)
		return invalid()
	case !T.IsInteger(y.typ):
		return bad(y.node, "a shift count must be an integer, and `"+c.text(y.node)+"` is "+c.describe(y), "this says how many bits to shift by", []string{})
	case T.IsUntyped(y.typ):
		c.convertUntyped(&y, types.Uint)
	}
	// The value that is shifted.
	if x.mode == modeConst && T.IsUntyped(x.typ) {
		if x.val.Kind != constant.Integer && x.val.Kind != constant.Float {
			return bad(x.node, "only integers can be shifted, and `"+c.text(x.node)+"` is "+c.describe(x), "`"+text+"` moves the bits of this value", []string{})
		}
		v, whole := constant.ToInt(x.val)
		if !whole {
			return bad(x.node, "only integers can be shifted, and this is "+x.val.String(), "`"+text+"` moves the bits of this value", []string{})
		}
		typ := x.typ
		if typ == types.UntypedFloat {
			typ = types.UntypedInt
		}
		if y.mode != modeConst {
			// The result is computed when the program runs. Its type comes from where
			// it is used, and the constant takes that type too.
			c.info.TypeOf[x.node] = typ
			c.info.ValueOf[x.node] = constant.MakeInt(v)
			return operand{mode: modeValue, typ: typ}
		}
		if op == syntax.Shr {
			return operand{mode: modeConst, typ: typ, val: constant.MakeInt(constant.Shr(v, count))}
		}
		r, fits := constant.Shl(v, count)
		if !fits {
			c.tooLarge(node)
			return invalid()
		}
		return operand{mode: modeConst, typ: typ, val: constant.MakeInt(r)}
	}
	if c.wraps(x.typ) && T.IsInteger(c.inside(x.typ)) {
		c.mayBeAbsent(x, "only integers can be shifted, and `"+c.text(x.node)+"` "+c.lost(x.typ), true)
		return invalid()
	}
	if !T.IsInteger(x.typ) {
		return bad(x.node, "only integers can be shifted, and `"+c.text(x.node)+"` is "+c.describe(x), "`"+text+"` moves the bits of this value", []string{})
	}
	if x.mode != modeConst || y.mode != modeConst {
		return operand{mode: modeValue, typ: x.typ}
	}
	val := constant.MakeInt(constant.Shr(x.val.I, count))
	if op == syntax.Shl {
		r, fits := constant.Shl(x.val.I, count)
		if !fits {
			c.tooLarge(node)
			return invalid()
		}
		val = constant.MakeInt(r)
	}
	val, fits := c.represent(val, x.typ, node)
	if !fits {
		return invalid()
	}
	return operand{mode: modeConst, typ: x.typ, val: val}
}

// ---- Conversions

// conversion checks `T(x)`.
func (c *checker) conversion(node int32, target types.Type) operand {
	c.convertedFrom = types.Invalid
	y := c.converted(node, target)
	from := c.convertedFrom
	c.convertedFrom = types.Invalid
	if y.mode == modeConst && c.info.Types.IsParam(target) {
		// A constant converted to a type parameter is no constant any more, also
		// where every type of the set is built alike: `T(100) + T(100)` is computed
		// when the program runs.
		y.mode = modeValue
		y.known = true
		c.unsized = append(c.unsized, unsizedCall{node: node, of: target, conv: true})
	}
	if y.mode == modeInvalid || from == types.Invalid {
		return y
	}
	if c.conversionApart(node, from, target) || c.conversionElsewhere(node, from, target) {
		return invalid()
	}
	c.codeConverted(node, from, target)
	return y
}

// converted checks `T(x)` but for the package it is written in. It leaves the type of
// `x` in convertedFrom where the conversion gives the value another type, and nothing
// where it wraps the value, as `int?(n)` and `Shape(c)` do.
func (c *checker) converted(node int32, target types.Type) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	c.info.Calls[node] = Call{Kind: CallConversion}
	count := c.tree.ListLen(n.B)
	if count != 1 || n.Flag&syntax.FlagVariadic != 0 {
		d := diag.Diagnostic{
			Code:    diag.WrongArgumentCount,
			Message: "a conversion takes one value, but " + given(count),
			Primary: diag.Label{Span: n.Span, Text: "`" + c.text(n.A) + "(x)` converts the one value `x` to `" + c.typeName(target) + "`"},
		}
		if n.Flag&syntax.FlagVariadic != 0 {
			d.Message = "a conversion takes one value, and `...` cannot spread a slice into it"
		}
		if made := c.cursorMade(target, c.valuesIn(n.B)); len(made) > 0 {
			d.Help = made
		} else if count == 0 && T.IsRoom(target) {
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: c.cellMade(target, ""), Text: "make an empty room, and convert that"}}
		} else if count > 1 && T.Under(target) == types.KindStruct {
			d.Help = []string{"to build " + c.a(target) + " from its parts, write a literal with braces: `" + c.text(n.A) + "{...}`"}
		}
		c.report(d)
		c.rest(n.B, 0)
		return invalid()
	}
	arg := c.tree.ListAt(n.B, 0)
	if T.IsRaw(target) && c.addressMeant(arg, target) {
		return invalid()
	}
	if T.Under(target) == types.KindString {
		c.onlyLooks(arg) // a string has a copy of the bytes, and what holds them keeps them
	}
	x := c.argumentOnce(arg)
	c.partRead = 0
	// Whether the value is read from a variable or from a part of one.
	held := x.mode == modeVar || x.place || x.mode == modeMapEntry
	if at := c.strip(arg); c.copiedPlace[at] && (c.tree.Node(at).Kind == syntax.NodeTypeAssert || c.tree.Node(at).Kind == syntax.NodeCall && c.info.Calls[at].Kind != CallConversion) {
		held = true // copied out of an interface value, or out of what a call lends
	}
	// Whether it is a constant with no type, before it takes one.
	bare := x.mode == modeConst && T.IsUntyped(x.typ)
	c.complete(target)
	if c.wraps(target) || T.IsInterface(target) {
		// `int?(n)`, `Shape(c)`, `error(e)`: the conversion says in writing what an
		// assignment does by itself.
		if x.mode != modeNone {
			c.single(&x)
		}
		if x.mode == modeInvalid {
			return invalid()
		}
		w := c.way(x, target)
		switch {
		case w.state == wayFound:
			// Two names for one interface type: the conversion makes no value of
			// its own, and what it is given still lives in its place, as a value
			// of any other move type under another name for its type does.
			renames := x.mode != modeNone && T.IsDynamic(x.typ) && T.Underlying(x.typ) == T.Underlying(target)
			// So does the step one optional deep, as at the top (ruling of 2026-12-20):
			// `(mutating func() int)?(f)` shows the function of a `Hook?` where it is.
			renames = renames || x.mode != modeNone && len(w.steps) == 1 && w.steps[0].Kind == ConvFunc && T.Relabels(x.typ, target)
			if len(w.steps) != 0 && x.mode != modeNone && !renames {
				// The conversion makes a value of its own, which holds what it is
				// given: a value of a move type moves into it.
				before := x
				before.node = arg
				if !c.consume(&before, "converted to `"+c.typeName(target)+"`") {
					return invalid()
				}
				if held && T.IsCopy(x.typ) {
					// A value of a copy type is copied into it, so the variable it
					// came from is not what the new value holds: `Warmer(k)` and
					// `Kelvin?(k)` copy `k`, as `float64(k)` does (see copiedUnder).
					c.copiedPlace[node] = true
				}
			}
			from := x
			c.follow(&x, w, target)
			if x.mode == modeInvalid {
				return invalid()
			}
			y := operand{mode: modeValue, typ: target}
			if (len(w.steps) == 0 || renames) && c.staysPut(from, target) {
				// The same value under another name for its type, as `Hook(h.f)` for
				// `type Hook (func())?`: it still lives in its place (see below).
				y.place, y.root, y.reach = true, from.root, from.reach
			}
			if held && !y.place && T.IsCopy(from.typ) {
				c.copiedPlace[node] = true
			}
			return y
		case w.state == wayAmbiguous:
			c.ambiguous(x, w, "`"+c.typeName(target)+"`")
			return invalid()
		case x.mode == modeNone:
			c.noneNotOptional(x, target, "the result of this conversion", 0)
			return invalid()
		case T.IsDynamic(target) && !(c.wraps(x.typ) && c.inside(x.typ) != types.Invalid && c.way(typed(c.inside(x.typ)), target).state == wayFound):
			c.doesNotImplement(x, T.Default(x.typ), target, "the type of the conversion", 0)
			return invalid()
		}
	}
	c.single(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	// absent reports an optional or a result where the value that it may hold converts.
	absent := func() bool {
		held := c.inside(x.typ)
		if !c.wraps(x.typ) || c.wraps(target) || held == types.Invalid {
			return false
		}
		converts := T.ConvertibleTo(held, target)
		if to := c.isEnum(target); to || c.isEnum(held) {
			converts = (T.IsInteger(held) || c.isEnum(held)) && (to || T.IsInteger(target))
		}
		if converts {
			y := x
			y.node = arg
			c.mayBeAbsent(y, "`"+c.text(node)+"` converts `"+c.text(arg)+"`, which "+c.lost(x.typ), false)
		}
		return converts
	}
	if c.isEnum(target) && absent() {
		return invalid()
	}
	c.convertedFrom = x.typ
	if c.isEnum(target) || (!T.IsUntyped(x.typ) && c.isEnum(x.typ)) {
		if y, done := c.enumConversion(node, arg, x, target); done {
			c.convertedFrom = types.Invalid
			if held && y.mode == modeValue {
				c.copiedPlace[node] = true
			}
			return y
		}
	}
	impossible := func() operand {
		if absent() {
			return invalid()
		}
		d := diag.Diagnostic{
			Code:    diag.InvalidConversion,
			Message: "`" + c.text(arg) + "`, which is " + c.describe(x) + ", cannot be converted to `" + c.typeName(target) + "`",
			Primary: diag.Label{Span: n.Span, Text: "no conversion from " + c.kindOf(x) + " to `" + c.typeName(target) + "`"},
			Notes:   []string{pick(c.oneWay(x.typ, target), oneWayOnly, "conversions exist between the numeric types, between a string and a slice of bytes or of runes, and between types that are built the same way")},
			Help:    []string{},
		}
		if in := (diag.Diagnostic{}); c.constantInUnion(&in, arg, target, bare) {
			// A number written where a union that lists closed enums is asked for.
			// The constant was given the type `int` only to be looked at: the program
			// wrote no type, and the message names none.
			d.Message = "the constant `" + c.text(arg) + "` cannot be converted to `" + c.typeName(target) + "`"
			d.Primary.Text = "a number is none of the values " + c.a(target) + " holds"
			d.Notes, d.Help, d.Fixes = in.Notes, in.Help, in.Fixes
			c.report(d)
			return invalid()
		}
		if c.starConverted(&d, node, arg, x.typ, target) {
			c.report(d)
			return invalid()
		}
		which := d.Notes
		d.Notes = []string{}
		if c.stillToCome(&d, arg, x.typ, func(elem types.Type) bool { return T.ConvertibleTo(elem, target) }) {
			c.report(d)
			return invalid()
		}
		d.Notes = which
		if from, to := T.IsView(x.typ), T.IsView(target); from != to && T.Under(x.typ) == types.KindStruct && T.Under(target) == types.KindStruct {
			view, other := x.typ, target
			if to {
				view, other = target, x.typ
			}
			d.Notes = append(d.Notes, "`"+c.typeName(view)+"` is a view, whose fields refer to values that live elsewhere, and "+c.a(other)+" owns what its fields hold")
			if owned, ok := c.ownedForm(view); ok && owned == target {
				d.Help = []string{"call the method `Own` of the view, which returns " + c.a(owned)}
			}
			c.report(d)
			return invalid()
		}
		if T.Under(x.typ) == types.KindFunc && T.Under(target) == types.KindFunc {
			c.onceApart(&d, c.typeName(T.Underlying(x.typ)), c.typeName(T.Underlying(target)))
		}
		if name, a, b := c.toldApart(T.Underlying(x.typ), T.Underlying(target)); name != "" {
			// Built the same way to the eye: a name that is not exported is one
			// name in each package.
			d.Notes = append(d.Notes, "the two types look as if they were built the same way, and are not: `"+name+"` is not exported, so it is one name in package `"+c.info.Packages[a].Path+"` and another in package `"+c.info.Packages[b].Path+"`")
		}
		if name, a, b := c.ownedApart(x.typ, target); name != "" {
			d.Notes = append(d.Notes, "a field that is marked `sink` belongs to the view, and any other is lent what it is given: the field `"+name+"` is "+a+" in `"+c.typeName(x.typ)+"`, and "+b+" in `"+c.typeName(target)+"`")
		}
		// A string and a slice of a type of package `c` that is no character type: the
		// number under such a type differs by target, so no target converts it.
		for _, pair := range [][2]types.Type{{x.typ, target}, {target, x.typ}} {
			slice, text := pair[0], pair[1]
			if T.Under(text) != types.KindString || T.Under(slice) != types.KindSlice || T.OfC(T.Elem(T.Underlying(slice))) != types.CNumber {
				continue
			}
			elem := c.typeName(T.Elem(T.Underlying(slice)))
			d.Notes = append(d.Notes, "of the types of package `c`, the three character types convert with a string, as its bytes, on every target; the number under `"+elem+"` is for each target to choose, so no target converts a slice of it, and a program that builds for one target builds for all")
			if slice == x.typ {
				d.Help = []string{"convert the elements first, into a `[]byte` or a `[]rune`, one by one: `r = append(r, rune(v))`"}
			} else {
				d.Help = []string{"convert the string to a `[]byte` or a `[]rune`, and then its elements one by one: `xs = append(xs, " + elem + "(r))`"}
			}
		}
		if T.IsCell(x.typ) && !T.IsCell(target) {
			d.Primary.Text = c.cellUnread(x.typ)
			d.Code = diag.CellUse
			d.Notes, d.Help = c.cellIs(arg)
		}
		if T.IsCell(target) && !T.IsCell(x.typ) {
			d.Code = diag.CellUse
			d.Primary.Text = "a value does not become a cell by a conversion"
			d.Notes = []string{"a cell is made from the value it holds with `" + c.unsafeName() + ".Cell[T](v)`, which is no conversion: the cell is a new value that takes `v` over. A type that is defined over a cell is converted from a cell"}
			if T.IsRoom(target) {
				d.Primary.Text = "a value does not become a room by a conversion"
				d.Notes = []string{"a room starts empty, and a value goes into it where the code that owns the room says so. A type that is defined over a room is converted from an empty one"}
			}
			d.Help = []string{"write `" + c.cellMade(target, c.text(arg)) + "`"}
		}
		if T.IsInterface(x.typ) && !T.IsInterface(target) && !c.wraps(target) {
			d.Notes = []string{c.a(x.typ) + " holds a value of a type that is known only when the program runs, so a conversion cannot say what to do when it is not " + c.a(target)}
			d.Help = []string{"ask for the type with a type assertion: `" + c.text(arg) + ".(" + c.text(n.A) + ")` yields `" + c.typeName(T.Optional(target)) + "`, which is none when the value is of another type"}
		}
		if (T.IsString(x.typ) && T.IsNumeric(target)) || (T.IsNumeric(x.typ) && !T.IsInteger(x.typ) && T.IsString(target)) {
			d.Help = []string{"turning text into a number, or a number into text, is the work of library functions, which arrive with the standard library"}
		}
		if c.promisesLess(target, x.typ) && T.Promising(T.Underlying(x.typ)) == T.Underlying(target) {
			d.Primary.Text = "this may change what it captured, and " + c.a(target) + " promises that a call changes nothing"
			d.Related = append(d.Related, c.firstChange(c.bare(arg))...)
			if T.Underlying(target) != target {
				d.Help = []string{"a type for functions that may change what they captured says so in its declaration: `type " + c.typeName(target) + " " + c.typeName(T.Mutating(T.Underlying(target))) + "`; a method of such a type that calls its receiver takes it `inout`"}
			}
			d.Notes = []string{"a function type without `mutating` promises that calling the function changes nothing the function captured, so a function of such a type can be called through a place that is only read: a function that may change what it captured is never converted to one"}
			if T.IsOnce(x.typ) {
				d.Primary.Text = "this is called at most once, and " + c.a(target) + " may be called any number of times"
				d.Notes = []string{"a `once func` may give away what it captured, so a second call would find nothing: it is never converted to a type without the word"}
				if T.Underlying(target) != target {
					d.Help = []string{"a type for functions that are called at most once says so in its declaration: `type " + c.typeName(target) + " " + c.typeName(T.Once(T.Underlying(target))) + "`"}
				}
			}
		}
		if i := c.passedOtherwise(x.typ, target); i >= 0 {
			// Two function types that differ only in how a parameter is passed.
			a, b := T.Underlying(x.typ), T.Underlying(target)
			d.Primary.Text = "this takes parameter " + strconv.Itoa(i+1) + " " + c.passing(a, i) + ", and `" + c.typeName(target) + "` takes it " + c.passing(b, i)
			d.Notes = []string{"the type of a function says how each parameter is passed, since that is what a call does with its arguments: the one conversion between such types is from a function that takes a parameter by `inout` to a type that takes it by `inout var`"}
			if T.ParamWhole(a, i) && T.ParamMode(b, i) == types.ModeInout {
				d.Notes = append(d.Notes, c.wholeNote(a, i, target))
			}
			d.Help = []string{"a function literal of the type that is wanted can call the function, when what it is given fits"}
			if T.ParamWhole(a, i) && T.ParamMode(b, i) == types.ModeInout {
				// No literal mends this: what it is lent may be a window too.
				d.Help = []string{}
			}
		}
		c.rawConversion(&d, arg, x.typ, target)
		c.textConverted(&d, arg, x.typ, target)
		c.eachConverts(&d, x.typ, target)
		c.heldConverts(&d, x, arg, c.text(c.strip(n.A)), target)
		if m, p, into := c.paramStep(x.typ, target); m != types.Invalid {
			// The step of a function, through a type parameter.
			note := "a type parameter takes no step to another function type or from one, in a conversion either: `" + c.typeName(p) + "` stands for types that are built as `" + c.typeName(T.Underlying(p)) + "`, and that form takes the step. "
			if T.IsParam(T.Underlying(p)) {
				// No one underlying type: the types of the set are named by what
				// each of them is shown as.
				note = "a type parameter takes no step to another function type or from one, in a conversion either: " + c.everyType(p, x.typ, target, into) + " is shown as `" + c.typeName(m) + "` with nothing but a name changed, and that type takes the step. "
			}
			if into {
				note += "The value is taken to `" + c.typeName(m) + "` by the step, and then shown as `" + c.typeName(target) + "`"
			} else {
				note += "The value is shown as `" + c.typeName(m) + "`, and then taken to `" + c.typeName(target) + "` by the step"
			}
			d.Notes = []string{note}
			d.Help = []string{"convert it to `" + c.typeName(m) + "` first: `" + c.text(n.A) + "(" + c.convName(m) + "(" + c.text(arg) + "))`"}
			if label, ok := c.declaredParam(p); ok {
				// Once: the message on each type of the set may have shown it.
				shown := false
				for _, r := range d.Related {
					shown = shown || r == label
				}
				if !shown {
					d.Related = append(d.Related, label)
				}
			}
		}
		c.report(d)
		return invalid()
	}
	if x.typ == types.UntypedNull {
		// The null pointer of the type that is written: a constant of that type.
		if !T.IsRaw(target) {
			return impossible()
		}
		c.convertUntyped(&x, target)
		if x.mode == modeInvalid {
			return invalid()
		}
		return operand{mode: modeConst, typ: target, val: x.val}
	}
	if set, known := T.StandsFor(target); x.mode == modeConst && T.Under(target) == types.KindParam && known {
		// A constant converted to a type parameter must be a value of every type the
		// parameter may stand for, and what comes out is no constant: `T(100) + T(100)`
		// is computed when the program runs.
		basic := true
		for _, each := range set {
			basic = basic && T.IsBasic(each)
		}
		numeric := x.val.Kind == constant.Integer || x.val.Kind == constant.Float
		kind := (numeric && T.IsNumeric(target)) || (x.val.Kind == constant.String && T.IsString(target)) || (x.val.Kind == constant.Bool && T.IsBoolean(target))
		if basic && kind && (T.IsUntyped(x.typ) || T.IsBasic(x.typ)) {
			if _, fits := c.represent(x.val, target, arg); !fits {
				return invalid()
			}
			if T.IsUntyped(x.typ) {
				c.info.TypeOf[arg] = target
			}
			c.unsized = append(c.unsized, unsizedCall{node: node, of: target, conv: true})
			if x.val.Kind == constant.Integer && T.IsInteger(target) {
				// The number is the same in every type: a divisor 0 is still seen.
				return operand{mode: modeValue, typ: target, val: x.val, known: true}
			}
			return operand{mode: modeValue, typ: target}
		}
	}
	if x.mode == modeConst && T.IsBasic(target) {
		switch {
		case T.IsString(target) && (x.val.Kind == constant.Integer) && T.IsInteger(x.typ):
			// string(65) is "A", as in Go.
			r := rune(0xFFFD)
			if x.val.I.Fits(32, true) && x.val.I.Sign() >= 0 {
				if v := x.val.I.Uint64(); v <= 0x10FFFF && (v < 0xD800 || v > 0xDFFF) {
					r = rune(v)
				}
			}
			return operand{mode: modeConst, typ: target, val: constant.MakeString(string(r))}
		case T.IsNumeric(target) && (x.val.Kind == constant.Integer || x.val.Kind == constant.Float),
			T.IsString(target) && x.val.Kind == constant.String,
			T.IsBoolean(target) && x.val.Kind == constant.Bool:
			v, fits := c.represent(x.val, target, arg)
			if !fits {
				return invalid()
			}
			return operand{mode: modeConst, typ: target, val: v}
		}
		return impossible()
	}
	if T.IsUntyped(x.typ) {
		// A constant converted to a type that is not basic, such as `[]byte("abc")`, or a
		// value without a type that is computed when the program runs.
		natural := T.Default(x.typ)
		if x.mode != modeConst && c.convertUntyped(&x, target) {
			if x.mode == modeInvalid {
				return invalid()
			}
			return operand{mode: modeValue, typ: target}
		}
		c.convertUntyped(&x, natural)
		if x.mode == modeInvalid {
			return invalid()
		}
	}
	if !T.ConvertibleTo(x.typ, target) {
		return impossible()
	}
	y := operand{mode: modeValue, typ: target}
	if T.Under(x.typ) == types.KindParam || T.Under(target) == types.KindParam {
		// One conversion for each type that the parameter may stand for. Where a
		// value of a move type is only seen under another name, the conversion shows
		// the same value, which stays in its place; anywhere else it makes a value of
		// its own. What the function may do with the result differs, so it has to be
		// one or the other for all. No pair takes the step of a function: a type
		// parameter takes none, and such a pair does not convert (see
		// types.Table.ConvertibleTo), so the line drawn here is the one that
		// types.Table.Relabels draws for the parameter itself.
		from, _ := T.StandsFor(x.typ)
		to, _ := T.StandsFor(target)
		same, other := types.Invalid, types.Invalid
		sameTo, otherTo := types.Invalid, types.Invalid
		for _, a := range from {
			for _, b := range to {
				if !T.IsCopy(a) && T.Renames(a, b) {
					same, sameTo = a, b
				} else {
					other, otherTo = a, b
				}
			}
		}
		if same != types.Invalid && other != types.Invalid {
			d := diag.Diagnostic{
				Code:    diag.InvalidConversion,
				Message: "`" + c.text(node) + "` is the same value for one type and a copy for another",
				Primary: diag.Label{Span: n.Span, Text: "from " + c.a(same) + " to " + c.a(sameTo) + " this is the value itself, and from " + c.a(other) + " to " + c.a(otherTo) + " a new one"},
				Notes: []string{
					"a conversion between two types that are built alike shows the same value under another type: the value stays where it is, with the owner it has. A conversion between two kinds makes a value of its own",
					"the function is checked once, for every type its type parameters may stand for, and what it may do with the result is not the same in the two cases",
				},
				Help: []string{"write the function once for each case, or build the new value in the function, where every type gives one"},
			}
			for _, p := range []types.Type{x.typ, target} {
				if label, ok := c.declaredParam(p); ok && T.IsParam(p) {
					d.Related = append(d.Related, label)
				}
			}
			c.report(d)
			return invalid()
		}
		if same != types.Invalid && (x.mode == modeVar || x.place) {
			y.place, y.root, y.reach = true, x.root, x.reach
		}
	}
	if T.Under(x.typ) == types.KindSlice && T.Under(target) == types.KindSlice {
		// The same slice under another type: still a window if it was one.
		y.window, y.lent, y.ro = x.window, x.lent, x.ro
		if x.window {
			y.root = x.root
		}
	}
	if c.staysPut(x, target) {
		y.place, y.root, y.reach = true, x.root, x.reach
	}
	if held && !y.place {
		c.copiedPlace[node] = true
	}
	return y
}

// heldConverts says, of two optionals that do not convert, that what they hold does,
// where it does: `float64?(n)` for an `int?`. A conversion between optionals sees the
// value they hold under another type and makes no new one, and `float64(v)` makes one.
// written is the type of the conversion as the program writes it. x is the operand that
// is converted: a place of a move type is looked at where it is, with `&`, since taking
// what it holds would move it out of the place, which a conversion never does and a
// place that is lent does not allow.
func (c *checker) heldConverts(d *diag.Diagnostic, x operand, arg int32, written string, to types.Type) {
	T := &c.info.Types
	from := x.typ
	a, b := T.Underlying(from), T.Underlying(to)
	if T.IsUntyped(from) || T.Kind(a) != types.KindOptional || T.Kind(b) != types.KindOptional {
		return
	}
	ea, eb := T.Elem(a), T.Elem(b)
	if !T.ConvertibleTo(ea, eb) || T.Relabels(ea, eb) || T.Under(ea) == types.KindParam || T.Under(eb) == types.KindParam {
		// A type parameter may stand for types that are converted in either way.
		return
	}
	conv := c.convName(eb)
	if strings.HasSuffix(written, "?") && !T.IsDefined(to) {
		// `[]byte?` as written, not `[]uint8?`.
		conv = strings.TrimSuffix(written, "?")
	}
	d.Notes = []string{"an optional converts only where the value it holds is seen under another type, with nothing made: `" + conv + "(v)` makes a new value out of " + c.a(ea) + ", so `" + c.typeName(from) + "` does not convert to `" + c.typeName(to) + "`"}
	looked := c.text(arg)
	if !T.IsCopy(ea) && (x.mode == modeVar || x.place) {
		looked = "&" + looked
	}
	d.Help = []string{"convert the value where there is one: `if v := " + looked + " { ... " + conv + "(v) ... }`"}
}

// staysPut reports whether a conversion of x to the target shows the value where it
// is. A value of a move type has one owner, so the same value under another type
// still lives in its place, and so does a function seen under a type that asks its
// callers for more. A conversion of a value of a copy type, as `Fd(n)` of an int,
// makes a value of its own and leaves `n` what it was; so does a conversion between
// kinds, as `[]byte(s)` of a string.
//
// Lowering draws the same line (see path there), and the two must agree: a place that
// only one of them sees is a write, or a call, that the other did not check.
func (c *checker) staysPut(x operand, target types.Type) bool {
	T := &c.info.Types
	if (x.mode != modeVar && !x.place) || T.IsCopy(x.typ) {
		return false
	}
	return T.Relabels(x.typ, target)
}

// given counts arguments in words: "2 were given".
func given(count int) string {
	switch count {
	case 0:
		return "none was given"
	case 1:
		return "1 was given"
	}
	return strconv.Itoa(count) + " were given"
}

// complete makes sure the checker can look inside a type: its underlying type is
// resolved, and so are the types of its embedded fields.
func (c *checker) complete(t types.Type) {
	c.completeTo(t, 0)
}

func (c *checker) completeTo(t types.Type, depth int) {
	T := &c.info.Types
	c.resolveNamed(t)
	if depth > 16 || T.Under(t) != types.KindStruct {
		return
	}
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); f.Embedded {
			c.completeTo(f.Type, depth+1)
		}
	}
}
