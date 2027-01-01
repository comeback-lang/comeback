// Package check verifies the meaning of a parsed file: that names are declared, that
// every expression has a type its use allows, that statements stand where they may, and
// that the file is a program cb can build. What it learns (the type and constant value
// of every expression, what every name refers to) is the input of the lowering pass.
//
// The checker reports every independent mistake it finds in one run. An expression
// whose type could not be found gets the invalid type, and nothing is said about what
// depends on it: one mistake, one message. It expects a tree that parsed cleanly.
package check

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	machine "github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// inValue stands for the function of a local variable that is declared in the value of
// a package variable.
const inValue = -2

// ObjectKind says what a name stands for.
type ObjectKind uint8

// The kinds of object.
const (
	ObjNone ObjectKind = iota
	ObjConst
	ObjVar
	ObjType
	ObjFunc
	ObjBuiltin
	ObjAbsent  // the predeclared `none`
	ObjPackage // a package that the file imports, under the name the file knows it by
	// ObjGeneric is a type that takes a type argument, `unsafe.Ptr`, `unsafe.Cell` or `unsafe.Room`:
	// Builtin says which. It is a type only with its argument.
	ObjGeneric
)

// Builtin identifies a builtin function.
type Builtin uint8

// The builtin functions this version of the compiler implements.
const (
	BuiltinNone Builtin = iota
	BuiltinAppend
	BuiltinCap
	BuiltinClear
	BuiltinClone
	BuiltinClose
	BuiltinCopy
	BuiltinDelete
	BuiltinLen
	BuiltinMake
	BuiltinMax
	BuiltinMin
	BuiltinNew
	BuiltinPanic
	BuiltinPop
	BuiltinPrint
	BuiltinPrintln
	BuiltinRecover
	BuiltinReplace
	BuiltinSame
	BuiltinShared
	BuiltinSwap
	BuiltinTake

	// What package `unsafe` holds. The first three are its generic types, and stand in
	// an ObjGeneric; the others are its functions. BuiltinCFunc is `c.Func`, the generic type
	// of package `c`.
	BuiltinPtr
	BuiltinCell
	BuiltinRoom
	BuiltinCFunc
	BuiltinAddr
	BuiltinSliceData
	BuiltinStringData
	BuiltinAdd
	BuiltinSizeof
	BuiltinAlignof
	BuiltinOffsetof
	BuiltinRead
	BuiltinWrite
	BuiltinSlice
	BuiltinCellData
	BuiltinAtomicLoad
	BuiltinAtomicStore
	BuiltinAtomicSwap
	BuiltinAtomicCompareAndSwap
	BuiltinAtomicAdd
	BuiltinAtomicAnd
	BuiltinAtomicOr
	// BuiltinErrno is `c.Errno`, the one function of package `c`.
	BuiltinErrno
	// BuiltinTypeName is the name of the type of its operand, for a message. Only the
	// package `arena` that comes with cb has it, under the name `typeName`.
	BuiltinTypeName
	// BuiltinLogOffset is where the one field that is a `Log[T]` lies in a value of the type
	// of its first operand, in bytes, where the second one is a `Ref[T]`. Only the package
	// `arena` has it, under the name `logOffset`.
	BuiltinLogOffset
	// BuiltinFieldOffset is where a field lies in a struct, in bytes: one that is read
	// through a cursor. The checker writes the call, which has the selection of the field.
	BuiltinFieldOffset
)

var builtinNames = []string{
	BuiltinNone: "", BuiltinAppend: "append", BuiltinCap: "cap", BuiltinClear: "clear",
	BuiltinClone: "clone", BuiltinClose: "close", BuiltinCopy: "copy", BuiltinDelete: "delete", BuiltinLen: "len",
	BuiltinMake: "make", BuiltinMax: "max", BuiltinMin: "min", BuiltinNew: "new",
	BuiltinPanic: "panic", BuiltinPop: "pop", BuiltinPrint: "print", BuiltinPrintln: "println",
	BuiltinRecover: "recover", BuiltinReplace: "replace", BuiltinSame: "same", BuiltinShared: "shared",
	BuiltinSwap: "swap", BuiltinTake: "take",
	BuiltinPtr: "unsafe.Ptr", BuiltinCell: "unsafe.Cell", BuiltinRoom: "unsafe.Room", BuiltinCFunc: "c.Func", BuiltinAddr: "unsafe.Addr",
	BuiltinSliceData: "unsafe.SliceData", BuiltinStringData: "unsafe.StringData",
	BuiltinAdd: "unsafe.Add", BuiltinSizeof: "unsafe.Sizeof", BuiltinAlignof: "unsafe.Alignof",
	BuiltinOffsetof: "unsafe.Offsetof", BuiltinRead: "unsafe.Read", BuiltinWrite: "unsafe.Write",
	BuiltinSlice: "unsafe.Slice", BuiltinCellData: "unsafe.CellData",
	BuiltinAtomicLoad: "unsafe.AtomicLoad", BuiltinAtomicStore: "unsafe.AtomicStore",
	BuiltinAtomicSwap: "unsafe.AtomicSwap", BuiltinAtomicCompareAndSwap: "unsafe.AtomicCompareAndSwap",
	BuiltinAtomicAdd: "unsafe.AtomicAdd", BuiltinAtomicAnd: "unsafe.AtomicAnd",
	BuiltinAtomicOr: "unsafe.AtomicOr", BuiltinErrno: "c.Errno",
	BuiltinTypeName: "typeName", BuiltinLogOffset: "logOffset", BuiltinFieldOffset: "fieldOffset",
}

// Object is something a name refers to: a constant, a variable, a type, a function or
// a builtin. Objects live in Info.Objects and are referred to by index; index 0 is no
// object.
type Object struct {
	Kind    ObjectKind
	Name    string
	Type    types.Type     // of a constant or variable; the type an ObjType names; the signature of a function
	Value   constant.Value // ObjConst
	Ident   int32          // the identifier that declares it; 0 for a predeclared object
	Func    int32          // ObjFunc: its index in Info.Funcs. ObjVar: the function it is local to, or -1
	Builtin Builtin        // ObjBuiltin
	// Pkg is the package that declares an object of package level, an index into
	// Info.Packages; Imported is, for an ObjPackage, the package that is imported.
	Pkg      int32
	Imported int32
	// generic is set for a type that is declared with type parameters: the position
	// of its declaration in the checker's list of them, plus one.
	generic int32
	// arg is set for the name of a type parameter of an alias while it stands for the
	// type argument of a use (see openArgs).
	arg    bool
	Param  bool // a parameter or a receiver
	Result bool // a result of a function
	// Ret is set for a variable that holds a result of the function on its way out of the body
	// of a loop over a function (see Func.Rets): the number of the result, plus one, and one more
	// than all of them for the error of a function that hands them out one by one (see OutApart).
	// Type is an optional of what the function is declared to return, where one that lends returns
	// a borrow.
	Ret  int32
	Mode types.Mode // of a parameter or a receiver
	// Whole is set with ModeInout for a slice parameter or receiver declared `inout
	// var`: it is lent the variable that owns the slice, not a window, so the function
	// may grow it, cut it short and assign it as a whole.
	Whole  bool
	Window bool // a local that holds a window: it covers part of a slice something else owns
	Borrow bool // a local declared with `&`: it stands for a place something else owns
	// Handle is set with Borrow for a map that is lent to be read, where the local holds the handle of
	// the map and not the address of the place that has it: for what a call lends so (see
	// types.LendsBits), and for a variable that is given such a map anywhere in the function.
	Handle bool
	// Stands is set with Window for a local declared with `&` from a place that owns its
	// slice, which the function never gives a window: it is that place for as long as
	// it lives. The checker holds it to every rule on windows, and it may be lent as
	// the variable that owns the slice, to a parameter declared `inout var`, grown
	// with `append`, given a slice to put in the place, and given another such place
	// with `&` (rulings of 2026-12-12). It holds the address of the place, where
	// another window holds a length.
	Stands bool
	// NoCall is set for a parameter in the default mode that holds a function which
	// its own function never calls: one that a template writes with a type parameter,
	// `x T`, in an instance where T stands for a function type that may change what it
	// captured. Such a parameter is lent for reading, where any other parameter of a
	// function type is lent to be called.
	NoCall bool
	// ReadOnly is set for a window or a borrow that nothing can be written through.
	ReadOnly bool
	// Written is set for a window or a borrow that the function writes through
	// somewhere: it is then the only way to what it borrows for as long as it lives.
	Written bool
	// Seen is set for the variable of a case under `&` that names an interface type:
	// it is an interface value that is lent what the case found, not a place. It is
	// set as well for a variable that is declared with an interface type from
	// `&place`: an interface value that is lent the place.
	Seen bool
	// From is the value a window or a borrow was declared from, and Source the variable
	// that value is part of; 0 when there is none.
	From   int32
	Source int32
	Used   bool // a local variable whose value is read somewhere
	// Loop is set for a variable of a `range` loop over a function. It is a parameter
	// of the function that the body of the loop is, in the mode that the function
	// which is ranged over gives the value in.
	Loop bool
	// Lit is, for a local that is declared from a function literal, the index of the
	// literal in Info.Funcs plus one. While the local is only called, or lent to a
	// function parameter, the literal borrows what it captured.
	Lit int32
	// Bound is, for a local that is declared from a method value of a variable, the
	// node of the method value plus one. While the local is only called, or lent to a
	// function parameter, the method value borrows its receiver, and Info.Aux of the
	// node says ValueLent.
	Bound int32
	// Lenders is set for a variable that holds a function value which borrows: a local
	// that is declared from the result of a call of a function with `from`, and the
	// `sink` parameter that the `from` clause of an adapter names. Such a variable is
	// called, ranged over, lent, given to an adapter, moved into a new local, or
	// returned from a function whose own clause covers what it borrows from.
	Lenders []lender

	// For package level declarations, which are resolved when they are first needed.
	state uint8 // unresolved, resolving or resolved
	spec  int32 // the NodeConstSpec, NodeVarSpec or NodeTypeSpec
	from  int32 // a constant that repeats an earlier line: the spec it takes type and values from
	place int32 // a constant or variable: its position among the names of the spec
	iota  int64 // a constant: the value of iota on its line
	// member is set for a member of a closed enum: the object of the enum's type, plus
	// one. Such a constant has the type of the enum, and its line is one of the enum's
	// body, where `from` counts only a line that gives values.
	member int32
	// above is set for a member of a closed enum that has members above it: the object
	// of the last of them. A member that is given no value counts on from that one.
	above int32
	// undecided is set for a local slice declared without a value, until its first
	// assignment says whether it owns its elements or holds a window. consumedAt and
	// writtenAt are where it was first given away and first written through.
	undecided bool
	// rootless is set for a window or a borrow that was declared from a value that no
	// variable holds, as the variable of a loop over `range &rows()`.
	rootless bool
	// raw is set for the place that a call lends where one of the values it may be a part of is
	// storage behind a raw pointer: nothing says which variable that belongs to.
	raw bool
	// cutAt is, for the variable of a loop, the window made without `&` that its
	// elements are reached through: nothing is written through the variable then.
	cutAt int32
	// sharedAt is the shared value that they are reached through, in the same way.
	sharedAt int32
	// call is set for the place that a call lends its caller: the call. No name declares
	// such an object, and what it borrows from is the argument of the call.
	call int32
	// field is set for what a field of a view borrows: the selector that reads the field. No
	// name declares such an object either (see fieldRead).
	field int32
	// found is set for what an `or` under `&` goes on with, where its block gives a place in place of the
	// one that a variable or a part of one holds: the `or`. No name declares such an object either.
	found int32
	// behind is set for the place that a call lends where that is a part of what a view
	// borrows, and none of the view: the view may end before the place does.
	behind bool
	// Cut is set for a slice parameter in the default mode that the function gives another
	// window, as `p = p[1:]` does.
	Cut bool
	// reads is set for a local that is bound to such a place without `&`, to read it: it is
	// given another one in the same way.
	reads      bool
	consumedAt int32
	writtenAt  int32
	// partAt is, for a local that owns its value, where a part of it was first written: the
	// place, a node, or 0.
	partAt int32
	// sealed is set for a borrow that was given a place which cannot be written, when
	// nothing had been written through it before: see sealedBorrows.
	sealed bool
	// calledLent is, for a borrow of the function inside an optional parameter in
	// the default mode, the first call through it, a node, or 0.
	calledLent int32
	// open is set for a variable that holds a window and was given, without `&`, a
	// slice that can be written through: `v := w` with `w inout []T`. It is a window
	// to write through when the function writes through it anywhere, and a read only
	// window otherwise.
	open bool
}

const (
	unresolved uint8 = iota
	resolving
	resolved
)

