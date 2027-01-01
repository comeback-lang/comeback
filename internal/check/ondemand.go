package check

import (
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file finds the functions of the packages that come with cb which a program reaches: their bodies are
// checked, and no others. A program is compiled with the whole package `runtime`, and most of it is for
// what most programs do not do. What a package declares is known all the same, its types, its signatures and its
// constants, and its package variables get their values. The tests of cb follow every body on every target.
//
// Bodies that are read ask for more: the functions they name, the methods of a type whose value they
// store in an interface value or look for in one, the cleanup methods of the types they name, and what a `go`,
// a channel, `recover` and a loop over a function ask of the package `runtime`. An instance is made when the bodies
// have been read. So all methods of a type are asked for where it is given to a function with type parameters, or to a
// type with type parameters whose cleanup method no code names, and those of each member of a union that is looked into
// where a type parameter stands.
//
// A function that is missing here is no mistake that could reach a program: it is marked (Func.Unread), and
// a build that comes upon it reads every body instead (build.belowTypes).

// demand is what the checker knows of the functions that are read on demand.
type demand struct {
	on     bool // some package is read so (Package.OnDemand)
	found  map[int32]bool
	list   []int32 // those that are found, in that order
	met    map[types.Type]bool
	uses   int // how many of the types that declarations name were looked at for cleanup methods
	freed  map[types.Type]bool
	chosen bool // a `select` was read
	// runtime has the functions of the package `runtime` by name.
	runtime map[string]int32
}

// needs asks for the body of a function, which for an instance is the one of its template.
func (c *checker) needs(fi int32) {
	if !c.demand.on || fi < 0 {
		return
	}
	if of := c.info.Funcs[fi].Of; of != 0 {
		fi = of - 1
	}
	if c.demand.found[fi] || !c.onDemand(c.info.Funcs[fi].Pkg) {
		return
	}
	c.demand.found[fi] = true
	c.demand.list = append(c.demand.list, fi)
}

// onDemand reports whether the bodies of a package are read on demand.
func (c *checker) onDemand(pkg int32) bool {
	return pkg >= 0 && c.info.Packages[pkg].OnDemand
}

// needsRuntime asks for a function of the package `runtime`, which not every target has.
func (c *checker) needsRuntime(name string) {
	if fi, ok := c.demand.runtime[name]; ok {
		c.needs(fi)
	}
}

// needsMethods asks for every method of a type, and of all types that it is made of.
func (c *checker) needsMethods(t types.Type) {
	T := &c.info.Types
	if !c.demand.on || t == types.Invalid || c.demand.met[t] {
		return
	}
	c.demand.met[t] = true
	if c.onDemand(T.Package(t)) {
		of := t
		if origin := T.Origin(t); origin != types.Invalid {
			of = origin
		}
		for _, m := range T.Methods(of) {
			c.needs(m.Func)
		}
	}
	for _, arg := range T.TypeArgs(t) {
		c.needsMethods(arg)
	}
	u := T.Underlying(t)
	switch T.Kind(u) {
	case types.KindSlice, types.KindArray, types.KindOptional, types.KindPointer, types.KindShared, types.KindChan, types.KindRaw:
		c.needsMethods(T.Elem(u))
	case types.KindMap:
		c.needsMethods(T.Key(u))
		c.needsMethods(T.Elem(u))
	case types.KindResult:
		c.needsMethods(T.Elem(u))
		c.needsMethods(T.Err(u))
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			c.needsMethods(T.Field(u, i).Type)
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			c.needsMethods(T.At(u, i))
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			c.needsMethods(T.Member(u, i))
		}
	}
}

// needsCleanups asks for the cleanup methods that may run in the declarations read so far (see throughCleanups).
func (c *checker) needsCleanups() {
	for ; c.demand.uses < len(c.typeUses); c.demand.uses++ {
		c.needsCleanupsOf(c.typeUses[c.demand.uses].typ)
	}
}

