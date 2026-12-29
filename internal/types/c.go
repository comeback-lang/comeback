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
		parts = append(parts, t.fieldText(t.Field(t.Underlying(x), i).Type))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// fieldText is CText for the field of a struct, which may be an array.
func (t Table) fieldText(of Type) string {
	lead := ""
	for t.Under(of) == KindArray {
		lead += strconv.FormatInt(t.Len(of), 10) + " x "
		of = t.Elem(of)
	}
	return lead + t.CText(of)
}

// Match is how two values of C go together that pass the same, one in each of two declarations of a function.
type Match int32

const (
	Same        Match = iota // they are the same also in what they lead to
	OtherCalls               // the function behind an address takes or returns other values in one of them
	OtherBool                // C reads a `bool` where the program gives a number of 8 bits
	OtherNumber              // the program reads a `bool` where C gives a number of 8 bits, within a struct or an array
)

// OfResult stands for the result of a function in the way to what differs: see Compare.
const OfResult = -1

// crossing is what compare has met: two types, whether C reads the values, and whether they are copied with others in
// one piece.
type crossing struct {
	x, y   Type
	toC    bool
	within bool
}

// Compare returns how two values of C go together that pass the same. Two addresses of functions are the same where
// these take and return the same for C, also where that is the address of a function in turn. So it is with those in
// the fields of two structs. Of a raw pointer nobody knows what it leads to, so one goes with everything.
//
// With held, y is what a header says, and toC says that C reads the value. Where it reads a `bool`, a number of 8 bits
// is none: C takes for granted that it is 0 or 1. A number that C gives is made one of the two where the program reads
// it as a `bool`, but a struct and an array are copied as they are.
//
// Where the two differ, the second result is the way to the place: the number of a field in a struct, and in a
// function that of a parameter, or OfResult. An array adds nothing to it.
func (t Table) Compare(x Type, y Type, held bool, toC bool) (Match, []int) {
	back := []int{}
	match := t.compare(x, y, held, crossing{toC: toC}, map[crossing]bool{}, &back)
	return match, turned(back)
}

// Apart returns the way to the first place at which two values pass something else, as Compare gives it.
func (t Table) Apart(x Type, y Type) []int {
	back := []int{}
	t.parting(x, y, &back)
	return turned(back)
}

func turned(back []int) []int {
	way := []int{}
	for i := len(back) - 1; i >= 0; i-- {
		way = append(way, back[i])
	}
	return way
}

// compare notes the way to what differs from its end, step by step.
func (t Table) compare(x Type, y Type, held bool, at crossing, seen map[crossing]bool, back *[]int) Match {
	for t.Under(x) == KindArray && t.Under(y) == KindArray {
		x, y, at.within = t.Elem(x), t.Elem(y), true
	}
	at.x, at.y = x, y
	if x == y || seen[at] {
		return Same // a struct may lead to itself, by a function that takes one
	}
	seen[at] = true
	if one, two := t.Under(x) == KindBool, t.Under(y) == KindBool; held && one != two {
		if two && at.toC {
			return OtherBool
		}
		if one && !at.toC && at.within {
			return OtherNumber
		}
		return Same
	}
	if t.CStruct(x) && t.CStruct(y) {
		one, two := t.Underlying(x), t.Underlying(y)
		at.within = true
		for i := 0; i < t.Count(one) && i < t.Count(two); i++ {
			if match := t.compare(t.Field(one, i).Type, t.Field(two, i).Type, held, at, seen, back); match != Same {
				*back = append(*back, i)
				return match
			}
		}
		return Same
	}
	one, two := t.CSignature(x), t.CSignature(y)
	if one == Invalid || two == Invalid {
		return Same
	}
	if t.Count(one) != t.Count(two) || t.Count(t.Results(one)) != t.Count(t.Results(two)) {
		return OtherCalls
	}
	// Who is given the address makes the call: what the function takes comes from there, and what it returns goes there.
	for i := range t.Count(one) {
		if match := t.behind(t.At(one, i), t.At(two, i), held, !at.toC, seen, back); match != Same {
			*back = append(*back, i)
			return match
		}
	}
	for i := range t.Count(t.Results(one)) {
		if match := t.behind(t.At(t.Results(one), i), t.At(t.Results(two), i), held, at.toC, seen, back); match != Same {
			*back = append(*back, OfResult)
			return match
		}
	}
	return Same
}

// behind compares what two functions take or return of which only the addresses were compared so far.
func (t Table) behind(x Type, y Type, held bool, toC bool, seen map[crossing]bool, back *[]int) Match {
	if t.CText(x) != t.CText(y) {
		t.parting(x, y, back)
		return OtherCalls
	}
	return t.compare(x, y, held, crossing{toC: toC}, seen, back)
}

func (t Table) parting(x Type, y Type, back *[]int) {
	for t.Under(x) == KindArray && t.Under(y) == KindArray && t.Len(x) == t.Len(y) {
		x, y = t.Elem(x), t.Elem(y)
	}
	if !t.CStruct(x) || !t.CStruct(y) {
		return
	}
	one, two := t.Underlying(x), t.Underlying(y)
	if t.Count(one) != t.Count(two) {
		return
	}
	for i := range t.Count(one) {
		if of, other := t.Field(one, i).Type, t.Field(two, i).Type; t.fieldText(of) != t.fieldText(other) {
			t.parting(of, other, back)
			*back = append(*back, i)
			return
		}
	}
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
