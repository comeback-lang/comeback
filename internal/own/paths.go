// Package own is the ownership checker. It works on MIR, where every way through a
// function is spelled out, and it reports what it finds in the words of the program.
//
// Its first part, in this file and the next two, follows values: which places hold one
// at each point of a function, which were moved from, and which were never given one.
// A place that may hold no value is not read, lent or given away. The same facts tell
// drop elaboration what there is to free where an owner dies, so that what the checker
// accepts and what the program frees cannot disagree.
package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
)

// A path is a place the analysis keeps a state for: every local, and every part of a
// local that some statement moves on its own, with the parts between the two.
type path struct {
	local  int32
	proj   []mir.Proj
	parent int32 // -1 for a whole local
	kids   []int32
}

// paths holds the paths of one function. The first are the locals, in their order: the
// path of a local has its index.
type paths struct {
	list []path
}

// collect finds the paths of a function.
func collect(f mir.Func) paths {
	ps := paths{list: []path{}}
	for i := range f.Locals {
		ps.list = append(ps.list, path{local: int32(i), proj: []mir.Proj{}, parent: -1, kids: []int32{}})
	}
	note := func(o mir.Operand) {
		if o.Kind == mir.OperandMove && !o.Place.Global && len(o.Place.Proj) > 0 {
			ps.add(o.Place)
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			note(s.A)
			note(s.B)
			for _, arg := range s.Args {
				note(arg)
			}
		}
		note(b.Term.A)
		note(b.Term.X)
		note(b.Term.Y)
		for _, arg := range b.Term.Args {
			note(arg.Value)
		}
	}
	return ps
}

// child returns the part of a path that one more step leads to, or -1.
func (ps *paths) child(at int32, step mir.Proj) int32 {
	for _, k := range ps.list[at].kids {
		p := ps.list[k]
		if p.proj[len(p.proj)-1] == step {
			return k
		}
	}
	return -1
}

// add makes the path of a place, and of every place between it and its local.
func (ps *paths) add(place mir.Place) {
	at := place.Root
	for i, step := range place.Proj {
		next := ps.child(at, step)
		if next < 0 {
			proj := []mir.Proj{}
			for k := 0; k <= i; k++ {
				proj = append(proj, place.Proj[k])
			}
			ps.list = append(ps.list, path{local: place.Root, proj: proj, parent: at, kids: []int32{}})
			next = int32(len(ps.list) - 1)
			kids := ps.list[at].kids
			kids = append(kids, next)
			ps.list[at].kids = kids
		}
		at = next
	}
}

// find returns the longest path that a place lies in, and whether the place is that
// path itself. A place that is a part of the path, with no path of its own, is never
// moved on its own.
func (ps *paths) find(place mir.Place) (int32, bool) {
	at := place.Root
	for _, step := range place.Proj {
		next := ps.child(at, step)
		if next < 0 {
			return at, false
		}
		at = next
	}
	return at, true
}

// place returns the place a path stands for.
func (ps *paths) place(at int32) mir.Place {
	p := ps.list[at]
	return mir.Place{Root: p.local, Proj: p.proj}
}
