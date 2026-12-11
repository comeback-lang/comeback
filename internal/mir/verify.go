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
			v.alive()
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
	for k, step := range place.Proj {
		if step.Kind == ProjPayload && (k > 0 || place.Global || v.f.Locals[place.Root].Ref) {
			v.fail("what an alternative holds is reached through something that is not a plain local")
			return types.Invalid
		}
		if step.Kind == ProjConcrete && (k > 0 || place.Global || v.f.Locals[place.Root].Ref) {
			v.fail("what an interface value holds is reached through something that is not a plain local")
			return types.Invalid
		}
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
		if shared(s.Base) {
			v.fail("what an interface value holds is written to")
		}
		if t := v.place(s.Base); t != types.Invalid {
			if v.kind(t) != types.KindMap {
				v.fail("delete from a " + v.name(t))
			} else if k := v.operand(s.A); k != types.Invalid && !v.same(k, T.Key(T.Underlying(t))) {
				v.fail("delete with a key of type " + v.name(k))
			}
		}
		return
	case StmtClear:
		if shared(s.Base) {
			v.fail("what an interface value holds is written to")
		}
		if t := v.place(s.Base); t != types.Invalid && v.kind(t) != types.KindMap && v.kind(t) != types.KindSlice {
			v.fail("clear of a " + v.name(t))
		}
		return
	}
	dest := v.place(s.Dest)
	if dest == types.Invalid {
		return
	}
	if shared(s.Dest) || shared(s.Base) {
		v.fail("what an interface value holds is written to")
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
			if T.HoldsDynamic(a) {
				v.fail("a comparison of two " + v.name(a) + ", which can panic, is not a terminator")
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
	case RvMapLookup, RvMapTake:
		m := mapBase()
		k := v.operand(s.A)
		if m == types.Invalid || k == types.Invalid {
			return
		}
		if !v.same(k, T.Key(m)) {
			v.fail("a key of type " + v.name(k) + " for a " + v.name(m))
		}
		if v.kind(dest) != types.KindOptional || !v.same(T.Elem(dest), T.Elem(m)) {
			v.fail("what a " + v.name(m) + " holds under a key is assigned to a place of type " + v.name(dest))
		}
		// The entry is written where it goes while the key is still needed, so the key
		// and the map lie elsewhere.
		if (s.A.Kind == OperandCopy && s.A.Place.Global == s.Dest.Global && s.A.Place.Root == s.Dest.Root) || (s.Base.Global == s.Dest.Global && s.Base.Root == s.Dest.Root) {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
	case RvBuild:
		v.build(s, dest)
	case RvTag:
		if t := v.place(s.Base); t != types.Invalid && Alternatives(T, t) == 0 {
			v.fail("the tag of a " + v.name(t))
		}
		agree(types.Int, "a tag")
	case RvInterface:
		a := v.operand(s.A)
		if a == types.Invalid {
			return
		}
		switch {
		case !T.IsDynamic(dest):
			v.fail("a value is stored in a " + v.name(dest) + ", which is no interface value")
		case T.IsInterface(a):
			v.fail("a " + v.name(a) + " is stored in an interface value as if it were of a type that is no interface")
		case T.Implements(a, dest).Kind != types.NoFlaw:
			v.fail("a " + v.name(a) + " is stored in a " + v.name(dest) + ", which it does not implement")
		}
		// The value is built where it goes, so what it is built from lies elsewhere.
		if s.A.Kind == OperandCopy && s.A.Place.Global == s.Dest.Global && s.A.Place.Root == s.Dest.Root {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
	case RvAs, RvAsMaybe:
		a := v.operand(s.A)
		if a == types.Invalid {
			return
		}
		to := dest
		if s.Rv == RvAsMaybe {
			if v.kind(dest) != types.KindOptional {
				v.fail("an interface value that may lack a method is assigned to a place of type " + v.name(dest))
				return
			}
			to = T.Elem(dest)
		}
		if !T.IsDynamic(a) || !T.IsDynamic(to) {
			v.fail("a " + v.name(a) + " is taken as a " + v.name(to))
			return
		}
		if s.A.Kind == OperandCopy && s.A.Place.Global == s.Dest.Global && s.A.Place.Root == s.Dest.Root {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
		if s.Rv == RvAs {
			// Every method the new type asks for is one the old type asks for too.
			for i := 0; i < T.NumIMethods(to); i++ {
				m := T.IMethod(to, i)
				if k := T.IMethodIndex(a, m.Name); k < 0 || T.IMethod(a, k).Sig != m.Sig {
					v.fail("a " + v.name(a) + " is taken as a " + v.name(to) + ", which asks for a method `" + m.Name + "` that it may lack")
				}
			}
		}
	default:
		v.fail("an unknown rvalue")
	}
}

// build checks an RvBuild: the alternative exists, and it is given what it holds.
func (v *verifier) build(s Stmt, dest types.Type) {
	T := v.p.Types
	if int(s.Alt) < 0 || int(s.Alt) >= Alternatives(T, dest) {
		v.fail("a " + v.name(dest) + " is built as an alternative it does not have")
		return
	}
	if Alternatives(T, dest) > MaxAlternatives {
		v.fail("a " + v.name(dest) + " has more alternatives than a tag can tell apart")
		return
	}
	for _, arg := range s.Args {
		// The value is built where it goes, so what it is built from lies elsewhere.
		if arg.Kind == OperandCopy && arg.Place.Global == s.Dest.Global && arg.Place.Root == s.Dest.Root {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
	}
	holds := Holds(T, dest, int(s.Alt))
	parts := []types.Type{}
	switch {
	case holds == types.Invalid:
	case T.Kind(holds) == types.KindTuple:
		for i := 0; i < T.Count(holds); i++ {
			parts = append(parts, T.At(holds, i))
		}
	default:
		parts = append(parts, holds)
	}
	name := AltName(T, dest, int(s.Alt))
	if len(s.Args) != len(parts) {
		v.fail("the alternative " + name + " of " + v.name(dest) + " is built from " + strconv.Itoa(len(s.Args)) + " values")
		return
	}
	for i, arg := range s.Args {
		if t := v.operand(arg); t != types.Invalid && !v.same(t, parts[i]) {
			v.fail("the alternative " + name + " of " + v.name(dest) + " is built from a value of type " + v.name(t))
		}
	}
}

func (v *verifier) target(block int32) {
	if int(block) < 0 || int(block) >= len(v.f.Blocks) {
		v.fail("a jump to a block that does not exist")
	}
}

// shared reports whether a place lies in what an interface value holds.
func shared(place Place) bool {
	return len(place.Proj) > 0 && place.Proj[0].Kind == ProjConcrete
}

// results checks the places the results of a call go to, against the types the callee
// yields.
func (v *verifier) results(dests []Place, yields []types.Type, callee string, args []Arg) {
	// A result never goes to a local that the same call lends: the callee would have
	// two names for one value, and what is known of a plain local rests on its having
	// one.
	for _, d := range dests {
		for _, arg := range args {
			if arg.Ref && arg.Value.Kind == OperandCopy && arg.Value.Place.Global == d.Global && arg.Value.Place.Root == d.Root {
				v.fail("a result of " + callee + " goes to a place that the call lends")
			}
		}
	}
	if len(dests) != len(yields) {
		v.fail("a call of " + callee + " with " + strconv.Itoa(len(dests)) + " places for its results")
		return
	}
	for i, d := range dests {
		dt := v.place(d)
		if dt == types.Invalid {
			continue
		}
		if d.Global || len(d.Proj) > 0 || v.f.Locals[d.Root].Ref {
			v.fail("a result of " + callee + " does not go to a plain local")
		}
		if !v.same(dt, yields[i]) {
			v.fail("result " + strconv.Itoa(i+1) + " of " + callee + " goes to a place of type " + v.name(dt))
		}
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
			if arg.Ref && shared(arg.Value.Place) {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " lends what an interface value holds")
			}
		}
		yields := []types.Type{}
		for _, r := range callee.Results {
			yields = append(yields, callee.Locals[r].Type)
		}
		v.results(t.Dests, yields, callee.Name, t.Args)
	case TermCallMethod:
		v.target(t.Then)
		if len(t.Args) == 0 {
			v.fail("a call through an interface value without the value")
			return
		}
		it := v.operand(t.Args[0].Value)
		if it == types.Invalid {
			return
		}
		if !T.IsDynamic(it) || t.Args[0].Ref || t.Args[0].Value.Kind != OperandCopy {
			v.fail("a call through something that is not an interface value in a place")
			return
		}
		if int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(it) {
			v.fail("a call of a method that " + v.name(it) + " does not ask for")
			return
		}
		m := T.IMethod(it, int(t.Slot))
		name := "(" + v.name(it) + ")." + m.Name
		if len(t.Args)-1 != T.Count(m.Sig) {
			v.fail("a call of " + name + " with " + strconv.Itoa(len(t.Args)-1) + " arguments")
			return
		}
		for i := 1; i < len(t.Args); i++ {
			a := v.operand(t.Args[i].Value)
			if a != types.Invalid && !v.same(a, T.At(m.Sig, i-1)) {
				v.fail("argument " + strconv.Itoa(i) + " of " + name + " has the type " + v.name(a))
			}
			if t.Args[i].Ref {
				v.fail("argument " + strconv.Itoa(i) + " of " + name + " is passed the wrong way")
			}
		}
		yields := []types.Type{}
		for i := 0; i < T.Count(T.Results(m.Sig)); i++ {
			yields = append(yields, T.At(T.Results(m.Sig), i))
		}
		v.results(t.Dests, yields, name, t.Args)
	case TermIs:
		v.target(t.Then)
		v.target(t.Else)
		a := v.operand(t.A)
		if a == types.Invalid {
			return
		}
		if wholeLocal(t.A) < 0 || v.f.Locals[t.A.Place.Root].Ref {
			v.fail("a test of the type of something that is not a plain local")
		}
		switch {
		case !T.IsDynamic(a):
			v.fail("a test of the type a " + v.name(a) + " holds")
		case t.Type == types.Invalid || T.IsInterface(t.Type) || T.IsUntyped(t.Type):
			v.fail("a test for a value of the type " + v.name(t.Type) + " in an interface value")
		case T.Implements(t.Type, a).Kind != types.NoFlaw:
			v.fail("a test for a " + v.name(t.Type) + " in a " + v.name(a) + ", which it does not implement")
		}
	case TermCompare:
		v.target(t.Then)
		x, y := v.operand(t.X), v.operand(t.Y)
		if x == types.Invalid || y == types.Invalid {
			return
		}
		if !v.same(x, y) {
			v.fail("a comparison of " + v.name(x) + " with " + v.name(y))
		}
		if !T.HoldsDynamic(x) || !T.Comparable(x) {
			v.fail("a comparison of two " + v.name(x) + " as if it could panic")
		}
		if t.Op != OpEq && t.Op != OpNe {
			v.fail("a comparison that can panic with an operator that is not == or !=")
		}
		v.results(t.Dests, []types.Type{types.Bool}, "the comparison", []Arg{})
	case TermAssert:
		v.target(t.Then)
		x := v.operand(t.X)
		switch t.Panic {
		case PanicHash:
			if x != types.Invalid && !T.HoldsDynamic(x) {
				v.fail("a check that a " + v.name(x) + " can be the key of a map, which it always can")
			}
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
	case TermSwitch:
		for _, target := range t.Targets {
			v.target(target)
		}
		a := v.operand(t.A)
		if a == types.Invalid {
			return
		}
		if wholeLocal(t.A) < 0 || v.f.Locals[t.A.Place.Root].Ref {
			v.fail("a switch on something that is not a plain local")
		}
		if n := Alternatives(T, a); n == 0 || n != len(t.Targets) {
			v.fail("a switch with " + strconv.Itoa(len(t.Targets)) + " targets on a value of type " + v.name(a))
		}
	default:
		v.fail("the block has no terminator")
	}
}
