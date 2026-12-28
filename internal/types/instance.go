package types

import (
	"sort"
	"strings"
)

// Declared types with type parameters, and their instances. A type that is declared
// with type parameters, `type List[T any] struct { ... }`, is a named type that keeps
// them. With type arguments in their place it is an instance: `List[int]` is a named
// type of its own, found again by the declaration and the arguments, so that two
// mentions of `List[int]`, in any package, are one type. The declared type is the
// instance for its own type parameters, which is what `List[T]` means in its
// declaration and in its methods.
//
// An instance is made of what the declaration is made of, with the type arguments in
// place, as soon as the declaration is known. Its methods are those of the declaration
// and are not copied: a lookup finds them there and returns each with the signature
// that the instance gives it (see lookup). That keeps a method which returns a larger
// instance, as `func (l List[T]) Wrap() List[List[T]]` does, from asking for types
// without end. Which function a method of an instance is, the checker says where the
// method is used; the methods that the program reaches are written into the instance
// when the checker is done (see BindMethod), and they are what the passes after the
// checker find.

// MaxDepth is how many types deep a type argument may be written: see Depth. The limit is
// on types that are too large and have an end. A declaration that asks for itself with a
// type argument that grows each time is refused for what it says (see endless.go), and a
// function that does is stopped by this limit.
const MaxDepth = 64

// MaxParts is how many types a type argument may be made of, each counted as often as it
// is written: see Parts. Where each of thirty declarations gives the next one a type
// argument that holds its own twice, as in `type A[T any] struct { next *B[Pair[T, T]]? }`,
// the last is given one that is made of a billion types and is only thirty types deep.
const MaxParts = 10000

// MaxLed is how many instances of one type a declaration with type parameters may lead to
// with these in the type arguments. A declaration that only changes the places of its type
// arguments, as `type P[A, B, C any] struct { x *P[B, C, A]? }` does, comes back to where
// it began. With a second field that changes them in another way it asks for one instance
// for each order of its type arguments: six for three of them, 5040 for seven, and more
// than three million for ten.
const MaxLed = 4000

// MaxKnown is how many instances a program may have whose type arguments hold no type
// parameter, and MaxInstances how many in all.
const MaxKnown = 100000

const MaxInstances = 600000

// maxRow is how many instances are made one inside the other: what one is made of asks for
// the next. A program may lead to a hundred thousand in a row, and each takes several
// kilobytes of the stack, so the ones after these wait for their turn (see expand). They
// are made inside the first one, so this is two at least.
const maxRow = 200

// SetTypeParams says that a named type is declared with type parameters.
func (t *Table) SetTypeParams(named Type, params []Type) {
	first := int32(len(t.elems))
	t.elems = append(t.elems, params...)
	n := t.types[named]
	n.origin, n.first, n.count = named, first, int32(len(params))
	t.types[named] = n
	for _, p := range params {
		t.types[p].over = named
	}
}

// Origin returns the declared type that x is an instance of: x itself for a type that
// is declared with type parameters, and Invalid for every other type.
func (t Table) Origin(x Type) Type {
	if x == Invalid || t.types[x].kind != KindNamed {
		return Invalid
	}
	return t.types[x].origin
}

// IsGeneric reports whether x is a type that is declared with type parameters, as it
// is declared: with its own type parameters for type arguments.
func (t Table) IsGeneric(x Type) bool {
	return x != Invalid && t.types[x].kind == KindNamed && t.types[x].origin == x
}

// TypeArgs returns the type arguments of an instance, and of a type that is declared
// with type parameters those parameters. Any other type has none.
func (t Table) TypeArgs(x Type) []Type {
	args := []Type{}
	if t.Origin(x) == Invalid {
		return args
	}
	n := t.types[x]
	for i := 0; i < int(n.count); i++ {
		args = append(args, t.elems[int(n.first)+i])
	}
	return args
}

// TypeParams returns the type parameters of the declaration that x is an instance of.
func (t Table) TypeParams(x Type) []Type {
	return t.TypeArgs(t.Origin(x))
}

