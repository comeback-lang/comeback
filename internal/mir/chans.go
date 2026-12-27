package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds a program to the rules of channels: a value goes in and out of a channel as
// one of the type the channel carries, a handle that only sends never receives, and nobody
// passes over what a send or a `close` says of a closed channel. What a `select` has given away
// leaves its owner with the case that was taken, and with no other.

// carrying returns the type of the values of the channel that an operand reads, and fails where
// the operand is no channel, or one whose type does not let a program do this.
func (v *verifier) carrying(o Operand, never types.ChanDir, what string) types.Type {
	return v.carries(v.operand(o), never, what)
}

// carries is carrying for a channel of a type.
func (v *verifier) carries(t types.Type, never types.ChanDir, what string) types.Type {
	T := v.p.Types
	if t == types.Invalid {
		return types.Invalid
	}
	if v.kind(t) != types.KindChan {
		v.fail("a value of type " + v.name(t) + ", which is no channel, is " + what)
		return types.Invalid
	}
	if T.ChanDir(t) == never {
		v.fail("a channel of type " + v.name(t) + " is " + what)
	}
	return T.Elem(T.Underlying(t))
}

// maybe reports whether t is an optional of elem.
func (v *verifier) maybe(t types.Type, elem types.Type) bool {
	T := v.p.Types
	return v.kind(t) == types.KindOptional && v.same(T.Elem(T.Underlying(t)), elem)
}

// present returns the type of the channel of a case, where t is that of its operand: this may be an
// optional of it, and the case is off where that holds nothing.
func (v *verifier) present(t types.Type) types.Type {
	T := v.p.Types
	if t != types.Invalid && v.kind(t) == types.KindOptional {
		return T.Elem(T.Underlying(t))
	}
	return t
}

// channel checks an operation on a channel. dest is the type of the destination.
func (v *verifier) channel(s Stmt, dest types.Type) {
	T := v.p.Types
	// yields says that the destination is an optional of what the channel carries.
	yields := func(elem types.Type, what string) {
		if elem != types.Invalid && (v.kind(dest) != types.KindOptional || !v.same(T.Elem(T.Underlying(dest)), elem)) {
			v.fail(what + " a channel of " + v.name(elem) + " is assigned to a place of type " + v.name(dest))
		}
	}
	// aside says that the destination is a temporary of its own, which the check after the
	// statement looks at.
	aside := func(what string) {
		if s.Dest.Global || len(s.Dest.Proj) > 0 || v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Kind != LocalTemp || s.Drops {
			v.fail(what + " is not kept in a temporary of its own")
		}
	}
	switch s.Rv {
	case RvMakeChan:
		v.integer(s.A, "the room of a new channel")
		if v.kind(dest) != types.KindChan {
			v.fail("a new channel is assigned to a place of type " + v.name(dest))
		} else if T.HoldsBorrow(T.Elem(T.Underlying(dest))) {
			v.fail("a new channel of type " + v.name(dest) + ", which would carry a borrow")
		}
	case RvSend:
		elem := v.carrying(s.A, types.ChanReceives, "sent to")
		if b := v.operand(s.B); b != types.Invalid && elem != types.Invalid && !v.same(b, elem) && !v.asksMore(b, elem) {
			v.fail("a value of type " + v.name(b) + " is sent to a channel of " + v.name(elem))
		}
		yields(elem, "what was not sent to")
		aside("what a send says")
	case RvReceive:
		yields(v.carrying(s.A, types.ChanSends, "received from"), "what is received from")
	case RvSelect:
		if dest != types.Int {
			v.fail("the index of a case is assigned to a place of type " + v.name(dest))
		}
		aside("the index of a case")
		if len(s.Args)%2 != 0 {
			v.fail("a `select` with half a case")
			return
		}
		for i := 0; i < len(s.Args); i += 2 {
			if !s.Args[i].Reads() {
				v.fail("a case of a `select` waits for a channel that no place holds")
			}
			if s.Args[i+1].Kind == OperandNone {
				v.carries(v.present(v.operand(s.Args[i])), types.ChanSends, "received from")
				continue
			}
			elem := v.carries(v.present(v.operand(s.Args[i])), types.ChanReceives, "sent to")
			sent := v.operand(s.Args[i+1])
			if sent != types.Invalid && elem != types.Invalid && !v.same(sent, elem) && !v.maybe(sent, elem) {
				v.fail("a value of type " + v.name(sent) + " is sent to a channel of " + v.name(elem))
			}
			if !s.Args[i+1].Reads() {
				v.fail("a case of a `select` sends something that no place holds")
			}
		}
	case RvSent:
		// The channel is that of the RvSelect, which choices compares this with.
		sent := v.operand(s.A)
		if sent != types.Invalid && !v.same(sent, dest) && !v.maybe(dest, sent) {
			v.fail("what is left of a value of type " + v.name(sent) + " is assigned to a place of type " + v.name(dest))
		}
		aside("what a send says")
	case RvReceived:
		if v.kind(dest) != types.KindOptional {
			v.fail("what a case received is assigned to a place of type " + v.name(dest))
		}
		aside("what a case received")
	case RvClose:
		v.carrying(s.A, types.ChanReceives, "closed")
		if !T.IsBoolean(T.Underlying(dest)) {
			v.fail("whether a channel was open is assigned to a place of type " + v.name(dest))
		}
		aside("what a `close` says")
	}
}

