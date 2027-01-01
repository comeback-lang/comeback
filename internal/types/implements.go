package types

// FlawKind says why a type does not implement an interface.
type FlawKind uint8

// The reasons a type does not have a method that an interface asks for.
const (
	NoFlaw          FlawKind = iota
	MethodMissing            // nothing in the type has the name
	MethodIsField            // the name is a field of the type
	MethodAmbiguous          // two embedded fields at the same depth have the name
	// MethodOfOtherPackage is a method whose name is not exported, asked for by an
	// interface of one package and declared by a type of another: the two names are
	// not one name.
	MethodOfOtherPackage
	MethodDiffers // the type has the method with another signature: Have
	// MethodChanges is a method that takes its receiver by `inout` or by `sink` where
	// the interface grants less: a method that the interface lists without a mode only
	// reads the value, one it lists as `inout` may change it, and one it lists as
	// `inout var` may also grow it.
	MethodChanges
	// MethodUnsafe is a method declared `unsafe func`. Only an `unsafe` block may call
	// it, and a call through an interface value has no block that answers for it.
	MethodUnsafe
	// MethodHasTypeParams is a method with type parameters of its own. It is one
	// method for each list of type arguments, and a call through an interface value
	// has no list to say which of them it calls.
	MethodHasTypeParams
	// HoldsError is a result, an optional of one, or a type parameter that may stand
	// for one: a value that may hold an error that nothing has handled. Stored in an
	// interface value it would look like any other value, and the error would be
	// forgotten without a word.
	HoldsError
	// MethodNotShared is a method with a receiver that is changed or taken over, of a value
	// that is shared: nothing does either to that.
	MethodNotShared
	// SharedDynamic is a method of an interface value that is shared, or of a value that is
	// shared and whose type a type parameter stands for. This version of cb calls it through
	// the shared value, and makes no method table with it.
	SharedDynamic
)

// CarriesError reports whether x is a result type, or an optional of one.
func (t Table) CarriesError(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.carriesError(x)
}

func (t Table) carriesError(x Type) bool {
	switch t.Under(x) {
	case KindResult:
		return true
	case KindOptional:
		return t.carriesError(t.Elem(x))
	}
	return false
}

// MayCarryError reports whether a value of type x may hold an error that nothing has
// handled: x is a result type, a type parameter that may stand for one, which is one
// with the constraint `returnable`, or an optional of either. Such a value is moved,
// returned, passed on and stored. It is not stored in an interface value, it is no type
// argument for another constraint, and a call statement does not drop it.
func (t Table) MayCarryError(x Type) bool {
	return t.CarriesError(x) || t.MayBeResult(x) != Invalid
}

// MayBeResult returns the type parameter with the constraint `returnable` that x is, or
// that x is an optional of, and Invalid for every other type: what such a parameter
// stands for may be a result type.
func (t Table) MayBeResult(x Type) Type {
	if t.comesBack(x) {
		return Invalid
	}
	return t.mayBeResult(x)
}

func (t Table) mayBeResult(x Type) Type {
	if x == Invalid {
		return Invalid
	}
	u := t.Underlying(x)
	if u == Invalid {
		return Invalid
	}
	switch t.types[u].kind {
	case KindParam:
		if t.grants(u, ConsReturnable) {
			return u
		}
	case KindOptional:
		return t.mayBeResult(t.types[u].elem)
	}
	return Invalid
}

// Flaw is the first method that keeps a type from implementing an interface.
type Flaw struct {
	Kind  FlawKind
	Asked IMethod   // the method the interface asks for
	Found Selection // what the name selects in the type, when it selects a method
	Have  Type      // MethodDiffers: the signature the type has
	// Member is set when the type is a union that does not list the method: the member
	// that does not have it. The other fields then speak of that member.
	Member Type
}

