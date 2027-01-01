// Package types holds the types of a program in one table.
//
// A type is an index into the table. The predeclared types have fixed indices, and
// every other type is added as the checker meets it. Composite types are interned: the
// same element type always gives the same slice type, so two types are identical exactly
// when their indices are equal. A named type is a new entry for each declaration.
package types

import (
	"strconv"
	"strings"
	"unicode"
)

// Type is the index of a type in a Table. The zero Type is the invalid type, which the
// checker gives to an expression whose type could not be found because of a mistake
// that was already reported.
type Type int32

// Kind says what sort of type an entry of the table is.
type Kind uint8

// The kinds. The kinds of the predeclared types come first and in the order of the
// predeclared Type constants below, so that Type(kind) is the type of that kind.
const (
	KindInvalid Kind = iota
	KindBool
	KindInt
	KindInt8
	KindInt16
	KindInt32
	KindInt64
	KindUint
	KindUint8
	KindUint16
	KindUint32
	KindUint64
	KindUintptr
	KindFloat32
	KindFloat64
	KindString
	KindNoCopy // the predeclared `nocopy`: no bytes, and a struct that holds it is not copied
	KindUntypedBool
	KindUntypedInt
	KindUntypedRune
	KindUntypedFloat
	KindUntypedString
	KindUntypedNull // `unsafe.Null`: the null pointer, of every raw pointer type
	kindBasicEnd

	KindArray
	KindSlice
	KindMap
	KindStruct
	KindNamed
	KindTuple // the results of a call that returns several values, or none
	KindFunc
	KindOptional  // T?: a T or nothing
	KindResult    // T ! E: a value or an error
	KindInterface // a set of methods, or a closed union of member types, or both
	KindPointer   // *T: the one owner of a T on the heap
	// KindShared is `shared T`: one of several owners of a T on the heap, which is read
	// through each of them, changed through none, and freed with the last. A value of it
	// is copied, and its copies are counted.
	KindShared
	// KindChan is a channel of values of type T: `chan T`, or one that is only sent on or only
	// received from (see ChanDir). A value of it is one of the handles of the channel, which is
	// copied, and whose copies are counted.
	KindChan
	// KindRaw is a raw pointer: `unsafe.Ptr[T]`, whose element is T, and `unsafe.Pointer`,
	// which has no element. It is an address and owns nothing. A `c.Func[F]` is one too: the
	// address of a function of C, whose element is the function type F (see IsCFunc).
	KindRaw
	// KindEnum is what a closed enum is declared as: an integer type, its element, and
	// the members, the only values of the type. It is the underlying type of one named
	// type and of nothing else. It is no integer kind: a rule that asks for a number
	// does not meet it, and the rules for a closed enum name it (specification, Enums).
	KindEnum
	// KindBorrow is a borrow of a T that something else owns: what a function with a
	// `from` clause yields. No program writes it, and the checker does not meet it: it is
	// made when a call is lowered (see Borrow).
	KindBorrow
	// KindParam is a type parameter of a generic declaration: a type that stands for
	// the type argument an instance is made with. Every declaration of one is a type of
	// its own. What is known of it is what its constraint says, and each question the
	// table answers is answered toward the stricter side (see param.go).
	KindParam
)

// The predeclared types. `byte` is Uint8 and `rune` is Int32.
const (
	Invalid       = Type(KindInvalid)
	Bool          = Type(KindBool)
	Int           = Type(KindInt)
	Int8          = Type(KindInt8)
	Int16         = Type(KindInt16)
	Int32         = Type(KindInt32)
	Int64         = Type(KindInt64)
	Uint          = Type(KindUint)
	Uint8         = Type(KindUint8)
	Uint16        = Type(KindUint16)
	Uint32        = Type(KindUint32)
	Uint64        = Type(KindUint64)
	Uintptr       = Type(KindUintptr)
	Float32       = Type(KindFloat32)
	Float64       = Type(KindFloat64)
	String        = Type(KindString)
	NoCopy        = Type(KindNoCopy)
	UntypedBool   = Type(KindUntypedBool)
	UntypedInt    = Type(KindUntypedInt)
	UntypedRune   = Type(KindUntypedRune)
	UntypedFloat  = Type(KindUntypedFloat)
	UntypedString = Type(KindUntypedString)
	UntypedNull   = Type(KindUntypedNull)
)

var basicNames = [kindBasicEnd]string{
	KindInvalid: "invalid type", KindBool: "bool", KindInt: "int", KindInt8: "int8", KindInt16: "int16",
	KindInt32: "int32", KindInt64: "int64", KindUint: "uint", KindUint8: "uint8", KindUint16: "uint16",
	KindUint32: "uint32", KindUint64: "uint64", KindUintptr: "uintptr", KindFloat32: "float32",
	KindFloat64: "float64", KindString: "string", KindNoCopy: "nocopy", KindUntypedBool: "untyped bool",
	KindUntypedInt: "untyped int", KindUntypedRune: "untyped rune", KindUntypedFloat: "untyped float",
	KindUntypedString: "untyped string", KindUntypedNull: "untyped null",
}

// Mode is how a method takes its receiver, or a function one of its parameters.
type Mode uint8

// The modes.
const (
	ModeDefault Mode = iota
	ModeInout
	ModeSink
)

// ChanDir says what a channel type lets a program do with the channel.
type ChanDir uint8

// The directions.
const (
	ChanBoth     ChanDir = iota // `chan T`: values are sent and received
	ChanSends                   // `chan<- T`: values are sent
	ChanReceives                // `<-chan T`: values are received
)

// Field is one field of a struct type.
type Field struct {
	Name     string
	Type     Type
	Embedded bool
	// Pkg is the package the field is declared in, as the checker numbers the
	// packages of the program. A field whose name is not exported belongs to that
	// package alone, so two struct types that are written alike in two packages are
	// two types when they have such a field.
	Pkg int32
	// By is, in a `view struct`, the type that the field is declared with, which says
	// whether the field holds a value or borrows one (see Lent), also in an instance,
	// where Type has the type arguments in it. Invalid in every other struct. Sink is set
	// for a field that is marked `sink`: the view owns it.
	By   Type
	Sink bool
}

// Exported reports whether a name can be used outside the package that declares it:
// its first character is an upper case letter.
func Exported(name string) bool {
	for _, r := range name {
		return unicode.IsUpper(r)
	}
	return false
}

// EnumMember is one member of a closed enum.
type EnumMember struct {
	Name string
	// Value is the value of the member as 64 bits: sign extended when the integer
	// type under the enum has a sign, zero extended when it has none. Two members of
	// one enum never have the same value.
	Value int64
	// Ident is the syntax node of the name, where the member is declared.
	Ident int32
}

// owner is the part of the key of a field or of an interface method that keeps the
// names of two packages apart: nothing for a name that is exported.
func owner(name string, pkg int32) string {
	if Exported(name) {
		return ""
	}
	return "@" + strconv.Itoa(int(pkg))
}

// Method is one method of a named type.
type Method struct {
	Name string
	Mode Mode // of the receiver
	// Whole is set with ModeInout for a receiver declared `inout var`: a slice that
	// is lent as the variable that owns it, which the method may grow.
	Whole bool
	// Unsafe is set for a method declared `unsafe func`, which only an `unsafe` block
	// may call. Such a method implements no method of an interface: a call through
	// the interface value would reach it with no block around it.
	Unsafe bool
	Func   int32 // what the checker needs to find the function: its own index for it
	Sig    Type  // a function type, without the receiver; invalid until SetMethodSig
	// Generic is set for a method of a type that is declared with type parameters,
	// while the checker works: Func is then the method as it is declared, a template,
	// and the function that a call reaches is its instance for the type arguments of
	// the type the method was found on.
	Generic bool
	// Own is the number of type parameters that the method declares itself, after
	// those of its type. Such a method implements no method of an interface.
	Own int32
	// One is set for a method of one instance of a type, which the other instances do not
	// have: a cursor of package `arena` over a graph has the methods that the package of the
	// graph, which is Pkg, declares.
	One  bool
	Pkg  int32
	next int32 // the next method of the same type, or -1
}

// IMethod is one method that an interface asks for.
type IMethod struct {
	Name string
	Sig  Type // a function type, without the receiver
	// Func is what the checker needs to find the declaration: its own index for it. Two
	// interface types written in two places are one type when they ask for the same
	// methods, and the declaration is then the one that was met first.
	Func int32
	// Mode is what the interface grants a method over the value: ModeInout for one
	// written `inout M()`, which may change the value, and ModeSink for one written
	// `sink M()`, which takes the value over: a call of it consumes the value. A type
	// implements the method when its own receiver asks for no more.
	Mode Mode
	// Whole is set with ModeInout for a method written `inout var M()`: the value is
	// lent as the variable that owns it, so a method that grows its receiver, a slice,
	// fits.
	Whole bool
	// Pkg is the package the method is written in. A method whose name is not exported
	// can be implemented in that package only.
	Pkg int32
}

type info struct {
	kind     Kind
	elem     Type    // Array, Slice, Optional and Chan: the element; Map: the value; Named: the underlying type; Result: the value; Borrow: what is borrowed
	key      Type    // Map: the key; Result: the error
	length   int64   // Array
	first    int32   // Struct: its fields in Table.fields; Tuple, Func and Interface: its types in Table.elems; Named: its type arguments there
	count    int32   // how many of them
	mfirst   int32   // Interface: its methods in Table.imethods; Func: the modes of its parameters in Table.modes
	mcount   int32   // how many of them
	results  Type    // Func: a tuple
	variadic bool    // Func: the last parameter is `...T`; its type here is the slice
	dots     bool    // Func: the signature of a function of C that takes any number of further arguments (see WithDots)
	mutating bool    // Func: the type is written `mutating func` or `once func`
	once     bool    // Func: the type is written `once func`
	reads    int32   // Func: where its marks of parameters that are only read start in Table.reads, plus one
	plain    Type    // Func: for a `mutating func` or `once func` type, the same type without the word
	clause   int32   // Func: what its `from` clause says, by its place in Table.clauses, plus one; 0 for a type without one
	owning   Type    // Func: for a type with a clause, the same type without it
	writes   bool    // Borrow: what is borrowed may be written
	dir      ChanDir // Chan: what the channel is used for
	bits     bool    // Borrow: it is a window, which holds the bits of a slice and no address
	name     string  // Named
	written  string  // Named: the name that a program writes, where the declaration has another (see SetWritten)
	decl     int32   // Named: the syntax node of the declaration
	pkg      int32   // Named: the package that declares it, plus one; 0 for a predeclared type
	methods  int32   // Named: the first method in Table.methods, or -1
	lacks    bool    // Named: a method was left out of a program as one that nothing calls (see LeftOut)
	cell     bool    // Struct: the type is an `unsafe.Cell[T]`, whose one field is the T
	room     bool    // Struct: the cell is an `unsafe.Room[T]`, which may hold nothing
	view     bool    // Struct: it is a `view struct`, which may hold borrows
	filled   bool    // Struct: its one field is an integer that is never 0 (see Filled)
	partial  bool    // Struct: it holds more than its fields show (see Partial)
	code     bool    // Raw: the address is that of a function of C (see CFunc)
	ofC      uint8   // Named: a type of package `c`, or a type defined over one (see OfC)
	tildes   int32   // Interface: one more than where the `~` marks of its terms start in Table.tildes; 0 when no term has one
	cflags   uint8   // Interface: what it says as a constraint (ConsComparable and the others)
	// origin is, for a named type, the declaration with type parameters that it is an
	// instance of: the type itself for such a declaration, and Invalid for a named
	// type without type parameters.
	origin Type
	// unexpanded is set for an instance that has no underlying type yet, and emptied for
	// one, or for a declaration with type parameters, that was given up (see GivenUp).
	unexpanded bool
	emptied    bool
	// takes is, for a named type, the named type that it has its underlying type from:
	// the one it is declared over, or, for an instance, what its declaration makes of
	// that one. Invalid for a type that is declared as anything else.
	takes Type
	// rest says what of a named type, or of what a type parameter stands for, is not final
	// yet (see expand), and again is set for an instance that is to be made again. draft is
	// set for a declared type that is read again (see SetDraft), and known for a type
	// parameter whose constraint was read.
	rest  left
	again bool
	draft bool
	known bool
	// noCore and noForm are set for a type parameter that asks about itself where it asks
	// for its underlying type, or for the function that it holds (see settle).
	noCore bool
	noForm bool
	// asker is, for an instance, the one that was being made when it was first asked
	// for, or Invalid when the program asked for it.
	asker Type
	// over is, for a type parameter of a type, that type. For an instance it is the
	// declaration whose type parameters its type arguments hold, or Invalid where they
	// hold none (see overOf).
	over Type
	// stands is, for a named type that stands in for a type parameter while a body is
	// followed for every type, that parameter (see standin.go).
	stands Type
}

