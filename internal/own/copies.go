package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The third part of the ownership checker follows the copies that function literals
// hold. A literal that is stored, returned or given away may run when the function that
// made it has returned, so it holds copies of the variables of copy types that it uses.
// In Go the literal and the function share those variables. Nothing is unsafe in the
// difference, and it is silent, so the programs that could tell are rejected:
//
//   - a literal changes its copy, and the variable is used again where the literal is
//     made, or later: read, assigned, or held by another literal;
//   - a literal only reads its copy, and the variable is assigned later, by the
//     function or by another literal.
//
// Later means on a path from the point where the literal is made, until the storage of
// the variable ends. A literal that keeps a count nobody else looks at is the common
// case, and it is right.
//
// A use counts when it is made through something that was given the variable before
// the literal was made: a borrow, a window, a function value that borrows, a deferred
// call. A copy that a deferred literal makes is made when the function ends, so only an earlier
// `defer` can use the variable later. A named result is read where the function returns. And a
// function literal that
// is held as a value may run again with the same variables, so in its body the end
// leads back to the start for what it captured: a literal made inside it that changes
// a copy of a captured variable is made several times, as in a loop.
//
// A literal like that takes a variable of a move type over. The function cannot use what the
// variable held any more, but it can give the variable another value, which the literal does not
// see: in Go it would. So that is followed like an assignment after a copy that is only read. A
// literal that is not kept, and gives the variable away, has it from where it is written as well: for
// that one another value counts where the literal is used afterwards.
//
// Two more forms have the same difference. A method value that is kept holds a copy of
// its receiver; when the method takes the receiver as `inout`, Go's method value shares
// the variable, so it is followed like a literal that changes its copy. And a copy of
// what an `inout` parameter stands for is a copy of a variable of the caller, whose
// uses this function cannot see: the copy itself is reported, where it is made.

// kept is one copy of a place that a function value holds.
type kept struct {
	place  mir.Place   // what was copied, as the function that is checked names it
	writes bool        // the literal assigns its copy
	lit    source.Span // the literal
	assign source.Span // where the literal assigns its copy, when that is known
	stored source.Span // where a literal that was held in a variable is stored, returned or given away
	block  int32       // where the function value is made
	stmt   int32
	method string // for a method value: the name of the method
	// started is set for a literal that a goroutine runs, and shipped for one that a
	// goroutine is given in another way.
	started bool
	shipped bool
	moved   bool // the literal took the variable over, and another value of it is what can differ
	// hands is set for a literal that is not kept and gives the variable away: the local that hands it the
	// value, plus one. The literal has the value from where it is written, and may run until its last use.
	hands int32
	// waits is the word `defer` of the statement whose call owns the value, for a literal that a deferred
	// call makes or is: it runs when the function returns.
	waits source.Span
	// late is set for a copy that a deferred literal makes, of a variable that it borrows: it is made
	// when the function ends, so only what runs or is read later than that can tell. again is the
	// place in the list of the same copy as the next run of the function that is checked finds it,
	// which comes after it, or 0.
	late  bool
	again int
}

// A holding is what a function hands to its deferred literals in place of a variable that one of them
// takes over: the local that has the variable while they run, and the place that is moved into it.
type holding struct {
	local int32
	place mir.Place
}

// holdings returns the holders of the variables that deferred literals take over.
func (c *checker) holdings() []holding {
	out := []holding{}
	for _, fill := range fillsOf(c.f) {
		if at := assigned(fill); c.f.Locals[at].Slot {
			out = append(out, holding{local: at, place: fill.Args[0].Place})
		}
	}
	return out
}

// standsFor returns the place of the function that a place of a holder stands for, and whether it is one
// of a holder: the program names the variable, wherever its value is.
func standsFor(list []holding, p mir.Place) (mir.Place, bool) {
	for _, h := range list {
		if p.Global || p.Root != h.local {
			continue
		}
		if len(p.Proj) == 0 {
			return h.place, true
		}
		return under(h.place, mir.Place{Proj: steps(mir.Payload(h.local, mir.AltPresent), p)}), true
	}
	return p, false
}

// what names the function value that holds a copy: a literal or a method value.
func (k kept) what() string {
	if k.method != "" {
		return "method value"
	}
	if k.started {
		return "goroutine"
	}
	return "literal"
}

// givesReceiver reports whether the function behind a method value gives the receiver that the value
// holds to the method: it takes the receiver out of its slot first.
func givesReceiver(f mir.Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvReplace && !s.Base.Global && s.Base.Root == f.Params[0] {
				return true
			}
		}
	}
	return false
}

// methodOf returns the name of the method behind the function of a method value,
// which is named `main.Counter.Add.value`.
func methodOf(symbol string) string {
	end := len(symbol)
	if end > 6 && symbol[end-6:] == ".value" {
		end -= 6
	}
	for i := end - 1; i >= 0; i-- {
		if symbol[i] == '.' {
			return symbol[i+1 : end]
		}
	}
	return symbol[:end]
}

// The ways a use of a variable can differ from Go once a literal holds a copy of it.
const (
	useRead     = iota // the function reads the variable
	useAssigned        // the function assigns it
	useHeld            // another literal takes a copy of it, or borrows it
	useChanged         // another literal assigns it
	useReturned        // the function returns it, a named result
	useThrough         // it is reached through something that borrowed it before
)

// strayed is one use of a variable that a literal holds a copy of.
type strayed struct {
	copy int // the copy, in the list of the function
	how  int
	span source.Span
	// What a useThrough goes through: how the loan was made, whether the variable is
	// written through it, where it was made and the variable that holds it.
	via    uint8
	writes bool
	made   source.Span
	user   int32
	bound  bool        // the use is a method value that is made
	runs   bool        // the use is a goroutine that is started, whose method changes its receiver
	last   source.Span // where the literal is used afterwards, for one that is not kept
	defers bool        // it is a deferred call that uses it there
	gone   bool        // the variable is given away there, so nothing uses it later
}

// firstWrite returns where a function assigns one of its parameters, or no span.
func firstWrite(f mir.Func, param int32) source.Span {
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && !s.Dest.Global && s.Dest.Root == param {
				return s.Span
			}
		}
		for _, d := range block.Term.Dests {
			if !d.Global && d.Root == param {
				return block.Term.Span
			}
		}
	}
	return source.Span{}
}

// rooted returns the place of an operand when it is read from a variable or a part of
// one, and false for a constant and for a package variable.
func rooted(o mir.Operand) (mir.Place, bool) {
	if o.Kind != mir.OperandCopy || o.Place.Global {
		return mir.Place{}, false
	}
	return o.Place, true
}

// takenOver returns the place of an operand that is moved out of a variable or a part of one.
func takenOver(o mir.Operand) (mir.Place, bool) {
	if o.Kind != mir.OperandMove || o.Place.Global {
		return mir.Place{}, false
	}
	return o.Place, true
}

// slots returns, for each local that hands a value to a literal which gives it away, the place that the
// value is moved out of. Such a literal finds its variable in an optional, which is empty afterwards.
func slots(f mir.Func) map[int32]mir.Place {
	out := map[int32]mir.Place{}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvBuild || s.Dest.Global || len(s.Dest.Proj) != 0 || !f.Locals[s.Dest.Root].Slot || f.Locals[s.Dest.Root].Ref || len(s.Args) != 1 {
				continue
			}
			if place, ok := takenOver(s.Args[0]); ok {
				out[s.Dest.Root] = place
			}
		}
	}
	return out
}

// unslotted returns what a statement that makes a function value hands to it. What a deferred call is
// handed stays in its optional until the function ends: the holders of the function follow it there,
// and awaited follows what the call owns.
func unslotted(given map[int32]mir.Place, s mir.Stmt) []mir.Arg {
	if s.Rv == mir.RvDefer {
		return s.Passed()
	}
	return throughSlots(given, s.Passed())
}

// throughSlots returns what a literal is given, with the variable in the place of an optional that
// hands it over.
func throughSlots(given map[int32]mir.Place, passed []mir.Arg) []mir.Arg {
	if len(given) == 0 {
		return passed
	}
	out := []mir.Arg{}
	for _, arg := range passed {
		if place, ok := given[whole(arg.Value)]; ok {
			arg = mir.Arg{Pass: mir.PassMove, Value: mir.Operand{Kind: mir.OperandMove, Place: place}}
		}
		out = append(out, arg)
	}
	return out
}

