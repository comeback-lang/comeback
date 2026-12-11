// Package constant holds the values of constant expressions: exact integers of up to
// 256 bits, floating point numbers, strings and booleans.
//
// Go requires a compiler to represent integer constants with at least 256 bits, and this
// package gives exactly that. An operation whose result needs more reports it, and the
// checker turns that into a diagnostic. Floating point constants are held as float64,
// which is less than Go asks for; the limit is documented in the specification.
package constant

import (
	"math"
	"strconv"
)

// limbs is the number of 32 bit digits of an integer's magnitude.
const limbs = 8

// Bits is the number of bits an integer's magnitude may have.
const Bits = limbs * 32

// Int is an integer between -(2^256 - 1) and 2^256 - 1, as a sign and a magnitude. Mag
// holds the magnitude in 32 bit digits, the lowest first. Zero is never negative.
type Int struct {
	Neg bool
	Mag [limbs]uint32
}

// FromUint64 returns v as an Int.
func FromUint64(v uint64) Int {
	x := Int{}
	x.Mag[0] = uint32(v)
	x.Mag[1] = uint32(v >> 32)
	return x
}

// FromInt64 returns v as an Int.
func FromInt64(v int64) Int {
	if v >= 0 {
		return FromUint64(uint64(v))
	}
	x := FromUint64(uint64(-(v + 1)) + 1)
	x.Neg = true
	return x
}

// IsZero reports whether x is 0.
func (x Int) IsZero() bool {
	for _, d := range x.Mag {
		if d != 0 {
			return false
		}
	}
	return true
}

// Sign returns -1, 0 or 1.
func (x Int) Sign() int {
	switch {
	case x.IsZero():
		return 0
	case x.Neg:
		return -1
	}
	return 1
}

