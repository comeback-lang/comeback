package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// The third net under memory safety. A dependent local refers to storage that
// something else owns: a borrow, a window, the hold of a loop. This pass follows, for
// every such local, the places it may refer to, and marks it stale wherever one of
// those places is changed, moved from or freed. A stale local that is used is a
// dangling borrow.
//
// It runs after drop elaboration, so that it sees every free of the program as a
// statement, which the ownership checker does not. It is written apart from that
// checker and shares nothing with it. It asks one question only, whether what a borrow
// refers to is still there, and needs no liveness for it: a local that is stale and
// never used again is no mistake.
//
// The pass must never reject a program that is right, so it marks a local stale only
// when it is sure: where it no longer knows how far into a value a borrow reaches, a
// write to a part of that value marks nothing. What it finds is a defect of the
// compiler, never of the program.

// VerifyBorrows checks the borrows of a program that drop elaboration has been
// through. It returns one line for each problem found.
func VerifyBorrows(p Program) []string {
	problems := []string{}
	names := globalsNamed(p)
	for _, f := range p.Funcs {
		c := newStaleCheck(p, f)
		c.names = names
		c.run()
		problems = append(problems, c.problems...)
	}
	return problems
}

// The limits of the pass. A borrow that is made through another, turn after turn of a
// loop, reaches ever further in: past maxReachDepth steps the pass keeps the place it
// has and notes that the borrow reaches further. A local that may refer to more than
// maxReach places keeps one for each owner they start at, the whole of it, and is not
// followed when even those are too many, unless the owners past the limit are
// parameters that the caller lent for reading.
const (
	maxReachDepth = 8
	maxReach      = 16
)

// reach is one place a dependent local may refer to. The place starts at an owner, a
// parameter or a package variable.
type reach struct {
	place Place
	// deep is set when the local refers to a part of the place that the pass did
	// not follow.
	deep bool
	// hold is set for the hold of a loop that copies its elements: the local stays
	// good while the place itself is not replaced, whatever is written inside it.
	hold bool
	// writes is set for a place that a function value, or a deferred call, writes
	// when it runs.
	writes bool
	// keep is set for a variable that a deferred call reaches where it is: the local
	// stays good while the variable is there, whatever is written to it.
	keep bool
	// all is set, with deep, for a place that stands for every place which starts at
	// its owner: the local refers to more places than the pass keeps apart.
	all bool
	// by is set for what a deferred function literal reaches through a borrow of the
	// function around it, where the borrow leads: one more than the number of that
	// borrow among the dependent locals. The local stays good when the place is
	// written through that borrow, as a variable that is kept stays good whoever
	// writes it; a write by any other way makes it stale like every other reach.
	by int32
	// led is set for what a function literal reaches through a borrow of the function
	// around it, numbered as by is. It changes nothing while the function value is
	// called where it stands; a `defer` statement that is given the value makes it by.
	led int32
}

// reaches is what the pass knows of one dependent local at one point.
type reaches struct {
	reach []reach
	// from has the dependent locals the value was made through: a write through the
	// local is a write through each of them too, and leaves them good.
	from []bool
	// stale is where what the local refers to was changed, moved or freed, as a
	// position that staleAt decodes, or 0.
	stale int32
	// lost is set when the pass gave up on the local.
	lost bool
}

type staleCheck struct {
	p       Program
	f       Func
	number  []int32 // by local: its number among the dependent locals, or -1
	deps    []int32
	in      [][]reaches // by block
	reached []bool
	st      []reaches
	report  bool
	// gone is set while a change is followed that takes a value away: a move, or the
	// end of the storage.
	gone     bool
	block    int
	stmt     int
	said     map[string]bool
	problems []string
	names    globalNames
}

// globalNames says which package variables each function names, itself or through a
// function it calls. byFunc is by function and package variable; anyFunc is by package
// variable, for a call through an interface value whose methods cannot be listed, which
// may run any function that is not one the program starts with; byValue is by package
// variable, for a call through a function value, which may run any function that a
// function value is made of.
type globalNames struct {
	byFunc  [][]bool
	anyFunc []bool
	byValue []bool
	values  []int32
}

// Implementing returns the functions that a call through an interface value can run,
// for the method at a slot of the interface type: for every type that is no interface
// and has all the methods the interface type asks for, the function behind that
// method. The second result is false when one of those types has the method in a way
// that names no function; the call is then taken to run any function.
//
// This is the list of the third pass. The ownership checker has one of its own, and a
// test compares both with the method tables that are emitted.
func Implementing(p Program, iface types.Type, slot int32) ([]int32, bool) {
	T := p.Types
	funcs := []int32{}
	u := T.Underlying(iface)
	if T.Kind(u) != types.KindInterface {
		return funcs, false
	}
	count := T.NumIMethods(u)
	if slot < 0 || int(slot) >= count {
		return funcs, false
	}
	wanted := T.IMethod(u, int(slot)).Name
	for at := 0; at < T.NumTypes(); at++ {
		x := types.Type(at)
		if T.Kind(T.Underlying(x)) == types.KindInterface {
			continue
		}
		fits := true
		behind := int32(-1)
		for m := 0; m < count && fits; m++ {
			asked := T.IMethod(u, m)
			sel := T.LookupFrom(x, asked.Name, asked.Pkg)
			if sel.Kind != types.MethodSel || sel.Method.Sig != asked.Sig || sel.Method.Mode > asked.Mode || (sel.Method.Whole && !asked.Whole) {
				fits = false
			}
			if sel.Kind == types.MethodSel && sel.Method.Unsafe {
				// An `unsafe func` implements no method of an interface: no method
				// table holds it, so no call through an interface value reaches it.
				fits = false
			}
			if asked.Name == wanted {
				behind = sel.Method.Func
			}
		}
		if !fits {
			continue
		}
		if behind < 0 || int(behind) >= len(p.Funcs) {
			return funcs, false
		}
		have := false
		for _, f := range funcs {
			have = have || f == behind
		}
		if !have {
			funcs = append(funcs, behind)
		}
	}
	return funcs, true
}

// methodNames returns the package variables that the functions behind a call through
// an interface value name.
func (n globalNames) methodNames(p Program, t Term) []bool {
	if len(t.Args) == 0 {
		return n.anyFunc
	}
	funcs, ok := Implementing(p, t.Args[0].Value.Type, t.Slot)
	if !ok {
		return n.anyFunc
	}
	uses := make([]bool, len(p.Globals))
	for _, f := range funcs {
		for g, is := range n.byFunc[f] {
			uses[g] = uses[g] || is
		}
	}
	return uses
}

