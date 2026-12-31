package check

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- The packages that cb holds itself: `unsafe` and `c`

// holdPackages declares what no file declares of the packages that are part of cb: the
// names are put into the scope of their package here, each as a predeclared object. Package
// `unsafe` has no files at all, and the others have some.
//
// Package `unsafe` holds the raw pointer types, the null pointer and the functions
// that work on them. Package `c` holds the types of C, each a defined type of its own
// with the width the target's C gives it, so that a program needs the same written
// conversions on every target.
func (c *checker) holdPackages() {
	T := &c.info.Types
	for i, p := range c.info.Packages {
		if !p.Builtin && !p.Held {
			continue
		}
		pkg, scope := int32(i), c.pkgScopes[i]
		put := func(o Object) {
			o.state, o.Func, o.Pkg = resolved, -1, pkg
			c.scopes[scope].names[o.Name] = c.add(o)
		}
		switch p.Path {
		case "unsafe":
			T.SetUnsafe(pkg)
			put(Object{Kind: ObjType, Name: "Pointer", Type: T.Raw(types.Invalid)})
			put(Object{Kind: ObjGeneric, Name: "Ptr", Builtin: BuiltinPtr})
			put(Object{Kind: ObjGeneric, Name: "Cell", Builtin: BuiltinCell})
			put(Object{Kind: ObjGeneric, Name: "Room", Builtin: BuiltinRoom})
			marker := T.NewNamed("NoShare", 0)
			T.SetUnderlying(marker, types.NoCopy)
			T.SetPackage(marker, pkg)
			T.SetNoShare(marker)
			put(Object{Kind: ObjType, Name: "NoShare", Type: marker})
			put(Object{Kind: ObjConst, Name: "Null", Type: types.UntypedNull, Value: constant.MakeInt(constant.FromInt64(0))})
			for b := BuiltinAddr; b <= BuiltinAtomicOr; b++ {
				put(Object{Kind: ObjBuiltin, Name: bare(builtinNames[b]), Builtin: b})
			}
		case "c":
			T.SetC(pkg)
			put(Object{Kind: ObjGeneric, Name: "Func", Builtin: BuiltinCFunc})
			for _, ct := range c.on.CTypes() {
				named := T.NewNamed(ct.Name, 0)
				T.SetUnderlying(named, numberOf(ct.Bits, ct.Signed, ct.Float))
				T.SetPackage(named, pkg)
				T.SetOfC(named, types.CNumber)
				if ct.Bits == 8 {
					// `char`, `signed char` and `unsigned char`: a byte on every target.
					T.SetOfC(named, types.CChar)
				}
				put(Object{Kind: ObjType, Name: ct.Name, Type: named})
				if ct.Name == "int" {
					c.cInt = named
				}
			}
			put(Object{Kind: ObjBuiltin, Name: "Errno", Builtin: BuiltinErrno})
			// In the file of the package `int` is the type of C, so the one of comeback, which
			// counts what a slice has, goes by another name there. No program sees the name.
			put(Object{Kind: ObjType, Name: "length", Type: types.Int})
		case "arena":
			// The package has files, and one name beside those that they declare.
			put(Object{Kind: ObjBuiltin, Name: "typeName", Builtin: BuiltinTypeName})
			put(Object{Kind: ObjBuiltin, Name: "logOffset", Builtin: BuiltinLogOffset})
		}
	}
}

// numberOf returns the predeclared type of numbers with so many bits.
func numberOf(bits int, signed bool, float bool) types.Type {
	switch {
	case float && bits == 32:
		return types.Float32
	case float:
		return types.Float64
	case bits == 8 && signed:
		return types.Int8
	case bits == 8:
		return types.Uint8
	case bits == 16 && signed:
		return types.Int16
	case bits == 16:
		return types.Uint16
	case bits == 32 && signed:
		return types.Int32
	case bits == 32:
		return types.Uint32
	case signed:
		return types.Int64
	}
	return types.Uint64
}

// ---- Types that take a type argument

// generic returns the object of a type that takes a type argument, when the node is
// its name: `unsafe.Ptr`, `unsafe.Cell` or `c.Func`, written as the file knows the package.
func (c *checker) generic(node int32) (int32, bool) {
	node = c.strip(node)
	if c.tree.Node(node).Kind == syntax.NodeSelector {
		c.qualify(node)
	}
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return 0, false
	}
	obj := c.lookup(c.tree.Name(node))
	if obj == 0 || c.info.Objects[obj].Kind != ObjGeneric {
		return 0, false
	}
	c.info.Ref[node] = obj
	return obj, true
}

