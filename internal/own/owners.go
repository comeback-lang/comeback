package own

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file names shared values in the messages of the checker: a value that is given away
// twice wants a second owner, and what is reached through a shared value is held by a copy of
// the owner, which costs a count.

// moreOwners says how a value that was moved, and is now moved again, gets a second owner. It
// returns "" for a value that is mostly wanted twice as two values: those are cloned.
func (c *checker) moreOwners(pr problem, move site, name string, t types.Type) string {
	T := c.p.Types
	if move.stmt >= 0 {
		if s := c.f.Blocks[move.block].Stmts[move.stmt]; s.Kind == mir.StmtAssign && s.Rv == mir.RvShare {
			if pr.how == howPart {
				return "`shared(" + name + ")` took the value over, and nothing changes what is shared: change `" + name + "` before it is shared"
			}
			return "`shared(" + name + ")` took the value over and gave its first owner: keep that owner in a variable, and use the variable here, since each copy of it is one more owner of the same value"
		}
	}
	if pr.how != howMove || T.HoldsBorrow(t) {
		return ""
	}
	const several = "for one value that several owners read and none of them changes, "
	switch {
	case T.Kind(t) == types.KindPointer:
		if c.isParam(pr.place) {
			return several + "declare `" + name + "` as a `shared " + T.String(T.Elem(t)) + "`, which the caller makes with `shared(...)`: each copy of it is one more owner"
		}
		return several + "make it with `shared(...)` in place of `new(...)`: `" + name + "` is then a `shared " + T.String(T.Elem(t)) + "`, and each copy of it is one more owner"
	case T.IsDynamic(t):
		methods := ", whose methods are called as before"
		if T.NumIMethods(t) == 0 {
			methods = ""
		}
		return several + "share it: `shared(" + name + ")` is a `shared " + T.String(t) + "`" + methods + ", and each copy of it is one more owner"
	case T.Under(t) == types.KindFunc && !T.IsMutating(t):
		of := T.String(t)
		if T.Kind(t) == types.KindFunc {
			of = "(" + of + ")"
		}
		owner := c.another("own")
		return several + "share it: `" + owner + " := shared(" + name + ")` is a `shared " + of + "`, called as `(*" + owner + ")(...)`, and each copy of it is one more owner"
	}
	return ""
}

// What a value is to a goroutine that a `go` statement starts.
type startedAs int

const (
	startedNot      startedAs = iota
	startedLiteral            // the function literal that the goroutine runs uses it
	startedHeld               // a function literal that the goroutine is given uses it
	startedArgument           // it is an argument that the function only reads
	startedReceiver           // a method that only reads it is called on it
	startedFunction           // it is the function that is called
	startedOwned              // the call writes to it, or takes it over
)

// startedWith returns what a value that is moved is to a goroutine, if it is given to one.
// changes says that the goroutine does not only read it.
func (c *checker) startedWith(move site, gone mir.Place) (as startedAs, changes bool) {
	if move.stmt < 0 {
		return startedNot, false
	}
	of := func(fn mir.Func, place int) startedAs {
		switch {
		case !fn.Started:
			return startedNot
		case !fn.Made:
			return startedLiteral
		}
		return c.partOfStarted(fn, place, move)
	}
	block := c.f.Blocks[move.block]
	s := block.Stmts[move.stmt]
	if s.Kind != mir.StmtAssign {
		return startedNot, false
	}
	if s.Rv == mir.RvClosure && s.Func >= 0 && int(s.Func) < len(c.p.Funcs) {
		return of(c.p.Funcs[s.Func], -1), c.changedBy(s, gone)
	}
	if s.Rv != mir.RvBuild || s.Dest.Global || !c.f.Locals[s.Dest.Root].Slot {
		return startedNot, false
	}
	// The slot goes into the function value a few statements later, in the same block.
	for _, next := range block.Stmts[move.stmt+1:] {
		if next.Kind != mir.StmtAssign || next.Rv != mir.RvClosure || next.Func < 0 || int(next.Func) >= len(c.p.Funcs) {
			continue
		}
		for i, arg := range next.Args {
			if arg.Reads() && !arg.Place.Global && arg.Place.Root == s.Dest.Root {
				// What a literal gives away is taken out of the slot.
				return of(c.p.Funcs[next.Func], i), !c.p.Funcs[next.Func].Made
			}
		}
	}
	return startedNot, false
}

