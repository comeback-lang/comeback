package own

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the rule on results whose type has no zero value, in a function that
// defers function literals. Such a result may hold nothing when a panic passes, so a
// literal that names it is handed a holder, an optional that has the result where there is
// one (decision 17 of the plan of milestone 7):
//
//   - on every way from a `recover` that yielded a value, or may have, to the end of the
//     literal, the result is given a value, since the function returns it;
//   - the result is read only where it holds a value: after an assignment in the literal,
//     and where `recover` yielded none, which says that the function returns with its
//     results, or that a deferred call which ran before recovered the panic, and gave
//     them a value by this very rule.
//
// What the second point takes for granted about the function around the literal is in the
// kind of the holder; see HolderKind and Holding.

// A finding is what is known of the value that the latest call of `recover` yielded.
type finding uint8

const (
	never     finding = iota // no way leads here
	isNone                   // it yielded none
	isValue                  // it yielded a value
	eitherWay                // it may be one or the other
)

func (a finding) join(b finding) finding {
	switch {
	case a == never || a == b:
		return b
	case b == never:
		return a
	}
	return eitherWay
}

// A told is a variable of the type bool and what it tells of the value that the latest call
// of `recover` yielded, where it is true and where it is false.
type told struct {
	local int32
	yes   finding
	no    finding
}

// An answer is what a literal knows of its latest call of `recover`: the local with the
// value that it yielded and the one with the tag of that, each -1 before it is there, what
// the program has found out of the value, and the variables that tell of it. A variable that
// is not among these tells what is known without it. after says whether a call before that
// one may have yielded a value.
type answer struct {
	value int32
	tag   int32
	after bool
	known finding
	tells []told
}

// of returns what a variable tells.
func (a answer) of(local int32) told {
	for _, t := range a.tells {
		if t.local == local {
			return t
		}
	}
	return told{local: local, yes: a.known, no: a.known}
}

// with returns the answer where a variable tells something else.
func (a answer) with(t told) answer {
	tells := []told{}
	for _, old := range a.tells {
		if old.local != t.local {
			tells = append(tells, old)
		}
	}
	if t.yes != a.known || t.no != a.known {
		tells = append(tells, t)
	}
	a.tells = tells
	return a
}

// join returns what is known where two ways meet.
func (a answer) join(b answer) answer {
	out := answer{value: -1, tag: -1, after: a.after || b.after, known: a.known.join(b.known), tells: []told{}}
	if a.value == b.value {
		out.value = a.value
	}
	if a.tag == b.tag {
		out.tag = a.tag
	}
	add := func(local int32) {
		x, y := a.of(local), b.of(local)
		out = out.with(told{local: local, yes: x.yes.join(y.yes), no: x.no.join(y.no)})
	}
	for _, t := range a.tells {
		add(t.local)
	}
	for _, t := range b.tells {
		add(t.local)
	}
	return out
}

// same reports whether two answers know the same.
func (a answer) same(b answer) bool {
	if a.value != b.value || a.tag != b.tag || a.after != b.after || a.known != b.known || len(a.tells) != len(b.tells) {
		return false
	}
	for _, t := range a.tells {
		if b.of(t.local) != t {
			return false
		}
	}
	return true
}

// rescue is what is known at one point of a deferred literal: whether a `recover` may have
// yielded a value, and which of its holders surely hold one. owes says of each holder
// whether a way leads here on which both a value was yielded and the holder may be empty;
// before is owes as it was when recover was last called.
type rescue struct {
	reached bool
	stopped bool
	at      source.Span // the call of `recover` that stopped is about
	loose   bool        // what that call yielded was not tested yet
	full    []bool
	owes    []bool
	before  []bool
	asked   answer
}

func noAnswer() answer {
	return answer{value: -1, tag: -1, known: eitherWay, tells: []told{}}
}

func (r rescue) clone() rescue {
	r.full = bitsOf(r.full)
	r.owes = bitsOf(r.owes)
	r.before = bitsOf(r.before)
	return r
}