// instance checks `unsafe.Ptr[T]`: a type that takes a type argument, with its
// arguments. node is the whole form, and args its arguments.
func (c *checker) instance(node int32, obj int32, args []int32) types.Type {
	o := c.info.Objects[obj]
	name := builtinNames[o.Builtin]
	if len(args) != 1 {
		span := c.span(node)
		if len(args) > 1 {
			span = source.Span{Start: c.span(args[1]).Start, End: c.span(args[len(args)-1]).End}
		}
		label := "the type argument is missing"
		if len(args) > 1 {
			label = "unexpected"
		}
		c.report(diag.Diagnostic{
			Code:    diag.TypeArgumentCount,
			Message: "`" + name + "` takes one type argument, but " + given(len(args)),
			Primary: diag.Label{Span: span, Text: label},
			Notes:   []string{c.genericIs(o.Builtin)},
		})
		for _, a := range args {
			c.typeExpr(a)
		}
		return types.Invalid
	}
	if o.Builtin == BuiltinCFunc {
		return c.cFunc(args[0])
	}
	if o.Builtin == BuiltinCell || o.Builtin == BuiltinRoom {
		// A cell holds its value in its own bytes, as a field does.
		elem := c.typeExpr(args[0])
		if elem == types.Invalid || c.typesDone && c.noCellOfView(c.span(node), elem) {
			return types.Invalid
		}
		if o.Builtin == BuiltinRoom {
			return c.info.Types.Room(elem)
		}
		return c.info.Types.Cell(elem)
	}
	// What a raw pointer points at lives elsewhere, so a type may hold itself behind
	// one, as behind an owning pointer.
	c.indirect++
	c.behind = args[0]
	elem := c.typeExpr(args[0])
	c.indirect--
	if elem == types.Invalid || c.typesDone && c.noRawView(c.span(node), elem) {
		return types.Invalid
	}
	return c.info.Types.Raw(elem)
}

// genericIs says what a type that takes a type argument is, for a note.
func (c *checker) genericIs(b Builtin) string {
	if b == BuiltinCell {
		return "`unsafe.Cell[T]` is storage for one `T` that may be written while it is lent for reading"
	}
	if b == BuiltinRoom {
		return "`unsafe.Room[T]` is a cell that may hold nothing: storage for one `T`, which is filled and emptied by the code that owns it and never freed by itself"
	}
	if b == BuiltinCFunc {
		return "`" + c.cName() + ".Func[F]` is a pointer to a function of C, and the function type `F` says what the function takes and returns"
	}
	return "`unsafe.Ptr[T]` is a raw pointer to a `T`; a raw pointer that does not say what it points at is `unsafe.Pointer`"
}

// bareGeneric reports `unsafe.Ptr` written without its type argument. asType is set
// where a type is expected: there `unsafe.Pointer` may be what was meant.
func (c *checker) bareGeneric(node int32, obj int32, asType bool) {
	o := c.info.Objects[obj]
	name := builtinNames[o.Builtin]
	d := diag.Diagnostic{
		Code:    diag.TypeArgumentCount,
		Message: "`" + name + "` needs a type argument",
		Primary: diag.Label{Span: c.span(node), Text: "`" + name + "` of what?"},
		Notes:   []string{c.genericIs(o.Builtin)},
		Help:    []string{"write the type it holds in brackets, as in `" + name + "[int]`"},
	}
	if o.Builtin == BuiltinCFunc {
		d.Primary.Text = "a pointer to what function?"
		d.Help = []string{"write what the function takes and returns in brackets, as in `" + name + "[func(c.int) c.int]`"}
	}
	if o.Builtin == BuiltinPtr && asType {
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.text(node)[:len(c.text(node))-len("Ptr")] + "Pointer", Text: "for a raw pointer that does not say what it points at, write `unsafe.Pointer`"}}
	}
	c.report(d)
}

