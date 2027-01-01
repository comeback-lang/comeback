package mir

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Verify checks that a program in MIR is well formed: every block ends, every jump
// has a target, every place exists, the types of each statement agree, and every
// index into a slice or string was checked with no call since. It returns
// one line for each problem found. A problem is always a defect of the compiler, never
// of the program that was compiled.
func Verify(p Program) []string { return VerifyBut(p, []bool{}) }

// VerifyBut is Verify, and follows the functions that skip names along none of their paths: that each
// is well formed is checked as in every other.
func VerifyBut(p Program, skip []bool) []string { return VerifyEachBut(p, skip).Problems }

// Findings is what the verifier found in a program, function by function.
type Findings struct {
	Problems []string
	// Malformed is set when the program, or one of its functions, is not well formed:
	// no pass can follow such a program. When it is not set, every problem is a rule
	// that a well formed function breaks.
	Malformed bool
	// Faulty says, for each function, whether a problem was found in it.
	Faulty []bool
}

// VerifyEach is Verify, and says where the problems are.
func VerifyEach(p Program) Findings { return VerifyEachBut(p, []bool{}) }

// VerifyEachBut is VerifyBut, and says where the problems are.
func VerifyEachBut(p Program, skip []bool) Findings {
	v := verifier{p: p, problems: []string{}}
	out := Findings{Faulty: make([]bool, len(p.Funcs))}
	v.borrowTypes()
	if len(v.problems) > 0 {
		out.Malformed = true
	}
	v.carried = carries(p)
	v.replaced = replaces(p, v.carried)
	if !p.Library && (int(p.Main) < 0 || int(p.Main) >= len(p.Funcs)) {
		v.problems = append(v.problems, "the program has no main function")
		out.Malformed = true
	}
	for _, f := range p.Start {
		if int(f) < 0 || int(f) >= len(p.Funcs) {
			v.problems = append(v.problems, "a start function does not exist")
			out.Malformed = true
		}
	}
	starts := make([]bool, len(p.Funcs))
	for _, f := range p.Start {
		if int(f) >= 0 && int(f) < len(p.Funcs) {
			starts[f] = true
		}
	}
	for _, g := range p.Globals {
		if p.Types.OfOneGoroutine(g.Type) {
			v.problems = append(v.problems, "the package variable "+g.Name+" is a "+p.Types.String(g.Type)+", which one goroutine at a time may reach")
			out.Malformed = true
		}
	}
	shares := sharing(p.Types)
	channels := holdsKind(p.Types, types.KindChan)
	for i := range p.Funcs {
		v.f = p.Funcs[i]
		before := len(v.problems)
		if v.f.Unsafe || v.f.Extern != "" {
			v.calledByItself(int32(i))
		}
		if t := v.cleanupOf(int32(i)); t != types.Invalid && p.Types.HoldsBorrow(t) {
			// It runs where the value ends, and nothing says that what the views of the
			// value borrow is still there: their end counts as no use of it.
			v.fail("a cleanup method of the type " + v.name(t) + ", which holds a borrow")
		}
		v.extern()
		v.called()
		v.recovery()
		v.holders()
		v.drains()
		if v.f.NoPreempt && v.f.Part == "" && (v.f.Extern != "" || v.f.Captures != 0 || v.f.Bound) {
			// The directive stands above a declaration with a body, and marks that
			// function and no other, but for the parts that were made of it.
			v.where = "signature"
			v.fail("the mark of `//cb:nopreempt` on a function that no declaration with a body wrote")
		}
		v.function()
		if len(v.problems) > before {
			out.Malformed = true
		} else if !left(skip, i) {
			// Only a function that is well formed can be followed along its paths.
			v.once()
			v.fresh()
			v.bound()
			v.alive()
			v.ownership(i)
			v.borrowing()
			v.borrows()
			v.ledElsewhere()
			v.putsOff()
			v.lends(i)
			if shares {
				v.shares()
			}
			if channels {
				v.outcomes()
			}
			v.choices()
			v.unwinding()
			if !starts[i] {
				v.zeroed()
			}
		}
		out.Faulty[i] = len(v.problems) > before
	}
	if !out.Malformed {
		// The functions that run before main are followed one after the other, with
		// the package variables they give their first values.
		for _, f := range v.started() {
			out.Faulty[f] = true
		}
	}
	out.Problems = v.problems
	return out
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
	// replaced says, by function and local, whether the function stores a whole value
	// through a local that stands for a place: see lent.go.
	replaced [][]bool
	// carried says, by function and position among its parameters, whether the
	// parameter is a variable that a literal captured, handed on by a function the
	// compiler wrote for a deferred call.
	carried [][]bool
	// reaches is set while the one place that may name what a cell holds is
	// checked: the base of the statement that takes its address, and the
	// destination of the statement that fills a new cell.
	reaches bool
	// leads is set while the base of a borrow is checked, the one place that may go
	// through a borrow, and holds while a place is checked that may itself be a value
	// which holds a borrow: see borrows.go.
	leads bool
	holds bool
	// behind is set while the base of a StmtHeld is checked, which may be what the fields of
	// a view borrow. ahead is set for one that says what the body of a loop lends a call that it
	// puts off.
	behind bool
	ahead  bool
}

func (v *verifier) fail(text string) {
	v.problems = append(v.problems, v.f.Name+", "+v.where+": "+text)
}

// same reports whether two types hold the same values: they are identical, or one is
// a named type and the other its underlying type, or they are optionals of such types,
// at any depth. The test is written here and not taken from the checker.
func (v *verifier) same(a types.Type, b types.Type) bool {
	T := v.p.Types
	a, b = T.Underlying(a), T.Underlying(b)
	for a != b && T.Kind(a) == types.KindOptional && T.Kind(b) == types.KindOptional {
		a, b = T.Underlying(T.Elem(a)), T.Underlying(T.Elem(b))
	}
	return a == b
}

func (v *verifier) kind(t types.Type) types.Kind {
	return v.p.Types.Under(t)
}

