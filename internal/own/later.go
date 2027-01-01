package own

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The body of a loop over a function may put calls off: `for f := range files { defer f.Close() }`. They run
// when the function around the loop returns, and the body has returned by then.
//
// A call of the body holds what it was lent as every deferred call does, up to the statement at the end of the
// body which stands for the run of the calls. By then everything has ended that the body declared, and
// what the calls hold has to be there still: it starts at what the body captured.
//
// What an earlier turn lent its calls stays lent as well. So the list of the calls, which the body captured, holds
// from the start all that the body lends to a call that waits while another turn runs (mir.Func.Lends), and the locals
// of the `defer` statements take that over from it. A variable that a call reaches where it is, is not in there: a
// turn may use it as every statement of a function may that has put such a call off.
//
// The function around the loop has a statement for each of these calls, ahead of the loop, or behind it for a call that
// no other turn follows (see mir.RvDefer). What the
// calls do to each other is compared there, where the calls run, and so is what comes after the loop. A
// write of the body to what its own calls are lent was found in the body.

// later returns the local that has the list of the calls that the body of a loop puts off, where the body lends
// them something, or -1.
func later(f mir.Func) int32 {
	if !f.Loop || f.Later == 0 || len(f.Lends) == 0 {
		return -1
	}
	return f.Later - 1
}

// laterEntries makes the loans that the calls of earlier turns hold where a turn starts.
func (ls *loans) laterEntries() {
	list := later(ls.f)
	if list < 0 {
		return
	}
	for _, lead := range ls.f.Lends {
		if !ls.f.KeepsWaiting(int32(lead.Slot)) {
			continue // the loop has no turn after such a call
		}
		place := ledTo(ls.p, ls.f, lead)
		ls.list = append(ls.list, loan{kind: kindOf(lead.Mut), place: place, holder: list, span: lead.Span, via: viaDefer, led: true, entry: leads(place)})
	}
}

// Lends returns what the body of a loop lends the calls that it puts off, beside what they reach where it
// is: for each `defer` statement, in the order of their locals, what it captured.
func Lends(p mir.Program, f mir.Func) []mir.Lead {
	f.Lends = []mir.Lead{}
	ls := borrows(p, f)
	out := []mir.Lead{}
	if len(ls.list) == 0 {
		return out
	}
	at := map[int32]int{}
	for i := 0; i < int(f.Captures); i++ {
		at[f.Params[i]] = i
	}
	found := map[int32][]mir.Lead{}
	st := ls.nothing()
	for b, block := range f.Blocks {
		if !ls.reached[b] {
			continue
		}
		st.load(ls.in[b])
		for j, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
				for _, arg := range s.Args {
					for _, id := range ls.heldAtRun(&st, arg.Place) {
						l := ls.list[id]
						k, captured := at[l.place.Root]
						if l.place.Global || !captured || l.place.Root == f.Later-1 || ls.behindLed(id) {
							continue // of the program itself, or of the body (see outlived), or the list of the calls
						}
						lead := ls.leadOf(int(arg.Place.Root), k, l)
						lead.Mut = l.kind == loanExcl
						found[arg.Place.Root] = lentAlso(found[arg.Place.Root], lead)
					}
				}
			}
			ls.step(&st, b, j)
		}
	}
	for i := range f.Locals {
		for _, lead := range found[int32(i)] {
			if !ls.byLed(f, lead) {
				out = append(out, lead)
			}
		}
	}
	return out
}

