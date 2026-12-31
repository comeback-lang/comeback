package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// What a path may be at one point of a function. The states of the ways that lead to
// the point are joined, so a path can be several at once: one that holds a value on
// one way and was moved from on another is `holds|empty`, and that is enough to refuse
// a use of it.
const (
	holds uint8 = 1 // it holds a value
	empty uint8 = 2 // it holds none: it was never given one, or it was moved from
	ended uint8 = 4 // its storage ended with the scope that declared it
)

// noSite is the site of a path that no move emptied.
const noSite = int32(1<<31 - 1)

// A site is one operand that moves a value out of a place.
type site struct {
	block int32
	stmt  int32 // the statement, or -1 for the terminator
	place mir.Place
	span  source.Span
}

// state is what is known of every path at one point: what it may be, and the first
// site whose move may have emptied it.
type state struct {
	bits []uint8
	from []int32
}

func (st state) clone() state {
	out := state{bits: []uint8{}, from: []int32{}}
	out.bits = append(out.bits, st.bits...)
	out.from = append(out.from, st.from...)
	return out
}

// Facts is what the analysis of values knows of one function: the state of every path
// where each block starts. Drop elaboration reads it to find what an owner still holds
// where it dies.
type Facts struct {
	p       mir.Program
	f       mir.Func
	paths   paths
	tracked []bool  // by local: it owns what it holds
	sites   []site  // every move of the function, in the order of the blocks
	first   []int32 // by block: its first site
	in      []state // by block
	reached []bool  // by block
}

// how says what a statement does with a place it uses.
type how uint8

const (
	howRead   how = iota // reads it, lends it or borrows it
	howMove              // moves the value out
	howReturn            // returns it: a result
	howPart              // assigns a part of it
)

// problem is a use of a place that may hold no value.
type problem struct {
	at    int32     // the path that may hold none
	block int32     // where the use is
	place mir.Place // the place that is used
	span  source.Span
	how   how
	bits  uint8
	from  int32 // the site that emptied the path, or noSite
	here  int32 // when the use is a move: its own site; -1 otherwise
}

// flow walks one block with the state of its paths.
type flow struct {
	facts   Facts
	st      state
	block   int32
	stmt    int32
	next    int32     // the site of the next move
	collect bool      // false while the states are still being found
	found   []problem // with collect: the uses of places that may hold no value
	// With record, the states the walk went through: before each statement and the
	// terminator, between what each of them reads and what it stores, and where a
	// terminator that yields continues.
	record bool
	before [][]uint8
	mid    [][]uint8
	then   []uint8
}

// snapshot returns a copy of the states of the paths as they are now.
func (fl *flow) snapshot() []uint8 {
	out := []uint8{}
	out = append(out, fl.st.bits...)
	return out
}

// analyze finds the state of every path where each block of a function starts.
func analyze(p mir.Program, f mir.Func) Facts {
	facts := Facts{p: p, f: f, paths: collect(f), tracked: []bool{}, sites: []site{}, first: []int32{}, in: []state{}, reached: []bool{}}
	for _, local := range f.Locals {
		facts.tracked = append(facts.tracked, !local.Dependent && !local.Ref)
	}
	// The sites, in the order the walk below meets them.
	for i, b := range f.Blocks {
		facts.first = append(facts.first, int32(len(facts.sites)))
		note := func(o mir.Operand, stmt int, span source.Span) {
			if o.Kind != mir.OperandMove {
				return
			}
			if o.Span.End > o.Span.Start {
				span = o.Span
			}
			facts.sites = append(facts.sites, site{block: int32(i), stmt: int32(stmt), place: o.Place, span: span})
		}
		for j, s := range b.Stmts {
			note(s.A, j, s.Span)
			note(s.B, j, s.Span)
			for _, arg := range s.Args {
				note(arg, j, s.Span)
			}
		}
		t := b.Term
		note(t.A, -1, t.Span)
		note(t.X, -1, t.Span)
		note(t.Y, -1, t.Span)
		for _, arg := range t.Args {
			note(arg.Value, -1, t.Span)
		}
	}
	count := len(facts.paths.list)
	start := state{bits: []uint8{}, from: []int32{}}
	for i := 0; i < count; i++ {
		start.bits = append(start.bits, empty)
		start.from = append(start.from, noSite)
	}
	for range f.Blocks {
		facts.in = append(facts.in, state{bits: make([]uint8, count), from: start.clone().from})
		facts.reached = append(facts.reached, false)
	}
	// Where the function starts, the parameters hold the values of the caller, and
	// nothing else holds one.
	facts.in[0] = start.clone()
	for _, param := range f.Params {
		facts.each(param, func(k int32) {
			facts.in[0].bits[k] = holds
		})
	}
	facts.reached[0] = true
	for changed := true; changed; {
		changed = false
		for i := range f.Blocks {
			if !facts.reached[i] {
				continue
			}
			fl := &flow{facts: facts, st: facts.in[i].clone(), block: int32(i), next: facts.first[i], found: []problem{}}
			fl.walk(func(to int32, st state) {
				if facts.join(to, st) {
					changed = true
				}
			})
		}
	}
	return facts
}

