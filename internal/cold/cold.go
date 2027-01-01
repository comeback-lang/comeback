// Package cold puts the way into a panic into a function of its own.
//
// What a function does before it panics is, as a rule, to build the text of the panic: it
// joins strings, turns numbers into text, and frees what it made when the panic passes. That
// is much more code than what a small function does when nothing goes wrong, and clang decides
// by the size of the whole whether the body of a function takes the place of its call. So a
// method that checks an index and says what is wrong with it would stay a call wherever it is
// used, and each call would save the registers that only the way into the panic needs.
//
// Three things are done here:
//
//   - a function that does nothing but lead to a panic is marked (mir.Func.Cold), and the
//     emitter keeps it out of the functions that call it;
//   - the part of any other function from which every way leads to a panic becomes such a
//     function, and a call of it stands in its place;
//   - a function that does little besides is marked (mir.Func.Small), and the emitter tells
//     clang that a call of it had better go. The checks that a function makes for itself, of
//     an index and of the room on the stack, are small when they run and large when they are
//     counted, and by the count alone a method that reads one element would stay a call.
//
// Nothing that a program can see changes: in a trace the part has the name of the function it
// is from, and the call of it is not shown.
//
// The pass runs when every check is done. A part that cannot be taken out as it stands is left
// where it is, and what is lost then is speed alone. What the pass makes is again a program
// that the verifier accepts, which its tests hold it to.
package cold

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Apart returns a program in which the ways into a panic are functions of their own.
func Apart(p mir.Program) mir.Program {
	never := endless(p)
	funcs := []mir.Func{}
	funcs = append(funcs, p.Funcs...)
	for i, f := range p.Funcs {
		if f.Extern != "" || held(p, f) || len(f.Blocks) == 0 {
			continue
		}
		if never[i] && !begins(p, int32(i)) {
			funcs[i].Cold = true
			continue
		}
		if f.Stops || f.Recovers {
			// Where a panic is stopped is found by the calls of the function itself.
			continue
		}
		s := splitter{
			p: p, f: f, never: never, blocks: []mir.Block{}, next: int32(len(funcs)), parts: []mir.Func{},
			keeps: make([]bool, len(f.Locals)), given: given(p, f), named: make([]int, len(f.Locals)), ways: make([]int, len(f.Blocks)),
		}
		s.blocks = append(s.blocks, f.Blocks...)
		s.split()
		if len(s.parts) > 0 {
			f.Blocks = s.blocks
			funcs[i] = compact(f)
			funcs = append(funcs, s.parts...)
			never = s.never
		}
		funcs[i].Small = small(funcs[i], never)
	}
	p.Funcs = funcs
	return p
}

// held reports whether a function is one of the package `runtime`, which says itself what
// is rare in it.
func held(p mir.Program, f mir.Func) bool {
	return f.Pkg >= 0 && int(f.Pkg) < len(p.Packages) && p.Packages[f.Pkg].Held
}

// begins reports whether a program begins with a function.
func begins(p mir.Program, at int32) bool {
	for _, s := range p.Start {
		if s == at {
			return true
		}
	}
	return at == p.Main
}

// after returns the blocks that a block continues at when no panic leaves it. Behind the
// call of a function that only leads to a panic there is none.
func after(b mir.Block, never []bool) []int32 {
	t := b.Term
	switch t.Kind {
	case mir.TermCall:
		if never[t.Func] {
			return []int32{}
		}
		return []int32{t.Then}
	case mir.TermGoto, mir.TermCallMethod, mir.TermCallValue, mir.TermCompare, mir.TermAssert:
		return []int32{t.Then}
	case mir.TermBranch, mir.TermIs, mir.TermFind:
		return []int32{t.Then, t.Else}
	case mir.TermSwitch:
		return t.Targets
	}
	return []int32{}
}

