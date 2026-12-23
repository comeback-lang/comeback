package tests

import (
	"os"
	"testing"

	"github.com/comeback-lang/comeback/tests/golden"
)

// part returns the part of the cases that this run takes. The variable CB_SHARD names
// it, as `2/3` for the second part of three, and the recipes set it from their
// parameter: `just golden 2/3`. Without it a run takes every case.
//
// A suite that is too long for one job is run as several, one for each part. The
// tests that walk the cases run those of the part; a test that walks none calls whole.
func part(t *testing.T) golden.Shard {
	t.Helper()
	shard, err := golden.ParseShard(os.Getenv(golden.ShardVar))
	if err != nil {
		t.Fatalf("%s: %v", golden.ShardVar, err)
	}
	return shard
}

// whole is called by a test that is not split into parts. The test runs with the first
// part and is skipped with the others, so that the parts of a suite run it once between
// them.
func whole(t *testing.T) {
	t.Helper()
	if shard := part(t); !shard.First() {
		t.Skipf("the test is not split into parts: it runs with part 1/%d", shard.Count)
	}
}

// inPart returns the cases that the part holds, in their order.
func inPart(shard golden.Shard, cases []golden.Case) []golden.Case {
	kept := []golden.Case{}
	for _, c := range cases {
		if shard.Has(c.Name) {
			kept = append(kept, c)
		}
	}
	return kept
}

// ofPart returns what the line of counts that a test prints says after the name of the
// test: nothing for a run of every case, and the part otherwise.
func ofPart(shard golden.Shard) string {
	if shard.Count <= 1 {
		return ""
	}
	return ", part " + shard.String()
}