// takes returns the local that has the value which a function finds in an optional it is handed, or the
// parameter itself where the function is given the value as it is.
func takes(f mir.Func, param int32) int32 {
	taken, own := int32(-1), param
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			switch {
			case s.Kind != mir.StmtAssign || s.Dest.Global:
			case s.Rv == mir.RvReplace && !s.Base.Global && s.Base.Root == param && len(s.Base.Proj) == 0:
				taken = s.Dest.Root
			case s.Rv == mir.RvUse && taken >= 0 && s.A.Kind == mir.OperandMove && !s.A.Place.Global && s.A.Place.Root == taken:
				own = s.Dest.Root
			}
		}
	}
	return own
}

// startedMethod returns the method that a goroutine runs on what it is handed, where the method changes its
// receiver, and "" for everything else: the other values are worked out at the `go` statement in Go too.
func startedMethod(p mir.Program, f mir.Func, local int32) string {
	for _, block := range f.Blocks {
		t := block.Term
		if t.Kind != mir.TermCall || len(t.Args) == 0 || t.Args[0].Pass != mir.PassInout || whole(t.Args[0].Value) != local {
			continue
		}
		if t.Func >= 0 && int(t.Func) < len(p.Funcs) {
			return methodOf(p.Funcs[t.Func].Name)
		}
	}
	return ""
}

// rebinds reports whether what is written is on the way to what a method value holds, in front of a
// pointer: the method value was made with that pointer as it was, in Go as well.
func (k kept) rebinds(written mir.Place) bool {
	for i := len(written.Proj); i < len(k.place.Proj) && k.method != ""; i++ {
		if k.place.Proj[i].Kind == mir.ProjDeref {
			return true
		}
	}
	return false
}

// under returns the place a literal names when it names a part of what it captured:
// the place the function around it gave it, and the steps the literal adds.
func under(outer mir.Place, inner mir.Place) mir.Place {
	proj := []mir.Proj{}
	proj = append(proj, outer.Proj...)
	proj = append(proj, inner.Proj...)
	return mir.Place{Global: outer.Global, Root: outer.Root, Proj: proj}
}

// nested is how many literals deep, one inside the other, it is followed what they do. Every step goes
// to a literal that is written in the one before, so the walk ends by itself, and the limit is only
// there for a program that a program wrote.
const nested = 1000

// usedIn names a parameter of a function, for what within found there.
type usedIn struct {
	fn    int32
	param int32
}

// held returns the copies that function values take of the places a function passes
// along: the copies of an owning literal, and those made inside a literal that borrows,
// or that is called where it is written, which reach the variable of the function
// through what the literal captured. passed is what one statement hands to a function,
// with the function and how many of its first parameters are captures.
func (c *checker) held(fn int32, passed []mir.Arg, owning bool, span source.Span, depth int) []kept {
	out := []kept{}
	if fn < 0 || int(fn) >= len(c.p.Funcs) || depth > nested {
		return out
	}
	callee := c.p.Funcs[fn]
	if callee.Bound {
		// A method value holds its receiver as it was when it was made. For a method
		// that reads its receiver that is what Go does. For one that takes it as
		// `inout`, Go's method value shares the variable: a copy here is one that
		// every call changes.
		if !owning || len(passed) == 0 || len(callee.Params) == 0 || passed[0].Pass != mir.PassCopy && passed[0].Pass != mir.PassMove {
			return out
		}
		if givesReceiver(callee) {
			// The receiver was given away where the value was made, as a call of the method
			// gives it: what the variable is given later is another value, in Go as well.
			return out
		}
		place, ok := rooted(passed[0].Value)
		over, moved := takenOver(passed[0].Value)
		if !ok && !moved || callee.Locals[callee.Params[0]].ReadOnly {
			return out
		}
		if c.p.Types.Kind(c.p.Types.Underlying(callee.Locals[callee.Params[0]].Type)) == types.KindInterface {
			return out // in Go too the method value has the interface value as it is now
		}
		if moved {
			place = over
		}
		out = append(out, kept{place: place, writes: !moved, lit: span, method: methodOf(callee.Name), moved: moved})
		return out
	}
	for i, arg := range passed {
		// What cb makes for a deferred call hands all that it is given to the literal.
		if i >= len(callee.Params) || i >= int(callee.Captures) && !callee.Made {
			break
		}
		param := callee.Params[i]
		if place, moved := takenOver(arg.Value); moved && arg.Pass == mir.PassMove {
			own := takes(callee, param)
			if owning {
				mine := kept{place: place, lit: span, stored: callee.Kept, started: callee.Started, shipped: callee.Shipped, moved: true}
				if callee.Made {
					// What cb makes for a call that a goroutine runs.
					if mine.method = startedMethod(c.p, callee, own); mine.method == "" {
						continue
					}
				}
				out = append(out, mine)
				continue
			}
			// A literal that runs where it is written, and hands the value on to one that is kept.
			for _, k := range c.within(fn, own, depth+1) {
				k.place = under(place, k.place)
				out = append(out, k)
			}
			continue
		}
		place, ok := rooted(arg.Value)
		if !ok {
			continue
		}
		switch arg.Pass {
		case mir.PassCopy:
			if owning {
				mine := kept{place: place, writes: !callee.Locals[param].ReadOnly, lit: span, assign: firstWrite(callee, param), stored: callee.Kept, started: callee.Started, shipped: callee.Shipped}
				if callee.Once && !mine.writes {
					// This one runs once, so nothing is wrong where a literal inside it
					// changes a copy of the copy: the change is lost here. Of one that may
					// run more than once it is reported there.
					for _, k := range c.within(fn, param, depth+1) {
						if k.writes {
							inner := mine
							inner.place, inner.writes, inner.assign = under(place, k.place), true, k.assign
							out = append(out, inner)
						}
					}
				}
				out = append(out, mine)
			}
		case mir.PassRef, mir.PassInout:
			// The literal reaches the variable where it is: a copy that is made inside
			// it is a copy of the variable.
			for _, k := range c.within(fn, param, depth+1) {
				k.place = under(place, k.place)
				out = append(out, k)
			}
		}
	}
	return out
}

// within returns the copies that function values made inside a function take of what
// one of its parameters stands for. The places are those of the parameter, without its
// root.
func (c *checker) within(fn int32, param int32, depth int) []kept {
	if found, known := c.copied[usedIn{fn: fn, param: param}]; known {
		return found
	}
	out := []kept{}
	f := c.p.Funcs[fn]
	given := slots(f)
	add := func(found []kept) {
		for _, k := range found {
			if k.place.Root == param {
				k.place = mir.Place{Proj: k.place.Proj}
				out = append(out, k)
			}
		}
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer) {
				add(c.held(s.Func, unslotted(given, s), s.Rv == mir.RvClosure && s.Flag, s.Span, depth))
			}
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && f.Loop {
				// The call waits until the function around the loop returns, and that one goes on with its variable.
				add(c.awaited(f, s, given))
			}
		}
		if t := block.Term; t.Kind == mir.TermCall {
			add(c.held(t.Func, throughSlots(given, t.Args), false, t.Span, depth))
		}
	}
	c.copied[usedIn{fn: fn, param: param}] = out
	return out
}

