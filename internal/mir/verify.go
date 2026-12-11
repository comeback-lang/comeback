package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/types"
)

// Verify checks that a program in MIR is well formed: every block ends, every jump
// has a target, every place exists, the types of each statement agree, and every
// index into a slice or string was checked with no call since. It returns
// one line for each problem found. A problem is always a defect of the compiler, never
// of the program that was compiled.
func Verify(p Program) []string {
	v := verifier{p: p, problems: []string{}}
	if int(p.Main) < 0 || int(p.Main) >= len(p.Funcs) {
		v.problems = append(v.problems, "the program has no main function")
	}
	for _, f := range p.Start {
		if int(f) < 0 || int(f) >= len(p.Funcs) {
			v.problems = append(v.problems, "a start function does not exist")
		}
	}
	for i := range p.Funcs {
		v.f = p.Funcs[i]
		before := len(v.problems)
		v.function()
		if len(v.problems) == before {
			// Only a function that is well formed can be followed along its paths.
			v.fresh()
		}
	}
	return v.problems
}

// constIndex returns the value of a constant operand used as an index.
func constIndex(o Operand) (int64, bool) {
	i, ok := constant.ToInt(o.Value)
	if !ok {
		return 0, false
	}
	return int64(i.Uint64()), true
}

type verifier struct {
	p        Program
	f        Func
	where    string
	problems []string
}

func (v *verifier) fail(text string) {
	v.problems = append(v.problems, v.f.Name+", "+v.where+": "+text)
}

// same reports whether two types hold the same values: they are identical, or one is
// a named type and the other its underlying type.
func (v *verifier) same(a types.Type, b types.Type) bool {
	return v.p.Types.Underlying(a) == v.p.Types.Underlying(b)
}

func (v *verifier) kind(t types.Type) types.Kind {
	return v.p.Types.Under(t)
}

func (v *verifier) name(t types.Type) string {
	return v.p.Types.String(t)
}

func (v *verifier) function() {
	T := v.p.Types
	v.where = "signature"
	if len(v.f.Blocks) == 0 {
		v.fail("no blocks")
	}
	for i, l := range v.f.Locals {
		if l.Type == types.Invalid || T.IsUntyped(l.Type) || T.Kind(l.Type) == types.KindTuple {
			v.fail("local _" + strconv.Itoa(i) + " has the type " + v.name(l.Type))
		}
	}
	for _, list := range [][]int32{v.f.Params, v.f.Results} {
		for _, l := range list {
			if int(l) < 0 || int(l) >= len(v.f.Locals) {
				v.fail("a parameter or result is not a local")
			}
		}
	}
	for i, block := range v.f.Blocks {
		for j, s := range block.Stmts {
			v.where = "b" + strconv.Itoa(i) + " statement " + strconv.Itoa(j)
			v.stmt(s)
		}
		v.where = "b" + strconv.Itoa(i) + " terminator"
		v.term(block.Term)
	}
}

// place checks a place and returns its type, or the invalid type.
func (v *verifier) place(place Place) types.Type {
	if place.Global {
		if int(place.Root) < 0 || int(place.Root) >= len(v.p.Globals) {
			v.fail("no such package variable")
			return types.Invalid
		}
	} else if int(place.Root) < 0 || int(place.Root) >= len(v.f.Locals) {
		v.fail("no such local")
		return types.Invalid
	}
	t := RootType(v.p, v.f, place)
	for _, step := range place.Proj {
		if step.Kind == ProjIndex && step.Local >= 0 {
			if int(step.Local) >= len(v.f.Locals) {
				v.fail("an index is not a local")
				return types.Invalid
			}
			if l := v.f.Locals[step.Local]; l.Type != types.Int || l.Ref {
				v.fail("an index has the type " + v.name(l.Type) + ", not int")
			}
		}
		next := Step(v.p.Types, t, step)
		if next == types.Invalid {
			v.fail("a projection does not apply to " + v.name(t))
			return types.Invalid
		}
		t = next
	}
	return t
}

// operand checks an operand and returns its type, or the invalid type.
func (v *verifier) operand(o Operand) types.Type {
	T := v.p.Types
	if o.Type == types.Invalid || T.IsUntyped(o.Type) {
		v.fail("an operand has the type " + v.name(o.Type))
		return types.Invalid
	}
	switch o.Kind {
	case OperandConst:
		ok := false
		switch o.Value.Kind {
		case constant.Bool:
			ok = T.IsBoolean(o.Type)
		case constant.String:
			ok = T.IsString(o.Type)
		case constant.Integer, constant.Float:
			ok = T.IsNumeric(o.Type)
		}
		if !ok {
			v.fail("the constant " + o.Value.String() + " cannot have the type " + v.name(o.Type))
		}
	case OperandCopy:
		t := v.place(o.Place)
		if t != types.Invalid && !v.same(t, o.Type) {
			v.fail("an operand of type " + v.name(o.Type) + " copies a place of type " + v.name(t))
		}
	case OperandZero:
	default:
		v.fail("an operand is missing")
		return types.Invalid
	}
	return o.Type
}

