package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the `unsafe` block, the operations that only a block may hold, and
// the places that are reached through a raw pointer.
//
// A block switches off no check. It allows the operations that this file reports
// anywhere else, each through crossing: a read or a write through a raw pointer (`*p`,
// and `p.f` as its short form), `unsafe.Read`, `unsafe.Write`, `unsafe.Slice`, an atomic
// operation, a call of an `unsafe func`, a call of a function of C, by its name or through a
// `c.Func`, and a conversion that says of an address what function lies there. The verifier
// of MIR finds the same operations by their spans, and knows nothing of this walk.
//
// An `unsafe func` is a function whose caller answers for something the compiler
// cannot check. It is called only, and only in a block: it is no value, it implements
// no method of an interface, and it is none of the functions that are called with no
// call written in the program (`main`, `init`, a cleanup method).

// unsafeWord returns where the word `unsafe` of a block is written.
func (c *checker) unsafeWord(node int32) source.Span {
	at := c.tree.Node(node).Span.Start
	return source.Span{Start: at, End: at + len("unsafe")}
}

// wordAndSpace returns the word `unsafe` of a block with the space after it: what a
// fix removes to leave a plain block.
func (c *checker) wordAndSpace(node int32) source.Span {
	word := c.unsafeWord(node)
	text := c.tree.File.Text
	for word.End < len(text) && text[word.End] == ' ' {
		word.End++
	}
	return word
}

// unsafeStmt checks an `unsafe` block.
func (c *checker) unsafeStmt(node int32) {
	n := c.tree.Node(node)
	outer, outerCrossed := c.block, c.crossed
	nested := outer != 0
	if nested {
		c.report(diag.Diagnostic{
			Code:    diag.UnsafeNested,
			Message: "this `unsafe` block stands inside another `unsafe` block",
			Primary: diag.Label{Span: c.unsafeWord(node), Text: "everything here is inside an `unsafe` block already"},
			Related: []diag.Label{{Span: c.unsafeWord(outer), Text: "the block around it starts here"}},
			Notes:   []string{"an `unsafe` block allows what is written inside it, in a block or a function literal inside it too: a second `unsafe` there allows nothing more"},
			Fixes:   []diag.Fix{{Span: c.wordAndSpace(node), Replacement: "", Text: "remove the word `unsafe`, which leaves a plain block"}},
		})
	}
	c.block, c.crossed = node, false
	c.stmt(n.A)
	crossed := c.crossed
	// What a block holds, the block around it holds too.
	c.block, c.crossed = outer, outerCrossed || crossed
	if crossed || nested || len(c.diags) > 0 {
		// A mistake may hide the operation the block was written for: one in the
		// block, or one before it that left a pointer without a type. The block is
		// looked at again when the program has no other mistake.
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.UnsafeUnused,
		Message: "this `unsafe` block holds nothing that needs one",
		Primary: diag.Label{Span: c.unsafeWord(node), Text: "nothing in this block reaches through a raw pointer or calls unchecked code"},
		Notes: []string{
			"an `unsafe` block allows seven things: a read or a write through a raw pointer, `unsafe.Read` and `unsafe.Write`, `unsafe.Slice`, an atomic operation, a call of a function of C, a call of an `unsafe func`, and a conversion that says what function of C lies at an address",
			"making a raw pointer, copying it, comparing it and computing with it need no block; a block is where a reader looks for what the compiler could not check, so one that holds nothing of the kind is a mistake",
		},
		Fixes: []diag.Fix{{Span: c.wordAndSpace(node), Replacement: "", Text: "remove the word `unsafe`, which leaves a plain block"}},
	})
}

// The operations that only an `unsafe` block may hold, as crossing names them.
const (
	crossDeref   = iota // `*p`
	crossField          // `p.f`
	crossMethod         // `p.M()`
	crossRead           // `unsafe.Read`
	crossWrite          // `unsafe.Write`
	crossSlice          // `unsafe.Slice`
	crossCall           // a call of an `unsafe func`
	crossExtern         // a call of an `extern` function
	crossAtomic         // an atomic operation
	crossPointer        // a call through a `c.Func`
	crossCode           // a conversion between a `c.Func` and another address
)

