package types

import "sort"

// This file decides which declarations of types with type parameters ask for instances
// without end, as `type Grow[T any] struct { next *Grow[[]T]? }` does: a `Grow[int]` holds
// a `Grow[[]int]`, which holds a `Grow[[][]int]`. The question is answered from the
// declarations alone, before any such instance is made.
//
// The declarations make a graph. Its nodes are their type parameters. Where the
// declaration of `A[T]` is written with `B[X]`, and T appears in X, there is a step from T
// to the type parameter of `B` that X is given for. The step is plain where X is T itself,
// and grows where T is a part of X, as in `[]T` or `Pair[T, int]`. A type argument without
// a type parameter in it is the same in every instance, and gives no step.
//
// The instances have no end exactly when a circle of steps has one that grows:
//
//   - With such a circle through T of `A`, the declaration asks, with its own type
//     parameters, for an instance of each declaration on the way round, and at the end for
//     one of `A` whose type argument for T holds T and is larger. From that one the way
//     round leads to a larger one again, since a type that holds another one is never the
//     same as that one: Subst drops nothing of what it puts together.
//   - Without one, a type argument grows only where a step leads from one part of the graph
//     to another that has no way back. There are so many of these and no more, so the type
//     arguments of all instances that one leads to are at most so deep, and are made of the
//     types that the declarations write. There are so many types of that kind and no more.
//
// The rule is exact because the steps are read from the very types that instances are made
// of. What `A` is declared as is known here with every alias replaced by what it stands
// for, and with an embedded or listed interface replaced by what that lists, so what a
// step is read from is what Subst will put type arguments into (see expand). Three things
// that a declaration also has make no instance when an instance of it is made, and give no
// step: the constraints of its type parameters, which are checked for the type arguments
// that the program writes; the signatures of its methods, which are made where a method is
// used; and the length of an array, which is a number by then. What the bodies of
// functions and methods ask for is stopped by the limits (see MaxDepth).
//
// A type that is declared over another one, as in `type A[T any] B[[]T]`, is made of what
// that one is made of, and asks for no `B[[]T]` itself. The steps lead through `B` all the
// same: what `A` asks for is what `B` asks for with `[]T` in place, so the circles are the
// same ones. None has only such steps: that type would be declared over itself, which is
// refused where it is read, and it is then declared as nothing.

// Step is one step of the graph: the declaration In is written with the instance By, whose
// type argument number At is From or holds it.
type Step struct {
	In    Type
	By    Type
	At    int
	From  Type // a type parameter of In
	To    Type // the type parameter of the declaration of By that the type argument is for
	Grows bool // the type argument is more than From alone
}

// follow notes the steps of a declaration with type parameters, once what it is declared
// as is known. A circle has its last step then, when its last declaration is read. If one
// of its steps grows, no instance of that declaration is made until every type is declared
// (see Endless), so no more instances are made on the way than there are without the
// circle: the steps of the declarations of which instances are made never have such a
// circle.
func (t *Table) follow(named Type, as Type) {
	if !t.IsGeneric(named) || t.backend {
		return
	}
	for _, p := range t.TypeArgs(named) {
		delete(t.steps, p)
	}
	for _, by := range t.instancesIn(as) {
		params := t.TypeParams(by)
		for i, arg := range t.TypeArgs(by) {
			for _, p := range t.paramsIn(arg) {
				if arg == p && p == params[i] {
					// The declaration names itself with its type parameter in its place.
					continue
				}
				list := t.steps[p]
				list = append(list, Step{In: named, By: by, At: i, From: p, To: params[i], Grows: arg != p})
				t.steps[p] = list
				t.reached[params[i]] = true
			}
		}
	}
	for _, p := range t.TypeArgs(named) {
		if !t.endless[named] && t.reached[p] && t.growsRound(p) {
			t.endless[named], t.gaveUp = true, true
		}
	}
}

// instancesIn returns the instances that a type is written with, itself among them, each
// once: the outer ones first, and of those beside each other the one written first.
func (t Table) instancesIn(x Type) []Type {
	found := []Type{}
	for _, part := range t.writtenIn(x) {
		if t.types[part].kind == KindNamed && t.types[part].origin != Invalid {
			found = append(found, part)
		}
	}
	return found
}

// paramsIn is instancesIn for the type parameters that a type is written with.
func (t Table) paramsIn(x Type) []Type {
	found := []Type{}
	if !t.Mentions(x) {
		return found
	}
	for _, part := range t.writtenIn(x) {
		if t.types[part].kind == KindParam {
			found = append(found, part)
		}
	}
	return found
}

// writtenIn returns every type that x is written with, itself first, each once. A type may
// hold another in several places, and that one a third.
func (t Table) writtenIn(x Type) []Type {
	list, seen := []Type{}, map[Type]bool{Invalid: true}
	wait := []Type{x}
	for len(wait) > 0 {
		next := []Type{}
		for _, part := range wait {
			if seen[part] {
				continue
			}
			seen[part] = true
			list = append(list, part)
			for _, held := range t.writtenWith(part) {
				next = append(next, held)
			}
		}
		wait = next
	}
	return list
}