// Instance returns the instance of a type declared with type parameters for a list of
// type arguments, one for each parameter: the same type each time it is asked for with
// the same arguments.
func (t *Table) Instance(origin Type, args []Type) Type {
	n := t.types[origin]
	if n.kind != KindNamed || n.origin != origin || int(n.count) != len(args) {
		return Invalid
	}
	same := true
	ids := []string{}
	for i, arg := range args {
		same = same && t.elems[int(n.first)+i] == arg
		ids = append(ids, id(arg))
	}
	if same {
		return origin
	}
	key := "instance" + id(origin) + "[" + strings.Join(ids, ",") + "]"
	if found, ok := t.interned[key]; ok {
		return found
	}
	first := int32(len(t.elems))
	t.elems = append(t.elems, args...)
	x := t.add(info{kind: KindNamed, name: n.name, decl: n.decl, pkg: n.pkg, origin: origin, first: first, count: int32(len(args)), unexpanded: true, asker: t.making}, key)
	t.insts = append(t.insts, x)
	over := t.overOf(x)
	t.types[x].over = over
	t.led[ledBy{over, origin}]++
	if over == Invalid {
		t.plain++
	}
	t.expand(x)
	t.finish()
	return x
}

// expand gives an instance its underlying type: that of the declaration with the type
// arguments in place. An instance of a declaration that is not known yet waits for it, and
// so does one with a type argument that is not known yet. The type argument may be an
// instance that is being made, as `Tree[int]` is when `type Tree[T any] struct { kids
// List[Tree[T]] }` asks for `List[Tree[int]]`. What waits is made as soon as the type it
// waits for is known (see settled), so none waits when every type of the program is.
//
// What an instance is made of depends on more types than those it waits for: the marks of
// a function type say what other types hold, and which terms a constraint keeps depends on
// what the types it lists are (see hear). An answer may rest on something that is not final
// yet. The instance is then open, and is made again when that is final, so what it is made
// of in the end does not depend on the order of the declarations.
//
// That needs no bound. What is known of a type only grows: not known, known but open, and
// final, and a type goes each way once. An answer that rests on final things alone looks at
// the same things for good, so it is final too, and an instance that asks no other question
// is never made again. One is made again once for each of its questions at most, and in
// whatever order that is done, the same instances are closed at the end: those that can be
// known one after the other. The ones that stay open wait for each other (see settle).
//
// An instance of a declaration that may ask for others without end waits until every type
// is declared (see Endless). One that passes a limit is made of nothing, and is noted for
// the one who reports it (see Deep). Whether one does is said by its own type arguments,
// so the same instances are given up in every order of the declarations.
//
// An instance is mostly asked for while another one is being made, and is then made in the
// middle of that. In a long row of them (see maxRow) the next one is left until the first
// is done, and is made after it. Until then it is like one that waits for its declaration:
// what depends on it waits for it, or is made again.
func (t *Table) expand(x Type) {
	n := t.types[x]
	switch {
	case n.emptied:
		return
	case t.counting:
		return
	case t.types[n.origin].emptied:
		t.empty(x)
		return
	case t.endless[n.origin]:
		t.withheld = append(t.withheld, x)
		return
	}
	if by := t.waitsFor(x); by != Invalid {
		t.waits[by] = append(t.waits[by], x)
		return
	}
	if t.row >= maxRow {
		t.queue = append(t.queue, x)
		return
	}
	if n.unexpanded && t.passes(x) {
		t.empty(x)
		return
	}
	t.row++
	made, left := t.madeOf(x)
	t.types[x].unexpanded = false
	t.give(x, made, left)
	if t.types[x].rest.open {
		t.opened = append(t.opened, x)
	}
	if t.row == 1 {
		for at := 0; at < len(t.queue); at++ {
			t.expand(t.queue[at])
		}
		t.queue = []Type{}
	}
	t.row--
}

// left says what of a type is not final yet: open for anything, and terms for the types
// that it lists, where it is an interface. Which types a type parameter stands for depends
// on the terms of its constraint alone, and those are often final before the methods are:
// what `Less(x T)` is in `[T Ord[T]]` depends on what `T` stands for.
type left struct {
	open  bool
	terms bool
}

