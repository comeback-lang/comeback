package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Interface values: the values of an interface type that lists no members.
//
// Such a value is two words. The first is the address of a method table, made for the
// type of the value it holds seen as the interface type. The second is the value
// itself when it is no larger and no more aligned than a pointer, and the address of
// a box that holds it otherwise. The package rtir says what a method table and the
// descriptor of a type are made of.
//
// A method of the value is called through its table: the entry for a method is a
// function the compiler writes for it, whose parameters depend on the interface alone.
// It receives the address of the value and hands a copy to the method of the type, or
// the address itself where the method changes its receiver, where it lends its caller a part
// of it, or where the value holds a cell.
//
// Memory safety rests on three things here. What an interface value holds must never
// be read as a value of another type: lowering reads it only behind the test that
// found the type, the verifier of MIR checks that on every program, and the emitter
// compares the descriptor once more at every use (`concrete`). A value kept in the
// second word must fit it: the compiler decides that with the sizes it computes, and
// the program compares them with LLVM's own before it runs anything else (`rooms`).
// And an interface value must have been given a value before it is used, since its
// zero bytes are no method table: the checker lets no program read one that was not,
// and the emitter compares the table with null at every use (`table`).
//
// An interface value that is lent a place for writing holds the address of the place,
// whatever its type: a method that changes its receiver must change the place, and a
// copy in the second word would be changed in its stead. For a type whose values are
// kept in the second word such a value has a method table of its own, the twin of the
// usual one, which says that the word is an address. Nothing owns a value with a twin
// table: it is made for a dependent local and goes nowhere else. In a program that
// makes one, how a value is held is read from its table wherever the value is read,
// and kept when the value is seen as another interface type (`twins`).

const ifaceType = rtir.InterfaceType

// key returns the name two types are remembered under together.
func key(a types.Type, b types.Type) string {
	return strconv.Itoa(int(a)) + ":" + strconv.Itoa(int(b))
}

// inline reports whether a value of a type is kept in the second word of an interface
// value, and not in a box: it is no larger and no more aligned than a pointer, and it
// holds no cell and no array.
func (e *emitter) inline(t types.Type) bool {
	T := e.p.Types
	if T.Size(t, e.layout) > e.layout.Pointer || T.Align(t, e.layout) > e.layout.Pointer {
		return false
	}
	if T.HoldsCell(t) {
		// The second word is copied with the interface value, which is two words
		// that go where they are needed, also while the value is lent. A cell is
		// never copied while it is lent, so a value that holds one lives in a box,
		// or stays where it is when the interface value is only lent it.
		return false
	}
	if T.HoldsArray(t) {
		// A window has the address of an array and not that of the interface value, and goes on
		// where the interface value ends, as one does that is made for a call. Both nets of the
		// ownership rules count on it that the elements of a slice never lie in these two words.
		return false
	}
	if !e.fits[t] {
		e.fits[t] = true
		e.inlined = append(e.inlined, t)
	}
	return true
}

// typeDesc returns the name of the descriptor of a type whose values an interface
// value may hold. It is emitted when first asked for. A named type has a descriptor of
// its own: `type A int` and `type B int` are two types to a type switch.
func (e *emitter) typeDesc(t types.Type) string {
	if name, ok := e.typeDescs[t]; ok {
		return name
	}
	T := e.p.Types
	if T.LeftOut(t) {
		broken("a value of the type " + T.String(t) + " in an interface value, with a method that was left out as one that nothing calls (see mir.Reached)")
	}
	number := strconv.Itoa(len(e.typeList) + 1)
	name := "@cb.type." + number
	e.typeDescs[t] = name
	e.typeList = append(e.typeList, t)
	equal, hash, drop := "null", "null", "null"
	if T.Comparable(t) {
		equal, hash = e.equality(t), e.hashing(t)
	}
	if T.NeedsDrop(t) {
		drop = e.dropping(t)
	}
	text := T.String(t)
	align := "ptrtoint (ptr getelementptr ({ i8, " + e.ty(t) + " }, ptr null, i32 0, i32 1) to i64)"
	fields := []string{
		"i64 " + number, "i64 " + e.size(t), "i64 " + align, "ptr " + equal, "ptr " + hash, "ptr " + drop,
		"ptr " + e.m.Constant(text), "i64 " + strconv.Itoa(len(text)),
	}
	e.m.Variable("; " + text + "\n" + name + " = internal constant " + rtir.DescriptorType + " { " + strings.Join(fields, ", ") + " }")
	return name
}

