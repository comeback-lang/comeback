package lldb

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/rtir"
)

// of returns what stands in a file of the package `runtime`.
func of(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "runtime", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// between returns the part of a text from one piece of it up to the next place of another.
func between(t *testing.T, text string, from string, to string) string {
	t.Helper()
	_, rest, is := strings.Cut(text, from)
	part, _, ends := strings.Cut(rest, to)
	if !is || !ends {
		t.Fatalf("there is no %q with %q behind it", from, to)
	}
	return part
}

// all returns what the first group of a pattern finds in a text, each time.
func all(text string, pattern string) []string {
	out := []string{}
	for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// TestErrors holds what the debugger says of an error of the runtime to what the report of the program says: each
// type has a row, and each piece of its text is there.
func TestErrors(t *testing.T) {
	errors := of(t, "error.cb")
	types := all(errors, `func \(e (\w+)\) Error\(\) string`)
	rows := all(between(t, Text(), "FAILED = {\n", "\n}\n"), `"runtime\.(\w+)": `)
	slices.Sort(types)
	slices.Sort(rows)
	if len(types) < 10 || !slices.Equal(types, rows) {
		t.Errorf("the errors of the runtime are\n%v\nand the debugger knows\n%v", types, rows)
	}
	if lead := between(t, between(t, errors, "leadingText ", "\n"), "\"", "\""); !strings.Contains(Text(), `"`+lead+`" + FAILED`) {
		t.Errorf("the debugger begins with something else than %q", lead)
	}
	for _, line := range strings.Split(errors, "\n") {
		if strings.Contains(line, "return leadingText") {
			for _, piece := range all(line, `"([^"]*)"`) {
				if !strings.Contains(Text(), piece) {
					t.Errorf("the debugger never says %q", piece)
				}
			}
		}
	}
}

// TestGoroutines holds the numbers of the states and of the reasons to wait, and the words for these, to those of the
// runtime.
func TestGoroutines(t *testing.T) {
	if !strings.Contains(Text(), "\nSTORAGE = \""+rtir.ScheduleName+"\" ") {
		t.Errorf("the debugger does not look for the goroutines at %s", rtir.ScheduleName)
	}
	states := all(between(t, of(t, "sched.cb"), "// The states of a goroutine.\nconst (\n", "\n)"), `(?m)^\t(\w+)`)
	names, numbers, _ := strings.Cut("ENDED, "+between(t, Text(), "\nENDED, ", "\n"), " = ")
	named, numbered := strings.Split(names, ", "), strings.Split(numbers, ", ")
	if len(named) != 5 || len(numbered) != len(named) {
		t.Fatalf("the states are written in another way: %s = %s", names, numbers)
	}
	for i, name := range named {
		if at := slices.Index(states, strings.ToLower(name)); strconv.Itoa(at) != numbered[i] {
			t.Errorf("the state %s is %s for the debugger, and %d for the runtime", name, numbered[i], at)
		}
	}
	waits := of(t, "chan.cb")
	words := strings.ReplaceAll(between(t, waits, "switch g.waitsTo {\n", "\n\t\t}\n"), "`", "")
	want := []string{}
	for _, reason := range all(between(t, waits, "// What a goroutine waits for, as routine.waitsTo says it.\nconst (\n", "\n)"), `(?m)^\t(\w+)`) {
		want = append(want, between(t, words, "case "+reason+":\n\t\t\twrite(\" ", "\")"))
	}
	if got := all(between(t, Text(), "REASONS = (\n", "\n)"), `"(.*)"`); len(want) < 10 || !slices.Equal(got, want) {
		t.Errorf("a goroutine\n%s\nas the report says, and for the debugger it\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// TestStops looks for the functions of the runtime that the debugger stops in, and for those it names an error by.
func TestStops(t *testing.T) {
	runtime := of(t, "unwind.cb") + of(t, "chan.cb") + of(t, "sched.cb")
	stops := 0
	for _, name := range all(Text(), `"runtime\.(\w+)"`) {
		if strings.HasSuffix(name, "Error") {
			continue // see TestErrors
		}
		stops++
		if !strings.Contains(runtime, "\nfunc "+name+"(") {
			t.Errorf("the runtime has no function `%s`", name)
		}
	}
	if stops < 7 {
		t.Errorf("only %d functions of the runtime are named", stops)
	}
	if !strings.Contains(runtime, "\nfunc raise(value sink any)") {
		t.Error("the value of a panic is no parameter `value` of raise any more")
	}
}
