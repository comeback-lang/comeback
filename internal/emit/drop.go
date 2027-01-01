package emit

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/types"
)

// Frees.
//
// Drop elaboration says where a value dies, and the emitter says what that means for
// each type. There is one function for a type, written when it is first needed: it
// gets the address of a value and frees what the value owns. A slice frees what its
// elements own and then its buffer; a map its entries and what it is kept in; a pointer
// what it points to and then the allocation; a struct and an array their parts in
// order; a value with alternatives the alternative it is; an interface value what it
// holds, by the function its type has, and its box. A string gives up its share of the
// bytes, and the last string to do so frees them. A shared value gives up its share of what it
// leads to in the same way (see shared.go).
//
// Every such function leaves a value of zero bytes alone: that is a slice without a
// buffer, a map that never held an entry, an optional that is none. So a place that
// was set to zero, an element past the length of a slice or the value of a new entry
// of a map, can be assigned like one that holds a value.
//
// A value of a copy type that holds strings or shared values is copied by its bytes, and the
// copy then takes a count for each: the second kind of function here.
//
// Nothing in this file decides when to free. A free that is missing, or one too many,
// is a mistake of the passes before, and the second pass of the verifier is what finds
// it.

// bits reports whether a place is a local that holds the bits of a value another owns.
func (e *emitter) bits(p mir.Place) bool {
	return !p.Global && len(p.Proj) == 0 && e.f.Locals[p.Root].Dependent && !e.f.Locals[p.Root].Ref
}

// shared reports whether a copy of a value of a type takes counts: a copy type that
// holds a string or a shared value.
func (e *emitter) shared(t types.Type) bool {
	return e.p.Types.IsCopy(t) && e.p.Types.NeedsDrop(t)
}

// kept takes the counts for an operand that was stored at an address as a value of
// its own. A value that was moved there brings its counts along, and a constant
// shares nothing.
func (e *emitter) kept(o mir.Operand, at string) {
	if o.Kind == mir.OperandCopy && e.shared(o.Type) {
		e.keepAt(at, o.Type)
	}
}

// keepAt takes a count for every string and every shared value that the value of a copy type
// at an address holds.
func (e *emitter) keepAt(at string, t types.Type) {
	if !e.shared(t) {
		return
	}
	if e.kind(t) == types.KindString {
		owner := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+stringType+", ptr "+at+", i32 0, i32 2"))
		e.line("call void " + e.rt("cb.string.keep") + "(ptr " + owner + ")")
		return
	}
	if e.kind(t) == types.KindShared || e.kind(t) == types.KindChan {
		e.line("call void " + e.rt("cb.shared.keep") + "(ptr " + e.def("load ptr, ptr "+at) + ")")
		return
	}
	e.line("call void " + e.keeping(t) + "(ptr " + at + ")")
}

// dropAt frees what the value of a type at an address owns.
func (e *emitter) dropAt(at string, t types.Type) {
	if !e.p.Types.NeedsDrop(t) {
		return
	}
	// A string type with a cleanup method goes the way of every such type: the
	// method runs first, and only then are the bytes given up.
	if e.kind(t) == types.KindString && !e.p.Types.HasCleanup(t) {
		owner := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+stringType+", ptr "+at+", i32 0, i32 2"))
		e.line("call void " + e.rt("cb.string.drop") + "(ptr " + owner + ")")
		return
	}
	e.freeing(t, "", "void "+e.dropping(t)+"(ptr "+at+")")
}

// move copies the bytes of a value from one address to another: the value is at the
// second address afterwards, as far as the program is concerned.
func (e *emitter) move(to string, from string, t types.Type) {
	if e.inMemory(t) {
		e.copy(to, from, t)
		return
	}
	e.line("store " + e.ty(t) + " " + e.def("load "+e.ty(t)+", ptr "+from) + ", ptr " + to)
}

// each calls do with the address of every element from one index up to another, of
// the elements of a type that start at data.
func (e *emitter) each(data string, from string, to string, elem types.Type, do func(at string)) {
	i := e.slot("i64")
	e.takes(8)
	head, body, done := e.label("each"), e.label("element"), e.label("after")
	e.line("store i64 " + from + ", ptr " + i)
	e.line("br label %" + head)
	e.mark(head)
	index := e.def("load i64, ptr " + i)
	e.line("br i1 " + e.def("icmp ult i64 "+index+", "+to) + ", label %" + body + ", label %" + done)
	e.mark(body)
	do(e.def("getelementptr inbounds " + e.ty(elem) + ", ptr " + data + ", i64 " + index))
	e.line("store i64 " + e.def("add i64 "+index+", 1") + ", ptr " + i)
	e.line("br label %" + head)
	e.mark(done)
}

// runsCode reports whether freeing a value of a copy type may run a cleanup method of the
// program: what a string has is freed without one, what is shared may have one.
func (e *emitter) runsCode(t types.Type) bool {
	T := e.p.Types
	if !e.shared(t) {
		return false
	}
	switch u := e.under(t); e.kind(t) {
	case types.KindString:
		return false
	case types.KindArray, types.KindOptional:
		return e.runsCode(T.Elem(u))
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			if e.runsCode(T.Field(u, i).Type) {
				return true
			}
		}
		return false
	}
	return true
}

