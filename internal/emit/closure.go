package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file emits function values and deferred calls.
//
// A function value is two words: the code and an environment. The code is an entry
// the emitter writes for the function: it takes the environment first, then what the
// type of the function says, finds in the environment what the function captured,
// and calls the function itself with those places first.
//
// The environment of a function value that borrows lives in the frame of the function
// that made it, and holds the addresses of the captured places. The environment of
// one that owns what it captured is allocated: its first word is the function that
// frees it, and the captured values follow. A function that captures nothing has no
// environment, and the word is null.

// funcType is the LLVM type of a function value: the entry, and the environment.
const funcType = "{ ptr, ptr }"

// envType returns the type of the environment of a function value that owns what it
// captured.
func (e *emitter) envType(f mir.Func) string {
	fields := []string{"ptr"}
	for i := 0; i < int(f.Captures); i++ {
		if e.byAddress(f.Locals[f.Params[i]]) {
			fields = append(fields, "ptr")
			continue
		}
		fields = append(fields, e.ty(f.Locals[f.Params[i]].Type))
	}
	return "{ " + strings.Join(fields, ", ") + " }"
}

// byAddress reports whether the environment of a function value that owns it holds
// the address of a place for a capture, and not a value.
//
// A capture that the function value borrows (mir.Local.Borrow) is held as the function
// around the literal holds the parameter it is a place of. That function has the
// address of the caller's place where the parameter is lent for writing, and where
// its type holds a cell, which is never copied: the environment holds that address,
// and the place outlives the function value since the caller keeps it lent. Every
// other parameter the function has by its bits, in a slot of its own frame, which is
// gone when it returns: the environment holds a copy of the bits, and frees nothing
// through them. An address of a frame that ends is never stored.
func (e *emitter) byAddress(l mir.Local) bool {
	return l.Borrow == mir.BorrowWrite || l.Borrow == mir.BorrowRead && e.p.Types.HoldsCell(l.Type)
}

// sizeOf returns the size of an LLVM type in bytes, as a constant LLVM computes.
func sizeOf(ty string) string {
	return "ptrtoint (ptr getelementptr (" + ty + ", ptr null, i32 1) to i64)"
}

// entry returns the name of the entry of a function for function values that own what
// they captured, or that borrow it. It is written when first asked for.
func (e *emitter) entry(index int32, owning bool) string {
	f := e.p.Funcs[index]
	key := f.Name + " lent"
	name := f.Name + "$lent"
	if owning || f.Captures == 0 {
		key, name = f.Name+" owned", f.Name+"$owned"
	}
	if known, ok := e.entries[key]; ok {
		return known
	}
	name = global(name)
	e.entries[key] = name
	state := e.aside()
	params := []string{"ptr %env"}
	args := []string{}
	env, sig := e.envType(f), e.signature(f)
	for k, local := range f.Params {
		l := f.Locals[local]
		if f.Recovers && k == len(f.Params)-1 {
			args = append(args, "ptr null") // a function value has no panic to recover
			continue
		}
		if k < int(f.Captures) {
			if owning && e.byAddress(l) {
				// The environment holds the address of the place.
				slot := e.def("getelementptr inbounds " + env + ", ptr %env, i32 0, i32 " + strconv.Itoa(k+1))
				args = append(args, "ptr "+e.def("load ptr, ptr "+slot))
			} else if owning {
				args = append(args, "ptr "+e.def("getelementptr inbounds "+env+", ptr %env, i32 0, i32 "+strconv.Itoa(k+1)))
			} else {
				slot := e.def("getelementptr inbounds ptr, ptr %env, i64 " + strconv.Itoa(k))
				args = append(args, "ptr "+e.def("load ptr, ptr "+slot))
			}
			continue
		}
		p := sig.params[k].ty + " %a" + strconv.Itoa(k)
		params = append(params, p)
		args = append(args, p)
	}
	places, dests := sig.resultsAt()
	params = append(params, places...)
	// The entry owns nothing: a panic passes it.
	c := e.calls(sig, e.symbol(index), args, dests)
	e.line(c.into + "call " + c.text)
	e.handsOn(c)
	lines := []string{}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	e.made = append(e.made, e.define(definition{comment: "; calls " + f.Name + " through a function value", name: name, params: params, back: sig.back, lines: lines, needs: needs(f.Name), span: f.Span, says: e.announced()}))
	e.back(state)
	return name
}

