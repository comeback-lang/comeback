package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
	"github.com/comeback-lang/comeback/tests/golden"
)

// The corpus tests of the editors (step 5c). The compiler is the oracle: syntax.Classify
// says what each token of a program is, and each highlighter must say the same of every
// token of every program the compiler reads without a mistake of lexing or parsing. The
// tree-sitter grammar must also read each of those programs without an error node.

// editorsOn returns the mode of the suite. Without CB_EDITORS the tests are skipped. A
// tool that is missing skips them too, unless CB_EDITORS is `required`, as in CI, where
// a missing tool must fail rather than pass by skipping.
func editorsOn(t *testing.T) string {
	t.Helper()
	mode := os.Getenv("CB_EDITORS")
	if mode == "" {
		t.Skip("the editors suite is off; run `just editors`")
	}
	return mode
}

// editorsTool returns the path a variable names, after checking that the file is there.
func editorsTool(t *testing.T, mode string, variable string, what string) string {
	t.Helper()
	path := os.Getenv(variable)
	if path == "" {
		if mode == "required" {
			t.Fatalf("%s is not set: it names %s", variable, what)
		}
		t.Skipf("%s is not set: it names %s; run `just editors`", variable, what)
	}
	if _, err := os.Stat(path); err != nil {
		if mode == "required" {
			t.Fatalf("%s names %s, which is not there: %v", variable, what, err)
		}
		t.Skipf("%s names %s, which is not there; run `just editors`", variable, what)
	}
	return path
}

// corpusFile is one source file of the corpus with what the compiler reads in it.
type corpusFile struct {
	path   string
	file   source.File
	tokens []syntax.Classified
	clean  bool // the lexer and the parser reported nothing
	// unsupported is set when the parser reported only forms of Go that comeback keeps
	// and this version of cb does not compile yet (E0199), such as a `go` statement or a
	// channel type. The file is valid comeback, and the grammars read such forms as Go
	// writes them; but the parser skipped each one, so it read only the tokens whose
	// class does not depend on the parse (see dependsOnParse).
	unsupported bool
}

// gated says whether the tests hold the grammars to a file: whether it is valid comeback.
func (f corpusFile) gated() bool { return f.clean || f.unsupported }

// dependsOnParse says whether the class of a token depends on how the parser read it
// and the parser left it at the class it has without a parse: a contextual word read
// as a name, or `&`, `?` or `!` read as a plain operator. In a stretch the parser
// skipped, that class says nothing. Where the parser did read the token, as it reads
// the word at the start of a form it does not compile yet, the class is its own.
func dependsOnParse(text string, class syntax.Class) bool {
	switch text {
	case "&", "?", "!":
		return class == syntax.ClassOperator
	}
	for _, word := range syntax.ContextualList() {
		if text == word {
			return class == syntax.ClassName
		}
	}
	return false
}

// editorCorpus returns every source file of the run, must-fail, MIR, check, warning and hint cases, of
// the parser's tests and of the checker's tests of valid programs, in the order of their
// paths, each with its tokens as the compiler classifies them. The parser's tests hold
// the odd cases of the grammar, one directory for each production.
func editorCorpus(t *testing.T) []corpusFile {
	t.Helper()
	paths := []string{}
	dirs := []string{
		"run", "fail", "mir", "check", "warn", "hint",
		filepath.Join("..", "internal", "syntax", "testdata", "parse"),
		filepath.Join("..", "internal", "check", "testdata", "accept"),
	}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(path, ".cb") {
				paths = append(paths, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(paths)
	files := []corpusFile{}
	for _, path := range paths {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		file := source.New(path, string(text))
		tokens, diags := syntax.Classify(file)
		unsupported := len(diags) > 0
		for _, d := range diags {
			if d.Code != diag.NotImplemented {
				unsupported = false
			}
		}
		files = append(files, corpusFile{path: path, file: file, tokens: tokens, clean: len(diags) == 0, unsupported: unsupported})
	}
	return files
}

// pathList writes the paths of some files to a file, one a line, for a tool that reads
// its inputs from a list.
func pathList(t *testing.T, files []corpusFile, name string) string {
	t.Helper()
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.path + "\n")
	}
	list := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return list
}

