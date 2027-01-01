package lower

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Where a panic goes. A call, a check and a `panic` may not come back: the panic then
// leaves the function, and what the function still owns has to be freed on the way.
// Each such terminator gets a block to unwind to, which ends the locals that may hold
// a value at that point, the last made first, and then goes on unwinding in the caller.
//
// The blocks form chains: the block of a list of locals ends the first of them and goes
// on with the block of the rest, which other lists share. A function that makes a
// thousand values one after the other, each of which may panic on its way, has a
// thousand lists, of one to a thousand locals; written out one by one they took room
// and time that grew with the square of their number, in every pass after this one.
//
// The blocks are built once the function is whole, from the function itself and not
// from the scopes lowering had open: a local may hold a value from the first statement
// that writes it to the statement that ends it, on some path. That is more than the
// scopes say in two cases, a temporary that is ended by hand and a variable that is
// given its value on the way to its block, and it can never be less. Whether a local
// holds a value on every path, on none or on some is for drop elaboration to say: a
// local that was moved from is ended here like any other, and has nothing to free.
//
// The storage of a parameter or of a result does not end inside the function, so they
// are in no list: a function that goes on unwinding frees what it still owns of them,
// as one that returns frees its parameters.
//
// A function of the package `runtime` that raises a panic runs none of these blocks, and
// neither does any function on a target where nothing unwinds: there a panic ends the
// program.

// thrown returns the value that `panic` takes. The panic holds an `any`, and a value of a
// type that is no interface is made one where the panic is raised: until then it is
// itself, so that `panic("text")` needs nothing here but the text.
func (l *lowerer) thrown(node int32) mir.Operand {
	if at := l.info.Conv[node]; at != 0 {
		step := l.conv(at)
		if step.Kind == check.ConvInterface && step.Next == 0 && l.under(l.typeOf(node)) != types.KindInterface {
			return l.give(l.plain(node, types.Invalid))
		}
	}
	return l.give(l.value(node, l.info.Any))
}

// asks builds the block in which a function that can stop a panic asks whether one of its
// deferred calls recovered it, and what follows: the return of what the named results
// hold, or the unwinding. recovered is the local that says so. It returns the block and
// the results that are variables of the body, which a function that can fail gathers into
// its one result. With failing set, the function was returning an error when the panic
// came, which its result holds already: it returns that, and gathers nothing.
func (l *lowerer) asks(recovered int32, failing bool) (int32, []int32) {
	cf := l.self(l.fn)
	end := source.Span{Start: l.f.Span.End - 1, End: l.f.Span.End}
	values, results := []mir.Operand{}, []int32{}
	if cf.Fails {
		for _, obj := range cf.Results {
			place := l.variable(obj)
			values = append(values, mir.Copy(place, l.obj(obj).Type))
			results = append(results, place.Root)
		}
	}
	back := l.block()
	l.cur = back
	// What the deferred calls left in the holders are the results.
	l.back(end)
	for _, obj := range l.given[l.fn] {
		results = append(results, l.held[obj])
	}
	if cf.Fails && !failing {
		l.succeed(values, end)
	}
	if len(results) > 0 {
		l.emit(mir.Stmt{Kind: mir.StmtEnd, Locals: results, Span: end})
	}
	l.end(mir.Term{Kind: mir.TermReturn, Span: end})
	onward := l.block()
	l.cur = onward
	if len(results) > 0 {
		l.emit(mir.Stmt{Kind: mir.StmtEnd, Locals: results, Span: end})
	}
	l.end(mir.Term{Kind: mir.TermResume, Span: end})
	asked := l.block()
	l.cur = asked
	l.end(mir.Term{Kind: mir.TermBranch, A: mir.Copy(mir.LocalPlace(recovered), types.Bool), Then: back, Else: onward, Span: end})
	return asked, results
}

// panicPassed returns the parameter that a function which recovers has for the panic: the
// address of the place that holds it in the function that can stop it.
func (l *lowerer) panicPassed(span source.Span) mir.Local {
	return mir.Local{Kind: mir.LocalParam, Type: l.info.Types.Raw(types.Invalid), Span: span}
}

