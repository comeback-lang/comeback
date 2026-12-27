package mir

import (
	"sort"
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// The second net under memory safety. After drop elaboration every free of a program is
// a statement of its MIR, and this pass follows every way through every function to
// see that the frees are right:
//
//   - a place is never read, lent or moved from where it may hold no value: before it
//     was given one, after it was moved from, after it was freed, after its scope ended;
//   - nothing is freed twice, and nothing is freed that a part was taken out of;
//   - an assignment stores over a value only when it also frees that value;
//   - where the storage of a local ends, where the function returns and where a panic
//     leaves it, no local still owns anything.
//
// It knows nothing of borrows, of the ownership checker or of drop elaboration, and it
// trusts neither: it reads only what the statements say. What it finds is a defect of
// the compiler, never of the program.
//
// What is followed. The owners of a function are its locals that are neither dependent
// nor stand for a place. A part of an owner is followed on its own when some statement
// moves it out or frees it alone. A world is one answer, for every such place of one
// local and for every drop flag that speaks of that local, to "does it hold a value"
// and "is the flag set". At each point of the function the pass keeps, for every
// local, the set of worlds that some way to the point leads to. The places of one
// local are kept together because they depend on one another (a flag says whether a
// field is still there, a value that left takes its parts with it); two locals do not,
// so their worlds are kept apart, which keeps the sets small.
//
// A branch on a drop flag goes on, on each side, with the worlds that agree with the
// flag. That is all the pass knows of flags: one that is wrong shows as a free of
// something that is not there, or as something left over.

// VerifyFrees checks the frees of a program that drop elaboration has been through. It
// returns one line for each problem found.
func VerifyFrees(p Program) []string { return VerifyFreesBut(p, []bool{}) }

// VerifyFreesBut is VerifyFrees without the functions that skip names.
func VerifyFreesBut(p Program, skip []bool) []string {
	problems := []string{}
	for i, f := range p.Funcs {
		if left(skip, i) {
			continue
		}
		c := newFreeCheck(p, f)
		c.run()
		problems = append(problems, c.problems...)
	}
	return problems
}

// maxWorlds is how many worlds the pass keeps for one local. A local whose parts leave
// it under so many conditions that are independent of one another is not followed
// further: the pass gives up on that local, and on nothing else.
const maxWorlds = 4096

// spot is a place the pass follows: an owner, or a part of one.
type spot struct {
	place  Place
	parent int32 // -1 for a whole local
	kids   []int32
	self   uint64 // its bit in a world of its local
	down   uint64 // its bit and those of every part of it
	up     uint64 // the bits of what it is a part of
}

type freeCheck struct {
	p        Program
	f        Func
	spots    []spot
	root     []int32  // by local: its spot, or -1 for a local that is not an owner
	flagBit  []uint64 // by local: for a drop flag, its bit in a world of the local it speaks of
	flagOf   []int32  // by local: for a drop flag, the local it speaks of; -1 otherwise
	width    []uint   // by local: how many bits its worlds have
	lost     []bool   // by local: the pass gave up on it
	in       [][]piece
	reached  []bool
	st       []piece // the worlds of every local at the point the walk is at
	mine     []bool  // by piece of st: the walk made it and nothing else holds it yet
	held     []int32 // the pieces that are mine
	clean    []int8  // by number of a piece: 1 when no local in it owns anything
	report   bool
	where    string
	problems []string
}

func newFreeCheck(p Program, f Func) freeCheck {
	c := freeCheck{p: p, f: f, spots: []spot{}, root: []int32{}, flagBit: []uint64{}, flagOf: []int32{}, width: []uint{}, lost: []bool{}, in: [][]piece{}, reached: []bool{}, st: []piece{}, mine: []bool{}, held: []int32{}, clean: []int8{}, problems: []string{}}
	isFlag := map[int32]bool{}
	for _, flag := range f.Flags {
		isFlag[flag.Local] = true
	}
	for i, local := range f.Locals {
		c.flagBit = append(c.flagBit, 0)
		c.flagOf = append(c.flagOf, -1)
		c.width = append(c.width, 0)
		c.lost = append(c.lost, false)
		if local.Dependent || local.Ref || isFlag[int32(i)] {
			c.root = append(c.root, -1)
			continue
		}
		c.root = append(c.root, int32(len(c.spots)))
		c.spots = append(c.spots, spot{place: LocalPlace(int32(i)), parent: -1, kids: []int32{}})
	}
	// The parts that leave on their own, or are freed on their own.
	note := func(o Operand) {
		if o.Kind == OperandMove {
			c.add(o.Place)
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			note(s.A)
			note(s.B)
			for _, arg := range s.Args {
				note(arg)
			}
			if s.Kind == StmtDrop {
				c.add(s.Base)
			}
		}
		note(b.Term.A)
		note(b.Term.X)
		note(b.Term.Y)
		for _, arg := range b.Term.Args {
			note(arg.Value)
		}
	}
	// The bits: the spots of a local in the order they were found, then its flags.
	for i := range c.spots {
		local := c.spots[i].place.Root
		c.spots[i].self = c.bit(local)
	}
	for _, flag := range f.Flags {
		if flag.Place.Global || int(flag.Place.Root) >= len(c.root) || c.root[flag.Place.Root] < 0 {
			continue // a flag that speaks of no owner: every use of it is reported
		}
		c.flagOf[flag.Local] = flag.Place.Root
		c.flagBit[flag.Local] = c.bit(flag.Place.Root)
	}
	for i := range c.spots {
		c.spots[i].down = c.below(int32(i))
		up := uint64(0)
		for at := c.spots[i].parent; at >= 0; at = c.spots[at].parent {
			up |= c.spots[at].self
		}
		c.spots[i].up = up
	}
	return c
}

// bit hands out the next bit of the worlds of a local. A local with more places and
// flags than a world has bits is not followed.
func (c *freeCheck) bit(local int32) uint64 {
	n := c.width[local]
	c.width[local] = n + 1
	if n >= 64 {
		c.lost[local] = true
		return 0
	}
	return uint64(1) << n
}

func (c *freeCheck) below(at int32) uint64 {
	mask := c.spots[at].self
	for _, kid := range c.spots[at].kids {
		mask |= c.below(kid)
	}
	return mask
}

// child returns the part of a spot that one more step leads to, or -1.
func (c *freeCheck) child(at int32, step Proj) int32 {
	for _, kid := range c.spots[at].kids {
		proj := c.spots[kid].place.Proj
		if proj[len(proj)-1] == step {
			return kid
		}
	}
	return -1
}

// add makes the spot of a place in an owner, and of every place between the two. An
// element has no spot: it never leaves what holds it.
func (c *freeCheck) add(place Place) {
	if place.Global || c.root[place.Root] < 0 {
		return
	}
	at := c.root[place.Root]
	for i, step := range place.Proj {
		if step.Kind == ProjIndex {
			return
		}
		next := c.child(at, step)
		if next < 0 {
			proj := []Proj{}
			for k := 0; k <= i; k++ {
				proj = append(proj, place.Proj[k])
			}
			c.spots = append(c.spots, spot{place: Place{Root: place.Root, Proj: proj}, parent: at, kids: []int32{}})
			next = int32(len(c.spots) - 1)
			kids := c.spots[at].kids
			kids = append(kids, next)
			c.spots[at].kids = kids
		}
		at = next
	}
}

// find returns the spot a place lies in, and whether the place is that spot itself.
func (c *freeCheck) find(place Place) (int32, bool) {
	at := c.root[place.Root]
	for _, step := range place.Proj {
		next := c.child(at, step)
		if next < 0 {
			return at, false
		}
		at = next
	}
	return at, true
}

// followed reports whether a place lies in an owner the pass follows.
func (c *freeCheck) followed(place Place) bool {
	return !place.Global && c.root[place.Root] >= 0 && !c.lost[place.Root]
}

func (c *freeCheck) fail(text string) {
	if c.report {
		c.problems = append(c.problems, c.f.Name+", "+c.where+": "+text)
	}
}

func (c *freeCheck) name(place Place) string {
	return placeText(c.p, c.f, place)
}

// Worlds. A set of worlds is a sorted list without repeats, and is never changed once
// it is made: the states of two points may share one.
//
// A state holds the sets of every local, in pieces of pieceLocals locals each. A piece
// is not changed either once a second state holds it, and its number says what it holds:
// two pieces with one number are the same sets. So the state of a block is taken over
// by handing on its pieces, a statement copies only the piece of the local it changes,
// and a join looks only into the pieces whose numbers differ. A function with a long
// literal has thousands of locals and thousands of blocks, and its states differ from
// one block to the next in a few locals: copying every set at every block took time
// that grew with the square of the length of the literal.

// pieceLocals is how many locals one piece of a state holds.
const pieceLocals = 32

type piece struct {
	id   int32
	sets [][]uint64 // by local of the piece: its worlds
}

// mint numbers a new piece.
func (c *freeCheck) mint() int32 {
	c.clean = append(c.clean, 0)
	return int32(len(c.clean) - 1)
}

// get returns the worlds of a local at the point the walk is at.
func (c *freeCheck) get(local int32) []uint64 {
	return c.st[local/pieceLocals].sets[local%pieceLocals]
}

// set gives a local its worlds at the point the walk is at. It gives up on a local
// that has more worlds than the pass keeps.
func (c *freeCheck) set(local int32, worlds []uint64) {
	k := local / pieceLocals
	if !c.mine[k] {
		sets := [][]uint64{}
		sets = append(sets, c.st[k].sets...)
		c.st[k] = piece{id: c.mint(), sets: sets}
		c.mine[k] = true
		c.held = append(c.held, k)
	}
	c.st[k].sets[local%pieceLocals] = worlds
	if len(worlds) > maxWorlds {
		c.lost[local] = true
	}
}

// share ends the walk's hold on the pieces it made: another state holds them now.
func (c *freeCheck) share() {
	for _, k := range c.held {
		c.mine[k] = false
	}
	c.held = []int32{}
}

// pieces cuts the sets of every local into the pieces of a state.
func (c *freeCheck) pieces(all [][]uint64) []piece {
	out := []piece{}
	for i, worlds := range all {
		if i%pieceLocals == 0 {
			out = append(out, piece{id: c.mint(), sets: [][]uint64{}})
		}
		last := len(out) - 1
		sets := out[last].sets
		sets = append(sets, worlds)
		out[last].sets = sets
	}
	return out
}

func tidy(worlds []uint64) []uint64 {
	// Most sets hold one world or are in order already: a long function has thousands
	// of locals, and this runs for each of them at every statement that touches one.
	rising := true
	for i := 1; i < len(worlds); i++ {
		if worlds[i] <= worlds[i-1] {
			rising = false
			break
		}
	}
	if rising {
		return worlds
	}
	sort.Slice(worlds, func(i int, j int) bool { return worlds[i] < worlds[j] })
	out := []uint64{}
	for i, w := range worlds {
		if i == 0 || w != worlds[i-1] {
			out = append(out, w)
		}
	}
	return out
}

// within reports whether every world of a set is in another. Both are in order, so one
// walk over the two answers it, and nothing is allocated: a join that brings nothing new
// is the common case, and a function with n ways out joins its whole state n times.
func within(worlds []uint64, have []uint64) bool {
	k := 0
	for _, w := range worlds {
		for k < len(have) && have[k] < w {
			k++
		}
		if k == len(have) || have[k] != w {
			return false
		}
	}
	return true
}

// change puts every world of a local through set and clear.
func (c *freeCheck) change(local int32, set uint64, clear uint64) {
	out := []uint64{}
	for _, w := range c.get(local) {
		out = append(out, w&^clear|set)
	}
	c.set(local, tidy(out))
}

// every reports whether all the bits of mask are set in every world of a local.
func (c *freeCheck) every(local int32, mask uint64) bool {
	for _, w := range c.get(local) {
		if w&mask != mask {
			return false
		}
	}
	return true
}

// owns reports whether, in one world, a spot still owns something that has to be
// freed. A value that was moved from in part owns what is left of it: the fields that
// are still there, the allocation of a pointer whose value left, the box of an
// interface value that was unwrapped. An optional, a result or a union that its value
// was taken out of owns what is left of that value, and nothing else.
func (c *freeCheck) owns(at int32, w uint64) bool {
	n := c.spots[at]
	if w&n.self == 0 {
		return false
	}
	T := c.p.Types
	t := PlaceType(c.p, c.f, n.place)
	if !T.NeedsDrop(t) {
		return false
	}
	if len(n.kids) == 0 || T.HasCleanup(t) {
		return true
	}
	proj := c.spots[n.kids[0]].place.Proj
	switch proj[len(proj)-1].Kind {
	case ProjField:
		u := T.Underlying(t)
		count := 0
		switch T.Kind(u) {
		case types.KindStruct:
			count = T.NumFields(u)
		case types.KindTuple:
			count = T.Count(u)
		}
		for i := 0; i < count; i++ {
			step := Proj{Kind: ProjField, Field: int32(i)}
			if kid := c.child(at, step); kid >= 0 {
				if c.owns(kid, w) {
					return true
				}
				continue
			}
			if T.NeedsDrop(Step(T, t, step)) {
				return true
			}
		}
		return false
	case ProjPayload:
		taken := false
		for _, kid := range n.kids {
			if down := c.spots[kid].down; w&down == down {
				continue
			}
			taken = true
			if c.owns(kid, w) {
				return true
			}
		}
		return !taken
	}
	return true
}

// hollow reports whether, in one world, what a pointer or an interface value kept has
// left it and nothing of that is still owned: only the allocation or the box is left.
func (c *freeCheck) hollow(at int32, w uint64) bool {
	taken := false
	for _, kid := range c.spots[at].kids {
		if down := c.spots[kid].down; w&down == down {
			proj := c.spots[kid].place.Proj
			if proj[len(proj)-1].Kind == ProjDeref && !c.p.Types.NeedsDrop(PlaceType(c.p, c.f, c.spots[kid].place)) {
				// What a pointer keeps needs no free, as a struct that is a move
				// type only by a `nocopy` field: the allocation is all there is to
				// free, whether the value left it or is still there. An interface
				// value is not taken so: the type of one thing it may hold says
				// nothing of what it holds here.
				taken = true
			}
			continue
		}
		taken = true
		if c.owns(kid, w) {
			return false
		}
	}
	return taken
}

// free reports whether a spot owns nothing in any world.
func (c *freeCheck) free(at int32) bool {
	for _, w := range c.get(c.spots[at].place.Root) {
		if c.owns(at, w) {
			return false
		}
	}
	return true
}

// read checks a place that is read, lent or borrowed: it holds a value, and so does
// everything it is a part of and, when it is followed itself, every part of it.
func (c *freeCheck) read(place Place) {
	if !place.Global && c.flagOf[place.Root] >= 0 {
		c.fail("a drop flag is used as a value")
		return
	}
	if !c.followed(place) {
		return
	}
	at, exact := c.find(place)
	n := c.spots[at]
	need := n.up | n.self
	if exact {
		need = n.up | n.down
	}
	if !c.every(place.Root, need) {
		c.fail("`" + c.name(place) + "` is used where it may hold no value")
	}
}

// move checks a place that a value is taken out of, and leaves it empty.
func (c *freeCheck) move(place Place) {
	if !place.Global && c.flagOf[place.Root] >= 0 {
		c.fail("a drop flag is used as a value")
		return
	}
	if !c.followed(place) {
		return
	}
	at, exact := c.find(place)
	if !exact {
		c.fail("`" + c.name(place) + "` is moved out of what holds it, which is not followed")
		return
	}
	n := c.spots[at]
	if !c.every(place.Root, n.up|n.down) {
		c.fail("`" + c.name(place) + "` is moved from where it may hold no value")
	}
	c.change(place.Root, 0, n.down)
}

func (c *freeCheck) operand(o Operand) {
	switch o.Kind {
	case OperandCopy:
		c.read(o.Place)
	case OperandMove:
		c.move(o.Place)
	}
}

// put checks a place that a value is stored in. With drops the statement frees what
// the place held; in says that the statement changes the value in place, and fresh
// that lowering knows the place to hold no value of the program: that is taken on
// trust, since the worst a wrong one does is to leak.
func (c *freeCheck) put(dest Place, drops bool, in bool, fresh bool) {
	T := c.p.Types
	needs := T.NeedsDrop(PlaceType(c.p, c.f, dest))
	if dest.Global || c.root[dest.Root] < 0 {
		if !dest.Global && c.flagOf[dest.Root] >= 0 {
			c.fail("a drop flag is given something else than a constant")
			return
		}
		// A window or another dependent local holds the bits of a value that
		// something else owns, and is never freed. Anything else is a place that
		// always holds a value: a package variable, or what a borrow reaches.
		bits := !dest.Global && len(dest.Proj) == 0 && !c.f.Locals[dest.Root].Ref
		switch {
		case bits && drops:
			c.fail("an assignment frees `" + c.name(dest) + "`, which owns nothing")
		case !bits && !in && !fresh && needs && !drops:
			c.fail("an assignment to `" + c.name(dest) + "` does not free what it held")
		case in && drops:
			c.fail("a statement that changes `" + c.name(dest) + "` in place also frees it")
		}
		return
	}
	if c.lost[dest.Root] {
		return
	}
	at, exact := c.find(dest)
	n := c.spots[at]
	switch {
	case in:
		need := n.up | n.self
		if exact {
			need = n.up | n.down
		}
		if !c.every(dest.Root, need) {
			c.fail("`" + c.name(dest) + "` is changed in place where it may hold no value")
		}
		if drops {
			c.fail("a statement that changes `" + c.name(dest) + "` in place also frees it")
		}
	case !exact:
		// A part that never leaves on its own: what it is a part of holds a value,
		// and so does the part.
		if !c.every(dest.Root, n.up|n.self) {
			c.fail("a part of `" + c.name(n.place) + "` is assigned where it may hold no value")
		}
		if needs && !drops && !fresh {
			c.fail("an assignment to `" + c.name(dest) + "` does not free what it held")
		}
	default:
		if !c.every(dest.Root, n.up) {
			c.fail("`" + c.name(dest) + "` is assigned where what it is a part of may hold no value")
		}
		if drops && !c.every(dest.Root, n.down) {
			c.fail("an assignment frees `" + c.name(dest) + "` where it may hold no value, or only a part of one")
		}
		if !drops && !fresh && !c.free(at) {
			c.fail("an assignment to `" + c.name(dest) + "` does not free what it held")
		}
		c.change(dest.Root, n.down, 0)
	}
}

// binds reports whether an assignment makes a local stand for a place, and stores
// nothing: the entry of a map, or a part of one.
func binds(s Stmt) bool {
	return s.Binds()
}

// drop checks a StmtDrop and leaves the place empty.
func (c *freeCheck) drop(s Stmt) {
	place := s.Base
	if place.Global || c.root[place.Root] < 0 {
		c.fail("`" + c.name(place) + "` is freed, which no local of the function owns")
		return
	}
	if c.lost[place.Root] {
		return
	}
	at, exact := c.find(place)
	if !exact {
		c.fail("`" + c.name(place) + "` is freed out of what holds it, which is not followed")
		return
	}
	n := c.spots[at]
	if !s.Flag {
		if !c.every(place.Root, n.up|n.down) {
			c.fail("`" + c.name(place) + "` is freed where it may hold no value, or only a part of one")
		}
		c.change(place.Root, 0, n.down)
		return
	}
	T := c.p.Types
	t := PlaceType(c.p, c.f, place)
	if T.Under(t) != types.KindPointer && !T.IsDynamic(t) {
		c.fail("`" + c.name(place) + "` is freed as an allocation, which a value of the type " + T.String(t) + " does not have")
	}
	if !c.every(place.Root, n.up|n.self) {
		c.fail("the allocation of `" + c.name(place) + "` is freed where it may hold no value")
	}
	for _, w := range c.get(place.Root) {
		if w&n.self != 0 && !c.hollow(at, w) {
			c.fail("the allocation of `" + c.name(place) + "` is freed while it may still keep a value")
			break
		}
	}
	c.change(place.Root, 0, n.down)
}

// leftover checks that no local still owns anything, but for those in keep.
func (c *freeCheck) leftover(keep []int32, when string) {
	for k := range c.st {
		// A piece that other states hold too is looked into once: a function with many
		// ways out asks this of nearly the same state at each of them.
		direct := c.mine[k]
		for _, kept := range keep {
			if kept/pieceLocals == int32(k) {
				direct = true
			}
		}
		id := c.st[k].id
		if !direct && c.clean[id] == 1 {
			continue
		}
		clean := true
		for i := range c.st[k].sets {
			local := int32(k)*pieceLocals + int32(i)
			if c.root[local] < 0 || c.lost[local] {
				continue
			}
			kept := false
			for _, one := range keep {
				if one == local {
					kept = true
				}
			}
			if kept {
				continue
			}
			if !c.free(c.root[local]) {
				clean = false
				c.fail("`" + c.name(LocalPlace(local)) + "` may still own a value " + when)
			}
		}
		if !direct && clean {
			c.clean[id] = 1
		}
	}
}

// flagSet returns the flag a statement sets and the constant it is set to, when the
// statement is that.
func (c *freeCheck) flagSet(s Stmt) (int32, bool, bool) {
	if s.Kind != StmtAssign || s.Dest.Global || len(s.Dest.Proj) != 0 || c.flagOf[s.Dest.Root] < 0 {
		return 0, false, false
	}
	if s.Rv != RvUse || s.A.Kind != OperandConst || s.A.Type != types.Bool || s.Drops {
		return 0, false, false
	}
	return s.Dest.Root, s.A.Value.B, true
}

// stmt follows one statement.
func (c *freeCheck) stmt(s Stmt) {
	switch s.Kind {
	case StmtAssign:
		if flag, to, ok := c.flagSet(s); ok {
			of := c.flagOf[flag]
			if c.lost[of] {
				return
			}
			if to {
				c.change(of, c.flagBit[flag], 0)
			} else {
				c.change(of, 0, c.flagBit[flag])
			}
			return
		}
		c.operand(s.A)
		c.operand(s.B)
		for _, arg := range s.Args {
			c.operand(arg)
		}
		if s.UsesBase() {
			c.read(s.Base)
		}
		if binds(s) {
			if s.Drops {
				c.fail("a statement that makes `" + c.name(s.Dest) + "` stand for a place also frees it")
			}
			return
		}
		if s.InPlace() {
			// The value that is changed is the one the destination holds.
			from := s.A.Place
			if s.Rv == RvWindow {
				from = s.Base
			} else if s.A.Kind != OperandCopy {
				c.fail("a statement that changes `" + c.name(s.Dest) + "` in place does not read it")
			}
			if !samePlace(from, s.Dest) {
				c.fail("a statement changes `" + c.name(from) + "` in place and stores it in `" + c.name(s.Dest) + "`")
			}
		}
		c.put(s.Dest, s.Drops, s.InPlace(), s.Fresh)
	case StmtPrint:
		for _, arg := range s.Args {
			c.operand(arg)
		}
	case StmtDelete:
		c.read(s.Base)
		c.operand(s.A)
	case StmtClear:
		c.read(s.Base)
	case StmtBorrow:
		c.read(s.Base)
		if !s.Dest.Global && !c.f.Locals[s.Dest.Root].Ref && c.p.Types.HoldsBorrow(c.f.Locals[s.Dest.Root].Type) {
			// The borrow is the value of the local, for the caller of the function.
			c.put(s.Dest, false, false, false)
		}
	case StmtHeld:
		c.read(s.Dest)
	case StmtSwap:
		c.read(s.Dest)
		c.read(s.Base)
	case StmtDrop:
		c.drop(s)
	case StmtEnd:
		for _, local := range s.Locals {
			if c.flagOf[local] >= 0 {
				c.fail("the storage of a drop flag ends")
				continue
			}
			if c.root[local] < 0 || c.lost[local] {
				continue
			}
			at := c.root[local]
			if !c.free(at) {
				c.fail("the storage of `" + c.name(LocalPlace(local)) + "` ends while it may still own a value")
			}
			c.change(local, 0, c.spots[at].down)
		}
	}
}

// term follows the terminator of a block, and calls edge with the block on each way
// out, the state being that of the way.
func (c *freeCheck) term(t Term, edge func(to int32)) {
	unwind := func() {
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
	}
	yields := func() {
		for _, d := range t.Dests {
			if !d.Global && len(d.Proj) == 0 && c.f.Locals[d.Root].Ref && t.Kind == TermFind {
				continue // the local stands for the entry that was found
			}
			c.put(d, false, false, false)
		}
	}
	switch t.Kind {
	case TermGoto:
		edge(t.Then)
	case TermBranch:
		if t.A.Kind == OperandCopy && !t.A.Place.Global && len(t.A.Place.Proj) == 0 && c.flagOf[t.A.Place.Root] >= 0 {
			// Each side goes on with the worlds that agree with the flag.
			flag := t.A.Place.Root
			of := c.flagOf[flag]
			if c.lost[of] {
				edge(t.Then)
				edge(t.Else)
				return
			}
			all := c.get(of)
			set, clear := []uint64{}, []uint64{}
			for _, w := range all {
				if w&c.flagBit[flag] != 0 {
					set = append(set, w)
				} else {
					clear = append(clear, w)
				}
			}
			if len(set) > 0 {
				c.set(of, set)
				edge(t.Then)
			}
			if len(clear) > 0 {
				c.set(of, clear)
				edge(t.Else)
			}
			c.set(of, all)
			return
		}
		c.operand(t.A)
		edge(t.Then)
		edge(t.Else)
	case TermIs:
		c.operand(t.A)
		edge(t.Then)
		edge(t.Else)
	case TermSwitch:
		c.operand(t.A)
		for _, to := range t.Targets {
			edge(to)
		}
	case TermReturn:
		for _, r := range c.f.Results {
			c.read(LocalPlace(r))
		}
		c.leftover(c.f.Results, "where the function returns")
	case TermResume:
		c.leftover([]int32{}, "where a panic leaves the function")
	case TermCall, TermCallMethod, TermCallValue:
		if t.Kind == TermCallValue && t.A.Reads() {
			c.read(t.A.Place)
		}
		for _, arg := range t.Args {
			if arg.Pass == PassLend || arg.Pass == PassInout || arg.Pass == PassRef {
				if arg.Value.Reads() {
					c.read(arg.Value.Place)
				}
				continue
			}
			c.operand(arg.Value)
		}
		unwind()
		yields()
		edge(t.Then)
	case TermAssert:
		c.operand(t.X)
		c.operand(t.Y)
		unwind()
		edge(t.Then)
	case TermPanic:
		c.operand(t.A)
		unwind()
	case TermTrap:
		c.operand(t.A)
	case TermCompare:
		c.operand(t.X)
		c.operand(t.Y)
		unwind()
		yields()
		edge(t.Then)
	case TermFind:
		c.operand(t.A)
		c.operand(t.X)
		edge(t.Else)
		yields()
		edge(t.Then)
	}
}

// walk follows one block from the state it starts in.
func (c *freeCheck) walk(block int32, edge func(to int32)) {
	st := []piece{}
	st = append(st, c.in[block]...)
	c.st = st
	c.share()
	b := c.f.Blocks[block]
	for j, s := range b.Stmts {
		c.where = "b" + strconv.Itoa(int(block)) + " statement " + strconv.Itoa(j)
		c.stmt(s)
	}
	c.where = "b" + strconv.Itoa(int(block)) + " terminator"
	c.term(b.Term, edge)
}

// join adds the state of one way into a block to what is known where it starts, and
// reports whether that changed anything.
func (c *freeCheck) join(to int32) bool {
	// Whatever happens below, the pieces of the walk are held by a second state, or
	// were compared with one that the walk may go on to change.
	c.share()
	if !c.reached[to] {
		c.reached[to] = true
		in := []piece{}
		in = append(in, c.st...)
		c.in[to] = in
		return true
	}
	changed := false
	for k := range c.st {
		if c.st[k].id == c.in[to][k].id {
			continue
		}
		copied := false
		for i, worlds := range c.st[k].sets {
			local := int32(k)*pieceLocals + int32(i)
			have := c.in[to][k].sets[i]
			if len(worlds) == 0 || c.lost[local] || within(worlds, have) {
				continue
			}
			all := []uint64{}
			all = append(all, have...)
			all = append(all, worlds...)
			all = tidy(all)
			if !copied {
				sets := [][]uint64{}
				sets = append(sets, c.in[to][k].sets...)
				c.in[to][k] = piece{id: c.mint(), sets: sets}
				copied = true
			}
			c.in[to][k].sets[i] = all
			changed = true
			if len(all) > maxWorlds {
				c.lost[local] = true
			}
		}
	}
	return changed
}

// run follows the function until nothing new is found, and then once more to report.
func (c *freeCheck) run() {
	f := c.f
	if len(f.Blocks) == 0 {
		return
	}
	// Every flag is given a constant before anything else happens.
	c.report = true
	c.where = "b0"
	given := map[int32]bool{}
	for _, s := range f.Blocks[0].Stmts {
		flag, _, ok := c.flagSet(s)
		if !ok {
			break
		}
		given[flag] = true
	}
	for _, flag := range f.Flags {
		if int(flag.Local) >= len(f.Locals) || c.flagOf[flag.Local] < 0 {
			c.fail("a drop flag speaks of no owner of the function")
		} else if !given[flag.Local] {
			c.fail("the drop flag of `" + c.name(flag.Place) + "` is not set where the function starts")
		}
	}
	c.report = false

	for range f.Blocks {
		c.in = append(c.in, []piece{})
		c.reached = append(c.reached, false)
	}
	// Where the function starts its parameters hold the values of the caller, and
	// nothing else holds one.
	start := [][]uint64{}
	for i := range f.Locals {
		if c.root[i] < 0 {
			start = append(start, []uint64{})
			continue
		}
		start = append(start, []uint64{0})
	}
	for _, param := range f.Params {
		if at := c.root[param]; at >= 0 {
			start[param] = []uint64{c.spots[at].down}
		}
	}
	c.in[0] = c.pieces(start)
	for range c.in[0] {
		c.mine = append(c.mine, false)
	}
	c.reached[0] = true
	for changed := true; changed; {
		changed = false
		for i := range f.Blocks {
			if !c.reached[i] {
				continue
			}
			c.walk(int32(i), func(to int32) {
				if c.join(to) {
					changed = true
				}
			})
		}
	}
	c.report = true
	for i := range f.Blocks {
		if c.reached[i] {
			c.walk(int32(i), func(to int32) {})
		}
	}
}