// lendsForWriting reports whether a program lends a place for writing as an interface
// value somewhere.
func lendsForWriting(p mir.Program) bool {
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if s.Kind == mir.StmtAssign && (s.Rv == mir.RvInterface || s.Rv == mir.RvAs) && s.Mut {
					return true
				}
			}
		}
	}
	return false
}

// itab returns the name of the method table of a type seen as an interface type. It
// is emitted when first asked for.
func (e *emitter) itab(c types.Type, iface types.Type) string {
	return e.itabAt(c, iface, false)
}

// itabAt is itab, and with address set it returns the table for an interface value
// that holds the address of a value of the type, not the value: the twin of the usual
// table for a type whose values are kept in the second word, and the usual table for
// any other.
func (e *emitter) itabAt(c types.Type, iface types.Type, address bool) string {
	T := e.p.Types
	u := T.Underlying(iface)
	twin := address && e.inline(c)
	k := key(c, u)
	if twin {
		k += ":address"
	}
	if name, ok := e.itabs[k]; ok {
		return name
	}
	name := "@cb.itab." + strconv.Itoa(len(e.itabs))
	e.itabs[k] = name
	how := rtir.HeldBoxed
	if e.inline(c) && !twin {
		how = rtir.HeldInline
	}
	n := T.NumIMethods(u)
	entries := []string{}
	for i := 0; i < n; i++ {
		// The thunk is made for the signature of the method, and is called by one who goes
		// by the listed one. An assertion makes the table where no other pass sees the pair.
		if sel := T.MethodOf(c, T.IMethod(u, i).Name, T.IMethod(u, i).Pkg); sel.Kind == types.MethodSel && !mir.StandsOn(T, sel, T.IMethod(u, i).Sig) {
			broken("a method table for " + T.String(c) + " as " + T.String(iface) + ", whose method " + T.IMethod(u, i).Name + " has another signature than the one that is listed")
		}
		entries = append(entries, "ptr "+e.thunk(c, T.IMethod(u, i).Name, T.IMethod(u, i).Pkg, T.IMethod(u, i).Mode == types.ModeSink))
	}
	count := strconv.Itoa(n)
	methods := "[0 x ptr] zeroinitializer"
	if n > 0 {
		methods = "[" + count + " x ptr] [" + strings.Join(entries, ", ") + "]"
	}
	note := "; " + T.String(c) + " as " + T.String(iface)
	if twin {
		note += ", held by its address"
	}
	e.m.Variable(note + "\n" + name + " = internal constant { ptr, i64, [" + count + " x ptr] } { ptr " + e.typeDesc(c) + ", i64 " + strconv.Itoa(how) + ", " + methods + " }")
	return name
}

// how returns the second word of the method table at an address: how the interface
// value holds its value.
func (e *emitter) how(table string) string {
	return e.def("load i64, ptr " + e.def("getelementptr inbounds { ptr, i64, [0 x ptr] }, ptr "+table+", i32 0, i32 1"))
}

