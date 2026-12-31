package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// What the pass on borrows knows of views. A local that holds a view is a dependent local,
// and what it refers to is what the view borrows. Its fields are storage of its own, and a
// place in that storage starts at the local as at any owner: only past the step to what a
// borrow leads to (ProjLent) does it start at what the view refers to.
//
// A local that refers to a place which holds a view, as `n := &l.next` makes one, is two
// dependent locals for the pass: the one refers to the place of the view, and the other,
// beside it, to what the view there borrows. What is stored in the view through such a
// borrow is added to both, and to the view. So is a local whose value is a borrow of such a
// place, as the window is that a call lends: there the one refers to all of it, and the other
// is what a copy of a view found there has.
//
// Of a view that the caller gave the pass knows no place that it borrows. It starts with a
// place of its own kind, `p.^`: everything that p borrows.

// view reports whether a local has the type of a view, or of a value that may hold one.
func (c *staleCheck) view(local int32) bool {
	t := c.f.Locals[local].Type
	return c.p.Types.HoldsBorrow(t) && !c.p.Types.IsBorrow(t)
}

// refersToViews reports whether a local stands for a place that holds a view, or is a
// window of some.
func (c *staleCheck) refersToViews(local int32) bool {
	at := c.f.Locals[local]
	return at.Kind != LocalParam && (at.Ref || at.Dependent) && c.view(local)
}

// lendsViews reports whether the value of a local is a borrow of a place that holds views.
func (c *staleCheck) lendsViews(local int32) bool {
	b := c.p.Types.Borrowed(c.f.Locals[local].Type)
	return b != types.Invalid && c.p.Types.HoldsBorrow(c.p.Types.Elem(b))
}

// owner reports whether a place is the whole of a local that holds a view and has it itself.
// What the view has storage for goes with it when it is moved.
func (c *staleCheck) owner(place Place) bool {
	return !place.Global && len(place.Proj) == 0 && c.view(place.Root) && !c.refersToViews(place.Root)
}

// aside is what the views at a place borrow, for a local that is given a borrow of the place.
type aside struct {
	made    []reach
	through int32
	ok      bool
}

// viewsAt returns what the views at a place borrow, where the local is to refer to it too: it
// refers to the place, or its value is a borrow of it.
func (c *staleCheck) viewsAt(local int32, place Place) aside {
	if c.beside[c.number[local]] < 0 {
		return aside{made: []reach{}, through: -1, ok: true}
	}
	made, through, ok := c.resolve(Lent(place), []Proj{})
	return aside{made: made, through: through, ok: ok}
}

// withViews gives a local, which has just been given a borrow of a place, what the views at
// the place borrow: beside the place, and where its value is a borrow among what it borrows
// as well. Such a value goes into views that are followed no further, so what is reached
// there may be any part.
func (c *staleCheck) withViews(local int32, more aside) {
	beside := c.beside[c.number[local]]
	if beside < 0 {
		return
	}
	c.bindAt(beside, more.made, more.through, more.ok, false)
	c.st[beside].many = more.through >= 0 && c.st[more.through].many
	if c.lendsViews(local) && (len(more.made) > 0 || !more.ok) {
		c.also(local, behindViews(anyPart(more.made)), more.through, more.ok)
	}
}

// behindViews marks places as what the views borrow to which a borrow leads (see reach.behind).
func behindViews(made []reach) []reach {
	out := []reach{}
	for _, r := range made {
		r.behind = true
		out = append(out, r)
	}
	return out
}

// besideAll is withViews for a local whose value is a borrow, where nothing says which of the
// places that it leads to are those that the views there borrow: they may be any of them.
func (c *staleCheck) besideAll(local int32) {
	if beside := c.beside[c.number[local]]; beside >= 0 && c.lendsViews(local) {
		made, through, ok := c.resolve(Lent(LocalPlace(local)), []Proj{})
		c.bindAt(beside, anyPart(made), through, ok, false)
		c.st[beside].many = true
	}
}

// everyValue is the part of what each of several values may borrow that a local has together: the
// call that yields them has one clause for all of them.
const everyValue = -1

