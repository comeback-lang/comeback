package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/types"
)

// This file holds a program to the rules of channels: a value goes in and out of a channel as
// one of the type the channel carries, a handle that only sends never receives, and nobody
// passes over what a send or a `close` says of a closed channel.

// carrying returns the type of the values of the channel that an operand reads, and fails where
// the operand is no channel, or one whose type does not let a program do this.
func (v *verifier) carrying(o Operand, never types.ChanDir, what string) types.Type {
	T := v.p.Types
	t := v.operand(o)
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
			if s.Kind != StmtAssign || s.Rv != RvSend && s.Rv != RvClose {
				continue
			}
			wanted := PanicSend
			if s.Rv == RvClose {
				wanted = PanicClose
			}
			last := true
			for _, mark := range block.Stmts[j+1:] {
				last = last && mark.Kind == StmtAssign && mark.Rv == RvUse && mark.A.Kind == OperandConst && !mark.Dest.Global && mark.Dest.Root != asked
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