// madeOf returns what an instance is made of, its declaration with the type arguments in
// place, and what of that is not final.
func (t *Table) madeOf(x Type) (Type, left) {
	origin := t.types[x].origin
	outer, before := t.making, t.left
	t.making, t.left = x, left{}
	if !t.Final(origin) {
		t.left = left{open: true, terms: t.types[origin].rest.terms}
		t.asks[origin] = append(t.asks[origin], x)
	}
	made := t.Subst(t.types[origin].elem, t.TypeArgs(origin), t.TypeArgs(x))
	found := t.left
	t.making, t.left = outer, before
	return made, found
}

// Shape returns the underlying type of x, and for an instance that waits for one of its
// type arguments what its declaration makes of them. The methods and the terms of an
// interface can be read from that before the instance is made: only what Final says is not
// known may still change.
func (t *Table) Shape(x Type) Type {
	n := t.types[x]
	if n.kind != KindNamed || n.elem != Invalid || n.origin == Invalid || n.origin == x || t.types[n.origin].elem == Invalid {
		return t.Underlying(x)
	}
	made, _ := t.madeOf(x)
	t.finish()
	return t.Underlying(made)
}

// Final reports whether what is known of a type stays as it is: what a named type is made
// of, and what a type parameter stands for. A type without a name is what it is.
func (t Table) Final(x Type) bool {
	n := t.types[x]
	switch n.kind {
	case KindNamed:
		return n.elem != Invalid && !n.rest.open
	case KindParam:
		return n.known && !n.rest.open
	}
	return true
}

// give makes the underlying type of one type that of a named type, and makes what waited
// for that; rest says what of it is not final. A named type whose own is not known yet, or
// is closed later, gives it again when it is.
func (t *Table) give(named Type, from Type, rest left) {
	n := t.types[named]
	takes := Invalid
	if t.types[from].kind == KindNamed {
		takes = from
		rest = left{open: rest.open || !t.Final(from), terms: rest.terms || t.types[from].rest.terms}
	}
	if takes != Invalid && n.takes != takes {
		t.over[from] = append(t.over[from], named)
	}
	under := t.Underlying(from)
	t.changes++
	t.types[named].takes, t.types[named].elem, t.types[named].rest = takes, under, rest
	// A type that is open may be made of something else each time it is made. Only what is
	// known of it for good is told.
	if under != Invalid && (n.elem == Invalid || n.rest.open && !rest.open || n.rest.terms && !rest.terms || !n.rest.open && under != n.elem) {
		t.settled(named)
	}
}

// settled makes what waited for the named type x, of which more is known than before.
// These are the types that take theirs from it and the instances that wait for it.
//
// The instances that asked about x while they were made are made again after that (see
// finish).
func (t *Table) settled(x Type) {
	for _, named := range CopyOf(t.over[x]) {
		if n := t.types[named]; n.takes == x {
			t.give(named, x, left{open: n.draft, terms: n.draft})
		}
	}
	waits := t.waits[x]
	delete(t.waits, x)
	for _, waiting := range waits {
		if t.types[waiting].unexpanded {
			t.expand(waiting)
		}
	}
	t.answer(x)
}

// answer notes that the instances which asked about x are to be made again (see finish).
// One that is closed asked about x before, and found its answer elsewhere.
func (t *Table) answer(x Type) {
	asks := t.asks[x]
	delete(t.asks, x)
	for _, asker := range asks {
		if n := t.types[asker]; n.rest.open && !n.again {
			t.types[asker].again = true
			t.again = append(t.again, asker)
		}
	}
}

// finish makes the instances again that asked about something of which more is known now.
// That waits until no instance is being made: each is then made from what all others are.
// While nothing is held (see Hold) no declaration is left to be read, and what is still
// open is ended.
func (t *Table) finish() {
	if t.making != Invalid || t.finishing {
		return
	}
	t.finishing = true
	t.makeAgain()
	for t.readers == 0 && t.settle() {
	}
	t.finishing = false
}

func (t *Table) makeAgain() {
	for at := 0; at < len(t.again); at++ {
		x := t.again[at]
		t.types[x].again = false
		if n := t.types[x]; n.rest.open && !n.unexpanded {
			t.expand(x)
		}
	}
	t.again = []Type{}
}

