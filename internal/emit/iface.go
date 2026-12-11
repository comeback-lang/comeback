package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/llvmir"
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
// It receives the address of the value and hands a copy to the method of the type.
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

const ifaceType = rtir.InterfaceType

// key returns the name two types are remembered under together.
func key(a types.Type, b types.Type) string {
	return strconv.Itoa(int(a)) + ":" + strconv.Itoa(int(b))
}

// inline reports whether a value of a type is kept in the second word of an interface
// value, and not in a box.
func (e *emitter) inline(t types.Type) bool {
	T := e.p.Types
	if T.Size(t, layout) > layout.Pointer || T.Align(t, layout) > layout.Pointer {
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
	number := strconv.Itoa(len(e.typeList) + 1)
	name := "@cb.type." + number
	e.typeDescs[t] = name
	e.typeList = append(e.typeList, t)
	equal, hash := "null", "null"
	if T.Comparable(t) {
		equal, hash = e.equality(t), e.hashing(t)
	}
	text := T.String(t)
	align := "ptrtoint (ptr getelementptr ({ i8, " + e.ty(t) + " }, ptr null, i32 0, i32 1) to i64)"
	fields := []string{
		"i64 " + number, "i64 " + e.size(t), "i64 " + align, "ptr " + equal, "ptr " + hash, "ptr null",
		"ptr " + e.m.Constant(text), "i64 " + strconv.Itoa(len(text)),
	}
	e.m.Variable("; " + text + "\n" + name + " = internal constant " + rtir.DescriptorType + " { " + strings.Join(fields, ", ") + " }")
	return name
}

// itab returns the name of the method table of a type seen as an interface type. It
// is emitted when first asked for.
func (e *emitter) itab(c types.Type, iface types.Type) string {
	T := e.p.Types
	u := T.Underlying(iface)
	if name, ok := e.itabs[key(c, u)]; ok {
		return name
	}
	name := "@cb.itab." + strconv.Itoa(len(e.itabs))
	e.itabs[key(c, u)] = name
	how := rtir.HeldBoxed
	if e.inline(c) {
		how = rtir.HeldInline
	}
	n := T.NumIMethods(u)
	entries := []string{}
	for i := 0; i < n; i++ {
		entries = append(entries, "ptr "+e.thunk(c, T.IMethod(u, i).Name))
	}
	count := strconv.Itoa(n)
	methods := "[0 x ptr] zeroinitializer"
	if n > 0 {
		methods = "[" + count + " x ptr] [" + strings.Join(entries, ", ") + "]"
	}
	e.m.Variable("; " + T.String(c) + " as " + T.String(iface) + "\n" + name + " = internal constant { ptr, i64, [" + count + " x ptr] } { ptr " + e.typeDesc(c) + ", i64 " + strconv.Itoa(how) + ", " + methods + " }")
	return name
}

// thunk returns the name of the function that calls a method of a type for a call
// through an interface value. Its first parameter is the address of the value; the
// others are the parameters and the results of the method, passed as every function of
// the program gets them. The method gets a copy of the value, or of the embedded field
// that has the method, as it does in a direct call.
func (e *emitter) thunk(c types.Type, method string) string {
	T := e.p.Types
	k := strconv.Itoa(int(c)) + ":" + method
	if name, ok := e.thunks[k]; ok {
		return name
	}
	name := "@cb.thunk." + strconv.Itoa(len(e.thunks))
	e.thunks[k] = name
	sel := T.Lookup(c, method)
	if sel.Kind != types.MethodSel {
		broken("a method table for " + T.String(c) + ", which has no method " + method)
	}
	callee := e.p.Funcs[sel.Method.Func]
	if callee.Locals[callee.Params[0]].Ref {
		broken("a method table with the method " + callee.Name + ", which changes its receiver")
	}
	sig := sel.Method.Sig
	state := e.aside()
	params := []string{"ptr %self"}
	args := []string{}
	at, t := "%self", c
	for _, field := range sel.Path {
		at = e.def("getelementptr inbounds " + e.ty(t) + ", ptr " + at + ", i32 0, i32 " + strconv.Itoa(int(field)))
		t = T.Field(T.Underlying(t), int(field)).Type
	}
	if e.inMemory(t) {
		own := e.room(t)
		e.copy(own, at, t)
		args = append(args, "ptr "+own)
	} else {
		args = append(args, e.ty(t)+" "+e.def("load "+e.ty(t)+", ptr "+at))
	}
	for i := 0; i < T.Count(sig); i++ {
		pt := T.At(sig, i)
		arg := "ptr %a" + strconv.Itoa(i)
		if !e.inMemory(pt) {
			arg = e.ty(pt) + " %a" + strconv.Itoa(i)
		}
		params = append(params, arg)
		args = append(args, arg)
	}
	for i := 0; i < T.Count(T.Results(sig)); i++ {
		arg := "ptr %r" + strconv.Itoa(i)
		params = append(params, arg)
		args = append(args, arg)
	}
	e.line("call void " + llvmir.Global(callee.Name) + "(" + strings.Join(args, ", ") + ")")
	e.line("ret void")
	lines := []string{}
	lines = append(lines, e.head...)
	lines = append(lines, e.body...)
	text := e.define("; "+T.String(c)+"."+method+", for a call through an interface value", name, params, lines, "a call of `"+callee.Name+"` through an interface needs", callee.Span)
	e.back(state)
	e.made = append(e.made, text)
	return name
}

// finder returns the name of the function that finds, for the descriptor of a type,
// the method table of that type seen as an interface type, or null when the type lacks
// a method the interface asks for. The functions are written when every type that an
// interface value can hold is known: see `finders`.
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
func (e *emitter) finders() {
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
			blocks = append(blocks, "t"+number+":", "  ret ptr "+e.itab(c, u))
		}
		lines := []string{
			"; the method table of a type seen as " + T.String(u) + ", or null",
			"define internal ptr " + e.found[u] + "(ptr %d)" + e.attributes() + " {",
			"entry:",
			"  %n = load i64, ptr %d",
			"  switch i64 %n, label %none [ " + strings.Join(cases, " ") + " ]",
		}
		lines = append(lines, blocks...)
		lines = append(lines, "none:", "  ret ptr null", "}")
		e.made = append(e.made, strings.Join(lines, "\n"))
	}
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
		return word
	}
	return e.def("load ptr, ptr " + word)
}

