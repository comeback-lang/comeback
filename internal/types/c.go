package types

import "strconv"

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

// CValueOf returns how a value of type x is passed to a function of C, and whether C
// has such a value at all. The types that pass are those an `extern` signature may
// name: a raw pointer, a `bool`, which is a byte that is 0 or 1 in C too, and a number
// whose width its name fixes, which the types of package `c` are on each target. `int`, `uint` and `uintptr` do not pass: their width
// is comeback's, and no type of C is promised to have it. C's `uintptr_t` is
// `c.uintptr_t`.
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
