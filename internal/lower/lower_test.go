package lower

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/syntax"
	on "github.com/comeback-lang/comeback/internal/target"
)

// lowerFile lowers the program of one file, which must be correct, with the package
// `runtime` that every program is compiled with.
func lowerFile(t *testing.T, path string) mir.Program {
	t.Helper()
	prog, diags := load.Load([]string{path}, on.Native)
	toks, lexDiags := syntax.Lex(prog.File)
	tree, parseDiags := syntax.Parse(prog.File, toks)
	if len(diags)+len(lexDiags)+len(parseDiags) != 0 {
		t.Fatalf("%s does not parse", path)
	}
	packages, imports := []check.Package{}, []check.Import{}
	for _, p := range prog.Packages {
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
		for _, imp := range p.Imports {
			imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
		}
	}
	tree, info, diags := check.CheckProgram(tree, packages, imports, prog.Target, on.Native)
	if len(diags) != 0 {
		t.Fatalf("%s: %s", path, diags[0].Message)
	}
	return Lower(tree, info, false)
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
		p := lowerFile(t, path)
		if problems := mir.Verify(p); len(problems) > 0 {
			t.Errorf("%s:\n  %s", path, strings.Join(problems, "\n  "))
		}
		if os.Getenv("CB_SHOW_MIR") == filepath.Base(path) {
			t.Log("\n" + mir.Text(p))
		}
	}
}