// endless finds the functions that only lead to a panic: every way through them ends in one,
// where the call of another such function ends a way too. One that can stop a panic returns
// after it, a function of C is taken to return, and one that runs for ever is none of them: a
// program may do all of its work in it.
func endless(p mir.Program) []bool {
	never := make([]bool, len(p.Funcs))
	for changed := true; changed; {
		changed = false
		for i, f := range p.Funcs {
			if never[i] || f.Extern != "" || f.Stops || len(f.Blocks) == 0 || !doomed(f.Blocks, never)[0] {
				continue
			}
			never[i] = true
			changed = true
		}
	}
	return never
}

// reached returns the blocks that a function comes to from its first when no panic leaves a
// block.
func reached(blocks []mir.Block, never []bool) []bool {
	seen := make([]bool, len(blocks))
	seen[0] = true
	work := []int32{0}
	for at := 0; at < len(work); at++ {
		for _, to := range after(blocks[work[at]], never) {
			if !seen[to] {
				seen[to] = true
				work = append(work, to)
			}
		}
	}
	return seen
}

// doomed finds the blocks from which every way ends in a panic, or in the end of the
// program, and none goes round: a loop may run for as long as the program does.
func doomed(blocks []mir.Block, never []bool) []bool {
	out := make([]bool, len(blocks))
	for changed := true; changed; {
		changed = false
		for i := len(blocks) - 1; i >= 0; i-- {
			if out[i] {
				continue
			}
			is := false
			switch blocks[i].Term.Kind {
			case mir.TermPanic, mir.TermTrap:
				is = true
			case mir.TermNone, mir.TermReturn, mir.TermResume, mir.TermUnreachable:
			default:
				is = true
				for _, to := range after(blocks[i], never) {
					is = is && out[to]
				}
			}
			if is {
				out[i] = true
				changed = true
			}
		}
	}
	return out
}

// little is how many steps a small function takes at most. It only keeps the hint off functions
// that are plainly large: what a hint may make of a program clang bounds by itself, and from 30
// to 70 the programs of the golden suite are of one size.
const little = 40

// small reports whether a function does little when nothing goes wrong: it takes few steps,
// and none of them twice. What is freed when a panic passes is not counted.
func small(f mir.Func, never []bool) bool {
	steps := 0
	comes := reached(f.Blocks, never)
	ends := make([]bool, len(f.Blocks)) // the blocks from which no way goes round
	for changed := true; changed; {
		changed = false
		for i := len(f.Blocks) - 1; i >= 0; i-- {
			if !comes[i] || ends[i] {
				continue
			}
			is := true
			for _, to := range after(f.Blocks[i], never) {
				is = is && ends[to]
			}
			if is {
				ends[i] = true
				changed = true
				steps += len(f.Blocks[i].Stmts) + 1
			}
		}
	}
	return ends[0] && steps <= little
}

// A splitter takes the ways into a panic out of one function.
type splitter struct {
	p      mir.Program
	f      mir.Func
	never  []bool      // of each function of the program, with those that were made so far
	blocks []mir.Block // those of the function, as they are by now
	next   int32       // the place that the next part has among the functions
	parts  []mir.Func

	keeps []bool // of each local, whether the function has it in any case: a parameter, for one
	given []bool // of each local, whether something else may have its address
	// Of each local, how often the blocks that the function comes to name it, and of each
	// block, how many ways lead to it. Both are kept while the parts are taken out: to count
	// them again for each part would take a function with many of them the square of its size.
	named []int
	ways  []int
}

// split takes out every part that can be.
func (s *splitter) split() {
	for i, l := range s.f.Locals {
		s.keeps[i] = l.Kind == mir.LocalParam || l.Kind == mir.LocalResult
	}
	for _, local := range s.f.Handed {
		s.keeps[local] = true
	}
	s.enter(0)
	lost := doomed(s.blocks, s.never)
	first := make([]bool, len(s.blocks)) // where such a part begins
	for i, comes := range reached(s.blocks, s.never) {
		if !comes || lost[i] {
			continue
		}
		for _, to := range after(s.blocks[i], s.never) {
			first[to] = first[to] || lost[to]
		}
	}
	for i := range s.f.Blocks {
		if first[i] {
			s.take(int32(i))
		}
	}
}