// Func is a function or method of the file.
type Func struct {
	Pkg      int32      // the package it is written in, an index into Info.Packages
	File     int32      // the file it is written in, an index into the files of the tree
	Decl     int32      // the NodeFuncDecl
	Object   int32      // its object; methods and init functions have one too, in no scope
	Name     string     // as written; a method's name without its type
	Method   bool       // declared with a receiver
	RecvType types.Type // the named type a method belongs to
	Recv     int32      // the object of the receiver, or 0
	Params   []int32    // the objects of the parameters, named or not
	Results  []int32    // the objects of the results, named or not
	Sig      types.Type // parameters (without the receiver) and results
	// Fails is set for a function declared with `! E`, and Err is that error type. A call
	// of such a function yields one value of a result type.
	Fails bool
	Err   types.Type
	// Unsafe is set for a function or a method declared `unsafe func`: only an
	// `unsafe` block may call it, and it is never a value.
	Unsafe bool
	// NoPreempt is set for a function or a method that stands below the directive
	// `//cb:nopreempt`: no preemption point is put in its body. A function literal
	// written in it is a function of its own and is not marked.
	NoPreempt bool
	// Starts is set for a function of a package that comes with cb which stands below the
	// directive `//cb:starts`: it starts goroutines for the one that calls it.
	Starts bool
	// Waiting is set for one below `//cb:waits`: a goroutine that calls it may wait there. Reports
	// name the call of either as the place, and not what the function does.
	Waiting bool
	// Support, Unwinds and NoPanic are what the directives say that only the package
	// `runtime` may write. Support is the name of the routine of the runtime's IR that
	// an `extern` declaration stands for, Unwinds is set for a function of C that does
	// not return and unwinds the stack, and NoPanic for a function that must be one that
	// no panic can leave.
	Support string
	Unwinds bool
	NoPanic bool
	// Extern is set for a function declared `extern func`: a function of C, whose
	// Name is its symbol there. It has a signature and no body, only an `unsafe`
	// block may call it. As a value it is a `c.Func`.
	Extern bool
	// Blocking is set, with Extern, for one declared `extern blocking func`: a call of it may wait in C.
	Blocking bool
	// Called is set for a function declared `extern func` with a body: C calls it. For the program it is a
	// function like any other, whose signature names types of C alone. As a value it is a `c.Func`.
	Called bool
	// NoReturn is set for one that C calls by a name which a header of its package declares as one that never
	// returns, `_Noreturn`.
	NoReturn bool
	// OfC is set, with Abstract, for the signature of a `c.Func`: what a call through a value
	// of the type is checked against.
	OfC bool
	// Dots is set for a function of C that takes any number of arguments, `...`: the place, counted from
	// one, of the first parameter behind those that its declaration names. A call that passes some there is
	// one of a function that has a parameter for each (see dotted).
	Dots int32
	// Symbol is the name that an `extern` function has in C: its own, or the one that the
	// directive `//cb:symbol` gives. One that C calls has none without the directive: C is given its
	// address.
	Symbol string
	// Through is the node of the result type of a function that can fail without a
	// `!` of its own: `func load() Loaded`, with `type Loaded = Config ! error`.
	Through int32
	// Abstract is set for a method that an interface asks for. It has a signature and
	// no body, and its Decl is the NodeMethodSpec, or 0 for the method of the
	// predeclared `error`. Every such entry comes after the functions of the file.
	Abstract bool
	// Value is set, with Abstract, for the signature of a function type: what a call
	// through a value of the type is checked against. Its Decl is the NodeFuncType.
	Value bool
	// Forwards is, for a function that the checker made for a method of an interface type, that type, and Slot
	// the position of the method in it: the function calls the method on its receiver (see forward).
	Forwards types.Type
	Slot     int32
	// Lit is set for a function literal, whose Decl is the NodeFuncLit, and Outer is
	// the function it is written in: an index into Funcs, or a negative number for the
	// value of a package variable.
	Lit   bool
	Outer int32
	// Wanted is, for a literal, the type that is asked for where it stands, or types.Invalid
	// where nothing asks for one.
	Wanted types.Type
	// Captures holds the places of the functions around a literal that it uses.
	// Escapes is set for a literal that is stored, returned or given away, which owns
	// what it captured, and EscapesAt is where that happens.
	Captures []Capture
	// Once is set for a literal that is given for a parameter declared `once func`. It is
	// called at most once, so its body may give away what it captured: Gives has the places
	// that it gives away, as the body names them.
	Once  bool
	Gives []int32
	// Leads has, for the body of a loop over a function, the names in it by which it gives a
	// borrow or a window of a function around the loop another place.
	Leads []int32
	// Renews has, for a function literal, the variables from outside of it of which it, or a literal in it, may give a
	// part something else to borrow, as the body of a loop does with `w.rows = append(w.rows, r)`.
	Renews []int32
	// Undecided is set with Once while the body is looked at, where nothing else says that the
	// literal is called at most once: the body does, by what it gives away.
	Undecided bool
	// GivenFor is, for a literal that is an argument, the parameter that it is given for.
	GivenFor int32
	// Held is set for a literal that a variable is declared with.
	Held bool
	// Mutates is set for a function literal whose body writes through a variable it
	// took from a function around it: it has a `mutating func` type.
	Mutates bool
	// Waits is the parameter that a `from` clause names where this version of cb does
	// not compile the clause yet: what the body does with it is not held against it. It
	// is -1 for a clause that was refused because it names no parameter or several, which
	// holds for all of them. In a literal without a clause it is the parameter that the type
	// which is asked for names in its own: the message on the literal says so.
	Waits int32
	// MutatesAt and MutatesWhat are, for such a literal, the first write: its node,
	// and the variable it writes through. MutatesHow says what the write is.
	MutatesAt   int32
	MutatesWhat int32
	MutatesHow  uint8
	Escapes     bool
	EscapesAt   int32
	// Returned is set, with Escapes, for a literal that a function with a `from`
	// clause returns: it holds what the clause names, borrowed where the parameter is
	// lent and taken over where it is given. Such a literal is called, lent and
	// returned, and nothing else.
	Returned bool
	// writesGlobal is the first write to a package variable in a literal, and
	// globalWritten that variable.
	writesGlobal  int32
	globalWritten int32
	// Defers lists the `defer` statements of the function, in the order they are
	// written, and Deferred is set for a literal that a `defer` statement calls.
	Defers   []int32
	Deferred bool
	// Started is set for a literal that a `go` statement calls. Once is set for it as well:
	// one goroutine calls it, and no one else has it.
	Started bool
	// Shipped is set for a literal that a goroutine is given in another way: as an argument of
	// its call, through a variable, or by a literal that the goroutine has.
	Shipped bool
	// DeferTo has, for each statement of Defers, the function that it names: a literal, a
	// function, or a method of a type that is no interface. It is -1 where the call goes
	// through a value, and what it calls is known only when the program runs.
	DeferTo []int32
	// PutsOff is set for the body of a loop over a function that has a `defer` statement, or
	// has the body of such a loop in it that does. The deferred calls are those of the function
	// around the loops, which has Later for them: a variable that no name reaches and that stands
	// for the list in which they wait. Every body on the way captures it.
	PutsOff bool
	Later   int32
	// Handed lists the variables of the function, and the parts of them, that its deferred calls are given
	// to keep, as the value a method is called on or as an argument (see handedLate).
	Handed []Handing
	// Recovers is the first call of `recover` in the body, not counting what function
	// literals in it call, or 0: such a function can stop a panic for a function that
	// defers it. Recovery is the first `defer` statement of this function that names such a
	// function, and 0 when there is none: a panic that comes out of this function may then
	// end in it, and it returns.
	Recovers int32
	Recovery int32
	// TParams holds the type parameters of a function that is declared with them. Such
	// a function is a template: its signature and its body are checked once, with the
	// type parameters as types, and no code is made for it.
	TParams []types.Type
	// generic is, for a template, its entry in the declarations with type parameters,
	// plus one.
	generic int32
	// dropped is set for a method whose receiver could not be read as one of a type
	// with type parameters: it was reported, and nothing more is checked of it.
	dropped bool
	// Of is set for an instance: the entry of the template it was made from, plus one,
	// and TArgs has its type arguments. An instance has a signature of its own, with
	// the type arguments in place of the type parameters, and parameters and results
	// of its own for those who call it; its body is the body of the template. Open is
	// set for an instance that a template asks for with its own type parameters among
	// the type arguments, as `One[[]T]` is: no code is made for it either, and every
	// instance of the template around it asks for one that is closed.
	//
	// Live is set, when every body has been checked, for an instance that the program
	// reaches with type arguments that mention no type parameter, and for the entry
	// that each function literal of its template gets for it: code is made for these.
	// Such a literal has the literal of the template in Of, the type arguments of its
	// instance in TArgs, and the entry of the function around it in Outer.
	//
	// Asked is, for an instance that is Live, the list of type arguments that first
	// asked for it: a node, or 0.
	Of    int32
	TArgs []types.Type
	Open  bool
	Live  bool
	Asked int32
	// Loop is set for the function that the body of a `range` loop over a function
	// is: a literal that is lent to the call of what the loop ranges over, with the
	// variables of the loop as its parameters. Its Decl is the NodeFuncLit that the
	// parser made of the body, and Range is the loop. State is a variable of the
	// function around the loop that no name reaches, an `int` that says how the body
	// was left; the body captures it.
	//
	// Exits lists the ways out of the body that go further than the loop: a `break`
	// or a `continue` of a statement around it. Returns is set where a `return` in
	// the body, or in the body of such a loop inside it, leaves the function around
	// them with values, and Bare where one leaves it with the results as they stand.
	// That function has Rets: variables that no name reaches, which hold the values
	// of such a `return` on their way out. There is one for each result, an optional
	// of its type, and one for the whole result of a function that can fail. Every
	// body on the way captures them.
	Loop    bool
	Range   int32
	State   int32
	Exits   []Exit
	Returns bool
	Bare    bool
	Rets    []int32
	// Stood is set for a template whose body is followed on stand in types, once for
	// the function. StandIn is set for the entries that are made for that: see
	// StandInBody and StandInReached. No code is made for them.
	Stood   bool
	StandIn uint8
	// Unread is set for a function of a package with OnDemand that nothing reaches: its body was not checked,
	// so nothing may call it.
	Unread bool
	// Built is set for an entry with StandIn that the program reaches as well: an
	// instance for a declared type that a constraint lists as a term is the instance
	// for the stand in, which is that type itself. Code is made for it, and its body
	// is followed among the stand ins too.
	Built bool
}

// Exit is a `break` or a `continue` in the body of a loop over a function that
// refers to a statement around the loop.
type Exit struct {
	Continue bool  // `continue`; otherwise `break`
	Target   int32 // the statement it refers to
}

// Template reports whether a function is declared with type parameters: checked as it
// is written, and compiled only as its instances.
func (f Func) Template() bool {
	return f.generic != 0
}

// shown names the function in a message: its name, or what a function without one is.
func (f Func) shown() string {
	if f.Lit || f.Name == "" {
		return "the function literal"
	}
	return "`" + f.Name + "`"
}

// ConvKind says what an implicit conversion does.
type ConvKind uint8

// The implicit conversions. Each wraps a value into a type that has alternatives.
const (
	ConvNone   ConvKind = iota // `none` becomes the absent value of an optional type
	ConvSome                   // a T becomes a T?
	ConvValue                  // a T becomes the value of a T ! E
	ConvError                  // an E becomes the error of a T ! E
	ConvMember                 // a member becomes its union; Index is its position
	// ConvInterface stores a value in an interface that lists no members. The value is
	// of a type that has the methods, of a union, which is stored as the member it
	// holds, or of another interface, whose value is stored as it is.
	ConvInterface
	// ConvFunc is no change of the value: a function that takes a parameter by `inout`
	// is seen as one that takes it by `inout var`. Nothing is built around the value,
	// which is moved, copied or lent as it would be under its own type.
	ConvFunc
	// ConvRaw is no change of the value either: an `unsafe.Ptr[T]` is seen as an
	// `unsafe.Pointer`, the same address that no longer says what it points at.
	ConvRaw
	// ConvChan is no change of the value: a `chan T` is seen as a `chan<- T` or as a
	// `<-chan T`, the same channel with less that may be done with it.
	ConvChan
)

// Conv is one step of the implicit conversions an expression goes through where it is
// stored: `return 1` in a function that returns `int? ! E` takes two steps, to `int?`
// and then to the result type. The checker records every step, so that lowering never
// has to guess how a value came to fit its place.
type Conv struct {
	Kind  ConvKind
	To    types.Type // the type the step yields
	Index int32      // ConvMember: the position of the member in the union
	Next  int32      // the step that follows, an index into Info.Convs; 0 for none
}

// PartConv holds the conversions of one value of a call that returns several, as in
// `a, b = f()`, which no syntax node stands for alone.
type PartConv struct {
	Node  int32 // the call, or the variable of a `range` loop
	Index int32 // which of its values
	Conv  int32 // the first step, an index into Info.Convs
}

// CallKind says what a call expression does.
type CallKind uint8

// The kinds of call.
const (
	CallNone       CallKind = iota // not checked, because of a mistake
	CallFunc                       // a function of the file
	CallMethod                     // a method; the selection is in Info.Sel of the callee
	CallBuiltin                    // a builtin
	CallConversion                 // T(x)
	// CallInterface is a method called on a value of an interface type; the selection is
	// in Info.Sel of the callee, and Func is the method the interface asks for. On a
	// union the call goes to the method of the member the value holds.
	CallInterface
	// CallValue is a call through a function value; Func is the function that says what
	// the type of the value takes and returns.
	CallValue
	// CallPointer is a call through a `c.Func`, a pointer to a function of C; Func says what
	// the function takes and returns.
	CallPointer
	// CallToEnum is `T(x)` where T is a closed enum and x is a number or a member of
	// another enum known only when the program runs: it yields `T?`, none when no member
	// of T has the value of x.
	CallToEnum
)

// Call is what the checker learned about one call expression.
type Call struct {
	Kind    CallKind
	Builtin Builtin
	Func    int32 // CallFunc, CallMethod and CallInterface: the index in Info.Funcs
	Spread  bool  // the same kinds: the one argument is a call whose results are the arguments
	// Values says, for a call that gives a `...` parameter separate values, where these go.
	Values ValuesKind
}

// ValuesKind says where the values go that a call gives to a `...` parameter.
type ValuesKind uint8

// The places for the values of a `...` parameter.
const (
	ValuesKept ValuesKind = iota // in a slice of their own, which is given away with them
	ValuesHeld                   // in an array that the caller has for the length of the call, which takes them over
	ValuesLent                   // in such an array by their bits alone: each stays with the caller, as one for any parameter does that only reads
)

// A Handing is a place that a deferred call is given to keep: the call, and the place as the program writes it.
// Argument is set where the place is one of the arguments, and not the receiver of a method.
type Handing struct {
	Call     int32
	Place    int32
	Argument bool
}

// Global is one step of package initialization.
type Global struct {
	Pkg  int32 // the package of the variable, an index into Info.Packages
	Spec int32 // the NodeVarSpec
	// Index is the position in the declaration of the variable the step initializes, or
	// -1 when one call gives every variable of the declaration its value.
	Index int32
}

