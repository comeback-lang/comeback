package build

import (
	"slices"
	"testing"

	"github.com/comeback-lang/comeback/internal/mir"
)

// addressedText is a program with the types that the functions of the test look at the address of. Each is
// the type of a parameter of the function types, by which the test finds it.
const addressedText = `package main

import "unsafe"

type Leaf struct {
	a []int
	b int
}

type Alias Leaf

type Row struct{ leaves [4]Leaf }

type Named struct{ rows []Leaf }

type Deep struct {
	one Leaf?
	n   uint8
}

type Union interface{ Deep | int }

type Held struct {
	union Union
	x     int
}

type Locked struct {
	leaf unsafe.Cell[Leaf]
	n    int
}

type Sight view struct {
	leaf Leaf
	n    int
}

func types(a Leaf, b Alias, c Row, d Named, e Deep, f Held, g Sight, h [2]Row, i map[string]Leaf) {}

var kept = Leaf{}

func at(p unsafe.Ptr[Leaf]) uintptr { return uintptr(unsafe.Pointer(p)) }

`

// TestTheAddressesAProgramLooksAt has one function look at one address, and asks of each type whether the
// address may be that of a value of the type, or lie in one. What lies on the heap, in a variable or in a
// cell is never copied, and says nothing of the values that are.
func TestTheAddressesAProgramLooksAt(t *testing.T) {
	leaf := []string{"a", "b", "c", "e", "f", "h"} // the types that have a Leaf in them
	for _, tc := range []struct {
		what string
		text string
		want []string // the parameters of types whose types it may be
	}{
		{"nothing", `func look() {}`, []string{}},
		{"a parameter", `func look(x Leaf) uintptr { return at(unsafe.Addr(&x)) }`, leaf},
		{"a parameter under another name", `func look(x Alias) uintptr { return uintptr(unsafe.Pointer(unsafe.Addr(&x))) }`, leaf},
		{"a field", `func look(x Held) uintptr { return uintptr(unsafe.Pointer(unsafe.Addr(&x.union))) }`, []string{"f"}},
		{"a parameter that is written", `func look(x inout Leaf) uintptr { return at(unsafe.Addr(&x)) }`, leaf},
		{"what a literal captured", `func look(x Leaf) uintptr {
	f := func() uintptr { return at(unsafe.Addr(&x)) }
	return f()
}`, leaf},
		{"a borrow of a part", `func look(x Row) uintptr {
	y := &x.leaves
	z := &y[1]
	return at(unsafe.Addr(&z))
}`, leaf},
		{"a borrow that a call returns", `func first(x Row) Leaf from x { return x.leaves[0] }

func look(x Row) uintptr {
	y := &first(x)
	return at(unsafe.Addr(&y))
}`, leaf},
		{"what a view borrows", `func look(x Sight) uintptr { return at(unsafe.Addr(&x.leaf)) }`, leaf},
		{"what an optional holds", `func look(x Deep) uintptr {
	if y := &x.one {
		return at(unsafe.Addr(&y))
	}
	return 0
}`, leaf},
		{"an element of a slice", `func look(x []Leaf) uintptr { return at(unsafe.Addr(&x[0])) }`, []string{"c", "h"}},
		{"where the elements lie", `func look(x []Leaf) uintptr { return at(unsafe.SliceData(&x)) }`, []string{"c", "h"}},
		{"a variable", `func look() uintptr {
	x := Leaf{}
	return at(unsafe.Addr(&x))
}`, []string{}},
		{"a package variable", `func look() uintptr { return at(unsafe.Addr(&kept)) }`, []string{}},
		{"what a pointer owns", `func look(x *Leaf) uintptr { return at(unsafe.Addr(&*x)) }`, []string{}},
		{"a value that is shared", `func look(x shared Leaf) uintptr { return at(unsafe.Addr(&*x)) }`, []string{}},
		{"what a raw pointer leads to", `func look(x unsafe.Ptr[Leaf]) uintptr {
	unsafe {
		return at(unsafe.Addr(&*x))
	}
}`, []string{}},
		{"what a cell holds", `func look(x unsafe.Cell[Leaf]) uintptr { return at(unsafe.CellData(&x)) }`, []string{}},
		{"a part of what a cell holds", `func look(x Locked) uintptr { return at(unsafe.CellData(&x.leaf)) }`, []string{}},
	} {
		p := loweredText(t, addressedText+tc.text+"\n\nfunc main() {}\n")
		found := mir.FindAddressed(p)
		f := p.Funcs[funcNamed(t, p, "main.types")]
		got := []string{}
		for _, param := range f.Params {
			if found.In(p.Types, f.Locals[param].Type) {
				got = append(got, f.Locals[param].Name)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: the address may be one in %v, want %v", tc.what, got, tc.want)
		}
	}
}
