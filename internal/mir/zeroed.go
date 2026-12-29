package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// Lowering builds a value of several parts in two steps: it makes the whole at zero and
// then stores each part that the program gave. A literal of a struct or of an array is
// built that way, and so are a cell, the elements of a slice that a literal or a call
// with several arguments makes, the elements that `append` adds, and the entry of a map
// that an assignment makes. A package variable is zero from the start of the program
// until its declaration has run.
//
// For a part whose type has a zero value, the zero that stands there until the part is
// stored is a value like any other. A pointer, an interface value, a function, a result,
// a closed enum with no member 0 and a type with a cleanup method have none: the zero
// bytes are no value of the type, and a program that read them would follow a pointer
// that points nowhere, call through a table that is not there, or hold a member that
// its enum does not have. The checker refuses every program that leaves such a part
// out. This part of the verifier, which knows nothing of the checker's rules, follows
// each such part from the zero to its first value, along the control flow graph, in
// every program cb compiles:
//
//   - a zero value of a type that has none is written in one place only, where a whole
//     local is made of a struct or an array that is then filled;
//   - between the zero and the first value of every such part, the local is not read,
//     lent, moved or written into below a part that is still missing;
//   - the first value of such a part is stored as a first value: nothing is freed
//     there, since nothing is there;
//   - the local may end, and may be freed on a way out of the function, as a whole or
//     part by part, while parts are missing, since the zero of a pointer, an interface
//     value, a function, a result or a member frees nothing; not so while a missing part
//     is of a type whose zero would be handed to a cleanup method, which must only ever
//     see a value the program made;
//   - a slice of elements with no zero value is made with a length that is written in
//     the program text, and each element is stored before the slice is used;
//   - the elements that a slice grows by are stored by the statements that follow, with
//     nothing between, each at the old length plus its place among them;
//   - the entry of a map whose values have no zero value is stored by the statement
//     that follows the one that made it;
//   - a package variable of a type with no zero value is given its value by the
//     functions that run before main, on every way through them, and is not read in
//     them before.
//
// It is a net, not a proof. It follows whole locals and their parts one step deep, which
// is all that lowering writes; it does not follow a value through a pointer or into a
// call; and of a package variable it sees only the functions that run before main, not
// what they call. A value that only `unsafe` code could make is outside it, as it is
// outside every rule of the language.

// gap is a run of parts of one local that were made at zero and have no value yet: the
// parts from lo up to hi, hi not among them. A part is the field of a struct, the index
// of an element, or wholePart for the whole: a package variable before its declaration
// has run.
type gap struct {
	local int32
	lo    int64
	hi    int64
}

// wholePart is the part of a gap that is the whole.
const wholePart = int64(-1)

// zeroed is what is still missing at one point of a function: its gaps in order, by
// local and then by part, where no two gaps of one local touch. A literal is filled
// from its first part to its last, so what is missing of it is one gap however long it
// is.
type zeroed []gap

// has reports whether a part of a local is missing.
func (z zeroed) has(local int32, part int64) bool {
	for _, g := range z {
		if g.local == local && g.lo <= part && part < g.hi {
			return true
		}
	}
	return false
}

// of reports whether a part of a local is missing.
func (z zeroed) of(local int32) bool {
	for _, g := range z {
		if g.local == local {
			return true
		}
	}
	return false
}

// with returns z and the parts of a local from lo up to hi.
func (z zeroed) with(local int32, lo int64, hi int64) zeroed {
	out := zeroed{}
	if lo >= hi {
		out = append(out, z...)
		return out
	}
	placed := false
	for _, g := range z {
		switch {
		case placed || g.local < local || (g.local == local && g.hi < lo):
			out = append(out, g)
		case g.local > local || g.lo > hi:
			out = append(out, gap{local: local, lo: lo, hi: hi})
			out = append(out, g)
			placed = true
		default:
			// The two touch or overlap: they are one gap.
			if g.lo < lo {
				lo = g.lo
			}
			if g.hi > hi {
				hi = g.hi
			}
		}
	}
	if !placed {
		out = append(out, gap{local: local, lo: lo, hi: hi})
	}
	return out
}

// without returns z less one part of a local.
func (z zeroed) without(local int32, part int64) zeroed {
	out := zeroed{}
	for _, g := range z {
		if g.local != local || part < g.lo || part >= g.hi {
			out = append(out, g)
			continue
		}
		if g.lo < part {
			out = append(out, gap{local: local, lo: g.lo, hi: part})
		}
		if part+1 < g.hi {
			out = append(out, gap{local: local, lo: part + 1, hi: g.hi})
		}
	}
	return out
}