// Info is what the checker learned about a file, for the passes that follow. The slices
// TypeOf, ValueOf, Ref, Sel, Aux and Calls are indexed by syntax node.
type Info struct {
	// Probe is set for the copy of the tables that the stand in instances are lowered
	// from: a program that is followed and given up, in which those instances have
	// their bodies and every other function has its signature alone (see Compiled and
	// Bodied).
	Probe   bool
	Types   types.Table
	Objects []Object
	Funcs   []Func
	// Packages has the packages of the program in the order they are initialized, and
	// Target is the one that is built.
	Packages []Package
	Target   int32
	Inits    []int32 // the init functions, in the order they run: indices into Funcs
	Main     int32   // the index of main in Funcs, or -1
	// Globals holds the steps of package initialization, in the order they run.
	Globals []Global

	TypeOf  []types.Type     // the type of every expression and type node
	ValueOf []constant.Value // the value of every constant expression
	Ref     []int32          // NodeIdent: the object it declares or refers to
	Sel     []int32          // NodeSelector: its selection, an index into Selections; 0 for none
	// Aux holds one number for nodes that need it. An element of a struct literal that
	// names its field (the NodeKeyValue): the index of the field. A slice literal: its
	// length. `break` and `continue`: the statement they refer to. A slice expression:
	// 1 when it truncates its owner in place, as in `s = s[:n]`. The position of any
	// other element of a literal is not recorded: such an element may be a literal
	// itself, which needs the number for its own length.
	//
	// An `or` expression: how its block ends (OrLeaves, OrFallback or OrEnds). A
	// comparison with `none`: 1. A type assertion on a union: the position of the member
	// it asks for. A type switch: 1 when it covers every case, by a `default` or by
	// naming every member. The guard of a type switch, `x.(type)`: SwitchTakes when a
	// case takes what x holds. A call of `new`: NewOfType when its argument is a type. A
	// call that lends a place or nothing: CallOpened where its form takes the borrow. A
	// `return` in the body of a loop over a function: ReturnsStanding where its values are
	// the named results themselves.
	Aux        []int32
	Calls      []Call
	Selections []types.Selection

	// Conv is the first implicit conversion of an expression, an index into Convs; 0 for
	// none. TypeOf holds the type the expression has before them.
	Conv  []int32
	Convs []Conv
	Parts []PartConv
	// Tag is, for the value of a `case`, the first implicit conversion the value of
	// its `switch` goes through before the two are compared; 0 for none. `switch n`
	// with `case o`, where o is an `int?`, compares as `n == o` does: n is made an
	// `int?` for that case, and keeps its own type for the others.
	Tag []int32
	// Implicit holds the object a node declares without naming it where it is used. An
	// `or` expression, and an `if` that tests for presence: the error its block sees. A
	// case of a type switch: the variable of the switch, with the type it has there. A
	// call that lends its caller a place: the place (see Info.Lends).
	Implicit []int32
	// Several has the calls that return several values of which some borrow from an argument:
	// the first of the nodes that stand for the values, a NodePart for each of them in turn.
	Several map[int32]int32
	// Opened has the arguments that are a shared value where the parameter asks for the value
	// that it leads to: that is what the call is lent, as for an argument that is written `*x`.
	Opened map[int32]bool
	// Within has the arguments that a call sees inside an optional that is made for it, and that
	// stay where they are: `size(xs)` for a parameter `xs ([]int)?`. The optional borrows them.
	Within map[int32]bool
	// InPlace has each `or` that a place under `&` is reached through and that unwraps
	// where the place is, as the `o or { return }` of `&(o or { return }).x`, and the type
	// assertion before such an `or`. The `or` that stands under the `&` itself is not one of
	// them.
	InPlace map[int32]bool
	// Found has, for each `or` under `&` whose block gives a place in place of what a variable or a part of one
	// holds, the object that stands for the two. Where a call lends the first one, that is the object of the call.
	Found map[int32]int32
	// Drained has the loops that take over what they range over, as `y := x` does: the elements are of a
	// move type, and each turn gives one of them to the variable of the loop.
	Drained map[int32]bool
	// Goes has, for each `go`, the parts of its call that are computed where the
	// statement stands, in the order they are written: see Checker.goStmt.
	Goes map[int32][]int32
	// GoesRead has those parts that are a raw pointer whose value is what is computed, and not
	// the pointer: the `p` of `go p.Show()`, for a method that reads a value of a copied type.
	GoesRead map[int32]bool
	// Held has each `or` under the `&` of a `range` that looks into a value and not into a
	// place, as the one of `range &(rows() or return)`: it gives a value of its own, which the
	// loop holds until it ends.
	Held map[int32]bool
	// Inst has, for a function with type parameters that is given its type arguments,
	// as `Map[int, string]`, the entry of Funcs that the node stands for, plus one: the
	// node is the name with its brackets.
	Inst []int32

	// Warnings is what is said of a program that is right, in the order of the source.
	Warnings []diag.Diagnostic

	// Error and Any are the predeclared types `error` and `any`.
	Error types.Type
	Any   types.Type
	// Hides says where the program hides a predeclared function by a declaration of its
	// own: a help of a later pass that names the function says so there.
	Hides []diag.Hidden
	// Layout is the layout of the machine the program is checked for: what a value of
	// a type takes there. Lowering asks it for the sizes that depend on the type
	// arguments of an instance.
	Layout types.Layout
}

// NewOfType marks a call of `new` whose argument is a type: the value on the heap starts
// as the zero value of that type.
const NewOfType = 1

// ReturnsStanding marks a `return` in the body of a loop over a function whose values are the named
// results of the function around the loop, each in its own position: nothing is moved, and the results
// are returned as they stand.
const ReturnsStanding = 1

// CallOpened marks a call whose result is an optional or a result that holds a borrow,
// where the form around it takes the borrow out. Everywhere else the call yields a value of
// its own, with a copy of what is lent.
const CallOpened = 1

// ValueLent marks a method that is used as a value where it is only lent, to a
// function parameter in the default mode: the function value borrows its receiver. In
// every other position it owns the receiver, or shares it.
const ValueLent = 2

// ValueShares marks a method value that owns its receiver by being one more owner of the shared
// value that the receiver is, or is a field of (see SharedHeld).
const ValueShares = 3

// How the block of an `or` expression ends.
const (
	OrLeaves   = 1 // it never reaches its end: it returns, breaks, continues or panics
	OrFallback = 2 // its last statement is the value to use
	OrEnds     = 3 // it ends, where no value is wanted
	OrPlace    = 4 // its last statement is a place, which is lent where the call lends none
)

// PartConv returns the first implicit conversion of one value of a call that returns
// several, or 0.
func (info Info) PartConv(node int32, index int) int32 {
	for _, p := range info.Parts {
		if p.Node == node && int(p.Index) == index {
			return p.Conv
		}
	}
	return 0
}

// operand is the result of checking one expression.
type operand struct {
	mode mode
	typ  types.Type
	val  constant.Value
	node int32
	// root is the variable at the bottom of a place: `p` for `p.items[i].name`. It is 0
	// when the operand is not a place inside a variable.
	root int32
	obj  int32 // modeBuiltin, modeFunc and modeMethod: the object
	// window is set for a slice expression on a slice or an array, for a variable
	// declared from one, and for a slice the caller lent: a value that refers to a
	// buffer something else owns. Such a value may be read and passed on as an
	// argument, and may not be kept or given away: the buffer may be an array of a
	// function that returns before the value is last used.
	window bool
	// lent is the parameter or receiver the value is, when it is a slice that the
	// caller lent for reading. It is 0 for the other windows.
	lent int32
	// amp is set for a place written with `&` in front: it is borrowed, not read.
	amp bool
	// ro is set for a window that nothing can be written through.
	ro bool
	// place is set for the value of a place under another type, as `Bytes(p.data)`,
	// and for an element of an array that the expression made, as `mk().pair[1]`: to
	// store it is to take it out of that place.
	place bool
	// dropped is set for the value of a form whose `&` was reported and is ignored:
	// what is left is a value like any other.
	dropped bool
	// reach says how far a place is from its root: the variable itself, a field of it
	// through structs only, or something inside it that cannot be left empty.
	reach uint8
	// known is set for a value that was a constant until it took the type of a type
	// parameter: val still holds it, for the mistakes a constant shows, as a divisor 0.
	known bool
	// lenders is set for a function value that borrows: what it borrows from.
	lenders []lender
	// called is set for the whole of what a call lends (see placeOfCall): the call. A part
	// of that place, a field or an element of it, is a place like any other.
	called int32
	// parts is set for the values of a call that returns several of which some borrow: the
	// first of the nodes that stand for them (see parts.go).
	parts int32
}

type mode uint8

const (
	modeInvalid  mode = iota // a mistake was reported; say nothing more about this expression
	modeNoValue              // a call of a function without results
	modeType                 // a type
	modeConst                // a constant; val is set
	modeVar                  // a place that can be assigned to
	modeMapEntry             // m[k]: can be assigned to and updated in place
	modeValue                // a computed value
	modeBuiltin              // a builtin that is not called
	modeFunc                 // a function that is not called
	modeMethod               // a method that is not called: x.m
	modeNone                 // `none`: it has no type until it is stored where an optional is expected
)

type scope struct {
	parent int32
	names  map[string]int32
}

// target records a statement that `break` or `continue` may refer to.
type target struct {
	node  int32 // the statement
	label string
	loop  bool  // a `for` statement; otherwise a `switch` or a `select`
	fn    int32 // the function the statement is written in
	asks  int32 // of a `select`: the operation of the case that is being checked, or 0
}

type label struct {
	name  string
	ident int32
	on    int32 // the statement it stands before
	used  bool
}

// resultPair is a result type `T ! E` as it is written: its two types and where.
type resultPair struct {
	value     types.Type
	err       types.Type
	valueNode int32
	errNode   int32
}