// makeInterface emits an RvInterface: the destination becomes an interface value that
// holds the operand, in its second word or in a new box.
func (e *emitter) makeInterface(s mir.Stmt) {
	at, dt := e.address(s.Dest)
	c := s.A.Type
	word := e.word(at)
	if e.inline(c) {
		// The bytes of the word that the value does not fill are zero.
		e.line("store ptr null, ptr " + word)
		e.put(word, s.A)
	} else {
		box := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + e.size(c) + ")")
		e.put(box, s.A)
		e.line("store ptr " + box + ", ptr " + word)
	}
	e.line("store ptr " + e.itab(c, dt) + ", ptr " + at)
}

// asInterface emits RvAs and RvAsMaybe: the destination becomes the interface value of
// the operand seen as another interface type, with the method table of what it holds
// for that type. RvAsMaybe yields nothing when there is no such table.
func (e *emitter) asInterface(s mir.Stmt) {
	T := e.p.Types
	at, dt := e.address(s.Dest)
	from := e.pointer(s.A)
	desc := e.def("load ptr, ptr " + e.table(from))
	held := e.def("load ptr, ptr " + e.word(from))
	if s.Rv == mir.RvAs {
		found := e.def("call ptr " + e.finder(dt) + "(ptr " + desc + ")")
		// The type has every method: the interface it was seen as asked for them all.
		e.proceed(e.def("icmp ne ptr " + found + ", null"))
		e.line("store ptr " + found + ", ptr " + at)
		e.line("store ptr " + held + ", ptr " + e.word(at))
		return
	}
	found := e.def("call ptr " + e.finder(T.Elem(dt)) + "(ptr " + desc + ")")
	have, none, done := e.label("have"), e.label("none"), e.label("done")
	e.line("br i1 " + e.def("icmp ne ptr "+found+", null") + ", label %" + have + ", label %" + none)
	e.mark(have)
	e.setTag(at, mir.AltPresent)
	room := e.payload(at, dt)
	e.line("store ptr " + found + ", ptr " + room)
	e.line("store ptr " + held + ", ptr " + e.word(room))
	e.line("br label %" + done)
	e.mark(none)
	e.setTag(at, mir.AltAbsent)
	e.line("br label %" + done)
	e.mark(done)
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
	results := T.Results(m.Sig)
	if len(t.Args)-1 != T.Count(m.Sig) || len(t.Dests) != T.Count(results) {
		broken("a call of the method " + m.Name + " of " + T.String(it) + " with other arguments or results than it has")
	}
	for i := 1; i < len(t.Args); i++ {
		if t.Args[i].Ref || e.under(t.Args[i].Value.Type) != e.under(T.At(m.Sig, i-1)) {
			broken("a call of the method " + m.Name + " of " + T.String(it) + " with an argument of another type")
		}
	}
	for i, d := range t.Dests {
		if e.under(mir.PlaceType(e.p, e.f, d)) != e.under(T.At(results, i)) {
			broken("a call of the method " + m.Name + " of " + T.String(it) + " with a result of another type")
		}
	}
}

