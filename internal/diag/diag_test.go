package diag

import (
	gosha256 "crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/source"
)

const program = "package main\n\nfunc main() {\n\tusers := load()\n\tarchive(users)\n\n\tfmt.Println(len(users))\n}\n"

func spanOf(t *testing.T, text, part string, nth int) source.Span {
	t.Helper()
	at := -1
	for i := 0; i <= nth; i++ {
		next := strings.Index(text[at+1:], part)
		if next < 0 {
			t.Fatalf("%q does not occur %d times", part, nth+1)
		}
		at += 1 + next
	}
	return source.Span{Start: at, End: at + len(part)}
}

func TestRenderLayout(t *testing.T) {
	file := source.New("main.cb", program)
	d := Diagnostic{
		Code:    "E0501",
		Message: "use of moved value `users`",
		Primary: Label{Span: spanOf(t, program, "users", 2), Text: "used here, after the move"},
		Related: []Label{{Span: spanOf(t, program, "users", 1), Text: "`users` is moved into `archive` here"}},
		Notes:   []string{"`archive` takes its parameter by `sink`, which transfers ownership"},
		Help:    []string{"if `archive` should not consume the value, pass a copy: `archive(clone(users))`"},
	}
	want := "error[E0501]: use of moved value `users`\n" +
		"  at main.cb:7:18\n" +
		"  |\n" +
		"5 |     archive(users)\n" +
		"  |             ~~~~~ `users` is moved into `archive` here\n" +
		"6 |\n" +
		"7 |     fmt.Println(len(users))\n" +
		"  |                     ^^^^^ used here, after the move\n" +
		"  |\n" +
		"note: `archive` takes its parameter by `sink`, which transfers ownership\n" +
		"help: if `archive` should not consume the value, pass a copy: `archive(clone(users))`\n"
	if got := Render(file, d); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderEdges(t *testing.T) {
	text := "a\n" + strings.Repeat("\n", 10) + "héllo wörld\n"
	file := source.New("x.cb", text)
	end := len(text)
	d := Diagnostic{
		Code:    "E0001",
		Message: "m",
		Primary: Label{Span: source.Span{Start: strings.Index(text, "wörld"), End: end + 5}},
		Related: []Label{{Span: source.Span{Start: 0, End: 0}, Text: "start"}},
		Fixes:   []Fix{{Span: source.Span{Start: 0, End: 1}, Replacement: "b", Text: "write"}},
	}
	want := "error[E0001]: m\n" +
		"  at x.cb:12:7\n" +
		"   |\n" +
		" 1 | a\n" +
		"   | ~ start\n" +
		"  ...\n" +
		"12 | héllo wörld\n" +
		"   |       ^^^^^\n" +
		"   |\n" +
		"help: write\n" +
		"   |\n" +
		" 1 | b\n" +
		"   | ~\n"
	if got := Render(file, d); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderUnlocated(t *testing.T) {
	d := Diagnostic{Code: "E0301", Message: "clang was not found", Unlocated: true, Help: []string{"install LLVM"}}
	want := "error[E0301]: clang was not found\nhelp: install LLVM\n"
	if got := Render(source.File{}, d); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestJSONIsValidAndComplete(t *testing.T) {
	file := source.New("dir/a \"b\".cb", program)
	d := Diagnostic{
		Code:    "E0201",
		Message: "undefined: `x`\twith a tab and a \x01 control",
		Primary: Label{Span: spanOf(t, program, "users", 2), Text: "here"},
		Related: []Label{{Span: spanOf(t, program, "users", 0), Text: "there"}},
		Notes:   []string{"a note", "another"},
		Help:    []string{"some help"},
		Fixes:   []Fix{{Span: spanOf(t, program, "load", 0), Replacement: "loadAll", Text: "use"}},
	}
	var got struct {
		Severity, Code, Message, File string
		Primary                       struct {
			Start, End struct{ Line, Column, Offset int }
			Label      string
		}
		Related []struct{ Label string }
		Notes   []string
		Help    []string
		Fixes   []struct {
			Start       struct{ Offset int }
			Label       string
			Replacement string
		}
	}
	line := JSON(file, d)
	if strings.Contains(line, "\n") {
		t.Fatalf("JSON output spans lines: %q", line)
	}
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, line)
	}
	if got.Severity != "error" || got.Code != d.Code || got.Message != d.Message || got.File != file.Path {
		t.Errorf("header fields wrong: %+v", got)
	}
	if got.Primary.Start.Line != 7 || got.Primary.Start.Column != 18 || got.Primary.End.Offset != d.Primary.Span.End || got.Primary.Label != "here" {
		t.Errorf("primary wrong: %+v", got.Primary)
	}
	if len(got.Related) != 1 || len(got.Notes) != 2 || len(got.Help) != 1 || len(got.Fixes) != 1 || got.Fixes[0].Replacement != "loadAll" || got.Fixes[0].Label != "use" {
		t.Errorf("lists wrong: %+v", got)
	}
}

func TestSort(t *testing.T) {
	at := func(n int) Diagnostic { return Diagnostic{Code: "E", Primary: Label{Span: source.Span{Start: n}}} }
	diags := []Diagnostic{at(9), at(2), {Code: "U", Unlocated: true}, at(2), at(5)}
	diags[3].Message = "second at 2"
	Sort(diags)
	var order []string
	for _, d := range diags {
		order = append(order, d.Code+d.Message)
	}
	if got := strings.Join(order, ","); got != "U,E,Esecond at 2,E,E" || diags[4].Primary.Span.Start != 9 {
		t.Errorf("order %q, last start %d", got, diags[4].Primary.Span.Start)
	}
}

func TestCatalog(t *testing.T) {
	seen := map[string]bool{}
	previous := ""
	for _, e := range Catalog() {
		if seen[e.Code] {
			t.Errorf("%s appears twice", e.Code)
		}
		seen[e.Code] = true
		if e.Code <= previous {
			t.Errorf("%s is out of order", e.Code)
		}
		previous = e.Code
		if e.Title == "" || len(strings.TrimSpace(e.Text)) < 40 {
			t.Errorf("%s has no real explanation", e.Code)
		}
		// The list of all codes puts a title behind the code, at column 12.
		if len(e.Title) > 92-len("    E0000  ") {
			t.Errorf("%s: the title is too long, with %d characters: %q", e.Code, len(e.Title), e.Title)
		}
		for _, line := range strings.Split(e.Text, "\n") {
			if len(line) > 92 {
				t.Errorf("%s: line too long: %q", e.Code, line)
			}
		}
		if got, ok := Explain(e.Code); !ok || got.Title != e.Title {
			t.Errorf("Explain(%s) does not find the entry", e.Code)
		}
	}
	if _, ok := Explain("E9999"); ok {
		t.Errorf("Explain found a code that does not exist")
	}
}

// TestRenderColorOnlyAddsColor removes the escape sequences from the colored form and
// expects the plain form, so the two can never drift apart.
func TestRenderColorOnlyAddsColor(t *testing.T) {
	file := source.New("a.cb", "package main\n\nfunc main() {\n\tprinln(\"hi\")\n}\n")
	d := Diagnostic{
		Code:    Undefined,
		Message: "undefined name `prinln`",
		Primary: Label{Span: source.Span{Start: 29, End: 35}, Text: "nothing with this name is declared"},
		Related: []Label{{Span: source.Span{Start: 19, End: 23}, Text: "in this function"}},
		Notes:   []string{"a note"},
		Help:    []string{"some help"},
		Fixes:   []Fix{{Span: source.Span{Start: 29, End: 35}, Replacement: "println", Text: "a similar name exists"}},
	}
	colored := RenderColor(file, d)
	if !strings.Contains(colored, "\x1b[1;31merror[E0201]\x1b[0m") {
		t.Errorf("the colored form does not color the code:\n%q", colored)
	}
	plain := colored
	for _, style := range []string{styleError, styleBold, styleFrame, styleOther, styleAdded, styleGone, styleSwap, styleReset} {
		plain = strings.ReplaceAll(plain, style, "")
	}
	if want := Render(file, d); plain != want {
		t.Errorf("without its colors the colored form is\n%s\nwant\n%s", plain, want)
	}
}

// TestMarksAlignAfterWideCharacters checks that the marks sit under the right text when
// the line holds characters that are not one column wide.
func TestMarksAlignAfterWideCharacters(t *testing.T) {
	text := "\tf(\"日本\", \"é\", x)\n"
	file := source.New("w.cb", text)
	at := strings.Index(text, "x")
	got := Render(file, Diagnostic{Code: Undefined, Message: "m", Primary: Label{Span: source.Span{Start: at, End: at + 1}, Text: "here"}})
	// A tab is 4 columns, each of the two ideographs 2, and the combining accent none.
	want := "error[E0201]: m\n  at w.cb:1:16\n  |\n1 |     f(\"日本\", \"é\", x)\n  |" + strings.Repeat(" ", 1+4+2+1+4+1+2+1+1+1+2) + "^ here\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestDirectionOfTextIsShown: a character that would turn a line around on the screen is not
// shown as it is, in no part of a message, and the marks stand where they should. The JSON form
// writes it as an escape sequence.
func TestDirectionOfTextIsShown(t *testing.T) {
	file := source.New("t.cb", "x := \"a\u202Eb\u2069c\" + y\n")
	at := strings.Index(file.Text, "y")
	got := Render(file, Diagnostic{Code: "E0001", Message: "m", Primary: Label{Span: source.Span{Start: at, End: at + 1}, Text: "here"},
		Fixes: []Fix{{Span: source.Span{Start: at, End: at + 1}, Replacement: "z", Text: "change it"}}})
	want := "error[E0001]: m\n  at t.cb:1:16\n  |\n" +
		"1 | x := \"a\uFFFDb\uFFFDc\" + y\n  |                ^ here\n  |\n" +
		"help: change it\n  |\n1 | x := \"a\uFFFDb\uFFFDc\" + z\n  |                ~\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	all := Diagnostic{Code: "E0001", Message: "m\u202A", Primary: Label{Span: source.Span{Start: at, End: at + 1}, Text: "here\u2066"},
		Related: []Label{{Span: source.Span{Start: 0, End: 1}, Text: "there\u202C"}}, Notes: []string{"n\u202D"}, Help: []string{"h\u2067"}}
	named := source.New("t\u2068.cb", file.Text)
	if text := Render(named, all); strings.ContainsFunc(text, source.TurnsText) || strings.Count(text, "\uFFFD") != 8 {
		t.Errorf("the message shows such a character, or lost one:\n%q", text)
	}
	form := JSON(named, all)
	if strings.ContainsFunc(form, source.TurnsText) {
		t.Errorf("the JSON form holds such a character:\n%q", form)
	}
	var read struct {
		Message string   `json:"message"`
		Notes   []string `json:"notes"`
	}
	if err := json.Unmarshal([]byte(form), &read); err != nil || read.Message != all.Message || len(read.Notes) != 1 || read.Notes[0] != all.Notes[0] {
		t.Errorf("the JSON form says something else: %v, %+v", err, read)
	}
}

// TestRenderFixes checks how each kind of change is shown: only what really changes is
// marked, with `+` on the fixed line when text is added and `-` on the present line when
// text is only removed.
func TestRenderFixes(t *testing.T) {
	text := "package main\n\nfunc main()\n{\n\tprinln(\"a\" \"b\")\n\tgreet(\"x\", \"y\")\n\t'日本'\n}\n"
	file := source.New("f.cb", text)
	span := func(part string) source.Span {
		at := strings.Index(text, part)
		if at < 0 {
			t.Fatalf("%q is not in the text", part)
		}
		return source.Span{Start: at, End: at + len(part)}
	}
	insertAt := func(part string) source.Span {
		at := span(part).Start
		return source.Span{Start: at, End: at}
	}
	cases := []struct {
		name string
		fix  Fix
		want string
	}{
		{"one letter added inside a name", Fix{Span: span("prinln"), Replacement: "println", Text: "t"},
			"5 |     println(\"a\" \"b\")\n  |         +\n"},
		{"an insertion", Fix{Span: span(" \"b\""), Replacement: ", \"b\"", Text: "t"},
			"5 |     prinln(\"a\", \"b\")\n  |               +\n"},
		{"an insertion at the end of a line", Fix{Span: insertAt("\n\tgreet"), Replacement: ";", Text: "t"},
			"5 |     prinln(\"a\" \"b\");\n  |                    +\n"},
		{"text only removed", Fix{Span: span("greet(\"x\", \"y\")"), Replacement: "greet()", Text: "t"},
			"6 |     greet(\"x\", \"y\")\n  |           --------\n"},
		{"everything replaced", Fix{Span: span("main()"), Replacement: "start()", Text: "t"},
			"3 | func start()\n  |      ~~~~~\n"},
		{"two lines joined", Fix{Span: span("func main()\n{"), Replacement: "func main() {", Text: "t"},
			"3 | func main() {\n  |            ~\n"},
		{"marks after wide characters", Fix{Span: span("'日本'"), Replacement: "\"日本\"", Text: "t"},
			"7 |     \"日本\"\n  |     ~~~~~~\n"},
		{"the old text wrapped", Fix{Span: span("greet(\"x\", \"y\")"), Replacement: "run(greet(\"x\", \"y\"))", Text: "t"},
			"6 |     run(greet(\"x\", \"y\"))\n  |     ++++               +\n"},
		{"the old text wrapped over two lines", Fix{Span: span("main()\n{"), Replacement: "x(main()\n{)", Text: "t"},
			"3 | func x(main()\n  |      ++\n4 | {)\n  |  +\n"},
		{"a fix that changes nothing", Fix{Span: span("main"), Replacement: "main", Text: "t"}, ""},
		{"a line removed", Fix{Span: span("\tgreet(\"x\", \"y\")\n"), Replacement: "", Text: "t"},
			"6 |     greet(\"x\", \"y\")\n  |     ---------------\n"},
		{"lines added", Fix{Span: insertAt("}"), Replacement: "\ta()\n\tb()\n", Text: "t"},
			"8 |     a()\n  |     +++\n9 |     b()\n  |     +++\n"},
	}
	for _, c := range cases {
		d := Diagnostic{Code: "E0101", Message: "m", Primary: Label{Span: span("package")}, Fixes: []Fix{c.fix}}
		head := "error[E0101]: m\n  at f.cb:1:1\n  |\n1 | package main\n  | ^^^^^^^\n  |\nhelp: t\n"
		want := head
		if c.want != "" {
			want += "  |\n" + c.want
		}
		if got := Render(file, d); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, want)
		}
	}

	// The gutter is as wide as the largest line number shown, fixes included.
	long := strings.Repeat("\n", 9) + "x\n"
	d := Diagnostic{Code: "E0101", Message: "m", Primary: Label{Span: source.Span{Start: 0, End: 0}},
		Fixes: []Fix{{Span: source.Span{Start: 9, End: 10}, Replacement: "y", Text: "t"}}}
	want := "error[E0101]: m\n  at l.cb:1:1\n   |\n 1 |\n   | ^\n   |\nhelp: t\n   |\n10 | y\n   | ~\n"
	if got := Render(source.New("l.cb", long), d); got != want {
		t.Errorf("gutter: got\n%s\nwant\n%s", got, want)
	}
}