// recovered lowers `recover()`: the package `runtime` takes the panic out of the place that
// the function was given the address of, when there is one, and hands its value over.
func (l *lowerer) recovered(t types.Type, span source.Span) mir.Operand {
	passed := mir.Zero(l.info.Types.Raw(types.Invalid))
	if l.f.Recovers {
		passed = mir.Copy(mir.LocalPlace(l.f.Params[len(l.f.Params)-1]), passed.Type)
	}
	dest := mir.LocalPlace(l.temp(t, span))
	l.invoke(mir.Term{Kind: mir.TermCall, Func: l.runtimeFunc(rtir.Recovered), Args: []mir.Arg{{Value: passed, Pass: mir.PassCopy}}, Dests: []mir.Place{dest}, Span: span})
	return mir.Copy(dest, t)
}

// runtimeFunc returns a function of the package `runtime`, which is part of every program.
func (l *lowerer) runtimeFunc(name string) int32 {
	for fi, f := range l.info.Funcs {
		if f.Name == name && !f.Method && l.info.Packages[f.Pkg].Held && l.info.Packages[f.Pkg].Path == "runtime" {
			return l.funcAt[fi]
		}
	}
	broken("a program without the function `" + name + "` of the package `runtime`")
	return 0
}

// frameOnly returns the locals of a body of a loop that own nothing, the last made first: a number, or a window.
// Nothing of them is freed where a panic leaves the body, but they end there with its frame, and the calls that
// the body has put off run after that.
func (l *lowerer) frameOnly(owns []bool, count int) []int32 {
	out := []int32{}
	for i := count - 1; i >= 0; i-- {
		local := l.f.Locals[i]
		if (local.Kind == mir.LocalVar || local.Kind == mir.LocalTemp) && !owns[i] && (!local.Dependent || local.Pinned) && !local.Ref && !l.alone(int32(i)) {
			out = append(out, int32(i))
		}
	}
	return out
}

// putOffBefore reports whether calls may wait where the function starts: it is the body of a loop over a function, and an
// earlier turn has put them off. A panic runs them as well, also one that comes out of a turn that puts nothing off, so
// what the turn did before it is held against what they were lent.
func (l *lowerer) putOffBefore() bool {
	for b, block := range l.f.Blocks {
		for j, s := range block.Stmts {
			if l.inBody() && s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && l.f.GoesOn(b, j) {
				return true
			}
		}
	}
	return false
}

