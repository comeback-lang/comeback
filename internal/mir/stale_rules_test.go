package mir

import (
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// The tests of this file take the rules of the third pass one at a time, with reaches
// and lists that are written out by hand. The tests of whole functions say that the
// pass finds a mistake or does not; these say which rule decides, so that a rule that
// is changed by mistake is noticed where no program of the tests happens to need it.

// fieldsOf returns the place that some fields lead to from a local.
func fieldsOf(root int32, fields ...int) Place {
	p := Place{Root: root, Proj: []Proj{}}
	for _, f := range fields {
		p = Field(p, f)
	}
	return p
}

// steps returns the steps that some fields make.
func steps(fields ...int) []Proj {
	return fieldsOf(0, fields...).Proj
}

// fact returns a fact about a borrow as the tests write it: the fewest and the most
// places it was given, and where it was given the last. The row of statements is not
// known, and the count is one from the first place of the borrow.
func fact(d int32, fewest int32, most int32, at int32) []int32 {
	return []int32{d, fewest, most, at, 0, 1}
}

// factsOf returns several facts as one list.
func factsOf(facts ...[]int32) []int32 {
	out := []int32{}
	for _, f := range facts {
		out = append(out, f...)
	}
	return out
}

// TestFactsOfABorrow checks how the facts of a place are kept: one fact for a borrow, in
// the rising order of the borrows; a count that goes up at both ends when the borrow is
// given another place, and stops at maxGiven; the statement that gave it the last, and
// the number of the row of statements, which is another one after each; a fact that is
// dropped when the borrow starts anew; and the facts that hold of two places at once.
func TestFactsOfABorrow(t *testing.T) {
	one := withFact([]int32{}, 5, 0, 0, 70, 700, 1)
	two := withFact(one, 2, 0, 0, 80, 800, 1)
	three := withFact(two, 9, 1, 2, 90, 900, 0)
	if want := []int32{2, 0, 0, 80, 800, 1, 5, 0, 0, 70, 700, 1, 9, 1, 2, 90, 900, 0}; !sameNumbers(three, want) {
		t.Errorf("three facts: %v, want %v", three, want)
	}
	if again := withFact(three, 5, 3, 3, 99, 990, 1); !sameNumbers(again, three) {
		t.Errorf("a second fact about one borrow: %v", again)
	}
	full := []int32{}
	for d := int32(0); d < maxFacts; d++ {
		full = withFact(full, d, 0, 0, 1, 1, 1)
	}
	if more := withFact(full, 1000, 0, 0, 1, 1, 1); len(more) != factSize*maxFacts {
		t.Errorf("facts that are full took one more: %d numbers", len(more))
	}

	moved, other := factsBefore(three, 5, false, 71)
	if want := []int32{2, 0, 0, 80, 800, 1, 5, 1, 1, 71, rowAfter(700, 71), 1, 9, 1, 2, 90, 900, 0}; !other || !sameNumbers(moved, want) {
		t.Errorf("a borrow given another place: %v %v, want %v", moved, other, want)
	}
	if same, other := factsBefore(three, 7, false, 71); other || !sameNumbers(same, three) {
		t.Errorf("a borrow that no fact is about: %v %v", same, other)
	}
	if fewer, other := factsBefore(three, 5, true, 71); !other || !sameNumbers(fewer, []int32{2, 0, 0, 80, 800, 1, 9, 1, 2, 90, 900, 0}) {
		t.Errorf("a borrow that starts anew: %v %v", fewer, other)
	}
	if marked, _ := factsBefore(three, 9, false, 91); !sameNumbers(marked, []int32{2, 0, 0, 80, 800, 1, 5, 0, 0, 70, 700, 1, 9, 2, 3, 91, rowAfter(900, 91), 0}) {
		t.Errorf("a fact whose count is not one from the first place: %v", marked)
	}
	top, _ := factsBefore([]int32{5, maxGiven - 1, maxGiven, 70, 0, 1}, 5, false, 71)
	if want := []int32{5, maxGiven, maxGiven, 71, 0, 1}; !sameNumbers(top, want) {
		t.Errorf("a count at its limit, and a row that is not known: %v, want %v", top, want)
	}
	top, _ = factsBefore(top, 5, false, 72)
	if want := []int32{5, maxGiven, maxGiven, 72, 0, 1}; !sameNumbers(top, want) {
		t.Errorf("a count past its limit: %v, want %v", top, want)
	}
	// Two rows of statements have two numbers, also where they end alike, and no row
	// has the number that says a row is not known.
	if rowAfter(rowAfter(1, 5), 9) == rowAfter(rowAfter(1, 6), 9) || rowAfter(1, 5) == rowAfter(1, 6) || rowAfter(1, 5) == 0 || rowAfter(0, 5) != 0 {
		t.Errorf("the numbers of rows of statements: %d %d %d", rowAfter(rowAfter(1, 5), 9), rowAfter(rowAfter(1, 6), 9), rowAfter(0, 5))
	}

	a := []int32{2, 1, 1, 80, 800, 1, 5, 0, 0, 70, 700, 1, 9, 3, 3, 90, 900, 1}
	b := []int32{5, 2, 4, 70, 701, 1, 9, 1, 1, 91, 900, 0}
	if got, want := bothFacts(a, b), []int32{5, 0, 4, 70, 0, 1, 9, 1, 3, 0, 900, 0}; !sameNumbers(got, want) {
		t.Errorf("the facts of both: %v, want %v", got, want)
	}
	if !sameFacts(a, a) || sameFacts(a, b) || sameFacts(a, []int32{2, 1, 1, 80, 800, 1, 5, 0, 0, 70, 700, 1, 9, 3, 3, 91, 900, 1}) {
		t.Errorf("sameFacts does not tell lists of facts apart")
	}
}

// now is what a list has of a borrow that stands where it stood, and then what it has of one
// that the statement at 10 gave so many places since.
func now(d int32, stem int32, off int32) stand {
	return stand{d: d, stem: stem, off: off}
}

func then(d int32, stem int32, off int32, back int32) stand {
	b := now(d, stem, off)
	for b.back = 0; b.back < back; b.back++ {
		b.gave[b.back] = 10
	}
	return b
}

// anew is a borrow of a list that referred to nothing for a time since.
func anew(b stand) stand {
	b.old = true
	return b
}

// TestPlacesThatAreNeverMetOnOneWay checks apart: two facts about one borrow that cannot
// both hold, by the count, by the statement or by the row of statements, and a fact that
// the borrow was given fewer places than the list of the other place says, which only a
// count from the first place of the borrow says. Everything else is not apart: the
// pass then goes by the places and the lists.
func TestPlacesThatAreNeverMetOnOneWay(t *testing.T) {
	cases := []struct {
		name   string
		facts  []int32
		others []int32
		made   []stand
		apart  bool
	}{
		{"one count and another", fact(3, 1, 1, 10), fact(3, 2, 2, 10), []stand{}, true},
		{"two ranges that meet", fact(3, 1, 2, 10), fact(3, 2, 4, 10), []stand{}, false},
		{"a count below one that is open at the top", fact(3, 2, 2, 10), fact(3, maxGiven, maxGiven, 10), []stand{}, true},
		{"two counts that are open at the top", fact(3, maxGiven, maxGiven, 10), fact(3, maxGiven, maxGiven, 10), []stand{}, false},
		{"a range that is open at the top and a count in it", fact(3, 2, maxGiven, 10), fact(3, 5, 5, 10), []stand{}, false},
		{"two statements", fact(3, 1, 1, 10), fact(3, 1, 1, 11), []stand{}, true},
		{"a statement that is not known", fact(3, 1, 1, 0), fact(3, 1, 1, 11), []stand{}, false},
		{"facts about two borrows", fact(3, 1, 1, 10), fact(4, 2, 2, 11), []stand{}, false},
		{"no facts", []int32{}, fact(3, 1, 1, 10), []stand{}, false},
		{"a first place, and a place reached before the borrow was given another", fact(3, 0, 0, 10), []int32{}, []stand{then(3, 1, 0, 1)}, true},
		{"a second place, and a place reached before the borrow was given another", fact(3, 1, 1, 10), []int32{}, []stand{then(3, 1, 0, 1)}, false},
		{"a second place, and a place reached before the borrow was given two", fact(3, 1, 1, 10), []int32{}, []stand{then(3, 1, 0, 2)}, true},
		{"a first or second place, and a place reached before the borrow was given two", fact(3, 0, 1, 10), []int32{}, []stand{then(3, 1, 0, 2)}, true},
		{"a third place, and a place reached before the borrow was given two", fact(3, 2, 2, 10), []int32{}, []stand{then(3, 1, 0, 2)}, false},
		{"a place of any count, and a place reached longer ago than the list counts", fact(3, 2, maxGiven, 10), []int32{}, []stand{{d: 3, back: farBack}}, false},
		{"a third place, and a place reached longer ago than the list counts", fact(3, 2, 2, 10), []int32{}, []stand{{d: 3, back: farBack}}, true},
		{"a first place, and a place reached at a time the list does not know", fact(3, 0, 0, 10), []int32{}, []stand{{d: 3, back: unknownBack}}, false},
		{"a first place, and a place reached through another borrow", fact(3, 0, 0, 10), []int32{}, []stand{then(4, 1, 0, 1)}, false},
		{"a first place, and a place reached through the borrow where it stands", fact(3, 0, 0, 10), []int32{}, []stand{now(3, 1, 0)}, false},
		{"a second place given by another statement than the list says", fact(3, 1, 1, 11), []int32{}, []stand{then(3, 1, 0, 1)}, true},
		{"a second place given by a statement that is not known", fact(3, 1, 1, 0), []int32{}, []stand{then(3, 1, 0, 1)}, false},
		{"a first place, and a place reached before the borrow referred to nothing", fact(3, 0, 0, 10), []int32{}, []stand{anew(then(3, 1, 0, 1))}, false},
		{"two rows of statements", []int32{3, 1, 1, 10, 500, 1}, []int32{3, 1, 1, 10, 501, 1}, []stand{}, true},
		{"one row of statements", []int32{3, 1, 1, 10, 500, 1}, []int32{3, 1, 1, 10, 500, 1}, []stand{}, false},
		{"a row of statements that is not known", []int32{3, 1, 1, 10, 500, 1}, []int32{3, 1, 1, 10, 0, 1}, []stand{}, false},
		{"a count that is not one from the first place, and a place reached before the borrow was given another", []int32{3, 0, 0, 10, 0, 0}, []int32{}, []stand{then(3, 1, 0, 1)}, false},
		{"a count that is not one from the first place, and a place reached before the borrow was given two", []int32{3, 1, 1, 10, 0, 0}, []int32{}, []stand{then(3, 1, 0, 2)}, false},
		{"a count that is not one from the first place, and another count", []int32{3, 1, 1, 10, 0, 0}, fact(3, 2, 2, 10), []stand{}, true},
	}
	for _, c := range cases {
		a := reach{place: fieldsOf(0, 1), facts: c.facts, made: []stand{}}
		b := reach{place: fieldsOf(0, 1), facts: c.others, made: c.made}
		if apart(a, b) != c.apart || apart(b, a) != c.apart {
			t.Errorf("%s: apart is %v and %v the other way round, want %v", c.name, apart(a, b), apart(b, a), c.apart)
		}
		// Where the facts say nothing, the write changes the reach: the places are the same.
		if struck(a, b) == c.apart {
			t.Errorf("%s: struck is %v", c.name, struck(a, b))
		}
	}
}

// byStatements is now for a borrow that these statements gave a place each since, the last
// one first.
func byStatements(d int32, stem int32, off int32, gave ...int32) stand {
	b := now(d, stem, off)
	b.back = int32(copy(b.gave[:], gave))
	return b
}

// TestListsOfTwoWays checks apart for what two lists say of the statements that gave a
// borrow its places: they are the same as far as both go, or the lists are of two ways.
func TestListsOfTwoWays(t *testing.T) {
	cases := []struct {
		name  string
		one   stand
		other stand
		apart bool
	}{
		{"one place back, by one statement", byStatements(3, 1, 0, 10), byStatements(3, 1, 0, 10), false},
		{"one place back, by two statements", byStatements(3, 1, 0, 10), byStatements(3, 1, 0, 11), true},
		{"one and two places back, and the last statement is the same", byStatements(3, 1, 0, 10), byStatements(3, 1, 0, 10, 11), false},
		{"one and two places back, and the last statement is not", byStatements(3, 1, 0, 11), byStatements(3, 1, 0, 10, 11), true},
		{"two and three places back, and the statement before the last is not the same", byStatements(3, 1, 0, 10, 12), byStatements(3, 1, 0, 10, 11, 12), true},
		{"where the borrow stands, and two places back", now(3, 1, 0), byStatements(3, 1, 0, 10, 11), false},
		{"two borrows", byStatements(3, 1, 0, 10), byStatements(4, 1, 0, 11), false},
		{"longer ago than the list counts", stand{d: 3, back: farBack}, byStatements(3, 1, 0, 11), false},
	}
	for _, c := range cases {
		a, b := reach{place: fieldsOf(0, 1), made: []stand{c.one}}, reach{place: fieldsOf(0, 1), made: []stand{c.other}}
		if apart(a, b) != c.apart || apart(b, a) != c.apart {
			t.Errorf("%s: apart is %v and %v the other way round, want %v", c.name, apart(a, b), apart(b, a), c.apart)
		}
	}
}

// TestBorrowThatTheListLostCountOf checks what is said of two places that were reached through
// one borrow where it is not known of both where the borrow stood: that they meet is not
// said, whatever the places are, and a borrow that is known of both decides as ever.
func TestBorrowThatTheListLostCountOf(t *testing.T) {
	place := fieldsOf(0, 1)
	for _, lost := range []stand{{d: 2, back: farBack}, {d: 2, back: unknownBack}} {
		one, other := reach{place: place, made: []stand{lost}}, reach{place: place, made: []stand{then(2, 1, 0, 1)}}
		if !unsure(one, other) || !unsure(other, one) || struck(one, other) || struck(other, one) {
			t.Errorf("one borrow, %d places back on one side: unsure %v, struck %v", lost.back, unsure(one, other), struck(one, other))
		}
		other.made = []stand{now(3, 1, 0)}
		if unsure(one, other) || !struck(one, other) {
			t.Errorf("two borrows, one of them %d places back: unsure %v, struck %v", lost.back, unsure(one, other), struck(one, other))
		}
		one.made, other.made = []stand{lost, now(3, 1, 0)}, []stand{lost, now(3, 1, 0)}
		if !struck(one, other) {
			t.Errorf("a borrow that is known of both, beside one %d places back, does not decide", lost.back)
		}
		if !byWayOf([]stand{now(3, 1, 0), lost}, 2) || !byWayOf([]stand{now(3, 1, 0), lost}, 3) || byWayOf([]stand{then(2, 1, 0, 2)}, 2) || byWayOf([]stand{now(3, 1, 0)}, 2) {
			t.Errorf("anyTime does not find the borrow %d places back, or finds another", lost.back)
		}
	}
	if unsure(reach{made: []stand{then(2, 1, 0, 1)}}, reach{made: []stand{then(2, 1, 0, 2)}}) {
		t.Errorf("one borrow at two places that are known is unsure")
	}
}

// TestDeferredCallThatWasHeldBackBefore checks heldBefore: of two calls that reach their
// places by one borrow, the one that took the borrow more places back was held back first.
func TestDeferredCallThatWasHeldBackBefore(t *testing.T) {
	call := func(by int32, led int32, made ...stand) reach {
		return reach{place: fieldsOf(0, 1), by: by, led: led, made: made}
	}
	cases := []struct {
		name   string
		first  reach
		second reach
		before bool
	}{
		{"two places back and one", call(3, 0, then(2, 1, 0, 2)), call(3, 0, then(2, 1, 0, 1)), true},
		{"one place back and two", call(3, 0, then(2, 1, 0, 1)), call(3, 0, then(2, 1, 0, 2)), false},
		{"the same place", call(3, 0, then(2, 1, 0, 1)), call(3, 0, then(2, 1, 0, 1)), false},
		{"the last place by the borrow counts", call(3, 0, then(2, 0, 0, 3), then(2, 1, 0, 1)), call(3, 0, then(2, 1, 0, 1)), false},
		{"two borrows", call(3, 0, then(2, 1, 0, 2)), call(4, 0, then(3, 1, 0, 1)), false},
		{"the second was given another borrow, made from the first", call(3, 0, then(2, 1, 0, 2)), call(4, 0, then(2, 1, 0, 1), then(3, 1, 0, 1)), true},
		{"the second reached its place through the borrow, and was given none", call(3, 0, then(2, 1, 0, 2)), call(0, 0, then(2, 1, 0, 1)), true},
		{"a place that was reached by no borrow", call(0, 0, then(2, 1, 0, 2)), call(0, 0, then(2, 1, 0, 1)), false},
		{"a count that is not known", call(3, 0, stand{d: 2, back: unknownBack}), call(3, 0, then(2, 1, 0, 1)), false},
		{"longer ago than the list counts", call(3, 0, stand{d: 2, back: farBack}), call(3, 0, then(2, 1, 0, 1)), true},
		{"a function value that was made before it was deferred", call(3, 3, then(2, 1, 0, 2)), call(3, 0, then(2, 1, 0, 1)), false},
	}
	for _, c := range cases {
		if got := heldBefore(c.first, c.second); got != c.before {
			t.Errorf("%s: %v, want %v", c.name, got, c.before)
		}
	}
}

// TestListThatIsFull checks through where a place was reached through more borrows than a
// list says the place of: the first of them is kept without its place.
func TestListThatIsFull(t *testing.T) {
	made := []stand{}
	for d := int32(0); d < maxMade; d++ {
		made = through(made, d, int(d), false, 0)
	}
	if len(made) != maxMade || !listed(made, now(0, 0, 0)) {
		t.Fatalf("a list of %d borrows: %v", maxMade, made)
	}
	more := through(made, maxMade, 1, true, 2)
	if len(more) != maxMade+1 || !listed(more, stand{d: 0, back: unknownBack}) || listed(more, now(0, 0, 0)) || !listed(more, now(1, 1, 0)) || !listed(more, now(maxMade, -2, 2)) {
		t.Errorf("a list with one borrow more: %v", more)
	}
}

// TestWriteThroughTheLocalItself checks what a write does to a local that the written place
// was reached through: where the list lost track of when that was, the two places may be of
// two times, and the local stays good.
func TestWriteThroughTheLocalItself(t *testing.T) {
	cases := []struct {
		name  string
		list  []stand
		stale bool
	}{
		{"not through it", []stand{now(2, -2, 0)}, true},
		{"through it, one place back", []stand{then(1, 1, 0, 1)}, true},
		{"through it, longer ago than the list counts", []stand{{d: 1, back: farBack}}, false},
		{"through it, at a time the list does not know", []stand{{d: 1, back: unknownBack}}, false},
	}
	for _, k := range cases {
		c := ruleCheck()
		c.st = c.blank()
		c.st[1].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}}}
		c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: k.list}}}, 0, -1)
		if got := c.st[1].stale != 0; got != k.stale {
			t.Errorf("%s: stale is %v, want %v", k.name, got, k.stale)
		}
	}
}