// globalsNamed finds what every function of a program names.
func globalsNamed(p Program) globalNames {
	n := globalNames{byFunc: [][]bool{}, anyFunc: make([]bool, len(p.Globals)), byValue: make([]bool, len(p.Globals)), values: []int32{}}
	first := make([]bool, len(p.Funcs))
	for _, s := range p.Start {
		first[s] = true
	}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == StmtAssign && s.Rv == RvClosure && s.Func >= 0 && int(s.Func) < len(p.Funcs) {
					n.values = append(n.values, s.Func)
				}
			}
		}
	}
	for i, f := range p.Funcs {
		uses := make([]bool, len(p.Globals))
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				places := []Place{s.Dest, s.Base, s.A.Place, s.B.Place}
				for _, arg := range s.Args {
					places = append(places, arg.Place)
				}
				for _, place := range places {
					if place.Global {
						uses[place.Root] = true
					}
				}
			}
			places := []Place{b.Term.A.Place, b.Term.X.Place, b.Term.Y.Place}
			places = append(places, b.Term.Dests...)
			for _, arg := range b.Term.Args {
				places = append(places, arg.Value.Place)
			}
			for _, place := range places {
				if place.Global {
					uses[place.Root] = true
				}
			}
		}
		n.byFunc = append(n.byFunc, uses)
		if !first[i] {
			for g, is := range uses {
				n.anyFunc[g] = n.anyFunc[g] || is
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			for _, b := range f.Blocks {
				from := []bool{}
				switch {
				case b.Term.Kind == TermCall && b.Term.Func >= 0 && int(b.Term.Func) < len(p.Funcs):
					from = n.byFunc[b.Term.Func]
				case b.Term.Kind == TermCallMethod:
					from = n.methodNames(p, b.Term)
				case b.Term.Kind == TermCallValue:
					for _, v := range n.values {
						for g, is := range n.byFunc[v] {
							if is && !n.byFunc[i][g] {
								n.byFunc[i][g] = true
								changed = true
							}
						}
					}
				}
				for g, is := range from {
					if is && !n.byFunc[i][g] {
						n.byFunc[i][g] = true
						changed = true
					}
				}
				for _, s := range b.Stmts {
					// A call that is held back runs when the function returns.
					if s.Kind != StmtAssign || s.Rv != RvDefer || s.Func < 0 || int(s.Func) >= len(p.Funcs) {
						continue
					}
					for g, is := range n.byFunc[s.Func] {
						if is && !n.byFunc[i][g] {
							n.byFunc[i][g] = true
							changed = true
						}
					}
				}
			}
		}
	}
	for _, v := range n.values {
		for g, is := range n.byFunc[v] {
			n.byValue[g] = n.byValue[g] || is
		}
	}
	return n
}

// unnamed checks a call that lends a package variable to be written: the function
// that is called does not use the variable by its name as well, which no borrow of
// the caller would show. A function value that is called, or lent to the call, lends
// what it was made to write.
func (c *staleCheck) unnamed(t Term) {
	uses := c.names.anyFunc
	switch t.Kind {
	case TermCall:
		if t.Func < 0 || int(t.Func) >= len(c.names.byFunc) {
			return
		}
		uses = c.names.byFunc[t.Func]
	case TermCallMethod:
		uses = c.names.methodNames(c.p, t)
	case TermCallValue:
		uses = c.names.byValue
		if t.A.Reads() {
			// The function that is called names what it uses, and writes what it was
			// made to write.
			c.unnamedIn(-1, Arg{Value: t.A, Pass: PassLend}, c.names.byValue)
		}
	}
	for i, arg := range t.Args {
		c.unnamedIn(i, arg, uses)
	}
}

// unnamedIn checks one argument of a call, or of a call that is held back, against
// the package variables that the function it goes to names.
func (c *staleCheck) unnamedIn(i int, arg Arg, uses []bool) {
	if arg.Value.Kind != OperandCopy {
		return
	}
	value := arg.Pass == PassLend && c.p.Types.Under(arg.Value.Type) == types.KindFunc
	if arg.Pass != PassInout && !value {
		return
	}
	lent := []reach{}
	if value {
		d := c.wholeDep(arg.Value.Place)
		if d < 0 || c.st[d].lost {
			return
		}
		for _, r := range c.st[d].reach {
			if r.writes {
				lent = append(lent, r)
			}
		}
	} else {
		made, _, ok := c.resolve(arg.Value.Place, []Proj{})
		if !ok {
			return
		}
		lent = made
	}
	for _, r := range lent {
		if r.place.Global && uses[r.place.Root] {
			which := "the function value that is called"
			if i >= 0 {
				which = "argument " + strconv.Itoa(i)
			}
			c.say("named", which+" lends the package variable "+c.p.Globals[r.place.Root].Name+" to be written, and the function that is called names it")
			return
		}
	}
}

func newStaleCheck(p Program, f Func) *staleCheck {
	c := &staleCheck{p: p, f: f, number: []int32{}, deps: []int32{}, in: [][]reaches{}, reached: []bool{}, said: map[string]bool{}, problems: []string{}}
	for i, l := range f.Locals {
		if (l.Dependent || l.Ref) && l.Kind != LocalParam {
			c.number = append(c.number, int32(len(c.deps)))
			c.deps = append(c.deps, int32(i))
		} else {
			c.number = append(c.number, -1)
		}
	}
	for range f.Blocks {
		c.in = append(c.in, c.blank())
		c.reached = append(c.reached, false)
	}
	return c
}

// blank returns the state in which no dependent local refers to anything.
func (c *staleCheck) blank() []reaches {
	out := []reaches{}
	for range c.deps {
		out = append(out, reaches{reach: []reach{}, from: make([]bool, len(c.deps))})
	}
	return out
}

func (c *staleCheck) clone(st []reaches) []reaches {
	out := []reaches{}
	for _, b := range st {
		n := reaches{reach: []reach{}, from: make([]bool, len(c.deps)), stale: b.stale, lost: b.lost}
		n.reach = append(n.reach, b.reach...)
		copy(n.from, b.from)
		out = append(out, n)
	}
	return out
}

// dep returns the number of the dependent local a place starts at, or -1.
func (c *staleCheck) dep(place Place) int32 {
	if place.Global {
		return -1
	}
	return c.number[place.Root]
}

