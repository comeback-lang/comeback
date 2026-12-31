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
	return at.Kind == LocalParam && at.Ref && c.p.Types.Kind(at.Type) == types.KindBorrow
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

// ledViews returns the variables of the function around the loop that hold a view, and to which the body gives
// something else to borrow.
func (c *staleCheck) ledViews() []int32 {
	out := []int32{}
	for _, lead := range c.f.Leads {
		if p := c.f.Params[lead.Slot]; c.p.LedView(c.f, p) {
			out = withOne(out, p)
		}
	}
	return out
}

// goingOn returns the slots and the ledViews: all that goes on past a turn with what the body gave it.
func (c *staleCheck) goingOn() []int32 {
	out := c.slots()
	for _, p := range c.ledViews() {
		out = append(out, p)
	}
	return out
}

// goingOnFrom is goingOn for a turn that ends in a block: nothing goes on where the function around the loop returns then.
func (c *staleCheck) goingOnFrom(b int) []int32 {
	if c.f.Leaves(b) {
		return []int32{}
	}
	return c.goingOn()
}

// ledBefore is the mark for what a slot leads to in a body only because it led there before the loop (see begunWith). Where
// two slots do at once, one of them to write there, the function around the loop is refused for it, which has both borrows,
// so the body leaves them alone (see changed). What a slot leads to whatever that is has no mark, and is compared.
const ledBefore = -1

// slotsAtEntry gives the slots what they may refer to where the body starts.
func (c *staleCheck) slotsAtEntry() {
	for _, p := range c.slots() {
		c.add(&c.st[c.number[p]], reach{place: Lent(LocalPlace(p)), deep: true, any: true})
		if d := c.beside[c.number[p]]; d >= 0 {
			c.add(&c.st[d], reach{place: Lent(Lent(LocalPlace(p))), deep: true, any: true})
		}
	}
	for i, lead := range c.f.Leads {
		if lead.Last {
			continue // see saysOf, and begunWith
		}
		turn, way := int32(0), int32(0)
		if c.begun && c.marks[i] {
			turn, way = ledBefore, c.f.Params[lead.Slot]+1
		}
		place := lead.Root(c.f)
		if !place.Global && c.p.Types.HoldsBorrow(c.f.Locals[place.Root].Type) && !lead.From.Self {
			place = Lent(place)
		} else {
			for _, field := range lead.From.Path {
				place = Field(place, int(field))
			}
		}
		slot := c.f.Params[lead.Slot]
		c.add(&c.st[c.number[slot]], reach{place: place, deep: true, any: true, turn: turn, way: way, behind: lead.Behind})
		if d := c.beside[c.number[slot]]; d >= 0 && c.slot(slot) {
			// What the views there borrow: of a variable that holds one, all that the variable does. What the view
			// behind the slot borrows it does by itself, with what lies in it.
			if lead.Behind {
				c.add(&c.st[d], reach{place: place, deep: true, any: true, turn: turn, way: way})
			}
			if c.slot(place.Root) || !crosses(place) && c.p.Types.HoldsBorrow(PlaceType(c.p, c.f, place)) {
				place = Lent(place)
			}
			c.add(&c.st[d], reach{place: place, deep: true, any: true, turn: turn, way: way})
		}
	}
	for _, p := range c.goingOn() {
		c.st[c.number[p]].many = len(c.st[c.number[p]].reach) > 1
	}
}

