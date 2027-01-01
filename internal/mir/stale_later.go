package mir

import "github.com/comeback-lang/comeback/internal/types"

// What the pass on borrows knows of the calls that the body of a loop over a function puts off (see Func.Later).
//
// They run when the function around the loop returns, and the body has returned by then. In the body the statement
// that stands for their run comes after everything of the body has ended, and what the calls were lent has
// to lie in what the body captured. The body says what that is (Func.Lends), beside what a call reaches where it is,
// and the function around the loop says it ahead of the loop, or behind it. An earlier turn has put calls off as well, so
// the list that the body captured refers from the start to all that calls are lent after which the loop goes on.

// later returns the local that has the list of the calls in the body of a loop which lends them something, or -1.
func (f Func) later() int32 {
	if !f.Loop || f.Later == 0 || len(f.Lends) == 0 {
		return -1
	}
	return f.Later - 1
}

// laterAtEntry gives the list what the calls of earlier turns were lent.
func (c *staleCheck) laterAtEntry() {
	list := c.f.later()
	if list < 0 {
		return
	}
	for _, lead := range c.f.Lends {
		if !c.f.KeepsWaiting(int32(lead.Slot)) {
			continue
		}
		c.add(&c.st[c.number[list]], reach{place: LentBy(c.p, c.f, LocalPlace(c.f.Params[lead.From.At]), lead), deep: true, any: true})
	}
	c.st[c.number[list]].many = len(c.st[c.number[list]].reach) > 1
}

// putOff checks a statement of the body of a loop that puts a call off: the call is given no function value that
// keeps what it captured in the frame of the body, and is lent nothing that lies there itself. This is asked at each
// statement, since the list of the calls may refer to more places than are followed (see maxReach).
func (c *staleCheck) putOff(s Stmt) {
	for _, arg := range s.Passed() {
		if arg.Value.Reads() && c.lentOfFrame(arg) && c.isLeft() {
			c.say("foreign", "a deferred call is lent what ends with the body of the loop")
			return
		}
	}
	inFrame := InFrame(c.p, c.f)
	for _, arg := range s.Args {
		if arg.Reads() && !arg.Place.Global && inFrame[arg.Place.Root] && c.isLeft() {
			c.say("foreign", "a deferred call is given a function value that ends with the body of the loop")
			return
		}
	}
}

// isLeft reports whether the function may be left from where the walk is, by a return or by a panic. Where a turn of a loop
// never ends, as in front of a `for {}`, its frame stays, and the calls that it put off never run.
func (c *staleCheck) isLeft() bool {
	ways := behind(c.f, c.block)
	for b, block := range c.f.Blocks {
		if t := block.Term; (b == c.block || ways[b]) && (t.Kind == TermReturn || t.Kind == TermResume || t.MayPanic() && t.Unwind == 0) {
			return true
		}
	}
	return false
}

// lentOfFrame reports whether an argument refers to something in the frame of the function: a local that is no
// capture, by its address or by what a borrow leads to.
func (c *staleCheck) lentOfFrame(arg Arg) bool {
	place := arg.Value.Place
	if place.Global {
		return false
	}
	own := func(at Place) bool {
		return !at.Global && !crosses(at) && !c.f.Captured(at.Root)
	}
	if !c.f.Locals[place.Root].Ref && (arg.Pass == PassRef || arg.Pass == PassInout) {
		return own(place)
	}
	typ := PlaceType(c.p, c.f, place)
	if arg.Pass == PassCopy && c.p.Types.IsCopy(typ) && !c.p.Types.IsBorrow(typ) {
		// The call is given a value of its own, wherever it was read. A view borrows what the one does that it
		// is a copy of.
		if !c.p.Types.HoldsBorrow(typ) {
			return false
		}
		made, _, ok := c.resolve(Lent(place), []Proj{})
		for _, r := range made {
			if ok && own(r.place) {
				return true
			}
		}
		return false
	}
	d := c.wholeDep(place)
	if d < 0 || c.st[d].lost {
		return false
	}
	// A slice and a map are given by their bits, which the call goes on to have when the window or the view
	// is gone where they were found (see taken). Of another value that it is lent the call has the bytes for itself,
	// as of the two words of an interface value, or of what was found in one. Only a value with a cell stays where it is.
	bits := !c.p.Types.HoldsBorrow(typ) && (arg.Pass == PassCopy && LentByBits(c.p, typ) || arg.Pass == PassLend && !c.p.Types.HoldsCell(typ))
	for _, r := range c.st[d].reach {
		if own(r.place) && !(bits && c.seat(r)) {
			return true
		}
	}
	return false
}