// forPart says of what a call lends to a local which value borrows it, where the local has several
// together: the one that part names, or, where it is 0, any of them.
func (c *staleCheck) forPart(local int32, made []reach, part int32) []reach {
	if Together(c.p.Types, c.f.Locals[local].Type) == types.Invalid {
		return made
	}
	if part == 0 {
		part = everyValue
	}
	out := []reach{}
	for _, r := range made {
		r.part = part
		out = append(out, r)
	}
	return out
}

// viewed reports whether the bits at a place are a view.
func (c *staleCheck) viewed(place Place) bool {
	if place.Global || !c.view(place.Root) || crosses(place) {
		return false
	}
	t := PlaceType(c.p, c.f, place)
	return c.p.Types.HoldsBorrow(t) && !c.p.Types.IsBorrow(t)
}

// crosses reports whether a place lies past a step to what a borrow leads to.
func crosses(place Place) bool {
	return crossings(place) > 0
}

// crossings returns how many steps of a place go to what a borrow leads to. Behind a borrow of a view the first goes to
// the view, and the second to what the view borrows.
func crossings(place Place) int {
	n := 0
	for _, step := range place.Proj {
		if step.Kind == ProjLent {
			n++
		}
	}
	return n
}

// lentAtEntry gives the view parameters what the caller gave them to borrow.
func (c *staleCheck) lentAtEntry() {
	for _, p := range c.f.Params {
		if d := c.number[p]; d >= 0 && c.view(p) {
			c.st[d].reach = append(c.st[d].reach, reach{place: Lent(LocalPlace(p)), deep: true, any: true})
		}
	}
}

// anyPart makes of the places that a call was lent what its result refers to: a part of each,
// whichever.
func anyPart(made []reach) []reach {
	out := []reach{}
	for _, r := range made {
		// Of a place that was not followed to its end the pass does not know enough to
		// say so.
		r.any = !r.deep || r.any
		r.deep = true
		if tail, short := further(r.tail, []Proj{{Kind: ProjLent}}); short {
			r.tail = tail
		} else {
			r.made, r.tail = []stand{}, []Proj{}
		}
		r.made, r.tail = trimmed(r.made, r.tail)
		out = append(out, r)
	}
	return out
}

// behind returns what the borrows in an operand lead to.
func (c *staleCheck) behind(o Operand) ([]reach, int32, bool) {
	if !o.Reads() || !c.p.Types.HoldsBorrow(o.Type) {
		return []reach{}, -1, true
	}
	return c.resolve(Lent(o.Place), []Proj{})
}

// give adds to what the view at a place refers to, and to what every local that refers to
// the view does, what is stored there.
func (c *staleCheck) give(place Place, made []reach, through int32, ok bool) {
	d := c.dep(place)
	if d < 0 {
		c.say("foreign", "a place that belongs to no view is given a borrow")
		return
	}
	if c.holder(place) {
		c.given(place.Root, made, through, ok)
		return
	}
	if c.beside[d] < 0 {
		c.say("foreign", "a place that belongs to no view is given a borrow")
		return
	}
	to := []int32{}
	for _, r := range c.st[d].reach {
		if r.place.Global || !c.holder(r.place) {
			c.say("foreign", "a place that belongs to no view is given a borrow")
			return
		}
		to = append(to, r.place.Root)
	}
	if FromItself(c.p, c.f, c.block, c.stmt, place.Root) {
		return // the view has that already
	}
	for _, local := range to {
		c.given(local, made, through, ok)
	}
	c.alsoAt(c.beside[d], made, through, ok)
	// The borrows that this one was made from lead to the view as well, where they stand as they stood then.
	for _, from := range c.st[d].from {
		if from < 0 || c.beside[from] < 0 {
			continue // it was given another place since, or leads to no view
		}
		for _, r := range c.st[d].reach {
			if byWayOf(r.made, from) {
				c.alsoAt(c.beside[from], made, through, ok)
				break
			}
		}
	}
}