// thunk returns the name of the function that calls a method of a type for a call
// through an interface value. Its first parameter is the address of the value; the
// others are the parameters and the results of the method, passed as every function of
// the program gets them. The method gets a copy of the value, or of the embedded field
// that has the method, as it does in a direct call.
//
// For a shared value the method is one of the value that it leads to, and is lent that, or
// gets a copy of it. It only reads its receiver, whatever the interface lists.
//
// With consumes set the function is the entry of a method that the interface lists as
// `sink`, and it always consumes the value it is given the address of, whatever the
// receiver of the method of the type is. A method with a `sink` receiver takes the
// value over: its bytes go to the method, which frees what they own. Any other method
// is called as it is through any interface, and what the value owns is freed when it
// returns: the whole value, also where the method is one of an embedded field. The
// value is used up either way, and the one that made the call frees the box the value
// was kept in, and nothing else. An interface that lists the method without `sink`
// has an entry of its own for it, which frees nothing: the two are never one function.
func (e *emitter) thunk(c types.Type, method string, pkg int32, consumes bool) string {
	T := e.p.Types
	k := strconv.Itoa(int(c)) + ":" + method
	if !types.Exported(method) {
		// A name that is not exported is the name of one package.
		k += ":" + strconv.Itoa(int(pkg))
	}
	if consumes {
		k += ":sink"
	}
	if name, ok := e.thunks[k]; ok {
		return name
	}
	name := "@" + thunkPrefix + strconv.Itoa(len(e.thunks))
	e.thunks[k] = name
	sel := T.MethodOf(c, method, pkg)
	if T.IsShared(c) && sel.Method.Mode != types.ModeDefault {
		broken("a method table with the method " + method + " of a shared value, which nothing changes")
	}
	if sel.Kind != types.MethodSel || sel.Method.Func < 0 || int(sel.Method.Func) >= len(e.p.Funcs) {
		broken("a method table for " + T.String(c) + ", which has no method " + method + " that a table could hold")
	}
	callee := e.p.Funcs[sel.Method.Func]
	if callee.Unsafe || sel.Method.Unsafe {
		// A call through an interface value would reach it with no block around it.
		broken("a method table with the method " + callee.Name + ", which is an `unsafe func`")
	}
	recv := callee.Locals[callee.Params[0]]
	changes := recv.Ref
	if changes && !recv.ReadOnly && sel.Method.Mode != types.ModeInout {
		broken("a method table with the method " + callee.Name + ", which takes its receiver over")
	}
	sig := sel.Method.Sig
	// Who calls through the table goes by the signature that the interface lists: a result
	// that borrows from the value it is called on is freed by nobody, and any other by the
	// caller.
	if !mir.ClauseFits(T, callee, sig, 1) {
		broken("a method table with the method " + callee.Name + ", whose result borrows from something else than its signature says")
	}
	if !e.standsFor(callee, 1, sig) {
		broken("a method table with the method " + callee.Name + ", which is called in another way than its signature says")
	}
	state := e.aside()
	if callee.Noted && e.on.Threads {
		e.notes("null") // the call through the interface value does not say where it is
	}
	params := []string{"ptr %self"}
	args := []string{}
	at, t := "%self", c
	if T.IsShared(c) {
		// The method is one of the value that is shared, and gets that.
		at, t = e.def("load ptr, ptr %self"), T.Elem(T.Underlying(c))
	}
	for _, field := range sel.Path {
		at = e.def("getelementptr inbounds " + e.ty(t) + ", ptr " + at + ", i32 0, i32 " + strconv.Itoa(int(field)))
		t = T.Field(T.Underlying(t), int(field)).Type
	}
	// A method that gets a copy of the value owns it, and frees it: the copy takes
	// its counts. One that is lent the value gets its bytes, and frees nothing.
	owned := !callee.Locals[callee.Params[0]].Dependent
	// A method with a `sink` receiver of a move type takes the value over: the bytes
	// it gets are the value, and nothing else may free what they own afterwards.
	taken := owned && !changes && !T.IsCopy(t)
	if taken && (!consumes || len(sel.Path) > 0 || sel.Method.Mode != types.ModeSink) {
		broken("a method table with the method " + callee.Name + ", which takes over a receiver that it is only lent")
	}
	if gets := e.signature(callee).params[0].how; gets == byPlace {
		// The method works on the value where the interface value holds it: one
		// that changes its receiver, one that lends a part of it, and one that is lent
		// a large receiver, or one with a cell, since a copy of that would be a second
		// cell.
		args = append(args, "ptr "+at)
	} else if gets == byCopy {
		own := e.room(t)
		e.copy(own, at, t)
		if owned {
			e.keepAt(own, t)
		}
		args = append(args, "ptr "+own)
	} else {
		if owned {
			e.keepAt(at, t)
		}
		args = append(args, e.ty(t)+" "+e.def("load "+e.ty(t)+", ptr "+at))
	}
	listed := e.signatureOf(sig)
	for i, p := range listed.params {
		arg := p.ty + " %a" + strconv.Itoa(i)
		params = append(params, arg)
		args = append(args, arg)
	}
	if callee.Recovers {
		args = append(args, "ptr null")
	}
	places, dests := listed.resultsAt()
	params = append(params, places...)
	made := e.calls(e.signature(callee), e.symbol(sel.Method.Func), args, dests)
	if consumes && !taken && T.NeedsDrop(c) && e.flight.unwinds && e.flight.panics.Crosses[sel.Method.Func] {
		// The value is used up where the method panics too.
		e.invoke(made.into, made.text, e.site(callee.Span, 0), func(panicked string) {
			e.dropAt("%self", c)
			e.resume(panicked)
		})
	} else {
		e.line(made.into + "call " + made.text)
	}
	note := "; " + T.String(c) + "." + method + ", for a call through an interface value"
	if consumes {
		note += " that consumes the value"
		if !taken {
			// The method was lent the value, or got a copy of its own: what the
			// interface value held is still whole, and dies here.
			e.dropAt("%self", c)
		}
	}
	e.handsOn(made)
	e.close()
	lines := []string{}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	text := e.define(definition{comment: note, name: name, params: params, back: listed.back, lines: lines, needs: "a call of `" + callee.Name + "` through an interface needs", span: callee.Span, says: e.announced()})
	e.back(state)
	e.made = append(e.made, text)
	return name
}