// samePlaces reports whether two places are written alike, indices apart.
func samePlaces(a Place, b Place) bool {
	if a.Global != b.Global || a.Root != b.Root || len(a.Proj) != len(b.Proj) {
		return false
	}
	for i := range a.Proj {
		if a.Proj[i].Kind != b.Proj[i].Kind || a.Proj[i].Field != b.Proj[i].Field {
			return false
		}
		if a.Proj[i].Kind == ProjConcrete && a.Proj[i].Type != b.Proj[i].Type {
			return false
		}
	}
	return true
}

// add puts a place among those a local may refer to.
func (c *staleCheck) add(b *reaches, r reach) {
	for i, have := range b.reach {
		if covers(have, r) {
			b.reach[i].writes = have.writes || r.writes
			return
		}
		if samePlaces(have.place, r.place) && have.hold == r.hold && have.keep == r.keep && have.by == r.by && have.led == r.led {
			b.reach[i].deep = have.deep || r.deep
			b.reach[i].writes = have.writes || r.writes
			return
		}
	}
	if len(b.reach) < maxReach {
		b.reach = append(b.reach, r)
		return
	}
	// Too many places: those that start where the new one starts become one, the
	// whole of that owner.
	whole := reach{place: Place{Global: r.place.Global, Root: r.place.Root, Proj: []Proj{}}, deep: true, hold: r.hold, keep: r.keep, writes: r.writes, all: true, by: r.by, led: r.led}
	kept := []reach{}
	for _, have := range b.reach {
		if covers(whole, have) {
			whole.writes = whole.writes || have.writes
			continue
		}
		kept = append(kept, have)
	}
	if len(kept) >= maxReach && (whole.place.Global || !c.callersValue(whole.place)) {
		b.lost = true
		return
	}
	// What the caller lent for reading is there, unchanged, for the whole call: a
	// local may refer to as many such parameters as the function has, and the pass
	// keeps one place for each.
	kept = append(kept, whole)
	b.reach = kept
}

// covers reports whether a reach that stands for every place of its owner stands for
// the place of another too.
func covers(whole reach, r reach) bool {
	return whole.all && whole.place.Global == r.place.Global && whole.place.Root == r.place.Root && whole.hold == r.hold && whole.keep == r.keep && whole.by == r.by && whole.led == r.led
}

// anyIndex is the step to an element, whichever: the pass does not tell indices apart.
func anyIndex() Proj {
	return Proj{Kind: ProjIndex, Local: -1}
}

// The parts of an entry of a map, as fields after the step to the entry: the key and
// the value of one entry do not overlap.
const (
	entryKey   = 0
	entryValue = 1
)

// extend returns the place a reach leads to by more steps. Past the depth the pass
// follows, the place stays and is marked as reaching further.
func extend(r reach, steps []Proj) reach {
	if r.deep || len(steps) == 0 {
		return r
	}
	if len(r.place.Proj)+len(steps) > maxReachDepth {
		return reach{place: r.place, deep: true, hold: r.hold}
	}
	proj := []Proj{}
	proj = append(proj, r.place.Proj...)
	for _, step := range steps {
		if step.Kind == ProjIndex {
			step = anyIndex()
		}
		proj = append(proj, step)
	}
	return reach{place: Place{Global: r.place.Global, Root: r.place.Root, Proj: proj}, hold: r.hold}
}

// resolve returns the places that a place of the program names: itself when it starts
// at an owner, and what the dependent local it starts at refers to, taken further by
// its steps, otherwise. through is that local, or -1; ok is false when the pass does
// not know.
func (c *staleCheck) resolve(place Place, more []Proj) ([]reach, int32, bool) {
	steps := []Proj{}
	steps = append(steps, place.Proj...)
	steps = append(steps, more...)
	d := c.dep(place)
	if d < 0 {
		root := reach{place: Place{Global: place.Global, Root: place.Root, Proj: []Proj{}}}
		return []reach{extend(root, steps)}, -1, true
	}
	if c.st[d].lost {
		return []reach{}, d, false
	}
	out := []reach{}
	for _, r := range c.st[d].reach {
		// What is reached through the hold of a loop is a borrow like any other.
		out = append(out, extend(reach{place: r.place, deep: r.deep}, steps))
	}
	return out, d, true
}

// here returns the position of the statement the walk is at, as one number.
func (c *staleCheck) here() int32 {
	return int32(c.block)*65536 + int32(c.stmt) + 1
}

// staleAt returns a position as text.
func staleAt(at int32) string {
	at--
	return "b" + strconv.Itoa(int(at/65536)) + " statement " + strconv.Itoa(int(at%65536))
}

// use checks a place that a statement reads or writes: the dependent local it starts
// at still refers to something that is there.
func (c *staleCheck) use(place Place) {
	d := c.dep(place)
	if d < 0 || !c.report || c.st[d].stale == 0 || c.st[d].lost {
		return
	}
	c.say("use "+strconv.Itoa(int(d)), "_"+strconv.Itoa(int(place.Root))+" is used after what it borrows was changed, moved or freed in "+staleAt(c.st[d].stale))
}

func (c *staleCheck) operand(o Operand) {
	if o.Reads() {
		c.use(o.Place)
	}
}

// bind gives a dependent local what it refers to from here on.
func (c *staleCheck) bind(local int32, made []reach, through int32, ok bool, hold bool) {
	d := c.number[local]
	c.rebound(local)
	next := reaches{reach: []reach{}, from: make([]bool, len(c.deps)), lost: !ok}
	for _, r := range made {
		r.hold = hold
		c.add(&next, r)
	}
	if through >= 0 {
		next.from[through] = true
		for i, is := range c.st[through].from {
			next.from[i] = next.from[i] || is
		}
		next.lost = next.lost || c.st[through].lost
	}
	c.st[d] = next
}

// also adds to what a dependent local refers to: a value that is made of several
// borrowed parts.
func (c *staleCheck) also(local int32, made []reach, through int32, ok bool) {
	d := c.number[local]
	for _, r := range made {
		c.add(&c.st[d], r)
	}
	if !ok {
		c.st[d].lost = true
	}
	if through >= 0 && through != d {
		c.st[d].from[through] = true
		for i, is := range c.st[through].from {
			c.st[d].from[i] = c.st[d].from[i] || is
		}
		c.st[d].lost = c.st[d].lost || c.st[through].lost
	}
}