// where tells the routines that compare and hash interface values where in the
// program they are called from, for the message when they meet a type that cannot be
// compared.
func (e *emitter) where(t mir.Term) {
	pos, size := e.position(t.Span)
	e.line("call void " + e.rt("cb.panic.where") + "(ptr " + pos + ", i64 " + size + ")")
}

// entryPoint returns the function the C runtime calls: it runs what must run before
// main, then the program's main, and reports success. An error that main returns
// ends the program with its text and the status 1.
func (e *emitter) entryPoint() string {
	T := e.p.Types
	p := e.p
	e.head, e.body, e.n, e.guarded, e.frame = []string{}, []string{}, 0, false, 0
	for _, f := range p.Start {
		e.line("call void " + llvmir.Global(p.Funcs[f].Name) + "()")
	}
	main := p.Funcs[p.Main]
	if len(main.Results) == 0 {
		e.line("call void " + llvmir.Global(main.Name) + "()")
	} else {
		rt := main.Locals[main.Results[0]].Type
		slot := T.IMethodIndex(T.Err(rt), "Error")
		if T.Under(rt) != types.KindResult || !T.IsDynamic(T.Err(rt)) || slot < 0 {
			broken("a main that returns " + T.String(rt))
		}
		result := e.slot(e.ty(rt))
		e.line("call void " + llvmir.Global(main.Name) + "(ptr " + result + ")")
		e.line("br i1 " + e.def("icmp eq i8 "+e.tag(result)+", "+strconv.Itoa(mir.AltAbsent)) + ", label %failed, label %fine")
		e.mark("failed")
		function, self := e.method(e.payload(result, rt), slot)
		text := e.slot(stringType)
		e.line("call void " + function + "(ptr " + self + ", ptr " + text + ")")
		v := e.def("load " + stringType + ", ptr " + text)
		e.line("call void " + e.rt("cb.exit.error") + "(ptr " + e.part(stringType, v, 0) + ", i64 " + e.part(stringType, v, 1) + ")")
		e.line("unreachable")
		e.mark("fine")
	}
	e.line("ret i32 0")
	e.guard("cb made a mistake: the error that main returned has no value; please report it")
	lines := []string{"define i32 @main()" + e.attributes() + " {", "entry:"}
	lines = append(lines, e.head...)
	if e.used["cb.stack.room"] {
		// Where the stack ends is found before anything else runs.
		lines = append(lines, "  call void @cb.stack.init()")
	}
	lines = append(lines, e.rooms()...)
	lines = append(lines, e.body...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}