// byLed reports whether a call that the body of a loop puts off, and after which it leaves the loop, is lent something
// through a borrow alone that the body gives another place. The function around the loop says of such a call that it
// uses the borrow, which leads there by then to all that the body led it to.
func (ls *loans) byLed(f mir.Func, lead mir.Lead) bool {
	if f.KeepsWaiting(int32(lead.Slot)) {
		return false
	}
	found := false
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || s.Dest.Global || int(s.Dest.Root) != lead.Slot {
				continue
			}
			for _, arg := range s.Passed() {
				k, reached := mir.ReachedAround(f, arg)
				if reached && k >= 0 && ls.slot(f.Params[k]) {
					found = found || ledFrom(f, k, lead)
				} else if arg.Value.Reads() && (arg.Value.Place.Global || arg.Pass != mir.PassCopy && arg.Pass != mir.PassMove || f.Locals[arg.Value.Place.Root].Dependent || ls.p.Types.HoldsBorrow(ls.typeOf(arg.Value.Place))) {
					return false // this one may lend it as well
				}
			}
		}
	}
	return found
}

// ledFrom reports whether something is what a slot led to when the turn began.
func ledFrom(f mir.Func, k int, lead mir.Lead) bool {
	if !lead.Global && lead.From.At == k && !lead.From.Self && len(lead.From.Path) == 0 {
		return true
	}
	for _, to := range f.Leads {
		same := to.Slot == k && to.Global == lead.Global && to.From.At == lead.From.At && to.From.Self == lead.From.Self && to.Within == lead.Within && len(to.From.Path) == len(lead.From.Path)
		for i := 0; same && i < len(lead.From.Path); i++ {
			same = to.From.Path[i] == lead.From.Path[i]
		}
		if same {
			return true
		}
	}
	return false
}

// lentAlso adds what a call is lent to a list, once.
func lentAlso(list []mir.Lead, more mir.Lead) []mir.Lead {
	for _, lead := range list {
		same := lead.From.At == more.From.At && lead.From.Self == more.From.Self && lead.Within == more.Within && lead.Mut == more.Mut && len(lead.From.Path) == len(more.From.Path)
		for i := 0; same && i < len(more.From.Path); i++ {
			same = lead.From.Path[i] == more.From.Path[i]
		}
		if same {
			return list
		}
	}
	list = append(list, more)
	return list
}

// heldAtRun returns the loans that the calls of a `defer` statement hold where the calls run, those that
// say where something lies, but for the variables that the calls reach where they are.
func (ls *loans) heldAtRun(st *held, holder mir.Place) []int32 {
	out := []int32{}
	h := ls.whole(holder)
	if h < 0 {
		return out
	}
	set := make([]uint64, ls.words)
	for i := range set {
		set[i] = st.word(h, i)
	}
	for _, id := range ls.origins(set) {
		if ls.list[id].kind != loanKeep {
			out = append(out, id)
		}
	}
	return out
}

// outlived adds what the calls that the body of a loop puts off hold and that ends with the turn, where the
// statement at a position stands for their run: what the loop declares itself for each turn. The ends of
// what the body declares are statements, which are compared with the loans as all others are.
func (ls *loans) outlived(found []clash, st *held, s mir.Stmt, b int, j int) []clash {
	for _, arg := range s.Args {
		h := ls.whole(arg.Place)
		if h < 0 {
			continue
		}
		for id, l := range ls.list {
			if st.has(h, int32(id)) && ls.behindLed(int32(id)) && !ls.byAddress(arg.Place.Root, l.place.Root) {
				at, put := ls.putOff(arg.Place.Root)
				found = append(found, clash{kind: clashForeign, acc: access{place: l.place, span: at}, loan: int32(id), block: int32(b), stmt: int32(j), user: arg.Place.Root, given: arg.Place, held: -1, putOff: put})
				continue
			}
			if !st.has(h, int32(id)) || l.place.Global || !ls.ofTurn(int32(id)) {
				continue
			}
			told := false
			for _, x := range found {
				told = told || x.loan == int32(id)
			}
			if told {
				continue
			}
			end := ls.f.Span
			end.Start = end.End - 1
			a := access{place: mir.LocalPlace(l.place.Root), how: accFree, span: end}
			found = append(found, clash{kind: clashLoan, acc: a, loan: int32(id), block: int32(b), stmt: int32(j), use: s.Span, user: arg.Place.Root})
		}
	}
	return found
}

