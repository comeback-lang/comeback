package mir

// The deferred calls of a function wait in a list, which is walked where the function is left. A
// function that puts each of its calls off at most once needs none: which calls it has is known,
// and which comes first, so it runs each where its record lies, if it was put off at all. An
// optimizer then sees what is called, and a deferred call costs no more than one that is written
// at every way out.

// The most deferred calls that a function runs without a list, and the most copies of them that
// all its ways out may hold together. A way out that returns holds each twice, since one that
// panics leaves the others to be run as where the function unwinds.
const (
	mostPutOff = 8
	mostCopies = 24
)

// PutOff returns the deferred calls of a function that needs no list of them, each by the local
// that stands for it, in an order in which they are put off. ok is false for a function that
// needs the list: one of its `defer` statements may run more than once, or it has so many that
// the code at its ways out would grow.
func PutOff(f Func) (holders []int32, ok bool) {
	type place struct {
		holder int32
		block  int
	}
	calls, passes := []place{}, 0
	seen := map[int32]bool{}
	for i, b := range f.Blocks {
		for _, s := range b.Stmts {
			switch {
			case s.Kind == StmtAssign && s.Rv == RvRunDefers:
				passes++
				if b.Term.Kind == TermAssert && b.Term.Panic == PanicDeferred {
					passes++ // the function returns here
				}
			case s.Kind == StmtAssign && s.Rv == RvDefer:
				if s.Flag || seen[s.Dest.Root] {
					return []int32{}, false
				}
				seen[s.Dest.Root] = true
				calls = append(calls, place{s.Dest.Root, i})
			}
		}
	}
	if len(calls) == 0 || len(calls) > mostPutOff || len(calls)*passes > mostCopies {
		return []int32{}, false
	}
	// before says of two calls whether the first is put off before the second, where both are.
	reach := make([][]bool, len(calls))
	for i, c := range calls {
		reach[i] = behind(f, c.block)
	}
	before := func(i int, j int) bool {
		return calls[i].block == calls[j].block && i < j || calls[i].block != calls[j].block && reach[i][calls[j].block]
	}
	for i, c := range calls {
		if reach[i][c.block] {
			return []int32{}, false // a way leads back to the statement
		}
	}
	holders, taken := []int32{}, make([]bool, len(calls))
	for len(holders) < len(calls) {
		next := -1
		for i := range calls {
			first := !taken[i]
			for j := range calls {
				first = first && (taken[j] || !before(j, i))
			}
			if first {
				next = i
				break
			}
		}
		if next < 0 {
			return []int32{}, false
		}
		taken[next] = true
		holders = append(holders, calls[next].holder)
	}
	return holders, true
}

// behind returns the blocks that a way leads to from the end of a block, that of a panic
// included.
func behind(f Func, from int) []bool {
	reached := make([]bool, len(f.Blocks))
	work := []int{from}
	for i := 0; i < len(work); i++ {
		t := f.Blocks[work[i]].Term
		next := t.successors()
		if t.Unwind != 0 {
			next = append(next, t.Unwind)
		}
		for _, to := range next {
			if !reached[to] {
				reached[to] = true
				work = append(work, int(to))
			}
		}
	}
	return reached
}