// settle ends what waits for itself, and reports whether anything did. A type parameter
// whose set lists an instance that is made of what the type parameter stands for, as in
// `[F Tick[F] | mutating func(F)]`, can ask for an answer that denies itself: whether the
// two forms are one depends on a mark, and the mark on that. Such a type parameter has no
// one underlying type, and holds no function of one form, which is what a set of types that
// are built in different ways has: code that is written over it then does nothing with a
// value that needs the answer.
//
// What is open when nothing can be made again any more is the same in every order of the
// declarations, and so are the questions that are left. All of them are answered at once.
func (t *Table) settle() bool {
	open := []Type{}
	for _, x := range t.opened {
		if n := t.types[x]; n.rest.open && !n.unexpanded && !n.again {
			t.types[x].again = true
			open = append(open, x)
		}
	}
	t.opened = open
	if len(open) == 0 {
		return false
	}
	t.ending = true
	for _, x := range open {
		t.madeOf(x)
	}
	t.ending = false
	ended := inOrder(t.circles)
	clear(t.circles)
	for _, q := range ended {
		if q%2 == 0 {
			t.types[q/2].noCore = true
		} else {
			t.types[q/2].noForm = true
		}
	}
	if len(ended) == 0 {
		// What they wait for was refused, and never is known.
		for _, x := range open {
			t.types[x].again = false
		}
		return false
	}
	for _, x := range open {
		t.again = append(t.again, x)
	}
	t.makeAgain()
	return true
}

// Hold says that declarations are being read: what is open may be known later, and is left
// as it is until Release was called as often. A table is held from the start.
func (t *Table) Hold() {
	t.readers++
}

// Release ends what one call of Hold started.
func (t *Table) Release() {
	t.readers--
	t.finish()
}

// Declaring says that types are being declared, and that one of them may hold itself in
// place until Declared was called as often. A table starts so.
func (t *Table) Declaring() {
	t.circling++
}

// Declared says that no type which was declared since one call of Declaring holds itself in
// place any more: each that did was reported, and is made of nothing.
func (t *Table) Declared() {
	t.circling--
}

// comesBack reports whether a value of type x holds itself in place, or holds a value that
// does. `type Ring Box[Ring]?` is such a type where a `Box[T]` holds a `T`. That is a
// mistake, and it is reported when every type is known, for until then what a type holds may
// not be known. Such a type is in the table by then, and declarations that are read after it
// ask what it is. A question that follows what a value holds would have no end there, so it
// begins with this one, and says of such a type what leads to no second message.
func (t Table) comesBack(x Type) bool {
	return t.circling > 0 && !t.holdsNothing(x) && t.returns(x, map[Type]bool{})
}

// holdsNothing reports whether a value of type x is known to hold no other in place: it is a
// number or a string, or it keeps what it leads to elsewhere, as a slice does.
func (t Table) holdsNothing(x Type) bool {
	n := t.types[x]
	if n.kind == KindNamed {
		n = t.types[n.elem]
	}
	switch n.kind {
	case KindArray, KindOptional, KindResult, KindInterface, KindTuple, KindStruct:
		return false
	}
	return true
}

// returns follows what a value of type x holds in place, for comesBack. In way it notes each
// named type that it met: true for those that lead to x, and false for those that were
// followed to the end. An answer that rests on types that are not final is noted as one (see
// hear).
func (t Table) returns(x Type, way map[Type]bool) bool {
	if t.holdsNothing(x) {
		return false
	}
	n := t.types[x]
	named := n.kind == KindNamed
	if named {
		if leads, met := way[x]; met {
			return leads
		}
		way[x] = true
		n = t.types[n.elem]
	}
	found := false
	switch n.kind {
	case KindArray, KindOptional:
		found = t.returns(n.elem, way)
	case KindResult:
		found = t.returns(n.elem, way) || t.returns(n.key, way)
	case KindInterface, KindTuple:
		for i := 0; i < int(n.count) && !found; i++ {
			found = t.returns(t.elems[int(n.first)+i], way)
		}
	case KindStruct:
		for i := 0; i < int(n.count) && !found; i++ {
			// A field of a view holds in place what is a view itself, or is made of views.
			// What it borrows lies elsewhere, and no copy type leads back to a view. Lent
			// would ask this question again.
			if f := t.fields[int(n.first)+i]; !n.view || t.HoldsBorrow(f.Type) {
				found = t.returns(f.Type, way)
			}
		}
	}
	if named && !found {
		way[x] = false
	}
	if named && found && t.hears && t.types[x].rest.open {
		t.met[int(x)] = true
	}
	return found
}