// A build of several files is one space of offsets. A message shows each file it
// names under a line of its own, the file of the problem first, and a build of one
// file is rendered as it always was.
func TestRenderAcrossFiles(t *testing.T) {
	first := "package store\n\nfunc load() int {\n\treturn 1\n}\n"
	second := "package store\n\n\n\n\n\n\n\n\n\nfunc load() int {\n\treturn 2\n}\n\nfunc save() {}\n"
	file := source.Join([]source.File{source.New("store/a.cb", first), source.New("store/b.cb", second)})
	parts := file.Parts()
	if len(parts) != 2 {
		t.Fatalf("got %d parts, want 2", len(parts))
	}
	in := func(part int, text string, piece string, nth int) source.Span {
		s := spanOf(t, text, piece, nth)
		return source.Span{Start: s.Start + parts[part].Start, End: s.End + parts[part].Start}
	}
	d := Diagnostic{
		Code:    "E0203",
		Message: "`load` is declared twice in package `store`",
		Primary: Label{Span: in(1, second, "load", 0), Text: "declared again here"},
		Related: []Label{
			{Span: in(0, first, "load", 0), Text: "first declared here"},
			{Span: in(1, second, "save", 0), Text: "in the same file as this"},
		},
		Notes: []string{"the files of a package share one set of names"},
		Fixes: []Fix{{Text: "give the first one another name", Span: source.Span{Start: in(0, first, "load", 0).End, End: in(0, first, "load", 0).End}, Replacement: "First"}},
	}
	want := "error[E0203]: `load` is declared twice in package `store`\n" +
		"  at store/b.cb:11:6\n" +
		"   |\n" +
		"11 | func load() int {\n" +
		"   |      ^^^^ declared again here\n" +
		"  ...\n" +
		"15 | func save() {}\n" +
		"   |      ~~~~ in the same file as this\n" +
		"  at store/a.cb:3:6\n" +
		"   |\n" +
		" 3 | func load() int {\n" +
		"   |      ~~~~ first declared here\n" +
		"   |\n" +
		"note: the files of a package share one set of names\n" +
		"help: give the first one another name\n" +
		"  at store/a.cb:3\n" +
		"   |\n" +
		" 3 | func loadFirst() int {\n" +
		"   |          +++++\n"
	if got := Render(file, d); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// The same message in JSON names the file of every span, with positions in it, and
	// the size and SHA-256 of that file.
	type place struct {
		File   string
		Size   int
		Sha256 string
		Start  struct{ Line, Column, Offset int }
	}
	var decoded struct {
		File    string
		Primary place
		Related []place
		Fixes   []place
	}
	text := JSON(file, d)
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, text)
	}
	if decoded.File != "store/b.cb" || decoded.Primary.File != "store/b.cb" || decoded.Primary.Start.Line != 11 || decoded.Primary.Start.Column != 6 {
		t.Errorf("primary: %s", text)
	}
	if len(decoded.Related) != 2 || decoded.Related[0].File != "store/a.cb" || decoded.Related[0].Start.Line != 3 ||
		decoded.Related[0].Start.Offset != strings.Index(first, "load") || decoded.Related[1].File != "store/b.cb" {
		t.Errorf("related: %s", text)
	}
	if len(decoded.Fixes) != 1 || decoded.Fixes[0].File != "store/a.cb" || decoded.Fixes[0].Start.Line != 3 {
		t.Errorf("fixes: %s", text)
	}
	texts := map[string]string{"store/a.cb": first, "store/b.cb": second}
	for _, p := range append([]place{decoded.Primary}, append(decoded.Related, decoded.Fixes...)...) {
		sum := gosha256.Sum256([]byte(texts[p.File]))
		if p.Size != len(texts[p.File]) || p.Sha256 != hex.EncodeToString(sum[:]) {
			t.Errorf("the digest of %s: size %d, sha256 %s", p.File, p.Size, p.Sha256)
		}
	}
	// Digests computed once for many diagnostics give the same text.
	if got := JSONWith(file, d, Digests(file, []Diagnostic{d, d})); got != text {
		t.Errorf("JSONWith differs from JSON:\n%s\n%s", got, text)
	}

	// A message whose labels all lie in the second file reads as if the file stood alone.
	alone := Diagnostic{Code: "E0203", Message: "m", Primary: Label{Span: spanOf(t, second, "save", 0), Text: "here"}}
	moved := alone
	moved.Primary.Span = in(1, second, "save", 0)
	if got, want := Render(file, moved), Render(source.New("store/b.cb", second), alone); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