// copies reports the uses of a variable that differ from Go because a function literal
// holds a copy of it.
func (c *checker) copies() {
	ls := borrows(c.p, c.f)
	holders := c.holdings()
	list := []kept{}
	made := [][][]int{}
	callers := map[int32]bool{}
	given := slots(c.f)
	for b, block := range c.f.Blocks {
		at := [][]int{}
		for j := 0; j <= len(block.Stmts); j++ {
			found, late := []kept{}, false
			if s, ok := ls.stmtAt(b, j); ok {
				if s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer) {
					found, late = c.held(s.Func, unslotted(given, s), s.Rv == mir.RvClosure && s.Flag, s.Span, 0), s.Rv == mir.RvDefer
					if s.Rv == mir.RvClosure && !s.Flag {
						found = append(found, c.handed(s, given)...)
					}
					if s.Rv == mir.RvDefer {
						found = append(found, c.awaited(c.f, s, given)...)
					}
				}
			} else if t := block.Term; t.Kind == mir.TermCall {
				found = c.held(t.Func, throughSlots(given, t.Args), false, t.Span, 0)
			}
			ids := []int{}
			for _, k := range found {
				k.place, _ = standsFor(holders, k.place)
				if _, _, ok := c.name(k.place); !ok {
					continue // a temporary of the compiler: no variable of the program
				}
				if c.lent(k.place.Root) || c.borrow(k.place.Root) {
					if k.moved {
						continue // nothing is taken over from there, which is an error of its own
					}
					// A copy of a variable that this function only reaches: one
					// message for a parameter or a borrow.
					if !callers[k.place.Root] {
						callers[k.place.Root] = true
						c.callers(k)
					}
					continue
				}
				late := late && k.waits.End == k.waits.Start // what the call owns is taken here
				k.block, k.stmt, k.late = int32(b), int32(j), late
				ids = append(ids, len(list))
				if late && c.again && c.capture(k.place.Root) {
					k.again = len(list) + 1
				}
				list = append(list, k)
				if k.again > 0 {
					k.late, k.again = false, 0
					list = append(list, k)
				}
			}
			at = append(at, ids)
		}
		made = append(made, at)
	}
	if len(list) == 0 {
		return
	}
	// What is held where each block starts: a copy is held from where it is made to
	// where the storage of its variable ends, on every path.
	in := [][]bool{}
	seen := []bool{}
	for range c.f.Blocks {
		in = append(in, make([]bool, len(list)))
		seen = append(seen, false)
	}
	// begun drops what was taken over in the turn of a loop that has ended where a block starts: the
	// name stands for the variable of the next turn there.
	begun := func(st []bool, b int) {
		for id, k := range list {
			if k.moved && c.f.Locals[k.place.Root].Turn == int32(b)+1 {
				st[id] = false
			}
		}
	}
	step := func(st []bool, b int, j int) {
		for _, a := range ls.accesses(b, j) {
			if a.how != accFree && a.how != accWrite || a.place.Global {
				continue
			}
			for id, k := range list {
				// The first value that a variable is given after a literal took it over is reported, and
				// what is done with that one has nothing to do with the literal.
				if (a.how == accFree || k.moved || k.rebinds(a.place)) && k.place.Root == a.place.Root && relate(a.place, k.place) != apart {
					st[id] = false
				}
			}
		}
		for _, id := range made[b][j] {
			st[id] = true
		}
	}
	seen[0] = true
	for changed := true; changed; {
		changed = false
		for b, block := range c.f.Blocks {
			if !seen[b] {
				continue
			}
			st := make([]bool, len(list))
			copy(st, in[b])
			begun(st, b)
			for j := 0; j <= len(block.Stmts); j++ {
				step(st, b, j)
			}
			for _, to := range succs(block.Term) {
				if !seen[to] {
					seen[to] = true
					changed = true
				}
				for id := range st {
					if st[id] && !in[to][id] {
						in[to][id] = true
						changed = true
					}
				}
			}
			if c.again && block.Term.Kind == mir.TermReturn {
				// The literal may run again: what a function value made in this run
				// holds of a captured variable is held when the next run starts.
				for id := range st {
					next := id
					if list[id].again > 0 {
						next = list[id].again
					}
					if st[id] && c.capture(list[id].place.Root) && !in[0][next] {
						in[0][next] = true
						changed = true
					}
				}
			}
		}
	}
	// What was lent before a copy is made, and is used after: the borrows of the
	// function, by the analysis that checks them.
	follows := len(ls.holders) > 0 && len(ls.list) > 0
	// Every use of a variable while a copy of it is held.
	found := []strayed{}
	for b, block := range c.f.Blocks {
		if !seen[b] {
			continue
		}
		st := make([]bool, len(list))
		copy(st, in[b])
		begun(st, b)
		lent := held{}
		later := [][]bool{}
		if follows && ls.reached[b] {
			lent = ls.nothing()
			lent.load(ls.in[b])
			later = make([][]bool, len(block.Stmts)+1)
			live := ls.after(b)
			for j := len(block.Stmts); j >= 0; j-- {
				keep := make([]bool, len(live))
				copy(keep, live)
				later[j] = keep
				ls.back(live, b, j)
			}
		}
		for j := 0; j <= len(block.Stmts); j++ {
			if lent.words > 0 && len(made[b][j]) > 0 {
				pending := c.pending(ls, &lent, later[j])
				for _, id := range made[b][j] {
					k := list[id]
					for lid, l := range ls.list {
						at, holder := standsFor(holders, l.place)
						if at.Global || relate(at, k.place) == apart {
							continue
						}
						writes, gone := l.kind == loanExcl || l.mut, false
						if writes && (l.via == viaDefer || l.via == viaClosure) {
							writes, gone = c.changedBehind(l, holder, steps(at, k.place))
						}
						if !k.writes && !writes || k.moved {
							continue // a copy that is only read, and a variable that is only read
						}
						span, user := source.Span{}, int32(-1)
						if !k.late {
							span, user, _ = ls.next(&lent, later[j], ls.defines(b, j), int32(lid), b, j)
						}
						for h := 0; h < len(pending) && user < 0; h++ {
							if pending[h] >= 0 && ls.holds(&lent, int32(h), int32(lid)) {
								// For a copy that a deferred literal makes this is all: of what was
								// lent before, only an earlier deferred call runs later.
								span, user = c.deferredAt(pending[h]), pending[h]
							}
						}
						if user < 0 {
							continue
						}
						found = append(found, strayed{copy: id, how: useThrough, span: span, via: l.via, writes: writes, made: l.span, user: user, gone: gone})
					}
				}
			}
			if lent.words > 0 {
				ls.step(&lent, b, j)
			}
			if j == len(block.Stmts) && block.Term.Kind == mir.TermReturn {
				// A named result is read where the function returns.
				for id, k := range list {
					if st[id] && k.writes && c.result(k.place.Root) {
						found = append(found, strayed{copy: id, how: useReturned, span: block.Term.Span})
					}
				}
			}
			making, bound, value := len(made[b][j]) > 0, false, source.Span{}
			if s, ok := ls.stmtAt(b, j); ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure {
				making = true
				bound = s.Func >= 0 && int(s.Func) < len(c.p.Funcs) && c.p.Funcs[s.Func].Bound
				value = s.Span
			}
			uses := ls.accesses(b, j)
			if j < len(block.Stmts) && c.handsLate(block.Stmts, j, holders) {
				uses = []access{} // what the deferred literals do is looked at where they are deferred
			}
			for _, a := range uses {
				if a.how == accFree || a.place.Global {
					continue
				}
				at, holder := standsFor(holders, a.place)
				if holder && (j == len(block.Stmts) || block.Stmts[j].Rv != mir.RvDefer) {
					continue
				}
				for id, k := range list {
					if !st[id] || k.late || relate(at, k.place) == apart || a.how == accWrite && k.rebinds(at) {
						continue
					}
					if k.moved {
						// Nothing but another value can stand there.
						if a.how != accWrite || holder || j < len(block.Stmts) && c.backFromLoop(block.Stmts[j]) >= 0 {
							continue
						}
						x := strayed{copy: id, how: useAssigned, span: a.span}
						if x.last = k.waits; k.waits.End > k.waits.Start {
							x.defers = true
						} else if k.hands > 0 {
							if lent.words == 0 || len(later) == 0 {
								continue
							}
							if x.last, x.defers = c.runsLater(ls, &lent, later[j], k.hands-1, b, j); x.last.End == x.last.Start {
								continue // it has run, and in Go too it was given the value before
							}
						}
						found = append(found, x)
						continue
					}
					if holder {
						// A deferred literal that is handed the variable, because it or another one
						// takes it over.
						s := block.Stmts[j]
						x := strayed{copy: id, how: useRead, span: a.span}
						if i := passedAt(s, a.place.Root); i >= 0 && c.changesTaken(s.Func, i, steps(at, k.place), true, 0) {
							x.how, x.gone = useAssigned, c.takesAt(s, i)
							if text, _, _ := c.name(k.place); x.gone || !strings.HasPrefix(text, c.p.File.Slice(a.span)) {
								// The literal names something else of the variable first.
								x.how, x.span = useChanged, deferring(c.p, s).Span
							}
						}
						if k.writes || x.how != useRead {
							found = append(found, x)
						}
						continue
					}
					// A value that is moved away is read, and nothing is assigned: whoever has
					// it now has what a copy holds of it. A function value that changes what it
					// takes over does so to the variable, in Go.
					how, changes := useRead, a.how.changes() && a.how != accMove
					if a.how == accBorrowMut || a.how == accLendMut {
						changes = c.changesLent(c.f, b, j, a.place, steps(a.place, k.place), 0)
					}
					given := a.how == accMove && c.givenToChange(c.f, b, j, a.place, steps(a.place, k.place), 0)
					switch {
					case given, changes && (making || a.captured):
						how = useChanged
					case changes:
						how = useAssigned
					case making || a.captured:
						how = useHeld
					}
					if !k.writes && how != useAssigned && how != useChanged {
						continue // a copy that is only read, and a variable that is only read
					}
					if bound && (how == useHeld || how == useChanged) {
						// A method value that is made: the use is all of it.
						found = append(found, strayed{copy: id, how: how, span: value, bound: true, gone: given})
						continue
					}
					runs, by := false, a.span
					if given && j < len(block.Stmts) {
						as, _ := c.startedWith(site{block: int32(b), stmt: int32(j), span: a.span}, a.place)
						if runs = as == startedOwned; !runs {
							by = block.Stmts[j].Span // the literal, and not where it uses the value
						}
					}
					found = append(found, strayed{copy: id, how: how, span: by, runs: runs, gone: given})
				}
			}
			// A literal that changes its copy, made while another holds one. Of two deferred calls the
			// one that comes first in the function runs last.
			for _, id := range made[b][j] {
				for other, k := range list {
					first, last := other, id
					if k.late {
						first, last = id, other
					}
					if other != id && st[other] && !list[first].moved && list[last].writes && !list[first].writes && relate(list[id].place, k.place) != apart {
						found = append(found, strayed{copy: first, how: useChanged, span: list[last].lit})
					}
				}
			}
			step(st, b, j)
		}
	}
	// One message for a variable: the first use in the source.
	first := map[int32]int{}
	roots := []int32{}
	for i, x := range found {
		root := list[x.copy].place.Root
		at, ok := first[root]
		if !ok {
			first[root] = i
			roots = append(roots, root)
			continue
		}
		if x.span.Start < found[at].span.Start {
			first[root] = i
		}
	}
	for _, root := range roots {
		c.strays(list, found[first[root]])
	}
}

