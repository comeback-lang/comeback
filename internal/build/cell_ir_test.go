package build

import (
	"strconv"
	"strings"
	"testing"
)

// cellProgram lends, boxes and calls through an interface a struct that holds a cell,
// and beside it a struct of the same size that holds none.
const cellProgram = `package main

import "unsafe"

type Counter struct {
	n unsafe.Cell[int32]
}

type Plain struct {
	n int32
}

type Named interface {
	Name() int
}

func (c Counter) Name() int { return 1 }

func (p Plain) Name() int { return 2 }

func show(n Named) int { return n.Name() }

func look(c Counter) int { return c.Name() }

func see(p Plain) int { return p.Name() }

func main() {
	c := Counter{}
	p := Plain{}
	println(show(c), show(p), look(c), see(p))
	var kept Named = c
	var held Named = p
	println(kept.Name(), held.Name())
}
`

// TestAValueThatHoldsACellIsLentWhereItIs reads the module of a program that lends a
// struct with a cell (critique of milestone 6, finding 1). What is written through the
// cell must be seen by every holder of the value, so the value is never handed over as
// a copy of its bytes: a call is given the address of the variable itself, the method
// table's entry passes the address it was given, and an interface value that owns it
// keeps it in a box. The struct without a cell, of the same size, which fits the word
// of an interface value on every target, shows that the test tells the two apart: it
// goes as a value at each of the three sites.
func TestAValueThatHoldsACellIsLentWhereItIs(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, cellProgram, on)
		for _, tc := range []struct {
			what  string
			parts []string
			want  int
		}{
			{"the call is given the variable itself", []string{"call ", " @main.look(ptr %l"}, 1},
			{"the call is given no copy", []string{"call ", " @main.look(ptr %s"}, 0},
			{"a struct without a cell goes as a value", []string{"call ", " @main.see({ i32 } %t"}, 1},
			{"the entry of the method table passes the address it was given", []string{"call ", " @main.Counter.Name(ptr %self)"}, 1},
			{"`see` and the entry give the method a struct without a cell as a value", []string{"call ", " @main.Plain.Name({ i32 } %t"}, 2},
			{"an interface value that owns the struct keeps it in a box", []string{"call ptr @cb.alloc(", "{ { i32 } }"}, 1},
			{"a struct without a cell of this size needs no box", []string{"call ptr @cb.alloc(", "({ i32 },"}, 0},
		} {
			if got := lines(ir, tc.parts...); len(got) != tc.want {
				t.Errorf("%s: %s: %d lines hold %q, want %d:\n%s", name, tc.what, len(got), tc.parts, tc.want, strings.Join(got, "\n"))
			}
		}
	}
}

// atomicProgram runs each of the seven atomic operations on a number of 64 bits, the
// four that a pointer takes on a pointer, and one on a byte.
const atomicProgram = `package main

import "unsafe"

func main() {
	n := int64(1)
	b := uint8(1)
	x := 0
	slot := unsafe.Addr(&x)
	pn, pb, ps := unsafe.Addr(&n), unsafe.Addr(&b), unsafe.Addr(&slot)
	unsafe {
		unsafe.AtomicStore(pn, 2)
		println(unsafe.AtomicLoad(pn), unsafe.AtomicSwap(pn, 3), unsafe.AtomicCompareAndSwap(pn, 3, 4))
		println(unsafe.AtomicAdd(pn, 5), unsafe.AtomicAnd(pn, 6), unsafe.AtomicOr(pn, 7))
		unsafe.AtomicStore(ps, slot)
		println(unsafe.AtomicLoad(ps) == slot, unsafe.AtomicSwap(ps, slot) == slot, unsafe.AtomicCompareAndSwap(ps, slot, slot))
		println(unsafe.AtomicAdd(pb, 1))
	}
}
`

// TestEveryAtomicOperationIsSequentiallyConsistent reads the module of a program that
// uses each atomic operation (decision 15 of milestone 6): each is one instruction of
// LLVM that names the order `seq_cst`, on the type of the storage, at the alignment of
// that type on the target. No atomic instruction of the module is without the order.
func TestEveryAtomicOperationIsSequentiallyConsistent(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, atomicProgram, on)
		word := ", align " + strconv.FormatInt(on.Layout.Pointer, 10)
		for _, tc := range []struct {
			what  string
			parts []string
			want  int
		}{
			{"a load of a number", []string{" = load atomic i64, ptr ", " seq_cst, align 8"}, 1},
			{"a store of a number", []string{"store atomic i64 2, ptr ", " seq_cst, align 8"}, 1},
			{"an exchange of a number", []string{" = atomicrmw xchg ptr ", ", i64 3 seq_cst, align 8"}, 1},
			{"a compare and exchange of a number", []string{" = cmpxchg ptr ", ", i64 3, i64 4 seq_cst seq_cst, align 8"}, 1},
			{"an addition", []string{" = atomicrmw add ptr ", ", i64 5 seq_cst, align 8"}, 1},
			{"an and", []string{" = atomicrmw and ptr ", ", i64 6 seq_cst, align 8"}, 1},
			{"an or", []string{" = atomicrmw or ptr ", ", i64 7 seq_cst, align 8"}, 1},
			{"a load of a pointer", []string{" = load atomic ptr, ptr ", " seq_cst" + word}, 1},
			{"a store of a pointer", []string{"store atomic ptr ", " seq_cst" + word}, 1},
			{"an exchange of a pointer", []string{" = atomicrmw xchg ptr ", ", ptr ", " seq_cst" + word}, 1},
			{"a compare and exchange of a pointer", []string{" = cmpxchg ptr ", ", ptr ", " seq_cst seq_cst" + word}, 1},
			{"an addition to a byte", []string{" = atomicrmw add ptr ", ", i8 1 seq_cst, align 1"}, 1},
		} {
			if got := lines(ir, tc.parts...); len(got) != tc.want {
				t.Errorf("%s: %s: %d lines hold %q, want %d:\n%s", name, tc.what, len(got), tc.parts, tc.want, strings.Join(got, "\n"))
			}
		}
		atomics := 0
		for _, line := range strings.Split(ir, "\n") {
			if !strings.Contains(line, " atomic ") && !strings.Contains(line, "atomicrmw ") && !strings.Contains(line, "cmpxchg ") {
				continue
			}
			atomics++
			if !strings.Contains(line, " seq_cst") {
				t.Errorf("%s: an atomic instruction without the order `seq_cst`: %s", name, line)
			}
		}
		if atomics != 12 {
			t.Errorf("%s: the module holds %d atomic instructions, want the 12 that the program wrote", name, atomics)
		}
	}
}
