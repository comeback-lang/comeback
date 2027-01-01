package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds the verifier's rules on function values that borrow: what a function
// with a `from` clause returns, and what a caller makes of it.
//
// Such a value is an owner: it has an environment, which is freed with it. What it
// borrows from is not written in it, so the ownership checker cannot follow it as it
// follows a function literal that borrows. Lowering therefore marks the local that
// holds one (Local.Carried), and makes beside it a carrier: a function value that
// borrows the owner and every place the owner borrows from, by the forms that the
// ownership checker follows. The rules here hold lowering to that, so that the other
// passes take nothing on trust:
//
//   - a local is marked wherever a value that borrows gets into it: the result of a
//     call of a function with From whose parameter is lent a place, a function value
//     that owns its environment and holds a borrowed place in it, and whatever such
//     a value is moved to;
//   - a marked local is moved to a marked local, dropped, and lent to its carrier,
//     and nothing else: it is never stored in a place, never passed, and never
//     called but through the carrier. The parameter that an adapter takes over
//     borrows from nothing that the adapter can name, and is called and lent as it
//     is, and looked at by a temporary that nothing else names;
//   - the carrier is made where the owner gets its value, before anything else can
//     run, and it holds every temporary that stands for what the owner borrows from;
//   - a function returns a marked value only where it has From, and only one that
//     borrows from places of the parameter that From names. That such a parameter, where
//     it is a slice, is given a window of itself and of nothing else is held by
//     VerifyBorrows, which knows what each local refers to (see ofCaller);
//   - a function value that owns its environment borrows a place in it only in a
//     function with From, and only a place of that parameter.

// origin is one statement or terminator that gives a marked local its value.
type origin struct {
	block int
	stmt  int // -1 for the terminator
	// sources are the temporaries that stand for what the value borrows from, where
	// the statement says so itself: a call, a function value.
	sources []int32
	// from is the marked local that the value is moved out of, or -1: the value
	// borrows from what that one borrows from.
	from int32
}

// carrierAt is one statement that makes a carrier.
type carrierAt struct {
	block   int
	stmt    int
	owner   int32
	sources []int32
}

