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
	KindUntypedBool
	KindUntypedInt
	KindUntypedRune
	KindUntypedFloat
	KindUntypedString
	kindBasicEnd

	KindArray
	KindSlice
	KindMap
	KindStruct
	KindNamed
	KindTuple // the results of a call that returns several values, or none
	KindFunc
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
	UntypedBool   = Type(KindUntypedBool)
	UntypedInt    = Type(KindUntypedInt)
	UntypedRune   = Type(KindUntypedRune)
	UntypedFloat  = Type(KindUntypedFloat)
	UntypedString = Type(KindUntypedString)
)

var basicNames = [kindBasicEnd]string{
	KindInvalid: "invalid type", KindBool: "bool", KindInt: "int", KindInt8: "int8", KindInt16: "int16",
	KindInt32: "int32", KindInt64: "int64", KindUint: "uint", KindUint8: "uint8", KindUint16: "uint16",
	KindUint32: "uint32", KindUint64: "uint64", KindUintptr: "uintptr", KindFloat32: "float32",
	KindFloat64: "float64", KindString: "string", KindUntypedBool: "untyped bool",
	KindUntypedInt: "untyped int", KindUntypedRune: "untyped rune", KindUntypedFloat: "untyped float",
	KindUntypedString: "untyped string",
}

// Mode is how a method takes its receiver, or a function one of its parameters.
type Mode uint8

// The modes.
const (
	ModeDefault Mode = iota
	ModeInout
	ModeSink
)

// Field is one field of a struct type.
type Field struct {
	Name     string
	Type     Type
	Embedded bool
}

// Method is one method of a named type.
type Method struct {
	Name string
	Mode Mode  // of the receiver
	Func int32 // what the checker needs to find the function: its own index for it
	next int32 // the next method of the same type, or -1
}

type info struct {
	kind     Kind
	elem     Type   // Array and Slice: the element; Map: the value; Named: the underlying type
	key      Type   // Map: the key
	length   int64  // Array
	first    int32  // Struct: its fields in Table.fields; Tuple and Func: its types in Table.elems
	count    int32  // how many of them
	results  Type   // Func: a tuple
	variadic bool   // Func: the last parameter is `...T`; its type here is the slice
	name     string // Named
	decl     int32  // Named: the syntax node of the declaration
	methods  int32  // Named: the first method in Table.methods, or -1
}

// Table holds every type of a program.
type Table struct {
	types    []info
	fields   []Field
	elems    []Type
	methods  []Method
	interned map[string]Type
}