// copyAside gives count elements of a copy type at one address the values of those at another,
// which have their counts already. The old values are set aside, and freed once every place has
// its new one. Freeing can run a cleanup method of the program, and a method that reads the
// slice must find values that are there. And what is freed may be the last owner of the very
// slice that is read, as in `copy(xs, xs[0].kids)`.
func (e *emitter) copyAside(to string, from string, count string, elem types.Type) {
	e.m.Declare("void @free(ptr)")
	e.m.Declare("void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1)")
	bytes := e.def("mul i64 " + count + ", " + e.size(elem))
	aside := e.part(sliceType, e.def("call "+sliceType+" "+e.rt("cb.slice.make")+"(i64 "+count+", i64 "+count+", i64 "+e.size(elem)+")"), 0)
	e.line("call void @llvm.memcpy.p0.p0.i64(ptr " + aside + ", ptr " + to + ", i64 " + bytes + ", i1 false)")
	e.line("call void @llvm.memmove.p0.p0.i64(ptr " + to + ", ptr " + from + ", i64 " + bytes + ", i1 false)")
	e.each(aside, "0", count, elem, func(at string) {
		e.dropAt(at, elem)
	})
	e.line("call void @free(ptr " + aside + ")")
}

// drop emits a StmtDrop.
func (e *emitter) drop(s mir.Stmt) {
	at, t := e.address(s.Base)
	if e.drains(s.Base) {
		e.dropRest(s.Base.Root, at, t)
		return
	}
	if !s.Flag {
		e.dropAt(at, t)
		return
	}
	// Only what the value is kept in: the value itself has left it.
	switch {
	case e.kind(t) == types.KindPointer:
		e.m.Declare("void @free(ptr)")
		e.line("call void @free(ptr " + e.def("load ptr, ptr "+at) + ")")
	case e.p.Types.IsDynamic(t):
		e.line("call void " + e.rt("cb.iface.release") + "(ptr " + at + ")")
	default:
		broken("a value of the type " + e.p.Types.String(t) + " that is kept in nothing of its own")
	}
}

// finish ends a function the emitter wrote for a type or for a call, out of what it gathered
// since the state of the function under construction was set aside. It has the one parameter
// %p, unless the definition names others.
func (e *emitter) finish(state saved, d definition) {
	e.line("ret void")
	e.guard("cb made a mistake: a value is freed or copied as an alternative it is not; please report it")
	e.close()
	d.lines = []string{}
	d.lines = append(d.lines, e.head...)
	d.lines = append(d.lines, e.body...)
	if len(d.params) == 0 {
		d.params = []string{"ptr %p"}
	}
	text := e.define(d)
	e.back(state)
	e.made = append(e.made, text)
}

// parts calls do for every part of a struct, a tuple, an array or a value with
// alternatives at %p that a test accepts, with the address of the part and its type.
// For a value with alternatives it is the one alternative the value is. A room has no parts:
// nobody but the code that fills it knows whether there is a value in it, so what a type that is
// declared over a room frees is what its cleanup method frees, and nothing after that.
func (e *emitter) parts(u types.Type, wanted func(t types.Type) bool, do func(at string, t types.Type)) {
	T := e.p.Types
	ty := e.ty(u)
	switch T.Kind(u) {
	case types.KindStruct:
		for i := 0; i < T.NumFields(u) && !T.IsRoom(u); i++ {
			if ft := T.Field(u, i).Type; wanted(ft) {
				do(e.def("getelementptr inbounds "+ty+", ptr %p, i32 0, i32 "+strconv.Itoa(i)), ft)
			}
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			if ft := T.At(u, i); wanted(ft) {
				do(e.def("getelementptr inbounds "+ty+", ptr %p, i32 0, i32 "+strconv.Itoa(i)), ft)
			}
		}
	case types.KindArray:
		elem := T.Elem(u)
		e.each("%p", "0", strconv.FormatInt(T.Len(u), 10), elem, func(at string) {
			do(at, elem)
		})
	case types.KindOptional, types.KindResult, types.KindInterface:
		if e.dense(u) {
			// The one word is the pointer, or null for none: the function for a
			// pointer leaves null alone.
			do("%p", T.Elem(u))
			return
		}
		tag := e.tag("%p", u)
		cases := []string{}
		for alt := 0; alt < mir.Alternatives(T, u); alt++ {
			if holds := mir.Holds(T, u, alt); holds != types.Invalid && wanted(holds) {
				cases = append(cases, "i8 "+strconv.Itoa(alt)+", label %alt"+strconv.Itoa(alt))
			}
		}
		e.line("switch i8 " + tag + ", label %none [ " + strings.Join(cases, " ") + " ]")
		for alt := 0; alt < mir.Alternatives(T, u); alt++ {
			holds := mir.Holds(T, u, alt)
			if holds == types.Invalid || !wanted(holds) {
				continue
			}
			e.mark("alt" + strconv.Itoa(alt))
			do(e.payload("%p", u), holds)
			e.line("br label %none")
		}
		e.mark("none")
	default:
		broken("the parts of a value of the type " + T.String(u))
	}
}