// outlived checks what the calls that the body of a loop puts off are lent, where the body returns. The list of the
// calls, which each of them is put into, is a variable of the function around the loop.
func (c *staleCheck) outlived(s Stmt) {
	if c.begun {
		return // asked before, as in saysOf
	}
	for _, arg := range s.Args {
		d := c.wholeDep(arg.Place)
		if d < 0 || c.st[d].lost {
			continue
		}
		for _, r := range c.st[d].reach {
			if !r.place.Global && r.place.Root != c.f.Later-1 && !c.toldOf(arg.Place.Root, r) {
				c.say("foreign", "the body of a loop puts a call off that is lent something else than the body says")
				return
			}
		}
	}
}

// turnOf returns the mark for what the statement that the walk is at says of the body of a loop (see reach.turn), or 0. Of a
// borrow or a view there is none where the function returns, or a panic leaves it: the body does not say what
// its calls change there (see undoes).
func (c *staleCheck) turnOf() int32 {
	said, is := c.saidBy[[2]int{c.block, c.stmt}]
	if !is || said.Slot >= 0 && (!c.p.Agreed(said, Said{Body: said.Body, Slot: -1}) || c.f.Leaves(c.block) || c.f.PanicComes(c.block)) {
		return 0
	}
	return said.Body + 1
}

// anotherLoop ends what was said of the body of a loop that is made again: what its turns lead to now was not compared with
// the calls that wait since the loop ran before.
func (c *staleCheck) anotherLoop(body int32) {
	for d := range c.st {
		for i, r := range c.st[d].reach {
			if r.turn != body+1 {
				continue
			}
			list := []reach{}
			list = append(list, c.st[d].reach...)
			list[i].turn, list[i].way = 0, 0
			c.st[d].reach = list
		}
	}
}

// undoes checks, where the body of a loop returns, what the calls that it puts off change when they run: nothing that it
// returns for the function around the loop, and nothing that it led a borrow to but where it says so (see Func.Undone).
// Where the function returns, or a panic leaves it, a borrow has its place from before the turn again, and a view may be read
// by a deferred call of that function alone, which compares the two itself (see turnOf).
func (c *staleCheck) undoes(s Stmt) {
	if !c.report {
		return
	}
	goesOn := !c.f.Leaves(c.block) && !c.f.PanicComes(c.block)
	for _, arg := range s.Args {
		if c.wholeDep(arg.Place) < 0 {
			continue
		}
		before, equal := []reaches{}, []int32{}
		for _, have := range c.st {
			before = append(before, c.copied(have))
		}
		equal = append(equal, c.equal...)
		c.ownWays()
		c.called(arg.Place)
		for i := 0; i < int(c.f.Captures); i++ {
			d := c.number[c.f.Params[i]]
			if d < 0 || before[d].stale != 0 || c.st[d].stale == 0 {
				continue
			}
			switch {
			case c.f.Locals[c.f.Params[i]].Out:
				c.say("deferred", "a deferred call changes what the body of a loop returns")
			case goesOn && (c.slot(c.f.Params[i]) || c.p.LedView(c.f, c.f.Params[i])) && !c.givesBy(arg.Place.Root, i) && !c.f.undone(int32(i)):
				c.say("deferred", "a deferred call changes what the body of a loop led a borrow to, and the body does not say so")
			}
		}
		c.equal = equal
		for d, have := range before {
			c.st[d] = have
		}
	}
}

// ownWays leaves a slot, and a view, nothing that another one led to before the loop: the function around the loop compares
// that with the calls (see compared).
func (c *staleCheck) ownWays() {
	for i := 0; c.begun && i < int(c.f.Captures); i++ {
		d, kept := c.number[c.f.Params[i]], []reach{}
		if d < 0 {
			continue
		}
		for _, r := range c.st[d].reach {
			if r.turn != ledBefore || r.way == c.f.Params[i]+1 {
				kept = append(kept, r)
			}
		}
		c.st[d].reach = kept
	}
}

// givesBy reports whether a call that a local stands for is lent something by the borrow in a slot itself: what it changes
// there it changes through the borrow, as the function around the loop may after it.
func (c *staleCheck) givesBy(local int32, slot int) bool {
	for _, at := range c.defers[local] {
		for _, arg := range c.f.Blocks[at[0]].Stmts[at[1]].Passed() {
			if !arg.Value.Reads() || arg.Value.Place.Global {
				continue
			}
			if root := arg.Value.Place.Root; root == c.f.Params[slot] || BoundTo(c.f, root) == slot {
				return true
			}
		}
	}
	return false
}