// asksMore reports whether a function of type from may be read as one of type to: the
// two are function types that differ only where to takes by `inout var` a parameter
// that from takes by `inout`. Whoever calls through to then lends the variable that
// owns the slice, which a function that never grows its parameter can always be given.
// The other way round a window would reach a function that may grow it. The same holds
// where to is a `mutating func` and from is not: whoever calls through to has the place
// to itself, which a function that changes nothing it captured can always be given, and
// the other way round a function that may change what it captured would be called
// through a place that others read. And so it is where to is a `once func` and from is
// not: whoever has a value of to calls it at most once, and a function that may give away
// what it captured is never called through a value that promises less. The test is written
// here and not taken from the checker, which decides the same thing: one mistake in either
// is found by the other.
func (v *verifier) asksMore(from types.Type, to types.Type) bool {
	T := v.p.Types
	a, b := T.Underlying(from), T.Underlying(to)
	for depth := 0; depth < 64 && T.Kind(a) == types.KindOptional && T.Kind(b) == types.KindOptional; depth++ {
		// An optional of a function is read as an optional of a function that asks
		// more, as the function it may hold is, at any depth: a conversion between
		// optionals shows what they hold under the other type (ruling of 2026-12-20).
		a, b = T.Underlying(T.Elem(a)), T.Underlying(T.Elem(b))
	}
	if T.Kind(a) != types.KindFunc || T.Kind(b) != types.KindFunc {
		return false
	}
	if T.Count(a) != T.Count(b) || T.Variadic(a) != T.Variadic(b) || T.Results(a) != T.Results(b) {
		return false
	}
	if T.IsMutating(a) && !T.IsMutating(b) || T.IsOnce(a) && !T.IsOnce(b) {
		return false
	}
	more := !T.IsMutating(a) && T.IsMutating(b) || !T.IsOnce(a) && T.IsOnce(b)
	for i := 0; i < T.Count(a); i++ {
		if T.At(a, i) != T.At(b, i) || T.ParamMode(a, i) != T.ParamMode(b, i) {
			return false
		}
		switch {
		case T.ParamWhole(a, i) == T.ParamWhole(b, i):
		case T.ParamWhole(b, i):
			more = true
		default:
			return false
		}
		// A function that only reads a function it is lent stands where one that
		// may call it is asked for: whoever calls through to lends the function
		// alone, which a function that never calls it can always be given. The
		// other way round a function that may call would be lent one for reading.
		switch {
		case T.ParamReads(a, i) == T.ParamReads(b, i):
		case T.ParamReads(a, i):
			more = true
		default:
			return false
		}
	}
	return more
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
		if T.HoldsBorrow(l.Type) {
			v.holder(int32(i))
		}
		if T.Mentions(l.Type) {
			// A function with type parameters is lowered once for each list of type
			// arguments, with the arguments in the place of the parameters.
			v.fail("local _" + strconv.Itoa(i) + " has the type " + v.name(l.Type) + ", which holds a type parameter")
		}
		// A local that holds the bits of a value it does not own holds a copy of
		// them. A parameter is the exception: a value with a cell reaches it as the
		// address of the caller's place (see `lent`).
		if l.Dependent && !l.Ref && l.Kind != LocalParam && T.HoldsCell(l.Type) {
			v.fail("local _" + strconv.Itoa(i) + " holds a copy of a value of type " + v.name(l.Type) + ", which holds a cell, while the value is lent")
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
			_, ahead := v.f.AheadOf(i, j)
			v.ahead = ahead && s.Kind == StmtHeld
			v.stmt(s)
			v.holds = false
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
		if step.Kind == ProjPayload && (k > 0 || place.Global) {
			// A local that stands for a place is a local as well: what is known of it is
			// dropped wherever the place may change (see alive.go).
			v.fail("what an alternative holds is reached through something that is not a local")
			return types.Invalid
		}
		if step.Kind == ProjConcrete && (k > 0 || place.Global) {
			v.fail("what an interface value holds is reached through something that is not a local")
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
		if step.Kind == ProjField && v.p.Types.IsCell(t) && !(v.reaches && k == len(place.Proj)-1) {
			// The second net of the cell: nothing reads or writes what it holds but
			// the code that took its address.
			v.fail("what a cell holds is named by something other than the taking of its address")
			return types.Invalid
		}
		if step.Kind == ProjLent && !((v.leads || v.behind) && k == len(place.Proj)-1) {
			v.fail("what a borrow leads to is named by something other than the statement that borrows it again")
			return types.Invalid
		}
		next := Step(v.p.Types, t, step)
		if next == types.Invalid {
			v.fail("a projection does not apply to " + v.name(t))
			return types.Invalid
		}
		t = next
	}
	if v.p.Types.IsBorrow(t) && !v.holds {
		v.fail("a value of type " + v.name(t) + ", which holds a borrow, is used as a value that owns what it holds")
		return types.Invalid
	}
	return t
}

// lent checks a value that a call, a deferred call or a function value is lent: one
// that holds a cell is a place, which the emitter hands over by its address. A value
// that lives in no place would be handed over as a copy of its bytes, and what is
// written through the cell of the copy would be seen by nobody.
func (v *verifier) lent(o Operand, pass PassKind, what string) {
	if pass == PassLend && o.Kind != OperandCopy && v.p.Types.HoldsCell(o.Type) {
		v.fail(what + " is lent a value of type " + v.name(o.Type) + ", which holds a cell, and the value lives in no place")
	}
}

// member reports whether a constant is the value of a member of a closed enum: a whole
// number that the integer type under the enum holds, and that a member was given.
func (v *verifier) member(enum types.Type, value constant.Value) bool {
	T := v.p.Types
	base := T.EnumBase(enum)
	if value.Kind != constant.Integer || !value.I.Fits(T.Bits(base), !T.IsUnsigned(base)) {
		return false
	}
	_, ok := T.EnumMemberOf(enum, int64(value.I.Uint64()))
	return ok
}

// elements holds the elements that an append or a copy moves to the element type of the
// slice they go to: bytes from a string go to a slice of integers of one byte, and the
// elements of a slice to a slice of the same element type. Anything else would turn a
// value of one type into a value of another with no conversion, a number into a member
// of a closed enum or into a pointer.
func (v *verifier) elements(to types.Type, from types.Type, done string) {
	T := v.p.Types
	if to == types.Invalid || v.kind(to) != types.KindSlice {
		return
	}
	elem := T.Elem(T.Underlying(to))
	switch {
	case v.kind(from) == types.KindString:
		// A byte, or the char of C, which is a byte with or without a sign.
		if u := T.Underlying(elem); !T.IsInteger(u) || T.Bits(u) != 8 {
			v.fail("the bytes of a string are " + done + " a " + v.name(to))
		}
	case !v.same(T.Elem(T.Underlying(from)), elem):
		v.fail("the elements of a " + v.name(from) + " are " + done + " a " + v.name(to))
	}
}

// computed refuses arithmetic on a closed enum: an operand or a result of such a type.
// The result could be the value of no member, and the type has only its members. One
// finding is reported for a statement, for the first of the types that is an enum.
func (v *verifier) computed(of ...types.Type) {
	for _, t := range of {
		if t != types.Invalid && v.kind(t) == types.KindEnum {
			v.fail("arithmetic on a value of the closed enum " + v.name(t))
			return
		}
	}
}

// operand checks an operand and returns its type, or the invalid type.
func (v *verifier) operand(o Operand) types.Type {
	T := v.p.Types
	if o.Type == types.Invalid || T.IsUntyped(o.Type) {
		v.fail("an operand has the type " + v.name(o.Type))
		return types.Invalid
	}
	if T.IsBorrow(o.Type) && !o.Reads() && !(o.Kind == OperandZero && T.HasZero(o.Type)) {
		v.fail("a value of type " + v.name(o.Type) + ", which holds a borrow, that no place holds")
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
			// A constant of a raw pointer type is the null pointer, or an address that a macro of a header of C
			// stands for.
			ok = T.IsNumeric(o.Type) || (T.IsRaw(o.Type) && o.Value.Kind == constant.Integer && o.Value.I.Sign() >= 0)
			if T.IsEnum(o.Type) && o.Value.Kind == constant.Integer {
				// A closed enum has the values of its members and no other.
				if !v.member(o.Type, o.Value) {
					v.fail("the constant " + o.Value.String() + " is no member of " + v.name(o.Type))
				}
				ok = true
			}
		}
		if !ok {
			v.fail("the constant " + o.Value.String() + " cannot have the type " + v.name(o.Type))
		}
	case OperandCopy, OperandMove:
		t := v.place(o.Place)
		if t != types.Invalid && !v.same(t, o.Type) && !v.asksMore(t, o.Type) {
			// A function may be read under a type that takes by `inout var` what it
			// takes by `inout`, and never the other way round.
			verb := " copies"
			if o.Kind == OperandMove {
				verb = " moves"
			}
			v.fail("an operand of type " + v.name(o.Type) + verb + " a place of type " + v.name(t))
		}
		if o.Kind == OperandMove && shared(o.Place) && (len(o.Place.Proj) > 1 || v.f.Locals[o.Place.Root].Ref || v.f.Locals[o.Place.Root].Dependent) {
			// The whole of what an interface value holds may leave it, which uses the
			// interface value up. A part of it may not, nor anything that is only lent.
			v.fail("what an interface value holds is moved out of it in part, or out of one that is lent")
		}
		if o.Kind == OperandMove && o.Place.IsShared() {
			v.fail("a value is moved out of what a shared value leads to, which its other owners read")
		}
	case OperandZero:
		// The zero value of a closed enum is its member with the value 0. A type with
		// no such member has none, and a zero of it would be a value that is no member.
		if T.IsEnum(o.Type) && !T.HasZero(o.Type) {
			v.fail("the zero value of " + v.name(o.Type) + ", a closed enum with no member of the value 0")
		}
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

// pointer checks the operand of an operation that reaches through a raw pointer, and
// returns the type of what it points at. An `unsafe.Pointer` says nothing of that.
func (v *verifier) pointer(o Operand, what string) types.Type {
	t := v.operand(o)
	if t == types.Invalid {
		return types.Invalid
	}
	if v.kind(t) != types.KindRaw || !v.p.Types.IsRawTyped(t) {
		v.fail(what + " a " + v.name(t))
		return types.Invalid
	}
	return v.p.Types.Elem(v.p.Types.Underlying(t))
}

// atomic holds an atomic operation to its form: the storage is an integer of a copy
// type or a raw pointer, and an integer for the three that compute; the values are of
// the type of the storage, as many as the operation takes; and the destination is of
// that type too, a bool for a compare and swap, and an `int` for a store.
func (v *verifier) atomic(s Stmt, dest types.Type) {
	T := v.p.Types
	what := "an atomic " + s.Atomic.String()
	takes := s.Atomic.Takes()
	if takes < 0 {
		v.fail("an atomic operation that is none of the seven")
		return
	}
	t := v.pointer(s.A, what+" through")
	if len(s.Args) != takes {
		v.fail(what + " with " + strconv.Itoa(len(s.Args)) + " values")
	}
	if t == types.Invalid {
		return
	}
	whole := T.IsInteger(t) && T.IsCopy(t)
	// A closed enum is read, stored and exchanged as a member. Add, and, or compute a
	// number, which could be that of no member: they stay with the integers.
	closed := v.kind(t) == types.KindEnum
	switch {
	case closed && s.Atomic >= AtomicAdd:
		v.fail(what + " on a " + v.name(t) + ", a closed enum, could leave its members")
	case closed:
	case !whole && v.kind(t) != types.KindRaw:
		v.fail(what + " on a " + v.name(t) + ", which is neither an integer of a copy type nor a raw pointer")
	case !whole && s.Atomic >= AtomicAdd:
		v.fail(what + " on a " + v.name(t) + ", which is no integer")
	}
	for _, arg := range s.Args {
		if a := v.operand(arg); a != types.Invalid && !v.same(a, t) {
			v.fail(what + " on a " + v.name(t) + " takes a " + v.name(a))
		}
	}
	switch s.Atomic {
	case AtomicStore:
		if dest != types.Int {
			v.fail(what + " is assigned to a place of type " + v.name(dest))
		}
	case AtomicCompareAndSwap:
		if v.kind(dest) != types.KindBool {
			v.fail(what + " is assigned to a place of type " + v.name(dest))
		}
	default:
		if !v.same(t, dest) {
			v.fail(what + " on a " + v.name(t) + " is assigned to a place of type " + v.name(dest))
		}
	}
}

// hidden reports whether a local is the parameter that a function which Recovers has for
// the panic.
func (v *verifier) hidden(local int32) bool {
	return local >= 0 && v.f.Recovers && len(v.f.Params) > 0 && v.f.Params[len(v.f.Params)-1] == local
}

// recovery checks the parameter of a function that Recovers, and that only a call of
// another such function or of the package `runtime` gets what it holds.
func (v *verifier) recovery() {
	if !v.f.Recovers {
		return
	}
	T := v.p.Types
	if len(v.f.Params) == 0 || int(v.f.Params[len(v.f.Params)-1]) >= len(v.f.Locals) {
		v.fail("a function that recovers without a parameter for the panic")
		return
	}
	if l := v.f.Locals[v.f.Params[len(v.f.Params)-1]]; v.kind(l.Type) != types.KindRaw || T.IsRawTyped(l.Type) || l.Ref || l.Name != "" {
		v.fail("a function that recovers without a parameter for the panic")
	}
}

// fieldsOnly reports whether a place is a local, or a field of one through structs only.
func fieldsOnly(p Place) bool {
	for _, step := range p.Proj {
		if step.Kind != ProjField {
			return false
		}
	}
	return true
}

// holders checks the holders of results: each is an optional, with the name of the result,
// and one that a function is handed is what a literal captured.
func (v *verifier) holders() {
	T := v.p.Types
	for i, l := range v.f.Locals {
		if l.Holder == NotHolder {
			continue
		}
		v.where = "_" + strconv.Itoa(i)
		if T.Kind(l.Type) != types.KindOptional || l.Name == "" {
			v.fail("a holder of a result that is no optional with the name of the result")
		}
		switch {
		case l.Kind == LocalParam && l.Ref && v.f.Captured(int32(i)):
		case l.Kind == LocalTemp && !l.Ref && !l.Dependent && l.Holder == HolderOpen:
		default:
			v.fail("a holder of a result that is neither captured nor the function's own")
		}
		if l.Ref {
			v.kept(int32(i))
		}
	}
}

// kept holds a holder that a literal was handed to what a deferred call inside the literal
// counts on: once the holder has a value it has one until the literal returns. So the only
// thing that a holder is given as a whole is a value which is there.
func (v *verifier) kept(holder int32) {
	whole := func(p Place) bool { return !p.Global && p.Root == holder && len(p.Proj) == 0 }
	lent := func(args []Arg) bool {
		for _, arg := range args {
			if arg.Pass == PassInout && arg.Value.Reads() && whole(arg.Value.Place) {
				return true
			}
		}
		return false
	}
	for b, block := range v.f.Blocks {
		for j, s := range block.Stmts {
			v.where = "b" + strconv.Itoa(b) + " statement " + strconv.Itoa(j)
			lost := false
			switch s.Kind {
			case StmtAssign:
				filled := s.Rv == RvBuild && s.Alt == AltPresent && !s.Flag
				lost = whole(s.Dest) && !filled || s.Rv == RvReplace && whole(s.Base) || lent(s.Passed())
			case StmtSwap:
				lost = whole(s.Dest) || whole(s.Base)
			case StmtDrop:
				lost = whole(s.Base)
			case StmtBorrow:
				lost = s.Mut && whole(s.Base)
			}
			if lost {
				v.fail("a holder that a literal was handed may lose its value")
			}
		}
		v.where = "b" + strconv.Itoa(b) + " terminator"
		lost := lent(block.Term.Args)
		for _, d := range block.Term.Dests {
			lost = lost || whole(d)
		}
		if lost {
			v.fail("a holder that a literal was handed may lose its value")
		}
	}
}

// extern holds a function declared for a function of C to its form: its one statement
// is the call, every parameter and its one result are values that C has, and nothing
// is lent to it. A call of C stands in no other function.
func (v *verifier) extern() {
	T := v.p.Types
	calls := 0
	for _, b := range v.f.Blocks {
		for _, s := range b.Stmts {
			if s.Kind == StmtAssign && s.Rv == RvExtern {
				calls++
			}
		}
	}
	if v.f.Blocking && (v.f.Extern == "" || v.f.Extern == ThroughPointer) {
		v.fail("a function that waits in C and names none of its functions")
	}
	if v.f.Extern == "" {
		if calls > 0 {
			v.fail("a call of a function of C in a function that is not declared for one")
		}
		return
	}
	if calls != 1 || len(v.f.Blocks) != 1 || len(v.f.Blocks[0].Stmts) != 1 || v.f.Blocks[0].Term.Kind != TermReturn {
		v.fail("a function declared for the function " + v.f.Extern + " of C that is not that one call")
		return
	}
	if v.f.Captures != 0 || len(v.f.Results) > 1 {
		v.fail("a function declared for the function " + v.f.Extern + " of C with captures or several results")
	}
	s := v.f.Blocks[0].Stmts[0]
	if v.f.Extern == ThroughPointer {
		v.throughPointer()
	}
	if v.f.Dots < 0 || int(v.f.Dots) > len(v.f.Params)+1 || v.f.Dots == 1 {
		v.fail("a function of C with `...` at a place that it does not have")
	}
	taken := 0
	for i, param := range v.f.Params {
		if int(param) < 0 || int(param) >= len(v.f.Locals) {
			continue
		}
		l := v.f.Locals[param]
		if _, passes := T.CValueOf(l.Type); !passes && (!T.CStruct(l.Type) || v.f.BehindDots(i)) || l.Ref || l.Dependent {
			v.fail("parameter " + strconv.Itoa(i+1) + " of the function " + v.f.Extern + " of C is no value that C has")
		}
		if T.IsCopy(l.Type) {
			continue
		}
		// C takes the value over: the call moves it.
		if taken >= len(s.Args) || !movesWhole(s.Args[taken], param) {
			v.fail("parameter " + strconv.Itoa(i+1) + " of the function " + v.f.Extern + " of C has a cleanup method, and the call does not take it over")
		}
		taken++
	}
	if len(s.Args) > taken {
		v.fail("the call of the function " + v.f.Extern + " of C takes over something that is no parameter with a cleanup method")
	}
	if s.Dest.Global || len(s.Dest.Proj) > 0 || int(s.Dest.Root) < 0 || int(s.Dest.Root) >= len(v.f.Locals) {
		v.fail("the result of the function " + v.f.Extern + " of C goes to something that is no local")
		return
	}
	dest := v.f.Locals[s.Dest.Root]
	switch {
	case len(v.f.Results) == 1:
		if _, passes := T.CValueOf(dest.Type); !passes && !T.CStruct(dest.Type) || !T.IsCopy(dest.Type) || s.Dest.Root != v.f.Results[0] {
			v.fail("the result of the function " + v.f.Extern + " of C is no value that C has, or goes elsewhere")
		}
	case dest.Kind != LocalTemp || dest.Type != types.Int:
		v.fail("the function " + v.f.Extern + " of C returns nothing, and its call is assigned to something that is no temporary of type int")
	}
}

// called holds a function that C calls to a signature that C has: every parameter and the one result
// are values of C, and nothing else is handed to it. The function has each for itself: a copy, or a value of a type with
// a cleanup method that C gives away.
func (v *verifier) called() {
	if !v.f.Called {
		if v.f.Symbol != "" {
			v.fail("the name " + v.f.Symbol + " in C for a function that C does not call")
		}
		return
	}
	T := v.p.Types
	if v.f.Extern != "" || v.f.Unsafe || v.f.Captures != 0 || v.f.Bound || v.f.Part != "" || len(v.f.From) > 0 || len(v.f.Results) > 1 {
		v.fail("a function that C calls and that is no function of its own with one result at most")
	}
	for i, param := range v.f.TakenByC() {
		if int(param) < 0 || int(param) >= len(v.f.Locals) {
			continue
		}
		l := v.f.Locals[param]
		if _, passes := T.CValueOf(l.Type); !passes && (!T.CStruct(l.Type) || !T.IsCopy(l.Type)) || l.Ref || l.Dependent {
			v.fail("parameter " + strconv.Itoa(i+1) + " of a function that C calls is no value that C has")
		}
	}
	for _, r := range v.f.Results {
		if int(r) < 0 || int(r) >= len(v.f.Locals) {
			continue
		}
		if t := v.f.Locals[r].Type; !T.IsCopy(t) {
			v.fail("the result of a function that C calls has an owner")
		} else if _, passes := T.CValueOf(t); !passes && !T.CStruct(t) {
			v.fail("the result of a function that C calls is no value that C has")
		}
	}
}

// throughPointer holds a function that calls a function of C through a pointer to the type of the
// pointer: it takes the pointer, and then what the signature there says, and returns the same.
func (v *verifier) throughPointer() {
	T := v.p.Types
	if len(v.f.Params) == 0 || int(v.f.Params[0]) >= len(v.f.Locals) || !T.IsCFunc(v.f.Locals[v.f.Params[0]].Type) {
		v.fail("a call through the address of a function of C without the address")
		return
	}
	sig := T.CSignature(v.f.Locals[v.f.Params[0]].Type)
	behind := 0
	if v.f.Dots > 0 {
		behind = len(v.f.Params) - int(v.f.Dots) + 1
	}
	if T.Count(sig) != len(v.f.Params)-1-behind || T.HasDots(sig) != (v.f.Dots > 0) || T.Count(T.Results(sig)) != len(v.f.Results) {
		v.fail("a call through a " + v.name(v.f.Locals[v.f.Params[0]].Type) + " with other parameters or results")
		return
	}
	for i := 0; i < T.Count(sig); i++ {
		if l := v.f.Locals[v.f.Params[i+1]]; l.Type != T.At(sig, i) {
			v.fail("a call through a " + v.name(v.f.Locals[v.f.Params[0]].Type) + " with a parameter " + strconv.Itoa(i+1) + " of type " + v.name(l.Type))
		}
	}
	for i, r := range v.f.Results {
		if l := v.f.Locals[r]; l.Type != T.At(T.Results(sig), i) {
			v.fail("a call through a " + v.name(v.f.Locals[v.f.Params[0]].Type) + " with a result of type " + v.name(l.Type))
		}
	}
}

// code checks an RvCode: the function is one of C that has a name, or one that C calls, and the
// destination a `c.Func` of the signature it is declared with. A function of C has nothing in it that the call takes
// over; one that C calls may.
func (v *verifier) code(s Stmt, dest types.Type) {
	T := v.p.Types
	if int(s.Func) < 0 || int(s.Func) >= len(v.p.Funcs) {
		v.fail("the address of a function that does not exist")
		return
	}
	callee := v.p.Funcs[s.Func]
	if callee.Extern == "" && !callee.Called || callee.Extern == ThroughPointer {
		v.fail("the address of " + callee.Name + ", which is no function of C")
		return
	}
	params := callee.TakenByC()
	sig := T.CSignature(dest)
	if sig == types.Invalid || T.Count(sig) != len(params) || T.HasDots(sig) != (callee.Dots > 0) || T.Count(T.Results(sig)) != len(callee.Results) {
		v.fail("the address of " + callee.Name + " as a " + v.name(dest))
		return
	}
	for i, param := range params {
		if l := callee.Locals[param]; !v.same(l.Type, T.At(sig, i)) || !T.IsCopy(l.Type) && !callee.Called || !T.IsCopy(T.At(sig, i)) {
			v.fail("parameter " + strconv.Itoa(i+1) + " of " + callee.Name + " as a " + v.name(dest))
		}
	}
	for i, r := range callee.Results {
		if !v.same(callee.Locals[r].Type, T.At(T.Results(sig), i)) {
			v.fail("the result of " + callee.Name + " as a " + v.name(dest))
		}
	}
}

// movesWhole reports whether an operand moves a local out as a whole.
func movesWhole(o Operand, local int32) bool {
	return o.Kind == OperandMove && !o.Place.Global && len(o.Place.Proj) == 0 && o.Place.Root == local
}

// calledByItself checks that nothing calls an `unsafe func`, or a function of C,
// without a block: the program does not start in it, it does not run before main, and
// it is not the cleanup method of its receiver. fn is the index of the function, which
// is v.f.
func (v *verifier) calledByItself(fn int32) {
	if !v.p.Library && v.p.Main == fn {
		v.fail("the program starts in an `unsafe func`, which no `unsafe` block calls")
	}
	for _, start := range v.p.Start {
		if start == fn {
			v.fail("an `unsafe func` runs before main, where no `unsafe` block calls it")
		}
	}
	if v.cleanupOf(fn) != types.Invalid {
		v.fail("a cleanup method is an `unsafe func`, and the compiler calls it with no `unsafe` block")
	}
}

// cleanupOf returns the type that a function is the cleanup method of, or types.Invalid. fn is
// the index of the function, which is v.f.
func (v *verifier) cleanupOf(fn int32) types.Type {
	T := v.p.Types
	if len(v.f.Params) == 0 || int(v.f.Params[0]) < 0 || int(v.f.Params[0]) >= len(v.f.Locals) {
		return types.Invalid
	}
	recv := v.f.Locals[v.f.Params[0]].Type
	if recv == types.Invalid || !T.HasCleanup(recv) {
		return types.Invalid
	}
	if sel := T.Lookup(recv, types.Cleanup); sel.Kind == types.MethodSel && len(sel.Path) == 0 && sel.Method.Func == fn {
		return recv
	}
	return types.Invalid
}

// inBlock reports whether a span lies inside an `unsafe` block of the declaration the
// function was made from, with both of its ends. A span that is empty lies in none:
// an operation that lost its span is not taken to stand in a block.
func (v *verifier) inBlock(span source.Span) bool {
	if span.End <= span.Start {
		return false
	}
	for _, block := range v.f.UnsafeBlocks {
		if block.Start <= span.Start && span.End <= block.End {
			return true
		}
	}
	return false
}

func (v *verifier) stmt(s Stmt) {
	T := v.p.Types
	if s.Crosses() && !v.inBlock(s.Span) {
		// The second net of the `unsafe` block: the checker reports the same from the
		// tree, and this rule knows nothing of that walk.
		v.fail("an operation that reaches through a raw pointer stands outside every `unsafe` block")
	}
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
		t := v.place(s.Base)
		if t != types.Invalid && v.kind(t) != types.KindMap && v.kind(t) != types.KindSlice {
			v.fail("clear of a " + v.name(t))
		}
		// Clearing a slice writes the zero value of its element type to every element.
		// A type with none, as a closed enum with no member 0 or an interface, would
		// be left holding a value that is none of its own.
		if T := v.p.Types; t != types.Invalid && v.kind(t) == types.KindSlice && !T.HasZero(T.Elem(T.Underlying(t))) {
			v.fail("clear of a " + v.name(t) + ", whose elements have no zero value")
		}
		return
	case StmtHeld:
		v.holds = true
		dest := v.place(s.Dest)
		v.holds = false
		v.behind = true
		v.place(s.Base)
		v.behind = false
		if dest != types.Invalid && !v.ahead && (s.Dest.Global || len(s.Dest.Proj) > 0 || !T.HoldsBorrow(dest)) {
			v.fail("a borrow is said to be held by something that holds none")
		}
		return
	case StmtBorrow:
		v.leads = true
		base := v.place(s.Base)
		v.leads, v.holds = false, true
		dest := v.place(s.Dest)
		v.holds = false
		if base == types.Invalid || dest == types.Invalid {
			return
		}
		if s.Base.Leads() {
			if !v.through(s) {
				return
			}
		}
		if T.IsBorrow(dest) {
			v.borrowed(s, base, dest)
			return
		}
		if s.Dest.Global || len(s.Dest.Proj) > 0 || !(v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Ref) {
			v.fail("a borrow goes to something that is not a dependent local")
			return
		}
		if !v.same(base, dest) {
			v.fail("a local of type " + v.name(dest) + " borrows a place of type " + v.name(base))
		}
		if s.Mut && s.Flag {
			v.fail("the hold of a loop is lent for writing")
		}
		if s.HoldsPart() {
			if kind := v.kind(base); s.Mut || s.Flag || kind != types.KindSlice && kind != types.KindArray {
				v.fail("a part of a " + v.name(base) + " is held for a call")
			}
			if len(s.Args) != 0 {
				v.integer(s.Args[0], "the index of an element that is held")
			} else {
				v.integer(s.A, "a low bound")
				if s.B.Kind != OperandNone {
					v.integer(s.B, "a high bound")
				}
			}
		}
		if s.Mut && v.owned(s.Base) {
			// The interface value has one owner, so what it holds can be written where
			// it is: through a borrow of the interface value, which says that the
			// owner lent it.
			v.fail("what an interface value holds is lent for writing, and not through a borrow of the interface value")
		}
		return
	case StmtEnd:
		for _, l := range s.Locals {
			if int(l) < 0 || int(l) >= len(v.f.Locals) {
				v.fail("the storage of a local that does not exist ends")
			} else if k := v.f.Locals[l].Kind; k == LocalParam || k == LocalResult {
				v.fail("the storage of a parameter or a result ends inside the function")
			}
		}
		return
	case StmtDrop:
		if shared(s.Base) {
			v.fail("what an interface value holds is freed apart from it")
		}
		v.holds = true // the error that a result may hold beside the borrow
		v.place(s.Base)
		v.holds = false
		return
	case StmtSwap:
		a, b := v.place(s.Dest), v.place(s.Base)
		if a != types.Invalid && b != types.Invalid && !v.same(a, b) {
			v.fail("a " + v.name(a) + " is exchanged with a " + v.name(b))
		}
		for _, place := range []Place{s.Dest, s.Base} {
			if v.owned(place) {
				v.fail("what an interface value holds is exchanged, and not through a borrow of the interface value")
			}
		}
		return
	}
	// The statement that fills a new cell stores the first value of what it holds:
	// the cell is a temporary that nothing else has seen.
	v.reaches = s.Rv == RvUse && s.Fresh && !s.Dest.Global && len(s.Dest.Proj) == 1 && v.f.Locals[s.Dest.Root].Kind == LocalTemp
	v.holds = s.Rv == RvUse || s.Rv == RvBuild || s.Rv == RvTag
	dest := v.place(s.Dest)
	v.reaches = false
	if dest == types.Invalid {
		return
	}
	if T.IsBorrow(dest) && (s.Dest.Global || len(s.Dest.Proj) > 0) && !(s.Rv == RvUse && v.fieldOfView(s.Dest)) {
		v.fail("a borrow is given to a part of what holds one")
	}
	if s.Fresh && (s.Rv != RvUse || s.Drops) {
		v.fail("a first value that is computed in place, or that frees what was there")
	}
	if s.Rv == RvReplace || s.Rv == RvPop {
		// The place is written through, as a borrow for writing would be.
		if v.owned(s.Base) {
			v.fail("what an interface value holds is changed as a whole, and not through a borrow of the interface value")
		}
		if s.Rv == RvPop && shared(s.Dest) {
			v.fail("what an interface value holds is written to")
		}
	} else if shared(s.Dest) || shared(s.Base) {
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
		if s.A.Kind == OperandCopy && T.HoldsCell(s.A.Type) {
			v.fail("a value of type " + v.name(s.A.Type) + ", which holds a cell, is copied")
		}
		if s.Flag && (s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Ref) {
			v.fail("the hold of a loop goes to something that does not hold the bits of a value")
		}
	case RvUnary:
		a := v.operand(s.A)
		agree(a, "the operand")
		if s.Op != OpNeg && s.Op != OpNot && s.Op != OpCompl {
			v.fail("a unary rvalue with a binary operator")
		}
		v.computed(a, dest)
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
			// A member that is shifted is arithmetic like any other.
			v.computed(a, dest)
		case OpEq, OpNe, OpLt, OpLe, OpGt, OpGe:
			if !v.same(a, b) {
				v.fail("a comparison of " + v.name(a) + " with " + v.name(b))
			}
			if T.HoldsDynamic(a) {
				v.fail("a comparison of two " + v.name(a) + ", which can panic, is not a terminator")
			}
			if T.HoldsCell(a) {
				// The second net of a cell that is never compared: a comparison would
				// read what it holds.
				v.fail("a comparison of two " + v.name(a) + ", which holds a cell")
			}
			if !T.IsBoolean(T.Underlying(dest)) {
				v.fail("a comparison is assigned to a place of type " + v.name(dest))
			}
		case OpAdd, OpSub, OpMul, OpDiv, OpRem, OpAnd, OpOr, OpXor, OpAndNot, OpMin, OpMax:
			agree(a, "the left operand")
			agree(b, "the right operand")
			if s.Op != OpMin && s.Op != OpMax {
				// The smaller or the larger of two members is one of the two.
				v.computed(a, b, dest)
			}
		default:
			v.fail("a binary rvalue with a unary operator")
		}
	case RvConvert:
		// The second net of a closed enum: no conversion makes a value of one. A
		// number becomes a member through RvMember only, which tests it. A member
		// becomes a number of any integer type, and nothing else.
		a := v.operand(s.A)
		if a == types.Invalid {
			return
		}
		switch {
		case v.kind(a) == types.KindFunc || v.kind(dest) == types.KindFunc:
			// A function value goes from one function type to another as it is, and
			// the rule on what is stored decides whether it may: a conversion would
			// be a second way, around the promise of a type without `mutating`.
			v.fail("a value of type " + v.name(a) + " is converted to the type " + v.name(dest) + ": no conversion has a function type on either side")
		case v.kind(dest) == types.KindEnum, v.kind(dest) == types.KindOptional && T.IsEnum(T.Elem(T.Underlying(dest))):
			v.fail("a value of type " + v.name(a) + " is converted to the closed enum " + v.name(dest) + " without the test of its members")
		case v.kind(a) == types.KindEnum && !T.IsInteger(T.Underlying(dest)):
			v.fail("a value of the closed enum " + v.name(a) + " is converted to the type " + v.name(dest) + ", which is no integer")
		case v.kind(a) == types.KindChan || v.kind(dest) == types.KindChan:
			v.narrowed(a, dest)
		case (T.IsCFunc(a) || T.IsCFunc(dest)) && T.Underlying(a) != T.Underlying(dest):
			// What is called through the result is what the program says of the address.
			if !v.inBlock(s.Span) {
				v.fail("a value of type " + v.name(a) + " is converted to the type " + v.name(dest) + " outside every `unsafe` block")
			}
			for _, t := range []types.Type{a, dest} {
				if !T.IsCFunc(t) && (v.kind(t) != types.KindRaw || T.IsRawTyped(t)) {
					v.fail("a value of type " + v.name(a) + " is converted to the type " + v.name(dest) + ": code and what is no code")
				}
			}
		}
	case RvMember:
		a := v.operand(s.A)
		if v.kind(dest) != types.KindOptional || v.kind(T.Elem(T.Underlying(dest))) != types.KindEnum {
			v.fail("the test of the members of a closed enum is assigned to a place of type " + v.name(dest))
		}
		if a != types.Invalid && !T.IsInteger(T.Underlying(a)) && v.kind(a) != types.KindEnum {
			v.fail("a value of type " + v.name(a) + ", which is neither an integer nor a member of a closed enum, is tested for the members of one")
		}
	case RvLen:
		if t := v.operand(s.A); t != types.Invalid {
			if k := v.kind(t); k != types.KindString && k != types.KindSlice && k != types.KindMap && k != types.KindChan {
				v.fail("the length of a " + v.name(t))
			}
		}
		agree(types.Int, "a length")
	case RvCap:
		if t := v.operand(s.A); t != types.Invalid && v.kind(t) != types.KindSlice && v.kind(t) != types.KindChan {
			v.fail("the capacity of a " + v.name(t))
		}
		agree(types.Int, "a capacity")
	case RvMakeMap:
		if v.kind(dest) != types.KindMap {
			v.fail("a new map is assigned to a place of type " + v.name(dest))
		} else if T.HoldsCell(T.Key(T.Underlying(dest))) {
			// A map finds an entry by comparing keys.
			v.fail("a new map of type " + v.name(dest) + ", whose keys hold a cell")
		}
	case RvMakeChan, RvSend, RvReceive, RvClose, RvSelect, RvSent, RvReceived:
		v.channel(s, dest)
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
		} else if b != types.Invalid {
			v.elements(dest, b, "appended to")
		}
	case RvCopy:
		a, b := v.operand(s.A), v.operand(s.B)
		if a != types.Invalid && v.kind(a) != types.KindSlice {
			v.fail("copy into a " + v.name(a))
		}
		if b != types.Invalid && v.kind(b) != types.KindSlice && v.kind(b) != types.KindString {
			v.fail("copy from a " + v.name(b))
		} else if a != types.Invalid && b != types.Invalid && v.kind(a) == types.KindSlice {
			v.elements(a, b, "copied into")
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
		if !s.Flag && !T.HasZero(T.Elem(m)) {
			// Without the mark of a first value the entry is made at zero when it is
			// absent, and its type has no zero value.
			v.fail("an entry of a " + v.name(m) + " is made at zero, and its values have no zero value")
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
		if s.Flag && (s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Ref) {
			v.fail("a part of a map entry is lent to something that is not a ref local")
		}
		if s.Mut && s.Rv == RvMapKey {
			v.fail("the key of a map entry is lent for writing")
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
		if (s.A.Reads() && s.A.Place.Global == s.Dest.Global && s.A.Place.Root == s.Dest.Root) || (s.Base.Global == s.Dest.Global && s.Base.Root == s.Dest.Root) {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
	case RvPop:
		t := v.place(s.Base)
		if t == types.Invalid {
			return
		}
		if s.Flag {
			v.first(s, T.Underlying(t), dest)
			return
		}
		if v.kind(t) != types.KindSlice {
			v.fail("the last element is taken out of a " + v.name(t))
			return
		}
		if v.kind(dest) != types.KindOptional || !v.same(T.Elem(dest), T.Elem(T.Underlying(t))) {
			v.fail("the last element of a " + v.name(t) + " is assigned to a place of type " + v.name(dest))
		}
		if s.Base.Global == s.Dest.Global && s.Base.Root == s.Dest.Root {
			v.fail("the last element of a slice goes to a part of what holds the slice")
		}
	case RvClosure:
		v.closure(s, dest)
	case RvDefer:
		if s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Ref || dest != types.Int {
			v.fail("a deferred call is not held by a dependent local of type int")
		}
		if int(s.Func) < 0 || int(s.Func) >= len(v.p.Funcs) {
			v.fail("a deferred call of a function that does not exist")
			return
		}
		callee := v.p.Funcs[s.Func]
		if len(callee.Results) > 0 {
			v.fail("a deferred call of " + callee.Name + ", whose results nothing takes")
		}
		if callee.Unsafe && !v.inBlock(s.Span) {
			v.fail("a deferred call of " + callee.Name + ", an `unsafe func`, stands outside every `unsafe` block")
		}
		if callee.Extern != "" && !v.inBlock(s.Span) {
			v.fail("a deferred call of " + callee.Name + ", a function of C, stands outside every `unsafe` block")
		}
		count := len(callee.Params)
		if callee.Recovers {
			count-- // the panic, which the function passes when the call runs
			if !v.f.Stops && !v.f.Loop {
				v.fail("a deferred call of " + callee.Name + ", which can recover, in a function that stops no panic")
			}
		}
		v.given(s, callee, count, "a deferred call of "+callee.Name)
	case RvAddr:
		v.reaches = true
		base := v.place(s.Base)
		v.reaches = false
		if t := base; t != types.Invalid && (v.kind(dest) != types.KindRaw || !T.IsRawTyped(dest) || !v.same(T.Elem(T.Underlying(dest)), t)) {
			v.fail("the address of a place of type " + v.name(t) + " is assigned to a place of type " + v.name(dest))
		}
	case RvData:
		if t := v.operand(s.A); t != types.Invalid {
			elem := types.Uint8
			switch v.kind(t) {
			case types.KindSlice:
				elem = T.Elem(T.Underlying(t))
			case types.KindString:
			default:
				v.fail("the data pointer of a " + v.name(t))
			}
			if !T.IsRawTyped(dest) || !v.same(T.Elem(T.Underlying(dest)), elem) {
				v.fail("the data pointer of a " + v.name(t) + " is assigned to a place of type " + v.name(dest))
			}
		}
	case RvOffset:
		if t := v.operand(s.A); t != types.Invalid && (v.kind(t) != types.KindRaw || T.IsCFunc(t)) {
			v.fail("an offset from a " + v.name(t))
		} else {
			agree(t, "a moved pointer")
		}
		v.integer(s.B, "the offset of a raw pointer")
	case RvPointee:
		if t := v.pointer(s.A, "the place behind"); t != types.Invalid && !v.same(t, dest) {
			v.fail("what a " + v.name(s.A.Type) + " points at stands as a place of type " + v.name(dest))
		}
		if s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Ref || v.f.Locals[s.Dest.Root].Kind != LocalTemp {
			v.fail("what a raw pointer points at is assigned to something that is not a ref temporary")
		}
		if !s.Mut {
			v.fail("what a raw pointer points at stands as a place that cannot be written")
		}
	case RvRead:
		if t := v.pointer(s.A, "a read through"); t != types.Invalid && !v.same(t, dest) {
			v.fail("what a " + v.name(s.A.Type) + " points at is read as a " + v.name(dest))
		}
	case RvAtomic:
		v.atomic(s, dest)
	case RvExtern:
		// Held to its form by extern, with the function it stands in.
	case RvCode:
		v.code(s, dest)
	case RvErrno:
		if c, passes := T.CValueOf(dest); !passes || c.IR != "i32" {
			v.fail("the number of the last error of C is assigned to a place of type " + v.name(dest))
		}
	case RvRawSlice:
		t := v.pointer(s.A, "a window from")
		v.integer(s.B, "the length of a window from a raw pointer")
		if t != types.Invalid && (v.kind(dest) != types.KindSlice || !v.same(T.Elem(T.Underlying(dest)), t)) {
			v.fail("a window of what a " + v.name(s.A.Type) + " points at is assigned to a place of type " + v.name(dest))
		}
		if s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Ref {
			v.fail("a window from a raw pointer goes to something that is not a dependent local")
		}
	case RvRunDefers:
		if !v.f.Stops || dest != types.Bool {
			agree(types.Int, "the deferred calls that ran")
		}
		for _, arg := range s.Args {
			if local := wholeLocal(arg); local < 0 || arg.Kind != OperandCopy || !v.f.Locals[local].Dependent || v.f.Locals[local].Ref || v.f.Locals[local].Type != types.Int {
				v.fail("the deferred calls are run for something that does not hold one")
			}
		}
	case RvClone:
		if a := v.operand(s.A); a != types.Invalid && !v.same(a, dest) {
			v.fail("a copy of a " + v.name(a) + " is stored as a " + v.name(dest))
		}
		if !T.Cloneable(dest) {
			v.fail("a copy of a " + v.name(dest) + ", which cannot be copied")
		}
	case RvNew:
		a := v.operand(s.A)
		if v.kind(dest) != types.KindPointer {
			v.fail("a value on the heap is owned by a " + v.name(dest) + ", which is no pointer")
		} else if a != types.Invalid && !v.same(a, T.Elem(T.Underlying(dest))) {
			v.fail("a " + v.name(a) + " on the heap is owned by a " + v.name(dest))
		}
	case RvShare:
		a := v.operand(s.A)
		if v.kind(dest) != types.KindShared {
			v.fail("a value that owners share goes to a " + v.name(dest) + ", which is no shared value")
		} else if a != types.Invalid && !v.same(a, T.Elem(T.Underlying(dest))) {
			v.fail("a " + v.name(a) + " is shared as a " + v.name(dest))
		} else if T.OfOneGoroutine(a) {
			v.fail("a " + v.name(a) + " is shared, which one goroutine at a time may reach")
		}
	case RvReplace:
		a, base := v.operand(s.A), v.place(s.Base)
		if a != types.Invalid && base != types.Invalid && !v.same(a, base) {
			v.fail("a " + v.name(a) + " replaces a " + v.name(base))
		}
		agree(base, "what a place held")
		if !s.Dest.Global && !s.Base.Global && s.Dest.Root == s.Base.Root {
			v.fail("what a place held goes to a part of the place")
		}
	case RvBuild:
		v.build(s, dest)
		if s.Mut && (s.Flag || len(s.Args) != 1 || s.Args[0].Kind != OperandCopy || s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Ref) {
			v.fail("a function is lent to be called inside a " + v.name(dest) + ", and not from a place to a dependent local")
		}
		if s.Flag {
			// A function fills its holder with a result as it leaves, if the result holds a
			// value there, and the body of a loop over a function puts back so what it took out
			// for the turn. Drop elaboration writes out what that comes to.
			if to := wholeLocal(Copy(s.Dest, dest)); to < 0 || !v.putsBack(to) && (v.f.Locals[to].Holder != HolderOpen || v.f.Locals[to].Ref) || s.Alt != AltPresent || len(s.Args) != 1 || s.Args[0].Kind != OperandMove || s.Args[0].Place.Global || !fieldsOnly(s.Args[0].Place) || len(s.Args[0].Place.Proj) > 0 && !v.f.Locals[to].Slot {
				v.fail("a value that is built only if what it is built from is there, and that is no holder of a result")
			}
		}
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
		case T.OfOneGoroutine(a):
			v.fail("a " + v.name(a) + " is stored in a " + v.name(dest) + ", which does not say that one goroutine at a time may reach it")
		case T.IsInterface(a):
			v.fail("a " + v.name(a) + " is stored in an interface value as if it were of a type that is no interface")
		case T.Implements(a, dest).Kind != types.NoFlaw:
			v.fail("a " + v.name(a) + " is stored in a " + v.name(dest) + ", which it does not implement")
		case !takenAs(T, a, dest):
			// The rule on which signature stands for which, held here a second time.
			v.fail("a " + v.name(a) + " is stored in a " + v.name(dest) + ", and one of its methods takes as the caller's variable a parameter that the interface lists without `var`, or differs from the listed one in more")
		case s.Flag && (s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Dependent):
			v.fail("a value is lent as an interface value to something that is not a dependent local")
		case s.Flag && s.A.Kind == OperandMove:
			v.fail("a value that is lent as an interface value is moved")
		case s.Mut && (!s.Flag || s.A.Kind != OperandCopy):
			v.fail("a value is lent as an interface value for writing, and it is no place that is lent")
		}
		// The value is built where it goes, so what it is built from lies elsewhere.
		if s.A.Reads() && s.A.Place.Global == s.Dest.Global && s.A.Place.Root == s.Dest.Root {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
	case RvAs:
		a := v.operand(s.A)
		if a == types.Invalid {
			return
		}
		to := dest
		if !T.IsDynamic(a) || !T.IsDynamic(to) {
			v.fail("a " + v.name(a) + " is taken as a " + v.name(to))
			return
		}
		if s.A.Reads() && s.A.Place.Global == s.Dest.Global && s.A.Place.Root == s.Dest.Root {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
		if s.Flag && wholeLocal(Copy(s.A.Place, s.A.Type)) < 0 {
			v.fail("an interface value that was tested is not a local")
		}
		if s.Mut && (s.A.Kind != OperandCopy || s.Dest.Global || len(s.Dest.Proj) > 0 || !v.f.Locals[s.Dest.Root].Dependent || v.f.Locals[s.Dest.Root].Ref) {
			v.fail("an interface value is lent for writing as another interface type, and not from a place to a dependent local")
		}
		if !s.Flag {
			// Every method the new type asks for is one the old type asks for too.
			for i := 0; i < T.NumIMethods(to); i++ {
				m := T.IMethod(to, i)
				if k := T.IMethodIndex(a, m.Name, m.Pkg); k < 0 || !Stands(T, T.IMethod(a, k).Sig, m.Sig) {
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
	if T.Under(dest) == types.KindArray {
		v.beside(s, dest)
		return
	}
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
		if arg.Reads() && arg.Place.Global == s.Dest.Global && arg.Place.Root == s.Dest.Root {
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

// beside checks an RvBuild of an array: each element is a value that lies elsewhere, and the array
// has their bits for as long as it borrows them.
func (v *verifier) beside(s Stmt, dest types.Type) {
	T := v.p.Types
	elem := T.Elem(T.Underlying(dest))
	switch {
	case s.Alt != 0 || s.Flag || s.Mut || int64(len(s.Args)) != T.Len(T.Underlying(dest)):
		v.fail("a " + v.name(dest) + " is built from " + strconv.Itoa(len(s.Args)) + " values, or as one of several alternatives")
	case len(s.Dest.Proj) > 0 || Gathers(v.p, v.f, s.Dest) < 0:
		v.fail("a " + v.name(dest) + " is built from values that are lent, and not in a dependent local with an end")
	}
	for _, arg := range s.Args {
		if arg.Reads() && !arg.Place.Global && !s.Dest.Global && arg.Place.Root == s.Dest.Root {
			v.fail("a " + v.name(dest) + " is built from a part of the place it is assigned to")
		}
		if t := v.operand(arg); t != types.Invalid && !v.same(t, elem) {
			v.fail("an element of " + v.name(dest) + " is built from a value of type " + v.name(t))
		}
		if arg.Kind != OperandCopy {
			v.fail("an element of " + v.name(dest) + " is not lent")
		}
	}
}

func (v *verifier) target(block int32) {
	if int(block) < 0 || int(block) >= len(v.f.Blocks) {
		v.fail("a jump to a block that does not exist")
	}
}

// owned reports whether a place lies in what an interface value holds and is reached
// from the owner of the interface value, not through a borrow of it. Such a place is
// only read.
func (v *verifier) owned(place Place) bool {
	return shared(place) && (place.Global || !v.f.Locals[place.Root].Ref)
}

// given checks what an RvClosure or an RvDefer passes to the first parameters of a
// function: one operand for each, of its type.
func (v *verifier) given(s Stmt, callee Func, count int, what string) {
	if len(s.Args) != count || len(s.Passes) != count || count > len(callee.Params) {
		v.fail(what + " with " + strconv.Itoa(len(s.Args)) + " values")
		return
	}
	for i, arg := range s.Args {
		param := callee.Locals[callee.Params[i]]
		if arg.Kind == OperandNone && s.Rv == RvDefer && s.Mut {
			if !v.same(arg.Type, param.Type) {
				v.fail("value " + strconv.Itoa(i+1) + " of " + what + " has the type " + v.name(arg.Type))
			}
			continue // the body of the loop has it
		}
		v.holds = i < int(callee.Captures) && callee.Loop && v.p.Types.IsBorrow(param.Type) // a slot
		a := v.operand(arg)
		if a != types.Invalid && !v.same(a, param.Type) {
			v.fail("value " + strconv.Itoa(i+1) + " of " + what + " has the type " + v.name(a))
		}
		if pass := s.Passes[i]; (pass == PassInout || pass == PassRef) && (arg.Kind != OperandCopy || shared(arg.Place)) {
			v.fail("value " + strconv.Itoa(i+1) + " of " + what + " is not a place that can be lent")
		}
		if pass := s.Passes[i]; pass == PassInout || pass == PassRef {
			v.exact(arg, i >= int(callee.Captures) && !param.Whole && v.p.Types.CalledUnder(param.Type), "value "+strconv.Itoa(i+1)+" of "+what)
		}
		v.lent(arg, s.Passes[i], "value "+strconv.Itoa(i+1)+" of "+what)
		v.holds = false
	}
}

// exact checks an operand that lends a place for writing: whoever writes through it
// stores values of the operand's type, so the place must be of that type and no other.
// A function may be read under a type that asks its callers for more, and a place that
// holds one is never written under that type. called says that the place is lent to a
// parameter of a function type that is not declared `inout var`: the function calls
// what it is lent and stores nothing there (rule 8 of lends), so the place may hold a
// function of a type that asks its callers for less.
func (v *verifier) exact(o Operand, called bool, what string) {
	if o.Kind != OperandCopy {
		return
	}
	if t := v.place(o.Place); called && t != types.Invalid && o.Type != types.Invalid && v.p.Types.CalledUnder(t) && v.p.Types.Widens(t, o.Type) {
		return
	}
	if t := v.place(o.Place); t != types.Invalid && o.Type != types.Invalid && !v.same(t, o.Type) {
		v.fail(what + " lends a place of type " + v.name(t) + " for writing as a " + v.name(o.Type))
	}
}

// closure checks an RvClosure: the function exists, it is given what it captures, and
// what is left of its parameters and its results are those of the type of the value.
func (v *verifier) closure(s Stmt, dest types.Type) {
	T := v.p.Types
	if int(s.Func) < 0 || int(s.Func) >= len(v.p.Funcs) {
		v.fail("a function value of a function that does not exist")
		return
	}
	callee := v.p.Funcs[s.Func]
	if callee.Unsafe {
		v.fail("a function value of " + callee.Name + ", an `unsafe func`, which only an `unsafe` block may call")
	}
	if callee.Extern != "" {
		v.fail("a function value of " + callee.Name + ", a function of C, which only an `unsafe` block may call")
	}
	sig := T.Underlying(dest)
	if T.Kind(sig) != types.KindFunc {
		v.fail("a function value is assigned to a place of type " + v.name(dest))
		return
	}
	v.given(s, callee, int(callee.Captures), "a function value of "+callee.Name)
	rest := len(callee.Params) - int(callee.Captures)
	if callee.Recovers {
		rest-- // a call through a function value has no panic to recover
	}
	if rest < 0 || rest != T.Count(sig) || len(callee.Results) != T.Count(T.Results(sig)) {
		v.fail("a function value of " + callee.Name + " as a " + v.name(dest))
		return
	}
	for i := 0; i < rest; i++ {
		param := callee.Locals[callee.Params[int(callee.Captures)+i]]
		if !v.same(param.Type, T.At(sig, i)) {
			v.fail("parameter " + strconv.Itoa(i+1) + " of " + callee.Name + " as a " + v.name(dest))
		}
		// A function that may grow its parameter is a value only of a type that says
		// so: a caller through any other type may lend a window.
		if param.Whole && !T.ParamWhole(sig, i) {
			v.fail("parameter " + strconv.Itoa(i+1) + " of " + callee.Name + " is the variable that owns a slice, and " + v.name(dest) + " lends it as a slice that keeps its length")
		}
		// A function that may call what it is lent is a value only of a type that
		// lets it: a caller through a type that marks the parameter as only read
		// lends a function that others reach.
		if T.ParamReads(sig, i) && !param.ReadOnly {
			v.fail("parameter " + strconv.Itoa(i+1) + " of " + callee.Name + " may call the function it is lent, and " + v.name(dest) + " lends it for reading only")
		}
	}
	for i := 0; i < int(callee.Captures) && !T.IsMutating(sig) && !T.IsOnce(sig); i++ {
		if of := callee.Locals[callee.Params[i]].Type; T.OfOneGoroutine(of) {
			v.fail("a function value of " + callee.Name + ", which uses a " + v.name(of) + " that one goroutine at a time may reach, as a " + v.name(dest))
		}
	}
	for _, o := range s.Args {
		// The first call empties the place that the literal was handed something in, so a
		// second one must never come. The body of a loop over a function is called for every turn
		// and fills the place again, or ends the loop.
		if (o.Kind == OperandCopy || o.Kind == OperandMove) && !o.Place.Global && v.f.Locals[o.Place.Root].Slot && !T.IsOnce(dest) && !callee.Loop {
			v.fail("a function value of " + callee.Name + ", which gives away what it captured, as a " + v.name(dest))
		}
	}
	v.clause(callee, sig, int(callee.Captures), dest)
	for i, r := range callee.Results {
		if !v.same(callee.Locals[r].Type, T.At(T.Results(sig), i)) {
			v.fail("result " + strconv.Itoa(i+1) + " of " + callee.Name + " as a " + v.name(dest))
		}
	}
	bits := !s.Dest.Global && len(s.Dest.Proj) == 0 && v.f.Locals[s.Dest.Root].Dependent && !v.f.Locals[s.Dest.Root].Ref
	if s.Flag == bits {
		v.fail("a function value that owns what it captured goes to a local that owns nothing, or one that borrows to a place that owns")
	}
}

// putsBack reports whether a local is what the body of a loop over a function was handed of a place
// that it gives away: it takes the place out for the turn, and puts it back.
func (v *verifier) putsBack(local int32) bool {
	l := v.f.Locals[local]
	return v.f.Loop && l.Slot && l.Ref && v.f.Captured(local)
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
	// one. What is lent for reading goes to the callee where it lies, so a result that is
	// written there would change what the callee still reads.
	for _, d := range dests {
		for _, arg := range args {
			if (arg.Pass == PassInout || arg.Pass == PassLend) && arg.Value.Kind == OperandCopy && arg.Value.Place.Global == d.Global && arg.Value.Place.Root == d.Root {
				v.fail("a result of " + callee + " goes to a place that the call lends")
			}
		}
	}
	if len(dests) != len(yields) {
		v.fail("a call of " + callee + " with " + strconv.Itoa(len(dests)) + " places for its results")
		return
	}
	for i, d := range dests {
		v.holds = true
		dt := v.place(d)
		v.holds = false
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
	if t.Unwind != 0 {
		v.target(t.Unwind)
		if !t.MayPanic() {
			v.fail("a terminator that cannot panic has a block to unwind to")
		}
	}
	switch t.Kind {
	case TermGoto:
		v.target(t.Then)
	case TermBranch:
		v.target(t.Then)
		v.target(t.Else)
		if c := v.operand(t.A); c != types.Invalid && !T.IsBoolean(T.Underlying(c)) {
			v.fail("a branch on a value of type " + v.name(c))
		}
	case TermReturn, TermUnreachable, TermResume:
	case TermTrap:
		if a := v.operand(t.A); a != types.Invalid && v.kind(a) != types.KindEnum {
			v.fail("the trap of a switch on a closed enum is given a value of type " + v.name(a))
		}
	case TermCall:
		v.target(t.Then)
		if int(t.Func) < 0 || int(t.Func) >= len(v.p.Funcs) {
			v.fail("a call of a function that does not exist")
			return
		}
		callee := v.p.Funcs[t.Func]
		if callee.Unsafe && !v.inBlock(t.Span) {
			v.fail("a call of " + callee.Name + ", an `unsafe func`, stands outside every `unsafe` block")
		}
		if callee.Extern != "" && !v.inBlock(t.Span) {
			v.fail("a call of " + callee.Name + ", a function of C, stands outside every `unsafe` block")
		}
		if len(t.Args) != len(callee.Params) {
			v.fail("a call of " + callee.Name + " with " + strconv.Itoa(len(t.Args)) + " arguments")
			return
		}
		if callee.Recovers && len(t.Args) > 0 {
			// Only the function behind a `defer` statement hands a panic on.
			last := t.Args[len(t.Args)-1].Value
			if last.Kind != OperandZero && !(v.f.Made && v.hidden(wholeLocal(last))) {
				v.fail("a call of " + callee.Name + " is given a panic to recover")
			}
		}
		for i, arg := range t.Args {
			param := callee.Locals[callee.Params[i]]
			a := v.operand(arg.Value)
			if a != types.Invalid && !v.same(a, param.Type) {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " has the type " + v.name(a))
			}
			if arg.Pass == PassInout && arg.Value.Kind != OperandCopy {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " is not a place")
			}
			if arg.Pass == PassInout && shared(arg.Value.Place) {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + callee.Name + " lends what an interface value holds")
			}
			if arg.Pass == PassInout || arg.Pass == PassRef {
				v.exact(arg.Value, i >= int(callee.Captures) && !param.Whole && T.CalledUnder(param.Type), "argument "+strconv.Itoa(i+1)+" of "+callee.Name)
			}
			v.lent(arg.Value, arg.Pass, "argument "+strconv.Itoa(i+1)+" of "+callee.Name)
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
		if !T.IsDynamic(it) || !t.Args[0].Value.Reads() {
			v.fail("a call through something that is not an interface value in a place")
			return
		}
		if int(t.Slot) < 0 || int(t.Slot) >= T.NumIMethods(it) {
			v.fail("a call of a method that " + v.name(it) + " does not ask for")
			return
		}
		m := T.IMethod(it, int(t.Slot))
		name := "(" + v.name(it) + ")." + m.Name
		// A method the interface lists as `inout` is lent the value to change it, one
		// it lists as `sink` is given the value, and any other is lent it to read.
		first := t.Args[0]
		switch {
		case m.Mode == types.ModeSink:
			// The entry of the method consumes what the value holds and the call
			// frees the box: both are done to a value that the function owns and
			// gives away here, which is a local as a whole.
			from := first.Value.Place
			if first.Pass != PassMove || first.Value.Kind != OperandMove {
				v.fail("a call of " + name + ", which consumes the value, that is not given the value")
				return
			}
			if from.Global || len(from.Proj) > 0 || v.f.Locals[from.Root].Dependent || v.f.Locals[from.Root].Ref {
				v.fail("a call of " + name + ", which consumes the value, on a value that is no local of its own")
				return
			}
		case first.Value.Kind != OperandCopy:
			v.fail("a call of " + name + ", which is lent the value, that takes the value over")
			return
		case (first.Pass == PassInout) != (m.Mode == types.ModeInout) || (m.Mode != types.ModeInout && first.Pass != PassLend):
			v.fail("the value of a call of " + name + " is passed the wrong way")
			return
		}
		if len(t.Args)-1 != T.Count(m.Sig) {
			v.fail("a call of " + name + " with " + strconv.Itoa(len(t.Args)-1) + " arguments")
			return
		}
		for i := 1; i < len(t.Args); i++ {
			a := v.operand(t.Args[i].Value)
			if a != types.Invalid && !v.same(a, T.At(m.Sig, i-1)) {
				v.fail("argument " + strconv.Itoa(i) + " of " + name + " has the type " + v.name(a))
			}
			// The method is declared by the interface type: an argument is lent for
			// writing exactly where the interface says `inout`.
			if (t.Args[i].Pass == PassInout) != (T.ParamMode(m.Sig, i-1) == types.ModeInout) {
				v.fail("argument " + strconv.Itoa(i) + " of " + name + " is passed the wrong way")
			}
			if t.Args[i].Pass == PassInout {
				v.exact(t.Args[i].Value, !T.ParamWhole(m.Sig, i-1) && T.CalledUnder(T.At(m.Sig, i-1)), "argument "+strconv.Itoa(i)+" of "+name)
			}
		}
		yields := []types.Type{}
		results := T.LentResults(m.Sig)
		for i := 0; i < T.Count(results); i++ {
			yields = append(yields, T.At(results, i))
		}
		v.results(t.Dests, yields, name, t.Args)
	case TermCallValue:
		v.target(t.Then)
		ft := v.operand(t.A)
		if ft == types.Invalid {
			return
		}
		sig := T.Underlying(ft)
		if T.Kind(sig) != types.KindFunc || t.A.Kind != OperandCopy || shared(t.A.Place) {
			v.fail("a call through something that is not a function value in a place")
			return
		}
		name := "a " + v.name(ft)
		if len(t.Args) != T.Count(sig) {
			v.fail("a call of " + name + " with " + strconv.Itoa(len(t.Args)) + " arguments")
			return
		}
		for i, arg := range t.Args {
			a := v.operand(arg.Value)
			if a != types.Invalid && !v.same(a, T.At(sig, i)) {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + name + " has the type " + v.name(a))
			}
			if arg.Pass == PassInout && (arg.Value.Kind != OperandCopy || shared(arg.Value.Place)) {
				v.fail("argument " + strconv.Itoa(i+1) + " of " + name + " is not a place that can be lent")
			}
			if arg.Pass == PassInout || arg.Pass == PassRef {
				v.exact(arg.Value, !T.ParamWhole(sig, i) && T.CalledUnder(T.At(sig, i)), "argument "+strconv.Itoa(i+1)+" of "+name)
			}
			v.lent(arg.Value, arg.Pass, "argument "+strconv.Itoa(i+1)+" of "+name)
		}
		yields := []types.Type{}
		for i := 0; i < T.Count(T.Results(sig)); i++ {
			yields = append(yields, T.At(T.Results(sig), i))
		}
		v.results(t.Dests, yields, name, t.Args)
	case TermFind:
		v.target(t.Then)
		v.target(t.Else)
		m, k := v.operand(t.A), v.operand(t.X)
		if m == types.Invalid || k == types.Invalid {
			return
		}
		if t.A.Kind != OperandCopy || v.kind(m) != types.KindMap {
			v.fail("an entry is looked for in something that is not a map in a place")
			return
		}
		if !v.same(k, T.Key(T.Underlying(m))) {
			v.fail("an entry is looked for under a key of type " + v.name(k))
		}
		if len(t.Dests) != 1 || t.Dests[0].Global || len(t.Dests[0].Proj) > 0 || v.place(t.Dests[0]) == types.Invalid || !v.f.Locals[t.Dests[0].Root].Ref {
			v.fail("the entry that is found goes to something that does not stand for a place")
			return
		}
		if d := v.f.Locals[t.Dests[0].Root].Type; !v.same(d, T.Elem(T.Underlying(m))) {
			v.fail("the entry that is found goes to a local of type " + v.name(d))
		}
	case TermIs:
		v.target(t.Then)
		v.target(t.Else)
		a := v.operand(t.A)
		if a == types.Invalid {
			return
		}
		if wholeLocal(t.A) < 0 {
			v.fail("a test of the type of something that is not a local")
		}
		switch {
		case !T.IsDynamic(a):
			v.fail("a test of the type a " + v.name(a) + " holds")
		case t.Type == types.Invalid || T.IsUnion(t.Type) || T.IsUntyped(t.Type):
			v.fail("a test for a value of the type " + v.name(t.Type) + " in an interface value")
		case T.IsDynamic(t.Type):
			// Whether the value has the methods is found when the program runs.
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
		if T.HoldsCell(x) {
			v.fail("a comparison of two " + v.name(x) + ", which holds a cell")
		}
		if t.Op != OpEq && t.Op != OpNe {
			v.fail("a comparison that can panic with an operator that is not == or !=")
		}
		v.results(t.Dests, []types.Type{types.Bool}, "the comparison", []Arg{})
	case TermAssert:
		v.target(t.Then)
		if t.Panic == PanicDeferred || t.Panic == PanicInjected {
			if t.X.Kind != OperandNone || t.Y.Kind != OperandNone {
				v.fail("a check without operands that has one")
			}
			return
		}
		x := v.operand(t.X)
		switch t.Panic {
		case PanicHeld:
			if local := wholeLocal(t.X); local < 0 || t.X.Kind != OperandCopy || v.f.Locals[local].Holder == NotHolder || t.Y.Kind != OperandNone {
				v.fail("a check that something holds a value which is no holder")
			}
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
		case PanicMakeChan:
			if x != types.Invalid && x != types.Int {
				v.fail("the room of a new channel has the type " + v.name(x) + ", not int")
			}
		case PanicSend:
			if local := wholeLocal(t.X); local < 0 || t.X.Kind != OperandCopy || x != types.Invalid && v.kind(x) != types.KindOptional {
				v.fail("a check that a channel took a value looks at something that is not a local with an optional")
			}
		case PanicClose:
			if local := wholeLocal(t.X); local < 0 || t.X.Kind != OperandCopy || x != types.Invalid && !T.IsBoolean(T.Underlying(x)) {
				v.fail("a check that a channel was open looks at something that is not a local with a boolean")
			}
		default:
			v.fail("a check of an unknown kind")
		}
	case TermPanic:
		m := v.operand(t.A)
		switch {
		case m == types.Invalid:
		case v.kind(m) == types.KindInterface && (!T.IsDynamic(m) || T.NumIMethods(m) != 0):
			v.fail("a panic with a value of type " + v.name(m) + ", which is not made an `any`")
		case t.A.Kind == OperandCopy && !T.IsCopy(m):
			v.fail("a panic with a value of type " + v.name(m) + " that stays where it is")
		}
	case TermSwitch:
		for _, target := range t.Targets {
			v.target(target)
		}
		v.holds = true // the tag is read, and nothing of what the value holds
		a := v.operand(t.A)
		v.holds = false
		if a == types.Invalid {
			return
		}
		if wholeLocal(t.A) < 0 {
			v.fail("a switch on something that is not a local")
		}
		if a == types.Int {
			return // on the index of a case of a `select`: see choices
		}
		if n := Alternatives(T, a); n == 0 || n != len(t.Targets) {
			v.fail("a switch with " + strconv.Itoa(len(t.Targets)) + " targets on a value of type " + v.name(a))
		}
	default:
		v.fail("the block has no terminator")
	}
}