// begunWith returns the body of a loop as it is where a borrow led, before the loop, to what the body leads it to in the
// last turn alone. The body says of some that it could be begun so (Lead.Clashes), and is held to that, with what the
// turns after the first give on from there. What the function around the loop returns is empty whenever a turn
// begins (Local.Out). Beside it stands which of the leads are of that kind; there is none where the body is as it was.
func (p *Program) begunWith(f Func) (Func, []bool) {
	out, marks, is := []Lead{}, []bool{}, false
	for _, lead := range f.Leads {
		mark := lead.Last && !lead.Clashes && !f.Locals[f.Params[lead.Slot]].Out
		if mark {
			is, lead.Last = true, false
		}
		out, marks = append(out, lead), append(marks, mark)
	}
	if !is {
		return f, []bool{}
	}
	for n := -1; n != len(out); {
		n = len(out)
		for _, lead := range out {
			for _, other := range out {
				if lead.Global || other.Last || other.Slot != lead.From.At {
					continue
				}
				for _, more := range p.Onward(f, lead, other) {
					if !saidAlready(out, more) {
						out, marks = append(out, more), append(marks, true)
					}
				}
			}
		}
	}
	f.Leads = out
	f.Lends = f.LendsOnward()
	return f, marks
}

// saidAlready reports whether a list has a lead, from the first turn on where that is what the lead says.
func saidAlready(list []Lead, lead Lead) bool {
	for _, x := range list {
		same := x.Slot == lead.Slot && (x.Mut || !lead.Mut) && x.Global == lead.Global && x.From.At == lead.From.At && x.From.Self == lead.From.Self && x.Behind == lead.Behind && len(x.From.Path) == len(lead.From.Path) && (lead.Last || !x.Last)
		for i := 0; same && i < len(x.From.Path); i++ {
			same = x.From.Path[i] == lead.From.Path[i]
		}
		if same {
			return true
		}
	}
	return false
}

// begins checks the function around a loop where it makes the body of the loop. What the body writes through a slot
// before it gives the borrow there another place, it writes in what the slot leads to now: so nothing else that the body
// captured refers to that. And no slot leads now to what the body may not be begun with (see Lead.Clashes).
func (c *staleCheck) begins(s Stmt) {
	if s.Func < 0 || int(s.Func) >= len(c.p.Funcs) || !c.p.Funcs[s.Func].Loop {
		return
	}
	c.anotherLoop(s.Func)
	body, args := c.p.Funcs[s.Func], s.Passed()
	for _, slot := range body.Through {
		if int(slot) < len(args) && args[slot].Value.Reads() {
			c.throughSlot(args[slot].Value.Place)
		}
	}
	for _, arg := range args {
		c.operand(arg.Value)
	}
	for _, lead := range body.Leads {
		if !lead.Clashes || lead.Slot >= len(args) || !lead.Global && lead.From.At >= len(args) || !args[lead.Slot].Value.Reads() {
			continue
		}
		from := GlobalPlace(int32(lead.From.At))
		if !lead.Global {
			from = args[lead.From.At].Value.Place
			if !lead.From.Self && c.p.Types.HoldsBorrow(PlaceType(c.p, c.f, from)) {
				continue // what another slot led to: the body cannot say which place that is
			}
		}
		for _, field := range lead.From.Path {
			from = Field(from, int(field))
		}
		now, _, known := c.resolve(Lent(args[lead.Slot].Value.Place), []Proj{})
		places, _, fine := c.resolve(from, []Proj{})
		if !known || !fine {
			continue
		}
		for _, r := range now {
			for _, to := range places {
				if inside(r.place, to.place) && struck(to, r) {
					c.say("foreign", "a loop is begun with a borrow of a place that its body changes while it uses the borrow")
					return
				}
			}
		}
	}
}

// compared reports whether the body of a loop has compared what one of its calls writes, or lends, with a place that it led
// a borrow to (see reach.turn). The body does not know where its borrows led before the loop. It asks what each of them has
// on from there against what the calls change by themselves (see begunWith), and what a call changes by a borrow against
// what is held by the same one. The rest is compared by the function around the loop, which knows the places.
func (c *staleCheck) compared(t reach, r reach) bool {
	if t.turn == 0 || t.turn != r.turn {
		return false
	}
	if t.turn == ledBefore || r.way == 0 {
		return true
	}
	return c.runs && (r.way < 0 && t.way == 0 || t.way == r.way || t.way == -r.way)
}

