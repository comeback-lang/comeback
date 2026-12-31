// Package repair has what `cb fix` does with texts: which of the changes that messages offer go
// together, what a file is once they are made, and how the difference is shown.
package repair

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/source"
)

// Change is a fix of one message, in the file that it changes.
type Change struct {
	Path        string      // the file, as messages show it
	Span        source.Span // what is replaced, in the text of that file
	Replacement string
	Text        string // what the change does, as the message says it
	Code        string // the code of the message
	Message     string // its headline
}

// same reports whether two changes put the same text in the same place.
func same(a Change, b Change) bool {
	return a.Path == b.Path && a.Span == b.Span && a.Replacement == b.Replacement
}

// meet reports whether two changes touch the same bytes of a file, or both write something at one
// point, so that the one cannot be made without a word on the other.
func meet(a Change, b Change) bool {
	if a.Path != b.Path {
		return false
	}
	if a.Span.Start == a.Span.End || b.Span.Start == b.Span.End {
		return a.Span.Start <= b.Span.End && b.Span.Start <= a.Span.End
	}
	return a.Span.Start < b.Span.End && b.Span.Start < a.Span.End
}

// Together returns the changes that can be made in one step, in the order of the files and of the
// places in them. Of those that meet, the one that stands first in the list is taken, and the others
// wait for the next step. What several messages ask for alike is made once.
func Together(changes []Change) []Change {
	out := []Change{}
	for _, c := range changes {
		fits := true
		for _, taken := range out {
			fits = fits && !same(c, taken) && !meet(c, taken)
		}
		if fits {
			out = append(out, c)
		}
	}
	return Sorted(out)
}

// Apply returns a text with the changes made that are of the file with a path. They stand in the order
// that Together gives them.
func Apply(path string, text string, changes []Change) string {
	var b strings.Builder
	at := 0
	for _, c := range changes {
		if c.Path != path || c.Span.Start < at || c.Span.End > len(text) || c.Span.End < c.Span.Start {
			continue
		}
		b.WriteString(text[at:c.Span.Start])
		b.WriteString(c.Replacement)
		at = c.Span.End
	}
	b.WriteString(text[at:])
	return b.String()
}

// Moved returns where a place of a file is once changes were made in it: the place itself, and further on
// by what the changes in front of it added.
func Moved(path string, offset int, changes []Change) int {
	out := offset
	for _, c := range changes {
		if c.Path == path && c.Span.End <= offset {
			out += len(c.Replacement) - (c.Span.End - c.Span.Start)
		}
	}
	return out
}

// Has reports whether a change is in a list: the same text in the same place, for the same message.
func Has(changes []Change, c Change) bool {
	for _, other := range changes {
		if same(c, other) && c.Code == other.Code {
			return true
		}
	}
	return false
}

// Start returns the first n of a list of changes.
func Start(changes []Change, n int) []Change {
	out := []Change{}
	for i := 0; i < n; i++ {
		out = append(out, changes[i])
	}
	return out
}

// Files returns the files that changes lie in, each once, in the order of their names.
func Files(changes []Change) []string {
	out, known := []string{}, map[string]bool{}
	for _, c := range changes {
		if !known[c.Path] {
			known[c.Path] = true
			out = append(out, c.Path)
		}
	}
	return InOrder(out)
}

// InOrder returns names in their order.
func InOrder(names []string) []string {
	out := []string{}
	out = append(out, names...)
	sort.Strings(out)
	return out
}

// Follow returns changes with their places as they are once a step was made. A change of the step itself
// has the place of what it wrote.
func Follow(changes []Change, step []Change) []Change {
	out := []Change{}
	for _, c := range changes {
		start, end := Moved(c.Path, c.Span.Start, step), Moved(c.Path, c.Span.End, step)
		if Has(step, c) {
			start = Moved(c.Path, c.Span.Start, others(step, c))
			end = start + len(c.Replacement)
		}
		c.Span = source.Span{Start: start, End: end}
		out = append(out, c)
	}
	return out
}

// others returns the changes of a step but for one.
func others(step []Change, c Change) []Change {
	out := []Change{}
	for _, other := range step {
		if !same(other, c) {
			out = append(out, other)
		}
	}
	return out
}

// Sorted returns changes in the order of the files, and of the places in them.
func Sorted(changes []Change) []Change {
	out := Start(changes, len(changes))
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Span.Start < out[j].Span.Start
	})
	return out
}

// context is how many lines that did not change a diff shows around those that did.
const context = 3

// maxEdits is how many lines that differ the search for the shortest difference goes through. Past that
// everything between the first line that differs and the last one is shown as replaced.
const maxEdits = 2000

// edit is one line of a difference: kept (' '), taken away ('-') or added ('+').
type edit struct {
	kind byte
	line string
}

