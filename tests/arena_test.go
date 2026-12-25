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
// has had as many values as there are generations, and an arena that is full. smallArena
// is the package with numbers of 8 bits in the place of those of 32.
func smallArena(t *testing.T) string {
	t.Helper()
	text := arena.Files()[0].Text
	for _, change := range []struct {
		from, to string
		count    int
	}{
		{"uint32", "uint8", 7},
		{"1<<32", "1<<8", 1},
		{"4294967296", "256", 1},
		{"package arena\n", "package small\n", 1},
	} {
		if n := strings.Count(text, change.from); n != change.count {
			t.Fatalf("`%s` stands %d times in the package `arena`, want %d: does the change for this test still fit?", change.from, n, change.count)
		}
		text = strings.ReplaceAll(text, change.from, change.to)
	}
	return text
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
	whole(t)
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	run := runner(os.Getenv("CB_BIN"))
	dir := t.TempDir()
	for name, text := range map[string]string{
		"cb.mod":         "module example.com/ends\n\ncb 0.1\n",
		"main.cb":        arenaAtItsEnds,
		"small/small.cb": smallArena(t),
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
	out, err := exec.Command(program).Output()
	const want = "0 1000 0 true\n256\n255\n"
	if string(out) != want {
		t.Errorf("the program printed\n%s\nwant\n%s", out, want)
	}
	failed, ok := err.(*exec.ExitError)
	if !ok || !strings.Contains(string(failed.Stderr), "arena: no more than 256 values fit") {
		t.Errorf("a full arena took one more value: %v", err)
	}
}