// Implements reports whether type x has every method that the interface asks for: a
// value of x can then be stored in a value of the interface. The answer is the zero
// Flaw when it has, and otherwise the first method that is missing or does not fit.
// The members that an interface may list are not looked at.
//
// A type that is itself an interface has the methods it asks for. A union has, beyond
// those it lists, every method that all of its members have: it is stored in an
// interface as the member it holds, so the members are what must fit. Any other type
// has the methods declared on it and those promoted from its embedded fields. A shared
// value has the methods of the value it leads to that only read their receiver.
func (t *Table) Implements(x Type, iface Type) Flaw {
	if t.MayCarryError(x) {
		return Flaw{Kind: HoldsError}
	}
	for i := 0; i < t.NumIMethods(iface); i++ {
		asked := t.IMethod(iface, i)
		if t.Under(x) != KindInterface {
			if f := t.has(x, asked); f.Kind != NoFlaw {
				return f
			}
			continue
		}
		at := t.IMethodIndex(x, asked.Name, asked.Pkg)
		other := -1
		if at < 0 {
			other = t.IMethodSpelled(x, asked.Name)
		}
		switch {
		case other >= 0:
			// It asks for a method of that spelling which is the name of another
			// package.
			have := t.IMethod(x, other)
			return Flaw{Kind: MethodOfOtherPackage, Asked: asked, Found: Selection{Kind: InterfaceSel, Index: int32(other), Asked: have, Pkg: have.Pkg}}
		case at >= 0:
			have := t.IMethod(x, at)
			// The mode is asked first, here and below: a clause that names the receiver lends for writing where the
			// mode is `inout`, so the signatures differ then as well.
			if have.Mode > asked.Mode || (have.Whole && !asked.Whole && asked.Mode != ModeSink) {
				// The value it holds may have the method with that receiver.
				return Flaw{Kind: MethodChanges, Asked: asked, Found: Selection{Kind: InterfaceSel, Index: int32(at), Asked: have}}
			}
			if have.Sig != asked.Sig && !t.WidensWhole(have.Sig, asked.Sig) {
				// Every type behind the value has the method as this one lists it,
				// or with fewer of its parameters taken as the caller's variable.
				return Flaw{Kind: MethodDiffers, Asked: asked, Have: have.Sig}
			}
		case t.IsUnion(x):
			for m := 0; m < t.NumMembers(x); m++ {
				member := t.Member(x, m)
				if f := t.has(member, asked); f.Kind != NoFlaw {
					f.Member = member
					return f
				}
			}
		default:
			return Flaw{Kind: MethodMissing, Asked: asked}
		}
	}
	return Flaw{}
}

// Lacks is Implements for one method that an interface asks for, and a type that is no interface.
func (t *Table) Lacks(x Type, asked IMethod) Flaw {
	return t.has(x, asked)
}

// has reports whether a type that is not an interface has a method an interface asks
// for, declared on it or promoted from an embedded field.
func (t *Table) has(x Type, asked IMethod) Flaw {
	sel := t.MethodOf(x, asked.Name, asked.Pkg)
	if t.IsShared(x) {
		switch {
		case sel.Kind == InterfaceSel && !sel.Promoted(), t.IsUnion(t.Elem(t.Underlying(x))):
			return Flaw{Kind: SharedDynamic, Asked: asked}
		case (sel.Kind == MethodSel || sel.Kind == SinkNotPromoted || sel.Promoted()) && sel.Method.Mode != ModeDefault:
			return Flaw{Kind: MethodNotShared, Asked: asked, Found: sel}
		}
	}
	switch sel.Kind {
	case NotFound:
		if other := t.MethodOf(x, asked.Name, bySpelling); other.Kind == MethodSel || other.Promoted() {
			// A method of that spelling, which is the name of another package.
			return Flaw{Kind: MethodOfOtherPackage, Asked: asked, Found: other}
		}
		return Flaw{Kind: MethodMissing, Asked: asked}
	case FieldSel:
		return Flaw{Kind: MethodIsField, Asked: asked}
	case Ambiguous:
		return Flaw{Kind: MethodAmbiguous, Asked: asked}
	case SinkNotPromoted:
		return Flaw{Kind: MethodChanges, Asked: asked, Found: sel}
	case InterfaceSel:
		// A type parameter has the methods its constraint lists, each as the
		// constraint lists it, and a struct those of an interface that it embeds.
		have := sel.Asked
		found := Selection{}
		if sel.Promoted() {
			found = sel
		}
		switch {
		case have.Mode > asked.Mode, have.Whole && !asked.Whole && asked.Mode != ModeSink:
			if !sel.Promoted() {
				found = Selection{Kind: InterfaceSel, Index: sel.Index, Asked: have}
			}
			return Flaw{Kind: MethodChanges, Asked: asked, Found: found}
		case have.Sig != asked.Sig && have.Sig != Invalid && !t.WidensWhole(have.Sig, asked.Sig) && !(sel.Promoted() && t.StandsUnborrowed(sel.Recv, have.Sig, asked.Sig)):
			// The types behind a union that is embedded may all be copied ones.
			return Flaw{Kind: MethodDiffers, Asked: asked, Found: found, Have: have.Sig}
		}
		return Flaw{}
	}
	switch {
	case sel.Method.Own > 0:
		return Flaw{Kind: MethodHasTypeParams, Asked: asked, Found: sel}
	case sel.Method.Unsafe:
		return Flaw{Kind: MethodUnsafe, Asked: asked, Found: sel}
	case sel.Method.Mode > asked.Mode, sel.Method.Whole && !asked.Whole && asked.Mode != ModeSink:
		return Flaw{Kind: MethodChanges, Asked: asked, Found: sel}
	case sel.Method.Sig == Invalid:
		// The signature of the method has a mistake that was reported.
	case sel.Method.Sig != asked.Sig && !t.WidensWhole(sel.Method.Sig, asked.Sig) && !t.StandsUnborrowed(sel.Recv, sel.Method.Sig, asked.Sig):
		// A method that takes a parameter by `inout` stands for one that is listed
		// with `inout var` there: see WidensWhole. One of a copied type may return a
		// function value that borrows nothing: see StandsUnborrowed.
		return Flaw{Kind: MethodDiffers, Asked: asked, Found: sel, Have: sel.Method.Sig}
	}
	return Flaw{}
}