// dropping returns the name of the function that frees what a value of a type owns,
// given its address. The function is written when first asked for.
func (e *emitter) dropping(t types.Type) string {
	T := e.p.Types
	u := T.Stored(t)
	if T.IsDynamic(u) {
		// One routine frees the interface values of every type: what they hold says how.
		return e.rt("cb.iface.drop")
	}
	// A type with a cleanup method is freed in its own way, whatever it is made of.
	k := u
	if T.HasCleanup(t) {
		k = t
	}
	if name, ok := e.drops[k]; ok {
		return e.again(name, t)
	}
	name := "@cb.drop." + strconv.Itoa(len(e.drops))
	e.drops[k] = name
	says := e.frees(name, t)
	state := e.aside()
	e.m.Declare("void @free(ptr)")
	if T.HasCleanup(t) {
		// The cleanup method runs first, on the value itself, while every part of it
		// is still there.
		sel := T.Lookup(t, types.Cleanup)
		if sel.Kind != types.MethodSel || sel.Method.Func < 0 {
			broken("a cleanup method of " + T.String(t) + " that the program does not have")
		}
		if e.p.Funcs[sel.Method.Func].Unsafe {
			broken("a cleanup method of " + T.String(t) + " that is an `unsafe func`")
		}
		e.cleaning(sel.Method.Func, t)
	}
	switch T.Kind(u) {
	case types.KindString:
		owner := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+stringType+", ptr %p, i32 0, i32 2"))
		e.line("call void " + e.rt("cb.string.drop") + "(ptr " + owner + ")")
	case types.KindSlice:
		v := e.def("load " + sliceType + ", ptr %p")
		data := e.part(sliceType, v, 0)
		if elem := T.Elem(u); T.NeedsDrop(elem) {
			e.each(data, "0", e.part(sliceType, v, 1), elem, func(at string) {
				e.dropAt(at, elem)
			})
		}
		e.line("call void @free(ptr " + data + ")")
	case types.KindMap:
		e.freeing(u, "", "void "+e.rt("cb.map.free")+"(ptr "+e.def("load ptr, ptr %p")+", ptr "+e.descriptor(u)+")")
	case types.KindPointer:
		// Null is the none of an optional pointer, and a place that was set to zero.
		q := e.def("load ptr, ptr %p")
		if e.walks(q, u, name) {
			break
		}
		e.line("br i1 " + e.def("icmp eq ptr "+q+", null") + ", label %nothing, label %owned")
		e.mark("owned")
		e.dropAt(q, T.Elem(u))
		e.line("call void @free(ptr " + q + ")")
		e.line("br label %nothing")
		e.mark("nothing")
	case types.KindShared:
		// One owner less. The last one frees what is shared, as the owner of a pointer does.
		q := e.def("load ptr, ptr %p")
		if e.walks(q, u, name) {
			break
		}
		e.line("br i1 " + e.lastOwner(q) + ", label %owned, label %nothing")
		e.mark("owned")
		e.dropAt(q, T.Elem(u))
		e.unshare(q, T.Elem(u))
		e.line("br label %nothing")
		e.mark("nothing")
	case types.KindChan:
		// One handle less. The last one frees the values that nobody has received, the oldest
		// first, and then the channel.
		q := e.def("load ptr, ptr %p")
		e.line("br i1 " + e.lastOwner(q) + ", label %owned, label %nothing")
		e.mark("owned")
		if elem := T.Elem(u); T.NeedsDrop(elem) {
			left := e.slot("ptr")
			e.takes(e.layout.Pointer)
			e.line("br label %look")
			e.mark("look")
			e.supports("nextLeft", []string{"ptr " + q}, left)
			at := e.def("load ptr, ptr " + left)
			e.line("br i1 " + e.def("icmp eq ptr "+at+", null") + ", label %empty, label %value")
			e.mark("value")
			e.dropAt(at, elem)
			e.line("br label %look")
			e.mark("empty")
		}
		e.line("call void " + e.runtime("freeChannel") + "(ptr " + q + ")")
		e.line("br label %nothing")
		e.mark("nothing")
	case types.KindStruct, types.KindTuple, types.KindArray, types.KindOptional, types.KindResult, types.KindInterface:
		e.parts(u, T.NeedsDrop, e.dropAt)
	case types.KindFunc:
		e.dropFunc("%p", u)
	case types.KindNoCopy:
	default:
		if !T.HasCleanup(t) {
			broken("a free of a value of the type " + T.String(t))
		}
	}
	e.finish(state, definition{comment: "; frees what " + article(T.String(t)) + " owns", name: name, needs: e.doing("freeing", t) + " needs", says: says})
	return name
}

// links returns, for a pointer to a struct or for a shared one, the fields of the struct that lead
// to a value of its own type: those whose type is a pointer to it, or the shared one, or the
// optional of either, which is one word that is the pointer or null. Such a struct is the node of a
// list or of a tree, and the function that frees it follows those fields without calling itself
// (see chain and tree). A field whose own type has a cleanup method is freed as any other field is,
// for the method runs on the field.
func (e *emitter) links(u types.Type) []int {
	T := e.p.Types
	node := T.Elem(u)
	s := T.Stored(node)
	out := []int{}
	if T.Kind(s) != types.KindStruct || T.IsCell(node) {
		return out
	}
	for i := 0; i < T.NumFields(s); i++ {
		if to := e.leadsTo(T.Field(s, i).Type); to != types.Invalid && T.Elem(to) == node {
			out = append(out, i)
		}
	}
	return out
}