// byAddress reports whether a call that the body of a loop puts off has what the view borrows to which a slot led by
// nothing but the borrow in that slot. The function around the loop knows of such a call that it uses the borrow.
func (ls *loans) byAddress(calls int32, slot int32) bool {
	found := false
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || s.Dest.Global || s.Dest.Root != calls {
				continue
			}
			for _, arg := range s.Passed() {
				if k, reached := mir.ReachedAround(ls.f, arg); reached && k >= 0 && ls.f.Params[k] == slot {
					found = true
				} else if !reached && arg.Value.Reads() && (arg.Value.Place.Global || ls.number[arg.Value.Place.Root] >= 0) && !ls.p.Types.IsCopy(arg.Value.Type) {
					return false // this one may have it as well
				}
			}
		}
	}
	return found
}

// putOff returns the `defer` statement whose calls a local has.
func (ls *loans) putOff(calls int32) (source.Span, bool) {
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && !s.Dest.Global && s.Dest.Root == calls {
				return s.Span, true
			}
		}
	}
	return ls.f.Span, false
}

// A lateResult names what the body of a loop returns for the function around it, by the number of the body and that of
// the parameter, or, with call, the argument of a deferred call that changes it.
type lateResult struct {
	body  int
	param int
	call  source.Span
}

// lateResults notes which results a body returns for the function around the loop that a deferred call changes, and
// returns the locals of this function that the bodies of its loops return.
func (c *checker) lateResults(found []clash) map[int32]lateResult {
	out := map[int32]lateResult{}
	for _, x := range found {
		if x.kind != clashLoan || !x.atReturn || !c.f.Loop || x.user < 0 {
			continue
		}
		for i, p := range c.f.Params {
			if p == x.user {
				c.returnedLate[lateResult{body: c.at, param: i}] = true
				c.returnedLate[lateResult{call: x.acc.span}] = true
			}
		}
	}
	for _, block := range c.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || s.Func < 0 {
				continue
			}
			for i, arg := range s.Passed() {
				body := c.p.Funcs[s.Func]
				if body.Loop && i < len(body.Params) && body.Locals[body.Params[i]].Out && !arg.Value.Place.Global {
					out[arg.Value.Place.Root] = lateResult{body: int(s.Func), param: i}
				}
			}
		}
	}
	return out
}

// ofTurn reports whether a loan is of what the body of a loop has for each turn and ends nowhere in it: what the loop
// declares, or, where a call reaches the variable itself, the one that the body has for a window of the function around
// the loop, which it gives another one. An interface value that is lent what another place holds is a value of its own,
// which has no end in the body, and is no longer there when that has returned.
func (ls *loans) ofTurn(id int32) bool {
	l := ls.list[id]
	if ls.seated(id) && mir.ViewIn(ls.p, ls.f, l.place) >= 0 {
		return true
	}
	if ls.f.Locals[l.place.Root].Kind == mir.LocalParam {
		return !ls.f.Captured(l.place.Root) && ls.origin(id)
	}
	return l.where && ls.windowVar(l.place) && mir.BoundTo(ls.f, l.place.Root) >= 0
}