// handed returns what a literal that is only called or lent takes over all the same, since it gives it
// away. A method value that does so has its receiver as it was where it was made, in Go as well.
func (c *checker) handed(s mir.Stmt, given map[int32]mir.Place) []kept {
	out := []kept{}
	if s.Func < 0 || int(s.Func) >= len(c.p.Funcs) || c.p.Funcs[s.Func].Bound {
		return out
	}
	for _, arg := range s.Passed() {
		if place, ok := given[whole(arg.Value)]; ok {
			out = append(out, kept{place: place, lit: s.Span, moved: true, hands: arg.Value.Place.Root + 1})
		}
	}
	return out
}

// awaited returns what a `defer` statement of a function gives to its call, since a literal gives it away that is
// deferred, or that the call is lent. The call owns it from the statement on.
func (c *checker) awaited(f mir.Func, s mir.Stmt, given map[int32]mir.Place) []kept {
	out := []kept{}
	for _, arg := range s.Passed() {
		if place, ok := given[whole(arg.Value)]; ok && arg.Pass == mir.PassMove {
			slot := arg.Value.Place.Root
			out = append(out, kept{place: place, lit: filledAt(f, slot), moved: true, hands: slot + 1, waits: source.Span{Start: s.Span.Start, End: s.Span.Start + len("defer")}})
		}
	}
	return out
}

// filledAt returns the function literal for which a slot is given its value.
func filledAt(f mir.Func, slot int32) source.Span {
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvBuild && !s.Dest.Global && s.Dest.Root == slot && len(s.Args) == 1 {
				return s.Span
			}
		}
	}
	return source.Span{}
}

// runsLater returns where the literal that is lent the local slot is used after a position, or no span, and
// whether it is by a deferred call.
func (c *checker) runsLater(ls loans, lent *held, later []bool, slot int32, b int, j int) (source.Span, bool) {
	pending := c.pending(ls, lent, later)
	for id, l := range ls.list {
		if l.place.Global || l.place.Root != slot {
			continue
		}
		for h, call := range pending {
			if call >= 0 && ls.holds(lent, int32(h), int32(id)) {
				return c.deferredAt(call), true
			}
		}
		if span, user, _ := ls.next(lent, later, []int32{}, int32(id), b, j); user >= 0 {
			return span, false
		}
	}
	return source.Span{}, false
}

// pending returns, for each holder, the local that stands for the deferred call which reaches it when
// it runs, or -1: the holder of the call, and the borrows, views and function values that the call
// was lent where they are.
func (c *checker) pending(ls loans, lent *held, later []bool) []int32 {
	out := []int32{}
	for h, on := range later {
		if on && c.isDeferHolder(ls.holders[h]) {
			out = append(out, ls.holders[h])
		} else {
			out = append(out, -1)
		}
	}
	for changed := true; changed; {
		changed = false
		for id, l := range ls.list {
			if l.place.Global || ls.number[l.place.Root] < 0 || out[ls.number[l.place.Root]] >= 0 {
				continue
			}
			for h, call := range out {
				if call >= 0 && ls.holds(lent, int32(h), int32(id)) {
					out[ls.number[l.place.Root]] = call
					changed = true
					break
				}
			}
		}
	}
	return out
}

// passedAt returns which of the values that a `defer` statement hands to its function is a local, as a
// whole, or -1.
func passedAt(s mir.Stmt, local int32) int {
	for i, arg := range s.Args {
		if whole(arg) == local {
			return i
		}
	}
	return -1
}

// changedBehind reports whether the function value or the deferred call that a loan was made for
// changes a part of what it was lent for writing, whose steps from there are given. holder says that
// it was lent the holder of a variable that deferred literals take over, and gone that it is the
// literal which takes the variable.
func (c *checker) changedBehind(l loan, holder bool, part []mir.Proj) (changes bool, gone bool) {
	for b, block := range c.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer && s.Rv != mir.RvClosure || s.Dest.Global || s.Dest.Root != l.holder {
				continue
			}
			if !holder {
				return c.changesLent(c.f, b, j, l.place, part, 0), false
			}
			if i := passedAt(s, l.place.Root); i >= 0 {
				changes = c.changesTaken(s.Func, i, part, true, 0)
				return changes, changes && c.takesAt(s, i)
			}
		}
	}
	return true, false
}

// changesLent reports whether what is made or called at a position of a function changes a part of a
// place that it is lent for writing: a function literal may write to other parts of it alone.
func (c *checker) changesLent(f mir.Func, b int, j int, lent mir.Place, part []mir.Proj, depth int) bool {
	if depth > nested {
		return true
	}
	fn, passed := int32(-1), []mir.Arg{}
	if block := f.Blocks[b]; j == len(block.Stmts) {
		if block.Term.Kind == mir.TermCall {
			fn, passed = block.Term.Func, block.Term.Args
		}
	} else if s := block.Stmts[j]; s.Kind == mir.StmtAssign && (s.Rv == mir.RvClosure || s.Rv == mir.RvDefer) {
		fn, passed = s.Func, s.Passed()
	}
	at := -1
	for i, arg := range passed {
		if arg.Value.Reads() && relate(arg.Value.Place, lent) != apart {
			if at >= 0 || arg.Pass != mir.PassInout || relate(arg.Value.Place, lent) != same {
				return true // it reaches the place in more than one way
			}
			at = i
		}
	}
	if fn < 0 || int(fn) >= len(c.p.Funcs) {
		return true
	}
	if at < 0 {
		found, changes := c.changesThrough(f, passed, lent, part, depth)
		return changes || !found
	}
	if callee := c.p.Funcs[fn]; callee.Made && at < len(callee.Params) {
		// What cb makes for a deferred call hands what it is lent on to the literal, which it
		// calls, or makes for the call that is given one.
		for i, block := range callee.Blocks {
			for k, s := range block.Stmts {
				for _, arg := range s.Passed() {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && whole(arg.Value) == callee.Params[at] {
						return c.changesLent(callee, i, k, mir.LocalPlace(callee.Params[at]), part, depth+1)
					}
				}
			}
			for _, arg := range block.Term.Args {
				if block.Term.Kind == mir.TermCall && whole(arg.Value) == callee.Params[at] {
					return c.changesLent(callee, i, len(block.Stmts), mir.LocalPlace(callee.Params[at]), part, depth+1)
				}
			}
		}
		return true
	}
	if at >= int(c.p.Funcs[fn].Captures) || c.p.Funcs[fn].Bound {
		return true // a function that is called with the place
	}
	return c.changesTaken(fn, at, part, false, depth+1)
}