// leadsTo returns the pointer or the shared value that a field of a type is, in one word, or
// types.Invalid for a field of another type and for one that has a cleanup method to run.
func (e *emitter) leadsTo(t types.Type) types.Type {
	T := e.p.Types
	if T.HasCleanup(t) {
		return types.Invalid
	}
	if e.dense(T.Stored(t)) {
		t = T.Elem(T.Stored(t))
		if T.HasCleanup(t) {
			return types.Invalid
		}
	}
	if k := T.Kind(T.Stored(t)); k != types.KindPointer && k != types.KindShared {
		return types.Invalid
	}
	return T.Stored(t)
}

// link returns the last of the links of a pointer to a node that are pointers themselves, or -1.
// It is the one that a clone follows in a loop (see cloneChain).
func (e *emitter) link(u types.Type) int {
	T := e.p.Types
	found := -1
	for _, i := range e.links(u) {
		if T.Kind(e.leadsTo(T.Field(T.Stored(T.Elem(u)), i).Type)) == types.KindPointer {
			found = i
		}
	}
	return found
}

// walks emits the body of the function that frees a pointer or a shared value which leads to a
// node, and reports whether it does: what q leads to is no node where nothing in it leads to
// another one in the same way. u is the type of the pointer or of the shared value, and name the
// name of the function being written.
func (e *emitter) walks(q string, u types.Type, name string) bool {
	T := e.p.Types
	links, own := e.links(u), false
	for _, i := range links {
		own = own || T.Kind(e.leadsTo(T.Field(T.Stored(T.Elem(u)), i).Type)) == T.Kind(u)
	}
	switch {
	case !own:
		// A field of the other kind has a function of its own, which walks from there on.
		return false
	case len(links) == 1:
		e.chain(q, u, links[0], name)
	default:
		e.tree(q, u, links, name)
	}
	return true
}

// dying emits the test of whether the last owner of the node at an address goes, and so the node
// with it, and leaves for one of two blocks. A pointer owns its node alone. A node that is shared
// has an owner less then, and stays where that was not the last one, with all that follows it. The
// null pointer has no node.
func (e *emitter) dying(at string, shared bool, node string, none string) {
	if shared {
		e.line("br i1 " + e.lastOwner(at) + ", label %" + node + ", label %" + none)
		return
	}
	e.line("br i1 " + e.def("icmp eq ptr "+at+", null") + ", label %" + none + ", label %" + node)
}

// giveBack emits the free of the storage of a node.
func (e *emitter) giveBack(at string, node types.Type, shared bool) {
	if shared {
		e.unshare(at, node)
		return
	}
	e.line("call void @free(ptr " + at + ")")
}

// chain emits the body of the function that frees a pointer to a node with one link: the node of a
// list. A function that freed the node and, with it, the node its field points at would call itself
// once for each node of a list, and a long list would not fit the stack. This one walks the chain
// twice, and needs no room that grows with its length.
//
// On the way down it runs for each node what comes before the field: the cleanup
// method of the node, where it has one, and the frees of the fields in front of the
// field. It then takes the pointer to the next node out of the field and leaves there
// the pointer to the node it came from. On the way back, along those pointers, it
// frees the fields after the field and gives up the storage of the node. That is the
// order in which a function that calls itself does the same work, so no program can
// tell the two apart.
//
// q is the pointer to the first node, u the type of the pointer or of the shared value, and
// name the name of the function being written.
func (e *emitter) chain(q string, u types.Type, link int, name string) {
	T := e.p.Types
	node := T.Elem(u)
	ty := e.ty(T.Stored(node))
	before := e.around(node, -1, link, name+".before")
	after := e.around(node, link, T.NumFields(T.Stored(node)), name+".after")
	field := strconv.Itoa(link)
	cur, prev := e.slot("ptr"), e.slot("ptr")
	e.takes(2 * e.layout.Pointer)
	e.line("store ptr " + q + ", ptr " + cur)
	e.line("store ptr null, ptr " + prev)
	e.line("br label %down")
	e.mark("down")
	at := e.def("load ptr, ptr " + cur)
	shared := T.Kind(u) == types.KindShared
	e.dying(at, shared, "node", "up")
	e.mark("node")
	if before != "" {
		e.freeing(node, "", "void "+before+"(ptr "+at+")")
	}
	// The cleanup method may have changed the field: it is read after the method ran.
	held := e.def("getelementptr inbounds " + ty + ", ptr " + at + ", i32 0, i32 " + field)
	next := e.def("load ptr, ptr " + held)
	e.line("store ptr " + e.def("load ptr, ptr "+prev) + ", ptr " + held)
	e.line("store ptr " + at + ", ptr " + prev)
	e.line("store ptr " + next + ", ptr " + cur)
	e.line("br label %down")
	e.mark("up")
	last := e.def("load ptr, ptr " + prev)
	e.line("br i1 " + e.def("icmp eq ptr "+last+", null") + ", label %freed, label %back")
	e.mark("back")
	came := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+ty+", ptr "+last+", i32 0, i32 "+field))
	e.line("store ptr " + came + ", ptr " + prev)
	if after != "" {
		e.freeing(node, "", "void "+after+"(ptr "+last+")")
	}
	e.giveBack(last, node, shared)
	e.line("br label %up")
	e.mark("freed")
}