// crossing records one of the operations that only an `unsafe` block may hold, and
// reports it where no block is around it. node is the operation, and pointer the
// expression of the raw pointer it goes through; for a call of an `unsafe func`,
// pointer is what is called. The operand of `unsafe.Sizeof` and
// its siblings is not evaluated, so nothing in it is an operation.
func (c *checker) crossing(node int32, pointer int32, kind int) {
	if c.unevaluated {
		return
	}
	if c.block != 0 {
		c.crossed = true
		return
	}
	if c.inStmt != 0 && c.crossedIn == c.inStmt {
		return // one report for a statement: the fix is the same
	}
	c.crossedIn = c.inStmt
	p := "`" + c.text(pointer) + "`"
	d := diag.Diagnostic{Code: diag.OutsideUnsafe}
	switch kind {
	case crossDeref:
		d.Message = "`" + c.text(node) + "` reaches through a raw pointer, which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: p + " is " + c.rawName(pointer) + ": the compiler cannot check what it points at"}
	case crossField:
		d.Message = "`" + c.text(node) + "` reaches through the raw pointer " + p + ", which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: p + " is " + c.rawName(pointer) + ": the compiler cannot check what it points at"}
		d.Notes = []string{"`" + c.text(node) + "` is short for `(*" + c.text(pointer) + ")." + c.text(c.tree.Node(node).B) + "`: it reads or writes the storage the pointer points at"}
	case crossMethod:
		d.Message = "`" + c.text(node) + "` reaches a method through the raw pointer " + p + ", which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: p + " is " + c.rawName(pointer) + ": the compiler cannot check what it points at"}
		d.Notes = []string{"the receiver of the method is `*" + c.text(pointer) + "`: the storage the pointer points at"}
	case crossRead:
		d.Message = "`" + c.text(c.tree.Node(node).A) + "` takes a value out of the storage a raw pointer points at, which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: "this reads through " + p}
	case crossWrite:
		d.Message = "`" + c.text(c.tree.Node(node).A) + "` stores a value where a raw pointer points, which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: "this writes through " + p}
	case crossAtomic:
		b := c.info.Calls[node].Builtin
		d.Message = "`" + c.text(c.tree.Node(node).A) + "` " + atomicDoes[b] + ", which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: "this reaches through " + p}
	case crossSlice:
		d.Message = "`" + c.text(c.tree.Node(node).A) + "` makes a window from a raw pointer and a length, which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: "nothing checks that " + p + " points at this many elements"}
	case crossCall:
		fi := c.info.Calls[node].Func
		d.Message = p + " is an `unsafe func`, which only an `unsafe` block may call"
		d.Primary = diag.Label{Span: c.span(node), Text: "this call stands outside every `unsafe` block"}
		d.Related = c.declaredUnsafe(fi)
		d.Notes = []string{"an `unsafe func` asks of its caller something that the compiler cannot check, such as a pointer that points at a value of the right type which is still there. An `unsafe` block marks the call as a place where the program answers for it"}
		c.wrapInBlock(&d)
		c.report(d)
		return
	case crossExtern:
		f := c.info.Funcs[c.info.Calls[node].Func]
		d.Message = p + " is an `extern` function, which only an `unsafe` block may call"
		d.Primary = diag.Label{Span: c.span(node), Text: "this call stands outside every `unsafe` block"}
		d.Related = []diag.Label{{Span: c.externWord(f.Decl), Text: "`" + f.Name + "` is declared `extern` here"}}
		d.Notes = []string{"a function of C is not checked by the compiler: that the declaration says what the function really takes, that every pointer it is given points where the function expects, and that it keeps none of them for later is for the program to get right. An `unsafe` block marks where it does"}
		c.wrapInBlock(&d)
		c.report(d)
		return
	case crossPointer:
		d.Message = p + " is a pointer to a function of C, which only an `unsafe` block may call"
		d.Primary = diag.Label{Span: c.span(node), Text: "this call stands outside every `unsafe` block"}
		d.Notes = []string{"the compiler checks neither the pointer nor the function: that the pointer is not null, that a function lies there which takes what its type says, and that the function keeps no pointer it is given for later is for the program to get right. An `unsafe` block marks where it does"}
		c.wrapInBlock(&d)
		c.report(d)
		return
	case crossCode:
		d.Message = "`" + c.text(node) + "` converts the address of a function of C, which only an `unsafe` block may do"
		d.Primary = diag.Label{Span: c.span(node), Text: "nothing checks what lies at this address"}
		d.Notes = []string{"the type of a `" + c.cName() + ".Func` says how the function is called: that a function lies at the address, and that it takes and returns what the type says, is for the program to get right. An `unsafe` block marks where it does"}
		c.wrapInBlock(&d)
		c.report(d)
		return
	}
	d.Notes = append(d.Notes, "the compiler does not know what is behind a raw pointer: that the storage is still there, that it holds a value of the type, and that nothing else is using it is for the program to get right. An `unsafe` block marks where it does")
	c.wrapInBlock(&d)
	c.report(d)
}

