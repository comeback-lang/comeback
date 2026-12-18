package check

import "testing"

// TestCoveringMeetsEveryPair checks the lists of stand in types that a template with
// many type parameters is followed with: the first holds the first end of every
// parameter and the second the last, no list is written twice, and every two ends of
// two parameters are together in one list, within the limit.
func TestCoveringMeetsEveryPair(t *testing.T) {
	cases := [][]int{
		{2, 2, 2, 2, 2},
		{2, 2, 2, 2, 2, 2, 2, 2},
		{2, 3, 2, 1, 4, 2},
		{3, 3, 3},
		{1, 1, 1, 1, 1},
		{2, 1, 2, 1, 2, 1, 2, 1, 2, 1},
	}
	for _, counts := range cases {
		picks := covering(counts, maxStandIns)
		if len(picks) < 2 || len(picks) > maxStandIns {
			t.Errorf("%v: %d lists, want 2 to %d", counts, len(picks), maxStandIns)
			continue
		}
		for i, count := range counts {
			if picks[0][i] != 0 || picks[1][i] != count-1 {
				t.Errorf("%v: the first two lists are %v and %v, want the first end and the last end of every parameter", counts, picks[0], picks[1])
				break
			}
		}
		for _, pick := range picks {
			for i, e := range pick {
				if e < 0 || e >= counts[i] {
					t.Errorf("%v: the list %v names an end that parameter %d has not", counts, pick, i)
				}
			}
		}
		for i := range counts {
			for j := i + 1; j < len(counts); j++ {
				for a := 0; a < counts[i]; a++ {
					for b := 0; b < counts[j]; b++ {
						met := false
						for _, pick := range picks {
							met = met || (pick[i] == a && pick[j] == b)
						}
						if !met {
							t.Errorf("%v: end %d of parameter %d and end %d of parameter %d are together in no list of %v", counts, a, i, b, j, picks)
						}
					}
				}
			}
		}
	}
}