// borrowing checks the function against the rules on function values that borrow.
func (v *verifier) borrowing() {
	f := v.f
	T := &v.p.Types
	marked := func(p Place) bool {
		return !p.Global && int(p.Root) >= 0 && int(p.Root) < len(f.Locals) && f.Locals[p.Root].Carried
	}
	whole := func(p Place) bool {
		return marked(p) && len(p.Proj) == 0
	}
	v.where = "signature"
	for _, param := range f.Named() {
		// Whatever is returned may hold the address of the parameter, also a function value
		// that captured a view of it: that has to be the address of the caller's place, and
		// not of a copy which the call was given. Of a slice, a map and a function value the bits
		// are enough, and a view is copied, or taken over, with what it borrows.
		p := f.Locals[param]
		if kind := T.Under(p.Type); !p.Ref && !p.Carried && kind != types.KindSlice && kind != types.KindMap && kind != types.KindFunc && !T.HoldsBorrow(p.Type) {
			v.fail("the parameter that `from` names is not passed as the place that the caller has: what is returned may refer to it")
		}
	}
	// The parameters that From names, where the result is a function value.
	named, taken := []int32{}, false
	if len(f.From) > 0 && !f.LendsPlace(*T) {
		for _, s := range f.From {
			if s.At < 0 || s.At >= len(f.Params) || len(f.Results) != 1 {
				v.fail("a function whose result borrows from a parameter that it does not have, or which has not one result")
				return
			}
		}
		named = f.Named()
		if !f.Locals[f.Results[0]].Carried {
			v.fail("the result of a function with a `from` clause is not marked as a value that borrows")
		}
		for _, param := range named {
			// A parameter that is taken over holds a function value, and has the mark; one
			// that is lent has not. A parameter of a copy type is neither: in an instance
			// of a function with type parameters the result then borrows a value that the
			// function has to itself, and the caller keeps its argument lent all the same.
			p := f.Locals[param]
			lent := p.Ref || p.Dependent
			taken = taken || p.Carried
			if p.Carried && lent {
				v.fail("the parameter that `from` names is lent, and marked as a value that the function takes over")
			}
			if !p.Carried && !lent && T.Under(p.Type) == types.KindFunc && !T.IsCopy(p.Type) {
				v.fail("the parameter that `from` names is a function value that the function takes over, without the mark")
			}
		}
		if taken && len(f.From) != 1 {
			v.fail("a function takes over the function value that its result borrows from, and names something else as well")
		}
	}
	if f.Carrier && (f.Captures < 1 || len(f.Params) < int(f.Captures)) {
		v.fail("a carrier that holds no owner")
		return
	}
	for i, l := range f.Locals {
		if !l.Carried {
			continue
		}
		v.where = "_" + strconv.Itoa(i)
		captured := l.Kind == LocalParam && f.Captured(int32(i))
		if T.Under(l.Type) != types.KindFunc {
			v.fail("a local of the type " + v.name(l.Type) + " is marked as a function value that borrows")
		}
		if (l.Ref || l.Dependent) && !captured {
			v.fail("a local that owns nothing is marked as the owner of a function value that borrows")
		}
		if l.Kind == LocalParam && !captured && (len(named) == 0 || !f.Names(int32(i))) {
			v.fail("a parameter is marked as a function value that borrows, and no `from` clause names it")
		}
		if l.Kind == LocalResult && len(named) == 0 {
			v.fail("a result is marked as a function value that borrows, in a function without a `from` clause")
		}
	}
	origins := map[int32][]origin{}
	carriers := []carrierAt{}
	// written has the sources that a carrier holds by their address: those that were lent for writing.
	written := map[int32]bool{}
	// lentParam reports whether a marked local is one that is used as it is: the
	// parameter that an adapter takes over, here or in a function literal that
	// captured it.
	lentParam := func(o Operand) bool {
		return o.Kind == OperandCopy && whole(o.Place) && f.Locals[o.Place.Root].Kind == LocalParam
	}
	// behind returns the temporary that stands for what the view at a place borrows, for the
	// carrier of the function value that a statement or a call is about to make of the view.
	// It is made right before: nothing comes between that gives the view something else. The
	// flag that says whether a view which is moved there has a value is set in between.
	flag := func(s Stmt) bool {
		if s.Kind != StmtAssign || s.Dest.Global {
			return false
		}
		for _, given := range f.Flags {
			if given.Local == s.Dest.Root {
				return true
			}
		}
		return false
	}
	behind := func(block int, stmt int, place Place) (int32, bool) {
		for j := stmt - 1; j >= 0; j-- {
			s := f.Blocks[block].Stmts[j]
			if flag(s) {
				continue
			}
			if s.Kind != StmtBorrow {
				return 0, false
			}
			if samePlace(s.Base, Lent(place)) && !s.Dest.Global && len(s.Dest.Proj) == 0 {
				return s.Dest.Root, true
			}
		}
		return 0, false
	}
	// partly returns the temporary that stands for the part of an argument which the clause of
	// the callee names, for the carrier of what a call yields. One for reading is made right
	// before the call. The call is lent the argument whole, so one for writing is made right
	// after it, and so is one for reading where the call was lent the argument to be written.
	partly := func(b int, t Term, part Place, later bool, write bool) (int32, bool) {
		at, stmts := b, f.Blocks[b].Stmts
		if later {
			if int(t.Then) < 0 || int(t.Then) >= len(f.Blocks) {
				return 0, false
			}
			at = int(t.Then)
			at, _ = v.after(at, 0)
			stmts = f.Blocks[at].Stmts
		}
		for i := range stmts {
			j := i
			if !later {
				j = len(stmts) - 1 - i
			}
			s := stmts[j]
			if flag(s) {
				continue
			}
			if s.Kind != StmtBorrow {
				return 0, false
			}
			if samePlace(s.Base, part) && s.Mut == write && !s.Dest.Global && len(s.Dest.Proj) == 0 {
				return s.Dest.Root, true
			}
		}
		return 0, false
	}
	// stands returns the temporary that an operand reads whole, where that is one
	// which stands for a place.
	stands := func(o Operand) (int32, bool) {
		if o.Kind != OperandCopy || o.Place.Global || len(o.Place.Proj) != 0 || int(o.Place.Root) >= len(f.Locals) {
			return 0, false
		}
		l := f.Locals[o.Place.Root]
		return o.Place.Root, l.Kind == LocalTemp && l.Ref
	}
	for b, block := range f.Blocks {
		for j, s := range block.Stmts {
			v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
			// Every mention of a marked local in the statement, and those that a
			// rule admits.
			mentions, admitted := 0, 0
			count := func(o Operand) {
				if o.Reads() && marked(o.Place) {
					mentions++
				}
			}
			switch s.Kind {
			case StmtEnd:
				// The storage of an owner ends: what it still holds is freed there.
				continue
			case StmtDrop:
				if marked(s.Base) && !whole(s.Base) {
					v.fail("a part of a function value that borrows is freed")
				}
				continue
			case StmtBorrow, StmtSwap, StmtDelete, StmtClear:
				if s.Kind == StmtBorrow && !s.Mut && whole(s.Base) && f.Locals[s.Base.Root].Kind == LocalParam && v.onlyMade(s.Dest) {
					continue // looked at where it is, as `_ = seq` does
				}
				if marked(s.Base) || (s.Kind != StmtDelete && s.Kind != StmtClear && marked(s.Dest)) {
					v.fail("_" + strconv.Itoa(int(s.Base.Root)) + " or _" + strconv.Itoa(int(s.Dest.Root)) + " holds a function value that borrows, and is borrowed, exchanged or cleared")
				}
				count(s.A)
				if mentions > 0 {
					v.fail("a function value that borrows is the operand of a statement that keeps or changes nothing of it")
				}
				continue
			case StmtPrint:
				for _, o := range s.Args {
					count(o)
				}
				if mentions > 0 {
					v.fail("a function value that borrows is printed")
				}
				continue
			}
			count(s.A)
			count(s.B)
			for _, o := range s.Args {
				count(o)
			}
			if marked(s.Dest) {
				mentions++
			}
			if s.UsesBase() && marked(s.Base) {
				mentions++
			}
			switch s.Rv {
			case RvUse:
				dest := whole(s.Dest)
				from := int32(-1)
				if s.A.Kind == OperandMove && whole(s.A.Place) {
					if dest {
						admitted++
						from = s.A.Place.Root
					} else {
						v.fail("a function value that borrows moves out of _" + strconv.Itoa(int(s.A.Place.Root)) + " into a place that is not marked as one that holds such a value")
					}
				}
				if dest {
					admitted++
					if s.A.Kind != OperandMove || s.A.Place.Global || len(s.A.Place.Proj) != 0 {
						v.fail("_" + strconv.Itoa(int(s.Dest.Root)) + ", which holds a function value that borrows, is given a value that is not moved out of a whole local")
					}
					origins[s.Dest.Root] = append(origins[s.Dest.Root], origin{block: b, stmt: j, sources: []int32{}, from: from})
				}
			case RvClosure:
				if int(s.Func) < 0 || int(s.Func) >= len(v.p.Funcs) {
					continue
				}
				callee := v.p.Funcs[s.Func]
				passed := s.Passed()
				switch {
				case callee.Carrier:
					// The carrier: the owner first, then what the owner borrows from.
					if s.Flag || len(passed) < 1 || passed[0].Value.Kind != OperandCopy || !whole(passed[0].Value.Place) || f.Locals[passed[0].Value.Place.Root].Kind == LocalParam {
						v.fail("a carrier is made of what is no owner of a function value that borrows, or owns what it holds")
						continue
					}
					admitted++
					found := carrierAt{block: b, stmt: j, owner: passed[0].Value.Place.Root, sources: []int32{}}
					for k := 1; k < len(passed); k++ {
						at, ok := stands(passed[k].Value)
						if !ok || (passed[k].Pass != PassRef && passed[k].Pass != PassInout) {
							v.fail("a carrier holds, beside its owner, what is no temporary that stands for a place")
							continue
						}
						found.sources = append(found.sources, at)
						if passed[k].Pass == PassInout || f.Locals[at].Borrow == BorrowWrite {
							written[at] = true
						}
					}
					carriers = append(carriers, found)
				case s.Flag:
					// A function value that owns its environment.
					sources := []int32{}
					from := int32(-1)
					borrows := false
					for k, arg := range passed {
						if k >= len(callee.Params) {
							break
						}
						param := callee.Locals[callee.Params[k]]
						if param.Borrow != BorrowNone {
							borrows = true
							at, ok := stands(arg.Value)
							switch {
							case !ok:
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " is borrowed by a function value that owns its environment, and is no temporary that stands for a place")
							case len(named) == 0 || taken:
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " is borrowed by a function value that owns its environment, in a function whose `from` clause names no parameter that is lent")
							case !v.standsFor(at, named, map[int32]bool{}):
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " is borrowed by a function value that owns its environment, and is no place of the parameter that `from` names")
							case v.standsForValue(at, named) && (param.Borrow == BorrowWrite || T.HoldsCell(param.Type)):
								// The environment would hold the address of a slot in
								// the frame of this function, which ends with it.
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " is borrowed where it is by a function value that owns its environment, and the parameter that `from` names is a value of this function")
							case param.Borrow == BorrowWrite && v.ownWindow(at, 0):
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " is borrowed where it is by a function value that owns its environment, and is a window that this function made")
							default:
								sources = append(sources, at)
							}
							continue
						}
						if T.HoldsBorrow(param.Type) {
							// The environment has the view itself, or a copy of it.
							borrows = true
							switch at, ok := behind(b, j, arg.Value.Place); {
							case !arg.Value.Reads() || arg.Pass != PassCopy && arg.Pass != PassMove:
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " holds a view, and is neither copied nor moved into the environment that owns it")
							case !ok:
								v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " holds a view, and nothing before says that what it borrows is held")
							default:
								sources = append(sources, at)
							}
							continue
						}
						if arg.Value.Reads() && marked(arg.Value.Place) {
							if arg.Value.Kind != OperandMove || !whole(arg.Value.Place) || !param.Carried {
								v.fail("a function value that borrows is captured by " + callee.Name + " otherwise than by a move into a capture that is marked for it")
								continue
							}
							admitted++
							borrows = true
							if from >= 0 {
								v.fail(callee.Name + " takes over two function values that borrow")
							}
							from = arg.Value.Place.Root
						}
					}
					if borrows && !whole(s.Dest) {
						v.fail("a function value of " + callee.Name + " borrows, and is made in a place that is not marked as one that holds such a value")
					}
					if whole(s.Dest) {
						admitted++
						origins[s.Dest.Root] = append(origins[s.Dest.Root], origin{block: b, stmt: j, sources: sources, from: from})
					}
				default:
					// A function value that borrows what it captured: the parameter
					// that an adapter takes over may be among it, where it is.
					for k, arg := range passed {
						if k < len(callee.Params) && callee.Locals[callee.Params[k]].Borrow != BorrowNone {
							v.fail("value " + strconv.Itoa(k+1) + " of " + callee.Name + " is marked as borrowed by an environment, in a function value that owns none")
						}
						if lentParam(arg.Value) && (arg.Pass == PassRef || arg.Pass == PassInout) {
							admitted++
							if k < len(callee.Params) && !callee.Locals[callee.Params[k]].Carried {
								v.fail("a function value that borrows is captured by " + callee.Name + " in a capture that is not marked for it")
							}
						}
					}
				}
			}
			if s.Kind == StmtAssign && s.Rv == RvDefer {
				// The parameter that an adapter took over, lent to a deferred call
				// where it is, as it is lent to a call, or read where it is by a
				// deferred literal that captured it, or called by one.
				for k, o := range s.Args {
					if lentParam(o) && marked(o.Place) && k < len(s.Passes) && (s.Passes[k] == PassLend || s.Passes[k] == PassRef || s.Passes[k] == PassInout && v.handedToLiteral(s.Func, k)) {
						admitted++
					}
				}
			}
			if mentions != admitted {
				v.fail("a function value that borrows is used otherwise than by a move, an end, or through its carrier")
			}
		}
		t := block.Term
		v.where = "b" + strconv.Itoa(b) + " terminator"
		mentions, admitted := 0, 0
		count := func(o Operand) {
			if o.Reads() && marked(o.Place) {
				mentions++
			}
		}
		count(t.A)
		count(t.X)
		count(t.Y)
		for _, arg := range t.Args {
			count(arg.Value)
		}
		calls := t.Kind == TermCall || t.Kind == TermCallValue || t.Kind == TermCallMethod
		if calls {
			for _, d := range t.Dests {
				if marked(d) {
					mentions++
				}
			}
		}
		if t.Kind == TermCallValue && lentParam(t.A) {
			admitted++ // called where it is
		}
		// The argument that a function with From takes for the parameter it names.
		over := -1
		sources := []int32{}
		from := int32(-1)
		borrows := false
		if t.Kind == TermCall && int(t.Func) >= 0 && int(t.Func) < len(v.p.Funcs) {
			callee := v.p.Funcs[t.Func]
			for _, s := range callee.From {
				if s.At >= len(t.Args) {
					v.fail("the call of " + callee.Name + " has no argument for the parameter that its `from` clause names")
				}
			}
		}
		if yields := v.p.Yields(t); len(yields) > 0 {
			value := len(t.Dests) == 1 && !T.HoldsBorrow(PlaceType(v.p, f, t.Dests[0]))
			for i := 0; i < len(yields) && value; i++ {
				callee := yields[i]
				k := callee.Arg
				arg := t.Args[k]
				switch {
				case callee.Viewed && !callee.Self:
					// The result borrows what the view in the argument does.
					borrows = true
					if at, ok := behind(b, len(block.Stmts), arg.Value.Place); !arg.Value.Reads() || !ok {
						v.fail("the result of " + callee.Name + " borrows what a view does, and nothing before the call says that this is held")
					} else {
						sources = append(sources, at)
					}
				case callee.Over:
					// An adapter: the result borrows from what the argument borrowed
					// from.
					if arg.Value.Kind == OperandMove && whole(arg.Value.Place) {
						over = k
						admitted++
						borrows = true
						from = arg.Value.Place.Root
					}
				case arg.Pass == PassLend || arg.Pass == PassInout || arg.Pass == PassRef:
					// A constructor: the result borrows from the argument.
					borrows = true
					write := arg.Pass == PassInout
					at, ok := stands(arg.Value)
					if len(callee.Path) > 0 {
						at, ok = partly(b, t, callee.Named(), write, write)
					}
					if place, is := v.lentAgain(t, k, callee); is && write {
						// The result only reads, and the caller has lent the place anew for that.
						if other, found := partly(b, t, place, true, false); found {
							at, ok = other, true
						}
					}
					switch {
					case !ok:
						v.fail("the argument that the result of " + callee.Name + " borrows from is no temporary that stands for a place")
					case write && f.Locals[at].Borrow != BorrowWrite:
						v.fail("_" + strconv.Itoa(int(at)) + " stands for a place that " + callee.Name + " is lent for writing, and does not say so")
					default:
						sources = append(sources, at)
					}
				}
			}
			if borrows && (len(t.Dests) != 1 || !whole(t.Dests[0])) {
				v.fail("the result of " + yields[0].Name + " borrows, and is put in a place that is not marked as one that holds such a value")
			}
		}
		if calls {
			for k, arg := range t.Args {
				if k != over && lentParam(arg.Value) && (arg.Pass == PassLend || t.Kind == TermCall && v.capturedCarried(t.Func, k, arg.Pass)) {
					admitted++ // lent where it is, or captured by a literal that is called where it is written
				}
			}
			for _, d := range t.Dests {
				if whole(d) {
					admitted++
					origins[d.Root] = append(origins[d.Root], origin{block: b, stmt: -1, sources: sources, from: from})
				}
			}
		}
		if mentions != admitted {
			v.fail("a function value that borrows is used otherwise than by a move, an end, or through its carrier")
		}
	}
	// What each marked local borrows from, by where it gets its value.
	needed := map[int32][]int32{}
	done := map[int32]bool{}
	for local := range f.Locals {
		v.needs(int32(local), origins, needed, done, 0)
	}
	for i, l := range f.Locals {
		local := int32(i)
		if !l.Carried || l.Kind == LocalParam {
			continue
		}
		v.where = "_" + strconv.Itoa(i)
		if l.Kind == LocalResult {
			// What is returned borrows from places of the parameter that From names,
			// and from nothing else.
			for _, source := range needed[local] {
				if v.standsBehind(source, map[int32]bool{}) {
					continue // the pass on borrows knows what a view borrows
				}
				if len(named) == 0 || taken || !v.standsFor(source, named, map[int32]bool{}) {
					v.fail("the function returns a function value that borrows from _" + strconv.Itoa(int(source)) + ", which is no place of the parameter that `from` names")
				}
				if written[source] && v.ownWindow(source, 0) {
					v.fail("the function returns a function value that refers to _" + strconv.Itoa(int(source)) + ", a window that is gone when the function returns")
				}
			}
			// And the result stays lent with all of it up to the return: a carrier
			// of the result is made after the deferred calls have run.
			for _, at := range origins[local] {
				sources := []int32{}
				sources = append(sources, at.sources...)
				if at.from >= 0 {
					sources = append(sources, needed[at.from]...)
				}
				if len(sources) > 0 && !v.keptToReturn(local, at, sources, origins[local], carriers) {
					v.fail("the function returns a function value that borrows, and no carrier of the result holds what it borrows from where the function returns")
				}
			}
			continue
		}
		if len(origins[local]) > 1 {
			v.fail("an owner of a function value that borrows gets its value in more than one place")
			continue
		}
		if len(origins[local]) == 0 {
			continue
		}
		// The carrier follows at once, and holds every source.
		at := origins[local][0]
		block, stmt := at.block, at.stmt+1
		if at.stmt < 0 {
			block, stmt = int(f.Blocks[at.block].Term.Then), 0
		}
		// Drop elaboration sets the flags of what the statement gave a value first,
		// in a block of its own where the statement is a call.
		for hops := 0; hops < 4 && block >= 0 && block < len(f.Blocks); hops++ {
			for stmt < len(f.Blocks[block].Stmts) && (v.setsFlag(f.Blocks[block].Stmts[stmt]) || at.stmt < 0 && makesOne(f.Blocks[block].Stmts[stmt], needed[local])) {
				stmt++
			}
			if stmt < len(f.Blocks[block].Stmts) || f.Blocks[block].Term.Kind != TermGoto {
				break
			}
			block, stmt = int(f.Blocks[block].Term.Then), 0
		}
		found := false
		for _, c := range carriers {
			if c.owner != local {
				continue
			}
			if c.block != block || c.stmt != stmt {
				v.fail("a carrier of the owner is made at b" + strconv.Itoa(c.block) + " statement " + strconv.Itoa(c.stmt) + ", and not where the owner gets its value")
				continue
			}
			found = true
			for _, source := range needed[local] {
				held := false
				for _, other := range c.sources {
					held = held || other == source
				}
				if !held {
					v.fail("the carrier of the owner does not hold _" + strconv.Itoa(int(source)) + ", which the owner borrows from")
				}
			}
		}
		if !found {
			v.fail("no carrier follows where the owner of a function value that borrows gets its value")
		}
	}
	for _, c := range carriers {
		if int(c.owner) < len(f.Locals) && len(origins[c.owner]) == 0 {
			v.where = "b" + strconv.Itoa(c.block) + " statement " + strconv.Itoa(c.stmt)
			v.fail("a carrier is made of an owner that is given no value")
		}
	}
}