type checker struct {
	demand demand
	// builds says that the program is built, and not only checked: the emitter calls functions of its own.
	builds bool
	tree   syntax.Tree
	info   Info
	diags  []diag.Diagnostic

	// comm is the `<-ch` that the operation of a case of a `select` waits for, until it is
	// checked, and sending the value that such an operation sends (see chan.go).
	comm    int32
	sending offer
	// leaving has what the cases of a `select` send out of a place that a borrow leads to,
	// while the operations after them are checked: the place is found again once a case is
	// taken.
	leaving []reached
	// around is what leaving was before the `select` whose cases are being checked.
	around []reached
	// madeSends has the variables that the cases of a `select` send as values of another type.
	madeSends []madeSend

	scopes   []scope
	universe int32
	pkg      int32 // the scope of the package that is being checked
	current  int32 // the innermost scope

	// The packages of the program. Each has a scope for what it declares, and each
	// file a scope below that for the packages the file imports. at is the package
	// being checked and file the file, which change with every declaration, since a
	// declaration is resolved when it is first needed, from wherever that is.
	imports    []Import
	pkgScopes  []int32
	fileScopes []int32
	filePkg    []int32
	at         int32
	file       int32
	goal       int32 // the package that is built
	// importOf has the specification of each import, by its object, and dots the dot
	// imports, which the language does not have.
	importOf map[int32]int32
	// refusedUses has the names of packages in declarations that were refused as a whole.
	refusedUses []int32
	dots        []dotImport
	// unsure holds the imports whose name a second import of the file was given too.
	unsure map[int32]bool
	// shownAll is what a type of each package is written with where no file is
	// spoken of, and shownIn the same for each file: the name the file imports the
	// package under.
	shownAll []string
	shownIn  [][]string
	// offered has the names that messages offered for imports, by file.
	offered map[string]bool
	clashes []clash
	// walked marks the nodes whose qualified names were looked for, and refusedName
	// the qualified names that were reported and are not reported again.
	walked []bool
	// unevaluated is set while the operand of `unsafe.Sizeof` or of one of its siblings
	// is checked: only its type is looked at.
	unevaluated bool
	// block is the innermost `unsafe` block around what is being checked, or 0, and
	// crossed says whether something in it needs a block. inStmt is the statement
	// being checked, the innermost one that is no block, inHeader the simple one in its
	// header that is being checked, or 0, and crossedIn the statement in which an
	// operation outside a block was last reported.
	block       int32
	crossed     bool
	inStmt      int32
	inHeader    int32
	crossedIn   int32
	refusedName map[int32]bool
	// after is the statement that follows the one being checked in its list, or 0.
	after int32

	// State of the function whose body is being checked.
	// fn is the function being checked, an index into info.Funcs. Outside a function
	// it is -1, and inValue while the value of a package variable is checked: a
	// variable declared there, in the block of an `or`, is a local one.
	fn      int32
	targets []target
	labels  []label
	// pending is the label of the statement about to be checked, or the empty string.
	pending string
	// broken holds the loops and switches that some `break` leaves.
	broken map[int32]bool
	// forNode is the expression that is read next where a value of the type forType is needed,
	// by what forWhat names: a message on it can write what is meant.
	forNode int32
	forType types.Type
	forWhat string
	// sharing is the argument of the call of `shared` that is being checked.
	sharing int32
	// sharedSaid holds the shared values, by function, variable and how they are written, whose
	// change was reported, and the functions that assign `shared` as if it were a result.
	sharedSaid map[string]bool
	// unclaused holds the functions that return what they borrow and whose signature does not
	// say so, and resultsSaid the messages on what calls returned.
	unclaused   map[int32]bool
	resultsSaid []resultSaid
	// fallOK is the one `fallthrough` statement that stands where it may: the last
	// statement of the case clause being checked.
	fallOK int32
	// skipUse is an identifier on the left of an assignment: storing into a variable is
	// not a use of it.
	skipUse int32
	// appendFor is a call of append that is the whole right side of an assignment, and
	// appendTo the left side it is assigned to. appendStmt is a call of append that
	// stands as a statement.
	appendFor int32
	appendTo  int32
	// deferring is the function literal that a `defer` statement calls, while the
	// statement is checked: it runs once (see cannotMove).
	deferring  int32
	appendStmt int32
	// copyRecv is the receiver of the method that is being checked, when the method
	// has a copy of the caller's value. recvWrite is the first write to it, and recvFrom
	// the position in the file from which what is read may be read after it; recvCall is
	// the call that the copy is lent to for writing, where one writes. recvReads are the
	// names of the copy, and of borrows of it, that are read, and recvSpared those among
	// them that only say what is written. recvKept is set once something else than those
	// names may read the copy at any time.
	copyRecv   int32
	recvWrite  int32
	recvCall   int32
	recvFrom   int
	recvKept   bool
	recvReads  []int32
	recvSpared []int32
	// loopFrom is where the outermost loop around the statement being checked begins to run
	// again, in the function that holds the statement, or 0 outside of a loop.
	loopFrom int
	// stmtEnd is where the statement that is being checked ends.
	stmtEnd int
	// ranging lists the slices and maps that the `range` loops around the statement
	// being checked range over.
	ranging []ranged
	// fieldType is the type expression of the field of a struct that is being
	// resolved: the one place where `nocopy` may stand.
	fieldType int32
	// behind is the type expression of what a raw pointer points at, of what an alias stands for, or of a
	// type argument: the places where a type may stand of which only C makes a value.
	behind int32
	// embeds is the type of the embedded field that is being read, which a marker cannot be.
	embeds int32
	// orStmt is an `or` expression that stands as a statement: nothing takes its value.
	orStmt int32
	// orWhole is the `or` expression that was entered last, and orOperand what it
	// handles: a prefix operator there needs a message of its own.
	orWhole   int32
	orOperand int32
	// declUses holds, by the span of the use it reports, each E0502 on a variable
	// declared with `:=` from the optional or the result it holds; fixAtDeclarations
	// moves the fix of such a report to the declaration, where `or return` belongs.
	declUses map[source.Span]declUse
	// boxed holds, by the call of `new` or of `shared`, the operand that goes to the heap
	// there, where that is an optional or a result (see boxedAbsent).
	boxed map[int32]operand
	// lendable is the value of a new local variable while it is checked: an `&`
	// written before it would make the variable a borrow, so a fix may offer one.
	lendable int32
	// caseNode is the value of a `case` while it is compared with the value of its
	// `switch`, and caseTag the node of that value; both 0 elsewhere.
	caseNode int32
	caseTag  int32
	// ampFor is an `or` expression or a type assertion that stands under `&`: it
	// borrows what it finds where it is. unwrapOf is the operand of a form that
	// unwraps it at once, where a fix can put the `&`.
	ampFor   int32
	unwrapOf int32
	// partRead is the `or`, or the type assertion under it, that a part is read of: the `or` of
	// `(c.base or { return }).name`. lookedInto marks each one that looks into its place for
	// that, and takes nothing out: nothing is written through it (see readPart).
	partRead   int32
	partUse    partUse
	lookedInto map[int32]bool
	// mayTake holds, for one that could give its value away as well, the place that it looks
	// into (see takenAfterAll), and tookOut marks each one that did so in the end.
	mayTake map[int32]operand
	tookOut map[int32]bool
	// ampHolds is the expression of ampFor where the `&` is that of a `range`: a loop holds a
	// value that no variable holds, and lends the elements of it.
	ampHolds int32
	// toPlace has each `or` on the way to a place that is lent, whether it unwraps in place or
	// not.
	toPlace map[int32]bool
	// typesAhead has the types that were read before the expression they stand in is
	// checked (see ahead): what is wrong with one is told once.
	typesAhead map[int32]types.Type
	// learned has the value of an argument of `unsafe.Cell[T](x)` that was checked to see whether the
	// call is a conversion, until the call itself is checked.
	learned map[int32]operand
	// loopFor is the operand of the `&` that a loop has: where it is a shared value, the loop
	// goes over what that leads to, and nothing of the operand itself is borrowed.
	loopFor int32
	// returned is the value of a `return` that is being checked, or 0, and returnedWith is the
	// list of all the values of that statement.
	returned     int32
	returnedWith int32
	// clauseSaid is the last clause that a message proposed for one of these values.
	clauseSaid diag.Fix
	// askedHow says of a call how the form around it uses what the call gives, where a message
	// about a lent place that may be absent has words for that (see notOpened).
	askedHow map[int32]asking
	// opens is the operand of a form that takes the borrow out of an optional or a result
	// that a call yields: `or`, a test for presence, a comparison with `none`, and the
	// `return` of a function that lends such a value itself (see placeOfCall).
	opens int32
	// returnedWhole is the call that a `return` hands on with its values or its error, or 0.
	returnedWhole int32
	// unopened is the last call that was told to return several values which borrow, or an error,
	// and to be unwrapped where it is.
	unopened int32
	// orLends is an `or` expression that a function which lends returns: what it finds is
	// lent where it is, as under `&`, which a `return` does not take.
	orLends int32
	// askedOf is a type assertion that is compared with `none`: it only asks whether
	// the value is of the type, and takes nothing out.
	askedOf int32
	// wholes has the places that are given a whole value through a borrow of an
	// interface type: whether the borrow may stand for a value that is only lent is
	// known when every function has been checked.
	wholes []wholeWrite
	// places has the places that functions which lend return (see placesReturned).
	places []placeReturned
	// valuesLent has the function values that borrow which functions return (see
	// valuesReturned).
	valuesLent []valueLent
	// wholesAsked are the `inout var` marks on types that were still being declared.
	wholesAsked []wholeAsked
	// renewals has each way a method gives its receiver a new value, and each call of
	// a method on the receiver of another, for the cleanup methods that call them:
	// which methods do is known when every function has been checked.
	renewals []renewal
	// on is the target the program is built for, whose layout bounds the size of a
	// value.
	on machine.Target
	// binds has, for each borrow that an assignment gave another place, the borrow and
	// the variable the place is part of.
	binds []bound
	// litWrites has the writes made inside the function literals that are being
	// checked, to be followed again when the body of each ends: see changes.
	litWrites []litWrite
	// litParts has, for each function literal, the nodes of the places that it writes of what it
	// captured, and 0 for one that it writes through a borrow.
	litParts map[int32][]int32
	// again is set while those writes are followed again.
	again bool
	// selfWindows has the assignments that give a slice parameter a window held in a
	// local variable, to be checked when every function has been.
	selfWindows []selfWindow
	// throughs has every write through a borrow or a window.
	throughs []throughAt
	// selfCuts has the cuts `s = s[a:b]` of slices declared without a value that came
	// before any assignment said what the slices are, to be checked when every
	// function has been.
	selfCuts []selfCut
	narrowed []narrowing
	// sealedGiven has the places that cannot be written and were given to a borrow
	// which nothing had been written through before: see sealedBorrows.
	sealedGiven []narrowing
	// wanted holds the messages about a slice parameter that is declared `inout` and
	// used as one declared `inout var` could be: whether the word can be offered as a
	// fix is known when every call of the program has been checked. windowLent is by
	// parameter or receiver: the first call that lends it a window. asValue is by
	// function: it is used as a value somewhere, so its type is written elsewhere.
	// loopLent is by parameter or receiver: the first call that lends it a slice
	// inside a loop that ranges over that slice, which only a window allows. kept is
	// by parameter: where its function gives the window to a variable of its own,
	// which a slice that owns its elements would have to be moved for.
	wanted     []wantVar
	windowLent map[int32]source.Span
	// varArg is the place that is lent, with `&`, to the parameter varParam, which takes
	// the variable itself, while that argument is checked.
	varArg   int32
	varParam int32
	// borrowing is the operand of the `&` that a new local variable is declared from,
	// while it is checked. selecting is what a selector that is not called selects
	// from, and selectedAt that selector. A report on a function value that borrows
	// says with them what is refused.
	borrowing  int32
	selecting  int32
	selectedAt int32
	// calledLent is, for a parameter of a function type that is lent to be called, a
	// call that lends it what an `inout var` parameter would not take.
	calledLent map[int32]source.Span
	// narrowLent is, for such a parameter, a call that lends it a place of a function
	// type that asks its callers for less, which an `inout var` parameter would not
	// take either.
	narrowLent map[int32]source.Span
	// rebinds says, by function that is no literal, which names the function gives
	// another value somewhere, and where: on the left of an assignment, or under `&`
	// in a `swap`, a `replace` or a `take`. It is filled when it is first asked for.
	rebinds map[int32]map[string]int32
	// stood has the uses that were accepted because a variable stands for the place it
	// was declared from, and assignedAgain the names on the left of a `:=` that gave such
	// a variable another value: see unstand.
	stood []stoodUse
	// refusedAgain has the names on the left of an assignment that was reported: a
	// later use that is refused only because of that assignment is not reported too.
	refusedAgain  map[int32]bool
	assignedAgain map[int32]bool
	// standGiven has, for a name that is given a variable which stands for a place,
	// without `&`, the text of that variable.
	standGiven map[int32]string
	// standPlace has, where such a variable is given with `&`, the statement that
	// gives the place itself.
	standPlace map[int32]string
	// placed has, for a variable that stands for a place, the first assignment that
	// gave it another one.
	placed map[int32]int32
	// cInt is the type `c.int`, which `c.Errno()` yields.
	cInt types.Type
	// externs holds, for each symbol of C that the program declares with `extern`,
	// the functions that declare it and go together: indexes into Funcs.
	externs map[string][]int32
	// ofRuntime has the functions of C that the runtime calls, once one was asked for (see runtimeCalls).
	ofRuntime map[string]rtir.CFunction
	// namedInC holds, by symbol, the functions that the program takes from a header, and those of its own that have
	// a name for C.
	namedInC map[string][]int32
	// paramGroup holds, for the name of each parameter, the NodeParam that declares
	// it: the messages about a parameter of a function type read there how its type
	// was written.
	paramGroup map[int32]int32
	// onceArg is the argument that is being read for a parameter that is declared `once func`,
	// and argFor the parameter that the argument litArg is given for.
	onceArg int32
	// Where the call goes through a function value, no parameter that was declared stands for
	// it, and argThrough is the node of that value.
	litArg     int32
	argFor     int32
	argThrough int32
	// markNoName holds, for a function, the type of its first parameter that is
	// written `mutating func` and has no name.
	markNoName map[int32]int32
	// leftOut holds the functions and types with type parameters, which are not
	// compiled yet, each under the key of its package and its name (leftKey): the
	// message at the declaration speaks for every use. leftLocal holds the names of
	// such types declared in the function that is being checked, leftMethods the names
	// of methods with type parameters of their own, and leftSel the selectors that name
	// such a declaration of another package.
	leftOut map[string]bool
	// insts finds the instance of a function for a list of type arguments (instKey).
	insts map[string]int32
	// askedBy gives, for an instance that another instance asked for first, that one.
	askedBy map[int32]int32
	// askedAt gives, for an instance, the list of type arguments that asked for it
	// first, and formedAs what was found about a type that type arguments made.
	askedAt  map[int32]int32
	formedAs map[types.Type]unformed
	// paramStored has the types with a type parameter in them whose values a template
	// stores in an interface: from is the template.
	paramStored []typeUse
	// paramCalls has the methods that a template calls on a value of an interface type with
	// a type parameter in it, and paramAsks the types that it asks a union or an interface
	// value for where one of the two types has a type parameter in it. Which methods are meant is
	// known for each instance.
	paramCalls []dynamicCall
	paramAsks  []memberAsk
	// notFormed has the reports of types that type arguments made and that are no
	// types, by the list that asked and the type, and notFormedAt their order.
	notFormed   map[int64]diag.Diagnostic
	notFormedAt []int64
	leftLocal   map[string]bool
	leftMethods map[string]bool
	leftSel     map[int32]bool
	// gdecls holds the declarations with type parameters, whose lists are resolved
	// while their bodies are not compiled yet. gAt finds one by its package and its
	// name, and gSel by the selector that names one of another package: each holds the
	// position in gdecls plus one. A type declared in a function is found by its name
	// and the block that declares it (see localGeneric).
	gdecls []genericDecl
	// standInEnum is the closed enum without a member of the value 0 that the copy
	// types among the stand ins hold (see standin.go).
	standInEnum types.Type
	gAt         map[string]int32
	gSel        map[int32]int32
	// unsized holds the calls of `unsafe.Sizeof`, `Alignof` and `Offsetof` that are no
	// constants because they ask about a type parameter, with the text that names it.
	unsized []unsizedCall
	// tmpl is the function with type parameters whose body is being checked, as its
	// index plus one, or zero in any other function.
	tmpl int32
	// gFuncs finds the entry in gdecls of a function with type parameters by its
	// declaration, whose body is checked as a template: the position plus one.
	gFuncs map[int32]int32
	// gTypes finds the entry in gdecls of a type with type parameters that a package
	// declares, by its type spec: the position plus one.
	gTypes map[int32]int32
	// wantedInsts holds the instances of methods that the program reaches without naming
	// them: the methods of an instance of a type that is stored in an interface, the
	// cleanup method of an instance, and a method that a constraint lists. seenInsts
	// counts the instances of types that were looked at for their cleanup method.
	wantedInsts []int32
	seenInsts   int
	// typeAt gives, for an instance of a type, where the program first wrote it.
	typeAt map[types.Type]int32
	// While the right side of an alias is read in place of a use of it (see alias.go),
	// inPlaceOf is the use that the program writes, and aside holds what is found
	// there. heldBack has what was found in the declaration of an alias without type
	// parameters, which its own reading says again, or not (see tellHeldBack). reading
	// has the aliases whose right sides are being read, one inside another, up to the
	// last declared type, and readFrom is what indirect was at the start of the
	// outermost of them. circles counts the circles that were reported.
	inPlaceOf int32
	aside     []foundInPlace
	heldBack  []diag.Diagnostic
	reading   []int32
	readFrom  int
	circles   int
	// aliasRead gives what an alias stands for where it is read in place, by the alias,
	// its type arguments and whether it stands behind something that holds nothing in
	// place; aliasFailed has the readings that failed within the one that is going on.
	// aliasUses are the uses of aliases with type parameters, the first for each type
	// that they stand for, and aliasUsed has those types.
	aliasRead   map[string]types.Type
	aliasFailed map[string]bool
	aliasUses   []aliasUse
	aliasUsed   map[types.Type]bool
	// declaredOver holds, for a declared type, the type it is declared over, and
	// overWaits the types that were declared before every method was known: whether
	// the type under one has a cleanup method is asked once methodsKnown is set.
	declaredOver map[int32]types.Type
	overWaits    []int32
	// keysWait holds the keys of map types that hold an instance which is not made yet,
	// and typesDone says that every type of the program is declared (see mapKey).
	// So do resultsWait the result types (see distinct), and indistinct has those of them
	// that were refused.
	keysWait     []keyLater
	resultsWait  []resultLater
	indistinct   map[types.Type]bool
	typesDone    bool
	methodsKnown bool
	// viewsWait holds the types that were written before every type of the program was
	// declared, for the question whether they are made of a view (see composed), and anyView
	// is set where the program declares one.
	viewsWait []viewLater
	anyView   bool
	// codeWait holds in the same way each `c.Func[F]`, for the question whether C can take and
	// return what F names (see cFunc), and codeOf the function that calls through a value of
	// such a type are checked against, by F.
	codeWait []codeLater
	codeOf   map[types.Type]int32
	// dotsAt is the function type between the brackets of a `c.Func`, the one place where a type may end
	// in `...` alone, and dotsFor has the functions that were made for calls of such a function (see dotted).
	dotsAt  int32
	dotsFor map[string]int32
	// swapWith is the other argument of a `swap`, while one of the two is checked.
	swapWith int32
	// fieldAssigned is the selector that stands on the left side of an assignment, while it is
	// checked: a field of a view that borrows is then the field itself.
	fieldAssigned int32
	// deepSaid holds the types with type parameters that were reported for an instance
	// with a type argument past the limit.
	deepSaid map[types.Type]bool
	// endlessSaid says that a declaration was reported that asks for instances of itself
	// without end, and manySaid that nothing more is to be said of a program with too many
	// instances (see tellTooMany).
	endlessSaid bool
	manySaid    bool
	// deepSeen says that a type argument passed the limit since the flag was last
	// lowered, reported or not: the pass over the instances ends on it, since every
	// instance that follows would ask for a deeper one.
	deepSeen bool
	// unmetSaid holds, for a type parameter used as a type argument that does not
	// satisfy the constraint of the type parameter it stands for, that the pair was
	// reported: the first in the upper half of the key, the second in the lower.
	unmetSaid map[int64]bool
	// following is one more than the instance whose body the pass over the instances
	// is following for what it stores in interfaces, and 0 outside of that.
	following int32
	// returning is the value of a `return` while it is checked, and returningTo the
	// type of the result it is returned as: a report on the value may speak of what
	// the function promises.
	returning   int32
	returningTo types.Type
	// toExtern is the function of C that is given the value being moved, as its index and
	// one, or 0.
	toExtern int32
	// calledByC is set while the signature of a function is looked at that C calls: what crosses goes the
	// other way there.
	calledByC bool
	// captureNote and captureFix are what a report on a value that a function literal
	// cannot take with it gains, while a literal that a function returns is checked: a
	// word on the `from` clause of the function, and the fix that writes one.
	captureNote string
	captureFix  []diag.Fix
	// assigning is the value that an assignment gives to a place, while the value is
	// checked, and assignedHeld is set when the place is a variable that holds a
	// function value which borrows, and was reported as one that is not assigned.
	assigning    int32
	assignedHeld bool
	// deferredCall is the call of the `defer` statement that is being checked.
	deferredCall int32
	// going is the call of the `go` statement that is being checked. started is set while the
	// captures are checked of a literal that a goroutine has, and says how: the goroutine
	// "runs", "is given" or "uses" it.
	going   going
	started string
	// startedAt is where that goroutine is started: the word `go`, or the literal that is given for it.
	startedAt source.Span
	// listed is the selector that a list of type arguments follows, while it is
	// checked, as `c.Scale` in `c.Scale[float64]`. Where it selects a method with type
	// parameters of its own, heldRecv and heldSel keep the value it was selected on
	// and what was selected, for the one who reads the list (see methodWithList).
	// namesOnly is set while the list of a receiver is reported on a type that
	// takes none: its entries are not read as types.
	namesOnly bool
	listed    int32
	// listedCalled says that the selector with its list is called, as in
	// `c.Scale[float64](x)`.
	listedCalled bool
	heldRecv     operand
	heldSel      types.Selection
	// declsDone is set once every declaration of the packages is resolved, and unsettled
	// counts the types that a function declares and that are being resolved. Until
	// then, the type arguments a declaration is given wait in argsLater: what a type
	// argument is, and what a constraint names, is known when the declarations are.
	declsDone bool
	unsettled int
	argsLater []argCheck
	// doubt says that the declaration which is being read holds something that was read
	// from an instance and is not final. drafts has the types that were declared so, and
	// draftLists the lists of type parameters: they are read again, and rereading is set
	// meanwhile (see again.go). withheld has the messages that rested on what was not
	// final, and lastReading is set where there is nothing left to wait for.
	//
	// listFrom counts the types that were being declared when the innermost list of type
	// parameters that is being read was begun, or the innermost type that a signature asks
	// about (see readAhead).
	doubt       bool
	drafts      []int32
	listFrom    int
	isDraft     map[int32]bool
	draftLists  []int32
	rereading   bool
	lastReading bool
	withheld    []diag.Diagnostic
	// refusedOne says that a declaration was refused, and not yet what names it (see
	// refuseUsers).
	refusedOne bool
	// inListLit marks the interfaces that are written as the constraint of a type
	// parameter, in its list: no value has such an interface as its type.
	inListLit map[int32]bool
	// asConstraint marks the nodes where a type is read that may be a constraint only.
	// valueUses holds the declared types met where a value has its type before their
	// declaration was resolved. keysLater holds the map types whose key waits for the
	// list of type parameters that is being read, which inList counts.
	asConstraint map[int32]bool
	valueUses    []valueUse
	keysLater    []keyLater
	inList       int
	// resultsLater holds the result types, and termsLater the terms, that mention a
	// type parameter of the list that is being read: whether one of them may stand
	// for a result type is known when every constraint of the list is.
	resultsLater []resultLater
	termsLater   []rawTerm
	// entryLeftOut is set when `main` was declared with type parameters, and reported.
	entryLeftOut bool
	// afterName holds the array types that are written right after the name of the type
	// they declare, as in `type T[N]int`: there `[P *C]` may be meant as a list of type
	// parameters.
	afterName map[int32]int32
	// unstoodAt and unstoodCount say which messages the last call of unstand reported:
	// they are taken back when the statement that caused them is refused itself.
	unstoodAt    int
	unstoodCount int
	// defining is set while a `:=` assigns a name its block already declares.
	defining bool
	// windowGiven has the names on the left of an assignment that gives a window: the
	// one value that makes a variable which stands for a place a window.
	windowGiven map[int32]bool
	loopLent    map[int32]source.Span
	kept        map[int32]source.Span
	asValue     map[int32]bool
	// oneCall is a literal of a view, or of a slice or an array of views, that is made for one
	// call: an argument, or what a method is called on. inCall is set while the elements of
	// such a literal are checked. The fields of a view there may borrow a value that no
	// variable holds, which lives until the statement ends.
	oneCall int32
	inCall  bool
	// useNode is an expression whose value may be a function, and useKind how that
	// value is used there: called, lent, or held in a new local. heldLit is the literal
	// that was just checked as the value of a new local, plus one.
	useNode int32
	useKind uint8
	heldLit int32
	// escapeHow replaces the words that say why a literal escapes, while a use that
	// needs words of its own is checked.
	escapeHow string
	// heldBound is the method value that the declaration being checked holds, plus
	// one, and bound has the receiver of each method value that a local holds.
	heldBound int32
	bound     map[int32]operand
	// funcOf gives, for a function type, the function that calls through a value of
	// the type are checked against.
	funcOf map[types.Type]int32
	// parts has the values of the calls that return several of which some borrow, by the call
	// (see parts.go), and nth is the result that a value of a `return` is given for.
	parts map[int32]callParts

	// gifts is what the block of the `or` that was checked last gives, for each value of its
	// operand. ampMade has each `&` that the checker wrote in front of a place that such a block
	// gives, and ampSeveral the `or` whose several values the statement has an `&` in front of.
	gifts      []gift
	ampMade    map[int32]bool
	ampSeveral int32
	// readGiven has, by the call that lends a place or by the `or` (see Object.found), what the block of the `or` gives
	// that can only be read, where the call lends its place for writing.
	readGiven map[int32]int32
	nth       int
	// partNow is the value of such a call that was looked at last in the statement, or 0.
	partNow int32
	// partsTold is a call of that kind of whose values a message has said what holds for each
	// of them, or 0. It is forgotten where the first of the values is looked at again.
	partsTold int32
	// partial holds, for a function with type parameters that a call names with the
	// first ones of its type arguments, as in `Convert[int](x)`, those type arguments:
	// the call works out the rest.
	partial map[int32][]types.Type
	// madeNames is what each identifier stands for that the checker wrote, and readAs what an
	// expression was read as that is part of one that the checker wrote (see already).
	madeNames map[int32]wroteFunc
	// cursorMethods are the methods that the program declares on cursors, and graphTold the
	// types of cursors whose graph was told to have no Log for them.
	cursorMethods []cursorMethod
	graphTold     map[types.Type]bool
	readAs        map[int32]operand
	// infersLater are the checks of worked out type arguments that were asked for
	// before every declaration was read.
	infersLater []inferCheck
	// wantLit is one more than the node of a function literal that is about to be
	// read where a function type is expected, wantType that type and wantFor what
	// expects it, as a message names it. litFor keeps the last for each literal
	// whose parameters took something from the expected type.
	// asArgument is set while the arguments of a call are held against its parameters.
	asArgument bool
	// placeWanted is set where a value of the wrong type stands for a place that is lent: for
	// a parameter that is written through, for a result with a `from` clause, or for a field
	// of a view that is kept.
	placeWanted bool
	// taker is where the value that is being checked goes, if a view could stand there.
	taker    taker
	wantLit  int32
	wantType types.Type
	wantOpen []types.Type
	wantFor  string
	litFor   map[int32]string
	// loopOf has, for the NodeFuncLit that the parser made of the body of a `range`
	// loop, the loop, once it is known to range over a function.
	loopOf map[int32]int32
	// methodOf gives, for a method of an interface type that type arguments made, the
	// function that uses of it are checked against (see methodFor).
	methodOf map[methodAs]int32
	// selfName is the variable that is being declared from a function literal.
	selfName string
	// refused holds the captures that a literal that escapes could not take, so that a
	// literal around it does not report the same place again.
	refused map[string]bool
	// escapesAt is where a literal held in a variable escapes, while its captures are
	// checked.
	escapesAt int32
	// lendsWindow is set while an argument for a parameter in the default mode is
	// converted to the type of the parameter: a window among the arguments is lent
	// for the call, also as an interface value.
	lendsWindow bool
	// lendsWithin is set while an argument is passed to an optional parameter that may borrow what
	// it holds: see lentWithin.
	lendsWithin bool
	// amongValues is set while one of the values for a `...` parameter is passed that the call is
	// lent: see valuesOf.
	amongValues bool
	// lentField is set while a value is given to a lent field of a view.
	lentField bool
	// partly is, while a capture is refused, that capture, and partCopied what makes a copy of the
	// part that the literal uses, where that would do: see copiedPart.
	partly     Capture
	partCopied string
	// spelled has the text of the nodes that stand for what the program leaves out.
	spelled map[int32]string
	// asserted is the type that a type assertion asks for, while it is asked whether the value
	// may be taken out of its place.
	asserted types.Type
	// cutTexts has the nodes whose texts messages show cut short, by what is shown of them, and
	// cutShort lists what is shown.
	cutTexts map[string][]int32
	cutShort []string
	// namedFor has the names of variables that a message offered to declare, with what the
	// message was about (see namesApart). nameNow lists those of the message that is being
	// written.
	namedFor map[string]offered
	nameNow  []string
	// exchange is, while its places are checked, an assignment that exchanges the values
	// of two places, `a, b = b, a`. A value that cannot be moved out of its place is
	// then reported once for the statement, with `swap` as the fix, and exchangeSaid
	// records that it was.
	exchange     int32
	exchangeSaid bool
	// gone holds the names that tests for presence declared for their first block,
	// while their second block is checked.
	gone []int32
	// written holds the nodes of the place being written to, from the whole expression
	// down to the variable.
	written []int32
	// unions holds the union types whose members could not be checked when they were
	// met, because a type among them was still being declared.
	unions []int32
	// namedAs holds, for the type that a type declaration writes after its name, the
	// type it declares: a message about an interface names it as the program does.
	namedAs map[int32]types.Type
	// enums holds, for the object of each closed enum, the objects of its members in
	// the order they are written, and bases the integer type under it once that was
	// read: types.Invalid when it is no integer type, which was reported.
	enums map[int32][]int32
	bases map[int32]types.Type
	// countCycle is the member of a closed enum whose value was being computed when a
	// member below it, which is given no value and so counts on from it, was needed:
	// the member is defined in terms of itself, which is reported where it names the
	// one below. Zero when there is none.
	countCycle int32
	// circled holds the closed enums whose declaration was reported as a circle: one
	// circle, one message, wherever else in the declaration it shows again.
	circled map[int32]bool
	// basing holds the closed enums whose integer type is being read, and opened the
	// types whose declaration is being resolved, the innermost last. Together they say,
	// where a circle of types closes, whether it goes through the value of a member of
	// an enum.
	basing map[int32]bool
	opened []int32
	// depth is how many of opened are being resolved now: the list is kept and
	// written over, never cut.
	depth int
	// embedded holds the types that stand alone on a line of an interface and are
	// interfaces themselves: they give their methods, and are no members.
	embedded map[int32]bool
	// pairs holds the result types of the methods that interfaces ask for: whether
	// value and error can be told apart is known when every type is resolved.
	pairs []resultPair

	// State of constant declarations.
	iota   int64
	iotaOK bool
	// indirect is above zero while the element type of a slice or map is resolved: a
	// type may refer to itself there.
	indirect int

	// Dependencies between package level declarations, for the order of initialization.
	// uses[i] lists the package variables and functions that object i refers to.
	uses    map[int32][]int32
	depends int32 // the object whose initializer or body is being checked, or 0
	// stored holds the types whose values are stored in an interface somewhere, and
	// storedList the same types in the order they were met. dynamicCalls holds the
	// calls through an interface, and indirectUse the entries of uses that such a call
	// stands behind.
	stored       map[types.Type]bool
	storedList   []types.Type
	dynamicCalls []dynamicCall
	// promoted has the interface types whose methods are called for a struct that embeds them, and
	// promotedList the same types in the order they were met. promoting has the types that were looked at.
	promoted     map[types.Type]bool
	promotedList []types.Type
	promoting    map[types.Type]bool
	indirectUse  map[edge]bool
	boundUse     map[edge]bool // the uses of an instance that only the constraint of a type parameter suggests
	// copiedPlace marks the expressions that copy the value of a place: a conversion,
	// as `Kelvin(c)` of a variable of a copy type and `[]byte(s)` of a string variable,
	// an `or` without an `&`, as `o or { return }`, the type assertion before such an
	// `or`, and a call that lends a place or nothing. See copiedUnder.
	copiedPlace map[int32]bool
	// convertedFrom is the type of the value that the conversion just checked gives
	// another type: see conversion.
	convertedFrom types.Type
	// operands is set while the operands of an operator are given a type: the
	// operator is then what is checked against the rule on types with a cleanup
	// method, and not the constant beside it.
	operands bool
	// typeUses has the types that each declaration names, and cleanupUse the entries
	// of uses that stand for a cleanup method the compiler may call there, with the
	// type whose value is cleaned up.
	typeUses   []typeUse
	cleanupUse map[edge]types.Type
}