// needsCleanupsOf asks for the cleanup methods of a type and of all types that a value of it may lead to. Those
// that run when such a value dies are not enough (see types.Cleaned): what a function value or a method of an
// interface returns, and what a raw pointer leads to, is a value of a type that the declaration need not name.
func (c *checker) needsCleanupsOf(t types.Type) {
	T := &c.info.Types
	if t == types.Invalid || c.demand.freed[t] {
		return
	}
	c.demand.freed[t] = true
	if sel := T.Lookup(t, types.Cleanup); sel.Kind == types.MethodSel && len(sel.Path) == 0 {
		c.needs(sel.Method.Func)
		for _, arg := range T.TypeArgs(t) {
			c.needsMethods(arg)
		}
	}
	for _, arg := range T.TypeArgs(t) {
		c.needsCleanupsOf(arg)
	}
	u := T.Underlying(t)
	switch T.Kind(u) {
	case types.KindSlice, types.KindArray, types.KindOptional, types.KindPointer, types.KindShared, types.KindChan, types.KindRaw, types.KindBorrow:
		c.needsCleanupsOf(T.Elem(u))
	case types.KindMap:
		c.needsCleanupsOf(T.Key(u))
		c.needsCleanupsOf(T.Elem(u))
	case types.KindResult:
		c.needsCleanupsOf(T.Elem(u))
		c.needsCleanupsOf(T.Err(u))
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			c.needsCleanupsOf(T.Field(u, i).Type)
		}
	case types.KindTuple:
		for i := 0; i < T.Count(u); i++ {
			c.needsCleanupsOf(T.At(u, i))
		}
	case types.KindFunc:
		for i := 0; i < T.Count(u); i++ {
			c.needsCleanupsOf(T.At(u, i))
		}
		c.needsCleanupsOf(T.Results(u))
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			c.needsCleanupsOf(T.Member(u, i))
		}
		for i := 0; i < T.NumIMethods(u); i++ {
			c.needsCleanupsOf(T.IMethod(u, i).Sig)
		}
	}
}

// needsChannels asks for what the package `runtime` does for channels, once the program has one: see emit.Roots.
func (c *checker) needsChannels() {
	T := &c.info.Types
	has := c.demand.chosen
	for t := 0; t < T.NumTypes() && !has; t++ {
		has = T.Kind(types.Type(t)) == types.KindChan
	}
	if !has {
		return
	}
	for _, name := range rtir.AskedByChannels() {
		c.needsRuntime(name)
	}
}

// bodies checks the body of every function but of those that are read on demand, and then of each of these that
// what was read asks for.
func (c *checker) bodies() {
	last := int32(len(c.info.Funcs))
	for fi := int32(0); fi < last; fi++ {
		if f := c.info.Funcs[fi]; c.onDemand(f.Pkg) && c.info.Packages[f.Pkg].Path == "runtime" && !f.Method && !f.Lit {
			c.demand.runtime[f.Name] = fi
		}
	}
	for fi := int32(0); fi < last; fi++ {
		if !c.onDemand(c.info.Funcs[fi].Pkg) {
			c.bodyAt(fi)
		}
	}
	if c.demand.on {
		for _, fi := range c.info.Inits {
			c.needs(fi)
		}
		if c.builds {
			for _, name := range rtir.AskedAlways() {
				c.needsRuntime(name)
			}
		}
		for _, o := range c.info.Objects {
			if o.Kind == ObjVar && o.Func == -1 {
				c.needsCleanupsOf(o.Type) // that of a package variable without a value is in no declaration's list
			}
		}
		starts, starting := c.demand.runtime[rtir.Start]
		for next := 0; ; next++ {
			if next == len(c.demand.list) {
				c.needsCleanups()
				c.needsChannels()
			}
			if next == len(c.demand.list) {
				break
			}
			fi := c.demand.list[next]
			if starting && fi == starts {
				for _, name := range rtir.AskedByGoroutines() {
					c.needsRuntime(name)
				}
			}
			c.bodyAt(fi)
		}
		for fi := int32(0); fi < last; fi++ {
			f := c.info.Funcs[fi]
			c.info.Funcs[fi].Unread = c.onDemand(f.Pkg) && !c.demand.found[fi] && !f.Extern && !f.Lit && !f.Abstract
		}
	}
	c.fn = -1
	c.depends = 0
	c.checkValueUses()
	c.enterFile(c.firstFile(c.goal))
	c.current = c.pkg
}