// declaredUnsafe returns the label that shows where a function is declared `unsafe
// func`: the word of its declaration.
func (c *checker) declaredUnsafe(fi int32) []diag.Label {
	decl := c.declOf(fi)
	if decl == 0 {
		return []diag.Label{}
	}
	name := c.info.Objects[c.info.Funcs[fi].Object].Name
	if strings.Contains(name, "[") {
		name = c.tree.Name(c.tree.Node(decl).A) // an instance: the declaration names none
	}
	return []diag.Label{{Span: c.unsafeWord(decl), Text: "`" + name + "` is declared `unsafe func` here"}}
}

// calledByItself reports a function declared `unsafe func` that is called with no call
// written in the program, so that no `unsafe` block can stand around the call: `main`,
// an `init` function and a cleanup method. what names the function, and when says who
// calls it. The function is checked from here on as one declared without the word.
func (c *checker) calledByItself(fi int32, what string, when string) {
	f := c.info.Funcs[fi]
	if !f.Unsafe {
		return
	}
	f.Unsafe = false
	c.info.Funcs[fi] = f
	c.report(diag.Diagnostic{
		Code:    diag.UnsafeFuncNoCaller,
		Message: what + " cannot be an `unsafe func`",
		Primary: diag.Label{Span: c.unsafeWord(f.Decl), Text: "only an `unsafe` block may call an `unsafe func`"},
		Notes:   []string{when + ": no `unsafe` block stands around such a call, so nothing would answer for what the function asks of its caller"},
		Fixes:   []diag.Fix{{Span: c.wordAndSpace(f.Decl), Replacement: "", Text: "remove the word `unsafe`; what the function does through raw pointers stays in `unsafe` blocks inside it"}},
	})
}

// unsafeValue reports an `unsafe func` that is named and not called: node is its name,
// or the selector of a method.
func (c *checker) unsafeValue(node int32, fi int32) {
	name := "`" + c.text(node) + "`"
	d := diag.Diagnostic{
		Code:    diag.UnsafeFuncValue,
		Message: name + " is an `unsafe func` and cannot be used as a value",
		Primary: diag.Label{Span: c.span(node), Text: name + " is not called here"},
		Related: c.declaredUnsafe(fi),
		Notes:   []string{"only an `unsafe` block may call an `unsafe func`: the block marks where the program answers for what the function asks of its caller. A function value is called wherever it ends up, by code that cannot know what it holds, so no block would answer for those calls"},
	}
	if literal := c.inBlockLiteral(fi, c.text(node)); literal != "" {
		d.Help = []string{"to pass it on, write a function literal that makes the call in a block: `" + literal + "`", "the literal is a function like any other: the block in it answers for every call that is made through the value"}
	} else {
		d.Help = []string{"to pass it on, write a function literal with the same parameters that makes the call in a block: `func(...) { unsafe { " + c.text(node) + "(...) } }`", "the literal is a function like any other: the block in it answers for every call that is made through the value"}
	}
	c.report(d)
}