// hits reports whether a write to a place surely changes what a reach refers to.
func hits(target reach, r reach) bool {
	a, b := target.place, r.place
	if a.Global != b.Global || a.Root != b.Root {
		return false
	}
	for i := 0; i < len(a.Proj) && i < len(b.Proj); i++ {
		if a.Proj[i].Kind == ProjField && b.Proj[i].Kind == ProjField && a.Proj[i].Field != b.Proj[i].Field {
			return false
		}
	}
	if len(a.Proj) <= len(b.Proj) {
		// The place that is referred to, or something it is a part of, is written.
		return true
	}
	// A part of the place is written: that leaves the hold of a loop as it is, and
	// may miss a borrow that reaches into another part.
	return !r.hold && !r.deep
}

// change marks stale every dependent local that refers to a place a statement changes,
// moves from or frees. skip is a local the statement gives something new to refer to,
// or -1.
func (c *staleCheck) change(place Place, more []Proj, skip int32) {
	targets, through, ok := c.resolve(place, more)
	if !ok {
		return
	}
	c.changed(targets, through, skip)
}

// left marks stale every dependent local that refers to a place whose value is gone:
// moved out, or ended with its storage. That ends what a deferred call reaches too.
func (c *staleCheck) left(place Place) {
	c.gone = true
	c.change(place, []Proj{}, -1)
	c.gone = false
}

// changed is change for places that are resolved: through is the dependent local
// they were reached through, or -1.
func (c *staleCheck) changed(targets []reach, through int32, skip int32) {
	for d := range c.deps {
		if int32(d) == through || int32(d) == skip || c.st[d].stale != 0 {
			continue
		}
		// A write through a borrow is a write through what it was made from.
		if through >= 0 && c.st[through].from[d] {
			continue
		}
		for _, t := range targets {
			if t.deep {
				continue
			}
			found := false
			for _, r := range c.st[d].reach {
				if r.keep && !c.gone {
					continue // the variable is still there
				}
				if r.by != 0 && !c.gone && through >= 0 && (through == r.by-1 || c.st[through].from[r.by-1]) {
					// Written through the borrow that the deferred literal reaches
					// it by, or through one that was made from that borrow: what the
					// borrow leads to is where it was.
					continue
				}
				found = found || hits(t, r)
			}
			if found {
				c.st[d].stale = c.here()
				break
			}
		}
	}
}

// called marks what a call through a function value changes: the places the value
// writes when it runs. A value that owns what it captured changes nothing here, and
// one that a parameter holds is the caller's to answer for.
func (c *staleCheck) called(place Place) {
	d := c.dep(place)
	if d < 0 {
		return
	}
	written := []reach{}
	for _, r := range c.st[d].reach {
		if r.writes {
			written = append(written, reach{place: r.place, deep: r.deep})
		}
	}
	c.changed(written, d, -1)
}

// lend adds to what a function value, or the local of a `defer` statement, refers to
// one thing it is given to reach or to look at.
func (c *staleCheck) lend(local int32, arg Arg, deferred bool, captured bool) {
	o := arg.Value
	if o.Kind != OperandCopy {
		return
	}
	if arg.Pass != PassRef && arg.Pass != PassInout && (arg.Pass != PassLend || c.p.Types.IsCopy(o.Type)) {
		return
	}
	d := c.number[local]
	if src := c.wholeDep(o.Place); src >= 0 && src != d && !c.f.Locals[o.Place.Root].Ref && (arg.Pass == PassLend || c.p.Types.Under(o.Type) == types.KindFunc) {
		// The bits of another dependent local: what that one refers to, as it does. A
		// function value that is reached where it is, to be called, is the same: a
		// call of it writes what the value writes, and nothing more.
		// A function value that is deferred reaches the variables it was given by
		// address where they are, as the deferred call of a literal does.
		still := deferred && c.p.Types.Under(o.Type) == types.KindFunc
		for _, r := range c.st[src].reach {
			if still && !r.deep && !r.hold && (r.place.Global || c.number[r.place.Root] < 0) {
				// Not a variable that holds a window or a function value: what such
				// a variable holds when the call runs is nothing the call was lent.
				r.keep = true
				for _, step := range r.place.Proj {
					r.keep = r.keep && step.Kind == ProjField
				}
			}
			if still && r.led != 0 && !r.deep {
				// What the literal reaches through a borrow that it names: the
				// deferred call reaches it there, as a deferred literal does.
				r.by, r.led = r.led, 0
			}
			c.add(&c.st[d], r)
		}
		c.st[d].lost = c.st[d].lost || c.st[src].lost
		c.st[d].from[src] = true
		for i, is := range c.st[src].from {
			c.st[d].from[i] = c.st[d].from[i] || is
		}
		return
	}
	made, through, ok := c.resolve(o.Place, []Proj{})
	keep := deferred && arg.Pass != PassLend && through < 0
	for _, step := range o.Place.Proj {
		keep = keep && step.Kind == ProjField
	}
	by := int32(0)
	if deferred && (captured || arg.Pass == PassInout) && arg.Pass != PassLend && through >= 0 && c.namedBorrow(o.Place) {
		by = through + 1
	}
	led := int32(0)
	if !deferred && arg.Pass != PassLend && through >= 0 && c.namedBorrow(o.Place) {
		led = through + 1
	}
	for i := range made {
		made[i].writes = arg.Pass == PassInout
		made[i].keep = keep
		if !made[i].deep {
			made[i].by = by
			made[i].led = led
		}
	}
	c.also(local, made, through, ok)
	if src := c.wholeDep(o.Place); src >= 0 && src != d && !c.f.Locals[o.Place.Root].Ref && (arg.Pass == PassRef || arg.Pass == PassInout) {
		// The address of a variable that holds a window or a function value: the
		// function reaches the variable where it is, and reads what it holds when it
		// runs. A new value for the variable is a change of what the function reaches.
		c.add(&c.st[d], reach{place: LocalPlace(o.Place.Root)})
	}
}

// namedBorrow reports whether a place is a variable of the program that was declared
// with `&`, or a field of what it refers to through structs.
func (c *staleCheck) namedBorrow(place Place) bool {
	if place.Global {
		return false
	}
	at := c.f.Locals[place.Root]
	if at.Kind != LocalVar || at.Name == "" {
		return false
	}
	if !at.Ref {
		// A variable that holds a window, as a whole.
		return len(place.Proj) == 0 && at.Dependent && c.p.Types.Under(at.Type) == types.KindSlice
	}
	for _, step := range place.Proj {
		if step.Kind != ProjField {
			return false
		}
	}
	return true
}