// dynamicCall is a method called on a value of an interface type: from is the object
// whose initializer or body holds the call.
type dynamicCall struct {
	from  int32
	iface types.Type
	name  string
	pkg   int32 // the package whose name it is, for a name that is not exported
	bound bool  // the call is one that the constraint of a type parameter suggests, and no more
}

// memberAsk is a type that a value of the interface type or the union holder is asked for, by a type
// assertion or a case of a type switch: from is the object whose initializer or body asks.
type memberAsk struct {
	from   int32
	holder types.Type
	asked  types.Type
}

// edge is one entry of the uses of an object.
type edge struct {
	from int32
	to   int32
}

// Check checks the files of one package, which is the whole program. Of the packages a
// file may import it knows `unsafe` and the types of `c`, which the checker holds itself; every
// other import, and the rest of `c`, needs the loader, and CheckProgram.
func Check(tree syntax.Tree) (Info, []diag.Diagnostic) {
	name := "main"
	if tree.Package != 0 {
		name = tree.Name(tree.Package)
	}
	files := []int{}
	for i := range tree.Files {
		files = append(files, i)
	}
	packages, imports := []Package{{Path: name, Name: name, Files: files}}, []Import{}
	held := map[string]int{}
	for _, file := range tree.Files {
		root := tree.Node(file.Root)
		for i := 0; i < tree.ListLen(root.A); i++ {
			decl := tree.Node(tree.ListAt(root.A, i))
			if decl.Kind != syntax.NodeImportDecl {
				continue
			}
			for j := 0; j < tree.ListLen(decl.A); j++ {
				path := tree.Node(tree.ListAt(decl.A, j)).B
				text := tree.Text(path)
				if text != `"unsafe"` && text != `"c"` {
					continue
				}
				at, known := held[text]
				if !known {
					at = len(packages)
					held[text] = at
					packages = append(packages, Package{Path: text[1 : len(text)-1], Name: text[1 : len(text)-1], Files: []int{}, Builtin: true})
				}
				imports = append(imports, Import{At: tree.Node(path).Span.Start, Package: at})
			}
		}
	}
	_, info, diags := CheckProgram(tree, packages, imports, 0, machine.Native)
	return info, diags
}

// CheckProgram checks a program: the files of all its packages, parsed into one tree.
// The packages come in the order they are initialized, each with its files, and the
// imports say which package every import of a file names. goal is the package that is
// built, and on the target it is built for. The tree that is returned is the one the
// passes that follow work on: in it a name of another package, `shapes.Area`, is one
// name.
func CheckProgram(tree syntax.Tree, packages []Package, imports []Import, goal int, on machine.Target) (syntax.Tree, Info, []diag.Diagnostic) {
	return checkAll(tree, packages, imports, goal, on, true)
}

// CheckPackage checks a package as CheckProgram checks a program, whether the package
// is a program or not: a package that is not `package main` is checked as a library,
// with every check but that it be a program, which only building and running ask (cb
// check). A package main is checked as a program, and must have its function main.
func CheckPackage(tree syntax.Tree, packages []Package, imports []Import, goal int, on machine.Target) (syntax.Tree, Info, []diag.Diagnostic) {
	return checkAll(tree, packages, imports, goal, on, false)
}

