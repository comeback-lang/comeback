package types

import "sort"

// This file holds what generic code adds to the table: the type parameter, the
// constraint with its type set, substitution, and the question whether a type argument
// satisfies a constraint.

// Term is one term of a constraint: a type, or with Tilde every type whose underlying
// type it is.
type Term struct {
	Type  Type
	Tilde bool
}

// What a constraint says beyond its methods and its terms.
const (
	// ConsComparable is set for `comparable` and for an interface that embeds it: the
	// types of the set can be compared with `==`.
	ConsComparable uint8 = 1 << iota
	// ConsCopyable is set for `copyable` and for an interface that embeds it: the types
	// of the set are copy types.
	ConsCopyable
	// ConsCloneable is set for `cloneable` and for an interface that embeds it: the
	// types of the set are those `clone` accepts that hold no raw pointer (ruling of
	// 2026-12-17), so that a slice, a map or a struct of such a type is cloned too.
	ConsCloneable
	// ConsOnly is set for an interface that is a constraint and nothing else: it has a
	// `~T` term, or it embeds a predeclared constraint or another interface that is a
	// constraint only. No value has such a type.
	ConsOnly
	// ConsReturnable is set for `returnable`: what a function may return. Every type is
	// in the set, and every result type with them, which no other constraint admits.
	// A value of a type parameter with this constraint may hold an error that nothing
	// has handled (MayCarryError). The constraint stands alone: no interface joins it
	// with methods, with terms or with another predeclared constraint.
	ConsReturnable
	// ConsUnshared is set for `unshared` and for an interface that embeds it: the set also
	// has the types whose values one goroutine at a time may reach (OfOneGoroutine), which
	// no other constraint admits.
	ConsUnshared
)

// Constraint returns an interface type with all that a constraint may say: the methods
// it asks for, the terms of its type set in the order they are written, and the flags
// above. Without a `~T` term and without flags it is the type that Interface returns
// for the same methods and members, so that a closed union is one type whether it
// stands for a value or for a set of types. An interface without terms admits every
// type that has its methods and what its flags ask.
func (t *Table) Constraint(methods []IMethod, terms []Term, flags uint8) Type {
	sorted := make([]IMethod, len(methods))
	copy(sorted, methods)
	sort.Slice(sorted, func(i int, j int) bool {
		if sorted[i].Name != sorted[j].Name {
			return sorted[i].Name < sorted[j].Name
		}
		// One spelling from two packages: two names that are not exported.
		return sorted[i].Pkg < sorted[j].Pkg
	})
	ids := []int{}
	tilde := false
	for _, m := range terms {
		n := int(m.Type) * 2
		if m.Tilde {
			n++
			tilde = true
		}
		ids = append(ids, n)
	}
	sort.Ints(ids)
	if tilde || flags != 0 {
		// Such an interface is a constraint and nothing else, whoever builds it.
		flags |= ConsOnly
	}
	key := "interface{"
	for _, m := range sorted {
		key += m.Name + owner(m.Name, m.Pkg) + " " + id(m.Sig) + ";"
		if m.Mode != ModeDefault {
			key += "mode" + id(Type(m.Mode)) + ";"
		}
		if m.Whole {
			key += "var;"
		}
	}
	for _, n := range ids {
		key += "|"
		if n%2 == 1 {
			key += "~"
		}
		key += id(Type(n / 2))
	}
	if flags != 0 {
		key += "#" + id(Type(flags))
	}
	key += "}"
	if found, ok := t.interned[key]; ok {
		return found
	}
	n := info{kind: KindInterface, cflags: flags}
	n.first = int32(len(t.elems))
	n.count = int32(len(terms))
	for _, m := range terms {
		t.elems = append(t.elems, m.Type)
	}
	if tilde {
		n.tildes = int32(len(t.tildes)) + 1
		for _, m := range terms {
			t.tildes = append(t.tildes, m.Tilde)
		}
	}
	n.mfirst = int32(len(t.imethods))
	n.mcount = int32(len(sorted))
	t.imethods = append(t.imethods, sorted...)
	return t.add(n, key)
}

// ConstraintFlags returns what an interface says as a constraint beyond its methods and
// its terms.
func (t Table) ConstraintFlags(x Type) uint8 {
	n := t.types[t.Underlying(x)]
	if n.kind != KindInterface {
		return 0
	}
	return n.cflags
}

// IsConstraintOnly reports whether x is an interface that only a constraint may name:
// no value has it as its type.
func (t Table) IsConstraintOnly(x Type) bool {
	return t.ConstraintFlags(x)&ConsOnly != 0
}

// NumTerms returns the number of terms an interface lists. For a closed union they are
// its members.
func (t Table) NumTerms(x Type) int {
	return t.NumMembers(x)
}

// TermAt returns one term of an interface, in the order they are written.
func (t Table) TermAt(x Type, i int) Term {
	n := t.types[t.Underlying(x)]
	term := Term{Type: t.elems[int(n.first)+i]}
	if n.tildes != 0 {
		term.Tilde = t.tildes[int(n.tildes)-1+i]
	}
	return term
}

// Terms returns the terms an interface lists.
func (t Table) Terms(x Type) []Term {
	terms := []Term{}
	for i := 0; i < t.NumTerms(x); i++ {
		terms = append(terms, t.TermAt(x, i))
	}
	return terms
}