// join adds the state of one way into a block to what is known where it starts, and
// reports whether that changed anything.
func (facts *Facts) join(to int32, st state) bool {
	changed := !facts.reached[to]
	facts.reached[to] = true
	in := facts.in[to]
	for k := range st.bits {
		if merged := in.bits[k] | st.bits[k]; merged != in.bits[k] {
			in.bits[k] = merged
			changed = true
		}
		if st.from[k] < in.from[k] {
			in.from[k] = st.from[k]
			changed = true
		}
	}
	return changed
}

// each calls do for a path and every part of it that has a path of its own.
func (facts *Facts) each(at int32, do func(k int32)) {
	do(at)
	for _, k := range facts.paths.list[at].kids {
		facts.each(k, do)
	}
}

// owned reports whether a place is one the analysis follows: in a local that owns what
// it holds. What a borrow reaches is the loan checker's to watch, and a package
// variable holds a value from before `main` on.
func (fl *flow) owned(place mir.Place) bool {
	return !place.Global && fl.facts.tracked[place.Root]
}

// missing returns the first path at or under at that may hold no value, or -1.
func (fl *flow) missing(at int32, under bool) int32 {
	if fl.st.bits[at]&(empty|ended) != 0 {
		return at
	}
	if !under {
		return -1
	}
	for _, k := range fl.facts.paths.list[at].kids {
		if found := fl.missing(k, true); found >= 0 {
			return found
		}
	}
	return -1
}

// use checks a place that a statement reads, lends, moves from or returns.
func (fl *flow) use(place mir.Place, span source.Span, h how, here int32) {
	if !fl.owned(place) {
		return
	}
	at, exact := fl.facts.paths.find(place)
	if bad := fl.missing(at, exact); bad >= 0 && fl.collect {
		fl.found = append(fl.found, problem{at: bad, block: fl.block, place: place, span: span, how: h, bits: fl.st.bits[bad], from: fl.st.from[bad], here: here})
	}
}

// operand follows one operand: a value that is read stays, one that is moved leaves
// its place with no value.
func (fl *flow) operand(o mir.Operand, span source.Span) {
	if !o.Reads() {
		return
	}
	if o.Span.End > o.Span.Start {
		span = o.Span
	}
	if o.Kind != mir.OperandMove {
		fl.use(o.Place, span, howRead, -1)
		return
	}
	here := fl.next
	fl.next++
	fl.use(o.Place, span, howMove, here)
	fl.leaves(o, here)
}

// leaves follows a value out of the place that an operand moves it from.
func (fl *flow) leaves(o mir.Operand, here int32) {
	if !fl.owned(o.Place) {
		return
	}
	at, _ := fl.facts.paths.find(o.Place)
	fl.facts.each(at, func(k int32) {
		// A place that was moved from before keeps the site of that move: a second
		// move of it is the mistake that was reported, not a new one.
		if fl.st.bits[k] != empty || fl.st.from[k] == noSite {
			fl.st.from[k] = here
		}
		fl.st.bits[k] = empty
	})
}