// nullAlone reports `unsafe.Null` where nothing says which raw pointer type it has.
func (c *checker) nullAlone(node int32) {
	c.report(diag.Diagnostic{
		Code:    diag.NullWithoutType,
		Message: "`" + c.text(node) + "` has no type of its own, and nothing here gives it one",
		Primary: diag.Label{Span: c.span(node), Text: "a null pointer to what?"},
		Notes:   []string{"`unsafe.Null` is the null pointer of every raw pointer type: it takes its type from the variable it is stored in, or from the pointer it is compared with"},
		Help: []string{
			"declare the variable with its type, as in `var p unsafe.Ptr[int]`, whose zero value is the null pointer",
			"or convert it: `unsafe.Ptr[int](unsafe.Null)`",
		},
	})
}

// ---- The functions of package `unsafe`

// addressed checks the argument of a function that takes the address of a place:
// `unsafe.Addr(&place)`. The place is written with `&`, and a variable must hold it.
// The `&` names the place and lends nothing: the pointer that is made carries no loan,
// so a place that can only be read is taken too.
func (c *checker) addressed(arg int32, name string) operand {
	if !c.isBorrow(arg) {
		x := c.argument(arg)
		if x.mode == modeInvalid {
			return invalid()
		}
		d := diag.Diagnostic{
			Code:    diag.MissingBorrow,
			Message: "`" + name + "` takes the address of a place, so the argument is written with `&`",
			Primary: diag.Label{Span: c.span(arg), Text: "without `&` this is a value, which has no address"},
			Notes:   []string{"the `&` shows, where the call is made, that the place itself is meant and not a copy of what it holds"},
		}
		if x.mode == modeVar {
			at := c.span(arg).Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "add the `&`"}}
		} else {
			d.Help = []string{"store the value in a variable, and pass the variable with `&`"}
		}
		c.report(d)
		c.discard(&x)
		return invalid()
	}
	before, told := c.diags, len(c.diags)
	x := c.borrowed(arg)
	inner := c.operandOf(arg)
	if entry := c.entryIn(inner); entry != 0 && c.onlyAbsent(told, entry) {
		c.diags = before
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`" + name + "` takes the address of a place, and an entry of a map has none that lasts",
			Primary: diag.Label{Span: c.span(entry), Text: "a map moves its entries when it grows"},
			Help:    []string{"store what the pointer shall point to in a variable of its own, and take the address of that"},
		})
		return invalid()
	}
	if x.mode == modeInvalid {
		return invalid()
	}
	// What is read through the pointer, nobody sees.
	c.recvKept = c.recvKept || c.ofCopy(x.root)
	switch {
	case x.dropped || (x.root == 0 && c.behindRaw(inner) == 0):
		c.report(diag.Diagnostic{
			Code:    diag.NotBorrowable,
			Message: "`" + name + "` takes the address of a place, and `" + c.text(inner) + "` is a value that no variable holds",
			Primary: diag.Label{Span: c.span(arg), Text: "this value is gone when the call returns, and the pointer would point at nothing"},
			Help:    []string{"store the value in a variable first"},
		})
		return invalid()
	}
	return x
}

// entryIn returns the entry of a map that a place lies in, or 0. What an entry leads to, as the
// elements of a slice that it holds or the value of a pointer, lies elsewhere.
func (c *checker) entryIn(place int32) int32 {
	T := &c.info.Types
	for {
		place = c.strip(place)
		switch n := c.tree.Node(place); n.Kind {
		case syntax.NodeSelector:
			of := c.info.TypeOf[c.strip(n.A)]
			if sel := c.info.Sel[place]; sel != 0 && !c.liesWithin(of, c.info.Selections[sel].Path) {
				return 0
			} else if sel == 0 && (of == types.Invalid || !c.wraps(of) || T.Points(T.Elem(T.Underlying(of)))) {
				// The field of an entry that is not unwrapped was reported, and it has no selection.
				return 0
			}
			place = n.A
		case syntax.NodeOr, syntax.NodeTypeAssert:
			place = n.A
		case syntax.NodeIndex:
			switch T.Under(c.info.TypeOf[c.strip(n.A)]) {
			case types.KindMap:
				return place
			case types.KindArray:
				place = n.A
			default:
				return 0
			}
		default:
			return 0
		}
	}
}

// onlyAbsent reports whether nothing was reported from a position of the list on but that an
// entry of a map may be absent.
func (c *checker) onlyAbsent(told int, entry int32) bool {
	for i := told; i < len(c.diags); i++ {
		if d := c.diags[i]; d.Code != diag.NotBorrowable && d.Code != diag.MayBeAbsent || d.Primary.Span.End < c.span(entry).End {
			return false
		}
	}
	return true
}

