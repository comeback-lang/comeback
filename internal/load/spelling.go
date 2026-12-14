package load

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/nfc"
)

// alike reports whether two names are one name to some disk: the same but for upper and
// lower case, or for the Unicode form of a letter (ruling of 2026-12-13). A letter such
// as `Ü` can be written with one code point, U+00DC, or with two, `U` and the combining
// diaeresis U+0308; the two look the same, some disks keep them apart as two names, and
// others, as those of macOS do, take them for one. The loader compares names in
// normalization form C, and refuses two names that are alike and not equal, so that a
// program that builds on one system builds on all.
func alike(a string, b string) bool {
	return strings.EqualFold(nfc.String(a), nfc.String(b))
}

// spelling tells how a name is written otherwise than another that is alike to it.
type spelling struct {
	cased   bool     // a letter differs by upper and lower case
	formed  bool     // a letter is written in another Unicode form
	mine    string   // the first letter in another form, as the name writes it
	theirs  string   // that letter as the other name writes it
	letters []string // the letters in another form, in form C, each once
}

// spell compares a name with another that is alike to it, letter by letter.
func spell(name string, other string) spelling {
	s := spelling{}
	mine, theirs := nfc.Pair(name, other)
	for i := 0; i < len(mine); i++ {
		a, b := mine[i], theirs[i]
		na, nb := nfc.String(a), nfc.String(b)
		if a == b || !strings.EqualFold(na, nb) {
			continue
		}
		// In form C the two differ by case alone, if at all. They differ in form when
		// one is written in form C and the other is not, or when neither is and the
		// two are no case of each other: `U` and U+0308 against `u` and U+0308 differ
		// by case alone, and the Kelvin sign U+212A, whose form C is `K`, against `k`
		// by both.
		s.cased = s.cased || na != nb
		if (a == na) == (b == nb) && (a == na || strings.EqualFold(a, b)) {
			continue
		}
		if !s.formed {
			s.formed, s.mine, s.theirs = true, a, b
		}
		letter := nfc.String(a)
		known := false
		for _, l := range s.letters {
			known = known || l == letter
		}
		if !known {
			s.letters = append(s.letters, letter)
		}
	}
	return s
}

// with adds to what a spelling tells what another tells.
func (s spelling) with(other spelling) spelling {
	if !s.formed && other.formed {
		s.mine, s.theirs = other.mine, other.theirs
	}
	s.cased = s.cased || other.cased
	s.formed = s.formed || other.formed
	for _, letter := range other.letters {
		known := false
		for _, l := range s.letters {
			known = known || l == letter
		}
		if !known {
			s.letters = append(s.letters, letter)
		}
	}
	return s
}

// differ says how two names differ, after "differ only": "by upper and lower case", "in
// the Unicode form of `Ü`", or both.
func (s spelling) differ() string {
	switch {
	case s.cased && s.formed:
		return "by upper and lower case and in the Unicode form of " + s.named()
	case s.formed:
		return "in the Unicode form of " + s.named()
	}
	return "by upper and lower case"
}

// alone says how names differ, after "differ from it": "by case alone", "in the Unicode
// form of `Ü` alone", or both.
func (s spelling) alone() string {
	switch {
	case s.cased && s.formed:
		return "by case and the Unicode form of " + s.named() + " alone"
	case s.formed:
		return "in the Unicode form of " + s.named() + " alone"
	}
	return "by case alone"
}

// disk names a disk that takes the names for one: "a disk that takes upper and lower
// case for the same letter", or two forms of a letter, or both.
func (s spelling) disk() string {
	switch {
	case s.cased && s.formed:
		return "a disk that takes upper and lower case for the same letter, and two Unicode forms of a letter for one,"
	case s.formed:
		return "a disk that takes two Unicode forms of a letter for one"
	}
	return "a disk that takes upper and lower case for the same letter"
}

// named lists the letters written in another form: "`Ü`", "`Ü` and `ö`".
func (s spelling) named() string {
	out := ""
	for i, letter := range s.letters {
		switch {
		case i == 0:
		case i == len(s.letters)-1:
			out += " and "
		default:
			out += ", "
		}
		out += "`" + letter + "`"
	}
	return out
}

// points tells how the two names write the first letter in another form, by its code
// points: "`Ü` is U+00DC in the path and U+0055 U+0308 in the name of the directory".
func (s spelling) points(here string, there string) string {
	mine, theirs := nfc.String(s.mine), nfc.String(s.theirs)
	if mine == theirs {
		return "`" + mine + "` is " + nfc.Points(s.mine) + " " + here + " and " + nfc.Points(s.theirs) + " " + there
	}
	return "`" + mine + "` is " + nfc.Points(s.mine) + " " + here + " and `" + theirs + "` is " + nfc.Points(s.theirs) + " " + there
}

// as tells how the other name writes the first letter in another form: "with `Ü` as
// U+00DC".
func (s spelling) as() string {
	return "with `" + nfc.String(s.theirs) + "` as " + nfc.Points(s.theirs)
}

// forms is the sentence that tells what a form is, after the code points of a letter.
const forms = "Unicode lets a text write some letters with one code point or with several, in two forms that look the same"

// moduleHead returns the start of a path that has as many elements as the module path,
// or the empty string when the path has fewer.
func (l *loader) moduleHead(path string) string {
	n := strings.Count(l.module, "/") + 1
	elements := strings.Split(path, "/")
	if len(elements) < n {
		return ""
	}
	return strings.Join(elements[:n], "/")
}

// upper returns a phrase that begins with a lower case letter of ASCII as the start of a
// sentence.
func upper(phrase string) string {
	return strings.ToUpper(phrase[:1]) + phrase[1:]
}