// inBlockLiteral returns the function literal that calls an `unsafe func` in a block, which
// is what a program writes where it wants the function as a value. callee is how the
// place names the function. The answer is empty where the literal cannot be spelled
// from the declaration: a parameter without a name, a variadic one, a signature
// written over several lines or in another file, which may know its packages by
// other names.
func (c *checker) inBlockLiteral(fi int32, callee string) string {
	f := c.info.Funcs[fi]
	if f.Decl == 0 || c.tree.Node(f.Decl).Kind != syntax.NodeFuncDecl || f.File != c.file {
		return ""
	}
	sig := c.tree.Text(c.tree.Node(f.Decl).B)
	if strings.ContainsAny(sig, "\n`") || strings.Contains(sig, "...") {
		return ""
	}
	args := []string{}
	for _, p := range f.Params {
		o := c.info.Objects[p]
		if o.Name == "" || o.Name == "_" {
			return ""
		}
		args = append(args, pick(o.Mode == types.ModeInout, "&", "")+o.Name)
	}
	call := callee + "(" + strings.Join(args, ", ") + ")"
	if len(f.Results) > 0 || f.Fails {
		call = "return " + call
	}
	return "func" + sig + " { unsafe { " + call + " } }"
}

// rawName returns the type of a raw pointer expression with its article, as the file
// names the package.
func (c *checker) rawName(pointer int32) string {
	t := c.info.TypeOf[pointer]
	if t == types.Invalid {
		return "a raw pointer"
	}
	return article(c.typeName(t))
}

// wrapInBlock adds, to the report of an operation outside a block, the fix that puts
// its statement in one. A statement that declares a variable is left to the reader:
// in a block the variable would end with the block.
func (c *checker) wrapInBlock(d *diag.Diagnostic) {
	if c.inStmt == 0 {
		d.Help = append(d.Help, "the value of a package variable is computed outside every block: give the variable its value in an `init` function, inside an `unsafe` block")
		return
	}
	n := c.tree.Node(c.inStmt)
	declares := n.Kind == syntax.NodeVarDecl || n.Kind == syntax.NodeConstDecl || (n.Kind == syntax.NodeAssign && n.Op == syntax.Define)
	if declares {
		d.Help = append(d.Help, "put this statement and the ones that use what it declares in a block: `unsafe { ... }`", "or declare the variable before the block and assign to it inside")
		return
	}
	text := c.tree.File.Text
	stmt := text[n.Span.Start:n.Span.End]
	if !strings.Contains(stmt, "\n") {
		d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "unsafe { " + stmt + " }", Text: "put the statement in an `unsafe` block", Choice: true}}
		return
	}
	if strings.Contains(stmt, "`") {
		// A string that is written over several lines keeps its text as it is.
		d.Help = append(d.Help, "put the statement in a block: `unsafe { ... }`")
		return
	}
	// The statement takes several lines: each moves one step to the right.
	start := n.Span.Start
	for start > 0 && text[start-1] != '\n' {
		start--
	}
	indent := text[start:n.Span.Start]
	if strings.TrimLeft(indent, " \t") != "" {
		d.Help = append(d.Help, "put the statement in a block: `unsafe { ... }`")
		return
	}
	lines := strings.Split(stmt, "\n")
	out := "unsafe {\n" + indent + "\t" + lines[0]
	for _, line := range lines[1:] {
		if line == "" {
			out += "\n"
			continue
		}
		out += "\n\t" + line
	}
	out += "\n" + indent + "}"
	d.Fixes = []diag.Fix{{Span: n.Span, Replacement: out, Text: "put the statement in an `unsafe` block", Choice: true}}
}