func cmpMag(a [limbs]uint32, b [limbs]uint32) int {
	for i := limbs - 1; i >= 0; i-- {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// addMag returns a + b and whether the sum needed more than 256 bits.
func addMag(a [limbs]uint32, b [limbs]uint32) ([limbs]uint32, bool) {
	sum := [limbs]uint32{}
	carry := uint64(0)
	for i := 0; i < limbs; i++ {
		t := uint64(a[i]) + uint64(b[i]) + carry
		sum[i] = uint32(t)
		carry = t >> 32
	}
	return sum, carry != 0
}

// subMag returns a - b modulo 2^256. The result is exact when a >= b.
func subMag(a [limbs]uint32, b [limbs]uint32) [limbs]uint32 {
	diff := [limbs]uint32{}
	borrow := uint64(0)
	for i := 0; i < limbs; i++ {
		t := uint64(a[i]) - uint64(b[i]) - borrow
		diff[i] = uint32(t)
		borrow = (t >> 32) & 1
	}
	return diff
}

func normal(neg bool, mag [limbs]uint32) Int {
	x := Int{Neg: neg, Mag: mag}
	if x.IsZero() {
		x.Neg = false
	}
	return x
}

// Cmp returns -1, 0 or 1 as x is less than, equal to or greater than y.
func Cmp(x Int, y Int) int {
	switch {
	case x.Neg && !y.Neg:
		return -1
	case !x.Neg && y.Neg:
		return 1
	case x.Neg:
		return cmpMag(y.Mag, x.Mag)
	}
	return cmpMag(x.Mag, y.Mag)
}

// Neg returns -x.
func Neg(x Int) Int {
	return normal(!x.Neg, x.Mag)
}

// Add returns x + y. The second result is false when the sum does not fit.
func Add(x Int, y Int) (Int, bool) {
	if x.Neg == y.Neg {
		sum, over := addMag(x.Mag, y.Mag)
		if over {
			return Int{}, false
		}
		return normal(x.Neg, sum), true
	}
	if cmpMag(x.Mag, y.Mag) >= 0 {
		return normal(x.Neg, subMag(x.Mag, y.Mag)), true
	}
	return normal(y.Neg, subMag(y.Mag, x.Mag)), true
}

// Sub returns x - y. The second result is false when the difference does not fit.
func Sub(x Int, y Int) (Int, bool) {
	return Add(x, Neg(y))
}

// Mul returns x * y. The second result is false when the product does not fit.
func Mul(x Int, y Int) (Int, bool) {
	wide := [2 * limbs]uint32{}
	for i := 0; i < limbs; i++ {
		carry := uint64(0)
		for j := 0; j < limbs; j++ {
			t := uint64(x.Mag[i])*uint64(y.Mag[j]) + uint64(wide[i+j]) + carry
			wide[i+j] = uint32(t)
			carry = t >> 32
		}
		wide[i+limbs] = uint32(carry)
	}
	mag := [limbs]uint32{}
	for i := 0; i < limbs; i++ {
		mag[i] = wide[i]
		if wide[i+limbs] != 0 {
			return Int{}, false
		}
	}
	return normal(x.Neg != y.Neg, mag), true
}

// divMag returns the quotient and the remainder of a / b, for b not zero.
func divMag(a [limbs]uint32, b [limbs]uint32) ([limbs]uint32, [limbs]uint32) {
	q := [limbs]uint32{}
	r := [limbs]uint32{}
	for i := Bits - 1; i >= 0; i-- {
		out := r[limbs-1] >> 31
		for j := limbs - 1; j > 0; j-- {
			r[j] = r[j]<<1 | r[j-1]>>31
		}
		r[0] = r[0]<<1 | (a[i/32]>>(uint(i)%32))&1
		if out != 0 || cmpMag(r, b) >= 0 {
			r = subMag(r, b)
			q[i/32] |= 1 << (uint(i) % 32)
		}
	}
	return q, r
}

// Quo returns x / y truncated toward zero, as Go divides integers. y must not be zero.
func Quo(x Int, y Int) Int {
	q, _ := divMag(x.Mag, y.Mag)
	return normal(x.Neg != y.Neg, q)
}

// Rem returns the remainder of x / y, which has the sign of x. y must not be zero.
func Rem(x Int, y Int) Int {
	_, r := divMag(x.Mag, y.Mag)
	return normal(x.Neg, r)
}

// twos is an integer in two's complement with one digit more than a magnitude has, so
// that every Int fits with its sign.
type twos [limbs + 1]uint32

func toTwos(x Int) twos {
	t := twos{}
	for i := 0; i < limbs; i++ {
		t[i] = x.Mag[i]
	}
	if !x.Neg {
		return t
	}
	carry := uint64(1)
	for i := 0; i <= limbs; i++ {
		v := uint64(^t[i]) + carry
		t[i] = uint32(v)
		carry = v >> 32
	}
	return t
}

func fromTwos(t twos) (Int, bool) {
	neg := t[limbs]>>31 != 0
	if neg {
		carry := uint64(1)
		for i := 0; i <= limbs; i++ {
			v := uint64(^t[i]) + carry
			t[i] = uint32(v)
			carry = v >> 32
		}
	}
	if t[limbs] != 0 {
		return Int{}, false
	}
	mag := [limbs]uint32{}
	for i := 0; i < limbs; i++ {
		mag[i] = t[i]
	}
	return normal(neg, mag), true
}

// And returns x & y, with negative numbers in two's complement of unlimited width, as
// Go defines the bitwise operators on constants.
func And(x Int, y Int) (Int, bool) {
	a, b := toTwos(x), toTwos(y)
	for i := 0; i <= limbs; i++ {
		a[i] &= b[i]
	}
	return fromTwos(a)
}

// Or returns x | y.
func Or(x Int, y Int) (Int, bool) {
	a, b := toTwos(x), toTwos(y)
	for i := 0; i <= limbs; i++ {
		a[i] |= b[i]
	}
	return fromTwos(a)
}

// Xor returns x ^ y.
func Xor(x Int, y Int) (Int, bool) {
	a, b := toTwos(x), toTwos(y)
	for i := 0; i <= limbs; i++ {
		a[i] ^= b[i]
	}
	return fromTwos(a)
}

// AndNot returns x &^ y.
func AndNot(x Int, y Int) (Int, bool) {
	a, b := toTwos(x), toTwos(y)
	for i := 0; i <= limbs; i++ {
		a[i] &= ^b[i]
	}
	return fromTwos(a)
}

// Not returns ^x, which is -x - 1.
func Not(x Int) (Int, bool) {
	return Sub(Neg(x), FromInt64(1))
}

// BitLen returns the number of bits of the magnitude of x; 0 for 0.
func (x Int) BitLen() int {
	for i := limbs - 1; i >= 0; i-- {
		if x.Mag[i] != 0 {
			n := 0
			for d := x.Mag[i]; d != 0; d >>= 1 {
				n++
			}
			return i*32 + n
		}
	}
	return 0
}

// Shl returns x << n. The second result is false when the result does not fit.
func Shl(x Int, n uint) (Int, bool) {
	if x.IsZero() {
		return x, true
	}
	if n >= Bits || x.BitLen()+int(n) > Bits {
		return Int{}, false
	}
	whole, part := int(n/32), n%32
	mag := [limbs]uint32{}
	for i := limbs - 1; i >= whole; i-- {
		v := x.Mag[i-whole] << part
		if part != 0 && i-whole-1 >= 0 {
			v |= x.Mag[i-whole-1] >> (32 - part)
		}
		mag[i] = v
	}
	return normal(x.Neg, mag), true
}

func shrMag(a [limbs]uint32, n uint) [limbs]uint32 {
	mag := [limbs]uint32{}
	if n >= Bits {
		return mag
	}
	whole, part := int(n/32), n%32
	for i := 0; i+whole < limbs; i++ {
		v := a[i+whole] >> part
		if part != 0 && i+whole+1 < limbs {
			v |= a[i+whole+1] << (32 - part)
		}
		mag[i] = v
	}
	return mag
}

// Shr returns x >> n, rounding toward negative infinity as an arithmetic shift does.
func Shr(x Int, n uint) Int {
	if !x.Neg {
		return normal(false, shrMag(x.Mag, n))
	}
	// For a negative x, x >> n is -(((-x - 1) >> n) + 1).
	one := FromUint64(1)
	less := subMag(x.Mag, one.Mag)
	shifted, _ := addMag(shrMag(less, n), one.Mag)
	return normal(true, shifted)
}

// Fits reports whether x is a value of an integer type with the given number of bits.
func (x Int) Fits(bits int, signed bool) bool {
	switch {
	case !signed:
		return !x.Neg && x.BitLen() <= bits
	case !x.Neg:
		return x.BitLen() <= bits-1
	}
	// The smallest value of a signed type is -(2^(bits-1)): one bit set, at bits-1.
	less := subMag(x.Mag, FromUint64(1).Mag)
	return normal(false, less).BitLen() <= bits-1
}

// Uint64 returns the low 64 bits of x in two's complement.
func (x Int) Uint64() uint64 {
	v := uint64(x.Mag[0]) | uint64(x.Mag[1])<<32
	if x.Neg {
		return -v
	}
	return v
}

// String returns x in decimal.
func (x Int) String() string {
	if x.IsZero() {
		return "0"
	}
	// Peel off nine decimal digits at a time, the lowest first.
	groups := []string{}
	mag := x.Mag
	for {
		rem := uint64(0)
		zero := true
		for i := limbs - 1; i >= 0; i-- {
			cur := rem<<32 | uint64(mag[i])
			mag[i] = uint32(cur / 1000000000)
			rem = cur % 1000000000
			if mag[i] != 0 {
				zero = false
			}
		}
		groups = append(groups, strconv.FormatUint(rem, 10))
		if zero {
			break
		}
	}
	text := ""
	if x.Neg {
		text = "-"
	}
	for i := len(groups) - 1; i >= 0; i-- {
		group := groups[i]
		if i != len(groups)-1 {
			for len(group) < 9 {
				group = "0" + group
			}
		}
		text += group
	}
	return text
}

// Float returns the float64 nearest to x.
func (x Int) Float() float64 {
	if x.BitLen() <= 64 {
		f := float64(uint64(x.Mag[0]) | uint64(x.Mag[1])<<32)
		if x.Neg {
			return -f
		}
		return f
	}
	f, err := strconv.ParseFloat(x.String(), 64)
	if err != nil {
		panic("constant: the decimal form of an integer did not parse as a float")
	}
	return f
}

// Float32 returns the float32 nearest to x, as a float64: x is rounded once, from its
// exact value. The second result is false when x is too large for a float32.
func (x Int) Float32() (float64, bool) {
	f, err := strconv.ParseFloat(x.String(), 32)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// FromFloat returns f as an Int. The second result is false when f is not an integer
// that fits.
func FromFloat(f float64) (Int, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return Int{}, false
	}
	if f == 0 {
		return Int{}, true
	}
	frac, exp := math.Frexp(math.Abs(f))
	// frac is in [0.5, 1), so frac * 2^53 is an integer below 2^53, and f is that
	// integer times 2^(exp - 53).
	mant := FromUint64(uint64(math.Ldexp(frac, 53)))
	x := mant
	if exp >= 53 {
		shifted, ok := Shl(mant, uint(exp-53))
		if !ok {
			return Int{}, false
		}
		x = shifted
	} else {
		x = Shr(mant, uint(53-exp))
	}
	return normal(f < 0, x.Mag), true
}

// ParseInt reads an integer literal in Go's syntax: decimal, or with one of the prefixes
// 0x, 0o, 0b, or a leading 0 for octal, and with underscores between digits. The lexer
// has checked the form. The second result is false when the value does not fit.
func ParseInt(text string) (Int, bool) {
	base := uint64(10)
	digits := text
	if len(text) >= 2 && text[0] == '0' {
		switch text[1] {
		case 'x', 'X':
			base = 16
			digits = text[2:]
		case 'o', 'O':
			base = 8
			digits = text[2:]
		case 'b', 'B':
			base = 2
			digits = text[2:]
		default:
			base = 8
			digits = text[1:]
		}
	}
	x := Int{}
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		d := uint64(0)
		switch {
		case c == '_':
			continue
		case c >= '0' && c <= '9':
			d = uint64(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint64(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint64(c-'A') + 10
		default:
			return Int{}, false
		}
		if d >= base {
			return Int{}, false
		}
		carry := d
		for j := 0; j < limbs; j++ {
			t := uint64(x.Mag[j])*base + carry
			x.Mag[j] = uint32(t)
			carry = t >> 32
		}
		if carry != 0 {
			return Int{}, false
		}
	}
	return x, true
}
