package constant

import (
	"math"
	"strconv"
	"strings"
)

// Kind says what a constant value is.
type Kind uint8

// The kinds of constant value. Unknown is the value of an expression that is not
// constant, or whose value could not be computed because of a mistake already reported.
const (
	Unknown Kind = iota
	Bool
	String
	Integer
	Float
)

// Value is the value of a constant expression. Only the field of its kind is set.
type Value struct {
	Kind Kind
	B    bool
	S    string
	I    Int
	F    float64
}

// MakeBool returns a boolean constant.
func MakeBool(b bool) Value {
	return Value{Kind: Bool, B: b}
}

// MakeString returns a string constant.
func MakeString(s string) Value {
	return Value{Kind: String, S: s}
}

// MakeInt returns an integer constant.
func MakeInt(i Int) Value {
	return Value{Kind: Integer, I: i}
}

// MakeFloat returns a floating point constant. A constant has no negative zero, as in
// Go: `-0.0` is the constant zero.
func MakeFloat(f float64) Value {
	if f == 0 {
		f = 0
	}
	return Value{Kind: Float, F: f}
}

// ParseFloat reads a floating point literal in Go's syntax and returns the nearest
// float64. The second result is false when the value is too large for one.
func ParseFloat(text string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.ReplaceAll(text, "_", ""), 64)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// ParseFloat32 reads a floating point literal and returns the nearest float32, as a
// float64. Rounding the nearest float64 again would round twice, and now and then to
// the wrong neighbour. The second result is false when the value is too large.
func ParseFloat32(text string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.ReplaceAll(text, "_", ""), 32)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// ToFloat returns an integer or floating point constant as a float64.
func ToFloat(v Value) float64 {
	if v.Kind == Integer {
		return v.I.Float()
	}
	return v.F
}

// ToInt returns an integer or floating point constant as an integer. The second result
// is false when the value has a fraction or does not fit.
func ToInt(v Value) (Int, bool) {
	if v.Kind == Integer {
		return v.I, true
	}
	return FromFloat(v.F)
}

// Round32 returns f rounded to the nearest float32. The second result is false when the
// value is too large for a float32.
func Round32(f float64) (float64, bool) {
	r := float64(float32(f))
	if math.IsInf(r, 0) {
		return 0, false
	}
	return r, true
}

// FormatFloat writes a float64 as the shortest decimal that reads back as the same
// value, the way messages show it.
func FormatFloat(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// String returns the value as a message shows it.
func (v Value) String() string {
	switch v.Kind {
	case Bool:
		return strconv.FormatBool(v.B)
	case String:
		return strconv.Quote(v.S)
	case Integer:
		return v.I.String()
	case Float:
		return FormatFloat(v.F)
	}
	return "unknown"
}
