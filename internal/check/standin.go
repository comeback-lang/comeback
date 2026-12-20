package check

import (
	"github.com/comeback-lang/comeback/internal/types"
)

// Stand in instances. The body of a function with type parameters is followed by the
// passes after the checker once for the function, not once for each list of type
// arguments that the program happens to use: the checker makes instances of it with
// stand in types, each a type that has what one end of a parameter's set of types has,
// and those instances are lowered into a program of their own, which is followed and
// given up (see LowerProbe in package lower). What is found there is said about the
// function, in terms of its type parameters, whether anything calls it or not.
//
// A parameter whose constraint lists no terms gets two ends: a move type, and a copy
// type where the constraint admits one, neither with a zero value. Its stand ins are
// structs with one field, with the methods the constraint lists, each a signature
// without a body. A parameter whose constraint lists terms gets one end for each term.

// What StandIn says of an entry of Funcs.
const (
	// StandInBody is an instance of a template for a list of stand in types, or a
	// function literal of one: its body is followed.
	StandInBody uint8 = iota + 1
	// StandInReached is an entry that only such a body reaches: an instance that it
	// asks for, or a method of a stand in type. It has a signature and no body.
	StandInReached
)

// maxStandIns is how many lists of stand in types a template is followed with at
// most. A template with many type parameters gets fewer lists than its ends allow,
// chosen so that every end of every parameter is in one of them.
const maxStandIns = 16

// An end is one type that a type parameter is replaced by: a shape of the compiler's
// own, or a term of the constraint.
type end struct {
	shape types.Type // the underlying type, for a parameter without terms
	term  types.Term // for a parameter with terms
}

// standInEnds returns the ends of every type parameter of a template, and false when
// the template cannot be followed on stand in types: the instances that the program
// uses are then followed one by one, as they are compiled.
func (c *checker) standInEnds(gfi int32) ([][]end, bool) {
	T := &c.info.Types
	g := c.info.Funcs[gfi]
	params := c.gdecls[g.generic-1].params
	all := [][]end{}
	for _, p := range params {
		ends := []end{}
		constraint := T.ParamConstraint(p)
		flags := uint8(0)
		if constraint != types.Invalid {
			flags = T.ConstraintFlags(constraint)
		}
		if constraint != types.Invalid && T.NumTerms(constraint) > 0 {
			// The terms that are moved first and those that are copied last, as the
			// shapes below are: the first list of stand ins then holds what is moved
			// for every parameter, and another one what is copied, in whatever order
			// the terms are written.
			for _, copied := range []bool{false, true} {
				for i := 0; i < T.NumTerms(constraint); i++ {
					term := T.TermAt(constraint, i)
					if isCopy := !T.Mentions(term.Type) && T.IsCopy(term.Type); isCopy == copied && !T.Barred(flags, term) {
						ends = append(ends, end{term: term})
					}
				}
			}
		} else {
			fits := func(shape types.Type) bool {
				return (flags&types.ConsComparable == 0 || T.Comparable(shape)) && (flags&types.ConsCopyable == 0 || T.IsCopy(shape)) && (flags&types.ConsCloneable == 0 || T.Clones(shape))
			}
			field := func(t types.Type) types.Type {
				return T.Struct([]types.Field{{Name: "value", Type: t, Pkg: g.Pkg}})
			}
			// A move type first: one that holds any value, or, where the constraint
			// asks for more than such a type has, one that owns a pointer.
			for _, shape := range []types.Type{field(c.info.Any), field(T.Pointer(types.Int))} {
				if fits(shape) && !T.IsCopy(shape) {
					ends = append(ends, end{shape: shape})
					break
				}
			}
			// And a copy type, which has no zero value either: no constraint
			// promises one.
			if c.standInEnum == types.Invalid {
				c.standInEnum = T.Enum(types.Int, []types.EnumMember{{Name: "one", Value: 1}})
			}
			if shape := field(c.standInEnum); fits(shape) && T.IsCopy(shape) {
				ends = append(ends, end{shape: shape})
			}
			if flags&types.ConsReturnable != 0 && len(ends) == 2 {
				// And, for `returnable`, a result type: one that holds a move type or
				// an error, which is what a scoped call passes on. It stands between
				// the two, so that the first list still holds what is moved and the
				// last what is copied. Both are there: `returnable` stands alone, so
				// nothing narrows the two ends above.
				ends = []end{ends[0], {shape: T.Result(field(c.info.Any), c.info.Error)}, ends[1]}
			}
		}
		if len(ends) == 0 {
			return all, false
		}
		all = append(all, ends)
	}
	return all, true
}