// changedBy reports whether a function literal changes what it took over from a place, given the
// statement that makes its function value.
func (c *checker) changedBy(s mir.Stmt, gone mir.Place) bool {
	fn := c.p.Funcs[s.Func]
	for i, arg := range s.Args {
		if arg.Reads() && !arg.Place.Global && !gone.Global && arg.Place.Root == gone.Root && i < len(fn.Params) {
			return !fn.Locals[fn.Params[i]].ReadOnly
		}
	}
	return false
}

// amongValues reports whether a move puts a value among those a call is given for a `...` parameter
// that only reads them, and that take them over all the same: they stand in an array in the frame, and
// of no other array that has no name is a window made. A temporary may hold the value until the later
// ones are computed.
func (c *checker) amongValues(move site) bool {
	s := c.f.Blocks[move.block].Stmts[move.stmt]
	if s.Kind != mir.StmtAssign || s.Rv != mir.RvUse || s.Dest.Global || c.f.Locals[s.Dest.Root].Kind != mir.LocalTemp {
		return false
	}
	if len(s.Dest.Proj) == 0 {
		for i, b := range c.f.Blocks {
			for j, next := range b.Stmts {
				if next.Kind == mir.StmtAssign && next.Rv == mir.RvUse && next.A.Kind == mir.OperandMove && !next.A.Place.Global && next.A.Place.Root == s.Dest.Root && len(next.Dest.Proj) == 1 {
					return c.amongValues(site{block: int32(i), stmt: int32(j)})
				}
			}
		}
		return false
	}
	if len(s.Dest.Proj) != 1 || c.p.Types.Under(c.f.Locals[s.Dest.Root].Type) != types.KindArray {
		return false
	}
	for _, next := range c.f.Blocks[move.block].Stmts[move.stmt+1:] {
		if next.Kind == mir.StmtAssign && next.Rv == mir.RvWindow && !next.Base.Global && next.Base.Root == s.Dest.Root {
			return true
		}
	}
	return false
}

// waitsWith returns the `defer` statement whose call owns what a literal took over in a slot.
func (c *checker) waitsWith(slot int32) (mir.Stmt, bool) {
	for _, b := range c.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer {
				continue
			}
			for _, arg := range s.Args {
				if arg.Kind == mir.OperandMove && whole(arg) == slot {
					return s, true
				}
			}
		}
	}
	return mir.Stmt{}, false
}

// literalOf returns the function literal for which a deferred call owns what a slot holds, or -1, and
// whether the `defer` statement calls it itself. The function that cb wrote for the call makes a literal
// that the call is lent.
func (c *checker) literalOf(s mir.Stmt, slot int32) (int32, bool) {
	if s.Func < 0 || int(s.Func) >= len(c.p.Funcs) || !c.p.Funcs[s.Func].Made {
		return -1, false
	}
	fn, param := c.p.Funcs[s.Func], int32(-1)
	for i, arg := range s.Args {
		if arg.Kind == mir.OperandMove && whole(arg) == slot && i < len(fn.Params) {
			param = fn.Params[i]
		}
	}
	for _, b := range fn.Blocks {
		for _, made := range b.Stmts {
			if made.Kind != mir.StmtAssign || made.Rv != mir.RvClosure {
				continue
			}
			for _, arg := range made.Args {
				if arg.Reads() && !arg.Place.Global && arg.Place.Root == param {
					return made.Func, false
				}
			}
		}
		if b.Term.Kind == mir.TermCall {
			for _, arg := range b.Term.Args {
				if arg.Value.Reads() && !arg.Value.Place.Global && arg.Value.Place.Root == param {
					return b.Term.Func, true
				}
			}
		}
	}
	return -1, false
}

// refilled reports whether a function literal that takes over a variable at a move gives the
// variable another value in its body.
func (c *checker) refilled(move site, name string) bool {
	b := c.f.Blocks[move.block]
	slot := b.Stmts[move.stmt].Dest.Root
	is := func(args []mir.Arg) bool {
		for _, a := range args {
			if a.Value.Reads() && !a.Value.Place.Global && a.Value.Place.Root == slot {
				return true
			}
		}
		return false
	}
	literal := int32(-1)
	if b.Term.Kind == mir.TermCall && is(b.Term.Args) {
		literal = b.Term.Func
	}
	if s, ok := c.waitsWith(slot); ok {
		literal, _ = c.literalOf(s, slot)
	}
	for _, s := range b.Stmts {
		if s.Kind != mir.StmtAssign || s.Rv != mir.RvClosure {
			continue
		}
		for _, a := range s.Args {
			if a.Reads() && !a.Place.Global && a.Place.Root == slot {
				literal = s.Func
			}
		}
	}
	if literal < 0 || int(literal) >= len(c.p.Funcs) {
		return false
	}
	fn, stored := c.p.Funcs[literal], 0
	for _, block := range fn.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign && !s.Dest.Global && len(s.Dest.Proj) == 0 && fn.Locals[s.Dest.Root].Name == name {
				stored++
			}
		}
	}
	return stored > 1 // the first one takes the variable over
}