// Settle ends what waits for itself while the table is held, and reports whether anything
// did (see settle).
func (t *Table) Settle() bool {
	return t.settle()
}

// Open returns how many instances are open.
func (t Table) Open() int {
	seen := map[Type]bool{}
	for _, x := range t.opened {
		if t.types[x].rest.open {
			seen[x] = true
		}
	}
	return len(seen)
}

// MethodsDeclared says that every method of the program is declared. Until then a type
// without a cleanup method may get one, and what a type with such a method is, is no longer
// what it is built as (see Core): an answer that rests on there being none is not final.
func (t *Table) MethodsDeclared() {
	t.methodsKnown = true
	t.answer(Invalid)
	t.finish()
}

// marks returns what an instance that is being made has to know of a parameter of a
// function type which its declaration writes with the type from, and which has the type to
// in the instance: the answers of ReadsFor and WholeFor.
func (t *Table) marks(from Type, mode Mode, to Type) (reads bool, whole bool) {
	t.hear()
	reads, whole = t.ReadsFor(from, mode, to), t.WholeFor(from, mode, to)
	t.heard()
	return reads, whole
}

// kept returns the terms of a constraint that is a part of the instance being made without
// those that say nothing new.
func (t *Table) kept(terms []Term) []Term {
	t.hear()
	terms = t.Normalize(terms)
	if t.heard() {
		t.left.terms = true
	}
	return terms
}

// hear begins a question that an instance which is being made asks, and heard ends it.
// Whatever answers the question notes each thing it looks at that is not final: in met the
// types and the type parameters, and Invalid for the methods that may be declared still. It
// says of an open type no more than what is known of it for good, which kind of type it is.
// Where two types are compared and one is open, they count as different, so that an answer
// depends on what is final and on nothing that may change. In through it notes what was
// asked of a type parameter: twice its number for its underlying type, and one more for the
// function that it holds.
func (t *Table) hear() {
	t.hears = t.making != Invalid
}

// heard reports whether the answer may change. The instance that is being made is noted
// with everything that it waits for.
func (t *Table) heard() bool {
	t.hears = false
	if len(t.met) == 0 {
		clear(t.through)
		return false
	}
	t.left.open = true
	for _, x := range inOrder(t.met) {
		if asks := t.asks[Type(x)]; len(asks) == 0 || asks[len(asks)-1] != t.making {
			t.asks[Type(x)] = append(t.asks[Type(x)], t.making)
		}
	}
	if t.ending {
		for _, q := range inOrder(t.through) {
			t.circles[q] = true
		}
	}
	clear(t.met)
	clear(t.through)
	return true
}

// inOrder lists what a set has, the smallest first.
func inOrder(set map[int]bool) []int {
	all := []int{}
	for x := range set {
		all = append(all, x)
	}
	sort.Ints(all)
	return all
}

// Ask begins a question that the checker asks of the table, and Answered ends it: it
// reports whether the answer is final.
func (t *Table) Ask() {
	t.hears = true
}

// Answered ends what Ask began.
func (t *Table) Answered() bool {
	final := len(t.met) == 0
	t.hears = false
	clear(t.met)
	clear(t.through)
	return final
}

// doubts reports whether a type that is compared with another one is open, and notes it.
func (t Table) doubts(x Type) bool {
	if !t.hears || t.Final(x) {
		return false
	}
	t.met[int(x)] = true
	return true
}

// constraintOf returns the constraint of a type parameter for a question about the types
// that it lists, or Invalid while they are not final.
func (t Table) constraintOf(param Type) Type {
	n := t.types[param]
	if !t.hears {
		return n.elem
	}
	if !n.known || n.rest.open {
		t.met[int(param)] = true
		return Invalid
	}
	if c := t.types[n.elem]; c.kind == KindNamed && (c.elem == Invalid || c.rest.terms) {
		t.met[int(n.elem)] = true
		return Invalid
	}
	return n.elem
}

