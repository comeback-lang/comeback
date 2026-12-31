package mir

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
// keeps what it captured in the frame of the body.
func (c *staleCheck) putOff(s Stmt) {
	inFrame := InFrame(c.p, c.f)
	for _, arg := range s.Args {
		if arg.Reads() && !arg.Place.Global && inFrame[arg.Place.Root] {
			c.say("foreign", "a deferred call is given a function value that ends with the body of the loop")
			return
		}
	}
}

// outlived checks what the calls that the body of a loop puts off are lent, where the body returns. The list of the
// calls, which each of them is put into, is a variable of the function around the loop.
func (c *staleCheck) outlived(s Stmt) {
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

// toldBeside reports whether a local stands for a call that the body of a loop puts off. The function around the loop is
// told of each of these on a way of its own, and in the body one may follow another: that one of them refers to
// nothing where the calls run says nothing of the others.
func (c *staleCheck) toldBeside(local int32) bool {
	if c.f.Later == 0 || c.f.Loop || local < 0 || int(local) >= len(c.defers) {
		return false
	}
	for _, at := range c.defers[local] {
		if c.f.Blocks[at[0]].Stmts[at[1]].Mut {
			return true
		}
	}
	return false
}

// toldOf reports whether the body of a loop says of a place that the calls held by a local may refer to it.
func (c *staleCheck) toldOf(holder int32, r reach) bool {
	k := -1
	for i := 0; i < int(c.f.Captures); i++ {
		if c.f.Params[i] == r.place.Root {
			k = i
		}
	}
	if k < 0 {
		return false
	}
	for _, lead := range c.f.Lends {
		if lead.From.At != k {
			continue
		}
		if viewed := !lead.From.Self && c.p.Types.HoldsBorrow(c.f.Locals[r.place.Root].Type); viewed == crosses(r.place) && (viewed || Under(r.place, lead.From.Path)) {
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