// partOfStarted returns what the function that cb made for a `go` statement does with what it
// captured at a place: it takes it into a variable, and makes the call with that.
func (c *checker) partOfStarted(fn mir.Func, place int, move site) startedAs {
	taken, held := int32(-1), int32(-1)
	for _, block := range fn.Blocks {
		for _, s := range block.Stmts {
			if s.Kind != mir.StmtAssign || s.Dest.Global {
				continue
			}
			if s.Rv == mir.RvReplace && !s.Base.Global && int(s.Base.Root) == place {
				taken = s.Dest.Root
			}
			if s.Rv == mir.RvUse && s.A.Reads() && !s.A.Place.Global && s.A.Place.Root == taken && len(s.A.Place.Proj) > 0 {
				held = s.Dest.Root
			}
		}
	}
	is := func(o mir.Operand) bool { return held >= 0 && o.Reads() && !o.Place.Global && o.Place.Root == held }
	text := c.p.File.Text
	for _, block := range fn.Blocks {
		if block.Term.Kind == mir.TermCallValue && is(block.Term.A) {
			return startedFunction
		}
		for _, arg := range block.Term.Args {
			switch {
			case !is(arg.Value):
			case arg.Pass != mir.PassLend:
				return startedOwned
			case move.span.End < len(text) && text[move.span.End] == '.':
				return startedReceiver
			default:
				return startedArgument
			}
		}
	}
	return startedOwned
}

// forGoroutine says how a value that was given to a goroutine is kept: with a copy, or by
// sharing it, where the goroutine only reads it. param is set for a parameter.
func (c *checker) forGoroutine(name string, t types.Type, as startedAs, changes bool, param bool) []string {
	T := c.p.Types
	help := []string{}
	if c.ofSync(t) == "WaitGroup" {
		return []string{"`" + name + ".Go(func() { ... })` starts a goroutine that the group waits for: write it in place of the `go` statement and of the calls of `Add` and `Done`"}
	}
	if changes {
		if T.Kind(t) == types.KindSlice && !strings.ContainsAny(name, "*[(") {
			help = append(help, "to let goroutines fill a slice, lend each its own element with the package `sync`: `sync.Each(&"+name+", func(i int, v inout "+T.String(T.Elem(t))+") { ... })`, which returns when every call has")
		} else {
			help = append(help, "to change one value from several goroutines, share it behind a lock of the package `sync`: `"+name+" := shared(sync.NewMutex(...))`, changed with `"+name+".Lock(func(v inout "+T.String(t)+") { ... })`")
		}
	}
	switch {
	case !T.Cloneable(t):
	case as == startedLiteral:
		help = append(help, "to give the goroutine a copy, make it before the goroutine is started, as in `mine := clone("+name+")`, and use the copy in the function literal")
	case as == startedHeld:
		help = append(help, "to give the goroutine a copy, make it before the function literal, as in `mine := clone("+name+")`, and use the copy in the literal")
	default:
		help = append(help, "to give the goroutine a copy, write `clone("+name+")` in the call")
	}
	if as == startedOwned || changes || T.HoldsBorrow(t) || T.HoldsMutating(t) || T.IsOnce(t) || strings.ContainsAny(name, ".*[(") {
		return help
	}
	of := T.String(t)
	if T.Kind(t) == types.KindFunc {
		of = "(" + of + ")"
	}
	from := ""
	if T.Kind(t) == types.KindPointer {
		of, from = T.String(T.Elem(t)), " in place of `new(...)`"
	}
	both := "to read one value in both"
	if T.HoldsCell(t) {
		both = "to use one value in both"
	}
	share := both + ", make it with `shared(...)`" + from + ": `" + name + "` is then a `shared " + of + "`, and the goroutine gets one more owner of the value"
	if param && from != "" {
		share = both + ", declare `" + name + "` as a `shared " + of + "`, which the caller makes with `shared(...)`: the goroutine then gets one more owner of the value"
	}
	switch as {
	case startedArgument:
		share += ", as `*" + name + "` in the call"
	case startedFunction:
		share += ", as `(*" + name + ")(...)` in the call"
	}
	help = append(help, share)
	return help
}