// forgetting returns z less every part of a local.
func (z zeroed) forgetting(local int32) zeroed {
	out := zeroed{}
	for _, g := range z {
		if g.local != local {
			out = append(out, g)
		}
	}
	return out
}

func (z zeroed) clone() zeroed {
	out := zeroed{}
	out = append(out, z...)
	return out
}

// covers reports whether every part that is missing in o is missing in z.
func (z zeroed) covers(o zeroed) bool {
	for _, want := range o {
		found := false
		for _, g := range z {
			if g.local == want.local && g.lo <= want.lo && want.hi <= g.hi {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// joined returns what is missing in z or in o.
func (z zeroed) joined(o zeroed) zeroed {
	out := z
	for _, g := range o {
		out = out.with(g.local, g.lo, g.hi)
	}
	return out
}

// missing names the parts of a local that have no value yet, for a message.
func (v *verifier) missing(z zeroed, local int32) string {
	kind := v.kind(v.f.Locals[local].Type)
	out := ""
	named, total := 0, int64(0)
	for _, g := range z {
		if g.local != local {
			continue
		}
		total += g.hi - g.lo
		for part := g.lo; part < g.hi && named < 3; part++ {
			if named > 0 {
				out += ", "
			}
			switch {
			case part == wholePart:
				out += "itself"
			case kind == types.KindStruct:
				out += "field " + strconv.FormatInt(part, 10)
			default:
				out += "element " + strconv.FormatInt(part, 10)
			}
			named++
		}
	}
	if total > int64(named) {
		out += " and " + strconv.FormatInt(total-int64(named), 10) + " more"
	}
	return out
}

// cleans reports whether a part of a local that is missing is of a type whose zero
// would be handed to a cleanup method if the local were freed.
func (v *verifier) cleans(z zeroed, local int32) bool {
	T := v.p.Types
	t := v.f.Locals[local].Type
	u := T.Underlying(t)
	for _, g := range z {
		if g.local != local {
			continue
		}
		switch T.Kind(u) {
		case types.KindStruct:
			for part := g.lo; part < g.hi && part < int64(T.NumFields(u)); part++ {
				if part >= 0 && T.ZeroCleans(T.Field(u, int(part)).Type) {
					return true
				}
			}
		case types.KindArray, types.KindSlice:
			if T.ZeroCleans(T.Elem(u)) {
				return true
			}
		default:
			if T.ZeroCleans(t) {
				return true
			}
		}
	}
	return false
}

// partOf returns the part of a local that the first step of a place reaches: the field of
// a struct, or an element at an index that is written in the program text.
func partOf(step Proj) (int64, bool) {
	if step.Kind == ProjIndex && step.Local < 0 {
		return step.Const, true
	}
	return int64(step.Field), step.Kind == ProjField
}

// partsWithoutZero returns the parts of a struct or an array, one step deep, whose type
// has no zero value, as gaps of no local: the fields by their position, the elements by
// their index. ok is false for a type that is neither.
func (v *verifier) partsWithoutZero(t types.Type) ([]gap, bool) {
	T := v.p.Types
	parts := []gap{}
	u := T.Underlying(t)
	switch T.Kind(u) {
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			if !T.HasZero(T.Field(u, i).Type) {
				parts = append(parts, gap{lo: int64(i), hi: int64(i) + 1})
			}
		}
		return parts, true
	case types.KindArray:
		if !T.HasZero(T.Elem(u)) && T.Len(u) > 0 {
			parts = append(parts, gap{lo: 0, hi: T.Len(u)})
		}
		return parts, true
	}
	return parts, false
}

// successors returns the blocks that control may continue at after a terminator when
// nothing panics.
func (t Term) successors() []int32 {
	next := []int32{}
	switch t.Kind {
	case TermGoto, TermCall, TermCallMethod, TermCallValue, TermCompare, TermAssert:
		next = append(next, t.Then)
	case TermBranch, TermIs, TermFind:
		next = append(next, t.Then, t.Else)
	case TermSwitch:
		next = append(next, t.Targets...)
	}
	return next
}

// Successors is successors, for the passes that follow a function before the verifier does.
func Successors(t Term) []int32 { return t.successors() }

// ReadBy returns the places that a statement reads, lends, or changes where they are. What it only writes is Dest.
func ReadBy(s Stmt) []Place {
	places := []Place{}
	if s.usesBase() {
		places = append(places, s.Base)
	}
	for _, o := range []Operand{s.A, s.B} {
		if o.Reads() {
			places = append(places, o.Place)
		}
	}
	for _, o := range s.Args {
		if o.Reads() {
			places = append(places, o.Place)
		}
	}
	return places
}

// ReadByTerm is ReadBy for a terminator, which writes Dests.
func ReadByTerm(t Term) []Place {
	places := []Place{}
	for _, o := range []Operand{t.A, t.X, t.Y} {
		if o.Reads() {
			places = append(places, o.Place)
		}
	}
	for _, arg := range t.Args {
		if arg.Value.Reads() {
			places = append(places, arg.Value.Place)
		}
	}
	return places
}

// usesBase reports whether a statement reads, lends or changes its place Base.
func (s Stmt) usesBase() bool {
	switch s.Kind {
	case StmtDelete, StmtClear, StmtBorrow, StmtDrop, StmtSwap:
		return true
	case StmtAssign:
		return s.UsesBase()
	}
	return false
}

// zeroedIn follows the parts that have no zero value through one function. start is
// what is missing where the function begins: nothing, or the package variables that
// the functions which ran before have not given a value. It returns what is missing
// where the function returns, on any way through it.
func (v *verifier) zeroedIn(start zeroed, globals zeroed) zeroed {
	f := v.f
	in := make([]zeroed, len(f.Blocks))
	seen := make([]bool, len(f.Blocks))
	in[0], seen[0] = start.clone(), true
	// The package variables are followed beside the locals, in a state of their own:
	// one that is missing on any way is missing.
	gin := make([]zeroed, len(f.Blocks))
	gin[0] = globals.clone()
	left := zeroed{}
	for changed := true; changed; {
		changed = false
		for i, b := range f.Blocks {
			if !seen[i] {
				continue
			}
			// What a panic of the terminator leaves is apart: its results are not
			// stored.
			out, gout, thrown, gthrown := v.zeroedBlock(i, b, in[i], gin[i], false)
			if b.Term.Kind == TermReturn {
				left = left.joined(gout)
			}
			next := b.Term.successors()
			states, gstates := []zeroed{}, []zeroed{}
			for range next {
				states = append(states, out)
				gstates = append(gstates, gout)
			}
			if b.Term.Unwind != 0 {
				next = append(next, b.Term.Unwind)
				states = append(states, thrown)
				gstates = append(gstates, gthrown)
			}
			for k, s := range next {
				if int(s) < 0 || int(s) >= len(f.Blocks) {
					continue
				}
				if !seen[s] {
					seen[s], in[s], gin[s] = true, zeroed{}, zeroed{}
					changed = true
				}
				if !in[s].covers(states[k]) {
					in[s] = in[s].joined(states[k])
					changed = true
				}
				if !gin[s].covers(gstates[k]) {
					gin[s] = gin[s].joined(gstates[k])
					changed = true
				}
			}
		}
	}
	for i, b := range f.Blocks {
		if seen[i] {
			v.zeroedBlock(i, b, in[i], gin[i], true)
		}
	}
	return left
}

// zeroedBlock carries what is missing through one block, and with report set says what
// the block does with a part that has no value. z and g are what is missing where the
// block begins, of the locals and of the package variables; neither is changed. It
// returns what is missing where the block ends, and then what is missing when its
// terminator panics.
func (v *verifier) zeroedBlock(index int, b Block, z zeroed, g zeroed, report bool) (zeroed, zeroed, zeroed, zeroed) {
	T := v.p.Types
	f := v.f
	fail := func(text string) {
		if report {
			v.fail(text)
		}
	}
	local := func(root int32) string {
		return "_" + strconv.Itoa(int(root))
	}
	// read reports a place that is read, lent or moved while a part of its local, or
	// the package variable it is in, has no value.
	read := func(place Place, how string) {
		if place.Global {
			if g.has(place.Root, wholePart) {
				fail("the package variable " + v.p.Globals[place.Root].Name + " " + how + " before it is given its value, and " + v.name(v.p.Globals[place.Root].Type) + " has no zero value")
			}
			return
		}
		if z.of(place.Root) {
			fail(local(place.Root) + " " + how + " while " + v.missing(z, place.Root) + " of it has no value: it was made at zero, and the type of that part has no zero value")
		}
	}
	operand := func(o Operand, how string) {
		if o.Reads() {
			read(o.Place, how)
		}
		if o.Kind == OperandZero && !T.HasZero(o.Type) {
			fail("the zero value of " + v.name(o.Type) + ", which has none, is used as a value")
		}
	}
	// freed carries the whole of a local that is freed, or that a value is stored over:
	// what is missing of it is forgotten, unless a cleanup method would be handed it.
	freed := func(root int32, how string) {
		if !z.of(root) {
			return
		}
		if v.cleans(z, root) {
			fail(local(root) + " " + how + " while " + v.missing(z, root) + " of it has no value: a cleanup method would be called for a value that nothing made")
		}
		z = z.forgetting(root)
	}
	// written carries a store into a place: the first value of a part, or a value in
	// place of the whole. first says that the store is one of a first value, which
	// frees nothing.
	written := func(dest Place, first bool) {
		if dest.Global {
			switch {
			case len(dest.Proj) != 0:
				read(dest, "is written into")
			case g.has(dest.Root, wholePart):
				if !first {
					fail("the package variable " + v.p.Globals[dest.Root].Name + " is given its value by a store that frees what was there, and nothing was")
				}
				g = g.without(dest.Root, wholePart)
			}
			return
		}
		if !z.of(dest.Root) {
			return
		}
		if len(dest.Proj) == 0 {
			if first {
				z = z.forgetting(dest.Root)
			} else {
				freed(dest.Root, "is stored over")
			}
			return
		}
		part, known := partOf(dest.Proj[0])
		switch {
		case !known:
			fail(local(dest.Root) + " is written at a part that is known only when the program runs, while " + v.missing(z, dest.Root) + " of it has no value")
		case len(dest.Proj) > 1:
			if z.has(dest.Root, part) {
				fail(local(dest.Root) + " is written inside " + v.missing(z, dest.Root) + ", which has no value yet")
			}
		case z.has(dest.Root, part):
			if !first {
				fail(local(dest.Root) + " is given " + v.missing(zeroed{}.with(dest.Root, part, part+1), dest.Root) + " by a store that frees what was there, and nothing was")
			}
			z = z.without(dest.Root, part)
		}
	}
	for j := 0; j < len(b.Stmts); j++ {
		s := b.Stmts[j]
		v.where = "b" + strconv.Itoa(index) + " statement " + strconv.Itoa(j)
		switch s.Kind {
		case StmtEnd:
			// The storage ends, and nothing is freed by that.
			for _, ended := range s.Locals {
				z = z.forgetting(ended)
			}
			continue
		case StmtDrop:
			switch {
			case s.Base.Global:
				read(s.Base, "is freed")
			case len(s.Base.Proj) == 0:
				// The zero of a part frees nothing, but for a type whose zero would
				// be handed to a cleanup method.
				freed(s.Base.Root, "is freed")
			default:
				// One part is freed, where another was moved out on some way: a part
				// that has its value as any is, and the zero of a missing one, which
				// frees nothing and leaves the part missing. What is inside a missing
				// part is not reached.
				part, known := partOf(s.Base.Proj[0])
				whole := len(s.Base.Proj) == 1 && !v.cleans(zeroed{}.with(s.Base.Root, part, part+1), s.Base.Root)
				if !known || z.has(s.Base.Root, part) && !whole {
					read(s.Base, "is freed in part")
				}
			}
			continue
		}
		// The store of a first value frees nothing; any other store frees what the
		// place held.
		first := s.Fresh && !s.Drops
		// The whole of a struct or an array at zero, which the statements after fill:
		// the one place where a zero that is no value may be written.
		if s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandZero && !T.HasZero(s.A.Type) {
			parts, built := v.partsWithoutZero(s.A.Type)
			switch {
			case !built:
				fail("the zero value of " + v.name(s.A.Type) + ", which has none, is stored")
			case len(parts) == 0:
				// Every part has a zero value: the zero is the value that a literal
				// with no parts makes, and is stored as any value is.
				written(s.Dest, first)
			case s.Dest.Global || len(s.Dest.Proj) != 0 || f.Locals[s.Dest.Root].Ref:
				// A local that stands for another place is no whole local: the parts
				// would be missing in that place, where they are not followed.
				fail("the zero value of " + v.name(s.A.Type) + ", which has parts with no zero value, is stored where its parts cannot be followed")
			default:
				written(s.Dest, first)
				z = z.forgetting(s.Dest.Root)
				for _, part := range parts {
					z = z.with(s.Dest.Root, part.lo, part.hi)
				}
			}
			continue
		}
		operand(s.A, "is read")
		operand(s.B, "is read")
		for _, arg := range s.Args {
			operand(arg, "is read")
		}
		if s.usesBase() {
			read(s.Base, "is used")
		}
		if s.Kind == StmtSwap {
			read(s.Dest, "is exchanged")
			continue
		}
		if s.Kind != StmtAssign {
			continue
		}
		written(s.Dest, first)
		// A local of its own, which is the whole of what it names; and one that may
		// also stand for another place.
		named := !s.Dest.Global && len(s.Dest.Proj) == 0
		whole := named && !f.Locals[s.Dest.Root].Ref
		switch s.Rv {
		case RvMakeSlice:
			elem := T.Elem(T.Underlying(v.typeAt(s.Dest)))
			if T.HasZero(elem) {
				break
			}
			count, fixed := int64(0), s.A.Kind == OperandConst
			if fixed {
				count, _ = constIndex(s.A)
			}
			switch {
			case !fixed:
				fail("a slice of " + v.name(elem) + ", which has no zero value, is made with a length that is known only when the program runs")
			case count > 0 && !whole:
				fail("a slice of " + v.name(elem) + ", which has no zero value, is made where its elements cannot be followed")
			default:
				z = z.with(s.Dest.Root, 0, count)
			}
		case RvMapEntry:
			m := T.Underlying(v.typeAt(s.Base))
			if !s.Flag || T.Kind(m) != types.KindMap || T.HasZero(T.Elem(m)) {
				break
			}
			// The entry is made at zero, and the statement that follows stores its
			// value: nothing may see the map between the two.
			next := j + 1
			for next < len(b.Stmts) && v.flags(b.Stmts[next]) {
				next++
			}
			if named && next < len(b.Stmts) && b.Stmts[next].Kind == StmtAssign && b.Stmts[next].Rv == RvUse && b.Stmts[next].Fresh && !b.Stmts[next].Drops && samePlace(b.Stmts[next].Dest, s.Dest) {
				break
			}
			fail("an entry of a " + v.name(v.typeAt(s.Base)) + " is made, and the statement that follows does not store its value: the values of the map have no zero value")
		case RvGrow:
			elem := T.Elem(T.Underlying(v.typeAt(s.Dest)))
			if T.HasZero(elem) {
				break
			}
			count, fixed := int64(0), s.B.Kind == OperandConst
			if fixed {
				count, _ = constIndex(s.B)
			}
			if !fixed {
				fail("a slice of " + v.name(elem) + ", which has no zero value, grows by a number of elements that is known only when the program runs")
				break
			}
			stored := v.grown(b, j, count)
			if stored < count {
				fail("a slice of " + v.name(elem) + ", which has no zero value, grows by " + strconv.FormatInt(count, 10) + ", and the statements that follow store " + strconv.FormatInt(stored, 10) + " of the new elements, each at the old length plus its place")
			}
		}
	}
	v.where = "b" + strconv.Itoa(index) + " terminator"
	t := b.Term
	operand(t.A, "is read")
	operand(t.X, "is read")
	operand(t.Y, "is read")
	for _, arg := range t.Args {
		operand(arg.Value, "is passed to a call")
	}
	thrown, gthrown := z, g
	switch t.Kind {
	case TermCall, TermCallMethod, TermCallValue, TermCompare, TermFind:
		// What the terminator yields goes to a place that holds nothing before, so
		// nothing is freed there: the drop pass holds lowering to that.
		for _, d := range t.Dests {
			written(d, true)
		}
	case TermReturn:
		for _, r := range f.Results {
			read(LocalPlace(r), "is returned")
		}
	}
	return z, g, thrown, gthrown
}

// grown counts the new elements of a slice that the statements after a grow store, as
// lowering writes them: the statement before the grow reads the length of the slice,
// and each store that follows is one of a first value at that length plus a number
// written in the statement, 0 to count less one, each once. Only the sums that make
// those indices and the changes of drop flags stand between. j is the position of the grow in its block.
func (v *verifier) grown(b Block, j int, count int64) int64 {
	f := v.f
	s := b.Stmts[j]
	// The indices that are known: the local that holds the old length is that length
	// plus 0, and each sum of it and a constant is that length plus the constant.
	plus := map[int32]int64{}
	temp := func(p Place) bool {
		return !p.Global && len(p.Proj) == 0 && f.Locals[p.Root].Kind == LocalTemp && v.kind(f.Locals[p.Root].Type) == types.KindInt
	}
	if j == 0 {
		return 0
	}
	length := b.Stmts[j-1]
	if length.Kind != StmtAssign || length.Rv != RvLen || !length.A.Reads() || !samePlace(length.A.Place, s.Dest) || !temp(length.Dest) {
		return 0
	}
	old := length.Dest.Root
	plus[old] = 0
	stored := map[int64]bool{}
	for k := j + 1; k < len(b.Stmts) && int64(len(stored)) < count; k++ {
		n := b.Stmts[k]
		if v.flags(n) {
			continue
		}
		if n.Kind == StmtAssign && n.Rv == RvBinary && temp(n.Dest) {
			_, again := plus[n.Dest.Root]
			if n.Op != OpAdd || again || !n.A.Reads() || !samePlace(n.A.Place, LocalPlace(old)) || n.B.Kind != OperandConst {
				break
			}
			by, _ := constIndex(n.B)
			plus[n.Dest.Root] = by
			continue
		}
		last := len(n.Dest.Proj) - 1
		if n.Kind != StmtAssign || n.Rv != RvUse || !n.Fresh || n.Drops || last < 0 || !samePlace(parent(n.Dest), s.Dest) || n.Dest.Proj[last].Kind != ProjIndex || n.Dest.Proj[last].Local < 0 {
			break
		}
		by, known := plus[n.Dest.Proj[last].Local]
		if !known || by < 0 || by >= count || stored[by] {
			break
		}
		stored[by] = true
	}
	return int64(len(stored))
}

// flags reports whether a statement does nothing but set a drop flag. The value that moves
// into a new entry or element has a flag when a panic may find it there or gone, and the
// flag changes right before the value is stored.
func (v *verifier) flags(s Stmt) bool {
	if s.Kind != StmtAssign || s.Rv != RvUse || s.A.Kind != OperandConst || s.Dest.Global || len(s.Dest.Proj) != 0 {
		return false
	}
	for _, flag := range v.f.Flags {
		if flag.Local == s.Dest.Root {
			return true
		}
	}
	return false
}

// parent returns the place that a place is a part of, one step up.
func parent(p Place) Place {
	proj := []Proj{}
	for i := 0; i < len(p.Proj)-1; i++ {
		proj = append(proj, p.Proj[i])
	}
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// typeAt returns the type of a place of the function that is verified, and says nothing
// about it.
func (v *verifier) typeAt(place Place) types.Type {
	t := RootType(v.p, v.f, place)
	for _, step := range place.Proj {
		t = Step(v.p.Types, t, step)
	}
	return t
}

// zeroed follows the parts with no zero value through the function that is verified,
// when it is none of those that run before main: see started.
func (v *verifier) zeroed() {
	v.zeroedIn(zeroed{}, zeroed{})
}

// started follows the package variables whose type has no zero value through the
// functions that run before main, in their order: each is given its value there, on
// every way, and none is read there before. What those functions call is not followed;
// the checker orders the declarations so that it holds there too. It returns the
// functions in which it found a problem.
func (v *verifier) started() []int32 {
	T := v.p.Types
	faulty := []int32{}
	missing := zeroed{}
	for i, g := range v.p.Globals {
		if g.Type != types.Invalid && !T.HasZero(g.Type) {
			missing = missing.with(int32(i), wholePart, wholePart+1)
		}
	}
	for _, index := range v.p.Start {
		v.f = v.p.Funcs[index]
		if len(v.f.Blocks) == 0 {
			continue
		}
		before := len(v.problems)
		missing = v.zeroedIn(zeroed{}, missing)
		if len(v.problems) > before {
			faulty = append(faulty, index)
		}
	}
	if v.p.Library {
		// A package that is only checked has no order of its own to hold to.
		return faulty
	}
	for _, g := range missing {
		i := g.local
		v.problems = append(v.problems, "the package variable "+v.p.Globals[i].Name+" is given no value before main, and "+v.name(v.p.Globals[i].Type)+" has no zero value")
	}
	return faulty
}