// changesThrough follows a place that was lent for writing to a function value, as to the variable of
// `h := func() { p.n++ }`, into a statement that is passed the function value: `defer h()`, or a
// literal that calls it. It reports whether what is passed leads to the place, and whether it can
// change the part.
func (c *checker) changesThrough(f mir.Func, passed []mir.Arg, lent mir.Place, part []mir.Proj, depth int) (found bool, changes bool) {
	if depth > nested {
		return true, true
	}
	T := c.p.Types
	ls := borrows(c.p, f)
	for _, arg := range passed {
		if !arg.Value.Reads() || arg.Value.Place.Global {
			continue
		}
		by := f.Locals[arg.Value.Place.Root]
		if by.Kind == mir.LocalParam || !by.Ref && !by.Dependent && !by.Carried && !T.HoldsBorrow(by.Type) {
			continue // it borrows nothing of this function
		}
		made, b, j, known := ls.literal(arg.Value.Place.Root)
		if !known {
			return true, true
		}
		leads := false
		for _, taken := range made.Passed() {
			leads = leads || taken.Value.Reads() && relate(taken.Value.Place, lent) != apart
		}
		if leads {
			changes = c.changesLent(f, b, j, lent, part, depth+1)
		} else {
			leads, changes = c.changesThrough(f, made.Passed(), lent, part, depth+1)
		}
		found = found || leads
		if changes {
			return true, true
		}
	}
	return found, false
}

// handsLate reports whether a statement is one of the two that hand a variable to the deferred
// literals which take it over: the one that moves it into its holder, where the function is left, and
// the one in front of a `defer` statement that asks for a value in it.
func (c *checker) handsLate(stmts []mir.Stmt, j int, holders []holding) bool {
	s := stmts[j]
	if s.Kind != mir.StmtAssign && s.Kind != mir.StmtBorrow || s.Dest.Global {
		return false
	}
	for _, h := range holders {
		if s.Kind == mir.StmtAssign {
			if s.Dest.Root == h.local && fills(c.f, s) {
				return true
			}
			continue
		}
		if c.f.Locals[s.Dest.Root].Name != "" || relate(s.Base, h.place) == apart {
			continue
		}
		for _, next := range stmts[j+1:] {
			if next.Kind != mir.StmtAssign || next.Rv != mir.RvDefer {
				continue
			}
			if i := passedAt(next, h.local); i >= 0 && next.Args[i].Span == s.Span {
				return true
			}
			break
		}
	}
	return false
}

// lent reports whether a local is a parameter that the caller lent for writing: an
// `inout` parameter or receiver, which stands for a variable of the caller.
func (c *checker) lent(local int32) bool {
	for i, p := range c.f.Params {
		if p == local {
			l := c.f.Locals[p]
			return i >= int(c.f.Captures) && l.Ref && !l.ReadOnly
		}
	}
	return false
}

// borrow reports whether a local is a borrow that the function made: a variable that
// stands for a place of another one.
func (c *checker) borrow(local int32) bool {
	for _, p := range c.f.Params {
		if p == local {
			return false
		}
	}
	l := c.f.Locals[local]
	return l.Ref && l.Name != ""
}

// reached reports a method value that is kept with a copy of what a local borrow
// stands for: the method changes the copy, where Go's changes what the pointer points
// to. A literal that escapes cannot use a borrow at all; this is its method value.
func (c *checker) reached(k kept) {
	text, _, _ := c.name(k.place)
	name := "`" + text + "`"
	t := c.p.Types.String(mir.PlaceType(c.p, c.f, k.place))
	l := c.f.Locals[k.place.Root]
	d := diag.Diagnostic{Code: diag.CopyHeldApart}
	d.Message = name + " is a borrow, and a method value that is kept holds a copy of what it borrows"
	d.Primary = diag.Label{Span: k.lit, Text: "this method value may be called later, so it holds a copy of what " + name + " borrows: `" + k.method + "` changes that copy, and nothing else"}
	if l.Span.End > l.Span.Start && l.Name == text {
		d.Related = append(d.Related, diag.Label{Span: l.Span, Text: name + " borrows here: it stands for a place of another variable"})
	}
	d.Notes = []string{
		"a method value that is stored, returned or given away can be called when the function that made it has returned, so it holds a copy of a receiver of a copy type; it cannot hold a borrow, which ends with the function at the latest",
		"`" + k.method + "` takes its receiver as `inout`. In Go that is a pointer receiver, and the method value shares what the pointer points to: this program would behave differently there, and cb reports it in place of letting the difference pass in silence",
	}
	d.Help = []string{
		"keep a function that takes the receiver when it is called, as in `func(" + parameterFor(text) + " inout " + t + ") { ... }`, and give it the place at the call, with `&`",
		"a method value that is only called by the function that made it, as in `f := " + text + "." + k.method + "` and then `f(...)`, borrows and changes what " + name + " borrows",
	}
	c.diags = append(c.diags, d)
}

// callers reports a function value that is kept with a copy of what an `inout`
// parameter stands for. In Go the parameter is a pointer, and the function value
// shares the variable of the caller; what the caller does with its variable afterwards
// cannot be seen from here, so the copy is reported where it is made.
func (c *checker) callers(k kept) {
	if c.borrow(k.place.Root) {
		c.reached(k)
		return
	}
	text, _, _ := c.name(k.place)
	name := "`" + text + "`"
	t := c.p.Types.String(mir.PlaceType(c.p, c.f, k.place))
	param := c.f.Locals[k.place.Root]
	d := diag.Diagnostic{Code: diag.CopyHeldApart}
	span := c.word(k.lit)
	if k.method != "" {
		span = k.lit
		d.Message = name + " is lent by the caller, and a method value that is kept holds a copy of it"
		d.Primary = diag.Label{Span: span, Text: "this method value may be called later, so it holds a copy of " + name + ": `" + k.method + "` changes that copy, and not the variable of the caller"}
	} else {
		d.Message = name + " is lent by the caller, and a function literal that may run later holds a copy of it"
		d.Primary = diag.Label{Span: span, Text: "this literal may run later, so it holds a copy of " + name + ", and not the variable of the caller"}
	}
	if k.started {
		d.Message = name + " is lent by the caller, and a goroutine gets a copy of it"
		d.Primary.Text = "the goroutine runs this literal with a copy of " + name + ", and not with the variable of the caller"
	}
	if param.Span.End > param.Span.Start {
		d.Related = append(d.Related, diag.Label{Span: param.Span, Text: "`" + param.Name + "` is declared `inout`: it stands for a variable of the caller"})
	}
	if k.method == "" && k.writes && k.assign.End > k.assign.Start {
		d.Related = append(d.Related, diag.Label{Span: k.assign, Text: "and the literal changes its copy here: the variable of the caller stays as it is"})
	}
	if k.method != "" {
		d.Notes = []string{
			"a method value that is stored, returned or given away can be called when the function that made it has returned, so it holds a copy of a receiver of a copy type, and what is lent goes back to the caller when the function returns",
			"in Go the receiver is a pointer, and the method value shares the variable of the caller through it: this program would behave differently there, and cb reports it in place of letting the difference pass in silence",
		}
		d.Help = []string{
			"keep a function that takes the receiver when it is called, as in `func(" + parameterFor(text) + " inout " + t + ") { ... }`, and give it the variable at the call, with `&`",
			"or, to give the method value a value of its own, copy it before and use the copy: `mine := " + text + "`",
		}
		c.diags = append(c.diags, d)
		return
	}
	d.Notes = []string{
		"a function literal that is stored, returned or given away can run when the function that made it has returned, so it copies the variables of copy types that it uses, and what is lent goes back to the caller when the function returns",
		"in Go the parameter is a pointer, and the literal shares the variable of the caller through it: this program would behave differently there, and cb reports it in place of letting the difference pass in silence",
	}
	if k.started {
		d.Notes[0] = "a goroutine may run on when the function that started it has returned, and what is lent goes back to the caller then: so it gets copies of the variables of copied types that its function uses"
		d.Notes[1] = "in Go the parameter is a pointer, and the goroutine shares the variable of the caller through it: this program would behave differently there, and cb reports it in place of letting the difference pass in silence"
		d.Help = []string{"to give the goroutine a value of its own, copy it before the goroutine is started and use the copy in the literal: `mine := " + text + "`"}
	} else if k.writes {
		d.Help = []string{
			"give the literal the variable when it is called: a parameter `" + parameterFor(text) + " inout " + t + "`, and the variable at the call, with `&`",
			"or, to give the literal a value of its own to change, copy it before the literal and use the copy inside: `mine := " + text + "`",
		}
	} else {
		d.Help = []string{
			"to give the literal the value as it is now, copy it before the literal and use the copy inside: `mine := " + text + "`",
			"or give the literal the value when it is called: a parameter `" + parameterFor(text) + " " + t + "`",
		}
	}
	if c.f.Names(k.place.Root) && !c.f.NamesSelf(k.place.Root) && c.p.Types.HoldsBorrow(param.Type) && c.clauseWritten() && c.borrowsReturned() {
		// The clause names what the view borrows, and can name the view.
		d.Fixes = c.clauseFix(c.clauseNames(k.place.Root, ""), "to let the literal use the caller's `"+param.Name+"` where it is, name that in the clause: the caller then leaves it alone for as long as it uses the result")
	}
	c.diags = append(c.diags, d)
}