// unsafeCall checks a call of a function of package `unsafe`, or of `c.Errno`.
func (c *checker) unsafeCall(node int32, b Builtin) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	name := builtinNames[b]
	arg := func(i int) int32 {
		return c.tree.ListAt(n.B, i)
	}
	switch b {
	case BuiltinRead, BuiltinWrite, BuiltinSlice:
		return c.rawCall(node, b)
	case BuiltinAtomicLoad, BuiltinAtomicStore, BuiltinAtomicSwap, BuiltinAtomicCompareAndSwap, BuiltinAtomicAdd, BuiltinAtomicAnd, BuiltinAtomicOr:
		return c.atomicCall(node, b)
	case BuiltinErrno:
		// The number of the last error a function of C reported, on this thread.
		// Reading it reaches through no pointer of the program, so it needs no block.
		if !c.builtinCount(node, 0, 0) {
			return invalid()
		}
		return operand{mode: modeValue, typ: c.cInt}
	case BuiltinAddr:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		x := c.addressed(arg(0), name)
		if x.mode == modeInvalid {
			return invalid()
		}
		if inner := c.operandOf(arg(0)); c.tree.Node(c.bare(inner)).Kind == syntax.NodeSlice {
			// `s[a:b]` is rooted in `s`, and the window itself, the pointer and the
			// length that the expression makes, is a value of the statement.
			c.report(diag.Diagnostic{
				Code:    diag.NotBorrowable,
				Message: "`" + name + "` takes the address of a place, and `" + c.text(inner) + "` is a window that no variable holds",
				Primary: diag.Label{Span: c.span(arg(0)), Text: "the window is made here and is gone when the statement ends, and the pointer would point at nothing"},
				Help:    []string{"for the address of its first element, write `" + c.unsafeName() + ".SliceData(&" + c.text(inner) + ")`", "for the address of a window itself, store the window in a variable first and name that variable"},
			})
			return invalid()
		}
		if c.noRawView(c.span(node), x.typ) {
			return invalid()
		}
		return operand{mode: modeValue, typ: T.Raw(x.typ)}
	case BuiltinCellData:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		x := c.addressed(arg(0), name)
		if x.mode == modeInvalid {
			return invalid()
		}
		if !T.IsCell(x.typ) {
			inner := c.text(c.operandOf(arg(0)))
			return c.badArgument(arg(0), "`"+name+"` yields the pointer to what a cell holds, and `"+inner+"` is "+c.a(x.typ), "this is no cell",
				[]string{"a cell is a value of type `" + c.unsafeName() + ".Cell[T]`: storage for one `T` that may be written while it is lent for reading"},
				[]string{"for the address of the place itself, write `" + c.unsafeName() + ".Addr(&" + inner + ")`"})
		}
		return operand{mode: modeValue, typ: T.Raw(T.CellElem(x.typ))}
	case BuiltinSliceData:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		x := c.addressed(arg(0), name)
		if x.mode == modeInvalid {
			return invalid()
		}
		if T.Under(x.typ) != types.KindSlice {
			inner := c.text(c.operandOf(arg(0)))
			help := []string{"for the address of the place itself, write `unsafe.Addr(&" + inner + ")`"}
			if T.Under(x.typ) == types.KindString {
				help = []string{"for the bytes of a string, write `unsafe.StringData(" + inner + ")`"}
			}
			return c.badArgument(arg(0), "`"+name+"` yields the pointer to the first element of a slice, and `"+inner+"` is "+c.a(x.typ), "this is no slice",
				[]string{"`unsafe.SliceData(&s)` is the address of `s[0]`, also where `s` is empty and `s[0]` would panic"}, help)
		}
		if c.noRawView(c.span(node), T.Elem(T.Underlying(x.typ))) {
			return invalid()
		}
		return operand{mode: modeValue, typ: T.Raw(T.Elem(T.Underlying(x.typ)))}
	case BuiltinStringData:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		x := c.argument(arg(0))
		c.single(&x)
		c.defaultType(&x)
		if x.mode == modeInvalid {
			return invalid()
		}
		if T.Under(x.typ) != types.KindString {
			help := []string{}
			if T.Under(x.typ) == types.KindSlice {
				help = []string{"for the elements of a slice, write `unsafe.SliceData(&" + c.text(arg(0)) + ")`"}
			}
			return c.badArgument(arg(0), "`"+name+"` yields the pointer to the bytes of a string, and `"+c.text(arg(0))+"` is "+c.describe(x), "this is no string",
				[]string{"the bytes of a string are shared and never written: the pointer is for reading them, and for handing them to C"}, help)
		}
		return operand{mode: modeValue, typ: T.Raw(types.Uint8)}
	case BuiltinAdd:
		if !c.builtinCount(node, 2, 2) {
			return invalid()
		}
		p := c.argument(arg(0))
		c.single(&p)
		if p.mode != modeInvalid && p.typ == types.UntypedNull {
			c.nullAlone(arg(0))
			p = invalid()
		}
		c.defaultType(&p)
		d := c.argument(arg(1))
		c.single(&d)
		c.defaultType(&d)
		if p.mode == modeInvalid || d.mode == modeInvalid {
			return invalid()
		}
		if c.notAFunction(arg(0), p.typ, "`"+name+"` moves a raw pointer to a value") {
			return invalid()
		}
		if !T.IsRaw(p.typ) {
			return c.badArgument(arg(0), "`"+name+"` moves a raw pointer, and `"+c.text(arg(0))+"` is "+c.describe(p), "this is no raw pointer",
				[]string{"`unsafe.Add(p, n)` moves an `unsafe.Ptr[T]` by `n` elements, and an `unsafe.Pointer` by `n` bytes"}, []string{})
		}
		if !T.IsInteger(d.typ) {
			return c.badArgument(arg(1), "`"+name+"` moves a pointer by a whole number of elements, and `"+c.text(arg(1))+"` is "+c.describe(d), "this is no integer",
				[]string{"`unsafe.Add(p, n)` moves an `unsafe.Ptr[T]` by `n` elements, and an `unsafe.Pointer` by `n` bytes; `n` may be negative"}, []string{})
		}
		if T.IsRawTyped(p.typ) {
			c.complete(T.Elem(T.Underlying(p.typ)))
			if c.valueOfC(node, arg(0), T.Elem(T.Underlying(p.typ))) {
				return invalid()
			}
		}
		return operand{mode: modeValue, typ: p.typ}
	case BuiltinTypeName:
		// Known for each instance: lowering writes the name.
		if !c.builtinCount(node, 1, 1) || c.measured(arg(0)).mode == modeInvalid {
			return invalid()
		}
		return operand{mode: modeValue, typ: types.String}
	case BuiltinLogOffset:
		// Known for each instance too.
		if !c.builtinCount(node, 2, 2) || c.measured(arg(0)).mode == modeInvalid || c.measured(arg(1)).mode == modeInvalid {
			return invalid()
		}
		return operand{mode: modeValue, typ: types.Uintptr}
	case BuiltinSizeof, BuiltinAlignof:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		x := c.measured(arg(0))
		if x.mode == modeInvalid {
			return invalid()
		}
		if x.mode == modeType {
			return c.badArgument(arg(0), "`"+name+"` takes a value, and `"+c.text(arg(0))+"` is a type", "this is a type",
				[]string{"`" + name + "(x)` is a constant: the operand is not evaluated, only its type is looked at"},
				[]string{"write a value of the type: `" + name + "(" + c.zeroOf(x.typ, c.text(arg(0))) + ")`"})
		}
		c.complete(x.typ)
		if T.Mentions(x.typ) {
			// What the value takes is known for each instance: no constant here.
			c.unsized = append(c.unsized, unsizedCall{node: node, of: x.typ})
			return operand{mode: modeValue, typ: types.Uintptr}
		}
		size := T.Size(x.typ, c.on.Layout)
		if b == BuiltinAlignof {
			size = T.Align(x.typ, c.on.Layout)
		}
		return operand{mode: modeConst, typ: types.Uintptr, val: constant.MakeInt(constant.FromInt64(size))}
	case BuiltinOffsetof:
		if !c.builtinCount(node, 1, 1) {
			return invalid()
		}
		sel := c.strip(arg(0))
		x := c.measured(arg(0))
		if x.mode == modeInvalid {
			return invalid()
		}
		at := int32(0)
		if c.tree.Node(sel).Kind == syntax.NodeSelector {
			at = c.info.Sel[sel]
		}
		if at == 0 || c.info.Selections[at].Kind != types.FieldSel {
			return c.badArgument(arg(0), "`"+name+"` takes a field of a struct, written `x.f`", "this is not a field",
				[]string{"`unsafe.Offsetof(x.f)` is the number of bytes from the start of `x` to its field `f`"}, []string{})
		}
		s := c.info.Selections[at]
		if len(s.Path) != 1 {
			return c.badArgument(arg(0), "`"+name+"` takes a field of the struct itself, and `"+c.text(c.tree.Node(sel).B)+"` is a field of an embedded struct", "this field is promoted",
				[]string{"the offset is counted from the start of the struct that is written before the dot"},
				[]string{"name the embedded field on the way, and add the two offsets"})
		}
		base := c.info.TypeOf[c.tree.Node(sel).A]
		if base == types.Invalid || T.Under(base) != types.KindStruct {
			return c.badArgument(arg(0), "`"+name+"` takes a field of a struct that is written before the dot, and this one is reached through a pointer", "this is not a field of a struct held here",
				[]string{"the offset is counted from the start of the struct, which a pointer is not"}, []string{})
		}
		c.complete(base)
		if T.Mentions(base) {
			// Where the field lies is known for each instance: no constant here.
			c.unsized = append(c.unsized, unsizedCall{node: node, of: base, field: true})
			return operand{mode: modeValue, typ: types.Uintptr}
		}
		return operand{mode: modeConst, typ: types.Uintptr, val: constant.MakeInt(constant.FromInt64(T.Offset(base, int(s.Path[0]), c.on.Layout)))}
	}
	c.rest(n.B, 0)
	c.notYet(c.span(n.A), "calls of `"+name+"`", []string{})
	return invalid()
}