// TestSharedPlacesOfOneStatement checks shares, which compares two places that one statement
// reaches: a borrow that both were reached through decides, as it does for a write.
func TestSharedPlacesOfOneStatement(t *testing.T) {
	c := ruleCheck()
	for _, k := range []struct {
		name   string
		held   stand
		shared bool
	}{
		{"one borrow where it stands", now(2, 1, 0), true},
		{"one borrow at two times, in one place", then(2, 1, 0, 1), true},
		{"one borrow at a time that is not known", stand{d: 2, back: unknownBack}, false},
	} {
		c.st = c.blank()
		c.st[1].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{k.held}}}
		written := reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{now(2, 1, 0)}}}}
		if _, got := c.shares(written, LocalPlace(c.deps[1])); got != k.shared {
			t.Errorf("%s: shares is %v, want %v", k.name, got, k.shared)
		}
	}
}

// TestPlacesThatGoTogether checks what is said of two reaches in a state that stands for
// several ways: where each is one of several places of which one holds at a time, only a
// borrow that both were reached through tells that they are met.
func TestPlacesThatGoTogether(t *testing.T) {
	at := func(field int, made ...stand) reach {
		return reach{place: fieldsOf(0, field), made: made}
	}
	any := func(list ...reach) reaches { return reaches{reach: list} }
	some := func(list ...reach) reaches { return reaches{reach: list, none: true} }
	all := func(list ...reach) reaches { return reaches{reach: list, many: true} }
	cases := []struct {
		name  string
		one   reaches
		other reaches
		met   bool
	}{
		{"one place each", any(at(1)), any(at(1)), true},
		{"one place each, and each of them on some ways only", some(at(1)), some(at(1)), false},
		{"one place each, and one of them on some ways only", any(at(1)), some(at(1)), true},
		{"one place and either of two", any(at(1)), any(at(1), at(2)), true},
		{"one place on some ways, and either of two", some(at(1)), any(at(1), at(2)), false},
		{"one place, and either of two on some ways", any(at(1)), some(at(1), at(2)), true},
		{"either of two and either of two", any(at(1), at(2)), any(at(1), at(2)), false},
		{"either of two, through one borrow where it stands", any(at(1, now(3, 1, 0)), at(2, now(3, 1, 0))), any(at(1, now(3, 1, 0)), at(2, now(3, 1, 0))), true},
		{"on some ways, through one borrow where it stands", some(at(1, now(3, 1, 0))), any(at(1, now(3, 1, 0)), at(2, now(3, 1, 0))), false},
		{"either of two, one of them through a borrow, and either of two in the same way", any(at(1, now(3, 1, 0)), at(2)), any(at(1, now(3, 1, 0)), at(4)), false},
		{"either of two, through one borrow at two times, on both sides", any(at(1, now(3, 1, 0)), at(2, then(3, 1, 0, 1))), any(at(1, now(3, 1, 0)), at(2, then(3, 1, 0, 1))), false},
		{"either of two through one borrow, and a value that has them beside another place", any(at(1, now(3, 1, 0)), at(2, now(3, 1, 0))), all(at(1, now(3, 1, 0)), at(2, now(3, 1, 0)), at(5)), true},
		{"either of two, and a value that reaches one place through one borrow at two times", any(at(1), at(2)), all(at(1, now(4, 1, 0)), at(1, then(4, 1, 0, 1))), true},
		{"either of two, through one borrow at two times", any(at(1, now(3, 1, 0)), at(2, now(3, 1, 0))), any(at(1, then(3, 1, 0, 1)), at(2, then(3, 1, 0, 1))), false},
		{"either of two, through one borrow that the lists lost count of", any(at(1, stand{d: 3, back: farBack}), at(2)), any(at(1, stand{d: 3, back: farBack}), at(2)), false},
		{"either of two, and both of two", any(at(1), at(2)), all(at(1), at(2)), true},
		{"either of two, and a value that has either of them through one borrow", any(at(1), at(2)), all(at(1, now(4, 1, 0)), at(2, now(4, 1, 0)), at(5)), false},
		{"either of two, and a value that has both through one borrow that stood still", any(at(1), at(2)), all(at(1, now(4, 0, 0)), at(2, now(4, 0, 0))), true},
		{"either of two, and a value that has both through one borrow at two times", any(at(1), at(2)), all(at(1, now(4, 0, 0)), at(2, then(4, 0, 0, 1))), false},
		{"either of two, and a value that has both through a borrow that was not followed to its end", any(at(1), at(2)), all(at(1, now(4, -1, 0)), at(2, now(4, -1, 0))), false},
		{"either of two, and a call that has a window and its elements", any(at(1), at(2)), reaches{reach: []reach{at(1, now(4, 1, 0)), {place: LocalPlace(ruleV), made: []stand{}}}, parts: true}, true},
		{"either of two, and a value that has them through two borrows", any(at(1), at(2)), all(at(1, now(4, 1, 0)), at(2, now(5, 1, 0))), true},
	}
	for _, c := range cases {
		one := onOneWay(c.one.reach[0], c.one, c.other.reach[0], c.other)
		other := onOneWay(c.other.reach[0], c.other, c.one.reach[0], c.one)
		if one != c.met || other != c.met {
			t.Errorf("%s: onOneWay is %v and %v the other way round, want %v", c.name, one, other, c.met)
		}
	}
}