// wayOf returns the way of a place that the body of a loop leads something to, or lends a call (see reach.way): 0 unless
// it is what a slot, or a view, led to when the loop began.
func (c *staleCheck) wayOf(place Place, turn int32) int32 {
	if turn == 0 || place.Global || !crosses(place) || !c.p.Types.HoldsBorrow(c.f.Locals[place.Root].Type) {
		return 0
	}
	return place.Root + 1
}

// saidTo marks the places that the body of a loop leads something to, or lends a call, as a statement of the function around
// the loop says it. What a slot was given by the body itself was not there when the loop began.
func (c *staleCheck) saidTo(places []reach, turn int32, way int32) {
	for i, r := range places {
		if way == 0 || turn != r.turn || r.way != 0 {
			places[i].turn, places[i].way = turn, way
		}
	}
}

// fromBefore marks what a slot, or a view, led to before the loop, where the statement says that the body leads it to such
// a place too. The body knew from its start that it may lead there (see slotsAtEntry, and begunWith for the last turn), so
// it has compared that with its calls as well, turn for turn (see undoes). Where the body could not be begun so, the
// function around the loop was asked where it makes the body (see begins).
func (c *staleCheck) fromBefore(s Stmt, made []reach, turn int32) {
	d := c.wholeDep(s.Dest)
	if said := c.saidBy[[2]int{c.block, c.stmt}]; turn == 0 || c.wayOf(s.Base, turn) != 0 || said.Slot < 0 || c.p.Funcs[said.Body].clashesUnseen(c.p, said.Slot) {
		return
	}
	list := []reach{}
	for _, r := range c.st[d].reach {
		for _, to := range made {
			if r.turn == 0 && inside(r.place, to.place) {
				r.turn, r.way = turn, -s.Dest.Root-1
			}
		}
		list = append(list, r)
	}
	c.st[d].reach = list
}

// clashesUnseen reports whether the body of a loop could not be begun with a slot at what another slot led to: nobody can
// say which place that is.
func (f Func) clashesUnseen(p Program, slot int) bool {
	for _, lead := range f.Leads {
		if lead.Slot == slot && lead.Clashes && !lead.Global && !lead.From.Self && p.Types.HoldsBorrow(f.Locals[f.Params[lead.From.At]].Type) {
			return true
		}
	}
	return false
}

// throughSlot marks stale what refers to a place that a slot leads to, since the body writes through it.
// Of a view that is a field, and never what the view borrows.
func (c *staleCheck) throughSlot(slot Place) {
	targets, through, ok := c.resolve(Lent(slot), []Proj{})
	if !ok {
		c.unequal(-1)
		return
	}
	c.changed(reaches{reach: c.ofViews(Lent(slot), targets), none: c.nothing(through)}, through, c.wholeDep(slot))
}

// ofViews returns the places that a place of the program names where it is what a borrow of a view leads
// to. The borrow refers to what the view borrows as well, such as bytes, which have no view in them.
func (c *staleCheck) ofViews(place Place, places []reach) []reach {
	if place.Global || len(place.Proj) != 1 || place.Proj[0].Kind != ProjLent || !c.lendsViews(place.Root) {
		return places
	}
	kept := []reach{}
	for _, r := range places {
		if !r.behind && c.mayBe(r.place, c.lentType(place.Root)) {
			kept = append(kept, r)
		}
	}
	return kept
}

// lentType returns the type of the place that the borrow in a local leads to.
func (c *staleCheck) lentType(local int32) types.Type {
	return c.p.Types.Elem(c.p.Types.Borrowed(c.f.Locals[local].Type))
}

