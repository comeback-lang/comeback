package golden

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
)

// ShardVar is the environment variable that names the part of the cases a run takes.
const ShardVar = "CB_SHARD"

// Shard is one part of the cases out of several: part Index of Count, counted from 1.
// A suite that is too long for one job is run as Count jobs side by side, each with a
// part of its own. The zero value is the whole: it holds every case.
//
// A case is in the part that a hash of its name picks. So it stays in its part when
// other cases are added or removed, and the parts of one count hold every case exactly
// once between them.
type Shard struct {
	Index int
	Count int
}

// MaxShards is the largest number of parts that a suite is cut into.
const MaxShards = 1000

// ParseShard reads a part as the variable CB_SHARD writes it: `2/3` is the second part
// of three. The empty text is the whole. Both numbers are written plainly, with no
// sign, no space and no zero in front, so that a part has one way to be written.
func ParseShard(text string) (Shard, error) {
	if text == "" {
		return Shard{}, nil
	}
	bad := fmt.Errorf("%q is not a part of the cases: write it as 2/3, the second part of three", text)
	index, count, found := strings.Cut(text, "/")
	if !found {
		return Shard{}, bad
	}
	k, err := strconv.Atoi(index)
	if err != nil {
		return Shard{}, bad
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return Shard{}, bad
	}
	if n < 1 || strconv.Itoa(k)+"/"+strconv.Itoa(n) != text {
		return Shard{}, bad
	}
	if n > MaxShards {
		return Shard{}, fmt.Errorf("%q is not a part of the cases: a suite is cut into %d parts at most", text, MaxShards)
	}
	if k < 1 || k > n {
		return Shard{}, fmt.Errorf("%q is not a part of the cases: the parts of %d are 1/%d to %d/%d", text, n, n, n, n)
	}
	return Shard{Index: k, Count: n}, nil
}

// Has reports whether the part holds the case of that name.
func (s Shard) Has(name string) bool {
	if s.Count <= 1 {
		return true
	}
	h := fnv.New32a()
	h.Write([]byte(name))
	return int(h.Sum32()%uint32(s.Count)) == s.Index-1
}

// First reports whether the part is the first one, or the whole. What a suite does
// not split is run by the first part alone.
func (s Shard) First() bool {
	return s.Index <= 1
}

// String writes the part as CB_SHARD does, and the whole as `all`.
func (s Shard) String() string {
	if s.Count <= 1 {
		return "all"
	}
	return strconv.Itoa(s.Index) + "/" + strconv.Itoa(s.Count)
}