// NewParam adds a type parameter. Every declaration of one is a type of its own, never
// interned: two parameters named `T` are two types. Its constraint is set once it is
// resolved; until then the parameter is treated as one that `any` constrains.
func (t *Table) NewParam(name string, decl int32) Type {
	return t.add(info{kind: KindParam, name: name, decl: decl}, "")
}

// SetConstraint gives a type parameter its constraint, an interface type, or Invalid for
// one that was refused.
//
// What a type parameter stands for decides what an instance over it is made of (see
// ReadsFor and WholeFor), and a list may name a parameter before it says what the
// parameter stands for, as `[G Fn[F], F Tock? | Tick?]` does. The instances that asked are
// made again: the order of a list changes nothing.
func (t *Table) SetConstraint(param Type, constraint Type) {
	t.changes++
	t.types[param].elem, t.types[param].known, t.types[param].rest = constraint, true, left{}
	t.answer(param)
	t.finish()
}

// DraftConstraint is SetConstraint for a constraint that is read again (see SetDraft).
func (t *Table) DraftConstraint(param Type, constraint Type) {
	t.changes++
	t.types[param].elem, t.types[param].known, t.types[param].rest = constraint, true, left{open: true, terms: true}
}

// IsParam reports whether x is a type parameter.
func (t Table) IsParam(x Type) bool {
	return t.types[x].kind == KindParam
}

// ParamConstraint returns the constraint of a type parameter: an interface type, or
// Invalid when it is not known.
func (t Table) ParamConstraint(param Type) Type {
	n := t.types[param]
	if n.kind != KindParam {
		return Invalid
	}
	return n.elem
}

// Mentions reports whether a type parameter appears in x: x is one, or is made of one.
// The methods and the fields of a declared type are not looked into: a declared type
// that is no instance mentions none.
func (t Table) Mentions(x Type) bool {
	n := t.types[x]
	switch n.kind {
	case KindParam:
		return true
	case KindArray, KindSlice, KindPointer, KindShared, KindChan, KindOptional, KindRaw, KindBorrow:
		return t.Mentions(n.elem)
	case KindMap, KindResult:
		return t.Mentions(n.elem) || t.Mentions(n.key)
	case KindFunc, KindTuple, KindInterface, KindStruct, KindNamed:
		if n.kind == KindNamed && n.origin == Invalid {
			return false
		}
		// Each may be made of another in several places, and that one of a third.
		does, found := t.mentioned[x]
		if !found {
			does = t.mentions(x)
			t.mentioned[x] = does
		}
		return does
	}
	return false
}