// TestWriteAndReachThroughSharedBorrows checks struck where the list of the write and
// the list of the reach share a borrow: the borrow referred to one place both times, and
// the steps from that place decide; two different places for it mean that the two are
// never met; and of several shared borrows, one that says the steps part is enough.
// Where they share none, the places decide, as far as they were followed.
func TestWriteAndReachThroughSharedBorrows(t *testing.T) {
	// Borrow 2 referred to _0.f1, and borrow 3 to a part of _0.f1 that was not followed.
	through := []stand{now(2, 1, 0)}
	deepList := []stand{now(2, -2, 0), now(3, -2, 1)}
	cases := []struct {
		name   string
		target reach
		held   reach
		struck bool
	}{
		{"two fields of what the borrow referred to",
			reach{place: fieldsOf(0, 1, 4), made: through}, reach{place: fieldsOf(0, 1, 5), made: through}, false},
		{"one field of what the borrow referred to",
			reach{place: fieldsOf(0, 1, 4), made: through}, reach{place: fieldsOf(0, 1, 4), made: through}, true},
		{"a part of the field that is referred to",
			reach{place: fieldsOf(0, 1, 4, 7), made: through}, reach{place: fieldsOf(0, 1, 4), made: through}, true},
		{"a part of the field that the hold of a loop refers to",
			reach{place: fieldsOf(0, 1, 4, 7), made: through}, reach{place: fieldsOf(0, 1, 4), made: through, hold: true}, false},
		{"a part of what the hold of a loop refers to, which a call lent",
			reach{place: fieldsOf(0, 1, 4), made: through}, reach{place: fieldsOf(0, 1), deep: true, any: true, hold: true}, true},
		{"the same, where both were reached through one borrow",
			reach{place: fieldsOf(0, 1, 4), made: through}, reach{place: fieldsOf(0, 1), deep: true, any: true, hold: true, made: through, tail: []Proj{{Kind: ProjLent}}}, true},
		{"what a call lent of the place that the hold of a loop is a field of",
			reach{place: fieldsOf(0, 1), deep: true, any: true, made: through, tail: append([]Proj{{Kind: ProjLent}}, steps(4)...)}, reach{place: fieldsOf(0, 1, 4), made: through, hold: true}, true},
		{"a part of an element that a call lent of the slice which the hold of a loop refers to",
			reach{place: Place{Root: 0, Proj: append(fieldsOf(0, 1).Proj, anyIndex())}, deep: true, any: true, made: through, tail: []Proj{{Kind: ProjLent}}}, reach{place: fieldsOf(0, 1), made: through, hold: true}, false},
		{"the field, written whole, that the hold of a loop refers to",
			reach{place: fieldsOf(0, 1, 4), made: through}, reach{place: fieldsOf(0, 1, 4), made: through, hold: true}, true},
		{"two places for what the borrow referred to, one inside the other",
			reach{place: fieldsOf(0, 1), made: []stand{now(2, 1, 0)}}, reach{place: fieldsOf(0), made: []stand{now(2, 0, 0)}}, false},
		{"the same two places with no borrow shared",
			reach{place: fieldsOf(0, 1), made: []stand{now(2, 1, 0)}}, reach{place: fieldsOf(0), made: []stand{now(3, 0, 0)}}, true},
		{"two shared borrows, and one says that the steps part",
			reach{place: fieldsOf(0, 1), deep: true, made: deepList, tail: steps(4, 7)},
			reach{place: fieldsOf(0, 1), deep: true, made: deepList, tail: steps(5, 7)}, false},
		{"two shared borrows, and both say that the steps are the same",
			reach{place: fieldsOf(0, 1), deep: true, made: deepList, tail: steps(4, 7)},
			reach{place: fieldsOf(0, 1), deep: true, made: deepList, tail: steps(4, 7)}, true},
		{"a borrow listed where it stands, and the same borrow listed where it stood before",
			reach{place: fieldsOf(0, 1, 4), made: []stand{now(2, 1, 0)}}, reach{place: fieldsOf(0, 1, 5), deep: true, made: []stand{then(2, 1, 0, 1)}}, false},
		{"a write that was not followed to its end, and a borrow that both were reached through at some earlier time",
			reach{place: fieldsOf(0, 1), deep: true, made: []stand{{d: 2, back: farBack}}}, reach{place: fieldsOf(0, 1), made: []stand{{d: 2, back: farBack}}}, false},
		{"no borrow shared, a field written and the same field referred to",
			reach{place: fieldsOf(0, 1)}, reach{place: fieldsOf(0, 1)}, true},
		{"no borrow shared, a struct written and a field of it referred to",
			reach{place: fieldsOf(0)}, reach{place: fieldsOf(0, 1)}, true},
		{"no borrow shared, a field written and another referred to",
			reach{place: fieldsOf(0, 1)}, reach{place: fieldsOf(0, 2)}, false},
		{"no borrow shared, a write to a place that was not followed to its end",
			reach{place: fieldsOf(0, 1), deep: true}, reach{place: fieldsOf(0, 1)}, false},
		{"no borrow shared, a write into a place that the reach was not followed into",
			reach{place: fieldsOf(0, 1, 4)}, reach{place: fieldsOf(0, 1), deep: true}, false},
		{"no borrow shared, a write to the whole of a place that the reach was not followed into",
			reach{place: fieldsOf(0, 1)}, reach{place: fieldsOf(0, 1), deep: true}, true},
		{"one field, and facts that cannot both hold",
			reach{place: fieldsOf(0, 1, 4), made: through, facts: fact(2, 0, 0, 10)}, reach{place: fieldsOf(0, 1, 4), made: through, facts: fact(2, 1, 1, 10)}, false},
	}
	for _, c := range cases {
		if c.target.made == nil {
			c.target.made = []stand{}
		}
		if c.held.made == nil {
			c.held.made = []stand{}
		}
		if got := struck(c.target, c.held); got != c.struck {
			t.Errorf("%s: struck is %v, want %v", c.name, got, c.struck)
		}
	}
}

// TestListOnceABorrowIsGivenAnotherPlace checks madeBefore: what a list says of a borrow
// where it stands, it says from then on of where it stood before; of where it stood
// before that it says so many places back, up to maxStands, and keeps one word without a
// place after that; and where the borrow starts anew, all it says is marked so.
func TestListOnceABorrowIsGivenAnotherPlace(t *testing.T) {
	cases := []struct {
		name  string
		made  []stand
		anew  bool
		want  []stand
		other bool
	}{
		{"where it stands", []stand{now(4, 2, 1)}, false, []stand{then(4, 2, 1, 1)}, true},
		{"where it stood before", []stand{then(4, 2, 1, 1)}, false, []stand{then(4, 2, 1, 2)}, true},
		{"where it stood as far back as the list counts", []stand{then(4, 2, 1, maxStands)}, false, []stand{{d: 4, back: farBack}}, true},
		{"at some earlier time", []stand{{d: 4, back: farBack}}, false, []stand{{d: 4, back: farBack}}, false},
		{"at a time that is not known", []stand{{d: 4, back: unknownBack}}, false, []stand{{d: 4, back: unknownBack}}, false},
		{"all of them", []stand{{d: 4, back: unknownBack}, {d: 4, back: farBack}, then(4, 1, 0, maxStands), then(4, 2, 1, 1), now(4, 3, 0)}, false,
			[]stand{{d: 4, back: unknownBack}, {d: 4, back: farBack}, then(4, 2, 1, 2), then(4, 3, 0, 1)}, true},
		{"all of them, and the borrow starts anew", []stand{{d: 4, back: unknownBack}, {d: 4, back: farBack}, then(4, 2, 1, 1), now(4, 3, 0), now(7, 1, 0)}, true,
			[]stand{{d: 4, back: unknownBack}, anew(stand{d: 4, back: farBack}), anew(then(4, 2, 1, 2)), anew(then(4, 3, 0, 1)), now(7, 1, 0)}, true},
		{"where it stood before it started anew", []stand{anew(then(4, 2, 1, 2))}, false, []stand{anew(then(4, 2, 1, 3))}, true},
		{"another borrow", []stand{now(7, 1, 0), then(7, 0, 0, 1)}, false, []stand{now(7, 1, 0), then(7, 0, 0, 1)}, false},
		{"that the place was reached through it", withAside([]stand{now(7, 1, 0)}, 4), false, []stand{now(7, 1, 0)}, true},
		{"that the place was reached through another one", withAside([]stand{}, 7), false, withAside([]stand{}, 7), false},
	}
	for _, c := range cases {
		got, other := madeBefore(c.made, 4, c.anew, 10)
		if !sameMade(got, c.want) || other != c.other {
			t.Errorf("%s: %v %v, want %v %v", c.name, got, other, c.want, c.other)
		}
	}
}

