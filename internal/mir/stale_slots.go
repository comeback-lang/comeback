package mir

import (
	"github.com/comeback-lang/comeback/internal/types"
)

// What the pass on borrows knows of the slots in which the body of a loop over a function is handed
// the borrows that it gives another place (see Lead).
//
// In the body a slot is a dependent local, as the result of a call is that lends a place. Where the body
// starts, it refers to a place of its own kind, `p.^`, and to what the body leads it to: a turn before
// this one may have done so. What it is given has to be one of these, and is in use where the body
// returns.
//
// For the function around the loop, a call of the body writes what the body captured, and what refers
// to that is stale after it. The borrow in a slot is not, where it refers to what the body leads it to: the
// body was held to that. The StmtHeld statements after the call say where it may lead by then.

// slot reports whether a local is a borrow that the body of a loop was handed in a slot.
func (c *staleCheck) slot(local int32) bool {
	at := c.f.Locals[local]
	return at.Kind == LocalParam && at.Ref && c.p.Types.IsBorrow(at.Type)
}

// slots returns the slots of the function.
func (c *staleCheck) slots() []int32 {
	out := []int32{}
	for i := 0; i < int(c.f.Captures) && i < len(c.f.Params); i++ {
		if c.slot(c.f.Params[i]) {
			out = append(out, c.f.Params[i])
		}
	}
	return out
}

// slotsAtEntry gives the slots what they may refer to where the body starts.
func (c *staleCheck) slotsAtEntry() {
	for _, p := range c.slots() {
		c.add(&c.st[c.number[p]], reach{place: Lent(LocalPlace(p)), deep: true, any: true})
	}
	for _, lead := range c.f.Leads {
		place := lead.Root(c.f)
		if !place.Global && c.p.Types.HoldsBorrow(c.f.Locals[place.Root].Type) && !lead.From.Self {
			place = Lent(place)
		} else {
			for _, field := range lead.From.Path {
				place = Field(place, int(field))
			}
		}
		c.add(&c.st[c.number[c.f.Params[lead.Slot]]], reach{place: place, deep: true, any: true})
	}
	for _, p := range c.slots() {
		c.st[c.number[p]].many = len(c.st[c.number[p]].reach) > 1
	}
}

// strays checks what a slot was just given: the function around the loop goes on with it, so it lies in
// what the body leads the slot to.
func (c *staleCheck) strays(slot int32) {
	d := c.number[slot]
	if c.st[d].lost {
		return
	}
	for _, r := range c.st[d].reach {
		if !r.place.Global && r.place.Root == slot && crosses(r.place) {
			continue
		}
		named := false
		for _, lead := range c.f.Leads {
			from := lead.Root(c.f)
			if c.f.Params[lead.Slot] != slot || from.Global != r.place.Global || from.Root != r.place.Root {
				continue
			}
			viewed := !from.Global && c.p.Types.HoldsBorrow(c.f.Locals[from.Root].Type) && !lead.From.Self
			named = named || viewed == crosses(r.place) && (viewed || Under(r.place, lead.From.Path))
		}
		if !named {
			c.say("foreign", "the body of a loop gives a borrow a place that it does not say it does")
			return
		}
	}
}

// A ledSlot is a slot that the body of a loop leads to a place, by its number among the dependent locals.
type ledSlot struct {
	d  int32
	to []reach
}

// ledAfter returns, by block, the slots that the call at its end leads elsewhere.
func (c *staleCheck) ledAfter() [][]Holding {
	out := make([][]Holding, len(c.f.Blocks))
	bodies := false
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			bodies = bodies || s.Kind == StmtAssign && s.Rv == RvClosure && s.Func >= 0 && int(s.Func) < len(c.p.Funcs) && len(c.p.Funcs[s.Func].Leads) > 0
		}
	}
	for b, off := range c.putsOffAt() {
		out[b] = append(out[b], off...)
	}
	for b, block := range c.f.Blocks {
		for _, arg := range block.Term.Args {
			if bodies {
				out[b] = append(out[b], c.p.ledBy(c.f, arg)...)
			}
		}
	}
	return out
}

// leading returns the slots that the call at the end of the block leads elsewhere, with the places. What
// another slot held is none: the body knows nothing of which place that is.
func (c *staleCheck) leading() []ledSlot {
	out := []ledSlot{}
	for _, h := range c.led[c.block] {
		d := c.wholeDep(h.Dest)
		if d < 0 {
			continue
		}
		at := ledSlot{d: d, to: []reach{}}
		for _, y := range h.From {
			if y.Viewed && !y.Self {
				continue
			}
			place := y.Named()
			if h.Type == types.Invalid {
				place = y.Given.Value.Place // what a deferred call is lent, as it stands ahead of the loop
			}
			if made, _, ok := c.resolve(place, []Proj{}); ok {
				at.to = append(at.to, made...)
			}
		}
		out = append(out, at)
	}
	return out
}

// ledThere reports whether a dependent local is a slot that the loop which is called leads to the
// place of a reach of it.
func (c *staleCheck) ledThere(d int32, r reach) bool {
	for _, at := range c.good {
		if at.d != d {
			continue
		}
		for _, to := range at.to {
			if inside(r.place, to.place) {
				return true
			}
		}
	}
	return false
}

// onlyReads reports whether an argument is a slot whose borrow is made for reading: what it is given is
// another place, and nothing is written where it leads.
func (c *staleCheck) onlyReads(o Operand) bool {
	T := c.p.Types
	return T.Kind(o.Type) == types.KindBorrow && !T.Writes(o.Type)
}