// mentions is Mentions for a type that is made of several others.
func (t Table) mentions(x Type) bool {
	n := t.types[x]
	switch n.kind {
	case KindFunc:
		if t.Mentions(n.results) {
			return true
		}
		for i := 0; i < int(n.count); i++ {
			if t.Mentions(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.Mentions(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindInterface:
		for i := 0; i < int(n.count); i++ {
			if t.Mentions(t.elems[int(n.first)+i]) {
				return true
			}
		}
		for i := 0; i < int(n.mcount); i++ {
			if t.Mentions(t.imethods[int(n.mfirst)+i].Sig) {
				return true
			}
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if t.Mentions(t.fields[int(n.first)+i].Type) {
				return true
			}
		}
	case KindNamed:
		// An instance mentions what its type arguments mention, and a type declared
		// with type parameters those parameters.
		for i := 0; i < int(n.count); i++ {
			if t.Mentions(t.elems[int(n.first)+i]) {
				return true
			}
		}
	}
	return false
}

// writtenAs is how large a type is as it is written: how many types deep, and how many types
// it is made of.
type writtenAs struct {
	deep  int
	parts int
}

// Depth returns how many types deep x is written: 1 for a type with a name or a basic
// type, and one more than the deepest type it is made of for any other. It is what the
// limit on type arguments measures.
func (t Table) Depth(x Type) int {
	return t.writtenAs(x).deep
}

// Parts returns how many types x is made of, itself among them, each counted as often as
// it is written: 1 for a type with a name or a basic type, and 3 for `map[int]string`.
// What is more than the limit on type arguments is not counted to its end.
func (t Table) Parts(x Type) int {
	return t.writtenAs(x).parts
}

// Beyond reports whether x passes the limit on type arguments: it is more than MaxDepth
// types deep, or made of more than MaxParts types.
func (t Table) Beyond(x Type) bool {
	w := t.writtenAs(x)
	return w.deep > MaxDepth || w.parts > MaxParts
}

// writtenAs measures x. A type may hold another in several places, and that one another:
// what was found of a type is kept.
func (t Table) writtenAs(x Type) writtenAs {
	if w, found := t.written[x]; found {
		return w
	}
	w := t.measure(x)
	w.parts = min(w.parts, 2*MaxParts)
	t.written[x] = w
	return w
}

func (t Table) measure(x Type) writtenAs {
	w := writtenAs{}
	for _, part := range t.writtenWith(x) {
		of := t.writtenAs(part)
		w.deep, w.parts = max(w.deep, of.deep), min(w.parts+of.parts, 2*MaxParts)
	}
	if t.types[x].kind == KindTuple {
		// A list of results is no type of its own.
		return w
	}
	return writtenAs{deep: w.deep + 1, parts: w.parts + 1}
}

// writtenWith returns the types that x is written with, each as often as it is written:
// what Subst puts together again.
func (t Table) writtenWith(x Type) []Type {
	n := t.types[x]
	held := []Type{}
	switch n.kind {
	case KindArray, KindSlice, KindPointer, KindShared, KindChan, KindOptional, KindRaw, KindBorrow:
		held = append(held, n.elem)
	case KindMap, KindResult:
		held = append(held, n.elem, n.key)
	case KindFunc:
		if n.mutating {
			return t.writtenWith(n.plain)
		}
		held = append(held, n.results)
		for i := 0; i < int(n.count); i++ {
			held = append(held, t.elems[int(n.first)+i])
		}
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			held = append(held, t.elems[int(n.first)+i])
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			held = append(held, t.fields[int(n.first)+i].Type)
		}
	case KindInterface:
		// An interface written in place is made of what its members and the
		// signatures of its methods name, as a struct is made of its fields.
		for i := 0; i < int(n.count); i++ {
			held = append(held, t.elems[int(n.first)+i])
		}
		for i := 0; i < int(n.mcount); i++ {
			held = append(held, t.imethods[int(n.mfirst)+i].Sig)
		}
	case KindNamed:
		// An instance is as deep as its type arguments, and one more.
		if n.origin != Invalid {
			for i := 0; i < int(n.count); i++ {
				held = append(held, t.elems[int(n.first)+i])
			}
		}
	}
	return held
}

// Subst returns x with every type parameter of params replaced by the type argument at
// the same position of args. A type that mentions none of the parameters is returned
// as it is.
func (t *Table) Subst(x Type, params []Type, args []Type) Type {
	return t.remake(x, params, args, false)
}

// Unmarked returns x without the mark of Reading on any function type that it is, or
// that it is made with: the type as a program writes it. Two types that are written
// alike and differ in such marks only have one unmarked type, which is how they are
// told to be written alike.
func (t *Table) Unmarked(x Type) Type {
	return t.remake(x, []Type{}, []Type{}, true)
}

// remake builds x again from its parts, with every type parameter of params replaced
// by the type argument at the same position of args, or, where plainly is set, with
// nothing replaced and without the marks of Reading. It is the one place that knows
// how a type is put together from others.
func (t *Table) remake(x Type, params []Type, args []Type, plainly bool) Type {
	if plainly && !t.HoldsReading(x) {
		return x
	}
	if !plainly && (len(params) == 0 || !t.Mentions(x)) {
		return x
	}
	n := t.types[x]
	switch n.kind {
	case KindParam:
		for i, p := range params {
			if p == x && i < len(args) {
				return args[i]
			}
		}
		return x
	case KindArray:
		return t.Array(t.remake(n.elem, params, args, plainly), n.length)
	case KindSlice:
		return t.Slice(t.remake(n.elem, params, args, plainly))
	case KindPointer:
		return t.Pointer(t.remake(n.elem, params, args, plainly))
	case KindShared:
		return t.Shared(t.remake(n.elem, params, args, plainly))
	case KindChan:
		return t.Chan(t.remake(n.elem, params, args, plainly), n.dir)
	case KindRaw:
		elem := t.remake(n.elem, params, args, plainly)
		if n.code {
			return t.CFunc(elem)
		}
		return t.Raw(elem)
	case KindOptional:
		return t.Optional(t.remake(n.elem, params, args, plainly))
	case KindMap:
		return t.Map(t.remake(n.key, params, args, plainly), t.remake(n.elem, params, args, plainly))
	case KindResult:
		return t.Result(t.remake(n.elem, params, args, plainly), t.remake(n.key, params, args, plainly))
	case KindTuple:
		elems := []Type{}
		for i := 0; i < int(n.count); i++ {
			elems = append(elems, t.remake(t.elems[int(n.first)+i], params, args, plainly))
		}
		return t.Tuple(elems)
	case KindFunc:
		if n.mutating {
			return t.marked(n, t.remake(n.plain, params, args, plainly))
		}
		elems, modes, wholes, reads := []Type{}, []Mode{}, []bool{}, []bool{}
		for i := 0; i < int(n.count); i++ {
			from := t.elems[int(n.first)+i]
			to := t.remake(from, params, args, plainly)
			elems = append(elems, to)
			modes = append(modes, t.ParamMode(x, i))
			read, whole := false, false
			if !plainly {
				read, whole = t.marks(from, t.ParamMode(x, i), to)
			}
			wholes = append(wholes, t.ParamWhole(x, i) || whole)
			reads = append(reads, !plainly && t.ParamReads(x, i) || read)
		}
		made := t.Reading(t.Func(elems, modes, wholes, n.variadic, t.remake(n.results, params, args, plainly)), reads)
		if clause, ok := t.Clause(x); ok {
			// What the function returns borrows whatever the type arguments are.
			made = t.Borrowing(made, clause)
		}
		if n.dots {
			made = t.WithDots(made)
		}
		return made
	case KindStruct:
		if n.room {
			return t.Room(t.remake(t.fields[n.first].Type, params, args, plainly))
		}
		if n.cell {
			return t.Cell(t.remake(t.fields[n.first].Type, params, args, plainly))
		}
		fields := []Field{}
		for i := 0; i < int(n.count); i++ {
			f := t.fields[int(n.first)+i]
			f.Type = t.remake(f.Type, params, args, plainly)
			fields = append(fields, f)
		}
		return t.fielded(fields, n.view, n.filled, n.partial)
	case KindNamed:
		if n.origin == Invalid {
			return x
		}
		made := []Type{}
		for i := 0; i < int(n.count); i++ {
			made = append(made, t.remake(t.elems[int(n.first)+i], params, args, plainly))
		}
		return t.Instance(n.origin, made)
	case KindInterface:
		methods := []IMethod{}
		for i := 0; i < int(n.mcount); i++ {
			m := t.imethods[int(n.mfirst)+i]
			m.Sig = t.remake(m.Sig, params, args, plainly)
			methods = append(methods, m)
		}
		terms := []Term{}
		for i := 0; i < int(n.count); i++ {
			term := t.TermAt(x, i)
			term.Type = t.remake(term.Type, params, args, plainly)
			terms = append(terms, term)
		}
		if n.cflags&ConsOnly != 0 {
			// Two terms may have become one type. A closed union, a type for values,
			// keeps its members as they are written: one that lists a type twice is
			// no type, and whoever makes the instance says so.
			terms = t.kept(terms)
		}
		return t.Constraint(methods, terms, n.cflags)
	}
	return x
}

// ReadsFor reports whether a parameter in the default mode that the template declares
// with the type from is lent for reading only once from has become the type to: a
// function type that may change what it captured, or an optional of one. Lending a
// value of such a type to a parameter of that type means that the function may call
// it. Code that is written over type parameters calls a value only where its type is
// known to be a function there, and lends one to be called only where it is known to
// hold a `mutating func`; what it does with any other value it may do through a place
// that is only read. So the parameter keeps what the template was checked for.
//
// The rule asks two things. The template did not take from for a function or for
// something that holds a `mutating func`: a type parameter without such a core type,
// or an optional of one. And to holds a `mutating func`, also when to is itself a type
// parameter whose core type says so, as in an instance that one template asks of
// another. Asked this way the answer does not depend on the number of steps in which
// the type arguments arrive: `func(B)` made `func(A?)` and then `func(Step?)` carries
// the mark that `func(B)` made `func(Step?)` at once carries.
func (t Table) ReadsFor(from Type, mode Mode, to Type) bool {
	if mode != ModeDefault || !t.Mentions(from) || t.Under(from) == KindFunc || t.HoldsMutating(from) {
		return false
	}
	return t.HoldsMutating(to)
}

// WholeFor reports whether a parameter declared `inout T`, for a type parameter T,
// lends the caller's variable when T stands for the type to. In generic code `inout T`
// is the caller's variable, which the function may give another value; for a slice
// type that is what `inout var` says, where `inout` alone lends a window. A type
// parameter whose type set is made of slices keeps the two forms slices have, and as a
// type argument it is a slice type: `inout T` with such a parameter for T is whole.
//
// The same holds for an interface type: `inout` alone lends the caller's value under
// the interface, and `inout var` the caller's variable.
func (t Table) WholeFor(from Type, mode Mode, to Type) bool {
	return mode == ModeInout && t.types[from].kind == KindParam && t.Under(from) == KindParam && (t.Under(to) == KindSlice || t.LendsUnder(to) || t.CalledUnder(to))
}

// CalledUnder reports whether an `inout` parameter of type x is lent a function value
// to call, and not the variable that holds it: x is a function type. The function may
// call the value, which changes what a `mutating func` captured, and it never puts
// another function value in its place unless the parameter is declared `inout var`.
func (t Table) CalledUnder(x Type) bool {
	return x != Invalid && t.Under(x) == KindFunc
}

// LendsUnder reports whether an `inout` parameter of type x is lent the caller's value
// under an interface: x is an interface type that is no closed union. Such a parameter
// is not the caller's variable unless it is declared `inout var`.
func (t Table) LendsUnder(x Type) bool {
	return x != Invalid && t.IsDynamic(x) && !t.IsUnion(x)
}

// Covers reports whether a term admits a type: the term names it, or the term is `~U`
// and the type is one whose underlying type is U. A type with a cleanup method is in no
// `~U` term: code written over `~int` copies its values and makes new ones, and a type
// with a cleanup method is never copied and never made in silence. A type parameter is
// in no `~U` term either: what it stands for is asked of its own constraint. And a type
// of package `c`, or one defined over it, is in none: the number under it differs by
// target, so a term that admitted it by that number would admit it for one target and
// refuse it for another.
func (t Table) Covers(term Term, x Type) bool {
	if term.Type == x {
		return true
	}
	return term.Tilde && t.types[x].kind != KindParam && !t.doubts(x) && t.Underlying(x) == term.Type && !t.HasCleanup(x) && t.OfC(x) == NotOfC
}

// within reports whether every type a term admits is admitted by one of terms.
func (t Table) within(term Term, terms []Term) bool {
	for _, other := range terms {
		if term.Tilde {
			if other.Tilde && other.Type == term.Type {
				return true
			}
			continue
		}
		if t.Covers(other, term.Type) {
			return true
		}
	}
	return false
}

// Normalize returns a list of terms without the ones that say nothing new: a term that
// is listed before, and a type that a `~U` term of the list admits already.
func (t Table) Normalize(terms []Term) []Term {
	kept := []Term{}
	for i, term := range terms {
		others := []Term{}
		for k, other := range terms {
			// Of two equal terms the first one stays.
			if k != i && (other != term || k < i) {
				others = append(others, other)
			}
		}
		if !t.within(term, others) {
			kept = append(kept, term)
		}
	}
	return kept
}

// Intersect returns the terms that admit exactly the types both lists admit: the type
// set of an interface that lists its terms on two lines.
func (t Table) Intersect(a []Term, b []Term) []Term {
	both := []Term{}
	for _, x := range a {
		for _, y := range b {
			switch {
			case x.Tilde && y.Tilde:
				if x.Type == y.Type {
					both = append(both, x)
				}
			case x.Tilde:
				if t.Covers(x, y.Type) {
					both = append(both, y)
				}
			default:
				if t.Covers(y, x.Type) {
					both = append(both, x)
				}
			}
		}
	}
	return t.Normalize(both)
}

// property is one thing the table can say of a type, asked of the type set of a type
// parameter.
type property uint8

const (
	propCopy property = iota
	propComparable
	propZero
	propCloneable
	propNeedsDrop
	propZeroCleans
	propHoldsCleanup
	propHoldsCell
	propReachesCell
	propHoldsDynamic
	propHoldsRaw
	propBoolean
	propInteger
	propUnsigned
	propFloat
	propNumeric
	propString
	propAdds
	propOrdered
	propCore
	propInterface
)

func (t Table) has1(x Type, p property) bool {
	switch p {
	case propCopy:
		return t.IsCopy(x)
	case propComparable:
		return t.Comparable(x)
	case propZero:
		return t.HasZero(x)
	case propCloneable:
		return t.Cloneable(x)
	case propNeedsDrop:
		return t.NeedsDrop(x)
	case propZeroCleans:
		return t.ZeroCleans(x)
	case propHoldsCleanup:
		return t.HoldsCleanup(x)
	case propHoldsCell:
		return t.HoldsCell(x)
	case propReachesCell:
		return t.ReachesCell(x)
	case propHoldsDynamic:
		return t.HoldsDynamic(x)
	case propHoldsRaw:
		return t.HoldsRaw(x)
	case propBoolean:
		return t.IsBoolean(x)
	case propInteger:
		return t.IsInteger(x)
	case propUnsigned:
		return t.IsUnsigned(x)
	case propFloat:
		return t.IsFloat(x)
	case propNumeric:
		return t.IsNumeric(x)
	case propString:
		return t.IsString(x)
	case propAdds:
		return t.Adds(x)
	case propOrdered:
		return t.Ordered(x)
	case propInterface:
		return t.Under(x) == KindInterface
	}
	return false
}

// MayCopy reports whether x is a copy type for some of the types its type parameters
// may stand for: IsCopy, with every type parameter taken to be a copy type wherever its
// constraint admits one. A struct that holds a `T` is moved as long as `T` may be, and
// is a copy all the same in the instances whose type argument is copied: a rule that
// holds for copy types alone is asked this.
func (t Table) MayCopy(x Type) bool {
	if t.comesBack(x) {
		return true
	}
	return t.mayCopy(x)
}

func (t Table) mayCopy(x Type) bool {
	if t.IsCopy(x) {
		return true
	}
	if !t.Mentions(x) || t.HasCleanup(x) {
		return false
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindParam:
		return t.some(u, propCopy)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if !t.mayCopy(t.elems[int(n.first)+i]) {
				return false
			}
		}
		return true
	case KindArray, KindOptional:
		return t.mayCopy(n.elem)
	case KindResult:
		return t.mayCopy(n.elem) && t.mayCopy(n.key)
	case KindInterface:
		for i := 0; i < int(n.count); i++ {
			if !t.mayCopy(t.elems[int(n.first)+i]) {
				return false
			}
		}
		return n.count > 0
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; f.By != Invalid && !f.Sink {
				continue
			} else if !t.mayCopy(f.Type) {
				return false
			}
		}
		return !n.cell
	}
	return false
}

