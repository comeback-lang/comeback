package types

// Facts about ownership that messages need in words: why a type is a move type, and
// whether a value of it can be cloned. And one that frees need: whether a value owns
// anything.

// NeedsDrop reports whether a value of x may own something that has to be given back
// when the owner of the value dies: the bytes of a string, the buffer of a slice, a
// map, what a pointer owns, the count of a shared value or of a channel, what an interface
// value holds, a function value with what it captured, and anything that holds one of them. A
// value of a type with a cleanup method needs the call of that method. Numbers and booleans own nothing, nor does
// what is made only of them.
func (t Table) NeedsDrop(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.needsDrop(x)
}

func (t Table) needsDrop(x Type) bool {
	if t.HasCleanup(x) {
		return true
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindString, KindSlice, KindMap, KindPointer, KindShared, KindChan, KindFunc:
		return true
	case KindParam:
		// A copy type may own memory, as a string does.
		return t.some(u, propNeedsDrop)
	case KindArray:
		return n.length > 0 && t.needsDrop(n.elem)
	case KindOptional:
		return t.needsDrop(n.elem)
	case KindResult:
		return t.needsDrop(n.elem) || t.needsDrop(n.key)
	case KindInterface:
		if n.count == 0 {
			return true
		}
		for i := 0; i < int(n.count); i++ {
			if t.needsDrop(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.needsDrop(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindStruct:
		if n.room {
			return false // whoever fills a room empties it
		}
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) && t.needsDrop(f.Type) {
				return true
			}
		}
	}
	return false
}

// ZeroCleans reports whether freeing a zero value of x would call a cleanup method:
// a type that has one, and an array, struct, tuple, result or union that holds such a
// type in place. The none of an optional, an empty slice or map and a pointer hold
// nothing to clean up.
func (t Table) ZeroCleans(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.zeroCleans(x)
}

func (t Table) zeroCleans(x Type) bool {
	if t.types[x].kind == KindParam && t.grants(x, ConsCopyable) {
		return false
	}
	if t.HasCleanup(x) {
		return true
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindParam:
		return !t.grants(u, ConsCopyable) && t.some(u, propZeroCleans)
	case KindArray:
		return n.length > 0 && t.zeroCleans(n.elem)
	case KindResult:
		return t.zeroCleans(n.elem) || t.zeroCleans(n.key)
	case KindInterface, KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.zeroCleans(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindStruct:
		if n.room {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) && t.zeroCleans(f.Type) {
				return true
			}
		}
	}
	return false
}

// HoldsCleanup reports whether the end of a variable of type x runs a cleanup method
// that is in the variable itself: x has one, or x is a struct, an array, a tuple, an
// optional, a result or a union with a part of such a type. A slice, a map and a
// pointer keep their values elsewhere and do not count.
func (t Table) HoldsCleanup(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.holdsCleanup(x)
}

func (t Table) holdsCleanup(x Type) bool {
	if t.types[x].kind == KindParam && t.grants(x, ConsCopyable) {
		return false
	}
	if t.HasCleanup(x) {
		return true
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindParam:
		return !t.grants(u, ConsCopyable) && t.some(u, propHoldsCleanup)
	case KindArray:
		return n.length > 0 && t.holdsCleanup(n.elem)
	case KindOptional:
		return t.holdsCleanup(n.elem)
	case KindResult:
		return t.holdsCleanup(n.elem) || t.holdsCleanup(n.key)
	case KindInterface, KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.holdsCleanup(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindStruct:
		if n.room {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) && t.holdsCleanup(f.Type) {
				return true
			}
		}
	}
	return false
}

// A writes a type for a message with its article: "an `int`", "a `User`".
func (t Table) A(x Type) string {
	return article(t.String(x))
}

// Article puts a name in a message with its article: "an `int`", "a `User`".
func Article(name string) string {
	return article(name)
}

// article puts a name in a message with its article: "an `int`", "a `User`".
func article(name string) string {
	if len(name) > 7 && (name[:7] == "unsafe." || name[:7] == "unsigne") {
		return "an `" + name + "`" // "un" as in "under", not as in "unit"
	}
	if len(name) > 5 && name[:5] == "once " {
		return "a `" + name + "`" // read as "wonce"
	}
	switch name[0] {
	case 'a', 'e', 'i', 'o', 'A', 'E', 'I', 'O':
		return "an `" + name + "`"
	case 'F', 'H', 'L', 'M', 'N', 'R', 'S', 'X':
		// A name of one capital letter is read as the letter: "an `R`", "an `S?`".
		if len(name) == 1 || !(name[1] == '_' || name[1] >= '0' && name[1] <= '9' || name[1] >= 'a' && name[1] <= 'z' || name[1] >= 'A' && name[1] <= 'Z' || name[1] >= 0x80) {
			return "an `" + name + "`"
		}
	}
	return "a `" + name + "`"
}

// WhyMoves says why a type is a move type, as a clause: "a slice is a move type", "a
// `Box` holds a slice, which makes it a move type".
func (T Table) WhyMoves(t Type) string {
	if p := T.StandInFor(t); p != Invalid {
		// What stands in for a type parameter is moved for the parameter's reason.
		t = p
	}
	part, direct := T.owns(t, map[Type]bool{})
	switch {
	case part == "":
		return "`" + T.String(t) + "` is a move type"
	case T.Kind(t) == KindParam:
		why := "its constraint does not say `copyable`"
		if c := T.ParamConstraint(t); c != Invalid && T.NumTerms(c) > 0 {
			why = "its constraint lists a move type"
		}
		return "`" + T.String(t) + "` stands for any type its constraint admits, and " + why + ", so " + article(T.String(t)) + " is moved"
	case direct && T.IsDynamic(t):
		return "an interface value owns what it holds, so `" + T.String(t) + "` is a move type"
	case direct && T.Kind(t) == KindNamed:
		return article(T.String(t)) + " is " + part + ", and " + part + " is a move type"
	case direct:
		return part + " is a move type"
	}
	return article(T.String(t)) + " holds " + part + ", which makes it a move type"
}

// owns names what makes a type a move type: "a slice", "an owning pointer". The second
// result says whether the type is that itself, or holds one.
func (T Table) owns(t Type, seen map[Type]bool) (string, bool) {
	if t == Invalid || seen[t] || T.IsCopy(t) {
		return "", false
	}
	seen[t] = true
	if T.StandInFor(t) != Invalid {
		// What stands in for a type parameter is named as the parameter is.
		return "a value of a type parameter that may stand for a move type", true
	}
	if T.HasCleanup(t) {
		return "a type with a cleanup method", true
	}
	inside := func(u Type) string {
		part, _ := T.owns(u, seen)
		return part
	}
	switch T.Under(t) {
	case KindParam:
		return "a value of a type parameter that may stand for a move type", true
	case KindSlice:
		return "a slice", true
	case KindMap:
		return "a map", true
	case KindPointer:
		return "an owning pointer", true
	case KindFunc:
		return "a function value", true
	case KindNoCopy:
		if T.IsNoShare(t) {
			return "the marker `unsafe.NoShare`", false
		}
		return "a `nocopy` field", false
	case KindInterface:
		if T.IsDynamic(t) {
			return "an interface value", true
		}
		for i := 0; i < T.NumMembers(t); i++ {
			if part := inside(T.Member(t, i)); part != "" {
				return part, false
			}
		}
	case KindArray, KindOptional:
		return inside(T.Elem(t)), false
	case KindResult:
		if part := inside(T.Value(t)); part != "" {
			return part, false
		}
		return inside(T.Err(t)), false
	case KindStruct:
		if T.IsCell(t) {
			return "a cell", true
		}
		for i := 0; i < T.NumFields(t); i++ {
			if part := inside(T.Field(t, i).Type); part != "" {
				return part, false
			}
		}
	}
	if T.Kind(t) == KindTuple {
		for i := 0; i < T.Count(t); i++ {
			if part := inside(T.At(t, i)); part != "" {
				return part, false
			}
		}
	}
	return "", false
}

// Cloneable reports whether `clone` accepts a value of a type: everything but a type
// with a cleanup method or a `nocopy` field, a cell, a function value, an interface
// value, and a move type that holds a raw pointer.
func (T Table) Cloneable(t Type) bool {
	if t != Invalid && T.types[t].kind == KindParam && T.grants(t, ConsCloneable|ConsCopyable) {
		// What the constraint says holds whatever the types of the set are built as.
		return true
	}
	if t != Invalid && T.Under(t) == KindParam {
		u := T.Underlying(t)
		return T.grants(u, ConsCloneable|ConsCopyable) || T.every(u, propCloneable)
	}
	if !T.clones(t, map[Type]bool{}) {
		return false
	}
	// A raw pointer is copied as the number it is. In a copy type that is what the
	// author declared; in a move type the pointer nearly always points into what the
	// value owns, and the copy would point into the storage of the first value.
	return T.IsCopy(t) || !T.HoldsRaw(t)
}

// Clones reports whether `cloneable` admits a type: one that `clone` accepts and that
// holds no raw pointer. A raw pointer by itself is a copy type, which `clone` copies as
// an assignment does; inside a slice or a map it would be copied as the number it is,
// so a type parameter that a slice of it is to be cloned for stands for none.
func (T Table) Clones(t Type) bool {
	return T.Cloneable(t) && !T.HoldsRaw(t)
}

// OfOneGoroutine reports whether one goroutine at a time may reach a value of a type: the marker
// `unsafe.NoShare` lies in it, or behind it in what a slice, a map or a pointer leads to, a raw one
// too. What a cell holds does not count, since whoever wrote the cell answers for who comes to it: a
// lock lets one goroutine at a time come to what its cell holds. Nor does what a channel carries, which
// one goroutine takes out of it. For a type parameter the constraint says whether it may stand for such a type.
func (T Table) OfOneGoroutine(t Type) bool {
	return T.ofOneGoroutine(t, map[Type]bool{})
}

func (T Table) ofOneGoroutine(t Type, seen map[Type]bool) bool {
	if t == Invalid || seen[t] {
		return false
	}
	seen[t] = true
	if T.IsNoShare(t) {
		return true
	}
	switch T.Under(t) {
	case KindParam:
		return T.grants(T.Underlying(t), ConsUnshared|ConsReturnable)
	case KindMap:
		return T.ofOneGoroutine(T.Key(T.Underlying(t)), seen) || T.ofOneGoroutine(T.Elem(T.Underlying(t)), seen)
	case KindArray, KindOptional, KindSlice, KindPointer, KindShared, KindRaw:
		return T.ofOneGoroutine(T.Elem(T.Underlying(t)), seen)
	case KindInterface:
		for i := 0; i < T.NumMembers(t); i++ {
			if T.ofOneGoroutine(T.Member(t, i), seen) {
				return true
			}
		}
	case KindResult:
		return T.ofOneGoroutine(T.Value(t), seen) || T.ofOneGoroutine(T.Err(t), seen)
	case KindStruct:
		if T.IsCell(t) && !T.IsRoom(t) {
			return false
		}
		for i := 0; i < T.NumFields(t); i++ {
			if T.ofOneGoroutine(T.Field(t, i).Type, seen) {
				return true
			}
		}
	}
	if T.Kind(t) == KindTuple {
		for i := 0; i < T.Count(t); i++ {
			if T.ofOneGoroutine(T.At(t, i), seen) {
				return true
			}
		}
	}
	return false
}

// HoldsRaw reports whether a value of a type holds a raw pointer anywhere: in a field,
// an element, a member, or in what it owns through a slice, a map or a pointer. What a
// shared value leads to does not count: it is never copied with the value.
func (T Table) HoldsRaw(t Type) bool {
	return T.holdsRaw(t, map[Type]bool{})
}

// holdsRaw is HoldsRaw for one type; seen holds the types that are being looked into.
func (T Table) holdsRaw(t Type, seen map[Type]bool) bool {
	if t == Invalid || seen[t] {
		return false
	}
	seen[t] = true
	if T.types[t].kind == KindParam && T.grants(t, ConsCloneable) {
		// `cloneable` admits no type that holds a raw pointer.
		return false
	}
	switch T.Under(t) {
	case KindRaw:
		return true
	case KindParam:
		// A copy type may be a raw pointer, or hold one.
		return T.some(T.Underlying(t), propHoldsRaw)
	case KindInterface:
		for i := 0; i < T.NumMembers(t); i++ {
			if T.holdsRaw(T.Member(t, i), seen) {
				return true
			}
		}
	case KindArray, KindOptional, KindSlice, KindPointer:
		return T.holdsRaw(T.Elem(t), seen)
	case KindMap:
		return T.holdsRaw(T.Key(t), seen) || T.holdsRaw(T.Elem(t), seen)
	case KindResult:
		return T.holdsRaw(T.Value(t), seen) || T.holdsRaw(T.Err(t), seen)
	case KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			if T.holdsRaw(T.Field(t, i).Type, seen) {
				return true
			}
		}
	}
	if T.Kind(t) == KindTuple {
		for i := 0; i < T.Count(t); i++ {
			if T.holdsRaw(T.At(t, i), seen) {
				return true
			}
		}
	}
	return false
}