// narrowed checks the conversion of a channel to a handle that only sends or only receives. No
// conversion gives a handle more than it had.
func (v *verifier) narrowed(from types.Type, to types.Type) {
	T := v.p.Types
	if v.kind(from) != types.KindChan || v.kind(to) != types.KindChan || !v.same(T.Elem(T.Underlying(from)), T.Elem(T.Underlying(to))) {
		v.fail("a value of type " + v.name(from) + " is converted to the type " + v.name(to))
		return
	}
	if T.ChanDir(from) != types.ChanBoth && T.ChanDir(from) != T.ChanDir(to) {
		v.fail("a channel of type " + v.name(from) + " becomes one of type " + v.name(to) + ", which may do more")
	}
}

// outcomes checks that a send and a `close` are each the last thing that a block does before the
// check of what they say, and that no such check stands anywhere else. Between the two there is at
// most a mark of drop elaboration, which notes that the value has left its variable.
func (v *verifier) outcomes() {
	for i, block := range v.f.Blocks {
		asked := int32(-1)
		if t := block.Term; t.Kind == TermAssert && (t.Panic == PanicSend || t.Panic == PanicClose) {
			asked = wholeLocal(t.X)
		}
		found := false
		for j, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvSend && s.Rv != RvSent && s.Rv != RvClose {
				continue
			}
			wanted := PanicSend
			if s.Rv == RvClose {
				wanted = PanicClose
			}
			last := true
			for _, mark := range block.Stmts[j+1:] {
				last = last && mark.marks() && mark.Dest.Root != asked
			}
			if last && asked >= 0 && s.Dest.Root == asked && block.Term.Panic == wanted {
				found = true
				continue
			}
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			v.fail("nothing looks at whether a channel was closed right after a value was sent to it, or after it was closed")
		}
		if asked >= 0 && !found {
			v.where = "b" + strconv.Itoa(i) + " terminator"
			v.fail("a check of what a send or a `close` said does not come right after it")
		}
	}
}

// marks reports whether a statement is one that drop elaboration writes to note whether a local
// holds a value: it stores a constant in a whole local.
func (s Stmt) marks() bool {
	return s.Kind == StmtAssign && s.Rv == RvUse && s.A.Kind == OperandConst && !s.Dest.Global && len(s.Dest.Proj) == 0
}