// givenToChange reports whether the move of a place at a position of a function gives it to a function
// value that changes a part of it, whose steps from the place are given: a literal that writes to the
// part, or gives it away to be written, or a kept method value or a goroutine whose method takes it
// as `inout`.
func (c *checker) givenToChange(f mir.Func, b int, j int, moved mir.Place, part []mir.Proj, depth int) bool {
	if depth > nested {
		return true // what is not known is reported, as an assignment is
	}
	block := f.Blocks[b]
	given := func(args []mir.Arg) int {
		for i, arg := range args {
			if arg.Value.Kind == mir.OperandMove && !arg.Value.Place.Global && relate(arg.Value.Place, moved) != apart {
				return i
			}
		}
		return -1
	}
	if j == len(block.Stmts) {
		t := block.Term
		i := given(t.Args)
		return i >= 0 && t.Kind == mir.TermCall && c.changesTaken(t.Func, i, part, false, depth)
	}
	s := block.Stmts[j]
	switch {
	case s.Kind != mir.StmtAssign:
		return false
	case s.Rv == mir.RvClosure || s.Rv == mir.RvDefer:
		i := given(s.Passed())
		return i >= 0 && c.changesTaken(s.Func, i, part, false, depth)
	case s.Rv != mir.RvBuild || s.Dest.Global || !f.Locals[s.Dest.Root].Slot:
		return false
	}
	// The slot goes into the function value, or into the call of the literal, a little later. That of a
	// variable which deferred literals take over goes to each literal that uses the variable: one of
	// them takes it, and any of them may change it before.
	handed := func(args []mir.Arg) int {
		for i, arg := range args {
			if arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == s.Dest.Root {
				return i
			}
		}
		return -1
	}
	found := false
	for _, block := range f.Blocks {
		for _, next := range block.Stmts {
			if next.Kind != mir.StmtAssign || next.Rv != mir.RvClosure && next.Rv != mir.RvDefer {
				continue
			}
			if i := handed(next.Passed()); i >= 0 {
				if c.changesTaken(next.Func, i, part, true, depth) {
					return true
				}
				found = true
			}
		}
		if i := handed(block.Term.Args); i >= 0 && block.Term.Kind == mir.TermCall {
			if c.changesTaken(block.Term.Func, i, part, true, depth) {
				return true
			}
			found = true
		}
	}
	return !found
}

// changesTaken reports whether a function changes a part of what it takes over with one of its
// captures. slot says that it is handed the value in a slot, and takes it out of there into a variable
// of its own. Of the deferred literals that are handed a variable, only one takes it, and the others
// use it in the slot.
func (c *checker) changesTaken(fn int32, i int, part []mir.Proj, slot bool, depth int) bool {
	if fn < 0 || int(fn) >= len(c.p.Funcs) || i >= len(c.p.Funcs[fn].Params) {
		return true
	}
	f := c.p.Funcs[fn]
	if slot && f.Made {
		// What cb makes for a deferred call hands the slot on to the literal.
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				for k, arg := range s.Passed() {
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvClosure && whole(arg.Value) == f.Params[i] {
						return c.changesTaken(s.Func, k, part, slot, depth+1)
					}
				}
			}
			if block.Term.Kind != mir.TermCall {
				continue
			}
			for k, arg := range block.Term.Args {
				if whole(arg.Value) == f.Params[i] {
					return c.changesTaken(block.Term.Func, k, part, slot, depth+1)
				}
			}
		}
	}
	taken, own := int32(-1), f.Params[i]
	if !slot && i >= int(f.Captures) {
		return false
	}
	if slot {
		own = -1
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				switch {
				case s.Kind != mir.StmtAssign || s.Dest.Global:
				case s.Rv == mir.RvReplace && !s.Base.Global && s.Base.Root == f.Params[i] && len(s.Base.Proj) == 0:
					taken = s.Dest.Root // the slot itself: `replace(&p.list, v)` takes a part of what is in it
				case s.Rv == mir.RvUse && taken >= 0 && s.A.Kind == mir.OperandMove && !s.A.Place.Global && s.A.Place.Root == taken:
					own = s.Dest.Root
				}
			}
		}
		if own < 0 && f.Locals[f.Params[i]].Holder == mir.NotHolder {
			return true
		}
	}
	asked := mir.Place{Root: own, Proj: part}
	if own < 0 {
		own = f.Params[i]
		asked = under(mir.Payload(own, mir.AltPresent), asked)
	}
	if slot || f.Once {
		// It runs once, so a literal inside it that changes a copy of the part is not reported where
		// this one is checked.
		for _, k := range c.within(fn, own, depth+1) {
			if k.writes && relate(mir.Place{Root: own, Proj: k.place.Proj}, asked) != apart {
				return true
			}
		}
	}
	ls := borrows(c.p, f)
	for b, block := range f.Blocks {
		for j := 0; j <= len(block.Stmts); j++ {
			for _, a := range ls.accesses(b, j) {
				if a.how == accFree || relate(a.place, asked) == apart {
					continue
				}
				if a.how == accMove {
					if c.givenToChange(f, b, j, a.place, steps(a.place, asked), depth+1) {
						return true
					}
					continue
				}
				if (a.how == accBorrowMut || a.how == accLendMut) && !c.changesLent(f, b, j, a.place, steps(a.place, asked), depth+1) {
					continue
				}
				first := slot && len(a.place.Proj) == 0 && j < len(block.Stmts) && block.Stmts[j].Rv == mir.RvUse && block.Stmts[j].A.Reads() && block.Stmts[j].A.Place.Root == taken
				if a.how.changes() && !first {
					return true
				}
			}
		}
	}
	return false
}

// steps returns what leads from a place to a part of it, and nothing where the second is all of the
// first, or more.
func steps(from mir.Place, to mir.Place) []mir.Proj {
	out := []mir.Proj{}
	for i, p := range to.Proj {
		if i >= len(from.Proj) {
			out = append(out, p)
		}
	}
	return out
}

// capture reports whether a local is a parameter that stands for a variable the
// function literal captured.
func (c *checker) capture(local int32) bool {
	for i, p := range c.f.Params {
		if p == local {
			return i < int(c.f.Captures)
		}
	}
	return false
}