// clones is Cloneable for one type; seen holds the types that are being looked into,
// since a type may hold itself behind a slice, a map or a pointer.
func (T Table) clones(t Type, seen map[Type]bool) bool {
	if t == Invalid || seen[t] {
		return true
	}
	seen[t] = true
	if T.types[t].kind == KindParam && T.grants(t, ConsCloneable|ConsCopyable) {
		return true
	}
	if T.HasCleanup(t) {
		return false
	}
	switch T.Under(t) {
	case KindFunc, KindNoCopy:
		return false
	case KindParam:
		return T.Cloneable(T.Underlying(t))
	case KindInterface:
		if T.IsDynamic(t) {
			return false
		}
		for i := 0; i < T.NumMembers(t); i++ {
			if !T.clones(T.Member(t, i), seen) {
				return false
			}
		}
	case KindSlice:
		// The new slice has storage of its own. The views in it are copied as in an
		// assignment, and borrow what they borrowed.
		return T.HoldsBorrow(T.Elem(t)) && T.IsCopy(T.Elem(t)) || T.clones(T.Elem(t), seen)
	case KindArray, KindOptional, KindPointer:
		return T.clones(T.Elem(t), seen)
	case KindMap:
		return T.clones(T.Key(t), seen) && T.clones(T.Elem(t), seen)
	case KindResult:
		return T.clones(T.Value(t), seen) && T.clones(T.Err(t), seen)
	case KindStruct:
		if T.IsCell(t) {
			// A clone would read what the cell holds while another may write it.
			return false
		}
		if T.IsView(t) {
			return false // its author says what an owner of the same data is
		}
		for i := 0; i < T.NumFields(t); i++ {
			if !T.clones(T.Field(t, i).Type, seen) {
				return false
			}
		}
	}
	if T.Kind(t) == KindTuple {
		for i := 0; i < T.Count(t); i++ {
			if !T.clones(T.At(t, i), seen) {
				return false
			}
		}
	}
	return true
}

