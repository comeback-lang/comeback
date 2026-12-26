package emit

import (
	"sort"
	"strings"
	"testing"
)

func TestSizeOfATypeOfIR(t *testing.T) {
	for _, test := range []struct {
		text string
		size int64
		rest string
	}{
		{"i64, align 8", 8, ", align 8"},
		{"i8", 8, ""},
		{"ptr", 8, ""},
		{"{ ptr, i64, ptr }", 24, ""},
		{"<{ i8, i32 }>, align 1", 16, ", align 1"},
		{"[3 x i64]", 24, ""},
		{"[100 x i8]", 104, ""},
		{"[5 x i32], align 4", 24, ", align 4"},
		{"[0 x i64]", 0, ""},
		{"{}", 0, ""},
		{"[4 x { i64, [2 x i16] }]", 64, ""},
		{"{ [2 x { ptr, i64 }], i1 }", 40, ""},
		{"[9223372036854775807 x i64]", 1 << 62, ""},
	} {
		if size, rest := irSize(test.text); size != test.size || rest != test.rest {
			t.Errorf("%q takes %d bytes before %q, want %d before %q", test.text, size, rest, test.size, test.rest)
		}
	}
}

// TestNamesOfTheProgram: no function of a program has the name of one of cb, whatever the path
// of its module is.
func TestNamesOfTheProgram(t *testing.T) {
	for name, want := range map[string]string{
		"main.f":                  "@main.f",
		"cb.slice.make":           "@\"/cb.slice.make\"",
		"cb.stack.io/app.Down":    "@\"/cb.stack.io/app.Down\"",
		"example.com/cb.stack.Go": "@\"example.com/cb.stack.Go\"",
	} {
		if got := global(name); got != want {
			t.Errorf("%s is %s in the module, want %s", name, got, want)
		}
	}
	for text, want := range map[string]string{"main.f": "main.f", "main.gr\\C3\\B6\\C3\\9Fe": "main.größe", "a\\5Cb\\": "a\\b\\"} {
		if got := unescaped(text); got != want {
			t.Errorf("%s is read as %s, want %s", text, got, want)
		}
	}
}

func TestNameOfACalledFunction(t *testing.T) {
	for _, test := range []struct {
		line, name string
		known      bool
	}{
		{"  call void @main.f(i64 %t1)", "main.f", true},
		{"  %t2 = call { ptr, i64, ptr } @\"main.pair[int,string]\"(ptr @.str.0, i64 2)", "main.pair[int,string]", true},
		{"  invoke void @main.g(ptr %l0) to label %go2 unwind label %pad3", "main.g", true},
		{"  call void %t4(ptr %t5)", "", false},
		{"  invoke void %t4(ptr @.str.0) to label %go2 unwind label %pad3", "", false},
		{"  call void asm sideeffect \"\", \"\"()", "", true},
		{"  %t1 = call i32 (ptr, i64, ptr, ...) @snprintf(ptr %p, i64 9, ptr @.f)", "snprintf", true},
	} {
		if name, known := calledName(test.line); name != test.name || known != test.known {
			t.Errorf("%q calls %q (%v), want %q (%v)", test.line, name, known, test.name, test.known)
		}
	}
}

// TestCallsThroughAPointer: a call through a pointer is unknown, but where the line before it
// names all that it can be to.
func TestCallsThroughAPointer(t *testing.T) {
	const open, end = "define internal void @main.f() {\nentry:\n", "}\n"
	const through, direct = "  call void %t4(ptr %t5)\n", "  call void @main.g()\n"
	for _, test := range []struct {
		body    string
		calls   string
		unknown bool
	}{
		{through, "", true},
		{callsOneOf + "@main.f.defer1$run, @\"main.pair[int, string]$run\"\n" + through, "main.f.defer1$run main.pair[int, string]$run", false},
		{callsOneOf + "@main.f.defer1$run\n  invoke void %t4(ptr %t5) to label %ok1 unwind label %pad2\n", "main.f.defer1$run", false},
		{callsOneOf + "@main.f.defer1$run\n" + direct + through, "main.g", true},
		{callsOneOf + "@main.f.defer1$run\n" + through + through, "main.f.defer1$run", true},
		{callsOneOf + "\n" + through, "", true},
	} {
		got := readFrames(open+test.body+end, nil)
		if len(got) != 1 || strings.Join(got[0].calls, " ") != test.calls || got[0].unknown != test.unknown {
			t.Errorf("%q is read as %+v, want calls of %q and unknown: %v", test.body, got, test.calls, test.unknown)
		}
	}
}

