package check

import (
	"github.com/comeback-lang/comeback/internal/types"
)

// This file has what the checker does for a struct that embeds an interface type.
//
// A call that the program writes, `c.Read(p)` for a `c` with an embedded `Conn`, is read as `c.Conn.Read(p)`
// (see namedField), and nothing that follows knows the difference. Where no call names the field there is
// nothing to read in that way: a method table of the struct, and a function with type parameters that is given
// the struct for one of them. For those each method of the interface gets a function that calls it on the
// value it is given, as a method that a person would write for the struct and that does no more than that. It
// belongs to the interface type, so all structs that embed the interface share it, and it is found
// through the path to the field as a method of an embedded struct is.

// promotesIn notes that a value of a type is stored in an interface value, or looked for in one: what it has from
// the interface types that it embeds stands in the method table then, and is called with no field named.
func (c *checker) promotesIn(t types.Type) {
	T := &c.info.Types
	if t == types.Invalid || c.promoting[t] || T.Mentions(t) {
		return
	}
	c.promoting[t] = true
	switch T.Under(t) {
	case types.KindShared:
		c.promotesIn(T.Elem(T.Underlying(t)))
	case types.KindStruct:
		for i := 0; i < T.NumFields(t) && !T.IsCell(t); i++ {
			f := T.Field(t, i)
			if !f.Embedded {
				continue
			}
			if T.IsInterface(f.Type) {
				c.promotes(f.Type)
			} else {
				c.promotesIn(f.Type)
			}
		}
	}
}

// promotes asks for the functions that call the methods of an interface type for the structs that embed it.
func (c *checker) promotes(iface types.Type) {
	T := &c.info.Types
	if c.promoted[iface] || T.Mentions(iface) {
		return
	}
	c.promoted[iface] = true
	c.promotedList = append(c.promotedList, iface)
	if T.IsUnion(iface) {
		// The function calls the method of the member that the value holds.
		c.stores(iface)
	}
}

// forwards makes the functions that promotes asked for, when every interface type has the declarations of its
// methods (see adoptAll). A method that the interface lists as `sink` is not promoted, and gets none.
func (c *checker) forwards() {
	T := &c.info.Types
	for _, iface := range c.promotedList {
		for i := 0; i < T.NumIMethods(iface); i++ {
			if asked := T.IMethod(iface, i); asked.Mode != types.ModeSink && c.info.Funcs[asked.Func].Sig != types.Invalid {
				T.SetForward(iface, i, c.forward(iface, i, asked))
			}
		}
	}
}

// forward makes the function that calls method i of an interface type on its receiver, a value of that type which
// is lent as the interface lists the method. What the method is given, and what it returns, is that of the listed one.
func (c *checker) forward(iface types.Type, i int, asked types.IMethod) int32 {
	fi := int32(len(c.info.Funcs))
	like := c.info.Funcs[asked.Func]
	own := func(of int32) int32 {
		o := c.info.Objects[of]
		o.Func = fi
		return c.add(o)
	}
	f := Func{
		Name: like.Name, Method: true, RecvType: iface, Sig: like.Sig, Fails: like.Fails, Err: like.Err, Outer: -1,
		Pkg: c.goal, File: int32(c.firstFile(c.goal)), Params: []int32{}, Results: []int32{}, Forwards: iface, Slot: int32(i),
	}
	f.Object = c.add(Object{Kind: ObjFunc, Name: like.Name, Type: like.Sig, Func: fi, Pkg: c.goal, state: resolved})
	// A union is lent with `inout` also where it lists the method with `inout var`, which speaks of its members.
	whole := asked.Whole && !c.info.Types.IsUnion(iface)
	f.Recv = c.add(Object{Kind: ObjVar, Type: iface, Func: fi, Param: true, Mode: asked.Mode, Whole: whole, Used: true, state: resolved})
	for _, p := range like.Params {
		f.Params = append(f.Params, own(p))
	}
	for _, r := range like.Results {
		f.Results = append(f.Results, own(r))
	}
	c.info.Funcs = append(c.info.Funcs, f)
	return fi
}

// throughPromoted notes that a declaration calls a method that a struct has from an interface type it embeds: what
// that reaches is what a call on a value of the interface type does.
func (c *checker) throughPromoted(from int32, sel types.Selection, bound bool) {
	c.promotes(sel.Recv)
	if from != 0 {
		c.callsOn(from, sel.Recv, sel.Asked.Name, sel.Asked.Pkg, bound)
	}
}
