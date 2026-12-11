package constant

import (
	"math"
	"math/big"
	"math/rand"
	"testing"
)

// The tests check every operation against math/big, on random values that crowd the
// edges: zero, one, powers of two and the largest magnitude.

var limit = new(big.Int).Lsh(big.NewInt(1), Bits) // 2^256

func toBig(x Int) *big.Int {
	b := new(big.Int)
	for i := limbs - 1; i >= 0; i-- {
		b.Lsh(b, 32)
		b.Or(b, big.NewInt(int64(x.Mag[i])))
	}
	if x.Neg {
		b.Neg(b)
	}
	return b
}

func fromBig(t *testing.T, b *big.Int) Int {
	t.Helper()
	x, ok := ParseInt(new(big.Int).Abs(b).String())
	if !ok {
		t.Fatalf("ParseInt(%s) failed", b)
	}
	if b.Sign() < 0 {
		x = Neg(x)
	}
	return x
}

func fits(b *big.Int) bool {
	return new(big.Int).Abs(b).Cmp(limit) < 0
}

func random(r *rand.Rand) *big.Int {
	b := new(big.Int)
	switch r.Intn(8) {
	case 0:
		return b
	case 1:
		b.SetInt64(int64(r.Intn(5)) - 2)
		return b
	case 2:
		b.Lsh(big.NewInt(1), uint(r.Intn(Bits)))
	case 3:
		b.Lsh(big.NewInt(1), uint(r.Intn(Bits)+1))
		b.Sub(b, big.NewInt(1))
	case 4:
		b.Rand(r, new(big.Int).Lsh(big.NewInt(1), uint(r.Intn(70)+1)))
	default:
		b.Rand(r, new(big.Int).Lsh(big.NewInt(1), uint(r.Intn(Bits)+1)))
	}
	if r.Intn(2) == 0 {
		b.Neg(b)
	}
	return b
}

func check(t *testing.T, what string, got Int, ok bool, want *big.Int, a *big.Int, b *big.Int) {
	t.Helper()
	if ok != fits(want) {
		t.Fatalf("%s of %s and %s: fits is %v, want %v", what, a, b, ok, fits(want))
	}
	if ok && toBig(got).Cmp(want) != 0 {
		t.Fatalf("%s of %s and %s: got %s, want %s", what, a, b, toBig(got), want)
	}
	if ok && got.IsZero() && got.Neg {
		t.Fatalf("%s of %s and %s: negative zero", what, a, b)
	}
}

func TestArithmeticAgainstBig(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 20000; n++ {
		a, b := random(r), random(r)
		x, y := fromBig(t, a), fromBig(t, b)
		if toBig(x).Cmp(a) != 0 {
			t.Fatalf("round trip of %s gave %s", a, toBig(x))
		}
		if x.String() != a.String() {
			t.Fatalf("String of %s gave %s", a, x.String())
		}
		if Cmp(x, y) != a.Cmp(b) {
			t.Fatalf("Cmp(%s, %s) = %d", a, b, Cmp(x, y))
		}
		if x.Sign() != a.Sign() || x.BitLen() != a.BitLen() {
			t.Fatalf("Sign or BitLen of %s", a)
		}
		sum, ok := Add(x, y)
		check(t, "Add", sum, ok, new(big.Int).Add(a, b), a, b)
		diff, ok := Sub(x, y)
		check(t, "Sub", diff, ok, new(big.Int).Sub(a, b), a, b)
		prod, ok := Mul(x, y)
		check(t, "Mul", prod, ok, new(big.Int).Mul(a, b), a, b)
		if b.Sign() != 0 {
			check(t, "Quo", Quo(x, y), true, new(big.Int).Quo(a, b), a, b)
			check(t, "Rem", Rem(x, y), true, new(big.Int).Rem(a, b), a, b)
		}
		and, ok := And(x, y)
		check(t, "And", and, ok, new(big.Int).And(a, b), a, b)
		or, ok := Or(x, y)
		check(t, "Or", or, ok, new(big.Int).Or(a, b), a, b)
		xor, ok := Xor(x, y)
		check(t, "Xor", xor, ok, new(big.Int).Xor(a, b), a, b)
		andNot, ok := AndNot(x, y)
		check(t, "AndNot", andNot, ok, new(big.Int).AndNot(a, b), a, b)
		not, ok := Not(x)
		check(t, "Not", not, ok, new(big.Int).Not(a), a, a)
		check(t, "Neg", Neg(x), true, new(big.Int).Neg(a), a, a)

		shift := uint(r.Intn(Bits + 40))
		left, ok := Shl(x, shift)
		check(t, "Shl", left, ok, new(big.Int).Lsh(a, shift), a, big.NewInt(int64(shift)))
		check(t, "Shr", Shr(x, shift), true, new(big.Int).Rsh(a, shift), a, big.NewInt(int64(shift)))

		for _, bits := range []int{8, 16, 32, 64} {
			top := new(big.Int).Lsh(big.NewInt(1), uint(bits))
			unsigned := a.Sign() >= 0 && a.Cmp(top) < 0
			half := new(big.Int).Rsh(top, 1)
			signed := a.Cmp(new(big.Int).Neg(half)) >= 0 && a.Cmp(half) < 0
			if x.Fits(bits, false) != unsigned || x.Fits(bits, true) != signed {
				t.Fatalf("Fits(%d) of %s: unsigned %v, signed %v", bits, a, x.Fits(bits, false), x.Fits(bits, true))
			}
		}
		low := new(big.Int).And(a, new(big.Int).SetUint64(math.MaxUint64))
		if x.Uint64() != low.Uint64() {
			t.Fatalf("Uint64 of %s: got %d, want %d", a, x.Uint64(), low.Uint64())
		}
		want, _ := new(big.Float).SetInt(a).Float64()
		if x.Float() != want {
			t.Fatalf("Float of %s: got %g, want %g", a, x.Float(), want)
		}
	}
}