// WayToCell returns how a cell can be reached from a value of x, one step after another as
// a message says them, and what stands at the end: the cell, or a value of a type that does
// not say what it holds, behind which there may be one. HoldsCell asks about the bytes of
// the value alone; this asks about everything that is owned from there as well.
//
// What a cell guards changes through a borrow for reading. So a function that was lent a
// value alone may have reached what is behind a cell in it without the cell, and what it
// returns may lie there. It never lies behind a raw pointer: no function lends its caller
// storage that is found through one, so a raw pointer is no step of the way. Neither is a
// shared value: what it leads to is never lent for writing, so no function has that alone,
// and a cell that lies there is only reached as every other owner reaches it.
//
// # Returns
//
// The steps, which may be none, and the end of the way, which is empty where no cell can be
// reached.
func (t Table) WayToCell(x Type) ([]string, string) {
	seen := map[Type]bool{}
	return t.wayToCell(x, seen)
}

func (t Table) wayToCell(x Type, seen map[Type]bool) ([]string, string) {
	none := []string{}
	if x == Invalid || seen[x] {
		return none, ""
	}
	seen[x] = true
	u := t.Underlying(x)
	n := t.types[u]
	// into looks behind one more step.
	into := func(step string, part Type) ([]string, string) {
		steps, end := t.wayToCell(part, seen)
		if end == "" || step == "" {
			return steps, end
		}
		way := []string{step}
		way = append(way, steps...)
		return way, end
	}
	switch n.kind {
	case KindParam:
		if !t.grants(u, ConsCopyable) && t.some(u, propReachesCell) {
			return none, "a value of the type parameter `" + t.String(x) + "`, which may stand for a type that holds a cell"
		}
	case KindFunc:
		return none, "a function value, which may hold anything"
	case KindPointer:
		return into("what the pointer owns", n.elem)
	case KindArray, KindSlice:
		return into("an element", n.elem)
	case KindOptional:
		return into("", n.elem)
	case KindMap:
		if steps, end := into("a key", n.key); end != "" {
			return steps, end
		}
		return into("an entry", n.elem)
	case KindResult:
		if steps, end := into("", n.elem); end != "" {
			return steps, end
		}
		return into("the error", n.key)
	case KindInterface:
		if n.count == 0 {
			return none, "a value of the interface type `" + t.String(x) + "`, which may hold anything"
		}
		for i := 0; i < int(n.count); i++ {
			if steps, end := into("", t.elems[int(n.first)+i]); end != "" {
				return steps, end
			}
		}
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if steps, end := into("", t.elems[int(n.first)+i]); end != "" {
				return steps, end
			}
		}
	case KindStruct:
		if n.cell {
			return none, "`" + t.String(x) + "`, a cell"
		}
		for i := 0; i < int(n.count); i++ {
			field := t.fields[int(n.first)+i]
			if steps, end := into("the field `"+field.Name+"`", field.Type); end != "" {
				return steps, end
			}
		}
	}
	return none, ""
}