// checkAll checks the packages; program says that goal must be a program.
func checkAll(tree syntax.Tree, packages []Package, imports []Import, goal int, on machine.Target, program bool) (syntax.Tree, Info, []diag.Diagnostic) {
	nodes := make([]syntax.Node, len(tree.Nodes))
	copy(nodes, tree.Nodes)
	tree.Nodes = nodes
	lists := make([]int32, len(tree.Lists))
	copy(lists, tree.Lists)
	tree.Lists = lists
	tree.Names = tree.Names.Clone()
	wanted := demand{found: map[int32]bool{}, list: []int32{}, met: map[types.Type]bool{}, freed: map[types.Type]bool{}, runtime: map[string]int32{}}
	for _, p := range packages {
		wanted.on = wanted.on || p.OnDemand
	}
	c := checker{demand: wanted, builds: program, tree: tree, fn: -1, promoted: map[types.Type]bool{}, promoting: map[types.Type]bool{}, promotedList: []types.Type{}, typesAhead: map[int32]types.Type{}, learned: map[int32]operand{}, toPlace: map[int32]bool{}, lookedInto: map[int32]bool{}, tookOut: map[int32]bool{}, mayTake: map[int32]operand{}, enums: map[int32][]int32{}, bases: map[int32]types.Type{}, circled: map[int32]bool{}, basing: map[int32]bool{}, importOf: map[int32]int32{}, refusedUses: []int32{}, refusedName: map[int32]bool{}, litParts: map[int32][]int32{}, spelled: map[int32]string{}, cutTexts: map[string][]int32{}, cutShort: []string{}, namedFor: map[string]offered{}, nameNow: []string{}, copiedPlace: map[int32]bool{}, unsure: map[int32]bool{}, uses: map[int32][]int32{}, broken: map[int32]bool{}, unclaused: map[int32]bool{}, sharedSaid: map[string]bool{}, resultsSaid: []resultSaid{}, askedHow: map[int32]asking{}, embedded: map[int32]bool{}, namedAs: map[int32]types.Type{}, stored: map[types.Type]bool{}, indirectUse: map[edge]bool{}, boundUse: map[edge]bool{}, cleanupUse: map[edge]types.Type{}, funcOf: map[types.Type]int32{}, methodOf: map[methodAs]int32{}, partial: map[int32][]types.Type{}, madeNames: map[int32]wroteFunc{}, cursorMethods: []cursorMethod{}, graphTold: map[types.Type]bool{}, readAs: map[int32]operand{}, parts: map[int32]callParts{}, ampMade: map[int32]bool{}, readGiven: map[int32]int32{}, infersLater: []inferCheck{}, litFor: map[int32]string{}, loopOf: map[int32]int32{}, wantOpen: []types.Type{}, refused: map[string]bool{}, bound: map[int32]operand{}, windowLent: map[int32]source.Span{}, calledLent: map[int32]source.Span{}, narrowLent: map[int32]source.Span{}, loopLent: map[int32]source.Span{}, kept: map[int32]source.Span{}, asValue: map[int32]bool{}, rebinds: map[int32]map[string]int32{}, assignedAgain: map[int32]bool{}, refusedAgain: map[int32]bool{}, windowGiven: map[int32]bool{}, standGiven: map[int32]string{}, standPlace: map[int32]string{}, placed: map[int32]int32{}, externs: map[string][]int32{}, ofRuntime: map[string]rtir.CFunction{}, namedInC: map[string][]int32{}, paramGroup: map[int32]int32{}, markNoName: map[int32]int32{}, leftOut: map[string]bool{}, leftLocal: map[string]bool{}, leftMethods: map[string]bool{}, leftSel: map[int32]bool{}, afterName: map[int32]int32{}, gdecls: []genericDecl{}, gAt: map[string]int32{}, gFuncs: map[int32]int32{}, gTypes: map[int32]int32{}, wantedInsts: []int32{}, typeAt: map[types.Type]int32{}, aside: []foundInPlace{}, heldBack: []diag.Diagnostic{}, reading: []int32{}, aliasRead: map[string]types.Type{}, aliasFailed: map[string]bool{}, aliasUses: []aliasUse{}, aliasUsed: map[types.Type]bool{}, deepSaid: map[types.Type]bool{}, unmetSaid: map[int64]bool{}, declaredOver: map[int32]types.Type{}, keysWait: []keyLater{}, resultsWait: []resultLater{}, viewsWait: []viewLater{}, codeWait: []codeLater{}, codeOf: map[types.Type]int32{}, dotsFor: map[string]int32{}, indistinct: map[types.Type]bool{}, insts: map[string]int32{}, askedBy: map[int32]int32{}, askedAt: map[int32]int32{}, formedAs: map[types.Type]unformed{}, paramStored: []typeUse{}, paramCalls: []dynamicCall{}, paramAsks: []memberAsk{}, notFormed: map[int64]diag.Diagnostic{}, notFormedAt: []int64{}, inListLit: map[int32]bool{}, argsLater: []argCheck{}, gSel: map[int32]int32{}, asConstraint: map[int32]bool{}, valueUses: []valueUse{}, keysLater: []keyLater{}, resultsLater: []resultLater{}, termsLater: []rawTerm{}, drafts: []int32{}, isDraft: map[int32]bool{}, draftLists: []int32{}, withheld: []diag.Diagnostic{}}
	n := len(tree.Nodes)
	c.info = Info{
		Types:      types.New(),
		Objects:    []Object{{}},
		Main:       -1,
		TypeOf:     make([]types.Type, n),
		ValueOf:    make([]constant.Value, n),
		Ref:        make([]int32, n),
		Sel:        make([]int32, n),
		Aux:        make([]int32, n),
		Calls:      make([]Call, n),
		Selections: []types.Selection{{}},
		Conv:       make([]int32, n),
		Tag:        make([]int32, n),
		Inst:       make([]int32, n),
		Convs:      []Conv{{}},
		Implicit:   make([]int32, n),
		Several:    map[int32]int32{},
		Opened:     map[int32]bool{},
		Within:     map[int32]bool{},
		InPlace:    map[int32]bool{},
		Found:      map[int32]int32{},
		Drained:    map[int32]bool{},
		Goes:       map[int32][]int32{},
		GoesRead:   map[int32]bool{},
		Held:       map[int32]bool{},
	}
	c.universe = c.push(-1)
	c.declareUniverse()
	c.on = machine.Or(on)
	c.info.Layout = c.on.Layout
	c.setUp(packages, imports, goal)
	c.spelling()
	c.generics()
	if program {
		c.program()
	}
	for i := 0; i < len(c.tree.Nodes) && !c.anyView; i++ {
		// It is known before a type is read, and a method reads the type of its receiver.
		n := c.tree.Nodes[i]
		c.anyView = n.Kind == syntax.NodeStructType && n.Flag&syntax.FlagView != 0
	}
	methods := c.collect()
	c.collectImports()
	for _, fi := range methods {
		c.enterFile(c.info.Funcs[fi].File)
		c.current = c.home()
		c.collectMethod(fi)
		if c.info.Funcs[fi].dropped {
			// The receiver was refused where it is written: a use of the method
			// is not reported on top of that.
			c.leftMethods[c.info.Funcs[fi].Name] = true
		}
	}
	c.methodsKnown = true
	c.info.Types.MethodsDeclared()
	for _, obj := range c.overWaits {
		c.overCleanup(obj)
	}
	c.enterFile(c.firstFile(c.goal))
	c.current = c.pkg
	c.resolveAll()
	c.cursorMethodNames()
	c.bodies()
	c.recoveries()
	c.writtenInstances()
	c.instances()
	c.tellTooLarge()
	c.checkUnions()
	c.sizes()
	c.throughInterfaces()
	c.throughCleanups()
	c.initOrder()
	c.spreadWrites()
	c.spreadHandles()
	c.ledWrites()
	c.narrowedWindows()
	c.sealedBorrows()
	c.ofParameter()
	c.ownerCuts()
	c.wholesLate()
	c.lentWholes()
	c.placesReturned()
	c.valuesReturned()
	c.renewingCalls()
	c.wantedVars()
	c.unusedImports()
	c.fixAtDeclarations()
	c.settleInstances()
	c.adoptAll()
	c.forwards()
	c.tellWithheld()
	c.settleResults()
	// The passes that follow name types as the package that is built does, and each
	// sets the names of the file it speaks of.
	c.enterFile(c.firstFile(c.goal))
	c.info.Types.SetPackages(c.shownAll)
	c.info.Hides = c.hides()
	diag.Sort(c.diags)
	if len(c.diags) == 0 {
		c.info.Warnings = c.stray()
	}
	for i, d := range c.diags {
		c.diags[i].Help = c.wholeHelp(d) // some were added to after the message was reported
	}
	return c.tree, c.info, c.diags
}

func (c *checker) report(d diag.Diagnostic) {
	if c.doubt && onLines(d.Code) {
		c.withheld = append(c.withheld, d)
		return
	}
	if c.rereading && c.isRepeated(d) {
		return
	}
	if c.inPlaceOf != 0 {
		// The right side of an alias, read in place of a use of it (see aliasInPlace).
		c.aside = append(c.aside, foundInPlace{d: d, own: c.info.Objects[c.reading[0]].generic == 0})
		return
	}
	c.aboutPart(&d)
	c.withoutMade(&d)
	c.hiddenHelp(&d)
	c.typesWritten(&d)
	d.Help = c.wholeHelp(d)
	c.namesApart(&d)
	c.diags = append(c.diags, d)
}

// tell reports what a use of an alias cannot be told of later: a circle that the use
// closes, which is there for this use alone. The use may be read more than once, and the
// circle is told once.
func (c *checker) tell(d diag.Diagnostic) {
	if !c.isSaid(d) {
		c.diags = append(c.diags, d)
	}
}

// hiddenHelp sees to a help that names a predeclared function which the program hides
// where the message is, by a declaration of its own with the same name: the help says so,
// and a change that would call the wrong function is not offered as one to apply.
func (c *checker) hiddenHelp(d *diag.Diagnostic) {
	if c.current < 0 || (len(d.Help) == 0 && len(d.Fixes) == 0) {
		return
	}
	hidden := []diag.Hidden{}
	for _, name := range builtinNames {
		if name == "" || strings.Contains(name, ".") {
			continue // of package unsafe or c, which nothing hides
		}
		obj := c.lookup(name)
		if obj == 0 || c.info.Objects[obj].Kind == ObjBuiltin {
			continue
		}
		hidden = append(hidden, diag.Hidden{Name: name, By: c.hiddenBy(obj)})
	}
	d.SeeHidden(c.tree.File, hidden)
}

// hiddenBy names the declaration that hides a predeclared function, by what it declares.
func (c *checker) hiddenBy(obj int32) string {
	switch o := c.info.Objects[obj]; {
	case o.Kind == ObjPackage:
		return "import"
	case o.Kind == ObjType && c.info.Types.Kind(o.Type) == types.KindParam:
		return "type parameter"
	}
	return c.what(obj)
}

// hides returns the predeclared functions that the program hides, each with the part of
// the source where its own declaration is the one that is found: the ownership checker
// writes helps too, and looks up no names.
func (c *checker) hides() []diag.Hidden {
	out := []diag.Hidden{}
	seen := map[int32]bool{} // the instances of a function declare its variables again
	for i, o := range c.info.Objects {
		obj := int32(i)
		if o.Ident == 0 || o.Kind == ObjBuiltin || o.Name == "" || seen[o.Ident] || !predeclaredCall(o.Name) {
			continue
		}
		seen[o.Ident] = true
		h := diag.Hidden{Name: o.Name, By: c.hiddenBy(obj)}
		if o.Pkg >= 0 && int(o.Pkg) < len(c.pkgScopes) && c.scopes[c.pkgScopes[o.Pkg]].names[o.Name] == obj {
			for _, f := range c.info.Packages[o.Pkg].Files {
				part := c.tree.File.Parts()[f]
				h.In = source.Span{Start: part.Start, End: part.Start + len(part.Text)}
				out = append(out, h)
			}
			continue
		}
		if o.Kind == ObjFunc {
			continue // a method, which no name alone finds
		}
		if o.Kind == ObjPackage {
			// An import, known in the file that writes it.
			for f, scope := range c.fileScopes {
				if part := c.tree.File.Parts()[f]; c.scopes[scope].names[o.Name] == obj {
					h.In = source.Span{Start: part.Start, End: part.Start + len(part.Text)}
					out = append(out, h)
				}
			}
			continue
		}
		if h.In = c.scopeOf(o.Ident); h.In.End > h.In.Start {
			out = append(out, h)
		}
	}
	return out
}

// predeclaredCall reports whether a name is that of a predeclared function.
func predeclaredCall(name string) bool {
	for _, b := range builtinNames {
		if b == name {
			return true
		}
	}
	return false
}

// scopeOf returns the part of the source where a local name means what an identifier
// declares: from the end of the statement that declares it to the end of the block or the
// statement around that, and the whole of a function for a parameter, a type parameter or
// a result of it.
func (c *checker) scopeOf(ident int32) source.Span {
	at := c.span(ident)
	out, from, whole := source.Span{}, at.End, false
	for _, n := range c.tree.Nodes {
		if n.Span.Start > at.Start || n.Span.End < at.End {
			continue
		}
		if n.Kind == syntax.NodeAssign || n.Kind == syntax.NodeVarSpec || n.Kind == syntax.NodeConstSpec || n.Kind == syntax.NodeRange {
			// `clone := f(clone(a))` still calls what the name meant before.
			for i := 0; i < c.tree.ListLen(n.A); i++ {
				if c.tree.ListAt(n.A, i) != ident {
					continue
				}
				from = n.Span.End
				if n.Kind == syntax.NodeRange {
					from = c.span(n.B).End
				}
			}
		}
		// The declaration of a template is left out of the tree that the passes read (see
		// leaveOut), and has its type parameters all the same.
		function := n.Kind == syntax.NodeFuncDecl || n.Kind == syntax.NodeFuncLit || n.Kind == syntax.NodeFuncType || n.Kind == syntax.NodeMethodSpec || n.Kind == syntax.NodeBad
		switch n.Kind {
		case syntax.NodeBlock, syntax.NodeCase, syntax.NodeIf, syntax.NodeFor, syntax.NodeRange, syntax.NodeSwitch, syntax.NodeTypeSwitch, syntax.NodeSelect, syntax.NodeCommCase, syntax.NodeOr:
		default:
			if !function {
				continue
			}
		}
		if out.End == 0 || n.Span.End-n.Span.Start < out.End-out.Start {
			out, whole = n.Span, function
		}
	}
	if !whole && out.End > 0 {
		out.Start = from
	}
	return out
}