// MayBeInterface reports whether x is an interface type, a closed union among them, or
// a type parameter that may stand for one: its constraint lists no terms, or a term
// that is one. A value of such a type that an interface value holds is not stored as
// that type, so no place of the type is found in it.
func (t Table) MayBeInterface(x Type) bool {
	u := t.Underlying(x)
	if t.types[u].kind == KindParam {
		return t.some(u, propInterface)
	}
	return t.types[u].kind == KindInterface
}

// every reports whether a property holds for every type a type parameter may stand
// for, as far as its terms say: it does when the constraint lists terms and every one
// has the property. A constraint without terms admits types of every sort, so the
// answer is no. A `~U` term has what U has: the types it admits differ from U by their
// names and their methods alone, and one with a cleanup method is not among them.
//
// A term may mention the parameter itself, as in `[T ~[2]T]`, or two parameters may name
// each other. No type is in such a set, and the question that meets itself is answered
// the strict way.
func (t Table) every(param Type, p property) bool {
	c := t.constraintOf(param)
	if c == Invalid || t.NumTerms(c) == 0 {
		return false
	}
	key := int(param)*64 + int(p)
	if t.asking[key] {
		return false
	}
	t.asking[key] = true
	all, counted := true, 0
	flags := t.ConstraintFlags(c)
	for i := 0; i < t.NumTerms(c) && all; i++ {
		if term := t.TermAt(c, i); !t.Barred(flags, term) {
			all = t.has1(term.Type, p)
			counted++
		}
	}
	delete(t.asking, key)
	return all && counted > 0
}