// standInOrder returns the type parameters of a template in an order in which each
// comes after those that its terms mention, and false when no such order exists: a
// term then mentions its own parameter, directly or through another.
func (c *checker) standInOrder(params []types.Type, ends [][]end) ([]int, bool) {
	T := &c.info.Types
	mentions := func(t types.Type, p types.Type) bool {
		return T.Subst(t, []types.Type{p}, []types.Type{types.Int}) != t
	}
	order, placed := []int{}, make([]bool, len(params))
	for len(order) < len(params) {
		before := len(order)
		for i := range params {
			if placed[i] {
				continue
			}
			ready := true
			for _, e := range ends[i] {
				for j, p := range params {
					if e.term.Type != types.Invalid && !placed[j] && mentions(e.term.Type, p) {
						ready = false
					}
				}
			}
			if ready {
				order = append(order, i)
			}
		}
		for _, i := range order[before:] {
			placed[i] = true
		}
		if len(order) == before {
			return order, false
		}
	}
	return order, true
}

// covering chooses, for parameters that have counts[i] ends each, at most limit lists
// of ends, where the lists of every combination would be too many. The first list has
// the first end of every parameter, which is the one that is moved wherever one is, and
// the second the last end of each, the one that is copied. The lists after them are
// chosen so that every two ends of two parameters meet in one list, as far as the limit
// allows: what is true of a type that is built from two type parameters, such as a
// struct that is copied only when both its fields are, is then seen in some list. Each
// list is built parameter by parameter, taking the end that meets the most ends it has
// not met yet.
func covering(counts []int, limit int) [][]int {
	n, most := len(counts), 1
	for _, count := range counts {
		most = max(most, count)
	}
	// met[((i*most+a)*n+j)*most+b] says that end a of parameter i and end b of
	// parameter j are together in a list.
	met := make([]bool, n*most*n*most)
	at := func(i int, a int, j int, b int) int {
		return ((i*most+a)*n+j)*most + b
	}
	picks := [][]int{}
	take := func(pick []int) {
		for i := range pick {
			for j := range pick {
				met[at(i, pick[i], j, pick[j])] = true
			}
		}
		picks = append(picks, pick)
	}
	first, last := []int{}, []int{}
	for _, count := range counts {
		first = append(first, 0)
		last = append(last, count-1)
	}
	take(first)
	take(last)
	for len(picks) < limit {
		pick, gained := []int{}, 0
		for i := 0; i < n; i++ {
			best, bestNew := 0, -1
			for a := 0; a < counts[i]; a++ {
				// The ends are tried from another one in each list, so that a
				// parameter whose ends all gain the same is not left on its first.
				e := (a + len(picks) + i) % counts[i]
				fresh := 0
				for j := 0; j < i; j++ {
					if !met[at(i, e, j, pick[j])] {
						fresh++
					}
				}
				if i == 0 {
					// Nothing is chosen yet: the end that has the most left to meet.
					for j := 1; j < n; j++ {
						for b := 0; b < counts[j]; b++ {
							if !met[at(0, e, j, b)] {
								fresh++
							}
						}
					}
				}
				if fresh > bestNew {
					best, bestNew = e, fresh
				}
			}
			if i > 0 {
				gained += bestNew
			}
			pick = append(pick, best)
		}
		if gained == 0 {
			break
		}
		take(pick)
	}
	return picks
}