// envFree returns the name of the function that frees the environment of a function
// value of type t that owns what it captured: the captured values, and the allocation.
func (e *emitter) envFree(index int32, t types.Type) string {
	f := e.p.Funcs[index]
	key := f.Name + " free"
	if known, ok := e.entries[key]; ok {
		return e.again(known, t)
	}
	name := global(f.Name + "$free")
	e.entries[key] = name
	says := e.freesFunc(name, t)
	state := e.aside()
	e.m.Declare("void @free(ptr)")
	env := e.envType(f)
	for i := 0; i < int(f.Captures); i++ {
		t := f.Locals[f.Params[i]].Type
		if f.Locals[f.Params[i]].Borrow != mir.BorrowNone {
			// Borrowed, not owned: nothing of it is freed, and nothing of it is read.
			continue
		}
		if e.p.Types.NeedsDrop(t) {
			e.dropAt(e.def("getelementptr inbounds "+env+", ptr %p, i32 0, i32 "+strconv.Itoa(i+1)), t)
		}
	}
	e.line("call void @free(ptr %p)")
	e.finish(state, definition{comment: "; frees what a function value of " + f.Name + " captured", name: name, needs: "freeing a function value needs", says: says})
	return name
}

// closure emits an RvClosure.
func (e *emitter) closure(s mir.Stmt) {
	f := e.p.Funcs[s.Func]
	at, t := e.address(s.Dest)
	if f, t := e.p.Funcs[s.Func], e.p.Types.Underlying(mir.PlaceType(e.p, e.f, s.Dest)); !e.standsFor(f, int(f.Captures), t) {
		broken("the function value of " + f.Name + " is called in another way than a value of its type")
	}
	code := e.entry(s.Func, s.Flag)
	env := "null"
	switch {
	case len(s.Args) == 0:
	case s.Flag:
		ty := e.envType(f)
		env = e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + sizeOf(ty) + ")")
		e.line("store ptr " + e.envFree(s.Func, t) + ", ptr " + env)
		for i, arg := range s.Args {
			field := e.def("getelementptr inbounds " + ty + ", ptr " + env + ", i32 0, i32 " + strconv.Itoa(i+1))
			if held := f.Locals[f.Params[i]]; held.Borrow != mir.BorrowNone {
				// A place that the function value borrows: its address, or a copy of
				// its bits that owns nothing (see byAddress).
				if e.byAddress(held) {
					place, _ := e.address(arg.Place)
					e.line("store ptr " + place + ", ptr " + field)
				} else {
					e.put(field, arg)
				}
				continue
			}
			e.put(field, arg)
			e.kept(arg, field)
		}
	default:
		env = e.slot("[" + strconv.Itoa(len(s.Args)) + " x ptr]")
		e.takes(int64(len(s.Args)) * e.layout.Pointer)
		for i, arg := range s.Args {
			place, _ := e.address(arg.Place)
			if e.f.Later != 0 && !e.f.Loop && !arg.Place.Global && arg.Place.Root == e.f.Later-1 {
				place = e.deferList() // the body puts its deferred calls there
			}
			e.line("store ptr " + place + ", ptr " + e.def("getelementptr inbounds ptr, ptr "+env+", i64 "+strconv.Itoa(i)))
		}
	}
	e.line("store " + funcType + " " + e.pack(funcType, []string{"ptr " + code, "ptr " + env}) + ", ptr " + at)
}

// dropFunc frees what the function value at an address owns: its environment, by the
// function the environment names first.
func (e *emitter) dropFunc(at string, t types.Type) {
	env := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+funcType+", ptr "+at+", i32 0, i32 1"))
	owned, done := e.label("env"), e.label("freed")
	e.line("br i1 " + e.def("icmp eq ptr "+env+", null") + ", label %" + done + ", label %" + owned)
	e.mark(owned)
	e.freeing(t, "", "void "+e.def("load ptr, ptr "+env)+"(ptr "+env+")")
	e.line("br label %" + done)
	e.mark(done)
}

// callValue emits a TermCallValue up to the jump that follows it.
func (e *emitter) callValue(t mir.Term) {
	v, sig := e.value(t.A), e.signatureOf(e.p.Types.Underlying(t.A.Type))
	args := []string{"ptr " + e.part(funcType, v, 1)}
	args = append(args, e.arguments(t, 0, sig)...)
	dests := e.destinations(t)
	c := e.calls(sig, e.part(funcType, v, 0), args, dests)
	e.leaving(true, c.into, c.text, t.Span, t.Unwind)
	e.lands(c)
}