// Barred reports whether a term admits no type at all in a constraint that also says
// flags: `~[]int` beside `copyable` admits none, as no type declared as a slice is a
// copy type. A `~U` term is judged by U: the types it admits differ from U by their
// names and their methods, which can take a property away and never give one. A term
// that mentions a type parameter is not judged: what it admits depends on the type
// argument, and is asked of the instance.
func (t Table) Barred(flags uint8, term Term) bool {
	if flags&(ConsComparable|ConsCopyable|ConsCloneable) == 0 || t.Mentions(term.Type) {
		return false
	}
	x := term.Type
	return (flags&ConsComparable != 0 && !t.Comparable(x)) || (flags&ConsCopyable != 0 && !t.IsCopy(x)) || (flags&ConsCloneable != 0 && !t.Clones(x))
}

// some reports whether a property may hold for a type that a type parameter stands
// for: it may when the constraint lists no terms, or when one of them has it.
func (t Table) some(param Type, p property) bool {
	c := t.constraintOf(param)
	if c == Invalid || t.NumTerms(c) == 0 {
		return true
	}
	key := int(param)*64 + int(p)
	if t.asking[key] {
		return true
	}
	t.asking[key] = true
	found, counted := false, 0
	flags := t.ConstraintFlags(c)
	for i := 0; i < t.NumTerms(c) && !found; i++ {
		if term := t.TermAt(c, i); !t.Barred(flags, term) {
			found = t.has1(term.Type, p)
			counted++
		}
	}
	delete(t.asking, key)
	return found || counted == 0
}