func bitsOf(list []bool) []bool {
	out := []bool{}
	out = append(out, list...)
	return out
}

// adds sets every bit of a list that is set in another one, and reports whether that
// changed anything.
func adds(list []bool, other []bool) bool {
	changed := false
	for i := range list {
		if other[i] && !list[i] {
			list[i] = true
			changed = true
		}
	}
	return changed
}

// meets adds what is known on another way to the same point, and reports whether that
// changed anything.
func (r *rescue) meets(other rescue) bool {
	if !r.reached {
		r.reached, r.stopped, r.at, r.loose, r.asked = true, other.stopped, other.at, other.loose, other.asked
		r.full, r.owes, r.before = bitsOf(other.full), bitsOf(other.owes), bitsOf(other.before)
		return true
	}
	changed := adds(r.owes, other.owes)
	if adds(r.before, other.before) {
		changed = true
	}
	if other.stopped && (!r.stopped || other.at.Start < r.at.Start) {
		r.stopped, r.at = true, other.at
		changed = true
	}
	if other.loose && !r.loose {
		r.loose = true
		changed = true
	}
	for i := range r.full {
		if r.full[i] && !other.full[i] {
			r.full[i] = false
			changed = true
		}
	}
	if kept := r.asked.join(other.asked); !kept.same(r.asked) {
		r.asked = kept
		changed = true
	}
	return changed
}

// gives returns how many statements and calls assign a local as a whole, or -1 for one that
// may change in another way too: something borrows it or has it for writing. A copy that is
// read, a part that is moved out and an argument that is lent to be read leave it as it is.
func gives(f mir.Func, local int32) int {
	on := func(p mir.Place) bool { return !p.Global && p.Root == local }
	changed := func(args []mir.Arg) bool {
		for _, arg := range args {
			if arg.Pass == mir.PassInout && arg.Value.Reads() && on(arg.Value.Place) {
				return true
			}
		}
		return false
	}
	if f.Locals[local].Ref || f.Locals[local].Dependent {
		return -1 // it stands for a place that the function does not know alone
	}
	given := 0
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			switch s.Kind {
			case mir.StmtAssign, mir.StmtBorrow:
				if on(s.Dest) {
					given++
				}
			case mir.StmtSwap:
				if on(s.Dest) {
					return -1
				}
			}
			switch {
			case s.Kind == mir.StmtDrop, s.Kind == mir.StmtEnd, s.Kind == mir.StmtAssign && s.Rv == mir.RvTag:
			case on(s.Base):
				return -1
			}
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure && s.Rv != mir.RvDefer {
				continue
			}
			for _, arg := range s.Args {
				if arg.Reads() && on(arg.Place) {
					return -1
				}
			}
		}
		if changed(b.Term.Args) {
			return -1
		}
		for _, d := range b.Term.Dests {
			if on(d) {
				given++
			}
		}
	}
	return given
}

// whole returns the local that an operand reads whole, or -1.
func whole(o mir.Operand) int32 {
	if o.Kind != mir.OperandCopy && o.Kind != mir.OperandMove || o.Place.Global || len(o.Place.Proj) > 0 {
		return -1
	}
	return o.Place.Root
}

// assigned returns the local that a statement assigns whole, or -1.
func assigned(s mir.Stmt) int32 {
	if s.Kind != mir.StmtAssign || s.Dest.Global || len(s.Dest.Proj) > 0 {
		return -1
	}
	return s.Dest.Root
}