// given adds to what a local that holds a view refers to. A view of the caller is given
// nothing that it does not borrow already: nothing tells the caller of it. The body of a loop says of
// a view of the function around the loop what it gives it (see Lead).
func (c *staleCheck) given(local int32, made []reach, through int32, ok bool) {
	callers := c.f.Locals[local].Ref
	if c.p.LedView(c.f, local) {
		for _, r := range made {
			if !c.saysOf(local, r, true) {
				c.say("foreign", "the body of a loop gives a view something to borrow that it does not say it does")
				return
			}
		}
		callers = false
	}
	for _, r := range made {
		if !r.place.Global && r.place.Root == local && !crosses(r.place) {
			c.say("itself", "_"+strconv.Itoa(int(local))+" is given a borrow of its own storage")
			return
		}
		if callers && (r.place.Global || r.place.Root != local) {
			c.say("foreign", "_"+strconv.Itoa(int(local))+", a view of the caller, is given a borrow of a place that it does not borrow already")
			return
		}
	}
	if !callers {
		c.alsoAt(c.number[local], made, through, ok)
		if c.lendsViews(local) {
			c.alsoAt(c.beside[c.number[local]], made, through, ok)
		}
	}
}

// itself checks a view that is given another value as a whole: none of what the value refers
// to is a part of the view as it was, whose storage the value now has.
func (c *staleCheck) itself(local int32, made []reach) {
	if !c.view(local) || c.refersToViews(local) {
		return
	}
	for _, r := range made {
		if !r.place.Global && r.place.Root == local && !crosses(r.place) {
			c.say("itself", "_"+strconv.Itoa(int(local))+" is given a borrow of its own storage")
			return
		}
	}
}

// store gives the view at a place what the operands of an assignment to it borrow.
func (c *staleCheck) store(place Place, operands []Operand) {
	if place.Global || !c.p.Types.HoldsBorrow(PlaceType(c.p, c.f, place)) || !c.view(place.Root) {
		return
	}
	for _, o := range operands {
		if made, through, ok := c.behind(o); len(made) > 0 || !ok {
			c.give(place, made, through, ok)
		}
	}
}

// assigned checks the place that a statement gives a value: a local that it is reached
// through still refers to something that is there. What a view held in a field that gets a
// new value is not asked for.
func (c *staleCheck) assigned(place Place) {
	d := c.dep(place)
	if d < 0 || c.holder(place) && !crosses(place) {
		return
	}
	c.fresh(d, place)
}

// viewsWait checks that no deferred call writes what a view borrows that a call reaches
// where it is, and that may still wait to run by then, or is the same call. args has the
// locals of the `defer` statements. What the view borrows is what it does now: it may have
// been given that after the call was held back.
func (c *staleCheck) viewsWait(args []Operand) {
	for _, y := range args {
		if !y.Reads() || c.wholeDep(y.Place) < 0 {
			continue
		}
		for _, kept := range c.st[c.wholeDep(y.Place)].reach {
			if !kept.keep || !c.holder(kept.place) || !c.viewed(kept.place) {
				continue
			}
			view := c.st[c.number[kept.place.Root]]
			for _, x := range args {
				if !x.Reads() || c.wholeDep(x.Place) < 0 || x.Place.Root != y.Place.Root && !c.deferredBefore(y.Place.Root, x.Place.Root) {
					continue
				}
				writer := c.st[c.wholeDep(x.Place)]
				for _, w := range writer.reach {
					for _, r := range view.reach {
						c.work++
						if w.writes && struck(w, r) && onOneWay(w, writer, r, view) {
							c.say("deferred view", "a deferred call writes what a view borrows that a deferred call reaches")
						}
					}
				}
			}
		}
	}
}

// keptThere reports whether a deferred call is given a view where it is: a variable, or a
// field of one.
func (c *staleCheck) keptThere(arg Arg) bool {
	if arg.Pass != PassRef && arg.Pass != PassInout || !arg.Value.Reads() || !c.viewed(arg.Value.Place) {
		return false
	}
	_, through, _ := c.resolve(arg.Value.Place, []Proj{})
	return through < 0 && c.steady(arg.Value.Place)
}

// keptViews checks the views that the deferred calls of a local reach where they are: what
// they borrow has to be there when the calls run.
func (c *staleCheck) keptViews(place Place) {
	d := c.wholeDep(place)
	if d < 0 {
		return
	}
	for _, r := range c.st[d].reach {
		if (r.keep || r.by != 0) && c.holder(r.place) && c.viewed(r.place) && among(c.st[d].spoiled, c.number[r.place.Root]) {
			c.fresh(c.number[r.place.Root], r.place)
		}
	}
}

