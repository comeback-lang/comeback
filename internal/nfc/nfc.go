// Package nfc puts text in Unicode normalization form C, the form in which a letter
// that has a code point of its own is written with it: `Ü` as U+00DC, and not as `U`
// followed by U+0308, the combining diaeresis.
//
// The loader compares the elements of an import path with the names of directories in
// this form (ruling of 2026-12-13): some disks keep a name in the form it was written
// in, and others, as those of macOS have done, in another, so two names that look the
// same may be two names or one. The tables come from the Unicode Character Database,
// through tools/ucdgen; the syllables of Hangul are composed by their formula.
package nfc

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// classRange is a range of code points with one canonical combining class.
type classRange struct {
	lo    rune
	hi    rune
	class uint8
}

// decomposition is the canonical decomposition of a code point: one code point, with
// b set to -1, or two.
type decomposition struct {
	r rune
	a rune
	b rune
}

// composition is a pair of code points that composes into one.
type composition struct {
	a rune
	b rune
	c rune
}

// The syllables of Hangul, from section 3.12 of the Unicode Standard.
const (
	sBase  = 0xAC00
	lBase  = 0x1100
	vBase  = 0x1161
	tBase  = 0x11A7
	lCount = 19
	vCount = 21
	tCount = 28
	nCount = vCount * tCount
	sCount = lCount * nCount
)

// String returns s in normalization form C. Text that is already in that form, as all
// of ASCII is, comes back as it is.
func String(s string) string {
	if ascii(s) {
		return s
	}
	runes := []rune{}
	for _, r := range s {
		runes = decompose(r, runes)
	}
	order(runes)
	return string(compose(runes))
}

// Is reports whether s is in normalization form C.
func Is(s string) bool {
	return String(s) == s
}

// Class returns the canonical combining class of a code point: 0 for a starter, which
// begins a letter, and the place among the marks that follow it otherwise.
func Class(r rune) uint8 {
	lo, hi := 0, len(classes)
	for lo < hi {
		mid := (lo + hi) / 2
		switch {
		case r < classes[mid].lo:
			hi = mid
		case r > classes[mid].hi:
			lo = mid + 1
		default:
			return classes[mid].class
		}
	}
	return 0
}

// Pair splits two texts into as many pieces, so that each piece of one is the same in
// form C as the piece of the other when the two texts are, or the same but for case
// when they are that. It cuts both texts only where normalization joins nothing across
// the cut and where both have written as many code points of form C: a letter with its
// marks, or the letters that compose with each other, as a syllable of Hangul with its
// vowel. So the pieces of two names show the letter one writes otherwise than the
// other. The pieces of texts that are not alike are of no use.
func Pair(a string, b string) ([]string, []string) {
	as, bs := []string{}, []string{}
	for a != "" && b != "" {
		i, j := cut(a, b)
		as = append(as, a[:i])
		bs = append(bs, b[:j])
		a, b = a[i:], b[j:]
	}
	if a != "" || b != "" {
		as = append(as, a)
		bs = append(bs, b)
	}
	return as, bs
}

// cut returns the first place in each of two texts where both can be cut: normalization
// joins nothing across it, and the two pieces before it make as many code points of form
// C. It returns the ends of both when there is no such place before them.
func cut(a string, b string) (int, int) {
	for i, r := range a {
		ia := i + utf8.RuneLen(r)
		if ia == len(a) || !apart(a, ia) {
			continue
		}
		n := utf8.RuneCountInString(String(a[:ia]))
		for j, q := range b {
			jb := j + utf8.RuneLen(q)
			if jb < len(b) && utf8.RuneCountInString(String(b[:jb])) == n && apart(b, jb) {
				return ia, jb
			}
		}
	}
	return len(a), len(b)
}

// apart reports whether normalization joins nothing across a place in a text: the form
// C of the text is that of the part before the place followed by that of the rest.
func apart(s string, at int) bool {
	return String(s[:at])+String(s[at:]) == String(s)
}

// Points shows the code points of s as Unicode writes them, one after the other: "U+0055
// U+0308" for `U` followed by the combining diaeresis.
func Points(s string) string {
	out := ""
	for _, r := range s {
		hex := strconv.FormatInt(int64(r), 16)
		if out != "" {
			out += " "
		}
		out += "U+" + strings.Repeat("0", max(4-len(hex), 0)) + strings.ToUpper(hex)
	}
	return out
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// decompose appends the full canonical decomposition of a code point to out.
func decompose(r rune, out []rune) []rune {
	if r >= sBase && r < sBase+sCount {
		index := r - sBase
		out = append(out, lBase+index/nCount, vBase+(index%nCount)/tCount)
		if t := index % tCount; t != 0 {
			out = append(out, tBase+t)
		}
		return out
	}
	lo, hi := 0, len(decompositions)
	for lo < hi {
		mid := (lo + hi) / 2
		switch {
		case r < decompositions[mid].r:
			hi = mid
		case r > decompositions[mid].r:
			lo = mid + 1
		default:
			d := decompositions[mid]
			out = decompose(d.a, out)
			if d.b >= 0 {
				out = decompose(d.b, out)
			}
			return out
		}
	}
	out = append(out, r)
	return out
}

// order puts the marks after each starter in the canonical order: by their combining
// class, and those of one class as they were written.
func order(runes []rune) {
	for i := 1; i < len(runes); i++ {
		class := Class(runes[i])
		if class == 0 {
			continue
		}
		for j := i; j > 0; j-- {
			before := Class(runes[j-1])
			if before <= class {
				break
			}
			runes[j-1], runes[j] = runes[j], runes[j-1]
		}
	}
}

// compose joins each starter with the marks and the letters after it that compose with
// it and are not blocked: no starter stands between them, and no mark of the same class
// or a higher one.
func compose(runes []rune) []rune {
	if len(runes) == 0 {
		return runes
	}
	out := []rune{runes[0]}
	starter := 0
	last := int(Class(runes[0]))
	if last != 0 {
		// A text that begins with a mark has no starter for it to join.
		last = 256
	}
	for i := 1; i < len(runes); i++ {
		r := runes[i]
		class := int(Class(r))
		if c, ok := pair(out[starter], r); ok && (last < class || last == 0) {
			out[starter] = c
			continue
		}
		if class == 0 {
			starter = len(out)
		}
		last = class
		out = append(out, r)
	}
	return out
}

// pair returns the code point that two compose into, if they do.
func pair(a rune, b rune) (rune, bool) {
	if a >= lBase && a < lBase+lCount && b >= vBase && b < vBase+vCount {
		return sBase + ((a-lBase)*vCount+(b-vBase))*tCount, true
	}
	if a >= sBase && a < sBase+sCount && (a-sBase)%tCount == 0 && b > tBase && b < tBase+tCount {
		return a + (b - tBase), true
	}
	lo, hi := 0, len(compositions)
	for lo < hi {
		mid := (lo + hi) / 2
		c := compositions[mid]
		switch {
		case a < c.a || (a == c.a && b < c.b):
			hi = mid
		case a > c.a || (a == c.a && b > c.b):
			lo = mid + 1
		default:
			return c.c, true
		}
	}
	return 0, false
}
