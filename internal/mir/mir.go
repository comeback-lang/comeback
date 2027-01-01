// Package mir is the middle representation of a program: every function as a control
// flow graph of basic blocks whose statements read and write places.
//
// A place is a variable, or a part of one reached through fields and indices. MIR is
// what the lowering pass produces from the checked tree and what the emitter turns
// into LLVM IR; from milestone 5 it is also what the ownership and borrow checks read.
// Every statement and terminator keeps the span of the source it came from.
package mir

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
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
	// Library is set for a package that is not a program, which cb check checks and
	// nothing builds: it need not have a function main.
	Library bool
	// Packages and Files say where the functions and the package variables come
	// from, and what the message of a panic calls a file. A program built by hand
	// may leave them empty.
	Packages []Package
	Files    []File
	// Libraries has the libraries of C that the program names, in the order in which a linker
	// wants them: those of a package before those of the packages that it imports.
	Libraries []Library
	// CFiles has the C files that are compiled with the packages of the program, and Root the directory
	// whose files they may read, beside those of the system.
	CFiles []CFile
	Root   string
	// CLeft has the files beside them that are not compiled, each with the reason.
	CLeft []CFile
	// Hides says where the program hides a predeclared function, for the helps of the
	// ownership checker. No pass reads anything else from it.
	Hides []diag.Hidden
}

// Package is one package of the program.
type Package struct {
	Prefix string   // what its symbols start with, before the dot
	Name   string   // the name in its package clause
	Held   bool     // cb holds it: the package `runtime`, which is compiled with every program, or another that comes with cb
	Header string   // the header of C that it is made of, as the program writes it: `sqlite3.h`
	Beside int32    // of a header that lies in the folder of another package, 1 and the number of that one
	Inline []string // the functions of a header that have a body there which no file has for others
	Whole  []string // those that it has with their bodies for every file that includes it
	// FromC is what a C file of cb begins with that calls a function of the header, Spelled says how C writes the structs
	// of the header, and Through how it names the functions that only C can call, by their symbols (see ThroughC).
	FromC   CFile
	Spelled []Spelled
	Through []Spelled
}

// Spelled says how C writes something that a header declares.
type Spelled struct {
	Name string
	C    string
	Of   string // the name of a function in the program, where Name is its symbol
}

// Owner returns the package whose C files hold the functions that a package declares: the one in whose folder
// the header lies that it is made of, or else the package itself.
func (p Program) Owner(pkg int32) int32 {
	if beside := p.Packages[pkg].Beside; beside > 0 {
		return beside - 1
	}
	return pkg
}

// CFile is a C file in the directory of a package.
type CFile struct {
	Pkg   int32  // the package, an index into the packages of the program
	Name  string // its name in the directory
	Shown string // its path, as messages show it
	Path  string // its path from the root of the file system
	Text  string // of one that cb wrote for a header, whose path the other one is then
	Why   string // why it is not compiled, for one that is not
	For   int32  // the function, plus one, for which cb wrote the first function in it, or 0
	Joins bool   // it includes several headers, for a function that takes structs of them
	Reads bool   // what its headers define is only looked at, since each of them has a file of its own for that
}

// Library is a library of C that a package names with the directive `//cb:link`.
type Library struct {
	Name string      // as the linker is given it, `sqlite3` for `libsqlite3.so`
	Pkg  int32       // the package that names it
	Span source.Span // the name in the directive
}

// Known says, for each function, whether it is the same in every program: a declaration or a function
// literal of a package that cb holds wrote it, and it is no instance that the program asks for of a
// function with type parameters. An instance for stand in types is that function as it is written, and
// the same everywhere. The tests of cb follow these functions once, on every target, and a build leaves
// them out. A function that the compiler made is never known: it may stand in such a package for what an
// instance does.
func (p Program) Known() []bool {
	out := make([]bool, len(p.Funcs))
	for i, f := range p.Funcs {
		out[i] = f.Inst == "" && !f.Made && f.Pkg >= 0 && int(f.Pkg) < len(p.Packages) && p.Packages[f.Pkg].Held
	}
	return out
}

// left reports whether a pass leaves the function at a position out.
func left(skip []bool, at int) bool { return at < len(skip) && skip[at] }

// File is one source file of the program.
type File struct {
	Pkg     int32    // its package
	Imports []Import // the packages it imports, under the names it knows them by
	// Name is what the message of a panic calls the file: its path below the root of
	// its module, or its name in its directory. Empty, the emitter uses the last
	// element of the path the file was read from.
	Name string
}

// Import is one import of a file.
type Import struct {
	Name string
	Pkg  int32
}

// Prefix returns what the symbols of a package with an import path start with. A dot
// in the last element of the path is written `%2e`, so that the first dot after the
// last slash of a symbol always ends the package: `example.com/app/shapes%2ev2.New`
// is the function `New` of the package `shapes.v2`, and never the method `New` of a
// type `v2` in the package `shapes`. The name `main` is kept for the package that is
// built.
func Prefix(path string) string {
	path = strings.ReplaceAll(path, "%", "%25")
	last := strings.LastIndexByte(path, '/') + 1
	path = path[:last] + strings.ReplaceAll(path[last:], ".", "%2e")
	if path == "main" {
		return "%6dain"
	}
	return path
}

// split returns the package of a symbol and what follows its prefix.
func (p Program) split(symbol string) (int32, string) {
	for i, pkg := range p.Packages {
		if strings.HasPrefix(symbol, pkg.Prefix+".") {
			return int32(i), symbol[len(pkg.Prefix)+1:]
		}
	}
	if dot := strings.IndexByte(symbol, '.'); dot >= 0 {
		return -1, symbol[dot+1:]
	}
	return -1, symbol
}

// Shown returns a symbol as the code of a function writes it: the name alone for what
// the package of the function declares, and with the name the file of the function
// knows the package by for anything else, as in `shapes.Area`.
func (p Program) Shown(symbol string, from Func) string {
	pkg, short := p.split(symbol)
	if pkg < 0 || pkg == from.Pkg {
		return short
	}
	if from.File >= 0 && int(from.File) < len(p.Files) {
		for _, im := range p.Files[from.File].Imports {
			if im.Pkg == pkg {
				return im.Name + "." + short
			}
		}
	}
	return p.Packages[pkg].Name + "." + short
}