// Table holds every type of a program.
type Table struct {
	types    []info
	fields   []Field
	elems    []Type
	methods  []Method
	imethods []IMethod
	modes    []Mode
	wholes   []bool // beside modes: the parameter is declared `inout var`
	reads    []bool // the parameters of a function type that are lent for reading only
	members  []EnumMember
	tildes   []bool   // beside elems, for an interface with a `~T` term: which of its terms have the mark
	clauses  []Clause // what the function types with a `from` clause say
	interned map[string]Type
	// asking holds the questions about the type set of a type parameter that are being
	// answered: a constraint may name its own parameter, as in `[T ~[2]T]`, and the
	// question then meets itself (see every and some in param.go).
	asking map[int]bool
	// written holds how large the types are that were asked for: a type may hold another
	// in several places, and that one another (see writtenAs).
	written map[Type]writtenAs
	// mentioned says of such types whether a type parameter appears in them (see
	// Mentions).
	mentioned map[Type]bool
	// extents holds the sizes that were found, for the same reason (see extent), and
	// changes counts how often a type that has a name was given what it is made of.
	extents map[laid]measured
	changes int
	// shown has, for each package of the program, what a type of it is written with
	// in a message that is about another package: the name of the package, or its
	// import path where two packages share a name. viewer is the package the
	// messages are written for at the moment: its own types are written bare.
	shown  []string
	viewer int32
	// open has the packages all of whose names are exported (see SetOpen).
	open []bool
	// bytes and runes say how `uint8` and `int32` are written.
	bytes, runes Spelling
	// unsafe is the package `unsafe` among those of the program, plus one; 0 when the
	// program does not import it. The raw pointer types are written with its name.
	unsafe int32
	// ofC is the package `c`, in the same way.
	ofC int32
	// noShare is the type `unsafe.NoShare`, which marks a struct whose values one goroutine
	// at a time may reach.
	noShare Type
	// insts holds the instances of declared types in the order they were asked for, and
	// making the one that is being given its underlying type (see instance.go).
	insts  []Type
	making Type
	// waits holds, for a named type whose underlying type is not known yet, the instances
	// that are made once it is. over holds the types that take their underlying type from
	// it, and asks the instances that asked about it, or about a type parameter, while it
	// was not final. Those that asked for the methods of a type while some may be declared
	// still are found under Invalid.
	waits map[Type][]Type
	over  map[Type][]Type
	asks  map[Type][]Type
	// hears is set while such a question is asked, met notes what the answer rests on and is
	// not final, and through what was asked of type parameters (see hear). left says what of
	// the instance that is being made is not final.
	hears   bool
	met     map[int]bool
	through map[int]bool
	left    left
	// again has the instances that are to be made again, and finishing is set while they
	// are (see finish). opened has those that were open when they were made.
	again     []Type
	opened    []Type
	finishing bool
	// ending is set while circles gets the questions that wait for themselves (see settle),
	// and readers counts the readers of declarations (see Hold). circling is above zero
	// while a type may hold itself in place (see comesBack).
	ending   bool
	circles  map[int]bool
	readers  int
	circling int
	// methodsKnown is set once every method is declared (see MethodsDeclared).
	methodsKnown bool
	// row is how many instances are being made, each asked for by the one before it, and
	// queue has those that are made once the first of them is (see expand).
	row   int
	queue []Type
	// deep has the instances that passed a limit and were not told of yet (see Deep). led
	// counts the instances of each type over the type parameters of each declaration, and
	// plain those without a type parameter. noted has the declarations of which one was
	// noted for their number, and most is how many there may be in all (see passes).
	// counting is set while they are counted again, and none is made (see TooMany).
	deep     []Type
	led      map[ledBy]int
	plain    int
	counting bool
	noted    map[Type]bool
	most     int
	// steps has, for a type parameter, what its declaration gives it to, and reached
	// the parameters that something is given to. endless has the declarations that may ask for
	// instances without end, and withheld the instances of these: none is made before
	// Endless says which declarations are refused (see endless.go).
	steps    map[Type][]Step
	reached  map[Type]bool
	endless  map[Type]bool
	withheld []Type
	// gaveUp says that a type was given up, or may be (see GivenUp).
	gaveUp bool
	// backend is set for the table of the passes after the checker, in which an
	// instance has the methods that were written into it (see BindMethod).
	backend bool
	// forwards has the functions that call the methods of interface types which structs embed (see
	// SetForward).
	forwards map[forwarded]int32
	// shownFor and shownAs give some type parameters another name in what String
	// writes: those of a type, under the names that the receiver of the method
	// being checked gives them (see ShowAs).
	shownFor []Type
	shownAs  []string
}

// SetPackages says how the types of each package are named in messages.
func (t *Table) SetPackages(shown []string) {
	t.shown = shown
}

// SetOpen says of which packages every name is exported, whatever its first letter is: those of headers of C.
func (t *Table) SetOpen(open []bool) {
	t.open = open
}

// Reaches reports whether a package can use a field or a method with a name that another one declares.
func (t Table) Reaches(from int32, name string, declared int32) bool {
	return from == declared || Exported(name) || declared >= 0 && int(declared) < len(t.open) && t.open[declared]
}

// Packages returns what SetPackages was last given.
func (t Table) Packages() []string {
	return t.shown
}

// View says which package the messages are written for from now on.
func (t *Table) View(pkg int32) {
	t.viewer = pkg
}

// A Spelling says where the second name of a type is written: `byte` for `uint8`, or `rune` for
// `int32`. The two are one type, and a message names it as the program does.
type Spelling uint8

const (
	FirstName  Spelling = iota // `uint8` everywhere
	InLists                    // `[]byte` and `[4]byte`, and else `uint8`: the program writes both
	SecondName                 // `byte` everywhere
)

// Spell says how `uint8` and `int32` are written from now on. A new table has the first name of
// both.
func (t *Table) Spell(bytes Spelling, runes Spelling) {
	t.bytes, t.runes = bytes, runes
}

// basic writes a type that has a name of its own in the language. listed is set for the element of
// a slice or an array.
func (t Table) basic(kind Kind, listed bool) string {
	least := SecondName
	if listed {
		least = InLists
	}
	switch {
	case kind == KindUint8 && t.bytes >= least:
		return "byte"
	case kind == KindInt32 && t.runes >= least:
		return "rune"
	}
	return basicNames[kind]
}

// SetPackage says which package declares a named type.
func (t *Table) SetPackage(named Type, pkg int32) {
	t.types[named].pkg = pkg + 1
}

// What OfC says of a type.
const (
	NotOfC  uint8 = iota // no type of package `c` is under it
	CChar                // `c.char`, `c.schar` or `c.uchar`, or a type defined over one
	CNumber              // another type of package `c`, or a type defined over one
)

// SetOfC says that a named type is a type of package `c`, or is defined over one.
func (t *Table) SetOfC(named Type, class uint8) {
	t.types[named].ofC = class
}

// SetWritten gives a named type the name that messages have for it, where a program writes another than the
// one that it is declared with: a header of C may have an `int32` of its own.
func (t *Table) SetWritten(named Type, name string) {
	t.types[named].written = name
}

// OfC reports whether a type of package `c` is under x, and which kind. The number
// under such a type differs by target, so a rule that looked at it would accept a
// program for one target and refuse it for another: the rules ask here first.
func (t Table) OfC(x Type) uint8 {
	if x == Invalid || t.types[x].kind != KindNamed {
		return NotOfC
	}
	if o := t.types[x].origin; o != Invalid {
		return t.types[o].ofC
	}
	return t.types[x].ofC
}

// IsByte reports whether a slice of x converts to and from a string as its bytes: a
// type over `uint8`, and the three character types of C whatever sign the target
// gives them.
func (t Table) IsByte(x Type) bool {
	switch t.OfC(x) {
	case CChar:
		return true
	case CNumber:
		return false
	}
	return t.Under(x) == KindUint8
}

// IsRune reports whether a slice of x converts to and from a string as its code
// points: a type over `int32` that is no type of C.
func (t Table) IsRune(x Type) bool {
	return t.OfC(x) == NotOfC && t.Under(x) == KindInt32
}

// SetUnsafe says which package of the program is `unsafe`.
func (t *Table) SetUnsafe(pkg int32) {
	t.unsafe = pkg + 1
}

// SetC says which package of the program is `c`.
func (t *Table) SetC(pkg int32) {
	t.ofC = pkg + 1
}

// SetNoShare says which type is the marker `unsafe.NoShare`.
func (t *Table) SetNoShare(x Type) { t.noShare = x }

// IsNoShare reports whether x is the marker `unsafe.NoShare`.
func (t Table) IsNoShare(x Type) bool { return x != Invalid && x == t.noShare }

// held returns the name package `unsafe` is written with in messages.
func (t Table) held() string {
	if t.unsafe > 0 && int(t.unsafe) <= len(t.shown) {
		return t.shown[t.unsafe-1]
	}
	return "unsafe"
}

// heldC returns the name package `c` is written with in messages.
func (t Table) heldC() string {
	if t.ofC > 0 && int(t.ofC) <= len(t.shown) {
		return t.shown[t.ofC-1]
	}
	return "c"
}

// Package returns the package that declares a named type, or -1 for a type that is
// predeclared or has no name.
func (t Table) Package(x Type) int32 {
	return t.types[x].pkg - 1
}

// declaring returns the package whose names a named type's methods are: the one that
// declares it, and the first package for a type that was given none.
func (t Table) declaring(x Type) int32 {
	if t.types[x].pkg == 0 {
		return 0
	}
	return t.types[x].pkg - 1
}

// New returns a table that holds the predeclared types.
func New() Table {
	t := Table{interned: map[string]Type{}, forwards: map[forwarded]int32{}, asking: map[int]bool{}, written: map[Type]writtenAs{}, mentioned: map[Type]bool{}, extents: map[laid]measured{}, waits: map[Type][]Type{}, over: map[Type][]Type{}, asks: map[Type][]Type{}, met: map[int]bool{}, steps: map[Type][]Step{}, reached: map[Type]bool{}, endless: map[Type]bool{}, led: map[ledBy]int{}, noted: map[Type]bool{}, most: MaxInstances, through: map[int]bool{}, circles: map[int]bool{}, readers: 1, circling: 1}
	for k := KindInvalid; k < kindBasicEnd; k++ {
		t.types = append(t.types, info{kind: k, methods: -1})
	}
	return t
}

func (t *Table) add(n info, key string) Type {
	if key != "" {
		if found, ok := t.interned[key]; ok {
			return found
		}
	}
	n.methods = -1
	t.types = append(t.types, n)
	index := Type(len(t.types) - 1)
	if key != "" {
		t.interned[key] = index
	}
	return index
}

func id(x Type) string {
	return strconv.Itoa(int(x))
}

// Array returns the type of arrays of the given length.
func (t *Table) Array(elem Type, length int64) Type {
	return t.add(info{kind: KindArray, elem: elem, length: length}, "["+strconv.FormatInt(length, 10)+"]"+id(elem))
}

// Slice returns the type of slices of an element type.
func (t *Table) Slice(elem Type) Type {
	return t.add(info{kind: KindSlice, elem: elem}, "[]"+id(elem))
}

// Map returns a map type.
func (t *Table) Map(key Type, value Type) Type {
	return t.add(info{kind: KindMap, key: key, elem: value}, "map["+id(key)+"]"+id(value))
}

// Struct returns the struct type with the given fields.
func (t *Table) Struct(fields []Field) Type {
	return t.fielded(fields, false, false, false)
}

// ViewStruct returns the type of a `view struct` with the given fields.
func (t *Table) ViewStruct(fields []Field) Type {
	return t.fielded(fields, true, false, false)
}

// Filled returns the type of a struct with the fields of x, one of a single integer, whose value
// the package that declares it never makes 0. It has no zero value, and an optional of it takes no
// more room than it does: 0 stands for none (see Null). `arena.Ref` is one.
func (t *Table) Filled(x Type) Type {
	n := t.types[t.Underlying(x)]
	if n.kind != KindStruct || n.count != 1 || n.view || n.cell || !t.IsInteger(t.fields[n.first].Type) {
		return x
	}
	return t.fielded([]Field{t.fields[n.first]}, false, true, false)
}

// Partial returns the type of a struct with the fields of x that holds more than they show: a struct of C
// with a field that comeback has no type for, or a union. Two values of it are not compared, since what is
// not seen may differ.
func (t *Table) Partial(x Type) Type {
	n := t.types[t.Underlying(x)]
	if n.kind != KindStruct || n.view || n.cell || n.filled {
		return x
	}
	fields := []Field{}
	for i := 0; i < int(n.count); i++ {
		fields = append(fields, t.fields[int(n.first)+i])
	}
	return t.fielded(fields, false, false, true)
}

// IsPartial reports whether x is a struct that holds more than its fields show, or a type declared over one.
func (t Table) IsPartial(x Type) bool {
	return x != Invalid && t.types[t.Underlying(x)].partial
}

// IsFilled reports whether x is a struct of an integer that is never 0, or a type declared over one.
func (t Table) IsFilled(x Type) bool {
	return x != Invalid && t.types[t.Underlying(x)].filled
}

func (t *Table) fielded(fields []Field, view bool, filled bool, partial bool) Type {
	key := fieldsKey(fields, view)
	if filled {
		key = "filled " + key
	}
	if partial {
		key = "partial " + key
	}
	if found, ok := t.interned[key]; ok {
		return found
	}
	first := int32(len(t.fields))
	t.fields = append(t.fields, fields...)
	return t.add(info{kind: KindStruct, first: first, count: int32(len(fields)), view: view, filled: filled, partial: partial}, key)
}

// fieldsKey returns what tells a struct type from every other: its fields.
func fieldsKey(fields []Field, view bool) string {
	var key strings.Builder
	key.WriteString("struct{")
	if view {
		key.WriteString("view;")
	}
	for _, f := range fields {
		if f.Embedded {
			key.WriteString("!")
		}
		key.WriteString(f.Name + owner(f.Name, f.Pkg) + " " + id(f.Type))
		if view {
			key.WriteString(" by " + id(f.By))
		}
		if f.Sink {
			key.WriteString(" sink")
		}
		key.WriteString(";")
	}
	key.WriteString("}")
	return key.String()
}

func (t *Table) list(prefix string, elems []Type, suffix string, n info) Type {
	var key strings.Builder
	key.WriteString(prefix)
	for _, e := range elems {
		key.WriteString(id(e) + ",")
	}
	key.WriteString(suffix)
	if found, ok := t.interned[key.String()]; ok {
		return found
	}
	n.first = int32(len(t.elems))
	n.count = int32(len(elems))
	t.elems = append(t.elems, elems...)
	return t.add(n, key.String())
}

// Tuple returns the type of a list of values: what a call with several results yields.
// The empty tuple is the type of a call that yields nothing.
func (t *Table) Tuple(elems []Type) Type {
	return t.list("(", elems, ")", info{kind: KindTuple})
}

// Func returns a function type. For a variadic function the type of the last parameter
// is the slice the function sees. results is a tuple. modes holds the mode of each
// parameter, or nothing when every parameter is in the default mode: the modes are part
// of the type, since they say what a call does to its arguments. wholes says which
// `inout` parameters are declared `inout var`, or is empty when none is: that is part
// of the type too, since it says what a caller may lend.
func (t *Table) Func(params []Type, modes []Mode, wholes []bool, variadic bool, results Type) Type {
	suffix := ")" + id(results)
	if variadic {
		suffix = "...)" + id(results)
	}
	plain := true
	for _, m := range modes {
		plain = plain && m == ModeDefault
	}
	whole := func(i int) bool {
		return i < len(wholes) && wholes[i] && modes[i] == ModeInout
	}
	if !plain {
		var marks strings.Builder
		marks.WriteString("|")
		for i, m := range modes {
			marks.WriteString(strconv.Itoa(int(m)))
			if whole(i) {
				marks.WriteString("v")
			}
		}
		suffix = marks.String() + suffix
	}
	before := len(t.types)
	n := info{kind: KindFunc, results: results, variadic: variadic, mfirst: -1}
	typ := t.list("func(", params, suffix, n)
	if !plain && int(typ) == before {
		t.types[typ].mfirst = int32(len(t.modes))
		t.modes = append(t.modes, modes...)
		for i := range modes {
			t.wholes = append(t.wholes, whole(i))
		}
	}
	return typ
}

// WithDots returns the type of a function of C that takes what the function type x says, and behind that any number
// of further arguments, of which nothing says what they are: `func(unsafe.Ptr[c.char], ...) c.int`. Only a `c.Func`
// has such a type for its signature.
func (t *Table) WithDots(x Type) Type {
	n := t.types[x]
	if n.kind != KindFunc || n.dots {
		return x
	}
	n.dots = true
	return t.add(n, "dots "+id(x))
}

// HasDots reports whether a function type is one of a function of C that takes any number of arguments.
func (t Table) HasDots(x Type) bool {
	return t.types[x].dots
}

