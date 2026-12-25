package mir

import (
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/types"
)

// TestPopKeepsToItsPlace hands the verifier programs that take the last element out of a
// slice. The first ones are right. Each of the others makes a mistake that would shorten a
// slice something else owns or still reads, or read an element that is not there; the
// verifier must name it from MIR alone.
func TestPopKeepsToItsPlace(t *testing.T) {
	// add gives a function one more local and returns its number.
	add := func(f *Func, l Local) int32 {
		f.Locals = append(f.Locals, l)
		return int32(len(f.Locals) - 1)
	}
	pop := func(dest Place, base Place) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvPop, Dest: dest, Base: base}
	}
	// ofOwners builds the program of owners with one statement changed.
	ofOwners := func(at int, harm func(p *Program, f *Func, ot ownerTypes) Stmt) func() Program {
		return func() Program {
			p, ot := owners()
			f := &p.Funcs[1]
			s := harm(&p, f, ot)
			f.Blocks[0].Stmts[at] = s
			return p
		}
	}
	// ofLent builds a main.main of the program of lent that borrows from its slice, takes
	// the last element out of a slice, and reads through the borrow.
	ofLent := func(borrow Stmt, from int32) func() Program {
		return func() Program {
			p := lent([]Block{})
			f := &p.Funcs[stMain]
			last := add(f, Local{Kind: LocalTemp, Type: p.Types.Optional(types.Int)})
			read := Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(stN), A: Copy(LocalPlace(borrow.Dest.Root), types.Int)}
			if borrow.Rv == RvWindow || borrow.Flag {
				read = Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(stN), A: Copy(LocalPlace(borrow.Dest.Root), f.Locals[stNums].Type)}
			}
			f.Blocks = []Block{{Stmts: []Stmt{borrow, pop(LocalPlace(last), LocalPlace(from)), read}, Term: Term{Kind: TermReturn}}}
			return p
		}
	}
	// held builds a function whose first local is an interface value, and takes the last
	// element out of the slice that it holds, or puts one into the optional that it holds.
	held := func(into bool) func() Program {
		return func() Program {
			p := lent([]Block{})
			any := p.Types.Interface([]types.IMethod{}, []types.Type{})
			f := &p.Funcs[stMain]
			ints, opt := f.Locals[stNums].Type, p.Types.Optional(types.Int)
			f.Locals[0] = Local{Kind: LocalVar, Name: "a", Type: any}
			last := LocalPlace(add(f, Local{Kind: LocalTemp, Type: opt}))
			from := Place{Root: 0, Proj: []Proj{{Kind: ProjConcrete, Type: ints}}}
			if into {
				last, from = Place{Root: 0, Proj: []Proj{{Kind: ProjConcrete, Type: opt}}}, LocalPlace(stOther)
			}
			f.Blocks = []Block{{Stmts: []Stmt{pop(last, from)}, Term: Term{Kind: TermReturn}}}
			return p
		}
	}
	element := Stmt{Kind: StmtBorrow, Dest: LocalPlace(stE), Base: IndexConst(LocalPlace(stNums), 0)}
	window := Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(stW), Base: LocalPlace(stNums), A: Int(0), B: Int(1)}
	walked := Stmt{Kind: StmtBorrow, Dest: LocalPlace(stHold), Base: LocalPlace(stNums), Flag: true}
	stale := "is used after what it borrows was changed, moved or freed"
	cases := []struct {
		name    string
		program func() Program
		borrows bool // the third pass is asked, and not the first two
		wants   string
	}{
		{"a slice that the function owns", ofOwners(stmtBuild, func(p *Program, f *Func, ot ownerTypes) Stmt {
			return pop(LocalPlace(ownOpt), LocalPlace(ownGrid))
		}), false, ""},
		{"a slice while another one is borrowed", ofLent(element, stOther), true, ""},

		{"something that is no slice", ofOwners(stmtBuild, func(p *Program, f *Func, ot ownerTypes) Stmt {
			return pop(LocalPlace(ownOpt), LocalPlace(ownBox))
		}), false, "the last element is taken out of a struct"},
		{"an element that goes to a place of its own type", ofOwners(stmtBuild, func(p *Program, f *Func, ot ownerTypes) Stmt {
			return pop(LocalPlace(ownB), LocalPlace(ownGrid))
		}), false, "the last element of a [][]int is assigned to a place of type []int"},
		{"an element that goes to an optional of another type", ofOwners(stmtBuild, func(p *Program, f *Func, ot ownerTypes) Stmt {
			return pop(LocalPlace(ownOpt), LocalPlace(ownA))
		}), false, "the last element of a []int is assigned to a place of type []int?"},
		{"an element that goes to a part of what holds the slice", ofOwners(stmtSpare, func(p *Program, f *Func, ot ownerTypes) Stmt {
			both := p.Types.Struct([]types.Field{{Name: "grid", Type: ot.grid}, {Name: "last", Type: ot.opt}})
			local := add(f, Local{Kind: LocalVar, Name: "both", Type: both})
			f.Blocks[0].Stmts[stmtWindow+1] = Stmt{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(local), A: Zero(both)}
			return pop(Field(LocalPlace(local), 1), Field(LocalPlace(local), 0))
		}), false, "the last element of a slice goes to a part of what holds the slice"},
		{"a slice that was borrowed for reading", ofOwners(stmtBuild, func(p *Program, f *Func, ot ownerTypes) Stmt {
			ref := add(f, Local{Kind: LocalTemp, Type: ot.grid, Ref: true, Dependent: true})
			f.Blocks[0].Stmts[stmtWindow+1] = Stmt{Kind: StmtBorrow, Dest: LocalPlace(ref), Base: LocalPlace(ownGrid)}
			return pop(LocalPlace(ownOpt), LocalPlace(ref))
		}), false, "a write through _15, which was not lent for writing"},
		{"a slice in a package variable, once main runs", ofOwners(stmtSpare, func(p *Program, f *Func, ot ownerTypes) Stmt {
			last := add(f, Local{Kind: LocalTemp, Type: p.Types.Optional(types.Int)})
			return pop(LocalPlace(last), Field(GlobalPlace(1), 0))
		}), false, "the package variable main.names is written after the program is initialized"},
		{"a window", ofOwners(stmtSpare, func(p *Program, f *Func, ot ownerTypes) Stmt {
			last := add(f, Local{Kind: LocalTemp, Type: p.Types.Optional(types.Int)})
			f.Blocks[0].Stmts[stmtWindow].Mut = true
			return pop(LocalPlace(last), LocalPlace(ownWindow))
		}), false, "what _4 only borrows is exchanged or given another length"},
		{"a slice that a parameter was lent for writing its elements", func() Program {
			p, _ := growers()
			f := &p.Funcs[growPut]
			last := add(f, Local{Kind: LocalTemp, Type: p.Types.Optional(types.Int)})
			f.Blocks[0].Stmts[0] = pop(LocalPlace(last), LocalPlace(0))
			return p
		}, false, "main.put, the parameters: the slice that _0 is a window of is replaced, given another length, or lent as the variable that owns it"},
		{"an element read where the slice may have been empty", func() Program {
			p, ct := choices()
			f := &p.Funcs[0]
			xs := add(f, Local{Kind: LocalVar, Name: "xs", Type: p.Types.Slice(types.Int)})
			f.Blocks[2].Stmts = []Stmt{
				{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(xs), A: Int(2), B: Int(2)},
				{Kind: StmtAssign, Rv: RvBuild, Dest: LocalPlace(2), Alt: AltPresent, Args: []Operand{Int(1)}},
				pop(LocalPlace(2), LocalPlace(xs)),
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Payload(2, AltPresent), types.Int)},
			}
			_ = ct
			return p
		}, false, "_2 is used as its alternative some, which it is not known to hold here"},
		{"an element that a borrow refers to, read after the switch on it", func() Program {
			p, ct := choices()
			f := &p.Funcs[0]
			opts := add(f, Local{Kind: LocalVar, Name: "opts", Type: p.Types.Slice(ct.opt)})
			r := add(f, Local{Kind: LocalVar, Name: "r", Type: ct.opt, Ref: true, Dependent: true})
			last := add(f, Local{Kind: LocalTemp, Type: p.Types.Optional(ct.opt)})
			f.Blocks[0].Stmts = append(f.Blocks[0].Stmts, Stmt{Kind: StmtAssign, Rv: RvMakeSlice, Dest: LocalPlace(opts), A: Int(2), B: Int(2)},
				Stmt{Kind: StmtBorrow, Dest: LocalPlace(r), Base: IndexConst(LocalPlace(opts), 1)})
			f.Blocks[0].Term.A = Copy(LocalPlace(r), ct.opt)
			f.Blocks[2].Stmts = []Stmt{
				pop(LocalPlace(last), LocalPlace(opts)),
				{Kind: StmtAssign, Rv: RvUse, Dest: LocalPlace(1), A: Copy(Payload(r, AltPresent), types.Int)},
			}
			return p
		}, false, "_8 is used as its alternative some, which it is not known to hold here"},
		{"a slice that an interface value holds, without a borrow of it", held(false), false,
			"what an interface value holds is changed as a whole, and not through a borrow of the interface value"},
		{"an element that goes into what an interface value holds", held(true), false,
			"what an interface value holds is written to"},
		{"a slice while an element is borrowed", ofLent(element, stNums), true, stale},
		{"a slice while a window of it is in use", ofLent(window, stNums), true, stale},
		{"a slice while a loop holds it", ofLent(walked, stNums), true, stale},
		{"a window, asked of the third pass", ofLent(window, stW), true, "what a local refers to is taken out of it, as if the local owned it"},
	}
	for _, c := range cases {
		p := c.program()
		problems := []string{}
		if c.borrows {
			problems = VerifyBorrows(p)
		} else {
			problems = Verify(p)
		}
		text := strings.Join(problems, "\n")
		switch {
		case c.wants == "" && len(problems) > 0:
			t.Errorf("%s: the program is right, and the verifier says: %s", c.name, text)
		case c.wants != "" && !strings.Contains(text, c.wants):
			t.Errorf("%s: the verifier says %q, and should say: %s", c.name, text, c.wants)
		}
	}
}
