package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// lowerText lowers a program that must be correct.
func lowerText(t *testing.T, path string, text string) mir.Program {
	t.Helper()
	file := source.New(path, text)
	toks, lexDiags := syntax.Lex(file)
	tree, parseDiags := syntax.Parse(file, toks)
	if len(lexDiags)+len(parseDiags) != 0 {
		t.Fatalf("%s does not parse", path)
	}
	info, diags := check.Check(tree)
	if len(diags) != 0 {
		t.Fatalf("%s: %s", path, diags[0].Message)
	}
	return Lower(tree, info)
}

// TestRunProgramsVerify lowers every program of the run suite and expects MIR the
// verifier finds nothing wrong with.
func TestRunProgramsVerify(t *testing.T) {
	paths, err := filepath.Glob("../../tests/run/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	more, err := filepath.Glob("../../tests/mir/*.cb")
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, more...)
	if len(paths) == 0 {
		t.Fatal("no programs found")
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		p := lowerText(t, path, string(data))
		if problems := mir.Verify(p); len(problems) > 0 {
			t.Errorf("%s:\n  %s", path, strings.Join(problems, "\n  "))
		}
		if os.Getenv("CB_SHOW_MIR") == filepath.Base(path) {
			t.Log("\n" + mir.Text(p))
		}
	}
}