func TestFromInt64(t *testing.T) {
	for _, v := range []int64{0, 1, -1, 42, math.MaxInt64, math.MinInt64, math.MinInt64 + 1} {
		if toBig(FromInt64(v)).Cmp(big.NewInt(v)) != 0 {
			t.Errorf("FromInt64(%d) = %s", v, FromInt64(v))
		}
	}
	if FromUint64(math.MaxUint64).String() != "18446744073709551615" {
		t.Errorf("FromUint64 of the largest value = %s", FromUint64(math.MaxUint64))
	}
}

func TestParseInt(t *testing.T) {
	cases := []struct {
		text string
		want string
		ok   bool
	}{
		{"0", "0", true},
		{"42", "42", true},
		{"1_000_000", "1000000", true},
		{"0x2A", "42", true},
		{"0X_ff", "255", true},
		{"0o52", "42", true},
		{"052", "42", true},
		{"0b10_1010", "42", true},
		{"115792089237316195423570985008687907853269984665640564039457584007913129639935", "115792089237316195423570985008687907853269984665640564039457584007913129639935", true},
		{"115792089237316195423570985008687907853269984665640564039457584007913129639936", "", false},
		{"0x1" + "0000000000000000000000000000000000000000000000000000000000000000", "", false},
	}
	for _, c := range cases {
		x, ok := ParseInt(c.text)
		if ok != c.ok || (ok && x.String() != c.want) {
			t.Errorf("ParseInt(%q) = %s, %v; want %s, %v", c.text, x, ok, c.want, c.ok)
		}
	}
}

func TestFromFloat(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for n := 0; n < 5000; n++ {
		f := math.Ldexp(float64(r.Int63n(1<<53)), r.Intn(300)-60)
		if r.Intn(2) == 0 {
			f = -f
		}
		want, accuracy := new(big.Float).SetFloat64(f).Int(nil)
		exact := accuracy == big.Exact && fits(want)
		got, ok := FromFloat(f)
		if ok != exact {
			t.Fatalf("FromFloat(%g): ok is %v, want %v", f, ok, exact)
		}
		if ok && toBig(got).Cmp(want) != 0 {
			t.Fatalf("FromFloat(%g) = %s, want %s", f, got, want)
		}
	}
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0.5, -1.25} {
		if _, ok := FromFloat(f); ok {
			t.Errorf("FromFloat(%g) succeeded", f)
		}
	}
	if x, ok := FromFloat(-0.0); !ok || !x.IsZero() || x.Neg {
		t.Errorf("FromFloat(-0) = %s, %v", x, ok)
	}
}

func TestValues(t *testing.T) {
	if f, ok := ParseFloat("1_000.5"); !ok || f != 1000.5 {
		t.Errorf("ParseFloat(1_000.5) = %g, %v", f, ok)
	}
	if f, ok := ParseFloat("0x1p-2"); !ok || f != 0.25 {
		t.Errorf("ParseFloat(0x1p-2) = %g, %v", f, ok)
	}
	if _, ok := ParseFloat("1e999"); ok {
		t.Errorf("ParseFloat(1e999) succeeded")
	}
	if _, ok := Round32(1e39); ok {
		t.Errorf("Round32(1e39) succeeded")
	}
	if f, ok := Round32(0.1); !ok || f != float64(float32(0.1)) {
		t.Errorf("Round32(0.1) = %g, %v", f, ok)
	}
	if i, ok := ToInt(MakeFloat(3)); !ok || i.String() != "3" {
		t.Errorf("ToInt(3.0) = %s, %v", i, ok)
	}
	if _, ok := ToInt(MakeFloat(3.5)); ok {
		t.Errorf("ToInt(3.5) succeeded")
	}
	for _, c := range []struct {
		v    Value
		want string
	}{
		{MakeBool(true), "true"},
		{MakeString("a\"b"), `"a\"b"`},
		{MakeInt(FromInt64(-7)), "-7"},
		{MakeFloat(0.1), "0.1"},
		{MakeFloat(1e21), "1e+21"},
		{Value{}, "unknown"},
	} {
		if c.v.String() != c.want {
			t.Errorf("String() = %s, want %s", c.v.String(), c.want)
		}
	}
}