// ReachesCell reports whether there is such a way.
func (t Table) ReachesCell(x Type) bool {
	_, end := t.WayToCell(x)
	return end != ""
}

// EndsQuietly reports whether the end of a value of type x, wherever that value is, runs no
// cleanup method of the program: neither one of its own nor one of anything that it leads to. It
// asks further than HoldsCleanup, which stops at what a value keeps elsewhere. What a function
// value or an interface value holds is not known, and counts as something that may have one.
func (t Table) EndsQuietly(x Type) bool {
	seen := map[Type]bool{}
	held := []Type{x}
	for next := 0; next < len(held); next++ {
		at := held[next]
		if at == Invalid || seen[at] {
			continue
		}
		seen[at] = true
		if t.HasCleanup(at) {
			return false
		}
		u := t.Stored(at)
		if t.HasCleanup(u) {
			return false
		}
		switch t.Kind(u) {
		case KindFunc, KindParam:
			return false
		case KindInterface:
			if t.IsDynamic(u) {
				return false
			}
			for i := 0; i < t.NumMembers(u); i++ {
				held = append(held, t.Member(u, i))
			}
		case KindChan, KindPointer, KindShared, KindSlice, KindArray, KindOptional:
			held = append(held, t.Elem(u))
		case KindMap:
			held = append(held, t.Key(u), t.Elem(u))
		case KindResult:
			held = append(held, t.Value(u), t.Err(u))
		case KindTuple:
			for i := 0; i < t.Count(u); i++ {
				held = append(held, t.At(u, i))
			}
		case KindStruct:
			for i := 0; i < t.NumFields(u); i++ {
				held = append(held, t.Field(u, i).Type)
			}
		}
	}
	return true
}