// measured checks the operand of `unsafe.Sizeof` and its siblings, which is not
// evaluated: only its type is looked at, so nothing in it moves or is read.
func (c *checker) measured(node int32) operand {
	before := c.unevaluated
	c.unevaluated = true
	x := c.expr(node)
	c.unevaluated = before
	if x.mode == modeType || x.mode == modeInvalid {
		return x
	}
	c.single(&x)
	if x.mode != modeInvalid && x.typ == types.UntypedNull {
		c.nullAlone(node)
		return invalid()
	}
	c.defaultType(&x)
	return x
}

// zeroOf writes a value of a type for a help line: a conversion where the type is a
// number, a string or a boolean, and the name of a variable of the type otherwise.
func (c *checker) zeroOf(t types.Type, text string) string {
	T := &c.info.Types
	switch {
	case T.IsNumeric(t):
		return text + "(0)"
	case T.IsString(t):
		return text + "(\"\")"
	case T.IsBoolean(t):
		return text + "(false)"
	}
	return "v"
}

// ---- What to write instead: help for a raw pointer that is used as something else

// unsafeName returns the name the file being checked knows package `unsafe` by.
func (c *checker) unsafeName() string {
	for i, p := range c.info.Packages {
		if p.Builtin && p.Path == "unsafe" {
			if shown := c.info.Types.Packages(); i < len(shown) {
				return shown[i]
			}
		}
	}
	return "unsafe"
}

