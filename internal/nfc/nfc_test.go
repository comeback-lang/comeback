package nfc

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestString takes forms that each part of the algorithm decides: a letter and its
// mark, marks in another order, a singleton, a code point that is never composed, a
// mark with no starter, Hangul, and text with nothing to do.
func TestString(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"ascii", "example.com/app/shapes", "example.com/app/shapes"},
		{"already composed", "\u00DCber", "\u00DCber"},
		{"letter and mark", "U\u0308ber", "\u00DCber"},
		{"two marks in either order", "a\u0323\u0302", "\u1EAD"},
		{"two marks the other way", "a\u0302\u0323", "\u1EAD"},
		{"a mark that is blocked", "a\u0301\u0301", "\u00E1\u0301"},
		{"singleton", "\u212B", "\u00C5"},
		{"never composed", "\u0958", "\u0915\u093C"},
		{"mark with no starter", "\u0308a", "\u0308a"},
		{"hangul syllable", "\u1100\u1161\u11A8", "\uAC01"},
		{"hangul as written", "\uAC01", "\uAC01"},
		{"starter then a starter", "ee\u0301", "e\u00E9"},
		{"empty", "", ""},
	}
	for _, c := range cases {
		if got := String(c.in); got != c.want {
			t.Errorf("%s: String(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if !Is(c.want) {
			t.Errorf("%s: Is(%q) is false", c.name, c.want)
		}
	}
}

// TestConformance runs the test file of the Unicode Character Database, when a copy of
// it of the version of the tables is on the disk (CB_UCD, or /usr/share/unicode): for
// each line, c2 is the form C of
// c1, c2 and c3, and c4 that of c4 and c5; and every code point that no line of part 1
// names is its own form C.
func TestConformance(t *testing.T) {
	dir := os.Getenv("CB_UCD")
	if dir == "" {
		dir = "/usr/share/unicode"
	}
	f, err := os.Open(filepath.Join(dir, "NormalizationTest.txt"))
	if err != nil {
		t.Skip("no copy of the Unicode Character Database: " + err.Error())
	}
	defer f.Close()
	named := map[rune]bool{}
	part := ""
	lines := 0
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := s.Text()
		if lines == 0 && part == "" && strings.HasPrefix(line, "# NormalizationTest-") {
			// A system may hold another version of the database than the one the
			// tables were written from, as an older release of Ubuntu does.
			if version := strings.TrimSuffix(strings.TrimPrefix(line, "# NormalizationTest-"), ".txt"); version != UnicodeVersion {
				t.Skipf("the tests in %s are of Unicode %s, and the tables of Unicode %s", dir, version, UnicodeVersion)
			}
			continue
		}
		if strings.HasPrefix(line, "@") {
			part = strings.Fields(line)[0]
			continue
		}
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Split(line, ";")
		if len(fields) < 5 {
			continue
		}
		c := [5]string{}
		for i := 0; i < 5; i++ {
			c[i] = codes(t, fields[i])
		}
		if part == "@Part1" {
			for _, r := range c[0] {
				named[r] = true
			}
		}
		for _, i := range []int{0, 1, 2} {
			if got := String(c[i]); got != c[1] {
				t.Errorf("line %q: form C of c%d is %+q, want %+q", line, i+1, got, c[1])
			}
		}
		for _, i := range []int{3, 4} {
			if got := String(c[i]); got != c[3] {
				t.Errorf("line %q: form C of c%d is %+q, want %+q", line, i+1, got, c[3])
			}
		}
		for _, same := range [][2]int{{0, 1}, {0, 2}, {1, 2}, {3, 4}} {
			a, b := Pair(c[same[0]], c[same[1]])
			if !alike(a, b) {
				t.Errorf("line %q: c%d and c%d pair as %+q and %+q", line, same[0]+1, same[1]+1, a, b)
			}
		}
		lines++
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if lines < 10000 {
		t.Fatalf("only %d lines of tests were read", lines)
	}
	for r := rune(0); r <= 0x10FFFF; r++ {
		if (r >= 0xD800 && r <= 0xDFFF) || named[r] {
			continue
		}
		if got := String(string(r)); got != string(r) {
			t.Errorf("U+%04X is not its own form C: %+q", r, got)
		}
	}
}

// TestPair cuts two names where both are whole and have as many letters of form C, so
// that the piece where they differ is one letter of each.
func TestPair(t *testing.T) {
	cases := []struct {
		a, b   string
		as, bs []string
	}{
		{"shapes", "Shapes", []string{"s", "h", "a", "p", "e", "s"}, []string{"S", "h", "a", "p", "e", "s"}},
		{"\u00DCber", "U\u0308ber", []string{"\u00DC", "b", "e", "r"}, []string{"U\u0308", "b", "e", "r"}},
		{"u\u0308ber", "\u00DCber", []string{"u\u0308", "b", "e", "r"}, []string{"\u00DC", "b", "e", "r"}},
		{"a\u0323\u0302b", "\u1EADb", []string{"a\u0323\u0302", "b"}, []string{"\u1EAD", "b"}},
		{"\u0308a", "\u0308a", []string{"\u0308", "a"}, []string{"\u0308", "a"}},
		{"\u1100\u1161\u11A8\u1100", "\uAC01\u1100", []string{"\u1100\u1161\u11A8", "\u1100"}, []string{"\uAC01", "\u1100"}},
		{"a\u0F73", "a\u0F71\u0F72", []string{"a", "\u0F73"}, []string{"a", "\u0F71\u0F72"}},
		{"\U00016D67\U00016D68", "\U00016D68\U00016D67", []string{"\U00016D67\U00016D68"}, []string{"\U00016D68\U00016D67"}},
		{"ab", "", []string{"ab"}, []string{""}},
		{"", "", []string{}, []string{}},
	}
	for _, c := range cases {
		as, bs := Pair(c.a, c.b)
		if !same(as, c.as) || !same(bs, c.bs) {
			t.Errorf("Pair(%+q, %+q) = %+q, %+q, want %+q, %+q", c.a, c.b, as, bs, c.as, c.bs)
		}
	}
}

func TestPoints(t *testing.T) {
	for in, want := range map[string]string{
		"\u00DC":     "U+00DC",
		"U\u0308":    "U+0055 U+0308",
		"\U0001F600": "U+1F600",
		"":           "",
	} {
		if got := Points(in); got != want {
			t.Errorf("Points(%+q) = %q, want %q", in, got, want)
		}
	}
}

func same(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// alike reports whether two lists of pieces are as long and each piece of one is the
// same in form C as the other's.
func alike(a []string, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if String(a[i]) != String(b[i]) {
			return false
		}
	}
	return true
}

func codes(t *testing.T, field string) string {
	t.Helper()
	var b strings.Builder
	for _, hex := range strings.Fields(field) {
		v, err := strconv.ParseInt(hex, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteRune(rune(v))
	}
	return b.String()
}