// waitsFor returns the named type that an instance waits for, or Invalid for one that
// can be made: the declaration it is an instance of, or a type argument.
func (t Table) waitsFor(x Type) Type {
	n := t.types[x]
	if t.types[n.origin].elem == Invalid {
		return n.origin
	}
	for i := 0; i < int(n.count); i++ {
		if by := t.unsettled(t.elems[int(n.first)+i]); by != Invalid {
			return by
		}
	}
	return Invalid
}

// DeclaredOver returns the named type that a named type is declared over. For an instance that is the one that its
// declaration names, in which the type parameters of the declaration stand for themselves. Invalid is returned for a type
// that is declared as anything else.
func (t Table) DeclaredOver(x Type) Type {
	if x == Invalid || t.types[x].kind != KindNamed {
		return Invalid
	}
	if origin := t.types[x].origin; t.types[x].takes == Invalid && origin != Invalid {
		return t.types[origin].takes
	}
	return t.types[x].takes
}

// RestsOn returns the type that has to be known before x is, for a type that has no
// underlying type yet: the one that it is declared over, or the one that an instance waits
// for. Each leads to the next in one way, so the way from a type that waits for itself comes
// back to that type. Invalid is returned for a type that waits for none.
func (t Table) RestsOn(x Type) Type {
	n := t.types[x]
	switch {
	case n.kind != KindNamed || n.elem != Invalid:
		return Invalid
	case n.unexpanded:
		return t.waitsFor(x)
	}
	return n.takes
}

// unsettled returns what has to be known first of a type argument, or Invalid where
// nothing has: the type itself while it has no underlying type, and the declared type that
// an optional holds. For an instance its declaration is enough there, so none waits for
// itself where a type is declared as an optional of it, as `type Chain Link[Chain]?` is.
func (t Table) unsettled(x Type) Type {
	n := t.types[x]
	if n.kind == KindNamed {
		if n.elem == Invalid {
			return x
		}
		n = t.types[n.elem]
	}
	if n.kind != KindOptional || t.types[n.elem].kind != KindNamed || t.declaredAs(n.elem) != Invalid {
		return Invalid
	}
	if o := t.types[n.elem].origin; o != Invalid {
		return o
	}
	return n.elem
}

// declaredAs returns the underlying type of a type, and for an instance that is not made
// yet the one of its declaration, which says what kind of type it will be.
func (t Table) declaredAs(x Type) Type {
	u := t.Underlying(x)
	if o := t.types[x].origin; u == Invalid && o != Invalid {
		return t.types[o].elem
	}
	return u
}

// NumInstances returns how many instances the table holds. They are numbered in the
// order they were first asked for.
func (t Table) NumInstances() int {
	return len(t.insts)
}

// InstanceAt returns an instance by its number.
func (t Table) InstanceAt(i int) Type {
	return t.insts[i]
}

// overOf returns the declaration whose type parameters the type arguments of an instance
// hold. The parameters of a function have no such declaration, and the first of them
// stands for it. It returns Invalid where the type arguments hold none.
func (t Table) overOf(x Type) Type {
	if !t.Mentions(x) {
		return Invalid
	}
	if by := t.making; by != Invalid {
		// What it asks for is made of its own type arguments.
		return t.types[by].over
	}
	first := Invalid
	for _, p := range t.paramsIn(x) {
		if first == Invalid || p < first {
			first = p
		}
	}
	if over := t.types[first].over; over != Invalid {
		return over
	}
	return first
}

// ledBy is what instances are counted for: the declaration whose type parameters their type
// arguments hold, or Invalid, and the declaration that they are instances of.
type ledBy struct {
	over   Type
	origin Type
}