// foundGone says of an interface value that the body of a loop over a function found in another value, as
// `s := &x.(I)` does, that a deferred call refers to it which runs when the body has returned.
func (c *checker) foundGone(ls *loans, d *diag.Diagnostic, x clash) {
	as := "`" + c.p.Types.String(c.f.Locals[x.acc.place.Root].Type) + "`"
	d.Message = "the " + as + " that is found here does not live until the function returns, where a deferred call uses it"
	d.Primary.Text = "what is found here is a " + as + " of its own, which is there for this turn of the loop"
	d.Related = []diag.Label{}
	if at, ok := ls.putOff(x.user); ok {
		d.Related = append(d.Related, diag.Label{Span: at, Text: "a deferred call is lent the place of it here, and runs when the function returns"})
	}
	d.Related = append(d.Related, diag.Label{Span: x.acc.span, Text: "it is gone here, where the turn of the loop ends"})
	d.Notes = []string{"to see a value as an interface type, as `&x.(I)` does, is to make a value of its own: the methods that were found, and what they are called on. The body of a loop over a function is a function of its own, and what it makes ends with the turn"}
	d.Help = []string{"look for the " + as + " ahead of the loop, and lend the deferred call what was found there"}
	if ls.saidOf(x.user) {
		// The body of a loop inside this one puts the call off.
		d.Help = append(d.Help, "or look for the "+as+" in the body that has the `defer`, and lend it to the call itself: such a call has it for itself")
	} else {
		d.Help = append(d.Help, "or defer a call that is lent the "+as+" itself, and no view of it nor a literal that names it: such a call has it for itself")
	}
}

// saidOf reports whether the calls that a local has are put off by the bodies of loops, and not by the function itself.
func (ls *loans) saidOf(calls int32) bool {
	said := false
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && !s.Dest.Global && s.Dest.Root == calls {
				if !s.Mut {
					return false
				}
				said = true
			}
		}
	}
	return said
}

// givenBits reports whether the body of a loop puts a call off that is given a value of a type by its bits already.
func (ls *loans) givenBits(calls int32, held types.Type) bool {
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !s.Mut || s.Dest.Global || s.Dest.Root != calls {
				continue
			}
			off := ls.p.Funcs[s.Func]
			for _, param := range off.Params {
				if off.Locals[param].Type == held && mir.LentByBits(ls.p, held) && !mir.LeadsToBits(ls.p, off, param, 0, held) {
					return true
				}
			}
		}
	}
	return false
}

// A deferred literal that names a borrow goes on with the place that the borrow refers to where the `defer`
// statement stands, and the borrow is given no other place until the literal has run (ruling of 2026-12-13). In a
// loop over a function the borrow has a variable in the body and one in the function around the loop, and each
// of them is bound to what the other one stood for. That gives the borrow no other place, and the calls that wait
// go on using it: past the start of a turn, those of the turns before it, and past the end of the loop, all.

// An onward is a loan which a call that waits has of a borrow, and which a statement does not end that binds the
// borrow again.
type onward struct {
	block  int
	stmt   int
	row    int32 // the holder of the loan, by its number
	loan   int32
	slot   int32 // the slot that has what the borrow is bound to
	begins bool  // a turn begins there: an earlier one has put the call off
}

// boundAgain returns the loans which the calls that wait go on with where the function binds a borrow again.
//
// Where the borrow is a window, a call that reaches its variable is refused in the body, whose own variable that is (see
// ofTurn), and is not told of once more behind the loop.
func (ls *loans) boundAgain() []onward {
	out := []onward{}
	if ls.f.Later == 0 {
		return out
	}
	for id, l := range ls.list {
		if l.place.Global || l.made == 0 {
			continue
		}
		window := l.where && ls.windowVar(l.place)
		if !window && (l.kind != loanKeep || !l.reach || !l.literal && l.carrier.End == l.carrier.Start || !ls.f.Locals[l.place.Root].Ref) {
			continue
		}
		for b, block := range ls.f.Blocks {
			for j, s := range block.Stmts {
				if s.Dest.Global || s.Dest.Root != l.place.Root || len(s.Dest.Proj) > 0 {
					continue
				}
				slot, is := boundTo(block, j)
				if !is {
					continue
				}
				o := onward{block: b, stmt: j, row: ls.number[l.holder], loan: int32(id), slot: slot, begins: ls.f.Loop && ls.slot(slot)}
				if o.begins {
					if !window && ls.f.GoesOn(int(l.made-1)>>16, int(l.made-1)&0xffff) {
						out = append(out, o)
					}
				} else if body, is := ls.bodyOf(slot); is && ls.saidAhead(l.holder, body) {
					out = append(out, o)
				}
			}
		}
	}
	return out
}