// capture is a node a highlighter colored: the bytes it covers, the class the name of
// its capture stands for, and the order of the pattern that captured it, which decides
// between patterns that capture the same node.
type capture struct {
	start, end int
	class      syntax.Class
	name       string
	pattern    int
}

// tokenClass returns the class a highlighter gives a token: that of the smallest capture
// that covers the whole token, as an editor colors the token with it; between captures
// of the same node, the last pattern wins, as in tree-sitter's own highlighter. A
// capture inside the token, such as an escape in a string, does not decide its class.
// ok is false when nothing covers it.
func tokenClass(caps []capture, tok syntax.Classified) (capture, bool) {
	best, found := capture{}, false
	for _, c := range caps {
		if c.start > tok.Span.Start || c.end < tok.Span.End {
			continue
		}
		size, bestSize := c.end-c.start, best.end-best.start
		if !found || size < bestSize || (size == bestSize && c.pattern > best.pattern) {
			best, found = c, true
		}
	}
	return best, found
}

// compareClasses checks every token of the gated files against what a highlighter
// captured in them, and reports the tokens they disagree on, a few for each file. It
// returns, for the text of each token, the classes the highlighter gave it right.
func compareClasses(t *testing.T, files []corpusFile, captures map[string][]capture, highlighter string) map[string]map[syntax.Class]bool {
	t.Helper()
	tokens, wrong := 0, 0
	right := map[string]map[syntax.Class]bool{}
	for _, f := range files {
		caps := captures[f.path]
		shown := 0
		for _, tok := range f.tokens {
			if f.unsupported && dependsOnParse(f.file.Slice(tok.Span), tok.Class) {
				continue
			}
			tokens++
			got, ok := tokenClass(caps, tok)
			// A comment or a string is one node or one scope: it must be colored from
			// where it starts to where it ends. The last token of a line may run over
			// the line break, as TextMate's tokens do; nothing else may be added.
			exact := true
			switch tok.Class {
			case syntax.ClassComment, syntax.ClassString, syntax.ClassRawString, syntax.ClassRune:
				after := ""
				if got.end > tok.Span.End && got.end <= len(f.file.Text) {
					after = f.file.Text[tok.Span.End:got.end]
				}
				exact = got.start == tok.Span.Start && got.end >= tok.Span.End &&
					(got.end == tok.Span.End || after == "\n" || after == "\r\n")
			}
			if ok && got.class == tok.Class && !exact {
				wrong++
				if shown < 3 {
					shown++
					line, col := f.file.Position(tok.Span.Start)
					t.Errorf("%s:%d:%d: %s colors %s from offset %d to %d, where the token runs from %d to %d", f.path, line, col, highlighter, strconv.Quote(f.file.Slice(tok.Span)), got.start, got.end, tok.Span.Start, tok.Span.End)
				}
				continue
			}
			if ok && got.class == tok.Class {
				text := f.file.Slice(tok.Span)
				if right[text] == nil {
					right[text] = map[syntax.Class]bool{}
				}
				right[text][tok.Class] = true
				continue
			}
			wrong++
			if shown == 3 {
				continue
			}
			shown++
			line, col := f.file.Position(tok.Span.Start)
			text := strconv.Quote(f.file.Slice(tok.Span))
			if !ok {
				t.Errorf("%s:%d:%d: %s colors nothing of %s, which the compiler reads as %s", f.path, line, col, highlighter, text, tok.Class)
				continue
			}
			t.Errorf("%s:%d:%d: %s colors %s as %s (%s), which the compiler reads as %s", f.path, line, col, highlighter, text, got.class, got.name, tok.Class)
		}
	}
	t.Logf("%s: %d tokens of %d files, %d colored otherwise than the compiler reads them", highlighter, tokens, len(files), wrong)
	return right
}