// mayBe reports whether a borrow of a view, of the given type or of any one, may lead to a place, or into it. Where the place
// is all that a view borrows, or an element of that, it has the type of the view itself, and what is there may be bytes alone.
func (c *staleCheck) mayBe(place Place, view types.Type) bool {
	n := len(place.Proj)
	for n > 0 && place.Proj[n-1].Kind == ProjIndex {
		n--
	}
	if n > 0 && place.Proj[n-1].Kind == ProjLent {
		kept := []Proj{}
		kept = append(kept, place.Proj[:n-1]...)
		of := place
		of.Proj = kept
		if t := PlaceType(c.p, c.f, of); c.p.Types.Borrowed(t) == types.Invalid && c.p.Types.HoldsBorrow(t) {
			return c.p.Types.MayLend(t, view, false)
		}
	}
	return c.p.Types.MayLend(PlaceType(c.p, c.f, place), view, true)
}

// strays checks what a slot was just given: the function around the loop goes on with it, so it lies in
// what the body leads the slot to.
func (c *staleCheck) strays(slot int32) {
	first, second := c.put(slot)
	if c.st[first].lost || second >= 0 && c.st[second].lost {
		return
	}
	places, views := c.st[first].reach, []reach{}
	if second >= 0 {
		views = c.st[second].reach
	}
	apart := second >= 0
	for _, r := range places {
		if !c.saysOf(slot, r, !apart || r.behind || givenUp(r) || !c.mayBe(r.place, c.lentType(slot))) {
			c.say("foreign", "the body of a loop gives a borrow a place that it does not say it does")
			return
		}
	}
	for _, r := range views {
		// What a view borrows behind another slot goes with the place of that view, and so does what a view borrowed when
		// the turn began that the slot is led to.
		if !c.behindLed(r.place) && !c.saysBehind(slot, r) && !c.goesWithView(slot, r) {
			c.say("foreign", "the body of a loop gives a borrow of a view that borrows what it does not say")
			return
		}
	}
}

// leftWith checks, where a turn ends, that no variable of the function around the loop goes on with what the view borrowed
// behind a slot, nor what that function returns, whichever way they were given it.
func (c *staleCheck) leftWith() {
	for _, p := range c.f.Params[:c.f.Captures] {
		d := c.number[p]
		if d < 0 || !c.p.LedView(c.f, p) || c.st[d].lost {
			continue
		}
		for _, r := range c.st[d].reach {
			if c.behindLed(r.place) {
				c.say("foreign", "a turn of a loop ends with a variable that holds what a view borrowed behind a slot")
				return
			}
		}
	}
}

// put returns the dependent locals, by their numbers, that say what a slot was just given: where it leads, and, or -1, what
// the views there borrow. The two are told apart where the borrow is one of what a variable of the body leads to, as it is
// at the end of a turn. Elsewhere the slot itself has both. A variable that holds a view has only what the view borrows: to give
// it the view behind a borrow is to copy that.
func (c *staleCheck) put(slot int32) (int32, int32) {
	if !c.slot(slot) {
		return c.number[slot], -1
	}
	from := c.f.Blocks[c.block].Stmts[c.stmt].A.Place
	for i := c.stmt - 1; i >= 0 && !from.Global && len(from.Proj) == 0; i-- {
		made := c.f.Blocks[c.block].Stmts[i]
		if made.Dest.Global || made.Dest.Root != from.Root {
			continue
		}
		if made.Kind != StmtBorrow || len(made.Dest.Proj) > 0 || made.Base.Global {
			break
		}
		d := c.number[made.Base.Root]
		if d < 0 || c.beside[d] < 0 || c.f.Locals[made.Base.Root].Kind == LocalParam {
			break
		}
		if crosses(made.Base) {
			return c.beside[d], -1
		}
		return d, c.beside[d]
	}
	return c.number[slot], -1
}

// behindLed reports whether a place is what the view borrowed to which a slot led when the turn began. The body does not know
// which view that is, and can say of it to nobody that something else refers to that as well.
func (c *staleCheck) behindLed(place Place) bool {
	return !place.Global && c.slot(place.Root) && crossings(place) > 1
}