func (v *verifier) integer(o Operand, what string) {
	if t := v.operand(o); t != types.Invalid && t != types.Int {
		v.fail(what + " has the type " + v.name(t) + ", not int")
	}
}

func (v *verifier) stmt(s Stmt) {
	T := v.p.Types
	switch s.Kind {
	case StmtPrint:
		for _, arg := range s.Args {
			if t := v.operand(arg); t != types.Invalid && !T.IsBasic(T.Underlying(t)) {
				v.fail("print of a value of type " + v.name(t))
			}
		}
		return
	case StmtDelete:
		if t := v.place(s.Base); t != types.Invalid {
			if v.kind(t) != types.KindMap {
				v.fail("delete from a " + v.name(t))
			} else if k := v.operand(s.A); k != types.Invalid && !v.same(k, T.Key(T.Underlying(t))) {
				v.fail("delete with a key of type " + v.name(k))
			}
		}
		return
	case StmtClear:
		if t := v.place(s.Base); t != types.Invalid && v.kind(t) != types.KindMap && v.kind(t) != types.KindSlice {
			v.fail("clear of a " + v.name(t))
		}
		return
	}
	dest := v.place(s.Dest)
	if dest == types.Invalid {
		return
	}
	agree := func(t types.Type, what string) {
		if t != types.Invalid && !v.same(dest, t) {
			v.fail(what + " of type " + v.name(t) + " is assigned to a place of type " + v.name(dest))
		}
	}
	mapBase := func() types.Type {
		t := v.place(s.Base)
		if t != types.Invalid && v.kind(t) != types.KindMap {
			v.fail("a map operation on a " + v.name(t))
			return types.Invalid
		}
		return T.Underlying(t)
	}
	switch s.Rv {
	case RvUse:
		agree(v.operand(s.A), "a value")
	case RvUnary:
		agree(v.operand(s.A), "the operand")
		if s.Op != OpNeg && s.Op != OpNot && s.Op != OpCompl {
			v.fail("a unary rvalue with a binary operator")
		}
	case RvBinary:
		a, b := v.operand(s.A), v.operand(s.B)
		if a == types.Invalid || b == types.Invalid {
			return
		}
		switch s.Op {
		case OpShl, OpShr:
			agree(a, "the shifted value")
			if !T.IsInteger(T.Underlying(b)) {
				v.fail("a shift count of type " + v.name(b))
			}
		case OpEq, OpNe, OpLt, OpLe, OpGt, OpGe:
			if !v.same(a, b) {
				v.fail("a comparison of " + v.name(a) + " with " + v.name(b))
			}
			if !T.IsBoolean(T.Underlying(dest)) {
				v.fail("a comparison is assigned to a place of type " + v.name(dest))
			}
		case OpAdd, OpSub, OpMul, OpDiv, OpRem, OpAnd, OpOr, OpXor, OpAndNot, OpMin, OpMax:
			agree(a, "the left operand")
			agree(b, "the right operand")
		default:
			v.fail("a binary rvalue with a unary operator")
		}
	case RvConvert:
		v.operand(s.A)
	case RvLen:
		if t := v.operand(s.A); t != types.Invalid {
			if k := v.kind(t); k != types.KindString && k != types.KindSlice && k != types.KindMap {
				v.fail("the length of a " + v.name(t))
			}
		}
		agree(types.Int, "a length")
	case RvCap:
		if t := v.operand(s.A); t != types.Invalid && v.kind(t) != types.KindSlice {
			v.fail("the capacity of a " + v.name(t))
		}
		agree(types.Int, "a capacity")
	case RvMakeMap:
		if v.kind(dest) != types.KindMap {
			v.fail("a new map is assigned to a place of type " + v.name(dest))
		}
	case RvMakeSlice:
		v.integer(s.A, "the length of a new slice")
		v.integer(s.B, "the capacity of a new slice")
		if v.kind(dest) != types.KindSlice {
			v.fail("a new slice is assigned to a place of type " + v.name(dest))
		}
	case RvWindow:
		v.integer(s.A, "a low bound")
		v.integer(s.B, "a high bound")
		base := v.place(s.Base)
		if base == types.Invalid {
			return
		}
		switch v.kind(base) {
		case types.KindString:
			agree(base, "a part of a string")
		case types.KindSlice:
			agree(base, "a window")
		case types.KindArray:
			if v.kind(dest) != types.KindSlice || T.Elem(T.Underlying(dest)) != T.Elem(T.Underlying(base)) {
				v.fail("a window of " + v.name(base) + " is assigned to a place of type " + v.name(dest))
			}
		default:
			v.fail("a window of a " + v.name(base))
		}
	case RvGrow:
		agree(v.operand(s.A), "a slice")
		v.integer(s.B, "a count of elements")
		if v.kind(dest) != types.KindSlice {
			v.fail("a grown slice is assigned to a place of type " + v.name(dest))
		}
	case RvAppend:
		agree(v.operand(s.A), "a slice")
		if b := v.operand(s.B); b != types.Invalid && v.kind(b) != types.KindSlice && v.kind(b) != types.KindString {
			v.fail("the elements of a " + v.name(b) + " are appended")
		}
	case RvCopy:
		a, b := v.operand(s.A), v.operand(s.B)
		if a != types.Invalid && v.kind(a) != types.KindSlice {
			v.fail("copy into a " + v.name(a))
		}
		if b != types.Invalid && v.kind(b) != types.KindSlice && v.kind(b) != types.KindString {
			v.fail("copy from a " + v.name(b))
		}
		agree(types.Int, "a count")
	case RvMapEntry:
		m := mapBase()
		k := v.operand(s.A)
		if m == types.Invalid || k == types.Invalid {
			return
		}
		if !v.same(k, T.Key(m)) {
			v.fail("a key of type " + v.name(k) + " for a " + v.name(m))
		}
		if s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Ref {
			v.fail("a map entry is assigned to something that is not a ref local")
		}
		agree(T.Elem(m), "a map entry")
	case RvMapEnd:
		mapBase()
		agree(types.Int, "a position")
	case RvMapNext:
		mapBase()
		v.integer(s.A, "a position")
		v.integer(s.B, "a position")
		agree(types.Int, "a position")
	case RvMapKey, RvMapValue:
		m := mapBase()
		v.integer(s.A, "a position")
		if m == types.Invalid {
			return
		}
		if s.Rv == RvMapKey {
			agree(T.Key(m), "a key")
		} else {
			agree(T.Elem(m), "a map value")
		}
	case RvDecode:
		if t := v.operand(s.A); t != types.Invalid && v.kind(t) != types.KindString {
			v.fail("a character is decoded from a " + v.name(t))
		}
		v.integer(s.B, "a byte position")
		agree(types.Int, "a decoded character")
	default:
		v.fail("an unknown rvalue")
	}
}