// TestReachesOfOnePlace checks known: two reaches of one place that the borrows tell
// the same of are one, with the facts that hold of both; reaches that the borrows tell
// different things of stay apart up to maxKnown; one more makes them one reach for
// good, which keeps what every one of them was told; and that reach takes a new one
// without a change when it is told the same again.
func TestReachesOfOnePlace(t *testing.T) {
	place := fieldsOf(0, 1)
	b := reaches{reach: []reach{{place: place, made: []stand{now(2, 1, 0)}, facts: fact(2, 0, 0, 10)}}}
	found, changed := known(&b, reach{place: place, made: []stand{now(2, 1, 0)}, facts: fact(2, 1, 1, 10), writes: true})
	if !found || !changed || len(b.reach) != 1 || !b.reach[0].writes || !sameNumbers(b.reach[0].facts, fact(2, 0, 1, 10)) {
		t.Errorf("a reach that is told the same: found %v changed %v, %d reaches, facts %v", found, changed, len(b.reach), b.reach[0].facts)
	}
	if found, changed := known(&b, reach{place: place, made: []stand{now(2, 1, 0)}, facts: fact(2, 1, 1, 10)}); !found || changed {
		t.Errorf("the same reach again: found %v changed %v", found, changed)
	}
	if found, _ := known(&b, reach{place: fieldsOf(0, 2), made: []stand{now(2, 1, 0)}}); found {
		t.Errorf("a reach of another place was taken for one the local has")
	}
	if found, _ := known(&b, reach{place: place, deep: true, made: []stand{now(2, 1, 0)}}); found {
		t.Errorf("a reach that was not followed to its end was taken for one that was")
	}

	// Reaches of one place, each reached through borrow 2 and through one of its own.
	b = reaches{reach: []reach{{place: fieldsOf(0, 9), made: []stand{}}}}
	for i := int32(0); i < maxKnown; i++ {
		r := reach{place: place, made: []stand{now(10+i, 1, 0), now(2, 1, 0)}, facts: fact(2, i%2, i%2, 10)}
		if found, _ := known(&b, r); found {
			t.Fatalf("reach %d of the place was made one with another", i)
		}
		b.reach = append(b.reach, r)
	}
	if first, of, all := places(&b); all != 2 || len(first) != 1 || first[0] != 0 || of[0] != 2 {
		t.Errorf("%d reaches of two places of one owner: %d places, owners at %v with %v places", len(b.reach), all, first, of)
	}
	for i := range b.reach {
		if i > 0 {
			b.reach[i].made = append(b.reach[i].made, then(7, 1, 0, int32(i%3)))
		}
	}
	found, changed = known(&b, reach{place: place, made: []stand{now(99, 1, 0), now(2, 1, 0), now(7, 1, 0)}, facts: fact(2, 3, 3, 10)})
	if !found || !changed || len(b.reach) != 2 {
		t.Fatalf("one reach too many: found %v changed %v, %d reaches", found, changed, len(b.reach))
	}
	sum := b.reach[1]
	if !sum.sum || !sameMade(sum.made, []stand{now(2, 1, 0), {d: 7, back: unknownBack}}) || !sameNumbers(sum.facts, fact(2, 0, 3, 10)) {
		t.Errorf("the reach that stands for all: sum %v, list %v, facts %v", sum.sum, sum.made, sum.facts)
	}
	if found, changed := known(&b, reach{place: place, made: []stand{now(2, 1, 0), now(55, 1, 0), then(7, 1, 0, 2)}, facts: fact(2, 1, 1, 10)}); !found || changed {
		t.Errorf("a reach that is told the same as all: found %v changed %v", found, changed)
	}
	if found, changed := known(&b, reach{place: place, made: []stand{now(55, 1, 0)}, facts: fact(2, 1, 1, 10)}); !found || !changed || len(b.reach[1].made) != 0 {
		t.Errorf("a reach that is told something else: found %v changed %v, list %v", found, changed, b.reach[1].made)
	}
	if found, changed := known(&b, reach{place: place, made: []stand{}, facts: fact(2, 1, 1, 11)}); !found || !changed || !sameNumbers(b.reach[1].facts, fact(2, 0, 3, 0)) {
		t.Errorf("a reach with a fact of another statement: found %v changed %v, facts %v", found, changed, b.reach[1].facts)
	}

	// A list that names one borrow twice tells more than one that names two borrows.
	twice, two := reach{place: place, made: []stand{now(2, 1, 0), now(2, 1, 0)}}, reach{place: place, made: []stand{now(2, 1, 0), now(3, 1, 0)}}
	if sameTold(&twice, &two) || sameTold(&two, &twice) || !sameTold(&two, &two) {
		t.Errorf("sameTold does not go both ways")
	}
	with, other := reach{place: place, made: []stand{}, facts: fact(2, 0, 0, 10)}, reach{place: place, made: []stand{}, facts: fact(2, 1, 1, 10)}
	if same(&with, &other) || !same(&with, &with) {
		t.Errorf("same does not look at the facts")
	}

	// A place that was followed to its end on one way and not on another is one place
	// toward the limit, and two reaches.
	followed, not := reach{place: place}, reach{place: place, deep: true}
	if onePlace(&followed, &not) || !oneSpot(&followed, &not) {
		t.Errorf("onePlace %v, oneSpot %v for a place that was followed and not", onePlace(&followed, &not), oneSpot(&followed, &not))
	}
	b = reaches{reach: []reach{followed, not, {place: fieldsOf(0, 2)}}}
	if first, of, all := places(&b); all != 2 || len(first) != 1 || of[0] != 2 {
		t.Errorf("%d places, owners at %v with %v places", all, first, of)
	}

	// Each owner has a count of its own, also where its places stand between those of others,
	// and a reach that holds a place is of another kind than one that refers to it.
	b = reaches{reach: []reach{followed, {place: fieldsOf(1, 1)}, not, {place: fieldsOf(1, 2)}, {place: fieldsOf(0, 2)}, {place: fieldsOf(1, 1), deep: true}, {place: fieldsOf(1, 3)}, {place: fieldsOf(1, 3), hold: true}}}
	first, of, all := places(&b)
	if all != 6 || len(first) != 3 || first[0] != 0 || first[1] != 1 || first[2] != 7 || of[0] != 2 || of[1] != 3 || of[2] != 1 {
		t.Errorf("%d places, owners at %v with %v places", all, first, of)
	}
}

// placesOfAll returns how many places the reaches of a local are of, of all owners together.
func placesOfAll(b *reaches) int {
	_, _, all := places(b)
	return all
}

// TestBorrowOfTooManyPlaces checks add where a local has one place too many: the owner
// it has the most places of gives them up, and the places of the other owners stay
// known; the owner of the new place gives up where it has as many as any other.
func TestBorrowOfTooManyPlaces(t *testing.T) {
	locals := []Local{{Kind: LocalVar, Name: "a"}, {Kind: LocalVar, Name: "b"}, {Kind: LocalVar, Name: "c"}}
	fresh := func() (*staleCheck, reaches) {
		c := &staleCheck{f: Func{Name: "main.main", Locals: locals}, width: maxReach}
		b := reaches{reach: []reach{}, from: []int32{}}
		c.add(&b, reach{place: fieldsOf(1, 0), made: []stand{}})
		for i := 0; i < maxReach-1; i++ {
			c.add(&b, reach{place: fieldsOf(0, i), made: []stand{}})
		}
		return c, b
	}
	whole := func(b reaches, root int32) bool {
		for _, r := range b.reach {
			if r.place.Root == root && !(r.all && r.deep && len(r.place.Proj) == 0) {
				return false
			}
		}
		return true
	}
	followed := func(b reaches, place Place) bool {
		for _, r := range b.reach {
			if samePlaces(r.place, place) && !r.all && !r.deep {
				return true
			}
		}
		return false
	}

	c, b := fresh()
	if len(b.reach) != maxReach || placesOfAll(&b) != maxReach {
		t.Fatalf("%d reaches of %d places before the limit", len(b.reach), placesOfAll(&b))
	}
	// One more place of the owner that has the most.
	c.add(&b, reach{place: fieldsOf(0, maxReach), made: []stand{}})
	if b.lost || !whole(b, 0) || !followed(b, fieldsOf(1, 0)) || placesOfAll(&b) != 2 {
		t.Errorf("one more place of the owner with the most: lost %v, %d places", b.lost, placesOfAll(&b))
	}
	// One more place of a third owner: the owner with the most gives up, not the new one.
	c, b = fresh()
	c.add(&b, reach{place: fieldsOf(2, 0), made: []stand{}})
	if b.lost || !whole(b, 0) || !followed(b, fieldsOf(1, 0)) || !followed(b, fieldsOf(2, 0)) || placesOfAll(&b) != 3 {
		t.Errorf("one more place of another owner: lost %v, %d places", b.lost, placesOfAll(&b))
	}
	// From then on a place of the owner that gave up is kept in the one reach.
	c.add(&b, reach{place: fieldsOf(0, 3, 1), made: []stand{}})
	if placesOfAll(&b) != 3 || !whole(b, 0) {
		t.Errorf("a place of the owner that gave up: %d places", placesOfAll(&b))
	}
	// An owner that is given up on one way in, and followed on another.
	b = reaches{reach: []reach{}, from: []int32{}}
	c.add(&b, reach{place: fieldsOf(0, 1), made: []stand{}})
	c.add(&b, reach{place: fieldsOf(0), deep: true, all: true, made: []stand{}})
	if len(b.reach) != 1 || !whole(b, 0) {
		t.Errorf("a place that is given up on one way and followed on another: %d reaches", len(b.reach))
	}
}

// TestAsFarAsTheFunctionNames checks measure: how many steps of a place the pass follows, and how many places of a local it
// keeps apart, is what the function names without going round a loop, within limits.
func TestAsFarAsTheFunctionNames(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	at := func(root int32, steps int) Place {
		place := LocalPlace(root)
		for i := 0; i < steps; i++ {
			place = Field(place, 0)
		}
		return place
	}
	window := func(dest int32, base Place) Stmt {
		return Stmt{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(dest), Base: base, A: Int(0), B: Int(1)}
	}
	measured := func(blocks []Block) (int, int) {
		locals := []Local{
			{Kind: LocalVar, Name: "s", Type: ints},
			{Kind: LocalVar, Name: "v", Type: ints, Dependent: true},
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
		}
		main := Func{Name: "main.main", Locals: locals, Blocks: blocks}
		c := newStaleCheck(Program{Types: table, File: source.New("far.cb", ""), Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}}, main)
		return c.depth, c.width
	}
	line := func(stmts ...Stmt) []Block { return []Block{{Stmts: stmts, Term: Term{Kind: TermReturn}}} }
	many := func(n int) []Stmt {
		out := []Stmt{}
		for i := 0; i < n; i++ {
			out = append(out, window(1, Field(LocalPlace(0), i)))
		}
		return out
	}
	loop := []Block{
		{Stmts: []Stmt{window(1, at(0, 3))}, Term: Term{Kind: TermGoto, Then: 1}},
		{Stmts: []Stmt{window(1, at(1, 6))}, Term: Term{Kind: TermGoto, Then: 1}},
	}
	for _, tc := range []struct {
		name   string
		blocks []Block
		depth  int
		width  int
	}{
		{"nothing far away", line(window(1, at(0, 2))), maxReachDepth, maxReach},
		{"a place of fourteen steps", line(window(1, at(0, 14))), 14, maxReach},
		{"a place of fourteen steps that is written", line(Stmt{Kind: StmtAssign, Rv: RvUse, Dest: at(0, 14), A: Int(1)}), 14, maxReach},
		{"seven steps from a borrow that is seven steps away", line(window(1, at(0, 7)), window(2, at(1, 7))), 14, maxReach},
		{"more steps than a person writes", line(window(1, at(0, 100))), maxNamedDepth, maxReach},
		{"a borrow that is made from itself in a loop", loop, 9, maxReach},
		{"twenty places of one borrow", line(many(20)...), maxReachDepth, 20},
		{"twenty places of one borrow, and what is made from it", line(append(many(20), window(2, at(1, 1)))...), maxReachDepth, 20},
		{"more places than the pass keeps apart", line(many(100)...), maxReachDepth, maxNamed},
	} {
		if depth, width := measured(tc.blocks); depth != tc.depth || width != tc.width {
			t.Errorf("%s: %d steps and %d places, want %d and %d", tc.name, depth, width, tc.depth, tc.width)
		}
	}
}

// TestPlaceThatIsGivenUp checks loose: the reach becomes a part, whichever, of the place
// its first steps make, and keeps the facts and what the borrows tell: the steps from
// what each borrow referred to.
func TestPlaceThatIsGivenUp(t *testing.T) {
	r := reach{place: fieldsOf(0, 1, 4), writes: true, made: []stand{{d: 3, back: farBack}, now(2, 1, 0)}, facts: fact(2, 0, 0, 10)}
	cases := []struct {
		name  string
		k     int
		place Place
		made  []stand
		tail  []Proj
	}{
		{"the owner", 0, fieldsOf(0), []stand{{d: 3, back: farBack}, now(2, -1, 0)}, steps(4)},
		{"one step", 1, fieldsOf(0, 1), []stand{{d: 3, back: farBack}, now(2, -2, 0)}, steps(4)},
	}
	for _, c := range cases {
		l := loose(r, c.k)
		if !samePlaces(l.place, c.place) || !l.deep || !l.all || !l.writes {
			t.Errorf("%s: place of %d steps, deep %v, all %v, writes %v", c.name, len(l.place.Proj), l.deep, l.all, l.writes)
		}
		if !sameMade(l.made, c.made) || !sameSteps(l.tail, c.tail) || len(l.tail) != len(c.tail) || !sameNumbers(l.facts, r.facts) {
			t.Errorf("%s: list %v, tail of %d steps, facts %v", c.name, l.made, len(l.tail), l.facts)
		}
	}
	// With more steps than a tail keeps, the list says through which borrows the place was reached, as they stand now.
	long := reach{place: fieldsOf(0, 1, 4), made: []stand{now(2, 1, 0), then(3, 1, 0, 1), {d: 5, back: farBack}}, tail: steps(0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15)}
	if l := loose(long, 0); !sameMade(l.made, withAside(withAside([]stand{}, 2), 5)) || len(l.tail) != 0 {
		t.Errorf("more steps than a tail keeps: list %v, tail of %d steps", l.made, len(l.tail))
	}
	if made := byAny(long, true, 9); !sameMade(made, withAside(withAside(withAside([]stand{}, 2), 5), 9)) {
		t.Errorf("steps that are given up: list %v", made)
	}
	if made := byAny(long, false, 9); len(made) != 4 || !sameMade(made[:3], long.made) {
		t.Errorf("steps that are kept: list %v", made)
	}
	if l := loose(reach{place: fieldsOf(0, 1, 4), made: []stand{}}, 0); len(l.made) != 0 || len(l.tail) != 0 {
		t.Errorf("a reach that no borrow tells anything of: list %v, tail of %d steps", l.made, len(l.tail))
	}
}