// choices checks what a `select` is made of. The one that chooses is the last statement of its
// block, which ends with the switch on the index that it yields. The channel has had the value of
// a case that sends when that is over, so the target of the case is where the value has to leave
// its owner: at once, the very one that was looked at, there and nowhere else. No other way leads
// to such a target, since nothing was sent on it.
func (v *verifier) choices() {
	ways := []int{} // how many lead to each block, counted where there is a `select`
	said := []bool{}
	for i, block := range v.f.Blocks {
		choosing := -1
		for j, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvSelect {
				continue
			}
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			if j != len(block.Stmts)-1 {
				v.fail("something is done between the choice of a `select` and what follows from it")
				return
			}
			choosing = j
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		t := block.Term
		if choosing < 0 {
			if t.Kind == TermSwitch && Alternatives(v.p.Types, t.A.Type) == 0 {
				v.fail("a switch on a number that is not the index of a case")
			}
			continue
		}
		s := block.Stmts[choosing]
		if len(s.Args) == 0 && !s.Flag {
			if t.Kind != TermUnreachable {
				v.fail("the program goes on after a `select` that waits for ever")
			}
			continue
		}
		wanted := len(s.Args) / 2
		if s.Flag {
			wanted++
		}
		if t.Kind != TermSwitch || wholeLocal(t.A) != s.Dest.Root || len(t.Targets) != wanted {
			v.fail("a `select` with " + strconv.Itoa(wanted) + " ways out does not end in a switch on them")
			return
		}
		if len(ways) == 0 {
			ways, said = make([]int, len(v.f.Blocks)), make([]bool, len(v.f.Blocks))
			for _, from := range v.f.Blocks {
				for _, to := range from.Term.successors() {
					ways[to]++
				}
				if from.Term.Unwind != 0 {
					ways[from.Term.Unwind]++
				}
			}
		}
		for k := 0; k < len(s.Args)/2; k++ {
			to := t.Targets[k]
			v.where = "b" + strconv.Itoa(int(to))
			if to == 0 || ways[to] != 1 {
				v.fail("what a case of a `select` does is reached in another way as well")
				return
			}
			said[to] = v.said(v.f.Blocks[to], int32(k), s.Args[2*k], s.Args[2*k+1])
			if !said[to] {
				return
			}
		}
	}
	for i, block := range v.f.Blocks {
		for j, s := range block.Stmts {
			if s.Kind != StmtAssign || s.Rv != RvSent && s.Rv != RvReceived {
				continue
			}
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			if len(said) == 0 || !said[i] {
				v.fail("what a case of a `select` sent or received is asked for where no such case was taken")
				return
			}
			said[i] = false // once
		}
	}
}

// said checks the beginning of the target of the case of a `select` with an index, and reports
// whether it is right. ch is the channel, and sent what the RvSelect looked at to send it, or an
// OperandNone.
func (v *verifier) said(block Block, index int32, ch Operand, sent Operand) bool {
	T := v.p.Types
	from := v.lies(sent)
	emptied := int32(-1) // the local that has what was in an optional
	nothing := int32(-1) // the one that has the none which goes there
	for _, s := range block.Stmts {
		switch {
		case s.marks():
		case s.Kind == StmtAssign && s.Rv == RvBuild && len(s.Args) == 0 && s.Alt == AltAbsent && sent.Kind != OperandNone:
			if !s.Dest.Global && len(s.Dest.Proj) == 0 {
				nothing = s.Dest.Root
			}
		case s.Kind == StmtAssign && s.Rv == RvReplace && sent.Kind != OperandNone && emptied < 0 && samePlace(s.Base, from) && !s.Dest.Global && len(s.Dest.Proj) == 0:
			if nothing < 0 || s.A.Kind == OperandConst || !samePlace(s.A.Place, LocalPlace(nothing)) {
				v.fail("a case of a `select` leaves something in the place whose value it sent")
				return false
			}
			emptied = s.Dest.Root
		case s.Kind == StmtAssign && s.Rv == RvReceived && s.Alt == index && sent.Kind == OperandNone:
			came, elem := PlaceType(v.p, v.f, s.Dest), T.Elem(T.Underlying(v.present(ch.Type)))
			if !v.maybe(came, elem) {
				v.fail("what is received from a channel of " + v.name(elem) + " is assigned to a place of type " + v.name(came))
				return false
			}
			return true
		case s.Kind == StmtAssign && s.Rv == RvSent && s.Alt == index && sent.Kind != OperandNone && s.A.Kind == OperandMove:
			elem := T.Elem(T.Underlying(v.present(ch.Type)))
			switch {
			case !v.maybe(PlaceType(v.p, v.f, s.Dest), elem):
				v.fail("what was not sent to a channel of " + v.name(elem) + " is assigned to a place of type " + v.name(PlaceType(v.p, v.f, s.Dest)))
			case !v.same(s.A.Type, sent.Type):
				v.fail("a case of a `select` gives away a value of type " + v.name(s.A.Type) + ", and one of type " + v.name(sent.Type) + " was sent")
			case emptied >= 0 && !samePlace(s.A.Place, LocalPlace(emptied)), emptied < 0 && !samePlace(s.A.Place, from):
				v.fail("a case of a `select` gives away another value than the one that was sent")
			default:
				return true
			}
			return false
		default:
			v.fail("a case of a `select` does something before it says what became of its value")
			return false
		}
	}
	v.fail("a case of a `select` does not say what became of its value")
	return false
}