// lentAgain returns the place that argument k of a call lent it, or the part of that which the clause
// of the callee names, for a call whose result is a function value of a type that promises to change
// nothing: such a value only reads what it borrows, so the place may be lent to it for reading, by a
// borrow that is made when the call has come back. It is the same place then, since no call gives
// a borrow of its caller another place; one behind an index is left out.
func (v *verifier) lentAgain(t Term, k int, y Yield) (Place, bool) {
	T, f := v.p.Types, v.f
	if r := PlaceType(v.p, f, t.Dests[0]); T.Under(r) != types.KindFunc || T.IsMutating(r) {
		return Place{}, false
	}
	place := y.Named()
	if len(y.Path) == 0 {
		// A temporary stands for the argument, and was given its place once.
		at, found := t.Args[k].Value.Place, 0
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != StmtBorrow && s.Kind != StmtAssign || s.Dest.Global || s.Dest.Root != at.Root || len(s.Dest.Proj) > 0 {
					continue
				}
				place = s.Base
				if found++; s.Kind != StmtBorrow {
					return Place{}, false
				}
			}
		}
		if at.Global || len(at.Proj) > 0 || found != 1 {
			return Place{}, false
		}
	}
	for _, step := range place.Proj {
		if step.Kind == ProjIndex {
			return Place{}, false
		}
	}
	return place, !place.Global
}

