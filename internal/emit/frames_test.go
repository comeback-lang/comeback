package emit_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
	"github.com/comeback-lang/comeback/internal/target"
)

// larger is a program with one function of each kind: small ones that do not ask, one that
// asks, and one in two parts.
const larger = `package main

func leaf(n int) int { return n + 1 }

func small(n int) int { return leaf(n) + 1 }

func again(n int) int {
	if n > 100 {
		return again(n - 1)
	}
	return small(n)
}

func big(n int) int {
	var a [3000]int
	a[n] = again(n)
	return a[n] + a[0]
}

func main() {
	println(again(1), big(2))
}
`

// reportOf returns the sizes of frames as clang writes them.
func reportOf(sizes map[string]string) string {
	lines := ""
	for name, size := range sizes {
		lines += "a:b.cb:3:" + name + "\t" + size + "\tstatic\n"
	}
	return lines
}

// partOf returns the name of the function that holds the variables of a large one.
func partOf(text string) string {
	_, name, _ := strings.Cut(text, "call void @cb.frame.")
	name, _, _ = strings.Cut(name, "(")
	return "cb.frame." + name
}

// TestLargerFrames: what clang reports of the frames is held against what the module leaves
// for them, and a module that is emitted with what was found leaves enough.
func TestLargerFrames(t *testing.T) {
	ir := emitText(t, "larger.cb", larger, emit.Options{})
	fits := map[string]string{"main.leaf": "40", "main.small": "56", "main.again": "104", "cb.frame.1": "24200", "main.big": "24", "main.main": "88"}
	if got, wrong := emit.Larger(ir, reportOf(fits), emit.Options{}); len(got) > 0 || wrong != "" {
		t.Errorf("frames that fit are found to be larger: %v, %s", got, wrong)
	}
	if got, wrong := emit.Larger(ir, "no line of a report\nx\ty\tz\n:\t99\tstatic\n", emit.Options{}); len(got) > 0 || wrong != "" {
		t.Errorf("what is no report makes a frame larger: %v, %s", got, wrong)
	}
	if got, wrong := emit.Larger(ir, "a.cb:1:other\t9999\tstatic\n", emit.Options{}); len(got) > 0 || !strings.Contains(wrong, "9999 bytes for a function that the module does not have") {
		t.Errorf("a large frame of a function that is not there: %v, %q", got, wrong)
	}
	fits["cb.main"] = "4200" // the first frame, for which the whole stack is there
	if got, wrong := emit.Larger(ir, reportOf(fits), emit.Options{Frames: map[string]int64{"cb.main": 4200}}); len(got) > 0 || wrong != "" {
		t.Errorf("the frame that a program begins with does not fit: %v, %s", got, wrong)
	}
	delete(fits, "cb.main")
	if target.Native.LargeFrame() >= 20000 {
		t.Fatal("the frame of 20000 bytes in this test is no large one")
	}
	for _, test := range []struct {
		name, function, size string
		asks                 string // the functions of the program that ask the second time
		needs                string // the room that the function asks for, when it has two parts
	}{
		{"two functions that are small, and not together", "main.leaf", "4090", "main.again main.leaf main.main main.small", ""},
		{"one that asks, whose frame is large", "main.again", "20000", "main.main", "20000"},
		{"the part that holds the variables of a large one", "cb.frame.1", "50000", "main.again main.main", "50000"},
		{"a copy that clang made of one for the arguments it is given", "main.again.specialized.1", "20000", "main.main", "20000"},
	} {
		sizes := map[string]string{}
		for name, size := range fits {
			sizes[name] = size
		}
		sizes[test.function] = test.size
		name := test.function
		switch name {
		case "cb.frame.1":
			name = "main.big"
		case "main.again.specialized.1":
			name = "main.again"
		}
		found, wrong := emit.Larger(ir, reportOf(sizes), emit.Options{})
		if found[name] == 0 || wrong == "" {
			t.Errorf("%s: nothing is found of `%s`: %v", test.name, name, found)
			continue
		}
		second := emitText(t, "larger.cb", larger, emit.Options{Frames: found})
		all := definitions(second)
		asks := []string{}
		for of, text := range all {
			if strings.Contains(text, "%cb.low = ") && strings.HasPrefix(of, "main.") {
				asks = append(asks, of)
			}
		}
		sort.Strings(asks)
		if got := strings.Join(asks, " "); got != test.asks {
			t.Errorf("%s: %q ask, want %q", test.name, got, test.asks)
		}
		if test.needs != "" && !strings.Contains(all[name], "call void @cb.stack.room(i64 "+test.needs+",") {
			t.Errorf("%s: `%s` does not ask for what its frame takes", test.name, name)
		}
		// clang makes the same frames again, under the names that they have now.
		if name == "main.again" {
			sizes[partOf(all["main.big"])], sizes[partOf(all["main.again"])], sizes["main.again"] = "24200", "20000", "24"
		}
		if test.function != name && name == "main.again" {
			sizes[test.function] = "20" // what is left of the copy is that of the first part
		}
		if left, wrong := emit.Larger(second, reportOf(sizes), emit.Options{Frames: found}); len(left) > 0 || wrong != "" {
			t.Errorf("%s: the second module leaves too little: %v, %s", test.name, left, wrong)
		}
	}
}

// TestLargerFramesThatPassACallOn: a function that only passes a call on may take more than such
// a one takes without a check, as long as what it calls stays small with it. Where that is deep,
// the function asks once its size is known.
func TestLargerFramesThatPassACallOn(t *testing.T) {
	const program = `package main

func again(n int) {
	if n > 0 {
		again(n - 1)
	}
}

func flat(n int) { println(n) }

func f(n int) {
	defer flat(n)
	defer again(n)
}

func main() { f(3) }
`
	ir := emitText(t, "passes.cb", program, emit.Options{})
	run := func(name string) string {
		for of := range definitions(ir) {
			if strings.HasPrefix(of, name) && strings.HasSuffix(of, "$run") {
				return of
			}
		}
		t.Fatalf("no function runs a deferred call of `%s`:\n%s", name, ir)
		return ""
	}
	flat, again := run("main.f.defer1"), run("main.f.defer2")
	if got, wrong := emit.Larger(ir, reportOf(map[string]string{flat: "1640"}), emit.Options{}); len(got) > 0 || wrong != "" {
		t.Errorf("a function that passes a call on to a small one: %v, %s", got, wrong)
	}
	report := reportOf(map[string]string{again: "1640"})
	found, wrong := emit.Larger(ir, report, emit.Options{})
	if found[again] != 1640 || !strings.Contains(wrong, "passes a call on and does not ask") {
		t.Errorf("a function that passes a call on to a deep one: %v, %q", found, wrong)
	}
	second := emitText(t, "passes.cb", program, emit.Options{Frames: found})
	if !strings.Contains(definitions(second)[again], "%cb.low = ") {
		t.Errorf("`%s` does not ask once its frame is known:\n%s", again, definitions(second)[again])
	}
	if left, wrong := emit.Larger(second, report, emit.Options{Frames: found}); len(left) > 0 || wrong != "" {
		t.Errorf("the second module leaves too little: %v, %s", left, wrong)
	}
}