// A cut is where the unwinding of a part ends and that of the function begins: at a statement
// of a block, or nowhere, with block 0, where the function has nothing to do.
type cut struct {
	block int32
	stmt  int
}

// A part is what becomes a function.
type part struct {
	region []int32 // its blocks, the first one first
	pads   []int32 // the blocks of the unwinding that free what it made
	upTo   []int   // of each block of the function, how many statements belong to the part
	end    cut
	params []int32 // the locals of the function that it reads
	places int     // how many of them, from the first, it is given the place of
}

// leads returns the blocks that a block leads to, the one that a panic goes on at with them.
func (s *splitter) leads(at int32) []int32 {
	out := []int32{}
	out = append(out, after(s.blocks[at], s.never)...)
	if to := s.blocks[at].Term.Unwind; to != 0 {
		out = append(out, to)
	}
	return out
}

// enter counts one more way to a block, and what the function comes to through the first one.
func (s *splitter) enter(first int32) {
	work := []int32{first}
	for i := 0; i < len(work); i++ {
		s.ways[work[i]]++
		if s.ways[work[i]] == 1 {
			s.count(work[i], 1)
			work = append(work, s.leads(work[i])...)
		}
	}
}

// leave takes back what enter counted. Blocks that lead round to one another stay counted: then
// more is taken to be named by the function than is, and a part may stay where it stands.
func (s *splitter) leave(first int32) {
	work := []int32{first}
	for i := 0; i < len(work); i++ {
		s.ways[work[i]]--
		if s.ways[work[i]] == 0 {
			s.count(work[i], -1)
			work = append(work, s.leads(work[i])...)
		}
	}
}

// count adds to how often each local is named what a block names.
func (s *splitter) count(at int32, by int) {
	eachUse(s.blocks[at], func(u use) {
		s.named[u.local] += by
	})
}

// has reports whether the function has a local besides the part that is taken out of it.
func (s *splitter) has(local int32) bool {
	return s.keeps[local] || s.named[local] > 0
}

// take makes the part that begins at a block a function, if it can be one.
func (s *splitter) take(first int32) {
	t := part{region: []int32{first}, pads: []int32{}, upTo: make([]int, len(s.blocks)), params: []int32{}}
	inside := make([]bool, len(s.blocks))
	inside[first] = true
	for at := 0; at < len(t.region); at++ {
		for _, to := range after(s.blocks[t.region[at]], s.never) {
			if !inside[to] {
				inside[to] = true
				t.region = append(t.region, to)
			}
		}
	}
	if !worth(s.blocks, t.region) {
		return
	}
	// While it is looked at, what counts is what the function does besides.
	s.count(first, -1)
	for _, to := range s.leads(first) {
		s.leave(to)
	}
	if t, ok := s.fits(t, inside); ok {
		s.make(t)
	}
	s.count(first, 1)
	for _, to := range s.leads(first) {
		s.enter(to)
	}
}

// fits completes a part that has its blocks: with those of its unwinding, and with what it is
// given. inside says which blocks it has. The second result is false where it can be no function.
func (s *splitter) fits(t part, inside []bool) (part, bool) {
	// The blocks that a panic comes through first free what the part made, and then what the
	// function has: that is where the two are cut.
	begins := []int32{}
	begun := make([]bool, len(s.blocks))
	for _, at := range t.region {
		if to := s.blocks[at].Term.Unwind; to != 0 && !begun[to] {
			begun[to] = true
			begins = append(begins, to)
		}
	}
	known := false
	for _, from := range begins {
		end := s.walk(from, func(block int32, stmts int) {
			if !inside[block] {
				inside[block] = true
				t.pads = append(t.pads, block)
				t.upTo[block] = stmts
			}
		})
		if known && end != t.end {
			return t, false
		}
		t.end, known = end, true
	}
	if known && !s.apart(t.end) {
		return t, false
	}

	// What the part reads of the function becomes its parameters: first what it is given the
	// place of, as a function literal is what it captured, and then what it is given the
	// value of.
	values := []int32{}
	seen := make([]bool, len(s.f.Locals))
	fine := true
	look := func(u use) {
		l := s.f.Locals[u.local]
		if !s.has(u.local) {
			fine = fine && l.Once == 0 && l.Holder == mir.NotHolder
			return
		}
		fine = fine && u.reads && !u.known
		if seen[u.local] {
			return
		}
		seen[u.local] = true
		pass, ok := s.passed(u.local)
		fine = fine && ok
		if pass == mir.PassRef {
			t.params = append(t.params, u.local)
		} else {
			values = append(values, u.local)
		}
	}
	for _, at := range t.region {
		eachUse(s.blocks[at], look)
	}
	for _, at := range t.pads {
		eachUse(mir.Block{Stmts: stmts(s.blocks[at], 0, t.upTo[at])}, look)
	}
	t.places = len(t.params)
	t.params = append(t.params, values...)
	return t, fine
}

