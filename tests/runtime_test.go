package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/runtime"
)

// runtimeMain prints the text of every value of the package `runtime`, from inside the
// package, where its types have names.
const runtimeMain = `package main

func say(e Error) { println(e.Error()) }

func main() {
	say(boundsError{check: checkIndex, x: 5, y: 3})
	say(boundsError{check: checkIndex, x: -1, y: 0})
	say(boundsError{check: checkIndex, x: -9223372036854775807 - 1, y: 9223372036854775807})
	say(boundsError{check: checkIndex, x: -1, above: true, y: 3})
	say(boundsError{check: checkHigh, x: 10, y: 4})
	say(boundsError{check: checkLow, x: 3, y: 1})
	say(divideError{})
	say(shiftError{})
	say(makeError{check: checkMake, length: -7})
	say(makeError{check: checkMakeRoom, length: 4, capacity: 2})
	say(compareError{name: "[]int"})
	say(compareError{name: "[]int", key: true})
}
`

const runtimeTexts = `runtime error: index out of range [5] with length 3
runtime error: index out of range [-1] with length 0
runtime error: index out of range [-9223372036854775808] with length 9223372036854775807
runtime error: index out of range [18446744073709551615] with length 3
runtime error: slice bounds out of range [:10] with length 4
runtime error: slice bounds out of range [3:1]
runtime error: integer divide by zero
runtime error: negative shift amount
runtime error: make: length -7 out of range
runtime error: make: capacity 2 is less than the length 4
runtime error: comparing two values of the type []int, which cannot be compared
runtime error: a value of the type []int, which cannot be compared, is used as the key of a map
`

// TestRuntimeTexts runs the source of the package `runtime` as a program of its own, with
// a function main that prints the text of each value a run time panic has.
func TestRuntimeTexts(t *testing.T) {
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	dir := t.TempDir()
	texts := map[string]string{"main.cb": runtimeMain}
	for _, f := range runtime.Files() {
		if f.Name != "error.cb" {
			continue // the others work only as the part of cb they are
		}
		text := strings.Replace(f.Text, "\npackage runtime\n", "\npackage main\n", 1)
		if text == f.Text {
			t.Fatalf("%s has no package clause to change", f.Name)
		}
		texts[f.Name] = text
	}
	flags := []string{"run", "-O"}
	for name, text := range texts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	flags = append(flags, filepath.Join(dir, "main.cb"), filepath.Join(dir, "error.cb"))
	res, err := runner(os.Getenv("CB_BIN"))(flags)
	if err != nil {
		t.Fatal(err)
	}
	if res.Exit != 0 || res.Stdout != runtimeTexts {
		t.Errorf("status %d\n%s\n%s", res.Exit, res.Stdout, res.Stderr)
	}
}

// TestRuntimeFilesAreListed holds the list of the source files of the package to the
// folder they lie in: a file that is not listed would be in no program, and nothing would
// say so.
func TestRuntimeFilesAreListed(t *testing.T) {
	paths, err := filepath.Glob("../runtime/*.cb")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no source of the package `runtime`: %v", err)
	}
	listed := []string{}
	for _, f := range runtime.Files() {
		listed = append(listed, f.Name)
		text, err := os.ReadFile(filepath.Join("../runtime", f.Name))
		if err != nil || string(text) != f.Text {
			t.Errorf("%s: the text that cb carries is not that of the file (%v)", f.Name, err)
		}
	}
	found := []string{}
	for _, path := range paths {
		found = append(found, filepath.Base(path))
	}
	if strings.Join(listed, " ") != strings.Join(found, " ") {
		t.Errorf("cb carries %v, and the folder holds %v", listed, found)
	}
}