// boundTo returns the local whose borrow a statement of a block binds a variable to: a borrow of the place, or the bits of
// a window, which go by a temporary.
func boundTo(block mir.Block, j int) (int32, bool) {
	s := block.Stmts[j]
	if s.Kind == mir.StmtAssign && s.Rv == mir.RvUse && s.A.Kind == mir.OperandCopy && !s.A.Place.Global && len(s.A.Place.Proj) == 0 {
		for i := 0; i < j; i++ {
			if made := block.Stmts[i]; made.Kind == mir.StmtBorrow && !made.Dest.Global && made.Dest.Root == s.A.Place.Root && len(made.Dest.Proj) == 0 {
				s = made
			}
		}
	}
	if s.Kind != mir.StmtBorrow || s.Base.Global || !s.Base.Leads() {
		return 0, false
	}
	return s.Base.Root, true
}

// bodyOf returns the body of the loop that is handed a slot.
func (ls *loans) bodyOf(slot int32) (mir.Func, bool) {
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure || !ls.p.Funcs[s.Func].Loop {
				continue
			}
			passed := s.Passed()
			for _, lead := range ls.p.Funcs[s.Func].Leads {
				if o := passed[lead.Slot].Value; o.Reads() && !o.Place.Global && o.Place.Root == slot {
					return ls.p.Funcs[s.Func], true
				}
			}
		}
	}
	return mir.Func{}, false
}

// goOnAt returns the loans that a statement does not end though it binds the borrow which their places start at.
func (ls *loans) goOnAt(st *held, b int, j int) []onward {
	out := []onward{}
	for _, o := range ls.onward {
		if o.block == b && o.stmt == j && (o.begins || st.has(o.row, o.loan)) {
			out = append(out, o)
		}
	}
	return out
}

// goesOnAt reports whether a loan is one that a statement does not end.
func (ls *loans) goesOnAt(id int32, b int, j int) bool {
	for _, o := range ls.onward {
		if o.loan == id && o.block == b && o.stmt == j {
			return true
		}
	}
	return false
}

// lentBefore adds what the calls hold that the body of a loop put off when the loop ran before, where the function comes to
// the loop once more: the body gives a borrow another place that one of these calls uses.
func (ls *loans) lentBefore(found []clash, full *held, later []bool, b int, j int) []clash {
	for _, o := range ls.onward {
		l := ls.list[o.loan]
		if o.begins || !full.has(o.row, o.loan) || !later[o.row] || !ls.comesTo(b, j, o, l.holder) {
			continue
		}
		// The statement that binds the borrow after the loop has the name by which the body leads it on.
		c := clash{kind: clashLoan, acc: access{place: mir.LocalPlace(l.place.Root), how: accWrite, span: ls.f.Blocks[o.block].Stmts[o.stmt].Span}, loan: o.loan, block: int32(b), stmt: int32(j), user: -1, again: true}
		c.use, c.user, c.unwinds = ls.next(full, later, []int32{}, o.loan, b, j)
		found = append(found, c)
	}
	return found
}

// oneToldCall reports whether two statements, by their numbers as the loans that they made have them, say of one `defer`
// statement of the body of a loop what it puts off: its operands were compared in the body.
func (ls *loans) oneToldCall(a int32, b int32) bool {
	first, told := ls.told(a)
	second, too := ls.told(b)
	return told && too && first.Func == second.Func && first.Dest.Root == second.Dest.Root
}

// told returns what the function around a loop says of a call that the body puts off, for that statement or one of those
// after it that say what the call is lent.
func (ls *loans) told(made int32) (mir.Stmt, bool) {
	b, j := int(made-1)>>16, int(made-1)&0xffff
	if made == 0 {
		return mir.Stmt{}, false
	}
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtHeld {
		return s, ok && s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && s.Mut
	}
	return ls.f.AheadOf(b, j)
}