// keeping holds every `select` of a function to what stays says, once the first net has looked at
// what the operands of its cases change.
func (v *verifier) keeping() {
	for i, block := range v.f.Blocks {
		if len(block.Stmts) == 0 {
			continue
		}
		s := block.Stmts[len(block.Stmts)-1]
		if s.Kind != StmtAssign || s.Rv != RvSelect {
			continue
		}
		for k := 1; k < len(s.Args); k += 2 {
			v.stays(int32(i), s.Args[k])
		}
	}
}

// stays checks that nothing between the statement which lends what a case sends and the choice, at
// the end of the block at, gives another value to anything that leads to the place: the target of
// the case finds the place again, and it has to be the one that was looked at.
func (v *verifier) stays(at int32, sent Operand) {
	from := v.lies(sent)
	if sent.Kind == OperandNone || samePlace(from, sent.Place) {
		return // the choice looks at the place itself
	}
	lent := func(s Stmt) bool {
		return s.Kind == StmtBorrow && !s.Dest.Global && s.Dest.Root == sent.Place.Root
	}
	leads := func(to Place) bool {
		if !to.Global && len(to.Proj) == 0 {
			for _, step := range from.Proj {
				if step.Kind == ProjIndex && step.Local >= 0 && step.Local == to.Root {
					return true
				}
			}
		}
		if to.Global != from.Global || to.Root != from.Root || len(to.Proj) > len(from.Proj) {
			return false
		}
		for i := range to.Proj {
			if to.Proj[i] != from.Proj[i] {
				return false
			}
		}
		return true
	}
	// before has the blocks that the choice is reached from without passing the loan again.
	before := make([]bool, len(v.f.Blocks))
	before[at] = true
	for changed := true; changed; {
		changed = false
		for i := len(v.f.Blocks) - 1; i >= 0; i-- {
			if before[i] {
				continue
			}
			for _, to := range v.f.Blocks[i].Term.successors() {
				if before[to] && !v.f.Blocks[to].has(lent) {
					before[i], changed = true, true
				}
			}
		}
	}
	for i, block := range v.f.Blocks {
		if !before[i] {
			continue
		}
		first := 0 // the statement after the loan, where this block makes it
		for j, s := range block.Stmts {
			if lent(s) {
				first = j + 1
			}
		}
		v.where = "b" + strconv.Itoa(i)
		for _, s := range block.Stmts[first:] {
			if (s.Kind == StmtAssign || s.Kind == StmtBorrow || s.Kind == StmtSwap) && leads(s.Dest) {
				v.fail("what a case of a `select` sends is found in another place before the choice")
				return
			}
		}
		if int32(i) == at {
			continue
		}
		for _, to := range block.Term.Dests {
			if leads(to) {
				v.fail("what a case of a `select` sends is found in another place before the choice")
				return
			}
		}
	}
}

// has reports whether a block has a statement of a kind.
func (b Block) has(is func(s Stmt) bool) bool {
	for _, s := range b.Stmts {
		if is(s) {
			return true
		}
	}
	return false
}

// lies returns the place that an operand of an RvSelect reads: the one that a temporary stands for,
// where the operand reads that.
func (v *verifier) lies(o Operand) Place {
	if o.Kind == OperandNone || o.Place.Global || len(o.Place.Proj) > 0 || !v.f.Locals[o.Place.Root].Dependent {
		return o.Place
	}
	found, times := o.Place, 0
	for _, block := range v.f.Blocks {
		for _, s := range block.Stmts {
			if (s.Kind == StmtAssign || s.Kind == StmtBorrow) && !s.Dest.Global && s.Dest.Root == o.Place.Root {
				times++
				if s.Kind == StmtBorrow {
					found = s.Base
				}
			}
		}
	}
	if times != 1 {
		return o.Place // which is nobody's to give away
	}
	return found
}