// Core returns the one underlying type that every type of the set of a type parameter
// has, or Invalid: for a parameter whose constraint lists no terms, or terms that are
// built in different ways. An operation that looks inside a value (an index, a loop, a
// literal, a call) is allowed on a type parameter that has one, and is checked against
// it: every type of the set is built that way, so what holds for it holds for each.
//
// A set that lists a type with a cleanup method, or a type of package `c`, has none: a
// value of such a type is not built or copied as its underlying type is. Neither has one
// that lists an instance which is made of this very answer (see settle).
func (t Table) Core(x Type) Type {
	if t.types[x].kind != KindParam || t.types[x].noCore {
		return Invalid
	}
	if t.hears {
		t.through[int(x)*2] = true
	}
	c := t.constraintOf(x)
	if c == Invalid {
		return Invalid
	}
	// A question about a term may come back to the parameter, as it does for a
	// parameter that its own constraint mentions: it then has no underlying type but
	// itself.
	key := int(x)*64 + int(propCore)
	if t.asking[key] {
		return Invalid
	}
	t.asking[key] = true
	flags := t.ConstraintFlags(c)
	core, one, first := Invalid, true, Invalid
	for i := 0; i < t.NumTerms(c) && one; i++ {
		term := t.TermAt(c, i)
		if t.types[term.Type].kind == KindParam {
			one = false
			break
		}
		if t.Barred(flags, term) {
			continue
		}
		if t.HasCleanup(term.Type) || t.OfC(term.Type) != NotOfC {
			one = false
			break
		}
		u := t.Underlying(term.Type)
		if u == Invalid || first != Invalid && (t.doubts(first) || t.doubts(term.Type) || u != core) {
			one = false
			break
		}
		core, first = u, term.Type
	}
	if one && core != Invalid && t.inlines(core, x, map[Type]bool{}) {
		// A value of the type would hold a value of the parameter in itself: such a
		// set is not looked into, as a declared type of that form is not allowed.
		one = false
	}
	delete(t.asking, key)
	if !one {
		return Invalid
	}
	return core
}

// inlines reports whether a value of type u holds a value of the type parameter target
// in itself, not behind a slice, a map, a pointer or a function: in an element of an
// array, a field, an optional, a result or a member.
func (t Table) inlines(u Type, target Type, visited map[Type]bool) bool {
	if u == Invalid || visited[u] {
		return false
	}
	visited[u] = true
	n := t.types[u]
	switch n.kind {
	case KindParam:
		if u == target {
			return true
		}
		return t.inlines(t.Core(u), target, visited)
	case KindNamed:
		return t.inlines(t.Underlying(u), target, visited)
	case KindArray, KindOptional:
		return t.inlines(n.elem, target, visited)
	case KindResult:
		return t.inlines(n.elem, target, visited) || t.inlines(n.key, target, visited)
	case KindStruct:
		for i := 0; i < t.NumFields(u); i++ {
			if f := t.Field(u, i); !t.apart(f) && t.inlines(f.Type, target, visited) {
				return true
			}
		}
	case KindTuple:
		for i := 0; i < t.Count(u); i++ {
			if t.inlines(t.At(u, i), target, visited) {
				return true
			}
		}
	case KindInterface:
		for i := 0; i < t.NumMembers(u); i++ {
			if t.inlines(t.Member(u, i), target, visited) {
				return true
			}
		}
	}
	return false
}

