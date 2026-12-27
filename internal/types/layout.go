package types

// Layout says what the sizes of types depend on: the width of a pointer on the target,
// in bytes, and the most bytes a value of one type may take there. The 64 bit types are
// aligned to 8 bytes, as they are on every target cb supports.
//
// The sizes computed here follow the rules LLVM lays out the types of the emitter by.
// They are used only where the compiler needs a number while it runs: to make a value
// with alternatives as large as its largest alternative. Every other size in a program
// is a constant LLVM computes for the target.
type Layout struct {
	Pointer int64
	Max     int64 // the most bytes a value may take; 0 stands for MaxSize
}

// most is the most bytes a value may take with a layout.
func (l Layout) most() int64 {
	if l.Max == 0 {
		return MaxSize
	}
	return l.Max
}

// extent is the size and the alignment of a type, in bytes.
type extent struct {
	size  int64
	align int64
}

// MaxSize is the most bytes a value of one type may take on a target with pointers of
// 64 bits: 1 TiB. A type that needs more is rejected where it is written, so every size
// that reaches the emitter and LLVM is far from the 64 bits where their arithmetic would
// wrap. A target with pointers of 32 bits has a limit of its own (see Layout).
const MaxSize = 1 << 40

// unbounded is what a size is held at once it has passed every bound. The arithmetic
// below never goes past it, so it cannot wrap.
const unbounded = 1 << 62

func clamp(n int64) int64 {
	if n < 0 || n > unbounded {
		return unbounded
	}
	return n
}

// times multiplies two sizes without wrapping.
func times(a int64, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > unbounded/b {
		return unbounded
	}
	return a * b
}

func roundUp(n int64, to int64) int64 {
	return clamp((n + to - 1) / to * to)
}

// TooLarge reports whether a value of x takes more bytes than the layout allows. own says
// whether that is the doing of x itself: it is false when a part of x, an element, a
// field or an alternative, is too large already.
func (t Table) TooLarge(x Type, l Layout) (large bool, own bool) {
	if t.extent(x, l).size <= l.most() {
		return false, false
	}
	n := t.types[t.Underlying(x)]
	parts := []Type{}
	switch n.kind {
	case KindArray, KindOptional:
		parts = append(parts, n.elem)
	case KindResult:
		parts = append(parts, n.elem, n.key)
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) {
				parts = append(parts, f.Type)
			}
		}
	case KindTuple, KindInterface:
		for i := 0; i < int(n.count); i++ {
			parts = append(parts, t.elems[int(n.first)+i])
		}
	}
	for _, p := range parts {
		if t.extent(p, l).size > l.most() {
			return true, false
		}
	}
	return true, true
}

// row returns the extent of parts laid out one after the other, each at the next
// position its alignment allows: a struct.
func row(parts []extent) extent {
	whole := extent{size: 0, align: 1}
	for _, p := range parts {
		whole.size = clamp(roundUp(whole.size, p.align) + p.size)
		whole.align = max(whole.align, p.align)
	}
	whole.size = roundUp(whole.size, whole.align)
	return whole
}

// Size returns the number of bytes a value of x takes in memory, padding included.
func (t Table) Size(x Type, l Layout) int64 {
	return t.extent(x, l).size
}

// Align returns the alignment of x in bytes.
func (t Table) Align(x Type, l Layout) int64 {
	return t.extent(x, l).align
}

// Offset returns the number of bytes from the start of a struct to its field i.
func (t Table) Offset(x Type, i int, l Layout) int64 {
	n := t.types[t.Underlying(x)]
	at := int64(0)
	for j := 0; j <= i && j < int(n.count); j++ {
		e := t.extent(t.fields[int(n.first)+j].Type, l)
		at = roundUp(at, e.align)
		if j < i {
			at = clamp(at + e.size)
		}
	}
	return at
}

