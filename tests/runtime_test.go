package tests

import (
	"fmt"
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
	whole(t)
	asProgram(t, "error.cb", runtimeMain, runtimeTexts)
}

// asProgram runs one file of the package `runtime` as a part of a program, beside a file
// with a function main, and holds it to what it must print. The directives that only the
// package may use are taken out.
func asProgram(t *testing.T, name string, mainText string, want string) {
	t.Helper()
	if os.Getenv("CB_GOLDEN") == "" {
		t.Skip("golden suite is off; run `just golden`")
	}
	dir := t.TempDir()
	texts := map[string]string{"main.cb": mainText}
	for _, f := range runtime.Files() {
		if f.Name != name {
			continue // the others work only as the part of cb they are
		}
		text := strings.Replace(f.Text, "\npackage runtime\n", "\npackage main\n", 1)
		if text == f.Text {
			t.Fatalf("%s has no package clause to change", f.Name)
		}
		texts[f.Name] = strings.ReplaceAll(text, "//\n//cb:nopanic\n", "")
	}
	for name, text := range texts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, flags := range [][]string{{"run"}, {"run", "-O"}, {"run", "--sanitize=address"}} {
		if len(flags) > 1 && flags[1] != "-O" && os.Getenv("CB_SANITIZE") == "" {
			continue
		}
		res, err := runner(os.Getenv("CB_BIN"))(append(flags, filepath.Join(dir, "main.cb"), filepath.Join(dir, name)))
		if err != nil {
			t.Fatal(err)
		}
		if res.Exit != 0 || res.Stdout != want {
			t.Errorf("%v: status %d\n%s\n%s", flags, res.Exit, res.Stdout, res.Stderr)
		}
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

// tablesMain makes the table of a function in every form that the linkers of the targets
// see: with the list of records as plain addresses, as distances of four and of eight
// bytes, direct and through the address of an address, with its numbers of a fixed size
// and of seven bits a byte, with a start of the pads of its own, and without records. Each
// has the same four calls: one with one record, one that no pad is for, a stretch of code
// that the table says nothing about, and one with two records.
const tablesMain = `package main

import "unsafe"

type record struct{ number int }

// put adds a number of so many bytes to a table, or one of seven bits a byte for 0.
func put(table inout var []byte, n uint64, size int) {
	if size == 0 {
		for n >= 0x80 {
			table = append(table, byte(n)|0x80)
			n >>= 7
		}
		table = append(table, byte(n))
		return
	}
	for i := range size {
		table = append(table, byte(n>>uint(8*i)))
	}
}

// sizeOf is the size of the numbers of an encoding, or 0 for seven bits a byte.
func sizeOf(encoding byte) int {
	if encoding&0x0f == formUnsigned {
		return 0
	}
	return int(sizeEncoded(encoding))
}

func show(table []byte, start uint64, offset uint64) {
	unsafe {
		s := siteAt(unsafe.SliceData(&table), start+offset, start)
		print(offset, ": ")
		if s.pad == 0 {
			print("no pad")
		} else {
			print("pad ", s.pad-start)
		}
		action := s.actions
		for action != unsafe.Null {
			which := readSigned(&action)
			step := action
			next := readSigned(&step)
			if which > 0 {
				at := recordOf(s, which)
				print(", record ", at.number)
			}
			if next == 0 {
				break
			}
			action = unsafe.Add(action, int(next))
		}
		println()
	}
}

// try makes a table and shows what is read of it. The table has room for all of it from
// the start, so that the addresses in it stay right.
func try(types byte, calls byte, ownPads bool) {
	const start = 0x10000
	table := make([]byte, 0, 512)
	base := unsafe.SliceData(&table)
	// The records and their addresses lie in the room behind the table, as near to it as
	// they are in a program.
	records := unsafe.Ptr[record](unsafe.Pointer(unsafe.Add(base, 448)))
	addresses := unsafe.Ptr[uint64](unsafe.Pointer(unsafe.Add(base, 480)))
	for i := range 2 {
		unsafe {
			*unsafe.Add(records, i) = record{number: 71 + i}
			*unsafe.Add(addresses, i) = uint64(uintptr(unsafe.Pointer(unsafe.Add(records, i))))
		}
	}

	if ownPads {
		table = append(table, formUint64)
		put(&table, start+0x1000, 8)
	} else {
		table = append(table, encodingNone)
	}
	// Where a call starts, its length, its pad and its action.
	sites := []byte{}
	for i, n := range []uint64{10, 5, 100, 1, 20, 4, 0, 0, 30, 200, 300, 5} {
		switch {
		case i%4 < 3:
			put(&sites, n, sizeOf(calls))
		case types == encodingNone:
			put(&sites, 0, 0)
		default:
			put(&sites, n, 0)
		}
	}
	// The actions: at 1 the record 1 and no more, at 3 none at all, at 5 the record
	// 2, and 5 bytes back from its second number the action at 1.
	actions := []byte{1, 0, 0, 0, 2, 0x7b}

	table = append(table, types)
	size := int(sizeEncoded(types))
	if types != encodingNone {
		// How far it is to the end of the list, which stands after the actions.
		put(&table, uint64(2+len(sites)+len(actions)+2*size), 0)
	}
	table = append(table, calls)
	put(&table, uint64(len(sites)), 0)
	for _, b := range sites {
		table = append(table, b)
	}
	for _, b := range actions {
		table = append(table, b)
	}
	if types != encodingNone {
		for _, i := range []int{1, 0} { // the list is written backwards
			n := uint64(uintptr(unsafe.Pointer(unsafe.Add(records, i))))
			if types&indirect != 0 {
				n = uint64(uintptr(unsafe.Pointer(unsafe.Add(addresses, i))))
			}
			if types&0x70 == fromHere {
				n -= uint64(uintptr(unsafe.Pointer(unsafe.Add(base, len(table)))))
			}
			put(&table, n, size)
		}
	}
	println("records", types, "calls", calls, "pads of their own", ownPads)
	for _, at := range []uint64{9, 10, 14, 15, 22, 30, 229, 230} {
		show(table, start, at)
	}
}

func main() {
	println(siteAt(unsafe.Null, 1, 1).pad)
	for _, types := range []byte{formAddress, fromHere | formInt64, indirect | fromHere | formInt32, indirect | fromHere | formInt64, encodingNone} {
		for _, calls := range []byte{formUnsigned, formUint32, formInt32, formUint64} {
			try(types, calls, false)
			try(types, calls, true)
		}
	}
}
`

// TestRuntimeReadsTables holds the reader of the exception tables to tables of every form.
func TestRuntimeReadsTables(t *testing.T) {
	whole(t)
	want := "0\n"
	for _, types := range []int{0x00, 0x1c, 0x9b, 0x9c, 0xff} {
		for _, calls := range []int{0x01, 0x03, 0x0b, 0x04} {
			for _, ownPads := range []bool{false, true} {
				near, far, one, both := 100, 300, ", record 71", ", record 72, record 71"
				if ownPads {
					near, far = near+0x1000, far+0x1000
				}
				if types == 0xff {
					one, both = "", ""
				}
				want += fmt.Sprintf("records %d calls %d pads of their own %v\n", types, calls, ownPads)
				want += "9: no pad\n" + fmt.Sprintf("10: pad %d%s\n14: pad %d%s\n", near, one, near, one) + "15: no pad\n22: no pad\n"
				want += fmt.Sprintf("30: pad %d%s\n229: pad %d%s\n", far, both, far, both) + "230: no pad\n"
			}
		}
	}
	asProgram(t, "tables.cb", tablesMain, want)
}