// worth reports whether a part is more than the call that would stand in its place: it
// computes something, or it makes the value that a panic keeps on the heap. One that puts off
// a call, or runs the calls that were put off, is left where it is, and so is the target of a case
// of a `select`, whose first statement has the choice before it in the same function.
func worth(blocks []mir.Block, region []int32) bool {
	more := false
	for _, at := range region {
		b := blocks[at]
		switch b.Term.Kind {
		case mir.TermGoto, mir.TermCall, mir.TermTrap:
		default:
			more = true
		}
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtAssign {
				continue
			}
			switch s.Rv {
			case mir.RvDefer, mir.RvRunDefers, mir.RvSelect, mir.RvSent, mir.RvReceived:
				return false
			}
			more = more || s.Rv != mir.RvUse
		}
	}
	return more
}

// unwound returns blocks of a function together with those that a panic comes through from
// one of them.
func unwound(blocks []mir.Block, from []bool) []bool {
	out := make([]bool, len(blocks))
	work := []int32{}
	see := func(at int32) {
		if !out[at] {
			out[at] = true
			work = append(work, at)
		}
	}
	for i := range blocks {
		if from[i] {
			see(int32(i))
		}
	}
	for at := 0; at < len(work); at++ {
		b := blocks[work[at]]
		if b.Term.Unwind != 0 {
			see(b.Term.Unwind)
		}
		if !from[work[at]] {
			// One that a panic comes through calls nothing.
			for _, to := range after(b, []bool{}) {
				see(to)
			}
		}
	}
	return out
}

// walk follows the unwinding from a block for as long as it frees what only the part has. It
// hands each block it comes through to see, with the number of statements that belong to the
// part, and returns where the function has to go on.
func (s *splitter) walk(from int32, see func(block int32, stmts int)) cut {
	at := from
	for range s.blocks {
		b := s.blocks[at]
		for j := range b.Stmts {
			theirs := false
			eachUse(mir.Block{Stmts: stmts(b, j, j+1)}, func(u use) {
				theirs = theirs || s.has(u.local)
			})
			if theirs {
				see(at, j)
				return cut{block: at, stmt: j}
			}
		}
		see(at, len(b.Stmts))
		switch b.Term.Kind {
		case mir.TermGoto:
			at = b.Term.Then
		case mir.TermResume:
			return cut{}
		default:
			return cut{block: at, stmt: len(b.Stmts)}
		}
	}
	return cut{}
}

// apart reports whether what the function has to do from a cut on uses nothing that only the
// part has.
func (s *splitter) apart(from cut) bool {
	if from.block == 0 {
		return true
	}
	fine := true
	look := func(u use) {
		fine = fine && s.has(u.local)
	}
	b := s.blocks[from.block]
	eachUse(mir.Block{Stmts: stmts(b, from.stmt, len(b.Stmts)), Term: b.Term}, look)
	seen := make([]bool, len(s.blocks))
	work := []int32{}
	work = append(work, after(b, []bool{})...)
	for at := 0; at < len(work); at++ {
		if !seen[work[at]] {
			seen[work[at]] = true
			eachUse(s.blocks[work[at]], look)
			work = append(work, after(s.blocks[work[at]], []bool{})...)
		}
	}
	return fine
}