// passes reports whether an instance passes a limit, and notes one that does: a type
// argument of it is too large (see Beyond), or there are too many instances. That a number
// is passed says the same in every order of the declarations, since the instances are the
// same. Which instance passes it does not, so one is noted for each declaration that leads
// to too many, and the others are given up with it (see TooMany). A program in which one
// was noted is refused, and few more are made then.
func (t *Table) passes(x Type) bool {
	n := t.types[x]
	for i := 0; i < int(n.count); i++ {
		if t.Beyond(t.elems[int(n.first)+i]) {
			t.deep = append(t.deep, x)
			return true
		}
	}
	many := n.over != Invalid && t.led[ledBy{n.over, n.origin}] > MaxLed || n.over == Invalid && t.plain > MaxKnown
	all := len(t.insts) > t.most
	if many && !t.noted[n.over] || all && len(t.noted) == 0 {
		t.noted[n.over] = true
		t.most = min(t.most, len(t.insts)+MaxLed)
		t.deep = append(t.deep, x)
	}
	return many || all
}

// TooMany returns the way to too many instances of one type, from the first declaration in
// the alphabet that leads to so many: an instance that this one is written with, and after
// it each the one that the one before it asks for. The list is empty when there is no such
// declaration, or when it cannot be found with few instances more. They are counted again
// for each declaration, the shortest ways first, so what is returned does not depend on the
// order of the declarations.
func (t *Table) TooMany() []Type {
	t.counting = true
	first, most := len(t.insts), len(t.insts)+10*MaxLed
	way := []Type{}
	for _, named := range t.byName() {
		if way = t.tooManyOf(named, most); len(way) > 0 || len(t.insts) > most {
			break
		}
	}
	t.counting = false
	for _, x := range CopyOf(t.insts[first:]) {
		t.empty(x)
	}
	t.finish()
	return way
}

// tooManyOf is TooMany for one declaration. An instance that was given up, or that is asked
// for here first, is not made: only what it would ask for is found.
func (t *Table) tooManyOf(named Type, most int) []Type {
	by, count := map[Type]Type{named: Invalid}, map[Type]int{}
	list := []Type{named}
	for at := 0; at < len(list) && len(t.insts) <= most; at++ {
		x := list[at]
		asks := t.AsksFor(x)
		if n := t.types[x]; x != named && (n.emptied || n.unexpanded) {
			made, _ := t.madeOf(x)
			asks = t.instancesIn(made)
		}
		for _, y := range asks {
			if _, met := by[y]; met || !t.Mentions(y) {
				continue
			}
			by[y] = x
			list = append(list, y)
			origin := t.types[y].origin
			count[origin]++
			if count[origin] <= MaxLed {
				continue
			}
			up, way := []Type{}, []Type{}
			for z := y; z != named; z = by[z] {
				up = append(up, z)
			}
			for i := len(up) - 1; i >= 0; i-- {
				way = append(way, up[i])
			}
			return way
		}
	}
	return []Type{}
}

// Deep returns the first instance that passed a limit and was not told of yet: it has a
// type argument that is too large (see Beyond), or too many were asked for on the way to
// it. It is made of nothing. Deep returns Invalid when there is none.
func (t Table) Deep() Type {
	if len(t.deep) == 0 {
		return Invalid
	}
	return t.deep[0]
}

// NextDeep passes over the instance that Deep returns: whoever asked for it was told.
func (t *Table) NextDeep() {
	if len(t.deep) > 0 {
		t.deep = CopyOf(t.deep[1:])
	}
}

// AllDeep returns every instance that Deep has still to return, and passes over them.
func (t *Table) AllDeep() []Type {
	list := t.deep
	t.deep = []Type{}
	return list
}

// AskedAfter returns the instances that led to x, each asked for by what the one before
// it is made of, and x at the end. The first is one that the program asked for itself.
func (t Table) AskedAfter(x Type) []Type {
	up := []Type{}
	for at := x; at != Invalid; at = t.types[at].asker {
		up = append(up, at)
	}
	list := []Type{}
	for i := len(up) - 1; i >= 0; i-- {
		list = append(list, up[i])
	}
	return list
}

// Asker returns the instance that was the first to ask for x, or Invalid where the program
// did.
func (t Table) Asker(x Type) Type {
	return t.types[x].asker
}

// AsksFor returns the instances that a type with a name is made with, each once.
func (t Table) AsksFor(x Type) []Type {
	return t.instancesIn(t.Underlying(x))
}