// sizes reports every type that takes more room than a value can have. The sizes of
// the types of a program are computed with 64 bits, by cb and by LLVM alike; a type
// such as `[1 << 30][1 << 30]int` would wrap them, and a frame made for it would be
// smaller than what the program writes to. A type is reported where it is written,
// and one that is never written, as the type of a literal is, at the first value of it.
// The package variables have a bound of their own. All of it is checked last, in a
// program that has no other mistake.
func (c *checker) sizes() {
	T := &c.info.Types
	layout := c.on.Layout
	seen := map[types.Type]bool{}
	look := func(node int32) {
		c.from(node)
		t := c.info.TypeOf[node]
		if t == types.Invalid || T.IsUntyped(t) || T.Kind(t) == types.KindTuple || seen[T.Underlying(t)] {
			return
		}
		large, own := T.TooLarge(t, layout)
		if !large {
			return
		}
		seen[T.Underlying(t)] = true
		if !own {
			return // the part that is too large is reported where it is written
		}
		if c.on.Name != "" {
			c.tooLargeOn(node, t)
			return
		}
		c.notYet(c.span(node), "types whose values take more than 1 TiB", []string{
			"a value of type `" + c.typeName(t) + "` would take more than " + strconv.FormatInt(types.MaxSize, 10) + " bytes; cb keeps every size far from the 64 bits in which sizes are counted, so that none can wrap around",
			"what is that large belongs in a slice, which gets its room when the program runs: `make([]T, n)`",
		})
	}
	if len(c.diags) > 0 {
		// A type that was reported may have no size at all, as one that contains
		// itself has not.
		return
	}
	for pass := 0; pass < 2; pass++ {
		for i := 1; i < len(c.info.TypeOf); i++ {
			node := int32(i)
			k := c.tree.Node(node).Kind
			written := k == syntax.NodeArrayType || k == syntax.NodeStructType || k == syntax.NodeInterfaceType || k == syntax.NodeOptionalType || k == syntax.NodeResultType
			if written == (pass == 0) {
				look(node)
			}
		}
	}
	if len(c.diags) > 0 {
		return
	}
	// The package variables lie together in the program, where its code reaches them
	// with offsets of 32 bits. Past that the linker gives up, in words of its own.
	total := int64(0)
	for _, o := range c.info.Objects {
		if o.Kind != ObjVar || o.Func != -1 || o.Ident == 0 || o.Type == types.Invalid {
			continue
		}
		c.from(o.Ident)
		size := T.Size(o.Type, layout)
		if size <= maxGlobals-total {
			total += size
			continue
		}
		c.notYet(c.span(o.Ident), "package variables that take more than 1 GiB together", []string{
			"`" + o.Name + "` takes " + strconv.FormatInt(size, 10) + " bytes, which brings the package variables of the program past " + strconv.FormatInt(maxGlobals, 10) + " bytes; they lie together in the program, within the reach of its code",
			"what is that large belongs in a slice, which gets its room when the program runs: `make([]T, n)`",
		})
		return
	}
}

// tooLargeOn reports a type whose values take more room than the target the program
// is built for allows, on a target that is not the machine cb runs on.
func (c *checker) tooLargeOn(node int32, t types.Type) {
	most := c.on.Layout.Max
	size := c.info.Types.Size(t, c.on.Layout)
	takes := "a value of this type takes " + strconv.FormatInt(size, 10) + " bytes"
	if size >= 1<<62 {
		// The sizes in package types stop counting there, so that they never wrap.
		takes = "a value of this type takes more bytes than 64 bits can count"
	}
	c.report(diag.Diagnostic{
		Code:    diag.TooLargeForTarget,
		Message: "values of type `" + c.typeName(t) + "` are too large for " + c.on.Name,
		Primary: diag.Label{Span: c.span(node), Text: takes + ", and the most is " + strconv.FormatInt(most, 10) + " (1 GiB)"},
		Notes: []string{
			"on " + c.on.Name + " an address has 32 bits, and cb keeps a value, like one allocation when the program runs, to at most 1 GiB: a size or an offset past what 32 bits hold would wrap around, and the program would write past the room it was given",
		},
		Help: []string{
			"keep the data in smaller values, as a slice of slices, each of which gets its own room when the program runs; or build the program for this machine, where a value may take up to 1 TiB",
		},
	})
}

// maxGlobals is the most bytes the package variables of a program may take together.
const maxGlobals = 1 << 30

// ---- Scopes and objects

func (c *checker) push(parent int32) int32 {
	c.scopes = append(c.scopes, scope{parent: parent, names: map[string]int32{}})
	c.current = int32(len(c.scopes) - 1)
	return c.current
}

func (c *checker) open() {
	c.push(c.current)
}

func (c *checker) close() {
	c.current = c.scopes[c.current].parent
}

func (c *checker) add(o Object) int32 {
	if o.Ident != 0 {
		o.Pkg = c.at
	}
	c.info.Objects = append(c.info.Objects, o)
	return int32(len(c.info.Objects) - 1)
}

// lookup finds a name in the current scope and the scopes around it. A name of another
// package, `shapes.Area`, is found in that package: it was made one name where the
// file knows `shapes` as an import.
func (c *checker) lookup(name string) int32 {
	if dot := strings.IndexByte(name, '.'); dot > 0 && len(c.fileScopes) > 0 {
		if q, ok := c.scopes[c.home()].names[name[:dot]]; ok && c.info.Objects[q].Kind == ObjPackage {
			if obj := c.scopes[c.pkgScopes[c.info.Objects[q].Imported]].names[name[dot+1:]]; obj != 0 {
				return obj
			}
		}
		// An import that was refused its name, which was reported.
		for _, q := range c.clashing(name[:dot]) {
			if obj := c.scopes[c.pkgScopes[c.info.Objects[q].Imported]].names[name[dot+1:]]; obj != 0 {
				return obj
			}
		}
		return 0
	}
	for s := c.current; s >= 0; s = c.scopes[s].parent {
		if obj, ok := c.scopes[s].names[name]; ok {
			return obj
		}
	}
	return 0
}

// what names the kind of an object in a message.
func (c *checker) what(obj int32) string {
	o := c.info.Objects[obj]
	switch o.Kind {
	case ObjConst:
		return "constant"
	case ObjVar:
		switch {
		case o.Param && o.Func >= 0 && c.info.Funcs[o.Func].Recv == obj:
			return "receiver"
		case o.Param && o.Loop:
			return "loop variable"
		case o.Param:
			return "parameter"
		case o.Result:
			return "result"
		}
		return "variable"
	case ObjType:
		return "type"
	case ObjFunc:
		return "function"
	case ObjBuiltin:
		return "builtin"
	case ObjAbsent:
		return "predeclared value"
	case ObjPackage:
		return "package"
	case ObjGeneric:
		return "type that takes a type argument"
	}
	return "name"
}

// declare puts an object into the current scope under its name. A name that the scope
// already holds is reported, and the first declaration stays. The blank name `_` is
// never put into a scope.
func (c *checker) declare(obj int32) bool {
	o := c.info.Objects[obj]
	if o.Ident != 0 {
		c.info.Ref[o.Ident] = obj
	}
	if o.Name == "_" || o.Name == "" {
		return true
	}
	if first, ok := c.scopes[c.current].names[o.Name]; ok {
		c.redeclared(o.Name, o.Ident, first)
		return false
	}
	c.scopes[c.current].names[o.Name] = obj
	return true
}

func (c *checker) redeclared(name string, ident int32, first int32) {
	d := diag.Diagnostic{
		Code:    diag.Redeclared,
		Message: "`" + name + "` is declared twice",
		Primary: diag.Label{Span: c.tree.Node(ident).Span, Text: "declared again here"},
	}
	where := "block"
	if c.current == c.pkg {
		where = "package"
	}
	if at := c.info.Objects[first].Ident; at != 0 {
		d.Related = []diag.Label{{Span: c.tree.Node(at).Span, Text: "first declared here"}}
	}
	d.Notes = []string{"a name can be declared only once in a " + where}
	d.Help = []string{"remove one of the two declarations, or give one a different name"}
	if (name == "inout" || name == "sink") && where == "block" && c.info.Objects[first].Kind == ObjVar {
		// `(inout []int, inout []int)`, written for two parameters or results that have a mode.
		d.Notes = append(d.Notes, "a mode follows the name of a parameter, as in `p "+name+" []int`. Where no name stands before it, `"+name+"` is the name itself, as it is in Go; and a result has no mode")
	}
	c.report(d)
}

// span returns the span of a node.
func (c *checker) span(node int32) source.Span {
	return c.tree.Node(node).Span
}

// text returns the source text of a node, for messages. Long text is cut, but for what a help
// shows to be written (see wholeHelp).
func (c *checker) text(node int32) string {
	text := c.spelled[node]
	if text == "" {
		text = c.tree.Text(node)
	}
	short := shortened(text)
	if short != text {
		if len(c.cutTexts[short]) == 0 {
			c.cutShort = append(c.cutShort, short)
		}
		c.cutTexts[short] = append(c.cutTexts[short], node)
	}
	return short
}

// offered is what a message offered to declare a variable for: the statement that it is about, and
// the text that it marks there.
type offered struct {
	stmt int32
	text string
}

// namesApart gives the variables that a message offers to declare other names, where an earlier
// message about the same statement offered these for something else: what the two say can then
// be done together. Two messages about one place offer one variable for both.
func (c *checker) namesApart(d *diag.Diagnostic) {
	about := offered{stmt: c.inStmt, text: c.tree.File.Slice(d.Primary.Span)}
	for _, name := range c.nameNow {
		if was, seen := c.namedFor[name]; seen && was != about && was.stmt == about.stmt && about.stmt != 0 {
			other := pick(name == "v", "w", name+"2")
			for was, seen = c.namedFor[other]; c.taken(other) || seen && was != about && was.stmt == about.stmt; was, seen = c.namedFor[other] {
				other += "2"
			}
			for i, help := range d.Help {
				d.Help[i] = renamedIn(help, name, other)
			}
			name = other
		}
		c.namedFor[name] = about
	}
	c.nameNow = []string{}
}

// renamedIn returns a text of a message with a name replaced by another in the code that it
// shows, which stands between backquotes.
func renamedIn(text string, name string, other string) string {
	parts := strings.Split(text, "`")
	for i, code := range parts {
		if i%2 == 0 {
			continue
		}
		out, at := "", 0
		for at < len(code) {
			end := at
			for end < len(code) && partOfName(code[end]) {
				end++
			}
			if end == at {
				out, at = out+code[at:at+1], at+1
				continue
			}
			out, at = out+pick(code[at:end] == name, other, code[at:end]), end
		}
		parts[i] = out
	}
	return strings.Join(parts, "`")
}

// partOfName reports whether a byte of a program belongs to a name or a number.
func partOfName(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

// wholeHelp returns the helps of a message with the texts written out that text cut short: a
// help shows what is to be written, and `clone(t.lists[0].na...)` is no program.
func (c *checker) wholeHelp(d diag.Diagnostic) []string {
	help := []string{}
	for _, line := range d.Help {
		if strings.Contains(line, "...") {
			for _, short := range c.cutShort {
				if strings.Contains(line, short) {
					line = strings.ReplaceAll(line, short, c.wholeText(short, d.Primary.Span))
				}
			}
		}
		help = append(help, line)
	}
	return help
}

// wholeText returns the text that was cut to short, for a message about the code at a span. Of
// several that begin alike, that is the one in the span, or in the statement around it. Where
// that leaves two, and for a text of several lines or a long one, it returns what is given.
func (c *checker) wholeText(short string, about source.Span) string {
	around := []source.Span{about}
	if c.inStmt != 0 {
		around = append(around, c.span(c.inStmt))
	}
	around = append(around, source.Span{Start: 0, End: len(c.tree.File.Text)})
	for _, within := range around {
		found, texts := "", 0
		for _, node := range c.cutTexts[short] {
			at, text := c.span(node), c.spelled[node]
			if text == "" {
				text = c.tree.Text(node)
			}
			if at.Start >= within.Start && at.End <= within.End && text != found {
				found, texts = text, texts+1
			}
		}
		if texts == 1 && len(found) <= 120 && !strings.Contains(found, "\n") {
			return found
		}
		if texts > 0 {
			break
		}
	}
	return short
}

// shortened returns what a message shows of a text of the program: its first line, and no
// more of it than a message has room for.
func shortened(text string) string {
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			return text[:i] + " ..."
		}
	}
	if len(text) > 40 {
		return text[:37] + "..."
	}
	return text
}

// typeName writes a type for a message.
func (c *checker) typeName(t types.Type) string {
	return c.info.Types.String(t)
}

// ---- The predeclared names

func (c *checker) declareUniverse() {
	basic := []struct {
		name string
		typ  types.Type
	}{
		{"bool", types.Bool}, {"byte", types.Uint8}, {"rune", types.Int32}, {"string", types.String},
		{"int", types.Int}, {"int8", types.Int8}, {"int16", types.Int16}, {"int32", types.Int32}, {"int64", types.Int64},
		{"uint", types.Uint}, {"uint8", types.Uint8}, {"uint16", types.Uint16}, {"uint32", types.Uint32},
		{"uint64", types.Uint64}, {"uintptr", types.Uintptr}, {"float32", types.Float32}, {"float64", types.Float64},
		{"nocopy", types.NoCopy},
	}
	for _, b := range basic {
		c.declare(c.add(Object{Kind: ObjType, Name: b.name, Type: b.typ, state: resolved, Func: -1}))
	}
	c.declare(c.add(Object{Kind: ObjConst, Name: "true", Type: types.UntypedBool, Value: constant.MakeBool(true), state: resolved, Func: -1}))
	c.declare(c.add(Object{Kind: ObjConst, Name: "false", Type: types.UntypedBool, Value: constant.MakeBool(false), state: resolved, Func: -1}))
	c.declare(c.add(Object{Kind: ObjAbsent, Name: "none", state: resolved, Func: -1}))
	// `any` is another name for the interface that asks for nothing, and `error` a type
	// of its own: `interface { Error() string }`.
	T := &c.info.Types
	c.info.Any = T.Interface([]types.IMethod{}, []types.Type{})
	c.declare(c.add(Object{Kind: ObjType, Name: "any", Type: c.info.Any, state: resolved, Func: -1}))
	// The predeclared constraints: sets of types, for a type parameter to stand for.
	for _, p := range []struct {
		name string
		flag uint8
	}{{"comparable", types.ConsComparable}, {"copyable", types.ConsCopyable}, {"cloneable", types.ConsCloneable}, {"returnable", types.ConsReturnable}, {"unshared", types.ConsUnshared}} {
		c.declare(c.add(Object{Kind: ObjType, Name: p.name, Type: T.Constraint([]types.IMethod{}, []types.Term{}, p.flag|types.ConsOnly), state: resolved, Func: -1}))
	}
	c.info.Error = T.NewNamed("error", 0)
	c.declare(c.add(Object{Kind: ObjType, Name: "error", Type: c.info.Error, state: resolved, Func: -1}))
	for b := BuiltinAppend; b <= BuiltinTake; b++ {
		c.declare(c.add(Object{Kind: ObjBuiltin, Name: builtinNames[b], Builtin: b, state: resolved, Func: -1}))
	}
}

