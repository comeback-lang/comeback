package lower

import (
	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file lowers a deferred call that is given a variable to keep: `defer f.Close()`, where `Close` takes `f` over.
//
// Where the function names the variable after the statement, the call takes it over when it runs, as a deferred
// function literal does (see late.go): the call is handed the holder of the variable, and takes the value out of it
// first. Where the function never names it again, the value goes to the call at the statement, which costs nothing.
//
// Two things decide between the two. The text foretells it, and is right for nearly every program: the variable is
// named below the statement, and never given another value there. Whether something needs the variable on a way that
// comes from the statement is read from the function once it is lowered. Where that says otherwise, the program is
// lowered again. A variable that is given another value before anything needs it went to the call, as in Go.

// A leaving is a value that a deferred call is given: which MIR statement moves it, or hands the call the holder that
// it waits for, and from where.
type leaving struct {
	block int32
	stmt  int
	place mir.Place
	key   int64 // of the place that the call is given, for waits
	late  bool  // the call waits for it
}

// A wrapsLater is a value that a deferred call takes over as a value of another type, an interface or an optional. The
// local stands for that value where the call is held back and never has it: the function behind the statement converts
// what it took over.
type wrapsLater struct {
	local int32
	from  mir.Operand
	first int32 // the first conversion
}

// waiting returns the places of a function that its deferred calls are given and take over when they run.
func (l *lowerer) waiting(fi int32, cf check.Func) []takenLate {
	out := []takenLate{}
	for _, h := range cf.Handed {
		if obj, fields := l.handedPlace(h); l.waitsItself(fi, cf, h, obj, fields) {
			out = append(out, takenLate{obj: obj, fields: fields})
		}
	}
	return out
}

// waitsItself reports whether a deferred call takes a place over when it runs. It is asked for each call: one may have
// the first value of a variable at the statement, and another one wait for the next value.
func (l *lowerer) waitsItself(fi int32, cf check.Func, h check.Handing, obj int32, fields []int32) bool {
	if l.atOnce[litKey(fi, obj)] {
		return false // its block ends before the function does
	}
	if l.handedTwice(cf, h, obj, fields) {
		return false // the ownership checker says so where the call is given both
	}
	key := litKey(fi, h.Place)
	return l.waits[key] || !l.leaves[key] && l.usedBelow(h, obj, fields)
}

// handedTwice reports whether a deferred call is given a place, or a part of it, a second time: as another argument,
// or by the function literal that is called.
func (l *lowerer) handedTwice(cf check.Func, h check.Handing, obj int32, fields []int32) bool {
	for _, other := range cf.Handed {
		if other.Call != h.Call || other.Place == h.Place {
			continue
		}
		if to, part := l.handedPlace(other); to == obj && (startsWith(part, fields) || startsWith(fields, part)) {
			return true
		}
	}
	lit, is := l.literal(l.strip(l.tree.Node(h.Call).A))
	if !is {
		return false
	}
	for _, c := range l.lits[lit] {
		if c.obj == obj && (startsWith(c.fields, fields) || startsWith(fields, c.fields)) {
			return true
		}
	}
	return false
}

// handedPlace returns the variable and the fields of a place that a deferred call is given. A method of an embedded
// field takes that field over, which the program does not name.
func (l *lowerer) handedPlace(h check.Handing) (int32, []int32) {
	obj, fields := l.capturedPlace(h.Place)
	callee := l.strip(l.tree.Node(h.Call).A)
	if n := l.tree.Node(callee); n.Kind == syntax.NodeSelector && l.strip(n.A) == h.Place && l.info.Sel[callee] != 0 {
		fields = append(fields, l.selection(l.info.Sel[callee]).Path...)
	}
	return obj, fields
}

// usedBelow reports whether the text of the program says that a deferred call has to wait for a place: the variable is
// named below the statement, and is given no other value there.
func (l *lowerer) usedBelow(h check.Handing, obj int32, fields []int32) bool {
	if t, _ := l.fieldsOf(obj, fields); l.info.Types.HoldsBorrow(t) {
		return false // what borrows is followed, and not read from the text
	}
	if len(l.named) == 0 {
		l.named, l.last = map[int32][]int{}, map[int32]int{}
		for i, n := range l.tree.Nodes {
			switch n.Kind {
			case syntax.NodeIdent:
				if at := l.info.Ref[i]; at != 0 && l.obj(at).Kind == check.ObjVar && l.obj(at).Func != -1 {
					l.named[at] = append(l.named[at], n.Span.Start)
				}
			case syntax.NodeAssign:
				for k := 0; k < l.tree.ListLen(n.A); k++ {
					if at := l.rootOf(l.tree.ListAt(n.A, k)); at != 0 && l.last[at] < n.Span.Start {
						l.last[at] = n.Span.Start
					}
				}
			}
		}
	}
	end := l.span(h.Call).End
	if l.last[obj] > end {
		return false
	}
	for _, at := range l.named[obj] {
		if at > end {
			return true
		}
	}
	return false
}

// rootOf returns the variable that a place starts at, or 0.
func (l *lowerer) rootOf(node int32) int32 {
	for {
		node = l.strip(node)
		switch n := l.tree.Node(node); n.Kind {
		case syntax.NodeIdent:
			return l.info.Ref[node]
		case syntax.NodeSelector, syntax.NodeIndex, syntax.NodeUnary, syntax.NodeSlice:
			node = n.A
		default:
			return 0
		}
	}
}

// waitsFor returns the number of the place that a deferred call takes over when it runs, for a value that the call is
// given, with how many steps lead to that place, those behind them being the ones from the place to the value. For any
// other value it is -1.
func (l *lowerer) waitsFor(call int32, v mir.Operand) (int, int) {
	h, is := l.handingOf(call, v)
	if !is {
		return -1, 0
	}
	if obj, fields := l.handedPlace(h); !l.waitsItself(l.fn, l.self(l.fn), h, obj, fields) {
		return -1, 0 // also where another call waits for the place
	}
	for i, taken := range l.late[l.fn] {
		if l.taking[i] < 0 {
			continue
		}
		if place := l.placeOf(taken); place.Root == v.Place.Root && under(v.Place, place) {
			return i, len(place.Proj)
		}
	}
	return -1, 0
}

// handingOf returns the place of a deferred call that a value is read from, if the call is given it to keep.
func (l *lowerer) handingOf(call int32, v mir.Operand) (check.Handing, bool) {
	if l.fn < 0 || !v.Reads() || v.Place.Global {
		return check.Handing{}, false
	}
	for _, h := range l.self(l.fn).Handed {
		if h.Call != call {
			continue
		}
		obj, fields := l.handedPlace(h)
		local, first, ok := int32(-1), 0, false
		if l.foreign(obj) {
			for i, c := range l.caps {
				if c.given && c.obj == obj && startsWith(fields, c.fields) {
					local, first = l.received[i], len(c.fields)
				}
			}
		} else if local, ok = l.locals[obj]; !ok {
			local = -1
		}
		steps := len(v.Place.Proj)
		if steps == len(fields)-first+1 && v.Place.Proj[steps-1].Kind == mir.ProjDeref {
			steps-- // what the place points at
		}
		if local != v.Place.Root || steps != len(fields)-first {
			continue
		}
		place := mir.LocalPlace(local)
		for _, f := range fields[first:] {
			place = mir.Field(place, int(f))
		}
		if under(v.Place, place) {
			return h, true
		}
	}
	return check.Handing{}, false
}

// under reports whether a place is another one, a field in it, or what such a one points at.
func under(p mir.Place, of mir.Place) bool {
	if p.Global != of.Global || p.Root != of.Root || len(p.Proj) < len(of.Proj) {
		return false
	}
	for i, step := range p.Proj {
		if i < len(of.Proj) && step != of.Proj[i] || i >= len(of.Proj) && step.Kind != mir.ProjField && (step.Kind != mir.ProjDeref || i < len(p.Proj)-1) {
			return false
		}
	}
	return true
}

// takenFirst takes what a deferred call was handed out of its holder, into a temporary of the function behind the
// statement, and returns that. What no argument of the call takes of it is freed when the call is over.
func (l *lowerer) takenFirst(slot int32, span source.Span) int32 {
	t := l.f.Locals[slot].Type
	own := l.temp(l.info.Types.Elem(t), span)
	l.emptied(slot, t, own, "a deferred call takes over a variable that holds nothing", span)
	return own
}

// partOf returns the value of a local that a call takes over: all of it, or the field that the steps lead to.
func partOf(local int32, rest []mir.Proj, t types.Type) mir.Operand {
	place := mir.LocalPlace(local)
	place.Proj = append(place.Proj, rest...)
	return mir.Move(place, t)
}

// givenLater is argument for the call of a `defer` statement: a place that the call takes over when it runs stays as it
// is until then.
func (l *lowerer) givenLater(node int32, want types.Type, after bool) mir.Operand {
	span := l.span(node)
	v, first := mir.Operand{}, l.info.Conv[node]
	if first == 0 || l.conv(first).Kind == check.ConvNone {
		v = l.value(node, want)
	} else {
		from := l.unlent(l.plain(node, types.Invalid), span)
		if late, _ := l.waitsFor(l.deferring, from); late >= 0 && !l.info.Types.IsCopy(from.Type) {
			to := first
			for l.conv(to).Next != 0 {
				to = l.conv(to).Next
			}
			if after {
				l.holdsAsWritten(from, span)
			}
			local := l.temp(l.conv(to).To, span)
			l.wraps = append(l.wraps, wrapsLater{local: local, from: from, first: first})
			return mir.Copy(mir.LocalPlace(local), l.conv(to).To)
		}
		l.goes(l.deferring, from, false)
		v = l.wrap(from, first, span)
	}
	if !after {
		return v
	}
	if late, _ := l.waitsFor(l.deferring, v); late >= 0 && !l.info.Types.IsCopy(v.Type) {
		l.holdsAsWritten(v, span)
		return v
	}
	return l.fixFor(l.deferring, v, span)
}

// holdsAsWritten borrows a variable that a deferred call takes over until every argument is computed: the call is to
// have it as it is where the argument is written, as reserve has it for an argument that is lent.
func (l *lowerer) holdsAsWritten(v mir.Operand, span source.Span) {
	local := l.stand(v.Place, v.Type, false, span)
	l.f.Locals[local].Lent = true
	l.asWritten = append(l.asWritten, local)
}

// fixFor is fix for a value that a call is given. A place that a deferred call takes over when it runs is not read
// before that.
func (l *lowerer) fixFor(call int32, v mir.Operand, span source.Span) mir.Operand {
	if l.deferring == call && !l.info.Types.IsCopy(v.Type) {
		if late, _ := l.waitsFor(call, v); late >= 0 {
			return v
		}
		l.goes(call, v, false)
	}
	return l.fix(v, span)
}

// goes notes a value that a deferred call is given. The MIR statement that moves it, or hands its holder over where
// late is set, comes next.
func (l *lowerer) goes(call int32, v mir.Operand, late bool) {
	h, is := l.handingOf(call, v)
	if !is {
		return
	}
	if obj, _ := l.handedPlace(h); !l.atOnce[litKey(l.fn, obj)] {
		l.leavings = append(l.leavings, leaving{block: l.cur, stmt: len(l.f.Blocks[l.cur].Stmts), place: v.Place, key: litKey(l.fn, h.Place), late: late})
	}
}

// neededLater finds the values that went to a deferred call where the statement stands although something needs them
// on a way that comes from there, and those that a call waits for though nothing does. The program is lowered again
// for them. What was found to be needed stays so.
func (l *lowerer) neededLater() {
	for _, g := range l.leavings {
		if l.waits[g.key] || g.late && l.leaves[g.key] {
			continue
		}
		if needs := l.needs(g); needs && !g.late {
			l.needed = append(l.needed, g.key)
		} else if !needs && g.late {
			l.unneeded = append(l.unneeded, g.key)
		}
	}
	l.leavings = []leaving{}
}

// needs follows a function from the statement that gave a value away to whatever names its place, or something that
// borrows from it, before the place has another value.
func (l *lowerer) needs(g leaving) bool {
	blocks := l.f.Blocks
	from := blocks[g.block].Stmts[g.stmt]
	place := g.place
	borrows := l.borrowersOf(place)
	names := func(p mir.Place) bool { return !p.Global && (borrows[p.Root] || meets(p, place)) }
	for i, arg := range from.Args {
		if from.Rv == mir.RvDefer && from.Passes[i] == mir.PassCopy && arg.Reads() && names(arg.Place) {
			return true // what is lent beside it has a message of its own
		}
	}
	seen := make([]bool, len(blocks))
	work := []int32{g.block}
	for next := 0; next < len(work); next++ {
		b := blocks[work[next]]
		first, ended := 0, false
		if next == 0 {
			first = g.stmt + 1
		}
		for j := first; j < len(b.Stmts) && !ended; j++ {
			s := b.Stmts[j]
			if next > 0 && work[next] == g.block && j == g.stmt {
				ended = true // the statement again: a loop, which has a message of its own
				break
			}
			if l.takenBy(s) >= 0 {
				continue // what waits goes into its holder where the function is left
			}
			for _, p := range mir.ReadBy(s) {
				if names(p) {
					return true
				}
			}
			ended = s.Kind == mir.StmtAssign && !s.Dest.Global && under(place, s.Dest) || s.Kind == mir.StmtEnd && holds(s.Locals, place.Root)
			if !ended && (s.Kind == mir.StmtAssign || s.Kind == mir.StmtSwap) && names(s.Dest) && !borrows[s.Dest.Root] {
				return true // a part of it is written
			}
		}
		if ended {
			continue
		}
		for _, p := range mir.ReadByTerm(b.Term) {
			if names(p) {
				return true
			}
		}
		for _, d := range b.Term.Dests {
			ended = ended || !d.Global && under(place, d)
		}
		if ended {
			continue
		}
		for _, to := range mir.Successors(b.Term) {
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return false
}

// borrowersOf returns the locals that may borrow from a place: those that stand for it or for a part of it, those that
// are made of one, and what a call returns that is given one.
func (l *lowerer) borrowersOf(place mir.Place) []bool {
	out := make([]bool, len(l.f.Locals))
	note := func(d mir.Place) bool {
		if d.Global || out[d.Root] || d.Root == place.Root || !l.f.Locals[d.Root].Dependent && !l.f.Locals[d.Root].Ref {
			return false
		}
		out[d.Root] = true
		return true
	}
	names := func(p mir.Place) bool { return !p.Global && (out[p.Root] || meets(p, place)) }
	for changed := true; changed; {
		changed = false
		for _, b := range l.f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind != mir.StmtAssign && s.Kind != mir.StmtBorrow || s.Rv == mir.RvDefer {
					continue
				}
				for _, p := range mir.ReadBy(s) {
					if names(p) && note(s.Dest) {
						changed = true
					}
				}
			}
			for _, p := range mir.ReadByTerm(b.Term) {
				for _, d := range b.Term.Dests {
					if names(p) && note(d) {
						changed = true
					}
				}
			}
		}
	}
	return out
}

// meets reports whether one of two places is the other, or a part of it.
func meets(a mir.Place, b mir.Place) bool {
	if a.Global || b.Global || a.Root != b.Root {
		return false
	}
	for i := 0; i < len(a.Proj) && i < len(b.Proj); i++ {
		if a.Proj[i] != b.Proj[i] {
			return false
		}
	}
	return true
}
