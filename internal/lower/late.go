package lower

import (
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// This file lowers what a deferred call takes over when it runs: a function literal, and a call that is given a
// variable to keep, as `defer f.Close()` is (see handed.go). What is said here of a literal holds for both.
//
// A literal that a `defer` statement calls runs once, when the function returns, so its body
// may give away a variable of the function. The variable stays with the function until then.
// It moves into a holder, an optional, right before the deferred calls run, wherever the
// function is left after a `defer` statement that may have handed the holder to a literal. The
// literal that gives the variable away starts by taking the value out of the holder, into a
// variable of its own, as a literal that is given for a `once func` does. Every other deferred
// literal that names the variable is lent the holder, and uses what it holds.
//
// Where a literal gives away a field of a variable, the field alone moves, and the function goes
// on using the others. Two literals may so take over two fields.
//
// What no literal took over stays in the holder, as after a `defer` statement in a branch that
// was not reached. Drop elaboration frees it where the variable, or the field, has its place.
//
// The block of a variable may end before the function does, as at the end of every turn of a loop.
// The variable then has no place in which it could wait for the end of the function, so the deferred
// call takes it over where the statement stands, as it takes what a literal gives away that it is lent
// (see once.go), and owns it until it runs. Which variables these are is known once the function is
// lowered: where the storage of a holder ends after a `defer` statement that handed it to a literal,
// and before the deferred calls have run (see unwinds). The program is then lowered again.
//
// The ownership checker sees to it that the variable has a value from the `defer` statement
// on, and that no deferred call which names it runs after the one that takes it over (see
// own.late).

// takenLate is a place that a deferred literal of a function takes over: a variable of the
// function, or a field of one. The variable may belong to a function around this one, which is
// then a literal that was given the place, or a place that it lies in.
type takenLate struct {
	obj    int32
	fields []int32
}

// takenOver finds the places that the deferred literals of a function take over, and says so in
// what each of its deferred literals is handed.
func (l *lowerer) takenOver(fi int32) {
	l.enter(fi)
	cf := l.self(fi)
	lits := []int32{}
	for _, node := range cf.Defers {
		fn := l.strip(l.tree.Node(l.strip(l.tree.Node(node).A)).A)
		if l.tree.Node(fn).Kind != syntax.NodeFuncLit {
			continue
		}
		if lit, ok := l.literal(fn); ok {
			lits = append(lits, lit)
		}
	}
	all := []takenLate{}
	for _, lit := range lits {
		for _, c := range l.lits[lit] {
			if c.given && !l.goesAtOnce(fi, c.obj) {
				all = append(all, takenLate{obj: c.obj, fields: c.fields})
			}
		}
	}
	calls := l.waiting(fi, cf)
	all = append(all, calls...)
	if len(all) == 0 {
		return
	}
	// Where one literal gives a field away and another names the variable, the variable goes to
	// both of them, whole.
	found := []takenLate{}
	for _, taken := range all {
		for _, other := range calls {
			if other.obj == taken.obj && startsWith(taken.fields, other.fields) {
				taken.fields = other.fields
			}
		}
		for _, lit := range lits {
			for _, c := range l.lits[lit] {
				if c.obj == taken.obj && startsWith(taken.fields, c.fields) {
					taken.fields = c.fields
				}
			}
		}
		if lateOf(found, taken.obj, taken.fields) < 0 {
			found = append(found, taken)
		}
	}
	l.late[fi] = found
	for _, lit := range lits {
		caps, changed := []capture{}, false
		for _, c := range l.lits[lit] {
			at := lateOf(found, c.obj, c.fields)
			if at < 0 || c.once {
				caps = append(caps, c)
				continue
			}
			changed = true
			known := -1
			for i, other := range caps {
				if other.late == int32(at)+1 {
					known = i
				}
			}
			if known < 0 {
				known = len(caps)
				caps = append(caps, l.handedLate(found[at], int32(at), c.node))
			}
			if c.given {
				caps[known].given, caps[known].holder = true, mir.NotHolder
			}
		}
		if changed {
			l.lits[lit] = caps
			l.prog.Funcs[l.funcAt[lit]] = l.signature(l.prog.Funcs[l.funcAt[lit]].Name, l.info.Funcs[lit], caps)
		}
	}
}

// goesAtOnce reports whether a deferred call takes a variable over where the statement stands: the block of the
// variable may end before the call runs, as everything does that the body of a loop over a function has.
func (l *lowerer) goesAtOnce(fi int32, obj int32) bool {
	return l.info.Funcs[fi].Loop || l.atOnce[litKey(fi, obj)]
}

// endsEarly notes that the block of a variable may end while a deferred literal waits that takes it over.
func (l *lowerer) endsEarly(obj int32) {
	key := litKey(l.fn, obj)
	for _, known := range l.ending {
		if known == key {
			return
		}
	}
	l.ending = append(l.ending, key)
}

// lateOf returns the number of the place in a list that holds a place, or -1.
func lateOf(list []takenLate, obj int32, fields []int32) int {
	for i, taken := range list {
		if taken.obj == obj && startsWith(fields, taken.fields) {
			return i
		}
	}
	return -1
}

// handedLate returns what a deferred literal captures of a place that is taken over: the
// holder of the place, which is full when the literal runs.
func (l *lowerer) handedLate(taken takenLate, at int32, node int32) capture {
	c := capture{obj: taken.obj, fields: taken.fields, node: node, holder: mir.HolderFull, late: at + 1}
	c.typ, c.name = l.fieldsOf(taken.obj, taken.fields)
	c.typ = l.info.Types.Optional(c.typ)
	return c
}

// takesFirst makes the holders for what is there where the body starts: the parameters. Such a
// holder belongs to no block, as a parameter does not: what is left in it is freed with the
// parameters.
func (l *lowerer) takesFirst(fi int32) {
	for i, taken := range l.late[fi] {
		if local, ok := l.locals[taken.obj]; ok && l.taking[i] < 0 && !l.foreign(taken.obj) {
			l.vacant(l.takesOf(i, l.f.Locals[local].Span))
		}
	}
}

// takesLater makes the holders for a variable that is about to get its local, or for a place
// that a literal is about to unpack, where deferred literals take it over or fields of it. They
// come before the variable, so that it ends before they do.
func (l *lowerer) takesLater(obj int32, fields []int32, span source.Span) []int32 {
	out := []int32{}
	if l.fn < 0 {
		return out
	}
	for i, taken := range l.late[l.fn] {
		if taken.obj == obj && l.taking[i] < 0 && startsWith(taken.fields, fields) {
			out = append(out, l.takesOf(i, span))
		}
	}
	return out
}

// takesOf makes the holder for a place, which has no value yet.
func (l *lowerer) takesOf(i int, span source.Span) int32 {
	taken := l.late[l.fn][i]
	t, name := l.fieldsOf(taken.obj, taken.fields)
	l.f.Locals = append(l.f.Locals, mir.Local{Kind: mir.LocalTemp, Name: name, Type: l.info.Types.Optional(t), Holder: mir.HolderOpen, Slot: true, Span: span})
	l.taking[i] = int32(len(l.f.Locals) - 1)
	return l.taking[i]
}

// vacant has a holder hold nothing, where the variable that it goes with begins.
func (l *lowerer) vacant(holder int32) {
	local := l.f.Locals[holder]
	l.use(mir.LocalPlace(holder), mir.Zero(local.Type), local.Span)
}

// placeOf returns the place of the function being lowered that deferred literals take over.
func (l *lowerer) placeOf(taken takenLate) mir.Place {
	root, first := int32(-1), 0
	if l.foreign(taken.obj) {
		for i, c := range l.caps {
			if c.given && c.obj == taken.obj && startsWith(taken.fields, c.fields) {
				root, first = l.received[i], len(c.fields)
			}
		}
	} else if local, ok := l.locals[taken.obj]; ok {
		root = local
	}
	if root < 0 {
		broken("a deferred function literal gives away what the function around it does not have")
	}
	place := mir.LocalPlace(root)
	for _, f := range taken.fields[first:] {
		place = mir.Field(place, int(f))
	}
	return place
}

// handsOver returns what a deferred literal is given for a place that is taken over: the
// holder. The place itself is looked at here, since it has to have a value from here on.
func (l *lowerer) handsOver(c capture) mir.Arg {
	return l.handsHolder(int(c.late)-1, l.span(c.node))
}

// handsHolder is handsOver for the place of a number, which the program names at a span.
func (l *lowerer) handsHolder(i int, at source.Span) mir.Arg {
	if l.taking[i] < 0 {
		broken("a deferred function literal takes over a variable that is not there")
	}
	t := l.f.Locals[l.taking[i]].Type
	l.stand(l.placeOf(l.late[l.fn][i]), l.info.Types.Elem(t), false, at)
	v := mir.Copy(mir.LocalPlace(l.taking[i]), t)
	v.Span = at
	return mir.Arg{Value: v, Pass: mir.PassInout}
}

// takes returns the statement that moves a place into its holder, for the deferred calls.
// The place may have no value where no `defer` statement was reached that needs it.
func (l *lowerer) takes(i int, span source.Span) mir.Stmt {
	holder := l.taking[i]
	v := mir.Move(l.placeOf(l.late[l.fn][i]), l.info.Types.Elem(l.f.Locals[holder].Type))
	return mir.Stmt{Kind: mir.StmtAssign, Rv: mir.RvBuild, Dest: mir.LocalPlace(holder), Alt: mir.AltPresent, Args: []mir.Operand{v}, Flag: true, Span: span}
}

// takenBy returns the number of the place whose holder a statement fills, or -1.
func (l *lowerer) takenBy(s mir.Stmt) int {
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvBuild || !s.Flag || s.Dest.Global {
		return -1
	}
	return l.holderAt(s.Dest.Root)
}

// handedAt returns the number of the place whose holder a deferred call is handed, or -1.
func (l *lowerer) handedAt(arg mir.Operand) int {
	if !arg.Reads() || arg.Place.Global || len(arg.Place.Proj) > 0 {
		return -1
	}
	return l.holderAt(arg.Place.Root)
}

// holderAt returns the number of the place that a local is the holder of, or -1.
func (l *lowerer) holderAt(local int32) int {
	for i, holder := range l.taking {
		if holder == local {
			return i
		}
	}
	return -1
}

// alone reports whether a holder belongs to no block: that of a parameter does not.
func (l *lowerer) alone(holder int32) bool {
	i := l.holderAt(holder)
	return i >= 0 && l.f.Locals[l.placeOf(l.late[l.fn][i]).Root].Kind == mir.LocalParam
}

// inScope reports whether a local belongs to a block that is open.
func (l *lowerer) inScope(local int32) bool {
	for _, s := range l.scopes {
		if holds(s.locals, local) {
			return true
		}
	}
	return false
}