// lines cuts a text into its lines, each with its line ending.
func lines(text string) []string {
	out := []string{}
	for text != "" {
		n := strings.Index(text, "\n") + 1
		if n == 0 {
			n = len(text)
		}
		out = append(out, text[:n])
		text = text[n:]
	}
	return out
}

// between returns the shortest list of edits that makes the one list of lines out of the other: the
// algorithm of Myers, which follows the furthest way for each number of edits.
func between(a []string, b []string) []edit {
	first := 0
	for first < len(a) && first < len(b) && a[first] == b[first] {
		first++
	}
	last := 0
	for last < len(a)-first && last < len(b)-first && a[len(a)-1-last] == b[len(b)-1-last] {
		last++
	}
	out := []edit{}
	for i := 0; i < first; i++ {
		out = append(out, edit{kind: ' ', line: a[i]})
	}
	n, m := len(a)-first-last, len(b)-first-last
	most := min(n+m, maxEdits)
	// ways has, for each number of edits, how far into a each diagonal got: the diagonal k is at most+1+k.
	ways := [][]int{}
	far := make([]int, 2*most+3)
	found := -1
	for d := 0; d <= most && found < 0; d++ {
		was := make([]int, len(far))
		copy(was, far)
		ways = append(ways, was)
		for k := -d; k <= d; k += 2 {
			at, x := most+1+k, 0
			if k == -d || k != d && far[at-1] < far[at+1] {
				x = far[at+1]
			} else {
				x = far[at-1] + 1
			}
			for x < n && x-k < m && a[first+x] == b[first+x-k] {
				x++
			}
			far[at] = x
			if x >= n && x-k >= m {
				found = d
				break
			}
		}
	}
	middle := []edit{}
	if found < 0 {
		for i := m - 1; i >= 0; i-- {
			middle = append(middle, edit{kind: '+', line: b[first+i]})
		}
		for i := n - 1; i >= 0; i-- {
			middle = append(middle, edit{kind: '-', line: a[first+i]})
		}
	}
	x, y := n, m
	for d := found; d >= 0; d-- {
		was, k := ways[d], x-y
		at, from := most+1+k, 0
		if k == -d || k != d && was[at-1] < was[at+1] {
			from = was[at+1]
			k++
		} else {
			from = was[at-1]
			k--
		}
		if d == 0 {
			from, k = 0, 0
		}
		before := from - k
		for x > from && y > before && d >= 0 && a[first+x-1] == b[first+y-1] {
			middle = append(middle, edit{kind: ' ', line: a[first+x-1]})
			x--
			y--
		}
		if d == 0 {
			break
		}
		if x > from {
			middle = append(middle, edit{kind: '-', line: a[first+x-1]})
		} else {
			middle = append(middle, edit{kind: '+', line: b[first+y-1]})
		}
		x, y = from, before
	}
	for i := len(middle) - 1; i >= 0; i-- {
		out = append(out, middle[i])
	}
	for i := len(a) - last; i < len(a); i++ {
		out = append(out, edit{kind: ' ', line: a[i]})
	}
	return out
}

// Diff returns what differs between two texts of a file as a unified diff, which `patch` and `git apply`
// read, and nothing where the two are alike.
func Diff(path string, before string, after string) string {
	if before == after {
		return ""
	}
	edits := between(lines(before), lines(after))
	var b strings.Builder
	b.WriteString("--- " + path + "\n+++ " + path + "\n")
	oldLine, newLine := 1, 1
	for i := 0; i < len(edits); {
		if edits[i].kind == ' ' {
			i++
			oldLine++
			newLine++
			continue
		}
		start := max(0, i-context)
		// The hunk goes on for as long as the next change is near enough to share its lines.
		end, quiet := i, 0
		for end < len(edits) && quiet <= 2*context {
			if edits[end].kind == ' ' {
				quiet++
			} else {
				quiet = 0
			}
			end++
		}
		end -= max(0, quiet-context)
		oldCount, newCount := 0, 0
		for _, e := range edits[start:end] {
			if e.kind != '+' {
				oldCount++
			}
			if e.kind != '-' {
				newCount++
			}
		}
		b.WriteString("@@ -" + part(oldLine-(i-start), oldCount) + " +" + part(newLine-(i-start), newCount) + " @@\n")
		for _, e := range edits[start:end] {
			b.WriteString(string([]byte{e.kind}) + e.line)
			if !strings.HasSuffix(e.line, "\n") {
				b.WriteString("\n\\ No newline at end of file\n")
			}
		}
		for ; i < end; i++ {
			if edits[i].kind != '+' {
				oldLine++
			}
			if edits[i].kind != '-' {
				newLine++
			}
		}
	}
	return b.String()
}

// part returns the lines of a hunk as a diff names them: the first one and how many there are. A hunk
// without lines on one side names the line in front of it.
func part(first int, count int) string {
	if count == 0 {
		first--
	}
	if count == 1 {
		return strconv.Itoa(first)
	}
	return strconv.Itoa(first) + "," + strconv.Itoa(count)
}