// makesOne reports whether a statement makes one of the temporaries that a function value
// borrows from: the part of an argument that was lent for writing.
func makesOne(s Stmt, sources []int32) bool {
	if s.Kind != StmtBorrow || s.Dest.Global || len(s.Dest.Proj) > 0 {
		return false
	}
	for _, source := range sources {
		if s.Dest.Root == source {
			return true
		}
	}
	return false
}

// standsBehind reports whether a local that owns nothing may stand for something that a view
// leads to: for what the view borrows as a whole, which is no place, for what a field of it
// borrows, or for a part of that. Which place this is depends on what the view was given.
func (v *verifier) standsBehind(local int32, seen map[int32]bool) bool {
	f := v.f
	if int(local) < 0 || int(local) >= len(f.Locals) || seen[local] {
		return false
	}
	seen[local] = true
	if l := f.Locals[local]; !l.Ref && !l.Dependent {
		return false
	}
	behind := func(place Place) bool {
		if place.Global {
			return false
		}
		for _, step := range place.Proj {
			if step.Kind == ProjLent {
				return true
			}
		}
		return v.standsBehind(place.Root, seen)
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Dest.Global || s.Dest.Root != local || len(s.Dest.Proj) > 0 {
				continue
			}
			switch {
			case s.Kind == StmtBorrow, s.Kind == StmtHeld, s.Kind == StmtAssign && (s.Rv == RvWindow || s.Rv == RvMapEntry || s.Rv == RvMapKey || s.Rv == RvMapValue):
				if behind(s.Base) {
					return true
				}
			case s.Kind == StmtAssign && s.Rv == RvUse && s.A.Reads():
				if behind(s.A.Place) {
					return true
				}
			}
		}
		for _, d := range block.Term.Dests {
			if block.Term.Kind == TermFind && !d.Global && d.Root == local && behind(block.Term.A.Place) {
				return true
			}
		}
	}
	return false
}