// mayLeave is leaves for a place that a deferred literal takes over: it moves as a whole, or
// not at all. Where a part of it is gone, the rest stays where it is.
func (fl *flow) mayLeave(o mir.Operand, here int32) {
	if !fl.owned(o.Place) {
		return
	}
	at, _ := fl.facts.paths.find(o.Place)
	never, sure := false, true
	fl.facts.each(at, func(k int32) {
		never = never || fl.st.bits[k]&holds == 0
		sure = sure && fl.st.bits[k] == holds
	})
	if never {
		return
	}
	if sure {
		fl.leaves(o, here)
		return
	}
	fl.facts.each(at, func(k int32) {
		if fl.st.bits[k] == holds {
			fl.st.from[k] = here
		}
		fl.st.bits[k] |= empty
	})
}

// holder reports whether a place is the holder that a function fills for its deferred
// literals.
func (fl *flow) holder(place mir.Place) bool {
	if place.Global || len(place.Proj) > 0 {
		return false
	}
	l := fl.facts.f.Locals[place.Root]
	return l.Holder != mir.NotHolder && !l.Ref
}

// assign follows a statement that stores a value in a place.
func (fl *flow) assign(place mir.Place, span source.Span) {
	if !fl.owned(place) {
		return
	}
	at, exact := fl.facts.paths.find(place)
	if !exact {
		// A part of a path, which no statement moves on its own: the path has to
		// hold a value for the part to be stored in.
		if fl.st.bits[at]&(empty|ended) != 0 && fl.collect {
			fl.found = append(fl.found, problem{at: at, block: fl.block, place: place, span: span, how: howPart, bits: fl.st.bits[at], from: fl.st.from[at], here: -1})
		}
		return
	}
	// A part that is given a value makes whole again what it is a part of, when
	// nothing else is missing there. What it is a part of has to hold a value of its
	// own first: nothing is put together part by part.
	for up := fl.facts.paths.list[at].parent; up >= 0; up = fl.facts.paths.list[up].parent {
		if fl.st.bits[up]&(empty|ended) != 0 {
			if fl.collect {
				fl.found = append(fl.found, problem{at: up, block: fl.block, place: place, span: span, how: howPart, bits: fl.st.bits[up], from: fl.st.from[up], here: -1})
			}
			return
		}
	}
	fl.facts.each(at, func(k int32) {
		fl.st.bits[k] = holds
		fl.st.from[k] = noSite
	})
}

