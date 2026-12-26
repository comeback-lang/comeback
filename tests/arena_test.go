package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/arena"
)

// What a program of any sensible length does not reach in the package `arena`: a slot that
// has had as many values as there are generations, and an arena or a Log that is full.
// smaller returns a file of the package, in a package `small`, with numbers of 8 bits in the
// place of those of 32.
func smaller(t *testing.T, name string, changes []change) string {
	t.Helper()
	for _, f := range arena.Files() {
		if f.Name != name {
			continue
		}
		text := f.Text
		for _, c := range append(changes, change{"package arena\n", "package small\n", 1}) {
			if n := strings.Count(text, c.from); n != c.count {
				t.Fatalf("`%s` stands %d times in %s of the package `arena`, want %d: does the change for this test still fit?", c.from, n, name, c.count)
			}
			text = strings.ReplaceAll(text, c.from, c.to)
		}
		return text
	}
	t.Fatalf("the package `arena` has no file %s", name)
	return ""
}

type change struct {
	from, to string
	count    int
}

const arenaAtItsEnds = `package main

import "example.com/ends/small"

func main() {
	var a small.Arena[string]
	first := a.Insert("first")
	a.Remove(first)
	found, slots := 0, map[small.Handle[string]]bool{}
	for range 1000 {
		h := a.Insert("again")
		slots[h] = true
		if _ := a.Get(first) {
			found++
		}
		a.Remove(h)
		if _ := a.Get(h) {
			found++
		}
	}
	// No handle was given twice, and the first one has found nothing.
	var zero small.Handle[string]
	println(found, len(slots), a.Len(), a.Get(zero) == none)
	twice, more := 0, map[small.Handle[string]]bool{}
	for range 700 {
		for range 3 {
			h := a.Insert("cleared")
			if more[h] or { false } || slots[h] or { false } {
				twice++
			}
			more[h] = true
		}
		a.Clear()
	}
	println(twice, len(more), a.Len())

	var full small.Arena[int]
	for i := range 256 {
		full.Insert(i)
	}
	println(full.Len())
	var last small.Handle[int]?
	for h, i := range full.All() {
		if i == 255 {
			last = h
		}
	}
	println(full.Get(last or { return }) or { -1 })
	full.Insert(256)
}
`

func TestArenaAtItsEnds(t *testing.T) {
	small := smaller(t, "arena.cb", []change{{"uint32", "uint8", 9}, {"1<<32", "1<<8", 1}, {"4294967296", "256", 1}})
	panicsAtItsEnd(t, small, arenaAtItsEnds, "0 1000 0 true\n0 2100 0\n256\n255\n", "arena: no more than 256 values fit")
}

const logAtItsEnds = `package main

import "example.com/ends/small"

func try(what string, f func()) (ok bool) {
	defer func() {
		if p := recover() {
			println(what, p.(string) or { "" })
		}
	}()
	f()
	return true
}

func main() {
	var l small.Log[int]
	for i := range 236 {
		l.Push(i)
	}
	// Four places are left: five values do not fit, and none of them is added.
	println(try("five", func() { l.PushAll([]int{1, 2, 3, 4, 5}) }), l.Len())
	s := l.PushAll([]int{1, 2, 3, 4})
	println(l.Len(), s.Ref(3).Index(), l.Get(s.Ref(3)), l.Get(small.RefFrom[int](239)))
	println(l.PushAll([]int{}).Len(), len(l.Items(s)))
	println(try("reserved", func() { small.RefFrom[int](240) }))

	var t small.Table[int, string]
	t.Set(s.Ref(3), "last")
	println(t.Get(s.Ref(3)) or { "" }, t.Get(s.Ref(2)) == none)
	l.Push(5)
}
`

func TestLogAtItsEnds(t *testing.T) {
	small := smaller(t, "log.cb", []change{{"uint32", "uint8", 16}, {"1<<32 - 256", "1<<8 - 16", 1}, {"typeName(l.items[0])", "\"int\"", 1}})
	want := "five arena: no more than 4294967040 values fit in a Log\nfalse 236\n240 239 4 4\n0 4\nreserved arena: no value of a Log has an index above 4294967039\nfalse\nlast true\n"
	panicsAtItsEnd(t, small, logAtItsEnds, want, "arena: no more than 4294967040 values fit in a Log")
}

// panicsAtItsEnd builds a program with a package `small` beside it and runs it: it prints out,
// and then ends with a panic that says why.
func panicsAtItsEnd(t *testing.T, small string, text string, out string, why string) {
	t.Helper()
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	dir := t.TempDir()
	for name, text := range map[string]string{
		"cb.mod":         "module example.com/ends\n\ncb 0.1\n",
		"main.cb":        text,
		"small/small.cb": small,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(dir, "ends")
	res, err := run([]string{"build", "-o", program, dir})
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit != 0 {
		t.Fatalf("cb build: status %d\n%s", res.Exit, res.Stderr)
	}
	printed, err := exec.Command(program).Output()
	if string(printed) != out {
		t.Errorf("the program printed\n%s\nwant\n%s", printed, out)
	}
	failed, ok := err.(*exec.ExitError)
	if !ok || !strings.Contains(string(failed.Stderr), why) {
		t.Errorf("the program did not end with the panic `%s`: %v", why, err)
	}
}