// Mutating returns the type `mutating func(...)` of a function type: that of a function
// which may change what it captured, so that a call through a value of the type is a
// write of the place that holds the value. A function type without the word promises
// that a call changes nothing the function captured, and a call through it is a read.
// The two are different types that share their parameters and results.
func (t *Table) Mutating(x Type) Type {
	n := t.types[x]
	if n.kind != KindFunc || n.mutating {
		return x
	}
	n.mutating, n.plain = true, x
	return t.add(n, "mutating "+id(x))
}

// Once returns the type `once func(...)` of a function type: that of a function which is
// called at most once. A call uses a value of the type up, so the function may give away
// what it captured, and it may change that as a `mutating func` may: Mutating and
// IsMutating take it for one.
func (t *Table) Once(x Type) Type {
	n := t.types[x]
	if n.kind != KindFunc || n.once {
		return x
	}
	if n.mutating {
		x = n.plain
	}
	n.mutating, n.once, n.plain = true, true, x
	return t.add(n, "once "+id(x))
}

// marked returns the function type x, which has no word, with the word that n is written
// with.
func (t *Table) marked(n info, x Type) Type {
	switch {
	case n.once:
		return t.Once(x)
	case n.mutating:
		return t.Mutating(x)
	}
	return x
}

// Owning returns a function type without the mark of Borrowing: the type itself when it
// has none. For any other type it returns the type.
func (t Table) Owning(x Type) Type {
	if n := t.types[x]; n.kind == KindFunc && n.clause != 0 {
		return n.owning
	}
	return x
}

// Reading returns the function type x with some of its parameters marked as lent for
// reading only: a function of the type never calls what such a parameter holds. The
// mark has no spelling. It is what the type arguments of an instance make of a
// parameter that the template writes with a type parameter, `func(T)`, when T stands
// for a function type that may change what it captured: code that was checked for
// every T only reads the value, and an instance keeps that promise. A function type
// with the mark and the one without it are two types; a value of the first stands
// where the second is asked for (see Widens), and never the other way round.
func (t *Table) Reading(x Type, reads []bool) Type {
	n := t.types[x]
	some := false
	for i, r := range reads {
		some = some || (r && i < int(n.count))
	}
	if n.kind != KindFunc || !some {
		return x
	}
	if n.mutating {
		return t.marked(n, t.Reading(n.plain, reads))
	}
	var key strings.Builder
	key.WriteString("reads ")
	for i := 0; i < int(n.count); i++ {
		if i < len(reads) && reads[i] {
			key.WriteString("r")
		} else {
			key.WriteString("-")
		}
	}
	before := len(t.types)
	n.reads = int32(len(t.reads)) + 1
	typ := t.add(n, key.String()+" "+id(x))
	if int(typ) == before {
		for i := 0; i < int(n.count); i++ {
			t.reads = append(t.reads, i < len(reads) && reads[i])
		}
	}
	return typ
}

// ReadsApart reports whether a function type x and the function type y that is
// expected of it differ in nothing but which parameters are lent for reading only, and
// returns the first parameter that only the second one marks so, or -1. What stands
// for y without being y is seen through: a function for an optional of a function, and
// a function that promises for one that may change what it captured.
func (t Table) ReadsApart(x Type, y Type) (int, bool) {
	a, b := t.Underlying(x), t.Underlying(y)
	if t.Kind(b) == KindOptional {
		b = t.Underlying(t.Elem(b))
		if t.Kind(a) == KindOptional {
			a = t.Underlying(t.Elem(a))
		}
	}
	if t.Kind(a) != KindFunc || t.Kind(b) != KindFunc {
		return -1, false
	}
	if t.types[b].mutating {
		a, b = t.Promising(a), t.Promising(b)
	}
	if a == b || t.types[a].mutating != t.types[b].mutating || !t.SameLending(a, b) {
		return -1, false
	}
	if t.Count(a) != t.Count(b) || t.Variadic(a) != t.Variadic(b) || t.Results(a) != t.Results(b) {
		return -1, false
	}
	first := -1
	for i := 0; i < t.Count(a); i++ {
		if t.At(a, i) != t.At(b, i) || t.ParamMode(a, i) != t.ParamMode(b, i) || t.ParamWhole(a, i) != t.ParamWhole(b, i) {
			return -1, false
		}
		if first < 0 && t.ParamReads(b, i) && !t.ParamReads(a, i) {
			first = i
		}
	}
	return first, true
}

// ParamReads reports whether one parameter of a function type is lent for reading
// only: see Reading.
func (t Table) ParamReads(x Type, i int) bool {
	n := t.types[x]
	if n.kind != KindFunc || n.reads == 0 {
		return false
	}
	return t.reads[int(n.reads)-1+i]
}

// HoldsReading reports whether a type without a name is, or is made with, a function
// type that carries the mark of Reading on a parameter. Two types that are written
// alike may differ in nothing else, and a message about them says so.
func (t Table) HoldsReading(x Type) bool {
	return t.holdsReading(x, 0)
}

func (t Table) holdsReading(x Type, depth int) bool {
	if x == Invalid || depth > 32 {
		return false
	}
	n := t.types[x]
	switch n.kind {
	case KindArray, KindSlice, KindPointer, KindShared, KindChan, KindOptional, KindRaw, KindBorrow:
		return t.holdsReading(n.elem, depth+1)
	case KindMap, KindResult:
		return t.holdsReading(n.elem, depth+1) || t.holdsReading(n.key, depth+1)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.holdsReading(t.elems[int(n.first)+i], depth+1) {
				return true
			}
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if t.holdsReading(t.fields[int(n.first)+i].Type, depth+1) {
				return true
			}
		}
	case KindNamed:
		// An instance is told from another by its type arguments, marks included.
		if n.origin == Invalid {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if t.holdsReading(t.elems[int(n.first)+i], depth+1) {
				return true
			}
		}
	case KindFunc:
		if n.mutating {
			return t.holdsReading(n.plain, depth+1)
		}
		for i := 0; i < int(n.count); i++ {
			if t.ParamReads(x, i) || t.holdsReading(t.elems[int(n.first)+i], depth+1) {
				return true
			}
		}
		return t.holdsReading(n.results, depth+1)
	}
	return false
}

// IsMutating reports whether a type is a function type written `mutating func` or
// `once func`, or a declared type over one.
func (t Table) IsMutating(x Type) bool {
	n := t.types[t.Underlying(x)]
	return n.kind == KindFunc && n.mutating
}

// IsOnce reports whether a type is a function type written `once func`, or a declared type
// over one.
func (t Table) IsOnce(x Type) bool {
	n := t.types[t.Underlying(x)]
	return n.kind == KindFunc && n.once
}

// HoldsMutating reports whether a type is a `mutating func` type or an optional of one:
// the types whose values a call is lent in order to call the function, which may
// change what it captured.
//
// So is a type parameter with no one underlying type where every type of its set holds
// a `mutating func` of one form, all of them at the top or all in an optional, as
// `F Tock? | Tick?` does for two types declared as `mutating func() int`. A conversion
// shows such a value as the function it holds, so whoever lends it lends it to be
// called. Two forms in one set have no such conversion: the value is read and never
// called.
func (t Table) HoldsMutating(x Type) bool {
	form, _ := t.heldFunc(x, true, false)
	return form != Invalid
}

// LendsMutating reports whether a value of type v that is lent to a parameter of type
// target hands the parameter the `mutating func` it holds where it stands: both hold one
// (see HoldsMutating), and nothing is wrapped on the way. A function that is wrapped into
// an optional for the parameter is lent inside that or moved into it, which is asked where
// the argument is passed.
func (t Table) LendsMutating(v Type, target Type) bool {
	from, inside := t.heldFunc(v, true, false)
	to, optional := t.heldFunc(target, true, false)
	return from != Invalid && to != Invalid && (inside || !optional)
}

// heldFunc returns the `mutating func` type without a name that every value of type x
// is or, with optional set, may hold in one optional and no more, and whether it is
// held in one. It returns the invalid type where x holds no such function, or where the
// types of a type parameter hold functions of different forms. A type of a set is looked
// at the same way, so the answer holds where the set names type parameters again, as
// `F G? | H?` does for `G Tock | CkM`. compared says that the form is compared with that of
// another type.
func (t Table) heldFunc(x Type, optional bool, compared bool) (form Type, inside bool) {
	if compared && t.doubts(x) {
		return Invalid, false
	}
	u := t.Underlying(x)
	switch {
	case t.IsMutating(u):
		return u, false
	case t.types[u].kind == KindOptional && optional:
		form, _ = t.heldFunc(t.Elem(u), false, compared)
		return form, form != Invalid
	case t.types[u].kind != KindParam || t.types[u].noForm:
		return Invalid, false
	}
	if t.hears {
		t.through[int(u)*2+1] = true
	}
	set, _ := t.StandsFor(u)
	for i, each := range set {
		f, in := t.heldFunc(each, optional, compared || len(set) > 1)
		if f == Invalid || i > 0 && (f != form || in != inside) {
			return Invalid, false
		}
		form, inside = f, in
	}
	return form, inside
}

// Promising returns a function type without the word `mutating` or `once`: the type itself when
// it has none. For any other type it returns the type.
func (t Table) Promising(x Type) Type {
	if n := t.types[x]; n.kind == KindFunc && n.mutating {
		return n.plain
	}
	return x
}

// ParamWhole reports whether one parameter of a function type is declared `inout var`.
func (t Table) ParamWhole(x Type, i int) bool {
	n := t.types[x]
	if n.kind != KindFunc || n.mfirst < 0 {
		return false
	}
	return t.wholes[int(n.mfirst)+i]
}

// ParamMode returns the mode of one parameter of a function type.
func (t Table) ParamMode(x Type, i int) Mode {
	n := t.types[x]
	if n.kind != KindFunc || n.mfirst < 0 {
		return ModeDefault
	}
	return t.modes[int(n.mfirst)+i]
}

// Borrow returns the type of a borrow of a T. With writes set the place that is borrowed
// may be written through it. A borrow is the address of the place, unless bits is set: it is
// then a window, which holds what a slice is made of. That leads to the same elements, and
// the place that the slice itself was read from is not reached.
func (t *Table) Borrow(elem Type, writes bool, bits bool) Type {
	key := "&"
	if writes {
		key += "inout "
	}
	if bits {
		key += "bits "
	}
	return t.add(info{kind: KindBorrow, elem: elem, writes: writes, bits: bits}, key+id(elem))
}

// IsView reports whether x is a `view struct`.
func (t Table) IsView(x Type) bool {
	return x != Invalid && t.types[t.Underlying(x)].view
}

// Lent reports whether a field of a `view struct` borrows what it is given: the type that it
// is declared with is no copy type, and the field is not marked `sink`. A type parameter is
// asked for what it may stand for, so every instance of the view has the same answer.
func (t Table) Lent(f Field) bool {
	return f.By != Invalid && !f.Sink && !t.IsCopy(f.By)
}

// LentBits reports whether such a field holds the bits of what it borrows, and not its
// address: it is declared as a slice, of which it holds a window, or as a map. A type
// parameter stands for the place itself, whatever the type argument is.
func (t Table) LentBits(f Field) bool {
	return t.Lent(f) && (t.Under(f.By) == KindSlice || t.Under(f.By) == KindMap)
}

// apart reports whether what a field is given lies outside the struct: the field borrows it.
func (t Table) apart(f Field) bool {
	return f.By != Invalid && t.Lent(f)
}

// Writes reports whether x is a borrow that is written through.
func (t Table) Writes(x Type) bool {
	return t.types[x].kind == KindBorrow && t.types[x].writes
}

// HoldsBits reports whether x is a borrow that is a window: it holds the bits of a slice, or
// of a map.
func (t Table) HoldsBits(x Type) bool {
	return t.types[x].kind == KindBorrow && t.types[x].bits
}

// HoldsBorrow reports whether a value of x may hold a borrow: x is one, or a `view struct`,
// or an optional, an array, a slice, a result or a tuple that may hold one. No other type is
// made of one that does.
func (t Table) HoldsBorrow(x Type) bool {
	for steps := 0; steps < 8; steps++ {
		n := t.types[t.Underlying(x)]
		switch n.kind {
		case KindBorrow:
			return true
		case KindStruct:
			return n.view
		case KindOptional, KindArray, KindSlice:
			x = n.elem
		case KindResult, KindTuple:
			return t.holdsBorrow(x, map[Type]bool{})
		default:
			return false
		}
	}
	return t.holdsBorrow(x, map[Type]bool{})
}

// holdsBorrow is HoldsBorrow for a type that others hold: seen has the types that were looked
// into, since a slice may be one of itself.
func (t Table) holdsBorrow(x Type, seen map[Type]bool) bool {
	u := t.Underlying(x)
	if seen[u] {
		return false
	}
	n := t.types[u]
	switch n.kind {
	case KindBorrow:
		return true
	case KindStruct:
		return n.view
	case KindOptional, KindArray, KindSlice:
		seen[u] = true
		return t.holdsBorrow(n.elem, seen)
	case KindResult:
		seen[u] = true
		return t.holdsBorrow(n.elem, seen) || t.holdsBorrow(n.key, seen)
	case KindTuple:
		seen[u] = true
		for i := 0; i < int(n.count); i++ {
			if t.holdsBorrow(t.elems[int(n.first)+i], seen) {
				return true
			}
		}
	}
	return false
}

// MayLend reports whether what a value of x borrows may have a view of the type to in it, as the list of a view does that is
// a `[]Row` for a `Row`, and not the bytes that a view reads. With lent it is asked of the value itself as well. With Invalid
// it is asked of any view, and for a slice of its elements, which a window is of.
func (t Table) MayLend(x Type, to Type, lent bool) bool {
	for to != Invalid && t.Under(to) == KindSlice {
		to = t.Elem(t.Underlying(to))
	}
	return t.mayLend(x, to, lent, map[Type]bool{})
}

// mayLend is MayLend with the types that were met on the way, once for each of the two questions.
func (t Table) mayLend(x Type, to Type, lent bool, seen map[Type]bool) bool {
	u := t.Underlying(x)
	if lent && (to == Invalid && t.HoldsBorrow(u) || to != Invalid && u == t.Underlying(to)) {
		return true
	}
	if seen[u] || !t.HoldsBorrow(u) {
		return false
	}
	seen[u] = true
	switch t.Kind(u) {
	case KindBorrow:
		if !lent {
			seen = map[Type]bool{}
		}
		return t.mayLend(t.Elem(u), to, true, seen)
	case KindOptional, KindArray, KindSlice:
		return t.mayLend(t.Elem(u), to, lent, seen)
	case KindStruct:
		for i := 0; i < t.NumFields(u); i++ {
			f, met := t.Field(u, i), seen
			if t.Lent(f) && !lent {
				met = map[Type]bool{}
			}
			if t.mayLend(f.Type, to, lent || t.Lent(f), met) {
				return true
			}
		}
		return false
	}
	return true
}