// tree is chain for a node with several links, as that of a tree. It goes down along each of them
// in turn, in the order of the fields, and comes back to the node in between.
//
// The pointer to the node it came from stands in the link that it went down along, and the links
// before that one, whose nodes are gone, are null. So the first link of a node that is not null
// says along which one the walk left it, and that is all it has to know where it comes back: no
// room is needed that grows with the height of the tree. The first node came from no other. It
// stands for the node that it came from itself, for a null there would say nothing.
//
// What a block needs of another one stands in a slot, and never in a value: a build without -O gives
// each value that is used in a second block a place of its own in the frame, and the frame would grow with every
// link. A chain that no loop frees, as one through a slice, has this function on the stack once
// for each node.
func (e *emitter) tree(q string, u types.Type, links []int, name string) {
	T := e.p.Types
	node := T.Elem(u)
	s := T.Stored(node)
	ty := e.ty(s)
	// Between is what is freed before the first link, between two of them, and after the last.
	between, from := []string{}, -1
	for i, link := range links {
		between = append(between, e.around(node, from, link, name+".part"+strconv.Itoa(i)))
		from = link
	}
	between = append(between, e.around(node, from, T.NumFields(s), name+".part"+strconv.Itoa(len(links))))
	part := func(i int, at string) {
		if between[i] != "" {
			e.freeing(node, "", "void "+between[i]+"(ptr "+at+")")
		}
	}
	shared := func(i int) bool {
		return T.Kind(e.leadsTo(T.Field(s, links[i]).Type)) == types.KindShared
	}
	cur, up, follows := e.slot("ptr"), e.slot("ptr"), e.slot("ptr")
	e.takes(3 * e.layout.Pointer)
	in := func(slot string) string { return e.def("load ptr, ptr " + slot) }
	link := func(slot string, i int) string {
		return e.def("getelementptr inbounds " + ty + ", ptr " + in(slot) + ", i32 0, i32 " + strconv.Itoa(links[i]))
	}
	e.line("store ptr " + q + ", ptr " + cur)
	e.line("store ptr " + q + ", ptr " + up)
	e.dying(q, T.Kind(u) == types.KindShared, "node", "freed")
	e.mark("node")
	part(0, in(cur))
	e.line("br label %link0")
	for i := range links {
		n := strconv.Itoa(i)
		// The cleanup method of the node may have changed the field: it is read after that ran.
		e.mark("link" + n)
		next := in(link(cur, i))
		e.line("store ptr " + next + ", ptr " + follows)
		e.dying(next, shared(i), "down"+n, "stays"+n)
		e.mark("down" + n)
		e.line("store ptr " + in(up) + ", ptr " + link(cur, i))
		e.line("store ptr " + in(cur) + ", ptr " + up)
		e.line("store ptr " + in(follows) + ", ptr " + cur)
		e.line("br label %node")
		e.mark("stays" + n)
		if shared(i) {
			e.line("store ptr null, ptr " + link(cur, i)) // other owners have the node that follows
		}
		e.line("br label %after" + n)
		e.mark("after" + n)
		part(i+1, in(cur))
		if i+1 < len(links) {
			e.line("br label %link" + strconv.Itoa(i+1))
		} else {
			e.line("br label %done")
		}
	}
	// The node is empty. The one that it was reached from says of which kind its owner was.
	e.mark("done")
	e.line("br i1 " + e.def("icmp eq ptr "+in(cur)+", "+in(up)) + ", label %last, label %look0")
	for i := range links {
		n := strconv.Itoa(i)
		e.mark("look" + n)
		if i+1 < len(links) {
			e.line("br i1 " + e.def("icmp eq ptr "+in(link(up, i))+", null") + ", label %look" + strconv.Itoa(i+1) + ", label %back" + n)
			e.mark("back" + n)
		}
		e.giveBack(in(cur), node, shared(i))
		e.line("store ptr " + in(up) + ", ptr " + cur)
		held := link(cur, i)
		e.line("store ptr " + in(held) + ", ptr " + up)
		e.line("store ptr null, ptr " + held)
		e.line("br label %after" + n)
	}
	e.mark("last")
	e.giveBack(in(cur), node, T.Kind(u) == types.KindShared)
	e.line("br label %freed")
	e.mark("freed")
}

