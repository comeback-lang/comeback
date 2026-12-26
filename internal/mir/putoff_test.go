package mir

import (
	"reflect"
	"testing"
)

// TestPutOff: which functions need no list of their deferred calls, and in which order the calls
// are put off, whatever order the blocks have.
func TestPutOff(t *testing.T) {
	deferred := func(holders ...int32) []Stmt {
		list := []Stmt{}
		for _, h := range holders {
			list = append(list, Stmt{Kind: StmtAssign, Rv: RvDefer, Dest: LocalPlace(h)})
		}
		return list
	}
	to := func(stmts []Stmt, targets ...int32) Block {
		if len(targets) == 0 {
			run := Stmt{Kind: StmtAssign, Rv: RvRunDefers, Dest: LocalPlace(0)}
			return Block{Stmts: append(stmts, run), Term: Term{Kind: TermReturn}}
		}
		if len(targets) == 1 {
			return Block{Stmts: stmts, Term: Term{Kind: TermGoto, Then: targets[0]}}
		}
		return Block{Stmts: stmts, Term: Term{Kind: TermSwitch, Targets: targets}}
	}
	// returns is a way out by a return, behind which the function looks whether a call panicked.
	returns := func(then int32) Block {
		run := Stmt{Kind: StmtAssign, Rv: RvRunDefers, Dest: LocalPlace(0)}
		return Block{Stmts: []Stmt{run}, Term: Term{Kind: TermAssert, Panic: PanicDeferred, Then: then}}
	}
	end := Block{Term: Term{Kind: TermReturn}}
	again := deferred(1)
	again[0].Flag = true
	unwinds := Block{Stmts: deferred(1), Term: Term{Kind: TermCall, Then: 1, Unwind: 2}}
	for _, test := range []struct {
		name   string
		blocks []Block
		want   []int32
	}{
		{"none", []Block{to(nil)}, nil},
		{"one", []Block{to(deferred(1))}, []int32{1}},
		{"two in a row", []Block{to(deferred(2, 1))}, []int32{2, 1}},
		{"on two ways that join", []Block{to(deferred(1), 1, 2), to(deferred(3), 3), to(deferred(2), 3), to(deferred(4))}, []int32{1, 3, 2, 4}},
		{"blocks in another order than the ways", []Block{to(nil, 3), to(deferred(3)), to(deferred(2), 1), to(deferred(1), 2)}, []int32{1, 2, 3}},
		{"behind a loop that comes back above them", []Block{to(nil, 1), to(nil, 2, 3), to(nil, 1), to(deferred(1), 4, 5), to(deferred(2), 5), to(deferred(3))}, []int32{1, 2, 3}},
		{"a loop between them", []Block{to(deferred(1), 2), to(deferred(2)), to(nil, 3, 1), to(nil, 2)}, []int32{1, 2}},
		{"in a loop", []Block{to(again)}, nil},
		{"on a way that comes back", []Block{to(deferred(1), 1), to(deferred(2), 0, 2), to(nil)}, nil},
		{"a block that leads to itself", []Block{to(nil, 1), to(deferred(1), 1, 2), to(nil)}, nil},
		{"one statement at two places", []Block{to(deferred(1), 1), to(deferred(1))}, nil},
		{"on the way of a panic", []Block{unwinds, to(deferred(2)), to(deferred(3))}, []int32{1, 2, 3}},
		{"eight", []Block{to(deferred(1, 2, 3, 4, 5, 6, 7, 8))}, []int32{1, 2, 3, 4, 5, 6, 7, 8}},
		{"nine", []Block{to(deferred(1, 2, 3, 4, 5, 6, 7, 8, 9))}, nil},
		{"six ways out of four", []Block{to(deferred(1, 2, 3, 4), 1, 2, 3, 4, 5, 6), to(nil), to(nil), to(nil), to(nil), to(nil), to(nil)}, []int32{1, 2, 3, 4}},
		{"seven ways out of four", []Block{to(deferred(1, 2, 3, 4), 1, 2, 3, 4, 5, 6, 7), to(nil), to(nil), to(nil), to(nil), to(nil), to(nil), to(nil)}, nil},
		{"two returns out of six", []Block{to(deferred(1, 2, 3, 4, 5, 6), 1, 2), returns(3), returns(3), end}, []int32{1, 2, 3, 4, 5, 6}},
		{"two returns and another way out of six", []Block{to(deferred(1, 2, 3, 4, 5, 6), 1, 2, 3), returns(4), returns(4), to(nil), end}, nil},
	} {
		got, ok := PutOff(Func{Blocks: test.blocks})
		if ok != (test.want != nil) || ok && !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: %v (%v), want %v", test.name, got, ok, test.want)
		}
	}
}
