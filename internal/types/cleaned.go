package types

// Cleaned adds to found the types with a cleanup method that a value of the type x
// holds, itself included: the methods that run when such a value dies. What an
// interface value holds is not known from its type; the declaration that stored it
// names the type it stored. A raw pointer holds nothing, and what a room holds is never
// freed by itself; a type declared over either may have a cleanup method of its own. With
// inCells unset what a cell holds is left out.
func (t Table) Cleaned(x Type, inCells bool, seen map[Type]bool, found []Type) []Type {
	if x == Invalid || seen[x] {
		return found
	}
	seen[x] = true
	if t.HasCleanup(x) {
		found = append(found, x)
	}
	if t.IsRaw(x) || t.IsRoom(x) || !inCells && t.IsCell(x) {
		return found
	}
	u := t.Underlying(x)
	switch t.Kind(u) {
	case KindSlice, KindArray, KindOptional, KindPointer, KindShared, KindChan:
		found = t.Cleaned(t.Elem(u), inCells, seen, found)
	case KindMap:
		found = t.Cleaned(t.Key(u), inCells, seen, found)
		found = t.Cleaned(t.Elem(u), inCells, seen, found)
	case KindResult:
		found = t.Cleaned(t.Elem(u), inCells, seen, found)
		found = t.Cleaned(t.Err(u), inCells, seen, found)
	case KindStruct:
		for i := 0; i < t.NumFields(u); i++ {
			found = t.Cleaned(t.Field(u, i).Type, inCells, seen, found)
		}
	case KindTuple:
		for i := 0; i < t.Count(u); i++ {
			found = t.Cleaned(t.At(u, i), inCells, seen, found)
		}
	case KindInterface:
		for i := 0; i < t.NumMembers(u); i++ {
			found = t.Cleaned(t.Member(u, i), inCells, seen, found)
		}
	}
	return found
}