// growsRound reports whether a circle through the type parameter p, among the steps of the
// declarations of which instances are made, has a step that grows.
func (t Table) growsRound(p Type) bool {
	list, seen := []Type{p}, map[Type]bool{p: true}
	before := map[Type][]Type{}
	for at := 0; at < len(list); at++ {
		for _, s := range t.steps[list[at]] {
			if t.endless[s.In] {
				continue
			}
			from := before[s.To]
			from = append(from, s.From)
			before[s.To] = from
			if !seen[s.To] {
				seen[s.To] = true
				list = append(list, s.To)
			}
		}
	}
	// The type parameters from which a way leads back to p.
	back, round := []Type{p}, map[Type]bool{p: true}
	for at := 0; at < len(back); at++ {
		for _, from := range before[back[at]] {
			if !round[from] {
				round[from] = true
				back = append(back, from)
			}
		}
	}
	for _, from := range back {
		for _, s := range t.steps[from] {
			if s.Grows && round[s.To] && !t.endless[s.In] {
				return true
			}
		}
	}
	return false
}

// HeldBack reports whether a declaration may ask for instances without end, so that no
// instance of it is made until Endless was called.
func (t Table) HeldBack() bool {
	return len(t.endless) > 0
}

// Endless returns the circles that make instances without end, each from a declaration
// with a step that grows, by such a step, back to it. It is called once every type is
// declared. The declaration that a circle starts at is refused: it is made of nothing from
// then on, and so is every instance of it. Nothing else is: what holds such an instance
// keeps the rest of what it is made of. The instances that were held back are made.
//
// The declarations are gone through in the order of the alphabet. One with a step of its
// own that grows, on a circle, is refused for the shortest such circle, and its steps that
// grow are left out for the ones after it. So a circle is told once, and two are told where
// each has a mistake of its own. No circle is left without a refused declaration: a step of
// it that grows is of a declaration that would have been refused for it. What is told does
// not depend on the order in which the types are declared, and of two ways round that are
// as long the one is told whose steps are written first in their declarations.
func (t *Table) Endless() [][]Step {
	circles, refused := [][]Step{}, []Type{}
	if !t.HeldBack() {
		return circles
	}
	for _, named := range t.byName() {
		if circle := t.circleFrom(named); len(circle) > 0 {
			circles = append(circles, circle)
			refused = append(refused, named)
			for _, p := range t.TypeArgs(named) {
				plain := []Step{}
				for _, s := range t.steps[p] {
					if !s.Grows {
						plain = append(plain, s)
					}
				}
				t.steps[p] = plain
			}
		}
	}
	held := t.withheld
	t.endless, t.withheld = map[Type]bool{}, []Type{}
	for _, named := range refused {
		t.empty(named)
		for _, x := range CopyOf(t.insts) {
			if t.types[x].origin == named {
				t.empty(x)
			}
		}
	}
	for _, x := range held {
		t.expand(x)
	}
	t.finish()
	return circles
}

// byName returns the declarations with type parameters in the order of the alphabet.
func (t Table) byName() []Type {
	names := []Type{}
	for i := range t.types {
		if t.IsGeneric(Type(i)) {
			names = append(names, Type(i))
		}
	}
	sort.Slice(names, func(i int, j int) bool {
		a, b := t.types[names[i]], t.types[names[j]]
		if a.name != b.name {
			return a.name < b.name
		}
		// Two types of one name: of two packages, or one that is declared twice.
		return a.pkg < b.pkg || a.pkg == b.pkg && names[i] < names[j]
	})
	return names
}

// circleFrom returns the shortest circle that starts with a step of a declaration which
// grows, or an empty list when there is none.
func (t Table) circleFrom(named Type) []Step {
	best := []Step{}
	for _, p := range t.TypeArgs(named) {
		for _, s := range t.steps[p] {
			if !s.Grows {
				continue
			}
			if way, found := t.way(s.To, p); found && (len(best) == 0 || len(way)+1 < len(best)) {
				best = []Step{s}
				best = append(best, way...)
			}
		}
	}
	return best
}

// way returns the shortest list of steps that leads from one type parameter to another:
// an empty one from a type parameter to itself.
func (t Table) way(from Type, to Type) ([]Step, bool) {
	list, by := []Type{from}, map[Type]Step{from: {}}
	for at := 0; at < len(list) && list[at] != to; at++ {
		for _, s := range t.steps[list[at]] {
			if _, seen := by[s.To]; !seen {
				by[s.To] = s
				list = append(list, s.To)
			}
		}
	}
	steps := []Step{}
	if _, found := by[to]; !found {
		return steps, false
	}
	back := []Step{}
	for at := to; at != from; at = by[at].From {
		back = append(back, by[at])
	}
	for i := len(back) - 1; i >= 0; i-- {
		steps = append(steps, back[i])
	}
	return steps, true
}