// MayOwnChan reports whether a value of type x may own a handle of a channel that carries
// values of type elem. What a function value or an interface value holds is not known.
func (t Table) MayOwnChan(x Type, elem Type) bool {
	seen := map[Type]bool{}
	held := []Type{x}
	for next := 0; next < len(held); next++ {
		at := held[next]
		if at == Invalid || seen[at] {
			continue
		}
		seen[at] = true
		u := t.Stored(at)
		switch t.Kind(u) {
		case KindChan:
			if t.Elem(u) == elem {
				return true
			}
			held = append(held, t.Elem(u))
		case KindFunc, KindParam:
			return true
		case KindInterface:
			if t.IsDynamic(u) {
				return true
			}
			for i := 0; i < t.NumMembers(u); i++ {
				held = append(held, t.Member(u, i))
			}
		case KindPointer, KindShared, KindSlice, KindArray, KindOptional:
			held = append(held, t.Elem(u))
		case KindMap:
			held = append(held, t.Key(u), t.Elem(u))
		case KindResult:
			held = append(held, t.Value(u), t.Err(u))
		case KindTuple:
			for i := 0; i < t.Count(u); i++ {
				held = append(held, t.At(u, i))
			}
		case KindStruct:
			for i := 0; i < t.NumFields(u); i++ {
				held = append(held, t.Field(u, i).Type)
			}
		}
	}
	return false
}