// finder returns the name of the function that finds, for the descriptor of a type,
// the method table of that type seen as an interface type, or null when the type lacks
// a method the interface asks for. Its second argument says how the value is held, and
// the table it returns says the same. The functions are written when every type that
// an interface value can hold is known: see `finders`.
func (e *emitter) finder(iface types.Type) string {
	u := e.p.Types.Underlying(iface)
	if name, ok := e.found[u]; ok {
		return name
	}
	name := "@cb.find." + strconv.Itoa(len(e.found))
	e.found[u] = name
	e.finderList = append(e.finderList, u)
	return name
}

// finders writes the functions `finder` named. Each is a switch over the numbers of
// the types of the program that an interface value can hold. That is every type there
// is while a program is one unit of compilation.
func (e *emitter) finders() []string {
	texts := []string{}
	T := e.p.Types
	for i := 0; i < len(e.finderList); i++ {
		u := e.finderList[i]
		cases := []string{}
		blocks := []string{}
		for k := 0; k < len(e.typeList); k++ {
			c := e.typeList[k]
			if T.Implements(c, u).Kind != types.NoFlaw {
				continue
			}
			number := strconv.Itoa(k + 1)
			cases = append(cases, "i64 "+number+", label %t"+number)
			blocks = append(blocks, "t"+number+":")
			if e.twins && e.inline(c) {
				// The value may be held by its address: the twin table says so.
				blocks = append(blocks,
					"  %i"+number+" = icmp eq i64 %how, "+strconv.Itoa(rtir.HeldInline),
					"  %r"+number+" = select i1 %i"+number+", ptr "+e.itab(c, u)+", ptr "+e.itabAt(c, u, true),
					"  ret ptr %r"+number)
				continue
			}
			blocks = append(blocks, "  ret ptr "+e.itab(c, u))
		}
		lines := []string{
			"; the method table of a type seen as " + T.String(u) + ", or null",
			"define internal ptr " + e.found[u] + "(ptr %d, i64 %how)" + e.attributes() + " {",
			"entry:",
			"  %n = load i64, ptr %d",
			"  switch i64 %n, label %none [ " + strings.Join(cases, " ") + " ]",
		}
		lines = append(lines, blocks...)
		lines = append(lines, "none:", "  ret ptr null", "}")
		texts = append(texts, strings.Join(lines, "\n"))
	}
	return texts
}

// table returns the method table of the interface value at an address. A value that
// was never given one cannot be: it would be a mistake of the compiler, and leaves
// through the block of the second checks.
func (e *emitter) table(at string) string {
	t := e.def("load ptr, ptr " + at)
	e.proceed(e.def("icmp ne ptr " + t + ", null"))
	return t
}

// word returns the address of the second word of the interface value at an address.
func (e *emitter) word(at string) string {
	return e.def("getelementptr inbounds " + ifaceType + ", ptr " + at + ", i32 0, i32 1")
}