func (v *verifier) target(block int32) {
	if int(block) < 0 || int(block) >= len(v.f.Blocks) {
		v.fail("a jump to a block that does not exist")
	}
}

func (v *verifier) term(t Term) {
	T := v.p.Types
	switch t.Kind {
	case TermGoto:
		v.target(t.Then)
	case TermBranch:
		v.target(t.Then)
		v.target(t.Else)
		if c := v.operand(t.A); c != types.Invalid && !T.IsBoolean(T.Underlying(c)) {
			v.fail("a branch on a value of type " + v.name(c))
		}
	case TermReturn, TermUnreachable:
	case TermCall:
		v.target(t.Then)
		if int(t.Func) < 0 || int(t.Func) >= len(v.p.Funcs) {
			v.fail("a call of a function that does not exist")
			return
		}
		callee := v.p.Funcs[t.Func]
		if len(t.Args) != len(callee.Params) {
			v.fail("a call of " + callee.Name + " with " + strconv.Itoa(len(t.Args)) + " arguments")
			return
		}
		for i, arg := range t.Args {
			param := callee.Locals[callee.Params[i]]
			a := v.operand(arg.Value)
			if a != types.Invalid && !v.same(a, param.Type) {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " has the type " + v.name(a))
			}
			if arg.Ref != param.Ref {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " is passed the wrong way")
			}
			if arg.Ref && arg.Value.Kind != OperandCopy {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " is not a place")
			}
		}
		if len(t.Dests) != len(callee.Results) {
			v.fail("a call of " + callee.Name + " with " + strconv.Itoa(len(t.Dests)) + " places for its results")
			return
		}
		for i, d := range t.Dests {
			dt := v.place(d)
			if d.Global || len(d.Proj) > 0 || v.f.Locals[d.Root].Ref {
				v.fail("a result of " + callee.Name + " does not go to a plain local")
			}
			if rt := callee.Locals[callee.Results[i]].Type; dt != types.Invalid && !v.same(dt, rt) {
				v.fail("result " + strconv.Itoa(i+1) + " of " + callee.Name + " goes to a place of type " + v.name(dt))
			}
		}
	case TermAssert:
		v.target(t.Then)
		x := v.operand(t.X)
		switch t.Panic {
		case PanicIndex, PanicSliceHigh, PanicSliceLow, PanicMakeCap:
			v.integer(t.Y, "a bound")
			if x != types.Invalid && x != types.Int {
				v.fail("a checked value has the type " + v.name(x) + ", not int")
			}
		case PanicDivide, PanicShift, PanicMakeLen:
			if x != types.Invalid && !T.IsInteger(T.Underlying(x)) {
				v.fail("a checked value has the type " + v.name(x))
			}
		default:
			v.fail("a check of an unknown kind")
		}
	case TermPanic:
		if m := v.operand(t.A); m != types.Invalid && v.kind(m) != types.KindString {
			v.fail("a panic with a value of type " + v.name(m))
		}
	default:
		v.fail("the block has no terminator")
	}
}