// ---- Deferred calls

// A deferred call is a record: the record before it, the function that runs it, and
// what the call was given. The records of a function are a list, the last made first.
// A `defer` statement outside a loop runs at most once in a call of the function, so
// its record lives in the frame; one inside a loop allocates. The function that runs a
// record reads the arguments out of it, makes the call, and frees a record that was
// allocated.

// reached reports whether argument i of a deferred call is kept in the record by its
// address: a place the call may write or reads where it is, and a value that is lent
// and holds a cell, which is never copied while it is lent. The call then sees what
// was written through the cell between the `defer` statement and the return.
func (e *emitter) reached(s mir.Stmt, i int) bool {
	if s.Passes[i] == mir.PassInout || s.Passes[i] == mir.PassRef {
		return true
	}
	if s.Passes[i] != mir.PassLend || !e.p.Types.HoldsCell(s.Args[i].Type) {
		return false
	}
	if s.Args[i].Kind != mir.OperandCopy {
		broken("a deferred call that is lent a value with a cell which lives in no place")
	}
	return true
}

// deferList returns the address of the head of the list of deferred calls of the
// function being emitted.
func (e *emitter) deferList() string {
	if e.defers == "" {
		e.defers = "%defers"
		e.head = append(e.head, "  %defers = alloca ptr", "  store ptr null, ptr %defers")
		e.takes(e.layout.Pointer)
	}
	return e.defers
}

// A record is what the function being emitted keeps of a deferred call that it puts off at most
// once: where what the call is given lies, and where it stands whether it was put off.
type record struct {
	at  string // the address of the record, whose type is ty
	ty  string
	set string // the address of an i8 that is 1 while the call waits
	run string // the function that runs the record
}

// recordOf returns the record of the deferred call that a local stands for.
func (e *emitter) recordOf(holder int32) record {
	if r, ok := e.records[holder]; ok {
		return r
	}
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind != mir.StmtAssign || s.Rv != mir.RvDefer || s.Dest.Root != holder {
				continue
			}
			ty := e.recordType(s)
			r := record{at: e.slot(ty), ty: ty, set: e.slot("i8"), run: e.runOf(s.Func)}
			e.head = append(e.head, "  store i8 0, ptr "+r.set)
			e.takes(e.recordSize(s) + 1)
			e.records[holder] = r
			return r
		}
	}
	broken("a deferred call that no statement puts off")
	return record{}
}

// runOf returns the name of the function that runs a record of a deferred call.
func (e *emitter) runOf(function int32) string {
	return global(e.p.Funcs[function].Name + "$run")
}

// recordSize returns the bytes that the record of an RvDefer takes in the frame.
func (e *emitter) recordSize(s mir.Stmt) int64 {
	size := int64(2 * e.layout.Pointer)
	for i, arg := range s.Args {
		if e.reached(s, i) {
			size += e.layout.Pointer
		} else {
			size += e.p.Types.Size(arg.Type, e.layout) + e.layout.Pointer
		}
	}
	return size
}

// recordType returns the type of the record of an RvDefer.
func (e *emitter) recordType(s mir.Stmt) string {
	fields := []string{"ptr", "ptr"}
	for i, arg := range s.Args {
		if e.reached(s, i) {
			fields = append(fields, "ptr")
		} else {
			fields = append(fields, e.ty(arg.Type))
		}
	}
	return "{ " + strings.Join(fields, ", ") + " }"
}

