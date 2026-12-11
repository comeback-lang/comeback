// Package mir is the middle representation of a program: every function as a control
// flow graph of basic blocks whose statements read and write places.
//
// A place is a variable, or a part of one reached through fields and indices. MIR is
// what the lowering pass produces from the checked tree and what the emitter turns
// into LLVM IR; from milestone 5 it is also what the ownership and borrow checks read.
// Every statement and terminator keeps the span of the source it came from.
package mir

import (
	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Program is a whole program in MIR.
type Program struct {
	Types   types.Table
	File    source.File
	Funcs   []Func
	Globals []Global
	Start   []int32 // the functions that run before main, in order
	Main    int32   // the index of main in Funcs
}

// Global is a package variable.
type Global struct {
	Name string // the symbol, as in `main.total`
	Type types.Type
	Span source.Span
}

// LocalKind says what a local of a function is.
type LocalKind uint8

// The kinds of local.
const (
	LocalParam  LocalKind = iota // a parameter or the receiver
	LocalResult                  // a result
	LocalVar                     // a variable of the program
	LocalTemp                    // a value the compiler holds between two steps
)

// Local is a variable of a function. A local with Ref set does not hold a value of
// its type: it stands for a value that lives elsewhere (the receiver of an `inout`
// method, an entry of a map), and reading or writing it reaches that value.
type Local struct {
	Kind LocalKind
	Name string // as the program wrote it; empty for a temporary
	Type types.Type
	Ref  bool
	Span source.Span
}

// Func is one function.
type Func struct {
	Name    string // the symbol, as in `main.gcd` or `main.Point.Add`
	Span    source.Span
	Params  []int32 // locals, the receiver first
	Results []int32 // locals
	Locals  []Local
	Blocks  []Block // block 0 is the entry
}

// Block is a basic block: statements that run in order, then one terminator.
type Block struct {
	Stmts []Stmt
	Term  Term
}

// ProjKind says how a projection goes from a value to a part of it.
type ProjKind uint8

// The kinds of projection.
const (
	ProjField    ProjKind = iota // a field of a struct, or one of the several values a result holds
	ProjIndex                    // an element of an array or slice, or a byte of a string
	ProjPayload                  // what a value with alternatives holds when it is the alternative Field
	ProjConcrete                 // what an interface value holds when that is a value of the type Type
)

// Proj is one step from a value to a part of it. The index of a ProjIndex is a local
// of type `int` or, when Local is negative, the constant Const. Lowering has already
// checked it against the length.
//
// A ProjPayload is the first step of a place, from a local that is known to hold the
// alternative it names: the place is used behind the edge of a TermSwitch for that
// alternative, with no assignment to the local since. The verifier holds every
// program to that, and the emitter compares the tag once more at every use.
//
// A ProjConcrete is the same for an interface value: the first step of a place, from a
// local that is known to hold a value of the type it names, behind the edge of a TermIs
// for that type. Such a place is only read: what it names may be shared with every
// copy of the interface value.
type Proj struct {
	Kind  ProjKind
	Field int32
	Local int32
	Const int64
	Type  types.Type
}

// Place is a variable or a part of one.
type Place struct {
	Global bool  // Root is an index into Program.Globals, not a local
	Root   int32 // a local of the function, or a global
	Proj   []Proj
}

// OperandKind says how an operand gets its value.
type OperandKind uint8

// The kinds of operand. Milestone 5 adds the move of a place.
const (
	OperandNone  OperandKind = iota
	OperandConst             // a constant: Value
	OperandCopy              // a copy of what a place holds
	OperandZero              // the zero value of Type
)

// Operand is a value a statement uses.
type Operand struct {
	Kind  OperandKind
	Type  types.Type
	Value constant.Value
	Place Place
}

// Op is an operator of a unary or binary rvalue.
type Op uint8

// The operators. OpAdd on strings joins them; the comparisons work on every
// comparable type.
const (
	OpNone  Op = iota
	OpNeg      // -x
	OpNot      // !x
	OpCompl    // ^x
	OpAdd
	OpSub
	OpMul
	OpDiv // the divisor was checked against zero
	OpRem
	OpAnd
	OpOr
	OpXor
	OpAndNot
	OpShl // a count of the width or more gives 0
	OpShr // a count of the width or more gives 0, or -1 for a negative signed value
	OpEq
	OpNe
	OpLt
	OpLe
	OpGt
	OpGe
	OpMin
	OpMax
)

// RvalueKind says how the value of an assignment is computed.
type RvalueKind uint8

// The kinds of rvalue. A and B are the operands of the statement, Base its place.
const (
	RvUse       RvalueKind = iota // A
	RvUnary                       // Op A
	RvBinary                      // A Op B
	RvConvert                     // A converted to the type of the destination
	RvLen                         // the length of A: a string, a slice or a map
	RvCap                         // the capacity of A, a slice
	RvMakeSlice                   // a new slice of length A and capacity B, all zero
	RvMakeMap                     // a new, empty map
	RvWindow                      // Base[A:B], Base being a slice, an array or a string; Flag keeps the capacity (a truncation in place)
	RvGrow                        // the slice A made B elements longer, with room for them
	RvAppend                      // the slice A with the elements of B, a slice or a string, added
	RvCopy                        // copies elements from B to the slice A; the count that was copied
	RvMapEntry                    // the entry of the map Base under the key A, created at zero when absent; the destination is a Ref local
	RvMapEnd                      // the position after the last entry of the map Base
	RvMapNext                     // the first position of the map Base from A on, before B, that holds an entry; -1 when there is none
	RvMapKey                      // the key of the map Base at position A
	RvMapValue                    // the value of the map Base at position A
	RvMapLookup                   // the value of the map Base under the key A, as an optional: nothing when the map has no such entry, and none is made
	RvMapTake                     // as RvMapLookup, and the entry is removed from the map
	RvBuild                       // a value with alternatives: the alternative Alt, holding Args
	RvTag                         // which alternative the place Base holds, as an int
	RvInterface                   // A, a value of a type that is no interface, stored in an interface value: the type of the destination
	RvAs                          // the interface value A as another interface type, that of the destination, which asks for no method A's type lacks
	RvAsMaybe                     // the interface value A as the interface type the destination, an optional, holds; nothing when what A holds lacks a method
	// RvDecode reads the character of the string A that starts at byte B. The result
	// is an int: the character in its low 32 bits and, above them, the number of bytes
	// it takes.
	RvDecode
)

// StmtKind says what a statement does.
type StmtKind uint8

// The kinds of statement.
const (
	StmtAssign StmtKind = iota // Dest = rvalue
	StmtPrint                  // writes Args to standard output; Flag: separated by spaces and followed by a new line
	StmtDelete                 // removes the key A from the map Base
	StmtClear                  // empties the map Base, or sets every element of the slice Base to zero
)

// Stmt is one statement.
type Stmt struct {
	Kind StmtKind
	Span source.Span
	Dest Place
	Rv   RvalueKind
	Op   Op
	A    Operand
	B    Operand
	Base Place
	Args []Operand
	Flag bool
	Alt  int32
}

// PanicKind says which check of a TermAssert failed, and so what the panic says.
type PanicKind uint8

// The checks. X and Y are the operands of the terminator.
const (
	PanicNone      PanicKind = iota
	PanicIndex               // needs 0 <= X < Y: the index X of something of length Y
	PanicSliceHigh           // needs 0 <= X <= Y: the high bound X of a window of something of length Y
	PanicSliceLow            // needs 0 <= X <= Y: the low bound X and the high bound Y of a window
	PanicDivide              // needs X != 0: the divisor X
	PanicShift               // needs X >= 0: the shift count X
	PanicMakeLen             // needs X >= 0: the length X of a new slice
	PanicMakeCap             // needs X <= Y: the length X and the capacity Y of a new slice
	// PanicHash needs X, the key of a map, to hold no value of a type that cannot be
	// compared. An interface value may hold one, which is known only when the program
	// runs. The check comes before the statement that uses the key.
	PanicHash
)

// TermKind says how a block ends.
type TermKind uint8

// The kinds of terminator.
const (
	TermNone        TermKind = iota // a block still under construction
	TermGoto                        // continues at Then
	TermBranch                      // continues at Then when A is true, at Else otherwise
	TermReturn                      // returns; the results are in the result locals
	TermCall                        // calls Func with Args, puts the results in Dests and continues at Then
	TermAssert                      // continues at Then when the check holds, panics otherwise
	TermPanic                       // panics with the message A, a string
	TermUnreachable                 // control never gets here
	TermSwitch                      // continues at the one of Targets for the alternative that A, a whole local, holds
	// TermCallMethod calls a method through an interface value: Args[0] is the value,
	// and Slot the position of the method among those its interface type asks for. The
	// other arguments, the results and the block to continue at are those of a TermCall.
	TermCallMethod
	// TermIs continues at Then when A, a whole local of an interface type, holds a
	// value of the type Type, and at Else otherwise.
	TermIs
	// TermCompare puts X Op Y, where Op is == or !=, in Dests[0] and continues at Then.
	// X and Y hold interface values, so the comparison panics when it meets two values
	// of one type that cannot be compared. It is a terminator for the reason a call is.
	TermCompare
)

// Arg is one argument of a call. With Ref set the callee gets the place of the value
// itself, not a copy: the receiver of an `inout` method.
type Arg struct {
	Value Operand
	Ref   bool
}

// Term is the terminator of a block. A call is a terminator so that, from milestone 7,
// the block to continue at when the callee panics has a place to go.
type Term struct {
	Kind  TermKind
	Span  source.Span
	A     Operand
	Then  int32
	Else  int32
	Func  int32
	Args  []Arg
	Dests []Place
	Panic PanicKind
	X     Operand
	Y     Operand
	// Targets has one block for each alternative of the type of A, in the order of
	// their tags.
	Targets []int32
	Op      Op         // TermCompare
	Slot    int32      // TermCallMethod
	Type    types.Type // TermIs
}

// LocalPlace returns the place of a whole local.
func LocalPlace(local int32) Place {
	return Place{Root: local}
}

// GlobalPlace returns the place of a whole package variable.
func GlobalPlace(global int32) Place {
	return Place{Global: true, Root: global}
}

// Field returns the place of a field of a place.
func Field(p Place, field int) Place {
	proj := []Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, Proj{Kind: ProjField, Field: int32(field)})
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// Index returns the place of an element of a place, at the index a local holds.
func Index(p Place, local int32) Place {
	proj := []Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, Proj{Kind: ProjIndex, Local: local})
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// IndexConst returns the place of an element of a place, at a constant index.
func IndexConst(p Place, index int64) Place {
	proj := []Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, Proj{Kind: ProjIndex, Local: -1, Const: index})
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// Payload returns the place of what a local holds when it is one alternative.
func Payload(local int32, alt int) Place {
	return Place{Root: local, Proj: []Proj{{Kind: ProjPayload, Field: int32(alt)}}}
}

// Concrete returns the place of what a local of an interface type holds when that is a
// value of the type t.
func Concrete(local int32, t types.Type) Place {
	return Place{Root: local, Proj: []Proj{{Kind: ProjConcrete, Type: t}}}
}

// Copy returns the operand that copies what a place holds.
func Copy(p Place, t types.Type) Operand {
	return Operand{Kind: OperandCopy, Type: t, Place: p}
}

// Const returns a constant operand.
func Const(v constant.Value, t types.Type) Operand {
	return Operand{Kind: OperandConst, Type: t, Value: v}
}

// Int returns a constant operand of type `int`.
func Int(v int64) Operand {
	return Operand{Kind: OperandConst, Type: types.Int, Value: constant.MakeInt(constant.FromInt64(v))}
}

// Zero returns the zero value of a type.
func Zero(t types.Type) Operand {
	return Operand{Kind: OperandZero, Type: t}
}

// RootType returns the type of the variable a place starts at.
func RootType(p Program, f Func, place Place) types.Type {
	if place.Global {
		return p.Globals[place.Root].Type
	}
	return f.Locals[place.Root].Type
}

// PlaceType returns the type of what a place holds.
func PlaceType(p Program, f Func, place Place) types.Type {
	t := RootType(p, f, place)
	for _, step := range place.Proj {
		t = Step(p.Types, t, step)
	}
	return t
}

// Step returns the type a projection leads to from a value of type t, or the invalid
// type when the projection does not apply to t.
func Step(table types.Table, t types.Type, step Proj) types.Type {
	u := table.Underlying(t)
	switch step.Kind {
	case ProjField:
		if step.Field < 0 {
			break
		}
		if table.Kind(u) == types.KindStruct && int(step.Field) < table.NumFields(u) {
			return table.Field(u, int(step.Field)).Type
		}
		if table.Kind(u) == types.KindTuple && int(step.Field) < table.Count(u) {
			return table.At(u, int(step.Field))
		}
	case ProjPayload:
		if step.Field >= 0 && int(step.Field) < Alternatives(table, t) {
			return Holds(table, t, int(step.Field))
		}
	case ProjConcrete:
		if table.IsDynamic(t) && step.Type != types.Invalid && !table.IsInterface(step.Type) {
			return step.Type
		}
	case ProjIndex:
		switch table.Kind(u) {
		case types.KindArray, types.KindSlice:
			return table.Elem(u)
		case types.KindString:
			return types.Uint8
		}
	}
	return types.Invalid
}

// A value with alternatives is an optional, a result or a union: a tag that says which
// alternative it is, and what that alternative holds. The tags are these:
//
//	T?      0 nothing, 1 a T
//	T ! E   0 an E, 1 a T (or the several values, or nothing at all, of a success)
//	union   the position of the member in the union
//
// Tag 0 is what cleared memory reads as, so the zero value of an optional is nothing,
// at every level of `T??`.
//
// An interface that lists no members is not such a value: what it holds is of any type
// that has its methods. It is looked into with TermIs and ProjConcrete.
const (
	AltAbsent  = 0 // an optional that holds nothing, or a result that holds its error
	AltPresent = 1 // an optional or a result that holds its value
)

// MaxAlternatives is how many alternatives a tag can tell apart: it is one byte. The
// checker rejects a union with more members, the verifier a type with more
// alternatives, and the emitter refuses to lay one out.
const MaxAlternatives = types.MaxMembers

// Alternatives returns how many alternatives the values of a type have, or 0 for a
// type whose values have none.
func Alternatives(table types.Table, t types.Type) int {
	switch table.Under(t) {
	case types.KindOptional, types.KindResult:
		return 2
	case types.KindInterface:
		return table.NumMembers(t)
	}
	return 0
}

// Holds returns the type of what a value of t holds when it is the alternative alt.
// An optional that is absent holds nothing, which the invalid type stands for here. A
// result that succeeds may hold a tuple: no value, or several.
func Holds(table types.Table, t types.Type, alt int) types.Type {
	switch table.Under(t) {
	case types.KindOptional:
		if alt == AltPresent {
			return table.Elem(t)
		}
	case types.KindResult:
		if alt == AltPresent {
			return table.Value(t)
		}
		return table.Err(t)
	case types.KindInterface:
		return table.Member(t, alt)
	}
	return types.Invalid
}

// AltName returns the name of an alternative in the text form of MIR.
func AltName(table types.Table, t types.Type, alt int) string {
	switch table.Under(t) {
	case types.KindOptional:
		if alt == AltPresent {
			return "some"
		}
		return "none"
	case types.KindResult:
		if alt == AltPresent {
			return "value"
		}
		return "error"
	case types.KindInterface:
		if alt >= 0 && alt < table.NumMembers(t) {
			return table.String(table.Member(t, alt))
		}
	}
	return "?"
}