// byAddress reports whether the calls held by a local have what a view borrows behind a slot by nothing but the borrow in
// that slot, which they reach where it is.
func (c *staleCheck) byAddress(holder int32, slot int) bool {
	found := false
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvDefer || s.Dest.Global || s.Dest.Root != holder {
				continue
			}
			for _, arg := range s.Passed() {
				at, reached := ReachedAround(c.f, arg)
				if reached && at == slot {
					found = true
				} else if !reached && arg.Value.Reads() && (arg.Value.Place.Global || c.number[arg.Value.Place.Root] >= 0) && !c.p.Types.IsCopy(arg.Value.Type) {
					return false // this one may have it as well
				}
			}
		}
	}
	return found
}

// toldOf reports whether the body of a loop says of a place that the calls held by a local may refer to it.
func (c *staleCheck) toldOf(holder int32, r reach) bool {
	k := -1
	for i := 0; i < int(c.f.Captures); i++ {
		if c.f.Params[i] == r.place.Root {
			k = i
		}
	}
	if k < 0 || c.behindLed(r.place) && !c.byAddress(holder, k) {
		return false
	}
	for _, lead := range c.f.Lends {
		if lead.From.At != k {
			continue
		}
		if fitsSource(r, !lead.From.Self && c.p.Types.HoldsBorrow(c.f.Locals[r.place.Root].Type), lead.From.Path) {
			return true
		}
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvDefer || s.Dest.Global || s.Dest.Root != holder {
				continue
			}
			for _, arg := range s.Passed() {
				at, reached := ReachedAround(c.f, arg)
				if reached && at >= 0 && at != k && c.p.Types.Kind(c.f.Locals[c.f.Params[at]].Type) == types.KindBorrow && c.saysOf(c.f.Params[at], r, true) {
					return true // the borrow leads there, as the body says of its slot
				}
				if !reached || at != k {
					continue
				}
				if arg.Value.Place.Root != r.place.Root {
					return crosses(r.place) // what a borrow in a slot refers to
				}
				if inside(r.place, arg.Value.Place) {
					return true
				}
			}
		}
	}
	return false
}

// saidOfBody reports whether every statement that gives a local its calls says of one that the body of a loop puts off,
// and with again of one after which the loop may have another turn: that call still waits when those of the later turns
// run. Whichever part of a place such a call is lent, it has all of the place. And what the function says of one call holds
// on ways of its own, so that two of them are met on some way whatever each of them does on the others.
func (c *staleCheck) saidOfBody(local int32, again bool) bool {
	if int(local) >= len(c.defers) || len(c.defers[local]) == 0 {
		return false
	}
	for _, at := range c.defers[local] {
		if s := c.f.Blocks[at[0]].Stmts[at[1]]; !s.Mut || again && !c.p.PutsOffAgain(c.f, s.Func) {
			return false
		}
	}
	return true
}

// waitsOn reports whether a call that a local stands for was put off by the body of a loop which may have another turn
// after that.
func (c *staleCheck) waitsOn(local int32) bool {
	if int(local) >= len(c.defers) {
		return true
	}
	for _, at := range c.defers[local] {
		if s := c.f.Blocks[at[0]].Stmts[at[1]]; s.Mut && c.p.PutsOffAgain(c.f, s.Func) {
			return true
		}
	}
	return false
}

// putsOffAt returns, by block, what the function says ahead of the loop that the call at the end of the block is: for
// each call that the body of the loop puts off and goes on after, the local that holds it, with the places it is lent.
func (c *staleCheck) putsOffAt() [][]Holding {
	out := make([][]Holding, len(c.f.Blocks))
	bodies := map[int32]int32{} // the function that a temporary holds, by the temporary
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvClosure && !s.Dest.Global && s.Func >= 0 && int(s.Func) < len(c.p.Funcs) && c.p.Funcs[s.Func].Loop && c.p.Funcs[s.Func].Later != 0 {
				bodies[s.Dest.Root] = s.Func
			}
		}
	}
	if len(bodies) == 0 {
		return out
	}
	for b, block := range c.f.Blocks {
		for _, arg := range block.Term.Args {
			if !arg.Value.Reads() || arg.Value.Place.Global {
				continue
			}
			body, is := bodies[arg.Value.Place.Root]
			if !is {
				continue
			}
			off := map[int32]bool{}
			for at, in := range c.p.Funcs[body].Blocks {
				for i, s := range in.Stmts {
					if s.Kind == StmtAssign && s.Rv == RvDefer && c.p.Funcs[body].GoesOn(at, i) {
						off[s.Func] = true
					}
				}
			}
			for at, ahead := range c.f.Blocks {
				for j, s := range ahead.Stmts {
					if s.Kind != StmtHeld {
						continue
					}
					if call, is := c.f.AheadOf(at, j); is && off[call.Func] {
						out[b] = append(out[b], Holding{Dest: s.Dest, From: []Yield{{Arg: -1, Given: Arg{Value: Operand{Kind: OperandCopy, Place: s.Base}, Pass: PassRef}, Self: true}}, Adds: true})
					}
				}
			}
		}
	}
	return out
}