// standIns returns the lists of stand in types that the body of a template is followed
// with, each with one type for every type parameter, and no list for a template that
// cannot be followed so.
func (c *checker) standIns(gfi int32) [][]types.Type {
	T := &c.info.Types
	g := c.info.Funcs[gfi]
	params := c.gdecls[g.generic-1].params
	ends, ok := c.standInEnds(gfi)
	if !ok || len(params) == 0 {
		return [][]types.Type{}
	}
	order, ok := c.standInOrder(params, ends)
	if !ok {
		return [][]types.Type{}
	}
	// Which end each parameter has in each list: every combination, or, where those
	// are too many, the lists of covering.
	picks := [][]int{{}}
	for i := range params {
		next := [][]int{}
		for _, pick := range picks {
			for e := range ends[i] {
				one := []int{}
				one = append(one, pick...)
				one = append(one, e)
				next = append(next, one)
			}
		}
		picks = next
		if len(picks) > maxStandIns {
			break
		}
	}
	if len(picks) > maxStandIns {
		counts := []int{}
		for i := range params {
			counts = append(counts, len(ends[i]))
		}
		picks = covering(counts, maxStandIns)
	}
	lists := [][]types.Type{}
	for _, pick := range picks {
		list := make([]types.Type, len(params))
		own := make([]bool, len(params))
		done := []types.Type{}
		to := []types.Type{}
		for _, i := range order {
			e := ends[i][pick[i]]
			term := e.term.Type
			switch {
			case term == types.Invalid:
				list[i], own[i] = T.NewStandIn(params[i]), true
				T.SetPackage(list[i], c.standInPkg(params[i], g.Pkg))
				T.SetUnderlying(list[i], e.shape)
			case !e.term.Tilde && (T.Kind(term) == types.KindNamed || T.IsParam(term)):
				// A term that names a declared type admits that type alone, with
				// the methods it has; one that names a type parameter stands for
				// what that parameter stands for.
				list[i] = T.Subst(term, done, to)
			default:
				list[i], own[i] = T.NewStandIn(params[i]), true
				T.SetPackage(list[i], c.standInPkg(params[i], g.Pkg))
				T.SetUnderlying(list[i], T.Subst(term, done, to))
			}
			done = append(done, params[i])
			to = append(to, list[i])
			if constraint := T.ParamConstraint(params[i]); term != types.Invalid && constraint != types.Invalid && T.Barred(T.ConstraintFlags(constraint), types.Term{Type: list[i], Tilde: e.term.Tilde}) {
				// A term that mentions another parameter is admitted for some of
				// what that one stands for only, as `~[2]R` with `comparable` is for
				// an `R` that can be compared. The stand in of the other parameter
				// is not such a type, so no instance has the types of this list, and
				// another stand in that fits both is not looked for: the instances
				// are followed one by one.
				return [][]types.Type{}
			}
		}
		// The methods that the constraints list, each with the types of this list in
		// its signature.
		for i, p := range params {
			constraint := T.ParamConstraint(p)
			if !own[i] || constraint == types.Invalid {
				continue
			}
			constraint = T.Subst(constraint, params, list)
			for m := 0; m < T.NumIMethods(constraint); m++ {
				c.stubMethod(list[i], T.IMethod(constraint, m), gfi)
			}
		}
		lists = append(lists, list)
	}
	return lists
}

// standInPkg returns the package that a stand in for a type parameter is a type of: the
// one that declares the template, or, where the constraint lists a method whose name
// is not exported, the package of that method, in which alone a type can declare it.
func (c *checker) standInPkg(param types.Type, pkg int32) int32 {
	T := &c.info.Types
	constraint := T.ParamConstraint(param)
	if constraint == types.Invalid {
		return pkg
	}
	for m := 0; m < T.NumIMethods(constraint); m++ {
		if asked := T.IMethod(constraint, m); !types.Exported(asked.Name) {
			return asked.Pkg
		}
	}
	return pkg
}

// stubMethod gives a stand in type a method that a constraint lists: an entry with the
// signature and no body, which the body of the template calls where it calls the
// method through its type parameter.
func (c *checker) stubMethod(standIn types.Type, asked types.IMethod, gfi int32) {
	T := &c.info.Types
	g := c.info.Funcs[gfi]
	fi := c.shaped(asked.Sig)
	f := c.info.Funcs[fi]
	f.Abstract, f.Value = false, false
	f.Pkg, f.File, f.Decl = g.Pkg, g.File, g.Decl
	f.Name, f.Method, f.RecvType = asked.Name, true, standIn
	// `inout var` is for a receiver that is a slice, an interface value or a function
	// value: a method of any other type that is declared `inout` stands where one
	// listed as `inout var` is asked for.
	whole := asked.Whole && (T.Under(standIn) == types.KindSlice || T.LendsUnder(standIn) || T.CalledUnder(standIn))
	f.Recv = c.add(Object{Kind: ObjVar, Type: standIn, Func: fi, Param: true, Mode: asked.Mode, Whole: whole, state: resolved})
	f.StandIn = StandInReached
	o := c.info.Objects[f.Object]
	o.Name, o.Used = T.String(standIn)+"."+asked.Name, true
	c.info.Objects[f.Object] = o
	c.info.Funcs[fi] = f
	T.AddMethod(standIn, types.Method{Name: asked.Name, Mode: asked.Mode, Whole: whole, Func: fi, Sig: asked.Sig})
}
