package build

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/cuts"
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
	// The programs are shared out among the processors: the package `runtime` is checked
	// with each cut.
	var programs, checked, left atomic.Int64
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for at := int(left.Add(1)) - 1; at < len(dirs); at = int(left.Add(1)) - 1 {
				if taken, n := everyCutOf(dirs[at]); taken {
					programs.Add(1)
					checked.Add(int64(n))
				}
			}
		})
	}
	workers.Wait()
	if programs.Load() < 30 || checked.Load() < programs.Load() {
		t.Errorf("only %d cuts of %d programs reached the checker", checked.Load(), programs.Load())
	}
}

// everyCutOf hands the checker one program cut at every byte of its own files. It returns
// whether the loader took the program, and how many of the cuts reached the checker.
func everyCutOf(dir string) (bool, int) {
	checked := 0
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
		return false, 0 // the loader refuses the program: the checker never sees it
	}
	packages := []check.Package{}
	for _, p := range prog.Packages {
		packages = append(packages, check.Package{Path: p.Path, Name: p.Name, Files: p.Files, Builtin: p.Builtin, Held: p.Held})
	}
	parts := prog.File.Parts()
	for i, part := range parts {
		if part.Held {
			continue // a package that comes with cb is never cut
		}
		open := cuts.Open(part.Text)
		last := cuts.Program{}
		for cut := 0; cut <= len(part.Text); cut++ {
			// The file is tried by itself first, and of one that leaves a bracket open only
			// the declaration that does: neither is a program, and most of the time went to
			// the package `runtime`, read again with each.
			alone := part.Text[:cut]
			if open[cut] != cuts.Closed {
				alone = "package cut\n" + part.Text[open[cut]:cut]
			}
			aloneFile := source.New(part.Path, alone)
			aloneToks, wrong := syntax.Lex(aloneFile)
			if _, found := syntax.Parse(aloneFile, aloneToks); len(wrong)+len(found) != 0 && cut%64 != 0 {
				continue
			}
			// A cut inside a comment or a space is the program of the cut before it.
			program := cuts.ProgramOf(open[cut], aloneToks)
			if program == last {
				continue
			}
			last = program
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
	return true, checked
}