// saidHere reports whether what the body says of a slot holds of the statement that the pass is at. A lead of the last turn
// says nothing of a statement behind which another turn may come, and one for the ways on which the function around the
// loop returns nothing of a statement behind which that function may go on.
func (c *staleCheck) saidHere(lead Lead, slot int32) bool {
	return !(lead.Last && c.f.GoesOnWith(c.block, c.stmt, slot)) && (!lead.Returns || c.f.LeavesOnly(c.block))
}

// saysOf reports whether a place is what a slot, or a variable that holds a view, led to when the loop began, or
// one that the body of the loop says it leads that to. With views a place counts that the view borrows to which the slot is led.
func (c *staleCheck) saysOf(slot int32, r reach, views bool) bool {
	if c.begun {
		return true // asked before, of the body as it is: here more of the slots lead there (see begunWith)
	}
	if c.behindLed(r.place) {
		return false
	}
	if !r.place.Global && r.place.Root == slot && (crosses(r.place) || givenUp(r)) {
		return true
	}
	for _, lead := range c.f.Leads {
		from := lead.Root(c.f)
		if c.f.Params[lead.Slot] != slot || from.Global != r.place.Global || from.Root != r.place.Root || lead.Behind && !views && !c.p.NeverThere(c.f, lead) || !c.saidHere(lead, slot) {
			continue
		}
		if fitsSource(r, !from.Global && c.p.Types.HoldsBorrow(c.f.Locals[from.Root].Type) && !lead.From.Self, lead.From.Path) {
			return true
		}
	}
	return false
}

// saysBehind is saysOf for what the view borrows to which a slot is led.
func (c *staleCheck) saysBehind(slot int32, r reach) bool {
	if c.begun || crosses(r.place) {
		return c.saysOf(slot, r, true) // what lies further on goes with the place where it was found
	}
	if givenUp(r) && c.saysOf(slot, r, true) {
		return true // it may lie further on
	}
	for _, lead := range c.f.Leads {
		if from := lead.Root(c.f); lead.Behind && c.f.Params[lead.Slot] == slot && from.Global == r.place.Global && from.Root == r.place.Root && mayLie(r, lead.From.Path) && c.saidHere(lead, slot) {
			return true
		}
	}
	return false
}

// goesWithView reports whether a place is what a view borrows that the body of a loop says it leads a slot to.
func (c *staleCheck) goesWithView(slot int32, r reach) bool {
	if r.place.Global || crossings(r.place) > 1 || !crosses(r.place) && !givenUp(r) {
		return false
	}
	for _, lead := range c.f.Leads {
		if from := lead.Root(c.f); c.f.Params[lead.Slot] == slot && lead.From.Self && !from.Global && from.Root == r.place.Root && mayLie(r, lead.From.Path) && c.saidHere(lead, slot) {
			return true
		}
	}
	return false
}

// fitsSource reports whether a place lies in what a source names of its variable: what the view there borrows, where viewed is
// set, and else the part of the variable that the fields lead to. Of a place that was given up only the first steps are known, so
// it counts where it may lie there.
func fitsSource(r reach, viewed bool, path []int32) bool {
	if viewed {
		return crosses(r.place) || givenUp(r)
	}
	return !crosses(r.place) && mayLie(r, path)
}

// givenUp reports whether a place is a part, which one the pass does not know, of what its steps lead to.
func givenUp(r reach) bool {
	return r.deep && !r.any
}