// few is the size in bytes up to which a part is given a copy of a value that it reads. What
// a function hands out by its address LLVM keeps in memory, also where nothing goes wrong.
const few = 32

// passed returns how a part is given a local that it reads, and whether it can be. One whose
// address something else may have goes by its place: a raw pointer may write it while the part
// runs, and the part has to read what is there then.
func (s *splitter) passed(local int32) (mir.PassKind, bool) {
	T, l := s.p.Types, s.f.Locals[local]
	switch {
	case l.Holder != mir.NotHolder || l.Carried || l.Once != 0 || l.Slot || l.Drain || T.HoldsBorrow(l.Type) || T.HoldsMutating(l.Type):
		return mir.PassRef, false
	case l.Ref || s.given[local] || T.HoldsCell(l.Type) || T.Size(l.Type, types.Layout{Pointer: 8}) > few:
		return mir.PassRef, true
	case T.IsCopy(l.Type) && !T.NeedsDrop(l.Type):
		return mir.PassCopy, true
	}
	return mir.PassLend, true
}

// make makes the function of a part and puts a call of it in its place.
func (s *splitter) make(t part) {
	out := mir.Func{
		Pkg: s.f.Pkg, File: s.f.File, Span: s.f.Span, Inst: s.f.Inst, Asked: s.f.Asked, Stood: s.f.Stood, Unread: s.f.Unread, Forwards: s.f.Forwards,
		Name:   s.f.Name + ".cold" + strconv.Itoa(len(s.parts)+1),
		Params: []int32{}, Results: []int32{}, Locals: []mir.Local{}, Blocks: []mir.Block{}, Flags: []mir.Flag{},
		Captures: int32(t.places), NoPreempt: s.f.NoPreempt, Noted: s.f.Noted, Made: s.f.Made, UnsafeBlocks: s.f.UnsafeBlocks, Scopes: s.f.Scopes,
		Cold: true, Part: s.f.Name,
	}
	call := mir.Term{Kind: mir.TermCall, Func: s.next, Args: []mir.Arg{}, Dests: []mir.Place{}}
	local := make([]int32, len(s.f.Locals))
	for i := range local {
		local[i] = -1
	}
	for k, from := range t.params {
		l := s.f.Locals[from]
		pass, _ := s.passed(from)
		call.Args = append(call.Args, mir.Arg{Value: mir.Copy(mir.LocalPlace(from), l.Type), Pass: pass})
		local[from] = int32(k)
		out.Params = append(out.Params, int32(k))
		out.Locals = append(out.Locals, mir.Local{Kind: mir.LocalParam, Name: l.Name, Type: l.Type, Span: l.Span,
			Ref: pass == mir.PassRef, ReadOnly: pass == mir.PassRef, Dependent: pass != mir.PassCopy})
	}

	// The blocks: those of the part, those of its unwinding, and one that nothing comes to,
	// behind the calls that do not return.
	block := make([]int32, len(s.blocks))
	for i := range block {
		block[i] = int32(len(t.region) + len(t.pads))
	}
	for i, from := range t.region {
		block[from] = int32(i)
	}
	for i, from := range t.pads {
		block[from] = int32(len(t.region) + i)
	}
	for _, from := range t.region {
		b := s.blocks[from]
		if b.Term.Unwind != 0 && b.Term.Unwind == t.end.block && t.end.stmt == 0 {
			b.Term.Unwind = 0 // the part has nothing to free
		}
		out.Blocks = append(out.Blocks, b)
	}
	for _, from := range t.pads {
		b := mir.Block{Stmts: stmts(s.blocks[from], 0, t.upTo[from]), Term: s.blocks[from].Term}
		if from == t.end.block {
			b.Term = mir.Term{Kind: mir.TermResume, Span: b.Term.Span}
		}
		out.Blocks = append(out.Blocks, b)
	}
	out.Blocks = append(out.Blocks, unreached(s.f.Span))
	for _, b := range out.Blocks {
		eachUse(b, func(u use) {
			if local[u.local] < 0 {
				local[u.local] = int32(len(out.Locals))
				out.Locals = append(out.Locals, s.f.Locals[u.local])
			}
		})
	}
	for i, b := range out.Blocks {
		out.Blocks[i] = renamed(b, local, block)
	}
	out.Flags = renamedFlags(s.f.Flags, local)
	s.parts = append(s.parts, compact(out))
	s.never = append(s.never, true)
	s.next++

	// What stays in the function.
	first := t.region[0]
	call.Span = place(s.blocks[first])
	call.Then = int32(len(s.blocks))
	s.blocks = append(s.blocks, unreached(call.Span))
	s.ways = append(s.ways, 0)
	switch {
	case t.end.block != 0 && t.end.stmt == 0:
		call.Unwind = t.end.block
	case t.end.block != 0:
		b := s.blocks[t.end.block]
		call.Unwind = int32(len(s.blocks))
		s.blocks = append(s.blocks, mir.Block{Stmts: stmts(b, t.end.stmt, len(b.Stmts)), Term: b.Term})
		s.ways = append(s.ways, 0)
	}
	s.blocks[first] = mir.Block{Stmts: []mir.Stmt{}, Term: call}
}