// Global is a package variable.
type Global struct {
	Pkg  int32  // its package, an index into the packages of the program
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
// its type: it stands for a value that lives elsewhere (an `inout` parameter, a local
// borrow, an entry of a map), and reading or writing it reaches that value.
//
// A local with Dependent set does not own what it holds, and is never freed: a Ref
// local, a window, and a parameter of a move type in the default mode, which holds the
// bits of a value that the caller still owns. Every other local is an owner.
//
// ReadOnly is set on a parameter that stands for a place the function only reads: what
// a function literal captures and does not write. It is passed with PassRef. It is set as well on
// two parameters that hold what they are lent: the receiver of a method on a function type in the default
// mode, and a parameter of an instance whose type the template writes with a type parameter.
// A function value that is lent to one of them is read, and never called.
//
// Pinned is set on a dependent local that a function literal uses by its address: a
// window or a function value that the literal captures. Its storage has an end like
// that of an owner, so that a function value which outlives it is found. It is set as well on the
// array that has the values a call is lent for a `...` parameter: see Gathers.
//
// Whole is set on a parameter of a slice type that is declared `inout var`: a Ref local
// that stands for a variable of the caller which owns its slice. The function may give
// it another slice or another length. A slice parameter that is lent for writing
// without it is a window: only its elements are written. The same mark is set on a parameter of an
// interface type or a function type that is declared `inout var`. And it is set on a slice, a map, a
// function value or an interface value that a function literal captured and gives another value: that
// it assigns as a whole, appends to, exchanges, takes the value out of or lends as the variable itself,
// also in a literal inside of it. What a literal captured and has no mark is only
// called, or has its elements or entries written. The parameter of a function that the compiler writes for a
// deferred call has the mark where the capture that it is handed to has it (MarkCaptures). The model of the
// proof (proof/) reads the mark, and takes it as given.
//
// Lent is set on a temporary that borrows, while the later arguments of a call are
// computed, the place that an earlier argument lends. It is a borrow like any other;
// only the messages of the ownership checker use the mark. Part is set with it when
// what is borrowed is what a part that the argument lends for writing is reached
// through: the slice it is an element of, or the pointer that owns it. Receiver is set
// with it when what is held is what the receiver of a method call is lent, and not an
// argument. Both are set for a borrow that leads to the function value which is called.
//
// Holder is set on a holder: the optional that a function hands its deferred literals in
// the place of a result whose type has no zero value, since the result may hold nothing
// when a panic passes. It is set on the local of the function that declares the result,
// which is filled where the function leaves, and on the parameter of each such literal.
// The name is that of the result.
//
// Given is set on a temporary that holds a value on its way into the call of a method
// which an interface lists as `sink`: the name of the method. The value was moved
// there to be consumed. Only the messages of the ownership checker use it.
//
// Borrow is set on a parameter that stands for what a function literal captured, where
// the function value owns its environment and still only borrows that place: the
// parameter that the `from` clause of the function around the literal names. It is
// BorrowRead where the place is lent for reading, and BorrowWrite where it is lent for
// writing. The environment then holds the place as the function around the literal
// has it, and never frees it (see the emitter).
//
// It is BorrowWrite on a dependent parameter of the function behind a `defer` statement in the body of a loop over a
// function, which stands for a window that the call is lent for writing. The call runs when the body has returned, so
// it has the bits of the window (PassLend), and not where the body had them.
//
// It is set too, as BorrowWrite, on the temporary that stands for a place which a call was lent
// for writing, where the function value that the call returned borrows from the place: the
// value may have the address of what is there, also where its type promises that it only reads
// (see KeepsBits).
//
// Once is set on a temporary that stands for the one call of a parameter in the default
// mode whose type is a `once func`, or of such a parameter that a literal captured: the
// local of the parameter, plus one. The function that is lent the function value does not
// own it, so it could not move it. It owns this temporary, which has a move type of no size,
// and gives it away where it calls the parameter, or gives it to another function that
// calls it at most once. The rules on moves find a second use so.
//
// Slot is set on a temporary that a function literal is handed a place in, which it gives
// away: the place leaves its owner where the literal is written. The messages of the ownership
// checker use it. With Holder it is the holder of a place that a deferred literal takes over,
// which the place moves into where the function is left; drop elaboration frees what is left
// there in the turn of the place. It is set too on what the body of a loop over a function captured
// of such a temporary: every turn takes the place out, and puts it back where it is still there.
//
// Out is set on a variable that has no name, in which the body of a loop over a function hands a result to
// the function around the loop: a `return` there gives it, and the function returns it after the loop. It is
// set on the variable, an optional that holds nothing until then, and on what each body captured of it. What
// several of them borrow for writing shares nothing where a body says that it returns, as with the results
// of a call, and the function around the loop goes by that.
//
// Gives is set on the parameter of the function behind a `defer` statement that is handed such a holder: what
// the call that it makes is given of the place, in the order of the arguments. Only the ownership checker reads it.
//
// Turn is set on a variable of a move type that a loop with three clauses declares: the block, plus
// one, that a turn of the loop goes on to when its body has run. From there on the name stands for
// the variable of the next turn, which begins with what this turn left. Only the ownership checker
// uses it, for what a function literal took over in the turn before.
//
// Drain is set on the temporary in which a loop owns what it ranges over: a slice, an array or a map
// whose elements it gives away, the first one that is left on each turn. It is given its value once, by a
// move, then only an RvPop with Flag takes something out of it, and what is left there when the loop ends is
// freed with it. How many elements have gone is known to the emitter, and nothing else names the local.
//
// Block is set on a variable whose part of the body, among Func.Scopes, does not show by where its name is declared.
// For the variable of a type switch, which each case has one of, it is the case, and for the error that the block of an
// `or` finds it is that block. A variable that a statement declares has what follows the statement: a debugger does not
// show it before it is there. Only the debug information asks for it.
//
// Carried is set on an owner that holds a function value which borrows: the result of
// a call of a function with From, a function value that owns its environment and
// borrows a place in it, the parameter that an adapter takes over, and the result of a
// function with From. Such a local is moved, dropped, and lent to its carrier, and
// nothing else (see Func.Carrier and the verifier's rules on what is carried).
type Local struct {
	Kind      LocalKind
	Name      string // as the program wrote it; empty for a temporary
	Type      types.Type
	Ref       bool
	Dependent bool
	ReadOnly  bool
	Pinned    bool
	Whole     bool
	Lent      bool
	Part      bool
	Receiver  bool
	Holder    HolderKind
	Given     string
	Borrow    uint8
	Carried   bool
	Once      int32
	Slot      bool
	Out       bool
	Gives     []Given
	Turn      int32
	Drain     bool
	Span      source.Span
	Block     source.Span
}

// Given is what a deferred call is given of a variable that it takes over when it runs: the steps that lead to it from
// the variable, and whether it is an argument of the call, and not the receiver of a method.
type Given struct {
	Steps    []Proj
	Argument bool
}

// What a capture of a function value that owns its environment borrows: see
// Local.Borrow.
const (
	BorrowNone  uint8 = iota
	BorrowRead        // the place is lent for reading
	BorrowWrite       // the place is lent for writing
)

// HolderKind says whether a local is a holder, and what a deferred literal knows of the
// one it is handed.
type HolderKind uint8

// The kinds of holder. The local of the function that declares the result is HolderOpen.
const (
	NotHolder HolderKind = iota
	// HolderOpen may hold nothing, whatever `recover` yields.
	HolderOpen
	// HolderReturned holds a value wherever the function returns. So it holds one where
	// `recover` yields none: either the function returns, or a deferred call that ran
	// before recovered the panic, and gave the result a value.
	HolderReturned
	// HolderFull holds a value whenever the deferred call runs.
	HolderFull
)

// Func is one function.
type Func struct {
	Pkg     int32 // its package and its file, as indices into those of the program
	File    int32
	Name    string // the symbol, as in `main.gcd` or `main.Point.Add`
	Span    source.Span
	Params  []int32 // locals, the receiver first
	Results []int32 // locals
	Locals  []Local
	Blocks  []Block // block 0 is the entry
	Flags   []Flag  // the drop flags, which drop elaboration adds
	// Inst is set for a function that is made of a function with type parameters, and
	// for a function literal in one: the instance as the program writes it, as in
	// `Map[int, string]`, and Asked is the list of type arguments that first asked
	// for it. A message about such a function says which one it is about.
	Inst  string
	Asked source.Span
	// Stood is set with Inst for an instance of a function whose body was followed
	// once on stand in types, for every type its parameters admit. What is found in
	// the instance and was not found there is a mistake of cb.
	Stood bool
	// Unread is set for a function of a package that cb holds whose body the checker left out, since nothing that it
	// read asks for it. Its one block goes on at itself. Reached drops it, and a program that keeps one cannot
	// be built as it is (see Unread).
	Unread bool
	// Forwards is set for a function that the compiler wrote to call a method of an interface type on its first
	// parameter, for the structs that embed the interface. A program from which Reached has taken what nothing
	// reaches has it only where something does.
	Forwards bool
	// Captures is how many of the first parameters are what a function literal
	// captured from the functions around it, or the receiver a method value holds:
	// each stands for a place. A call of the literal where it is written passes them
	// like any argument; a function value keeps them in its environment.
	Captures int32
	// Bound is set for the function behind a method value: its one capture is the
	// receiver, and it calls the method with what it is given.
	Bound bool
	// From has what the `from` clause of a function names, in the order of the parameters,
	// and is empty for a function without one. The place of each (types.Source.At) is the one
	// among Params, where what a literal captured and the receiver of a method stand too. What
	// the function returns borrows from the argument of that parameter where it is lent, and
	// from what the argument borrowed from where it is taken over. The type of a result says
	// which kind of value it is: one that holds a borrow (types.HoldsBorrow) is a place
	// that is lent to the caller, or a view. The one result of a function with From that
	// holds none is a function value (Local.Carried), and among several results it is a value
	// that borrows nothing.
	//
	// Self is set where the parameter is a view and the clause names the view itself, as
	// `from &p` does: what is returned may be a part of what the view holds. Without it that
	// is a part of what the view borrows, and stays when the view ends.
	//
	// Only is set where the results have clauses of their own, and has those that borrow from
	// the parameter, by their places among the results that the function is declared with.
	From []types.Source
	// Clause is set with From: the clause as it is written, or, for one that is not, the end
	// of the signature, where it would be. A message shows it, and nothing else reads it. Each
	// has it in place of Clause where the results have clauses of their own: one for each
	// result, which is empty for a result without one.
	Clause source.Span
	Each   []source.Span
	// Leads says, for the body of a loop over a function, which borrows and windows of the
	// function around the loop it gives another place to refer to, and which places those may
	// be. Such a borrow is handed to the body in a slot (see Lead). Through has those slots, by
	// their numbers among what the body captured, that lead to a place which the body writes: not
	// a place that it leads the borrow to itself, but the one that is there when a turn begins.
	Leads   []Lead
	Through []int32
	// Later is the local, from 1, that stands for the list in which deferred calls wait, where the
	// body of a loop over a function puts some off: in the function around the loop a variable of
	// type `int` that holds nothing a program can see, and in each body on the way what was
	// captured of it. An RvDefer in such a body puts its call into that list (see RvDefer).
	//
	// Lends says what those calls are lent of the function around the loop, beside the places that
	// they are given to reach where they are: the slice of a window, the holder of an element, what a
	// view borrows. The Slot of each is the local of the body that holds the call.
	//
	// Undone has the borrows and the views of the function around the loop, by their numbers among what the body
	// captured, that the body leads to something which one of those calls changes when it runs. The body has
	// compared the two for every other one, and for what it returns: the function around the loop knows only
	// which whole places both may lie in, and compares what is in Undone alone.
	Later  int32
	Lends  []Lead
	Undone []int32
	// Carrier is set for the function behind a carrier: a function value that borrows
	// an owner with Carried set, its first capture, and what that owner borrows from,
	// its other captures. It calls the owner with what it is given. Every call and
	// every lending of the owner goes through its carrier, so that what the owner
	// borrows from stays lent for as long as the owner is used.
	Carrier bool
	// Unsafe is set for a function declared `unsafe func`: a call of it stands in an
	// `unsafe` block, nothing makes a function value of it, and neither the compiler
	// nor the runtime calls it by itself.
	Unsafe bool
	// NoPreempt is set for a function declared below the directive `//cb:nopreempt`:
	// its body holds no preemption point. Nothing reads the mark before the runtime of
	// goroutines puts such points in; it is recorded, and the text form shows it. It
	// stands on a function that a declaration wrote, with a body: never on a function
	// literal, the function behind a method value, or a function of C.
	NoPreempt bool
	// Extern is the symbol of a function of C, for a function declared `extern func`:
	// the function is then the call of that symbol and nothing else, with one
	// statement, an RvExtern. The rules of Unsafe hold for it as well. Empty for
	// every other function. A name with a dot in it, which no function of C has, is a
	// routine of the runtime's IR: the package `runtime` declares one below the
	// directive `//cb:support`. ThroughPointer is no symbol: such a function calls the
	// function of C whose address is its first parameter, with the others.
	Extern string
	// Blocking is set, with Extern, for a function declared `extern blocking func`. While C has the call,
	// another thread runs the other goroutines.
	Blocking bool
	// Called is set for a function declared `extern func` with a body, which C calls: its parameters and
	// its result are values that C has. The program calls it like any other function, and an RvCode of it
	// is the address that C calls it by. A panic never leaves it on the way to C, see Panics. Symbol is the
	// name that it has for C, and is empty where only its address is given to C.
	Called bool
	Symbol string
	// NoReturn is set, with Called, for a function that C declares as one that never returns, `_Noreturn`: C has
	// nothing behind a call of it. Where it returns, the program ends with a report. A header of the program says so, or
	// a C file, which is read when the program is linked.
	NoReturn bool
	// Given is set, with NoReturn, in the second form of a function that NeverBack makes: where the program gives it for
	// a pointer that C has for one to a function that never returns. A report names the places.
	Given []source.Span
	// Dots is set for a function of C that takes any number of arguments, `...`: the place in Params, counted from
	// one, of the first one behind those that C declares. A call passes such a parameter as C does there, a small
	// integer as an `int` and a `float` as a `double`.
	Dots int32
	// Unwinds is set for a function of C that does not return and unwinds the stack: a
	// panic comes out of a call of it. NoPanic is set for a function that promises that
	// none comes out of it, which the emitter holds it to (see Promised). Only the
	// package `runtime` declares the one or the other, below the directives
	// `//cb:unwinds` and `//cb:nopanic`.
	Unwinds bool
	NoPanic bool
	// Noted is set for a function of a package that comes with cb which starts goroutines for the
	// one that calls it, as `sync.WaitGroup.Go` does, or waits, as `sync.Mutex.Lock` does. Reports
	// name the call of it as the place, and not what the function does. Nothing else uses it.
	Noted bool
	// Made is set for a function that the compiler made: what runs for a `defer`
	// statement, a method value, a function under another type. The program has no name
	// for it, and the trace of a panic does not show it.
	Made bool
	// Loop is set for the function that the body of a `range` loop over a function
	// is: the function that is ranged over calls it for every turn. A message about
	// what it captured speaks of the body of the loop, not of a function literal.
	Loop bool
	// Emptied is set for such a function where the body has statements that control never comes to:
	// they are not in its blocks. What they would do to a place that the body captured is asked by
	// the hints alone, which take it that they write it (see the package needs).
	Emptied bool
	// Started is set for a function literal that a goroutine runs, and for the function that
	// the compiler writes for any other call of a `go` statement. The messages of the ownership
	// checker use it.
	Started bool
	// Shipped is set for a function literal that a goroutine is given in another way: as an
	// argument, or through a variable. Only messages use it.
	Shipped bool
	// Once is set for a function literal that is given for a parameter whose type is a
	// `once func`: it runs at most once. Only messages use it.
	Once bool
	// Handed has the locals in which the body of a loop over a function hands the
	// values of a `return` to this function, which returns them, and the locals this
	// function takes them over in where a panic leaves the loop (see the verifier's
	// rules on the blocks a panic comes through).
	Handed []int32
	// Recovers is set for a function that calls `recover`, and for the function behind a
	// `defer` statement that names one. Its last parameter is then one that the program
	// does not see: the address of the place where the function that stops the panic
	// keeps it, or null when there is none to recover. Only the deferred calls of a
	// function with Stops are given an address. Every other call passes null.
	//
	// Stops is set for a function that can stop a panic: one of its `defer` statements
	// names a function that Recovers. In the blocks that a panic comes through, its
	// RvRunDefers has a destination of type `bool`: whether one of the calls recovered
	// the panic, so that the function returns.
	Recovers bool
	Stops    bool
	// UnsafeBlocks holds the spans of the `unsafe` blocks of the declaration the
	// function was made from, the blocks of the function literals in it included: a
	// function literal, a deferred call and a method value are functions of their own,
	// and each carries the blocks of the declaration it was written in.
	UnsafeBlocks []source.Span
	// Scopes holds the parts of the body in which names can be declared, by where they begin and end: each
	// pair of braces, each `if`, `for`, `switch` and `select` with what stands in front of its braces, each of
	// their cases, and what follows a statement that declares variables up to the end of its block. One that holds
	// another comes before it. The debug information tells by them which variables there are at a place, and nothing
	// else reads them.
	Scopes []source.Span
	// Kept is where the program stores, returns or gives away a function literal that
	// it first held in a variable, which is what makes the literal own what it
	// captured. It is empty for a literal that is kept where it is written, and for
	// every other function. Only messages use it.
	Kept source.Span
	// Gave is what a function literal gives away of what it captured, where the body first does
	// so: it may be called once for that reason. It is empty for every other function. Only
	// messages use it.
	Gave source.Span
	// Cold is set for a function that does nothing but lead to a panic: it never returns, and
	// it is run once at most, unless a panic is recovered. The emitter keeps it out of the
	// functions that call it. Part is set with it for one that was made of a part of another
	// function: the name of that one, which a trace shows for it. Small is set for a function
	// that does little when nothing goes wrong: the emitter has clang put its body in the
	// place of its calls sooner. Only the pass that runs after the last verifier sets the three
	// (see the package cold), and nothing but the emitter reads them.
	Cold  bool
	Part  string
	Small bool
}

// Flag is a drop flag: a local of type `bool` that says, while the function runs,
// whether a place holds a value. Drop elaboration makes one for a place that holds a
// value on some of the ways to where its owner dies and none on others, sets it
// wherever the place is given a value or loses it, and frees the place only when it is
// set. The flag is written with constants and read by branches, and by nothing else.
type Flag struct {
	Local int32
	Place Place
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
	ProjDeref                    // what a pointer owns: the value on the heap
	ProjLent                     // what a borrow leads to: a place that something else owns
	ProjShared                   // what a shared value leads to: the value on the heap that its owners share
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
//
// A ProjLent goes from a value of a borrow type (types.KindBorrow) to the place that is
// borrowed. That place stays where it is when the borrow gets another value, and when what
// holds the borrow ends. The step is the last one of the base of a StmtBorrow and stands
// nowhere else: whatever uses the place uses the local that the statement binds to it.
// The base of a StmtHeld may end in one as well: from a view it goes to everything that the
// fields of the view borrow, which is no one place, and has the type of the view.
//
// A ProjShared goes from a shared value to what it shares with every copy of it. A place behind
// such a step is read, and lent to be read: it is never written, lent for writing or moved out
// of, and what is there is freed by the last owner alone (see shares.go).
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

// The kinds of operand.
//
// OperandCopy reads what a place holds and leaves it there. For a value of a copy type
// that makes a second value. A value of a move type is read that way only where nothing
// keeps it: to look at it (its length, a comparison), to lend it to a call, or to put
// it in a dependent local. Where a value of a move type is stored, returned or given
// away, the operand is an OperandMove: the place holds no value afterwards.
const (
	OperandNone  OperandKind = iota
	OperandConst             // a constant: Value
	OperandCopy              // what a place holds, which stays there
	OperandZero              // the zero value of Type
	OperandMove              // what a place holds, taken out of it
)

// Operand is a value a statement uses.
type Operand struct {
	Kind  OperandKind
	Type  types.Type
	Value constant.Value
	Place Place
	// Span is where the program wrote the place that is read, when lowering knows:
	// the ownership checker points at it. Empty for an operand the compiler made.
	Span source.Span
}

// ThroughPointer stands in the place of a symbol (see Func.Extern) in a function that calls the
// function of C whose address it is given. No function of C has such a name.
const ThroughPointer = "*"

// UsesBase reports whether an assignment reads, or writes through, its place Base.
func (s Stmt) UsesBase() bool {
	switch s.Rv {
	case RvWindow, RvMapEntry, RvMapEnd, RvMapNext, RvMapKey, RvMapValue, RvMapLookup, RvMapTake, RvPop, RvTag, RvReplace, RvAddr:
		return true
	}
	return false
}

// AtomicOp is the operation of an RvAtomic.
type AtomicOp uint8

// The atomic operations, with what each takes in Args and what it yields.
const (
	AtomicNone           AtomicOp = iota
	AtomicLoad                    // nothing; what is there
	AtomicStore                   // the value to store; nothing
	AtomicSwap                    // the value to store; what was there
	AtomicCompareAndSwap          // the value expected and the value to store; whether it was stored, a bool
	AtomicAdd                     // the number to add; the sum, which wraps
	AtomicAnd                     // the bits to keep; what was there
	AtomicOr                      // the bits to set; what was there
)

// Takes returns how many values an atomic operation takes beside the pointer, and -1
// for a number that names no operation.
func (a AtomicOp) Takes() int {
	switch a {
	case AtomicLoad:
		return 0
	case AtomicStore, AtomicSwap, AtomicAdd, AtomicAnd, AtomicOr:
		return 1
	case AtomicCompareAndSwap:
		return 2
	}
	return -1
}

// String returns the name of an atomic operation in the text form of MIR.
func (a AtomicOp) String() string {
	switch a {
	case AtomicLoad:
		return "load"
	case AtomicStore:
		return "store"
	case AtomicSwap:
		return "swap"
	case AtomicCompareAndSwap:
		return "compare and swap"
	case AtomicAdd:
		return "add"
	case AtomicAnd:
		return "and"
	case AtomicOr:
		return "or"
	}
	return "?"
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
	RvLen                         // the length of A: a string, a slice, a map or a channel
	RvCap                         // the capacity of A, a slice or a channel
	RvMakeSlice                   // a new slice of length A and capacity B, all zero
	RvMakeMap                     // a new, empty map
	RvWindow                      // Base[A:B], Base being a slice, an array or a string; Flag keeps the capacity (a truncation in place)
	RvGrow                        // the slice A made B elements longer, with room for them
	RvAppend                      // the slice A with the elements of B, a slice or a string, added; a B that is moved gives its elements away, and its storage is freed
	RvCopy                        // copies elements from B to the slice A; the count that was copied
	// RvMapEntry is the entry of the map Base under the key A, created at zero when
	// absent; the destination is a Ref local. With Flag the value of the entry is
	// given up: what an entry that was there held is freed, and the statement that
	// follows stores a value where there is none, as `m[k] = v` does.
	RvMapEntry
	RvMapEnd  // the position after the last entry of the map Base
	RvMapNext // the first position of the map Base from A on, before B, that holds an entry; -1 when there is none
	// RvMapKey is the key of the map Base at position A, and RvMapValue the value.
	// With Flag the destination is a Ref local, which stands for the key or the
	// value where the map holds it; nothing is copied. With Mut the value is lent to
	// be written, also where the destination holds the bits of a slice.
	RvMapKey
	RvMapValue
	RvMapLookup // the value of the map Base under the key A, as an optional: nothing when the map has no such entry, and none is made
	RvMapTake   // as RvMapLookup, and the entry is removed from the map
	// RvPop moves the last element out of the slice that the place Base holds, and makes
	// that slice shorter by one: an optional, nothing when the slice is empty. The place
	// is written through, as a borrow for writing would be, and the room of the slice stays
	// as it is.
	//
	// With Flag it is the first element that is left in a local with Drain set, which holds a slice, an
	// array or a map. Of a map the optional holds two values, the key and what the map has under it.
	RvPop
	// RvBuild is a value with alternatives: the alternative Alt, holding Args. With Flag the
	// destination is a holder, Alt is the alternative that is there, and the one argument
	// moves the result into it: a result that holds no value leaves the holder empty. Where the
	// holder has the mark Slot, the argument is a place that a deferred literal takes over, which
	// moves as a whole or, where it holds no value or only a part of one, not at all. Drop
	// elaboration writes out what that comes to, so the emitter never meets the flag.
	//
	// Where the destination is a dependent local, the value borrows what it is built from. With
	// Mut a function value in it is lent to be called: see LendsCalled. Such a local may be an
	// array too, which Args are the elements of: the values that a call is lent for a `...` parameter.
	// It has no alternatives, and Alt is 0.
	RvBuild
	RvTag // which alternative the place Base holds, as an int
	// RvInterface is A, a value of a type that is no interface, stored in an interface
	// value: the type of the destination. With Flag the value is only lent: it stays
	// where it is, and the destination is a dependent local. With Flag and Mut it is
	// lent to be written: the interface value holds the address of the place A, and a
	// method that changes its receiver changes the place.
	RvInterface
	// RvAs is the interface value A as another interface type, that of the
	// destination. The new type asks for no method the type of A lacks; or, with Flag,
	// the statement stands behind the edge of a TermIs that found what A holds to have
	// every method of the new type. With Mut the destination, a dependent local, holds
	// the address of what A holds, to be written where A holds it.
	RvAs
	// RvDecode reads the character of the string A that starts at byte B. The result
	// is an int: the character in its low 32 bits and, above them, the number of bytes
	// it takes.
	RvDecode
	// RvNew moves A to the heap: the destination, a pointer, is the one owner of it.
	RvNew
	// RvShare moves A to the heap as well: the destination, a shared value, is the first
	// owner of it, and each copy of that is one more.
	RvShare
	// RvReplace stores A in the place Base and yields what the place held. The place
	// holds a value before and after: nothing is ever missing from it, which is what
	// lets a value be taken out of an element or from behind a borrow.
	RvReplace
	// RvClone is a copy of A that owns everything it holds: what A owns is copied
	// with it, all the way down. A is only read.
	RvClone
	// RvClosure is a function value: the function Func, with Args for its first
	// parameters, the ones that Func.Captures counts. Passes says how each is passed.
	//
	// With Flag the value owns what it captured: each capture is copied or moved
	// (PassCopy, PassMove) into an environment that the value owns and frees. The
	// destination is an owner. A function that captures nothing has no environment.
	//
	// Without Flag the value borrows: each capture is a place that is lent, to be
	// read (PassRef) or written (PassInout), the environment lives in the frame and
	// holds the addresses, and the destination is a dependent local.
	RvClosure
	// RvDefer puts off a call of the function Func until the function around it
	// returns: Args are its arguments, computed here and passed then, each the way
	// Passes says, which is the way the function declares. A value that is copied or
	// moved is kept by the deferred call; a place that is lent is lent from here to
	// every way out of the function.
	//
	// The destination is a dependent local of type `int` that stands for the deferred
	// calls of this statement: it holds nothing a program can see, and the loans of
	// the places that are lent go to it. With Flag the statement may run more than
	// once, in a loop: each time puts off another call, and the loans add up.
	//
	// In the body of a loop over a function the call waits until the function around the loop
	// returns. An RvRunDefers there runs nothing. It stands on every way out of the body, after
	// everything that the body has of its own has ended: what a call is lent has to be there then.
	// The function that makes the body has an RvDefer with Mut for each of these: it says that the call
	// may be put off from there on, and what it is lent, and does nothing. It stands right before the
	// function value is made where the loop may go on after the call (see Func.GoesOn), and otherwise
	// behind the loop, on each way that the body may leave by after it. An argument that the call does
	// not reach where it is, in what the body captured, is an OperandNone there, and StmtHeld statements
	// after it say what the body Lends to the call.
	RvDefer
	// RvRunDefers runs the calls that were put off, the last first. Lowering writes it
	// on every way out of a function that has a `defer`, before the storage of its
	// parameters and results ends. Args read the locals of its RvDefer statements:
	// this is where what they were lent is used. A call that panics does not keep the
	// ones after it from running. The destination is a temporary of type `int` that
	// nothing reads, but for a function that Stops.
	RvRunDefers
	// RvAddr is the address of the place Base, as a raw pointer. The place stays as
	// it is: it must hold a value, nothing is lent, and the pointer carries no loan.
	RvAddr
	// RvData is the address of the first element of the slice A, or of the bytes of
	// the string A, as a raw pointer. A is read and stays where it is.
	RvData
	// RvOffset is the raw pointer A moved by B elements of what it points at, and by
	// B bytes for an `unsafe.Pointer`. B may be negative, and the result wraps: it
	// claims nothing of what is there.
	RvOffset
	// RvPointee makes the destination, a Ref local, stand for what the raw pointer A
	// points at: the place `*p`. Nothing is lent and nothing is checked: the storage
	// has no owner that the compiler knows, and it is taken to hold a value, as what
	// an `inout` parameter stands for does. Mut is always set: the place may be
	// written.
	RvPointee
	// RvRead is what the raw pointer A points at, taken out as it is: no count is
	// taken for a string, and the destination owns the value. Whether the storage
	// still holds one afterwards is for the program to keep track of.
	RvRead
	// RvRawSlice is a window of B elements that starts where the raw pointer A points.
	// The destination is a dependent local of a slice type; the window has no source,
	// so nothing is lent and nothing is checked.
	RvRawSlice
	// RvAtomic is the atomic operation Atomic on the storage the raw pointer A points
	// at, an integer or a raw pointer, with the values Args: see AtomicOp. Each is
	// sequentially consistent: it happens at one point of one order that every thread
	// sees. The destination is what the operation yields, and for AtomicStore a
	// temporary of type `int` that nothing reads.
	RvAtomic
	// RvExtern is the call of the function of C that the function it stands in was
	// declared for with `extern`: the parameters of that function are the arguments,
	// in their order, and the destination is its result, or a temporary of type `int`
	// that nothing reads when the C function returns nothing. A parameter whose type has
	// a cleanup method is moved: the function of C takes the value over. Args has those
	// moves, in the order of the parameters. It is the one statement of such a function,
	// and stands nowhere else. Where the function names no symbol but ThroughPointer, its first
	// parameter is a `c.Func` that says where the function of C lies, and no argument.
	RvExtern
	// RvCode is the address of the function of C that the function Func was declared for with
	// `extern`: a `c.Func` of its signature. Nothing is called.
	RvCode
	// RvErrno is the number of the last error a function of C reported on this
	// thread, read from where the C library of the target keeps it: `c.Errno()`.
	RvErrno
	// RvMember is the checked conversion to a closed enum: the destination is an
	// optional of the enum, which holds A as a member when a member has the value of
	// A, and nothing otherwise. A is an integer or a member of another closed enum,
	// and it is compared as it stands, before any narrowing: 0x151 is no member of an
	// enum of bytes though its low byte may be. It is the one statement that makes a
	// value of a closed enum out of a number.
	RvMember
	// RvMakeChan is a new channel with room for A values: an int that PanicMakeChan was
	// asked about. The destination is its first handle, and each copy of that is one more.
	RvMakeChan
	// RvSend gives B to the channel A, and waits until a goroutine takes it or the channel
	// has room. The destination, a temporary, is an optional of what B is: nothing where the
	// value was given away, and the value itself where the channel is closed. The check
	// PanicSend comes right after it, so that a value nobody took is freed on the way out.
	RvSend
	// RvReceive takes the next value out of the channel A, and waits until there is one: an
	// optional, nothing where the channel is closed and every value was taken.
	RvReceive
	// RvClose closes the channel A. The destination, a temporary, says whether it was open,
	// which the check PanicClose asks right after it.
	RvClose
	// RvSelect waits until one of several cases can be carried out, does what a channel has to
	// do with it, and yields its index: chance decides among those that can be. Args has two
	// operands for each case, the channel and the value that is sent, which is an OperandNone
	// where the case receives. Both are only looked at. The case is off, and never the one,
	// where its channel is an optional that holds nothing, or where the value is one: then the
	// type of the value is an optional of what the channel carries.
	//
	// With Flag there is a default, whose index is the number of the cases, and nothing is
	// waited for. The destination is a temporary of type `int`, and the TermSwitch on it ends
	// the block, with a target for each index. Nothing else leads to these. Where there is
	// neither a case nor a default the block ends as unreachable.
	RvSelect
	// RvSent is the first thing that the target of a case does that sends, where Alt is the
	// index of the case: A, a value that is moved, is the one that the RvSelect looked at. The
	// destination and the check after it are those of an RvSend: nothing where the value was
	// given away, and the value itself where the channel was closed.
	//
	// Where the value is an optional the place that held it is emptied first, by an RvReplace.
	RvSent
	// RvReceived is the first thing that the target of a case does that receives, where Alt is
	// the index of the case: what came, as for an RvReceive.
	RvReceived
)

// StmtKind says what a statement does.
type StmtKind uint8

// The kinds of statement.
const (
	StmtAssign StmtKind = iota // Dest = rvalue
	StmtPrint                  // writes Args to standard output; Flag: separated by spaces and followed by a new line
	StmtDelete                 // removes the key A from the map Base
	StmtClear                  // empties the map Base, or sets every element of the slice Base to zero
	// StmtBorrow makes Dest, a whole dependent local, borrow the place Base; with Mut
	// the place may be written through it. A Ref local then stands for the place, and
	// any other dependent local holds its bits: a window of a whole slice. A local of a
	// borrow type holds the borrow as its value, which is one or the other by its type,
	// and Mut agrees with that type.
	//
	// With Flag the borrow is the hold of a range loop that copies its elements: the
	// place itself stays as it is while the loop runs, so a slice keeps its length
	// and its storage, and what it holds may still be written. The same Flag on an
	// RvUse that gives a dependent local the bits of another says the same.
	//
	// The borrow that holds what an argument lends while the later ones are computed may be one of
	// a part of a slice or an array (see HoldsPart): A and B are the bounds of the part then, as those of an
	// RvWindow, or Args has the index of its one element. None of them was compared with the length yet. One
	// for writing holds a borrow that an argument lends whole for writing, or that leads to a function value which is lent
	// or called: what the place holds may change until the call is made, and the borrow may not be given another place
	// (see HoldsLead).
	StmtBorrow
	// StmtEnd ends the storage of the locals in Locals: control leaves the scope that
	// declared them. Lowering writes it on every way out of a scope, in the reverse
	// order of declaration. An owner among them that still holds a value is freed
	// there, which drop elaboration spells out.
	StmtEnd
	// StmtDrop frees what the place Base owns: the place holds no value afterwards.
	// With Flag it frees only what the value itself is kept in, the allocation of a
	// pointer or the box of an interface value, and not what was kept there: that has
	// left the place already, moved out or freed part by part. Only drop elaboration
	// writes a StmtDrop.
	StmtDrop
	// StmtSwap exchanges what the places Dest and Base hold. Both hold a value before
	// and after.
	StmtSwap
	// StmtHeld says what the result of the call before it borrows: Dest, the whole local
	// that the call filled, holds borrows of parts of the place Base from here on. Base is
	// what the call was lent for the parameter that the function names with `from`; with
	// Mut it was lent for writing. Each result that holds a borrow has a statement of its
	// own, and one more with Flag for every further parameter that is named: Dest holds
	// borrows of parts of that place too. Where Dest has several values together whose
	// clauses differ, each of these has its own statements, which name it in Part, and all
	// but the first of them have Flag. Nothing is computed.
	StmtHeld
)

// Stmt is one statement.
type Stmt struct {
	Kind   StmtKind
	Span   source.Span
	Dest   Place
	Rv     RvalueKind
	Op     Op
	Atomic AtomicOp // RvAtomic
	A      Operand
	B      Operand
	Base   Place
	Args   []Operand
	Flag   bool
	Alt    int32
	Mut    bool    // StmtBorrow, an RvWindow that elements are written through, an RvInterface or RvAs that lends for writing, an RvBuild that lends a function to be called, and an RvDefer that the body of a loop has
	Locals []int32 // StmtEnd
	// Func and Passes are set for an RvClosure and an RvDefer, and Func alone for an RvCode, with Flag where C has nothing
	// behind the calls that it makes through the address (see NeverBack): the function, and how
	// each of Args is passed to it.
	Func   int32
	Passes []PassKind
	// Drops is set on an assignment whose destination holds a value: the new value is
	// computed, what the destination held is freed, and the new value is stored. Drop
	// elaboration sets it; an assignment without it stores into a place that holds
	// nothing.
	Drops bool
	// Part is set for a StmtHeld about one of several values that Dest has together, the
	// result of a function which can fail and whose results have clauses of their own: the
	// place of the value among them, from 1.
	Part int32
	// Behind is set for a StmtHeld behind a loop over a function, about a borrow of a view: the view that the borrow leads
	// to by now holds borrows of parts of Base, and the borrow does not lead there (see Lead.Behind).
	Behind bool
	// Fresh is set by lowering on an assignment that stores the first value of a
	// place: a field or an element of a value that is being built, a new element at
	// the end of a slice, the value of an entry whose old value was given up, a
	// package variable where it is initialized. The zero bytes that are there are no
	// value of the program, and nothing is freed: a cleanup method is never called
	// for them. A wrong Fresh leaks what the place held, and does nothing worse.
	Fresh bool
}

// HoldsPart reports whether a borrow holds a part of the slice or the array Base, and not all of it.
func (s Stmt) HoldsPart() bool {
	return s.Kind == StmtBorrow && (s.A.Kind != OperandNone || len(s.Args) != 0)
}

// HoldsLead reports whether a borrow for writing holds another borrow for a call (see StmtBorrow): it asks that the other
// one goes on to lead where it does. Nothing is written through it, so the other one may be for reading.
func (f Func) HoldsLead(s Stmt) bool {
	return s.Kind == StmtBorrow && s.Mut && !s.Dest.Global && f.Locals[s.Dest.Root].Lent
}

// Binds reports whether an assignment makes its destination, a local that stands for a
// place, stand for one, and stores nothing: an entry of a map, the key or the value at
// a position of it, or what a raw pointer points at.
func (s Stmt) Binds() bool {
	return s.Kind == StmtAssign && (s.Rv == RvMapEntry || s.Rv == RvPointee || (s.Flag && (s.Rv == RvMapKey || s.Rv == RvMapValue)))
}

// DeclaresBorrow reports whether a statement that gives a borrow of the program a place is its declaration: no other one
// that gives it a place is written in front of it. A loop that comes to the declaration again declares another borrow.
// The body of a loop over a function declares no borrow of the function around the loop, which it has from its start.
func DeclaresBorrow(f Func, local int32, s Stmt) bool {
	if f.Loop && f.Locals[local].Span.Start < f.Span.Start {
		return false
	}
	for _, block := range f.Blocks {
		for _, other := range block.Stmts {
			if (other.Kind == StmtBorrow || other.Binds()) && !other.Dest.Global && other.Dest.Root == local && len(other.Dest.Proj) == 0 && other.Span.Start < s.Span.Start {
				return false
			}
		}
	}
	return true
}

// Crosses reports whether a statement is one of the operations that only an `unsafe`
// block may hold: it reaches storage through a raw pointer. The verifier holds every
// one of them to lie inside the span of a block.
func (s Stmt) Crosses() bool {
	return s.Kind == StmtAssign && (s.Rv == RvPointee || s.Rv == RvRead || s.Rv == RvRawSlice || s.Rv == RvAtomic)
}

// Captured reports whether a local is one of the parameters that stand for what a
// function literal captured.
func (f Func) Captured(local int32) bool {
	for i := 0; i < int(f.Captures) && i < len(f.Params); i++ {
		if f.Params[i] == local {
			return true
		}
	}
	return false
}

// Passed returns the operands of an RvClosure or an RvDefer as arguments, each with
// the way it is passed.
func (s Stmt) Passed() []Arg {
	out := []Arg{}
	for i, arg := range s.Args {
		pass := PassCopy
		if i < len(s.Passes) {
			pass = s.Passes[i]
		}
		out = append(out, Arg{Value: arg, Pass: pass})
	}
	return out
}

// InPlace reports whether an assignment changes the value its destination holds, and
// does not put another in its place: a slice that grows, and one that is cut short.
// What is changed is the destination itself: the operand A reads it, or, for a slice
// that is cut short, the place Base is it.
func (s Stmt) InPlace() bool {
	return s.Kind == StmtAssign && (s.Rv == RvGrow || s.Rv == RvAppend || s.Rv == RvWindow && s.Flag)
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
	// PanicDeferred needs the deferred calls that the statement before it ran to have
	// returned, every one: RvRunDefers comes right before it in the same block. Where
	// one panicked the others ran all the same, and then the function unwinds with that
	// panic, through blocks that run no deferred call. One of those others may have
	// recovered the panic: then the check holds. It has no operands.
	PanicDeferred
	// PanicInjected is the check that a build for tests has at the start of every
	// function: it fails when its turn has come. It has no operands.
	PanicInjected
	// PanicHeld needs X, a whole local with Holder set, to hold a value. No panic comes out
	// of it: lowering writes it before every use of what the holder holds, the ownership
	// checker finds each that may not hold, and what follows is then a use like that of any
	// alternative, where the emitter compares the tag.
	PanicHeld
	// PanicMakeChan needs X >= 0: the room X of a new channel, in values. What a channel of
	// so many values takes is checked where it is made.
	PanicMakeChan
	// PanicSend needs X, the whole local that the RvSend or RvSent right before it filled, to
	// hold nothing: the channel took the value.
	PanicSend
	// PanicClose needs X, which the RvClose right before it filled, to be true: the channel
	// was open.
	PanicClose
)

// MayPanic reports whether a panic may come out of a terminator, which then has a block to
// unwind to.
func (t Term) MayPanic() bool {
	switch t.Kind {
	case TermCall, TermCallMethod, TermCallValue, TermCompare, TermPanic:
		return true
	case TermAssert:
		return t.Panic != PanicHeld
	}
	return false
}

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
	TermPanic                       // panics with the value A, which the panic owns from then on
	TermUnreachable                 // control never gets here
	TermSwitch                      // continues at the one of Targets for the alternative that A, a whole local, holds, or for the index that an RvSelect has put there
	// TermCallMethod calls a method through an interface value: Args[0] is the value,
	// and Slot the position of the method among those its interface type asks for. The
	// other arguments, the results and the block to continue at are those of a TermCall.
	//
	// The value is lent to the call, for writing when the interface lists the method
	// as `inout`. A method that the interface lists as `sink` is given the value: it
	// is moved out of a local, whole, and the call consumes it. What it held is taken
	// over or freed by the entry of the method in the table, and the box it was kept
	// in is freed by the call itself. Nothing is left in the local afterwards.
	TermCallMethod
	// TermIs continues at Then when A, a whole local of an interface type, holds a
	// value of the type Type, and at Else otherwise. When Type is an interface type
	// itself, the question is whether what A holds has every method of it.
	TermIs
	// TermCompare puts X Op Y, where Op is == or !=, in Dests[0] and continues at Then.
	// X and Y hold interface values, so the comparison panics when it meets two values
	// of one type that cannot be compared. It is a terminator for the reason a call is.
	TermCompare
	// TermFind looks for the entry of a map under the key X, where A reads the map. It
	// continues at Then with Dests[0], a local that stands for a place, standing for
	// what the entry holds, and at Else when the map has no such entry. No entry is
	// made.
	TermFind
	// TermResume ends a block that a panic came through: unwinding goes on in the
	// caller.
	TermResume
	// TermCallValue calls through a function value: A reads the place that holds it,
	// which the call needs to itself, since the type of a function does not say
	// whether calling it changes what it captured. The arguments, the results and the
	// block to continue at are those of a TermCall; how each argument is passed
	// follows from the type of the function.
	TermCallValue
	// TermTrap ends the program at once with a fatal error: A, a value of a closed
	// enum, reached a `switch` that names every member, and is none of them. Only
	// `unsafe` code can make such a value, so nothing is unwound and nothing recovers:
	// the promise of the type is broken, as a wild pointer breaks one.
	TermTrap
)

// PassKind says how an argument reaches the function that is called.
type PassKind uint8

// The ways to pass an argument. The parameter decides: a parameter of a copy type gets
// a copy, in every mode but `inout`; a parameter of a move type is lent the value in
// the default mode and takes it over in the mode `sink`.
const (
	PassCopy  PassKind = iota // the callee gets a copy of its own, which it frees
	PassMove                  // the callee takes the value over, and frees it
	PassLend                  // the callee reads the value of the caller, and never frees it
	PassInout                 // the callee gets the place of the value itself, and may write it
	PassRef                   // the callee gets the place of the value itself, and only reads it: a capture
)

// Arg is one argument of a call, and how it is passed.
type Arg struct {
	Value Operand
	Pass  PassKind
}

// Term is the terminator of a block. A call is a terminator so that, from milestone 7,
// the block to continue at when the callee panics has a place to go.
type Term struct {
	Kind TermKind
	Span source.Span
	A    Operand
	Then int32
	Else int32
	// Unwind is the block to continue at when the terminator panics: a call, a check,
	// a panic itself. 0 when there is none, which the entry block can never be: the
	// panic then leaves the function with nothing to do on the way.
	Unwind int32
	Func   int32
	Args   []Arg
	Dests  []Place
	Panic  PanicKind
	X      Operand
	Y      Operand
	// Targets has one block for each alternative of the type of A, in the order of
	// their tags.
	Targets []int32
	Op      Op         // TermCompare
	Slot    int32      // TermCallMethod
	Type    types.Type // TermIs
	Mut     bool       // TermFind: the entry is found to be written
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

// Deref returns the place of what the pointer in a place owns.
func Deref(p Place) Place {
	proj := []Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, Proj{Kind: ProjDeref})
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// SharedIn returns the place of what the shared value in a place shares.
func SharedIn(p Place) Place {
	proj := []Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, Proj{Kind: ProjShared})
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// Through returns the place that the pointer or the shared value in a place leads to, and the
// type of what is there. t is the type of the place.
func Through(table types.Table, place Place, t types.Type) (Place, types.Type) {
	elem := table.Elem(table.Underlying(t))
	if table.IsShared(t) {
		return SharedIn(place), elem
	}
	return Deref(place), elem
}

// IsShared reports whether a place is what a shared value leads to, or a part of that.
func (p Place) IsShared() bool {
	for _, step := range p.Proj {
		if step.Kind == ProjShared {
			return true
		}
	}
	return false
}

// Lent returns the place that the borrow in a place leads to.
func Lent(p Place) Place {
	proj := []Proj{}
	proj = append(proj, p.Proj...)
	proj = append(proj, Proj{Kind: ProjLent})
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// ViewIn returns the local that a place is in when that local holds a view, or minus one.
// A view is an interface value that is lent what another place holds, and is a value of its
// own: two words in the local, the second of which may be a copy of what was lent. So a
// borrow of the view, or of what it holds, leads into the local.
func ViewIn(p Program, f Func, place Place) int32 {
	if place.Global {
		return -1
	}
	at := f.Locals[place.Root]
	if at.Kind == LocalParam || !at.Dependent || at.Ref || !p.Types.IsDynamic(at.Type) {
		return -1
	}
	return place.Root
}

// WindowIn returns the local that has a window, or the handle of a map that it was lent, when a
// place is the whole of it and the local into, which borrows the place, gets the address of the
// slice or the map that is there, or minus one. The length and the start of a window are the
// local's own, and so is a handle, so such a borrow leads into the local, and is good while the
// local is there and has that window or map. part is as in LeadsToBits.
func WindowIn(p Program, f Func, place Place, into int32, part int32) int32 {
	if at := HasBits(p, f, place); at >= 0 && LeadsToBits(p, f, into, part, f.Locals[at].Type) {
		return at
	}
	return -1
}

// HasBits returns the local that has a window, or the handle of a map that it was lent, when a place is the
// whole of it, or minus one.
func HasBits(p Program, f Func, place Place) int32 {
	if place.Global || len(place.Proj) != 0 {
		return -1
	}
	at := f.Locals[place.Root]
	if !at.Dependent || at.Ref || p.Types.HoldsBorrow(at.Type) || !LentByBits(p, at.Type) {
		return -1
	}
	return place.Root
}

// LeadsToBits reports whether a local that borrows a slice or a map of a type may have the address of
// the place where the bits of that are, as a borrow of it has, and a view with a field of that type
// which is declared with a type parameter. Any other one has the bits, or what they lead to. Of a local that
// has several values together, which a function that can fail returned, part names the one that is asked for,
// from 1, and is 0 for all of them (see Stmt.Part). Through a borrow of a view something is given to that view.
func LeadsToBits(p Program, f Func, local int32, part int32, held types.Type) bool {
	at := f.Locals[local]
	t := at.Type
	if several := Together(p.Types, t); part > 0 && several != types.Invalid {
		t = p.Types.At(several, int(part)-1)
	}
	if at.Ref && (!p.Types.HoldsBorrow(t) || p.Types.Underlying(t) == p.Types.Underlying(held)) {
		return true
	}
	return p.Types.HoldsBorrow(t) && p.Types.RefersToBits(t, held)
}

// TakesBits reports whether a local that borrows something has the bits alone of a slice or a map that it was
// given, and so goes on where the local ends in which they were found. A slice of views is no such one: the
// views in it refer to what they did. part is as in LeadsToBits.
func TakesBits(p Program, f Func, local int32, part int32, from types.Type) bool {
	return LentByBits(p, from) && !p.Types.HoldsBorrow(from) && !LeadsToBits(p, f, local, part, from)
}

// LentByBits reports whether a value of a type is lent by its bits, the few words that lead to what it has: a
// slice by where its elements begin and their number, a map by its handle. Whoever has the bits goes on
// where the place ends in which they were found.
func LentByBits(p Program, t types.Type) bool {
	u := p.Types.Under(t)
	return u == types.KindSlice || u == types.KindMap
}

// Gathers returns the local that a place starts at, where that is the array which has the values
// that a call is lent for a `...` parameter, or minus one. The array owns none of them, and its
// storage is its own all the same: a window of it is good while the array is there and has
// these values, and while each of them is there.
func Gathers(p Program, f Func, place Place) int32 {
	if place.Global {
		return -1
	}
	at := f.Locals[place.Root]
	if at.Kind != LocalTemp || !at.Dependent || !at.Pinned || at.Ref || p.Types.Under(at.Type) != types.KindArray {
		return -1
	}
	return place.Root
}

// HasViews reports whether a place holds views, which a call that is lent the place may hand on
// in what it lends. A borrow is no such place: it leads to one.
func HasViews(p Program, f Func, place Place) bool {
	t := PlaceType(p, f, place)
	return p.Types.HoldsBorrow(t) && !p.Types.IsBorrow(t)
}

// ViewsLent reports whether something that a call was lent for one of its results has views:
// those in the result are then views of it. block is the one that the call goes on to, and held
// one of the statements there that say what the result borrows.
func ViewsLent(p Program, f Func, block int, held Stmt) bool {
	for _, s := range f.Blocks[block].Stmts {
		if s.Kind == StmtHeld && s.Dest.Root == held.Dest.Root && s.Dest.Global == held.Dest.Global && s.Part == held.Part && HasViews(p, f, s.Base) {
			return true
		}
	}
	return false
}

// KeepsBits reports whether the function value that a carrier calls has the bits of the slice or the map
// that an argument of the carrier names: the elements have to stay for it, and the local that
// has the slice does not. One that was lent for writing (Local.Borrow), and one with a cell in
// it, is held by the address of the place that has it.
func KeepsBits(p Program, f Func, carrier int32, arg Arg) bool {
	if int(carrier) < 0 || int(carrier) >= len(p.Funcs) || !p.Funcs[carrier].Carrier || arg.Pass != PassRef || !arg.Value.Reads() {
		return false
	}
	if at := arg.Value.Place; !at.Global && f.Locals[at.Root].Borrow == BorrowWrite {
		return false
	}
	t := arg.Value.Type
	return LentByBits(p, t) && !p.Types.HoldsCell(t)
}

// LeadsInto reports whether a local holds the address of what it borrows, and not the bits
// of a slice, whose elements are elsewhere.
func LeadsInto(p Program, f Func, local int32) bool {
	at := f.Locals[local]
	if p.Types.HoldsBorrow(at.Type) {
		return !p.Types.HoldsBits(p.Types.Borrowed(at.Type))
	}
	return at.Ref
}

// LeavesView reports whether the steps of a place lead out of the value that its local
// refers to: to an element of a slice, to an entry of a map, or to what a pointer or a shared
// value leads to. These stay where they are when a view which held that value holds another one.
// To an element that may hold an address itself, as a view does, no step leads out: it refers to what
// it was made of, which may be the local that held a window or an interface value, wherever the slice
// of the views is. A view that holds windows alone refers to no such local: see TakesBits.
func LeavesView(p Program, f Func, place Place) bool {
	t := f.Locals[place.Root].Type
	window := !LeadsInto(p, f, place.Root)
	first := true // no step was taken yet from what the local refers to
	for _, step := range place.Proj {
		if step.Kind == ProjLent {
			b := p.Types.Borrowed(t)
			if b == types.Invalid {
				return false // everything that a view borrows, which leads where it does
			}
			t, window, first = p.Types.Elem(b), p.Types.HoldsBits(b), true
			continue
		}
		element := step.Kind == ProjIndex && p.Types.Under(t) != types.KindArray && !(p.Types.HoldsBorrow(t) && p.Types.HoldsAddress(t))
		if step.Kind == ProjDeref || step.Kind == ProjShared || element && !(first && window) {
			// The elements of a window are what the local refers to: they may be those of
			// an array that lies in the view.
			return true
		}
		if !p.Types.HoldsBorrow(t) {
			first = false
		}
		t = Step(p.Types, t, step)
	}
	return false
}

// Leads reports whether a place is what a borrow leads to (ProjLent).
func (p Place) Leads() bool {
	return len(p.Proj) > 0 && p.Proj[len(p.Proj)-1].Kind == ProjLent
}

// Holding returns the place of the borrow that leads to a place, for a place with Leads.
func (p Place) Holding() Place {
	proj := []Proj{}
	for i := 0; i < len(p.Proj)-1; i++ {
		proj = append(proj, p.Proj[i])
	}
	return Place{Global: p.Global, Root: p.Root, Proj: proj}
}

// LendsPlace reports whether a function lends its caller a place of what From names: a result
// of it holds a borrow, or may hold one. What any other function with From returns is a
// function value that borrows.
func (f Func) LendsPlace(table types.Table) bool {
	for _, r := range f.Results {
		if len(f.From) > 0 && int(r) < len(f.Locals) && table.HoldsBorrow(f.Locals[r].Type) {
			return true
		}
	}
	return false
}

// DeclaredResults returns the types of the results that a function is declared with: where it can
// fail, those that stand together in its one result.
func (f Func) DeclaredResults(table types.Table) []types.Type {
	list := []types.Type{}
	for _, r := range f.Results {
		list = append(list, f.Locals[r].Type)
	}
	if len(list) == 1 && Together(table, list[0]) != types.Invalid {
		all := Together(table, list[0])
		list = []types.Type{}
		for i := 0; i < table.Count(all); i++ {
			list = append(list, table.At(all, i))
		}
	}
	return list
}

// Together returns the type of the several values that the result of a function which can fail has
// together, or the invalid type for every other type.
func Together(table types.Table, t types.Type) types.Type {
	if t == types.Invalid || table.Kind(t) != types.KindResult || table.Kind(table.Value(t)) != types.KindTuple {
		return types.Invalid
	}
	return table.Value(t)
}

// Returning returns the function as its result i is seen: with the clause of that result alone,
// where each has its own.
func (f Func) Returning(i int) Func {
	f.From = types.SourcesOf(f.From, i)
	if i < len(f.Each) {
		f.Clause, f.Each = f.Each[i], []source.Span{}
	}
	return f
}

// LendsToWrite reports whether what the function lends its caller as its result i can be written
// through: each parameter that From names for it is lent for writing, and none of them is a view.
// What a view borrows is read.
func (f Func) LendsToWrite(table types.Table, i int) bool {
	f = f.Returning(i)
	for _, s := range f.From {
		if s.At < 0 || s.At >= len(f.Params) {
			return false
		}
		if l := f.Locals[f.Params[s.At]]; !l.Ref || l.ReadOnly || table.HoldsBorrow(l.Type) {
			return false
		}
	}
	return len(f.From) > 0
}

// Named returns the parameters that From names, each once and in their order.
func (f Func) Named() []int32 {
	list := []int32{}
	for _, s := range f.From {
		if s.At < 0 || s.At >= len(f.Params) {
			continue
		}
		if param := f.Params[s.At]; len(list) == 0 || list[len(list)-1] != param {
			list = append(list, param)
		}
	}
	return list
}

// Names reports whether From names a parameter, or a part of it.
func (f Func) Names(local int32) bool {
	for _, param := range f.Named() {
		if param == local {
			return true
		}
	}
	return false
}

// NamesWhole reports whether From names a parameter, and not fields of it alone.
func (f Func) NamesWhole(local int32) bool {
	for _, s := range f.From {
		if len(s.Path) == 0 && s.At >= 0 && s.At < len(f.Params) && f.Params[s.At] == local {
			return true
		}
	}
	return false
}

// NamesSelf reports whether From names a parameter that holds a view by its variable.
func (f Func) NamesSelf(local int32) bool {
	for _, s := range f.From {
		if s.Self && s.At >= 0 && s.At < len(f.Params) && f.Params[s.At] == local {
			return true
		}
	}
	return false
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

// Copy returns the operand that reads what a place holds, and leaves it there.
func Copy(p Place, t types.Type) Operand {
	return Operand{Kind: OperandCopy, Type: t, Place: p}
}

// Move returns the operand that takes what a place holds out of it.
func Move(p Place, t types.Type) Operand {
	return Operand{Kind: OperandMove, Type: t, Place: p}
}

// Reads reports whether an operand reads a place, to copy or to move.
func (o Operand) Reads() bool {
	return o.Kind == OperandCopy || o.Kind == OperandMove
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

// Mutates reports whether an operand reads a function value that may change what it
// captured. The type of the place decides, and not the type the operand is read as: a
// function that promises to change nothing is still one when it is lent to a parameter
// of a `mutating func` type, so a call through it there is a read of its place.
//
// An optional of a `mutating func` counts as the function it may hold: a parameter of
// that type in the default mode is lent to be called as a function parameter is.
func Mutates(p Program, f Func, o Operand) bool {
	if !o.Reads() {
		return p.Types.HoldsMutating(o.Type)
	}
	t := PlaceType(p, f, o.Place)
	if t == types.Invalid {
		return p.Types.HoldsMutating(o.Type)
	}
	return p.Types.HoldsMutating(t)
}

// LendsCalled returns the places whose function values a statement lends to be called: it puts
// them into a value with alternatives that borrows them, the optional that a call is lent for a
// parameter `visit (func(Node))?`. Whoever has the optional may call the function, which may
// change what it captured. A statement without Mut lends the function to be looked at, as for the
// parameter `x T?` of an instance.
func LendsCalled(p Program, f Func, s Stmt) []Operand {
	out := []Operand{}
	if s.Kind != StmtAssign || s.Rv != RvBuild || !s.Mut || s.Dest.Global || len(s.Dest.Proj) != 0 || !f.Locals[s.Dest.Root].Dependent || f.Locals[s.Dest.Root].Ref {
		return out
	}
	for _, o := range s.Args {
		if o.Kind == OperandCopy && Mutates(p, f, o) {
			out = append(out, o)
		}
	}
	return out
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
	case ProjDeref:
		if table.Kind(u) == types.KindPointer {
			return table.Elem(u)
		}
	case ProjShared:
		if table.Kind(u) == types.KindShared {
			return table.Elem(u)
		}
	case ProjLent:
		if table.Kind(u) == types.KindBorrow {
			return table.Elem(u)
		}
		if table.HoldsBorrow(t) && !table.IsBorrow(t) {
			return t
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