// rawPointee checks `*p` and the left side of `p.f` where p is a raw pointer: the
// place it points at. node is the whole expression and pointer the expression of p.
// The result is invalid for an `unsafe.Pointer`, which does not say what is there.
func (c *checker) rawPointee(node int32, pointer int32, x operand) operand {
	T := &c.info.Types
	if c.notAFunction(pointer, x.typ, "`"+c.text(node)+"` reaches what a raw pointer points at") {
		return invalid()
	}
	if !T.IsRawTyped(x.typ) {
		name := c.text(pointer)
		u := c.unsafeName()
		c.report(diag.Diagnostic{
			Code:    diag.UntypedDeref,
			Message: "`" + c.text(node) + "` cannot reach what `" + name + "` points at: " + article(c.typeName(x.typ)) + " does not say what is there",
			Primary: diag.Label{Span: c.span(pointer), Text: "this pointer has no type to read or write"},
			Notes:   []string{"`" + u + ".Pointer` is a raw pointer to anything, as `void*` is in C: it can be stored, compared and passed on, and what it points at is reached through a pointer that names a type"},
			Help:    []string{"say what the pointer points at with a conversion: `" + u + ".Ptr[T](" + name + ")`, with the type for `T`"},
		})
		return invalid()
	}
	elem := T.Elem(T.Underlying(x.typ))
	c.complete(elem)
	if c.tree.Node(node).Kind == syntax.NodeUnary && c.valueOfC(node, pointer, elem) {
		return invalid()
	}
	// No variable holds the place, and it cannot be left empty.
	return operand{mode: modeVar, typ: elem, reach: reachInside}
}

// behindRaw returns the expression of the raw pointer that a place is reached
// through, or 0 for a place that no raw pointer leads to: `p` for `*p`, `p.f`,
// `p.f.g[i]`, `&p.f`, a window `p.f[a:b]` and an element `unsafe.Slice(p, n)[i]`.
func (c *checker) behindRaw(node int32) int32 {
	T := &c.info.Types
	raw := func(at int32) bool {
		t := c.info.TypeOf[at]
		return t != types.Invalid && T.Under(t) == types.KindRaw
	}
	for node != 0 {
		node = c.placeIn(node)
		n := c.tree.Node(node)
		switch {
		case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul:
			if raw(n.A) {
				return n.A
			}
			node = n.A
		case n.Kind == syntax.NodeUnary && n.Op == syntax.And:
			node = n.A
		case n.Kind == syntax.NodeSelector:
			at := c.info.Sel[node]
			if at == 0 || c.info.Selections[at].Kind != types.FieldSel {
				return 0
			}
			if raw(n.A) {
				return n.A
			}
			node = n.A
		case n.Kind == syntax.NodeIndex || n.Kind == syntax.NodeSlice:
			if t := c.info.TypeOf[n.A]; t == types.Invalid || T.Under(t) == types.KindMap {
				return 0
			}
			if c.rawWindow(n.A) {
				// An element or a part of a window that `unsafe.Slice` made: the
				// storage is that of the pointer the window was made from.
				call := c.tree.Node(c.bare(n.A))
				if c.tree.ListLen(call.B) > 0 {
					return c.tree.ListAt(call.B, 0)
				}
				return 0
			}
			node = n.A
		default:
			return 0
		}
	}
	return 0
}

// rawWindow reports whether an expression is a call of `unsafe.Slice`: a window that
// has no source, and so none that could end before it does.
func (c *checker) rawWindow(node int32) bool {
	node = c.bare(node)
	if c.tree.Node(node).Kind != syntax.NodeCall {
		return false
	}
	call := c.info.Calls[node]
	return call.Kind == CallBuiltin && call.Builtin == BuiltinSlice
}