// comesTo reports whether a position is the one from which the function goes into a loop, for a call that a local
// stands for: where it leads to what is said ahead of the loop, and for a call that is told of behind the loop where
// the body is made.
func (ls *loans) comesTo(b int, j int, o onward, holder int32) bool {
	says := func(block mir.Block) bool {
		return len(block.Stmts) > 0 && block.Stmts[0].Kind == mir.StmtAssign && block.Stmts[0].Rv == mir.RvDefer && block.Stmts[0].Mut
	}
	body, is := ls.bodyOf(o.slot)
	if !is {
		return false
	}
	goesOn := false
	for _, at := range ls.putOffIn(holder, body) {
		goesOn = goesOn || body.GoesOn(at[0], at[1])
	}
	block := ls.f.Blocks[b]
	if j < len(block.Stmts) {
		s := block.Stmts[j]
		if goesOn || s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure {
			return false
		}
		for _, arg := range s.Passed() {
			if given := arg.Value; given.Reads() && !given.Place.Global && given.Place.Root == o.slot {
				return true
			}
		}
		return false
	}
	if !goesOn || says(block) {
		return false
	}
	for _, to := range succs(block.Term) {
		for _, ahead := range ls.f.Blocks {
			if says(ahead) && ahead.Stmts[0].Dest.Root == holder && ahead.Term.Kind == mir.TermGoto && ahead.Term.Then == to {
				return true
			}
		}
	}
	return false
}

// putOffIn returns the `defer` statements in the body of a loop, each as a block and a statement, that the function says
// of a local that it stands for them.
func (ls *loans) putOffIn(local int32, body mir.Func) [][2]int {
	out := [][2]int{}
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !s.Mut || s.Dest.Global || s.Dest.Root != local {
				continue
			}
			for b, in := range body.Blocks {
				for j, call := range in.Stmts {
					if call.Kind == mir.StmtAssign && call.Rv == mir.RvDefer && call.Func == s.Func {
						out = append(out, [2]int{b, j})
					}
				}
			}
		}
	}
	return out
}

// saidAhead reports whether a local holds what the function says ahead of a loop of a call that the body of the
// loop puts off.
func (ls *loans) saidAhead(local int32, body mir.Func) bool {
	for _, block := range ls.f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || !s.Mut || s.Dest.Global || s.Dest.Root != local {
				continue
			}
			if putsOff(body, s.Func) {
				return true
			}
		}
	}
	return false
}

// putsOff reports whether a body has a `defer` statement for a function.
func putsOff(body mir.Func, fn int32) bool {
	for _, block := range body.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && s.Func == fn {
				return true
			}
		}
	}
	return false
}

// lentAhead reports whether a loan that an access breaks is one that the body of a loop saw to: the access is
// that of the statement at the position, which makes the body or says what it puts off, and what holds the loan is what
// such statements say of calls of the same body which wait while the body goes on to that access.
func (ls *loans) lentAhead(full *held, later []bool, a access, id int32, b int, j int) bool {
	s, ok := ls.stmtAt(b, j)
	if !ok || s.Kind != mir.StmtAssign || ls.list[id].via != viaDefer {
		return false
	}
	bodies := []mir.Func{}
	switch {
	case s.Rv == mir.RvClosure && a.captured && ls.p.Funcs[s.Func].Loop && ls.p.Funcs[s.Func].Later != 0:
		bodies = append(bodies, ls.p.Funcs[s.Func])
	case s.Rv == mir.RvDefer && s.Mut:
		for _, block := range ls.f.Blocks {
			for _, made := range block.Stmts {
				if made.Kind == mir.StmtAssign && made.Rv == mir.RvClosure && ls.p.Funcs[made.Func].Loop && putsOff(ls.p.Funcs[made.Func], s.Func) {
					bodies = append(bodies, ls.p.Funcs[made.Func])
				}
			}
		}
	}
	if len(bodies) == 0 {
		return false
	}
	for _, row := range full.some {
		h := ls.owner[row]
		if full.word(row, int(id)/64)&(uint64(1)<<(uint(id)%64)) == 0 || !later[h] {
			continue
		}
		said := false
		for _, body := range bodies {
			said = said || ls.sawTo(ls.holders[h], body, s)
		}
		if !said {
			return false
		}
	}
	return true
}