// isZero reports whether an operand is the constant 0.
func (c *checker) isZero(x operand) bool {
	return x.mode == modeConst && x.val.Kind == constant.Integer && x.val.I.IsZero() && c.info.Types.IsInteger(x.typ)
}

// rawOperands adds, to the report of a binary operation that does not work on its
// operands, what a program writes for a raw pointer instead. x and y are the operands
// as they were written, and at the operator.
func (c *checker) rawOperands(d *diag.Diagnostic, op syntax.Kind, x operand, y operand) {
	T := &c.info.Types
	if x.mode == modeInvalid || y.mode == modeInvalid || x.mode == modeNone || y.mode == modeNone {
		return
	}
	xr, yr := T.IsRaw(x.typ), T.IsRaw(y.typ)
	if !xr && !yr {
		return
	}
	u := c.unsafeName()
	p, q := c.text(x.node), c.text(y.node)
	equality := op == syntax.Equal || op == syntax.NotEqual
	switch {
	case equality && xr && c.isZero(y):
		d.Notes = []string{"a raw pointer is no number, and comeback has no `nil`: the null pointer has a name of its own"}
		d.Fixes = []diag.Fix{{Span: c.span(y.node), Replacement: u + ".Null", Text: "compare with the null pointer"}}
	case equality && yr && c.isZero(x):
		d.Notes = []string{"a raw pointer is no number, and comeback has no `nil`: the null pointer has a name of its own"}
		d.Fixes = []diag.Fix{{Span: c.span(x.node), Replacement: u + ".Null", Text: "compare with the null pointer"}}
	case equality && xr && yr && (T.IsCFunc(x.typ) || T.IsCFunc(y.typ)):
		d.Notes = []string{"two pointers to functions of C compare when they have one type, and each compares with `" + u + ".Null`"}
	case (xr && T.IsCFunc(x.typ) || yr && T.IsCFunc(y.typ)) && !equality:
		d.Notes = []string{"a `" + c.cName() + ".Func` is the address of a function of C, and is compared with `==` and `!=` only"}
	case equality && xr && yr:
		d.Notes = []string{"two raw pointers compare when they have one type, or when one of them is " + article(u+".Pointer")}
		d.Fixes = []diag.Fix{{Span: c.span(y.node), Replacement: u + ".Pointer(" + q + ")", Text: "compare the addresses, whatever they point at"}}
	case xr && T.IsInteger(y.typ) && op == syntax.Add:
		d.Notes = []string{"a raw pointer is no number: it is moved by a function, which counts in elements of what it points at"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(x.node).Start, End: c.span(y.node).End}, Replacement: u + ".Add(" + p + ", " + q + ")", Text: "move the pointer with `" + u + ".Add`"}}
	case xr && T.IsInteger(y.typ) && op == syntax.Sub:
		d.Notes = []string{"a raw pointer is no number: it is moved by a function, which counts in elements of what it points at"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(x.node).Start, End: c.span(y.node).End}, Replacement: u + ".Add(" + p + ", -(" + q + "))", Text: "move the pointer back with `" + u + ".Add`"}}
	case xr && yr && op == syntax.Sub:
		d.Notes = []string{"raw pointers are compared with `==` and `!=` and moved with `" + u + ".Add`; they have no other operator"}
		d.Help = []string{"the distance between two addresses, in bytes, is `uintptr(" + p + ") - uintptr(" + q + ")`"}
	case xr && yr && (op == syntax.Less || op == syntax.LessEqual || op == syntax.Greater || op == syntax.GreaterEqual):
		d.Notes = []string{"raw pointers are compared with `==` and `!=` only: which of two addresses comes first says nothing unless both lie in one allocation"}
		between := c.tree.File.Text[c.span(x.node).End:c.span(y.node).Start]
		d.Fixes = []diag.Fix{{Span: source.Span{Start: c.span(x.node).Start, End: c.span(y.node).End}, Replacement: "uintptr(" + p + ")" + between + "uintptr(" + q + ")", Text: "to order two addresses, compare them as numbers"}}
	default:
		d.Notes = []string{"raw pointers are compared with `==` and `!=` and moved with `" + u + ".Add`; they have no other operator"}
	}
}

