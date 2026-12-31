package golden

import (
	"strconv"
	"testing"
)

func TestParseShard(t *testing.T) {
	good := []struct {
		text string
		want Shard
		name string
	}{
		{"", Shard{}, "all"},
		{"1/1", Shard{Index: 1, Count: 1}, "all"},
		{"1/3", Shard{Index: 1, Count: 3}, "1/3"},
		{"3/3", Shard{Index: 3, Count: 3}, "3/3"},
		{"12/20", Shard{Index: 12, Count: 20}, "12/20"},
		{"1000/1000", Shard{Index: 1000, Count: 1000}, "1000/1000"},
	}
	for _, c := range good {
		got, err := ParseShard(c.text)
		if err != nil || got != c.want {
			t.Errorf("ParseShard(%q) = %+v, %v; want %+v", c.text, got, err, c.want)
		}
		if got.String() != c.name {
			t.Errorf("ParseShard(%q) is written %q, want %q", c.text, got.String(), c.name)
		}
	}
	bad := []struct{ text, want string }{
		{"2", `"2" is not a part of the cases: write it as 2/3, the second part of three`},
		{"a/3", `"a/3" is not a part of the cases: write it as 2/3, the second part of three`},
		{"2/", `"2/" is not a part of the cases: write it as 2/3, the second part of three`},
		{"2/0", `"2/0" is not a part of the cases: write it as 2/3, the second part of three`},
		{"1/-3", `"1/-3" is not a part of the cases: write it as 2/3, the second part of three`},
		{"2/3/4", `"2/3/4" is not a part of the cases: write it as 2/3, the second part of three`},
		{" 2/3", `" 2/3" is not a part of the cases: write it as 2/3, the second part of three`},
		{"+2/3", `"+2/3" is not a part of the cases: write it as 2/3, the second part of three`},
		{"02/03", `"02/03" is not a part of the cases: write it as 2/3, the second part of three`},
		{"2/3 ", `"2/3 " is not a part of the cases: write it as 2/3, the second part of three`},
		{"1/1001", `"1/1001" is not a part of the cases: a suite is cut into 1000 parts at most`},
		{"1/4294967296", `"1/4294967296" is not a part of the cases: a suite is cut into 1000 parts at most`},
		{"1/99999999999999999999", `"1/99999999999999999999" is not a part of the cases: write it as 2/3, the second part of three`},
		{"0/3", `"0/3" is not a part of the cases: the parts of 3 are 1/3 to 3/3`},
		{"4/3", `"4/3" is not a part of the cases: the parts of 3 are 1/3 to 3/3`},
		{"-1/3", `"-1/3" is not a part of the cases: the parts of 3 are 1/3 to 3/3`},
	}
	for _, c := range bad {
		got, err := ParseShard(c.text)
		if err == nil || err.Error() != c.want {
			t.Errorf("ParseShard(%q) = %+v, %v; want the error %q", c.text, got, err, c.want)
		}
	}
}

// TestShardsHoldEveryCaseOnce is the property that makes a suite safe to split: of the
// parts of one count, exactly one holds a case. It is held over the real cases, and
// over names enough to show that no part is left empty or takes far more than its
// share.
func TestShardsHoldEveryCaseOnce(t *testing.T) {
	names := []string{}
	for _, kind := range []string{"run", "fail", "mir", "check", "warn", "hint"} {
		cases, err := Discover("../" + kind)
		if err != nil {
			t.Fatal(err)
		}
		if kind != "check" && len(cases) == 0 {
			t.Fatalf("no cases found in ../%s", kind)
		}
		for _, c := range cases {
			names = append(names, c.Name)
		}
	}
	for i := 0; i < 2000; i++ {
		names = append(names, "made_up_"+strconv.Itoa(i))
	}
	for count := 1; count <= 12; count++ {
		held := make([]int, count)
		for _, name := range names {
			in := 0
			for index := 1; index <= count; index++ {
				if (Shard{Index: index, Count: count}).Has(name) {
					in++
					held[index-1]++
				}
			}
			if in != 1 {
				t.Fatalf("%q is in %d of the %d parts, want exactly 1", name, in, count)
			}
		}
		share := len(names) / count
		for index, n := range held {
			if n < share*3/4 || n > share*5/4 {
				t.Errorf("part %d/%d holds %d of %d names, far from its share of %d", index+1, count, n, len(names), share)
			}
		}
	}
	for _, name := range names {
		if !(Shard{}).Has(name) || !(Shard{Index: 1, Count: 1}).Has(name) {
			t.Fatalf("the whole does not hold %q", name)
		}
	}
}

// TestShardOfACaseStays pins the part of a few names, so that the function which picks
// the part of a case is changed on purpose only. The name of a job, as `golden 2/3`, is
// where a case that failed is run again by hand, and it should go on meaning the same
// cases.
func TestShardOfACaseStays(t *testing.T) {
	want := map[string]int{
		"hello":              1,
		"calc":               2,
		"borrows_read":       3,
		"enum_wire_protocol": 1,
		"not_main_package":   2,
	}
	for name, part := range want {
		got := 0
		for index := 1; index <= 3; index++ {
			if (Shard{Index: index, Count: 3}).Has(name) {
				got = index
			}
		}
		if got != part {
			t.Errorf("%q is in part %d/3, want %d/3", name, got, part)
		}
	}
}

func TestOnlyTheFirstShardIsFirst(t *testing.T) {
	for _, c := range []struct {
		shard Shard
		first bool
	}{
		{Shard{}, true},
		{Shard{Index: 1, Count: 1}, true},
		{Shard{Index: 1, Count: 4}, true},
		{Shard{Index: 2, Count: 4}, false},
		{Shard{Index: 4, Count: 4}, false},
	} {
		if c.shard.First() != c.first {
			t.Errorf("%+v: First() = %v, want %v", c.shard, c.shard.First(), c.first)
		}
	}
}