// stmts returns the statements of a block from one on, up to another.
func stmts(b mir.Block, from int, to int) []mir.Stmt {
	out := []mir.Stmt{}
	for i := from; i < to; i++ {
		out = append(out, b.Stmts[i])
	}
	return out
}

// unreached returns a block that nothing comes to.
func unreached(span source.Span) mir.Block {
	return mir.Block{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermUnreachable, Span: span}}
}

// place returns where the program has the first thing that a block does.
func place(b mir.Block) source.Span {
	for _, s := range b.Stmts {
		if s.Span.End > s.Span.Start {
			return s.Span
		}
	}
	return b.Term.Span
}

// compact returns a function without the blocks that nothing comes to any more, and without
// the locals that nothing uses.
func compact(f mir.Func) mir.Func {
	most := int32(0)
	for _, b := range f.Blocks {
		if b.Term.Kind == mir.TermCall && b.Term.Func > most {
			most = b.Term.Func
		}
	}
	// The block behind a call that does not return is still named by it.
	keeps := unwound(f.Blocks, reached(f.Blocks, make([]bool, most+1)))
	block := make([]int32, len(f.Blocks))
	blocks := []mir.Block{}
	for i, b := range f.Blocks {
		if keeps[i] {
			block[i] = int32(len(blocks))
			blocks = append(blocks, b)
		}
	}
	used := make([]bool, len(f.Locals))
	for i, l := range f.Locals {
		used[i] = l.Kind == mir.LocalParam || l.Kind == mir.LocalResult
	}
	for _, at := range f.Handed {
		used[at] = true
	}
	for _, b := range blocks {
		eachUse(b, func(u use) {
			used[u.local] = true
		})
	}
	for i, l := range f.Locals {
		if used[i] && l.Once > 0 {
			used[l.Once-1] = true
		}
	}
	local := make([]int32, len(f.Locals))
	locals := []mir.Local{}
	for i, l := range f.Locals {
		local[i] = -1
		if used[i] {
			local[i] = int32(len(locals))
			locals = append(locals, l)
		}
	}
	for i, l := range locals {
		if l.Once > 0 {
			locals[i].Once = local[l.Once-1] + 1
		}
	}
	for i, b := range blocks {
		blocks[i] = renamed(b, local, block)
	}
	f.Blocks, f.Locals, f.Flags = blocks, locals, renamedFlags(f.Flags, local)
	f.Params, f.Results, f.Handed = renamedAll(f.Params, local), renamedAll(f.Results, local), renamedAll(f.Handed, local)
	return f
}