// deferCall emits an RvDefer: the record is filled, and put first in the list where the
// function has one.
func (e *emitter) deferCall(s mir.Stmt) {
	if s.Mut {
		return // the body of a loop does it
	}
	f := e.p.Funcs[s.Func]
	ty := e.recordType(s)
	rec := ""
	switch {
	case len(e.putOff) > 0:
		rec = e.recordOf(s.Dest.Root).at
	case s.Flag:
		rec = e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + sizeOf(ty) + ")")
	default:
		rec = e.slot(ty)
		e.takes(e.recordSize(s))
	}
	for i, arg := range s.Args {
		field := e.def("getelementptr inbounds " + ty + ", ptr " + rec + ", i32 0, i32 " + strconv.Itoa(i+2))
		if e.reached(s, i) {
			place, _ := e.address(arg.Place)
			e.line("store ptr " + place + ", ptr " + field)
			continue
		}
		e.put(field, arg)
		if s.Passes[i] == mir.PassCopy {
			e.kept(arg, field)
		}
	}
	// The function that runs the record.
	key := f.Name + " run"
	run, ok := e.entries[key]
	if !ok {
		run = e.runOf(s.Func)
		e.entries[key] = run
		state, sig := e.aside(), e.signature(f)
		args := []string{}
		for i := range s.Args {
			field, p := e.def("getelementptr inbounds "+ty+", ptr %p, i32 0, i32 "+strconv.Itoa(i+2)), sig.params[i]
			switch {
			case e.reached(s, i):
				args = append(args, "ptr "+e.def("load ptr, ptr "+field))
			case p.how == asValue:
				args = append(args, p.ty+" "+e.def("load "+p.ty+", ptr "+field))
			default:
				// The value lies in the record, also one that the call is only lent.
				args = append(args, "ptr "+field)
			}
		}
		if f.Recovers {
			args = append(args, "ptr %from")
		}
		call := e.calls(sig, e.symbol(s.Func), args, []string{}).text // what cb writes for a deferred call returns nothing
		if s.Flag {
			e.m.Declare("void @free(ptr)")
			if e.flight.unwinds && e.flight.panics.Leaves[s.Func] {
				// The record is freed on the way of a panic too.
				e.invoke("", call, e.site(s.Span, 0), func(panicked string) {
					e.line("call void @free(ptr %p)")
					e.resume(panicked)
				})
			} else {
				e.line("call " + call)
			}
			e.line("call void @free(ptr %p)")
		} else {
			e.line("call " + call)
		}
		d := definition{comment: "; runs a deferred call", name: run, needs: needs(f.Name)}
		if e.f.Stops || e.f.Later != 0 {
			d.comment += ", which may recover the panic that is kept at %from"
			d.params = []string{"ptr %p", "ptr %from"}
		}
		e.finish(state, d)
	}
	if len(e.putOff) > 0 {
		e.line("store i8 1, ptr " + e.recordOf(s.Dest.Root).set)
		return
	}
	list := ""
	if e.f.Loop {
		// That of the function around the loop.
		list, _ = e.address(mir.LocalPlace(e.f.Later - 1))
	} else {
		list = e.deferList()
	}
	e.line("store ptr " + e.def("load ptr, ptr "+list) + ", ptr " + rec)
	e.line("store ptr " + run + ", ptr " + e.def("getelementptr inbounds "+ty+", ptr "+rec+", i32 0, i32 1"))
	e.line("store ptr " + rec + ", ptr " + list)
}

// runDefers emits an RvRunDefers: the records of the list are run, the last made
// first, and each leaves the list before it runs: one that panics is never run again.
//
// Where the function returns, the first panic that leaves a deferred call is kept, and
// the records that are left are run as in a function that unwinds. Then the
// function leaves by the check that follows the statement. That is written once for all the
// calls, whichever of them panicked: the records say themselves which are left.
//
// Each is given the address of the place where the function keeps the panic, which a
// call that recovers it empties: the records that are left then run as at a return.
func (e *emitter) runDefers(s mir.Stmt) {
	if e.f.Loop {
		return // they wait for the function around the loop
	}
	span := s.Span
	returning := e.next.Kind == mir.TermAssert && e.next.Panic == mir.PanicDeferred
	if !returning {
		// Panics of many statements come this way, so the trace names the end of the
		// function, as it does where the function returns there.
		e.runs(func(call string, head string) { e.replacing(call, head) })
		if at, t := e.address(s.Dest); t == types.Bool {
			slot := e.slotOfPanic()
			e.line("store i8 " + e.def("zext i1 "+e.def("icmp eq ptr "+e.def("load ptr, ptr "+slot)+", null")+" to i8") + ", ptr " + at)
		}
		return
	}
	left := ""
	e.runs(func(call string, _ string) {
		if left == "" {
			left = e.label("left")
		}
		e.invoke("", call, e.site(span, 0), func(panicked string) {
			e.line("store ptr " + panicked + ", ptr " + e.slotOfPanic())
			e.line("br label %" + left)
		})
	})
	if left == "" {
		return
	}
	e.behind(func() {
		e.mark(left)
		e.runs(func(call string, head string) { e.replacing(call, head) })
		if e.f.Stops {
			recovered, unwinds := e.label("recovered"), e.label("unwinds")
			e.line("br i1 " + e.def("icmp eq ptr "+e.def("load ptr, ptr "+e.slotOfPanic())+", null") + ", label %" + recovered + ", label %" + unwinds)
			e.mark(recovered)
			e.line("br label %b" + strconv.Itoa(int(e.next.Then)))
			e.mark(unwinds)
		}
		e.onward("", e.next.Unwind)
	})
}