// literalCaptures returns how many of the first values that a `defer` statement holds
// are what a function literal uses of the function around it: the function that is
// held back calls a literal, which is no method value, and the literal says how many
// of its parameters are captures.
func (c *staleCheck) literalCaptures(s Stmt) int {
	if s.Rv != RvDefer || s.Func < 0 || int(s.Func) >= len(c.p.Funcs) {
		return 0
	}
	for _, block := range c.p.Funcs[s.Func].Blocks {
		t := block.Term
		if t.Kind != TermCall || t.Func < 0 || int(t.Func) >= len(c.p.Funcs) {
			continue
		}
		if callee := c.p.Funcs[t.Func]; !callee.Bound {
			return int(callee.Captures)
		}
	}
	return 0
}

// wholeOf reports whether parameter i of a function stands for a variable of the caller
// that owns its slice: the function may give it another length. A function that is
// not known may.
func (c *staleCheck) wholeOf(fn int32, i int) bool {
	if fn < 0 || int(fn) >= len(c.p.Funcs) {
		return true
	}
	f := c.p.Funcs[fn]
	if i < 0 || i >= len(f.Params) {
		return true
	}
	return f.Locals[f.Params[i]].Whole
}

// wholeArg reports the same of argument i of a call: by the function that is called,
// by the type of a function value, or by the method an interface asks for.
func (c *staleCheck) wholeArg(t Term, i int) bool {
	T := c.p.Types
	switch t.Kind {
	case TermCall:
		return c.wholeOf(t.Func, i)
	case TermCallValue:
		if sig := T.Underlying(t.A.Type); T.Kind(sig) == types.KindFunc && i < T.Count(sig) {
			return T.ParamWhole(sig, i)
		}
	case TermCallMethod:
		if i == 0 {
			return false // the interface value
		}
		if len(t.Args) > 0 {
			iface := T.Underlying(t.Args[0].Value.Type)
			if T.Kind(iface) == types.KindInterface && t.Slot >= 0 && int(t.Slot) < T.NumIMethods(iface) {
				if sig := T.IMethod(iface, int(t.Slot)).Sig; i-1 < T.Count(sig) {
					return T.ParamWhole(sig, i-1)
				}
			}
		}
	}
	return true
}

// callersWindow reports whether a place is a whole parameter that holds the bits of a
// slice the caller lent for reading. The parameter is a header of the function's own;
// the elements are the caller's.
func (c *staleCheck) callersWindow(place Place) bool {
	if place.Global || len(place.Proj) != 0 {
		return false
	}
	l := c.f.Locals[place.Root]
	return l.Kind == LocalParam && l.Dependent && !l.Ref && c.p.Types.Under(l.Type) == types.KindSlice
}

// callersValue reports whether a place is a whole parameter that holds the bits of a
// value the caller lent for reading, of whatever type: a slice, a struct that owns
// slices, a pointer. The function can change nothing that is reached through it, and
// the caller keeps all of it until the function returns.
func (c *staleCheck) callersValue(place Place) bool {
	if place.Global || len(place.Proj) != 0 {
		return false
	}
	l := c.f.Locals[place.Root]
	return l.Kind == LocalParam && l.Dependent && !l.Ref && !c.p.Types.IsCopy(l.Type) && c.p.Types.Under(l.Type) != types.KindFunc
}

// ofCaller reports whether an assignment to a slice parameter that was lent for
// reading gives it elements that the caller lent for reading: the bits of such a
// parameter, or of a dependent local that refers to parameters that were lent for
// reading and to nothing else, which holds windows of slices reached through them
// (ruling of 2026-12-12), or no elements at all on a path where the local was given
// none. The caller keeps what it lent that way until the function returns,
// and the function can change none of it, under whichever parameter it reaches it. A
// slice that was lent for writing is not among them: the function may change its
// elements, and replace it when it was lent whole.
func (c *staleCheck) ofCaller(s Stmt) bool {
	if s.Kind != StmtAssign || s.Rv != RvUse || s.A.Kind != OperandCopy {
		return false
	}
	if c.callersWindow(s.A.Place) {
		return true
	}
	d := c.wholeDep(s.A.Place)
	if d < 0 || c.st[d].lost || c.st[d].stale != 0 {
		return false
	}
	// A parameter refers to what the caller lent it, which the pass keeps no place
	// for. A variable of the function that refers to nothing holds no elements yet.
	if len(c.st[d].reach) == 0 && c.f.Locals[s.A.Place.Root].Kind == LocalParam {
		return false
	}
	for _, r := range c.st[d].reach {
		if r.place.Global || !c.callersValue(LocalPlace(r.place.Root)) {
			return false
		}
	}
	return true
}

// rebound marks what a new value for a dependent local, or the end of its storage,
// does to the function values and deferred calls that were given its address.
func (c *staleCheck) rebound(local int32) {
	c.changed([]reach{{place: LocalPlace(local)}}, -1, c.number[local])
}

// holds reports whether a place starts at the hold of a loop.
func (c *staleCheck) holds(place Place) bool {
	d := c.dep(place)
	if d < 0 {
		return false
	}
	for _, r := range c.st[d].reach {
		if r.hold {
			return true
		}
	}
	return false
}

// overlap reports whether two places of one statement surely share storage. An
// element of a slice is taken to be any element.
func (c *staleCheck) overlap(a Place, more []Proj, b Place) ([]reach, bool) {
	if c.holds(a) || c.holds(b) {
		return []reach{}, false
	}
	x, _, ok := c.resolve(a, more)
	if !ok {
		return []reach{}, false
	}
	return c.shares(x, b)
}

// shares reports whether one of the places in x surely shares storage with the place b.
func (c *staleCheck) shares(x []reach, b Place) ([]reach, bool) {
	y, _, fine := c.resolve(b, []Proj{})
	if !fine {
		return []reach{}, false
	}
	for _, p := range x {
		for _, q := range y {
			if p.deep || q.deep {
				continue
			}
			if hits(p, q) || hits(q, p) {
				return []reach{p, q}, true
			}
		}
	}
	return []reach{}, false
}

// say adds a problem at the statement the walk is at, once.
func (c *staleCheck) say(key string, text string) {
	if !c.report {
		return
	}
	key = key + " " + strconv.Itoa(c.block) + " " + strconv.Itoa(c.stmt)
	if c.said[key] {
		return
	}
	c.said[key] = true
	c.problems = append(c.problems, c.f.Name+", b"+strconv.Itoa(c.block)+" statement "+strconv.Itoa(c.stmt)+": "+text)
}