// needs works out what a marked local borrows from: the temporaries that the
// statement which gives it its value names, and what the local that it is moved out
// of borrows from.
func (v *verifier) needs(local int32, origins map[int32][]origin, needed map[int32][]int32, done map[int32]bool, depth int) {
	if done[local] {
		return
	}
	done[local] = true
	out := []int32{}
	for _, at := range origins[local] {
		out = append(out, at.sources...)
		if at.from >= 0 {
			if depth >= 64 {
				v.where = "_" + strconv.Itoa(int(local))
				v.fail("a function value that borrows is moved through more locals than the verifier follows")
				continue
			}
			v.needs(at.from, origins, needed, done, depth+1)
			out = append(out, needed[at.from]...)
		}
	}
	needed[local] = out
}

// keptToReturn reports whether a result that got a value which borrows is lent with
// every source of it wherever the function returns after that: on each way from the
// origin to a return, a carrier of the result that holds the sources is made, and no
// deferred call runs after it. The source can then not be changed between the
// statement that made the value and the return, nor by a deferred call: the ownership
// checker finds the place lent there.
//
// Only the ways on which nothing panics are followed. A function that stops a panic
// returns from its unwinding too, and what ran before that is what runs on the ways
// followed here: the statements of the function, and its deferred calls.
func (v *verifier) keptToReturn(result int32, at origin, sources []int32, origins []origin, carriers []carrierAt) bool {
	f := v.f
	type point struct {
		block   int
		stmt    int
		covered bool
	}
	isOrigin := func(block int, stmt int) bool {
		for _, o := range origins {
			if o.block == block && o.stmt == stmt {
				return true
			}
		}
		return false
	}
	covers := func(block int, stmt int) bool {
		for _, c := range carriers {
			if c.owner != result || c.block != block || c.stmt != stmt {
				continue
			}
			all := true
			for _, source := range sources {
				held := false
				for _, other := range c.sources {
					held = held || other == source
				}
				all = all && held
			}
			if all {
				return true
			}
		}
		return false
	}
	work := []point{}
	if at.stmt >= 0 {
		work = append(work, point{block: at.block, stmt: at.stmt + 1})
	} else {
		for _, next := range f.Blocks[at.block].Term.successors() {
			work = append(work, point{block: int(next)})
		}
	}
	seen := map[int]bool{}
	for next := 0; next < len(work); next++ {
		p := work[next]
		if p.block < 0 || p.block >= len(f.Blocks) {
			return false
		}
		if p.stmt == 0 {
			key := p.block * 2
			if p.covered {
				key++
			}
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		block := f.Blocks[p.block]
		covered, ended := p.covered, false
		for j := p.stmt; j < len(block.Stmts); j++ {
			if isOrigin(p.block, j) {
				ended = true // the result gets another value, which has its own ways
				break
			}
			if covers(p.block, j) {
				covered = true
			}
			if s := block.Stmts[j]; s.Kind == StmtAssign && s.Rv == RvRunDefers {
				covered = false
			}
		}
		if ended || isOrigin(p.block, -1) {
			continue
		}
		if block.Term.Kind == TermReturn {
			if !covered {
				return false
			}
			continue
		}
		for _, next := range block.Term.successors() {
			work = append(work, point{block: int(next), covered: covered})
		}
	}
	return true
}

// capturedCarried reports whether the function index takes its argument k as a capture
// of a function literal, where the variable is, and marks it as a function value that
// borrows: the rules on such a parameter hold in the literal as they do here.
func (v *verifier) capturedCarried(index int32, k int, pass PassKind) bool {
	if int(index) < 0 || int(index) >= len(v.p.Funcs) || (pass != PassRef && pass != PassInout) {
		return false
	}
	callee := v.p.Funcs[index]
	return k < len(callee.Params) && callee.Captured(callee.Params[k]) && callee.Locals[callee.Params[k]].Carried
}

// handedToLiteral reports whether the function index, which a deferred call runs, does
// nothing with its parameter k but hand it to function literals that captured it, as
// capturedCarried says: to one that it calls, or to one that it makes and lends to the call.
func (v *verifier) handedToLiteral(index int32, k int) bool {
	if int(index) < 0 || int(index) >= len(v.p.Funcs) || k >= len(v.p.Funcs[index].Params) {
		return false
	}
	held := v.p.Funcs[index]
	local := held.Params[k]
	handed := 0
	count := func(literal int32, args []Arg) {
		for i, arg := range args {
			if arg.Value.Kind == OperandCopy && !arg.Value.Place.Global && arg.Value.Place.Root == local && len(arg.Value.Place.Proj) == 0 && v.capturedCarried(literal, i, arg.Pass) {
				handed++
			}
		}
	}
	for _, block := range held.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvClosure && !s.Flag {
				count(s.Func, s.Passed())
			}
		}
		if t := block.Term; t.Kind == TermCall {
			count(t.Func, t.Args)
		}
	}
	return handed > 0 && handed == timesNamed(held, local)
}