// around writes the function that does, for a node at an address, the part of its free that lies
// between two of its fields, and returns its name: "" where that part is nothing. The cleanup method
// of the node belongs to the part before the first field, which begins at -1. The fields themselves
// belong to no part, and there is none behind the last one.
func (e *emitter) around(node types.Type, from int, to int, name string) string {
	T := e.p.Types
	s := T.Stored(node)
	work := from < 0 && T.HasCleanup(node)
	for i := from + 1; i < to; i++ {
		work = work || T.NeedsDrop(T.Field(s, i).Type)
	}
	if !work {
		return ""
	}
	state := e.aside()
	if from < 0 && T.HasCleanup(node) {
		sel := T.Lookup(node, types.Cleanup)
		if sel.Kind != types.MethodSel || sel.Method.Func < 0 {
			broken("a cleanup method of " + T.String(node) + " that the program does not have")
		}
		if e.p.Funcs[sel.Method.Func].Unsafe {
			broken("a cleanup method of " + T.String(node) + " that is an `unsafe func`")
		}
		e.cleaning(sel.Method.Func, node)
	}
	ty := e.ty(s)
	for i := from + 1; i < to; i++ {
		if ft := T.Field(s, i).Type; T.NeedsDrop(ft) {
			e.dropAt(e.def("getelementptr inbounds "+ty+", ptr %p, i32 0, i32 "+strconv.Itoa(i)), ft)
		}
	}
	part := " between its fields "
	switch {
	case from < 0:
		part = " before its field " + T.Field(s, to).Name
	case to == T.NumFields(s):
		part = " after its field " + T.Field(s, from).Name
	default:
		part += T.Field(s, from).Name + " and " + T.Field(s, to).Name
	}
	e.finish(state, definition{comment: "; frees what " + article(T.String(node)) + " owns" + part, name: name, needs: e.doing("freeing", node) + " needs", says: e.frees(name, node)})
	return name
}

// keeping returns the name of the function that takes a count for every string and every
// shared value that a value of a copy type holds, given its address.
func (e *emitter) keeping(t types.Type) string {
	T := e.p.Types
	u := T.Stored(t)
	if name, ok := e.keeps[u]; ok {
		return e.again(name, t)
	}
	name := "@cb.keep." + strconv.Itoa(len(e.keeps))
	e.keeps[u] = name
	says := e.copies(name, t)
	state := e.aside()
	switch T.Kind(u) {
	case types.KindString:
		owner := e.def("load ptr, ptr " + e.def("getelementptr inbounds "+stringType+", ptr %p, i32 0, i32 2"))
		e.line("call void " + e.rt("cb.string.keep") + "(ptr " + owner + ")")
	case types.KindStruct, types.KindTuple, types.KindArray, types.KindOptional, types.KindResult, types.KindInterface:
		e.parts(u, e.shared, e.keepAt)
	default:
		broken("a copy of a value of the type " + T.String(t) + ", which is not copied")
	}
	e.finish(state, definition{comment: "; takes the counts of a copy of " + article(T.String(t)), name: name, needs: e.doing("copying", t) + " needs", says: says})
	return name
}

// cloneAt makes the bytes at an address, which are those of a value that another place
// holds, a value of its own: a deep copy. A string takes a count, and everything else
// that is owned is copied.
func (e *emitter) cloneAt(at string, t types.Type) {
	T := e.p.Types
	if !T.NeedsDrop(t) {
		return
	}
	if T.IsCopy(t) {
		e.keepAt(at, t)
		return
	}
	e.line("call void " + e.cloning(t) + "(ptr " + at + ")")
}