// The locals of the function that ruleCheck builds. Among the dependent locals, `w` is
// number 0 and `v` is number 1.
const (
	ruleW = 1
	ruleV = 2
	ruleS = 3
)

// ruleCheck returns the pass as it starts on a function of two blocks with two windows,
// `w` and `v`, of the slice `s`: the first block makes `w` a window of itself and goes to the
// second, which reads `v`. The walk is in the state in which no window refers to anything.
func ruleCheck() *staleCheck {
	table := types.New()
	ints := table.Slice(types.Int)
	// The first local is no window: a statement names it wherever it leaves a place out.
	locals := []Local{
		{Kind: LocalTemp, Type: types.Int},
		{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
		{Kind: LocalVar, Name: "v", Type: ints, Dependent: true},
		{Kind: LocalVar, Name: "s", Type: ints},
	}
	blocks := []Block{
		{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(ruleW), Base: LocalPlace(ruleW), A: Int(0), B: Int(1)}}, Term: Term{Kind: TermGoto, Then: 1}},
		{Stmts: []Stmt{{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(0), A: Copy(LocalPlace(ruleV), ints)}}, Term: Term{Kind: TermReturn}},
	}
	main := Func{Name: "main.main", Locals: locals, Blocks: blocks}
	p := Program{Types: table, File: source.New("rule.cb", ""), Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}}
	c := newStaleCheck(p, main)
	c.names = globalsNamed(p)
	c.st = c.blank()
	return c
}

// TestWaysIntoABlock checks arrive: each way in has a state of its own while they are few;
// one that is alike a state is kept in it; when the states are too many, all but the
// first become the second and the new way has the third; a way that was seen before adds
// to the state it is kept in, which is then followed again; and a way that differs from
// a state in the facts only is kept in that state when there is no room for another,
// the first state being asked last.
func TestWaysIntoABlock(t *testing.T) {
	c := ruleCheck()
	c.sees[1] = []int32{0, 1}
	c.ways = 3
	refers := func(field int) {
		c.st = c.blank()
		c.st[0].reach = []reach{{place: fieldsOf(ruleS, field), made: []stand{}}}
	}
	has := func(state int, fields ...int) bool {
		have := c.in[1][state].have[0].reach
		if len(have) != len(fields) {
			return false
		}
		for i, f := range fields {
			if !samePlaces(have[i].place, fieldsOf(ruleS, f)) {
				return false
			}
		}
		return true
	}
	for way := 0; way < 4; way++ {
		refers(way)
		if !c.arrive(1, int32(10+way)) {
			t.Errorf("way %d: the block learned nothing", way)
		}
	}
	if len(c.in[1]) != 3 || !has(0, 0) || !has(1, 1, 2) || !has(2, 3) {
		t.Fatalf("four ways in: %d states", len(c.in[1]))
	}
	if !sameNumbers(c.goes[1], []int32{0, 1, 1, 2}) || !sameNumbers(c.origin[1], []int32{10, 11, 12, 13}) {
		t.Errorf("four ways in are kept in %v, from %v", c.goes[1], c.origin[1])
	}
	if !c.dirty[1][1] || !c.dirty[1][2] {
		t.Errorf("the states that changed are not followed again: %v", c.dirty[1])
	}
	c.dirty[1] = []bool{false, false, false}
	// A way that was seen before, with one more place.
	refers(5)
	if !c.arrive(1, 12) || !has(1, 1, 2, 5) || !c.dirty[1][1] || c.dirty[1][0] || c.dirty[1][2] {
		t.Errorf("a way that was seen before: states to follow %v", c.dirty[1])
	}
	c.dirty[1] = []bool{false, false, false}
	if c.arrive(1, 12) || c.dirty[1][1] {
		t.Errorf("the same way with the same state: the block learned something")
	}
	// A new way that is alike the first state.
	refers(0)
	if c.arrive(1, 14) || len(c.in[1]) != 3 || !sameNumbers(c.goes[1], []int32{0, 1, 1, 2, 0}) {
		t.Errorf("a way that is alike a state: %d states, kept in %v", len(c.in[1]), c.goes[1])
	}
	// One that differs from it in a fact only is not alike.
	c.st = c.blank()
	c.st[0].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, facts: fact(0, 1, 1, 7)}}
	if c.alike(1, c.in[1][0]) {
		t.Errorf("two states that differ in a fact are alike")
	}
	if !c.alikeBut(1, c.in[1][0], false) || c.alikeBut(1, c.in[1][1], false) {
		t.Errorf("alikeBut does not tell a state that differs in a fact only from one that has other places")
	}
	// With no room for a state of its own, a state that differs in a fact only takes
	// the way in, and keeps what both facts say. The other states stay as they are.
	c.st = c.blank()
	c.st[0].reach = []reach{{place: fieldsOf(ruleS, 3), made: []stand{}, facts: fact(0, 1, 1, 7)}}
	c.in[1][2].have[0].reach[0].facts = fact(0, 1, 1, 8)
	c.dirty[1] = []bool{false, false, false}
	if !c.arrive(1, 15) || len(c.in[1]) != 3 || !sameNumbers(c.goes[1], []int32{0, 1, 1, 2, 0, 2}) {
		t.Fatalf("a way that differs from a state in a fact only: %d states, kept in %v", len(c.in[1]), c.goes[1])
	}
	if got := c.in[1][2].have[0].reach; len(got) != 1 || !sameNumbers(got[0].facts, []int32{0, 1, 1, 0, 0, 1}) {
		t.Errorf("the state that took the way in: %d reaches", len(got))
	}
	if !c.dirty[1][2] || c.dirty[1][0] || c.dirty[1][1] || !has(0, 0) || !has(1, 1, 2, 5) {
		t.Errorf("the other states did not stay as they were: states to follow %v", c.dirty[1])
	}
	// The first state takes such a way where no other state does: the states after it
	// stay apart.
	c.st = c.blank()
	c.st[0].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, facts: fact(0, 1, 1, 7)}}
	c.arrive(1, 16)
	if len(c.in[1]) != 3 || c.goes[1][6] != 0 || len(c.in[1][0].have[0].reach[0].facts) != 0 || !has(0, 0) || !has(1, 1, 2, 5) || !has(2, 3) {
		t.Errorf("a way that differs from the first state in a fact only: %d states, kept in %v", len(c.in[1]), c.goes[1])
	}
	// A state after the first is asked before it.
	c.in[1][2].have[0].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, facts: fact(0, 3, 3, 9)}}
	c.arrive(1, 18)
	if len(c.in[1]) != 3 || c.goes[1][7] != 2 {
		t.Errorf("a way that differs in a fact only from the first state and from another: %d states, kept in %v", len(c.in[1]), c.goes[1])
	}
	c.in[1][2].have[0].reach = []reach{{place: fieldsOf(ruleS, 3), made: []stand{}}}
	// While there is room, such a way has a state of its own.
	c.ways = 4
	c.st[0].reach[0].facts = fact(0, 2, 2, 7)
	if !c.arrive(1, 17) || len(c.in[1]) != 4 || c.goes[1][8] != 3 {
		t.Errorf("a way that differs in a fact only, with room: %d states, kept in %v", len(c.in[1]), c.goes[1])
	}
}

// TestFactOfAPlaceABorrowIsGiven checks bind and unmade: the first place of a borrow has
// the fact that it is the first, counted from there; a place it is given later has the
// count of the places the borrow had, one more, which is no count from the first place;
// places with two counts give the fewest and the most, and no row of statements; a place
// with no fact gives a count that is open; a place that was reached through the borrow
// counts too, where the borrow has none or another count; and a borrow that is left
// with nothing to refer to starts anew with its next place, which is a first one, and
// no fact about it stays anywhere then.
func TestFactOfAPlaceABorrowIsGiven(t *testing.T) {
	c := ruleCheck()
	place := func(field int) []reach {
		return []reach{{place: fieldsOf(ruleS, field), made: []stand{}}}
	}
	only := func(what string, want []int32) {
		t.Helper()
		if got := c.st[0].reach; len(got) != 1 || !sameNumbers(got[0].facts, want) {
			t.Errorf("%s: %d reaches, want the facts %v", what, len(got), want)
		}
	}
	c.block, c.stmt = 0, 4
	first := c.here()
	c.bind(ruleW, place(0), -1, true, false)
	only("a first place", []int32{0, 0, 0, first, rowAfter(1, first), 1})

	c.stmt = 6
	second := c.here()
	c.bind(ruleW, place(1), -1, true, false)
	only("a second place", []int32{0, 1, 1, second, rowAfter(rowAfter(1, first), second), 0})

	c.st[0].reach = []reach{
		{place: fieldsOf(ruleS, 0), made: []stand{}, facts: []int32{0, 1, 1, 30, 500, 1}},
		{place: fieldsOf(ruleS, 1), made: []stand{}, facts: []int32{0, 3, 3, 31, 501, 1}},
	}
	c.bind(ruleW, place(2), -1, true, false)
	only("a place after two with two counts", []int32{0, 2, 4, second, 0, 0})

	c.st[0].reach = []reach{
		{place: fieldsOf(ruleS, 0), made: []stand{}, facts: []int32{0, 1, 1, 30, 500, 1}},
		{place: fieldsOf(ruleS, 1), made: []stand{}},
	}
	c.bind(ruleW, place(2), -1, true, false)
	only("a place after one with no fact", []int32{0, 1, maxGiven, second, 0, 0})

	// A place that was reached through the borrow has a fact about it too, of a way
	// on which the borrow may have no place: the new place agrees with both.
	c.st[0].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, facts: []int32{0, 1, 1, 30, 500, 1}}}
	c.st[1].reach = []reach{{place: fieldsOf(ruleS, 2), made: []stand{now(0, 0, 0)}, facts: []int32{0, 3, 3, 30, 501, 1}}}
	c.bind(ruleW, place(2), -1, true, false)
	only("a place after one, with another count elsewhere in the state", []int32{0, 2, 4, second, 0, 0})
	if r := c.st[1].reach[0]; !sameNumbers(r.facts, []int32{0, 4, 4, second, rowAfter(501, second), 1}) {
		t.Errorf("the fact of what was reached through the borrow: %v", r.facts)
	}

	// What was made through the borrow has a fact about it, which counts on where the
	// borrow is left with nothing to refer to, and where it is given a place again. The
	// fact goes where the borrow starts anew.
	c.st[1].reach = []reach{{place: fieldsOf(ruleS, 2), made: []stand{now(0, 0, 0)}, facts: []int32{0, 1, 1, second, 0, 1}}}
	c.st[1].from = []int32{0}
	c.bind(ruleW, []reach{}, -1, true, false)
	if len(c.st[0].reach) != 0 || c.st[0].lost {
		t.Fatalf("a borrow given nothing: %d reaches, lost %v", len(c.st[0].reach), c.st[0].lost)
	}
	if r := c.st[1].reach[0]; !sameNumbers(r.facts, []int32{0, 2, 2, second, 0, 1}) || !sameNumbers(c.st[1].from, []int32{earlier(0)}) {
		t.Errorf("what was made through a borrow that is given nothing: facts %v, made through %v", r.facts, c.st[1].from)
	}
	c.stmt = 8
	third := c.here()
	c.bind(ruleW, place(3), -1, true, false)
	only("a place after nothing", []int32{0, 3, 3, third, 0, 0})
	if r := c.st[1].reach[0]; !sameNumbers(r.facts, []int32{0, 3, 3, third, 0, 1}) {
		t.Errorf("what was made through a borrow that is given a place after nothing: facts %v", r.facts)
	}
	c.st[0] = reaches{reach: []reach{}, from: []int32{}}
	c.unmade(0, true)
	if r := c.st[1].reach[0]; len(r.facts) != 0 {
		t.Errorf("what was made through a borrow that starts anew: facts %v", r.facts)
	}
	c.bind(ruleW, place(3), -1, true, false)
	only("a first place again", []int32{0, 0, 0, third, rowAfter(1, third), 1})

	// Given something the pass keeps no place for: the fact is counted on, as the
	// borrow may still refer to what it did.
	c.st[1].reach = []reach{{place: fieldsOf(ruleS, 3), made: []stand{now(0, 0, 0)}, facts: []int32{0, 0, 0, third, 0, 1}}}
	c.stmt = 9
	fourth := c.here()
	c.bind(ruleW, []reach{}, -1, false, false)
	if r := c.st[1].reach[0]; !c.st[0].lost || !sameNumbers(r.facts, []int32{0, 1, 1, fourth, 0, 1}) {
		t.Errorf("what was made through a borrow that the pass lost: lost %v, facts %v", c.st[0].lost, r.facts)
	}
	c.bind(ruleW, place(0), -1, true, false)
	only("a place after the pass lost the borrow", []int32{0, 1, maxGiven, fourth, 0, 0})
}

