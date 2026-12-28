package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/types"
)

// atomicDoes says what each atomic operation does to the storage, as a message puts it.
var atomicDoes = map[Builtin]string{
	BuiltinAtomicLoad:           "reads the storage a raw pointer points at in one step",
	BuiltinAtomicStore:          "writes the storage a raw pointer points at in one step",
	BuiltinAtomicSwap:           "exchanges what a raw pointer points at in one step",
	BuiltinAtomicCompareAndSwap: "compares and exchanges what a raw pointer points at in one step",
	BuiltinAtomicAdd:            "adds to the number a raw pointer points at in one step",
	BuiltinAtomicAnd:            "clears bits of the number a raw pointer points at in one step",
	BuiltinAtomicOr:             "sets bits of the number a raw pointer points at in one step",
}

// atomic reports whether a builtin is one of the atomic operations of package `unsafe`.
func atomic(b Builtin) bool {
	return b >= BuiltinAtomicLoad && b <= BuiltinAtomicOr
}

// acts reports whether a builtin changes something, so that a statement which calls it
// and drops what it yields still does its work.
func acts(b Builtin) bool {
	return b == BuiltinCopy || b == BuiltinDelete || b == BuiltinPop || b == BuiltinRecover || (atomic(b) && b != BuiltinAtomicLoad)
}

// atomicCall checks one of the seven atomic operations of package `unsafe`:
// `AtomicLoad(p)`, `AtomicStore(p, v)`, `AtomicSwap(p, v)`,
// `AtomicCompareAndSwap(p, old, new)`, `AtomicAdd(p, d)`, `AtomicAnd(p, m)` and
// `AtomicOr(p, m)`. p is an `unsafe.Ptr[T]` whose T is an integer type or a raw pointer
// type, and the last three take integers only. Each needs a block.
func (c *checker) atomicCall(node int32, b Builtin) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	name := "`" + c.unsafeName() + builtinNames[b][len("unsafe"):] + "`"
	u := c.unsafeName()
	arg := func(i int) int32 {
		return c.tree.ListAt(n.B, i)
	}
	count := 2
	switch b {
	case BuiltinAtomicLoad:
		count = 1
	case BuiltinAtomicCompareAndSwap:
		count = 3
	}
	if !c.builtinCount(node, count, count) {
		return invalid()
	}
	if c.borrowForPointer(arg(0), name) {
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
	text := c.text(arg(0))
	if c.notAFunction(arg(0), p.typ, name+" "+atomicDoes[b]) {
		c.rest(n.B, 1)
		return invalid()
	}
	if !T.IsRaw(p.typ) {
		c.rest(n.B, 1)
		help := []string{}
		switch {
		case T.IsCell(p.typ) && p.mode == modeVar && p.root != 0:
			help = []string{"for the pointer to what the cell holds, write `" + u + ".CellData(&" + text + ")`"}
		case p.mode == modeVar && p.root != 0:
			help = []string{"for a raw pointer to `" + text + "`, write `" + u + ".Addr(&" + text + ")`"}
		}
		return c.badArgument(arg(0), name+" "+atomicDoes[b]+", and `"+text+"` is "+c.describe(p), "this is no raw pointer", []string{}, help)
	}
	if !T.IsRawTyped(p.typ) {
		c.rest(n.B, 1)
		return c.badArgument(arg(0), name+" "+atomicDoes[b]+", and "+article(c.typeName(p.typ))+" does not say what is there", "this pointer has no type to read or write",
			[]string{"`" + u + ".Pointer` is a raw pointer to anything, as `void*` is in C"},
			[]string{"say what the pointer points at with a conversion: `" + u + ".Ptr[T](" + text + ")`, with the type for `T`"})
	}
	elem := T.Elem(T.Underlying(p.typ))
	c.complete(elem)
	whole := T.IsInteger(elem) && T.IsCopy(elem)
	// A closed enum is read, written and exchanged as the member it is: a state kept in
	// an atomic. Add, and, or compute a number, which could be that of no member.
	closed := c.isEnum(elem)
	if !whole && ((!T.IsRaw(elem) && !closed) || b >= BuiltinAtomicAdd) {
		c.rest(n.B, 1)
		c.atomicType(arg(0), b, name, elem)
		return invalid()
	}
	values := []string{}
	switch b {
	case BuiltinAtomicStore, BuiltinAtomicSwap:
		values = []string{"the value that " + name + " stores"}
	case BuiltinAtomicCompareAndSwap:
		values = []string{"the value that " + name + " expects to find", "the value that " + name + " stores"}
	case BuiltinAtomicAdd:
		values = []string{"the number that " + name + " adds"}
	case BuiltinAtomicAnd:
		values = []string{"the bits that " + name + " keeps"}
	case BuiltinAtomicOr:
		values = []string{"the bits that " + name + " sets"}
	}
	ok := true
	for i, context := range values {
		v := c.argument(arg(i + 1))
		c.single(&v)
		if v.mode != modeInvalid {
			c.assign(&v, elem, context, 0)
		}
		ok = ok && v.mode != modeInvalid
	}
	if !ok {
		return invalid()
	}
	c.crossing(node, arg(0), crossAtomic)
	switch b {
	case BuiltinAtomicStore:
		return operand{mode: modeNoValue}
	case BuiltinAtomicCompareAndSwap:
		return operand{mode: modeValue, typ: types.Bool}
	}
	return operand{mode: modeValue, typ: elem}
}