// concrete returns the address of the value of type c that the interface value at an
// address holds. This is the second check of the type: see the note above.
func (e *emitter) concrete(at string, c types.Type) string {
	desc := e.def("load ptr, ptr " + e.table(at))
	e.proceed(e.def("icmp eq ptr " + desc + ", " + e.typeDesc(c)))
	word := e.word(at)
	if e.inline(c) {
		if e.twins {
			// The value may be held by its address: the table says which.
			return e.def("call ptr " + e.rt("cb.iface.value") + "(ptr " + at + ")")
		}
		return word
	}
	return e.def("load ptr, ptr " + word)
}

// makeInterface emits an RvInterface: the destination becomes an interface value that
// holds the operand, in its second word or in a new box.
//
// An interface value that is only lent the operand owns nothing, and no box is made
// for it: where an owner would keep the address of a box, it keeps the address of the
// value itself, which stays with whoever lent it. Every routine reads it as it reads
// one with a box, and nothing ever frees it.
//
// One that is lent the operand for writing keeps the address of the place the operand
// names, of whatever type it is, and has the table that says so.
func (e *emitter) makeInterface(s mir.Stmt, owns bool) {
	at, dt := e.address(s.Dest)
	c := s.A.Type
	word := e.word(at)
	if s.Mut {
		if !s.Flag || s.A.Kind != mir.OperandCopy {
			broken("an interface value that is lent for writing what is no place")
		}
		e.line("store ptr " + e.pointer(s.A) + ", ptr " + word)
		e.line("store ptr " + e.itabAt(c, dt, true) + ", ptr " + at)
		return
	}
	switch {
	case e.inline(c):
		// The bytes of the word that the value does not fill are zero.
		e.line("store ptr null, ptr " + word)
		e.put(word, s.A)
		if owns && !s.Flag {
			e.kept(s.A, word)
		}
	case s.Flag || !owns:
		e.line("store ptr " + e.held(s.A) + ", ptr " + word)
	default:
		box := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + e.size(c) + ")")
		e.put(box, s.A)
		e.kept(s.A, box)
		e.line("store ptr " + box + ", ptr " + word)
	}
	e.line("store ptr " + e.itab(c, dt) + ", ptr " + at)
}

// asInterface emits RvAs: the destination becomes the interface value of the operand
// seen as another interface type, with the method table of what it holds for that type.
// It holds the value as the operand does. With Mut it holds the address of the value
// where the operand holds it, so that a method which changes its receiver changes that.
func (e *emitter) asInterface(s mir.Stmt) {
	at, dt := e.address(s.Dest)
	from := e.pointer(s.A)
	table := e.table(from)
	desc := e.def("load ptr, ptr " + table)
	how, held := strconv.Itoa(rtir.HeldInline), ""
	switch {
	case s.Mut:
		how = strconv.Itoa(rtir.HeldBoxed)
		held = e.def("call ptr " + e.rt("cb.iface.value") + "(ptr " + from + ")")
	case e.twins:
		how = e.how(table)
		held = e.def("load ptr, ptr " + e.word(from))
	default:
		held = e.def("load ptr, ptr " + e.word(from))
	}
	found := e.def("call ptr " + e.finder(dt) + "(ptr " + desc + ", i64 " + how + ")")
	// The type has every method: the interface it was seen as asked for them all, or
	// a test found them. This is the second check of that.
	e.proceed(e.def("icmp ne ptr " + found + ", null"))
	e.line("store ptr " + found + ", ptr " + at)
	e.line("store ptr " + held + ", ptr " + e.word(at))
}

// method returns, for the interface value at an address, the function that its method
// table has in a slot, and the address of the value to call it with.
func (e *emitter) method(at string, slot int) (string, string) {
	table := e.table(at)
	self := e.def("call ptr " + e.rt("cb.iface.value") + "(ptr " + at + ")")
	entry := e.def("getelementptr inbounds { ptr, i64, [0 x ptr] }, ptr " + table + ", i32 0, i32 2, i64 " + strconv.Itoa(slot))
	return e.def("load ptr, ptr " + entry), self
}