// TestStateTakenOverAWay checks join, packed and unpack: a state takes the locals that a
// value was made through, and a block has no entry for a local that is named nowhere from
// there on, which refers to nothing where the block starts.
func TestStateTakenOverAWay(t *testing.T) {
	c := ruleCheck()
	c.st[1].reach = []reach{{place: fieldsOf(ruleS), made: []stand{}}}
	c.st[1].from = []int32{0}
	state := blockState{deps: []int32{}, have: []reaches{}}
	if !c.join(0, &state) || !sameNumbers(state.deps, []int32{1}) || !sameNumbers(state.have[0].from, []int32{0}) || len(state.have[0].reach) != 1 {
		t.Fatalf("a state that is taken over a way has entries for %v", state.deps)
	}
	if c.join(0, &state) {
		t.Errorf("the same state taken again changed something")
	}
	// `w` is named in the first block only, `v` in the second.
	c.st[0].reach = []reach{{place: fieldsOf(ruleS), made: []stand{}}}
	first, second := c.packed(0), c.packed(1)
	if !sameNumbers(first.deps, []int32{0, 1}) || !sameNumbers(second.deps, []int32{1}) {
		t.Errorf("the blocks keep entries for %v and %v", first.deps, second.deps)
	}
	c.unpack(second)
	if len(c.st) != 2 || !empty(c.st[0]) || len(c.st[1].reach) != 1 {
		t.Errorf("where the second block starts: %d and %d reaches", len(c.st[0].reach), len(c.st[1].reach))
	}
	// What the state of the walk is given later is not given to the block.
	c.st[1].reach = append(c.st[1].reach, reach{place: fieldsOf(ruleS, 1), made: []stand{}})
	c.st[1].from[0] = 1
	if len(second.have[0].reach) != 1 || !sameNumbers(second.have[0].from, []int32{0}) {
		t.Errorf("the state of the block was changed with that of the walk")
	}
}

// TestWindowThatTakesTheResultOfACall checks result: the window refers to nothing from
// there on and starts anew, so what was made through it keeps the place it had last and
// no fact about it.
func TestWindowThatTakesTheResultOfACall(t *testing.T) {
	c := ruleCheck()
	c.st[0].reach = []reach{{place: fieldsOf(ruleS), made: []stand{}, facts: fact(0, 1, 1, 9)}}
	c.st[1].reach = []reach{{place: fieldsOf(ruleS), made: []stand{then(0, 0, 0, 1), now(0, 0, 0)}, facts: fact(0, 1, 1, 9)}}
	c.st[1].from = []int32{0}
	c.result(LocalPlace(ruleW))
	if len(c.st[0].reach) != 0 || len(c.st[1].reach) != 1 {
		t.Fatalf("after the call: %d and %d reaches", len(c.st[0].reach), len(c.st[1].reach))
	}
	if r := c.st[1].reach[0]; len(r.facts) != 0 || !sameMade(r.made, []stand{{back: 1, gave: [maxStands]int32{c.here()}, old: true}, {back: 2, gave: [maxStands]int32{c.here(), 10}, old: true}}) || !sameNumbers(c.st[1].from, []int32{earlier(0)}) {
		t.Errorf("what was made through the window: facts %v, list %v, made through %v", r.facts, r.made, c.st[1].from)
	}
}

// TestLocalsMadeThrough checks the rising lists of numbers that say which locals a
// value was made through.
func TestLocalsMadeThrough(t *testing.T) {
	list := withOne(withOne(withOne([]int32{}, 5), 2), 9)
	if !sameNumbers(list, []int32{2, 5, 9}) || !among(list, 5) || among(list, 4) {
		t.Errorf("three numbers: %v", list)
	}
	for _, one := range []struct {
		more []int32
		has  bool
	}{{[]int32{}, true}, {[]int32{2}, true}, {[]int32{2, 9}, true}, {list, true}, {[]int32{4}, false}, {[]int32{2, 4, 9}, false}, {[]int32{5, 10}, false}, {[]int32{earlier(2), 2}, false}} {
		if allAmong(list, one.more) != one.has {
			t.Errorf("%v has all of %v: want %v", list, one.more, one.has)
		}
	}
	both, added := withAll(list, []int32{earlier(5), 2, 7})
	if !added || !sameNumbers(both, []int32{earlier(5), 2, 5, 7, 9}) {
		t.Errorf("two lists: %v %v", both, added)
	}
	if same, added := withAll(list, []int32{2, 9}); added || !sameNumbers(same, list) {
		t.Errorf("a list with numbers it has: %v %v", same, added)
	}
	if fewer := withoutOne(both, 5); !sameNumbers(fewer, []int32{earlier(5), 2, 7, 9}) {
		t.Errorf("a list without one number: %v", fewer)
	}
	if same := withoutOne(list, 4); !sameNumbers(same, list) {
		t.Errorf("a list without a number it has not: %v", same)
	}
}

// TestFunctionThatTakesTooMuchWork checks what the pass does with a function that takes
// more work than it is allowed: it says nothing of it, whether the function uses a
// window after the slice is freed or not. With the work it is allowed, it finds the use.
func TestFunctionThatTakesTooMuchWork(t *testing.T) {
	table := types.New()
	ints := table.Slice(types.Int)
	program := func(freed bool) Program {
		locals := []Local{
			{Kind: LocalVar, Name: "w", Type: ints, Dependent: true},
			{Kind: LocalTemp, Type: types.Int},
			{Kind: LocalVar, Name: "s", Type: ints},
			{Kind: LocalVar, Name: "v", Type: ints, Dependent: true},
		}
		stmts := []Stmt{
			{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(0), Base: LocalPlace(2), A: Int(0), B: Int(1)},
			{Kind: StmtAssign, Rv: RvWindow, Dest: LocalPlace(3), Base: LocalPlace(0), A: Int(0), B: Int(1)},
		}
		if freed {
			stmts = append(stmts, Stmt{Kind: StmtDrop, Base: LocalPlace(2)})
		}
		stmts = append(stmts, Stmt{Kind: StmtAssign, Rv: RvLen, Dest: LocalPlace(1), A: Copy(LocalPlace(3), ints)})
		main := Func{Name: "main.main", Locals: locals, Blocks: []Block{{Stmts: stmts, Term: Term{Kind: TermReturn}}}}
		return Program{Types: table, File: source.New("work.cb", ""), Funcs: []Func{main}, Globals: []Global{}, Start: []int32{}}
	}
	for _, freed := range []bool{true, false} {
		for _, limit := range []int{0, maxWork} {
			p := program(freed)
			c := newStaleCheck(p, p.Funcs[0])
			c.names = globalsNamed(p)
			if c.limit != maxWork+workEach*1*2 {
				t.Errorf("the limit of a function of one block and two borrows is %d", c.limit)
			}
			c.limit = limit
			c.run()
			if c.report != (limit != 0) {
				t.Errorf("freed %v, limit %d: the pass reported: %v", freed, limit, c.report)
			}
			if (len(c.problems) == 1) != (freed && limit != 0) {
				t.Errorf("freed %v, limit %d: %q", freed, limit, c.problems)
			}
			if limit != 0 && (c.work == 0 || c.held != 0) {
				// One block, which nothing leads to: no state but the empty one it
				// starts in is kept.
				t.Errorf("freed %v: work %d, places held %d", freed, c.work, c.held)
			}
		}
	}
	// The places the states keep have a limit of their own.
	for _, over := range []int{0, 1} {
		p := program(true)
		c := newStaleCheck(p, p.Funcs[0])
		c.names = globalsNamed(p)
		c.held = maxHeld + heldEach*1*2 + over
		c.run()
		if c.report != (over == 0) || (len(c.problems) == 1) != (over == 0) {
			t.Errorf("%d places past the limit: the pass reported: %v, %q", over, c.report, c.problems)
		}
	}
	// The places that the states keep are counted where a state is made, where one
	// takes more over a way in, and where states become one.
	c := ruleCheck()
	c.sees[1] = []int32{0, 1}
	c.ways = 3
	for way := 0; way < 5; way++ {
		c.st = c.blank()
		c.st[0].reach = []reach{{place: fieldsOf(ruleS, way), made: []stand{}}}
		c.st[1].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}}}
		c.arrive(1, int32(10+way))
		held := 0
		for _, state := range c.in[1] {
			held += placesHeld(state.have)
		}
		if c.held != held {
			t.Errorf("after %d ways in: %d places counted, the states keep %d", way+1, c.held, held)
		}
	}
	// The locals a borrow was made from are counted with its places, heldFrom of them
	// as one place, over all the locals of the state.
	lists := make([]int32, heldFrom+heldFrom/2)
	if n := placesHeld([]reaches{{reach: []reach{{place: fieldsOf(ruleS, 0)}, {place: fieldsOf(ruleS, 1)}}, from: lists}, {from: lists}}); n != 5 {
		t.Errorf("two places and %d locals that borrows were made from are counted as %d", 2*len(lists), n)
	}
	// A local that was given up on takes a place and says that nothing changed: the
	// count follows what the state keeps all the same.
	c = ruleCheck()
	c.sees[1] = []int32{0, 1}
	c.st[0].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}}}
	c.arrive(1, 10)
	c.in[1][0].have[0].lost = true
	c.unpack(c.in[1][0])
	c.st[0].reach = append(c.st[0].reach, reach{place: fieldsOf(ruleS, 1), made: []stand{}})
	before := placesHeld(c.in[1][0].have)
	changed := c.into(1, 0)
	if after := placesHeld(c.in[1][0].have); changed || after == before || c.held != after {
		t.Errorf("a local that was given up on took a place: changed %v, the state keeps %d, was %d, counted %d", changed, after, before, c.held)
	}
}