// alone checks the arguments of a call: what the function is given to write, or to
// take over, is reached through no other argument. The function has them all for as
// long as it runs. An argument that the function gets as a value of its own, a copy
// type with no cell that is passed as a copy, may read what the function is given to
// write: it is read before the function runs. A function value that is lent to be
// called writes what it was made to write, and only reads the rest of what it
// captured: another argument may read that too. The same holds for a variable of a
// function type that is lent to be written, as a function literal is lent the
// variable it calls: the callee calls the function value or gives the variable
// another one, and neither writes what the value only reads.
func (c *staleCheck) alone(args []Arg, whole func(i int) bool) {
	for i, arg := range args {
		if !arg.Value.Reads() {
			continue
		}
		gives := arg.Value.Kind == OperandMove && c.wholeDep(arg.Value.Place) < 0
		calls := arg.Pass == PassLend && c.p.Types.Under(arg.Value.Type) == types.KindFunc
		if arg.Pass != PassInout && !gives && !calls {
			continue
		}
		more := []Proj{}
		if arg.Pass == PassInout && c.isSlice(arg.Value.Place) && !whole(i) {
			more = append(more, anyIndex())
		}
		d := c.wholeDep(arg.Value.Place)
		byCall := calls && !gives && arg.Pass != PassInout && d >= 0 && !c.st[d].lost && !c.holds(arg.Value.Place)
		variable := arg.Pass == PassInout && !arg.Value.Place.Global && d >= 0 && !c.f.Locals[arg.Value.Place.Root].Ref && c.p.Types.Under(arg.Value.Type) == types.KindFunc
		if variable && !c.st[d].lost && !c.holds(arg.Value.Place) {
			byCall = true
		}
		written := []reach{}
		if byCall {
			for _, r := range c.st[d].reach {
				if r.writes {
					written = append(written, reach{place: r.place, deep: r.deep})
				}
			}
		}
		for j, other := range args {
			if j == i || !other.Value.Reads() {
				continue
			}
			if arg.Pass == PassInout && !gives && !byCall && other.Pass == PassCopy && other.Value.Kind == OperandCopy {
				// The function gets the bytes of the other argument, which are read
				// before it runs: a copy type with no cell refers to nothing, so the
				// function reaches what it writes through this argument alone.
				if t := other.Value.Type; c.p.Types.IsCopy(t) && !c.p.Types.HoldsCell(t) {
					continue
				}
			}
			found := false
			if byCall {
				if !c.holds(other.Value.Place) {
					_, found = c.shares(written, other.Value.Place)
				}
				if variable && !other.Value.Place.Global && other.Value.Place.Root == arg.Value.Place.Root {
					found = true // the variable itself, named twice
				}
			} else {
				_, found = c.overlap(arg.Value.Place, more, other.Value.Place)
			}
			if found {
				c.say("args", "argument "+strconv.Itoa(i)+" is given to be written or kept, and argument "+strconv.Itoa(j)+" reaches the same value")
				return
			}
		}
	}
}

// moved marks what an operand moves out of its place. A dependent local that is
// handed on as a whole leaves what it refers to where it is.
func (c *staleCheck) moved(o Operand) {
	if o.Kind == OperandMove && c.wholeDep(o.Place) < 0 {
		c.left(o.Place)
	}
}

// entries marks what a statement does to the entries of a map, or to the elements of
// a slice: an entry is added or removed, so that the entries may be somewhere else
// afterwards, which ends every borrow of one. The hold of a loop over the map stays: the
// loop goes by positions, and looks at each anew. skip is as in change.
func (c *staleCheck) entries(base Place, skip int32) {
	c.change(base, []Proj{anyIndex()}, skip)
}

// result gives the destination of a call its value.
func (c *staleCheck) result(place Place) {
	if d := c.wholeDep(place); d >= 0 && !c.f.Locals[place.Root].Ref {
		c.rebound(place.Root)
		c.st[d] = reaches{reach: []reach{}, from: make([]bool, len(c.deps))}
		return
	}
	c.use(place)
	c.change(place, []Proj{}, -1)
}

// wholeDep returns the dependent local a place is the whole of, or -1.
func (c *staleCheck) wholeDep(place Place) int32 {
	if place.Global || len(place.Proj) > 0 {
		return -1
	}
	return c.number[place.Root]
}

func (c *staleCheck) isSlice(place Place) bool {
	return c.p.Types.Under(PlaceType(c.p, c.f, place)) == types.KindSlice
}

