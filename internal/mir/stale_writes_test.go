package mir

import "testing"

// TestWhatTwoReachesSayOfWrites holds what is known of the writes to one place that two reaches of it tell
// of: of elements alone only where each that writes at all writes elements alone, and one reach stands for
// another one only where nothing is lost of that.
func TestWhatTwoReachesSayOfWrites(t *testing.T) {
	t.Parallel()
	reads, elements, whole := reach{}, reach{writes: true, within: true}, reach{writes: true}
	for _, c := range []struct {
		name           string
		a, b           reach
		writes, within bool
		stands         bool
	}{
		{"both read", reads, reads, false, false, true},
		{"one writes elements", reads, elements, true, true, false},
		{"the other one reads", elements, reads, true, true, true},
		{"both write elements", elements, elements, true, true, true},
		{"one writes elements, and one the whole", elements, whole, true, false, false},
		{"one writes the whole, and one elements", whole, elements, true, false, true},
		{"one writes the whole", reads, whole, true, false, false},
		{"both write the whole", whole, whole, true, false, true},
	} {
		writes, within := bothWrite(&c.a, &c.b)
		if writes != c.writes || within != c.within {
			t.Errorf("%s: writes %v, elements alone %v, want %v and %v", c.name, writes, within, c.writes, c.within)
		}
		if got := tellsOfWrites(&c.a, &c.b); got != c.stands {
			t.Errorf("%s: the first one stands for the second: %v, want %v", c.name, got, c.stands)
		}
	}
}