// sawTo reports whether the body of a loop has compared what a statement does, which makes the body or says of one of
// its calls that it puts it off, with what the calls hold that a local stands for: they wait while the
// loop goes on, or up to that call.
func (ls *loans) sawTo(local int32, body mir.Func, s mir.Stmt) bool {
	calls := ls.putOffIn(local, body)
	for _, waits := range calls {
		meets := body.GoesOn(waits[0], waits[1])
		for b, block := range body.Blocks {
			for j, call := range block.Stmts {
				if s.Rv == mir.RvDefer && call.Kind == mir.StmtAssign && call.Rv == mir.RvDefer && call.Func == s.Func {
					meets = meets || body.Reaches(waits, [2]int{b, j})
				}
			}
		}
		if !meets {
			return false
		}
	}
	return len(calls) > 0
}

// usedAndGiven tells of a variable of the function around a loop that the body gives away, and that a call uses
// where it is which the body puts off. It reports whether a conflict is that one. Every turn has such a
// variable in a place of its own (see turn.go), and the call runs after all of them.
func (c *checker) usedAndGiven(x clash, l loan, lent string) bool {
	if !c.f.Loop || l.kind != loanKeep || x.acc.place.Global || x.acc.how != accMove && x.acc.how != accFree {
		return false
	}
	at, is := c.fromSlot(x.acc.place.Root)
	if !is {
		return false
	}
	key := "used and given " + strconv.Itoa(int(x.acc.place.Root))
	if c.said[key] {
		return true
	}
	c.said[key] = true
	name := "`" + c.f.Locals[x.acc.place.Root].Name + "`"
	gone := name
	if text := c.text(at); text != "" {
		gone = "`" + text + "`"
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Code:    diag.MovedWhileBorrowed,
		Message: gone + " is given away in the body of a loop, and a deferred call of the body uses " + lent,
		Primary: diag.Label{Span: at, Text: gone + " is given away here, in the body of the loop"},
		Related: []diag.Label{{Span: l.span, Text: "a deferred call uses " + lent + " here, and it runs when the function returns"}},
		Notes: []string{
			"the body of a loop over a function that gives " + gone + " away takes " + name + " over while the loop runs: " + name + " has another place in each turn, and a call that waits until the function returns no longer finds it there",
		},
		Help: []string{
			"leave the loop first, with `break`, and give " + gone + " away after the loop",
			"or give " + lent + " to the deferred call, through a parameter that is declared `sink`",
		},
	})
	return true
}

// framed returns what a deferred call of the body of a loop is given that is a function value which keeps what it
// captured in the frame of the body, for the statement that puts the call off.
func (ls *loans) framed(found []clash, s mir.Stmt, b int, j int) []clash {
	inFrame := mir.InFrame(ls.p, ls.f)
	for _, arg := range s.Passed() {
		o := arg.Value
		if !o.Reads() || o.Place.Global || !inFrame[o.Place.Root] {
			continue
		}
		at := int32(-1)
		for _, id := range ls.made[b][j] {
			if l := ls.list[id]; !l.place.Global && l.place.Root == o.Place.Root && at < 0 {
				at = id
			}
		}
		if at < 0 {
			continue
		}
		end := ls.f.Span
		end.Start = end.End - 1
		found = append(found, clash{kind: clashLoan, acc: access{place: mir.LocalPlace(o.Place.Root), how: accFree, span: end}, loan: at, block: int32(b), stmt: int32(j), use: source.Span{}, user: s.Dest.Root})
	}
	return found
}