// TestDeferredCallAndBorrowThatMovesOn checks what the pass keeps of the place a
// deferred call reaches by a borrow once the borrow is given other places: how many
// places back the call took it, counted to maxBack, and the same of the locals that
// were made through the borrow. A write through the borrow, or through such a local,
// leaves the call's place as it is where the two say the same, and only there.
func TestDeferredCallAndBorrowThatMovesOn(t *testing.T) {
	if asThen(4, 0) != 4 || asThen(4, 1) != earlier(4) || asThen(4, 2) != older(4) || asThen(4, 3) != older(4) {
		t.Errorf("asThen: %d %d %d", asThen(4, 0), asThen(4, 1), asThen(4, 2))
	}
	list := []int32{2, 4}
	once := fromBefore(list, 4)
	twice := fromBefore(withOne(once, 4), 4)
	thrice := fromBefore(twice, 4)
	if !sameNumbers(once, []int32{earlier(4), 2}) || !sameNumbers(twice, []int32{older(4), earlier(4), 2}) || !sameNumbers(thrice, []int32{older(4), 2}) {
		t.Errorf("fromBefore: %v %v %v", once, twice, thrice)
	}
	if same := fromBefore(list, 3); !sameNumbers(same, list) {
		t.Errorf("fromBefore for a local that is not in the list: %v", same)
	}

	// `v` is a deferred call that reaches a field of `s` by `w`, and the write goes
	// through `w`, which is a borrow that was declared with `&` here.
	c := ruleCheck()
	c.f.Locals[ruleW].Ref = true
	held := func(back int32) {
		c.st = c.blank()
		c.st[0].reach = []reach{{place: fieldsOf(ruleS, 1), made: []stand{}}}
		c.st[1].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 1, back: back}}
	}
	write := func() bool {
		c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}}}}, 0, -1)
		return c.st[1].stale != 0
	}
	held(0)
	if write() {
		t.Errorf("a write through the borrow as the call took it made the call's place stale")
	}
	held(1)
	if !write() {
		t.Errorf("a write through the borrow one place later left the call's place good")
	}
	held(1)
	c.st[0].from = []int32{earlier(0)}
	if write() {
		t.Errorf("a write through a borrow that was made from itself one place back made the call's place stale")
	}
	held(2)
	c.st[0].from = []int32{earlier(0)}
	if !write() {
		t.Errorf("a write through the borrow as it stood one place back left good what the call took two places back")
	}
	// The borrow does not decide alone: the count stops at maxBack, where a local may
	// have been made from the borrow before the call took it, and a local may refer to
	// another place on another way. The write must leave the call's place where it is:
	// a write to that place, to a part of it, or to a place it is a field of.
	held(maxBack)
	c.st[0].from = []int32{older(0)}
	if write() {
		t.Errorf("past the count, a write to the call's place made it stale")
	}
	held(maxBack)
	c.st[0].from = []int32{older(0)}
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0, 4), made: []stand{}}}}, 0, -1)
	if c.st[1].stale != 0 {
		t.Errorf("past the count, a write to a part of the call's place made it stale")
	}
	owned := func(back int32, kind ProjKind) {
		held(back)
		c.st[1].reach[0].place.Proj = append(c.st[1].reach[0].place.Proj, Proj{Kind: kind, Local: -1})
	}
	for back := int32(0); back <= maxBack; back++ {
		for _, kind := range []ProjKind{ProjIndex, ProjDeref, ProjPayload, ProjConcrete} {
			owned(back, kind)
			c.st[0].from = []int32{asThen(0, back)}
			if !write() {
				t.Errorf("%d places back: a write to the place that owns the call's place by a step of kind %d left it good", back, kind)
			}
		}
		owned(back, ProjField)
		c.st[0].from = []int32{asThen(0, back)}
		if write() {
			t.Errorf("%d places back: a write to the place the call's place is a field of made it stale", back)
		}
		held(back)
		c.st[0].from = []int32{asThen(0, back)}
		c.st[1].reach[0].deep = true
		if write() {
			t.Errorf("%d places back: a write to the steps that are known made stale a place of the call that was not followed to its end", back)
		}
	}
	// A place that is written and was not followed to its end has no length to go
	// by: the borrow decides while the count tells one time from another, and no
	// longer past it.
	// Such a write changes a reach only where a borrow that both were reached through
	// says so: here another borrow does, by the steps from a part it referred to.
	unknown := func(back int32) bool {
		owned(back, ProjIndex)
		c.st[0].from = []int32{asThen(0, back)}
		c.st[1].reach[0].made, c.st[1].reach[0].tail = []stand{now(2, -2, 0)}, steps(4)
		c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{now(2, -2, 0)}, tail: steps(4), deep: true}}}, 0, -1)
		return c.st[1].stale != 0
	}
	if unknown(0) || unknown(1) {
		t.Errorf("a write through the borrow to a place that was not followed to its end made the call's place stale")
	}
	if !unknown(maxBack) {
		t.Errorf("past the count, a write to a place that was not followed to its end left good what it may own")
	}
	held(maxBack)
	if !write() {
		t.Errorf("past the count, a write through a local that was not made from the borrow left the call's place good")
	}
	part, whole, field := reach{place: fieldsOf(ruleS, 0, 1)}, reach{place: fieldsOf(ruleS, 0)}, reach{place: fieldsOf(ruleS)}
	if !inPlace(part, whole, true) || !inPlace(whole, whole, true) || !inPlace(field, part, true) {
		t.Errorf("inPlace: a part of the place, the place, and a place it is a field of")
	}
	// What a window holds is owned by the slice: only a write to a part leaves it.
	if !inPlace(part, whole, false) || inPlace(whole, whole, false) || inPlace(field, part, false) {
		t.Errorf("inPlace, for what the place owns: a part of the place, the place, and a place it is a field of")
	}
	// A call's place that was not followed to its end: the steps that are known tell.
	far := reach{place: fieldsOf(ruleS, 0), deep: true}
	far.place.Proj = append(far.place.Proj, Proj{Kind: ProjIndex, Local: -1})
	if inPlace(whole, far, true) || !inPlace(far, far, true) {
		t.Errorf("inPlace: a place that was not followed to its end, and a write to what owns the steps that are known")
	}
	// The same call, reached by a window: the write to the place frees what it holds.
	c = ruleCheck()
	held(0)
	if !write() {
		t.Errorf("a write to the slice left good what a call reaches by a window of it")
	}
	held(0)
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0, 4), made: []stand{}}}}, 0, -1)
	if c.st[1].stale != 0 {
		t.Errorf("a write to a part of what a call reaches by a window made it stale")
	}
	// A write that was reached by the window itself and goes as far as the call's
	// place is a write of an element, which frees none: by the window, or by a local
	// that the window led to. One that stops short of the call's place is no element.
	for _, w := range []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 1}, {place: fieldsOf(ruleS, 0), made: []stand{}, led: 1}} {
		held(0)
		c.changed(reaches{reach: []reach{w}}, 0, -1)
		if c.st[1].stale != 0 {
			t.Errorf("a write of an element by the window a call reaches it by made the call's place stale (by %d, led %d)", w.by, w.led)
		}
	}
	// By the same variable that also holds where the call's place was not followed to
	// its end: the variable holds one window, and the call took it as it is.
	for _, w := range []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 1}, {place: fieldsOf(ruleS, 0), made: []stand{}, led: 1}} {
		held(0)
		c.st[1].reach[0].deep = true
		c.changed(reaches{reach: []reach{w}}, 0, -1)
		if c.st[1].stale != 0 {
			t.Errorf("a write of an element by the window made stale a place of the call that was not followed to its end (by %d, led %d)", w.by, w.led)
		}
	}
	held(0)
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS), made: []stand{}, by: 1}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write by the window to what owns the call's place left it good")
	}
	// A write by another variable that holds a window, a window of the window, is a
	// write of an element too, where the call's place was followed to its end. One by
	// a borrow that was declared with `&` is not, and neither is one that stops short.
	for _, w := range []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 2}, {place: fieldsOf(ruleS, 0), made: []stand{}, led: 2}} {
		held(0)
		c.changed(reaches{reach: []reach{w}}, 0, -1)
		if c.st[1].stale != 0 {
			t.Errorf("a write of an element by another window made stale what a call reaches by a window (by %d, led %d)", w.by, w.led)
		}
	}
	held(0)
	c.st[1].reach[0].deep = true
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 2}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write by another window left good a place of the call that was not followed to its end")
	}
	held(0)
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS), made: []stand{}, by: 2}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write by another window to what owns the call's place left it good")
	}
	c.f.Locals[ruleV].Ref = true
	held(0)
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 2}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write by a borrow that was declared with `&` to what a call reaches by a window left it good")
	}
	c.f.Locals[ruleV].Ref = false
	held(0)
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write by no borrow to what a call reaches by a window left it good")
	}
	if l := loose(reach{place: fieldsOf(ruleS, 0, 1), made: []stand{}, by: 1, led: 2, back: 2}, 1); l.by != 1 || l.led != 2 || l.back != 2 {
		t.Errorf("a reach that gave up its steps lost the borrow it was taken by: by %d, led %d, %d places back", l.by, l.led, l.back)
	}
	// Nor is it lost that the place is what a view borrows, or that a turn before led there.
	if l := loose(reach{place: fieldsOf(ruleS, 0, 1), made: []stand{}, behind: true, turn: 3, way: 1}, 1); !l.behind || l.turn != 3 || l.way != 1 {
		t.Errorf("a reach that gave up its steps lost what the loop says of it: behind %t, turn %d, way %d", l.behind, l.turn, l.way)
	}
	// Nor how many borrows it lies behind: what a view borrows stays apart from the variable of the view, which may be
	// written whole.
	of := func(place Place) reach { return reach{place: place, made: []stand{}} }
	ofItself := of(fieldsOf(ruleS, 0))
	one, other := loose(of(Lent(fieldsOf(ruleS, 0))), 0), loose(of(Lent(fieldsOf(ruleS))), 0)
	if one.beyond != 1 || other.beyond != 1 || loose(one, 0).beyond != 1 || loose(ofItself, 0).beyond != 0 {
		t.Errorf("places that were given up lie behind %d, %d and %d borrows", one.beyond, other.beyond, loose(ofItself, 0).beyond)
	}
	if !sameOwner(&one, &other) || sameOwner(&one, &ofItself) {
		t.Errorf("what a view borrows was given up with a part of the variable of the view, or not with what it borrows elsewhere")
	}
	if whole := of(fieldsOf(ruleS)); struck(whole, one) || !struck(whole, loose(ofItself, 0)) {
		t.Errorf("a write to a variable changed what a view in it borrows, or left good a part of it that was given up")
	}
	// What is made from a local that refers to such a place lies as far behind.
	c = ruleCheck()
	c.st[c.dep(LocalPlace(ruleV))].reach = []reach{one}
	if made, _, ok := c.resolve(LocalPlace(ruleV), []Proj{}); !ok || len(made) != 1 || made[0].beyond != 1 {
		t.Errorf("what is made from a place that was given up behind a borrow is %+v", made)
	}
	// A value that holds several things: the place that is written tells by which
	// borrow, and the list of what the value was made from does not.
	c = ruleCheck()
	c.f.Locals[ruleW].Ref = true
	held(0)
	c.st[0].many = true
	c.st[0].from = []int32{0}
	if !write() {
		t.Errorf("a write of a value that holds several things, by another way than the borrow, left the call's place good")
	}
	held(0)
	c.st[0].many = true
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, led: 1}}}, 0, -1)
	if c.st[1].stale != 0 {
		t.Errorf("a write of a value that holds several things, by the borrow, made the call's place stale")
	}
	held(0)
	c.st[0].many = true
	c.st[1].reach[0].place.Proj = append(c.st[1].reach[0].place.Proj, Proj{Kind: ProjIndex, Local: -1})
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, led: 1}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by the borrow, to what owns the call's place left it good")
	}
	// Where the borrow and the way of the write are both variables that hold a window,
	// the write is one of an element, also when the value holds several things.
	element := []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 2}}
	several := func() {
		held(0)
		c.st[0].many = true
	}
	several()
	c.changed(reaches{reach: element}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by a window, left good what a call reaches by a borrow that was declared with `&`")
	}
	c.f.Locals[ruleW].Ref = false
	several()
	c.changed(reaches{reach: element}, 0, -1)
	if c.st[1].stale != 0 {
		t.Errorf("a write of a value that holds several things, by another window, made the place of an element stale")
	}
	several()
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, led: 2}}}, 0, -1)
	if c.st[1].stale != 0 {
		t.Errorf("a write of a value that holds several things, by what another window led to, made the place of an element stale")
	}
	several()
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS), made: []stand{}, by: 2}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by another window, to what owns the call's place left it good")
	}
	several()
	c.st[1].reach[0].deep = true
	c.changed(reaches{reach: element}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by another window, left good a place of the call that was not followed to its end")
	}
	further := fieldsOf(ruleS, 0, 1)
	several()
	c.changed(reaches{reach: []reach{{place: further, made: []stand{}, by: 2}}}, 0, -1)
	if c.st[1].stale != 0 {
		t.Errorf("a write of a value that holds several things, by another window, to a part of the call's place made it stale")
	}
	several()
	c.st[1].reach[0].deep = true
	c.st[1].reach[0].made = []stand{now(5, 0, 0)}
	c.changed(reaches{reach: []reach{{place: further, made: []stand{now(5, 0, 0)}, by: 2}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by another window, left good a place of the call that goes on from the one that is written, where a borrow ties the two together")
	}
	several()
	c.changed(reaches{reach: []reach{{place: further, made: []stand{}}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by no borrow, to a part of the call's place left it good")
	}
	several()
	c.changed(reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}}}}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by no borrow, left good what a call reaches by a window")
	}
	c.f.Locals[ruleV].Ref = true
	several()
	c.changed(reaches{reach: element}, 0, -1)
	if c.st[1].stale == 0 {
		t.Errorf("a write of a value that holds several things, by a borrow that was declared with `&`, left good what a call reaches by a window")
	}
	c.f.Locals[ruleV].Ref = false

	// What two deferred calls took at two times are two reaches of the place, and two
	// states that differ in the time are not alike.
	held(1)
	two := reaches{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 1, back: 0}}}
	if found, _ := known(&two, c.st[1].reach[0]); found {
		t.Errorf("what a call took one place back is taken for what a call took where the borrow stands")
	}
	state := blockState{deps: []int32{0, 1}, have: []reaches{
		{reach: []reach{{place: fieldsOf(ruleS, 1), made: []stand{}}}, from: []int32{}},
		{reach: []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, by: 1, back: 0}}, from: []int32{}},
	}}
	if c.alike(0, state) || c.alikeBut(0, state, false) {
		t.Errorf("two states that differ in how far back a call took a borrow are alike")
	}
	state.have[1].reach[0].back = 1
	if !c.alike(0, state) {
		t.Errorf("two states that say the same are not alike")
	}

	// The count goes up where the borrow is given another place, and stops at maxBack.
	held(0)
	c.st[1].reach = append(c.st[1].reach, reach{place: fieldsOf(ruleS, 2), made: []stand{}, led: 1})
	c.st[1].from = []int32{0}
	for turn := int32(1); turn <= 3; turn++ {
		c.unmade(0, false)
		want := turn
		if want > maxBack {
			want = maxBack
		}
		if got := c.st[1].reach; len(got) != 2 || got[0].back != want || got[1].back != want {
			t.Fatalf("turn %d: %d reaches, want both %d places back", turn, len(got), want)
		}
	}
	if !sameNumbers(c.st[1].from, []int32{older(0)}) {
		t.Errorf("the locals the call was made through, three places on: %v", c.st[1].from)
	}
}

