package constant

import (
	"math"
	"testing"
)

// TestFloat32RoundsOnce: an integer too long for a float32 is rounded from its exact
// value. Rounding it to a float64 first and that to a float32 can end one float32
// away: the first rounding lands exactly between two float32 values, and the second
// then goes to the even one.
func TestFloat32RoundsOnce(t *testing.T) {
	one := FromInt64(1)
	high, _ := Shl(one, 60)
	mid, _ := Shl(one, 36)
	sum, _ := Add(high, mid)
	x, _ := Add(sum, one) // 2^60 + 2^36 + 1: just above the middle of two float32 values
	got, ok := x.Float32()
	want := float64(float32(1<<60 + 1<<37))
	if !ok || got != want {
		t.Errorf("Float32 of 2^60 + 2^36 + 1 is %v, want %v", got, want)
	}
	twice, _ := Round32(x.Float())
	if twice == want {
		t.Error("rounding twice gives the same result here; the test no longer shows the difference")
	}
	huge, _ := Shl(one, 200)
	if _, ok := huge.Float32(); ok {
		t.Error("2^200 was taken for a float32")
	}
	if f, ok := ParseFloat32("1.000000059604644775390626"); !ok || f != float64(float32(1)+1.0/(1<<23)) {
		t.Errorf("ParseFloat32 rounds the literal just above the middle to %v", f)
	}
}

// TestNoNegativeZero: a floating point constant that is zero is the one zero.
func TestNoNegativeZero(t *testing.T) {
	zero := 0.0
	v := MakeFloat(-zero)
	if math.Signbit(v.F) {
		t.Error("MakeFloat kept the sign of a negative zero")
	}
	if w := MakeFloat(-1.5); w.F != -1.5 {
		t.Errorf("MakeFloat(-1.5) is %v", w.F)
	}
}
