package types

// Layout says what the sizes of types depend on: the width of a pointer on the target,
// in bytes. The 64 bit types are aligned to 8 bytes, as they are on every target cb
// supports.
//
// The sizes computed here follow the rules LLVM lays out the types of the emitter by.
// They are used only where the compiler needs a number while it runs: to make a value
// with alternatives as large as its largest alternative. Every other size in a program
// is a constant LLVM computes for the target.
type Layout struct {
	Pointer int64
}

// extent is the size and the alignment of a type, in bytes.
type extent struct {
	size  int64
	align int64
}

func roundUp(n int64, to int64) int64 {
	return (n + to - 1) / to * to
}

// row returns the extent of parts laid out one after the other, each at the next
// position its alignment allows: a struct.
func row(parts []extent) extent {
	whole := extent{size: 0, align: 1}
	for _, p := range parts {
		whole.size = roundUp(whole.size, p.align) + p.size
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

func (t Table) extent(x Type, l Layout) extent {
	u := t.Underlying(x)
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
		return row([]extent{pointer, word})
	case KindSlice:
		return row([]extent{pointer, word, word})
	case KindMap:
		return pointer
	case KindArray:
		e := t.extent(n.elem, l)
		return extent{size: n.length * roundUp(e.size, e.align), align: e.align}
	case KindStruct:
		parts := []extent{}
		for i := 0; i < int(n.count); i++ {
			parts = append(parts, t.extent(t.fields[int(n.first)+i].Type, l))
		}
		return row(parts)
	case KindTuple:
		parts := []extent{}
		for i := 0; i < int(n.count); i++ {
			parts = append(parts, t.extent(t.elems[int(n.first)+i], l))
		}
		return row(parts)
	case KindOptional:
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