// IsBorrow reports whether x is a borrow, or an optional or a result of one: what a function
// that lends its caller a place yields. A view, which holds borrows, is a value like another.
func (t Table) IsBorrow(x Type) bool {
	return t.Borrowed(x) != Invalid
}

// Borrowed returns the borrow that a value of x is or may hold, as an optional or a result
// does, and Invalid for a value that holds none, or one in a view.
func (t Table) Borrowed(x Type) Type {
	for t.types[x].kind == KindOptional || t.types[x].kind == KindResult {
		x = t.types[x].elem
	}
	if t.types[x].kind == KindBorrow {
		return x
	}
	return Invalid
}

// BorrowsOf returns every borrow that a value of x is or may hold, as an optional, a result
// and the results of a function that can fail do, but for those in a view.
func (t Table) BorrowsOf(x Type) []Type {
	list := []Type{}
	switch n := t.types[x]; n.kind {
	case KindBorrow:
		list = append(list, x)
	case KindOptional, KindResult:
		return t.BorrowsOf(n.elem)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			more := t.BorrowsOf(t.elems[int(n.first)+i])
			list = append(list, more...)
		}
	}
	return list
}

// LentToWrite reports whether a value of x holds such a borrow that is written through.
func (t Table) LentToWrite(x Type) bool {
	for _, b := range t.BorrowsOf(x) {
		if t.Writes(b) {
			return true
		}
	}
	return false
}

// Null reports whether x is an optional of what is never 0: an address, as a pointer, a shared
// value, a channel or a borrow is, or a struct of an integer that is never 0 (see Filled). The null pointer,
// or the number 0, stands for none then, and the optional is as large as what it holds.
func (t Table) Null(x Type) bool {
	n := t.types[t.Underlying(x)]
	if n.kind != KindOptional {
		return false
	}
	held := t.Underlying(n.elem)
	switch t.types[held].kind {
	case KindPointer, KindShared, KindChan:
		return true
	case KindBorrow:
		return !t.types[held].bits
	case KindStruct:
		return t.types[held].filled
	}
	return false
}

// Pointer returns the type `*T`: the one owner of a T that lives on the heap.
func (t *Table) Pointer(elem Type) Type {
	return t.add(info{kind: KindPointer, elem: elem}, "*"+id(elem))
}

// Shared returns the type `shared T`: one of the owners of a T that lives on the heap.
func (t *Table) Shared(elem Type) Type {
	return t.add(info{kind: KindShared, elem: elem}, "shared"+id(elem))
}

// Chan returns the type of a channel of values of type elem: `chan T`, `chan<- T` or
// `<-chan T`.
func (t *Table) Chan(elem Type, dir ChanDir) Type {
	return t.add(info{kind: KindChan, elem: elem, dir: dir}, "chan"+strconv.Itoa(int(dir))+" "+id(elem))
}

// IsChan reports whether x is a channel type, or a type declared as one.
func (t Table) IsChan(x Type) bool {
	return x != Invalid && t.Under(x) == KindChan
}

// ChanDir returns what a channel type lets a program do.
func (t Table) ChanDir(x Type) ChanDir {
	return t.types[t.Underlying(x)].dir
}

// Points reports whether x is an owning pointer or a shared value: what it owns lies on the
// heap, and a field, a method and `*x` lead through it.
func (t Table) Points(x Type) bool {
	return x != Invalid && (t.Under(x) == KindPointer || t.Under(x) == KindShared)
}

// IsShared reports whether x is `shared T`, or a type declared as one.
func (t Table) IsShared(x Type) bool {
	return x != Invalid && t.Under(x) == KindShared
}

// Raw returns the raw pointer type `unsafe.Ptr[T]`, and `unsafe.Pointer` for the
// element Invalid: the address of storage that the compiler knows nothing more of.
func (t *Table) Raw(elem Type) Type {
	return t.add(info{kind: KindRaw, elem: elem}, "raw"+id(elem))
}

// CFunc returns the type `c.Func[F]`: the address of a function of C that takes and returns
// what the function type sig says. It is a raw pointer, so it is copied, compared and passed
// as one, and nothing is read or written through it: it is called.
func (t *Table) CFunc(sig Type) Type {
	return t.add(info{kind: KindRaw, elem: sig, code: true}, "code"+id(sig))
}

// IsCFunc reports whether x is a `c.Func[F]`, or a type declared as one.
func (t Table) IsCFunc(x Type) bool {
	return x != Invalid && t.types[t.Underlying(x)].code
}

// CSignature returns the function type F of a `c.Func[F]`, and Invalid for any other type.
func (t Table) CSignature(x Type) Type {
	if !t.IsCFunc(x) {
		return Invalid
	}
	return t.types[t.Underlying(x)].elem
}

// Cell returns the type `unsafe.Cell[T]`: storage for one T that may be written while
// it is lent for reading. In the table it is a struct of one field, which no program
// can name, so it has the layout, the zero value and the cleanup of a T with no rule
// of its own; what sets it apart is that nothing in safe code reaches the field.
func (t *Table) Cell(elem Type) Type {
	key := "cell" + id(elem)
	if found, ok := t.interned[key]; ok {
		return found
	}
	first := int32(len(t.fields))
	t.fields = append(t.fields, Field{Type: elem})
	return t.add(info{kind: KindStruct, first: first, count: 1, cell: true}, key)
}

// Room returns the type `unsafe.Room[T]`: a cell that may hold nothing. It has the layout of a T
// and starts as zero bytes, whatever T is, and it is never freed by itself: only the code that
// fills it knows whether there is a T in it.
func (t *Table) Room(elem Type) Type {
	key := "room" + id(elem)
	if found, ok := t.interned[key]; ok {
		return found
	}
	first := int32(len(t.fields))
	t.fields = append(t.fields, Field{Type: elem})
	return t.add(info{kind: KindStruct, first: first, count: 1, cell: true, room: true}, key)
}

// IsRoom reports whether x is an `unsafe.Room[T]`, or a type defined over one. Each is a cell.
func (t Table) IsRoom(x Type) bool {
	return x != Invalid && t.types[t.Underlying(x)].room
}

// CellElem returns the type that a cell holds: the T of `unsafe.Cell[T]`.
func (t Table) CellElem(x Type) Type {
	if !t.IsCell(x) {
		return Invalid
	}
	return t.fields[t.types[t.Underlying(x)].first].Type
}

// IsCell reports whether x is an `unsafe.Cell[T]`, or a type defined over one.
func (t Table) IsCell(x Type) bool {
	return x != Invalid && t.types[t.Underlying(x)].cell
}

// MayHoldString reports whether a string may lie in a value of a type, or behind it, where a
// function that is lent the value could find it: also where the type does not say so, as in an
// interface value.
func (t Table) MayHoldString(x Type) bool {
	return t.leadsTo(x, map[Type]bool{}, func(at Type) bool {
		switch t.Under(at) {
		case KindBool, KindEnum, KindSlice, KindArray, KindOptional, KindPointer, KindShared, KindMap, KindStruct:
			return false
		}
		return !t.IsNumeric(at)
	})
}

// LeadsOut reports whether a function that is lent a value of a type for reading may change
// something through it, or reach something that lies outside of it: a function value, a shared
// value, a channel, a raw pointer or a cell lies in it or behind it, or its type does not say
// what does.
func (t Table) LeadsOut(x Type) bool {
	return t.leadsOut(x, map[Type]bool{})
}

func (t Table) leadsOut(x Type, seen map[Type]bool) bool {
	if x == Invalid {
		return true
	}
	return t.leadsTo(x, seen, func(at Type) bool {
		switch t.Under(at) {
		case KindFunc, KindShared, KindChan, KindRaw:
			return true
		case KindParam:
			set, known := t.StandsFor(at)
			for _, each := range set {
				if t.leadsOut(each, seen) {
					return true
				}
			}
			return !known
		case KindInterface:
			for i := 0; i < t.NumMembers(at); i++ {
				if t.leadsOut(t.Member(at, i), seen) {
					return true
				}
			}
			return t.NumMembers(at) == 0
		}
		return t.IsCell(at)
	})
}

// HoldsBytes reports whether a slice of bytes lies in a value of a type, or behind it.
func (t Table) HoldsBytes(x Type) bool {
	return t.leadsTo(x, map[Type]bool{}, func(at Type) bool {
		return t.Under(at) == KindSlice && t.Underlying(t.Elem(t.Underlying(at))) == Uint8
	})
}

// HoldsFunc reports whether a function value, or an interface value that may be one, lies in a value of
// a type, or behind it.
func (t Table) HoldsFunc(x Type) bool {
	return t.leadsTo(x, map[Type]bool{}, func(at Type) bool {
		return t.Under(at) == KindFunc || t.Under(at) == KindInterface
	})
}

// leadsTo reports whether a value of a type is one that is asked for, or has one in it or
// behind it: in a field, an element, or what a pointer leads to. The keys of a map are left
// out, since a map lends none.
func (t Table) leadsTo(x Type, seen map[Type]bool, asked func(at Type) bool) bool {
	if seen[x] {
		return false
	}
	seen[x] = true
	if asked(x) {
		return true
	}
	switch t.Under(x) {
	case KindSlice, KindArray, KindOptional, KindPointer, KindShared, KindMap:
		return t.leadsTo(t.Elem(t.Underlying(x)), seen, asked)
	case KindResult:
		return t.leadsTo(t.Elem(t.Underlying(x)), seen, asked) || t.leadsTo(t.Err(t.Underlying(x)), seen, asked)
	case KindTuple:
		for i := 0; i < t.Count(x); i++ {
			if t.leadsTo(t.At(x, i), seen, asked) {
				return true
			}
		}
	case KindStruct:
		for i := 0; i < t.NumFields(t.Underlying(x)); i++ {
			if t.leadsTo(t.Field(t.Underlying(x), i).Type, seen, asked) {
				return true
			}
		}
	}
	return false
}

// HoldsCell reports whether a value of x holds a cell in its own bytes: it is one, or
// a struct, an array, a tuple, an optional, a result or a union that holds one. What a
// value reaches through a slice, a map or a pointer lies elsewhere and does not count,
// and neither does what an interface value without members holds, which lies in a box
// when it holds a cell.
//
// The bytes of such a value are never copied while the value is lent: a copy would be
// a second cell, and what is written through one would not be seen through the other.
func (t Table) HoldsCell(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.holdsCell(x)
}

func (t Table) holdsCell(x Type) bool {
	if x == Invalid {
		return false
	}
	if t.types[x].kind == KindParam && t.grants(x, ConsCopyable) {
		return false
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindParam:
		return !t.grants(u, ConsCopyable) && t.some(u, propHoldsCell)
	case KindArray:
		return n.length > 0 && t.holdsCell(n.elem)
	case KindOptional:
		return t.holdsCell(n.elem)
	case KindResult:
		return t.holdsCell(n.elem) || t.holdsCell(n.key)
	case KindInterface, KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.holdsCell(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindStruct:
		if n.cell {
			return true
		}
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) && t.holdsCell(f.Type) {
				return true
			}
		}
	}
	return false
}

// HoldsArray reports whether a value of x has an array with elements inside of it, and not behind a pointer
// or in a slice: whoever has a window of such an array refers to a part of the value itself.
func (t Table) HoldsArray(x Type) bool {
	if x == Invalid || t.comesBack(x) {
		return false
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindArray:
		return n.length > 0
	case KindOptional:
		return t.HoldsArray(n.elem)
	case KindResult:
		return t.HoldsArray(n.elem) || t.HoldsArray(n.key)
	case KindInterface, KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.HoldsArray(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) && t.HoldsArray(f.Type) {
				return true
			}
		}
	}
	return false
}

// IsRaw reports whether x is a raw pointer type, typed or not, a `c.Func[F]` included.
func (t Table) IsRaw(x Type) bool {
	return t.Under(x) == KindRaw
}

// IsRawTyped reports whether x is an `unsafe.Ptr[T]`: a raw pointer that says what it
// points at. What a `c.Func[F]` points at is code, which nothing reads or writes, so it is none.
func (t Table) IsRawTyped(x Type) bool {
	return t.Under(x) == KindRaw && t.types[t.Underlying(x)].elem != Invalid && !t.types[t.Underlying(x)].code
}

// Optional returns the type `T?`: a value of the element type, or nothing.
func (t *Table) Optional(elem Type) Type {
	return t.add(info{kind: KindOptional, elem: elem}, id(elem)+"?")
}

// Result returns the type `T ! E`: a value, or an error of type err. The value is one
// type, or a tuple: the empty tuple for `! E`, which succeeds without a value, and a
// tuple of several types for the results of a function declared `(A, B) ! E`.
func (t *Table) Result(value Type, err Type) Type {
	return t.add(info{kind: KindResult, elem: value, key: err}, id(value)+"!"+id(err))
}

// MaxMembers is how many members a union may list: a value keeps one byte to say
// which of them it holds.
const MaxMembers = 256

// Interface returns an interface type. methods are the methods it asks for, embedded
// interfaces included. members are the types of a closed union, in the order they are
// written; an interface with members is a value that holds exactly one of them. Two
// interfaces are identical when they ask for the same methods and list the same
// members, in any order.
func (t *Table) Interface(methods []IMethod, members []Type) Type {
	terms := []Term{}
	for _, m := range members {
		terms = append(terms, Term{Type: m})
	}
	return t.Constraint(methods, terms, 0)
}

// Enum adds what a closed enum is declared as: the integer type under it and its
// members, in the order they are written. Every call makes a type of its own, since two
// declarations are two enums however alike they are written.
func (t *Table) Enum(base Type, members []EnumMember) Type {
	n := info{kind: KindEnum, elem: base, first: int32(len(t.members)), count: int32(len(members))}
	t.members = append(t.members, members...)
	return t.add(n, "")
}

// SetEnumMembers gives a closed enum its members, once: the enum is made with none
// while its members are still being read, so that it is known as an enum to them.
func (t *Table) SetEnumMembers(x Type, members []EnumMember) {
	u := t.Underlying(x)
	t.types[u].first, t.types[u].count = int32(len(t.members)), int32(len(members))
	t.members = append(t.members, members...)
}

// IsEnum reports whether x is a closed enum.
func (t Table) IsEnum(x Type) bool {
	return x != Invalid && t.Under(x) == KindEnum
}

// EnumBase returns the integer type under a closed enum: the type its values are
// stored as, and the one `U(v)` yields without a change of width.
func (t Table) EnumBase(x Type) Type {
	return t.types[t.shaped(x)].elem
}

// EnumMembers returns the members of a closed enum, in the order they are written. The
// slice is the caller's own.
func (t Table) EnumMembers(x Type) []EnumMember {
	n := t.types[t.Underlying(x)]
	members := []EnumMember{}
	if n.kind != KindEnum {
		return members
	}
	for i := n.first; i < n.first+n.count; i++ {
		members = append(members, t.members[i])
	}
	return members
}