// result reports whether a local is a named result of the function.
func (c *checker) result(local int32) bool {
	for _, r := range c.f.Results {
		if r == local && c.f.Locals[local].Name != "" {
			return true
		}
	}
	return false
}

// word returns the span of the keyword `func` a literal starts with: a label on the
// whole literal would cover its body.
func (c *checker) word(lit source.Span) source.Span {
	if lit.End-lit.Start > 4 {
		return source.Span{Start: lit.Start, End: lit.Start + 4}
	}
	return lit
}

// strays reports one use of a variable that a function literal holds a copy of.
func (c *checker) strays(list []kept, x strayed) {
	k := list[x.copy]
	if x.how == useHeld && covers(k.lit, x.span) || x.how == useThrough && covers(k.lit, x.made) {
		x.how, x.span = useHeld, k.lit // what this literal uses itself, when it is made once more
	}
	text, _, _ := c.name(k.place)
	name := "`" + text + "`"
	t := c.p.Types.String(mir.PlaceType(c.p, c.f, k.place))
	holds := "a function literal that holds a copy of it was made"
	if k.writes {
		holds = "a function literal that changes its own copy of it was made"
	}
	if k.moved {
		c.replaced(k, x, text)
		return
	}
	what, other := k.what(), "the other one"
	if k.method != "" {
		holds, other = "a method value that changes its own copy of it was made", "the method value"
	}
	if k.started {
		holds, other = "a goroutine that has a copy of it was started", "the goroutine"
		if k.writes {
			holds = "a goroutine that changes its own copy of it was started"
		}
	}
	// The use, when it is a function value that is made: a literal or a method value.
	user, another, at := "literal", "another function literal", c.word(x.span)
	switch {
	case x.runs:
		user, another, at = "goroutine", "a goroutine", x.span
		if k.method == "" && !k.started {
			other = "the literal"
		}
	case x.bound && k.method != "":
		user, another, other, at = "method value", "another method value", "the other one", x.span
	case x.bound:
		user, another, at = "method value", "a method value", x.span
		if !k.started {
			other = "the literal"
		}
	case k.method != "":
		another = "a function literal"
	}
	d := diag.Diagnostic{Code: diag.CopyHeldApart}
	switch x.how {
	case useRead:
		d.Message = name + " is read after " + holds
		d.Primary = diag.Label{Span: x.span, Text: "this reads the " + name + " of the function, which the " + what + " never changes"}
	case useAssigned:
		d.Message = name + " is assigned after " + holds
		d.Primary = diag.Label{Span: x.span, Text: "this does not reach the copy the " + what + " holds"}
	case useHeld:
		d.Message = name + " is used by " + another + " after " + holds
		d.Primary = diag.Label{Span: at, Text: "this " + user + " does not see what " + other + " does to its copy"}
	case useChanged:
		d.Message = name + " is changed by " + another + " after " + holds
		d.Primary = diag.Label{Span: at, Text: "what this " + user + " does to " + name + " does not reach the copy " + other + " holds"}
	case useReturned:
		d.Message = name + " is returned after " + holds
		d.Primary = diag.Label{Span: x.span, Text: "this returns the " + name + " of the function, which the " + what + " never changes"}
	}
	d.Related = []diag.Label{{Span: c.word(k.lit), Text: "this literal may run later, so it holds a copy of " + name}}
	if k.started {
		d.Related[0].Text = "the goroutine is given a copy of " + name + " here"
	} else if k.shipped {
		d.Related[0].Text = "a goroutine is given this literal, so it holds a copy of " + name
	}
	if k.stored.End > k.stored.Start && k.stored != d.Primary.Span && !k.started {
		// The literal is written like one that is only called: show what makes it one
		// that may run later.
		d.Related = append(d.Related, diag.Label{Span: k.stored, Text: "the literal is not only called: here it is stored, returned, given away or lent as the variable that holds it, so it may run later"})
		if k.shipped {
			d.Related[len(d.Related)-1].Text = "the literal is not only called: a goroutine has it from here on, and may run on when this function has returned"
		}
	}
	if k.method != "" {
		d.Related = []diag.Label{{Span: k.lit, Text: "this method value is kept, so it holds a copy of " + name + ": `" + k.method + "` changes that copy, and not " + name}}
	}
	if x.how == useThrough {
		c.through(&d, x, name, holds, what)
	}
	if c.again && x.how != useThrough && x.span.Start < k.lit.Start {
		d.Notes = append(d.Notes, "the function literal around this may run again, with the same "+name+": what one run does comes after the copies that an earlier run handed out")
	}
	if x.how == useHeld && x.span == k.lit {
		// The literal itself, in a later turn of a loop.
		d.Message = name + " is used by a function literal that is made several times, and each function value changes a copy of its own"
		d.Primary.Text = "every time this is reached, a function value is made with a copy of " + name + " as it is then"
		if k.method != "" {
			d.Message = name + " is the receiver of a method value that is made several times, and each one changes a copy of its own"
			d.Primary.Text = "every time this is reached, a method value is made with a copy of " + name + " as it is then: `" + k.method + "` changes that copy, and not " + name
		}
		if k.started {
			d.Message = name + " is used by a function literal that several goroutines run, and each one changes a copy of its own"
			d.Primary.Text = "every time this is reached, a goroutine is started with a copy of " + name + " as it is then"
		}
		d.Related = []diag.Label{}
		if c.again {
			d.Related = append(d.Related, diag.Label{Span: c.word(c.f.Span), Text: "this literal may run more than once, and every run reaches the literal inside it again"})
		}
	}
	if k.writes && k.assign.End > k.assign.Start {
		d.Related = append(d.Related, diag.Label{Span: k.assign, Text: "and it changes that copy here"})
	}
	with := "runs"
	if k.shipped {
		with = "is given"
	}
	notes := []string{
		"a function literal that is stored, returned or given away can run when the function that made it has returned, so it copies the variables of copy types that it uses",
		"in Go the literal and the function share one variable, and this program would behave differently there: cb reports it in place of letting the difference pass in silence",
	}
	if k.method != "" {
		notes = []string{
			"a method value that is stored, returned or given away can be called when the function that made it has returned, so it holds a copy of a receiver of a copy type",
			"`" + k.method + "` takes its receiver as `inout`. In Go that is a pointer receiver, and the method value shares the variable: this program would behave differently there, and cb reports it in place of letting the difference pass in silence",
		}
	}
	if k.started || k.shipped {
		notes = []string{
			"two goroutines never share a variable, so none has to wait until another is done with it: a function literal that a goroutine " + with + " gets copies of the variables of copied types that it uses",
			"in Go the goroutine and the function share one variable, and this program would behave differently there: cb reports it in place of letting the difference pass in silence",
		}
	}
	notes = append(notes, d.Notes...)
	d.Notes = notes
	switch {
	case x.gone:
		before := "the literal is made"
		switch {
		case k.method != "":
			before = "the method value is made"
		case k.started:
			before = "the goroutine is started"
		}
		d.Help = []string{"nothing can use " + name + " once it is given away: copy it before " + before + ", and use the copy there: `mine := " + text + "`"}
	case (k.started || k.shipped) && k.writes:
		alone := "then nothing else uses " + name + " once it is started"
		switch {
		case x.how == useHeld && x.span == k.lit && c.again:
			alone = "declare " + name + " inside the function literal that runs again, so that each goroutine has one"
		case x.how == useHeld && x.span == k.lit:
			alone = "declare " + name + " inside the loop, so that each goroutine has one"
		case k.shipped:
			alone = "then nothing else uses " + name + " once the function literal is made"
		}
		d.Help = []string{
			"do what needs the changed " + name + " in the goroutine, which has it",
			c.oneForAll(text, mir.PlaceType(c.p, c.f, k.place)),
			"a goroutine that keeps a count of its own is fine: " + alone,
		}
	case k.shipped:
		d.Help = []string{"make the literal and start the goroutine after the last change of " + name + ", so that its copy is the final value"}
	case k.started:
		d.Help = []string{
			"start the goroutine after the last change of " + name + ", so that its copy is the final value",
			"or show that it is a copy, with a parameter: `go func(" + parameterFor(text) + " " + t + ") { ... }(" + text + ")`",
		}
	case k.method != "":
		d.Help = []string{
			"keep a function that takes the receiver when it is called, as in `func(" + parameterFor(text) + " inout " + t + ") { ... }`, and give it `&" + text + "` at the call",
			"a method value that is only called by the function that made it, as in `f := " + text + "." + k.method + "` and then `f(...)`, borrows " + name + " and changes it",
		}
		if x.how == useRead {
			d.Help = append(d.Help, "a method value that keeps a value of its own is fine: then nothing else uses "+name+" once it is made")
		}
	case k.writes:
		d.Help = []string{
			"let the literal return the new value, and assign it where the literal is called, as in `" + text + " = f(" + text + ")`",
			"or give the literal the variable when it is called: a parameter `" + parameterFor(text) + " inout " + t + "`, and `&" + text + "` at the call",
		}
		if x.how == useRead {
			d.Help = append(d.Help, "a literal that keeps a count of its own is fine: then nothing else uses "+name+" once the literal is made")
		}
	default:
		d.Help = []string{
			"make the literal after the last change of " + name + ", so that its copy is the final value",
			"or give the literal the value when it is called: a parameter `" + parameterFor(text) + " " + t + "`",
		}
	}
	c.diags = append(c.diags, d)
}