// grammarTokens returns every keyword and operator of the language, and each contextual
// keyword that a production of grammar.ebnf names, with the classes the compiler gives
// it. A contextual keyword is listed with ClassNone, which stands for whichever class of
// a keyword it has: what matters is that it is colored as a keyword where it is one.
func grammarTokens(t *testing.T) map[string][]syntax.Class {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "doc", "spec", "grammar.ebnf"))
	if err != nil {
		t.Fatal(err)
	}
	all := map[string][]syntax.Class{}
	for _, word := range syntax.KeywordList() {
		all[word] = []syntax.Class{syntax.ClassKeyword}
	}
	for _, op := range syntax.OperatorList() {
		switch op {
		case "(", ")", "[", "]", "{", "}", ",", ";", ".", ":":
			all[op] = []syntax.Class{syntax.ClassPunctuation}
		case "&":
			all[op] = []syntax.Class{syntax.ClassOperator, syntax.ClassBorrow}
		case "!":
			all[op] = []syntax.Class{syntax.ClassOperator, syntax.ClassResult}
		case "?":
			all[op] = []syntax.Class{syntax.ClassOptional}
		default:
			all[op] = []syntax.Class{syntax.ClassOperator}
		}
	}
	// The productions are the lines that are not comments; a contextual keyword stands
	// in them in double quotes.
	productions := regexp.MustCompile(`(?m)^\s*//.*$`).ReplaceAllString(string(text), "")
	for _, word := range syntax.ContextualList() {
		if strings.Contains(productions, `"`+word+`"`) {
			all[word] = []syntax.Class{syntax.ClassNone}
		}
	}
	return all
}

// checkCoverage holds a highlighter to every keyword and operator of the language: each
// must stand in the gated corpus with each of its classes, and be colored right there.
// A token that no gated file holds is a gap in the corpus, and is reported as one.
func checkCoverage(t *testing.T, right map[string]map[syntax.Class]bool, highlighter string) {
	t.Helper()
	all := grammarTokens(t)
	texts := []string{}
	for text := range all {
		texts = append(texts, text)
	}
	sort.Strings(texts)
	for _, text := range texts {
		for _, class := range all[text] {
			if class == syntax.ClassNone {
				keyword := false
				for c := range right[text] {
					keyword = keyword || c != syntax.ClassName
				}
				if !keyword {
					t.Errorf("%s colors %q as a keyword nowhere in the corpus: no file holds it as one, or none is colored right", highlighter, text)
				}
				continue
			}
			if !right[text][class] {
				t.Errorf("%s colors %q as %s nowhere in the corpus: no file holds it as such, or none is colored right", highlighter, text, class)
			}
		}
	}
	if len(texts) < 60 {
		t.Fatalf("found only %d keywords and operators", len(texts))
	}
}

// treeSitterClass returns the class a capture of the tree-sitter queries stands for.
// Captures of a name, whatever kind of name, stand for a name: which kind it is, only the
// checker knows. An escape stands for nothing, since it lies inside a string.
func treeSitterClass(name string) syntax.Class {
	head, _, _ := strings.Cut(name, ".")
	switch {
	case name == "keyword.modifier.ownership":
		return syntax.ClassOwnership
	case name == "keyword.exception.absence":
		return syntax.ClassAbsence
	case name == "keyword.modifier":
		return syntax.ClassContextual
	case head == "keyword":
		return syntax.ClassKeyword
	case name == "operator.borrow":
		return syntax.ClassBorrow
	case name == "operator.optional":
		return syntax.ClassOptional
	case name == "operator.result":
		return syntax.ClassResult
	case head == "operator":
		return syntax.ClassOperator
	case head == "punctuation":
		return syntax.ClassPunctuation
	case name == "string.raw":
		return syntax.ClassRawString
	case name == "string.escape":
		return syntax.ClassNone
	case head == "string":
		return syntax.ClassString
	case name == "character":
		return syntax.ClassRune
	case name == "number":
		return syntax.ClassInt
	case name == "number.float":
		return syntax.ClassFloat
	case name == "number.imaginary":
		return syntax.ClassImaginary
	case head == "comment":
		return syntax.ClassComment
	}
	switch head {
	case "variable", "function", "type", "property", "module", "label", "constant", "boolean":
		return syntax.ClassName
	}
	return syntax.ClassNone
}