// EnumMemberOf returns the member of a closed enum that has a value, given as
// EnumMember.Value is.
func (t Table) EnumMemberOf(x Type, value int64) (EnumMember, bool) {
	for _, m := range t.EnumMembers(x) {
		if m.Value == value {
			return m, true
		}
	}
	return EnumMember{}, false
}

// Stored returns the type whose bits a value of x has: the integer type under a
// closed enum, and the underlying type of every other type. The parts of the compiler
// that lay values out and compare them ask it, so that a closed enum is a number only
// to them.
func (t Table) Stored(x Type) Type {
	u := t.Underlying(x)
	if t.types[u].kind == KindEnum {
		return t.Underlying(t.types[u].elem)
	}
	return u
}

// NewNamed adds a named type whose underlying type is not known yet. decl is the syntax
// node that declares it.
func (t *Table) NewNamed(name string, decl int32) Type {
	return t.add(info{kind: KindNamed, name: name, decl: decl}, "")
}

// SetUnderlying completes a named type, and makes what waited for it. The underlying type
// of a named type is never itself a named type: a type that is declared over one whose own
// is not known yet gets its own with that one. One that was refused stays what it is made
// of since then (see Endless).
func (t *Table) SetUnderlying(named Type, underlying Type) {
	if t.types[named].emptied {
		return
	}
	t.follow(named, underlying)
	t.types[named].draft = false
	t.give(named, underlying, left{})
	t.finish()
}

// SetDraft is SetUnderlying for a type whose declaration is read again: what was copied
// from an instance into it is not final. Which kind of type it is, is known.
func (t *Table) SetDraft(named Type, underlying Type) {
	if t.types[named].emptied {
		return
	}
	t.follow(named, underlying)
	t.types[named].draft = true
	t.give(named, underlying, left{open: true, terms: true})
	t.finish()
}

// AddMethod adds a method to a named type.
func (t *Table) AddMethod(named Type, m Method) {
	m.next = -1
	t.methods = append(t.methods, m)
	index := int32(len(t.methods) - 1)
	if t.types[named].methods < 0 {
		t.types[named].methods = index
	} else {
		last := t.types[named].methods
		for t.methods[last].next >= 0 {
			last = t.methods[last].next
		}
		t.methods[last].next = index
	}
}

// SetMethodSig gives a method of a named type its signature, which is known later than
// its name.
func (t *Table) SetMethodSig(named Type, name string, sig Type) {
	if t.types[named].kind != KindNamed {
		return
	}
	for i := t.types[named].methods; i >= 0; i = t.methods[i].next {
		if t.methods[i].Name == name {
			t.methods[i].Sig = sig
		}
	}
}

// NumTypes returns how many types the table holds: every Type below it is one of them.
func (t Table) NumTypes() int {
	return len(t.types)
}

// Methods returns the methods of a named type itself, in the order they were added.
//
// While the checker works, the methods of an instance are those of its declaration,
// each as it is declared: a lookup returns a method as the instance has it.
func (t Table) Methods(x Type) []Method {
	list := []Method{}
	if t.types[x].kind != KindNamed {
		return list
	}
	for i := t.types[t.declared(x)].methods; i >= 0; i = t.methods[i].next {
		if t.backend && t.methods[i].Own > 0 {
			// Only a name is left of it after the checker (see Backend).
			continue
		}
		list = append(list, t.methods[i])
	}
	if t.declared(x) != x {
		for i := t.types[x].methods; i >= 0; i = t.methods[i].next {
			if t.methods[i].One && !(t.backend && t.methods[i].Own > 0) {
				list = append(list, t.methods[i])
			}
		}
	}
	return list
}

// Kind returns the kind of a type itself: KindNamed for a named type.
func (t Table) Kind(x Type) Kind {
	return t.types[x].kind
}

// Underlying returns the underlying type: of a named type the type it was declared as,
// of any other type the type itself.
//
// A type parameter whose constraint gives every type of its set one underlying type has
// that type as its own: it then is to the rest of the compiler what a declared type over
// that type is, a slice where the set is made of types built as one slice. Any other
// type parameter is its own underlying type, of the kind KindParam.
func (t Table) Underlying(x Type) Type {
	switch t.types[x].kind {
	case KindNamed:
		if t.hears && t.types[x].elem == Invalid {
			t.met[int(x)] = true
		}
		return t.types[x].elem
	case KindParam:
		if core := t.Core(x); core != Invalid {
			return core
		}
	}
	return x
}

// Under returns the kind of the underlying type.
func (t Table) Under(x Type) Kind {
	return t.types[t.Underlying(x)].kind
}

// Elem returns the element type of an array, a slice or an optional, the value type
// of a map, the type of what a pointer owns, or of what goes through a channel.
func (t Table) Elem(x Type) Type {
	return t.types[t.shaped(x)].elem
}

// shaped returns the underlying type of x, and Invalid for a type parameter whose set
// has no one underlying type: such a type has no element, and what its entry holds in
// that place is its constraint.
func (t Table) shaped(x Type) Type {
	u := t.Underlying(x)
	if t.types[u].kind == KindParam {
		return Invalid
	}
	return u
}

// Value returns what a result type holds when it is not an error: one type, or a tuple.
func (t Table) Value(x Type) Type {
	return t.types[t.shaped(x)].elem
}

// Err returns the error type of a result type.
func (t Table) Err(x Type) Type {
	return t.types[t.Underlying(x)].key
}

// IsUnion reports whether x is a closed union: an interface that lists member types.
func (t Table) IsUnion(x Type) bool {
	n := t.types[t.Underlying(x)]
	return n.kind == KindInterface && n.count > 0
}

// NumMembers returns the number of member types of a union.
func (t Table) NumMembers(x Type) int {
	n := t.types[t.Underlying(x)]
	if n.kind != KindInterface {
		return 0
	}
	return int(n.count)
}

// Member returns one member type of a union. Its position is the tag of the member.
func (t Table) Member(x Type, i int) Type {
	return t.elems[int(t.types[t.Underlying(x)].first)+i]
}

// MemberIndex returns the position of a type among the members of a union, or -1.
func (t Table) MemberIndex(x Type, member Type) int {
	for i := 0; i < t.NumMembers(x); i++ {
		if t.Member(x, i) == member {
			return i
		}
	}
	return -1
}

// NumIMethods returns the number of methods an interface asks for.
func (t Table) NumIMethods(x Type) int {
	n := t.types[t.Underlying(x)]
	if n.kind != KindInterface {
		return 0
	}
	return int(n.mcount)
}

// IMethod returns one method an interface asks for. They are sorted by name, and the
// position of a method is its slot in every method table of the interface.
func (t Table) IMethod(x Type, i int) IMethod {
	return t.imethods[int(t.types[t.Underlying(x)].mfirst)+i]
}

// SetIMethodFunc gives method i of an interface type another declaration. Which
// declaration a method has is no part of what makes two interface types one type, so
// the type stays the type it was. The checker uses this for an interface type that
// type arguments made of one written with type parameters: its methods are declared
// nowhere with the types they have now.
func (t *Table) SetIMethodFunc(x Type, i int, fi int32) {
	n := t.types[t.Underlying(x)]
	if n.kind != KindInterface || i < 0 || i >= int(n.mcount) {
		return
	}
	t.imethods[int(n.mfirst)+i].Func = fi
}

// GrowsThrough returns the first method that an interface type lists as `inout var`,
// the one a value may be given another length through, and whether there is one.
func (t Table) GrowsThrough(x Type) (IMethod, bool) {
	for i := 0; i < t.NumIMethods(x); i++ {
		if m := t.IMethod(x, i); m.Whole {
			return m, true
		}
	}
	return IMethod{}, false
}

// IMethodIndex returns the position of a method among those an interface asks for, or
// -1. pkg is the package that writes the name, or asks for it: a name that is not
// exported is the name of one package.
func (t Table) IMethodIndex(x Type, name string, pkg int32) int {
	return t.imethodIndex(x, name, pkg)
}

// IMethodSpelled returns the position of the first method of that spelling among
// those an interface asks for, whichever package it belongs to, or -1.
func (t Table) IMethodSpelled(x Type, name string) int {
	return t.imethodIndex(x, name, bySpelling)
}

func (t Table) imethodIndex(x Type, name string, pkg int32) int {
	for i := 0; i < t.NumIMethods(x); i++ {
		if m := t.IMethod(x, i); m.Name == name && (pkg == bySpelling || Exported(name) || m.Pkg == pkg) {
			return i
		}
	}
	return -1
}

// IsInterface reports whether x is an interface type of any sort: a set of methods, a
// closed union, or both.
func (t Table) IsInterface(x Type) bool {
	return t.Under(x) == KindInterface
}

// IsDynamic reports whether x is an interface that lists no member types: a value of it
// holds a value of any type that has the methods, and says which when the program runs.
func (t Table) IsDynamic(x Type) bool {
	n := t.types[t.Underlying(x)]
	return n.kind == KindInterface && n.count == 0
}

// Key returns the key type of a map.
func (t Table) Key(x Type) Type {
	return t.types[t.Underlying(x)].key
}

// Len returns the length of an array type.
func (t Table) Len(x Type) int64 {
	return t.types[t.Underlying(x)].length
}

// NumFields returns the number of fields of a struct type.
func (t Table) NumFields(x Type) int {
	n := t.types[t.Underlying(x)]
	if n.kind != KindStruct {
		return 0
	}
	return int(n.count)
}

// Field returns one field of a struct type.
func (t Table) Field(x Type, i int) Field {
	return t.fields[int(t.types[t.Underlying(x)].first)+i]
}

// Count returns the number of types in a tuple, or of parameters of a function type.
func (t Table) Count(x Type) int {
	return int(t.types[x].count)
}

// At returns one type of a tuple, or one parameter type of a function type.
func (t Table) At(x Type, i int) Type {
	return t.elems[int(t.types[x].first)+i]
}

// Results returns the results of a function type, as a tuple.
func (t Table) Results(x Type) Type {
	return t.types[x].results
}

// Variadic reports whether a function type takes `...T` as its last parameter.
func (t Table) Variadic(x Type) bool {
	return t.types[x].variadic
}

// Name returns the name of a named type.
func (t Table) Name(x Type) string {
	return t.types[x].name
}

// Decl returns the syntax node that declares a named type.
func (t Table) Decl(x Type) int32 {
	return t.types[x].decl
}

// inner writes a type that stands inside another type. The postfix `?` and the `!` of a
// result apply to everything on their left, so there they take parentheses.
func (t Table) inner(x Type, brief bool) string {
	if k := t.types[x].kind; k == KindOptional || k == KindResult {
		return "(" + t.part(x, brief) + ")"
	}
	return t.part(x, brief)
}

// element writes the type of what a slice or an array holds.
func (t Table) element(x Type, brief bool) string {
	if k := t.types[x].kind; k == KindUint8 || k == KindInt32 {
		return t.basic(k, true)
	}
	return t.inner(x, brief)
}

// String returns a type as a program writes it, for messages. A type made of more than
// partsShown types is written with dots in place of all but the smallest of its parts.
func (t Table) String(x Type) string {
	return t.text(x, t.Parts(x) > partsShown)
}

// partsShown is how many types a type may be made of that a message writes out, and
// partShown how many a part of a larger one may be.
const partsShown, partShown = 200, 12

// part writes a type that x is made of, where brief says that x is not written out.
func (t Table) part(x Type, brief bool) string {
	if brief && t.Parts(x) > partShown {
		return "..."
	}
	return t.String(x)
}