// TestDeferredCallsHeldAgainstEachOther checks the rule where the calls that were held
// back run: a call that writes a place is held against a call that was lent it and may
// still be waiting, unless the write leaves the place where it is for the borrow that
// both took it by, or the facts of the two say that they are never met on one way.
func TestDeferredCallsHeldAgainstEachOther(t *testing.T) {
	run := Stmt{Kind: StmtAssign, Rv: RvRunDefers, Dest: LocalPlace(0), Args: []Operand{Copy(LocalPlace(ruleW), types.Int), Copy(LocalPlace(ruleV), types.Int)}}
	past := false
	found := func(w reach, r reach) bool {
		c := ruleCheck()
		c.f.Locals[ruleW].Ref = true
		c.report = true
		if past {
			c.work = c.limit + 1
		}
		w.made, r.made = []stand{}, []stand{}
		c.st[0].reach = []reach{w}
		c.st[1].reach = []reach{r}
		c.stmtStep(run)
		return len(c.problems) > 0
	}
	owned := fieldsOf(ruleS, 0)
	owned.Proj = append(owned.Proj, Proj{Kind: ProjIndex, Local: -1})
	if !found(reach{place: fieldsOf(ruleS, 0), writes: true}, reach{place: fieldsOf(ruleS, 0)}) {
		t.Errorf("a call that writes a place and a call that was lent it are not held against each other")
	}
	// The report leaves no pair out, however much work the function took to settle.
	past = true
	if !found(reach{place: fieldsOf(ruleS, 0), writes: true}, reach{place: fieldsOf(ruleS, 0)}) {
		t.Errorf("past the work limit, the report left out a call that writes what another was lent")
	}
	past = false
	if found(reach{place: fieldsOf(ruleS, 0)}, reach{place: fieldsOf(ruleS, 0)}) {
		t.Errorf("two calls that read one place are held against each other")
	}
	if found(reach{place: fieldsOf(ruleS, 0), writes: true}, reach{place: fieldsOf(ruleS, 1)}) {
		t.Errorf("two calls that were given two fields are held against each other")
	}
	// The two took the place by one borrow, at two times: the write leaves it there.
	if found(reach{place: fieldsOf(ruleS, 0), writes: true, by: 1}, reach{place: fieldsOf(ruleS, 0), by: 1, back: 1}) {
		t.Errorf("a write in place by the borrow that the other call took the place by is held against it")
	}
	if !found(reach{place: fieldsOf(ruleS, 0), writes: true, by: 1}, reach{place: owned, by: 1, back: 1}) {
		t.Errorf("a write by the same borrow to what owns the place of the other call is not held against it")
	}
	if !found(reach{place: fieldsOf(ruleS, 0), writes: true, by: 2}, reach{place: fieldsOf(ruleS, 0), by: 1, back: 1}) {
		t.Errorf("a write by another borrow is not held against a call that took the place one place back")
	}
	// The writer is the local that the other call took the place by, as it stood then.
	if found(reach{place: fieldsOf(ruleS, 0), writes: true, by: 2}, reach{place: fieldsOf(ruleS, 0), by: 1}) {
		t.Errorf("a write in place through the local that the other call took the place by is held against it")
	}
	// What one call took after no turn of a loop and another after one are never met.
	if found(reach{place: fieldsOf(ruleS, 0), writes: true, facts: fact(2, 0, 0, 10)}, reach{place: fieldsOf(ruleS, 0), facts: fact(2, 1, 1, 10)}) {
		t.Errorf("two calls whose facts cannot both hold are held against each other")
	}
	if !found(reach{place: fieldsOf(ruleS, 0), writes: true, facts: fact(2, 0, 1, 10)}, reach{place: fieldsOf(ruleS, 0), facts: fact(2, 1, 1, 10)}) {
		t.Errorf("two calls whose facts can both hold are not held against each other")
	}
}

// TestStatementThatLeadsToAnother checks leadsTo: a later statement of the block, and a
// block that a way out reaches. What a block reaches is found once, and a function
// that is past its work limit is told that the one may lead to the other.
func TestStatementThatLeadsToAnother(t *testing.T) {
	c := ruleCheck()
	if !c.leadsTo([2]int{0, 0}, [2]int{0, 1}) || c.leadsTo([2]int{0, 1}, [2]int{0, 0}) {
		t.Errorf("two statements of one block that no way leads back to")
	}
	if !c.leadsTo([2]int{0, 0}, [2]int{1, 0}) {
		t.Errorf("the first block does not lead to the second")
	}
	work := c.work
	if !c.leadsTo([2]int{0, 3}, [2]int{1, 0}) || c.work != work {
		t.Errorf("what a block reaches was found a second time: work %d, was %d", c.work, work)
	}
	if c.leadsTo([2]int{1, 0}, [2]int{0, 0}) || c.leadsTo([2]int{1, 0}, [2]int{1, 0}) {
		t.Errorf("the last block leads somewhere")
	}
	if !c.leadsTo([2]int{0, 0}, [2]int{7, 0}) || !c.leadsTo([2]int{-1, 0}, [2]int{0, 0}) {
		t.Errorf("a block that is not there may be anywhere")
	}
	c = ruleCheck()
	c.work = c.limit + 1
	if !c.leadsTo([2]int{1, 0}, [2]int{0, 0}) {
		t.Errorf("past the limit, a statement was said not to lead to another")
	}
	// When the pass reports, nothing is given up, and no answer is cut short.
	c = ruleCheck()
	c.work = c.limit + 1
	c.report = true
	if c.leadsTo([2]int{1, 0}, [2]int{0, 0}) || !c.leadsTo([2]int{0, 0}, [2]int{1, 0}) {
		t.Errorf("past the limit, the report was not told what a block reaches")
	}
	// What is found for two locals is kept for those two, in that order.
	c = ruleCheck()
	c.defers[ruleW] = [][2]int{{0, 1}}
	c.defers[ruleV] = [][2]int{{1, 0}}
	c.defers[ruleS] = [][2]int{{0, 0}}
	for turn := 0; turn < 2; turn++ {
		if !c.deferredBefore(ruleW, ruleV) || c.deferredBefore(ruleW, ruleS) || c.deferredBefore(ruleV, ruleW) || !c.deferredBefore(ruleS, ruleW) {
			t.Errorf("turn %d: which `defer` statement may run before which", turn)
		}
	}
	if !c.deferredBefore(0, ruleW) || !c.deferredBefore(ruleW, 0) {
		t.Errorf("a local whose `defer` statement is not found may be anywhere")
	}
}

// TestWriteToPartOfPlaceNotFollowed checks struck for a place that was not followed to
// its end: a write to it, or to what it is a part of, changes it, and of a write to a
// part of it the pass does not say that it does. A place that a local gave up for the
// number of places it has in it is such a place.
func TestWriteToPartOfPlaceNotFollowed(t *testing.T) {
	whole := reach{place: fieldsOf(ruleS), made: []stand{}}
	place := reach{place: fieldsOf(ruleS, 1), made: []stand{}}
	part := reach{place: fieldsOf(ruleS, 1, 3), made: []stand{}}
	deep := reach{place: fieldsOf(ruleS, 1), deep: true, made: []stand{}}
	all := loose(reach{place: fieldsOf(ruleS, 1, 4, 2), made: []stand{}}, 1)
	if !all.all || !all.deep || !samePlaces(all.place, fieldsOf(ruleS, 1)) {
		t.Fatalf("a place that is given up past its first step: all %v, deep %v", all.all, all.deep)
	}
	for _, r := range []reach{deep, all} {
		if !struck(whole, r) || !struck(place, r) || struck(part, r) || struck(reach{place: fieldsOf(ruleS, 2), made: []stand{}}, r) {
			t.Errorf("a place that was not followed to its end (given up: %v) is struck by the wrong writes", r.all)
		}
	}
}

// TestValueLentWhatALocalRefersTo checks lend where a value is given the bits of a
// dependent local: it refers to what that local refers to, each reach as one reach of
// its own, and it is a value that may refer to several places at once.
func TestValueLentWhatALocalRefersTo(t *testing.T) {
	c := ruleCheck()
	c.st[0].reach = []reach{
		{place: fieldsOf(ruleS, 0), made: []stand{}, sum: true},
		{place: fieldsOf(ruleS, 1), made: []stand{}},
	}
	window := c.f.Locals[ruleW].Type
	c.lend(ruleV, Arg{Value: Copy(LocalPlace(ruleW), window), Pass: PassLend}, false, false, false, false, false, false)
	got := c.st[1]
	if len(got.reach) != 2 || !got.many || !sameNumbers(got.from, []int32{0}) {
		t.Fatalf("the value has %d reaches, many %v, made through %v", len(got.reach), got.many, got.from)
	}
	for _, r := range got.reach {
		if r.sum {
			t.Errorf("a reach of the value stands for all the reaches of its place, as it did in the local")
		}
	}
	// A function value that a `defer` statement takes reaches by the borrow that its
	// literal named, as many places back as the literal took the borrow.
	c = ruleCheck()
	c.st[0].reach = []reach{{place: fieldsOf(ruleS, 0), made: []stand{}, led: 1, back: 1}}
	value := c.p.Types.Func([]types.Type{}, []types.Mode{}, []bool{}, false, c.p.Types.Tuple([]types.Type{}))
	c.lend(ruleV, Arg{Value: Copy(LocalPlace(ruleW), value), Pass: PassLend}, true, false, false, false, false, false)
	if got := c.st[1].reach; len(got) != 1 || got[0].by != 1 || got[0].led != 1 || got[0].back != 1 {
		t.Errorf("what a deferred function value reaches by a borrow that moved on since: %d reaches, first %+v", len(got), got)
	}
}