// onlyMade reports whether a place is a whole temporary that owns nothing and that the
// function names once: where it is given what it holds, and nowhere after. What the
// function lists in Handed is not counted: a local read from there is named by a
// statement too.
func (v *verifier) onlyMade(p Place) bool {
	f := v.f
	if p.Global || len(p.Proj) != 0 || int(p.Root) < 0 || int(p.Root) >= len(f.Locals) {
		return false
	}
	if l := f.Locals[p.Root]; l.Kind != LocalTemp || !l.Dependent || l.Carried {
		return false
	}
	return timesNamed(f, p.Root) == 1
}

// timesNamed returns how many times the statements and the terminators of a function name a
// local.
func timesNamed(f Func, local int32) int {
	times := 0
	place := func(q Place) {
		if !q.Global && q.Root == local {
			times++
		}
		for _, step := range q.Proj {
			if step.Kind == ProjIndex && step.Local == local {
				times++
			}
		}
	}
	operand := func(o Operand) {
		if o.Reads() {
			place(o.Place)
		}
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			// A place that a statement does not use names no local, though its root is 0.
			if s.Kind == StmtAssign || s.Kind == StmtBorrow || s.Kind == StmtSwap || s.Kind == StmtHeld {
				place(s.Dest)
			}
			if s.usesBase() || s.Kind == StmtHeld {
				place(s.Base)
			}
			operand(s.A)
			operand(s.B)
			for _, o := range s.Args {
				operand(o)
			}
			for _, other := range s.Locals {
				place(LocalPlace(other))
			}
		}
		operand(block.Term.A)
		operand(block.Term.X)
		operand(block.Term.Y)
		for _, arg := range block.Term.Args {
			operand(arg.Value)
		}
		for _, d := range block.Term.Dests {
			place(d)
		}
	}
	return times
}