// GivenUp reports whether a type is made of nothing since a mistake was reported that
// keeps it from being made, takes what it is made of from such a type, or is a pointer, an
// optional or a container of one. What a program does with a value of it says nothing more
// about the program.
func (t Table) GivenUp(x Type) bool {
	if !t.gaveUp || x == Invalid {
		return false
	}
	n := t.types[x]
	switch n.kind {
	case KindNamed:
		// An instance is made of what its declaration takes. One that is held back is of
		// a declaration that has a mistake, or that leads to one that has.
		return n.emptied || n.unexpanded && t.endless[n.origin] || t.GivenUp(n.takes) || n.origin != x && t.GivenUp(n.origin)
	case KindPointer, KindShared, KindChan, KindRaw, KindOptional, KindArray, KindSlice:
		return t.GivenUp(n.elem)
	case KindMap, KindResult:
		return t.GivenUp(n.elem) || t.GivenUp(n.key)
	}
	return false
}

// EmbedsGivenUp reports whether a type has an embedded field, at any depth, whose type was
// given up. Which names are promoted from it is not known.
func (t Table) EmbedsGivenUp(x Type) bool {
	return t.gaveUp && t.embedsGivenUp(x, map[Type]bool{})
}

func (t Table) embedsGivenUp(x Type, seen map[Type]bool) bool {
	if seen[x] {
		return false
	}
	seen[x] = true
	for i := 0; i < t.NumFields(x); i++ {
		if f := t.Field(x, i); f.Embedded && (t.GivenUp(f.Type) || t.embedsGivenUp(f.Type, seen)) {
			return true
		}
	}
	return false
}

// ShowAs makes String write each of the type parameters in params under the name at
// the same place in names, until ShowAsDeclared is called. The receiver of a method
// may name the type parameters of its type as it likes, and a message on the method
// names them as the method does.
func (t *Table) ShowAs(params []Type, names []string) {
	t.shownFor, t.shownAs = params, names
}

// ShowAsDeclared ends what ShowAs started: every type parameter is written under the
// name of its declaration again.
func (t *Table) ShowAsDeclared() {
	t.shownFor, t.shownAs = []Type{}, []string{}
}

// Blank makes an instance one that is made of nothing: the one who reported that it
// cannot be made says so, and no later pass then follows what it would have held.
func (t *Table) Blank(x Type) {
	if t.types[x].kind != KindNamed || t.types[x].origin == Invalid || t.types[x].origin == x {
		return
	}
	t.empty(x)
	t.finish()
}

// empty is Blank for a declaration with type parameters too, and leaves what is to be made
// again since then to the caller. An interface stays one, without methods and terms: what
// embeds it is read as it was, and does not list a type then.
func (t *Table) empty(x Type) {
	if t.types[x].emptied {
		return
	}
	nothing := t.Struct([]Field{})
	if t.types[t.declaredAs(x)].kind == KindInterface {
		nothing = t.Interface([]IMethod{}, []Type{})
	}
	t.gaveUp, t.types[x].unexpanded, t.types[x].emptied = true, false, true
	t.give(x, nothing, left{})
}

// Expanded reports whether a named type has its underlying type: an instance does not
// while it waits for another type (see expand).
func (t Table) Expanded(x Type) bool {
	return x != Invalid && !t.types[x].unexpanded
}

// BindMethod writes a method into an instance, with the signature and the function
// that the instance has for it. The methods written this way are the ones that the
// table has for the instance once the checker is done (see Renumbered).
func (t *Table) BindMethod(x Type, m Method) {
	if t.types[x].kind != KindNamed || t.types[x].origin == Invalid || t.types[x].origin == x {
		return
	}
	m = nameOnly(m)
	for i := t.types[x].methods; i >= 0; i = t.methods[i].next {
		if t.methods[i].Name == m.Name {
			t.methods[i].Func, t.methods[i].Sig = m.Func, m.Sig
			return
		}
	}
	m.Generic = false
	t.AddMethod(x, m)
}

// declared returns the named type whose list of methods is the one of x: for an
// instance, while the checker works, the declaration it is an instance of.
func (t Table) declared(x Type) Type {
	if o := t.types[x].origin; o != Invalid && !t.backend {
		return o
	}
	return x
}