// unwinds gives every terminator of the function that may panic its block to unwind
// to, when the function owns anything there.
func (l *lowerer) unwinds() {
	count := len(l.f.Blocks)
	// A panic that leaves the function runs its deferred calls first.
	deferred := mir.Stmt{}
	if len(l.order) > 0 {
		deferred = l.running(l.f.Span)
	} else {
		l.f.Stops = false // the literal that calls `recover` stands where control never comes, in the body of a loop
	}
	// A function with deferred calls takes over what the body of a loop over a
	// function handed it (see takeOver), in locals that are ended like any other.
	givens := []int32{}
	if len(l.order) > 0 && l.fn >= 0 && len(l.sites) > 0 {
		givens = l.takers()
	}
	locals := len(l.f.Locals)
	// owns has the locals that may own something: not one that stands for a place or
	// holds the bits of what another owns, and not a number or a boolean.
	owns := []bool{}
	for _, local := range l.f.Locals {
		owns = append(owns, !local.Dependent && !local.Ref && l.marked(local.Type))
	}
	// in has, for each block, the locals that may hold a value where it starts, one bit
	// a local, and after those one bit that says whether a `defer` statement may have run,
	// and two for each place that deferred literals take over. The first says whether a statement
	// may have run that hands a literal the holder of the place, and the second whether that
	// literal may still wait: the deferred calls have not run since.
	words := (locals+2*len(l.taking))/64 + 1
	in := [][]uint64{}
	reached := []bool{}
	for i := 0; i < count; i++ {
		in = append(in, make([]uint64, words))
		reached = append(reached, false)
	}
	for _, p := range l.f.Params {
		in[0][p/64] |= uint64(1) << uint(p%64)
	}
	if l.putOffBefore() {
		in[0][locals/64] |= uint64(1) << uint(locals%64)
	}
	reached[0] = true
	// at has what in has, where the terminator of the block runs.
	at := [][]uint64{}
	for i := 0; i < count; i++ {
		at = append(at, []uint64{})
	}
	for changed := true; changed; {
		changed = false
		for i := 0; i < count; i++ {
			if !reached[i] {
				continue
			}
			b := l.f.Blocks[i]
			out := []uint64{}
			out = append(out, in[i]...)
			for _, s := range b.Stmts {
				switch s.Kind {
				case mir.StmtAssign, mir.StmtBorrow:
					if !s.Dest.Global {
						out[s.Dest.Root/64] |= uint64(1) << uint(s.Dest.Root%64)
					}
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer {
						out[locals/64] |= uint64(1) << uint(locals%64)
						for _, arg := range s.Args {
							if t := l.handedAt(arg); t >= 0 {
								for _, bit := range []int{locals + 1 + t, locals + 1 + len(l.taking) + t} {
									out[bit/64] |= uint64(1) << uint(bit%64)
								}
							}
						}
					}
					if s.Kind == mir.StmtAssign && s.Rv == mir.RvRunDefers {
						for t := range l.taking {
							bit := locals + 1 + len(l.taking) + t
							out[bit/64] &^= uint64(1) << uint(bit%64)
						}
					}
				case mir.StmtEnd:
					for _, local := range s.Locals {
						out[local/64] &^= uint64(1) << uint(local%64)
						if t := l.holderAt(local); t >= 0 {
							bit := locals + 1 + t
							out[bit/64] &^= uint64(1) << uint(bit%64)
							if bit += len(l.taking); out[bit/64]&(uint64(1)<<uint(bit%64)) != 0 {
								l.endsEarly(l.late[l.fn][t].obj)
								out[bit/64] &^= uint64(1) << uint(bit%64)
							}
						}
					}
				}
			}
			at[i] = out
			flow := func(to int32, with []uint64) {
				if !reached[to] {
					reached[to] = true
					changed = true
				}
				for k, word := range with {
					if word&^in[to][k] != 0 {
						in[to][k] |= word
						changed = true
					}
				}
			}
			t := b.Term
			switch t.Kind {
			case mir.TermGoto, mir.TermAssert:
				flow(t.Then, out)
			case mir.TermBranch, mir.TermIs:
				flow(t.Then, out)
				flow(t.Else, out)
			case mir.TermSwitch:
				for _, target := range t.Targets {
					flow(target, out)
				}
			case mir.TermCall, mir.TermCallMethod, mir.TermCallValue, mir.TermCompare, mir.TermFind:
				// What the terminator yields is there only where it continues.
				with := []uint64{}
				with = append(with, out...)
				for _, d := range t.Dests {
					if !d.Global {
						with[d.Root/64] |= uint64(1) << uint(d.Root%64)
					}
				}
				flow(t.Then, with)
				if t.Kind == mir.TermFind {
					flow(t.Else, out)
				}
			}
		}
	}
	// A panic that comes out of a loop over a function may find calls that the body has put off, which nothing says ahead
	// of the loop (see putOffOnPanic).
	tells := map[int]telling{}
	for _, t := range l.telling {
		if !reached[t.site] {
			l.f.Blocks[t.last].Term.Kind = mir.TermUnreachable // as the loop is
			continue
		}
		tells[int(t.site)] = t
		at[t.site][locals/64] |= uint64(1) << uint(locals%64)
	}
	// due reports whether a deferred literal may wait for a place where the terminator of a
	// block runs. Everywhere else the place stays with its variable.
	due := func(i int, taken int) bool {
		bit := locals + 1 + taken
		return reached[i] && at[i][bit/64]&(uint64(1)<<uint(bit%64)) != 0
	}
	for i := 0; i < count && len(l.taking) > 0; i++ {
		kept := []mir.Stmt{}
		for _, s := range l.f.Blocks[i].Stmts {
			if t := l.takenBy(s); t < 0 || due(i, t) {
				kept = append(kept, s)
			}
		}
		l.f.Blocks[i].Stmts = kept
	}
	// before reports whether a panic comes out of a block while deferred calls may be
	// waiting to run. None is where no `defer` statement was reached yet, and they have run
	// where one of them panicked at a return.
	before := func(i int) bool {
		t := l.f.Blocks[i].Term
		return reached[i] && t.MayPanic() && at[i][locals/64]&(uint64(1)<<uint(locals%64)) != 0 && !(t.Kind == mir.TermAssert && t.Panic == mir.PanicDeferred)
	}
	// In a function that can stop a panic the frees end in the block asked, and the results
	// that are variables of the body are not freed before it.
	asked, isResult := int32(0), map[int32]bool{}
	// takes has the blocks that a panic leaves while the body of a loop over a function
	// may have returned (see takeOver), and erring the block asked of a function that
	// was returning an error then.
	takes, erring := map[int]bool{}, int32(0)
	if l.f.Stops {
		l.f.Locals[deferred.Dest.Root].Type = types.Bool
		for i := 0; i < count && asked == 0; i++ {
			if !before(i) {
				continue
			}
			to, results := l.asks(deferred.Dest.Root, false)
			asked = to
			for _, r := range results {
				isResult[r] = true
			}
		}
	}
	if len(givens) > 0 {
		// What is taken over at a site may be held when the locals are ended: the
		// locals of takers, and in a function that can fail the named results, which
		// are variables of the body. Where the function can stop the panic, those
		// are ended in the block asked.
		held := []int32{}
		held = append(held, givens...)
		if cf := l.self(l.fn); cf.Fails && !l.f.Stops {
			for _, obj := range cf.Results {
				held = append(held, l.variable(obj).Root)
			}
		}
		for _, site := range l.sites {
			if int(site) < count && before(int(site)) {
				takes[int(site)] = true
				for _, g := range held {
					at[site][g/64] |= uint64(1) << uint(g%64)
				}
			}
		}
		if l.f.Stops && len(takes) > 0 && l.self(l.fn).Fails {
			erring, _ = l.asks(deferred.Dest.Root, true)
		}
	}
	made := len(l.f.Blocks) // the first block of the chains
	// rest has the block that ends a local and goes on with the block of the locals
	// below it: its key is the local and that block, 0 for none. first has the block a
	// panic comes to when the function has deferred calls, which run before anything
	// is ended: its key is the block of the whole list, and the places that move into their
	// holders there.
	rest := map[string]int32{}
	first := map[string]int32{}
	last := int32(0) // the block that ends nothing, when there is one
	// after has the block in which a panic leaves the body of a loop over a function that put calls
	// off: they wait on, so everything that the body has ends before it.
	after := int32(0)
	// chain returns the block that a panic out of block i comes to, where the frees end
	// in the block final when deferred calls are waiting; -1 where the panic leaves
	// the function with nothing to do on the way.
	chain := func(i int, final int32) int32 {
		span := l.f.Blocks[i].Term.Span
		any := false
		to := int32(0)
		defers := before(i)
		waits := defers && l.inBody()
		if waits {
			if after == 0 {
				deferred.Span = span
				stmts := []mir.Stmt{}
				if list := l.frameOnly(owns, locals); len(list) > 0 {
					stmts = append(stmts, mir.Stmt{Kind: mir.StmtEnd, Locals: list, Span: span})
				}
				stmts = append(stmts, deferred)
				l.f.Blocks = append(l.f.Blocks, mir.Block{Stmts: stmts, Term: mir.Term{Kind: mir.TermResume, Span: span}})
				after = int32(len(l.f.Blocks) - 1)
			}
			to, defers = after, false
		}
		if defers {
			to = final
		}
		for k := 0; k < locals; k++ {
			if at[i][k/64]&(uint64(1)<<uint(k%64)) == 0 || !owns[k] {
				continue
			}
			any = true
			if kind := l.f.Locals[k].Kind; kind == mir.LocalParam || kind == mir.LocalResult || to == final && defers && isResult[int32(k)] || l.alone(int32(k)) {
				continue
			}
			key := strconv.Itoa(k) + " " + strconv.Itoa(int(to))
			next, ok := rest[key]
			if !ok {
				block := mir.Block{Stmts: []mir.Stmt{{Kind: mir.StmtEnd, Locals: []int32{int32(k)}, Span: span}}, Term: mir.Term{Kind: mir.TermResume, Span: span}}
				if to != 0 {
					block.Term = mir.Term{Kind: mir.TermGoto, Then: to, Span: span}
				}
				l.f.Blocks = append(l.f.Blocks, block)
				next = int32(len(l.f.Blocks) - 1)
				rest[key] = next
			}
			to = next
		}
		if !any && !defers && !waits {
			return -1
		}
		if defers {
			key := strconv.Itoa(int(to))
			for taken := range l.taking {
				if due(i, taken) {
					key += " " + strconv.Itoa(taken)
				}
			}
			start, ok := first[key]
			if !ok {
				deferred.Span = span
				block := mir.Block{Stmts: l.filled(true, span), Term: mir.Term{Kind: mir.TermResume, Span: span}}
				for taken := range l.taking {
					if due(i, taken) {
						block.Stmts = append(block.Stmts, l.takes(taken, span))
					}
				}
				block.Stmts = append(block.Stmts, deferred)
				if to != 0 {
					block.Term = mir.Term{Kind: mir.TermGoto, Then: to, Span: span}
				}
				l.f.Blocks = append(l.f.Blocks, block)
				start = int32(len(l.f.Blocks) - 1)
				first[key] = start
			}
			to = start
		} else if to == 0 {
			// Only parameters and results hold a value: the block frees them where it
			// goes on unwinding.
			if last == 0 {
				l.f.Blocks = append(l.f.Blocks, mir.Block{Stmts: []mir.Stmt{}, Term: mir.Term{Kind: mir.TermResume, Span: span}})
				last = int32(len(l.f.Blocks) - 1)
			}
			to = last
		}
		return to
	}
	// over has the block of takeOver that leads to a block of the chains.
	over := map[int32]int32{}
	for i := 0; i < count; i++ {
		if !reached[i] || !l.f.Blocks[i].Term.MayPanic() {
			continue
		}
		to := chain(i, asked)
		if to < 0 {
			continue
		}
		if takes[i] {
			// Two sites with the same locals to end share the blocks.
			entry, ok := over[to]
			if !ok {
				at := i
				failing := func() int32 { return chain(at, erring) }
				if !l.f.Stops {
					// No deferred call stops the panic: the error that the body was
					// returning goes the way of the values.
					failing = func() int32 { return to }
				}
				entry = l.takeOver(to, failing, givens, l.f.Blocks[i].Term.Span)
				over[to] = entry
			}
			to = entry
		}
		if t, tell := tells[i]; tell {
			l.f.Blocks[t.last].Term = mir.Term{Kind: mir.TermGoto, Then: to, Span: l.f.Blocks[t.last].Term.Span}
			to = t.entry
		}
		l.f.Blocks[i].Term.Unwind = to
	}
	// A chain was made from its far end, so each block came before the one that leads to
	// it. The passes after this one go through the blocks in their order until nothing
	// changes, and what they know travels along a chain: against the order, that takes a
	// round for every block of the chain. The new blocks are put in the other order.
	total := len(l.f.Blocks)
	turned := func(b int32) int32 {
		if int(b) < made {
			return b
		}
		return int32(made + total - 1 - int(b))
	}
	blocks := []mir.Block{}
	for i := 0; i < made; i++ {
		b := l.f.Blocks[i]
		b.Term.Unwind = turned(b.Term.Unwind)
		b.Term.Then = turned(b.Term.Then)
		blocks = append(blocks, b)
	}
	for i := total - 1; i >= made; i-- {
		b := l.f.Blocks[i]
		switch b.Term.Kind {
		case mir.TermGoto:
			b.Term.Then = turned(b.Term.Then)
		case mir.TermSwitch:
			// The blocks of takeOver, which ask what the body of a loop left.
			targets := []int32{}
			for _, target := range b.Term.Targets {
				targets = append(targets, turned(target))
			}
			b.Term.Targets = targets
		}
		blocks = append(blocks, b)
	}
	l.f.Blocks = blocks
}
