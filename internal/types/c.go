package types

import (
	"strconv"
	"strings"
)

// CValue says how a value of a type goes to a function of C and comes back from one.
type CValue struct {
	// IR is the type as LLVM writes it: `i32`, `double`, `ptr`.
	IR string
	// Extend is `signext` or `zeroext` for an integer of fewer than 32 bits, and
	// empty for every other type. It says which way the value is widened where the
	// C of the target passes it widened to a register; on a target whose C does not
	// (see target.Target.CWidens) the emitter writes the value without the mark.
	Extend string
}

// Plain returns the value as a target passes it whose C widens nothing: the type
// alone.
func (v CValue) Plain() CValue {
	return CValue{IR: v.IR}
}

// Text returns the value as a declaration or a call writes it: the type, and how it
// is widened.
func (v CValue) Text() string {
	if v.Extend == "" {
		return v.IR
	}
	return v.IR + " " + v.Extend
}

// CText returns what a value of type x is for a function of C, so that two declarations of one can be compared: a
// number or a pointer as LLVM writes it, and a struct as what its fields are.
func (t Table) CText(x Type) string {
	if v, passes := t.CValueOf(x); passes || !t.CStruct(x) {
		return v.Text()
	}
	parts := []string{}
	for i := 0; i < t.Count(t.Underlying(x)); i++ {
		of, lead := t.Field(t.Underlying(x), i).Type, ""
		for t.Under(of) == KindArray {
			lead += strconv.FormatInt(t.Len(of), 10) + " x "
			of = t.Elem(of)
		}
		parts = append(parts, lead+t.CText(of))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// CallsAlike reports whether two values of C, where both are the address of a function, are called with the same values:
// what each function takes and returns is the same for C, also where it is the address of a function in turn. Of a raw
// pointer nobody knows what it leads to, so one goes with everything.
func (t Table) CallsAlike(x Type, y Type) bool {
	one, two := t.CSignature(x), t.CSignature(y)
	if one == Invalid || two == Invalid {
		return true
	}
	if t.Count(one) != t.Count(two) || !t.alike(t.Results(one), t.Results(two)) {
		return false
	}
	for i := range t.Count(one) {
		if x, y := t.At(one, i), t.At(two, i); t.CText(x) != t.CText(y) || !t.CallsAlike(x, y) {
			return false
		}
	}
	return true
}

// alike compares the results of two functions, each of which has one or none.
func (t Table) alike(x Type, y Type) bool {
	if t.Count(x) != t.Count(y) {
		return false
	}
	return t.Count(x) == 0 || t.CText(t.At(x, 0)) == t.CText(t.At(y, 0)) && t.CallsAlike(t.At(x, 0), t.At(y, 0))
}

// CStruct reports whether x is a struct that C has too, so that a function of C may take or return a value of it:
// each field is a value of C, such a struct, or an array of either, and nothing runs where a value dies.
func (t Table) CStruct(x Type) bool {
	if x == Invalid || t.Under(x) != KindStruct || !t.IsCopy(x) || t.IsView(x) || t.IsCell(x) || t.Mentions(x) {
		return false
	}
	at, found := t.notOfC(t.Underlying(x))
	return at < 0 && found
}

// notOfC returns the first field of a struct that C does not have, or -1 where C has each of them, and says whether
// the struct has a field at all: C has no empty struct.
func (t Table) notOfC(x Type) (int, bool) {
	for i := 0; i < t.Count(x); i++ {
		of := t.Field(x, i).Type
		for t.Under(of) == KindArray {
			// One without elements gives a struct of a header the place that it has in C.
			of = t.Elem(of)
		}
		if _, passes := t.CValueOf(of); !passes && !t.CStruct(of) {
			return i, true
		}
	}
	return -1, t.Count(x) > 0
}

// CValueOf returns how a value of type x is passed to a function of C, and whether C
// has such a value at all. The types that pass are those an `extern` signature may
// name: a raw pointer, a `bool`, which is a byte that is 0 or 1 in C too, and a number
// whose width its name fixes, which the types of package `c` are on each target. `int`,
// `uint` and `uintptr` do not pass: their width is comeback's, and no type of C is
// promised to have it. C's `uintptr_t` is `c.uintptr_t`.
func (t Table) CValueOf(x Type) (CValue, bool) {
	if x == Invalid {
		return CValue{}, false
	}
	if t.IsRaw(x) {
		return CValue{IR: "ptr"}, true
	}
	switch t.Under(x) {
	case KindBool:
		return CValue{IR: "i8", Extend: "zeroext"}, true
	case KindFloat32:
		return CValue{IR: "float"}, true
	case KindFloat64:
		return CValue{IR: "double"}, true
	case KindInt8, KindInt16, KindInt32, KindInt64, KindUint8, KindUint16, KindUint32, KindUint64:
		bits := t.Bits(x)
		v := CValue{IR: "i" + strconv.Itoa(bits)}
		if bits < 32 {
			v.Extend = "zeroext"
			if !t.IsUnsigned(x) {
				v.Extend = "signext"
			}
		}
		return v, true
	}
	return CValue{}, false
}