// atomicType reports an atomic operation on storage of a type it does not take, with
// the types it takes and what to use for the type that was given.
func (c *checker) atomicType(pointer int32, b Builtin, name string, elem types.Type) {
	T := &c.info.Types
	u := c.unsafeName()
	d := diag.Diagnostic{
		Code:    diag.AtomicType,
		Message: name + " cannot work on " + c.a(elem),
		Primary: diag.Label{Span: c.span(pointer), Text: "this points at " + c.a(elem)},
		Notes:   []string{"an atomic operation reads or writes its storage in one step of the processor, which a processor does for an integer and for a pointer: `int8` to `int64`, `uint8` to `uint64`, `int`, `uint`, `uintptr`, a type defined over one of them, and a raw pointer type"},
	}
	switch k := T.Under(elem); {
	case c.isEnum(elem):
		closed := c.typeName(elem)
		d.Code = diag.EnumOperator
		d.Message = name + " computes with a number, and `" + c.text(pointer) + "` points at " + c.a(elem) + ", a closed enum"
		d.Primary.Text = "the result could be a value that no member of `" + closed + "` has"
		d.Notes = []string{
			"a closed enum has only the values of its members, so its values are compared and never computed with",
			"`" + u + ".AtomicLoad`, `" + u + ".AtomicStore`, `" + u + ".AtomicSwap` and `" + u + ".AtomicCompareAndSwap` work on a closed enum: they read and write members",
		}
		d.Help = []string{"to go from one member to another in one step, write `" + u + ".AtomicCompareAndSwap(" + c.text(pointer) + ", old, new)` with the two members"}
	case T.IsRaw(elem):
		d.Message = name + " computes with a number, and `" + c.text(pointer) + "` points at a raw pointer"
		d.Primary.Text = "this points at " + c.a(elem)
		d.Notes = []string{"`" + u + ".AtomicLoad`, `" + u + ".AtomicStore`, `" + u + ".AtomicSwap` and `" + u + ".AtomicCompareAndSwap` work on a raw pointer; `" + u + ".AtomicAdd`, `" + u + ".AtomicAnd` and `" + u + ".AtomicOr` work on integers only"}
		d.Help = []string{"to move a pointer in one step, load it, compute the new one with `" + u + ".Add`, and store it with `" + u + ".AtomicCompareAndSwap` in a loop"}
	case T.IsInteger(elem):
		// An integer type with a cleanup method: a move type.
		d.Notes = append(d.Notes, c.a(elem)+" has a cleanup method, so each value has one owner: an atomic operation copies the number, and would make a second")
		d.Help = []string{"keep the number in storage of the type `" + c.typeName(T.Underlying(elem)) + "`, and convert where a value is taken out for good"}
	case k == types.KindBool:
		d.Help = []string{"keep the flag in a `uint32`: 0 for false and 1 for true"}
	case T.IsFloat(elem):
		d.Help = []string{"keep the bits of the number in an unsigned integer of the same size, and convert on the way in and out"}
	case k == types.KindPointer:
		d.Notes = append(d.Notes, "an owning pointer has one owner, and an atomic operation would copy it")
		d.Help = []string{"keep a raw pointer in the storage: `" + u + ".Ptr[" + c.typeName(T.Elem(T.Underlying(elem))) + "]`"}
	case k == types.KindShared:
		d.Notes = append(d.Notes, "a shared value counts its owners, and an atomic operation would copy the address and count nothing")
		d.Help = []string{"keep a raw pointer in the storage: `" + u + ".Ptr[" + c.typeName(T.Elem(T.Underlying(elem))) + "]`"}
	case k == types.KindChan:
		d.Notes = append(d.Notes, "a channel counts those who hold it, and an atomic operation would copy the address and count nothing")
		d.Help = []string{"send the channel on another channel, or keep it behind a lock"}
	case T.IsCell(elem):
		d.Help = []string{"point at what the cell holds: `" + u + ".CellData(&c)` yields `" + u + ".Ptr[" + c.typeName(T.CellElem(elem)) + "]`"}
	default:
		d.Help = []string{"guard a larger value with a lock, or keep it behind a raw pointer and exchange the pointer"}
	}
	c.report(d)
}

// borrowForPointer reports `&x` written where a function of package `unsafe` takes a raw
// pointer, as Go's `atomic.AddInt64(&n, 1)` has it, with the call that makes the
// pointer. name is the function, in its backquotes.
func (c *checker) borrowForPointer(arg int32, name string) bool {
	if !c.isBorrow(arg) {
		return false
	}
	T := &c.info.Types
	u := c.unsafeName()
	x := c.borrowed(arg)
	makes := u + ".Addr"
	if x.mode != modeInvalid && T.IsCell(x.typ) {
		makes = u + ".CellData"
	}
	text := c.text(arg)
	c.report(diag.Diagnostic{
		Code:    diag.BorrowMisplaced,
		Message: name + " takes a raw pointer, and `" + text + "` is a borrow",
		Primary: diag.Label{Span: c.span(arg), Text: "`&` lends a place, and makes no pointer"},
		Notes:   []string{"comeback has no pointers to variables in safe code. A raw pointer to a place is made by `" + u + ".Addr(&x)`, and the pointer to what a cell holds by `" + u + ".CellData(&c)`: the compiler checks nothing that is done through either"},
		Fixes:   []diag.Fix{{Span: c.span(arg), Replacement: makes + "(" + text + ")", Text: "make the pointer with `" + makes + "`"}},
	})
	return true
}