// queryCapture matches a line of `tree-sitter query --captures`.
var queryCapture = regexp.MustCompile(`^\s+pattern:\s*(\d+), capture: \d+ - ([\w.]+), start: \((\d+), (\d+)\), end: \((\d+), (\d+)\)`)

// treeSitterCaptures runs the highlights query over the files and returns what it
// captured in each.
func treeSitterCaptures(t *testing.T, tool string, parser string, files []corpusFile) map[string][]capture {
	t.Helper()
	query, err := filepath.Abs(filepath.Join("..", "editors", "tree-sitter", "queries", "highlights.scm"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(tool, "query", "--captures", "--lib-path", parser, "--lang-name", "comeback", query, "--paths", pathList(t, files, "highlight.txt"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("tree-sitter query failed: %v\n%s", err, stderr.String())
	}
	byPath := map[string]source.File{}
	for _, f := range files {
		byPath[f.path] = f.file
	}
	captures := map[string][]capture{}
	next, current := 0, source.File{}
	for _, line := range strings.Split(stdout.String(), "\n") {
		// A line that names the next file starts its captures. A line of a capture's
		// text that spans lines can be anything else, and is passed over.
		if next < len(files) && line == files[next].path {
			current = files[next].file
			next++
			continue
		}
		m := queryCapture.FindStringSubmatch(line)
		if m == nil || current.Path == "" {
			continue
		}
		n := []int{}
		for _, s := range m[3:] {
			v, _ := strconv.Atoi(s)
			n = append(n, v)
		}
		pattern, _ := strconv.Atoi(m[1])
		captures[current.Path] = append(captures[current.Path], capture{
			start:   offsetOf(current, n[0], n[1]),
			end:     offsetOf(current, n[2], n[3]),
			class:   treeSitterClass(m[2]),
			name:    m[2],
			pattern: pattern,
		})
	}
	if next != len(files) {
		t.Fatalf("tree-sitter query reported on %d files of %d", next, len(files))
	}
	return captures
}

// offsetOf returns the offset of a row and a column in bytes, both counted from 0.
func offsetOf(file source.File, row int, column int) int {
	return file.LineStart(row+1) + column
}

// treeSitterErrors parses the files and returns the paths of those whose tree has an
// error or a missing node.
func treeSitterErrors(t *testing.T, tool string, parser string, files []corpusFile, name string) map[string]bool {
	t.Helper()
	cmd := exec.Command(tool, "parse", "--quiet", "--json-summary", "--lib-path", parser, "--lang-name", "comeback", "--paths", pathList(t, files, name))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// The tool exits with 1 when a file has an error; the summary says which.
	err := cmd.Run()
	var summary struct {
		Summaries []struct {
			File       string `json:"file"`
			Successful bool   `json:"successful"`
		} `json:"parse_summaries"`
	}
	// The summary follows a line for each file that has an error.
	out := stdout.Bytes()
	if at := bytes.Index(out, []byte("\n{")); at >= 0 && !bytes.HasPrefix(out, []byte("{")) {
		out = out[at+1:]
	}
	if jsonErr := json.Unmarshal(out, &summary); jsonErr != nil {
		t.Fatalf("tree-sitter parse gave no summary (%v): %v\n%s", err, jsonErr, stderr.String())
	}
	if len(summary.Summaries) != len(files) {
		t.Fatalf("tree-sitter parse reported on %d files of %d", len(summary.Summaries), len(files))
	}
	failed := map[string]bool{}
	for _, s := range summary.Summaries {
		if !s.Successful {
			failed[s.File] = true
		}
	}
	return failed
}

// TestTreeSitter is the corpus test of the tree-sitter grammar. Every program that is
// valid comeback must parse without an error node, and the highlights query must give
// each of its tokens the class the compiler gives it; every keyword and operator must
// be among them. How many of the programs with a mistake of syntax tree-sitter finds
// wrong as well is only measured: a highlighter is meant to be forgiving. Use `just
// editors`.
func TestTreeSitter(t *testing.T) {
	mode := editorsOn(t)
	tool := editorsTool(t, mode, "CB_TREE_SITTER", "the tree-sitter command line tool")
	parser := editorsTool(t, mode, "CB_TREE_SITTER_PARSER", "the parser built from editors/tree-sitter")
	valid, wrong := []corpusFile{}, []corpusFile{}
	for _, f := range editorCorpus(t) {
		if f.gated() {
			valid = append(valid, f)
		} else {
			wrong = append(wrong, f)
		}
	}
	failed := treeSitterErrors(t, tool, parser, valid, "valid.txt")
	for _, f := range valid {
		if failed[f.path] {
			t.Errorf("%s: tree-sitter finds an error in a program that is valid comeback", f.path)
		}
	}
	captures := treeSitterCaptures(t, tool, parser, valid)
	right := compareClasses(t, valid, captures, "tree-sitter")
	checkCoverage(t, right, "tree-sitter")
	names := nameKinds(t)
	checkClone(t, valid, captures, names, "tree-sitter", "function.builtin.ownership")
	measureKinds(t, valid, captures, names, "tree-sitter", treeSitterKind)
	found := treeSitterErrors(t, tool, parser, wrong, "wrong.txt")
	t.Logf("tree-sitter: %d programs read clean; of the %d with a mistake of syntax, it finds %d wrong too", len(valid), len(wrong), len(found))
	fmt.Fprintf(os.Stderr, "tree-sitter: %d programs, %d with a mistake of syntax, %d of them found wrong\n", len(valid), len(wrong), len(found))
}

// TestTreeSitterCorpusCoversGrammar holds the corpus of the tree-sitter grammar to
// grammar.ebnf: one file for each syntactic production, named after it, and no file for
// a production that is not there. It needs no tool, and runs with the unit tests.
func TestTreeSitterCorpusCoversGrammar(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "doc", "spec", "grammar.ebnf"))
	if err != nil {
		t.Fatal(err)
	}
	productions := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^([A-Z][A-Za-z]*)\s*=`).FindAllStringSubmatch(string(text), -1) {
		productions[m[1]] = true
	}
	dir := filepath.Join("..", "editors", "tree-sitter", "test", "corpus")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".txt")
		files[name] = true
		if !productions[name] {
			t.Errorf("%s: grammar.ebnf has no production %s", filepath.Join(dir, e.Name()), name)
		}
	}
	names := []string{}
	for p := range productions {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		if !files[p] {
			t.Errorf("the production %s of grammar.ebnf has no corpus file %s.txt in %s", p, p, dir)
		}
	}
	if len(productions) == 0 {
		t.Fatal("found no syntactic production in grammar.ebnf")
	}
}

// textMateClass returns the class a scope of the TextMate grammar stands for. A scope
// that only marks a part of a token, such as the quote that begins a string or an
// escape inside it, stands for nothing, and so do the scopes of the whole file.
func textMateClass(scope string) syntax.Class {
	scope = strings.TrimSuffix(scope, ".comeback")
	has := func(prefix string) bool { return scope == prefix || strings.HasPrefix(scope, prefix+".") }
	switch {
	case has("storage.modifier.ownership"):
		return syntax.ClassOwnership
	case has("keyword.control.absence"):
		return syntax.ClassAbsence
	case has("storage.modifier.extern"), has("storage.modifier.blocking"), has("storage.modifier.unsafe"):
		return syntax.ClassContextual
	case has("keyword.operator.borrow"):
		return syntax.ClassBorrow
	case has("keyword.operator.optional"):
		return syntax.ClassOptional
	case has("keyword.operator.result"):
		return syntax.ClassResult
	case has("keyword.operator"):
		return syntax.ClassOperator
	case has("keyword.other.directive"):
		return syntax.ClassNone
	case has("keyword"):
		return syntax.ClassKeyword
	case has("punctuation.definition"):
		return syntax.ClassNone
	case has("punctuation"):
		return syntax.ClassPunctuation
	case has("string.quoted.raw"):
		return syntax.ClassRawString
	case has("string.quoted.rune"):
		return syntax.ClassRune
	case has("string"):
		return syntax.ClassString
	case has("constant.numeric.integer"):
		return syntax.ClassInt
	case has("constant.numeric.float"):
		return syntax.ClassFloat
	case has("constant.numeric.imaginary"):
		return syntax.ClassImaginary
	case has("comment"):
		return syntax.ClassComment
	case has("variable"), has("entity.name"), has("support"), has("constant.language"):
		return syntax.ClassName
	}
	return syntax.ClassNone
}

// textMateCaptures runs vscode-textmate over the files and returns, for each file, a
// capture for each stretch of text a scope covers: consecutive tokens that share a
// scope at the same depth share one capture. Between captures of the same stretch, the
// deeper scope wins, as it does in a theme.
func textMateCaptures(t *testing.T, node string, files []corpusFile) map[string][]capture {
	t.Helper()
	editors, err := filepath.Abs(filepath.Join("..", "editors"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(editors, "vscode", "test", "textmate.js")
	grammar := filepath.Join(editors, "textmate", "comeback.tmLanguage.json")
	cmd := exec.Command(node, script, grammar, pathList(t, files, "textmate.txt"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("the TextMate tokenizer failed: %v\n%s", err, stderr.String())
	}
	texts := map[string]string{}
	for _, f := range files {
		texts[f.path] = f.file.Text
	}
	captures := map[string][]capture{}
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		var out struct {
			Path   string  `json:"path"`
			Tokens [][]any `json:"tokens"`
		}
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("the TextMate tokenizer printed what is not JSON: %v", err)
		}
		text := texts[out.Path]
		// open[d] is the capture of the scope at depth d that the tokens so far are in.
		open := []capture{}
		caps := []capture{}
		for _, tok := range out.Tokens {
			start, end := int(tok[0].(float64)), int(tok[1].(float64))
			scopes := []string{}
			for _, s := range tok[2:] {
				scopes = append(scopes, s.(string))
			}
			// A line comment ends with its line: the one on the next line is another
			// comment, though its scope is the same.
			newLine := start > 0 && start <= len(text) && text[start-1] == '\n'
			same := 0
			for same < len(open) && same < len(scopes) && open[same].name == scopes[same] && open[same].end == start &&
				!(newLine && strings.HasPrefix(scopes[same], "comment.line")) {
				same++
			}
			caps = append(caps, open[same:]...)
			open = open[:same]
			for d := range open {
				open[d].end = end
			}
			for d := same; d < len(scopes); d++ {
				open = append(open, capture{start: start, end: end, class: textMateClass(scopes[d]), name: scopes[d], pattern: d})
			}
		}
		caps = append(caps, open...)
		kept := []capture{}
		for _, c := range caps {
			if c.class != syntax.ClassNone {
				kept = append(kept, c)
			}
		}
		captures[out.Path] = kept
	}
	if len(captures) != len(files) {
		t.Fatalf("the TextMate tokenizer reported on %d files of %d", len(captures), len(files))
	}
	return captures
}

// TestTextMate is the corpus test of the TextMate grammar, run through vscode-textmate,
// the engine of VS Code: every token of every program that is valid comeback must get
// the class the compiler gives it, and every keyword and operator must be among them.
// Use `just editors`.
func TestTextMate(t *testing.T) {
	mode := editorsOn(t)
	node, err := exec.LookPath("node")
	if err != nil {
		if mode == "required" {
			t.Fatal("no node on the path, which runs vscode-textmate")
		}
		t.Skip("no node on the path, which runs vscode-textmate")
	}
	modules := filepath.Join("..", "editors", "vscode", "node_modules", "vscode-textmate")
	if _, err := os.Stat(modules); err != nil {
		if mode == "required" {
			t.Fatalf("vscode-textmate is not installed in editors/vscode: %v", err)
		}
		t.Skip("vscode-textmate is not installed in editors/vscode; run `just editors`")
	}
	valid := []corpusFile{}
	for _, f := range editorCorpus(t) {
		if f.gated() {
			valid = append(valid, f)
		}
	}
	captures := textMateCaptures(t, node, valid)
	right := compareClasses(t, valid, captures, "TextMate")
	checkCoverage(t, right, "TextMate")
	names := nameKinds(t)
	checkClone(t, valid, captures, names, "TextMate", "support.function.builtin.ownership.comeback")
	measureKinds(t, valid, captures, names, "TextMate", textMateKind)
}

// The kinds of names, as the checker resolves them and as a highlighter guesses them.
// Whether a name is a type, a function or a package is measured and reported, not held
// to: a highlighter can only guess it from what surrounds the name.
var kindNames = []string{"type", "function", "package", "field", "value"}

// resolvedNames is what the checker resolves the names of the run cases to.
type resolvedNames struct {
	// kind is the kind of each name, keyed by the absolute path of the file and the
	// offset at which the name starts: a type, a function (a builtin or a method
	// included), a package, a field, or a value.
	kind map[string]string
	// clone holds the names that are the builtin function clone, with the same keys.
	clone map[string]bool
	// files holds the absolute paths of the files whose every name was resolved.
	files map[string]bool
}

// nameKinds resolves the names of the run cases as the checker does.
func nameKinds(t *testing.T) resolvedNames {
	t.Helper()
	cases, err := golden.Discover("run")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	names := resolvedNames{kind: kinds, clone: map[string]bool{}, files: map[string]bool{}}
	for _, c := range cases {
		prog, found := load.Load(c.Target(), target.Native)
		if len(found) > 0 || len(prog.Packages) == 0 {
			continue
		}
		toks, diags := syntax.Lex(prog.File)
		tree, parseDiags := syntax.Parse(prog.File, toks)
		if len(diags)+len(parseDiags) > 0 {
			continue
		}
		packages, imports := []check.Package{}, []check.Import{}
		for _, p := range prog.Packages {
			packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
			for _, imp := range p.Imports {
				if imp.Package >= 0 {
					imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
				}
			}
		}
		tree, info, checkDiags := check.CheckProgram(tree, packages, imports, prog.Target, target.Native)
		if len(checkDiags) > 0 {
			continue
		}
		key := func(at int) string {
			part := prog.File.Part(at)
			abs, err := filepath.Abs(part.Path)
			if err != nil {
				t.Fatal(err)
			}
			return abs + ":" + strconv.Itoa(at-part.Start)
		}
		put := func(at int, kind string) { kinds[key(at)] = kind }
		parts := prog.File.Parts()
		for _, p := range prog.Packages {
			for _, i := range p.Files {
				abs, err := filepath.Abs(parts[i].Path)
				if err != nil {
					t.Fatal(err)
				}
				names.files[abs] = true
			}
		}
		for i, n := range tree.Nodes {
			switch n.Kind {
			case syntax.NodeIdent:
				ref := info.Ref[i]
				if ref <= 0 {
					continue
				}
				at := n.Span.Start
				// A name of another package is one name after the checker: pkg.Name.
				if dot := strings.LastIndexByte(prog.File.Slice(n.Span), '.'); dot >= 0 {
					put(at, "package")
					at += dot + 1
				}
				obj := info.Objects[ref]
				if obj.Kind == check.ObjBuiltin && obj.Name == "clone" {
					names.clone[key(at)] = true
				}
				switch obj.Kind {
				case check.ObjType:
					put(at, "type")
				case check.ObjFunc, check.ObjBuiltin:
					put(at, "function")
				case check.ObjPackage:
					put(at, "package")
				default:
					put(at, "value")
				}
			case syntax.NodeSelector:
				sel := info.Sel[i]
				if sel <= 0 {
					continue
				}
				at := n.Span.End - len(tree.Names.Name(n.Name))
				switch info.Selections[sel].Kind {
				case types.FieldSel:
					put(at, "field")
				case types.MethodSel, types.InterfaceSel:
					put(at, "function")
				}
			}
		}
	}
	return names
}

// checkClone holds a highlighter to the one builtin function of the ownership group:
// every name the checker resolves to the builtin clone must get the ownership capture,
// and no other name may get it, such as a method that is called clone.
func checkClone(t *testing.T, files []corpusFile, captures map[string][]capture, names resolvedNames, highlighter string, ownership string) {
	t.Helper()
	clones, others := 0, 0
	for _, f := range files {
		abs, err := filepath.Abs(f.path)
		if err != nil {
			t.Fatal(err)
		}
		if !names.files[abs] {
			continue
		}
		for _, tok := range f.tokens {
			if tok.Class != syntax.ClassName {
				continue
			}
			got, _ := tokenClass(captures[f.path], tok)
			line, col := f.file.Position(tok.Span.Start)
			if names.clone[abs+":"+strconv.Itoa(tok.Span.Start)] {
				clones++
				if got.name != ownership {
					t.Errorf("%s:%d:%d: %s colors the builtin clone as %s, not as %s", f.path, line, col, highlighter, got.name, ownership)
				}
				continue
			}
			others++
			if got.name == ownership {
				t.Errorf("%s:%d:%d: %s colors %q as the builtin clone, which the checker resolves otherwise", f.path, line, col, highlighter, f.file.Slice(tok.Span))
			}
		}
	}
	if clones == 0 {
		t.Errorf("no run case calls the builtin clone, which %s must color as %s", highlighter, ownership)
	}
	t.Logf("%s: %d calls of the builtin clone and %d other names, held to the capture %s", highlighter, clones, others, ownership)
}

// treeSitterKind returns the kind of name a capture of the tree-sitter queries guesses.
func treeSitterKind(name string) string {
	head, _, _ := strings.Cut(name, ".")
	switch head {
	case "type":
		return "type"
	case "function":
		return "function"
	case "module":
		return "package"
	case "property":
		return "field"
	}
	return "value"
}

// textMateKind returns the kind of name a scope of the TextMate grammar guesses.
func textMateKind(scope string) string {
	switch {
	case strings.HasPrefix(scope, "entity.name.type"), strings.HasPrefix(scope, "support.type"):
		return "type"
	case strings.HasPrefix(scope, "entity.name.function"), strings.HasPrefix(scope, "support.function"):
		return "function"
	case strings.HasPrefix(scope, "entity.name.package"):
		return "package"
	case strings.HasPrefix(scope, "variable.other.property"):
		return "field"
	}
	return "value"
}

// measureKinds reports, for each kind of name the checker resolves, how often a
// highlighter guesses the same kind, over the names of the run cases.
func measureKinds(t *testing.T, files []corpusFile, captures map[string][]capture, names resolvedNames, highlighter string, kindOf func(string) string) {
	t.Helper()
	kinds := names.kind
	total, right := map[string]int{}, map[string]int{}
	for _, f := range files {
		abs, err := filepath.Abs(f.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, tok := range f.tokens {
			want, ok := kinds[abs+":"+strconv.Itoa(tok.Span.Start)]
			if !ok || tok.Class != syntax.ClassName {
				continue
			}
			total[want]++
			if got, ok := tokenClass(captures[f.path], tok); ok && kindOf(got.name) == want {
				right[want]++
			}
		}
	}
	parts := []string{}
	for _, k := range kindNames {
		if total[k] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d of %d (%.0f%%)", k, right[k], total[k], 100*float64(right[k])/float64(total[k])))
		}
	}
	t.Logf("%s guesses the kind of a name as the checker resolves it, in the run cases: %s", highlighter, strings.Join(parts, ", "))
}
