package mir

import "github.com/comeback-lang/comeback/internal/types"

// Addressed has the types of the places whose addresses a program can look at: it takes the address with
// `unsafe.Addr`, or cb does so for it, as for the comparison of two shared values. A value that is lent may
// lie at another address than the program expects only where none of these can be a part of it.
type Addressed struct {
	places []types.Type // of what is lent to a function, or of a part of that
	elems  []types.Type // of what is found through a slice, which may be a window of an array
}

// What the place that is borrowed, or whose address is taken, may lie in.
const (
	inLent uint8 = 1 << iota // in a value that is lent to the function
	inElem                   // in an element that is found through a slice
)

// FindAddressed looks through the functions of a program. What lies on the heap, in a package variable or
// in a variable of the function itself has one address, and is left out.
func FindAddressed(p Program) Addressed {
	a := Addressed{places: []types.Type{}, elems: []types.Type{}}
	for _, f := range p.Funcs {
		looks := false
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				looks = looks || s.Kind == StmtAssign && (s.Rv == RvAddr || s.Rv == RvData)
			}
		}
		if !looks {
			continue
		}
		from := standFor(p, f)
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				switch {
				case s.Kind == StmtAssign && s.Rv == RvAddr:
					in, t := liesIn(p, f, from, s.Base)
					if in&inLent != 0 {
						a.places = with(a.places, t)
					}
					if in&inElem != 0 {
						a.elems = with(a.elems, t)
					}
				case s.Kind == StmtAssign && s.Rv == RvData:
					if u := p.Types.Underlying(s.A.Type); p.Types.Kind(u) == types.KindSlice {
						a.elems = with(a.elems, p.Types.Elem(u))
					}
				}
			}
		}
	}
	return a
}

// standFor returns for each local of a function what the place that it stands for may lie in. A borrow that
// is no parameter lies where the place lies that it is made of, and one that a call returned anywhere.
func standFor(p Program, f Func) []uint8 {
	from := make([]uint8, len(f.Locals))
	for _, param := range f.Params {
		from[param] = inLent
	}
	for _, b := range f.Blocks {
		for _, dest := range b.Term.Dests {
			if !dest.Global && f.Locals[dest.Root].Ref {
				from[dest.Root] = inLent | inElem
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind != StmtBorrow && s.Kind != StmtAssign || s.Dest.Global || !f.Locals[s.Dest.Root].Ref || len(s.Dest.Proj) > 0 {
					continue
				}
				in := inLent | inElem
				switch {
				case s.Kind == StmtBorrow:
					in, _ = liesIn(p, f, from, s.Base)
				case s.Rv == RvPointee:
					in = 0 // the address was looked at where the raw pointer was made
				}
				if from[s.Dest.Root]|in != from[s.Dest.Root] {
					from[s.Dest.Root], changed = from[s.Dest.Root]|in, true
				}
			}
		}
	}
	return from
}

// liesIn returns what a place may lie in, and the type by which that is known: its own, or that of an
// interface value whose value it is.
func liesIn(p Program, f Func, from []uint8, place Place) (uint8, types.Type) {
	way := []types.Type{RootType(p, f, place)} // the type before each step, and behind the last
	for i, step := range place.Proj {
		way = append(way, Step(p.Types, way[i], step))
	}
	t := way[len(way)-1]
	for _, outer := range way {
		if p.Types.IsCell(outer) {
			return 0, t // no value that holds a cell is ever copied while it is lent
		}
	}
	for i := len(place.Proj) - 1; i >= 0; i-- {
		switch place.Proj[i].Kind {
		case ProjDeref, ProjShared:
			return 0, t
		case ProjLent:
			return inLent | inElem, t
		case ProjConcrete:
			t = way[i]
		case ProjIndex:
			switch p.Types.Under(way[i]) {
			case types.KindArray:
			case types.KindSlice:
				return inElem, t
			default:
				return 0, t
			}
		}
	}
	if place.Global {
		return 0, t
	}
	return from[place.Root], t
}

// with adds a type to a list that has each once.
func with(list []types.Type, t types.Type) []types.Type {
	for _, other := range list {
		if other == t {
			return list
		}
	}
	list = append(list, t)
	return list
}

// In reports whether the program may look at the address of a value of a type, or of a part that lies in it.
func (a Addressed) In(T types.Table, t types.Type) bool {
	return len(a.places)+len(a.elems) > 0 && a.in(T, t, false, map[types.Type]bool{})
}

// in is In for one part. array is set within an array, whose elements are found through a slice too, and
// seen has the types that were looked into, those within an array from there on.
func (a Addressed) in(T types.Table, t types.Type, array bool, seen map[types.Type]bool) bool {
	if t == types.Invalid || seen[t] {
		return false
	}
	seen[t] = true
	if isOne(T, a.places, t) || array && isOne(T, a.elems, t) {
		return true
	}
	u := T.Underlying(t)
	switch T.Kind(u) {
	case types.KindArray:
		if !array {
			seen = map[types.Type]bool{}
		}
		return a.in(T, T.Elem(u), true, seen)
	case types.KindOptional:
		return a.in(T, T.Elem(u), array, seen)
	case types.KindResult:
		return a.in(T, T.Value(u), array, seen) || a.in(T, T.Err(u), array, seen)
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			if a.in(T, T.Member(u, i), array, seen) {
				return true
			}
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			if a.in(T, T.At(u, i), array, seen) {
				return true
			}
		}
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			f := T.Field(u, i)
			if borrows := f.By != types.Invalid && T.Lent(f); !borrows && a.in(T, f.Type, array, seen) {
				return true
			}
		}
	}
	return false
}

// isOne reports whether a type is one of a list, also under another name: a value is lent under each name
// that its type has.
func isOne(T types.Table, list []types.Type, t types.Type) bool {
	for _, other := range list {
		if T.Relabels(t, other) || T.Relabels(other, t) {
			return true
		}
	}
	return false
}