// setsFlag reports whether a statement sets a drop flag, which drop elaboration puts
// where a place is given a value.
func (v *verifier) setsFlag(s Stmt) bool {
	if s.Kind != StmtAssign || s.Rv != RvUse || s.Dest.Global || len(s.Dest.Proj) != 0 || s.A.Kind != OperandConst {
		return false
	}
	for _, flag := range v.f.Flags {
		if flag.Local == s.Dest.Root {
			return true
		}
	}
	return false
}

// ownWindow reports whether a local that stands for a place holds the address of a window
// that the function has for itself, and not of a place that the caller has: the elements of
// such a window are the caller's, and its start and its length are the function's.
func (v *verifier) ownWindow(local int32, depth int) bool {
	f := v.f
	if depth > 16 || int(local) < 0 || int(local) >= len(f.Locals) || !f.Locals[local].Ref {
		return false
	}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtBorrow || s.Dest.Global || s.Dest.Root != local || s.Base.Global || len(s.Base.Proj) != 0 || int(s.Base.Root) >= len(f.Locals) {
				continue
			}
			base := f.Locals[s.Base.Root]
			if base.Ref && v.ownWindow(s.Base.Root, depth+1) || !base.Ref && base.Dependent && v.p.Types.Under(base.Type) == types.KindSlice {
				return true
			}
		}
	}
	return false
}

