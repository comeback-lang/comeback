package check

import (
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

func checkText(t *testing.T, text string) (syntax.Tree, Info, []diag.Diagnostic) {
	t.Helper()
	file := source.New("test.cb", text)
	toks, lexDiags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	if len(lexDiags)+len(parseDiags) != 0 {
		t.Fatalf("the test program does not parse:\n%s", text)
	}
	info, diags := Check(tree)
	return tree, info, diags
}

func summary(tree syntax.Tree, diags []diag.Diagnostic) string {
	parts := []string{}
	for _, d := range diags {
		line, column := tree.File.Position(d.Primary.Span.Start)
		part := d.Code + "@" + strconv.Itoa(line) + ":" + strconv.Itoa(column)
		for _, fix := range d.Fixes {
			part += " fix=" + fix.Replacement
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

func TestCheck(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"hello", "package main\n\nfunc main() {\n\tprintln(\"Hello, World!\")\n}\n", ""},
		{"empty main", "package main\n\nfunc main() {}\n", ""},
		{"println without arguments", "package main\n\nfunc main() {\n\tprintln()\n}\n", ""},
		{"several arguments", "package main\n\nfunc main() {\n\tprintln(\"a\", `b`, \"c\")\n}\n", ""},
		{"call before declaration", "package main\n\nfunc main() {\n\thello()\n}\n\nfunc hello() {\n\tprintln(\"hi\")\n}\n", ""},
		{"recursion", "package main\n\nfunc main() {\n\tmain()\n}\n", ""},
		{"nested block", "package main\n\nfunc main() {\n\t{\n\t\tprintln(\"hi\")\n\t}\n}\n", ""},
		{"println redefined", "package main\n\nfunc println() {}\n\nfunc main() {\n\tprintln()\n}\n", ""},

		{"not main package", "package hello\n\nfunc main() {}\n", "E0202@1:9 fix=main"},
		{"library without main", "package hello\n\nfunc greet() {}\n", "E0202@1:9 fix=main"},
		{"no main", "package main\n\nfunc start() {}\n", "E0203@1:9"},
		{"only a package clause", "package main\n", "E0203@1:9"},
		{"declared twice", "package main\n\nfunc main() {}\n\nfunc main() {}\n", "E0204@5:6"},
		{"declared three times", "package main\n\nfunc a() {}\nfunc a() {}\nfunc a() {}\nfunc main() {}\n", "E0204@4:6; E0204@5:6"},
		{"init", "package main\n\nfunc init() {}\n\nfunc main() {}\n", ""},
		{"several init functions", "package main\n\nfunc init() {}\n\nfunc main() {}\n\nfunc init() {\n\tprintln(\"x\")\n}\n", ""},
		{"init called", "package main\n\nfunc init() {}\n\nfunc main() {\n\tinit()\n}\n", "E0201@6:2"},
		{"init named", "package main\n\nfunc main() {\n\tinit\n}\n", "E0201@4:2"},
		{"init checked like any body", "package main\n\nfunc init() {\n\tmissing()\n}\n\nfunc main() {}\n", "E0201@4:2"},
		{"init is not suggested", "package main\n\nfunc init() {}\n\nfunc main() {\n\tinot()\n}\n", "E0201@6:2"},
		{"init is not main", "package main\n\nfunc init() {}\n", "E0203@1:9"},

		{"misspelled builtin", "package main\n\nfunc main() {\n\tprintn(\"hi\")\n}\n", "E0201@4:2 fix=println"},
		{"print", "package main\n\nfunc main() {\n\tprint(\"hi\", \"there\")\n\tprint()\n}\n", ""},
		{"print as argument", "package main\n\nfunc main() {\n\tprintln(print(\"a\"))\n}\n", "E0208@4:10"},
		{"print not called", "package main\n\nfunc main() {\n\tprint\n}\n", "E0205@4:2 fix=print()"},
		{"builtin not implemented", "package main\n\nfunc main() {\n\tpanic(\"boom\")\n}\n", "E0199@4:2"},
		{"predeclared constant", "package main\n\nfunc main() {\n\tprintln(true)\n}\n", "E0199@4:10"},
		{"conversion", "package main\n\nfunc main() {\n\tprintln(string(\"a\"))\n}\n", "E0199@4:10"},
		{"builtin redefined", "package main\n\nfunc len() {}\n\nfunc main() {\n\tlen()\n}\n", ""},
		{"nil", "package main\n\nfunc main() {\n\tprintln(nil)\n}\n", "E0201@4:10"},
		{"misspelled print", "package main\n\nfunc main() {\n\tprnt(\"hi\")\n}\n", "E0201@4:2 fix=print"},
		{"between print and println", "package main\n\nfunc main() {\n\tprintn(\"hi\")\n}\n", "E0201@4:2 fix=println"},
		{"misspelled function", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tgreat()\n}\n", "E0201@6:2 fix=greet"},
		{"swapped letters", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tgrete()\n}\n", "E0201@6:2 fix=greet"},
		{"nothing similar", "package main\n\nfunc main() {\n\tfrobnicate()\n}\n", "E0201@4:2"},
		{"closest wins", "package main\n\nfunc prints() {}\n\nfunc main() {\n\tprintsx()\n}\n", "E0201@6:2 fix=prints"},
		{"undefined argument", "package main\n\nfunc main() {\n\tprintln(name)\n}\n", "E0201@4:10"},
		{"undefined in the body of another function", "package main\n\nfunc main() {}\n\nfunc other() {\n\tmissing()\n}\n", "E0201@6:2"},

		{"unused string", "package main\n\nfunc main() {\n\t\"hi\"\n}\n", "E0205@4:2 fix=println(\"hi\")"},
		{"function not called", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tgreet\n}\n", "E0205@6:2 fix=greet()"},
		{"builtin not called", "package main\n\nfunc main() {\n\tprintln\n}\n", "E0205@4:2 fix=println()"},
		{"undefined name alone", "package main\n\nfunc main() {\n\tnothing\n}\n", "E0201@4:2"},

		{"one argument too many", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tgreet(\"hi\")\n}\n", "E0206@6:8 fix=greet()"},
		{"two arguments too many", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tgreet(\"a\", \"b\")\n}\n", "E0206@6:8 fix=greet()"},
		{"string called", "package main\n\nfunc main() {\n\t\"hi\"()\n}\n", "E0207@4:2 fix=println(\"hi\")"},
		{"string called with arguments", "package main\n\nfunc main() {\n\t\"hi\"(\"x\")\n}\n", "E0207@4:2"},

		{"call as argument", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tprintln(greet())\n}\n", "E0208@6:10"},
		{"println as argument", "package main\n\nfunc main() {\n\tprintln(println(\"a\"))\n}\n", "E0208@4:10"},
		{"result called", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tgreet()()\n}\n", "E0208@6:2"},
		{"undefined call as argument", "package main\n\nfunc main() {\n\tprintln(missing())\n}\n", "E0201@4:10"},
		{"function as argument", "package main\n\nfunc greet() {}\n\nfunc main() {\n\tprintln(greet)\n}\n", "E0199@6:10"},

		{"several mistakes", "package main\n\nfunc main() {\n\tprintn(\"a\")\n\t\"b\"\n\tmissing()\n}\n", "E0201@4:2 fix=println; E0205@5:2 fix=println(\"b\"); E0201@6:2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tree, _, diags := checkText(t, c.text)
			if got := summary(tree, diags); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			for _, d := range diags {
				if d.Message == "" || d.Primary.Text == "" {
					t.Errorf("%s has no headline or no label", d.Code)
				}
				if len(d.Notes)+len(d.Help)+len(d.Fixes) == 0 {
					t.Errorf("%s (%s) explains nothing and offers no way forward", d.Code, d.Message)
				}
			}
		})
	}
}

func TestInfo(t *testing.T) {
	tree, info, diags := checkText(t, "package main\n\nfunc main() {\n\thello()\n\tprintln(\"x\")\n}\n\nfunc hello() {}\n")
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %s", summary(tree, diags))
	}
	if len(info.Funcs) != 2 || info.Main != info.Funcs[0] {
		t.Fatalf("funcs %v, main %d", info.Funcs, info.Main)
	}
	targets := []string{}
	for index, target := range info.Calls {
		switch target.Kind {
		case TargetPrintln:
			targets = append(targets, tree.Text(int32(index))+" is the builtin")
		case TargetFunction:
			targets = append(targets, tree.Text(int32(index))+" calls "+tree.Name(tree.Node(target.Decl).A))
		}
	}
	want := "hello() calls hello; println(\"x\") is the builtin"
	if got := strings.Join(targets, "; "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestDistance(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0}, {"a", "", 1}, {"", "abc", 3}, {"println", "println", 0},
		{"printn", "println", 1}, {"prinltn", "println", 1}, {"print", "println", 2},
		{"kitten", "sitting", 3}, {"größe", "grösse", 2}, {"ab", "ba", 1},
	}
	for _, c := range cases {
		if got := distance(c.a, c.b); got != c.want {
			t.Errorf("distance(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := distance(c.b, c.a); got != c.want {
			t.Errorf("distance(%q, %q) = %d, want %d", c.b, c.a, got, c.want)
		}
	}
}