// stmtStep follows one statement.
func (c *staleCheck) stmtStep(s Stmt) {
	T := c.p.Types
	switch s.Kind {
	case StmtPrint:
		for _, arg := range s.Args {
			c.operand(arg)
		}
		return
	case StmtDelete:
		c.use(s.Base)
		c.operand(s.A)
		c.moved(s.A)
		c.entries(s.Base, -1)
		return
	case StmtClear:
		c.use(s.Base)
		c.entries(s.Base, -1)
		return
	case StmtSwap:
		c.use(s.Dest)
		c.use(s.Base)
		if pair, found := c.overlap(s.Dest, []Proj{}, s.Base); found {
			// Two elements of one slice, or the same part of two, are one place or
			// apart. The checker allows the first only: this pass asks what is safe.
			indexed := false
			for _, step := range pair[0].place.Proj {
				indexed = indexed || step.Kind == ProjIndex
			}
			if !samePlaces(pair[0].place, pair[1].place) || !indexed {
				c.say("swap", "the two places that are exchanged share storage")
			}
		}
		c.change(s.Dest, []Proj{}, -1)
		c.change(s.Base, []Proj{}, -1)
		return
	case StmtDrop:
		c.use(s.Base)
		c.change(s.Base, []Proj{}, -1)
		return
	case StmtEnd:
		for _, local := range s.Locals {
			if d := c.number[local]; d >= 0 {
				c.rebound(local)
			}
		}
		for _, local := range s.Locals {
			if d := c.number[local]; d >= 0 {
				c.st[d] = reaches{reach: []reach{}, from: make([]bool, len(c.deps))}
			}
		}
		for _, local := range s.Locals {
			if c.number[local] < 0 {
				c.left(LocalPlace(local))
			}
		}
		return
	case StmtBorrow:
		c.use(s.Base)
		made, through, ok := c.resolve(s.Base, []Proj{})
		c.bind(s.Dest.Root, made, through, ok, s.Flag)
		return
	}
	// An assignment.
	c.operand(s.A)
	c.operand(s.B)
	for _, arg := range s.Args {
		c.operand(arg)
	}
	if s.UsesBase() {
		c.use(s.Base)
	}
	d := c.wholeDep(s.Dest)
	defines := d >= 0 && (!c.f.Locals[s.Dest.Root].Ref || s.Binds())
	if !defines {
		c.use(s.Dest)
	}
	c.moved(s.A)
	c.moved(s.B)
	for _, arg := range s.Args {
		c.moved(arg)
	}
	if !defines {
		// The value is stored after the operands are moved: a borrow that the place
		// is reached through must still be good then. The owner of the place moved
		// into the place would hold itself.
		c.use(s.Dest)
	}
	entry := func(which int32) []Proj {
		return []Proj{anyIndex(), {Kind: ProjField, Field: which}}
	}
	switch s.Rv {
	case RvReplace:
		c.change(s.Base, []Proj{}, -1)
	case RvMapTake:
		c.entries(s.Base, -1)
	case RvMapEntry:
		// The map gets the entry when it has none, and its entries may move.
		c.entries(s.Base, d)
	case RvCopy:
		if s.A.Reads() {
			c.change(s.A.Place, []Proj{anyIndex()}, -1)
		}
	case RvClosure, RvDefer:
		// The function reaches everything it is given at once when it runs.
		c.alone(s.Passed(), func(i int) bool { return c.wholeOf(s.Func, i) })
		if s.Rv == RvDefer && s.Func >= 0 && int(s.Func) < len(c.names.byFunc) {
			// A call that is held back lends what it is given until it runs.
			for i, arg := range s.Passed() {
				c.unnamedIn(i, arg, c.names.byFunc[s.Func])
			}
		}
		if defines {
			if s.Rv == RvClosure {
				c.bind(s.Dest.Root, []reach{}, -1, true, false)
			}
			captures := c.literalCaptures(s)
			for i, arg := range s.Passed() {
				c.lend(s.Dest.Root, arg, s.Rv == RvDefer, i < captures)
			}
			return
		}
	case RvRunDefers:
		// What one deferred call writes, another was not lent. The calls run the last
		// one first, each to its end: a call that writes is harmless to one that was
		// deferred after it on every way through the function, which has run by then.
		for i, x := range s.Args {
			for j, y := range s.Args {
				if i == j || c.wholeDep(x.Place) < 0 || c.wholeDep(y.Place) < 0 || !c.deferredBefore(y.Place.Root, x.Place.Root) {
					continue
				}
				for _, w := range c.st[c.wholeDep(x.Place)].reach {
					for _, r := range c.st[c.wholeDep(y.Place)].reach {
						if w.writes && !w.deep && !r.keep && !(r.by != 0 && w.by == r.by) && hits(reach{place: w.place}, r) {
							c.say("deferred", "a deferred call writes what another deferred call was lent")
						}
					}
				}
			}
		}
		for _, arg := range s.Args {
			c.called(arg.Place)
		}
	}
	if !defines {
		if c.callersWindow(s.Dest) {
			// A slice parameter that the caller lent for reading is given another
			// window. What refers to its elements refers to storage of the caller,
			// which is there for the whole call and which the function cannot
			// change: nothing goes stale. The window must be one of a slice the
			// caller lent for reading, this parameter or another: a window of
			// anything else could outlive what it refers to, and nothing here would
			// follow it. The checker saw to that; this pass does not take its word.
			if !c.ofCaller(s) {
				c.say("parameter", "a slice parameter that was lent for reading is given something else than a window of a slice the caller lent for reading")
			}
			return
		}
		c.change(s.Dest, []Proj{}, -1)
		return
	}
	local := s.Dest.Root
	switch {
	case s.Rv == RvPointee || s.Rv == RvRawSlice:
		// What a raw pointer points at has no owner that this pass knows: the local
		// refers to nothing that can go stale here.
		c.bind(local, []reach{}, -1, true, false)
	case s.Binds():
		which := int32(entryValue)
		if s.Rv == RvMapKey {
			which = entryKey
		}
		made, through, ok := c.resolve(s.Base, entry(which))
		c.bind(local, made, through, ok, false)
	case s.Rv == RvUse:
		if s.A.Kind != OperandCopy {
			c.bind(local, []reach{}, -1, true, false)
			return
		}
		made, through, ok := c.resolve(s.A.Place, []Proj{})
		if through >= 0 && ok && !s.Flag && len(s.A.Place.Proj) == 0 {
			// The bits of another dependent local: it refers to what that one does,
			// holds included.
			made = []reach{}
			made = append(made, c.st[through].reach...)
			next := reaches{reach: made, from: make([]bool, len(c.deps)), lost: c.st[through].lost}
			copy(next.from, c.st[through].from)
			next.from[through] = true
			c.rebound(local)
			c.st[d] = next
			return
		}
		c.bind(local, made, through, ok, s.Flag)
	case s.Rv == RvWindow:
		made, through, ok := c.resolve(s.Base, []Proj{})
		c.bind(local, made, through, ok, false)
	case s.Rv == RvMapLookup || s.Rv == RvMapKey || s.Rv == RvMapValue:
		which := int32(entryValue)
		if s.Rv == RvMapKey {
			which = entryKey
		}
		made, through, ok := c.resolve(s.Base, entry(which))
		c.bind(local, made, through, ok, false)
	default:
		// A value that is made to be looked at refers to what it is made of.
		c.bind(local, []reach{}, -1, true, false)
		operands := []Operand{s.A, s.B}
		operands = append(operands, s.Args...)
		// An interface value that is lent a place holds its address, of whatever type
		// the place is: for writing always, and for reading when it owns no box, which
		// is what the emitter makes of a statement with Flag.
		byAddress := ((s.Rv == RvInterface || s.Rv == RvAs) && s.Mut) || (s.Rv == RvInterface && s.Flag)
		for i, o := range operands {
			if o.Kind == OperandCopy && ((byAddress && i == 0) || !T.IsCopy(o.Type)) {
				made, through, ok := c.resolve(o.Place, []Proj{})
				c.also(local, made, through, ok)
			}
		}
	}
}