// text writes a type: brief says to leave out its larger parts.
func (t Table) text(x Type, brief bool) string {
	n := t.types[x]
	switch n.kind {
	case KindArray:
		return "[" + strconv.FormatInt(n.length, 10) + "]" + t.element(n.elem, brief)
	case KindSlice:
		return "[]" + t.element(n.elem, brief)
	case KindMap:
		key := t.part(n.key, brief)
		if t.types[n.key].kind == KindResult {
			key = "(" + key + ")"
		}
		return "map[" + key + "]" + t.inner(n.elem, brief)
	case KindPointer:
		return "*" + t.inner(n.elem, brief)
	case KindShared:
		if t.types[n.elem].kind == KindFunc {
			return "shared (" + t.part(n.elem, brief) + ")"
		}
		return "shared " + t.inner(n.elem, brief)
	case KindChan:
		word := "chan "
		switch n.dir {
		case ChanSends:
			word = "chan<- "
		case ChanReceives:
			word = "<-chan "
		}
		if e := t.types[n.elem]; n.dir == ChanBoth && e.kind == KindChan && e.dir == ChanReceives {
			// `chan <-chan T` would be read as `chan<- chan T`.
			return word + "(" + t.part(n.elem, brief) + ")"
		}
		return word + t.inner(n.elem, brief)
	case KindBorrow:
		if n.writes {
			return "&inout " + t.part(n.elem, brief)
		}
		return "&" + t.inner(n.elem, brief)
	case KindEnum:
		parts := []string{}
		for _, m := range t.members[n.first : n.first+n.count] {
			parts = append(parts, m.Name)
		}
		return "enum " + basicNames[t.types[n.elem].kind] + " { " + strings.Join(parts, "; ") + " }"
	case KindRaw:
		if n.elem == Invalid {
			return t.held() + ".Pointer"
		}
		if n.code {
			return t.heldC() + ".Func[" + t.part(n.elem, brief) + "]"
		}
		return t.held() + ".Ptr[" + t.part(n.elem, brief) + "]"
	case KindOptional:
		// The signature of a function type takes what follows it, so a function that may
		// be missing is written in parentheses.
		if k := t.types[n.elem].kind; k == KindResult || k == KindFunc || k == KindChan && t.endsInFunc(n.elem) {
			return "(" + t.part(n.elem, brief) + ")?"
		}
		return t.part(n.elem, brief) + "?"
	case KindResult:
		err := t.part(n.key, brief)
		if t.types[n.key].kind == KindResult {
			err = "(" + err + ")"
		}
		switch {
		case t.types[n.elem].kind == KindTuple && t.types[n.elem].count == 0:
			return "! " + err
		case t.types[n.elem].kind == KindResult || t.types[n.elem].kind == KindFunc:
			return "(" + t.part(n.elem, brief) + ") ! " + err
		}
		return t.part(n.elem, brief) + " ! " + err
	case KindParam:
		for i, p := range t.shownFor {
			if p == x {
				return t.shownAs[i]
			}
		}
		return n.name
	case KindInterface:
		if n.count == 0 && n.mcount == 0 {
			switch n.cflags &^ ConsOnly {
			case 0:
				return "any"
			case ConsComparable:
				return "comparable"
			case ConsCopyable:
				return "copyable"
			case ConsCloneable:
				return "cloneable"
			case ConsReturnable:
				return "returnable"
			case ConsUnshared:
				return "unshared"
			}
		}
		parts := []string{}
		if n.cflags&ConsComparable != 0 {
			parts = append(parts, "comparable")
		}
		if n.cflags&ConsCopyable != 0 {
			parts = append(parts, "copyable")
		}
		if n.cflags&ConsCloneable != 0 {
			parts = append(parts, "cloneable")
		}
		if n.cflags&ConsUnshared != 0 {
			parts = append(parts, "unshared")
		}
		for i := 0; i < int(n.mcount); i++ {
			m := t.imethods[int(n.mfirst)+i]
			// What the interface grants the method is part of the type.
			mode := ""
			switch {
			case m.Mode == ModeSink:
				mode = "sink "
			case m.Mode == ModeInout && m.Whole:
				mode = "inout var "
			case m.Mode == ModeInout:
				mode = "inout "
			}
			parts = append(parts, mode+m.Name+strings.TrimPrefix(t.signature(m.Sig, brief, true, "receiver", Invalid), "func"))
		}
		if n.count > 0 {
			members := []string{}
			for i := 0; i < int(n.count); i++ {
				mark := ""
				if n.tildes != 0 && t.tildes[int(n.tildes)-1+i] {
					mark = "~"
				}
				members = append(members, mark+t.part(t.elems[int(n.first)+i], brief))
			}
			parts = append(parts, strings.Join(members, " | "))
		}
		return "interface{ " + strings.Join(parts, "; ") + " }"
	case KindStruct:
		if n.cell {
			name := ".Cell["
			if n.room {
				name = ".Room["
			}
			return t.held() + name + t.part(t.fields[n.first].Type, brief) + "]"
		}
		word := "struct"
		if n.view {
			word = "view struct"
		}
		if n.count == 0 {
			return word + "{}"
		}
		parts := []string{}
		for i := 0; i < int(n.count); i++ {
			f := t.fields[int(n.first)+i]
			if f.Embedded {
				parts = append(parts, t.part(f.Type, brief))
			} else if f.Sink {
				parts = append(parts, f.Name+" sink "+t.part(f.Type, brief))
			} else {
				parts = append(parts, f.Name+" "+t.part(f.Type, brief))
			}
		}
		return word + "{ " + strings.Join(parts, "; ") + " }"
	case KindNamed:
		name := n.name
		if n.written != "" {
			name = n.written
		}
		if n.origin != Invalid {
			args := []string{}
			for i := 0; i < int(n.count); i++ {
				args = append(args, t.part(t.elems[int(n.first)+i], brief))
			}
			name += "[" + strings.Join(args, ", ") + "]"
		}
		if n.stands != Invalid {
			// A stand in is written as its type parameter is, which has no package.
			return name
		}
		if at := int(n.pkg) - 1; at >= 0 && at != int(t.viewer) && at < len(t.shown) && t.shown[at] != "" {
			return t.shown[at] + "." + name
		}
		return name
	case KindTuple:
		parts := []string{}
		for i := 0; i < int(n.count); i++ {
			parts = append(parts, t.part(t.elems[int(n.first)+i], brief))
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case KindFunc:
		return t.signature(x, brief, false, "receiver", Invalid)
	}
	return t.basic(n.kind, false)
}

// signature writes a function type. With listed set it is that of a method which an interface
// lists, whose result may borrow from the value that the method is called on as well: for on and
// recv see clauseOn.
func (t Table) signature(x Type, brief bool, listed bool, on string, recv Type) string {
	n := t.types[x]
	// A mode follows a name, so a type that has one names its parameters `_`. So does
	// one with a clause, but for the parameter that the clause names.
	parts := []string{}
	clause, named := t.clauseOn(x, listed, on, recv), false
	for _, s := range t.Sources(x) {
		named = named || s.At >= 0 && clause != ""
	}
	for i := 0; i < int(n.count); i++ {
		p := t.elems[int(n.first)+i]
		lead, name := "", "_ "
		if called := t.namedParam(x, i); clause != "" && called != "" {
			name = called + " "
		}
		if n.mfirst >= 0 || named {
			lead = name
		}
		if n.mfirst >= 0 {
			switch t.modes[int(n.mfirst)+i] {
			case ModeInout:
				lead = name + "inout "
				if t.wholes[int(n.mfirst)+i] {
					lead = name + "inout var "
				}
			case ModeSink:
				lead = name + "sink "
			}
		}
		if n.variadic && i == int(n.count)-1 {
			parts = append(parts, lead+"..."+t.part(t.Elem(p), brief))
		} else {
			parts = append(parts, lead+t.part(p, brief))
		}
	}
	if n.dots {
		parts = append(parts, "...")
	}
	text := "func(" + strings.Join(parts, ", ") + ")"
	switch {
	case n.once:
		text = "once " + text
	case n.mutating:
		text = "mutating " + text
	}
	if clause != "" && t.ClauseEach(x) {
		return text + " " + t.resultsEach(x, brief, on, recv)
	}
	switch t.Count(n.results) {
	case 0:
	case 1:
		result := t.At(n.results, 0)
		if clause != "" && t.endsInFunc(result) {
			text += " (" + t.part(result, brief) + ")"
			break
		}
		text += " " + t.part(result, brief)
	default:
		text += " " + t.part(n.results, brief)
	}
	return text + clause
}

// resultsEach writes the results of a function type with a clause behind each that borrows:
// `([]byte from p, []int) ! Missing`.
func (t Table) resultsEach(x Type, brief bool, on string, recv Type) string {
	parts := []string{}
	for i, r := range t.DeclaredResults(x) {
		text := t.part(r, brief)
		if from := t.sourcesText(x, i, on, recv); from != "" && (t.Lends(x, i) != 0 || t.HoldsBorrow(r)) {
			if t.endsInFunc(r) {
				text = "(" + text + ")"
			}
			text += from
		}
		parts = append(parts, text)
	}
	text := "(" + strings.Join(parts, ", ") + ")"
	if whole := t.At(t.types[x].results, 0); t.Kind(whole) == KindResult {
		err := t.part(t.Err(whole), brief)
		if t.Kind(t.Err(whole)) == KindResult {
			err = "(" + err + ")"
		}
		text += " ! " + err
	}
	return text
}

// Listed writes a method as an interface lists it, without its mode: `At(int) Row from receiver`.
func (t Table) Listed(name string, sig Type) string {
	return t.ListedOn(name, sig, "receiver", Invalid)
}

// ListedOn writes the same for a method that is declared on the type recv, whose receiver has the
// name on: `At(int) Row from r.rows`.
func (t Table) ListedOn(name string, sig Type, on string, recv Type) string {
	return name + strings.TrimPrefix(t.signature(sig, false, true, on, recv), "func")
}

// endsInFunc reports whether the text of a type ends in a function type, which would take a
// `from` clause that stands behind it for its own.
func (t Table) endsInFunc(x Type) bool {
	switch t.Kind(x) {
	case KindFunc:
		return true
	case KindSlice, KindArray, KindPointer, KindMap, KindChan:
		return t.endsInFunc(t.Elem(x))
	}
	return false
}

// ---- Predicates. Each looks at the underlying type.

// IsUntyped reports whether x is the type of an untyped constant.
func (t Table) IsUntyped(x Type) bool {
	return x >= UntypedBool && x <= UntypedNull
}

// IsDefined reports whether x has a name of its own: a predeclared type, a declared one
// or a type parameter. Go's assignability rule turns on this.
func (t Table) IsDefined(x Type) bool {
	k := t.types[x].kind
	return k == KindNamed || k == KindParam || (x >= Bool && x <= String)
}

// IsBoolean reports whether x is a boolean type, typed or untyped.
func (t Table) IsBoolean(x Type) bool {
	k := t.Under(x)
	if k == KindParam {
		return t.every(t.Underlying(x), propBoolean)
	}
	return k == KindBool || k == KindUntypedBool
}

// IsInteger reports whether x is an integer type, typed or untyped.
//
// A type parameter is one when every type of its set is: the same holds for the
// questions that follow, each of which an operator asks before it is applied.
func (t Table) IsInteger(x Type) bool {
	k := t.Under(x)
	if k == KindParam {
		return t.every(t.Underlying(x), propInteger)
	}
	return (k >= KindInt && k <= KindUintptr) || k == KindUntypedInt || k == KindUntypedRune
}

// IsUnsigned reports whether x is an unsigned integer type.
func (t Table) IsUnsigned(x Type) bool {
	k := t.Under(x)
	if k == KindParam {
		return t.every(t.Underlying(x), propUnsigned)
	}
	return k >= KindUint && k <= KindUintptr
}

// IsFloat reports whether x is a floating point type, typed or untyped.
func (t Table) IsFloat(x Type) bool {
	k := t.Under(x)
	if k == KindParam {
		return t.every(t.Underlying(x), propFloat)
	}
	return k == KindFloat32 || k == KindFloat64 || k == KindUntypedFloat
}

// refersTo reports whether a view may refer to the place of a value of a kind of type, and
// not only to what the value has elsewhere: a field that borrows holds the address of such a
// place. The field of a slice holds a window, and refers to the elements. With a type in place
// of Invalid the place has that one, or one declared over the same. seen has the types that were
// looked into.
func (t Table) refersTo(x Type, kind Kind, place Type, seen map[Type]bool) bool {
	fits := func(to Type) bool {
		return t.Under(to) == kind && (place == Invalid || t.Kind(t.Underlying(to)) == KindParam || t.Kind(t.Underlying(place)) == KindParam || t.Underlying(to) == t.Underlying(place))
	}
	u := t.Underlying(x)
	if seen[u] {
		return false // a view that holds a slice of its own kind refers to no more than its other fields do
	}
	seen[u] = true
	switch t.Kind(u) {
	case KindOptional, KindArray, KindSlice:
		return t.refersTo(t.Elem(u), kind, place, seen)
	case KindResult:
		return t.refersTo(t.Value(u), kind, place, seen)
	case KindTuple:
		// The results of a function that may fail stand together in its result.
		for i := 0; i < t.Count(u); i++ {
			if t.refersTo(t.At(u, i), kind, place, seen) {
				return true
			}
		}
	case KindBorrow:
		return !t.types[u].bits && fits(t.Elem(u))
	case KindStruct:
		for i := 0; t.IsView(u) && i < t.NumFields(u); i++ {
			f := t.Field(u, i)
			if t.Lent(f) && !t.LentBits(f) && fits(f.Type) || !t.Lent(f) && t.refersTo(f.Type, kind, place, seen) {
				return true
			}
		}
	}
	return false
}

// RefersToBits reports whether a value of a type may hold the address of a place that has a
// slice or a map of another type, as the field `x T` of a view does where `T` is that slice, and not
// only windows.
func (t Table) RefersToBits(x Type, held Type) bool {
	return t.refersTo(x, t.Under(held), held, map[Type]bool{})
}

// HoldsAddress reports whether a value of x may hold the address of a place, and not only the bits of a slice or
// of a map, which lead to elements and entries that are somewhere else. It is asked of a type that may hold a
// borrow (see HoldsBorrow).
func (t Table) HoldsAddress(x Type) bool {
	return t.holdsAddress(x, map[Type]bool{})
}

// holdsAddress is HoldsAddress for a type that others hold: seen has the types that were looked into.
func (t Table) holdsAddress(x Type, seen map[Type]bool) bool {
	u := t.Underlying(x)
	if seen[u] {
		return false
	}
	seen[u] = true
	n := t.types[u]
	switch n.kind {
	case KindBorrow:
		return !n.bits || t.holdsAddress(n.elem, seen)
	case KindOptional, KindArray, KindSlice:
		return t.holdsAddress(n.elem, seen)
	case KindResult:
		return t.holdsAddress(n.elem, seen) || t.holdsAddress(n.key, seen)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.holdsAddress(t.elems[int(n.first)+i], seen) {
				return true
			}
		}
	case KindStruct:
		for i := 0; n.view && i < t.NumFields(u); i++ {
			if f := t.Field(u, i); t.Lent(f) && !t.LentBits(f) || t.holdsAddress(f.Type, seen) {
				return true
			}
		}
	case KindParam, KindFunc, KindInterface:
		return true // a value that says nothing of what it holds
	}
	return false
}

// IsNumeric reports whether x is an integer or floating point type.
func (t Table) IsNumeric(x Type) bool {
	if t.Under(x) == KindParam {
		// Integers and floats may stand side by side in the set.
		return t.every(t.Underlying(x), propNumeric)
	}
	return t.IsInteger(x) || t.IsFloat(x)
}

// Adds reports whether `+` is defined on x: numbers and strings.
func (t Table) Adds(x Type) bool {
	if t.Under(x) == KindParam {
		return t.every(t.Underlying(x), propAdds)
	}
	return t.IsNumeric(x) || t.IsString(x)
}

// IsString reports whether x is a string type, typed or untyped.
func (t Table) IsString(x Type) bool {
	k := t.Under(x)
	if k == KindParam {
		return t.every(t.Underlying(x), propString)
	}
	return k == KindString || k == KindUntypedString
}

// IsBasic reports whether x is a boolean, numeric or string type: the types constants
// can have.
func (t Table) IsBasic(x Type) bool {
	k := t.Under(x)
	return k > KindInvalid && k < kindBasicEnd && k != KindNoCopy && k != KindUntypedNull
}

// Bits returns the width of an integer or floating point type. `int`, `uint` and
// `uintptr` are 64 bits wide on every target cb supports.
func (t Table) Bits(x Type) int {
	switch t.Under(x) {
	case KindInt8, KindUint8:
		return 8
	case KindInt16, KindUint16:
		return 16
	case KindInt32, KindUint32, KindFloat32:
		return 32
	case KindInt, KindInt64, KindUint, KindUint64, KindUintptr, KindFloat64:
		return 64
	}
	return 0
}

// Default returns the type an untyped constant takes when nothing gives it another:
// `int` for an untyped integer, and so on. Any other type is returned as it is.
func (t Table) Default(x Type) Type {
	switch x {
	case UntypedBool:
		return Bool
	case UntypedInt:
		return Int
	case UntypedRune:
		return Int32
	case UntypedFloat:
		return Float64
	case UntypedString:
		return String
	}
	return x
}

// Comparable reports whether values of x can be compared with `==`. Slices and maps
// cannot, and neither can a struct or array that holds one. An optional is comparable
// when its element is, and a union when every member is. A result is handled, not
// compared. An interface without members is comparable: whether the two values it holds
// are is found when the program runs.
func (t Table) Comparable(x Type) bool {
	return t.comparable(x, map[Type]bool{})
}