// New returns a table that holds the predeclared types.
func New() Table {
	t := Table{interned: map[string]Type{}}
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
	var key strings.Builder
	key.WriteString("struct{")
	for _, f := range fields {
		if f.Embedded {
			key.WriteString("!")
		}
		key.WriteString(f.Name + " " + id(f.Type) + ";")
	}
	key.WriteString("}")
	if found, ok := t.interned[key.String()]; ok {
		return found
	}
	first := int32(len(t.fields))
	t.fields = append(t.fields, fields...)
	return t.add(info{kind: KindStruct, first: first, count: int32(len(fields))}, key.String())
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
// is the slice the function sees. results is a tuple.
func (t *Table) Func(params []Type, variadic bool, results Type) Type {
	suffix := ")" + id(results)
	if variadic {
		suffix = "...)" + id(results)
	}
	return t.list("func(", params, suffix, info{kind: KindFunc, results: results, variadic: variadic})
}

// NewNamed adds a named type whose underlying type is not known yet. decl is the syntax
// node that declares it.
func (t *Table) NewNamed(name string, decl int32) Type {
	return t.add(info{kind: KindNamed, name: name, decl: decl}, "")
}

// SetUnderlying completes a named type. The underlying type of a named type is never
// itself a named type.
func (t *Table) SetUnderlying(named Type, underlying Type) {
	t.types[named].elem = t.Underlying(underlying)
}

// AddMethod adds a method to a named type.
func (t *Table) AddMethod(named Type, m Method) {
	m.next = -1
	t.methods = append(t.methods, m)
	index := int32(len(t.methods) - 1)
	if t.types[named].methods < 0 {
		t.types[named].methods = index
		return
	}
	last := t.types[named].methods
	for t.methods[last].next >= 0 {
		last = t.methods[last].next
	}
	t.methods[last].next = index
}

// Methods returns the methods of a named type itself, in the order they were added.
func (t Table) Methods(x Type) []Method {
	list := []Method{}
	if t.types[x].kind != KindNamed {
		return list
	}
	for i := t.types[x].methods; i >= 0; i = t.methods[i].next {
		list = append(list, t.methods[i])
	}
	return list
}

// Kind returns the kind of a type itself: KindNamed for a named type.
func (t Table) Kind(x Type) Kind {
	return t.types[x].kind
}

// Underlying returns the underlying type: of a named type the type it was declared as,
// of any other type the type itself.
func (t Table) Underlying(x Type) Type {
	if t.types[x].kind == KindNamed {
		return t.types[x].elem
	}
	return x
}

// Under returns the kind of the underlying type.
func (t Table) Under(x Type) Kind {
	return t.types[t.Underlying(x)].kind
}

// Elem returns the element type of an array or slice, or the value type of a map.
func (t Table) Elem(x Type) Type {
	return t.types[t.Underlying(x)].elem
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

// String returns a type as a program writes it, for messages.
func (t Table) String(x Type) string {
	n := t.types[x]
	switch n.kind {
	case KindArray:
		return "[" + strconv.FormatInt(n.length, 10) + "]" + t.String(n.elem)
	case KindSlice:
		return "[]" + t.String(n.elem)
	case KindMap:
		return "map[" + t.String(n.key) + "]" + t.String(n.elem)
	case KindStruct:
		if n.count == 0 {
			return "struct{}"
		}
		parts := []string{}
		for i := 0; i < int(n.count); i++ {
			f := t.fields[int(n.first)+i]
			if f.Embedded {
				parts = append(parts, t.String(f.Type))
			} else {
				parts = append(parts, f.Name+" "+t.String(f.Type))
			}
		}
		return "struct{ " + strings.Join(parts, "; ") + " }"
	case KindNamed:
		return n.name
	case KindTuple:
		parts := []string{}
		for i := 0; i < int(n.count); i++ {
			parts = append(parts, t.String(t.elems[int(n.first)+i]))
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case KindFunc:
		parts := []string{}
		for i := 0; i < int(n.count); i++ {
			p := t.elems[int(n.first)+i]
			if n.variadic && i == int(n.count)-1 {
				parts = append(parts, "..."+t.String(t.Elem(p)))
			} else {
				parts = append(parts, t.String(p))
			}
		}
		text := "func(" + strings.Join(parts, ", ") + ")"
		switch t.Count(n.results) {
		case 0:
		case 1:
			text += " " + t.String(t.At(n.results, 0))
		default:
			text += " " + t.String(n.results)
		}
		return text
	}
	return basicNames[n.kind]
}

// ---- Predicates. Each looks at the underlying type.

// IsUntyped reports whether x is the type of an untyped constant.
func (t Table) IsUntyped(x Type) bool {
	return x >= UntypedBool && x <= UntypedString
}

// IsDefined reports whether x has a name of its own: a predeclared type or a declared
// one. Go's assignability rule turns on this.
func (t Table) IsDefined(x Type) bool {
	return t.types[x].kind == KindNamed || (x >= Bool && x <= String)
}

// IsBoolean reports whether x is a boolean type, typed or untyped.
func (t Table) IsBoolean(x Type) bool {
	k := t.Under(x)
	return k == KindBool || k == KindUntypedBool
}

// IsInteger reports whether x is an integer type, typed or untyped.
func (t Table) IsInteger(x Type) bool {
	k := t.Under(x)
	return (k >= KindInt && k <= KindUintptr) || k == KindUntypedInt || k == KindUntypedRune
}

// IsUnsigned reports whether x is an unsigned integer type.
func (t Table) IsUnsigned(x Type) bool {
	k := t.Under(x)
	return k >= KindUint && k <= KindUintptr
}

// IsFloat reports whether x is a floating point type, typed or untyped.
func (t Table) IsFloat(x Type) bool {
	k := t.Under(x)
	return k == KindFloat32 || k == KindFloat64 || k == KindUntypedFloat
}

// IsNumeric reports whether x is an integer or floating point type.
func (t Table) IsNumeric(x Type) bool {
	return t.IsInteger(x) || t.IsFloat(x)
}

// IsString reports whether x is a string type, typed or untyped.
func (t Table) IsString(x Type) bool {
	k := t.Under(x)
	return k == KindString || k == KindUntypedString
}

// IsBasic reports whether x is a boolean, numeric or string type: the types constants
// can have.
func (t Table) IsBasic(x Type) bool {
	k := t.Under(x)
	return k > KindInvalid && k < kindBasicEnd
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
// cannot, and neither can a struct or array that holds one.
func (t Table) Comparable(x Type) bool {
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindInvalid, KindSlice, KindMap, KindTuple, KindFunc:
		return false
	case KindArray:
		return t.Comparable(n.elem)
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if !t.Comparable(t.fields[int(n.first)+i].Type) {
				return false
			}
		}
	}
	return true
}

// Ordered reports whether values of x can be compared with `<`: numbers and strings.
func (t Table) Ordered(x Type) bool {
	return t.IsNumeric(x) || t.IsString(x)
}

// IsCopy reports whether x is a copy type: one whose values are copied implicitly.
// Numbers, booleans and strings are, and so are arrays and structs made only of copy
// types. Slices and maps are move types, and so is anything that holds one.
func (t Table) IsCopy(x Type) bool {
	u := t.Underlying(x)
	n := t.types[u]
	switch n.kind {
	case KindSlice, KindMap, KindTuple, KindFunc:
		return false
	case KindArray:
		return t.IsCopy(n.elem)
	case KindStruct:
		for i := 0; i < int(n.count); i++ {
			if !t.IsCopy(t.fields[int(n.first)+i].Type) {
				return false
			}
		}
	}
	return true
}

// HasZero reports whether x has a zero value. Every type this version of the compiler
// knows has one; the types that have none (`*T`, channels and the others the
// specification lists) arrive with later milestones.
func (t Table) HasZero(x Type) bool {
	return t.types[x].kind != KindInvalid
}

// AssignableTo reports whether a value of type v may be assigned to a variable of type
// target, for a v that is not untyped: the types are identical, or they have the same
// underlying type and at least one of them has no name of its own.
func (t Table) AssignableTo(v Type, target Type) bool {
	if v == target {
		return true
	}
	return t.Underlying(v) == t.Underlying(target) && (!t.IsDefined(v) || !t.IsDefined(target))
}

// isBytesOrRunes reports whether x is a slice of bytes or of runes.
func (t Table) isBytesOrRunes(x Type) bool {
	if t.Under(x) != KindSlice {
		return false
	}
	elem := t.Under(t.Elem(x))
	return elem == KindUint8 || elem == KindInt32
}

// ConvertibleTo reports whether a value of type v, which is not an untyped constant,
// can be converted to target with `target(v)`.
func (t Table) ConvertibleTo(v Type, target Type) bool {
	switch {
	case t.AssignableTo(v, target):
		return true
	case t.Underlying(v) == t.Underlying(target):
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