// walk follows the statements of the block and its terminator, and calls edge with
// the state on each way out.
func (fl *flow) walk(edge func(to int32, st state)) {
	b := fl.facts.f.Blocks[fl.block]
	for j, s := range b.Stmts {
		fl.stmt = int32(j)
		if fl.record {
			fl.before = append(fl.before, fl.snapshot())
		}
		if s.Kind != mir.StmtAssign && fl.record {
			fl.mid = append(fl.mid, fl.snapshot())
		}
		switch s.Kind {
		case mir.StmtAssign:
			if s.Rv == mir.RvReplace {
				// The place is read for what it holds before the new value goes in:
				// a value that is moved out of the place itself is the mistake of two
				// operands that overlap, which the analysis of borrows reports.
				fl.use(s.Base, s.Span, howRead, -1)
			}
			fl.operand(s.A, s.Span)
			fl.operand(s.B, s.Span)
			if s.Rv == mir.RvBuild && (fl.holder(s.Dest) || s.Flag) {
				// The function is left: it fills a holder with a result. Where it
				// returns that result, the result holds a value, and elsewhere it may
				// hold none. The body of a loop puts back what is there (see Left).
				if !s.Flag {
					fl.use(s.Args[0].Place, s.Span, howReturn, -1)
				}
				fl.next++
				if s.Flag && fl.facts.f.Locals[s.Dest.Root].Slot {
					fl.mayLeave(s.Args[0], fl.next-1)
				} else {
					fl.leaves(s.Args[0], fl.next-1)
				}
			} else {
				for _, arg := range s.Args {
					fl.operand(arg, s.Span)
				}
			}
			if s.UsesBase() && s.Rv != mir.RvReplace {
				fl.use(s.Base, s.Span, howRead, -1)
			}
			if fl.record {
				fl.mid = append(fl.mid, fl.snapshot())
			}
			fl.assign(s.Dest, s.Span)
		case mir.StmtPrint:
			for _, arg := range s.Args {
				fl.operand(arg, s.Span)
			}
		case mir.StmtDelete:
			fl.use(s.Base, s.Span, howRead, -1)
			fl.operand(s.A, s.Span)
		case mir.StmtClear:
			fl.use(s.Base, s.Span, howRead, -1)
		case mir.StmtBorrow:
			fl.use(s.Base, s.Span, howRead, -1)
			// A local that stands for a place is not followed. One that has the borrow as
			// its value, for the caller of the function, is given it here.
			fl.assign(s.Dest, s.Span)
		case mir.StmtHeld:
			fl.use(s.Dest, s.Span, howRead, -1)
		case mir.StmtSwap:
			fl.use(s.Dest, s.Span, howRead, -1)
			fl.use(s.Base, s.Span, howRead, -1)
		case mir.StmtDrop:
			if fl.owned(s.Base) {
				at, _ := fl.facts.paths.find(s.Base)
				fl.facts.each(at, func(k int32) {
					fl.st.bits[k] = empty
					fl.st.from[k] = noSite
				})
			}
		case mir.StmtEnd:
			for _, local := range s.Locals {
				fl.facts.each(local, func(k int32) {
					fl.st.bits[k] = ended
					fl.st.from[k] = noSite
				})
			}
		}
	}
	fl.stmt = -1
	t := b.Term
	if fl.record {
		fl.before = append(fl.before, fl.snapshot())
	}
	// yields is the state where a terminator that gives results continues.
	yields := func() state {
		st := fl.st.clone()
		keep := fl.st
		fl.st = st
		for _, d := range t.Dests {
			fl.assign(d, t.Span)
		}
		if fl.record {
			fl.then = fl.snapshot()
		}
		fl.st = keep
		return st
	}
	unwind := func() {
		if fl.record {
			fl.mid = append(fl.mid, fl.snapshot())
		}
		if t.Unwind != 0 {
			edge(t.Unwind, fl.st)
		}
	}
	switch t.Kind {
	case mir.TermGoto:
		edge(t.Then, fl.st)
	case mir.TermBranch, mir.TermIs:
		fl.operand(t.A, t.Span)
		edge(t.Then, fl.st)
		edge(t.Else, fl.st)
	case mir.TermSwitch:
		fl.operand(t.A, t.Span)
		for _, to := range t.Targets {
			edge(to, fl.st)
		}
	case mir.TermReturn:
		for _, r := range fl.facts.f.Results {
			fl.use(mir.LocalPlace(r), t.Span, howReturn, -1)
		}
	case mir.TermCall, mir.TermCallMethod, mir.TermCallValue:
		if t.Kind == mir.TermCallValue && t.A.Reads() {
			// The function value is called where it is.
			fl.use(t.A.Place, t.Span, howRead, -1)
		}
		for _, arg := range t.Args {
			if arg.Pass == mir.PassLend || arg.Pass == mir.PassInout || arg.Pass == mir.PassRef {
				if arg.Value.Reads() {
					span := t.Span
					if arg.Value.Span.End > arg.Value.Span.Start {
						span = arg.Value.Span
					}
					fl.use(arg.Value.Place, span, howRead, -1)
				}
				continue
			}
			fl.operand(arg.Value, t.Span)
		}
		unwind()
		edge(t.Then, yields())
	case mir.TermAssert:
		fl.operand(t.X, t.Span)
		fl.operand(t.Y, t.Span)
		unwind()
		edge(t.Then, fl.st)
	case mir.TermPanic:
		fl.operand(t.A, t.Span)
		unwind()
	case mir.TermTrap:
		fl.operand(t.A, t.Span)
	case mir.TermCompare:
		fl.operand(t.X, t.Span)
		fl.operand(t.Y, t.Span)
		unwind()
		edge(t.Then, yields())
	case mir.TermFind:
		fl.operand(t.A, t.Span)
		fl.operand(t.X, t.Span)
		edge(t.Then, fl.st)
		edge(t.Else, fl.st)
	}
	if fl.record {
		if len(fl.mid) < len(fl.before) {
			fl.mid = append(fl.mid, fl.snapshot())
		}
		if len(fl.then) == 0 {
			fl.then = fl.mid[len(fl.mid)-1]
		}
	}
}