// replacing emits the call of a record while the function unwinds. A panic that leaves
// the call takes the place of the one on its way, and what starts at head goes on with the
// next record.
//
// The call stands at the end of the function, where its record says it is made: the line
// that a debugger shows for this frame is then the one that the trace of a panic names.
func (e *emitter) replacing(call string, head string) {
	end := source.Span{Start: e.f.Span.End - 1, End: e.f.Span.End}
	here := e.lines.here
	e.at(end)
	e.invoke("", call, e.site(end, markDeferred), func(panicked string) {
		slot := e.slotOfPanic()
		e.line("call void " + e.runtime("replaced") + "(ptr " + e.def("load ptr, ptr "+slot) + ", ptr " + panicked + ")")
		e.line("store ptr " + panicked + ", ptr " + slot)
		e.line("br label %" + head)
	})
	e.lines.here = here
}

// runs emits what runs the deferred calls: one after the other where the function has each at
// most once, and else the loop that walks the list. unwinds emits the call of one, where a panic
// can come out of it.
func (e *emitter) runs(unwinds func(call string, head string)) {
	if len(e.putOff) > 0 {
		e.runsInPlace(unwinds)
		return
	}
	list := e.deferList()
	head, run, done := e.label("deferred"), e.label("run"), e.label("ran")
	e.line("br label %" + head)
	e.mark(head)
	rec := e.def("load ptr, ptr " + list)
	e.line("br i1 " + e.def("icmp eq ptr "+rec+", null") + ", label %" + done + ", label %" + run)
	e.mark(run)
	e.line("store ptr " + e.def("load ptr, ptr "+rec) + ", ptr " + list)
	code := e.def("load ptr, ptr " + e.def("getelementptr inbounds { ptr, ptr }, ptr "+rec+", i32 0, i32 1"))
	e.runsOne(code, rec, head, unwinds)
	e.line("br label %" + head)
	e.mark(done)
}

// runsInPlace runs the deferred calls that wait, the last that was put off first. Each stops
// waiting before it runs, so one that panics is never run again, also where the calls are gone
// through once more, from head on.
func (e *emitter) runsInPlace(unwinds func(call string, head string)) {
	head := e.label("deferred")
	e.line("br label %" + head)
	e.mark(head)
	for i := len(e.putOff) - 1; i >= 0; i-- {
		r := e.recordOf(e.putOff[i])
		run, next := e.label("run"), e.label("ran")
		e.line("br i1 " + e.def("icmp eq i8 "+e.def("load i8, ptr "+r.set)+", 0") + ", label %" + next + ", label %" + run)
		e.mark(run)
		e.line("store i8 0, ptr " + r.set)
		e.runsOne(r.run, r.at, head, unwinds)
		e.line("br label %" + next)
		e.mark(next)
	}
}

// runsOne emits the call of the function code, which runs the record at rec.
func (e *emitter) runsOne(code string, rec string, head string, unwinds func(call string, head string)) {
	call := "void " + code + "(ptr " + rec + ")"
	if e.f.Stops {
		call = "void " + code + "(ptr " + rec + ", ptr " + e.slotOfPanic() + ")"
	} else if e.f.Later != 0 {
		call = "void " + code + "(ptr " + rec + ", ptr null)"
	}
	if names := e.runners(); len(names) > 0 && len(e.putOff) == 0 {
		e.body = append(e.body, callsOneOf+strings.Join(names, ", "))
	}
	if !e.flight.unwinds || e.sealed || !e.deferringPanics() {
		e.line("call " + call)
	} else {
		unwinds(call, head)
	}
}

// runners returns the functions that run the records of the function being emitted, which are
// all that its list can hold.
func (e *emitter) runners() []string {
	names, seen := []string{}, map[int32]bool{}
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && !seen[s.Func] {
				seen[s.Func] = true
				names = append(names, e.runOf(s.Func))
			}
		}
	}
	return names
}

// deferringPanics reports whether a panic, or the search for the frame that stops one, can
// pass a deferred call of the function being emitted.
func (e *emitter) deferringPanics() bool {
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == mir.StmtAssign && s.Rv == mir.RvDefer && e.flight.panics.Crosses[s.Func] {
				return true
			}
		}
	}
	return false
}