// rawCall checks the three functions of package `unsafe` that reach through a raw
// pointer: `unsafe.Read(p)`, `unsafe.Write(p, v)` and `unsafe.Slice(p, n)`.
func (c *checker) rawCall(node int32, b Builtin) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	name := builtinNames[b]
	u := c.unsafeName()
	arg := func(i int) int32 {
		return c.tree.ListAt(n.B, i)
	}
	count := 2
	if b == BuiltinRead {
		count = 1
	}
	if !c.builtinCount(node, count, count) {
		return invalid()
	}
	if c.borrowForPointer(arg(0), "`"+name+"`") {
		c.rest(n.B, 1)
		return invalid()
	}
	p := c.argument(arg(0))
	c.single(&p)
	if p.mode != modeInvalid && p.typ == types.UntypedNull {
		c.nullAlone(arg(0))
		p = invalid()
	}
	c.defaultType(&p)
	if p.mode == modeInvalid {
		c.rest(n.B, 1)
		return invalid()
	}
	does := map[Builtin]string{
		BuiltinRead:  "takes a value out of the storage a raw pointer points at",
		BuiltinWrite: "stores a value where a raw pointer points",
		BuiltinSlice: "makes a window of the elements a raw pointer points at",
	}[b]
	if c.notAFunction(arg(0), p.typ, "`"+name+"` "+does) {
		c.rest(n.B, 1)
		return invalid()
	}
	if !T.IsRaw(p.typ) {
		c.rest(n.B, 1)
		help := []string{}
		text := c.text(arg(0))
		switch {
		case T.Under(p.typ) == types.KindPointer:
			help = []string{"what an owning pointer owns is read and written as `*" + text + "`, with no block: the compiler checks it"}
		case T.IsShared(p.typ):
			help = []string{"what is shared is read as `*" + text + "`, with no block, and nothing writes it"}
		case T.Under(p.typ) == types.KindSlice && b == BuiltinSlice:
			help = []string{"a window of a slice is written `" + text + "[a:b]`, and is checked", "for the pointer to its first element, write `" + u + ".SliceData(&" + text + ")`"}
		case T.Under(p.typ) == types.KindSlice && p.mode == modeVar && p.root != 0:
			help = []string{"for the pointer to its first element, write `" + u + ".SliceData(&" + text + ")`"}
		case T.IsCell(p.typ) && p.mode == modeVar && p.root != 0:
			help = []string{"for the pointer to what the " + pick(T.IsRoom(p.typ), "room", "cell") + " holds, write `" + u + ".CellData(&" + text + ")`"}
		case p.mode == modeVar && p.root != 0:
			help = []string{"for a raw pointer to `" + text + "`, write `" + u + ".Addr(&" + text + ")`"}
		}
		return c.badArgument(arg(0), "`"+name+"` "+does+", and `"+c.text(arg(0))+"` is "+c.describe(p), "this is no raw pointer", []string{}, help)
	}
	if !T.IsRawTyped(p.typ) {
		c.rest(n.B, 1)
		return c.badArgument(arg(0), "`"+name+"` "+does+", and "+article(c.typeName(p.typ))+" does not say what is there", "this pointer has no type to read or write",
			[]string{"`" + u + ".Pointer` is a raw pointer to anything, as `void*` is in C"},
			[]string{"say what the pointer points at with a conversion: `" + u + ".Ptr[T](" + c.text(arg(0)) + ")`, with the type for `T`"})
	}
	elem := T.Elem(T.Underlying(p.typ))
	c.complete(elem)
	if c.valueOfC(node, arg(0), elem) {
		c.rest(n.B, 1)
		return invalid()
	}
	switch b {
	case BuiltinRead:
		c.crossing(node, arg(0), crossRead)
		return operand{mode: modeValue, typ: elem}
	case BuiltinWrite:
		v := c.argument(arg(1))
		c.pass(&v, types.ModeSink, elem, "the value that `"+name+"` stores", 0, false, 0)
		if v.mode == modeInvalid {
			return invalid()
		}
		c.crossing(node, arg(0), crossWrite)
		return operand{mode: modeNoValue}
	}
	length := c.argument(arg(1))
	c.single(&length)
	if length.mode != modeInvalid {
		c.assign(&length, types.Int, "the length of the window `"+name+"` makes", 0)
	}
	if length.mode == modeInvalid {
		return invalid()
	}
	if length.mode == modeConst {
		if v, whole := constant.ToInt(length.val); whole && v.Sign() < 0 {
			return c.badArgument(arg(1), "`"+name+"` makes a window of a number of elements, and `"+c.text(arg(1))+"` is negative", "a window cannot have fewer than no elements", []string{}, []string{})
		}
	}
	c.crossing(node, arg(0), crossSlice)
	return operand{mode: modeValue, typ: T.Slice(elem), window: true}
}