// cloning returns the name of the function that makes the bytes of a value of a move
// type at an address a value of its own. The function is written when first asked for.
func (e *emitter) cloning(t types.Type) string {
	T := e.p.Types
	u := T.Stored(t)
	if name, ok := e.clones[u]; ok {
		return e.again(name, t)
	}
	name := "@cb.clone." + strconv.Itoa(len(e.clones))
	e.clones[u] = name
	says := e.copies(name, t)
	state := e.aside()
	switch T.Kind(u) {
	case types.KindSlice:
		// A buffer of its own for the elements that are there, and no room for more.
		elem := T.Elem(u)
		v := e.def("load " + sliceType + ", ptr %p")
		data, n := e.part(sliceType, v, 0), e.part(sliceType, v, 1)
		fresh := e.def("call " + sliceType + " " + e.rt("cb.slice.make") + "(i64 " + n + ", i64 " + n + ", i64 " + e.size(elem) + ")")
		made := e.part(sliceType, fresh, 0)
		e.m.Declare("void @llvm.memcpy.p0.p0.i64(ptr, ptr, i64, i1)")
		e.line("call void @llvm.memcpy.p0.p0.i64(ptr " + made + ", ptr " + data + ", i64 " + e.def("mul i64 "+n+", "+e.size(elem)) + ", i1 false)")
		e.line("store " + sliceType + " " + fresh + ", ptr %p")
		if T.NeedsDrop(elem) {
			e.each(made, "0", n, elem, func(at string) {
				e.cloneAt(at, elem)
			})
		}
	case types.KindMap:
		// A map of its own, which gets a copy of every entry.
		kt, vt := T.Key(u), T.Elem(u)
		entry := e.entryType(u)
		old := e.def("load ptr, ptr %p")
		e.line("store ptr null, ptr %p")
		e.line("br i1 " + e.def("icmp eq ptr "+old+", null") + ", label %nothing, label %entries")
		e.mark("entries")
		m := e.def("call ptr " + e.rt("cb.map.own") + "(ptr %p)")
		used := e.def("load i64, ptr " + e.def("getelementptr inbounds "+mapType+", ptr "+old+", i32 0, i32 2"))
		from := e.def("load ptr, ptr " + old)
		i := e.slot("i64")
		e.takes(8)
		key := e.room(kt)
		flag := e.slot("i8")
		e.takes(1)
		e.line("store i64 0, ptr " + i)
		e.line("br label %next")
		e.mark("next")
		pos := e.def("call i64 " + e.rt("cb.map.next") + "(ptr " + old + ", i64 " + e.stride(u) + ", i64 " + e.def("load i64, ptr "+i) + ", i64 " + used + ")")
		e.line("br i1 " + e.def("icmp eq i64 "+pos+", -1") + ", label %nothing, label %one")
		e.mark("one")
		e.move(key, e.def("getelementptr inbounds "+entry+", ptr "+from+", i64 "+pos+", i32 1"), kt)
		e.cloneAt(key, kt)
		found := e.def("call ptr " + e.rt("cb.map.entry") + "(ptr " + m + ", ptr " + e.descriptor(u) + ", ptr " + key + ", ptr " + flag + ")")
		value := e.def("getelementptr inbounds " + entry + ", ptr " + found + ", i32 0, i32 2")
		e.move(value, e.def("getelementptr inbounds "+entry+", ptr "+from+", i64 "+pos+", i32 2"), vt)
		e.cloneAt(value, vt)
		e.line("store i64 " + e.def("add i64 "+pos+", 1") + ", ptr " + i)
		e.line("br label %next")
		e.mark("nothing")
	case types.KindPointer:
		// An allocation of its own for a copy of what the pointer owns. Null is the
		// none of an optional pointer.
		elem := T.Elem(u)
		if link := e.link(u); link >= 0 {
			e.cloneChain(u, link)
			break
		}
		q := e.def("load ptr, ptr %p")
		e.line("br i1 " + e.def("icmp eq ptr "+q+", null") + ", label %nothing, label %owned")
		e.mark("owned")
		size := e.size(elem)
		if T.Size(elem, e.layout) == 0 {
			size = "1"
		}
		box := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + size + ")")
		e.move(box, q, elem)
		e.line("store ptr " + box + ", ptr %p")
		e.cloneAt(box, elem)
		e.line("br label %nothing")
		e.mark("nothing")
	case types.KindStruct, types.KindTuple, types.KindArray, types.KindOptional, types.KindResult, types.KindInterface:
		e.parts(u, T.NeedsDrop, e.cloneAt)
	default:
		broken("a copy of a value of the type " + T.String(t))
	}
	e.finish(state, definition{comment: "; makes the bytes of " + article(T.String(t)) + " a copy that owns what it holds", name: name, needs: e.doing("copying", t) + " needs", says: says})
	return name
}

// cloneChain emits the body of the function that makes a pointer to a node a pointer
// of its own: a node is a struct that holds a pointer to another node in the field
// link (see link). A function that copied the node and, with it, the node its field
// points at would call itself once for each node of a list, and a long list would not
// fit the stack. This one goes down the chain in a loop, in the room of one call.
//
// At each step the place it looks at holds the pointer to a node of the value that is
// cloned. It gives the node an allocation of its own with the same bytes, puts the
// pointer to that in the place, and makes every field but the one it follows a copy
// that owns what it holds. The field it follows is then such a place itself: it still
// holds the pointer of the other value, and the loop goes on there. No code of the
// program runs while a value is cloned, so the order of the copies shows nowhere.
//
// A node with two such fields, as that of a tree, is followed along the last of them:
// the other is cloned as any field is, by a call, to a depth of the height of the tree.
func (e *emitter) cloneChain(u types.Type, link int) {
	T := e.p.Types
	node := T.Elem(u)
	s := T.Stored(node)
	ty := e.ty(s)
	size := e.size(node)
	if T.Size(node, e.layout) == 0 {
		size = "1"
	}
	place := e.slot("ptr")
	e.takes(e.layout.Pointer)
	e.line("store ptr %p, ptr " + place)
	e.line("br label %step")
	e.mark("step")
	at := e.def("load ptr, ptr " + place)
	// Null is the none of an optional pointer, and the end of the chain.
	q := e.def("load ptr, ptr " + at)
	e.line("br i1 " + e.def("icmp eq ptr "+q+", null") + ", label %cloned, label %owned")
	e.mark("owned")
	box := e.def("call ptr " + e.rt("cb.alloc") + "(i64 " + size + ")")
	e.move(box, q, node)
	e.line("store ptr " + box + ", ptr " + at)
	for i := 0; i < T.NumFields(s); i++ {
		if ft := T.Field(s, i).Type; i != link && T.NeedsDrop(ft) {
			e.cloneAt(e.def("getelementptr inbounds "+ty+", ptr "+box+", i32 0, i32 "+strconv.Itoa(i)), ft)
		}
	}
	e.line("store ptr " + e.def("getelementptr inbounds "+ty+", ptr "+box+", i32 0, i32 "+strconv.Itoa(link)) + ", ptr " + place)
	e.line("br label %step")
	e.mark("cloned")
}