// standsForValue reports whether a local stands for a place of a parameter that is a value of
// the function's own, among those that a clause names.
func (v *verifier) standsForValue(local int32, named []int32) bool {
	for _, param := range named {
		if p := v.f.Locals[param]; !p.Ref && !p.Dependent && v.standsFor(local, []int32{param}, map[int32]bool{}) {
			return true
		}
	}
	return false
}

// standsFor reports whether a local that owns nothing holds a place of one of the parameters
// named, or the bits of one: it is that parameter, or it is given what it holds from places
// that are rooted at locals which do, every time that it is given something. What another
// function lends is a part of the place that the call was lent. A local that is made of
// itself, as one that walks down a tree is, goes on from what it held.
func (v *verifier) standsFor(local int32, named []int32, seen map[int32]bool) bool {
	f := v.f
	if seen[local] {
		return true
	}
	for _, param := range named {
		if local == param {
			return true
		}
	}
	if int(local) < 0 || int(local) >= len(f.Locals) {
		return false
	}
	seen[local] = true
	l := f.Locals[local]
	holds := v.p.Types.HoldsBorrow(l.Type)
	if l.Kind == LocalParam || !(l.Ref || l.Dependent || holds) {
		return false
	}
	// A value that is seen as an interface type is a value of its own, and so is what is
	// reached in it.
	from := func(place Place) bool {
		return !place.Global && (ViewIn(v.p, f, place) < 0 || LeavesView(v.p, f, place)) && v.standsFor(place.Root, named, seen)
	}
	count := 0
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != StmtAssign && s.Kind != StmtBorrow && s.Kind != StmtHeld || s.Dest.Global || s.Dest.Root != local {
				continue
			}
			count++
			switch {
			case s.Kind == StmtBorrow, s.Kind == StmtHeld, s.Rv == RvWindow, s.Rv == RvMapEntry, s.Rv == RvMapKey, s.Rv == RvMapValue:
				if !from(s.Base) {
					return false
				}
			case s.Rv == RvUse && s.A.Kind == OperandCopy:
				if !from(s.A.Place) {
					return false
				}
			default:
				return false
			}
		}
		for _, d := range block.Term.Dests {
			switch {
			case d.Global || d.Root != local:
			case block.Term.Kind == TermFind:
				// The entry that was found is a part of the map.
				count++
				if !from(block.Term.A.Place) {
					return false
				}
			case !holds:
				// What a call lends is said by the statement after it (StmtHeld).
				return false
			}
		}
	}
	return count > 0
}
