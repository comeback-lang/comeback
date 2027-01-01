package emit_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/emit"
)

// told returns what the debug information of a program says of the variables of a function, one line each: the name, the
// type, whether it is found through an address, and where the blocks begin that it is declared in, from the inside out.
func told(t *testing.T, ir string, function string) []string {
	t.Helper()
	nodes := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^(![0-9]+) = (.*)$`).FindAllStringSubmatch(ir, -1) {
		nodes[m[1]] = m[2]
	}
	fields := regexp.MustCompile(`[( ](\w+): ("[^"]*"|[^,)]+)`)
	field := func(node string, name string) string {
		for _, m := range fields.FindAllStringSubmatch(nodes[node], -1) {
			if m[1] == name {
				return strings.Trim(m[2], `"`)
			}
		}
		return ""
	}
	around := map[string]string{} // the blocks that one of them stands in, and itself
	var within func(scope string) string
	within = func(scope string) string {
		if !strings.Contains(nodes[scope], "DILexicalBlock") {
			return ""
		}
		if _, known := around[scope]; !known {
			around[scope] = " in " + field(scope, "line") + ":" + field(scope, "column") + within(field(scope, "scope"))
		}
		return around[scope]
	}
	body := regexp.MustCompile(`(?ms)^define [^\n]*@` + regexp.QuoteMeta(function) + `\(.*?^\}$`).FindString(ir)
	if body == "" {
		t.Fatalf("there is no function %s", function)
	}
	out := []string{}
	for _, m := range regexp.MustCompile(`#dbg_declare\(ptr %[^ ]+, (![0-9]+), !DIExpression\((.*?)\)`).FindAllStringSubmatch(body, -1) {
		kind := field(m[1], "type")
		text := field(m[1], "name") + " " + field(kind, "name")
		if strings.Contains(nodes[kind], "DW_TAG_reference_type") {
			text = field(m[1], "name") + " a reference to " + field(field(kind, "baseType"), "name")
		}
		if m[2] != "" {
			text += " " + m[2]
		}
		out = append(out, text+within(field(m[1], "scope")))
	}
	return out
}

// TestVariablesAreTold: a debugger knows a variable from behind the statement that declares it to the end of the block.
func TestVariablesAreTold(t *testing.T) {
	const text = `package main

type Page struct {
	lines []string
}

func first(page Page, more inout Page, n int) int {
	a := n
	if a > 1 {
		b, c := a, len(more.lines)
		a := b + c
		return a
	}
	for i, line := range &page.lines {
		println(i, line)
	}
	more.lines = clone(page.lines)
	return a
}

func main() {
	page := Page{lines: []string{"one"}}
	more := Page{lines: []string{}}
	println(first(page, &more, 1))
}
`
	for _, c := range []struct {
		opts emit.Options
		want []string
	}{
		{emit.Options{Lines: true, Whole: true}, []string{
			"page Page", "more Page", "n int",
			"a int in 8:8",
			"b int in 10:29 in 8:8", "c int in 10:29 in 8:8",
			"a int in 11:13 in 10:29 in 8:8",
			"i int in 14:2 in 8:8", "line &string DW_OP_deref in 14:2 in 8:8",
		}},
		// LLVM would lose most of what an address leads to where it optimizes the program.
		{emit.Options{Lines: true}, []string{
			"page Page", "more Page", "n int",
			"a int in 8:8",
			"b int in 10:29 in 8:8", "c int in 10:29 in 8:8",
			"a int in 11:13 in 10:29 in 8:8",
			"i int in 14:2 in 8:8", "line a reference to string in 14:2 in 8:8",
		}},
	} {
		got := told(t, emitText(t, "main.cb", text, c.opts), "main.first")
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("with %+v the variables are\n%s\nand not\n%s", c.opts, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// TestManyVariablesInABlock: the blocks behind declarations stand one inside of the other, and what goes through them
// does so by calling itself, so their number has an end. The variables behind the last one belong to the whole body.
func TestManyVariablesInABlock(t *testing.T) {
	var b strings.Builder
	b.WriteString("package main\n\nfunc main() {\n\tv0 := 1\n")
	for i := 1; i <= 1500; i++ {
		fmt.Fprintf(&b, "\tv%d := v%d + 1\n", i, i-1)
	}
	b.WriteString("\tprintln(v1500)\n}\n")
	ir := emitText(t, "main.cb", b.String(), emit.Options{Lines: true, Whole: true})
	if got := strings.Count(ir, "!DILexicalBlock("); got != 1001 {
		t.Errorf("there are %d blocks", got)
	}
	// The frame is a large one, so the function is two: one that asks for the room, and this one.
	if got := len(told(t, ir, "cb.frame.1")); got != 1501 {
		t.Errorf("there are %d variables", got)
	}
}

// TestLargeFunctionIsTold: a function with a large frame is two. The one with the body has the name of the program, and
// the one that asks for the room has the same line, since a debugger steps into no function without one, and a name that
// the plug in of `cb debug` knows it by.
func TestLargeFunctionIsTold(t *testing.T) {
	const text = `package main

type Box struct{ n int }

func (b Box) fill() int {
	var big [6000]int
	big[1] = b.n
	return big[1]
}

func main() {
	println(Box{2}.fill())
}
`
	ir := emitText(t, "main.cb", text, emit.Options{Lines: true, Whole: true})
	for _, c := range []struct{ function, name string }{{"main.Box.fill", "main.Box.fill$room"}, {"cb.frame.1", "main.Box.fill"}} {
		define := regexp.MustCompile(`(?m)^define [^\n]*@` + regexp.QuoteMeta(c.function) + `\([^\n]* !dbg (![0-9]+) \{$`).FindStringSubmatch(ir)
		if define == nil {
			t.Fatalf("%s has no subprogram", c.function)
		}
		node := regexp.MustCompile(`(?m)^` + define[1] + ` = distinct !DISubprogram\(.*$`).FindString(ir)
		if !strings.Contains(node, `(name: "`+c.name+`"`) || !strings.Contains(node, ", line: 5,") {
			t.Errorf("%s is told as %s", c.function, node)
		}
	}
}

// TestBranchesAreTold: what an `if` takes out of an optional or a result is there in its first block alone, and the error in
// the second one. Outside of its block a name stands for what it did before.
func TestBranchesAreTold(t *testing.T) {
	const text = `package main

type Odd struct{ n int }

func (o Odd) Error() string { return "odd" }

func half(n int) int ! error {
	if n%2 == 1 {
		return Odd{n}
	}
	return n / 2
}

func f(n int) int {
	err, a := "none", 1.5
	if a := half(n) {
		return a + len(err)
	} else {
		if a > 1 {
			return len(err.Error())
		}
	}
	var left int? = n
	for v := left {
		left = none
		println(v)
	}
	b := half(n) or e {
		println(e.Error())
		0
	}
	return len(err) + b
}

func main() { println(f(3)) }
`
	want := []string{
		"n int",
		"err string in 15:23", "a float64 in 15:23",
		"a int in 16:18 in 15:23",
		"err error in 18:9 in 15:23",
		"left int? in 23:19 in 15:23",
		"v int in 24:16 in 23:19 in 15:23",
		"e error in 28:20 in 23:19 in 15:23",
		"b int in 31:3 in 23:19 in 15:23",
	}
	if got := told(t, emitText(t, "main.cb", text, emit.Options{Lines: true, Whole: true}), "main.f"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the variables are\n%s\nand not\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestPlacesFarRight: LLVM refuses a module that names a column past 65535, which a long literal reaches. What stands there
// has its line alone.
func TestPlacesFarRight(t *testing.T) {
	long := `"` + strings.Repeat("a", 70000) + `"`
	params := "a int"
	for i := range 9000 {
		params += fmt.Sprintf(", p%d int", i)
	}
	for _, c := range []struct{ name, text string }{
		{"what follows a long literal", "package main\n\nfunc main() {\n\ttext := " + long + "\n\tprintln(len(text))\n}\n"},
		{"a statement behind one", "package main\n\nfunc main() { println(len(" + long + ")); n := 1; println(n) }\n"},
		{"a parameter", "package main\n\nfunc f(" + params + ") int {\n\treturn a\n}\n\nfunc main() {}\n"},
		{"a large function", "package main\n\ntype T struct{}; const x = " + long + "; func (t T) f() int {\n\tvar big [6000]int\n\tbig[1] = 2\n\treturn big[1]\n}\n\nfunc main() { println(T{}.f()) }\n"},
	} {
		ir := emitText(t, "main.cb", c.text, emit.Options{Lines: true, Whole: true})
		for _, m := range regexp.MustCompile(`column: ([0-9]+)`).FindAllStringSubmatch(ir, -1) {
			if n, _ := strconv.Atoi(m[1]); n > 65535 {
				t.Errorf("%s: a place has the column %d", c.name, n)
				break
			}
		}
		if !strings.Contains(ir, "column: 0") {
			t.Errorf("%s: nothing stands so far to the right", c.name)
		}
	}
}

// TestManyVariablesWithO: LLVM follows each variable through each block of a function that it optimizes. So in a function
// with very many of both only some are described, the parameters among them, and the blocks of the others are left out.
func TestManyVariablesWithO(t *testing.T) {
	var b strings.Builder
	b.WriteString("package main\n\nfunc f(n int, xs []int) int {\n\tt := n\n")
	for i := range 1200 {
		fmt.Fprintf(&b, "\tx%d := xs[t&7] + %d\n\tif x%d > 9 {\n\t\tt += x%d\n\t}\n", i, i, i, i)
	}
	b.WriteString("\treturn t\n}\n\nfunc main() { println(f(1, []int{1, 2, 3, 4, 5, 6, 7, 8})) }\n")
	whole := len(told(t, emitText(t, "main.cb", b.String(), emit.Options{Lines: true, Whole: true}), "cb.frame.1"))
	some := told(t, emitText(t, "main.cb", b.String(), emit.Options{Lines: true}), "cb.frame.1")
	if whole != 1203 || len(some) < 50 || len(some) > 600 || some[0] != "n int" || some[1] != "xs []int" {
		t.Errorf("%d variables are described, and with -O %d, the first ones %v", whole, len(some), some[:2])
	}
}

// TestBodyBegins: the step from the slots of a function to its body has the place of the first statement. Without it a
// debugger on arm64 takes that step for the end of what a function begins with, and stops a step into it there.
func TestBodyBegins(t *testing.T) {
	ir := emitText(t, "main.cb", "package main\n\nfunc main() {\n\tprintln(1)\n}\n", emit.Options{Lines: true, Whole: true})
	m := regexp.MustCompile(`(?ms)^define [^\n]*@main\.main\(.*?^  br label %b0, !dbg (![0-9]+)$`).FindStringSubmatch(ir)
	if m == nil || !strings.Contains(ir, "\n"+m[1]+" = !DILocation(line: 4, column: 2, ") {
		t.Errorf("the step into the body has another place, or none: %v", m)
	}
}