// StandsFor returns the types that the terms of a type parameter name, for a question
// that is asked of each of them: a `~U` term gives U, since the types it admits are
// built as U is. known is false for a type parameter whose constraint lists no terms,
// which may stand for types of every sort. A type that is no type parameter stands for
// itself.
//
// A term that is itself a type parameter gives the types of its own terms, and makes
// the set unknown when it lists none: what holds for every type of the set then holds
// for whatever that parameter stands for.
func (t Table) StandsFor(x Type) (set []Type, known bool) {
	set = []Type{}
	first := x
	if t.types[first].kind == KindNamed {
		first = t.Underlying(first)
	}
	if first == Invalid || t.types[first].kind != KindParam {
		set = append(set, x)
		return set, true
	}
	known = true
	visited := map[Type]bool{}
	pending := []Type{first}
	for at := 0; at < len(pending); at++ {
		p := pending[at]
		if visited[p] {
			continue
		}
		visited[p] = true
		c := t.constraintOf(p)
		if c == Invalid || t.NumTerms(c) == 0 {
			known = false
			continue
		}
		flags := t.ConstraintFlags(c)
		for i := 0; i < t.NumTerms(c); i++ {
			term := t.TermAt(c, i)
			switch {
			case t.types[term.Type].kind == KindParam:
				pending = append(pending, term.Type)
			case !t.Barred(flags, term):
				set = append(set, term.Type)
			}
		}
	}
	if len(set) == 0 {
		known = false
	}
	if !known {
		return []Type{}, false
	}
	return set, true
}

// OnlyType returns the one type that a type parameter can stand for, where its constraint names that
// type alone and without a `~`, and any other type as it is. A value of such a type parameter is one
// of that type.
func (t Table) OnlyType(x Type) Type {
	at := x
	for steps := 0; at != Invalid && t.types[at].kind == KindParam && steps < len(t.types); steps++ {
		c := t.constraintOf(at)
		if c == Invalid || t.NumTerms(c) != 1 || t.TermAt(c, 0).Tilde {
			return x
		}
		at = t.TermAt(c, 0).Type
	}
	if at == Invalid {
		return x
	}
	return at
}

// grants reports whether the constraint of a type parameter holds one of the flags.
func (t Table) grants(param Type, flags uint8) bool {
	c := t.constraintOf(param)
	return c != Invalid && t.ConstraintFlags(c)&flags != 0
}

// UnmetKind says why a type argument does not satisfy a constraint.
type UnmetKind uint8

// The reasons a type argument does not satisfy a constraint.
const (
	Met UnmetKind = iota
	// UnmetResult is a result type, an optional of one, or a type parameter that may
	// stand for one: no constraint but `returnable` admits a value that may hold an
	// error nothing has handled.
	UnmetResult
	// UnmetShared is a type whose values one goroutine at a time may reach, or a type parameter that may
	// stand for one: `unshared` alone admits it, since code written for every type may share the value.
	UnmetShared
	// UnmetView is a view, or a type that is made of one: no constraint admits it, since code
	// written for every type may keep the value anywhere.
	UnmetView
	// UnmetTerm is a type that no term of the constraint admits.
	UnmetTerm
	// UnmetItself is a closed union given where the constraint means its members: the
	// union is none of them.
	UnmetItself
	// UnmetCleanup is a type with a cleanup method whose underlying type a `~U` term
	// names: Term is that term.
	UnmetCleanup
	// UnmetOfC is a type of package `c`, or one defined over it, whose underlying type on
	// this target a `~U` term names: Term is that term.
	UnmetOfC
	// UnmetComparable, UnmetCopyable and UnmetCloneable are a type without what the
	// constraint asks by `comparable`, `copyable` or `cloneable`.
	UnmetComparable
	UnmetCopyable
	UnmetCloneable
	// UnmetRaw is a type that `clone` accepts and that holds a raw pointer, or may:
	// `cloneable` admits none.
	UnmetRaw
	// UnmetMethod is a type without a method the constraint asks for, or with one that
	// does not fit: Flaw says which.
	UnmetMethod
)

// Unmet is the first thing that keeps a type argument from satisfying a constraint.
type Unmet struct {
	Kind UnmetKind
	Flaw Flaw // UnmetMethod
	// Term is, for UnmetCleanup and UnmetOfC, the `~U` term that would admit the type. For UnmetTerm
	// and a type argument that is a type parameter, it is the term of that parameter's
	// own constraint which the constraint asked for does not admit; Open is set instead
	// when the parameter's constraint lists no terms at all.
	Term Term
	Open bool
}