// spoil notes that something a view borrows was changed by a write to one of several places,
// for every deferred call that waits here and was given the view where it is. A call that was
// given a borrow which leads into the view, to an element of a list say, finds there what the
// borrow knows: another element may borrow more.
func (c *staleCheck) spoil(view int32, targets reaches) {
	for _, d := range c.waiters[view] {
		for _, r := range c.st[d].reach {
			if (r.keep || r.by != 0) && !r.place.Global && c.number[r.place.Root] == view && !c.sparedBehind(r, targets) {
				c.st[d].spoiled = withOne(c.st[d].spoiled, view)
				break
			}
		}
	}
}

// sparedBehind reports whether a write leaves good what the view borrows that a deferred call
// reaches through a borrow: the borrow leads where it led, and nothing that the view behind it
// borrows was changed, by this write or before. Of no places nothing is known.
func (c *staleCheck) sparedBehind(r reach, targets reaches) bool {
	if len(targets.reach) == 0 || r.by == 0 || r.back != 0 || c.beside[r.by-1] < 0 {
		return false
	}
	behind := c.st[c.beside[r.by-1]]
	if behind.stale != 0 || behind.lost || behind.blind {
		return false
	}
	for _, t := range targets.reach {
		for _, q := range behind.reach {
			c.work++
			if struck(t, q) {
				return false
			}
		}
	}
	return true
}

// renewed notes that a view got a new value, which a deferred call that was given the view
// where it is will find there.
func (c *staleCheck) renewed(view int32) {
	for _, d := range c.waiters[view] {
		c.st[d].spoiled = withoutOne(c.st[d].spoiled, view)
	}
}

// waitsFor returns the views that a deferred call of the function may reach where they are,
// and beside each of them the local of the `defer` statement, by its number, or -1. A
// function value that is deferred may be any literal of the function, so it is taken to
// reach every view that one of them is given.
func (c *staleCheck) waitsFor() ([]int32, []int32) {
	views, waiters := []int32{}, []int32{}
	given := c.viewsGiven(RvClosure)
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvDefer {
				continue
			}
			for _, arg := range s.Passed() {
				reached := []int32{}
				if c.givenView(arg) {
					reached = append(reached, arg.Value.Place.Root)
				}
				if arg.Value.Reads() && c.p.Types.Under(arg.Value.Type) == types.KindFunc {
					reached = append(reached, given...)
				}
				for _, view := range c.standFor(reached) {
					views = append(views, view)
					waiters = append(waiters, c.wholeDep(s.Dest))
				}
			}
		}
	}
	return views, waiters
}

// standFor adds to the views that a deferred call reaches those that a borrow among them may
// lead to, which is any view of the function.
func (c *staleCheck) standFor(reached []int32) []int32 {
	out := reached
	for _, view := range reached {
		if !c.refersToViews(view) {
			continue
		}
		for _, d := range c.deps {
			if c.view(d) && !c.refersToViews(d) {
				out = withOne(out, d)
			}
		}
		break
	}
	return out
}

// viewsGiven returns the views that the statements of a kind are given where they are.
func (c *staleCheck) viewsGiven(kind RvalueKind) []int32 {
	views := []int32{}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != kind {
				continue
			}
			for _, arg := range s.Passed() {
				if c.givenView(arg) {
					views = withOne(views, arg.Value.Place.Root)
				}
			}
		}
	}
	return views
}

// givenView reports whether an argument is a view that a function reaches where it is.
func (c *staleCheck) givenView(arg Arg) bool {
	return (arg.Pass == PassRef || arg.Pass == PassInout) && arg.Value.Reads() && c.viewed(arg.Value.Place)
}

// reachesBehind reports whether an argument of a call is a view that borrows from a place
// another argument is given to write.
func (c *staleCheck) reachesBehind(written Place, more []Proj, other Operand) bool {
	if !other.Reads() || !c.viewed(other.Place) {
		return false
	}
	_, found := c.overlap(written, more, Lent(other.Place))
	return found
}

// sharesBehind is reachesBehind for the places that a function value writes when it is
// called.
func (c *staleCheck) sharesBehind(written reaches, other Operand) bool {
	if !other.Reads() || !c.viewed(other.Place) {
		return false
	}
	_, found := c.shares(written, Lent(other.Place))
	return found
}