// replaced reports another value for a variable that a function literal took over, or that a method
// value did whose method changes it.
func (c *checker) replaced(k kept, x strayed, text string) {
	name := "`" + text + "`"
	d := diag.Diagnostic{Code: diag.CopyHeldApart}
	holder, before := "function literal", "the literal is made"
	switch {
	case k.started:
		holder, before = "goroutine", "the goroutine is started"
	case k.method != "":
		holder, before = "method value", "the method value is made"
	}
	d.Message = name + " is given another value after a " + holder + " took it over"
	d.Primary = diag.Label{Span: x.span, Text: "this does not reach the " + strings.TrimPrefix(holder, "function ") + ", which goes on with the value it has"}
	first := diag.Label{Span: c.word(k.lit), Text: "this literal may run later, so it takes " + name + " over"}
	switch {
	case k.started:
		first.Text = "the goroutine takes " + name + " over here"
	case k.method != "":
		first = diag.Label{Span: k.lit, Text: "this method value is kept, so it takes " + name + " over"}
	case k.shipped:
		first.Text = "a goroutine is given this literal, so it takes " + name + " over"
	}
	d.Related = []diag.Label{first}
	if k.hands > 0 {
		d.Related[0].Text = "this literal gives " + name + " away, so it takes it over here"
		at := diag.Label{Span: x.last, Text: "and it may run here, afterwards"}
		if x.defers {
			at.Text = "and it may run when the function returns"
		}
		if k.waits.End > k.waits.Start {
			at.Text = "the deferred call runs when the function returns"
		}
		if covers(k.lit, x.last) || covers(x.last, k.lit) {
			// It is passed on in the statement that gives the variable another value further on.
			d.Related[0].Text += ", before the rest of the statement is worked out"
		} else {
			d.Related = append(d.Related, at)
		}
	} else if k.stored.End > k.stored.Start && !k.started {
		d.Related = append(d.Related, diag.Label{Span: k.stored, Text: "the literal is not only called: here it is stored, returned, given away or lent as the variable that holds it, so it may run later"})
	}
	t := mir.PlaceType(c.p, c.f, k.place)
	d.Notes = []string{
		c.p.Types.A(t) + " is moved and not copied, so a " + holder + " that may run when the function has returned takes the variable over",
		"in Go the " + holder + " and the function share one variable, and this program may behave differently there: cb reports it in place of letting the difference pass in silence",
	}
	if k.hands > 0 {
		d.Notes[0] = c.p.Types.A(t) + " is moved and not copied, so a function literal that gives one away has it from where the literal is written, and nothing else gives it away meanwhile"
	}
	if k.started {
		d.Notes[1] = "in Go the goroutine and the function share one variable, so a goroutine that is still at work sees the new value there: cb reports it in place of letting the difference pass in silence"
	}
	if k.method != "" {
		d.Notes[1] = "`" + k.method + "` takes its receiver as `inout`. In Go that is a pointer receiver, and the " + holder + " shares the variable: this program may behave differently there, and cb reports it in place of letting the difference pass in silence"
	}
	d.Help = []string{
		"to go on with another value here, give the first one a name of its own before " + before + ", and use that there: `mine := " + text + "`",
		"where the " + holder + " is meant to have the last value, make it after the last change of " + name,
	}
	if k.started {
		d.Help[1] = "where the goroutine is meant to have the last value, start it after the last change of " + name
	}
	c.diags = append(c.diags, d)
}

// covers reports whether a span is a part of another one.
func covers(all source.Span, part source.Span) bool {
	return all.Start <= part.Start && part.End <= all.End && part.End > part.Start
}

// through writes the words for a variable that is reached, after a literal took a copy
// of it, through something that was given the variable before: a borrow, a window, a
// function value that borrows it, or a deferred call.
func (c *checker) through(d *diag.Diagnostic, x strayed, name string, holds string, what string) {
	holder, _, named := c.name(mir.LocalPlace(x.user))
	reads := "this reads the " + name + " of the function, which the " + what + " never changes"
	changes := "what this does to " + name + " does not reach the copy the " + what + " holds"
	if at := c.deferredAt(x.user); x.via == viaDefer || at.End > at.Start {
		d.Message = name + " is read by a deferred call after " + holds
		d.Primary = diag.Label{Span: x.made, Text: "this runs when the function returns: it reads the " + name + " of the function, which the " + what + " never changes"}
		if x.writes {
			d.Message = name + " is changed by a deferred call after " + holds
			d.Primary.Text = "this runs when the function returns: what it does to " + name + " does not reach the copy the " + what + " holds"
		}
		if x.via == viaDefer {
			return
		}
		// The call reaches the variable through something that was made before it.
		d.Primary.Span = at
		label := diag.Label{Span: x.made, Text: "it reaches " + name + " through the borrow that is made here"}
		if x.via == viaClosure || x.via == viaMethod {
			label.Text = "it calls the function value that is made here, which uses the " + name + " of the function, not a copy"
		}
		d.Related = append(d.Related, label)
		return
	}
	switch x.via {
	case viaClosure, viaMethod:
		when, label := "a function value made before is called", "a function value is made here, before the "+what+": it uses the "+name+" of the function, not a copy"
		if named {
			when, label = "`"+holder+"` is called", "`"+holder+"` is made here, before the "+what+": it uses the "+name+" of the function, not a copy"
		}
		d.Message = name + " is read when " + when + ", after " + holds
		d.Primary = diag.Label{Span: x.span, Text: reads}
		if x.writes {
			d.Message = name + " is changed when " + when + ", after " + holds
			d.Primary.Text = changes
		}
		d.Related = append(d.Related, diag.Label{Span: x.made, Text: label})
		return
	}
	by, label := "a borrow", "the borrow of "+name+" is made here, before the "+what
	if named {
		by, label = "`"+holder+"`", "`"+holder+"` borrows "+name+" here, before the "+what
	}
	d.Message = name + " is read through " + by + " after " + holds
	d.Primary = diag.Label{Span: x.span, Text: reads}
	if x.writes {
		d.Message = name + " can be changed through " + by + " after " + holds
		d.Primary.Text = changes
	}
	d.Related = append(d.Related, diag.Label{Span: x.made, Text: label})
}

// deferredAt returns the word `defer` of the statement whose call a local stands for, or no span.
func (c *checker) deferredAt(local int32) source.Span {
	if !c.isDeferHolder(local) {
		return source.Span{}
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && !s.Dest.Global && s.Dest.Root == local {
				return source.Span{Start: s.Span.Start, End: s.Span.Start + len("defer")}
			}
		}
	}
	return source.Span{}
}

// parameterFor returns a name for the parameter that would take a place of the
// program: the place itself when it is a variable, the last field of `p.name`, and a
// plain name for anything else.
func parameterFor(place string) string {
	name := place
	for i := len(place) - 1; i >= 0; i-- {
		if place[i] == '.' {
			name = place[i+1:]
			break
		}
	}
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if !(ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch >= 0x80) {
			return "v"
		}
	}
	if name == "" {
		return "v"
	}
	return name
}