// Satisfies reports whether x may be the type argument of a type parameter with the
// given constraint: the zero Unmet when it may, and otherwise the first thing that is
// missing. The constraint is the one of the instantiation: whoever asks has replaced
// the type parameters it mentions by their arguments.
//
// A type argument satisfies a constraint when a term admits it, or the constraint lists
// none; when it has what `comparable`, `copyable` and `cloneable` ask, where the
// constraint holds them; and when it has the methods, each with a receiver that asks
// for no more than the constraint grants. A type has a method here when a call of it on
// a value of the type is accepted: an interface, a union among them, has the methods it
// lists. A type parameter is a type argument when its own constraint says as much as
// the one asked: every type of its set is admitted, and it lists the methods.
//
// A result type, and a type parameter that may stand for one, satisfy `returnable` and
// no other constraint. A type whose values one goroutine at a time may reach satisfies that one
// and `unshared`.
func (t *Table) Satisfies(x Type, constraint Type) Unmet {
	if x == Invalid || constraint == Invalid {
		return Unmet{}
	}
	if t.MayCarryError(x) && t.ConstraintFlags(constraint)&ConsReturnable == 0 {
		return Unmet{Kind: UnmetResult}
	}
	if t.HoldsBorrow(x) {
		return Unmet{Kind: UnmetView}
	}
	terms := t.Terms(constraint)
	param := t.types[x].kind == KindParam
	switch {
	case len(terms) == 0:
	case param:
		own := t.types[x].elem
		if own == Invalid || t.NumTerms(own) == 0 {
			return Unmet{Kind: UnmetTerm, Open: true}
		}
		for i := 0; i < t.NumTerms(own); i++ {
			// A term that the parameter's own constraint bars stands for no type.
			if term := t.TermAt(own, i); !t.Barred(t.ConstraintFlags(own), term) && !t.within(term, terms) {
				return Unmet{Kind: UnmetTerm, Term: term}
			}
		}
	case !t.within(Term{Type: x}, terms):
		for _, term := range terms {
			if term.Tilde && t.Underlying(x) == term.Type && t.HasCleanup(x) {
				return Unmet{Kind: UnmetCleanup, Term: term}
			}
			if term.Tilde && t.Underlying(x) == term.Type && t.OfC(x) != NotOfC {
				return Unmet{Kind: UnmetOfC, Term: term}
			}
		}
		if t.IsUnion(x) {
			members := true
			for i := 0; i < t.NumTerms(x); i++ {
				members = members && t.within(t.TermAt(x, i), terms)
			}
			if members {
				return Unmet{Kind: UnmetItself}
			}
		}
		return Unmet{Kind: UnmetTerm}
	}
	flags := t.ConstraintFlags(constraint)
	switch {
	case flags&ConsComparable != 0 && !t.Comparable(x):
		return Unmet{Kind: UnmetComparable}
	case flags&ConsCopyable != 0 && !t.IsCopy(x):
		return Unmet{Kind: UnmetCopyable}
	case flags&ConsCloneable != 0 && !t.Cloneable(x):
		return Unmet{Kind: UnmetCloneable}
	case flags&ConsCloneable != 0 && t.HoldsRaw(x):
		return Unmet{Kind: UnmetRaw}
	}
	if f := t.lists(x, constraint); f.Kind != NoFlaw {
		return Unmet{Kind: UnmetMethod, Flaw: f}
	}
	// Last, since a constraint that says so as well may refuse the type for another reason.
	if flags&(ConsUnshared|ConsReturnable) == 0 && t.OfOneGoroutine(x) {
		return Unmet{Kind: UnmetShared}
	}
	return Unmet{}
}

// lists reports whether x has every method a constraint asks for, as Implements does
// for an interface a value is stored in, with one difference: a union has only the
// methods it lists, and not those that all of its members have. Generic code calls the
// method on a value of the type, and a call on a union is accepted for a method the
// union lists. A type parameter has the methods its constraint lists.
func (t *Table) lists(x Type, constraint Type) Flaw {
	from := x
	if t.types[x].kind == KindParam {
		from = t.types[x].elem
		if from == Invalid {
			if t.NumIMethods(constraint) > 0 {
				return Flaw{Kind: MethodMissing, Asked: t.IMethod(constraint, 0)}
			}
			return Flaw{}
		}
	}
	for i := 0; i < t.NumIMethods(constraint); i++ {
		asked := t.IMethod(constraint, i)
		if t.Under(from) != KindInterface {
			if f := t.has(from, asked); f.Kind != NoFlaw {
				return f
			}
			continue
		}
		at := t.IMethodIndex(from, asked.Name, asked.Pkg)
		if at < 0 {
			if other := t.IMethodSpelled(from, asked.Name); other >= 0 {
				have := t.IMethod(from, other)
				return Flaw{Kind: MethodOfOtherPackage, Asked: asked, Found: Selection{Kind: InterfaceSel, Index: int32(other), Asked: have, Pkg: have.Pkg}}
			}
			return Flaw{Kind: MethodMissing, Asked: asked}
		}
		have := t.IMethod(from, at)
		if have.Mode > asked.Mode || (have.Whole && !asked.Whole && asked.Mode != ModeSink) {
			return Flaw{Kind: MethodChanges, Asked: asked, Found: Selection{Kind: InterfaceSel, Index: int32(at), Asked: have}}
		}
		if have.Sig != asked.Sig && !t.WidensWhole(have.Sig, asked.Sig) {
			return Flaw{Kind: MethodDiffers, Asked: asked, Have: have.Sig}
		}
	}
	return Flaw{}
}