// fitsSlot checks a call through an interface value against the method its slot
// stands for: the slot exists, and the call passes what the function in the table
// takes. The verifier of MIR checks the same; a call that passed anything else would
// have the function read arguments that are not there.
func (e *emitter) fitsSlot(t mir.Term) {
	T := e.p.Types
	it := t.Args[0].Value.Type
	if !T.IsDynamic(it) || int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(it) {
		broken("a call through " + T.String(it) + " of a method it does not ask for")
	}
	m := T.IMethod(it, int(t.Slot))
	if (t.Args[0].Pass == mir.PassMove) != (m.Mode == types.ModeSink) {
		// The entry of a method listed as `sink` frees what the value holds, and any
		// other entry frees nothing.
		broken("a call of the method " + m.Name + " of " + T.String(it) + " that does not pass the value as the interface lists the method")
	}
	results := T.Results(m.Sig)
	if len(t.Args)-1 != T.Count(m.Sig) || len(t.Dests) != T.Count(results) {
		broken("a call of the method " + m.Name + " of " + T.String(it) + " with other arguments or results than it has")
	}
	for i := 1; i < len(t.Args); i++ {
		if (t.Args[i].Pass == mir.PassInout) != (T.ParamMode(m.Sig, i-1) == types.ModeInout) || e.under(t.Args[i].Value.Type) != e.under(T.At(m.Sig, i-1)) {
			broken("a call of the method " + m.Name + " of " + T.String(it) + " with an argument of another type")
		}
	}
	for i, d := range t.Dests {
		if e.under(mir.PlaceType(e.p, e.f, d)) != e.under(T.At(results, i)) {
			broken("a call of the method " + m.Name + " of " + T.String(it) + " with a result of another type")
		}
	}
}

// entryName is the name of the function that the start code of the system calls: main,
// or on WASI __main_void, which the start code of wasi-libc calls for a main without
// parameters. A C compiler gives main that name there; clang does not, when it is given
// IR.
func (e *emitter) entryName() string {
	if e.on.WASI {
		return "@__main_void"
	}
	return "@main"
}

// roomsHere stands in the text of the entry where the sizes are compared, which are all
// known only when the module is complete.
const roomsHere = "  ; the rooms"