// TestWhoAsks: a function asks when it is on a cycle of calls, when it calls what is not
// known, when it calls one that asks, and when it and all it calls take too much together. One
// that only passes a call on leaves it to what it calls, in brackets here.
func TestWhoAsks(t *testing.T) {
	f := func(name string, size int64, calls ...string) framed {
		return framed{name: name, size: size, calls: calls}
	}
	pointer := f("pointer", 100)
	pointer.unknown = true
	thunk := f("thunk", 100, "loop")
	thunk.passes = true
	full := f("full", smallPass+1, "loop")
	full.passes = true
	part := f("part", 100, "loop")
	part.inlined = true
	pass := func(name string, calls ...string) framed {
		p := f(name, 100, calls...)
		p.passes = true
		return p
	}
	row := []framed{f("loop", 100, "loop"), pass("p1", "loop"), pass("p2", "p1"), pass("p3", "p2"), pass("p4", "p3"), pass("p5", "p4"), pass("p6", "p5"), pass("p7", "p6"), pass("p8", "p7"), pass("p9", "p8", "p1")}
	for _, test := range []struct {
		name      string
		functions []framed
		want      string
	}{
		{"alone", []framed{f("a", 100)}, ""},
		{"a chain that is small", []framed{f("a", 1000, "b"), f("b", 1000, "c"), f("c", 1000)}, ""},
		{"a chain that is not", []framed{f("a", 2000, "b"), f("b", 2000, "c"), f("c", 1000)}, "a"},
		{"the largest way counts and not the sum of all", []framed{f("a", 1000, "b", "c", "d"), f("b", 2000), f("c", 2000), f("d", 2000)}, ""},
		{"one large frame", []framed{f("a", smallFrames+1), f("b", 100)}, "a"},
		{"a frame of the size that is let through", []framed{f("a", smallFrames)}, ""},
		{"itself", []framed{f("a", 100, "a")}, "a"},
		{"a cycle of three, and who calls it", []framed{f("a", 100, "b"), f("b", 100, "c"), f("c", 100, "d", "e"), f("d", 100, "b"), f("e", 100)}, "a b c d"},
		{"a cycle that is found from its middle", []framed{f("e", 100), f("d", 100, "b"), f("c", 100, "e", "d"), f("b", 100, "c"), f("a", 100, "e")}, "b c d"},
		{"two cycles that share a function", []framed{f("a", 100, "b", "c"), f("b", 100, "a"), f("c", 100, "a"), f("d", 100)}, "a b c"},
		{"two cycles in a row", []framed{f("a", 100, "b"), f("b", 100, "a", "c"), f("c", 100, "d"), f("d", 100, "c")}, "a b c d"},
		{"two ways to what is known to be small", []framed{f("a", 100, "c"), f("b", 100, "c", "a"), f("c", 100)}, ""},
		{"through a pointer", []framed{f("a", 100, "pointer"), pointer, f("b", 100)}, "a pointer"},
		{"one that is not known", []framed{f("a", 100, "puts"), f("b", 100, "malloc")}, "a"},
		{"one that passes a call on, and one that is a part of its caller", []framed{f("loop", 100, "loop"), thunk, part, f("a", 100, "part")}, "(thunk) a loop"},
		{"one that passes a call on with a large value", []framed{f("loop", 100, "loop"), full}, "full loop"},
		{"one that passes a large value on to one that takes little", []framed{f("loop", 100), full}, ""},
		{"those that pass a call on to each other, as many as may follow", row[:8], "(p1) (p2) (p3) (p4) (p5) (p6) (p7) loop"},
		{"more of them", row, "(p1) (p2) (p3) (p4) (p5) (p6) (p7) loop p8 p9"},
		{"a cycle of them, and one that leads to it", []framed{pass("a", "b"), pass("b", "a"), pass("c", "a")}, "a b c"},
		{"the routines of the stack", []framed{f("cb.stack.over", 100, "loop"), f("loop", 100, "loop")}, "loop"},
	} {
		got := []string{}
		asks, leaves := deep(test.functions, func(name string) bool { return name == "malloc" })
		for name := range asks {
			got = append(got, name)
		}
		for name := range leaves {
			got = append(got, "("+name+")")
		}
		sort.Strings(got)
		if strings.Join(got, " ") != test.want {
			t.Errorf("%s: %q ask, want %q", test.name, strings.Join(got, " "), test.want)
		}
	}
}