// Payload returns the room a result or a union needs for what it holds, whichever
// alternative that is: the size of the largest alternative, rounded up to the alignment
// of the most aligned one, and that alignment.
func (t Table) Payload(x Type, l Layout) (int64, int64) {
	u := t.Underlying(x)
	n := t.types[u]
	room := extent{size: 0, align: 1}
	fit := func(alternative Type) {
		e := t.extent(alternative, l)
		room.size = max(room.size, e.size)
		room.align = max(room.align, e.align)
	}
	switch n.kind {
	case KindResult:
		fit(n.elem)
		fit(n.key)
	case KindInterface:
		for i := 0; i < int(n.count); i++ {
			fit(t.elems[int(n.first)+i])
		}
	}
	return roundUp(room.size, room.align), room.align
}

// laid is a type on a target whose pointers have a number of bytes.
type laid struct {
	typ     Type
	pointer int64
}

// measured is the extent of a type, and how often a declared type had changed when it
// was found: it stands as long as none changes again.
type measured struct {
	extent  extent
	changes int
}

// extent returns the size and the alignment of x. What a type is made of is measured
// once: a type may hold another in several places, and that one another.
func (t Table) extent(x Type, l Layout) extent {
	u := t.Underlying(x)
	at := laid{typ: u, pointer: l.Pointer}
	if m, found := t.extents[at]; found && m.changes == t.changes {
		return m.extent
	}
	e := t.lay(u, l)
	switch t.types[u].kind {
	case KindArray, KindOptional, KindResult, KindStruct, KindTuple, KindInterface:
		t.extents[at] = measured{extent: e, changes: t.changes}
	}
	return e
}

// lay lays out a type by the extents of what it is made of: u is its own underlying
// type.
func (t Table) lay(u Type, l Layout) extent {
	n := t.types[u]
	pointer := extent{size: l.Pointer, align: l.Pointer}
	word := extent{size: 8, align: 8}
	switch n.kind {
	case KindBool, KindInt8, KindUint8:
		return extent{size: 1, align: 1}
	case KindInt16, KindUint16:
		return extent{size: 2, align: 2}
	case KindInt32, KindUint32, KindFloat32:
		return extent{size: 4, align: 4}
	case KindInt, KindInt64, KindUint, KindUint64, KindUintptr, KindFloat64:
		return word
	case KindString:
		// The bytes, their count, and the count the bytes are shared under.
		return row([]extent{pointer, word, pointer})
	case KindSlice:
		return row([]extent{pointer, word, word})
	case KindMap, KindPointer, KindShared, KindChan, KindRaw:
		return pointer
	case KindBorrow:
		if n.bits {
			return t.extent(n.elem, l)
		}
		return pointer
	case KindEnum:
		// A closed enum is stored as the integer type under it.
		return t.extent(n.elem, l)
	case KindFunc:
		// Two words: the code, and what the function captured.
		return row([]extent{pointer, pointer})
	case KindArray:
		e := t.extent(n.elem, l)
		return extent{size: times(n.length, roundUp(e.size, e.align)), align: e.align}
	case KindStruct:
		parts := []extent{}
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; t.apart(f) && !t.LentBits(f) {
				parts = append(parts, pointer)
			} else {
				parts = append(parts, t.extent(f.Type, l))
			}
		}
		return row(parts)
	case KindTuple:
		parts := []extent{}
		for i := 0; i < int(n.count); i++ {
			parts = append(parts, t.extent(t.elems[int(n.first)+i], l))
		}
		return row(parts)
	case KindOptional:
		if t.Null(u) {
			// What it holds is never 0, so 0 stands for none.
			return t.extent(n.elem, l)
		}
		return row([]extent{{size: 1, align: 1}, t.extent(n.elem, l)})
	case KindInterface:
		if n.count == 0 {
			// Two words: the method table, and the value or the address of its box.
			return row([]extent{pointer, pointer})
		}
		size, align := t.Payload(u, l)
		return row([]extent{{size: 1, align: 1}, {size: size, align: align}})
	case KindResult:
		size, align := t.Payload(u, l)
		return row([]extent{{size: 1, align: 1}, {size: size, align: align}})
	}
	return extent{size: 0, align: 1}
}