// comparable is Comparable for a type that others hold: seen has the types that were
// looked into. Each says all that it has to say the first time. A type that holds itself
// in place is refused, and may be met here before.
func (t Table) comparable(x Type, seen map[Type]bool) bool {
	if t.types[x].kind == KindParam && t.grants(x, ConsComparable) {
		// What the constraint says holds whatever the types of the set are built as.
		return true
	}
	u := t.Underlying(x)
	if seen[u] {
		return true
	}
	n := t.types[u]
	switch n.kind {
	case KindInvalid, KindSlice, KindMap, KindTuple, KindFunc, KindResult, KindPointer, KindShared, KindBorrow:
		return false
	case KindParam:
		// A copy type is not always one that compares: a result is neither compared
		// nor a type argument, but a struct may hold one.
		return t.grants(u, ConsComparable) || t.every(u, propComparable)
	case KindArray, KindOptional:
		return t.comparable(n.elem, seen)
	case KindInterface:
		seen[u] = true
		for i := 0; i < int(n.count); i++ {
			if !t.comparable(t.elems[int(n.first)+i], seen) {
				return false
			}
		}
	case KindStruct:
		if n.cell {
			// Nothing reads a cell but the code that reaches into it.
			return false
		}
		if n.partial {
			return false
		}
		seen[u] = true
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; t.apart(f) || !t.comparable(f.Type, seen) {
				return false
			}
		}
	}
	return true
}

// HoldsUnmade reports whether a value of x holds, itself or in place, a type whose
// underlying type is not known yet: an instance that waits for a declaration (see
// expand), or a type that is declared over one.
func (t Table) HoldsUnmade(x Type) bool {
	return t.holdsUnmade(x, map[Type]bool{})
}

// holdsUnmade is HoldsUnmade for a type that others hold: seen has the types that were
// looked into. A type that holds itself in place is refused, and may be met here before.
func (t Table) holdsUnmade(x Type, seen map[Type]bool) bool {
	if x == Invalid {
		return false
	}
	u := t.Underlying(x)
	if seen[u] {
		return false
	}
	seen[u] = true
	n := t.types[u]
	switch n.kind {
	case KindInvalid:
		return true
	case KindArray, KindOptional:
		return t.holdsUnmade(n.elem, seen)
	case KindInterface:
		for i := 0; i < int(n.count); i++ {
			if t.holdsUnmade(t.elems[int(n.first)+i], seen) {
				return true
			}
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if t.holdsUnmade(t.fields[int(n.first)+i].Type, seen) {
				return true
			}
		}
	}
	return false
}

// HoldsDynamic reports whether a value of x holds, itself or in a field, an element or
// an alternative, a value of an interface that lists no members. What such a value
// holds is known only when the program runs, so comparing two of them, or using one as
// the key of a map, can meet a type that cannot be compared, and panics then.
func (t Table) HoldsDynamic(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.holdsDynamic(x)
}

func (t Table) holdsDynamic(x Type) bool {
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindParam:
		return t.some(u, propHoldsDynamic)
	case KindArray, KindOptional:
		return t.holdsDynamic(n.elem)
	case KindResult:
		return t.holdsDynamic(n.elem) || t.holdsDynamic(n.key)
	case KindInterface:
		if n.count == 0 {
			return true
		}
		for i := 0; i < int(n.count); i++ {
			if t.holdsDynamic(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if t.holdsDynamic(t.elems[int(n.first)+i]) {
				return true
			}
		}
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; !t.apart(f) && t.holdsDynamic(f.Type) {
				return true
			}
		}
	}
	return false
}

// Ordered reports whether values of x can be compared with `<`: numbers and strings,
// and the members of a closed enum, by their values.
func (t Table) Ordered(x Type) bool {
	if t.Under(x) == KindParam {
		return t.every(t.Underlying(x), propOrdered)
	}
	return t.IsNumeric(x) || t.IsString(x) || t.IsEnum(x)
}

// IsCopy reports whether x is a copy type: one whose values are copied implicitly.
// Numbers, booleans and strings are, and so are arrays and structs made only of copy
// types. Slices, maps, pointers and functions are move types, and so is anything that
// holds one: an optional, a result or a union is a copy type when everything it can hold
// is. An interface without members may hold anything, so it is a move type. A type with
// a cleanup method is one too, and so is a struct that holds a `nocopy` field: a second
// copy would be cleaned up, or released, twice. A cell is a move type, and so is
// whatever holds one. A `view struct` is copied when it owns nothing that is moved: what a
// field of it borrows stays where it is.
func (t Table) IsCopy(x Type) bool {
	if t.comesBack(x) {
		return true
	}
	return t.isCopy(x)
}

func (t Table) isCopy(x Type) bool {
	if t.types[x].kind == KindParam && t.grants(x, ConsCopyable) {
		return true
	}
	if t.HasCleanup(x) {
		return false
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindSlice, KindMap, KindFunc, KindPointer, KindNoCopy:
		return false
	case KindParam:
		return t.grants(u, ConsCopyable) || t.every(u, propCopy)
	case KindTuple:
		for i := 0; i < int(n.count); i++ {
			if !t.isCopy(t.elems[int(n.first)+i]) {
				return false
			}
		}
	case KindArray, KindOptional:
		return t.isCopy(n.elem)
	case KindResult:
		return t.isCopy(n.elem) && t.isCopy(n.key)
	case KindInterface:
		if n.count == 0 {
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if !t.isCopy(t.elems[int(n.first)+i]) {
				return false
			}
		}
	case KindStruct:
		if n.cell {
			// A copy would be a second cell: what is written through one would not
			// be seen through the other.
			return false
		}
		for i := 0; i < int(n.count); i++ {
			if f := t.fields[int(n.first)+i]; f.By != Invalid && !f.Sink {
				continue // a field of a view: a value of a copy type, or a borrow
			} else if !t.isCopy(f.Type) {
				return false
			}
		}
	}
	return true
}

// Cleanup is the name of the method the compiler calls when the owner of a value dies.
const Cleanup = "cleanup"

// HasCleanup reports whether x is a named type that declares a cleanup method.
func (t Table) HasCleanup(x Type) bool {
	_, has := t.method(x, Cleanup)
	if t.hears && !has && !t.methodsKnown && t.types[x].kind == KindNamed {
		t.met[int(Invalid)] = true
	}
	return has
}

// HasZero reports whether x has a zero value. The zero value of an optional is none. A
// result, a union and an interface have none: there is no value or error, no member and
// no implementation to choose for the programmer. A pointer has none, since it always
// owns a value, and a function has none, since there is nothing to call. A closed enum
// has the member whose value is 0, and none when no member has it. A type with a
// cleanup method has none: its method would run for a value that nothing made. An array
// or a struct that holds such a type has none either. Of the fields of a view that borrow,
// those of a slice, a map or an optional type have one, an empty window, an empty map and
// none: any other refers to a value, and there is none to refer to. A struct of an integer that is
// never 0 has none (see Filled).
func (t Table) HasZero(x Type) bool {
	if t.comesBack(x) {
		return false
	}
	return t.hasZero(x)
}

func (t Table) hasZero(x Type) bool {
	if t.HasCleanup(x) {
		// A cleanup method only ever sees a value that the program made (ruling of
		// 2026-12-12).
		return false
	}
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindInvalid, KindResult, KindInterface, KindPointer, KindShared, KindChan, KindFunc:
		return false
	case KindBorrow:
		return n.bits || t.Under(n.elem) == KindOptional
	case KindParam:
		// No constraint promises a zero value: an optional of the type says it better.
		return t.every(u, propZero)
	case KindEnum:
		// The member whose value is 0, when there is one.
		_, has := t.EnumMemberOf(u, 0)
		return has
	case KindArray:
		return n.length == 0 || t.hasZero(n.elem)
	case KindStruct:
		if n.filled {
			return false
		}
		if n.room {
			return true // a room without a value in it
		}
		for i := 0; i < int(n.count); i++ {
			f := t.fields[int(n.first)+i]
			if t.apart(f) {
				if !t.LentBits(f) && t.Under(f.Type) != KindOptional {
					return false
				}
			} else if !t.hasZero(f.Type) {
				return false
			}
		}
	}
	return true
}

// IsNothing reports whether x is what a result without a value holds when it is no error.
func (t Table) IsNothing(x Type) bool {
	return t.Kind(x) == KindTuple && t.Count(x) == 0
}

// OnlyFails reports whether x is a result type without a value, `! E`: what it holds is an
// error, or the success that there is nothing to say about.
func (t Table) OnlyFails(x Type) bool {
	return t.Kind(t.Underlying(x)) == KindResult && t.IsNothing(t.Value(x)) && !t.HasCleanup(x)
}

// AssignableTo reports whether a value of type v may be assigned to a variable of type
// target, for a v that is not untyped: the types are identical, or they have the same
// underlying type and at least one of them has no name of its own. A type with a
// cleanup method is assignable only to itself (ruling of 2026-12-13): a value that
// went to or from its underlying type without a word would lose its cleanup, or be
// handed to a cleanup that nothing of the type prepared it for.
//
// One optional deep a declared function type and the unnamed type it is declared as
// meet as they do at the top (ruling of 2026-12-20): a `Hook?` is assignable to and
// from a `(func() int)?`, as a function takes the step there too. Two declared types
// stay apart, and so do a type with a cleanup method, a type parameter, and an optional
// that has a name of its own.
func (t Table) AssignableTo(v Type, target Type) bool {
	if v == target {
		return true
	}
	if t.types[v].kind == KindParam || t.types[target].kind == KindParam {
		// A type parameter is assignable from itself alone: it may stand for a type
		// that the program declared, whatever the types of its set are built as.
		return false
	}
	if t.HasCleanup(v) || t.HasCleanup(target) {
		return false
	}
	if t.IsDefined(v) && t.IsDefined(target) {
		return false
	}
	if t.Underlying(v) == t.Underlying(target) {
		return true
	}
	// One name at a time: an optional with a name of its own, as `type OF (func() int)?`,
	// is not given for a `Hook?`, which would cross two names at once.
	return !t.IsDefined(v) && !t.IsDefined(target) && t.heldUnderName(v, target)
}

// heldUnderName reports whether a and b are optionals that hold a declared function
// type and the unnamed type it is declared as, neither with a cleanup method.
func (t Table) heldUnderName(a Type, b Type) bool {
	if t.Kind(a) != KindOptional || t.Kind(b) != KindOptional {
		return false
	}
	ea, eb := t.Elem(a), t.Elem(b)
	if ea == eb || t.types[ea].kind == KindParam || t.types[eb].kind == KindParam {
		return false
	}
	if t.types[ea].kind == KindNamed && t.types[eb].kind == KindNamed || t.HasCleanup(ea) || t.HasCleanup(eb) {
		return false
	}
	return t.Kind(t.Underlying(ea)) == KindFunc && t.Underlying(ea) == t.Underlying(eb)
}

// Relabels reports whether a value of type v is a value of type target with nothing
// changed and nothing made: two names for one type, a function seen under a type that
// asks its callers for more, or optionals that hold such values, at any depth (ruling
// of 2026-12-20). A conversion between such types takes the value as it is, and a
// place seen through it is the place itself. A type parameter relabels only under
// another name, never by the step, as at the top: `(mutating func() int)?(h)` is no
// conversion for an `H?`, where `H ~func() int`.
func (t Table) Relabels(v Type, target Type) bool {
	return t.relabels(v, target, true)
}

// Renames reports whether a value of type v is a value of type target under another
// name alone: Relabels without the step of a function, at any depth. It is what a type
// parameter is asked for each type of its set, since a parameter takes no step.
func (t Table) Renames(v Type, target Type) bool {
	return t.relabels(v, target, false)
}

// relabels is Relabels, with the step of Widens taken only where step is true.
func (t Table) relabels(v Type, target Type, step bool) bool {
	if v == target || t.Underlying(v) == t.Underlying(target) || step && t.Widens(v, target) {
		return true
	}
	if t.types[v].kind == KindParam || t.types[target].kind == KindParam {
		// Every type the parameter may stand for, under another name only.
		return t.eachRelabels(v, target)
	}
	a, b := t.Underlying(v), t.Underlying(target)
	return t.Kind(a) == KindOptional && t.Kind(b) == KindOptional && t.relabels(t.Elem(a), t.Elem(b), step) || t.sameViews(a, b)
}

// sameViews reports whether two views are built the same way though they are declared apart:
// `C[int]` and `D[int]`, whose fields are written with a type parameter of each. A field that
// is lent in the one is lent in the other, and in the same form.
func (t Table) sameViews(a Type, b Type) bool {
	if !t.IsView(a) || !t.IsView(b) || t.NumFields(a) != t.NumFields(b) {
		return false
	}
	for i := 0; i < t.NumFields(a); i++ {
		f, g := t.Field(a, i), t.Field(b, i)
		alike := t.Lent(f) == t.Lent(g) && t.LentBits(f) == t.LentBits(g)
		f.By, g.By = Invalid, Invalid
		if f != g || !alike {
			return false
		}
	}
	return true
}

// CleanedHeld reports whether a value of type v, seen as one of target (see Relabels),
// would be cleaned up as target where it would not be as v, below the top: target is an
// optional that holds, at some depth, a type with a cleanup method where v holds
// another type, as `Ck?` does for a `(func() int)?`. A type with a cleanup method at the
// top is not looked at here.
func (t Table) CleanedHeld(v Type, target Type) bool {
	// A type is finite, so the walk ends: it has no bound that a deep type could pass.
	a, b := v, target
	for a != b {
		ua, ub := t.Underlying(a), t.Underlying(b)
		if t.Kind(ua) != KindOptional || t.Kind(ub) != KindOptional {
			return false
		}
		a, b = t.Elem(ua), t.Elem(ub)
		if a != b && t.HasCleanup(b) {
			return true
		}
	}
	return false
}

// eachRelabels reports whether every type that v may stand for relabels to every type
// that target may stand for under another name, where one of the two is a type
// parameter: `F` for `F ~func() int | Ck` and `func() int`. No pair takes the step of
// Widens, since a place of the parameter's type lent as the wider type could be given
// a function that the parameter's types refuse. A type parameter that may stand for
// types of every sort relabels to nothing.
func (t Table) eachRelabels(v Type, target Type) bool {
	from, knownFrom := t.StandsFor(v)
	to, knownTo := t.StandsFor(target)
	if !knownFrom || !knownTo || len(from) == 0 || len(to) == 0 {
		return false
	}
	for _, a := range from {
		for _, b := range to {
			if a == v && b == target || !t.relabels(a, b, false) {
				return false
			}
		}
	}
	return true
}

// Forgets reports whether a value of type v may stand where target is asked for
// because target is `unsafe.Pointer` and v a raw pointer that says what it points at:
// the address is the same, and what it pointed at is no longer said, as with a `T*`
// that is given to a `void*` in C. The other way round is always written.
func (t Table) Forgets(v Type, target Type) bool {
	if t.types[v].kind == KindParam {
		// A value takes no step out of a type parameter but the ones that hold it.
		return false
	}
	return t.IsRawTyped(v) && t.Kind(target) == KindRaw && t.types[target].elem == Invalid
}