// oneForAll says how goroutines change one value of a copied type, of which each would otherwise
// change a copy of its own.
func (c *checker) oneForAll(name string, t types.Type) string {
	T := c.p.Types
	const each = ": each goroutine gets one more owner of it, and "
	switch {
	case T.IsInteger(t):
		return "to count in one value from every goroutine, make `" + name + "` a `shared atomic.Int64`, with `shared(atomic.Int64{})` and the package `sync/atomic`" + each + "`" + name + ".Add(...)` changes it in one step"
	case T.IsBoolean(t):
		return "to change one value from every goroutine, make `" + name + "` a `shared atomic.Bool`, with `shared(atomic.Bool{})` and the package `sync/atomic`" + each + "`" + name + ".Store(...)` changes it in one step"
	}
	of := T.String(t)
	return "to change one value from every goroutine, make `" + name + "` a `shared sync.Mutex[" + of + "]`, with `shared(sync.NewMutex(...))` and the package `sync`" + each + "`" + name + ".Lock(func(v inout " + of + ") { ... })` changes it while no other one has the lock"
}

// ofSync returns the name of the type of package `sync` that a type is, and nothing for others.
func (c *checker) ofSync(t types.Type) string {
	T := c.p.Types
	if T.Kind(t) != types.KindNamed || T.Package(t) < 0 || int(T.Package(t)) >= len(c.p.Packages) {
		return ""
	}
	p := c.p.Packages[T.Package(t)]
	if name, ok := strings.CutPrefix(T.String(t), "sync."); ok && p.Held && p.Name == "sync" {
		return name
	}
	return ""
}

// isParam reports whether a place is a parameter of the function, as a whole.
func (c *checker) isParam(place mir.Place) bool {
	for _, p := range c.f.Params {
		if !place.Global && len(place.Proj) == 0 && p == place.Root {
			return true
		}
	}
	return false
}

// ownerOf finds the shared value that a place is reached through, the first on the way to it.
// It returns the owner as the program writes it, a name for a variable that holds another owner
// of the same value, and the place as it is reached through that: `s.cfg`, `cfg` and
// `cfg.hosts`. ok is false where no shared value leads to the place, or where the program has
// no name for it.
func (c *checker) ownerOf(place mir.Place) (owner string, name string, through string, ok bool) {
	at := -1
	for i, step := range place.Proj {
		if step.Kind == mir.ProjShared {
			at = i
			break
		}
	}
	if at < 0 {
		return "", "", "", false
	}
	up := upTo(place, at)
	owner, ok = c.part(up)
	if !ok || strings.ContainsAny(owner, "*[(") || c.elementOf(up) {
		return "", "", "", false
	}
	whole, ok := c.part(place)
	name = c.another(owner)
	switch {
	case ok && strings.HasPrefix(whole, owner+"."):
		return owner, name, name + strings.TrimPrefix(whole, owner), true
	case ok && whole == "*"+owner:
		return owner, name, "*" + name, true
	}
	return "", "", "", false
}

// upTo returns the place that the first steps of a place lead to.
func upTo(place mir.Place, steps int) mir.Place {
	proj := make([]mir.Proj, steps)
	copy(proj, place.Proj)
	place.Proj = proj
	return place
}

// elementOf reports whether a place is reached through an index or another step that `part`
// leaves out of its name.
func (c *checker) elementOf(place mir.Place) bool {
	for _, step := range place.Proj {
		if step.Kind != mir.ProjField && step.Kind != mir.ProjDeref && step.Kind != mir.ProjShared {
			return true
		}
	}
	return false
}

// another returns a name for a variable that holds a copy of the owner that is written as text:
// the name of the field, where no local of the function has it.
func (c *checker) another(text string) string {
	names := []string{"own", "kept", "held"}
	if dot := strings.LastIndex(text, "."); dot >= 0 {
		names = []string{text[dot+1:], "own", "kept", "held"}
	}
	for _, name := range names {
		taken := false
		for _, l := range c.f.Locals {
			taken = taken || l.Name == name
		}
		if !taken {
			return name
		}
	}
	return names[0]
}

// sharedArgument returns, for what a call reads, the shared value that it is or is reached
// through, as the program writes it, and a name for another owner of the same value.
func (c *checker) sharedArgument(a access) (string, string) {
	if owner, name, _, ok := c.ownerOf(a.place); ok {
		return owner, name
	}
	place := a.place
	if n := len(place.Proj); n > 0 && place.Proj[n-1].Kind == mir.ProjShared {
		place = upTo(place, n-1)
	}
	if !c.p.Types.IsShared(mir.PlaceType(c.p, c.f, place)) || c.elementOf(place) {
		return "", ""
	}
	owner, ok := c.part(place)
	if !ok || strings.HasPrefix(owner, "*") {
		return "", ""
	}
	return owner, c.another(owner)
}