// Marks for the sanitizer.
//
// AddressSanitizer stops a program that reads or writes memory it marked as not to be
// touched. It marks what the program freed by itself. A build for it also marks what
// is still allocated and holds no value any longer: the storage of a local whose scope
// ended or that was moved from, and the room of a slice past its length once the
// slice was cut short. A borrow that outlived what it borrowed then stops the program
// where it is used, also when the memory behind it was never given back.
//
// Only the variables and temporaries that have storage of their own in the frame are
// marked: a parameter may live in the frame of the caller.

// storage returns the address and the size of the storage of a local that the marks
// are kept for, or nothing.
func (e *emitter) storage(p mir.Place) (string, string) {
	if p.Global || len(p.Proj) != 0 || !strings.HasPrefix(e.addr[p.Root], "%l") {
		return "", ""
	}
	l := e.f.Locals[p.Root]
	if l.Kind != mir.LocalVar && l.Kind != mir.LocalTemp {
		return "", ""
	}
	if l.Ref {
		return e.addr[p.Root], "8"
	}
	return e.addr[p.Root], e.size(l.Type)
}

// live takes the mark off the storage of a local that is about to be given a value.
func (e *emitter) live(dest mir.Place) {
	if at, size := e.storage(dest); at != "" {
		e.m.Declare("void @__asan_unpoison_memory_region(ptr, i64)")
		e.line("call void @__asan_unpoison_memory_region(ptr " + at + ", i64 " + size + ")")
	}
}

// dead marks the storage of a local that holds no value any longer.
func (e *emitter) dead(local int32) {
	if at, size := e.storage(mir.LocalPlace(local)); at != "" {
		e.m.Declare("void @__asan_poison_memory_region(ptr, i64)")
		e.line("call void @__asan_poison_memory_region(ptr " + at + ", i64 " + size + ")")
	}
}

// leaves returns the locals that a statement leaves without a value: those whose
// storage it ends, and those it moves a value out of.
func leaves(s mir.Stmt) []int32 {
	out := []int32{}
	if s.Kind == mir.StmtEnd {
		out = append(out, s.Locals...)
		return out
	}
	read := []mir.Operand{s.A, s.B}
	read = append(read, s.Args...)
	for _, o := range read {
		if o.Kind != mir.OperandMove || o.Place.Global || len(o.Place.Proj) != 0 {
			continue
		}
		if s.Kind == mir.StmtAssign && !s.Dest.Global && s.Dest.Root == o.Place.Root {
			continue // the statement gave it a value again
		}
		out = append(out, o.Place.Root)
	}
	return out
}

// gives returns the locals that a call takes the value of.
func gives(t mir.Term) []int32 {
	out := []int32{}
	if t.Kind != mir.TermCall && t.Kind != mir.TermCallMethod && t.Kind != mir.TermCallValue {
		return out
	}
	for _, arg := range t.Args {
		o := arg.Value
		if o.Kind != mir.OperandMove || o.Place.Global || len(o.Place.Proj) != 0 {
			continue
		}
		again := false
		for _, d := range t.Dests {
			if !d.Global && d.Root == o.Place.Root {
				again = true // the call gave it a value again
			}
		}
		if !again {
			out = append(out, o.Place.Root)
		}
	}
	return out
}

// given marks, in a build for the sanitizer, the locals whose value a call took over,
// once the call has returned.
func (e *emitter) given(t mir.Term) {
	if !e.opts.Sanitize {
		return
	}
	for _, local := range gives(t) {
		e.dead(local)
	}
}

// left marks what a statement left without a value.
func (e *emitter) left(s mir.Stmt) {
	for _, local := range leaves(s) {
		e.dead(local)
	}
}

// unmark takes every mark off the frame where the function returns: the sanitizer
// clears only the marks it set itself, and the next function to use this part of the
// stack would find ours.
func (e *emitter) unmark() {
	seen := map[int32]bool{}
	clear := func(locals []int32) {
		for _, local := range locals {
			if !seen[local] {
				seen[local] = true
				e.live(mir.LocalPlace(local))
			}
		}
	}
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			clear(leaves(s))
		}
		clear(gives(b.Term))
	}
}

// spare marks, in a build for the sanitizer, the room a slice has past its length:
// as not to be touched when the slice was cut short, and as usable again before the
// slice grows into it.
func (e *emitter) spare(v string, elem types.Type, off bool) {
	if !e.opts.Sanitize {
		return
	}
	data, n, c := e.part(sliceType, v, 0), e.part(sliceType, v, 1), e.part(sliceType, v, 2)
	from := e.def("getelementptr inbounds " + e.ty(elem) + ", ptr " + data + ", i64 " + n)
	bytes := e.def("mul i64 " + e.def("sub i64 "+c+", "+n) + ", " + e.size(elem))
	name := "__asan_unpoison_memory_region"
	if off {
		name = "__asan_poison_memory_region"
	}
	e.m.Declare("void @" + name + "(ptr, i64)")
	e.line("call void @" + name + "(ptr " + from + ", i64 " + bytes + ")")
}

// article puts the name of a type in a comment with its article.
func article(name string) string {
	if name != "" && strings.ContainsRune("aeiouAEIOU", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}