// Narrows reports whether a channel of type v can stand where one of type target is asked for,
// though the two are different types: v is used both ways, target one way, and one of the two
// has no name of its own, which is Go's rule. It is the same channel, and who holds it as a
// target does less with it. The other way round is never true.
func (t Table) Narrows(v Type, target Type) bool {
	if t.types[v].kind == KindParam || t.types[target].kind == KindParam {
		// A value takes no step into or out of a type parameter: it has that type.
		return false
	}
	if t.IsDefined(v) && t.IsDefined(target) || t.HasCleanup(v) || t.HasCleanup(target) {
		return false
	}
	a, b := t.types[t.Underlying(v)], t.types[t.Underlying(target)]
	return a.kind == KindChan && b.kind == KindChan && a.elem == b.elem && a.dir == ChanBoth && b.dir != ChanBoth
}

// Widens reports whether a function of type v can stand where one of type target is
// asked for, though the two are different types. They differ in one or both of two
// ways. Target takes by `inout var` a parameter that v takes by `inout`: a caller of
// target lends the variable that owns the slice, which is more than v needs, since a
// function that takes `inout` never grows what it is lent. And target is a
// `mutating func` where v is not: who holds a value of target calls it with the place
// to itself, which is more than a function that changes nothing it captured needs.
// So is a `once func` where v is not: who holds it calls it at most once. The other way
// round is never true: a function that may grow its parameter cannot be called by one who
// may lend a window, a function that may change what it captured cannot be called through
// a place that others read, and one that may give away what it captured not twice.
func (t Table) Widens(v Type, target Type) bool {
	if t.types[v].kind == KindParam || t.types[target].kind == KindParam {
		// A value takes no step into or out of a type parameter: it has that type.
		return false
	}
	a, b := t.Underlying(v), t.Underlying(target)
	if a != b && t.Kind(a) == KindOptional && t.Kind(b) == KindOptional {
		// One optional deep (ruling of 2026-12-17): an optional of a function stands
		// where an optional of a function that asks its callers for more is asked for.
		// No step goes into or out of a type parameter there either.
		ea, eb := t.Elem(a), t.Elem(b)
		if t.types[ea].kind == KindParam || t.types[eb].kind == KindParam {
			return false
		}
		a, b = t.Underlying(ea), t.Underlying(eb)
	}
	if a == b || t.Kind(a) != KindFunc || t.Kind(b) != KindFunc {
		return false
	}
	if t.types[a].mutating && !t.types[b].mutating || t.types[a].once && !t.types[b].once {
		return false
	}
	if !t.SameLending(a, b) {
		// A function whose result borrows stands for none whose result is an owner,
		// and the other way round: see Borrowing. Nor does one that lends a window
		// for one that lends the place of a slice.
		return false
	}
	if t.Count(a) != t.Count(b) || t.Variadic(a) != t.Variadic(b) || t.Results(a) != t.Results(b) {
		return false
	}
	for i := 0; i < t.Count(a); i++ {
		if t.At(a, i) != t.At(b, i) || t.ParamMode(a, i) != t.ParamMode(b, i) {
			return false
		}
		if t.ParamWhole(a, i) && !t.ParamWhole(b, i) {
			return false
		}
		if !t.ParamReads(a, i) && t.ParamReads(b, i) {
			// A function that may call what it is lent is none that only reads it.
			return false
		}
	}
	return true
}

// WidensWhole reports whether a method with the signature have stands for a method
// that an interface lists with the signature asked, though the two are different
// types: asked takes by `inout var` one or more parameters that have takes by `inout`,
// and nothing else differs. Who calls the method through the interface lends the
// variable itself, which is more than a method that never gives its parameter another
// value as a whole needs. The other way round is never true: a method that may grow a
// slice or store a value of another type cannot be called by one who may lend a window
// or a value seen under the interface.
func (t Table) WidensWhole(have Type, asked Type) bool {
	return have != asked && t.SameButWhole(have, asked) && t.WholeLost(have, asked) < 0
}

// SameButWhole reports whether two signatures are the same but for which of their
// `inout` parameters are declared `inout var`. One method may then stand for both: a
// method that takes each of those parameters by `inout`.
func (t Table) SameButWhole(a Type, b Type) bool {
	if a == b {
		return a != Invalid
	}
	if t.Kind(a) != KindFunc || t.Kind(b) != KindFunc || t.types[a].mutating != t.types[b].mutating || t.types[a].once != t.types[b].once || !t.SameLending(a, b) {
		return false
	}
	if t.Count(a) != t.Count(b) || t.Variadic(a) != t.Variadic(b) || t.Results(a) != t.Results(b) {
		return false
	}
	for i := 0; i < t.Count(a); i++ {
		if t.At(a, i) != t.At(b, i) || t.ParamMode(a, i) != t.ParamMode(b, i) || t.ParamReads(a, i) != t.ParamReads(b, i) {
			return false
		}
	}
	return true
}

// WholeLost returns, for two signatures that are the same but for their `inout var`
// parameters, the first parameter that have declares `inout var` and asked does not:
// what keeps a method with the signature have from standing for one that is listed
// with asked. It returns -1 when there is none, or when the two differ in more.
func (t Table) WholeLost(have Type, asked Type) int {
	if have == asked || !t.SameButWhole(have, asked) {
		return -1
	}
	for i := 0; i < t.Count(have); i++ {
		if t.ParamWhole(have, i) && !t.ParamWhole(asked, i) {
			return i
		}
	}
	return -1
}

// isBytesOrRunes reports whether x is a slice of bytes or of runes.
func (t Table) isBytesOrRunes(x Type) bool {
	if t.Under(x) != KindSlice {
		return false
	}
	elem := t.Elem(t.Underlying(x))
	return t.IsByte(elem) || t.IsRune(elem)
}

// ConvertibleTo reports whether a value of type v, which is not an untyped constant,
// can be converted to target with `target(v)`.
//
// A conversion that names a type parameter is one conversion for each type the
// parameter may stand for, so every pair must convert, also between two type
// parameters. A parameter whose constraint lists no types converts with itself alone.
// No pair takes the step of a function (see Widens), at the top or in what optionals
// hold: a value takes no step into a type parameter or out of one, also where the
// parameter has no one underlying type and its types are looked at in turn.
func (t Table) ConvertibleTo(v Type, target Type) bool {
	return t.convertible(v, target, true)
}

// ConvertsUnderName reports whether a value of type v converts to target with no step
// of a function taken anywhere: what ConvertibleTo asks of each type that a type
// parameter may stand for. A pair that converts and does not convert this way is kept
// apart by the step alone.
func (t Table) ConvertsUnderName(v Type, target Type) bool {
	return t.convertible(v, target, false)
}

// convertible is ConvertibleTo, with the step of Widens taken only where step is true.
func (t Table) convertible(v Type, target Type, step bool) bool {
	if v != target && (t.Under(v) == KindParam || t.Under(target) == KindParam) {
		from, known := t.StandsFor(v)
		to, also := t.StandsFor(target)
		if !known || !also {
			return false
		}
		for _, a := range from {
			for _, b := range to {
				if !t.convertible(a, b, false) {
					return false
				}
			}
		}
		return true
	}
	switch {
	case t.AssignableTo(v, target):
		return true
	case t.Underlying(v) == t.Underlying(target) || t.sameViews(t.Underlying(v), t.Underlying(target)):
		return true
	case step && t.Widens(v, target):
		return true
	case step && t.Narrows(t.Underlying(v), t.Underlying(target)):
		return true
	case t.Under(v) == KindOptional && t.Under(target) == KindOptional && t.relabels(v, target, step):
		// An optional converts where what it holds is only seen under another type
		// (ruling of 2026-12-20): `Nums?(a)` for an `Ints?`, and `none` stays `none`.
		// A conversion that makes a new value, as `float64?(n)`, is no such step.
		return true
	case t.IsCFunc(v) || t.IsCFunc(target):
		// The address of a function becomes that of one with another signature, and an
		// `unsafe.Pointer`, as `dlsym` returns it. It is no address of a value.
		return t.IsRaw(v) && t.IsRaw(target) && !t.IsRawTyped(v) && !t.IsRawTyped(target)
	case t.IsRaw(v) && t.IsRaw(target):
		// One address under another type.
		return true
	case t.IsRaw(v) && t.Under(target) == KindUintptr:
		return true
	case t.Under(v) == KindUintptr && t.IsRaw(target) && !t.IsRawTyped(target):
		// A number becomes `unsafe.Pointer`, which claims nothing of what is there.
		return true
	case t.IsNumeric(v) && t.IsNumeric(target):
		return true
	case t.Under(target) == KindString && (t.IsInteger(v) || t.isBytesOrRunes(v)):
		return true
	case t.Under(v) == KindString && t.isBytesOrRunes(target):
		return true
	}
	return false
}

// Backend returns the table for the passes after the checker. In it an instance of a
// type declared with type parameters has the methods that were written into it, and
// no others (see BindMethod), and such a declaration has none itself: its methods are
// templates, for which no code is made. A field of a view that borrows has the type of the
// borrow in it, so that a view is a struct like any other there. So has the result of a
// function type that lends a place.
func (t Table) Backend() Table {
	kept := t
	kept.backend, kept.forwards = true, map[forwarded]int32{}
	kept.types, kept.methods = []info{}, []Method{}
	for i, n := range t.types {
		first := n.methods
		n.methods = -1
		kept.types = append(kept.types, n)
		if n.kind == KindNamed && n.origin == Type(i) {
			continue
		}
		for m := first; m >= 0; m = t.methods[m].next {
			kept.AddMethod(Type(i), nameOnly(t.methods[m]))
		}
	}
	kept.fields = []Field{}
	shared := true
	for _, f := range t.fields {
		if t.apart(f) {
			if shared {
				// The type of a borrow may be a new one, which t is not to find.
				kept.interned, shared = map[string]Type{}, false
				for key, x := range t.interned {
					kept.interned[key] = x
				}
			}
			f.Type = kept.Borrow(f.Type, false, t.LentBits(f))
		}
		f.By = Invalid
		kept.fields = append(kept.fields, f)
	}
	for i, n := range t.types {
		if n.kind != KindFunc || n.clause == 0 {
			continue
		}
		if shared {
			kept.interned, shared = map[string]Type{}, false
			for key, x := range t.interned {
				kept.interned[key] = x
			}
		}
		results := kept.LentResults(Type(i))
		kept.types[i].results = results
	}
	kept.joinViews()
	kept.changes++
	return kept
}

// joinViews gives named views that are built the same way (see sameViews) one struct type,
// now that nothing tells how each of their fields was declared.
func (t *Table) joinViews() {
	first, joined := map[string]Type{}, map[Type]Type{}
	for i, n := range t.types {
		if n.kind != KindStruct || !n.view {
			continue
		}
		key := fieldsKey(t.fields[n.first:n.first+n.count], true)
		if at, ok := first[key]; ok {
			joined[Type(i)] = at
		} else {
			first[key] = Type(i)
		}
	}
	if len(joined) == 0 {
		return
	}
	for i, n := range t.types {
		if at, ok := joined[n.elem]; ok && n.kind == KindNamed {
			t.types[i].elem = at
		}
	}
}

// nameOnly returns a method as the passes after the checker are given it. A method with
// type parameters of its own is one function for each list of type arguments, so the
// table has no function and no signature for it. Its name stays: it still hides a method
// of the same name that an embedded field has, and makes one at its own depth ambiguous,
// as it does for the checker. Whoever finds it has found a method that no interface value
// reaches and that nothing can call by this entry.
func nameOnly(m Method) Method {
	if m.Own > 0 {
		m.Func, m.Sig = -1, Invalid
	}
	return m
}

// MethodFuncs returns the function of every method of every named type, by the number the
// checker gave it.
func (t Table) MethodFuncs() []int32 {
	funcs := []int32{}
	for _, m := range t.methods {
		funcs = append(funcs, m.Func)
	}
	return funcs
}

// ListedFuncs returns the function of every method that something else than a call of it may
// reach: one whose name an interface type of the table lists, so that a call through an interface
// value may come to it, and those that a program calls by itself, `cleanup` and `Error`.
func (t Table) ListedFuncs() []int32 {
	listed := map[string]bool{"cleanup": true, "Error": true}
	for _, m := range t.imethods {
		listed[m.Name] = true
	}
	funcs := []int32{}
	for _, m := range t.methods {
		if listed[m.Name] {
			funcs = append(funcs, m.Func)
		}
	}
	return funcs
}

// CleanupFuncs returns the function of every cleanup method.
func (t Table) CleanupFuncs() []int32 {
	funcs := []int32{}
	for _, m := range t.methods {
		if m.Name == Cleanup {
			funcs = append(funcs, m.Func)
		}
	}
	return funcs
}

// Renumbered returns the table of a program that gave some of its functions up: the
// function of each method is replaced by at[function], and a method whose function is
// gone, for which that is -1, is gone as well. A type without it implements less: whoever
// asks which types have a method to call is not told of one that nothing can call. That the type had
// more is not forgotten (see LeftOut), and a cleanup method stays, with the function -1.
func (t Table) Renumbered(at []int32) Table {
	kept := t
	kept.types, kept.methods = []info{}, []Method{}
	for i, n := range t.types {
		first := n.methods
		n.methods = -1
		kept.types = append(kept.types, n)
		for m := first; m >= 0; m = t.methods[m].next {
			method := t.methods[m]
			if method.Func >= 0 && int(method.Func) < len(at) {
				if at[method.Func] < 0 && method.Name != Cleanup {
					kept.types[i].lacks = true
					continue
				}
				method.Func = at[method.Func]
			}
			kept.AddMethod(Type(i), method)
		}
	}
	kept.forwards = map[forwarded]int32{}
	for of, fn := range t.forwards {
		if fn >= 0 && int(fn) < len(at) && at[fn] >= 0 {
			kept.forwards[of] = at[fn]
		}
	}
	return kept
}

// LeftOut reports whether a method of a type, or one that it has from an embedded field or through a pointer, was left
// out by Renumbered as one that nothing calls. No value of the type may then stand in an interface value, which
// would call it.
func (t Table) LeftOut(x Type) bool {
	return t.lacksMethod(x, map[Type]bool{})
}

// lacksMethod is LeftOut for a type that others lead to: seen has the types that were looked into, since a pointer
// may lead to a type that embeds it.
func (t Table) lacksMethod(x Type, seen map[Type]bool) bool {
	if seen[x] {
		return false
	}
	seen[x] = true
	if t.types[t.declared(x)].lacks || t.types[x].lacks {
		return true
	}
	switch t.Under(x) {
	case KindPointer, KindShared:
		return t.lacksMethod(t.Elem(t.Underlying(x)), seen)
	case KindStruct:
		for i := 0; i < t.NumFields(x); i++ {
			f := t.Field(x, i)
			if !f.Embedded {
				continue
			}
			if t.Under(f.Type) == KindInterface && t.lacksForward(f.Type) || t.lacksMethod(f.Type, seen) {
				return true
			}
		}
	}
	return false
}