// entryPoint returns the function the C runtime calls: it runs what must run before
// main, then the program's main, and reports success. An error that main returns
// ends the program with its text and the status 1, and is cleaned up once the text is written.
//
// It stops every panic: see reported. Where a panic can come out of one of the functions it
// calls, every one of the calls has a pad: none then is a call without a record.
//
// In a program with a `go` statement the package `runtime` is told when main begins, from
// where on goroutines run, and when it has returned, which ends the program for all of them. Where one may be kept
// on its thread, it notes first how the program begins.
func (e *emitter) entryPoint() string {
	T := e.p.Types
	p := e.p
	e.fromNothing()
	main := p.Funcs[p.Main]
	_, starts := e.flight.at["start"]
	may := len(main.Results) > 0 || e.flight.panics.Crosses[p.Main]
	for _, f := range p.Start {
		may = may || e.flight.panics.Crosses[f]
	}
	run := func(c calling, held func()) {
		if !may || !e.flight.unwinds {
			e.line(c.into + "call " + c.text)
		} else {
			e.reported(c, "unrecovered", held)
		}
		e.lands(c)
	}
	nothing := func() {}
	if starts && e.on.Pins {
		e.line("call void " + e.runtime("begun") + "()")
	}
	for _, f := range p.Start {
		run(e.alone(f, []string{}), nothing)
		e.comesTo(mir.Stage{Func: f, Block: -1})
	}
	if starts {
		e.line("call void " + e.runtime("begin") + "()")
	}
	returned := func() {
		if starts {
			e.line("call void " + e.runtime("returned") + "()")
		}
	}
	if len(main.Results) == 0 {
		run(e.alone(p.Main, []string{}), nothing)
		returned()
	} else {
		rt := main.Locals[main.Results[0]].Type
		slot := T.IMethodSpelled(T.Err(rt), "Error")
		if T.Under(rt) != types.KindResult || !T.IsDynamic(T.Err(rt)) || slot < 0 {
			broken("a main that returns " + T.String(rt))
		}
		result := e.slot(e.ty(rt))
		failure := ""
		// frees cleans up the error, which nobody else owns. A cleanup method that panics ends the
		// program with a fatal error, whose trace ends at this call.
		frees := func() {
			call := "void " + e.dropping(T.Err(rt)) + "(ptr " + failure + ")"
			if !e.flight.unwinds || !e.flight.crossing.Crossed(p, T.Err(rt)) {
				e.line("call " + call)
				return
			}
			e.invoke("", call, e.record("", "", 0, 0, markEntry|markHidden), func(string) {
				e.mistaken("a panic came out of the code that frees a value")
			})
		}
		run(e.alone(p.Main, []string{result}), nothing)
		returned()
		e.line("br i1 " + e.def("icmp eq i8 "+e.tag(result, rt)+", "+strconv.Itoa(mir.AltAbsent)) + ", label %failed, label %fine")
		e.mark("failed")
		failure = e.payload(result, rt)
		function, self := e.method(failure, slot)
		text := e.slot(stringType)
		if starts {
			e.line("call void " + e.runtime("asks") + "(i64 " + strconv.Itoa(forError) + ")")
		}
		run(e.calls(e.signatureOf(T.IMethod(e.under(T.Err(rt)), slot).Sig), function, []string{"ptr " + self}, []string{text}), frees)
		if starts {
			e.line("call void " + e.runtime("answered") + "()")
		}
		v := e.def("load " + stringType + ", ptr " + text)
		e.line("call void " + e.rt("cb.error.main") + "(ptr " + e.part(stringType, v, 0) + ", i64 " + e.part(stringType, v, 1) + ")")
		e.dropAt(text, types.String)
		e.line("call void " + e.rt("cb.out.normal") + "()")
		if starts {
			e.line("call void " + e.runtime("asks") + "(i64 " + strconv.Itoa(forFailed) + ")")
		}
		frees()
		if !e.on.WASI && len(mir.CalledByC(p)) > 0 {
			// What C still calls at the end finds no goroutine any more, as where main has returned no error.
			// Another thread may be reading it.
			e.line("store atomic i64 0, ptr @cb.stack.low monotonic, align 8")
		}
		if starts {
			e.line("call void " + e.runtime("answered") + "()")
			e.line("call void " + e.runtime("quit") + "(i32 1)")
		} else {
			e.line("call void " + e.rt("cb.error.exit") + "()")
		}
		e.line("unreachable")
		e.mark("fine")
	}
	if starts {
		e.line("call void " + e.runtime("finish") + "()")
	}
	e.line("ret i32 0")
	e.guard("cb made a mistake: the error that main returned has no value; please report it")
	e.close()
	lines := []string{"define i32 " + e.entryName() + "()" + e.attributes() + e.announced() + e.personality() + " {", "entry:"}
	lines = append(lines, e.head...)
	lines = append(lines, roomsHere)
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// goroutineEntry returns the function that every goroutine but the first begins with, on a
// stack of its own. The package `runtime` runs there what the goroutine is for, and a panic
// that comes out of it ends the program. It comes back on the home of a worker alone, whose thread
// ends then.
func (e *emitter) goroutineEntry() string {
	e.fromNothing()
	e.line("call void " + e.rt("cb.go.land") + "()")
	e.reported(calling{text: "void " + e.runtime("enter") + "()"}, "outOfGoroutine", func() {})
	e.line("call void " + e.rt("cb.go.lift") + "()")
	e.line("ret void")
	e.close()
	lines := []string{"define internal void @cb.go.enter()" + e.attributes() + e.announced() + e.personality() + " {", "entry:"}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// fromNothing begins a function that belongs to none of the program.
func (e *emitter) fromNothing() {
	e.f = mir.Func{}
	e.head, e.body, e.n, e.guarded, e.frame = []string{}, []string{}, 0, false, 0
	e.pads, e.panicked, e.resumes, e.personal, e.sealed, e.hidden, e.noting = []string{}, "", false, false, false, true, false
	e.unwatched = true
}

// reported emits a call at the start of a stack, which stops every panic that comes out of it.
// What ran on the stack has been unwound by then, and the package `runtime` reports the panic
// and ends the program. report names the function there that does so. held frees what the start of the
// stack itself holds during the call.
func (e *emitter) reported(c calling, report string, held func()) {
	entry := e.record("", "", 0, 0, markEntry|markHidden)
	e.invoke(c.into, c.text, entry, func(panicked string) {
		held()
		// What the panic held dies there, and a cleanup method can meet a fatal
		// error, whose trace ends at this call as any other does.
		e.invoke("", "void "+e.runtime(report)+"(ptr "+panicked+")", entry, func(string) {
			e.mistaken("a panic came out of the report of another one")
		})
		e.line("unreachable")
	})
}
