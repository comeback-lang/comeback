package build

import (
	"strings"
	"testing"
)

// sinkProgram calls one method through an interface that lists it as `sink` and
// through one that lists it without a mode, on a type whose method takes its receiver
// over, on one whose method is lent it, and on a copy type.
const sinkProgram = `package main

type Closer interface {
	sink Close()
}

type Reader interface {
	Close()
}

type File struct {
	name string
	data []byte
}

func (f sink File) Close() { println("file", f.name) }

type Pipe struct {
	name string
	data []byte
}

func (p Pipe) Close() { println("pipe", p.name) }

type Code int

func (c Code) Close() { println("code", int(c)) }

func shut(c sink Closer) { c.Close() }

func read(r Reader) { r.Close() }

func main() {
	shut(File{name: "a"})
	shut(Pipe{name: "b"})
	shut(Code(3))
	read(Pipe{name: "c"})
	read(Code(4))
}
`

// TestAMethodListedAsSinkConsumesTheValue reads the module of a program that calls a
// method through an interface which lists it as `sink` (critique of milestone 6,
// finding 2). The entry of the method in the table always consumes the value: where
// the method of the type takes its receiver over, the entry hands it the bytes and
// frees nothing, and where the method is only lent the value, the entry frees the
// value when the method returns. The call frees the box, and nothing else. The entry
// for an interface that lists the method without `sink` is another function, which
// frees nothing, and a call through it frees no box.
func TestAMethodListedAsSinkConsumesTheValue(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, sinkProgram, on)
		// Where a panic unwinds, the box is freed on its way too.
		ways := 2
		if on.WASI {
			ways = 1
		}
		entry := func(comment string) string {
			at := strings.Index(ir, comment+"\n")
			if at < 0 {
				t.Fatalf("%s: the module has no function below %q", name, comment)
			}
			rest := ir[at:]
			return rest[:strings.Index(rest, "\n}\n")]
		}
		const consuming = ", for a call through an interface value that consumes the value"
		const lending = ", for a call through an interface value"
		for _, tc := range []struct {
			what string
			in   string
			part string
			want int
		}{
			{"a method that takes its receiver over is given the value", entry("; File.Close" + consuming), "call void @main.File.Close(", 1},
			{"and nothing is freed after it", entry("; File.Close" + consuming), "call void @cb.drop.", 0},
			{"a method that is lent the value is called", entry("; Pipe.Close" + consuming), "call void @main.Pipe.Close(", 1},
			{"and the value is freed after it", entry("; Pipe.Close" + consuming), "call void @cb.drop.", 1},
			{"it is lent where it lies, and what is freed is that value", entry("; Pipe.Close" + consuming), "(ptr %self)\n", 2},
			{"a copy type that owns nothing has nothing to free", entry("; Code.Close" + consuming), "call void @cb.drop.", 0},
			{"the entry of a method listed without a mode frees nothing", entry("; Pipe.Close" + lending), "call void @cb.drop.", 0},
			{"a call that consumes frees the box", entry("define internal void @main.shut({ ptr, ptr } %p0)" + attributesOf(ir, "@main.shut") + " {"), "call void @cb.iface.release(ptr %l0)", ways},
			{"a call that is lent the value frees no box", entry("define internal void @main.read({ ptr, ptr } %p0)" + attributesOf(ir, "@main.read") + " {"), "call void @cb.iface.release(", 0},
		} {
			if got := strings.Count(tc.in, tc.part); got != tc.want {
				t.Errorf("%s: %s: %q stands %d times, want %d, in:\n%s", name, tc.what, tc.part, got, tc.want, tc.in)
			}
		}
		// The two entries of one method of one type are two functions.
		if entry("; Pipe.Close"+consuming) == entry("; Pipe.Close"+lending) {
			t.Errorf("%s: the two entries of Pipe.Close are one", name)
		}
	}
}

// attributesOf returns what stands between the parameters and the brace of the
// definition of a function with one parameter, so that a test can name the line.
func attributesOf(ir string, name string) string {
	at := strings.Index(ir, "define internal void "+name+"({ ptr, ptr } %p0)")
	if at < 0 {
		return ""
	}
	rest := ir[at+len("define internal void "+name+"({ ptr, ptr } %p0)"):]
	return rest[:strings.Index(rest, " {\n")]
}