// rescues holds a deferred literal to the rule on the results that it is handed through
// holders.
func (c *checker) rescues() {
	f := c.f
	holders := []int32{}
	for _, param := range f.Params {
		if f.Locals[param].Holder != mir.NotHolder {
			holders = append(holders, param)
		}
	}
	if len(holders) == 0 {
		return
	}
	at := func(local int32) int {
		for i, h := range holders {
			if h == local {
				return i
			}
		}
		return -1
	}
	// given has what gives says of a local, once it was asked.
	given := map[int32]int{}
	given[-1] = -1
	assigns := func(local int32) int {
		n, found := given[local]
		if !found {
			n = gives(f, local)
			given[local] = n
		}
		return n
	}
	// A local can stand for what a `recover` yielded when it has one value for as long as it
	// has any, and tell of it when every change of it is an assignment.
	stands := func(local int32) bool { return assigns(local) == 1 }
	tells := func(local int32) bool {
		return local >= 0 && f.Locals[local].Type == types.Bool && assigns(local) > 0
	}
	in := make([]rescue, len(f.Blocks))
	start := rescue{reached: true, full: []bool{}, owes: []bool{}, before: []bool{}, asked: noAnswer()}
	for _, h := range holders {
		start.owes = append(start.owes, false)
		start.before = append(start.before, false)
		start.full = append(start.full, f.Locals[h].Holder == mir.HolderFull)
	}
	in[0] = start
	// walk follows one block and calls edge with what is known on each way out of it.
	// With tell set it reports what breaks the rule.
	walk := func(i int, tell bool, edge func(to int32, st rescue)) {
		st := in[i].clone()
		b := f.Blocks[i]
		for _, s := range b.Stmts {
			to := assigned(s)
			if tells(to) {
				// Whatever the variable is given tells nothing by itself.
				now := told{local: to, yes: st.asked.known, no: st.asked.known}
				from := whole(s.A)
				switch {
				case s.Rv == mir.RvUse && s.A.Kind == mir.OperandConst && s.A.Value.Kind == constant.Bool:
					if s.A.Value.B {
						now.no = never
					} else {
						now.yes = never
					}
				case s.Rv == mir.RvUse && tells(from):
					now = st.asked.of(from)
				case s.Rv == mir.RvUnary && s.Op == mir.OpNot && tells(from):
					now = st.asked.of(from)
					now.yes, now.no = now.no, now.yes
				case s.Rv == mir.RvBinary && st.asked.tag >= 0 && from == st.asked.tag && s.B.Kind == mir.OperandConst && (s.Op == mir.OpEq || s.Op == mir.OpNe):
					// The one comparison of a tag that lowering writes is with the tag of none.
					if tag, ok := constant.ToInt(s.B.Value); ok && tag.Uint64() == mir.AltAbsent {
						now.yes, now.no = isNone, isValue
						if s.Op == mir.OpNe {
							now.yes, now.no = isValue, isNone
						}
					}
				}
				now.local = to
				st.asked = st.asked.with(now)
			}
			switch {
			case to < 0:
			case s.Rv == mir.RvBuild && at(to) >= 0:
				st.full[at(to)], st.owes[at(to)] = true, false
			case s.Rv == mir.RvUse && st.asked.value >= 0 && whole(s.A) == st.asked.value && stands(to):
				// The value goes to a variable, which is tested in its place.
				st.asked.value, st.asked.tag = to, -1
			case s.Rv == mir.RvTag && st.asked.value >= 0 && !s.Base.Global && len(s.Base.Proj) == 0 && s.Base.Root == st.asked.value:
				st.asked.tag = to
			}
		}
		t := b.Term
		for _, d := range t.Dests {
			if !d.Global && tells(d.Root) {
				st.asked = st.asked.with(told{local: d.Root, yes: st.asked.known, no: st.asked.known})
			}
		}
		// yieldsNone goes on where `recover` yielded none.
		yieldsNone := func() rescue {
			out := st.clone()
			out.stopped = st.asked.after
			out.owes = bitsOf(st.before)
			out.asked.known = isNone
			if !st.asked.after {
				out.loose = false
				for k, h := range holders {
					out.full[k] = out.full[k] || f.Locals[h].Holder == mir.HolderReturned
				}
			}
			return out
		}
		yieldsValue := func() rescue {
			out := st.clone()
			out.asked.known = isValue
			out.loose = false
			return out
		}
		// tested goes on where a variable of the type bool was found to be one or the other.
		tested := func(local int32, yes bool) rescue {
			tell := st.asked.of(local)
			found := tell.no
			if yes {
				found = tell.yes
			}
			out := st.clone()
			switch found {
			case isNone:
				out = yieldsNone()
			case isValue:
				out = yieldsValue()
			}
			if yes {
				tell.no = never
			} else {
				tell.yes = never
			}
			out.asked = out.asked.with(tell)
			return out
		}
		if t.Unwind != 0 {
			edge(t.Unwind, st)
		}
		switch t.Kind {
		case mir.TermCall:
			if callee := c.p.Funcs[t.Func]; callee.Name == "runtime.recovered" && int(callee.Pkg) < len(c.p.Packages) && c.p.Packages[callee.Pkg].Held && len(t.Dests) == 1 {
				// Until the value is tested, the panic may be stopped here.
				st.asked = noAnswer()
				st.asked.after = st.stopped
				if len(t.Dests[0].Proj) == 0 && stands(t.Dests[0].Root) {
					st.asked.value = t.Dests[0].Root
				}
				if !st.stopped {
					st.at = t.Span
				}
				st.stopped, st.loose = true, true
				st.before = bitsOf(st.owes)
				for k := range holders {
					st.owes[k] = st.owes[k] || !st.full[k]
				}
			}
			edge(t.Then, st)
		case mir.TermSwitch:
			if local := whole(t.A); local >= 0 && local == st.asked.value && len(t.Targets) == 2 {
				edge(t.Targets[mir.AltAbsent], yieldsNone())
				edge(t.Targets[mir.AltPresent], yieldsValue())
				return
			}
			for _, to := range t.Targets {
				edge(to, st)
			}
		case mir.TermBranch:
			if local := whole(t.A); tells(local) {
				edge(t.Then, tested(local, true))
				edge(t.Else, tested(local, false))
				return
			}
			edge(t.Then, st)
			edge(t.Else, st)
		case mir.TermIs, mir.TermFind:
			edge(t.Then, st)
			edge(t.Else, st)
		case mir.TermAssert:
			if k := at(whole(t.X)); t.Panic == mir.PanicHeld && k >= 0 {
				if tell && !st.full[k] {
					c.unsure(f.Locals[holders[k]], t.Span, st)
				}
				st.full[k], st.owes[k] = true, false
			}
			edge(t.Then, st)
		case mir.TermGoto, mir.TermCallMethod, mir.TermCallValue, mir.TermCompare:
			edge(t.Then, st)
		case mir.TermReturn:
			for k, h := range holders {
				if tell && st.owes[k] {
					c.owed(f.Locals[h], t.Span, st)
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for i := range f.Blocks {
			if in[i].reached {
				walk(i, false, func(to int32, st rescue) {
					if in[to].meets(st) {
						changed = true
					}
				})
			}
		}
	}
	for i := range f.Blocks {
		if in[i].reached {
			walk(i, true, func(to int32, st rescue) {})
		}
	}
}

// testedHow is what the messages say of a `recover` whose value the program does not test in
// a way that the compiler follows.
const testedHow = "the compiler sees whether `recover` yielded a value where the program tests what it yielded, as in `if v := recover() { ... }`, `recover() or { return }`, or `r == none` for a variable `r` that is given the value and never changed"

// resultType returns the type of the result that a holder is for.
func (c *checker) resultType(holder mir.Local) types.Type {
	return c.p.Types.Elem(c.p.Types.Underlying(holder.Type))
}

// why says why a result may hold nothing.
func (c *checker) why(holder mir.Local) string {
	T := c.p.Types
	t := c.resultType(holder)
	return T.A(t) + " has no zero value, so `" + holder.Name + "` holds nothing until it is assigned, and a panic may pass the function before that"
}

// failing returns how the program writes an error as the value of a result, where the
// result is the whole of one that can fail, and nothing otherwise.
func (c *checker) failing(holder mir.Local) string {
	T := c.p.Types
	t := c.resultType(holder)
	if T.Under(t) != types.KindResult {
		return ""
	}
	return "`" + holder.Name + " = err`, with an error of the type `" + T.String(T.Err(T.Underlying(t))) + "`, makes the function return that error"
}

// owed reports a way out of a deferred literal on which a panic was recovered and a result
// was not given a value.
func (c *checker) owed(holder mir.Local, end source.Span, st rescue) {
	key := "owed " + holder.Name
	if c.said[key] {
		return
	}
	c.said[key] = true
	name := "`" + holder.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.ResultNotGiven,
		Message: "the result " + name + " may hold no value after the panic is recovered here",
		Primary: diag.Label{Span: end, Text: "the deferred call ends here, and " + name + " was not given a value on every way from `recover`"},
		Related: []diag.Label{{Span: st.at, Text: "`recover` stops the panic here, and the function then returns " + name}},
		Notes:   []string{c.why(holder)},
	}
	if st.loose {
		d.Notes = append(d.Notes, testedHow)
	}
	d.Help = []string{"assign " + name + " on every way from `recover` to the end of the function literal, or end the way with `panic`"}
	if text := c.failing(holder); text != "" {
		d.Help = append(d.Help, text)
	}
	c.diags = append(c.diags, d)
}

// unsure reports the use of a result in a deferred literal where it may hold no value.
func (c *checker) unsure(holder mir.Local, span source.Span, st rescue) {
	key := "unsure " + holder.Name
	if c.said[key] {
		return
	}
	c.said[key] = true
	name := "`" + holder.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.ResultUnsure,
		Message: "the result " + name + " may hold no value in this deferred call",
		Primary: diag.Label{Span: span, Text: name + " is used here, and holds nothing when a panic passed the function before it was assigned"},
		Notes:   []string{c.why(holder)},
	}
	home, found := c.home(holder)
	inner, body := false, false
	for _, g := range c.p.Funcs {
		// A function literal that the deferred one holds is lent the result where it is
		// written: what `recover` yields inside it comes too late to say anything.
		inside := g.Span.Start > c.f.Span.Start && g.Span.End < c.f.Span.End && g.File == c.f.File
		holds := inside && !g.Made && g.Span.Start <= span.Start && span.End <= g.Span.End
		inner = inner || holds
		// Nothing but bodies of loops over functions around the use: the reader wrote
		// a loop, and no function literal.
		body = (body || !inner) && (!holds || g.Loop)
	}
	switch {
	case inner && body:
		d.Primary.Text = name + " is used here by the body of a loop over a function, and may hold nothing where the loop starts"
		d.Notes = append(d.Notes, "the body of a loop over a function borrows the variables it uses for the whole loop, also one that it only assigns: "+name+" has to hold a value where the loop starts")
		d.Help = []string{"give " + name + " a value in the deferred function literal before the loop"}
	case inner:
		d.Primary.Text = name + " is used here by a function literal inside the deferred one, and may hold nothing where that is written"
		d.Notes = append(d.Notes, "a `recover` in the inner function literal says nothing about "+name+": it yields none also while a panic passes the function that "+name+" is a result of")
		d.Help = []string{"ask `recover` in the deferred function literal itself, and write the inner one where " + name + " holds a value"}
	case found && home.moved.End > 0:
		// It holds a value at the `defer` statement, and loses it after that.
		t := c.resultType(holder)
		d.Primary.Text = name + " is used here, and holds nothing when a panic leaves the function after " + name + " was moved"
		d.Related = []diag.Label{{Span: home.moved, Text: name + " is moved here"}}
		d.HelpAt = home.moved
		d.Notes = []string{c.p.Types.WhyMoves(t) + ". A deferred call also runs when a panic leaves the function, and nothing gives " + name + " a value back on that way"}
		d.Help = []string{}
		if returning(c.p.File, home.moved) {
			d.Help = append(d.Help, computeFirst(name))
		}
		d.Help = append(d.Help, "leave a value behind: write `replace(&"+holder.Name+", value)` in the place of "+name)
		if c.p.Types.Cloneable(t) {
			d.Help = append(d.Help, "or move a copy of it: `clone("+holder.Name+")`")
		}
	case st.stopped:
		d.Primary.Text = name + " is used here, where a panic may have been recovered, and holds nothing if that came before it was assigned"
		d.Related = []diag.Label{{Span: st.at, Text: "`recover` may have stopped a panic here"}}
		if st.loose {
			d.Notes = append(d.Notes, testedHow)
		}
		d.Help = []string{"give " + name + " a value first"}
	case holder.Holder == mir.HolderOpen && !home.fails:
		d.Notes = append(d.Notes, "the function also returns where "+name+" holds no value, which is a mistake of its own")
		d.Help = []string{"give " + name + " a value in the function before the `defer` statement"}
	case holder.Holder == mir.HolderOpen:
		d.Notes = append(d.Notes, "the function also returns where "+name+" was not assigned, with an error: "+name+" then holds nothing although no panic passes")
		d.Help = []string{"give " + name + " a value in the function before the `defer` statement, or use it only after an assignment in the deferred call"}
	case !c.f.Recovers:
		d.Help = []string{"write the `defer` statement below the assignment that gives " + name + " its value: the deferred call then runs only where " + name + " holds one"}
	default:
		d.Help = []string{
			"ask `recover` first: where it yields none, the function returns and " + name + " holds its value",
			"or give " + name + " a value before the `defer` statement",
		}
	}
	c.diags = append(c.diags, d)
}

// A home is what the messages about a deferred literal say of the function whose result it
// is handed: whether that function can return an error, and the move that leaves the result
// without a value after the `defer` statement, where it held one.
type home struct {
	fails bool
	moved source.Span
}

// deferring returns the function that a `defer` statement names: the one that its record
// runs, or the one that this calls where the compiler made it to hold the arguments.
func deferring(p mir.Program, s mir.Stmt) mir.Func {
	f := p.Funcs[s.Func]
	if f.Made {
		for _, b := range f.Blocks {
			if b.Term.Kind == mir.TermCall {
				return p.Funcs[b.Term.Func]
			}
		}
	}
	return f
}

// home finds the function that defers the function literal, by the holder of its result.
func (c *checker) home(holder mir.Local) (home, bool) {
	for _, g := range c.p.Funcs {
		for i, b := range g.Blocks {
			for j, s := range b.Stmts {
				if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || deferring(c.p, s).Name != c.f.Name {
					continue
				}
				out := home{}
				if len(g.Results) == 1 {
					out.fails = c.p.Types.Under(g.Locals[g.Results[0]].Type) == types.KindResult
				}
				for _, fill := range fillsOf(g) {
					if g.Locals[assigned(fill)].Name != holder.Name || !handed(s, assigned(fill)) {
						continue
					}
					facts := analyze(c.p, g)
					at, _ := facts.paths.find(fill.Args[0].Place)
					if !facts.reached[i] || !facts.holdsAll(facts.Trace(int32(i)).Before[j], at) {
						return out, true
					}
					w := ways{facts: facts, f: g}
					w.after(int32(i), j, func(t mir.Term, st state, returns bool) {
						if returns || out.moved.End > 0 {
							return // a way to a `return` leads past the point where a panic would come
						}
						if from := facts.emptiedBy(st, at); from != noSite {
							out.moved = facts.sites[from].span
						}
					})
					return out, true
				}
				return out, true
			}
		}
	}
	return home{}, false
}

// fillsOf returns the statements of a function that move a result into its holder, one for
// each holder.
func fillsOf(f mir.Func) []mir.Stmt {
	out := []mir.Stmt{}
	seen := map[int32]bool{}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if fills(f, s) && !seen[assigned(s)] {
				seen[assigned(s)] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// emptiedBy returns the move that left a path, or a part of it, without a value, or noSite.
func (facts *Facts) emptiedBy(st state, at int32) int32 {
	if st.bits[at] != holds && st.from[at] != noSite {
		return st.from[at]
	}
	for _, k := range facts.paths.list[at].kids {
		if from := facts.emptiedBy(st, k); from != noSite {
			return from
		}
	}
	return noSite
}

// handed reports whether a deferred call is given a place of the function: the local h,
// as a whole.
func handed(s mir.Stmt, h int32) bool {
	for _, arg := range s.Args {
		if whole(arg) == h {
			return true
		}
	}
	return false
}

// unpaid reports a result that a holder is for and that may hold nothing where a panic
// comes out of the function while a deferred call is pending which can stop the panic and
// does not know the result: then nothing gives it a value.
func (c *checker) unpaid(facts Facts) {
	if !c.f.Stops {
		return
	}
	for _, b := range c.f.Blocks {
		for _, fill := range b.Stmts {
			if !fills(c.f, fill) || c.f.Locals[assigned(fill)].Slot {
				continue
			}
			h := assigned(fill)
			result := fill.Args[0].Place.Root
			at, _ := facts.paths.find(mir.LocalPlace(result))
			for i, d := range c.f.Blocks {
				for j, s := range d.Stmts {
					if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !c.p.Funcs[s.Func].Recovers || handed(s, h) || !facts.reached[i] {
						continue
					}
					if t, from, found := c.emptied(facts, at, int32(i), j); found {
						c.lost(facts, problem{at: at, place: mir.LocalPlace(result), from: from}, t, s)
					}
				}
			}
		}
	}
}

// fills reports whether a statement moves a result into its holder, for the deferred calls.
func fills(f mir.Func, s mir.Stmt) bool {
	h := assigned(s)
	return h >= 0 && s.Rv == mir.RvBuild && f.Locals[h].Holder != mir.NotHolder && !f.Locals[h].Ref
}

// lentBeside reports a result that a deferred function literal is handed for its run, to
// give it a value after a panic, while something else still has a borrow of the result: the
// result is not in its place while the deferred calls run. name is the variable that holds
// the borrow, if one does, and deferred is set when a deferred call does.
func (c *checker) lentBeside(x clash, l loan, name string, deferred bool) {
	result := c.f.Locals[l.place.Root]
	if c.said["beside "+result.Name] {
		return
	}
	c.said["beside "+result.Name] = true
	if c.f.Locals[assigned(c.f.Blocks[x.block].Stmts[x.stmt])].Slot {
		c.besideLate(x, l, name, deferred)
		return
	}
	named := "`" + result.Name + "`"
	d := diag.Diagnostic{
		Code:    diag.ResultLentBeside,
		Message: "the result " + named + " is given to a deferred function literal, and something else still borrows it then",
		Primary: diag.Label{Span: l.span, Text: named + " is borrowed here, until the function has returned"},
		Notes: []string{
			"the literal can run after a panic, when " + named + " may hold no value, and " + c.p.Types.A(result.Type) + " has no zero value: so when the function is left, " + named + " is handed to the literal, which gives it back when it has run",
			"until then nothing else can read or change " + named,
		},
		Help: []string{"do this work in the deferred function literal that names " + named + ": it can use the result as well as assign it"},
	}
	switch {
	case l.via == viaDefer:
		d.Message = "the result " + named + " is given to a deferred function literal, and another deferred call borrows it"
		d.Primary.Text = "another deferred call uses " + named + " here, when the function returns"
	case name != "":
		d.Message = "the result " + named + " is given to a deferred function literal, and `" + name + "` still borrows it then"
		d.Primary.Text = "`" + name + "` borrows " + named + " here"
		if l.via == viaClosure || l.via == viaMethod {
			d.Primary.Text = "`" + name + "` uses " + named + " here"
		}
		if x.use.End > x.use.Start && x.use != l.span {
			used := "and `" + name + "` is used here, after " + named + " was handed over"
			if deferred {
				used = "and a deferred call uses `" + name + "`, when the function returns"
			}
			d.Related = append(d.Related, diag.Label{Span: x.use, Text: used})
		}
	}
	if s, found := c.keeper(x); found {
		at := source.Span{Start: s.Span.Start, End: s.Span.Start + len("defer")}
		does := "uses "
		literal := deferring(c.p, s)
		for _, b := range literal.Blocks {
			for _, given := range b.Stmts {
				if to := assigned(given); to >= 0 && given.Rv == mir.RvBuild && literal.Locals[to].Holder != mir.NotHolder && literal.Locals[to].Name == result.Name {
					does = "assigns "
				}
			}
		}
		d.Related = append(d.Related, diag.Label{Span: at, Text: "this deferred function literal " + does + named})
	}
	c.diags = append(c.diags, d)
}

// keeper returns the `defer` statement whose function literal is handed the holder that the
// statement of a clash fills.
func (c *checker) keeper(x clash) (mir.Stmt, bool) {
	h := assigned(c.f.Blocks[x.block].Stmts[x.stmt])
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && handed(s, h) {
				return s, true
			}
		}
	}
	return mir.Stmt{}, false
}

// Holding says what a function knows of one of its results for a deferred call: whether the
// result surely holds a value where the `defer` statement stands, whether it does wherever
// the function may be left from there on, and whether it does wherever it returns.
func Holding(p mir.Program, f mir.Func, deferred int32, result int32) (bool, bool, bool) {
	facts := analyze(p, f)
	at, _ := facts.paths.find(mir.LocalPlace(result))
	there, always, returned := true, true, true
	from := ways{facts: facts, f: f}
	for i, b := range f.Blocks {
		for j, s := range b.Stmts {
			if assigned(s) != deferred || s.Rv != mir.RvDefer || !facts.reached[i] {
				continue
			}
			there = there && facts.holdsAll(facts.Trace(int32(i)).Before[j], at)
			from.after(int32(i), j, func(t mir.Term, st state, returns bool) {
				if facts.holdsAll(st.bits, at) {
					return
				}
				always = false
				if returns {
					returned = false
				}
			})
		}
	}
	return there, always, returned
}

// holdsAll reports whether a path and every part of it surely hold a value.
func (facts *Facts) holdsAll(bits []uint8, at int32) bool {
	if bits[at] != holds {
		return false
	}
	for _, k := range facts.paths.list[at].kids {
		if !facts.holdsAll(bits, k) {
			return false
		}
	}
	return true
}

// ways finds the points where a function is left.
type ways struct {
	facts Facts
	f     mir.Func
}

// after calls do for every point at which a function runs its deferred calls that can be
// reached from a statement: each terminator that a panic comes out of, and each return.
func (w ways) after(block int32, stmt int, do func(t mir.Term, st state, returns bool)) {
	seen := make([]bool, len(w.f.Blocks))
	work := []int32{block}
	for next := 0; next < len(work); next++ {
		i := work[next]
		b := w.f.Blocks[i]
		fl := &flow{facts: w.facts, st: w.facts.in[i].clone(), block: i, next: w.facts.first[i], record: true, before: [][]uint8{}, mid: [][]uint8{}, then: []uint8{}, found: []problem{}}
		fl.walk(func(to int32, st state) {
			if b.Term.Unwind == to && b.Term.Unwind != 0 {
				// A panic of a deferred call at a return comes out after they have run.
				if b.Term.Kind != mir.TermAssert || b.Term.Panic != mir.PanicDeferred {
					do(b.Term, st, false)
				}
				return
			}
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		})
		for j, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers && (next > 0 || j > stmt) {
				// The holders are filled right before the calls run.
				first := j
				for first > 0 && assigned(b.Stmts[first-1]) >= 0 && b.Stmts[first-1].Rv == mir.RvBuild && w.f.Locals[b.Stmts[first-1].Dest.Root].Holder != mir.NotHolder {
					first--
				}
				do(mir.Term{Span: s.Span}, state{bits: fl.before[first], from: []int32{}}, true)
			}
		}
	}
}

// emptied finds the first point after a deferred statement at which a panic finds a result
// without a value.
func (c *checker) emptied(facts Facts, at int32, block int32, stmt int) (mir.Term, int32, bool) {
	first, from, found := mir.Term{}, int32(noSite), false
	w := ways{facts: facts, f: c.f}
	w.after(block, stmt, func(t mir.Term, st state, returns bool) {
		if returns || facts.holdsAll(st.bits, at) {
			return
		}
		if !found || t.Span.Start < first.Span.Start {
			first, found, from = t, true, st.from[at]
		}
	})
	return first, from, found
}