// termStep follows the terminator of a block, and calls edge with the state on each
// way out.
func (c *staleCheck) termStep(t Term, edge func(to int32)) {
	c.operand(t.A)
	c.operand(t.X)
	c.operand(t.Y)
	for _, arg := range t.Args {
		c.operand(arg.Value)
	}
	switch t.Kind {
	case TermGoto:
		edge(t.Then)
	case TermBranch, TermIs:
		edge(t.Then)
		edge(t.Else)
	case TermSwitch:
		for _, to := range t.Targets {
			edge(to)
		}
	case TermCall, TermCallMethod, TermCallValue:
		c.alone(t.Args, func(i int) bool { return c.wholeArg(t, i) })
		c.unnamed(t)
		captures := 0
		if t.Kind == TermCall && t.Func >= 0 && int(t.Func) < len(c.p.Funcs) {
			captures = int(c.p.Funcs[t.Func].Captures)
		}
		if t.Kind == TermCallValue && t.A.Reads() {
			// The function may write what it captured.
			c.called(t.A.Place)
		}
		for i, arg := range t.Args {
			c.moved(arg.Value)
			if arg.Pass == PassLend && arg.Value.Reads() && c.p.Types.Under(arg.Value.Type) == types.KindFunc {
				// A function that is lent may be called.
				c.called(arg.Value.Place)
			}
			if arg.Pass == PassInout && arg.Value.Reads() {
				// The function may write what it was lent: the elements of a slice,
				// and anything else as a whole. A variable that a function literal
				// captured is the variable itself.
				if c.isSlice(arg.Value.Place) && i >= captures && !c.wholeArg(t, i) {
					c.change(arg.Value.Place, []Proj{anyIndex()}, -1)
				} else {
					c.change(arg.Value.Place, []Proj{}, -1)
				}
			}
		}
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
		for _, d := range t.Dests {
			c.result(d)
		}
		edge(t.Then)
	case TermAssert:
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
		edge(t.Then)
	case TermPanic:
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
	case TermCompare:
		if t.Unwind != 0 {
			edge(t.Unwind)
		}
		for _, d := range t.Dests {
			c.result(d)
		}
		edge(t.Then)
	case TermFind:
		edge(t.Else)
		if len(t.Dests) == 1 && c.wholeDep(t.Dests[0]) >= 0 && t.A.Reads() {
			made, through, ok := c.resolve(t.A.Place, []Proj{anyIndex(), {Kind: ProjField, Field: entryValue}})
			c.bind(t.Dests[0].Root, made, through, ok, false)
		}
		edge(t.Then)
	}
}

// deferredBefore reports whether a `defer` statement that gives one local its calls may
// run before one that gives another local its calls, on some way through the function:
// a call of the first may then still be waiting when a call of the second runs. A
// local whose statement is not found may be anything.
func (c *staleCheck) deferredBefore(first int32, second int32) bool {
	from, to := c.deferAt(first), c.deferAt(second)
	if len(from) == 0 || len(to) == 0 {
		return true
	}
	for _, a := range from {
		for _, b := range to {
			if c.leadsTo(a, b) {
				return true
			}
		}
	}
	return false
}

// deferAt returns where the `defer` statements are that give a local its calls, as a
// block and a statement.
func (c *staleCheck) deferAt(local int32) [][2]int {
	out := [][2]int{}
	for b, block := range c.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvDefer && !s.Dest.Global && len(s.Dest.Proj) == 0 && s.Dest.Root == local {
				out = append(out, [2]int{b, j})
			}
		}
	}
	return out
}

// leadsTo reports whether control may go from one statement to another: later in the
// same block, or in a block that a way out of the first one reaches.
func (c *staleCheck) leadsTo(from [2]int, to [2]int) bool {
	if from[0] == to[0] && to[1] > from[1] {
		return true
	}
	seen := make([]bool, len(c.f.Blocks))
	work := ways(c.f.Blocks[from[0]].Term)
	for next := 0; next < len(work); next++ {
		b := work[next]
		if int(b) < 0 || int(b) >= len(seen) || seen[b] {
			continue
		}
		if int(b) == to[0] {
			return true
		}
		seen[b] = true
		work = append(work, ways(c.f.Blocks[b].Term)...)
	}
	return false
}

// ways returns the blocks a terminator may go to, the way of a panic among them.
func ways(t Term) []int32 {
	out := []int32{}
	switch t.Kind {
	case TermReturn, TermUnreachable, TermResume, TermNone, TermPanic, TermTrap:
	case TermGoto, TermCall, TermCallMethod, TermCallValue, TermAssert, TermCompare:
		out = append(out, t.Then)
	case TermBranch, TermIs, TermFind:
		out = append(out, t.Then, t.Else)
	case TermSwitch:
		out = append(out, t.Targets...)
	default:
		// A terminator this pass does not know may go anywhere it names.
		out = append(out, t.Then, t.Else)
		out = append(out, t.Targets...)
	}
	if t.Unwind != 0 {
		out = append(out, t.Unwind)
	}
	return out
}

// join adds the state of one way into a block to what is known where it starts, and
// reports whether that changed anything.
func (c *staleCheck) join(to int32) bool {
	changed := !c.reached[to]
	c.reached[to] = true
	for d := range c.deps {
		have := &c.in[to][d]
		from := c.st[d]
		if from.lost && !have.lost {
			have.lost = true
			changed = true
		}
		if from.stale != 0 && (have.stale == 0 || from.stale < have.stale) {
			have.stale = from.stale
			changed = true
		}
		for i, is := range from.from {
			if is && !have.from[i] {
				have.from[i] = true
				changed = true
			}
		}
		for _, r := range from.reach {
			known := false
			for _, old := range have.reach {
				known = known || covers(old, r) || (samePlaces(old.place, r.place) && old.hold == r.hold && (old.deep || !r.deep))
			}
			if !known {
				before := have.lost
				c.add(have, r)
				changed = changed || !before || !have.lost
			}
		}
	}
	return changed
}

// walk follows one block from the state where it starts.
func (c *staleCheck) walk(b int, edge func(to int32)) {
	c.st = c.clone(c.in[b])
	c.block = b
	for j, s := range c.f.Blocks[b].Stmts {
		c.stmt = j
		c.stmtStep(s)
	}
	c.stmt = len(c.f.Blocks[b].Stmts)
	c.termStep(c.f.Blocks[b].Term, edge)
}

// run follows the function until nothing more is learned, and then reports.
func (c *staleCheck) run() {
	if len(c.f.Blocks) == 0 {
		return
	}
	c.reached[0] = true
	for changed := true; changed; {
		changed = false
		for b := range c.f.Blocks {
			if !c.reached[b] {
				continue
			}
			c.walk(b, func(to int32) {
				if c.join(to) {
					changed = true
				}
			})
		}
	}
	c.report = true
	for b := range c.f.Blocks {
		if c.reached[b] {
			c.walk(b, func(to int32) {})
		}
	}
}