// declareError says what `error` is: an interface that asks for `Error() string`. It
// runs when the functions of the file are counted and before any type is looked into,
// so that the method takes its place after them.
func (c *checker) declareError() {
	T := &c.info.Types
	fi := int32(len(c.info.Funcs))
	text := c.add(Object{Kind: ObjVar, Type: types.String, Func: fi, Result: true, state: resolved})
	sig := T.Func([]types.Type{}, []types.Mode{}, []bool{}, false, T.Tuple([]types.Type{types.String}))
	method := c.add(Object{Kind: ObjFunc, Name: "error.Error", Type: sig, Func: fi, state: resolved})
	c.info.Funcs = append(c.info.Funcs, Func{Object: method, Name: "Error", Params: []int32{}, Results: []int32{text}, Sig: sig, Abstract: true})
	T.SetUnderlying(c.info.Error, T.Interface([]types.IMethod{{Name: "Error", Sig: sig, Func: fi}}, []types.Type{}))
}

// later recognizes the names the language declares by itself but that this version of
// the compiler does not implement. A program that uses one is not misspelling anything.
func later(name string) (string, bool) {
	switch name {
	case "complex", "imag", "real":
		return "builtin function", true
	case "complex64", "complex128":
		return "predeclared type", true
	}
	return "", false
}

// goalIsMain says whether the package that is built is a package main.
func (c *checker) goalIsMain() bool {
	clause := c.clause(c.goal)
	return clause != 0 && c.tree.Name(clause) == "main"
}

// program checks that the package that is built is a program: package main.
func (c *checker) program() {
	clause := c.clause(c.goal)
	if clause == 0 {
		return
	}
	name := c.tree.Name(clause)
	if name != "main" {
		pkg := c.tree.Node(clause)
		c.report(diag.Diagnostic{
			Code:    diag.NotMainPackage,
			Message: "package `" + name + "` is not a program",
			Primary: diag.Label{Span: pkg.Span, Text: "a program is `package main`"},
			Notes:   []string{"cb builds and runs programs; a program is a package named `main` with a function `main`, where execution starts"},
			Fixes:   []diag.Fix{{Span: pkg.Span, Replacement: "main", Text: "name the package"}},
		})
	}
}

// ---- Names

// undefined reports a name that nothing declares.
func (c *checker) undefined(ident int32) {
	c.undefinedAs(ident, false)
}

// undefinedType is undefined for a name that stands where a type is written: only a
// type is offered in its place, and only a type is said to be missing.
func (c *checker) undefinedType(ident int32) {
	c.undefinedAs(ident, true)
}

// undefinedAs is undefined, and undefinedType when typed is set.
func (c *checker) undefinedAs(ident int32, typed bool) {
	name := c.tree.Name(ident)
	span := c.span(ident)
	if c.isLeftOut(name) {
		return
	}
	if name == "init" {
		c.report(diag.Diagnostic{
			Code:    diag.Undefined,
			Message: "`init` cannot be called or named",
			Primary: diag.Label{Span: span, Text: "`init` is not a name a program can use"},
			Notes:   []string{"the functions named `init` run by themselves, in the order they are written, before `main` starts"},
			Help:    []string{"put the code in a function with another name, and call that from `init` and from here"},
		})
		return
	}
	if name == c.selfName && name != "" {
		c.report(diag.Diagnostic{
			Code:    diag.Undefined,
			Message: "a function literal cannot call itself through `" + name + "`, the variable it is assigned to",
			Primary: diag.Label{Span: span, Text: "`" + name + "` has no value until the literal is complete"},
			Notes:   []string{"a variable is declared after its value is computed, so the literal cannot see it; and a function value that held itself could never be freed"},
			Help:    []string{"declare a function with a name at the top level of the file: a named function can call itself"},
		})
		return
	}
	if kind, known := later(name); known {
		c.report(diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "the " + kind + " `" + name + "` is not supported yet",
			Primary: diag.Label{Span: span, Text: "not supported by this version of cb"},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		})
		return
	}
	d := diag.Diagnostic{
		Code:    diag.Undefined,
		Message: "undefined name `" + name + "`",
		Primary: diag.Label{Span: span, Text: "nothing with this name is declared"},
	}
	for _, g := range c.gone {
		if c.tree.Name(g) != name {
			continue
		}
		d.Primary.Text = "`" + name + "` does not exist in this block"
		d.Related = []diag.Label{{Span: c.span(g), Text: "`" + name + "` names the value in the first block only"}}
		d.Notes = []string{"the `else` block of `if " + name + " := x` runs when there is no value, so there is nothing for `" + name + "` to name"}
		c.report(d)
		return
	}
	if at, known := c.markNoName[c.fn]; known && name == c.funcMark(at) {
		// `func f(mutating func())`: the word is the mark of the type there.
		says := "may change what it captured"
		if name == "once" {
			says = "is called at most once"
		}
		d.Related = []diag.Label{{Span: c.span(at), Text: "`" + name + "` belongs to the type here, and the parameter has no name"}}
		d.Notes = []string{"in front of `func` in a type, `" + name + "` says that the function " + says + ": `(" + name + " func())` is one parameter without a name, of the type `" + name + " func()`"}
		d.Help = []string{"give the parameter a name, as in `f " + c.text(at) + "`, and call it by that name"}
		c.report(d)
		return
	}
	if at := c.markOfResult(name); at != 0 {
		d.Related = []diag.Label{{Span: c.span(at), Text: "`" + name + "` belongs to the type here, and the result has no name"}}
		says := pick(name == "once", "is called at most once", "may change what it captured")
		d.Notes = []string{"in front of `func` in a type, `" + name + "` says that the function " + says + ": `(" + c.text(at) + ")` is one result without a name"}
		d.Help = []string{"give the result a name, as in `(f " + c.text(at) + ")`, and assign to that name"}
		c.report(d)
		return
	}
	if name == "err" {
		d.Notes = []string{"`err` names the error in the block of an `or`, and in the `else` block of `if v := x`, when the value that is handled is a result, written `T ! E`; an optional that is absent carries no error"}
		c.report(d)
		return
	}
	switch {
	case name == "nil":
		d.Primary.Text = "comeback has no `nil`"
		d.Notes = []string{"in comeback a value that may be absent has an optional type, written `T?`, and the compiler checks every use of it"}
		d.Help = []string{"the absent value of an optional type is written `none`"}
	case name == "iota":
		d.Message = "`iota` is used outside a constant declaration"
		d.Primary.Text = "`iota` has a value only inside `const`"
		d.Notes = []string{"`iota` is the number of the line within a `const` group, starting at 0"}
	case name == "fmt":
		d.Help = []string{"comeback has no package `fmt`; to print a line, call the builtin `println`, as in `println(\"Hello\")`"}
	default:
		if c.byDot(name) {
			return // the dot import that would have declared it was reported
		}
		if c.qualifier(span) && c.unknownPackage(&d, name) {
			c.report(d)
			return
		}
		if typed && c.renamedByReceiver(&d, name, span) {
			c.report(d)
			return
		}
		if typed && c.qualifier(span) {
			// `constraints.Ordered`: the name of a package that no file imports.
			d.Primary.Text = "no package with this name is imported"
			d.Help = []string{"check the spelling, or import the package that declares what follows the dot"}
			if name == "constraints" || name == "cmp" {
				d.Notes = []string{"comeback has no package `" + name + "`. The constraints `any`, `comparable`, `copyable`, `cloneable`, `returnable` and `unshared` are predeclared, and any other is an interface that lists the types it admits"}
				d.Help = []string{"declare the constraint in this package, as in `type Ordered interface { ~int | ~float64 | ~string }`, and name it without a package"}
			}
			c.report(d)
			return
		}
		similar, kind, found := c.similar(name, typed)
		if found && c.info.Objects[c.lookup(similar)].Kind == ObjBuiltin && !c.called(span) {
			found = false // a builtin can only be called, and this name is not
		}
		if found {
			d.Fixes = []diag.Fix{{Span: span, Replacement: similar, Text: "a " + kind + " with a similar name exists", Choice: true}}
			// The variable that was most likely meant is not also reported as unused:
			// one mistake, one message.
			if obj := c.lookup(similar); obj != 0 && c.info.Objects[obj].Kind == ObjVar {
				c.info.Objects[obj].Used = true
			}
		} else {
			d.Help = []string{"check the spelling, or declare a variable with this name before this line"}
			if text := c.tree.File.Text; int(span.End) < len(text) && text[span.End] == '(' {
				d.Help = []string{"check the spelling, or declare a function with this name"}
			}
			if typed {
				d.Primary.Text = "no type with this name is declared"
				d.Help = []string{"check the spelling, or declare a type with this name"}
				if name == "once" {
					d.Notes = []string{"`once` is a word of the language only in front of `func`: `f once func()` is a parameter that the function calls at most once"}
					d.Help = append(d.Help, "or, for a parameter, write the whole type of the function after the word, as in `f once func(n int) string`")
				}
				if len(name) <= 2 && name[0] >= 'A' && name[0] <= 'Z' {
					// The name of a type parameter, most likely, where none is declared.
					d.Notes = []string{"a type parameter is a name of the function or the type that declares it, in brackets after its name, as in `func first[" + name + " any](xs []" + name + ") " + name + "`: outside that declaration the name does not exist"}
					d.Help = []string{"write the type that is meant, such as `int`, or declare `" + name + "` as a type parameter of the function or type this stands in"}
				}
			}
		}
	}
	c.report(d)
	if ident == c.forNode && name == "nil" && !typed {
		c.nilStored(ident, c.forType, c.forWhat, 0)
	}
}

// renamedByReceiver completes the report of a name that no type has, where the name is
// the one that the declaration of a type gives a type parameter, and the receiver of
// the method being declared gives that type parameter another name. It reports
// whether it did.
func (c *checker) renamedByReceiver(d *diag.Diagnostic, name string, span source.Span) bool {
	T := &c.info.Types
	for s := c.current; s >= 0; s = c.scopes[s].parent {
		for _, candidate := range sortedNames(c.scopes[s].names) {
			o := c.info.Objects[c.scopes[s].names[candidate]]
			if o.Kind != ObjType || candidate == name || o.Ident == 0 || !T.IsParam(o.Type) || T.Name(o.Type) != name {
				continue
			}
			d.Primary.Text = "the type parameter `" + name + "` is named `" + candidate + "` in this method"
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "the receiver names it `" + candidate + "` here"}}
			d.Notes = []string{"the list after the type of a receiver gives the type parameters of the type their names for the method: the names that the declaration of the type uses do not reach into its methods"}
			d.Fixes = []diag.Fix{{Span: span, Replacement: candidate, Text: "use the name that the receiver gives"}}
			return true
		}
	}
	return false
}

// similar returns the visible name closest to a misspelled one, if one is close enough
// to be what the programmer most likely meant.
func (c *checker) similar(name string, typed bool) (string, string, bool) {
	best, bestKind, bestDistance, found := "", "", 0, false
	seen := map[string]bool{}
	limit := min(len(name)/3+1, 3)
	for s := c.current; s >= 0; s = c.scopes[s].parent {
		// The names of a scope are compared in sorted order, so that the same program
		// always gets the same suggestion.
		for _, candidate := range sortedNames(c.scopes[s].names) {
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			if kind := c.info.Objects[c.scopes[s].names[candidate]].Kind; typed && kind != ObjType && kind != ObjGeneric && kind != ObjPackage {
				continue // no type, where only a type can stand
			}
			if len(name) <= 2 && !strings.EqualFold(name, candidate) {
				continue // too short to guess from
			}
			if c.info.Objects[c.scopes[s].names[candidate]].Kind == ObjAbsent && !strings.EqualFold(name, candidate) {
				// A stored value is rarely meant to be `none`; only another spelling of
				// the word itself, such as `None`, is taken for it.
				continue
			}
			d := distance(name, candidate)
			if d <= limit && (2*d <= max(len(name), len(candidate)) || strings.EqualFold(name, candidate)) && (!found || d < bestDistance) {
				best, bestKind, bestDistance, found = candidate, c.what(c.scopes[s].names[candidate]), d, true
			}
		}
	}
	return best, bestKind, found
}

// called reports whether the name at a span is followed by the arguments of a call.
func (c *checker) called(span source.Span) bool {
	text := c.tree.File.Text
	at := int(span.End)
	for at < len(text) && text[at] == ' ' {
		at++
	}
	return at < len(text) && text[at] == '('
}

// getsValue reports whether the name at a span is followed by what gives it a value: `=`, an
// operator with `=`, `++`, `--`, or the `:` of a key.
func (c *checker) getsValue(span source.Span) bool {
	rest := strings.TrimLeft(c.tree.File.Text[span.End:], " ")
	for _, op := range []string{"++", "--", ":", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=", "&^="} {
		if strings.HasPrefix(rest, op) {
			return true
		}
	}
	return strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==")
}

// closest returns the candidate closest to a misspelled name, if one is close enough.
func closest(name string, candidates []string) (string, bool) {
	best, bestDistance, found := "", 0, false
	limit := min(len(name)/3+1, 3)
	for _, candidate := range candidates {
		if len(name) <= 2 && !strings.EqualFold(name, candidate) {
			continue // too short to guess from
		}
		d := distance(name, candidate)
		if d <= limit && (2*d <= max(len(name), len(candidate)) || strings.EqualFold(name, candidate)) && (!found || d < bestDistance) {
			best, bestDistance, found = candidate, d, true
		}
	}
	return best, found
}

func sortedNames(names map[string]int32) []string {
	list := []string{}
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

// distance returns the number of single character edits (insert, delete, replace, or
// swap of two neighbours) that turn a into b.
func distance(a string, b string) int {
	x, y := []rune(a), []rune(b)
	before := make([]int, len(y)+1)
	previous := make([]int, len(y)+1)
	current := make([]int, len(y)+1)
	for j := 0; j <= len(y); j++ {
		previous[j] = j
	}
	for i := 1; i <= len(x); i++ {
		current[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			best := previous[j-1] + cost
			if previous[j]+1 < best {
				best = previous[j] + 1
			}
			if current[j-1]+1 < best {
				best = current[j-1] + 1
			}
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] && before[j-2]+1 < best {
				best = before[j-2] + 1
			}
			current[j] = best
		}
		for j := 0; j <= len(y); j++ {
			before[j] = previous[j]
			previous[j] = current[j]
		}
	}
	return previous[len(y)]
}

// use records that the declaration being checked refers to a package level variable or
// function, for the order of initialization.
func (c *checker) use(obj int32) {
	if o := c.info.Objects[obj]; o.Kind == ObjFunc {
		c.needs(o.Func)
	}
	if c.depends == 0 {
		return
	}
	for _, have := range c.uses[c.depends] {
		if have == obj {
			return
		}
	}
	list := c.uses[c.depends]
	list = append(list, obj)
	c.uses[c.depends] = list
}

// declared returns the function a call goes to, when the file declares it: a function,
// a method, or a method that an interface asks for.
func (c *checker) declared(call Call) (Func, bool) {
	switch call.Kind {
	case CallFunc, CallMethod, CallInterface:
		return c.info.Funcs[call.Func], true
	}
	return Func{}, false
}

// notYet reports something that is comeback but that this version does not compile.
func (c *checker) notYet(span source.Span, what string, help []string) {
	c.report(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: what + " are not supported yet",
		Primary: diag.Label{Span: span, Text: "not supported by this version of cb"},
		Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		Help:    help,
	})
}