// mayLie is Under for a place that may have been given up.
func mayLie(r reach, path []int32) bool {
	if n := len(r.place.Proj); givenUp(r) && n < len(path) {
		return Under(r.place, path[:n])
	}
	return Under(r.place, path)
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

// inSlot reports whether argument j of the function value that is made hands the body of a loop a borrow in a slot.
func (c *staleCheck) inSlot(j int) bool {
	if c.making == 0 || int(c.making) > len(c.p.Funcs) || j >= int(c.p.Funcs[c.making-1].Captures) {
		return false
	}
	body := c.p.Funcs[c.making-1]
	at := body.Locals[body.Params[j]]
	return body.Loop && at.Ref && c.p.Types.Kind(at.Type) == types.KindBorrow
}

// ledThen reports whether argument j of the function value that is made is a view which the body of a loop gives something
// else to borrow, and all that it borrows now of argument i, which the body writes, is what the body says it
// gives it. So the body knows from its start that the view may borrow that, and is held to it. The same goes for the view that
// the borrow in a slot leads to: where the borrow itself leads is asked where the loop begins (see begins).
func (c *staleCheck) ledThen(args []Arg, i int, j int) bool {
	if c.making == 0 || int(c.making) > len(c.p.Funcs) {
		return false
	}
	body := c.p.Funcs[c.making-1]
	behind := Lent(args[j].Value.Place)
	if c.inSlot(j) {
		behind = Lent(behind)
	} else if j >= int(body.Captures) || !c.p.LedView(body, body.Params[j]) {
		return false
	}
	made, _, ok := c.resolve(behind, []Proj{})
	given, _, fine := c.resolve(args[i].Value.Place, []Proj{})
	if !ok || !fine {
		return false
	}
	said := []reach{}
	for _, lead := range body.Leads {
		if lead.Slot != j || lead.Global || lead.From.At != i || lead.Last && lead.Clashes {
			continue
		}
		place := args[i].Value.Place
		for _, field := range lead.From.Path {
			place = Field(place, int(field))
		}
		if !lead.From.Self && c.p.Types.HoldsBorrow(body.Locals[body.Params[lead.From.At]].Type) {
			place = Lent(place) // what the variable borrows, and nothing of its own
		}
		if to, _, known := c.resolve(place, []Proj{}); known {
			said = append(said, to...)
		}
	}
	for _, r := range made {
		one := reaches{reach: []reach{r}}
		if _, met := meeting(one, reaches{reach: given}); !met {
			continue
		}
		covered := false
		for _, to := range said {
			covered = covered || inside(r.place, to.place)
		}
		if !covered {
			return false
		}
	}
	return true
}

// waitedFor reports whether a deferred call waits that reaches a variable where it is.
func (c *staleCheck) waitedFor(local int32) bool {
	for d, holder := range c.deps {
		if int(holder) >= len(c.defers) || len(c.defers[holder]) == 0 {
			continue
		}
		for _, r := range c.st[d].reach {
			if !r.place.Global && r.place.Root == local && !crosses(r.place) {
				return true
			}
		}
	}
	return false
}

// panicked follows the way of a panic out of a loop whose body gives something else to borrow to a view that a deferred
// call waits for. There the body may have changed what the view borrows, or what a turn before gave it, and not have
// given it the next value yet: the view refers to all of that, and what the loop writes is excused for no such
// view. It reports whether the loop is one. Of a call that the body puts off itself the body sees to that.
func (c *staleCheck) panicked(t Term, captures int, edge func(to int32)) bool {
	good, slots, views := c.good, []ledSlot{}, []ledSlot{}
	for _, at := range good {
		if c.view(c.deps[at.d]) && c.waitedFor(c.deps[at.d]) {
			views = append(views, at)
		} else {
			slots = append(slots, at)
		}
	}
	if t.Unwind == 0 || len(views) == 0 {
		return false
	}
	before, equal := []reaches{}, []int32{}
	for _, have := range c.st {
		before = append(before, c.copied(have))
	}
	equal = append(equal, c.equal...)
	for _, at := range views {
		c.alsoAt(at.d, at.to, -1, true)
	}
	c.good = slots
	c.callWrites(t, captures)
	edge(t.Unwind)
	c.good, c.equal = good, equal
	for d, have := range before {
		c.st[d] = have
	}
	return true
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