// rawWanted adds, to the report of a value that does not have the type its place
// needs, what a program writes where a raw pointer is on one side. It returns true
// when it had something to say.
func (c *checker) rawWanted(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	if found == types.Invalid || target == types.Invalid {
		return false
	}
	u := c.unsafeName()
	text := c.tree.Text(node)
	convert := func(why string) {
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: c.typeName(target) + "(" + text + ")", Text: why}}
	}
	if c.packedWanted(d, node, found, target) {
		return true
	}
	if c.textWanted(d, node, found, target) {
		return true
	}
	if c.codeWanted(d, node, found, target) {
		return true
	}
	switch {
	case T.IsRaw(target) && T.IsRaw(found) && T.IsRawTyped(target):
		d.Notes = []string{"a raw pointer that says what it points at can stand where " + article(u+".Pointer") + " is asked for; the other way round is a claim about what lies at the address, and the program writes it"}
		convert("say that the address holds " + c.a(T.Elem(T.Underlying(target))))
		d.Fixes[0].Choice = true
		return true
	case T.IsRaw(target) && T.IsRaw(found):
		d.Notes = []string{"`" + c.typeName(found) + "` is a type of its own over a raw pointer, and comeback never converts between types by itself"}
		convert("convert the value")
		return true
	case T.IsRaw(target) && found == types.UntypedInt:
		d.Notes = []string{"a raw pointer is no number, and comeback has no `nil`: the null pointer is written `" + u + ".Null`"}
		if c.writesZero(node) {
			d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: u + ".Null", Text: "write the null pointer"}}
		}
		return true
	case T.IsRaw(target) && T.Under(found) == types.KindUintptr && !T.IsRawTyped(target):
		d.Notes = []string{"a number becomes an address only where the program says so"}
		convert("convert the number to an address")
		return true
	case T.IsRaw(target) && T.Under(found) == types.KindPointer:
		d.Notes = []string{"an owning pointer owns what it points at, and a raw pointer is only its address: the two never convert by themselves"}
		d.Help = []string{"the address of what `" + text + "` owns is `" + u + ".Addr(&*" + text + ")`; `" + text + "` goes on owning it"}
		return true
	case T.IsRaw(found) && T.Under(target) == types.KindPointer:
		d.Notes = []string{"an owning pointer owns what it points at, and frees it; a raw pointer is only an address, and nothing says who owns what lies there"}
		return true
	case T.IsRaw(found) && T.Under(target) == types.KindUintptr:
		d.Notes = []string{"an address becomes a number only where the program says so"}
		convert("convert the address to a number")
		return true
	}
	return false
}

