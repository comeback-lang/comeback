package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/load"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/target"
)

// TestProgramsOfSeveralPackagesNeverPanic runs the front end on every test program that
// is a directory with a `cb.mod`, with each of its files cut at every byte while the
// others stay whole. A program that still parses must go through the checker without a
// panic: an import whose package lost the name it is used for, a name of another
// package that is half written, a declaration that another file needs and that is gone.
func TestProgramsOfSeveralPackagesNeverPanic(t *testing.T) {
	dirs := []string{}
	for _, pattern := range []string{"../../tests/run/*/cb.mod", "../../tests/fail/*/cb.mod"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, mod := range found {
			dirs = append(dirs, filepath.Dir(mod))
		}
	}
	if len(dirs) < 40 {
		t.Fatalf("found only %d programs with a cb.mod", len(dirs))
	}
	programs, checked := 0, 0
	for _, dir := range dirs {
		targets := []string{dir}
		if data, err := os.ReadFile(filepath.Join(dir, "target")); err == nil {
			targets = []string{}
			for _, line := range strings.Split(string(data), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					targets = append(targets, filepath.Join(dir, line))
				}
			}
		}
		prog, found := load.Load(targets, target.Native)
		if len(found) > 0 || len(prog.Packages) == 0 {
			continue // the loader refuses the program: the checker never sees it
		}
		programs++
		packages := []check.Package{}
		for _, p := range prog.Packages {
			packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
		}
		parts := prog.File.Parts()
		for i, part := range parts {
			if part.Held {
				continue // a package that comes with cb is never cut
			}
			for cut := 0; cut <= len(part.Text); cut++ {
				cutParts := []source.File{}
				for k, other := range parts {
					if k == i {
						cutParts = append(cutParts, source.New(part.Path, part.Text[:cut]))
					} else {
						whole := source.New(other.Path, other.Text)
						if other.Held {
							whole = source.NewHeld(other.Path, other.Text)
						}
						cutParts = append(cutParts, whole)
					}
				}
				file := source.Join(cutParts)
				toks, lexDiags := syntax.Lex(file)
				tree, parseDiags := syntax.Parse(file, toks)
				if len(lexDiags)+len(parseDiags) != 0 {
					continue
				}
				// The imports the loader found, where the cut left them: those of the
				// files after the cut one moved by what was cut away.
				shift := len(part.Text) - cut
				imports := []check.Import{}
				for _, p := range prog.Packages {
					for _, imp := range p.Imports {
						switch {
						case imp.Package < 0:
						case imp.File < i:
							imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
						case imp.File > i:
							imports = append(imports, check.Import{At: imp.Span.Start - shift, Package: imp.Package})
						case imp.Span.End-part.Start <= cut:
							imports = append(imports, check.Import{At: imp.Span.Start, Package: imp.Package})
						}
					}
				}
				check.CheckProgram(tree, packages, imports, prog.Target, target.Native)
				checked++
			}
		}
	}
	if programs < 30 || checked < programs {
		t.Errorf("only %d cuts of %d programs reached the checker", checked, programs)
	}
}