// writesZero reports whether an expression is a constant that is the number 0.
func (c *checker) writesZero(node int32) bool {
	v := c.info.ValueOf[c.strip(node)]
	return v.Kind == constant.Integer && v.I.IsZero()
}

// rawConversion adds, to the report of a conversion that does not exist, the steps
// that lead from a number to a raw pointer and back.
func (c *checker) rawConversion(d *diag.Diagnostic, arg int32, from types.Type, target types.Type) {
	T := &c.info.Types
	u := c.unsafeName()
	text := c.text(arg)
	if c.readPacked(d, arg, from, func(value types.Type) bool { return T.ConvertibleTo(value, target) }) {
		return
	}
	switch {
	case from == types.UntypedNull:
		d.Notes = []string{"`" + u + ".Null` is the null pointer of the raw pointer types, and of no other type"}
	case (T.IsRaw(target) || T.IsCFunc(target)) && T.IsInteger(from) && c.writesZero(arg):
		d.Notes = []string{"an address is no number: the null pointer is written `" + u + ".Null`"}
		d.Fixes = []diag.Fix{{Span: c.span(arg), Replacement: u + ".Null", Text: "write the null pointer"}}
	case c.codeApart(d, arg, from, target):
	case T.IsRawTyped(target) && T.Under(from) == types.KindUintptr:
		d.Notes = []string{"a number becomes " + article(u+".Pointer") + ", which claims nothing of what lies at the address; saying what lies there is a second step"}
		d.Help = []string{"write both steps: `" + c.typeName(target) + "(" + u + ".Pointer(" + text + "))`"}
	case T.IsRaw(target) && T.IsInteger(from):
		d.Notes = []string{"of the numbers, only a `uintptr` converts to a raw pointer: it is the one that is meant to hold an address"}
		d.Help = []string{"convert the number first: `" + u + ".Pointer(uintptr(" + text + "))`"}
	case T.IsRaw(from) && T.IsInteger(target):
		d.Notes = []string{"a raw pointer converts to a `uintptr`, the number that is meant to hold an address, and to no other number"}
		d.Help = []string{"convert in two steps: `" + c.typeName(target) + "(uintptr(" + text + "))`"}
	case T.IsRaw(target) && T.Under(from) == types.KindPointer:
		d.Notes = []string{"an owning pointer owns what it points at, and a raw pointer is only its address: no conversion leads from one to the other"}
		d.Help = []string{"the address of what `" + text + "` owns is `" + u + ".Addr(&*" + text + ")`; `" + text + "` goes on owning it"}
	case T.IsRaw(from) && T.Under(target) == types.KindPointer:
		d.Notes = []string{"an owning pointer owns what it points at, and frees it; a raw pointer is only an address, and no conversion makes an owner of it"}
	case T.IsRaw(target) || T.IsRaw(from):
		d.Notes = []string{"a raw pointer converts to another raw pointer type and to `uintptr`, and a `uintptr` converts to `" + u + ".Pointer`"}
	}
}
